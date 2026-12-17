package bankspace

import (
	"context"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func plazaApproved(alias string) string { return strings.ReplaceAll(approvedVersion, "@", alias) }

// Apply version checks only when the observed library capability relies on
// plaza. Owners and independently-authorized editors/readers retain access.
// A lower independent grant must not inherit a higher plaza privilege.
func (d *decision) plazaRestricted(action Level) []string {
	var ids []string
	for id, grants := range d.grants {
		var direct, plaza Level
		var active bool
		for _, g := range grants {
			if g.SubjectType == SubjectPlaza {
				if !d.owns(kbRow{ID: id, TenantID: g.OwnerTenantID}) {
					plaza, _ = d.effectiveGrant(g)
					active = g.HasApprovedBatch
				}
			} else {
				direct = maxLevel(direct, g.Level)
			}
		}
		if plaza.Grantable() && (direct == LevelNone || (active && !direct.AtLeast(minLevel(plaza, action)))) {
			ids = append(ids, id)
		}
	}
	return ids
}

type plazaFilter struct {
	db                      *gorm.DB
	ids                     []string
	catalogIDs, downloadIDs []string
	err                     error
}

func (f plazaFilter) SQL(alias string) (string, []any) {
	if f.err != nil {
		return "1=0", nil
	}
	if len(f.ids) == 0 {
		return "1=1", nil
	}
	return "(" + alias + "knowledge_base_id NOT IN ? OR " + plazaApproved(alias) + ")", []any{f.ids}
}

// Catalog rows may be visible only as search results. The final projection
// strips non-search fields for those rows before a response leaves the API.
func (f plazaFilter) catalog() plazaFilter                    { f.ids = f.catalogIDs; return f }
func (f plazaFilter) CatalogSQL(alias string) (string, []any) { return f.catalog().SQL(alias) }
func (f plazaFilter) AllowsDownload(doc *types.Knowledge) bool {
	f.ids = f.downloadIDs
	return f.Allows(doc)
}

// Whole-library projections cannot be attributed to individual versions.
func (f plazaFilter) AllowsWholeLibrary(id string) bool {
	return f.err == nil && !slices.Contains(f.ids, id)
}

func (f plazaFilter) Allows(doc *types.Knowledge) bool {
	if f.err != nil || doc == nil {
		return false
	}
	if !slices.Contains(f.ids, doc.KnowledgeBaseID) {
		return true
	}
	var n int64
	err := f.db.Table("knowledges k").Where("k.tenant_id=? AND k.knowledge_base_id=? AND k.id=? AND k.deleted_at IS NULL", doc.TenantID, doc.KnowledgeBaseID, doc.ID).
		Where(plazaApproved("k.")).Count(&n).Error
	return err == nil && n == 1
}

func (f plazaFilter) apply(query *gorm.DB, alias string) *gorm.DB {
	if f.err != nil {
		_ = query.AddError(f.err)
		return query
	}
	if len(f.ids) == 0 {
		return query
	}
	sql, args := f.SQL(alias)
	return query.Where(sql, args...)
}

func viewerPlazaFilter(db *gorm.DB, actor Actor, ids []string) plazaFilter {
	v, err := loadViewer(db, actor.UserID)
	if err != nil {
		return plazaFilter{err: err}
	}
	if actor.TenantID != v.TenantID {
		return plazaFilter{err: ErrForbidden}
	}
	d, err := newDecision(db, v, ids)
	if err != nil {
		return plazaFilter{err: err}
	}
	return plazaFilter{db: db, ids: d.plazaRestricted(LevelRead),
		catalogIDs: d.plazaRestricted(LevelSearchOnly), downloadIDs: d.plazaRestricted(LevelDownload)}
}

// PublishedReaderFilterDB binds a previously authorized connector grant to
// its owner before the legacy reader switches to the publisher's tenant.
// Resolve on the same transaction as the two surrounding grant checks.
func (s *Service) PublishedReaderFilterDB(tx *gorm.DB, actor Actor, kbID string) (types.DocumentFilter, error) {
	filter := viewerPlazaFilter(tx, actor, []string{kbID})
	return filter, filter.err
}

func requestPlazaFilter(db *gorm.DB, ids []string) plazaFilter {
	ctx := db.Statement.Context
	if actor, ok := WebActor(ctx); ok {
		return viewerPlazaFilter(db, actor, ids)
	}
	if scope, ok := connectorScopeFromContext(ctx); ok {
		return viewerPlazaFilter(db, scope.actor, ids)
	}
	return plazaFilter{}
}

func (lookup *shareLookup) ReaderFilter(ctx context.Context) types.DocumentFilter {
	return requestPlazaFilter(lookup.space.db.WithContext(ctx), nil)
}

// Resolve only mixed grants in a single page lookup. For ordinary plaza-only
// requests, approved versions have already been filtered in the SQL query.
func (f plazaFilter) excerpts(ids []string) (map[string]bool, error) {
	if f.err != nil {
		return nil, f.err
	}
	if len(ids) == 0 || len(f.ids) == len(f.catalogIDs) {
		return nil, nil
	}
	result := map[string]bool{}
	for len(ids) > 0 {
		n := min(400, len(ids))
		var matched []string
		err := f.db.Table("knowledges k").Where("k.id IN ? AND k.knowledge_base_id IN ?", ids[:n], f.ids).
			Where("NOT "+plazaApproved("k.")).Pluck("k.id", &matched).Error
		if err != nil {
			return nil, err
		}
		for _, id := range matched {
			result[id] = true
		}
		ids = ids[n:]
	}
	return result, nil
}
