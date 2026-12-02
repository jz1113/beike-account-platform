package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var blockedHosts = map[string]struct{}{
	"localhost": {}, "metadata.google.internal": {}, "metadata": {},
}

// safeTransport is shared so outbound keep-alive connections expire.
// A transport created per request never hits IdleConnTimeout and pins a TLS
// connection for each call.
var safeTransport = &http.Transport{
	DialContext:           dialPublicContext,
	MaxIdleConns:          64,
	MaxIdleConnsPerHost:   4,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}

var safeHTTP2KeepAliveTransport = func() *http.Transport {
	transport := safeTransport.Clone()
	transport.ForceAttemptHTTP2 = true
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: 20 * time.Second, PingTimeout: 8 * time.Second}
	return transport
}()

// WithHTTP2KeepAlive preserves the guarded dialer and uses a separate pool for
// official requests that can wait a long time for the first response byte.
func WithHTTP2KeepAlive(client *http.Client) *http.Client {
	copy := *client
	if copy.Transport == safeTransport {
		copy.Transport = safeHTTP2KeepAliveTransport
	}
	return &copy
}

func SafeClient() *http.Client {
	return &http.Client{Transport: safeTransport, CheckRedirect: safeRedirect}
}

var devLoopbackTransport = &http.Transport{
	DialContext:           dialLoopbackOrPublicContext,
	MaxIdleConns:          32,
	MaxIdleConnsPerHost:   4,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}

// LoopbackOrSafeClient 非生产环境下允许访问本机回环隧道（如 127.0.0.1:6006 / localhost），仍拦截局域网私网与云元数据地址。
func LoopbackOrSafeClient(allowLoopback bool) *http.Client {
	if !allowLoopback {
		return SafeClient()
	}
	return &http.Client{Transport: devLoopbackTransport, CheckRedirect: devLoopbackRedirect}
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.SplitN(h, "%", 2)[0])
	return ip != nil && ip.IsLoopback()
}

func devLoopbackRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("stopped after 3 redirects")
	}
	host := request.URL.Hostname()
	if !isLoopbackHost(host) && blockedHost(host) {
		return errors.New("Host not allowed")
	}
	return nil
}

func dialLoopbackOrPublicContext(ctx context.Context, networkName, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if isLoopbackHost(host) {
		return dialer.DialContext(ctx, networkName, address)
	}
	return dialPublic(ctx, dialer, networkName, address)
}

type mediaClientKey struct{}

// WithMediaClient binds an unauthenticated media transport to an operation.
func WithMediaClient(ctx context.Context, client *http.Client) context.Context {
	return context.WithValue(ctx, mediaClientKey{}, client)
}

func MediaClient(ctx context.Context) *http.Client {
	if client, ok := ctx.Value(mediaClientKey{}).(*http.Client); ok && client != nil {
		return client
	}
	return SafeClient()
}

func dialPublicContext(ctx context.Context, networkName, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return dialPublic(ctx, dialer, networkName, address)
}

func safeRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("stopped after 3 redirects")
	}
	if blockedHost(request.URL.Hostname()) {
		return errors.New("Host not allowed")
	}
	return nil
}

func dialPublic(ctx context.Context, dialer *net.Dialer, networkName, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if blockedHost(host) {
		return nil, errors.New("Host not allowed")
	}
	if parsed := net.ParseIP(host); parsed != nil {
		if PrivateIP(parsed.String()) {
			return nil, errors.New("Host not allowed")
		}
		return dialer.DialContext(ctx, networkName, address)
	}
	records, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(records) == 0 {
		return nil, errors.New("DNS lookup failed for host")
	}
	targets, err := dialableIPs(records)
	if err != nil {
		return nil, err
	}
	var last error
	for _, ip := range targets {
		conn, err := dialer.DialContext(ctx, networkName, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	if last == nil {
		last = errors.New("DNS lookup failed for host")
	}
	return nil, last
}

// Public addresses are dialed IPv4 first. One unreachable record must not hide
// another that works, and any private address still rejects the whole name.
func dialableIPs(records []net.IPAddr) ([]net.IP, error) {
	if len(records) == 0 {
		return nil, errors.New("DNS lookup failed for host")
	}
	v4 := make([]net.IP, 0, len(records))
	v6 := make([]net.IP, 0)
	for _, record := range records {
		if record.IP.To16() == nil {
			return nil, errors.New("DNS lookup returned invalid IP")
		}
		if blockedHost(record.IP.String()) {
			return nil, errors.New("Resolved to private IP")
		}
		if record.IP.To4() != nil {
			v4 = append(v4, record.IP)
			continue
		}
		v6 = append(v6, record.IP)
	}
	return append(v4, v6...), nil
}

func blockedHost(host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	host = strings.TrimSuffix(host, ".")
	if host == "" || host == "0.0.0.0" {
		return true
	}
	_, blocked := blockedHosts[host]
	return blocked || metadataHost(host) || PrivateIP(strings.SplitN(host, "%", 2)[0])
}

// SafeURL 校验输入是否为公网 HTTPS 地址且不指向本地、内网保留地址或携带敏感查询/认证段。
func SafeURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return false
	}
	return !blockedHost(parsed.Hostname())
}
