package bankspace

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestBankManagedModelsCrossDepartmentPolicy(t *testing.T) {
	f, admin, models := newConnectionFixture(t)
	employee := f.user("柜面人员", false)
	manager := f.user("部门管理员", false)
	dept := f.dept("运营管理部", manager)
	f.admins(dept, manager)
	ctx := context.Background()
	configureDiscovery(t, "", "127.0.0.1")
	server, _ := startMCProbeServer(t, func(mcProbeCall) (int, []byte) { return 200, mcEmbeddingReply(128) })
	base := server.URL + "/v1"
	// A legacy tenant can share the same endpoint and even the same owner as
	// an administrator. Neither is evidence of permission to republish its key.
	old := insertConnectionModel(t, f, types.Model{ID: "legacy", Name: "private-row", TenantID: admin.TenantID,
		Source: types.ModelSourceRemote, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true,
		Parameters: types.ModelParameters{BaseURL: base, Provider: "generic", APIKey: "old-key"}})
	reject := connectionRequest(t, f, admin, "POST", "/admin/model-connections",
		fmt.Sprintf(`{"scope":"workspace","display_name":"旧连接","base_url":%q}`, base))
	require.Equal(t, http.StatusBadRequest, reject.Code)
	conn := createTestConnection(t, f, admin, base)
	path := "/admin/model-connections/" + conn
	resp := connectionRequest(t, f, admin, "POST", path+"/models", `{"models":[
		{"name":"bank-chat","type":"KnowledgeQA"},
		{"name":"bank-embed","type":"Embedding","dimension":128,"api_key":"test-probe"},
		{"name":"bank-rank","type":"Rerank"}]}`)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	batch := decodeData[mcBatchCreateResponse](t, resp)
	require.Equal(t, 3, batch.Created, resp.Body.String())
	defaults := modelDefaults{Text: batch.Results[0].ModelID, Embedding: batch.Results[1].ModelID, Rerank: batch.Results[2].ModelID}
	for _, user := range []Actor{employee, manager} {
		for _, route := range []struct{ method, path string }{
			{"GET", "/admin/model-connections"}, {"POST", path + "/models"}, {"PUT", path},
			{"PATCH", "/admin/models/" + defaults.Text}, {"GET", "/admin/models/" + defaults.Text + "/usage"},
			{"DELETE", "/admin/models/" + defaults.Text}, {"DELETE", path},
		} {
			r := connectionRequest(t, f, user, route.method, route.path, "{}")
			require.Equal(t, http.StatusForbidden, r.Code, route.path)
		}
		_, err := f.svc.saveModelPolicy(ctx, user, modelPolicy{Defaults: defaults})
		require.ErrorIs(t, err, ErrForbidden)
	}
	list := connectionRequest(t, f, admin, "GET", "/admin/model-connections", "")
	require.Equal(t, http.StatusOK, list.Code)
	for _, word := range []string{old.ID, old.Name, "old-key", "api_key", "workspace"} {
		require.NotContains(t, list.Body.String(), word)
	}
	before, err := f.svc.modelUsage(ctx, employee, "", "")
	require.NoError(t, err)
	require.Empty(t, before.Text.ID)
	require.Empty(t, before.Embedding.ID)
	require.Empty(t, before.Rerank.ID)
	input := modelPolicy{Defaults: defaults, EmbeddingChange: &modelEmbeddingChange{To: defaults.Embedding, Acknowledged: true}}
	_, err = f.svc.saveModelPolicy(ctx, admin, input)
	require.ErrorIs(t, err, ErrInvalid)
	for _, id := range []string{defaults.Text, defaults.Embedding, defaults.Rerank} {
		m, err := models.GetModelByID(ctx, id)
		require.NoError(t, err)
		require.True(t, m.IsBuiltin)
		require.Equal(t, types.BankModelManagedBy, m.ManagedBy)
		if id == defaults.Embedding {
			require.Equal(t, "test-probe", m.Parameters.APIKey)
		} else {
			require.Empty(t, m.Parameters.APIKey)
		}
		// Seed just the success proof. Probe behavior is tested separately.
		require.NoError(t, f.db.Create(&modelCheck{ModelID: id, ModelVersion: m.UpdatedAt.UnixMicro(), OK: true, At: f.clock}).Error)
	}
	disabled := connectionRequest(t, f, admin, "PUT", path, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, disabled.Code, disabled.Body.String())
	_, err = f.svc.saveModelPolicy(ctx, admin, input)
	require.ErrorIs(t, err, ErrConflict)
	require.Equal(t, http.StatusOK, connectionRequest(t, f, admin, "PUT", path, `{"enabled":true}`).Code)
	input.EmbeddingChange.To = "wrong-target"
	_, err = f.svc.saveModelPolicy(ctx, admin, input)
	require.ErrorIs(t, err, ErrInvalid)
	input.EmbeddingChange.To = defaults.Embedding
	saved, err := f.svc.saveModelPolicy(ctx, admin, input)
	require.NoError(t, err)
	require.Equal(t, 1, saved.Revision)
	_, err = f.svc.saveModelPolicy(ctx, admin, input)
	require.ErrorIs(t, err, ErrConflict)
	for _, scope := range []struct {
		actor Actor
		dept  string
	}{{employee, ""}, {manager, dept}} {
		got, err := f.svc.modelUsage(ctx, scope.actor, "", scope.dept)
		require.NoError(t, err)
		require.Equal(t, defaults, modelDefaults{Text: got.Text.ID, Embedding: got.Embedding.ID, Rerank: got.Rerank.ID})
		require.Equal(t, "bank", got.Embedding.Source)
	}
	require.Equal(t, http.StatusConflict, connectionRequest(t, f, admin, "DELETE", "/admin/models/"+defaults.Text, "").Code)
	require.Equal(t, http.StatusConflict, connectionRequest(t, f, admin, "DELETE", path, "").Code)
	require.Equal(t, http.StatusConflict, connectionRequest(t, f, admin, "PUT", path, `{"enabled":false}`).Code)
	stillOld, err := models.GetModelByID(ctx, old.ID)
	require.NoError(t, err)
	require.False(t, stillOld.IsBuiltin)
	require.Equal(t, "old-key", stillOld.Parameters.APIKey)
}

