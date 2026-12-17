package bankconnector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func connectorRPC(t *testing.T, router http.Handler, id, token, name string, input any) (string, string) {
	t.Helper()
	method := "tools/list"
	var params any
	if name != "" {
		method = "tools/call"
		params = map[string]any{"name": name, "arguments": input}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", "/bank-mcp/"+id, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json,text/event-stream")
	req.Header.Set("X-Request-ID", "untrusted-private-request")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	require.Equal(t, 200, response.Code)
	requestID := response.Header().Get("X-Connector-Request-ID")
	require.True(t, canonical(requestID))
	return response.Body.String(), requestID
}

func discoveredTools(t *testing.T, router http.Handler, id, token string) []string {
	t.Helper()
	body, _ := connectorRPC(t, router, id, token, "", nil)
	var envelope struct {
		Result struct {
			Tools []struct{ Name string }
		}
	}
	require.NoError(t, json.Unmarshal([]byte(body), &envelope))
	var names []string
	for _, tool := range envelope.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func sharePersonal(t *testing.T, store *Store, employee owner, kb, subject string) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, store.db.Exec(`INSERT INTO bank_kb_grants
		(id,kb_id,owner_tenant_id,subject_type,subject_id,level,created_by,created_at)
		VALUES(?,?,?,?,?,'search_only',?,CURRENT_TIMESTAMP)`,
		id, kb, employee.tenant, subject, uuid.NewString(), employee.user).Error)
	return id
}

