package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/auth"
)

type rateCounter struct {
	hits    []time.Time
	resetAt time.Time
}

// boundedRateLimiter 有界内存滑动窗口限流器，防止异常洪水请求或随机键攻击耗尽服务内存
type boundedRateLimiter struct {
	mu         sync.Mutex
	window     time.Duration
	defaultMax int
	maxEntries int
	buckets    map[string]*rateCounter
}

func newBoundedRateLimiter(window time.Duration, defaultMax, maxEntries int) *boundedRateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	if defaultMax <= 0 {
		defaultMax = 60
	}
	if maxEntries <= 0 {
		maxEntries = 16384
	}
	return &boundedRateLimiter{
		window:     window,
		defaultMax: defaultMax,
		maxEntries: maxEntries,
		buckets:    make(map[string]*rateCounter, 256),
	}
}

func (l *boundedRateLimiter) Allow(key string, limit int) (bool, int) {
	if limit <= 0 {
		limit = l.defaultMax
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) >= l.maxEntries {
		for k, c := range l.buckets {
			if !now.Before(c.resetAt) {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) >= l.maxEntries {
			var oldestK string
			var oldestT time.Time
			first := true
			for k, c := range l.buckets {
				if first || c.resetAt.Before(oldestT) {
					oldestK = k
					oldestT = c.resetAt
					first = false
				}
			}
			if oldestK != "" {
				delete(l.buckets, oldestK)
			}
		}
	}

	c := l.buckets[key]
	if c == nil {
		c = &rateCounter{}
		l.buckets[key] = c
	}
	for len(c.hits) > 0 && !now.Before(c.hits[0].Add(l.window)) {
		c.hits = c.hits[1:]
	}
	if len(c.hits) >= limit {
		return false, int(c.hits[len(c.hits)-limit].Add(l.window).Sub(now).Seconds()) + 1
	}
	c.hits = append(c.hits, now)
	c.resetAt = now.Add(l.window)
	return true, 0
}

// securityGuard 应用层多维防攻击哨兵：针对高频删库、破甲AI额度耗尽、导入/导出洪水及伪造拉取日志写爆盘实施实时熔断
type securityGuard struct {
	destructLimiter    *boundedRateLimiter
	aiLimiter          *boundedRateLimiter
	heavyWriteLimiter  *boundedRateLimiter
	pullFailLogLimiter *boundedRateLimiter
	meituanPullLimiter *boundedRateLimiter
}

func newSecurityGuard() *securityGuard {
	return &securityGuard{
		destructLimiter:    newBoundedRateLimiter(time.Minute, 25, 8192),
		aiLimiter:          newBoundedRateLimiter(time.Minute, 35, 8192),
		heavyWriteLimiter:  newBoundedRateLimiter(time.Minute, 30, 8192),
		pullFailLogLimiter: newBoundedRateLimiter(time.Minute, 10, 8192),
		meituanPullLimiter: newBoundedRateLimiter(time.Minute, 600, 8192),
	}
}

func (g *securityGuard) AllowMeituanPull(ip string, maxPerMin int) (bool, int) {
	if g == nil {
		return true, 0
	}
	if maxPerMin <= 0 {
		maxPerMin = 600
	}
	return g.meituanPullLimiter.Allow("mt:"+ip, maxPerMin)
}

func (g *securityGuard) AllowPullErrorLog(ip string) bool {
	if g == nil {
		return true
	}
	ok, _ := g.pullFailLogLimiter.Allow("pullerr:"+ip, 10)
	return ok
}

func (s *Server) actorKeyForRateLimit(r *http.Request, clientIP string) (bucketKey string, actorID int64, actorName string) {
	for _, token := range s.extractAuthTokens(r) {
		if claims, err := auth.ParseToken(s.jwtSecret, token); err == nil && claims != nil && claims.UserID > 0 {
			name := strings.TrimSpace(claims.Username)
			if name == "" {
				name = "UID#" + strconv.FormatInt(claims.UserID, 10)
			}
			return "uid:" + strconv.FormatInt(claims.UserID, 10), claims.UserID, name
		}
	}
	return "ip:" + clientIP, 0, "IP:" + clientIP
}

func (s *Server) checkRequestRateLimits(w http.ResponseWriter, r *http.Request, clientIP string) bool {
	if s.guard == nil {
		return true
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/") {
		return true
	}

	actorKey, actorID, actorName := s.actorKeyForRateLimit(r, clientIP)

	// 2. 破坏性 DELETE 接口防批量删库熔断
	if r.Method == http.MethodDelete {
		if ok, waitSec := s.guard.destructLimiter.Allow("del:"+actorKey, 25); !ok {
			if s.store != nil {
				s.store.RecordBizLog("platform_api", 1, "安全防护中心", actorID, actorName, "security", "触发防删库速率熔断", p+" · IP="+clientIP)
			}
			w.Header().Set("Retry-After", strconv.Itoa(waitSec))
			writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("触发安全防删库熔断：单分钟删除次数已达上限，请 %d 秒后核验操作权限", waitSec))
			return false
		}
	}

	// 3. AI 推理 / 生图 / 生视频 / Agent 执行接口防额度耗尽熔断
	if strings.HasPrefix(p, "/api/open/v1/") || p == "/api/datacenter/agent/run" || p == "/api/tech/ai/invoke" {
		if ok, waitSec := s.guard.aiLimiter.Allow("ai:"+actorKey, 35); !ok {
			if s.store != nil {
				s.store.RecordBizLog("ai_gateway", 1, "安全防护中心", actorID, actorName, "security", "触发AI调用频次熔断", p+" · IP="+clientIP)
			}
			w.Header().Set("Retry-After", strconv.Itoa(waitSec))
			writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("AI 网关调用过于频繁，请 %d 秒后再试", waitSec))
			return false
		}
	}

	// 4. 大表批量导入/导出操作频次防护
	if r.Method == http.MethodPost && (strings.Contains(p, "/import") || strings.Contains(p, "/export")) {
		if ok, waitSec := s.guard.heavyWriteLimiter.Allow("heavy:"+actorKey, 30); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(waitSec))
			writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("批量导入/导出操作过于频繁，请 %d 秒后再试", waitSec))
			return false
		}
	}

	return true
}

