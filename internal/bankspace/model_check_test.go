package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type checkTestModels struct {
	interfaces.ModelService
	model     types.Model
	lookupErr error
	lookups   int
	chat      chat.Chat
	embedder  embedding.Embedder
	ranker    rerank.Reranker
	vision    vlm.VLM
}

func (models *checkTestModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	models.lookups++
	model := models.model
	if id != model.ID || !model.IsBuiltin && types.MustTenantIDFromContext(ctx) != model.TenantID {
		return nil, errors.New("unexpected model")
	}
	return &model, models.lookupErr
}

func (models *checkTestModels) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{&models.model}, nil
}

func (models *checkTestModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	return models.chat, nil
}

func (models *checkTestModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return models.embedder, nil
}

func (models *checkTestModels) GetRerankModel(context.Context, string) (rerank.Reranker, error) {
	return models.ranker, nil
}

func (models *checkTestModels) GetVLMModel(context.Context, string) (vlm.VLM, error) {
	return models.vision, nil
}

type checkChatAPI = chat.Chat

type checkTestChat struct {
	checkChatAPI
	run func(context.Context) (*types.ChatResponse, error)
}

func (client checkTestChat) Chat(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	return client.run(ctx)
}

type checkTestEmbedding struct {
	embedding.Embedder
	vector []float32
}

func (client checkTestEmbedding) Embed(context.Context, string) ([]float32, error) {
	return client.vector, nil
}

type checkTestRanker struct {
	rerank.Reranker
	results []rerank.RankResult
}

func (client checkTestRanker) Rerank(context.Context, string, []string) ([]rerank.RankResult, error) {
	return client.results, nil
}

type checkTestVLM struct {
	vlm.VLM
	run func(context.Context, [][]byte, string) (string, error)
}

func (client checkTestVLM) Predict(ctx context.Context, images [][]byte, prompt string) (string, error) {
	return client.run(ctx, images, prompt)
}

type checkTestAudit struct {
	interfaces.AuditLogService
	db *gorm.DB
}

func (audit checkTestAudit) Log(ctx context.Context, event *types.AuditLog) error {
	return audit.db.WithContext(ctx).Create(event).Error
}

func newModelCheckFixture(test *testing.T) (*fixture, Actor, *checkTestModels) {
	test.Helper()
	fixture := newFixture(test)
	admin := fixture.user("model-admin", true)
	require.NoError(test, fixture.db.AutoMigrate(&types.Model{}, &types.AuditLog{}))
	models := &checkTestModels{model: types.Model{
		ID: "check-target", TenantID: admin.TenantID, IsBuiltin: true, Type: types.ModelTypeKnowledgeQA,
		Name: "private-model", Source: types.ModelSourceRemote, Status: types.ModelStatusActive,
		Parameters: types.ModelParameters{Provider: "openai", APIKey: "private-key"},
		UpdatedAt:  fixture.clock.Add(123456 * time.Microsecond),
	}}
	require.NoError(test, fixture.db.Create(&models.model).Error)
	fixture.svc.models = models
	fixture.svc.search = &searchServices{audit: func(tx *gorm.DB) interfaces.AuditLogService {
		return checkTestAudit{db: tx}
	}}
	return fixture, admin, models
}

