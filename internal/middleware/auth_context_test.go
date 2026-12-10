package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// TestApplyAuthSessionTenantless verifies that a tenantless session attaches
// neither tenant keys nor a role key — RequireRole's fail-closed Viewer
// default depends on the role key being absent, and TENANT_REQUIRED
// handling depends on the tenant key being absent.
func TestApplyAuthSessionTenantless(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)

	attachTenantlessUserContext(c, &types.User{ID: "u2"})

	ctx := c.Request.Context()
	if _, ok := types.TenantIDFromContext(ctx); ok {
		t.Fatal("tenantless session must not carry a tenant id")
	}
	if _, ok := c.Get(types.TenantRoleContextKey.String()); ok {
		t.Fatal("tenantless session must not carry a role key")
	}
	if got, ok := types.UserIDFromContext(ctx); !ok || got != "u2" {
		t.Fatalf("ctx user id = %q, ok=%v", got, ok)
	}
	if types.IsSystemAdminFromContext(ctx) {
		t.Fatal("non-admin user must not be flagged system admin")
	}
}

func TestBearerToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		header string
		want   string
		ok     bool
	}{
		{"", "", false},
		{"Basic abc", "", false},
		{"Bearer", "", false},
		{"Bearer abc", "abc", true},
	}
	for _, tc := range cases {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		if tc.header != "" {
			c.Request.Header.Set("Authorization", tc.header)
		}
		got, ok := bearerToken(c)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("bearerToken(%q) = (%q, %v), want (%q, %v)", tc.header, got, ok, tc.want, tc.ok)
		}
	}
}
