package bankconnector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankread"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func actor(o owner) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: o.tenant, UserID: o.user, Role: types.TenantRoleViewer})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: o.user})
	return bankaccess.BindInteractiveRequest(types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb))
}
func TestPublishedConnector(t *testing.T) {
	for _, pg := range []bool{false, true} {
		name := "SQLite"
		if pg {
			name = "PostgreSQL"
		}
		t.Run(name, func(t *testing.T) {
			s, admin, kb, employeeID := fixture(t, pg)
			db := s.db
			o := owner{2, employeeID}
			web := actor(o)
			bare := context.Background()
			run := func(q string, vs ...any) { t.Helper(); require.NoError(t, db.Exec(q, vs...).Error) }
			run("CREATE TABLE bank_departments(id VARCHAR(128) PRIMARY KEY,enabled boolean)")
			run("CREATE TABLE bank_enrollments(user_id VARCHAR(36),department_id VARCHAR(128),status text)")
			run("CREATE TABLE bank_access_policies(tenant_id bigint PRIMARY KEY,revision bigint,policy_json text)")
			run("CREATE TABLE bank_access_events(id varchar(36) PRIMARY KEY,tenant_id bigint,actor_id text,kb_id text,doc_id text,action text,outcome text,reason text,policy_revision bigint,resource_version bigint,occurred_at timestamp)")
			run("ALTER TABLE chunks ADD COLUMN content_revision int DEFAULT 1")
			name := "sqlite/000055"
			if pg {
				name = "versioned/000139"
			}
			sql, e := os.ReadFile("../../migrations/" + name + "_bank_publication.up.sql")
			require.NoError(t, e)
			run(string(sql))
			run("UPDATE tenant_members SET role='viewer' WHERE user_id=?", employeeID)
			run("INSERT INTO bank_departments VALUES('dept-a',TRUE)")
			run("INSERT INTO bank_enrollments VALUES(?,'dept-a','approved')", employeeID)
			run("INSERT INTO bank_access_libraries VALUES(1,?)", kb)
			rules := []bankaccess.Rule{{Action: bankaccess.Share, Subject: bankaccess.Subject{Kind: "department", ID: "dept-a"}, Effect: "allow"}}
			pol := bankaccess.Policy{Members: map[string]bankaccess.Member{}, Libraries: map[string]bankaccess.LibraryPolicy{kb: {Department: "dept-a", Scope: bankaccess.Scope{Classification: bankaccess.Internal}, Folders: map[string]bankaccess.Scope{"restricted": {Classification: bankaccess.Confidential}}}}}
			set := func(rev int) {
				b, e := json.Marshal(pol)
				require.NoError(t, e)
				run("INSERT INTO bank_access_policies VALUES(1,?,?) ON CONFLICT(tenant_id) DO UPDATE SET revision=excluded.revision,policy_json=excluded.policy_json", rev, string(b))
			}
			set(1)
			run("INSERT INTO bank_enrolled_readers VALUES(?,?,'dept-a')", kb, employeeID)
			got, e := bankaccess.New(db).ConnectorCandidates(web, "")
			require.NoError(t, e)
			require.Empty(t, got) // read alone is not onward sharing.
			_, _, e = s.issueScoped(web, o, kb, "部门应用", publishedTools, "published")
			require.ErrorIs(t, e, denied)
			lib := pol.Libraries[kb]
			lib.Rules = rules
			pol.Libraries[kb] = lib
			set(2)
			got, e = bankaccess.New(db).ConnectorCandidates(web, "")
			require.NoError(t, e)
			require.Len(t, got, 1)
			require.Equal(t, kb, got[0].KBID)
			_, _, e = s.issueScoped(bare, o, kb, "没有浏览器", publishedTools, "published")
			require.Error(t, e)
			_, _, e = s.issueScoped(web, admin, kb, "伪造员工", publishedTools, "published")
			require.Error(t, e)
			_, _, e = s.issueScoped(web, o, kb, "混入写入", []string{"list_published_documents", "add_document"}, "published")
			require.ErrorIs(t, e, invalid)
			_, _, e = s.issue(web, o, kb, "普通授权", catalog)
			require.ErrorIs(t, e, denied)
			g, token, e := s.issueScoped(web, o, kb, "合成应用", publishedTools, "published")
			require.NoError(t, e)
			require.Equal(t, "published", g.ScopeKind)
			cred := credential{g.ID, hash(token)}
			doc := func(title, folder, state string) string {
				id, rid := uuid.NewString(), uuid.NewString()
				active := 1
				if state != "published" {
					active = 0
				}
				run("INSERT INTO bank_publication_records(tenant_id,kb_id,record_id,author_id,latest_version,active_version) VALUES (1,?,?,?,1,?)", kb, rid, "author", active)
				run("INSERT INTO bank_publication_versions(tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision) VALUES(1,?,?,1,?,'author','reviewer',?,'PRIVATE RAW SOURCE',?,1)", kb, rid, id, title, state)
				n := types.Knowledge{ID: id, TenantID: 1, KnowledgeBaseID: kb, Type: "manual", Source: "manual", Channel: "bank_publication", Title: title, ParseStatus: "completed", EnableStatus: "enabled", FolderPath: folder}
				require.NoError(t, db.Create(&n).Error)
				run("INSERT INTO chunks(id,tenant_id,knowledge_base_id,knowledge_id,is_enabled,index_status,chunk_type,chunk_index,content,content_revision) VALUES(?,1,?,?,TRUE,'ready','text',0,?,1)", uuid.NewString(), kb, id, "合成回单 "+title)
				return id
			}
			visible := doc("已审批可读", "", "published")
			draft := doc("未发布私有", "", "submitted")
			restrict := doc("限制机密", "restricted", "published")
			tiny := doc("不可外发", "", "published")
			lib = pol.Libraries[kb]
			lib.Documents = map[string]bankaccess.DocumentPolicy{tiny: {Scope: bankaccess.Scope{Rules: []bankaccess.Rule{{Action: bankaccess.Share, Effect: "deny", Subject: bankaccess.Subject{Kind: "department", ID: "dept-a"}}}}}}
			pol.Libraries[kb] = lib
			set(3)
			out, e := s.call(bare, cred, "list_published_documents", args{})
			require.NoError(t, e)
			rows := out.([]bankread.Source)
			require.Len(t, rows, 1)
			require.Equal(t, visible, rows[0].ID)
			require.Equal(t, int64(3), rows[0].Policy)
			out, e = s.call(bare, cred, "search_published", args{Query: "合成回单"})
			require.NoError(t, e)
			hits := out.([]bankread.Hit)
			require.Len(t, hits, 1)
			require.Equal(t, visible, hits[0].ID)
			require.NotContains(t, fmt.Sprint(out), "RAW")
			out, e = s.call(bare, cred, "read_published_excerpt", args{ID: visible, Policy: 3, Publication: 1, Page: 1})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(out), "derived_text")
			require.NotContains(t, fmt.Sprint(out), "RAW")
			for _, id := range []string{draft, restrict, tiny} {
				out, e = s.call(bare, cred, "read_published_excerpt", args{ID: id, Policy: 3, Publication: 1, Page: 1})
				require.Error(t, e)
				require.Nil(t, out)
			}
			for _, tool := range []string{"read_document", "add_document", "update_document", "delete_document", "get_original", "ask"} {
				_, e = s.call(bare, cred, tool, args{})
				require.Error(t, e)
			}
			// The binding is exact: a list-only machine proof cannot be passed to a read method.
			one, tok, e := s.issueScoped(web, o, kb, "仅目录", []string{"list_published_documents"}, "published")
			require.NoError(t, e)
			proof, e := bankaccess.AuthenticatePublishedApp(bare, db, one.ID, hash(tok), "list_published_documents")
			require.NoError(t, e)
			_, e = bankread.ApplicationProjection(bare, db, proof, "read_published_excerpt", visible, "", 1, 3, 1)
			require.Error(t, e)
			var n int64
			require.NoError(t, db.Table("bank_access_events").Where("actor_id=? AND reason='published_app_read'", "app:"+g.ID).Count(&n).Error)
			require.Positive(t, n)
			require.NoError(t, db.Table("bank_access_events").Where("actor_id=?", employeeID).Count(&n).Error)
			require.Zero(t, n)
			run("UPDATE bank_publication_versions SET status='withdrawn' WHERE native_id=?", visible)
			out, e = s.call(bare, cred, "read_published_excerpt", args{ID: visible, Policy: 3, Publication: 1, Page: 1})
			require.Error(t, e)
			require.Nil(t, out)
			lib = pol.Libraries[kb]
			lib.Rules = nil
			pol.Libraries[kb] = lib
			set(4)
			_, e = s.call(bare, cred, "list_published_documents", args{})
			require.Error(t, e)
			lib.Rules = rules
			pol.Libraries[kb] = lib
			set(5)
			_, e = s.call(bare, cred, "list_published_documents", args{})
			require.NoError(t, e)
			libs, e := s.libraries(web, o)
			require.NoError(t, e)
			require.Equal(t, []Library{{kb, got[0].Name, "published"}}, libs)
			_, _, e = s.connect(web, o, "只选写入", []string{kb}, []string{"add_document"})
			require.ErrorIs(t, e, invalid)
			conn, ctok, e := s.connect(web, o, "部门连接", []string{kb}, slices.Concat(publishedTools, []string{"grep_chunks"}))
			require.NoError(t, e)
			cb := binding{credential: credential{conn.ID, hash(ctok)}, secret: ctok}
			listed, e := s.callConnection(bare, cb, "list_knowledge_bases", args{})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(listed), "published")
			again := doc("连接可读", "", "published")
			found, e := s.callConnection(bare, cb, "search_published", args{Query: "连接可读"})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(found), again)
			page, e := s.callConnection(bare, cb, "read_published_excerpt", args{ID: again, Policy: 5, Publication: 1, Page: 1})
			require.NoError(t, e)
			require.Contains(t, fmt.Sprint(page), "derived_text")
			_, e = s.callConnection(bare, cb, "grep_chunks", args{Query: "合成回单"})
			require.ErrorIs(t, e, denied) // no personal library in this connection
			require.NoError(t, s.disconnect(web, o, conn.ID))
			run("DELETE FROM bank_enrolled_readers WHERE kb_id=? AND user_id=?", kb, employeeID)
			_, e = s.call(bare, cred, "list_published_documents", args{})
			require.Error(t, e)
			run("INSERT INTO bank_enrolled_readers VALUES(?,?,'dept-a')", kb, employeeID)
			_, e = s.call(bare, cred, "list_published_documents", args{})
			require.Error(t, e)
			fresh, ft, e := s.issueScoped(web, o, kb, "重新批准", publishedTools, "published")
			require.NoError(t, e)
			_, e = s.call(bare, credential{fresh.ID, hash(ft)}, "list_published_documents", args{})
			require.NoError(t, e)
			require.NoError(t, s.revoke(web, o, fresh.ID))
			_, e = s.call(bare, credential{fresh.ID, hash(ft)}, "list_published_documents", args{})
			require.Error(t, e)
		})
	}
}
