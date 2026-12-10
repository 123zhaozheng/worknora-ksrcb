//go:build cgo

package bankaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"os"
	"testing"
)

func directoryFixture(t *testing.T) (*Service, Policy, context.Context, context.Context) {
	t.Helper()
	s, p := openTrainingStore(t)
	migration, e := os.ReadFile("../../migrations/sqlite/000058_bank_directory_change_targets.up.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.db.Exec(string(migration)).Error; e != nil {
		t.Fatal(e)
	}
	for _, sql := range []string{
		"CREATE TABLE users(id TEXT PRIMARY KEY, username TEXT, is_active BOOLEAN, deleted_at DATETIME)",
		"INSERT INTO users VALUES ('admin','组织专员',1,NULL),('reader','林运营',1,NULL),('other','张员工',1,NULL),('new','潘新员',1,NULL),('foreign','潘外部',1,NULL),('inactive','潘停用',0,NULL)",
		"INSERT INTO tenant_members VALUES (42,'new','contributor','active',NULL),(7,'foreign','contributor','active',NULL),(42,'inactive','contributor','active',NULL)",
	} {
		if e := s.db.Exec(sql).Error; e != nil {
			t.Fatal(e)
		}
	}
	m := p.Members["admin"]
	m.DirectoryAdmin = true
	p.Members["admin"] = m
	p.DepartmentLabels = map[string]string{"training": "运营部", "ops": "授信部"}
	putTrainingPolicy(t, s.db, 1, p)
	return s, p, BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner)), BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
}
func ptrBool(v bool) *bool { return &v }
func ass(rev int64, dep string, active, manager, create bool) assignmentInput {
	return assignmentInput{rev, dep, ptrBool(active), ptrBool(manager), ptrBool(create)}
}
func TestDirectoryOrganizationJourney(t *testing.T) {
	s, _, admin, reader := directoryFixture(t)
	if _, e := s.Directory(reader); !errors.Is(e, ErrDenied) {
		t.Fatal("employee listed directory", e)
	}
	org, e := s.saveUnit(admin, "organization", "", unitInput{Revision: 1, Name: "总行"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.saveUnit(admin, "organization", "", unitInput{Revision: 1, Name: "过期更新"}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale", e)
	}
	if _, e = s.saveUnit(admin, "organization", "", unitInput{Revision: 2, Name: "总行"}); !errors.Is(e, errDirectoryDuplicate) {
		t.Fatal("duplicate", e)
	}
	dep, e := s.saveUnit(admin, "department", "training", unitInput{Revision: 2, Name: "运营管理部", OrganizationID: org.ID})
	if e != nil {
		t.Fatal("legacy attach", e)
	}
	if _, e = s.archiveUnit(admin, "organization", org.ID, 3); !errors.Is(e, errDirectoryNonempty) {
		t.Fatal("busy org archive", e)
	}
	if _, e = s.archiveUnit(admin, "department", dep.ID, 3); !errors.Is(e, errDirectoryNonempty) {
		t.Fatal("busy dept archive", e)
	}
	p, e := s.WhoAmI(reader)
	if e != nil || p.Organization == nil || p.Organization.Name != "总行" || p.Department.Name != "运营管理部" || p.DirectoryAdministrator || p.CanCreateLibrary {
		t.Fatalf("profile: %+v %v", p, e)
	}
	list, e := s.DirectoryCandidates(admin, "潘")
	if e != nil || len(list) != 1 || list[0].Name != "潘新员" {
		t.Fatalf("candidates: %v %v", list, e)
	}
	if _, e = s.DirectoryCandidates(admin, ""); !errors.Is(e, ErrInvalid) {
		t.Fatal("empty search", e)
	}
	if _, e = s.assignMember(admin, "foreign", ass(3, dep.ID, true, false, false)); !errors.Is(e, ErrInvalid) {
		t.Fatal("foreign target", e)
	}
	if _, e = s.assignMember(admin, "other", ass(3, dep.ID, true, true, false)); !errors.Is(e, ErrInvalid) {
		t.Fatal("viewer manager", e)
	}
	if _, e = s.assignMember(admin, "admin", ass(3, dep.ID, true, false, false)); !errors.Is(e, ErrDenied) {
		t.Fatal("self-change", e)
	}
	if _, e = s.assignMember(admin, "new", ass(3, dep.ID, true, false, true)); e != nil {
		t.Fatal("employee assignment", e)
	}
	newcomer := BindInteractiveRequest(authenticated("new", types.TenantRoleContributor))
	p, e = s.WhoAmI(newcomer)
	if e != nil || !p.Employee || !p.CanCreateLibrary || p.DepartmentManager || p.EmployeeID != "" {
		t.Fatalf("delegated without invented personnel ID: %+v %v", p, e)
	}
	if _, e = s.assignMember(admin, "reader", ass(4, dep.ID, true, true, false)); e != nil {
		t.Fatal("manager", e)
	}
	p, e = s.WhoAmI(reader)
	if e != nil || !p.DepartmentManager || !p.CanCreateLibrary || p.DirectoryAdministrator {
		t.Fatalf("manager: %+v %v", p, e)
	}
	if _, e = s.Directory(reader); !errors.Is(e, ErrDenied) {
		t.Fatal("manager acquired org admin", e)
	}
	d, e := s.Directory(admin)
	if e != nil || d.Revision != 5 || len(d.Organizations) != 1 || len(d.Departments) != 2 || len(d.Members) != 4 {
		t.Fatalf("%+v %v", d, e)
	}
	org2, e := s.saveUnit(admin, "organization", "", unitInput{Revision: 5, Name: "城南分行"})
	if e != nil {
		t.Fatal(e)
	}
	dep2, e := s.saveUnit(admin, "department", "", unitInput{Revision: 6, Name: "运营管理部", OrganizationID: org2.ID})
	if e != nil {
		t.Fatal("same name different bank", e)
	}
	if _, e = s.saveUnit(admin, "department", dep.ID, unitInput{Revision: 7, Name: "迁移", OrganizationID: org2.ID}); !errors.Is(e, ErrDenied) {
		t.Fatal("mass move", e)
	}
	if _, e = s.saveUnit(admin, "department", dep2.ID, unitInput{Revision: 7, Name: "运营服务部"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.archiveUnit(admin, "department", dep2.ID, 8); e != nil {
		t.Fatal(e)
	}
	if _, e = s.archiveUnit(admin, "organization", org2.ID, 9); e != nil {
		t.Fatal(e)
	}
	var cnt int64
	if e = s.db.Model(&Event{}).Where("tenant_id=? AND reason=?", 42, "directory").Count(&cnt).Error; e != nil || cnt != 9 {
		t.Fatal("atomic events", cnt, e)
	}
}
func TestDirectoryMoveDisableAndScopeFences(t *testing.T) {
	s, p, admin, reader := directoryFixture(t)
	p.Organizations = map[string]string{"h": "总行"}
	p.DepartmentOrganizations = map[string]string{"training": "h", "ops": "h"}
	m := p.Members["reader"]
	m.Clearance = Confidential
	m.DepartmentManager = true
	m.CanCreateLibrary = true
	p.Members["reader"] = m
	l := p.Libraries["controlled"]
	direct := policyRule(ReadDerived, "employee", m.EmployeeID, "allow", true)
	l.Rules = append(l.Rules, direct)
	l.Documents["限定版本"] = DocumentPolicy{Versions: map[int64]Scope{1: {Rules: []Rule{direct}}}}
	p.Libraries["controlled"] = l
	putTrainingPolicy(t, s.db, 2, p)
	target := Resource{TenantID: 42, KBID: "controlled", DocID: "限定版本", Version: 1, FolderKnown: true, NativeAllowed: true}
	requireRead := func(ctx context.Context, w bool) {
		t.Helper()
		d, e := s.Decide(ctx, target, ReadDerived)
		if e != nil || d.Allowed != w {
			t.Fatalf("expected %t got %+v %v", w, d, e)
		}
	}
	other := BindInteractiveRequest(authenticated("other", types.TenantRoleViewer))
	requireRead(reader, true)
	requireRead(other, false)
	if _, e := s.assignMember(admin, "reader", ass(2, "ops", true, true, false)); !errors.Is(e, ErrInvalid) {
		t.Fatal("move retained old delegation", e)
	}
	if _, e := s.assignMember(admin, "reader", ass(2, "ops", true, false, false)); e != nil {
		t.Fatal(e)
	}
	requireRead(reader, false)
	requireRead(other, false)
	st, e := s.state(reader, 42)
	if e != nil {
		t.Fatal(e)
	}
	got := st.value.Members["reader"]
	if got.Department != "ops" || got.DepartmentManager || got.CanCreateLibrary || len(got.Groups) != 0 || len(got.Positions) != 0 || got.Clearance != Internal {
		t.Fatal(got)
	}
	if _, e = s.assignMember(admin, "reader", ass(3, "ops", true, true, false)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.assignMember(admin, "reader", ass(4, "ops", false, false, false)); e != nil {
		t.Fatal(e)
	}
	inactive, e := s.WhoAmI(reader)
	if e != nil || inactive.Employee || inactive.DirectoryAdministrator || inactive.CanCreateLibrary {
		t.Fatalf("inactive %+v %v", inactive, e)
	}
	if _, e = s.assignMember(admin, "reader", ass(5, "ops", true, true, false)); !errors.Is(e, ErrInvalid) {
		t.Fatal("auto-regained responsibilities", e)
	}
	if _, e = s.assignMember(admin, "reader", ass(5, "ops", true, false, false)); e != nil {
		t.Fatal(e)
	}
	requireRead(reader, false)
	gotEvents, e := s.QueryAudit(admin, AuditQuery{Limit: 10, Action: "directory_member_update"})
	if e != nil || len(gotEvents) != 4 {
		t.Fatalf("trace length: %+v %v", gotEvents, e)
	}
	byRev := map[int64]string{}
	for _, ev := range gotEvents {
		if ev.DirectoryTargetKind != "employee" || ev.DirectoryTargetID != "reader" {
			t.Fatalf("target: %+v", ev)
		}
		byRev[ev.PolicyRevision] = ev.DirectoryChange
	}
	if byRev[3] != "transfer" || byRev[4] != "set_responsibilities" || byRev[5] != "disable" || byRev[6] != "reactivate" {
		t.Fatalf("incorrect transfer history: %+v", byRev)
	}
	if _, e = s.QueryAudit(reader, AuditQuery{Limit: 10, Action: "directory_member_update"}); !errors.Is(e, ErrDenied) {
		t.Fatal("employee acquired directory traces", e)
	}
}
func TestDirectoryBootstrapHTTPAndNativeRemoval(t *testing.T) {
	s, _, admin, reader := directoryFixture(t)
	boot := Policy{Libraries: map[string]LibraryPolicy{}, Members: map[string]Member{"admin": {DirectoryAdmin: true, Active: true, EmployeeID: "trusted-admin", Clearance: Public}}}
	putTrainingPolicy(t, s.db, 1, boot)
	p, e := s.WhoAmI(admin)
	if e != nil || !p.DirectoryAdministrator || p.Department != nil || p.Administrator || p.CanCreateLibrary || !p.BankDirectoryEnabled {
		t.Fatalf("bootstrap profile %+v %v", p, e)
	}
	snap, e := s.Directory(admin)
	if e != nil || len(snap.Departments) != 0 || len(snap.Organizations) != 0 {
		t.Fatalf("empty bootstrap %+v %v", snap, e)
	}
	p, e = s.WhoAmI(reader)
	if e != nil || !p.BankDirectoryEnabled || p.Employee {
		t.Fatal(p, e)
	}
	hit := func(ctx context.Context, method, path, body string) (int, string) {
		t.Helper()
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx); c.Next() })
		Register(r.Group("/api/v1"), s)
		req := httptest.NewRequest(method, "/api/v1/bank/access/directory"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		if res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cacheable directory")
		}
		var msg struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &msg)
		return res.Code, msg.Code
	}
	if n, c := hit(reader, "GET", "", ""); n != 403 || c != "directory_denied" {
		t.Fatal(n, c)
	}
	if n, c := hit(admin, "POST", "/organizations", `{"revision":1,"name":"培训总行","directory_admin":true}`); n != 400 || c != "directory_invalid" {
		t.Fatal(n, c)
	}
	if n, c := hit(admin, "POST", "/organizations", `{"revision":1,"name":"培训总行"}`); n != 200 {
		t.Fatal(n, c)
	}
	if n, c := hit(admin, "POST", "/organizations", `{"revision":2,"name":"培训总行"}`); n != 409 || c != "directory_duplicate" {
		t.Fatal(n, c)
	}
	if n, c := hit(admin, "GET", "/candidates?q=潘", ""); n != 200 {
		t.Fatal(n, c)
	}
	if e = s.db.Exec("UPDATE tenant_members SET role='viewer' WHERE tenant_id=42 AND user_id='admin'").Error; e != nil {
		t.Fatal(e)
	}
	if n, c := hit(admin, "GET", "", ""); n != 403 || c != "directory_denied" {
		t.Fatal(n, c)
	}
}

func TestDisabledDiscoveryExplicitAndSafe(t *testing.T) {
	s, p, admin, reader := directoryFixture(t)
	who := func(ctx context.Context, svc *Service, want int) Capabilities {
		t.Helper()
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx); c.Next() })
		RegisterDisabledDiscovery(r.Group("/api/v1"), svc)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/bank/access/whoami", nil))
		if rec.Code != want {
			t.Fatal(rec.Code, rec.Body.String())
		}
		var w struct {
			Data Capabilities `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &w)
		return w.Data
	}
	out := who(reader, s, 200)
	if !out.NativeLibraryCreationBlocked || out.Employee || out.BankDirectoryEnabled || out.Organization != nil {
		t.Fatal(out)
	}
	m := p.Members["admin"]
	m.DirectoryAdmin = false
	p.Members["admin"] = m
	putTrainingPolicy(t, s.db, 2, p)
	out = who(admin, s, 200)
	if out.NativeLibraryCreationBlocked || out.BankDirectoryEnabled || out.Employee || out.TenantID != 42 {
		t.Fatal(out)
	}
	out = who(reader, nil, 200)
	if out.TenantID != 42 || out.NativeLibraryCreationBlocked {
		t.Fatal(out)
	}
	who(context.Background(), s, 403)
}

func TestDirectoryTraceFailsClosedRecordsTargetAndDoesNotDiscloseNames(t *testing.T) {
	s, p, admin, _ := directoryFixture(t)
	p.Organizations = map[string]string{"h": "总行"}
	p.DepartmentOrganizations = map[string]string{"training": "h", "ops": "h"}
	putTrainingPolicy(t, s.db, 2, p)
	if _, e := s.assignMember(admin, "new", ass(2, "training", true, false, false)); e != nil {
		t.Fatal(e)
	}
	events, e := s.QueryAudit(admin, AuditQuery{Limit: 5, Action: "directory_member_update"})
	if e != nil || len(events) != 1 || events[0].DirectoryChange != "assign" || events[0].DirectoryTargetID != "new" || events[0].DirectoryTargetKind != "employee" {
		t.Fatalf("%v %v", events, e)
	}
	b, _ := json.Marshal(events)
	if bytes.Contains(b, []byte("潘新员")) {
		t.Fatal("username copied to audit")
	}
	if e = s.db.Exec("DROP TABLE bank_directory_change_targets").Error; e != nil {
		t.Fatal(e)
	}
	if _, e = s.assignMember(admin, "new", ass(3, "ops", true, false, false)); !errors.Is(e, ErrUnavailable) {
		t.Fatal("no audit should rollback", e)
	}
	st, e := s.state(admin, 42)
	if e != nil || st.revision != 3 || st.value.Members["new"].Department != "training" {
		t.Fatal("failed non-atomic update", e)
	}
}

func TestBootstrapIsOfflineExplicitAndPreservesExistingGrants(t *testing.T) {
	s, p, admin, _ := directoryFixture(t)
	m := p.Members["admin"]
	m.DirectoryAdmin = false
	p.Members["admin"] = m
	putTrainingPolicy(t, s.db, 2, p)
	for _, name := range []string{"林运营", "无此人"} {
		if _, e := s.BootstrapDirectory(context.Background(), 42, name, true, 2); !errors.Is(e, ErrDenied) {
			t.Fatal(name, e)
		}
	}
	v, e := s.BootstrapDirectory(context.Background(), 42, "组织专员", false, -1)
	if e != nil || v.Applied || v.Revision != 2 {
		t.Fatal(v, e)
	}
	if _, e = s.BootstrapDirectory(context.Background(), 42, "组织专员", true, 1); !errors.Is(e, ErrConflict) {
		t.Fatal("stale", e)
	}
	v, e = s.BootstrapDirectory(context.Background(), 42, "组织专员", true, 2)
	if e != nil || !v.Applied || v.Revision != 3 {
		t.Fatal(v, e)
	}
	st, e := s.state(admin, 42)
	if e != nil || !st.value.Members["admin"].DirectoryAdmin || !st.value.Members["admin"].PolicyAdmin || len(st.value.Libraries) != len(p.Libraries) || len(st.value.Libraries["controlled"].Rules) != len(p.Libraries["controlled"].Rules) {
		t.Fatal("policy not preserved")
	}
	if _, e = s.BootstrapDirectory(context.Background(), 42, "组织专员", true, 3); !errors.Is(e, ErrConflict) {
		t.Fatal("not first bootstrap", e)
	}
	if e = s.db.Exec("DELETE FROM bank_access_policies WHERE tenant_id=42").Error; e != nil {
		t.Fatal(e)
	}
	if _, e = s.BootstrapDirectory(context.Background(), 42, "组织专员", true, 0); !errors.Is(e, ErrConflict) {
		t.Fatal("accepted orphaned marked KBs", e)
	}
	if e = s.db.Exec("DELETE FROM bank_access_libraries WHERE tenant_id=42").Error; e != nil {
		t.Fatal(e)
	}
	v, e = s.BootstrapDirectory(context.Background(), 42, "组织专员", true, 0)
	if e != nil || !v.Applied || v.Revision != 1 {
		t.Fatal("fresh bootstrap", v, e)
	}
	who, e := s.WhoAmI(admin)
	if e != nil || !who.DirectoryAdministrator || who.Administrator || who.Department != nil || who.AssignmentStatus != "unassigned" || who.CanCreateLibrary {
		t.Fatal(who, e)
	}
}
