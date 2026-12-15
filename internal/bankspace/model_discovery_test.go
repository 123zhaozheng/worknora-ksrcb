package bankspace

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func configureDiscovery(test *testing.T, gateways, hosts string) {
	test.Helper()
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", gateways)
	test.Setenv("SSRF_WHITELIST", "")
	test.Setenv("SSRF_WHITELIST_EXTRA", hosts)
	test.Setenv("SSRF_DNS_WHITELIST_ONLY", "false")
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "")
	utils.ResetSSRFWhitelistForTest()
	test.Cleanup(utils.ResetSSRFWhitelistForTest)
}

func discoveryRequest(ctx context.Context, service *Service, actor Actor, body string) *httptest.ResponseRecorder {
	router := gin.New()
	service.registerModelDiscovery(router.Group("", func(c *gin.Context) { c.Set(actorKey, actor) }))
	method, endpoint := http.MethodPost, "/admin/model-discovery"
	if body == "" {
		method, endpoint = http.MethodGet, "/admin/gateways"
	}
	request := httptest.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer session-token")
	request.Header.Set("Cookie", "test=session-cookie")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func discoveryBody(base, modelsURL, key string) string {
	return fmt.Sprintf(`{"base_url":%q,"models_url":%q,"api_key":%q}`, base, modelsURL, key)
}

func TestBankModelDiscoveryGateways(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	ctx := context.Background()
	configureDiscovery(test, "", "kxz-fixture,127.0.0.1,10.0.0.8,::1,203.0.113.5,169.254.169.254,demo.invalid")
	response := discoveryRequest(ctx, fixture.svc, admin, "")
	require.Equal(test, http.StatusOK, response.Code)
	require.Contains(test, response.Header().Get("Cache-Control"), "no-store")
	require.JSONEq(test, `{"success":true,"approved_only":false,"data":[],"invalid_count":0}`, response.Body.String())
	for _, invalid := range []string{
		"/", "/v1", "//demo.invalid/v1", "https:demo.invalid/v1", "https:///v1", "ftp://demo.invalid/v1",
		"https://demo.invalid//", "https://demo.invalid/models", "https://demo.invalid/v1/models",
		"http://kxz-fixture:8081", "http://10.0.0.8/", "https://10.0.0.9", "https://demo.invalid:0",
		"https://user:password@demo.invalid/v1", "https://@demo.invalid/v1", "https://demo.invalid/v1?token=private",
		"https://demo.invalid/v1?", "https://demo.invalid/v1#", "https://demo.invalid/v1#private",
		"https://demo.invalid/v1/../v2", "https://demo.invalid/./v1", "https://demo.invalid/v1//x",
		"https://demo.invalid/v1//", "https://demo.invalid/%2e/v1", "https://demo.invalid/v1%2fpath",
		`https://demo.invalid/v1\path`, "https://demo.invalid/v1;x", "https://demo.invalid/v 1",
		"https://demo.invalid:/v1", "https://demo.invalid:0/v1", "https://demo.invalid:65536/v1",
		"https://*.invalid/v1", "https://127.1/v1", "https://0x7f000001/v1", "https://demo..invalid/v1",
		"http://other.invalid/v1", "http://10.0.0.9/v1", "http://203.0.113.5/v1", "http://169.254.169.254/v1",
	} {
		test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", invalid)
		gateways, invalidCount := discoveryGateways()
		require.Empty(test, gateways, invalid)
		require.Equal(test, 1, invalidCount, invalid)
	}
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", " , https://user:private@demo.invalid, ,https://demo.invalid?token=private,")
	response = discoveryRequest(ctx, fixture.svc, admin, "")
	require.JSONEq(test, `{"success":true,"approved_only":true,"data":[],"invalid_count":2}`, response.Body.String())
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", " https://demo.invalid/, https://demo.invalid, "+
		"https://demo.invalid/proxy/v1/, https://demo.invalid/proxy/v1, "+
		"http://kxz-fixture:8081/v1, http://10.0.0.8/prefix, http://[::1]:8000/v1, http://other.invalid/v1")
	response = discoveryRequest(ctx, fixture.svc, admin, "")
	require.JSONEq(test, `{"success":true,"approved_only":true,"invalid_count":1,"data":[
		{"base_url":"https://demo.invalid","models_url":"https://demo.invalid/models"},
		{"base_url":"https://demo.invalid/proxy/v1","models_url":"https://demo.invalid/proxy/v1/models"},
		{"base_url":"http://kxz-fixture:8081/v1","models_url":"http://kxz-fixture:8081/v1/models"},
		{"base_url":"http://10.0.0.8/prefix","models_url":"http://10.0.0.8/prefix/models"},
		{"base_url":"http://[::1]:8000/v1","models_url":"http://[::1]:8000/v1/models"}
	]}`, response.Body.String())
	utils.SetSSRFWhitelistFromRaw("")
	gateways, invalidCount := discoveryGateways()
	require.Empty(test, gateways)
	require.Equal(test, 8, invalidCount)
	test.Setenv("SSRF_DNS_WHITELIST_ONLY", "true")
	response = discoveryRequest(ctx, fixture.svc, admin, "")
	require.JSONEq(test, `{"success":true,"approved_only":true,"data":[],"invalid_count":8}`, response.Body.String())
}

