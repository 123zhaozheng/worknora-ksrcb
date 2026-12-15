package bankconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type connectorV2ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type connectorV2WireResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type connectorV2CallOutput struct {
	Result    bankspace.ToolResult
	IsError   bool
	Raw       []byte
	RequestID string
}

func connectorV2RPC(
	t *testing.T,
	handler http.Handler,
	id, token, method string,
	params any,
) ([]byte, string, int) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      17,
		"method":  method,
		"params":  params,
	})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/bank-mcp/"+id, bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json,text/event-stream")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response.Body.Bytes(), response.Header().Get("X-Connector-Request-ID"), response.Code
}

func connectorV2Discover(
	t *testing.T,
	handler http.Handler,
	id, token string,
) ([]connectorV2ToolSpec, []byte, string) {
	t.Helper()
	body, requestID, status := connectorV2RPC(t, handler, id, token, "tools/list", nil)
	require.Equal(t, http.StatusOK, status, string(body))
	var envelope connectorV2WireResponse
	require.NoError(t, json.Unmarshal(body, &envelope))
	require.Nil(t, envelope.Error)
	var result struct {
		Tools []connectorV2ToolSpec `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(envelope.Result, &result))
	return result.Tools, body, requestID
}

func connectorV2Call(
	t *testing.T,
	handler http.Handler,
	id, token, name string,
	input any,
) connectorV2CallOutput {
	t.Helper()
	body, requestID, status := connectorV2RPC(t, handler, id, token, "tools/call", map[string]any{
		"name": name, "arguments": input,
	})
	require.Equal(t, http.StatusOK, status, string(body))
	var envelope connectorV2WireResponse
	require.NoError(t, json.Unmarshal(body, &envelope))
	require.Nil(t, envelope.Error)
	var result struct {
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		Content           []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	require.NoError(t, json.Unmarshal(envelope.Result, &result))
	raw := result.StructuredContent
	if len(raw) == 0 && len(result.Content) > 0 {
		raw = []byte(result.Content[0].Text)
	}
	var decoded bankspace.ToolResult
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, ConnectorSchemaVersionV2, decoded.SchemaVersion)
	return connectorV2CallOutput{
		Result: decoded, IsError: result.IsError, Raw: raw, RequestID: requestID,
	}
}

func connectorV2ToolMap(tools []connectorV2ToolSpec) map[string]connectorV2ToolSpec {
	out := make(map[string]connectorV2ToolSpec, len(tools))
	for _, tool := range tools {
		out[tool.Name] = tool
	}
	return out
}

func connectorV2ToolNames(tools []connectorV2ToolSpec) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		out = append(out, tool.Name)
	}
	return out
}

func connectorV2LibraryHandle(
	t *testing.T,
	handler http.Handler,
	connID, token, libraryName string,
) string {
	t.Helper()
	call := connectorV2Call(t, handler, connID, token, "list_knowledge_bases", map[string]any{})
	require.Equal(t, "ok", call.Result.Status, string(call.Raw))
	require.False(t, call.IsError)
	for _, raw := range call.Result.Items {
		item, ok := raw.(map[string]any)
		require.True(t, ok)
		if item["name"] == libraryName {
			handle, ok := item["kb_id"].(string)
			require.True(t, ok)
			return handle
		}
	}
	require.FailNow(t, "library handle not found", libraryName)
	return ""
}

func TestV2MCPToolsListUsesLiveGrantSchemaAndKeepsLegacyClients(t *testing.T) {
	env := newConnectorV2Fixture(t)
	ctx := connectorV2WebContext(env.owner)
	full, token, err := env.store.connectV2(ctx, env.owner, "v2 完整客户端", []GrantPolicy{
		{
			KBID:        env.personalKB,
			Actions:     []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"},
			Modes:       []string{"hybrid", "semantic", "keyword", "literal"},
			AllowRerank: true,
		},
		{
			KBID:        env.publishedKB,
			Actions:     []string{"list_documents", "search_knowledge", "read_document"},
			Modes:       []string{"keyword"},
			AllowRerank: false,
		},
	})
	require.NoError(t, err)
	router := gin.New()
	env.store.RegisterPublic(router, nil)

	tools, _, listRequestID := connectorV2Discover(t, router, full.ID, token)
	require.ElementsMatch(t, []string{
		"list_knowledge_bases", "list_documents", "search_knowledge", "read_document",
		"add_document", "update_document",
	}, connectorV2ToolNames(tools))
	byName := connectorV2ToolMap(tools)
	for name, tool := range byName {
		require.Equal(t, "object", tool.InputSchema["type"], name)
		require.Equal(t, false, tool.InputSchema["additionalProperties"], name)
	}
	listProps := byName["list_knowledge_bases"].InputSchema["properties"].(map[string]any)
	require.NotContains(t, listProps, "space")
	searchProps := byName["search_knowledge"].InputSchema["properties"].(map[string]any)
	modeProp := searchProps["mode"].(map[string]any)
	require.ElementsMatch(t, []string{"hybrid", "semantic", "keyword", "literal"}, modeProp["enum"])
	require.Equal(t, float64(10), searchProps["kb_ids"].(map[string]any)["maxItems"])
	require.Equal(t, float64(20), searchProps["document_ids"].(map[string]any)["maxItems"])
	require.Equal(t, float64(200), searchProps["query"].(map[string]any)["maxLength"])
	readTool := byName["read_document"]
	require.Contains(t, readTool.InputSchema["required"], "id")
	require.Contains(t, readTool.InputSchema["properties"], "cursor")
	addSchema := byName["add_document"].InputSchema
	require.ElementsMatch(t, []string{"kb_id", "title", "content"}, addSchema["required"])
	updateSchema := byName["update_document"].InputSchema
	require.ElementsMatch(t, []string{"document_id", "expected_revision", "title", "content"}, updateSchema["required"])

	events, err := ConnectorToolEvents(env.db, listRequestID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, "tools/list", events[0].Action)
	require.Equal(t, ToolOutcomeOK, events[0].Outcome)
	require.Equal(t, full.ID, events[0].ConnectionID)

	searchOnly, searchToken, err := env.store.connectV2(ctx, env.owner, "仅检索", []GrantPolicy{{
		KBID:        env.personalKB,
		Actions:     []string{"search_knowledge"},
		Modes:       []string{"literal"},
		AllowRerank: false,
	}})
	require.NoError(t, err)
	searchTools, _, _ := connectorV2Discover(t, router, searchOnly.ID, searchToken)
	require.ElementsMatch(t, []string{"list_knowledge_bases", "search_knowledge"}, connectorV2ToolNames(searchTools))
	listCall := connectorV2Call(t, router, searchOnly.ID, searchToken, "list_knowledge_bases", map[string]any{})
	require.Equal(t, "ok", listCall.Result.Status)
	require.Len(t, listCall.Result.Items, 1)
	item := listCall.Result.Items[0].(map[string]any)
	require.Equal(t, []any{"search_knowledge"}, item["allowed_actions"])
	require.Equal(t, []any{"literal"}, item["available_modes"])
	require.Equal(t, "excerpt", item["read_scope"])
	require.NotContains(t, string(listCall.Raw), env.personalKB)

	legacy, legacyToken, err := env.store.connect(
		ctx, env.owner, "旧客户端", []string{env.personalKB}, []string{"list_documents", "grep_chunks", "read_document"},
	)
	require.NoError(t, err)
	legacyTools, _, _ := connectorV2Discover(t, router, legacy.ID, legacyToken)
	legacyByName := connectorV2ToolMap(legacyTools)
	require.Contains(t, legacyByName, "grep_chunks")
	require.NotContains(t, legacyByName, "search_knowledge")
	legacyReadProps := legacyByName["read_document"].InputSchema["properties"].(map[string]any)
	require.Contains(t, legacyReadProps, "document_id")
	require.Contains(t, legacyReadProps, "page")
	require.NotContains(t, legacyReadProps, "id")
	require.Contains(t, byName["read_document"].InputSchema["properties"], "id")
	require.NotContains(t, byName["read_document"].InputSchema["properties"], "document_id")
}

func TestV2MCPRevocationRecheckAndFailureAudit(t *testing.T) {
	env := newConnectorV2Fixture(t)
	ctx := connectorV2WebContext(env.owner)
	conn, token, err := env.store.connectV2(ctx, env.owner, "撤销客户端", []GrantPolicy{
		{
			KBID:    env.personalKB,
			Actions: []string{"list_documents", "search_knowledge", "read_document"},
			Modes:   []string{"keyword"},
		},
		{
			KBID:    env.publishedKB,
			Actions: []string{"list_documents", "read_document"},
			Modes:   []string{},
		},
	})
	require.NoError(t, err)
	router := gin.New()
	env.store.RegisterPublic(router, nil)

	listed := connectorV2Call(t, router, conn.ID, token, "list_knowledge_bases", map[string]any{})
	require.Equal(t, "ok", listed.Result.Status)
	require.Len(t, listed.Result.Items, 2)
	for _, raw := range listed.Result.Items {
		item := raw.(map[string]any)
		require.True(t, strings.HasPrefix(item["kb_id"].(string), "th_"))
		require.Contains(t, item, "allowed_actions")
		require.Contains(t, item, "available_modes")
	}
	require.NotContains(t, string(listed.Raw), env.personalKB)
	require.NotContains(t, string(listed.Raw), env.publishedKB)

	invalid := connectorV2Call(t, router, conn.ID, token, "read_document", map[string]any{})
	require.Equal(t, "invalid_argument", invalid.Result.Status)
	require.True(t, invalid.IsError)
	failedEvents, err := ConnectorToolEvents(env.db, invalid.RequestID)
	require.NoError(t, err)
	require.Len(t, failedEvents, 1)
	require.Equal(t, ToolOutcomeInvalidArgument, failedEvents[0].Outcome)
	var legacyEvent struct {
		Action string `gorm:"column:action"`
	}
	require.NoError(t, env.db.Table("bank_connector_events").
		Select("action").Where("grant_id=? AND action=?", conn.ID, "failed:read_document").Take(&legacyEvent).Error)
	require.Equal(t, "failed:read_document", legacyEvent.Action)

	search := connectorV2Call(t, router, conn.ID, token, "search_knowledge", map[string]any{
		"query": "制度", "mode": "keyword",
	})
	require.Equal(t, "dependency_unavailable", search.Result.Status)
	require.True(t, search.IsError)
	searchEvents, err := ConnectorToolEvents(env.db, search.RequestID)
	require.NoError(t, err)
	require.Len(t, searchEvents, 1)
	require.Equal(t, "search_knowledge", searchEvents[0].Action)
	require.Equal(t, ToolOutcomeDependencyUnavailable, searchEvents[0].Outcome)

	bindingValue := binding{
		credential: credential{id: conn.ID, digest: hash(token)},
		secret:     token,
	}
	runtime, _, err := env.store.prepareV2Runtime(context.Background(), bindingValue)
	require.NoError(t, err)
	before := runtime.session.Run(runtime.connectorCtx, "list_knowledge_bases", "{}")
	require.Equal(t, "ok", before.Status)
	require.NoError(t, runtime.session.Verify(runtime.connectorCtx))

	require.NoError(t, env.store.disconnect(ctx, env.owner, conn.ID))
	require.Error(t, runtime.session.Verify(runtime.connectorCtx))
	after := runtime.session.Run(runtime.connectorCtx, "list_knowledge_bases", "{}")
	require.Equal(t, "resource_unavailable", after.Status)

	body, _, status := connectorV2RPC(t, router, conn.ID, token, "tools/list", nil)
	require.Equal(t, http.StatusUnauthorized, status, string(body))
}

func TestV2MCPDraftHandlesStrictRevisionAndWriteAudit(t *testing.T) {
	env := newConnectorV2Fixture(t)
	ctx := connectorV2WebContext(env.owner)
	conn, token, err := env.store.connectV2(ctx, env.owner, "草稿客户端", []GrantPolicy{{
		KBID:        env.personalKB,
		Actions:     []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"},
		Modes:       []string{"keyword"},
		AllowRerank: false,
	}})
	require.NoError(t, err)
	router := gin.New()
	env.store.RegisterPublic(router, nil)
	kbHandle := connectorV2LibraryHandle(t, router, conn.ID, token, "个人资料")

	duplicateRead := connectorV2Call(t, router, conn.ID, token, "list_documents",
		json.RawMessage(`{"kb_id":"`+kbHandle+`","kb_id":"`+kbHandle+`"}`))
	require.Equal(t, "invalid_argument", duplicateRead.Result.Status)
	require.True(t, duplicateRead.IsError)
	duplicateWrite := connectorV2Call(t, router, conn.ID, token, "add_document",
		json.RawMessage(`{"kb_id":"`+kbHandle+`","kb_id":"`+kbHandle+`","title":"重复","content":"不应写入"}`))
	require.Equal(t, "invalid_argument", duplicateWrite.Result.Status)
	require.True(t, duplicateWrite.IsError)

	added := connectorV2Call(t, router, conn.ID, token, "add_document", map[string]any{
		"kb_id": kbHandle, "title": "合成草稿", "content": "# 标题\n\n合法正文。",
	})
	require.Equal(t, "ok", added.Result.Status, string(added.Raw))
	require.False(t, added.IsError)
	require.Len(t, added.Result.Items, 1)
	addedItem := added.Result.Items[0].(map[string]any)
	handleOne, ok := addedItem["document_id"].(string)
	require.True(t, ok)
	require.True(t, strings.HasPrefix(handleOne, draftHandlePrefix))
	require.Equal(t, float64(1), addedItem["revision"])
	require.Equal(t, "draft", addedItem["status"])
	require.NotContains(t, string(added.Raw), env.personalKB)

	var drafts []types.Knowledge
	require.NoError(t, env.db.Where("channel=? AND parse_status=?", "bank_connector", "draft").Find(&drafts).Error)
	require.Len(t, drafts, 1)
	rawDocumentID := drafts[0].ID
	require.NotEqual(t, rawDocumentID, handleOne)

	addEvents, err := ConnectorToolEvents(env.db, added.RequestID)
	require.NoError(t, err)
	require.Len(t, addEvents, 1)
	require.Equal(t, "add_document", addEvents[0].Action)
	require.Equal(t, ToolOutcomeOK, addEvents[0].Outcome)
	require.NotContains(t, string(addEvents[0].Detail), handleOne)
	require.NotContains(t, string(addEvents[0].Detail), "合成草稿")

	rawReference := connectorV2Call(t, router, conn.ID, token, "update_document", map[string]any{
		"document_id": rawDocumentID, "expected_revision": 1, "title": "不应写入", "content": "不应写入",
	})
	require.Equal(t, "resource_unavailable", rawReference.Result.Status)
	require.True(t, rawReference.IsError)

	wrongRevision := connectorV2Call(t, router, conn.ID, token, "update_document", map[string]any{
		"document_id": handleOne, "expected_revision": 2, "title": "版本不符", "content": "不应写入",
	})
	require.Equal(t, "invalid_argument", wrongRevision.Result.Status)
	require.True(t, wrongRevision.IsError)

	updated := connectorV2Call(t, router, conn.ID, token, "update_document", map[string]any{
		"document_id": handleOne, "expected_revision": 1, "title": "更新草稿", "content": "更新后的合法正文。",
	})
	require.Equal(t, "ok", updated.Result.Status, string(updated.Raw))
	updatedItem := updated.Result.Items[0].(map[string]any)
	handleTwo := updatedItem["document_id"].(string)
	require.NotEqual(t, handleOne, handleTwo)
	require.True(t, strings.HasPrefix(handleTwo, draftHandlePrefix))
	require.Equal(t, float64(2), updatedItem["revision"])

	drafts = nil
	require.NoError(t, env.db.Where("id=?", rawDocumentID).Find(&drafts).Error)
	require.Len(t, drafts, 1)
	require.Equal(t, "更新草稿", drafts[0].Title)
	metadata := drafts[0].GetMetadata()
	require.Equal(t, "2", metadata["version"])
	require.Equal(t, "draft", metadata["status"])

	reused := connectorV2Call(t, router, conn.ID, token, "update_document", map[string]any{
		"document_id": handleOne, "expected_revision": 1, "title": "重放", "content": "不应写入",
	})
	require.Equal(t, "resource_unavailable", reused.Result.Status)
	require.True(t, reused.IsError)

	require.NoError(t, env.db.Exec(`INSERT INTO bank_kb_grants
		(id,kb_id,owner_tenant_id,subject_type,subject_id,level,watermark,reshare,category,created_by,created_at)
		VALUES(?,?,?,'user',?,'read',FALSE,FALSE,'',?,CURRENT_TIMESTAMP)`,
		uuid.NewString(), env.personalKB, env.owner.tenant, uuid.NewString(), env.owner.user,
	).Error)
	afterShare := connectorV2Call(t, router, conn.ID, token, "update_document", map[string]any{
		"document_id": handleTwo, "expected_revision": 2, "title": "共享后写入", "content": "不应写入",
	})
	require.Equal(t, "resource_unavailable", afterShare.Result.Status)
	require.True(t, afterShare.IsError)
	drafts = nil
	require.NoError(t, env.db.Where("id=?", rawDocumentID).Find(&drafts).Error)
	require.Equal(t, "更新草稿", drafts[0].Title)
	require.Equal(t, "2", drafts[0].GetMetadata()["version"])
}

func TestV2IndependentConnectionsAndAuditRollback(t *testing.T) {
	env := newConnectorV2Fixture(t)
	ctx := connectorV2WebContext(env.owner)
	policy := []GrantPolicy{{
		KBID:    env.personalKB,
		Actions: []string{"list_documents", "add_document", "update_document"},
		Modes:   []string{},
	}}
	first, firstToken, err := env.store.connectV2(ctx, env.owner, "客户端一", policy)
	require.NoError(t, err)
	second, secondToken, err := env.store.connectV2(ctx, env.owner, "客户端二", policy)
	require.NoError(t, err)
	router := gin.New()
	env.store.RegisterPublic(router, nil)

	firstHandle := connectorV2LibraryHandle(t, router, first.ID, firstToken, "个人资料")
	secondHandle := connectorV2LibraryHandle(t, router, second.ID, secondToken, "个人资料")
	addedOne := connectorV2Call(t, router, first.ID, firstToken, "add_document", map[string]any{
		"kb_id": firstHandle, "title": "客户端一草稿", "content": "客户端一正文。",
	})
	require.Equal(t, "ok", addedOne.Result.Status)
	draftHandleOne := addedOne.Result.Items[0].(map[string]any)["document_id"].(string)
	addedTwo := connectorV2Call(t, router, second.ID, secondToken, "add_document", map[string]any{
		"kb_id": secondHandle, "title": "客户端二草稿", "content": "客户端二正文。",
	})
	require.Equal(t, "ok", addedTwo.Result.Status)
	draftHandleTwo := addedTwo.Result.Items[0].(map[string]any)["document_id"].(string)

	cross := connectorV2Call(t, router, second.ID, secondToken, "update_document", map[string]any{
		"document_id": draftHandleOne, "expected_revision": 1, "title": "越界", "content": "不应写入",
	})
	require.Equal(t, "resource_unavailable", cross.Result.Status)
	require.True(t, cross.IsError)

	require.NoError(t, env.store.disconnect(ctx, env.owner, first.ID))
	stillAvailable := connectorV2Call(t, router, second.ID, secondToken, "update_document", map[string]any{
		"document_id": draftHandleTwo, "expected_revision": 1, "title": "客户端二更新", "content": "更新正文。",
	})
	require.Equal(t, "ok", stillAvailable.Result.Status)
	reconnected, reconnectToken, err := env.store.connectV2(ctx, env.owner, "客户端三重连", policy)
	require.NoError(t, err)
	reconnectKBLibrary := connectorV2LibraryHandle(t, router, reconnected.ID, reconnectToken, "个人资料")
	reconnectedDraft := connectorV2Call(t, router, reconnected.ID, reconnectToken, "add_document", map[string]any{
		"kb_id": reconnectKBLibrary, "title": "重连草稿", "content": "重连正文。",
	})
	require.Equal(t, "ok", reconnectedDraft.Result.Status)

	// A successful write must roll back if its success audit cannot commit.
	require.NoError(t, env.db.Exec("DROP TABLE bank_connector_events").Error)
	before := len(queryConnectorDrafts(t, env.db))
	auditFail := connectorV2Call(t, router, second.ID, secondToken, "add_document", map[string]any{
		"kb_id": secondHandle, "title": "无审计草稿", "content": "不应落库。",
	})
	require.Equal(t, "dependency_unavailable", auditFail.Result.Status)
	require.True(t, auditFail.IsError)
	require.Len(t, queryConnectorDrafts(t, env.db), before)
}

func queryConnectorDrafts(t *testing.T, db *gorm.DB) []types.Knowledge {
	t.Helper()
	var drafts []types.Knowledge
	require.NoError(t, db.Where("channel=? AND parse_status=?", "bank_connector", "draft").Find(&drafts).Error)
	return drafts
}

func TestV2DraftHandleBindsConnectionGrantAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	secret := "bkg_" + strings.Repeat("a", 64)
	connectionID, grantID, kbID, documentID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	handle, err := issueDraftHandle(secret, connectionID, grantID, kbID, documentID, 3, now.Add(draftHandleTTL))
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(handle, draftHandlePrefix))

	parsed, ok := parseDraftHandle(secret, connectionID, handle, now)
	require.True(t, ok)
	require.Equal(t, grantID, parsed.GrantID)
	require.Equal(t, documentID, parsed.DocumentID)
	require.Equal(t, 3, parsed.Revision)

	_, ok = parseDraftHandle(secret, uuid.NewString(), handle, now)
	require.False(t, ok)
	_, ok = parseDraftHandle("bkg_"+strings.Repeat("b", 64), connectionID, handle, now)
	require.False(t, ok)
	_, ok = parseDraftHandle(secret, connectionID, handle+"x", now)
	require.False(t, ok)
	_, ok = parseDraftHandle(secret, connectionID, handle, now.Add(draftHandleTTL))
	require.False(t, ok)
}
