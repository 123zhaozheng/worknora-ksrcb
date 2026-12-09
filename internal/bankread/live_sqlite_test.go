//go:build cgo

package bankread

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Real policy, publication projections and audit tables on SQLite through
// the production registrar. Native identities and the outer native grant are
// synthetic fixtures; they do not claim whole-product auth/browser coverage.
func TestGovernedSQLiteHTTPSourceReadSearchCitationAndReleaseAudit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:bank-derived-live-fixture?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"000054_bank_access.up.sql", "000055_bank_publication.up.sql"} {
		migration, err := os.ReadFile("../../migrations/sqlite/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(migration))
	}
	exec("CREATE TABLE tenant_members(tenant_id INTEGER,user_id TEXT,role TEXT,status TEXT,deleted_at DATETIME)")
	exec("CREATE TABLE knowledges(id TEXT,tenant_id INTEGER,knowledge_base_id TEXT,title TEXT,parse_status TEXT,enable_status TEXT,type TEXT,source TEXT,channel TEXT,deleted_at DATETIME,folder_path TEXT)")
	exec("CREATE TABLE chunks(id TEXT,knowledge_id TEXT,tenant_id INTEGER,knowledge_base_id TEXT,content TEXT,chunk_index INTEGER,content_revision INTEGER,is_enabled BOOL,index_status TEXT,chunk_type TEXT,deleted_at DATETIME)")
	exec("INSERT INTO tenant_members VALUES (9,'employee-a','viewer','active',NULL), (9,'employee-b','viewer','active',NULL)")
	kb, ordinaryKB := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO bank_access_libraries (tenant_id,kb_id) VALUES (9,?)", kb)
	var allowed []bankaccess.Rule
	for _, act := range []bankaccess.Action{bankaccess.Catalog, bankaccess.ReadDerived, bankaccess.Search, bankaccess.Cite} {
		allowed = append(allowed, bankaccess.Rule{Action: act, Subject: bankaccess.Subject{ID: "training", Kind: "department"}, Effect: "allow"})
	}
	policy, err := json.Marshal(bankaccess.Policy{
		Members: map[string]bankaccess.Member{
			"employee-a": {Active: true, EmployeeID: "FIXTURE-42", Department: "training", Clearance: bankaccess.Internal},
			"employee-b": {Active: true, EmployeeID: "FIXTURE-43", Department: "support", Clearance: bankaccess.Internal},
		},
		Libraries: map[string]bankaccess.LibraryPolicy{
			kb: {Scope: bankaccess.Scope{Classification: bankaccess.Internal, Rules: allowed}, Department: "training",
				Folders: map[string]bankaccess.Scope{"restricted": {Classification: bankaccess.Confidential}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO bank_access_policies (tenant_id,revision,policy_json) VALUES (9,1,?)", string(policy))
	type sample struct {
		doc, chunk, folder, title, state string
		current                          int
	}
	samples := []sample{
		{uuid.NewString(), uuid.NewString(), "training", "Published fictional memo", "published", 1},
		{uuid.NewString(), uuid.NewString(), "restricted", "Confidential fictional memo", "published", 1},
		{uuid.NewString(), uuid.NewString(), "training", "Unpublished fictional memo", "submitted", 0},
	}
	author, reviewer := uuid.NewString(), uuid.NewString()
	head := uuid.NewString()
	for i, s := range samples {
		id := uuid.NewString()
		if i == 0 {
			id = head
		}
		exec("INSERT INTO bank_publication_records (tenant_id,kb_id,record_id,author_id,latest_version,active_version) VALUES (9,?,?,?,1,?)", kb, id, author, s.current)
		exec("INSERT INTO bank_publication_versions (tenant_id,kb_id,record_id,number,native_id,author_id,reviewer_id,title,content,status,revision) VALUES (9,?,?,1,?,?,?,?,?,?,1)", kb, id, s.doc, author, reviewer, s.title, "Fictional content input", s.state)
		exec("INSERT INTO knowledges VALUES (?,9,?,?,'completed','enabled','manual','manual','bank_publication',NULL,?)", s.doc, kb, s.title, s.folder)
		exec("INSERT INTO chunks VALUES (?,?,9,?,?,0,4,1,'ready','text',NULL)", s.chunk, s.doc, kb, "Fictional workstation procedure. "+s.title)
	}
	g := gin.New()
	Register(g.Group("/api/v1"), db, func(c *gin.Context) { c.Next() }, func(c *gin.Context) { c.Next() },
		func(c *gin.Context) (Scope, bool) {
			id := c.Param("id")
			return Scope{TenantID: 9, LibraryID: id, Title: "Fictional KB", NativeAllowed: true}, id == kb || id == ordinaryKB
		},
		func(context.Context) ([]*types.KnowledgeBase, error) {
			return []*types.KnowledgeBase{{TenantID: 9, ID: kb, Name: "Fictional KB", Description: "unneeded native KB description"}}, nil
		})
	web := bankaccess.BindInteractiveRequest(webFixture())
	path := "/" + kb
	departmentB := types.WithCaller(context.Background(), types.Caller{TenantID: 9, UserID: "employee-b", Role: types.TenantRoleViewer})
	departmentB = types.WithPrincipal(departmentB, types.Principal{Type: types.PrincipalWebUser, ID: "employee-b"})
	departmentB = bankaccess.BindInteractiveRequest(types.WithPrincipalAuthSource(departmentB, types.AuthSourceWeb))
	denied := action(g, departmentB, "GET", path+"/sources", "")
	const minimal = `{"code":"source_not_available","message":"source_not_available","success":false}`
	if denied.Code != 404 || denied.Body.String() != minimal {
		t.Fatal(denied.Code, denied.Body.String())
	}
	if w := action(g, departmentB, "GET", "/catalog", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":[]`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := action(g, departmentB, "GET", "/"+ordinaryKB+"/sources", ""); w.Code != 404 || w.Body.String() != minimal {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := action(g, webFixture(), "GET", path+"/sources", ""); w.Code != 404 || w.Body.String() != minimal {
		t.Fatal(w.Code, w.Body.String())
	}
	var denials []bankaccess.Event
	if err := db.Where("outcome=?", "denied").Find(&denials).Error; err != nil || len(denials) != 1 {
		t.Fatalf("want exactly one explicit confirmed event; count=%d error=%v", len(denials), err)
	}
	event := denials[0]
	if event.TenantID != 9 || event.ActorID != "employee-b" || event.KBID != kb || event.Action != "catalog" ||
		event.Reason != "not_granted" || event.DocID != "" || event.ResourceVersion != 0 || event.PolicyRevision != 1 {
		t.Fatalf("unexpected receipt: %+v", event)
	}
	if w := action(g, web, "GET", "/catalog", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Fictional KB") ||
		strings.Contains(w.Body.String(), "unneeded native") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := action(g, web, "POST", path+"/search", `{"query":"workstation procedure"}`); w.Code != 200 ||
		!strings.Contains(w.Body.String(), samples[0].title) || strings.Contains(w.Body.String(), samples[1].title) ||
		strings.Contains(w.Body.String(), samples[2].title) {
		t.Fatal(w.Code, w.Body.String())
	}
	cite := path + "/sources/" + samples[0].doc + "/citations/" + samples[0].chunk + "?version=1&policy=1&chunk_version=4"
	if w := action(g, web, "GET", cite, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "workstation procedure") {
		t.Fatal(w.Code, w.Body.String())
	}
	var count int64
	if err := db.Table("bank_access_events").Count(&count).Error; err != nil || count < 3 {
		t.Fatalf("release audit not written: count %d error %v", count, err)
	}
	exec("UPDATE bank_access_policies SET revision=2 WHERE tenant_id=9")
	if w := action(g, web, "GET", cite, ""); w.Code != 409 || strings.Contains(w.Body.String(), "workstation") {
		t.Fatal(w.Code, w.Body.String())
	}
	exec("DROP TABLE bank_access_events")
	if w := action(g, departmentB, "GET", path+"/sources", ""); w.Code != denied.Code || w.Body.String() != denied.Body.String() ||
		w.Header().Get("Cache-Control") != denied.Header().Get("Cache-Control") {
		t.Fatal(w.Code, w.Body.String())
	}
	updated := strings.Replace(cite, "policy=1", "policy=2", 1)
	if w := action(g, web, "GET", updated, ""); w.Code != 503 || strings.Contains(w.Body.String(), "workstation") {
		t.Fatal(w.Code, w.Body.String())
	}
	exec("UPDATE bank_publication_records SET active_version=0 WHERE record_id=?", head)
	if w := action(g, web, "GET", cite, ""); w.Code != 404 || strings.Contains(w.Body.String(), "workstation") {
		t.Fatal(w.Code, w.Body.String())
	}
	exec("UPDATE tenant_members SET deleted_at=CURRENT_TIMESTAMP WHERE tenant_id=9")
	if w := action(g, web, "GET", path, ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
}
