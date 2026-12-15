package bankspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	qaExtraReasoningSignature = "kzx_reasoning_signature"
	qaExtraReasoningMetadata  = "kzx_reasoning_metadata"
	qaExtraToolProviderMeta   = "kzx_tool_provider_metadata"
	qaRejectedCallPrefix      = "qa_rejected_call_"
	qaInvalidToolName         = "qa_invalid_tool"
)

type qaToolSpec struct {
	definition chat.Tool
	schema     *jsonschema.Schema
}

type qaModelResponse struct {
	content            string
	reasoning          string
	reasoningSignature string
	reasoningMetadata  types.ProviderMetadata
	toolCalls          []types.LLMToolCall
	finishReason       string
	usage              types.TokenUsage
	hasUsage           bool
}

type qaChatModel struct {
	client            chat.Chat
	base              chat.ChatOptions
	defaultToolChoice string
	toolDefs          map[string]chat.Tool
	boundTools        []*schema.ToolInfo
	runtime           *qaAgentRuntime
	modelTimeout      time.Duration
}

var _ model.ToolCallingChatModel = (*qaChatModel)(nil)

func prepareQAToolSpecs(tools []chat.Tool) ([]qaToolSpec, map[string]qaToolSpec, error) {
	specs := make([]qaToolSpec, 0, len(tools))
	byName := make(map[string]qaToolSpec, len(tools))
	for _, rawTool := range tools {
		toolType := rawTool.Type
		if toolType == "" {
			toolType = "function"
		}
		if toolType != "function" {
			return nil, nil, fmt.Errorf("qa agent: unsupported tool type %q", toolType)
		}
		name := rawTool.Function.Name
		if strings.TrimSpace(name) == "" {
			return nil, nil, errors.New("qa agent: tool name is required")
		}
		if _, exists := byName[name]; exists {
			return nil, nil, fmt.Errorf("qa agent: duplicate tool name %q", name)
		}

		rawSchema := bytes.TrimSpace(rawTool.Function.Parameters)
		normalizedSchema := rawSchema
		if len(normalizedSchema) == 0 || bytes.Equal(normalizedSchema, []byte("null")) {
			normalizedSchema = []byte(`{"type":"object","properties":{}}`)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(normalizedSchema))
		if err != nil {
			return nil, nil, fmt.Errorf("qa agent: tool %q has an invalid JSON schema", name)
		}
		if _, ok := doc.(map[string]any); !ok {
			return nil, nil, fmt.Errorf("qa agent: tool %q schema must be a JSON object", name)
		}
		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource("tool.json", doc); err != nil {
			return nil, nil, fmt.Errorf("qa agent: tool %q schema cannot be registered", name)
		}
		compiled, err := compiler.Compile("tool.json")
		if err != nil {
			return nil, nil, fmt.Errorf("qa agent: tool %q schema cannot be compiled", name)
		}

		definition := cloneChatTool(chat.Tool{
			Type: "function",
			Function: chat.FunctionDef{
				Name:        name,
				Description: rawTool.Function.Description,
				Parameters:  normalizedSchema,
			},
		})
		spec := qaToolSpec{definition: definition, schema: compiled}
		specs = append(specs, spec)
		byName[name] = spec
	}
	return specs, byName, nil
}

func cloneChatTool(tool chat.Tool) chat.Tool {
	cloned := tool
	if len(tool.Function.Parameters) > 0 {
		cloned.Function.Parameters = append(json.RawMessage(nil), tool.Function.Parameters...)
	}
	return cloned
}

func qaToolInfo(spec qaToolSpec) *schema.ToolInfo {
	return &schema.ToolInfo{
		Name:        spec.definition.Function.Name,
		Desc:        spec.definition.Function.Description,
		ParamsOneOf: qaParamsOneOf(spec.definition.Function.Parameters),
	}
}

type qaSchemaNode struct {
	Type        string                     `json:"type"`
	Description string                     `json:"description"`
	Enum        []string                   `json:"enum"`
	Properties  map[string]json.RawMessage `json:"properties"`
	Required    []string                   `json:"required"`
	Items       json.RawMessage            `json:"items"`
}

