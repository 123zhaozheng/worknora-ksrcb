package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	connectionScopeBank = "bank"
	connectionLocalName = "本地"
)

type modelConnection struct {
	ID            string     `gorm:"column:id;primaryKey"`
	Scope         string     `gorm:"column:scope"`
	TenantID      *uint64    `gorm:"column:tenant_id"`
	Provider      string     `gorm:"column:provider"`
	DisplayName   string     `gorm:"column:display_name"`
	BaseURL       string     `gorm:"column:base_url"`
	Enabled       bool       `gorm:"column:enabled"`
	KeySetAt      *time.Time `gorm:"column:key_set_at"`
	KeyCiphertext string     `gorm:"column:key_ciphertext" json:"-"`
	LastFetchAt   *time.Time `gorm:"column:last_fetch_at"`
	CreatedBy     string     `gorm:"column:created_by"`
	UpdatedBy     string     `gorm:"column:updated_by"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
	DeletedAt     *time.Time `gorm:"column:deleted_at"`
}

func (modelConnection) TableName() string { return "bank_model_connection" }

type modelConnectionMember struct {
	ModelID      string `gorm:"column:model_id;primaryKey"`
	ConnectionID string `gorm:"column:connection_id"`
}

func (modelConnectionMember) TableName() string { return "bank_model_connection_member" }

type modelProfile struct {
	ModelID     string    `gorm:"column:model_id;primaryKey"`
	Temperature *float64  `gorm:"column:temperature"`
	TopP        *float64  `gorm:"column:top_p"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

func (modelProfile) TableName() string { return "bank_model_profile" }

type connectionModelCheck struct {
	OK        bool      `json:"ok"`
	At        time.Time `json:"at"`
	LatencyMS int64     `json:"latency_ms"`
}

type connectionModelUsage struct {
	Libraries  int64    `json:"libraries"`
	DefaultFor []string `json:"default_for"`
}

type connectionModelView struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	DisplayName     string                `json:"display_name"`
	Type            types.ModelType       `json:"type"`
	Dimension       int                   `json:"dimension,omitempty"`
	ContextWindow   int                   `json:"context_window,omitempty"`
	MaxOutputTokens int                   `json:"max_output_tokens,omitempty"`
	Temperature     *float64              `json:"temperature,omitempty"`
	TopP            *float64              `json:"top_p,omitempty"`
	Status          types.ModelStatus     `json:"status"`
	Check           *connectionModelCheck `json:"check,omitempty"`
	Usage           connectionModelUsage  `json:"usage"`
	LockedFields    []string              `json:"locked_fields"`
	Deletable       bool                  `json:"deletable"`
}

type modelConnectionView struct {
	ID            string                `json:"id"`
	Scope         string                `json:"scope"`
	Provider      string                `json:"provider"`
	DisplayName   string                `json:"display_name"`
	BaseURL       string                `json:"base_url"`
	ModelsURL     string                `json:"models_url"`
	Enabled       bool                  `json:"enabled"`
	KeyConfigured bool                  `json:"key_configured"`
	KeySetAt      *time.Time            `json:"key_set_at,omitempty"`
	LastFetchAt   *time.Time            `json:"last_fetch_at,omitempty"`
	Editable      bool                  `json:"editable"`
	Deletable     bool                  `json:"deletable"`
	Locked        bool                  `json:"locked"`
	Models        []connectionModelView `json:"models"`
}

type mcInUseLibrary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Documents int64  `json:"documents"`
}

type mcInUseConflict struct {
	Code      string           `json:"code"`
	Message   string           `json:"message"`
	Libraries []mcInUseLibrary `json:"libraries"`
	Total     int              `json:"total"`
}

func (e *mcInUseConflict) Error() string { return e.Message }

type mcAffectedModel struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Type        types.ModelType `json:"type"`
}

type mcConfirmationRequired struct {
	Affected []mcAffectedModel
	Mismatch bool
}

func (e *mcConfirmationRequired) Error() string {
	if e.Mismatch {
		return "确认清单与当前将同步密钥的模型清单不一致，请刷新后重新确认"
	}
	return "请确认将同步密钥的模型清单"
}

