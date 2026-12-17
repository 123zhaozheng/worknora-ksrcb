package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fixture struct {
	t     *testing.T
	db    *gorm.DB
	svc   *Service
	clock time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "space.sqlite")+"?_foreign_keys=on&_busy_timeout=15000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.User{}, &types.TenantMember{}, &types.KnowledgeBase{}))
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}))
	files, err := filepath.Glob("../../migrations/sqlite/0000*_bank_*.up.sql")
	require.NoError(t, err)
	sort.Strings(files)
	n := 0
	for _, f := range files {
		var v int
		_, _ = fmt.Sscanf(filepath.Base(f), "%06d", &v)
		if v < 54 {
			continue
		}
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(b)).Error, f)
		n++
	}
	require.Equal(t, 16, n, "bank migrations 000054..000062 and 000065..000071")
	f := &fixture{t: t, db: db, clock: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)}
	f.svc = New(db, Options{Now: func() time.Time { return f.clock }, Enrollment: func(context.Context) *bankenrollment.Store {
		return &bankenrollment.Store{DB: db, AllowFirstAdmin: true, CreatePartition: f.partition}
	}})
	return f
}

func (f *fixture) partition(_ context.Context, tx *gorm.DB, name string) (uint64, error) {
	tenant := types.Tenant{Name: name, Status: "active"}
	if err := tx.Create(&tenant).Error; err != nil {
		return 0, err
	}
	return tenant.ID, nil
}

func (f *fixture) user(name string, admin bool) Actor {
	tid, err := f.partition(context.Background(), f.db, name+"的个人资料")
	require.NoError(f.t, err)
	u := types.User{ID: uuid.NewString(), Username: name, Email: name + "@example.invalid", PasswordHash: "x", TenantID: tid, IsActive: true, IsSystemAdmin: admin}
	require.NoError(f.t, f.db.Create(&u).Error)
	return Actor{TenantID: tid, UserID: u.ID}
}

func (f *fixture) dept(name string, members ...Actor) string {
	id := uuid.NewString()
	require.NoError(f.t, f.db.Exec("INSERT INTO bank_departments(id,name,enabled) VALUES(?,?,?)", id, name, true).Error)
	for _, m := range members {
		require.NoError(f.t, f.db.Exec("INSERT INTO bank_members(user_id,department_id,joined_at) VALUES(?,?,?)", m.UserID, id, f.clock).Error)
	}
	return id
}

func (f *fixture) admins(dept string, users ...Actor) {
	for _, u := range users {
		require.NoError(f.t, f.db.Exec("INSERT INTO bank_department_admins(department_id,user_id) VALUES(?,?)", dept, u.UserID).Error)
	}
}

