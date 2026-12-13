package bankspace

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestBankUsageSelections(t *testing.T) {
	vector := &types.Model{ID: "vector", Name: "internal-name", DisplayName: "向量甲", Type: types.ModelTypeEmbedding,
		Status: types.ModelStatusActive, IsBuiltin: true, Parameters: types.ModelParameters{
			Provider: "openai", APIKey: "private-value", BaseURL: "private-address", EmbeddingParameters: types.EmbeddingParameters{Dimension: 1024}}}
	other := &types.Model{ID: "alternative", Type: vector.Type, Status: vector.Status, IsBuiltin: true}
	models := []*types.Model{vector, other}
	require.Equal(t, "missing", LibraryModel(nil, vector.Type).Source)
	require.Equal(t, "single", LibraryModel(models[:1], vector.Type).Source)
	require.Empty(t, LibraryModel(models, vector.Type).ID)
	vector.IsDefault = true
	slot := LibraryModel(models, vector.Type)
	require.Equal(t, ModelSlot{ID: "vector", Name: "向量甲", Provider: "openai", Source: "builtin", Dimension: 1024}, slot)
	other.DefaultFor = []string{string(vector.Type)}
	require.Equal(t, "alternative", LibraryModel(models, vector.Type).ID)
	require.Equal(t, "workspace", LibraryModel(models, vector.Type).Source)
	require.Equal(t, "vector", selectedSlot(models, vector.Type, "vector", "bound").ID)
	require.Empty(t, selectedSlot(models, vector.Type, "other-tenant", "bound").ID)
	other.Status = "download_failed"
	require.Empty(t, LibraryModel(models, vector.Type).ID)
	encoded, err := json.Marshal(slot)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private")
	require.NotContains(t, string(encoded), "internal-name")
}

func TestBankUsageRerank(t *testing.T) {
	ctx := context.Background()
	rank := &types.Model{ID: "rank", Type: types.ModelTypeRerank, IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive}
	second := &types.Model{ID: "second", Type: rank.Type, Status: rank.Status}
	models := []*types.Model{rank, second}
	require.Equal(t, "missing", rerankSlot(ctx, nil).Source)
	require.Equal(t, "builtin", rerankSlot(ctx, models).Source)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &types.Tenant{
		RetrievalConfig: &types.RetrievalConfig{RerankModelID: "second"},
	})
	require.Equal(t, "second", rerankSlot(ctx, models).ID)
	require.Equal(t, "unavailable", rerankSlot(ctx, models[:1]).Source)
}
