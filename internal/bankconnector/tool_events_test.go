package bankconnector

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestConnectorToolEventsAreIdempotentAndAudited(t *testing.T) {
	for _, tc := range []struct {
		name string
		pg   bool
	}{
		{name: "SQLite", pg: false},
		{name: "PostgreSQL", pg: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, o, kb, _ := fixture(t, tc.pg)
			applyBankAgentToolsMigration(t, s)
			expires := time.Now().UTC().Add(time.Hour)
			parentID := uuid.NewString()
			conn := connection{
				ID:        parentID,
				TenantID:  o.tenant,
				UserID:    o.user,
				AppName:   "v2-events",
				Tools:     "legacy-tools",
				TokenHash: hash("conn-" + uuid.NewString()),
				ExpiresAt: expires,
			}
			require.NoError(t, s.db.Create(&conn).Error)
			child := grant{
				ScopeKind:    "personal",
				ID:           uuid.NewString(),
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				AppName:      conn.AppName,
				Tools:        "legacy-tools",
				TokenHash:    hash("child-" + uuid.NewString()),
				ExpiresAt:    expires,
				ConnectionID: &parentID,
			}
			require.NoError(t, s.db.Create(&child).Error)
			require.NoError(t, MarkConnectionV2(s.db, conn.ID))
			require.NoError(t, SaveGrantPolicy(s.db, child.ID, GrantPolicy{
				KBID:        kb,
				Actions:     []string{"search_knowledge", "read_document"},
				Modes:       []string{"hybrid"},
				AllowRerank: true,
			}))

			ctx, requestID := withAudit(context.Background())
			firstID := "00000000-0000-4000-8000-000000000001"
			secondID := "00000000-0000-4000-8000-000000000002"
			failureID := "00000000-0000-4000-8000-000000000003"
			first := ConnectorToolEvent{
				ID:           firstID,
				ConnectionID: conn.ID,
				GrantID:      child.ID,
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				Action:       "search_knowledge",
				Mode:         "hybrid",
				Outcome:      ToolOutcomeOK,
				Detail:       json.RawMessage(`{"returned":2}`),
			}
			var stored ConnectorToolEvent
			err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var err error
				stored, err = RecordConnectorToolEvent(tx, first)
				return err
			})
			require.NoError(t, err)
			require.Equal(t, requestID, stored.RequestID)
			require.False(t, stored.OccurredAt.IsZero())

			second := ConnectorToolEvent{
				ID:           secondID,
				ConnectionID: conn.ID,
				GrantID:      child.ID,
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				Action:       "search_knowledge",
				Mode:         "hybrid",
				Outcome:      ToolOutcomeOK,
			}
			for range 2 {
				err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					return RecordConnectorToolSuccess(tx, second)
				})
				require.NoError(t, err)
			}
			failure := ConnectorToolEvent{
				ID:           failureID,
				ConnectionID: conn.ID,
				GrantID:      child.ID,
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				Action:       "read_document",
				Outcome:      ToolOutcomeResourceUnavailable,
			}
			for range 2 {
				err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					return RecordConnectorToolFailure(tx, failure)
				})
				require.NoError(t, err)
			}

			events, err := ConnectorToolEvents(s.db, requestID)
			require.NoError(t, err)
			require.Len(t, events, 3)
			require.Equal(t, []string{firstID, secondID, failureID},
				[]string{events[0].ID, events[1].ID, events[2].ID})
			require.JSONEq(t, `{"returned":2}`, string(events[0].Detail))
			require.Equal(t, ToolOutcomeResourceUnavailable, events[2].Outcome)

			var actions []string
			require.NoError(t, s.db.Table("bank_connector_events").
				Where("grant_id = ?", child.ID).Pluck("action", &actions).Error)
			require.ElementsMatch(t, []string{"search_knowledge", "failed:read_document"}, actions)

			conflict := second
			conflict.Outcome = ToolOutcomeEmpty
			err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				_, err := RecordConnectorToolEvent(tx, conflict)
				return err
			})
			require.ErrorIs(t, err, invalid)

			for _, bad := range []ConnectorToolEvent{
				{
					ConnectionID: conn.ID, TenantID: o.tenant, UserID: o.user,
					Action: "search_knowledge", Outcome: ToolOutcomeOK, Mode: "fulltext",
				},
				{
					ConnectionID: conn.ID, TenantID: o.tenant, UserID: o.user,
					Action: "search_knowledge", Outcome: ToolOutcomeOK, Detail: json.RawMessage(`not-json`),
				},
				{
					ConnectionID: "not-a-uuid", TenantID: o.tenant, UserID: o.user,
					Action: "search_knowledge", Outcome: ToolOutcomeOK,
				},
				{
					ConnectionID: conn.ID, TenantID: o.tenant, UserID: o.user,
					Action: "Search Knowledge", Outcome: ToolOutcomeOK,
				},
			} {
				err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					_, err := RecordConnectorToolEvent(tx, bad)
					return err
				})
				require.ErrorIs(t, err, invalid)
			}

			// If the shared bank audit cannot be written, the detailed event
			// inserted earlier in the same transaction must roll back too.
			require.NoError(t, s.db.Exec("DROP TABLE bank_connector_events").Error)
			fourth := ConnectorToolEvent{
				ID:           "00000000-0000-4000-8000-000000000004",
				ConnectionID: conn.ID,
				GrantID:      child.ID,
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         kb,
				Action:       "read_document",
				Outcome:      ToolOutcomeOK,
			}
			err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				return RecordConnectorToolSuccess(tx, fourth)
			})
			require.Error(t, err)
			events, err = ConnectorToolEvents(s.db, requestID)
			require.NoError(t, err)
			require.Len(t, events, 3)
		})
	}
}
