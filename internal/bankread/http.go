package bankread

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type NativeGrant func(*gin.Context) (Scope, bool)
type NativeCatalog func(context.Context) ([]*types.KnowledgeBase, error)

// Register mounts only the explicit controlled sync web routes. The router
// must install both native guards and the authenticated interactive binding.
// It must not add API-key permission or broad wildcard admission.
func Register(v1 *gin.RouterGroup, db *gorm.DB, viewer, kbRead gin.HandlerFunc, grant NativeGrant, native NativeCatalog) {
	if db == nil {
		return
	}
	register(v1, liveReader(db), viewer, kbRead, grant, native)
}

// RegisterEnrolled enables positive per-KB admission exclusively in the bank web reader.
func RegisterEnrolled(v1 *gin.RouterGroup, db *gorm.DB, viewer, kbRead gin.HandlerFunc, grant NativeGrant, native NativeCatalog) {
	if db == nil {
		return
	}
	register(v1, liveReader(db), viewer, kbRead, grant, native, bankaccess.New(db))
}

func register(v1 *gin.RouterGroup, bank Reader, viewer, kbRead gin.HandlerFunc, grant NativeGrant, native NativeCatalog, external ...*bankaccess.Service) {
	if v1 == nil || viewer == nil || kbRead == nil || grant == nil || native == nil {
		return
	}
	b := v1.Group("/bank/reading", viewer, func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		if _, ok := bankaccess.ActorFromContext(c.Request.Context()); !ok {
			reply(c, nil, ErrNotFound)
			return
		}
		c.Next()
	})
	b.GET("/catalog", func(c *gin.Context) {
		ctx := c.Request.Context()
		actor, ok := bankaccess.ActorFromContext(ctx)
		if !ok {
			reply(c, nil, ErrNotFound)
			return
		}
		rows, err := native(ctx)
		if err != nil {
			reply(c, nil, ErrUnavailable)
			return
		}
		picked := make([]Scope, 0)
		seen := make(map[string]bool)
		for _, k := range rows {
			if k == nil || k.IsTemporary || k.TenantID != actor.TenantID || seen[k.ID] {
				continue
			}
			picked = append(picked, Scope{TenantID: k.TenantID, LibraryID: k.ID, Title: k.Name, NativeAllowed: true})
			seen[k.ID] = true
		}
		if len(external) == 1 {
			extra, e := external[0].EnrolledScopes(ctx, "")
			if e != nil {
				reply(c, nil, ErrUnavailable)
				return
			}
			for _, x := range extra {
				if !seen[x.KBID] {
					picked = append(picked, Scope{TenantID: x.Owner, LibraryID: x.KBID, Title: x.Name, NativeAllowed: true, enrolled: true})
					seen[x.KBID] = true
				}
			}
		}
		out, err := bank.Catalog(ctx, picked)
		reply(c, out, err)
	})
	withGrant := func(f func(*gin.Context, Scope)) gin.HandlersChain {
		const key = "kxz_bank_read_scoped"
		return gin.HandlersChain{func(c *gin.Context) {
			if len(external) == 1 {
				rows, e := external[0].EnrolledScopes(c.Request.Context(), c.Param("id"))
				if e != nil {
					reply(c, nil, ErrUnavailable)
					return
				}
				if len(rows) == 1 {
					x := rows[0]
					c.Set(key, Scope{TenantID: x.Owner, LibraryID: x.KBID, Title: x.Name, NativeAllowed: true, enrolled: true})
					return
				}
			}
			kbRead(c)
		}, func(c *gin.Context) {
			if v, ok := c.Get(key); ok {
				g := v.(Scope)
				if g.LibraryID != c.Param("id") {
					reply(c, nil, ErrNotFound)
					return
				}
				f(c, g)
				return
			}
			actor, permitted := bankaccess.ActorFromContext(c.Request.Context())
			g, live := grant(c)
			if !permitted || !live || !g.NativeAllowed || g.TenantID != actor.TenantID || g.LibraryID != c.Param("id") {
				reply(c, nil, ErrNotFound)
				return
			}
			f(c, g)
		}}
	}
	b.GET("/:id", withGrant(func(c *gin.Context, g Scope) {
		out, err := bank.Shell(c.Request.Context(), g)
		reply(c, out, err)
	})...)
	b.GET("/:id/sources", withGrant(func(c *gin.Context, g Scope) {
		out, err := bank.List(c.Request.Context(), g)
		reply(c, out, err)
	})...)
	b.POST("/:id/search", withGrant(func(c *gin.Context, g Scope) {
		if c.Request.Body == nil {
			reply(c, nil, ErrInvalid)
			return
		}
		d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10))
		d.DisallowUnknownFields()
		var input struct {
			Query string `json:"query"`
		}
		var tail json.RawMessage
		if d.Decode(&input) != nil || d.Decode(&tail) != io.EOF {
			reply(c, nil, ErrInvalid)
			return
		}
		out, err := bank.Search(c.Request.Context(), g, input.Query)
		reply(c, out, err)
	})...)
	read := func(c *gin.Context, g Scope) {
		pub, pubErr := strconv.ParseInt(c.Query("version"), 10, 64)
		pol, polErr := strconv.ParseInt(c.Query("policy"), 10, 64)
		page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
		chunkVersion := -1
		var chunkErr error
		chunk := c.Param("chunk_id")
		if chunk != "" {
			chunkVersion, chunkErr = strconv.Atoi(c.Query("chunk_version"))
		}
		if pubErr != nil || polErr != nil || pageErr != nil || chunkErr != nil {
			reply(c, nil, ErrInvalid)
			return
		}
		out, err := bank.Read(c.Request.Context(), g, c.Param("document_id"), chunk, Pin{
			Publication: pub, Policy: pol, ChunkVersion: chunkVersion,
		}, page)
		reply(c, out, err)
	}
	b.GET("/:id/sources/:document_id", withGrant(read)...)
	b.GET("/:id/sources/:document_id/citations/:chunk_id", withGrant(read)...)
}

func reply(c *gin.Context, data any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
		return
	}
	code, status := "scope_unavailable", http.StatusServiceUnavailable
	switch {
	case errors.Is(err, ErrNotFound):
		code, status = "source_not_available", http.StatusNotFound
	case errors.Is(err, ErrStale):
		code, status = "source_revision_changed", http.StatusConflict
	case errors.Is(err, ErrInvalid):
		code, status = "invalid_request", http.StatusBadRequest
	}
	c.AbortWithStatusJSON(status, gin.H{
		"success": false,
		"code":    code,
		"message": code,
	})
}
