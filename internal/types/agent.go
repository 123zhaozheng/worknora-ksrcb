package types

import (
	"context"
	"encoding/json"
	"time"
)

// UnlimitedMaxIterations is the stored MaxIterations value meaning the ReAct
// loop has no round cap. Zero still means "unset, apply default" so agents
// that omit the field keep their current behaviour.
const UnlimitedMaxIterations = -1

// Tool defines the interface that all agent tools must implement
type Tool interface {
	// Name returns the unique identifier for this tool
	Name() string

	// Description returns a human-readable description of what the tool does
	Description() string

	// Parameters returns the JSON Schema for the tool's parameters
	Parameters() json.RawMessage

	// Execute runs the tool with the given arguments
	Execute(ctx context.Context, args json.RawMessage) (*ToolResult, error)
}

// ToolResult represents the result of a tool execution
type ToolResult struct {
	// OutputFiles holds sandbox references for this live result only. History
	// uses the final answer's persistent resource references instead.
	// A non-nil empty slice means output inspection found no eligible changes;
	// nil means no output inspection result is available.
	OutputFiles []string               `json:"-"`
	Success     bool                   `json:"success"`          // Whether the tool executed successfully
	Output      string                 `json:"output"`           // Human-readable output
	Data        map[string]interface{} `json:"data,omitempty"`   // Structured data for programmatic use
	Error       string                 `json:"error,omitempty"`  // Error message if execution failed
	Images      []string               `json:"images,omitempty"` // Base64 data URIs from tool (e.g. MCP image content)
	// ImageDescriptions is aligned with Images and holds a vision model's
	// description of each for a chat model that cannot view them ("" when an
	// image could not be described). Live only.
	ImageDescriptions []string `json:"-"`
	// ImageDetail ("brief" or "full") and ImageFocus carry how closely the
	// model asked to read Images when it cannot view them. Live only.
	ImageDetail string `json:"-"`
	ImageFocus  string `json:"-"`
	// Suspend, when set, means the call did not run: it is waiting on a user
	// prompt and the run must end so it can be resumed later. Live only.
	Suspend *PromptSuspension `json:"-"`
}

// ToolCall represents a single tool invocation within an agent step
type ToolCall struct {
	// Target identifies the actual proxy target; Name/Args retain the model call for replay.
	Target           *ToolCallTarget        `json:"target,omitempty"`
	ID               string                 `json:"id"`                          // Function call ID from LLM
	Name             string                 `json:"name"`                        // Tool name
	Args             map[string]interface{} `json:"args"`                        // Tool arguments
	Result           *ToolResult            `json:"result"`                      // Execution result (contains Output)
	Reflection       string                 `json:"reflection,omitempty"`        // Agent's reflection on this tool call result (if enabled)
	Duration         int64                  `json:"duration"`                    // Execution time in milliseconds
	ProviderMetadata ToolCallMetadata       `json:"provider_metadata,omitempty"` // Provider-specific tool-call state for replay
}

// ToolCallTarget identifies a resolved invocation without rewriting the model's
// function call, which must be preserved for history replay and provider state.
type ToolCallTarget struct {
	Name        string                 `json:"name"`
	Args        map[string]interface{} `json:"args"`
	ServiceName string                 `json:"service_name"`
	ToolName    string                 `json:"tool_name"`
}

// ExecutionName returns the resolved target name for presentation and tracing.
func (t ToolCall) ExecutionName() string {
	if t.Target != nil {
		return t.Target.Name
	}
	return t.Name
}

// ExecutionArgs returns the resolved target arguments without changing replay data.
func (t ToolCall) ExecutionArgs() map[string]interface{} {
	if t.Target != nil {
		return t.Target.Args
	}
	return t.Args
}

// BackgroundInjection is one background-work message the engine put in front
// of the model before a step's LLM call. History replays it in place; AckIDs
// are the completion notices it delivered, acknowledged once the assistant
// message carrying the step is persisted.
type BackgroundInjection struct {
	Content string   `json:"content"`
	AckIDs  []string `json:"ack_ids,omitempty"`
}

