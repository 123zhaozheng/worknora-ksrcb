package bankpublication

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	author   = "10000000-0000-4000-8000-000000000001"
	reviewer = "10000000-0000-4000-8000-000000000002"
	library  = "10000000-0000-4000-8000-000000000003"
)

func TestDraftValidation(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	scope := Scope{TenantID: 1, KBID: library, ActorID: author}
	input := DraftInput{Title: " 通知 ", Content: "一\r\n二", ReviewerID: reviewer}
	out, err := normalizeDraft(scope, input, now)
	if err != nil || out.Title != "通知" || out.Content != "一\n二" {
		t.Fatalf("normalization: %#v %v", out, err)
	}
	for name, alter := range map[string]func(*DraftInput){
		"self review": func(v *DraftInput) { v.ReviewerID = author },
		"empty":       func(v *DraftInput) { v.Content = " " },
		"bytes":       func(v *DraftInput) { v.Content = strings.Repeat("中", MaxTextBytes/3+1) },
		"encoding":    func(v *DraftInput) { v.Content = string([]byte{0xff}) },
		"control":     func(v *DraftInput) { v.Content = "one\x00two" },
		"id":          func(v *DraftInput) { v.RecordID = "unknown" },
		"expiry":      func(v *DraftInput) { v.ExpiresAt = &now },
	} {
		t.Run(name, func(t *testing.T) {
			v := input
			alter(&v)
			if _, err := normalizeDraft(scope, v, now); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected invalid input, got %v", err)
			}
		})
	}
}

func TestIndependentReviewAndEffectivePublication(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	due := now.Add(time.Hour)
	expires := due.Add(time.Hour)
	v := Version{AuthorID: author, ReviewerID: reviewer, Status: Draft, Revision: 1, EffectiveAt: &due, ExpiresAt: &expires}
	check := func(actor string, action Action, reason string, at time.Time, ready bool, want Status, changed bool, wantErr error) {
		t.Helper()
		next, edited, err := advance(v, actor, action, reason, at, ready)
		if !errors.Is(err, wantErr) || (err == nil && (next.Status != want || edited != changed)) {
			t.Fatalf("%s from %s: %#v, changed=%v, err=%v; want %s, changed=%v, err=%v", action, v.Status, next, edited, err, want, changed, wantErr)
		}
		if err == nil {
			if (edited && next.Revision != v.Revision+1) || (!edited && next.Revision != v.Revision) {
				t.Fatalf("revision invariant: next=%d, before=%d", next.Revision, v.Revision)
			}
			v = next
		}
	}
	check(author, Approve, "", now, false, "", false, ErrDenied)
	check(reviewer, Approve, "", now, false, "", false, ErrConflict)
	check(author, Submit, "", now, false, Submitted, true, nil)
	check(reviewer, Return, "", now, false, "", false, ErrInvalid)
	check(reviewer, Return, "补充适用范围", now, false, Returned, true, nil)
	check(reviewer, Return, "补充适用范围", now, false, Returned, false, nil)
	check(author, Submit, "", now, false, Submitted, true, nil)
	check(reviewer, Approve, "", now, false, Indexing, true, nil)
	check(reviewer, Approve, "", now, false, Indexing, false, nil)
	check(reviewer, Reconcile, "", now, true, "", false, ErrPending)
	check(reviewer, Reconcile, "", due, false, "", false, ErrPending)
	check(reviewer, Reconcile, "", expires, true, "", false, ErrConflict)
	check(reviewer, Reconcile, "", due, true, Published, true, nil)
	check(reviewer, Withdraw, "不再有效", due, false, "", false, ErrDenied)
	check(author, Withdraw, "不再有效", due, false, Withdrawn, true, nil)
	check(author, Withdraw, "不再有效", due, false, Withdrawn, false, nil)
	check(author, Withdraw, "更换理由", due, false, "", false, ErrConflict)
}
