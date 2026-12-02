package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	wanbangMaxBodyBytes      = 8 << 20
	wanbangGatewayTimeout    = 28 * time.Second
	wanbangDefaultScheme     = "https"
	wanbangManualMaxAttempts = 3
)

var defaultWanbangGatewayHosts = []string{
	"api-gw.onebound.cn",
	"api-1.onebound.cn",
	"api-2.onebound.cn",
	"api-3.onebound.cn",
	"api-4.onebound.cn",
}

type jdSingleWanbangAttemptKey struct{}

func withJdSingleWanbangAttempt(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, jdSingleWanbangAttemptKey{}, true)
}

func isJdSingleWanbangAttempt(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(jdSingleWanbangAttemptKey{}).(bool)
	return v
}

type jdWanbangNode struct {
	host            string
	failStreak      atomic.Int32
	cooldownUntilMs atomic.Int64
}

type jdWanbangGatewayPool struct {
	scheme   string
	nodes    []*jdWanbangNode
	rrCursor atomic.Uint64
	client   *http.Client
}

func newJdWanbangGatewayPool(hosts []string, scheme string, client *http.Client) *jdWanbangGatewayPool {
	if len(hosts) == 0 {
		hosts = defaultWanbangGatewayHosts
	}
	if strings.TrimSpace(scheme) == "" {
		scheme = wanbangDefaultScheme
	}
	if client == nil {
		tr := newJdHTTPTransport()
		tr.MaxIdleConns = 256
		tr.MaxIdleConnsPerHost = 32
		tr.ResponseHeaderTimeout = 25 * time.Second
		client = &http.Client{
			Timeout:   wanbangGatewayTimeout,
			Transport: tr,
		}
	}
	nodes := make([]*jdWanbangNode, 0, len(hosts))
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h != "" {
			nodes = append(nodes, &jdWanbangNode{host: h})
		}
	}
	if len(nodes) == 0 {
		for _, h := range defaultWanbangGatewayHosts {
			nodes = append(nodes, &jdWanbangNode{host: h})
		}
	}
	return &jdWanbangGatewayPool{
		scheme: scheme,
		nodes:  nodes,
		client: client,
	}
}

func (p *jdWanbangGatewayPool) pickNode(exclude map[string]bool) *jdWanbangNode {
	n := len(p.nodes)
	if n == 0 {
		return nil
	}
	start := int((p.rrCursor.Add(1) - 1) % uint64(n))
	nowMs := time.Now().UnixMilli()

	var earliestUnexcluded *jdWanbangNode
	earliestUnexcludedCD := int64(1<<62 - 1)
	var earliestAny *jdWanbangNode
	earliestAnyCD := int64(1<<62 - 1)

	for step := 0; step < n; step++ {
		node := p.nodes[(start+step)%n]
		cd := node.cooldownUntilMs.Load()
		if cd < earliestAnyCD {
			earliestAnyCD = cd
			earliestAny = node
		}
		if exclude != nil && exclude[node.host] {
			continue
		}
		if cd <= nowMs {
			return node
		}
		if cd < earliestUnexcludedCD {
			earliestUnexcludedCD = cd
			earliestUnexcluded = node
		}
	}
	if earliestUnexcluded != nil {
		return earliestUnexcluded
	}
	return earliestAny
}

func (p *jdWanbangGatewayPool) markNodeSuccess(node *jdWanbangNode) {
	if node == nil {
		return
	}
	node.failStreak.Store(0)
	node.cooldownUntilMs.Store(0)
}

func (p *jdWanbangGatewayPool) markNodeFailure(node *jdWanbangNode, isRateLimit bool) {
	if node == nil {
		return
	}
	streak := int(node.failStreak.Add(1))
	shift := streak - 1
	if shift > 5 {
		shift = 5
	}
	base := 1500 * time.Millisecond
	maxCD := 16 * time.Second
	if isRateLimit {
		base = 3000 * time.Millisecond
		maxCD = 30 * time.Second
	}
	cd := base * time.Duration(1<<shift)
	if cd > maxCD {
		cd = maxCD
	}
	node.cooldownUntilMs.Store(time.Now().UnixMilli() + cd.Milliseconds())
}

type jdWanbangFailure struct {
	errMsg    string
	status    int
	errCode   string
	retryable bool
	nodeOK    bool
}

