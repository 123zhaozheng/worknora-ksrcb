package bankspace

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const (
	ToolActionListDocuments   = "list_documents"
	ToolActionSearchKnowledge = "search_knowledge"
	ToolActionReadDocument    = "read_document"
	ToolActionAddDocument     = "add_document"
	ToolActionUpdateDocument  = "update_document"

	ToolModeHybrid   = "hybrid"
	ToolModeSemantic = "semantic"
	ToolModeKeyword  = "keyword"
	ToolModeLiteral  = "literal"

	ToolReadScopeNone    = "none"
	ToolReadScopeExcerpt = "excerpt"
	ToolReadScopeContext = "context"

	ToolAvailabilityReady       = "ready"
	ToolAvailabilityEmpty       = "empty"
	ToolAvailabilityPending     = "pending"
	ToolAvailabilityUnsupported = "unsupported"
	ToolAvailabilityRestricted  = "restricted"

	ToolGrantKindPersonal  = "personal"
	ToolGrantKindPublished = "published"

	ToolLibraryDefaultLimit = 10
	ToolLibraryMaxLimit     = 20
)

var (
	toolActionOrder = []string{
		ToolActionListDocuments,
		ToolActionSearchKnowledge,
		ToolActionReadDocument,
		ToolActionAddDocument,
		ToolActionUpdateDocument,
	}
	toolModeOrder = []string{
		ToolModeHybrid,
		ToolModeSemantic,
		ToolModeKeyword,
		ToolModeLiteral,
	}
)

type ToolGrant struct {
	KBID        string   `json:"kb_id"`
	GrantID     string   `json:"-"`
	Kind        string   `json:"kind,omitempty"`
	TenantID    uint64   `json:"-"`
	Actions     []string `json:"actions"`
	Modes       []string `json:"modes"`
	AllowRerank bool     `json:"allow_rerank"`
}

type LibraryIndexingStrategy struct {
	Vector  *bool `json:"vector,omitempty"`
	Keyword *bool `json:"keyword,omitempty"`
}

type LibraryOutputPolicy struct {
	ExcerptOnly      *bool `json:"excerpt_only,omitempty"`
	Watermark        *bool `json:"watermark,omitempty"`
	PrintRestricted  *bool `json:"print_restricted,omitempty"`
	OriginalDelivery *bool `json:"original_delivery,omitempty"`
}

func (policy LibraryOutputPolicy) ExcerptOnlyEnabled() bool {
	return policy.ExcerptOnly != nil && *policy.ExcerptOnly
}

func (policy LibraryOutputPolicy) WatermarkEnabled() bool {
	return policy.Watermark != nil && *policy.Watermark
}

func (policy LibraryOutputPolicy) PrintRestrictedEnabled() bool {
	return policy.PrintRestricted != nil && *policy.PrintRestricted
}

func (policy LibraryOutputPolicy) OriginalDeliveryEnabled() bool {
	return policy.OriginalDelivery != nil && *policy.OriginalDelivery
}

type LibraryCapability struct {
	Description      *string                  `json:"description,omitempty"`
	Spaces           []string                 `json:"spaces,omitempty"`
	ScopeKind        string                   `json:"scope_kind,omitempty"`
	IndexingStrategy *LibraryIndexingStrategy `json:"indexing_strategy,omitempty"`
	WikiEnabled      *bool                    `json:"wiki_enabled,omitempty"`
	GraphEnabled     *bool                    `json:"graph_enabled,omitempty"`
	AvailableModes   []string                 `json:"available_modes"`
	DefaultMode      string                   `json:"default_mode,omitempty"`
	AllowedActions   []string                 `json:"allowed_actions"`
	ReadScope        string                   `json:"read_scope"`
	DocumentCount    *int64                   `json:"document_count,omitempty"`
	Classification   string                   `json:"classification,omitempty"`
	OutputPolicy     LibraryOutputPolicy      `json:"output_policy"`
	Availability     string                   `json:"availability"`
}

func (capability LibraryCapability) AllowsAction(action string) bool {
	return slices.Contains(capability.AllowedActions, action)
}

func (capability LibraryCapability) AllowsMode(mode string) bool {
	return slices.Contains(capability.AvailableModes, mode)
}

type ToolLibrary struct {
	Library    searchLibrary
	Capability LibraryCapability
	Grant      ToolGrant
}

func (library ToolLibrary) KBID() string {
	return library.Library.ID
}

func (library ToolLibrary) RerankAllowed() bool {
	if !library.Grant.AllowRerank {
		return false
	}
	return slices.ContainsFunc(library.Capability.AvailableModes, func(mode string) bool {
		return mode != ToolModeLiteral
	})
}

type ToolLibraryQuery struct {
	Space    string
	Keyword  string
	Cursor   string
	Limit    int
	Priority []string
}

type ToolLibraryPage struct {
	Items      []ToolLibrary `json:"items"`
	HasMore    bool          `json:"has_more"`
	NextCursor string        `json:"next_cursor,omitempty"`
	Truncated  bool          `json:"truncated"`
}

type libraryCursorState struct {
	Version     int      `json:"v"`
	QueryDigest string   `json:"q"`
	Ordered     []string `json:"ordered"`
	Offset      int      `json:"offset"`
	Deadline    string   `json:"deadline"`
}