func TestSharedPersonalReadOnly(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, kb, _ := fixture(t, engine == "postgres")
			db := store.db
			ctx := actor(employee)
			router := gin.New()
			store.RegisterPublic(router, nil)
			single, token, err := store.issue(ctx, employee, kb, "single", catalog)
			require.NoError(t, err)
			cred := credential{single.ID, hash(token)}
			multi, secret, err := store.connect(ctx, employee, "multi", []string{kb}, catalog)
			require.NoError(t, err)
			client := binding{credential: credential{multi.ID, hash(secret)}, secret: secret}
			checkTools := func(writable bool) {
				t.Helper()
				for id, bearer := range map[string]string{single.ID: token, multi.ID: secret} {
					list := discoveredTools(t, router, id, bearer)
					require.Contains(t, list, "grep_chunks")
					require.NotContains(t, list, "search_published")
					for _, name := range []string{"add_document", "update_document", "delete_document"} {
						if writable {
							require.Contains(t, list, name)
						} else {
							require.NotContains(t, list, name)
						}
					}
				}
			}
			for _, status := range []string{"pending", "rejected", "withdrawn"} {
				require.NoError(t, db.Exec("INSERT INTO bank_share_requests(id,kb_id,status) VALUES(?,?,?)", uuid.NewString(), kb, status).Error)
			}
			checkTools(true)
			draft := args{Title: "应用草稿", Content: "原始内容"}
			one, err := store.call(ctx, cred, "add_document", draft)
			require.NoError(t, err)
			two, err := store.callConnection(ctx, client, "add_document", draft)
			require.NoError(t, err)
			oneID := one.(map[string]any)["document_id"].(string)
			twoID := two.(perLibrary).Data.(map[string]any)["document_id"].(string)
			edit := args{ID: oneID, Revision: 1, Title: "变更", Content: "不应落库"}
			otherEdit := edit
			otherEdit.ID = twoID
			assertReadOnly := func() {
				t.Helper()
				checkTools(false)
				receipts, err := store.connections(ctx, employee)
				require.NoError(t, err)
				require.Len(t, receipts, 2)
				for _, receipt := range receipts {
					require.Equal(t, []Library{{KBID: kb, Title: "个人规则", Kind: "personal", ReadOnly: true}}, receipt.Libraries)
				}
				for id, bearer := range map[string]string{single.ID: token, multi.ID: secret} {
					body, _ := connectorRPC(t, router, id, bearer, "list_knowledge_bases", map[string]string{})
					require.Contains(t, body, `"read_only":true`)
				}
				for _, tool := range []string{"add_document", "update_document", "delete_document"} {
					result, err := store.call(ctx, cred, tool, edit)
					require.ErrorIs(t, err, denied)
					require.Nil(t, result)
					result, err = store.callConnection(ctx, client, tool, otherEdit)
					require.ErrorIs(t, err, denied)
					require.Nil(t, result)
				}
				_, err = store.call(ctx, cred, "list_documents", args{})
				require.NoError(t, err)
				_, err = store.callConnection(ctx, client, "grep_chunks", args{Query: "%_!"})
				require.NoError(t, err)
			}
			for _, subject := range []string{"user", "group", "department", "plaza"} {
				grantID := sharePersonal(t, store, employee, kb, subject)
				assertReadOnly()
				require.NoError(t, db.Exec("DELETE FROM bank_kb_grants WHERE id=?", grantID).Error)
			}
			org := uuid.NewString()
			require.NoError(t, db.Exec("INSERT INTO organizations VALUES (?,NULL)", org).Error)
			require.NoError(t, db.Exec("INSERT INTO organization_tenant_members VALUES (?,1)", org).Error)
			require.NoError(t, db.Exec("INSERT INTO kb_shares VALUES (?,?,?,1,NULL)", uuid.NewString(), kb, org).Error)
			assertReadOnly()
			require.NoError(t, db.Exec("DELETE FROM organization_tenant_members").Error)
			checkTools(true)
			require.NoError(t, db.Exec("INSERT INTO organization_tenant_members VALUES (?,1)", org).Error)
			require.NoError(t, db.Exec("UPDATE organizations SET deleted_at=CURRENT_TIMESTAMP").Error)
			checkTools(true)
			require.NoError(t, db.Exec("UPDATE organizations SET deleted_at=NULL").Error)
			sharePersonal(t, store, employee, kb, "user")
			require.NoError(t, db.Exec("UPDATE kb_shares SET deleted_at=CURRENT_TIMESTAMP").Error)
			checkTools(false)
			require.NoError(t, db.Exec("DELETE FROM bank_kb_grants").Error)
			checkTools(true)
			_, err = store.call(ctx, cred, "update_document", otherEdit)
			require.ErrorIs(t, err, denied)
			_, err = store.callConnection(ctx, client, "delete_document", edit)
			require.ErrorIs(t, err, denied)
			_, err = store.call(ctx, cred, "delete_document", edit)
			require.NoError(t, err)
			_, err = store.callConnection(ctx, client, "update_document", otherEdit)
			require.NoError(t, err)
			_, err = store.callConnection(ctx, client, "update_document", otherEdit)
			require.ErrorIs(t, err, denied)
			require.NoError(t, db.Model(&types.Knowledge{}).Where("id=?", twoID).Update("title", "人工接管").Error)
			otherEdit.Revision = 2
			_, err = store.callConnection(ctx, client, "delete_document", otherEdit)
			require.ErrorIs(t, err, denied)
		})
	}
}

