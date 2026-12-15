package bankconnector

import (
	"bytes"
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

	"github.com/Tencent/WeKnora/internal/bankspace"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type v2TenantStub struct {
	interfaces.TenantService
}

func (*v2TenantStub) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	if types.CallerFromContext(ctx).TenantID != id || types.PrincipalAuthSourceFromContext(ctx) != bankspace.ToolConnectorAuthSource {
		return nil, denied
	}
	return &types.Tenant{ID: id}, nil
}

type v2ChunkStub struct {
	interfaces.ChunkService
}

type connectorV2Fixture struct {
	db             *gorm.DB
	store          *Store
	space          *bankspace.Service
	owner          owner
	publisher      owner
	personalKB     string
	publishedKB    string
	personalDocID  string
	publishedDocID string
}

func newConnectorV2Fixture(t *testing.T) *connectorV2Fixture {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "connector-v2.sqlite") + "?_foreign_keys=on&_busy_timeout=15000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{}, &types.User{}, &types.TenantMember{},
		&types.KnowledgeBase{}, &types.Knowledge{}, &types.Chunk{},
	))
	files, err := filepath.Glob("../../migrations/sqlite/0000*_bank_*.up.sql")
	require.NoError(t, err)
	sort.Strings(files)
	for _, file := range files {
		var version int
		_, _ = fmt.Sscanf(filepath.Base(file), "%06d", &version)
		if version < 54 {
			continue
		}
		sql, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(sql)).Error, file)
	}
	for _, ddl := range []string{
		"CREATE TABLE organizations(id varchar(36) PRIMARY KEY,deleted_at timestamp)",
		"CREATE TABLE organization_tenant_members(organization_id varchar(36),tenant_id bigint)",
		"CREATE TABLE kb_shares(id varchar(36) PRIMARY KEY,knowledge_base_id varchar(36),organization_id varchar(36),source_tenant_id bigint,deleted_at timestamp)",
	} {
		require.NoError(t, db.Exec(ddl).Error)
	}
	now := time.Now().UTC()
	tenantHome := types.Tenant{Name: "员工租户", Status: "active"}
	tenantPublisher := types.Tenant{Name: "发布租户", Status: "active"}
	require.NoError(t, db.Create(&tenantHome).Error)
	require.NoError(t, db.Create(&tenantPublisher).Error)
	ownerUser := types.User{
		ID: uuid.NewString(), Username: "v2-owner-" + uuid.NewString(), Email: uuid.NewString() + "@example.invalid",
		PasswordHash: "x", TenantID: tenantHome.ID, IsActive: true,
	}
	publisherUser := types.User{
		ID: uuid.NewString(), Username: "v2-publisher-" + uuid.NewString(), Email: uuid.NewString() + "@example.invalid",
		PasswordHash: "x", TenantID: tenantPublisher.ID, IsActive: true,
	}
	require.NoError(t, db.Create(&ownerUser).Error)
	require.NoError(t, db.Create(&publisherUser).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: ownerUser.ID, TenantID: tenantHome.ID, Role: types.TenantRoleContributor,
		Status: types.TenantMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: publisherUser.ID, TenantID: tenantPublisher.ID, Role: types.TenantRoleOwner,
		Status: types.TenantMemberStatusActive, JoinedAt: now, CreatedAt: now, UpdatedAt: now,
	}).Error)
	personalKB, publishedKB := uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(
		"INSERT INTO knowledge_bases(id,name,type,tenant_id,creator_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		personalKB, "个人资料", "document", tenantHome.ID, ownerUser.ID, now, now,
	).Error)
	require.NoError(t, db.Exec(
		"INSERT INTO knowledge_bases(id,name,type,tenant_id,creator_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)",
		publishedKB, "共享资料", "document", tenantPublisher.ID, publisherUser.ID, now, now,
	).Error)
	strategy, err := json.Marshal(types.DefaultIndexingStrategy())
	require.NoError(t, err)
	for _, kb := range []string{personalKB, publishedKB} {
		require.NoError(t, db.Exec(
			"UPDATE knowledge_bases SET indexing_strategy=? WHERE id=?", string(strategy), kb,
		).Error)
	}
	require.NoError(t, db.Exec(`INSERT INTO bank_kb_grants
		(id,kb_id,owner_tenant_id,subject_type,subject_id,level,watermark,reshare,category,created_by,created_at)
		VALUES(?,?,?,'user',?,'read',FALSE,FALSE,'',?,?)`,
		uuid.NewString(), publishedKB, tenantPublisher.ID, ownerUser.ID, publisherUser.ID, now,
	).Error)
	engines := types.RetrieverEngines{Engines: []types.RetrieverEngineParams{
		{RetrieverType: types.VectorRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType},
		{RetrieverType: types.KeywordsRetrieverType, RetrieverEngineType: types.SQLiteRetrieverEngineType},
	}}
	for _, tenant := range []uint64{tenantHome.ID, tenantPublisher.ID} {
		require.NoError(t, db.Exec("UPDATE tenants SET retriever_engines=? WHERE id=?", engines, tenant).Error)
	}
	personalDoc := addConnectorV2Document(t, db, tenantHome.ID, personalKB, "个人制度", "个人制度正文。")
	publishedDoc := addConnectorV2Document(t, db, tenantPublisher.ID, publishedKB, "共享制度", "共享制度正文。")
	space := bankspace.New(db, bankspace.Options{})
	return &connectorV2Fixture{
		db:             db,
		store:          NewWithTools(db, space, &v2ChunkStub{}, &v2TenantStub{}),
		space:          space,
		owner:          owner{tenant: tenantHome.ID, user: ownerUser.ID},
		publisher:      owner{tenant: tenantPublisher.ID, user: publisherUser.ID},
		personalKB:     personalKB,
		publishedKB:    publishedKB,
		personalDocID:  personalDoc,
		publishedDocID: publishedDoc,
	}
}

