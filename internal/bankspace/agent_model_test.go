package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"
)

type qaModelTestCall struct {
	messages []chat.Message
	options  chat.ChatOptions
}

type qaModelTestChat struct {
	mu       sync.Mutex
	chatFn   func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
	streamFn func(context.Context, []chat.Message, *chat.ChatOptions, chan<- types.StreamResponse) error
	calls    []qaModelTestCall
}

func (c *qaModelTestChat) Chat(
	ctx context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	options := chat.ChatOptions{}
	if opts != nil {
		options = *opts
	}
	c.mu.Lock()
	c.calls = append(c.calls, qaModelTestCall{
		messages: append([]chat.Message(nil), messages...),
		options:  options,
	})
	fn := c.chatFn
	c.mu.Unlock()
	if fn == nil {
		return nil, errors.New("unexpected non-stream chat call")
	}
	return fn(ctx, messages, &options)
}

func (c *qaModelTestChat) ChatStream(
	ctx context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	options := chat.ChatOptions{}
	if opts != nil {
		options = *opts
	}
	c.mu.Lock()
	c.calls = append(c.calls, qaModelTestCall{
		messages: append([]chat.Message(nil), messages...),
		options:  options,
	})
	fn := c.streamFn
	c.mu.Unlock()
	if fn == nil {
		return nil, errors.New("unexpected stream chat call")
	}
	ch := make(chan types.StreamResponse)
	go func() {
		defer close(ch)
		if err := fn(ctx, messages, &options, ch); err != nil {
			select {
			case ch <- types.StreamResponse{
				ResponseType: types.ResponseTypeError,
				Content:      "test stream callback failed",
				Done:         true,
			}:
			case <-ctx.Done():
			}
		}
	}()
	return ch, nil
}

func (c *qaModelTestChat) GetModelName() string { return "qa-model-test" }
func (c *qaModelTestChat) GetModelID() string   { return "qa-model-test-id" }

func (c *qaModelTestChat) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *qaModelTestChat) callAt(index int) qaModelTestCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[index]
}

func qaModelSend(ctx context.Context, ch chan<- types.StreamResponse, frames ...types.StreamResponse) {
	for _, frame := range frames {
		select {
		case ch <- frame:
		case <-ctx.Done():
			return
		}
	}
}

func qaTestColorTool() chat.Tool {
	return chat.Tool{
		Type: "function",
		Function: chat.FunctionDef{
			Name:        "lookup_color",
			Description: "Look up one color by its key.",
			Parameters: json.RawMessage(
				`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`,
			),
		},
	}
}

