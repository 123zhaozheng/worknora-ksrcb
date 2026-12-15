package bankconnector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ConnectorSchemaVersionV2 = 2
	// ConnectorV2ToolsMarker occupies legacy parent and child tools columns.
	// Older binaries do not recognize it, so they fail closed instead of
	// inheriting capabilities from v2 policies.
	ConnectorV2ToolsMarker = "schema_version=2"
)

var (
	grantPolicyActionsV2 = []string{
		"list_documents",
		"search_knowledge",
		"read_document",
		"add_document",
		"update_document",
	}
	grantPolicyModesV2 = []string{"hybrid", "semantic", "keyword", "literal"}
)

// GrantPolicy is the frozen JSON intent for one v2 child grant.
type GrantPolicy struct {
	KBID        string   `json:"kb_id"`
	Actions     []string `json:"actions"`
	Modes       []string `json:"modes"`
	AllowRerank bool     `json:"allow_rerank"`
}

// NormalizeGrantPolicy validates the first v2 release rules and returns a
// canonical copy with deterministic action and mode order. Empty modes are
// represented as []string{}, never nil.
func NormalizeGrantPolicy(policy GrantPolicy) (GrantPolicy, error) {
	if !canonical(policy.KBID) {
		return GrantPolicy{}, fmt.Errorf("%w: invalid grant policy kb_id", invalid)
	}
	if len(policy.Actions) == 0 {
		return GrantPolicy{}, fmt.Errorf("%w: grant policy actions are required", invalid)
	}
	actionSet := make(map[string]bool, len(policy.Actions))
	for _, action := range policy.Actions {
		if actionSet[action] || !slices.Contains(grantPolicyActionsV2, action) {
			return GrantPolicy{}, fmt.Errorf("%w: unsupported grant policy action", invalid)
		}
		actionSet[action] = true
	}
	modeSet := make(map[string]bool, len(policy.Modes))
	for _, mode := range policy.Modes {
		if modeSet[mode] || !slices.Contains(grantPolicyModesV2, mode) {
			return GrantPolicy{}, fmt.Errorf("%w: unsupported grant policy mode", invalid)
		}
		modeSet[mode] = true
	}
	searching := actionSet["search_knowledge"]
	if searching && len(modeSet) == 0 {
		return GrantPolicy{}, fmt.Errorf("%w: search_knowledge requires modes", invalid)
	}
	if !searching && len(modeSet) != 0 {
		return GrantPolicy{}, fmt.Errorf("%w: modes require search_knowledge", invalid)
	}
	if policy.AllowRerank && (!searching || !(modeSet["hybrid"] || modeSet["semantic"] || modeSet["keyword"])) {
		return GrantPolicy{}, fmt.Errorf("%w: rerank requires an authorized indexed mode", invalid)
	}
	normalized := GrantPolicy{
		KBID:        policy.KBID,
		Actions:     make([]string, 0, len(actionSet)),
		Modes:       make([]string, 0, len(modeSet)),
		AllowRerank: policy.AllowRerank,
	}
	for _, action := range grantPolicyActionsV2 {
		if actionSet[action] {
			normalized.Actions = append(normalized.Actions, action)
		}
	}
	for _, mode := range grantPolicyModesV2 {
		if modeSet[mode] {
			normalized.Modes = append(normalized.Modes, mode)
		}
	}
	return normalized, nil
}

// Validate checks the first v2 release policy rules.
func (policy GrantPolicy) Validate() error {
	_, err := NormalizeGrantPolicy(policy)
	return err
}

// AllowsAction reports whether the policy explicitly selected action.
func (policy GrantPolicy) AllowsAction(action string) bool {
	return slices.Contains(policy.Actions, action)
}

// AllowsMode reports whether the policy explicitly selected mode.
func (policy GrantPolicy) AllowsMode(mode string) bool {
	return slices.Contains(policy.Modes, mode)
}

