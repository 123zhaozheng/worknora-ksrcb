// Package bankenrollment supplies verified local registration, independent of
// content permissions, directory-admin delegation and native tenant membership.
package bankenrollment

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// VerifiedDepartment returns nil for legacy/first-admin identities and inactive
// affiliations. Errors are distinct from absence so callers can fail closed.
// Passing a transaction reads the same snapshot as the caller's resource check.
func VerifiedDepartment(ctx context.Context, db *gorm.DB, userID string) (*types.BankDepartmentRef, error) {
	var ref types.BankDepartmentRef
	result := db.WithContext(ctx).Table("bank_enrollments AS e").
		Joins("JOIN users AS u ON u.id=e.user_id").
		Joins("JOIN bank_departments AS d ON d.id=e.department_id").
		Where("e.user_id=? AND e.status='approved' AND u.deleted_at IS NULL AND u.is_active=? AND d.enabled=?", userID, true, true).
		Select("d.id, d.name").Scan(&ref)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &ref, nil
}