func TestQAChatModelGeneratePreservesOptionsAndReasoning(t *testing.T) {
	ctx := context.Background()
	tools := []chat.Tool{qaTestColorTool()}
	specs, _, err := prepareQAToolSpecs(tools)
	require.NoError(t, err)

	client := &qaModelTestChat{
		chatFn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
			return &types.ChatResponse{
				Content:            "最终回答",
				ReasoningContent:   "只在内存中保留的推理",
				ReasoningSignature: "sig-1",
				ReasoningMetadata: types.ProviderMetadata{
					"reasoning_details": json.RawMessage(`[{"type":"summary"}]`),
				},
				FinishReason: "stop",
				Usage:        types.TokenUsage{PromptTokens: 11, CompletionTokens: 3, TotalTokens: 14},
			}, nil
		},
	}
	base := chat.ChatOptions{
		Temperature:    0,
		TemperatureSet: true,
		TopP:           0.88,
		MaxTokens:      512,
		Tools:          []chat.Tool{qaTestColorTool()},
	}
	adapter, err := newQAChatModel(client, base, specs, nil)
	require.NoError(t, err)

	bound, err := adapter.WithTools([]*schema.ToolInfo{{Name: "lookup_color", Desc: "ignored when original schema exists"}})
	require.NoError(t, err)
	message, err := bound.Generate(
		ctx,
		[]*schema.Message{schema.SystemMessage("系统规则"), schema.UserMessage("问题")},
		model.WithTools([]*schema.ToolInfo{{Name: "lookup_color"}}),
		model.WithToolChoice(schema.ToolChoiceAllowed),
	)
	require.NoError(t, err)
	require.Equal(t, "最终回答", message.Content)
	require.Equal(t, "只在内存中保留的推理", message.ReasoningContent)
	require.NotNil(t, message.ResponseMeta)
	require.Equal(t, "stop", message.ResponseMeta.FinishReason)
	require.Equal(t, 14, message.ResponseMeta.Usage.TotalTokens)

	require.Equal(t, 1, client.callCount())
	captured := client.callAt(0)
	require.Len(t, captured.messages, 2)
	require.Equal(t, "system", captured.messages[0].Role)
	require.Equal(t, "user", captured.messages[1].Role)
	require.True(t, captured.options.TemperatureSet)
	require.Equal(t, 0.0, captured.options.Temperature)
	require.Equal(t, 0.88, captured.options.TopP)
	require.Equal(t, 512, captured.options.MaxTokens)
	require.Equal(t, api.ReasoningOff, captured.options.ReasoningEffort)
	require.Equal(t, "auto", captured.options.ToolChoice)
	require.Len(t, captured.options.Tools, 1)
	require.Equal(t, "lookup_color", captured.options.Tools[0].Function.Name)
	require.JSONEq(t, string(tools[0].Function.Parameters), string(captured.options.Tools[0].Function.Parameters))

	roundTrip, err := einoMessageToChat(message)
	require.NoError(t, err)
	require.Equal(t, "sig-1", roundTrip.ReasoningSignature)
	require.JSONEq(t, `[{"type":"summary"}]`, string(roundTrip.ReasoningMetadata["reasoning_details"]))
	require.Equal(t, "只在内存中保留的推理", roundTrip.ReasoningContent)
}

