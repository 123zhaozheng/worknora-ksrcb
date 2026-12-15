package bankspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newAgentEventDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "agent-events.sqlite")+
		"?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = sqlDB.Close() })
	for _, ddl := range []string{
		"CREATE TABLE bank_connector_connections(id VARCHAR(36) PRIMARY KEY)",
		"CREATE TABLE bank_connector_grants(id VARCHAR(36) PRIMARY KEY)",
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}
	raw, err := os.ReadFile("../../migrations/sqlite/000070_bank_agent_tools.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(raw)).Error)
	return db
}

func TestAgentRequestIdempotencyAndLifecycle(t *testing.T) {
	db := newAgentEventDB(t)
	actor := Actor{TenantID: 7, UserID: uuid.NewString()}
	other := Actor{TenantID: 7, UserID: uuid.NewString()}
	requestID := "req-" + uuid.NewString()

	var first AgentRequest
	var claimed bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		first, claimed, err = ClaimAgentRequest(tx, actor, requestID)
		return err
	})
	require.NoError(t, err)
	require.True(t, claimed)
	require.Equal(t, AgentRequestRunning, first.State)

	var second AgentRequest
	var again bool
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		second, again, err = ClaimAgentRequest(tx, actor, requestID)
		return err
	})
	require.NoError(t, err)
	require.False(t, again)
	require.Equal(t, first.State, second.State)
	require.True(t, first.CreatedAt.Equal(second.CreatedAt))

	var otherClaimed bool
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		_, otherClaimed, err = ClaimAgentRequest(tx, other, requestID)
		return err
	})
	require.NoError(t, err)
	require.True(t, otherClaimed, "request ids are scoped to their actor")

	result := []byte(`{"id":"answer-1"}`)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return FinishAgentRequest(tx, actor, requestID, AgentRequestCompleted, result)
	}))
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return FinishAgentRequest(tx, actor, requestID, AgentRequestCompleted, result)
	}))
	err = db.Transaction(func(tx *gorm.DB) error {
		return FinishAgentRequest(tx, actor, requestID, AgentRequestFailed, nil)
	})
	require.ErrorIs(t, err, ErrConflict)

	var stored AgentRequest
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		stored, err = AgentRequestStatus(tx, actor, requestID)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, AgentRequestCompleted, stored.State)
	require.JSONEq(t, string(result), string(stored.Result))

	err = db.Transaction(func(tx *gorm.DB) error {
		return FinishAgentRequest(tx, actor, requestID, AgentRequestCompleted, nil)
	})
	require.ErrorIs(t, err, ErrInvalid)

	err = db.Transaction(func(tx *gorm.DB) error {
		_, err := RecordAgentToolAttempt(tx, actor, AgentToolAttempt{
			RequestID: requestID,
			Tool:      "list_knowledge_bases",
			Status:    "ok",
		})
		return err
	})
	require.ErrorIs(t, err, ErrConflict, "a closed request rejects new attempts")
}

func TestAgentRequestConcurrentClaim(t *testing.T) {
	db := newAgentEventDB(t)
	actor := Actor{TenantID: 9, UserID: uuid.NewString()}
	requestID := "concurrent-" + uuid.NewString()

	const workers = 4
	claimed := make(chan bool, workers)
	errs := make(chan error, workers)
	var group sync.WaitGroup
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			var won bool
			err := db.Transaction(func(tx *gorm.DB) error {
				var err error
				_, won, err = ClaimAgentRequest(tx, actor, requestID)
				return err
			})
			if err != nil {
				errs <- err
				return
			}
			claimed <- won
		}()
	}
	group.Wait()
	close(claimed)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	winners := 0
	for won := range claimed {
		if won {
			winners++
		}
	}
	require.Equal(t, 1, winners)
}

