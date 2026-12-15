package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const bankSearchTerm = "跨行清算"

type bankSearchFixture struct {
	db         *gorm.DB
	space      *bankspace.Service
	chunks     interfaces.ChunkService
	router     *gin.Engine
	seq        int
	vectorOnly bool
	nativePG   bool
}

func runBankSearch(t *testing.T, test func(*testing.T, *bankSearchFixture)) {
	t.Helper()
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db, migrate := enrollmentDB(t, engine)
			require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.Knowledge{}, &types.Chunk{},
				&types.KnowledgeTag{}, &types.KnowledgeTagRelation{}, &types.Organization{},
				&types.OrganizationTenantMember{}, &types.KnowledgeBaseShare{}))
			migrate()
			require.NoError(t, db.AutoMigrate(&types.AuditLog{}))
			dir := "sqlite/000064"
			if engine == "postgres" {
				dir = "versioned/000148"
			}
			sql, err := os.ReadFile("../../migrations/" + dir + "_answer_audits.up.sql")
			require.NoError(t, err)
			require.NoError(t, db.Exec(string(sql)).Error)
			require.NoError(t, db.Exec(`CREATE TABLE user_kb_pins
				(tenant_id bigint, user_id varchar(36), kb_id varchar(36), pinned_at timestamp)`).Error)
			test(t, &bankSearchFixture{db: db, space: bankspace.New(db, bankspace.Options{})})
		})
	}
}

func (fixture *bankSearchFixture) routes(t *testing.T, models interfaces.ModelService, engines interfaces.RetrieveEngineRegistry) {
	t.Helper()
	if models == nil {
		models = newEvalModels()
	}
	fixture.space = bankspace.New(fixture.db, bankspace.Options{Models: models})
	enabled := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}
	libraries := repository.NewKnowledgeBaseRepository(fixture.db)
	docs := repository.NewKnowledgeRepository(fixture.db)
	chunks := repository.NewChunkRepository(fixture.db)
	shareRepo := repository.NewKBShareRepository(fixture.db)
	native := service.NewKBShareService(shareRepo, repository.NewOrganizationRepository(fixture.db), libraries, docs, chunks, nil)
	shares := bankspace.WrapShares(native, fixture.space)
	bases := service.NewKnowledgeBaseService(libraries, docs, chunks, shareRepo, shares, models, engines,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	knowledge, err := service.NewKnowledgeService(cfg, docs, nil, bases, nil, nil, nil, chunks, nil, nil,
		nil, nil, nil, models, nil, nil, nil, engines, nil, nil, shares, nil, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	baseHandler := handler.NewKnowledgeBaseHandler(cfg, bases, knowledge, shares, nil, nil, nil, nil, nil, nil)
	docHandler := handler.NewKnowledgeHandler(cfg, knowledge, bases, shares, nil, nil, nil, nil, nil, nil)
	chunkService := service.NewChunkService(chunks, docs, libraries, models, engines, nil, nil, nil)
	fixture.chunks = chunkService
	chunkHandler := handler.NewChunkHandler(chunkService, knowledge)
	guards := newRBACGuards(cfg, baseHandler, docHandler, chunkHandler, nil, bases, knowledge, chunkService, shares)
	guards.installBankSpace(fixture.space)
	fixture.router = gin.New()
	fixture.router.Use(middleware.ErrorHandler())
	api := fixture.router.Group("/api/v1")
	fixture.space.RegisterSearch(api, bases, knowledge, bankSearchAudit, chunkService)
	RegisterKnowledgeRoutes(api, docHandler, guards)
	RegisterChunkRoutes(api, chunkHandler, guards)
	RegisterKnowledgeBaseRoutes(api, baseHandler, guards)
	fixture.space.Register(api)
}

func (fixture *bankSearchFixture) user(t *testing.T, name string, admin bool) bankspace.Actor {
	t.Helper()
	engine := fixture.retrieverEngine()
	tenant := types.Tenant{
		Name: name + "的个人资料", Status: "active",
		RetrieverEngines: types.RetrieverEngines{Engines: []types.RetrieverEngineParams{
			{RetrieverEngineType: engine, RetrieverType: types.VectorRetrieverType},
			{RetrieverEngineType: engine, RetrieverType: types.KeywordsRetrieverType},
		}},
	}
	require.NoError(t, fixture.db.Create(&tenant).Error)
	user := types.User{ID: uuid.NewString(), Username: name, Email: name + "@example.invalid",
		TenantID: tenant.ID, PasswordHash: "unused", IsActive: true, IsSystemAdmin: admin}
	require.NoError(t, fixture.db.Create(&user).Error)
	require.NoError(t, fixture.db.Create(&types.TenantMember{
		TenantID: tenant.ID, UserID: user.ID, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive,
	}).Error)
	return bankspace.Actor{TenantID: tenant.ID, UserID: user.ID}
}

func (fixture *bankSearchFixture) library(t *testing.T, owner bankspace.Actor, name string) *types.KnowledgeBase {
	t.Helper()
	base := &types.KnowledgeBase{ID: uuid.NewString(), TenantID: owner.TenantID, CreatorID: owner.UserID,
		Name: name, Type: types.KnowledgeBaseTypeDocument, EmbeddingModelID: "synthetic-embedding",
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: !fixture.vectorOnly}}
	require.NoError(t, fixture.db.Create(base).Error)
	return base
}