var (
	wbJdDigitsPattern    = regexp.MustCompile(`^\d{7,20}$`)
	wbJdLinkPattern      = regexp.MustCompile(`(?i)https?://[^\s"'<>，。；）)\]]+`)
	wbJdPathIDPattern    = regexp.MustCompile(`(?i)^/(?:product/)?(\d{7,20})(?:\.html?)?/?$`)
	wbImgTagPattern      = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	wbImgAttrPattern     = regexp.MustCompile(`(?is)([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	wbRateLimitPattern   = regexp.MustCompile(`(?i)请求次数频繁|请勿使用盗版|操作过于频繁|请稍后再试|验证码|安全验证|风控拦截|(?:请求|访问).*(?:频率|次数).*(?:限|超|频繁)|rate.?limit|call.?limit`)
	wbQuotaPattern       = regexp.MustCompile(`(?i)余额|扣费|次数不足|配额`)
	wbAuthPattern        = regexp.MustCompile(`(?i)apikey|api key|secret|密钥|权限|不是正版用户`)
	wbNotFoundPattern    = regexp.MustCompile(`(?i)not.?found|不存在|下架|无效.*(?:id|商品)|invalid.*(?:id|item)`)
	wbSmallTrackerRegex  = regexp.MustCompile(`(?i)(?:i\.php|(?:space|spacer|1x1|blank)\.(?:gif|png)|taesite|tongji|picon/|imagetools/|service_ico|devfe/|s(?:48x48|54x54|30x30|20x20|60x60)_|error-new|jisushenhe|spiderfont)`)
	wbSmallDimRegex      = regexp.MustCompile(`(?i)(?:^|[/_!.-])s?(\d{1,4})x(\d{1,4})(?:[_.!/-]|$)`)
	wbOtherMediaRegex    = regexp.MustCompile(`(?i)\.(?:html?|mp4|mov|webm|m4v|avi|flv|m3u8|mpd|mp3|m4a|wav|ogg|pdf)(?:[!~]|$)`)
	wbImageExtOrCdnRegex = regexp.MustCompile(`(?i)(?:\.(?:jpe?g|png|webp|gif|bmp|dpg|avif|heic|tiff?)|360buyimg\.com|jfs/)`)
	wbIndexKeyPattern    = regexp.MustCompile(`^\d+(?::\d+)*$`)
	wbJfsResPattern      = regexp.MustCompile(`(?i)(jfs/[^?#!\s"']+)`)
)

func parseJdSkuOrURL(rawInput string) (itemID string, requestedSKU string, errMsg string) {
	raw := strings.TrimSpace(rawInput)
	if raw == "" {
		return "", "", "请输入有效的京东商品 ID 或商品详情链接"
	}
	if wbJdDigitsPattern.MatchString(raw) {
		return raw, raw, ""
	}
	candidate := raw
	if matches := wbJdLinkPattern.FindAllString(raw, -1); len(matches) > 1 {
		return "", "", "每次请传入一个商品链接"
	} else if len(matches) == 1 {
		candidate = matches[0]
	}
	candidate = strings.TrimRight(candidate, "，。；）)]")
	if !strings.Contains(strings.ToLower(candidate), "://") {
		candidate = "https://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", "请输入有效的京东商品 ID 或商品详情链接"
	}
	host := strings.ToLower(parsed.Hostname())
	if wbHostMatches(host, "3.cn") || wbHostMatches(host, "u.jd.com") || wbHostMatches(host, "tb.cn") {
		return "", "", "商品分享短链不包含可靠的商品 ID，请先在浏览器展开后复制完整详情链接"
	}
	if !wbHostMatches(host, "jd.com") && !wbHostMatches(host, "360buy.com") {
		return "", "", "未识别到有效的京东商品详情链接，请输入京东链接或 SKU 编号"
	}
	q := parsed.Query()
	for _, k := range []string{"skuId", "sku_id", "sku", "wareId", "itemId", "item_id"} {
		if v := strings.TrimSpace(q.Get(k)); wbJdDigitsPattern.MatchString(v) {
			itemID = v
			break
		}
	}
	if itemID == "" {
		if m := wbJdPathIDPattern.FindStringSubmatch(parsed.EscapedPath()); m != nil {
			itemID = m[1]
		}
	}
	if !wbJdDigitsPattern.MatchString(itemID) {
		return "", "", "链接中未找到商品 ID，请复制完整京东商品详情链接或直接输入 SKU 编号"
	}
	reqSKU := strings.TrimSpace(q.Get("skuId"))
	if reqSKU == "" {
		reqSKU = strings.TrimSpace(q.Get("sku_id"))
	}
	if !wbJdDigitsPattern.MatchString(reqSKU) {
		reqSKU = itemID
	}
	return itemID, reqSKU, ""
}

func wbHostMatches(host, root string) bool {
	return host == root || strings.HasSuffix(host, "."+root)
}

func (p *jdWanbangGatewayPool) buildURL(host, itemID, apiKey, apiSecret string, forceRefresh bool) string {
	values := url.Values{}
	values.Set("key", apiKey)
	values.Set("secret", apiSecret)
	values.Set("num_iid", itemID)
	if forceRefresh {
		values.Set("cache", "no")
	} else {
		values.Set("cache", "yes")
	}
	return fmt.Sprintf("%s://%s/jd/item_get_pro/?%s", p.scheme, host, values.Encode())
}

// CollectJdProduct 通过 5 个万邦网关轮询池执行京东商详采集；单商品模式自动跨节点指数退避容灾，批量队列模式下发单次请求交给外层指数退避调度。
func (p *jdWanbangGatewayPool) CollectJdProduct(
	ctx context.Context,
	skuOrURL string,
	apiKey string,
	apiSecret string,
	forceRefresh bool,
) (*model.JdSkuPoolItem, int, error) {
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(apiSecret) == "" {
		return nil, http.StatusBadRequest, errors.New("未配置万邦 (OneBound) 电商数据采集接口凭证，请先在服务接口配置中填写 API Key 和 Secret")
	}
	itemID, requestedSKU, parseErr := parseJdSkuOrURL(skuOrURL)
	if parseErr != "" {
		return nil, http.StatusBadRequest, errors.New(parseErr)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, http.StatusGatewayTimeout, errors.New("采集请求已超时，请稍后重试")
		}
		return nil, 499, errors.New("采集已取消")
	}

	singleShot := isJdSingleWanbangAttempt(ctx)
	maxTries := wanbangManualMaxAttempts
	if singleShot {
		maxTries = 1
	}

	triedHosts := make(map[string]bool, maxTries)
	var lastFailure jdWanbangFailure
	for tryIdx := 0; tryIdx < maxTries; tryIdx++ {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, http.StatusGatewayTimeout, errors.New("采集请求已超时，请稍后重试")
			}
			return nil, 499, errors.New("采集已取消")
		}
		node := p.pickNode(triedHosts)
		if node == nil {
			return nil, http.StatusBadGateway, errors.New("万邦网关节点池未就绪")
		}
		triedHosts[node.host] = true

		collected, failure := p.callSingleNode(ctx, node, itemID, requestedSKU, strings.TrimSpace(apiKey), strings.TrimSpace(apiSecret), forceRefresh)
		if collected != nil {
			return collected, http.StatusOK, nil
		}
		lastFailure = failure
		if !failure.retryable || tryIdx+1 >= maxTries {
			return nil, failure.status, errors.New(failure.errMsg)
		}

		backoff := 800 * time.Millisecond * time.Duration(1<<tryIdx)
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, http.StatusGatewayTimeout, errors.New("采集请求已超时，请稍后重试")
			}
			return nil, 499, errors.New("采集已取消")
		case <-time.After(backoff):
		}
	}
	return nil, lastFailure.status, errors.New(lastFailure.errMsg)
}

