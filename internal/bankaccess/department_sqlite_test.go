//go:build cgo

package bankaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func departmentalPolicy(deadline string) Policy {
	rules := []Rule{
		policyRule(Catalog, "employee", "e-reader", "allow", true),
		policyRule(ReadDerived, "employee", "e-reader", "allow", true),
		policyRule(Search, "employee", "e-reader", "allow", true),
		policyRule(Cite, "employee", "e-reader", "allow", true),
		policyRule(Author, "employee", "e-reader", "allow", true),
		policyRule(Review, "employee", "e-other", "allow", true),
	}
	for i := range rules {
		rules[i].ExpiresAt = deadline
	}
	return Policy{
		DepartmentLabels: map[string]string{"operations": "运营管理部", "credit": "授信管理部", "compliance": "风险合规部"},
		Members: map[string]Member{
			"reader": {Active: true, EmployeeID: "e-reader", Department: "operations", Clearance: Internal},
			"other":  {Active: true, EmployeeID: "e-other", Department: "compliance", Clearance: Internal},
			"admin":  {Active: true, EmployeeID: "e-admin", Department: "compliance", Clearance: Confidential, PolicyAdmin: true},
		},
		Libraries: map[string]LibraryPolicy{
			"controlled":   {Department: "credit", Scope: Scope{Classification: Internal, Rules: rules}},
			"not-entitled": {Department: "compliance", Scope: Scope{Classification: Internal}},
		},
	}
}

func TestCurrentDepartmentLabelsAndCrossDepartmentLease(t *testing.T) {
	s, _ := openTrainingStore(t)
	for _, q := range []string{
		"UPDATE tenant_members SET role='contributor' WHERE tenant_id=42 AND user_id='other'",
		"INSERT INTO knowledge_bases VALUES ('not-entitled',42,'Synthetic hidden department library',NULL)",
		"INSERT INTO bank_access_libraries VALUES (42,'not-entitled')",
	} {
		if e := s.db.Exec(q).Error; e != nil {
			t.Fatal(e)
		}
	}
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	p := departmentalPolicy(expiry.Format(time.RFC3339))
	putTrainingPolicy(t, s.db, 2, p)
	writer := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	reviewer := BindInteractiveRequest(authenticated("other", types.TenantRoleContributor))
	admin := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))

	checkWhoAmI := func(ctx context.Context, dept, label string) {
		t.Helper()
		got := accessAdminGET(t, s, ctx, "/whoami")
		if got.Code != 200 || !strings.Contains(got.Body.String(), fmt.Sprintf(`"department":{"id":"%s","name":"%s"}`, dept, label)) ||
			strings.Contains(got.Body.String(), "授信管理部") || strings.Contains(got.Body.String(), `"department_labels"`) {
			t.Fatal(got.Code, got.Body.String())
		}
	}
	checkWhoAmI(writer, "operations", "运营管理部")
	checkWhoAmI(reviewer, "compliance", "风险合规部")
	checkWhoAmI(admin, "compliance", "风险合规部")

	checkWorkspace := func(ctx context.Context, author, review bool) {
		t.Helper()
		got := accessAdminGET(t, s, ctx, "/workspaces")
		result := struct {
			Data []Workspace `json:"data"`
		}{}
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &result) != nil || len(result.Data) != 1 ||
			strings.Contains(got.Body.String(), "Synthetic hidden department library") || strings.Contains(got.Body.String(), "风险合规部") {
			t.Fatal(got.Code, got.Body.String())
		}
		w := result.Data[0]
		if w.KBID != "controlled" || !w.CrossDepartment || w.Department == nil || w.Department.ID != "credit" || w.Department.Name != "授信管理部" ||
			w.CanAuthor != author || w.CanReview != review || w.CanRead != author {
			t.Fatal(w)
		}
		if author && (w.AuthorExpiresAt == nil || w.CatalogExpiresAt == nil || !w.AuthorExpiresAt.Equal(expiry) ||
			!w.CatalogExpiresAt.Equal(expiry) || w.ReviewExpiresAt != nil) {
			t.Fatal(w)
		}
		if review && (w.ReviewExpiresAt == nil || !w.ReviewExpiresAt.Equal(expiry) || w.AuthorExpiresAt != nil || w.CatalogExpiresAt != nil) {
			t.Fatal(w)
		}
	}
	checkWorkspace(writer, true, false)
	checkWorkspace(reviewer, false, true)
	if got := accessAdminGET(t, s, admin, "/workspaces"); got.Code != 200 || !strings.Contains(got.Body.String(), `"data":[]`) {
		t.Fatal(got.Code, got.Body.String())
	}

	putTrainingPolicy(t, s.db, 3, departmentalPolicy(time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)))
	for _, ctx := range []context.Context{writer, reviewer} {
		if got := accessAdminGET(t, s, ctx, "/workspaces"); got.Code != 200 || !strings.Contains(got.Body.String(), `"data":[]`) {
			t.Fatal("expired scope leaked a library label", got.Code, got.Body.String())
		}
	}
}

