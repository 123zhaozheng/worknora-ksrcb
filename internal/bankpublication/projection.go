package bankpublication

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

type ActiveVersion struct {
	RecordID               string
	NativeID               string
	FolderPath             string
	Version                int64
	EffectiveAt, ExpiresAt *time.Time
}

// ActiveVersions is a scoped native-verified allow-list keyed by native
// knowledge ID, not workflow record ID. Callers still authorize access per
// document/version and must independently check each consumed safe chunk.
func ActiveVersions(ctx context.Context, db *gorm.DB, tenant uint64, kb string) (map[string]ActiveVersion, error) {
	return activeVersions(ctx, db, tenant, kb, "", time.Now().UTC())
}

// ActiveVersionFor uses the same eligibility predicate, for read/cite recheck.
func ActiveVersionFor(ctx context.Context, db *gorm.DB, tenant uint64, kb, nativeID string) (ActiveVersion, bool, error) {
	if !validUUID(nativeID) {
		return ActiveVersion{}, false, ErrInvalid
	}
	rows, err := activeVersions(ctx, db, tenant, kb, nativeID, time.Now().UTC())
	row, ok := rows[nativeID]
	return row, ok, err
}

const nativePredicate = `
	k.tenant_id = v.tenant_id AND k.knowledge_base_id = v.kb_id AND k.id = v.native_id
	AND k.deleted_at IS NULL AND k.type = 'manual' AND k.source = 'manual'
	AND k.channel = ? AND k.parse_status = 'completed' AND k.enable_status = 'enabled'
	AND EXISTS (
		SELECT 1 FROM chunks c
		WHERE c.tenant_id = k.tenant_id AND c.knowledge_base_id = k.knowledge_base_id AND c.knowledge_id = k.id
		AND c.deleted_at IS NULL AND c.is_enabled = TRUE AND c.index_status = 'ready' AND c.chunk_type = 'text'
	)
`

func activeVersions(ctx context.Context, db *gorm.DB, tenant uint64, kb, id string, now time.Time) (map[string]ActiveVersion, error) {
	if db == nil || tenant == 0 || !validUUID(kb) {
		return nil, ErrInvalid
	}
	var rows []ActiveVersion
	q := quiet(ctx, db).Table(recordTable+" r").
		Select("v.record_id, v.native_id, v.number AS version, v.effective_at, v.expires_at, k.folder_path").
		Joins("JOIN "+versionTable+" v ON v.tenant_id = r.tenant_id AND v.kb_id = r.kb_id AND v.record_id = r.record_id AND v.number = r.active_version").
		Joins("JOIN knowledges k ON "+nativePredicate, NativeChannel).
		Where("r.tenant_id = ? AND r.kb_id = ? AND v.status = ?", tenant, kb, Published).
		Where("(v.effective_at IS NULL OR v.effective_at <= ?) AND (v.expires_at IS NULL OR v.expires_at > ?)", now, now)
	if id != "" {
		q = q.Where("v.native_id = ?", id)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]ActiveVersion, len(rows))
	for _, row := range rows {
		out[row.NativeID] = row
	}
	return out, nil
}

func nativeReady(ctx context.Context, tx *gorm.DB, sc Scope, id string) (bool, error) {
	var found struct{ ID string }
	err := quiet(ctx, tx).Table(versionTable+" v").Select("k.id").
		Joins("JOIN knowledges k ON "+nativePredicate, NativeChannel).
		Where("v.tenant_id = ? AND v.kb_id = ? AND v.native_id = ?", sc.TenantID, sc.KBID, id).
		Take(&found).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}
