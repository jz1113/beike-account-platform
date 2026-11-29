package collection

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"beike.local/cloud/src/backend/internal/catalog/domain"
	"beike.local/cloud/src/backend/internal/platform/media"
)

func reuseProduct(ctx context.Context, store Store, workspace string, input productInput, key string) (Result, bool) {
	if result, ok := cachedProduct(ctx, store, workspace, input); ok {
		return result, true
	}
	shared, found, err := store.Shared(ctx, key)
	if err != nil {
		return failureResult(http.StatusInternalServerError, "暂时无法读取商品采集缓存，请稍后重试"), true
	}
	if !found {
		return Result{}, false
	}
	if !sharedProductMatches(shared, input) {
		return failureResult(http.StatusConflict, "共享采集记录缺少可核对的商品编号，请确认后选择重新采集"), true
	}
	if _, _, err := store.Save(ctx, workspace, input.ref(), shared); err != nil {
		return failureResult(http.StatusInternalServerError, "暂时无法保存商品采集结果，请稍后重试"), true
	}
	if result, ok := cachedProduct(ctx, store, workspace, input); ok {
		return result, true
	}
	return failureResult(http.StatusInternalServerError, "商品采集缓存无法读取，请刷新采集"), true
}

func sharedProductMatches(shared domain.ProductDetail, input productInput) bool {
	if shared.UpstreamItemID == input.itemID || input.platform == "jd" && shared.MatchedUpstreamSKU == input.itemID {
		return true
	}
	if shared.UpstreamItemID != "" || shared.MatchedUpstreamSKU != "" || input.platform != "jd" {
		return false
	}
	// Older shared records retained SKU associations extracted from upstream
	// rows. The request-derived selected/requested SKU fields prove nothing.
	var detail struct {
		Specs    map[string]map[string]string `json:"skuSpecs"`
		Variants *productVariantMetadata      `json:"variantMetadata"`
	}
	if json.Unmarshal([]byte(shared.Detail), &detail) != nil {
		return false
	}
	if _, ok := detail.Specs[input.itemID]; ok {
		return true
	}
	if detail.Variants != nil {
		for _, variant := range detail.Variants.Variants {
			if slices.Contains(variant.SKUIDs, input.itemID) {
				return true
			}
		}
	}
	return false
}

func cachedProduct(ctx context.Context, store Store, workspace string, input productInput) (Result, bool) {
	product, ok, err := store.Lookup(ctx, workspace, input.ref())
	if err != nil || !ok {
		return Result{}, false
	}
	if _, blocked := productTitleFailure(product.Title); blocked {
		return Result{}, false
	}
	var stored map[string]any
	if json.Unmarshal([]byte(product.Detail), &stored) != nil || stored["collectionCacheInvalidated"] == true {
		return Result{}, false
	}
	mainSource := extractURLs(stored["main"], true)
	skuSource := extractURLs(stored["skus"], true)
	detailSource := extractURLs(stored["details"], true)
	// picUrl is a cover alias, not evidence that a sku/detail image is a main
	// image. Keep an existing group's ownership, including old cache payloads.
	if cover, ok := media.ParseProductImage(product.Cover); ok {
		group := 0
		found := false
		for index, values := range [][]string{mainSource, skuSource, detailSource} {
			for _, value := range values {
				if image, valid := media.ParseProductImage(value); valid && image.Key == cover.Key {
					group, found = index, true
					break
				}
			}
			if found {
				break
			}
		}
		switch group {
		case 1:
			skuSource = append(skuSource, product.Cover)
		case 2:
			detailSource = append(detailSource, product.Cover)
		default:
			mainSource = append(mainSource, product.Cover)
		}
	}
	main, skus, details := productImageGroups(mainSource, skuSource, detailSource)
	combined := uniqueStrings(append(append(append([]string{}, main...), skus...), details...))
	if len(combined) == 0 {
		return Result{}, false
	}
	cover := combined[0]
	if len(main) > 0 {
		cover = main[0]
	}
	price := numberValue(stored["price"])
	brand := textOr(stored["brand"], "")
	shopName := textOr(stored["shopName"], "")
	category := textOr(stored["category"], "全品类")
	props := stringMap(stored["props"])
	variants := cachedVariantMetadata(stored["variantMetadata"], combined)
	variants = selectRequestedVariant(variants, input)
	storedSpecs, _ := stored["skuSpecs"].(map[string]any)
	currentSpecs := stringMap(storedSpecs[requestedSpecSKU(input)])
	return Result{Status: http.StatusOK, Body: struct {
		Success   bool   `json:"success"`
		Product   any    `json:"product"`
		Images    any    `json:"images"`
		APIUsed   string `json:"apiUsed"`
		FromCache bool   `json:"fromCache"`
	}{
		true,
		cachedItem{product.ID, input.platform, input.itemID, input.itemID, input.itemID, product.Title, price, brand, category, cover, cover, combined, main, details, details, skus, props, product.CreatedAt, variants, shopName, currentSpecs},
		imagePayload{main, details, skus, props, price, brand, category, variants, shopName, nil},
		"💾 本地数据库已存 (0次扣费/瞬时加载)",
		true,
	}}, true
}

type cachedItem struct {
	ID              string                  `json:"id"`
	Platform        string                  `json:"platform"`
	ItemID          string                  `json:"itemId"`
	NumIID          string                  `json:"num_iid"`
	SKUID           string                  `json:"skuId"`
	Title           string                  `json:"title"`
	Price           float64                 `json:"price"`
	Brand           string                  `json:"brand"`
	Category        string                  `json:"category"`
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
}