func (fixture *bankSearchFixture) document(t *testing.T, base *types.KnowledgeBase, title string, control types.DocumentControl) *types.Knowledge {
	t.Helper()
	fixture.seq++
	doc := &types.Knowledge{
		TenantID: base.TenantID, KnowledgeBaseID: base.ID, KnowledgeBaseName: base.Name,
		Type: "file", Title: title, FileName: title + ".pdf", FileType: "pdf",
		ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled", DocumentControl: control,
		CreatedAt: time.Date(2025, 1, 1, 0, fixture.seq, 0, 0, time.UTC),
	}
	require.NoError(t, fixture.db.Create(doc).Error)
	return doc
}

func (fixture *bankSearchFixture) grant(t *testing.T, owner bankspace.Actor, base *types.KnowledgeBase, subject, id string, level bankspace.Level) string {
	t.Helper()
	grant, err := fixture.space.AddGrant(t.Context(), owner, base.ID, bankspace.GrantInput{
		SubjectType: subject, SubjectID: id, Level: level,
	})
	require.NoError(t, err)
	return grant.ID
}

func (fixture *bankSearchFixture) request(t *testing.T, actor bankspace.Actor, path string, body any, status int) []byte {
	t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	return fixture.requestMethod(t, actor, method, path, body, status)
}

func (fixture *bankSearchFixture) requestMethod(t *testing.T, actor bankspace.Actor, method, path string, body any, status int) []byte {
	t.Helper()
	response := fixture.serve(t, actor, method, path, body, nil)
	require.Equal(t, status, response.Code, "%s %s\n%s", method, path, response.Body.String())
	return response.Body.Bytes()
}