func qaParamsOneOf(rawSchema json.RawMessage) *schema.ParamsOneOf {
	trimmed := bytes.TrimSpace(rawSchema)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{})
	}
	var root qaSchemaNode
	if json.Unmarshal(trimmed, &root) != nil {
		return nil
	}
	if root.Type != "" && root.Type != "object" {
		return nil
	}
	required := make(map[string]bool, len(root.Required))
	for _, name := range root.Required {
		required[name] = true
	}
	params := make(map[string]*schema.ParameterInfo, len(root.Properties))
	for name, rawProp := range root.Properties {
		info, ok := qaParameterInfo(rawProp)
		if !ok {
			return nil
		}
		info.Required = required[name]
		params[name] = info
	}
	return schema.NewParamsOneOfByParams(params)
}

func qaParameterInfo(raw json.RawMessage) (*schema.ParameterInfo, bool) {
	var node qaSchemaNode
	if json.Unmarshal(raw, &node) != nil {
		return nil, false
	}
	var dataType schema.DataType
	switch node.Type {
	case "string":
		dataType = schema.String
	case "number":
		dataType = schema.Number
	case "integer":
		dataType = schema.Integer
	case "boolean":
		dataType = schema.Boolean
	case "array":
		dataType = schema.Array
	case "object":
		dataType = schema.Object
	default:
		return nil, false
	}
	info := &schema.ParameterInfo{Type: dataType, Desc: node.Description, Enum: node.Enum}
	if dataType == schema.Array {
		if len(bytes.TrimSpace(node.Items)) == 0 {
			return nil, false
		}
		elem, ok := qaParameterInfo(node.Items)
		if !ok {
			return nil, false
		}
		info.ElemInfo = elem
	}
	if dataType == schema.Object && len(node.Properties) > 0 {
		required := make(map[string]bool, len(node.Required))
		for _, name := range node.Required {
			required[name] = true
		}
		sub := make(map[string]*schema.ParameterInfo, len(node.Properties))
		for name, rawProp := range node.Properties {
			child, ok := qaParameterInfo(rawProp)
			if !ok {
				return nil, false
			}
			child.Required = required[name]
			sub[name] = child
		}
		info.SubParams = sub
	}
	return info, true
}

func newQAChatModel(client chat.Chat, base chat.ChatOptions, specs []qaToolSpec, runtime *qaAgentRuntime) (*qaChatModel, error) {
	if client == nil {
		return nil, errors.New("qa chat model: chat client is required")
	}
	if runtime == nil {
		rootCtx := context.Background()
		runtime = newQAAgentRuntime(rootCtx, nil, qaAgentConfig{}, defaultQAAgentTimeouts(), specs)
	}
	toolDefs := make(map[string]chat.Tool, len(specs))
	for _, spec := range specs {
		toolDefs[spec.definition.Function.Name] = cloneChatTool(spec.definition)
	}
	defaultChoice := base.ToolChoice
	base.Tools = nil
	base.ToolChoice = ""
	modelTimeout := runtime.timeouts.Model
	if modelTimeout <= 0 {
		modelTimeout = qaAgentModelCallTimeout
	}
	return &qaChatModel{
		client:            client,
		base:              base,
		defaultToolChoice: defaultChoice,
		toolDefs:          toolDefs,
		runtime:           runtime,
		modelTimeout:      modelTimeout,
	}, nil
}

func (m *qaChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if m == nil {
		return nil, errors.New("qa chat model: receiver is nil")
	}
	bound, err := cloneToolInfos(tools)
	if err != nil {
		return nil, err
	}
	cloned := *m
	cloned.boundTools = bound
	return &cloned, nil
}

func (m *qaChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.generate(ctx, input, qaAgentPhaseToolLoop, opts...)
}

func (m *qaChatModel) generateFinal(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.generate(ctx, input, qaAgentPhaseFinal, opts...)
}

func (m *qaChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.stream(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{msg}), nil
}

func (m *qaChatModel) generate(ctx context.Context, input []*schema.Message, phase string, opts ...model.Option) (*schema.Message, error) {
	chatMessages, chatOptions, err := m.buildCall(input, opts)
	if err != nil {
		return nil, err
	}
	round, started, err := m.beginCall(ctx, phase, input)
	if err != nil {
		return nil, err
	}
	response, callErr := m.callChat(ctx, chatMessages, &chatOptions)
	return m.finishCall(ctx, phase, round, started, len(chatOptions.Tools) > 0, response, callErr)
}

