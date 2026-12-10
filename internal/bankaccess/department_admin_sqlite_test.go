//go:build cgo

package bankaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type preparedFunc func(context.Context, *types.KnowledgeBase) error

func (f preparedFunc) PrepareKnowledgeBase(ctx context.Context, kb *types.KnowledgeBase) error {
	return f(ctx, kb)
}

func newDepartmentFixture(t *testing.T) (*Service, Policy, context.Context) {
	t.Helper()
	s, p := openTrainingStore(t)
	if e := s.db.AutoMigrate(&types.KnowledgeBase{}); e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{
		"CREATE TABLE users(id TEXT PRIMARY KEY, username TEXT, is_active BOOLEAN NOT NULL, deleted_at DATETIME)",
		"INSERT INTO users VALUES ('reader','训练管理员',1,NULL),('admin','同部成员',1,NULL),('other','其他部门',1,NULL)",
		"UPDATE knowledge_bases SET creator_id='admin' WHERE id='controlled'",
		"INSERT INTO knowledge_bases (id,tenant_id,name) VALUES ('sibling',42,'另一部门的保密库')",
		"INSERT INTO bank_access_libraries (tenant_id,kb_id) VALUES (42,'sibling')",
	} {
		if e := s.db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	m := p.Members["reader"]
	m.DepartmentAdmin = true
	p.Members["reader"] = m
	p.DepartmentLabels = map[string]string{"training": "合成培训部", "ops": "合成运营部"}
	p.Libraries["sibling"] = LibraryPolicy{Department: "ops", Scope: Scope{Classification: Internal}}
	putTrainingPolicy(t, s.db, 1, p)
	return s, p, BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
}

func TestDepartmentAPIUsesScopedDirectoryAndNativeCreate(t *testing.T) {
	s, _, manager := newDepartmentFixture(t)
	member := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner)) // policy admin, not department admin
	other := BindInteractiveRequest(authenticated("other", types.TenantRoleViewer))
	prep := preparedFunc(func(ctx context.Context, kb *types.KnowledgeBase) error { kb.EnsureDefaults(); return nil })
	hit := func(ctx context.Context, method, path, body string, want int) string {
		t.Helper()
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx); c.Next() })
		Register(r.Group("/api/v1"), s, RouteCapabilities{NativeKB: prep})
		o := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/bank/access"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(o, req)
		if o.Code != want || !strings.Contains(o.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s %s = %d, wanted %d: %s", method, path, o.Code, want, o.Body.String())
		}
		return o.Body.String()
	}
	const libs = "/department/libraries"
	for _, ctx := range []context.Context{member, other, WithoutHumanAccess(manager)} {
		hit(ctx, "GET", libs, "", 403)
	}
	raw := hit(manager, "GET", libs, "", 200)
	for _, x := range []string{"合成培训部", "Synthetic Controlled Library", "e-admin", "同部成员", `"can_rename":false`} {
		if !strings.Contains(raw, x) {
			t.Fatal("missing", x, raw)
		}
	}
	for _, x := range []string{"e-reader", "e-other", "sibling", "Synthetic Ordinary", "其他部门"} {
		if strings.Contains(raw, x) {
			t.Fatal("disclosed", x, raw)
		}
	}
	if !strings.Contains(hit(manager, "GET", "/whoami", "", 200), `"department_administrator":true`) {
		t.Fatal("missing scoped capability")
	}
	if strings.Contains(hit(member, "GET", "/whoami", "", 200), `"department_administrator":true`) {
		t.Fatal("global admin implies department admin")
	}
	hit(manager, "GET", "/policy", "", 403)
	hit(manager, "GET", "/audit", "", 403)
	hit(manager, "POST", libs, `{"revision":1,"name":"合成库","department":"ops"}`, 400)
	hit(manager, "POST", libs, `{"revision":1,"name":"A","Name":"B"}`, 400)
	hit(manager, "PATCH", libs+"/controlled", `{"revision":1,"name":"非本人创建"}`, 403)
	hit(manager, "GET", libs+"/sibling/readers", "", 403)
	hit(manager, "PUT", libs+"/controlled/readers", `{"revision":1,"employee_id":"e-other","enabled":true}`, 403)
	hit(manager, "PUT", libs+"/controlled/readers", `{"revision":1,"employee_id":"e-reader","enabled":true}`, 403)
	hit(manager, "PUT", libs+"/controlled/readers", `{"revision":1,"employee_id":"e-admin"}`, 400)
	r := hit(manager, "POST", libs, `{"revision":1,"name":"合成制度库"}`, 200)
	var created struct {
		Data DepartmentChange `json:"data"`
	}
	if json.Unmarshal([]byte(r), &created) != nil || created.Data.Revision != 2 || created.Data.KBID == "" {
		t.Fatal(r)
	}
	id := created.Data.KBID
	if ok, e := s.IsControlled(manager, 42, id); !ok || e != nil {
		t.Fatal("new native row without marker", e)
	}
	if got := hit(manager, "GET", "/workspaces", "", 200); strings.Contains(got, id) {
		t.Fatal("creation implied content access")
	}
	if got := hit(manager, "GET", libs, "", 200); !strings.Contains(got, id) || !strings.Contains(got, `"can_rename":true`) {
		t.Fatal(got)
	}
	hit(manager, "PATCH", libs+"/"+id, `{"revision":1,"name":"旧版"}`, 409)
	hit(manager, "PATCH", libs+"/"+id, `{"revision":2,"name":"新的合成库名"}`, 200)
	if got := hit(manager, "GET", libs, "", 200); !strings.Contains(got, "新的合成库名") {
		t.Fatal(got)
	}
	hit(manager, "PUT", libs+"/"+id+"/readers", `{"revision":3,"employee_id":"e-admin","enabled":true}`, 200)
	if got := hit(manager, "GET", libs+"/"+id+"/readers", "", 200); !strings.Contains(got, `"employee_ids":["e-admin"]`) {
		t.Fatal(got)
	}
	if got := hit(member, "GET", "/workspaces", "", 200); !strings.Contains(got, id) {
		t.Fatal("assigned library absent", got)
	}
	if got := hit(other, "GET", "/workspaces", "", 200); strings.Contains(got, id) {
		t.Fatal("cross-dept library listed", got)
	}
	doc := Resource{TenantID: 42, KBID: id, DocID: "synthetic", Version: 1, FolderKnown: true, NativeAllowed: true}
	for _, op := range []Action{ReadDerived, Search, Cite, Download, ReadOriginal, Share, Print, Author, Review} {
		want := op == ReadDerived || op == Search || op == Cite
		decision, e := s.Decide(member, doc, op)
		if e != nil || decision.Allowed != want {
			t.Fatal(op, decision, e)
		}
	}
	hit(manager, "PUT", libs+"/"+id+"/readers", `{"revision":4,"employee_id":"e-admin","enabled":false}`, 200)
	if got := hit(member, "GET", "/workspaces", "", 200); strings.Contains(got, id) {
		t.Fatal("remains after revocation", got)
	}
	if got := hit(member, "GET", "/audit?action=department_reader_grant", "", 200); !strings.Contains(got, deptGrant) {
		t.Fatal("missing audit", got)
	}
}

