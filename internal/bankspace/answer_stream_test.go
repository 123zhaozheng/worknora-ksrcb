package bankspace

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnswerStreamStopsOnRevocationAuditOrDisconnect(t *testing.T) {
	for _, failure := range []string{"replaced", "audit", "canceled"} {
		t.Run(failure, func(t *testing.T) {
			f, actor, executor, _ := newAgentAnswerTest(t)
			ctx := retrievalWebContext(t, actor, actor.TenantID)
			question := sampleAgentQuestion("interrupted-" + failure)
			segments := 0
			_, err := executor.run(ctx, actor, question, func(event AnswerEvent) error {
				if event.Kind == AgentDeliveryFinal {
					t.Error("unexpected completed answer")
				}
				if event.Kind != AgentDeliverySegment {
					return nil
				}
				segments++
				switch failure {
				case "replaced":
					return f.db.Exec("UPDATE chunks SET content_revision=content_revision+1").Error
				case "audit":
					return f.db.Exec(`CREATE TRIGGER refuse_segment BEFORE INSERT ON bank_agent_deliveries WHEN NEW.kind='segment' BEGIN SELECT RAISE(ABORT,'audit'); END`).Error
				default:
					return context.Canceled
				}
			})
			require.Error(t, err)
			require.Equal(t, 1, segments)
			row, err := AgentRequestStatus(f.db, actor, question.RequestID)
			require.NoError(t, err)
			require.NotEqual(t, AgentRequestCompleted, row.State)
			history, err := f.svc.answerHistory(ctx, actor, "")
			require.NoError(t, err)
			require.Empty(t, history)
			require.Empty(t, executor.memory.history(ctx, f.svc, actor, "personal", question.SessionID))
		})
	}
}