func (m *qaChatModel) stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	chatMessages, chatOptions, err := m.buildCall(input, opts)
	if err != nil {
		return nil, err
	}
	round, started, err := m.beginCall(ctx, qaAgentPhaseToolLoop, input)
	if err != nil {
		return nil, err
	}
	response, callErr := m.callChatStream(ctx, chatMessages, &chatOptions)
	return m.finishCall(ctx, qaAgentPhaseToolLoop, round, started, len(chatOptions.Tools) > 0, response, callErr)
}

func (m *qaChatModel) beginCall(ctx context.Context, phase string, input []*schema.Message) (int, time.Time, error) {
	if err := ctx.Err(); err != nil {
		return 0, time.Time{}, err
	}
	started := time.Now()
	round := 1
	if m.runtime != nil {
		var err error
		round, err = m.runtime.beginModelCall(ctx, phase, input, started)
		if err != nil {
			return 0, time.Time{}, err
		}
	}
	return round, started, nil
}

func (m *qaChatModel) finishCall(
	ctx context.Context,
	phase string,
	round int,
	started time.Time,
	toolsPresent bool,
	response qaModelResponse,
	callErr error,
) (*schema.Message, error) {
	var builderErr error
	var message *schema.Message
	if callErr == nil {
		message, builderErr = m.buildAssistantMessage(phase, toolsPresent, response)
	}
	if builderErr == nil && message != nil && m.runtime != nil {
		if phase == qaAgentPhaseToolLoop && len(message.ToolCalls) > 0 {
			m.runtime.setPendingAssistant(message)
		} else if len(message.ToolCalls) == 0 {
			m.runtime.clearPendingAssistant()
		}
	}

	finalErr := callErr
	if finalErr == nil {
		finalErr = builderErr
	}
	status := qaAgentStatusOK
	reason := ""
	if finalErr != nil {
		status, reason = qaModelErrorStatus(finalErr)
	}

	var usage *types.TokenUsage
	if response.hasUsage {
		copied := response.usage
		usage = &copied
	}
	var observeErr error
	if m.runtime != nil {
		observeErr = m.runtime.endModelCall(ctx, phase, round, started, response.finishReason, len(response.toolCalls), usage, status, reason)
	}
	if finalErr != nil {
		if !isQAAgentContextError(finalErr) && m.runtime != nil {
			m.runtime.fail(finalErr)
		}
		if observeErr != nil && !isQAAgentContextError(observeErr) {
			return nil, errors.Join(finalErr, observeErr)
		}
		return nil, finalErr
	}
	if observeErr != nil {
		return nil, observeErr
	}
	return message, nil
}

func (m *qaChatModel) buildAssistantMessage(phase string, toolsPresent bool, response qaModelResponse) (*schema.Message, error) {
	finishReason := strings.TrimSpace(response.finishReason)
	switch finishReason {
	case "":
		return nil, errQAAgentIncompleteResponse
	case types.FinishReasonIncomplete:
		return nil, errQAAgentIncompleteResponse
	case "length":
		return nil, errQAAgentTruncatedResponse
	}

	if len(response.toolCalls) > 0 {
		if phase == qaAgentPhaseFinal || !toolsPresent {
			return nil, errQAAgentUnexpectedToolCall
		}
		switch finishReason {
		case "tool_calls", "function_call", "stop":
		default:
			return nil, fmt.Errorf("%w: %s", errQAAgentAbnormalFinish, finishReason)
		}
		normalized, err := m.runtime.normalizeToolCalls(response.toolCalls, m.toolDefs)
		if err != nil {
			return nil, err
		}
		return m.assistantMessage(response, normalized), nil
	}

	if finishReason != "stop" {
		if finishReason == "tool_calls" || finishReason == "function_call" {
			return nil, errQAAgentIncompleteResponse
		}
		return nil, fmt.Errorf("%w: %s", errQAAgentAbnormalFinish, finishReason)
	}
	if strings.TrimSpace(response.content) == "" {
		return nil, errQAAgentEmptyAnswer
	}
	return m.assistantMessage(response, nil), nil
}

