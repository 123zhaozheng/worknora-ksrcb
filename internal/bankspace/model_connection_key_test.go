package bankspace

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

const modelConnectionTestAESKey = "0123456789abcdef0123456789abcdef"

type connectionKeyHTTPRecorder struct {
	mu       sync.Mutex
	requests int
	auth     string
}

func (r *connectionKeyHTTPRecorder) record(request *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	r.auth = request.Header.Get("Authorization")
}

func (r *connectionKeyHTTPRecorder) snapshot() (int, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.requests, r.auth
}

func newConnectionKeyTestServer(t *testing.T) (*httptest.Server, *connectionKeyHTTPRecorder) {
	t.Helper()
	recorder := &connectionKeyHTTPRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		recorder.record(request)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(request.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"model-a","type":"chat"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	t.Cleanup(server.Close)
	return server, recorder
}

type modelConnectionKeyRow struct {
	KeyCiphertext string     `gorm:"column:key_ciphertext"`
	DeletedAt     *time.Time `gorm:"column:deleted_at"`
}

func loadModelConnectionKeyRow(t *testing.T, f *fixture, connectionID string) modelConnectionKeyRow {
	t.Helper()
	var row modelConnectionKeyRow
	require.NoError(t, f.db.Table("bank_model_connection").
		Select("key_ciphertext", "deleted_at").
		Where("id = ?", connectionID).Take(&row).Error)
	return row
}

func rebuildConnectionKeyService(f *fixture, models *connTestModels) {
	search := f.svc.search
	f.svc = New(f.db, Options{Now: func() time.Time { return f.clock }, Models: models})
	f.svc.search = search
}

func requireTextSecretsAbsent(t *testing.T, text string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		require.NotContains(t, text, secret)
	}
}

func requireAuditSecretsAbsent(t *testing.T, f *fixture, secrets ...string) {
	t.Helper()
	var events []types.AuditLog
	require.NoError(t, f.db.Find(&events).Error)
	for _, event := range events {
		requireTextSecretsAbsent(t, string(event.Details), secrets...)
	}
}

func createEncryptedConnectionForTest(
	t *testing.T, f *fixture, admin Actor, base, secret string,
) (string, modelConnectionKeyRow) {
	t.Helper()
	response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections",
		fmt.Sprintf(`{"provider":"generic","display_name":"加密连接","base_url":%q,"api_key":%q}`, base, secret))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	view := decodeData[modelConnectionView](t, response)
	require.True(t, view.KeyConfigured)
	row := loadModelConnectionKeyRow(t, f, view.ID)
	require.True(t, strings.HasPrefix(row.KeyCiphertext, utils.EncPrefix))
	require.NotEqual(t, secret, row.KeyCiphertext)
	plain, err := utils.DecryptStoredSecret(row.KeyCiphertext)
	require.NoError(t, err)
	require.Equal(t, secret, plain)
	requireTextSecretsAbsent(t, response.Body.String(), secret, row.KeyCiphertext)
	return view.ID, row
}