func (fixture *bankSearchFixture) requestContext(t *testing.T, actor bankspace.Actor) context.Context {
	t.Helper()
	tenant := &types.Tenant{ID: actor.TenantID}
	engine := fixture.retrieverEngine()
	tenant.RetrieverEngines.Engines = []types.RetrieverEngineParams{
		{RetrieverEngineType: engine, RetrieverType: types.VectorRetrieverType},
		{RetrieverEngineType: engine, RetrieverType: types.KeywordsRetrieverType},
	}
	ctx := types.WithCaller(t.Context(), types.Caller{TenantID: actor.TenantID, UserID: actor.UserID, Role: types.TenantRoleContributor})
	ctx = types.WithExecutionTenant(ctx, actor.TenantID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	ctx = context.WithValue(ctx, types.UserIDContextKey, actor.UserID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func (fixture *bankSearchFixture) retrieverEngine() types.RetrieverEngineType {
	if fixture.nativePG {
		return types.PostgresRetrieverEngineType
	}
	return types.SQLiteRetrieverEngineType
}

func (fixture *bankSearchFixture) serve(
	t *testing.T,
	actor bankspace.Actor,
	method, path string,
	body any,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequestWithContext(fixture.requestContext(t, actor), method, "/api/v1"+path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	fixture.router.ServeHTTP(response, req)
	return response
}

func (fixture *bankSearchFixture) titles(t *testing.T, actor bankspace.Actor, want ...*types.Knowledge) {
	t.Helper()
	for offset := 0; offset <= len(want); offset++ {
		path := fmt.Sprintf("/knowledge/search?keyword=%s&offset=%d&limit=1", url.QueryEscape(bankSearchTerm), offset)
		raw := fixture.request(t, actor, path, nil, http.StatusOK)
		var page struct {
			Success bool              `json:"success"`
			Data    []types.Knowledge `json:"data"`
			Total   *int              `json:"total"`
			HasMore *bool             `json:"has_more"`
		}
		require.NoError(t, json.Unmarshal(raw, &page))
		require.True(t, page.Success)
		require.NotNil(t, page.Total)
		require.NotNil(t, page.HasMore)
		require.Equal(t, len(want), *page.Total, "offset %d", offset)
		require.Equal(t, offset+1 < len(want), *page.HasMore, "offset %d", offset)
		if offset == len(want) {
			require.Empty(t, page.Data)
			continue
		}
		require.Len(t, page.Data, 1)
		got, expected := page.Data[0], want[offset]
		require.Equal(t, expected.ID, got.ID)
		require.Equal(t, expected.Title, got.Title)
		require.Equal(t, expected.KnowledgeBaseID, got.KnowledgeBaseID)
		require.Equal(t, expected.KnowledgeBaseName, got.KnowledgeBaseName)
	}
}

type bankToolCapability struct {
	KBID           string   `json:"kb_id"`
	AllowedActions []string `json:"allowed_actions"`
	AvailableModes []string `json:"available_modes"`
	ReadScope      string   `json:"read_scope"`
	OutputPolicy   struct {
		ExcerptOnly bool `json:"excerpt_only"`
	} `json:"output_policy"`
}

func TestBankRegressionToolScope(t *testing.T) {
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		fixture.routes(t, newEvalModels(), nil)
		owner := fixture.user(t, "owner", false)
		searcher := fixture.user(t, "searcher", false)
		reader := fixture.user(t, "reader", false)
		base := fixture.library(t, owner, "清算制度")
		doc := fixture.document(t, base, bankSearchTerm+"操作细则", types.DocumentControl{})
		require.NoError(t, fixture.db.Create(&types.Chunk{
			ID: uuid.NewString(), TenantID: base.TenantID, KnowledgeBaseID: base.ID, KnowledgeID: doc.ID,
			Content: "跨行清算须在十六时前完成。", ChunkType: types.ChunkTypeText, IsEnabled: true, IndexStatus: "ready",
		}).Error)
		searchGrant := fixture.grant(t, owner, base, bankspace.SubjectUser, searcher.UserID, bankspace.LevelSearchOnly)
		fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)

		_, err := fixture.space.NewWebToolScope(context.Background(), reader, "all")
		require.ErrorIs(t, err, bankspace.ErrForbidden)

		open := func(actor bankspace.Actor) (context.Context, *bankspace.ToolSession) {
			t.Helper()
			ctx := fixture.requestContext(t, actor)
			scope, scopeErr := fixture.space.NewWebToolScope(ctx, actor, "all")
			require.NoError(t, scopeErr)
			return ctx, bankspace.NewToolSession(scope, fixture.chunks)
		}
		capabilities := func(session *bankspace.ToolSession, ctx context.Context) (bankspace.ToolResult, []bankToolCapability) {
			t.Helper()
			result := session.Run(ctx, "list_knowledge_bases", "{}")
			raw, marshalErr := json.Marshal(result.Items)
			require.NoError(t, marshalErr)
			var items []bankToolCapability
			require.NoError(t, json.Unmarshal(raw, &items))
			return result, items
		}

		readerCtx, readerSession := open(reader)
		result, items := capabilities(readerSession, readerCtx)
		require.Equal(t, "ok", result.Status)
		require.Len(t, items, 1)
		require.NotEmpty(t, items[0].KBID)
		require.NotEqual(t, base.ID, items[0].KBID)
		require.ElementsMatch(t, []string{
			bankspace.ToolActionListDocuments, bankspace.ToolActionSearchKnowledge, bankspace.ToolActionReadDocument,
		}, items[0].AllowedActions)
		require.Equal(t, bankspace.ToolReadScopeContext, items[0].ReadScope)
		require.False(t, items[0].OutputPolicy.ExcerptOnly)

		searcherCtx, searcherSession := open(searcher)
		result, items = capabilities(searcherSession, searcherCtx)
		require.Equal(t, "ok", result.Status)
		require.Len(t, items, 1)
		require.ElementsMatch(t, []string{
			bankspace.ToolActionListDocuments, bankspace.ToolActionSearchKnowledge,
		}, items[0].AllowedActions)
		require.Equal(t, bankspace.ToolReadScopeExcerpt, items[0].ReadScope)
		require.True(t, items[0].OutputPolicy.ExcerptOnly)

		require.NoError(t, fixture.space.DeleteGrant(t.Context(), owner, base.ID, searchGrant))
		result, items = capabilities(searcherSession, searcherCtx)
		require.Equal(t, "empty", result.Status)
		require.Empty(t, items)
	})
}

func TestBankRegressionTitleSearch(t *testing.T) {
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		fixture.routes(t, nil, nil)
		owner := fixture.user(t, "owner", false)
		employee := fixture.user(t, "employee", false)
		searcher := fixture.user(t, "searcher", false)
		reader := fixture.user(t, "reader", false)
		editor := fixture.user(t, "editor", false)
		manager := fixture.user(t, "manager", false)
		admin := fixture.user(t, "admin", true)
		base := fixture.library(t, owner, "清算制度")
		first := fixture.document(t, base, bankSearchTerm+"操作规程", types.DocumentControl{})
		second := fixture.document(t, base, bankSearchTerm+"复核规程", types.DocumentControl{
			DocumentFeatures: types.RequireReview, DocumentState: types.DocApproved,
		})
		draft := fixture.document(t, base, bankSearchTerm+"应用草稿", types.DocumentControl{})
		require.NoError(t, fixture.db.Model(draft).Updates(map[string]any{"parse_status": "draft", "enable_status": "disabled"}).Error)
		fixture.document(t, base, "假日值班表", types.DocumentControl{})
		fixture.document(t, base, bankSearchTerm+"待复核版", types.DocumentControl{
			DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
		})
		fixture.document(t, base, bankSearchTerm+"历史版", types.DocumentControl{
			DocumentFeatures: types.ManageDates, DocumentState: types.DocApproved, ValidThrough: "2001-01-01",
		})
		private := fixture.library(t, owner, "个人备忘")
		memo := fixture.document(t, private, bankSearchTerm+"个人备忘", types.DocumentControl{})
		fixture.titles(t, owner, memo, second, first)
		fixture.grant(t, owner, base, bankspace.SubjectUser, searcher.UserID, bankspace.LevelSearchOnly)
		fixture.grant(t, owner, base, bankspace.SubjectUser, editor.UserID, bankspace.LevelEdit)
		ctx := t.Context()
		department, err := fixture.space.AddDepartment(ctx, admin, "合成清算部")
		require.NoError(t, err)
		for _, member := range []bankspace.Actor{reader, manager} {
			_, err = fixture.space.UpdateMember(ctx, admin, member.UserID, &department.ID, nil)
			require.NoError(t, err)
		}
		_, err = fixture.space.SetDepartmentAdmins(ctx, admin, department.ID, []string{manager.UserID})
		require.NoError(t, err)
		application, err := fixture.space.RequestShare(ctx, owner, base.ID, bankspace.ShareRequestInput{
			Target: bankspace.SpaceDepartment, DepartmentID: department.ID, Level: bankspace.LevelRead,
		})
		require.NoError(t, err)
		fixture.titles(t, manager)
		_, err = fixture.space.Decide(ctx, manager, bankspace.KindDepartmentShare, application.ID, true, bankspace.ApproveInput{})
		require.NoError(t, err)
		for _, role := range []struct {
			name  string
			actor bankspace.Actor
			level bankspace.Level
		}{
			{"search_only", searcher, bankspace.LevelSearchOnly},
			{"reader", reader, bankspace.LevelRead},
			{"editor", editor, bankspace.LevelEdit},
			{"department_admin", manager, bankspace.LevelRead},
			{"employee", employee, bankspace.LevelNone},
			{"system_admin", admin, bankspace.LevelNone},
		} {
			t.Run(role.name, func(t *testing.T) {
				access, err := fixture.space.Effective(t.Context(), role.actor.UserID, base.ID)
				require.NoError(t, err)
				require.Equal(t, role.level, access.Level)
				if role.level == bankspace.LevelNone {
					fixture.titles(t, role.actor)
					return
				}
				fixture.titles(t, role.actor, second, first)
				path := "/knowledge/" + second.ID
				if role.level == bankspace.LevelSearchOnly {
					for _, suffix := range []string{"", "/preview", "/download"} {
						raw := fixture.request(t, role.actor, path+suffix, nil, http.StatusForbidden)
						require.Contains(t, string(raw), "bank_space_level")
					}
					return
				}
				raw := fixture.request(t, role.actor, path, nil, http.StatusOK)
				require.Contains(t, string(raw), second.Title)
				if role.level == bankspace.LevelRead {
					fixture.request(t, role.actor, path+"/download", nil, http.StatusForbidden)
				}
			})
		}
	})
}

