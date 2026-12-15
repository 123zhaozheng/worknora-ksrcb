package bankconnector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ToolOutcomeOK                    = "ok"
	ToolOutcomeEmpty                 = "empty"
	ToolOutcomePartial               = "partial"
	ToolOutcomeDenied                = "denied"
	ToolOutcomeInvalidArgument       = "invalid_argument"
	ToolOutcomeResourceUnavailable   = "resource_unavailable"
	ToolOutcomeModeUnavailable       = "mode_unavailable"
	ToolOutcomeScopeTooLarge         = "scope_too_large"
	ToolOutcomeDependencyUnavailable = "dependency_unavailable"
	ToolOutcomeBudgetExhausted       = "budget_exhausted"
	ToolOutcomeRateLimited           = "rate_limited"
	ToolOutcomeError                 = "error"
)

type connectorToolEventRow struct {
	ID           string    `gorm:"column:id"`
	RequestID    string    `gorm:"column:request_id"`
	ConnectionID string    `gorm:"column:connection_id"`
	GrantID      string    `gorm:"column:grant_id"`
	TenantID     uint64    `gorm:"column:tenant_id"`
	UserID       string    `gorm:"column:user_id"`
	KBID         string    `gorm:"column:kb_id"`
	Action       string    `gorm:"column:action"`
	Mode         string    `gorm:"column:mode"`
	Outcome      string    `gorm:"column:outcome"`
	Detail       string    `gorm:"column:detail"`
	OccurredAt   time.Time `gorm:"column:occurred_at"`
}

func (connectorToolEventRow) TableName() string { return "bank_connector_tool_events" }

// ConnectorToolEvent is one detailed v2 per-library attempt. Detail is
// sanitized JSON metadata and must never contain raw queries, content, tokens
// or redeemable handles.
type ConnectorToolEvent struct {
	ID           string          `json:"id"`
	RequestID    string          `json:"request_id"`
	ConnectionID string          `json:"connection_id"`
	GrantID      string          `json:"grant_id,omitempty"`
	TenantID     uint64          `json:"tenant_id"`
	UserID       string          `json:"user_id"`
	KBID         string          `json:"kb_id,omitempty"`
	Action       string          `json:"action"`
	Mode         string          `json:"mode,omitempty"`
	Outcome      string          `json:"outcome"`
	Detail       json.RawMessage `json:"detail,omitempty"`
	OccurredAt   time.Time       `json:"occurred_at"`
}

func (row connectorToolEventRow) public() ConnectorToolEvent {
	event := ConnectorToolEvent{
		ID:           row.ID,
		RequestID:    row.RequestID,
		ConnectionID: row.ConnectionID,
		GrantID:      row.GrantID,
		TenantID:     row.TenantID,
		UserID:       row.UserID,
		KBID:         row.KBID,
		Action:       row.Action,
		Mode:         row.Mode,
		Outcome:      row.Outcome,
		OccurredAt:   row.OccurredAt,
	}
	if row.Detail != "" {
		event.Detail = json.RawMessage(row.Detail)
	}
	return event
}

