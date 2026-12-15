package bankspace

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

const (
	discoveryTimeout  = 10 * time.Second
	discoveryBodyMax  = 1 << 20
	discoveryModelMax = 512
)

type discoveryGateway struct {
	BaseURL   string `json:"base_url"`
	ModelsURL string `json:"models_url"`
}

type discoveryInput struct {
	discoveryGateway
	APIKey string `json:"api_key"`
}

type discoveryResult struct {
	Models    []string          `json:"models"`
	Truncated bool              `json:"truncated"`
	Purposes  map[string]string `json:"purposes,omitempty"`
}

var (
	discoveryHostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	discoveryNumeric   = regexp.MustCompile(`(?i)^(?:0x[0-9a-f]+|[0-9]+)(?:\.(?:0x[0-9a-f]+|[0-9]+))*$`)
	discoveryPath      = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]+$`)
	discoveryKey       = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)
	discoveryModelID   = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.:/@+-]*$`)
)

// discoveryRestrictedPorts mirrors utils.restrictedPorts. The upstream map is
// unexported, and the discovery path must enforce the same non-HTTP service
// port blacklist at both the input boundary and the dial boundary without
// modifying internal/utils/security.go.
var discoveryRestrictedPorts = map[string]bool{
	"22":    true, // SSH
	"23":    true, // Telnet
	"25":    true, // SMTP
	"445":   true, // SMB
	"3389":  true, // RDP
	"5432":  true, // PostgreSQL
	"3306":  true, // MySQL
	"6379":  true, // Redis
	"27017": true, // MongoDB
	"9200":  true, // Elasticsearch
	"2379":  true, // etcd
	"2380":  true, // etcd
	"8500":  true, // Consul
	"4001":  true, // etcd (old)
}

func discoveryRestrictedPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return false
	}
	return discoveryRestrictedPorts[strconv.FormatUint(number, 10)]
}

