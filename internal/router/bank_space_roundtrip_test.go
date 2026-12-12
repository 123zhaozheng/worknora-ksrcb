package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/bankenrollment"
	"github.com/Tencent/WeKnora/internal/bankspace"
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

// enrollmentDB opens a disposable database with the native identity tables;
// the returned function applies every bank migration (SQLite 000054..000062,
// PostgreSQL 000138..000146).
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
	require.NoError(t, db.Exec("CREATE TABLE IF NOT EXISTS knowledge_bases(id varchar(36) PRIMARY KEY, name text, description text DEFAULT '', type varchar(32), tenant_id bigint, creator_id varchar(36), is_temporary boolean DEFAULT FALSE, created_at timestamp, updated_at timestamp, deleted_at timestamp)").Error)
	require.NoError(t, db.Exec("CREATE TABLE IF NOT EXISTS knowledges(id varchar(36) PRIMARY KEY, knowledge_base_id varchar(36), channel TEXT, deleted_at timestamp)").Error)
	return db, func() {
		dir, first := "../../migrations/sqlite", 54
		if engine == "postgres" {
			dir, first = "../../migrations/versioned", 138
		}
		files, e := filepath.Glob(dir + "/*_bank_*.up.sql")
		require.NoError(t, e)
		sort.Strings(files)
		for _, f := range files {
			var v int
			_, _ = fmt.Sscanf(filepath.Base(f), "%06d", &v)
			if v < first {
				continue
			}
			b, e := os.ReadFile(f)
			require.NoError(t, e)
			require.NoError(t, db.Exec(string(b)).Error, f)
		}
	}
}

type spaceReply struct {
	Success            bool            `json:"success"`
	Message            string          `json:"message"`
	RegistrationStatus string          `json:"registration_status"`
	ApplicationID      string          `json:"application_id"`
	Approver           json.RawMessage `json:"approver"`
	Token              string          `json:"token"`
	Data               json.RawMessage `json:"data"`
	User               types.User      `json:"user"`
}

// TestBankRegistrationRoundTrip exercises §3.2 and the registration approval
// through /api/v1/bank/space on the real native auth stack.
func TestBankRegistrationRoundTrip(t *testing.T) {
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
			v1 := r.Group("/api/v1")
			RegisterAuthRoutes(v1, h, &rbacGuards{cfg: cfg})
			space := bankspace.New(db, bankspace.Options{Enrollment: h.BankEnrollment})
			space.Register(v1)
			bankspace.RegisterPublic(v1, func(c *gin.Context) *bankenrollment.Store { return h.BankEnrollment(c.Request.Context()) })
			call := func(method, path, token string, body any) (int, spaceReply) {
				b, _ := json.Marshal(body)
				req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				var resp spaceReply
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
			status, opts := call("GET", "/bank/registration/options", "", nil)
			require.Equal(t, 200, status)
			require.Contains(t, string(opts.Data), `"stage":"first_admin"`)
			status, res := call("POST", "/auth/register", "", rec("banker", ""))
			require.Equal(t, 201, status)
			require.Equal(t, "first_admin", res.RegistrationStatus)
			status, admin := call("POST", "/auth/login", "", rec("banker", ""))
			require.Equal(t, 200, status)
			require.True(t, admin.User.IsSystemAdmin)
			status, _ = call("GET", "/bank/space/me", "", nil)
			require.Equal(t, 401, status)

			status, dept := call("POST", "/bank/space/admin/departments", admin.Token, map[string]string{"name": "合成运营部"})
			require.Equal(t, 200, status, dept.Message)
			var d struct{ ID string }
			require.NoError(t, json.Unmarshal(dept.Data, &d))
			status, opts = call("GET", "/bank/registration/options", "", nil)
			require.Equal(t, 200, status)
			require.Contains(t, string(opts.Data), `"requires_approval":true`)
			require.Contains(t, string(opts.Data), d.ID)

			status, _ = call("POST", "/auth/register", "", rec("staff", "no-such"))
			require.Equal(t, 400, status)
			status, res = call("POST", "/auth/register", "", rec("staff", d.ID))
			require.Equal(t, 201, status)
			require.Equal(t, "pending", res.RegistrationStatus)
			require.NotEmpty(t, res.ApplicationID)
			require.Contains(t, string(res.Approver), "system_admin")
			require.Empty(t, res.Token)
			status, app := call("GET", "/bank/registration/applications/"+res.ApplicationID, "", nil)
			require.Equal(t, 200, status)
			require.Contains(t, string(app.Data), `"status":"pending"`)
			status, _ = call("GET", "/bank/registration/applications/"+uuid.NewString(), "", nil)
			require.Equal(t, 404, status)
			status, _ = call("POST", "/auth/login", "", rec("staff", ""))
			require.Equal(t, 401, status)

			status, list := call("GET", "/bank/space/approvals?box=todo&kind=registration", admin.Token, nil)
			require.Equal(t, 200, status)
			require.Contains(t, string(list.Data), res.ApplicationID)
			status, _ = call("POST", "/bank/space/approvals/registration/"+res.ApplicationID+"/reject", admin.Token, map[string]string{})
			require.Equal(t, 400, status, "a rejection needs a comment")
			status, _ = call("POST", "/bank/space/approvals/registration/"+res.ApplicationID+"/approve", admin.Token, map[string]string{"comment": "欢迎"})
			require.Equal(t, 200, status)
			status, _ = call("POST", "/bank/space/approvals/registration/"+res.ApplicationID+"/approve", admin.Token, map[string]string{})
			require.Equal(t, 409, status)
			status, staff := call("POST", "/auth/login", "", rec("staff", ""))
			require.Equal(t, 200, status)
			require.NotNil(t, staff.User.BankDepartment)
			require.Equal(t, d.ID, staff.User.BankDepartment.ID)
			status, me := call("GET", "/bank/space/me", staff.Token, nil)
			require.Equal(t, 200, status)
			require.Contains(t, string(me.Data), "合成运营部")
			status, _ = call("GET", "/bank/space/admin/settings", staff.Token, nil)
			require.Equal(t, 403, status)
			var membership types.TenantMember
			require.NoError(t, db.Where("user_id=?", staff.User.ID).First(&membership).Error)
			require.Equal(t, types.TenantRoleContributor, membership.Role)

			status, settings := call("GET", "/bank/space/admin/settings", admin.Token, nil)
			require.Equal(t, 200, status)
			var st map[string]any
			require.NoError(t, json.Unmarshal(settings.Data, &st))
			st["registration_requires_approval"] = false
			status, saved := call("PUT", "/bank/space/admin/settings", admin.Token, st)
			require.Equal(t, 200, status, saved.Message)
			status, res = call("POST", "/auth/register", "", rec("direct", d.ID))
			require.Equal(t, 201, status)
			require.Equal(t, "active", res.RegistrationStatus)
			status, _ = call("POST", "/auth/login", "", rec("direct", ""))
			require.Equal(t, 200, status)
			for _, p := range []string{"/auth/register-by-invite", "/auth/auto-setup", "/auth/switch-tenant"} {
				c, _ := call("POST", p, staff.Token, nil)
				require.Equal(t, 404, c, p)
			}
		})
	}
}
