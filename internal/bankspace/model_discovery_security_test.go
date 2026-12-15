package bankspace

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

func setDiscoveryApprovedUnset(test *testing.T) {
	test.Helper()
	old, had := os.LookupEnv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY")
	require.NoError(test, os.Unsetenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY"))
	test.Cleanup(func() {
		if had {
			_ = os.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", old)
		} else {
			_ = os.Unsetenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY")
		}
	})
}

func TestBankModelDiscoveryApprovedOnlyParsing(test *testing.T) {
	value := func(raw string) *string { return &raw }
	cases := []struct {
		name     string
		gateways string
		approved *string
		want     bool
	}{
		{"no gateways, unset", "", nil, false},
		{"blank gateways, unset", " , ", nil, true},
		{"blank gateways, empty", "", value(""), false},
		{"gateways, unset legacy", "https://gateway.example", nil, true},
		{"gateways, empty legacy passthrough", "https://gateway.example", value(""), true},
		{"gateways, explicit true", "https://gateway.example", value("true"), true},
		{"gateways, explicit 1", "https://gateway.example", value("1"), true},
		{"gateways, explicit TRUE", "https://gateway.example", value("TRUE"), true},
		{"gateways, explicit false", "https://gateway.example", value("false"), false},
		{"gateways, explicit 0", "https://gateway.example", value("0"), false},
		{"gateways, explicit FALSE", "https://gateway.example", value("FALSE"), false},
		{"no gateways, explicit true", "", value("true"), true},
		{"no gateways, explicit false", "", value("false"), false},
		{"trimmed true", "", value(" true "), true},
		{"invalid yes fails closed", "", value("yes"), true},
		{"invalid on fails closed", "", value("on"), true},
		{"invalid misspelling fails closed", "https://gateway.example", value("flase"), true},
		{"invalid number fails closed", "", value("2"), true},
		{"invalid phrase fails closed", "", value("true false"), true},
	}
	for _, item := range cases {
		test.Run(item.name, func(t *testing.T) {
			t.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", item.gateways)
			if item.approved == nil {
				setDiscoveryApprovedUnset(t)
			} else {
				t.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", *item.approved)
			}
			require.Equal(t, item.want, discoveryApprovedOnly())
		})
	}
}

func TestBankModelDiscoveryConfigWarnings(test *testing.T) {
	var output bytes.Buffer
	logger.SetOutput(&output)
	defer logger.SetOutput(os.Stdout)

	test.Setenv("KXZ_MODEL_DISCOVERY_GATEWAYS", "https://legacy-warning.example")
	setDiscoveryApprovedUnset(test)
	require.True(test, discoveryApprovedOnly())
	output.Reset()
	warnDiscoveryConfig()
	require.Contains(test, output.String(), "KXZ_MODEL_DISCOVERY_GATEWAYS")
	require.Contains(test, output.String(), "KXZ_MODEL_DISCOVERY_APPROVED_ONLY")
	require.Contains(test, output.String(), "approved-list-only")

	test.Setenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY", "yes")
	output.Reset()
	require.True(test, discoveryApprovedOnly())
	require.Contains(test, output.String(), "invalid KXZ_MODEL_DISCOVERY_APPROVED_ONLY")
	require.Contains(test, output.String(), "treating as true")
}

func TestBankModelDiscoveryRestrictedPorts(test *testing.T) {
	configureDiscovery(test, "", "kxz-fixture,127.0.0.1,10.0.0.8,demo.invalid")
	ports := []string{"22", "23", "25", "445", "3389", "5432", "3306", "6379", "27017", "9200", "2379", "2380", "8500", "4001"}
	for _, port := range ports {
		for _, candidate := range []string{
			"http://kxz-fixture:" + port + "/v1",
			"https://10.0.0.8:" + port + "/v1",
			"https://demo.invalid:" + port + "/v1",
		} {
			require.False(test, validDiscoveryBase(candidate), candidate)
		}
		_, err := dialPrivateGateway(context.Background(), "tcp", "127.0.0.1:"+port)
		require.ErrorIs(test, err, ErrForbidden, port)
	}
	require.True(test, validDiscoveryBase("https://demo.invalid:8443/v1"))
	utils.SetSSRFWhitelistFromRaw("demo.invalid")
	client := discoveryHTTPClient("https://demo.invalid/v1/models")
	transport := client.Transport.(*utils.SSRFValidatingRoundTripper).Base.(*http.Transport)
	_, err := transport.DialContext(context.Background(), "tcp", "demo.invalid:6379")
	require.ErrorIs(test, err, ErrForbidden)
}

func TestBankModelDiscoveryInputRejectsRestrictedHostsAndResolvedTargets(test *testing.T) {
	fixture, admin, _ := newModelCheckFixture(test)
	configureDiscovery(test, "", "127.0.0.1,10.0.0.8,demo.invalid")
	invalid := []string{
		"https://localhost/v1",
		"https://localhost:8443/v1",
		"https://metadata.google.internal/v1",
		"https://host.docker.internal/v1",
		"https://kubernetes.default.svc/v1",
		"https://foo.local/v1",
		"https://foo.internal/v1",
		"https://foo.localhost/v1",
		"https://ip6-localhost/v1",
		"https://nonexistent-validation.invalid/v1",
		"https://169.254.169.254/v1",
	}
	for _, base := range invalid {
		require.False(test, validDiscoveryBase(base), base)
		response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "new-token"))
		require.Equal(test, http.StatusBadRequest, response.Code, base)
		require.NotContains(test, response.Body.String(), "new-token")
	}
}

func TestBankModelDiscoveryTransportBlocksRestrictedTargets(test *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	hostPort := strings.TrimPrefix(server.URL, "http://")
	configureDiscovery(test, "", "")
	for _, endpoint := range []string{
		"http://" + hostPort + "/models",
		"https://" + hostPort + "/models",
		"http://localhost:" + strings.Split(hostPort, ":")[1] + "/models",
		"https://localhost:" + strings.Split(hostPort, ":")[1] + "/models",
		"http://169.254.169.254/models",
		"https://169.254.169.254/models",
		"https://ip6-localhost/models",
	} {
		result, status, message := fetchDiscoveryModels(context.Background(), endpoint, "private-token")
		require.Equal(test, http.StatusBadGateway, status, endpoint)
		require.Empty(test, result.Models, endpoint)
		require.NotContains(test, message, "private-token")
	}
	require.Zero(test, calls.Load())

	configureDiscovery(test, "", "169.254.169.254")
	_, err := dialPrivateGateway(context.Background(), "tcp", "169.254.169.254:80")
	require.ErrorIs(test, err, ErrForbidden)
}

func TestBankModelDiscoveryRedirectNotFollowed(test *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		targetCalls.Add(1)
		writer.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL+"/models", http.StatusFound)
	}))
	defer redirect.Close()
	fixture, admin, _ := newModelCheckFixture(test)
	configureDiscovery(test, "", "127.0.0.1")
	base := redirect.URL + "/v1"
	response := discoveryRequest(context.Background(), fixture.svc, admin, discoveryBody(base, base+"/models", "private-token"))
	require.Equal(test, http.StatusBadGateway, response.Code)
	require.Contains(test, response.Body.String(), "重定向")
	require.NotContains(test, response.Body.String(), "private-token")
	require.Zero(test, targetCalls.Load())
}