func TestBankModelDiscoveryAuthorizationAndExactPair(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	staff := fixture.user("discovery-staff", false)
	ctx := context.Background()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	base, other := server.URL+"/v1", server.URL+"/proxy"
	configureDiscovery(test, base+","+other, "127.0.0.1")
	endpoint := base + "/models"
	body := discoveryBody(base, endpoint, "new-token")
	for _, actor := range []Actor{staff, {UserID: admin.UserID, TenantID: staff.TenantID}, {}} {
		for _, payload := range []string{"", body} {
			response := discoveryRequest(ctx, fixture.svc, actor, payload)
			require.Equal(test, http.StatusForbidden, response.Code)
			require.NotContains(test, response.Body.String(), server.URL)
			require.NotContains(test, response.Body.String(), "invalid_count")
		}
	}
	badInputs := []string{
		discoveryBody(base+"/", endpoint, "new-token"),
		discoveryBody(base, endpoint+"?q=x", "new-token"),
		discoveryBody(base, other+"/models", "new-token"),
		discoveryBody(other, endpoint, "new-token"),
		discoveryBody(server.URL, server.URL+"/models", "new-token"),
		discoveryBody(" "+base, endpoint, "new-token"),
		fmt.Sprintf(`{"base_url":%q,"models_url":%q}`, base, endpoint),
		discoveryBody(base, endpoint, ""), discoveryBody(base, endpoint, "bad\r\nheader"),
		discoveryBody(base, endpoint, strings.Repeat("a", 4097)),
		strings.TrimSuffix(body, "}") + `,"model_id":"check-target"}`,
		strings.TrimSuffix(body, "}") + `,"credential_id":"saved"}`,
		`{"model_id":"check-target"}`, body + `{}`, body + strings.Repeat(" ", 8192),
	}
	for _, payload := range badInputs {
		response := discoveryRequest(ctx, fixture.svc, admin, payload)
		require.Equal(test, http.StatusBadRequest, response.Code)
		require.NotContains(test, response.Body.String(), "new-token")
		require.NotContains(test, response.Body.String(), server.URL)
	}
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", other)
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "true")
	require.Equal(test, http.StatusBadRequest, discoveryRequest(ctx, fixture.svc, admin, body).Code)
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "")
	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", base)
	utils.SetSSRFWhitelistFromRaw("")
	require.Equal(test, http.StatusBadRequest, discoveryRequest(ctx, fixture.svc, admin, body).Code)
	require.Zero(test, calls.Load())
	require.Zero(test, models.lookups)
	var events []types.AuditLog
	require.NoError(test, fixture.db.Find(&events).Error)
	require.Len(test, events, len(badInputs)+2)
	for _, event := range events {
		require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
		require.JSONEq(test, `{"ok":false,"status":400,"count":0}`, string(event.Details))
	}
}