func TestAgentAttemptsAndDeliveriesKeepOrder(t *testing.T) {
	db := newAgentEventDB(t)
	actor := Actor{TenantID: 11, UserID: uuid.NewString()}
	requestID := "order-" + uuid.NewString()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, _, err := ClaimAgentRequest(tx, actor, requestID)
		return err
	}))

	var attempts []AgentToolAttempt
	var deliveries []AgentDelivery
	err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := AppendAgentDelivery(tx, actor, AgentDelivery{
			RequestID: requestID,
			Kind:      AgentDeliveryProgress,
			Payload:   json.RawMessage(`{"stage":"listing"}`),
		}); err != nil {
			return err
		}
		if _, err := RecordAgentToolAttempt(tx, actor, AgentToolAttempt{
			RequestID: requestID,
			Tool:      "list_knowledge_bases",
			Status:    "ok",
			Detail:    json.RawMessage(`{"items":2}`),
		}); err != nil {
			return err
		}
		if _, err := AppendAgentDelivery(tx, actor, AgentDelivery{
			RequestID: requestID,
			Kind:      AgentDeliverySegment,
			Content:   "第一段",
			Payload:   json.RawMessage(`{"citations":[0]}`),
		}); err != nil {
			return err
		}
		if _, err := RecordAgentToolAttempt(tx, actor, AgentToolAttempt{
			RequestID: requestID,
			Tool:      "search_knowledge",
			KBID:      "kb-1",
			Mode:      "hybrid",
			Status:    "ok",
		}); err != nil {
			return err
		}
		if _, err := AppendAgentDelivery(tx, actor, AgentDelivery{
			RequestID: requestID,
			Kind:      AgentDeliveryFinal,
			Payload:   json.RawMessage(`{"outcome":"answer"}`),
		}); err != nil {
			return err
		}
		var err error
		attempts, err = AgentToolAttempts(tx, actor, requestID)
		if err != nil {
			return err
		}
		deliveries, err = AgentDeliveries(tx, actor, requestID)
		return err
	})
	require.NoError(t, err)
	require.Len(t, attempts, 2)
	require.Equal(t, []int{1, 2}, []int{attempts[0].Seq, attempts[1].Seq})
	require.Equal(t, "search_knowledge", attempts[1].Tool)
	require.JSONEq(t, `{"items":2}`, string(attempts[0].Detail))
	require.Len(t, deliveries, 3)
	require.Equal(t, []int{1, 2, 3}, []int{deliveries[0].Seq, deliveries[1].Seq, deliveries[2].Seq})
	require.Equal(t, []string{AgentDeliveryProgress, AgentDeliverySegment, AgentDeliveryFinal},
		[]string{deliveries[0].Kind, deliveries[1].Kind, deliveries[2].Kind})
	require.Equal(t, "第一段", deliveries[1].Content)

	const workers = 4
	seqs := make(chan int, workers)
	errs := make(chan error, workers)
	var group sync.WaitGroup
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			var seq int
			err := db.Transaction(func(tx *gorm.DB) error {
				appended, err := AppendAgentDelivery(tx, actor, AgentDelivery{
					RequestID: requestID,
					Kind:      AgentDeliverySegment,
					Content:   "并行段",
				})
				if err != nil {
					return err
				}
				seq = appended.Seq
				return nil
			})
			if err != nil {
				errs <- err
				return
			}
			seqs <- seq
		}()
	}
	group.Wait()
	close(seqs)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	got := make([]int, 0, workers)
	for seq := range seqs {
		got = append(got, seq)
	}
	require.ElementsMatch(t, []int{4, 5, 6, 7}, got)
}

func TestAgentDeliveryAuditFailureRollsBack(t *testing.T) {
	db := newAgentEventDB(t)
	actor := Actor{TenantID: 13, UserID: uuid.NewString()}
	requestID := "failure-" + uuid.NewString()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, _, err := ClaimAgentRequest(tx, actor, requestID)
		return err
	}))
	require.NoError(t, db.Exec(`CREATE TRIGGER fail_agent_delivery
		BEFORE INSERT ON bank_agent_deliveries
		BEGIN SELECT RAISE(ABORT, 'audit unavailable'); END;`).Error)

	err := db.Transaction(func(tx *gorm.DB) error {
		_, err := AppendAgentDelivery(tx, actor, AgentDelivery{
			RequestID: requestID,
			Kind:      AgentDeliverySegment,
			Content:   "不应交付",
		})
		return err
	})
	require.Error(t, err)
	var count int64
	require.NoError(t, db.Table("bank_agent_deliveries").Count(&count).Error)
	require.Zero(t, count)
	var state string
	require.NoError(t, db.Table("bank_agent_requests").Select("state").
		Where("tenant_id = ? AND user_id = ? AND request_id = ?", actor.TenantID, actor.UserID, requestID).
		Row().Scan(&state))
	require.Equal(t, AgentRequestRunning, state)
}

