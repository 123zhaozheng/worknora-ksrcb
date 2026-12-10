package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func enrollmentDB(t *testing.T, engine string) (*gorm.DB, func()) {
	t.Helper()
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	var db *gorm.DB
	var err error
	if engine == "sqlite" {
		db, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "identity.sqlite")+"?_foreign_keys=on&_busy_timeout=15000&_journal_mode=WAL"), cfg)
	} else {
		dsn := os.Getenv("KXZ_TEST_PG_DSN")
		if dsn == "" {
			t.Skip("no disposable PostgreSQL test configuration")
		}
		u, e := url.Parse(dsn)
		require.NoError(t, e)
		require.Contains(t, []string{"127.0.0.1", "localhost", "::1"}, u.Hostname(), "use a disposable loopback PostgreSQL instance")
		pool, e := gorm.Open(postgres.Open(dsn), cfg)
		require.NoError(t, e)
		schema := "enroll_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		require.NoError(t, pool.Exec("CREATE SCHEMA "+schema).Error)
		t.Cleanup(func() {
			_ = pool.Exec("DROP SCHEMA " + schema + " CASCADE").Error
			sql, _ := pool.DB()
			_ = sql.Close()
		})
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		db, err = gorm.Open(postgres.Open(u.String()), cfg)
	}
	require.NoError(t, err)
	sql, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sql.Close() })
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.User{}, &types.TenantMember{}, &types.StorageBackend{}, &types.AuthToken{}))
	return db, func() {
		path := "../../migrations/sqlite/000057_bank_enrollment.up.sql"
		if engine == "postgres" {
			path = "../../migrations/versioned/000141_bank_enrollment.up.sql"
		}
		b, e := os.ReadFile(path)
		require.NoError(t, e)
		require.NoError(t, db.Exec(string(b)).Error)
	}
}

type enrollmentReply struct {
	Stage struct {
		Stage       string                    `json:"stage"`
		Departments []types.BankDepartmentRef `json:"departments"`
	} `json:"bank_registration"`
	RegistrationStatus string          `json:"registration_status"`
	Token              string          `json:"token"`
	Data               json.RawMessage `json:"data"`
	User               types.User      `json:"user"`
}

