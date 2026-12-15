package bankspace

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type policyModels struct {
	*checkTestModels
	alternative *types.Model
}

func TestBankCredentialTarget(t *testing.T) {
	fixture, admin, models := newModelCheckFixture(t)
	models.model.Parameters.BaseURL = "https://example.invalid/v1"
	for _, testCase := range []struct {
		body   string
		denied bool
	}{
		{`{"provider":"openai","modelId":"check-target","baseUrl":"https://example.invalid/v1/"}`, false},
		{`{"provider":"openai","modelId":"check-target","baseUrl":"https://example.invalid/v2"}`, true},
		{`{"provider":"generic","modelId":"check-target","baseUrl":"https://example.invalid/v1"}`, true},
		{`{"provider":"openai","modelId":"check-target","baseUrl":"https://other.invalid/v1"}`, true},
	} {
		request, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx := types.WithExecutionTenant(context.Background(), admin.TenantID)
		request.Request = httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(testCase.body))
		err := fixture.svc.checkCredentialTarget(request, true)
		require.Equal(t, testCase.denied, err != nil)
	}
}

func (models policyModels) ListModels(context.Context) ([]*types.Model, error) {
	return []*types.Model{&models.model, models.alternative}, nil
}

func (models policyModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	if id == models.alternative.ID {
		return models.alternative, nil
	}
	return models.checkTestModels.GetModelByID(ctx, id)
}

func TestBankModelPolicyFirstSaveChecksInheritedSlots(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	ctx := context.Background()
	models.model.IsDefault, models.model.IsBuiltin = true, true
	require.NoError(test, fixture.db.Model(&models.model).UpdateColumn("is_builtin", true).Error)
	vector := &types.Model{ID: "shared-vector", IsBuiltin: true, Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive}
	require.NoError(test, fixture.db.Create(vector).Error)
	fixture.svc.models = policyModels{models, vector}
	policy, _, err := fixture.svc.adminPolicy(ctx, admin)
	require.NoError(test, err)
	require.Equal(test, models.model.ID, policy.Defaults.Text)
	policy.Defaults.Embedding = vector.ID
	policy.EmbeddingChange = &modelEmbeddingChange{From: "", To: vector.ID, Acknowledged: true}
	require.NoError(test, fixture.db.Create(&modelCheck{
		ModelID: vector.ID, ModelVersion: vector.UpdatedAt.UnixMicro(), OK: true, At: fixture.clock,
	}).Error)
	_, err = fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.ErrorIs(test, err, ErrInvalid)
	current, err := fixture.svc.readPolicy(ctx)
	require.NoError(test, err)
	require.Zero(test, current.Revision)
	require.NoError(test, fixture.db.Create(&modelCheck{
		ModelID: models.model.ID, ModelVersion: models.model.UpdatedAt.UnixMicro(), OK: true, At: fixture.clock,
	}).Error)
	saved, err := fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.NoError(test, err)
	require.Equal(test, policy.Defaults, saved.Defaults)
}

func TestBankModelPolicyCommit(t *testing.T) {
	fixture, admin, models := newModelCheckFixture(t)
	ctx := context.Background()
	models.model.IsDefault, models.model.IsBuiltin = true, true
	alternative := &types.Model{ID: "alternative", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive}
	fixture.svc.models = policyModels{models, alternative}
	staff := fixture.user("staff", false)
	policy, _, err := fixture.svc.adminPolicy(ctx, admin)
	require.NoError(t, err)
	require.Equal(t, models.model.ID, policy.Defaults.Text)
	policy.Defaults.Text = alternative.ID
	_, err = fixture.svc.saveModelPolicy(ctx, staff, *policy)
	require.ErrorIs(t, err, ErrForbidden)
	_, err = fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.ErrorIs(t, err, ErrInvalid)
	alternative.IsBuiltin = true
	require.NoError(t, fixture.db.Create(alternative).Error)
	_, err = fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.ErrorIs(t, err, ErrInvalid)
	require.NoError(t, fixture.db.Create(&modelCheck{ModelID: alternative.ID, ModelVersion: alternative.UpdatedAt.UnixMicro(), OK: true, At: fixture.clock}).Error)
	wrong := modelPolicy{Defaults: modelDefaults{Text: models.model.ID, Rerank: alternative.ID}}
	_, err = fixture.svc.saveModelPolicy(ctx, admin, wrong)
	require.ErrorIs(t, err, ErrInvalid)
	saved, err := fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.NoError(t, err)
	require.Equal(t, 1, saved.Revision)
	_, err = fixture.svc.saveModelPolicy(ctx, admin, *policy)
	require.ErrorIs(t, err, ErrConflict)
	preview, err := fixture.svc.modelUsage(ctx, staff, "", "")
	require.NoError(t, err)
	require.Equal(t, alternative.ID, preview.Text.ID)
	require.Equal(t, "bank", preview.Text.Source)
	alternative.IsBuiltin = false
	preview, err = fixture.svc.modelUsage(ctx, staff, "", "")
	require.NoError(t, err)
	require.Empty(t, preview.Text.ID)
	var events []types.AuditLog
	require.NoError(t, fixture.db.Find(&events).Error)
	require.Len(t, events, 1)
	require.Zero(t, events[0].TenantID)
	require.Contains(t, string(events[0].Details), `"revision":1`)
	require.NotContains(t, string(events[0].Details), "private-key")
}
