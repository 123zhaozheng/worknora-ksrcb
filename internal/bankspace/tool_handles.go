package bankspace

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

const (
	DefaultToolHandleTTL    = 10 * time.Minute
	MaxToolHandleTTL        = 10 * time.Minute
	MaxToolHandleStateBytes = 64 * 1024
	MaxToolHandleBatch      = 200
)

type ToolHandleKind string

const (
	ToolHandleLibrary  ToolHandleKind = "library"
	ToolHandleDocument ToolHandleKind = "document"
	ToolHandleChunk    ToolHandleKind = "chunk"
	ToolHandleCursor   ToolHandleKind = "cursor"
)

type ToolHandleSpec struct {
	Kind             ToolHandleKind  `json:"kind"`
	KBID             string          `json:"kb_id,omitempty"`
	DocumentID       string          `json:"document_id,omitempty"`
	ChunkID          string          `json:"chunk_id,omitempty"`
	DocumentRevision int             `json:"document_revision,omitempty"`
	ContentRevision  int             `json:"content_revision,omitempty"`
	Version          string          `json:"version,omitempty"`
	Action           string          `json:"action,omitempty"`
	Mode             string          `json:"mode,omitempty"`
	State            json.RawMessage `json:"state,omitempty"`
}

type ToolHandle struct {
	Kind             ToolHandleKind  `json:"kind"`
	KBID             string          `json:"kb_id,omitempty"`
	DocumentID       string          `json:"document_id,omitempty"`
	ChunkID          string          `json:"chunk_id,omitempty"`
	DocumentRevision int             `json:"document_revision,omitempty"`
	ContentRevision  int             `json:"content_revision,omitempty"`
	Version          string          `json:"version,omitempty"`
	Action           string          `json:"action,omitempty"`
	Mode             string          `json:"mode,omitempty"`
	State            json.RawMessage `json:"state,omitempty"`
	ExpiresAt        time.Time       `json:"expires_at"`
}

type IssuedToolHandle struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ToolHandleBatchItem struct {
	Spec ToolHandleSpec `json:"spec"`
	TTL  time.Duration  `json:"ttl,omitempty"`
}

type storedToolHandle struct {
	Version   int            `json:"v"`
	Spec      ToolHandleSpec `json:"spec"`
	ExpiresAt time.Time      `json:"expires_at"`
}

type toolHandleBinding struct {
	Version        int            `json:"v"`
	ScopeMode      string         `json:"scope_mode"`
	ConnectionID   string         `json:"connection_id,omitempty"`
	Identity       toolIdentity   `json:"identity"`
	ActorTenantID  uint64         `json:"actor_tenant_id"`
	ActorUserID    string         `json:"actor_user_id"`
	GrantID        string         `json:"grant_id,omitempty"`
	GrantKind      string         `json:"grant_kind,omitempty"`
	GrantTenantID  uint64         `json:"grant_tenant_id,omitempty"`
	TargetTenantID uint64         `json:"target_tenant_id,omitempty"`
	Spaces         []string       `json:"spaces,omitempty"`
	AllowedActions []string       `json:"allowed_actions,omitempty"`
	AvailableModes []string       `json:"available_modes,omitempty"`
	DefaultMode    string         `json:"default_mode,omitempty"`
	ReadScope      string         `json:"read_scope,omitempty"`
	Availability   string         `json:"availability,omitempty"`
	AllowRerank    bool           `json:"allow_rerank,omitempty"`
	Spec           ToolHandleSpec `json:"spec"`
	ExpiresAt      string         `json:"expires_at"`
}

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToolToken() (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	return "th_" + base64.RawURLEncoding.EncodeToString(secret[:]), nil
}

func copyToolHandleSpec(spec ToolHandleSpec) ToolHandleSpec {
	if spec.State != nil {
		spec.State = append(json.RawMessage{}, spec.State...)
	}
	return spec
}