func (m *qaChatModel) assistantMessage(response qaModelResponse, toolCalls []schema.ToolCall) *schema.Message {
	extra := make(map[string]any)
	if response.reasoningSignature != "" {
		extra[qaExtraReasoningSignature] = response.reasoningSignature
	}
	if len(response.reasoningMetadata) > 0 {
		extra[qaExtraReasoningMetadata] = cloneProviderMetadata(response.reasoningMetadata)
	}
	if len(extra) == 0 {
		extra = nil
	}
	var responseMeta *schema.ResponseMeta
	if response.finishReason != "" || response.hasUsage {
		responseMeta = &schema.ResponseMeta{FinishReason: response.finishReason}
		if response.hasUsage {
			responseMeta.Usage = qaSchemaTokenUsage(response.usage)
		}
	}
	return &schema.Message{
		Role:             schema.Assistant,
		Content:          response.content,
		ReasoningContent: response.reasoning,
		ToolCalls:        toolCalls,
		ResponseMeta:     responseMeta,
		Extra:            extra,
	}
}

func (m *qaChatModel) buildCall(
	input []*schema.Message,
	opts []model.Option,
) ([]chat.Message, chat.ChatOptions, error) {
	messages, err := einoMessagesToChat(input)
	if err != nil {
		return nil, chat.ChatOptions{}, err
	}
	common := model.GetCommonOptions(&model.Options{}, opts...)
	turnInfos := common.Tools
	if turnInfos == nil {
		turnInfos = m.boundTools
	}
	tools, err := m.toolsForTurn(turnInfos)
	if err != nil {
		return nil, chat.ChatOptions{}, err
	}

	chatOptions := m.base
	if _, explicit := chatOptions.Reasoning(); !explicit {
		chatOptions.ReasoningEffort = api.ReasoningOff
	}
	if len(tools) == 0 {
		chatOptions.Tools = nil
		if common.ToolChoice != nil && *common.ToolChoice == schema.ToolChoiceForbidden {
			chatOptions.ToolChoice = "none"
		} else {
			chatOptions.ToolChoice = ""
		}
		return messages, chatOptions, nil
	}

	chatOptions.Tools = tools
	choice := m.defaultToolChoice
	if common.ToolChoice != nil {
		switch *common.ToolChoice {
		case schema.ToolChoiceForbidden:
			choice = "none"
		case schema.ToolChoiceForced:
			choice = "required"
		case schema.ToolChoiceAllowed:
			choice = "auto"
		}
	}
	if choice == "" {
		choice = "auto"
	}
	chatOptions.ToolChoice = choice
	return messages, chatOptions, nil
}

func (m *qaChatModel) toolsForTurn(infos []*schema.ToolInfo) ([]chat.Tool, error) {
	if len(infos) == 0 {
		return nil, nil
	}
	tools := make([]chat.Tool, 0, len(infos))
	seen := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		if info == nil {
			return nil, errors.New("qa chat model: nil tool info")
		}
		name := info.Name
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("qa chat model: empty tool name")
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		if definition, ok := m.toolDefs[name]; ok {
			tools = append(tools, cloneChatTool(definition))
			continue
		}
		var parameters json.RawMessage
		if info.ParamsOneOf != nil {
			js, err := info.ParamsOneOf.ToJSONSchema()
			if err != nil {
				return nil, fmt.Errorf("qa chat model: tool %q schema: %w", name, err)
			}
			if js != nil {
				raw, err := json.Marshal(js)
				if err != nil {
					return nil, fmt.Errorf("qa chat model: tool %q schema: %w", name, err)
				}
				parameters = raw
			}
		}
		tools = append(tools, chat.Tool{
			Type: "function",
			Function: chat.FunctionDef{
				Name:        name,
				Description: info.Desc,
				Parameters:  parameters,
			},
		})
	}
	return tools, nil
}

