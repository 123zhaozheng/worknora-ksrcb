package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Each optional library operation receives exactly one resolved, viewer-authorized
// KB and its owner context. A blank selector never falls back to all libraries.
type libraryRead func(context.Context, *types.KnowledgeBase, mcp.CallToolRequest) (any, error)

func (s *Server) libraryRead(name, description string, handler libraryRead, fields ...mcp.ToolOption) server.ServerTool {
	opts := []mcp.ToolOption{mcp.WithDescription(description), readOnlyEndpointAnnotations(), mcp.WithString("knowledge_base_id", mcp.Required(), mcp.Description("Knowledge base ID or exact name"))}
	return server.ServerTool{Tool: mcp.NewTool(name, append(opts, fields...)...), Handler: func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ep, err := endpointFromContext(ctx)
		if err != nil {
			return mcp.NewToolResultError("unauthorized"), nil
		}
		selector, err := req.RequireString("knowledge_base_id")
		if err != nil || strings.TrimSpace(selector) == "" {
			return mcp.NewToolResultError("knowledge_base_id is required"), nil
		}
		kbs, err := s.selectKnowledgeBases(ctx, ep, []string{selector})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		kb := kbs[0]
		ctx, err = s.scopedKBContext(ctx, kb, types.OrgRoleViewer)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		data, err := handler(ctx, kb, req)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(data)
	}}
}
func (s *Server) libraryTools() []server.ServerTool {
	return []server.ServerTool{
		s.libraryRead(types.MCPEndpointToolListFolders, "View the folder tree and document counts for one library.", s.listFolders),
		s.libraryRead(types.MCPEndpointToolFAQList, "Browse enabled FAQ questions and their IDs, optionally matching a keyword. Use faq_read for an answer.", s.listFAQ, mcp.WithString("keyword"), mcp.WithNumber("page"), mcp.WithNumber("page_size", mcp.Description("1 to 50, default 20"))),
		s.libraryRead(types.MCPEndpointToolFAQRead, "Read the maintained answers for an enabled FAQ question.", s.readFAQ, mcp.WithNumber("entry_id", mcp.Required())),
		s.libraryRead(types.MCPEndpointToolWikiGraph, "Browse a Wiki link graph, optionally focused on neighbors of a page slug.", s.wikiGraph, mcp.WithString("center"), mcp.WithNumber("limit", mcp.Description("1 to 100 nodes, default 30"))),
		s.libraryRead(types.MCPEndpointToolWikiStats, "Count Wiki pages, links, and unlinked pages by library.", s.wikiStats),
	}
}

func (s *Server) listFolders(ctx context.Context, kb *types.KnowledgeBase, _ mcp.CallToolRequest) (any, error) {
	return s.knowledgeService.ListKnowledgeFolderTree(ctx, kb.ID)
}
func (s *Server) listFAQ(ctx context.Context, kb *types.KnowledgeBase, r mcp.CallToolRequest) (any, error) {
	if kb.Type != types.KnowledgeBaseTypeFAQ {
		return nil, fmt.Errorf("select a FAQ knowledge base")
	}
	p := &types.Pagination{Page: min(max(r.GetInt("page", 1), 1), 1_000_000), PageSize: min(max(r.GetInt("page_size", 20), 1), 50)}
	enabled := true
	page, err := s.knowledgeService.ListFAQEntries(ctx, kb.ID, p, nil, 0, strings.TrimSpace(r.GetString("keyword", "")), "", "desc", &enabled)
	if err != nil {
		return nil, err
	}
	entries := []map[string]any{}
	rows, ok := page.Data.([]*types.FAQEntry)
	if !ok {
		return nil, fmt.Errorf("FAQ entries unavailable")
	}
	for _, row := range rows {
		if row != nil && row.KnowledgeBaseID == kb.ID && row.IsEnabled {
			entries = append(entries, map[string]any{"entry_id": row.ID, "question": row.StandardQuestion})
		}
	}
	return map[string]any{"entries": entries, "page": page.Page, "page_size": page.PageSize, "total": page.Total}, nil
}
func (s *Server) readFAQ(ctx context.Context, kb *types.KnowledgeBase, r mcp.CallToolRequest) (any, error) {
	if kb.Type != types.KnowledgeBaseTypeFAQ {
		return nil, fmt.Errorf("select a FAQ knowledge base")
	}
	id, err := r.RequireInt("entry_id")
	if err != nil || id < 1 {
		return nil, fmt.Errorf("a positive entry_id is required")
	}
	row, err := s.knowledgeService.GetFAQEntry(ctx, kb.ID, int64(id))
	if err != nil || row == nil || !row.IsEnabled || row.KnowledgeBaseID != kb.ID {
		return nil, fmt.Errorf("FAQ entry unavailable")
	}
	return map[string]any{"entry_id": row.ID, "question": row.StandardQuestion, "answers": row.Answers, "updated_at": row.UpdatedAt}, nil
}
func (s *Server) wikiGraph(ctx context.Context, kb *types.KnowledgeBase, r mcp.CallToolRequest) (any, error) {
	if !kb.IsWikiEnabled() {
		return nil, errNoWikiInScope
	}
	req := &types.WikiGraphRequest{KnowledgeBaseID: kb.ID, Mode: types.WikiGraphModeOverview, Depth: 1, Limit: min(max(r.GetInt("limit", 30), 1), 100)}
	if req.Center = strings.TrimSpace(r.GetString("center", "")); req.Center != "" {
		req.Mode = types.WikiGraphModeEgo
	}
	return s.wikiService.GetGraph(ctx, req)
}
func (s *Server) wikiStats(ctx context.Context, kb *types.KnowledgeBase, _ mcp.CallToolRequest) (any, error) {
	if !kb.IsWikiEnabled() {
		return nil, errNoWikiInScope
	}
	stats, err := s.wikiService.GetStats(ctx, kb.ID)
	if err != nil {
		return nil, err
	}
	// Never include unpublished recent page bodies or administration activity.
	return map[string]any{"total_pages": stats.TotalPages, "pages_by_type": stats.PagesByType, "total_links": stats.TotalLinks, "orphan_count": stats.OrphanCount}, nil
}
