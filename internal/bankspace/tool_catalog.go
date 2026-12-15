package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const listKnowledgeBases = "list_knowledge_bases"

type listArguments struct {
	Space   string `json:"space"`
	KBID    string `json:"kb_id"`
	Keyword string `json:"keyword"`
	Cursor  string `json:"cursor"`
	Limit   int    `json:"limit"`
}
type searchArguments struct {
	Query       string   `json:"query"`
	Mode        string   `json:"mode"`
	KBIDs       []string `json:"kb_ids"`
	DocumentIDs []string `json:"document_ids"`
	Limit       int      `json:"limit"`
	Cursor      string   `json:"cursor"`
}
type readArguments struct {
	ID      string `json:"id"`
	Context *int   `json:"context"`
	Cursor  string `json:"cursor"`
	View    string `json:"view"`
}

type toolField map[string]any
type toolSpec struct {
	name, description string
	required          []string
	properties        map[string]toolField
}

func readToolSpecs(web bool) []toolSpec {
	text := func(limit int) toolField { return toolField{"type": "string", "maxLength": limit} }
	count := func(limit int) toolField { return toolField{"type": "integer", "minimum": 1, "maximum": limit} }
	ids := func(limit int) toolField {
		return toolField{"type": "array", "items": text(160), "maxItems": limit, "uniqueItems": true}
	}
	list := map[string]toolField{"keyword": text(80), "limit": count(20), "cursor": text(160)}
	if web {
		list["space"] = toolField{"type": "string", "enum": []string{"all", "personal", "department", "plaza"}}
	}
	return []toolSpec{
		{listKnowledgeBases, "每个问题先看本次库清单。已有首屏就从该页选库。按 allowed_actions 和 available_modes 选工具，必要时按库名缩小或翻页。", nil, list},
		{ToolActionListDocuments, "按标题或文件名确认材料和版本。标题只用于定位，回答事实须查正文。", []string{"kb_id"},
			map[string]toolField{"kb_id": text(160), "keyword": text(120), "cursor": text(160), "limit": count(30)}},
		{ToolActionSearchKnowledge, "写清主体和所求关系，优先 hybrid。改写概念用 semantic，专名编号用 keyword，原话与表号用 literal。比较题分材料补查，缺条件时补读邻块。", []string{"query"},
			map[string]toolField{"query": text(200), "mode": {"type": "string", "enum": toolModeOrder}, "kb_ids": ids(10), "document_ids": ids(20), "limit": count(10), "cursor": text(160)}},
		{ToolActionReadDocument, "id 传命中的 chunk_id 补读前后各一块，或传 document_id 从头阅读。核对否定、单位、表头、附注和跨段事实，按 next_cursor 续读。", []string{"id"},
			map[string]toolField{"id": text(160), "context": {"type": "integer", "minimum": 0, "maximum": 2}, "cursor": text(160), "view": {"type": "string", "enum": []string{"text"}}}},
	}
}

