package bankconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func fixture(t *testing.T, pg bool) (*Store, owner, string, string) {
	t.Helper()
	conf := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	var db *gorm.DB
	var e error
	rel := "sqlite/000059"
	if pg {
		d := os.Getenv("KXZ_CONNECTOR_TEST_PG_DSN")
		if d == "" {
			t.Skip("set KXZ_CONNECTOR_TEST_PG_DSN for isolated PostgreSQL test")
		}
		base, err := gorm.Open(postgres.Open(d), conf)
		require.NoError(t, err)
		schema := "kxz_connector_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		require.NoError(t, base.Exec("CREATE SCHEMA "+schema).Error)
		t.Cleanup(func() { base.Exec("DROP SCHEMA " + schema + " CASCADE"); sql, _ := base.DB(); sql.Close() })
		u, e := url.Parse(d)
		require.NoError(t, e)
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		db, e = gorm.Open(postgres.Open(u.String()), conf)
		require.NoError(t, e)
		rel = "versioned/000143"
	} else {
		db, e = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "synthetic.sqlite")+"?_busy_timeout=5000&_journal_mode=WAL"), conf)
		require.NoError(t, e)
	}
	con, e := db.DB()
	require.NoError(t, e)
	t.Cleanup(func() { con.Close() })
	for _, sql := range []string{
		"CREATE TABLE users(id varchar(36) PRIMARY KEY,tenant_id bigint,is_active boolean,deleted_at timestamp,username varchar(100) DEFAULT '',email varchar(255) DEFAULT '',is_system_admin boolean DEFAULT FALSE,created_at timestamp)",
		"CREATE TABLE tenants(id bigint PRIMARY KEY,status varchar(16),deleted_at timestamp)",
		"CREATE TABLE tenant_members(user_id varchar(36),tenant_id bigint,status varchar(16),role varchar(16),deleted_at timestamp)",
		"CREATE TABLE knowledge_bases(id varchar(36) PRIMARY KEY,tenant_id bigint,creator_id varchar(36),name text,type text,is_temporary boolean,embedding_model_id varchar(36),deleted_at timestamp,description text DEFAULT '',updated_at timestamp,created_at timestamp)",
		"CREATE TABLE organizations(id varchar(36) PRIMARY KEY,deleted_at timestamp)",
		"CREATE TABLE organization_tenant_members(organization_id varchar(36),tenant_id bigint)",
		"CREATE TABLE kb_shares(id varchar(36) PRIMARY KEY,knowledge_base_id varchar(36),organization_id varchar(36),source_tenant_id bigint,deleted_at timestamp)",
		"CREATE TABLE bank_share_requests(id varchar(36) PRIMARY KEY,kb_id varchar(36),status text)",
		"CREATE TABLE bank_departments(id varchar(36) PRIMARY KEY,name varchar(80),enabled boolean,tenant_id bigint)",
		"CREATE TABLE bank_settings(id integer PRIMARY KEY,registration_requires_approval boolean,approver_rule varchar(32),escalate_after_days int,plaza_max_level varchar(16),plaza_watermark boolean,department_default_level varchar(16),updated_at timestamp,updated_by varchar(36))",
		"CREATE TABLE bank_members(user_id varchar(36) PRIMARY KEY,department_id varchar(36),joined_at timestamp)",
		"CREATE TABLE bank_department_admins(department_id varchar(36),user_id varchar(36))",
		"CREATE TABLE bank_user_groups(id varchar(36) PRIMARY KEY,owner_user_id varchar(36),name varchar(80),created_at timestamp,updated_at timestamp)",
		"CREATE TABLE bank_user_group_members(group_id varchar(36),user_id varchar(36),role varchar(16))",
		"CREATE TABLE bank_kb_grants(id varchar(36) PRIMARY KEY,kb_id varchar(36),owner_tenant_id bigint,subject_type varchar(16),subject_id varchar(36),level varchar(16),watermark boolean,reshare boolean,category varchar(40),created_by varchar(36),created_at timestamp)",
		"CREATE TABLE chunks(id varchar(36) PRIMARY KEY,tenant_id bigint,knowledge_base_id varchar(36),knowledge_id varchar(36),is_enabled boolean,index_status text,chunk_type text,chunk_index int,content text,deleted_at timestamp)",
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	require.NoError(t, db.Migrator().CreateTable(&types.Knowledge{}))
	data, e := os.ReadFile("../../migrations/" + rel + "_bank_connector_grants.up.sql")
	require.NoError(t, e)
	require.NoError(t, db.Exec(string(data)).Error)
	require.NoError(t, db.Exec("CREATE TABLE bank_enrolled_readers(kb_id VARCHAR(128),user_id VARCHAR(36),department_id VARCHAR(128),PRIMARY KEY(kb_id,user_id))").Error)
	next := "sqlite/000060"
	if pg {
		next = "versioned/000144"
	}
	second, e := os.ReadFile("../../migrations/" + next + "_bank_connector_published.up.sql")
	require.NoError(t, e)
	require.NoError(t, db.Exec(string(second)).Error)
	third := "sqlite/000061"
	if pg {
		third = "versioned/000145"
	}
	conns, e := os.ReadFile("../../migrations/" + third + "_bank_connector_connections.up.sql")
	require.NoError(t, e)
	require.NoError(t, db.Exec(string(conns)).Error)
	plaza := "sqlite/000071"
	if pg {
		plaza = "versioned/000155"
	}
	batches, e := os.ReadFile("../../migrations/" + plaza + "_bank_plaza_batches.up.sql")
	require.NoError(t, e)
	require.NoError(t, db.Exec(string(batches)).Error)

	o := owner{1, uuid.NewString()}
	kb := uuid.NewString()
	other := uuid.NewString()
	require.NoError(t, db.Exec("INSERT INTO tenants VALUES(1,'active',NULL),(2,'active',NULL)").Error)
	require.NoError(t, db.Exec("INSERT INTO users(id,tenant_id,is_active,deleted_at) VALUES(?,1,TRUE,NULL),(?,2,TRUE,NULL)", o.user, other).Error)
	require.NoError(t, db.Exec("INSERT INTO tenant_members VALUES(?,1,'active','contributor',NULL),(?,2,'active','owner',NULL)", o.user, other).Error)
	require.NoError(t, db.Exec("INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary,embedding_model_id,deleted_at) VALUES(?,1,?,'个人规则','document',FALSE,'',NULL)", kb, o.user).Error)
	return New(db), o, kb, other
}
func exercise(t *testing.T, pg bool) {
	s, o, kb, other := fixture(t, pg)
	ctx := context.Background()
	db := s.db
	foreign := uuid.NewString()
	require.NoError(t, db.Exec("INSERT INTO knowledge_bases(id,tenant_id,creator_id,name,type,is_temporary,embedding_model_id,deleted_at) VALUES(?,2,?,'another','document',FALSE,'',NULL)", foreign, other).Error)
	add := func(ten int, lib, kind, status, enable, body string) *types.Knowledge {
		r := types.Knowledge{TenantID: uint64(ten), KnowledgeBaseID: lib, Type: kind, Title: body, Source: kind, Channel: "web", ParseStatus: status, EnableStatus: enable}
		require.NoError(t, db.Create(&r).Error)
		require.NoError(t, db.Exec("INSERT INTO chunks VALUES(?,?,?,?,TRUE,'ready','text',0,?,NULL)", uuid.NewString(), ten, lib, r.ID, body).Error)
		return &r
	}
	own := add(1, kb, "file", "completed", "enabled", "可见样本-审批")
	otherDoc := add(2, foreign, "file", "completed", "enabled", "隔离测试")
	dft := add(1, kb, "manual", "draft", "disabled", "不可见草稿")
	add(1, kb, "file", "failed", "enabled", "解析失败不可见")
	r, token, e := s.issue(ctx, o, kb, "昆小智验收", catalog)
	require.NoError(t, e)
	c := credential{r.ID, hash(token)}
	for _, tc := range []struct {
		o     owner
		kb    string
		tools []string
	}{{o, foreign, catalog}, {owner{1, other}, kb, catalog}, {owner{2, o.user}, kb, catalog}, {o, kb, []string{"ask"}}, {o, kb, []string{}}, {o, kb, []string{"add_document", "add_document"}}} {
		_, _, e = s.issue(ctx, tc.o, tc.kb, "验收", tc.tools)
		require.Error(t, e)
	}
	got, e := s.call(ctx, c, "list_knowledge_bases", args{})
	require.NoError(t, e)
	require.Contains(t, fmt.Sprint(got), kb)
	for _, tool := range []string{"list_documents", "read_document", "grep_chunks"} {
		got, e = s.call(ctx, c, tool, args{ID: own.ID, Query: "审批"})
		require.NoError(t, e)
		require.Contains(t, fmt.Sprint(got), "可见样本")
		require.NotContains(t, fmt.Sprint(got), "不可见")
		require.NotContains(t, fmt.Sprint(got), "隔离测试")
	}
	for _, doc := range []string{otherDoc.ID, dft.ID} {
		got, e = s.call(ctx, c, "read_document", args{ID: doc})
		require.ErrorIs(t, e, denied)
		require.Nil(t, got)
	}
	got, e = s.call(ctx, c, "grep_chunks", args{Query: "%"})
	require.NoError(t, e)
	require.Empty(t, got)
	rd, tok, e := s.issue(ctx, o, kb, "只读", []string{"list_documents"})
	require.NoError(t, e)
	_, e = s.call(ctx, credential{rd.ID, hash(tok)}, "add_document", args{Title: "t", Content: "c"})
	require.ErrorIs(t, e, denied)
	draft, e := s.call(ctx, c, "add_document", args{Title: "测试草稿", Content: "# 本人草稿\n\n合成样本。"})
	require.NoError(t, e)
	id := draft.(map[string]any)["document_id"].(string)
	got, e = s.call(ctx, c, "read_document", args{ID: id})
	require.ErrorIs(t, e, denied)
	require.Nil(t, got)
	_, e = s.call(ctx, c, "add_document", args{Title: "unsafe", Content: "[active](https://example.invalid)"})
	require.ErrorIs(t, e, invalid)
	_, e = s.call(ctx, c, "delete_document", args{ID: own.ID, Revision: 1})
	require.ErrorIs(t, e, denied)
	different, dt, e := s.issue(ctx, o, kb, "第二连接", catalog)
	require.NoError(t, e)
	_, e = s.call(ctx, credential{different.ID, hash(dt)}, "update_document", args{ID: id, Revision: 1, Title: "测试", Content: "不能改"})
	require.ErrorIs(t, e, denied)
	var wg sync.WaitGroup
	ch := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			_, err := s.call(ctx, c, "update_document", args{ID: id, Revision: 1, Title: "测试更新", Content: "并发比较更新"})
			ch <- err
		})
	}
	wg.Wait()
	close(ch)
	won := 0
	for result := range ch {
		if result == nil {
			won++
		}
	}
	require.Equal(t, 1, won)
	_, e = s.call(ctx, c, "delete_document", args{ID: id, Revision: 1})
	require.ErrorIs(t, e, denied)
	_, e = s.call(ctx, c, "delete_document", args{ID: id, Revision: 2})
	require.NoError(t, e)
	another, e := s.call(ctx, c, "add_document", args{Title: "人工发布测试", Content: "合成文本"})
	require.NoError(t, e)
	newID := another.(map[string]any)["document_id"].(string)
	require.NoError(t, db.Exec("UPDATE knowledges SET parse_status='completed',enable_status='enabled' WHERE id=?", newID).Error)
	_, e = s.call(ctx, c, "delete_document", args{ID: newID, Revision: 1})
	require.ErrorIs(t, e, denied)
	renamed, e := s.call(ctx, c, "add_document", args{Title: "初始名称", Content: "合成文本"})
	require.NoError(t, e)
	renamedID := renamed.(map[string]any)["document_id"].(string)
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id=?", renamedID).Update("title", "员工手动改名").Error)
	_, e = s.call(ctx, c, "delete_document", args{ID: renamedID, Revision: 1})
	require.ErrorIs(t, e, denied)
	// A library shared to the owner at read level is offered read-only
	// ("published" tools over native derived text); withdrawing the bank
	// grant cuts the application off on the next call.
	_, _, e = s.issueScoped(ctx, o, foreign, "共享只读", publishedTools, "published")
	require.ErrorIs(t, e, denied, "no Web actor and no grant")
	web := types.WithCaller(ctx, types.Caller{TenantID: o.tenant, UserID: o.user, Role: types.TenantRoleContributor})
	web = types.WithPrincipal(web, types.Principal{Type: types.PrincipalWebUser, ID: o.user})
	web = types.WithPrincipalAuthSource(web, types.AuthSourceWeb)
	_, _, e = s.issueScoped(web, o, foreign, "共享只读", publishedTools, "published")
	require.ErrorIs(t, e, denied, "no bank grant yet")
	require.NoError(t, db.Exec("INSERT INTO bank_kb_grants(id,kb_id,owner_tenant_id,subject_type,subject_id,level,watermark,reshare,created_by,created_at) VALUES(?,?,2,'user',?,'search_only',FALSE,FALSE,?,CURRENT_TIMESTAMP)", uuid.NewString(), foreign, o.user, other).Error)
	_, _, e = s.issueScoped(web, o, foreign, "共享只读", publishedTools, "published")
	require.ErrorIs(t, e, denied, "search_only is below read")
	require.NoError(t, db.Exec("UPDATE bank_kb_grants SET level='read' WHERE kb_id=?", foreign).Error)
	sr, stok, e := s.issueScoped(web, o, foreign, "共享只读", publishedTools, "published")
	require.NoError(t, e)
	sc := credential{sr.ID, hash(stok)}
	got, e = s.call(ctx, sc, "search_published", args{Query: "隔离"})
	require.NoError(t, e)
	require.Contains(t, fmt.Sprint(got), otherDoc.ID)
	_, e = s.call(ctx, sc, "add_document", args{Title: "x", Content: "y"})
	require.ErrorIs(t, e, denied)
	// Switching from a direct grant to a plaza-only one keeps the connector
	// alive, but limits all three published tools to the approved version.
	require.NoError(t, db.Exec("UPDATE bank_kb_grants SET subject_type='plaza',subject_id='*' WHERE kb_id=?", foreign).Error)
	got, e = s.call(ctx, sc, "list_published_documents", args{})
	require.NoError(t, e)
	require.Empty(t, got)
	require.NoError(t, db.Exec(`INSERT INTO bank_plaza_batch_items
		(request_id,kb_id,knowledge_id,document_revision,source_updated_at,file_hash,title,grant_id)
		SELECT ?,g.kb_id,k.id,k.document_revision,k.updated_at,COALESCE(k.file_hash,''),k.title,g.id
		FROM knowledges k JOIN bank_kb_grants g ON g.kb_id=k.knowledge_base_id WHERE k.id=?`, uuid.NewString(), otherDoc.ID).Error)
	later := add(2, foreign, "file", "completed", "enabled", "隔离测试补充")
	for _, tool := range []string{"list_published_documents", "search_published", "read_published_excerpt"} {
		got, e = s.call(ctx, sc, tool, args{ID: otherDoc.ID, Query: "隔离"})
		require.NoError(t, e)
		require.Contains(t, fmt.Sprint(got), otherDoc.ID)
		require.NotContains(t, fmt.Sprint(got), later.ID)
	}
	_, e = s.call(ctx, sc, "read_published_excerpt", args{ID: later.ID})
	require.ErrorIs(t, e, denied)
	require.NoError(t, db.Exec("DELETE FROM bank_kb_grants WHERE kb_id=?", foreign).Error)
	_, e = s.call(ctx, sc, "list_published_documents", args{})
	require.ErrorIs(t, e, denied)
	for _, sql := range []string{"UPDATE tenant_members SET status='suspended' WHERE tenant_id=1", "UPDATE users SET is_active=FALSE WHERE tenant_id=1", "UPDATE tenants SET status='disabled' WHERE id=1", "UPDATE tenant_members SET role='viewer' WHERE tenant_id=1"} {
		e = db.Transaction(func(tx *gorm.DB) error {
			require.NoError(t, tx.Exec(sql).Error)
			_, err := s.prove(tx, c, "list_documents", false)
			require.ErrorIs(t, err, denied)
			return invalid
		})
		require.ErrorIs(t, e, invalid)
	}
	got, e = s.call(ctx, c, "ask", args{})
	require.ErrorIs(t, e, denied)
	require.Nil(t, got)
	e = s.revoke(ctx, owner{1, other}, r.ID)
	require.ErrorIs(t, e, denied)
	require.NoError(t, s.revoke(ctx, o, r.ID))
	// A fresh service instance must consult durable revocation on every call,
	// including parallel calls; an old transport handshake is not a session.
	restart := New(db)
	revokedResults := make(chan error, 6)
	for range 6 {
		wg.Go(func() { _, err := restart.call(ctx, c, "list_documents", args{}); revokedResults <- err })
	}
	wg.Wait()
	close(revokedResults)
	for err := range revokedResults {
		require.ErrorIs(t, err, denied)
	}

	_, e = s.call(ctx, c, "list_documents", args{})
	require.ErrorIs(t, e, denied)
	require.NoError(t, db.Exec("UPDATE bank_connector_grants SET expires_at='2000-01-01' WHERE id=?", rd.ID).Error)
	_, e = s.prove(db, credential{rd.ID, hash(tok)}, "", false)
	require.ErrorIs(t, e, denied)
	require.NoError(t, db.Exec("DROP TABLE bank_connector_events").Error)
	_, e = s.call(ctx, credential{different.ID, hash(dt)}, "list_documents", args{})
	require.Error(t, e)
	var n int64
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&n).Error)
	_, e = s.call(ctx, credential{different.ID, hash(dt)}, "add_document", args{Title: "必须回滚", Content: "不可落库"})
	require.Error(t, e)
	var after int64
	require.NoError(t, db.Model(&types.Knowledge{}).Count(&after).Error)
	require.Equal(t, n, after)
}
func TestConnectorMatrix(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { exercise(t, false) })
	t.Run("PostgreSQL", func(t *testing.T) { exercise(t, true) })
}

