package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	glog "gorm.io/gorm/logger"
)

// SetBankIngestionDB and SetBankIngestionControl are installed by the DI
// decorator before any requests or queue workers use the service. The bank
// writer is not part of the general KnowledgeService interface.
func (s *knowledgeService) SetBankIngestionDB(db *gorm.DB) { s.bankIngestionDB = db }

func (s *knowledgeService) SetBankIngestionControl(fn func(context.Context, uint64, string) (bool, error)) {
	s.bankIngestionControl = fn
}

func isBankText(k *types.Knowledge) bool {
	return k != nil && k.Channel == bankpublication.NativeChannel
}

func (s *knowledgeService) requireOrdinaryIngestion(ctx context.Context, kbID, channel string) error {
	// The protected ingestion channel is reserved even on ordinary libraries.
	if channel == bankpublication.NativeChannel {
		return werrors.NewForbiddenError("reserved publication channel")
	}
	if s.bankIngestionDB == nil && s.bankIngestionControl == nil {
		return nil // original unit harnesses/explicit upstream-only process
	}
	if s.bankIngestionDB == nil || s.bankIngestionControl == nil {
		return werrors.NewServiceUnavailableError("cannot verify publication admission")
	}
	var row struct{ TenantID uint64 }
	err := s.bankIngestionDB.Session(&gorm.Session{Context: ctx, Logger: glog.Discard}).
		Table("knowledge_bases").Select("tenant_id").Where("id = ? AND deleted_at IS NULL", kbID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // let the existing scoped native operation report not found
	}
	if err != nil || row.TenantID == 0 {
		return werrors.NewServiceUnavailableError("cannot verify publication admission")
	}
	marked, err := s.bankIngestionControl(ctx, row.TenantID, kbID)
	if err != nil {
		return werrors.NewServiceUnavailableError("cannot verify publication admission")
	}
	if marked {
		// No raw filename, URL, content, tenant, or workflow state is logged.
		return werrors.NewForbiddenError("controlled libraries require publication review")
	}
	return nil
}

// DispatchBankPublication prepares the native authoritative row inside the
// workflow's authorized transaction, then submits the existing manual worker
// with a stable queue ID. If enqueue fails or its reply is lost, a reviewer
// can retry the same already-approved version without another native insert.
func (s *knowledgeService) DispatchBankPublication(ctx context.Context, store bankpublication.Store,
	scope bankpublication.Scope, record string, number int64,
) error {
	if s.bankIngestionDB == nil || s.bankIngestionControl == nil || s.task == nil ||
		store.DB != s.bankIngestionDB {
		return bankpublication.ErrDenied
	}
	var payload types.ManualProcessPayload
	err := store.WithApprovedText(ctx, scope, record, number, func(tx *gorm.DB, approved bankpublication.ApprovedText) error {
		v := approved.Version()
		var kb types.KnowledgeBase
		if err := tx.Where("id = ? AND tenant_id = ?", v.KBID, v.TenantID).Take(&kb).Error; err != nil {
			return err
		}
		if kb.Type != types.KnowledgeBaseTypeDocument || access.RequireKBWrite(ctx, &kb) != nil {
			return bankpublication.ErrDenied
		}
		now := time.Now()
		k := types.Knowledge{
			ID: v.NativeID, TenantID: v.TenantID, KnowledgeBaseID: v.KBID,
			Type: types.KnowledgeTypeManual, Channel: bankpublication.NativeChannel,
			Title: v.Title, Source: types.KnowledgeTypeManual, FileType: types.KnowledgeTypeManual,
			// No source file exists. No duplicated text in ordinary manual metadata
			// and no synthetic download path. The worker loads the approved text
			// itself from the authoritative bank publication version.
			ParseStatus: types.ParseStatusPending, EnableStatus: "disabled",
			EmbeddingModelID: kb.EmbeddingModelID, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&k).Error; err != nil {
			return err
		}
		var bound types.Knowledge
		if err := tx.Where("id = ? AND tenant_id = ? AND knowledge_base_id = ? AND type = ? AND channel = ?",
			v.NativeID, v.TenantID, v.KBID, types.KnowledgeTypeManual, bankpublication.NativeChannel).Take(&bound).Error; err != nil {
			return err
		}
		switch bound.ParseStatus {
		case types.ParseStatusCompleted:
			return nil
		case types.ParseStatusPending, types.ParseStatusProcessing, types.ParseStatusFailed:
		default:
			return bankpublication.ErrConflict
		}
		payload.TenantID, payload.KnowledgeID, payload.KnowledgeBaseID = v.TenantID, v.NativeID, v.KBID
		return nil
	})
	if err != nil || payload.KnowledgeID == "" {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	task := asynq.NewTask(types.TypeManualProcess, raw, asynq.Queue(types.QueueDefault),
		asynq.MaxRetry(3), asynq.Timeout(30*time.Minute), asynq.TaskID("bank-publication-"+payload.KnowledgeID))
	_, err = s.task.Enqueue(task)
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	return err
}