func addConnectorV2Document(t *testing.T, db *gorm.DB, tenant uint64, kb, title, content string) string {
	t.Helper()
	doc := types.Knowledge{
		ID: uuid.NewString(), TenantID: tenant, KnowledgeBaseID: kb, Type: "file", Title: title,
		Source: "file", Channel: "web", ParseStatus: types.ParseStatusCompleted, EnableStatus: "enabled",
		DocumentControl: types.DocumentControl{DocumentRevision: 1},
	}
	require.NoError(t, db.Create(&doc).Error)
	chunk := types.Chunk{
		ID: uuid.NewString(), TenantID: tenant, KnowledgeBaseID: kb, KnowledgeID: doc.ID,
		ChunkType: types.ChunkTypeText, Content: content, IsEnabled: true, IndexStatus: "ready",
		ContentRevision: 1, ChunkIndex: 0,
	}
	require.NoError(t, db.Create(&chunk).Error)
	return doc.ID
}

func connectorV2WebContext(o owner) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: o.tenant, UserID: o.user, Role: types.TenantRoleContributor,
	})
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: o.user})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func connectorV2ManagementRouter(store *Store, ctx context.Context) http.Handler {
	router := gin.New()
	api := router.Group("/api/v1")
	api.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	store.RegisterManagement(api)
	return router
}

