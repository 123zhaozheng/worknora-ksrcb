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

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var denied = errors.New("connector not available")
var invalid = errors.New("invalid connector request")
var publishedTools = []string{"list_published_documents", "search_published", "read_published_excerpt"}
var catalog = []string{"list_knowledge_bases", "list_documents", "grep_chunks", "read_document", "add_document", "update_document", "delete_document"}

type Store struct {
	db        *gorm.DB
	space     *bankspace.Service
	chunks    interfaces.ChunkService
	tenants   interfaces.TenantService
	v2Enabled bool
}

func New(db *gorm.DB) *Store {
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	return &Store{db: db, space: bankspace.New(db, bankspace.Options{})}
}

// NewWithTools wires the v2 bank-space tool runtime. Until space, tenant
// and chunk services are supplied, management and MCP endpoints retain
// their legacy behavior and refuse to issue or serve v2 connections.
func NewWithTools(db *gorm.DB, space *bankspace.Service, chunks interfaces.ChunkService, tenants interfaces.TenantService) *Store {
	if db != nil {
		db = db.Session(&gorm.Session{Logger: logger.Discard})
	}
	store := &Store{db: db, space: space, chunks: chunks, tenants: tenants}
	if store.space == nil && db != nil {
		store.space = bankspace.New(db, bankspace.Options{})
	}
	store.v2Enabled = db != nil && space != nil && chunks != nil && tenants != nil
	return store
}

func (s *Store) v2Wired() bool {
	return s != nil && s.v2Enabled && s.db != nil && s.space != nil && s.chunks != nil && s.tenants != nil
}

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

func writesDraft(tool string) bool {
	switch tool {
	case "add_document", "update_document", "delete_document":
		return true
	}
	return false
}

const sharedPersonalSQL = `EXISTS (SELECT 1 FROM bank_kb_grants grants WHERE grants.kb_id=b.id)
	OR EXISTS (SELECT 1 FROM kb_shares share
		JOIN organizations org ON org.id=share.organization_id AND org.deleted_at IS NULL
		JOIN organization_tenant_members member ON member.organization_id=share.organization_id
			AND member.tenant_id=share.source_tenant_id
		WHERE share.knowledge_base_id=b.id AND share.deleted_at IS NULL)`

func personalReadOnly(tx *gorm.DB, kb string) (bool, error) {
	var shared bool
	err := tx.Table("knowledge_bases b").Where("b.id=?", kb).Select(sharedPersonalSQL).Row().Scan(&shared)
	return shared, err
}

func personal(tx *gorm.DB, o owner, kb string) *gorm.DB {
	return personalLibraries(tx, o).Where("b.id=?", kb)
}

func activeMember(tx *gorm.DB, employee owner) *gorm.DB {
	return tx.Table("users u").
		Joins("JOIN tenants t ON t.id=u.tenant_id AND t.status='active' AND t.deleted_at IS NULL").
		Joins("JOIN tenant_members m ON m.tenant_id=u.tenant_id AND m.user_id=u.id AND m.status='active' AND m.deleted_at IS NULL").
		Where("u.id=? AND u.tenant_id=? AND u.is_active=TRUE AND u.deleted_at IS NULL", employee.user, employee.tenant)
}

func employeeRole(tx *gorm.DB, employee owner) (types.TenantRole, error) {
	var row struct {
		Role types.TenantRole
	}
	err := activeMember(tx, employee).Select("m.role").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", denied
	}
	if err != nil {
		return "", err
	}
	if !row.Role.IsValid() {
		return "", denied
	}
	return row.Role, nil
}

