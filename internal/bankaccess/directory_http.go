package bankaccess

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"net/url"
)

func directoryReply(c *gin.Context, v any, e error) {
	if e == nil {
		bankReply(c, v, nil)
		return
	}
	status, code := 503, "directory_unavailable"
	switch {
	case errors.Is(e, errDirectoryDuplicate):
		status, code = 409, "directory_duplicate"
	case errors.Is(e, errDirectoryNonempty):
		status, code = 409, "directory_not_empty"
	case errors.Is(e, ErrConflict):
		status, code = 409, "directory_stale"
	case errors.Is(e, ErrDenied):
		status, code = 403, "directory_denied"
	case errors.Is(e, ErrInvalid):
		status, code = 400, "directory_invalid"
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "code": code, "message": http.StatusText(status)})
}
func readDirectoryBody(c *gin.Context, v any) bool {
	if c.ContentType() == "application/json" {
		b, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		if err == nil && inspectJSON(json.NewDecoder(bytes.NewReader(b)), 0) == nil {
			d := json.NewDecoder(bytes.NewReader(b))
			d.DisallowUnknownFields()
			if d.Decode(v) == nil && d.Decode(new(any)) == io.EOF {
				return true
			}
		}
	}
	directoryReply(c, nil, ErrInvalid)
	return false
}
func registerDirectory(g *gin.RouterGroup, s *Service) {
	d := g.Group("/directory", func(c *gin.Context) {
		if _, _, e := s.directoryActor(c.Request.Context()); e != nil {
			directoryReply(c, nil, e)
			return
		}
		c.Next()
	})
	d.GET("", func(c *gin.Context) { v, e := s.Directory(c.Request.Context()); directoryReply(c, v, e) })
	d.GET("/candidates", func(c *gin.Context) {
		qs, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(qs) != 1 || len(qs["q"]) != 1 {
			directoryReply(c, nil, ErrInvalid)
			return
		}
		v, e := s.DirectoryCandidates(c.Request.Context(), qs.Get("q"))
		directoryReply(c, v, e)
	})
	for _, t := range []struct{ path, kind string }{{"/organizations", "organization"}, {"/departments", "department"}} {
		save := func(c *gin.Context) {
			var in unitInput
			if !readDirectoryBody(c, &in) {
				return
			}
			v, e := s.saveUnit(c.Request.Context(), t.kind, c.Param("id"), in)
			directoryReply(c, v, e)
		}
		d.POST(t.path, save)
		d.PUT(t.path+"/:id", save)
		d.POST(t.path+"/:id/archive", func(c *gin.Context) {
			var in struct {
				Revision int64 `json:"revision"`
			}
			if !readDirectoryBody(c, &in) {
				return
			}
			v, e := s.archiveUnit(c.Request.Context(), t.kind, c.Param("id"), in.Revision)
			directoryReply(c, v, e)
		})
	}
	d.PUT("/members/:id", func(c *gin.Context) {
		var in assignmentInput
		if !readDirectoryBody(c, &in) {
			return
		}
		v, e := s.assignMember(c.Request.Context(), c.Param("id"), in)
		directoryReply(c, v, e)
	})
}
