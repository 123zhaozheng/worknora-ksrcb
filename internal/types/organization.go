package types

import (
	"time"

	"gorm.io/gorm"
)

// OrgMemberRole represents the role of an organization member
type OrgMemberRole string

const (
	// OrgRoleAdmin has full control over the organization and shared knowledge bases
	OrgRoleAdmin OrgMemberRole = "admin"
	// OrgRoleEditor can edit shared knowledge base content but cannot manage settings
	OrgRoleEditor OrgMemberRole = "editor"
	// OrgRoleViewer can only view and search shared knowledge bases
	OrgRoleViewer OrgMemberRole = "viewer"
)

// IsValid checks if the role is valid
func (r OrgMemberRole) IsValid() bool {
	switch r {
	case OrgRoleAdmin, OrgRoleEditor, OrgRoleViewer:
		return true
	default:
		return false
	}
}

// HasPermission checks if this role has at least the required permission level
func (r OrgMemberRole) HasPermission(required OrgMemberRole) bool {
	roleLevel := map[OrgMemberRole]int{
		OrgRoleAdmin:  3,
		OrgRoleEditor: 2,
		OrgRoleViewer: 1,
	}
	return roleLevel[r] >= roleLevel[required]
}

// MinOrgRole returns whichever of a / b is the lower role on the
// admin > editor > viewer ladder. Used to apply caps when combining
// (a) the share's grant, (b) the tenant's role inside the org, and
// (c) the caller's tenant-RBAC ceiling. A zero/empty role is treated
// as "less than viewer" so it short-circuits to whatever the other
// argument is.
func MinOrgRole(a, b OrgMemberRole) OrgMemberRole {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if a.HasPermission(b) {
		return b
	}
	return a
}

// Organization represents a collaboration organization for cross-tenant sharing
type Organization struct {
	// Unique identifier of the organization
	ID string `json:"id" gorm:"type:varchar(36);primaryKey"`
	// Name of the organization
	Name string `json:"name" gorm:"type:varchar(255);not null"`
	// Description of the organization
	Description string `json:"description" gorm:"type:text"`
	// Avatar URL for display in list and settings
	Avatar string `json:"avatar" gorm:"type:varchar(512)"`
	// User ID of the organization owner
	OwnerID string `json:"owner_id" gorm:"type:varchar(36);not null;index"`
	// OwnerTenantID is the tenant the owner belonged to when the
	// organization was created. Plan 3 (#1303) treats this tenant as
	// the org's "owning tenant": its membership row in
	// organization_tenant_members is undeletable / unchangeable so
	// the org can never be orphaned even if the owner user later
	// switches tenants or is soft-deleted. See migration 000046.
	OwnerTenantID uint64 `json:"owner_tenant_id" gorm:"not null;index"`
	// Unique invitation code for joining the organization
	InviteCode string `json:"invite_code" gorm:"type:varchar(32);uniqueIndex"`
	// When the current invite code expires; nil means no expiry
	InviteCodeExpiresAt *time.Time `json:"invite_code_expires_at" gorm:"type:timestamp with time zone"`
	// Invite link validity in days: 0=never, 1/7/30
	InviteCodeValidityDays int `json:"invite_code_validity_days" gorm:"default:7"`
	// Whether joining requires admin approval
	RequireApproval bool `json:"require_approval" gorm:"default:false"`
	// Whether the space is open for search (discoverable; non-members can search and join by org ID)
	Searchable bool `json:"searchable" gorm:"default:false"`
	// Max members allowed; 0 means no limit
	MemberLimit int `json:"member_limit" gorm:"default:50"`
	// Creation time
	CreatedAt time.Time `json:"created_at"`
	// Last updated time
	UpdatedAt time.Time `json:"updated_at"`
	// Deletion time (soft delete)
	DeletedAt gorm.DeletedAt `json:"deleted_at" gorm:"index"`

	// Associations (not stored in database)
	Owner   *User                      `json:"owner,omitempty" gorm:"foreignKey:OwnerID"`
	Members []OrganizationTenantMember `json:"members,omitempty" gorm:"foreignKey:OrganizationID"`
	Shares  []KnowledgeBaseShare       `json:"shares,omitempty" gorm:"foreignKey:OrganizationID"`
}