func TestMixedPersonalConnection(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, kb, _ := fixture(t, engine == "postgres")
			ctx := actor(employee)
			db := store.db
			other := uuid.NewString()
			require.NoError(t, db.Exec(`INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary)
				VALUES(?,1,?,'未共享','document',FALSE)`, other, employee.user).Error)
			grantID := sharePersonal(t, store, employee, kb, "plaza")
			_, _, err := store.issue(ctx, employee, kb, "写入", catalog)
			require.ErrorIs(t, err, denied)
			_, _, err = store.connect(ctx, employee, "写入", []string{kb}, catalog)
			require.ErrorIs(t, err, denied)
			_, _, err = store.issue(ctx, employee, kb, "只读", []string{"grep_chunks"})
			require.NoError(t, err)
			libraries, err := store.libraries(ctx, employee)
			require.NoError(t, err)
			require.Contains(t, libraries, Library{KBID: kb, Title: "个人规则", Kind: "personal", ReadOnly: true})
			receipt, secret, err := store.connect(ctx, employee, "混合", []string{kb, other}, catalog)
			require.NoError(t, err)
			require.True(t, receipt.Libraries[0].ReadOnly)
			var child grant
			require.NoError(t, db.Where("connection_id=? AND kb_id=?", receipt.ID, kb).Take(&child).Error)
			require.NotContains(t, child.Tools, "add_document")
			client := binding{credential: credential{receipt.ID, hash(secret)}, secret: secret}
			router := gin.New()
			store.RegisterPublic(router, nil)
			list := discoveredTools(t, router, receipt.ID, secret)
			require.Contains(t, list, "add_document")
			create := args{Title: "合成", Content: "仅可写入未共享库"}
			_, err = store.callConnection(ctx, client, "add_document", create)
			require.ErrorIs(t, err, invalid)
			create.KB = kb
			_, err = store.callConnection(ctx, client, "add_document", create)
			require.ErrorIs(t, err, denied)
			create.KB = other
			result, err := store.callConnection(ctx, client, "add_document", create)
			require.NoError(t, err)
			require.Equal(t, other, result.(perLibrary).KBID)
			draftID := result.(perLibrary).Data.(map[string]any)["document_id"].(string)
			edit := args{ID: draftID, Revision: 1, Title: "修改", Content: "由本子授权修改", KB: kb}
			_, err = store.callConnection(ctx, client, "update_document", edit)
			require.ErrorIs(t, err, denied)
			edit.KB = ""
			result, err = store.callConnection(ctx, client, "update_document", edit)
			require.NoError(t, err)
			require.Equal(t, other, result.(perLibrary).KBID)
			require.NoError(t, db.Exec("DELETE FROM bank_kb_grants WHERE id=?", grantID).Error)
			create.KB = kb
			_, err = store.callConnection(ctx, client, "add_document", create)
			require.ErrorIs(t, err, denied, "unsharing must not add a tool to the child grant")
			later := sharePersonal(t, store, employee, other, "department")
			list = discoveredTools(t, router, receipt.ID, secret)
			require.NotContains(t, list, "add_document")
			edit.Revision = 2
			_, err = store.callConnection(ctx, client, "delete_document", edit)
			require.ErrorIs(t, err, denied)
			result, err = store.callConnection(ctx, client, "list_knowledge_bases", args{KB: other})
			require.NoError(t, err)
			require.Len(t, result, 1)
			require.NotContains(t, fmt.Sprint(result), kb)
			require.NoError(t, db.Exec("DELETE FROM bank_kb_grants WHERE id=?", later).Error)
			_, err = store.callConnection(ctx, client, "delete_document", edit)
			require.NoError(t, err)
		})
	}
}

func TestConnectorRechecksSharingBeforeCommit(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			store, employee, kb, _ := fixture(t, engine == "postgres")
			ctx := actor(employee)
			db := store.db
			grant, token, err := store.issue(ctx, employee, kb, "写入复核", catalog)
			require.NoError(t, err)
			const share = `INSERT INTO bank_kb_grants(id,kb_id,owner_tenant_id,subject_type,subject_id,level,created_by,created_at)
				SELECT id,kb_id,tenant_id,'plaza','plaza','read',user_id,CURRENT_TIMESTAMP
				FROM bank_connector_grants WHERE id=NEW.grant_id;`
			if engine == "postgres" {
				require.NoError(t, db.Exec(`CREATE FUNCTION share_on_draft() RETURNS trigger LANGUAGE plpgsql AS $$
					BEGIN `+share+` RETURN NEW; END $$;
					CREATE TRIGGER share_on_draft AFTER INSERT ON bank_connector_drafts
					FOR EACH ROW EXECUTE FUNCTION share_on_draft()`).Error)
			} else {
				require.NoError(t, db.Exec(`CREATE TRIGGER share_on_draft AFTER INSERT ON bank_connector_drafts
					BEGIN `+share+` END`).Error)
			}
			result, err := store.call(ctx, credential{grant.ID, hash(token)}, "add_document", args{Title: "复核", Content: "合成草稿"})
			require.ErrorIs(t, err, denied)
			require.Nil(t, result)
			for _, table := range []string{"knowledges", "bank_connector_drafts", "bank_kb_grants"} {
				var count int64
				require.NoError(t, db.Table(table).Count(&count).Error)
				require.Zero(t, count)
			}
			var actions []string
			require.NoError(t, db.Table("bank_connector_events").Where("grant_id=?", grant.ID).Pluck("action", &actions).Error)
			require.ElementsMatch(t, []string{"issue", "failed:add_document"}, actions)
		})
	}
}
