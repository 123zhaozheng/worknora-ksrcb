package mcpserver

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

var originalReads = []string{"list_knowledge_bases", "search_knowledge", "grep_chunks", "list_documents", "read_document", "wiki_index", "wiki_search", "wiki_read_page"}

func TestKnowledgeProfileCatalogAndDefaultGrant(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	var all types.StringArray
	for _, d := range types.MCPEndpointToolCatalog() {
		all = append(all, d.Name)
		require.Equal(t, d.Destructive, d.RequiresSelectedKB, d.Name)
	}
	require.Len(t, all, 16)
	require.ElementsMatch(t, originalReads, types.DefaultMCPEndpointTools())
	ep := &types.MCPEndpoint{ID: "ep", TenantID: 1, Enabled: true, Tools: all, RateLimitPerMinute: 100}
	r := newTestEngine(t, ep)
	// Previously broad endpoints receive no writes until pinned to an explicit library.
	names := toolNames(t, rpc(t, r, "tools/list", map[string]any{}))
	require.Len(t, names, 13)
	require.NotContains(t, names, "add_document")
	require.False(t, types.MCPEndpointScope(ep).HasCapability(types.APIKeyCapabilityIngest))
	for _, n := range []string{"ask", "add_document", "update_document", "delete_document"} {
		resp := rpc(t, r, "tools/call", map[string]any{"name": n, "arguments": map[string]any{}})
		require.Contains(t, resp, "error", n)
		require.NotContains(t, resp, "result", n)
	}
	ep.KnowledgeBaseIDs = types.StringArray{"retail"}
	require.ElementsMatch(t, all, toolNames(t, rpc(t, r, "tools/list", map[string]any{})))
	require.True(t, types.MCPEndpointScope(ep).HasCapability(types.APIKeyCapabilityIngest))
	ep.Tools = types.StringArray(originalReads)
	require.ElementsMatch(t, originalReads, toolNames(t, rpc(t, r, "tools/list", map[string]any{})))
	require.Contains(t, rpc(t, r, "tools/call", map[string]any{"name": "delete_document", "arguments": map[string]any{"knowledge_id": "synthetic"}}), "error")
	// Reissuing historical credentials still requires covering original (not just effective) authority.
	require.Contains(t, types.MCPEndpointCapabilitiesForTools([]string{"ask", "delete_document"}), string(types.APIKeyCapabilityChat))
}

type libraryKnowledgeStub struct {
	stubKnowledgeService
	created, updated, deleted int
	createdState, editedState string
}

func (s *libraryKnowledgeStub) ListKnowledgeFolderTree(_ context.Context, kb string) (*types.KnowledgeFolderTree, error) {
	return &types.KnowledgeFolderTree{Folders: []*types.KnowledgeFolderNode{{Name: "synthetic-folder", Path: kb + "/example"}}}, nil
}
func (s *libraryKnowledgeStub) ListFAQEntries(_ context.Context, kb string, p *types.Pagination, _ []string, _ int64, _ string, _ string, _ string, on *bool) (*types.PageResult, error) {
	if on == nil || !*on {
		panic("disabled FAQs must be filtered before pagination")
	}
	return types.NewPageResult(1, p, []*types.FAQEntry{{ID: 1, KnowledgeBaseID: kb, IsEnabled: true, StandardQuestion: "synthetic-question"}}), nil
}
func (s *libraryKnowledgeStub) GetFAQEntry(_ context.Context, kb string, id int64) (*types.FAQEntry, error) {
	return &types.FAQEntry{ID: id, KnowledgeBaseID: kb, IsEnabled: id == 1, Answers: []string{"synthetic-answer"}}, nil
}
func (s *libraryKnowledgeStub) CreateKnowledgeFromManual(_ context.Context, kb string, p *types.ManualKnowledgePayload, _ string) (*types.Knowledge, error) {
	s.created++
	s.createdState = p.Status
	return &types.Knowledge{ID: "new", KnowledgeBaseID: kb}, nil
}
func (s *libraryKnowledgeStub) UpdateManualKnowledge(_ context.Context, id string, p *types.ManualKnowledgePayload) (*types.Knowledge, error) {
	if !p.OnlyIfDraft {
		panic("draft update must be conditional")
	}
	s.updated++
	s.editedState = p.Status
	return s.docs[id], nil
}
func (s *libraryKnowledgeStub) DeleteKnowledge(_ context.Context, _ string) error {
	s.deleted++
	return nil
}

type libraryWikiStub struct{ interfaces.WikiPageService }

func (s libraryWikiStub) GetGraph(_ context.Context, req *types.WikiGraphRequest) (*types.WikiGraphData, error) {
	if req.Mode != types.WikiGraphModeEgo || req.Depth != 1 || req.Limit != 100 {
		panic("unbounded Wiki graph")
	}
	return &types.WikiGraphData{Meta: types.WikiGraphMeta{Center: req.Center}}, nil
}
func (s libraryWikiStub) GetStats(_ context.Context, _ string) (*types.WikiStats, error) {
	return &types.WikiStats{TotalPages: 15, RecentUpdates: []*types.WikiPage{{Content: "private-revision"}}}, nil
}

