package collection

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/catalog/domain"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
)

type Result struct {
	Status int
	Body   any
}

type productInput struct {
	platform, itemID string
	requestedSKUID   string
	forceRefresh     bool
}

func (i productInput) ref() domain.ProductRef {
	return domain.ProductRef{Platform: i.platform, ItemID: i.itemID}
}

func RequestCredentials(cfg config.Config, headers http.Header, allowEnv bool) (key, secret string) {
	key = strings.TrimSpace(headers.Get("x-wanbang-key"))
	secret = strings.TrimSpace(headers.Get("x-wanbang-secret"))
	if allowEnv {
		if key == "" {
			key = strings.TrimSpace(cfg.Environment("WANBANG_API_KEY"))
		}
		if secret == "" {
			secret = strings.TrimSpace(cfg.Environment("WANBANG_API_SECRET"))
		}
	}
	return key, secret
}

func Product(ctx context.Context, store Store, workspace string, body map[string]any, apiKey, apiSecret string, client *http.Client) Result {
	input, message := resolveProductInput(body)
	if message != "" {
		return failureResult(http.StatusBadRequest, message)
	}
	if err := ctx.Err(); err != nil {
		return collectionContextResult(ctx)
	}
	key, unlock, err := store.Lock(ctx, input.ref())
	defer unlock()
	if err != nil {
		return collectionContextResult(ctx)
	}
	if !input.forceRefresh {
		if result, ok := reuseProduct(ctx, store, workspace, input, key); ok {
			return result
		}
	}
	if err := ctx.Err(); err != nil {
		return collectionContextResult(ctx)
	}
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(apiSecret) == "" {
		return Result{Status: http.StatusBadRequest, Body: missingCredential{false, "未配置万邦 (OneBound) 电商数据采集接口凭证。请在「设置 -> 服务接口配置」中填入您的万邦 API Key 和 Secret 后再使用。", "wanbang"}}
	}
	if client == nil {
		client = network.SafeClient()
	}
	found, failure := fetchProduct(ctx, client, input, apiKey, apiSecret)
	if failure.Status != 0 {
		return failure
	}
	return persistProduct(ctx, store, workspace, key, input, found)
}

type upstreamProduct struct {
	item                map[string]any
	main, details, skus []string
	source              string
}

func fetchProduct(ctx context.Context, client *http.Client, input productInput, apiKey, apiSecret string) (upstreamProduct, Result) {
	apis := []string{"item_get_pro", "item_get"}
	if input.platform == "jd" {
		apis = []string{"item_get_pro"}
	}
	last := collectionFailure{error: "万邦接口未返回有效商品数据", status: http.StatusBadGateway}
	for _, apiName := range apis {
		if err := ctx.Err(); err != nil {
			return upstreamProduct{}, collectionContextResult(ctx)
		}
		data, err := fetchWanbang(ctx, client, buildWanbangURL(input, apiName, apiKey, apiSecret))
		if err != nil {
			if ctx.Err() != nil {
				return upstreamProduct{}, collectionContextResult(ctx)
			}
			var bodyErr wanbangBodyError
			if errors.As(err, &bodyErr) {
				last = wanbangBodyFailure(bodyErr)
				break
			}
			var statusErr wanbangStatusError
			if errors.As(err, &statusErr) {
				last = httpFailure(statusErr.status)
				if last.stop {
					break
				}
				continue
			}
			if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "timeout") {
				last = collectionFailure{error: "万邦采集接口超时，请稍后重试", status: http.StatusGatewayTimeout}
				continue
			}
			last = collectionFailure{error: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway}
			continue
		}
		candidate, _ := data["item"].(map[string]any)
		code := stringify(data["error_code"])
		if candidate == nil || (code != "" && code != "0000" && code != "0") || wanbangReportedError(data["error"]) || wanbangReportedError(candidate["error"]) {
			last = wanbangFailure(data)
			if last.stop {
				break
			}
			continue
		}
		if id := firstText(candidate, "num_iid", "item_id", "itemId"); id != "" && !matchesRequestedProduct(candidate, input) {
			return upstreamProduct{}, failureResult(http.StatusBadGateway, "采集接口返回的商品编号与请求不符")
		}
		if titleFailure, failed := productTitleFailure(stringify(candidate["title"])); failed {
			last = titleFailure
			break
		}
		candidateMain, candidateSkus, candidateDetails := extractProductImages(candidate)
		if len(candidateMain) == 0 && len(candidateDetails) == 0 && len(candidateSkus) == 0 {
			last = wanbangFailure(data)
			continue
		}
		source := "万邦 OneBound 官方专线 (" + input.platform + "." + apiName + ")"
		return upstreamProduct{candidate, candidateMain, candidateDetails, candidateSkus, source}, Result{}
	}
	return upstreamProduct{}, Result{Status: last.status, Body: failureBody(last)}
}

