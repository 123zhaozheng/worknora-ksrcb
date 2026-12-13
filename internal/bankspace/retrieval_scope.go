package bankspace

import (
	"context"
	"errors"
	"regexp"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const maxRetrievalDocuments = 8192

type retrievalDocument struct {
	ID               string
	KnowledgeBaseID  string
	TenantID         uint64
	DocumentRevision int
}

type retrievalScope struct {
	lookup    *shareLookup
	ctx       context.Context
	actor     Actor
	owners    map[string]uint64
	documents map[string]retrievalDocument
}

func scopeUnavailable() error {
	return apperrors.NewServiceUnavailableError("暂时无法核验检索范围，请稍后重试").
		WithDetails(map[string]string{"reason": "retrieval_scope_unavailable"})
}

func scopeTooLarge() error {
	return apperrors.NewBadRequestError("检索范围过大，请缩小知识库或文档范围").
		WithDetails(map[string]string{"reason": "retrieval_scope_too_large"})
}

func (lookup *shareLookup) retrievalScope(ctx context.Context, libraries []*types.KnowledgeBase, requested []string) (
	map[string][]string, func([]*types.SearchResult, bool) ([]*types.SearchResult, error), error,
) {
	actor, ok := WebActor(ctx)
	if !ok {
		return nil, nil, apperrors.NewForbiddenError("无法核验检索身份")
	}
	if len(requested) > maxRetrievalDocuments || len(libraries) > maxRetrievalDocuments {
		return nil, nil, scopeTooLarge()
	}
	scope := &retrievalScope{lookup: lookup, ctx: ctx, actor: actor,
		owners: make(map[string]uint64, len(libraries)), documents: make(map[string]retrievalDocument)}
	for _, kb := range libraries {
		scope.owners[kb.ID] = kb.TenantID
	}
	levels, err := scope.levels()
	if err != nil {
		return nil, nil, err
	}
	byKB := make(map[string][]string)
	if len(levels) == 0 {
		return byKB, nil, nil
	}
	query := scope.current(levels).Where("EXISTS (SELECT 1 FROM chunks c WHERE " + readyRetrievalChunk + ")")
	if len(requested) > 0 {
		query = query.Where("k.id IN ?", requested)
	}
	var rows []retrievalDocument
	if err := query.Select("k.id, k.knowledge_base_id, k.tenant_id, k.document_revision").
		Limit(maxRetrievalDocuments + 1).Scan(&rows).Error; err != nil {
		return nil, nil, scopeUnavailable()
	}
	if len(rows) > maxRetrievalDocuments {
		return nil, nil, scopeTooLarge()
	}
	for _, doc := range rows {
		if doc.ID == "" || doc.TenantID != scope.owners[doc.KnowledgeBaseID] {
			return nil, nil, scopeUnavailable()
		}
		scope.documents[doc.ID] = doc
		byKB[doc.KnowledgeBaseID] = append(byKB[doc.KnowledgeBaseID], doc.ID)
	}
	return byKB, scope.review, nil
}

func (scope *retrievalScope) levels() (map[string]Level, error) {
	db, viewer, err := scope.lookup.space.session(scope.ctx, scope.actor)
	if errors.Is(err, ErrForbidden) {
		return nil, nil
	}
	if err != nil {
		return nil, scopeUnavailable()
	}
	ids := make([]string, 0, len(scope.owners))
	for id := range scope.owners {
		ids = append(ids, id)
	}
	var libraries []kbRow
	if err := liveKBs(db).Select("id, tenant_id").Where("id IN ?", ids).Scan(&libraries).Error; err != nil {
		return nil, scopeUnavailable()
	}
	policy, err := newDecision(db, viewer, ids)
	if err != nil {
		return nil, scopeUnavailable()
	}
	levels := make(map[string]Level, len(libraries))
	for _, kb := range libraries {
		if scope.owners[kb.ID] != kb.TenantID {
			continue
		}
		level := policy.access(kb).Level
		if level == LevelNone {
			role, shared, err := scope.lookup.KBShareService.CheckTenantKBPermission(
				scope.ctx, kb.ID, scope.actor.TenantID, types.CallerFromContext(scope.ctx).Role)
			if err != nil {
				return nil, scopeUnavailable()
			}
			if !shared || !role.HasPermission(types.OrgRoleViewer) {
				continue
			}
			level = LevelRead
		}
		levels[kb.ID] = level
	}
	return levels, nil
}

const readyRetrievalChunk = `c.tenant_id=k.tenant_id AND c.knowledge_base_id=k.knowledge_base_id
	AND c.knowledge_id=k.id AND c.deleted_at IS NULL AND c.is_enabled=TRUE AND c.index_status='ready'`

func (scope *retrievalScope) current(levels map[string]Level) *gorm.DB {
	ids := make([]string, 0, len(levels))
	for id := range levels {
		ids = append(ids, id)
	}
	space := scope.lookup.space
	return space.db.WithContext(scope.ctx).Table("knowledges k").
		Scopes(types.CurrentDocuments("k.", types.BankDay(space.now()))).
		Where("k.knowledge_base_id IN ? AND k.deleted_at IS NULL AND k.enable_status='enabled' AND k.parse_status=?",
			ids, types.ParseStatusCompleted).
		Where("(k.type<>? OR k.metadata ->> 'status'=?)", types.KnowledgeTypeManual, types.ManualKnowledgeStatusPublish)
}

func (scope *retrievalScope) review(results []*types.SearchResult, final bool) ([]*types.SearchResult, error) {
	levels, err := scope.levels()
	if err != nil || len(levels) == 0 {
		return nil, err
	}
	ids := make([]string, 0, len(results))
	for _, hit := range results {
		if hit != nil && levels[hit.KnowledgeBaseID] != LevelNone {
			ids = append(ids, hit.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > maxRetrievalDocuments {
		return nil, scopeTooLarge()
	}
	type revision struct {
		ChunkID         string
		ContentRevision int
		KnowledgeID     string
	}
	var chunks []struct {
		ChunkID         string
		ContentRevision int
		Document        retrievalDocument `gorm:"embedded"`
	}
	if err := scope.current(levels).Joins("JOIN chunks c ON "+readyRetrievalChunk).
		Select("c.id AS chunk_id, c.content_revision, k.id, k.knowledge_base_id, k.tenant_id, k.document_revision").
		Where("c.id IN ?", ids).Scan(&chunks).Error; err != nil {
		return nil, scopeUnavailable()
	}
	valid := make(map[revision]bool, len(chunks))
	for _, chunk := range chunks {
		if doc, ok := scope.documents[chunk.Document.ID]; ok && doc == chunk.Document {
			valid[revision{chunk.ChunkID, chunk.ContentRevision, doc.ID}] = true
		}
	}
	seen := make(map[string]bool)
	var configs map[string]Governance
	if final {
		libraries := make([]string, 0, len(levels))
		for id := range levels {
			libraries = append(libraries, id)
		}
		configs, err = governanceFor(scope.lookup.space.db.WithContext(scope.ctx), libraries)
		if err != nil {
			return nil, scopeUnavailable()
		}
	}
	out := make([]*types.SearchResult, 0, len(chunks))
	for _, hit := range results {
		if hit == nil || !valid[revision{hit.ID, hit.ContentRevision, hit.KnowledgeID}] ||
			scope.documents[hit.KnowledgeID].KnowledgeBaseID != hit.KnowledgeBaseID {
			continue
		}
		if levels[hit.KnowledgeBaseID] == LevelSearchOnly {
			if seen[hit.KnowledgeID] || (hit.MatchType != types.MatchTypeEmbedding && hit.MatchType != types.MatchTypeKeywords) {
				continue
			}
			hit = retrievalExcerpt(hit)
			seen[hit.KnowledgeID] = final
		} else if configs[hit.KnowledgeBaseID].blocksDownload(levels[hit.KnowledgeBaseID]) {
			view := *hit
			view.Metadata, view.EvidenceHandles, view.ChunkMetadata = nil, nil, nil
			view.KnowledgeSource, view.ImageInfo, view.KnowledgeCustomMetadata = "", "", ""
			hit = &view
		}
		out = append(out, hit)
	}
	return out, nil
}

var (
	retrievalLinks = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)|\[([^\]]*)\]\([^)]*\)|<[^>]*>`)
	retrievalURLs  = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|www\.|/api/|data:)[^\s，。；、）]+`)
)

func excerptText(text string, limit int) string {
	text = strings.TrimSpace(retrievalURLs.ReplaceAllString(retrievalLinks.ReplaceAllString(text, "$1"), ""))
	count := 0
	for offset := range text {
		if count == limit {
			return text[:offset]
		}
		count++
	}
	return text
}

func retrievalExcerpt(hit *types.SearchResult) *types.SearchResult {
	return &types.SearchResult{
		ID: hit.ID, KnowledgeBaseID: hit.KnowledgeBaseID, KnowledgeID: hit.KnowledgeID,
		KnowledgeTitle: excerptText(hit.KnowledgeTitle, 200), Content: excerptText(hit.Content, 200),
		ContextHeader: excerptText(hit.ContextHeader, 80), ContentRevision: hit.ContentRevision,
		ChunkIndex: hit.ChunkIndex, ChunkType: hit.ChunkType, MatchType: hit.MatchType,
		Score: hit.Score, VectorScore: hit.VectorScore,
	}
}
