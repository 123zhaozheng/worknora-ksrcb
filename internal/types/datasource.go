package types

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrDataSourceSettingsConflict means the saved connector changed during a selection update.
var ErrDataSourceSettingsConflict = errors.New("data source configuration changed; reload before retrying")

// Data source types and constants
const (
	// Connector types

	// ConnectorTypeLark is Feishu's international edition (open.larksuite.com).
	// It shares the Feishu connector; only the API host and tenant differ.

	// ConnectorTypeFeishuDrive is the Feishu Drive (云盘) mode: syncs documents
	// under a user-supplied Drive folder_token, as opposed to a Wiki space.
	// Shares the feishu connector package; only resource enumeration + fetch differ.

	// ConnectorTypeLarkDrive is the Lark (international) Drive mode, the
	// international counterpart of ConnectorTypeFeishuDrive.

	ConnectorTypeGitLab = "gitlab"

	// Sync modes

	// Data source status

	// Sync log status
	SyncLogStatusRunning = "running"

	SyncLogStatusFailed = "failed"
)

// SyncLog records the execution of a sync task
type SyncLog struct {
	// Unique identifier
	ID string `json:"id" gorm:"type:varchar(36);primaryKey" extensions:"x-agent=sync_log_id"`

	// Reference to the data source
	DataSourceID string `json:"data_source_id" gorm:"index" extensions:"x-agent"`

	// Workspace ID
	TenantID uint64 `json:"tenant_id" gorm:"index"`

	// Sync status: running, success, partial, failed, canceled
	Status string `json:"status" gorm:"type:varchar(32);index" extensions:"x-agent"`

	// Sync start time
	StartedAt time.Time `json:"started_at" extensions:"x-agent"`

	// Sync completion time
	FinishedAt *time.Time `json:"finished_at" extensions:"x-agent"`

	// Total items fetched from source
	ItemsTotal int `json:"items_total" extensions:"x-agent"`

	// New items created in knowledge base
	ItemsCreated int `json:"items_created" extensions:"x-agent"`

	// Existing items updated
	ItemsUpdated int `json:"items_updated" extensions:"x-agent"`

	// Items deleted from knowledge base
	ItemsDeleted int `json:"items_deleted" extensions:"x-agent"`

	// Items skipped (no changes detected)
	ItemsSkipped int `json:"items_skipped" extensions:"x-agent"`

	// Items that failed to sync
	ItemsFailed int `json:"items_failed" extensions:"x-agent"`

	// Error details if status is "failed"
	ErrorMessage string `json:"error_message"`

	// Detailed sync result (JSON-encoded)
	Result JSON `json:"result" gorm:"type:jsonb"`

	// Creation timestamp (usually same as StartedAt)
	CreatedAt time.Time `json:"created_at"`

	// Last update timestamp
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the table name for SyncLog
func (s *SyncLog) TableName() string {
	return "sync_logs"
}

// BeforeCreate hook to generate UUID
func (s *SyncLog) BeforeCreate(tx *gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.New().String()
	}
	if s.StartedAt.IsZero() {
		s.StartedAt = time.Now().UTC()
	}
	return nil
}

// SyncCursor represents the position/state for incremental sync
// Connector-specific structure allows flexibility
type SyncCursor struct {
	// Timestamp of last sync
	LastSyncTime time.Time `json:"last_sync_time"`

	// Connector-specific cursor (e.g., pagination token, offset, etc.)
	ConnectorCursor map[string]interface{} `json:"connector_cursor"`

	// Hash of the last full sync to detect schema changes
	LastSchemaHash string `json:"last_schema_hash"`
}

// SyncResult summarizes the outcome of a sync operation
type SyncResult struct {
	// Total items processed
	Total int `json:"total"`

	// Items created
	Created int `json:"created"`

	// Items updated
	Updated int `json:"updated"`

	// Items deleted
	Deleted int `json:"deleted"`

	// Items skipped (no changes)
	Skipped int `json:"skipped"`

	// Items that failed
	Failed int `json:"failed"`

	// Deleted items whose KB deletion failed (a subset of Failed). Past the
	// connector cursor, so normally only a later full sync retries them.
	DeletionFailed int `json:"deletion_failed,omitempty"`

	// Per-item failure samples (capped), shown in the sync-log UI.
	Errors []SyncItemError `json:"errors,omitempty"`

	// Per-item source-deletion samples (capped), shown in the sync-log UI.
	DeletedItems []SyncDeletedItem `json:"deleted_items,omitempty"`

	// Updated cursor for next incremental sync
	NextCursor *SyncCursor `json:"next_cursor,omitempty"`
}

// SyncDeletedItem records one document or selected resource deleted in the
// external source system, surfaced in the sync-log drawer and resource picker.
type SyncDeletedItem struct {
	ExternalID       string `json:"external_id,omitempty"`
	SourceResourceID string `json:"source_resource_id,omitempty"`
	Title            string `json:"title,omitempty"`
}

// SyncItemError is one user-facing failure sample. It carries a stable i18n
// Code (+ interpolation Params) so the frontend localises it to the viewer's
// language, plus a Message fallback for clients without the key. The raw API
// status/body/log_id is never stored here — that stays in the server logs.
type SyncItemError struct {
	// Title is the document title (user content, not translated).
	Title string `json:"title,omitempty"`
	// Code is a stable key the frontend maps to a localized string, e.g.
	// "feishu_rate_limited" → datasource.syncError.feishu_rate_limited.
	Code string `json:"code,omitempty"`
	// Params are interpolation values for the localized string, e.g. {"code":"1663"}.
	Params map[string]string `json:"params,omitempty"`
	// Message is a human fallback used when the client has no i18n key for Code.
	Message string `json:"message,omitempty"`
}

// Display renders the sample as a single plain string for server-side use
// (logs, fatal-error detail). The localised UI string is built on the frontend
// from Code/Params; this is only a non-localised fallback.
func (e SyncItemError) Display() string {
	switch {
	case e.Title != "" && e.Message != "":
		return e.Title + ": " + e.Message
	case e.Message != "":
		return e.Message
	default:
		return e.Title
	}
}

// UnmarshalJSON keeps old sync logs readable: historically each error was a
// plain JSON string, so a bare string decodes into Message.
func (e *SyncItemError) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		e.Message = s
		return nil
	}
	type alias SyncItemError
	var a alias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*e = SyncItemError(a)
	return nil
}

// ToJSON converts a value to JSON type
func (r *SyncCursor) ToJSON() (JSON, error) {
	if r == nil {
		return nil, nil
	}
	bytes, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return JSON(bytes), nil
}

// ToJSON converts a value to JSON type
func (r *SyncResult) ToJSON() (JSON, error) {
	if r == nil {
		return nil, nil
	}
	bytes, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return JSON(bytes), nil
}

// ParseSyncLogResult parses the result JSON from sync log
func (s *SyncLog) ParseResult() (*SyncResult, error) {
	if len(s.Result) == 0 {
		return nil, nil
	}
	var result SyncResult
	if err := json.Unmarshal(s.Result, &result); err != nil {
		return nil, err
	}
	return &result, nil
}
