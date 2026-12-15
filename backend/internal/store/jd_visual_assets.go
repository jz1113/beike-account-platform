package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const jdVisualStatsCacheTTL = 45 * time.Second

type jdVisualStatsCacheEntry struct {
	stats        model.JdVisualAssetStats
	usageSummary JdVisualAssetUsageSummary
	expiresAt    time.Time
}

// InvalidateJdVisualAssetStatsCache 清空视觉资产全表聚合统计与使用频次缓存。
func (s *Store) InvalidateJdVisualAssetStatsCache() {
	if s == nil {
		return
	}
	s.visualStatsMu.Lock()
	s.visualStatsCache = nil
	s.visualStatsMu.Unlock()
}

var visualFocalLengthRe = regexp.MustCompile(`(?i)\b\d{2,3}mm\b`)

const jdVisualAssetCols = `
	id, asset_uid, asset_kind, slot, cat_l3, product_mode, gender,
	has_back_pose, prompt_text, meta_json, file_path, file_url,
	source_batch, enabled, created_at, updated_at
`

// JdVisualAssetsDir 返回系统托管视觉资产文件根目录（<DataDir>/jd_visual_assets）。
func (s *Store) JdVisualAssetsDir() string {
	base := strings.TrimSpace(s.DataDir())
	if base == "" {
		base = "./data/uploads"
	}
	return filepath.Join(base, "jd_visual_assets")
}

// JdVisualAssetsSnapshotPath 返回系统实时视觉资产快照路径（<DataDir>/jd_visual_assets/index_snapshot.json）。
func (s *Store) JdVisualAssetsSnapshotPath() string {
	return filepath.Join(s.JdVisualAssetsDir(), "index_snapshot.json")
}

func scanJdVisualAsset(scanner interface{ Scan(dest ...any) error }) (model.JdVisualAssetItem, error) {
	var it model.JdVisualAssetItem
	var hasBack, enabled int
	err := scanner.Scan(
		&it.ID,
		&it.AssetUID,
		&it.AssetKind,
		&it.Slot,
		&it.CatL3,
		&it.ProductMode,
		&it.Gender,
		&hasBack,
		&it.PromptText,
		&it.MetaJSON,
		&it.FilePath,
		&it.FileURL,
		&it.SourceBatch,
		&enabled,
		&it.CreatedAt,
		&it.UpdatedAt,
	)
	if err != nil {
		return it, err
	}
	it.HasBackPose = hasBack != 0
	it.Enabled = enabled != 0
	if strings.TrimSpace(it.MetaJSON) == "" {
		it.MetaJSON = "{}"
	}
	hydrateJdVisualAssetDerivedFields(&it)
	return it, nil
}

func parseJdVisualViewIndex(raw any, uid string) int {
	switch v := raw.(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if v > 0 {
			return int(v)
		}
	case string:
		s := strings.ToUpper(strings.TrimSpace(v))
		s = strings.TrimPrefix(s, "V")
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	lowUID := strings.ToLower(strings.TrimSpace(uid))
	for _, sep := range []string{"_v", "-v"} {
		if idx := strings.LastIndex(lowUID, sep); idx >= 0 {
			tail := lowUID[idx+len(sep):]
			if n, err := strconv.Atoi(tail); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func hydrateJdVisualAssetDerivedFields(it *model.JdVisualAssetItem) {
	if it == nil || strings.TrimSpace(it.MetaJSON) == "" || it.MetaJSON == "{}" {
		return
	}
	var meta map[string]any
	if json.Unmarshal([]byte(it.MetaJSON), &meta) != nil || len(meta) == 0 {
		return
	}
	if title := jsonMapString(meta, "title"); title != "" {
		it.Title = title
	} else if rule, ok := meta["rule"].(map[string]any); ok {
		if t := jsonMapString(rule, "title"); t != "" {
			it.Title = t
		} else if lbl := jsonMapString(rule, "label"); lbl != "" {
			it.Title = lbl
		}
	}
	if strings.TrimSpace(it.CatL3) == "" {
		if c := jsonMapString(meta, "cat_l3"); c != "" {
			it.CatL3 = c
		} else if rule, ok := meta["rule"].(map[string]any); ok {
			if c := jsonMapString(rule, "cat_l3"); c != "" {
				it.CatL3 = c
			}
		}
	}
	if bz := jsonMapString(meta, "body_zone"); bz != "" {
		it.BodyZone = bz
	} else if rule, ok := meta["rule"].(map[string]any); ok {
		if rbz := jsonMapString(rule, "body_zone"); rbz != "" {
			it.BodyZone = rbz
		}
	}
	if strings.TrimSpace(it.BodyZone) == "" && it.ProductMode == "object" {
		it.BodyZone = "object"
	}
	if ss := jsonMapString(meta, "shot_scale"); ss != "" {
		it.ShotScale = ss
	}
	if ag := jsonMapString(meta, "age_group"); ag != "" {
		it.AgeGroup = ag
	}
	if sg := jsonMapString(meta, "scene_group_id"); sg != "" {
		it.SceneGroupID = sg
	}
	if vi := parseJdVisualViewIndex(meta["view_index"], it.AssetUID); vi > 0 {
		it.ViewIndex = vi
	}
	if lt := jsonMapString(meta, "lighting_tag"); lt != "" {
		it.LightingTag = lt
	}
	if ev := jsonMapString(meta, "env_variant"); ev != "" {
		it.EnvVariant = ev
	}
	if po, ok := meta["prompt_only"].(bool); ok {
		it.PromptOnly = po
	}
	if pp := jsonMapString(meta, "pose_pool"); pp != "" {
		it.PosePool = strings.ToUpper(pp)
	}
	if it.AssetKind == model.JdVisualAssetKindPoseSingle && it.PosePool == "" {
		it.PosePool = derivePosePoolFallback(it, meta)
	}
	if pc := jsonMapString(meta, "pose_category"); pc != "" {
		it.PoseCategory = strings.ToLower(pc)
	}
	if it.AssetKind == model.JdVisualAssetKindPoseSingle && it.PoseCategory == "" {
		it.PoseCategory = derivePoseCategoryFallback(it, meta)
	}
	if su := jsonMapString(meta, "scene_usage"); su != "" {
		it.SceneUsage = strings.ToLower(su)
	}
	if ct := jsonMapString(meta, "carrier_type"); ct != "" {
		it.CarrierType = strings.ToLower(ct)
	}
	if se := jsonMapString(meta, "space_env"); se != "" {
		it.SpaceEnv = strings.ToLower(se)
	}
	if st := jsonMapString(meta, "season_tag"); st != "" {
		it.SeasonTag = strings.ToLower(st)
	}
	if cl1 := jsonMapString(meta, "cat_l1"); cl1 != "" {
		it.CatL1 = cl1
	}
	if cl2 := jsonMapString(meta, "cat_l2"); cl2 != "" {
		it.CatL2 = cl2
	}
	if at := strings.ToUpper(jsonMapString(meta, "aesthetic_tier")); at != "" {
		it.AestheticTier = at
	}
	if ss := strings.ToLower(jsonMapString(meta, "scene_style")); ss != "" {
		it.SceneStyle = ss
	}
	if it.AssetKind == model.JdVisualAssetKindEnvSheet {
		if it.SceneUsage == "" {
			if strings.EqualFold(it.ProductMode, "object") {
				it.SceneUsage = "still"
			} else {
				it.SceneUsage = "human"
			}
		}
		if it.CarrierType == "" {
			it.CarrierType = deriveCarrierTypeFallback(it, meta)
		}
		if it.SpaceEnv == "" {
			if jsonMapBool(meta, "is_indoor") {
				it.SpaceEnv = "indoor"
			} else {
				it.SpaceEnv = "outdoor"
			}
		}
		if it.SeasonTag == "" {
			it.SeasonTag = "all_season"
		}
	}
	it.AssetStatus = strings.ToLower(jsonMapString(meta, "asset_status"))
	if it.AssetStatus != "needs_adjust" {
		it.AssetStatus = "active"
	}
	it.AdjustNote = jsonMapString(meta, "adjust_note")
	it.PassCount = int(jsonMapFloat(meta, "pass_count"))
	it.ExcellentCount = int(jsonMapFloat(meta, "excellent_count"))
	it.RejectCount = int(jsonMapFloat(meta, "reject_count"))
	it.SingleDeleteCount = int(jsonMapFloat(meta, "single_delete_count"))
	if it.AssetKind == model.JdVisualAssetKindSceneRecipe {
		it.PromptOnly = true
		rt, _ := meta["routing_tags"].(map[string]any)
		pickTag := func(key string) string {
			if v := jsonMapString(meta, key); v != "" {
				return v
			}
			if rt != nil {
				return jsonMapString(rt, key)
			}
			return ""
		}
		if v := strings.ToLower(pickTag("category_domain")); v != "" {
			it.CategoryDomain = v
		}
		if v := strings.ToLower(pickTag("presence_mode")); v != "" {
			it.PresenceMode = v
		} else if strings.EqualFold(pickTag("subject_mode"), "flatlay") || strings.EqualFold(it.ProductMode, "object") {
			it.PresenceMode = "no_person"
		} else {
			it.PresenceMode = "with_person"
		}
		if v := strings.ToLower(pickTag("age_group")); v != "" {
			it.AgeGroup = v
		}
		if v := strings.ToLower(pickTag("subject_mode")); v != "" {
			it.SubjectMode = v
		}
		if v := strings.ToLower(pickTag("gender")); v != "" && strings.TrimSpace(it.Gender) == "" {
			it.Gender = v
		}
		if v := strings.ToLower(pickTag("silhouette_fit")); v != "" {
			it.SilhouetteFit = v
		}
		if v := strings.ToLower(pickTag("collar_hood_required")); v != "" {
			it.CollarHoodRequired = v
		}
		if v := strings.TrimSpace(pickTag("cat_l1")); v != "" {
			it.CatL1 = v
		}
		if v := strings.TrimSpace(pickTag("cat_l2")); v != "" {
			it.CatL2 = v
		}
		if v := strings.TrimSpace(pickTag("scene_category")); v != "" {
			it.SceneCategory = v
		}
		if v := strings.ToLower(pickTag("style_cluster")); v != "" {
			it.StyleCluster = v
		}
		if v := strings.ToLower(pickTag("sensor_preset")); v != "" {
			it.SensorPreset = v
		}
		if v := strings.ToLower(pickTag("tone_key")); v != "" {
			it.ToneKey = v
		} else if cd, ok := meta["color_dna"].(map[string]any); ok {
			if tv := strings.ToLower(jsonMapString(cd, "tone_key")); tv != "" {
				it.ToneKey = tv
			}
		}
		if v := strings.ToLower(pickTag("season_tag")); v != "" {
			switch v {
			case "冬季", "autumn_winter":
				it.SeasonTag = "winter"
			case "春秋":
				it.SeasonTag = "spring_autumn"
			case "夏季", "spring_summer":
				it.SeasonTag = "summer"
			case "四季通用":
				it.SeasonTag = "all_season"
			default:
				it.SeasonTag = v
			}
		}
		if score := int(jsonMapFloat(meta, "aesthetic_score")); score > 0 {
			it.AestheticScore = score
		}
		qaMap, _ := meta["qa_stats"].(map[string]any)
		if qaMap != nil {
			it.QAPassCount = int(jsonMapFloat(qaMap, "qa_pass_count"))
			it.QAWarnCount = int(jsonMapFloat(qaMap, "qa_warn_count"))
			it.QAFailCount = int(jsonMapFloat(qaMap, "qa_fail_count"))
			it.QAPassRate = jsonMapFloat(qaMap, "qa_pass_rate")
			it.EffectiveWeight = jsonMapFloat(qaMap, "effective_weight")
		} else {
			it.QAPassCount = int(jsonMapFloat(meta, "qa_pass_count"))
			it.QAWarnCount = int(jsonMapFloat(meta, "qa_warn_count"))
			it.QAFailCount = int(jsonMapFloat(meta, "qa_fail_count"))
			it.QAPassRate = jsonMapFloat(meta, "qa_pass_rate")
			it.EffectiveWeight = jsonMapFloat(meta, "effective_weight")
		}
		if it.QAPassRate <= 0 {
			it.QAPassRate = 0.80
		}
		if it.EffectiveWeight <= 0 {
			it.EffectiveWeight = 1.0
		}
		if esa, okESA := meta["empty_scene_assets"].(map[string]any); okESA {
			gridURL := strings.TrimSpace(jsonMapString(esa, "grid_file_url"))
			gridPath := strings.TrimSpace(jsonMapString(esa, "grid_file_path"))
			if gridURL == "" {
				gridURL = strings.TrimSpace(it.FileURL)
			}
			if gridPath == "" {
				gridPath = strings.TrimSpace(it.FilePath)
			}
			statusReady := strings.EqualFold(strings.TrimSpace(jsonMapString(esa, "status")), "ready")
			if (statusReady || gridURL != "" || gridPath != "") && (gridURL != "" || gridPath != "") {
				it.HasEmptyScene = true
				it.PromptOnly = false
			}
			if rawPanels, okP := esa["panel_file_urls"].([]any); okP && len(rawPanels) > 0 {
				urls := make([]string, 0, len(rawPanels))
				for _, rp := range rawPanels {
					if s := strings.TrimSpace(fmt.Sprintf("%v", rp)); s != "" && s != "<nil>" {
						urls = append(urls, s)
					}
				}
				it.EmptyPanelURLs = urls
			}
		} else if strings.TrimSpace(it.FileURL) != "" || strings.TrimSpace(it.FilePath) != "" {
			it.HasEmptyScene = true
			it.PromptOnly = false
		}
	}
	if it.AssetKind == model.JdVisualAssetKindPersonaCard {
		pm := strings.ToLower(strings.TrimSpace(jsonMapString(meta, "persona_mode")))
		if pm == "" {
			if !jsonMapBool(meta, "prompt_only") && (strings.TrimSpace(it.FileURL) != "" || strings.TrimSpace(it.FilePath) != "") {
				pm = "multiview_16x9"
			} else {
				pm = "prompt_only"
			}
		}
		it.PersonaMode = pm
		if pm == "multiview_16x9" && (strings.TrimSpace(it.FileURL) != "" || strings.TrimSpace(it.FilePath) != "") {
			it.PromptOnly = false
		}
		if bo := strings.TrimSpace(jsonMapString(meta, "base_outfit_cn")); bo != "" {
			it.BaseOutfitCN = bo
		}
		if rawST, okST := meta["season_tags"].([]any); okST && len(rawST) > 0 {
			tags := make([]string, 0, len(rawST))
			for _, st := range rawST {
				if sv := strings.TrimSpace(fmt.Sprintf("%v", st)); sv != "" && sv != "<nil>" {
					tags = append(tags, sv)
				}
			}
			it.SeasonTags = tags
		}
	}
}

func derivePosePoolFallback(it *model.JdVisualAssetItem, meta map[string]any) string {
	if strings.EqualFold(it.ProductMode, "object") || strings.EqualFold(it.BodyZone, "object") {
		txt := strings.ToLower(it.Title + " " + it.PromptText)
		if strings.Contains(txt, "鞋") || strings.Contains(txt, "靴") {
			return "STILL_PAIR"
		}
		return "STILL_ITEM"
	}
	ss := strings.ToUpper(strings.TrimSpace(it.ShotScale))
	if strings.EqualFold(it.BodyZone, "footwear") || ss == "LOW_ANGLE_SHOE" {
		return "WEAR_FOOT"
	}
	if !strings.EqualFold(it.BodyZone, "lower_body") &&
		(strings.EqualFold(it.Slot, "HALF_BODY") || ss == "CHEST_HALF" || ss == "HEAD_CLOSEUP" || ss == "MACRO_DETAIL" || ss == "HAND_DETAIL") {
		return "WEAR_UPPER"
	}
	return "WEAR_FULL"
}

func derivePoseCategoryFallback(it *model.JdVisualAssetItem, meta map[string]any) string {
	placement := strings.ToLower(jsonMapString(meta, "placement"))
	if placement == "floor_stand" {
		return "floor_layout"
	}
	pp := strings.ToUpper(strings.TrimSpace(it.PosePool))
	if strings.EqualFold(it.ProductMode, "object") || strings.EqualFold(it.BodyZone, "object") || pp == "STILL_PAIR" || pp == "STILL_ITEM" {
		return "still_layout"
	}
	ss := strings.ToUpper(strings.TrimSpace(it.ShotScale))
	if reqSeat, ok := meta["requires_seating"].(bool); (ok && reqSeat) || ss == "SEATED_FULL" || placement == "wear_seat" || strings.EqualFold(it.Slot, "DYNAMIC_SEATED") {
		return "human_seated"
	}
	if strings.EqualFold(it.BodyZone, "footwear") || pp == "WEAR_FOOT" || ss == "LOW_ANGLE_SHOE" {
		return "footwear_legs"
	}
	if ss == "MACRO_DETAIL" && !strings.EqualFold(it.ProductMode, "object") {
		return "detail_closeup"
	}
	if pp == "WEAR_UPPER" ||
		(!strings.EqualFold(it.BodyZone, "lower_body") &&
			(strings.EqualFold(it.Slot, "HALF_BODY") || ss == "CHEST_HALF" || ss == "UPPER_BODY" || ss == "HALF_BODY" || ss == "WAIST_UP" || ss == "HEAD_CLOSEUP" || ss == "HAND_DETAIL")) {
		return "human_upper"
	}
	return "human_full"
}

func deriveCarrierTypeFallback(it *model.JdVisualAssetItem, meta map[string]any) string {
	placement := strings.ToLower(jsonMapString(meta, "placement"))
	if placement == "floor_stand" {
		return "floor_surface"
	}
	if strings.EqualFold(it.SceneUsage, "still") || strings.EqualFold(it.ProductMode, "object") || placement == "flatlay" {
		return "tabletop"
	}
	return "human_space"
}

func unmarshalVisualMeta(metaJSON string) map[string]any {
	if strings.TrimSpace(metaJSON) == "" || metaJSON == "{}" {
		return nil
	}
	var meta map[string]any
	if json.Unmarshal([]byte(metaJSON), &meta) != nil {
		return nil
	}
	return meta
}

func normalizeVisualGenderToken(raw string) string {
	g := strings.ToLower(strings.TrimSpace(raw))
	switch g {
	case "男", "male", "m", "man", "men":
		return "male"
	case "女", "female", "f", "woman", "women":
		return "female"
	case "通用", "unisex", "u":
		return "unisex"
	case "all":
		return "all"
	default:
		return g
	}
}

func normalizeVisualAgeGroupToken(raw string) string {
	a := strings.ToLower(strings.TrimSpace(raw))
	switch a {
	case "young_adult", "young", "youth_adult", "青年":
		return "young_adult"
	case "middle_aged", "middle", "senior", "dad", "mom", "中老年", "中年":
		return "middle_aged"
	case "youth", "teen", "teenager", "kids", "kid", "大童", "青少年":
		return "youth"
	case "all", "通用":
		return "all"
	default:
		return a
	}
}

func jdVisualAssetMatchesBodyZone(it model.JdVisualAssetItem, targetZone string) bool {
	tz := strings.ToLower(strings.TrimSpace(targetZone))
	if tz == "" || tz == "all" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(it.BodyZone), tz) {
		return true
	}
	// 已明确绑定单一部位的穿搭色卡（非通用基础），不再回落 zone_overrides 造成“搜鞋出上衣卡”
	if strings.EqualFold(strings.TrimSpace(it.AssetKind), model.JdVisualAssetKindColorHarmony) {
		if bz := strings.TrimSpace(it.BodyZone); bz != "" && !strings.EqualFold(bz, "all") {
			return false
		}
	}
	if tz == "object" && strings.EqualFold(strings.TrimSpace(it.ProductMode), "object") {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		for _, arrKey := range []string{"suitable_zones", "body_zones"} {
			if sz, ok := meta[arrKey].([]any); ok {
				for _, item := range sz {
					if s, ok2 := item.(string); ok2 && strings.EqualFold(strings.TrimSpace(s), tz) {
						return true
					}
				}
			}
		}
		if zo, ok := meta["zone_overrides"].(map[string]any); ok {
			for k := range zo {
				if strings.EqualFold(strings.TrimSpace(k), tz) {
					return true
				}
			}
		}
	}
	return false
}

func jdVisualAssetMatchesShotScale(it model.JdVisualAssetItem, targetScale string) bool {
	ts := strings.ToUpper(strings.TrimSpace(targetScale))
	if ts == "" || ts == "ALL" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(it.ShotScale), ts) || strings.EqualFold(strings.TrimSpace(it.Slot), ts) {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		for _, arrKey := range []string{"shot_scales", "suitable_scales"} {
			if arr, ok := meta[arrKey].([]any); ok {
				for _, item := range arr {
					if s, ok2 := item.(string); ok2 && strings.EqualFold(strings.TrimSpace(s), ts) {
						return true
					}
				}
			}
		}
	}
	return false
}

func jdVisualAssetMatchesGender(it model.JdVisualAssetItem, targetGender string) bool {
	tg := normalizeVisualGenderToken(targetGender)
	if tg == "" || tg == "all" {
		return true
	}
	ig := normalizeVisualGenderToken(it.Gender)
	if tg == "none" {
		return ig == "none" || (strings.EqualFold(strings.TrimSpace(it.ProductMode), "object") && ig == "")
	}
	return ig == tg
}

func jdVisualAssetMatchesEnvVariant(it model.JdVisualAssetItem, targetVariant string) bool {
	tv := strings.ToLower(strings.TrimSpace(targetVariant))
	if tv == "" || tv == "all" {
		return true
	}
	iv := strings.ToLower(strings.TrimSpace(it.EnvVariant))
	if iv == "" && strings.EqualFold(it.AssetKind, model.JdVisualAssetKindEnvSheet) {
		if it.ViewIndex > 1 || strings.Contains(strings.ToUpper(it.AssetUID), "ENV-PACK-") {
			iv = "multi_angle"
		} else {
			iv = "single"
		}
	}
	return iv == tv
}

func jdVisualAssetMatchesAgeGroup(it model.JdVisualAssetItem, targetAge string) bool {
	ta := normalizeVisualAgeGroupToken(targetAge)
	if ta == "" || ta == "all" {
		return true
	}
	ia := normalizeVisualAgeGroupToken(it.AgeGroup)
	if ia == "" {
		if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
			ia = normalizeVisualAgeGroupToken(jsonMapString(meta, "age_group"))
		}
	}
	if ta == "universal" {
		return ia == "all"
	}
	return ia == ta
}

func jdVisualAssetMatchesCatL3(it model.JdVisualAssetItem, targetCat string) bool {
	tc := strings.TrimSpace(targetCat)
	if tc == "" || strings.EqualFold(tc, "all") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(it.CatL3), tc) {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		if sc, ok := meta["suitable_categories"].([]any); ok {
			for _, item := range sc {
				if s, ok2 := item.(string); ok2 && strings.EqualFold(strings.TrimSpace(s), tc) {
					return true
				}
			}
		}
	}
	return false
}

