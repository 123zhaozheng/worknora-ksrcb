package bankconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/ratelimit"
	"github.com/gin-gonic/gin"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/redis/go-redis/v9"
)

type binding struct {
	credential credential
	tools      string
	// Set for a multi-library connection: the presented token (to derive each
	// library's credential for this request only) and the kinds it covers.
	secret string
	kinds  []string
}
type key struct{}

func web(c *gin.Context) (owner, bool) {
	a, ok := bankaccess.ActorFromContext(c.Request.Context())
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
		c.Header("Cache-Control", "no-store")
		if _, ok := web(c); !ok {
			failure(c, denied)
			return
		}
		c.Next()
	})
	g.GET("/eligible-libraries", func(c *gin.Context) {
		rows, e := bankaccess.New(s.db).ConnectorCandidates(c.Request.Context(), "")
		if e != nil {
			failure(c, e)
			return
		}
		out := make([]map[string]string, 0, len(rows))
		for _, x := range rows {
			out = append(out, map[string]string{"kb_id": x.KBID, "title": x.Name})
		}
		c.JSON(200, gin.H{"success": true, "data": out})
	})
	g.GET("/libraries", func(c *gin.Context) {
		o, _ := web(c)
		rows, e := s.libraries(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true, "data": rows})
	})
	g.GET("/connections", func(c *gin.Context) {
		o, _ := web(c)
		rows, e := s.connections(c.Request.Context(), o)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"success": true, "data": rows})
	})
	g.POST("/connections", func(c *gin.Context) {
		var req struct {
			App   string   `json:"app_name"`
			KBs   []string `json:"kb_ids"`
			Tools []string `json:"tools"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			failure(c, invalid)
			return
		}
		o, _ := web(c)
		r, token, e := s.connect(c.Request.Context(), o, req.App, req.KBs, req.Tools)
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
	"list_published_documents": {"List only current published department sources with policy and publication pins.", nil},
	"search_published":         {"Search approved published excerpts only, with citation and policy revisions.", []string{"query"}},
	"read_published_excerpt":   {"Read one derived text page using the current publication and policy versions from list or search.", []string{"document_id", "publication_version", "policy_version", "page"}},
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

// mcpHandler serves the legacy single-library grants, or (multi) a connection
// whose tools accept an optional kb_id and are routed per library.
func (s *Store) mcpHandler(multi bool) http.Handler {
	serverName := "kunxiaozhi-personal-library"
	if multi {
		serverName = "kunxiaozhi-connector"
	}
	ms := server.NewMCPServer(serverName, "1.0.0", server.WithToolCapabilities(false), server.WithRecovery(), server.WithToolFilter(func(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
		b, ok := ctx.Value(key{}).(binding)
		out := []mcp.Tool{}
		if !ok {
			return out
		}
		for _, t := range tools {
			if multi {
				// list_knowledge_bases is how a client learns the kb_id values.
				if t.Name == "list_knowledge_bases" || (slices.Contains(strings.Split(b.tools, ","), t.Name) && slices.Contains(b.kinds, toolKind(t.Name))) {
					out = append(out, t)
				}
				continue
			}
			if slices.Contains(strings.Split(b.tools, ","), t.Name) {
				out = append(out, t)
			}
		}
		return out
	}))
	for _, name := range slices.Concat(catalog, publishedTools) {
		def := definitions[name]
		if multi && name == "list_knowledge_bases" {
			def.desc = "List the knowledge bases this connection may use (personal and published department libraries) with their kb_id."
		}
		write := strings.HasSuffix(name, "_document") && name != "read_document"
		opts := []mcp.ToolOption{mcp.WithDescription(def.desc), mcp.WithReadOnlyHintAnnotation(!write), mcp.WithDestructiveHintAnnotation(name == "delete_document" || name == "update_document"), mcp.WithOpenWorldHintAnnotation(false), mcp.WithSchemaAdditionalProperties(false)}
		if multi {
			opts = append(opts, mcp.WithString("kb_id", mcp.Description("Optional kb_id from list_knowledge_bases. Omit to cover every authorized library of this kind; required for add_document when several personal libraries are authorized.")))
		}
		for _, f := range def.keys {
			switch f {
			case "page":
				opts = append(opts, mcp.WithInteger(f, mcp.Description("Page 1–100 (default 1)")))
			case "expected_revision", "publication_version", "policy_version":
				opts = append(opts, mcp.WithInteger(f, mcp.Required()))
			default:
				opts = append(opts, mcp.WithString(f, mcp.Required()))
			}
		}
		ms.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			b, ok := ctx.Value(key{}).(binding)
			if !ok || (!slices.Contains(strings.Split(b.tools, ","), name) && !(multi && name == "list_knowledge_bases")) {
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
	return server.NewStreamableHTTPServer(ms, server.WithStateLess(true))
}
func (s *Store) RegisterPublic(r *gin.Engine, redisClient *redis.Client) {
	h := s.transport()
	hc := s.mcpHandler(true)
	limit := ratelimit.New(redisClient, "bank:connector:", time.Minute, "")
	go limit.StartCleanup(make(chan struct{}))
	// Stateless POST returns JSON/SSE for requests; this endpoint offers no standalone SSE stream.
	r.POST("/bank-mcp/:id", func(c *gin.Context) {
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
		if conn, kids, ce := s.proveConnection(c.Request.Context(), cred, token); ce == nil {
			if !limit.Allow(c.Request.Context(), id, 60) {
				c.AbortWithStatus(429)
				return
			}
			kinds := []string{}
			for _, k := range kids {
				if !slices.Contains(kinds, k.g.ScopeKind) {
					kinds = append(kinds, k.g.ScopeKind)
				}
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<10)
			hc.ServeHTTP(c.Writer, c.Request.WithContext(context.WithValue(c.Request.Context(), key{}, binding{cred, conn.Tools, token, kinds})))
			return
		} else if !errors.Is(ce, denied) {
			c.AbortWithStatus(503)
			return
		}
		g, e := prove(s.db.WithContext(c.Request.Context()), cred, "", false)
		if e != nil {
			if errors.Is(e, denied) {
				c.AbortWithStatus(401)
			} else {
				c.AbortWithStatus(503)
			}
			return
		}
		if !limit.Allow(c.Request.Context(), id, 60) {
			c.AbortWithStatus(429)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100<<10)
		h.ServeHTTP(c.Writer, c.Request.WithContext(context.WithValue(c.Request.Context(), key{}, binding{credential: cred, tools: g.Tools})))
	})
}
