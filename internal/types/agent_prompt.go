package types

import (
	"time"
)

// PromptSuspension describes a run that ended waiting on a prompt.
type PromptSuspension struct {
	// Detached is runtime-only: another owner already controls the message.
	Detached  bool       `json:"-"`
	PromptID  string     `json:"pending_id"`
	Kind      string     `json:"kind"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// PendingPromptView restores both open prompts and resolved timeline records.
type PendingPromptView struct {
	Status        string     `json:"status,omitempty"`
	Response      JSON       `json:"response,omitempty"`
	CloseReason   string     `json:"close_reason,omitempty"`
	DelegatedTask string     `json:"delegated_task,omitempty"`
	ID            string     `json:"id"`
	Kind          string     `json:"kind"`
	ToolCallID    string     `json:"tool_call_id"`
	Request       JSON       `json:"request,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}