func jdVisualAssetMatchesSceneType(it model.JdVisualAssetItem, targetSceneType string) bool {
	ts := strings.ToLower(strings.TrimSpace(targetSceneType))
	if ts == "" || ts == "all" {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		return strings.EqualFold(jsonMapString(meta, "scene_type"), ts)
	}
	return false
}

func normalizeVisualColorBucket(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "color:")
	s = strings.TrimPrefix(s, "color-")
	s = strings.TrimPrefix(s, "color_")
	s = strings.ReplaceAll(s, "-", "_")
	return strings.TrimSpace(s)
}

func isStandardVisualColorBucket(bucket string) bool {
	switch bucket {
	case "dark_tone", "light_white", "vivid_accent", "earth_neutral", "cool_outdoor":
		return true
	default:
		return false
	}
}

// ClassifyHexToStandardColorBucket 与编排脚本一致的 5 大主品色系归类。
func ClassifyHexToStandardColorBucket(hexStr string) string {
	h := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return ""
	}
	rv, errR := strconv.ParseInt(h[0:2], 16, 64)
	gv, errG := strconv.ParseInt(h[2:4], 16, 64)
	bv, errB := strconv.ParseInt(h[4:6], 16, 64)
	if errR != nil || errG != nil || errB != nil {
		return ""
	}
	rn, gn, bn := float64(rv)/255.0, float64(gv)/255.0, float64(bv)/255.0
	mx := rn
	if gn > mx {
		mx = gn
	}
	if bn > mx {
		mx = bn
	}
	mn := rn
	if gn < mn {
		mn = gn
	}
	if bn < mn {
		mn = bn
	}
	lum := 0.299*rn + 0.587*gn + 0.114*bn
	sat := 0.0
	if mx > 1e-6 {
		sat = (mx - mn) / mx
	}
	if lum < 0.28 {
		return "dark_tone"
	}
	if lum > 0.72 && sat < 0.22 {
		return "light_white"
	}
	if sat > 0.34 {
		return "vivid_accent"
	}
	if bn > rn+0.06 || gn > rn+0.05 {
		return "cool_outdoor"
	}
	return "earth_neutral"
}

// ExtractVisualColorBaseBucket 将任意色卡（含 dyn_* 动态簇）归一到 5 大标准主品色系键。
func ExtractVisualColorBaseBucket(meta map[string]any, fallbackSlot string) string {
	if meta != nil {
		if bb := normalizeVisualColorBucket(jsonMapString(meta, "base_bucket")); isStandardVisualColorBucket(bb) {
			return bb
		}
		if rule, ok := meta["rule"].(map[string]any); ok {
			if bb := normalizeVisualColorBucket(jsonMapString(rule, "base_bucket")); isStandardVisualColorBucket(bb) {
				return bb
			}
			if hx := jsonMapString(rule, "primary_hex"); hx != "" {
				if c := ClassifyHexToStandardColorBucket(hx); c != "" {
					return c
				}
			}
		}
		if hx := jsonMapString(meta, "primary_hex"); hx != "" {
			if c := ClassifyHexToStandardColorBucket(hx); c != "" {
				return c
			}
		}
	}
	raw := normalizeVisualColorBucket(jsonMapString(meta, "bucket"))
	if raw == "" {
		raw = normalizeVisualColorBucket(fallbackSlot)
	}
	if isStandardVisualColorBucket(raw) {
		return raw
	}
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "dyn_") {
		return raw
	}
	switch {
	case strings.Contains(raw, "dark_neutral"):
		return "dark_tone"
	case strings.Contains(raw, "light_neutral"):
		return "light_white"
	case strings.Contains(raw, "vivid"):
		return "vivid_accent"
	case strings.Contains(raw, "hue_05_") || strings.Contains(raw, "hue_06_") || strings.Contains(raw, "hue_07_") || strings.Contains(raw, "hue_08_") || strings.Contains(raw, "hue_09_"):
		return "cool_outdoor"
	default:
		return "earth_neutral"
	}
}

func jdVisualAssetMatchesColorBucket(it model.JdVisualAssetItem, targetBucket string) bool {
	tb := normalizeVisualColorBucket(targetBucket)
	if tb == "" || tb == "all" {
		return true
	}
	if normalizeVisualColorBucket(it.Slot) == tb {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		if normalizeVisualColorBucket(jsonMapString(meta, "bucket")) == tb {
			return true
		}
		if ExtractVisualColorBaseBucket(meta, it.Slot) == tb {
			return true
		}
	}
	return false
}

func jdVisualAssetMatchesLightingTag(it model.JdVisualAssetItem, targetTag string) bool {
	tt := strings.TrimSpace(targetTag)
	if tt == "" || strings.EqualFold(tt, "all") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(it.LightingTag), tt) {
		return true
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		if strings.EqualFold(jsonMapString(meta, "lighting_tag"), tt) {
			return true
		}
	}
	return false
}

func extractVisualFocalLengthsFromParts(parts ...string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		for _, m := range visualFocalLengthRe.FindAllString(part, -1) {
			fl := strings.ToLower(strings.TrimSpace(m))
			if fl == "" {
				continue
			}
			if _, ok := seen[fl]; !ok {
				seen[fl] = struct{}{}
				out = append(out, fl)
			}
		}
	}
	return out
}

func extractVisualFocalLengths(it model.JdVisualAssetItem, meta map[string]any) []string {
	if meta == nil {
		meta = unmarshalVisualMeta(it.MetaJSON)
	}
	title := strings.TrimSpace(it.Title)
	if title == "" {
		title = jsonMapString(meta, "title")
	}
	return extractVisualFocalLengthsFromParts(
		jsonMapString(meta, "focal_length"),
		jsonMapString(meta, "device"),
		title,
	)
}

func jdVisualAssetMatchesFocalLength(it model.JdVisualAssetItem, targetFocal string) bool {
	tf := strings.ToLower(strings.TrimSpace(targetFocal))
	if tf == "" || tf == "all" {
		return true
	}
	for _, fl := range extractVisualFocalLengths(it, nil) {
		if fl == tf {
			return true
		}
	}
	return false
}

func normalizeJdVisualAssetItem(it *model.JdVisualAssetItem, now int64) {
	it.AssetUID = strings.TrimSpace(it.AssetUID)
	it.AssetKind = strings.TrimSpace(it.AssetKind)
	it.Slot = strings.TrimSpace(it.Slot)
	it.CatL3 = strings.TrimSpace(it.CatL3)
	it.ProductMode = strings.TrimSpace(it.ProductMode)
	if it.ProductMode == "" {
		it.ProductMode = "wearable"
	}
	it.Gender = strings.TrimSpace(it.Gender)
	it.PromptText = strings.TrimSpace(it.PromptText)
	it.MetaJSON = strings.TrimSpace(it.MetaJSON)
	if it.MetaJSON == "" {
		it.MetaJSON = "{}"
	}
	it.FilePath = strings.TrimSpace(it.FilePath)
	it.FileURL = strings.TrimSpace(it.FileURL)
	it.SourceBatch = strings.TrimSpace(it.SourceBatch)
	if it.CreatedAt <= 0 {
		it.CreatedAt = now
	}
	it.UpdatedAt = now
}