func TestBankEnrollmentHTTP(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db, migrate := enrollmentDB(t, engine)
			migrate()
			t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", "knowledge")
			t.Setenv("KXZ_ALLOW_FIRST_ADMIN", "true")
			t.Setenv("STORAGE_TYPE", "local")
			enabled := true
			cfg := &config.Config{Auth: &config.AuthConfig{RegistrationMode: "self_serve"}, Tenant: &config.TenantConfig{EnableRBAC: &enabled}}
			userRepo := repository.NewUserRepository(db)
			tokens := repository.NewAuthTokenRepository(db)
			tenants := service.NewTenantService(repository.NewTenantRepository(db), repository.NewStorageBackendRepository(db), nil)
			members := service.NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, userRepo, tokens)
			auth := service.NewUserService(cfg, userRepo, tokens, tenants, members, nil)
			h := handler.NewAuthHandler(cfg, auth, tenants, nil, nil)
			h.EnableBankEnrollment(db)
			gin.SetMode(gin.TestMode)
			r := gin.New()
			r.ContextWithFallback = true
			r.Use(middleware.ErrorHandler(), middleware.Auth(tenants, auth, members, nil, cfg))
			RegisterAuthRoutes(r.Group("/api/v1"), h, &rbacGuards{cfg: cfg})
			call := func(method, path, token string, body any) (int, enrollmentReply) {
				b, _ := json.Marshal(body)
				req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				var resp enrollmentReply
				_ = json.Unmarshal(w.Body.Bytes(), &resp)
				return w.Code, resp
			}
			rec := func(user, dept string) map[string]string {
				v := map[string]string{"username": user, "email": user + "@example.invalid", "password": "TestPass1972!"}
				if dept != "" {
					v["department_id"] = dept
				}
				return v
			}
			t.Setenv("KXZ_ALLOW_FIRST_ADMIN", "false")
			h.EnableBankEnrollment(db)
			_, info := call("GET", "/auth/config", "", nil)
			require.Equal(t, "setup_locked", info.Stage.Stage)
			status, _ := call("POST", "/auth/register", "", rec("locked", ""))
			require.Equal(t, 403, status)
			t.Setenv("KXZ_ALLOW_FIRST_ADMIN", "true")
			h.EnableBankEnrollment(db)
			_, info = call("GET", "/auth/config", "", nil)
			require.Equal(t, "first_admin", info.Stage.Stage)
			require.Empty(t, info.Stage.Departments)
			var wg sync.WaitGroup
			winner := make(chan string, 5)
			codes := make(chan int, 5)
			for i := 0; i < 5; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					name := fmt.Sprintf("banker%02d", i)
					status, res := call("POST", "/auth/register", "", rec(name, ""))
					codes <- status
					if status == 201 && res.RegistrationStatus == "first_admin" {
						winner <- name
					}
				}()
			}
			wg.Wait()
			close(winner)
			close(codes)
			var owners []string
			for n := range winner {
				owners = append(owners, n)
			}
			require.Len(t, owners, 1)
			for c := range codes {
				require.Contains(t, []int{201, 400}, c)
			}
			_, info = call("GET", "/auth/config", "", nil)
			require.Equal(t, "employee", info.Stage.Stage)
			require.Empty(t, info.Stage.Departments)
			status, admin := call("POST", "/auth/login", "", rec(owners[0], ""))
			require.Equal(t, 200, status)
			require.NotEmpty(t, admin.Token)
			require.True(t, admin.User.IsSystemAdmin)
			require.Nil(t, admin.User.BankDepartment)
			bp := "/system/admin/bank"
			status, _ = call("POST", bp+"/departments", admin.Token, map[string]string{"name": "合成运营部"})
			require.Equal(t, 201, status)
			_, info = call("GET", "/auth/config", "", nil)
			require.Len(t, info.Stage.Departments, 1)
			dept := info.Stage.Departments[0]
			status, _ = call("POST", "/auth/register", "", rec("staff", "no-such"))
			require.Equal(t, 400, status)
			status, receipt := call("POST", "/auth/register", "", rec("staff", dept.ID))
			require.Equal(t, 201, status)
			require.Equal(t, "pending", receipt.RegistrationStatus)
			require.Empty(t, receipt.Token)
			status, _ = call("POST", "/auth/login", "", rec("staff", ""))
			require.Equal(t, 401, status)
			_, pending := call("GET", bp+"/enrollments", admin.Token, nil)
			var apps []struct {
				ID    string
				Email string
			}
			require.NoError(t, json.Unmarshal(pending.Data, &apps))
			require.Len(t, apps, 1)
			path := bp + "/enrollments/" + apps[0].ID
			status, _ = call("PATCH", bp+"/departments/"+dept.ID, admin.Token, map[string]bool{"enabled": false})
			require.Equal(t, 200, status)
			status, _ = call("POST", path+"/approve", admin.Token, nil)
			require.Equal(t, 400, status)
			status, _ = call("PATCH", bp+"/departments/"+dept.ID, admin.Token, map[string]bool{"enabled": true})
			require.Equal(t, 200, status)
			status, _ = call("POST", path+"/approve", admin.Token, nil)
			require.Equal(t, 200, status)
			status, _ = call("POST", path+"/approve", admin.Token, nil)
			require.Equal(t, 409, status)
			status, staff := call("POST", "/auth/login", "", rec("staff", ""))
			require.Equal(t, 200, status)
			require.NotEmpty(t, staff.Token)
			require.False(t, staff.User.IsSystemAdmin)
			require.False(t, staff.User.CanAccessAllTenants)
			require.NotEqual(t, admin.User.TenantID, staff.User.TenantID)
			require.Equal(t, &dept, staff.User.BankDepartment)
			var membership types.TenantMember
			require.NoError(t, db.Where("user_id=?", staff.User.ID).First(&membership).Error)
			require.Equal(t, types.TenantRoleContributor, membership.Role)
			status, me := call("GET", "/auth/me", staff.Token, nil)
			require.Equal(t, 200, status)
			var self struct{ User types.UserInfo }
			require.NoError(t, json.Unmarshal(me.Data, &self))
			require.Equal(t, &dept, self.User.BankDepartment)
			status, _ = call("GET", bp+"/departments", staff.Token, nil)
			require.Equal(t, 403, status)
			status, _ = call("POST", "/auth/register", "", rec("refused", dept.ID))
			require.Equal(t, 201, status)
			_, pending = call("GET", bp+"/enrollments", admin.Token, nil)
			require.NoError(t, json.Unmarshal(pending.Data, &apps))
			require.Len(t, apps, 1)
			status, _ = call("POST", bp+"/enrollments/"+apps[0].ID+"/reject", admin.Token, nil)
			require.Equal(t, 200, status)
			status, _ = call("POST", "/auth/login", "", rec("refused", ""))
			require.Equal(t, 401, status)
			var count int64
			require.NoError(t, db.Table("bank_enrollments").Where("password_hash<>''").Count(&count).Error)
			require.Zero(t, count)
			require.NoError(t, db.Model(&types.User{}).Where("is_system_admin=?", true).Count(&count).Error)
			require.EqualValues(t, 1, count)
			for _, p := range []string{"/auth/register-by-invite", "/auth/auto-setup", "/auth/switch-tenant"} {
				c, _ := call("POST", p, staff.Token, nil)
				require.Equal(t, 404, c, p)
			}
		})
	}
}

