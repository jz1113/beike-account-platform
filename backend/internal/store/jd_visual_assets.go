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
	if bz := jsonMapString(meta, "body_zone"); bz != "" {
		it.BodyZone = bz
	} else if it.ProductMode == "object" {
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
	if len(items) == 0 {
		_, rErr := s.RefreshJdVisualAssetsSnapshot()
		return 0, 0, rErr
	}
	now := time.Now().Unix()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	existing := make(map[string]int64)
	rows, qErr := tx.Query(`SELECT asset_uid, id FROM jd_visual_assets`)
	if qErr != nil {
		err = qErr
		return 0, 0, err
	}
	for rows.Next() {
		var uid string
		var id int64
		if sErr := rows.Scan(&uid, &id); sErr == nil {
			existing[uid] = id
		}
	}
	_ = rows.Close()

	for i := range items {
		it := items[i]
		normalizeJdVisualAssetItem(&it, now)
		if it.AssetUID == "" || it.AssetKind == "" {
			continue
		}
		hasBackInt := 0
		if it.HasBackPose {
			hasBackInt = 1
		}
		enabledInt := 0
		if it.Enabled {
			enabledInt = 1
		}
		if id, ok := existing[it.AssetUID]; ok && id > 0 {
			_, uErr := tx.Exec(
				`UPDATE jd_visual_assets
				 SET asset_kind = ?, slot = ?, cat_l3 = ?, product_mode = ?, gender = ?,
				     has_back_pose = ?, prompt_text = ?, meta_json = ?, file_path = ?, file_url = ?,
				     source_batch = ?, updated_at = ?
				 WHERE id = ?`,
				it.AssetKind, it.Slot, it.CatL3, it.ProductMode, it.Gender,
				hasBackInt, it.PromptText, it.MetaJSON, it.FilePath, it.FileURL,
				it.SourceBatch, now, id,
			)
			if uErr != nil {
				err = uErr
				return 0, 0, err
			}
			updated++
		} else {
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
			existing[it.AssetUID] = newID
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

func addVisualAssetCategories(set map[string]struct{}, catL3 string, meta map[string]any) {
	if c := strings.TrimSpace(catL3); c != "" {
		set[c] = struct{}{}
	}
	if meta != nil {
		if sc, ok := meta["suitable_categories"].([]any); ok {
			for _, item := range sc {
				if s, ok2 := item.(string); ok2 {
					if cs := strings.TrimSpace(s); cs != "" {
						set[cs] = struct{}{}
					}
				}
			}
		}
	}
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
	stats := model.JdVisualAssetStats{
		Categories:         make([]string, 0),
		PoseCategories:     make([]string, 0),
		EnvCategories:      make([]string, 0),
		SceneTypes:         make([]string, 0),
		EnvLightingTags:    make([]string, 0),
		RuleLightingTags:   make([]string, 0),
		ColorBuckets:       make([]string, 0),
		CameraFocalLengths: make([]string, 0),
	}
	rows, err := s.db.Query(`SELECT asset_uid, asset_kind, slot, cat_l3, enabled, meta_json FROM jd_visual_assets`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	catSet := make(map[string]struct{})
	poseCatSet := make(map[string]struct{})
	envCatSet := make(map[string]struct{})
	sceneTypeSet := make(map[string]struct{})
	envLightingSet := make(map[string]struct{})
	ruleLightingSet := make(map[string]struct{})
	colorBucketSet := make(map[string]struct{})
	focalSet := make(map[string]struct{})
	sceneGroupSet := make(map[string]struct{})

	for rows.Next() {
		var uid, kind, slot, catL3, metaJSON string
		var enabled int
		if sErr := rows.Scan(&uid, &kind, &slot, &catL3, &enabled, &metaJSON); sErr != nil {
			return stats, sErr
		}
		stats.Total++
		if enabled != 0 {
			stats.EnabledCount++
		}
		meta := unmarshalVisualMeta(metaJSON)
		switch kind {
		case model.JdVisualAssetKindPoseSingle:
			stats.PoseCount++
			addVisualAssetCategories(poseCatSet, catL3, meta)
		case model.JdVisualAssetKindEnvSheet:
			stats.EnvCount++
			addVisualAssetCategories(envCatSet, catL3, meta)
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
			}
		case model.JdVisualAssetKindColorHarmony:
			stats.ColorCount++
			stats.CardCount++
			cb := normalizeVisualColorBucket(jsonMapString(meta, "bucket"))
			if cb == "" {
				cb = normalizeVisualColorBucket(slot)
			}
			if cb != "" {
				colorBucketSet[cb] = struct{}{}
			}
		case model.JdVisualAssetKindPersonaCard:
			stats.PersonaCount++
			stats.CardCount++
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
		}
		addVisualAssetCategories(catSet, catL3, meta)
	}
	stats.SceneGroupCount = len(sceneGroupSet)
	stats.Categories = sortedSetKeys(catSet)
	stats.PoseCategories = sortedSetKeys(poseCatSet)
	stats.EnvCategories = sortedSetKeys(envCatSet)
	stats.SceneTypes = sortedSetKeys(sceneTypeSet)
	stats.EnvLightingTags = sortedSetKeys(envLightingSet)
	stats.RuleLightingTags = sortedSetKeys(ruleLightingSet)
	stats.ColorBuckets = sortedSetKeys(colorBucketSet)
	stats.CameraFocalLengths = sortedSetKeys(focalSet)
	sort.Slice(stats.CameraFocalLengths, func(i, j int) bool {
		ni, _ := strconv.Atoi(strings.TrimSuffix(stats.CameraFocalLengths[i], "mm"))
		nj, _ := strconv.Atoi(strings.TrimSuffix(stats.CameraFocalLengths[j], "mm"))
		if ni != nj {
			return ni < nj
		}
		return stats.CameraFocalLengths[i] < stats.CameraFocalLengths[j]
	})
	return stats, nil
}

// ListJdVisualAssets 按条件筛选视觉资产，同时返回全量统计 stats。
func (s *Store) ListJdVisualAssets(filter model.JdVisualAssetFilter) ([]model.JdVisualAssetItem, model.JdVisualAssetStats, error) {
	stats, err := s.GetJdVisualAssetStats()
	if err != nil {
		return nil, stats, err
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
		return nil, stats, err
	}
	defer rows.Close()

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
	items := make([]model.JdVisualAssetItem, 0)
	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			return nil, stats, sErr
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
		items = append(items, it)
	}
	return items, stats, nil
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

// PurgeAllJdVisualAssets 清空全部旧视觉资产数据库记录、托管图片目录并重置系统快照。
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
	} {
		subDir := filepath.Clean(filepath.Join(baseRoot, kind))
		if strings.HasPrefix(subDir, baseRoot+string(filepath.Separator)) {
			_ = os.RemoveAll(subDir)
		}
	}

	if _, snapErr := s.RefreshJdVisualAssetsSnapshot(); snapErr != nil {
		return deleted, snapErr
	}
	s.InvalidateStatsCache()
	return deleted, nil
}

// RefreshJdVisualAssetsSnapshot 从数据库读取全部已启用视觉资产，并原子写入 <DataDir>/jd_visual_assets/index_snapshot.json。
func (s *Store) RefreshJdVisualAssetsSnapshot() (*model.JdVisualAssetSnapshot, error) {
	snap := &model.JdVisualAssetSnapshot{
		UpdatedAt:           time.Now().Unix(),
		Poses:               make([]model.JdVisualAssetSnapshotPose, 0),
		EnvSheets:           make([]model.JdVisualAssetSnapshotEnv, 0),
		ColorHarmonyMatrix:  make(map[string]any),
		PersonaCards:        make([]map[string]any, 0),
		CameraRules:         make([]map[string]any, 0),
		LightingRules:       make([]map[string]any, 0),
		CameraLightingCards: make([]map[string]any, 0),
	}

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
		switch it.AssetKind {
		case model.JdVisualAssetKindPoseSingle:
			var meta map[string]any
			_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
			actionPrompt := strings.TrimSpace(it.PromptText)
			if actionPrompt == "" {
				actionPrompt = jsonMapString(meta, "action_prompt_cn")
			}
			snap.Poses = append(snap.Poses, model.JdVisualAssetSnapshotPose{
				AssetUID:           it.AssetUID,
				Title:              jsonMapString(meta, "title"),
				Slot:               it.Slot,
				BodyZone:           jsonMapString(meta, "body_zone"),
				ShotScale:          jsonMapString(meta, "shot_scale"),
				CatL3:              it.CatL3,
				SuitableCategories: meta["suitable_categories"],
				SuitableTags:       meta["suitable_tags"],
				ProductMode:        it.ProductMode,
				Gender:             it.Gender,
				AgeGroup:           jsonMapString(meta, "age_group"),
				HasBackPose:        it.HasBackPose,
				HeadDirection:      jsonMapString(meta, "head_direction"),
				HandGesture:        jsonMapString(meta, "hand_gesture"),
				PropGenericDesc:    jsonMapString(meta, "prop_generic_desc"),
				ExpressionCue:      jsonMapString(meta, "expression_cue"),
				MicroActionCue:     jsonMapString(meta, "micro_action_cue"),
				RequiresSeating:    jsonMapBool(meta, "requires_seating"),
				HasBakedBench:      jsonMapBool(meta, "has_baked_bench"),
				SceneTags:          meta["scene_tags"],
				ActionPromptCN:     actionPrompt,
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
				IsIndoor:           jsonMapBoolPtr(meta, "is_indoor"),
				HasSeating:         jsonMapBoolPtr(meta, "has_seating"),
				SceneTags:          meta["scene_tags"],
				BodyZone:           jsonMapString(meta, "body_zone"),
				SuitableZones:      meta["suitable_zones"],
				SuitableCategories: meta["suitable_categories"],
				SuitableTags:       meta["suitable_tags"],
				SceneType:          jsonMapString(meta, "scene_type"),
				CatL3:              it.CatL3,
				ProductMode:        it.ProductMode,
				Palettes:           palettes,
				EnvPromptCN:        envPrompt,
				FilePath:           it.FilePath,
				FileURL:            it.FileURL,
			})
		case model.JdVisualAssetKindColorHarmony:
			var meta map[string]any
			if json.Unmarshal([]byte(it.MetaJSON), &meta) == nil && len(meta) > 0 {
				if bucket, ok := meta["bucket"].(string); ok && strings.TrimSpace(bucket) != "" {
					bKey := strings.TrimSpace(bucket)
					if rule, ok2 := meta["rule"].(map[string]any); ok2 {
						if it.FilePath != "" && jsonMapString(rule, "file_path") == "" {
							rule["file_path"] = it.FilePath
						}
						if it.FileURL != "" && jsonMapString(rule, "file_url") == "" {
							rule["file_url"] = it.FileURL
						}
						if t := jsonMapString(meta, "title"); t != "" && jsonMapString(rule, "title") == "" {
							rule["title"] = t
						}
						if zo, hasZO := meta["zone_overrides"]; hasZO && rule["zone_overrides"] == nil {
							rule["zone_overrides"] = zo
						}
						snap.ColorHarmonyMatrix[bKey] = rule
					} else {
						if it.FilePath != "" && jsonMapString(meta, "file_path") == "" {
							meta["file_path"] = it.FilePath
						}
						if it.FileURL != "" && jsonMapString(meta, "file_url") == "" {
							meta["file_url"] = it.FileURL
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
					if it.FilePath != "" && jsonMapString(single, "file_path") == "" {
						single["file_path"] = it.FilePath
					}
					if it.FileURL != "" && jsonMapString(single, "file_url") == "" {
						single["file_url"] = it.FileURL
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
		}
	}

	dir := s.JdVisualAssetsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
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
	return snap, nil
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