// ParseGrantPolicy strictly decodes one policy JSON object, rejects unknown
// fields and trailing values, and returns its canonical validated form.
func ParseGrantPolicy(raw []byte) (GrantPolicy, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy GrantPolicy
	if err := decoder.Decode(&policy); err != nil {
		return GrantPolicy{}, fmt.Errorf("%w: invalid grant policy JSON", invalid)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return GrantPolicy{}, fmt.Errorf("%w: invalid grant policy JSON", invalid)
	}
	return NormalizeGrantPolicy(policy)
}

func validateGrantPolicyForScope(policy GrantPolicy, scopeKind string) error {
	switch scopeKind {
	case "personal":
		return nil
	case "published":
		if policy.AllowsAction("add_document") || policy.AllowsAction("update_document") {
			return fmt.Errorf("%w: published grants cannot write drafts", invalid)
		}
		return nil
	default:
		return fmt.Errorf("%w: invalid grant policy scope", invalid)
	}
}

type connectionV2Row struct {
	ConnectionID  string `gorm:"column:connection_id;primaryKey"`
	SchemaVersion int    `gorm:"column:schema_version"`
}

func (connectionV2Row) TableName() string { return "bank_connector_connection_v2" }

type grantPolicyRow struct {
	GrantID       string `gorm:"column:grant_id;primaryKey"`
	SchemaVersion int    `gorm:"column:schema_version"`
	Policy        string `gorm:"column:policy"`
}

func (grantPolicyRow) TableName() string { return "bank_connector_grant_policies" }

// GrantIntent is one persisted v2 per-library authorization intent.
type GrantIntent struct {
	GrantID   string      `json:"grant_id"`
	ScopeKind string      `json:"scope_kind"`
	Policy    GrantPolicy `json:"policy"`
}

func connectorTx(db *gorm.DB, run func(*gorm.DB) error) error {
	if db == nil || db.Statement == nil {
		return errors.New("connector database unavailable")
	}
	if _, ok := db.Statement.ConnPool.(gorm.TxCommitter); ok {
		return run(db)
	}
	return db.Transaction(run)
}

// MarkConnectionV2 records the parent protocol marker and replaces legacy
// tools strings on the parent and its existing children with the v2 marker.
// It is idempotent and joins the caller's transaction when one is supplied.
func MarkConnectionV2(tx *gorm.DB, connectionID string) error {
	if !canonical(connectionID) {
		return fmt.Errorf("%w: invalid v2 connection id", invalid)
	}
	return connectorTx(tx, func(tx *gorm.DB) error {
		update := tx.Table("bank_connector_connections").
			Where("id = ?", connectionID).
			Update("tools", ConnectorV2ToolsMarker)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return fmt.Errorf("%w: v2 connection not found", invalid)
		}
		marker := connectionV2Row{ConnectionID: connectionID, SchemaVersion: ConnectorSchemaVersionV2}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "connection_id"}},
			DoNothing: true,
		}).Create(&marker).Error; err != nil {
			return err
		}
		return tx.Table("bank_connector_grants").
			Where("connection_id = ?", connectionID).
			Update("tools", ConnectorV2ToolsMarker).Error
	})
}

