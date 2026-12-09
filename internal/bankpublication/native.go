package bankpublication

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// ApprovedText is issued only in WithApprovedText after authorization and
// locking the exact durable approved version. The opaque zero value is not a
// valid existing version. Adapters must stage writes using the supplied tx.
type ApprovedText struct{ version Version }

func (a ApprovedText) Version() Version { return a.version }

func (s Store) WithApprovedText(ctx context.Context, sc Scope, record string, number int64, stage func(*gorm.DB, ApprovedText) error) error {
	if s.DB == nil || s.Authorize == nil || stage == nil {
		return ErrDenied
	}
	if !validScope(sc) || !validUUID(record) || number <= 0 {
		return ErrInvalid
	}
	return quiet(ctx, s.DB).Transaction(func(tx *gorm.DB) error {
		if err := s.Authorize(ctx, tx, sc, ReviewPermission); err != nil {
			return err
		}
		head, err := lookupRecord(tx, sc, record)
		if err != nil {
			return err
		}
		v, err := lookupVersion(tx, sc, record, number)
		if err != nil {
			return err
		}
		if _, err := mutationPermission(v, sc.ActorID, Approve); err != nil {
			return ErrMissing
		}
		if err := requireReviewHandoff(tx, sc, record, number); err != nil {
			return err
		}
		if number != head.LatestVersion || v.Status != Indexing || (v.ExpiresAt != nil && !s.now().Before(*v.ExpiresAt)) {
			return ErrConflict
		}
		return stage(tx, ApprovedText{version: v})
	})
}

// IndexableText is a background execution check, not an access grant. It is
// used only by the native worker for its already-admitted exact row; queued
// tasks carry identifiers, never a string that can replace the approved text.
func IndexableText(ctx context.Context, db *gorm.DB, tenant uint64, kb, nativeID string) (string, bool, error) {
	if db == nil || tenant == 0 || !validUUID(kb) || !validUUID(nativeID) {
		return "", false, ErrInvalid
	}
	var v struct{ Content string }
	err := quiet(ctx, db).Table(versionTable+" v").Select("v.content").
		Joins("JOIN "+recordTable+" r ON r.tenant_id = v.tenant_id AND r.kb_id = v.kb_id AND r.record_id = v.record_id AND r.latest_version = v.number").
		Where("v.tenant_id = ? AND v.kb_id = ? AND v.native_id = ? AND v.status = ?", tenant, kb, nativeID, Indexing).
		Where("(v.expires_at IS NULL OR v.expires_at > ?)", time.Now().UTC()).
		Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	return v.Content, err == nil, err
}