// UpsertJdVisualAssetsBatch 批量幂等写入视觉资产，并在提交后原子刷新 index_snapshot.json。
func (s *Store) UpsertJdVisualAssetsBatch(items []model.JdVisualAssetItem) (imported int, updated int, err error) {
	return s.UpsertJdVisualAssetsBatchSkippingTombstones(items, false)
}

// UpsertJdVisualAssetsBatchSkippingTombstones 批量幂等写入视觉资产；skipTombstones=true 时自动拦截已被审核永删的动作或空镜组，防止目录同步复活。
func (s *Store) UpsertJdVisualAssetsBatchSkippingTombstones(items []model.JdVisualAssetItem, skipTombstones bool) (imported int, updated int, err error) {
	if len(items) == 0 {
		_, rErr := s.RefreshJdVisualAssetsSnapshot()
		return 0, 0, rErr
	}
	now := time.Now().Unix()

	var tombUIDs, tombGroups map[string]bool
	if skipTombstones {
		tombUIDs, tombGroups, _ = s.GetDeletedVisualAssetTombstones()
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	type existingVisualRow struct {
		ID       int64
		Enabled  bool
		MetaJSON string
		FilePath string
		FileURL  string
	}
	existing := make(map[string]existingVisualRow)
	rows, qErr := tx.Query(`SELECT asset_uid, id, enabled, meta_json, file_path, file_url FROM jd_visual_assets`)
	if qErr != nil {
		err = qErr
		return 0, 0, err
	}
	for rows.Next() {
		var uid, mJSON, fPath, fURL string
		var id int64
		var en int
		if sErr := rows.Scan(&uid, &id, &en, &mJSON, &fPath, &fURL); sErr == nil {
			existing[uid] = existingVisualRow{ID: id, Enabled: en == 1, MetaJSON: mJSON, FilePath: fPath, FileURL: fURL}
		}
	}
	_ = rows.Close()

	for i := range items {
		it := items[i]
		normalizeJdVisualAssetItem(&it, now)
		if it.AssetUID == "" || it.AssetKind == "" {
			continue
		}
		if skipTombstones {
			if _, exists := existing[it.AssetUID]; !exists {
				bareUID := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(it.AssetUID, "pose:"), "env:"), "recipe:")
				if tombUIDs[it.AssetUID] || (bareUID != "" && tombUIDs[bareUID]) {
					continue
				}
				if it.AssetKind == model.JdVisualAssetKindEnvSheet {
					if gid := resolveEnvItemSceneGroupID(it); gid != "" && tombGroups[gid] {
						continue
					}
				}
			}
		}
		hasBackInt := 0
		if it.HasBackPose {
			hasBackInt = 1
		}
		if prev, ok := existing[it.AssetUID]; ok && prev.ID > 0 {
			oldMeta := unmarshalVisualMeta(prev.MetaJSON)
			newMeta := unmarshalVisualMeta(it.MetaJSON)
			if newMeta == nil {
				newMeta = make(map[string]any)
			}
			mergedEnabled := prev.Enabled
			if oldMeta != nil {
				for _, ck := range []string{"pass_count", "excellent_count", "reject_count", "single_delete_count"} {
					if int(jsonMapFloat(newMeta, ck)) == 0 {
						if prevVal := int(jsonMapFloat(oldMeta, ck)); prevVal > 0 {
							newMeta[ck] = prevVal
						}
					}
				}
				// 摄影剧本增量导入时，保留线上已累计的 QA 飞轮统计与人工反馈，避免重推归零
				if oldQA, okQA := oldMeta["qa_stats"].(map[string]any); okQA && len(oldQA) > 0 {
					newQA, _ := newMeta["qa_stats"].(map[string]any)
					if newQA == nil {
						newQA = make(map[string]any)
					}
					for _, qk := range []string{
						"qa_pass_count", "qa_warn_count", "qa_fail_count",
						"human_approved", "human_excellent", "human_rejected",
						"qa_pass_rate", "effective_weight", "consecutive_qa_fail",
					} {
						if oldVal, hasOld := oldQA[qk]; hasOld {
							if _, hasNew := newQA[qk]; !hasNew || jsonMapFloat(newQA, qk) == 0 {
								newQA[qk] = oldVal
							}
						}
					}
					newMeta["qa_stats"] = newQA
				}
				oldStatus := strings.ToLower(jsonMapString(oldMeta, "asset_status"))
				newStatus := strings.ToLower(jsonMapString(newMeta, "asset_status"))
				if oldStatus == "needs_adjust" && newStatus != "needs_adjust" {
					newMeta["asset_status"] = "needs_adjust"
					if strings.TrimSpace(jsonMapString(newMeta, "adjust_note")) == "" {
						if oldNote := strings.TrimSpace(jsonMapString(oldMeta, "adjust_note")); oldNote != "" {
							newMeta["adjust_note"] = oldNote
						}
					}
					mergedEnabled = false
				}
				// 增量重推纯文本摄影剧本时，保留已托管的实拍空镜母版与 4 单镜路径，绝不覆盖清零
				if it.AssetKind == model.JdVisualAssetKindSceneRecipe && strings.TrimSpace(it.FilePath) == "" && strings.TrimSpace(it.FileURL) == "" {
					if strings.TrimSpace(prev.FilePath) != "" {
						it.FilePath = prev.FilePath
					}
					if strings.TrimSpace(prev.FileURL) != "" {
						it.FileURL = prev.FileURL
					}
					if oldESA, okOldESA := oldMeta["empty_scene_assets"].(map[string]any); okOldESA && len(oldESA) > 0 {
						newESA, _ := newMeta["empty_scene_assets"].(map[string]any)
						if newESA == nil || (strings.TrimSpace(jsonMapString(newESA, "grid_file_url")) == "" && strings.TrimSpace(jsonMapString(newESA, "grid_file_path")) == "") {
							newMeta["empty_scene_assets"] = oldESA
							newMeta["prompt_only"] = false
						}
					}
				}
			}
			if strings.EqualFold(jsonMapString(newMeta, "asset_status"), "needs_adjust") {
				mergedEnabled = false
			}
			if mb, mErr := json.Marshal(newMeta); mErr == nil {
				it.MetaJSON = string(mb)
			}
			mergedEnabledInt := 0
			if mergedEnabled {
				mergedEnabledInt = 1
			}
			_, uErr := tx.Exec(
				`UPDATE jd_visual_assets
				 SET asset_kind = ?, slot = ?, cat_l3 = ?, product_mode = ?, gender = ?,
				     has_back_pose = ?, prompt_text = ?, meta_json = ?, file_path = ?, file_url = ?,
				     source_batch = ?, enabled = ?, updated_at = ?
				 WHERE id = ?`,
				it.AssetKind, it.Slot, it.CatL3, it.ProductMode, it.Gender,
				hasBackInt, it.PromptText, it.MetaJSON, it.FilePath, it.FileURL,
				it.SourceBatch, mergedEnabledInt, now, prev.ID,
			)
			if uErr != nil {
				err = uErr
				return 0, 0, err
			}
			updated++
		} else {
			enabledInt := 0
			if it.Enabled {
				enabledInt = 1
			}
			if newMeta := unmarshalVisualMeta(it.MetaJSON); newMeta != nil &&
				strings.EqualFold(jsonMapString(newMeta, "asset_status"), "needs_adjust") {
				enabledInt = 0
			}
			newID, iErr := tx.InsertReturningID(
				`INSERT INTO jd_visual_assets (
					asset_uid, asset_kind, slot, cat_l3, product_mode, gender,
					has_back_pose, prompt_text, meta_json, file_path, file_url,
					source_batch, enabled, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				it.AssetUID, it.AssetKind, it.Slot, it.CatL3, it.ProductMode, it.Gender,
				hasBackInt, it.PromptText, it.MetaJSON, it.FilePath, it.FileURL,
				it.SourceBatch, enabledInt, it.CreatedAt, now,
			)
			if iErr != nil {
				err = iErr
				return 0, 0, err
			}
			existing[it.AssetUID] = existingVisualRow{ID: newID, Enabled: enabledInt == 1, MetaJSON: it.MetaJSON}
			imported++
		}
	}

	if err = tx.Commit(); err != nil {
		return 0, 0, err
	}
	if _, snapErr := s.RefreshJdVisualAssetsSnapshot(); snapErr != nil {
		return imported, updated, snapErr
	}
	return imported, updated, nil
}

func isUniversalVisualCategoryName(cat string) bool {
	c := strings.TrimSpace(cat)
	return c == "" || c == "通用基础" || c == "通用基础色桶" || strings.EqualFold(c, "universal")
}

func addVisualAssetCategories(set map[string]struct{}, catL3 string, meta map[string]any) {
	if c := strings.TrimSpace(catL3); c != "" && !isUniversalVisualCategoryName(c) {
		set[c] = struct{}{}
	}
	if meta != nil {
		if sc, ok := meta["suitable_categories"].([]any); ok {
			for _, item := range sc {
				if s, ok2 := item.(string); ok2 {
					if cs := strings.TrimSpace(s); cs != "" && !isUniversalVisualCategoryName(cs) {
						set[cs] = struct{}{}
					}
				}
			}
		}
	}
}

func addVisualColorCategory(set map[string]struct{}, catL3 string, meta map[string]any) {
	c := strings.TrimSpace(catL3)
	if c == "" && meta != nil {
		c = jsonMapString(meta, "cat_l3")
		if c == "" {
			if rule, ok := meta["rule"].(map[string]any); ok {
				c = jsonMapString(rule, "cat_l3")
			}
		}
	}
	if c == "通用基础色桶" || strings.EqualFold(c, "universal") {
		c = "通用基础"
	}
	if c == "" {
		c = "通用基础"
	}
	set[c] = struct{}{}
}

func sortedVisualColorCategories(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	hasUniversal := false
	for k := range set {
		if k == "通用基础" {
			hasUniversal = true
			continue
		}
		out = append(out, k)
	}
	sort.Strings(out)
	if hasUniversal {
		out = append(out, "通用基础")
	}
	return out
}

func metaHasNonEmptyStringOrSlice(meta map[string]any, strKey string, sliceKeys ...string) bool {
	if meta == nil {
		return false
	}
	if jsonMapString(meta, strKey) != "" {
		return true
	}
	for _, k := range sliceKeys {
		if arr, ok := meta[k].([]any); ok {
			for _, item := range arr {
				if s, ok2 := item.(string); ok2 && strings.TrimSpace(s) != "" {
					return true
				}
			}
		}
	}
	return false
}

func metaHasAnyZone(meta map[string]any) bool {
	if metaHasNonEmptyStringOrSlice(meta, "body_zone", "suitable_zones", "body_zones") {
		return true
	}
	if meta != nil {
		if zo, ok := meta["zone_overrides"].(map[string]any); ok && len(zo) > 0 {
			return true
		}
	}
	return false
}

func metaHasAnyShotScale(meta map[string]any) bool {
	return metaHasNonEmptyStringOrSlice(meta, "shot_scale", "shot_scales", "suitable_scales")
}

func sortedSetKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// GetJdVisualAssetStats 统计全量视觉资产库概览与覆盖三级类目列表。
func (s *Store) GetJdVisualAssetStats() (model.JdVisualAssetStats, error) {
	stats, _, err := s.getJdVisualAssetStatsWithUsage()
	return stats, err
}

func (s *Store) getJdVisualAssetStatsWithUsage() (model.JdVisualAssetStats, JdVisualAssetUsageSummary, error) {
	if s != nil {
		s.visualStatsMu.RLock()
		cached := s.visualStatsCache
		if cached != nil && time.Now().Before(cached.expiresAt) {
			stCopy, usCopy := cached.stats, cached.usageSummary
			s.visualStatsMu.RUnlock()
			return stCopy, usCopy, nil
		}
		s.visualStatsMu.RUnlock()
	}

	stats := model.JdVisualAssetStats{
		PosePools:            make(map[string]int),
		Categories:           make([]string, 0),
		PoseCategories:       make([]string, 0),
		EnvCategories:        make([]string, 0),
		ColorCategories:      make([]string, 0),
		SceneTypes:           make([]string, 0),
		EnvLightingTags:      make([]string, 0),
		RuleLightingTags:     make([]string, 0),
		ColorBuckets:         make([]string, 0),
		CameraFocalLengths:   make([]string, 0),
		RecipeDomains:         make([]string, 0),
		RecipeSceneCategories: make([]string, 0),
		RecipeSeasonCounts:    make(map[string]int),
		RecipeStyleClusters:   make([]string, 0),
		RecipeSensorPresets:  make([]string, 0),
		RecipeSilhouetteFits: make([]string, 0),
		RecipeToneCounts:      make(map[string]int),
		RecipePresenceCounts:  make(map[string]int),
		PersonaGenderCounts:   make(map[string]int),
		HotThreshold:          3,
	}
	usageSummary, _ := s.GetJdVisualAssetUsageSummary(0)
	rows, err := s.db.Query(`SELECT asset_uid, asset_kind, slot, cat_l3, gender, enabled, file_url, meta_json FROM jd_visual_assets`)
	if err != nil {
		return stats, usageSummary, err
	}
	defer rows.Close()

	catSet := make(map[string]struct{})
	poseCatSet := make(map[string]struct{})
	envCatSet := make(map[string]struct{})
	colorCatSet := make(map[string]struct{})
	catL1Set := make(map[string]struct{})
	catL2ByL1Set := make(map[string]map[string]struct{})
	poseCatL1Set := make(map[string]struct{})
	poseCatL2ByL1Set := make(map[string]map[string]struct{})
	envCatL1Set := make(map[string]struct{})
	envCatL2ByL1Set := make(map[string]map[string]struct{})
	aestheticTierSet := make(map[string]struct{})
	addL1L2 := func(l1Set map[string]struct{}, l2Map map[string]map[string]struct{}, l1, l2 string) {
		l1 = strings.TrimSpace(l1)
		l2 = strings.TrimSpace(l2)
		if l1 == "" {
			return
		}
		l1Set[l1] = struct{}{}
		if l2 != "" {
			if l2Map[l1] == nil {
				l2Map[l1] = make(map[string]struct{})
			}
			l2Map[l1][l2] = struct{}{}
		}
	}
	sceneTypeSet := make(map[string]struct{})
	envLightingSet := make(map[string]struct{})
	ruleLightingSet := make(map[string]struct{})
	colorBucketSet := make(map[string]struct{})
	focalSet := make(map[string]struct{})
	recipeDomainSet := make(map[string]struct{})
	recipeSceneCategorySet := make(map[string]struct{})
	recipeStyleSet := make(map[string]struct{})
	recipeSensorSet := make(map[string]struct{})
	recipeFitSet := make(map[string]struct{})
	recipeQaSum := 0.0
	recipeQaRatedCount := 0
	sceneGroupSet := make(map[string]struct{})
	activeSceneGroupSet := make(map[string]struct{})
	rejectedSceneGroupSet := make(map[string]struct{})
	usedNonZeroSum := 0
	usedNonZeroDenom := 0

	for rows.Next() {
		var uid, kind, slot, catL3, gender, fileURL, metaJSON string
		var enabled int
		if sErr := rows.Scan(&uid, &kind, &slot, &catL3, &gender, &enabled, &fileURL, &metaJSON); sErr != nil {
			return stats, usageSummary, sErr
		}
		stats.Total++
		if enabled != 0 {
			stats.EnabledCount++
		}
		meta := unmarshalVisualMeta(metaJSON)
		isNeedsAdjust := strings.EqualFold(jsonMapString(meta, "asset_status"), "needs_adjust")
		if isNeedsAdjust {
			stats.NeedsAdjustCount++
		}
		isActiveEnabled := enabled != 0 && !isNeedsAdjust
		negCnt := int(jsonMapFloat(meta, "reject_count")) + int(jsonMapFloat(meta, "single_delete_count"))
		switch kind {
		case model.JdVisualAssetKindPoseSingle:
			stats.PoseCount++
			if negCnt > 0 {
				stats.PoseRejectedCount++
			}
			addVisualAssetCategories(poseCatSet, catL3, meta)
			cl1 := jsonMapString(meta, "cat_l1")
			cl2 := jsonMapString(meta, "cat_l2")
			addL1L2(catL1Set, catL2ByL1Set, cl1, cl2)
			addL1L2(poseCatL1Set, poseCatL2ByL1Set, cl1, cl2)
			tmpIt := model.JdVisualAssetItem{AssetKind: kind, Slot: slot, Title: jsonMapString(meta, "title"), BodyZone: jsonMapString(meta, "body_zone"), ShotScale: jsonMapString(meta, "shot_scale")}
			pp := strings.ToUpper(jsonMapString(meta, "pose_pool"))
			if pp == "" {
				pp = derivePosePoolFallback(&tmpIt, meta)
			}
			stats.PosePools[pp]++
			if isActiveEnabled {
				cnt := usageSummary.AssetCounts[uid]
				if cnt > 0 {
					stats.PoseUsedCount++
					usedNonZeroSum += cnt
					usedNonZeroDenom++
				} else {
					stats.PoseUnusedCount++
				}
			}
		case model.JdVisualAssetKindEnvSheet:
			stats.EnvCount++
			if negCnt > 0 {
				stats.EnvRejectedCount++
			}
			addVisualAssetCategories(envCatSet, catL3, meta)
			cl1 := jsonMapString(meta, "cat_l1")
			cl2 := jsonMapString(meta, "cat_l2")
			addL1L2(catL1Set, catL2ByL1Set, cl1, cl2)
			addL1L2(envCatL1Set, envCatL2ByL1Set, cl1, cl2)
			if at := strings.ToUpper(jsonMapString(meta, "aesthetic_tier")); at == "S" || at == "A" || at == "B" {
				aestheticTierSet[at] = struct{}{}
			}
			if st := jsonMapString(meta, "scene_type"); st != "" {
				sceneTypeSet[st] = struct{}{}
			}
			if lt := jsonMapString(meta, "lighting_tag"); lt != "" {
				envLightingSet[lt] = struct{}{}
			}
			sg := jsonMapString(meta, "scene_group_id")
			if sg == "" {
				sg = strings.TrimPrefix(strings.TrimSpace(uid), "env:")
				if idx := strings.LastIndex(strings.ToUpper(sg), "_V"); idx > 0 {
					sg = sg[:idx]
				}
			}
			if sg != "" {
				sceneGroupSet[sg] = struct{}{}
				if negCnt > 0 {
					rejectedSceneGroupSet[sg] = struct{}{}
				}
				if isActiveEnabled {
					activeSceneGroupSet[sg] = struct{}{}
				}
			}
			if isActiveEnabled {
				if usageSummary.AssetCounts[uid] > 0 {
					stats.EnvUsedCount++
				} else {
					stats.EnvUnusedCount++
				}
			}
		case model.JdVisualAssetKindColorHarmony:
			stats.ColorCount++
			stats.CardCount++
			addVisualColorCategory(colorCatSet, catL3, meta)
			cb := ExtractVisualColorBaseBucket(meta, slot)
			if cb != "" {
				colorBucketSet[cb] = struct{}{}
			}
		case model.JdVisualAssetKindPersonaCard:
			stats.PersonaCount++
			stats.CardCount++
			pm := strings.ToLower(strings.TrimSpace(jsonMapString(meta, "persona_mode")))
			isMV := pm == "multiview_16x9" || (!jsonMapBool(meta, "prompt_only") && strings.TrimSpace(fileURL) != "")
			if isMV {
				stats.PersonaMultiviewCount++
				gStr := strings.TrimSpace(gender)
				if gStr == "" {
					gStr = strings.TrimSpace(jsonMapString(meta, "gender"))
				}
				gRaw := strings.ToLower(gStr)
				switch gRaw {
				case "male", "男", "男生":
					stats.PersonaGenderCounts["男"]++
				case "female", "女", "女生":
					stats.PersonaGenderCounts["女"]++
				default:
					stats.PersonaGenderCounts["通用"]++
				}
			}
		case model.JdVisualAssetKindCameraCard:
			stats.CameraCount++
			stats.CardCount++
			for _, fl := range extractVisualFocalLengthsFromParts(
				jsonMapString(meta, "focal_length"),
				jsonMapString(meta, "device"),
				jsonMapString(meta, "title"),
			) {
				focalSet[fl] = struct{}{}
			}
			if metaHasAnyZone(meta) {
				stats.CameraHasBodyZones = true
			}
			if metaHasAnyShotScale(meta) {
				stats.CameraHasShotScales = true
			}
		case model.JdVisualAssetKindLightingRule:
			stats.LightingCount++
			stats.CardCount++
			if lt := jsonMapString(meta, "lighting_tag"); lt != "" {
				ruleLightingSet[lt] = struct{}{}
			}
		case model.JdVisualAssetKindSceneRecipe:
			stats.RecipeCount++
			if strings.TrimSpace(fileURL) != "" {
				stats.RecipeWithEmptySceneCount++
			} else if esa, okESA := meta["empty_scene_assets"].(map[string]any); okESA &&
				(strings.TrimSpace(jsonMapString(esa, "grid_file_url")) != "" || strings.TrimSpace(jsonMapString(esa, "grid_file_path")) != "") {
				stats.RecipeWithEmptySceneCount++
			}
			if negCnt > 0 {
				stats.RecipeRejectedCount++
			}
			rt, _ := meta["routing_tags"].(map[string]any)
			pickMetaTag := func(key string) string {
				if v := strings.ToLower(jsonMapString(meta, key)); v != "" {
					return v
				}
				if rt != nil {
					return strings.ToLower(jsonMapString(rt, key))
				}
				return ""
			}
			if d := pickMetaTag("category_domain"); d != "" {
				recipeDomainSet[d] = struct{}{}
			}
			if scRaw := strings.TrimSpace(jsonMapString(meta, "scene_category")); scRaw != "" {
				recipeSceneCategorySet[scRaw] = struct{}{}
			} else if rt != nil {
				if scRT := strings.TrimSpace(jsonMapString(rt, "scene_category")); scRT != "" {
					recipeSceneCategorySet[scRT] = struct{}{}
				}
			}
			rs := strings.ToLower(pickMetaTag("season_tag"))
			switch rs {
			case "冬季", "autumn_winter":
				rs = "winter"
			case "春秋":
				rs = "spring_autumn"
			case "夏季", "spring_summer":
				rs = "summer"
			case "", "四季通用":
				rs = "all_season"
			}
			stats.RecipeSeasonCounts[rs]++
			if sc := pickMetaTag("style_cluster"); sc != "" {
				recipeStyleSet[sc] = struct{}{}
			}
			if sp := pickMetaTag("sensor_preset"); sp != "" {
				recipeSensorSet[sp] = struct{}{}
			}
			if sf := pickMetaTag("silhouette_fit"); sf != "" {
				recipeFitSet[sf] = struct{}{}
			}
			pm := pickMetaTag("presence_mode")
			if pm != "with_person" && pm != "no_person" {
				if strings.Contains(pickMetaTag("subject_mode"), "flatlay") || strings.Contains(pickMetaTag("subject_mode"), "still") {
					pm = "no_person"
				} else {
					pm = "with_person"
				}
			}
			stats.RecipePresenceCounts[pm]++
			tk := pickMetaTag("tone_key")
			if tk == "" {
				if cd, ok := meta["color_dna"].(map[string]any); ok {
					tk = strings.ToLower(jsonMapString(cd, "tone_key"))
				}
			}
			if tk == "" {
				tk = "soft_overcast"
			}
			stats.RecipeToneCounts[tk]++
			if qaMap, ok := meta["qa_stats"].(map[string]any); ok {
				qaTrials := int(jsonMapFloat(qaMap, "qa_pass_count")) + int(jsonMapFloat(qaMap, "qa_warn_count")) + int(jsonMapFloat(qaMap, "qa_fail_count"))
				if qaTrials > 0 {
					rate := jsonMapFloat(qaMap, "qa_pass_rate")
					if rate > 0 {
						recipeQaSum += rate
						recipeQaRatedCount++
					}
				}
			}
			if isActiveEnabled {
				stats.RecipeActiveCount++
				cnt := usageSummary.RecipeCounts[uid]
				if cnt == 0 {
					cnt = usageSummary.AssetCounts[uid]
				}
				if cnt > 0 {
					stats.RecipeUsedCount++
				} else {
					stats.RecipeUnusedCount++
				}
			}
		}
		addVisualAssetCategories(catSet, catL3, meta)
	}
	for sg := range activeSceneGroupSet {
		cnt := usageSummary.SceneGroupCounts[sg]
		if cnt > 0 {
			stats.SceneGroupUsedCount++
			usedNonZeroSum += cnt
			usedNonZeroDenom++
		} else {
			stats.SceneGroupUnusedCount++
		}
	}
	if usedNonZeroDenom > 0 {
		if thr := (usedNonZeroSum * 3) / (usedNonZeroDenom * 2); thr > stats.HotThreshold {
			stats.HotThreshold = thr
		}
	}
	stats.SceneGroupCount = len(sceneGroupSet)
	stats.SceneGroupRejectedCount = len(rejectedSceneGroupSet)
	stats.Categories = sortedSetKeys(catSet)
	stats.PoseCategories = sortedSetKeys(poseCatSet)
	stats.EnvCategories = sortedSetKeys(envCatSet)
	stats.ColorCategories = sortedVisualColorCategories(colorCatSet)
	stats.CatL1Options = sortedSetKeys(catL1Set)
	stats.PoseCatL1Options = sortedSetKeys(poseCatL1Set)
	stats.EnvCatL1Options = sortedSetKeys(envCatL1Set)
	toSortedL2Map := func(src map[string]map[string]struct{}) map[string][]string {
		if len(src) == 0 {
			return nil
		}
		out := make(map[string][]string, len(src))
		for k, sMap := range src {
			out[k] = sortedSetKeys(sMap)
		}
		return out
	}
	stats.CatL2ByL1 = toSortedL2Map(catL2ByL1Set)
	stats.PoseCatL2ByL1 = toSortedL2Map(poseCatL2ByL1Set)
	stats.EnvCatL2ByL1 = toSortedL2Map(envCatL2ByL1Set)
	for _, tier := range []string{"S", "A", "B"} {
		if _, ok := aestheticTierSet[tier]; ok {
			stats.AestheticTiers = append(stats.AestheticTiers, tier)
		}
	}
	stats.SceneTypes = sortedSetKeys(sceneTypeSet)
	stats.EnvLightingTags = sortedSetKeys(envLightingSet)
	stats.RuleLightingTags = sortedSetKeys(ruleLightingSet)
	stats.ColorBuckets = sortedSetKeys(colorBucketSet)
	stats.RecipeDomains = sortedSetKeys(recipeDomainSet)
	stats.RecipeSceneCategories = sortedSetKeys(recipeSceneCategorySet)
	stats.RecipeStyleClusters = sortedSetKeys(recipeStyleSet)
	stats.RecipeSensorPresets = sortedSetKeys(recipeSensorSet)
	stats.RecipeSilhouetteFits = sortedSetKeys(recipeFitSet)
	if recipeQaRatedCount > 0 {
		stats.RecipeAvgQaPassRate = recipeQaSum / float64(recipeQaRatedCount)
	}
	stats.CameraFocalLengths = sortedSetKeys(focalSet)
	sort.Slice(stats.CameraFocalLengths, func(i, j int) bool {
		ni, _ := strconv.Atoi(strings.TrimSuffix(stats.CameraFocalLengths[i], "mm"))
		nj, _ := strconv.Atoi(strings.TrimSuffix(stats.CameraFocalLengths[j], "mm"))
		if ni != nj {
			return ni < nj
		}
		return stats.CameraFocalLengths[i] < stats.CameraFocalLengths[j]
	})
	if s != nil {
		s.visualStatsMu.Lock()
		s.visualStatsCache = &jdVisualStatsCacheEntry{
			stats:        stats,
			usageSummary: usageSummary,
			expiresAt:    time.Now().Add(jdVisualStatsCacheTTL),
		}
		s.visualStatsMu.Unlock()
	}
	return stats, usageSummary, nil
}

// ListJdVisualAssets 按条件筛选视觉资产，同时返回全量统计 stats。
func (s *Store) ListJdVisualAssets(filter model.JdVisualAssetFilter) ([]model.JdVisualAssetItem, model.JdVisualAssetStats, error) {
	items, _, _, stats, err := s.ListJdVisualAssetsPaged(filter)
	return items, stats, err
}

// ListJdVisualAssetsPaged 按条件筛选视觉资产并支持可选服务端分页，同时返回全量统计 stats、命中条目/组数与空镜总视角数。
func (s *Store) ListJdVisualAssetsPaged(filter model.JdVisualAssetFilter) ([]model.JdVisualAssetItem, int, int, model.JdVisualAssetStats, error) {
	stats, usageSummary, err := s.getJdVisualAssetStatsWithUsage()
	if err != nil {
		return nil, 0, 0, stats, err
	}

	conds := []string{"1=1"}
	args := make([]any, 0, 8)
	if v := strings.TrimSpace(filter.Kind); v != "" {
		if strings.EqualFold(v, "camera_lighting") {
			conds = append(conds, "asset_kind IN (?, ?)")
			args = append(args, model.JdVisualAssetKindCameraCard, model.JdVisualAssetKindLightingRule)
		} else {
			conds = append(conds, "asset_kind = ?")
			args = append(args, v)
		}
	}
	if v := strings.TrimSpace(filter.Slot); v != "" {
		conds = append(conds, "slot = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(filter.ProductMode); v != "" {
		conds = append(conds, "product_mode = ?")
		args = append(args, v)
	}
	if filter.HasBackPose != nil {
		if *filter.HasBackPose {
			conds = append(conds, "has_back_pose = 1")
		} else {
			conds = append(conds, "has_back_pose = 0")
		}
	}
	if filter.Enabled != nil {
		if *filter.Enabled {
			conds = append(conds, "enabled = 1")
		} else {
			conds = append(conds, "enabled = 0")
		}
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		conds = append(conds, `(LOWER(asset_uid) LIKE ? OR LOWER(cat_l3) LIKE ? OR LOWER(prompt_text) LIKE ? OR LOWER(slot) LIKE ? OR LOWER(gender) LIKE ? OR LOWER(meta_json) LIKE ?)`)
		args = append(args, like, like, like, like, like, like)
	}

	query := `SELECT ` + jdVisualAssetCols + ` FROM jd_visual_assets WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY id DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, 0, stats, err
	}
	defer rows.Close()

	catL1Filter := strings.TrimSpace(filter.CatL1)
	catL2Filter := strings.TrimSpace(filter.CatL2)
	catL3Filter := strings.TrimSpace(filter.CatL3)
	bodyZoneFilter := strings.TrimSpace(filter.BodyZone)
	shotScaleFilter := strings.TrimSpace(filter.ShotScale)
	genderFilter := strings.TrimSpace(filter.Gender)
	ageGroupFilter := strings.TrimSpace(filter.AgeGroup)
	envVariantFilter := strings.TrimSpace(filter.EnvVariant)
	sceneTypeFilter := strings.TrimSpace(filter.SceneType)
	colorBucketFilter := strings.TrimSpace(filter.ColorBucket)
	lightingTagFilter := strings.TrimSpace(filter.LightingTag)
	focalLengthFilter := strings.TrimSpace(filter.FocalLength)
	posePoolFilter := strings.ToUpper(strings.TrimSpace(filter.PosePool))
	poseCategoryFilter := strings.ToLower(strings.TrimSpace(filter.PoseCategory))
	sceneUsageFilter := strings.ToLower(strings.TrimSpace(filter.SceneUsage))
	carrierTypeFilter := strings.ToLower(strings.TrimSpace(filter.CarrierType))
	spaceEnvFilter := strings.ToLower(strings.TrimSpace(filter.SpaceEnv))
	seasonTagFilter := strings.ToLower(strings.TrimSpace(filter.SeasonTag))
	aestheticTierFilter := strings.ToUpper(strings.TrimSpace(filter.AestheticTier))
	assetStatusFilter := strings.ToLower(strings.TrimSpace(filter.AssetStatus))
	categoryDomainFilter := strings.ToLower(strings.TrimSpace(filter.CategoryDomain))
	presenceModeFilter := strings.ToLower(strings.TrimSpace(filter.PresenceMode))
	subjectModeFilter := strings.ToLower(strings.TrimSpace(filter.SubjectMode))
	silhouetteFitFilter := strings.ToLower(strings.TrimSpace(filter.SilhouetteFit))
	collarHoodFilter := strings.ToLower(strings.TrimSpace(filter.CollarHoodRequired))
	sceneCategoryFilter := strings.TrimSpace(filter.SceneCategory)
	styleClusterFilter := strings.ToLower(strings.TrimSpace(filter.StyleCluster))
	sensorPresetFilter := strings.ToLower(strings.TrimSpace(filter.SensorPreset))
	toneKeyFilter := strings.ToLower(strings.TrimSpace(filter.ToneKey))
	usageFilter := strings.ToLower(strings.TrimSpace(filter.UsageFilter))
	sortBy := strings.ToLower(strings.TrimSpace(filter.SortBy))
	type scannedVisualItem struct {
		item           model.JdVisualAssetItem
		effectiveUsage int
		sceneGroup     string
	}
	scanned := make([]scannedVisualItem, 0)
	groupRejectMax := make(map[string]int)
	groupSingleDelSum := make(map[string]int)

	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			return nil, 0, 0, stats, sErr
		}
		it.UsageCount = usageSummary.AssetCounts[it.AssetUID]
		it.Recent7dUsageCount = usageSummary.AssetRecent7d[it.AssetUID]
		it.LastUsedAt = usageSummary.AssetLastUsed[it.AssetUID]
		effectiveUsageCount := it.UsageCount
		var sg string
		if strings.EqualFold(it.AssetKind, model.JdVisualAssetKindEnvSheet) {
			sg = resolveEnvItemSceneGroupID(it)
			if sg != "" {
				it.GroupUsageCount = usageSummary.SceneGroupCounts[sg]
				effectiveUsageCount = it.GroupUsageCount
				if it.Recent7dUsageCount == 0 && usageSummary.SceneGroupRecent7d[sg] > 0 {
					it.Recent7dUsageCount = usageSummary.SceneGroupRecent7d[sg]
				}
				if it.LastUsedAt == 0 && usageSummary.SceneGroupLastUsed[sg] > 0 {
					it.LastUsedAt = usageSummary.SceneGroupLastUsed[sg]
				}
				if it.RejectCount > groupRejectMax[sg] {
					groupRejectMax[sg] = it.RejectCount
				}
				groupSingleDelSum[sg] += it.SingleDeleteCount
			}
		}
		if catL1Filter != "" && !strings.EqualFold(catL1Filter, "ALL") && !strings.EqualFold(strings.TrimSpace(it.CatL1), catL1Filter) {
			continue
		}
		if catL2Filter != "" && !strings.EqualFold(catL2Filter, "ALL") && !strings.EqualFold(strings.TrimSpace(it.CatL2), catL2Filter) {
			continue
		}
		if aestheticTierFilter != "" && aestheticTierFilter != "ALL" && !strings.EqualFold(strings.TrimSpace(it.AestheticTier), aestheticTierFilter) {
			continue
		}
		if posePoolFilter != "" && posePoolFilter != "ALL" && !strings.EqualFold(it.PosePool, posePoolFilter) {
			continue
		}
		if poseCategoryFilter != "" && poseCategoryFilter != "all" && !strings.EqualFold(it.PoseCategory, poseCategoryFilter) {
			continue
		}
		if sceneUsageFilter != "" && sceneUsageFilter != "all" && !strings.EqualFold(it.SceneUsage, sceneUsageFilter) {
			continue
		}
		if carrierTypeFilter != "" && carrierTypeFilter != "all" && !strings.EqualFold(it.CarrierType, carrierTypeFilter) {
			continue
		}
		if spaceEnvFilter != "" && spaceEnvFilter != "all" && !strings.EqualFold(it.SpaceEnv, spaceEnvFilter) {
			continue
		}
		if seasonTagFilter != "" && seasonTagFilter != "all" {
			wantSeason := seasonTagFilter
			switch wantSeason {
			case "autumn_winter", "冬季":
				wantSeason = "winter"
			case "春秋":
				wantSeason = "spring_autumn"
			case "spring_summer", "夏季":
				wantSeason = "summer"
			case "四季通用":
				wantSeason = "all_season"
			}
			itSeason := strings.ToLower(strings.TrimSpace(it.SeasonTag))
			switch itSeason {
			case "autumn_winter", "冬季":
				itSeason = "winter"
			case "春秋":
				itSeason = "spring_autumn"
			case "spring_summer", "夏季":
				itSeason = "summer"
			case "四季通用":
				itSeason = "all_season"
			}
			if itSeason != wantSeason {
				continue
			}
		}
		if assetStatusFilter != "" && assetStatusFilter != "all" && !strings.EqualFold(it.AssetStatus, assetStatusFilter) {
			continue
		}
		if categoryDomainFilter != "" && categoryDomainFilter != "all" && !strings.EqualFold(it.CategoryDomain, categoryDomainFilter) {
			continue
		}
		if presenceModeFilter != "" && presenceModeFilter != "all" && !strings.EqualFold(it.PresenceMode, presenceModeFilter) {
			continue
		}
		if subjectModeFilter != "" && subjectModeFilter != "all" && !strings.EqualFold(it.SubjectMode, subjectModeFilter) {
			continue
		}
		if silhouetteFitFilter != "" && silhouetteFitFilter != "all" && !strings.EqualFold(it.SilhouetteFit, silhouetteFitFilter) {
			continue
		}
		if collarHoodFilter != "" && collarHoodFilter != "all" && !strings.EqualFold(it.CollarHoodRequired, collarHoodFilter) {
			continue
		}
		if sceneCategoryFilter != "" && !strings.EqualFold(sceneCategoryFilter, "all") && !strings.EqualFold(strings.TrimSpace(it.SceneCategory), sceneCategoryFilter) {
			continue
		}
		if styleClusterFilter != "" && styleClusterFilter != "all" && !strings.EqualFold(it.StyleCluster, styleClusterFilter) {
			continue
		}
		if sensorPresetFilter != "" && sensorPresetFilter != "all" && !strings.EqualFold(it.SensorPreset, sensorPresetFilter) {
			continue
		}
		if toneKeyFilter != "" && toneKeyFilter != "all" && !strings.EqualFold(it.ToneKey, toneKeyFilter) {
			continue
		}
		if catL3Filter != "" && !jdVisualAssetMatchesCatL3(it, catL3Filter) {
			continue
		}
		if bodyZoneFilter != "" && !jdVisualAssetMatchesBodyZone(it, bodyZoneFilter) {
			continue
		}
		if shotScaleFilter != "" && !jdVisualAssetMatchesShotScale(it, shotScaleFilter) {
			continue
		}
		if genderFilter != "" && !jdVisualAssetMatchesGender(it, genderFilter) {
			continue
		}
		if ageGroupFilter != "" && !jdVisualAssetMatchesAgeGroup(it, ageGroupFilter) {
			continue
		}
		if envVariantFilter != "" && !jdVisualAssetMatchesEnvVariant(it, envVariantFilter) {
			continue
		}
		if sceneTypeFilter != "" && !jdVisualAssetMatchesSceneType(it, sceneTypeFilter) {
			continue
		}
		if colorBucketFilter != "" && !jdVisualAssetMatchesColorBucket(it, colorBucketFilter) {
			continue
		}
		if lightingTagFilter != "" && !jdVisualAssetMatchesLightingTag(it, lightingTagFilter) {
			continue
		}
		if focalLengthFilter != "" && !jdVisualAssetMatchesFocalLength(it, focalLengthFilter) {
			continue
		}
		scanned = append(scanned, scannedVisualItem{
			item:           it,
			effectiveUsage: effectiveUsageCount,
			sceneGroup:     sg,
		})
	}

	effectiveRejectFor := func(entry scannedVisualItem) int {
		if entry.sceneGroup != "" {
			return groupRejectMax[entry.sceneGroup] + groupSingleDelSum[entry.sceneGroup]
		}
		return entry.item.RejectCount + entry.item.SingleDeleteCount
	}

	filtered := make([]scannedVisualItem, 0, len(scanned))
	for _, entry := range scanned {
		if usageFilter != "" && usageFilter != "all" {
			switch usageFilter {
			case "unused":
				if entry.effectiveUsage != 0 {
					continue
				}
			case "used":
				if entry.effectiveUsage <= 0 {
					continue
				}
			case "hot":
				if entry.effectiveUsage < stats.HotThreshold {
					continue
				}
			case "rejected":
				if effectiveRejectFor(entry) <= 0 {
					continue
				}
			}
		}
		filtered = append(filtered, entry)
	}

	if sortBy == "reject_desc" || sortBy == "usage_desc" || sortBy == "usage_asc" || sortBy == "qa_pass_rate_desc" || sortBy == "qa_pass_rate_asc" {
		sort.SliceStable(filtered, func(i, j int) bool {
			a, b := filtered[i], filtered[j]
			ra, rb := effectiveRejectFor(a), effectiveRejectFor(b)
			ua, ub := a.effectiveUsage, b.effectiveUsage
			switch sortBy {
			case "reject_desc":
				if ra != rb {
					return ra > rb
				}
				if ua != ub {
					return ua > ub
				}
			case "usage_desc":
				if ua != ub {
					return ua > ub
				}
				if ra != rb {
					return ra > rb
				}
			case "usage_asc":
				if ua != ub {
					return ua < ub
				}
				if ra != rb {
					return ra > rb
				}
			case "qa_pass_rate_desc":
				if a.item.QAPassRate != b.item.QAPassRate {
					return a.item.QAPassRate > b.item.QAPassRate
				}
				if a.item.AestheticScore != b.item.AestheticScore {
					return a.item.AestheticScore > b.item.AestheticScore
				}
			case "qa_pass_rate_asc":
				if a.item.QAPassRate != b.item.QAPassRate {
					return a.item.QAPassRate < b.item.QAPassRate
				}
				if ra != rb {
					return ra > rb
				}
			}
			if a.sceneGroup != "" && a.sceneGroup == b.sceneGroup {
				if a.item.ViewIndex != b.item.ViewIndex {
					return a.item.ViewIndex < b.item.ViewIndex
				}
				return a.item.ID < b.item.ID
			}
			return a.item.ID > b.item.ID
		})
	}

	items := make([]model.JdVisualAssetItem, 0, len(filtered))
	for _, entry := range filtered {
		items = append(items, entry.item)
	}
	if sortBy != "reject_desc" && sortBy != "usage_desc" && sortBy != "usage_asc" && sortBy != "qa_pass_rate_desc" && sortBy != "qa_pass_rate_asc" {
		// 实景空镜按「场景组编号升序 -> 组内视角编号升序」聚合排列；
		// 穿搭色卡按「具体业务类目优先（通用基础置后）-> 类目名升序 -> asset_uid 升序」稳定排列。
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i], items[j]
			aIsEnv := strings.EqualFold(strings.TrimSpace(a.AssetKind), model.JdVisualAssetKindEnvSheet)
			bIsEnv := strings.EqualFold(strings.TrimSpace(b.AssetKind), model.JdVisualAssetKindEnvSheet)
			if aIsEnv && bIsEnv {
				ga := strings.TrimSpace(a.SceneGroupID)
				gb := strings.TrimSpace(b.SceneGroupID)
				if ga != gb {
					if ga == "" {
						return false
					}
					if gb == "" {
						return true
					}
					return ga < gb
				}
				if a.ViewIndex != b.ViewIndex {
					return a.ViewIndex < b.ViewIndex
				}
				return a.ID < b.ID
			}
			aIsColor := strings.EqualFold(strings.TrimSpace(a.AssetKind), model.JdVisualAssetKindColorHarmony)
			bIsColor := strings.EqualFold(strings.TrimSpace(b.AssetKind), model.JdVisualAssetKindColorHarmony)
			if aIsColor && bIsColor {
				ca := strings.TrimSpace(a.CatL3)
				cb := strings.TrimSpace(b.CatL3)
				ua := isUniversalVisualCategoryName(ca)
				ub := isUniversalVisualCategoryName(cb)
				if ua != ub {
					return !ua
				}
				if ca != cb {
					return ca < cb
				}
				return a.AssetUID < b.AssetUID
			}
			return false
		})
	}
	totalViews := len(items)
	if filter.Page <= 0 || filter.PageSize <= 0 {
		return items, len(items), totalViews, stats, nil
	}

	page := filter.Page
	pageSize := filter.PageSize
	if strings.EqualFold(strings.TrimSpace(filter.Kind), model.JdVisualAssetKindEnvSheet) {
		groups := make([][]model.JdVisualAssetItem, 0, len(items)/3+1)
		groupIdx := make(map[string]int, len(items)/3+1)
		for _, it := range items {
			sg := resolveEnvItemSceneGroupID(it)
			key := sg
			if key == "" {
				key = fmt.Sprintf("__single:%d", it.ID)
			}
			if pos, ok := groupIdx[key]; ok {
				groups[pos] = append(groups[pos], it)
			} else {
				groupIdx[key] = len(groups)
				groups = append(groups, []model.JdVisualAssetItem{it})
			}
		}
		totalMatched := len(groups)
		start := (page - 1) * pageSize
		if start >= totalMatched {
			return []model.JdVisualAssetItem{}, totalMatched, totalViews, stats, nil
		}
		end := start + pageSize
		if end > totalMatched {
			end = totalMatched
		}
		paged := make([]model.JdVisualAssetItem, 0, (end-start)*4)
		for _, grp := range groups[start:end] {
			paged = append(paged, grp...)
		}
		return paged, totalMatched, totalViews, stats, nil
	}

	totalMatched := len(items)
	start := (page - 1) * pageSize
	if start >= totalMatched {
		return []model.JdVisualAssetItem{}, totalMatched, totalViews, stats, nil
	}
	end := start + pageSize
	if end > totalMatched {
		end = totalMatched
	}
	paged := append([]model.JdVisualAssetItem(nil), items[start:end]...)
	return paged, totalMatched, totalViews, stats, nil
}