// SaveGrantPolicy validates and persists one child policy intent. The child
// grant must belong to the same owner as a parent marked schema v2, and its
// KB must match the policy. Published grants cannot carry write actions.
// Legacy grants without a connection_id or v2 marker are rejected.
func SaveGrantPolicy(tx *gorm.DB, grantID string, policy GrantPolicy) error {
	if !canonical(grantID) {
		return fmt.Errorf("%w: invalid grant id", invalid)
	}
	normalized, err := NormalizeGrantPolicy(policy)
	if err != nil {
		return err
	}
	return connectorTx(tx, func(tx *gorm.DB) error {
		var child struct {
			ID           string  `gorm:"column:id"`
			TenantID     uint64  `gorm:"column:tenant_id"`
			UserID       string  `gorm:"column:user_id"`
			KBID         string  `gorm:"column:kb_id"`
			ScopeKind    string  `gorm:"column:scope_kind"`
			ConnectionID *string `gorm:"column:connection_id"`
		}
		err := tx.Table("bank_connector_grants").
			Select("id, tenant_id, user_id, kb_id, scope_kind, connection_id").
			Where("id = ?", grantID).Take(&child).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: child grant not found", invalid)
		}
		if err != nil {
			return err
		}
		if child.ConnectionID == nil {
			return fmt.Errorf("%w: v2 policy requires a parent connection", invalid)
		}
		var parent struct {
			ID       string `gorm:"column:id"`
			TenantID uint64 `gorm:"column:tenant_id"`
			UserID   string `gorm:"column:user_id"`
		}
		err = tx.Table("bank_connector_connections c").
			Joins("JOIN bank_connector_connection_v2 v ON v.connection_id = c.id AND v.schema_version = ?", ConnectorSchemaVersionV2).
			Select("c.id, c.tenant_id, c.user_id").
			Where("c.id = ?", *child.ConnectionID).Take(&parent).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: parent connection is not schema v2", invalid)
		}
		if err != nil {
			return err
		}
		if parent.TenantID != child.TenantID || parent.UserID != child.UserID {
			return fmt.Errorf("%w: grant owner does not match connection", invalid)
		}
		if normalized.KBID != child.KBID {
			return fmt.Errorf("%w: grant policy kb_id does not match child grant", invalid)
		}
		if err := validateGrantPolicyForScope(normalized, child.ScopeKind); err != nil {
			return err
		}
		raw, err := json.Marshal(normalized)
		if err != nil {
			return err
		}
		if err := tx.Table("bank_connector_connections").
			Where("id = ?", parent.ID).
			Update("tools", ConnectorV2ToolsMarker).Error; err != nil {
			return err
		}
		update := tx.Table("bank_connector_grants").
			Where("id = ?", grantID).
			Update("tools", ConnectorV2ToolsMarker)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return fmt.Errorf("%w: child grant not found", invalid)
		}
		row := grantPolicyRow{GrantID: grantID, SchemaVersion: ConnectorSchemaVersionV2, Policy: string(raw)}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "grant_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"schema_version": ConnectorSchemaVersionV2,
				"policy":         string(raw),
			}),
		}).Create(&row).Error
	})
}

// IsV2Connection reports whether the parent connection carries the v2 marker.
func IsV2Connection(tx *gorm.DB, connectionID string) (bool, error) {
	if tx == nil || tx.Statement == nil {
		return false, errors.New("connector database unavailable")
	}
	if !canonical(connectionID) {
		return false, nil
	}
	var count int64
	err := tx.Table("bank_connector_connection_v2").
		Where("connection_id = ? AND schema_version = ?", connectionID, ConnectorSchemaVersionV2).
		Count(&count).Error
	return count > 0, err
}

