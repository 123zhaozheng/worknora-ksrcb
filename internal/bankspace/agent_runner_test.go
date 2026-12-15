package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"
)

type qaRunnerCapturedCall struct {
	messages       []chat.Message
	options        chat.ChatOptions
	hasDeadline    bool
	deadlineBudget time.Duration
}

type qaRunnerChatClient struct {
	mu          sync.Mutex
	streamFn    func(context.Context, []chat.Message, chat.ChatOptions, func(types.StreamResponse) bool) error
	chatFn      func(context.Context, []chat.Message, chat.ChatOptions) (*types.ChatResponse, error)
	streamCalls []qaRunnerCapturedCall
	chatCalls   []qaRunnerCapturedCall
}

func (c *qaRunnerChatClient) capture(
	ctx context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) qaRunnerCapturedCall {
	call := qaRunnerCapturedCall{
		messages: append([]chat.Message(nil), messages...),
	}
	if opts != nil {
		call.options = *opts
	}
	if deadline, ok := ctx.Deadline(); ok {
		call.hasDeadline = true
		call.deadlineBudget = time.Until(deadline)
	}
	return call
}

func (c *qaRunnerChatClient) Chat(
	ctx context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) (*types.ChatResponse, error) {
	call := c.capture(ctx, messages, opts)
	options := call.options
	c.mu.Lock()
	c.chatCalls = append(c.chatCalls, call)
	fn := c.chatFn
	c.mu.Unlock()
	if fn == nil {
		return nil, errors.New("unexpected final Chat call")
	}
	return fn(ctx, messages, options)
}

func (c *qaRunnerChatClient) ChatStream(
	ctx context.Context,
	messages []chat.Message,
	opts *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	call := c.capture(ctx, messages, opts)
	options := call.options
	c.mu.Lock()
	c.streamCalls = append(c.streamCalls, call)
	fn := c.streamFn
	c.mu.Unlock()
	if fn == nil {
		return nil, errors.New("unexpected ChatStream call")
	}
	ch := make(chan types.StreamResponse)
	go func() {
		defer close(ch)
		send := func(frame types.StreamResponse) bool {
			select {
			case ch <- frame:
				return true
			case <-ctx.Done():
				return false
			}
		}
		if err := fn(ctx, messages, options, send); err != nil {
			send(types.StreamResponse{
				ResponseType: types.ResponseTypeError,
				Content:      "test stream callback failed",
				Done:         true,
			})
		}
	}()
	return ch, nil
}

func (c *qaRunnerChatClient) GetModelName() string { return "qa-runner-test" }
func (c *qaRunnerChatClient) GetModelID() string   { return "qa-runner-test-id" }

func (c *qaRunnerChatClient) streamCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.streamCalls)
}

func (c *qaRunnerChatClient) chatCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.chatCalls)
}

func (c *qaRunnerChatClient) streamCallAt(index int) qaRunnerCapturedCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.streamCalls[index]
}

func (c *qaRunnerChatClient) chatCallAt(index int) qaRunnerCapturedCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.chatCalls[index]
}

func qaRunnerSend(ctx context.Context, send func(types.StreamResponse) bool, frames ...types.StreamResponse) error {
	for _, frame := range frames {
		if !send(frame) {
			if err := ctx.Err(); err != nil {
				return err
			}
			return errors.New("stream consumer stopped")
		}
	}
	return nil
}

func qaRunnerToolFrames(calls ...types.LLMToolCall) []types.StreamResponse {
	usage := types.TokenUsage{PromptTokens: 10, CompletionTokens: 1, TotalTokens: 11}
	return []types.StreamResponse{
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "tool_calls",
			ToolCalls:    calls,
		},
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "tool_calls",
			ToolCalls:    calls,
			Usage:        &usage,
		},
	}
}

func qaRunnerFinalFrames(content string) []types.StreamResponse {
	usage := types.TokenUsage{PromptTokens: 12, CompletionTokens: 2, TotalTokens: 14}
	return []types.StreamResponse{
		{ResponseType: types.ResponseTypeThinking, Content: "private-reasoning"},
		{ResponseType: types.ResponseTypeAnswer, Content: content},
		{
			ResponseType: types.ResponseTypeAnswer,
			Done:         true,
			FinishReason: "stop",
			Usage:        &usage,
		},
	}
}

func qaToolCall(id, name, args string) types.LLMToolCall {
	return types.LLMToolCall{
		ID:   id,
		Type: "function",
		Function: types.FunctionCall{
			Name:      name,
			Arguments: args,
		},
	}
}

func qaBaseAgentOptions() chat.ChatOptions {
	return chat.ChatOptions{
		Temperature:    0.35,
		TemperatureSet: true,
		TopP:           0.88,
		MaxTokens:      512,
	}
}