func connectorV2ManagementRequest(
	t *testing.T,
	handler http.Handler,
	method, path string,
	body any,
) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		require.NoError(t, err)
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestV2ManagementUnwiredKeepsLegacyRoutes(t *testing.T) {
	store, employee, _, _ := fixture(t, false)
	router := connectorV2ManagementRouter(store, connectorV2WebContext(employee))
	response := connectorV2ManagementRequest(t, router, http.MethodGet, "/api/v1/bank/connector-grants/libraries", nil)
	require.Equal(t, http.StatusOK, response.Code)
	var libraries struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &libraries))
	require.True(t, libraries.Success)
	require.Len(t, libraries.Data, 1)
	require.NotContains(t, libraries.Data[0], "schema_version")
	require.NotContains(t, libraries.Data[0], "allowed_actions")

	response = connectorV2ManagementRequest(t, router, http.MethodGet, "/api/v1/bank/connector-grants/connections", nil)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"success":true,"data":[]}`, response.Body.String())

	response = connectorV2ManagementRequest(t, router, http.MethodPost, "/api/v1/bank/connector-grants/connections", map[string]any{
		"schema_version": 2,
		"app_name":       "unwired",
		"libraries": []map[string]any{{
			"kb_id": "11111111-1111-4111-8111-111111111111", "actions": []string{"list_documents"},
			"modes": []string{}, "allow_rerank": false,
		}},
	})
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestV2ManagementProjectsIntentAndLiveCapabilities(t *testing.T) {
	env := newConnectorV2Fixture(t)
	router := connectorV2ManagementRouter(env.store, connectorV2WebContext(env.owner))

	response := connectorV2ManagementRequest(t, router, http.MethodGet, "/api/v1/bank/connector-grants/libraries", nil)
	require.Equal(t, http.StatusOK, response.Code)
	var libraries struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &libraries))
	require.True(t, libraries.Success)
	require.Len(t, libraries.Data, 2)
	byKB := map[string]map[string]any{}
	for _, library := range libraries.Data {
		byKB[library["kb_id"].(string)] = library
	}
	personal := byKB[env.personalKB]
	require.Equal(t, float64(2), personal["schema_version"])
	require.ElementsMatch(t, []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"}, stringValues(t, personal["allowed_actions"]))
	require.Equal(t, []string{"hybrid", "semantic", "keyword", "literal"}, stringValues(t, personal["available_modes"]))
	require.Equal(t, true, personal["rerank_available"])
	published := byKB[env.publishedKB]
	require.Equal(t, "published", published["kind"])
	require.ElementsMatch(t, []string{"list_documents", "search_knowledge", "read_document"}, stringValues(t, published["allowed_actions"]))
	require.NotContains(t, stringValues(t, published["allowed_actions"]), "add_document")

	response = connectorV2ManagementRequest(t, router, http.MethodPost, "/api/v1/bank/connector-grants/connections", map[string]any{
		"schema_version": 2,
		"app_name":       "双库应用",
		"libraries": []map[string]any{
			{
				"kb_id": env.personalKB, "actions": []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"},
				"modes": []string{"keyword"}, "allow_rerank": false,
			},
			{
				"kb_id": env.publishedKB, "actions": []string{"list_documents", "search_knowledge", "read_document"},
				"modes": []string{"literal"}, "allow_rerank": false,
			},
		},
	})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var created struct {
		Success bool `json:"success"`
		Data    struct {
			Connection map[string]any `json:"connection"`
			Token      string         `json:"token"`
			Path       string         `json:"path"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	require.True(t, created.Success)
	require.NotEmpty(t, created.Data.Token)
	require.Equal(t, "/bank-mcp/"+created.Data.Connection["id"].(string), created.Data.Path)
	require.Equal(t, float64(2), created.Data.Connection["schema_version"])
	require.NotContains(t, created.Data.Connection, "tools")
	createdLibraries := map[string]map[string]any{}
	for _, raw := range created.Data.Connection["libraries"].([]any) {
		entry := raw.(map[string]any)
		createdLibraries[entry["kb_id"].(string)] = entry
	}
	require.Len(t, createdLibraries, 2)
	createdPersonal := createdLibraries[env.personalKB]
	require.Equal(t, []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"}, stringValues(t, createdPersonal["actions"]))
	require.Equal(t, []string{"keyword"}, stringValues(t, createdPersonal["modes"]))
	require.Equal(t, []string{"keyword"}, stringValues(t, createdPersonal["available_modes"]))
	require.Equal(t, false, createdPersonal["allow_rerank"])
	require.Equal(t, false, createdPersonal["rerank_available"])
	createdPublished := createdLibraries[env.publishedKB]
	require.Equal(t, []string{"list_documents", "search_knowledge", "read_document"}, stringValues(t, createdPublished["actions"]))
	require.Equal(t, []string{"literal"}, stringValues(t, createdPublished["modes"]))
	require.Equal(t, []string{"literal"}, stringValues(t, createdPublished["available_modes"]))

	_, _, err := env.store.connect(connectorV2WebContext(env.owner), env.owner, "旧应用", []string{env.personalKB}, []string{"list_documents", "grep_chunks"})
	require.NoError(t, err)
	response = connectorV2ManagementRequest(t, router, http.MethodGet, "/api/v1/bank/connector-grants/connections", nil)
	require.Equal(t, http.StatusOK, response.Code)
	var listed struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listed))
	require.True(t, listed.Success)
	require.Len(t, listed.Data, 2)
	var v2Entry, legacyEntry map[string]any
	for _, entry := range listed.Data {
		if _, ok := entry["schema_version"]; ok {
			v2Entry = entry
		} else {
			legacyEntry = entry
		}
	}
	require.NotNil(t, v2Entry)
	require.NotNil(t, legacyEntry)
	require.Contains(t, legacyEntry["tools"], "grep_chunks")
	require.Len(t, v2Entry["libraries"].([]any), 2)
	live := map[string]map[string]any{}
	for _, raw := range v2Entry["libraries"].([]any) {
		item := raw.(map[string]any)
		live[item["kb_id"].(string)] = item
	}
	personalLive := live[env.personalKB]
	require.Equal(t, []string{"keyword"}, stringValues(t, personalLive["modes"]))
	require.Equal(t, []string{"keyword"}, stringValues(t, personalLive["available_modes"]))
	require.Equal(t, false, personalLive["allow_rerank"])
	require.ElementsMatch(t, []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"}, stringValues(t, personalLive["actions"]))
	require.ElementsMatch(t, []string{"list_documents", "search_knowledge", "read_document", "add_document", "update_document"}, stringValues(t, personalLive["allowed_actions"]))
	publishedLive := live[env.publishedKB]
	require.Equal(t, []string{"literal"}, stringValues(t, publishedLive["modes"]))
	require.Equal(t, []string{"literal"}, stringValues(t, publishedLive["available_modes"]))
	require.ElementsMatch(t, []string{"list_documents", "search_knowledge", "read_document"}, stringValues(t, publishedLive["allowed_actions"]))

	// Sharing the personal library removes live write capability while the
	// stored intent stays visible for management.
	require.NoError(t, env.db.Exec(`INSERT INTO bank_kb_grants
		(id,kb_id,owner_tenant_id,subject_type,subject_id,level,watermark,reshare,category,created_by,created_at)
		VALUES(?,?,?,'user',?,'read',FALSE,FALSE,'',?,CURRENT_TIMESTAMP)`,
		uuid.NewString(), env.personalKB, env.owner.tenant, uuid.NewString(), env.owner.user,
	).Error)
	response = connectorV2ManagementRequest(t, router, http.MethodGet, "/api/v1/bank/connector-grants/connections", nil)
	require.Equal(t, http.StatusOK, response.Code)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listed))
	for _, entry := range listed.Data {
		if _, ok := entry["schema_version"]; !ok {
			continue
		}
		for _, raw := range entry["libraries"].([]any) {
			item := raw.(map[string]any)
			if item["kb_id"] != env.personalKB {
				continue
			}
			require.Equal(t, true, item["read_only"])
			require.Contains(t, stringValues(t, item["actions"]), "add_document")
			require.NotContains(t, stringValues(t, item["allowed_actions"]), "add_document")
			require.NotContains(t, stringValues(t, item["allowed_actions"]), "update_document")
		}
	}
}

