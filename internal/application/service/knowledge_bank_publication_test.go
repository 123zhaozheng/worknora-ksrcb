package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"
)

type bankTestQueue struct {
	task *asynq.Task
	sent int
}

func (q *bankTestQueue) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.sent++
	if q.sent == 1 {
		return nil, errors.New("synthetic enqueue unavailable")
	}
	q.task = task
	return &asynq.TaskInfo{ID: "synthetic-task"}, nil
}

func TestBankPublicationStagedIntoNativeQueue(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bank-native.sqlite")), &gorm.Config{Logger: glog.Discard})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}, &types.Knowledge{}))
	for _, name := range []string{"000055_bank_publication.up.sql", "000056_bank_publication_text_source.up.sql"} {
		schema, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "sqlite", name))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(schema)).Error)
	}
	tenant := uint64(79)
	a, r, kb := uuid.NewString(), uuid.NewString(), uuid.NewString()
	kbRow := types.KnowledgeBase{ID: kb, TenantID: tenant, Name: "fixture", Type: types.KnowledgeBaseTypeDocument}
	require.NoError(t, db.Create(&kbRow).Error)

	ctx := context.Background()
	readCtx := types.WithCaller(ctx, types.Caller{TenantID: tenant, UserID: r, Role: types.TenantRoleContributor})
	grant, err := access.ResolveKB(readCtx, access.KBRequest{Caller: types.CallerFromContext(readCtx)}, &kbRow, types.OrgRoleEditor, nil, nil)
	require.NoError(t, err)
	readCtx = grant.Context(readCtx)
	sca := bankpublication.Scope{TenantID: tenant, KBID: kb, ActorID: a}
	scr := bankpublication.Scope{TenantID: tenant, KBID: kb, ActorID: r}

	queue := &bankTestQueue{}
	svc := &knowledgeService{task: queue}
	svc.SetBankIngestionDB(db)
	svc.SetBankIngestionControl(func(_ context.Context, t uint64, id string) (bool, error) { return t == tenant && id == kb, nil })
	if _, err := svc.CreateKnowledgeFromManual(readCtx, kb, &types.ManualKnowledgePayload{Content: "should be denied by admission", Title: "fixture"}, types.ChannelWeb); err == nil {
		t.Fatal("controlled native authoring was not refused before repository use")
	}
	store := bankpublication.Store{DB: db, Authorize: func(_ context.Context, _ *gorm.DB, sc bankpublication.Scope, p bankpublication.Permission) error {
		if (sc == sca && p == bankpublication.AuthorPermission) || (sc == scr && p == bankpublication.ReviewPermission) {
			return nil
		}
		return bankpublication.ErrDenied
	}}
	const example = "Synthetic approved plain-text body."
	file, err := bankpublication.ValidateTextFile("signed-fixture.md", "text/markdown", []byte(example))
	require.NoError(t, err)
	row, fresh, err := store.CreateFile(ctx, sca, uuid.NewString(), bankpublication.DraftInput{
		Title: "Controlled fixture", ReviewerID: r,
	}, file)
	require.NoError(t, err)
	require.True(t, fresh)
	require.ErrorIs(t, svc.DispatchBankPublication(readCtx, store, scr, row.RecordID, row.Number), bankpublication.ErrMissing)
	require.Zero(t, queue.sent)
	var n int64
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&n).Error)
	require.Zero(t, n)

	row, err = store.Apply(ctx, sca, row.RecordID, row.Number, row.Revision, bankpublication.Submit, "")
	require.NoError(t, err)
	row, err = store.Apply(ctx, scr, row.RecordID, row.Number, row.Revision, bankpublication.Approve, "")
	require.NoError(t, err)

	// First queue attempt holds a durable prepared row even on enqueue failure.
	require.Error(t, svc.DispatchBankPublication(readCtx, store, scr, row.RecordID, row.Number))
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&n).Error)
	require.Equal(t, int64(1), n)
	require.NoError(t, svc.DispatchBankPublication(readCtx, store, scr, row.RecordID, row.Number))
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&n).Error)
	require.Equal(t, int64(1), n)
	var doc types.Knowledge
	require.NoError(t, db.First(&doc, "id = ?", row.NativeID).Error)
	require.Empty(t, doc.FilePath)
	require.NotContains(t, string(doc.Metadata), "signed-fixture.md")
	require.NotContains(t, string(doc.Metadata), example)
	require.Equal(t, types.TypeManualProcess, queue.task.Type())
	require.False(t, strings.Contains(string(queue.task.Payload()), example))
	var payload types.ManualProcessPayload
	require.NoError(t, json.Unmarshal(queue.task.Payload(), &payload))
	require.Equal(t, row.NativeID, payload.KnowledgeID)
	require.Empty(t, payload.Content)
	text, indexable, err := bankpublication.IndexableText(ctx, db, tenant, kb, row.NativeID)
	require.NoError(t, err)
	require.True(t, indexable)
	require.Equal(t, example, text)

	_, err = store.Apply(ctx, sca, row.RecordID, row.Number, row.Revision, bankpublication.Withdraw, "withdraw fixture")
	require.NoError(t, err)
	text, indexable, err = bankpublication.IndexableText(ctx, db, tenant, kb, row.NativeID)
	require.NoError(t, err)
	require.False(t, indexable)
	require.Empty(t, text)
}
