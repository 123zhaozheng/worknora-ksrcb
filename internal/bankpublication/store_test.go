package bankpublication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	glog "gorm.io/gorm/logger"
)

func lifecycleDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workflow.sqlite")+"?_foreign_keys=on"), &gorm.Config{Logger: glog.Discard})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = pool.Close() })
	for _, sql := range []string{
		"CREATE TABLE knowledges(id VARCHAR(36) PRIMARY KEY, tenant_id BIGINT, knowledge_base_id VARCHAR(36), folder_path TEXT, type TEXT, source TEXT, channel TEXT, parse_status TEXT, enable_status TEXT, deleted_at DATETIME)",
		"CREATE TABLE chunks(id VARCHAR(36) PRIMARY KEY, tenant_id BIGINT, knowledge_base_id VARCHAR(36), knowledge_id VARCHAR(36), deleted_at DATETIME, is_enabled BOOLEAN, index_status TEXT, chunk_type TEXT)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"000055_bank_publication.up.sql", "000056_bank_publication_text_source.up.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "migrations", "sqlite", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(b)).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestStoreApprovalSupersessionAndExpiry(t *testing.T) {
	db := lifecycleDB(t)
	now := time.Now().UTC()
	ctx := context.Background()
	doAuth := func(_ context.Context, _ *gorm.DB, sc Scope, p Permission) error {
		if sc.TenantID != 19 || sc.KBID != library ||
			(p == AuthorPermission && sc.ActorID != author) ||
			(p == ReviewPermission && sc.ActorID != reviewer) {
			return ErrDenied
		}
		return nil
	}
	s := Store{DB: db, Now: func() time.Time { return now }, Authorize: doAuth}
	a := Scope{TenantID: 19, KBID: library, ActorID: author}
	r := Scope{TenantID: 19, KBID: library, ActorID: reviewer}
	create := func(in DraftInput) Version {
		t.Helper()
		k := uuid.NewString()
		row, created, err := s.Create(ctx, a, k, in)
		if err != nil || !created {
			t.Fatalf("create row: %#v %v", row, err)
		}
		replay, created, err := s.Create(ctx, a, k, in)
		if err != nil || created || replay.NativeID != row.NativeID {
			t.Fatalf("replay: %#v %v", replay, err)
		}
		in.Content += " extra"
		if _, _, err := s.Create(ctx, a, k, in); !errors.Is(err, ErrConflict) {
			t.Fatalf("divergent request: %v", err)
		}
		return row
	}
	mutate := func(v Version, sc Scope, op Action, reason string) Version {
		t.Helper()
		out, err := s.Apply(ctx, sc, v.RecordID, v.Number, v.Revision, op, reason)
		if err != nil {
			t.Fatalf("%s version %d (%s): %v", op, v.Number, v.Status, err)
		}
		return out
	}
	installNative := func(v Version, ch string) {
		t.Helper()
		if err := db.Exec("INSERT INTO knowledges VALUES (?, ?, ?, 'approved/folder', 'manual', 'manual', ?, 'completed', 'enabled', NULL)",
			v.NativeID, a.TenantID, library, ch).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO chunks VALUES (?, ?, ?, ?, NULL, TRUE, 'ready', 'text')",
			uuid.NewString(), a.TenantID, library, v.NativeID).Error; err != nil {
			t.Fatal(err)
		}
	}
	checkActive := func(expected ...Version) {
		t.Helper()
		found, err := activeVersions(ctx, db, a.TenantID, library, "", now)
		if err != nil || len(found) != len(expected) {
			t.Fatalf("active: %#v %v", found, err)
		}
		for _, want := range expected {
			row := found[want.NativeID]
			if row.RecordID != want.RecordID || row.Version != want.Number || row.FolderPath != "approved/folder" {
				t.Fatalf("wrong version: %#v", row)
			}
		}
	}

	v := create(DraftInput{Title: "Synthetic policy", Content: "First signed text", ReviewerID: reviewer})
	rows, err := s.List(ctx, r, false, true)
	if err != nil || len(rows) != 0 {
		t.Fatalf("reviewer saw draft: %v, %d", err, len(rows))
	}
	checkActive()
	submitted := mutate(v, a, Submit, "")
	rows, err = s.List(ctx, r, false, true)
	if err != nil || len(rows) != 1 || rows[0].Content != v.Content {
		t.Fatalf("assigned reviewer did not see submitted: %v, %d", err, len(rows))
	}
	crossTenant := r
	crossTenant.TenantID++
	foreignRows, err := s.List(ctx, crossTenant, true, true)
	if err != nil || len(foreignRows) != 0 {
		t.Fatalf("review queue crossed tenant boundary: %v, %d", err, len(foreignRows))
	}
	returned := mutate(submitted, r, Return, "correct the scope")
	submittedAgain := mutate(returned, a, Submit, "")
	if _, err := s.Apply(ctx, r, v.RecordID, v.Number, submitted.Revision, Approve, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale review accepted: %v", err)
	}
	approved := mutate(submittedAgain, r, Approve, "")
	if _, err := s.Apply(ctx, r, v.RecordID, v.Number, approved.Revision, Reconcile, ""); !errors.Is(err, ErrPending) {
		t.Fatalf("unindexed version became active: %v", err)
	}
	installNative(v, "web")
	if _, err := s.Apply(ctx, r, v.RecordID, v.Number, approved.Revision, Reconcile, ""); !errors.Is(err, ErrPending) {
		t.Fatalf("unbound native row accepted: %v", err)
	}
	if err := db.Exec("UPDATE knowledges SET channel=? WHERE id=?", NativeChannel, v.NativeID).Error; err != nil {
		t.Fatal(err)
	}
	v = mutate(approved, r, Reconcile, "")
	checkActive(v)
	if _, ok, err := ActiveVersionFor(ctx, db, 20, library, v.NativeID); err != nil || ok {
		t.Fatalf("tenant projection: %v %v", ok, err)
	}
	if exact, ok, err := ActiveVersionFor(ctx, db, a.TenantID, library, v.NativeID); err != nil || !ok || exact.Version != v.Number {
		t.Fatalf("single version projection: %#v %v %v", exact, ok, err)
	}

	effective := now.Add(time.Hour)
	expiry := effective.Add(time.Hour)
	next := create(DraftInput{RecordID: v.RecordID, Title: "Synthetic update", Content: "Second signed text", ReviewerID: reviewer, EffectiveAt: &effective, ExpiresAt: &expiry})
	if next.RecordID != v.RecordID || next.Number != 2 || next.NativeID == v.NativeID {
		t.Fatalf("version identity: %#v", next)
	}
	next = mutate(mutate(next, a, Submit, ""), r, Approve, "")
	installNative(next, NativeChannel)
	checkActive(v)
	if _, err := s.Apply(ctx, r, next.RecordID, next.Number, next.Revision, Reconcile, ""); !errors.Is(err, ErrPending) {
		t.Fatalf("premature version became active: %v", err)
	}
	now = effective
	next = mutate(next, r, Reconcile, "")
	checkActive(next)
	if err := db.Exec("UPDATE chunks SET index_status='processing' WHERE knowledge_id=?", next.NativeID).Error; err != nil {
		t.Fatal(err)
	}
	checkActive()
	if err := db.Exec("UPDATE chunks SET index_status='ready' WHERE knowledge_id=?", next.NativeID).Error; err != nil {
		t.Fatal(err)
	}
	checkActive(next)
	now = expiry
	checkActive()
	mutate(next, a, Withdraw, "expired policy")
	checkActive()
	var events int64
	if err := db.Table(eventTable).Count(&events).Error; err != nil || events != 12 {
		t.Fatalf("missing/duplicate transition events: %d %v", events, err)
	}
}