func validToolEventName(value string, limit int) bool {
	if value == "" || len(value) > limit || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for index := 1; index < len(value); index++ {
		char := value[index]
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_' || char == '/' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func validToolEventMode(mode string) bool {
	switch mode {
	case "", "hybrid", "semantic", "keyword", "literal":
		return true
	}
	return false
}

func connectorToolEventRequestID(ctx context.Context) string {
	if ctx != nil {
		if request, ok := ctx.Value(auditKey{}).(*callAudit); ok && request != nil {
			return request.prefix + "0000"
		}
	}
	return uuid.NewString()
}

func sameConnectorToolEvent(left, right connectorToolEventRow) bool {
	return left.RequestID == right.RequestID &&
		left.ConnectionID == right.ConnectionID &&
		left.GrantID == right.GrantID &&
		left.TenantID == right.TenantID &&
		left.UserID == right.UserID &&
		left.KBID == right.KBID &&
		left.Action == right.Action &&
		left.Mode == right.Mode &&
		left.Outcome == right.Outcome &&
		left.Detail == right.Detail
}

func recordConnectorToolEvent(tx *gorm.DB, record ConnectorToolEvent) (ConnectorToolEvent, bool, error) {
	if tx == nil || tx.Statement == nil {
		return ConnectorToolEvent{}, false, errors.New("connector database unavailable")
	}
	ctx := context.Background()
	if tx.Statement.Context != nil {
		ctx = tx.Statement.Context
	}
	if record.ID == "" {
		record.ID = eventID(ctx)
	}
	if record.RequestID == "" {
		record.RequestID = connectorToolEventRequestID(ctx)
	}
	if record.OccurredAt.IsZero() {
		record.OccurredAt = time.Now().UTC()
	} else {
		record.OccurredAt = record.OccurredAt.UTC()
	}
	if !bounded(record.ID, 64) || !bounded(record.RequestID, 64) ||
		!canonical(record.ConnectionID) || record.TenantID == 0 || !bounded(record.UserID, 64) {
		return ConnectorToolEvent{}, false, fmt.Errorf("%w: invalid connector tool event identity", invalid)
	}
	if record.GrantID != "" && !canonical(record.GrantID) {
		return ConnectorToolEvent{}, false, fmt.Errorf("%w: invalid connector tool event grant", invalid)
	}
	if record.KBID != "" && !bounded(record.KBID, 128) {
		return ConnectorToolEvent{}, false, fmt.Errorf("%w: invalid connector tool event kb_id", invalid)
	}
	if !validToolEventName(record.Action, 48) || !validToolEventMode(record.Mode) ||
		!validToolEventName(record.Outcome, 32) {
		return ConnectorToolEvent{}, false, fmt.Errorf("%w: invalid connector tool event action or outcome", invalid)
	}
	detail := ""
	if len(record.Detail) > 0 {
		if !json.Valid(record.Detail) {
			return ConnectorToolEvent{}, false, fmt.Errorf("%w: connector tool event detail must be JSON", invalid)
		}
		detail = string(record.Detail)
	}
	row := connectorToolEventRow{
		ID:           record.ID,
		RequestID:    record.RequestID,
		ConnectionID: record.ConnectionID,
		GrantID:      record.GrantID,
		TenantID:     record.TenantID,
		UserID:       record.UserID,
		KBID:         record.KBID,
		Action:       record.Action,
		Mode:         record.Mode,
		Outcome:      record.Outcome,
		Detail:       detail,
		OccurredAt:   record.OccurredAt,
	}
	insert := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoNothing: true,
	}).Create(&row)
	if insert.Error != nil {
		return ConnectorToolEvent{}, false, insert.Error
	}
	if insert.RowsAffected == 1 {
		return row.public(), true, nil
	}
	var existing connectorToolEventRow
	if err := tx.Where("id = ?", row.ID).Take(&existing).Error; err != nil {
		return ConnectorToolEvent{}, false, err
	}
	if !sameConnectorToolEvent(existing, row) {
		return ConnectorToolEvent{}, false, fmt.Errorf("%w: duplicate connector tool event id", invalid)
	}
	return existing.public(), false, nil
}

// RecordConnectorToolEvent appends one detailed v2 attempt. Supplying a stable
// ID makes retries idempotent when every business field matches.
func RecordConnectorToolEvent(tx *gorm.DB, record ConnectorToolEvent) (ConnectorToolEvent, error) {
	stored, _, err := recordConnectorToolEvent(tx, record)
	return stored, err
}

// RecordConnectorToolSuccess atomically records the detailed v2 event and the
// existing bank_connector_events success row in the caller's transaction.
func RecordConnectorToolSuccess(tx *gorm.DB, record ConnectorToolEvent) error {
	return connectorTx(tx, func(tx *gorm.DB) error {
		stored, created, err := recordConnectorToolEvent(tx, record)
		if err != nil || !created {
			return err
		}
		target := stored.GrantID
		if target == "" {
			target = stored.ConnectionID
		}
		return event(tx, target, stored.Action)
	})
}

// RecordConnectorToolFailure atomically records the detailed v2 attempt and
// the existing bank_connector_events failed:<action> row. Use a fresh
// transaction outside a rolled-back tool transaction.
func RecordConnectorToolFailure(tx *gorm.DB, record ConnectorToolEvent) error {
	return connectorTx(tx, func(tx *gorm.DB) error {
		stored, created, err := recordConnectorToolEvent(tx, record)
		if err != nil || !created {
			return err
		}
		target := stored.GrantID
		if target == "" {
			target = stored.ConnectionID
		}
		action := "failed:" + stored.Action
		if len(action) > 32 {
			action = "failed:unknown"
		}
		return event(tx, target, action)
	})
}

// ConnectorToolEvents returns one request's detailed events in stable order.
func ConnectorToolEvents(tx *gorm.DB, requestID string) ([]ConnectorToolEvent, error) {
	if tx == nil || tx.Statement == nil {
		return nil, errors.New("connector database unavailable")
	}
	if !bounded(requestID, 64) {
		return nil, fmt.Errorf("%w: invalid connector tool event request_id", invalid)
	}
	var rows []connectorToolEventRow
	if err := tx.Where("request_id = ?", requestID).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ConnectorToolEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.public())
	}
	return out, nil
}
