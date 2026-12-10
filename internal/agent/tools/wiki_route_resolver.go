package tools

import (
	"errors"
	"sync"

	"github.com/Tencent/WeKnora/internal/types"
)

var (
	errWikiPageNotFoundInScope = errors.New("wiki page not found in current scope")
	errWikiPageAmbiguous       = errors.New("wiki page exists in multiple knowledge bases")
)

// WikiRouteResolver stores request-local provenance for wiki slugs. It is
// server-side routing state, not a model-handle registry: only KBs already in
// the current WikiScope can ever be returned.
type WikiRouteResolver struct {
	mu     sync.RWMutex
	bySlug map[string]map[string]struct{}
}

func NewWikiRouteResolver() *WikiRouteResolver {
	return &WikiRouteResolver{bySlug: make(map[string]map[string]struct{})}
}

func (r *WikiRouteResolver) remember(slug, kbID string) {
	if r == nil || slug == "" || kbID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	owners := r.bySlug[slug]
	if owners == nil {
		owners = make(map[string]struct{})
		r.bySlug[slug] = owners
	}
	owners[kbID] = struct{}{}
}

func (r *WikiRouteResolver) rememberPage(page *types.WikiPage, kbID string) {
	if r == nil || page == nil || kbID == "" {
		return
	}
	r.remember(page.Slug, kbID)
	for _, slug := range page.OutLinks {
		r.remember(slug, kbID)
	}
	for _, slug := range page.InLinks {
		r.remember(slug, kbID)
	}
}

// scopesForSlug returns cached owners that are still present in the current
// server-owned scope. An empty result means the caller should search all
// scopes. Scope order and per-KB document/tag filters are preserved.
func (r *WikiRouteResolver) scopesForSlug(slug string, scopes []WikiScope) []WikiScope {
	if r == nil || slug == "" || len(scopes) == 0 {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	owners := r.bySlug[slug]
	if len(owners) == 0 {
		return nil
	}
	matched := make([]WikiScope, 0, len(owners))
	for _, scope := range scopes {
		if _, ok := owners[scope.KnowledgeBaseID]; ok {
			matched = append(matched, scope)
		}
	}
	return matched
}

func scopesOutsideKBs(scopes []WikiScope, excluded []WikiScope) []WikiScope {
	if len(excluded) == 0 {
		return scopes
	}
	excludedKBs := make(map[string]struct{}, len(excluded))
	for _, scope := range excluded {
		excludedKBs[scope.KnowledgeBaseID] = struct{}{}
	}
	remaining := make([]WikiScope, 0, len(scopes))
	for _, scope := range scopes {
		if _, ok := excludedKBs[scope.KnowledgeBaseID]; !ok {
			remaining = append(remaining, scope)
		}
	}
	return remaining
}
