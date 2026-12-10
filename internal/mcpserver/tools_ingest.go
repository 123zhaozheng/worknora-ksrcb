package mcpserver

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/mark3labs/mcp-go/mcp"
)

const mcpChannel = "mcp"

func addDocumentTool() mcp.Tool {
	return mcp.NewTool(types.MCPEndpointToolAddDocument,
		mcp.WithDescription("Create a Markdown draft in an explicitly authorized ordinary knowledge base. A human publishes it in the workspace."),
		mcp.WithString("knowledge_base_id", mcp.Required(), mcp.Description("Knowledge base ID or exact name")),
		mcp.WithString("title", mcp.Required()), mcp.WithString("content", mcp.Required()),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true))
}

func updateDocumentTool() mcp.Tool {
	return mcp.NewTool(types.MCPEndpointToolUpdateDocument,
		mcp.WithDescription("Edit an unpublished Markdown draft in an explicitly authorized ordinary knowledge base. Does not publish or replace a published document."),
		mcp.WithString("knowledge_id", mcp.Required()), mcp.WithString("title"), mcp.WithString("content", mcp.Required()),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true))
}

func deleteDocumentTool() mcp.Tool {
	return mcp.NewTool(types.MCPEndpointToolDeleteDocument,
		mcp.WithDescription("Permanently delete a document and its index data from its knowledge base."),
		mcp.WithString("knowledge_id", mcp.Required(), mcp.Description("Document id")),
		mcp.WithDestructiveHintAnnotation(true),
	)
}

func manualStatus(publish bool) string {
	if publish {
		return types.ManualKnowledgeStatusPublish
	}
	return types.ManualKnowledgeStatusDraft
}

func (s *Server) handleAddDocument(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ep, err := endpointFromContext(ctx)
	if err != nil {
		return mcp.NewToolResultError("unauthorized"), nil
	}
	selector, err := req.RequireString("knowledge_base_id")
	if err != nil || strings.TrimSpace(selector) == "" {
		return mcp.NewToolResultError("knowledge_base_id is required"), nil
	}
	title := strings.TrimSpace(req.GetString("title", ""))
	if title == "" {
		return mcp.NewToolResultError("title is required"), nil
	}
	content := req.GetString("content", "")
	url := strings.TrimSpace(req.GetString("url", ""))
	if url != "" || req.GetBool("publish", false) {
		return mcp.NewToolResultError("this endpoint accepts Markdown drafts only"), nil
	}
	if strings.TrimSpace(content) == "" && url == "" {
		return mcp.NewToolResultError("either content or url is required"), nil
	}
	kbs, err := s.selectKnowledgeBases(ctx, ep, []string{selector})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	kb := kbs[0]
	ctx, err = s.scopedKBContext(ctx, kb, types.OrgRoleEditor)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := access.RequireKBWrite(ctx, kb); err != nil {
		return mcp.NewToolResultError("this endpoint is not allowed to write to knowledge base " + kb.ID), nil
	}

	var created *types.Knowledge
	if url != "" {
		created, err = s.knowledgeService.CreateKnowledgeFromURL(
			ctx, kb.ID, url, "", "", nil, title, nil, mcpChannel, nil,
		)
	} else {
		created, err = s.knowledgeService.CreateKnowledgeFromManual(ctx, kb.ID, &types.ManualKnowledgePayload{
			Title:   title,
			Content: content,
			Status:  manualStatus(false),
			Channel: mcpChannel,
		}, mcpChannel)
	}
	if err != nil {
		return mcp.NewToolResultErrorFromErr("failed to add document", err), nil
	}

	return jsonResult(map[string]any{"knowledge_base_id": kb.ID, "document": summarizeKnowledge(created), "status": "draft"})
}

func (s *Server) handleUpdateDocument(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ep, err := endpointFromContext(ctx)
	if err != nil {
		return mcp.NewToolResultError("unauthorized"), nil
	}
	knowledgeID, err := req.RequireString("knowledge_id")
	if err != nil {
		return mcp.NewToolResultError("knowledge_id is required"), nil
	}
	content := req.GetString("content", "")
	if strings.TrimSpace(content) == "" {
		return mcp.NewToolResultError("content is required"), nil
	}
	existing, kb, err := s.knowledgeInScope(ctx, ep, knowledgeID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	ctx, err = s.scopedKBContext(ctx, kb, types.OrgRoleEditor)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	{
		meta, err := existing.ManualMetadata()
		if !existing.IsManual() || err != nil || meta == nil || meta.Status != types.ManualKnowledgeStatusDraft || req.GetBool("publish", false) {
			return mcp.NewToolResultError("only an unpublished Markdown draft may be edited"), nil
		}
	}

	title := strings.TrimSpace(req.GetString("title", ""))
	if title == "" {
		title = existing.Title
	}
	updated, err := s.knowledgeService.UpdateManualKnowledge(ctx, existing.ID, &types.ManualKnowledgePayload{
		OnlyIfDraft: true,
		Title:       title,
		Content:     content,
		Status:      manualStatus(false),
		Channel:     mcpChannel,
	})
	if err != nil {
		return mcp.NewToolResultErrorFromErr("failed to update document", err), nil
	}

	return jsonResult(map[string]any{"document": summarizeKnowledge(updated), "status": "draft"})
}

func (s *Server) handleDeleteDocument(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	ep, err := endpointFromContext(ctx)
	if err != nil {
		return mcp.NewToolResultError("unauthorized"), nil
	}
	knowledgeID, err := req.RequireString("knowledge_id")
	if err != nil {
		return mcp.NewToolResultError("knowledge_id is required"), nil
	}
	existing, kb, err := s.knowledgeInScope(ctx, ep, knowledgeID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	ctx, err = s.scopedKBContext(ctx, kb, types.OrgRoleEditor)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := s.knowledgeService.DeleteKnowledge(ctx, existing.ID); err != nil {
		return mcp.NewToolResultErrorFromErr("failed to delete document", err), nil
	}
	return jsonResult(map[string]any{
		"deleted":      true,
		"knowledge_id": existing.ID,
		"title":        existing.Title,
	})
}
