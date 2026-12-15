package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

const (
	qaAgentTotalToolCalls        = 8
	qaAgentPrefetchedToolCalls   = 1
	qaAgentMaxToolConcurrency    = 2
	qaAgentMaxIterations         = 4
	qaAgentMaxModelCalls         = 5
	qaAgentTotalTimeout          = 45 * time.Second
	qaAgentEvidenceTimeout       = 35 * time.Second
	qaAgentModelCallTimeout      = 15 * time.Second
	qaAgentToolCallTimeout       = 6 * time.Second
	qaAgentPhaseToolLoop         = "tool_loop"
	qaAgentPhaseFinal            = "final"
	qaAgentStatusOK              = "ok"
	qaAgentStatusRejected        = "rejected"
	qaAgentStatusBudgetExhausted = "budget_exhausted"
	qaAgentStatusTimeout         = "timeout"
	qaAgentStatusError           = "error"
)

type qaAgentEventKind string

const (
	qaAgentEventModelStart qaAgentEventKind = "model_start"
	qaAgentEventModelEnd   qaAgentEventKind = "model_end"
	qaAgentEventToolStart  qaAgentEventKind = "tool_start"
	qaAgentEventToolEnd    qaAgentEventKind = "tool_end"
)

// qaAgentEvent contains audit metadata only. It never carries model content,
// reasoning, tool arguments, or tool results.
type qaAgentEvent struct {
	Seq                int
	Kind               qaAgentEventKind
	Phase              string
	Round              int
	CallID             string
	ToolName           string
	Status             string
	Reason             string
	Usage              *types.TokenUsage
	FinishReason       string
	ToolCalls          int
	RemainingToolCalls int
	StartedAt          time.Time
	Duration           time.Duration
}

// qaAgentConfig describes one bounded question turn. Messages must already
// contain the system prompt, the prefetched list_knowledge_bases context, and
// the question. That first list call is counted in the eight-call turn budget,
// so Invoke receives only subsequent tool calls.
type qaAgentConfig struct {
	Client      chat.Chat
	Options     chat.ChatOptions
	Messages    []chat.Message
	Tools       []chat.Tool
	Invoke      func(ctx context.Context, name, args string) (string, error)
	BeforeModel func(context.Context) error
	// Review can request one tool-free pass over this turn's receipts.
	Review  func(context.Context, string) (*qaAgentReview, error)
	Observe func(context.Context, qaAgentEvent) error
}

type qaAgentReview struct {
	// A focused review can replace the initial search and drafting task.
	// Only trusted instructions belong here. Drafts are untrusted data.
	System string
	Task   string
}

type qaAgentTimeouts struct {
	Total    time.Duration
	Evidence time.Duration
	Model    time.Duration
	Tool     time.Duration
}

var (
	errQAAgentIncompleteResponse   = errors.New("qa agent: incomplete model response")
	errQAAgentTruncatedResponse    = errors.New("qa agent: model response was truncated")
	errQAAgentAbnormalFinish       = errors.New("qa agent: abnormal model finish reason")
	errQAAgentModelStreamError     = errors.New("qa agent: model stream error")
	errQAAgentEmptyAnswer          = errors.New("qa agent: empty final answer")
	errQAAgentNoFinalAnswer        = errors.New("qa agent: no final answer")
	errQAAgentUnexpectedToolCall   = errors.New("qa agent: unexpected tool call")
	errQAAgentInvalidToolCallLimit = errors.New("qa agent: invalid tool call correction limit reached")
	errQAAgentIncompleteReceipts   = errors.New("qa agent: incomplete tool receipts at max iterations")
	errQAAgentModelCallBudget      = errors.New("qa agent: model call budget exceeded")
)

type qaInvokeError struct {
	code string
	err  error
}

func (e *qaInvokeError) Error() string {
	if e == nil {
		return "qa tool invocation failed"
	}
	return "qa tool invocation failed: " + e.code
}

