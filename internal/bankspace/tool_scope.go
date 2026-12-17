package bankspace

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type toolScopeMode uint8

const (
	toolScopeWeb toolScopeMode = iota + 1
	toolScopeConnector

	ToolConnectorPrincipalType = "bank_connector"
	ToolConnectorAuthSource    = "bank_connector"
)

type toolScopeContextKey struct{}

type toolIdentity struct {
	AuthSource     string
	CallerTenantID uint64
	CallerUserID   string
	CallerRole     string
	PrincipalType  string
	PrincipalID    string
	ActingVia      string
}

type toolUpper struct {
	access Level
	spaces map[string]struct{}
	grant  ToolGrant
}

type ToolScope struct {
	service      *Service
	mode         toolScopeMode
	actor        Actor
	connectionID string
	resolve      func(context.Context) ([]ToolGrant, error)
	identity     toolIdentity
	webSpace     string
	upper        map[string]toolUpper
	webExpires   time.Time
	handleMu     sync.RWMutex
	webHandles   map[string]webToolHandle
}

type webToolHandle struct {
	spec    ToolHandleSpec
	binding string
	expires time.Time
}

func toolIdentityFromContext(ctx context.Context) toolIdentity {
	if ctx == nil {
		return toolIdentity{}
	}
	caller := types.CallerFromContext(ctx)
	identity := toolIdentity{
		AuthSource:     types.PrincipalAuthSourceFromContext(ctx),
		CallerTenantID: caller.TenantID,
		CallerUserID:   caller.UserID,
		CallerRole:     string(caller.Role),
	}
	if principal, ok := ctx.Value(types.PrincipalContextKey).(types.Principal); ok {
		principal = principal.Normalize()
		identity.PrincipalType = principal.Type
		identity.PrincipalID = principal.ID
		identity.ActingVia = principal.ActingVia
	}
	return identity
}

func validateConnectorContext(ctx context.Context, connectionID string) error {
	if ctx == nil {
		return forbidden("无法核验连接身份")
	}
	switch source := types.PrincipalAuthSourceFromContext(ctx); source {
	case ToolConnectorAuthSource, types.AuthSourceInternal:
	default:
		return forbidden("无法核验连接身份")
	}
	if _, apiKey := types.TenantAPIKeyScopeFromContext(ctx); apiKey {
		return forbidden("无法核验连接身份")
	}
	rawCaller, hasCaller := ctx.Value(types.CallerContextKey).(types.Caller)
	if !hasCaller {
		return forbidden("无法核验连接身份")
	}
	caller := rawCaller.Normalize()
	if caller.TenantID == 0 || caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) || !caller.Role.IsValid() {
		return forbidden("无法核验连接身份")
	}
	rawPrincipal, hasPrincipal := ctx.Value(types.PrincipalContextKey).(types.Principal)
	if !hasPrincipal {
		return forbidden("无法核验连接身份")
	}
	principal := rawPrincipal.Normalize()
	if !principal.Valid() || principal.Type != ToolConnectorPrincipalType || principal.ID != connectionID {
		return forbidden("无法核验连接身份")
	}
	return nil
}

func validToolIdentifier(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, unicode.IsControl) == -1
}

func validToolActor(actor Actor) bool {
	return actor.TenantID != 0 && actor.UserID != "" && !types.IsSyntheticUserID(actor.UserID) &&
		utf8.RuneCountInString(actor.UserID) <= 256
}

func (s *Service) NewWebToolScope(ctx context.Context, actor Actor, space string) (*ToolScope, error) {
	if s == nil {
		return nil, scopeUnavailable()
	}
	webActor, ok := WebActor(ctx)
	if !ok || webActor != actor || !validToolActor(actor) {
		return nil, forbidden("无法核验 Web 身份")
	}
	space = strings.TrimSpace(space)
	if space == "" {
		space = "all"
	}
	switch space {
	case "all", SpacePersonal, SpaceDepartment, SpacePlaza:
	default:
		return nil, invalid("请选择有效的知识空间")
	}
	base, err := s.webToolBase(ctx, actor, space)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	expires := now.Add(DefaultToolHandleTTL)
	scope := &ToolScope{
		service:    s,
		mode:       toolScopeWeb,
		actor:      actor,
		identity:   toolIdentityFromContext(ctx),
		webSpace:   space,
		upper:      make(map[string]toolUpper, len(base)),
		webExpires: expires,
		webHandles: make(map[string]webToolHandle),
	}
	for id, library := range base {
		spaces := make(map[string]struct{}, len(library.spaces))
		for _, entry := range library.spaces {
			spaces[entry] = struct{}{}
		}
		scope.upper[id] = toolUpper{access: library.access.Level, spaces: spaces}
	}
	return scope, nil
}

