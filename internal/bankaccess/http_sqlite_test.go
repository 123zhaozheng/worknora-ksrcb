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

func TestPolicyRoutesKeepNativeMembershipAndScope(t *testing.T) {
	s, p := openTrainingStore(t)
	gin.SetMode(gin.TestMode)
	hit := func(ctx context.Context, method, path, body string) (int, string) {
		t.Helper()
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		})
		Register(router.Group("/api/v1"), s)
		req := httptest.NewRequest(method, "/api/v1/bank/access"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("sensitive reply may be cached")
		}
		return rec.Code, rec.Body.String()
	}
	person := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	admin := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	if c, _ := hit(authenticated("admin", types.TenantRoleOwner), "GET", "/policy", ""); c != 403 {
		t.Fatal("binding omitted", c)
	}
	if c, b := hit(person, "GET", "/workspaces", ""); c != 200 || !strings.Contains(b, "Synthetic Controlled Library") ||
		!strings.Contains(b, `"can_author":true`) || strings.Contains(b, "Synthetic Outside") || strings.Contains(b, "Synthetic Ordinary") {
		t.Fatal(c, b)
	}
	if c, b := hit(admin, "GET", "/workspaces", ""); c != 200 || !strings.Contains(b, `"data":[]`) {
		t.Fatal("admin automatically discovered bank scope", c, b)
	}
	if c, b := hit(admin, "GET", "/policy", ""); c != 200 || strings.Contains(b, `"members"`) || strings.Contains(b, "Synthetic Controlled Library") {
		t.Fatal(c, b)
	}
	if c, _ := hit(person, "GET", "/policy", ""); c != 403 {
		t.Fatal("native contributor/editor can change policies", c)
	}
	if c, _ := hit(admin, "PUT", "/policy", `{"revision":1,"members":{},"libraries":{}}`); c != 400 {
		t.Fatal(c)
	}
	x := p.Libraries["controlled"]
	x.Department = "other"
	p.Libraries["controlled"] = x
	b, _ := json.Marshal(EditablePolicy{Revision: 1, Libraries: p.Libraries})
	if c, _ := hit(admin, "PUT", "/policy", string(b)); c != 400 {
		t.Fatal("control department mutable via editor", c)
	}
	x.Department = "training"
	x.Rules = nil
	p.Libraries["controlled"] = x
	b, _ = json.Marshal(EditablePolicy{Revision: 1, Libraries: p.Libraries})
	if c, _ := hit(admin, "PUT", "/policy", string(b)); c != 200 {
		t.Fatal(c)
	}
	if c, _ := hit(admin, "PUT", "/policy", string(b)); c != 409 {
		t.Fatal("stale admin revision accepted", c)
	}
	if c, b := hit(person, "GET", "/workspaces", ""); c != 200 || !strings.Contains(b, `"data":[]`) {
		t.Fatal("old reader identity stale after policy new revision", c, b)
	}
	if c, _ := hit(person, "GET", "/audit", ""); c != 403 {
		t.Fatal("nonadmin could audit", c)
	}
	if c, b := hit(admin, "GET", "/audit?action=policy_update", ""); c != 200 || !strings.Contains(b, "policy_update") || strings.Contains(b, `"reason":"allowed"`) {
		t.Fatal("admin could not see private revision receipt", c, b)
	}
}

func TestReceiptIsAnAtomicSameRequestReleaseFence(t *testing.T) {
	s, p := openTrainingStore(t)
	a := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	scope := Resource{TenantID: 42, KBID: "controlled", DocID: "doc-a", Version: 3, FolderKnown: true, NativeAllowed: true}
	first, e := s.Decide(a, scope, ReadDerived)
	if e != nil || !first.Allowed {
		t.Fatal(first, e)
	}
	receipt := ReceiptItem{Resource: scope, Action: ReadDerived, Decision: first}
	if e := s.ReceiptBatch(BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor)), []ReceiptItem{receipt}); !errors.Is(e, ErrDenied) {
		t.Fatal("same actor in new request cannot replay permission proof", e)
	}
	if e := s.ReceiptBatch(a, []ReceiptItem{receipt, receipt}); e != nil {
		t.Fatal(e)
	}
	saveCount := func(want int64) {
		t.Helper()
		var n int64
		if e := s.db.Model(&Event{}).Count(&n).Error; e != nil || n != want {
			t.Fatal("unexpected audit length", n, e)
		}
	}
	saveCount(1)
	putTrainingPolicy(t, s.db, 2, p)
	second, e := s.Decide(a, scope, ReadDerived)
	if e != nil || !second.Allowed {
		t.Fatal(second, e)
	}
	current := ReceiptItem{Resource: scope, Action: ReadDerived, Decision: second}
	if e := s.ReceiptBatch(a, []ReceiptItem{current, receipt}); !errors.Is(e, ErrConflict) {
		t.Fatal("audit mixed policy epochs or partially committed", e)
	}
	saveCount(1)
	if e := s.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=42 AND user_id='reader'").Error; e != nil {
		t.Fatal(e)
	}
	if e := s.ReceiptBatch(a, []ReceiptItem{current}); !errors.Is(e, ErrConflict) {
		t.Fatal("stale active membership could write new allowed receipt", e)
	}
	saveCount(1)
	admin := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	log, e := s.QueryAudit(admin, AuditQuery{Limit: 100, KBID: "controlled", Action: "read_derived"})
	if e != nil || len(log) != 1 || log[0].DocID != scope.DocID || log[0].ResourceVersion != 3 {
		t.Fatal(log, e)
	}
	if _, e := s.QueryAudit(admin, AuditQuery{Limit: 20, KBID: "outside"}); !errors.Is(e, ErrDenied) {
		t.Fatal("cross-tenant audit returned metadata", e)
	}
	if _, e := s.QueryAudit(admin, AuditQuery{Limit: 201}); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
}
