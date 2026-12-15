package bankspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type embeddingTestModels struct {
	*checkTestModels
	list []*types.Model
}

func (models embeddingTestModels) ListModels(context.Context) ([]*types.Model, error) {
	return models.list, nil
}

func (models embeddingTestModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	for _, model := range models.list {
		if model != nil && model.ID == id {
			copied := *model
			return &copied, nil
		}
	}
	return models.checkTestModels.GetModelByID(ctx, id)
}

func newEmbeddingGuardFixture(t *testing.T, kind types.ModelType) (*fixture, Actor, *types.Model) {
	t.Helper()
	fixture := newFixture(t)
	admin := fixture.user("embed-admin", true)
	require.NoError(t, fixture.db.AutoMigrate(&types.Model{}, &types.AuditLog{}))
	model := &types.Model{
		ID: "embed-target", TenantID: admin.TenantID, Type: kind,
		Name: "bge-m3", DisplayName: "旧向量", Source: types.ModelSourceRemote,
		Status: types.ModelStatusActive, IsBuiltin: true,
		Parameters: types.ModelParameters{
			Provider: "openai", BaseURL: "https://embed.example/v1", APIKey: "private-key",
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024},
		},
		UpdatedAt: fixture.clock.Add(123456 * time.Microsecond),
	}
	require.NoError(t, fixture.db.Create(model).Error)
	base := &checkTestModels{model: *model}
	models := embeddingTestModels{checkTestModels: base, list: []*types.Model{model}}
	fixture.svc.models = models
	fixture.svc.search = &searchServices{audit: func(tx *gorm.DB) interfaces.AuditLogService {
		return checkTestAudit{db: tx}
	}}
	return fixture, admin, model
}

func addGuardKB(t *testing.T, fixture *fixture, owner Actor, name, embeddingModelID string) string {
	t.Helper()
	id := fixture.kb(owner, name)
	require.NoError(t, fixture.db.Exec("UPDATE knowledge_bases SET embedding_model_id=? WHERE id=?", embeddingModelID, id).Error)
	return id
}

