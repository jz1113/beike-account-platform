package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const MaxJdSkuCollectAttempts = 10

// NormalizeJdSkuBizType 将业务类型规范化为 graphic（京东图文）或 video（京东视频），二者商品池彻底隔离。
func NormalizeJdSkuBizType(bizType string) string {
	switch strings.ToLower(strings.TrimSpace(bizType)) {
	case "video", "jd_video":
		return "video"
	default:
		return "graphic"
	}
}

const jdSkuPoolCols = `
	id, biz_type, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count, assign_date, source_sheet,
	collected_title, product_url, cover_url, price, brand, shop_name,
	main_images_json, sku_images_json, detail_images_json,
	props_json, sku_specs_json, directions_json, image_filter_json, multiview_json,
	collect_status, collect_attempts, collect_source, collect_error, collected_at,
	org_id, org_name, creator_id, creator_name, created_at, updated_at
`

var (
	jdFormulaSkuPattern  = regexp.MustCompile(`^=\s*["']?(\d{6,24})["']?$`)
	jdUrlSkuPattern      = regexp.MustCompile(`item\.(?:m\.)?jd\.com/(?:product/)?(\d{6,24})`)
	jdQuerySkuPattern    = regexp.MustCompile(`(?:skuId|sku|itemId)=(\d{6,24})`)
	jdFullDatePattern    = regexp.MustCompile(`(20\d{2})[-/.年](\d{1,2})[-/.月](\d{1,2})`)
	jdCompactDatePattern = regexp.MustCompile(`(20\d{2})(0[1-9]|1[0-2])([0-2]\d|3[01])`)
	jdShortDatePattern   = regexp.MustCompile(`(?:^|[^0-9])(0?[1-9]|1[0-2])[-/.月](0?[1-9]|[12]\d|3[01])(?:日|$|[^0-9])`)
	jdBangSuffixPattern  = regexp.MustCompile(`(?i)![a-z0-9_.-]+$`)
	jdDpgPattern         = regexp.MustCompile(`(?i)(\.(?:jpe?g|png|webp))\.dpg(?:\.webp)?$`)
	jdJpgWebpPattern     = regexp.MustCompile(`(?i)\.(jpe?g|png)\.webp$`)
)

func cleanJdJfsResource(resource string) string {
	res := strings.TrimSpace(resource)
	res = jdBangSuffixPattern.ReplaceAllString(res, "")
	res = jdJpgWebpPattern.ReplaceAllString(res, ".$1")
	res = jdDpgPattern.ReplaceAllString(res, "$1")
	return res
}

func isJdCdnHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "360buyimg.com" || strings.HasSuffix(h, ".360buyimg.com")
}

// NormalizeJdImage800 将京东 360buyimg 主图与 SKU 图统一转换为无水印高清 800×800 CDN 通道，保留本地参考图或带签名参数地址。
func NormalizeJdImage800(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "/api/") || strings.HasPrefix(s, "data:") || strings.HasPrefix(s, "blob:") {
		return s
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	if strings.HasPrefix(s, "jfs/") {
		if res := cleanJdJfsResource(s); res != "" {
			return "https://img10.360buyimg.com/pcpubliccms/s800x800_" + res
		}
		return s
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return s
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return s
	}
	if isJdCdnHost(u.Hostname()) {
		p := u.EscapedPath()
		lower := strings.ToLower(p)
		if idx := strings.Index(lower, "jfs/"); idx >= 0 && (idx == 0 || p[idx-1] == '/' || p[idx-1] == '_') {
			if res := cleanJdJfsResource(p[idx:]); res != "" {
				return "https://img10.360buyimg.com/pcpubliccms/s800x800_" + res
			}
		}
	}
	return s
}

// NormalizeJdDetailImage 补全商详长图协议并清理 .dpg/.webp 封装后缀，保留详情长图原始比例。
func NormalizeJdDetailImage(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "/api/") || strings.HasPrefix(s, "data:") || strings.HasPrefix(s, "blob:") {
		return s
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	if strings.HasPrefix(s, "jfs/") {
		return "https://img10.360buyimg.com/pcpubliccms/s1440x1440_" + cleanJdJfsResource(s)
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return s
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return s
	}
	if isJdCdnHost(u.Hostname()) {
		p := u.EscapedPath()
		lower := strings.ToLower(p)
		if idx := strings.Index(lower, "jfs/"); idx >= 0 && (idx == 0 || p[idx-1] == '/' || p[idx-1] == '_') {
			prefix := p[:idx]
			return "https://" + u.Host + prefix + cleanJdJfsResource(p[idx:])
		}
	}
	return s
}

