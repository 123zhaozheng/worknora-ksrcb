package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type agentMemoryTestStore struct {
	t            *testing.T
	db           *gorm.DB
	svc          *Service
	now          time.Time
	nextChunkSeq int64
}

type agentMemoryTestReference struct {
	Question string   `json:"question"`
	Titles   []string `json:"titles"`
}

func newAgentMemoryTestStore(t *testing.T) *agentMemoryTestStore {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "agent-memory.sqlite") +
		"?_busy_timeout=10000&_journal_mode=WAL&_foreign_keys=on"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.User{},
		&types.TenantMember{},
		&types.KnowledgeBase{},
		&types.Knowledge{},
		&types.Chunk{},
	))
	for _, statement := range []string{
		`CREATE TABLE bank_members (
			user_id varchar(64) NOT NULL,
			department_id varchar(64) NOT NULL,
			joined_at datetime
		)`,
		`CREATE TABLE bank_departments (
			id varchar(64) PRIMARY KEY,
			name varchar(255),
			enabled boolean,
			tenant_id bigint
		)`,
		`CREATE TABLE bank_department_admins (
			department_id varchar(64),
			user_id varchar(64)
		)`,
		`CREATE TABLE bank_user_groups (
			id varchar(64),
			owner_user_id varchar(64)
		)`,
		`CREATE TABLE bank_user_group_members (
			group_id varchar(64),
			user_id varchar(64)
		)`,
		`CREATE TABLE bank_settings (
			id integer PRIMARY KEY,
			registration_requires_approval boolean,
			approver_rule varchar(64),
			escalate_after_days integer,
			plaza_max_level varchar(32),
			plaza_watermark boolean,
			department_default_level varchar(32)
		)`,
		`CREATE TABLE bank_share_requests (id varchar(36) PRIMARY KEY)`,
		`CREATE TABLE bank_kb_grants (
			id varchar(64) PRIMARY KEY,
			kb_id varchar(64),
			owner_tenant_id bigint,
			subject_type varchar(32),
			subject_id varchar(128),
			level varchar(32),
			watermark boolean,
			reshare boolean,
			category text,
			created_by varchar(64),
			created_at datetime
		)`,
	} {
		require.NoError(t, db.Exec(statement).Error)
	}
	migration, err := os.ReadFile("../../migrations/sqlite/000071_bank_plaza_batches.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(migration)).Error)
	require.NoError(t, db.Exec(`
		INSERT INTO bank_settings (
			id, registration_requires_approval, approver_rule, escalate_after_days,
			plaza_max_level, plaza_watermark, department_default_level
		) VALUES (1, 1, 'department_first', 3, 'read', 1, 'read')
	`).Error)

	store := &agentMemoryTestStore{
		t:   t,
		db:  db,
		now: time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC),
	}
	store.svc = New(db, Options{Now: func() time.Time { return store.now }})
	return store
}

func (store *agentMemoryTestStore) tenant(label string) uint64 {
	store.t.Helper()
	tenant := types.Tenant{Name: label + "-" + uuid.NewString(), Status: "active"}
	require.NoError(store.t, store.db.Create(&tenant).Error)
	return tenant.ID
}

func (store *agentMemoryTestStore) actor(tenantID uint64, label string) Actor {
	store.t.Helper()
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	id := "u-" + suffix[:20]
	username := label + "-" + suffix[:8]
	user := types.User{
		ID:           id,
		Username:     username,
		Email:        username + "@example.invalid",
		PasswordHash: "x",
		TenantID:     tenantID,
		IsActive:     true,
	}
	require.NoError(store.t, store.db.Create(&user).Error)
	return Actor{TenantID: tenantID, UserID: user.ID}
}

func (store *agentMemoryTestStore) library(owner Actor, name string) types.KnowledgeBase {
	store.t.Helper()
	id := uuid.NewString()
	require.NoError(store.t, store.db.Exec(`
		INSERT INTO knowledge_bases (
			id, name, type, tenant_id, creator_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`, id, name, types.KnowledgeBaseTypeDocument, owner.TenantID, owner.UserID, store.now, store.now).Error)
	return types.KnowledgeBase{
		ID:        id,
		Name:      name,
		Type:      types.KnowledgeBaseTypeDocument,
		TenantID:  owner.TenantID,
		CreatorID: owner.UserID,
	}
}