// A JD request may identify an individual
// SKU while the response names the parent product and lists its variants.
func matchesRequestedProduct(item map[string]any, input productInput) bool {
	id := firstText(item, "num_iid", "item_id", "itemId")
	if id == input.itemID {
		return true
	}
	if input.platform == "jd" {
		for _, sku := range variantRows(item["skus"], "sku", "skus", "items", "list") {
			if firstText(sku, "sku_id", "skuId", "skuid") == input.itemID {
				return true
			}
		}
	}
	return false
}

func persistProduct(ctx context.Context, store Store, workspace, key string, input productInput, found upstreamProduct) Result {
	item := found.item
	main, details, skus := found.main, found.details, found.skus
	title := stringify(item["title"])
	if title == "" {
		title = "精选商品 (SKU: " + input.itemID + ")"
	}
	price := productPrice(item)
	category := firstText(item, "cat_name", "category_name", "rootCatId")
	if category == "" {
		category = "全品类"
	}
	brand := firstText(item, "brand", "nick")
	shopName := firstText(item, "shop_name", "shop_title", "shopName")
	for _, field := range []string{"shop", "shop_info", "seller_info"} {
		if shopName != "" {
			break
		}
		if shop, ok := item[field].(map[string]any); ok {
			shopName = firstText(shop, "shop_name", "shop_title", "shopName", "title", "nick")
		}
	}
	if shopName == "" {
		shopName = firstText(item, "nick")
	}
	props := productProps(title, brand, category, item)
	combined := uniqueStrings(append(append(append([]string{}, main...), skus...), details...))
	picURL := ""
	if len(main) > 0 {
		picURL = main[0]
	} else if len(combined) > 0 {
		picURL = combined[0]
	}
	variants := extractProductVariants(item, input, combined)
	specsBySKU := skuSpecs(item)
	detail, err := json.Marshal(imagePayload{main, details, skus, props, price, brand, category, variants, shopName, specsBySKU})
	if err != nil {
		return failureResult(http.StatusInternalServerError, "采集遇到未知异常")
	}
	collected := domain.ProductDetail{Title: title, Cover: picURL, Detail: string(detail)}
	if matchesRequestedProduct(item, input) {
		collected.UpstreamItemID = firstText(item, "num_iid", "item_id", "itemId")
		if collected.UpstreamItemID != input.itemID {
			collected.MatchedUpstreamSKU = input.itemID
		}
		if err := store.SaveShared(ctx, key, collected); err != nil {
			return failureResult(http.StatusInternalServerError, "暂时无法保存商品采集缓存，请稍后重试")
		}
	}
	id, createdAt, err := store.Save(ctx, workspace, input.ref(), collected)
	if err != nil {
		if ctx.Err() != nil {
			return collectionContextResult(ctx)
		}
		return failureResult(http.StatusInternalServerError, "采集遇到未知异常")
	}
	return Result{Status: http.StatusOK, Body: freshProduct(id, input, title, price, category, brand, picURL, combined, main, details, skus, props, createdAt, found.source, variants, shopName, specsBySKU)}
}

func buildWanbangURL(input productInput, apiName, apiKey, apiSecret string) string {
	values := url.Values{}
	values.Set("key", apiKey)
	values.Set("secret", apiSecret)
	values.Set("num_iid", input.itemID)
	values.Set("cache", "yes")
	if input.forceRefresh {
		values.Set("cache", "no")
	}
	if input.platform == "jd" && apiName == "item_get" {
		values.Set("domain_type", "jd")
	} else if input.platform == "taobao" || input.platform == "1688" {
		values.Set("is_promotion", "1")
	}
	return "https://api-gw.onebound.cn/" + input.platform + "/" + apiName + "/?" + values.Encode()
}

func httpFailure(status int) collectionFailure {
	switch status {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return collectionFailure{error: "万邦采集接口 HTTP 请求超时，请稍后重试", status: http.StatusGatewayTimeout, upstream: status}
	case http.StatusTooManyRequests:
		return collectionFailure{error: "万邦采集接口请求受限，请稍后重试", status: status, stop: true}
	case http.StatusUnauthorized, http.StatusForbidden:
		return collectionFailure{error: "万邦接口凭证或权限异常，请检查服务接口配置", status: http.StatusBadRequest, upstream: status, stop: true}
	}
	if status < 500 && status != http.StatusRequestTimeout {
		return collectionFailure{error: "万邦接口地址或请求参数异常，请检查服务接口配置", status: http.StatusBadRequest, upstream: status, stop: true}
	}
	return collectionFailure{error: "连接万邦采集接口失败，请稍后重试", status: http.StatusBadGateway}
}