type credentialSyncResult struct {
	ModelID     string `json:"model_id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
	Retryable   bool   `json:"retryable,omitempty"`
}

type modelConnectionUpdateView struct {
	*modelConnectionView
	RequiresConfirmation bool                   `json:"requires_confirmation"`
	CredentialModels     []mcAffectedModel      `json:"credential_models,omitempty"`
	Models               []mcAffectedModel      `json:"models,omitempty"`
	Results              []credentialSyncResult `json:"results,omitempty"`
	Failed               []credentialSyncResult `json:"failed,omitempty"`
	SyncResults          []credentialSyncResult `json:"sync_results,omitempty"`
}

type mcUsageLibrary struct {
	ID               string `json:"-"`
	Name             string `json:"-"`
	Space            string `json:"-"`
	EmbeddingModelID string `json:"-"`
	Documents        int64  `json:"-"`
}

type mcWorkspaceBinding struct {
	ID       uint64   `json:"id"`
	Name     string   `json:"name"`
	Bindings []string `json:"bindings"`
}

type mcUsageData struct {
	Libraries     map[string][]mcUsageLibrary
	KnownCount    map[string]int64
	DefaultFor    map[string][]string
	Memory        map[string][]mcWorkspaceBinding
	ChatHistory   map[string][]mcWorkspaceBinding
	WorkspaceDef  map[string][]mcWorkspaceBinding
	UsedEmbedding map[string]bool
}

var modelConnectionBackfillMu sync.Mutex

type mcFailedSyncState struct {
	failedIDs []string
	key       string
}

var mcFailedSyncMu sync.Mutex
var mcFailedSync = map[string]mcFailedSyncState{}

func mcSetFailedSync(connectionID string, failedIDs []string, key string) {
	mcFailedSyncMu.Lock()
	defer mcFailedSyncMu.Unlock()
	if len(failedIDs) == 0 {
		delete(mcFailedSync, connectionID)
		return
	}
	mcFailedSync[connectionID] = mcFailedSyncState{failedIDs: append([]string{}, failedIDs...), key: key}
}

func mcGetFailedSync(connectionID string) (mcFailedSyncState, bool) {
	mcFailedSyncMu.Lock()
	defer mcFailedSyncMu.Unlock()
	state, ok := mcFailedSync[connectionID]
	if !ok {
		return mcFailedSyncState{}, false
	}
	state.failedIDs = append([]string{}, state.failedIDs...)
	return state, true
}

func mcDeleteFailedSync(connectionID string) {
	mcSetFailedSync(connectionID, nil, "")
}

func mcModelContext(ctx context.Context, actor Actor) context.Context {
	ctx = types.WithExecutionTenant(ctx, actor.TenantID)
	return context.WithValue(ctx, types.SystemAdminContextKey, true)
}

func mcCanonicalBase(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func mcEncryptConnectionKey(key string) (string, error) {
	aesKey := utils.GetAESKey()
	if aesKey == nil {
		return "", invalid("SYSTEM_AES_KEY 未配置或长度不是 32 字节，无法加密保存连接密钥")
	}
	ciphertext, err := utils.EncryptAESGCM(key, aesKey)
	if err != nil {
		return "", ErrUnavailable
	}
	return ciphertext, nil
}

func mcDecryptConnectionKey(ciphertext string) (string, bool) {
	if !strings.HasPrefix(ciphertext, utils.EncPrefix) {
		return "", false
	}
	plain, err := utils.DecryptStoredSecret(ciphertext)
	if err != nil || plain == "" {
		return "", false
	}
	return plain, true
}

// mcGroupBase mirrors the frontend groupConnections key baseUrl.trim().
func mcGroupBase(raw string) string { return strings.TrimSpace(raw) }

func mcConnectionAddressLabel(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return "默认连接"
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return "自定义连接"
	}
	return u.Host
}

func mcConnectionReadOnly(conn *modelConnection, models []types.Model) bool {
	if strings.EqualFold(strings.TrimSpace(conn.Provider), "ollama") {
		if len(models) == 0 {
			return conn.BaseURL == ""
		}
		for i := range models {
			if models[i].Source != types.ModelSourceLocal {
				return false
			}
		}
		return true
	}
	return false
}

func mcConnectionHasCredential(model *types.Model) bool {
	if model == nil {
		return false
	}
	params := model.Parameters
	if strings.TrimSpace(params.APIKey) != "" || strings.TrimSpace(params.AppSecret) != "" {
		return true
	}
	for key := range dto.SecretExtraConfigKeys(params.Provider, params.BaseURL) {
		if strings.TrimSpace(params.ExtraConfig[key]) != "" {
			return true
		}
	}
	return false
}

func mcValidateConnectionBase(raw string) (string, error) {
	base := mcCanonicalBase(raw)
	if base == "" {
		return "", invalid("请填写服务地址")
	}
	if discoveryApprovedOnly() {
		gateways, _ := discoveryGateways()
		for _, gateway := range gateways {
			if base == gateway.BaseURL {
				return base, nil
			}
		}
		return "", invalid("当前部署仅允许已登记的服务地址")
	}
	if !validDiscoveryBase(base) {
		return "", invalid("服务地址无效或不在出站访问策略内，请填写不含 /models 的服务前缀")
	}
	return base, nil
}

func mcValidProvider(provider string) string {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return "generic"
	}
	for _, r := range provider {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return ""
		}
	}
	if len(provider) > 64 {
		return ""
	}
	return provider
}

type mcBackfillModel struct {
	ID         string
	Source     string
	Parameters string
}

type mcBackfillGroup struct {
	key      string
	provider string
	baseURL  string
	display  string
	source   string
	readonly bool
	models   []mcBackfillModel
}

// Only group bank-visible models. There is no reliable per-model creator on
// legacy rows: matching a tenant or endpoint is not authority to share a key.
// Keep old bindings intact, but never offer those rows in a new connection.
func (s *Service) ensureModelConnections(ctx context.Context) error {
	modelConnectionBackfillMu.Lock()
	defer modelConnectionBackfillMu.Unlock()
	if s.db == nil {
		return ErrUnavailable
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		var rows []mcBackfillModel
		if err := tx.Table("models").
			Where("deleted_at IS NULL AND is_builtin = ?", true).
			Select("id, source, parameters").
			Order("id").Scan(&rows).Error; err != nil {
			return err
		}
		var existingConnections []modelConnection
		if err := tx.Where("deleted_at IS NULL AND scope = ? AND tenant_id IS NULL", connectionScopeBank).Find(&existingConnections).Error; err != nil {
			return err
		}
		type connKey struct{ provider, baseURL string }
		byKey := map[connKey]*modelConnection{}
		for i := range existingConnections {
			c := &existingConnections[i]
			byKey[connKey{c.Provider, c.BaseURL}] = c
		}
		var members []modelConnectionMember
		if err := tx.Find(&members).Error; err != nil {
			return err
		}
		assigned := make(map[string]bool, len(members))
		for _, m := range members {
			assigned[m.ModelID] = true
		}
		groups := map[string]*mcBackfillGroup{}
		for _, row := range rows {
			if assigned[row.ID] {
				continue
			}
			var raw struct {
				Provider string `json:"provider"`
				BaseURL  string `json:"base_url"`
			}
			_ = json.Unmarshal([]byte(row.Parameters), &raw)
			provider := strings.TrimSpace(raw.Provider)
			if provider == "" {
				provider = "generic"
			}
			base := mcGroupBase(raw.BaseURL)
			local := row.Source == string(types.ModelSourceLocal)
			groupProvider, groupBase := provider, base
			if local {
				groupProvider, groupBase = "ollama", ""
				provider = "ollama"
			}
			key := fmt.Sprintf("%s|%s|%s", provider, row.Source, base)
			if local {
				key = "local"
			}
			g := groups[key]
			if g == nil {
				g = &mcBackfillGroup{key: key, provider: groupProvider,
					baseURL: groupBase, source: row.Source, readonly: local}
				if local {
					g.provider = "ollama"
				}
				groups[key] = g
			}
			g.models = append(g.models, row)
		}
		keys := make([]string, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		labelCounts := map[string]int{}
		for _, key := range keys {
			g := groups[key]
			if g.readonly {
				g.display = connectionLocalName
			} else {
				host := mcConnectionAddressLabel(g.baseURL)
				labelKey := g.provider + "\x00" + g.source + "\x00" + host
				labelCounts[labelKey]++
				g.display = host
				if labelCounts[labelKey] > 1 {
					g.display = fmt.Sprintf("%s · 连接 %d", host, labelCounts[labelKey])
				}
			}
			if utf8.RuneCountInString(g.display) > 100 {
				g.display = string([]rune(g.display)[:100])
			}
			existing := byKey[connKey{g.provider, g.baseURL}]
			connID := ""
			if existing != nil {
				connID = existing.ID
			} else {
				now := s.now().UTC()
				conn := modelConnection{
					ID: uuid.NewString(), Scope: connectionScopeBank, Provider: g.provider,
					DisplayName: g.display, BaseURL: g.baseURL, Enabled: true,
					CreatedBy: "system", UpdatedBy: "system", CreatedAt: now, UpdatedAt: now,
				}
				if err := tx.Create(&conn).Error; err != nil {
					return err
				}
				byKey[connKey{g.provider, g.baseURL}] = &conn
				connID = conn.ID
			}
			for _, row := range g.models {
				if assigned[row.ID] {
					continue
				}
				if err := tx.Create(&modelConnectionMember{ModelID: row.ID, ConnectionID: connID}).Error; err != nil {
					return err
				}
				assigned[row.ID] = true
			}
		}
		return nil
	})
}

func (s *Service) loadConnectionModels(db *gorm.DB, connID string) ([]types.Model, error) {
	var ids []string
	if err := db.Table("bank_model_connection_member").Where("connection_id = ?", connID).
		Pluck("model_id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []types.Model{}, nil
	}
	var models []types.Model
	if err := db.Where("id IN ? AND is_builtin = ?", ids, true).Order("id").Find(&models).Error; err != nil {
		return nil, err
	}
	return models, nil
}

func (s *Service) loadAllConnectionModels(db *gorm.DB, connIDs []string) (map[string][]types.Model, error) {
	out := map[string][]types.Model{}
	if len(connIDs) == 0 {
		return out, nil
	}
	var members []modelConnectionMember
	if err := db.Where("connection_id IN ?", connIDs).Find(&members).Error; err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(members))
	seen := map[string]bool{}
	for _, m := range members {
		if !seen[m.ModelID] {
			seen[m.ModelID] = true
			ids = append(ids, m.ModelID)
		}
	}
	var models []types.Model
	if err := db.Where("id IN ? AND is_builtin = ?", ids, true).Order("id").Find(&models).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]types.Model, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	for _, member := range members {
		if m, ok := byID[member.ModelID]; ok {
			out[member.ConnectionID] = append(out[member.ConnectionID], m)
		}
	}
	for id := range out {
		sort.Slice(out[id], func(i, j int) bool {
			a, b := out[id][i], out[id][j]
			if a.Type != b.Type {
				return a.Type < b.Type
			}
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.ID < b.ID
		})
	}
	return out, nil
}

func mcEffectiveDefaults(ctx context.Context, db *gorm.DB) (modelDefaults, error) {
	var policy modelPolicy
	if err := db.Table("bank_model_policy").Where("id=1").Take(&policy).Error; err != nil {
		return modelDefaults{}, err
	}
	if policy.Revision > 0 {
		return policy.Defaults, nil
	}
	var rows []struct {
		ID   string
		Type types.ModelType
	}
	if err := db.Table("models").Where("is_builtin=? AND is_default=? AND deleted_at IS NULL AND status=?",
		true, true, types.ModelStatusActive).Select("id, type").Find(&rows).Error; err != nil {
		return modelDefaults{}, err
	}
	grouped := map[types.ModelType][]string{}
	for _, row := range rows {
		grouped[row.Type] = append(grouped[row.Type], row.ID)
	}
	unique := func(kind types.ModelType) string {
		if len(grouped[kind]) == 1 {
			return grouped[kind][0]
		}
		return ""
	}
	return modelDefaults{
		Text: unique(types.ModelTypeKnowledgeQA), Embedding: unique(types.ModelTypeEmbedding), Rerank: unique(types.ModelTypeRerank),
	}, nil
}

func mcParseMemoryConfig(raw *string) *types.MemoryConfig {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var cfg types.MemoryConfig
	if json.Unmarshal([]byte(*raw), &cfg) != nil {
		return nil
	}
	return &cfg
}

func mcParseChatHistory(raw *string) *types.ChatHistoryConfig {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var cfg types.ChatHistoryConfig
	if json.Unmarshal([]byte(*raw), &cfg) != nil {
		return nil
	}
	return &cfg
}

func mcParseDefaultSettings(raw *string) *types.DefaultSettings {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var cfg types.DefaultSettings
	if json.Unmarshal([]byte(*raw), &cfg) != nil {
		return nil
	}
	return &cfg
}

func mcAddWorkspaceBinding(m map[string][]mcWorkspaceBinding, modelID string, workspaceID uint64, name, binding string) {
	items := m[modelID]
	for i := range items {
		if items[i].ID == workspaceID {
			for _, existing := range items[i].Bindings {
				if existing == binding {
					return
				}
			}
			items[i].Bindings = append(items[i].Bindings, binding)
			m[modelID] = items
			return
		}
	}
	m[modelID] = append(items, mcWorkspaceBinding{ID: workspaceID, Name: name, Bindings: []string{binding}})
}

func (s *Service) loadConnectionUsageData(ctx context.Context, db *gorm.DB, modelIDs []string) (*mcUsageData, error) {
	data := &mcUsageData{
		Libraries: map[string][]mcUsageLibrary{}, KnownCount: map[string]int64{},
		DefaultFor: map[string][]string{}, Memory: map[string][]mcWorkspaceBinding{},
		ChatHistory: map[string][]mcWorkspaceBinding{}, WorkspaceDef: map[string][]mcWorkspaceBinding{},
		UsedEmbedding: map[string]bool{},
	}
	if len(modelIDs) == 0 {
		return data, nil
	}
	modelSet := map[string]bool{}
	for _, id := range modelIDs {
		modelSet[id] = true
	}
	defaults, err := mcEffectiveDefaults(ctx, db)
	if err != nil {
		return nil, err
	}
	slots := []struct {
		key string
		id  string
	}{{"text", defaults.Text}, {"embedding", defaults.Embedding}, {"rerank", defaults.Rerank}}
	for _, slot := range slots {
		if modelSet[slot.id] {
			data.DefaultFor[slot.id] = append(data.DefaultFor[slot.id], slot.key)
		}
	}
	if defaults.Embedding != "" {
		data.UsedEmbedding[defaults.Embedding] = true
	}

	var deptTenants []uint64
	if err := db.Table("bank_departments").Where("tenant_id IS NOT NULL").Pluck("tenant_id", &deptTenants).Error; err != nil {
		return nil, err
	}
	deptSet := map[uint64]bool{}
	for _, id := range deptTenants {
		deptSet[id] = true
	}
	type kbUsageRow struct {
		ID               string
		Name             string
		TenantID         uint64
		EmbeddingModelID string
		SummaryModelID   string
	}
	var kbs []kbUsageRow
	if err := db.Table("knowledge_bases").
		Where("deleted_at IS NULL AND is_temporary = ? AND (embedding_model_id IN ? OR summary_model_id IN ?)", false, modelIDs, modelIDs).
		Select("id, name, tenant_id, embedding_model_id, summary_model_id").Find(&kbs).Error; err != nil {
		return nil, err
	}
	kbIDs := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		kbIDs = append(kbIDs, kb.ID)
	}
	docCounts := map[string]int64{}
	if len(kbIDs) > 0 {
		var counts []struct {
			KnowledgeBaseID string
			Count           int64
		}
		if err := db.Table("knowledges").Where("deleted_at IS NULL AND knowledge_base_id IN ?", kbIDs).
			Select("knowledge_base_id, COUNT(*) AS count").Group("knowledge_base_id").Scan(&counts).Error; err != nil {
			return nil, err
		}
		for _, c := range counts {
			docCounts[c.KnowledgeBaseID] = c.Count
		}
	}
	plazaKBs := map[string]bool{}
	if len(kbIDs) > 0 {
		var plazaIDs []string
		if err := db.Table("bank_kb_grants").Where("subject_type = ? AND kb_id IN ?", SubjectPlaza, kbIDs).
			Distinct("kb_id").Pluck("kb_id", &plazaIDs).Error; err != nil {
			return nil, err
		}
		for _, id := range plazaIDs {
			plazaKBs[id] = true
		}
	}
	spaceOf := func(kb kbUsageRow) string {
		if deptSet[kb.TenantID] {
			return SpaceDepartment
		}
		if plazaKBs[kb.ID] {
			return SpacePlaza
		}
		return SpacePersonal
	}
	for _, kb := range kbs {
		space := spaceOf(kb)
		lib := mcUsageLibrary{ID: kb.ID, Name: kb.Name, Space: space, EmbeddingModelID: kb.EmbeddingModelID,
			Documents: docCounts[kb.ID]}
		if modelSet[kb.EmbeddingModelID] {
			data.Libraries[kb.EmbeddingModelID] = append(data.Libraries[kb.EmbeddingModelID], lib)
			data.UsedEmbedding[kb.EmbeddingModelID] = true
		}
		if modelSet[kb.SummaryModelID] && kb.SummaryModelID != kb.EmbeddingModelID {
			libCopy := lib
			libCopy.EmbeddingModelID = kb.EmbeddingModelID
			data.Libraries[kb.SummaryModelID] = append(data.Libraries[kb.SummaryModelID], libCopy)
		}
		if modelSet[kb.SummaryModelID] && kb.SummaryModelID == kb.EmbeddingModelID {
			// already appended once above
		}
	}
	var knowledgeCounts []struct {
		EmbeddingModelID string
		Count            int64
	}
	if err := db.Table("knowledges").Where("deleted_at IS NULL AND embedding_model_id IN ?", modelIDs).
		Select("embedding_model_id, COUNT(*) AS count").Group("embedding_model_id").Scan(&knowledgeCounts).Error; err != nil {
		return nil, err
	}
	for _, item := range knowledgeCounts {
		data.KnownCount[item.EmbeddingModelID] = item.Count
		if item.Count > 0 {
			data.UsedEmbedding[item.EmbeddingModelID] = true
		}
	}
	if db.Migrator().HasTable("tenants") {
		var tenants []struct {
			ID                uint64
			Name              string
			MemoryConfig      *string
			ChatHistoryConfig *string
			DefaultSettings   *string
		}
		if err := db.Raw("SELECT id, name, CAST(memory_config AS TEXT) AS memory_config, CAST(chat_history_config AS TEXT) AS chat_history_config, CAST(default_settings AS TEXT) AS default_settings FROM tenants WHERE deleted_at IS NULL").
			Scan(&tenants).Error; err != nil {
			return nil, err
		}
		for _, tenant := range tenants {
			if cfg := mcParseMemoryConfig(tenant.MemoryConfig); cfg != nil {
				if cfg.EmbeddingModelID != "" && modelSet[cfg.EmbeddingModelID] {
					mcAddWorkspaceBinding(data.Memory, cfg.EmbeddingModelID, tenant.ID, tenant.Name, "embedding_model")
					data.UsedEmbedding[cfg.EmbeddingModelID] = true
				}
				if cfg.ExtractModelID != "" && modelSet[cfg.ExtractModelID] {
					mcAddWorkspaceBinding(data.Memory, cfg.ExtractModelID, tenant.ID, tenant.Name, "extract_model")
					data.UsedEmbedding[cfg.ExtractModelID] = true
				}
			}
			if cfg := mcParseChatHistory(tenant.ChatHistoryConfig); cfg != nil && cfg.EmbeddingModelID != "" && modelSet[cfg.EmbeddingModelID] {
				mcAddWorkspaceBinding(data.ChatHistory, cfg.EmbeddingModelID, tenant.ID, tenant.Name, "chat_history")
				data.UsedEmbedding[cfg.EmbeddingModelID] = true
			}
			if cfg := mcParseDefaultSettings(tenant.DefaultSettings); cfg != nil {
				pairs := []struct{ id, binding string }{
					{cfg.ChatModelID, "chat_model"}, {cfg.UtilityModelID, "utility_model"},
					{cfg.EmbeddingModelID, "embedding_model"}, {cfg.RerankModelID, "rerank_model"},
					{cfg.VLMModelID, "vlm_model"}, {cfg.ASRModelID, "asr_model"},
				}
				for _, pair := range pairs {
					if pair.id != "" && modelSet[pair.id] {
						mcAddWorkspaceBinding(data.WorkspaceDef, pair.id, tenant.ID, tenant.Name, pair.binding)
					}
				}
			}
		}
	}
	// Ensure deterministic workspace binding order.
	for _, m := range []map[string][]mcWorkspaceBinding{data.Memory, data.ChatHistory, data.WorkspaceDef} {
		for id := range m {
			sort.Slice(m[id], func(i, j int) bool { return m[id][i].ID < m[id][j].ID })
		}
	}
	return data, nil
}

func mcLockedFields(model *types.Model, usage *mcUsageData) []string {
	if model.Type == types.ModelTypeEmbedding && usage.UsedEmbedding[model.ID] {
		return []string{"name", "base_url", "dimension", "provider", "spec", "source"}
	}
	return []string{}
}

func mcInUseLibraryRefs(libs []mcUsageLibrary) []mcInUseLibrary {
	out := make([]mcInUseLibrary, 0, len(libs))
	seen := map[string]bool{}
	for _, lib := range libs {
		if seen[lib.ID] {
			continue
		}
		seen[lib.ID] = true
		out = append(out, mcInUseLibrary{ID: lib.ID, Name: lib.Name, Documents: lib.Documents})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func mcInUseConflictFor(modelID, code, message string, usage *mcUsageData) *mcInUseConflict {
	libs := mcInUseLibraryRefs(usage.Libraries[modelID])
	return &mcInUseConflict{Code: code, Message: message, Libraries: libs, Total: len(libs)}
}

func (s *Service) mcBuildConnectionViews(ctx context.Context, conns []modelConnection) ([]modelConnectionView, error) {
	db := s.db.WithContext(ctx)
	connIDs := make([]string, 0, len(conns))
	for _, c := range conns {
		connIDs = append(connIDs, c.ID)
	}
	modelsByConn, err := s.loadAllConnectionModels(db, connIDs)
	if err != nil {
		return nil, err
	}
	modelIDs := []string{}
	seenModel := map[string]bool{}
	for _, list := range modelsByConn {
		for i := range list {
			if !seenModel[list[i].ID] {
				seenModel[list[i].ID] = true
				modelIDs = append(modelIDs, list[i].ID)
			}
		}
	}
	usage, err := s.loadConnectionUsageData(ctx, db, modelIDs)
	if err != nil {
		return nil, err
	}
	profiles := map[string]modelProfile{}
	if len(modelIDs) > 0 {
		var rows []modelProfile
		if err := db.Where("model_id IN ?", modelIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, p := range rows {
			profiles[p.ModelID] = p
		}
	}
	checks := map[string]modelCheck{}
	if len(modelIDs) > 0 {
		var rows []modelCheck
		if err := db.Where("model_id IN ?", modelIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, c := range rows {
			checks[c.ModelID] = c
		}
	}
	views := make([]modelConnectionView, 0, len(conns))
	for i := range conns {
		conn := &conns[i]
		list := modelsByConn[conn.ID]
		view := modelConnectionView{
			ID: conn.ID, Scope: conn.Scope, Provider: conn.Provider, DisplayName: conn.DisplayName,
			BaseURL: conn.BaseURL, Enabled: conn.Enabled, KeySetAt: conn.KeySetAt, LastFetchAt: conn.LastFetchAt,
			Editable: !mcConnectionReadOnly(conn, list), Models: []connectionModelView{},
		}
		view.Deletable = view.Editable
		if conn.BaseURL != "" {
			view.ModelsURL = mcCanonicalBase(conn.BaseURL) + "/models"
		}
		if _, ok := mcDecryptConnectionKey(conn.KeyCiphertext); ok {
			view.KeyConfigured = true
		}
		for j := range list {
			model := &list[j]
			if mcConnectionHasCredential(model) {
				view.KeyConfigured = true
			}
			locked := mcLockedFields(model, usage)
			if len(locked) > 0 {
				view.Locked = true
			}
			item := connectionModelView{
				ID: model.ID, Name: model.Name, DisplayName: model.DisplayName, Type: model.Type,
				Status: model.Status, LockedFields: locked, Deletable: view.Editable && model.ManagedBy == types.BankModelManagedBy,
				Usage: connectionModelUsage{Libraries: int64(len(usage.Libraries[model.ID])), DefaultFor: append([]string{}, usage.DefaultFor[model.ID]...)},
			}
			view.Deletable = view.Deletable && item.Deletable
			if item.Usage.DefaultFor == nil {
				item.Usage.DefaultFor = []string{}
			}
			if model.Type == types.ModelTypeEmbedding {
				item.Dimension = model.Parameters.EmbeddingParameters.Dimension
			}
			item.ContextWindow = model.Parameters.ContextWindow
			item.MaxOutputTokens = model.Parameters.MaxOutputTokens
			if p, ok := profiles[model.ID]; ok {
				item.Temperature = p.Temperature
				item.TopP = p.TopP
			}
			if check, ok := checks[model.ID]; ok && check.ModelVersion == model.UpdatedAt.UnixMicro() {
				item.Check = &connectionModelCheck{OK: check.OK, At: check.At, LatencyMS: check.LatencyMS}
			}
			view.Models = append(view.Models, item)
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *Service) listModelConnections(ctx context.Context, actor Actor) ([]modelConnectionView, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return nil, ErrUnavailable
	}
	db := s.db.WithContext(ctx)
	var conns []modelConnection
	q := db.Where("deleted_at IS NULL AND scope = ? AND tenant_id IS NULL", connectionScopeBank)
	if err := q.Find(&conns).Error; err != nil {
		return nil, err
	}
	sort.Slice(conns, func(i, j int) bool {
		if conns[i].Enabled != conns[j].Enabled {
			return conns[i].Enabled
		}
		if conns[i].DisplayName != conns[j].DisplayName {
			return conns[i].DisplayName < conns[j].DisplayName
		}
		return conns[i].ID < conns[j].ID
	})
	views, err := s.mcBuildConnectionViews(ctx, conns)
	if err != nil {
		return nil, err
	}
	return views, nil
}

func (s *Service) findConnectionForAdmin(ctx context.Context, actor Actor, id string) (*modelConnection, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	var conn modelConnection
	err := s.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).Take(&conn).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if conn.Scope != connectionScopeBank || conn.TenantID != nil {
		return nil, ErrNotFound
	}
	return &conn, nil
}

func (s *Service) connectionModels(ctx context.Context, connID string) ([]types.Model, error) {
	return s.loadConnectionModels(s.db.WithContext(ctx), connID)
}

func (s *Service) connectionStoredKey(conn *modelConnection, models []types.Model) string {
	want := mcCanonicalBase(conn.BaseURL)
	if want == "" {
		return ""
	}
	sorted := append([]types.Model{}, models...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	for i := range sorted {
		if mcCanonicalBase(sorted[i].Parameters.BaseURL) != want {
			continue
		}
		if key := strings.TrimSpace(sorted[i].Parameters.APIKey); key != "" {
			return sorted[i].Parameters.APIKey
		}
	}
	if key, ok := mcDecryptConnectionKey(conn.KeyCiphertext); ok {
		return key
	}
	return ""
}

func (s *Service) connectionViewByID(ctx context.Context, connID string) (*modelConnectionView, error) {
	var conns []modelConnection
	if err := s.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", connID).Find(&conns).Error; err != nil {
		return nil, err
	}
	if len(conns) == 0 {
		return nil, ErrNotFound
	}
	views, err := s.mcBuildConnectionViews(ctx, conns)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, ErrNotFound
	}
	return &views[0], nil
}

func (s *Service) requireConnectionAudit() error {
	if s.search == nil || s.search.audit == nil {
		return ErrUnavailable
	}
	return nil
}

func (s *Service) connectionAudit(ctx context.Context, tx *gorm.DB, actor Actor, action, targetID string, details map[string]any) error {
	return s.policyAudit(ctx, tx, actor, types.AuditAction(action), targetID, details)
}

func (s *Service) failConnectionUse(c *gin.Context, err error) {
	var conflict *mcInUseConflict
	if errors.As(err, &conflict) {
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{
			"success": false, "message": conflict.Message, "code": conflict.Code,
			"libraries": conflict.Libraries, "total": conflict.Total,
			"data": gin.H{"code": conflict.Code, "libraries": conflict.Libraries, "total": conflict.Total},
		})
		return
	}
	var confirm *mcConfirmationRequired
	if errors.As(err, &confirm) {
		code := "confirm_models_required"
		message := confirm.Error()
		if confirm.Mismatch {
			code = "confirm_models_mismatch"
		}
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{
			"success": false, "message": message, "code": code,
			"models": confirm.Affected, "affected_models": confirm.Affected,
			"data": gin.H{"requires_confirmation": true, "code": code, "models": confirm.Affected},
		})
		return
	}
	fail(c, err)
}

func (s *Service) registerModelConnections(g *gin.RouterGroup) {
	admin := func(c *gin.Context) {
		if _, err := s.systemAdmin(s.db.WithContext(c.Request.Context()), actorOf(c)); err != nil {
			fail(c, err)
			return
		}
		c.Next()
	}
	g.GET("/admin/model-connections", admin, s.handleListModelConnections)
	g.POST("/admin/model-connections", admin, s.handleCreateModelConnection)
	g.PUT("/admin/model-connections/:id", admin, s.handleUpdateModelConnection)
	g.DELETE("/admin/model-connections/:id", admin, s.handleDeleteModelConnection)
	g.POST("/admin/model-connections/:id/discover", admin, s.handleDiscoverConnectionModels)
	g.POST("/admin/model-connections/:id/candidate-check", admin, s.handleConnectionCandidateCheck)
	g.POST("/admin/model-connections/:id/models", admin, s.handleAddConnectionModels)
	g.PATCH("/admin/models/:id", admin, s.handlePatchAdminModel)
	g.DELETE("/admin/models/:id", admin, s.handleDeleteAdminModel)
	g.GET("/admin/models/:id/usage", admin, s.handleAdminModelUsage)
}

func (s *Service) handleListModelConnections(c *gin.Context) {
	views, err := s.listModelConnections(c.Request.Context(), actorOf(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, views)
}

type mcConnectionCreateInput struct {
	Scope       string `json:"scope"`
	Provider    string `json:"provider"`
	DisplayName string `json:"display_name"`
	BaseURL     string `json:"base_url"`
	Enabled     *bool  `json:"enabled"`
	APIKey      string `json:"api_key"`
}

func (s *Service) createModelConnection(ctx context.Context, actor Actor, input mcConnectionCreateInput) (*modelConnectionView, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if err := s.requireConnectionAudit(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.DisplayName)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, invalid("请填写不超过 100 个字符的连接名称")
	}
	provider := mcValidProvider(input.Provider)
	if provider == "" {
		return nil, invalid("服务商标识无效")
	}
	base, err := mcValidateConnectionBase(input.BaseURL)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(input.APIKey)
	keyCiphertext := ""
	if key != "" {
		if len(key) > 4096 || !discoveryKey.MatchString(key) {
			return nil, invalid("请填写有效的 API Key")
		}
		keyCiphertext, err = mcEncryptConnectionKey(key)
		if err != nil {
			return nil, err
		}
	}
	if input.Scope != "" && input.Scope != connectionScopeBank {
		return nil, invalid("仅支持全行模型服务")
	}
	now := s.now().UTC()
	conn := modelConnection{
		ID: uuid.NewString(), Scope: connectionScopeBank,
		Provider: provider, DisplayName: name, BaseURL: base, Enabled: true,
		CreatedBy: actor.UserID, UpdatedBy: actor.UserID, CreatedAt: now, UpdatedAt: now,
	}
	if key != "" {
		conn.KeySetAt = &now
		conn.KeyCiphertext = keyCiphertext
	}
	if input.Enabled != nil {
		conn.Enabled = *input.Enabled
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return nil, ErrUnavailable
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if err := tx.Create(&conn).Error; err != nil {
			return err
		}
		return s.connectionAudit(ctx, tx, actor, "bank.model.connection.create", conn.ID,
			map[string]any{"count": 1, "ok": true})
	})
	if err != nil {
		return nil, err
	}
	return s.connectionViewByID(ctx, conn.ID)
}

func (s *Service) handleCreateModelConnection(c *gin.Context) {
	var input mcConnectionCreateInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if !bind(c, &input) {
		return
	}
	view, err := s.createModelConnection(c.Request.Context(), actorOf(c), input)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, view)
}

type mcConnectionUpdateInput struct {
	DisplayName   *string  `json:"display_name"`
	BaseURL       *string  `json:"base_url"`
	Enabled       *bool    `json:"enabled"`
	APIKey        *string  `json:"api_key"`
	ConfirmModels []string `json:"confirm_models"`
	RetryModels   []string `json:"retry_models"`
	OnlyModels    []string `json:"only_models"`
	OnlyFailed    bool     `json:"only_failed"`
	RetryFailed   bool     `json:"retry_failed"`
	Retry         bool     `json:"retry"`
}

func mcStringSetEqual(a, b []string) bool {
	uat := append([]string{}, a...)
	ubt := append([]string{}, b...)
	sort.Strings(uat)
	sort.Strings(ubt)
	if len(uat) != len(ubt) {
		return false
	}
	for i := range uat {
		if uat[i] != ubt[i] {
			return false
		}
	}
	return true
}

func mcAffectedModels(models []types.Model) []mcAffectedModel {
	sorted := append([]types.Model{}, models...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	out := make([]mcAffectedModel, 0, len(sorted))
	for i := range sorted {
		out = append(out, mcAffectedModel{ID: sorted[i].ID, Name: sorted[i].Name,
			DisplayName: sorted[i].DisplayName, Type: sorted[i].Type})
	}
	return out
}

func (s *Service) updateModelConnection(ctx context.Context, actor Actor, id string, input mcConnectionUpdateInput) (*modelConnectionUpdateView, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return nil, err
	}
	if (input.APIKey != nil || input.BaseURL != nil) && s.models == nil {
		return nil, ErrUnavailable
	}
	if err := s.requireConnectionAudit(); err != nil {
		return nil, err
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return nil, ErrUnavailable
	}
	conn, err := s.findConnectionForAdmin(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	models, err := s.connectionModels(ctx, conn.ID)
	if err != nil {
		return nil, err
	}
	if mcConnectionReadOnly(conn, models) {
		return nil, forbidden("本地连接为只读")
	}
	if len(models) > 0 && s.models == nil {
		return nil, ErrUnavailable
	}
	modelIDs := make([]string, 0, len(models))
	for i := range models {
		modelIDs = append(modelIDs, models[i].ID)
	}
	usage, err := s.loadConnectionUsageData(ctx, s.db.WithContext(ctx), modelIDs)
	if err != nil {
		return nil, err
	}
	updated := *conn
	updatedFields := 0
	if input.DisplayName != nil {
		name := strings.TrimSpace(*input.DisplayName)
		if name == "" || utf8.RuneCountInString(name) > 100 {
			return nil, invalid("请填写不超过 100 个字符的连接名称")
		}
		if name != updated.DisplayName {
			updated.DisplayName = name
			updatedFields++
		}
	}
	addressChanged := false
	if input.BaseURL != nil {
		base, err := mcValidateConnectionBase(*input.BaseURL)
		if err != nil {
			return nil, err
		}
		if base != mcCanonicalBase(updated.BaseURL) {
			var conflicts []*mcInUseConflict
			for i := range models {
				model := &models[i]
				if model.Type == types.ModelTypeEmbedding && usage.UsedEmbedding[model.ID] {
					conflicts = append(conflicts, mcInUseConflictFor(model.ID, "embedding_in_use",
						"连接内有被知识库使用的向量模型，不能修改连接地址；请新建连接", usage))
				}
			}
			if len(conflicts) > 0 {
				return nil, conflicts[0]
			}
			updated.BaseURL = base
			addressChanged = true
			updatedFields++
		}
	}
	if input.Enabled != nil && *input.Enabled != updated.Enabled {
		if !*input.Enabled {
			var conflict *mcInUseConflict
			for i := range models {
				model := &models[i]
				if model.Type == types.ModelTypeEmbedding && usage.UsedEmbedding[model.ID] {
					conflict = mcInUseConflictFor(model.ID, "embedding_in_use",
						"连接内有被使用的向量模型，不能禁用连接", usage)
					break
				}
				if len(usage.DefaultFor[model.ID]) > 0 && conflict == nil {
					conflict = mcInUseConflictFor(model.ID, "model_in_use",
						"连接内有全行默认模型，不能禁用连接", usage)
				}
			}
			if conflict != nil {
				return nil, conflict
			}
		}
		updated.Enabled = *input.Enabled
		updatedFields++
	}
	var syncResults []credentialSyncResult
	keyRequested := input.APIKey != nil
	newKey := ""
	keySuccesses := 0
	if keyRequested {
		newKey = strings.TrimSpace(*input.APIKey)
		if len(newKey) == 0 || len(newKey) > 4096 || !discoveryKey.MatchString(newKey) {
			return nil, invalid("请填写有效的 API Key")
		}
		if len(models) == 0 {
			keyCiphertext, encErr := mcEncryptConnectionKey(newKey)
			if encErr != nil {
				return nil, encErr
			}
			now := s.now().UTC()
			updated.KeySetAt = &now
			err = s.tx(ctx, func(tx *gorm.DB) error {
				if _, err := s.systemAdmin(tx, actor); err != nil {
					return err
				}
				if err := tx.Model(&modelConnection{}).Where("id = ? AND deleted_at IS NULL", conn.ID).
					Updates(map[string]any{
						"display_name": updated.DisplayName, "base_url": updated.BaseURL, "enabled": updated.Enabled,
						"key_set_at": now, "key_ciphertext": keyCiphertext,
						"updated_at": now, "updated_by": actor.UserID,
					}).Error; err != nil {
					return err
				}
				return s.connectionAudit(ctx, tx, actor, "bank.model.connection.update", conn.ID,
					map[string]any{"ok": true, "synced": 0, "failed": 0, "total_sync": 0})
			})
			if err != nil {
				return nil, err
			}
			mcDeleteFailedSync(conn.ID)
			view, err := s.connectionViewByID(ctx, conn.ID)
			if err != nil {
				return nil, err
			}
			return &modelConnectionUpdateView{modelConnectionView: view, CredentialModels: []mcAffectedModel{}, Models: []mcAffectedModel{}}, nil
		}
		affected := mcAffectedModels(models)
		allIDs := make([]string, 0, len(affected))
		for _, m := range affected {
			allIDs = append(allIDs, m.ID)
		}
		targetIDs := allIDs
		requestedRetry := append(append([]string{}, input.RetryModels...), input.OnlyModels...)
		retrySubset := len(requestedRetry) > 0 || (input.OnlyFailed || input.RetryFailed || input.Retry) && len(input.ConfirmModels) > 0
		if retrySubset {
			if len(requestedRetry) > 0 {
				targetIDs = append([]string{}, requestedRetry...)
			} else {
				targetIDs = append([]string{}, input.ConfirmModels...)
			}
			validSet := map[string]bool{}
			for _, modelID := range allIDs {
				validSet[modelID] = true
			}
			for _, modelID := range targetIDs {
				if !validSet[modelID] {
					return nil, invalid("重试模型不在当前连接内")
				}
			}
			if len(input.ConfirmModels) == 0 || !mcStringSetEqual(input.ConfirmModels, targetIDs) {
				return nil, &mcConfirmationRequired{Affected: affected, Mismatch: true}
			}
		} else if len(input.ConfirmModels) == 0 {
			return &modelConnectionUpdateView{
				RequiresConfirmation: true, CredentialModels: affected, Models: affected,
			}, nil
		} else if !mcStringSetEqual(input.ConfirmModels, allIDs) {
			if state, ok := mcGetFailedSync(conn.ID); ok && mcStringSetEqual(input.ConfirmModels, state.failedIDs) &&
				(newKey == state.key || state.key == "") {
				targetIDs = append([]string{}, input.ConfirmModels...)
			} else {
				return nil, &mcConfirmationRequired{Affected: affected, Mismatch: true}
			}
		}
		targetSet := map[string]bool{}
		for _, modelID := range targetIDs {
			targetSet[modelID] = true
		}
		sortedModels := append([]types.Model{}, models...)
		sort.Slice(sortedModels, func(i, j int) bool { return sortedModels[i].ID < sortedModels[j].ID })
		modelCtx := mcModelContext(ctx, actor)
		for i := range sortedModels {
			model := &sortedModels[i]
			if !targetSet[model.ID] {
				continue
			}
			keyCopy := newKey
			_, callErr := s.models.UpdateModelCredentials(modelCtx, model.ID, &keyCopy, nil)
			result := credentialSyncResult{ModelID: model.ID, Name: model.Name, DisplayName: model.DisplayName}
			if callErr != nil {
				result.OK = false
				result.Error = "更新密钥失败，可重试"
				result.Retryable = true
			} else {
				result.OK = true
				keySuccesses++
			}
			syncResults = append(syncResults, result)
		}
	}
	// Address changes are mirrored onto every member model after all conflict
	// checks succeeded. Each row update is independent upstream.
	if addressChanged {
		modelCtx := mcModelContext(ctx, actor)
		for i := range models {
			model := models[i]
			model.Parameters.BaseURL = updated.BaseURL
			if err := s.models.UpdateModel(modelCtx, &model); err != nil {
				return nil, ErrUnavailable
			}
		}
	}
	now := s.now().UTC()
	updated.UpdatedBy = actor.UserID
	updated.UpdatedAt = now
	allSyncOK := true
	failedCount := 0
	for _, result := range syncResults {
		if !result.OK {
			allSyncOK = false
			failedCount++
		}
	}
	values := map[string]any{
		"display_name": updated.DisplayName, "base_url": updated.BaseURL, "enabled": updated.Enabled,
		"updated_by": updated.UpdatedBy, "updated_at": updated.UpdatedAt,
	}
	if keyRequested && keySuccesses > 0 {
		updated.KeySetAt = &now
		values["key_set_at"] = now
	}
	if addressChanged && !keyRequested {
		values["key_ciphertext"] = ""
		if len(models) == 0 {
			values["key_set_at"] = nil
		}
	}
	if keyRequested && (addressChanged || (keySuccesses > 0 && failedCount == 0)) {
		values["key_ciphertext"] = ""
	}
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		update := tx.Model(&modelConnection{}).Where("id = ? AND deleted_at IS NULL", conn.ID).Updates(values)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrConflict
		}
		// A policy change may have won the connection lock since the
		// initial preview. Never leave an effective default disabled.
		if !updated.Enabled {
			defaults, err := mcEffectiveDefaults(ctx, tx)
			if err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&modelConnectionMember{}).Where("connection_id = ? AND model_id IN ?", conn.ID,
				[]string{defaults.Text, defaults.Embedding, defaults.Rerank}).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrConflict
			}
		}
		details := map[string]any{
			"ok": allSyncOK, "updated_fields": updatedFields,
			"synced": keySuccesses, "failed": failedCount, "total_sync": len(syncResults),
		}
		if !keyRequested {
			details["ok"] = true
		}
		return s.connectionAudit(ctx, tx, actor, "bank.model.connection.update", conn.ID, details)
	})
	if err != nil {
		return nil, err
	}
	if addressChanged {
		mcDeleteFailedSync(conn.ID)
	}
	if keyRequested && len(syncResults) > 0 {
		failedIDs := []string{}
		for _, item := range syncResults {
			if !item.OK {
				failedIDs = append(failedIDs, item.ModelID)
			}
		}
		mcSetFailedSync(conn.ID, failedIDs, newKey)
	}
	view, err := s.connectionViewByID(ctx, conn.ID)
	if err != nil {
		return nil, err
	}
	result := &modelConnectionUpdateView{modelConnectionView: view, SyncResults: syncResults, Results: syncResults}
	if keyRequested {
		affected := mcAffectedModels(models)
		result.CredentialModels = affected
		result.Models = affected
		for _, item := range syncResults {
			if !item.OK {
				result.Failed = append(result.Failed, item)
			}
		}
	}
	return result, nil
}

func (s *Service) handleUpdateModelConnection(c *gin.Context) {
	var input mcConnectionUpdateInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if !bind(c, &input) {
		return
	}
	view, err := s.updateModelConnection(c.Request.Context(), actorOf(c), c.Param("id"), input)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, view)
}

// Admin-created rows share visibility with built-ins, but not lifecycle.
// Check bank-wide references and retire rows, membership and audit together;
// an error on one model must not leave a half-deleted connection.
func (s *Service) retireModels(ctx context.Context, actor Actor, connID, modelID string) error {
	if err := s.requireConnectionAudit(); err != nil {
		return err
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.systemAdmin(tx, actor); err != nil {
			return err
		}
		if modelID != "" {
			var member modelConnectionMember
			if err := tx.Where("model_id = ?", modelID).Take(&member).Error; err != nil {
				return err
			}
			connID = member.ConnectionID
		}
		var conn modelConnection
		lock := clause.Locking{Strength: "UPDATE"}
		if err := tx.Clauses(lock).Where("id = ? AND scope = ? AND tenant_id IS NULL AND deleted_at IS NULL",
			connID, connectionScopeBank).Take(&conn).Error; err != nil {
			return err
		}
		members := tx.Model(&modelConnectionMember{}).Select("model_id").Where("connection_id = ?", connID)
		if modelID != "" {
			members = members.Where("model_id = ?", modelID)
		}
		var models []types.Model
		if err := tx.Clauses(lock).Where("id IN (?)", members).Order("id").Find(&models).Error; err != nil {
			return err
		}
		if modelID != "" && len(models) != 1 {
			return ErrNotFound
		}
		if mcConnectionReadOnly(&conn, models) {
			return forbidden("本地连接为只读")
		}
		ids := make([]string, 0, len(models))
		for _, model := range models {
			ids = append(ids, model.ID)
		}
		usage, err := s.loadConnectionUsageData(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, model := range models {
			id := model.ID
			if model.Type == types.ModelTypeEmbedding && usage.UsedEmbedding[id] {
				return mcInUseConflictFor(id, "embedding_in_use", "向量模型正在使用，不能删除", usage)
			}
			if len(usage.DefaultFor[id]) > 0 || len(usage.Libraries[id]) > 0 || usage.KnownCount[id] > 0 ||
				len(usage.Memory[id]) > 0 || len(usage.ChatHistory[id]) > 0 || len(usage.WorkspaceDef[id]) > 0 {
				return mcInUseConflictFor(id, "model_in_use", "模型仍在使用，不能删除", usage)
			}
			if !model.IsBuiltin || model.ManagedBy != types.BankModelManagedBy {
				return forbidden("不能删除系统预置模型")
			}
			// The usage preview intentionally omits temporary libraries and
			// secondary model bindings. Deletion cannot rely on that preview.
			used, err := repository.AnyKnowledgeBaseUsesModel(tx, id)
			if err != nil {
				return err
			}
			if used {
				return mcInUseConflictFor(id, "model_in_use", "模型仍被知识库使用，不能删除", usage)
			}
			if tx.Migrator().HasTable("custom_agents") {
				var n int64
				if err := tx.Table("custom_agents").Where("deleted_at IS NULL AND CAST(config AS TEXT) LIKE ?", "%"+id+"%").Count(&n).Error; err != nil {
					return err
				}
				if n > 0 {
					return mcInUseConflictFor(id, "model_in_use", "模型仍被智能体使用，不能删除", usage)
				}
			}
		}
		if len(ids) > 0 {
			result := tx.Where("id IN ? AND is_builtin = ? AND managed_by = ?", ids, true, types.BankModelManagedBy).Delete(&types.Model{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(ids)) {
				return ErrConflict
			}
		}
		unlink := tx.Where("connection_id = ?", connID)
		if modelID != "" {
			unlink = unlink.Where("model_id = ?", modelID)
		}
		if err := unlink.Delete(&modelConnectionMember{}).Error; err != nil {
			return err
		}
		if modelID != "" {
			return s.connectionAudit(ctx, tx, actor, "bank.model.delete", modelID, map[string]any{"ok": true})
		}
		now := s.now().UTC()
		if err := tx.Model(&modelConnection{}).Where("id = ? AND deleted_at IS NULL", connID).
			Updates(map[string]any{"deleted_at": now, "updated_at": now, "updated_by": actor.UserID, "key_ciphertext": ""}).Error; err != nil {
			return err
		}
		return s.connectionAudit(ctx, tx, actor, "bank.model.connection.delete", connID,
			map[string]any{"count": len(ids), "ok": true})
	})
	if err == nil {
		mcDeleteFailedSync(connID)
	}
	return err
}

func (s *Service) handleDeleteAdminModel(c *gin.Context) {
	if err := s.retireModels(c.Request.Context(), actorOf(c), "", c.Param("id")); err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, gin.H{"id": c.Param("id")})
}

func (s *Service) handleDeleteModelConnection(c *gin.Context) {
	if err := s.retireModels(c.Request.Context(), actorOf(c), c.Param("id"), ""); err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, &modelConnectionView{ID: c.Param("id")})
}

// discoverConnectionModels fetches the model list for one connection. It only
// ever sends a stored key that belongs to a model of this connection whose
// saved base_url equals the connection's current address.
func (s *Service) discoverConnectionModels(ctx context.Context, actor Actor, id, overrideKey string) (discoveryResult, int, string, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return discoveryResult{}, 0, "", err
	}
	if err := s.requireConnectionAudit(); err != nil {
		return discoveryResult{}, 0, "", err
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return discoveryResult{}, 0, "", ErrUnavailable
	}
	conn, err := s.findConnectionForAdmin(ctx, actor, id)
	if err != nil {
		return discoveryResult{}, 0, "", err
	}
	models, err := s.connectionModels(ctx, conn.ID)
	if err != nil {
		return discoveryResult{}, 0, "", err
	}
	auditDiscover := func(status int, ok bool, count int) error {
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		return s.tx(auditCtx, func(tx *gorm.DB) error {
			return s.connectionAudit(auditCtx, tx, actor, "bank.model.connection.discover", conn.ID,
				map[string]any{"ok": ok, "status": status, "count": count})
		})
	}
	reject := func(message string) (discoveryResult, int, string, error) {
		if err := auditDiscover(http.StatusBadRequest, false, 0); err != nil {
			return discoveryResult{}, 0, "", ErrUnavailable
		}
		return discoveryResult{}, http.StatusBadRequest, message, nil
	}
	if mcConnectionReadOnly(conn, models) {
		return reject("本地连接无需获取模型列表")
	}
	base, err := mcValidateConnectionBase(conn.BaseURL)
	if err != nil {
		if auditErr := auditDiscover(http.StatusBadRequest, false, 0); auditErr != nil {
			return discoveryResult{}, 0, "", ErrUnavailable
		}
		return discoveryResult{}, 0, "", err
	}
	key := strings.TrimSpace(overrideKey)
	if key == "" {
		key = s.connectionStoredKey(conn, models)
	}
	if key == "" {
		return reject("请填写本次 API Key")
	}
	if len(key) > 4096 || !discoveryKey.MatchString(key) {
		return reject("请填写有效的 API Key")
	}
	result, status, message := fetchDiscoveryModels(ctx, base+"/models", key)
	if status == http.StatusOK {
		now := s.now().UTC()
		_ = s.db.WithContext(ctx).Model(&modelConnection{}).
			Where("id = ? AND deleted_at IS NULL", conn.ID).
			Updates(map[string]any{"last_fetch_at": now, "updated_at": now, "updated_by": actor.UserID}).Error
	}
	if auditErr := auditDiscover(status, status == http.StatusOK, len(result.Models)); auditErr != nil {
		return discoveryResult{}, 0, "", ErrUnavailable
	}
	return result, status, message, nil
}

func (s *Service) handleDiscoverConnectionModels(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var input struct {
		APIKey string `json:"api_key"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if c.Request.ContentLength != 0 {
		if !bind(c, &input) {
			return
		}
	} else {
		// Body may be chunked with unknown length; ignore EOF for an empty body.
		body, err := readOptionalJSONBody(c, &input)
		if err != nil {
			fail(c, invalid("请求参数格式错误"))
			return
		}
		_ = body
	}
	result, status, message, err := s.discoverConnectionModels(c.Request.Context(), actorOf(c), c.Param("id"), input.APIKey)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	if status != http.StatusOK {
		c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
		return
	}
	ok(c, result)
}