func normalizeToolHandleSpec(spec ToolHandleSpec) (ToolHandleSpec, error) {
	if spec.DocumentRevision < 0 || spec.ContentRevision < 0 {
		return ToolHandleSpec{}, invalid("资源版本无效")
	}
	optionalText := func(value string, limit int) bool {
		return utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit &&
			strings.IndexFunc(value, unicode.IsControl) == -1
	}
	if !optionalText(spec.Version, 256) {
		return ToolHandleSpec{}, invalid("资源版本无效")
	}
	if spec.Action != "" && !isKnownToolAction(spec.Action) {
		return ToolHandleSpec{}, invalid("工具动作无效")
	}
	if spec.Mode != "" && !isKnownToolMode(spec.Mode) {
		return ToolHandleSpec{}, invalid("检索模式无效")
	}
	if len(spec.State) > MaxToolHandleStateBytes {
		return ToolHandleSpec{}, invalid("句柄状态过大")
	}
	if len(spec.State) > 0 {
		if !json.Valid(spec.State) {
			return ToolHandleSpec{}, invalid("句柄状态无效")
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, spec.State); err != nil {
			return ToolHandleSpec{}, invalid("句柄状态无效")
		}
		spec.State = append(json.RawMessage{}, compact.Bytes()...)
	}
	switch spec.Kind {
	case ToolHandleLibrary:
		if !validToolIdentifier(spec.KBID, 256) || spec.DocumentID != "" || spec.ChunkID != "" ||
			spec.DocumentRevision != 0 || spec.ContentRevision != 0 || spec.Mode != "" {
			return ToolHandleSpec{}, invalid("知识库句柄参数无效")
		}
		if spec.Action != "" && spec.Action != ToolActionListDocuments && spec.Action != ToolActionSearchKnowledge &&
			spec.Action != ToolActionReadDocument {
			return ToolHandleSpec{}, invalid("知识库句柄动作无效")
		}
	case ToolHandleDocument:
		if !validToolIdentifier(spec.KBID, 256) || !validToolIdentifier(spec.DocumentID, 256) ||
			spec.ChunkID != "" || spec.ContentRevision != 0 || spec.Mode != "" {
			return ToolHandleSpec{}, invalid("文档句柄参数无效")
		}
		if spec.Action != "" && spec.Action != ToolActionListDocuments && spec.Action != ToolActionSearchKnowledge &&
			spec.Action != ToolActionReadDocument {
			return ToolHandleSpec{}, invalid("文档句柄动作无效")
		}
	case ToolHandleChunk:
		if !validToolIdentifier(spec.KBID, 256) || !validToolIdentifier(spec.DocumentID, 256) ||
			!validToolIdentifier(spec.ChunkID, 256) || spec.Mode != "" {
			return ToolHandleSpec{}, invalid("内容块句柄参数无效")
		}
		if spec.Action != "" && spec.Action != ToolActionReadDocument {
			return ToolHandleSpec{}, invalid("内容块句柄动作无效")
		}
		spec.Action = ToolActionReadDocument
	case ToolHandleCursor:
		if spec.KBID == "" {
			if spec.DocumentID != "" || spec.ChunkID != "" || spec.DocumentRevision != 0 ||
				spec.ContentRevision != 0 || spec.Action != "" || spec.Mode != "" {
				return ToolHandleSpec{}, invalid("游标参数无效")
			}
		} else if !validToolIdentifier(spec.KBID, 256) {
			return ToolHandleSpec{}, invalid("游标知识库无效")
		}
		if spec.DocumentID != "" && !validToolIdentifier(spec.DocumentID, 256) {
			return ToolHandleSpec{}, invalid("游标文档无效")
		}
		if spec.ChunkID != "" && (spec.DocumentID == "" || !validToolIdentifier(spec.ChunkID, 256)) {
			return ToolHandleSpec{}, invalid("游标内容块无效")
		}
		if len(spec.State) == 0 {
			return ToolHandleSpec{}, invalid("游标状态不能为空")
		}
	default:
		return ToolHandleSpec{}, invalid("句柄类型无效")
	}
	return spec, nil
}

func isKnownToolAction(action string) bool {
	for _, allowed := range toolActionOrder {
		if action == allowed {
			return true
		}
	}
	return false
}

func isKnownToolMode(mode string) bool {
	for _, allowed := range toolModeOrder {
		if mode == allowed {
			return true
		}
	}
	return false
}

func (scope *ToolScope) validateInvocation(ctx context.Context) error {
	switch scope.mode {
	case toolScopeWeb:
		return scope.validateWebCall(ctx)
	case toolScopeConnector:
		return scope.validateConnectorCall(ctx)
	default:
		return scopeUnavailable()
	}
}