func TestStoreRollbackAndTxPermission(t *testing.T) {
	db := lifecycleDB(t)
	ctx := context.Background()
	authorAllowed := false
	s := Store{DB: db, Authorize: func(_ context.Context, tx *gorm.DB, _ Scope, _ Permission) error {
		if _, transactional := tx.Statement.ConnPool.(gorm.TxCommitter); !transactional {
			t.Fatal("permission check did not receive workflow transaction")
		}
		if !authorAllowed {
			return ErrDenied
		}
		return nil
	}}
	sc := Scope{TenantID: 19, KBID: library, ActorID: author}
	input := DraftInput{Title: "Fixture only", Content: "A draft", ReviewerID: reviewer}
	key := uuid.NewString()
	if _, _, err := s.Create(ctx, sc, key, input); !errors.Is(err, ErrDenied) {
		t.Fatalf("ungranted author: %v", err)
	}
	authorAllowed = true
	if err := db.Exec("CREATE TRIGGER event_gate BEFORE INSERT ON bank_publication_events BEGIN SELECT RAISE(ABORT, 'synthetic event unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Create(ctx, sc, key, input); err == nil {
		t.Fatal("transaction started without durable event")
	}
	for _, table := range []string{recordTable, versionTable, eventTable, requestTable} {
		var n int64
		if err := db.Table(table).Count(&n).Error; err != nil || n > 0 {
			t.Fatalf("partially committed %s: %d %v", table, n, err)
		}
	}
	if err := db.Exec("DROP TRIGGER event_gate").Error; err != nil {
		t.Fatal(err)
	}
	v, fresh, err := s.Create(ctx, sc, key, input)
	if err != nil || !fresh {
		t.Fatalf("retry after rollback: %v %v", fresh, err)
	}
	authorAllowed = false
	if _, _, err := s.Create(ctx, sc, key, input); !errors.Is(err, ErrDenied) {
		t.Fatalf("expired grant leaked receipt: %v", err)
	}
	if _, err := s.Apply(ctx, sc, v.RecordID, v.Number, v.Revision, Submit, ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("revoked author changed draft: %v", err)
	}
}

