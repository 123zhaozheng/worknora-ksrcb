package bankconnector

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Fifty fully populated policies are about 11 KiB compact; 32 KiB leaves
// bounded room for whitespace and escaped names without accepting unbounded bodies.
const maxV2ConnectionBodyBytes = 32 << 10

var (
	v2PolicyActions = []string{
		"list_documents",
		"search_knowledge",
		"read_document",
		"add_document",
		"update_document",
	}
	v2PolicyModes = []string{"hybrid", "semantic", "keyword", "literal"}
)

type legacyCreateConnectionRequest struct {
	App   string   `json:"app_name"`
	KBs   []string `json:"kb_ids"`
	Tools []string `json:"tools"`
}

type createConnectionV2Request struct {
	SchemaVersion int           `json:"schema_version"`
	App           string        `json:"app_name"`
	Libraries     []GrantPolicy `json:"libraries"`
}

type catalogLibraryV2 struct {
	KBID            string   `json:"kb_id"`
	Title           string   `json:"title"`
	Kind            string   `json:"kind"`
	ReadOnly        bool     `json:"read_only,omitempty"`
	SchemaVersion   int      `json:"schema_version"`
	AllowedActions  []string `json:"allowed_actions"`
	AvailableModes  []string `json:"available_modes"`
	RerankAvailable bool     `json:"rerank_available"`
}

type connectionLibraryV2 struct {
	KBID            string   `json:"kb_id"`
	Title           string   `json:"title"`
	Kind            string   `json:"kind"`
	ReadOnly        bool     `json:"read_only,omitempty"`
	Actions         []string `json:"actions"`
	Modes           []string `json:"modes"`
	AllowRerank     bool     `json:"allow_rerank"`
	AllowedActions  []string `json:"allowed_actions"`
	AvailableModes  []string `json:"available_modes"`
	RerankAvailable bool     `json:"rerank_available"`
}

type connectionReceiptV2 struct {
	SchemaVersion int                   `json:"schema_version"`
	ID            string                `json:"id"`
	AppName       string                `json:"app_name"`
	Libraries     []connectionLibraryV2 `json:"libraries"`
	ExpiresAt     time.Time             `json:"expires_at"`
	RevokedAt     *time.Time            `json:"revoked_at,omitempty"`
}

func skipJSONValue(decoder *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return true
	}
	switch delimiter {
	case '{':
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return false
			}
			if _, ok := keyToken.(string); !ok {
				return false
			}
			if !skipJSONValue(decoder, depth+1) {
				return false
			}
		}
		closing, err := decoder.Token()
		return err == nil && closing == json.Delim('}')
	case '[':
		for decoder.More() {
			if !skipJSONValue(decoder, depth+1) {
				return false
			}
		}
		closing, err := decoder.Token()
		return err == nil && closing == json.Delim(']')
	default:
		return false
	}
}

func validatePolicyJSONObject(decoder *json.Decoder) bool {
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}
	allowed := map[string]bool{"kb_id": true, "actions": true, "modes": true, "allow_rerank": true}
	seen := make(map[string]bool)
	for decoder.More() {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || !allowed[key] || seen[key] {
			return false
		}
		seen[key] = true
		if !skipJSONValue(decoder, 0) {
			return false
		}
	}
	closing, err := decoder.Token()
	return err == nil && closing == json.Delim('}')
}

func validateConnectionJSONShape(raw []byte, v2 bool) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}
	allowed := map[string]bool{"app_name": true}
	if v2 {
		allowed["schema_version"] = true
		allowed["libraries"] = true
	} else {
		allowed["kb_ids"] = true
		allowed["tools"] = true
	}
	seen := make(map[string]bool)
	for decoder.More() {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || !allowed[key] || seen[key] {
			return false
		}
		seen[key] = true
		if v2 && key == "libraries" {
			arrayToken, err := decoder.Token()
			if err != nil || arrayToken != json.Delim('[') {
				return false
			}
			for decoder.More() {
				if !validatePolicyJSONObject(decoder) {
					return false
				}
			}
			closing, err := decoder.Token()
			if err != nil || closing != json.Delim(']') {
				return false
			}
			continue
		}
		if !skipJSONValue(decoder, 0) {
			return false
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return false
	}
	_, err = decoder.Token()
	return errors.Is(err, io.EOF)
}

