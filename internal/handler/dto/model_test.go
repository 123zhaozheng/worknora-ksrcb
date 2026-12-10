package dto

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModelResponse_BuiltinStripsTenantConfig(t *testing.T) {
	m := &types.Model{
		ID:        "builtin-1",
		IsBuiltin: true,
		Parameters: types.ModelParameters{
			BaseURL:        "https://tenant-private.example.com",
			APIKey:         "should-not-leak",
			AppID:          "tenant-app-id",
			SupportsVision: true,
			ExtraConfig:    map[string]string{"region": "cn-hangzhou"},
		},
	}
	resp := NewModelResponse(adminContext(), m)
	assert.Empty(t, resp.Parameters.BaseURL,
		"builtin must not leak per-tenant base URL")
	assert.Empty(t, resp.Parameters.AppID,
		"builtin must not leak per-tenant app_id")
	assert.Nil(t, resp.Parameters.ExtraConfig,
		"builtin must not leak per-tenant extra_config")
	assert.True(t, resp.Parameters.SupportsVision,
		"capability metadata must survive (not per-tenant)")

	body, _ := json.Marshal(resp)
	assert.False(t, strings.Contains(string(body), "should-not-leak"))
	assert.False(t, strings.Contains(string(body), "tenant-private.example.com"))
}

func TestModelResponse_ViewerStripsIntegrationDetail(t *testing.T) {
	m := &types.Model{
		ID: "m-2",
		Parameters: types.ModelParameters{
			BaseURL:       "https://tenant-private.example.com",
			CustomHeaders: map[string]string{"Authorization": "Bearer secret"},
			ExtraConfig:   map[string]string{"region": "cn-hangzhou"},
		},
	}
	resp := NewModelResponse(viewerContext(), m)
	assert.Empty(t, resp.Parameters.BaseURL)
	assert.Nil(t, resp.Parameters.CustomHeaders)
	assert.Nil(t, resp.Parameters.ExtraConfig)
}

// registerSecretExtraVendor adds a vendor whose extra_config carries a real
// credential, the way LKEAP / Volcengine rerank declare secret_key.
func registerSecretExtraVendor(t *testing.T) string {
	t.Helper()
	id := "dto-secret-extra-vendor"
	modelruntime.Register(&providers.Definition{
		ID:          id,
		Name:        "Secret Extra Vendor",
		ModelTypes:  []types.ModelType{types.ModelTypeRerank},
		URLPatterns: []string{"secret-extra-vendor.example.com"},
		ExtraFields: []providers.ExtraField{
			{Key: "secret_key", Label: "Secret Key", Type: "password", Secret: true},
			{Key: "region", Label: "Region", Type: "string"},
		},
	})
	return id
}