func (e *qaInvokeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

type qaAgentRuntime struct {
	cfg              qaAgentConfig
	timeouts         qaAgentTimeouts
	toolSpecs        map[string]qaToolSpec
	runCtx           context.Context
	cancelRun        context.CancelFunc
	toolSem          chan struct{}
	observeMu        sync.Mutex
	mu               sync.Mutex
	remainingTools   int
	usedCallIDs      map[string]struct{}
	invalidCalls     map[string]string
	invalidUsed      bool
	toolResults      map[string]string
	rejectedSequence int
	modelCalls       int
	currentRound     int
	currentInput     []*schema.Message
	pendingAssistant *schema.Message
	fatalErr         error
	eventSequence    int
}

func defaultQAAgentTimeouts() qaAgentTimeouts {
	return qaAgentTimeouts{
		Total:    qaAgentTotalTimeout,
		Evidence: qaAgentEvidenceTimeout,
		Model:    qaAgentModelCallTimeout,
		Tool:     qaAgentToolCallTimeout,
	}
}

func newQAAgentRuntime(
	runCtx context.Context,
	cancelRun context.CancelFunc,
	cfg qaAgentConfig,
	timeouts qaAgentTimeouts,
	specs []qaToolSpec,
) *qaAgentRuntime {
	specMap := make(map[string]qaToolSpec, len(specs))
	for _, spec := range specs {
		specMap[spec.definition.Function.Name] = spec
	}
	usedCallIDs := make(map[string]struct{})
	for _, message := range cfg.Messages {
		if !strings.EqualFold(strings.TrimSpace(message.Role), "assistant") {
			continue
		}
		for _, call := range message.ToolCalls {
			if call.ID != "" {
				usedCallIDs[call.ID] = struct{}{}
			}
		}
	}
	remaining := qaAgentTotalToolCalls - qaAgentPrefetchedToolCalls
	if remaining < 0 {
		remaining = 0
	}
	return &qaAgentRuntime{
		cfg:            cfg,
		timeouts:       timeouts,
		toolSpecs:      specMap,
		runCtx:         runCtx,
		cancelRun:      cancelRun,
		toolSem:        make(chan struct{}, qaAgentMaxToolConcurrency),
		remainingTools: remaining,
		usedCallIDs:    usedCallIDs,
		invalidCalls:   make(map[string]string),
		toolResults:    make(map[string]string),
	}
}

func runQAAgent(ctx context.Context, cfg qaAgentConfig) (string, error) {
	return runQAAgentWithTimeouts(ctx, cfg, defaultQAAgentTimeouts())
}

func runQAAgentWithTimeouts(ctx context.Context, cfg qaAgentConfig, timeouts qaAgentTimeouts) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	defaults := defaultQAAgentTimeouts()
	if timeouts.Total <= 0 {
		timeouts.Total = defaults.Total
	}
	if timeouts.Evidence <= 0 || timeouts.Evidence > timeouts.Total {
		timeouts.Evidence = defaults.Evidence
		if timeouts.Evidence > timeouts.Total {
			timeouts.Evidence = timeouts.Total
		}
	}
	if timeouts.Model <= 0 {
		timeouts.Model = defaults.Model
	}
	if timeouts.Tool <= 0 {
		timeouts.Tool = defaults.Tool
	}
	if cfg.Client == nil {
		return "", errors.New("qa agent: chat client is required")
	}
	if cfg.Invoke == nil {
		return "", errors.New("qa agent: tool invoke callback is required")
	}
	if len(cfg.Messages) == 0 {
		return "", errors.New("qa agent: messages are required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	specs, _, err := prepareQAToolSpecs(cfg.Tools)
	if err != nil {
		return "", err
	}
	initialMessages, err := chatMessagesToEino(cfg.Messages)
	if err != nil {
		return "", err
	}
	initialMessages = filterQAHistory(initialMessages)
	if len(initialMessages) == 0 {
		return "", errors.New("qa agent: no usable messages")
	}

	runCtx, cancelRun := context.WithTimeout(ctx, timeouts.Total)
	defer cancelRun()
	evidenceCtx, cancelEvidence := context.WithTimeout(runCtx, timeouts.Evidence)
	defer cancelEvidence()

	rt := newQAAgentRuntime(runCtx, cancelRun, cfg, timeouts, specs)
	rt.setCurrentInput(initialMessages)
	chatModel, err := newQAChatModel(cfg.Client, cfg.Options, specs, rt)
	if err != nil {
		return "", err
	}
	einoTools := make([]tool.BaseTool, 0, len(specs))
	for _, spec := range specs {
		einoTools = append(einoTools, &qaTool{
			name: spec.definition.Function.Name,
			info: qaToolInfo(spec),
			rt:   rt,
		})
	}
	middleware := &qaAgentMiddleware{
		BaseChatModelAgentMiddleware: &adk.BaseChatModelAgentMiddleware{},
		rt:                           rt,
	}
	agent, err := adk.NewChatModelAgent(evidenceCtx, &adk.ChatModelAgentConfig{
		Name:          "kxz_qa_agent",
		Description:   "Bounded bank knowledge-base question answering agent",
		Model:         chatModel,
		MaxIterations: qaAgentMaxIterations,
		Handlers:      []adk.ChatModelAgentMiddleware{middleware},
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools:               einoTools,
				UnknownToolsHandler: rt.handleUnknownTool,
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("qa agent: create Eino agent: %w", err)
	}
	if err := rt.checkContext(evidenceCtx); err != nil {
		if evidenceCtx.Err() != nil && runCtx.Err() == nil {
			return runQAAgentFinal(runCtx, rt, chatModel)
		}
		return "", err
	}

	runner := adk.NewRunner(runCtx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	finalMessage, exceeded, runErr := rt.runEino(runCtx, evidenceCtx, runner, initialMessages)
	if fatal := rt.fatalError(); fatal != nil {
		return "", fatal
	}
	if runCtx.Err() != nil {
		return "", runCtx.Err()
	}
	if exceeded {
		if runErr != nil {
			return "", runErr
		}
		if err := rt.validateMaxIterationFallback(); err != nil {
			return "", err
		}
		finalMessages, err := rt.buildFinalMessages(true)
		if err != nil {
			return "", err
		}
		return runQAAgentFinalWithMessages(runCtx, rt, chatModel, finalMessages)
	}
	if runErr == nil {
		if finalMessage != nil {
			text, err := qaFinalText(finalMessage.Content)
			if err != nil || cfg.Review == nil {
				return text, err
			}
			review, err := cfg.Review(runCtx, text)
			if err != nil || review == nil {
				return text, err
			}
			input, err := rt.buildFinalMessages(true)
			if err != nil {
				return "", err
			}
			if review.System != "" {
				if input[0].Role != schema.System {
					return "", errors.New("qa agent: missing review system message")
				}
				input[0] = schema.SystemMessage(review.System)
			}
			input = append(input, schema.UserMessage(review.Task))
			return runQAAgentFinalWithMessages(runCtx, rt, chatModel, input)
		}
		if evidenceCtx.Err() != nil {
			return runQAAgentFinal(runCtx, rt, chatModel)
		}
		return "", errQAAgentNoFinalAnswer
	}
	if evidenceCtx.Err() != nil {
		return runQAAgentFinal(runCtx, rt, chatModel)
	}
	return "", runErr
}

func (rt *qaAgentRuntime) runEino(
	runCtx context.Context,
	evidenceCtx context.Context,
	runner *adk.Runner,
	initialMessages []*schema.Message,
) (*schema.Message, bool, error) {
	type processedEvent struct {
		event  *adk.AgentEvent
		role   schema.RoleType
		msg    *schema.Message
		msgErr error
	}

	iterator := runner.Run(evidenceCtx, initialMessages)
	processed := make(chan processedEvent)
	go func() {
		defer close(processed)
		for {
			event, ok := iterator.Next()
			if !ok {
				return
			}
			item := processedEvent{event: event}
			if event != nil && event.Output != nil && event.Output.MessageOutput != nil {
				messageOutput := event.Output.MessageOutput
				item.role = messageOutput.Role
				msg, err := messageOutput.GetMessage()
				item.msg = msg
				item.msgErr = err
				if item.role == "" && msg != nil {
					item.role = msg.Role
				}
			}
			select {
			case processed <- item:
			case <-runCtx.Done():
				return
			}
		}
	}()

	var finalMessage *schema.Message
	var runErr error
	exceeded := false
	for {
		select {
		case <-runCtx.Done():
			return nil, false, runCtx.Err()
		case item, ok := <-processed:
			if !ok {
				return finalMessage, exceeded, runErr
			}
			if item.event != nil && item.event.Err != nil {
				if errors.Is(item.event.Err, adk.ErrExceedMaxIterations) {
					exceeded = true
				} else if runErr == nil {
					runErr = item.event.Err
				}
				continue
			}
			if item.msgErr != nil {
				if runErr == nil {
					runErr = item.msgErr
				}
				continue
			}
			if item.msg != nil && item.role == schema.Assistant && len(item.msg.ToolCalls) == 0 {
				finalMessage = cloneEinoMessage(item.msg)
			}
		}
	}
}

func runQAAgentFinal(runCtx context.Context, rt *qaAgentRuntime, chatModel *qaChatModel) (string, error) {
	finalMessages, err := rt.buildFinalMessages(false)
	if err != nil {
		return "", err
	}
	return runQAAgentFinalWithMessages(runCtx, rt, chatModel, finalMessages)
}

func runQAAgentFinalWithMessages(
	runCtx context.Context,
	rt *qaAgentRuntime,
	chatModel *qaChatModel,
	finalMessages []*schema.Message,
) (string, error) {
	if err := rt.checkContext(runCtx); err != nil {
		return "", err
	}
	if fatal := rt.fatalError(); fatal != nil {
		return "", fatal
	}
	if rt.cfg.BeforeModel != nil {
		if err := rt.cfg.BeforeModel(runCtx); err != nil {
			wrapped := fmt.Errorf("qa agent: before final model permission check: %w", err)
			rt.fail(wrapped)
			return "", wrapped
		}
	}
	if err := rt.checkContext(runCtx); err != nil {
		return "", err
	}
	message, err := chatModel.generateFinal(
		runCtx,
		finalMessages,
		model.WithTools(nil),
		model.WithToolChoice(schema.ToolChoiceForbidden),
	)
	if err != nil {
		return "", err
	}
	if message == nil {
		return "", errQAAgentNoFinalAnswer
	}
	return qaFinalText(message.Content)
}

func qaFinalText(content string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return "", errQAAgentEmptyAnswer
	}
	return content, nil
}

type qaAgentMiddleware struct {
	*adk.BaseChatModelAgentMiddleware
	rt *qaAgentRuntime
}

var _ adk.ChatModelAgentMiddleware = (*qaAgentMiddleware)(nil)

func (h *qaAgentMiddleware) BeforeModelRewriteState(
	ctx context.Context,
	state *adk.ChatModelAgentState,
	_ *adk.ModelContext,
) (context.Context, *adk.ChatModelAgentState, error) {
	if state == nil {
		return ctx, state, errors.New("qa agent: nil agent state")
	}
	if h == nil || h.rt == nil {
		return ctx, state, errors.New("qa agent: nil runtime")
	}
	if err := h.rt.checkContext(ctx); err != nil {
		return ctx, state, err
	}
	if h.rt.cfg.BeforeModel != nil {
		if err := h.rt.cfg.BeforeModel(ctx); err != nil {
			wrapped := fmt.Errorf("qa agent: before model permission check: %w", err)
			h.rt.fail(wrapped)
			return ctx, state, wrapped
		}
	}
	state.Messages = filterQAHistory(state.Messages)
	if len(state.ToolInfos) > 0 {
		filtered := make([]*schema.ToolInfo, 0, len(state.ToolInfos))
		seen := make(map[string]struct{}, len(state.ToolInfos))
		for _, info := range state.ToolInfos {
			if info == nil {
				continue
			}
			if _, ok := h.rt.toolSpecs[info.Name]; !ok {
				continue
			}
			if _, duplicate := seen[info.Name]; duplicate {
				continue
			}
			seen[info.Name] = struct{}{}
			filtered = append(filtered, info)
		}
		state.ToolInfos = filtered
	}
	remaining, used := h.rt.budgetState()
	if remaining < 0 || used < 0 || remaining+used != qaAgentTotalToolCalls-qaAgentPrefetchedToolCalls {
		return ctx, state, errors.New("qa agent: tool budget is inconsistent")
	}
	return ctx, state, nil
}

func (h *qaAgentMiddleware) WrapInvokableToolCall(
	_ context.Context,
	endpoint adk.InvokableToolCallEndpoint,
	toolContext *adk.ToolContext,
) (adk.InvokableToolCallEndpoint, error) {
	return func(ctx context.Context, argumentsInJSON string, opts ...tool.Option) (string, error) {
		callID := ""
		toolName := ""
		if toolContext != nil {
			callID = toolContext.CallID
			toolName = toolContext.Name
		}
		return h.rt.executeKnownTool(ctx, callID, toolName, argumentsInJSON, func(callCtx context.Context) (string, error) {
			if endpoint == nil {
				return "", &qaInvokeError{code: "invoke_unavailable"}
			}
			return endpoint(callCtx, argumentsInJSON, opts...)
		})
	}, nil
}

type qaTool struct {
	name string
	info *schema.ToolInfo
	rt   *qaAgentRuntime
}

var _ tool.InvokableTool = (*qaTool)(nil)

func (t *qaTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	if t == nil || t.info == nil {
		return nil, errors.New("qa tool: missing tool info")
	}
	cloned := *t.info
	if len(t.info.Extra) > 0 {
		cloned.Extra = make(map[string]any, len(t.info.Extra))
		for key, value := range t.info.Extra {
			cloned.Extra[key] = value
		}
	}
	return &cloned, nil
}

func (t *qaTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	if t == nil || t.rt == nil {
		return "", errors.New("qa tool: nil runtime")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	spec, ok := t.rt.toolSpecs[t.name]
	if !ok {
		return "", &qaInvokeError{code: "unknown_tool"}
	}
	if err := qaSchemaValidateArguments(spec.schema, argumentsInJSON); err != nil {
		return "", &qaInvokeError{code: "invalid_arguments"}
	}
	select {
	case t.rt.toolSem <- struct{}{}:
		defer func() { <-t.rt.toolSem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if t.rt.cfg.Invoke == nil {
		return "", &qaInvokeError{code: "invoke_unavailable"}
	}

	var result string
	var invokeErr error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				result = ""
				invokeErr = &qaInvokeError{code: "tool_failed"}
			}
		}()
		result, invokeErr = t.rt.cfg.Invoke(ctx, t.name, argumentsInJSON)
	}()
	if invokeErr != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", &qaInvokeError{code: "tool_failed", err: invokeErr}
	}
	return result, nil
}

func (rt *qaAgentRuntime) executeKnownTool(
	ctx context.Context,
	callID string,
	toolName string,
	arguments string,
	endpoint func(context.Context) (string, error),
) (string, error) {
	if err := rt.checkContext(ctx); err != nil {
		return "", err
	}
	round := rt.currentModelRound()
	started := time.Now()
	if err := rt.observe(rt.observeCtx(), qaAgentEvent{
		Kind:      qaAgentEventToolStart,
		Phase:     qaAgentPhaseToolLoop,
		Round:     round,
		CallID:    callID,
		ToolName:  toolName,
		StartedAt: started,
	}); err != nil {
		return "", err
	}

	granted, remaining := rt.reserveToolCall()
	if !granted {
		receipt := qaToolFailureJSON("tool_budget_exhausted")
		rt.recordToolResult(callID, receipt)
		if err := rt.observeToolEnd(callID, toolName, round, started, qaAgentStatusBudgetExhausted, "tool_budget_exhausted", remaining); err != nil {
			return "", err
		}
		return receipt, nil
	}

	if reason, invalid := rt.invalidToolReason(callID); invalid {
		receipt := qaToolFailureJSON(reason)
		rt.recordToolResult(callID, receipt)
		if err := rt.observeToolEnd(callID, toolName, round, started, qaAgentStatusRejected, reason, remaining); err != nil {
			return "", err
		}
		return receipt, nil
	}

	if err := rt.validateToolInput(toolName, arguments); err != nil {
		reason := "invalid_arguments"
		if _, ok := rt.toolSpecs[toolName]; !ok {
			reason = "unknown_tool"
		}
		receipt := qaToolFailureJSON(reason)
		rt.recordToolResult(callID, receipt)
		if err := rt.observeToolEnd(callID, toolName, round, started, qaAgentStatusRejected, reason, remaining); err != nil {
			return "", err
		}
		return receipt, nil
	}

	toolCtx, cancel := context.WithTimeout(ctx, rt.timeouts.Tool)
	defer cancel()
	result, err := endpoint(toolCtx)
	if err != nil {
		if ctx.Err() != nil {
			observeErr := rt.observeToolEnd(callID, toolName, round, started, qaAgentStatusTimeout, "deadline_exceeded", remaining)
			if observeErr != nil && !isQAAgentContextError(observeErr) {
				return "", errors.Join(ctx.Err(), observeErr)
			}
			return "", ctx.Err()
		}
		status := qaAgentStatusError
		code := "tool_failed"
		if errors.Is(toolCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			status = qaAgentStatusTimeout
			code = "tool_timeout"
		} else {
			var invokeFailure *qaInvokeError
			if errors.As(err, &invokeFailure) && invokeFailure.code != "" {
				code = invokeFailure.code
				if code == "invalid_arguments" || code == "unknown_tool" {
					status = qaAgentStatusRejected
				}
			}
		}
		receipt := qaToolFailureJSON(code)
		rt.recordToolResult(callID, receipt)
		if observeErr := rt.observeToolEnd(callID, toolName, round, started, status, code, remaining); observeErr != nil {
			return "", observeErr
		}
		return receipt, nil
	}

	rt.recordToolResult(callID, result)
	if err := rt.observeToolEnd(callID, toolName, round, started, qaAgentStatusOK, "", remaining); err != nil {
		return "", err
	}
	return result, nil
}

func (rt *qaAgentRuntime) handleUnknownTool(ctx context.Context, name, input string) (string, error) {
	if err := rt.checkContext(ctx); err != nil {
		return "", err
	}
	callID := compose.GetToolCallID(ctx)
	if callID == "" {
		callID = rt.findPendingCallID(name, input)
	}
	round := rt.currentModelRound()
	started := time.Now()
	if err := rt.observe(rt.observeCtx(), qaAgentEvent{
		Kind:      qaAgentEventToolStart,
		Phase:     qaAgentPhaseToolLoop,
		Round:     round,
		CallID:    callID,
		ToolName:  name,
		StartedAt: started,
	}); err != nil {
		return "", err
	}
	granted, remaining := rt.reserveToolCall()
	if !granted {
		receipt := qaToolFailureJSON("tool_budget_exhausted")
		rt.recordToolResult(callID, receipt)
		if err := rt.observeToolEnd(callID, name, round, started, qaAgentStatusBudgetExhausted, "tool_budget_exhausted", remaining); err != nil {
			return "", err
		}
		return receipt, nil
	}
	reason := "unknown_tool"
	if invalidReason, ok := rt.invalidToolReason(callID); ok {
		reason = invalidReason
	}
	receipt := qaToolFailureJSON(reason)
	rt.recordToolResult(callID, receipt)
	if err := rt.observeToolEnd(callID, name, round, started, qaAgentStatusRejected, reason, remaining); err != nil {
		return "", err
	}
	return receipt, nil
}

func (rt *qaAgentRuntime) beginModelCall(
	ctx context.Context,
	phase string,
	input []*schema.Message,
	started time.Time,
) (int, error) {
	if err := rt.checkContext(ctx); err != nil {
		return 0, err
	}
	rt.mu.Lock()
	if rt.modelCalls >= qaAgentMaxModelCalls {
		rt.mu.Unlock()
		return 0, errQAAgentModelCallBudget
	}
	if phase == qaAgentPhaseToolLoop && rt.modelCalls >= qaAgentMaxIterations {
		rt.mu.Unlock()
		return 0, errQAAgentModelCallBudget
	}
	rt.modelCalls++
	round := rt.modelCalls
	rt.currentRound = round
	if phase == qaAgentPhaseToolLoop {
		rt.currentInput = cloneEinoMessages(input)
		rt.pendingAssistant = nil
	}
	remainingTools := rt.remainingTools
	rt.mu.Unlock()

	if err := rt.observe(rt.observeCtx(), qaAgentEvent{
		Kind:               qaAgentEventModelStart,
		Phase:              phase,
		Round:              round,
		RemainingToolCalls: remainingTools,
		StartedAt:          started,
	}); err != nil {
		return round, err
	}
	return round, nil
}

func (rt *qaAgentRuntime) endModelCall(
	_ context.Context,
	phase string,
	round int,
	started time.Time,
	finishReason string,
	toolCalls int,
	usage *types.TokenUsage,
	status string,
	reason string,
) error {
	return rt.observe(rt.observeCtx(), qaAgentEvent{
		Kind:         qaAgentEventModelEnd,
		Phase:        phase,
		Round:        round,
		Status:       status,
		Reason:       reason,
		Usage:        usage,
		FinishReason: finishReason,
		ToolCalls:    toolCalls,
		StartedAt:    started,
		Duration:     time.Since(started),
	})
}

func (rt *qaAgentRuntime) observeToolEnd(
	callID string,
	toolName string,
	round int,
	started time.Time,
	status string,
	reason string,
	remaining int,
) error {
	return rt.observe(rt.observeCtx(), qaAgentEvent{
		Kind:               qaAgentEventToolEnd,
		Phase:              qaAgentPhaseToolLoop,
		Round:              round,
		CallID:             callID,
		ToolName:           toolName,
		Status:             status,
		Reason:             reason,
		RemainingToolCalls: remaining,
		StartedAt:          started,
		Duration:           time.Since(started),
	})
}

func (rt *qaAgentRuntime) observe(ctx context.Context, event qaAgentEvent) error {
	if rt == nil {
		return nil
	}
	rt.observeMu.Lock()
	defer rt.observeMu.Unlock()
	if fatal := rt.fatalError(); fatal != nil {
		return fatal
	}
	if rt.cfg.Observe == nil {
		return nil
	}
	rt.mu.Lock()
	rt.eventSequence++
	event.Seq = rt.eventSequence
	rt.mu.Unlock()
	if err := rt.cfg.Observe(ctx, event); err != nil {
		if rt.runCtx != nil && rt.runCtx.Err() != nil &&
			(errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return rt.runCtx.Err()
		}
		wrapped := fmt.Errorf("qa agent: observe event: %w", err)
		rt.failWithoutObserveLock(wrapped)
		return wrapped
	}
	return nil
}

func (rt *qaAgentRuntime) fail(err error) {
	if rt == nil || err == nil {
		return
	}
	if fatal := rt.fatalError(); fatal != nil {
		return
	}
	rt.failWithoutObserveLock(err)
}

func (rt *qaAgentRuntime) failWithoutObserveLock(err error) {
	rt.mu.Lock()
	if rt.fatalErr == nil {
		rt.fatalErr = err
	}
	rt.mu.Unlock()
	if rt.cancelRun != nil {
		rt.cancelRun()
	}
}

func (rt *qaAgentRuntime) fatalError() error {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.fatalErr
}

func (rt *qaAgentRuntime) observeCtx() context.Context {
	if rt == nil || rt.runCtx == nil {
		return context.Background()
	}
	return rt.runCtx
}

func (rt *qaAgentRuntime) checkContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if rt == nil {
		return nil
	}
	if rt.runCtx != nil && rt.runCtx.Err() != nil {
		return rt.runCtx.Err()
	}
	return nil
}

func (rt *qaAgentRuntime) setCurrentInput(messages []*schema.Message) {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.currentInput) == 0 {
		rt.currentInput = cloneEinoMessages(messages)
	}
}