// GetJdVisualAsset 按 ID 读取单条视觉资产记录。
func (s *Store) GetJdVisualAsset(id int64) (*model.JdVisualAssetItem, error) {
	row := s.db.QueryRow(`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE id = ?`, id)
	it, err := scanJdVisualAsset(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &it, nil
}

// GetJdVisualAssetByUID 按 asset_uid 读取单条视觉资产记录。
func (s *Store) GetJdVisualAssetByUID(assetUID string) (*model.JdVisualAssetItem, error) {
	uid := strings.TrimSpace(assetUID)
	if uid == "" {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE asset_uid = ?`, uid)
	it, err := scanJdVisualAsset(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &it, nil
}

// BindJdVisualPersonaCardImage 为人设卡写入首次生成的人物三视图文件路径与 URL，解除 prompt_only 并原子刷新快照。
func (s *Store) BindJdVisualPersonaCardImage(assetUID, filePath, fileURL string) (*model.JdVisualAssetItem, error) {
	return s.BindJdVisualPersonaCardImageWithObjectKey(assetUID, filePath, fileURL, "")
}

// BindJdVisualPersonaCardImageWithObjectKey 回写人设卡真实图片路径、URL 与可选对象存储 Key，并同步刷新快照。
func (s *Store) BindJdVisualPersonaCardImageWithObjectKey(assetUID, filePath, fileURL, objectKey string) (*model.JdVisualAssetItem, error) {
	uid := strings.TrimSpace(assetUID)
	fp := strings.TrimSpace(filePath)
	fu := strings.TrimSpace(fileURL)
	ok := strings.TrimSpace(objectKey)
	if uid == "" || fp == "" {
		return nil, fmt.Errorf("无效的人设卡回写参数: uid=%q path=%q", uid, fp)
	}
	cur, err := s.GetJdVisualAssetByUID(uid)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, fmt.Errorf("未找到人设卡记录: %s", uid)
	}

	meta := unmarshalVisualMeta(cur.MetaJSON)
	if meta == nil {
		meta = make(map[string]any)
	}
	meta["asset_uid"] = uid
	meta["file_path"] = fp
	meta["image_path"] = fp
	if fu != "" {
		meta["file_url"] = fu
	}
	if ok != "" {
		meta["object_key"] = ok
	}
	meta["prompt_only"] = false
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE jd_visual_assets SET file_path = ?, file_url = ?, meta_json = ?, updated_at = ? WHERE id = ?`,
		fp, fu, string(metaBytes), now, cur.ID,
	); err != nil {
		return nil, err
	}
	s.PurgeAllJdOrchestrateCaches()
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return nil, err
	}
	return s.GetJdVisualAsset(cur.ID)
}