// TableName returns the table name for GORM
func (Organization) TableName() string {
	return "organizations"
}

// OrganizationTenantMember represents a tenant participating in an
// organization. Plan 3 of #1303 lifts the "Org member" abstraction from
// per-user (`organization_members`) to per-tenant (this table). The
// representative_user_id is informational only — the user who first
// brought this tenant into the org — and is used purely for UI/audit
// labels. Permission checks are driven exclusively by (org, tenant, role).
type OrganizationTenantMember struct {
	ID                   string        `json:"id" gorm:"type:varchar(36);primaryKey"`
	OrganizationID       string        `json:"organization_id" gorm:"type:varchar(36);not null;index"`
	TenantID             uint64        `json:"tenant_id" gorm:"not null;index"`
	Role                 OrgMemberRole `json:"role" gorm:"type:varchar(32);not null;default:'viewer'"`
	RepresentativeUserID string        `json:"representative_user_id" gorm:"type:varchar(36);default:''"`
	JoinedAt             *time.Time    `json:"joined_at"`
	CreatedAt            time.Time     `json:"created_at"`
	UpdatedAt            time.Time     `json:"updated_at"`

	Organization       *Organization `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
	RepresentativeUser *User         `json:"representative_user,omitempty" gorm:"foreignKey:RepresentativeUserID"`
}

// TableName returns the table name for GORM
func (OrganizationTenantMember) TableName() string {
	return "organization_tenant_members"
}

// JoinRequestStatus represents the status of a join request
type JoinRequestStatus string

const (
	JoinRequestStatusPending  JoinRequestStatus = "pending"
	JoinRequestStatusApproved JoinRequestStatus = "approved"
	JoinRequestStatusRejected JoinRequestStatus = "rejected"
)

// JoinRequestType represents the type of a join request
type JoinRequestType string

const (
	// JoinRequestTypeJoin is for new member join requests
	JoinRequestTypeJoin JoinRequestType = "join"
	// JoinRequestTypeUpgrade is for role upgrade requests from existing members
	JoinRequestTypeUpgrade JoinRequestType = "upgrade"
)

// OrganizationJoinRequest represents a request to join an organization or upgrade role
type OrganizationJoinRequest struct {
	// Unique identifier
	ID string `json:"id" gorm:"type:varchar(36);primaryKey"`
	// Organization ID
	OrganizationID string `json:"organization_id" gorm:"type:varchar(36);not null;index"`
	// User ID of the requester
	UserID string `json:"user_id" gorm:"type:varchar(36);not null;index"`
	// Tenant ID of the requester
	TenantID uint64 `json:"tenant_id" gorm:"not null"`
	// Type of request: 'join' for new member, 'upgrade' for role upgrade
	RequestType JoinRequestType `json:"request_type" gorm:"type:varchar(32);not null;default:'join';index"`
	// Previous role before upgrade (only for upgrade requests)
	PrevRole OrgMemberRole `json:"prev_role" gorm:"column:prev_role;type:varchar(32)"`
	// Role requested by the applicant (admin/editor/viewer)
	RequestedRole OrgMemberRole `json:"requested_role" gorm:"type:varchar(32);not null;default:'viewer'"`
	// Status of the request
	Status JoinRequestStatus `json:"status" gorm:"type:varchar(32);not null;default:'pending';index"`
	// Optional message from the requester
	Message string `json:"message" gorm:"type:text"`
	// User ID of the admin who reviewed the request
	ReviewedBy string `json:"reviewed_by" gorm:"type:varchar(36)"`
	// Time when the request was reviewed
	ReviewedAt *time.Time `json:"reviewed_at"`
	// Optional message from the reviewer
	ReviewMessage string `json:"review_message" gorm:"type:text"`
	// Creation time
	CreatedAt time.Time `json:"created_at"`
	// Last updated time
	UpdatedAt time.Time `json:"updated_at"`

	// Associations (not stored in database)
	Organization *Organization `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
	User         *User         `json:"user,omitempty" gorm:"foreignKey:UserID"`
	Reviewer     *User         `json:"reviewer,omitempty" gorm:"foreignKey:ReviewedBy"`
}

