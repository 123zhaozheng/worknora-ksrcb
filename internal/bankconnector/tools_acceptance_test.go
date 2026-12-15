package bankconnector

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	mcpclient "github.com/mark3labs/mcp-go/client"
	mcpclienttransport "github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type acceptanceSearchCall struct {
	Tenant           *types.Tenant
	Method           string
	KBID             string
	Params           types.SearchParams
	ReaderVisibility bool
}

type acceptanceKBService struct {
	interfaces.KnowledgeBaseService
	db       *gorm.DB
	mu       sync.Mutex
	searches []acceptanceSearchCall
}

func (s *acceptanceKBService) GetKnowledgeBasesByIDsOnly(
	ctx context.Context,
	ids []string,
) ([]*types.KnowledgeBase, error) {
	if len(ids) == 0 {
		return []*types.KnowledgeBase{}, nil
	}
	var rows []*types.KnowledgeBase
	err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error
	return rows, err
}

func (s *acceptanceKBService) ResolveEmbeddingModelKeys(
	_ context.Context,
	kbs []*types.KnowledgeBase,
) map[string]string {
	out := make(map[string]string, len(kbs))
	for _, kb := range kbs {
		if kb != nil {
			out[kb.ID] = kb.EmbeddingModelID
		}
	}
	return out
}

func (s *acceptanceKBService) record(
	ctx context.Context,
	method, kbID string,
	params types.SearchParams,
) {
	params.KnowledgeBaseIDs = append([]string(nil), params.KnowledgeBaseIDs...)
	params.KnowledgeIDs = append([]string(nil), params.KnowledgeIDs...)
	s.mu.Lock()
	tenant, _ := types.TenantInfoFromContext(ctx)
	s.searches = append(s.searches, acceptanceSearchCall{
		Tenant:           tenant,
		Method:           method,
		KBID:             kbID,
		Params:           params,
		ReaderVisibility: types.ReaderVisibility(ctx),
	})
	s.mu.Unlock()
}

func (s *acceptanceKBService) calls() []acceptanceSearchCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]acceptanceSearchCall(nil), s.searches...)
}

func (s *acceptanceKBService) resultsForKB(kbID string) ([]*types.SearchResult, error) {
	var doc types.Knowledge
	if err := s.db.Where(
		"knowledge_base_id=? AND parse_status=? AND enable_status=?",
		kbID, types.ParseStatusCompleted, "enabled",
	).Order("id").Take(&doc).Error; err != nil {
		return nil, err
	}
	var chunk types.Chunk
	if err := s.db.Where(
		"knowledge_id=? AND is_enabled=? AND index_status=?",
		doc.ID, true, "ready",
	).Order("chunk_index,id").Take(&chunk).Error; err != nil {
		return nil, err
	}
	return []*types.SearchResult{{
		ID:              chunk.ID,
		Content:         chunk.Content,
		KnowledgeID:     doc.ID,
		KnowledgeBaseID: kbID,
		ChunkIndex:      chunk.ChunkIndex,
		KnowledgeTitle:  doc.Title,
		StartAt:         chunk.StartAt,
		EndAt:           chunk.EndAt,
		Score:           0.9,
		ChunkType:       types.ChunkTypeText,
		ContentRevision: chunk.ContentRevision,
	}}, nil
}

func (s *acceptanceKBService) HybridSearch(
	ctx context.Context,
	id string,
	params types.SearchParams,
) ([]*types.SearchResult, error) {
	s.record(ctx, "HybridSearch", id, params)
	return s.resultsForKB(id)
}

func (s *acceptanceKBService) HybridSearchWithRerank(
	ctx context.Context,
	id string,
	params types.SearchParams,
) (*types.RetrievalResult, error) {
	s.record(ctx, "HybridSearchWithRerank", id, params)
	hits, err := s.resultsForKB(id)
	if err != nil {
		return nil, err
	}
	return &types.RetrievalResult{
		Results: hits,
		Meta: types.RetrievalMeta{Rerank: &types.RerankDiagnostics{
			Applied:            true,
			Outcome:            types.RerankOutcomeOK,
			Threshold:          0.2,
			EffectiveThreshold: 0.2,
			TopScore:           0.9,
			CandidateCount:     len(hits),
			ResultCount:        len(hits),
		}},
	}, nil
}

type acceptanceDocumentService struct {
	interfaces.KnowledgeService
	db *gorm.DB
}