func (f *fixture) kb(owner Actor, name string) string {
	id := uuid.NewString()
	require.NoError(f.t, f.db.Exec("INSERT INTO knowledge_bases(id,name,type,tenant_id,creator_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		id, name, "document", owner.TenantID, owner.UserID, f.clock, f.clock).Error)
	return id
}

func (f *fixture) grant(kb string, owner Actor, subject, subjectID string, level Level, watermark, reshare bool) {
	require.NoError(f.t, f.db.Create(&grantRow{ID: uuid.NewString(), KBID: kb, OwnerTenantID: owner.TenantID, SubjectType: subject, SubjectID: subjectID,
		Level: level, Watermark: watermark, Reshare: reshare, CreatedBy: owner.UserID, CreatedAt: f.clock}).Error)
	if subject == SubjectPlaza {
		// Fixture grants with current documents represent an explicit approval; the live migration never backfills.
		require.NoError(f.t, f.db.Exec(`INSERT INTO bank_plaza_batch_items
            (request_id,kb_id,knowledge_id,document_revision,source_updated_at,file_hash,title,grant_id)
            SELECT 'fixture:'||g.id,k.knowledge_base_id,k.id,k.document_revision,k.updated_at,COALESCE(k.file_hash,''),COALESCE(k.title,''),g.id
            FROM bank_kb_grants g JOIN knowledges k ON g.kb_id=k.knowledge_base_id
            WHERE g.kb_id=? AND g.subject_type='plaza'`, kb).Error)
	}
}

func (f *fixture) level(a Actor, kb string) Access {
	got, err := f.svc.Effective(context.Background(), a.UserID, kb)
	require.NoError(f.t, err)
	return got
}

func TestEffectiveLevelIsMaxOverSubjects(t *testing.T) {
	f := newFixture(t)
	owner, reader, groupOwner, outsider := f.user("owner", false), f.user("reader", false), f.user("groupowner", false), f.user("outsider", false)
	dept := f.dept("运营部", reader)
	kb := f.kb(owner, "制度汇编")
	ctx := context.Background()

	require.Equal(t, LevelManage, f.level(owner, kb).Level, "owner is always manage")
	require.Equal(t, LevelNone, f.level(reader, kb).Level)

	g, err := f.svc.CreateGroup(ctx, groupOwner, "审计小组")
	require.NoError(t, err)
	require.NoError(t, f.svc.AddGroupMember(ctx, groupOwner, g.ID, reader.UserID, "member"))

	f.grant(kb, owner, SubjectUser, reader.UserID, LevelSearchOnly, false, false)
	require.Equal(t, LevelSearchOnly, f.level(reader, kb).Level)
	f.grant(kb, owner, SubjectGroup, g.ID, LevelRead, false, false)
	require.Equal(t, LevelRead, f.level(reader, kb).Level)
	f.grant(kb, owner, SubjectDepartment, dept, LevelDownload, true, false)
	got := f.level(reader, kb)
	require.Equal(t, LevelDownload, got.Level)
	require.True(t, got.Watermark)
	// The plaza grant is capped by plaza_max_level (default read) and the
	// forced plaza watermark, so it does not raise anyone above read.
	f.grant(kb, owner, SubjectPlaza, plazaSubjectID, LevelEdit, false, false)
	require.Equal(t, LevelDownload, f.level(reader, kb).Level)
	outside := f.level(outsider, kb)
	require.Equal(t, LevelRead, outside.Level)
	require.True(t, outside.Watermark, "plaza watermark is forced")
	require.Equal(t, LevelRead, f.level(groupOwner, kb).Level, "group owner is a member; plaza read")

	// A disabled user or department loses its grants.
	require.NoError(t, f.db.Exec("UPDATE bank_departments SET enabled=? WHERE id=?", false, dept).Error)
	require.Equal(t, LevelRead, f.level(reader, kb).Level)
	require.NoError(t, f.db.Exec("UPDATE users SET is_active=? WHERE id=?", false, reader.UserID).Error)
	require.Equal(t, LevelNone, f.level(reader, kb).Level)

	// The native share decorator maps levels onto organization roles.
	require.Equal(t, types.OrgRoleViewer, LevelDownload.OrgRole())
	require.Equal(t, types.OrgRoleEditor, LevelEdit.OrgRole())
	require.Equal(t, types.OrgRoleAdmin, LevelManage.OrgRole())
}

func TestReshareIsCappedAtOwnLevel(t *testing.T) {
	f := newFixture(t)
	owner, holder, third := f.user("owner", false), f.user("holder", false), f.user("third", false)
	kb := f.kb(owner, "产品手册")
	ctx := context.Background()

	_, err := f.svc.AddGrant(ctx, holder, kb, GrantInput{SubjectType: SubjectUser, SubjectID: third.UserID, Level: LevelSearchOnly})
	require.ErrorIs(t, err, ErrForbidden, "no access at all")
	_, err = f.svc.AddGrant(ctx, owner, kb, GrantInput{SubjectType: SubjectUser, SubjectID: holder.UserID, Level: LevelRead, Reshare: true, Watermark: true})
	require.NoError(t, err)
	_, err = f.svc.AddGrant(ctx, holder, kb, GrantInput{SubjectType: SubjectUser, SubjectID: third.UserID, Level: LevelDownload})
	require.ErrorIs(t, err, ErrForbidden, "above own level")
	created, err := f.svc.AddGrant(ctx, holder, kb, GrantInput{SubjectType: SubjectUser, SubjectID: third.UserID, Level: LevelRead})
	require.NoError(t, err)
	require.True(t, created.Watermark, "resharing keeps the holder's watermark")
	_, err = f.svc.AddGrant(ctx, third, kb, GrantInput{SubjectType: SubjectUser, SubjectID: holder.UserID, Level: LevelSearchOnly})
	require.ErrorIs(t, err, ErrForbidden, "no reshare flag")
	_, err = f.svc.AddGrant(ctx, holder, kb, GrantInput{SubjectType: SubjectUser, SubjectID: owner.UserID, Level: LevelRead})
	require.ErrorIs(t, err, ErrInvalid, "the owner already manages")
	_, err = f.svc.RequestShare(ctx, holder, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelSearchOnly})
	require.ErrorIs(t, err, ErrForbidden, "reshare holders cannot apply for department / plaza")

	access, err := f.svc.LibraryAccess(ctx, holder, kb)
	require.NoError(t, err)
	var ownerGrant string
	for _, g := range access.Grants {
		if g.Subject.ID == holder.UserID {
			ownerGrant = g.ID
		}
	}
	require.ErrorIs(t, f.svc.DeleteGrant(ctx, holder, kb, ownerGrant), ErrForbidden, "only grants the holder created")
	require.NoError(t, f.svc.DeleteGrant(ctx, holder, kb, created.ID))
}

func TestPlazaPublishCapAndForcedWatermark(t *testing.T) {
	f := newFixture(t)
	owner, admin, viewer := f.user("owner", false), f.user("sysadmin", true), f.user("viewer", false)
	kb := f.kb(owner, "培训资料")
	ctx := context.Background()

	_, err := f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelDownload})
	require.ErrorIs(t, err, ErrInvalid, "above plaza_max_level")
	addPlazaFile(t, f, owner, kb, "培训手册")
	picked, err := f.svc.PlazaDocuments(ctx, owner, kb)
	require.NoError(t, err)
	req, err := f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelRead, Category: "培训资料", Documents: picked})
	require.NoError(t, err)
	require.True(t, req.Watermark, "plaza_watermark forces the watermark")
	require.Equal(t, ApproverSystemAdmin, req.Approver.Kind)
	_, err = f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpacePlaza, Level: LevelRead})
	require.ErrorIs(t, err, ErrConflict, "one pending request per target")
	_, err = f.svc.Decide(ctx, viewer, KindPlazaPublish, req.ID, true, ApproveInput{})
	require.Error(t, err)
	_, err = f.svc.Decide(ctx, admin, KindPlazaPublish, req.ID, false, ApproveInput{})
	require.ErrorIs(t, err, ErrInvalid, "a rejection needs a comment")
	_, err = f.svc.Decide(ctx, admin, KindPlazaPublish, req.ID, true, ApproveInput{})
	require.NoError(t, err)
	got := f.level(viewer, kb)
	require.Equal(t, LevelRead, got.Level)
	require.True(t, got.Watermark)

	page, err := f.svc.Libraries(ctx, viewer, ListQuery{Space: SpacePlaza, Category: "培训资料"})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, "published", page.Items[0].ShareState.Plaza)

	settings, err := f.svc.Settings(ctx, admin)
	require.NoError(t, err)
	settings.PlazaMaxLevel = LevelSearchOnly
	_, err = f.svc.SaveSettings(ctx, admin, *settings)
	require.NoError(t, err)
	require.Equal(t, LevelSearchOnly, f.level(viewer, kb).Level, "the cap applies at read time")
	_, err = f.svc.SaveSettings(ctx, viewer, *settings)
	require.ErrorIs(t, err, ErrForbidden)
}