func (scope *ToolScope) prepareHandleFromLibraries(
	ctx context.Context,
	spec ToolHandleSpec,
	expiresAt time.Time,
	libraries []ToolLibrary,
) (ToolHandleSpec, string, error) {
	normalized, err := normalizeToolHandleSpec(spec)
	if err != nil {
		return ToolHandleSpec{}, "", err
	}
	var library ToolLibrary
	var found bool
	if normalized.KBID != "" {
		for _, candidate := range libraries {
			if candidate.Library.ID == normalized.KBID {
				library = candidate
				found = true
				break
			}
		}
		if !found {
			return ToolHandleSpec{}, "", toolResourceUnavailable()
		}
	}
	if found {
		capability := library.Capability
		if normalized.Action != "" && !capability.AllowsAction(normalized.Action) {
			return ToolHandleSpec{}, "", toolResourceUnavailable()
		}
		if normalized.Mode != "" {
			if !capability.AllowsMode(normalized.Mode) {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
			if normalized.Action != "" && normalized.Action != ToolActionSearchKnowledge {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
			if normalized.Action == "" && !capability.AllowsAction(ToolActionSearchKnowledge) {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
		}
		switch normalized.Kind {
		case ToolHandleDocument:
			if normalized.Action == "" &&
				!capability.AllowsAction(ToolActionListDocuments) &&
				!capability.AllowsAction(ToolActionSearchKnowledge) &&
				!capability.AllowsAction(ToolActionReadDocument) {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
		case ToolHandleChunk:
			if capability.ReadScope != ToolReadScopeContext || !capability.AllowsAction(ToolActionReadDocument) {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
		case ToolHandleCursor:
			if normalized.Action == "" && normalized.Mode == "" &&
				len(capability.AllowedActions) == 0 {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
		}
	}
	if normalized.DocumentID != "" && found {
		if normalized.ChunkID == "" {
			document, err := scope.liveToolDocument(ctx, library, normalized.DocumentID)
			if err != nil {
				return ToolHandleSpec{}, "", err
			}
			if normalized.DocumentRevision != 0 && normalized.DocumentRevision != document.DocumentRevision {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
			normalized.DocumentRevision = document.DocumentRevision
		} else {
			chunk, err := scope.liveToolChunk(ctx, library, normalized.DocumentID, normalized.ChunkID)
			if err != nil {
				return ToolHandleSpec{}, "", err
			}
			if normalized.DocumentRevision != 0 && normalized.DocumentRevision != chunk.Document.DocumentRevision {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
			if normalized.ContentRevision != 0 && normalized.ContentRevision != chunk.ContentRevision {
				return ToolHandleSpec{}, "", toolResourceUnavailable()
			}
			normalized.DocumentRevision = chunk.Document.DocumentRevision
			normalized.ContentRevision = chunk.ContentRevision
		}
	}
	binding := toolHandleBinding{
		Version:       1,
		Identity:      scope.identity,
		ActorTenantID: scope.actor.TenantID,
		ActorUserID:   scope.actor.UserID,
		Spec:          normalized,
		ExpiresAt:     expiresAt.UTC().Format(time.RFC3339Nano),
	}
	if scope.mode == toolScopeWeb {
		binding.ScopeMode = "web"
	} else {
		binding.ScopeMode = "connector"
		binding.ConnectionID = scope.connectionID
	}
	if found {
		binding.GrantID = library.Grant.GrantID
		binding.GrantKind = library.Grant.Kind
		binding.GrantTenantID = library.Grant.TenantID
		binding.TargetTenantID = library.Library.TenantID
		binding.Spaces = cloneStrings(library.Capability.Spaces)
		binding.AllowedActions = cloneStrings(library.Capability.AllowedActions)
		binding.AvailableModes = cloneStrings(library.Capability.AvailableModes)
		binding.DefaultMode = library.Capability.DefaultMode
		binding.ReadScope = library.Capability.ReadScope
		binding.Availability = library.Capability.Availability
		binding.AllowRerank = library.Grant.AllowRerank
	}
	encoded, err := json.Marshal(binding)
	if err != nil {
		return ToolHandleSpec{}, "", scopeUnavailable()
	}
	return normalized, tokenDigest(string(encoded)), nil
}

func (scope *ToolScope) liveToolDocument(ctx context.Context, library ToolLibrary, documentID string) (retrievalDocument, error) {
	var document retrievalDocument
	day := types.BankDay(scope.service.now())
	err := readyDocumentsQuery(scope.service.db.WithContext(ctx), day, []string{library.Library.ID}).
		Where("k.id=? AND k.tenant_id=?", documentID, library.Library.TenantID).
		Select("k.id, k.knowledge_base_id, k.tenant_id, k.document_revision").
		Take(&document).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return retrievalDocument{}, toolResourceUnavailable()
	}
	if err != nil {
		return retrievalDocument{}, scopeUnavailable()
	}
	if document.ID != documentID || document.KnowledgeBaseID != library.Library.ID ||
		document.TenantID != library.Library.TenantID {
		return retrievalDocument{}, toolResourceUnavailable()
	}
	return document, nil
}

func (scope *ToolScope) liveToolChunk(
	ctx context.Context,
	library ToolLibrary,
	documentID, chunkID string,
) (struct {
	ChunkID         string
	ContentRevision int
	Document        retrievalDocument `gorm:"embedded"`
}, error) {
	var row struct {
		ChunkID         string
		ContentRevision int
		Document        retrievalDocument `gorm:"embedded"`
	}
	day := types.BankDay(scope.service.now())
	err := readyDocumentsQuery(scope.service.db.WithContext(ctx), day, []string{library.Library.ID}).
		Joins("JOIN chunks c ON "+readyRetrievalChunk).
		Where("c.id=? AND c.knowledge_id=? AND c.tenant_id=? AND c.knowledge_base_id=?",
			chunkID, documentID, library.Library.TenantID, library.Library.ID).
		Select("c.id AS chunk_id, c.content_revision, k.id, k.knowledge_base_id, k.tenant_id, k.document_revision").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, toolResourceUnavailable()
	}
	if err != nil {
		return row, scopeUnavailable()
	}
	if row.ChunkID != chunkID || row.Document.ID != documentID ||
		row.Document.KnowledgeBaseID != library.Library.ID || row.Document.TenantID != library.Library.TenantID {
		return row, toolResourceUnavailable()
	}
	return row, nil
}

func (scope *ToolScope) IssueHandle(ctx context.Context, spec ToolHandleSpec, ttl time.Duration) (IssuedToolHandle, error) {
	issued, err := scope.IssueHandles(ctx, []ToolHandleBatchItem{{Spec: spec, TTL: ttl}})
	if err != nil {
		return IssuedToolHandle{}, err
	}
	return issued[0], nil
}

func (scope *ToolScope) IssueHandles(ctx context.Context, items []ToolHandleBatchItem) ([]IssuedToolHandle, error) {
	if scope == nil || scope.service == nil || ctx == nil {
		return nil, scopeUnavailable()
	}
	if err := scope.validateInvocation(ctx); err != nil {
		return nil, err
	}
	if len(items) > MaxToolHandleBatch {
		return nil, invalid("批量签发句柄数量过多")
	}
	if len(items) == 0 {
		return []IssuedToolHandle{}, nil
	}
	libraries, err := scope.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	type preparedHandle struct {
		token     string
		digest    string
		spec      ToolHandleSpec
		binding   string
		expires   time.Time
		payload   string
		webRecord webToolHandle
	}
	prepared := make([]preparedHandle, 0, len(items))
	now := scope.service.now().UTC()
	for _, item := range items {
		ttl := item.TTL
		if ttl <= 0 {
			ttl = DefaultToolHandleTTL
		}
		if ttl > MaxToolHandleTTL {
			ttl = MaxToolHandleTTL
		}
		expires := now.Add(ttl)
		if scope.mode == toolScopeWeb && scope.webExpires.Before(expires) {
			expires = scope.webExpires
		}
		if !expires.After(now) {
			return nil, toolResourceUnavailable()
		}
		normalized, binding, err := scope.prepareHandleFromLibraries(ctx, item.Spec, expires, libraries)
		if err != nil {
			return nil, err
		}
		token, err := newToolToken()
		if err != nil {
			return nil, scopeUnavailable()
		}
		digest := tokenDigest(token)
		entry := preparedHandle{
			token: token, digest: digest, spec: copyToolHandleSpec(normalized), binding: binding, expires: expires,
		}
		switch scope.mode {
		case toolScopeWeb:
			entry.webRecord = webToolHandle{spec: entry.spec, binding: binding, expires: expires}
		case toolScopeConnector:
			payload, err := json.Marshal(storedToolHandle{Version: 1, Spec: normalized, ExpiresAt: expires})
			if err != nil {
				return nil, scopeUnavailable()
			}
			entry.payload = string(payload)
		default:
			return nil, scopeUnavailable()
		}
		prepared = append(prepared, entry)
	}
	switch scope.mode {
	case toolScopeWeb:
		scope.handleMu.Lock()
		for _, entry := range prepared {
			scope.webHandles[entry.digest] = entry.webRecord
		}
		scope.handleMu.Unlock()
	case toolScopeConnector:
		err := scope.service.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			for _, entry := range prepared {
				if err := tx.Exec(
					"INSERT INTO bank_tool_handles (digest, binding, payload, expires_at) VALUES (?, ?, ?, ?)",
					entry.digest, entry.binding, entry.payload, entry.expires,
				).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	default:
		return nil, scopeUnavailable()
	}
	out := make([]IssuedToolHandle, 0, len(prepared))
	for _, entry := range prepared {
		out = append(out, IssuedToolHandle{Token: entry.token, ExpiresAt: entry.expires})
	}
	return out, nil
}

func (scope *ToolScope) ResolveHandle(ctx context.Context, token string) (ToolHandle, error) {
	if scope == nil || scope.service == nil || ctx == nil ||
		!validToolIdentifier(token, 256) {
		return ToolHandle{}, toolResourceUnavailable()
	}
	if err := scope.validateInvocation(ctx); err != nil {
		return ToolHandle{}, err
	}
	now := scope.service.now().UTC()
	digest := tokenDigest(token)
	var spec ToolHandleSpec
	var binding string
	var expires time.Time
	switch scope.mode {
	case toolScopeWeb:
		scope.handleMu.RLock()
		record, ok := scope.webHandles[digest]
		scope.handleMu.RUnlock()
		if !ok || !record.expires.After(now) || !scope.webExpires.After(now) {
			if ok {
				scope.handleMu.Lock()
				delete(scope.webHandles, digest)
				scope.handleMu.Unlock()
			}
			return ToolHandle{}, toolResourceUnavailable()
		}
		spec, binding, expires = copyToolHandleSpec(record.spec), record.binding, record.expires
	case toolScopeConnector:
		var row struct {
			Digest    string
			Binding   string
			Payload   string
			ExpiresAt time.Time
		}
		err := scope.service.db.WithContext(ctx).Table("bank_tool_handles").
			Select("digest, binding, payload, expires_at").
			Where("digest=?", digest).
			Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ToolHandle{}, toolResourceUnavailable()
		}
		if err != nil {
			return ToolHandle{}, scopeUnavailable()
		}
		if row.Digest != digest || !row.ExpiresAt.After(now) {
			return ToolHandle{}, toolResourceUnavailable()
		}
		var envelope storedToolHandle
		if err := json.Unmarshal([]byte(row.Payload), &envelope); err != nil || envelope.Version != 1 ||
			!envelope.ExpiresAt.After(now) {
			return ToolHandle{}, toolResourceUnavailable()
		}
		spec, binding, expires = envelope.Spec, row.Binding, envelope.ExpiresAt
	default:
		return ToolHandle{}, scopeUnavailable()
	}
	libraries, err := scope.Libraries(ctx)
	if err != nil {
		return ToolHandle{}, err
	}
	normalized, expectedBinding, err := scope.prepareHandleFromLibraries(ctx, spec, expires, libraries)
	if err != nil {
		return ToolHandle{}, err
	}
	if len(binding) != len(expectedBinding) ||
		subtle.ConstantTimeCompare([]byte(binding), []byte(expectedBinding)) != 1 {
		return ToolHandle{}, toolResourceUnavailable()
	}
	return ToolHandle{
		Kind:             normalized.Kind,
		KBID:             normalized.KBID,
		DocumentID:       normalized.DocumentID,
		ChunkID:          normalized.ChunkID,
		DocumentRevision: normalized.DocumentRevision,
		ContentRevision:  normalized.ContentRevision,
		Version:          normalized.Version,
		Action:           normalized.Action,
		Mode:             normalized.Mode,
		State:            append(json.RawMessage{}, normalized.State...),
		ExpiresAt:        expires,
	}, nil
}