func (store *agentMemoryTestStore) document(
	owner Actor,
	libraryID string,
	title string,
	revision int,
) types.Knowledge {
	store.t.Helper()
	document := types.Knowledge{
		ID:              uuid.NewString(),
		TenantID:        owner.TenantID,
		KnowledgeBaseID: libraryID,
		Title:           title,
		Type:            "file",
		ParseStatus:     types.ParseStatusCompleted,
		EnableStatus:    "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: revision},
		CustomMetadata:  types.JSON(`{}`),
		CreatedAt:       store.now,
		UpdatedAt:       store.now,
	}
	require.NoError(store.t, store.db.Create(&document).Error)
	return document
}

func (store *agentMemoryTestStore) chunk(
	document types.Knowledge,
	content string,
	revision int,
) types.Chunk {
	store.t.Helper()
	store.nextChunkSeq++
	chunk := types.Chunk{
		ID:              uuid.NewString(),
		SeqID:           store.nextChunkSeq,
		TenantID:        document.TenantID,
		KnowledgeID:     document.ID,
		KnowledgeBaseID: document.KnowledgeBaseID,
		ChunkIndex:      int(store.nextChunkSeq - 1),
		Content:         content,
		ContentRevision: revision,
		IsEnabled:       true,
		IndexStatus:     "ready",
		ChunkType:       types.ChunkTypeText,
		StartAt:         0,
		EndAt:           len([]rune(content)),
	}
	require.NoError(store.t, store.db.Create(&chunk).Error)
	return chunk
}