func (s *Service) NewConnectorToolScope(
	ctx context.Context,
	actor Actor,
	connectionID string,
	resolve func(context.Context) ([]ToolGrant, error),
) (*ToolScope, error) {
	if s == nil {
		return nil, scopeUnavailable()
	}
	if err := validateConnectorContext(ctx, connectionID); err != nil {
		return nil, err
	}
	if !validToolActor(actor) || !validToolIdentifier(connectionID, 256) || resolve == nil {
		return nil, invalid("连接器工具范围参数无效")
	}
	if types.CallerFromContext(ctx).TenantID != actor.TenantID {
		return nil, forbidden("连接租户与委托员工不一致")
	}
	scope := &ToolScope{
		service:      s,
		mode:         toolScopeConnector,
		actor:        actor,
		connectionID: connectionID,
		resolve:      resolve,
		identity:     toolIdentityFromContext(ctx),
		upper:        make(map[string]toolUpper),
		webHandles:   make(map[string]webToolHandle),
	}
	libraries, err := s.connectorToolLibraries(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	for _, library := range libraries {
		scope.upper[library.Library.ID] = toolUpper{grant: cloneToolGrant(library.Grant)}
	}
	return scope, nil
}

func (scope *ToolScope) validateWebCall(ctx context.Context) error {
	actor, ok := WebActor(ctx)
	if !ok || actor != scope.actor || toolIdentityFromContext(ctx) != scope.identity {
		return forbidden("无法核验 Web 身份")
	}
	return nil
}

func (scope *ToolScope) validateConnectorCall(ctx context.Context) error {
	if err := validateConnectorContext(ctx, scope.connectionID); err != nil {
		return err
	}
	if toolIdentityFromContext(ctx) != scope.identity {
		return forbidden("连接身份已变化")
	}
	return nil
}

func (scope *ToolScope) WithContext(ctx context.Context) (context.Context, error) {
	if scope == nil || scope.service == nil {
		return nil, scopeUnavailable()
	}
	if scope.mode != toolScopeConnector {
		return nil, invalid("仅受信连接器范围可注入检索上下文")
	}
	if err := scope.validateConnectorCall(ctx); err != nil {
		return nil, err
	}
	return context.WithValue(ctx, toolScopeContextKey{}, scope), nil
}

func connectorScopeFromContext(ctx context.Context) (*ToolScope, bool) {
	if ctx == nil {
		return nil, false
	}
	scope, ok := ctx.Value(toolScopeContextKey{}).(*ToolScope)
	return scope, ok && scope != nil && scope.mode == toolScopeConnector
}

func (scope *ToolScope) Libraries(ctx context.Context) ([]ToolLibrary, error) {
	if scope == nil || scope.service == nil || ctx == nil {
		return nil, scopeUnavailable()
	}
	switch scope.mode {
	case toolScopeWeb:
		if err := scope.validateWebCall(ctx); err != nil {
			return nil, err
		}
		return scope.service.webToolLibraries(ctx, scope)
	case toolScopeConnector:
		if err := scope.validateConnectorCall(ctx); err != nil {
			return nil, err
		}
		return scope.service.connectorToolLibraries(ctx, scope, true)
	default:
		return nil, scopeUnavailable()
	}
}

func (s *Service) webToolLibraries(ctx context.Context, scope *ToolScope) ([]ToolLibrary, error) {
	live, err := s.webToolBase(ctx, scope.actor, scope.webSpace)
	if err != nil {
		return nil, err
	}
	active := make(map[string]*toolLibraryBase)
	for id, upper := range scope.upper {
		current := live[id]
		if current == nil {
			continue
		}
		level := minLevel(current.access.Level, upper.access)
		if level == LevelNone {
			continue
		}
		spaces := make([]string, 0, len(current.spaces))
		for _, space := range current.spaces {
			if _, allowed := upper.spaces[space]; allowed {
				spaces = append(spaces, space)
			}
		}
		if len(spaces) == 0 {
			continue
		}
		copyBase := *current
		copyBase.access.Level = level
		copyBase.spaces = spaces
		active[id] = &copyBase
	}
	db, _, err := s.session(ctx, scope.actor)
	if err != nil {
		return nil, err
	}
	bases, err := s.enrichToolLibraries(ctx, db, active)
	if err != nil {
		return nil, err
	}
	out := make([]ToolLibrary, 0, len(bases))
	for _, base := range bases {
		out = append(out, webToolLibrary(base))
	}
	sortToolLibraries(out)
	return out, nil
}

func normalizeConnectorGrant(grant ToolGrant) (ToolGrant, error) {
	if !validToolIdentifier(grant.KBID, 256) || !validToolIdentifier(grant.GrantID, 256) ||
		grant.TenantID == 0 {
		return ToolGrant{}, invalid("连接器授权无效")
	}
	if grant.Kind != ToolGrantKindPersonal && grant.Kind != ToolGrantKindPublished {
		return ToolGrant{}, invalid("连接器授权类型无效")
	}
	allowedActions := make([]string, 0, len(toolActionOrder))
	for _, action := range toolActionOrder {
		allowedActions = append(allowedActions, action)
	}
	actions, err := normalizeOrdered(grant.Actions, allowedActions)
	if err != nil || len(actions) == 0 {
		return ToolGrant{}, invalid("连接器动作授权无效")
	}
	modes, err := normalizeOrdered(grant.Modes, toolModeOrder)
	if err != nil {
		return ToolGrant{}, invalid("连接器检索模式授权无效")
	}
	search := slices.Contains(actions, ToolActionSearchKnowledge)
	if search && len(modes) == 0 || !search && len(modes) > 0 {
		return ToolGrant{}, invalid("连接器检索动作与模式不一致")
	}
	if grant.AllowRerank && (!search || !slices.ContainsFunc(modes, func(mode string) bool {
		return mode != ToolModeLiteral
	})) {
		return ToolGrant{}, invalid("连接器重排授权无效")
	}
	if grant.Kind == ToolGrantKindPublished &&
		(slices.Contains(actions, ToolActionAddDocument) || slices.Contains(actions, ToolActionUpdateDocument)) {
		return ToolGrant{}, invalid("已发布库不允许写入授权")
	}
	grant.Actions = actions
	grant.Modes = modes
	return grant, nil
}

func connectorEmployeeRole(db *gorm.DB, actor Actor) (string, error) {
	var row struct {
		Role string
	}
	err := db.Table("tenant_members m").
		Joins("JOIN users u ON u.id=m.user_id AND u.tenant_id=m.tenant_id").
		Joins("JOIN tenants t ON t.id=m.tenant_id").
		Select("m.role").
		Where("m.user_id=? AND m.tenant_id=? AND m.status=? AND m.deleted_at IS NULL", actor.UserID, actor.TenantID, "active").
		Where("u.is_active=? AND u.deleted_at IS NULL", true).
		Where("t.status=? AND t.deleted_at IS NULL", "active").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", forbidden("员工成员状态无效")
	}
	return row.Role, err
}