// PUT replaces extra_config wholesale and GET redacts the secret, so the
// save that follows an unrelated edit must not erase the stored key.
func TestPreserveStoredSecretExtras(t *testing.T) {
	provider := registerSecretExtraVendor(t)
	stored := map[string]string{"secret_key": "cam-secret-stored", "region": "ap-guangzhou"}
	sameVendor := VendorRef{Provider: provider}

	t.Run("incoming omits the key", func(t *testing.T) {
		got := PreserveStoredSecretExtras(
			stored, map[string]string{"region": "ap-beijing"}, sameVendor, sameVendor)
		assert.Equal(t, "cam-secret-stored", got["secret_key"])
		assert.Equal(t, "ap-beijing", got["region"], "non-secret edits still apply")
	})
	t.Run("incoming carries an empty or masked value", func(t *testing.T) {
		for _, masked := range []string{"", "   ", "******", "••••"} {
			got := PreserveStoredSecretExtras(
				stored, map[string]string{"secret_key": masked}, sameVendor, sameVendor)
			assert.Equal(t, "cam-secret-stored", got["secret_key"], "masked value %q means unchanged", masked)
		}
	})
	t.Run("incoming carries a new value", func(t *testing.T) {
		got := PreserveStoredSecretExtras(
			stored, map[string]string{"secret_key": "cam-secret-rotated"}, sameVendor, sameVendor)
		assert.Equal(t, "cam-secret-rotated", got["secret_key"])
	})
	t.Run("nil incoming keeps the whole stored map", func(t *testing.T) {
		assert.Equal(t, stored, PreserveStoredSecretExtras(stored, nil, sameVendor, sameVendor))
	})
	t.Run("unknown stored provider passes the map through", func(t *testing.T) {
		in := map[string]string{"secret_key": ""}
		assert.Equal(t, in,
			PreserveStoredSecretExtras(stored, in, VendorRef{Provider: "no-such-vendor"}, sameVendor))
	})
	t.Run("a request naming no vendor is not a vendor change", func(t *testing.T) {
		got := PreserveStoredSecretExtras(stored, map[string]string{}, sameVendor, VendorRef{})
		assert.Equal(t, "cam-secret-stored", got["secret_key"])
	})

	// Switching the row to another vendor leaves the credential behind: it
	// authenticates the account of the integration being replaced.
	t.Run("vendor change drops the stored secret", func(t *testing.T) {
		other := VendorRef{Provider: "openai"}
		got := PreserveStoredSecretExtras(stored, map[string]string{"api": "openai_completions"}, sameVendor, other)
		assert.NotContains(t, got, "secret_key")
		assert.Equal(t, "openai_completions", got["api"])
	})
	t.Run("vendor change drops a masked secret instead of refilling it", func(t *testing.T) {
		other := VendorRef{Provider: "openai"}
		got := PreserveStoredSecretExtras(stored, map[string]string{"secret_key": "****"}, sameVendor, other)
		assert.NotContains(t, got, "secret_key")
	})
	t.Run("vendor change keeps a value the user typed", func(t *testing.T) {
		other := VendorRef{Provider: "openai"}
		got := PreserveStoredSecretExtras(stored, map[string]string{"secret_key": "typed-now"}, sameVendor, other)
		assert.Equal(t, "typed-now", got["secret_key"])
	})
	t.Run("vendor change with no extra_config at all", func(t *testing.T) {
		got := PreserveStoredSecretExtras(stored, nil, sameVendor, VendorRef{Provider: "openai"})
		assert.NotContains(t, got, "secret_key")
		assert.Equal(t, "ap-guangzhou", got["region"], "non-secret settings are not credentials")
		assert.Equal(t, "cam-secret-stored", stored["secret_key"], "the stored map is not mutated")
	})
	t.Run("a legacy row is matched by endpoint, not treated as a switch", func(t *testing.T) {
		legacy := VendorRef{BaseURL: "https://secret-extra-vendor.example.com/v1"}
		got := PreserveStoredSecretExtras(stored, map[string]string{}, legacy, legacy)
		assert.Equal(t, "cam-secret-stored", got["secret_key"])
	})
}

func TestHasAllSecretExtras(t *testing.T) {
	provider := registerSecretExtraVendor(t)
	assert.True(t, HasAllSecretExtras(provider, "", map[string]string{"secret_key": "cam-secret"}))
	assert.False(t, HasAllSecretExtras(provider, "", map[string]string{"region": "ap-guangzhou"}))
	assert.False(t, HasAllSecretExtras(provider, "", map[string]string{"secret_key": "****"}))
	assert.True(t, HasAllSecretExtras("no-such-vendor", "", nil), "a vendor with no secret extras is complete")
}

func TestModelResponse_NilSafe(t *testing.T) {
	assert.Nil(t, NewModelResponse(adminContext(), nil))
	assert.Equal(t, []*ModelResponse{}, NewModelResponses(adminContext(), nil))
}

func TestNewModelResponseReportsEmbeddingInputModalities(t *testing.T) {
	// Whether an embedding model maps images into the same space as text is
	// what decides if a knowledge base can store image vectors. The catalog
	// knows it for listed models; a row can declare it through spec.input.
	declare := func(input ...string) *types.ModelSpecOverride { return &types.ModelSpecOverride{Input: input} }
	embedding := func(provider, name string, spec *types.ModelSpecOverride) *types.Model {
		return &types.Model{
			ID: "e1", Name: name, Type: types.ModelTypeEmbedding, Source: types.ModelSourceRemote,
			Parameters: types.ModelParameters{Provider: provider, Spec: spec},
		}
	}
	viewer := context.WithValue(context.Background(), types.TenantRoleContextKey, types.TenantRoleViewer)
	cases := []struct {
		name  string
		model *types.Model
		image bool
	}{
		{"catalog multimodal", embedding("volcengine", "doubao-embedding-vision-251215", nil), true},
		{"catalog pattern", embedding("aliyun", "qwen3-vl-embedding", nil), true},
		{"catalog text only", embedding("openai", "text-embedding-3-small", nil), false},
		{"row declares image", embedding("openai", "my-clip", declare("text", "image")), true},
		{"row narrows catalog", embedding("jina", "jina-embeddings-v4", declare("text")), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A viewer never sees spec, but the capability it implies is
			// not configuration and stays visible.
			caps := NewModelResponse(viewer, tc.model).Capabilities
			require.NotNil(t, caps)
			assert.Equal(t, tc.image, slices.Contains(caps.Input, "image"), "input=%v", caps.Input)
			assert.Empty(t, caps.ThinkingLevels, "an embedding model does not think")
		})
	}
}