// UpdateJdVisualAssetStorageMeta 仅更新已有视觉资产的 file_path、file_url 与 meta_json（供瘦身或同步上云使用）。
func (s *Store) UpdateJdVisualAssetStorageMeta(id int64, filePath, fileURL, metaJSON string) error {
	now := time.Now().Unix()
	_, err := s.db.Exec(
		`UPDATE jd_visual_assets SET file_path = ?, file_url = ?, meta_json = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(filePath), strings.TrimSpace(fileURL), metaJSON, now, id,
	)
	if err == nil {
		s.InvalidateJdVisualAssetStatsCache()
	}
	return err
}

// GetJdVisualAssetURLMapByUID 批量读取库内已有 asset_uid -> file_url 映射，供增量导入跳过重复上传。
func (s *Store) GetJdVisualAssetURLMapByUID() map[string]string {
	out := make(map[string]string)
	if s == nil || s.db == nil {
		return out
	}
	rows, err := s.db.Query(`SELECT asset_uid, file_url FROM jd_visual_assets WHERE file_url <> ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var uid, fu string
		if rows.Scan(&uid, &fu) == nil && strings.TrimSpace(uid) != "" {
			out[strings.TrimSpace(uid)] = strings.TrimSpace(fu)
		}
	}
	return out
}