func TestV2ConnectionValidationAndBodyLimit(t *testing.T) {
	env := newConnectorV2Fixture(t)
	router := connectorV2ManagementRouter(env.store, connectorV2WebContext(env.owner))
	ineligible := uuid.NewString()
	for _, tc := range []struct {
		name   string
		status int
		body   map[string]any
	}{
		{
			name: "mixed legacy fields", status: http.StatusBadRequest,
			body: map[string]any{
				"schema_version": 2, "app_name": "bad", "kb_ids": []string{env.personalKB},
				"libraries": []map[string]any{{"kb_id": env.personalKB, "actions": []string{"list_documents"}, "modes": []string{}}},
			},
		},
		{
			name: "empty actions", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{}, "modes": []string{}},
			}},
		},
		{
			name: "search without modes", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{"search_knowledge"}, "modes": []string{}},
			}},
		},
		{
			name: "modes without search", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{"list_documents"}, "modes": []string{"keyword"}},
			}},
		},
		{
			name: "rerank literal only", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{"search_knowledge"}, "modes": []string{"literal"}, "allow_rerank": true},
			}},
		},
		{
			name: "duplicate action", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{"list_documents", "list_documents"}, "modes": []string{}},
			}},
		},
		{
			name: "duplicate library", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.personalKB, "actions": []string{"list_documents"}, "modes": []string{}},
				{"kb_id": env.personalKB, "actions": []string{"read_document"}, "modes": []string{}},
			}},
		},
		{
			name: "published write conflict", status: http.StatusBadRequest,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": env.publishedKB, "actions": []string{"add_document"}, "modes": []string{}},
			}},
		},
		{
			name: "ineligible library", status: http.StatusNotFound,
			body: map[string]any{"schema_version": 2, "app_name": "bad", "libraries": []map[string]any{
				{"kb_id": ineligible, "actions": []string{"list_documents"}, "modes": []string{}},
			}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := connectorV2ManagementRequest(t, router, http.MethodPost, "/api/v1/bank/connector-grants/connections", tc.body)
			require.Equal(t, tc.status, response.Code, response.Body.String())
		})
	}

	for _, raw := range []string{
		fmt.Sprintf(`{"schema_version":2,"schema_version":2,"app_name":"dup","libraries":[{"kb_id":%q,"actions":["list_documents"],"modes":[]}]}`, env.personalKB),
		fmt.Sprintf(`{"schema_version":2,"app_name":"dup","libraries":[{"kb_id":%q,"actions":["list_documents"],"actions":["read_document"],"modes":[]}]}`, env.personalKB),
		fmt.Sprintf(`{"schema_version":2,"app_name":"mixed","kb_ids":[%q],"tools":["list_documents"],"libraries":[{"kb_id":%q,"actions":["list_documents"],"modes":[]}]}`, env.personalKB, env.personalKB),
		fmt.Sprintf(`{"schema_version":1,"app_name":"old-v1","kb_ids":[%q],"tools":["list_documents"]}`, env.personalKB),
		fmt.Sprintf(`{"Schema_Version":2,"APP_NAME":"wrong-case","Libraries":[{"KB_ID":%q,"ACTIONS":["list_documents"],"MODES":[]}]}`, env.personalKB),
		fmt.Sprintf(`{"app_name":"legacy","app_name":"dup","kb_ids":[%q],"tools":["list_documents"]}`, env.personalKB),
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/bank/connector-grants/connections", strings.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, http.StatusBadRequest, response.Code, raw)
	}

	require.NoError(t, env.db.Exec(`INSERT INTO bank_kb_grants
		(id,kb_id,owner_tenant_id,subject_type,subject_id,level,watermark,reshare,category,created_by,created_at)
		VALUES(?,?,?,'user',?,'read',FALSE,FALSE,'',?,CURRENT_TIMESTAMP)`,
		uuid.NewString(), env.personalKB, env.owner.tenant, uuid.NewString(), env.owner.user,
	).Error)
	response := connectorV2ManagementRequest(t, router, http.MethodPost, "/api/v1/bank/connector-grants/connections", map[string]any{
		"schema_version": 2, "app_name": "shared write", "libraries": []map[string]any{{
			"kb_id": env.personalKB, "actions": []string{"add_document"}, "modes": []string{},
		}},
	})
	require.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	require.NoError(t, env.db.Exec("DELETE FROM bank_kb_grants WHERE kb_id=?", env.personalKB).Error)

	libraries := make([]map[string]any, 0, 50)
	for range 50 {
		kb := uuid.NewString()
		require.NoError(t, env.db.Exec(
			"INSERT INTO knowledge_bases(id,name,type,tenant_id,creator_id,created_at,updated_at) VALUES(?,?,?,?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
			kb, "批量库-"+kb[:8], "document", env.owner.tenant, env.owner.user,
		).Error)
		libraries = append(libraries, map[string]any{
			"kb_id": kb, "actions": []string{"list_documents"}, "modes": []string{}, "allow_rerank": false,
		})
	}
	payload, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"app_name":       strings.Repeat("应用", 10),
		"libraries":      libraries,
	})
	require.NoError(t, err)
	require.LessOrEqual(t, len(payload), maxV2ConnectionBodyBytes)
	padded := append(append([]byte(nil), payload...), bytes.Repeat([]byte(" "), maxV2ConnectionBodyBytes-len(payload))...)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/bank/connector-grants/connections", bytes.NewReader(padded))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())

	over := append(append([]byte(nil), padded...), ' ')
	request = httptest.NewRequest(http.MethodPost, "/api/v1/bank/connector-grants/connections", bytes.NewReader(over))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)

	legacyPayload, err := json.Marshal(map[string]any{
		"app_name": "legacy-boundary",
		"kb_ids":   []string{env.personalKB},
		"tools":    []string{"list_documents"},
	})
	require.NoError(t, err)
	legacyAtLimit := append(append([]byte(nil), legacyPayload...), bytes.Repeat([]byte(" "), 8192-len(legacyPayload))...)
	request = httptest.NewRequest(http.MethodPost, "/api/v1/bank/connector-grants/connections", bytes.NewReader(legacyAtLimit))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())

	legacyOver := append(append([]byte(nil), legacyAtLimit...), ' ')
	request = httptest.NewRequest(http.MethodPost, "/api/v1/bank/connector-grants/connections", bytes.NewReader(legacyOver))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func stringValues(t *testing.T, raw any) []string {
	t.Helper()
	values, ok := raw.([]any)
	require.True(t, ok, "expected string array, got %T", raw)
	out := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		require.True(t, ok, "expected string, got %T", value)
		out = append(out, text)
	}
	return out
}
