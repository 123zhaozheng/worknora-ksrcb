// Package bankpublication owns the lifecycle of controlled text publications.
// A native knowledge row is not authority to read; the active projection is.
package bankpublication

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxTextBytes = 64 * 1024

var (
	ErrInvalid  = errors.New("invalid publication input")
	ErrDenied   = errors.New("publication action not allowed")
	ErrMissing  = errors.New("publication not found")
	ErrConflict = errors.New("publication state changed or request conflicts")
	ErrPending  = errors.New("approved publication is not ready")
)

type Status string

const (
	Draft      Status = "draft"
	Submitted  Status = "submitted"
	Returned   Status = "returned"
	Indexing   Status = "indexing"
	Published  Status = "published"
	Superseded Status = "superseded"
	Withdrawn  Status = "withdrawn"
)

type Action string

const (
	Submit    Action = "submit"
	Approve   Action = "approve"
	Return    Action = "return"
	Withdraw  Action = "withdraw"
	Reconcile Action = "reconcile"
)

type Permission string

const (
	AuthorPermission Permission = "author"
	ReviewPermission Permission = "review"
)

type Scope struct {
	TenantID uint64
	KBID     string
	ActorID  string
}

type DraftInput struct {
	RecordID    string     `json:"record_id"`
	Title       string     `json:"title"`
	Content     string     `json:"content"`
	ReviewerID  string     `json:"reviewer_id"`
	EffectiveAt *time.Time `json:"effective_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
}

type Version struct {
	TenantID     uint64     `json:"-"`
	KBID         string     `json:"-"`
	RecordID     string     `json:"record_id"`
	Number       int64      `json:"version"`
	NativeID     string     `json:"-"`
	AuthorID     string     `json:"author_id"`
	ReviewerID   string     `json:"reviewer_id"`
	Title        string     `json:"title"`
	Content      string     `json:"content"`
	SourceKind   string     `json:"source_kind"`
	SourceName   string     `json:"source_name,omitempty"`
	SourceSHA256 string     `json:"-" gorm:"column:source_sha256"`
	Status       Status     `json:"status"`
	Reason       string     `json:"reason,omitempty"`
	EffectiveAt  *time.Time `json:"effective_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Revision     int64      `json:"revision"`
}

func validScope(s Scope) bool {
	return s.TenantID != 0 && validUUID(s.KBID) && validUUID(s.ActorID)
}

func validUUID(s string) bool {
	if len(s) != 36 || s == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for i := range len(s) {
		b := s[i]
		switch i {
		case 8, 13, 18, 23:
			if b != '-' {
				return false
			}
		default:
			if !(b >= '0' && b <= '9' || b >= 'a' && b <= 'f') {
				return false
			}
		}
	}
	return true
}

func normalizeDraft(s Scope, in DraftInput, now time.Time) (DraftInput, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Content = strings.TrimSpace(strings.ReplaceAll(in.Content, "\r\n", "\n"))
	if !validScope(s) || !validUUID(in.ReviewerID) || in.ReviewerID == s.ActorID ||
		(in.RecordID != "" && !validUUID(in.RecordID)) ||
		!boundedText(in.Title, 512, false) || !boundedText(in.Content, MaxTextBytes, true) {
		return DraftInput{}, ErrInvalid
	}
	in.EffectiveAt, in.ExpiresAt = canonicalTime(in.EffectiveAt), canonicalTime(in.ExpiresAt)
	if in.ExpiresAt != nil && (!now.Before(*in.ExpiresAt) ||
		(in.EffectiveAt != nil && !in.EffectiveAt.Before(*in.ExpiresAt))) {
		return DraftInput{}, ErrInvalid
	}
	return in, nil
}

func canonicalTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	// PostgreSQL stores timestamptz to microsecond precision. Canonicalize
	// to the same precision before hashing, auditing or testing eligibility.
	u := t.UTC().Truncate(time.Microsecond)
	return &u
}

func boundedText(s string, max int, multiline bool) bool {
	if len(s) == 0 || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if multiline && (r == '\n' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return false
		}
	}
	return true
}

// mutationPermission is retry-safe but only for the same principal. The store
// obtains this permission in its durable transaction, never from HTTP input.
func mutationPermission(v Version, actor string, a Action) (Permission, error) {
	switch a {
	case Submit, Withdraw:
		if actor == v.AuthorID {
			return AuthorPermission, nil
		}
	case Approve, Return, Reconcile:
		if v.ReviewerID != v.AuthorID && actor == v.ReviewerID {
			return ReviewPermission, nil
		}
	default:
		return "", ErrInvalid
	}
	return "", ErrDenied
}

// advance validates the transition independent of persistence. Readiness is
// checked against authoritative native rows in the same store transaction.
func advance(v Version, actor string, a Action, reason string, now time.Time, ready bool) (Version, bool, error) {
	if _, err := mutationPermission(v, actor, a); err != nil {
		return Version{}, false, err
	}
	reason = strings.TrimSpace(reason)
	if a == Return || a == Withdraw {
		if !boundedText(reason, 1024, false) {
			return Version{}, false, ErrInvalid
		}
	} else if reason != "" {
		return Version{}, false, ErrInvalid
	}

	var next Status
	switch a {
	case Submit:
		if v.Status == Submitted {
			return v, false, nil
		}
		if v.Status != Draft && v.Status != Returned {
			return Version{}, false, ErrConflict
		}
		next = Submitted
	case Return:
		if v.Status == Returned && v.Reason == reason {
			return v, false, nil
		}
		if v.Status != Submitted {
			return Version{}, false, ErrConflict
		}
		next = Returned
	case Approve:
		if v.Status == Indexing || v.Status == Published {
			return v, false, nil
		}
		if v.Status != Submitted {
			return Version{}, false, ErrConflict
		}
		next = Indexing
	case Reconcile:
		if v.Status == Published {
			return v, false, nil
		}
		if v.Status != Indexing {
			return Version{}, false, ErrConflict
		}
		if !ready || (v.EffectiveAt != nil && now.Before(*v.EffectiveAt)) {
			return Version{}, false, ErrPending
		}
		next = Published
	case Withdraw:
		if v.Status == Withdrawn && v.Reason == reason {
			return v, false, nil
		}
		switch v.Status {
		case Draft, Submitted, Returned, Indexing, Published:
			next = Withdrawn
		default:
			return Version{}, false, ErrConflict
		}
	}
	if (a == Submit || a == Approve || a == Reconcile) && v.ExpiresAt != nil && !now.Before(*v.ExpiresAt) {
		return Version{}, false, ErrConflict
	}
	v.Status, v.Reason, v.Revision = next, reason, v.Revision+1
	return v, true, nil
}