func (m *qaChatModel) callChat(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (qaModelResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, m.modelTimeout)
	defer cancel()
	response, err := m.client.Chat(callCtx, messages, opts)
	if err != nil {
		if callCtx.Err() != nil {
			return qaModelResponse{}, callCtx.Err()
		}
		return qaModelResponse{}, err
	}
	if err := callCtx.Err(); err != nil {
		return qaModelResponse{}, err
	}
	if response == nil {
		return qaModelResponse{}, errQAAgentIncompleteResponse
	}
	return qaModelResponse{
		content:            response.Content,
		reasoning:          response.ReasoningContent,
		reasoningSignature: response.ReasoningSignature,
		reasoningMetadata:  cloneProviderMetadata(response.ReasoningMetadata),
		toolCalls:          cloneLLMToolCalls(response.ToolCalls),
		finishReason:       response.FinishReason,
		usage:              response.Usage,
		hasUsage:           response.Usage != (types.TokenUsage{}),
	}, nil
}

func (m *qaChatModel) callChatStream(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (qaModelResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, m.modelTimeout)
	defer cancel()
	stream, err := m.client.ChatStream(callCtx, messages, opts)
	if err != nil {
		if callCtx.Err() != nil {
			return qaModelResponse{}, callCtx.Err()
		}
		return qaModelResponse{}, err
	}
	if stream == nil {
		return qaModelResponse{}, errQAAgentIncompleteResponse
	}

	var result qaModelResponse
	terminalSeen := false
	for {
		if err := callCtx.Err(); err != nil {
			return result, err
		}
		select {
		case <-callCtx.Done():
			return result, callCtx.Err()
		case frame, ok := <-stream:
			if !ok {
				if err := callCtx.Err(); err != nil {
					return result, err
				}
				if !terminalSeen || result.finishReason == "" {
					return result, errQAAgentIncompleteResponse
				}
				if result.finishReason == types.FinishReasonIncomplete {
					return result, errQAAgentIncompleteResponse
				}
				return result, nil
			}
			if frame.Usage != nil {
				result.usage = *frame.Usage
				result.hasUsage = true
			}
			switch frame.ResponseType {
			case types.ResponseTypeError:
				if err := callCtx.Err(); err != nil {
					return result, err
				}
				return result, errQAAgentModelStreamError
			case types.ResponseTypeThinking:
				result.reasoning += frame.Content
			case types.ResponseTypeAnswer:
				result.content += frame.Content
				if frame.Done {
					terminalSeen = true
					if frame.FinishReason != "" {
						result.finishReason = frame.FinishReason
					}
					if frame.ToolCalls != nil {
						result.toolCalls = cloneLLMToolCalls(frame.ToolCalls)
					}
					if signature, ok := frame.Data["reasoning_signature"].(string); ok && signature != "" {
						result.reasoningSignature = signature
					}
					if metadata := qaProviderMetadataFromValue(frame.Data["reasoning_metadata"]); len(metadata) > 0 {
						result.reasoningMetadata = metadata
					}
				}
			}
		}
	}
}

func cloneToolInfos(infos []*schema.ToolInfo) ([]*schema.ToolInfo, error) {
	if len(infos) == 0 {
		return nil, nil
	}
	cloned := make([]*schema.ToolInfo, 0, len(infos))
	seen := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		if info == nil {
			return nil, errors.New("qa chat model: nil tool info")
		}
		if strings.TrimSpace(info.Name) == "" {
			return nil, errors.New("qa chat model: empty tool name")
		}
		if _, duplicate := seen[info.Name]; duplicate {
			continue
		}
		seen[info.Name] = struct{}{}
		copied := *info
		if len(info.Extra) > 0 {
			copied.Extra = make(map[string]any, len(info.Extra))
			for key, value := range info.Extra {
				copied.Extra[key] = value
			}
		}
		cloned = append(cloned, &copied)
	}
	return cloned, nil
}

func cloneLLMToolCalls(calls []types.LLMToolCall) []types.LLMToolCall {
	if len(calls) == 0 {
		return nil
	}
	cloned := make([]types.LLMToolCall, len(calls))
	for i, call := range calls {
		cloned[i] = call
		cloned[i].ProviderMetadata = cloneToolCallMetadata(call.ProviderMetadata)
	}
	return cloned
}

func cloneProviderMetadata(metadata types.ProviderMetadata) types.ProviderMetadata {
	if len(metadata) == 0 {
		return nil
	}
	cloned := make(types.ProviderMetadata, len(metadata))
	for key, value := range metadata {
		cloned[key] = append(json.RawMessage(nil), value...)
	}
	return cloned
}

