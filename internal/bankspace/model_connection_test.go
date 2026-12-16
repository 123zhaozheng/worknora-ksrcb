package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type connTestModels struct {
	interfaces.ModelService
	db              *gorm.DB
	mu              sync.Mutex
	failCredentials map[string]error
	credentialCalls []string
	createCalls     int
	deleteCalls     int
}

func (m *connTestModels) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	var model types.Model
	if err := m.db.Where("id = ?", id).Take(&model).Error; err != nil {
		return nil, err
	}
	return &model, nil
}

func (m *connTestModels) ListModels(context.Context) ([]*types.Model, error) {
	var rows []types.Model
	if err := m.db.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*types.Model, 0, len(rows))
	for i := range rows {
		out = append(out, &rows[i])
	}
	return out, nil
}

func (m *connTestModels) CreateModel(_ context.Context, model *types.Model) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createCalls++
	// Match CreateModel's production lifecycle for a remote model.
	if model.Source == types.ModelSourceRemote {
		model.Status = types.ModelStatusActive
	}
	if model.ID == "" {
		model.ID = uuid.NewString()
	}
	if model.CreatedAt.IsZero() {
		model.CreatedAt = time.Now()
	}
	if model.UpdatedAt.IsZero() {
		model.UpdatedAt = time.Now()
	}
	return m.db.Create(model).Error
}

func (m *connTestModels) UpdateModel(_ context.Context, model *types.Model) error {
	return m.db.Save(model).Error
}

func (m *connTestModels) DeleteModel(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteCalls++
	return m.db.Delete(&types.Model{}, "id = ?", id).Error
}

func (m *connTestModels) UpdateModelCredentials(_ context.Context, id string, apiKey, appSecret *string) (*types.Model, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.credentialCalls = append(m.credentialCalls, id)
	if m.failCredentials != nil {
		if err := m.failCredentials[id]; err != nil {
			return nil, err
		}
	}
	var model types.Model
	if err := m.db.Where("id = ?", id).Take(&model).Error; err != nil {
		return nil, err
	}
	if apiKey != nil && *apiKey != "" {
		model.Parameters.APIKey = *apiKey
	}
	if appSecret != nil && *appSecret != "" {
		model.Parameters.AppSecret = *appSecret
	}
	if err := m.db.Save(&model).Error; err != nil {
		return nil, err
	}
	return &model, nil
}

func newConnectionFixture(t *testing.T) (*fixture, Actor, *connTestModels) {
	t.Helper()
	f := newFixture(t)
	admin := f.user("conn-admin", true)
	require.NoError(t, f.db.AutoMigrate(&types.Model{}, &types.AuditLog{}))
	models := &connTestModels{db: f.db, failCredentials: map[string]error{}}
	f.svc.models = models
	f.svc.search = &searchServices{audit: func(tx *gorm.DB) interfaces.AuditLogService {
		return checkTestAudit{db: tx}
	}}
	return f, admin, models
}

func connectionRequest(t *testing.T, f *fixture, actor Actor, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	f.svc.registerModelConnections(router.Group("", func(c *gin.Context) { c.Set(actorKey, actor) }))
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func insertConnectionModel(t *testing.T, f *fixture, model types.Model) types.Model {
	t.Helper()
	if model.ID == "" {
		model.ID = uuid.NewString()
	}
	if model.CreatedAt.IsZero() {
		model.CreatedAt = f.clock
	}
	if model.UpdatedAt.IsZero() {
		model.UpdatedAt = f.clock.Add(123456 * time.Microsecond)
	}
	require.NoError(t, f.db.Create(&model).Error)
	return model
}

func linkConnectionModel(t *testing.T, f *fixture, connID, modelID string) {
	t.Helper()
	require.NoError(t, f.db.Create(&modelConnectionMember{ModelID: modelID, ConnectionID: connID}).Error)
}

func decodeData[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.True(t, envelope.Success, recorder.Body.String())
	var out T
	require.NoError(t, json.Unmarshal(envelope.Data, &out))
	return out
}

func mcEmbeddingReply(dimension int) []byte {
	values := make([]float32, dimension)
	if dimension > 0 {
		values[0] = 0.25
	}
	raw, _ := json.Marshal(map[string]any{
		"data": []map[string]any{{"index": 0, "embedding": values}},
	})
	return raw
}

type mcProbeCall struct {
	path   string
	header http.Header
	body   map[string]any
}

func startMCProbeServer(t *testing.T, reply func(mcProbeCall) (int, []byte)) (*httptest.Server, func() []mcProbeCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []mcProbeCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		call := mcProbeCall{path: r.URL.Path, header: r.Header.Clone(), body: body}
		mu.Lock()
		calls = append(calls, call)
		mu.Unlock()
		status, raw := reply(call)
		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	return server, func() []mcProbeCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]mcProbeCall{}, calls...)
	}
}