func TestQAChatModelStreamUsesFinalSnapshotAndFiltersInvalidCalls(t *testing.T) {
	ctx := context.Background()
	tools := []chat.Tool{qaTestColorTool()}
	specs, _, err := prepareQAToolSpecs(tools)
	require.NoError(t, err)

	firstValid := types.LLMToolCall{
		ID:   "call_1",
		Type: "function",
		Function: types.FunctionCall{
			Name:      "lookup_color",
			Arguments: `{"key":"alpha"}`,
		},
		ProviderMetadata: types.ToolCallMetadata{"extra": json.RawMessage(`true`)},
	}
	rawCalls := []types.LLMToolCall{
		firstValid,
		{
			ID:       "call_dsml_7",
			Type:     "function",
			Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":"dsml"}`},
		},
		{
			ID:       "call_1",
			Type:     "function",
			Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":"duplicate"}`},
		},
		{
			Type:     "function",
			Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":"missing"}`},
		},
		{
			ID:       "unknown_1",
			Type:     "function",
			Function: types.FunctionCall{Name: "not_registered", Arguments: `{"key":"x"}`},
		},
		{
			ID:       "bad_json",
			Type:     "function",
			Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":`},
		},
		{
			ID:       "bad_schema",
			Type:     "function",
			Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":7}`},
		},
	}
	usage := types.TokenUsage{PromptTokens: 20, CompletionTokens: 4, TotalTokens: 24}
	client := &qaModelTestChat{
		streamFn: func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions, ch chan<- types.StreamResponse) error {
			qaModelSend(ctx, ch,
				types.StreamResponse{ResponseType: types.ResponseTypeThinking, Content: "内部思考-"},
				types.StreamResponse{ResponseType: types.ResponseTypeAnswer, Content: "答案"},
				types.StreamResponse{
					ResponseType: types.ResponseTypeAnswer,
					Done:         true,
					FinishReason: "tool_calls",
					ToolCalls: []types.LLMToolCall{{
						ID:       "partial_snapshot",
						Type:     "function",
						Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":"wrong"}`},
					}},
				},
				types.StreamResponse{
					ResponseType: types.ResponseTypeAnswer,
					Done:         true,
					FinishReason: "tool_calls",
					ToolCalls:    rawCalls,
				},
				types.StreamResponse{
					ResponseType: types.ResponseTypeAnswer,
					Done:         true,
					FinishReason: "tool_calls",
					ToolCalls:    rawCalls,
					Usage:        &usage,
					Data: map[string]interface{}{
						"reasoning_signature": "sig-stream",
						"reasoning_metadata": types.ProviderMetadata{
							"reasoning_details": json.RawMessage(`{"stream":true}`),
						},
					},
				},
			)
			return nil
		},
	}
	adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
	require.NoError(t, err)

	stream, err := adapter.Stream(
		ctx,
		[]*schema.Message{schema.UserMessage("问题")},
		model.WithTools([]*schema.ToolInfo{{Name: "lookup_color"}}),
	)
	require.NoError(t, err)
	message, err := stream.Recv()
	require.NoError(t, err)
	_, err = stream.Recv()
	require.ErrorIs(t, err, io.EOF)

	require.Equal(t, "答案", message.Content)
	require.Equal(t, "内部思考-", message.ReasoningContent)
	require.Len(t, message.ToolCalls, len(rawCalls))
	require.NotNil(t, message.ResponseMeta)
	require.Equal(t, "tool_calls", message.ResponseMeta.FinishReason)
	require.Equal(t, 24, message.ResponseMeta.Usage.TotalTokens)

	seenIDs := make(map[string]bool, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		require.NotEmpty(t, call.ID)
		require.False(t, seenIDs[call.ID])
		seenIDs[call.ID] = true
	}
	require.Equal(t, "call_1", message.ToolCalls[0].ID)
	require.NotContains(t, message.ToolCalls[1].ID, "call_dsml_")
	require.NotEqual(t, "call_1", message.ToolCalls[2].ID)
	require.NotEqual(t, "partial_snapshot", message.ToolCalls[0].ID)
	require.Equal(t, "not_registered", message.ToolCalls[4].Function.Name)
	require.Equal(t, `{"key":`, message.ToolCalls[5].Function.Arguments)

	converted, err := einoMessageToChat(message)
	require.NoError(t, err)
	require.Equal(t, "sig-stream", converted.ReasoningSignature)
	require.JSONEq(t, `{"stream":true}`, string(converted.ReasoningMetadata["reasoning_details"]))
	require.JSONEq(t, `true`, string(converted.ToolCalls[0].ProviderMetadata["extra"]))

	requireInvalidReason := func(index int, want string) {
		t.Helper()
		reason, ok := adapter.runtime.invalidToolReason(message.ToolCalls[index].ID)
		require.True(t, ok)
		require.Equal(t, want, reason)
	}
	requireInvalidReason(1, "dsml_call_blocked")
	requireInvalidReason(2, "duplicate_call_id")
	requireInvalidReason(3, "missing_call_id")
	requireInvalidReason(4, "unknown_tool")
	requireInvalidReason(5, "invalid_arguments")
	requireInvalidReason(6, "invalid_arguments")
	_, valid := adapter.runtime.invalidToolReason(message.ToolCalls[0].ID)
	require.False(t, valid)
}

func TestQAChatModelLimitsOneInvalidCorrection(t *testing.T) {
	ctx := context.Background()
	tools := []chat.Tool{qaTestColorTool()}
	specs, _, err := prepareQAToolSpecs(tools)
	require.NoError(t, err)
	client := &qaModelTestChat{
		chatFn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
			return &types.ChatResponse{
				FinishReason: "tool_calls",
				ToolCalls: []types.LLMToolCall{{
					ID:       "unknown_1",
					Type:     "function",
					Function: types.FunctionCall{Name: "not_registered", Arguments: `{}`},
				}},
			}, nil
		},
	}
	adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
	require.NoError(t, err)
	input := []*schema.Message{schema.UserMessage("问题")}
	opts := []model.Option{model.WithTools([]*schema.ToolInfo{{Name: "lookup_color"}})}
	message, err := adapter.Generate(ctx, input, opts...)
	require.NoError(t, err)
	require.Len(t, message.ToolCalls, 1)

	_, err = adapter.Generate(ctx, input, opts...)
	require.ErrorIs(t, err, errQAAgentInvalidToolCallLimit)
}

