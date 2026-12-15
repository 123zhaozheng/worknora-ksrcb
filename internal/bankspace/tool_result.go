package bankspace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

const (
	maxEvidenceRunes     = 12000
	maxToolResponseBytes = 64 * 1024
)

var errToolBudget = errors.New("evidence budget exhausted")

// ToolSession belongs to a single HTTP request. Only the scope's bound
// connector handles can outlive it. Model tool calls may run concurrently.
type ToolSession struct {
	scope  *ToolScope
	chunks interfaces.ChunkService

	mu     sync.Mutex
	spans  []toolSpan
	runes  int
	titles map[string]AnswerDocument
}

func NewToolSession(scope *ToolScope, chunks interfaces.ChunkService) *ToolSession {
	return &ToolSession{scope: scope, chunks: chunks, titles: make(map[string]AnswerDocument)}
}

type ToolResult struct {
	SchemaVersion int              `json:"schema_version"`
	Status        string           `json:"status"`
	Items         []any            `json:"items"`
	Partial       bool             `json:"partial"`
	Truncated     bool             `json:"truncated"`
	HasMore       bool             `json:"has_more"`
	NextCursor    string           `json:"next_cursor,omitempty"`
	Modes         []ToolModeResult `json:"modes,omitempty"`
	Message       string           `json:"message,omitempty"`
	Diagnostics   []ToolDiagnostic `json:"-"`
}

type ToolModeResult struct {
	KBID           string `json:"kb_id"`
	ModeUsed       string `json:"mode_used"`
	Rerank         string `json:"rerank"`
	FallbackReason string `json:"fallback_reason,omitempty"`
	Degraded       bool   `json:"degraded"`
}

type ToolDiagnostic struct {
	KBID        string   `json:"kb_id"`
	DocumentID  string   `json:"document_id"`
	ChunkID     string   `json:"chunk_id"`
	Reason      string   `json:"reason"`
	Rank        int      `json:"rank"`
	Score       *float64 `json:"score"`
	RerankScore *float64 `json:"rerank_score"`
}

func toolFailure(status string) ToolResult {
	r := ToolResult{SchemaVersion: 2, Status: status, Items: []any{}}
	switch status {
	case "resource_unavailable":
		r.Message = "资源或权限已变化，请重新列库。"
	case "scope_too_large":
		r.Message = "请缩小范围，每次最多选择 10 个库和 20 篇文档。"
	case "mode_unavailable":
		r.Message = "请按各库的 available_modes 分组重新查询。"
	case "invalid_argument":
		r.Message = "请核对工具参数、类型、范围和句柄。"
	case "dependency_unavailable":
		r.Message = "本次查询受限，无法确认材料是否披露。"
	case "budget_exhausted":
		r.Message = "请用本轮已核准的证据收尾并说明未覆盖范围。"
	}
	return r
}

func toolSuccess(items []any) ToolResult {
	if len(items) == 0 {
		return toolFailure("empty")
	}
	return ToolResult{SchemaVersion: 2, Status: "ok", Items: items}
}

func (t *ToolSession) libraries(ctx context.Context) (map[string]ToolLibrary, error) {
	libraries, err := t.scope.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]ToolLibrary, len(libraries))
	for _, lib := range libraries {
		allowed[lib.KBID()] = lib
	}
	return allowed, nil
}