const (
	ssrfDNSCacheTTL        = 5 * time.Minute
	ssrfDNSCacheMaxEntries = 4096
)

type ssrfDNSLookupFlight struct {
	wg  sync.WaitGroup
	err error
}

var (
	ssrfDNSCacheMu    sync.RWMutex
	ssrfDNSCache      = make(map[string]time.Time, 256)
	ssrfDNSInflightMu sync.Mutex
	ssrfDNSInflight   = make(map[string]*ssrfDNSLookupFlight)
	ssrfLookupIPFunc  = net.LookupIP
)

func storeSSRFPositiveDNSCache(key string, expiresAt time.Time) {
	ssrfDNSCacheMu.Lock()
	defer ssrfDNSCacheMu.Unlock()
	if len(ssrfDNSCache) >= ssrfDNSCacheMaxEntries {
		now := time.Now()
		for k, exp := range ssrfDNSCache {
			if !now.Before(exp) {
				delete(ssrfDNSCache, k)
			}
		}
		if len(ssrfDNSCache) >= ssrfDNSCacheMaxEntries {
			for k := range ssrfDNSCache {
				delete(ssrfDNSCache, k)
				if len(ssrfDNSCache) < ssrfDNSCacheMaxEntries {
					break
				}
			}
		}
	}
	ssrfDNSCache[key] = expiresAt
}

func validateExternalHostDNS(host, lowHost string, allowLoopbackForDev bool) error {
	cacheKey := fmt.Sprintf("%s|%t", lowHost, allowLoopbackForDev)
	now := time.Now()
	ssrfDNSCacheMu.RLock()
	exp, cached := ssrfDNSCache[cacheKey]
	ssrfDNSCacheMu.RUnlock()
	if cached && now.Before(exp) {
		return nil
	}

	ssrfDNSInflightMu.Lock()
	if flight, ok := ssrfDNSInflight[cacheKey]; ok {
		ssrfDNSInflightMu.Unlock()
		flight.wg.Wait()
		return flight.err
	}
	flight := &ssrfDNSLookupFlight{}
	flight.wg.Add(1)
	ssrfDNSInflight[cacheKey] = flight
	ssrfDNSInflightMu.Unlock()

	defer func() {
		flight.wg.Done()
		ssrfDNSInflightMu.Lock()
		delete(ssrfDNSInflight, cacheKey)
		ssrfDNSInflightMu.Unlock()
	}()

	ips, lookupErr := ssrfLookupIPFunc(host)
	if lookupErr != nil || len(ips) == 0 {
		if !allowLoopbackForDev {
			flight.err = fmt.Errorf("域名 %s DNS 解析失败，已阻止出站连接", host)
			return flight.err
		}
		return nil
	}
	for _, ip := range ips {
		if allowLoopbackForDev && ip.IsLoopback() {
			continue
		}
		if aigateway.IsBlockedExternalIP(ip) {
			flight.err = fmt.Errorf("域名 %s 解析命中内网或受限 IP 地址，已阻止出站连接", host)
			return flight.err
		}
	}
	storeSSRFPositiveDNSCache(cacheKey, time.Now().Add(ssrfDNSCacheTTL))
	return nil
}