func TestBankModelDiscoveryAdminEnteredBase(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	ctx := context.Background()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		require.Equal(test, "/entered/v1/models", request.URL.Path)
		require.Equal(test, "Bearer entered-token", request.Header.Get("Authorization"))
		_, _ = io.WriteString(writer, `{"data":[{"id":"chat-a"},{"id":"embed-b","type":"embedding"}]}`)
	}))
	defer server.Close()
	base := server.URL + "/entered/v1"
	configureDiscovery(test, "", "127.0.0.1")
	response := discoveryRequest(ctx, fixture.svc, admin, discoveryBody(base, base+"/models", "entered-token"))
	require.Equal(test, http.StatusOK, response.Code, response.Body.String())
	require.JSONEq(test, `{"success":true,"data":{"models":["chat-a","embed-b"],"truncated":false,"purposes":{"embed-b":"embedding"}}}`, response.Body.String())
	for _, payload := range []string{
		discoveryBody(base, base+"/other", "entered-token"),
		discoveryBody(base+"/models", base+"/models/models", "entered-token"),
		discoveryBody("http://203.0.113.5/v1", "http://203.0.113.5/v1/models", "entered-token"),
		discoveryBody("http://169.254.169.254/v1", "http://169.254.169.254/v1/models", "entered-token"),
		discoveryBody(server.URL, server.URL+"/models", "entered-token"),
	} {
		response := discoveryRequest(ctx, fixture.svc, admin, payload)
		require.Equal(test, http.StatusBadRequest, response.Code, payload)
		require.NotContains(test, response.Body.String(), "entered-token")
	}
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "true")
	response = discoveryRequest(ctx, fixture.svc, admin, discoveryBody(base, base+"/models", "entered-token"))
	require.Equal(test, http.StatusBadRequest, response.Code)
	response = discoveryRequest(ctx, fixture.svc, admin, "")
	require.JSONEq(test, `{"success":true,"approved_only":true,"data":[],"invalid_count":0}`, response.Body.String())
	require.Equal(test, int32(1), calls.Load())
}

func TestBankModelDiscoveryHTTPSRoot(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	configureDiscovery(test, server.URL+"/", "127.0.0.1")
	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "false")
	ctx := context.Background()
	base, endpoint := server.URL, server.URL+"/models"
	response := discoveryRequest(ctx, fixture.svc, admin, "")
	require.JSONEq(test, fmt.Sprintf(`{"success":true,"approved_only":false,"invalid_count":0,"data":[{"base_url":%q,"models_url":%q}]}`, base, endpoint), response.Body.String())
	for _, payload := range []string{
		discoveryBody(base+"/", endpoint, "new-token"),
		discoveryBody(base, base+"/v1/models", "new-token"),
		discoveryBody(base, base+"//models", "new-token"),
	} {
		require.Equal(test, http.StatusBadRequest, discoveryRequest(ctx, fixture.svc, admin, payload).Code)
	}
	for _, payload := range []string{
		discoveryBody(base, endpoint, "new-token"),
		// An admin-entered prefix is fetched under the same TLS rules.
		discoveryBody(base+"/v1", base+"/v1/models", "new-token"),
	} {
		response = discoveryRequest(ctx, fixture.svc, admin, payload)
		require.Equal(test, http.StatusBadGateway, response.Code)
		require.Contains(test, response.Body.String(), "证书")
	}
	require.Zero(test, calls.Load(), "an untrusted TLS certificate must prevent sending the key")
	require.Zero(test, models.lookups)
}

func TestBankModelDiscoveryApprovedGateway(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		assert.Equal(test, http.MethodGet, request.Method)
		assert.Equal(test, "/proxy/v1/models", request.RequestURI)
		assert.Equal(test, "Bearer new-token", request.Header.Get("Authorization"))
		assert.Empty(test, request.Header.Get("Cookie"))
		assert.Empty(test, request.Header.Get("X-API-Key"))
		assert.Equal(test, "application/json", request.Header.Get("Accept"))
		fmt.Fprintf(writer, `{"data":[{"id":"vendor/model-1:7b","owner":"private-key"},{"id":"vendor/model-1:7b"},
			{"id":"模型_2.1"},{"id":"new-token"},{"id":"prefix-NEW-TOKEN-suffix"},{"id":"Bearer new-token"},
			{"id":42},{"id":"a\nb"},{"id":""},{"id":" space "},{"id":"<img>"},{"id":"https://demo.invalid"},
			{"id":"a/../b"},{"id":"%s"},null,{},{"id":"other@v2"}],"token":"new-token"}`, strings.Repeat("x", 101))
	}))
	defer server.Close()
	base := strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + "/proxy/v1"
	configureDiscovery(test, base, "localhost")
	response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "new-token"))
	require.Equal(test, http.StatusOK, response.Code, response.Body.String())
	require.Contains(test, response.Header().Get("Cache-Control"), "no-store")
	require.JSONEq(test, `{"success":true,"data":{"models":["vendor/model-1:7b","模型_2.1","other@v2"],"truncated":false}}`, response.Body.String())
	require.EqualValues(test, 1, calls.Load())
	require.Zero(test, models.lookups)
	var event types.AuditLog
	require.NoError(test, fixture.db.Take(&event).Error)
	require.Equal(test, types.AuditAction("bank.model.discovery"), event.Action)
	require.Equal(test, types.AuditOutcomeSuccess, event.Outcome)
	require.Equal(test, admin.UserID, event.ActorUserID)
	require.Equal(test, "discovery", event.TargetID)
	require.JSONEq(test, `{"ok":true,"status":200,"count":3}`, string(event.Details))
}