func (t *ToolSession) document(ctx context.Context, lib ToolLibrary, documentID string) (*types.Knowledge, error) {
	s := t.scope.service
	var doc types.Knowledge
	err := readyDocumentsQuery(s.db.WithContext(ctx), types.BankDay(s.now()), []string{lib.KBID()}).
		Where("k.id=? AND k.tenant_id=?", documentID, lib.Library.TenantID).
		Select("k.id, k.tenant_id, k.knowledge_base_id, k.title, k.file_name, k.updated_at, k.document_revision, k.document_details, k.valid_through").
		Take(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, toolResourceUnavailable()
	}
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func (t *ToolSession) cursor(ctx context.Context, state any) (string, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	issued, err := t.scope.IssueHandle(ctx, ToolHandleSpec{Kind: ToolHandleCursor, State: data}, 0)
	return issued.Token, err
}

func (t *ToolSession) decodeCursor(ctx context.Context, token string, state any) error {
	h, err := t.scope.ResolveHandle(ctx, token)
	if err != nil || h.Kind != ToolHandleCursor || json.Unmarshal(h.State, state) != nil {
		return toolResourceUnavailable()
	}
	return nil
}

func toolSource(lib ToolLibrary, doc *types.Knowledge) AnswerDocument {
	details := doc.DocumentDetails
	source := AnswerDocument{ID: doc.ID, KBID: lib.KBID(), Library: maskSensitiveText(cleanToolText(lib.Library.Name, 120)),
		Title: maskSensitiveText(cleanToolText(firstText(doc.Title, doc.FileName), 200)), Revision: doc.DocumentRevision,
		UpdatedAt: doc.UpdatedAt, Readable: lib.Capability.ReadScope == ToolReadScopeContext}
	if source.Readable {
		source.Version = maskSensitiveText(cleanToolText(details.Version, 80))
		source.Number = maskSensitiveText(cleanToolText(details.Number, 80))
		source.Department = maskSensitiveText(cleanToolText(firstText(details.Issuer, lib.Library.department), 80))
	}
	return source
}

type toolSpan struct {
	ID         string
	Source     AnswerDocument
	Citation   Citation
	Digest     [32]byte
	Restricted bool
	Action     string
}

// Never trim or expand a quote after calculating its offsets. Redaction is
// applied to the full source so a slice cannot expose half a sensitive value.
func safeToolSpan(content string, start, end int) (string, error) {
	runes := []rune(content)
	if start < 0 || end <= start || end > len(runes) {
		return "", toolResourceUnavailable()
	}
	for _, pattern := range []*regexp.Regexp{sensitiveText, retrievalURLs, retrievalLinks} {
		for _, match := range pattern.FindAllStringIndex(content, -1) {
			left := utf8.RuneCountInString(content[:match[0]])
			right := left + utf8.RuneCountInString(content[match[0]:match[1]])
			for i := max(start, left); i < min(end, right); i++ {
				runes[i] = '＊'
			}
		}
	}
	return string(runes[start:end]), nil
}

func (t *ToolSession) recordSpan(span toolSpan) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := span.Citation
	for _, prev := range t.spans {
		if prev.Citation == c && prev.Source.UpdatedAt.Equal(span.Source.UpdatedAt) && prev.Digest == span.Digest {
			return prev.ID, nil
		}
	}
	// An expanded neighbour read can include all or part of an earlier hit.
	// Charge each source position only once, even with overlapping ranges.
	covered := make([]bool, c.End-c.Start)
	cost := len(covered)
	for _, prev := range t.spans {
		prior := prev.Citation
		if prior.ChunkID != c.ChunkID || prior.Revision != c.Revision || prev.Digest != span.Digest {
			continue
		}
		for pos := max(c.Start, prior.Start); pos < min(c.End, prior.End); pos++ {
			if !covered[pos-c.Start] {
				covered[pos-c.Start] = true
				cost--
			}
		}
	}
	if t.runes+cost > maxEvidenceRunes {
		return "", errToolBudget
	}
	t.runes += cost
	span.ID = fmt.Sprintf("e%d", len(t.spans)+1)
	t.spans = append(t.spans, span)
	return span.ID, nil
}

type toolActionKey struct{}