// GetJdVisualAssetByLocalPath 按托管本地文件路径反查视觉资产（支持 .png/.jpg 后缀兼容）。
func (s *Store) GetJdVisualAssetByLocalPath(filePath string) (*model.JdVisualAssetItem, error) {
	fp := filepath.Clean(strings.TrimSpace(filePath))
	if fp == "" {
		return nil, nil
	}
	candidates := []string{fp}
	ext := strings.ToLower(filepath.Ext(fp))
	stem := strings.TrimSuffix(fp, filepath.Ext(fp))
	if ext == ".png" {
		candidates = append(candidates, stem+".jpg", stem+".jpeg")
	} else if ext == ".jpg" || ext == ".jpeg" {
		candidates = append(candidates, stem+".png")
	}
	for _, cand := range candidates {
		row := s.db.QueryRow(`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE file_path = ? ORDER BY id DESC LIMIT 1`, cand)
		it, err := scanJdVisualAsset(row)
		if err == nil {
			return &it, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return nil, nil
}

// GetJdVisualAssetByFileURL 按云端 file_url 反查本地视觉资产记录，供图片代理优先走本机 SSD 缓存快路径。
func (s *Store) GetJdVisualAssetByFileURL(fileURL string) (*model.JdVisualAssetItem, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	target := strings.TrimSpace(fileURL)
	if target == "" {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE file_url = ? ORDER BY id DESC LIMIT 1`, target)
	it, err := scanJdVisualAsset(row)
	if err == nil {
		return &it, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return nil, err
}

// CountJdVisualAssetObjectRefs 统计数据库中仍在引用同一云端对象 Key 或远程 URL 的记录数。
func (s *Store) CountJdVisualAssetObjectRefs(objectKey, fileURL string) (int, error) {
	cleanKey := strings.TrimSpace(objectKey)
	cleanURL := strings.TrimSpace(fileURL)
	if cleanKey == "" && cleanURL == "" {
		return 0, nil
	}
	if cleanURL != "" && cleanKey == "" {
		var cnt int
		err := s.db.QueryRow(`SELECT COUNT(*) FROM jd_visual_assets WHERE file_url = ?`, cleanURL).Scan(&cnt)
		return cnt, err
	}
	rows, err := s.db.Query(`SELECT file_url, meta_json FROM jd_visual_assets`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	cnt := 0
	for rows.Next() {
		var fu, mj string
		if rows.Scan(&fu, &mj) != nil {
			continue
		}
		if cleanURL != "" && strings.TrimSpace(fu) == cleanURL {
			cnt++
			continue
		}
		if cleanKey != "" {
			if m := unmarshalVisualMeta(mj); m != nil && strings.TrimSpace(jsonMapString(m, "object_key")) == cleanKey {
				cnt++
			}
		}
	}
	return cnt, nil
}

// SetJdVisualAssetEnabled 切换视觉资产启停状态并原子刷新系统快照。
func (s *Store) SetJdVisualAssetEnabled(id int64, enabled bool) (*model.JdVisualAssetItem, error) {
	val := 0
	if enabled {
		val = 1
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(`UPDATE jd_visual_assets SET enabled = ?, updated_at = ? WHERE id = ?`, val, now, id)
	if err != nil {
		return nil, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return nil, nil
	}
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return nil, err
	}
	return s.GetJdVisualAsset(id)
}

// DeleteJdVisualAsset 删除视觉资产记录并原子刷新系统快照，返回被删记录及是否还有其他记录引用同一磁盘文件。
func (s *Store) DeleteJdVisualAsset(id int64) (*model.JdVisualAssetItem, bool, error) {
	it, err := s.GetJdVisualAsset(id)
	if err != nil || it == nil {
		return nil, false, err
	}
	if _, err := s.db.Exec(`DELETE FROM jd_visual_assets WHERE id = ?`, id); err != nil {
		return nil, false, err
	}
	var refCount int
	if strings.TrimSpace(it.FilePath) != "" {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_visual_assets WHERE file_path = ?`, it.FilePath).Scan(&refCount)
	}
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return it, refCount == 0, err
	}
	return it, refCount == 0, nil
}

func resolveEnvItemSceneGroupID(it model.JdVisualAssetItem) string {
	if sg := strings.TrimSpace(it.SceneGroupID); sg != "" {
		return sg
	}
	if meta := unmarshalVisualMeta(it.MetaJSON); meta != nil {
		if sg := jsonMapString(meta, "scene_group_id"); sg != "" {
			return sg
		}
	}
	sg := strings.TrimPrefix(strings.TrimSpace(it.AssetUID), "env:")
	if idx := strings.LastIndex(strings.ToUpper(sg), "_V"); idx > 0 {
		sg = sg[:idx]
	}
	return strings.TrimSpace(sg)
}

// SetJdVisualSceneGroupEnabled 整组切换同 scene_group_id 实景空镜的启停状态并刷新系统快照。
func (s *Store) SetJdVisualSceneGroupEnabled(sceneGroupID string, enabled bool) (int64, error) {
	gid := strings.TrimSpace(sceneGroupID)
	if gid == "" {
		return 0, nil
	}
	rows, err := s.db.Query(
		`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE asset_kind = ?`,
		model.JdVisualAssetKindEnvSheet,
	)
	if err != nil {
		return 0, err
	}
	targetIDs := make([]int64, 0)
	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			_ = rows.Close()
			return 0, sErr
		}
		if resolveEnvItemSceneGroupID(it) == gid {
			targetIDs = append(targetIDs, it.ID)
		}
	}
	_ = rows.Close()
	if len(targetIDs) == 0 {
		return 0, nil
	}

	val := 0
	if enabled {
		val = 1
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var updated int64
	for _, id := range targetIDs {
		res, uErr := tx.Exec(`UPDATE jd_visual_assets SET enabled = ?, updated_at = ? WHERE id = ?`, val, now, id)
		if uErr != nil {
			return 0, uErr
		}
		aff, _ := res.RowsAffected()
		updated += aff
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return updated, err
	}
	return updated, nil
}

// DeleteJdVisualSceneGroup 整组删除同 scene_group_id 实景空镜并刷新系统快照，返回已不再被引用的磁盘文件路径列表。
func (s *Store) DeleteJdVisualSceneGroup(sceneGroupID string) ([]string, int64, error) {
	gid := strings.TrimSpace(sceneGroupID)
	if gid == "" {
		return nil, 0, nil
	}
	rows, err := s.db.Query(
		`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE asset_kind = ?`,
		model.JdVisualAssetKindEnvSheet,
	)
	if err != nil {
		return nil, 0, err
	}
	targetIDs := make([]int64, 0)
	candidatePaths := make([]string, 0)
	seenPaths := make(map[string]struct{})
	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			_ = rows.Close()
			return nil, 0, sErr
		}
		if resolveEnvItemSceneGroupID(it) != gid {
			continue
		}
		targetIDs = append(targetIDs, it.ID)
		fp := strings.TrimSpace(it.FilePath)
		if fp != "" {
			if _, ok := seenPaths[fp]; !ok {
				seenPaths[fp] = struct{}{}
				candidatePaths = append(candidatePaths, fp)
			}
		}
	}
	_ = rows.Close()
	if len(targetIDs) == 0 {
		return nil, 0, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var deleted int64
	for _, id := range targetIDs {
		res, dErr := tx.Exec(`DELETE FROM jd_visual_assets WHERE id = ?`, id)
		if dErr != nil {
			return nil, 0, dErr
		}
		aff, _ := res.RowsAffected()
		deleted += aff
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}

	orphanPaths := make([]string, 0, len(candidatePaths))
	for _, fp := range candidatePaths {
		var refCount int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_visual_assets WHERE file_path = ?`, fp).Scan(&refCount)
		if refCount == 0 {
			orphanPaths = append(orphanPaths, fp)
		}
	}
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return orphanPaths, deleted, err
	}
	return orphanPaths, deleted, nil
}

// DeleteJdVisualAssetsByIDs 批量删除指定 ID 的视觉资产记录并统一刷新一次系统快照。
func (s *Store) DeleteJdVisualAssetsByIDs(ids []int64) (int64, error) {
	if s == nil || s.db == nil || len(ids) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var deleted int64
	stmt, sErr := tx.Prepare(`DELETE FROM jd_visual_assets WHERE id = ?`)
	if sErr != nil {
		return 0, sErr
	}
	defer stmt.Close()

	for _, id := range ids {
		if id <= 0 {
			continue
		}
		res, dErr := stmt.Exec(id)
		if dErr != nil {
			return 0, dErr
		}
		aff, _ := res.RowsAffected()
		deleted += aff
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.InvalidateJdVisualAssetStatsCache()
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return deleted, err
	}
	return deleted, nil
}

// PurgeAllJdOrchestrateCaches 清理 jd_sku_pool/<id>/ 目录下历史遗留的 orchestrate_*_cache_*.json 编排缓存文件，
// 严禁触碰商品采集图 (hd800_*.jpg) 与 16:9 无字多视图 (multiview_*.png)。
func (s *Store) PurgeAllJdOrchestrateCaches() int {
	if s == nil {
		return 0
	}
	base := strings.TrimSpace(s.DataDir())
	if base == "" {
		base = "./data/uploads"
	}
	skuPoolRoot := filepath.Clean(filepath.Join(base, "jd_sku_pool"))
	skuDirs, err := os.ReadDir(skuPoolRoot)
	if err != nil {
		return 0
	}
	removed := 0
	for _, dirEntry := range skuDirs {
		if !dirEntry.IsDir() {
			continue
		}
		skuDir := filepath.Clean(filepath.Join(skuPoolRoot, dirEntry.Name()))
		if !strings.HasPrefix(skuDir, skuPoolRoot+string(filepath.Separator)) {
			continue
		}
		entries, rErr := os.ReadDir(skuDir)
		if rErr != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, "orchestrate_") && strings.Contains(name, "_cache_") && strings.HasSuffix(name, ".json") {
				cacheFile := filepath.Clean(filepath.Join(skuDir, name))
				if strings.HasPrefix(cacheFile, skuDir+string(filepath.Separator)) {
					if os.Remove(cacheFile) == nil {
						removed++
					}
				}
			}
		}
	}
	return removed
}

// PurgeAllJdVisualAssets 清空全部旧视觉资产数据库记录、托管图片目录、SKU 编排缓存并重置系统快照。
func (s *Store) PurgeAllJdVisualAssets() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM jd_visual_assets`)
	if err != nil {
		return 0, err
	}
	deleted, _ := res.RowsAffected()

	baseRoot := filepath.Clean(s.JdVisualAssetsDir())
	for _, kind := range []string{
		model.JdVisualAssetKindPoseSingle,
		model.JdVisualAssetKindEnvSheet,
		model.JdVisualAssetKindColorHarmony,
		model.JdVisualAssetKindPersonaCard,
		model.JdVisualAssetKindCameraCard,
		model.JdVisualAssetKindLightingRule,
		model.JdVisualAssetKindSceneRecipe,
	} {
		subDir := filepath.Clean(filepath.Join(baseRoot, kind))
		if strings.HasPrefix(subDir, baseRoot+string(filepath.Separator)) {
			_ = os.RemoveAll(subDir)
		}
	}
	_ = os.Remove(filepath.Join(baseRoot, "category_shot_recipes.json"))

	s.PurgeAllJdOrchestrateCaches()

	if _, snapErr := s.RefreshJdVisualAssetsSnapshot(); snapErr != nil {
		return deleted, snapErr
	}
	s.InvalidateStatsCache()
	return deleted, nil
}