func addGuardKnowledge(t *testing.T, fixture *fixture, owner Actor, kbID, id, embeddingModelID string) {
	t.Helper()
	require.NoError(t, fixture.db.Exec(`INSERT INTO knowledges
		(id, tenant_id, knowledge_base_id, type, title, source, parse_status, enable_status, embedding_model_id, custom_metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, owner.TenantID, kbID, "manual", id, "manual", "completed", "enabled", embeddingModelID, "{}",
		fixture.clock, fixture.clock).Error)
}

func guardWebContext(ctx context.Context, admin Actor) context.Context {
	ctx = types.WithCaller(ctx, types.Caller{TenantID: admin.TenantID, UserID: admin.UserID, Role: types.TenantRoleContributor})
	ctx = types.WithExecutionTenant(ctx, admin.TenantID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: admin.UserID})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func TestEmbeddingModelUsageCollectsAllReferences(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	directKB := addGuardKB(t, fixture, admin, "制度库", model.ID)
	addGuardKnowledge(t, fixture, admin, directKB, "doc-1", model.ID)
	addGuardKnowledge(t, fixture, admin, directKB, "doc-2", model.ID)
	addGuardKnowledge(t, fixture, admin, directKB, "doc-deleted", model.ID)
	require.NoError(t, fixture.db.Exec("UPDATE knowledges SET deleted_at=? WHERE id=?", fixture.clock, "doc-deleted").Error)

	knowledgeOnlyKB := addGuardKB(t, fixture, admin, "仅知识条目引用", "other-model")
	addGuardKnowledge(t, fixture, admin, knowledgeOnlyKB, "doc-3", model.ID)

	deletedKB := addGuardKB(t, fixture, admin, "已删除库", model.ID)
	require.NoError(t, fixture.db.Exec("UPDATE knowledge_bases SET deleted_at=? WHERE id=?", fixture.clock, deletedKB).Error)

	require.NoError(t, fixture.db.Exec(
		"UPDATE tenants SET memory_config=?, chat_history_config=? WHERE id=?",
		`{"enabled":true,"embedding_model_id":"embed-target"}`,
		`{"enabled":true,"embedding_model_id":"embed-target"}`,
		admin.TenantID,
	).Error)

	usage, err := fixture.svc.embeddingModelUsage(context.Background(), model.ID)
	require.NoError(t, err)
	require.True(t, usage.InUse())
	require.Equal(t, embeddingInUseCode, usage.Code)
	require.Equal(t, 2, usage.Total)
	require.Len(t, usage.Libraries, 2)
	require.Equal(t, int64(3), usage.KnowledgeItems)
	require.True(t, usage.LongTermMemory)
	require.True(t, usage.ChatHistory)
	require.False(t, usage.Default)

	byID := map[string]EmbeddingUsageLibrary{}
	for _, library := range usage.Libraries {
		byID[library.ID] = library
	}
	require.Equal(t, "制度库", byID[directKB].Name)
	require.Equal(t, int64(2), byID[directKB].Documents)
	require.Equal(t, "仅知识条目引用", byID[knowledgeOnlyKB].Name)
	require.Equal(t, int64(1), byID[knowledgeOnlyKB].Documents)
	require.NotContains(t, byID, deletedKB)
}

func TestEmbeddingModelUsageDefaultSlotAndBuiltinFallback(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	ctx := context.Background()

	// Revision 0 keeps the legacy builtin-default slot effective.
	require.NoError(t, fixture.db.Model(&types.Model{}).Where("id=?", model.ID).Update("is_default", true).Error)
	usage, err := fixture.svc.embeddingModelUsage(ctx, model.ID)
	require.NoError(t, err)
	require.True(t, usage.Default)
	require.True(t, usage.InUse())

	require.NoError(t, fixture.db.Exec("UPDATE bank_model_policy SET revision=1, embedding_id=? WHERE id=1", "other-vector").Error)
	usage, err = fixture.svc.embeddingModelUsage(ctx, model.ID)
	require.NoError(t, err)
	require.False(t, usage.Default)
	require.False(t, usage.InUse())

	require.NoError(t, fixture.db.Exec("UPDATE bank_model_policy SET embedding_id=? WHERE id=1", model.ID).Error)
	usage, err = fixture.svc.embeddingModelUsage(ctx, model.ID)
	require.NoError(t, err)
	require.True(t, usage.Default)
	require.True(t, usage.InUse())

	require.NoError(t, fixture.db.Exec("UPDATE bank_model_policy SET embedding_id='' WHERE id=1").Error)
	require.NoError(t, fixture.db.Exec("UPDATE tenants SET memory_config=? WHERE id=?",
		`{"embedding_model_id":"embed-target"}`, admin.TenantID).Error)
	usage, err = fixture.svc.embeddingModelUsage(ctx, model.ID)
	require.NoError(t, err)
	require.True(t, usage.LongTermMemory)
	require.True(t, usage.InUse())

	require.NoError(t, fixture.db.Exec("UPDATE tenants SET memory_config=NULL, chat_history_config=? WHERE id=?",
		`{"embedding_model_id":"embed-target"}`, admin.TenantID).Error)
	usage, err = fixture.svc.embeddingModelUsage(ctx, model.ID)
	require.NoError(t, err)
	require.True(t, usage.ChatHistory)
	require.True(t, usage.InUse())
}

func TestEmbeddingModelIdentityFieldsAreLockedWhenUsed(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	kb := addGuardKB(t, fixture, admin, "知识库甲", model.ID)
	addGuardKnowledge(t, fixture, admin, kb, "doc-1", model.ID)
	ctx := context.Background()
	before := *model

	cases := []struct {
		field  string
		mutate func(*types.Model)
	}{
		{"name", func(m *types.Model) { m.Name = "bge-large" }},
		{"base_url", func(m *types.Model) { m.Parameters.BaseURL = "https://other.example/v1" }},
		{"dimension", func(m *types.Model) { m.Parameters.EmbeddingParameters.Dimension = 2048 }},
		{"supports_dimension_override", func(m *types.Model) { m.Parameters.EmbeddingParameters.SupportsDimensionOverride = true }},
		{"provider", func(m *types.Model) { m.Parameters.Provider = "generic" }},
		{"spec", func(m *types.Model) { m.Parameters.Spec = &types.ModelSpecOverride{API: "jina"} }},
		{"source", func(m *types.Model) { m.Source = types.ModelSourceLocal }},
		{"type", func(m *types.Model) { m.Type = types.ModelTypeKnowledgeQA }},
	}
	for _, testCase := range cases {
		t.Run(testCase.field, func(t *testing.T) {
			after := before
			testCase.mutate(&after)
			usage, fields, err := fixture.svc.checkEmbeddingModelChange(ctx, &before, &after)
			require.NoError(t, err)
			require.NotNil(t, usage)
			require.True(t, usage.InUse())
			require.Equal(t, 1, usage.Total)
			require.Contains(t, fields, testCase.field)
		})
	}

	// Non-identity edits and normalized-equal address/provider values are allowed.
	after := before
	after.DisplayName = "新名称"
	after.Description = "new description"
	after.Parameters.APIKey = "rotated-key"
	after.Parameters.BaseURL = "  https://embed.example/v1/ "
	after.Parameters.Provider = " OpenAI "
	require.Empty(t, embeddingModelIdentityChanges(&before, &after))
	usage, fields, err := fixture.svc.checkEmbeddingModelChange(ctx, &before, &after)
	require.NoError(t, err)
	require.Nil(t, usage)
	require.Empty(t, fields)
}

func TestEmbeddingModelIdentityCanChangeWhenUnused(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	deletedKB := addGuardKB(t, fixture, admin, "已删除库", model.ID)
	require.NoError(t, fixture.db.Exec("UPDATE knowledge_bases SET deleted_at=? WHERE id=?", fixture.clock, deletedKB).Error)
	deletedDocKB := addGuardKB(t, fixture, admin, "仅删除文档", "other-model")
	addGuardKnowledge(t, fixture, admin, deletedDocKB, "doc-deleted", model.ID)
	require.NoError(t, fixture.db.Exec("UPDATE knowledges SET deleted_at=? WHERE id=?", fixture.clock, "doc-deleted").Error)

	before := *model
	after := before
	after.Name = "bge-large"
	after.Parameters.BaseURL = "https://other.example/v1"
	after.Parameters.EmbeddingParameters.Dimension = 2048
	ctx := context.Background()
	usage, fields, err := fixture.svc.checkEmbeddingModelChange(ctx, &before, &after)
	require.NoError(t, err)
	require.Nil(t, usage)
	require.Empty(t, fields)

	inUse, err := fixture.svc.embeddingModelsInUse(ctx, []string{model.ID})
	require.NoError(t, err)
	require.Empty(t, inUse)
}

func TestEmbeddingGuardIgnoresChatAndRerankModels(t *testing.T) {
	for _, kind := range []types.ModelType{types.ModelTypeKnowledgeQA, types.ModelTypeRerank} {
		t.Run(string(kind), func(t *testing.T) {
			fixture, admin, model := newEmbeddingGuardFixture(t, kind)
			kb := fixture.kb(admin, "对话库")
			require.NoError(t, fixture.db.Exec("UPDATE knowledge_bases SET summary_model_id=? WHERE id=?", model.ID, kb).Error)
			before := *model
			after := before
			after.Name = "renamed"
			after.Parameters.BaseURL = "https://other.example/v1"
			after.Parameters.EmbeddingParameters.Dimension = 2048
			usage, fields, err := fixture.svc.checkEmbeddingModelChange(context.Background(), &before, &after)
			require.NoError(t, err)
			require.Nil(t, usage)
			require.Empty(t, fields)
		})
	}
}

func newGuardRouter(admin Actor, svc *Service, called *bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(guardWebContext(c.Request.Context(), admin))
		c.Next()
	})
	v1 := router.Group("/api/v1")
	v1.Use(svc.auditModelWrite)
	v1.PUT("/models/:id", func(c *gin.Context) {
		if called != nil {
			*called = true
		}
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	v1.PUT("/models/:id/credentials", func(c *gin.Context) {
		if called != nil {
			*called = true
		}
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	return router
}

func TestAuditModelWriteBlocksUsedEmbeddingIdentityPut(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	kb := addGuardKB(t, fixture, admin, "零售手册库", model.ID)
	addGuardKnowledge(t, fixture, admin, kb, "doc-1", model.ID)
	called := false
	router := newGuardRouter(admin, fixture.svc, &called)

	body := `{"name":"changed-model","description":"edit","parameters":{"provider":"openai","base_url":"https://embed.example/v1","embedding_parameters":{"dimension":1024}},"source":"remote","type":"Embedding"}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/models/"+model.ID, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())
	require.False(t, called, "upstream handler must not run after guard rejection")

	var response struct {
		Success   bool                    `json:"success"`
		Code      string                  `json:"code"`
		Total     int                     `json:"total"`
		Libraries []EmbeddingUsageLibrary `json:"libraries"`
		Data      EmbeddingModelUsage     `json:"data"`
		Error     struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details struct {
				Code      string                  `json:"code"`
				Total     int                     `json:"total"`
				Libraries []EmbeddingUsageLibrary `json:"libraries"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.False(t, response.Success)
	require.Equal(t, embeddingInUseCode, response.Code)
	require.Equal(t, 1, response.Total)
	require.Len(t, response.Libraries, 1)
	require.Equal(t, kb, response.Libraries[0].ID)
	require.Equal(t, "零售手册库", response.Libraries[0].Name)
	require.Equal(t, int64(1), response.Libraries[0].Documents)
	require.Equal(t, embeddingInUseCode, response.Data.Code)
	require.Equal(t, embeddingInUseCode, response.Error.Code)
	require.Equal(t, 1, response.Error.Details.Total)
	require.Equal(t, kb, response.Data.Libraries[0].ID)

	var events []types.AuditLog
	require.NoError(t, fixture.db.Where("action = ?", "bank.model.write").Find(&events).Error)
	require.Len(t, events, 1)
	require.Equal(t, types.AuditOutcomeFailed, events[0].Outcome)
	require.JSONEq(t, `{"method":"PUT","route":"/api/v1/models/:id","ok":false}`, string(events[0].Details))

	// Same identity plus display/description change is still allowed.
	called = false
	allowedBody := `{"name":"bge-m3","display_name":"新展示名","description":"edit","parameters":{"provider":"openai","base_url":"https://embed.example/v1/","embedding_parameters":{"dimension":1024}},"source":"remote","type":"Embedding"}`
	request = httptest.NewRequest(http.MethodPut, "/api/v1/models/"+model.ID, strings.NewReader(allowedBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, called)

	// Credential rotation is not an identity change and must stay allowed.
	called = false
	request = httptest.NewRequest(http.MethodPut, "/api/v1/models/"+model.ID+"/credentials", strings.NewReader(`{"api_key":"new-key"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, called)
}

func TestAuditModelWriteAllowsUnusedEmbeddingPut(t *testing.T) {
	fixture, admin, model := newEmbeddingGuardFixture(t, types.ModelTypeEmbedding)
	called := false
	router := newGuardRouter(admin, fixture.svc, &called)
	body := `{"name":"bge-large","parameters":{"provider":"openai","base_url":"https://embed.example/v1","embedding_parameters":{"dimension":2048}},"type":"Embedding"}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/models/"+model.ID, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, called)
}

func TestAuditModelWriteAllowsChatAndRerankIdentityPut(t *testing.T) {
	for _, kind := range []types.ModelType{types.ModelTypeKnowledgeQA, types.ModelTypeRerank} {
		t.Run(string(kind), func(t *testing.T) {
			fixture, admin, model := newEmbeddingGuardFixture(t, kind)
			kb := fixture.kb(admin, "正文库")
			require.NoError(t, fixture.db.Exec("UPDATE knowledge_bases SET summary_model_id=? WHERE id=?", model.ID, kb).Error)
			called := false
			router := newGuardRouter(admin, fixture.svc, &called)
			body := `{"name":"renamed","parameters":{"provider":"openai","base_url":"https://embed.example/v1","embedding_parameters":{"dimension":1024}},"type":"` + string(kind) + `"}`
			request := httptest.NewRequest(http.MethodPut, "/api/v1/models/"+model.ID, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.True(t, called)
		})
	}
}

func setupPolicyEmbeddingFixture(t *testing.T) (*fixture, Actor, *types.Model, *types.Model, *types.Model) {
	t.Helper()
	fixture, admin, models := newModelCheckFixture(t)
	models.model.Type = types.ModelTypeKnowledgeQA
	models.model.IsBuiltin = true
	require.NoError(t, fixture.db.Model(&models.model).UpdateColumns(map[string]any{"is_builtin": true, "type": string(types.ModelTypeKnowledgeQA)}).Error)
	vectorA := &types.Model{
		ID: "vector-a", TenantID: admin.TenantID, Name: "bge-m3-a", Type: types.ModelTypeEmbedding,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive, IsBuiltin: true,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://a.example/v1",
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}},
	}
	vectorB := &types.Model{
		ID: "vector-b", TenantID: admin.TenantID, Name: "bge-m3-b", Type: types.ModelTypeEmbedding,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive, IsBuiltin: true,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://b.example/v1",
			EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}},
	}
	rerank := &types.Model{
		ID: "rerank-a", TenantID: admin.TenantID, Name: "rerank-a", Type: types.ModelTypeRerank,
		Source: types.ModelSourceRemote, Status: types.ModelStatusActive, IsBuiltin: true,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://r.example/v1"},
	}
	require.NoError(t, fixture.db.Create(vectorA).Error)
	require.NoError(t, fixture.db.Create(vectorB).Error)
	require.NoError(t, fixture.db.Create(rerank).Error)
	fixture.svc.models = embeddingTestModels{
		checkTestModels: models,
		list:            []*types.Model{&models.model, vectorA, vectorB, rerank},
	}
	for _, checked := range []*types.Model{vectorB, rerank} {
		require.NoError(t, fixture.db.Create(&modelCheck{
			ModelID: checked.ID, ModelVersion: checked.UpdatedAt.UnixMicro(), OK: true, At: fixture.clock,
		}).Error)
	}
	require.NoError(t, fixture.db.Exec(
		"UPDATE bank_model_policy SET revision=1, text_id=?, embedding_id=?, rerank_id='' WHERE id=1",
		models.model.ID, vectorA.ID,
	).Error)
	return fixture, admin, vectorA, vectorB, rerank
}

func TestBankModelPolicyEmbeddingChangeConfirmationHTTP(t *testing.T) {
	fixture, admin, vectorA, vectorB, rerank := setupPolicyEmbeddingFixture(t)
	ctx := context.Background()
	policy, _, err := fixture.svc.adminPolicy(ctx, admin)
	require.NoError(t, err)
	require.Equal(t, vectorA.ID, policy.Defaults.Embedding)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api/v1/bank/space")
	group.Use(func(c *gin.Context) {
		c.Set(actorKey, admin)
		c.Request = c.Request.WithContext(guardWebContext(c.Request.Context(), admin))
		c.Next()
	})
	fixture.svc.registerModelPolicy(group)

	put := func(body map[string]any) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		request := httptest.NewRequest(http.MethodPut, "/api/v1/bank/space/admin/model-policy", strings.NewReader(string(encoded)))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	base := func() map[string]any {
		return map[string]any{
			"revision": 1,
			"defaults": map[string]any{"text": "check-target", "embedding": vectorB.ID, "rerank": ""},
		}
	}

	recorder := put(base())
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	body := base()
	body["embedding_change"] = map[string]any{"from": vectorA.ID, "to": vectorB.ID, "acknowledged": false}
	recorder = put(body)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	body = base()
	body["embedding_change"] = map[string]any{"from": "stale-vector", "to": vectorB.ID, "acknowledged": true}
	recorder = put(body)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	body = base()
	body["embedding_change"] = map[string]any{"from": vectorA.ID, "to": "wrong-target", "acknowledged": true}
	recorder = put(body)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	current, err := fixture.svc.readPolicy(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, current.Revision)
	require.Equal(t, vectorA.ID, current.Defaults.Embedding)

	body = base()
	body["embedding_change"] = map[string]any{"from": vectorA.ID, "to": vectorB.ID, "acknowledged": true}
	recorder = put(body)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var saved struct {
		Success bool        `json:"success"`
		Data    modelPolicy `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &saved))
	require.True(t, saved.Success)
	require.Equal(t, 2, saved.Data.Revision)
	require.Equal(t, vectorB.ID, saved.Data.Defaults.Embedding)

	var event types.AuditLog
	require.NoError(t, fixture.db.Where("action = ?", "bank.model.defaults").Order("id DESC").Take(&event).Error)
	var details map[string]any
	require.NoError(t, json.Unmarshal(event.Details, &details))
	change, ok := details["embedding_change"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, vectorA.ID, change["from"])
	require.Equal(t, vectorB.ID, change["to"])

	// Conversation / rerank slot changes do not require embedding confirmation.
	rerankBody := map[string]any{
		"revision": 2,
		"defaults": map[string]any{"text": "check-target", "embedding": vectorB.ID, "rerank": rerank.ID},
	}
	recorder = put(rerankBody)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &saved))
	require.Equal(t, 3, saved.Data.Revision)
	require.Equal(t, rerank.ID, saved.Data.Defaults.Rerank)
	require.Equal(t, vectorB.ID, saved.Data.Defaults.Embedding)
}