func TestModelConnectionBackfillMatchesFrontendGroups(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	ctx := context.Background()
	insertConnectionModel(t, f, types.Model{ID: "openai-a", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "a", Type: types.ModelTypeKnowledgeQA,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: " https://api.example.invalid/v1 "}})
	insertConnectionModel(t, f, types.Model{ID: "openai-b", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "b", Type: types.ModelTypeKnowledgeQA,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.example.invalid/v1"}})
	insertConnectionModel(t, f, types.Model{ID: "generic-a", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "c", Type: types.ModelTypeKnowledgeQA,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: "https://other.example.invalid/v1"}})
	insertConnectionModel(t, f, types.Model{ID: "local-a", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "d", Type: types.ModelTypeKnowledgeQA,
		Source: types.ModelSourceLocal, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "ollama", BaseURL: "http://127.0.0.1:11434"}})
	insertConnectionModel(t, f, types.Model{ID: "builtin-a", TenantID: types.DefaultBuiltinModelTenantID, Name: "e",
		Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, IsBuiltin: true,
		Parameters: types.ModelParameters{Provider: "deepseek", BaseURL: "https://builtin.example.invalid/v1",
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}})

	views, err := f.svc.listModelConnections(ctx, admin)
	require.NoError(t, err)
	require.Len(t, views, 4)
	byProvider := map[string]modelConnectionView{}
	for _, view := range views {
		byProvider[view.Provider] = view
	}
	require.Len(t, byProvider["openai"].Models, 2)
	require.Equal(t, connectionScopeBank, byProvider["openai"].Scope)
	require.True(t, byProvider["openai"].Editable)
	require.Equal(t, connectionScopeBank, byProvider["deepseek"].Scope)
	require.False(t, byProvider["ollama"].Editable)
	require.Equal(t, "本地", byProvider["ollama"].DisplayName)
	require.Len(t, byProvider["deepseek"].Models, 1)

	// Second run must be idempotent and keep membership.
	views, err = f.svc.listModelConnections(ctx, admin)
	require.NoError(t, err)
	require.Len(t, views, 4)
	var memberCount int64
	require.NoError(t, f.db.Model(&modelConnectionMember{}).Count(&memberCount).Error)
	require.Equal(t, int64(5), memberCount)
}

func TestModelConnectionListHidesKeysAndReportsUsage(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	embedding := insertConnectionModel(t, f, types.Model{ID: "embed-default", TenantID: types.DefaultBuiltinModelTenantID,
		Name: "bge-m3", DisplayName: "向量", Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote,
		Status: types.ModelStatusActive, IsBuiltin: true, IsDefault: true,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.example.invalid/v1",
			APIKey: "super-secret-key", EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}})
	kbID := f.kb(admin, "制度库")
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET embedding_model_id=? WHERE id=?", embedding.ID, kbID).Error)
	require.NoError(t, f.db.Create(&modelCheck{ModelID: embedding.ID, ModelVersion: embedding.UpdatedAt.UnixMicro(),
		OK: true, At: f.clock, LatencyMS: 12}).Error)
	configureDiscovery(t, "", "127.0.0.1")

	response := connectionRequest(t, f, admin, http.MethodGet, "/admin/model-connections", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "super-secret-key")
	require.Contains(t, response.Header().Get("Cache-Control"), "no-store")
	views := decodeData[[]modelConnectionView](t, response)
	require.Len(t, views, 1)
	view := views[0]
	require.True(t, view.KeyConfigured)
	require.True(t, view.Locked)
	require.True(t, view.Editable)
	require.Len(t, view.Models, 1)
	model := view.Models[0]
	require.Equal(t, 1024, model.Dimension)
	require.Len(t, model.Usage.DefaultFor, 1)
	require.Equal(t, "embedding", model.Usage.DefaultFor[0])
	require.EqualValues(t, 1, model.Usage.Libraries)
	require.Contains(t, model.LockedFields, "name")
	require.Contains(t, model.LockedFields, "dimension")
	require.NotNil(t, model.Check)
	require.True(t, model.Check.OK)
	require.EqualValues(t, 12, model.Check.LatencyMS)

	require.NoError(t, f.db.Where("model_id = ?", embedding.ID).Delete(&modelCheck{}).Error)
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET embedding_model_id='' WHERE id=?", kbID).Error)
	require.NoError(t, f.db.Model(&types.Model{}).Where("id = ?", embedding.ID).UpdateColumn("is_default", false).Error)
	response = connectionRequest(t, f, admin, http.MethodGet, "/admin/model-connections", "")
	views = decodeData[[]modelConnectionView](t, response)
	require.False(t, views[0].Locked)
	require.Empty(t, views[0].Models[0].Check)
}

