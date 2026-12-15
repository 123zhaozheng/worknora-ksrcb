package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/api/openaicompletions"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Run only in the configured self-test application environment. The probe
// sends synthetic data and never records the request, response or credentials.
func gatewayChat(t *testing.T) (chat.Chat, chat.ChatOptions) {
	t.Helper()
	if os.Getenv("KXZ_TEST_LIVE_GATEWAY") != "1" {
		t.Skip("opt in with KXZ_TEST_LIVE_GATEWAY=1 inside the configured self-test container")
	}
	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), os.Getenv("DB_PORT")),
		User: url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")), Path: os.Getenv("DB_NAME"),
		RawQuery: "sslmode=disable&default_transaction_read_only=on"}
	db, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal("cannot open configured read-only test database")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal("missing test database")
	}
	t.Cleanup(func() { sqlDB.Close() })
	models := service.NewModelService(repository.NewModelRepository(db), nil, nil, nil, nil)
	s := New(db, Options{Models: models})
	ctx := types.WithExecutionTenant(t.Context(), 0) // Only a built-in slot is eligible.
	model, err := s.answerGenerationModel(ctx)
	if err != nil || model == nil || model.Name != "deepseek-v4.1-flash-new" {
		t.Fatal("approved built-in QA model unavailable")
	}
	base, err := mcValidateConnectionBase(model.Parameters.BaseURL)
	if err != nil {
		t.Fatal("QA slot failed the application's gateway policy")
	}
	request, err := http.NewRequest(http.MethodPost, base+"/chat/completions", nil)
	if err != nil {
		t.Fatal("invalid QA endpoint")
	}
	if proxy, err := http.ProxyFromEnvironment(request); err != nil || proxy != nil {
		t.Fatal("the live probe requires a direct route")
	}
	profile, err := mcConnectionProfileFor(db, model.ID)
	if err != nil {
		t.Fatal("cannot read QA sampling profile")
	}
	client, err := s.answerChat(ctx, model)
	if err != nil || client == nil {
		t.Fatal("cannot initialize the configured QA model")
	}
	options := *answerGenerationOptions(model, profile)
	config, specialized := answerChatConfig(model)
	resolved, err := chat.Resolve(config)
	if err != nil || resolved.API != api.APIOpenAICompletions || mcCanonicalBase(resolved.BaseURL) != base {
		t.Fatal("unexpected gateway protocol or destination")
	}
	// Inspect only the public serializer with the live protocol settings.
	encoder := openaicompletions.New(openaicompletions.Config{
		Settings: resolved.OpenAICompletions, ThinkingLevels: resolved.ThinkingLevels, Reasoning: resolved.Spec.Reasoning,
	})
	probe := gatewayProbeOptions(options)
	probe.Temperature, probe.TemperatureSet = 0, true
	for _, choice := range []string{"auto", "required"} {
		probe.ToolChoice = choice
		*probe.ParallelToolCalls = choice == "required"
		body, err := encoder.BuildRequestBody([]chat.Message{{Role: "user", Content: "test"}}, &probe, true)
		if err != nil || body["tools"] == nil || body["stream"] != true {
			t.Fatal("cannot serialize tool request")
		}
		if specialized && fmt.Sprint(body["thinking"]) != "map[type:disabled]" {
			t.Fatal("QA reasoning switch missing")
		}
		t.Logf("serializer choice=%v parallel=%v temperature=%v top_p=%v max_tokens=%v max_completion_tokens=%v",
			body["tool_choice"], body["parallel_tool_calls"], body["temperature"], body["top_p"], body["max_tokens"], body["max_completion_tokens"])
	}
	return client, options
}

func gatewayProbeOptions(options chat.ChatOptions) chat.ChatOptions {
	options.ToolChoice = "auto"
	options.ParallelToolCalls = new(bool)
	options.Tools = []chat.Tool{{Type: "function", Function: chat.FunctionDef{
		Name: "lookup_color", Description: "Look up one synthetic color by its exact key.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`),
	}}}
	return options
}

func gatewayStream(t *testing.T, ctx context.Context, client chat.Chat, messages []chat.Message, opts chat.ChatOptions) types.ChatResponse {
	t.Helper()
	stream, err := client.ChatStream(ctx, messages, &opts)
	if err != nil {
		t.Fatal("stream could not start")
	}
	var reply types.ChatResponse
	frames, done := 0, 0
	for frame := range stream {
		frames++
		switch frame.ResponseType {
		case types.ResponseTypeThinking:
			reply.ReasoningContent += frame.Content
		case types.ResponseTypeError:
			t.Fatal("stream returned an error")
		case types.ResponseTypeAnswer:
			reply.Content += frame.Content
			if frame.Done {
				done++
				// The public client emits cumulative snapshots in index order.
				reply.FinishReason, reply.ToolCalls = frame.FinishReason, frame.ToolCalls
				reply.ReasoningMetadata, _ = frame.Data["reasoning_metadata"].(types.ProviderMetadata)
				reply.ReasoningSignature, _ = frame.Data["reasoning_signature"].(string)
			}
		}
		if frame.Usage != nil {
			reply.Usage = *frame.Usage
		}
	}
	if ctx.Err() != nil || done == 0 || reply.FinishReason == "" || reply.FinishReason == types.FinishReasonIncomplete {
		t.Fatal("incomplete stream")
	}
	t.Logf("frames=%d terminal_snapshots=%d finish=%s calls=%d tokens=%d reasoning_present=%t",
		frames, done, reply.FinishReason, len(reply.ToolCalls), reply.Usage.TotalTokens, reply.ReasoningContent != "")
	return reply
}