func TestBankManagedModelRetirementCoversCrossTenantReferences(t *testing.T) {
	f, admin, models := newConnectionFixture(t)
	owner := f.user("持有人", false)
	configureDiscovery(t, "", "127.0.0.1")
	conn := createTestConnection(t, f, admin, "http://127.0.0.1:17460/v1")
	newModel := func(id string) types.Model {
		m := insertConnectionModel(t, f, types.Model{ID: id, TenantID: types.DefaultBuiltinModelTenantID,
			IsBuiltin: true, ManagedBy: types.BankModelManagedBy, Type: types.ModelTypeKnowledgeQA,
			Status: types.ModelStatusActive, Source: types.ModelSourceRemote, Name: id})
		linkConnectionModel(t, f, conn, m.ID)
		return m
	}
	m := newModel("used")
	other := newModel("unused")
	kb := f.kb(owner, "不得披露的个人库")
	for _, binding := range []string{"image_processing_config", "vlm_config", "asr_config", "wiki_config", "auto_tag_config", "question_generation_config", "summary_model_id", "embedding_model_id"} {
		t.Run(binding, func(t *testing.T) {
			value := `{"model_id":"used"}`
			switch binding {
			case "wiki_config":
				value = `{"synthesis_model_id":"used"}`
			case "summary_model_id", "embedding_model_id":
				value = m.ID
			}
			require.NoError(t, f.db.Table("knowledge_bases").Where("id=?", kb).Updates(map[string]any{binding: value, "is_temporary": true}).Error)
			for _, path := range []string{"/admin/models/" + m.ID, "/admin/model-connections/" + conn} {
				resp := connectionRequest(t, f, admin, "DELETE", path, "")
				require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
				require.NotContains(t, resp.Body.String(), "不得披露的个人库")
				_, err := models.GetModelByID(context.Background(), other.ID)
				require.NoError(t, err)
			}
			require.NoError(t, f.db.Table("knowledge_bases").Where("id=?", kb).UpdateColumn(binding, nil).Error)
		})
	}
	require.Equal(t, http.StatusOK, connectionRequest(t, f, admin, "DELETE", "/admin/models/"+other.ID, "").Code)
	_, err := models.GetModelByID(context.Background(), other.ID)
	require.Error(t, err)
	_, err = models.GetModelByID(context.Background(), m.ID)
	require.NoError(t, err)
	require.NoError(t, f.db.Model(&types.Model{}).Where("id=?", m.ID).UpdateColumn("managed_by", types.BuiltinModelManagedBy).Error)
	require.Equal(t, http.StatusForbidden, connectionRequest(t, f, admin, "DELETE", "/admin/models/"+m.ID, "").Code)
}

func TestBankManagedModelGuardsAndRerankRoutes(t *testing.T) {
	f, admin, _ := newConnectionFixture(t)
	insertConnectionModel(t, f, types.Model{ID: "private", TenantID: admin.TenantID, Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsDefault: true})
	insertConnectionModel(t, f, types.Model{ID: "deployed", IsBuiltin: true, Type: types.ModelTypeRerank, Status: types.ModelStatusActive, IsDefault: true})
	insertConnectionModel(t, f, types.Model{ID: "chosen", IsBuiltin: true, Type: types.ModelTypeRerank, Status: types.ModelStatusActive, ManagedBy: types.BankModelManagedBy})
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1", f.svc.auditModelWrite)
	for _, method := range []string{"GET", "PUT", "PATCH", "DELETE"} {
		api.Handle(method, "/models/:id", func(c *gin.Context) { c.Status(200) })
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/models/private", nil))
		require.Equal(t, http.StatusNotFound, w.Code)
	}
	ctx := guardWebContext(context.Background(), admin)
	session := NewToolSession(&ToolScope{service: f.svc, actor: admin}, nil)
	for _, method := range []string{"GET", "POST"} {
		api.Handle(method, "/knowledge-bases/:id/hybrid-search", func(c *gin.Context) {
			settings := c.Request.Context().Value(types.BankModelDefaultsContextKey).(*types.DefaultSettings)
			c.String(200, settings.RerankModelID)
		})
	}
	for _, state := range []struct {
		revision int
		id       string
		enabled  bool
		want     string
	}{
		{0, "", true, "deployed"}, {1, "chosen", true, "chosen"}, {1, "chosen", false, ""},
	} {
		require.NoError(t, f.db.Exec("UPDATE bank_model_policy SET revision=?,rerank_id=? WHERE id=1", state.revision, state.id).Error)
		require.NoError(t, f.db.Exec("UPDATE bank_retrieval SET rerank=? WHERE id=1", state.enabled).Error)
		setup := session.toolSearchPrepareRerank(ctx, retrievalPolicy{Rerank: state.enabled})
		require.Equal(t, state.want, setup.modelID)
		for _, method := range []string{"GET", "POST"} {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, "/api/v1/knowledge-bases/a/hybrid-search", nil))
			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, state.want, w.Body.String())
		}
	}
}