func TestModelConnectionAuthorization(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	staff := f.user("conn-staff", false)
	ctx := context.Background()
	_, err := f.svc.listModelConnections(ctx, staff)
	require.ErrorIs(t, err, ErrForbidden)
	response := connectionRequest(t, f, staff, http.MethodGet, "/admin/model-connections", "")
	require.Equal(t, http.StatusForbidden, response.Code)
	response = connectionRequest(t, f, Actor{}, http.MethodPost, "/admin/model-connections",
		`{"display_name":"x","base_url":"https://x.invalid/v1"}`)
	require.Equal(t, http.StatusForbidden, response.Code)
	_ = admin
}

func createTestConnection(t *testing.T, f *fixture, admin Actor, base string) string {
	t.Helper()
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections",
		fmt.Sprintf(`{"provider":"generic","display_name":"自定义网关","base_url":%q}`, base))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "api_key")
	view := decodeData[modelConnectionView](t, response)
	require.NotEmpty(t, view.ID)
	require.Equal(t, base+"/models", view.ModelsURL)
	require.Equal(t, connectionScopeBank, view.Scope)
	require.True(t, view.Deletable)
	require.True(t, view.Editable)
	require.False(t, view.KeyConfigured)
	return view.ID
}

func TestModelConnectionKeySyncConfirmationPartialFailureAndRetry(t *testing.T) {
	f, admin, models := newConnectionFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	m1 := insertConnectionModel(t, f, types.Model{ID: "sync-m1", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "m1",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: base, APIKey: "old-key"}})
	m2 := insertConnectionModel(t, f, types.Model{ID: "sync-m2", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "m2",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: base, APIKey: "old-key"}})
	linkConnectionModel(t, f, connID, m1.ID)
	linkConnectionModel(t, f, connID, m2.ID)

	path := "/admin/model-connections/" + connID
	response := connectionRequest(t, f, admin, http.MethodPut, path, `{"api_key":"new-secret-key"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "new-secret-key")
	var confirmation struct {
		Data struct {
			RequiresConfirmation bool              `json:"requires_confirmation"`
			CredentialModels     []mcAffectedModel `json:"credential_models"`
			Models               []mcAffectedModel `json:"models"`
			Results              []any             `json:"results"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &confirmation))
	require.True(t, confirmation.Data.RequiresConfirmation)
	require.Len(t, confirmation.Data.CredentialModels, 2)
	require.Len(t, confirmation.Data.Models, 2)
	require.Empty(t, confirmation.Data.Results)
	require.Empty(t, models.credentialCalls)

	response = connectionRequest(t, f, admin, http.MethodPut, path,
		`{"api_key":"new-secret-key","confirm_models":["sync-m1"]}`)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "confirm_models_mismatch")
	require.Empty(t, models.credentialCalls)

	models.failCredentials[m2.ID] = errors.New("upstream failed")
	response = connectionRequest(t, f, admin, http.MethodPut, path,
		`{"api_key":"new-secret-key","confirm_models":["sync-m1","sync-m2"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "new-secret-key")
	var updated struct {
		Data struct {
			KeySetAt    *time.Time             `json:"key_set_at"`
			SyncResults []credentialSyncResult `json:"sync_results"`
			Results     []credentialSyncResult `json:"results"`
			Failed      []credentialSyncResult `json:"failed"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &updated))
	require.NotNil(t, updated.Data.KeySetAt)
	require.Len(t, updated.Data.SyncResults, 2)
	require.Len(t, updated.Data.Results, 2)
	require.Len(t, updated.Data.Failed, 1)
	require.True(t, updated.Data.SyncResults[0].OK)
	require.False(t, updated.Data.SyncResults[1].OK)
	require.True(t, updated.Data.SyncResults[1].Retryable)
	require.NotEmpty(t, updated.Data.SyncResults[1].Error)
	var stored1, stored2 types.Model
	require.NoError(t, f.db.Where("id = ?", m1.ID).Take(&stored1).Error)
	require.Equal(t, "new-secret-key", stored1.Parameters.APIKey)
	require.NoError(t, f.db.Where("id = ?", m2.ID).Take(&stored2).Error)
	require.Equal(t, "old-key", stored2.Parameters.APIKey, "failed item keeps old key")

	// Retry only the failed item.
	delete(models.failCredentials, m2.ID)
	response = connectionRequest(t, f, admin, http.MethodPut, path,
		`{"api_key":"new-secret-key","confirm_models":["sync-m2"],"retry_models":["sync-m2"]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var storedRetry types.Model
	require.NoError(t, f.db.Where("id = ?", m2.ID).Take(&storedRetry).Error)
	require.Equal(t, "new-secret-key", storedRetry.Parameters.APIKey)
	require.Equal(t, []string{m1.ID, m2.ID, m2.ID}, models.credentialCalls)

	var events []types.AuditLog
	require.NoError(t, f.db.Order("id").Find(&events).Error)
	require.NotEmpty(t, events)
	for _, event := range events {
		require.NotContains(t, string(event.Details), "new-secret-key")
		require.NotContains(t, string(event.Details), "old-key")
	}
}

func TestModelConnectionProtectsUsedEmbeddingAndDeletesUnused(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	embedding := insertConnectionModel(t, f, types.Model{ID: "conn-embed", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "embed",
		Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: base,
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}})
	linkConnectionModel(t, f, connID, embedding.ID)
	kbID := f.kb(admin, "使用库")
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET embedding_model_id=? WHERE id=?", embedding.ID, kbID).Error)
	require.NoError(t, f.db.Exec("INSERT INTO knowledges(id,tenant_id,knowledge_base_id,type,title,source,embedding_model_id,channel,custom_metadata) VALUES(?,?,?,?,?,?,?,?,?)",
		uuid.NewString(), admin.TenantID, kbID, "file", "文档", "local", embedding.ID, "web", "{}").Error)

	path := "/admin/model-connections/" + connID
	for _, payload := range []string{
		fmt.Sprintf(`{"base_url":%q}`, server.URL+"/other"),
		`{"enabled":false}`,
	} {
		response := connectionRequest(t, f, admin, http.MethodPut, path, payload)
		require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
		var conflict struct {
			Code      string           `json:"code"`
			Libraries []mcInUseLibrary `json:"libraries"`
			Total     int              `json:"total"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &conflict))
		require.Equal(t, "embedding_in_use", conflict.Code)
		require.Equal(t, 1, conflict.Total)
		require.Equal(t, kbID, conflict.Libraries[0].ID)
		require.Equal(t, "使用库", conflict.Libraries[0].Name)
		require.EqualValues(t, 1, conflict.Libraries[0].Documents)
	}
	response := connectionRequest(t, f, admin, http.MethodDelete, path, "")
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())

	// Unused model/connection can be deleted.
	otherID := createTestConnection(t, f, admin, base)
	unused := insertConnectionModel(t, f, types.Model{ID: "unused-delete", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "unused",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: base}})
	linkConnectionModel(t, f, otherID, unused.ID)
	response = connectionRequest(t, f, admin, http.MethodDelete, "/admin/model-connections/"+otherID, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	views, err := f.svc.listModelConnections(context.Background(), admin)
	require.NoError(t, err)
	for _, view := range views {
		require.NotEqual(t, otherID, view.ID)
	}
}

