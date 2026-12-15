package router

import (
	"context"
	"os"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// newBankSpace builds the knowledge-space service of
// docs/bank/space-sharing-contract.md on the native database. Department
// libraries are prepared by the native KB service with the workspace's
// default embedding model.
func newBankSpace(params RouterParams) *bankspace.Service {
	native, _ := params.KBService.(bankspace.NativeKBPreparer)
	return bankspace.New(params.BankDB, bankspace.Options{
		ClassificationLabels: strings.Split(os.Getenv("KXZ_CLASSIFICATION_LABELS"), ","),
		Shares:               params.KBShareService,
		NativeKB:             withLibraryModels(native, params.ModelService),
		Models:               params.ModelService,
		Enrollment: func(c context.Context) *bankenrollment.Store {
			if params.AuthHandler == nil {
				return nil
			}
			return params.AuthHandler.BankEnrollment(c)
		},
	})
}

// registerBankSpace mounts /api/v1/bank/space and the public registration
// status routes, and wires the space levels into the native route guards.
func registerBankSpace(v1 *gin.RouterGroup, params RouterParams, space *bankspace.Service) {
	space.RegisterSearch(v1, params.KBService, params.KnowledgeService, bankSearchAudit, params.ChunkService)
	space.Register(v1)
	public := v1.Group("", middleware.PublicAuthRateLimit())
	bankspace.RegisterPublic(public, func(c *gin.Context) *bankenrollment.Store {
		if params.AuthHandler == nil {
			return nil
		}
		return params.AuthHandler.BankEnrollment(c.Request.Context())
	})
}

func bankSearchAudit(db *gorm.DB) interfaces.AuditLogService {
	return service.NewAuditLogService(repository.NewAuditLogRepository(db))
}

// SpaceLevel gates original content of libraries outside the caller's tenant
// (contract §4.3). Without a bank database it is a no-op.
func (g *rbacGuards) SpaceLevel(level bankspace.Level, native types.OrgMemberRole) gin.HandlerFunc {
	if g.space == nil {
		// Native rule only: a foreign library needs the native role.
		return func(c *gin.Context) {
			grant, ok := middleware.KBAccessFromContext(c)
			if ok && grant.KnowledgeBase != nil && grant.KnowledgeBase.TenantID != grant.Caller.TenantID && !grant.Permission.HasPermission(native) {
				c.AbortWithStatusJSON(403, gin.H{"success": false, "message": "Permission denied to access this knowledge base"})
				return
			}
			c.Next()
		}
	}
	return g.space.RequireLevel(middleware.KBAccessFromContext, level, native)
}

// installBankSpace lets bank editors (and department admins) pass the native
// "own the KB or be a tenant Admin" checks for libraries of another tenant:
// document routes need `edit`, KB settings / deletion need `manage`. Native
// KB access guards still run after these checks.
func (g *rbacGuards) installBankSpace(space *bankspace.Service) {
	if space == nil {
		return
	}
	g.space = space
	wrap := func(base middleware.CreatorLookup, kbOf middleware.KBIDResolver) middleware.CreatorLookup {
		if base == nil {
			return nil
		}
		return func(c *gin.Context) (string, error) {
			creator, err := base(c)
			if err != nil {
				return creator, err
			}
			actor, ok := bankspace.WebActor(c.Request.Context())
			if !ok || creator == actor.UserID {
				return creator, nil
			}
			kbID, err := kbOf(c)
			if err != nil || kbID == "" {
				return creator, nil
			}
			a, err := space.Effective(c.Request.Context(), actor.UserID, kbID)
			if err != nil {
				return creator, nil
			}
			need := bankspace.LevelEdit
			if bankKBSettingsRoute(c.FullPath()) {
				need = bankspace.LevelManage
			}
			if a.Level.AtLeast(need) {
				return actor.UserID, nil
			}
			return creator, nil
		}
	}
	g.kbCreator = wrap(g.kbCreator, middleware.KBIDFromParam("id"))
	g.kbCreatorFromKbIDParam = wrap(g.kbCreatorFromKbIDParam, middleware.KBIDFromParam("kbId"))
	if g.knowledgeService != nil {
		g.knowledgeKBCreator = wrap(g.knowledgeKBCreator, middleware.KBIDFromKnowledgeIDParam("id", g.knowledgeService))
		g.chunkKBCreator = wrap(g.chunkKBCreator, middleware.KBIDFromKnowledgeIDParam("knowledge_id", g.knowledgeService))
	}
	if g.chunkService != nil {
		g.chunkKBCreatorFromID = wrap(g.chunkKBCreatorFromID, middleware.KBIDFromChunkIDParam("id", g.chunkService))
	}
	g.wikiKBCreator = wrap(g.wikiKBCreator, middleware.KBIDFromParam("kb_id"))
}

// bankKBSettingsRoute: KB-level settings, profile and deletion need manage.
func bankKBSettingsRoute(template string) bool {
	return template == "/api/v1/knowledge-bases/:id" || strings.HasPrefix(template, "/api/v1/knowledge-bases/:id/profile") ||
		strings.HasPrefix(template, "/api/v1/initialization/")
}