func (rt *qaAgentRuntime) reserveToolCall() (bool, int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.remainingTools <= 0 {
		return false, 0
	}
	rt.remainingTools--
	return true, rt.remainingTools
}

func (rt *qaAgentRuntime) budgetState() (remaining int, used int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	capacity := qaAgentTotalToolCalls - qaAgentPrefetchedToolCalls
	return rt.remainingTools, capacity - rt.remainingTools
}

func (rt *qaAgentRuntime) currentModelRound() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.currentRound
}

func (rt *qaAgentRuntime) setPendingAssistant(message *schema.Message) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.pendingAssistant = cloneEinoMessage(message)
}

func (rt *qaAgentRuntime) clearPendingAssistant() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.pendingAssistant = nil
}

func (rt *qaAgentRuntime) recordToolResult(callID string, result string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.toolResults[callID] = result
}

func (rt *qaAgentRuntime) invalidToolReason(callID string) (string, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	reason, ok := rt.invalidCalls[callID]
	return reason, ok
}

func (rt *qaAgentRuntime) validateToolInput(toolName string, arguments string) error {
	spec, ok := rt.toolSpecs[toolName]
	if !ok {
		return errors.New("unknown tool")
	}
	return qaSchemaValidateArguments(spec.schema, arguments)
}

func (rt *qaAgentRuntime) normalizeToolCalls(
	rawCalls []types.LLMToolCall,
	toolDefs map[string]chat.Tool,
) ([]schema.ToolCall, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	normalized := make([]schema.ToolCall, 0, len(rawCalls))
	anyInvalid := false
	for index, rawCall := range rawCalls {
		reason := ""
		safeID := rawCall.ID
		if rawCall.ID == "" {
			reason = "missing_call_id"
		} else if strings.HasPrefix(rawCall.ID, "call_dsml_") {
			reason = "dsml_call_blocked"
		} else if _, duplicate := rt.usedCallIDs[rawCall.ID]; duplicate {
			reason = "duplicate_call_id"
		}
		if reason != "" {
			safeID = rt.allocateCallIDLocked()
		} else {
			rt.usedCallIDs[rawCall.ID] = struct{}{}
		}

		callType := rawCall.Type
		if callType == "" {
			callType = "function"
		}
		if reason == "" && callType != "function" {
			reason = "invalid_tool_type"
		}
		name := rawCall.Function.Name
		if reason == "" && strings.TrimSpace(name) == "" {
			reason = "missing_tool_name"
		}
		if strings.TrimSpace(name) == "" {
			name = qaInvalidToolName
		}
		if reason == "" {
			if _, ok := toolDefs[name]; !ok {
				reason = "unknown_tool"
			} else if spec, ok := rt.toolSpecs[name]; !ok {
				reason = "unknown_tool"
			} else if qaSchemaValidateArguments(spec.schema, rawCall.Function.Arguments) != nil {
				reason = "invalid_arguments"
			}
		}
		if reason != "" {
			anyInvalid = true
			rt.invalidCalls[safeID] = reason
		}

		callIndex := index
		var extra map[string]any
		if len(rawCall.ProviderMetadata) > 0 {
			extra = map[string]any{qaExtraToolProviderMeta: cloneToolCallMetadata(rawCall.ProviderMetadata)}
		}
		normalized = append(normalized, schema.ToolCall{
			Index: &callIndex,
			ID:    safeID,
			Type:  "function",
			Function: schema.FunctionCall{
				Name:      name,
				Arguments: rawCall.Function.Arguments,
			},
			Extra: extra,
		})
	}
	if anyInvalid {
		if rt.invalidUsed {
			return nil, errQAAgentInvalidToolCallLimit
		}
		rt.invalidUsed = true
	}
	return normalized, nil
}

