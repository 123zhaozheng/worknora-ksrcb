package bankaccess

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type unitInput struct {
	Revision       int64  `json:"revision"`
	Name           string `json:"name"`
	OrganizationID string `json:"organization_id,omitempty"`
}
type assignmentInput struct {
	Revision          int64  `json:"revision"`
	DepartmentID      string `json:"department_id"`
	Active            *bool  `json:"active"`
	DepartmentManager *bool  `json:"department_manager"`
	CanCreateLibrary  *bool  `json:"can_create_library"`
}

func walkScopes(p *Policy, f func(*Scope)) {
	f(&p.Space)
	for kb, l := range p.Libraries {
		f(&l.Scope)
		for id, s := range l.Folders {
			f(&s)
			l.Folders[id] = s
		}
		for id, d := range l.Documents {
			f(&d.Scope)
			for v, s := range d.Versions {
				f(&s)
				d.Versions[v] = s
			}
			l.Documents[id] = d
		}
		p.Libraries[kb] = l
	}
}
func knownDepartment(p *Policy, id string) bool {
	if _, ok := p.DepartmentLabels[id]; ok {
		return true
	}
	if id == "" {
		return false
	}
	for _, m := range p.Members {
		if m.Department == id {
			return true
		}
	}
	for _, l := range p.Libraries {
		if l.Department == id {
			return true
		}
	}
	return false
}
func departmentInUse(p *Policy, id string) bool {
	for _, m := range p.Members {
		if m.Department == id {
			return true
		}
	}
	for _, k := range p.Libraries {
		if k.Department == id {
			return true
		}
	}
	used := false
	walkScopes(p, func(s *Scope) {
		for _, r := range s.Rules {
			if r.Subject.Kind == "department" && r.Subject.ID == id {
				used = true
			}
		}
	})
	return used
}
func expireEmployeeAllows(p *Policy, id string) {
	// Never physically remove the last allow of an optional folder/document
	// scope: removing it would turn a restrictive allow-list into an open one.
	walkScopes(p, func(s *Scope) {
		seen := map[Rule]bool{}
		rules := s.Rules[:0]
		for _, r := range s.Rules {
			if r.Subject.Kind == "employee" && r.Subject.ID == id && r.Effect == "allow" {
				r.CrossDepartment = true
				r.ExpiresAt = "1970-01-01T00:00:00Z"
			}
			if !seen[r] {
				rules = append(rules, r)
				seen[r] = true
			}
		}
		s.Rules = rules
	})
}
func (s *Service) saveUnit(ctx context.Context, kind, id string, in unitInput) (directoryChange, error) {
	action := kind + "_rename"
	if id == "" {
		action = kind + "_create"
	}
	return s.mutateDirectory(ctx, in.Revision, action, func(p *Policy, _ *gorm.DB, _ Actor) (string, error) {
		if !validDirectoryName(in.Name) {
			return "", ErrInvalid
		}
		if p.Organizations == nil {
			p.Organizations = map[string]string{}
		}
		if p.DepartmentLabels == nil {
			p.DepartmentLabels = map[string]string{}
		}
		if p.DepartmentOrganizations == nil {
			p.DepartmentOrganizations = map[string]string{}
		}
		switch kind {
		case "organization":
			if in.OrganizationID != "" {
				return "", ErrInvalid
			}
			if id != "" && p.Organizations[id] == "" {
				return "", ErrInvalid
			}
			for existing, name := range p.Organizations {
				if existing != id && strings.EqualFold(name, in.Name) {
					return "", errDirectoryDuplicate
				}
			}
			if id == "" {
				id = uuid.NewString()
			}
			p.Organizations[id] = in.Name
		case "department":
			if id != "" && !knownDepartment(p, id) {
				return "", ErrInvalid
			}
			org := in.OrganizationID
			if org == "" {
				org = p.DepartmentOrganizations[id]
			}
			if p.Organizations[org] == "" {
				return "", ErrInvalid
			}
			if old := p.DepartmentOrganizations[id]; old != "" && old != org {
				return "", ErrDenied
			}
			for existing, name := range p.DepartmentLabels {
				if existing != id && p.DepartmentOrganizations[existing] == org && strings.EqualFold(name, in.Name) {
					return "", errDirectoryDuplicate
				}
			}
			if id == "" {
				id = uuid.NewString()
			}
			p.DepartmentLabels[id], p.DepartmentOrganizations[id] = in.Name, org
		default:
			return "", ErrInvalid
		}
		return id, nil
	})
}
func (s *Service) archiveUnit(ctx context.Context, kind, id string, rev int64) (directoryChange, error) {
	return s.mutateDirectory(ctx, rev, kind+"_archive", func(p *Policy, _ *gorm.DB, _ Actor) (string, error) {
		if !validIdentifier(id) {
			return "", ErrInvalid
		}
		switch kind {
		case "organization":
			if p.Organizations[id] == "" {
				return "", ErrInvalid
			}
			for _, org := range p.DepartmentOrganizations {
				if org == id {
					return "", errDirectoryNonempty
				}
			}
			delete(p.Organizations, id)
		case "department":
			if !knownDepartment(p, id) {
				return "", ErrInvalid
			}
			if departmentInUse(p, id) {
				return "", errDirectoryNonempty
			}
			delete(p.DepartmentOrganizations, id)
			delete(p.DepartmentLabels, id)
		default:
			return "", ErrInvalid
		}
		return id, nil
	})
}
func (s *Service) assignMember(ctx context.Context, id string, in assignmentInput) (directoryChange, error) {
	return s.mutateDirectory(ctx, in.Revision, "directory_member_update", func(p *Policy, tx *gorm.DB, a Actor) (string, error) {
		old, exists := p.Members[id]
		if !validIdentifier(id) || !validIdentifier(in.DepartmentID) || p.DepartmentOrganizations[in.DepartmentID] == "" || in.Active == nil || in.DepartmentManager == nil || in.CanCreateLibrary == nil {
			return "", ErrInvalid
		}
		if id == a.UserID || old.DirectoryAdmin || old.PolicyAdmin {
			return "", ErrDenied
		}
		var native struct{ Role types.TenantRole }
		err := peopleQuery(tx, a.TenantID).Select("tm.role AS role").Where("tm.user_id=? AND tm.status=? AND u.is_active=?", id, types.TenantMemberStatusActive, true).
			Clauses(clause.Locking{Strength: "SHARE"}).Take(&native).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrInvalid
		}
		if err != nil {
			return "", ErrUnavailable
		}
		if !native.Role.IsValid() || native.Role.HasPermission(types.TenantRoleAdmin) {
			return "", ErrDenied
		}
		active, manager, creator := *in.Active, *in.DepartmentManager, *in.CanCreateLibrary
		moved := exists && in.DepartmentID != old.Department
		resumed := exists && !old.Active && active
		if !active && (!exists || moved) || (manager || creator) && (!active || moved || resumed || !native.Role.HasPermission(types.TenantRoleContributor)) {
			return "", ErrInvalid
		}
		if !exists {
			old.EmployeeID = uuid.NewString()
			old.GeneratedSubject = true
			old.Clearance = Internal
		}
		if moved || !active || resumed {
			expireEmployeeAllows(p, old.EmployeeID)
			old.Groups, old.Positions = nil, nil
			// Do not elevate even a Public worker on transfer.
			if old.Clearance.rank() > Internal.rank() {
				old.Clearance = Internal
			}
		}
		old.Active, old.Department, old.DepartmentManager, old.CanCreateLibrary = active, in.DepartmentID, manager, creator
		p.Members[id] = old
		return id, nil
	})
}