func TestSearchExcerptWindowIsFixedAcrossTurns(t *testing.T) {
	db := newAgentEventDB(t)
	service := New(db, Options{})
	actor := Actor{TenantID: 3, UserID: uuid.NewString()}
	kbID := uuid.NewString()
	documentID := uuid.NewString()
	chunkID := uuid.NewString()
	otherChunkID := uuid.NewString()
	originalChunk := "起点" + strings.Repeat("甲", 10) + strings.Repeat("乙", 220) + strings.Repeat("丙", 270)
	runes := []rune(originalChunk)

	var first SearchExcerptWindow
	var firstText string
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		first, firstText, err = service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, chunkID, 2, originalChunk, 10, 500,
		)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, chunkID, first.ChunkID)
	require.Equal(t, 10, first.Start)
	require.Equal(t, 210, first.End, "window is capped at 200 code points")
	require.Equal(t, string(runes[10:210]), firstText)
	sum := sha256.Sum256([]byte(firstText))
	require.Equal(t, hex.EncodeToString(sum[:]), first.SHA256)

	var second SearchExcerptWindow
	var secondText string
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		second, secondText, err = service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, chunkID, 2, originalChunk, 300, 50,
		)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, firstText, secondText)

	// A second chunk for the same document revision cannot expand or replace
	// the frozen window.
	otherChunk := "另一块" + strings.Repeat("丁", 80)
	err = db.Transaction(func(tx *gorm.DB) error {
		_, _, err := service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, otherChunkID, 2, otherChunk, 0, 100,
		)
		return err
	})
	require.ErrorIs(t, err, ErrConflict)
	var locked SearchExcerptWindow
	var lockedFound bool
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		locked, lockedFound, err = SearchExcerptWindowFor(tx, actor, kbID, documentID, 2)
		return err
	})
	require.NoError(t, err)
	require.True(t, lockedFound)
	require.Equal(t, chunkID, locked.ChunkID)
	require.Equal(t, first, locked)

	var nextRevision SearchExcerptWindow
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		nextRevision, _, err = service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, otherChunkID, 3, otherChunk, 5, 50,
		)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, otherChunkID, nextRevision.ChunkID)
	require.Equal(t, 5, nextRevision.Start)
	require.Equal(t, 55, nextRevision.End)

	changed := []rune(originalChunk)
	changed[25] = '改'
	err = db.Transaction(func(tx *gorm.DB) error {
		_, _, err := service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, chunkID, 2, string(changed), 300, 50,
		)
		return err
	})
	require.ErrorIs(t, err, ErrConflict)

	var stored SearchExcerptWindow
	var found bool
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		stored, found, err = SearchExcerptWindowFor(tx, actor, kbID, documentID, 2)
		return err
	})
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, first, stored)
	text, ok := stored.Text(originalChunk)
	require.True(t, ok)
	require.Equal(t, firstText, text)

	var other SearchExcerptWindow
	err = db.Transaction(func(tx *gorm.DB) error {
		var err error
		other, _, err = service.FixSearchExcerptWindow(
			tx,
			Actor{TenantID: actor.TenantID, UserID: uuid.NewString()},
			kbID,
			documentID,
			otherChunkID,
			2,
			otherChunk,
			20,
			20,
		)
		return err
	})
	require.NoError(t, err)
	require.Equal(t, otherChunkID, other.ChunkID)
	require.Equal(t, 20, other.Start)
	require.Equal(t, 40, other.End)
	require.NotEqual(t, first.SHA256, other.SHA256)

	err = db.Transaction(func(tx *gorm.DB) error {
		_, _, err := service.FixSearchExcerptWindow(
			tx, actor, kbID, documentID, chunkID, 2, originalChunk, len(runes), 10,
		)
		return err
	})
	require.ErrorIs(t, err, ErrInvalid)
}

func TestAgentToolsMigrationRollbackRequiresNoDurableState(t *testing.T) {
	db := newAgentEventDB(t)
	actor := Actor{TenantID: 5, UserID: uuid.NewString()}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, _, err := ClaimAgentRequest(tx, actor, "rollback-guard")
		return err
	}))
	down, err := os.ReadFile("../../migrations/sqlite/000070_bank_agent_tools.down.sql")
	require.NoError(t, err)
	require.Error(t, db.Exec(string(down)).Error)
	var count int64
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'bank_agent_requests'").Scan(&count).Error)
	require.EqualValues(t, 1, count)

	fresh := newAgentEventDB(t)
	require.NoError(t, fresh.Exec(string(down)).Error)
	require.NoError(t, fresh.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'bank_agent_requests'").Scan(&count).Error)
	require.Zero(t, count)
}