func (p *jdWanbangGatewayPool) callSingleNode(
	ctx context.Context,
	node *jdWanbangNode,
	itemID string,
	requestedSKU string,
	apiKey string,
	apiSecret string,
	forceRefresh bool,
) (*model.JdSkuPoolItem, jdWanbangFailure) {
	started := time.Now()
	reqCtx, cancel := context.WithTimeout(ctx, wanbangGatewayTimeout)
	defer cancel()

	rawURL := p.buildURL(node.host, itemID, apiKey, apiSecret, forceRefresh)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, jdWanbangFailure{errMsg: "构造万邦请求失败", status: http.StatusBadRequest}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")

	resp, doErr := p.client.Do(req)
	durMs := time.Since(started).Milliseconds()
	if doErr != nil {
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=504 code=ctx_timeout duration_ms=%d", node.host, itemID, durMs)
				return nil, jdWanbangFailure{errMsg: "万邦采集接口超时，请稍后重试", status: http.StatusGatewayTimeout, retryable: true}
			}
			log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=499 code=canceled duration_ms=%d", node.host, itemID, durMs)
			return nil, jdWanbangFailure{errMsg: "采集已取消", status: 499}
		}
		if errors.Is(doErr, context.DeadlineExceeded) || strings.Contains(strings.ToLower(doErr.Error()), "timeout") {
			p.markNodeFailure(node, false)
			log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=504 code=timeout duration_ms=%d", node.host, itemID, durMs)
			return nil, jdWanbangFailure{errMsg: "万邦采集接口超时，请稍后重试", status: http.StatusGatewayTimeout, retryable: true}
		}
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=conn_drop duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway, retryable: true}
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, wanbangMaxBodyBytes+1))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fail := classifyWanbangHTTPFailure(resp.StatusCode)
		if fail.status == http.StatusTooManyRequests {
			p.markNodeFailure(node, true)
		} else if fail.retryable {
			p.markNodeFailure(node, false)
		}
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=%d code=http_%d duration_ms=%d", node.host, itemID, fail.status, resp.StatusCode, durMs)
		return nil, fail
	}
	if readErr != nil {
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=read_err duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway, retryable: true}
	}
	if len(body) > wanbangMaxBodyBytes {
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=body_too_large duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "万邦采集接口响应超过 8 MiB 限制", status: http.StatusBadGateway}
	}
	if len(bytes.TrimSpace(body)) == 0 {
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=empty_body duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway, retryable: true}
	}

	var data map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if decErr := dec.Decode(&data); decErr != nil || data == nil {
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=non_json duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "万邦采集接口返回非 JSON 响应，请稍后重试", status: http.StatusBadGateway, retryable: true}
	}

	errCode := strings.TrimSpace(wbStringify(data["error_code"]))
	candidate, _ := data["item"].(map[string]any)
	if candidate == nil || (errCode != "" && errCode != "0000" && errCode != "0") || wbReportedError(data["error"]) || (candidate != nil && wbReportedError(candidate["error"])) {
		fail := classifyWanbangPayloadFailure(data)
		if fail.nodeOK {
			p.markNodeSuccess(node)
		} else if fail.status == http.StatusTooManyRequests {
			p.markNodeFailure(node, true)
		} else if fail.retryable {
			p.markNodeFailure(node, false)
		}
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=%d code=%s duration_ms=%d", node.host, itemID, fail.status, nonEmptyOr(fail.errCode, "payload_err"), durMs)
		return nil, fail
	}

	if retID := wbFirstText(candidate, "num_iid", "item_id", "itemId"); retID != "" && !wbMatchesRequestedProduct(candidate, itemID) {
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=id_mismatch duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "采集接口返回的商品编号与请求不符", status: http.StatusBadGateway, retryable: true}
	}

	title := strings.TrimSpace(wbStringify(candidate["title"]))
	if wbRateLimitPattern.MatchString(title) {
		p.markNodeFailure(node, true)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=429 code=title_ratelimit duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{
			errMsg:    "万邦采集接口请求频繁受限，请稍后重试",
			status:    http.StatusTooManyRequests,
			errCode:   "title_ratelimit",
			retryable: true,
		}
	}

	parsed := buildJdSkuPoolItemFromWanbang(candidate, itemID, requestedSKU, node.host)
	if !hasValidJdSkuImages(*parsed) {
		p.markNodeFailure(node, false)
		log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=502 code=no_images duration_ms=%d", node.host, itemID, durMs)
		return nil, jdWanbangFailure{errMsg: "万邦接口未返回有效的商品图片，请检查商品链接或稍后重试", status: http.StatusBadGateway, retryable: true}
	}

	p.markNodeSuccess(node)
	log.Printf("INFO jd.wanbang.collect host=%s sku=%s status=200 code=%s duration_ms=%d", node.host, itemID, nonEmptyOr(errCode, "0000"), durMs)
	return parsed, jdWanbangFailure{}
}

func nonEmptyOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func classifyWanbangHTTPFailure(status int) jdWanbangFailure {
	switch status {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return jdWanbangFailure{errMsg: "万邦采集接口 HTTP 请求超时，请稍后重试", status: http.StatusGatewayTimeout, retryable: true}
	case http.StatusTooManyRequests:
		return jdWanbangFailure{errMsg: "万邦采集接口请求频繁受限，请稍后重试", status: http.StatusTooManyRequests, retryable: true}
	case http.StatusUnauthorized, http.StatusForbidden:
		return jdWanbangFailure{errMsg: "万邦接口凭证或权限异常，请检查服务接口配置", status: http.StatusBadRequest}
	}
	if status < 500 && status != http.StatusRequestTimeout {
		return jdWanbangFailure{errMsg: "万邦接口地址或请求参数异常，请检查服务接口配置", status: http.StatusBadRequest}
	}
	return jdWanbangFailure{errMsg: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway, retryable: true}
}

func classifyWanbangPayloadFailure(data map[string]any) jdWanbangFailure {
	item, _ := data["item"].(map[string]any)
	code := strings.TrimSpace(wbStringify(data["error_code"]))
	var itemErr any
	if item != nil {
		itemErr = item["error"]
	}
	message := strings.Join(nonEmptyStrings(wbStringify(data["reason"]), wbStringify(data["error"]), wbStringify(itemErr)), "；")

	switch code {
	case "2000":
		return jdWanbangFailure{errMsg: "该商品未返回查询结果，请检查商品是否存在或已下架", status: http.StatusNotFound, errCode: code, nodeOK: true}
	case "4008", "4013":
		return jdWanbangFailure{errMsg: "万邦采集接口请求频繁受限，请稍后重试", status: http.StatusTooManyRequests, errCode: code, retryable: true}
	case "4016":
		return jdWanbangFailure{errMsg: "万邦接口余额或调用配额不足，请检查服务接口配置", status: http.StatusPaymentRequired, errCode: code}
	case "4003", "4004", "4005", "4007", "4012", "4014", "4015":
		return jdWanbangFailure{errMsg: "万邦接口凭证、参数或权限异常，请检查服务接口配置", status: http.StatusBadRequest, errCode: code}
	case "4006", "4010":
		return jdWanbangFailure{errMsg: "万邦接口未开通或已停用，请检查服务接口配置", status: http.StatusServiceUnavailable, errCode: code}
	case "4009":
		return jdWanbangFailure{errMsg: "万邦接口维护中，请稍后重试", status: http.StatusServiceUnavailable, errCode: code, retryable: true}
	case "4017":
		return jdWanbangFailure{errMsg: "万邦采集接口超时，请稍后重试", status: http.StatusGatewayTimeout, errCode: code, retryable: true}
	case "4000", "4001", "4002", "5000":
		return jdWanbangFailure{errMsg: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway, errCode: code, retryable: true}
	}

	if wbRateLimitPattern.MatchString(message) {
		return jdWanbangFailure{errMsg: "万邦采集接口请求频繁受限，请稍后重试", status: http.StatusTooManyRequests, errCode: code, retryable: true}
	}
	if wbQuotaPattern.MatchString(message) {
		return jdWanbangFailure{errMsg: "万邦接口余额或调用配额不足，请检查服务接口配置", status: http.StatusPaymentRequired, errCode: code}
	}
	if wbAuthPattern.MatchString(message) {
		return jdWanbangFailure{errMsg: "万邦接口凭证、参数或权限异常，请检查服务接口配置", status: http.StatusBadRequest, errCode: code}
	}
	if wbNotFoundPattern.MatchString(message) {
		return jdWanbangFailure{errMsg: "该商品未返回查询结果，请检查商品是否存在或已下架", status: http.StatusNotFound, errCode: code, nodeOK: true}
	}
	return jdWanbangFailure{errMsg: "万邦接口未返回有效的商品图片，请检查商品链接或稍后重试", status: http.StatusBadGateway, errCode: code, retryable: true}
}