func TestBankModelDiscoveryPurposes(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		io.WriteString(writer, `{"data":[
			{"id":"a","type":"chat"},{"id":"a","type":"chat"},
			{"id":"b","type":"embedding"},{"id":"c","type":"rerank"},
			{"id":"conflict","type":"chat"},{"id":"conflict","type":"embedding"},{"id":"conflict","type":"chat"},
			{"id":"unknown","type":"rerank"},{"id":"unknown","type":"other"},
			{"id":"number","type":42},{"id":"object","type":{"type":"chat"}},
			{"id":"upper","type":"Chat"},{"id":"space","type":" chat "},{"id":"no-hint","object":"embedding","TYPE":"chat"},
			{"id":"new-token","type":"embedding"},{"id":"bad id","type":"chat"},{"id":"x/../z","type":"rerank"}
		]}`)
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(test, base, "127.0.0.1")
	response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "new-token"))
	require.Equal(test, http.StatusOK, response.Code)
	require.JSONEq(test, `{"success":true,"data":{
		"models":["a","b","c","conflict","unknown","number","object","upper","space","no-hint"],
		"truncated":false,"purposes":{"a":"chat","b":"embedding","c":"rerank"}
	}}`, response.Body.String())
}

func TestBankModelDiscoveryGatewayErrors(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	var redirects atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/auth/models":
			writer.WriteHeader(http.StatusUnauthorized)
		case "/denied/models":
			writer.WriteHeader(http.StatusForbidden)
		case "/limited/models":
			writer.WriteHeader(http.StatusTooManyRequests)
		case "/failed/models":
			writer.WriteHeader(http.StatusInternalServerError)
		case "/missing/models":
			writer.WriteHeader(http.StatusNotFound)
		case "/redirect/models":
			writer.Header().Set("Location", "/private-token")
			writer.WriteHeader(http.StatusTemporaryRedirect)
		case "/private-token":
			redirects.Add(1)
		case "/timeout/models":
			writer.WriteHeader(http.StatusGatewayTimeout)
		case "/oversized/models":
			io.WriteString(writer, `{"data":[]}`+strings.Repeat(" ", discoveryBodyMax))
			return
		case "/invalid/models":
			io.WriteString(writer, `{"data":null}`)
			return
		}
		io.WriteString(writer, `{"error":"private-token raw provider error"}`)
	}))
	defer server.Close()
	configureDiscovery(test, "", "127.0.0.1")
	cases := []struct {
		prefix string
		status int
		hint   string
	}{
		{"auth", 400, "网关认证失败，请检查 API Key 和访问权限"},
		{"denied", 400, "网关认证失败，请检查 API Key 和访问权限"},
		{"limited", 429, "请求过于频繁"},
		{"failed", 502, "暂时无法"},
		{"missing", 502, "地址前缀"},
		{"redirect", 502, "重定向"},
		{"timeout", 504, "网关请求超时，请稍后重试"},
		{"oversized", 502, "过大"},
		{"invalid", 502, "格式无效"},
		{"malformed", 502, "格式无效"},
	}
	for _, item := range cases {
		base := server.URL + "/" + item.prefix
		test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", base)
		response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "private-token"))
		require.Equal(test, item.status, response.Code, item.prefix)
		require.Contains(test, response.Body.String(), item.hint)
		require.NotContains(test, response.Body.String(), "private-token")
		require.NotContains(test, response.Body.String(), "raw provider")
		require.NotContains(test, response.Body.String(), server.URL)
		require.NotContains(test, response.Body.String(), `"data"`)
	}
	require.Zero(test, redirects.Load())
	var events []types.AuditLog
	require.NoError(test, fixture.db.Order("id").Find(&events).Error)
	require.Len(test, events, len(cases))
	for index, event := range events {
		require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
		require.JSONEq(test, fmt.Sprintf(`{"ok":false,"status":%d,"count":0}`, cases[index].status), string(event.Details))
	}
}