func cloneToolCallMetadata(metadata types.ToolCallMetadata) types.ToolCallMetadata {
	if len(metadata) == 0 {
		return nil
	}
	cloned := make(types.ToolCallMetadata, len(metadata))
	for key, value := range metadata {
		cloned[key] = append(json.RawMessage(nil), value...)
	}
	return cloned
}

func qaProviderMetadataFromValue(value any) types.ProviderMetadata {
	switch metadata := value.(type) {
	case types.ProviderMetadata:
		return cloneProviderMetadata(metadata)
	case types.ToolCallMetadata:
		return cloneProviderMetadata(types.ProviderMetadata(metadata))
	case map[string]json.RawMessage:
		return cloneProviderMetadata(types.ProviderMetadata(metadata))
	case map[string]any:
		raw, err := json.Marshal(metadata)
		if err != nil {
			return nil
		}
		var decoded types.ProviderMetadata
		if json.Unmarshal(raw, &decoded) != nil {
			return nil
		}
		return cloneProviderMetadata(decoded)
	default:
		return nil
	}
}

func qaSchemaTokenUsage(usage types.TokenUsage) *schema.TokenUsage {
	cached := usage.CacheReadTokens
	if cached == 0 {
		cached = usage.CachedTokens
	}
	return &schema.TokenUsage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
		PromptTokenDetails: schema.PromptTokenDetails{
			CachedTokens:     cached,
			CacheWriteTokens: usage.CacheWriteTokens,
		},
	}
}

func chatMessagesToEino(messages []chat.Message) ([]*schema.Message, error) {
	converted := make([]*schema.Message, 0, len(messages))
	for index, message := range messages {
		item, err := chatMessageToEino(message)
		if err != nil {
			return nil, fmt.Errorf("qa agent: message %d: %w", index, err)
		}
		converted = append(converted, item)
	}
	return converted, nil
}

func chatMessageToEino(message chat.Message) (*schema.Message, error) {
	role, err := qaEinoRole(message.Role)
	if err != nil {
		return nil, err
	}
	if len(message.MultiContent) > 0 || len(message.Images) > 0 {
		return nil, errors.New("multimodal chat messages are not supported")
	}
	toolCalls := make([]schema.ToolCall, 0, len(message.ToolCalls))
	for index, call := range message.ToolCalls {
		callType := call.Type
		if callType == "" {
			callType = "function"
		}
		callIndex := index
		var extra map[string]any
		if len(call.ProviderMetadata) > 0 {
			extra = map[string]any{qaExtraToolProviderMeta: cloneToolCallMetadata(call.ProviderMetadata)}
		}
		toolCalls = append(toolCalls, schema.ToolCall{
			Index: &callIndex,
			ID:    call.ID,
			Type:  callType,
			Function: schema.FunctionCall{
				Name:      call.Function.Name,
				Arguments: call.Function.Arguments,
			},
			Extra: extra,
		})
	}
	if len(toolCalls) == 0 {
		toolCalls = nil
	}

	extra := make(map[string]any)
	if message.ReasoningSignature != "" {
		extra[qaExtraReasoningSignature] = message.ReasoningSignature
	}
	if len(message.ReasoningMetadata) > 0 {
		extra[qaExtraReasoningMetadata] = cloneProviderMetadata(message.ReasoningMetadata)
	}
	if len(extra) == 0 {
		extra = nil
	}

	toolName := ""
	if role == schema.Tool {
		toolName = message.Name
	}
	return &schema.Message{
		Role:             role,
		Content:          message.Content,
		Name:             message.Name,
		ToolCallID:       message.ToolCallID,
		ToolName:         toolName,
		ToolCalls:        toolCalls,
		ReasoningContent: message.ReasoningContent,
		Extra:            extra,
	}, nil
}

func einoMessagesToChat(messages []*schema.Message) ([]chat.Message, error) {
	converted := make([]chat.Message, 0, len(messages))
	for index, message := range messages {
		item, err := einoMessageToChat(message)
		if err != nil {
			return nil, fmt.Errorf("qa agent: message %d: %w", index, err)
		}
		converted = append(converted, item)
	}
	return converted, nil
}

