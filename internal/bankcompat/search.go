package bankcompat

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	maxHits          = 20
	maxCandidateRows = 60
	excerptRunes     = 340
)

type hit struct {
	KBID       string `json:"kb_id"`
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	Excerpt    string `json:"excerpt"`
}

type repository struct{ db *gorm.DB }

func newRepository(db *gorm.DB) repository {
	if db != nil && db.Config != nil && db.Logger != nil {
		// Never emit user terms, snippets, or SQL bindings from this leaf.
		db = db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Silent)})
	}
	return repository{db: db}
}

func (r repository) membership(q *gorm.DB, a bankaccess.Actor) *gorm.DB {
	return q.Model(&types.TenantMember{}).
		Where("tenant_id=? AND user_id=? AND status=?", a.TenantID, a.UserID, types.TenantMemberStatusActive)
}

func (r repository) eligible(q *gorm.DB, tenant uint64, ids []string) *gorm.DB {
	return q.Table("knowledge_bases b").
		Where("b.tenant_id=? AND b.id IN ? AND b.deleted_at IS NULL AND b.is_temporary=?", tenant, ids, false).
		Where("(b.type=? OR b.type=?)", types.KnowledgeBaseTypeDocument, "").
		Where("NOT EXISTS (SELECT 1 FROM bank_access_libraries m WHERE m.tenant_id=b.tenant_id AND m.kb_id=b.id)")
}

func (r repository) confirm(ctx context.Context, a bankaccess.Actor, wanted selection) (scope, error) {
	if r.db == nil || r.db.Config == nil {
		return scope{}, errUnavailable
	}
	if wanted.count < 1 || wanted.count > maxLibraries {
		return scope{}, errDenied
	}
	q := r.db.WithContext(ctx)
	var roles []types.TenantRole
	if err := r.membership(q, a).Limit(2).Pluck("role", &roles).Error; err != nil {
		return scope{}, errUnavailable
	}
	if len(roles) != 1 || !roles[0].IsValid() || !roles[0].HasPermission(types.TenantRoleViewer) {
		return scope{}, errDenied
	}
	var libraries []types.KnowledgeBase
	if err := r.eligible(q, a.TenantID, wanted.ids[:wanted.count]).
		Select("b.id,b.tenant_id,b.type").Limit(maxLibraries).Scan(&libraries).Error; err != nil {
		return scope{}, errUnavailable
	}
	caller := types.CallerFromContext(ctx)
	bounds := make([]candidate, 0, len(libraries))
	for i := range libraries {
		kb := &libraries[i]
		grant, err := access.ResolveKB(ctx, access.KBRequest{Caller: caller}, kb, types.OrgRoleViewer, nil, nil)
		bounds = append(bounds, candidate{tenant: kb.TenantID, id: kb.ID, ordinary: true,
			nativeGrant: err == nil && grant != nil && grant.KnowledgeBase == kb &&
				grant.EffectiveTenantID == a.TenantID && grant.Permission.HasPermission(types.OrgRoleViewer)})
	}
	return bind(a.TenantID, wanted, bounds)
}

type chunkHit struct {
	TenantID   uint64
	KBID       string
	DocumentID string
	Title      string
	Content    string
	ChunkID    string
}

func (r repository) lexical(ctx context.Context, a bankaccess.Actor, bounded scope, term string) ([]chunkHit, error) {
	if r.db == nil || r.db.Config == nil || bounded.tenant == 0 || bounded.tenant != a.TenantID ||
		bounded.count < 1 || bounded.count > maxLibraries || term == "" {
		return nil, errDenied
	}
	q := r.db.WithContext(ctx)
	ids := bounded.ids[:bounded.count]
	eligible := r.eligible(q, a.TenantID, ids)
	member := r.membership(q, a).Where("role IN ?", []types.TenantRole{
		types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner,
	})
	like := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(term)) + "%"
	var rows []chunkHit
	// The whole selected set must remain known ordinary in the same SQL
	// snapshot as lexical filtering. Neither count nor text crosses scopes.
	err := q.Table("knowledges k").
		Select("k.tenant_id,k.knowledge_base_id AS kb_id,k.id AS document_id,k.title,c.id AS chunk_id,c.content").
		Joins("JOIN chunks c ON c.tenant_id=k.tenant_id AND c.knowledge_base_id=k.knowledge_base_id AND c.knowledge_id=k.id").
		Where("k.tenant_id=? AND k.knowledge_base_id IN ?", a.TenantID, ids).
		Where("k.knowledge_base_id IN (?)", eligible.Select("b.id")).
		// Rebuild the query before selecting the count, so GORM never
		// mutates the eligible SELECT used by the previous predicate.
		Where("(?) = ?", r.eligible(q, a.TenantID, ids).Select("COUNT(*)"), bounded.count).
		Where("(?) = 1", member.Select("COUNT(*)")).
		Where("k.deleted_at IS NULL AND k.parse_status=? AND k.enable_status=?", types.ParseStatusCompleted, "enabled").
		Where("COALESCE(k.channel,'')<>?", bankpublication.NativeChannel).
		Where("c.deleted_at IS NULL AND c.is_enabled=? AND c.index_status=? AND c.chunk_type=?", true, "ready", types.ChunkTypeText).
		Where("(LOWER(k.title) LIKE ? ESCAPE '!' OR LOWER(c.content) LIKE ? ESCAPE '!')", like, like).
		Order("k.knowledge_base_id,k.id,c.chunk_index,c.id").Limit(maxCandidateRows).Scan(&rows).Error
	if err != nil {
		return nil, errUnavailable
	}
	return rows, nil
}

func (r repository) search(ctx context.Context, wanted selection) ([]hit, error) {
	a, ok := bankaccess.ActorFromContext(ctx)
	tenant, nativeTenant := types.TenantIDFromContext(ctx)
	if !ok || !nativeTenant || tenant != a.TenantID || !a.Role.HasPermission(types.TenantRoleViewer) {
		return nil, errDenied
	}
	before, err := r.confirm(ctx, a, wanted)
	if err != nil {
		return nil, err
	}
	rows, err := r.lexical(ctx, a, before, wanted.term)
	if err != nil {
		return nil, err
	}
	after, err := r.confirm(ctx, a, wanted)
	if err != nil {
		return nil, err
	}
	if before != after {
		return nil, errDenied
	}
	return project(after, rows, wanted.term)
}

func project(verified scope, rows []chunkHit, term string) ([]hit, error) {
	out := make([]hit, 0)
	seen := make(map[string]bool)
	for _, row := range rows {
		if !verified.contains(row.TenantID, row.KBID) || !identifier(row.DocumentID) || !identifier(row.ChunkID) {
			return nil, errUnavailable
		}
		if seen[row.DocumentID] || len(out) == maxHits {
			continue
		}
		seen[row.DocumentID] = true
		out = append(out, hit{row.KBID, row.DocumentID, clipRunes(row.Title, 200), excerpt(row.Content, term)})
	}
	return out, nil
}

func clipRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

func excerpt(content, term string) string {
	folded := strings.ToLower(content)
	at := strings.Index(folded, strings.ToLower(term))
	start := 0
	if at >= 0 {
		start = max(0, utf8.RuneCountInString(folded[:at])-excerptRunes/4)
	}
	raw := []rune(content)
	start = min(start, len(raw))
	return string(raw[start:min(len(raw), start+excerptRunes)])
}
