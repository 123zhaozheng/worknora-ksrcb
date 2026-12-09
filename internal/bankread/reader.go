package bankread

import (
	"context"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxWindow     = 10000
	maxList       = 100
	maxHits       = 20
	maxPage       = 1000
	maxPageText   = 12000
	maxSearchTerm = 200
)

type operation string

const (
	catalog operation = "catalog"
	derived operation = "read_derived"
	search  operation = "search"
	cite    operation = "cite"
)

type decision struct {
	Allowed bool
	Policy  int64
	// Type-private adapter proof, populated by the real policy evaluator.
	Receipt any
}

type authority interface {
	marked(context.Context, Scope) (bool, error)
	decide(context.Context, Scope, []activeVersion, operation) ([]decision, error)
	// Only final allowed decisions are recorded. No query or document text
	// may be written into a receipt; a failed receipt prevents release.
	release(context.Context, []decision) error
	// This is a separate sink for one terminal, resource-verified denial.
	recordDenial(context.Context, decision)
}

type metaRow struct {
	TenantID      uint64
	LibraryID     string
	DocumentID    string
	DocumentTitle string
}

type bodyRow struct {
	metaRow
	ChunkID      string
	ChunkVersion int
	ChunkIndex   int
	Content      string
}

type sources interface {
	active(context.Context, Scope) (map[string]activeVersion, error)
	activeOne(context.Context, Scope, string) (activeVersion, bool, error)
	list(context.Context, Scope, []string, int) ([]metaRow, error)
	find(context.Context, Scope, []string, string, int) ([]bodyRow, error)
	view(context.Context, Scope, string, string, int, int) ([]bodyRow, error)
}

type Reader struct {
	authority authority
	store     sources
}

type Library struct {
	ID         string `json:"kb_id"`
	Title      string `json:"title"`
	Controlled bool   `json:"controlled"`
}

type Source struct {
	ID          string `json:"document_id"`
	Title       string `json:"title"`
	Publication int64  `json:"publication_version"`
	Policy      int64  `json:"policy_version"`
}

type Hit struct {
	Source
	Chunk        string `json:"chunk_id"`
	ChunkVersion int    `json:"chunk_version"`
	Excerpt      string `json:"excerpt"`
}

type Page struct {
	Source
	Representation string `json:"representation"`
	Text           string `json:"text"`
	Chunk          string `json:"chunk_id"`
	ChunkVersion   int    `json:"chunk_version"`
	ChunkIndex     int    `json:"chunk_index"`
	Page           int    `json:"page,omitempty"`
	HasNext        bool   `json:"has_next"`
	Truncated      bool   `json:"truncated"`
}

type Pin struct {
	Publication  int64
	Policy       int64
	ChunkVersion int
}

func (r Reader) board(ctx context.Context, scope Scope) (decision, error) {
	if !scope.NativeAllowed || scope.TenantID == 0 || !validID(scope.LibraryID, 36) || strings.TrimSpace(scope.Title) == "" {
		return decision{}, ErrNotFound
	}
	if r.authority == nil {
		return decision{}, ErrUnavailable
	}
	marked, err := r.authority.marked(ctx, scope)
	if err != nil {
		return decision{}, ErrUnavailable
	}
	if !marked {
		return decision{}, ErrNotFound
	}
	result, err := r.authority.decide(ctx, scope, []activeVersion{{}}, catalog)
	if err != nil || len(result) != 1 {
		return decision{}, ErrUnavailable
	}
	if !result[0].Allowed || result[0].Policy <= 0 {
		return result[0], ErrNotFound
	}
	return result[0], nil
}

// admit is only for an explicit, native-granted library request. Catalog
// discovery calls board directly, so it never emits candidate-denial receipts.
func (r Reader) admit(ctx context.Context, scope Scope) (decision, error) {
	d, err := r.board(ctx, scope)
	if errors.Is(err, ErrNotFound) && d.Receipt != nil {
		r.authority.recordDenial(ctx, d)
	}
	return d, err
}

func (r Reader) Shell(ctx context.Context, scope Scope) (Library, error) {
	a, err := r.admit(ctx, scope)
	if err != nil {
		return Library{}, err
	}
	if err := r.authority.release(ctx, []decision{a}); err != nil {
		return Library{}, ErrUnavailable
	}
	return Library{ID: scope.LibraryID, Title: clip(scope.Title, 200), Controlled: true}, nil
}