func wbReportedError(v any) bool {
	switch strings.ToLower(strings.TrimSpace(wbStringify(v))) {
	case "", "ok", "success":
		return false
	default:
		return true
	}
}

func wbStringify(v any) string {
	switch typed := v.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case nil:
		return ""
	default:
		b, _ := json.Marshal(typed)
		return strings.Trim(string(b), `"`)
	}
}

func nonEmptyStrings(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, s := range vals {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func wbFirstText(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if t := strings.TrimSpace(wbStringify(m[k])); t != "" && t != "null" {
			return t
		}
	}
	return ""
}

func wbMatchesRequestedProduct(item map[string]any, itemID string) bool {
	if wbFirstText(item, "num_iid", "item_id", "itemId") == itemID {
		return true
	}
	for _, row := range wbVariantRows(item["skus"], "sku", "skus", "items", "list") {
		if wbFirstText(row, "sku_id", "skuId", "skuid") == itemID {
			return true
		}
	}
	return false
}

func buildJdSkuPoolItemFromWanbang(item map[string]any, itemID, requestedSKU, host string) *model.JdSkuPoolItem {
	title := strings.TrimSpace(wbStringify(item["title"]))
	if title == "" {
		title = "精选商品 (SKU: " + itemID + ")"
	}
	price := wbProductPrice(item)
	category := wbFirstText(item, "cat_name", "category_name", "rootCatId")
	brand := wbFirstText(item, "brand", "nick")
	shopName := wbShopName(item)
	props := wbProductProps(brand, category, item)
	skuSpecs := wbSkuSpecs(item)

	if specs, ok := skuSpecs[requestedSKU]; ok {
		for k, v := range specs {
			if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
				if _, exists := props[k]; !exists {
					props[k] = v
				}
			}
		}
	}

	rawMain := append(wbExtractImageURLs(item["pic_url"], false), wbExtractImageURLs(item["item_imgs"], false)...)
	rawSkus, rawUnscopedMain, rawSiblingExcludes := wbExtractVariantScopedSkuImages(item, requestedSKU, props)
	// 未绑定精确变体键的 prop_imgs / 兜底 skus 候选图只能进 MainImages（红标待审），绝不能冒充绿标 SkuImages
	rawMain = append(rawMain, rawUnscopedMain...)
	rawDetails := append(wbExtractImageURLs(item["desc_img"], true), wbExtractImageURLs(item["desc"], true)...)

	siblingNorm := store.NormalizeJdImageList(rawSiblingExcludes, store.NormalizeJdImage800)
	siblingKeys := make(map[string]bool, len(siblingNorm))
	for _, u := range siblingNorm {
		siblingKeys[wbImageDedupKey(u)] = true
	}

	skuNorm := store.NormalizeJdImageList(rawSkus, store.NormalizeJdImage800)
	skuKeySet := make(map[string]bool, len(skuNorm))
	for _, u := range skuNorm {
		skuKeySet[wbImageDedupKey(u)] = true
	}

	mainRawNorm := store.NormalizeJdImageList(rawMain, store.NormalizeJdImage800)
	mainImgs := make([]string, 0, len(mainRawNorm))
	seenRes := make(map[string]bool, len(mainRawNorm))
	for _, u := range mainRawNorm {
		k := wbImageDedupKey(u)
		// 若该主图被明确绑定为其他兄弟颜色/规格的变体图且不属于当前 SKU，直接从主图剔除
		if siblingKeys[k] && !skuKeySet[k] {
			continue
		}
		if seenRes[k] {
			continue
		}
		seenRes[k] = true
		mainImgs = append(mainImgs, u)
	}

	skuImgs := make([]string, 0, len(skuNorm))
	for _, u := range skuNorm {
		k := wbImageDedupKey(u)
		if seenRes[k] {
			continue
		}
		seenRes[k] = true
		skuImgs = append(skuImgs, u)
	}

	detailNorm := store.NormalizeJdImageList(rawDetails, store.NormalizeJdDetailImage)
	detailImgs := make([]string, 0, len(detailNorm))
	for _, u := range detailNorm {
		k := wbImageDedupKey(u)
		if seenRes[k] {
			continue
		}
		seenRes[k] = true
		detailImgs = append(detailImgs, u)
	}

	if len(skuImgs) == 0 && len(skuNorm) > 0 && len(mainImgs) > 1 {
		targetKey := wbImageDedupKey(skuNorm[0])
		for idx, u := range mainImgs {
			if idx > 0 && wbImageDedupKey(u) == targetKey {
				reordered := make([]string, 0, len(mainImgs))
				reordered = append(reordered, u)
				reordered = append(reordered, mainImgs[:idx]...)
				reordered = append(reordered, mainImgs[idx+1:]...)
				mainImgs = reordered
				break
			}
		}
	}

	cover := ""
	if len(skuImgs) > 0 {
		cover = skuImgs[0]
	} else if len(mainImgs) > 0 {
		cover = mainImgs[0]
	} else if len(detailImgs) > 0 {
		cover = detailImgs[0]
	}

	return &model.JdSkuPoolItem{
		CollectedTitle:     title,
		CoverURL:           cover,
		Price:              price,
		Brand:              brand,
		ShopName:           shopName,
		MainImages:         mainImgs,
		SkuImages:          skuImgs,
		DetailImages:       detailImgs,
		Props:              props,
		SkuSpecs:           skuSpecs,
		SiblingExcludeURLs: siblingNorm,
		CollectStatus:      "success",
		CollectSource:      fmt.Sprintf("万邦 OneBound 轮询专线 (%s · jd.item_get_pro)", host),
		CollectedAt:        time.Now().UnixMilli(),
	}
}

