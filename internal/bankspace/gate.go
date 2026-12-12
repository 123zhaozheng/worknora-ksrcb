package bankspace

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// RequireLevel gates a native route after its KB access guard (contract
// §4.3). Libraries of the caller's own tenant pass unchanged. For a foreign
// library the Web caller's bank level must reach min; access that came only
// from a native organization share keeps the native rule nativeMin.
// grant reads the native KB guard result (middleware.KBAccessFromContext).
func (s *Service) RequireLevel(grantOf func(*gin.Context) (*access.KBAccess, bool), min Level, nativeMin types.OrgMemberRole) gin.HandlerFunc {
	return func(c *gin.Context) {
		grant, ok := grantOf(c)
		if !ok || grant.KnowledgeBase == nil || grant.KnowledgeBase.TenantID == grant.Caller.TenantID {
			c.Next()
			return
		}
		level := LevelNone
		if actor, web := WebActor(c.Request.Context()); web && actor.TenantID == grant.Caller.TenantID {
			a, err := s.Effective(c.Request.Context(), actor.UserID, grant.KnowledgeBase.ID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": ErrUnavailable.Error()})
				return
			}
			level = a.Level
		}
		if level == LevelNone {
			if grant.Permission.HasPermission(nativeMin) {
				c.Next()
				return
			}
		} else if level.AtLeast(min) {
			c.Next()
			return
		}
		msg := MessageSearchOnly
		if min == LevelDownload && level.AtLeast(LevelRead) {
			msg = MessageNoDownload
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "code": "bank_space_level", "message": msg})
	}
}
