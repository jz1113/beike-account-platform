package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/platform/network"
)

var selfHostMetadataHosts = map[string]struct{}{
	"metadata":                   {},
	"metadata.google.internal":   {},
	"instance-data":              {},
	"instance-data.ec2.internal": {},
	"169.254.169.254":            {},
	"169.254.170.2":              {},
	"100.100.100.200":            {},
	"168.63.129.16":              {},
	"fd00:ec2::254":              {},
}

func allowSelfHostLocalTunnel() bool {
	if raw := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_SELFHOST_LOCAL_TUNNEL"))); raw != "" {
		switch raw {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	for _, key := range []string{"BEIKE_ENV", "APP_ENV", "GO_ENV", "NODE_ENV"} {
		val := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if val == "production" || val == "prod" {
			return false
		}
	}
	return true
}

func shouldProbeSelfHostTunnelForURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err == nil {
		host := strings.TrimRight(strings.Trim(strings.ToLower(strings.TrimSpace(parsed.Hostname())), "[]"), ".")
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	return allowSelfHostLocalTunnel()
}

func normalizedURLOrigin(u *url.URL) (string, string, string) {
	if u == nil {
		return "", "", ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.TrimRight(strings.Trim(strings.ToLower(strings.TrimSpace(u.Hostname())), "[]"), ".")
	port := strings.TrimSpace(u.Port())
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return scheme, host, port
}

func sameURLOrigin(a, b *url.URL) bool {
	as, ah, ap := normalizedURLOrigin(a)
	bs, bh, bp := normalizedURLOrigin(b)
	return as != "" && as == bs && ah != "" && ah == bh && ap == bp
}

func validateSelfHostExternalImageURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("自建图片地址格式无效: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return nil, errors.New("自建外部图片仅支持 http/https 协议")
	}
	if u.User != nil {
		return nil, errors.New("自建外部图片地址禁止包含认证信息")
	}
	host := strings.TrimRight(strings.Trim(strings.ToLower(strings.TrimSpace(u.Hostname())), "[]"), ".")
	if host == "" {
		return nil, errors.New("自建外部图片地址缺少主机名")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "0.0.0.0" || host == "::" {
		return nil, errors.New("自建外部图片禁止访问本机回环地址")
	}
	if _, blocked := selfHostMetadataHosts[host]; blocked {
		return nil, errors.New("自建外部图片禁止访问元数据服务地址")
	}
	if network.PrivateIP(host) {
		return nil, errors.New("自建外部图片禁止访问内网或保留地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return nil, errors.New("自建外部图片禁止访问非公网 IP 地址")
		}
	}
	return u, nil
}

func buildSelfHostImageClient(ctx context.Context, rootURL *url.URL, sameOrigin bool) *http.Client {
	cur := ModelHTTP(ctx)
	var baseClient http.Client
	if !sameOrigin && (cur == nil || cur.Transport == nil) {
		baseClient = *network.SafeClient()
	} else if cur != nil {
		baseClient = *cur
	}
	if !sameOrigin {
		if _, isStdTransport := baseClient.Transport.(*http.Transport); isStdTransport {
			// 外链图片始终使用带 DNS 解析 IP 校验的 SafeClient 传输层，防 DNS 重绑定 SSRF
			safe := network.SafeClient()
			baseClient.Transport = safe.Transport
			if baseClient.Timeout == 0 {
				baseClient.Timeout = safe.Timeout
			}
		}
	}
	prevRedirect := baseClient.CheckRedirect
	baseClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("拉取自建图片重定向次数过多")
		}
		if rootURL == nil || !sameURLOrigin(rootURL, req.URL) {
			req.Header.Del("Authorization")
			if _, err := validateSelfHostExternalImageURL(req.URL.String()); err != nil {
				return err
			}
		}
		if prevRedirect != nil {
			return prevRedirect(req, via)
		}
		return nil
	}
	return &baseClient
}

func fetchSelfHostResultImage(ctx context.Context, root, imgURL, apiKey string) (int, http.Header, []byte, error) {
	parsedImg, err := url.Parse(strings.TrimSpace(imgURL))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("自建图片地址格式无效: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsedImg.Scheme))
	if (scheme != "http" && scheme != "https") || parsedImg.User != nil || strings.TrimSpace(parsedImg.Hostname()) == "" {
		return 0, nil, nil, errors.New("自建图片地址协议或主机不合法")
	}
	rootURL, rootErr := url.Parse(strings.TrimSpace(root))
	sameOrigin := rootErr == nil && sameURLOrigin(rootURL, parsedImg)
	keyToSend := apiKey
	if !sameOrigin {
		if _, err := validateSelfHostExternalImageURL(imgURL); err != nil {
			return 0, nil, nil, err
		}
		// 仅向同源上游发送鉴权凭据，外链结果图必须剥离 apiKey
		keyToSend = ""
	}
	dlCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	safeCtx := WithModelHTTP(dlCtx, buildSelfHostImageClient(dlCtx, rootURL, sameOrigin))
	return doSelfHostHTTP(safeCtx, http.MethodGet, imgURL, "", keyToSend, nil, 48<<20)
}
