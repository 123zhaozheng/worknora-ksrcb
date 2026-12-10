// Package bankread is the explicitly scoped, derived-only controlled reader.
// Resource marks are enforced in the application, never by a UI filter.
package bankread

import (
	"errors"
	"sort"
	"strings"
)

var (
	ErrNotFound    = errors.New("source not available")
	ErrUnavailable = errors.New("scope unavailable")
	ErrStale       = errors.New("source revision changed")
	ErrInvalid     = errors.New("invalid reader request")
)

// Scope is adapted from the upstream successful Viewer/KB grant. HTTP input
// must never construct it. Its tenant and library cannot be substituted.
type Scope struct {
	enrolled      bool // resolved from exact user+KB grant; never populated from request fields
	TenantID      uint64
	LibraryID     string
	Title         string
	NativeAllowed bool
}

type activeVersion struct {
	DocumentID string
	RecordID   string
	FolderPath string
	Revision   int64
}

type sourceStamp struct {
	TenantID uint64
	Library  string
	Active   activeVersion
	Policy   int64
}

// scopeWindow is built once per prequery or postquery scope calculation, from
// native active versions and operation-specific verified policy decisions.
// Treat a nil window without an error as unavailable, never full knowledge.
type scopeWindow struct {
	scope   Scope
	current map[string]sourceStamp
}

func newWindow(s Scope, active map[string]activeVersion) (*scopeWindow, error) {
	if !s.NativeAllowed || s.TenantID == 0 || !validID(s.LibraryID, 36) {
		return nil, ErrNotFound
	}
	if active == nil {
		return nil, ErrUnavailable
	}
	w := &scopeWindow{scope: s, current: make(map[string]sourceStamp, len(active))}
	for id, v := range active {
		if !validID(id, 36) || id != v.DocumentID || !validID(v.RecordID, 36) || v.Revision <= 0 {
			return nil, ErrUnavailable
		}
		w.current[id] = sourceStamp{TenantID: s.TenantID, Library: s.LibraryID, Active: v}
	}
	return w, nil
}

// restrict is called once for each mandatory action. Unknown, denied or
// inconsistent policy revisions are never added to the lookup window.
func (w *scopeWindow) restrict(allowedRevisions map[string]int64) error {
	if w == nil || allowedRevisions == nil {
		return ErrUnavailable
	}
	for key, old := range w.current {
		current := allowedRevisions[key]
		if current <= 0 || old.Policy != 0 && old.Policy != current {
			delete(w.current, key)
		} else {
			old.Policy = current
			w.current[key] = old
		}
	}
	return nil
}

func (w *scopeWindow) ids() []string {
	var result []string
	if w == nil {
		return result
	}
	for id, stamp := range w.current {
		if stamp.Policy > 0 {
			result = append(result, id)
		}
	}
	sort.Strings(result)
	return result
}

func (w *scopeWindow) same(after *scopeWindow, id string) (sourceStamp, bool) {
	if w == nil || after == nil {
		return sourceStamp{}, false
	}
	before, exists := w.current[id]
	if !exists || before.Policy <= 0 || before != after.current[id] {
		return sourceStamp{}, false
	}
	return before, true
}

func validID(value string, limit int) bool {
	return len(value) > 0 && len(value) <= limit &&
		strings.IndexFunc(value, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
		}) < 0
}
