package bankconnector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type auditKey struct{}

type callAudit struct {
	prefix string
	next   atomic.Uint32
}

func withAudit(ctx context.Context) (context.Context, string) {
	request, ok := ctx.Value(auditKey{}).(*callAudit)
	if !ok {
		request = &callAudit{prefix: uuid.NewString()[:32]}
		ctx = context.WithValue(ctx, auditKey{}, request)
	}
	return ctx, request.prefix + "0000"
}

func eventID(ctx context.Context) string {
	if request, ok := ctx.Value(auditKey{}).(*callAudit); ok {
		return fmt.Sprintf("%s%04x", request.prefix, request.next.Add(1)-1)
	}
	return uuid.NewString()
}

func event(tx *gorm.DB, id, action string) error {
	insert := tx.Table("bank_connector_events").Create(map[string]any{
		"id": eventID(tx.Statement.Context), "grant_id": id, "action": action, "occurred_at": time.Now().UTC(),
	})
	if insert.Error != nil {
		return insert.Error
	}
	if insert.RowsAffected != 1 {
		return errors.New("connector event not recorded")
	}
	return nil
}

func (s *Store) failedCall(ctx context.Context, cred credential, tool string) {
	if toolKind(tool) == "" && !isV2ConnectorTool(tool) &&
		tool != "tools/list" && tool != "auth" && tool != "rate_limit" {
		tool = "unknown"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	insert := s.db.WithContext(ctx).Exec(`INSERT INTO bank_connector_events (id, grant_id, action, occurred_at)
		SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM bank_connector_grants WHERE id=? AND token_hash=?)
			OR EXISTS (SELECT 1 FROM bank_connector_connections WHERE id=? AND token_hash=?)`,
		eventID(ctx), cred.id, "failed:"+tool, time.Now().UTC(), cred.id, cred.digest, cred.id, cred.digest)
	if insert.Error != nil {
		_, requestID := withAudit(ctx)
		slog.Warn("Connector failure audit unavailable", "request_id", requestID)
	}
}

func (s *Store) auditedCall(ctx context.Context, cred credential, tool string, run func(*gorm.DB) (any, error)) (any, error) {
	ctx, _ = withAudit(ctx)
	var result any
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		result, err = run(tx)
		return err
	})
	if err != nil {
		s.failedCall(ctx, cred, tool)
		return nil, err
	}
	return result, nil
}