func qaRoleMessages(messages []chat.Message, role string) []chat.Message {
	var filtered []chat.Message
	for _, message := range messages {
		if message.Role == role {
			filtered = append(filtered, message)
		}
	}
	return filtered
}

func qaEventSnapshot(events []qaAgentEvent) []qaAgentEvent {
	cloned := make([]qaAgentEvent, len(events))
	copy(cloned, events)
	return cloned
}

func TestQAAgentZeroAndSingleToolCalls(t *testing.T) {
	t.Run("zero tool calls", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				return qaRunnerSend(ctx, send, qaRunnerFinalFrames("直接答案")...)
			},
		}
		var invokeCount atomic.Int32
		var beforeCount atomic.Int32
		var eventMu sync.Mutex
		var events []qaAgentEvent
		answer, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "问题"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				invokeCount.Add(1)
				return "unexpected", nil
			},
			BeforeModel: func(context.Context) error {
				beforeCount.Add(1)
				return nil
			},
			Observe: func(_ context.Context, event qaAgentEvent) error {
				eventMu.Lock()
				events = append(events, event)
				eventMu.Unlock()
				return nil
			},
		})
		require.NoError(t, err)
		require.Equal(t, "直接答案", answer)
		require.Equal(t, 1, client.streamCount())
		require.Equal(t, 0, client.chatCount())
		require.Zero(t, invokeCount.Load())
		require.Equal(t, int32(1), beforeCount.Load())

		captured := client.streamCallAt(0)
		require.True(t, captured.hasDeadline)
		require.Greater(t, captured.deadlineBudget, time.Duration(0))
		require.LessOrEqual(t, captured.deadlineBudget, qaAgentModelCallTimeout)
		require.Equal(t, qaBaseAgentOptions().Temperature, captured.options.Temperature)
		require.True(t, captured.options.TemperatureSet)
		require.Equal(t, qaBaseAgentOptions().TopP, captured.options.TopP)
		require.Equal(t, qaBaseAgentOptions().MaxTokens, captured.options.MaxTokens)
		require.Equal(t, api.ReasoningOff, captured.options.ReasoningEffort)
		require.Equal(t, "auto", captured.options.ToolChoice)
		require.Len(t, captured.options.Tools, 1)

		eventMu.Lock()
		eventCopy := qaEventSnapshot(events)
		eventMu.Unlock()
		require.GreaterOrEqual(t, len(eventCopy), 2)
		for _, event := range eventCopy {
			require.NotEqual(t, qaAgentEventToolStart, event.Kind)
			require.NotEqual(t, qaAgentEventToolEnd, event.Kind)
		}
		require.NotNil(t, eventCopy[1].Usage)
		encoded, err := json.Marshal(eventCopy)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), "直接答案")
		require.NotContains(t, string(encoded), "private-reasoning")
	})

	t.Run("one tool call", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		var round atomic.Int32
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				if round.Add(1) == 1 {
					return qaRunnerSend(ctx, send, qaRunnerToolFrames(
						qaToolCall("call-1", "lookup_color", `{"key":"blue"}`),
					)...)
				}
				return qaRunnerSend(ctx, send, qaRunnerFinalFrames("颜色是蓝色")...)
			},
		}
		var invokeMu sync.Mutex
		var invokedNames []string
		var invokedArgs []string
		var beforeCount atomic.Int32
		var eventMu sync.Mutex
		var events []qaAgentEvent
		answer, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "蓝色是什么颜色？"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(_ context.Context, name, args string) (string, error) {
				invokeMu.Lock()
				invokedNames = append(invokedNames, name)
				invokedArgs = append(invokedArgs, args)
				invokeMu.Unlock()
				return `{"color":"blue"}`, nil
			},
			BeforeModel: func(context.Context) error {
				beforeCount.Add(1)
				return nil
			},
			Observe: func(_ context.Context, event qaAgentEvent) error {
				eventMu.Lock()
				events = append(events, event)
				eventMu.Unlock()
				return nil
			},
		})
		require.NoError(t, err)
		require.Equal(t, "颜色是蓝色", answer)
		require.Equal(t, 2, client.streamCount())
		require.Equal(t, 0, client.chatCount())
		require.Equal(t, int32(2), beforeCount.Load())
		invokeMu.Lock()
		require.Equal(t, []string{"lookup_color"}, invokedNames)
		require.Equal(t, []string{`{"key":"blue"}`}, invokedArgs)
		invokeMu.Unlock()

		secondMessages := client.streamCallAt(1).messages
		assistants := qaRoleMessages(secondMessages, "assistant")
		require.Len(t, assistants, 1)
		require.Len(t, assistants[0].ToolCalls, 1)
		require.Equal(t, "call-1", assistants[0].ToolCalls[0].ID)
		toolMessages := qaRoleMessages(secondMessages, "tool")
		require.Len(t, toolMessages, 1)
		require.Equal(t, "call-1", toolMessages[0].ToolCallID)
		require.Equal(t, `{"color":"blue"}`, toolMessages[0].Content)

		eventMu.Lock()
		eventCopy := qaEventSnapshot(events)
		eventMu.Unlock()
		var modelEnds, toolEnds int
		for _, event := range eventCopy {
			if event.Kind == qaAgentEventModelEnd {
				modelEnds++
			}
			if event.Kind == qaAgentEventToolEnd {
				toolEnds++
				require.Equal(t, qaAgentStatusOK, event.Status)
				require.Equal(t, "call-1", event.CallID)
				require.Equal(t, "lookup_color", event.ToolName)
				require.Equal(t, 6, event.RemainingToolCalls)
			}
		}
		require.Equal(t, 2, modelEnds)
		require.Equal(t, 1, toolEnds)
		encoded, err := json.Marshal(eventCopy)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), "颜色是蓝色")
		require.NotContains(t, string(encoded), "private-reasoning")
	})
}

