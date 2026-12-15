package bankconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type binding struct {
	credential credential
	tools      []string
	secret     string
}
type key struct{}

func startAudit(c *gin.Context) {
	ctx, requestID := withAudit(c.Request.Context())
	c.Header("X-Connector-Request-ID", requestID)
	c.Set(types.RequestIDContextKey.String(), requestID)
	c.Request = c.Request.WithContext(context.WithValue(ctx, types.RequestIDContextKey, requestID))
}

func web(c *gin.Context) (owner, bool) {
	a, ok := bankspace.WebActor(c.Request.Context())
	return owner{a.TenantID, a.UserID}, ok
}
func failure(c *gin.Context, e error) {
	status := http.StatusServiceUnavailable
	msg := "连接器暂不可用"
	if errors.Is(e, denied) {
		status = 404
		msg = "授权不存在或不可操作"
	} else if errors.Is(e, invalid) {
		status = 400
		msg = "授权参数无效"
	}
	c.AbortWithStatusJSON(status, gin.H{"success": false, "message": msg})
}
func (s *Store) RegisterManagement(v1 *gin.RouterGroup) {
	g := v1.Group("/bank/connector-grants")
	g.Use(func(c *gin.Context) {
		startAudit(c)
		c.Header("Cache-Control", "no-store")
		if _, ok := web(c); !ok {
			failure(c, denied)
			return
		}
		c.Next()
	})
	g.GET("/eligible-libraries", func(c *gin.Context) {
		o, _ := web(c)
		rows, e := s.sharedLibraries(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		out := make([]map[string]string, 0, len(rows))
		for _, x := range rows {
			out = append(out, map[string]string{"kb_id": x.KBID, "title": x.Title})
		}
		c.JSON(200, gin.H{"success": true, "data": out})
	})
	g.GET("/libraries", func(c *gin.Context) {
		o, _ := web(c)
		if s.v2Wired() {
			rows, e := s.librariesV2(c.Request.Context(), o)
			if e != nil {
				failure(c, e)
				return
			}
			c.JSON(200, gin.H{"success": true, "data": rows})
			return
		}
		rows, e := s.libraries(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true, "data": rows})
	})
	g.GET("/connections", func(c *gin.Context) {
		o, _ := web(c)
		if s.v2Wired() {
			rows, e := s.allConnectionsV2(c.Request.Context(), o)
			if e != nil {
				failure(c, e)
				return
			}
			c.JSON(200, gin.H{"success": true, "data": rows})
			return
		}
		rows, e := s.connections(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true, "data": rows})
	})
	g.POST("/connections", func(c *gin.Context) {
		legacy, v2, e := decodeCreateConnection(c)
		if e != nil {
			failure(c, invalid)
			return
		}
		o, _ := web(c)
		if v2 != nil {
			if !s.v2Wired() {
				failure(c, invalid)
				return
			}
			r, token, e := s.connectV2(c.Request.Context(), o, v2.App, v2.Libraries)
			if e != nil {
				failure(c, e)
				return
			}
			c.JSON(201, gin.H{"success": true, "data": gin.H{"connection": r, "token": token, "path": "/bank-mcp/" + r.ID}})
			return
		}
		r, token, e := s.connect(c.Request.Context(), o, legacy.App, legacy.KBs, legacy.Tools)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, gin.H{"success": true, "data": gin.H{"connection": r, "token": token, "path": "/bank-mcp/" + r.ID}})
	})
	g.DELETE("/connections/:id", func(c *gin.Context) {
		o, _ := web(c)
		id := c.Param("id")
		if !canonical(id) {
			failure(c, denied)
			return
		}
		if e := s.disconnect(c.Request.Context(), o, id); e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true})
	})
	g.GET("", func(c *gin.Context) {
		o, _ := web(c)
		rows, e := s.list(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true, "data": rows})
	})
	g.POST("", func(c *gin.Context) {
		var req struct {
			ScopeKind string   `json:"scope_kind"`
			KB        string   `json:"kb_id"`
			App       string   `json:"app_name"`
			Tools     []string `json:"tools"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			failure(c, invalid)
			return
		}
		o, _ := web(c)
		g, token, e := s.issueScoped(c.Request.Context(), o, req.KB, req.App, req.Tools, req.ScopeKind)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, gin.H{"success": true, "data": gin.H{"grant": g, "token": token, "path": "/bank-mcp/" + g.ID}})
	})
	g.DELETE("/:id", func(c *gin.Context) {
		o, _ := web(c)
		id := c.Param("id")
		if !canonical(id) {
			failure(c, denied)
			return
		}
		if e := s.revoke(c.Request.Context(), o, id); e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true})
	})
}

var definitions = map[string]struct {
	desc string
	keys []string
}{
	"list_published_documents": {"List documents with ready text in a library shared with you (read level or higher).", []string{"page"}},
	"search_published":         {"Literal text search in a library shared with you. No original file access.", []string{"query", "page"}},
	"read_published_excerpt":   {"Read up to five derived text excerpts per page from a library shared with you.", []string{"document_id", "page"}},
	"list_knowledge_bases":     {"List the one personal knowledge base explicitly approved for this connection.", nil},
	"list_documents":           {"List enabled files and published documents with ready text in the authorized personal library.", []string{"page"}},
	"grep_chunks":              {"Literal (not regex) text search in eligible document chunks. No original file access.", []string{"query", "page"}},
	"read_document":            {"Read up to five derived text excerpts per page. No link or original file is returned.", []string{"document_id", "page"}},
	"add_document":             {"Create a private unindexed text-only Markdown draft. Human approval/publishing is separate.", []string{"title", "content"}},
	"update_document":          {"Edit only an unchanged private draft created by this connection.", []string{"document_id", "expected_revision", "title", "content"}},
	"delete_document":          {"Discard only an unchanged private draft created by this connection. Never deletes a published document.", []string{"document_id", "expected_revision"}},
}

func decode(req mcp.CallToolRequest, fields []string, optional ...string) (args, error) {
	var a args
	values := req.GetArguments()
	if req.GetRawArguments() != nil && values == nil {
		return a, invalid
	}
	for k, v := range values {
		if v == nil || (!slices.Contains(fields, k) && !slices.Contains(optional, k)) {
			return a, invalid
		}
	}
	for _, k := range fields {
		if k != "page" {
			if _, ok := values[k]; !ok {
				return a, invalid
			}
		}
	}
	b, e := json.Marshal(values)
	if e != nil {
		return a, invalid
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e = d.Decode(&a); e != nil {
		return a, invalid
	}
	return a, nil
}
func (s *Store) transport() http.Handler { return s.mcpHandler(false) }

func (s *Store) connectionTools(db *gorm.DB, conn connection, kids []member) ([]string, error) {
	enabled := splitTools(conn.Tools)
	var available []string
	for _, kid := range kids {
		if len(available) > 0 && !slices.ContainsFunc(splitTools(kid.g.Tools), func(name string) bool {
			return slices.Contains(enabled, name) && !slices.Contains(available, name)
		}) {
			continue
		}
		child, err := s.authorize(db, kid.g, "")
		if errors.Is(err, denied) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(available, "list_knowledge_bases") {
			available = append(available, "list_knowledge_bases")
		}
		for _, name := range splitTools(child.Tools) {
			if toolKind(name) == child.ScopeKind && slices.Contains(enabled, name) && !slices.Contains(available, name) {
				available = append(available, name)
			}
		}
	}
	return available, nil
}

// mcpHandler serves the legacy single-library grants, or (multi) a connection
// whose tools accept an optional kb_id and are routed per library.
func (s *Store) mcpHandler(multi bool) http.Handler {
	serverName := "kunxiaozhi-personal-library"
	if multi {
		serverName = "kunxiaozhi-connector"
	}
	hooks := &server.Hooks{}
	hooks.AddAfterListTools(func(ctx context.Context, _ any, _ *mcp.ListToolsRequest, result *mcp.ListToolsResult) {
		bound, ok := ctx.Value(key{}).(binding)
		if !ok || event(s.db.WithContext(ctx), bound.credential.id, "tools/list") != nil {
			result.Tools = []mcp.Tool{}
			result.NextCursor = ""
			if ok {
				s.failedCall(ctx, bound.credential, "tools/list")
			}
		}
	})
	hooks.AddOnError(func(ctx context.Context, _ any, method mcp.MCPMethod, message any, _ error) {
		bound, ok := ctx.Value(key{}).(binding)
		if !ok {
			return
		}
		switch method {
		case mcp.MethodToolsList:
			s.failedCall(ctx, bound.credential, "tools/list")
		case mcp.MethodToolsCall:
			name := ""
			if request, ok := message.(*mcp.CallToolRequest); ok && request != nil && toolKind(request.Params.Name) != "" {
				name = request.Params.Name
			}
			s.failedCall(ctx, bound.credential, name)
		}
	})
	ms := server.NewMCPServer(serverName, "1.0.0", server.WithHooks(hooks), server.WithToolCapabilities(false), server.WithRecovery(), server.WithToolFilter(func(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
		b, ok := ctx.Value(key{}).(binding)
		out := []mcp.Tool{}
		if !ok {
			return out
		}
		for _, t := range tools {
			if slices.Contains(b.tools, t.Name) {
				out = append(out, t)
			}
		}
		return out
	}))
	for _, name := range slices.Concat(catalog, publishedTools) {
		def := definitions[name]
		if multi && name == "list_knowledge_bases" {
			def.desc = "List the knowledge bases this connection may use (personal and shared libraries) with their kb_id."
		}
		write := writesDraft(name)
		opts := []mcp.ToolOption{mcp.WithDescription(def.desc), mcp.WithReadOnlyHintAnnotation(!write), mcp.WithDestructiveHintAnnotation(name == "delete_document" || name == "update_document"), mcp.WithOpenWorldHintAnnotation(false), mcp.WithSchemaAdditionalProperties(false)}
		if multi {
			description := "Optional kb_id from list_knowledge_bases. Omit to cover the authorized libraries of this kind."
			if name == "add_document" {
				description = "Choose an unshared personal library. Required when several personal libraries are authorized."
			}
			opts = append(opts, mcp.WithString("kb_id", mcp.Description(description)))
		}
		for _, f := range def.keys {
			switch f {
			case "page":
				opts = append(opts, mcp.WithInteger(f, mcp.Description("Page 1–100 (default 1)")))
			case "expected_revision":
				opts = append(opts, mcp.WithInteger(f, mcp.Required()))
			default:
				opts = append(opts, mcp.WithString(f, mcp.Required()))
			}
		}
		ms.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			b, ok := ctx.Value(key{}).(binding)
			if !ok || !slices.Contains(b.tools, name) {
				return mcp.NewToolResultError("tool not enabled on this connection"), nil
			}
			var a args
			var e error
			if multi {
				a, e = decode(req, def.keys, "kb_id")
			} else {
				a, e = decode(req, def.keys)
			}
			if e != nil {
				s.failedCall(ctx, b.credential, name)
				return mcp.NewToolResultError("invalid tool arguments"), nil
			}
			var out any
			if multi {
				out, e = s.callConnection(ctx, b, name, a)
			} else {
				out, e = s.call(ctx, b.credential, name, a)
			}
			if e != nil {
				msg := "knowledge operation unavailable"
				if errors.Is(e, invalid) {
					msg = "invalid tool arguments"
				} else if errors.Is(e, denied) {
					msg = "resource or permission unavailable"
				}
				return mcp.NewToolResultError(msg), nil
			}
			envelope := map[string]any{"data": out}
			raw, e := json.Marshal(envelope)
			if e != nil {
				return mcp.NewToolResultError("response unavailable"), nil
			}
			return mcp.NewToolResultStructured(envelope, string(raw)), nil
		})
	}
	return server.NewStreamableHTTPServer(ms, server.WithStateLess(true), server.WithStreamableHTTPLogger(slog.New(slog.DiscardHandler)))
}
func (s *Store) RegisterPublic(r *gin.Engine, redisClient *redis.Client) {
	h := s.transport()
	hc := s.mcpHandler(true)
	vh := s.mcpV2Handler()
	limit := ratelimit.New(redisClient, "bank:connector:", time.Minute, "")
	go limit.StartCleanup(make(chan struct{}))
	// Stateless POST returns JSON/SSE for requests; this endpoint offers no standalone SSE stream.
	r.POST("/bank-mcp/:id", func(c *gin.Context) {
		startAudit(c)
		c.Header("Cache-Control", "no-store")
		if c.GetHeader("Origin") != "" || c.Request.URL.RawQuery != "" {
			c.AbortWithStatus(400)
			return
		}
		id := c.Param("id")
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || !canonical(id) || !strings.HasPrefix(token, "bkg_") || len(token) != 68 {
			c.AbortWithStatus(401)
			return
		}
		cred := credential{id, hash(token)}
		ctx := c.Request.Context()
		db := s.db.WithContext(ctx)
		if conn, kids, ce := s.proveConnection(db, cred, token, false); ce == nil {
			if !limit.Allow(c.Request.Context(), id, 60) {
				s.failedCall(ctx, cred, "rate_limit")
				c.AbortWithStatus(429)
				return
			}
			isV2, err := s.connectionIsV2(db, conn.ID)
			if err != nil {
				s.failedCall(ctx, cred, "auth")
				c.AbortWithStatus(503)
				return
			}
			if isV2 {
				if !s.v2Wired() || vh == nil {
					s.failedCall(ctx, cred, "auth")
					c.AbortWithStatus(503)
					return
				}
				c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<10)
				vh.ServeHTTP(c.Writer, c.Request.WithContext(context.WithValue(ctx, key{}, binding{credential: cred, secret: token})))
				return
			}
			tools, err := s.connectionTools(db, conn, kids)
			if err != nil {
				s.failedCall(ctx, cred, "auth")
				c.AbortWithStatus(503)
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<10)
			hc.ServeHTTP(c.Writer, c.Request.WithContext(context.WithValue(ctx, key{}, binding{credential: cred, tools: tools, secret: token})))
			return
		} else if !errors.Is(ce, denied) {
			s.failedCall(ctx, cred, "auth")
			c.AbortWithStatus(503)
			return
		}
		g, e := s.prove(db, cred, "", false)
		if e != nil {
			s.failedCall(ctx, cred, "auth")
			if errors.Is(e, denied) {
				c.AbortWithStatus(401)
			} else {
				c.AbortWithStatus(503)
			}
			return
		}
		if !limit.Allow(c.Request.Context(), id, 60) {
			s.failedCall(ctx, cred, "rate_limit")
			c.AbortWithStatus(429)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<10)
		h.ServeHTTP(c.Writer, c.Request.WithContext(context.WithValue(ctx, key{}, binding{credential: cred, tools: split(splitTools(g.Tools), g.ScopeKind)})))
	})
}