func TestDepartmentShareRoutingApprovalAndWithdraw(t *testing.T) {
	f := newFixture(t)
	owner, deptAdmin, member, sys := f.user("owner", false), f.user("deptadmin", false), f.user("member", false), f.user("sys", true)
	withAdmin := f.dept("零售部", deptAdmin, member)
	without := f.dept("科技部")
	f.admins(withAdmin, deptAdmin)
	kb := f.kb(owner, "零售手册")
	ctx := context.Background()

	req, err := f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpaceDepartment, DepartmentID: without, Level: LevelRead})
	require.NoError(t, err)
	require.Equal(t, ApproverSystemAdmin, req.Approver.Kind, "no department admin: system admin")
	withdrawn, err := f.svc.Withdraw(ctx, owner, req.ID)
	require.NoError(t, err)
	require.Equal(t, StatusWithdrawn, withdrawn.Status)
	_, err = f.svc.Withdraw(ctx, owner, req.ID)
	require.ErrorIs(t, err, ErrConflict)

	req, err = f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpaceDepartment, DepartmentID: withAdmin, Level: LevelDownload, Note: "请审批"})
	require.NoError(t, err)
	require.Equal(t, ApproverDepartmentAdmin, req.Approver.Kind)
	require.Equal(t, []string{"deptadmin"}, req.Approver.Names)
	_, err = f.svc.Withdraw(ctx, member, req.ID)
	require.ErrorIs(t, err, ErrForbidden)

	todo, err := f.svc.Approvals(ctx, deptAdmin, "todo", "", "")
	require.NoError(t, err)
	require.Equal(t, 1, todo.Counts.DepartmentShare)
	sysTodo, err := f.svc.Approvals(ctx, sys, "todo", "", "")
	require.NoError(t, err)
	require.Zero(t, sysTodo.Counts.Todo, "not escalated yet")

	_, err = f.svc.Decide(ctx, member, KindDepartmentShare, req.ID, true, ApproveInput{})
	require.ErrorIs(t, err, ErrForbidden)
	up := LevelEdit
	_, err = f.svc.Decide(ctx, deptAdmin, KindDepartmentShare, req.ID, true, ApproveInput{Level: &up})
	require.ErrorIs(t, err, ErrInvalid, "an approver can only lower the level")
	no := false
	detail, err := f.svc.Decide(ctx, deptAdmin, KindDepartmentShare, req.ID, true, ApproveInput{AllowDownload: &no, Comment: "仅阅读"})
	require.NoError(t, err)
	require.Equal(t, LevelRead, detail.(*ShareRequest).DecidedLevel)
	require.Equal(t, LevelRead, f.level(member, kb).Level)
	_, err = f.svc.Decide(ctx, deptAdmin, KindDepartmentShare, req.ID, false, ApproveInput{Comment: "重复"})
	require.ErrorIs(t, err, ErrConflict)

	page, err := f.svc.Libraries(ctx, member, ListQuery{Space: SpaceDepartment})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)

	// The owner may lower the department grant but not raise it above the approval.
	acc, err := f.svc.LibraryAccess(ctx, owner, kb)
	require.NoError(t, err)
	var deptGrant string
	for _, g := range acc.Grants {
		if g.Subject.Type == SubjectDepartment {
			deptGrant = g.ID
		}
	}
	down := LevelDownload
	_, err = f.svc.UpdateGrant(ctx, owner, kb, deptGrant, GrantPatch{Level: &down})
	require.ErrorIs(t, err, ErrInvalid)
	low := LevelSearchOnly
	_, err = f.svc.UpdateGrant(ctx, owner, kb, deptGrant, GrantPatch{Level: &low})
	require.NoError(t, err)
	require.Equal(t, LevelSearchOnly, f.level(member, kb).Level)
	require.NoError(t, f.svc.DeleteGrant(ctx, owner, kb, deptGrant))
	require.Equal(t, LevelNone, f.level(member, kb).Level)
}