func (rt *qaAgentRuntime) allocateCallIDLocked() string {
	for {
		rt.rejectedSequence++
		candidate := fmt.Sprintf("%s%d", qaRejectedCallPrefix, rt.rejectedSequence)
		if _, exists := rt.usedCallIDs[candidate]; exists {
			continue
		}
		rt.usedCallIDs[candidate] = struct{}{}
		return candidate
	}
}

func (rt *qaAgentRuntime) findPendingCallID(name string, input string) string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.pendingAssistant == nil {
		return ""
	}
	for _, call := range rt.pendingAssistant.ToolCalls {
		if call.Function.Name == name && call.Function.Arguments == input {
			if _, already := rt.toolResults[call.ID]; !already {
				return call.ID
			}
		}
	}
	return ""
}

func (rt *qaAgentRuntime) validateMaxIterationFallback() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.modelCalls != qaAgentMaxIterations {
		return errQAAgentIncompleteReceipts
	}
	if rt.pendingAssistant == nil || len(rt.pendingAssistant.ToolCalls) == 0 {
		return errQAAgentIncompleteReceipts
	}
	for _, call := range rt.pendingAssistant.ToolCalls {
		if _, ok := rt.toolResults[call.ID]; !ok {
			return errQAAgentIncompleteReceipts
		}
	}
	return nil
}