func (s *acceptanceDocumentService) SearchKnowledgeForScopes(
	ctx context.Context,
	scopes []types.KnowledgeSearchScope,
	keyword string,
	offset, limit int,
	_ []string,
) ([]*types.Knowledge, bool, int64, error) {
	if len(scopes) == 0 {
		return []*types.Knowledge{}, false, 0, nil
	}
	conditions := make([]string, 0, len(scopes))
	values := make([]any, 0, len(scopes)*2)
	for _, scope := range scopes {
		conditions = append(conditions, "(tenant_id=? AND knowledge_base_id=?)")
		values = append(values, scope.TenantID, scope.KBID)
	}
	var rows []*types.Knowledge
	err := s.db.WithContext(ctx).
		Where("deleted_at IS NULL AND enable_status=? AND parse_status=?", "enabled", types.ParseStatusCompleted).
		Where(strings.Join(conditions, " OR "), values...).
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, false, 0, err
	}
	needle := strings.ToLower(strings.TrimSpace(keyword))
	filtered := make([]*types.Knowledge, 0, len(rows))
	for _, row := range rows {
		if needle == "" ||
			strings.Contains(strings.ToLower(row.Title), needle) ||
			strings.Contains(strings.ToLower(row.FileName), needle) {
			filtered = append(filtered, row)
		}
	}
	total := int64(len(filtered))
	if offset < 0 {
		offset = 0
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := len(filtered)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return filtered[offset:end], end < len(filtered), total, nil
}

type acceptanceChunkService struct {
	interfaces.ChunkService
	db     *gorm.DB
	mu     sync.Mutex
	onList func()
}

func (s *acceptanceChunkService) setListHook(hook func()) {
	s.mu.Lock()
	s.onList = hook
	s.mu.Unlock()
}

func (s *acceptanceChunkService) GetChunkByID(ctx context.Context, id string) (*types.Chunk, error) {
	query := s.db.WithContext(ctx).Where("id=?", id)
	if tenantID, ok := types.TenantIDFromContext(ctx); ok {
		query = query.Where("tenant_id=?", tenantID)
	}
	var chunk types.Chunk
	if err := query.Take(&chunk).Error; err != nil {
		return nil, err
	}
	return &chunk, nil
}

func (s *acceptanceChunkService) ListPagedChunksByKnowledgeID(
	ctx context.Context,
	knowledgeID string,
	page *types.Pagination,
	chunkTypes []types.ChunkType,
) (*types.PageResult, error) {
	s.mu.Lock()
	hook := s.onList
	s.onList = nil
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	if page == nil {
		page = &types.Pagination{Page: 1, PageSize: 20}
	}
	query := s.db.WithContext(ctx).Where("knowledge_id=?", knowledgeID)
	if tenantID, ok := types.TenantIDFromContext(ctx); ok {
		query = query.Where("tenant_id=?", tenantID)
	}
	if len(chunkTypes) > 0 {
		query = query.Where("chunk_type IN ?", chunkTypes)
	}
	var rows []*types.Chunk
	if err := query.Where("is_enabled=? AND index_status=?", true, "ready").
		Order("chunk_index ASC,start_at ASC,id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	pageNumber := page.GetPage()
	pageSize := page.GetPageSize()
	start := (pageNumber - 1) * pageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + pageSize
	if end > len(rows) {
		end = len(rows)
	}
	return &types.PageResult{
		Total:    int64(len(rows)),
		Page:     pageNumber,
		PageSize: pageSize,
		Data:     rows[start:end],
	}, nil
}

type acceptanceToolsEnv struct {
	*connectorV2Fixture
	server *httptest.Server
	base   string
	kb     *acceptanceKBService
	chunks *acceptanceChunkService
}

func newAcceptanceToolsEnv(t *testing.T) *acceptanceToolsEnv {
	t.Helper()
	fixture := newConnectorV2Fixture(t)
	kb := &acceptanceKBService{db: fixture.db}
	documents := &acceptanceDocumentService{db: fixture.db}
	chunks := &acceptanceChunkService{db: fixture.db}
	fixture.store.chunks = chunks
	fixture.space.RegisterSearch(
		gin.New().Group("/_acceptance"),
		kb,
		documents,
		func(*gorm.DB) interfaces.AuditLogService { return nil },
	)
	router := gin.New()
	fixture.store.RegisterPublic(router, nil)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &acceptanceToolsEnv{
		connectorV2Fixture: fixture,
		server:             server,
		base:               server.URL,
		kb:                 kb,
		chunks:             chunks,
	}
}

func (e *acceptanceToolsEnv) connectV2Client(
	t *testing.T,
	name string,
	policies []GrantPolicy,
) (connectionReceiptV2, *mcpclient.Client) {
	t.Helper()
	conn, token, err := e.store.connectV2(connectorV2WebContext(e.owner), e.owner, name, policies)
	require.NoError(t, err)
	return conn, newAcceptanceMCPClient(t, e.base, conn.ID, token)
}

func (e *acceptanceToolsEnv) connectLegacyClient(
	t *testing.T,
	name string,
	kbs, tools []string,
) (ConnectionReceipt, *mcpclient.Client) {
	t.Helper()
	conn, token, err := e.store.connect(connectorV2WebContext(e.owner), e.owner, name, kbs, tools)
	require.NoError(t, err)
	return conn, newAcceptanceMCPClient(t, e.base, conn.ID, token)
}

func newAcceptanceMCPClient(
	t *testing.T,
	base, connectionID, token string,
) *mcpclient.Client {
	t.Helper()
	clientTransport, err := mcpclienttransport.NewStreamableHTTP(
		strings.TrimRight(base, "/")+"/bank-mcp/"+connectionID,
		mcpclienttransport.WithHTTPHeaders(map[string]string{
			"Authorization": "Bearer " + token,
		}),
		mcpclienttransport.WithHTTPTimeout(10*time.Second),
		mcpclienttransport.WithHTTPLogger(slog.New(slog.DiscardHandler)),
	)
	require.NoError(t, err)
	c := mcpclient.NewClient(clientTransport)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, c.Start(ctx))
	_, err = c.Initialize(ctx, mcp.InitializeRequest{Params: mcp.InitializeParams{
		ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
		Capabilities:    mcp.ClientCapabilities{},
		ClientInfo: mcp.Implementation{
			Name:    "bankconnector-acceptance",
			Version: "1.0.0",
		},
	}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func acceptanceListTools(t *testing.T, c *mcpclient.Client) []mcp.Tool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	require.NoError(t, err)
	require.NotNil(t, result)
	return result.Tools
}

func acceptanceToolNames(tools []mcp.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func acceptanceTryCall(
	c *mcpclient.Client,
	name string,
	arguments any,
) (*mcp.CallToolResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
		Name:      name,
		Arguments: arguments,
	}})
}