func readOptionalJSONBody(c *gin.Context, out any) (bool, error) {
	body, err := ioReadAllLimited(c.Request.Body, 8<<10)
	if err != nil {
		return false, err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) handleConnectionCandidateCheck(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var input modelCandidate
	if !decodeDiscoveryInput(c, &input, 12<<10) {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误或内容过大"})
		return
	}
	result, rejection, err := s.checkConnectionCandidate(c.Request.Context(), actorOf(c), c.Param("id"), input)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	if rejection != "" {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"success": false, "message": rejection})
		return
	}
	ok(c, result)
}

func (s *Service) checkConnectionCandidate(ctx context.Context, actor Actor, id string, input modelCandidate) (candidateResult, string, error) {
	if _, err := s.systemAdmin(s.db.WithContext(ctx), actor); err != nil {
		return candidateResult{}, "", err
	}
	if err := s.requireConnectionAudit(); err != nil {
		return candidateResult{}, "", err
	}
	if err := s.ensureModelConnections(ctx); err != nil {
		return candidateResult{}, "", ErrUnavailable
	}
	conn, err := s.findConnectionForAdmin(ctx, actor, id)
	if err != nil {
		return candidateResult{}, "", err
	}
	models, err := s.connectionModels(ctx, conn.ID)
	if err != nil {
		return candidateResult{}, "", err
	}
	started := time.Now()
	auditCandidate := func(ok bool, status int, purpose string, latencyMS int64) error {
		if purpose == "" {
			purpose = "unknown"
		}
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		return s.tx(auditCtx, func(tx *gorm.DB) error {
			return s.connectionAudit(auditCtx, tx, actor, "bank.model.candidate.check", conn.ID, map[string]any{
				"ok": ok, "status": status, "purpose": purpose, "latency_ms": latencyMS,
			})
		})
	}
	reject := func(message string) (candidateResult, string, error) {
		if err := auditCandidate(false, http.StatusBadRequest, string(input.Type), time.Since(started).Milliseconds()); err != nil {
			return candidateResult{}, "", ErrUnavailable
		}
		return candidateResult{}, message, nil
	}
	if mcConnectionReadOnly(conn, models) {
		return reject("本地连接无需检测候选模型")
	}
	base, err := mcValidateConnectionBase(conn.BaseURL)
	if err != nil {
		return reject(err.Error())
	}
	if input.Provider == "" {
		input.Provider = conn.Provider
	}
	if input.Provider != conn.Provider {
		return reject("服务商与连接不一致")
	}
	key := strings.TrimSpace(input.APIKey)
	if key == "" {
		key = s.connectionStoredKey(conn, models)
	}
	if key == "" {
		return reject("请填写有效的 API Key")
	}
	input.APIKey = key
	input.BaseURL = base
	input.ModelsURL = base + "/models"
	if input.TargetURL == "" {
		target, targetErr := mcCandidateTarget(base, input.Provider, input.Name, input.Type)
		if targetErr != "" {
			return reject(targetErr)
		}
		input.TargetURL = target
	}
	var result candidateResult
	rejection := ""
	switch input.Type {
	case types.ModelTypeKnowledgeQA, types.ModelTypeEmbedding, types.ModelTypeRerank, types.ModelTypeVLLM:
		result, rejection = probeModelCandidate(ctx, input)
	default:
		rejection = "请选择文本、向量、重排或视觉用途"
	}
	latencyMS := time.Since(started).Milliseconds()
	status := http.StatusOK
	if rejection != "" {
		status = http.StatusBadRequest
	}
	if auditErr := auditCandidate(result.OK, status, string(input.Type), latencyMS); auditErr != nil {
		return candidateResult{}, "", ErrUnavailable
	}
	return result, rejection, nil
}

