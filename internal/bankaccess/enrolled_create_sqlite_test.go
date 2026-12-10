//go:build cgo

package bankaccess

import (
	"context"
	"os"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// A new system administrator has no bank directory identity or owner policy.
// Creating a controlled empty library is distinct from getting to read its contents.
func TestEnrolledSystemAdministratorCreatesOnlyInOwnPartition(t *testing.T) {
	s, _ := openTrainingStore(t)
	require.NoError(t, s.db.AutoMigrate(&types.KnowledgeBase{}))
	for _, sql := range []string{
		"DELETE FROM bank_access_policies WHERE tenant_id=42",
		"CREATE TABLE users(id TEXT PRIMARY KEY,username TEXT,tenant_id INTEGER,is_system_admin BOOLEAN,is_active BOOLEAN,deleted_at DATETIME)",
		"CREATE TABLE bank_departments(id TEXT PRIMARY KEY,name TEXT,enabled BOOLEAN)",
		"CREATE TABLE bank_enrollments(id TEXT PRIMARY KEY,user_id TEXT,department_id TEXT,status TEXT)",
		"INSERT INTO bank_departments VALUES ('business','合成业务部',true),('retired','已停用',false)",
		"INSERT INTO users VALUES ('admin','负责人',42,true,true,null),('reader','经办员',42,false,true,null)",
	} {
		require.NoError(t, s.db.Exec(sql).Error)
	}
	migration, err := os.ReadFile("../../migrations/sqlite/000058_bank_enrolled_readers.up.sql")
	require.NoError(t, err)
	require.NoError(t, s.db.Exec(string(migration)).Error)
	owner := BindInteractiveRequest(authenticated("admin", types.TenantRoleOwner))
	member := BindInteractiveRequest(authenticated("reader", types.TenantRoleContributor))
	prep := preparedFunc(func(_ context.Context, kb *types.KnowledgeBase) error { kb.EnsureDefaults(); return nil })
	_, err = s.CreateEnrolledLibrary(member, "business", "Synthetic", prep)
	require.ErrorIs(t, err, ErrDenied)
	_, err = s.CreateEnrolledLibrary(WithoutHumanAccess(owner), "business", "Synthetic", prep)
	require.ErrorIs(t, err, ErrDenied)
	_, err = s.CreateEnrolledLibrary(owner, "retired", "Synthetic", prep)
	require.ErrorIs(t, err, ErrDenied)
	out, err := s.CreateEnrolledLibrary(owner, "business", "业务指引", prep)
	require.NoError(t, err)
	require.NotEmpty(t, out.KBID)
	marked, err := s.IsControlled(owner, 42, out.KBID)
	require.NoError(t, err)
	require.True(t, marked)
	catalog, err := s.EnrolledCatalog(owner)
	require.NoError(t, err)
	require.Len(t, catalog.Libraries, 1)
	require.Equal(t, out.KBID, catalog.Libraries[0].KBID)
	require.Len(t, catalog.Departments, 1)
	decision, err := s.DecideMany(owner, []Resource{{TenantID: 42, KBID: out.KBID, NativeAllowed: true}}, Catalog)
	require.NoError(t, err)
	require.False(t, decision[0].Allowed)
	// An old active membership in another partition cannot rebind this manager's home.
	require.NoError(t, s.db.Exec("UPDATE users SET tenant_id=2 WHERE id='admin'").Error)
	_, err = s.EnrolledCatalog(owner)
	require.ErrorIs(t, err, ErrDenied)
}