func TestBankModelCheckUpsertAndAudit(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	ctx := context.Background()
	models.chat = checkTestChat{run: func(probe context.Context) (*types.ChatResponse, error) {
		deadline, bounded := probe.Deadline()
		require.True(test, bounded)
		require.LessOrEqual(test, time.Until(deadline), 15*time.Second)
		return &types.ChatResponse{Content: "private-reply"}, nil
	}}
	result, err := fixture.svc.checkModel(ctx, admin, models.model.ID)
	require.NoError(test, err)
	require.True(test, result.OK)
	require.Equal(test, models.model.UpdatedAt.UnixMicro(), result.ModelVersion)
	require.Equal(test, fixture.clock.UTC(), result.At)
	require.GreaterOrEqual(test, result.LatencyMS, int64(0))
	policy, _, err := fixture.svc.adminPolicy(ctx, admin)
	require.NoError(test, err)
	require.True(test, policy.Checks[models.model.ID].OK)

	fixture.clock = fixture.clock.Add(time.Minute)
	models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "private-reply"}, errors.New("private-key provider failure")
	}}
	result, err = fixture.svc.checkModel(ctx, admin, models.model.ID)
	require.NoError(test, err)
	require.False(test, result.OK)
	encoded, err := json.Marshal(result)
	require.NoError(test, err)
	var fields map[string]any
	require.NoError(test, json.Unmarshal(encoded, &fields))
	require.Len(test, fields, 3)
	require.Equal(test, false, fields["ok"])
	require.Equal(test, fixture.clock.UTC().Format(time.RFC3339), fields["at"])
	require.Equal(test, float64(result.LatencyMS), fields["latency_ms"])

	var rows []modelCheck
	require.NoError(test, fixture.db.Find(&rows).Error)
	require.Equal(test, []modelCheck{*result}, rows)
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, 2)
	for index, event := range events {
		require.Equal(test, types.AuditAction("bank.model.check"), event.Action)
		require.Equal(test, models.model.ID, event.TargetID)
		require.Equal(test, admin.UserID, event.ActorUserID)
		require.JSONEq(test, []string{`{"ok":true}`, `{"ok":false}`}[index], string(event.Details))
	}
	require.Equal(test, types.AuditOutcomeSuccess, events[0].Outcome)
	require.Equal(test, types.AuditOutcomeFailed, events[1].Outcome)
}

func TestBankModelCheckProbe(test *testing.T) {
	models := &checkTestModels{}
	service := &Service{models: models}
	model := types.Model{ID: "probe", Status: types.ModelStatusActive, Source: types.ModelSourceRemote,
		Parameters: types.ModelParameters{Provider: "generic"}}
	probe := func() bool { return service.probeModel(context.Background(), &model) }

	model.Type = types.ModelTypeEmbedding
	model.Parameters.EmbeddingParameters.Dimension = 2
	models.embedder = checkTestEmbedding{vector: []float32{1, 2}}
	require.True(test, probe())
	for _, vector := range [][]float32{nil, {1}, {1, 2, 3}, {1, float32(math.NaN())}} {
		models.embedder = checkTestEmbedding{vector: vector}
		require.False(test, probe())
	}
	model.Parameters.EmbeddingParameters.Dimension = 0
	models.embedder = checkTestEmbedding{vector: []float32{1, 2}}
	require.False(test, probe())

	model.Type = types.ModelTypeRerank
	models.ranker = checkTestRanker{results: []rerank.RankResult{{Index: 1}, {Index: 0}}}
	require.True(test, probe())
	for _, results := range [][]rerank.RankResult{nil, {{Index: -1}}, {{Index: 2}}, {{}, {}}, {{RelevanceScore: math.Inf(1)}}} {
		models.ranker = checkTestRanker{results: results}
		require.False(test, probe())
	}

	model.Type = types.ModelTypeKnowledgeQA
	models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: "  \n"}, nil
	}}
	require.False(test, probe())
	models.chat = nil
	require.False(test, probe())

	model.Type = types.ModelTypeVLLM
	var gotImages [][]byte
	var gotPrompt string
	models.vision = checkTestVLM{run: func(_ context.Context, images [][]byte, prompt string) (string, error) {
		gotImages, gotPrompt = images, prompt
		return "OK", nil
	}}
	require.True(test, probe())
	require.Equal(test, [][]byte{visionProbeImage()}, gotImages)
	requireVisionProbeImage(test, gotImages[0])
	require.Equal(test, visionProbePrompt, gotPrompt)
	models.vision = checkTestVLM{run: func(context.Context, [][]byte, string) (string, error) {
		return " \n", nil
	}}
	require.False(test, probe())
	models.vision = checkTestVLM{run: func(context.Context, [][]byte, string) (string, error) {
		return "OK", errors.New("private failure")
	}}
	require.False(test, probe())
	models.vision = nil
	require.False(test, probe())

	model.Type = types.ModelTypeASR
	require.False(test, probe())
}