func acceptanceStructuredRaw(t *testing.T, result *mcp.CallToolResult) []byte {
	t.Helper()
	require.NotNil(t, result)
	if len(result.RawStructuredContent) > 0 {
		return append([]byte(nil), result.RawStructuredContent...)
	}
	if result.StructuredContent != nil {
		raw, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		return raw
	}
	for _, content := range result.Content {
		if text, ok := mcp.AsTextContent(content); ok {
			return []byte(text.Text)
		}
	}
	require.FailNow(t, "MCP tool result has no structured content or text")
	return nil
}

func acceptanceCallRaw(
	t *testing.T,
	c *mcpclient.Client,
	name string,
	arguments any,
) (*mcp.CallToolResult, []byte) {
	t.Helper()
	result, err := acceptanceTryCall(c, name, arguments)
	require.NoError(t, err)
	return result, acceptanceStructuredRaw(t, result)
}

func acceptanceCallV2(
	t *testing.T,
	c *mcpclient.Client,
	name string,
	arguments any,
) (bankspace.ToolResult, []byte, bool) {
	t.Helper()
	wire, raw := acceptanceCallRaw(t, c, name, arguments)
	var result bankspace.ToolResult
	require.NoError(t, json.Unmarshal(raw, &result), string(raw))
	require.Equal(t, ConnectorSchemaVersionV2, result.SchemaVersion, string(raw))
	return result, raw, wire.IsError
}

func acceptanceRequireV2Status(
	t *testing.T,
	c *mcpclient.Client,
	name string,
	arguments any,
	status string,
) (bankspace.ToolResult, []byte) {
	t.Helper()
	result, raw, isError := acceptanceCallV2(t, c, name, arguments)
	require.True(t, isError, string(raw))
	require.Equal(t, status, result.Status, string(raw))
	return result, raw
}

func acceptanceRequireToolDenied(
	t *testing.T,
	c *mcpclient.Client,
	name string,
	arguments any,
) {
	t.Helper()
	result, err := acceptanceTryCall(c, name, arguments)
	if err != nil {
		return
	}
	require.NotNil(t, result)
	require.True(t, result.IsError, "tool %s unexpectedly succeeded", name)
}

func acceptanceItems(t *testing.T, result bankspace.ToolResult) []map[string]any {
	t.Helper()
	items := make([]map[string]any, 0, len(result.Items))
	for _, raw := range result.Items {
		item, ok := raw.(map[string]any)
		require.True(t, ok, "expected object item, got %T", raw)
		items = append(items, item)
	}
	return items
}

