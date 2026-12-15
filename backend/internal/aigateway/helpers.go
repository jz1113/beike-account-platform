package aigateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
)

var (
	objectOutputUploaderMu sync.RWMutex
	objectOutputUploader   func(ctx context.Context, filename, contentType string, raw []byte) (string, error)
)

// SetObjectOutputUploader 注册 AI 网关生成图片的云端对象存储上传钩子（为空时不启用）。
func SetObjectOutputUploader(fn func(ctx context.Context, filename, contentType string, raw []byte) (string, error)) {
	objectOutputUploaderMu.Lock()
	objectOutputUploader = fn
	objectOutputUploaderMu.Unlock()
}

func NewTaskID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(b[:4]))
}

var sharedGatewayTransport = newSharedGatewayTransport()

func newSharedGatewayTransport() *http.Transport {
	proxyGuard := func(req *http.Request) (*url.URL, error) {
		p, err := http.ProxyFromEnvironment(req)
		if err != nil || p == nil {
			return nil, err
		}
		host := strings.ToLower(p.Hostname())
		if (host == "127.0.0.1" || host == "localhost") && p.Port() == "57777" {
			return nil, nil
		}
		return p, nil
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.Proxy = proxyGuard
		tr.MaxIdleConns = 256
		tr.MaxIdleConnsPerHost = 100
		tr.IdleConnTimeout = 90 * time.Second
		return tr
	}
	return &http.Transport{
		Proxy:               proxyGuard,
		MaxIdleConns:        256,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
	}
}

func doHTTPJSON(ctx context.Context, method, endpoint string, headers map[string]string, payload any, timeout time.Duration) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{Timeout: timeout, Transport: sharedGatewayTransport}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	return resp.StatusCode, raw, err
}

func ShouldFallbackRoute(status int, rawBody []byte) bool {
	// 仅在鉴权被拒、余额不足(402)、路由不存在(404/405)、媒体类型不匹配(415)或限流(429)时允许自动回退；
	// 对 500/502/503/504 等上游可能已受理并扣费的超时/服务端异常，禁止自动回退重试。
	if status == http.StatusUnauthorized || status == http.StatusPaymentRequired ||
		status == http.StatusForbidden ||
		status == http.StatusNotFound || status == http.StatusMethodNotAllowed ||
		status == http.StatusUnsupportedMediaType ||
		status == http.StatusTooManyRequests {
		return true
	}
	lower := strings.ToLower(string(rawBody))
	for _, hint := range []string{
		"无可用渠道",
		"没有可用源站",
		"不支持此 api 路径",
		"余额不足",
		"配额不足",
		"额度不足",
		"no available channel",
		"no available",
		"model not found",
		"model_not_found",
		"does not exist",
		"invalid_model",
		"unknown model",
		"unsupported model",
		"insufficient balance",
		"insufficient quota",
		"insufficient_quota",
		"insufficient funds",
		"insufficient credit",
		"quota exceeded",
		"out of credits",
	} {
		if strings.Contains(lower, strings.ToLower(hint)) {
			return true
		}
	}
	return false
}

// isPreConnectNetworkError 判断传输错误是否明确发生在连接建立前（如 DNS 失败或 connection refused），
// 上游绝对未收到请求时才允许跨站回退；客户端读响应超时、等待响应头超时、EOF 等可能已扣费的场景一律返回 false。
func isPreConnectNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "network is unreachable")
}

func decodeJSONMapUseNumber(raw []byte) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var parsed map[string]any
	if err := dec.Decode(&parsed); err != nil {
		return nil
	}
	return parsed
}

var gatewayBlockedCIDRs = func() []*net.IPNet {
	cidrs := []string{
		"100.64.0.0/10",
		"192.0.0.0/24",
		"192.0.2.0/24",
		"198.18.0.0/15",
		"198.51.100.0/24",
		"203.0.113.0/24",
	}
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			out = append(out, n)
		}
	}
	return out
}()

// IsBlockedExternalIP 判断 IP 是否命中回环、内网、保留或云元数据黑名单网段
func IsBlockedExternalIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, cidr := range gatewayBlockedCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidateSafeExternalURLBase 完成不依赖 DNS 查询的 URL 结构、协议与直接 IP/保留域名校验。
// 返回 host（仅域名待查 DNS 时有效）及是否已在本地阶段决断通过（IP 字面量或允许的 localhost）。
func ValidateSafeExternalURLBase(rawURL string, allowLoopbackForDev bool) (string, bool, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", false, errors.New("目标地址不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false, errors.New("目标地址 URL 格式无效")
	}
	if u.User != nil {
		return "", false, errors.New("目标 URL 禁止内嵌认证凭据")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return "", false, errors.New("目标地址缺少主机名")
	}
	if !allowLoopbackForDev {
		if scheme != "https" {
			return "", false, errors.New("外部参考地址仅允许使用 HTTPS 协议")
		}
	} else if scheme != "https" && scheme != "http" {
		return "", false, errors.New("仅允许 HTTP/HTTPS 协议")
	}
	if ip := net.ParseIP(host); ip != nil {
		if allowLoopbackForDev && ip.IsLoopback() {
			return host, true, nil
		}
		if IsBlockedExternalIP(ip) {
			return "", false, fmt.Errorf("禁止访问内网、回环或保留 IP 地址: %s", host)
		}
		return host, true, nil
	}
	lowHost := strings.ToLower(host)
	if lowHost == "localhost" || strings.HasSuffix(lowHost, ".localhost") || strings.HasSuffix(lowHost, ".local") || strings.HasSuffix(lowHost, ".internal") {
		if allowLoopbackForDev && (lowHost == "localhost" || strings.HasSuffix(lowHost, ".localhost")) {
			return host, true, nil
		}
		return "", false, fmt.Errorf("禁止访问本地或内网保留域名: %s", host)
	}
	return host, false, nil
}

