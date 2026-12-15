package bankspace

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestToolCatalogProjectionPagingAndLiveRecheck(t *testing.T) {
	f := newToolFixture(t)
	owner := f.user("catalog", false)
	kb := f.kb(owner, "制度库")
	other := f.kb(owner, "个人附件")
	setToolScopedEngines(t, f, owner.TenantID, types.SQLiteRetrieverEngineType)
	doc, _ := addToolDocument(t, f, kb, owner.TenantID, types.ChunkTypeText)
	second, _ := addToolDocument(t, f, kb, owner.TenantID, types.ChunkTypeText)
	pending := addPendingToolDocument(t, f, kb, owner.TenantID)
	docs := &toolSearchTestDocumentService{}
	for _, id := range []string{pending, doc, second} {
		docs.docs = append(docs.docs, &types.Knowledge{ID: id, KnowledgeBaseID: kb, TenantID: owner.TenantID})
	}
	f.svc.search = &searchServices{documents: docs}
	ctx, _, _, session := readDocumentTestSession(t, f, owner, nil)
	tools, err := session.Definitions(ctx)
	require.NoError(t, err)
	require.Len(t, tools, 4)
	first := session.Run(ctx, listKnowledgeBases, `{"keyword":"制度"}`)
	require.Equal(t, "ok", first.Status)
	require.Len(t, first.Items, 1)
	body, err := json.Marshal(first)
	require.NoError(t, err)
	require.NotContains(t, string(body), kb)
	require.NotContains(t, string(body), other)
	handle := first.Items[0].(libraryItem).KBID
	page := session.Run(ctx, ToolActionListDocuments, fmt.Sprintf(`{"kb_id":%q,"limit":1}`, handle))
	require.Equal(t, "ok", page.Status)
	require.Len(t, page.Items, 1)
	require.True(t, page.HasMore)
	require.NotEmpty(t, page.NextCursor)
	name := page.Items[0].(map[string]any)["document_id"].(string)
	require.NotEqual(t, doc, name)
	next := session.Run(ctx, ToolActionListDocuments, fmt.Sprintf(`{"kb_id":%q,"limit":1,"cursor":%q}`, handle, page.NextCursor))
	require.Equal(t, "ok", next.Status)
	require.Len(t, next.Items, 1)
	require.False(t, next.HasMore)
	require.NotEqual(t, name, next.Items[0].(map[string]any)["document_id"])
	require.Equal(t, "resource_unavailable", session.Run(ctx, ToolActionListDocuments, fmt.Sprintf(`{"kb_id":%q,"keyword":"换词","cursor":%q}`, handle, page.NextCursor)).Status)
	require.NoError(t, session.Verify(ctx))
	require.NoError(t, f.db.Exec("UPDATE knowledges SET enable_status='disabled' WHERE id=?", doc).Error)
	require.Error(t, session.Verify(ctx))
}

func TestToolCatalogStrictInputsAndEmptyScope(t *testing.T) {
	f := newToolFixture(t)
	actor := f.user("empty", false)
	ctx, _, _, session := readDocumentTestSession(t, f, actor, nil)
	tools, err := session.Definitions(ctx)
	require.NoError(t, err)
	require.Len(t, tools, 1)
	require.Equal(t, listKnowledgeBases, tools[0].Function.Name)
	require.Equal(t, "empty", session.Run(ctx, listKnowledgeBases, "{}").Status)
	for _, raw := range []string{`{}`, `null`, `{"query":"一","query":"二"}`, `{"Query":"一"}`, `{"query":"一","mode":"vector"}`, `{"query":"一","limit":0}`, `{"query":"一","kb_ids":null}`, `{"query":"一","kb_ids":["x","x"]}`, `{"query":"一","tenant":1}`, `{"query":"一"}{}`, fmt.Sprintf(`{"query":%q}`, strings.Repeat("春", 201))} {
		require.Equal(t, "invalid_argument", session.Run(ctx, ToolActionSearchKnowledge, raw).Status, raw)
	}
	for _, raw := range []string{`{"query":"一","kb_ids":[]}`, `{"query":"一","document_ids":[]}`} {
		require.Equal(t, "empty", session.Run(ctx, ToolActionSearchKnowledge, raw).Status)
	}
	require.Equal(t, "resource_unavailable", session.Run(ctx, "data_analysis", "{}").Status)
	require.Equal(t, "resource_unavailable", session.Run(ctx, "get_original_file", "{}").Status)
}
