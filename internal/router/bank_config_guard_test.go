package router

import (
	"bytes"
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestBankConfigRouteBoundary(t *testing.T) {
	for _, x := range []string{"POST models", "PUT models/:id", "PATCH models/:id", "DELETE models/:id", "POST models/:id/debug", "POST models/:id/copy", "PUT models/:id/credentials", "DELETE models/:id/credentials/:field", "GET models/weknoracloud/status", "POST initialization/initialize/:kbId", "PUT initialization/config/:kbId", "POST initialization/remote/check", "GET initialization/ollama/models", "POST initialization/ollama/models/download", "GET files/presigned-preview", "GET tenants/kv/:key", "PUT tenants/kv/:key", "POST system/parser-engines/check", "POST system/docreader/reconnect", "GET system/storage-engine-status", "POST system/storage-engine-check", "GET system/admin/users", "PUT system/admin/model-catalog", "POST system/admin/bank/departments", "GET mcp-endpoints", "POST mcp-endpoints", "POST mcp-endpoints/:endpoint_id/rotate-token", "GET storage-backends", "PUT storage-backends/:id", "GET vector-stores", "POST datasource/:id/sync", "GET system/future-admin-surface"} {
		m, p, _ := strings.Cut(x, " ")
		require.Truef(t, bankConfigurationAccess(m, "/api/v1/"+p) == configAdmin, "%s", x)
	}
	for _, x := range []string{"GET models", "GET models/:id", "POST models/catalog/resolve", "GET system/capabilities", "GET mcp-endpoints/tools", "GET system/parser-engines", "GET initialization/config/:kbId", "POST knowledge-bases", "POST knowledge-bases/:id/knowledge/file", "PUT bank/access/enrolled-libraries/:id/readers", "GET bank/reading/catalog"} {
		m, p, _ := strings.Cut(x, " ")
		require.Falsef(t, bankConfigurationAccess(m, "/api/v1/"+p) == configAdmin, "%s", x)
	}
}

// Real access tokens and a fresh DB-backed user on each request. No provider,
// parser, remote file, Docker socket or bank service is contacted.
func TestBankConfigBankAdminNotNativeOwner(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	t.Setenv("JWT_SECRET", "fictitious-configuration-test-secret-32chars")
	t.Setenv("STORAGE_TYPE", "local")
	db, _ := enrollmentDB(t, "sqlite")
	require.NoError(t, db.AutoMigrate(&types.Model{}))
	// Disabling the upstream tenant RBAC rollout cannot switch off the bank guard.
	enabled := false
	cfg := &config.Config{Auth: &config.AuthConfig{RegistrationMode: "self_serve"}, Tenant: &config.TenantConfig{EnableRBAC: &enabled}}
	ur := repository.NewUserRepository(db)
	toks := repository.NewAuthTokenRepository(db)
	tenants := service.NewTenantService(repository.NewTenantRepository(db), repository.NewStorageBackendRepository(db), nil)
	members := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, ur, toks)
	auth := service.NewUserService(cfg, ur, toks, tenants, members, nil)
	seed := func(name string, sys bool) (types.User, string) {
		t.Helper()
		ctx := t.Context()
		h, e := bcrypt.GenerateFromPassword([]byte("testOnly1972!"), bcrypt.MinCost)
		require.NoError(t, e)
		dept, e := tenants.CreateTenant(ctx, &types.Tenant{Name: name})
		require.NoError(t, e)
		u := types.User{ID: uuid.NewString(), Email: name + "@example.invalid", Username: name, PasswordHash: string(h), IsSystemAdmin: sys, IsActive: true, TenantID: dept.ID}
		require.NoError(t, db.Create(&u).Error)
		require.NoError(t, db.Create(&types.TenantMember{TenantID: dept.ID, UserID: u.ID, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}).Error)
		login, e := auth.Login(ctx, &types.LoginRequest{Email: u.Email, Password: "testOnly1972!"})
		require.NoError(t, e)
		require.NotEmpty(t, login.Token)
		return u, login.Token
	}
	admin, at := seed("cfg-admin", true)
	staff, st := seed("cfg-owner", false)
	for _, m := range []types.Model{
		{ID: "private-admin", Name: "admin-only", TenantID: admin.TenantID},
		{ID: "private-staff", Name: "staff-local", TenantID: staff.TenantID, Parameters: types.ModelParameters{BaseURL: "https://private-fake.invalid", APIKey: "fake-omit", AppID: "private-appid", CustomHeaders: map[string]string{"X-Route": "internal-fake-route"}}},
		{ID: "shared-builtin", Name: "shared-display", TenantID: admin.TenantID, IsBuiltin: true, Parameters: types.ModelParameters{BaseURL: "https://builtin-fake.invalid", APIKey: "fake-builtin"}},
	} {
		m.Status = types.ModelStatusActive
		require.NoError(t, db.Create(&m).Error)
	}
	route := gin.New()
	route.ContextWithFallback = true
	route.Use(middleware.ErrorHandler(), middleware.Auth(tenants, auth, members, nil, cfg), bankConfigGuard())
	r := route.Group("/api/v1")
	model := handler.NewModelHandler(service.NewModelService(repository.NewModelRepository(db), nil, nil, nil, nil, tenants))
	g := &rbacGuards{cfg: cfg}
	RegisterModelRoutes(r, model, &handler.ModelCredentialsHandler{}, g)
	RegisterMCPEndpointRoutes(r, &handler.MCPEndpointHandler{}, g)
	r.GET("/system/parser-engines", (&handler.SystemHandler{}).ListParserEngines)
	t.Setenv("DOCREADER_ADDR", "synthetic-parser.internal:5055")
	// Use an inert terminal instead of causing a real configuration change.
	r.POST("/system/docreader/reconnect", func(c *gin.Context) { c.Status(204) })
	call := func(m, p, tok string) (int, string) {
		req := httptest.NewRequest(m, "/api/v1/"+p, bytes.NewBufferString("{}"))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		route.ServeHTTP(w, req)
		if w.Code == 200 || w.Code == 204 {
			require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		}
		return w.Code, w.Body.String()
	}
	for _, x := range []string{"POST models", "POST models/shared-builtin/debug", "PUT models/private-staff/credentials", "POST mcp-endpoints/example/rotate-token", "GET mcp-endpoints", "POST system/docreader/reconnect"} {
		m, p, _ := strings.Cut(x, " ")
		code, b := call(m, p, st)
		require.Equalf(t, 403, code, "%s: %s", x, b)
		require.Contains(t, b, "bank_system_admin_required")
	}
	code, b := call("GET", "models/private-staff", st)
	require.Equal(t, 200, code, b)
	require.Contains(t, b, "staff-local")
	for _, s := range []string{"private-fake.invalid", "fake-omit", "private-appid", "internal-fake-route", "credentials"} {
		require.NotContains(t, b, s)
	}
	code, b = call("GET", "models/private-admin", st)
	require.Equal(t, 404, code, b)
	code, b = call("GET", "models/private-staff", at)
	require.Equal(t, 404, code, b)
	code, b = call("GET", "models/shared-builtin", st)
	require.Equal(t, 200, code, b)
	require.Contains(t, b, "shared-display")
	require.NotContains(t, b, "builtin-fake.invalid")
	code, b = call("GET", "system/parser-engines", st)
	require.Equal(t, 200, code, b)
	require.Contains(t, b, "FileTypes")
	require.NotContains(t, b, "docreader_addr")
	require.NotContains(t, b, "synthetic-parser.internal")
	code, b = call("GET", "system/parser-engines", at)
	require.Equal(t, 200, code, b)
	require.Contains(t, b, "synthetic-parser.internal")
	code, b = call("GET", "mcp-endpoints/tools", st)
	require.Equal(t, 200, code, b)
	require.Contains(t, b, "tools")
	require.NotContains(t, b, "rotate-token")
	code, b = call("POST", "system/docreader/reconnect", at)
	require.Equal(t, 204, code, b)
	require.NoError(t, db.Model(&types.User{}).Where("id=?", admin.ID).UpdateColumn("is_system_admin", false).Error)
	code, b = call("POST", "system/docreader/reconnect", at)
	require.Equal(t, 403, code, b)
	require.NoError(t, db.Model(&types.User{}).Where("id=?", staff.ID).UpdateColumn("is_active", false).Error)
	code, b = call("GET", "models/private-staff", st)
	require.Equal(t, 401, code, b)
}