// Catalog only accepts native same-workspace scopes supplied by its adapter.
// It never falls back on an unverified title, count or an ordinary KB list.
func (r Reader) Catalog(ctx context.Context, scopes []Scope) ([]Library, error) {
	type admitted struct {
		scope    Scope
		revision int64
	}
	visible := make([]admitted, 0)
	for _, scope := range scopes {
		d, err := r.board(ctx, scope)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		visible = append(visible, admitted{scope, d.Policy})
		if len(visible) > maxList {
			return nil, ErrUnavailable
		}
	}
	out := make([]Library, 0, len(visible))
	var audit []decision
	for _, a := range visible {
		d, err := r.board(ctx, a.scope)
		if errors.Is(err, ErrNotFound) || err == nil && d.Policy != a.revision {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Library{ID: a.scope.LibraryID, Title: clip(a.scope.Title, 200), Controlled: true})
		audit = append(audit, d)
	}
	if err := r.finish(ctx, audit); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type evaluated struct {
	window   *scopeWindow
	receipts map[string][]decision
}

func (r Reader) evaluate(ctx context.Context, scope Scope, versions map[string]activeVersion, boardPolicy int64, ops []operation) (evaluated, error) {
	w, err := newWindow(scope, versions)
	if err != nil {
		return evaluated{}, err
	}
	track := make(map[string][]decision)
	if len(versions) == 0 {
		return evaluated{w, track}, nil
	}
	// Exact order within each batch associates decisions with their native ID.
	// Steps may only narrow the same authoritative set, never grow it.
	for _, op := range ops {
		batch := make([]activeVersion, 0, len(w.current))
		for _, stamp := range w.current {
			batch = append(batch, stamp.Active)
		}
		if len(batch) == 0 {
			break
		}
		ds, err := r.authority.decide(ctx, scope, batch, op)
		if err != nil || len(ds) != len(batch) {
			return evaluated{}, ErrUnavailable
		}
		byID := make(map[string]int64, len(ds))
		for i, d := range ds {
			if d.Allowed && d.Policy == boardPolicy {
				id := batch[i].DocumentID
				byID[id] = d.Policy
				track[id] = append(track[id], d)
			}
		}
		if err := w.restrict(byID); err != nil {
			return evaluated{}, err
		}
	}
	return evaluated{w, track}, nil
}

func (r Reader) capture(ctx context.Context, scope Scope, ops []operation) (evaluated, error) {
	board, err := r.admit(ctx, scope)
	if err != nil {
		return evaluated{}, err
	}
	if r.store == nil {
		return evaluated{}, ErrUnavailable
	}
	a, err := r.store.active(ctx, scope)
	if err != nil || len(a) > maxWindow {
		return evaluated{}, ErrUnavailable
	}
	return r.evaluate(ctx, scope, a, board.Policy, ops)
}

func (r Reader) captureOne(ctx context.Context, scope Scope, id string, ops []operation) (evaluated, error) {
	board, err := r.admit(ctx, scope)
	if err != nil {
		return evaluated{}, err
	}
	if r.store == nil {
		return evaluated{}, ErrUnavailable
	}
	a, ok, err := r.store.activeOne(ctx, scope, id)
	if err != nil {
		return evaluated{}, ErrUnavailable
	}
	if !ok {
		return evaluated{}, ErrNotFound
	}
	return r.evaluate(ctx, scope, map[string]activeVersion{id: a}, board.Policy, ops)
}

func nativeRow(scope Scope, row metaRow) bool {
	return row.TenantID == scope.TenantID && row.LibraryID == scope.LibraryID && validID(row.DocumentID, 36)
}

func proofFor(p sourceStamp, row metaRow) Source {
	return Source{ID: row.DocumentID, Title: clip(row.DocumentTitle, 200), Publication: p.Active.Revision, Policy: p.Policy}
}

func (r Reader) finish(ctx context.Context, entries []decision) error {
	if len(entries) > 0 {
		if err := r.authority.release(ctx, entries); err != nil {
			return ErrUnavailable
		}
	}
	return nil
}

func (r Reader) List(ctx context.Context, scope Scope) ([]Source, error) {
	ops := []operation{derived}
	before, err := r.capture(ctx, scope, ops)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0)
	ids := before.window.ids()
	if len(ids) == 0 {
		return out, nil // No source/title SQL call at all.
	}
	rows, err := r.store.list(ctx, scope, ids, maxList)
	if err != nil {
		return nil, ErrUnavailable
	}
	after, err := r.capture(ctx, scope, ops)
	if err != nil {
		return nil, err
	}
	var audit []decision
	for _, row := range rows {
		if p, ok := before.window.same(after.window, row.DocumentID); ok && nativeRow(scope, row) {
			out = append(out, proofFor(p, row))
			audit = append(audit, after.receipts[row.DocumentID]...)
		}
	}
	if err := r.finish(ctx, audit); err != nil {
		return nil, err
	}
	return out, nil
}

