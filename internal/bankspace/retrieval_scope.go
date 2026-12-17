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
	connector *ToolScope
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
	if len(levels) == 0 {
		return map[string][]string{}, nil, nil
	}
	byKB, err := scope.loadDocuments(levels, requested, false)
	if err != nil {
		return nil, nil, err
	}
	return byKB, scope.review, nil
}

func (scope *retrievalScope) levels() (map[string]Level, error) {
	if scope.connector != nil {
		return scope.connector.retrievalLevels(scope.ctx)
	}
	return scope.webLevels()
}

func (scope *retrievalScope) webLevels() (map[string]Level, error) {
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

func retrievalLevelForLibrary(library ToolLibrary) (Level, bool) {
	if !library.Capability.AllowsAction(ToolActionSearchKnowledge) || len(library.Capability.AvailableModes) == 0 {
		return LevelNone, false
	}
	if library.Capability.ReadScope == ToolReadScopeContext {
		return LevelRead, true
	}
	return LevelSearchOnly, true
}

func (scope *ToolScope) retrievalLevels(ctx context.Context) (map[string]Level, error) {
	libraries, err := scope.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	levels := make(map[string]Level, len(libraries))
	for _, library := range libraries {
		if level, searchable := retrievalLevelForLibrary(library); searchable {
			levels[library.Library.ID] = level
		}
	}
	return levels, nil
}

func (d *shareLookup) connectorRetrievalScope(
	ctx context.Context,
	connector *ToolScope,
	libraries []*types.KnowledgeBase,
	requested []string,
) (map[string][]string, func([]*types.SearchResult, bool) ([]*types.SearchResult, error), error) {
	if err := connector.validateConnectorCall(ctx); err != nil {
		return nil, nil, err
	}
	if len(requested) > maxRetrievalDocuments || len(libraries) > maxRetrievalDocuments {
		return nil, nil, scopeTooLarge()
	}
	scope := &retrievalScope{
		lookup: d, ctx: ctx, connector: connector,
		owners: make(map[string]uint64, len(libraries)), documents: make(map[string]retrievalDocument),
	}
	if len(libraries) == 0 {
		return map[string][]string{}, scope.review, nil
	}
	live, err := connector.Libraries(ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]ToolLibrary, len(live))
	for _, library := range live {
		byID[library.Library.ID] = library
	}
	levels := make(map[string]Level, len(libraries))
	for _, kb := range libraries {
		if kb == nil || kb.ID == "" {
			return nil, nil, toolResourceUnavailable()
		}
		library, allowed := byID[kb.ID]
		if !allowed || library.Library.TenantID != kb.TenantID {
			return nil, nil, toolResourceUnavailable()
		}
		level, searchable := retrievalLevelForLibrary(library)
		if !searchable {
			return nil, nil, toolResourceUnavailable()
		}
		scope.owners[kb.ID] = kb.TenantID
		levels[kb.ID] = level
	}
	byKB, err := scope.loadDocuments(levels, requested, true)
	if err != nil {
		return nil, nil, err
	}
	return byKB, scope.review, nil
}

func (scope *retrievalScope) loadDocuments(levels map[string]Level, requested []string, strictRequested bool) (map[string][]string, error) {
	byKB := make(map[string][]string)
	if len(levels) == 0 {
		return byKB, nil
	}
	ids := make([]string, 0, len(levels))
	for id := range levels {
		ids = append(ids, id)
	}
	query := scope.searchable(ids)
	if len(requested) > 0 {
		query = query.Where("k.id IN ?", requested)
	}
	var rows []retrievalDocument
	if err := query.Select("k.id, k.knowledge_base_id, k.tenant_id, k.document_revision").
		Limit(maxRetrievalDocuments + 1).Scan(&rows).Error; err != nil {
		return nil, scopeUnavailable()
	}
	if len(rows) > maxRetrievalDocuments {
		return nil, scopeTooLarge()
	}
	matched := make(map[string]struct{}, len(rows))
	for _, doc := range rows {
		if doc.ID == "" || doc.TenantID != scope.owners[doc.KnowledgeBaseID] {
			return nil, scopeUnavailable()
		}
		scope.documents[doc.ID] = doc
		byKB[doc.KnowledgeBaseID] = append(byKB[doc.KnowledgeBaseID], doc.ID)
		matched[doc.ID] = struct{}{}
	}
	if strictRequested && len(requested) > 0 {
		unique := make(map[string]struct{}, len(requested))
		for _, id := range requested {
			if id == "" {
				return nil, toolResourceUnavailable()
			}
			unique[id] = struct{}{}
		}
		if len(matched) != len(unique) {
			return nil, toolResourceUnavailable()
		}
	}
	return byKB, nil
}

const readyRetrievalChunk = `c.tenant_id=k.tenant_id AND c.knowledge_base_id=k.knowledge_base_id
	AND c.knowledge_id=k.id AND c.deleted_at IS NULL AND c.is_enabled=TRUE AND c.index_status='ready'
	AND c.chunk_type IN ('text','parent_text')`

func (scope *retrievalScope) current(levels map[string]Level) *gorm.DB {
	ids := make([]string, 0, len(levels))
	for id := range levels {
		ids = append(ids, id)
	}
	return scope.searchable(ids)
}

func (scope *retrievalScope) searchable(ids []string) *gorm.DB {
	space := scope.lookup.space
	db := space.db.WithContext(scope.ctx)
	filter := requestPlazaFilter(db, ids)
	if scope.connector == nil {
		filter = filter.catalog()
	}
	return readyWithFilter(db, types.BankDay(space.now()), ids, filter)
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
	var excerpts map[string]bool
	if scope.connector == nil {
		docIDs := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			docIDs = append(docIDs, chunk.Document.ID)
		}
		excerpts, err = requestPlazaFilter(scope.lookup.space.db.WithContext(scope.ctx), nil).excerpts(docIDs)
		if err != nil {
			return nil, scopeUnavailable()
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
		if levels[hit.KnowledgeBaseID] == LevelSearchOnly || excerpts[hit.KnowledgeID] {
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
