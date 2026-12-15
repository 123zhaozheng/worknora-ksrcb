package bankconnector

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A connection is one application credential that covers several libraries.
// It holds only the shared address and token. Every library is a child grant
// (personal or published) that keeps the per-library checks of the single
// grants: each tool call is executed through the child, never the connection.
type connection struct {
	ID                                string
	TenantID                          uint64
	UserID, AppName, Tools, TokenHash string
	ExpiresAt                         time.Time
	RevokedAt                         *time.Time
}

func (connection) TableName() string { return "bank_connector_connections" }

const maxConnectionLibraries = 50

// Library is one library a connection may cover.
type Library struct {
	KBID     string `json:"kb_id"`
	Title    string `json:"title"`
	Kind     string `json:"kind"` // personal | published
	ReadOnly bool   `json:"read_only,omitempty"`
}

// ConnectionReceipt describes a connection (or an older single-library grant,
// marked legacy) without any credential material.
type ConnectionReceipt struct {
	ID        string     `json:"id"`
	AppName   string     `json:"app_name"`
	Tools     []string   `json:"tools"`
	Libraries []Library  `json:"libraries"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Legacy    bool       `json:"legacy,omitempty"`
}

// childToken derives a library's own credential from the connection token, so
// a child grant can be proven with the same checks as a standalone grant while
// only the connection token is ever shown.
func childToken(secret, id string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("bank-connector-child\x00" + id))
	return "bkc_" + hex.EncodeToString(m.Sum(nil))
}

func toolKind(tool string) string {
	if slices.Contains(publishedTools, tool) {
		return "published"
	}
	if slices.Contains(catalog, tool) {
		return "personal"
	}
	return ""
}

func split(tools []string, kind string) []string {
	out := []string{}
	for _, t := range tools {
		if toolKind(t) == kind {
			out = append(out, t)
		}
	}
	return out
}

func (s *Store) libraries(ctx context.Context, o owner) ([]Library, error) {
	own := []Library{}
	if err := personalLibraries(s.db.WithContext(ctx), o).
		Select("b.id AS kb_id, b.name AS title, 'personal' AS kind, (" + sharedPersonalSQL + ") AS read_only").
		Order("b.name").Scan(&own).Error; err != nil {
		return nil, err
	}
	shared, err := s.sharedLibraries(ctx, o)
	if err != nil {
		return nil, err
	}
	return append(own, shared...), nil
}

func (s *Store) connect(ctx context.Context, o owner, name string, kbs, names []string) (ConnectionReceipt, string, error) {
	if !bounded(name, 40) || len(kbs) == 0 || len(kbs) > maxConnectionLibraries {
		return ConnectionReceipt{}, "", invalid
	}
	seen := map[string]bool{}
	for _, kb := range kbs {
		if !canonical(kb) || seen[kb] {
			return ConnectionReceipt{}, "", invalid
		}
		seen[kb] = true
	}
	all := slices.Concat(catalog, publishedTools)
	joined, err := normalize(names, all)
	if err != nil {
		return ConnectionReceipt{}, "", err
	}
	tools := splitTools(joined)
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return ConnectionReceipt{}, "", err
	}
	token := "bkg_" + hex.EncodeToString(secret[:])
	now := time.Now().UTC()
	c := connection{ID: uuid.NewString(), TenantID: o.tenant, UserID: o.user, AppName: name, Tools: joined, TokenHash: hash(token), ExpiresAt: now.Add(7 * 24 * time.Hour)}
	receipt := ConnectionReceipt{ID: c.ID, AppName: name, Tools: tools, ExpiresAt: c.ExpiresAt}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, ok := bankspace.WebActor(ctx)
		if !ok || a.UserID != o.user || a.TenantID != o.tenant {
			return denied
		}
		var userID string
		if err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND tenant_id=?", o.user, o.tenant).Row().Scan(&userID); err != nil {
			return err
		}
		var active, legacy int64
		if err := tx.Model(&connection{}).Where("tenant_id=? AND user_id=? AND revoked_at IS NULL AND expires_at>?", o.tenant, o.user, now).Count(&active).Error; err != nil {
			return err
		}
		if err := tx.Model(&grant{}).Where("tenant_id=? AND user_id=? AND connection_id IS NULL AND revoked_at IS NULL AND expires_at>?", o.tenant, o.user, now).Count(&legacy).Error; err != nil {
			return err
		}
		if active+legacy >= 100 {
			return invalid
		}
		if err := tx.Create(&c).Error; err != nil {
			return err
		}
		writable := false
		for _, kb := range kbs {
			kind, title := "", ""
			ok, err := permitted(tx, o, kb)
			if err != nil {
				return err
			}
			if ok {
				kind = "personal"
				if err := personal(tx, o, kb).Select("b.name").Row().Scan(&title); err != nil {
					return err
				}
			} else {
				ok, err := s.shared(tx, o, kb)
				if err != nil {
					return err
				}
				if !ok {
					return denied
				}
				kind = "published"
				if err := tx.Table("knowledge_bases").Select("name").Where("id=?", kb).Row().Scan(&title); err != nil {
					return err
				}
			}
			own := split(tools, kind)
			readOnly := false
			if kind == "personal" {
				readOnly, err = personalReadOnly(tx, kb)
				if err != nil {
					return err
				}
				if readOnly {
					own = slices.DeleteFunc(own, writesDraft)
				} else {
					writable = true
				}
			}
			if kind == "personal" && !slices.Contains(own, "list_knowledge_bases") {
				own = append([]string{"list_knowledge_bases"}, own...)
			}
			if len(own) == 0 || (kind == "personal" && len(own) == 1) {
				// The chosen tools give this library nothing to read.
				return invalid
			}
			ownJoined, err := normalize(own, catalogFor(kind))
			if err != nil {
				return err
			}
			id := uuid.NewString()
			parent := c.ID
			g := grant{ScopeKind: kind, ID: id, TenantID: o.tenant, UserID: o.user, KBID: kb, AppName: name, Tools: ownJoined,
				TokenHash: hash(childToken(token, id)), ExpiresAt: c.ExpiresAt, ConnectionID: &parent}
			if err := tx.Create(&g).Error; err != nil {
				return err
			}
			receipt.Libraries = append(receipt.Libraries, Library{KBID: kb, Title: title, Kind: kind, ReadOnly: readOnly})
		}
		if slices.ContainsFunc(tools, writesDraft) && !writable {
			return denied
		}
		return event(tx, c.ID, "issue")
	})
	if err != nil {
		return ConnectionReceipt{}, "", err
	}
	return receipt, token, nil
}

func catalogFor(kind string) []string {
	if kind == "published" {
		return publishedTools
	}
	return catalog
}

func splitTools(joined string) []string {
	if joined == "" {
		return []string{}
	}
	out := []string{}
	start := 0
	for i := 0; i <= len(joined); i++ {
		if i == len(joined) || joined[i] == ',' {
			out = append(out, joined[start:i])
			start = i + 1
		}
	}
	return out
}

// connections lists the owner's connections and older single-library grants.
func (s *Store) connections(ctx context.Context, o owner) ([]ConnectionReceipt, error) {
	db := s.db.WithContext(ctx)
	var rows []connection
	if err := db.Where("tenant_id=? AND user_id=?", o.tenant, o.user).Order("CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END, expires_at DESC").Limit(200).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ConnectionReceipt, 0, len(rows))
	index := map[string]int{}
	ids := make([]string, 0, len(rows))
	for i, c := range rows {
		out = append(out, ConnectionReceipt{ID: c.ID, AppName: c.AppName, Tools: splitTools(c.Tools), Libraries: []Library{}, ExpiresAt: c.ExpiresAt, RevokedAt: c.RevokedAt})
		index[c.ID] = i
		ids = append(ids, c.ID)
	}
	if len(ids) > 0 {
		var kids []struct {
			ConnectionID, KBID, ScopeKind, Name string
			ReadOnly                            bool
		}
		if err := db.Table("bank_connector_grants g").Joins("LEFT JOIN knowledge_bases b ON b.id=g.kb_id").
			Where("g.connection_id IN ?", ids).Select("g.connection_id, g.kb_id, g.scope_kind, COALESCE(b.name,'') AS name, (g.scope_kind='personal' AND (" + sharedPersonalSQL + ")) AS read_only").
			Order("g.kb_id").Scan(&kids).Error; err != nil {
			return nil, err
		}
		for _, k := range kids {
			if i, ok := index[k.ConnectionID]; ok {
				out[i].Libraries = append(out[i].Libraries, Library{KBID: k.KBID, Title: k.Name, Kind: k.ScopeKind, ReadOnly: k.ReadOnly})
			}
		}
	}
	legacy, err := s.list(ctx, o)
	if err != nil {
		return nil, err
	}
	for _, g := range legacy {
		kind := g.ScopeKind
		if kind == "" {
			kind = "personal"
		}
		var lib Library
		if err := db.Table("knowledge_bases b").Where("b.id=?", g.KBID).
			Select("b.name AS title, (" + sharedPersonalSQL + ") AS read_only").Scan(&lib).Error; err != nil {
			return nil, err
		}
		lib.KBID, lib.Kind = g.KBID, kind
		lib.ReadOnly = kind == "personal" && lib.ReadOnly
		out = append(out, ConnectionReceipt{ID: g.ID, AppName: g.AppName, Tools: g.Tools, Libraries: []Library{lib}, ExpiresAt: g.ExpiresAt, RevokedAt: g.RevokedAt, Legacy: true})
	}
	return out, nil
}

// disconnect revokes a connection with all its libraries, or an older grant.
func (s *Store) disconnect(ctx context.Context, o owner, id string) error {
	done := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		x := tx.Model(&connection{}).Where("id=? AND tenant_id=? AND user_id=? AND revoked_at IS NULL", id, o.tenant, o.user).Update("revoked_at", now)
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return nil
		}
		done = true
		if err := tx.Model(&grant{}).Where("connection_id=? AND revoked_at IS NULL", id).Update("revoked_at", now).Error; err != nil {
			return err
		}
		return event(tx, id, "revoke")
	})
	if err != nil || done {
		return err
	}
	return s.revoke(ctx, o, id)
}

type member struct {
	g    grant
	cred credential
}

// proveConnection checks the connection token and returns its live libraries.
func (s *Store) proveConnection(db *gorm.DB, c credential, secret string, lock bool) (connection, []member, error) {
	var conn connection
	query := db.Where("id=? AND token_hash=? AND revoked_at IS NULL AND expires_at>?", c.id, c.digest, time.Now().UTC())
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Take(&conn).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return conn, nil, denied
	}
	if err != nil {
		return conn, nil, err
	}
	var kids []grant
	if err := db.Where("connection_id=? AND revoked_at IS NULL AND expires_at>?", conn.ID, time.Now().UTC()).Order("kb_id").Find(&kids).Error; err != nil {
		return conn, nil, err
	}
	out := make([]member, 0, len(kids))
	for _, g := range kids {
		digest := hash(childToken(secret, g.ID))
		if !hmac.Equal([]byte(digest), []byte(g.TokenHash)) || g.TenantID != conn.TenantID || g.UserID != conn.UserID || g.AppName != conn.AppName {
			return conn, nil, denied
		}
		out = append(out, member{g, credential{g.ID, digest}})
	}
	if len(out) == 0 {
		return conn, nil, denied
	}
	return conn, out, nil
}

type perLibrary struct {
	KBID string `json:"kb_id"`
	Data any    `json:"data"`
}

// callConnection routes one tool call to the connection's libraries. A call
// naming kb_id goes to that library only; listing and searching without kb_id
// cover every library of the matching kind; reading tries each until one owns
// the document. Libraries whose access has since been withdrawn are skipped.
func (s *Store) callConnection(ctx context.Context, b binding, tool string, a args) (any, error) {
	return s.auditedCall(ctx, b.credential, tool, func(tx *gorm.DB) (any, error) {
		return s.routeConnection(tx, b, tool, a)
	})
}

func (s *Store) routeConnection(tx *gorm.DB, b binding, tool string, a args) (any, error) {
	conn, kids, err := s.proveConnection(tx, b.credential, b.secret, true)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(splitTools(conn.Tools), tool) && tool != "list_knowledge_bases" {
		return nil, denied
	}
	if a.KB != "" && !canonical(a.KB) {
		return nil, invalid
	}
	kind := toolKind(tool)
	if kind == "" {
		return nil, denied
	}
	targets := []member{}
	for _, k := range kids {
		if (tool == "list_knowledge_bases" || k.g.ScopeKind == kind) && (a.KB == "" || k.g.KBID == a.KB) {
			targets = append(targets, k)
		}
	}
	if len(targets) == 0 {
		return nil, denied
	}
	switch tool {
	case "list_knowledge_bases":
		return s.connectionLibraries(tx, targets)
	case "add_document", "update_document", "delete_document":
		target := targets[0]
		if len(targets) > 1 {
			if tool == "add_document" || !a.validDraftRef() {
				return nil, invalid
			}
			var witness draftWitness
			err := tx.Table("bank_connector_drafts d").Select("d.grant_id").
				Joins("JOIN bank_connector_grants g ON g.id=d.grant_id").
				Where("d.document_id=? AND d.revision=? AND g.connection_id=?", a.ID, a.Revision, conn.ID).
				Scan(&witness).Error
			if err != nil {
				return nil, err
			}
			index := slices.IndexFunc(targets, func(child member) bool { return child.g.ID == witness.GrantID })
			if index < 0 {
				return nil, denied
			}
			target = targets[index]
		}
		out, err := s.callGrant(tx, target.cred, tool, a)
		if err != nil {
			return nil, err
		}
		return perLibrary{target.g.KBID, out}, nil
	case "read_document", "read_published_excerpt":
		for _, t := range targets {
			out, err := s.callGrant(tx, t.cred, tool, a)
			if err == nil {
				return perLibrary{t.g.KBID, out}, nil
			}
			if !errors.Is(err, denied) {
				return nil, err
			}
		}
		return nil, denied
	default:
		results := []perLibrary{}
		for _, t := range targets {
			out, err := s.callGrant(tx, t.cred, tool, a)
			if errors.Is(err, denied) {
				continue
			}
			if err != nil {
				return nil, err
			}
			results = append(results, perLibrary{t.g.KBID, out})
		}
		if len(results) == 0 {
			return nil, denied
		}
		return results, nil
	}
}

func (s *Store) connectionLibraries(tx *gorm.DB, kids []member) (any, error) {
	out := []Library{}
	for _, k := range kids {
		got, err := s.callGrant(tx, k.cred, "list_knowledge_bases", args{})
		if errors.Is(err, denied) {
			continue
		}
		if err != nil {
			return nil, err
		}
		lib, ok := got.(Library)
		if !ok || lib.KBID != k.g.KBID || lib.Kind != k.g.ScopeKind {
			return nil, denied
		}
		out = append(out, lib)
	}
	if len(out) == 0 {
		return nil, denied
	}
	return out, nil
}
