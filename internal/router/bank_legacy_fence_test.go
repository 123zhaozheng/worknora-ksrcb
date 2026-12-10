package router

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type bankMarkerTestIndex struct {
	marked     bool
	err        error
	global     int
	lastTenant uint64
}

func (i *bankMarkerTestIndex) HasAnyControlled(_ context.Context) (bool, error) {
	i.global++
	return i.marked, i.err
}
func (i *bankMarkerTestIndex) ControlledLibraries(_ context.Context, tenant uint64) ([]string, error) {
	i.lastTenant = tenant
	if i.marked {
		return []string{"synthetic"}, i.err
	}
	return nil, i.err
}

func TestBankLegacyFenceKeepsOrdinaryAndDoesNotGuessScope(t *testing.T) {
	for _, tc := range []struct {
		name, method, tpl, path string
		early, marked, fail     bool
		want                    int
		tenant                  uint64
		global                  int
	}{
		{"unmarked legacy native", http.MethodPost, "/api/v1/wiki-search", "/api/v1/wiki-search", false, false, false, 204, 31, 0},
		{"marked legacy native", http.MethodPost, "/api/v1/wiki-search", "/api/v1/wiki-search", false, true, false, 404, 31, 0},
		{"known ordinary profile", http.MethodGet, "/api/v1/knowledge/search", "/api/v1/knowledge/search", false, true, false, 204, 0, 0},
		{"public alternate method parity", http.MethodHead, "/api/v1/files/presigned", "/api/v1/files/presigned?tenant_id=56", true, true, false, 404, 0, 1},
		{"foreign share projection", http.MethodGet, "/api/v1/organizations/:id/shares", "/api/v1/organizations/synthetic/shares", false, true, false, 404, 0, 1},
		{"lookup outage", http.MethodPost, "/api/v1/agent-chat/:session_id", "/api/v1/agent-chat/synthetic", false, false, true, 503, 31, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := &bankMarkerTestIndex{marked: tc.marked}
			if tc.fail {
				index.err = errors.New("simulated marker outage")
			}
			r := gin.New()
			r.Use(func(c *gin.Context) {
				ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 31, UserID: "synthetic", Role: types.TenantRoleViewer})
				c.Request = c.Request.WithContext(types.WithExecutionTenant(ctx, 56))
				c.Next()
			})
			r.Use(bankLegacyFence(index, tc.early))
			r.Handle(tc.method, tc.tpl, func(c *gin.Context) { c.Status(204) })
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.want || index.lastTenant != tc.tenant || index.global != tc.global {
				t.Fatalf("status=%d tenant=%d global=%d; want %d/%d/%d", rec.Code, index.lastTenant, index.global, tc.want, tc.tenant, tc.global)
			}
		})
	}
}

type bankCreationTestIndex struct {
	bankMarkerTestIndex
	blocked bool
	calls   int
}

func (i *bankCreationTestIndex) NativeWorkspaceCreationBlocked(context.Context) (bool, error) {
	i.calls++
	return i.blocked, i.err
}
func TestBankDepartmentDedicatedCreateFence(t *testing.T) {
	for _, tt := range []struct {
		method, path, url string
		blocked           bool
		want, calls       int
	}{
		{"POST", "/api/v1/knowledge-bases", "/api/v1/knowledge-bases", true, 403, 1},
		{"POST", "/api/v1/knowledge-bases/copy", "/api/v1/knowledge-bases/copy", true, 403, 1},
		{"POST", "/api/v1/knowledge-bases/:id/duplicate", "/api/v1/knowledge-bases/demo/duplicate", true, 403, 1},
		{"GET", "/api/v1/knowledge-bases", "/api/v1/knowledge-bases", true, 204, 0},
		{"POST", "/api/v1/knowledge-bases", "/api/v1/knowledge-bases", false, 204, 1},
		{"POST", "/api/v1/bank/libraries", "/api/v1/bank/libraries", true, 204, 0},
	} {
		index := &bankCreationTestIndex{blocked: tt.blocked}
		r := gin.New()
		r.Use(bankLegacyFence(index, true), bankLegacyFence(index, false))
		r.Handle(tt.method, tt.path, func(c *gin.Context) { c.Status(204) })
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.url, nil))
		if rec.Code != tt.want || index.calls != tt.calls {
			t.Fatal(tt, rec.Code, index.calls)
		}
	}
}
