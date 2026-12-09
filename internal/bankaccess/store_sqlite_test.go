//go:build cgo

package bankaccess

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTrainingStore(t *testing.T) (*Service, Policy) {
	t.Helper()
	d, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "controlled-test.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	loadMigration(t, d, "up")
	for _, q := range []string{
		"CREATE TABLE tenant_members (tenant_id BIGINT NOT NULL, user_id VARCHAR(36) NOT NULL, role TEXT, status TEXT, deleted_at DATETIME, PRIMARY KEY (tenant_id,user_id))",
		"CREATE TABLE knowledge_bases (id TEXT PRIMARY KEY,tenant_id BIGINT NOT NULL,name TEXT NOT NULL,deleted_at DATETIME)",
		"INSERT INTO tenant_members VALUES (42,'reader','contributor','active',NULL),(42,'admin','owner','active',NULL),(42,'other','viewer','active',NULL),(2,'reader','contributor','active',NULL)",
		"INSERT INTO knowledge_bases VALUES ('controlled',42,'Synthetic Controlled Library',NULL),('ordinary',42,'Synthetic Ordinary Library',NULL),('outside',2,'Synthetic Outside Library',NULL)",
		"INSERT INTO bank_access_libraries VALUES (42,'controlled'),(2,'outside')",
	} {
		if err := d.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	p := trainingPolicy()
	putTrainingPolicy(t, d, 1, p)
	return New(d), p
}

func loadMigration(t *testing.T, d *gorm.DB, direction string) {
	t.Helper()
	b, e := os.ReadFile("../../migrations/sqlite/000054_bank_access." + direction + ".sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = d.Exec(string(b)).Error; e != nil {
		t.Fatal(e)
	}
}

func putTrainingPolicy(t *testing.T, d *gorm.DB, revision int64, p Policy) {
	t.Helper()
	b, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = d.Exec("INSERT INTO bank_access_policies (tenant_id,revision,policy_json) VALUES (42,?,?) ON CONFLICT(tenant_id) DO UPDATE SET revision=excluded.revision,policy_json=excluded.policy_json",
		revision, string(b)).Error; e != nil {
		t.Fatal(e)
	}
}

func TestLivePolicyStoreRejectsRoleRevocationAndMixedNativeScope(t *testing.T) {
	s, p := openTrainingStore(t)
	ctx := BindInteractiveRequest(authenticated("reader", types.TenantRoleOwner))
	doc := Resource{TenantID: 42, KBID: "controlled", DocID: "doc-a", Version: 6, FolderKnown: true, NativeAllowed: true}
	batch := []Resource{
		doc,
		{TenantID: 42, KBID: "ordinary", NativeAllowed: true},
		{TenantID: 2, KBID: "outside", NativeAllowed: true},
	}
	got, err := s.DecideMany(ctx, batch, ReadDerived)
	if err != nil || len(got) != 3 || !got[0].Controlled || !got[0].Allowed || got[0].Revision != 1 ||
		got[1].Controlled || !got[1].Allowed || !got[2].Controlled || got[2].Allowed {
		t.Fatalf("mixed decisions %+v / %v", got, err)
	}
	if m, e := s.ControlledLibraries(ctx, 42); e != nil || len(m) != 1 || m[0] != "controlled" {
		t.Fatal(m, e)
	}
	profile := p.Members["reader"]
	profile.Active = false
	p.Members["reader"] = profile
	putTrainingPolicy(t, s.db, 2, p)
	if d, e := s.Decide(ctx, doc, ReadDerived); e != nil || d.Allowed || d.Revision != 2 {
		t.Fatalf("same Web session after directory revocation %+v / %v", d, e)
	}
	profile.Active = true
	p.Members["reader"] = profile
	putTrainingPolicy(t, s.db, 3, p)
	if err := s.db.Exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=42 AND user_id='reader'").Error; err != nil {
		t.Fatal(err)
	}
	if d, e := s.Decide(ctx, doc, ReadDerived); e != nil || d.Allowed || d.Reason != "actor_denied" {
		t.Fatalf("directory cannot override native suspension %+v / %v", d, e)
	}
}

func TestTransactionalAuthorReviewUseCurrentNativeRole(t *testing.T) {
	s, _ := openTrainingStore(t)
	ctx := BindInteractiveRequest(authenticated("reader", types.TenantRoleOwner))
	kb := Resource{TenantID: 42, KBID: "controlled", NativeAllowed: true}
	d, e := s.DecideActions(ctx, kb, Author, Review)
	if e != nil || !d[Author].Allowed || d[Review].Allowed || d[Author].Revision != d[Review].Revision {
		t.Fatal(d, e)
	}
	if _, e := s.DecideForWrite(ctx, s.db, kb, Author); !errors.Is(e, ErrUnavailable) {
		t.Fatal("unbound transaction", e)
	}
	e = s.db.Transaction(func(tx *gorm.DB) error {
		d, e := s.DecideForWrite(ctx, tx, kb, Author)
		if e == nil && !d.Allowed {
			t.Fatal(d)
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if err := s.db.Exec("UPDATE tenant_members SET role='viewer' WHERE tenant_id=42 AND user_id='reader'").Error; err != nil {
		t.Fatal(err)
	}
	e = s.db.Transaction(func(tx *gorm.DB) error {
		_, e := s.DecideForWrite(ctx, tx, kb, Author)
		return e
	})
	if !errors.Is(e, ErrDenied) {
		t.Fatal("stale native contributor cannot write", e)
	}
}

func TestUnknownStoreAndUnsafeRollbackCannotMakeControlledOrdinary(t *testing.T) {
	s, _ := openTrainingStore(t)
	ctx := context.Background()
	b, e := os.ReadFile("../../migrations/sqlite/000054_bank_access.down.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e := s.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(b)).Error }); e == nil {
		t.Fatal("rollback could discard control markers")
	}
	if ok, e := s.IsControlled(ctx, 42, "controlled"); !ok || e != nil {
		t.Fatal(ok, e)
	}
	if _, e := New(nil).Decide(ctx, Resource{TenantID: 42, KBID: "controlled", NativeAllowed: true}, Catalog); !errors.Is(e, ErrUnavailable) {
		t.Fatal("unknown storage path did not signal error", e)
	}
	if e := s.db.Exec("UPDATE bank_access_policies SET policy_json='not configured correctly' WHERE tenant_id=42").Error; e != nil {
		t.Fatal(e)
	}
	person := BindInteractiveRequest(authenticated("reader", types.TenantRoleViewer))
	if d, e := s.Decide(person, Resource{TenantID: 42, KBID: "controlled", NativeAllowed: true}, Catalog); e != nil || !d.Controlled || d.Allowed || d.Reason != "policy_unavailable" {
		t.Fatal("malformed controlled policy not closed", d, e)
	}
}