func TestBankConnectorHTTP(t *testing.T) {
	s, o, kb, _ := fixture(t, false)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s.RegisterPublic(r, nil)
	mg := r.Group("/api/v1")
	mg.Use(func(c *gin.Context) {
		if c.GetHeader("X-Synthetic-Test-User") == "fixture" {
			ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: o.tenant, UserID: o.user, Role: types.TenantRoleContributor})
			ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: o.user})
			ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	s.RegisterManagement(mg)
	send := func(method, path string, body any, token string, human bool) (int, string) {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json,text/event-stream")
		if human {
			req.Header.Set("X-Synthetic-Test-User", "fixture")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	path := "/api/v1/bank/connector-grants"
	req := map[string]any{"kb_id": kb, "app_name": "合成客户端", "tools": []string{"list_knowledge_bases", "add_document"}}
	status, _ := send("POST", path, req, "", false)
	require.Equal(t, 404, status)
	req["user_id"] = o.user
	status, _ = send("POST", path, req, "", true)
	require.Equal(t, 400, status)
	delete(req, "user_id")
	status, raw := send("POST", path, req, "", true)
	require.Equal(t, 201, status, raw)
	var created struct {
		Data struct {
			Grant       Receipt
			Token, Path string
		}
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &created))
	d := created.Data
	require.NotEmpty(t, d.Token)
	status, raw = send("GET", path, nil, "", true)
	require.Equal(t, 200, status)
	require.NotContains(t, raw, d.Token)
	require.NotContains(t, raw, hash(d.Token))
	rpc := func(method string, params any, token string) (int, string) {
		return send("POST", d.Path, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, token, false)
	}
	for _, token := range []string{"", "mcp_legacy", "bkg_" + strings.Repeat("0", 64)} {
		status, _ = rpc("tools/list", nil, token)
		require.Equal(t, 401, status)
	}
	status, raw = rpc("initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "fixture", "version": "1"}}, d.Token)
	require.Equal(t, 200, status)
	require.Contains(t, raw, "kunxiaozhi-personal-library")
	status, raw = rpc("tools/list", nil, d.Token)
	require.Equal(t, 200, status)
	require.Contains(t, raw, "add_document")
	require.NotContains(t, raw, "update_document")
	status, raw = rpc("tools/call", map[string]any{"name": "list_knowledge_bases", "arguments": map[string]any{}}, d.Token)
	require.Equal(t, 200, status)
	require.Contains(t, raw, kb)
	status, raw = rpc("tools/call", map[string]any{"name": "add_document", "arguments": map[string]any{"title": "实际接口草稿", "content": "合成测试正文"}}, d.Token)
	require.Equal(t, 200, status)
	require.Contains(t, raw, "document_id", raw)
	require.NotContains(t, raw, "isError")
	for _, tool := range []string{"ask", "read_document", "delete_document"} {
		_, raw = rpc("tools/call", map[string]any{"name": tool, "arguments": map[string]any{}}, d.Token)
		require.True(t, strings.Contains(raw, "isError") || strings.Contains(raw, "error"), raw)
	}
	_, raw = rpc("tools/call", map[string]any{"name": "list_knowledge_bases", "arguments": map[string]any{"user_id": "forged"}}, d.Token)
	require.Contains(t, raw, "invalid tool arguments")
	require.NotContains(t, raw, kb)
	status, _ = send("DELETE", path+"/"+d.Grant.ID, nil, "", true)
	require.Equal(t, http.StatusOK, status)
	status, _ = rpc("tools/list", nil, d.Token)
	require.Equal(t, 401, status)
}