// personalLibraries lists every library the owner may delegate as a personal library.
func personalLibraries(tx *gorm.DB, o owner) *gorm.DB {
	return activeMember(tx, o).
		Joins("JOIN knowledge_bases b ON b.tenant_id=u.tenant_id AND b.creator_id=u.id").
		Where("m.role IN ('owner','admin','contributor') AND b.deleted_at IS NULL AND b.is_temporary=FALSE AND b.type='document'")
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
			a, ok := bankspace.WebActor(ctx)
			if !ok || a.UserID != o.user || a.TenantID != o.tenant {
				return denied
			}
			allowed, err = s.shared(tx, o, kb)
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
		if slices.ContainsFunc(names, writesDraft) {
			shared, err := personalReadOnly(tx, kb)
			if err != nil {
				return err
			}
			if shared {
				return denied
			}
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

func (s *Store) prove(tx *gorm.DB, c credential, tool string, lock bool) (grant, error) {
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
	if g.ConnectionID != nil {
		var parent connection
		err := tx.Where("id=? AND tenant_id=? AND user_id=? AND revoked_at IS NULL AND expires_at>?",
			*g.ConnectionID, g.TenantID, g.UserID, time.Now().UTC()).Take(&parent).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return g, denied
		}
		if err != nil {
			return g, err
		}
		if tool != "" && tool != "list_knowledge_bases" && !slices.Contains(splitTools(parent.Tools), tool) {
			return g, denied
		}
	}
	return s.authorize(tx, g, tool)
}

func (s *Store) authorize(tx *gorm.DB, g grant, tool string) (grant, error) {
	if g.ScopeKind == "published" {
		listing := g.ConnectionID != nil && tool == "list_knowledge_bases"
		if tool != "" && !listing && (!slices.Contains(publishedTools, tool) || !slices.Contains(splitTools(g.Tools), tool)) {
			return g, denied
		}
		allowed, err := s.shared(tx, owner{g.TenantID, g.UserID}, g.KBID)
		if err != nil {
			return g, err
		}
		if !allowed {
			return g, denied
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
	if writesDraft(tool) || (tool == "" && slices.ContainsFunc(splitTools(g.Tools), writesDraft)) {
		shared, err := personalReadOnly(tx, g.KBID)
		if err != nil {
			return g, err
		}
		if shared {
			if writesDraft(tool) {
				return g, denied
			}
			g.Tools = strings.Join(slices.DeleteFunc(splitTools(g.Tools), writesDraft), ",")
		}
	}
	return g, nil
}

// shared reports whether a library outside the owner's tenant is readable
// (bank space level >= read) by the owner right now: the rebased "published"
// scope. Only ordinary document libraries qualify.
func (s *Store) shared(tx *gorm.DB, o owner, kb string) (bool, error) {
	var row struct {
		TenantID uint64
		Type     string
	}
	r := tx.Table("knowledge_bases").Select("tenant_id, type").Where("id=? AND deleted_at IS NULL AND is_temporary=?", kb, false).Limit(1).Scan(&row)
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected != 1 || row.TenantID == o.tenant || row.Type != "document" {
		return false, nil
	}
	var home int64
	if err := activeMember(tx, o).Count(&home).Error; err != nil {
		return false, err
	}
	if home != 1 {
		return false, nil
	}
	a, err := s.space.EffectiveDB(tx, o.user, kb)
	if err != nil {
		return false, err
	}
	return a.Level.AtLeast(bankspace.LevelRead), nil
}

// sharedLibraries lists the libraries the owner may offer as "published".
func (s *Store) sharedLibraries(ctx context.Context, o owner) ([]Library, error) {
	var home int64
	if err := activeMember(s.db.WithContext(ctx), o).Count(&home).Error; err != nil {
		return nil, err
	}
	if home != 1 {
		return []Library{}, nil
	}
	rows, err := s.space.ForeignLibraries(ctx, o.user, bankspace.LevelRead)
	if err != nil {
		return nil, err
	}
	out := []Library{}
	for _, x := range rows {
		if x.KB.Type == "document" && !x.KB.IsTemporary && x.KB.TenantID != o.tenant {
			out = append(out, Library{KBID: x.KB.ID, Title: x.KB.Name, Kind: "published"})
		}
	}
	return out, nil
}
