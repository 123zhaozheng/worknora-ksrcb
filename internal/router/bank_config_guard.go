package router

import (
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// Match registered Gin templates, never untrusted input or client feature flags.
// A newly added endpoint in one of these configuration families is administrative
// unless explicitly reviewed as safe metadata. Native KB/resource guards still run.
type bankConfigAccess uint8

const (
	configNotApplicable bankConfigAccess = iota
	configMetadata
	configAdmin
)

func bankConfigurationAccess(method, template string) bankConfigAccess {
	path, ok := strings.CutPrefix(template, "/api/v1/")
	if !ok {
		return configNotApplicable
	}
	if method == http.MethodGet {
		switch path {
		case "system/capabilities", "system/parser-engines", "models", "models/:id", "models/providers", "models/providers/:provider", "models/catalog/resolve", "mcp-endpoints/tools", "initialization/config/:kbId", "vector-stores/types", "storage-backends/types":
			return configMetadata
		}
	}
	// Resolves protocol/capabilities locally from catalog metadata; it does not call a provider.
	if method == http.MethodPost && path == "models/catalog/resolve" {
		return configMetadata
	}
	if path == "files/presigned-preview" || strings.HasPrefix(path, "tenants/kv/") {
		return configAdmin
	}
	first, _, _ := strings.Cut(path, "/")
	switch first {
	case "system", "initialization", "models", "mcp-endpoints", "vector-stores", "storage-backends", "datasource", "weknoracloud", "mcp-services", "web-search-providers", "evaluation":
		return configAdmin
	}
	return configNotApplicable
}
func bankConfigGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		access := bankConfigurationAccess(c.Request.Method, c.FullPath())
		if access == configNotApplicable {
			c.Next()
			return
		}
		c.Header("Cache-Control", "private, no-store")
		// The same URL can return privileged configuration to a bank admin
		// and a reduced projection after logout/demotion: never cache either.
		if access == configMetadata {
			c.Next()
			return
		}
		ctx := c.Request.Context()
		if !types.BankConfigurationAdmin(ctx) {
			if audit := middleware.AuditServiceFromContext(c); audit != nil {
				a := types.CallerFromContext(ctx)
				_ = audit.LogDenied(ctx, c, a.TenantID, a.UserID, "configuration", "bank_system_admin")
			}
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "code": "bank_system_admin_required", "message": "此操作需要银行系统管理员权限"})
			return
		}
		c.Next()
	}
}
