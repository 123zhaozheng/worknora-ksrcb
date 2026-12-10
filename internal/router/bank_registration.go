package router

import (
	"context"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankcompat"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/bankread"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func bankRequestMarker(index *bankaccess.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(access.WithControlledLookup(c.Request.Context(), index))
		c.Next()
	}
}

func requireBankInteractive() gin.HandlerFunc {
	return func(c *gin.Context) {
		if classifyBankRoute(c.Request.Method, c.FullPath()) != bankInteractive {
			c.Next()
			return
		}
		ctx := bankaccess.BindInteractiveRequest(c.Request.Context())
		if _, ok := bankaccess.ActorFromContext(ctx); !ok {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"success": false, "message": "operation unavailable"})
			return
		}
		c.Request = c.Request.WithContext(ctx)
		middleware.AdmitBankNativeBoundary(c)
		c.Next()
	}
}

// bankReaderNativeGrant consumes an actual upstream guard result. The
// resource, actor and workspace cannot be manufactured from URL values.
func bankReaderNativeGrant(c *gin.Context) (bankread.Scope, bool) {
	ctx := c.Request.Context()
	actor, actorOK := bankaccess.ActorFromContext(ctx)
	grant, nativeOK := middleware.KBAccessFromContext(c)
	if !actorOK || !nativeOK || grant.KnowledgeBase == nil || grant.EffectiveTenantID != actor.TenantID ||
		grant.KnowledgeBase.TenantID != actor.TenantID ||
		!access.HasKBGrant(ctx, grant.KnowledgeBase.ID, actor.TenantID, types.OrgRoleViewer) {
		return bankread.Scope{}, false
	}
	kb := grant.KnowledgeBase
	return bankread.Scope{TenantID: kb.TenantID, LibraryID: kb.ID, Title: kb.Name, NativeAllowed: true}, true
}

func composeBankRoutes(v1 *gin.RouterGroup, params RouterParams, svc *bankaccess.Service, g *rbacGuards) {
	// Expose the optional hint only for a route mounted on this authenticated group.
	ordinarySearchMounted := bankcompat.Register(v1, params.BankDB, g.Viewer())
	nativeKB, _ := params.KBService.(bankaccess.NativeKBPreparer)
	nativeKB = withLibraryEmbedding(nativeKB, params.ModelService)
	bankaccess.Register(v1, svc, bankaccess.RouteCapabilities{OrdinaryScopedSearch: ordinarySearchMounted, NativeKB: nativeKB})
	bankread.RegisterEnrolled(v1, params.BankDB, g.Viewer(), g.KBAccessRead("id"), bankReaderNativeGrant, params.KBService.ListKnowledgeBases)
	RegisterBankPublicationRoutes(v1, BankPublicationOptions{
		DB: params.BankDB, Native: params.KnowledgeService,
		ReadGuard: g.KBAccessRead("id"), WriteGuard: g.KBAccessWrite("id"),
		Actor: func(ctx context.Context) (uint64, string, bool) {
			actor, ok := bankaccess.ActorFromContext(ctx)
			return actor.TenantID, actor.UserID, ok
		},
		Grants: func(ctx context.Context, scope bankpublication.Scope) (bool, bool, bool, error) {
			if !access.HasKBGrant(ctx, scope.KBID, scope.TenantID, types.OrgRoleViewer) {
				return false, false, false, nil
			}
			r := bankaccess.Resource{TenantID: scope.TenantID, KBID: scope.KBID, NativeAllowed: true}
			d, err := svc.DecideActions(ctx, r, bankaccess.Author, bankaccess.Review)
			if err != nil {
				return false, false, false, err
			}
			a, b := d[bankaccess.Author], d[bankaccess.Review]
			controlled := a.Controlled && b.Controlled && a.Revision == b.Revision
			return controlled && a.Allowed, controlled && b.Allowed, controlled, nil
		},
		Reviewers: func(ctx context.Context, scope bankpublication.Scope) (any, error) {
			list, err := svc.EligibleReviewers(ctx, bankaccess.Resource{TenantID: scope.TenantID, KBID: scope.KBID, NativeAllowed: true})
			if errors.Is(err, bankaccess.ErrDenied) {
				return nil, bankpublication.ErrDenied
			}
			return list, err
		},
		Authorize: func(ctx context.Context, tx *gorm.DB, scope bankpublication.Scope, permission bankpublication.Permission) error {
			if !access.HasKBGrant(ctx, scope.KBID, scope.TenantID, types.OrgRoleEditor) {
				return bankpublication.ErrDenied
			}
			var a bankaccess.Action
			switch permission {
			case bankpublication.AuthorPermission:
				a = bankaccess.Author
			case bankpublication.ReviewPermission:
				a = bankaccess.Review
			default:
				return bankpublication.ErrDenied
			}
			r := bankaccess.Resource{TenantID: scope.TenantID, KBID: scope.KBID, NativeAllowed: true}
			d, err := svc.DecideForWrite(ctx, tx, r, a)
			if err != nil {
				return err
			}
			if !d.Controlled || !d.Allowed {
				return bankpublication.ErrDenied
			}
			return nil
		},
	})
}
