//go:build cgo

package router

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	sqlitevec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	"github.com/stretchr/testify/require"
)

func TestBankGovernance(t *testing.T) {
	bankRegisterVec.Do(sqlitevec.Auto)
	runBankSearch(t, func(t *testing.T, fixture *bankSearchFixture) {
		index, _ := answerEngine(t, fixture)
		require.NoError(t, fixture.db.Exec(`CREATE TABLE document_control_events (
			id VARCHAR(36) PRIMARY KEY, kb_id VARCHAR(64), document_id VARCHAR(64),
			actor_id VARCHAR(64), action VARCHAR(32), snapshot TEXT, created_at TIMESTAMP)`).Error)
		manager := fixture.user(t, "manager", false)
		editor := fixture.user(t, "editor", false)
		reader := fixture.user(t, "reader", false)
		outsider := fixture.user(t, "other", false)
		base := fixture.library(t, manager, "运营制度")
		private := fixture.library(t, manager, "未共享")
		fixture.grant(t, manager, base, bankspace.SubjectUser, editor.UserID, bankspace.LevelEdit)
		fixture.grant(t, manager, base, bankspace.SubjectUser, reader.UserID, bankspace.LevelDownload)
		doc := fixture.document(t, base, "跨行清算操作细则", types.DocumentControl{})
		indexEvidence(t, fixture, index, doc, "跨行清算须在十六时前完成。")
		second := fixture.document(t, base, "存量", types.DocumentControl{})
		indexEvidence(t, fixture, index, second, "合成卡号 4111111111111111")
		hidden := fixture.document(t, private, "无权", types.DocumentControl{})
		expired := fixture.document(t, base, "旧制度", types.DocumentControl{DocumentState: types.DocApproved, ValidThrough: "2020-05-30"})
		withdrawn := fixture.document(t, base, "已废止", types.DocumentControl{DocumentState: types.DocWithdrawn})
		replaced := fixture.document(t, base, "被替代", types.DocumentControl{DocumentState: types.DocApproved, ReplacedOn: "2020-05-30"})
		root := "/bank/space/libraries/" + base.ID
		settings := root + "/governance"
		files := settings + "/documents"
		printView := files + "/" + doc.ID + "/print"
		policy := root + "/documents/policy"
		batch := map[string]any{"ids": []string{doc.ID, second.ID, hidden.ID, expired.ID, withdrawn.ID, replaced.ID}}
		initial := fixture.request(t, manager, settings, nil, 200)
		require.Contains(t, string(initial), `"revision":0`)
		require.Contains(t, string(initial), `"review":false`)
		fixture.requestMethod(t, manager, http.MethodPut, policy, map[string]any{"governance": map[string]any{"revision": 0}}, 400)
		require.JSONEq(t, `{"success":true,"data":{}}`, string(fixture.request(t, editor, files, batch, 200)))
		fixture.request(t, editor, settings, nil, 403)
		fixture.request(t, outsider, files, batch, 403)
		enabled := bankspace.Governance{Classification: true, Sensitive: true, Review: true, ReviewOwner: "运营岗",
			ReviewDays: 30, Output: true, RestrictDownload: true, RestrictPrint: true, Watermark: true}
		body := map[string]any{"policy": 3, "expected": 0, "governance": enabled}
		fixture.requestMethod(t, editor, http.MethodPut, policy, body, 403)
		fixture.requestMethod(t, manager, http.MethodPut, policy, body, 200)
		body["expected"], body["policy"] = 3, 7
		fixture.requestMethod(t, manager, http.MethodPut, policy, body, 409)
		require.Contains(t, string(fixture.request(t, manager, settings, nil, 200)), `"policy":3`)
		require.Contains(t, string(fixture.request(t, manager, root+"/my-access", nil, 200)), `"can_govern":true`)
		raw := string(fixture.request(t, editor, files, batch, 200))
		require.Contains(t, raw, `"bank_card":1`)
		require.NotContains(t, raw, "4111111111111111")
		require.Contains(t, raw, `"classification":""`)
		require.Contains(t, raw, `"overdue":true`)
		require.NotContains(t, raw, hidden.ID)
		for _, forbidden := range []string{hidden.ID, expired.ID, withdrawn.ID, replaced.ID, "sensitive", "运营岗"} {
			require.NotContains(t, string(fixture.request(t, reader, files, batch, 200)), forbidden)
		}
		grant := string(fixture.request(t, reader, root+"/my-access", nil, 200))
		for _, field := range []string{`"watermark":true`, `"can_download":false`, `"can_print":false`, `"parsed_only":true`} {
			require.Contains(t, grant, field)
		}
		fixture.request(t, reader, "/knowledge/"+doc.ID+"/download", nil, 403)
		fixture.request(t, editor, "/knowledge/"+doc.ID+"/preview", nil, 403)
		fixture.request(t, editor, "/knowledge-bases/"+base.ID+"/knowledge/batch-download", map[string]any{"ids": []string{doc.ID}}, 403)
		require.NoError(t, fixture.db.First(doc, "id=?", doc.ID).Error)
		printBody := map[string]any{"updated_at": doc.UpdatedAt}
		fixture.request(t, editor, printView, printBody, 403)
		fixture.request(t, manager, printView, printBody, 200)
		fixture.request(t, manager, printView, map[string]any{"updated_at": doc.CreatedAt}, 409)
		fixture.request(t, manager, files+"/"+hidden.ID+"/print", printBody, 404)
		mark := map[string]any{"classification": "秘密", "config_revision": 1, "revision": 0, "updated_at": doc.UpdatedAt}
		fixture.requestMethod(t, reader, http.MethodPut, files+"/"+doc.ID, mark, 403)
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+hidden.ID, mark, 404)
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+doc.ID, mark, 200)
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+doc.ID, mark, 409)
		answer := submitQuestion(t, fixture, reader, "跨行清算几点？", "all")
		require.Equal(t, "秘密", answer.Classification)
		require.True(t, answer.PrintRestricted && answer.Watermarked && answer.Documents[0].Overdue)
		confirm := map[string]any{"reviewed": true, "config_revision": 1, "revision": 1, "updated_at": doc.CreatedAt}
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+doc.ID, confirm, 409)
		confirm["updated_at"] = doc.UpdatedAt
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+doc.ID, confirm, 200)
		var history struct{ Data []bankspace.Answer }
		require.NoError(t, json.Unmarshal(fixture.request(t, reader, answersPath, nil, 200), &history))
		require.Len(t, history.Data, 1)
		require.False(t, history.Data[0].Documents[0].Overdue)
		require.Equal(t, "秘密", history.Data[0].Classification)
		off := map[string]any{"expected": 3, "policy": 0, "governance": bankspace.Governance{Revision: 1}}
		fixture.requestMethod(t, manager, http.MethodPut, policy, off, 200)
		fixture.requestMethod(t, editor, http.MethodPut, files+"/"+doc.ID, mark, 409)
		fixture.request(t, reader, printView, printBody, 200)
		fixture.request(t, reader, files+"/"+expired.ID+"/print", printBody, 404)
		require.Contains(t, string(fixture.request(t, reader, root+"/my-access", nil, 200)), `"can_download":false`)
		fixture.request(t, reader, "/knowledge/"+doc.ID+"/download", nil, 403)
		require.Contains(t, string(fixture.request(t, editor, root+"/my-access", nil, 200)), `"can_download":true`)
		require.NotContains(t, string(fixture.request(t, reader, answersPath, nil, 200)), "classification")
		require.JSONEq(t, `{"success":true,"data":{}}`, string(fixture.request(t, editor, files, batch, 200)))
		enabled.Revision, enabled.Sensitive = 2, false
		body["expected"], body["policy"], body["governance"] = 0, 0, enabled
		fixture.requestMethod(t, manager, http.MethodPut, policy, body, 200)
		after := string(fixture.request(t, reader, files, batch, 200))
		require.Contains(t, after, `"classification":"秘密"`)
		for _, file := range []*types.Knowledge{expired, withdrawn, replaced} {
			require.NotContains(t, after, file.ID)
		}
		require.NotContains(t, string(fixture.request(t, editor, files, batch, 200)), "sensitive")
		require.NoError(t, fixture.db.Model(doc).Update("title", "修订后的清算操作细则").Error)
		revised := string(fixture.request(t, editor, files, map[string]any{"ids": []string{doc.ID}}, 200))
		require.NotContains(t, revised, `"last"`)
		require.Contains(t, revised, `"overdue":true`)
	})
}