func (r Reader) Search(ctx context.Context, scope Scope, term string) ([]Hit, error) {
	term = strings.TrimSpace(term)
	if term == "" || !utf8.ValidString(term) || utf8.RuneCountInString(term) > maxSearchTerm || strings.IndexFunc(term, unicode.IsControl) >= 0 {
		return nil, ErrInvalid
	}
	ops := []operation{search, derived, cite}
	before, err := r.capture(ctx, scope, ops)
	if err != nil {
		return nil, err
	}
	result := make([]Hit, 0)
	ids := before.window.ids()
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := r.store.find(ctx, scope, ids, term, maxHits)
	if err != nil {
		return nil, ErrUnavailable
	}
	after, err := r.capture(ctx, scope, ops)
	if err != nil {
		return nil, err
	}
	var entries []decision
	already := make(map[string]bool)
	for _, row := range rows {
		p, ok := before.window.same(after.window, row.DocumentID)
		if !ok || !nativeRow(scope, row.metaRow) || !validID(row.ChunkID, 36) || row.ChunkVersion < 0 {
			continue
		}
		result = append(result, Hit{Source: proofFor(p, row.metaRow), Chunk: row.ChunkID, ChunkVersion: row.ChunkVersion, Excerpt: snippet(row.Content, term, 340)})
		if !already[row.DocumentID] {
			entries = append(entries, after.receipts[row.DocumentID]...)
			already[row.DocumentID] = true
		}
	}
	if err := r.finish(ctx, entries); err != nil {
		return nil, err
	}
	return result, nil
}

func (r Reader) Read(ctx context.Context, scope Scope, id, chunk string, pin Pin, page int) (Page, error) {
	if !validID(id, 36) || pin.Policy <= 0 || pin.Publication <= 0 || page < 1 || page > maxPage ||
		chunk != "" && (!validID(chunk, 36) || pin.ChunkVersion < 0) {
		return Page{}, ErrInvalid
	}
	ops := []operation{derived}
	offset, limit := page-1, 2
	if chunk != "" {
		ops = append(ops, cite)
		offset, limit = 0, 1
	}
	before, err := r.captureOne(ctx, scope, id, ops)
	if err != nil {
		return Page{}, err
	}
	p := before.window.current[id]
	if p.Policy <= 0 {
		return Page{}, ErrNotFound
	}
	if p.Policy != pin.Policy || p.Active.Revision != pin.Publication {
		return Page{}, ErrStale
	}
	rows, err := r.store.view(ctx, scope, id, chunk, offset, limit)
	if err != nil {
		return Page{}, ErrUnavailable
	}
	after, err := r.captureOne(ctx, scope, id, ops)
	if err != nil {
		return Page{}, err
	}
	if after.window.current[id].Policy <= 0 {
		return Page{}, ErrNotFound
	}
	if _, ok := before.window.same(after.window, id); !ok {
		return Page{}, ErrStale
	}
	if len(rows) == 0 {
		return Page{}, ErrNotFound
	}
	row := rows[0]
	if !nativeRow(scope, row.metaRow) || row.DocumentID != id || !validID(row.ChunkID, 36) || row.ChunkVersion < 0 || chunk != "" && row.ChunkID != chunk {
		return Page{}, ErrNotFound
	}
	if chunk != "" && pin.ChunkVersion != row.ChunkVersion {
		return Page{}, ErrStale
	}
	if err := r.finish(ctx, after.receipts[id]); err != nil {
		return Page{}, err
	}
	result := Page{Source: proofFor(p, row.metaRow), Representation: "derived_text", Text: clip(row.Content, maxPageText),
		Chunk: row.ChunkID, ChunkIndex: row.ChunkIndex, ChunkVersion: row.ChunkVersion, Truncated: utf8.RuneCountInString(row.Content) > maxPageText}
	if chunk == "" {
		result.Page, result.HasNext = page, len(rows) > 1 && page < maxPage
	}
	return result, nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func snippet(body, term string, n int) string {
	s := strings.ToLower(body)
	at := strings.Index(s, strings.ToLower(term))
	start := 0
	if at >= 0 {
		start = max(0, utf8.RuneCountInString(s[:at])-n/4)
	}
	runes := []rune(body)
	if start > len(runes) {
		start = 0
	}
	return string(runes[start:min(len(runes), start+n)])
}