// NormalizeJdImageList 对图片 URL 列表执行标准化清洗与顺序去重。
func NormalizeJdImageList(urls []string, fn func(string) string) []string {
	if len(urls) == 0 {
		return make([]string, 0)
	}
	seen := make(map[string]bool, len(urls))
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		v := fn(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// NormalizeJdAssignDate 将日期文本标准化为 YYYY-MM-DD（支持 YYYY-MM-DD / YYYY/MM/DD / YYYYMMDD / YYYY.MM.DD）；为空或无效时返回当天。
func NormalizeJdAssignDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s != "" {
		if m := jdFullDatePattern.FindStringSubmatch(s); len(m) == 4 {
			if y, err1 := strconv.Atoi(m[1]); err1 == nil {
				mo, _ := strconv.Atoi(m[2])
				da, _ := strconv.Atoi(m[3])
				if t := time.Date(y, time.Month(mo), da, 0, 0, 0, 0, time.UTC); int(t.Month()) == mo && t.Day() == da {
					return t.Format("2006-01-02")
				}
			}
		}
		if m := jdCompactDatePattern.FindStringSubmatch(s); len(m) == 4 {
			if y, err1 := strconv.Atoi(m[1]); err1 == nil {
				mo, _ := strconv.Atoi(m[2])
				da, _ := strconv.Atoi(m[3])
				if t := time.Date(y, time.Month(mo), da, 0, 0, 0, 0, time.UTC); int(t.Month()) == mo && t.Day() == da {
					return t.Format("2006-01-02")
				}
			}
		}
	}
	return time.Now().Format("2006-01-02")
}

// ExtractDateFromFilename 从导入表格文件名中智能提取归属日期（YYYY-MM-DD），未识别返回空串。
func ExtractDateFromFilename(filename string, refYear int) string {
	name := strings.TrimSpace(filename)
	if name == "" {
		return ""
	}
	if refYear <= 2000 {
		refYear = time.Now().Year()
	}
	if m := jdFullDatePattern.FindStringSubmatch(name); len(m) == 4 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		da, _ := strconv.Atoi(m[3])
		if t := time.Date(y, time.Month(mo), da, 0, 0, 0, 0, time.UTC); int(t.Month()) == mo && t.Day() == da {
			return t.Format("2006-01-02")
		}
	}
	if m := jdCompactDatePattern.FindStringSubmatch(name); len(m) == 4 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		da, _ := strconv.Atoi(m[3])
		if t := time.Date(y, time.Month(mo), da, 0, 0, 0, 0, time.UTC); int(t.Month()) == mo && t.Day() == da {
			return t.Format("2006-01-02")
		}
	}
	if m := jdShortDatePattern.FindStringSubmatch(name); len(m) == 3 {
		mo, _ := strconv.Atoi(m[1])
		da, _ := strconv.Atoi(m[2])
		if t := time.Date(refYear, time.Month(mo), da, 0, 0, 0, 0, time.UTC); int(t.Month()) == mo && t.Day() == da {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

// NormalizeJdSkuID 清洗 Excel 公式包裹（如 `="100007751145"`）、空白引号或京东商品 URL，提取纯 SKU 编号。
func NormalizeJdSkuID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if m := jdFormulaSkuPattern.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	s = strings.TrimPrefix(s, "=")
	s = strings.Trim(s, `"' `)
	if m := jdUrlSkuPattern.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	if m := jdQuerySkuPattern.FindStringSubmatch(s); len(m) == 2 {
		return m[1]
	}
	return strings.TrimSpace(s)
}

// ClampJdMaxCount 严格遵循京东种草图文 SOP：单 SKU 最多 5 篇，最小 1 篇。
func ClampJdMaxCount(n int) int {
	if n < 1 {
		return 1
	}
	if n > 5 {
		return 5
	}
	return n
}

// DefaultJdProductURL 根据 SKU 构造标准京东商详链接（符合 SOP 1.1 URL 替换防风控口径）。
func DefaultJdProductURL(skuID string) string {
	sku := NormalizeJdSkuID(skuID)
	if sku == "" {
		return ""
	}
	return fmt.Sprintf("https://item.jd.com/%s.html", sku)
}

// DetectJdForbiddenRisk 识别 SOP 全面禁做类目（内衣、蓝帽保健品、国药准字药品、一二三类医疗器械），并排除家电设备词误报。
func DetectJdForbiddenRisk(catL1, catL2, catL3, skuName string) string {
	c1 := strings.ToLower(strings.TrimSpace(catL1))
	c2 := strings.ToLower(strings.TrimSpace(catL2))
	c3 := strings.ToLower(strings.TrimSpace(catL3))
	title := strings.ToLower(strings.TrimSpace(skuName))
	catJoined := strings.Join([]string{c1, c2, c3}, " ")
	joined := catJoined + " " + title

	isApplianceDevice := c1 == "家用电器"
	if !isApplianceDevice {
		for _, dw := range []string{"洗衣机", "烘干机", "干衣机", "消毒机", "清洗机", "洗鞋机", "洗烘", "加湿器"} {
			if strings.Contains(c3, dw) || strings.Contains(title, dw) {
				isApplianceDevice = true
				break
			}
		}
	}

	isOrganizer := false
	for _, ow := range []string{"收纳袋", "收纳包", "整理袋", "分装包"} {
		if strings.Contains(title, ow) {
			isOrganizer = true
			break
		}
	}

	for _, kw := range []string{"内衣", "文胸", "胸罩", "内裤", "情趣", "睡衣"} {
		if !isApplianceDevice && strings.Contains(catJoined, kw) {
			return "SOP 全面禁做类目提醒：内衣类（含不露肤摆拍）一律禁做"
		}
		if catJoined == "" && !isApplianceDevice && !isOrganizer && strings.Contains(title, kw) {
			return "SOP 全面禁做类目提醒：内衣类（含不露肤摆拍）一律禁做"
		}
	}
	if !isApplianceDevice && !isOrganizer {
		for _, uw := range []string{"一次性内裤", "男士内裤", "女士内裤", "男内裤", "女内裤", "三角内裤", "三角裤", "平角内裤", "纸内裤", "运动内衣", "瑜伽内衣", "抹胸", "文胸", "胸罩"} {
			if strings.Contains(title, uw) {
				return "SOP 全面禁做类目提醒：内衣类（含一次性内裤）一律禁做"
			}
		}
	}

	isHumidifier := c3 == "加湿器" || (isApplianceDevice && strings.Contains(title, "加湿器"))
	for _, kw := range []string{"蓝帽", "保健品", "保健食品", "国药准字", "处方药", "非处方药", "otc", "医疗器械", "血压计", "血糖仪", "体温计", "制氧机", "雾化器"} {
		if kw == "雾化器" && isHumidifier {
			continue
		}
		if strings.Contains(joined, kw) {
			return "SOP 全面禁做类目提醒：蓝帽保健品 / 国药准字药品 / 医疗器械缺《广告审查表》必驳"
		}
	}
	return ""
}

func unmarshalJdSkuProps(raw string) map[string]string {
	out := make(map[string]string)
	t := strings.TrimSpace(raw)
	if t == "" || t == "{}" || t == "null" {
		return out
	}
	if json.Unmarshal([]byte(t), &out) == nil && out != nil {
		return out
	}
	out = make(map[string]string)
	var generic map[string]any
	if json.Unmarshal([]byte(t), &generic) != nil || generic == nil {
		return out
	}
	stringifyScalar := func(v any) string {
		switch x := v.(type) {
		case string:
			return strings.TrimSpace(x)
		case bool:
			return strconv.FormatBool(x)
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		default:
			return ""
		}
	}
	for k, v := range generic {
		k = strings.TrimSpace(k)
		if k == "" || v == nil {
			continue
		}
		if s := stringifyScalar(v); s != "" {
			out[k] = s
		}
	}
	// 兼容部分历史数据把变体规格嵌套写入 props_json（如 {"100378335648":{"尺码":"39","颜色":"黑色"}}），在不覆盖顶层键的前提下提取标量字段
	nestedKeys := make([]string, 0)
	for k, v := range generic {
		if _, ok := v.(map[string]any); ok {
			nestedKeys = append(nestedKeys, k)
		}
	}
	sort.Strings(nestedKeys)
	for _, nk := range nestedKeys {
		sub, _ := generic[nk].(map[string]any)
		for sk, sv := range sub {
			sk = strings.TrimSpace(sk)
			if sk == "" {
				continue
			}
			if _, exists := out[sk]; exists {
				continue
			}
			if s := stringifyScalar(sv); s != "" {
				out[sk] = s
			}
		}
	}
	return out
}

func unmarshalJdSkuSpecs(raw string) map[string]map[string]string {
	out := make(map[string]map[string]string)
	t := strings.TrimSpace(raw)
	if t == "" || t == "{}" || t == "null" {
		return out
	}
	if json.Unmarshal([]byte(t), &out) == nil && out != nil {
		return out
	}
	out = make(map[string]map[string]string)
	var generic map[string]any
	if json.Unmarshal([]byte(t), &generic) != nil || generic == nil {
		return out
	}
	for skuKey, rawSub := range generic {
		subMap, ok := rawSub.(map[string]any)
		if !ok || len(subMap) == 0 {
			continue
		}
		cleanSub := make(map[string]string, len(subMap))
		for k, v := range subMap {
			if k = strings.TrimSpace(k); k == "" || v == nil {
				continue
			}
			switch x := v.(type) {
			case string:
				cleanSub[k] = strings.TrimSpace(x)
			case bool:
				cleanSub[k] = strconv.FormatBool(x)
			case float64:
				cleanSub[k] = strconv.FormatFloat(x, 'f', -1, 64)
			}
		}
		if len(cleanSub) > 0 {
			out[skuKey] = cleanSub
		}
	}
	return out
}

func scanJdSkuPoolItem(sc jdScanner) (model.JdSkuPoolItem, error) {
	var item model.JdSkuPoolItem
	var mainJSON, skuImgJSON, detailJSON, propsJSON, skuSpecsJSON, dirJSON, imageFilterJSON, multiviewJSON string
	err := sc.Scan(
		&item.ID,
		&item.BizType,
		&item.SkuID,
		&item.SkuName,
		&item.CatL1,
		&item.CatL2,
		&item.CatL3,
		&item.MaxCount,
		&item.AssignDate,
		&item.SourceSheet,
		&item.CollectedTitle,
		&item.ProductURL,
		&item.CoverURL,
		&item.Price,
		&item.Brand,
		&item.ShopName,
		&mainJSON,
		&skuImgJSON,
		&detailJSON,
		&propsJSON,
		&skuSpecsJSON,
		&dirJSON,
		&imageFilterJSON,
		&multiviewJSON,
		&item.CollectStatus,
		&item.CollectAttempts,
		&item.CollectSource,
		&item.CollectError,
		&item.CollectedAt,
		&item.OrgID,
		&item.OrgName,
		&item.CreatorID,
		&item.CreatorName,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return item, err
	}
	item.BizType = NormalizeJdSkuBizType(item.BizType)
	item.MaxCount = ClampJdMaxCount(item.MaxCount)
	if item.ProductURL == "" {
		item.ProductURL = DefaultJdProductURL(item.SkuID)
	}
	item.MainImages = make([]string, 0)
	item.SkuImages = make([]string, 0)
	item.DetailImages = make([]string, 0)
	item.Props = make(map[string]string)
	item.SkuSpecs = make(map[string]map[string]string)
	item.Directions = make([]model.JdDirectionSlot, 0)
	item.Items = make([]model.JdContentItem, 0)

	if t := strings.TrimSpace(mainJSON); t != "" && t != "[]" && t != "null" {
		_ = json.Unmarshal([]byte(t), &item.MainImages)
	}
	if item.MainImages == nil {
		item.MainImages = make([]string, 0)
	}
	if t := strings.TrimSpace(skuImgJSON); t != "" && t != "[]" && t != "null" {
		_ = json.Unmarshal([]byte(t), &item.SkuImages)
	}
	if item.SkuImages == nil {
		item.SkuImages = make([]string, 0)
	}
	if t := strings.TrimSpace(detailJSON); t != "" && t != "[]" && t != "null" {
		_ = json.Unmarshal([]byte(t), &item.DetailImages)
	}
	if item.DetailImages == nil {
		item.DetailImages = make([]string, 0)
	}
	item.Props = unmarshalJdSkuProps(propsJSON)
	item.SkuSpecs = unmarshalJdSkuSpecs(skuSpecsJSON)
	if t := strings.TrimSpace(dirJSON); t != "" && t != "[]" && t != "null" {
		_ = json.Unmarshal([]byte(t), &item.Directions)
	}
	if item.Directions == nil {
		item.Directions = make([]model.JdDirectionSlot, 0)
	}
	if t := strings.TrimSpace(imageFilterJSON); t != "" && t != "{}" {
		var f model.JdSkuImageFilter
		if json.Unmarshal([]byte(t), &f) == nil && (f.Status != "" || len(f.Entries) > 0) {
			for i := range f.Entries {
				f.Entries[i].URL = NormalizeJdImage800(f.Entries[i].URL)
			}
			item.ImageFilter = &f
		}
	}
	if t := strings.TrimSpace(multiviewJSON); t != "" && t != "{}" {
		var mv model.JdSkuMultiview
		if json.Unmarshal([]byte(t), &mv) == nil && (mv.Status != "" || mv.URL != "" || mv.TaskID != "" || mv.Summary != "" || mv.Error != "" || len(mv.VerifiedViews) > 0) {
			item.Multiview = &mv
		}
	}
	item.MainImages = NormalizeJdImageList(item.MainImages, NormalizeJdImage800)
	item.SkuImages = NormalizeJdImageList(item.SkuImages, NormalizeJdImage800)
	item.DetailImages = NormalizeJdImageList(item.DetailImages, NormalizeJdDetailImage)
	item.CoverURL = NormalizeJdImage800(item.CoverURL)
	if item.CoverURL == "" && len(item.MainImages) > 0 {
		item.CoverURL = item.MainImages[0]
	}
	item.ForbiddenRisk = DetectJdForbiddenRisk(item.CatL1, item.CatL2, item.CatL3, item.SkuName)
	item.SkillCluster, item.SkillClusterLabel = ResolveJdSkillCluster(item.CatL1, item.CatL2, item.CatL3)
	return item, nil
}

// EffectiveJdSkuImages 返回当前 SKU 生效保留的可用商品图列表（过滤掉已剔除图片；首图优先使用 primary 槽位）。
func EffectiveJdSkuImages(sku *model.JdSkuPoolItem) []string {
	if sku == nil {
		return nil
	}
	all := make([]string, 0, len(sku.SkuImages)+len(sku.MainImages)+1)
	seen := make(map[string]bool)
	push := func(raw string) {
		u := NormalizeJdImage800(raw)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		all = append(all, u)
	}
	for _, u := range sku.SkuImages {
		push(u)
	}
	for _, u := range sku.MainImages {
		push(u)
	}
	if len(all) == 0 && strings.TrimSpace(sku.CoverURL) != "" {
		push(sku.CoverURL)
	}
	if len(all) == 0 {
		return nil
	}
	if sku.ImageFilter == nil || len(sku.ImageFilter.Entries) == 0 {
		normCover := NormalizeJdImage800(sku.CoverURL)
		if normCover != "" {
			for i, u := range all {
				if u == normCover {
					if i > 0 {
						reordered := make([]string, 0, len(all))
						reordered = append(reordered, normCover)
						reordered = append(reordered, all[:i]...)
						reordered = append(reordered, all[i+1:]...)
						return reordered
					}
					break
				}
			}
		}
		return all
	}
	entryMap := make(map[string]model.JdFilteredImageEntry, len(sku.ImageFilter.Entries))
	for _, e := range sku.ImageFilter.Entries {
		u := NormalizeJdImage800(e.URL)
		if u != "" {
			e.URL = u
			entryMap[u] = e
		}
	}
	out := make([]string, 0, len(all))
	outSeen := make(map[string]bool, len(all))
	for _, e := range sku.ImageFilter.Entries {
		u := NormalizeJdImage800(e.URL)
		if u != "" && e.Status == "kept" && e.Role == "primary" && !outSeen[u] {
			outSeen[u] = true
			out = append(out, u)
		}
	}
	for _, e := range sku.ImageFilter.Entries {
		u := NormalizeJdImage800(e.URL)
		if u != "" && e.Status == "kept" && !outSeen[u] {
			outSeen[u] = true
			out = append(out, u)
		}
	}
	// 新增的未记录本地图（如后期补充上传的参考图）默认保留
	for _, u := range all {
		if _, known := entryMap[u]; !known && !outSeen[u] {
			outSeen[u] = true
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return all[:1]
	}
	return out
}

// IsJdSkuImageFilterSalvage 判断商品是否处于“AI 筛图零命中、保留全图待人工挑图回捞”状态。
func IsJdSkuImageFilterSalvage(it model.JdSkuPoolItem) bool {
	return it.ImageFilter != nil && strings.EqualFold(strings.TrimSpace(it.ImageFilter.Status), "manual_salvage")
}

// IsJdSkuMultiviewFailedSalvage 判断商品是否处于“多视图生成失败、待人工复核采用或删除”状态。
func IsJdSkuMultiviewFailedSalvage(it model.JdSkuPoolItem) bool {
	return it.Multiview != nil && strings.EqualFold(strings.TrimSpace(it.Multiview.Status), "failed")
}

// IsJdSkuManualSalvage 判断商品是否处于人工回捞池（筛图零匹配回捞 或 多视图生成失败回捞）。
func IsJdSkuManualSalvage(it model.JdSkuPoolItem) bool {
	return IsJdSkuImageFilterSalvage(it) || IsJdSkuMultiviewFailedSalvage(it)
}

// ResolveJdSkillCluster 将细碎的三级类目收敛归并到高内聚技能训练簇（含全量鞋靴合并与兜底兼容）。
func ResolveJdSkillCluster(catL1, catL2, catL3 string) (key string, label string) {
	c1 := strings.TrimSpace(catL1)
	c2 := strings.TrimSpace(catL2)
	c3 := strings.TrimSpace(catL3)

	if c2 == "运动鞋" || c2 == "户外鞋靴" || c3 == "羽毛球鞋" || (c3 != "瑜伽鞋服" && (strings.HasSuffix(c3, "鞋") || strings.HasSuffix(c3, "靴"))) {
		return "footwear", "运动户外鞋靴"
	}
	if c2 == "运动包" || c2 == "户外背包" || c2 == "运动护具/护理" ||
		c3 == "户外配饰" || c3 == "运动配饰" || c3 == "穿戴装备" ||
		c3 == "运动帽" || c3 == "户外防晒配饰" || c3 == "户外背包" {
		return "wearable_bags_guards", "穿戴配饰·包袋·护具"
	}
	if c2 == "运动服饰" || c2 == "户外服饰" || c2 == "瑜伽鞋服" {
		return "apparel", "运动户外服饰穿搭"
	}
	if c2 == "户外装备/旅行用品" {
		return "camping_outdoor", "露营照明与户外装备"
	}
	if c2 == "骑行运动" {
		return "cycling_hardware", "骑行整车与车品配件"
	}
	if c2 == "体育用品" || c2 == "健身训练" || c2 == "瑜伽装备" || c2 == "滑雪运动" {
		return "sports_fitness_gear", "球类与健身瑜伽器材"
	}
	if c1 != "" && c1 != "运动户外" {
		return "l1:" + c1, c1
	}
	if c2 != "" {
		return "l2:" + c2, c2
	}
	return "other", "其他待归类"
}

func marshalOrDefault(v any, fallback string) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}

func (s *Store) GetJdSkuPoolItem(id int64) (*model.JdSkuPoolItem, error) {
	row := s.db.QueryRow(`SELECT `+jdSkuPoolCols+` FROM jd_sku_pool WHERE id = ?`, id)
	item, err := scanJdSkuPoolItem(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (s *Store) GetJdSkuPoolBySkuID(orgID int64, skuID string) (*model.JdSkuPoolItem, error) {
	return s.GetJdSkuPoolBySkuIDByBiz("graphic", orgID, skuID)
}

func (s *Store) GetJdSkuPoolBySkuIDByBiz(bizType string, orgID int64, skuID string) (*model.JdSkuPoolItem, error) {
	bizType = NormalizeJdSkuBizType(bizType)
	sku := NormalizeJdSkuID(skuID)
	if sku == "" {
		return nil, nil
	}
	row := s.db.QueryRow(
		`SELECT `+jdSkuPoolCols+` FROM jd_sku_pool WHERE biz_type = ? AND sku_id = ? AND (org_id = ? OR ? = 0 OR org_id = 0) ORDER BY CASE WHEN org_id = ? THEN 0 ELSE 1 END, id DESC LIMIT 1`,
		bizType, sku, orgID, orgID, orgID,
	)
	item, err := scanJdSkuPoolItem(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (s *Store) SaveJdSkuPoolItem(item model.JdSkuPoolItem) (int64, error) {
	explicitBiz := strings.TrimSpace(item.BizType)
	item.BizType = NormalizeJdSkuBizType(item.BizType)
	item.SkuID = NormalizeJdSkuID(item.SkuID)
	if item.SkuID == "" {
		return 0, errors.New("商品 SKU 编号不能为空")
	}
	item.SkuName = strings.TrimSpace(item.SkuName)
	item.CatL1 = strings.TrimSpace(item.CatL1)
	item.CatL2 = strings.TrimSpace(item.CatL2)
	item.CatL3 = strings.TrimSpace(item.CatL3)
	if item.MaxCount <= 0 {
		item.MaxCount = 5
	}
	item.MaxCount = ClampJdMaxCount(item.MaxCount)
	item.AssignDate = NormalizeJdAssignDate(item.AssignDate)
	item.SourceSheet = strings.TrimSpace(item.SourceSheet)
	if strings.TrimSpace(item.ProductURL) == "" {
		item.ProductURL = DefaultJdProductURL(item.SkuID)
	}
	if strings.TrimSpace(item.CollectStatus) == "" {
		item.CollectStatus = "pending"
	}
	now := time.Now().UnixMilli()

	if item.ID > 0 {
		existing, err := s.GetJdSkuPoolItem(item.ID)
		if err != nil || existing == nil {
			return 0, errors.New("待编辑的 SKU 记录不存在")
		}
		if explicitBiz == "" {
			item.BizType = NormalizeJdSkuBizType(existing.BizType)
		}
		if item.CollectStatus == "" {
			item.CollectStatus = existing.CollectStatus
		}
		if item.CollectAttempts <= 0 && item.CollectStatus == existing.CollectStatus {
			item.CollectAttempts = existing.CollectAttempts
		}
		if item.CollectStatus == "failed" && item.CollectAttempts < MaxJdSkuCollectAttempts {
			item.CollectAttempts = MaxJdSkuCollectAttempts
		}
		if item.SourceSheet == "" {
			item.SourceSheet = existing.SourceSheet
		}
		_, err = s.db.Exec(`
			UPDATE jd_sku_pool
			SET sku_id = ?, sku_name = ?, cat_l1 = ?, cat_l2 = ?, cat_l3 = ?, max_count = ?,
			    assign_date = ?, source_sheet = ?,
			    collected_title = ?, product_url = ?, cover_url = ?, price = ?, brand = ?, shop_name = ?,
			    main_images_json = ?, sku_images_json = ?, detail_images_json = ?,
			    props_json = ?, sku_specs_json = ?, directions_json = ?, image_filter_json = ?, multiview_json = ?,
			    collect_status = ?, collect_attempts = ?, collect_source = ?, collect_error = ?, collected_at = ?, updated_at = ?
			WHERE id = ?`,
			item.SkuID, item.SkuName, item.CatL1, item.CatL2, item.CatL3, item.MaxCount,
			item.AssignDate, item.SourceSheet,
			strings.TrimSpace(item.CollectedTitle), strings.TrimSpace(item.ProductURL), strings.TrimSpace(item.CoverURL),
			item.Price, strings.TrimSpace(item.Brand), strings.TrimSpace(item.ShopName),
			marshalOrDefault(item.MainImages, "[]"),
			marshalOrDefault(item.SkuImages, "[]"),
			marshalOrDefault(item.DetailImages, "[]"),
			marshalOrDefault(item.Props, "{}"),
			marshalOrDefault(item.SkuSpecs, "{}"),
			marshalOrDefault(item.Directions, "[]"),
			marshalImageFilter(item.ImageFilter),
			marshalMultiview(item.Multiview),
			item.CollectStatus, item.CollectAttempts, strings.TrimSpace(item.CollectSource), strings.TrimSpace(item.CollectError),
			item.CollectedAt, now, item.ID,
		)
		return item.ID, err
	}

	var existingID int64
	_ = s.db.QueryRow(`SELECT id FROM jd_sku_pool WHERE biz_type = ? AND org_id = ? AND assign_date = ? AND sku_id = ? LIMIT 1`, item.BizType, item.OrgID, item.AssignDate, item.SkuID).Scan(&existingID)
	if existingID > 0 {
		_, err := s.db.Exec(`
			UPDATE jd_sku_pool
			SET sku_name = ?, cat_l1 = ?, cat_l2 = ?, cat_l3 = ?, max_count = ?, product_url = ?,
			    source_sheet = COALESCE(NULLIF(?, ''), source_sheet), updated_at = ?
			WHERE id = ?`,
			item.SkuName, item.CatL1, item.CatL2, item.CatL3, item.MaxCount, strings.TrimSpace(item.ProductURL),
			item.SourceSheet, now, existingID,
		)
		return existingID, err
	}

	collectAttempts := item.CollectAttempts
	if item.CollectStatus == "failed" && collectAttempts < MaxJdSkuCollectAttempts {
		collectAttempts = MaxJdSkuCollectAttempts
	}
	return s.db.InsertReturningID(`
		INSERT INTO jd_sku_pool (
			biz_type, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count, assign_date, source_sheet,
			collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json, image_filter_json, multiview_json,
			collect_status, collect_attempts, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.BizType, item.SkuID, item.SkuName, item.CatL1, item.CatL2, item.CatL3, item.MaxCount, item.AssignDate, item.SourceSheet,
		strings.TrimSpace(item.CollectedTitle), strings.TrimSpace(item.ProductURL), strings.TrimSpace(item.CoverURL),
		item.Price, strings.TrimSpace(item.Brand), strings.TrimSpace(item.ShopName),
		marshalOrDefault(item.MainImages, "[]"),
		marshalOrDefault(item.SkuImages, "[]"),
		marshalOrDefault(item.DetailImages, "[]"),
		marshalOrDefault(item.Props, "{}"),
		marshalOrDefault(item.SkuSpecs, "{}"),
		marshalOrDefault(item.Directions, "[]"),
		marshalImageFilter(item.ImageFilter),
		marshalMultiview(item.Multiview),
		item.CollectStatus, collectAttempts, strings.TrimSpace(item.CollectSource), strings.TrimSpace(item.CollectError), item.CollectedAt,
		item.OrgID, strings.TrimSpace(item.OrgName), item.CreatorID, strings.TrimSpace(item.CreatorName), now, now,
	)
}

// UpsertJdSkuPoolBatch 批量导入/更新图文每日 SKU 分配表（按 biz_type='graphic' + org_id + assign_date + sku_id 唯一定位）。
func (s *Store) UpsertJdSkuPoolBatch(orgID int64, orgName string, creatorID int64, creatorName string, rows []model.JdSkuPoolItem) (created int, updated int, err error) {
	return s.UpsertJdSkuPoolBatchByBiz("graphic", orgID, orgName, creatorID, creatorName, rows)
}

// UpsertJdSkuPoolBatchByBiz 按指定业务线（graphic | video）批量导入/更新每日 SKU 分配表，与对侧商品池彻底物理隔离。
func (s *Store) UpsertJdSkuPoolBatchByBiz(bizType string, orgID int64, orgName string, creatorID int64, creatorName string, rows []model.JdSkuPoolItem) (created int, updated int, err error) {
	bizType = NormalizeJdSkuBizType(bizType)
	if len(rows) == 0 {
		return 0, 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	existingByKey := make(map[string]int64)
	exRows, qErr := tx.Query(`SELECT assign_date, sku_id, id FROM jd_sku_pool WHERE biz_type = ? AND org_id = ?`, bizType, orgID)
	if qErr != nil {
		return 0, 0, qErr
	}
	for exRows.Next() {
		var exDate, exSku string
		var exID int64
		if sErr := exRows.Scan(&exDate, &exSku, &exID); sErr == nil && exID > 0 {
			key := NormalizeJdAssignDate(exDate) + ":" + NormalizeJdSkuID(exSku)
			if _, ok := existingByKey[key]; !ok {
				existingByKey[key] = exID
			}
		}
	}
	if rErr := exRows.Err(); rErr != nil {
		_ = exRows.Close()
		return 0, 0, rErr
	}
	_ = exRows.Close()

	updStmt, err := tx.Prepare(`
		UPDATE jd_sku_pool
		SET sku_name = COALESCE(NULLIF(?, ''), sku_name),
		    cat_l1 = COALESCE(NULLIF(?, ''), cat_l1),
		    cat_l2 = COALESCE(NULLIF(?, ''), cat_l2),
		    cat_l3 = COALESCE(NULLIF(?, ''), cat_l3),
		    max_count = ?,
		    source_sheet = COALESCE(NULLIF(?, ''), source_sheet),
		    product_url = COALESCE(NULLIF(product_url, ''), ?),
		    updated_at = ?
		WHERE id = ?`)
	if err != nil {
		return 0, 0, err
	}
	defer updStmt.Close()

	insStmt, err := tx.Prepare(`
		INSERT INTO jd_sku_pool (
			biz_type, sku_id, sku_name, cat_l1, cat_l2, cat_l3, max_count, assign_date, source_sheet,
			collected_title, product_url, cover_url, price, brand, shop_name,
			main_images_json, sku_images_json, detail_images_json,
			props_json, sku_specs_json, directions_json, image_filter_json, multiview_json,
			collect_status, collect_attempts, collect_source, collect_error, collected_at,
			org_id, org_name, creator_id, creator_name, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, '', 0, '', '', '[]', '[]', '[]', '{}', '{}', '[]', '{}', '{}', 'pending', 0, '', '', 0, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer insStmt.Close()

	now := time.Now().UnixMilli()
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		sku := NormalizeJdSkuID(r.SkuID)
		assignDate := NormalizeJdAssignDate(r.AssignDate)
		dedupKey := assignDate + ":" + sku
		if sku == "" || seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		maxCnt := r.MaxCount
		if maxCnt <= 0 {
			maxCnt = 1
		}
		maxCnt = ClampJdMaxCount(maxCnt)
		pURL := strings.TrimSpace(r.ProductURL)
		if pURL == "" {
			pURL = DefaultJdProductURL(sku)
		}
		sourceSheet := strings.TrimSpace(r.SourceSheet)

		if existingID := existingByKey[dedupKey]; existingID > 0 {
			if _, uErr := updStmt.Exec(
				strings.TrimSpace(r.SkuName), strings.TrimSpace(r.CatL1), strings.TrimSpace(r.CatL2), strings.TrimSpace(r.CatL3),
				maxCnt, sourceSheet, pURL, now, existingID,
			); uErr != nil {
				return 0, 0, uErr
			}
			updated++
			continue
		}

		if _, iErr := insStmt.Exec(
			bizType, sku, strings.TrimSpace(r.SkuName), strings.TrimSpace(r.CatL1), strings.TrimSpace(r.CatL2), strings.TrimSpace(r.CatL3),
			maxCnt, assignDate, sourceSheet, pURL, orgID, strings.TrimSpace(orgName), creatorID, strings.TrimSpace(creatorName), now, now,
		); iErr != nil {
			return 0, 0, iErr
		}
		created++
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return created, updated, nil
}

func marshalImageFilter(f *model.JdSkuImageFilter) string {
	if f == nil {
		return "{}"
	}
	b, err := json.Marshal(f)
	if err != nil || len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func marshalMultiview(mv *model.JdSkuMultiview) string {
	if mv == nil {
		return "{}"
	}
	b, err := json.Marshal(mv)
	if err != nil || len(b) == 0 {
		return "{}"
	}
	return string(b)
}

func (s *Store) UpdateJdSkuCollectResult(id int64, patch model.JdSkuPoolItem) error {
	now := time.Now().UnixMilli()
	normMain := NormalizeJdImageList(patch.MainImages, NormalizeJdImage800)
	normSku := NormalizeJdImageList(patch.SkuImages, NormalizeJdImage800)
	normDetail := NormalizeJdImageList(patch.DetailImages, NormalizeJdDetailImage)
	normCover := NormalizeJdImage800(patch.CoverURL)
	if normCover == "" && len(normMain) > 0 {
		normCover = normMain[0]
	}
	status := strings.TrimSpace(patch.CollectStatus)
	attempts := patch.CollectAttempts
	if status == "success" && attempts <= 0 {
		attempts = 1
	}
	if status == "failed" && attempts < MaxJdSkuCollectAttempts {
		attempts = MaxJdSkuCollectAttempts
	}
	_, err := s.db.Exec(`
		UPDATE jd_sku_pool
		SET collected_title = ?, product_url = ?, cover_url = ?, price = ?, brand = ?, shop_name = ?,
		    main_images_json = ?, sku_images_json = ?, detail_images_json = ?,
		    props_json = ?, sku_specs_json = ?, image_filter_json = ?,
		    collect_status = ?, collect_attempts = ?, collect_source = ?, collect_error = ?, collected_at = ?, updated_at = ?
		WHERE id = ?`,
		strings.TrimSpace(patch.CollectedTitle),
		strings.TrimSpace(patch.ProductURL),
		normCover,
		patch.Price,
		strings.TrimSpace(patch.Brand),
		strings.TrimSpace(patch.ShopName),
		marshalOrDefault(normMain, "[]"),
		marshalOrDefault(normSku, "[]"),
		marshalOrDefault(normDetail, "[]"),
		marshalOrDefault(patch.Props, "{}"),
		marshalOrDefault(patch.SkuSpecs, "{}"),
		marshalImageFilter(patch.ImageFilter),
		status,
		attempts,
		strings.TrimSpace(patch.CollectSource),
		strings.TrimSpace(patch.CollectError),
		patch.CollectedAt,
		now,
		id,
	)
	return err
}

func (s *Store) UpdateJdSkuImageFilter(id int64, filter *model.JdSkuImageFilter, coverURL string) error {
	now := time.Now().UnixMilli()
	normCover := NormalizeJdImage800(coverURL)
	if normCover != "" {
		_, err := s.db.Exec(
			`UPDATE jd_sku_pool SET image_filter_json = ?, cover_url = ?, updated_at = ? WHERE id = ?`,
			marshalImageFilter(filter), normCover, now, id,
		)
		return err
	}
	_, err := s.db.Exec(
		`UPDATE jd_sku_pool SET image_filter_json = ?, updated_at = ? WHERE id = ?`,
		marshalImageFilter(filter), now, id,
	)
	return err
}

// UpdateJdSkuImageURLs 批量更新 SKU 主图/SKU图/详图与筛图状态（用于本地参考图同步上云后写回 CDN/TOS URL）。
func (s *Store) UpdateJdSkuImageURLs(id int64, coverURL string, mainImages, skuImages, detailImages []string, filter *model.JdSkuImageFilter) error {
	now := time.Now().UnixMilli()
	normMain := NormalizeJdImageList(mainImages, NormalizeJdImage800)
	normSku := NormalizeJdImageList(skuImages, NormalizeJdImage800)
	normDetail := NormalizeJdImageList(detailImages, NormalizeJdDetailImage)
	normCover := NormalizeJdImage800(coverURL)
	if normCover == "" && len(normMain) > 0 {
		normCover = normMain[0]
	}
	_, err := s.db.Exec(
		`UPDATE jd_sku_pool
		 SET cover_url = ?, main_images_json = ?, sku_images_json = ?, detail_images_json = ?, image_filter_json = ?, updated_at = ?
		 WHERE id = ?`,
		normCover,
		marshalOrDefault(normMain, "[]"),
		marshalOrDefault(normSku, "[]"),
		marshalOrDefault(normDetail, "[]"),
		marshalImageFilter(filter),
		now,
		id,
	)
	return err
}

// UpdateJdSkuMultiview 持久化更新 SKU 16:9 多视图档案板状态与元信息。
func (s *Store) UpdateJdSkuMultiview(id int64, mv *model.JdSkuMultiview) error {
	now := time.Now().UnixMilli()
	if mv != nil && mv.UpdatedAt <= 0 {
		cp := *mv
		cp.UpdatedAt = now
		mv = &cp
	}
	_, err := s.db.Exec(
		`UPDATE jd_sku_pool SET multiview_json = ?, updated_at = ? WHERE id = ?`,
		marshalMultiview(mv), now, id,
	)
	return err
}

// ListAllJdSkuMultiviews 列出所有已配置多视图的 SKU 记录，供瘦身迁移、补传上云与缓存配额校验使用。
func (s *Store) ListAllJdSkuMultiviews() ([]model.JdSkuPoolItem, error) {
	rows, err := s.db.Query(
		`SELECT ` + jdSkuPoolCols + ` FROM jd_sku_pool WHERE TRIM(COALESCE(multiview_json, '')) != '' ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdSkuPoolItem, 0)
	for rows.Next() {
		it, sErr := scanJdSkuPoolItem(rows)
		if sErr != nil {
			return nil, sErr
		}
		if it.Multiview != nil {
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

func sameJdImageSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, u := range a {
		seen[u]++
	}
	for _, u := range b {
		if seen[u] <= 0 {
			return false
		}
		seen[u]--
	}
	return true
}

// PurgeAndSaveJdSkuImages 物理重写 SKU 保留图片（从数据库彻底移除被剔除的 URL，并将轻量筛图元信息写入 image_filter_json）。
// 若保留图集合发生变化且已有旧多视图，在 Multiview.Summary 标注建议重生成（不误删旧图文件）。
func (s *Store) PurgeAndSaveJdSkuImages(id int64, skuImages, mainImages []string, coverURL string, filterMeta *model.JdSkuImageFilter) error {
	skuNorm := NormalizeJdImageList(skuImages, NormalizeJdImage800)
	mainNorm := NormalizeJdImageList(mainImages, NormalizeJdImage800)
	normCover := NormalizeJdImage800(coverURL)
	if normCover == "" {
		if len(skuNorm) > 0 {
			normCover = skuNorm[0]
		} else if len(mainNorm) > 0 {
			normCover = mainNorm[0]
		}
	}
	if skuNorm == nil {
		skuNorm = []string{}
	}
	if mainNorm == nil {
		mainNorm = []string{}
	}

	var prevSkuJSON, prevMainJSON, prevMvJSON string
	hasPrev := s.db.QueryRow(
		`SELECT sku_images_json, main_images_json, multiview_json FROM jd_sku_pool WHERE id = ?`,
		id,
	).Scan(&prevSkuJSON, &prevMainJSON, &prevMvJSON) == nil

	var updatedMv *model.JdSkuMultiview
	if hasPrev && strings.TrimSpace(prevMvJSON) != "" && strings.TrimSpace(prevMvJSON) != "{}" {
		var prevMv model.JdSkuMultiview
		if json.Unmarshal([]byte(prevMvJSON), &prevMv) == nil && (prevMv.URL != "" || prevMv.Status == "ready") {
			var prevSku, prevMain []string
			_ = json.Unmarshal([]byte(prevSkuJSON), &prevSku)
			_ = json.Unmarshal([]byte(prevMainJSON), &prevMain)
			oldEffective := EffectiveJdSkuImages(&model.JdSkuPoolItem{
				SkuImages:  NormalizeJdImageList(prevSku, NormalizeJdImage800),
				MainImages: NormalizeJdImageList(prevMain, NormalizeJdImage800),
			})
			newEffective := EffectiveJdSkuImages(&model.JdSkuPoolItem{
				SkuImages:  skuNorm,
				MainImages: mainNorm,
			})
			if !sameJdImageSet(oldEffective, newEffective) {
				const notice = "保留参考图已变更，建议重新生成 16:9 多视图"
				if !strings.Contains(prevMv.Summary, notice) {
					if strings.TrimSpace(prevMv.Summary) == "" {
						prevMv.Summary = notice
					} else {
						prevMv.Summary = strings.TrimSpace(prevMv.Summary) + "；" + notice
					}
				}
				updatedMv = &prevMv
			}
		}
	}

	now := time.Now().UnixMilli()
	if updatedMv != nil {
		_, err := s.db.Exec(
			`UPDATE jd_sku_pool SET sku_images_json = ?, main_images_json = ?, cover_url = ?, image_filter_json = ?, multiview_json = ?, updated_at = ? WHERE id = ?`,
			marshalOrDefault(skuNorm, "[]"),
			marshalOrDefault(mainNorm, "[]"),
			normCover,
			marshalImageFilter(filterMeta),
			marshalMultiview(updatedMv),
			now,
			id,
		)
		return err
	}

	_, err := s.db.Exec(
		`UPDATE jd_sku_pool SET sku_images_json = ?, main_images_json = ?, cover_url = ?, image_filter_json = ?, updated_at = ? WHERE id = ?`,
		marshalOrDefault(skuNorm, "[]"),
		marshalOrDefault(mainNorm, "[]"),
		normCover,
		marshalImageFilter(filterMeta),
		now,
		id,
	)
	return err
}

func (s *Store) UpdateJdSkuDirections(id int64, dirs []model.JdDirectionSlot) error {
	_, err := s.db.Exec(
		`UPDATE jd_sku_pool SET directions_json = ?, updated_at = ? WHERE id = ?`,
		marshalOrDefault(dirs, "[]"), time.Now().UnixMilli(), id,
	)
	return err
}

// CountJdSkuPoolURLRefs 统计除 excludeID 外仍有其他 jd_sku_pool 记录引用同一图片/多视图 URL 的次数。
func (s *Store) CountJdSkuPoolURLRefs(excludeID int64, rawURL string) (int, error) {
	cleanURL := strings.TrimSpace(rawURL)
	if cleanURL == "" || s == nil || s.db == nil {
		return 0, nil
	}
	likeURL := "%" + cleanURL + "%"
	rows, err := s.db.Query(
		`SELECT cover_url, COALESCE(sku_images_json, '[]'), COALESCE(main_images_json, '[]'), COALESCE(multiview_json, '{}')
		 FROM jd_sku_pool
		 WHERE id <> ? AND (cover_url = ? OR sku_images_json LIKE ? OR main_images_json LIKE ? OR multiview_json LIKE ?)`,
		excludeID, cleanURL, likeURL, likeURL, likeURL,
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	cnt := 0
	for rows.Next() {
		var cover, skuRaw, mainRaw, mvRaw string
		if rows.Scan(&cover, &skuRaw, &mainRaw, &mvRaw) != nil {
			continue
		}
		if strings.TrimSpace(cover) == cleanURL {
			cnt++
			continue
		}
		matched := false
		for _, arrRaw := range []string{skuRaw, mainRaw} {
			var urls []string
			if json.Unmarshal([]byte(arrRaw), &urls) == nil {
				for _, u := range urls {
					if strings.TrimSpace(u) == cleanURL {
						matched = true
						break
					}
				}
			}
			if matched {
				break
			}
		}
		if !matched && strings.TrimSpace(mvRaw) != "" {
			var mv model.JdSkuMultiview
			if json.Unmarshal([]byte(mvRaw), &mv) == nil && strings.TrimSpace(mv.URL) == cleanURL {
				matched = true
			}
		}
		if matched {
			cnt++
		}
	}
	return cnt, nil
}

func (s *Store) removeJdSkuPoolUploadDir(id int64) {
	if s == nil || id <= 0 {
		return
	}
	cleanDataDir := filepath.Clean(strings.TrimSpace(s.dataDir))
	if cleanDataDir == "" || cleanDataDir == "." || cleanDataDir == string(filepath.Separator) {
		return
	}
	if filepath.Base(cleanDataDir) != "uploads" {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	for _, folder := range []string{"jd_sku_pool", "jd_video_sku_pool"} {
		poolRoot := filepath.Clean(filepath.Join(cleanDataDir, folder))
		skuDir := filepath.Clean(filepath.Join(poolRoot, idStr))
		if filepath.Base(skuDir) == idStr && strings.HasPrefix(skuDir, poolRoot+string(filepath.Separator)) {
			_ = os.RemoveAll(skuDir)
		}
	}
}

func (s *Store) DeleteJdSkuPoolItem(id int64) error {
	if _, err := s.db.Exec(`DELETE FROM jd_sku_pool WHERE id = ?`, id); err != nil {
		return err
	}
	s.removeJdSkuPoolUploadDir(id)
	return nil
}

// JdNodeCoord 表示某个归属日期在“每三天一个节点”体系中的坐标。
type JdNodeCoord struct {
	NodeKey   string
	NodeIndex int
	NodeLabel string
	NodeRange string
	StartDate string
	EndDate   string
	DayInNode int
}

// ComputeJdThreeDayNode 根据起始锚点日期计算某一天所属的三天节点及节点内天序号（D1/D2/D3）。
func ComputeJdThreeDayNode(assignDate, anchorDate string) JdNodeCoord {
	dStr := NormalizeJdAssignDate(assignDate)
	aStr := NormalizeJdAssignDate(anchorDate)
	d, _ := time.Parse("2006-01-02", dStr)
	anchor, _ := time.Parse("2006-01-02", aStr)

	offsetDays := int(d.Sub(anchor).Hours() / 24)
	bucketIdx := offsetDays / 3
	if offsetDays < 0 && offsetDays%3 != 0 {
		bucketIdx--
	}
	start := anchor.AddDate(0, 0, bucketIdx*3)
	end := start.AddDate(0, 0, 2)
	nodeIndex := bucketIdx + 1
	label := fmt.Sprintf("第 %d 节点", nodeIndex)
	if nodeIndex <= 0 {
		label = fmt.Sprintf("前置第 %d 节点", 1-nodeIndex)
	}
	dayInNode := (offsetDays - bucketIdx*3) + 1
	return JdNodeCoord{
		NodeKey:   start.Format("2006-01-02") + "_" + end.Format("2006-01-02"),
		NodeIndex: nodeIndex,
		NodeLabel: label,
		NodeRange: start.Format("01.02") + " - " + end.Format("01.02"),
		StartDate: start.Format("2006-01-02"),
		EndDate:   end.Format("2006-01-02"),
		DayInNode: dayInNode,
	}
}

func (s *Store) resolveEffectiveAnchorDate(orgID int64) string {
	return s.resolveEffectiveAnchorDateByBiz("graphic", orgID)
}

func (s *Store) resolveEffectiveAnchorDateByBiz(bizType string, orgID int64) string {
	bizType = NormalizeJdSkuBizType(bizType)
	if bizType == "graphic" {
		if cfg, err := s.GetJdScheduleConfig(); err == nil && strings.TrimSpace(cfg.AnchorDate) != "" {
			return NormalizeJdAssignDate(cfg.AnchorDate)
		}
	}
	var minDate sql.NullString
	_ = s.db.QueryRow(
		`SELECT MIN(assign_date) FROM jd_sku_pool WHERE biz_type = ? AND TRIM(assign_date) <> '' AND (? = 0 OR org_id = ?)`,
		bizType, orgID, orgID,
	).Scan(&minDate)
	if minDate.Valid && strings.TrimSpace(minDate.String) != "" {
		return NormalizeJdAssignDate(minDate.String)
	}
	return time.Now().Format("2006-01-02")
}

// BuildJdCycleNodes 将同机构全部日表记录聚合为按起始日递增的三天节点数组，并补全每个节点内的 D1/D2/D3 三日槽位。
func BuildJdCycleNodes(allItems []model.JdSkuPoolItem, configuredAnchor string) (string, []model.JdCycleNodeSummary) {
	effectiveAnchor := ""
	if strings.TrimSpace(configuredAnchor) != "" {
		effectiveAnchor = NormalizeJdAssignDate(configuredAnchor)
	} else {
		for _, it := range allItems {
			d := strings.TrimSpace(it.AssignDate)
			if d == "" {
				continue
			}
			if effectiveAnchor == "" || d < effectiveAnchor {
				effectiveAnchor = d
			}
		}
		if effectiveAnchor == "" {
			effectiveAnchor = time.Now().Format("2006-01-02")
		}
	}

	dayMap := make(map[string]*model.JdDailySheetStat)
	nodeDates := make(map[string]JdNodeCoord)
	for _, it := range allItems {
		d := NormalizeJdAssignDate(it.AssignDate)
		coord := ComputeJdThreeDayNode(d, effectiveAnchor)
		nodeDates[coord.NodeKey] = coord

		st, ok := dayMap[d]
		if !ok {
			st = &model.JdDailySheetStat{
				Date:        d,
				DayInNode:   coord.DayInNode,
				HasSheet:    true,
				SourceSheet: it.SourceSheet,
			}
			dayMap[d] = st
		}
		if st.SourceSheet == "" && it.SourceSheet != "" {
			st.SourceSheet = it.SourceSheet
		}
		st.TotalSkus++
		if it.CollectStatus == "success" || it.CollectStatus == "manual" {
			st.CollectedSkus++
		}
		st.TotalSlots += it.MaxCount
		st.ProducedPosts += it.ProducedCount
		st.ApprovedPosts += it.ApprovedCount
		st.ExcellentPosts += it.ExcellentCount
	}

	coords := make([]JdNodeCoord, 0, len(nodeDates))
	for _, c := range nodeDates {
		coords = append(coords, c)
	}
	sort.Slice(coords, func(i, j int) bool {
		return coords[i].StartDate < coords[j].StartDate
	})

	nodes := make([]model.JdCycleNodeSummary, 0, len(coords))
	for _, c := range coords {
		startTime, _ := time.Parse("2006-01-02", c.StartDate)
		summary := model.JdCycleNodeSummary{
			NodeKey:   c.NodeKey,
			NodeIndex: c.NodeIndex,
			Label:     c.LabelString(),
			StartDate: c.StartDate,
			EndDate:   c.EndDate,
			Days:      make([]model.JdDailySheetStat, 0, 3),
		}
		for offset := 0; offset < 3; offset++ {
			dStr := startTime.AddDate(0, 0, offset).Format("2006-01-02")
			if ds, exists := dayMap[dStr]; exists {
				dsCopy := *ds
				dsCopy.DayInNode = offset + 1
				summary.Days = append(summary.Days, dsCopy)
				summary.ImportedDays++
				summary.TotalSkus += dsCopy.TotalSkus
				summary.CollectedSkus += dsCopy.CollectedSkus
				summary.TotalSlots += dsCopy.TotalSlots
				summary.ProducedPosts += dsCopy.ProducedPosts
				summary.ApprovedPosts += dsCopy.ApprovedPosts
				summary.ExcellentPosts += dsCopy.ExcellentPosts
			} else {
				summary.Days = append(summary.Days, model.JdDailySheetStat{
					Date:      dStr,
					DayInNode: offset + 1,
					HasSheet:  false,
				})
			}
		}
		nodes = append(nodes, summary)
	}
	return effectiveAnchor, nodes
}

func (c JdNodeCoord) LabelString() string {
	return c.NodeLabel
}

// ListJdSkuPoolWithItems 查询京东图文 SKU 采集池并聚合每条 SKU 下的成片稿件与产能进度（兼容无日期参数调用）。
func (s *Store) ListJdSkuPoolWithItems(orgID int64, catL1, catL2, catL3, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	return s.ListJdSkuPoolScoped(orgID, "", "", catL1, catL2, catL3, collectStatus, progressFilter, keyword, limit)
}

// ListJdSkuPoolScoped 支持按单日表 (assignDate) 或三天节点 (nodeKey) 过滤京东图文 SKU 采集池，并按 sku_pool_id 精确隔离跨日同 SKU 成片。
func (s *Store) ListJdSkuPoolScoped(orgID int64, assignDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	return s.ListJdSkuPoolRange(orgID, assignDate, "", "", nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword, limit)
}

// ListJdSkuPoolRange 在 ListJdSkuPoolScoped 基础上增加 startDate / endDate 日期闭区间筛选（YYYY-MM-DD），兼容无三级类目的两级分类表。
func (s *Store) ListJdSkuPoolRange(orgID int64, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	return s.ListJdSkuPoolRangeByBiz("graphic", orgID, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword, limit)
}

// ListJdSkuPoolRangeByBiz 支持按业务线（graphic | video）聚合 jd_contents 成片槽位与产能进度，严格按 biz_type 物理隔离商品池。
func (s *Store) ListJdSkuPoolRangeByBiz(bizType string, orgID int64, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	bizType = NormalizeJdSkuBizType(bizType)
	conds := []string{"biz_type = ?"}
	args := []any{bizType}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if v := strings.TrimSpace(assignDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date = ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	if v := strings.TrimSpace(startDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date >= ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	if v := strings.TrimSpace(endDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date <= ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	if v := strings.TrimSpace(catL1); v != "" && v != "ALL" {
		conds = append(conds, "cat_l1 = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(catL2); v != "" && v != "ALL" {
		conds = append(conds, "cat_l2 = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(catL3); v != "" && v != "ALL" {
		conds = append(conds, "(cat_l3 = ? OR (TRIM(cat_l3) = '' AND cat_l2 = ?))")
		args = append(args, v, v)
	}
	if v := strings.TrimSpace(collectStatus); v != "" && v != "ALL" {
		conds = append(conds, "collect_status = ?")
		args = append(args, v)
	} else {
		// 采集失败或累计满 10 次放弃商品从作业列表默认隐藏（仍保留在数据库供工作台统计每日导入/成功/放弃）
		conds = append(conds, "(collect_status <> 'failed' AND (collect_status IN ('success', 'manual') OR collect_attempts < 10))")
	}
	if kw := strings.ToLower(strings.TrimSpace(keyword)); kw != "" {
		like := "%" + kw + "%"
		conds = append(conds, `(LOWER(sku_id) LIKE ? OR LOWER(sku_name) LIKE ? OR LOWER(collected_title) LIKE ? OR LOWER(brand) LIKE ? OR LOWER(cat_l2) LIKE ? OR LOWER(cat_l3) LIKE ?)`)
		args = append(args, like, like, like, like, like, like)
	}

	// 注意：limit 在三天节点及进度过滤后裁剪，避免提前截断对应节点记录；默认将已采就绪商品前置展示
	query := `SELECT ` + jdSkuPoolCols + ` FROM jd_sku_pool WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY assign_date DESC, CASE WHEN collect_status IN ('success', 'manual') THEN 0 ELSE 1 END ASC, id ASC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	effectiveAnchor := s.resolveEffectiveAnchorDateByBiz(bizType, orgID)
	skus := make([]model.JdSkuPoolItem, 0)
	// 建立索引以把无 sku_pool_id 的存量成片唯一映射给最新匹配记录
	latestPoolByOrgSku := make(map[string]int64)
	poolByOrgDateSku := make(map[string]int64)
	for rows.Next() {
		it, sErr := scanJdSkuPoolItem(rows)
		if sErr != nil {
			return nil, sErr
		}
		if strings.TrimSpace(it.AssignDate) == "" {
			it.AssignDate = effectiveAnchor
		}
		coord := ComputeJdThreeDayNode(it.AssignDate, effectiveAnchor)
		it.NodeKey = coord.NodeKey
		it.NodeIndex = coord.NodeIndex
		it.NodeLabel = coord.NodeLabel
		it.NodeRange = coord.NodeRange
		it.DayInNode = coord.DayInNode

		kOrgSku := fmt.Sprintf("%d:%s", it.OrgID, it.SkuID)
		if _, exists := latestPoolByOrgSku[kOrgSku]; !exists {
			latestPoolByOrgSku[kOrgSku] = it.ID
		}
		kDateSku := fmt.Sprintf("%d:%s:%s", it.OrgID, it.AssignDate, it.SkuID)
		if _, exists := poolByOrgDateSku[kDateSku]; !exists {
			poolByOrgDateSku[kDateSku] = it.ID
		}
		skus = append(skus, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	allContents, err := s.ListJdContentsScoped(bizType, "", "", "", "", orgID, 0)
	if err != nil {
		return nil, err
	}
	byPoolID := make(map[int64][]model.JdContentItem)
	for _, ct := range allContents {
		if ct.SkuPoolID > 0 {
			byPoolID[ct.SkuPoolID] = append(byPoolID[ct.SkuPoolID], ct)
			continue
		}
		ns := NormalizeJdSkuID(ct.SkuID)
		if ns == "" {
			continue
		}
		var mappedID int64
		if strings.TrimSpace(ct.AssignDate) != "" {
			mappedID = poolByOrgDateSku[fmt.Sprintf("%d:%s:%s", ct.OrgID, NormalizeJdAssignDate(ct.AssignDate), ns)]
		}
		if mappedID == 0 {
			mappedID = latestPoolByOrgSku[fmt.Sprintf("%d:%s", ct.OrgID, ns)]
		}
		if mappedID > 0 {
			byPoolID[mappedID] = append(byPoolID[mappedID], ct)
		}
	}

	out := make([]model.JdSkuPoolItem, 0, len(skus))
	pf := strings.TrimSpace(progressFilter)
	nk := strings.TrimSpace(nodeKey)
	for i := range skus {
		it := skus[i]
		if nk != "" && nk != "ALL" && it.NodeKey != nk {
			continue
		}
		matched := byPoolID[it.ID]
		sort.SliceStable(matched, func(a, b int) bool {
			sa, sb := matched[a].SlotIndex, matched[b].SlotIndex
			if sa <= 0 {
				sa = 999
			}
			if sb <= 0 {
				sb = 999
			}
			if sa != sb {
				return sa < sb
			}
			return matched[a].ID < matched[b].ID
		})
		it.Items = matched
		it.ProducedCount = len(matched)
		for _, c := range matched {
			switch c.AuditStatus {
			case "approved":
				it.ApprovedCount++
				if c.QualityGrade == "excellent" {
					it.ExcellentCount++
				}
			case "rejected":
				it.RejectedCount++
			default:
				it.PendingCount++
			}
		}

		switch pf {
		case "empty":
			if it.ProducedCount > 0 {
				continue
			}
		case "partial":
			if it.ProducedCount == 0 || it.ProducedCount >= it.MaxCount {
				continue
			}
		case "full":
			if it.ProducedCount < it.MaxCount {
				continue
			}
		case "has_rejected":
			if it.RejectedCount == 0 {
				continue
			}
		case "pending_collect":
			if it.CollectStatus == "success" || it.CollectStatus == "manual" || it.CollectStatus == "failed" || it.CollectAttempts >= MaxJdSkuCollectAttempts {
				continue
			}
		case "collected":
			if (it.CollectStatus != "success" && it.CollectStatus != "manual") || IsJdSkuManualSalvage(it) {
				continue
			}
		case "manual_salvage":
			if (it.CollectStatus != "success" && it.CollectStatus != "manual") || !IsJdSkuManualSalvage(it) {
				continue
			}
		case "risk_or_rejected":
			if it.RejectedCount == 0 && strings.TrimSpace(it.ForbiddenRisk) == "" {
				continue
			}
		}
		out = append(out, it)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ListJdSkuPoolFiltered 在 ListJdSkuPoolRange 基础上支持按技能训练簇 (skillCluster) 过滤（图文池）。
func (s *Store) ListJdSkuPoolFiltered(orgID int64, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, skillCluster, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	return s.ListJdSkuPoolFilteredByBiz("graphic", orgID, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, skillCluster, collectStatus, progressFilter, keyword, limit)
}

// ListJdSkuPoolFilteredByBiz 按业务线（graphic | video）查询 SKU 池并支持技能训练簇过滤。
func (s *Store) ListJdSkuPoolFilteredByBiz(bizType string, orgID int64, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, skillCluster, collectStatus, progressFilter, keyword string, limit int) ([]model.JdSkuPoolItem, error) {
	sc := strings.TrimSpace(skillCluster)
	if sc == "" || sc == "ALL" {
		return s.ListJdSkuPoolRangeByBiz(bizType, orgID, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword, limit)
	}
	items, err := s.ListJdSkuPoolRangeByBiz(bizType, orgID, assignDate, startDate, endDate, nodeKey, catL1, catL2, catL3, collectStatus, progressFilter, keyword, 0)
	if err != nil {
		return nil, err
	}
	out := make([]model.JdSkuPoolItem, 0, len(items))
	for _, it := range items {
		if it.SkillCluster != sc {
			continue
		}
		out = append(out, it)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// ShuffleJdSkuMaxCounts 按三级类目分层构造均衡的 1~5 条配额牌组并做 Fisher-Yates 真乱序洗牌，供多篇灰度测试使用。
func (s *Store) ShuffleJdSkuMaxCounts(
	orgID int64,
	ids []int64,
	assignDate string,
	startDate string,
	endDate string,
	nodeKey string,
	catL1 string,
	skillCluster string,
	catL3 string,
	keyword string,
	minQuota int,
	maxQuota int,
) (int, map[int]int, int, error) {
	if minQuota <= 0 {
		minQuota = 1
	}
	if maxQuota <= 0 {
		maxQuota = 5
	}
	minQuota = ClampJdMaxCount(minQuota)
	maxQuota = ClampJdMaxCount(maxQuota)
	if minQuota > maxQuota {
		minQuota, maxQuota = maxQuota, minQuota
	}

	var targets []model.JdSkuPoolItem
	if len(ids) > 0 {
		all, err := s.ListJdSkuPoolRange(orgID, "", "", "", "", "", "", "", "", "", "", 0)
		if err != nil {
			return 0, nil, 0, err
		}
		want := make(map[int64]bool, len(ids))
		for _, id := range ids {
			if id > 0 {
				want[id] = true
			}
		}
		for _, it := range all {
			if want[it.ID] {
				targets = append(targets, it)
			}
		}
	} else {
		list, err := s.ListJdSkuPoolFiltered(orgID, assignDate, startDate, endDate, nodeKey, catL1, "", catL3, skillCluster, "", "", keyword, 0)
		if err != nil {
			return 0, nil, 0, err
		}
		targets = list
	}
	if len(targets) == 0 {
		return 0, map[int]int{}, 0, nil
	}

	byL3 := make(map[string][]model.JdSkuPoolItem)
	l3Order := make([]string, 0)
	for _, it := range targets {
		eff := strings.TrimSpace(it.CatL3)
		if eff == "" {
			eff = strings.TrimSpace(it.CatL2)
		}
		if _, ok := byL3[eff]; !ok {
			l3Order = append(l3Order, eff)
		}
		byL3[eff] = append(byL3[eff], it)
	}
	sort.Strings(l3Order)

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	span := maxQuota - minQuota + 1
	assigned := make(map[int64]int, len(targets))
	dist := make(map[int]int, span)
	totalSlots := 0

	for _, eff := range l3Order {
		grp := byL3[eff]
		n := len(grp)
		offset := rng.Intn(span)
		deck := make([]int, n)
		for i := 0; i < n; i++ {
			deck[i] = minQuota + (offset+i)%span
		}
		rng.Shuffle(n, func(i, j int) {
			deck[i], deck[j] = deck[j], deck[i]
		})
		for i, it := range grp {
			val := deck[i]
			// 保护已有成片数不被缩减
			if it.ProducedCount > val {
				val = ClampJdMaxCount(it.ProducedCount)
			}
			assigned[it.ID] = val
			dist[val]++
			totalSlots += val
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, nil, 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`UPDATE jd_sku_pool SET max_count = ?, updated_at = ? WHERE id = ?`)
	if err != nil {
		return 0, nil, 0, err
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	updated := 0
	for id, val := range assigned {
		if _, eErr := stmt.Exec(val, now, id); eErr != nil {
			return 0, nil, 0, eErr
		}
		updated++
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, 0, err
	}
	return updated, dist, totalSlots, nil
}

// JdSkuPoolDetailResult 封装单个 SKU 详情及其在采集池中的上下相邻定位信息。
type JdSkuPoolDetailResult struct {
	Item     *model.JdSkuPoolItem `json:"item"`
	PrevID   int64                `json:"prevId"`
	NextID   int64                `json:"nextId"`
	Position int                  `json:"position"`
	Total    int                  `json:"total"`
}

type jdSkuNavEntry struct {
	ID         int64
	OrgID      int64
	SkuID      string
	AssignDate string
	NodeKey    string
}

func (s *Store) listJdSkuPoolNavIndex(orgID int64, assignDate, nodeKey, effectiveAnchor string) ([]jdSkuNavEntry, error) {
	return s.listJdSkuPoolNavIndexByBiz("graphic", orgID, assignDate, nodeKey, effectiveAnchor)
}

func (s *Store) listJdSkuPoolNavIndexByBiz(bizType string, orgID int64, assignDate, nodeKey, effectiveAnchor string) ([]jdSkuNavEntry, error) {
	bizType = NormalizeJdSkuBizType(bizType)
	conds := []string{
		"biz_type = ?",
		"(collect_status <> 'failed' AND (collect_status IN ('success', 'manual') OR collect_attempts < 10))",
	}
	args := []any{bizType}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if v := strings.TrimSpace(assignDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date = ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	query := `SELECT id, org_id, sku_id, assign_date FROM jd_sku_pool WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY assign_date DESC, CASE WHEN collect_status IN ('success', 'manual') THEN 0 ELSE 1 END ASC, id ASC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	nk := strings.TrimSpace(nodeKey)
	out := make([]jdSkuNavEntry, 0, 64)
	for rows.Next() {
		var e jdSkuNavEntry
		if sErr := rows.Scan(&e.ID, &e.OrgID, &e.SkuID, &e.AssignDate); sErr != nil {
			return nil, sErr
		}
		if strings.TrimSpace(e.AssignDate) == "" {
			e.AssignDate = effectiveAnchor
		}
		coord := ComputeJdThreeDayNode(e.AssignDate, effectiveAnchor)
		e.NodeKey = coord.NodeKey
		if nk != "" && nk != "ALL" && e.NodeKey != nk {
			continue
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) listJdContentsForSkuPool(orgID int64, target *model.JdSkuPoolItem, navList []jdSkuNavEntry) ([]model.JdContentItem, error) {
	return s.listJdContentsForSkuPoolByBiz("graphic", orgID, target, navList)
}

func (s *Store) listJdContentsForSkuPoolByBiz(bizType string, orgID int64, target *model.JdSkuPoolItem, navList []jdSkuNavEntry) ([]model.JdContentItem, error) {
	if strings.TrimSpace(bizType) != "video" {
		bizType = "graphic"
	}
	normSKU := NormalizeJdSkuID(target.SkuID)
	conds := []string{"biz_type = ?"}
	args := []any{bizType}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if normSKU != "" {
		conds = append(conds, "(sku_pool_id = ? OR (sku_pool_id = 0 AND sku_id = ?))")
		args = append(args, target.ID, normSKU)
	} else {
		conds = append(conds, "sku_pool_id = ?")
		args = append(args, target.ID)
	}
	query := `SELECT ` + jdCols + ` FROM jd_contents WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY id DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// 计算同 org+sku 的最新池记录 ID 与按日期映射的池记录 ID，仅用于 sku_pool_id==0 的存量稿件归属
	var latestPoolID int64
	poolByDate := make(map[string]int64)
	for _, n := range navList {
		if n.OrgID != target.OrgID || NormalizeJdSkuID(n.SkuID) != normSKU {
			continue
		}
		if latestPoolID == 0 {
			latestPoolID = n.ID
		}
		if _, exists := poolByDate[n.AssignDate]; !exists {
			poolByDate[n.AssignDate] = n.ID
		}
	}

	matched := make([]model.JdContentItem, 0)
	for rows.Next() {
		ct, sErr := scanJdContent(rows)
		if sErr != nil {
			return nil, sErr
		}
		if ct.SkuPoolID == target.ID {
			matched = append(matched, ct)
			continue
		}
		if ct.SkuPoolID > 0 || ct.OrgID != target.OrgID {
			continue
		}
		var mappedID int64
		if strings.TrimSpace(ct.AssignDate) != "" {
			mappedID = poolByDate[NormalizeJdAssignDate(ct.AssignDate)]
		}
		if mappedID == 0 {
			mappedID = latestPoolID
		}
		if mappedID == target.ID {
			matched = append(matched, ct)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(matched, func(a, b int) bool {
		sa, sb := matched[a].SlotIndex, matched[b].SlotIndex
		if sa <= 0 {
			sa = 999
		}
		if sb <= 0 {
			sb = 999
		}
		if sa != sb {
			return sa < sb
		}
		return matched[a].ID < matched[b].ID
	})
	return matched, nil
}

// GetJdSkuPoolWithItems 查询单个 SKU 及其成片槽位与上下条导航 ID；可选 opts[0]=assignDate, opts[1]=nodeKey 锁定上下页导航范围。
// 使用轻量索引列表定位上下条 + 单条主键精确加载，避免每次查看详情时全表扫描与全量 JSON 反序列化。
func (s *Store) GetJdSkuPoolWithItems(orgID, id int64, skuID string, opts ...string) (*JdSkuPoolDetailResult, error) {
	return s.GetJdSkuPoolWithItemsByBiz("graphic", orgID, id, skuID, opts...)
}

// GetJdSkuPoolWithItemsByBiz 支持按业务线（graphic | video）查询单个 SKU 及其成片槽位详情。
func (s *Store) GetJdSkuPoolWithItemsByBiz(bizType string, orgID, id int64, skuID string, opts ...string) (*JdSkuPoolDetailResult, error) {
	bizType = NormalizeJdSkuBizType(bizType)
	var assignDate, nodeKey string
	if len(opts) > 0 {
		assignDate = opts[0]
	}
	if len(opts) > 1 {
		nodeKey = opts[1]
	}
	effectiveAnchor := s.resolveEffectiveAnchorDateByBiz(bizType, orgID)
	navList, err := s.listJdSkuPoolNavIndexByBiz(bizType, orgID, assignDate, nodeKey, effectiveAnchor)
	if err != nil {
		return nil, err
	}
	normSKU := NormalizeJdSkuID(skuID)
	findTarget := func(list []jdSkuNavEntry) int {
		for i := range list {
			if id > 0 && list[i].ID == id {
				return i
			}
			if id <= 0 && normSKU != "" && NormalizeJdSkuID(list[i].SkuID) == normSKU {
				return i
			}
		}
		return -1
	}
	targetIdx := findTarget(navList)
	// 若带日期/节点过滤未命中，回退全局轻量索引查找一次保证直达链接不 404
	if targetIdx < 0 && (assignDate != "" || nodeKey != "") {
		navList, err = s.listJdSkuPoolNavIndexByBiz(bizType, orgID, "", "", effectiveAnchor)
		if err != nil {
			return nil, err
		}
		targetIdx = findTarget(navList)
	}
	if targetIdx < 0 {
		return nil, nil
	}

	targetEntry := navList[targetIdx]
	item, err := s.GetJdSkuPoolItem(targetEntry.ID)
	if err != nil || item == nil || NormalizeJdSkuBizType(item.BizType) != bizType {
		return nil, err
	}
	if strings.TrimSpace(item.AssignDate) == "" {
		item.AssignDate = effectiveAnchor
	}
	coord := ComputeJdThreeDayNode(item.AssignDate, effectiveAnchor)
	item.NodeKey = coord.NodeKey
	item.NodeIndex = coord.NodeIndex
	item.NodeLabel = coord.NodeLabel
	item.NodeRange = coord.NodeRange
	item.DayInNode = coord.DayInNode

	matched, err := s.listJdContentsForSkuPoolByBiz(bizType, orgID, item, navList)
	if err != nil {
		return nil, err
	}
	item.Items = matched
	item.ProducedCount = len(matched)
	for _, c := range matched {
		switch c.AuditStatus {
		case "approved":
			item.ApprovedCount++
			if c.QualityGrade == "excellent" {
				item.ExcellentCount++
			}
		case "rejected":
			item.RejectedCount++
		default:
			item.PendingCount++
		}
	}

	res := &JdSkuPoolDetailResult{
		Item:     item,
		Position: targetIdx + 1,
		Total:    len(navList),
	}
	if targetIdx > 0 {
		res.PrevID = navList[targetIdx-1].ID
	}
	if targetIdx+1 < len(navList) {
		res.NextID = navList[targetIdx+1].ID
	}
	return res, nil
}

// ParseJdSpecText 从京东商详“规格与包装”复制粘贴文本中解析结构化键值对（支持制表符、全角/半角冒号与分号）。
func ParseJdSpecText(raw string) map[string]string {
	out := make(map[string]string)
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		segments := []string{line}
		if !strings.Contains(line, "\t") && strings.Contains(line, "；") {
			segments = strings.Split(line, "；")
		}
		for _, seg := range segments {
			seg = strings.TrimSpace(seg)
			if seg == "" {
				continue
			}
			var k, v string
			switch {
			case strings.Contains(seg, "\t"):
				parts := strings.SplitN(seg, "\t", 2)
				k, v = parts[0], parts[1]
			case strings.Contains(seg, "："):
				parts := strings.SplitN(seg, "：", 2)
				k, v = parts[0], parts[1]
			case strings.Contains(seg, ":"):
				parts := strings.SplitN(seg, ":", 2)
				k, v = parts[0], parts[1]
			default:
				continue
			}
			k = strings.TrimSpace(strings.Trim(k, "•·- "))
			v = strings.TrimSpace(strings.Trim(v, "\t "))
			if k == "" || v == "" || len([]rune(k)) > 32 || len([]rune(v)) > 200 {
				continue
			}
			out[k] = v
		}
	}
	return out
}

// JdWanbangConfig 保存于 biz_rule_configs(biz_line="jd_graphic_wanbang") 中的服务端采集凭据
type JdWanbangConfig struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
	UpdatedBy string `json:"updatedBy"`
	UpdatedAt int64  `json:"updatedAt"`
}

const jdWanbangConfigKey = "jd_graphic_wanbang"

func (s *Store) GetJdWanbangConfig() (JdWanbangConfig, error) {
	var cfg JdWanbangConfig
	var rawJSON, updatedBy string
	var updatedAt int64
	err := s.db.QueryRow(`SELECT config_json, updated_by, updated_at FROM biz_rule_configs WHERE biz_line = ?`, jdWanbangConfigKey).Scan(&rawJSON, &updatedBy, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return cfg, nil
		}
		return cfg, err
	}
	_ = json.Unmarshal([]byte(rawJSON), &cfg)
	cfg.UpdatedBy = updatedBy
	cfg.UpdatedAt = updatedAt
	return cfg, nil
}

func (s *Store) SaveJdWanbangConfig(cfg JdWanbangConfig) error {
	now := time.Now().UnixMilli()
	cfg.UpdatedAt = now
	rawBytes, _ := json.Marshal(cfg)
	_, err := s.db.Exec(`
		INSERT INTO biz_rule_configs (biz_line, config_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(biz_line) DO UPDATE SET
			config_json = excluded.config_json,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		jdWanbangConfigKey, string(rawBytes), strings.TrimSpace(cfg.UpdatedBy), now,
	)
	return err
}

// JdScheduleConfig 保存京东图文排期三天节点起始基准日（biz_line="jd_graphic_schedule"）
type JdScheduleConfig struct {
	AnchorDate string `json:"anchorDate"`
	UpdatedBy  string `json:"updatedBy"`
	UpdatedAt  int64  `json:"updatedAt"`
}

const jdScheduleConfigKey = "jd_graphic_schedule"

func (s *Store) GetJdScheduleConfig() (JdScheduleConfig, error) {
	var cfg JdScheduleConfig
	var rawJSON, updatedBy string
	var updatedAt int64
	err := s.db.QueryRow(`SELECT config_json, updated_by, updated_at FROM biz_rule_configs WHERE biz_line = ?`, jdScheduleConfigKey).Scan(&rawJSON, &updatedBy, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return cfg, nil
		}
		return cfg, err
	}
	_ = json.Unmarshal([]byte(rawJSON), &cfg)
	cfg.UpdatedBy = updatedBy
	cfg.UpdatedAt = updatedAt
	return cfg, nil
}

func (s *Store) SaveJdScheduleConfig(cfg JdScheduleConfig) error {
	now := time.Now().UnixMilli()
	cfg.UpdatedAt = now
	if strings.TrimSpace(cfg.AnchorDate) != "" {
		cfg.AnchorDate = NormalizeJdAssignDate(cfg.AnchorDate)
	}
	rawBytes, _ := json.Marshal(cfg)
	_, err := s.db.Exec(`
		INSERT INTO biz_rule_configs (biz_line, config_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(biz_line) DO UPDATE SET
			config_json = excluded.config_json,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		jdScheduleConfigKey, string(rawBytes), strings.TrimSpace(cfg.UpdatedBy), now,
	)
	return err
}

// JdDemoPruneResult 记录测试 Demo 商品池裁剪与清理结果。
type JdDemoPruneResult struct {
	DeletedExcessSuccess int `json:"deletedExcessSuccess"`
	DeletedPending       int `json:"deletedPending"`
	DeletedFailed        int `json:"deletedFailed"`
	RemainingSuccess     int `json:"remainingSuccess"`
	RemainingPending     int `json:"remainingPending"`
	CategoriesCount      int `json:"categoriesCount"`
}

func jdPoolItemEffectiveL3(it model.JdSkuPoolItem) string {
	if v := strings.TrimSpace(it.CatL3); v != "" {
		return v
	}
	return strings.TrimSpace(it.CatL2)
}

func jdPoolItemHasImages(it model.JdSkuPoolItem) bool {
	return strings.TrimSpace(it.CoverURL) != "" || len(it.MainImages) > 0 || len(it.SkuImages) > 0
}

func (s *Store) deleteJdSkuPoolIDsTx(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const chunkSize = 400
	for start := 0; start < len(ids); start += chunkSize {
		end := start + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}
		q := `DELETE FROM jd_sku_pool WHERE id IN (` + strings.Join(placeholders, ",") + `)`
		if _, err := tx.Exec(q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PruneJdSkuDemoPool 按三级类目裁减测试 Demo 数据池：
// 1. 保留每类至多 maxPerCategory 条有效已采有图商品（且无条件保护已有成片的记录）；
// 2. 彻底物理清理 failed 及无图伪成功记录；
// 3. 若 deletePending 为 true，清零全表 pending；否则按 pendingBufferByL3 保留各桶替补候选上限。
func (s *Store) PruneJdSkuDemoPool(orgID int64, maxPerCategory int, deletePending bool, pendingBufferByL3 map[string]int) (JdDemoPruneResult, error) {
	var res JdDemoPruneResult
	if maxPerCategory <= 0 {
		maxPerCategory = 100
	}

	protectedIDs := make(map[int64]bool)
	cRows, cErr := s.db.Query(`SELECT DISTINCT sku_pool_id FROM jd_contents WHERE sku_pool_id > 0`)
	if cErr == nil {
		for cRows.Next() {
			var pid int64
			if scanErr := cRows.Scan(&pid); scanErr == nil && pid > 0 {
				protectedIDs[pid] = true
			}
		}
		cRows.Close()
	}

	cond := "biz_type = 'graphic'"
	var args []any
	if orgID > 0 {
		cond += " AND org_id = ?"
		args = append(args, orgID)
	}
	rows, err := s.db.Query(`SELECT `+jdSkuPoolCols+` FROM jd_sku_pool WHERE `+cond+` ORDER BY id ASC`, args...)
	if err != nil {
		return res, err
	}
	var all []model.JdSkuPoolItem
	for rows.Next() {
		it, sErr := scanJdSkuPoolItem(rows)
		if sErr != nil {
			rows.Close()
			return res, sErr
		}
		all = append(all, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	type catGroup struct {
		succ []model.JdSkuPoolItem
		pend []model.JdSkuPoolItem
		fail []model.JdSkuPoolItem
	}
	groups := make(map[string]*catGroup)
	for _, it := range all {
		eff := jdPoolItemEffectiveL3(it)
		g := groups[eff]
		if g == nil {
			g = &catGroup{}
			groups[eff] = g
		}
		isSuccess := it.CollectStatus == "success" || it.CollectStatus == "manual"
		switch {
		case isSuccess && jdPoolItemHasImages(it):
			g.succ = append(g.succ, it)
		case it.CollectStatus == "failed" || isSuccess:
			// 无图成功或采集失败均归入清理列表
			g.fail = append(g.fail, it)
		default:
			g.pend = append(g.pend, it)
		}
	}

	var toDelete []int64
	activeCats := make(map[string]bool)

	for eff, g := range groups {
		// 有效成功有图商品按已有成片保护 -> ID ASC 排序，截断保留至多 maxPerCategory 条
		sort.SliceStable(g.succ, func(i, j int) bool {
			pi := protectedIDs[g.succ[i].ID]
			pj := protectedIDs[g.succ[j].ID]
			if pi != pj {
				return pi
			}
			return g.succ[i].ID < g.succ[j].ID
		})
		keptSucc := 0
		for _, it := range g.succ {
			if keptSucc < maxPerCategory || protectedIDs[it.ID] {
				keptSucc++
				res.RemainingSuccess++
				activeCats[eff] = true
			} else {
				toDelete = append(toDelete, it.ID)
				res.DeletedExcessSuccess++
			}
		}

		// 失败 / 无图伪成功记录：未关联成片则全部删净
		for _, it := range g.fail {
			if protectedIDs[it.ID] {
				res.RemainingSuccess++
				activeCats[eff] = true
				continue
			}
			toDelete = append(toDelete, it.ID)
			res.DeletedFailed++
		}

		// pending 候选记录
		sort.Slice(g.pend, func(i, j int) bool {
			return g.pend[i].ID < g.pend[j].ID
		})
		bufCap := 0
		if !deletePending && pendingBufferByL3 != nil {
			bufCap = pendingBufferByL3[eff]
		}
		keptPend := 0
		for _, it := range g.pend {
			if protectedIDs[it.ID] {
				keptPend++
				res.RemainingPending++
				activeCats[eff] = true
				continue
			}
			if !deletePending && keptPend < bufCap {
				keptPend++
				res.RemainingPending++
				activeCats[eff] = true
			} else {
				toDelete = append(toDelete, it.ID)
				res.DeletedPending++
			}
		}
	}
	res.CategoriesCount = len(activeCats)

	if err := s.deleteJdSkuPoolIDsTx(toDelete); err != nil {
		return res, err
	}
	return res, nil
}

// DeletePendingAndFailedByCatL3 物理删除指定有效三级类目下所有未成功且未关联成片的待采/失败 SKU。
func (s *Store) DeletePendingAndFailedByCatL3(orgID int64, catL3 string) (int64, error) {
	cat := strings.TrimSpace(catL3)
	if cat == "" {
		return 0, nil
	}
	conds := []string{
		"biz_type = 'graphic'",
		"(TRIM(cat_l3) = ? OR (TRIM(cat_l3) = '' AND TRIM(cat_l2) = ?))",
		"collect_status NOT IN ('success', 'manual')",
		"id NOT IN (SELECT DISTINCT sku_pool_id FROM jd_contents WHERE sku_pool_id > 0)",
	}
	args := []any{cat, cat}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	result, err := s.db.Exec(`DELETE FROM jd_sku_pool WHERE `+strings.Join(conds, " AND "), args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

var jdCollectAttemptSuffixRe = regexp.MustCompile(`（(?:累计采集|已采集)[^）]*）$`)

func stripCollectAttemptSuffix(msg string) string {
	clean := strings.TrimSpace(msg)
	for {
		trimmed := strings.TrimSpace(jdCollectAttemptSuffixRe.ReplaceAllString(clean, ""))
		if trimmed == clean {
			break
		}
		clean = trimmed
	}
	if clean == "" {
		return "采集失败"
	}
	return clean
}

// RecordJdSkuCollectFailure 累加单个 SKU 采集失败次数；累计达 MaxJdSkuCollectAttempts (10) 次后永久标为 failed 并移出待采池。
func (s *Store) RecordJdSkuCollectFailure(id int64, deltaAttempts int, rawErr string) (totalAttempts int, abandoned bool, formattedErr string, err error) {
	if id <= 0 {
		return 0, false, strings.TrimSpace(rawErr), errors.New("无效的 SKU 记录 ID")
	}
	if deltaAttempts <= 0 {
		deltaAttempts = 1
	}
	var prevAttempts int
	var prevStatus string
	if qErr := s.db.QueryRow(`SELECT collect_attempts, collect_status FROM jd_sku_pool WHERE id = ?`, id).Scan(&prevAttempts, &prevStatus); qErr != nil {
		return 0, false, strings.TrimSpace(rawErr), qErr
	}
	if prevAttempts < 0 {
		prevAttempts = 0
	}
	totalAttempts = prevAttempts + deltaAttempts
	cleanErr := stripCollectAttemptSuffix(rawErr)
	now := time.Now().UnixMilli()

	if totalAttempts >= MaxJdSkuCollectAttempts {
		abandoned = true
		formattedErr = fmt.Sprintf("%s（累计采集 %d 次均失败，已自动放弃采集）", cleanErr, totalAttempts)
		_, err = s.db.Exec(
			`UPDATE jd_sku_pool SET collect_status = 'failed', collect_attempts = ?, collect_error = ?, updated_at = ? WHERE id = ?`,
			totalAttempts, formattedErr, now, id,
		)
		return totalAttempts, abandoned, formattedErr, err
	}

	formattedErr = fmt.Sprintf("%s（累计采集失败 %d/%d 次）", cleanErr, totalAttempts, MaxJdSkuCollectAttempts)
	nextStatus := prevStatus
	if nextStatus != "success" && nextStatus != "manual" {
		nextStatus = "pending"
	}
	_, err = s.db.Exec(
		`UPDATE jd_sku_pool SET collect_status = ?, collect_attempts = ?, collect_error = ?, updated_at = ? WHERE id = ?`,
		nextStatus, totalAttempts, formattedErr, now, id,
	)
	return totalAttempts, false, formattedErr, err
}

// CountAbandonedJdSkusScoped 统计当前作用域下因采集失败（含累计满 10 次自动放弃）被移出图文待采池的商品数。
func (s *Store) CountAbandonedJdSkusScoped(orgID int64, assignDate, startDate, endDate string) int {
	return s.CountAbandonedJdSkusScopedByBiz("graphic", orgID, assignDate, startDate, endDate)
}

// CountAbandonedJdSkusScopedByBiz 按业务线（graphic | video）统计放弃采集的 SKU 数量。
func (s *Store) CountAbandonedJdSkusScopedByBiz(bizType string, orgID int64, assignDate, startDate, endDate string) int {
	bizType = NormalizeJdSkuBizType(bizType)
	conds := []string{
		"biz_type = ?",
		"(collect_status = 'failed' OR (collect_status NOT IN ('success', 'manual') AND collect_attempts >= 10))",
	}
	args := []any{bizType}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if v := strings.TrimSpace(assignDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date = ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	if v := strings.TrimSpace(startDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date >= ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	if v := strings.TrimSpace(endDate); v != "" && v != "ALL" {
		conds = append(conds, "assign_date <= ?")
		args = append(args, NormalizeJdAssignDate(v))
	}
	var cnt int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_sku_pool WHERE `+strings.Join(conds, " AND "), args...).Scan(&cnt)
	return cnt
}