func personalDelegator(role string) bool {
	return role == string(types.TenantRoleOwner) || role == string(types.TenantRoleAdmin) ||
		role == string(types.TenantRoleContributor)
}

func (s *Service) connectorToolLibraries(ctx context.Context, scope *ToolScope, restrict bool) ([]ToolLibrary, error) {
	ctx, err := scope.WithContext(ctx)
	if err != nil {
		return nil, err
	}
	resolved, err := scope.resolve(ctx)
	if err != nil {
		return nil, err
	}
	grants := make([]ToolGrant, 0, len(resolved))
	seenGrants := make(map[string]struct{}, len(resolved))
	for _, raw := range resolved {
		grant, err := normalizeConnectorGrant(raw)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seenGrants[grant.KBID]; duplicate {
			return nil, invalid("连接器授权包含重复知识库")
		}
		seenGrants[grant.KBID] = struct{}{}
		grants = append(grants, grant)
	}
	db, viewer, err := s.session(ctx, scope.actor)
	if err != nil {
		return nil, err
	}
	role, err := connectorEmployeeRole(db.WithContext(ctx), scope.actor)
	if err != nil {
		return nil, err
	}
	entries, decision, err := s.visible(db, viewer)
	if err != nil {
		return nil, err
	}
	live := make(map[string]toolLibraryBase, len(entries))
	for _, entry := range entries {
		live[entry.kb.ID] = toolLibraryBase{
			kb:         entry.kb,
			access:     decision.access(entry.kb),
			department: decision.depts[entry.kb.TenantID].Name,
		}
	}
	active := make(map[string]*toolLibraryBase)
	effective := make(map[string]ToolGrant)
	for _, grant := range grants {
		upper, bounded := scope.upper[grant.KBID]
		if restrict && !bounded {
			continue
		}
		base, visible := live[grant.KBID]
		known := restrict && bounded
		if !visible {
			if known || restrict {
				continue
			}
			return nil, forbidden("连接授权无效")
		}
		if !isDocumentLibrary(base.kb.Type) {
			continue
		}
		if grant.Kind == ToolGrantKindPersonal {
			eligible := base.kb.TenantID == scope.actor.TenantID && base.kb.CreatorID == scope.actor.UserID &&
				personalDelegator(role) && base.access.Level == LevelManage && grant.TenantID == scope.actor.TenantID
			if !eligible {
				if known || restrict {
					continue
				}
				return nil, forbidden("个人库授权无效")
			}
		} else {
			eligible := base.kb.TenantID != scope.actor.TenantID &&
				base.access.Level.AtLeast(LevelRead) &&
				(grant.TenantID == scope.actor.TenantID || grant.TenantID == base.kb.TenantID)
			if !eligible {
				if known || restrict || base.access.Level == LevelSearchOnly {
					continue
				}
				return nil, forbidden("已发布库授权无效")
			}
		}
		if bounded {
			if grant.GrantID != upper.grant.GrantID || grant.Kind != upper.grant.Kind {
				continue
			}
			grant.Actions = orderedIntersection(grant.Actions, upper.grant.Actions, toolActionOrder)
			grant.Modes = orderedIntersection(grant.Modes, upper.grant.Modes, toolModeOrder)
			grant.AllowRerank = grant.AllowRerank && upper.grant.AllowRerank
			if len(grant.Actions) == 0 {
				continue
			}
		}
		baseCopy := base
		active[grant.KBID] = &baseCopy
		effective[grant.KBID] = grant
	}
	bases, err := s.enrichToolLibraries(ctx, db, active)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(bases))
	for _, base := range bases {
		ids = append(ids, base.kb.ID)
	}
	writable, err := sharedPersonalLibraries(db.WithContext(ctx), ids)
	if err != nil {
		return nil, err
	}
	out := make([]ToolLibrary, 0, len(bases))
	for _, base := range bases {
		grant := effective[base.kb.ID]
		canWrite := grant.Kind == ToolGrantKindPersonal && personalDelegator(role) && !writable[base.kb.ID]
		out = append(out, connectorToolLibrary(base, grant, canWrite))
	}
	sortToolLibraries(out)
	return out, nil
}

func sharedPersonalLibraries(db *gorm.DB, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		KBID string `gorm:"column:kb_id"`
	}
	if err := db.Table("bank_kb_grants").Select("DISTINCT kb_id").Where("kb_id IN ?", ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.KBID] = true
	}
	migrator := db.Migrator()
	if !migrator.HasTable("kb_shares") || !migrator.HasTable("organizations") ||
		!migrator.HasTable("organization_tenant_members") {
		return out, nil
	}
	var shared []struct {
		KBID string `gorm:"column:kb_id"`
	}
	err := db.Table("kb_shares AS share").
		Joins("JOIN organizations org ON org.id=share.organization_id AND org.deleted_at IS NULL").
		Joins("JOIN organization_tenant_members member ON member.organization_id=share.organization_id AND member.tenant_id=share.source_tenant_id").
		Where("share.deleted_at IS NULL AND share.knowledge_base_id IN ?", ids).
		Select("DISTINCT share.knowledge_base_id AS kb_id").Scan(&shared).Error
	if err != nil {
		return nil, err
	}
	for _, row := range shared {
		out[row.KBID] = true
	}
	return out, nil
}
