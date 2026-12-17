package bankspace

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func addPlazaFile(t *testing.T, f *fixture, owner Actor, kb, title string) *types.Knowledge {
	t.Helper()
	doc := &types.Knowledge{TenantID: owner.TenantID, KnowledgeBaseID: kb, Type: "file", Title: title, ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled", FileHash: "demo:" + title}
	require.NoError(t, f.db.Create(doc).Error)
	return doc
}

func plazaCount(t *testing.T, f *fixture, viewer Actor, kb string, want int) {
	t.Helper()
	ctx := retrievalWebContext(t, viewer, viewer.TenantID)
	page, err := f.svc.Libraries(ctx, viewer, ListQuery{Space: SpacePlaza})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.EqualValues(t, want, page.Items[0].DocumentCount)
	lookup := &shareLookup{space: f.svc}
	n, err := lookup.ReaderDocumentCount(ctx, kb)
	require.NoError(t, err)
	require.EqualValues(t, want, n)
	ctx = types.WithDocumentFilter(ctx, lookup)
	err = f.db.WithContext(ctx).Model(&types.Knowledge{}).Scopes(types.FilterDocuments("knowledges.")).Where("knowledge_base_id=?", kb).Count(&n).Error
	require.NoError(t, err)
	require.EqualValues(t, want, n)
}

func TestPlazaBatchLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o, a, r := f.user("owner", false), f.user("admin", true), f.user("reader", false)
	kb := f.kb(o, "汇款制度")
	first := addPlazaFile(t, f, o, kb, "跨行汇款操作指引")
	other := addPlazaFile(t, f, o, kb, "柜面大额汇款复核单")
	choices := func() []PlazaDocument {
		docs, err := f.svc.PlazaDocuments(ctx, o, kb)
		require.NoError(t, err)
		return docs
	}
	submit := func(docs []PlazaDocument) (*ShareRequest, error) {
		return f.svc.RequestShare(ctx, o, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelRead, Documents: docs, Category: "业务制度"})
	}
	decide := func(id string, approve bool) error {
		_, err := f.svc.Decide(ctx, a, KindPlazaPublish, id, approve, ApproveInput{Comment: "核对版本"})
		return err
	}
	_, err := f.svc.PlazaDocuments(ctx, r, kb)
	require.ErrorIs(t, err, ErrForbidden)
	docs := choices()
	require.Len(t, docs, 2)
	_, err = submit(nil)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = submit([]PlazaDocument{docs[0], docs[0]})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = submit([]PlazaDocument{docs[0], {ID: "unavailable"}})
	require.ErrorIs(t, err, ErrConflict)
	req, err := submit(docs)
	require.NoError(t, err)
	require.Len(t, req.Documents, 2)
	todo, err := f.svc.Approvals(ctx, a, "todo", "", "")
	require.NoError(t, err)
	require.Equal(t, 1, todo.Counts.PlazaPublish)
	require.Len(t, todo.Items, 1)
	before := addPlazaFile(t, f, o, kb, "审批中追加")
	require.NoError(t, decide(req.ID, true))
	after := addPlazaFile(t, f, o, kb, "审批后追加")
	plazaCount(t, f, r, kb, 2)
	plazaCount(t, f, o, kb, 4)
	web := retrievalWebContext(t, r, o.TenantID)
	lookup := &shareLookup{space: f.svc}
	filter := lookup.ReaderFilter(web)
	require.True(t, filter.Allows(first))
	require.True(t, filter.Allows(other))
	require.False(t, filter.Allows(before))
	require.False(t, filter.Allows(after))
	visible, _, err := f.svc.currentSources(web, []string{first.ID, after.ID}, nil)
	require.NoError(t, err)
	require.Contains(t, visible, first.ID)
	require.NotContains(t, visible, after.ID)
	got, err := f.svc.LibraryAccess(ctx, r, kb)
	require.NoError(t, err)
	require.Nil(t, got.PlazaRequest)
	docs = choices()
	require.Len(t, docs, 2)
	req2, err := submit(docs)
	require.NoError(t, err)
	require.NotEqual(t, req.ID, req2.ID)
	require.NoError(t, decide(req2.ID, false))
	plazaCount(t, f, r, kb, 2)
	req3, err := submit(docs)
	require.NoError(t, err)
	require.NoError(t, f.db.Model(after).Update("document_revision", 1).Error)
	require.ErrorIs(t, decide(req3.ID, true), ErrConflict)
	plazaCount(t, f, r, kb, 2)
	_, err = f.svc.Withdraw(ctx, o, req3.ID)
	require.NoError(t, err)
	req4, err := submit(choices()[:1])
	require.NoError(t, err)
	require.NoError(t, decide(req4.ID, true))
	plazaCount(t, f, r, kb, 3)
	require.NoError(t, f.db.Model(first).UpdateColumn("updated_at", first.UpdatedAt.Add(time.Minute)).Error)
	plazaCount(t, f, r, kb, 2)
	require.False(t, filter.Allows(first))
	access, err := f.svc.LibraryAccess(ctx, o, kb)
	require.NoError(t, err)
	require.Len(t, access.Grants, 1)
	require.NoError(t, f.svc.DeleteGrant(ctx, o, kb, access.Grants[0].ID))
	require.Equal(t, LevelNone, f.level(r, kb).Level)
	require.Len(t, choices(), 4)
	req5, err := submit(choices()[:1])
	require.NoError(t, err)
	require.NoError(t, decide(req5.ID, true))
	plazaCount(t, f, r, kb, 1)
	_, err = f.svc.AddGrant(ctx, o, kb, GrantInput{SubjectType: SubjectUser, SubjectID: r.UserID, Level: LevelRead})
	require.NoError(t, err)
	plazaCount(t, f, r, kb, 4)
}