func TestBankRegressionReaderFields(t *testing.T) {
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		fixture.routes(t, nil, nil)
		owner := fixture.user(t, "owner", false)
		searcher := fixture.user(t, "searcher", false)
		base := fixture.library(t, owner, "清算操作")
		doc := fixture.document(t, base, bankSearchTerm+"须知", types.DocumentControl{})
		draft := fixture.document(t, base, bankSearchTerm+"未定稿", types.DocumentControl{})
		for _, item := range []*types.Knowledge{doc, draft} {
			item.Type = types.KnowledgeTypeManual
			item.FilePath = "private-path"
			item.Description = "private-description"
			status := types.ManualKnowledgeStatusPublish
			if item.ID == draft.ID {
				status = types.ManualKnowledgeStatusDraft
				item.FolderPath = "private-folder"
			}
			require.NoError(t, item.SetManualMetadata(types.NewManualKnowledgeMetadata("private-body", status, 1)))
			require.NoError(t, fixture.db.Save(item).Error)
		}
		fixture.grant(t, owner, base, bankspace.SubjectUser, searcher.UserID, bankspace.LevelSearchOnly)
		list := "/knowledge-bases/" + base.ID + "/knowledge"
		batch := "/knowledge/batch?ids=" + doc.ID + "&ids=" + draft.ID
		for _, path := range []string{list, batch, batch + "&kb_id=" + base.ID, "/knowledge/search?query=" + url.QueryEscape(bankSearchTerm)} {
			raw := string(fixture.request(t, searcher, path, nil, http.StatusOK))
			require.Contains(t, raw, doc.Title, path)
			require.NotContains(t, raw, draft.Title, path)
			require.NotContains(t, raw, "private-", path)
		}
		raw := string(fixture.request(t, searcher, list+"/folders", nil, http.StatusOK))
		require.Contains(t, raw, `"total_document_count":1`)
		require.NotContains(t, raw, "private-folder")
		require.Contains(t, string(fixture.request(t, owner, list+"/folders", nil, http.StatusOK)), `"total_document_count":2`)
		require.Contains(t, string(fixture.request(t, owner, list, nil, http.StatusOK)), "private-body")
		reader := fixture.user(t, "reader", false)
		fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
		require.NoError(t, fixture.db.Create(&bankspace.Governance{
			KBID: base.ID, TenantID: base.TenantID, Revision: 1, Output: true, RestrictDownload: true,
		}).Error)
		for _, path := range []string{list, batch, "/knowledge/" + doc.ID, "/knowledge/search?query=" + url.QueryEscape(bankSearchTerm)} {
			raw := string(fixture.request(t, reader, path, nil, http.StatusOK))
			require.Contains(t, raw, doc.Title, path)
			require.NotContains(t, raw, "private-body", path)
			require.NotContains(t, raw, "private-path", path)
		}
		require.Contains(t, string(fixture.request(t, owner, "/knowledge/"+doc.ID, nil, http.StatusOK)), "private-body")
		block := &types.Chunk{ID: uuid.NewString(), KnowledgeID: draft.ID, KnowledgeBaseID: base.ID,
			TenantID: base.TenantID, ChunkType: types.ChunkTypeText, Content: "private-body", IsEnabled: true, IndexStatus: "ready"}
		require.NoError(t, fixture.db.Create(block).Error)
		for _, path := range []string{"/knowledge/" + draft.ID, "/chunks/" + draft.ID, "/chunks/by-id/" + block.ID} {
			raw := fixture.request(t, reader, path, nil, http.StatusNotFound)
			require.NotContains(t, string(raw), "private-body", path)
		}
		var events []types.AuditLog
		require.NoError(t, fixture.db.Where("action = ? AND actor_user_id = ?", "bank.search", searcher.UserID).Find(&events).Error)
		require.Len(t, events, 1)
		require.Equal(t, "/api/v1/knowledge/search", events[0].RequestPath)
		require.Equal(t, types.AuditOutcomeSuccess, events[0].Outcome)
		payload, err := json.Marshal(events)
		require.NoError(t, err)
		require.NotContains(t, string(payload), bankSearchTerm)
		require.NotContains(t, string(payload), "private-")
	})
}