// TableName returns the table name for GORM
func (OrganizationJoinRequest) TableName() string {
	return "organization_join_requests"
}

// KnowledgeBaseShare represents a sharing record of a knowledge base to an organization
type KnowledgeBaseShare struct {
	// Unique identifier
	ID string `json:"id" gorm:"type:varchar(36);primaryKey"`
	// Knowledge base ID being shared
	KnowledgeBaseID string `json:"knowledge_base_id" gorm:"type:varchar(36);not null;index"`
	// Organization ID receiving the share
	OrganizationID string `json:"organization_id" gorm:"type:varchar(36);not null;index"`
	// User ID who shared the knowledge base
	SharedByUserID string `json:"shared_by_user_id" gorm:"type:varchar(36);not null"`
	// Original tenant ID of the knowledge base (for cross-tenant embedding model access)
	SourceTenantID uint64 `json:"source_tenant_id" gorm:"not null;index"`
	// Permission level (admin/editor/viewer)
	Permission OrgMemberRole `json:"permission" gorm:"type:varchar(32);not null;default:'viewer'"`
	// Creation time
	CreatedAt time.Time `json:"created_at"`
	// Last updated time
	UpdatedAt time.Time `json:"updated_at"`
	// Deletion time (soft delete)
	DeletedAt gorm.DeletedAt `json:"deleted_at" gorm:"index"`

	// Associations (not stored in database)
	KnowledgeBase *KnowledgeBase `json:"knowledge_base,omitempty" gorm:"foreignKey:KnowledgeBaseID"`
	Organization  *Organization  `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
}

// TableName returns the table name for GORM
func (KnowledgeBaseShare) TableName() string {
	return "kb_shares"
}

// SharedKnowledgeBaseInfo represents a shared knowledge base with additional sharing info
type SharedKnowledgeBaseInfo struct {
	KnowledgeBase  *KnowledgeBase `json:"knowledge_base"`
	ShareID        string         `json:"share_id"`
	OrganizationID string         `json:"organization_id"`
	OrgName        string         `json:"org_name"`
	Permission     OrgMemberRole  `json:"permission"`
	SourceTenantID uint64         `json:"source_tenant_id"`
	SharedAt       time.Time      `json:"shared_at"`
}

// AgentShare represents a sharing record of an agent to an organization
type AgentShare struct {
	ID             string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	AgentID        string         `json:"agent_id" gorm:"type:varchar(36);not null;index"`
	OrganizationID string         `json:"organization_id" gorm:"type:varchar(36);not null;index"`
	SharedByUserID string         `json:"shared_by_user_id" gorm:"type:varchar(36);not null"`
	SourceTenantID uint64         `json:"source_tenant_id" gorm:"not null;index"`
	Permission     OrgMemberRole  `json:"permission" gorm:"type:varchar(32);not null;default:'viewer'"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `json:"deleted_at" gorm:"index"`
	Agent          *CustomAgent   `json:"agent,omitempty" gorm:"foreignKey:AgentID,SourceTenantID;references:ID,TenantID"`
	Organization   *Organization  `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
}

// TableName returns the table name for GORM
func (AgentShare) TableName() string {
	return "agent_shares"
}

// SharedAgentInfo represents a shared agent with additional sharing info
type SharedAgentInfo struct {
	Agent            *CustomAgent  `json:"agent"`
	ShareID          string        `json:"share_id"`
	OrganizationID   string        `json:"organization_id"`
	OrgName          string        `json:"org_name"`
	Permission       OrgMemberRole `json:"permission"`
	SourceTenantID   uint64        `json:"source_tenant_id"`
	SharedAt         time.Time     `json:"shared_at"`
	SharedByUserID   string        `json:"shared_by_user_id,omitempty"`
	SharedByUsername string        `json:"shared_by_username,omitempty"`
	// WebSearchReady is resolved against the source workspace without exposing
	// its provider list or credentials. Receivers must not compare the agent's
	// provider ID with their own workspace resources.
	WebSearchReady bool `json:"web_search_ready"`
	// DisabledByMe: current tenant has hidden this shared agent from their conversation dropdown (per-user preference)
	DisabledByMe bool `json:"disabled_by_me"`
}

// SourceFromAgentInfo indicates the KB is visible in the space via a shared agent (read-only, no KB share record).
type SourceFromAgentInfo struct {
	AgentID         string `json:"agent_id"`
	AgentName       string `json:"agent_name"`
	KBSelectionMode string `json:"kb_selection_mode"` // "all" | "selected" | "none"; for drawer copy "该智能体对知识库的策略"
}

// OrganizationSharedKnowledgeBaseItem is used by GET /organizations/:id/shared-knowledge-bases (space-scoped list including mine).
// When SourceFromAgent is set, the KB is from a shared agent's config (no direct KB share); show as read-only and "来自智能体 XXX".
type OrganizationSharedKnowledgeBaseItem struct {
	SharedKnowledgeBaseInfo
	IsMine          bool                 `json:"is_mine"`
	SourceFromAgent *SourceFromAgentInfo `json:"source_from_agent,omitempty"`
}

// OrganizationSharedAgentItem is used by GET /organizations/:id/shared-agents (space-scoped list including mine).
type OrganizationSharedAgentItem struct {
	SharedAgentInfo
	IsMine bool `json:"is_mine"`
}

// ----------------------
// Request/Response Types
// ----------------------

// CreateOrganizationRequest represents a request to create an organization
type CreateOrganizationRequest struct {
	Name                   string `json:"name" binding:"required,min=1,max=255"`
	Description            string `json:"description" binding:"max=1000"`
	Avatar                 string `json:"avatar" binding:"omitempty,max=512"` // optional avatar URL
	InviteCodeValidityDays *int   `json:"invite_code_validity_days"`          // optional: 0=never, 1, 7, 30; default 7
	MemberLimit            *int   `json:"member_limit"`                       // optional: max members; 0=unlimited; default 50
}

// UpdateOrganizationRequest represents a request to update an organization
type UpdateOrganizationRequest struct {
	Name                   *string `json:"name" binding:"omitempty,min=1,max=255"`
	Description            *string `json:"description" binding:"omitempty,max=1000"`
	Avatar                 *string `json:"avatar" binding:"omitempty,max=512"` // optional avatar URL
	RequireApproval        *bool   `json:"require_approval"`
	Searchable             *bool   `json:"searchable"`                // open for search so others can discover and join
	InviteCodeValidityDays *int    `json:"invite_code_validity_days"` // 0=never, 1, 7, 30
	MemberLimit            *int    `json:"member_limit"`              // max members; 0=unlimited
}

// SearchableOrganizationItem is a searchable org item for discovery (no invite code)
type SearchableOrganizationItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Avatar          string `json:"avatar,omitempty"`
	MemberCount     int    `json:"member_count"`
	MemberLimit     int    `json:"member_limit"` // 0 = unlimited
	ShareCount      int    `json:"share_count"`
	AgentShareCount int    `json:"agent_share_count"` // 共享到该组织的智能体数量
	IsAlreadyMember bool   `json:"is_already_member"`
	RequireApproval bool   `json:"require_approval"`
}

// ListSearchableOrganizationsResponse is the response for searching discoverable organizations
type ListSearchableOrganizationsResponse struct {
	Organizations []SearchableOrganizationItem `json:"organizations"`
	Total         int64                        `json:"total"`
}