func (s *Service) handleAddConnectionModels(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	var req mcBatchCreateInput
	if !decodeBatchCreateInput(c, &req) {
		fail(c, invalid("请求格式错误或内容过大"))
		return
	}
	result, err := s.addConnectionModels(c.Request.Context(), actorOf(c), c.Param("id"), req)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, result)
}

func (s *Service) handlePatchAdminModel(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	body, err := ioReadAllLimited(c.Request.Body, 64<<10)
	if err != nil {
		fail(c, invalid("请求参数格式错误"))
		return
	}
	view, err := s.patchAdminModel(c.Request.Context(), actorOf(c), c.Param("id"), body)
	if err != nil {
		s.failConnectionUse(c, err)
		return
	}
	ok(c, view)
}

func (s *Service) handleAdminModelUsage(c *gin.Context) {
	usage, err := s.adminModelUsage(c.Request.Context(), actorOf(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, usage)
}

// mcConnectionProfileFor returns the stored default profile of one model.
func mcConnectionProfileFor(db *gorm.DB, modelID string) (*modelProfile, error) {
	var profile modelProfile
	err := db.Where("model_id = ?", modelID).Take(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &profile, nil
}

func mcUpsertProfile(db *gorm.DB, profile modelProfile) error {
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "model_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"temperature", "top_p", "updated_at"}),
	}).Create(&profile).Error
}