func TestExpiredLeaseNoReceiptAtUnchangedRevision(t *testing.T) {
	s, _ := openTrainingStore(t)
	expired := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	putTrainingPolicy(t, s.db, 2, departmentalPolicy(expired.Format(time.RFC3339)))
	person := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	a, ok := ActorFromContext(person)
	if !ok {
		t.Fatal("no native fixture binding")
	}
	st, e := s.state(person, 42)
	if e != nil {
		t.Fatal(e)
	}
	r := Resource{TenantID: 42, KBID: "controlled", DocID: "synthetic-credit-memo", Version: 3, FolderKnown: true, NativeAllowed: true}
	// Evaluate the authorized request immediately before the known boundary;
	// release calls the real wall clock after it. No sleeping or clock changes.
	earlier := decideAt(st, a, true, r, ReadDerived, expired.Add(-time.Second))
	if !earlier.Allowed || earlier.proof == nil || !earlier.proof.expiresAt.Equal(expired) {
		t.Fatal(earlier)
	}
	earlier.proof.seal = requestSeal(person)
	if e := s.ReceiptBatch(person, []ReceiptItem{{Resource: r, Action: ReadDerived, Decision: earlier}}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale grant could reach release at the same policy revision", e)
	}
	if current, e := s.Decide(person, r, ReadDerived); e != nil || current.Allowed || current.Revision != earlier.Revision {
		t.Fatal(current, e)
	}
	var n int64
	if e := s.db.Model(&Event{}).Count(&n).Error; e != nil || n != 0 {
		t.Fatal("expired permission produced a success receipt", n, e)
	}
}

func TestEditorCannotGrantSelfOrExtendLease(t *testing.T) {
	s, _ := openTrainingStore(t)
	ctx := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	now := time.Now().UTC().Truncate(time.Second)
	p := departmentalPolicy(now.Add(time.Hour).Format(time.RFC3339))
	delete(p.Libraries, "not-entitled") // This fixture provisions only the editable marked test library.
	putTrainingPolicy(t, s.db, 2, p)
	lib := p.Libraries["controlled"]
	self := policyRule(ReadDerived, "department", "compliance", "allow", true)
	self.ExpiresAt = now.Add(time.Hour).Format(time.RFC3339)
	lib.Rules = append(lib.Rules, self)
	p.Libraries["controlled"] = lib
	if _, e := s.UpdatePolicy(ctx, EditablePolicy{Revision: 2, Libraries: p.Libraries}); !errors.Is(e, ErrDenied) {
		t.Fatal("a department grant could be issued to the acting editor", e)
	}
	// Directory operators can provision an independent temporary grant;
	// its beneficiary still cannot promote it to permanent in the editor.
	putTrainingPolicy(t, s.db, 3, p)
	lib.Rules[len(lib.Rules)-1].ExpiresAt = ""
	p.Libraries["controlled"] = lib
	if _, e := s.UpdatePolicy(ctx, EditablePolicy{Revision: 3, Libraries: p.Libraries}); !errors.Is(e, ErrDenied) {
		t.Fatal("acting editor can extend their own independently provisioned lease", e)
	}
	lib.Rules = lib.Rules[:len(lib.Rules)-1] // voluntary revoke; leaves other users untouched.
	p.Libraries["controlled"] = lib
	if n, e := s.UpdatePolicy(ctx, EditablePolicy{Revision: 3, Libraries: p.Libraries}); e != nil || n != 4 {
		t.Fatal(n, e)
	}
	state, e := s.state(ctx, 42)
	if e != nil || state.value.DepartmentLabels["credit"] != "授信管理部" {
		t.Fatal("policy editor must never change trusted department labels", e)
	}
}

func TestOrdinarySearchHintRequiresMountedOption(t *testing.T) {
	s, _ := openTrainingStore(t)
	ctx := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	hit := func(options ...RouteCapabilities) string {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(ctx); c.Next() })
		Register(r.Group("/api/v1"), s, options...)
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/bank/access/whoami", nil))
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body.String())
		}
		return out.Body.String()
	}
	if strings.Contains(hit(), "ordinary_scoped_search") ||
		!strings.Contains(hit(RouteCapabilities{OrdinaryScopedSearch: true}), `"ordinary_scoped_search":true`) {
		t.Fatal("unexpected ordinary-scoped-search deployment discovery")
	}
}

// Change real stored authority at the completed native metadata-read boundary
// without sleeps or changing the clock. The request itself is a normal GET.
func TestWorkspacesFinalFenceRechecksAuthorityAfterNames(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		expected string
		change   func(t *testing.T, s *Service, p Policy)
	}{
		{"policy revocation", 200, `"data":[]`, func(t *testing.T, s *Service, p Policy) {
			scoped := p.Libraries["controlled"]
			scoped.Rules = nil
			p.Libraries["controlled"] = scoped
			putTrainingPolicy(t, s.db, 3, p)
		}},
		{"department labels updated", 200, "授信管理部（合成新标签）", func(t *testing.T, s *Service, p Policy) {
			p.DepartmentLabels["credit"] = "授信管理部（合成新标签）"
			putTrainingPolicy(t, s.db, 3, p)
		}},
		{"membership suspended", 403, "Forbidden", func(t *testing.T, s *Service, p Policy) {
			if e := s.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=42 AND user_id='reader'").Error; e != nil {
				t.Fatal(e)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openTrainingStore(t)
			p := departmentalPolicy(time.Now().UTC().Add(time.Hour).Truncate(time.Second).Format(time.RFC3339))
			putTrainingPolicy(t, s.db, 2, p)
			reads := 0
			if e := s.db.Callback().Query().After("gorm:query").Register("stage2:test_native_names_then_revise", func(db *gorm.DB) {
				if db.Statement.Table != "knowledge_bases" || db.Error != nil {
					return
				}
				reads++
				if reads == 1 {
					tc.change(t, s, p)
				}
			}); e != nil {
				t.Fatal(e)
			}
			ctx := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
			got := accessAdminGET(t, s, ctx, "/workspaces")
			if got.Code != tc.status || !strings.Contains(got.Body.String(), tc.expected) || reads != 1 ||
				(tc.name != "department labels updated" && strings.Contains(got.Body.String(), "Synthetic Controlled Library")) ||
				strings.Contains(got.Body.String(), `"name":"授信管理部"`) {
				t.Fatal(got.Code, got.Body.String(), reads)
			}
		})
	}
}