func TestModelConnectionEmptyKeyEncryptedPersistsAcrossRebuild(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", modelConnectionTestAESKey)
	f, admin, models := newConnectionFixture(t)
	server, recorder := newConnectionKeyTestServer(t)
	base := server.URL + "/v1"
	configureDiscovery(t, "", "127.0.0.1")

	const secret = "sk-empty-connection-persist"
	connectionID, row := createEncryptedConnectionForTest(t, f, admin, base, secret)
	secrets := []string{secret, row.KeyCiphertext}

	rebuildConnectionKeyService(f, models)
	response := connectionRequest(t, f, admin, http.MethodGet, "/admin/model-connections", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	views := decodeData[[]modelConnectionView](t, response)
	require.Len(t, views, 1)
	require.True(t, views[0].KeyConfigured)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	response = connectionRequest(t, f, admin, http.MethodPost,
		"/admin/model-connections/"+connectionID+"/discover", `{}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, auth := recorder.snapshot()
	require.Equal(t, "Bearer "+secret, auth)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	response = connectionRequest(t, f, admin, http.MethodPost,
		"/admin/model-connections/"+connectionID+"/candidate-check",
		`{"provider":"generic","name":"model-a","type":"KnowledgeQA"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, auth = recorder.snapshot()
	require.Equal(t, "Bearer "+secret, auth)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	response = connectionRequest(t, f, admin, http.MethodPost,
		"/admin/model-connections/"+connectionID+"/models",
		`{"models":[{"name":"model-a","type":"KnowledgeQA"}]}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	result := decodeData[mcBatchCreateResponse](t, response)
	require.Equal(t, 1, result.Created)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)
	require.Empty(t, loadModelConnectionKeyRow(t, f, connectionID).KeyCiphertext)
	var stored types.Model
	require.NoError(t, f.db.Where("id = ?", result.Results[0].ModelID).Take(&stored).Error)
	require.Equal(t, secret, stored.Parameters.APIKey)
	requireAuditSecretsAbsent(t, f, secrets...)
}

func TestModelConnectionEmptyKeyUpdateAddressAndDelete(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", modelConnectionTestAESKey)
	f, admin, models := newConnectionFixture(t)
	server, recorder := newConnectionKeyTestServer(t)
	base1, base2, base3 := server.URL+"/v1", server.URL+"/v2", server.URL+"/v3"
	configureDiscovery(t, "", "127.0.0.1")

	const firstSecret, secondSecret, thirdSecret = "sk-empty-first", "sk-empty-second", "sk-empty-third"
	connectionID, first := createEncryptedConnectionForTest(t, f, admin, base1, firstSecret)
	secrets := []string{firstSecret, secondSecret, thirdSecret, first.KeyCiphertext}

	response := connectionRequest(t, f, admin, http.MethodPut, "/admin/model-connections/"+connectionID,
		fmt.Sprintf(`{"api_key":%q}`, secondSecret))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	second := loadModelConnectionKeyRow(t, f, connectionID)
	require.True(t, strings.HasPrefix(second.KeyCiphertext, utils.EncPrefix))
	require.NotEqual(t, first.KeyCiphertext, second.KeyCiphertext)
	plain, err := utils.DecryptStoredSecret(second.KeyCiphertext)
	require.NoError(t, err)
	require.Equal(t, secondSecret, plain)
	secrets = append(secrets, second.KeyCiphertext)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	rebuildConnectionKeyService(f, models)
	response = connectionRequest(t, f, admin, http.MethodPost,
		"/admin/model-connections/"+connectionID+"/discover", `{}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, auth := recorder.snapshot()
	require.Equal(t, "Bearer "+secondSecret, auth)

	response = connectionRequest(t, f, admin, http.MethodPut, "/admin/model-connections/"+connectionID,
		fmt.Sprintf(`{"base_url":%q}`, base2))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	view := decodeData[modelConnectionView](t, response)
	require.Equal(t, base2, view.BaseURL)
	require.False(t, view.KeyConfigured)
	require.Nil(t, view.KeySetAt)
	require.Empty(t, loadModelConnectionKeyRow(t, f, connectionID).KeyCiphertext)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	requestsBefore, _ := recorder.snapshot()
	response = connectionRequest(t, f, admin, http.MethodPost,
		"/admin/model-connections/"+connectionID+"/discover", `{}`)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	requestsAfter, _ := recorder.snapshot()
	require.Equal(t, requestsBefore, requestsAfter)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	response = connectionRequest(t, f, admin, http.MethodPut, "/admin/model-connections/"+connectionID,
		fmt.Sprintf(`{"base_url":%q,"api_key":%q}`, base3, thirdSecret))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	view = decodeData[modelConnectionView](t, response)
	require.Equal(t, base3, view.BaseURL)
	require.True(t, view.KeyConfigured)
	third := loadModelConnectionKeyRow(t, f, connectionID)
	require.True(t, strings.HasPrefix(third.KeyCiphertext, utils.EncPrefix))
	plain, err = utils.DecryptStoredSecret(third.KeyCiphertext)
	require.NoError(t, err)
	require.Equal(t, thirdSecret, plain)
	secrets = append(secrets, third.KeyCiphertext)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)

	response = connectionRequest(t, f, admin, http.MethodDelete, "/admin/model-connections/"+connectionID, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	deleted := loadModelConnectionKeyRow(t, f, connectionID)
	require.Empty(t, deleted.KeyCiphertext)
	require.NotNil(t, deleted.DeletedAt)
	requireTextSecretsAbsent(t, response.Body.String(), secrets...)
	requireAuditSecretsAbsent(t, f, secrets...)
}

func TestModelConnectionEmptyKeyEncryptionRequirements(t *testing.T) {
	t.Run("missing encryption rejects writes", func(t *testing.T) {
		t.Setenv("SYSTEM_AES_KEY", "")
		f, admin, _ := newConnectionFixture(t)
		server, _ := newConnectionKeyTestServer(t)
		configureDiscovery(t, "", "127.0.0.1")
		const secret = "sk-without-aes-key"
		response := connectionRequest(t, f, admin, http.MethodPost, "/admin/model-connections",
			fmt.Sprintf(`{"provider":"generic","display_name":"未配置加密","base_url":%q,"api_key":%q}`,
				server.URL+"/v1", secret))
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "SYSTEM_AES_KEY")
		requireTextSecretsAbsent(t, response.Body.String(), secret)
		var count int64
		require.NoError(t, f.db.Table("bank_model_connection").Count(&count).Error)
		require.Zero(t, count)
	})

	t.Run("unreadable values are ignored", func(t *testing.T) {
		t.Setenv("SYSTEM_AES_KEY", modelConnectionTestAESKey)
		f, admin, models := newConnectionFixture(t)
		server, recorder := newConnectionKeyTestServer(t)
		configureDiscovery(t, "", "127.0.0.1")
		const secret = "sk-encrypted-before-key-removed"
		connectionID, row := createEncryptedConnectionForTest(t, f, admin, server.URL+"/v1", secret)
		secrets := []string{secret, row.KeyCiphertext}

		t.Setenv("SYSTEM_AES_KEY", "")
		rebuildConnectionKeyService(f, models)
		response := connectionRequest(t, f, admin, http.MethodGet, "/admin/model-connections", "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		views := decodeData[[]modelConnectionView](t, response)
		require.Len(t, views, 1)
		require.False(t, views[0].KeyConfigured)
		requireTextSecretsAbsent(t, response.Body.String(), secrets...)

		requestsBefore, _ := recorder.snapshot()
		response = connectionRequest(t, f, admin, http.MethodPost,
			"/admin/model-connections/"+connectionID+"/discover", `{}`)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		requestsAfter, _ := recorder.snapshot()
		require.Equal(t, requestsBefore, requestsAfter)
		requireTextSecretsAbsent(t, response.Body.String(), secrets...)

		t.Setenv("SYSTEM_AES_KEY", modelConnectionTestAESKey)
		const plaintextColumn = "legacy-plaintext-must-not-be-read"
		require.NoError(t, f.db.Table("bank_model_connection").Where("id = ?", connectionID).
			Update("key_ciphertext", plaintextColumn).Error)
		rebuildConnectionKeyService(f, models)
		response = connectionRequest(t, f, admin, http.MethodGet, "/admin/model-connections", "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		views = decodeData[[]modelConnectionView](t, response)
		require.Len(t, views, 1)
		require.False(t, views[0].KeyConfigured)

		requestsBefore, _ = recorder.snapshot()
		response = connectionRequest(t, f, admin, http.MethodPost,
			"/admin/model-connections/"+connectionID+"/discover", `{}`)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		requestsAfter, _ = recorder.snapshot()
		require.Equal(t, requestsBefore, requestsAfter)
		requireTextSecretsAbsent(t, response.Body.String(), append(secrets, plaintextColumn)...)
		requireAuditSecretsAbsent(t, f, append(secrets, plaintextColumn)...)
	})
}