func (rt *qaAgentRuntime) buildFinalMessages(requireComplete bool) ([]*schema.Message, error) {
	rt.mu.Lock()
	input := cloneEinoMessages(rt.currentInput)
	pending := cloneEinoMessage(rt.pendingAssistant)
	results := make(map[string]string, len(rt.toolResults))
	for callID, result := range rt.toolResults {
		results[callID] = result
	}
	rt.mu.Unlock()

	if len(input) == 0 {
		return nil, errors.New("qa agent: missing model input for final answer")
	}
	if pending == nil || len(pending.ToolCalls) == 0 {
		return input, nil
	}
	complete := true
	for _, call := range pending.ToolCalls {
		if _, ok := results[call.ID]; !ok {
			complete = false
			break
		}
	}
	if !complete {
		if requireComplete {
			return nil, errQAAgentIncompleteReceipts
		}
		return input, nil
	}
	input = append(input, pending)
	for _, call := range pending.ToolCalls {
		input = append(input, schema.ToolMessage(
			results[call.ID],
			call.ID,
			schema.WithToolName(call.Function.Name),
		))
	}
	return input, nil
}

func filterQAHistory(messages []*schema.Message) []*schema.Message {
	filtered := make([]*schema.Message, 0, len(messages))
	var pendingAssistant *schema.Message
	pendingIDs := make(map[string]struct{})
	pendingTools := make(map[string]*schema.Message)

	discardPending := func() {
		pendingAssistant = nil
		pendingIDs = make(map[string]struct{})
		pendingTools = make(map[string]*schema.Message)
	}
	flushPending := func() {
		if pendingAssistant == nil {
			return
		}
		filtered = append(filtered, pendingAssistant)
		for _, call := range pendingAssistant.ToolCalls {
			if toolMessage := pendingTools[call.ID]; toolMessage != nil {
				filtered = append(filtered, toolMessage)
			}
		}
		discardPending()
	}

	for _, message := range messages {
		if message == nil {
			continue
		}
		cloned := cloneEinoMessage(message)
		switch cloned.Role {
		case schema.Assistant:
			if len(cloned.ToolCalls) > 0 {
				discardPending()
				seen := make(map[string]struct{}, len(cloned.ToolCalls))
				kept := make([]schema.ToolCall, 0, len(cloned.ToolCalls))
				for _, call := range cloned.ToolCalls {
					if strings.TrimSpace(call.ID) == "" {
						continue
					}
					if _, duplicate := seen[call.ID]; duplicate {
						continue
					}
					seen[call.ID] = struct{}{}
					pendingIDs[call.ID] = struct{}{}
					kept = append(kept, call)
				}
				cloned.ToolCalls = kept
				if len(kept) == 0 {
					if strings.TrimSpace(cloned.Content) != "" {
						filtered = append(filtered, cloned)
					}
					continue
				}
				pendingAssistant = cloned
			} else {
				discardPending()
				filtered = append(filtered, cloned)
			}
		case schema.Tool:
			if cloned.ToolCallID == "" {
				continue
			}
			if _, ok := pendingIDs[cloned.ToolCallID]; !ok {
				continue
			}
			delete(pendingIDs, cloned.ToolCallID)
			pendingTools[cloned.ToolCallID] = cloned
			if len(pendingIDs) == 0 {
				flushPending()
			}
		default:
			discardPending()
			filtered = append(filtered, cloned)
		}
	}
	return filtered
}