func TestQAAgentParallelToolsRespectConcurrencyAndOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	calls := make([]types.LLMToolCall, 4)
	for i := range calls {
		calls[i] = qaToolCall(
			fmt.Sprintf("call-%d", i+1),
			"lookup_color",
			fmt.Sprintf(`{"key":"k%d"}`, i+1),
		)
	}
	var round atomic.Int32
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			if round.Add(1) == 1 {
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(calls...)...)
			}
			return qaRunnerSend(ctx, send, qaRunnerFinalFrames("并行完成")...)
		},
	}
	started := make(chan struct{}, len(calls))
	release := make(chan struct{})
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var invokeCount atomic.Int32
	go func() {
		defer close(release)
		for i := 0; i < qaAgentMaxToolConcurrency; i++ {
			select {
			case <-started:
			case <-ctx.Done():
				return
			}
		}
	}()
	invoke := func(callCtx context.Context, _ string, args string) (string, error) {
		current := inFlight.Add(1)
		for {
			previous := maxInFlight.Load()
			if current <= previous || maxInFlight.CompareAndSwap(previous, current) {
				break
			}
		}
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-callCtx.Done():
			inFlight.Add(-1)
			return "", callCtx.Err()
		}
		inFlight.Add(-1)
		invokeCount.Add(1)
		return args, nil
	}
	answer, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "并行问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke:   invoke,
	})
	require.NoError(t, err)
	require.Equal(t, "并行完成", answer)
	require.Equal(t, int32(len(calls)), invokeCount.Load())
	require.Equal(t, int32(qaAgentMaxToolConcurrency), maxInFlight.Load())
	require.Equal(t, 2, client.streamCount())

	secondMessages := client.streamCallAt(1).messages
	assistants := qaRoleMessages(secondMessages, "assistant")
	require.Len(t, assistants, 1)
	require.Len(t, assistants[0].ToolCalls, len(calls))
	for i, call := range calls {
		require.Equal(t, call.ID, assistants[0].ToolCalls[i].ID)
	}
	toolMessages := qaRoleMessages(secondMessages, "tool")
	require.Len(t, toolMessages, len(calls))
	for i, call := range calls {
		require.Equal(t, call.ID, toolMessages[i].ToolCallID)
		require.Equal(t, call.Function.Arguments, toolMessages[i].Content)
	}
}