func TestDepartmentCreateAtomicOnFailureAndRevocation(t *testing.T) {
	s, _, a := newDepartmentFixture(t)
	count := func(table string) int64 {
		t.Helper()
		var n int64
		if e := s.db.Table(table).Count(&n).Error; e != nil {
			t.Fatal(e)
		}
		return n
	}
	before := count("knowledge_bases")
	markers := count("bank_access_libraries")
	if e := s.db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON bank_access_events BEGIN SELECT RAISE(ABORT,'fixture'); END").Error; e != nil {
		t.Fatal(e)
	}
	prepare := preparedFunc(func(_ context.Context, k *types.KnowledgeBase) error { k.EnsureDefaults(); return nil })
	if _, e := s.CreateDepartmentLibrary(a, 1, "应回滚", prepare); !errors.Is(e, ErrUnavailable) {
		t.Fatal(e)
	}
	if count("knowledge_bases") != before || count("bank_access_libraries") != markers {
		t.Fatal("partial new row or marker")
	}
	revoke := preparedFunc(func(_ context.Context, _ *types.KnowledgeBase) error {
		return s.db.Exec("UPDATE tenant_members SET role='viewer' WHERE tenant_id=42 AND user_id='reader'").Error
	})
	if _, e := s.CreateDepartmentLibrary(a, 1, "撤销中", revoke); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if count("knowledge_bases") != before {
		t.Fatal("downgraded actor committed")
	}
}

func TestDepartmentAssignmentNarrowsWithNativeAndDirectoryScope(t *testing.T) {
	s, p, a := newDepartmentFixture(t)
	manager := p.Members["reader"]
	manager.Groups = nil
	p.Members["reader"] = manager
	target := p.Members["admin"]
	p.DepartmentReaders = map[string]map[string]bool{"controlled": {target.EmployeeID: true}}
	putTrainingPolicy(t, s.db, 2, p)
	member := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	doc := Resource{TenantID: 42, KBID: "controlled", DocID: "doc-a", Version: 1, FolderKnown: true, NativeAllowed: true}
	decide := func(want bool) {
		t.Helper()
		d, e := s.Decide(member, doc, ReadDerived)
		if e != nil || d.Allowed != want {
			t.Fatal(d, e)
		}
	}
	decide(true)
	doc.NativeAllowed = false
	decide(false)
	doc.NativeAllowed = true
	lib := p.Libraries["controlled"]
	lib.Documents["doc-a"] = DocumentPolicy{Scope: Scope{Rules: []Rule{policyRule(ReadDerived, "employee", target.EmployeeID, "deny", false)}}}
	p.Libraries["controlled"] = lib
	putTrainingPolicy(t, s.db, 3, p)
	decide(false)
	delete(lib.Documents, "doc-a")
	p.Libraries["controlled"] = lib
	target.Department = "ops"
	p.Members["admin"] = target
	putTrainingPolicy(t, s.db, 4, p)
	decide(false)
	p.Members["admin"] = Member{Department: "training", EmployeeID: target.EmployeeID, Clearance: Public, Active: true}
	putTrainingPolicy(t, s.db, 5, p)
	decide(false)
	if e := s.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=42 AND user_id='reader'").Error; e != nil {
		t.Fatal(e)
	}
	if _, e := s.DepartmentLibraries(a); !errors.Is(e, ErrDenied) {
		t.Fatalf("suspended role/identity unavailable: %v", e)
	}
}