func TestTextFileDraftRemainsPrivateAndIdempotent(t *testing.T) {
	db := lifecycleDB(t)
	ctx := context.Background()
	a := Scope{TenantID: 83, KBID: library, ActorID: author}
	r := Scope{TenantID: 83, KBID: library, ActorID: reviewer}
	allowAuthor := true
	s := Store{DB: db, Authorize: func(_ context.Context, tx *gorm.DB, sc Scope, permission Permission) error {
		if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
			t.Fatal("file draft omitted durable permission transaction")
		}
		if allowAuthor && sc == a && permission == AuthorPermission {
			return nil
		}
		return ErrDenied
	}}
	const filename = "对账说明.MD"
	file, err := ValidateTextFile(filename, "text/markdown", []byte("\xef\xbb\xbf# 对账回执\r\n\r\n这是合成验收样本。\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	input := DraftInput{Title: "对账回执", ReviewerID: reviewer}
	key := uuid.NewString()
	otherReviewer := input
	otherReviewer.ReviewerID = author
	if _, _, err := s.CreateFile(ctx, r, key, otherReviewer, file); !errors.Is(err, ErrDenied) {
		t.Fatalf("reviewer was allowed to upload: %v", err)
	}
	draft, fresh, err := s.CreateFile(ctx, a, key, input, file)
	if err != nil || !fresh || draft.Content != file.content || draft.SourceName != filename ||
		draft.SourceKind != sourceMarkdown || draft.SourceSHA256 != file.origin.Digest {
		t.Fatalf("wrong reduced draft: %#v %v", draft, err)
	}
	again, fresh, err := s.CreateFile(ctx, a, key, input, file)
	if err != nil || fresh || again.RecordID != draft.RecordID {
		t.Fatalf("file replay was not stable: %#v %v", again, err)
	}
	sameText, err := ValidateTextFile(filename, "", []byte(file.content))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateFile(ctx, a, key, input, sameText); !errors.Is(err, ErrConflict) {
		t.Fatalf("different raw file incorrectly accepted as replay: %v", err)
	}
	manual := input
	manual.Content = file.content
	if _, _, err := s.Create(ctx, a, key, manual); !errors.Is(err, ErrConflict) {
		t.Fatalf("manual and upload lost separate identity: %v", err)
	}
	authoredRows, err := s.List(ctx, a, true, false)
	if err != nil || len(authoredRows) != 1 || authoredRows[0].Content != file.content {
		t.Fatalf("author queue: %d %v", len(authoredRows), err)
	}
	reviewRows, err := s.List(ctx, r, false, true)
	if err != nil || len(reviewRows) != 0 {
		t.Fatalf("private file appeared for assigned reviewer: %d %v", len(reviewRows), err)
	}
	submitted, err := s.Apply(ctx, a, draft.RecordID, draft.Number, draft.Revision, Submit, "")
	if err != nil || submitted.Status != Submitted {
		t.Fatalf("file did not use common submit flow: %#v %v", submitted, err)
	}
	reviewRows, err = s.List(ctx, r, false, true)
	if err != nil || len(reviewRows) != 1 || reviewRows[0].SourceName != filename {
		t.Fatalf("post-submit review projection: %d %v", len(reviewRows), err)
	}
	allowAuthor = false
	if _, _, err := s.CreateFile(ctx, a, key, input, file); !errors.Is(err, ErrDenied) {
		t.Fatalf("revoked author recovered replay receipt: %v", err)
	}
}

func TestTextSourceMigrationKeepsManualDraftAndReceipt(t *testing.T) {
	db := lifecycleDB(t)
	ctx := context.Background()
	a := Scope{TenantID: 83, KBID: library, ActorID: author}
	s := Store{DB: db, Authorize: func(context.Context, *gorm.DB, Scope, Permission) error { return nil }}
	input := DraftInput{Title: "Existing receipt fixture", ReviewerID: reviewer, Content: "Manual draft"}
	key := uuid.NewString()
	row, fresh, err := s.Create(ctx, a, key, input)
	if err != nil || !fresh {
		t.Fatalf("manual draft before rolling migrations: %v", err)
	}
	for _, filename := range []string{"000056_bank_publication_text_source.down.sql", "000056_bank_publication_text_source.up.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "migrations", "sqlite", filename))
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(b)).Error; err != nil {
			t.Fatalf("migration %s: %v", filename, err)
		}
	}
	replay, fresh, err := s.Create(ctx, a, key, input)
	if err != nil || fresh || replay.RecordID != row.RecordID || replay.SourceKind != sourceManual || replay.SourceName != "" {
		t.Fatalf("manual receipt not preserved: %#v, %v", replay, err)
	}
}