func TestQAAgentMaxIterationsBudgetAndToolFreeFinal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var round atomic.Int32
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			current := int(round.Add(1))
			calls := make([]types.LLMToolCall, 0, 3)
			for i := 1; i <= 3; i++ {
				calls = append(calls, qaToolCall(
					fmt.Sprintf("r%dc%d", current, i),
					"lookup_color",
					fmt.Sprintf(`{"key":"r%d-%d"}`, current, i),
				))
			}
			return qaRunnerSend(ctx, send, qaRunnerToolFrames(calls...)...)
		},
		chatFn: func(context.Context, []chat.Message, chat.ChatOptions) (*types.ChatResponse, error) {
			return &types.ChatResponse{
				Content:      "预算内收尾",
				FinishReason: "stop",
				Usage:        types.TokenUsage{PromptTokens: 30, CompletionTokens: 5, TotalTokens: 35},
			}, nil
		},
	}
	var invokeCount atomic.Int32
	var beforeCount atomic.Int32
	var eventMu sync.Mutex
	var events []qaAgentEvent
	answer, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "预算问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(context.Context, string, string) (string, error) {
			invokeCount.Add(1)
			return "ok", nil
		},
		BeforeModel: func(context.Context) error {
			beforeCount.Add(1)
			return nil
		},
		Observe: func(_ context.Context, event qaAgentEvent) error {
			eventMu.Lock()
			events = append(events, event)
			eventMu.Unlock()
			return nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, "预算内收尾", answer)
	require.Equal(t, 4, client.streamCount())
	require.Equal(t, 1, client.chatCount())
	require.Equal(t, int32(qaAgentTotalToolCalls-qaAgentPrefetchedToolCalls), invokeCount.Load())
	require.Equal(t, int32(qaAgentMaxModelCalls), beforeCount.Load())

	finalCall := client.chatCallAt(0)
	require.Empty(t, finalCall.options.Tools)
	require.Equal(t, "none", finalCall.options.ToolChoice)
	require.Equal(t, qaBaseAgentOptions().Temperature, finalCall.options.Temperature)
	require.Equal(t, api.ReasoningOff, finalCall.options.ReasoningEffort)
	require.Len(t, finalCall.messages, 2+qaAgentMaxIterations*4)

	toolMessages := qaRoleMessages(finalCall.messages, "tool")
	require.Len(t, toolMessages, 12)
	for i := 0; i < qaAgentTotalToolCalls-qaAgentPrefetchedToolCalls; i++ {
		require.Equal(t, "ok", toolMessages[i].Content)
	}
	for i := qaAgentTotalToolCalls - qaAgentPrefetchedToolCalls; i < len(toolMessages); i++ {
		require.Contains(t, toolMessages[i].Content, `"tool_budget_exhausted"`)
	}
	for i, message := range toolMessages {
		wantRound := i/3 + 1
		wantCall := i%3 + 1
		require.Equal(t, fmt.Sprintf("r%dc%d", wantRound, wantCall), message.ToolCallID)
	}

	eventMu.Lock()
	eventCopy := qaEventSnapshot(events)
	eventMu.Unlock()
	var modelStarts, modelEnds, toolEnds, budgetExhausted int
	lastSeq := 0
	for _, event := range eventCopy {
		require.Greater(t, event.Seq, lastSeq)
		lastSeq = event.Seq
		switch event.Kind {
		case qaAgentEventModelStart:
			modelStarts++
			if modelStarts <= qaAgentMaxIterations {
				require.Equal(t, qaAgentPhaseToolLoop, event.Phase)
			} else {
				require.Equal(t, qaAgentPhaseFinal, event.Phase)
			}
			require.Equal(t, modelStarts, event.Round)
		case qaAgentEventModelEnd:
			modelEnds++
			require.NotNil(t, event.Usage)
		case qaAgentEventToolEnd:
			toolEnds++
			if event.Status == qaAgentStatusBudgetExhausted {
				budgetExhausted++
				require.Equal(t, "tool_budget_exhausted", event.Reason)
				require.Zero(t, event.RemainingToolCalls)
			}
		}
	}
	require.Equal(t, qaAgentMaxModelCalls, modelStarts)
	require.Equal(t, qaAgentMaxModelCalls, modelEnds)
	require.Equal(t, 12, toolEnds)
	require.Equal(t, 5, budgetExhausted)
	require.Equal(t, lastSeq, len(eventCopy))

	encoded, err := json.Marshal(eventCopy)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "预算内收尾")
	require.NotContains(t, string(encoded), "private-reasoning")
}

func TestQAAgentFourthRoundFinalSkipsFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var round atomic.Int32
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			current := int(round.Add(1))
			if current < qaAgentMaxIterations {
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall(fmt.Sprintf("call-%d", current), "lookup_color", fmt.Sprintf(`{"key":"k%d"}`, current)),
				)...)
			}
			return qaRunnerSend(ctx, send, qaRunnerFinalFrames("第四轮完成")...)
		},
	}
	var invokeCount atomic.Int32
	var beforeCount atomic.Int32
	answer, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "第四轮问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(context.Context, string, string) (string, error) {
			invokeCount.Add(1)
			return "ok", nil
		},
		BeforeModel: func(context.Context) error {
			beforeCount.Add(1)
			return nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, "第四轮完成", answer)
	require.Equal(t, 4, client.streamCount())
	require.Equal(t, 0, client.chatCount())
	require.Equal(t, int32(3), invokeCount.Load())
	require.Equal(t, int32(4), beforeCount.Load())
}

