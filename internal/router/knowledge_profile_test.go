package router

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestKnowledgeProfileRouteTable(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	gin.SetMode(gin.TestMode)
	p := RouterParams{Config: &config.Config{Tenant: &config.TenantConfig{}}, SystemHandler: &handler.SystemHandler{},
		MCPEndpointHandler: handler.NewMCPEndpointHandler(nil), MCPServer: &mcpserver.Server{},
		MCPEndpointService: &stubMCPEndpointServiceForRoutes{}, OperationDispatcher: operations.NewHandlerDispatcher(),
		AuthHandler: &handler.AuthHandler{}, TenantHandler: &handler.TenantHandler{},
		OrganizationHandler: &handler.OrganizationHandler{}, TenantMemberHandler: &handler.TenantMemberHandler{},
		TenantInvitationHandler: &handler.TenantInvitationHandler{}, SandboxConfigHandler: &handler.SandboxConfigHandler{}, CustomAgentHandler: &handler.CustomAgentHandler{},
	}
	r := NewRouter(p)
	served := map[string]bool{}
	for _, route := range r.Routes() {
		served[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{"GET /health", "POST /api/v1/auth/login", "GET /api/v1/knowledge-bases/:id", "POST /api/v1/knowledge-search", "POST /mcp/:endpoint_id", "GET /api/v1/mcp-endpoints/tools", "GET /api/v1/system/parser-engines"} {
		require.True(t, served[route], route)
	}
	for _, route := range []string{"GET /api/v1/tenants", "POST /api/v1/tenants", "GET /api/v1/tenants/current", "GET /api/v1/me/invitations", "POST /api/v1/organizations", "GET /api/v1/shared-knowledge-bases", "GET /api/v1/im-channels", "POST /api/v1/im/callback/:channel_id", "GET /api/v1/local-browser/extension", "GET /api/v1/sessions/:id/sandbox/desktop", "POST /api/v1/agent-chat/:session_id", "POST /api/v1/knowledge-chat/:session_id", "GET /api/v1/shared-agents", "GET /api/v1/agents", "GET /api/v1/me/browser", "GET /api/v1/skills", "GET /api/v1/sandbox-configs", "POST /api/v1/system/sandbox-check", "GET /api/v1/sessions", "GET /api/v1/mcp-services"} {
		require.False(t, served[route], route)
	}
	// Check the complete group, including future aliases, with real non-nil handler
	// objects. Only the narrow operator KV route is bank-compatible.
	for _, route := range r.Routes() {
		for _, retired := range []string{
			"/api/v1/organizations", "/api/v1/me/invitations",
			"/api/v1/auth/invitations", "/api/v1/knowledge-bases/:id/shares",
		} {
			require.False(t, route.Path == retired || strings.HasPrefix(route.Path, retired+"/"), "%s %s", route.Method, route.Path)
		}
		if route.Path == "/api/v1/tenants" || strings.HasPrefix(route.Path, "/api/v1/tenants/") {
			require.Equal(t, "/api/v1/tenants/kv/:key", route.Path)
			require.Contains(t, []string{"GET", "PUT"}, route.Method)
		}
	}
	for _, name := range []string{"switch-tenant", "register-by-invite", "auto-setup"} {
		require.False(t, served["POST /api/v1/auth/"+name], name)
	}
	for _, route := range []string{
		"GET /api/v1/tenants/kv/:key", "PUT /api/v1/tenants/kv/:key",
		"GET /api/v1/auth/config", "POST /api/v1/auth/register",
		"POST /api/v1/system/admin/bank/departments",
		"POST /api/v1/system/admin/bank/enrollments/:id/approve",
	} {
		require.True(t, served[route], route)
	}
	caps := deploymentCapabilitiesFromRouter(p).Capabilities
	require.True(t, caps["integrations.mcpserver"].Supported)
	for _, k := range []string{"agents", "integrations.im", "settings.sandbox", "settings.sandbox.docker", "settings.sandbox.remote", "settings.mcp"} {
		require.False(t, caps[k].Supported, k)
	}
}
