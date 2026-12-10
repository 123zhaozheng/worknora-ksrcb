package bankread

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func employeeCtx(id string, home uint64, role types.TenantRole) context.Context {
	c := types.WithCaller(context.Background(), types.Caller{TenantID: home, UserID: id, Role: role})
	c = types.WithPrincipal(c, types.Principal{Type: types.PrincipalWebUser, ID: id})
	return bankaccess.BindInteractiveRequest(types.WithPrincipalAuthSource(c, types.AuthSourceWeb))
}

// Uses real SQL, the same Go reader and the same enrollment/grant joins as the
// app. Native login is outside this test; the actors are synthetic sealed web sessions.
func TestAssignedEmployeePublishedReaderAcrossPrivatePartitions(t *testing.T) {
	for _, pg := range []bool{false, true} {
		name := "sqlite"
		if pg {
			name = "postgres"
		}
		t.Run(name, func(t *testing.T) {
			var dial gorm.Dialector
			sg := "sqlite"
			nums := []string{"000054", "000055", "000058"}
			if pg {
				dsn := os.Getenv("BANK_ENROLLMENT_PG_DSN")
				if dsn == "" {
					t.Skip("disposable PostgreSQL DSN not provided")
				}
				adm, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
				require.NoError(t, e)
				schema := fmt.Sprintf("kxz_a1_%x", uuid.NewString()[:8])
				require.NoError(t, adm.Exec("CREATE SCHEMA "+schema).Error)
				t.Cleanup(func() { adm.Exec("DROP SCHEMA " + schema + " CASCADE"); d, _ := adm.DB(); d.Close() })
				dial = postgres.Open(dsn + " search_path=" + schema)
				sg = "versioned"
				nums = []string{"000138", "000139", "000142"}
			} else {
				dial = sqlite.Open(filepath.Join(t.TempDir(), "auth.db") + "?_foreign_keys=on&_busy_timeout=15000")
			}
			db, e := gorm.Open(dial, &gorm.Config{})
			require.NoError(t, e)
			raw, e := db.DB()
			require.NoError(t, e)
			t.Cleanup(func() { raw.Close() })
			run := func(sql string, args ...any) { t.Helper(); require.NoError(t, db.Exec(sql, args...).Error) }
			run("CREATE TABLE users(id VARCHAR(36) PRIMARY KEY,username TEXT,tenant_id BIGINT,is_active BOOLEAN,is_system_admin BOOLEAN,deleted_at TIMESTAMP)")
			run("CREATE TABLE tenant_members(tenant_id BIGINT,user_id VARCHAR(36),role TEXT,status TEXT,deleted_at TIMESTAMP)")
			run("CREATE TABLE bank_departments(id VARCHAR(36) PRIMARY KEY,name TEXT,enabled BOOLEAN)")
			run("CREATE TABLE bank_enrollments(id VARCHAR(36) PRIMARY KEY,user_id VARCHAR(36),department_id VARCHAR(36),status TEXT)")
			run("CREATE TABLE knowledge_bases (id VARCHAR(36) PRIMARY KEY,tenant_id BIGINT,name TEXT,deleted_at TIMESTAMP,is_temporary BOOLEAN)")
			run("CREATE TABLE knowledges(id TEXT,tenant_id BIGINT,knowledge_base_id TEXT,title TEXT,parse_status TEXT,enable_status TEXT,type TEXT,source TEXT,channel TEXT,deleted_at TIMESTAMP,folder_path TEXT)")
			run("CREATE TABLE chunks(id TEXT,knowledge_id TEXT,tenant_id BIGINT,knowledge_base_id TEXT,content TEXT,chunk_index INTEGER,content_revision INTEGER,is_enabled BOOLEAN,index_status TEXT,chunk_type TEXT,deleted_at TIMESTAMP)")
			for i, k := range []string{"bank_access", "bank_publication", "bank_enrolled_readers"} {
				b, e := os.ReadFile(filepath.Join("../../migrations", sg, nums[i]+"_"+k+".up.sql"))
				require.NoError(t, e)
				run(string(b))
			}
			const kb = "41000000-0000-4000-a000-000000000000"
			const published = "41000000-0000-4000-a000-000000000001"
			const draft = "41000000-0000-4000-a000-000000000002"
			const secure = "41000000-0000-4000-a000-000000000003"
			run("INSERT INTO bank_departments VALUES ('dept-a','Department A',true),('dept-b','Department B',true)")
			for i, id := range []string{"manager", "alice", "bob", "charlie"} {
				home := int64(i + 1)
				role := "contributor"
				if i == 0 {
					role = "owner"
				}
				run("INSERT INTO users VALUES (?,?,?,?,?,NULL)", id, id, home, true, i == 0)
				run("INSERT INTO tenant_members VALUES (?,?,?,'active',NULL)", home, id, role)
				if i > 0 {
					dept := "dept-a"
					if i == 3 {
						dept = "dept-b"
					}
					run("INSERT INTO bank_enrollments VALUES (?,?,?,'approved')", uuid.NewString(), id, dept)
				}
			}
			run("INSERT INTO knowledge_bases VALUES (?,1,'Fictional governed guide',NULL,false),('other',3,'Personal unrelated',NULL,false)", kb)
			run("INSERT INTO bank_access_libraries VALUES (1,?)", kb)
			pol, e := json.Marshal(bankaccess.Policy{Members: map[string]bankaccess.Member{}, Libraries: map[string]bankaccess.LibraryPolicy{kb: {Department: "dept-a", Scope: bankaccess.Scope{Classification: bankaccess.Internal}, Folders: map[string]bankaccess.Scope{"restricted": {Classification: bankaccess.Confidential}}}}})
			require.NoError(t, e)
			run("INSERT INTO bank_access_policies VALUES (1,1,?)", string(pol))
			for _, doc := range []string{published, draft, secure} {
				active := 1
				state := "published"
				folder := ""
				if doc == draft {
					active = 0
					state = "submitted"
				}
				if doc == secure {
					folder = "restricted"
				}
				rid := uuid.NewString()
				run("INSERT INTO bank_publication_records (tenant_id,kb_id,record_id,author_id,latest_version,active_version) VALUES (1,?,?,?,1,?)", kb, rid, "author", active)
				run("INSERT INTO bank_publication_versions (tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision) VALUES (1,?,?,1,?,'author','reviewer',?,?,?,1)", kb, rid, doc, doc, "draft/source material not a derived page", state)
				run("INSERT INTO knowledges VALUES (?,1,?,?,'completed','enabled','manual','manual','bank_publication',NULL,?)", doc, kb, doc, folder)
				run("INSERT INTO chunks VALUES (?,?,1,?,?,0,1,true,'ready','text',NULL)", doc, doc, kb, "sanitized content "+doc)
			}
			svc := bankaccess.New(db)
			admin := employeeCtx("manager", 1, types.TenantRoleOwner)
			alice := employeeCtx("alice", 2, types.TenantRoleContributor)
			bob := employeeCtx("bob", 3, types.TenantRoleContributor)
			g := gin.New()
			RegisterEnrolled(g.Group("/api/v1"), db, func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.AbortWithStatus(404) }, func(c *gin.Context) (Scope, bool) { return Scope{}, false }, func(context.Context) ([]*types.KnowledgeBase, error) { return nil, nil })
			get := func(ctx context.Context, path string) (int, string) {
				w := action(g, ctx, "GET", path, "")
				return w.Code, w.Body.String()
			}
			code, body := get(alice, "/catalog")
			require.Equal(t, 200, code)
			require.NotContains(t, body, kb)
			_, e = svc.EnrolledReaders(alice, kb)
			require.ErrorIs(t, e, bankaccess.ErrDenied)
			roster, e := svc.EnrolledReaders(admin, kb)
			require.NoError(t, e)
			require.Len(t, roster.Candidates, 2)
			_, e = svc.AssignEnrolled(admin, kb, "charlie", true, 1)
			require.ErrorIs(t, e, bankaccess.ErrDenied)
			changed, e := svc.AssignEnrolled(admin, kb, "alice", true, 1)
			require.NoError(t, e)
			require.Equal(t, int64(2), changed.Revision)
			_, e = svc.AssignEnrolled(admin, kb, "bob", true, 1)
			require.ErrorIs(t, e, bankaccess.ErrConflict)
			code, body = get(alice, "/catalog")
			require.Equal(t, 200, code, body)
			require.Contains(t, body, kb)
			require.NotContains(t, body, "Personal unrelated")
			code, body = get(bob, "/catalog")
			require.Equal(t, 200, code)
			require.NotContains(t, body, kb)
			code, _ = get(alice, "/other/sources")
			require.Equal(t, 404, code)
			path := "/" + kb + "/sources"
			code, body = get(alice, path)
			require.Equal(t, 200, code, body)
			require.Contains(t, body, published)
			require.NotContains(t, body, draft)
			require.NotContains(t, body, secure)
			search := action(g, alice, "POST", "/"+kb+"/search", `{"query":"sanitized"}`)
			require.Equal(t, 200, search.Code, search.Body.String())
			require.Contains(t, search.Body.String(), published)
			require.NotContains(t, search.Body.String(), secure)
			read := path + "/" + published + "/citations/" + published + "?version=1&policy=2&chunk_version=1"
			code, body = get(alice, read)
			require.Equal(t, 200, code, body)
			require.Contains(t, body, "sanitized content")
			require.NotContains(t, body, "draft/source")
			code, _ = get(bob, read)
			require.Equal(t, 404, code)
			ds, e := svc.DecideEnrolled(alice, kb, []bankaccess.Resource{{TenantID: 1, KBID: kb, NativeAllowed: true}}, bankaccess.Catalog)
			require.NoError(t, e)
			require.True(t, ds[0].Allowed)
			_, e = svc.DecideEnrolled(alice, kb, nil, bankaccess.Download)
			require.ErrorIs(t, e, bankaccess.ErrDenied)
			_, e = svc.AssignEnrolled(admin, kb, "alice", false, 2)
			require.NoError(t, e)
			require.Error(t, svc.ReleaseEnrolled(alice, []bankaccess.EnrolledReceipt{ds[0].Receipt}))
			code, body = get(alice, read)
			require.Equal(t, 404, code, body)
			require.NotContains(t, body, published)
			_, e = svc.AssignEnrolled(admin, kb, "alice", true, 3)
			require.NoError(t, e)
			run("UPDATE bank_enrollments SET department_id='dept-b' WHERE user_id='alice'")
			run("UPDATE bank_enrollments SET department_id='dept-a' WHERE user_id='alice'")
			code, body = get(alice, "/catalog")
			require.Equal(t, 200, code)
			require.NotContains(t, body, kb)
			var n int64
			require.NoError(t, db.Table("bank_reader_changes").Where("actor_id='manager' AND user_id='alice'").Count(&n).Error)
			require.Equal(t, int64(3), n)
			require.NoError(t, db.Table("bank_access_events").Where("actor_id='alice' AND kb_id=? AND outcome='allowed'", kb).Count(&n).Error)
			require.Positive(t, n)
		})
	}
}