func acceptanceItemBy(
	t *testing.T,
	items []map[string]any,
	field, value string,
) map[string]any {
	t.Helper()
	for _, item := range items {
		if item[field] == value {
			return item
		}
	}
	require.FailNow(t, "item not found", "%s=%s", field, value)
	return nil
}

func acceptanceString(t *testing.T, item map[string]any, field string) string {
	t.Helper()
	value, ok := item[field].(string)
	require.True(t, ok, "%s must be a string: %#v", field, item[field])
	return value
}

func acceptanceLibraryHandle(t *testing.T, c *mcpclient.Client, name string) string {
	t.Helper()
	result, raw, isError := acceptanceCallV2(t, c, "list_knowledge_bases", map[string]any{})
	require.False(t, isError, string(raw))
	require.Equal(t, "ok", result.Status, string(raw))
	item := acceptanceItemBy(t, acceptanceItems(t, result), "name", name)
	handle := acceptanceString(t, item, "kb_id")
	require.NotEmpty(t, handle)
	return handle
}

func acceptanceLegacyData(
	t *testing.T,
	c *mcpclient.Client,
	name string,
	arguments any,
) ([]map[string]any, []byte) {
	t.Helper()
	wire, raw := acceptanceCallRaw(t, c, name, arguments)
	require.False(t, wire.IsError, string(raw))
	type library struct {
		KBID string           `json:"kb_id"`
		Data []map[string]any `json:"data"`
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(raw, &envelope))
	var selected library
	if name == "read_document" {
		require.NoError(t, json.Unmarshal(envelope.Data, &selected))
	} else {
		var grouped []library
		require.NoError(t, json.Unmarshal(envelope.Data, &grouped))
		require.Len(t, grouped, 1)
		selected = grouped[0]
	}
	require.NotEmpty(t, selected.KBID)
	return selected.Data, raw
}

func acceptanceForbiddenTools() []string {
	return []string{"get_original_file", "data_analysis", "data_schema"}
}

func acceptanceRequireAbsentTools(t *testing.T, tools []mcp.Tool, forbidden ...string) {
	t.Helper()
	names := acceptanceToolNames(tools)
	for _, name := range forbidden {
		require.NotContains(t, names, name)
	}
}