func (t *ToolSession) Definitions(ctx context.Context) ([]chat.Tool, error) {
	libs, err := t.libraries(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{listKnowledgeBases: true}
	for _, lib := range libs {
		for _, action := range lib.Capability.AllowedActions {
			allowed[action] = true
		}
	}
	var out []chat.Tool
	for _, spec := range readToolSpecs(t.scope.mode == toolScopeWeb) {
		if !allowed[spec.name] {
			continue
		}
		schema := map[string]any{"type": "object", "properties": spec.properties, "additionalProperties": false}
		if len(spec.required) > 0 {
			schema["required"] = spec.required
		}
		data, err := json.Marshal(schema)
		if err != nil {
			return nil, err
		}
		out = append(out, chat.Tool{Type: "function", Function: chat.FunctionDef{Name: spec.name, Description: spec.description, Parameters: data}})
	}
	return out, nil
}

// All four tools accept flat objects. Check exact field names, duplicate
// keys and nulls before decoding into the typed execution parameters.
func (spec toolSpec) decode(raw string, dst any) bool {
	if len(raw) > 16384 || !utf8.ValidString(raw) {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		field := spec.properties[key]
		if err != nil || !ok || field == nil || seen[key] {
			return false
		}
		seen[key] = true
		var value json.RawMessage
		if dec.Decode(&value) != nil || bytes.Equal(value, []byte("null")) {
			return false
		}
		switch field["type"] {
		case "string":
			var s string
			if json.Unmarshal(value, &s) != nil || strings.TrimSpace(s) == "" || strings.IndexFunc(s, unicode.IsControl) >= 0 {
				return false
			}
			if maxLength, ok := field["maxLength"].(int); ok && utf8.RuneCountInString(s) > maxLength {
				return false
			}
			if choices, ok := field["enum"].([]string); ok && !slices.Contains(choices, s) {
				return false
			}
		case "integer":
			var n int
			if json.Unmarshal(value, &n) != nil || n < field["minimum"].(int) || n > field["maximum"].(int) {
				return false
			}
		case "array":
			var ids []string
			if json.Unmarshal(value, &ids) != nil {
				return false
			}
			for i, id := range ids {
				if !validToolIdentifier(id, 160) || slices.Contains(ids[:i], id) {
					return false
				}
			}
		}
	}
	if _, err := dec.Token(); err != nil || dec.Decode(new(any)) != io.EOF {
		return false
	}
	for _, key := range spec.required {
		if !seen[key] {
			return false
		}
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (t *ToolSession) Run(ctx context.Context, name, raw string) ToolResult {
	if t.scope.mode == toolScopeConnector {
		bound, err := t.scope.WithContext(ctx)
		if err != nil {
			return toolFailure("resource_unavailable")
		}
		ctx = bound
	}
	ctx = context.WithValue(ctx, toolActionKey{}, name)
	ctx = types.WithReaderVisibility(ctx)
	for _, spec := range readToolSpecs(t.scope.mode == toolScopeWeb) {
		if name != spec.name {
			continue
		}
		result := t.dispatch(ctx, spec, raw)
		result.SchemaVersion = 2
		if result.Items == nil {
			result.Items = []any{}
		}
		if ctx.Err() != nil {
			return toolFailure("dependency_unavailable")
		}
		if len(result.Items) > 0 && name != listKnowledgeBases {
			if err := t.Verify(ctx); err != nil {
				return toolFailure("resource_unavailable")
			}
		}
		if data, err := json.Marshal(result); err != nil || len(data) > maxToolResponseBytes {
			return toolFailure("scope_too_large")
		}
		return result
	}
	return toolFailure("resource_unavailable")
}

func (t *ToolSession) dispatch(ctx context.Context, spec toolSpec, raw string) ToolResult {
	switch spec.name {
	case listKnowledgeBases, ToolActionListDocuments:
		var args listArguments
		if !spec.decode(raw, &args) {
			return toolFailure("invalid_argument")
		}
		if args.Limit == 0 {
			args.Limit = 10
		}
		if spec.name == listKnowledgeBases {
			return t.listLibraries(ctx, args)
		}
		return t.listDocuments(ctx, args)
	case ToolActionSearchKnowledge:
		var args searchArguments
		if !spec.decode(raw, &args) {
			return toolFailure("invalid_argument")
		}
		args.Query = strings.TrimSpace(args.Query)
		if args.Mode == ToolModeLiteral && utf8.RuneCountInString(args.Query) > 120 {
			return toolFailure("invalid_argument")
		}
		if len(args.KBIDs) > 10 || len(args.DocumentIDs) > 20 {
			return toolFailure("scope_too_large")
		}
		if args.KBIDs != nil && len(args.KBIDs) == 0 || args.DocumentIDs != nil && len(args.DocumentIDs) == 0 {
			return toolFailure("empty")
		}
		if args.Limit == 0 {
			args.Limit = 6
		}
		return t.searchKnowledge(ctx, args)
	case ToolActionReadDocument:
		var args readArguments
		if !spec.decode(raw, &args) {
			return toolFailure("invalid_argument")
		}
		return t.readDocument(ctx, args)
	}
	return toolFailure("resource_unavailable")
}

type libraryItem struct {
	KBID string `json:"kb_id"`
	Name string `json:"name"`
	Type string `json:"type"`
	LibraryCapability
}

func (t *ToolSession) listLibraries(ctx context.Context, a listArguments) ToolResult {
	page, err := t.scope.LibrariesPage(ctx, ToolLibraryQuery{Space: a.Space, Keyword: a.Keyword, Cursor: a.Cursor, Limit: a.Limit})
	if err != nil {
		if a.Cursor != "" || toolSearchProtectedError(err) {
			return toolFailure("resource_unavailable")
		}
		return toolFailure("dependency_unavailable")
	}
	if len(page.Items) == 0 {
		return toolFailure("empty")
	}
	specs := make([]ToolHandleBatchItem, len(page.Items))
	for i, lib := range page.Items {
		specs[i].Spec = ToolHandleSpec{Kind: ToolHandleLibrary, KBID: lib.KBID()}
	}
	handles, err := t.scope.IssueHandles(ctx, specs)
	if err != nil {
		return toolFailure("resource_unavailable")
	}
	items := make([]any, 0, len(page.Items))
	for i, lib := range page.Items {
		cap := lib.Capability
		if cap.Description != nil {
			desc := maskSensitiveText(*cap.Description)
			cap.Description = &desc
		}
		items = append(items, libraryItem{handles[i].Token, maskSensitiveText(cleanToolText(lib.Library.Name, 120)), lib.Library.Type, cap})
	}
	result := toolSuccess(items)
	result.HasMore, result.Truncated, result.NextCursor = page.HasMore, page.Truncated, page.NextCursor
	return result
}

type toolDocumentPage struct {
	Kind, KBID, Keyword, Version string
	Offset                       int
}

func (t *ToolSession) listDocuments(ctx context.Context, a listArguments) ToolResult {
	h, err := t.scope.ResolveHandle(ctx, a.KBID)
	if err != nil || h.Kind != ToolHandleLibrary {
		return toolFailure("resource_unavailable")
	}
	libs, err := t.libraries(ctx)
	if err != nil {
		return toolFailure("dependency_unavailable")
	}
	lib, ok := libs[h.KBID]
	if !ok || !lib.Capability.AllowsAction(ToolActionListDocuments) {
		return toolFailure("resource_unavailable")
	}
	s := t.scope.service
	if s.search == nil || s.search.documents == nil {
		return toolFailure("dependency_unavailable")
	}
	state := toolDocumentPage{Kind: ToolActionListDocuments, KBID: h.KBID, Keyword: strings.TrimSpace(a.Keyword), Version: a.KBID}
	if a.Cursor != "" {
		var saved toolDocumentPage
		if t.decodeCursor(ctx, a.Cursor, &saved) != nil || saved.Kind != state.Kind || saved.Keyword != state.Keyword || saved.Version != a.KBID || saved.KBID != h.KBID {
			return toolFailure("resource_unavailable")
		}
		state = saved
	}
	targets := []types.KnowledgeSearchScope{{TenantID: lib.Library.TenantID, KBID: h.KBID}}
	var sources []AnswerDocument
	var specs []ToolHandleBatchItem
	more, chars := true, 0
	// Page the native filename/title search, advancing only past consumed
	// rows. The public list can contain archived or not-yet-indexed records.
	for pages := 0; more && len(sources) < a.Limit && pages < 8; pages++ {
		rows, hasMore, _, err := s.search.documents.SearchKnowledgeForScopes(types.WithExecutionTenant(ctx, lib.Library.TenantID), targets, state.Keyword, state.Offset, 50, nil)
		if err != nil {
			return toolFailure("dependency_unavailable")
		}
		more = hasMore && len(rows) > 0
		for i, row := range rows {
			state.Offset++
			if row == nil || row.TenantID != lib.Library.TenantID || row.KnowledgeBaseID != lib.KBID() {
				continue
			}
			doc, err := t.document(ctx, lib, row.ID)
			if toolSearchProtectedError(err) || errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return toolFailure("dependency_unavailable")
			}
			source := toolSource(lib, doc)
			cost := utf8.RuneCountInString(source.Title) + utf8.RuneCountInString(source.Number) + utf8.RuneCountInString(source.Version)
			if chars+cost > 3000 {
				state.Offset--
				more = true
				break
			}
			chars += cost
			sources = append(sources, source)
			specs = append(specs, ToolHandleBatchItem{Spec: ToolHandleSpec{Kind: ToolHandleDocument, KBID: h.KBID, DocumentID: doc.ID, DocumentRevision: doc.DocumentRevision, Action: ToolActionListDocuments}})
			if len(sources) == a.Limit {
				more = more || i+1 < len(rows)
				break
			}
		}
		if chars > 2640 {
			break
		}
	}
	var items []any
	if len(specs) > 0 {
		handles, err := t.scope.IssueHandles(ctx, specs)
		if err != nil {
			return toolFailure("resource_unavailable")
		}
		t.mu.Lock()
		for i, src := range sources {
			item := map[string]any{"document_id": handles[i].Token, "title": src.Title, "readable": src.Readable}
			if lib.Library.Level.AtLeast(LevelRead) {
				item["version"] = src.Revision
				if src.Number != "" {
					item["number"] = src.Number
				}
			}
			t.titles[src.ID] = src
			items = append(items, item)
		}
		t.mu.Unlock()
	}
	result := toolSuccess(items)
	if more {
		token, err := t.cursor(ctx, state)
		if err != nil {
			return toolFailure("dependency_unavailable")
		}
		result.HasMore, result.NextCursor = true, token
		if len(items) == 0 {
			result.Status, result.Partial = "partial", true
		}
	}
	return result
}
