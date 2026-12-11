// Package bankconnector issues independent, bounded application credentials for
// one explicitly selected ordinary personal library. An application never
// becomes a web employee. Governed department libraries require another policy.
package bankconnector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var denied = errors.New("connector not available")
var invalid = errors.New("invalid connector request")
var publishedTools = []string{"list_published_documents", "search_published", "read_published_excerpt"}
var catalog = []string{"list_knowledge_bases", "list_documents", "grep_chunks", "read_document", "add_document", "update_document", "delete_document"}

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db.Session(&gorm.Session{Logger: logger.Discard})} }

type grant struct {
	ScopeKind                               string
	ID                                      string
	TenantID                                uint64
	UserID, KBID, AppName, Tools, TokenHash string
	ExpiresAt                               time.Time
	RevokedAt                               *time.Time
	// Set for a library that belongs to a multi-library connection.
	ConnectionID *string
}

func (grant) TableName() string { return "bank_connector_grants" }

type Receipt struct {
	ScopeKind string     `json:"scope_kind"`
	ID        string     `json:"id"`
	KBID      string     `json:"kb_id"`
	AppName   string     `json:"app_name"`
	Tools     []string   `json:"tools"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

func (g grant) receipt() Receipt {
	return Receipt{g.ScopeKind, g.ID, g.KBID, g.AppName, strings.Split(g.Tools, ","), g.ExpiresAt, g.RevokedAt}
}

type owner struct {
	tenant uint64
	user   string
}

func canonical(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s && id != uuid.Nil
}
func bounded(s string, n int) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && strings.IndexFunc(s, unicode.IsControl) == -1
}
func normalize(names, available []string) (string, error) {
	if len(names) == 0 || len(names) > len(available) {
		return "", invalid
	}
	out := make([]string, 0, len(names))
	for _, n := range available {
		if slices.Contains(names, n) {
			out = append(out, n)
		}
	}
	if len(out) != len(names) {
		return "", invalid
	}
	return strings.Join(out, ","), nil
}
func hash(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }
func event(tx *gorm.DB, id, action string) error {
	return tx.Table("bank_connector_events").Create(map[string]any{"id": uuid.NewString(), "grant_id": id, "action": action, "occurred_at": time.Now().UTC()}).Error
}

// Visibility is determined by live storage, not submitted department or user.
// Even an administrator cannot delegate a coworker's documents. Unknown or
// inactive statuses fail closed; governed marks are global by authoritative KB ID.
func personal(tx *gorm.DB, o owner, kb string) *gorm.DB {
	return personalLibraries(tx, o).Where("b.id=?", kb)
}

// personalLibraries lists every library the owner may delegate as a personal library.
func personalLibraries(tx *gorm.DB, o owner) *gorm.DB {
	return tx.Table("knowledge_bases b").
		Joins("JOIN users u ON u.id=b.creator_id AND u.tenant_id=b.tenant_id AND u.is_active=TRUE AND u.deleted_at IS NULL").
		Joins("JOIN tenants t ON t.id=b.tenant_id AND t.status='active' AND t.deleted_at IS NULL").
		Joins("JOIN tenant_members m ON m.tenant_id=b.tenant_id AND m.user_id=u.id AND m.status='active' AND m.deleted_at IS NULL AND m.role IN ('owner','admin','contributor')").
		Where("b.tenant_id=? AND b.creator_id=? AND b.deleted_at IS NULL AND b.is_temporary=FALSE AND b.type='document'", o.tenant, o.user).
		Where("NOT EXISTS (SELECT 1 FROM bank_access_libraries g WHERE g.kb_id=b.id)")
}
func permitted(tx *gorm.DB, o owner, kb string) (bool, error) {
	var n int64
	err := personal(tx, o, kb).Count(&n).Error
	return n == 1, err
}
func (s *Store) issue(ctx context.Context, o owner, kb, name string, names []string) (Receipt, string, error) {
	return s.issueScoped(ctx, o, kb, name, names, "personal")
}
func (s *Store) issueScoped(ctx context.Context, o owner, kb, name string, names []string, kind string) (Receipt, string, error) {
	if kind == "" {
		kind = "personal"
	}
	available := catalog
	switch kind {
	case "personal":
	case "published":
		available = publishedTools
	default:
		return Receipt{}, "", invalid
	}

	if !canonical(kb) || !bounded(name, 40) {
		return Receipt{}, "", invalid
	}
	tools, err := normalize(names, available)
	if err != nil {
		return Receipt{}, "", err
	}
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return Receipt{}, "", err
	}
	token := "bkg_" + hex.EncodeToString(secret[:])
	g := grant{ScopeKind: kind, ID: uuid.NewString(), TenantID: o.tenant, UserID: o.user, KBID: kb, AppName: name, Tools: tools, TokenHash: hash(token), ExpiresAt: time.Now().UTC().Add(7 * 24 * time.Hour)}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var allowed bool
		var err error
		if kind == "published" {
			a, ok := bankaccess.ActorFromContext(ctx)
			if !ok || a.UserID != o.user || a.TenantID != o.tenant {
				return denied
			}
			candidates, e := bankaccess.New(tx).ConnectorCandidates(ctx, kb)
			if e != nil {
				return e
			}
			allowed = len(candidates) == 1 && candidates[0].KBID == kb
		} else {
			allowed, err = permitted(tx, o, kb)
		}
		if err != nil {
			return err
		}
		if !allowed {
			return denied
		}
		// Serialize issuance for this owner so all live grants remain visible in the management list.
		var userID string
		if err = tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND tenant_id=?", o.user, o.tenant).Row().Scan(&userID); err != nil {
			return err
		}
		var active int64
		if err = tx.Model(&grant{}).Where("tenant_id=? AND user_id=? AND revoked_at IS NULL AND expires_at>?", o.tenant, o.user, time.Now().UTC()).Count(&active).Error; err != nil {
			return err
		}
		if active >= 100 {
			return invalid
		}
		if err = tx.Create(&g).Error; err != nil {
			return err
		}
		if kind == "published" {
			if err = tx.Table("bank_connector_reader_bindings").Create(map[string]any{"grant_id": g.ID, "kb_id": kb, "user_id": o.user}).Error; err != nil {
				return err
			}
		}
		return event(tx, g.ID, "issue")
	})
	if err != nil {
		return Receipt{}, "", err
	}
	return g.receipt(), token, nil
}
func (s *Store) list(ctx context.Context, o owner) ([]Receipt, error) {
	var rows []grant
	err := s.db.WithContext(ctx).Where("tenant_id=? AND user_id=? AND connection_id IS NULL", o.tenant, o.user).Order("CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END, expires_at DESC").Limit(200).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Receipt, 0, len(rows))
	for _, g := range rows {
		out = append(out, g.receipt())
	}
	return out, nil
}
func (s *Store) revoke(ctx context.Context, o owner, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		x := tx.Model(&grant{}).Where("id=? AND tenant_id=? AND user_id=? AND revoked_at IS NULL AND connection_id IS NULL", id, o.tenant, o.user).Update("revoked_at", time.Now().UTC())
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return denied
		}
		return event(tx, id, "revoke")
	})
}

type credential struct{ id, digest string }

func prove(tx *gorm.DB, c credential, tool string, lock bool) (grant, error) {
	var g grant
	q := tx.Where("id=? AND token_hash=? AND revoked_at IS NULL AND expires_at>?", c.id, c.digest, time.Now().UTC())
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Take(&g).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return g, denied
		}
		return g, err
	}
	if g.ScopeKind == "published" {
		if _, e := bankaccess.AuthenticatePublishedApp(tx.Statement.Context, tx, c.id, c.digest, tool); e != nil {
			if errors.Is(e, bankaccess.ErrDenied) {
				return g, denied
			}
			return g, e
		}
		return g, nil
	}
	if g.ScopeKind != "personal" {
		return g, denied
	}
	if tool != "" && (!slices.Contains(catalog, tool) || !slices.Contains(strings.Split(g.Tools, ","), tool)) {
		return g, denied
	}
	allowed, err := permitted(tx, owner{g.TenantID, g.UserID}, g.KBID)
	if err != nil {
		return g, err
	}
	if !allowed {
		return g, denied
	}
	return g, nil
}
