package bankaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Register is mounted beneath the native authenticated, synchronous Web
// pipeline. It never binds an identity anew or opts in API-key calls.
func Register(r *gin.RouterGroup, s *Service) {
	g := r.Group("/bank/access", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if _, ok := ActorFromContext(c.Request.Context()); !ok {
			bankHTTPError(c, ErrDenied)
			return
		}
		c.Next()
	})
	g.GET("/whoami", func(c *gin.Context) {
		v, e := s.WhoAmI(c.Request.Context())
		bankReply(c, v, e)
	})
	g.GET("/workspaces", func(c *gin.Context) {
		v, e := s.Workspaces(c.Request.Context())
		bankReply(c, v, e)
	})
	g.GET("/policy", func(c *gin.Context) {
		v, e := s.GetPolicy(c.Request.Context())
		bankReply(c, v, e)
	})
	g.PUT("/policy", func(c *gin.Context) {
		if c.ContentType() != "application/json" {
			bankHTTPError(c, ErrInvalid)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxPolicyBytes)
		var in EditablePolicy
		b, e := io.ReadAll(c.Request.Body)
		if e != nil || inspectJSON(json.NewDecoder(bytes.NewReader(b)), 0) != nil {
			bankHTTPError(c, ErrInvalid)
			return
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
			bankHTTPError(c, ErrInvalid)
			return
		}
		rev, err := s.UpdatePolicy(c.Request.Context(), in)
		bankReply(c, gin.H{"revision": rev}, err)
	})
	g.GET("/audit", func(c *gin.Context) {
		in := AuditQuery{Limit: 100, KBID: c.Query("kb_id"), Action: c.Query("action")}
		if n := c.Query("limit"); n != "" {
			num, e := strconv.Atoi(n)
			if e != nil {
				bankHTTPError(c, ErrInvalid)
				return
			}
			in.Limit = num
		}
		v, e := s.QueryAudit(c.Request.Context(), in)
		bankReply(c, v, e)
	})
}

func bankReply(c *gin.Context, v any, e error) {
	if e != nil {
		bankHTTPError(c, e)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": v})
}

func bankHTTPError(c *gin.Context, e error) {
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(e, ErrDenied):
		status = http.StatusForbidden
	case errors.Is(e, ErrInvalid):
		status = http.StatusBadRequest
	case errors.Is(e, ErrConflict):
		status = http.StatusConflict
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": http.StatusText(status)})
}
