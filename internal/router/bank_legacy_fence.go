package router

import (
	"context"
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type bankMarkerIndex interface {
	HasAnyControlled(context.Context) (bool, error)
	ControlledLibraries(context.Context, uint64) ([]string, error)
}

// This fence changes no legacy handlers when the deployment contains no
// configured controlled library. It does not stand in for authorization on
// exact individual resources. When called before authentication, only
// ambiguous/delegated deployment-wide sources may consult the global marker;
// the URL's purported workspace is not an authority.
func bankLegacyFence(index bankMarkerIndex, beforeAuthentication bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if index == nil {
			c.Next()
			return
		}
		plan := classifyBankRoute(c.Request.Method, c.FullPath())
		var marked bool
		var err error
		ctx := c.Request.Context()
		// Native copy can also clone into a fresh library and accepts a body;
		// avoid parsing/guessing that body's scope at the bank boundary.
		if !beforeAuthentication && c.Request.Method == http.MethodPost && (c.FullPath() == "/api/v1/knowledge-bases" || c.FullPath() == "/api/v1/knowledge-bases/copy" || c.FullPath() == "/api/v1/knowledge-bases/:id/duplicate") {
			if d, ok := index.(interface {
				NativeWorkspaceCreationBlocked(context.Context) (bool, error)
			}); ok {
				blocked, e := d.NativeWorkspaceCreationBlocked(ctx)
				if e != nil {
					c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "operation unavailable"})
					return
				}
				if blocked {
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "请从部门知识库创建。"})
					return
				}
			}
		}
		switch {
		case beforeAuthentication && plan == bankUnprovenDeploymentWide:
			marked, err = index.HasAnyControlled(ctx)
		case !beforeAuthentication && plan == bankUnprovenTenantWide:
			tenant := types.CallerFromContext(ctx).TenantID
			if tenant == 0 || bankSharedProjection(c.FullPath()) {
				marked, err = index.HasAnyControlled(ctx)
			} else {
				var libraries []string
				libraries, err = index.ControlledLibraries(ctx, tenant)
				marked = len(libraries) != 0
			}
		default:
			c.Next()
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "operation unavailable"})
			return
		}
		if marked {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"success": false, "message": "operation unavailable"})
			return
		}
		c.Next()
	}
}

// Organization/workspace share projections may surface records owned by a
// different workspace. Checking only the interactive caller's workspace
// would not prove these results ordinary.
func bankSharedProjection(template string) bool {
	switch template {
	case "/api/v1/organizations/:id/shared-knowledge-bases", "/api/v1/organizations/:id/shares", "/api/v1/shared-knowledge-bases":
		return true
	default:
		return false
	}
}