func TestMCPAcceptanceV2IsolationModesAndLegacyBoundary(t *testing.T) {
	env := newAcceptanceToolsEnv(t)
	ungrantedKB := "11111111-1111-4111-8111-111111111111"
	now := time.Now().UTC()
	require.NoError(t, env.db.Exec(
		"INSERT INTO knowledge_bases(id,name,type,tenant_id,creator_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		ungrantedKB, "未授权可见库", "document", env.owner.tenant, env.owner.user, now, now,
	).Error)
	_, v2 := env.connectV2Client(t, "验收隔离", []GrantPolicy{
		{
			KBID:    env.personalKB,
			Actions: []string{"search_knowledge"},
			Modes:   []string{"hybrid", "semantic", "keyword", "literal"},
		},
		{
			KBID:    env.publishedKB,
			Actions: []string{"list_documents", "read_document"},
			Modes:   []string{},
		},
	})

	tools := acceptanceListTools(t, v2)
	require.ElementsMatch(t, []string{
		"list_knowledge_bases", "list_documents", "search_knowledge", "read_document",
	}, acceptanceToolNames(tools))
	acceptanceRequireAbsentTools(t, tools, acceptanceForbiddenTools()...)

	listed, listedRaw, listedError := acceptanceCallV2(t, v2, "list_knowledge_bases", map[string]any{})
	require.False(t, listedError, string(listedRaw))
	require.Equal(t, "ok", listed.Status, string(listedRaw))
	items := acceptanceItems(t, listed)
	require.Len(t, items, 2)
	personalItem := acceptanceItemBy(t, items, "name", "个人资料")
	publishedItem := acceptanceItemBy(t, items, "name", "共享资料")
	personalHandle := acceptanceString(t, personalItem, "kb_id")
	publishedHandle := acceptanceString(t, publishedItem, "kb_id")
	require.ElementsMatch(t, []string{"search_knowledge"}, stringValues(t, personalItem["allowed_actions"]))
	require.ElementsMatch(t, []string{"hybrid", "semantic", "keyword", "literal"}, stringValues(t, personalItem["available_modes"]))
	require.Equal(t, "excerpt", personalItem["read_scope"])
	personalPolicy := personalItem["output_policy"].(map[string]any)
	require.Equal(t, true, personalPolicy["excerpt_only"])
	require.Equal(t, false, personalPolicy["original_delivery"])
	require.ElementsMatch(t, []string{"list_documents", "read_document"}, stringValues(t, publishedItem["allowed_actions"]))
	require.Empty(t, stringValues(t, publishedItem["available_modes"]))
	require.Equal(t, "context", publishedItem["read_scope"])
	require.NotContains(t, string(listedRaw), env.personalKB)
	require.NotContains(t, string(listedRaw), env.publishedKB)
	require.NotContains(t, string(listedRaw), ungrantedKB)
	require.NotContains(t, string(listedRaw), "未授权可见库")

	var personalChunk types.Chunk
	require.NoError(t, env.db.Where("knowledge_id=?", env.personalDocID).Take(&personalChunk).Error)
	var publishedChunk types.Chunk
	require.NoError(t, env.db.Where("knowledge_id=?", env.publishedDocID).Take(&publishedChunk).Error)

	searchCalls := len(env.kb.calls())
	for _, tc := range []struct {
		mode            string
		disableKeywords bool
		disableVector   bool
	}{
		{mode: "hybrid"},
		{mode: "semantic", disableKeywords: true},
		{mode: "keyword", disableVector: true},
	} {
		result, raw, isError := acceptanceCallV2(t, v2, "search_knowledge", map[string]any{
			"query": "制度", "mode": tc.mode, "kb_ids": []string{personalHandle},
		})
		require.False(t, isError, string(raw))
		require.Equal(t, "ok", result.Status, string(raw))
		require.Len(t, result.Modes, 1)
		require.Equal(t, tc.mode, result.Modes[0].ModeUsed)
		require.False(t, result.Modes[0].Degraded)
		require.Empty(t, result.Modes[0].FallbackReason)
		require.NotEqual(t, env.personalKB, result.Modes[0].KBID)
		item := acceptanceItems(t, result)[0]
		require.Equal(t, "个人制度", item["title"])
		require.Equal(t, false, item["can_read_context"])
		require.NotContains(t, item, "document_id")
		require.NotContains(t, item, "chunk_id")
		require.NotEmpty(t, item["evidence_id"])
		require.NotContains(t, string(raw), env.personalKB)
		require.NotContains(t, string(raw), env.personalDocID)
		require.NotContains(t, string(raw), personalChunk.ID)

		calls := env.kb.calls()
		require.Len(t, calls, searchCalls+1)
		call := calls[len(calls)-1]
		require.Equal(t, "HybridSearch", call.Method)
		require.Equal(t, env.personalKB, call.KBID)
		require.True(t, call.ReaderVisibility)
		require.NotNil(t, call.Tenant)
		require.Equal(t, env.owner.tenant, call.Tenant.ID)
		require.Equal(t, "制度", call.Params.QueryText)
		require.Equal(t, tc.disableKeywords, call.Params.DisableKeywordsMatch)
		require.Equal(t, tc.disableVector, call.Params.DisableVectorMatch)
		require.Equal(t, []string{env.personalKB}, call.Params.KnowledgeBaseIDs)
		require.Equal(t, []string{env.personalDocID}, call.Params.KnowledgeIDs)
		require.True(t, call.Params.SkipContextEnrichment)
		require.Nil(t, call.Params.Rerank)
		require.Greater(t, call.Params.MatchCount, 0)
		searchCalls = len(calls)
	}

	literal, literalRaw, literalError := acceptanceCallV2(t, v2, "search_knowledge", map[string]any{
		"query": "制度", "mode": "literal", "kb_ids": []string{personalHandle},
	})
	require.False(t, literalError, string(literalRaw))
	require.Equal(t, "ok", literal.Status, string(literalRaw))
	require.Len(t, literal.Modes, 1)
	require.Equal(t, "literal", literal.Modes[0].ModeUsed)
	require.Len(t, env.kb.calls(), searchCalls)
	literalItem := acceptanceItems(t, literal)[0]
	require.NotContains(t, literalItem, "document_id")
	require.NotContains(t, literalItem, "chunk_id")
	require.Equal(t, false, literalItem["can_read_context"])

	acceptanceRequireV2Status(t, v2, "list_documents", map[string]any{
		"kb_id": personalHandle,
	}, "resource_unavailable")
	acceptanceRequireV2Status(t, v2, "search_knowledge", map[string]any{
		"query": "制度", "mode": "literal", "kb_ids": []string{publishedHandle},
	}, "resource_unavailable")
	allSearchable, allSearchableRaw, allSearchableError := acceptanceCallV2(t, v2, "search_knowledge", map[string]any{
		"query": "制度", "mode": "keyword",
	})
	require.False(t, allSearchableError, string(allSearchableRaw))
	require.Equal(t, "ok", allSearchable.Status, string(allSearchableRaw))
	require.Len(t, allSearchable.Modes, 1)
	allCalls := env.kb.calls()
	require.Equal(t, []string{env.personalKB}, allCalls[len(allCalls)-1].Params.KnowledgeBaseIDs)

	documents, documentsRaw, documentsError := acceptanceCallV2(t, v2, "list_documents", map[string]any{
		"kb_id": publishedHandle,
	})
	require.False(t, documentsError, string(documentsRaw))
	require.Equal(t, "ok", documents.Status, string(documentsRaw))
	documentItem := acceptanceItems(t, documents)[0]
	publishedDocHandle := acceptanceString(t, documentItem, "document_id")
	require.NotEqual(t, env.publishedDocID, publishedDocHandle)
	require.Equal(t, "共享制度", documentItem["title"])
	require.Equal(t, true, documentItem["readable"])
	require.Equal(t, float64(1), documentItem["version"])
	require.NotContains(t, string(documentsRaw), env.publishedKB)
	require.NotContains(t, string(documentsRaw), env.publishedDocID)

	readResult, readRaw, readError := acceptanceCallV2(t, v2, "read_document", map[string]any{
		"id": publishedDocHandle,
	})
	require.False(t, readError, string(readRaw))
	require.Equal(t, "ok", readResult.Status, string(readRaw))
	readItem := acceptanceItems(t, readResult)[0]
	require.Equal(t, "共享制度正文。", readItem["text"])
	require.Equal(t, "共享制度", readItem["title"])
	require.Equal(t, float64(1), readItem["version"])
	require.Equal(t, true, readItem["can_read_context"])
	require.NotContains(t, string(readRaw), env.publishedKB)
	require.NotContains(t, string(readRaw), env.publishedDocID)
	require.NotContains(t, string(readRaw), publishedChunk.ID)

	for _, tc := range []struct {
		name string
		tool string
		args map[string]any
	}{
		{name: "list_documents raw kb", tool: "list_documents", args: map[string]any{"kb_id": env.publishedKB}},
		{name: "search raw kb", tool: "search_knowledge", args: map[string]any{"query": "制度", "mode": "literal", "kb_ids": []string{env.personalKB}}},
		{name: "search raw document", tool: "search_knowledge", args: map[string]any{"query": "制度", "mode": "literal", "document_ids": []string{env.personalDocID}}},
		{name: "read raw document", tool: "read_document", args: map[string]any{"id": env.publishedDocID}},
		{name: "read raw chunk", tool: "read_document", args: map[string]any{"id": publishedChunk.ID}},
	} {
		result, raw := acceptanceRequireV2Status(t, v2, tc.tool, tc.args, "resource_unavailable")
		require.Empty(t, result.Items, "%s: %s", tc.name, string(raw))
	}

	_, legacy := env.connectLegacyClient(
		t,
		"旧只读",
		[]string{env.personalKB},
		[]string{"list_documents", "grep_chunks", "read_document"},
	)
	legacyTools := acceptanceListTools(t, legacy)
	require.ElementsMatch(t, []string{
		"list_knowledge_bases", "list_documents", "grep_chunks", "read_document",
	}, acceptanceToolNames(legacyTools))
	legacyDocuments, _ := acceptanceLegacyData(t, legacy, "list_documents", map[string]any{"page": 1})
	require.Len(t, legacyDocuments, 1)
	require.Equal(t, env.personalDocID, legacyDocuments[0]["document_id"])
	legacyGrep, _ := acceptanceLegacyData(t, legacy, "grep_chunks", map[string]any{
		"query": "个人制度", "page": 1,
	})
	require.Len(t, legacyGrep, 1)
	require.Equal(t, personalChunk.ID, legacyGrep[0]["chunk_id"])
	legacyRead, _ := acceptanceLegacyData(t, legacy, "read_document", map[string]any{
		"document_id": env.personalDocID, "page": 1,
	})
	require.Len(t, legacyRead, 1)
	require.Equal(t, "个人制度正文。", legacyRead[0]["text"])

	acceptanceRequireToolDenied(t, legacy, "search_knowledge", map[string]any{
		"query": "制度", "mode": "literal",
	})
	acceptanceRequireToolDenied(t, legacy, "add_document", map[string]any{
		"title": "不应创建", "content": "不应写入。",
	})
	require.Empty(t, queryConnectorDrafts(t, env.db))
	acceptanceRequireToolDenied(t, v2, "grep_chunks", map[string]any{"query": "制度", "page": 1})
	acceptanceRequireV2Status(t, v2, "read_document", map[string]any{
		"document_id": env.publishedDocID, "page": 1,
	}, "invalid_argument")

	acceptanceRequireAbsentTools(t, legacyTools, acceptanceForbiddenTools()...)
	for _, tc := range []struct {
		name   string
		client *mcpclient.Client
	}{
		{name: "v2", client: v2},
		{name: "legacy", client: legacy},
	} {
		for _, forbidden := range acceptanceForbiddenTools() {
			acceptanceRequireToolDenied(t, tc.client, forbidden, map[string]any{})
		}
	}
}