func productPrice(item map[string]any) float64 {
	for _, key := range []string{"price", "orginal_price", "promotion_price"} {
		text := stringify(item[key])
		if text == "" {
			continue
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err == nil {
			return parsed
		}
	}
	return 0
}

func firstText(item map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := strings.TrimSpace(stringify(item[key])); text != "" && text != "null" {
			return text
		}
	}
	return ""
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := []string{}
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

type missingCredential struct {
	Success       bool   `json:"success"`
	Error         string `json:"error"`
	MissingConfig string `json:"missingConfig"`
}

type imagePayload struct {
	Main            []string                     `json:"main"`
	Details         []string                     `json:"details"`
	Skus            []string                     `json:"skus"`
	Props           map[string]string            `json:"props"`
	Price           float64                      `json:"price"`
	Brand           string                       `json:"brand"`
	Category        string                       `json:"category"`
	VariantMetadata *productVariantMetadata      `json:"variantMetadata,omitempty"`
	ShopName        string                       `json:"shopName,omitempty"`
	SKUSpecs        map[string]map[string]string `json:"skuSpecs,omitempty"`
}

type failurePayload struct {
	Success      bool   `json:"success"`
	Error        string `json:"error"`
	Status       int    `json:"status,omitempty"`
	UpstreamCode any    `json:"upstreamCode,omitempty"`
	Retryable    *bool  `json:"retryable,omitempty"`
}

func failureResult(status int, message string) Result {
	return Result{Status: status, Body: struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}{false, message}}
}

func failureBody(failure collectionFailure) failurePayload {
	body := failurePayload{Success: false, Error: failure.error, Status: failure.status, UpstreamCode: failure.upstream}
	if failure.includeRetryable {
		body.Retryable = failure.retryable
	}
	return body
}

func requestedSpecSKU(input productInput) string {
	if input.requestedSKUID == "" && input.platform == "jd" {
		return input.itemID
	}
	return input.requestedSKUID
}

func freshProduct(id string, input productInput, title string, price float64, category, brand, picURL string, combined, main, details, skus []string, props map[string]string, createdAt, apiUsed string, variants *productVariantMetadata, shopName string, specsBySKU map[string]map[string]string) any {
	return struct {
		Success bool   `json:"success"`
		Product any    `json:"product"`
		Images  any    `json:"images"`
		APIUsed string `json:"apiUsed"`
	}{
		true,
		struct {
			ID              string                  `json:"id"`
			Platform        string                  `json:"platform"`
			ItemID          string                  `json:"itemId"`
			NumIID          string                  `json:"num_iid"`
			SKUID           string                  `json:"skuId"`
			Title           string                  `json:"title"`
			Price           float64                 `json:"price"`
			Category        string                  `json:"category"`
			Brand           string                  `json:"brand"`
			PicURL          string                  `json:"picUrl"`
			CoverImage      string                  `json:"coverImage"`
			Images          []string                `json:"images"`
			MainImages      []string                `json:"mainImages"`
			DetailImages    []string                `json:"detailImages"`
			DescImages      []string                `json:"descImages"`
			SKUImages       []string                `json:"skuImages"`
			Props           map[string]string       `json:"props"`
			CreatedAt       string                  `json:"createdAt"`
			VariantMetadata *productVariantMetadata `json:"variantMetadata,omitempty"`
			ShopName        string                  `json:"shopName,omitempty"`
			CurrentSpecs    map[string]string       `json:"currentSpecs,omitempty"`
		}{id, input.platform, input.itemID, input.itemID, input.itemID, title, price, category, brand, picURL, picURL, combined, main, details, details, skus, props, createdAt, variants, shopName, specsBySKU[requestedSpecSKU(input)]},
		imagePayload{main, details, skus, props, price, brand, category, variants, shopName, nil},
		apiUsed,
	}
}

func numberValue(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	default:
		return 0
	}
}

func textOr(value any, fallback string) string {
	text, _ := value.(string)
	if strings.TrimSpace(text) == "" {
		return fallback
	}
	return text
}

func stringMap(value any) map[string]string {
	result := map[string]string{}
	object, ok := value.(map[string]any)
	if !ok {
		return result
	}
	for key, item := range object {
		if text, ok := item.(string); ok {
			result[key] = text
		}
	}
	return result
}

func productProps(title, brand, category string, item map[string]any) map[string]string {
	result := map[string]string{}
	if strings.TrimSpace(brand) != "" {
		result["品牌"] = strings.TrimSpace(brand)
	}
	if strings.TrimSpace(category) != "" && category != "全品类" {
		result["商品分类"] = strings.TrimSpace(category)
	}
	if weight, ok := item["item_weight"].(string); ok && strings.TrimSpace(weight) != "" {
		result["商品毛重"] = strings.TrimSpace(weight)
	}
	switch props := item["props"].(type) {
	case []any:
		for _, value := range props {
			object, _ := value.(map[string]any)
			key := strings.TrimSpace(firstText(object, "name", "key", "prop_name"))
			text := strings.TrimSpace(firstText(object, "value", "val", "prop_value"))
			if key != "" && text != "" {
				result[key] = text
			}
		}
	case map[string]any:
		for key, value := range props {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				result[strings.TrimSpace(key)] = strings.TrimSpace(text)
			}
		}
	}
	return result
}