func TestQAAgentInvalidCallsGetReceiptsAndOneCorrection(t *testing.T) {
	t.Run("invalid calls corrected once", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		rawCalls := []types.LLMToolCall{
			qaToolCall("dup", "lookup_color", `{"key":"a"}`),
			qaToolCall("dup", "lookup_color", `{"key":"b"}`),
			qaToolCall("call_dsml_1", "lookup_color", `{"key":"c"}`),
			qaToolCall("", "lookup_color", `{"key":"d"}`),
			qaToolCall("unknown-1", "not_registered", `{"key":"e"}`),
			qaToolCall("bad-json", "lookup_color", `{"key":`),
			qaToolCall("bad-schema", "lookup_color", `{"key":1}`),
		}
		var round atomic.Int32
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				if round.Add(1) == 1 {
					return qaRunnerSend(ctx, send, qaRunnerToolFrames(rawCalls...)...)
				}
				return qaRunnerSend(ctx, send, qaRunnerFinalFrames("已更正")...)
			},
		}
		var invokeCount atomic.Int32
		answer, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "校验问题"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				invokeCount.Add(1)
				return `{"color":"a"}`, nil
			},
		})
		require.NoError(t, err)
		require.Equal(t, "已更正", answer)
		require.Equal(t, int32(1), invokeCount.Load())
		require.Equal(t, 2, client.streamCount())
		require.Equal(t, 0, client.chatCount())

		secondMessages := client.streamCallAt(1).messages
		assistants := qaRoleMessages(secondMessages, "assistant")
		require.Len(t, assistants, 1)
		require.Len(t, assistants[0].ToolCalls, len(rawCalls))
		seen := make(map[string]bool, len(rawCalls))
		for _, call := range assistants[0].ToolCalls {
			require.NotEmpty(t, call.ID)
			require.False(t, seen[call.ID])
			seen[call.ID] = true
			require.False(t, strings.HasPrefix(call.ID, "call_dsml_"))
		}
		require.Equal(t, "dup", assistants[0].ToolCalls[0].ID)

		toolMessages := qaRoleMessages(secondMessages, "tool")
		require.Len(t, toolMessages, len(rawCalls))
		require.Equal(t, `{"color":"a"}`, toolMessages[0].Content)
		wantCodes := []string{
			"duplicate_call_id",
			"dsml_call_blocked",
			"missing_call_id",
			"unknown_tool",
			"invalid_arguments",
			"invalid_arguments",
		}
		for i, wantCode := range wantCodes {
			require.Equal(t, assistants[0].ToolCalls[i+1].ID, toolMessages[i+1].ToolCallID)
			var receipt map[string]string
			require.NoError(t, json.Unmarshal([]byte(toolMessages[i+1].Content), &receipt))
			require.Equal(t, "error", receipt["status"])
			require.Equal(t, wantCode, receipt["error"])
		}
	})

	t.Run("second invalid batch stops", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		var round atomic.Int32
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				if round.Add(1) == 1 {
					return qaRunnerSend(ctx, send, qaRunnerToolFrames(
						qaToolCall("unknown-1", "not_registered", `{"key":"a"}`),
					)...)
				}
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall("bad-json", "lookup_color", `{"key":`),
				)...)
			},
		}
		var invokeCount atomic.Int32
		_, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "二次错误"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				invokeCount.Add(1)
				return "ok", nil
			},
		})
		require.ErrorIs(t, err, errQAAgentInvalidToolCallLimit)
		require.Equal(t, 2, client.streamCount())
		require.Equal(t, 0, client.chatCount())
		require.Zero(t, invokeCount.Load())
	})
}

func TestQAAgentBeforeModelRechecksAndAborts(t *testing.T) {
	errDenied := errors.New("permission revoked")

	t.Run("abort before second model call", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		var round atomic.Int32
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				if round.Add(1) == 1 {
					return qaRunnerSend(ctx, send, qaRunnerToolFrames(
						qaToolCall("call-1", "lookup_color", `{"key":"a"}`),
					)...)
				}
				return qaRunnerSend(ctx, send, qaRunnerFinalFrames("不应到达")...)
			},
		}
		var beforeCount atomic.Int32
		var invokeCount atomic.Int32
		_, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "权限问题"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				invokeCount.Add(1)
				return "ok", nil
			},
			BeforeModel: func(context.Context) error {
				if beforeCount.Add(1) == 2 {
					return errDenied
				}
				return nil
			},
		})
		require.ErrorIs(t, err, errDenied)
		require.Equal(t, 1, client.streamCount())
		require.Equal(t, 0, client.chatCount())
		require.Equal(t, int32(1), invokeCount.Load())
		require.Equal(t, int32(2), beforeCount.Load())
	})

	t.Run("abort before final model call", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		var round atomic.Int32
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				current := int(round.Add(1))
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall(fmt.Sprintf("call-%d", current), "lookup_color", fmt.Sprintf(`{"key":"k%d"}`, current)),
				)...)
			},
			chatFn: func(context.Context, []chat.Message, chat.ChatOptions) (*types.ChatResponse, error) {
				return &types.ChatResponse{Content: "不应到达", FinishReason: "stop"}, nil
			},
		}
		var beforeCount atomic.Int32
		_, err := runQAAgent(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "收尾权限问题"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				return "ok", nil
			},
			BeforeModel: func(context.Context) error {
				if beforeCount.Add(1) == qaAgentMaxModelCalls {
					return errDenied
				}
				return nil
			},
		})
		require.ErrorIs(t, err, errDenied)
		require.Equal(t, 4, client.streamCount())
		require.Equal(t, 0, client.chatCount())
		require.Equal(t, int32(5), beforeCount.Load())
	})
}