func wbImageDedupKey(rawURL string) string {
	if m := wbJfsResPattern.FindStringSubmatch(strings.ToLower(rawURL)); len(m) >= 2 {
		return "jfs:" + m[1]
	}
	return strings.ToLower(strings.TrimSpace(rawURL))
}

func wbProductPrice(item map[string]any) float64 {
	for _, k := range []string{"price", "orginal_price", "promotion_price"} {
		t := strings.TrimSpace(wbStringify(item[k]))
		if t == "" {
			continue
		}
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			return v
		}
	}
	return 0
}

func wbShopName(item map[string]any) string {
	shopName := wbFirstText(item, "shop_name", "shop_title", "shopName")
	for _, field := range []string{"shop", "shop_info", "seller_info"} {
		if shopName != "" {
			return shopName
		}
		if m, ok := item[field].(map[string]any); ok {
			shopName = wbFirstText(m, "shop_name", "shop_title", "shopName", "title", "nick")
		}
	}
	if shopName == "" {
		shopName = wbFirstText(item, "nick")
	}
	return shopName
}

func wbProductProps(brand, category string, item map[string]any) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(brand) != "" {
		out["品牌"] = strings.TrimSpace(brand)
	}
	if strings.TrimSpace(category) != "" && category != "全品类" {
		out["商品分类"] = strings.TrimSpace(category)
	}
	if weight, ok := item["item_weight"].(string); ok && strings.TrimSpace(weight) != "" {
		out["商品毛重"] = strings.TrimSpace(weight)
	}
	switch props := item["props"].(type) {
	case []any:
		for _, v := range props {
			obj, _ := v.(map[string]any)
			k := strings.TrimSpace(wbFirstText(obj, "name", "key", "prop_name"))
			val := strings.TrimSpace(wbFirstText(obj, "value", "val", "prop_value"))
			if k != "" && val != "" {
				out[k] = val
			}
		}
	case map[string]any:
		for k, v := range props {
			if txt, ok := v.(string); ok && strings.TrimSpace(txt) != "" {
				out[strings.TrimSpace(k)] = strings.TrimSpace(txt)
			}
		}
	}
	return out
}

func wbExtractImageURLs(source any, allowHTML bool) []string {
	result := []string{}
	var walk func(any)
	walk = func(cur any) {
		switch val := cur.(type) {
		case string:
			txt := strings.TrimSpace(val)
			if txt == "" {
				return
			}
			if strings.HasPrefix(txt, "[") || strings.HasPrefix(txt, "{") || strings.HasPrefix(txt, `"`) {
				var nested any
				if json.Unmarshal([]byte(txt), &nested) == nil {
					walk(nested)
					return
				}
			}
			if strings.Contains(txt, "<") || strings.Contains(strings.ToLower(txt), "&lt;") {
				if allowHTML {
					result = append(result, wbExtractHTMLImgURLs(txt)...)
				}
				return
			}
			if wbIsCandidateImgURL(txt) {
				result = append(result, txt)
			}
		case []string:
			for _, item := range val {
				walk(item)
			}
		case []any:
			for _, item := range val {
				walk(item)
			}
		case map[string]any:
			keys := make([]string, 0, len(val))
			for k := range val {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				switch strings.ToLower(k) {
				case "url", "pic", "pic_url", "picurl", "image", "image_url", "imageurl", "img", "img_url", "src", "original", "original_url", "item_img", "item_imgs", "prop_img", "prop_imgs", "props_img", "sku", "skus", "sku_img", "sku_image", "sku_image_url", "desc_img", "desc", "images", "imgs", "list", "items":
					walk(val[k])
				default:
					if wbIndexKeyPattern.MatchString(k) {
						walk(val[k])
					}
				}
			}
		}
	}
	walk(source)
	return result
}

func wbIsCandidateImgURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "jfs/") && !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	if wbOtherMediaRegex.MatchString(s) || wbSmallTrackerRegex.MatchString(s) {
		return false
	}
	if strings.Contains(lower, "o0b.cn") || strings.Contains(lower, "item.jd.com") {
		return false
	}
	if m := wbSmallDimRegex.FindStringSubmatch(s); len(m) == 3 {
		w, _ := strconv.Atoi(m[1])
		h, _ := strconv.Atoi(m[2])
		if (w > 0 && w < 200) || (h > 0 && h < 200) {
			return false
		}
	}
	return wbImageExtOrCdnRegex.MatchString(s)
}