// AgentStep represents one iteration of the ReAct loop
type AgentStep struct {
	Iteration int    `json:"iteration"` // Iteration number (0-indexed)
	Thought   string `json:"thought"`   // LLM's reasoning/thinking (Think phase)
	// Progress is user-facing commentary from a non-terminal round. Thought stays intact for model replay.
	Progress        string `json:"progress,omitempty"`
	ProgressEventID string `json:"progress_event_id,omitempty"`
	// UserMessagesBefore records consumed steer rows in delivery order, before
	// this model response. Unlike timestamps, this remains unambiguous on replay.
	UserMessagesBefore []string `json:"user_messages_before,omitempty"`
	// BackgroundInjections are background-work messages delivered before this
	// model response, after the step's steered messages, in delivery order.
	BackgroundInjections []BackgroundInjection `json:"background_injections,omitempty"`
	// BackgroundSeenIDs are finished background items whose results this
	// step's tool calls (work_wait, work_cancel) returned to the model.
	BackgroundSeenIDs []string `json:"background_seen_ids,omitempty"`
	// IntermediateAnswer preserves a plain answer followed by a loop-end steer.
	// The canonical final answer is still stored in Message.Content.
	IntermediateAnswer bool `json:"intermediate_answer,omitempty"`
	// ReasoningContent stores the OpenAI-protocol reasoning_content emitted by the
	// model in this round. Persisted on AgentStep so cross-turn replay can put it
	// back on the assistant message — required by MiMo / DeepSeek V3.2+ thinking
	// mode, ignored by providers that don't recognize the field.
	ReasoningContent string `json:"reasoning_content,omitempty"`
	// ReasoningSignature / ReasoningMetadata are the provider artifacts that
	// must accompany ReasoningContent on replay (Anthropic signatures,
	// OpenAI Responses encrypted reasoning items).
	ReasoningSignature string           `json:"reasoning_signature,omitempty"`
	ReasoningMetadata  ProviderMetadata `json:"reasoning_metadata,omitempty"`
	ToolCalls          []ToolCall       `json:"tool_calls"` // Tools called in this step (Act phase)
	// Approvals is the user decision for tools in this step. It is stored with
	// the step so a reloaded transcript can show what was allowed or refused.
	Approvals []ToolApprovalRecord `json:"approvals,omitempty"`
	Timestamp time.Time            `json:"timestamp"` // When this step occurred
	// Truncated marks the round the completion-token cap cut off. It rides in
	// the agent_steps JSON so a reloaded, shared or re-opened conversation can
	// still show that the answer stops mid-sentence by design, rather than
	// looking finished. Live streaming carries the same fact on the answer
	// event; this is what survives the round trip.
	Truncated bool `json:"truncated,omitempty"`
}

// HostApprovalSnapshot is the Lite host card stored with a tool approval.
type HostApprovalSnapshot struct {
	Reason          string   `json:"reason"`
	Command         string   `json:"command,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	GrantPath       string   `json:"grant_path,omitempty"`
	GrantAccess     string   `json:"grant_access,omitempty"`
	DenialSnippet   string   `json:"denial_snippet,omitempty"`
	FirstAttemptRan bool     `json:"first_attempt_ran,omitempty"`
	AllowSession    bool     `json:"allow_session"`
	SessionRules    []string `json:"session_rules,omitempty"`
	Reviewer        string   `json:"reviewer,omitempty"`
	RiskLevel       string   `json:"risk_level,omitempty"`
	Tool            string   `json:"tool,omitempty"`
	FilePath        string   `json:"file_path,omitempty"`
	WriteMode       string   `json:"write_mode,omitempty"`
	WriteBytes      int      `json:"write_bytes,omitempty"`
}

// ToolApprovalRecord is one human approval attached to an agent step.
type ToolApprovalRecord struct {
	PendingID      string                `json:"pending_id"`
	ToolCallID     string                `json:"tool_call_id,omitempty"`
	Kind           string                `json:"kind,omitempty"`
	ServiceName    string                `json:"service_name,omitempty"`
	MCPToolName    string                `json:"mcp_tool_name,omitempty"`
	Description    string                `json:"description,omitempty"`
	ArgsJSON       string                `json:"args_json,omitempty"`
	TimeoutSeconds int                   `json:"timeout_seconds,omitempty"`
	RequestedAt    int64                 `json:"requested_at,omitempty"`
	Host           *HostApprovalSnapshot `json:"host,omitempty"`
	Resolved       bool                  `json:"resolved,omitempty"`
	Approved       bool                  `json:"approved,omitempty"`
	Reason         string                `json:"reason,omitempty"`
	TimedOut       bool                  `json:"timed_out,omitempty"`
	Canceled       bool                  `json:"canceled,omitempty"`
	Scope          string                `json:"scope,omitempty"`
	RiskLevel      string                `json:"risk_level,omitempty"`
}

// GetObservations returns observations from all tool calls in this step
// This is a convenience method to maintain backward compatibility
func (s *AgentStep) GetObservations() []string {
	observations := make([]string, 0, len(s.ToolCalls))
	for _, tc := range s.ToolCalls {
		if tc.Result != nil && tc.Result.Output != "" {
			observations = append(observations, tc.Result.Output)
		}
		if tc.Reflection != "" {
			observations = append(observations, "Reflection: "+tc.Reflection)
		}
	}
	return observations
}
