package bankspace

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const actorKey = "bankspace.actor"

func fail(c *gin.Context, err error) {
	status, msg := http.StatusServiceUnavailable, ErrUnavailable.Error()
	switch {
	case errors.Is(err, ErrForbidden):
		status, msg = http.StatusForbidden, err.Error()
	case errors.Is(err, ErrNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		status, msg = http.StatusNotFound, ErrNotFound.Error()
	case errors.Is(err, ErrConflict):
		status, msg = http.StatusConflict, err.Error()
	case errors.Is(err, ErrInvalid):
		status, msg = http.StatusBadRequest, err.Error()
	default:
		logger.Errorf(c.Request.Context(), "[bankspace] %s %s: %v", c.Request.Method, c.FullPath(), err)
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": msg})
}

func ok(c *gin.Context, data any) {
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func reply[T any](c *gin.Context, data T, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, data)
}

func actorOf(c *gin.Context) Actor {
	a, _ := c.Get(actorKey)
	x, _ := a.(Actor)
	return x
}

// requireWeb admits native Web sessions only (no API key / MCP / delegation).
func requireWeb(c *gin.Context) {
	a, ok := WebActor(c.Request.Context())
	if !ok {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "此接口仅支持网页登录用户"})
		return
	}
	c.Set(actorKey, a)
	c.Next()
}

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		fail(c, invalid("请求参数格式错误"))
		return false
	}
	return true
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// Register mounts /api/v1/bank/space on an authenticated /api/v1 group.
func (s *Service) Register(v1 *gin.RouterGroup) {
	if s.models != nil {
		v1.Use(s.auditModelWrite, s.validateLibraryBinding)
	}
	g := v1.Group("/bank/space", requireWeb)
	s.registerModelPolicy(g)
	s.registerModelDiscovery(g)
	s.registerModelConnections(g)
	s.registerRetrieval(g)
	s.registerDocuments(g)
	g.GET("/model-usage", func(c *gin.Context) {
		usage, err := s.modelUsage(c.Request.Context(), actorOf(c), c.Query("kb_id"), c.Query("department_id"))
		reply(c, usage, err)
	})
	g.GET("/me", func(c *gin.Context) { x, err := s.Me(c.Request.Context(), actorOf(c)); reply(c, x, err) })

	g.GET("/libraries/overview", func(c *gin.Context) { x, err := s.Overview(c.Request.Context(), actorOf(c)); reply(c, x, err) })
	g.GET("/libraries", func(c *gin.Context) {
		x, err := s.Libraries(c.Request.Context(), actorOf(c), ListQuery{Space: c.Query("space"), Q: c.Query("q"), Category: c.Query("category"),
			Sort: c.Query("sort"), Page: atoi(c.Query("page")), PageSize: atoi(c.Query("page_size"))})
		reply(c, x, err)
	})
	g.POST("/libraries/department", func(c *gin.Context) {
		var in struct {
			Name         string `json:"name"`
			Description  string `json:"description"`
			DepartmentID string `json:"department_id"`
			Policy       int    `json:"document_policy"`
		}
		if !bind(c, &in) {
			return
		}
		id, err := s.createDepartmentLibrary(c.Request.Context(), actorOf(c), in.DepartmentID, in.Name, in.Description, in.Policy)
		reply(c, gin.H{"kb_id": id}, err)
	})
	g.GET("/libraries/:kb_id/my-access", func(c *gin.Context) {
		x, err := s.MyAccess(c.Request.Context(), actorOf(c), c.Param("kb_id"))
		reply(c, x, err)
	})
	g.GET("/libraries/:kb_id/access", func(c *gin.Context) {
		x, err := s.LibraryAccess(c.Request.Context(), actorOf(c), c.Param("kb_id"))
		reply(c, x, err)
	})
	g.POST("/libraries/:kb_id/grants", func(c *gin.Context) {
		var in GrantInput
		if !bind(c, &in) {
			return
		}
		x, err := s.AddGrant(c.Request.Context(), actorOf(c), c.Param("kb_id"), in)
		reply(c, x, err)
	})
	g.PATCH("/libraries/:kb_id/grants/:grant_id", func(c *gin.Context) {
		var in GrantPatch
		if !bind(c, &in) {
			return
		}
		x, err := s.UpdateGrant(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("grant_id"), in)
		reply(c, x, err)
	})
	g.DELETE("/libraries/:kb_id/grants/:grant_id", func(c *gin.Context) {
		err := s.DeleteGrant(c.Request.Context(), actorOf(c), c.Param("kb_id"), c.Param("grant_id"))
		reply[any](c, nil, err)
	})
	g.GET("/libraries/:kb_id/plaza-documents", func(c *gin.Context) {
		x, err := s.PlazaDocuments(c.Request.Context(), actorOf(c), c.Param("kb_id"))
		reply(c, x, err)
	})
	g.POST("/libraries/:kb_id/share-requests", func(c *gin.Context) {
		var in ShareRequestInput
		if !bind(c, &in) {
			return
		}
		x, err := s.RequestShare(c.Request.Context(), actorOf(c), c.Param("kb_id"), in)
		reply(c, x, err)
	})
	g.POST("/share-requests/:id/withdraw", func(c *gin.Context) {
		x, err := s.Withdraw(c.Request.Context(), actorOf(c), c.Param("id"))
		reply(c, x, err)
	})

	g.GET("/directory/users", func(c *gin.Context) {
		x, err := s.DirectoryUsers(c.Request.Context(), actorOf(c), c.Query("q"), atoi(c.Query("limit")))
		reply(c, x, err)
	})
	g.GET("/directory/departments", func(c *gin.Context) {
		x, err := s.DirectoryDepartments(c.Request.Context(), actorOf(c))
		reply(c, x, err)
	})

	type nameBody struct {
		Name string `json:"name"`
	}
	type memberBody struct {
		UserID string `json:"user_id"`
		Role   string `json:"role"`
	}
	g.GET("/groups", func(c *gin.Context) { x, err := s.Groups(c.Request.Context(), actorOf(c)); reply(c, x, err) })
	g.POST("/groups", func(c *gin.Context) {
		var in nameBody
		if !bind(c, &in) {
			return
		}
		x, err := s.CreateGroup(c.Request.Context(), actorOf(c), in.Name)
		reply(c, x, err)
	})
	g.GET("/groups/:id", func(c *gin.Context) {
		x, err := s.Group(c.Request.Context(), actorOf(c), c.Param("id"))
		reply(c, x, err)
	})
	g.PATCH("/groups/:id", func(c *gin.Context) {
		var in nameBody
		if !bind(c, &in) {
			return
		}
		x, err := s.RenameGroup(c.Request.Context(), actorOf(c), c.Param("id"), in.Name)
		reply(c, x, err)
	})
	g.DELETE("/groups/:id", func(c *gin.Context) {
		reply[any](c, nil, s.DeleteGroup(c.Request.Context(), actorOf(c), c.Param("id")))
	})
	g.POST("/groups/:id/members", func(c *gin.Context) {
		var in memberBody
		if !bind(c, &in) {
			return
		}
		if err := s.AddGroupMember(c.Request.Context(), actorOf(c), c.Param("id"), in.UserID, in.Role); err != nil {
			fail(c, err)
			return
		}
		x, err := s.Group(c.Request.Context(), actorOf(c), c.Param("id"))
		reply(c, x, err)
	})
	g.PATCH("/groups/:id/members/:user_id", func(c *gin.Context) {
		var in memberBody
		if !bind(c, &in) {
			return
		}
		if err := s.SetGroupMemberRole(c.Request.Context(), actorOf(c), c.Param("id"), c.Param("user_id"), in.Role); err != nil {
			fail(c, err)
			return
		}
		x, err := s.Group(c.Request.Context(), actorOf(c), c.Param("id"))
		reply(c, x, err)
	})
	g.DELETE("/groups/:id/members/:user_id", func(c *gin.Context) {
		reply[any](c, nil, s.RemoveGroupMember(c.Request.Context(), actorOf(c), c.Param("id"), c.Param("user_id")))
	})

	g.GET("/approvals", func(c *gin.Context) {
		x, err := s.Approvals(c.Request.Context(), actorOf(c), c.Query("box"), c.Query("kind"), c.Query("q"))
		reply(c, x, err)
	})
	g.GET("/approvals/:kind/:id", func(c *gin.Context) {
		x, err := s.Approval(c.Request.Context(), actorOf(c), c.Param("kind"), c.Param("id"))
		reply(c, x, err)
	})
	g.POST("/approvals/:kind/:id/approve", func(c *gin.Context) {
		var in ApproveInput
		if c.Request.ContentLength != 0 && !bind(c, &in) {
			return
		}
		x, err := s.Decide(c.Request.Context(), actorOf(c), c.Param("kind"), c.Param("id"), true, in)
		reply(c, x, err)
	})
	g.POST("/approvals/:kind/:id/reject", func(c *gin.Context) {
		var in ApproveInput
		if !bind(c, &in) {
			return
		}
		x, err := s.Decide(c.Request.Context(), actorOf(c), c.Param("kind"), c.Param("id"), false, in)
		reply(c, x, err)
	})

	a := g.Group("/admin")
	a.GET("/settings", func(c *gin.Context) { x, err := s.Settings(c.Request.Context(), actorOf(c)); reply(c, x, err) })
	a.PUT("/settings", func(c *gin.Context) {
		var in Settings
		if !bind(c, &in) {
			return
		}
		x, err := s.SaveSettings(c.Request.Context(), actorOf(c), in)
		reply(c, x, err)
	})
	a.GET("/departments", func(c *gin.Context) { x, err := s.AdminDepartments(c.Request.Context(), actorOf(c)); reply(c, x, err) })
	a.POST("/departments", func(c *gin.Context) {
		var in nameBody
		if !bind(c, &in) {
			return
		}
		x, err := s.AddDepartment(c.Request.Context(), actorOf(c), in.Name)
		reply(c, x, err)
	})
	a.PATCH("/departments/:id", func(c *gin.Context) {
		var in struct {
			Name    *string `json:"name"`
			Enabled *bool   `json:"enabled"`
		}
		if !bind(c, &in) {
			return
		}
		x, err := s.UpdateDepartment(c.Request.Context(), actorOf(c), c.Param("id"), in.Name, in.Enabled)
		reply(c, x, err)
	})
	a.PUT("/departments/:id/admins", func(c *gin.Context) {
		var in struct {
			UserIDs []string `json:"user_ids"`
		}
		if !bind(c, &in) {
			return
		}
		x, err := s.SetDepartmentAdmins(c.Request.Context(), actorOf(c), c.Param("id"), in.UserIDs)
		reply(c, x, err)
	})
	a.GET("/members", func(c *gin.Context) {
		x, err := s.AdminMembers(c.Request.Context(), actorOf(c), AdminMemberQuery{
			Q: c.Query("q"), DepartmentID: c.Query("department_id"), Roles: c.Query("roles"), Status: c.Query("status"),
			Page: atoi(c.Query("page")), PageSize: atoi(c.Query("page_size")),
		})
		reply(c, x, err)
	})
	a.PATCH("/members/:user_id", func(c *gin.Context) {
		var in struct {
			DepartmentID *string `json:"department_id"`
			Active       *bool   `json:"active"`
		}
		if !bind(c, &in) {
			return
		}
		x, err := s.UpdateMember(c.Request.Context(), actorOf(c), c.Param("user_id"), in.DepartmentID, in.Active)
		reply(c, x, err)
	})
}

// RegisterPublic mounts the unauthenticated /api/v1/bank/registration routes.
func RegisterPublic(v1 gin.IRoutes, store func(*gin.Context) *bankenrollment.Store) {
	v1.GET("/bank/registration/options", func(c *gin.Context) {
		st := store(c)
		if st == nil {
			fail(c, ErrUnavailable)
			return
		}
		x, err := st.Options(c.Request.Context())
		reply(c, x, err)
	})
	v1.GET("/bank/registration/applications/:id", func(c *gin.Context) {
		st := store(c)
		if st == nil {
			fail(c, ErrUnavailable)
			return
		}
		x, err := st.Application(c.Request.Context(), c.Param("id"))
		reply(c, x, err)
	})
}