func TestMCPAcceptanceVersionBindingRevocationAndMidReadRevoke(t *testing.T) {
	env := newAcceptanceToolsEnv(t)
	conn, c := env.connectV2Client(t, "版本撤销", []GrantPolicy{{
		KBID:    env.personalKB,
		Actions: []string{"list_documents", "search_knowledge", "read_document"},
		Modes:   []string{"keyword"},
	}})
	kbHandle := acceptanceLibraryHandle(t, c, "个人资料")

	firstSearch, firstSearchRaw, firstSearchError := acceptanceCallV2(t, c, "search_knowledge", map[string]any{
		"query": "制度", "mode": "keyword", "kb_ids": []string{kbHandle},
	})
	require.False(t, firstSearchError, string(firstSearchRaw))
	require.Equal(t, "ok", firstSearch.Status, string(firstSearchRaw))
	firstItem := acceptanceItems(t, firstSearch)[0]
	oldDocHandle := acceptanceString(t, firstItem, "document_id")
	oldChunkHandle := acceptanceString(t, firstItem, "chunk_id")
	require.Equal(t, "个人制度", firstItem["title"])
	require.Equal(t, float64(1), firstItem["version"])
	require.NotContains(t, string(firstSearchRaw), env.personalKB)
	require.NotContains(t, string(firstSearchRaw), env.personalDocID)

	firstRead, firstReadRaw, firstReadError := acceptanceCallV2(t, c, "read_document", map[string]any{
		"id": oldDocHandle,
	})
	require.False(t, firstReadError, string(firstReadRaw))
	require.Equal(t, "ok", firstRead.Status, string(firstReadRaw))
	require.Equal(t, float64(1), acceptanceItems(t, firstRead)[0]["version"])

	require.NoError(t, env.db.Exec(
		"UPDATE knowledges SET document_revision=? WHERE id=?",
		2, env.personalDocID,
	).Error)
	for _, staleHandle := range []string{oldDocHandle, oldChunkHandle} {
		result, raw := acceptanceRequireV2Status(t, c, "read_document", map[string]any{
			"id": staleHandle, "context": 1,
		}, "resource_unavailable")
		require.Empty(t, result.Items, string(raw))
	}

	secondSearch, secondSearchRaw, secondSearchError := acceptanceCallV2(t, c, "search_knowledge", map[string]any{
		"query": "制度", "mode": "keyword", "kb_ids": []string{kbHandle},
	})
	require.False(t, secondSearchError, string(secondSearchRaw))
	require.Equal(t, "ok", secondSearch.Status, string(secondSearchRaw))
	secondItem := acceptanceItems(t, secondSearch)[0]
	freshDocHandle := acceptanceString(t, secondItem, "document_id")
	freshChunkHandle := acceptanceString(t, secondItem, "chunk_id")
	require.Equal(t, float64(2), secondItem["version"])
	require.NotEqual(t, oldDocHandle, freshDocHandle)
	require.NotEqual(t, oldChunkHandle, freshChunkHandle)

	freshRead, freshReadRaw, freshReadError := acceptanceCallV2(t, c, "read_document", map[string]any{
		"id": freshDocHandle,
	})
	require.False(t, freshReadError, string(freshReadRaw))
	require.Equal(t, "ok", freshRead.Status, string(freshReadRaw))
	require.Equal(t, float64(2), acceptanceItems(t, freshRead)[0]["version"])

	var failedBefore int64
	require.NoError(t, env.db.Model(&connectorToolEventRow{}).
		Where("connection_id=? AND action=? AND outcome=?",
			conn.ID, "read_document", ToolOutcomeResourceUnavailable).
		Count(&failedBefore).Error)
	revokeResult := make(chan error, 1)
	env.chunks.setListHook(func() {
		revokeResult <- env.store.disconnect(context.Background(), env.owner, conn.ID)
	})
	midRead, midReadRaw, midReadError := acceptanceCallV2(t, c, "read_document", map[string]any{
		"id": freshChunkHandle, "context": 1,
	})
	require.True(t, midReadError, string(midReadRaw))
	require.Equal(t, "resource_unavailable", midRead.Status, string(midReadRaw))
	select {
	case err := <-revokeResult:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "read did not reach the synthetic chunk backend")
	}
	var failedAfter int64
	require.NoError(t, env.db.Model(&connectorToolEventRow{}).
		Where("connection_id=? AND action=? AND outcome=?",
			conn.ID, "read_document", ToolOutcomeResourceUnavailable).
		Count(&failedAfter).Error)
	require.Equal(t, failedBefore+1, failedAfter)

	afterResult, afterError := acceptanceTryCall(c, "list_knowledge_bases", map[string]any{})
	if afterError == nil {
		require.NotNil(t, afterResult)
		require.True(t, afterResult.IsError)
	}
}