func wbExtractHTMLImgURLs(rawHTML string) []string {
	if !strings.Contains(rawHTML, "<") {
		rawHTML = html.UnescapeString(rawHTML)
	}
	tags := wbImgTagPattern.FindAllString(rawHTML, -1)
	if len(tags) == 0 {
		return nil
	}
	out := make([]string, 0, len(tags))
	attrOrder := []string{"data-lazyload", "data-original", "data-actualsrc", "data-lazy-src", "data-src", "src"}
	for _, tag := range tags {
		attrs := map[string]string{}
		for _, m := range wbImgAttrPattern.FindAllStringSubmatch(tag, -1) {
			key := strings.ToLower(strings.TrimSpace(m[1]))
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			attrs[key] = strings.TrimSpace(html.UnescapeString(val))
		}
		for _, k := range attrOrder {
			if candidate := attrs[k]; wbIsCandidateImgURL(candidate) {
				out = append(out, candidate)
				break
			}
		}
	}
	return out
}

func wbVariantRows(value any, containers ...string) []map[string]any {
	decoded := wbDecodedVariantValue(value)
	switch source := decoded.(type) {
	case []any:
		res := make([]map[string]any, 0, len(source))
		for _, row := range source {
			res = append(res, wbVariantRows(row, containers...)...)
		}
		return res
	case map[string]any:
		for _, k := range containers {
			if nested, ok := source[k]; ok {
				return wbVariantRows(nested, containers...)
			}
		}
		if wbFirstText(source, "sku_id", "skuId", "skuid", "properties", "properties_name") != "" {
			return []map[string]any{source}
		}
		keys := make([]string, 0, len(source))
		for k := range source {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		res := []map[string]any{}
		for _, k := range keys {
			if wbIndexKeyPattern.MatchString(k) {
				res = append(res, wbVariantRows(source[k], containers...)...)
			}
		}
		return res
	}
	return nil
}

func wbDecodedVariantValue(v any) any {
	if s, ok := v.(string); ok {
		t := strings.TrimSpace(s)
		if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			var parsed any
			if json.Unmarshal([]byte(t), &parsed) == nil {
				return parsed
			}
		}
	}
	return v
}

func wbSkuSpecs(item map[string]any) map[string]map[string]string {
	names := map[string]string{}
	values := map[string]string{}

	if entries, ok := wbDecodedVariantValue(item["props_list"]).(map[string]any); ok {
		for k, v := range entries {
			if !wbIndexKeyPattern.MatchString(k) {
				continue
			}
			if txt, ok := v.(string); ok {
				if name, val, ok := strings.Cut(txt, ":"); ok {
					names[k] = strings.TrimSpace(name)
					values[k] = strings.TrimSpace(val)
				}
			}
		}
	}

	rows := wbVariantRows(item["skus"], "sku", "skus", "items", "list")
	for _, src := range append([]map[string]any{item}, rows...) {
		propName := wbFirstText(src, "properties_name", "props_name")
		for _, tok := range strings.Split(propName, ";") {
			parts := strings.SplitN(strings.TrimSpace(tok), ":", 4)
			if len(parts) != 4 {
				continue
			}
			k := parts[0] + ":" + parts[1]
			if !wbIndexKeyPattern.MatchString(k) {
				continue
			}
			names[k] = strings.TrimSpace(parts[2])
			values[k] = strings.TrimSpace(parts[3])
		}
	}

	out := map[string]map[string]string{}
	for _, row := range rows {
		skuID := wbFirstText(row, "sku_id", "skuId", "skuid")
		if skuID == "" {
			continue
		}
		specs := map[string]string{}
		for _, field := range []string{"properties", "props", "properties_name", "props_name"} {
			strVal, ok := row[field].(string)
			if !ok {
				continue
			}
			for _, tok := range strings.Split(strVal, ";") {
				parts := strings.Split(strings.TrimSpace(tok), ":")
				if len(parts) < 2 {
					continue
				}
				k := parts[0] + ":" + parts[1]
				if name, val := names[k], values[k]; name != "" && val != "" {
					specs[name] = val
				}
			}
		}
		if color := wbFirstText(row, "color_name", "color"); color != "" && specs["颜色"] == "" {
			specs["颜色"] = color
		}
		if size := wbFirstText(row, "size_name", "size"); size != "" && specs["尺码"] == "" {
			specs["尺码"] = size
		}
		if len(specs) > 0 {
			out[skuID] = specs
		}
	}
	return out
}

