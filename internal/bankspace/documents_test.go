package bankspace

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDocumentLifecycle(t *testing.T) {
	f := newFixture(t)
	db := f.db
	require.NoError(t, db.Migrator().DropTable(&types.Knowledge{}))
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}, &documentEvent{}))
	require.NoError(t, db.Exec("CREATE TABLE chunks(id TEXT PRIMARY KEY,knowledge_id TEXT, knowledge_base_id TEXT, tenant_id INTEGER, chunk_index INTEGER, chunk_type TEXT, content TEXT, deleted_at DATETIME)").Error)
	owner := f.user("文档管理员", false)
	editor := f.user("复核人", false)
	reader := f.user("只读", false)
	kb := f.kb(owner, "制度和资料")
	f.grant(kb, owner, SubjectUser, editor.UserID, LevelEdit, false, false)
	f.grant(kb, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	ctx := context.Background()
	add := func(id string, policy types.DocumentPolicy) {
		doc := types.Knowledge{ID: id, TenantID: owner.TenantID, KnowledgeBaseID: kb, Title: id, ParseStatus: types.ParseStatusCompleted, Type: "file"}
		doc.StartDocumentControl(policy, false, owner.UserID)
		require.NoError(t, db.Create(&doc).Error)
	}
	current := func(day string, ids ...string) {
		var got []string
		require.NoError(t, controlRows(db, kbRow{ID: kb, TenantID: owner.TenantID}).Scopes(types.CurrentDocuments("", day)).Pluck("id", &got).Error)
		require.ElementsMatch(t, ids, got)
		var all []types.Knowledge
		require.NoError(t, db.Find(&all).Error)
		for _, file := range all {
			if file.Current(day) {
				require.Contains(t, got, file.ID)
			} else {
				require.NotContains(t, got, file.ID)
			}
		}
	}
	add("v1", 0)
	require.NoError(t, db.Exec("INSERT INTO chunks VALUES ('c1','v1',?,?,1,'text',?,NULL)", kb, owner.TenantID, "有效期至2026年12月31日。").Error)
	_, err := f.svc.changePolicy(ctx, editor, kb, policyChange{Policy: 15, Scan: true})
	require.ErrorIs(t, err, ErrForbidden)
	count, err := f.svc.changePolicy(ctx, owner, kb, policyChange{Policy: 15, Scan: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Eventually(t, func() bool {
		f.svc.scans.Lock()
		defer f.svc.scans.Unlock()
		return !f.svc.scans.running
	}, 3*time.Second, 10*time.Millisecond)
	var scanned types.Knowledge
	require.NoError(t, db.First(&scanned, "id=?", "v1").Error)
	require.Contains(t, scanned.DocumentSuggestion, "2026-12-31")
	router := gin.New()
	f.svc.Register(router.Group("/api/v1"))
	get := func(a Actor, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/v1/bank/space/libraries/"+kb+"/documents"+path, nil)
		c := types.WithCaller(req.Context(), types.Caller{TenantID: a.TenantID, UserID: a.UserID, Role: types.TenantRoleContributor})
		c = types.WithPrincipal(c, types.Principal{Type: types.PrincipalWebUser, ID: a.UserID})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(types.WithPrincipalAuthSource(c, types.AuthSourceWeb)))
		return w
	}
	require.Equal(t, 403, get(reader, "").Code)
	res := get(owner, "?filter=pending")
	require.Equal(t, 200, res.Code, res.Body.String())
	var page struct {
		Data documentPage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page))
	require.Len(t, page.Data.Items, 1)
	item := page.Data.Items[0]
	require.Equal(t, "v1", item.ID)
	require.Equal(t, types.DocSuggested, item.DocumentState)
	require.NotNil(t, item.Suggestion)
	require.Equal(t, "2026-12-31", item.Suggestion.Through)
	require.Contains(t, get(owner, "/v1").Body.String(), "有效期至")
	tasks, err := f.svc.documentTasks(ctx, owner)
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.EqualValues(t, 1, tasks[0].Pending)
	hidden, err := f.svc.documentTasks(ctx, reader)
	require.NoError(t, err)
	require.Empty(t, hidden)
	current("2026-12-01", "v1")
	act := func(a Actor, id string, change documentChange) error {
		return f.svc.changeDocument(ctx, a, kb, id, change)
	}
	require.NoError(t, act(owner, "v1", documentChange{Revision: 1, Action: "confirm", Version: "初版", Term: "unknown", From: "2026-01-01"}))
	current("2026-12-01")
	tasks, err = f.svc.documentTasks(ctx, owner)
	require.NoError(t, err)
	require.Empty(t, tasks)
	tasks, err = f.svc.documentTasks(ctx, editor)
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.EqualValues(t, 1, tasks[0].Review)
	require.ErrorIs(t, act(owner, "v1", documentChange{Revision: 2, Action: "approve"}), ErrForbidden)
	require.NoError(t, act(editor, "v1", documentChange{Revision: 2, Action: "approve"}))
	require.ErrorIs(t, act(editor, "v1", documentChange{Revision: 2, Action: "approve"}), ErrConflict)
	add("v2", 15)
	list, err := f.svc.listControlled(ctx, editor, kb, "pending", "", "", 1)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, owner.UserID, list.Items[0].Details.UploadedBy)
	require.ErrorIs(t, act(reader, "v2", documentChange{Action: "confirm"}), ErrForbidden)
	require.NoError(t, act(owner, "v2", documentChange{Action: "confirm", Term: "fixed", Version: "修订", Previous: "v1", From: "2027-01-01", Through: "2027-12-31"}))
	current("2027-04-01", "v1")
	require.NoError(t, act(editor, "v2", documentChange{Revision: 1, Action: "approve", Version: "ignored"}))
	current("2026-12-31", "v1")
	current("2027-01-01", "v2")
	current("2027-12-31", "v2")
	current("2028-01-01")
	_, err = f.svc.changePolicy(ctx, owner, kb, policyChange{Expected: 15})
	require.NoError(t, err)
	current("2028-01-01")
	require.Contains(t, get(editor, "/v2").Body.String(), "初版")
	add("memo", 14)
	require.NoError(t, act(owner, "memo", documentChange{Action: "confirm", Version: "首版"}))
	f.clock = f.clock.AddDate(0, 0, 1)
	require.NoError(t, act(editor, "memo", documentChange{Revision: 1, Action: "approve"}))
	current("2026-12-01", "v1")
	current("2026-12-02", "v1", "memo")
	f.clock = f.clock.AddDate(0, 0, 1)
	require.NoError(t, act(owner, "memo", documentChange{Revision: 2, Action: "withdraw", Comment: "停止使用"}))
	current("2026-12-02", "v1", "memo")
	current("2026-12-03", "v1")
	// The uploader cannot approve even when another person submitted.
	third := f.user("第三位编辑", false)
	f.grant(kb, owner, SubjectUser, third.UserID, LevelEdit, false, false)
	add("other", 12)
	require.NoError(t, act(editor, "other", documentChange{Action: "confirm"}))
	require.ErrorIs(t, act(owner, "other", documentChange{Action: "approve", Revision: 1}), ErrForbidden)
	require.ErrorIs(t, act(editor, "other", documentChange{Action: "approve", Revision: 1}), ErrForbidden)
	require.Error(t, act(third, "other", documentChange{Action: "reject", Revision: 1}))
	require.NoError(t, act(third, "other", documentChange{Action: "reject", Revision: 1, Comment: "请核对文号"}))
	require.NoError(t, act(editor, "other", documentChange{Action: "confirm", Revision: 2, Number: "核对后"}))
	require.NoError(t, act(third, "other", documentChange{Action: "approve", Revision: 3}))
	require.ErrorIs(t, act(editor, "other", documentChange{Action: "withdraw", Revision: 4, Comment: "越权"}), ErrForbidden)
	require.Equal(t, "2027-01-01", types.BankDay(time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)))
}