func TestBankModelCheckCredentialsAndAccess(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	ctx := context.Background()
	_, err := fixture.svc.checkModel(ctx, fixture.user("reader", false), models.model.ID)
	require.ErrorIs(test, err, ErrForbidden)
	require.Zero(test, models.lookups)
	models.lookupErr = errors.New("private-key")
	_, err = fixture.svc.checkModel(ctx, admin, models.model.ID)
	require.Equal(test, ErrUnavailable, err)
	models.lookupErr = nil
	calls := 0
	models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
		calls++
		return &types.ChatResponse{Content: "OK"}, nil
	}}
	models.model.Parameters.APIKey = "  "
	result, err := fixture.svc.checkModel(ctx, admin, models.model.ID)
	require.NoError(test, err)
	require.False(test, result.OK)
	require.Zero(test, calls)
	models.model.Parameters.APIKey = ""
	models.model.Source = types.ModelSourceLocal
	require.True(test, fixture.svc.probeModel(ctx, &models.model))
	models.model.Source = types.ModelSourceRemote
	models.model.Parameters.Provider = "generic"
	require.True(test, fixture.svc.probeModel(ctx, &models.model))
	models.model.Parameters.Provider = "weknoracloud"
	models.model.Parameters.AppID = "test-id"
	models.model.Parameters.AppSecret = "test-secret"
	require.True(test, fixture.svc.probeModel(ctx, &models.model))
	require.Equal(test, 3, calls)
}

func TestBankModelCheckAdminRevokedDuringProbe(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
		require.NoError(test, fixture.db.Exec("UPDATE users SET is_system_admin=? WHERE id=?", false, admin.UserID).Error)
		return &types.ChatResponse{Content: "OK"}, nil
	}}
	check, err := fixture.svc.checkModel(context.Background(), admin, models.model.ID)
	require.ErrorIs(test, err, ErrForbidden)
	require.Nil(test, check)
	var count int64
	require.NoError(test, fixture.db.Model(&modelCheck{}).Count(&count).Error)
	require.Zero(test, count)
}

func TestBankModelCheckVersionAndRollback(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	ctx := context.Background()
	id := models.model.ID
	var duringProbe func()
	models.chat = checkTestChat{run: func(context.Context) (*types.ChatResponse, error) {
		if duringProbe != nil {
			duringProbe()
		}
		return &types.ChatResponse{Content: "OK"}, nil
	}}
	check, err := fixture.svc.checkModel(ctx, admin, id)
	require.NoError(test, err)
	require.True(test, check.OK)
	changeVersion := func(delta time.Duration) {
		models.model.UpdatedAt = models.model.UpdatedAt.Add(delta)
		require.NoError(test, fixture.db.Model(&models.model).UpdateColumn("updated_at", models.model.UpdatedAt).Error)
	}
	changeVersion(time.Microsecond)
	policy, _, err := fixture.svc.adminPolicy(ctx, admin)
	require.NoError(test, err)
	require.NotContains(test, policy.Checks, id)
	duringProbe = func() {
		changeVersion(-2 * time.Microsecond)
		duringProbe = nil
		newer, err := fixture.svc.checkModel(ctx, admin, id)
		require.NoError(test, err)
		require.True(test, newer.OK)
	}
	stale, err := fixture.svc.checkModel(ctx, admin, id)
	require.NoError(test, err)
	require.False(test, stale.OK)
	fixture.svc.search = nil
	models.chat = nil
	_, err = fixture.svc.checkModel(ctx, admin, id)
	require.ErrorIs(test, err, ErrUnavailable)
	var saved modelCheck
	require.NoError(test, fixture.db.Take(&saved).Error)
	require.True(test, saved.OK)
	require.Equal(test, models.model.UpdatedAt.UnixMicro(), saved.ModelVersion)
}

func TestBankModelCheckTimeout(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	models.chat = checkTestChat{run: func(probe context.Context) (*types.ChatResponse, error) {
		<-probe.Done()
		return &types.ChatResponse{Content: "late"}, nil
	}}
	result, err := fixture.svc.checkModel(ctx, admin, models.model.ID)
	require.NoError(test, err)
	require.False(test, result.OK)
	var saved modelCheck
	require.NoError(test, fixture.db.Take(&saved).Error)
	require.Equal(test, *result, saved)
}