func TestBankRegressionTitleGrantChanges(t *testing.T) {
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		fixture.routes(t, nil, nil)
		ctx := t.Context()
		owner := fixture.user(t, "owner", false)
		reader := fixture.user(t, "reader", false)
		admin := fixture.user(t, "admin", true)
		base := fixture.library(t, owner, "清算操作")
		doc := fixture.document(t, base, bankSearchTerm+"操作手册", types.DocumentControl{})
		personal := fixture.library(t, reader, "我的笔记")
		note := fixture.document(t, personal, bankSearchTerm+"核对清单", types.DocumentControl{})
		fixture.titles(t, reader, note)
		group, err := fixture.space.CreateGroup(ctx, owner, "清算轮岗组")
		require.NoError(t, err)
		require.NoError(t, fixture.space.AddGroupMember(ctx, owner, group.ID, reader.UserID, "member"))
		fixture.grant(t, owner, base, bankspace.SubjectGroup, group.ID, bankspace.LevelRead)
		direct := fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelEdit)
		check := func(level bankspace.Level, preview, download bool) {
			t.Helper()
			access, err := fixture.space.MyAccess(ctx, reader, base.ID)
			require.NoError(t, err)
			require.Equal(t, level, access.Level)
			require.Equal(t, preview, access.CanPreview)
			require.Equal(t, download, access.CanDownload)
			fixture.titles(t, reader, note, doc)
		}
		check(bankspace.LevelEdit, true, true)
		searchOnly := bankspace.LevelSearchOnly
		_, err = fixture.space.UpdateGrant(ctx, owner, base.ID, direct, bankspace.GrantPatch{Level: &searchOnly})
		require.NoError(t, err)
		check(bankspace.LevelRead, true, false)
		require.NoError(t, fixture.space.RemoveGroupMember(ctx, owner, group.ID, reader.UserID))
		check(bankspace.LevelSearchOnly, false, false)
		require.NoError(t, fixture.space.DeleteGrant(ctx, owner, base.ID, direct))
		fixture.titles(t, reader, note)

		request, err := fixture.space.RequestShare(ctx, owner, base.ID, bankspace.ShareRequestInput{
			Target: bankspace.SpacePlaza, Level: bankspace.LevelRead, Category: "操作手册",
		})
		require.NoError(t, err)
		fixture.titles(t, reader, note)
		_, err = fixture.space.Decide(ctx, admin, bankspace.KindPlazaPublish, request.ID, true, bankspace.ApproveInput{})
		require.NoError(t, err)
		check(bankspace.LevelRead, true, false)
		fixture.titles(t, admin, doc)
		active := false
		_, err = fixture.space.UpdateMember(ctx, admin, reader.UserID, nil, &active)
		require.NoError(t, err)
		_, err = fixture.space.Overview(ctx, reader)
		require.ErrorIs(t, err, bankspace.ErrForbidden)
		shared, err := fixture.space.ForeignLibraries(ctx, reader.UserID, bankspace.LevelSearchOnly)
		require.NoError(t, err)
		require.Empty(t, shared)
	})
}