func decodeCreateConnection(c *gin.Context) (legacyCreateConnectionRequest, *createConnectionV2Request, error) {
	var legacy legacyCreateConnectionRequest
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, maxV2ConnectionBodyBytes)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return legacy, nil, invalid
	}
	var probe struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return legacy, nil, invalid
	}
	decode := func(dst any) bool {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(dst) != nil {
			return false
		}
		return errors.Is(decoder.Decode(new(any)), io.EOF)
	}
	if probe.SchemaVersion != nil && *probe.SchemaVersion == ConnectorSchemaVersionV2 {
		var request createConnectionV2Request
		if !validateConnectionJSONShape(raw, true) || !decode(&request) ||
			request.SchemaVersion != ConnectorSchemaVersionV2 {
			return legacy, nil, invalid
		}
		return legacy, &request, nil
	}
	if len(raw) > 8192 || !validateConnectionJSONShape(raw, false) || !decode(&legacy) {
		return legacy, nil, invalid
	}
	return legacy, nil, nil
}

func policyWritesDraft(policy GrantPolicy) bool {
	return policy.AllowsAction("add_document") || policy.AllowsAction("update_document")
}

func (s *Store) connectV2(
	ctx context.Context,
	o owner,
	name string,
	policies []GrantPolicy,
) (connectionReceiptV2, string, error) {
	if !s.v2Wired() || !bounded(name, 40) || len(policies) == 0 || len(policies) > maxConnectionLibraries {
		return connectionReceiptV2{}, "", invalid
	}
	normalized := make([]GrantPolicy, 0, len(policies))
	seen := make(map[string]bool, len(policies))
	for _, raw := range policies {
		policy, err := NormalizeGrantPolicy(raw)
		if err != nil {
			return connectionReceiptV2{}, "", err
		}
		if seen[policy.KBID] {
			return connectionReceiptV2{}, "", invalid
		}
		seen[policy.KBID] = true
		normalized = append(normalized, policy)
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return connectionReceiptV2{}, "", err
	}
	token := "bkg_" + hex.EncodeToString(secret[:])
	now := time.Now().UTC()
	parent := connection{
		ID:        uuid.NewString(),
		TenantID:  o.tenant,
		UserID:    o.user,
		AppName:   name,
		Tools:     ConnectorV2ToolsMarker,
		TokenHash: hash(token),
		ExpiresAt: now.Add(7 * 24 * time.Hour),
	}
	type preparedLibrary struct {
		policy GrantPolicy
		kind   string
	}
	prepared := make([]preparedLibrary, 0, len(normalized))
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, ok := bankspace.WebActor(ctx)
		if !ok || a.UserID != o.user || a.TenantID != o.tenant {
			return denied
		}
		var userID string
		if err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("id=? AND tenant_id=?", o.user, o.tenant).Row().Scan(&userID); err != nil {
			return err
		}
		var active, legacy int64
		if err := tx.Model(&connection{}).
			Where("tenant_id=? AND user_id=? AND revoked_at IS NULL AND expires_at>?", o.tenant, o.user, now).
			Count(&active).Error; err != nil {
			return err
		}
		if err := tx.Model(&grant{}).
			Where("tenant_id=? AND user_id=? AND connection_id IS NULL AND revoked_at IS NULL AND expires_at>?", o.tenant, o.user, now).
			Count(&legacy).Error; err != nil {
			return err
		}
		if active+legacy >= 100 {
			return invalid
		}
		for _, policy := range normalized {
			kind := ""
			personalAllowed, err := permitted(tx, o, policy.KBID)
			if err != nil {
				return err
			}
			if personalAllowed {
				kind = "personal"
				readOnly, err := personalReadOnly(tx, policy.KBID)
				if err != nil {
					return err
				}
				if readOnly && policyWritesDraft(policy) {
					return denied
				}
			} else {
				sharedAllowed, err := s.shared(tx, o, policy.KBID)
				if err != nil {
					return err
				}
				if !sharedAllowed {
					return denied
				}
				kind = "published"
			}
			if err := validateGrantPolicyForScope(policy, kind); err != nil {
				return err
			}
			prepared = append(prepared, preparedLibrary{policy: policy, kind: kind})
		}
		if err := tx.Create(&parent).Error; err != nil {
			return err
		}
		if err := MarkConnectionV2(tx, parent.ID); err != nil {
			return err
		}
		for _, item := range prepared {
			id := uuid.NewString()
			connectionID := parent.ID
			child := grant{
				ScopeKind:    item.kind,
				ID:           id,
				TenantID:     o.tenant,
				UserID:       o.user,
				KBID:         item.policy.KBID,
				AppName:      name,
				Tools:        ConnectorV2ToolsMarker,
				TokenHash:    hash(childToken(token, id)),
				ExpiresAt:    parent.ExpiresAt,
				ConnectionID: &connectionID,
			}
			if err := tx.Create(&child).Error; err != nil {
				return err
			}
			if err := SaveGrantPolicy(tx, child.ID, item.policy); err != nil {
				return err
			}
		}
		return event(tx, parent.ID, "issue")
	})
	if err != nil {
		return connectionReceiptV2{}, "", err
	}
	receipt, err := s.connectionV2ReceiptByID(ctx, o, parent.ID)
	if err != nil {
		return connectionReceiptV2{}, "", err
	}
	return receipt, token, nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return slices.Clone(values)
}