type libraryQueryFingerprint struct {
	Keyword  string   `json:"keyword"`
	Space    string   `json:"space"`
	Priority []string `json:"priority"`
}

type toolLibraryBase struct {
	kb         kbRow
	public     *types.KnowledgeBase
	access     Access
	spaces     []string
	department string
	config     Governance
	ready      int64
	pending    int64
	vector     bool
	keyword    bool
	rerank     bool
}

func boolValue(value bool) *bool {
	return &value
}

func int64Value(value int64) *int64 {
	return &value
}

func cloneStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string{}, values...)
}

func cloneToolGrant(grant ToolGrant) ToolGrant {
	grant.Actions = cloneStrings(grant.Actions)
	grant.Modes = cloneStrings(grant.Modes)
	return grant
}

func normalizeOrdered(values, order []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !slices.Contains(order, value) {
			return nil, invalid("授权包含未知值")
		}
		if _, exists := seen[value]; exists {
			return nil, invalid("授权包含重复值")
		}
		seen[value] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for _, value := range order {
		if _, ok := seen[value]; ok {
			out = append(out, value)
		}
	}
	return out, nil
}

func orderedIntersection(current, upper []string, order []string) []string {
	currentSet := make(map[string]struct{}, len(current))
	upperSet := make(map[string]struct{}, len(upper))
	for _, value := range current {
		currentSet[value] = struct{}{}
	}
	for _, value := range upper {
		upperSet[value] = struct{}{}
	}
	out := make([]string, 0, len(order))
	for _, value := range order {
		if _, ok := currentSet[value]; !ok {
			continue
		}
		if _, ok := upperSet[value]; !ok {
			continue
		}
		out = append(out, value)
	}
	return out
}

func cleanToolText(value string, limit int) string {
	cleaned := excerptText(value, limit)
	cleaned = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			return -1
		}
		return char
	}, cleaned)
	return strings.TrimSpace(cleaned)
}

func isPlaceholderLibraryName(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	return len(normalized) >= 4 && strings.Trim(normalized, "x") == ""
}

func isDocumentLibrary(kind string) bool {
	return kind == "" || kind == types.KnowledgeBaseTypeDocument
}

func (d *decision) spacesFor(kb kbRow, selected string) []string {
	order := []string{SpacePersonal, SpaceDepartment, SpacePlaza}
	if selected != "" && selected != "all" {
		order = []string{selected}
	}
	out := make([]string, 0, len(order))
	for _, space := range order {
		if d.inSpace(kb, space) {
			out = append(out, space)
		}
	}
	return out
}

func (s *Service) webToolBase(ctx context.Context, actor Actor, space string) (map[string]*toolLibraryBase, error) {
	db, viewer, err := s.session(ctx, actor)
	if err != nil {
		return nil, err
	}
	entries, decision, err := s.visible(db, viewer)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*toolLibraryBase, len(entries))
	for _, entry := range entries {
		if isPlaceholderLibraryName(entry.kb.Name) {
			continue
		}
		spaces := decision.spacesFor(entry.kb, space)
		if len(spaces) == 0 {
			continue
		}
		access := decision.access(entry.kb)
		if access.Level == LevelNone {
			continue
		}
		out[entry.kb.ID] = &toolLibraryBase{
			kb:         entry.kb,
			access:     access,
			spaces:     spaces,
			department: decision.depts[entry.kb.TenantID].Name,
		}
	}
	return out, nil
}