func TestQAAgentObserveErrorAbortsWithoutModelCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	errObserve := errors.New("audit unavailable")
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			return qaRunnerSend(ctx, send, qaRunnerFinalFrames("不应到达")...)
		},
	}
	var observeCount atomic.Int32
	var beforeCount atomic.Int32
	_, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "审计问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(context.Context, string, string) (string, error) {
			return "ok", nil
		},
		BeforeModel: func(context.Context) error {
			beforeCount.Add(1)
			return nil
		},
		Observe: func(context.Context, qaAgentEvent) error {
			observeCount.Add(1)
			return errObserve
		},
	})
	require.ErrorIs(t, err, errObserve)
	require.Equal(t, 0, client.streamCount())
	require.Equal(t, 0, client.chatCount())
	require.Equal(t, int32(1), beforeCount.Load())
	require.Equal(t, int32(1), observeCount.Load())
}

func TestQAAgentToolTimeoutProducesFailureReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var round atomic.Int32
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			if round.Add(1) == 1 {
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall("call-slow", "lookup_color", `{"key":"slow"}`),
				)...)
			}
			return qaRunnerSend(ctx, send, qaRunnerFinalFrames("工具超时收尾")...)
		},
	}
	var invokeCount atomic.Int32
	answer, err := runQAAgentWithTimeouts(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "超时问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(callCtx context.Context, _ string, _ string) (string, error) {
			invokeCount.Add(1)
			<-callCtx.Done()
			return "", callCtx.Err()
		},
	}, qaAgentTimeouts{
		Total:    2 * time.Second,
		Evidence: time.Second,
		Model:    time.Second,
		Tool:     25 * time.Millisecond,
	})
	require.NoError(t, err)
	require.Equal(t, "工具超时收尾", answer)
	require.Equal(t, int32(1), invokeCount.Load())
	require.Equal(t, 2, client.streamCount())
	toolMessages := qaRoleMessages(client.streamCallAt(1).messages, "tool")
	require.Len(t, toolMessages, 1)
	require.Contains(t, toolMessages[0].Content, `"tool_timeout"`)
}

func TestQAAgentEvidenceDeadlineFallsBackToToolFreeFinal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			return qaRunnerSend(ctx, send, qaRunnerToolFrames(
				qaToolCall("call-1", "lookup_color", `{"key":"a"}`),
			)...)
		},
		chatFn: func(context.Context, []chat.Message, chat.ChatOptions) (*types.ChatResponse, error) {
			return &types.ChatResponse{Content: "阶段收尾", FinishReason: "stop"}, nil
		},
	}
	invokeErr := make(chan error, 1)
	var invokeCount atomic.Int32
	var beforeCount atomic.Int32
	answer, err := runQAAgentWithTimeouts(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "阶段超时"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(callCtx context.Context, _ string, _ string) (string, error) {
			invokeCount.Add(1)
			<-callCtx.Done()
			invokeErr <- callCtx.Err()
			return "", callCtx.Err()
		},
		BeforeModel: func(context.Context) error {
			beforeCount.Add(1)
			return nil
		},
	}, qaAgentTimeouts{
		Total:    2 * time.Second,
		Evidence: 120 * time.Millisecond,
		Model:    time.Second,
		Tool:     time.Second,
	})
	require.NoError(t, err)
	require.Equal(t, "阶段收尾", answer)
	require.Equal(t, int32(1), invokeCount.Load())
	select {
	case err := <-invokeErr:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("tool invocation did not receive the evidence deadline")
	}
	require.Equal(t, 1, client.streamCount())
	require.Equal(t, 1, client.chatCount())
	require.Empty(t, client.chatCallAt(0).options.Tools)
	require.Equal(t, int32(2), beforeCount.Load())
}

func TestQAAgentCancellationAndTotalDeadline(t *testing.T) {
	t.Run("canceled before run", func(t *testing.T) {
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		client := &qaRunnerChatClient{}
		_, err := runQAAgent(canceled, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "user", Content: "问题"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(context.Context, string, string) (string, error) {
				return "ok", nil
			},
		})
		require.ErrorIs(t, err, context.Canceled)
		require.Equal(t, 0, client.streamCount())
		require.Equal(t, 0, client.chatCount())
	})

	t.Run("total deadline aborts without final call", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		client := &qaRunnerChatClient{
			streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall("call-1", "lookup_color", `{"key":"a"}`),
				)...)
			},
			chatFn: func(context.Context, []chat.Message, chat.ChatOptions) (*types.ChatResponse, error) {
				return &types.ChatResponse{Content: "不应调用", FinishReason: "stop"}, nil
			},
		}
		_, err := runQAAgentWithTimeouts(ctx, qaAgentConfig{
			Client:   client,
			Options:  qaBaseAgentOptions(),
			Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "总超时"}},
			Tools:    []chat.Tool{qaTestColorTool()},
			Invoke: func(callCtx context.Context, _ string, _ string) (string, error) {
				<-callCtx.Done()
				return "", callCtx.Err()
			},
		}, qaAgentTimeouts{
			Total:    80 * time.Millisecond,
			Evidence: 500 * time.Millisecond,
			Model:    500 * time.Millisecond,
			Tool:     500 * time.Millisecond,
		})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 0, client.chatCount())
	})
}

