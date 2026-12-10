package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestBankKBRedactsLegacyConfigurationWithoutChangingRuntime(t *testing.T) {
	t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
	kb := types.KnowledgeBase{Name: "合成手册", StorageConfig: types.StorageConfig{SecretID: "fake-access", SecretKey: "fake-secret", BucketName: "synthetic-bucket", PathPrefix: "internal-prefix", Endpoint: "private-storage.invalid", Provider: "s3"}, VLMConfig: types.VLMConfig{BaseURL: "private-vlm.invalid", APIKey: "fake-vlm", Enabled: true, ModelID: "model-choice"}}
	b, e := json.Marshal(&kb)
	require.NoError(t, e)
	for _, v := range []string{"fake-access", "fake-secret", "synthetic-bucket", "internal-prefix", "private-storage.invalid", "private-vlm.invalid", "fake-vlm"} {
		require.NotContains(t, string(b), v)
	}
	require.Contains(t, string(b), "model-choice")
	require.Equal(t, "private-storage.invalid", kb.StorageConfig.Endpoint)
	model := &types.Model{ID: "model-choice", Name: "embedding", Type: types.ModelTypeEmbedding, Parameters: types.ModelParameters{APIKey: "fake-secret", BaseURL: "private-vlm.invalid"}}
	cfg := (&InitializationHandler{}).buildConfigResponse(context.Background(), []*types.Model{model}, &kb, true)
	b, e = json.Marshal(cfg)
	require.NoError(t, e)
	require.Contains(t, string(b), "model-choice")
	require.NotContains(t, string(b), "credentials")
	require.NotContains(t, string(b), "private")
	route := gin.New()
	route.Use(middleware.ErrorHandler())
	route.POST("/knowledge-bases", (&KnowledgeBaseHandler{}).CreateKnowledgeBase)
	for _, input := range []string{`{"name":"Synthetic","storage_config":{"bucket_name":"fake","endpoint":"https://storage.invalid"}}`, `{"name":"Synthetic","cos_config":{"secret_key":"fake"}}`, `{"name":"Synthetic","vlm_config":{"base_url":"https://private.invalid"}}`} {
		r := httptest.NewRequest("POST", "/knowledge-bases", bytes.NewBufferString(input))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		route.ServeHTTP(w, r)
		require.Equal(t, 403, w.Code, w.Body.String())
	}
}