func (store *agentMemoryTestStore) readGrant(owner, reader Actor, libraryID, grantID string) {
	store.t.Helper()
	require.NoError(store.t, store.db.Exec(`
		INSERT INTO bank_kb_grants (
			id, kb_id, owner_tenant_id, subject_type, subject_id,
			level, watermark, reshare, created_by, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, grantID, libraryID, owner.TenantID, SubjectUser, reader.UserID,
		string(LevelRead), false, false, owner.UserID, store.now).Error)
}

func (store *agentMemoryTestStore) answer(
	question string,
	documents []types.Knowledge,
	chunks []types.Chunk,
) Answer {
	store.t.Helper()
	answer := Answer{
		ID:              "answer-" + uuid.NewString(),
		Question:        question,
		Scope:           "all",
		Time:            store.now.UTC(),
		Outcome:         "answer",
		GeneratedAnswer: "合成答案正文不得写入记忆",
		Documents:       make([]AnswerDocument, 0, len(documents)),
		Citations:       make([]Citation, 0, len(chunks)),
	}
	byID := make(map[string]struct{}, len(documents))
	for _, document := range documents {
		byID[document.ID] = struct{}{}
		answer.Documents = append(answer.Documents, AnswerDocument{
			ID:        document.ID,
			KBID:      document.KnowledgeBaseID,
			Title:     document.Title,
			Revision:  document.DocumentRevision,
			UpdatedAt: document.UpdatedAt,
			Readable:  true,
		})
	}
	for _, chunk := range chunks {
		if _, exists := byID[chunk.KnowledgeID]; !exists {
			continue
		}
		answer.Citations = append(answer.Citations, Citation{
			DocumentID: chunk.KnowledgeID,
			ChunkID:    chunk.ID,
			ChunkIndex: chunk.ChunkIndex,
			Revision:   chunk.ContentRevision,
			Start:      chunk.StartAt,
			End:        chunk.EndAt,
			Sentence:   "合成证据句子不得写入记忆：" + chunk.Content,
		})
	}
	return answer
}

func agentMemoryTestParse(t *testing.T, raw string) []agentMemoryTestReference {
	t.Helper()
	require.NotEmpty(t, raw)
	var references []agentMemoryTestReference
	require.NoError(t, json.Unmarshal([]byte(raw), &references))
	return references
}

func TestAgentMemoryZeroValueStoresOnlyMaskedReferents(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-storage")
	owner := store.actor(tenantID, "owner-storage")
	library := store.library(owner, "合成制度库")
	cited := store.document(owner, library.ID, "合成制度 10000000000.docx", 2)
	chunk := store.chunk(cited, "合成证据正文 10000000000", 3)
	retrieved := store.document(owner, library.ID, "仅召回标题不得写入记忆", 1)

	answer := store.answer(
		"请核对 10000000000、memory@example.invalid 和 th_abcdefghijklmnopqrstuv 的合成条款？",
		[]types.Knowledge{cited},
		[]types.Chunk{chunk},
	)
	answer.GeneratedAnswer = "合成答案正文 memory-reasoning-secret th_zyxwvutsrqponmlkjihgfedcba"
	answer.Citations[0].Sentence = "合成证据句子 10000000000"
	answer.Retrieved = []AnswerDocument{{
		ID:       retrieved.ID,
		KBID:     library.ID,
		Title:    retrieved.Title,
		Revision: retrieved.DocumentRevision,
	}}
	answer.Parts = []AnswerPart{{Field: "clause", Citations: []int{0}}}

	var memory agentMemory
	require.Empty(t, memory.history(context.Background(), store.svc, owner, "all", "missing-session"))
	memory.remember(owner, "all", "session-main", answer)

	raw := memory.history(context.Background(), store.svc, owner, "all", "session-main")
	references := agentMemoryTestParse(t, raw)
	require.Len(t, references, 1)
	require.Equal(t, "请核对 〔已脱敏〕、〔已脱敏〕 和 〔已脱敏〕 的合成条款？", references[0].Question)
	require.Equal(t, []string{"合成制度 〔已脱敏〕.docx"}, references[0].Titles)

	for _, forbidden := range []string{
		"合成答案正文",
		"memory-reasoning-secret",
		"合成证据句子",
		"仅召回标题不得写入记忆",
		"10000000000",
		"memory@example.invalid",
		"th_",
		chunk.ID,
	} {
		require.NotContains(t, raw, forbidden)
	}
	var shape []map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &shape))
	require.Len(t, shape, 1)
	require.Len(t, shape[0], 2)
	require.Contains(t, shape[0], "question")
	require.Contains(t, shape[0], "titles")

	require.Empty(t, memory.history(context.Background(), store.svc, owner, "all", "other-session"))
	require.Empty(t, memory.history(context.Background(), store.svc, owner, "invalid-scope", "session-main"))
}

func TestAgentMemoryKeepsLatestThreeTurns(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-window")
	owner := store.actor(tenantID, "owner-window")
	library := store.library(owner, "合成窗口库")
	document := store.document(owner, library.ID, "合成窗口制度", 1)
	chunk := store.chunk(document, "合成窗口正文", 1)

	base := store.now
	clock := base
	memory := agentMemory{now: func() time.Time { return clock }}
	for index := 1; index <= 4; index++ {
		clock = base.Add(time.Duration(index) * time.Minute)
		answer := store.answer(
			fmt.Sprintf("合成窗口问题%d", index),
			[]types.Knowledge{document},
			[]types.Chunk{chunk},
		)
		memory.remember(owner, "all", "window-session", answer)
	}

	references := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, owner, "all", "window-session",
	))
	require.Len(t, references, 3)
	require.Equal(t, "合成窗口问题2", references[0].Question)
	require.Equal(t, "合成窗口问题3", references[1].Question)
	require.Equal(t, "合成窗口问题4", references[2].Question)
	for _, reference := range references {
		require.Equal(t, []string{"合成窗口制度"}, reference.Titles)
	}
}

func TestAgentMemoryIsolatesActorScopeAndSession(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantA := store.tenant("tenant-a")
	tenantB := store.tenant("tenant-b")
	actorA := store.actor(tenantA, "actor-a")
	actorA2 := store.actor(tenantA, "actor-a2")
	actorB := store.actor(tenantB, "actor-b")

	libraryA := store.library(actorA, "合成甲库")
	documentA := store.document(actorA, libraryA.ID, "合成甲制度", 1)
	chunkA := store.chunk(documentA, "合成甲正文", 1)
	libraryB := store.library(actorB, "合成乙库")
	documentB := store.document(actorB, libraryB.ID, "合成乙制度", 1)
	chunkB := store.chunk(documentB, "合成乙正文", 1)

	clock := store.now
	memory := agentMemory{now: func() time.Time { return clock }}
	memory.remember(actorA, SpacePersonal, "shared-session", store.answer(
		"合成甲问题", []types.Knowledge{documentA}, []types.Chunk{chunkA},
	))
	memory.remember(actorA, SpacePersonal, "second-session", store.answer(
		"合成甲第二会话问题", []types.Knowledge{documentA}, []types.Chunk{chunkA},
	))
	memory.remember(actorB, SpacePersonal, "shared-session", store.answer(
		"合成乙问题", []types.Knowledge{documentB}, []types.Chunk{chunkB},
	))

	referencesA := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, actorA, SpacePersonal, "shared-session",
	))
	require.Equal(t, "合成甲问题", referencesA[0].Question)
	referencesB := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, actorB, SpacePersonal, "shared-session",
	))
	require.Equal(t, "合成乙问题", referencesB[0].Question)

	require.Empty(t, memory.history(
		context.Background(), store.svc, actorA2, SpacePersonal, "shared-session",
	))
	require.Empty(t, memory.history(
		context.Background(), store.svc, actorA, SpacePersonal, "another-session",
	))
	referencesA = agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, actorA, SpacePersonal, "shared-session",
	))
	require.Equal(t, "合成甲问题", referencesA[0].Question)

	require.Empty(t, memory.history(
		context.Background(), store.svc, actorA, SpaceDepartment, "shared-session",
	))
	require.Empty(t, memory.history(
		context.Background(), store.svc, actorA, SpacePersonal, "shared-session",
	))
	referencesSecond := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, actorA, SpacePersonal, "second-session",
	))
	require.Equal(t, "合成甲第二会话问题", referencesSecond[0].Question)
	referencesB = agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, actorB, SpacePersonal, "shared-session",
	))
	require.Equal(t, "合成乙问题", referencesB[0].Question)
}

type agentMemoryTestRevalidationEnv struct {
	store      *agentMemoryTestStore
	owner      Actor
	reader     Actor
	otherOwner Actor
	library    types.KnowledgeBase
	other      types.KnowledgeBase
	document   types.Knowledge
	chunk      types.Chunk
	grantID    string
}

func TestAgentMemoryRevalidatesSourcesBeforeReturning(t *testing.T) {
	mutations := []struct {
		name   string
		mutate func(env agentMemoryTestRevalidationEnv) func()
	}{
		{
			name: "permission revoked",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"DELETE FROM bank_kb_grants WHERE id = ?", env.grantID,
				).Error)
				return func() {
					env.store.readGrant(env.owner, env.reader, env.library.ID, env.grantID)
				}
			},
		},
		{
			name: "permission downgraded to search only",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE bank_kb_grants SET level = ? WHERE id = ?", string(LevelSearchOnly), env.grantID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE bank_kb_grants SET level = ? WHERE id = ?", string(LevelRead), env.grantID,
					).Error)
				}
			},
		},
		{
			name: "library removed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE knowledge_bases SET deleted_at = ? WHERE id = ?", env.store.now, env.library.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE knowledge_bases SET deleted_at = NULL WHERE id = ?", env.library.ID,
					).Error)
				}
			},
		},
		{
			name: "document version changed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE knowledges SET document_revision = ? WHERE id = ?",
					env.document.DocumentRevision+1, env.document.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE knowledges SET document_revision = ? WHERE id = ?",
						env.document.DocumentRevision, env.document.ID,
					).Error)
				}
			},
		},
		{
			name: "document disabled",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE knowledges SET enable_status = ? WHERE id = ?", "disabled", env.document.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE knowledges SET enable_status = ? WHERE id = ?", "enabled", env.document.ID,
					).Error)
				}
			},
		},
		{
			name: "document expired",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(`
					UPDATE knowledges
					SET document_state = ?, effective_from = ?, valid_through = ?,
						replaced_on = ?, withdrawn_on = ?
					WHERE id = ?
				`, types.DocApproved, "2026-12-01", "2026-12-15", "", "", env.document.ID).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(`
						UPDATE knowledges
						SET document_state = '', effective_from = '', valid_through = '',
							replaced_on = '', withdrawn_on = ''
						WHERE id = ?
					`, env.document.ID).Error)
				}
			},
		},
		{
			name: "document origin changed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE knowledges SET tenant_id = ? WHERE id = ?",
					env.otherOwner.TenantID, env.document.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE knowledges SET tenant_id = ? WHERE id = ?",
						env.owner.TenantID, env.document.ID,
					).Error)
				}
			},
		},
		{
			name: "chunk version changed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE chunks SET content_revision = ? WHERE id = ?",
					env.chunk.ContentRevision+1, env.chunk.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE chunks SET content_revision = ? WHERE id = ?",
						env.chunk.ContentRevision, env.chunk.ID,
					).Error)
				}
			},
		},
		{
			name: "chunk disabled",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE chunks SET is_enabled = ? WHERE id = ?", false, env.chunk.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE chunks SET is_enabled = ? WHERE id = ?", true, env.chunk.ID,
					).Error)
				}
			},
		},
		{
			name: "chunk indexing not ready",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE chunks SET index_status = ? WHERE id = ?", "processing", env.chunk.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE chunks SET index_status = ? WHERE id = ?", "ready", env.chunk.ID,
					).Error)
				}
			},
		},
		{
			name: "chunk origin changed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE chunks SET knowledge_base_id = ? WHERE id = ?", env.other.ID, env.chunk.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE chunks SET knowledge_base_id = ? WHERE id = ?", env.library.ID, env.chunk.ID,
					).Error)
				}
			},
		},
		{
			name: "chunk removed",
			mutate: func(env agentMemoryTestRevalidationEnv) func() {
				require.NoError(env.store.t, env.store.db.Exec(
					"UPDATE chunks SET deleted_at = ? WHERE id = ?", env.store.now, env.chunk.ID,
				).Error)
				return func() {
					require.NoError(env.store.t, env.store.db.Exec(
						"UPDATE chunks SET deleted_at = NULL WHERE id = ?", env.chunk.ID,
					).Error)
				}
			},
		},
	}

	for _, testCase := range mutations {
		t.Run(testCase.name, func(t *testing.T) {
			store := newAgentMemoryTestStore(t)
			tenantID := store.tenant("tenant-validation")
			readerTenantID := store.tenant("tenant-validation-reader")
			otherTenantID := store.tenant("tenant-validation-other")
			owner := store.actor(tenantID, "owner-validation")
			reader := store.actor(readerTenantID, "reader-validation")
			otherOwner := store.actor(otherTenantID, "owner-validation-other")
			library := store.library(owner, "合成复核库")
			otherLibrary := store.library(otherOwner, "合成他库")
			document := store.document(owner, library.ID, "合成复核制度", 2)
			chunk := store.chunk(document, "合成复核正文", 3)
			grantID := uuid.NewString()
			store.readGrant(owner, reader, library.ID, grantID)

			clock := store.now
			memory := agentMemory{now: func() time.Time { return clock }}
			memory.remember(reader, "all", "session-revalidate", store.answer(
				"合成复核问题", []types.Knowledge{document}, []types.Chunk{chunk},
			))
			require.NotEmpty(t, memory.history(
				context.Background(), store.svc, reader, "all", "session-revalidate",
			))

			restore := testCase.mutate(agentMemoryTestRevalidationEnv{
				store:      store,
				owner:      owner,
				reader:     reader,
				otherOwner: otherOwner,
				library:    library,
				other:      otherLibrary,
				document:   document,
				chunk:      chunk,
				grantID:    grantID,
			})
			require.Empty(t, memory.history(
				context.Background(), store.svc, reader, "all", "session-revalidate",
			))
			restore()
			require.Empty(t, memory.history(
				context.Background(), store.svc, reader, "all", "session-revalidate",
			), "invalidated session history must remain cleared after the source is restored")
		})
	}
}

func TestAgentMemoryClearsWhenValidationCannotRun(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-unavailable")
	owner := store.actor(tenantID, "owner-unavailable")
	library := store.library(owner, "合成不可用库")
	document := store.document(owner, library.ID, "合成不可用制度", 1)
	chunk := store.chunk(document, "合成不可用正文", 1)
	clock := store.now
	memory := agentMemory{now: func() time.Time { return clock }}
	answer := store.answer("合成不可用问题", []types.Knowledge{document}, []types.Chunk{chunk})

	memory.remember(owner, "all", "session-unavailable", answer)
	require.Empty(t, memory.history(context.Background(), nil, owner, "all", "session-unavailable"))
	require.Empty(t, memory.history(
		context.Background(), store.svc, owner, "all", "session-unavailable",
	))

	memory.remember(owner, "all", "session-unavailable", answer)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Empty(t, memory.history(ctx, store.svc, owner, "all", "session-unavailable"))
	require.Empty(t, memory.history(
		context.Background(), store.svc, owner, "all", "session-unavailable",
	))
}

func TestAgentMemoryExpiresAndCapsEntries(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-limits")
	owner := store.actor(tenantID, "owner-limits")
	library := store.library(owner, "合成限制库")
	document := store.document(owner, library.ID, "合成限制制度", 1)
	chunk := store.chunk(document, "合成限制正文", 1)

	base := store.now
	clock := base
	memory := agentMemory{now: func() time.Time { return clock }}
	answer := store.answer("合成过期问题", []types.Knowledge{document}, []types.Chunk{chunk})
	memory.remember(owner, "all", "expire-session", answer)

	clock = base.Add(agentMemoryTTL - time.Second)
	require.NotEmpty(t, memory.history(context.Background(), store.svc, owner, "all", "expire-session"))
	clock = base.Add(agentMemoryTTL)
	require.Empty(t, memory.history(context.Background(), store.svc, owner, "all", "expire-session"))

	clock = base
	memory.remember(owner, "all", "sweep-expired", answer)
	clock = base.Add(agentMemoryTTL + agentMemoryCleanupInterval)
	fresh := answer
	fresh.Question = "合成清理后保留问题"
	memory.remember(owner, "all", "sweep-fresh", fresh)
	references := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, owner, "all", "sweep-fresh",
	))
	require.Equal(t, "合成清理后保留问题", references[0].Question)

	memory.mu.Lock()
	_, expiredRemains := memory.entries[agentMemoryKey{
		TenantID: owner.TenantID, UserID: owner.UserID, Scope: "all", SessionID: "sweep-expired",
	}]
	turnCount := 0
	for _, bucket := range memory.entries {
		turnCount += len(bucket.turns)
	}
	memory.mu.Unlock()
	require.False(t, expiredRemains)
	require.Equal(t, 1, turnCount)

	capacityClock := base
	capped := agentMemory{now: func() time.Time { return capacityClock }}
	for index := 0; index < agentMemoryMaxEntries+12; index++ {
		capacityClock = base.Add(time.Duration(index) * time.Second)
		capacityAnswer := answer
		capacityAnswer.Question = fmt.Sprintf("合成容量问题-%04d", index)
		capped.remember(owner, "all", fmt.Sprintf("capacity-%04d", index), capacityAnswer)
	}

	capped.mu.Lock()
	storedTurns := 0
	for _, bucket := range capped.entries {
		storedTurns += len(bucket.turns)
	}
	_, oldestRemains := capped.entries[agentMemoryKey{
		TenantID: owner.TenantID, UserID: owner.UserID, Scope: "all", SessionID: "capacity-0000",
	}]
	capped.mu.Unlock()
	require.Equal(t, agentMemoryMaxEntries, storedTurns)
	require.False(t, oldestRemains)
	require.Empty(t, capped.history(
		context.Background(), store.svc, owner, "all", "capacity-0000",
	))
	latest := agentMemoryTestParse(t, capped.history(
		context.Background(), store.svc, owner, "all",
		fmt.Sprintf("capacity-%04d", agentMemoryMaxEntries+11),
	))
	require.Equal(t, fmt.Sprintf("合成容量问题-%04d", agentMemoryMaxEntries+11), latest[0].Question)
}

func TestAgentMemoryRejectsIncompleteAndInvalidInput(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-inputs")
	owner := store.actor(tenantID, "owner-inputs")
	library := store.library(owner, "合成输入库")
	document := store.document(owner, library.ID, "合成输入制度", 1)
	chunk := store.chunk(document, "合成输入正文", 1)
	valid := store.answer("合成有效问题", []types.Knowledge{document}, []types.Chunk{chunk})

	partial := valid
	partial.Partial = true
	emptyOutcome := valid
	emptyOutcome.Outcome = ""
	unavailable := valid
	unavailable.Outcome = "unavailable"
	blankQuestion := valid
	blankQuestion.Question = " \n\t "
	conflictingDocument := valid
	conflictingDocument.Documents = append(
		append([]AnswerDocument{}, valid.Documents...),
		AnswerDocument{
			ID:       document.ID,
			KBID:     library.ID,
			Title:    document.Title,
			Revision: document.DocumentRevision + 1,
		},
	)
	conflictingChunk := valid
	conflictingChunk.Citations = append(
		append([]Citation{}, valid.Citations...),
		Citation{
			DocumentID: document.ID,
			ChunkID:    chunk.ID,
			Revision:   chunk.ContentRevision + 1,
		},
	)

	cases := []struct {
		name      string
		actor     Actor
		scope     string
		sessionID string
		answer    Answer
	}{
		{name: "partial answer", actor: owner, scope: "all", sessionID: "rejected", answer: partial},
		{name: "empty outcome", actor: owner, scope: "all", sessionID: "rejected", answer: emptyOutcome},
		{name: "unavailable outcome", actor: owner, scope: "all", sessionID: "rejected", answer: unavailable},
		{name: "blank question", actor: owner, scope: "all", sessionID: "rejected", answer: blankQuestion},
		{name: "zero tenant", actor: Actor{TenantID: 0, UserID: owner.UserID}, scope: "all", sessionID: "rejected", answer: valid},
		{name: "blank user", actor: Actor{TenantID: tenantID, UserID: " "}, scope: "all", sessionID: "rejected", answer: valid},
		{name: "invalid scope", actor: owner, scope: "unexpected", sessionID: "rejected", answer: valid},
		{name: "empty session", actor: owner, scope: "all", sessionID: "", answer: valid},
		{name: "padded session", actor: owner, scope: "all", sessionID: " rejected ", answer: valid},
		{
			name: "oversized session", actor: owner, scope: "all",
			sessionID: strings.Repeat("s", agentMemoryMaxSessionRunes+1), answer: valid,
		},
		{name: "conflicting document", actor: owner, scope: "all", sessionID: "rejected", answer: conflictingDocument},
		{name: "conflicting citation", actor: owner, scope: "all", sessionID: "rejected", answer: conflictingChunk},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var memory agentMemory
			memory.remember(testCase.actor, testCase.scope, testCase.sessionID, testCase.answer)
			memory.mu.Lock()
			stored := 0
			for _, bucket := range memory.entries {
				stored += len(bucket.turns)
			}
			memory.mu.Unlock()
			require.Zero(t, stored)
		})
	}

	related := Answer{
		ID:        "related-answer",
		Question:  "合成关联问题",
		Outcome:   "related",
		Documents: valid.Documents,
	}
	var memory agentMemory
	memory.remember(owner, "all", "valid-session", related)
	references := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, owner, "all", "valid-session",
	))
	require.Len(t, references, 1)
	require.Equal(t, "合成关联问题", references[0].Question)
	require.Equal(t, []string{"合成输入制度"}, references[0].Titles)
}

func TestAgentMemoryConcurrentRememberAndHistory(t *testing.T) {
	store := newAgentMemoryTestStore(t)
	tenantID := store.tenant("tenant-concurrent")
	owner := store.actor(tenantID, "owner-concurrent")
	library := store.library(owner, "合成并发库")
	document := store.document(owner, library.ID, "合成并发制度", 1)
	chunk := store.chunk(document, "合成并发正文", 1)

	const writers = 4
	const writesPerWriter = 25
	const readers = 4
	const readsPerReader = 25
	var memory agentMemory
	var group sync.WaitGroup
	failures := make(chan error, 1024)

	for worker := 0; worker < writers; worker++ {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			for index := 0; index < writesPerWriter; index++ {
				answer := store.answer(
					fmt.Sprintf("并发合成问题-%d-%d", worker, index),
					[]types.Knowledge{document},
					[]types.Chunk{chunk},
				)
				memory.remember(owner, "all", "concurrent-session", answer)
			}
		}(worker)
	}
	for worker := 0; worker < readers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := 0; index < readsPerReader; index++ {
				raw := memory.history(
					context.Background(), store.svc, owner, "all", "concurrent-session",
				)
				if raw == "" {
					continue
				}
				var references []agentMemoryTestReference
				if err := json.Unmarshal([]byte(raw), &references); err != nil {
					failures <- fmt.Errorf("decode concurrent memory: %w", err)
					continue
				}
				if len(references) < 1 || len(references) > agentMemoryMaxTurns {
					failures <- fmt.Errorf("unexpected concurrent history length %d", len(references))
					continue
				}
				for _, reference := range references {
					if !strings.HasPrefix(reference.Question, "并发合成问题-") {
						failures <- fmt.Errorf("unexpected concurrent question %q", reference.Question)
					}
					if len(reference.Titles) != 1 || reference.Titles[0] != "合成并发制度" {
						failures <- fmt.Errorf("unexpected concurrent titles %v", reference.Titles)
					}
				}
			}
		}()
	}
	group.Wait()
	close(failures)
	for failure := range failures {
		require.NoError(t, failure)
	}

	references := agentMemoryTestParse(t, memory.history(
		context.Background(), store.svc, owner, "all", "concurrent-session",
	))
	require.Len(t, references, agentMemoryMaxTurns)
	for _, reference := range references {
		require.True(t, strings.HasPrefix(reference.Question, "并发合成问题-"))
		require.Equal(t, []string{"合成并发制度"}, reference.Titles)
	}
}