func qaToolFailureJSON(code string) string {
	message := qaToolFailureMessage(code)
	payload, _ := json.Marshal(map[string]string{
		"status":  "error",
		"error":   code,
		"message": message,
	})
	return string(payload)
}

func qaToolFailureMessage(code string) string {
	switch code {
	case "tool_budget_exhausted":
		return "No more tool calls are available for this question. Answer using the evidence already provided."
	case "missing_call_id":
		return "The tool call had no call_id. Repeat the call once with a valid tool call."
	case "duplicate_call_id":
		return "The tool call reused an earlier call_id. Use a new unique call_id."
	case "dsml_call_blocked":
		return "This tool call format is not accepted. Emit a standard structured function call."
	case "invalid_tool_type":
		return "The tool call type must be function."
	case "missing_tool_name":
		return "The tool call must include a valid tool name."
	case "unknown_tool":
		return "The requested tool is not available. Choose one of the provided tools."
	case "invalid_arguments":
		return "The tool arguments were incomplete or did not match the tool schema."
	case "tool_timeout":
		return "The tool call timed out. Continue with the evidence already available."
	case "invoke_unavailable":
		return "The tool is unavailable in this run."
	default:
		return "The tool call failed. Continue with the evidence already available."
	}
}

func qaModelErrorStatus(err error) (string, string) {
	switch {
	case errors.Is(err, context.Canceled):
		return qaAgentStatusError, "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return qaAgentStatusTimeout, "deadline_exceeded"
	case errors.Is(err, errQAAgentTruncatedResponse):
		return qaAgentStatusError, "output_truncated"
	case errors.Is(err, errQAAgentIncompleteResponse):
		return qaAgentStatusError, "incomplete_response"
	case errors.Is(err, errQAAgentAbnormalFinish):
		return qaAgentStatusError, "abnormal_finish"
	case errors.Is(err, errQAAgentUnexpectedToolCall):
		return qaAgentStatusError, "unexpected_tool_call"
	case errors.Is(err, errQAAgentInvalidToolCallLimit):
		return qaAgentStatusError, "invalid_tool_call_limit"
	case errors.Is(err, errQAAgentEmptyAnswer):
		return qaAgentStatusError, "empty_answer"
	case errors.Is(err, errQAAgentModelStreamError):
		return qaAgentStatusError, "model_stream_error"
	default:
		return qaAgentStatusError, "model_call_failed"
	}
}

func isQAAgentContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