// ValidateSafeExternalEndpoint 出站请求 SSRF 校验：拦截 file://、内网 IP、本机回环及云元数据地址
func ValidateSafeExternalEndpoint(rawURL string, allowLoopbackForDev bool) error {
	host, resolved, err := ValidateSafeExternalURLBase(rawURL, allowLoopbackForDev)
	if err != nil || resolved {
		return err
	}
	ips, lookupErr := net.LookupIP(host)
	if lookupErr != nil || len(ips) == 0 {
		if !allowLoopbackForDev {
			return fmt.Errorf("域名 %s DNS 解析失败，已阻止出站连接", host)
		}
		return nil
	}
	for _, ip := range ips {
		if allowLoopbackForDev && ip.IsLoopback() {
			continue
		}
		if IsBlockedExternalIP(ip) {
			return fmt.Errorf("域名 %s 解析命中内网或受限 IP 地址，已阻止出站连接", host)
		}
	}
	return nil
}

func sameOriginURL(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// NewSafeDialContext 构造带拨号阶段公网 IP 校验（防 DNS Rebinding）的 DialContext。
func NewSafeDialContext(dialer *net.Dialer, allowLoopbackForDev bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if !(allowLoopbackForDev && ip.IsLoopback()) && IsBlockedExternalIP(ip) {
				return nil, fmt.Errorf("禁止连接内网、回环或保留 IP 地址: %s", host)
			}
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("域名 %s DNS 解析失败: %v", host, err)
		}
		allowed := make([]string, 0, len(ips))
		for _, ipAddr := range ips {
			if allowLoopbackForDev && ipAddr.IP.IsLoopback() {
				allowed = append(allowed, net.JoinHostPort(ipAddr.IP.String(), port))
				continue
			}
			if IsBlockedExternalIP(ipAddr.IP) {
				return nil, fmt.Errorf("域名 %s 解析命中内网或受限 IP 地址，已阻止出站连接", host)
			}
			allowed = append(allowed, net.JoinHostPort(ipAddr.IP.String(), port))
		}
		var lastDialErr error
		for _, target := range allowed {
			conn, dErr := dialer.DialContext(ctx, network, target)
			if dErr == nil {
				return conn, nil
			}
			lastDialErr = dErr
		}
		return nil, lastDialErr
	}
}

func newSafeExternalTransport(allowLoopbackForDev bool) *http.Transport {
	tr := sharedGatewayTransport.Clone()
	tr.DialContext = NewSafeDialContext(&net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}, allowLoopbackForDev)
	return tr
}

var (
	safeExternalTransportStrict = newSafeExternalTransport(false)
	safeExternalTransportDev    = newSafeExternalTransport(true)
)

// SharedSafeExternalTransport 返回按 allowLoopbackForDev 复用的包级单例安全 Transport，避免每请求 Clone 泄漏连接池与协程。
func SharedSafeExternalTransport(allowLoopbackForDev bool) *http.Transport {
	if allowLoopbackForDev {
		return safeExternalTransportDev
	}
	return safeExternalTransportStrict
}

