package bankpublication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	glog "gorm.io/gorm/logger"
)

const (
	recordTable   = "bank_publication_records"
	versionTable  = "bank_publication_versions"
	requestTable  = "bank_publication_requests"
	eventTable    = "bank_publication_events"
	NativeChannel = "bank_publication"
	maxQueueRows  = 100
)

// AuthorizeMutation must recheck the current authenticated user's bank policy
// and native permission using the given transaction (not a transport flag).
type AuthorizeMutation func(context.Context, *gorm.DB, Scope, Permission) error

type Store struct {
	DB            *gorm.DB
	Authorize     AuthorizeMutation
	CheckReviewer func(context.Context, *gorm.DB, Scope, string) error
	Now           func() time.Time
}

type recordRow struct {
	TenantID                     uint64
	KBID, RecordID, AuthorID     string
	LatestVersion, ActiveVersion int64
}

type requestRow struct {
	TenantID                                          uint64
	KBID, AuthorID, RequestKey, Fingerprint, RecordID string
	Number                                            int64
}

type eventRow struct {
	TenantID         uint64
	KBID, RecordID   string
	Number, Revision int64
	ActorID, Action  string
	OccurredAt       time.Time
}

var errRequestWon = errors.New("publication request recorded by concurrent transaction")

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func quiet(ctx context.Context, db *gorm.DB) *gorm.DB {
	// Do not log expanded SQL containing bounded but private submitted text.
	return db.Session(&gorm.Session{Context: ctx, Logger: glog.Discard})
}

func scoped(db *gorm.DB, table string, tenant uint64, kb string) *gorm.DB {
	return db.Table(table).Where("tenant_id = ? AND kb_id = ?", tenant, kb)
}

func locked(db *gorm.DB) *gorm.DB {
	return db.Clauses(clause.Locking{Strength: "UPDATE"})
}

func lookupRecord(db *gorm.DB, s Scope, record string) (row recordRow, err error) {
	err = locked(scoped(db, recordTable, s.TenantID, s.KBID)).Where("record_id = ?", record).Take(&row).Error
	return row, missing(err)
}

func lookupVersion(db *gorm.DB, s Scope, record string, n int64) (row Version, err error) {
	err = scoped(db, versionTable, s.TenantID, s.KBID).Where("record_id = ? AND number = ?", record, n).Take(&row).Error
	return row, missing(err)
}

func missing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrMissing
	}
	return err
}

