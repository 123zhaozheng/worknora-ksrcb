package bankspace

import (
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
	require.Equal(t, "vector", LibraryModel(models, vector.Type).ID)
	require.Equal(t, "builtin", LibraryModel(models, vector.Type).Source)
	require.Equal(t, "vector", selectedSlot(models, vector.Type, "vector", "bound").ID)
	require.Empty(t, selectedSlot(models, vector.Type, "other-tenant", "bound").ID)
	other.Status = "download_failed"
	require.Equal(t, "vector", LibraryModel(models, vector.Type).ID)
	vector.Status = "download_failed"
	require.Empty(t, LibraryModel(models, vector.Type).ID)
	encoded, err := json.Marshal(slot)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private")
	require.NotContains(t, string(encoded), "internal-name")
}

func TestBankUsageRerank(t *testing.T) {
	kind := types.ModelTypeRerank
	rank := &types.Model{ID: "rank", Type: kind, IsBuiltin: true, IsDefault: true, Status: types.ModelStatusActive}
	second := &types.Model{ID: "second", Type: kind, Status: rank.Status, DefaultFor: []string{string(kind)}}
	models := []*types.Model{rank, second}
	require.Equal(t, "missing", policySlot(nil, kind, "").Source)
	require.Equal(t, "builtin", policySlot(models, kind, "").Source)
	require.Equal(t, "unavailable", policySlot(models, kind, "second").Source)
	second.IsBuiltin = true
	require.Equal(t, "second", policySlot(models, kind, "second").ID)
	require.Equal(t, "bank", policySlot(models, kind, "second").Source)
}