func TestBankRegressionVisibleCounts(t *testing.T) {
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		fixture.routes(t, nil, nil)
		owner := fixture.user(t, "owner", false)
		reader := fixture.user(t, "reader", false)
		base := fixture.library(t, owner, "清算指南")
		visible := fixture.document(t, base, bankSearchTerm+"操作指南", types.DocumentControl{})
		schedule := fixture.document(t, base, "营业时间表", types.DocumentControl{})
		fixture.document(t, base, bankSearchTerm+"送审稿", types.DocumentControl{
			DocumentFeatures: types.RequireReview, DocumentState: types.DocReview,
		})
		fixture.document(t, base, bankSearchTerm+"已替代版", types.DocumentControl{
			DocumentFeatures: types.ManageVersions, DocumentState: types.DocApproved, ReplacedOn: "2001-01-01",
		})
		fixture.grant(t, owner, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelRead)
		fixture.titles(t, reader, visible)
		var documents struct {
			Total int               `json:"total"`
			Data  []types.Knowledge `json:"data"`
		}
		path := "/knowledge-bases/" + base.ID
		raw := fixture.request(t, reader, path+"/knowledge?page=1&page_size=10", nil, http.StatusOK)
		require.NoError(t, json.Unmarshal(raw, &documents))
		require.Equal(t, 2, documents.Total)
		require.Len(t, documents.Data, 2)
		require.ElementsMatch(t, []string{schedule.ID, visible.ID}, []string{documents.Data[0].ID, documents.Data[1].ID})
		var detail struct {
			Data struct {
				ID    string `json:"id"`
				Count int    `json:"knowledge_count"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(fixture.request(t, reader, path, nil, http.StatusOK), &detail))
		require.Equal(t, base.ID, detail.Data.ID)
		assert.Equal(t, documents.Total, detail.Data.Count, "library detail counts visible documents")
		overview, err := fixture.space.Overview(t.Context(), reader)
		require.NoError(t, err)
		require.Equal(t, 1, overview.Personal.Total)
		require.Len(t, overview.Personal.Items, 1)
		require.Equal(t, base.ID, overview.Personal.Items[0].KBID)
		assert.EqualValues(t, documents.Total, overview.Personal.Items[0].DocumentCount, "overview counts visible documents")
		page, err := fixture.space.Libraries(t.Context(), reader, bankspace.ListQuery{Space: bankspace.SpacePersonal})
		require.NoError(t, err)
		require.EqualValues(t, 1, page.Total)
		require.Len(t, page.Items, 1)
		require.Equal(t, base.ID, page.Items[0].KBID)
		assert.EqualValues(t, documents.Total, page.Items[0].DocumentCount, "library list counts visible documents")
	})
}