func wbExtractPropKeys(raw string) []string {
	var keys []string
	for _, tok := range strings.Split(raw, ";") {
		parts := strings.Split(strings.TrimSpace(tok), ":")
		if len(parts) < 2 {
			continue
		}
		k := strings.TrimSpace(parts[0]) + ":" + strings.TrimSpace(parts[1])
		if wbIndexKeyPattern.MatchString(k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// wbExtractVariantScopedSkuImages 根据当前请求的 requestedSKU 精准剥离专属 SKU 规格图、未绑定变体候选图与兄弟变体图，避免异色串图混入绿标 SkuImages。
func wbExtractVariantScopedSkuImages(item map[string]any, requestedSKU string, props map[string]string) (matchedSkuImgs []string, unscopedMainImgs []string, siblingExcludeImgs []string) {
	rows := wbVariantRows(item["skus"], "sku", "skus", "items", "list")
	targetPropSet := make(map[string]bool)
	var otherRowImgs []string
	hasTargetRow := false

	for _, row := range rows {
		rowSKU := wbFirstText(row, "sku_id", "skuId", "skuid")
		rowImgs := wbExtractImageURLs(row, false)
		if requestedSKU != "" && rowSKU == requestedSKU {
			hasTargetRow = true
			matchedSkuImgs = append(matchedSkuImgs, rowImgs...)
			for _, field := range []string{"properties", "props", "properties_name", "props_name"} {
				if s, ok := row[field].(string); ok {
					for _, k := range wbExtractPropKeys(s) {
						targetPropSet[k] = true
					}
				}
			}
		} else if len(rowImgs) > 0 {
			if requestedSKU != "" && rowSKU != "" {
				otherRowImgs = append(otherRowImgs, rowImgs...)
			} else {
				unscopedMainImgs = append(unscopedMainImgs, rowImgs...)
			}
		}
	}

	// 若 skus 行未含属性键，尝试按颜色属性值从 props_list 反查
	if len(targetPropSet) == 0 && props != nil {
		targetColor := strings.TrimSpace(props["颜色"])
		if targetColor != "" {
			if entries, ok := wbDecodedVariantValue(item["props_list"]).(map[string]any); ok {
				for k, v := range entries {
					if !wbIndexKeyPattern.MatchString(k) {
						continue
					}
					if txt, ok := v.(string); ok {
						if _, val, cutOK := strings.Cut(txt, ":"); cutOK && strings.TrimSpace(val) == targetColor {
							targetPropSet[k] = true
						}
					}
				}
			}
		}
	}

	var propMatchedImgs []string
	var propSiblingImgs []string
	sawKeyedPropImgs := false

	var inspectPropImgNode func(any)
	inspectPropImgNode = func(node any) {
		switch v := wbDecodedVariantValue(node).(type) {
		case []any:
			for _, elem := range v {
				inspectPropImgNode(elem)
			}
		case map[string]any:
			if propStr := wbFirstText(v, "properties", "props", "prop"); propStr != "" {
				keys := wbExtractPropKeys(propStr)
				urls := wbExtractImageURLs(v, false)
				if len(keys) > 0 && len(urls) > 0 {
					sawKeyedPropImgs = true
					allMatched := len(targetPropSet) > 0
					for _, k := range keys {
						if !targetPropSet[k] {
							allMatched = false
							break
						}
					}
					if allMatched {
						propMatchedImgs = append(propMatchedImgs, urls...)
					} else if len(targetPropSet) > 0 {
						propSiblingImgs = append(propSiblingImgs, urls...)
					}
					return
				}
			}
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if wbIndexKeyPattern.MatchString(k) && strings.Contains(k, ":") {
					urls := wbExtractImageURLs(v[k], false)
					if len(urls) > 0 {
						sawKeyedPropImgs = true
						if targetPropSet[k] {
							propMatchedImgs = append(propMatchedImgs, urls...)
						} else if len(targetPropSet) > 0 {
							propSiblingImgs = append(propSiblingImgs, urls...)
						}
					}
				} else {
					inspectPropImgNode(v[k])
				}
			}
		}
	}

	for _, field := range []string{"prop_imgs", "props_img"} {
		if raw := item[field]; raw != nil {
			inspectPropImgNode(raw)
		}
	}

	if sawKeyedPropImgs && len(targetPropSet) > 0 {
		matchedSkuImgs = append(matchedSkuImgs, propMatchedImgs...)
		siblingExcludeImgs = append(siblingExcludeImgs, propSiblingImgs...)
	} else {
		// 无法精确绑定到当前变体属性键时，prop_imgs / props_img 及兜底 skus 候选图绝不写入绿标 matchedSkuImgs，统一转入红标 MainImages 候选池待审
		for _, field := range []string{"prop_imgs", "props_img"} {
			unscopedMainImgs = append(unscopedMainImgs, wbExtractImageURLs(item[field], false)...)
		}
		if !hasTargetRow {
			unscopedMainImgs = append(unscopedMainImgs, wbExtractImageURLs(item["skus"], false)...)
		}
	}

	matchedKeySet := make(map[string]bool, len(matchedSkuImgs))
	for _, u := range matchedSkuImgs {
		matchedKeySet[wbImageDedupKey(u)] = true
	}
	for _, u := range otherRowImgs {
		if !matchedKeySet[wbImageDedupKey(u)] {
			siblingExcludeImgs = append(siblingExcludeImgs, u)
		}
	}

	return matchedSkuImgs, unscopedMainImgs, siblingExcludeImgs
}