func einoMessageToChat(message *schema.Message) (chat.Message, error) {
	if message == nil {
		return chat.Message{}, errors.New("nil message")
	}
	role, err := qaChatRole(message.Role)
	if err != nil {
		return chat.Message{}, err
	}
	toolCalls := make([]chat.ToolCall, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		callType := call.Type
		if callType == "" {
			callType = "function"
		}
		var metadata types.ToolCallMetadata
		if raw, ok := call.Extra[qaExtraToolProviderMeta]; ok {
			metadata = qaToolCallMetadataFromValue(raw)
		}
		toolCalls = append(toolCalls, chat.ToolCall{
			ID:               call.ID,
			Type:             callType,
			ProviderMetadata: metadata,
			Function: chat.FunctionCall{
				Name:      call.Function.Name,
				Arguments: call.Function.Arguments,
			},
		})
	}
	if len(toolCalls) == 0 {
		toolCalls = nil
	}

	var signature string
	if value, ok := message.Extra[qaExtraReasoningSignature].(string); ok {
		signature = value
	}
	var metadata types.ProviderMetadata
	if value, ok := message.Extra[qaExtraReasoningMetadata]; ok {
		metadata = qaProviderMetadataFromValue(value)
	}

	return chat.Message{
		Role:               role,
		Content:            message.Content,
		Name:               message.Name,
		ToolCallID:         message.ToolCallID,
		ToolCalls:          toolCalls,
		ReasoningContent:   message.ReasoningContent,
		ReasoningSignature: signature,
		ReasoningMetadata:  metadata,
	}, nil
}

func qaToolCallMetadataFromValue(value any) types.ToolCallMetadata {
	return types.ToolCallMetadata(qaProviderMetadataFromValue(value))
}

func qaEinoRole(role string) (schema.RoleType, error) {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "system":
		return schema.System, nil
	case "user":
		return schema.User, nil
	case "assistant":
		return schema.Assistant, nil
	case "tool":
		return schema.Tool, nil
	default:
		return "", fmt.Errorf("unsupported role %q", role)
	}
}

func qaChatRole(role schema.RoleType) (string, error) {
	switch role {
	case schema.System:
		return "system", nil
	case schema.User:
		return "user", nil
	case schema.Assistant:
		return "assistant", nil
	case schema.Tool:
		return "tool", nil
	default:
		return "", fmt.Errorf("unsupported role %q", role)
	}
}

func cloneEinoMessage(message *schema.Message) *schema.Message {
	if message == nil {
		return nil
	}
	cloned := *message
	if len(message.ToolCalls) > 0 {
		cloned.ToolCalls = make([]schema.ToolCall, len(message.ToolCalls))
		for index, call := range message.ToolCalls {
			cloned.ToolCalls[index] = call
			if call.Index != nil {
				idx := *call.Index
				cloned.ToolCalls[index].Index = &idx
			}
			if len(call.Extra) > 0 {
				cloned.ToolCalls[index].Extra = make(map[string]any, len(call.Extra))
				for key, value := range call.Extra {
					cloned.ToolCalls[index].Extra[key] = value
				}
			}
		}
	}
	if len(message.Extra) > 0 {
		cloned.Extra = make(map[string]any, len(message.Extra))
		for key, value := range message.Extra {
			cloned.Extra[key] = value
		}
	}
	if message.ResponseMeta != nil {
		meta := *message.ResponseMeta
		if message.ResponseMeta.Usage != nil {
			usage := *message.ResponseMeta.Usage
			meta.Usage = &usage
		}
		cloned.ResponseMeta = &meta
	}
	return &cloned
}

func cloneEinoMessages(messages []*schema.Message) []*schema.Message {
	if len(messages) == 0 {
		return nil
	}
	cloned := make([]*schema.Message, 0, len(messages))
	for _, message := range messages {
		if message == nil {
			continue
		}
		cloned = append(cloned, cloneEinoMessage(message))
	}
	return cloned
}

func qaSchemaValidateArguments(compiled *jsonschema.Schema, arguments string) error {
	if compiled == nil {
		return errors.New("tool schema is unavailable")
	}
	value, err := jsonschema.UnmarshalJSON(strings.NewReader(arguments))
	if err != nil {
		return err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("tool arguments must be a JSON object")
	}
	return compiled.Validate(object)
}
