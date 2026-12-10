package bankaccess

import (
	"github.com/gin-gonic/gin"
)

func registerDepartmentRoutes(g *gin.RouterGroup, s *Service, native NativeKBPreparer) {
	dept := g.Group("/department/libraries")
	dept.GET("", func(c *gin.Context) {
		v, e := s.DepartmentLibraries(c.Request.Context())
		bankReply(c, v, e)
	})
	type named struct {
		Revision int64  `json:"revision"`
		Name     string `json:"name"`
	}
	dept.POST("", func(c *gin.Context) {
		var in named
		if !strictBankJSON(c, &in, 4096) {
			return
		}
		v, e := s.CreateDepartmentLibrary(c.Request.Context(), in.Revision, in.Name, native)
		bankReply(c, v, e)
	})
	dept.PATCH("/:id", func(c *gin.Context) {
		var in named
		if !strictBankJSON(c, &in, 4096) {
			return
		}
		v, e := s.RenameDepartmentLibrary(c.Request.Context(), c.Param("id"), in.Revision, in.Name)
		bankReply(c, v, e)
	})
	dept.GET("/:id/readers", func(c *gin.Context) {
		v, e := s.DepartmentReaders(c.Request.Context(), c.Param("id"))
		bankReply(c, v, e)
	})
	dept.PUT("/:id/readers", func(c *gin.Context) {
		var in struct {
			Revision   int64  `json:"revision"`
			EmployeeID string `json:"employee_id"`
			Enabled    *bool  `json:"enabled"`
		}
		if !strictBankJSON(c, &in, 4096) {
			return
		}
		if in.Enabled == nil {
			bankHTTPError(c, ErrInvalid)
			return
		}
		v, e := s.AssignDepartmentReader(c.Request.Context(), c.Param("id"), in.Revision, in.EmployeeID, *in.Enabled)
		bankReply(c, v, e)
	})
}
