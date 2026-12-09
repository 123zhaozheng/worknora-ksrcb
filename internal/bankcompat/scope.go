// Package bankcompat implements explicitly selected ordinary document search
// without opening legacy retrieval, Agents or either model pipeline.
package bankcompat

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLibraries = 2
	maxTermRunes = 200
)

var (
	errInvalid     = errors.New("invalid ordinary search")
	errDenied      = errors.New("ordinary search not available")
	errUnavailable = errors.New("ordinary search scope unavailable")
)

type input struct {
	KBIDs []string `json:"kb_ids"`
	Query string   `json:"query"`
}

// A selection carries only validated request parameters, never permission.
type selection struct {
	ids   [maxLibraries]string
	count int
	term  string
}

func identifier(s string) bool {
	if len(s) == 0 || len(s) > 36 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func validate(in input) (selection, error) {
	term := strings.TrimSpace(in.Query)
	if len(in.KBIDs) < 1 || len(in.KBIDs) > maxLibraries || term == "" ||
		!utf8.ValidString(in.Query) || utf8.RuneCountInString(term) > maxTermRunes ||
		strings.IndexFunc(in.Query, unicode.IsControl) >= 0 {
		return selection{}, errInvalid
	}
	s := selection{count: len(in.KBIDs), term: term}
	for i, id := range in.KBIDs {
		if !identifier(id) || slices.Contains(s.ids[:i], id) {
			return selection{}, errInvalid
		}
		s.ids[i] = id
	}
	slices.Sort(s.ids[:s.count])
	return s, nil
}

type candidate struct {
	tenant      uint64
	id          string
	nativeGrant bool
	ordinary    bool
}

// scope cannot be formed from HTTP parameters alone. A scoped operation
// requires exactly one independently verified row for each selected ID.
type scope struct {
	tenant uint64
	ids    [maxLibraries]string
	count  int
}

func bind(tenant uint64, selected selection, rows []candidate) (scope, error) {
	if tenant == 0 || selected.count < 1 || selected.count > maxLibraries || selected.count != len(rows) {
		return scope{}, errDenied
	}
	out := scope{tenant: tenant, count: selected.count}
	for _, row := range rows {
		i := slices.Index(selected.ids[:selected.count], row.id)
		if i < 0 || row.tenant != tenant || !row.nativeGrant || !row.ordinary || out.ids[i] != "" {
			return scope{}, errDenied
		}
		out.ids[i] = row.id
	}
	return out, nil
}

func (s scope) contains(tenant uint64, library string) bool {
	return s.tenant == tenant && s.count >= 1 && s.count <= maxLibraries &&
		identifier(library) && slices.Contains(s.ids[:s.count], library)
}
