//go:build cgo

package bankaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func accessAdminGET(t *testing.T, s *Service, actor context.Context, path string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(actor)
		c.Next()
	})
	Register(r.Group("/api/v1"), s)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v1/bank/access"+path, nil))
	if !strings.Contains(out.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("private administration metadata is cacheable")
	}
	return out
}

func TestPolicyAdminSummaryNoImplicitContentAccess(t *testing.T) {
	s, p := openTrainingStore(t)
	a := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	l := p.Libraries["controlled"]
	p.Libraries["deleted-orphan"] = l // registry entry without a native KB is not effective.
	p.Libraries["ordinary"] = l       // a native but unmarked KB is not effective.
	if e := s.db.Exec("INSERT INTO bank_access_libraries (tenant_id,kb_id) VALUES (42,'deleted-orphan')").Error; e != nil {
		t.Fatal(e)
	}
	putTrainingPolicy(t, s.db, 2, p)
	read := func(wantCatalog bool) {
		t.Helper()
		r := accessAdminGET(t, s, a, "/policy")
		out := struct {
			Success bool       `json:"success"`
			Data    PolicyView `json:"data"`
		}{}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || !out.Success ||
			len(out.Data.EffectiveScopes) != 1 ||
			out.Data.EffectiveScopes[0] != (EffectiveScope{KBID: "controlled", CanCatalog: wantCatalog}) {
			t.Fatal(r.Code, r.Body.String())
		}
		for _, forbidden := range []string{`"members":`, `"title":`, `"body":`, `"download":`, "Synthetic Controlled Library", "Synthetic Outside Library"} {
			if strings.Contains(r.Body.String(), forbidden) {
				t.Fatalf("protected/disallowed field %q", forbidden)
			}
		}
	}
	read(false)
	// An independently provisioned Catalog rule, not the admin flag, changes
	// a single library capability. It is not consent to read/download a document.
	l.Rules = append(l.Rules, policyRule(Catalog, "employee", "e-admin", "allow", false))
	p.Libraries["controlled"] = l
	putTrainingPolicy(t, s.db, 3, p)
	read(true)
	for _, action := range []Action{ReadDerived, ReadOriginal, Download} {
		resource := Resource{TenantID: 42, KBID: "controlled", DocID: "doc-a", Version: 1, NativeAllowed: true, FolderKnown: true}
		d, e := s.Decide(a, resource, action)
		if e != nil || !d.Controlled || d.Allowed {
			t.Fatalf("catalog/admin implied a content grant: %+v / %v", d, e)
		}
	}
}

func TestAuditFiltersKeepAdminAndTenantBounds(t *testing.T) {
	s, p := openTrainingStore(t)
	admin := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	reader := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	ordinaryAdmin := BindInteractiveRequest(authenticated("ordinary-admin", types.TenantRoleOwner))
	if e := s.db.Exec("INSERT INTO tenant_members VALUES (42,'ordinary-admin','owner','active',NULL)").Error; e != nil {
		t.Fatal(e)
	}
	p.Members["ordinary-admin"] = Member{Active: true, EmployeeID: "e-ordinary-admin", Department: "training", Clearance: Public}
	putTrainingPolicy(t, s.db, 2, p)
	now := time.Now().UTC()
	seed := func(id string, tenant uint64, action, outcome string, age time.Duration) {
		t.Helper()
		e := Event{ID: id, TenantID: tenant, ActorID: "fictional-actor", KBID: "controlled", DocID: "opaque-doc-id",
			Action: action, Outcome: outcome, Reason: "allowed", PolicyRevision: 2, ResourceVersion: 1, OccurredAt: now.Add(age)}
		if em := s.db.Create(&e).Error; em != nil {
			t.Fatal(em)
		}
	}
	seed("recent-denied-newest", 42, string(Search), "denied", -time.Minute)
	seed("recent-denied-next", 42, string(Search), "denied", -10*time.Minute)
	seed("recent-other-outcome", 42, string(Search), "allowed", -time.Minute)
	seed("recent-other-action", 42, string(Cite), "denied", -time.Minute)
	seed("since-excluded", 42, string(Search), "denied", -4*time.Hour)
	seed("seven-day-excluded", 42, string(Search), "denied", -8*24*time.Hour)
	seed("future-excluded", 42, string(Search), "denied", time.Hour)
	seed("foreign-excluded", 2, string(Search), "denied", -time.Minute)

	since := url.QueryEscape(now.Add(-time.Hour).Format(time.RFC3339))
	path := "/audit?limit=1&kb_id=controlled&action=search&outcome=denied&since=" + since
	got := accessAdminGET(t, s, admin, path)
	data := struct {
		Data []Event `json:"data"`
	}{}
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &data) != nil || len(data.Data) != 1 ||
		data.Data[0].ID != "recent-denied-newest" || data.Data[0].Outcome != "denied" {
		t.Fatal(got.Code, got.Body.String())
	}
	for _, forbidden := range []string{`"tenant_id":`, `"title":`, `"body":`, `"query":`, "Synthetic Controlled Library", "foreign-excluded"} {
		if strings.Contains(got.Body.String(), forbidden) {
			t.Fatalf("audit returned excluded data %q", forbidden)
		}
	}
	for _, who := range []context.Context{reader, ordinaryAdmin} {
		if out := accessAdminGET(t, s, who, path); out.Code != 403 {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	if out := accessAdminGET(t, s, admin, "/audit?kb_id=outside"); out.Code != 403 {
		t.Fatal(out.Code, out.Body.String())
	}
	for _, query := range []string{
		"limit=201", "limit=0", "outcome=unknown", "action=unknown", "outcome=allowed&outcome=denied",
		"actor=fictional", "tenant_id=2", "since=invalid", "action=" + strings.Repeat("q", 1025),
		"since=" + url.QueryEscape(now.Add(-8*24*time.Hour).Format(time.RFC3339)),
		"since=" + url.QueryEscape(now.Add(time.Hour).Format(time.RFC3339)),
	} {
		out := accessAdminGET(t, s, admin, "/audit?"+query)
		if out.Code != 400 {
			t.Fatalf("unbounded or unapproved filter accepted: %d", out.Code)
		}
	}
}
