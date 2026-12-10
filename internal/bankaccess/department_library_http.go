package bankaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
)

func libraryJSON(c *gin.Context, target any) bool {
	if c.ContentType() != "application/json" {
		bankHTTPError(c, ErrInvalid)
		return false
	}
	b, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	if e != nil || inspectJSON(json.NewDecoder(bytes.NewReader(b)), 0) != nil {
		bankHTTPError(c, ErrInvalid)
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		bankHTTPError(c, ErrInvalid)
		return false
	}
	return true
}
func registerDepartmentLibraries(r *gin.RouterGroup, s *Service) {
	g := r.Group("/bank/libraries", func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if _, ok := ActorFromContext(c.Request.Context()); !ok {
			bankHTTPError(c, ErrDenied)
			return
		}
		c.Next()
	})
	g.GET("", func(c *gin.Context) { v, e := s.ListDepartmentLibraries(c.Request.Context()); bankReply(c, v, e) })
	change := func(c *gin.Context) {
		var in struct {
			Revision int64  `json:"revision"`
			Name     string `json:"name"`
		}
		if !libraryJSON(c, &in) {
			return
		}
		v, e := s.ChangeDepartmentLibrary(c.Request.Context(), c.Param("id"), in.Name, in.Revision)
		if errors.Is(e, ErrLibrarySetup) {
			c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"success": false, "code": "bank_library_setup_required", "message": "请联系平台管理员配置本工作区的默认索引模型。"})
			return
		}
		bankReply(c, v, e)
	}
	g.POST("", change)
	g.PATCH("/:id", change)
	g.GET("/:id/members", func(c *gin.Context) {
		v, e := s.DepartmentLibraryMembers(c.Request.Context(), c.Param("id"))
		bankReply(c, v, e)
	})
	g.PUT("/:id/members/:user", func(c *gin.Context) {
		var in struct {
			Revision int64    `json:"revision"`
			Roles    []string `json:"roles"`
		}
		if !libraryJSON(c, &in) {
			return
		}
		rev, e := s.SetDepartmentLibraryRoles(c.Request.Context(), c.Param("id"), c.Param("user"), in.Revision, in.Roles)
		bankReply(c, gin.H{"revision": rev}, e)
	})
	g.GET("/:id/reviewers", func(c *gin.Context) {
		v, e := s.DepartmentLibraryReviewers(c.Request.Context(), c.Param("id"))
		bankReply(c, gin.H{"reviewers": v}, e)
	})
}