func validDiscoveryBase(raw string) bool {
	if len(raw)+len("/models") > 2048 || strings.ContainsAny(raw, `?#%\`) {
		return false
	}
	base, err := url.Parse(raw)
	if err != nil || base.User != nil || base.Hostname() == "" || base.String() != raw || strings.HasSuffix(base.Host, ":") {
		return false
	}
	if base.Path == "" {
		if base.Scheme != "https" {
			return false
		}
	} else if !discoveryPath.MatchString(base.Path) || path.Clean(base.Path) != base.Path ||
		strings.EqualFold(path.Base(base.Path), "models") {
		return false
	}
	if port := base.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 || port[0] == '0' || discoveryRestrictedPort(port) {
			return false
		}
	}
	host := base.Hostname()
	address, err := netip.ParseAddr(host)
	if err == nil {
		if !utils.IsSSRFWhitelisted(host) || address.Is4In6() || address.Is4() && strings.HasPrefix(base.Host, "[") {
			return false
		}
		return base.Scheme == "https" || base.Scheme == "http" && (address.IsPrivate() || address.IsLoopback())
	}
	if len(host) > 253 || strings.ContainsAny(base.Host, "[]") || discoveryNumeric.MatchString(host) {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !discoveryHostLabel.MatchString(label) {
			return false
		}
	}
	if base.Scheme == "http" {
		return utils.IsSSRFWhitelisted(host)
	}
	if base.Scheme != "https" {
		return false
	}
	if utils.IsSSRFWhitelisted(host) {
		return true
	}
	// Non-whitelisted HTTPS hosts follow the same outbound policy as the
	// runtime dialer: restricted hostnames/suffixes, DNS resolution and
	// restricted resolved IPs are rejected at input time (HTTP 400) instead
	// of surfacing as an opaque dial-time 502.
	return utils.ValidateURLForSSRF(raw) == nil
}

func discoveryGateways() ([]discoveryGateway, int) {
	gateways := []discoveryGateway{}
	invalidCount := 0
	seen := make(map[string]bool)
	for _, entry := range strings.Split(os.Getenv("KXZ_MODEL_DISCOVERY_GATEWAYS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		base := strings.TrimSuffix(entry, "/")
		if seen[base] {
			continue
		}
		if !validDiscoveryBase(base) {
			invalidCount++
			continue
		}
		seen[base] = true
		gateways = append(gateways, discoveryGateway{BaseURL: base, ModelsURL: base + "/models"})
	}
	return gateways, invalidCount
}

func discoveryGatewaysConfigured() bool {
	return strings.TrimSpace(os.Getenv("KXZ_MODEL_DISCOVERY_GATEWAYS")) != ""
}

// discoveryApprovedOnly restores the deployment-approved-list-only mode.
// By default a system admin may fetch the model list from any service
// prefix that passes the outbound (SSRF) policy; set
// KXZ_MODEL_DISCOVERY_APPROVED_ONLY=true to require KXZ_MODEL_DISCOVERY_GATEWAYS.
// For upgraded deployments that still configure KXZ_MODEL_DISCOVERY_GATEWAYS
// without explicitly setting KXZ_MODEL_DISCOVERY_APPROVED_ONLY, legacy
// fail-closed list-only behavior is preserved. Any non-empty value that does
// not parse as a boolean is treated as true and logged as a warning.
func discoveryApprovedOnly() bool {
	raw := strings.TrimSpace(os.Getenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY"))
	if raw == "" {
		return discoveryGatewaysConfigured()
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		logger.Warnf(context.Background(),
			"[bankspace] invalid KXZ_MODEL_DISCOVERY_APPROVED_ONLY=%q; treating as true (approved-list-only)", raw)
		return true
	}
	return value
}

func warnDiscoveryConfig() {
	rawApproved := strings.TrimSpace(os.Getenv("KXZ_MODEL_DISCOVERY_APPROVED_ONLY"))
	if rawApproved == "" && discoveryGatewaysConfigured() {
		logger.Warnf(context.Background(),
			"[bankspace] KXZ_MODEL_DISCOVERY_GATEWAYS is set without KXZ_MODEL_DISCOVERY_APPROVED_ONLY; "+
				"keeping legacy approved-list-only mode (fail-closed). Set KXZ_MODEL_DISCOVERY_APPROVED_ONLY=true "+
				"to keep it explicit, or false to allow admin-entered addresses")
		return
	}
	if rawApproved != "" {
		if _, err := strconv.ParseBool(rawApproved); err != nil {
			logger.Warnf(context.Background(),
				"[bankspace] invalid KXZ_MODEL_DISCOVERY_APPROVED_ONLY=%q; treating as true (approved-list-only)", rawApproved)
		}
	}
}

func (s *Service) registerModelDiscovery(g *gin.RouterGroup) {
	warnDiscoveryConfig()
	admin := func(c *gin.Context) {
		if _, err := s.systemAdmin(s.db.WithContext(c.Request.Context()), actorOf(c)); err != nil {
			fail(c, err)
		}
	}
	g.GET("/admin/gateways", admin, func(c *gin.Context) {
		gateways, invalidCount := discoveryGateways()
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gateways, "invalid_count": invalidCount,
			"approved_only": discoveryApprovedOnly()})
	})
	g.POST("/admin/model-candidate-check", admin, s.checkModelCandidate)
	g.POST("/admin/model-discovery", admin, func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if s.search == nil || s.search.audit == nil {
			fail(c, ErrUnavailable)
			return
		}
		result, status, message := discoverModels(c)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
		defer cancel()
		err := s.policyAudit(ctx, s.db.WithContext(ctx), actorOf(c), "bank.model.discovery", "discovery",
			map[string]any{"ok": status == http.StatusOK, "status": status, "count": len(result.Models)})
		if err != nil {
			fail(c, ErrUnavailable)
			return
		}
		if status != http.StatusOK {
			c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
			return
		}
		ok(c, result)
	})
}

func decodeDiscoveryInput(c *gin.Context, input any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	decoder.DisallowUnknownFields()
	return decoder.Decode(input) == nil && decoder.Decode(new(any)) == io.EOF
}

func (input discoveryInput) validate() string {
	if len(input.APIKey) > 4096 || !discoveryKey.MatchString(input.APIKey) {
		return "请填写有效的 API Key"
	}
	gateways, _ := discoveryGateways()
	if slices.Contains(gateways, input.discoveryGateway) {
		return ""
	}
	if discoveryApprovedOnly() {
		return "请选择已获批的网关和模型列表地址"
	}
	// Admin-entered address: same outbound policy WeKnora applies to model
	// base URLs (SSRF whitelist, https for public hosts, http only for
	// whitelisted private hosts), and the list path is always <base>/models.
	if !validDiscoveryBase(input.BaseURL) || input.ModelsURL != input.BaseURL+"/models" {
		return "服务地址无效或不在出站访问策略内，请填写不含 /models 的服务前缀"
	}
	return ""
}

func validDiscoveryModelID(id, lowerKey string) bool {
	return utf8.RuneCountInString(id) <= 100 && discoveryModelID.MatchString(id) &&
		!strings.Contains(strings.ToLower(id), lowerKey) && !strings.Contains(id, "//") && path.Clean(id) == id
}

func discoverModels(c *gin.Context) (discoveryResult, int, string) {
	var input discoveryInput
	if !decodeDiscoveryInput(c, &input, 8<<10) {
		return discoveryResult{}, http.StatusBadRequest, "请求格式错误或内容过大"
	}
	if message := input.validate(); message != "" {
		return discoveryResult{}, http.StatusBadRequest, message
	}
	return fetchDiscoveryModels(c.Request.Context(), input.ModelsURL, input.APIKey)
}

func dialPrivateGateway(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || discoveryRestrictedPort(port) || !utils.IsSSRFWhitelisted(host) {
		return nil, ErrForbidden
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, address := range addresses {
		if !address.IsPrivate() && !address.IsLoopback() {
			return nil, ErrForbidden
		}
	}
	var dialer net.Dialer
	for _, address := range addresses {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, ErrUnavailable
}

func discoveryHTTPClient(endpoint string) *http.Client {
	config := utils.SSRFSafeHTTPClientConfig{Timeout: discoveryTimeout, DisableKeepAlives: true, DisableCompression: true}
	transport := utils.NewSSRFSafeTransport(config)
	if strings.HasPrefix(endpoint, "http://") {
		transport.DialContext = dialPrivateGateway
	}
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil || discoveryRestrictedPort(port) {
			return nil, ErrForbidden
		}
		return dial(ctx, network, addr)
	}
	transport.MaxResponseHeaderBytes = 32 << 10
	client := utils.NewSSRFSafeHTTPClientWithTransport(config, transport)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func fetchDiscoveryModels(ctx context.Context, endpoint, key string) (discoveryResult, int, string) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return discoveryResult{}, http.StatusBadRequest, "网关配置无效"
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	response, err := discoveryHTTPClient(endpoint).Do(request)
	if err != nil {
		return discoveryNetworkError(err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return discoveryResult{}, http.StatusBadRequest, "网关认证失败，请检查 API Key 和访问权限"
	case http.StatusNotFound:
		return discoveryResult{}, http.StatusBadGateway, "网关未提供该模型列表接口，请核对地址前缀"
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return discoveryNetworkError(context.DeadlineExceeded)
	case http.StatusTooManyRequests:
		return discoveryResult{}, http.StatusTooManyRequests, "网关请求过于频繁，请稍后重试"
	default:
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			return discoveryResult{}, http.StatusBadGateway, "网关要求重定向，请配置最终地址"
		}
		return discoveryResult{}, http.StatusBadGateway, "网关暂时无法提供模型列表"
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, discoveryBodyMax+1))
	if err != nil {
		return discoveryNetworkError(err)
	}
	if len(body) > discoveryBodyMax {
		return discoveryResult{}, http.StatusBadGateway, "网关返回的模型列表过大"
	}
	var list struct {
		Data          []json.RawMessage `json:"data"`
		HasMore       json.RawMessage   `json:"has_more"`
		Next          json.RawMessage   `json:"next"`
		NextCursor    json.RawMessage   `json:"next_cursor"`
		NextPageToken json.RawMessage   `json:"next_page_token"`
	}
	if json.Unmarshal(body, &list) != nil || list.Data == nil {
		return discoveryResult{}, http.StatusBadGateway, "网关返回的模型列表格式无效"
	}
	result := discoveryResult{Models: []string{}, Truncated: string(list.HasMore) == "true"}
	for _, raw := range []json.RawMessage{list.Next, list.NextCursor, list.NextPageToken} {
		var token string
		if len(raw) > 0 && json.Unmarshal(raw, &token) == nil && strings.TrimSpace(token) != "" {
			result.Truncated = true
			break
		}
	}
	result.Purposes = make(map[string]string)
	seen := make(map[string]bool)
	key = strings.ToLower(key)
	for _, item := range list.Data {
		var fields map[string]json.RawMessage
		var id, purpose string
		if json.Unmarshal(item, &fields) != nil || json.Unmarshal(fields["id"], &id) != nil || !validDiscoveryModelID(id, key) {
			continue
		}
		if raw, ok := fields["type"]; ok {
			_ = json.Unmarshal(raw, &purpose)
		}
		if seen[id] {
			if result.Purposes[id] != purpose {
				delete(result.Purposes, id)
			}
			continue
		}
		if len(result.Models) == discoveryModelMax {
			result.Truncated = true
			continue
		}
		seen[id] = true
		result.Models = append(result.Models, id)
		switch purpose {
		case "chat", "embedding", "rerank":
			result.Purposes[id] = purpose
		}
	}
	return result, http.StatusOK, ""
}

func discoveryNetworkError(err error) (discoveryResult, int, string) {
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return discoveryResult{}, http.StatusGatewayTimeout, "网关请求超时，请稍后重试"
	}
	return discoveryResult{}, http.StatusBadGateway, "无法连接网关，请检查网络、证书及出站访问策略"
}