func (t *ToolSession) passage(ctx context.Context, lib ToolLibrary, doc *types.Knowledge, chunk *types.Chunk, start, end int) (map[string]any, error) {
	if doc == nil || chunk == nil || !matchesSource(*chunk, *doc) || doc.KnowledgeBaseID != lib.KBID() || doc.TenantID != lib.Library.TenantID {
		return nil, toolResourceUnavailable()
	}
	action, _ := ctx.Value(toolActionKey{}).(string)
	libs, err := t.libraries(ctx)
	if err != nil {
		return nil, err
	}
	current, ok := libs[lib.KBID()]
	if !ok || !current.Capability.AllowsAction(action) || current.Capability.ReadScope != lib.Capability.ReadScope {
		return nil, toolResourceUnavailable()
	}
	s := t.scope.service
	docs, blocks, err := s.currentSources(ctx, []string{doc.ID}, []string{chunk.ID})
	if err != nil {
		return nil, err
	}
	fresh, block := docs[doc.ID], blocks[chunk.ID]
	if !matchesSource(block, fresh) || fresh.TenantID != doc.TenantID || fresh.KnowledgeBaseID != lib.KBID() ||
		fresh.DocumentRevision != doc.DocumentRevision || !fresh.UpdatedAt.Equal(doc.UpdatedAt) ||
		block.ContentRevision != chunk.ContentRevision || block.Content != chunk.Content || block.StartAt != chunk.StartAt {
		return nil, toolResourceUnavailable()
	}
	restricted := current.Capability.ReadScope == ToolReadScopeExcerpt || current.Capability.OutputPolicy.ExcerptOnlyEnabled()
	if restricted {
		err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			w, _, err := s.FixSearchExcerptWindow(tx, t.scope.actor, lib.KBID(), doc.ID, block.ID, doc.DocumentRevision, block.Content, start, end-start)
			if err != nil {
				return err
			}
			start, end = w.Start, w.End
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	text, err := safeToolSpan(block.Content, start, end)
	if err != nil || strings.TrimSpace(text) == "" {
		return nil, toolResourceUnavailable()
	}
	source := toolSource(current, &fresh)
	citation := Citation{DocumentID: fresh.ID, ChunkID: block.ID, ChunkIndex: block.ChunkIndex, Revision: block.ContentRevision,
		Start: block.StartAt + start, End: block.StartAt + end, Sentence: text}
	item := map[string]any{"text": text, "title": source.Title, "can_read_context": source.Readable}
	if !restricted {
		specs := []ToolHandleBatchItem{{Spec: ToolHandleSpec{Kind: ToolHandleDocument, KBID: lib.KBID(), DocumentID: doc.ID, DocumentRevision: doc.DocumentRevision}}}
		if source.Readable {
			specs = append(specs, ToolHandleBatchItem{Spec: ToolHandleSpec{Kind: ToolHandleChunk, KBID: lib.KBID(), DocumentID: doc.ID,
				ChunkID: block.ID, DocumentRevision: doc.DocumentRevision, ContentRevision: block.ContentRevision}})
		}
		handles, err := t.scope.IssueHandles(ctx, specs)
		if err != nil {
			return nil, err
		}
		item["document_id"], item["version"] = handles[0].Token, doc.DocumentRevision
		item["chunk_index"], item["start"], item["end"] = block.ChunkIndex, citation.Start, citation.End
		if source.Readable {
			item["chunk_id"] = handles[1].Token
		}
	}
	id, err := t.recordSpan(toolSpan{Source: source, Citation: citation, Digest: sha256.Sum256([]byte(block.Content)), Restricted: restricted, Action: action})
	if err != nil {
		return nil, err
	}
	item["evidence_id"] = id
	return item, nil
}

// Verify performs a fresh, batched check before each model turn and delivery.
func (t *ToolSession) Verify(ctx context.Context) error {
	t.mu.Lock()
	spans := slices.Clone(t.spans)
	titles := make([]AnswerDocument, 0, len(t.titles))
	for _, doc := range t.titles {
		titles = append(titles, doc)
	}
	t.mu.Unlock()
	libs, err := t.libraries(ctx)
	if err != nil {
		return err
	}
	var docIDs, chunkIDs []string
	for _, span := range spans {
		docIDs = append(docIDs, span.Source.ID)
		chunkIDs = append(chunkIDs, span.Citation.ChunkID)
	}
	for _, doc := range titles {
		docIDs = append(docIDs, doc.ID)
	}
	docs, chunks, err := t.scope.service.currentSources(ctx, docIDs, chunkIDs)
	if err != nil {
		return err
	}
	valid := func(src AnswerDocument, action string) bool {
		lib, ok := libs[src.KBID]
		doc := docs[src.ID]
		return ok && lib.Capability.AllowsAction(action) && doc.KnowledgeBaseID == lib.KBID() && doc.TenantID == lib.Library.TenantID &&
			doc.DocumentRevision == src.Revision && src.UpdatedAt.Equal(doc.UpdatedAt) && (!src.Readable || lib.Capability.ReadScope == ToolReadScopeContext)
	}
	for _, src := range titles {
		if !valid(src, ToolActionListDocuments) {
			return toolResourceUnavailable()
		}
	}
	for _, span := range spans {
		c := span.Citation
		block := chunks[c.ChunkID]
		if !valid(span.Source, span.Action) || !matchesSource(block, docs[c.DocumentID]) || block.ContentRevision != c.Revision ||
			c.ChunkIndex != block.ChunkIndex || sha256.Sum256([]byte(block.Content)) != span.Digest {
			return toolResourceUnavailable()
		}
		text, err := safeToolSpan(block.Content, c.Start-block.StartAt, c.End-block.StartAt)
		if err != nil || text != c.Sentence {
			return toolResourceUnavailable()
		}
	}
	return nil
}