// RefreshJdVisualAssetsSnapshot 从数据库读取全部已启用视觉资产，并原子写入 <DataDir>/jd_visual_assets/index_snapshot.json。
func (s *Store) RefreshJdVisualAssetsSnapshot() (*model.JdVisualAssetSnapshot, error) {
	s.InvalidateJdVisualAssetStatsCache()
	snap := &model.JdVisualAssetSnapshot{
		UpdatedAt:           time.Now().Unix(),
		Poses:               make([]model.JdVisualAssetSnapshotPose, 0),
		EnvSheets:           make([]model.JdVisualAssetSnapshotEnv, 0),
		ColorHarmonyMatrix:  make(map[string]any),
		PersonaCards:        make([]map[string]any, 0),
		CameraRules:         make([]map[string]any, 0),
		LightingRules:       make([]map[string]any, 0),
		CameraLightingCards: make([]map[string]any, 0),
		SceneRecipes:        make([]model.JdVisualAssetSnapshotRecipe, 0),
	}

	snapUsageSummary, _ := s.GetJdVisualAssetUsageSummary(0)
	rows, err := s.db.Query(`SELECT ` + jdVisualAssetCols + ` FROM jd_visual_assets WHERE enabled = 1 ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			return nil, sErr
		}
		if strings.EqualFold(it.AssetStatus, "needs_adjust") {
			continue
		}
		switch it.AssetKind {
		case model.JdVisualAssetKindPoseSingle:
			var meta map[string]any
			_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			actionPrompt := strings.TrimSpace(it.PromptText)
			if actionPrompt == "" {
				actionPrompt = jsonMapString(meta, "action_prompt_cn")
			}
			poseSceneGroupID := strings.TrimSpace(it.SceneGroupID)
			if poseSceneGroupID == "" {
				poseSceneGroupID = jsonMapString(meta, "scene_group_id")
			}
			if poseSceneGroupID == "" {
				poseSceneGroupID = jsonMapString(meta, "paired_scene_group_id")
			}
			if poseSceneGroupID == "" {
				poseSceneGroupID = jsonMapString(meta, "group_id")
			}
			snap.Poses = append(snap.Poses, model.JdVisualAssetSnapshotPose{
				AssetUID:           it.AssetUID,
				Title:              jsonMapString(meta, "title"),
				Slot:               it.Slot,
				Placement:          jsonMapString(meta, "placement"),
				BodyZone:           jsonMapString(meta, "body_zone"),
				ShotScale:          jsonMapString(meta, "shot_scale"),
				CameraPitch:        jsonMapString(meta, "camera_pitch"),
				CatL1:              jsonMapString(meta, "cat_l1"),
				CatL2:              jsonMapString(meta, "cat_l2"),
				CatL3:              it.CatL3,
				SuitableCategories: meta["suitable_categories"],
				SuitableTags:       meta["suitable_tags"],
				ProductMode:        it.ProductMode,
				Gender:             it.Gender,
				PosePool:           it.PosePool,
				PoseCategory:       jsonMapString(meta, "pose_category"),
				StrictCatOnly:      jsonMapBool(meta, "strict_cat_only"),
				IsShapeArchetype:   jsonMapBool(meta, "is_shape_archetype"),
				ShapeArchetype:     jsonMapString(meta, "shape_archetype"),
				AssetStatus:        it.AssetStatus,
				AgeGroup:           jsonMapString(meta, "age_group"),
				HasBackPose:        it.HasBackPose,
				PoseFamily:         jsonMapString(meta, "pose_family"),
				GazeMode:           jsonMapString(meta, "gaze_mode"),
				ExpressionVibe:     jsonMapString(meta, "expression_vibe"),
				HeadDirection:      jsonMapString(meta, "head_direction"),
				HandGesture:        jsonMapString(meta, "hand_gesture"),
				PropTag:            jsonMapString(meta, "prop_tag"),
				PropGenericDesc:    jsonMapString(meta, "prop_generic_desc"),
				AccessoryTags:      jsonMapStringSlice(meta, "accessory_tags"),
				AccessoryDescCN:    jsonMapString(meta, "accessory_desc_cn"),
				ExpressionCue:      jsonMapString(meta, "expression_cue"),
				MicroActionCue:     jsonMapString(meta, "micro_action_cue"),
				RequiresSeating:    jsonMapBool(meta, "requires_seating"),
				HasBakedBench:      jsonMapBool(meta, "has_baked_bench"),
				StyleVibe:          jsonMapString(meta, "style_vibe"),
				CameraHeightMode:   jsonMapString(meta, "camera_height_mode"),
				ContactPhysicsCN:   jsonMapString(meta, "contact_physics_cn"),
				ScaleAnchorCN:      jsonMapString(meta, "scale_anchor_cn"),
				CandidMicroExprCN:  jsonMapString(meta, "candid_micro_expr_cn"),
				ThirdsAnchor:       jsonMapString(meta, "thirds_anchor"),
				SubjectHeightRatio: jsonMapFloat(meta, "subject_height_ratio"),
				HeadroomRatio:      jsonMapFloat(meta, "headroom_ratio"),
				CompositionCN:      jsonMapString(meta, "composition_cn"),
				SceneGroupID:       poseSceneGroupID,
				SceneTags:          meta["scene_tags"],
				ActionPromptCN:     actionPrompt,
				PassCount:          it.PassCount,
				RejectCount:        it.RejectCount,
				FilePath:           it.FilePath,
				FileURL:            it.FileURL,
			})
		case model.JdVisualAssetKindEnvSheet:
			var meta map[string]any
			_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			envPrompt := strings.TrimSpace(it.PromptText)
			if envPrompt == "" {
				envPrompt = jsonMapString(meta, "env_prompt_cn")
			}
			var palettes any
			if meta != nil {
				palettes = meta["palettes"]
			}
			if palettes == nil {
				palettes = []any{}
			}
			snap.EnvSheets = append(snap.EnvSheets, model.JdVisualAssetSnapshotEnv{
				AssetUID:           it.AssetUID,
				Title:              jsonMapString(meta, "title"),
				Slot:               it.Slot,
				SceneGroupID:       it.SceneGroupID,
				ViewIndex:          it.ViewIndex,
				LightingTag:        it.LightingTag,
				EnvVariant:         it.EnvVariant,
				SpaceType:          jsonMapString(meta, "space_type"),
				Placement:          jsonMapString(meta, "placement"),
				SceneUsage:         it.SceneUsage,
				SpaceEnv:           it.SpaceEnv,
				CarrierType:        jsonMapString(meta, "carrier_type"),
				SubSurface:         jsonMapString(meta, "sub_surface"),
				StyleVibe:          jsonMapString(meta, "style_vibe"),
				CameraHeightMode:   jsonMapString(meta, "camera_height_mode"),
				FloorY:             jsonMapFloat(meta, "floor_y"),
				CompositionCN:      jsonMapString(meta, "composition_cn"),
				SeasonTag:          it.SeasonTag,
				AssetStatus:        it.AssetStatus,
				CameraPitch:        jsonMapString(meta, "camera_pitch"),
				DHash:              jsonMapString(meta, "dhash"),
				GreenFoliageRatio:  jsonMapFloat(meta, "green_foliage_ratio"),
				HasGreenFoliageStat: jsonMapBool(meta, "has_green_foliage_stat") || (meta != nil && meta["green_foliage_ratio"] != nil),
				IsIndoor:           jsonMapBoolPtr(meta, "is_indoor"),
				HasSeating:         jsonMapBoolPtr(meta, "has_seating"),
				HasBench:           jsonMapBoolPtr(meta, "has_bench"),
				SeatingType:        jsonMapString(meta, "seating_type"),
				HasWallOrRail:      jsonMapBoolPtr(meta, "has_wall_or_rail"),
				HasSteps:           jsonMapBoolPtr(meta, "has_steps"),
				OpenWalkway:        jsonMapBoolPtr(meta, "open_walkway"),
				IsToneOutlier:      jsonMapBoolPtr(meta, "is_tone_outlier"),
				CarrierTagV2:       jsonMapBool(meta, "carrier_tag_v2"),
				AestheticTier:      jsonMapString(meta, "aesthetic_tier"),
				SceneStyle:         jsonMapString(meta, "scene_style"),
				HasInpaintArtifact: jsonMapBoolPtr(meta, "has_inpaint_artifact"),
				ViewUsable:         jsonMapBoolPtr(meta, "view_usable"),
				AestheticAuditV1:   jsonMapBool(meta, "aesthetic_audit_v1"),
				SceneTags:          meta["scene_tags"],
				BodyZone:           jsonMapString(meta, "body_zone"),
				SuitableZones:      meta["suitable_zones"],
				SuitableCategories: meta["suitable_categories"],
				SuitableTags:       meta["suitable_tags"],
				SceneType:          jsonMapString(meta, "scene_type"),
				CatL1:              jsonMapString(meta, "cat_l1"),
				CatL2:              jsonMapString(meta, "cat_l2"),
				CatL3:              it.CatL3,
				ProductMode:        it.ProductMode,
				Palettes:           palettes,
				EnvPromptCN:        envPrompt,
				EnvVisualFacts:     jsonMapString(meta, "env_visual_facts"),
				DisallowSeated:     jsonMapBoolPtr(meta, "disallow_seated"),
				PassCount:          it.PassCount,
				RejectCount:        it.RejectCount,
				FilePath:           it.FilePath,
				FileURL:            it.FileURL,
			})
		case model.JdVisualAssetKindColorHarmony:
			var meta map[string]any
			if json.Unmarshal([]byte(it.MetaJSON), &meta) == nil && len(meta) > 0 {
				if bucket, ok := meta["bucket"].(string); ok && strings.TrimSpace(bucket) != "" {
					bKey := strings.TrimSpace(bucket)
					if rule, ok2 := meta["rule"].(map[string]any); ok2 {
						if it.FilePath != "" && (jsonMapString(rule, "file_path") == "" || strings.HasSuffix(strings.ToLower(jsonMapString(rule, "file_path")), ".png")) {
							rule["file_path"] = it.FilePath
						}
						if it.FileURL != "" && (jsonMapString(rule, "file_url") == "" || strings.HasPrefix(it.FileURL, "http")) {
							rule["file_url"] = it.FileURL
						}
						if t := jsonMapString(meta, "title"); t != "" && jsonMapString(rule, "title") == "" {
							rule["title"] = t
						}
						if it.CatL3 != "" && jsonMapString(rule, "cat_l3") == "" {
							rule["cat_l3"] = it.CatL3
						}
						if it.BodyZone != "" && jsonMapString(rule, "body_zone") == "" {
							rule["body_zone"] = it.BodyZone
						}
						for _, ck := range []string{"base_bucket", "primary_hex", "color_family"} {
							if v := jsonMapString(meta, ck); v != "" && jsonMapString(rule, ck) == "" {
								rule[ck] = v
							}
						}
						if iu, hasIU := meta["is_universal"]; hasIU && rule["is_universal"] == nil {
							rule["is_universal"] = iu
						}
						if zo, hasZO := meta["zone_overrides"]; hasZO && rule["zone_overrides"] == nil {
							rule["zone_overrides"] = zo
						}
						snap.ColorHarmonyMatrix[bKey] = rule
					} else {
						if it.FilePath != "" {
							meta["file_path"] = it.FilePath
						}
						if it.FileURL != "" {
							meta["file_url"] = it.FileURL
						}
						if it.CatL3 != "" && jsonMapString(meta, "cat_l3") == "" {
							meta["cat_l3"] = it.CatL3
						}
						if it.BodyZone != "" && jsonMapString(meta, "body_zone") == "" {
							meta["body_zone"] = it.BodyZone
						}
						snap.ColorHarmonyMatrix[bKey] = meta
					}
				} else {
					for k, v := range meta {
						snap.ColorHarmonyMatrix[k] = v
					}
				}
			}
		case model.JdVisualAssetKindPersonaCard:
			var single map[string]any
			if json.Unmarshal([]byte(it.MetaJSON), &single) == nil && len(single) > 0 {
				if cardsRaw, ok := single["cards"].([]any); ok {
					for _, c := range cardsRaw {
						if cm, ok2 := c.(map[string]any); ok2 {
							snap.PersonaCards = append(snap.PersonaCards, cm)
						}
					}
				} else {
					if it.AssetUID != "" && jsonMapString(single, "asset_uid") == "" {
						single["asset_uid"] = it.AssetUID
					}
					isDynamicPersona := jsonMapBool(single, "prompt_only") || (strings.HasPrefix(it.AssetUID, "persona:PERSONA-DYN-") && strings.TrimSpace(it.FilePath) == "" && strings.TrimSpace(it.FileURL) == "")
					if isDynamicPersona {
						delete(single, "file_path")
						delete(single, "file_url")
						delete(single, "fileUrl")
						delete(single, "image_path")
						delete(single, "thumb_url")
					} else {
						if it.FilePath != "" {
							single["file_path"] = it.FilePath
						}
						if it.FileURL != "" {
							single["file_url"] = it.FileURL
						}
						if jsonMapString(single, "persona_mode") == "" {
							single["persona_mode"] = "multiview_16x9"
						}
						single["prompt_only"] = false
						if strings.TrimSpace(it.Gender) != "" && jsonMapString(single, "gender") == "" {
							single["gender"] = it.Gender
						}
						if it.Title != "" && jsonMapString(single, "title") == "" {
							single["title"] = it.Title
						}
						single["usage_count"] = snapUsageSummary.AssetCounts[it.AssetUID]
					}
					if jsonMapString(single, "prompt_anchor") == "" {
						paParts := make([]string, 0, 4)
						if ap := strings.TrimSpace(jsonMapString(single, "distilled_appearance_cn")); ap != "" {
							paParts = append(paParts, strings.TrimRight(ap, "。 "))
						} else {
							ageS := strings.TrimSpace(jsonMapString(single, "age"))
							gS := strings.ToLower(strings.TrimSpace(jsonMapString(single, "gender")))
							gLabel := "东亚女性素人"
							if gS == "male" || gS == "男" {
								gLabel = "东亚男性素人"
							}
							if ageS != "" {
								paParts = append(paParts, ageS+gLabel)
							} else {
								paParts = append(paParts, gLabel)
							}
							if fb := strings.TrimSpace(jsonMapString(single, "face_bone")); fb != "" {
								paParts = append(paParts, fb)
							}
							if hr := strings.TrimSpace(jsonMapString(single, "hair")); hr != "" {
								paParts = append(paParts, hr)
							}
						}
						if ex := strings.TrimSpace(jsonMapString(single, "expression")); ex != "" {
							paParts = append(paParts, ex)
						}
						if len(paParts) > 0 {
							single["prompt_anchor"] = strings.Join(paParts, "，")
						}
					}
					snap.PersonaCards = append(snap.PersonaCards, single)
				}
			} else {
				var arr []map[string]any
				if json.Unmarshal([]byte(it.MetaJSON), &arr) == nil {
					snap.PersonaCards = append(snap.PersonaCards, arr...)
				}
			}
		case model.JdVisualAssetKindCameraCard:
			var single map[string]any
			if json.Unmarshal([]byte(it.MetaJSON), &single) == nil && len(single) > 0 {
				if cardsRaw, ok := single["cards"].([]any); ok {
					for _, c := range cardsRaw {
						if cm, ok2 := c.(map[string]any); ok2 {
							snap.CameraRules = append(snap.CameraRules, cm)
							snap.CameraLightingCards = append(snap.CameraLightingCards, cm)
						}
					}
				} else {
					if it.AssetUID != "" && jsonMapString(single, "asset_uid") == "" {
						single["asset_uid"] = it.AssetUID
					}
					if it.FilePath != "" && jsonMapString(single, "file_path") == "" {
						single["file_path"] = it.FilePath
					}
					if it.FileURL != "" && jsonMapString(single, "file_url") == "" {
						single["file_url"] = it.FileURL
					}
					snap.CameraRules = append(snap.CameraRules, single)
					snap.CameraLightingCards = append(snap.CameraLightingCards, single)
				}
			} else {
				var arr []map[string]any
				if json.Unmarshal([]byte(it.MetaJSON), &arr) == nil {
					snap.CameraRules = append(snap.CameraRules, arr...)
					snap.CameraLightingCards = append(snap.CameraLightingCards, arr...)
				}
			}
		case model.JdVisualAssetKindLightingRule:
			var single map[string]any
			if json.Unmarshal([]byte(it.MetaJSON), &single) == nil && len(single) > 0 {
				if it.AssetUID != "" && jsonMapString(single, "asset_uid") == "" {
					single["asset_uid"] = it.AssetUID
				}
				if _, ok := single["prompt_only"]; !ok {
					single["prompt_only"] = true
				}
				snap.LightingRules = append(snap.LightingRules, single)
			} else {
				var arr []map[string]any
				if json.Unmarshal([]byte(it.MetaJSON), &arr) == nil {
					snap.LightingRules = append(snap.LightingRules, arr...)
				}
			}
		case model.JdVisualAssetKindSceneRecipe:
			var meta map[string]any
			_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			if meta == nil {
				meta = map[string]any{}
			}
			recipeID := jsonMapString(meta, "recipe_id")
			if recipeID == "" {
				recipeID = strings.TrimPrefix(strings.TrimSpace(it.AssetUID), "recipe:")
			}
			recipeObj, _ := meta["recipe"].(map[string]any)
			microObj, _ := meta["micro_variants"].(map[string]any)
			colorDNAObj, _ := meta["color_dna"].(map[string]any)
			toneKey := jsonMapString(meta, "tone_key")
			if toneKey == "" && colorDNAObj != nil {
				toneKey = jsonMapString(colorDNAObj, "tone_key")
			}
			var emptyGridPath, emptyGridURL, emptyGridSha string
			var emptyPanelPaths, emptyPanelURLs []string
			if esa, okESA := meta["empty_scene_assets"].(map[string]any); okESA {
				emptyGridPath = strings.TrimSpace(jsonMapString(esa, "grid_file_path"))
				emptyGridURL = strings.TrimSpace(jsonMapString(esa, "grid_file_url"))
				emptyGridSha = strings.TrimSpace(jsonMapString(esa, "grid_sha256"))
				if rawPP, okPP := esa["panel_file_paths"].([]any); okPP {
					for _, rp := range rawPP {
						if s := strings.TrimSpace(fmt.Sprintf("%v", rp)); s != "" && s != "<nil>" {
							emptyPanelPaths = append(emptyPanelPaths, s)
						}
					}
				}
				if rawPU, okPU := esa["panel_file_urls"].([]any); okPU {
					for _, rp := range rawPU {
						if s := strings.TrimSpace(fmt.Sprintf("%v", rp)); s != "" && s != "<nil>" {
							emptyPanelURLs = append(emptyPanelURLs, s)
						}
					}
				}
			}
			if emptyGridPath == "" {
				emptyGridPath = strings.TrimSpace(it.FilePath)
			}
			if emptyGridURL == "" {
				emptyGridURL = strings.TrimSpace(it.FileURL)
			}
			hasEmpty := emptyGridPath != "" || emptyGridURL != ""
			snap.SceneRecipes = append(snap.SceneRecipes, model.JdVisualAssetSnapshotRecipe{
				AssetUID:           it.AssetUID,
				RecipeID:           recipeID,
				Title:              it.Title,
				SourceFolder:       jsonMapString(meta, "source_folder"),
				CatL1:              it.CatL1,
				CatL2:              it.CatL2,
				SceneCategory:      it.SceneCategory,
				ProductMode:        it.ProductMode,
				CategoryDomain:     it.CategoryDomain,
				PresenceMode:       it.PresenceMode,
				AgeGroup:           it.AgeGroup,
				SubjectMode:        it.SubjectMode,
				Gender:             it.Gender,
				PoseGenderAffinity: jsonMapString(meta, "pose_gender_affinity"),
				SilhouetteFit:      it.SilhouetteFit,
				CollarHoodRequired: it.CollarHoodRequired,
				HasBackPose:        it.HasBackPose,
				StyleCluster:       it.StyleCluster,
				SensorPreset:       it.SensorPreset,
				ToneKey:            toneKey,
				ColorDNA:           colorDNAObj,
				IsIndoor:           jsonMapBool(meta, "is_indoor"),
				SeasonTag:          it.SeasonTag,
				AestheticScore:     it.AestheticScore,
				AssetStatus:        it.AssetStatus,
				QAPassCount:        it.QAPassCount,
				QAWarnCount:        it.QAWarnCount,
				QAFailCount:        it.QAFailCount,
				PassCount:          it.PassCount,
				ExcellentCount:     it.ExcellentCount,
				RejectCount:        it.RejectCount,
				QAPassRate:         it.QAPassRate,
				EffectiveWeight:    it.EffectiveWeight,
				HasEmptyScene:      hasEmpty,
				EmptyGridPath:      emptyGridPath,
				EmptyGridURL:       emptyGridURL,
				EmptyPanelPaths:    emptyPanelPaths,
				EmptyPanelURLs:     emptyPanelURLs,
				EmptyGridSha256:    emptyGridSha,
				Recipe:             recipeObj,
				MicroVariants:      microObj,
			})
		}
	}

	dir := s.JdVisualAssetsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	recipesPath := filepath.Join(dir, "category_shot_recipes.json")
	if rawRec, rErr := os.ReadFile(recipesPath); rErr == nil && len(rawRec) > 0 {
		var recipes map[string]any
		if json.Unmarshal(rawRec, &recipes) == nil && len(recipes) > 0 {
			snap.CategoryShotRecipes = recipes
		}
	}
	isV7Snap := len(snap.CategoryShotRecipes) > 0
	if !isV7Snap {
		for _, p := range snap.Poses {
			if p.PoseCategory == "handheld_closeup" || p.PoseCategory == "still_layout" || p.PoseCategory == "floor_layout" || p.IsShapeArchetype {
				isV7Snap = true
				break
			}
		}
	}
	if !isV7Snap {
		for _, e := range snap.EnvSheets {
			if e.CarrierType == "floor_surface" {
				isV7Snap = true
				break
			}
		}
	}
	if len(snap.SceneRecipes) > 0 {
		snap.SchemaVersion = "8.0.0"
	} else if isV7Snap {
		snap.SchemaVersion = "7.2.0"
	}
	payload, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, err
	}
	target := s.JdVisualAssetsSnapshotPath()
	tmp := fmt.Sprintf("%s.tmp.%d.%d", target, os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	// 同步原子输出轻量级快照 scene_recipes_snapshot.json，包含摄影剧本（含实拍空镜路径）与 16:9 人物多视图资产池
	mvPersonas := make([]map[string]any, 0, len(snap.PersonaCards))
	for _, pc := range snap.PersonaCards {
		if strings.EqualFold(jsonMapString(pc, "persona_mode"), "multiview_16x9") ||
			(!jsonMapBool(pc, "prompt_only") && (jsonMapString(pc, "file_path") != "" || jsonMapString(pc, "file_url") != "")) {
			mvPersonas = append(mvPersonas, pc)
		}
	}
	liteSnap := model.JdVisualAssetSnapshot{
		UpdatedAt:     snap.UpdatedAt,
		SchemaVersion: "9.0.0",
		Poses:         []model.JdVisualAssetSnapshotPose{},
		EnvSheets:     []model.JdVisualAssetSnapshotEnv{},
		SceneRecipes:  snap.SceneRecipes,
		PersonaCards:  mvPersonas,
	}
	if litePayload, lErr := json.Marshal(liteSnap); lErr == nil {
		liteTarget := s.JdSceneRecipesSnapshotPath()
		liteTmp := fmt.Sprintf("%s.tmp.%d.%d", liteTarget, os.Getpid(), time.Now().UnixNano())
		if os.WriteFile(liteTmp, litePayload, 0o644) == nil {
			if os.Rename(liteTmp, liteTarget) != nil {
				_ = os.Remove(liteTmp)
			}
		}
	}
	return snap, nil
}

// JdSceneRecipesSnapshotPath 返回仅供 recipe_grid 极速读取的轻量级纯摄影剧本快照路径。
func (s *Store) JdSceneRecipesSnapshotPath() string {
	return filepath.Join(s.JdVisualAssetsDir(), "scene_recipes_snapshot.json")
}

func jsonMapBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return false
	}
	b, ok := v.(bool)
	return ok && b
}

func jsonMapBoolPtr(m map[string]any, key string) *bool {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	b, ok := v.(bool)
	if !ok {
		return nil
	}
	return &b
}

func jsonMapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func jsonMapFloat(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	default:
		return 0
	}
}

func jsonMapStringSlice(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}

// SaveJdVisualEnvStage2Facts 将 Stage-2 VLM 提取的空镜环境真值与禁忌写入视觉资产 meta_json 并刷新快照，供全库跨商品/跨槽位复用。
func (s *Store) SaveJdVisualEnvStage2Facts(envUID, envVisualFacts string, disallowSeated bool) (bool, error) {
	if s == nil || s.db == nil {
		return false, nil
	}
	cleanFacts := strings.TrimSpace(envVisualFacts)
	cleanUID := strings.TrimSpace(envUID)
	if cleanFacts == "" || cleanUID == "" {
		return false, nil
	}
	it, err := s.GetJdVisualAssetByUID(cleanUID)
	if err != nil {
		return false, err
	}
	if it == nil && !strings.HasPrefix(cleanUID, "env:") {
		it, err = s.GetJdVisualAssetByUID("env:" + cleanUID)
		if err != nil {
			return false, err
		}
	}
	if it == nil {
		return false, nil
	}
	meta := unmarshalVisualMeta(it.MetaJSON)
	if meta == nil {
		meta = map[string]any{}
	}
	existingFacts := jsonMapString(meta, "env_visual_facts")
	existingDisallow := jsonMapBoolPtr(meta, "disallow_seated")
	changed := false
	if existingFacts == "" {
		meta["env_visual_facts"] = cleanFacts
		changed = true
	}
	if existingDisallow == nil || (*existingDisallow != disallowSeated && disallowSeated) {
		meta["disallow_seated"] = disallowSeated
		changed = true
	}
	if !changed {
		return false, nil
	}
	b, mErr := json.Marshal(meta)
	if mErr != nil {
		return false, mErr
	}
	now := time.Now().Unix()
	if _, uErr := s.db.Exec(
		`UPDATE jd_visual_assets SET meta_json = ?, updated_at = ? WHERE id = ?`,
		string(b), now, it.ID,
	); uErr != nil {
		return false, uErr
	}
	snapPath := s.JdVisualAssetsSnapshotPath()
	if rawSnap, rErr := os.ReadFile(snapPath); rErr == nil && len(rawSnap) > 0 {
		var snap model.JdVisualAssetSnapshot
		if json.Unmarshal(rawSnap, &snap) == nil && len(snap.EnvSheets) > 0 {
			patched := false
			for idx := range snap.EnvSheets {
				if snap.EnvSheets[idx].AssetUID == it.AssetUID {
					if snap.EnvSheets[idx].EnvVisualFacts == "" {
						snap.EnvSheets[idx].EnvVisualFacts = cleanFacts
					}
					if snap.EnvSheets[idx].DisallowSeated == nil || disallowSeated {
						v := disallowSeated
						snap.EnvSheets[idx].DisallowSeated = &v
					}
					patched = true
					break
				}
			}
			if patched {
				if payload, pErr := json.MarshalIndent(&snap, "", "  "); pErr == nil {
					tmp := fmt.Sprintf("%s.tmp.%d.%d", snapPath, os.Getpid(), time.Now().UnixNano())
					if os.WriteFile(tmp, payload, 0o644) == nil {
						if os.Rename(tmp, snapPath) == nil {
							return true, nil
						}
						_ = os.Remove(tmp)
					}
				}
			}
		}
	}
	_, _ = s.RefreshJdVisualAssetsSnapshot()
	return true, nil
}