func TestEscalationAfterNaturalDays(t *testing.T) {
	f := newFixture(t)
	owner, deptAdmin, sys := f.user("owner", false), f.user("deptadmin", false), f.user("sys", true)
	dept := f.dept("风险部", deptAdmin)
	f.admins(dept, deptAdmin)
	kb := f.kb(owner, "风控指引")
	ctx := context.Background()
	req, err := f.svc.RequestShare(ctx, owner, kb, ShareRequestInput{Target: SpaceDepartment, DepartmentID: dept, Level: LevelRead})
	require.NoError(t, err)
	require.False(t, req.Escalated)

	f.clock = f.clock.Add(2 * 24 * time.Hour)
	list, err := f.svc.Approvals(ctx, sys, "todo", "", "")
	require.NoError(t, err)
	require.Empty(t, list.Items)
	f.clock = f.clock.Add(24 * time.Hour) // the third natural day
	list, err = f.svc.Approvals(ctx, sys, "todo", "", "")
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.True(t, list.Items[0].Escalated)
	me, err := f.svc.Me(ctx, sys)
	require.NoError(t, err)
	require.Equal(t, 1, me.PendingApprovals)
	adminList, err := f.svc.Approvals(ctx, deptAdmin, "todo", "", "")
	require.NoError(t, err)
	require.Len(t, adminList.Items, 1, "still with the department admin")
	_, err = f.svc.Decide(ctx, sys, KindDepartmentShare, req.ID, false, ApproveInput{Comment: "超时驳回"})
	require.NoError(t, err)
	adminList, err = f.svc.Approvals(ctx, deptAdmin, "todo", "", "")
	require.NoError(t, err)
	require.Empty(t, adminList.Items, "either side ends the request")
	done, err := f.svc.Approvals(ctx, sys, "done", "", "")
	require.NoError(t, err)
	require.Len(t, done.Items, 1)
}

