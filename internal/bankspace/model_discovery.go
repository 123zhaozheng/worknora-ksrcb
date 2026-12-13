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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

var (
	discoveryHostLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	discoveryNumeric   = regexp.MustCompile(`(?i)^(?:0x[0-9a-f]+|[0-9]+)(?:\.(?:0x[0-9a-f]+|[0-9]+))*$`)
	discoveryPath      = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]+$`)
	discoveryKey       = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)
	discoveryModelID   = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.:/@+-]*$`)
)

func validDiscoveryBase(raw string) bool {
	if len(raw)+len("/models") > 2048 || strings.ContainsAny(raw, `?#%\`) {
		return false
	}
	base, err := url.Parse(raw)
	if err != nil || base.User != nil || base.Hostname() == "" || base.String() != raw ||
		!discoveryPath.MatchString(base.Path) || path.Clean(base.Path) != base.Path ||
		strings.EqualFold(path.Base(base.Path), "models") || strings.HasSuffix(base.Host, ":") {
		return false
	}
	if port := base.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 || port[0] == '0' {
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
	return base.Scheme == "https" && utils.CheckSSRFWhitelistOnly(host) == nil
}

func discoveryGateways() []discoveryGateway {
	gateways := []discoveryGateway{}
	seen := make(map[string]bool)
	for _, entry := range strings.Split(os.Getenv("KXZ_MODEL_DISCOVERY_GATEWAYS"), ",") {
		base := strings.TrimSuffix(strings.TrimSpace(entry), "/")
		if !seen[base] && validDiscoveryBase(base) {
			seen[base] = true
			gateways = append(gateways, discoveryGateway{BaseURL: base, ModelsURL: base + "/models"})
		}
	}
	return gateways
}

func (s *Service) registerModelDiscovery(g *gin.RouterGroup) {
	admin := func(c *gin.Context) {
		if _, err := s.systemAdmin(s.db.WithContext(c.Request.Context()), actorOf(c)); err != nil {
			fail(c, err)
		}
	}
	g.GET("/admin/gateways", admin, func(c *gin.Context) {
		ok(c, discoveryGateways())
	})
	g.POST("/admin/model-discovery", admin, func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if s.search == nil || s.search.audit == nil {
			fail(c, ErrUnavailable)
			return
		}
		models, status, message := discoverModels(c)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
		defer cancel()
		err := s.policyAudit(ctx, s.db.WithContext(ctx), actorOf(c), "bank.model.discovery", "discovery",
			map[string]any{"ok": status == http.StatusOK, "status": status, "count": len(models)})
		if err != nil {
			fail(c, ErrUnavailable)
			return
		}
		if status != http.StatusOK {
			c.AbortWithStatusJSON(status, gin.H{"success": false, "message": message})
			return
		}
		ok(c, gin.H{"models": models})
	})
}

func discoverModels(c *gin.Context) ([]string, int, string) {
	var input struct {
		discoveryGateway
		APIKey string `json:"api_key"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, http.StatusBadRequest, "请求格式错误或内容过大"
	}
	if len(input.APIKey) > 4096 || !discoveryKey.MatchString(input.APIKey) {
		return nil, http.StatusBadRequest, "请填写有效的 API Key"
	}
	for _, gateway := range discoveryGateways() {
		if input.discoveryGateway == gateway {
			return fetchDiscoveryModels(c.Request.Context(), gateway.ModelsURL, input.APIKey)
		}
	}
	return nil, http.StatusBadRequest, "请选择已获批的网关和模型列表地址"
}

func dialPrivateGateway(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !utils.IsSSRFWhitelisted(host) {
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

func fetchDiscoveryModels(ctx context.Context, endpoint, key string) ([]string, int, string) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, http.StatusBadRequest, "网关配置无效"
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	config := utils.SSRFSafeHTTPClientConfig{Timeout: discoveryTimeout, DisableKeepAlives: true, DisableCompression: true}
	transport := utils.NewSSRFSafeTransport(config)
	if request.URL.Scheme == "http" {
		transport.DialContext = dialPrivateGateway
	}
	transport.MaxResponseHeaderBytes = 32 << 10
	client := utils.NewSSRFSafeHTTPClientWithTransport(config, transport)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return discoveryNetworkError(err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, http.StatusBadRequest, "网关认证失败，请检查 API Key 和访问权限"
	case http.StatusNotFound:
		return nil, http.StatusBadGateway, "网关未提供该模型列表接口，请核对地址前缀"
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return discoveryNetworkError(context.DeadlineExceeded)
	case http.StatusTooManyRequests:
		return nil, http.StatusTooManyRequests, "网关请求过于频繁，请稍后重试"
	default:
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			return nil, http.StatusBadGateway, "网关要求重定向，请配置最终地址"
		}
		return nil, http.StatusBadGateway, "网关暂时无法提供模型列表"
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, discoveryBodyMax+1))
	if err != nil {
		return discoveryNetworkError(err)
	}
	if len(body) > discoveryBodyMax {
		return nil, http.StatusBadGateway, "网关返回的模型列表过大"
	}
	var list struct {
		Data []json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &list) != nil || list.Data == nil {
		return nil, http.StatusBadGateway, "网关返回的模型列表格式无效"
	}
	models := []string{}
	seen := make(map[string]bool)
	key = strings.ToLower(key)
	for _, item := range list.Data {
		var model struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(item, &model) != nil {
			continue
		}
		id := model.ID
		if utf8.RuneCountInString(id) > 100 || seen[id] || !discoveryModelID.MatchString(id) || strings.Contains(strings.ToLower(id), key) ||
			strings.Contains(id, "//") || path.Clean(id) != id {
			continue
		}
		seen[id] = true
		models = append(models, id)
		if len(models) == discoveryModelMax {
			break
		}
	}
	return models, http.StatusOK, ""
}

func discoveryNetworkError(err error) ([]string, int, string) {
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return nil, http.StatusGatewayTimeout, "网关请求超时，请稍后重试"
	}
	return nil, http.StatusBadGateway, "无法连接网关，请检查网络、证书及出站访问策略"
}
