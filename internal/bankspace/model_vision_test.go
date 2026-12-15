package bankspace

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func requireVisionProbeImage(test *testing.T, raw []byte) {
	test.Helper()
	require.NotEmpty(test, raw)
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	require.NoError(test, err)
	require.Positive(test, config.Width)
	require.Positive(test, config.Height)
}

func requireVisionProbePayload(test *testing.T, raw []byte) {
	test.Helper()
	var payload map[string]any
	require.NoError(test, json.Unmarshal(raw, &payload))
	items, _ := payload["messages"].([]any)
	if len(items) == 0 {
		items, _ = payload["input"].([]any)
	}
	require.NotEmpty(test, items, "probe payload has no user messages: %s", raw)
	message, ok := items[0].(map[string]any)
	require.True(test, ok)
	require.Equal(test, "user", message["role"])
	parts, ok := message["content"].([]any)
	require.True(test, ok)
	var text, imageURL string
	for _, rawPart := range parts {
		part, ok := rawPart.(map[string]any)
		require.True(test, ok)
		switch part["type"] {
		case "text", "input_text":
			text, _ = part["text"].(string)
		case "image_url":
			image, ok := part["image_url"].(map[string]any)
			require.True(test, ok)
			imageURL, _ = image["url"].(string)
		case "input_image":
			imageURL, _ = part["image_url"].(string)
		}
	}
	require.Equal(test, visionProbePrompt, text)
	const prefix = "data:image/png;base64,"
	require.True(test, strings.HasPrefix(imageURL, prefix))
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(imageURL, prefix))
	require.NoError(test, err)
	require.Equal(test, visionProbeImage(), decoded)
	requireVisionProbeImage(test, decoded)
}

func TestShouldRetryWithoutImagesRespectsRequiredImages(test *testing.T) {
	err := &api.HTTPError{StatusCode: http.StatusBadRequest, Body: "image input not supported"}
	require.True(test, api.ShouldRetryWithoutImages(context.Background(), err))
	require.False(test, api.ShouldRetryWithoutImages(api.WithRequiredImages(context.Background()), err))
}

func TestVisionProbeBlocksImageStrippingRetry(test *testing.T) {
	configureDiscovery(test, "", "127.0.0.1")
	protocols := []struct {
		name       string
		pathSuffix string
		config     vlm.Config
		success    string
	}{
		{
			"chat-completions",
			"/chat/completions",
			vlm.Config{Source: types.ModelSourceRemote, Provider: providers.GenericID, ModelName: "vision-test", APIKey: "test-key"},
			`{"choices":[{"message":{"content":"OK"}}]}`,
		},
		{
			"responses",
			"/responses",
			vlm.Config{
				Source: types.ModelSourceRemote, Provider: providers.GenericID, ModelName: "vision-test", APIKey: "test-key",
				Spec: &types.ModelSpecOverride{API: string(api.APIOpenAIResponses)},
			},
			`{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`,
		},
		{
			"anthropic-messages",
			"/v1/messages",
			vlm.Config{Source: types.ModelSourceRemote, Provider: providers.AnthropicID, ModelName: "claude-sonnet-4-5", APIKey: "test-key"},
			`{"content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn"}`,
		},
		{
			"google-generative-ai",
			":generateContent",
			vlm.Config{Source: types.ModelSourceRemote, Provider: providers.GeminiID, ModelName: "gemini-2.5-flash", APIKey: "test-key"},
			`{"candidates":[{"content":{"parts":[{"text":"OK"}]},"finishReason":"STOP"}]}`,
		},
	}
	encodedImage := base64.StdEncoding.EncodeToString(visionProbeImage())
	for _, item := range protocols {
		test.Run(item.name, func(test *testing.T) {
			var calls, imageCalls atomic.Int32
			paths := make(chan string, 4)
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				calls.Add(1)
				paths <- request.URL.Path
				raw, _ := io.ReadAll(request.Body)
				if strings.Contains(string(raw), encodedImage) {
					imageCalls.Add(1)
					writer.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(writer, `{"error":{"message":"model does not support image input"}}`)
					return
				}
				writer.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(writer, item.success)
			}))
			defer server.Close()
			config := item.config
			config.BaseURL = server.URL
			client, err := vlm.NewRemoteAPIVLM(&config)
			require.NoError(test, err)
			service := &Service{models: &checkTestModels{vision: client}}
			model := &types.Model{
				ID: "vision-probe", Name: config.ModelName, Type: types.ModelTypeVLLM, Source: types.ModelSourceRemote,
				Status: types.ModelStatusActive,
				Parameters: types.ModelParameters{
					Provider: config.Provider, BaseURL: server.URL, APIKey: config.APIKey, Spec: config.Spec,
				},
			}
			require.False(test, service.probeModel(context.Background(), model))
			require.Equal(test, int32(1), calls.Load())
			require.Equal(test, int32(1), imageCalls.Load())
			select {
			case path := <-paths:
				require.True(test, strings.HasSuffix(path, item.pathSuffix), path)
			default:
				test.Fatal("vision probe did not reach upstream")
			}
		})
	}
}

func TestModelConnectionCandidateVisionProbe(test *testing.T) {
	fixture, admin, _ := newConnectionFixture(test)
	type visionCall struct {
		path string
		body []byte
	}
	calls := make(chan visionCall, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		raw, _ := io.ReadAll(request.Body)
		calls <- visionCall{path: request.URL.Path, body: raw}
		writer.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(writer, `{"choices":[{"message":{"content":"OK"}}]}`)
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(test, base, "127.0.0.1")
	connID := createTestConnection(test, fixture, admin, base)
	response := connectionRequest(test, fixture, admin, http.MethodPost,
		"/admin/model-connections/"+connID+"/candidate-check",
		`{"provider":"generic","name":"vendor/vision-1","type":"VLLM","api_key":"candidate-key"}`)
	require.Equal(test, http.StatusOK, response.Code, response.Body.String())
	require.True(test, decodeData[candidateResult](test, response).OK)
	select {
	case call := <-calls:
		require.Equal(test, "/v1/chat/completions", call.path)
		requireVisionProbePayload(test, call.body)
	default:
		test.Fatal("connection candidate probe did not reach upstream")
	}
}