func TestQAChatModelNormalizesEmptyToolSchema(t *testing.T) {
	ctx := context.Background()
	for _, testCase := range []struct {
		name      string
		rawSchema string
	}{
		{name: "empty", rawSchema: ""},
		{name: "null", rawSchema: "null"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			tool := qaTestColorTool()
			tool.Function.Name = "zero_args"
			tool.Function.Parameters = json.RawMessage(testCase.rawSchema)
			specs, byName, err := prepareQAToolSpecs([]chat.Tool{tool})
			require.NoError(t, err)
			spec, ok := byName["zero_args"]
			require.True(t, ok)
			require.JSONEq(t, `{"type":"object","properties":{}}`, string(spec.definition.Function.Parameters))
			require.NoError(t, qaSchemaValidateArguments(spec.schema, `{}`))
			require.Error(t, qaSchemaValidateArguments(spec.schema, ``))

			client := &qaModelTestChat{
				chatFn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
					return &types.ChatResponse{Content: "ok", FinishReason: "stop"}, nil
				},
			}
			adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
			require.NoError(t, err)
			_, err = adapter.Generate(
				ctx,
				[]*schema.Message{schema.UserMessage("问题")},
				model.WithTools([]*schema.ToolInfo{qaToolInfo(spec)}),
			)
			require.NoError(t, err)
			require.Len(t, client.callAt(0).options.Tools, 1)
			require.JSONEq(
				t,
				`{"type":"object","properties":{}}`,
				string(client.callAt(0).options.Tools[0].Function.Parameters),
			)
		})
	}
}

func TestQAChatModelRejectsAbnormalResponses(t *testing.T) {
	ctx := context.Background()
	tools := []chat.Tool{qaTestColorTool()}
	specs, _, err := prepareQAToolSpecs(tools)
	require.NoError(t, err)

	for _, testCase := range []struct {
		name    string
		frames  []types.StreamResponse
		wantErr error
	}{
		{
			name: "stream error frame",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeError,
				Content:      "provider detail",
				Done:         true,
			}},
			wantErr: errQAAgentModelStreamError,
		},
		{
			name: "missing terminal frame",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Content:      "partial",
			}},
			wantErr: errQAAgentIncompleteResponse,
		},
		{
			name: "incomplete terminal frame",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Done:         true,
				FinishReason: types.FinishReasonIncomplete,
			}},
			wantErr: errQAAgentIncompleteResponse,
		},
		{
			name: "truncated output",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Content:      "partial",
				Done:         true,
				FinishReason: "length",
			}},
			wantErr: errQAAgentTruncatedResponse,
		},
		{
			name: "tool finish without calls",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Done:         true,
				FinishReason: "tool_calls",
			}},
			wantErr: errQAAgentIncompleteResponse,
		},
		{
			name: "empty final answer",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Content:      "   ",
				Done:         true,
				FinishReason: "stop",
			}},
			wantErr: errQAAgentEmptyAnswer,
		},
		{
			name: "tool call without presented tools",
			frames: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer,
				Done:         true,
				FinishReason: "tool_calls",
				ToolCalls: []types.LLMToolCall{{
					ID:       "call_1",
					Type:     "function",
					Function: types.FunctionCall{Name: "lookup_color", Arguments: `{"key":"a"}`},
				}},
			}},
			wantErr: errQAAgentUnexpectedToolCall,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			frames := testCase.frames
			client := &qaModelTestChat{
				streamFn: func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions, ch chan<- types.StreamResponse) error {
					qaModelSend(ctx, ch, frames...)
					return nil
				},
			}
			adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
			require.NoError(t, err)
			_, err = adapter.Stream(ctx, []*schema.Message{schema.UserMessage("问题")})
			require.ErrorIs(t, err, testCase.wantErr)
		})
	}

	t.Run("nil response", func(t *testing.T) {
		client := &qaModelTestChat{
			chatFn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
				return nil, nil
			},
		}
		adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
		require.NoError(t, err)
		_, err = adapter.Generate(ctx, []*schema.Message{schema.UserMessage("问题")})
		require.ErrorIs(t, err, errQAAgentIncompleteResponse)
	})

	t.Run("canceled context", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		client := &qaModelTestChat{
			chatFn: func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
				t.Fatal("client must not be called after cancellation")
				return nil, nil
			},
		}
		adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
		require.NoError(t, err)
		_, err = adapter.Generate(canceled, []*schema.Message{schema.UserMessage("问题")})
		require.ErrorIs(t, err, context.Canceled)
		require.Zero(t, client.callCount())
	})

	t.Run("deadline propagated", func(t *testing.T) {
		var observed time.Duration
		client := &qaModelTestChat{
			chatFn: func(callCtx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
				deadline, ok := callCtx.Deadline()
				require.True(t, ok)
				observed = time.Until(deadline)
				return &types.ChatResponse{Content: "ok", FinishReason: "stop"}, nil
			},
		}
		adapter, err := newQAChatModel(client, chat.ChatOptions{}, specs, nil)
		require.NoError(t, err)
		_, err = adapter.Generate(ctx, []*schema.Message{schema.UserMessage("问题")})
		require.NoError(t, err)
		require.Greater(t, observed, time.Duration(0))
		require.LessOrEqual(t, observed, qaAgentModelCallTimeout)
	})
}

