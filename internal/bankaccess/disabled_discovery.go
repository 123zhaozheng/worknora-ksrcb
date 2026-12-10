package bankaccess

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

// RegisterDisabledDiscovery distinguishes an ordinary, authenticated native
// tenant from a failure to fetch capability data. It exposes no directory,
// content, scope or identity, and never re-enables creation for a bank which
// only turned off its interactive UI. The native service remains authoritative.
func RegisterDisabledDiscovery(r *gin.RouterGroup, s *Service) {
	r.GET("/bank/access/whoami", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		ctx := BindInteractiveRequest(c.Request.Context())
		a, ok := ActorFromContext(ctx)
		if !ok {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "Forbidden"})
			return
		}
		out := Capabilities{TenantID: a.TenantID}
		if s != nil {
			_, st, e := s.localSession(ctx)
			if e != nil {
				bankHTTPError(c, e)
				return
			}
			out.NativeLibraryCreationBlocked = nativeLibraryCreationBlocked(st.value)
		}
		bankReply(c, out, nil)
	})
}