func TestModelConnectionDiscoverDoesNotReuseKeyAcrossAddresses(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	var requests int
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		authorization = r.Header.Get("Authorization")
		require.Equal(t, "/v1/models", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a","type":"chat"}]}`))
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	model := insertConnectionModel(t, f, types.Model{ID: "discover-model", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "x",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: server.URL + "/other", APIKey: "leak-key"}})
	linkConnectionModel(t, f, connID, model.ID)

	path := "/admin/model-connections/" + connID + "/discover"
	response := connectionRequest(t, f, admin, http.MethodPost, path, `{}`)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Zero(t, requests, "must not use a key saved for another address")
	require.NotContains(t, response.Body.String(), "leak-key")

	var updatedModel types.Model
	require.NoError(t, f.db.Where("id = ?", model.ID).Take(&updatedModel).Error)
	updatedModel.Parameters.BaseURL = base
	updatedModel.Parameters.APIKey = "conn-key"
	require.NoError(t, f.db.Save(&updatedModel).Error)
	response = connectionRequest(t, f, admin, http.MethodPost, path, ``)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, 1, requests)
	require.Equal(t, "Bearer conn-key", authorization)
	require.NotContains(t, response.Body.String(), "conn-key")
	result := decodeData[discoveryResult](t, response)
	require.Equal(t, []string{"model-a"}, result.Models)
	var conn modelConnection
	require.NoError(t, f.db.Where("id = ?", connID).Take(&conn).Error)
	require.NotNil(t, conn.LastFetchAt)

	// An explicit one-time key overrides the stored key.
	response = connectionRequest(t, f, admin, http.MethodPost, path, `{"api_key":"fresh-key"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "Bearer fresh-key", authorization)
}

func TestModelConnectionCandidateCheck(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(t, base, "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	body := `{"provider":"generic","name":"vendor/model-1","type":"KnowledgeQA","api_key":"candidate-key","base_url":"https://unapproved.invalid/v1"}`
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections/"+connID+"/candidate-check", body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "/v1/chat/completions", gotPath)
	require.Equal(t, "Bearer candidate-key", gotAuth)
	require.NotContains(t, response.Body.String(), "candidate-key")
	result := decodeData[candidateResult](t, response)
	require.True(t, result.OK)
	var events []types.AuditLog
	require.NoError(t, f.db.Order("id").Find(&events).Error)
	require.NotEmpty(t, events)
	require.NotContains(t, string(events[len(events)-1].Details), "candidate-key")
}

func TestModelConnectionBatchCreate(t *testing.T) {
	f, admin, models := newConnectionFixture(t)
	server, probeCalls := startMCProbeServer(t, func(mcProbeCall) (int, []byte) {
		return http.StatusOK, mcEmbeddingReply(1024)
	})
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	body := `{"api_key":"batch-secret-key","models":[
		{"name":"model-a","type":"KnowledgeQA","display_name":"模型甲"},
		{"name":"embed-bad","type":"Embedding","dimension":0}
	]}`
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections/"+connID+"/models", body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "batch-secret-key")
	result := decodeData[mcBatchCreateResponse](t, response)
	require.Equal(t, 1, result.Created)
	require.Equal(t, 1, result.Failed)
	require.Len(t, result.Results, 2)
	require.True(t, result.Results[0].OK)
	require.NotEmpty(t, result.Results[0].ModelID)
	require.False(t, result.Results[1].OK)
	require.Contains(t, result.Results[1].Error, "维度")
	require.Equal(t, 1, models.createCalls)
	var stored types.Model
	require.NoError(t, f.db.Where("id = ?", result.Results[0].ModelID).Take(&stored).Error)
	require.Equal(t, "batch-secret-key", stored.Parameters.APIKey)
	require.True(t, stored.IsBuiltin)
	require.Equal(t, types.BankModelManagedBy, stored.ManagedBy)
	require.Equal(t, types.DefaultBuiltinModelTenantID, stored.TenantID)
	require.Equal(t, base, stored.Parameters.BaseURL)
	var membership int64
	require.NoError(t, f.db.Model(&modelConnectionMember{}).Where("connection_id = ?", connID).Count(&membership).Error)
	require.Equal(t, int64(1), membership)
	require.Empty(t, probeCalls())

	// New models inherit the connection's own stored key when no key is supplied.
	body = `{"models":[{"name":"embed-good","type":"Embedding","dimension":1024}]}`
	response = connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections/"+connID+"/models", body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	result = decodeData[mcBatchCreateResponse](t, response)
	require.Equal(t, 1, result.Created, response.Body.String())
	var storedEmbed types.Model
	require.NoError(t, f.db.Where("id = ?", result.Results[0].ModelID).Take(&storedEmbed).Error)
	require.Equal(t, "batch-secret-key", storedEmbed.Parameters.APIKey)
	require.Equal(t, base, storedEmbed.Parameters.BaseURL)
	require.Equal(t, 1024, storedEmbed.Parameters.EmbeddingParameters.Dimension)
	calls := probeCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1/embeddings", calls[0].path)
	require.Equal(t, "Bearer batch-secret-key", calls[0].header.Get("Authorization"))
	require.Equal(t, "embed-good", calls[0].body["model"])
	_, hasDimensions := calls[0].body["dimensions"]
	require.False(t, hasDimensions)
	require.NoError(t, f.db.Model(&modelConnectionMember{}).Where("connection_id = ?", connID).Count(&membership).Error)
	require.Equal(t, int64(2), membership)

	var events []types.AuditLog
	require.NoError(t, f.db.Order("id").Find(&events).Error)
	for _, event := range events {
		require.NotContains(t, string(event.Details), "batch-secret-key")
	}
}

func TestModelConnectionBatchCreateVectorProbe(t *testing.T) {
	f, admin, models := newConnectionFixture(t)
	server, probeCalls := startMCProbeServer(t, func(call mcProbeCall) (int, []byte) {
		if call.body["model"] == "embed-error" {
			return http.StatusInternalServerError, []byte(`{"error":"private-upstream-failure"}`)
		}
		if _, hasDimensions := call.body["dimensions"]; hasDimensions {
			return http.StatusOK, mcEmbeddingReply(128)
		}
		return http.StatusOK, mcEmbeddingReply(256)
	})
	attacker, attackerCalls := startMCProbeServer(t, func(mcProbeCall) (int, []byte) {
		return http.StatusOK, mcEmbeddingReply(128)
	})
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")
	connID := createTestConnection(t, f, admin, base)
	body := fmt.Sprintf(`{"api_key":"batch-key","models":[
{"name":"embed-mismatch","type":"Embedding","dimension":128},
{"name":"embed-error","type":"Embedding","dimension":256},
{"name":"embed-conflict-param","type":"Embedding","dimension":128,"parameters":{"embedding_parameters":{"dimension":256}}},
{"name":"embed-conflict-legacy","type":"Embedding","dimension":128,"embedding_parameters":{"dimension":256}},
{"name":"embed-dimension-override","type":"Embedding","dimension":256,"parameters":{"spec":{"compat":{"extra_body":{"dimensions":128}}}}},
{"name":"embed-custom-path","type":"Embedding","dimension":256,"parameters":{"spec":{"compat":{"path":"/custom/embeddings"}}}},
{"name":"embed-config","type":"Embedding","dimension":256,"embedding_parameters":{"supports_dimension_override":true},"parameters":{"provider":"openai","base_url":%q,"api_key":"item-key","extra_config":{"remote_model_name":"embed-config-remote"},"custom_headers":{"X-Route":"team"},"spec":{"compat":{"extra_body":{"add_special_tokens":true}}}}}
]}`, attacker.URL+"/v1")
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections/"+connID+"/models", body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	result := decodeData[mcBatchCreateResponse](t, response)
	require.Equal(t, 1, result.Created, response.Body.String())
	require.Equal(t, 6, result.Failed)
	require.Len(t, result.Results, 7)
	for i := 0; i < 6; i++ {
		require.False(t, result.Results[i].OK, result.Results[i].Name)
		require.Empty(t, result.Results[i].ModelID)
	}
	require.Contains(t, result.Results[0].Error, "声明 128 维")
	require.Contains(t, result.Results[0].Error, "实测 256 维")
	require.Contains(t, result.Results[0].Error, "不一致")
	require.Contains(t, result.Results[1].Error, "无法实测向量维度")
	require.Contains(t, result.Results[1].Error, "HTTP 500")
	require.Contains(t, result.Results[2].Error, "维度声明冲突")
	require.Contains(t, result.Results[3].Error, "维度声明冲突")
	require.Contains(t, result.Results[4].Error, "维度覆盖")
	require.Contains(t, result.Results[5].Error, "检测协议")
	require.True(t, result.Results[6].OK)
	require.NotEmpty(t, result.Results[6].ModelID)
	for _, secret := range []string{"batch-key", "item-key", "private-upstream-failure", server.URL, attacker.URL} {
		require.NotContains(t, response.Body.String(), secret)
	}
	require.Empty(t, attackerCalls())
	calls := probeCalls()
	require.Len(t, calls, 3)
	for _, call := range calls {
		_, hasDimensions := call.body["dimensions"]
		require.False(t, hasDimensions)
	}
	require.Equal(t, "/v1/embeddings", calls[0].path)
	require.Equal(t, "embed-mismatch", calls[0].body["model"])
	require.Equal(t, "Bearer batch-key", calls[0].header.Get("Authorization"))
	require.Equal(t, "/v1/embeddings", calls[1].path)
	require.Equal(t, "embed-error", calls[1].body["model"])
	require.Equal(t, "Bearer batch-key", calls[1].header.Get("Authorization"))
	require.Equal(t, "/v1/embeddings", calls[2].path)
	require.Equal(t, "embed-config-remote", calls[2].body["model"])
	require.Equal(t, "Bearer item-key", calls[2].header.Get("Authorization"))
	require.Equal(t, "team", calls[2].header.Get("X-Route"))
	require.Equal(t, true, calls[2].body["add_special_tokens"])
	var stored types.Model
	require.NoError(t, f.db.Where("id = ?", result.Results[6].ModelID).Take(&stored).Error)
	require.Equal(t, 256, stored.Parameters.EmbeddingParameters.Dimension)
	require.True(t, stored.Parameters.EmbeddingParameters.SupportsDimensionOverride)
	require.Equal(t, base, stored.Parameters.BaseURL)
	require.Equal(t, "generic", stored.Parameters.Provider)
	require.Equal(t, "item-key", stored.Parameters.APIKey)
	require.Equal(t, "team", stored.Parameters.CustomHeaders["X-Route"])
	require.Equal(t, "embed-config-remote", stored.Parameters.ExtraConfig["remote_model_name"])
	require.Equal(t, 1, models.createCalls)
	var events []types.AuditLog
	require.NoError(t, f.db.Order("id").Find(&events).Error)
	for _, event := range events {
		require.NotContains(t, string(event.Details), "item-key")
		require.NotContains(t, string(event.Details), "batch-key")
		require.NotContains(t, string(event.Details), "private-upstream-failure")
	}
}

func TestAdminModelPatchWhitelistProfileAndVectorLock(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	chat := insertConnectionModel(t, f, types.Model{ID: "patch-chat", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "chat-a",
		DisplayName: "旧名", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: "https://example.invalid/v1", APIKey: "patch-secret-key"}})
	for _, payload := range []string{
		`{"base_url":"https://evil.invalid/v1"}`,
		`{"api_key":"replacement"}`,
		`{"type":"Rerank"}`,
		`{"provider":"openai"}`,
		`{}`,
	} {
		response := connectionRequest(t, f, admin, http.MethodPatch, "/admin/models/"+chat.ID, payload)
		require.Equal(t, http.StatusBadRequest, response.Code, payload+" => "+response.Body.String())
	}
	response := connectionRequest(t, f, admin, http.MethodPatch, "/admin/models/"+chat.ID,
		`{"display_name":"新名","context_window":8192,"max_output_tokens":2048,"max_concurrency":4,"supports_vision":true,"temperature":0.7,"top_p":0.9}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "patch-secret-key")
	var stored types.Model
	require.NoError(t, f.db.Where("id = ?", chat.ID).Take(&stored).Error)
	require.Equal(t, "新名", stored.DisplayName)
	require.Equal(t, 8192, stored.Parameters.ContextWindow)
	require.Equal(t, 2048, stored.Parameters.MaxOutputTokens)
	require.Equal(t, 4, stored.Parameters.MaxConcurrency)
	require.True(t, stored.Parameters.SupportsVision)
	var profile modelProfile
	require.NoError(t, f.db.Where("model_id = ?", chat.ID).Take(&profile).Error)
	require.NotNil(t, profile.Temperature)
	require.InDelta(t, 0.7, *profile.Temperature, 0.0001)
	require.NotNil(t, profile.TopP)
	require.InDelta(t, 0.9, *profile.TopP, 0.0001)

	embedding := insertConnectionModel(t, f, types.Model{ID: "patch-embed", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "embed-a",
		Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: "https://example.invalid/v1",
			APIKey: "embed-secret", EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}})
	response = connectionRequest(t, f, admin, http.MethodPatch, "/admin/models/"+embedding.ID,
		`{"name":"embed-b","embedding_parameters":{"dimension":2048}}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var storedEmbed types.Model
	require.NoError(t, f.db.Where("id = ?", embedding.ID).Take(&storedEmbed).Error)
	require.Equal(t, "embed-b", storedEmbed.Name)
	require.Equal(t, 2048, storedEmbed.Parameters.EmbeddingParameters.Dimension)

	kbID := f.kb(admin, "向量库")
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET embedding_model_id=? WHERE id=?", embedding.ID, kbID).Error)
	for _, payload := range []string{
		`{"name":"embed-c"}`,
		`{"embedding_parameters":{"dimension":1024}}`,
	} {
		response = connectionRequest(t, f, admin, http.MethodPatch, "/admin/models/"+embedding.ID, payload)
		require.Equal(t, http.StatusConflict, response.Code, payload+" => "+response.Body.String())
		require.Contains(t, response.Body.String(), "embedding_in_use")
		require.Contains(t, response.Body.String(), kbID)
	}
	response = connectionRequest(t, f, admin, http.MethodPatch, "/admin/models/"+embedding.ID, `{"display_name":"可改名称"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var storedAgain types.Model
	require.NoError(t, f.db.Where("id = ?", embedding.ID).Take(&storedAgain).Error)
	require.Equal(t, 2048, storedAgain.Parameters.EmbeddingParameters.Dimension)

	var events []types.AuditLog
	require.NoError(t, f.db.Order("id").Find(&events).Error)
	for _, event := range events {
		require.NotContains(t, string(event.Details), "patch-secret-key")
		require.NotContains(t, string(event.Details), "embed-secret")
	}
}

func TestAdminModelUsageEndpoint(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	chat := insertConnectionModel(t, f, types.Model{ID: "usage-chat", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "chat",
		Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: "https://example.invalid/v1", APIKey: "usage-secret"}})
	embedding := insertConnectionModel(t, f, types.Model{ID: "usage-embed", IsBuiltin: true, ManagedBy: types.BankModelManagedBy, TenantID: admin.TenantID, Name: "embed",
		Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "generic", BaseURL: "https://example.invalid/v1",
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}})
	kbID := f.kb(admin, "使用详情库")
	require.NoError(t, f.db.Exec("UPDATE knowledge_bases SET embedding_model_id=?, summary_model_id=? WHERE id=?",
		embedding.ID, chat.ID, kbID).Error)
	require.NoError(t, f.db.Exec("INSERT INTO knowledges(id,tenant_id,knowledge_base_id,type,title,source,embedding_model_id,channel,custom_metadata) VALUES(?,?,?,?,?,?,?,?,?)",
		uuid.NewString(), admin.TenantID, kbID, "file", "文档", "local", embedding.ID, "web", "{}").Error)
	require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET revision=1, text_id=?, embedding_id=? WHERE id=1", chat.ID, embedding.ID).Error)
	memoryConfig := fmt.Sprintf(`{"enabled":true,"embedding_model_id":%q,"extract_model_id":%q}`, embedding.ID, chat.ID)
	require.NoError(t, f.db.Exec("UPDATE tenants SET memory_config=? WHERE id=?", memoryConfig, admin.TenantID).Error)

	response := connectionRequest(t, f, admin, http.MethodGet, "/admin/models/"+embedding.ID+"/usage", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), "usage-secret")
	usage := decodeData[mcAdminModelUsage](t, response)
	require.Equal(t, embedding.ID, usage.ModelID)
	require.Equal(t, 1, usage.Total)
	require.Len(t, usage.Libraries, 1)
	require.Equal(t, kbID, usage.Libraries[0].ID)
	require.Equal(t, "使用详情库", usage.Libraries[0].Name)
	require.Equal(t, SpacePersonal, usage.Libraries[0].Space)
	require.EqualValues(t, 1, usage.Libraries[0].Documents)
	require.Equal(t, 1024, usage.Libraries[0].Dimension)
	require.Equal(t, []string{"embedding"}, usage.DefaultFor)
	require.Equal(t, embedding.ID, usage.DefaultSlots["embedding"])
	require.Equal(t, chat.ID, usage.DefaultSlots["text"])
	require.Contains(t, usage.LongTermMemory.Bindings, "embedding_model")
	require.Len(t, usage.LongTermMemory.Workspaces, 1)
	require.Equal(t, admin.TenantID, usage.LongTermMemory.Workspaces[0].ID)
	require.Contains(t, usage.LockedFields, "name")

	response = connectionRequest(t, f, admin, http.MethodGet, "/admin/models/"+chat.ID+"/usage", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	chatUsage := decodeData[mcAdminModelUsage](t, response)
	require.Equal(t, []string{"text"}, chatUsage.DefaultFor)
	require.Contains(t, chatUsage.LongTermMemory.Bindings, "extract_model")
}

func TestModelConnectionCreateRequiresApprovedAddress(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	approved := server.URL + "/v1"
	configureDiscovery(t, approved, "127.0.0.1")
	t.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "true")
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections",
		fmt.Sprintf(`{"provider":"generic","display_name":"不在名单","base_url":%q}`, server.URL+"/other"))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	response = connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections",
		fmt.Sprintf(`{"provider":"generic","display_name":"名单内","base_url":%q}`, approved))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
}