func TestAgentGatewayRoundTrip(t *testing.T) {
	client, profile := gatewayChat(t)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	messages := []chat.Message{
		{Role: "system", Content: "Follow the synthetic lookup protocol. Make exactly one function call per turn. Never simulate a function call in text."},
		{Role: "user", Content: "Use lookup_color with key alpha. If the result includes next_key, call lookup_color again using that exact key. Once a color is returned output only a JSON object with the field color. No markdown."},
	}
	opts := gatewayProbeOptions(profile)
	opts.Temperature, opts.TemperatureSet = 0, true
	t.Logf("auto temperature_set=%t temperature=%g top_p=%g max_tokens=%d", opts.TemperatureSet, opts.Temperature, opts.TopP, opts.MaxTokens)
	first, err := client.Chat(ctx, messages, &opts)
	if err != nil || first == nil {
		t.Fatal("first tool turn failed")
	}
	t.Logf("nonstream finish=%s calls=%d tokens=%d reasoning_present=%t", first.FinishReason, len(first.ToolCalls), first.Usage.TotalTokens, first.ReasoningContent != "")
	seen := map[string]bool{}
	for i, step := range []struct{ key, result string }{
		{"alpha", `{"next_key":"orchid42"}`}, {"orchid42", `{"color":"violet"}`},
	} {
		response := *first
		if i == 1 {
			response = gatewayStream(t, ctx, client, messages, opts)
		}
		if response.FinishReason != "tool_calls" || len(response.ToolCalls) != 1 {
			t.Fatalf("turn %d: expected one structured call", i+1)
		}
		call := response.ToolCalls[0]
		var args map[string]string
		if call.ID == "" || strings.HasPrefix(call.ID, "call_dsml_") || seen[call.ID] || call.Type != "function" ||
			call.Function.Name != "lookup_color" || json.Unmarshal([]byte(call.Function.Arguments), &args) != nil ||
			len(args) != 1 || args["key"] != step.key {
			t.Fatalf("turn %d: invalid tool identity, schema or argument", i+1)
		}
		seen[call.ID] = true
		messages = append(messages, chat.Message{
			Role: "assistant", Content: response.Content, ReasoningContent: response.ReasoningContent,
			ReasoningMetadata: response.ReasoningMetadata, ReasoningSignature: response.ReasoningSignature,
			ToolCalls: []chat.ToolCall{{ID: call.ID, Type: call.Type, ProviderMetadata: call.ProviderMetadata,
				Function: chat.FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments}}},
		}, chat.Message{Role: "tool", ToolCallID: call.ID, Content: step.result})
	}
	last := gatewayStream(t, ctx, client, messages, profile)
	var final map[string]string
	if last.FinishReason != "stop" || len(last.ToolCalls) != 0 || json.Unmarshal([]byte(last.Content), &final) != nil ||
		len(final) != 1 || final["color"] != "violet" {
		t.Fatal("unparseable or incorrect tool-free final answer")
	}
}

func TestAgentGatewayOptions(t *testing.T) {
	client, profile := gatewayChat(t)
	opts := gatewayProbeOptions(profile)
	opts.ToolChoice = "required"
	*opts.ParallelToolCalls = true
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	probe := []chat.Message{{Role: "user", Content: "In parallel use lookup_color for keys red and blue, one call for each."}}
	reply, err := client.Chat(ctx, probe, &opts)
	if err != nil || reply == nil {
		t.Log("optional required/parallel request unavailable")
	} else {
		t.Logf("requested required and parallel: finish=%s calls=%d tokens=%d", reply.FinishReason, len(reply.ToolCalls), reply.Usage.TotalTokens)
	}
	expired, stop := context.WithTimeout(t.Context(), time.Nanosecond)
	defer stop()
	<-expired.Done()
	if _, err := client.Chat(expired, probe, &opts); err == nil {
		t.Fatal("expired call succeeded")
	}
	streamCtx, abort := context.WithTimeout(t.Context(), 15*time.Second)
	defer abort()
	stream, err := client.ChatStream(streamCtx, []chat.Message{{Role: "user", Content: "Count from one to one hundred, each number on a line."}}, &profile)
	if err != nil {
		t.Fatal("cancellation probe unavailable")
	}
	partial := false
	for frame := range stream {
		if !partial && !frame.Done && frame.ResponseType == types.ResponseTypeAnswer && frame.Content != "" {
			partial = true
			abort()
		}
	}
	if !partial || streamCtx.Err() != context.Canceled {
		t.Fatal("did not cancel a partial answer")
	}
}
