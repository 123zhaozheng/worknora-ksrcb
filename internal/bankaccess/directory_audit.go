package bankaccess

import "context"

type directoryTrace struct {
	EventID    string `gorm:"column:event_id;primaryKey"`
	TenantID   uint64
	TargetKind string
	TargetID   string
	ChangeKind string
}

func (directoryTrace) TableName() string { return "bank_directory_change_targets" }
func directoryAuditAction(a string) bool {
	switch a {
	case "directory_bootstrap", "organization_save", "organization_archive", "department_save", "department_archive", "directory_member_update":
		return true
	}
	return false
}
func directoryTarget(e Event, target string, prior map[string]Member, p Policy) directoryTrace {
	kind, verb := "", ""
	switch e.Action {
	case "organization_save":
		kind, verb = "organization", "save"
	case "department_save":
		kind, verb = "department", "save"
	case "organization_archive":
		kind, verb = "organization", "archive"
	case "department_archive":
		kind, verb = "department", "archive"
	case "directory_member_update":
		kind = "employee"
		old, exists := prior[target]
		m := p.Members[target]
		switch {
		case !exists:
			verb = "assign"
		case old.Active && !m.Active:
			verb = "disable"
		case !old.Active && m.Active:
			verb = "reactivate"
		case old.Department != m.Department:
			verb = "transfer"
		default:
			verb = "set_responsibilities"
		}
	}
	return directoryTrace{EventID: e.ID, TenantID: e.TenantID, TargetKind: kind, TargetID: target, ChangeKind: verb}
}
func (s *Service) attachDirectoryTargets(ctx context.Context, tenant uint64, events []Event) error {
	ids := []string{}
	for _, e := range events {
		if directoryAuditAction(e.Action) {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var traces []directoryTrace
	if err := s.db.WithContext(ctx).Where("tenant_id=? AND event_id IN ?", tenant, ids).Find(&traces).Error; err != nil {
		return ErrUnavailable
	}
	m := map[string]directoryTrace{}
	for _, t := range traces {
		m[t.EventID] = t
	}
	for i := range events {
		tr := m[events[i].ID]
		events[i].DirectoryTargetKind, events[i].DirectoryTargetID, events[i].DirectoryChange = tr.TargetKind, tr.TargetID, tr.ChangeKind
	}
	return nil
}