func TestQAAgentDefaultLimitsAndDeadlinePropagation(t *testing.T) {
	defaults := defaultQAAgentTimeouts()
	require.Equal(t, 45*time.Second, defaults.Total)
	require.Equal(t, 35*time.Second, defaults.Evidence)
	require.Equal(t, 15*time.Second, defaults.Model)
	require.Equal(t, 6*time.Second, defaults.Tool)

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var round atomic.Int32
	client := &qaRunnerChatClient{
		streamFn: func(ctx context.Context, _ []chat.Message, _ chat.ChatOptions, send func(types.StreamResponse) bool) error {
			if round.Add(1) == 1 {
				return qaRunnerSend(ctx, send, qaRunnerToolFrames(
					qaToolCall("call-1", "lookup_color", `{"key":"a"}`),
				)...)
			}
			return qaRunnerSend(ctx, send, qaRunnerFinalFrames("完成")...)
		},
	}
	var toolBudget atomic.Int64
	var toolDeadlineSeen atomic.Bool
	answer, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  qaBaseAgentOptions(),
		Messages: []chat.Message{{Role: "system", Content: "规则"}, {Role: "user", Content: "时限问题"}},
		Tools:    []chat.Tool{qaTestColorTool()},
		Invoke: func(callCtx context.Context, _ string, _ string) (string, error) {
			if deadline, ok := callCtx.Deadline(); ok {
				toolDeadlineSeen.Store(true)
				toolBudget.Store(int64(time.Until(deadline)))
			}
			return "ok", nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, "完成", answer)
	require.True(t, client.streamCallAt(0).hasDeadline)
	require.LessOrEqual(t, client.streamCallAt(0).deadlineBudget, qaAgentModelCallTimeout)
	require.True(t, toolDeadlineSeen.Load())
	budget := time.Duration(toolBudget.Load())
	require.LessOrEqual(t, budget, qaAgentToolCallTimeout)
	require.Greater(t, budget, time.Duration(0))
}