func TestBankConfigRejectsMachineAndInprocessDispatch(t *testing.T) {
	c := context.WithValue(context.Background(), types.SystemAdminContextKey, true)
	c = context.WithValue(c, types.UserContextKey, &types.User{ID: "synthetic", TenantID: 42, IsActive: true, IsSystemAdmin: true})
	c = types.WithPrincipalAuthSource(c, types.AuthSourceWeb)
	c = types.WithPrincipal(c, types.Principal{Type: types.PrincipalWebUser, ID: "synthetic"})
	c = types.WithCaller(c, types.Caller{TenantID: 42, UserID: "synthetic", Role: types.TenantRoleOwner})
	require.True(t, types.BankConfigurationAdmin(c))
	require.False(t, types.BankConfigurationAdmin(types.WithInternalDispatch(c, types.InternalDispatch{UserID: "synthetic", TenantID: 42})))
	require.False(t, types.BankConfigurationAdmin(types.WithTenantAPIKeyScope(c, types.TenantAPIKeyScope{FullAccess: true, ScopeType: types.APIKeyScopePlatform})))
	require.False(t, types.BankConfigurationAdmin(types.WithPrincipalAuthSource(c, types.AuthSourceAPIPlatformKey)))
	require.False(t, types.BankConfigurationAdmin(types.WithCaller(c, types.Caller{TenantID: 43, UserID: "synthetic", Role: types.TenantRoleOwner})))
}