// NewSafeExternalHTTPClient 构造具备防 DNS Rebinding（Dial 阶段二次校验解析 IP）与防恶意重定向的出站客户端
func NewSafeExternalHTTPClient(timeout time.Duration, allowLoopbackForDev bool, stripAuthOnCrossOrigin bool) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: SharedSafeExternalTransport(allowLoopbackForDev),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向次数过多")
			}
			if err := ValidateSafeExternalEndpoint(req.URL.String(), allowLoopbackForDev); err != nil {
				return fmt.Errorf("重定向目标未通过 SSRF 安全校验: %w", err)
			}
			if stripAuthOnCrossOrigin && len(via) > 0 && !sameOriginURL(via[0].URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

func ExtractUpstreamError(data map[string]any, raw []byte, status int) string {
	if data != nil {
		if errObj, ok := data["error"].(map[string]any); ok {
			if msg := firstNonEmptyString(errObj, "message", "msg", "detail"); msg != "" {
				return msg
			}
		}
		if msg := firstNonEmptyString(data, "message", "msg", "fail_reason", "detail", "error"); msg != "" {
			return msg
		}
		if baseResp, ok := data["base_resp"].(map[string]any); ok {
			if msg := firstNonEmptyString(baseResp, "status_msg"); msg != "" {
				return msg
			}
		}
	}
	if s := strings.TrimSpace(string(raw)); s != "" && len(s) < 600 {
		return s
	}
	return fmt.Sprintf("上游接口返回 HTTP %d", status)
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		raw, exists := m[k]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case json.Number:
			if s := strings.TrimSpace(v.String()); s != "" {
				return s
			}
		case int:
			return strconv.Itoa(v)
		case int64:
			return strconv.FormatInt(v, 10)
		case uint64:
			return strconv.FormatUint(v, 10)
		case float64:
			if v == float64(int64(v)) {
				return strconv.FormatInt(int64(v), 10)
			}
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

// SaveBase64ImageToOutputs 将 Base64 图片数据保存至 ai-outputs 目录（内部使用有界超时上下文）
func SaveBase64ImageToOutputs(dataDir, dataOrB64 string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return SaveBase64ImageToOutputsContext(ctx, dataDir, dataOrB64)
}

// SaveBase64ImageToOutputsContext 将 Base64 图片数据保存至 ai-outputs 目录，支持继承上游取消上下文
func SaveBase64ImageToOutputsContext(ctx context.Context, dataDir, dataOrB64 string) (string, error) {
	if dataDir == "" {
		return "", fmt.Errorf("未配置存储目录")
	}
	b64 := strings.TrimSpace(dataOrB64)
	headerCT := ""
	if strings.HasPrefix(b64, "data:") {
		head, body, ok := strings.Cut(b64, ",")
		if !ok {
			return "", fmt.Errorf("无效的图片 DataURL")
		}
		b64 = strings.TrimSpace(body)
		switch {
		case strings.Contains(head, "image/jpeg"), strings.Contains(head, "image/jpg"):
			headerCT = "image/jpeg"
		case strings.Contains(head, "image/webp"):
			headerCT = "image/webp"
		case strings.Contains(head, "image/png"):
			headerCT = "image/png"
		case strings.Contains(head, "image/gif"):
			headerCT = "image/gif"
		}
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		if raw2, err2 := base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "=")); err2 == nil && len(raw2) > 0 {
			raw = raw2
		} else {
			return "", fmt.Errorf("解码图片 Base64 失败")
		}
	}
	ct := strings.ToLower(strings.TrimSpace(http.DetectContentType(raw)))
	if !strings.HasPrefix(ct, "image/") {
		if headerCT != "" {
			ct = headerCT
		} else {
			ct = "image/png"
		}
	}
	return SaveBinaryImageToOutputsContext(ctx, dataDir, raw, ct)
}

// SaveBinaryImageToOutputs 将二进制图片数据保存至 ai-outputs 目录并返回站内相对 URL（内部使用有界超时上下文）
func SaveBinaryImageToOutputs(dataDir string, raw []byte, contentType string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return SaveBinaryImageToOutputsContext(ctx, dataDir, raw, contentType)
}

// SaveBinaryImageToOutputsContext 将二进制图片数据保存至 ai-outputs 目录并返回站内相对 URL，继承调用方取消与超时上下文
func SaveBinaryImageToOutputsContext(ctx context.Context, dataDir string, raw []byte, contentType string) (string, error) {
	if dataDir == "" {
		return "", fmt.Errorf("未配置存储目录")
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("图片内容为空")
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
	}
	ext := ".png"
	ctLower := strings.ToLower(strings.TrimSpace(contentType))
	switch {
	case strings.Contains(ctLower, "jpeg"), strings.Contains(ctLower, "jpg"):
		ext = ".jpg"
	case strings.Contains(ctLower, "webp"):
		ext = ".webp"
	case strings.Contains(ctLower, "gif"):
		ext = ".gif"
	}
	var rb [4]byte
	_, _ = rand.Read(rb[:])
	filename := fmt.Sprintf("img_%d_%s%s", time.Now().UnixMilli(), hex.EncodeToString(rb[:]), ext)
	objectOutputUploaderMu.RLock()
	uploader := objectOutputUploader
	objectOutputUploaderMu.RUnlock()
	if uploader != nil {
		remoteURL, upErr := uploader(ctx, filename, ctLower, raw)
		if upErr != nil {
			if strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) != "1" {
				return "", upErr
			}
		} else if strings.TrimSpace(remoteURL) != "" {
			return strings.TrimSpace(remoteURL), nil
		}
	}
	outDir := filepath.Join(dataDir, "ai-outputs")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, filename), raw, 0o644); err != nil {
		return "", err
	}
	return "/api/open/v1/files/" + filename, nil
}

func truncateString(s string, maxLen int) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(strings.TrimSpace(s), "\x00", ""), "")
	if maxLen <= 0 {
		return ""
	}
	if len(s) <= maxLen {
		return s
	}
	// 按 UTF-8 字符边界安全回退截断，防止截断多字节中文导致 PostgreSQL SQLSTATE 22021 报错
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if cut == 0 {
		return "...(已截断)"
	}
	return s[:cut] + "...(已截断)"
}

func buildSiteSummaryMap(sites []model.AiProviderSite) map[int64]model.AiProviderSite {
	m := make(map[int64]model.AiProviderSite, len(sites))
	for _, s := range sites {
		m[s.ID] = s
	}
	return m
}