func TestQAAgentFilterHistoryDropsOrphanAndDuplicateTools(t *testing.T) {
	messages := []*schema.Message{
		schema.SystemMessage("规则"),
		schema.UserMessage("问题"),
		{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{
				{ID: "call-1", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
				{ID: "call-2", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
			},
		},
		schema.ToolMessage("one", "call-1", schema.WithToolName("lookup_color")),
		schema.ToolMessage("duplicate", "call-1", schema.WithToolName("lookup_color")),
		schema.ToolMessage("two", "call-2", schema.WithToolName("lookup_color")),
		schema.ToolMessage("orphan", "call-3", schema.WithToolName("lookup_color")),
		schema.AssistantMessage("普通回答", nil),
		schema.UserMessage("继续"),
	}
	filtered := filterQAHistory(messages)
	require.Len(t, filtered, 7)
	require.Equal(t, "one", filtered[3].Content)
	require.Equal(t, "two", filtered[4].Content)
	require.Equal(t, "普通回答", filtered[5].Content)
	require.Equal(t, "继续", filtered[6].Content)
}

func TestQAAgentFilterHistoryDropsInvalidToolGroups(t *testing.T) {
	t.Run("all calls invalid", func(t *testing.T) {
		messages := []*schema.Message{
			schema.SystemMessage("规则"),
			schema.UserMessage("问题"),
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{
					{ID: "", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
					{ID: "   ", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
				},
			},
			{Role: schema.Tool, ToolCallID: "", Content: "orphan"},
			schema.UserMessage("继续"),
		}
		filtered := filterQAHistory(messages)
		require.Len(t, filtered, 3)
		require.Equal(t, schema.System, filtered[0].Role)
		require.Equal(t, schema.User, filtered[1].Role)
		require.Equal(t, schema.User, filtered[2].Role)
	})

	t.Run("incomplete group", func(t *testing.T) {
		messages := []*schema.Message{
			schema.SystemMessage("规则"),
			schema.UserMessage("问题"),
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{
					{ID: "call-1", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
					{ID: "call-2", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
				},
			},
			schema.ToolMessage("one", "call-1", schema.WithToolName("lookup_color")),
			schema.UserMessage("继续"),
			schema.ToolMessage("late orphan", "call-2", schema.WithToolName("lookup_color")),
		}
		filtered := filterQAHistory(messages)
		require.Len(t, filtered, 3)
		require.Equal(t, schema.User, filtered[2].Role)
		require.Equal(t, "继续", filtered[2].Content)
	})

	t.Run("restores request order", func(t *testing.T) {
		messages := []*schema.Message{
			schema.SystemMessage("规则"),
			schema.UserMessage("问题"),
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{
					{ID: "call-1", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
					{ID: "call-1", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
					{ID: "call-2", Type: "function", Function: schema.FunctionCall{Name: "lookup_color", Arguments: `{}`}},
				},
			},
			schema.ToolMessage("two", "call-2", schema.WithToolName("lookup_color")),
			schema.ToolMessage("one", "call-1", schema.WithToolName("lookup_color")),
		}
		filtered := filterQAHistory(messages)
		require.Len(t, filtered, 5)
		require.Len(t, filtered[2].ToolCalls, 2)
		require.Equal(t, "call-1", filtered[2].ToolCalls[0].ID)
		require.Equal(t, "call-2", filtered[2].ToolCalls[1].ID)
		require.Equal(t, "call-1", filtered[3].ToolCallID)
		require.Equal(t, "one", filtered[3].Content)
		require.Equal(t, "call-2", filtered[4].ToolCallID)
		require.Equal(t, "two", filtered[4].Content)
	})
}

func TestQAAgentLiveGateway(t *testing.T) {
	client, options := gatewayChat(t)
	options.ParallelToolCalls = new(bool)
	tool := chat.Tool{
		Type: "function",
		Function: chat.FunctionDef{
			Name:        "lookup_color",
			Description: "Look up one synthetic color by its exact key.",
			Parameters: json.RawMessage(
				`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`,
			),
		},
	}
	messages := []chat.Message{
		{
			Role:    "system",
			Content: "Follow the synthetic lookup protocol. Make exactly one function call per turn. Never simulate a function call in text.",
		},
		{
			Role:    "user",
			Content: "Use lookup_color with key alpha. If the result includes next_key, call lookup_color again using that exact key. Once a color is returned output only a JSON object with the field color. No markdown.",
		},
	}
	var invokeMu sync.Mutex
	var invokedKeys []string
	var unexpectedKeys []string
	var observeMu sync.Mutex
	var observeEvents []qaAgentEvent
	ctx, cancel := context.WithTimeout(t.Context(), qaAgentTotalTimeout+5*time.Second)
	defer cancel()
	answer, err := runQAAgent(ctx, qaAgentConfig{
		Client:   client,
		Options:  options,
		Messages: messages,
		Tools:    []chat.Tool{tool},
		Invoke: func(_ context.Context, name, args string) (string, error) {
			if name != "lookup_color" {
				return "", fmt.Errorf("unexpected synthetic tool")
			}
			var input map[string]string
			if err := json.Unmarshal([]byte(args), &input); err != nil || len(input) != 1 {
				invokeMu.Lock()
				unexpectedKeys = append(unexpectedKeys, "invalid-args")
				invokeMu.Unlock()
				return "", errors.New("invalid synthetic arguments")
			}
			key := input["key"]
			invokeMu.Lock()
			invokedKeys = append(invokedKeys, key)
			invokeMu.Unlock()
			switch key {
			case "alpha":
				return `{"next_key":"orchid42"}`, nil
			case "orchid42":
				return `{"color":"violet"}`, nil
			default:
				invokeMu.Lock()
				unexpectedKeys = append(unexpectedKeys, key)
				invokeMu.Unlock()
				return "", errors.New("unexpected synthetic key")
			}
		},
		Observe: func(_ context.Context, event qaAgentEvent) error {
			observeMu.Lock()
			observeEvents = append(observeEvents, event)
			observeMu.Unlock()
			return nil
		},
	})
	require.NoError(t, err)
	var parsed map[string]string
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(answer)), &parsed))
	require.Equal(t, "violet", parsed["color"])
	invokeMu.Lock()
	require.Empty(t, unexpectedKeys)
	require.Equal(t, []string{"alpha", "orchid42"}, invokedKeys)
	invokeMu.Unlock()
	observeMu.Lock()
	modelEvents := 0
	toolEvents := 0
	for _, event := range observeEvents {
		if event.Kind == qaAgentEventModelEnd {
			modelEvents++
		}
		if event.Kind == qaAgentEventToolEnd {
			toolEvents++
		}
	}
	observeMu.Unlock()
	require.GreaterOrEqual(t, modelEvents, 3)
	require.LessOrEqual(t, modelEvents, qaAgentMaxModelCalls)
	require.Equal(t, 2, toolEvents)
	t.Logf("live qa agent round trip: model_rounds=%d tool_calls=%d", modelEvents, toolEvents)
}