func TestKnowledgeProfileOrdinaryLibraryProtocol(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	ep := &types.MCPEndpoint{ID: "retail-endpoint", TenantID: 1, Enabled: true, RateLimitPerMinute: 100, KnowledgeBaseIDs: types.StringArray{"retail", "faq", "wiki"}}
	for _, d := range types.MCPEndpointToolCatalog() {
		ep.Tools = append(ep.Tools, d.Name)
	}
	kb := &stubKBService{kbs: map[string]*types.KnowledgeBase{
		"retail": {ID: "retail", TenantID: 1}, "trading": {ID: "trading", TenantID: 1}, "elsewhere": {ID: "elsewhere", TenantID: 2},
		"faq": {ID: "faq", TenantID: 1, Type: types.KnowledgeBaseTypeFAQ}, "wiki": {ID: "wiki", TenantID: 1, IndexingStrategy: types.IndexingStrategy{WikiEnabled: true}},
	}}
	k := &libraryKnowledgeStub{stubKnowledgeService: stubKnowledgeService{docs: map[string]*types.Knowledge{
		"draft":     {ID: "draft", TenantID: 1, KnowledgeBaseID: "retail", Type: types.KnowledgeTypeManual, Metadata: types.JSON(`{"status":"draft"}`)},
		"published": {ID: "published", TenantID: 1, KnowledgeBaseID: "retail", Type: types.KnowledgeTypeManual, Metadata: types.JSON(`{"status":"publish"}`)},
		"other-doc": {ID: "other-doc", TenantID: 1, KnowledgeBaseID: "trading"},
	}}}
	srv := NewServer(kb, k, nil, libraryWikiStub{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/mcp/:endpoint_id", func(c *gin.Context) { c.Request = c.Request.WithContext(mcpCallContext(1, ep)); c.Next() }, gin.WrapH(srv.Handler()))
	run := func(name string, args map[string]any, ok bool) map[string]any {
		t.Helper()
		resp := rpc(t, r, "tools/call", map[string]any{"name": name, "arguments": args})
		require.NotContains(t, resp, "error", name)
		result := resp["result"].(map[string]any)
		require.Equal(t, !ok, result["isError"] == true, "%s: %v", name, result)
		return result
	}
	args := func(k string) map[string]any { return map[string]any{"knowledge_base_id": k} }
	// All five optional tools work without extra services; selection can neither be blank nor escape the endpoint.
	for _, name := range []string{"faq_read", "faq_list", "wiki_stats", "wiki_graph", "list_document_folders"} {
		for _, denied := range []string{"", "trading", "elsewhere"} {
			run(name, args(denied), false)
		}
	}
	require.Contains(t, run("list_document_folders", args("retail"), true)["structuredContent"], "folders")
	list := run("faq_list", args("faq"), true)["structuredContent"].(map[string]any)
	require.NotEmpty(t, list["entries"])
	require.NotEmpty(t, run("faq_read", map[string]any{"knowledge_base_id": "faq", "entry_id": 1}, true)["structuredContent"])
	run("faq_read", map[string]any{"knowledge_base_id": "faq", "entry_id": 2}, false)
	run("faq_list", args("retail"), false)
	run("wiki_stats", args("retail"), false)
	stats := run("wiki_stats", args("wiki"), true)["structuredContent"].(map[string]any)
	require.EqualValues(t, 15, stats["total_pages"])
	require.NotContains(t, stats, "recent_updates")
	run("wiki_graph", map[string]any{"knowledge_base_id": "wiki", "center": "synthetic", "limit": 10000}, true)
	// Writing a draft cannot trigger an ordinary URL ingestion or publish existing content.
	add := map[string]any{"knowledge_base_id": "trading", "title": "test", "content": "test"}
	run("add_document", add, false)
	add["knowledge_base_id"] = "retail"
	add["url"] = "https://example.invalid/fixture"
	run("add_document", add, false)
	delete(add, "url")
	add["publish"] = true
	run("add_document", add, false)
	delete(add, "publish")
	run("add_document", add, true)
	edit := map[string]any{"knowledge_id": "other-doc", "content": "updated"}
	run("update_document", edit, false)
	edit["knowledge_id"] = "published"
	run("update_document", edit, false)
	edit["knowledge_id"] = "draft"
	edit["publish"] = true
	run("update_document", edit, false)
	delete(edit, "publish")
	run("update_document", edit, true)
	run("delete_document", map[string]any{"knowledge_id": "other-doc"}, false)
	run("delete_document", map[string]any{"knowledge_id": "draft"}, true)
	require.Equal(t, 1, k.created)
	require.Equal(t, 1, k.updated)
	require.Equal(t, 1, k.deleted)
	require.Equal(t, types.ManualKnowledgeStatusDraft, k.createdState)
	require.Equal(t, k.createdState, k.editedState)
}