// LoadGrantPolicy returns one persisted policy. A missing row means legacy or
// unprovisioned intent and carries zero authority. A corrupt policy, missing
// v2 parent marker, or key mismatch is an error and must fail closed.
func LoadGrantPolicy(tx *gorm.DB, grantID string) (GrantPolicy, bool, error) {
	if tx == nil || tx.Statement == nil {
		return GrantPolicy{}, false, errors.New("connector database unavailable")
	}
	if !canonical(grantID) {
		return GrantPolicy{}, false, fmt.Errorf("%w: invalid grant id", invalid)
	}
	var row grantPolicyRow
	err := tx.Where("grant_id = ?", grantID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GrantPolicy{}, false, nil
	}
	if err != nil {
		return GrantPolicy{}, false, err
	}
	if row.SchemaVersion != ConnectorSchemaVersionV2 {
		return GrantPolicy{}, false, fmt.Errorf("%w: unsupported grant policy schema", invalid)
	}
	policy, err := ParseGrantPolicy([]byte(row.Policy))
	if err != nil {
		return GrantPolicy{}, false, err
	}
	var child struct {
		TenantID     uint64  `gorm:"column:tenant_id"`
		UserID       string  `gorm:"column:user_id"`
		KBID         string  `gorm:"column:kb_id"`
		ScopeKind    string  `gorm:"column:scope_kind"`
		ConnectionID *string `gorm:"column:connection_id"`
	}
	err = tx.Table("bank_connector_grants").
		Select("tenant_id, user_id, kb_id, scope_kind, connection_id").
		Where("id = ?", grantID).Take(&child).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GrantPolicy{}, false, fmt.Errorf("%w: grant policy has no child grant", invalid)
	}
	if err != nil {
		return GrantPolicy{}, false, err
	}
	if child.ConnectionID == nil {
		return GrantPolicy{}, false, fmt.Errorf("%w: grant policy has no parent connection", invalid)
	}
	var parents int64
	err = tx.Table("bank_connector_connections c").
		Joins("JOIN bank_connector_connection_v2 v ON v.connection_id = c.id AND v.schema_version = ?", ConnectorSchemaVersionV2).
		Where("c.id = ? AND c.tenant_id = ? AND c.user_id = ?", *child.ConnectionID, child.TenantID, child.UserID).
		Count(&parents).Error
	if err != nil {
		return GrantPolicy{}, false, err
	}
	if parents != 1 {
		return GrantPolicy{}, false, fmt.Errorf("%w: missing v2 connection marker", invalid)
	}
	if policy.KBID != child.KBID {
		return GrantPolicy{}, false, fmt.Errorf("%w: grant policy kb_id does not match child grant", invalid)
	}
	if err := validateGrantPolicyForScope(policy, child.ScopeKind); err != nil {
		return GrantPolicy{}, false, err
	}
	return policy, true, nil
}

// LoadConnectionGrantIntents returns all persisted v2 child intents for one
// connection ordered by library then grant id. Legacy connections return an
// empty slice.
func LoadConnectionGrantIntents(tx *gorm.DB, connectionID string) ([]GrantIntent, error) {
	if tx == nil || tx.Statement == nil {
		return nil, errors.New("connector database unavailable")
	}
	if !canonical(connectionID) {
		return nil, fmt.Errorf("%w: invalid connection id", invalid)
	}
	isV2, err := IsV2Connection(tx, connectionID)
	if err != nil {
		return nil, err
	}
	if !isV2 {
		return []GrantIntent{}, nil
	}
	var rows []struct {
		GrantID       string `gorm:"column:grant_id"`
		SchemaVersion int    `gorm:"column:schema_version"`
		Policy        string `gorm:"column:policy"`
		KBID          string `gorm:"column:kb_id"`
		ScopeKind     string `gorm:"column:scope_kind"`
	}
	err = tx.Table("bank_connector_grant_policies p").
		Joins("JOIN bank_connector_grants g ON g.id = p.grant_id").
		Select("p.grant_id, p.schema_version, p.policy, g.kb_id, g.scope_kind").
		Where("g.connection_id = ?", connectionID).
		Order("g.kb_id, p.grant_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	intents := make([]GrantIntent, 0, len(rows))
	for _, row := range rows {
		if row.SchemaVersion != ConnectorSchemaVersionV2 {
			return nil, fmt.Errorf("%w: unsupported grant policy schema", invalid)
		}
		policy, err := ParseGrantPolicy([]byte(row.Policy))
		if err != nil {
			return nil, err
		}
		if policy.KBID != row.KBID {
			return nil, fmt.Errorf("%w: grant policy kb_id does not match child grant", invalid)
		}
		if err := validateGrantPolicyForScope(policy, row.ScopeKind); err != nil {
			return nil, err
		}
		intents = append(intents, GrantIntent{
			GrantID:   row.GrantID,
			ScopeKind: row.ScopeKind,
			Policy:    policy,
		})
	}
	return intents, nil
}