func TestMCPAcceptanceDefaultReadOnlyAndExplicitV2DraftGrant(t *testing.T) {
	env := newAcceptanceToolsEnv(t)
	_, readOnly := env.connectV2Client(t, "默认只读", []GrantPolicy{{
		KBID:    env.personalKB,
		Actions: []string{"list_documents", "read_document"},
		Modes:   []string{},
	}})
	readTools := acceptanceListTools(t, readOnly)
	require.ElementsMatch(t, []string{
		"list_knowledge_bases", "list_documents", "read_document",
	}, acceptanceToolNames(readTools))
	acceptanceRequireAbsentTools(t, readTools, acceptanceForbiddenTools()...)
	readKBHandle := acceptanceLibraryHandle(t, readOnly, "个人资料")
	acceptanceRequireV2Status(t, readOnly, "add_document", map[string]any{
		"kb_id": readKBHandle, "title": "不应创建", "content": "不应写入。",
	}, "resource_unavailable")
	require.Empty(t, queryConnectorDrafts(t, env.db))

	_, writer := env.connectV2Client(t, "另授写入", []GrantPolicy{{
		KBID:    env.personalKB,
		Actions: []string{"list_documents", "add_document", "update_document"},
		Modes:   []string{},
	}})
	writeTools := acceptanceListTools(t, writer)
	require.ElementsMatch(t, []string{
		"list_knowledge_bases", "list_documents", "add_document", "update_document",
	}, acceptanceToolNames(writeTools))
	acceptanceRequireAbsentTools(t, writeTools, append(acceptanceForbiddenTools(), "delete_document")...)
	writeKBHandle := acceptanceLibraryHandle(t, writer, "个人资料")
	acceptanceRequireV2Status(t, writer, "add_document", map[string]any{
		"kb_id": env.personalKB, "title": "不应创建", "content": "不应写入。",
	}, "resource_unavailable")
	require.Empty(t, queryConnectorDrafts(t, env.db))

	added, addedRaw, addedError := acceptanceCallV2(t, writer, "add_document", map[string]any{
		"kb_id": writeKBHandle, "title": "验收草稿", "content": "验收草稿正文。",
	})
	require.False(t, addedError, string(addedRaw))
	require.Equal(t, "ok", added.Status, string(addedRaw))
	addedItem := acceptanceItems(t, added)[0]
	draftHandle := acceptanceString(t, addedItem, "document_id")
	require.True(t, strings.HasPrefix(draftHandle, draftHandlePrefix))
	require.Equal(t, float64(1), addedItem["revision"])
	require.Equal(t, "draft", addedItem["status"])
	drafts := queryConnectorDrafts(t, env.db)
	require.Len(t, drafts, 1)
	require.NotContains(t, string(addedRaw), drafts[0].ID)
	require.NotContains(t, string(addedRaw), env.personalKB)

	updated, updatedRaw, updatedError := acceptanceCallV2(t, writer, "update_document", map[string]any{
		"document_id": draftHandle, "expected_revision": 1,
		"title": "验收草稿更新", "content": "更新后的验收草稿正文。",
	})
	require.False(t, updatedError, string(updatedRaw))
	require.Equal(t, "ok", updated.Status, string(updatedRaw))
	updatedItem := acceptanceItems(t, updated)[0]
	updatedHandle := acceptanceString(t, updatedItem, "document_id")
	require.True(t, strings.HasPrefix(updatedHandle, draftHandlePrefix))
	require.NotEqual(t, draftHandle, updatedHandle)
	require.Equal(t, float64(2), updatedItem["revision"])
	require.NotContains(t, string(updatedRaw), drafts[0].ID)
	require.NotContains(t, string(updatedRaw), env.personalKB)
}