func TestQAMessageConversionRoundTrip(t *testing.T) {
	original := chat.Message{
		Role:               "assistant",
		Content:            "调用工具",
		ReasoningContent:   "思考内容",
		ReasoningSignature: "sig",
		ReasoningMetadata: types.ProviderMetadata{
			"reasoning_details": json.RawMessage(`[1]`),
		},
		ToolCalls: []chat.ToolCall{{
			ID:               "call_1",
			Type:             "function",
			ProviderMetadata: types.ToolCallMetadata{"provider": json.RawMessage(`"x"`)},
			Function: chat.FunctionCall{
				Name:      "lookup_color",
				Arguments: `{"key":"blue"}`,
			},
		}},
	}
	converted, err := chatMessageToEino(original)
	require.NoError(t, err)
	require.Equal(t, schema.Assistant, converted.Role)
	require.Len(t, converted.ToolCalls, 1)
	roundTrip, err := einoMessageToChat(converted)
	require.NoError(t, err)
	require.Equal(t, original.Content, roundTrip.Content)
	require.Equal(t, original.ReasoningContent, roundTrip.ReasoningContent)
	require.Equal(t, original.ReasoningSignature, roundTrip.ReasoningSignature)
	require.JSONEq(t, `[1]`, string(roundTrip.ReasoningMetadata["reasoning_details"]))
	require.Len(t, roundTrip.ToolCalls, 1)
	require.Equal(t, "call_1", roundTrip.ToolCalls[0].ID)
	require.JSONEq(t, `"x"`, string(roundTrip.ToolCalls[0].ProviderMetadata["provider"]))

	toolMessage := schema.ToolMessage("结果", "call_1", schema.WithToolName("lookup_color"))
	toolRoundTrip, err := einoMessageToChat(toolMessage)
	require.NoError(t, err)
	require.Equal(t, "tool", toolRoundTrip.Role)
	require.Equal(t, "call_1", toolRoundTrip.ToolCallID)
	require.Empty(t, toolRoundTrip.Name)

	_, err = chatMessageToEino(chat.Message{Role: "unknown"})
	require.Error(t, err)
	_, err = einoMessageToChat(&schema.Message{Role: "unknown"})
	require.Error(t, err)
}