func TestPlazaLegacyMigration(t *testing.T) {
	f := newFixture(t)
	owner, reader := f.user("owner", false), f.user("reader", false)
	kb := f.kb(owner, "存量")
	f.grant(kb, owner, SubjectPlaza, plazaSubjectID, LevelRead, true, false)
	addPlazaFile(t, f, owner, kb, "存量资料")
	pending := addPlazaFile(t, f, owner, kb, "待审资料")
	require.NoError(t, f.db.Model(pending).UpdateColumn("document_state", types.DocReview).Error)
	require.NoError(t, f.db.Exec("DROP TABLE bank_plaza_batch_items").Error)
	require.NoError(t, f.db.Exec("ALTER TABLE bank_share_requests DROP COLUMN plaza_grant_id").Error)
	up, err := os.ReadFile("../../migrations/sqlite/000071_bank_plaza_batches.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(up)).Error)
	addPlazaFile(t, f, owner, kb, "后续资料")
	require.NoError(t, f.db.Model(pending).UpdateColumn("document_state", types.DocApproved).Error)
	plazaCount(t, f, reader, kb, 0)
	var n int64
	require.NoError(t, f.db.Table("bank_plaza_batch_items").Count(&n).Error)
	require.Zero(t, n)
	var old grantRow
	require.NoError(t, f.db.Where("kb_id=? AND subject_type=?", kb, SubjectPlaza).First(&old).Error)
	direct := f.user("direct", false)
	f.grant(kb, owner, SubjectUser, direct.UserID, LevelSearchOnly, false, false)
	require.Equal(t, LevelSearchOnly, f.level(direct, kb).Level)
	plazaCount(t, f, direct, kb, 3)
	ctx := context.Background()
	docs, err := f.svc.PlazaDocuments(ctx, owner, kb)
	require.NoError(t, err)
	require.Len(t, docs, 3)
	req, err := f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelRead, Documents: docs[:1]})
	require.NoError(t, err)
	require.True(t, req.IsAppend)
	_, err = f.svc.Decide(ctx, f.user("admin", true), KindPlazaPublish, req.ID, true, ApproveInput{})
	require.NoError(t, err)
	plazaCount(t, f, reader, kb, 1)
	require.NoError(t, f.db.Table("bank_plaza_batch_items").Where("grant_id=?", old.ID).Count(&n).Error)
	require.EqualValues(t, 1, n)
	down, err := os.ReadFile("../../migrations/sqlite/000071_bank_plaza_batches.down.sql")
	require.NoError(t, err)
	require.Error(t, f.db.Exec(string(down)).Error)
	plazaCount(t, f, reader, kb, 1)
}

func TestPlazaIndependentLowerGrants(t *testing.T) {
	f := newFixture(t)
	owner, reader, searcher := f.user("owner", false), f.user("reader", false), f.user("search", false)
	kb := f.kb(owner, "交接资料")
	require.NoError(t, f.db.Exec("UPDATE bank_settings SET plaza_max_level='download' WHERE id=1").Error)
	approved := addPlazaFile(t, f, owner, kb, "已批准")
	f.grant(kb, owner, SubjectPlaza, plazaSubjectID, LevelDownload, true, false)
	fresh := addPlazaFile(t, f, owner, kb, "新增")
	f.grant(kb, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	f.grant(kb, owner, SubjectUser, searcher.UserID, LevelSearchOnly, false, false)
	read := viewerPlazaFilter(f.db, reader, []string{kb})
	require.True(t, read.Allows(fresh))
	require.False(t, read.AllowsDownload(fresh))
	require.True(t, read.AllowsDownload(approved))
	search := viewerPlazaFilter(f.db, searcher, []string{kb})
	require.True(t, search.catalog().Allows(fresh))
	require.False(t, search.Allows(fresh))
	require.True(t, search.Allows(approved))
	rows := []*types.Knowledge{approved, fresh}
	lookup := &shareLookup{space: f.svc}
	require.NoError(t, lookup.LimitReaderFields(retrievalWebContext(t, searcher, owner.TenantID), rows))
	require.NotEmpty(t, rows[0].FileHash)
	require.Empty(t, rows[1].FileHash)
}
