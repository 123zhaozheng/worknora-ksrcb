package bankaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// RouteCapabilities are set only by the coordinator after mounting exact
// native endpoints. Their presence is a UI discovery hint, never a grant.
type RouteCapabilities struct {
	OrdinaryScopedSearch bool
	NativeKB             NativeKBPreparer
}

// Register is mounted beneath the native authenticated, synchronous Web
// pipeline. It never binds an identity anew or opts in API-key calls.
func Register(r *gin.RouterGroup, s *Service, options ...RouteCapabilities) {
	ordinaryScopedSearch := len(options) == 1 && options[0].OrdinaryScopedSearch
	g := r.Group("/bank/access", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if _, ok := ActorFromContext(c.Request.Context()); !ok {
			bankHTTPError(c, ErrDenied)
			return
		}
		c.Next()
	})
	var preparer NativeKBPreparer
	if len(options) == 1 {
		preparer = options[0].NativeKB
	}
	registerDepartmentRoutes(g, s, preparer)
	registerEnrolled(g, s, preparer)
	g.GET("/whoami", func(c *gin.Context) {
		v, e := s.WhoAmI(c.Request.Context())
		if e == nil {
			v.OrdinaryScopedSearch = ordinaryScopedSearch
		}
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
		var in EditablePolicy
		if !strictBankJSON(c, &in, MaxPolicyBytes) {
			return
		}
		rev, err := s.UpdatePolicy(c.Request.Context(), in)
		bankReply(c, gin.H{"revision": rev}, err)
	})
	g.GET("/audit", func(c *gin.Context) {
		in, err := parseAuditQuery(c.Request.URL.RawQuery)
		if err != nil {
			bankHTTPError(c, err)
			return
		}
		v, e := s.QueryAudit(c.Request.Context(), in)
		bankReply(c, v, e)
	})
}

// Parse only exact, bounded filters. There is no arbitrary search field,
// actor selector, tenant selector, sort expression, or export option.
func parseAuditQuery(raw string) (AuditQuery, error) {
	if len(raw) > 1024 {
		return AuditQuery{}, ErrInvalid
	}
	qs, err := url.ParseQuery(raw)
	if err != nil {
		return AuditQuery{}, ErrInvalid
	}
	out := AuditQuery{Limit: 100}
	for k, vs := range qs {
		if len(vs) != 1 {
			return AuditQuery{}, ErrInvalid
		}
		val := vs[0]
		switch k {
		case "kb_id":
			out.KBID = val
		case "action":
			out.Action = val
		case "outcome":
			out.Outcome = val
		case "limit":
			if val != "" {
				out.Limit, err = strconv.Atoi(val)
			}
		case "since":
			if val != "" {
				out.Since, err = time.Parse(time.RFC3339, val)
				if out.Since.IsZero() {
					return AuditQuery{}, ErrInvalid
				}
			}
		default:
			return AuditQuery{}, ErrInvalid
		}
		if err != nil {
			return AuditQuery{}, ErrInvalid
		}
	}
	return out, nil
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

// Strict decoding prevents silent scope selectors, duplicate fields and mixed payloads.
func strictBankJSON(c *gin.Context, out any, max int64) bool {
	if c.ContentType() == "application/json" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		b, e := io.ReadAll(c.Request.Body)
		if e == nil && inspectJSON(json.NewDecoder(bytes.NewReader(b)), 0) == nil {
			d := json.NewDecoder(bytes.NewReader(b))
			d.DisallowUnknownFields()
			if d.Decode(out) == nil && d.Decode(new(any)) == io.EOF {
				return true
			}
		}
	}
	bankHTTPError(c, ErrInvalid)
	return false
}