func requireOne(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func event(tx *gorm.DB, sc Scope, v Version, action string, now time.Time) error {
	return tx.Table(eventTable).Create(&eventRow{
		TenantID: sc.TenantID, KBID: sc.KBID, RecordID: v.RecordID, Number: v.Number,
		Revision: v.Revision, ActorID: sc.ActorID, Action: action, OccurredAt: now,
	}).Error
}

// Create commits the first author-only version (or a replacement version) and
// a durable idempotency receipt in the same transaction.
func (s Store) Create(ctx context.Context, sc Scope, key string, input DraftInput) (Version, bool, error) {
	return s.create(ctx, sc, key, input, textOrigin{Kind: sourceManual})
}

// CreateFile uses the same mutation transaction and independent reviewer as
// manual drafts. Only ValidateTextFile can yield an admissible TextFile.
func (s Store) CreateFile(ctx context.Context, sc Scope, key string, metadata DraftInput, file TextFile) (Version, bool, error) {
	if metadata.Content != "" || file.content == "" ||
		(file.origin.Kind != sourceTXT && file.origin.Kind != sourceMarkdown) ||
		file.origin.Name == "" || len(file.origin.Digest) != 64 {
		return Version{}, false, ErrInvalid
	}
	metadata.Content = file.content
	return s.create(ctx, sc, key, metadata, file.origin)
}

func (s Store) create(ctx context.Context, sc Scope, key string, input DraftInput, origin textOrigin) (Version, bool, error) {
	if s.DB == nil || s.Authorize == nil {
		return Version{}, false, ErrDenied
	}
	if !validUUID(key) {
		return Version{}, false, ErrInvalid
	}
	// Normalize and hash independently of wall time so authorized identical
	// retries still find the original receipt after natural expiry.
	in, err := normalizeDraft(sc, input, time.Time{})
	if err != nil {
		return Version{}, false, err
	}
	// Native title/file_name fields are 255 characters; allow a .md suffix.
	if utf8.RuneCountInString(in.Title) > 250 {
		return Version{}, false, ErrInvalid
	}
	// Preserve the deployed manual request hash for existing receipts.
	raw, err := json.Marshal(in)
	if err != nil {
		return Version{}, false, ErrInvalid
	}
	h := sha256.New()
	if origin.Kind != sourceManual {
		provenance, err := json.Marshal(origin)
		if err != nil {
			return Version{}, false, ErrInvalid
		}
		// The tagged, delimited identity includes exact raw bytes (via the
		// digest) and filename even when two files normalize to equal text.
		h.Write([]byte("bank-upload-v1\x00"))
		h.Write(provenance)
		h.Write([]byte{0})
	}
	h.Write(raw)
	sum := h.Sum(nil)
	hash := hex.EncodeToString(sum)

	var out Version
	var created bool
	run := func() error {
		out, created = Version{}, false
		return quiet(ctx, s.DB).Transaction(func(tx *gorm.DB) error {
			if err := s.Authorize(ctx, tx, sc, AuthorPermission); err != nil {
				return err
			}
			var req requestRow
			err := scoped(tx, requestTable, sc.TenantID, sc.KBID).Where("author_id = ? AND request_key = ?", sc.ActorID, key).Take(&req).Error
			switch {
			case err == nil:
				if req.Fingerprint != hash {
					return ErrConflict
				}
				out, err = lookupVersion(tx, sc, req.RecordID, req.Number)
				if err == nil && out.AuthorID != sc.ActorID {
					return ErrDenied
				}
				return err
			case !errors.Is(err, gorm.ErrRecordNotFound):
				return err
			}

			if s.CheckReviewer != nil {
				if err := s.CheckReviewer(ctx, tx, sc, in.ReviewerID); err != nil {
					return err
				}
			}
			now := s.now()
			if in.ExpiresAt != nil && !now.Before(*in.ExpiresAt) {
				return ErrInvalid
			}
			id := in.RecordID
			if id == "" {
				id = uuid.NewString()
			}
			out = Version{
				TenantID: sc.TenantID, KBID: sc.KBID, RecordID: id, Number: 1, NativeID: uuid.NewString(),
				AuthorID: sc.ActorID, ReviewerID: in.ReviewerID, Title: in.Title, Content: in.Content,
				SourceKind: origin.Kind, SourceName: origin.Name, SourceSHA256: origin.Digest,
				Status: Draft, Revision: 1, EffectiveAt: in.EffectiveAt, ExpiresAt: in.ExpiresAt,
			}
			if in.RecordID == "" {
				if err := tx.Table(recordTable).Create(&recordRow{
					TenantID: sc.TenantID, KBID: sc.KBID, RecordID: id, AuthorID: sc.ActorID, LatestVersion: 1,
				}).Error; err != nil {
					return err
				}
			} else {
				head, err := lookupRecord(tx, sc, id)
				if err != nil {
					return err
				}
				if head.AuthorID != sc.ActorID {
					return ErrMissing
				}
				tail, err := lookupVersion(tx, sc, id, head.LatestVersion)
				if err != nil {
					return err
				}
				switch tail.Status {
				case Returned:
					// A changed resubmission is a new immutable revision.
					if err := supersede(tx, sc, tail, now); err != nil {
						return err
					}
				case Withdrawn, Published:
				default:
					return ErrConflict
				}
				if head.LatestVersion == math.MaxInt64 {
					return ErrConflict
				}
				out.Number = head.LatestVersion + 1
				if err := requireOne(scoped(tx, recordTable, sc.TenantID, sc.KBID).Where(
					"record_id = ? AND latest_version = ?", id, head.LatestVersion).Update("latest_version", out.Number)); err != nil {
					return err
				}
			}
			if err := tx.Table(versionTable).Create(&out).Error; err != nil {
				return err
			}
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Table(requestTable).Create(&requestRow{
				TenantID: sc.TenantID, KBID: sc.KBID, AuthorID: sc.ActorID, RequestKey: key,
				Fingerprint: hash, RecordID: id, Number: out.Number,
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return errRequestWon
			}
			created = true
			return event(tx, sc, out, "create", now)
		})
	}
	err = run()
	if errors.Is(err, errRequestWon) {
		err = run()
	}
	if err != nil {
		return Version{}, false, err
	}
	return out, created, nil
}

func updateTransition(tx *gorm.DB, sc Scope, before, after Version) error {
	return requireOne(scoped(tx, versionTable, sc.TenantID, sc.KBID).Where(
		"record_id = ? AND number = ? AND revision = ? AND status = ?",
		before.RecordID, before.Number, before.Revision, before.Status,
	).Updates(map[string]any{"status": after.Status, "reason": after.Reason, "revision": after.Revision}))
}

func supersede(tx *gorm.DB, sc Scope, before Version, now time.Time) error {
	after := before
	after.Status, after.Revision = Superseded, before.Revision+1
	if err := updateTransition(tx, sc, before, after); err != nil {
		return err
	}
	return event(tx, sc, after, "supersede", now)
}

// Review visibility is granted by the successful submission of this exact
// version, not by the assignee field or a later change in its status. In
// particular a withdrawn version might have been a discarded private draft.
const reviewVisibility = `
	v.reviewer_id = ? AND v.author_id <> ? AND v.status IN ?
	AND EXISTS (
		SELECT 1 FROM bank_publication_events e
		WHERE e.tenant_id = v.tenant_id AND e.kb_id = v.kb_id AND e.record_id = v.record_id
		  AND e.number = v.number AND e.action = ? AND e.actor_id = v.author_id
		  AND e.revision <= v.revision
	)
`

func reviewerVisibilityArgs(sc Scope) []any {
	// Do not treat unrecognized or future workflow states as reviewer-visible.
	return []any{sc.ActorID, sc.ActorID, []Status{Submitted, Returned, Indexing, Published, Superseded, Withdrawn}, Submit}
}

func scopedVersions(db *gorm.DB, sc Scope) *gorm.DB {
	return db.Table(versionTable+" v").Where("v.tenant_id = ? AND v.kb_id = ?", sc.TenantID, sc.KBID)
}

func requireReviewHandoff(tx *gorm.DB, sc Scope, id string, number int64) error {
	var row struct{ Number int64 }
	return missing(scopedVersions(tx, sc).Select("v.number").
		Where("v.record_id = ? AND v.number = ?", id, number).
		Where(reviewVisibility, reviewerVisibilityArgs(sc)...).Take(&row).Error)
}

// Apply commits only a single scoped audited transition. An approved version
// never replaces the prior active version until its own native index is ready.
func (s Store) Apply(ctx context.Context, sc Scope, id string, n, expected int64, a Action, reason string) (Version, error) {
	if s.DB == nil || s.Authorize == nil {
		return Version{}, ErrDenied
	}
	if !validScope(sc) || !validUUID(id) || n <= 0 || expected <= 0 {
		return Version{}, ErrInvalid
	}
	var out Version
	err := quiet(ctx, s.DB).Transaction(func(tx *gorm.DB) error {
		// Keep lock order policy -> record head -> version, including Create.
		p := AuthorPermission
		switch a {
		case Submit, Withdraw:
		case Approve, Return, Reconcile:
			p = ReviewPermission
		default:
			return ErrInvalid
		}
		if err := s.Authorize(ctx, tx, sc, p); err != nil {
			return err
		}
		head, err := lookupRecord(tx, sc, id)
		if err != nil {
			return err
		}
		cur, err := lookupVersion(tx, sc, id, n)
		if err != nil {
			return err
		}
		if _, err := mutationPermission(cur, sc.ActorID, a); err != nil {
			return ErrMissing // avoid confirming another pair's record
		}
		if p == ReviewPermission {
			if err := requireReviewHandoff(tx, sc, id, n); err != nil {
				return err
			}
		}
		// Do not allow a stale click from an earlier submit cycle to approve
		// the resubmitted version even though the status text is the same.
		if cur.Revision != expected {
			same, changed, err := advance(cur, sc.ActorID, a, reason, s.now(), false)
			if expected < cur.Revision && err == nil && !changed {
				out = same
				return nil
			}
			return ErrConflict
		}
		now := s.now()
		ready := false
		if a == Reconcile && cur.Status == Indexing {
			ready, err = nativeReady(ctx, tx, sc, cur.NativeID)
			if err != nil {
				return err
			}
		}
		next, changed, err := advance(cur, sc.ActorID, a, reason, now, ready)
		if err != nil {
			return err
		}
		if !changed {
			out = next
			return nil
		}
		if a == Submit && s.CheckReviewer != nil {
			if err := s.CheckReviewer(ctx, tx, sc, cur.ReviewerID); err != nil {
				return err
			}
		}
		switch {
		case next.Status == Published:
			if n != head.LatestVersion {
				return ErrConflict
			}
			if head.ActiveVersion != 0 {
				prev, err := lookupVersion(tx, sc, id, head.ActiveVersion)
				if err != nil || prev.Status != Published {
					return ErrConflict
				}
				if err := supersede(tx, sc, prev, now); err != nil {
					return err
				}
			}
			if err := requireOne(scoped(tx, recordTable, sc.TenantID, sc.KBID).
				Where("record_id = ? AND active_version = ?", id, head.ActiveVersion).Update("active_version", n)); err != nil {
				return err
			}
		case next.Status == Withdrawn && n == head.ActiveVersion:
			if err := requireOne(scoped(tx, recordTable, sc.TenantID, sc.KBID).
				Where("record_id = ? AND active_version = ?", id, n).Update("active_version", 0)); err != nil {
				return err
			}
		}
		if err := updateTransition(tx, sc, cur, next); err != nil {
			return err
		}
		if err := event(tx, sc, next, string(a), now); err != nil {
			return err
		}
		out = next
		return nil
	})
	if err != nil {
		return Version{}, err
	}
	return out, nil
}

// List receives only trusted preliminary policy decisions. A native reader
// with neither author nor reviewer grant cannot use this private projection.
func (s Store) List(ctx context.Context, sc Scope, author, review bool) ([]Version, error) {
	if s.DB == nil || !validScope(sc) || (!author && !review) {
		return nil, ErrDenied
	}
	var out []Version
	q := scopedVersions(quiet(ctx, s.DB), sc)
	switch {
	case author && review:
		args := append([]any{sc.ActorID}, reviewerVisibilityArgs(sc)...)
		q = q.Where("(v.author_id = ? OR ("+reviewVisibility+"))", args...)
	case author:
		q = q.Where("v.author_id = ?", sc.ActorID)
	case review:
		q = q.Where(reviewVisibility, reviewerVisibilityArgs(sc)...)
	}
	err := q.Order("v.record_id ASC, v.number DESC").Limit(maxQueueRows).Find(&out).Error
	return out, err
}