func TestRegistrationWithAndWithoutApproval(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	store := f.svc.enrollment(ctx)
	out, err := store.Register(ctx, types.RegisterRequest{Username: "firstadmin", Email: "first@example.invalid", Password: "Test1972!"})
	require.NoError(t, err)
	require.Equal(t, "first_admin", out.Status)
	var sysUser types.User
	require.NoError(t, f.db.Where("username=?", "firstadmin").Take(&sysUser).Error)
	sys := Actor{TenantID: sysUser.TenantID, UserID: sysUser.ID}
	deptAdmin := f.user("deptadmin", false)

	d, err := f.svc.AddDepartment(ctx, sys, "公司部")
	require.NoError(t, err)
	opts, err := store.Options(ctx)
	require.NoError(t, err)
	require.True(t, opts.RequiresApproval)
	require.Len(t, opts.Departments, 1)
	require.False(t, opts.Departments[0].HasAdmin)

	out, err = store.Register(ctx, types.RegisterRequest{Username: "applicant", Email: "a@example.invalid", Password: "Test1972!", DepartmentID: d.ID})
	require.NoError(t, err)
	require.Equal(t, "pending", out.Status)
	require.Equal(t, ApproverSystemAdmin, out.Approver.Kind)
	status, err := store.Application(ctx, out.ApplicationID)
	require.NoError(t, err)
	require.Equal(t, "pending", status.Status)

	_, err = f.svc.SetDepartmentAdmins(ctx, sys, d.ID, []string{deptAdmin.UserID})
	require.NoError(t, err)
	status, err = store.Application(ctx, out.ApplicationID)
	require.NoError(t, err)
	require.Equal(t, ApproverDepartmentAdmin, status.Approver.Kind, "routed at read time")
	todo, err := f.svc.Approvals(ctx, deptAdmin, "todo", KindRegistration, "")
	require.NoError(t, err)
	require.Len(t, todo.Items, 1)
	_, err = f.svc.Decide(ctx, deptAdmin, KindRegistration, out.ApplicationID, true, ApproveInput{Comment: "欢迎"})
	require.NoError(t, err)
	status, err = store.Application(ctx, out.ApplicationID)
	require.NoError(t, err)
	require.Equal(t, "approved", status.Status)
	require.Equal(t, "欢迎", status.Comment)
	var member int64
	require.NoError(t, f.db.Table("bank_members m").Joins("JOIN users u ON u.id=m.user_id").Where("u.username=? AND m.department_id=?", "applicant", d.ID).Count(&member).Error)
	require.EqualValues(t, 1, member)

	settings, err := f.svc.Settings(ctx, sys)
	require.NoError(t, err)
	settings.RegistrationRequiresApproval = false
	_, err = f.svc.SaveSettings(ctx, sys, *settings)
	require.NoError(t, err)
	out, err = store.Register(ctx, types.RegisterRequest{Username: "direct", Email: "d@example.invalid", Password: "Test1972!", DepartmentID: d.ID})
	require.NoError(t, err)
	require.Equal(t, "active", out.Status)
	require.Empty(t, out.ApplicationID)
	var direct types.User
	require.NoError(t, f.db.Where("username=?", "direct").Take(&direct).Error)
	require.True(t, direct.IsActive)
	members, err := f.svc.AdminMembers(ctx, sys, AdminMemberQuery{Q: "direct", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, members.Items, 1)
	require.Equal(t, d.ID, members.Items[0].Department.ID)
}

func TestDepartmentLibraryCreatesSpaceTenantAndGrant(t *testing.T) {
	f := newFixture(t)
	f.svc.native = prepareFunc(func(ctx context.Context, kb *types.KnowledgeBase) error {
		kb.TenantID = types.MustTenantIDFromContext(ctx)
		kb.CreatorID, _ = types.UserIDFromContext(ctx)
		return nil
	})
	deptAdmin, member, other := f.user("deptadmin", false), f.user("member", false), f.user("other", false)
	dept := f.dept("营业部", deptAdmin, member)
	f.admins(dept, deptAdmin)
	ctx := context.Background()
	_, err := f.svc.CreateDepartmentLibrary(ctx, member, "", "部门库", "")
	require.ErrorIs(t, err, ErrForbidden)
	kb, err := f.svc.CreateDepartmentLibrary(ctx, deptAdmin, "", "部门库", "说明")
	require.NoError(t, err)
	var tenant types.Tenant
	require.NoError(t, f.db.Raw("SELECT t.* FROM tenants t JOIN bank_departments d ON d.tenant_id=t.id WHERE d.id=?", dept).Scan(&tenant).Error)
	require.Equal(t, "营业部·部门空间", tenant.Name)
	require.Equal(t, LevelManage, f.level(deptAdmin, kb).Level)
	require.Equal(t, LevelRead, f.level(member, kb).Level, "department_default_level")
	require.Equal(t, LevelNone, f.level(other, kb).Level)
	second, err := f.svc.CreateDepartmentLibrary(ctx, deptAdmin, "", "第二个", "")
	require.NoError(t, err)
	var n int64
	require.NoError(t, f.db.Table("knowledge_bases").Where("tenant_id=? AND id IN ?", tenant.ID, []string{kb, second}).Count(&n).Error)
	require.EqualValues(t, 2, n, "the space tenant is created once")
	ov, err := f.svc.Overview(ctx, member)
	require.NoError(t, err)
	require.Equal(t, 2, ov.Department.Total)
	require.Equal(t, "department", ov.Department.Items[0].Space)
}

type prepareFunc func(context.Context, *types.KnowledgeBase) error

func (p prepareFunc) PrepareKnowledgeBase(ctx context.Context, kb *types.KnowledgeBase) error {
	return p(ctx, kb)
}

// TestLevelGates drives the native-route gate the router installs on
// preview / content / download routes for libraries outside the caller's tenant.
func TestLevelGates(t *testing.T) {
	f := newFixture(t)
	owner, searcher, reader := f.user("owner", false), f.user("searcher", false), f.user("reader", false)
	kb := f.kb(owner, "原文库")
	f.grant(kb, owner, SubjectUser, searcher.UserID, LevelSearchOnly, false, false)
	f.grant(kb, owner, SubjectUser, reader.UserID, LevelRead, false, false)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		a := Actor{UserID: c.GetHeader("X-User")}
		require.NoError(t, f.db.Table("users").Select("tenant_id").Where("id=?", a.UserID).Row().Scan(&a.TenantID))
		caller := types.Caller{TenantID: a.TenantID, UserID: a.UserID, Role: types.TenantRoleContributor}
		ctx := types.WithCaller(c.Request.Context(), caller)
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: a.UserID})
		if c.GetHeader("X-API") == "" {
			ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Set("grant", &access.KBAccess{KnowledgeBase: &types.KnowledgeBase{ID: kb, TenantID: owner.TenantID}, Caller: caller, Permission: types.OrgRoleViewer})
		c.Next()
	})
	grantOf := func(c *gin.Context) (*access.KBAccess, bool) {
		v, ok := c.Get("grant")
		g, _ := v.(*access.KBAccess)
		return g, ok && g != nil
	}
	r.GET("/preview", f.svc.RequireLevel(grantOf, LevelRead, types.OrgRoleViewer), func(c *gin.Context) { c.String(200, "ok") })
	r.GET("/files", f.svc.RequireLevel(grantOf, LevelRead, types.OrgRoleViewer), func(request *gin.Context) { request.String(200, "ok") })
	r.GET("/download", f.svc.RequireLevel(grantOf, LevelDownload, types.OrgRoleEditor), func(c *gin.Context) { c.String(200, "ok") })
	call := func(path string, who Actor, api bool) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-User", who.UserID)
		if api {
			req.Header.Set("X-API", "1")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	code, body := call("/preview", searcher, false)
	require.Equal(t, 403, code)
	var msg struct{ Message string }
	require.NoError(t, json.Unmarshal([]byte(body), &msg))
	require.Equal(t, MessageSearchOnly, msg.Message)
	code, _ = call("/preview", reader, false)
	require.Equal(t, 200, code)
	code, body = call("/download", reader, false)
	require.Equal(t, 403, code)
	require.True(t, strings.Contains(body, MessageNoDownload))
	f.grant(kb, owner, SubjectGroup, "unused", LevelRead, false, false)
	require.NoError(t, f.db.Exec("UPDATE bank_kb_grants SET level='download' WHERE subject_id=?", reader.UserID).Error)
	code, _ = call("/download", reader, false)
	require.Equal(t, 200, code)
	// A non-Web principal gains nothing from bank grants: only its native
	// organization role counts (viewer: preview yes, download no).
	code, _ = call("/download", reader, true)
	require.Equal(t, 403, code)
	code, _ = call("/preview", owner, false)
	require.Equal(t, 200, code, "own tenant passes untouched")
	require.NoError(t, f.db.Create(&Governance{KBID: kb, TenantID: owner.TenantID, Revision: 1, Output: true, RestrictDownload: true}).Error)
	for _, path := range []string{"/files", "/preview", "/download"} {
		code, _ = call(path, reader, false)
		require.Equal(t, 403, code)
		code, _ = call(path, owner, true)
		require.Equal(t, 403, code)
		code, _ = call(path, owner, false)
		require.Equal(t, 200, code)
	}

	// The share decorator reports bank access to native guards for Web callers only.
	web := types.WithPrincipalAuthSource(types.WithPrincipal(types.WithCaller(context.Background(),
		types.Caller{TenantID: reader.TenantID, UserID: reader.UserID, Role: types.TenantRoleContributor}),
		types.Principal{Type: types.PrincipalWebUser, ID: reader.UserID}), types.AuthSourceWeb)
	d := &shareLookup{KBShareService: nil, space: f.svc}
	a, err := d.bankLevel(web, kb, reader.TenantID)
	require.NoError(t, err)
	require.Equal(t, LevelDownload, a.Level)
	a, err = d.bankLevel(web, kb, owner.TenantID)
	require.NoError(t, err)
	require.Equal(t, LevelNone, a.Level, "tenant mismatch gains nothing")
	libs, err := f.svc.ForeignLibraries(web, reader.UserID, LevelRead)
	require.NoError(t, err)
	require.Len(t, libs, 1)
}