// ValidateSafeExternalEndpoint 出站请求 SSRF 校验：拦截 file://、内网 IP、本机回环及云元数据地址
func ValidateSafeExternalEndpoint(rawURL string, allowLoopbackForDev bool) error {
	host, resolved, err := aigateway.ValidateSafeExternalURLBase(rawURL, allowLoopbackForDev)
	if err != nil || resolved {
		return err
	}
	return validateExternalHostDNS(host, strings.ToLower(host), allowLoopbackForDev)
}

func newSafeServerExternalHTTPClient(timeout time.Duration, allowLoopbackForDev bool) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: aigateway.SharedSafeExternalTransport(allowLoopbackForDev),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向次数过多")
			}
			if req == nil || req.URL == nil {
				return errors.New("重定向目标地址无效")
			}
			if err := ValidateSafeExternalEndpoint(req.URL.String(), allowLoopbackForDev); err != nil {
				return fmt.Errorf("重定向目标未通过 SSRF 安全校验: %w", err)
			}
			if len(via) > 0 && via[0] != nil && via[0].URL != nil &&
				(!strings.EqualFold(via[0].URL.Scheme, req.URL.Scheme) || !strings.EqualFold(via[0].URL.Host, req.URL.Host)) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

var (
	sharedSafeExternalClient15s = newSafeServerExternalHTTPClient(15*time.Second, false)
	sharedSafeExternalClient30s = newSafeServerExternalHTTPClient(30*time.Second, false)
)

type hostGuardKey struct{}

func isJdStaticMediaReadRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	return p == "/api/jd/proxy-image" ||
		strings.HasPrefix(p, "/api/jd/files/") ||
		strings.HasPrefix(p, "/api/jd/graphic/sku-files/") ||
		strings.HasPrefix(p, "/api/jd/graphic/visual-assets/files/")
}

func hostGateway(next http.Handler) http.Handler {
	limiter := newBoundedRateLimiter(time.Minute, 480, 16384)
	mediaLimiter := newBoundedRateLimiter(time.Minute, 3600, 16384)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(hostGuardKey{}) != nil {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") {
			clientIP := extractClientIP(r)
			if isJdStaticMediaReadRequest(r) {
				if ok, wait := mediaLimiter.Allow("media:"+clientIP, 3600); !ok {
					w.Header().Set("Retry-After", strconv.Itoa(wait))
					writeErr(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
					return
				}
			} else if ok, wait := limiter.Allow(clientIP, 480); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(wait))
				writeErr(w, http.StatusTooManyRequests, "请求过于频繁，请稍后再试")
				return
			}
			var limit int64 = 16 << 20
			limitMB := limit >> 20
			if p == "/api/jd/graphic/visual-assets/import-bundle" {
				limit = MaxVisualAssetBundleBodyBytes
				limitMB = MaxVisualAssetBundleUploadBytes >> 20
			} else {
				for _, root := range []string{"/api/assets", "/api/workspace/deliver", "/api/datacenter", "/api/covers", "/api/governance", "/api/quark", "/api/jd", "/api/books", "/api/biz"} {
					if p == root || strings.HasPrefix(p, root+"/") {
						limit = MaxGatewayUploadBodyBytes
						limitMB = MaxTabularUploadBytes >> 20
						break
					}
				}
			}
			if r.ContentLength > limit {
				writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("上传文件体积超出限制（最大 %dMB）", limitMB))
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostGuardKey{}, true)))
	})
}