func (s *Store) previewToolGrants(rows []Library, o owner) []bankspace.ToolGrant {
	grants := make([]bankspace.ToolGrant, 0, len(rows))
	for _, library := range rows {
		actions := append([]string(nil), v2PolicyActions...)
		if library.Kind == "published" {
			actions = actions[:3]
		}
		grants = append(grants, bankspace.ToolGrant{
			KBID:        library.KBID,
			GrantID:     "preview-" + library.KBID,
			Kind:        library.Kind,
			TenantID:    o.tenant,
			Actions:     actions,
			Modes:       append([]string(nil), v2PolicyModes...),
			AllowRerank: true,
		})
	}
	return grants
}

func (s *Store) librariesV2(ctx context.Context, o owner) ([]catalogLibraryV2, error) {
	rows, err := s.libraries(ctx, o)
	if err != nil {
		return nil, err
	}
	out := make([]catalogLibraryV2, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	role, err := employeeRole(s.db.WithContext(ctx), o)
	if errors.Is(err, denied) {
		for _, library := range rows {
			out = append(out, catalogLibraryV2{
				KBID: library.KBID, Title: library.Title, Kind: library.Kind, ReadOnly: library.ReadOnly,
				SchemaVersion: ConnectorSchemaVersionV2, AllowedActions: []string{}, AvailableModes: []string{},
			})
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	actor := bankspace.Actor{TenantID: o.tenant, UserID: o.user}
	previewConnectionID := uuid.NewString()
	bound := connectorToolContext(ctx, actor, previewConnectionID, role)
	grants := s.previewToolGrants(rows, o)
	resolve := func(context.Context) ([]bankspace.ToolGrant, error) {
		return grants, nil
	}
	scope, err := s.space.NewConnectorToolScope(bound, actor, previewConnectionID, resolve)
	var libraries []bankspace.ToolLibrary
	if err != nil {
		if errors.Is(err, bankspace.ErrForbidden) || errors.Is(err, bankspace.ErrNotFound) || errors.Is(err, denied) {
			libraries = nil
		} else {
			return nil, err
		}
	} else {
		libraries, err = scope.Libraries(bound)
		if err != nil {
			if !errors.Is(err, bankspace.ErrForbidden) && !errors.Is(err, bankspace.ErrNotFound) && !errors.Is(err, denied) {
				return nil, err
			}
			libraries = nil
		}
	}
	live := make(map[string]bankspace.ToolLibrary, len(libraries))
	for _, library := range libraries {
		live[library.KBID()] = library
	}
	for _, library := range rows {
		entry := catalogLibraryV2{
			KBID: library.KBID, Title: library.Title, Kind: library.Kind, ReadOnly: library.ReadOnly,
			SchemaVersion: ConnectorSchemaVersionV2, AllowedActions: []string{}, AvailableModes: []string{},
		}
		if current, ok := live[library.KBID]; ok {
			entry.AllowedActions = nonNilStrings(current.Capability.AllowedActions)
			entry.AvailableModes = nonNilStrings(current.Capability.AvailableModes)
			entry.RerankAvailable = current.RerankAllowed()
		}
		out = append(out, entry)
	}
	return out, nil
}

type connectionChildMeta struct {
	GrantID      string
	ConnectionID string
	KBID         string
	ScopeKind    string
	Name         string
	ReadOnly     bool
}

func (s *Store) connectionChildren(db *gorm.DB, ids []string) ([]connectionChildMeta, error) {
	if len(ids) == 0 {
		return []connectionChildMeta{}, nil
	}
	var rows []connectionChildMeta
	err := db.Table("bank_connector_grants g").
		Joins("LEFT JOIN knowledge_bases b ON b.id=g.kb_id").
		Where("g.connection_id IN ?", ids).
		Select("g.id AS grant_id, g.connection_id, g.kb_id, g.scope_kind, COALESCE(b.name,'') AS name, (g.scope_kind='personal' AND (" + sharedPersonalSQL + ")) AS read_only").
		Order("g.connection_id, g.kb_id, g.id").Scan(&rows).Error
	return rows, err
}

func (s *Store) connectionReceiptV2(
	ctx context.Context,
	parent connection,
	children []connectionChildMeta,
) (connectionReceiptV2, error) {
	db := s.db.WithContext(ctx)
	intents, err := LoadConnectionGrantIntents(db, parent.ID)
	if err != nil {
		return connectionReceiptV2{}, err
	}
	if len(intents) != len(children) {
		return connectionReceiptV2{}, errors.New("v2 connector policy is incomplete")
	}
	byGrant := make(map[string]connectionChildMeta, len(children))
	for _, child := range children {
		byGrant[child.GrantID] = child
	}
	live := map[string]bankspace.ToolLibrary{}
	if parent.RevokedAt == nil && parent.ExpiresAt.After(time.Now().UTC()) {
		live, err = s.liveV2Libraries(ctx, parent)
		if err != nil {
			return connectionReceiptV2{}, err
		}
	}
	receipt := connectionReceiptV2{
		SchemaVersion: ConnectorSchemaVersionV2,
		ID:            parent.ID,
		AppName:       parent.AppName,
		Libraries:     make([]connectionLibraryV2, 0, len(intents)),
		ExpiresAt:     parent.ExpiresAt,
		RevokedAt:     parent.RevokedAt,
	}
	for _, intent := range intents {
		meta, ok := byGrant[intent.GrantID]
		if !ok || meta.ConnectionID != parent.ID || meta.KBID != intent.Policy.KBID || meta.ScopeKind != intent.ScopeKind {
			return connectionReceiptV2{}, errors.New("v2 connector grant does not match its policy")
		}
		policy := intent.Policy
		entry := connectionLibraryV2{
			KBID:            policy.KBID,
			Title:           meta.Name,
			Kind:            intent.ScopeKind,
			ReadOnly:        meta.ReadOnly,
			Actions:         nonNilStrings(policy.Actions),
			Modes:           nonNilStrings(policy.Modes),
			AllowRerank:     policy.AllowRerank,
			AllowedActions:  []string{},
			AvailableModes:  []string{},
			RerankAvailable: false,
		}
		if current, ok := live[policy.KBID]; ok &&
			current.Grant.GrantID == intent.GrantID && current.Grant.Kind == intent.ScopeKind {
			entry.AllowedActions = nonNilStrings(current.Capability.AllowedActions)
			entry.AvailableModes = nonNilStrings(current.Capability.AvailableModes)
			entry.RerankAvailable = current.RerankAllowed()
		}
		receipt.Libraries = append(receipt.Libraries, entry)
	}
	return receipt, nil
}

func (s *Store) connectionV2ReceiptByID(ctx context.Context, o owner, id string) (connectionReceiptV2, error) {
	db := s.db.WithContext(ctx)
	var parent connection
	err := db.Where("id=? AND tenant_id=? AND user_id=?", id, o.tenant, o.user).Take(&parent).Error
	if err != nil {
		return connectionReceiptV2{}, err
	}
	rows, err := s.connectionChildren(db, []string{parent.ID})
	if err != nil {
		return connectionReceiptV2{}, err
	}
	return s.connectionReceiptV2(ctx, parent, rows)
}

func (s *Store) allConnectionsV2(ctx context.Context, o owner) ([]any, error) {
	db := s.db.WithContext(ctx)
	var rows []connection
	if err := db.Where("tenant_id=? AND user_id=?", o.tenant, o.user).
		Order("CASE WHEN revoked_at IS NULL THEN 0 ELSE 1 END, expires_at DESC").
		Limit(200).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	v2 := make(map[string]bool)
	if len(ids) > 0 {
		var markers []connectionV2Row
		if err := db.Where("connection_id IN ? AND schema_version=?", ids, ConnectorSchemaVersionV2).
			Find(&markers).Error; err != nil {
			return nil, err
		}
		for _, marker := range markers {
			v2[marker.ConnectionID] = true
		}
	}
	children, err := s.connectionChildren(db, ids)
	if err != nil {
		return nil, err
	}
	byConnection := make(map[string][]connectionChildMeta)
	for _, child := range children {
		byConnection[child.ConnectionID] = append(byConnection[child.ConnectionID], child)
	}
	out := make([]any, 0, len(rows)+1)
	for _, parent := range rows {
		if v2[parent.ID] {
			receipt, err := s.connectionReceiptV2(ctx, parent, byConnection[parent.ID])
			if err != nil {
				return nil, err
			}
			out = append(out, receipt)
			continue
		}
		libraries := make([]Library, 0, len(byConnection[parent.ID]))
		for _, child := range byConnection[parent.ID] {
			libraries = append(libraries, Library{
				KBID: child.KBID, Title: child.Name, Kind: child.ScopeKind, ReadOnly: child.ReadOnly,
			})
		}
		out = append(out, ConnectionReceipt{
			ID: parent.ID, AppName: parent.AppName, Tools: splitTools(parent.Tools),
			Libraries: libraries, ExpiresAt: parent.ExpiresAt, RevokedAt: parent.RevokedAt,
		})
	}
	legacy, err := s.list(ctx, o)
	if err != nil {
		return nil, err
	}
	for _, g := range legacy {
		kind := g.ScopeKind
		if kind == "" {
			kind = "personal"
		}
		var library Library
		if err := db.Table("knowledge_bases b").Where("b.id=?", g.KBID).
			Select("b.name AS title, (" + sharedPersonalSQL + ") AS read_only").Scan(&library).Error; err != nil {
			return nil, err
		}
		library.KBID, library.Kind = g.KBID, kind
		library.ReadOnly = kind == "personal" && library.ReadOnly
		out = append(out, ConnectionReceipt{
			ID: g.ID, AppName: g.AppName, Tools: g.Tools, Libraries: []Library{library},
			ExpiresAt: g.ExpiresAt, RevokedAt: g.RevokedAt, Legacy: true,
		})
	}
	return out, nil
}