func TestDraftAndSubmitRequireCurrentIndependentReviewer(t *testing.T) {
	db := lifecycleDB(t)
	ctx := context.Background()
	allowed := false
	checks := 0
	s := Store{DB: db, Authorize: func(context.Context, *gorm.DB, Scope, Permission) error { return nil },
		CheckReviewer: func(_ context.Context, tx *gorm.DB, sc Scope, target string) error {
			if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
				t.Fatal("not inside write transaction")
			}
			checks++
			if !allowed || target != reviewer || sc.ActorID != author {
				return ErrDenied
			}
			return nil
		}}
	scope := Scope{TenantID: 19, KBID: library, ActorID: author}
	in := DraftInput{Title: "营业部交接测试指引", Content: "虚构业务流程，现场岗提交清单，独立复核岗检查。", ReviewerID: reviewer}
	key := uuid.NewString()
	if _, created, e := s.Create(ctx, scope, key, in); created || !errors.Is(e, ErrDenied) {
		t.Fatal(created, e)
	}
	var n int64
	if db.Table(versionTable).Count(&n).Error != nil || n != 0 {
		t.Fatal("draft despite invalid reviewer")
	}
	allowed = true
	v, fresh, e := s.Create(ctx, scope, key, in)
	if e != nil || !fresh {
		t.Fatal(fresh, e)
	}
	allowed = false
	if _, e = s.Apply(ctx, scope, v.RecordID, v.Number, v.Revision, Submit, ""); !errors.Is(e, ErrDenied) {
		t.Fatal("stale reviewer at submit", e)
	}
	if db.Table(eventTable).Where("action=?", "submit").Count(&n).Error != nil || n != 0 {
		t.Fatal("unauthorized handoff")
	}
	// A withdrawn private draft needs no current reviewer.
	if _, e = s.Apply(ctx, scope, v.RecordID, v.Number, v.Revision, Withdraw, "复核人员已调岗，撤回后重新指派"); e != nil {
		t.Fatal(e)
	}
	if checks != 3 {
		t.Fatal(checks)
	}
}