func TestBankModelDiscoveryTimeoutAndAudit(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		<-request.Context().Done()
	}))
	defer server.Close()
	base := server.URL + "/v1"
	configureDiscovery(test, base, "127.0.0.1")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	response := discoveryRequest(ctx, fixture.svc, admin, discoveryBody(base, base+"/models", "new-token"))
	require.Equal(test, http.StatusGatewayTimeout, response.Code)
	require.JSONEq(test, `{"success":false,"message":"网关请求超时，请稍后重试"}`, response.Body.String())
	var event types.AuditLog
	require.NoError(test, fixture.db.Take(&event).Error)
	require.Equal(test, types.AuditOutcomeFailed, event.Outcome)
	require.JSONEq(test, `{"ok":false,"status":504,"count":0}`, string(event.Details))
}

func TestBankModelDiscoveryPaginationHints(test *testing.T) {
	fixture, admin, models := newModelCheckFixture(test)
	cases := []struct {
		hint      string
		truncated bool
	}{
		{`"has_more":true`, true},
		{`"next_cursor":"private-cursor"`, true},
		{`"next_page_token":"private-token"`, true},
		{`"next":"/another-page"`, true},
		{`"has_more":false,"next":null,"next_cursor":"  ","next_page_token":""`, false},
		{`"has_more":"false","next":{"url":"/another-page"}`, false},
	}
	for _, item := range cases {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			calls.Add(1)
			assert.Equal(test, "/v1/models", request.RequestURI)
			fmt.Fprintf(writer, `{"data":[],%s}`, item.hint)
		}))
		base := server.URL + "/v1"
		configureDiscovery(test, base, "127.0.0.1")
		response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "new-token"))
		server.Close()
		require.Equal(test, http.StatusOK, response.Code, item.hint)
		require.JSONEq(test, fmt.Sprintf(`{"success":true,"data":{"models":[],"truncated":%t}}`, item.truncated), response.Body.String())
		require.EqualValues(test, 1, calls.Load())
	}
	require.Zero(test, models.lookups)
}

func TestBankModelDiscoveryLimitAndAuditFailure(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		rows := make([]gin.H, discoveryModelMax)
		for index := range rows {
			rows[index] = gin.H{"id": fmt.Sprintf("model-%d", index)}
		}
		rows[0]["type"] = "chat"
		rows = append(rows, rows[0], gin.H{"id": "bad id"}, gin.H{"id": "new-token"})
		if request.URL.Path == "/more/models" {
			rows = append(rows, gin.H{"id": "extra-model", "type": "embedding"}, gin.H{"id": "model-0", "type": "rerank"})
		}
		json.NewEncoder(writer).Encode(gin.H{"data": rows})
	}))
	defer server.Close()
	base := server.URL + "/more"
	exact := server.URL + "/exact"
	configureDiscovery(test, base+","+exact, "127.0.0.1")
	body := discoveryBody(base, base+"/models", "new-token")
	for _, prefix := range []string{exact, base} {
		response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(prefix, prefix+"/models", "new-token"))
		require.Equal(test, http.StatusOK, response.Code)
		var result struct {
			Data discoveryResult `json:"data"`
		}
		require.NoError(test, json.Unmarshal(response.Body.Bytes(), &result))
		require.Len(test, result.Data.Models, discoveryModelMax)
		require.Equal(test, "model-511", result.Data.Models[discoveryModelMax-1])
		require.Equal(test, prefix == base, result.Data.Truncated)
		if prefix == base {
			require.Empty(test, result.Data.Purposes)
		} else {
			require.Equal(test, map[string]string{"model-0": "chat"}, result.Data.Purposes)
		}
	}
	require.NoError(test, fixture.db.Migrator().DropTable(&types.AuditLog{}))
	response := discoveryRequest(context.Background(), fixture.svc, admin, body)
	require.Equal(test, http.StatusServiceUnavailable, response.Code)
	require.NotContains(test, response.Body.String(), "model-0")
	require.NotContains(test, response.Body.String(), "new-token")
}
