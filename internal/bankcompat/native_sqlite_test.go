//go:build cgo

package bankcompat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"github.com/Tencent/WeKnora/internal/bankpublication"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func syntheticActor(tenant uint64) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: tenant, UserID: "fictional-viewer", Role: types.TenantRoleViewer})
	ctx = types.WithExecutionTenant(ctx, tenant)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "fictional-viewer"})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func TestOrdinaryNativeSQLiteSearchAdmitsOnlyAnExplicitVerifiedScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	exec := func(sql string, args ...any) {
		t.Helper()
		if e := db.Exec(sql, args...).Error; e != nil {
			t.Fatal(e)
		}
	}
	exec("CREATE TABLE tenant_members(tenant_id INTEGER,user_id TEXT,role TEXT,status TEXT,deleted_at DATETIME)")
	exec("CREATE TABLE knowledge_bases(id TEXT PRIMARY KEY,tenant_id INTEGER,is_temporary BOOL,type TEXT,deleted_at DATETIME)")
	exec("CREATE TABLE bank_access_libraries(tenant_id INTEGER,kb_id TEXT,PRIMARY KEY(tenant_id,kb_id))")
	exec("CREATE TABLE knowledges(id TEXT PRIMARY KEY,tenant_id INTEGER,knowledge_base_id TEXT,title TEXT,parse_status TEXT,enable_status TEXT,channel TEXT,deleted_at DATETIME)")
	exec("CREATE TABLE chunks(id TEXT PRIMARY KEY,tenant_id INTEGER,knowledge_base_id TEXT,knowledge_id TEXT,content TEXT,chunk_index INTEGER,is_enabled BOOL,index_status TEXT,chunk_type TEXT,deleted_at DATETIME)")
	exec("INSERT INTO tenant_members VALUES (9,'fictional-viewer','viewer','active',NULL)")
	for _, id := range []string{"operations", "branch-guide", "unselected", "controlled"} {
		exec("INSERT INTO knowledge_bases VALUES (?,9,0,'document',NULL)", id)
	}
	exec("INSERT INTO knowledge_bases VALUES ('temporary',9,1,'document',NULL),('faq',9,0,'faq',NULL),('other-workspace',8,0,'document',NULL)")
	exec("INSERT INTO bank_access_libraries VALUES (9,'controlled')")
	doc := func(tenant uint64, kb, id, title, body, channel, indexStatus, kind string) {
		t.Helper()
		exec("INSERT INTO knowledges VALUES (?,?,?,?,'completed','enabled',?,NULL)", id, tenant, kb, title, channel)
		exec("INSERT INTO chunks VALUES (?,?,?,?,?,0,1,?,?,NULL)", "chunk-"+id, tenant, kb, id, body, indexStatus, kind)
	}
	doc(9, "operations", "operations-1", "运营柜面交接指引", "第三条：离岗前双人复核现金余额，在交接登记簿签名。", "web", "ready", "text")
	doc(9, "branch-guide", "branch-1", "网点凭证核销办法", "第七条：双人复核作废凭证。凭证编号字段固定为 P_%40。", "web", "ready", "text")
	doc(9, "operations", "operations-2", "登记表编号规范", "第六条：归档时核对日期和有效凭证。", "web", "ready", "text")
	doc(9, "unselected", "unselected-1", "非所选作业手册", "未选资料：双人复核。", "web", "ready", "text")
	doc(9, "controlled", "controlled-1", "不应显示的受控制度", "受控资料：双人复核。", bankpublication.NativeChannel, "ready", "text")
	doc(9, "operations", "orphan-1", "不应显示的治理文档", "治理来源：双人复核。", bankpublication.NativeChannel, "ready", "text")
	doc(9, "operations", "unready-1", "未就绪材料", "未就绪来源：双人复核。", "web", "pending", "text")
	doc(9, "operations", "summary-1", "非原生正文", "摘要来源：双人复核。", "web", "ready", "summary")
	doc(8, "other-workspace", "foreign-1", "外空间柜面流程", "外空间来源：双人复核。", "web", "ready", "text")

	gin.SetMode(gin.TestMode)
	g := gin.New()
	gatewayReached := 0
	viewer := func(c *gin.Context) { gatewayReached++; c.Next() }
	if Register(g.Group("/api/v1"), nil, viewer) || !Register(g.Group("/api/v1"), db, viewer) {
		t.Fatal("feature must report only a mounted route")
	}
	web := bankaccess.BindInteractiveRequest(syntheticActor(9))
	call := func(c context.Context, in string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/bank/ordinary/search", strings.NewReader(in)).WithContext(c)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		g.ServeHTTP(resp, req)
		return resp
	}
	with := func(c context.Context, q string, ids ...string) *httptest.ResponseRecorder {
		b, err := json.Marshal(input{KBIDs: ids, Query: q})
		if err != nil {
			t.Fatal(err)
		}
		return call(c, string(b))
	}
	result := func(q string, expected []string, ids ...string) []hit {
		t.Helper()
		resp := with(web, q, ids...)
		var payload struct {
			Data []hit `json:"data"`
		}
		if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &payload) != nil || payload.Data == nil ||
			resp.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(resp.Code, resp.Body.String())
		}
		got := make([]string, 0, len(payload.Data))
		for _, h := range payload.Data {
			got = append(got, h.DocumentID)
		}
		if !slices.Equal(got, expected) {
			t.Fatalf("selected %v got=%v expected=%v", ids, got, expected)
		}
		return payload.Data
	}
	one := result("双人复核", []string{"operations-1"}, "operations")
	if !strings.Contains(one[0].Excerpt, "交接登记簿") {
		t.Fatal("native body clause absent")
	}
	two := result("双人复核", []string{"branch-1", "operations-1"}, "operations", "branch-guide")
	if !strings.Contains(two[0].Excerpt, "第七条") || !strings.Contains(two[1].Excerpt, "第三条") {
		t.Fatal("actual clauses absent from their independently selected libraries")
	}
	result("登记表编号", []string{"operations-2"}, "operations")
	result("P_%40", []string{"branch-1"}, "branch-guide")
	result("没有本条虚构命中", []string{}, "operations")
	const denied = `{"code":"scope_not_available","message":"scope_not_available","success":false}`
	for _, unavailable := range []string{"controlled", "other-workspace", "temporary", "faq", "missing-fixture"} {
		r := with(web, "双人复核", "operations", unavailable)
		if r.Code != 404 || r.Body.String() != denied {
			t.Fatalf("whole request was not denied for known fixture %s: %d %s", unavailable, r.Code, r.Body)
		}
	}
	for _, ctx := range []context.Context{syntheticActor(9), logger.CloneContext(web), bankaccess.WithoutHumanAccess(web), types.WithExecutionTenant(web, 8)} {
		w := with(ctx, "双人复核", "operations")
		if w.Code != 404 || w.Body.String() != denied {
			t.Fatalf("unverified context accepted: %d %s", w.Code, w.Body)
		}
	}
	if w := call(web, `{"kb_ids":["operations"],"query":"复核","agent_id":"fictional"}`); w.Code != 400 ||
		strings.Contains(w.Body.String(), "fictional") {
		t.Fatalf("non-search fields allowed or exposed: %d %s", w.Code, w.Body)
	}
	if gatewayReached == 0 {
		t.Fatal("missing native viewer middleware")
	}

	// Reclassify an existing selected ordinary library after native admission
	// but before body filtering. The in-query whole-set guard must return
	// nothing even if a previously verified selection reaches this leaf.
	wanted, err := validate(input{KBIDs: []string{"operations", "branch-guide"}, Query: "双人复核"})
	if err != nil {
		t.Fatal(err)
	}
	actor, _ := bankaccess.ActorFromContext(web)
	repo := newRepository(db)
	previous, err := repo.confirm(web, actor, wanted)
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO bank_access_libraries VALUES (9,'branch-guide')")
	if rows, err := repo.lexical(web, actor, previous, wanted.term); err != nil || len(rows) != 0 {
		t.Fatalf("lexical SQL admitted a changed selection; count=%d err=%v", len(rows), err)
	}
	if w := with(web, "双人复核", "operations", "branch-guide"); w.Code != 404 || w.Body.String() != denied {
		t.Fatalf("changed marker retained partial release: %d %s", w.Code, w.Body)
	}
	exec("DROP TABLE chunks")
	// Missing body storage would return 503 if contacted. An unproven
	// selection must deny before touching the native lexical relation.
	if w := with(web, "双人复核", "operations", "branch-guide"); w.Code != 404 || w.Body.String() != denied {
		t.Fatalf("mixed selection reached body SQL: %d %s", w.Code, w.Body)
	}
	if w := with(web, "双人复核", "operations"); w.Code != 503 || strings.Contains(w.Body.String(), "双人复核") {
		t.Fatalf("unavailable body store changed to silent empty/fallback: %d %s", w.Code, w.Body)
	}
	exec("UPDATE tenant_members SET status='suspended' WHERE tenant_id=9")
	if w := with(web, "双人复核", "operations"); w.Code != 404 || w.Body.String() != denied {
		t.Fatalf("revoked member reached body SQL: %d %s", w.Code, w.Body)
	}
}

func TestStrictOrdinarySearchJSON(t *testing.T) {
	for _, example := range []string{
		`{}`, `{"kb_ids":[],"query":"复核"}`, `{"kb_ids":["operations"],"query":null}`,
		`{"kb_ids":["operations"],"kb_ids":["controlled"],"query":"复核"}`,
		`{"kb_ids":["operations"],"query":"复核","query":"登记"}`,
		`{"kb_ids":["operations"],"query":"复核"} {}`,
		fmt.Sprintf(`{"kb_ids":["operations"],"query":%q}`, strings.Repeat("文", maxTermRunes+1)),
	} {
		if _, err := parse(strings.NewReader(example)); err != errInvalid {
			t.Fatalf("invalid ordinary JSON accepted: %v", err)
		}
	}
}