func (s *Service) loadToolKnowledgeBases(
	ctx context.Context,
	db *gorm.DB,
	expectedTenants map[string]uint64,
) (map[string]*types.KnowledgeBase, error) {
	ids := make([]string, 0, len(expectedTenants))
	for id := range expectedTenants {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make(map[string]*types.KnowledgeBase, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []*types.KnowledgeBase
	if s.search != nil && s.search.libraries != nil {
		var err error
		rows, err = s.search.libraries.GetKnowledgeBasesByIDsOnly(ctx, ids)
		if err != nil {
			return nil, err
		}
	} else {
		err := db.WithContext(ctx).Table("knowledge_bases").
			Select("id, name, description, type, tenant_id, creator_id, updated_at, is_temporary, vector_store_id, extract_config, embedding_model_id, faq_config").
			Where("id IN ? AND deleted_at IS NULL AND is_temporary=?", ids, false).
			Find(&rows).Error
		if err != nil {
			return nil, err
		}
		if rows, err = s.applyStoredIndexingStrategies(ctx, db, rows); err != nil {
			return nil, err
		}
	}
	for _, row := range rows {
		if row == nil || row.ID == "" || row.DeletedAt.Valid || row.IsTemporary {
			continue
		}
		tenantID, allowed := expectedTenants[row.ID]
		if !allowed || tenantID != row.TenantID {
			continue
		}
		out[row.ID] = row
	}
	return out, nil
}

func (s *Service) applyStoredIndexingStrategies(
	ctx context.Context,
	db *gorm.DB,
	rows []*types.KnowledgeBase,
) ([]*types.KnowledgeBase, error) {
	if len(rows) == 0 {
		return rows, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row != nil && row.ID != "" {
			ids = append(ids, row.ID)
		}
	}
	var stored []struct {
		ID  string
		Raw string `gorm:"column:indexing_strategy"`
	}
	if err := db.WithContext(ctx).Table("knowledge_bases").
		Select("id, COALESCE(CAST(indexing_strategy AS TEXT), '') AS indexing_strategy").
		Where("id IN ? AND deleted_at IS NULL", ids).Scan(&stored).Error; err != nil {
		return nil, err
	}
	rawByID := make(map[string]string, len(stored))
	for _, record := range stored {
		rawByID[record.ID] = record.Raw
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		row.EnsureDefaults()
		raw, ok := rawByID[row.ID]
		trimmed := strings.TrimSpace(raw)
		if !ok || trimmed == "" || strings.EqualFold(trimmed, "null") {
			strategy := types.DefaultIndexingStrategy()
			if row.ExtractConfig != nil && row.ExtractConfig.Enabled {
				strategy.GraphEnabled = true
			}
			row.IndexingStrategy = strategy
			continue
		}
		var strategy types.IndexingStrategy
		if err := json.Unmarshal([]byte(raw), &strategy); err != nil {
			strategy = types.IndexingStrategy{}
		}
		row.IndexingStrategy = strategy
	}
	return rows, nil
}

func readyDocumentsQuery(db *gorm.DB, day string, kbIDs []string) *gorm.DB {
	return readyWithFilter(db, day, kbIDs, requestPlazaFilter(db, kbIDs))
}

func readyWithFilter(db *gorm.DB, day string, kbIDs []string, filter plazaFilter) *gorm.DB {
	return filter.apply(db.Table("knowledges k"), "k.").
		Scopes(types.CurrentDocuments("k.", day)).
		Where("k.knowledge_base_id IN ? AND k.deleted_at IS NULL AND k.enable_status=? AND k.parse_status=?",
			kbIDs, "enabled", types.ParseStatusCompleted).
		Where("(k.type<>? OR k.metadata ->> 'status'=?)", types.KnowledgeTypeManual, types.ManualKnowledgeStatusPublish).
		Where("EXISTS (SELECT 1 FROM chunks c WHERE " + readyRetrievalChunk + ")")
}

func toolDocumentCounts(db *gorm.DB, bases map[string]*toolLibraryBase, day string) error {
	ids := make([]string, 0, len(bases))
	tenants := make(map[string]uint64, len(bases))
	for id, base := range bases {
		if !isDocumentLibrary(base.kb.Type) {
			continue
		}
		ids = append(ids, id)
		tenants[id] = base.kb.TenantID
	}
	if len(ids) == 0 {
		return nil
	}
	var ready []struct {
		TenantID        uint64
		KnowledgeBaseID string
		N               int64
	}
	if err := readyDocumentsQuery(db, day, ids).
		Select("k.tenant_id, k.knowledge_base_id, COUNT(DISTINCT k.id) AS n").
		Group("k.tenant_id, k.knowledge_base_id").Scan(&ready).Error; err != nil {
		return err
	}
	for _, row := range ready {
		if base := bases[row.KnowledgeBaseID]; base != nil && tenants[row.KnowledgeBaseID] == row.TenantID {
			base.ready = row.N
		}
	}
	var pending []struct {
		TenantID        uint64
		KnowledgeBaseID string
		N               int64
	}
	err := requestPlazaFilter(db, ids).apply(db.Table("knowledges k"), "k.").
		Scopes(types.CurrentDocuments("k.", day)).
		Where("k.knowledge_base_id IN ? AND k.deleted_at IS NULL", ids).
		Where("k.parse_status NOT IN (?, ?, ?)", "draft", types.ParseStatusDeleting, types.ParseStatusCancelled).
		Where("(k.type<>? OR k.metadata ->> 'status'=?)", types.KnowledgeTypeManual, types.ManualKnowledgeStatusPublish).
		Select("k.tenant_id, k.knowledge_base_id, COUNT(DISTINCT k.id) AS n").
		Group("k.tenant_id, k.knowledge_base_id").Scan(&pending).Error
	if err != nil {
		return err
	}
	for _, row := range pending {
		if base := bases[row.KnowledgeBaseID]; base != nil && tenants[row.KnowledgeBaseID] == row.TenantID {
			base.pending = row.N
		}
	}
	return nil
}

func (s *Service) enrichToolLibraries(ctx context.Context, db *gorm.DB, bases map[string]*toolLibraryBase) ([]*toolLibraryBase, error) {
	ids := make([]string, 0, len(bases))
	expectedTenants := make(map[string]uint64, len(bases))
	for id := range bases {
		ids = append(ids, id)
		expectedTenants[id] = bases[id].kb.TenantID
	}
	sort.Strings(ids)
	objects, err := s.loadToolKnowledgeBases(ctx, db, expectedTenants)
	if err != nil {
		return nil, err
	}
	active := make(map[string]*toolLibraryBase, len(objects))
	for _, id := range ids {
		base := bases[id]
		object := objects[id]
		if base == nil || object == nil || object.TenantID != base.kb.TenantID || object.IsTemporary {
			continue
		}
		base.public = object
		active[id] = base
	}
	if err := toolDocumentCounts(db.WithContext(ctx), active, types.BankDay(s.now())); err != nil {
		return nil, err
	}
	activeIDs := make([]string, 0, len(active))
	for id := range active {
		activeIDs = append(activeIDs, id)
	}
	configs, err := governanceFor(db.WithContext(ctx), activeIDs)
	if err != nil {
		return nil, err
	}
	if err := s.applyToolModeAvailability(ctx, db.WithContext(ctx), active); err != nil {
		return nil, err
	}
	out := make([]*toolLibraryBase, 0, len(active))
	for _, id := range ids {
		base := active[id]
		if base == nil {
			continue
		}
		base.config = configs[id]
		out = append(out, base)
	}
	return out, nil
}

type toolEngineSupport struct {
	vector  bool
	keyword bool
}

func supportedScopedEngine(engine types.RetrieverEngineType) bool {
	return engine == types.SQLiteRetrieverEngineType || engine == types.PostgresRetrieverEngineType
}

func engineSupports(engines []types.RetrieverEngineParams, kind types.RetrieverType) bool {
	found := false
	for _, engine := range engines {
		if engine.RetrieverType != kind {
			continue
		}
		found = true
		if !supportedScopedEngine(engine.RetrieverEngineType) {
			return false
		}
	}
	return found
}

func decodeStoredRetrieverEngines(raw string) []types.RetrieverEngineParams {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "null") {
		return nil
	}
	var wrapped types.RetrieverEngines
	if err := json.Unmarshal([]byte(raw), &wrapped); err == nil {
		return wrapped.Engines
	}
	var legacy []types.RetrieverEngineParams
	if err := json.Unmarshal([]byte(raw), &legacy); err == nil {
		return legacy
	}
	return nil
}

func (s *Service) toolEngineSupport(ctx context.Context, db *gorm.DB, bases map[string]*toolLibraryBase) (map[string]toolEngineSupport, error) {
	out := make(map[string]toolEngineSupport, len(bases))
	storeIDs := make([]string, 0)
	storeSeen := make(map[string]struct{})
	tenantIDs := make([]uint64, 0)
	tenantSeen := make(map[uint64]struct{})
	for id, base := range bases {
		if base.public == nil || !isDocumentLibrary(base.kb.Type) {
			continue
		}
		if base.public.VectorStoreID != nil && *base.public.VectorStoreID != "" {
			if _, exists := storeSeen[*base.public.VectorStoreID]; !exists {
				storeSeen[*base.public.VectorStoreID] = struct{}{}
				storeIDs = append(storeIDs, *base.public.VectorStoreID)
			}
		} else if _, exists := tenantSeen[base.kb.TenantID]; !exists {
			tenantSeen[base.kb.TenantID] = struct{}{}
			tenantIDs = append(tenantIDs, base.kb.TenantID)
		}
		out[id] = toolEngineSupport{}
	}
	stores := make(map[string]types.VectorStore, len(storeIDs))
	if len(storeIDs) > 0 && db.Migrator().HasTable("vector_stores") {
		var rows []types.VectorStore
		if err := db.Table("vector_stores").Select("id, tenant_id, engine_type").
			Where("id IN ? AND deleted_at IS NULL", storeIDs).Find(&rows).Error; err != nil {
			return nil, scopeUnavailable()
		}
		for _, row := range rows {
			stores[row.ID] = row
		}
	}
	tenants := make(map[uint64][]types.RetrieverEngineParams, len(tenantIDs))
	if len(tenantIDs) > 0 && db.Migrator().HasTable("tenants") {
		var rows []struct {
			ID               uint64
			RetrieverEngines string `gorm:"column:retriever_engines"`
		}
		if err := db.WithContext(ctx).Table("tenants").
			Select("id, COALESCE(CAST(retriever_engines AS TEXT), '') AS retriever_engines").
			Where("id IN ? AND deleted_at IS NULL", tenantIDs).Scan(&rows).Error; err != nil {
			return nil, scopeUnavailable()
		}
		for _, row := range rows {
			engines := decodeStoredRetrieverEngines(row.RetrieverEngines)
			if len(engines) == 0 {
				engines = types.GetDefaultRetrieverEngines()
			}
			tenants[row.ID] = engines
		}
	}
	for id, base := range bases {
		if base.public == nil || !isDocumentLibrary(base.kb.Type) {
			continue
		}
		var engines []types.RetrieverEngineParams
		if base.public.VectorStoreID != nil && *base.public.VectorStoreID != "" {
			store, ok := stores[*base.public.VectorStoreID]
			if !ok || store.TenantID != base.kb.TenantID {
				out[id] = toolEngineSupport{}
				continue
			}
			supported := supportedScopedEngine(store.EngineType)
			out[id] = toolEngineSupport{vector: supported, keyword: supported}
			continue
		}
		engines = tenants[base.kb.TenantID]
		out[id] = toolEngineSupport{
			vector:  engineSupports(engines, types.VectorRetrieverType),
			keyword: engineSupports(engines, types.KeywordsRetrieverType),
		}
	}
	return out, nil
}

func (s *Service) validEmbeddingSlots(ctx context.Context, bases map[string]*toolLibraryBase) (map[string]bool, error) {
	out := make(map[string]bool, len(bases))
	if s.models == nil {
		for id := range bases {
			out[id] = true
		}
		return out, nil
	}
	policy, err := s.readPolicy(ctx)
	if err != nil {
		return nil, scopeUnavailable()
	}
	globalValid := true
	if policy.Defaults.Embedding != "" {
		model, modelErr := s.models.GetModelByID(ctx, policy.Defaults.Embedding)
		globalValid = modelErr == nil && model != nil && model.ID == policy.Defaults.Embedding &&
			model.IsBuiltin && model.Type == types.ModelTypeEmbedding && model.Status == types.ModelStatusActive
	}
	type modelKey struct {
		tenantID uint64
		modelID  string
	}
	cache := make(map[modelKey]bool)
	for id, base := range bases {
		if !globalValid || base.public == nil || base.public.EmbeddingModelID == "" {
			out[id] = false
			continue
		}
		key := modelKey{tenantID: base.kb.TenantID, modelID: base.public.EmbeddingModelID}
		if valid, cached := cache[key]; cached {
			out[id] = valid
			continue
		}
		modelCtx := types.WithExecutionTenant(ctx, base.kb.TenantID)
		model, modelErr := s.models.GetModelByID(modelCtx, key.modelID)
		valid := modelErr == nil && model != nil && model.ID == key.modelID &&
			model.Type == types.ModelTypeEmbedding && model.Status == types.ModelStatusActive &&
			(model.IsBuiltin || model.TenantID == base.kb.TenantID)
		cache[key] = valid
		out[id] = valid
	}
	return out, nil
}

func (s *Service) applyToolModeAvailability(ctx context.Context, db *gorm.DB, bases map[string]*toolLibraryBase) error {
	if len(bases) == 0 {
		return nil
	}
	settings, err := s.retrievalSettings(ctx)
	if err != nil {
		return scopeUnavailable()
	}
	engines, err := s.toolEngineSupport(ctx, db, bases)
	if err != nil {
		return err
	}
	embeddings, err := s.validEmbeddingSlots(ctx, bases)
	if err != nil {
		return err
	}
	vectorPolicy := settings.Mode == ToolModeHybrid || settings.Mode == "vector"
	keywordPolicy := settings.Mode == ToolModeHybrid || settings.Mode == ToolModeKeyword
	for id, base := range bases {
		if base.public == nil || !isDocumentLibrary(base.kb.Type) {
			continue
		}
		support := engines[id]
		base.vector = vectorPolicy && base.public.IsVectorEnabled() && embeddings[id] && support.vector
		base.keyword = keywordPolicy && base.public.IsKeywordEnabled() && support.keyword
		base.rerank = settings.Rerank && (base.vector || base.keyword)
	}
	return nil
}

func configuredToolModes(base *toolLibraryBase, ready bool) []string {
	if !ready || base == nil || base.public == nil {
		return []string{}
	}
	out := make([]string, 0, 4)
	if base.vector && base.keyword {
		out = append(out, ToolModeHybrid)
	}
	if base.vector {
		out = append(out, ToolModeSemantic)
	}
	if base.keyword {
		out = append(out, ToolModeKeyword)
	}
	out = append(out, ToolModeLiteral)
	return out
}

func defaultToolMode(modes []string) string {
	for _, mode := range toolModeOrder {
		if slices.Contains(modes, mode) {
			return mode
		}
	}
	return ""
}

func capabilityAvailability(base *toolLibraryBase, allowedActions []string) string {
	if base.ready > 0 {
		if len(allowedActions) > 0 {
			return ToolAvailabilityReady
		}
		return ToolAvailabilityRestricted
	}
	if base.pending > 0 {
		return ToolAvailabilityPending
	}
	return ToolAvailabilityEmpty
}

func safeLibraryCopy(base *toolLibraryBase) searchLibrary {
	row := base.kb
	row.Name = cleanToolText(row.Name, 200)
	if row.Name == "" {
		row.Name = "知识库"
	}
	row.Description = cleanToolText(row.Description, 120)
	return searchLibrary{kbRow: row, Access: base.access, department: base.department}
}

func webToolLibrary(base *toolLibraryBase) ToolLibrary {
	capability := LibraryCapability{
		Spaces:         cloneStrings(base.spaces),
		AllowedActions: []string{},
		AvailableModes: []string{},
		ReadScope:      ToolReadScopeNone,
		Availability:   ToolAvailabilityEmpty,
	}
	library := safeLibraryCopy(base)
	if !isDocumentLibrary(base.kb.Type) || base.public == nil {
		capability.Availability = ToolAvailabilityUnsupported
		return ToolLibrary{Library: library, Capability: capability, Grant: ToolGrant{
			KBID: base.kb.ID, TenantID: base.kb.TenantID, Actions: []string{}, Modes: []string{},
		}}
	}
	ready := base.ready > 0
	modes := configuredToolModes(base, ready)
	if base.access.Level == LevelSearchOnly {
		capability.AllowedActions = append(capability.AllowedActions, ToolActionListDocuments)
		capability.AvailableModes = modes
		if len(modes) > 0 {
			capability.DefaultMode = defaultToolMode(modes)
			capability.AllowedActions = append(capability.AllowedActions, ToolActionSearchKnowledge)
		}
		if ready {
			capability.ReadScope = ToolReadScopeExcerpt
		}
		capability.OutputPolicy.ExcerptOnly = boolValue(true)
		if base.access.Watermark || base.config.forceWatermark() {
			capability.OutputPolicy.Watermark = boolValue(true)
		}
		if base.config.blocksPrint(base.access.Level) {
			capability.OutputPolicy.PrintRestricted = boolValue(true)
		}
		capability.Availability = capabilityAvailability(base, capability.AllowedActions)
	} else {
		capability.AllowedActions = append(capability.AllowedActions, ToolActionListDocuments)
		capability.AvailableModes = modes
		if len(modes) > 0 {
			capability.DefaultMode = defaultToolMode(modes)
			capability.AllowedActions = append(capability.AllowedActions, ToolActionSearchKnowledge)
		}
		if ready {
			capability.AllowedActions = append(capability.AllowedActions, ToolActionReadDocument)
			capability.ReadScope = ToolReadScopeContext
		}
		description := cleanToolText(base.kb.Description, 120)
		if description != "" {
			capability.Description = &description
		}
		capability.IndexingStrategy = &LibraryIndexingStrategy{
			Vector:  boolValue(base.public.IsVectorEnabled()),
			Keyword: boolValue(base.public.IsKeywordEnabled()),
		}
		capability.WikiEnabled = boolValue(base.public.IsWikiEnabled())
		capability.GraphEnabled = boolValue(base.public.IsGraphEnabled())
		capability.DocumentCount = int64Value(base.ready)
		if base.config.Classification {
			capability.Classification = "controlled"
		}
		capability.OutputPolicy.OriginalDelivery = boolValue(false)
		if base.access.Watermark || base.config.forceWatermark() {
			capability.OutputPolicy.Watermark = boolValue(true)
		}
		if base.config.blocksPrint(base.access.Level) {
			capability.OutputPolicy.PrintRestricted = boolValue(true)
		}
		capability.Availability = capabilityAvailability(base, capability.AllowedActions)
	}
	return ToolLibrary{
		Library:    library,
		Capability: capability,
		Grant: ToolGrant{
			KBID: base.kb.ID, TenantID: base.kb.TenantID,
			Actions:     cloneStrings(capability.AllowedActions),
			Modes:       cloneStrings(capability.AvailableModes),
			AllowRerank: base.rerank && base.access.Level.AtLeast(LevelRead),
		},
	}
}

func connectorToolLibrary(base *toolLibraryBase, grant ToolGrant, writable bool) ToolLibrary {
	capability := LibraryCapability{
		ScopeKind:      grant.Kind,
		AllowedActions: []string{},
		AvailableModes: []string{},
		ReadScope:      ToolReadScopeNone,
		OutputPolicy:   LibraryOutputPolicy{},
		Availability:   ToolAvailabilityEmpty,
	}
	ready := base.ready > 0
	configured := configuredToolModes(base, ready)
	availableModes := orderedIntersection(grant.Modes, configured, toolModeOrder)
	searchGranted := slices.Contains(grant.Actions, ToolActionSearchKnowledge)
	if searchGranted && ready && len(availableModes) > 0 {
		capability.AllowedActions = append(capability.AllowedActions, ToolActionSearchKnowledge)
		capability.AvailableModes = availableModes
		capability.DefaultMode = defaultToolMode(availableModes)
	}
	if slices.Contains(grant.Actions, ToolActionListDocuments) {
		capability.AllowedActions = append(capability.AllowedActions, ToolActionListDocuments)
	}
	if slices.Contains(grant.Actions, ToolActionReadDocument) && ready && base.access.Level.AtLeast(LevelRead) {
		capability.AllowedActions = append(capability.AllowedActions, ToolActionReadDocument)
	}
	if grant.Kind == ToolGrantKindPersonal && writable {
		if slices.Contains(grant.Actions, ToolActionAddDocument) {
			capability.AllowedActions = append(capability.AllowedActions, ToolActionAddDocument)
		}
		if slices.Contains(grant.Actions, ToolActionUpdateDocument) {
			capability.AllowedActions = append(capability.AllowedActions, ToolActionUpdateDocument)
		}
	}
	orderedActions := make([]string, 0, len(capability.AllowedActions))
	for _, action := range toolActionOrder {
		if slices.Contains(capability.AllowedActions, action) {
			orderedActions = append(orderedActions, action)
		}
	}
	capability.AllowedActions = orderedActions
	if !capability.AllowsAction(ToolActionSearchKnowledge) {
		capability.AvailableModes = []string{}
		capability.DefaultMode = ""
	}
	if ready {
		switch {
		case capability.AllowsAction(ToolActionReadDocument):
			capability.ReadScope = ToolReadScopeContext
		case capability.AllowsAction(ToolActionSearchKnowledge):
			capability.ReadScope = ToolReadScopeExcerpt
		}
	}
	if searchGranted {
		vector := base.vector &&
			(slices.Contains(grant.Modes, ToolModeSemantic) || slices.Contains(grant.Modes, ToolModeHybrid))
		keyword := base.keyword &&
			(slices.Contains(grant.Modes, ToolModeKeyword) || slices.Contains(grant.Modes, ToolModeHybrid))
		if vector || keyword {
			strategy := &LibraryIndexingStrategy{}
			if vector {
				strategy.Vector = boolValue(true)
			}
			if keyword {
				strategy.Keyword = boolValue(true)
			}
			capability.IndexingStrategy = strategy
		}
	}
	if capability.AllowsAction(ToolActionListDocuments) {
		capability.DocumentCount = int64Value(base.ready)
		if base.public != nil {
			capability.WikiEnabled = boolValue(base.public.IsWikiEnabled())
			capability.GraphEnabled = boolValue(base.public.IsGraphEnabled())
		}
		if base.config.Classification {
			capability.Classification = "controlled"
		}
	}
	capability.OutputPolicy.OriginalDelivery = boolValue(false)
	if capability.ReadScope == ToolReadScopeExcerpt {
		capability.OutputPolicy.ExcerptOnly = boolValue(true)
	}
	if base.access.Watermark || base.config.forceWatermark() {
		capability.OutputPolicy.Watermark = boolValue(true)
	}
	if base.config.blocksPrint(base.access.Level) {
		capability.OutputPolicy.PrintRestricted = boolValue(true)
	}
	capability.Availability = capabilityAvailability(base, capability.AllowedActions)
	return ToolLibrary{
		Library:    safeLibraryCopy(base),
		Capability: capability,
		Grant:      cloneToolGrant(grant),
	}
}

func sortToolLibraries(items []ToolLibrary) {
	sort.Slice(items, func(i, j int) bool {
		left := strings.ToLower(items[i].Library.Name)
		right := strings.ToLower(items[j].Library.Name)
		if left != right {
			return left < right
		}
		if items[i].Library.Name != items[j].Library.Name {
			return items[i].Library.Name < items[j].Library.Name
		}
		return items[i].Library.ID < items[j].Library.ID
	})
}

func toolLibraryTextCost(library ToolLibrary) int {
	cost := utf8.RuneCountInString(library.Library.Name)
	if library.Capability.Description != nil {
		cost += utf8.RuneCountInString(*library.Capability.Description)
	}
	return cost
}

func matchesToolLibraryQuery(library ToolLibrary, keyword, space string) bool {
	if space != "" && space != "all" && !slices.Contains(library.Capability.Spaces, space) {
		return false
	}
	if keyword == "" {
		return true
	}
	return strings.Contains(strings.ToLower(library.Library.Name), strings.ToLower(keyword))
}

func normalizedLibraryQuery(scope *ToolScope, query ToolLibraryQuery) (keyword, space string, priority []string, limit int, err error) {
	keyword = strings.ToLower(strings.TrimSpace(query.Keyword))
	if utf8.RuneCountInString(keyword) > 80 {
		return "", "", nil, 0, invalid("知识库名称关键词不能超过 80 个字符")
	}
	limit = query.Limit
	if limit < 0 {
		return "", "", nil, 0, invalid("分页数量无效")
	}
	if limit == 0 {
		limit = ToolLibraryDefaultLimit
	}
	if limit > ToolLibraryMaxLimit {
		limit = ToolLibraryMaxLimit
	}
	space = strings.TrimSpace(query.Space)
	if scope.mode == toolScopeConnector {
		if space != "" {
			return "", "", nil, 0, invalid("连接器目录不接受空间筛选")
		}
	} else {
		switch space {
		case "", "all", SpacePersonal, SpaceDepartment, SpacePlaza:
		default:
			return "", "", nil, 0, invalid("请选择有效的知识空间")
		}
		if scope.webSpace == "all" {
			if space == "" {
				space = "all"
			}
		} else {
			if space == "" || space == "all" {
				space = scope.webSpace
			}
			if space != scope.webSpace {
				return "", "", nil, 0, invalid("知识空间不在本轮选择范围内")
			}
		}
	}
	seen := make(map[string]struct{}, len(query.Priority))
	for _, id := range query.Priority {
		if id == "" || strings.TrimSpace(id) != id || utf8.RuneCountInString(id) > 256 ||
			strings.IndexFunc(id, unicode.IsControl) != -1 {
			return "", "", nil, 0, invalid("优先知识库标识无效")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		priority = append(priority, id)
	}
	if len(priority) > 100 {
		return "", "", nil, 0, invalid("优先知识库数量过多")
	}
	return keyword, space, priority, limit, nil
}

func libraryQueryDigest(keyword, space string, priority []string) (string, error) {
	fingerprint := libraryQueryFingerprint{Keyword: keyword, Space: space, Priority: cloneStrings(priority)}
	encoded, err := json.Marshal(fingerprint)
	if err != nil {
		return "", err
	}
	return tokenDigest(string(encoded)), nil
}

func (scope *ToolScope) LibrariesPage(ctx context.Context, query ToolLibraryQuery) (*ToolLibraryPage, error) {
	if scope == nil || scope.service == nil || ctx == nil {
		return nil, scopeUnavailable()
	}
	keyword, space, priority, limit, err := normalizedLibraryQuery(scope, query)
	if err != nil {
		return nil, err
	}
	queryDigest, err := libraryQueryDigest(keyword, space, priority)
	if err != nil {
		return nil, scopeUnavailable()
	}
	now := scope.service.now().UTC()
	if query.Cursor != "" {
		handle, err := scope.ResolveHandle(ctx, query.Cursor)
		if err != nil {
			return nil, err
		}
		if handle.Kind != ToolHandleCursor || handle.KBID != "" || handle.DocumentID != "" || handle.ChunkID != "" || len(handle.State) == 0 {
			return nil, toolResourceUnavailable()
		}
		var state libraryCursorState
		if err := json.Unmarshal(handle.State, &state); err != nil || state.Version != 1 ||
			state.QueryDigest != queryDigest || state.Offset < 0 || state.Offset > len(state.Ordered) {
			return nil, toolResourceUnavailable()
		}
		deadline, err := time.Parse(time.RFC3339Nano, state.Deadline)
		if err != nil || !deadline.After(now) || !handle.ExpiresAt.After(now) {
			return nil, toolResourceUnavailable()
		}
		live, err := scope.Libraries(ctx)
		if err != nil {
			return nil, err
		}
		byID := make(map[string]ToolLibrary, len(live))
		for _, library := range live {
			byID[library.Library.ID] = library
		}
		return scope.pageFromSnapshot(ctx, state, keyword, space, limit, deadline, byID)
	}
	live, err := scope.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	filtered := make([]ToolLibrary, 0, len(live))
	seen := make(map[string]struct{}, len(live))
	for _, library := range live {
		if _, exists := seen[library.Library.ID]; exists {
			continue
		}
		seen[library.Library.ID] = struct{}{}
		if !matchesToolLibraryQuery(library, keyword, space) {
			continue
		}
		filtered = append(filtered, library)
	}
	rank := make(map[string]int, len(priority))
	for index, id := range priority {
		rank[id] = index
	}
	sort.Slice(filtered, func(i, j int) bool {
		leftRank, leftPreferred := rank[filtered[i].Library.ID]
		rightRank, rightPreferred := rank[filtered[j].Library.ID]
		if !leftPreferred {
			leftRank = len(priority)
		}
		if !rightPreferred {
			rightRank = len(priority)
		}
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftName := strings.ToLower(filtered[i].Library.Name)
		rightName := strings.ToLower(filtered[j].Library.Name)
		if leftName != rightName {
			return leftName < rightName
		}
		if filtered[i].Library.Name != filtered[j].Library.Name {
			return filtered[i].Library.Name < filtered[j].Library.Name
		}
		return filtered[i].Library.ID < filtered[j].Library.ID
	})
	ordered := make([]string, 0, len(filtered))
	byID := make(map[string]ToolLibrary, len(filtered))
	for _, library := range filtered {
		ordered = append(ordered, library.Library.ID)
		byID[library.Library.ID] = library
	}
	deadline := now.Add(DefaultToolHandleTTL)
	if scope.mode == toolScopeWeb && scope.webExpires.Before(deadline) {
		deadline = scope.webExpires
	}
	state := libraryCursorState{
		Version: 1, QueryDigest: queryDigest, Ordered: ordered, Offset: 0,
		Deadline: deadline.Format(time.RFC3339Nano),
	}
	return scope.pageFromSnapshot(ctx, state, keyword, space, limit, deadline, byID)
}

func (scope *ToolScope) pageFromSnapshot(
	ctx context.Context,
	state libraryCursorState,
	keyword, space string,
	limit int,
	deadline time.Time,
	byID map[string]ToolLibrary,
) (*ToolLibraryPage, error) {
	page := &ToolLibraryPage{Items: []ToolLibrary{}}
	nextOffset := state.Offset
	used := 0
	emitted := 0
	for index := state.Offset; index < len(state.Ordered); index++ {
		id := state.Ordered[index]
		library, live := byID[id]
		if !live || !matchesToolLibraryQuery(library, keyword, space) {
			nextOffset = index + 1
			continue
		}
		cost := toolLibraryTextCost(library)
		if emitted > 0 && used+cost > 2000 {
			page.Truncated = true
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, library)
		used += cost
		emitted++
		nextOffset = index + 1
		if emitted >= limit {
			for _, remainingID := range state.Ordered[index+1:] {
				if remaining, ok := byID[remainingID]; ok && matchesToolLibraryQuery(remaining, keyword, space) {
					page.HasMore = true
					break
				}
			}
			break
		}
	}
	if !page.HasMore && nextOffset < len(state.Ordered) {
		for _, remainingID := range state.Ordered[nextOffset:] {
			if remaining, ok := byID[remainingID]; ok && matchesToolLibraryQuery(remaining, keyword, space) {
				page.HasMore = true
				break
			}
		}
	}
	if !page.HasMore {
		return page, nil
	}
	state.Offset = nextOffset
	state.Deadline = deadline.Format(time.RFC3339Nano)
	encoded, err := json.Marshal(state)
	if err != nil {
		return nil, scopeUnavailable()
	}
	ttl := deadline.Sub(scope.service.now().UTC())
	if ttl <= 0 {
		return nil, toolResourceUnavailable()
	}
	issued, err := scope.IssueHandle(ctx, ToolHandleSpec{Kind: ToolHandleCursor, State: encoded}, ttl)
	if err != nil {
		return nil, err
	}
	page.NextCursor = issued.Token
	return page, nil
}

func toolResourceUnavailable() error {
	return apperrors.NewBadRequestError("资源不可用，请重新列库").
		WithDetails(map[string]string{"reason": "resource_unavailable"})
}