func TestBankEnrollmentLegacyAndRollback(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine+"/legacy", func(t *testing.T) {
			db, migrate := enrollmentDB(t, engine)
			tenant := types.Tenant{Name: "历史记录", Status: "active"}
			require.NoError(t, db.Create(&tenant).Error)
			old := types.User{ID: uuid.NewString(), Username: "history", Email: "history@example.invalid", PasswordHash: "never-usable", IsActive: true, TenantID: tenant.ID}
			require.NoError(t, db.Create(&old).Error)
			require.NoError(t, db.Delete(&old).Error)
			migrate()
			s := bankenrollment.Store{DB: db, AllowFirstAdmin: true}
			ctx := t.Context()
			p, err := s.Policy(ctx)
			require.NoError(t, err)
			require.Equal(t, "employee", p.Stage)
			_, err = s.Register(ctx, types.RegisterRequest{Username: "new", Email: "new@example.invalid", Password: "Test1972!"})
			require.ErrorIs(t, err, bankenrollment.ErrDepartment)
			require.NoError(t, db.Unscoped().Delete(&old).Error)
			p, err = s.Policy(ctx)
			require.NoError(t, err)
			require.Equal(t, "employee", p.Stage, "permanent installation mark survives native account removal")
			down := "../../migrations/sqlite/000057_bank_enrollment.down.sql"
			if engine == "postgres" {
				down = "../../migrations/versioned/000141_bank_enrollment.down.sql"
			}
			script, err := os.ReadFile(down)
			require.NoError(t, err)
			require.Error(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(script)).Error }))
			p, err = s.Policy(ctx)
			require.NoError(t, err)
			require.Equal(t, "employee", p.Stage)
		})
		t.Run(engine+"/rollback", func(t *testing.T) {
			db, migrate := enrollmentDB(t, engine)
			migrate()
			s := bankenrollment.Store{DB: db, AllowFirstAdmin: true, CreatePartition: func(_ context.Context, tx *gorm.DB, _ string) (uint64, error) {
				row := types.Tenant{Name: "incomplete", Status: "active"}
				if err := tx.Create(&row).Error; err != nil {
					return 0, err
				}
				return 0, errors.New("injected provisioning failure")
			}}
			ctx := t.Context()
			_, err := s.Register(ctx, types.RegisterRequest{Username: "new", Email: "new@example.invalid", Password: "Test1972!"})
			require.ErrorContains(t, err, "injected")
			p, err := s.Policy(ctx)
			require.NoError(t, err)
			require.Equal(t, "first_admin", p.Stage)
			for _, table := range []string{"users", "tenants", "tenant_members", "bank_enrollments"} {
				var n int64
				require.NoError(t, db.Table(table).Count(&n).Error)
				require.Zero(t, n, table)
			}
		})
	}
}
