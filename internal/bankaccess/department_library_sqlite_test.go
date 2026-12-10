//go:build cgo

package bankaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func libraryFixture(t *testing.T) (*Service, Policy) {
	t.Helper()
	s, p := openTrainingStore(t)
	run := func(q string) {
		t.Helper()
		if e := s.db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	// Disposable synthetic database only. Use the actual native KnowledgeBase type.
	if e := s.db.Migrator().DropTable(&types.KnowledgeBase{}); e != nil {
		t.Fatal(e)
	}
	if e := s.db.AutoMigrate(&types.KnowledgeBase{}); e != nil {
		t.Fatal(e)
	}
	run("CREATE TABLE users(id TEXT PRIMARY KEY, username TEXT, is_active BOOLEAN, deleted_at DATETIME)")
	run("CREATE TABLE tenants(id INTEGER PRIMARY KEY, default_settings TEXT, deleted_at DATETIME)")
	run("CREATE TABLE models(id TEXT PRIMARY KEY, tenant_id INTEGER, type TEXT,status TEXT,is_builtin BOOLEAN,deleted_at DATETIME)")
	run("INSERT INTO tenants VALUES(42,'{\"embedding_model_id\":\"approved-local\"}',NULL)")
	run("INSERT INTO models VALUES('approved-local',42,'Embedding','active',FALSE,NULL)")
	run("INSERT INTO users VALUES('admin','营业部经理',TRUE,NULL),('reader','运营投稿岗',TRUE,NULL),('reviewer','运营复核岗',TRUE,NULL),('viewer','运营查询岗',TRUE,NULL),('other','授信查询岗',TRUE,NULL)")
	run("INSERT INTO tenant_members VALUES(42,'reviewer','contributor','active',NULL),(42,'viewer','viewer','active',NULL)")
	b, e := os.ReadFile("../../migrations/sqlite/000057_bank_library_duties.up.sql")
	if e != nil {
		t.Fatal(e)
	}
	run(string(b))
	p.Organizations = map[string]string{"head": "样例银行"}
	p.DepartmentOrganizations = map[string]string{"training": "head", "ops": "head"}
	p.DepartmentLabels = map[string]string{"training": "运营管理部", "ops": "授信管理部"}
	for _, id := range []string{"reviewer", "viewer"} {
		p.Members[id] = Member{Active: true, EmployeeID: "e-" + id, Department: "training", Clearance: Internal}
	}
	m := p.Members["admin"]
	m.DepartmentManager = true
	p.Members["admin"] = m
	m = p.Members["reader"]
	m.CanCreateLibrary = true
	p.Members["reader"] = m
	putTrainingPolicy(t, s.db, 1, p)
	return s, p
}
func llActor(id string, role types.TenantRole) context.Context {
	return BindInteractiveRequest(authenticated(id, role))
}
func TestDepartmentLibraryHTTPFullDutyLifecycle(t *testing.T) {
	s, _ := libraryFixture(t)
	actor := func(id string) context.Context {
		r := types.TenantRoleContributor
		if id == "admin" {
			r = types.TenantRoleOwner
		} else if id == "viewer" || id == "other" {
			r = types.TenantRoleViewer
		}
		return llActor(id, r)
	}
	hit := func(id, method, path, body string) (int, string) {
		t.Helper()
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(actor(id)); c.Next() })
		registerDepartmentLibraries(r.Group("/api/v1"), s)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/bank/libraries"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("cacheable")
		}
		return rec.Code, rec.Body.String()
	}
	expect := func(id, method, path, body string, want int) string {
		t.Helper()
		c, b := hit(id, method, path, body)
		if c != want {
			t.Fatalf("%s %s %s: got %d want %d %s", id, method, path, c, want, b)
		}
		return b
	}
	name := "运营交接制度"
	expect("viewer", "POST", "", `{"revision":1,"name":"未授权库"}`, 403)
	expect("admin", "POST", "", `{"revision":1,"name":"库","department":"ops"}`, 400)
	created := expect("reader", "POST", "", `{"revision":1,"name":"运营交接制度"}`, 200)
	var result struct{ Data LibraryChange }
	if json.Unmarshal([]byte(created), &result) != nil || result.Data.Library.ID == "" || result.Data.Library.CanManage || result.Data.Revision != 2 {
		t.Fatal(created)
	}
	id := result.Data.Library.ID
	base := "/" + id
	var marker int64
	if s.db.Table("bank_access_libraries").Where("tenant_id=? AND kb_id=?", 42, id).Count(&marker).Error != nil || marker != 1 {
		t.Fatal("not a marked native library")
	}
	if b := expect("admin", "GET", "", "", 200); !strings.Contains(b, name) || !strings.Contains(b, `"can_manage":true`) {
		t.Fatal(b)
	}
	if b := expect("viewer", "GET", "", "", 200); strings.Contains(b, name) {
		t.Fatal("unknown library leaked", b)
	}
	if b := expect("other", "GET", "", "", 200); strings.Contains(b, name) {
		t.Fatal("department title leaked", b)
	}
	expect("other", "GET", base+"/members", "", 403)
	expect("reader", "GET", base+"/members", "", 403)
	expect("reader", "PATCH", base, `{"revision":2,"name":"被拒"}`, 403)
	expect("admin", "PATCH", base, `{"revision":1,"name":"旧版本"}`, 409)
	expect("admin", "PATCH", base, `{"revision":2,"name":"营业交接指引"}`, 200)
	if b := expect("admin", "GET", base+"/members", "", 200); strings.Contains(b, "授信查询岗") || !strings.Contains(b, "运营复核岗") {
		t.Fatal(b)
	}
	expect("admin", "PUT", base+"/members/admin", `{"revision":3,"roles":["reader"]}`, 403)
	expect("admin", "PUT", base+"/members/other", `{"revision":3,"roles":["reader"]}`, 403)
	expect("admin", "PUT", base+"/members/viewer", `{"revision":3,"roles":["author"]}`, 403)
	expect("admin", "PUT", base+"/members/reader", `{"revision":3,"roles":["author"]}`, 200)
	expect("admin", "PUT", base+"/members/reviewer", `{"revision":4,"roles":["reviewer"]}`, 200)
	expect("admin", "PUT", base+"/members/viewer", `{"revision":5,"roles":["reader"]}`, 200)
	if b := expect("reader", "GET", base+"/reviewers", "", 200); !strings.Contains(b, "运营复核岗") || strings.Contains(b, "运营投稿岗") || strings.Contains(b, "营业部经理") {
		t.Fatal(b)
	}
	expect("viewer", "GET", base+"/reviewers", "", 403)
	r := Resource{TenantID: 42, KBID: id, DocID: "one-document", Version: 1, FolderKnown: true, NativeAllowed: true}
	for _, a := range []Action{ReadDerived, Search, Cite} {
		d, e := s.Decide(actor("viewer"), r, a)
		if e != nil || !d.Allowed {
			t.Fatal(a, d, e)
		}
	}
	for _, u := range []string{"admin", "reader", "reviewer", "other"} {
		d, e := s.Decide(actor(u), r, ReadDerived)
		if e != nil || d.Allowed {
			t.Fatal("metadata duty or management gave body", u, d, e)
		}
	}
	if d, _ := s.Decide(actor("viewer"), r, Download); d.Allowed {
		t.Fatal("original download granted")
	}
	expect("admin", "PUT", base+"/members/viewer", `{"revision":6,"roles":[]}`, 200)
	if d, _ := s.Decide(actor("viewer"), r, ReadDerived); d.Allowed {
		t.Fatal("old resource still granted")
	}
	expect("admin", "PUT", base+"/members/reviewer", `{"revision":7,"roles":[]}`, 200)
	if b := expect("reader", "GET", base+"/reviewers", "", 200); strings.Contains(b, "运营复核岗") {
		t.Fatal(b)
	}
	var n int64
	if s.db.Table("bank_library_duty_changes").Where("target_user_id=?", "viewer").Count(&n).Error != nil || n != 2 {
		t.Fatal("audit did not persist both grant and removal", n)
	}
	if blocked, e := s.NativeWorkspaceCreationBlocked(actor("reader")); !blocked || e != nil {
		t.Fatal(blocked, e)
	}
}
func TestDepartmentLibraryAtomicSetupAndEligibility(t *testing.T) {
	s, p := libraryFixture(t)
	ctx := llActor("admin", types.TenantRoleOwner)
	if e := s.db.Exec("UPDATE tenants SET default_settings='{}' WHERE id=42").Error; e != nil {
		t.Fatal(e)
	}
	if _, e := s.ChangeDepartmentLibrary(ctx, "", "配置缺失样例", 1); !errors.Is(e, ErrLibrarySetup) {
		t.Fatal(e)
	}
	var count int64
	s.db.Model(&types.KnowledgeBase{}).Count(&count)
	if count != 0 {
		t.Fatal("half-created ordinary KB")
	}
	if e := s.db.Exec("UPDATE tenants SET default_settings=?", "{\"embedding_model_id\":\"approved-local\"}").Error; e != nil {
		t.Fatal(e)
	}
	if e := s.db.Exec("CREATE TRIGGER reject_library_audit BEFORE INSERT ON bank_access_events BEGIN SELECT RAISE(ABORT,'synthetic rollback');END;").Error; e != nil {
		t.Fatal(e)
	}
	if _, e := s.ChangeDepartmentLibrary(ctx, "", "原子失败样例", 1); !errors.Is(e, ErrUnavailable) {
		t.Fatal(e)
	}
	s.db.Model(&types.KnowledgeBase{}).Count(&count)
	if count != 0 {
		t.Fatal("no atomic rollback")
	}
	if e := s.db.Exec("DROP TRIGGER reject_library_audit").Error; e != nil {
		t.Fatal(e)
	}
	v, e := s.ChangeDepartmentLibrary(ctx, "", "营业指引", 1)
	if e != nil {
		t.Fatal(e)
	}
	id := v.Library.ID
	if _, e = s.ChangeDepartmentLibrary(ctx, "", "营业指引", 2); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if _, e = s.SetDepartmentLibraryRoles(ctx, id, "reader", 2, []string{"author"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SetDepartmentLibraryRoles(ctx, id, "reviewer", 3, []string{"reviewer"}); e != nil {
		t.Fatal(e)
	}
	au := llActor("reader", types.TenantRoleContributor)
	check := func(who string) error {
		return s.db.Transaction(func(tx *gorm.DB) error { return s.ReviewerEligible(au, tx, id, who) })
	}
	if e = check("reviewer"); e != nil {
		t.Fatal(e)
	}
	if e = check("reader"); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if e = s.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=42 AND user_id='reviewer'").Error; e != nil {
		t.Fatal(e)
	}
	if e = check("reviewer"); !errors.Is(e, ErrDenied) {
		t.Fatal("stale picker accepted", e)
	}
	// Existing scoped rules (including conditional/group policy) are never
	// erased by a simple department duty edit.
	st, e := s.state(ctx, 42)
	if e != nil {
		t.Fatal(e)
	}
	l := st.value.Libraries[id]
	l.Rules = append(l.Rules, policyRule(Catalog, "group", "readers", "allow", false))
	st.value.Libraries[id] = l
	putTrainingPolicy(t, s.db, 8, st.value)
	people, e := s.DepartmentLibraryMembers(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	i := slices.IndexFunc(people.Members, func(m LibraryMember) bool { return m.UserID == "reader" })
	if i < 0 || !people.Members[i].AdditionalPolicy || len(people.Members[i].AssignableRoles) > 0 {
		t.Fatal(people)
	}
	if _, e = s.SetDepartmentLibraryRoles(ctx, id, "reader", 8, []string{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	legacy := p
	legacy.DepartmentOrganizations = nil
	legacy.Organizations = nil
	putTrainingPolicy(t, s.db, 9, legacy)
	if blocked, e := s.NativeWorkspaceCreationBlocked(au); blocked || e != nil {
		t.Fatal("native ordinary mode was changed for unmapped legacy membership", blocked, e)
	}
}

func TestLibraryScopeReturningStaffAndWorkspaceFence(t *testing.T) {
	s, p := libraryFixture(t)
	admin := llActor("admin", types.TenantRoleOwner)
	viewer := llActor("viewer", types.TenantRoleViewer)
	kb, e := s.ChangeDepartmentLibrary(admin, "", "历史授权样例", 1)
	if e != nil {
		t.Fatal(e)
	}
	id := kb.Library.ID
	st, e := s.state(admin, 42)
	if e != nil {
		t.Fatal(e)
	}
	// Directory operator has removed the prior grant on move/disable. Its past
	// lease remains in policy; on return there is still no current library duty.
	l := st.value.Libraries[id]
	for _, a := range libraryRoleActions["reader"] {
		l.Rules = append(l.Rules, Rule{Action: a, Subject: Subject{Kind: "employee", ID: st.value.Members["viewer"].EmployeeID}, Effect: "allow", CrossDepartment: true, ExpiresAt: "2000-01-01T00:00:00Z"})
	}
	st.value.Libraries[id] = l
	putTrainingPolicy(t, s.db, 3, st.value)
	r := Resource{TenantID: 42, KBID: id, DocID: "demo-version", Version: 1, FolderKnown: true, NativeAllowed: true}
	if d, e := s.Decide(viewer, r, ReadDerived); e != nil || d.Allowed {
		t.Fatal("return implicitly reactivated old permission", d, e)
	}
	if _, e = s.SetDepartmentLibraryRoles(admin, id, "viewer", 3, []string{"reader"}); e != nil {
		t.Fatal("past role prevented explicit re-grant", e)
	}
	if d, e := s.Decide(viewer, r, ReadDerived); e != nil || !d.Allowed {
		t.Fatal("new grant ineffective", d, e)
	}
	if _, e = s.SetDepartmentLibraryRoles(admin, id, "viewer", 4, []string{}); e != nil {
		t.Fatal(e)
	}
	if d, _ := s.Decide(viewer, r, ReadDerived); d.Allowed {
		t.Fatal("removal failed")
	}
	for _, user := range []string{"unassigned", "disabled", "api-principal", "viewer"} {
		c := types.WithCaller(context.Background(), types.Caller{TenantID: 42, UserID: user})
		if blocked, e := s.NativeWorkspaceCreationBlocked(c); !blocked || e != nil {
			t.Fatal(user, blocked, e)
		}
	}
	p.Organizations = nil
	p.DepartmentOrganizations = nil
	m := p.Members["admin"]
	m.DirectoryAdmin = true
	m.Active = false
	p.Members["admin"] = m
	putTrainingPolicy(t, s.db, 6, p)
	if blocked, e := s.NativeWorkspaceCreationBlocked(viewer); !blocked || e != nil {
		t.Fatal("bootstrap should not allow ordinary fallback", blocked, e)
	}
}

func TestDepartmentLibraryShowsOwningOrganizationOnCrossDepartmentDiscovery(t *testing.T) {
	s, _ := libraryFixture(t)
	admin := llActor("admin", types.TenantRoleOwner)
	other := llActor("other", types.TenantRoleViewer)
	lib, e := s.ChangeDepartmentLibrary(admin, "", "异机构可见目录", 1)
	if e != nil {
		t.Fatal(e)
	}
	st, e := s.state(admin, 42)
	if e != nil {
		t.Fatal(e)
	}
	st.value.Organizations["branch"] = "分行示例"
	st.value.DepartmentOrganizations["ops"] = "branch"
	l := st.value.Libraries[lib.Library.ID]
	l.Rules = append(l.Rules, policyRule(Catalog, "employee", st.value.Members["other"].EmployeeID, "allow", true))
	st.value.Libraries[lib.Library.ID] = l
	putTrainingPolicy(t, s.db, 3, st.value)
	got, e := s.ListDepartmentLibraries(other)
	if e != nil || len(got.Libraries) != 1 {
		t.Fatal(got, e)
	}
	row := got.Libraries[0]
	if row.Organization == nil || row.Organization.ID != "head" || row.Department.ID != "training" || row.CanManage {
		t.Fatal(row)
	}
}

func TestReviewerPickerPreservesExistingExplicitCrossDepartmentGrant(t *testing.T) {
	s, _ := libraryFixture(t)
	admin := llActor("admin", types.TenantRoleOwner)
	author := llActor("reader", types.TenantRoleContributor)
	lib, e := s.ChangeDepartmentLibrary(admin, "", "营业部交接制度", 1)
	if e != nil {
		t.Fatal(e)
	}
	id := lib.Library.ID
	if _, e = s.SetDepartmentLibraryRoles(admin, id, "reader", 2, []string{"author"}); e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{
		"UPDATE tenant_members SET role='contributor' WHERE tenant_id=42 AND user_id='other'",
		"INSERT INTO tenant_members VALUES(42,'out-expired','contributor','active',NULL),(42,'out-not-granted','contributor','active',NULL),(42,'out-viewer','viewer','active',NULL)",
		"INSERT INTO users VALUES('out-expired','已到期复核岗',TRUE,NULL),('out-not-granted','未受权人员',TRUE,NULL),('out-viewer','无原生写资格',TRUE,NULL)",
	} {
		if e := s.db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	st, e := s.state(admin, 42)
	if e != nil {
		t.Fatal(e)
	}
	l := st.value.Libraries[id]
	now := time.Now().UTC()
	for _, u := range []string{"out-expired", "out-not-granted", "out-viewer"} {
		st.value.Members[u] = Member{Active: true, EmployeeID: "e-" + u, Department: "ops", Clearance: Internal}
	}
	for _, spec := range []struct {
		person string
		at     time.Time
	}{
		{"other", now.Add(time.Hour)}, {"out-expired", now.Add(-time.Hour)}, {"out-viewer", now.Add(time.Hour)},
	} {
		m := st.value.Members[spec.person]
		r := policyRule(Review, "employee", m.EmployeeID, "allow", true)
		r.ExpiresAt = spec.at.Format(time.RFC3339Nano)
		l.Rules = append(l.Rules, r)
	}
	st.value.Libraries[id] = l
	putTrainingPolicy(t, s.db, 4, st.value)

	getChoices := func(ctx context.Context, want int) string {
		t.Helper()
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx); c.Next() })
		registerDepartmentLibraries(r.Group("/api/v1"), s)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/bank/libraries/"+id+"/reviewers", nil))
		if rec.Code != want {
			t.Fatalf("picker got %d wanted %d: %s", rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	got := getChoices(author, 200)
	if !strings.Contains(got, "授信查询岗") {
		t.Fatal(got)
	}
	for _, excluded := range []string{"已到期复核岗", "未受权人员", "无原生写资格", "运营投稿岗", "department", "employee_id", "email"} {
		if strings.Contains(got, excluded) {
			t.Fatalf("picker exposed %q: %s", excluded, got)
		}
	}
	getChoices(admin, 403) // metadata management is not authorship
	roster, e := s.DepartmentLibraryMembers(admin, id)
	if e != nil || slices.ContainsFunc(roster.Members, func(m LibraryMember) bool { return m.UserID == "other" }) {
		t.Fatal("library roster crossed departmental boundary", roster, e)
	}
	check := func(who string) error {
		return s.db.Transaction(func(tx *gorm.DB) error { return s.ReviewerEligible(author, tx, id, who) })
	}
	if e := check("other"); e != nil {
		t.Fatal("live exact assignment rejected", e)
	}
	for _, denied := range []string{"reader", "out-expired", "out-not-granted", "out-viewer"} {
		if e := check(denied); !errors.Is(e, ErrDenied) {
			t.Fatalf("assignment %q should be unavailable: %v", denied, e)
		}
	}
	if e = s.db.Exec("UPDATE users SET is_active=FALSE WHERE id='other'").Error; e != nil {
		t.Fatal(e)
	}
	if e := check("other"); !errors.Is(e, ErrDenied) {
		t.Fatal("assignment survived user deactivation", e)
	}
	if got := getChoices(author, 200); !strings.Contains(got, `"reviewers":[]`) {
		t.Fatal(got)
	}
}
