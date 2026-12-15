package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
	xdraw "golang.org/x/image/draw"
	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const maxVisualAssetUnzipTotalBytes int64 = 512 << 20

var allowedVisualAssetFileKinds = map[string]bool{
	model.JdVisualAssetKindPoseSingle:   true,
	model.JdVisualAssetKindEnvSheet:     true,
	model.JdVisualAssetKindColorHarmony: true,
	model.JdVisualAssetKindPersonaCard:  true,
	model.JdVisualAssetKindCameraCard:   true,
	model.JdVisualAssetKindLightingRule: true,
	model.JdVisualAssetKindSceneRecipe:  true,
	"composed_preview":                  true,
}

var objectCategoryKeywords = []string{
	"户外照明", "露营桌椅", "户外工具", "帐篷", "垫子",
	"头灯", "手电", "营地灯", "强光灯", "探照灯", "露营灯", "野营灯",
}

func inferVisualAssetProductMode(rawMode, catL3, promptText string) string {
	m := strings.ToLower(strings.TrimSpace(rawMode))
	if m == "wearable" || m == "object" {
		return m
	}
	joined := strings.ToLower(catL3 + " " + promptText)
	for _, kw := range objectCategoryKeywords {
		if strings.Contains(joined, kw) {
			return "object"
		}
	}
	return "wearable"
}

func isWearableCategoryName(catL3 string) bool {
	c := strings.TrimSpace(catL3)
	if c == "" {
		return false
	}
	return inferVisualAssetProductMode("", c, "") == "wearable"
}

func inferBackPoseFromFields(explicit *bool, cameraAngle, headDirection, actionPrompt string) bool {
	if explicit != nil {
		return *explicit
	}
	joined := cameraAngle + " " + headDirection + " " + actionPrompt
	for _, kw := range []string{"背影", "背面", "后背", "后视图", "从后", "后方俯拍"} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

// GET /api/jd/graphic/visual-assets
func (s *Server) handleListJdVisualAssets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(q.Get("page")))
	pageSize, _ := strconv.Atoi(firstVisualQueryParam(q, "pageSize", "page_size"))
	if pageSize > 500 {
		pageSize = 500
	}
	items, totalMatched, totalViews, stats, err := s.store.ListJdVisualAssetsPaged(model.JdVisualAssetFilter{
		Kind:          strings.TrimSpace(q.Get("kind")),
		CatL1:         firstVisualQueryParam(q, "catL1", "cat_l1"),
		CatL2:         firstVisualQueryParam(q, "catL2", "cat_l2"),
		CatL3:         strings.TrimSpace(q.Get("catL3")),
		Slot:          strings.TrimSpace(q.Get("slot")),
		ShotScale:     firstVisualQueryParam(q, "shotScale", "shot_scale"),
		BodyZone:      firstVisualQueryParam(q, "bodyZone", "body_zone"),
		Gender:        strings.TrimSpace(q.Get("gender")),
		AgeGroup:      firstVisualQueryParam(q, "ageGroup", "age_group"),
		EnvVariant:    firstVisualQueryParam(q, "envVariant", "env_variant"),
		SceneType:     firstVisualQueryParam(q, "sceneType", "scene_type"),
		ColorBucket:   firstVisualQueryParam(q, "colorBucket", "color_bucket"),
		LightingTag:   firstVisualQueryParam(q, "lightingTag", "lighting_tag"),
		FocalLength:   firstVisualQueryParam(q, "focalLength", "focal_length"),
		HasBackPose:   parseOptionalVisualBoolQuery(q, "hasBackPose", "has_back_pose"),
		ProductMode:   strings.TrimSpace(q.Get("productMode")),
		Enabled:       parseOptionalVisualBoolQuery(q, "enabled"),
		PosePool:      firstVisualQueryParam(q, "posePool", "pose_pool"),
		PoseCategory:  firstVisualQueryParam(q, "poseCategory", "pose_category"),
		SceneUsage:    firstVisualQueryParam(q, "sceneUsage", "scene_usage"),
		CarrierType:   firstVisualQueryParam(q, "carrierType", "carrier_type"),
		SpaceEnv:      firstVisualQueryParam(q, "spaceEnv", "space_env"),
		SeasonTag:     firstVisualQueryParam(q, "seasonTag", "season_tag"),
		AestheticTier: firstVisualQueryParam(q, "aestheticTier", "aesthetic_tier"),
		AssetStatus:        firstVisualQueryParam(q, "assetStatus", "asset_status"),
		CategoryDomain:     firstVisualQueryParam(q, "categoryDomain", "category_domain"),
		PresenceMode:       firstVisualQueryParam(q, "presenceMode", "presence_mode"),
		SubjectMode:        firstVisualQueryParam(q, "subjectMode", "subject_mode"),
		SilhouetteFit:      firstVisualQueryParam(q, "silhouetteFit", "silhouette_fit"),
		CollarHoodRequired: firstVisualQueryParam(q, "collarHoodRequired", "collar_hood_required"),
		SceneCategory:      firstVisualQueryParam(q, "sceneCategory", "scene_category"),
		StyleCluster:       firstVisualQueryParam(q, "styleCluster", "style_cluster"),
		SensorPreset:       firstVisualQueryParam(q, "sensorPreset", "sensor_preset"),
		ToneKey:            firstVisualQueryParam(q, "toneKey", "tone_key"),
		UsageFilter:        firstVisualQueryParam(q, "usageFilter", "usage_filter"),
		SortBy:        firstVisualQueryParam(q, "sortBy", "sort_by"),
		Keyword:       strings.TrimSpace(q.Get("keyword")),
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询视觉资产库失败："+err.Error())
		return
	}
	writeOK(w, map[string]any{
		"items":        items,
		"stats":        stats,
		"totalMatched": totalMatched,
		"totalViews":   totalViews,
	})
}

func firstVisualQueryParam(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

func parseOptionalVisualBoolQuery(q url.Values, keys ...string) *bool {
	raw := strings.ToLower(firstVisualQueryParam(q, keys...))
	switch raw {
	case "true", "1":
		v := true
		return &v
	case "false", "0":
		v := false
		return &v
	default:
		return nil
	}
}

// ImportVisualAssetsFromDir 扫描本机视觉资产目录并全量/增量导入数据库及索引快照，供 HTTP 与 CLI 共用。
func (s *Server) ImportVisualAssetsFromDir(importRoot, sourceBatch string, replaceAll bool) (map[string]any, int, error) {
	effectiveRoot := resolveEffectiveVisualAssetPackRoot(importRoot)
	if !hasVisualAssetPackMarkers(effectiveRoot) {
		return nil, http.StatusBadRequest, errors.New("未在资产包内识别到有效的视觉资产目录结构")
	}
	if strings.TrimSpace(sourceBatch) == "" {
		sourceBatch = filepath.Base(filepath.Clean(importRoot))
	}
	finalRoot := s.store.JdVisualAssetsDir()
	var (
		purgedCount int64
		items       []model.JdVisualAssetItem
		skipped     int
		err         error
	)
	if replaceAll {
		tmpStageDir, mErr := os.MkdirTemp("", "jd-visual-assets-stage-*")
		if mErr != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("创建视觉资产暂存目录失败：%w", mErr)
		}
		defer os.RemoveAll(tmpStageDir)
		items, skipped, err = s.collectAndStageVisualAssetsWithRoots(effectiveRoot, sourceBatch, finalRoot, tmpStageDir, nil, nil)
		if err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("扫描或解析视觉资产包失败：%w", err)
		}
		if len(items) == 0 {
			return nil, http.StatusBadRequest, errors.New("未在指定目录中识别到有效的摄影剧本（摄影剧本/*.json 或 导出汇总/摄影剧本汇总包.json）")
		}
		purged, pErr := s.store.PurgeAllJdVisualAssets()
		if pErr != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("清理旧版视觉资产失败：%w", pErr)
		}
		purgedCount = purged
		if mvErr := moveOrCopyVisualAssetsStage(tmpStageDir, finalRoot); mvErr != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("落盘新版视觉资产文件失败：%w", mvErr)
		}
	} else {
		var tombUIDs, tombGroups map[string]bool
		if s != nil && s.store != nil {
			tombUIDs, tombGroups, _ = s.store.GetDeletedVisualAssetTombstones()
		}
		items, skipped, err = s.collectAndStageVisualAssetsWithRoots(effectiveRoot, sourceBatch, finalRoot, finalRoot, tombUIDs, tombGroups)
		if err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("扫描或解析视觉资产包失败：%w", err)
		}
		if len(items) == 0 && skipped == 0 {
			return nil, http.StatusBadRequest, errors.New("未在指定目录中识别到有效的摄影剧本（摄影剧本/*.json 或 导出汇总/摄影剧本汇总包.json）")
		}
	}

	imported, updated, err := s.store.UpsertJdVisualAssetsBatchSkippingTombstones(items, !replaceAll)
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("视觉资产入库失败：%w", err)
	}
	_, stats, err := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("读取入库统计失败：%w", err)
	}

	return map[string]any{
		"purged":       purgedCount,
		"imported":     imported,
		"updated":      updated,
		"skipped":      skipped,
		"total":        stats.Total,
		"poseCount":    stats.PoseCount,
		"envCount":     stats.EnvCount,
		"cardCount":    stats.CardCount,
		"snapshotPath": s.store.JdVisualAssetsSnapshotPath(),
		"stats":        stats,
	}, http.StatusOK, nil
}

// POST /api/jd/graphic/visual-assets/import-bundle
func (s *Server) handleImportJdVisualAssetsBundle(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	var (
		importRoot  string
		sourceBatch string
		cleanupDir  string
		replaceAll  bool
	)
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
			writeErr(w, http.StatusBadRequest, "解析资产包上传表单失败："+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "请上传 .zip 格式视觉资产包（表单字段名 file）")
			return
		}
		defer file.Close()

		rawBytes, code, msg := readUploadedFileBytes(file, MaxVisualAssetBundleUploadBytes)
		if code != http.StatusOK {
			writeErr(w, code, msg)
			return
		}
		if len(rawBytes) == 0 {
			writeErr(w, http.StatusBadRequest, "上传的 .zip 资产包为空")
			return
		}
		tmpDir, err := os.MkdirTemp("", "jd-visual-assets-zip-*")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "创建临时解压目录失败")
			return
		}
		cleanupDir = tmpDir
		defer os.RemoveAll(cleanupDir)

		if err := safeExtractVisualAssetsZip(rawBytes, tmpDir); err != nil {
			writeErr(w, http.StatusBadRequest, "解压视觉资产包失败："+err.Error())
			return
		}
		importRoot = tmpDir
		sourceBatch = strings.TrimSpace(r.FormValue("sourceBatch"))
		if sourceBatch == "" && hdr != nil {
			sourceBatch = strings.TrimSuffix(filepath.Base(hdr.Filename), filepath.Ext(hdr.Filename))
		}
		ra := strings.ToLower(strings.TrimSpace(r.FormValue("replaceAll")))
		replaceAll = ra == "true" || ra == "1"
	} else {
		claims := getClaims(r)
		if claims == nil || claims.Role != "admin" {
			writeErr(w, http.StatusForbidden, "仅平台超级管理员允许通过 localDir 本地目录导入视觉资产，请改用 .zip 上传")
			return
		}
		var req struct {
			LocalDir    string `json:"localDir"`
			SourceBatch string `json:"sourceBatch"`
			ReplaceAll  bool   `json:"replaceAll"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求参数格式错误")
			return
		}
		dir := strings.TrimSpace(req.LocalDir)
		if dir == "" {
			writeErr(w, http.StatusBadRequest, "请提供本机资产目录 localDir 或上传 .zip 资产包")
			return
		}
		cleanDir := filepath.Clean(dir)
		st, err := os.Stat(cleanDir)
		if err != nil || !st.IsDir() {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("指定的本地目录不存在或不可访问：%s", cleanDir))
			return
		}
		importRoot = cleanDir
		sourceBatch = strings.TrimSpace(req.SourceBatch)
		if sourceBatch == "" {
			sourceBatch = filepath.Base(cleanDir)
		}
		replaceAll = req.ReplaceAll
	}

	res, code, err := s.ImportVisualAssetsFromDir(importRoot, sourceBatch, replaceAll)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}

	_, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	s.store.RecordBizLog(
		"jd_graphic", orgID, orgName, 0, actorName,
		"导入实拍视觉资产库",
		sourceBatch,
		fmt.Sprintf("清理=%v, 新增=%v, 更新=%v, 跳过=%v, 库内总计=%v", res["purged"], res["imported"], res["updated"], res["skipped"], res["total"]),
	)

	writeOK(w, res)
}

// PATCH /api/jd/graphic/visual-assets/{id}/enabled
func (s *Server) handleToggleJdVisualAssetEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的资产 ID")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	item, err := s.store.SetJdVisualAssetEnabled(id, req.Enabled)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新资产启停状态失败："+err.Error())
		return
	}
	if item == nil {
		writeErr(w, http.StatusNotFound, "视觉资产不存在")
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"item":  item,
		"stats": stats,
	})
}

// DELETE /api/jd/graphic/visual-assets/{id}
func (s *Server) handleDeleteJdVisualAsset(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的资产 ID")
		return
	}
	deletedItem, shouldRemoveFile, err := s.store.DeleteJdVisualAsset(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "删除视觉资产失败："+err.Error())
		return
	}
	if deletedItem == nil {
		writeErr(w, http.StatusNotFound, "视觉资产不存在")
		return
	}
	delRec := s.deleteVisualAssetPhysicalFiles(r.Context(), deletedItem, shouldRemoveFile)
	s.store.PurgeAllJdOrchestrateCaches()
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	var affectedPoses []string
	if deletedItem.AssetKind == model.JdVisualAssetKindPoseSingle && strings.TrimSpace(deletedItem.AssetUID) != "" {
		affectedPoses = []string{strings.TrimSpace(deletedItem.AssetUID)}
	}
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ActionType:       "asset_delete",
		Reasons:          []string{"人工删除视觉资产"},
		SceneGroupID:     strings.TrimSpace(deletedItem.SceneGroupID),
		AffectedPoseUIDs: affectedPoses,
		AssetDispositions: []model.JdAuditAssetDisposition{
			{
				AssetID:        deletedItem.ID,
				AssetUID:       deletedItem.AssetUID,
				AssetKind:      deletedItem.AssetKind,
				Disposition:    "delete",
				AssetTitle:     delRec.AssetTitle,
				PosePool:       delRec.PosePool,
				PurgeConfirmed: delRec.PurgeConfirmed,
			},
		},
		DeletedMedia: []model.JdAuditDeletedMedia{delRec},
		AuditorName:  actorName,
	})
	s.store.RecordBizLog(
		"jd_graphic", orgID, orgName, uid, actorName,
		"删除视觉资产",
		delRec.AssetTitle,
		fmt.Sprintf("UID=%s · 池位=%s · 文件=%s · 本地清理=%t · 云端清理=%t",
			deletedItem.AssetUID, deletedItem.PosePool, delRec.FileName, delRec.LocalDeleted, delRec.CloudDeleted),
	)
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"deleted":        true,
		"id":             id,
		"purgeConfirmed": delRec.PurgeConfirmed,
		"stats":          stats,
	})
}

func cleanupEmptyEnvGroupDir(baseRoot, dirPath string) {
	cleanDir := filepath.Clean(dirPath)
	for _, kind := range []string{model.JdVisualAssetKindEnvSheet, model.JdVisualAssetKindColorHarmony} {
		kindRoot := filepath.Clean(filepath.Join(baseRoot, kind))
		if cleanDir != kindRoot && strings.HasPrefix(cleanDir, kindRoot+string(filepath.Separator)) {
			entries, err := os.ReadDir(cleanDir)
			if err == nil && len(entries) == 0 {
				_ = os.Remove(cleanDir)
			}
			return
		}
	}
}

// PATCH /api/jd/graphic/visual-assets/scene-groups/{groupId}/enabled
func (s *Server) handleToggleJdVisualSceneGroupEnabled(w http.ResponseWriter, r *http.Request) {
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	if groupID == "" {
		writeErr(w, http.StatusBadRequest, "无效的空镜组 ID")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	updated, err := s.store.SetJdVisualSceneGroupEnabled(groupID, req.Enabled)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "更新空镜组启停状态失败："+err.Error())
		return
	}
	if updated == 0 {
		writeErr(w, http.StatusNotFound, "空镜组不存在")
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"sceneGroupId": groupID,
		"enabled":      req.Enabled,
		"updated":      updated,
		"stats":        stats,
	})
}

// DELETE /api/jd/graphic/visual-assets/scene-groups/{groupId}
func (s *Server) handleDeleteJdVisualSceneGroup(w http.ResponseWriter, r *http.Request) {
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	if groupID == "" {
		writeErr(w, http.StatusBadRequest, "无效的空镜组 ID")
		return
	}
	delMedia, deleted := s.deleteSceneGroupWithFiles(r.Context(), groupID)
	if deleted == 0 {
		writeErr(w, http.StatusNotFound, "空镜组不存在")
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	allPurged := len(delMedia) > 0
	cloudDeletedCnt := 0
	for _, dm := range delMedia {
		if dm.CloudDeleted {
			cloudDeletedCnt++
		}
		if !dm.PurgeConfirmed {
			allPurged = false
		}
	}
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ActionType:   "asset_delete",
		Reasons:      []string{"人工删除实景空镜组"},
		SceneGroupID: groupID,
		AssetDispositions: []model.JdAuditAssetDisposition{
			{
				AssetKind:      model.JdVisualAssetKindEnvSheet,
				SceneGroupID:   groupID,
				Disposition:    "delete",
				PurgeConfirmed: allPurged,
			},
		},
		DeletedMedia: delMedia,
		AuditorName:  actorName,
	})
	s.store.RecordBizLog(
		"jd_graphic", orgID, orgName, uid, actorName,
		"删除实景空镜组",
		groupID,
		fmt.Sprintf("删除视角=%d · 云端清理=%d · 完全确认=%t", deleted, cloudDeletedCnt, allPurged),
	)
	writeOK(w, map[string]any{
		"deleted":        true,
		"sceneGroupId":   groupID,
		"deletedCount":   deleted,
		"purgeConfirmed": allPurged,
		"stats":          stats,
	})
}

// DELETE /api/jd/graphic/visual-assets
func (s *Server) handlePurgeAllJdVisualAssets(w http.ResponseWriter, r *http.Request) {
	var allObjKeys []string
	if allItems, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{}); lErr == nil {
		seenKeys := make(map[string]struct{})
		for _, it := range allItems {
			for _, k := range []string{extractObjectKeyFromMetaJSON(it.MetaJSON), s.resolveManagedObjectKeyFromURL(it.FileURL)} {
				ck := strings.TrimPrefix(strings.TrimSpace(k), "/")
				if ck == "" {
					continue
				}
				if _, ok := seenKeys[ck]; !ok {
					seenKeys[ck] = struct{}{}
					allObjKeys = append(allObjKeys, ck)
				}
			}
		}
	}
	purged, err := s.store.PurgeAllJdVisualAssets()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "清空实拍视觉资产库失败："+err.Error())
		return
	}
	if len(allObjKeys) > 0 {
		go func(keys []string) {
			for _, k := range keys {
				s.deleteJdObjectBestEffort(context.Background(), k)
			}
		}(allObjKeys)
	}
	stats, _ := s.store.GetJdVisualAssetStats()
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	s.store.RecordBizLog(
		"jd_graphic", orgID, orgName, uid, actorName,
		"清空实拍视觉资产库",
		"all",
		fmt.Sprintf("删除记录=%d", purged),
	)
	writeOK(w, map[string]any{
		"purged": purged,
		"stats":  stats,
	})
}

// GET /api/jd/graphic/visual-assets/files/{kind}/{name...}
func (s *Server) handleServeJdVisualAssetFile(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	if claims == nil || (claims.Role != "admin" && !claims.HasProject("jd_graphic") && !claims.HasProject("jd_video")) {
		writeErr(w, http.StatusForbidden, "无权访问京东图文视觉资产文件")
		return
	}
	kind := strings.TrimSpace(r.PathValue("kind"))
	if !allowedVisualAssetFileKinds[kind] {
		writeErr(w, http.StatusBadRequest, "非法的资产分类路径")
		return
	}
	rawName := strings.TrimSpace(r.PathValue("name"))
	if rawName == "" || strings.HasPrefix(rawName, "/") || strings.HasSuffix(rawName, "/") || strings.Contains(rawName, `\`) {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	segs := strings.Split(rawName, "/")
	if len(segs) > 8 {
		writeErr(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || filepath.Base(seg) != seg {
			writeErr(w, http.StatusBadRequest, "无效的文件名")
			return
		}
	}
	root := filepath.Clean(filepath.Join(s.store.JdVisualAssetsDir(), kind))
	fullPath := filepath.Clean(filepath.Join(append([]string{root}, segs...)...))
	if !strings.HasPrefix(fullPath, root+string(filepath.Separator)) {
		writeErr(w, http.StatusBadRequest, "非法文件路径")
		return
	}
	preferThumb := strings.TrimSpace(r.URL.Query().Get("thumb")) == "1"
	st, err := os.Stat(fullPath)
	if err != nil || st.IsDir() {
		// 兼容存量/历史 .png URL 向瘦身 .jpg 文件平滑过渡
		if strings.HasSuffix(strings.ToLower(fullPath), ".png") {
			jpgCandidate := fullPath[:len(fullPath)-4] + ".jpg"
			if jSt, jErr := os.Stat(jpgCandidate); jErr == nil && !jSt.IsDir() {
				s.touchJdLocalAssetCache(jpgCandidate)
				serveLocalJdImageWithMemThumb(w, r, jpgCandidate, jSt, preferThumb, "")
				return
			}
		}
		// 若本地副本已被 LRU 淘汰且存在云端地址，返回 302 重定向到对象存储/CDN
		if asset, aErr := s.store.GetJdVisualAssetByLocalPath(fullPath); aErr == nil && asset != nil && isHTTPURL(asset.FileURL) {
			http.Redirect(w, r, asset.FileURL, http.StatusFound)
			return
		}
		writeErr(w, http.StatusNotFound, "视觉资产图片不存在")
		return
	}
	s.touchJdLocalAssetCache(fullPath)
	serveLocalJdImageWithMemThumb(w, r, fullPath, st, preferThumb, "")
}

// serveLocalJdImageWithMemThumb 使用纯内存有界 LRU（零磁盘缓存目录）提供本地图片缩略图缩放与强缓存直出。
func serveLocalJdImageWithMemThumb(w http.ResponseWriter, r *http.Request, fullPath string, st os.FileInfo, preferThumb bool, proxyCacheHeader string) {
	etag := fmt.Sprintf(`"%x-%x-%t"`, st.ModTime().UnixNano(), st.Size(), preferThumb)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !preferThumb {
		if proxyCacheHeader != "" {
			w.Header().Set("X-Proxy-Cache", proxyCacheHeader)
		}
		http.ServeFile(w, r, fullPath)
		return
	}

	cacheKey := fmt.Sprintf("local_thumb:%s:%d", fullPath, st.ModTime().UnixNano())
	if body, ct, hit := getJdProxyMemCache(cacheKey); hit && len(body) > 0 {
		if proxyCacheHeader != "" {
			w.Header().Set("X-Proxy-Cache", proxyCacheHeader+"-HIT")
		} else {
			w.Header().Set("X-Thumb-Cache", "HIT")
		}
		w.Header().Set("Content-Type", ct)
		_, _ = w.Write(body)
		return
	}

	rawBytes, rErr := os.ReadFile(fullPath)
	if rErr != nil || len(rawBytes) == 0 {
		http.ServeFile(w, r, fullPath)
		return
	}
	srcImg, _, dErr := image.Decode(bytes.NewReader(rawBytes))
	if dErr != nil || srcImg == nil {
		http.ServeFile(w, r, fullPath)
		return
	}
	sb := srcImg.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if srcW <= 0 || srcH <= 0 {
		http.ServeFile(w, r, fullPath)
		return
	}
	const maxThumbW = 480
	var dstImg image.Image = srcImg
	if srcW > maxThumbW {
		dstW := maxThumbW
		dstH := srcH * dstW / srcW
		if dstH < 1 {
			dstH = 1
		}
		rgba := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		xdraw.ApproxBiLinear.Scale(rgba, rgba.Bounds(), srcImg, sb, xdraw.Over, nil)
		dstImg = rgba
	}
	var outBuf bytes.Buffer
	if eErr := jpeg.Encode(&outBuf, dstImg, &jpeg.Options{Quality: 80}); eErr != nil || outBuf.Len() == 0 {
		http.ServeFile(w, r, fullPath)
		return
	}
	thumbBytes := outBuf.Bytes()
	putJdProxyMemCache(cacheKey, thumbBytes, "image/jpeg")
	if proxyCacheHeader != "" {
		w.Header().Set("X-Proxy-Cache", proxyCacheHeader+"-MISS")
	} else {
		w.Header().Set("X-Thumb-Cache", "MISS")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(thumbBytes)
}

// safeExtractVisualAssetsZip 安全解压 .zip 资产包并拦截 Zip Slip 与异常大文件。
func safeExtractVisualAssetsZip(zipBytes []byte, destDir string) error {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return errors.New("无效的 .zip 压缩包")
	}
	cleanDest := filepath.Clean(destDir)
	var totalWritten int64

	for _, zf := range zr.File {
		rawName := strings.ReplaceAll(zf.Name, "\\", "/")
		if strings.HasPrefix(rawName, "/") || strings.Contains(rawName, "..") {
			return fmt.Errorf("检测到不安全的压缩包路径：%s", zf.Name)
		}
		rel := filepath.ToSlash(filepath.Clean(rawName))
		if rel == "." || rel == "" || strings.HasPrefix(rel, "..") || strings.HasPrefix(rel, "__MACOSX") {
			continue
		}
		base := filepath.Base(rel)
		if base == ".DS_Store" || strings.HasPrefix(base, "._") || strings.Contains(rel, "/__pycache__/") || strings.HasPrefix(rel, "__pycache__/") {
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			continue
		}

		target := filepath.Clean(filepath.Join(cleanDest, filepath.FromSlash(rel)))
		if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(filepath.Separator)) {
			return fmt.Errorf("检测到 Zip Slip 路径穿越：%s", zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		outFile, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		const singleLimit = 64 << 20
		n, copyErr := io.Copy(outFile, io.LimitReader(rc, singleLimit+1))
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if n > singleLimit {
			return fmt.Errorf("压缩包内单文件 %s 超出 64MB 限制", rel)
		}
		totalWritten += n
		if totalWritten > maxVisualAssetUnzipTotalBytes {
			return errors.New("压缩包解压总大小超出 512MB 安全限制")
		}
	}
	return nil
}

func hasVisualAssetPackMarkers(dir string) bool {
	markers := []string{
		"动作",
		"场景",
		"色卡",
		"规则",
		"资产清单.json",
		"pose_singles",
		"env_sheets",
		"color_harmony",
		"cards",
		"asset_pack_manifest.json",
		"摄影剧本",
		"导出汇总",
		"剧本库总清单.json",
		"摄影剧本汇总包.json",
		"recipes",
		"exports",
		"manifest.json",
		"scene_recipes_bundle.json",
	}
	for _, m := range markers {
		if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

// resolveEffectiveVisualAssetPackRoot 自动识别中文直铺目录、系统视觉资产包/、03_system_assets_pack/、system_assets_pack/ 或单层包裹目录。
func resolveEffectiveVisualAssetPackRoot(root string) string {
	for _, candidate := range []string{"系统视觉资产包", "03_system_assets_pack", "system_assets_pack"} {
		packDir := filepath.Join(root, candidate)
		if st, err := os.Stat(packDir); err == nil && st.IsDir() && hasVisualAssetPackMarkers(packDir) {
			return packDir
		}
	}
	if hasVisualAssetPackMarkers(root) {
		return root
	}
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			sub := filepath.Join(root, ent.Name())
			for _, candidate := range []string{"系统视觉资产包", "03_system_assets_pack", "system_assets_pack"} {
				subPack := filepath.Join(sub, candidate)
				if st, sErr := os.Stat(subPack); sErr == nil && st.IsDir() && hasVisualAssetPackMarkers(subPack) {
					return subPack
				}
			}
			if hasVisualAssetPackMarkers(sub) {
				return sub
			}
		}
	}
	return root
}

// buildVisualAssetFileIndex 索引有效资产包目录下的全部图片文件，解决跨目录/zip 解压后 JSON 内旧绝对路径失效的问题。
func buildVisualAssetFileIndex(root string) map[string]string {
	byBase := make(map[string]string)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			return nil
		}
		base := d.Name()
		if _, exists := byBase[base]; !exists {
			byBase[base] = path
		}
		return nil
	})
	return byBase
}

func resolveAssetSourceImage(root string, byBase map[string]string, candidates ...string) string {
	cleanRoot := filepath.Clean(root)
	for _, raw := range candidates {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		// 1. 相对路径直接命中
		if !filepath.IsAbs(p) {
			joined := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(p)))
			if strings.HasPrefix(joined, cleanRoot+string(filepath.Separator)) {
				if st, err := os.Stat(joined); err == nil && !st.IsDir() {
					return joined
				}
			}
		} else {
			// 2. 尝试抽取 动作/...、场景/...、色卡/... 或 pose_singles/... 等后缀相对路径
			slash := filepath.ToSlash(p)
			for _, anchor := range []string{"/动作/", "/场景/", "/色卡/", "/规则/", "/pose_singles/", "/env_sheets/", "/color_harmony/", "/cards/"} {
				if idx := strings.Index(slash, anchor); idx >= 0 {
					rel := slash[idx+1:]
					joined := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(rel)))
					if st, err := os.Stat(joined); err == nil && !st.IsDir() {
						return joined
					}
				}
			}
			// 3. 本地直扫时若原绝对路径本身真实存在且可读
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
		// 4. 按文件名索引回退匹配（纯数字文件名 1.jpg/2.jpg 在多组/多目录天然重名，禁止盲目回退防串图）
		base := filepath.Base(p)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		isPlainNum := len(stem) > 0
		for _, r := range stem {
			if r < '0' || r > '9' {
				isPlainNum = false
				break
			}
		}
		if !isPlainNum {
			if hit, ok := byBase[base]; ok {
				return hit
			}
		}
	}
	return ""
}

// buildVisualAssetSidecarIDIndex 扫描 pose_singles 或 env_sheets 子目录，
// 按同目录同名 sidecar .json 的 id / asset_uid / pose_id / 文件干名 映射到对应图片（支持 .png/.jpg/.jpeg/.webp，兼容 v5.0/v5.3 无 file_path 契约）。
func buildVisualAssetSidecarIDIndex(subDir string) map[string]string {
	idx := map[string]string{}
	_ = filepath.WalkDir(subDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "._") || !strings.HasSuffix(strings.ToLower(name), ".json") {
			return nil
		}
		if name == "pose_index.json" || name == "env_index.json" || name == "动作索引.json" || name == "场景索引.json" {
			return nil
		}
		stemPath := strings.TrimSuffix(path, filepath.Ext(path))
		var imgPath string
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".PNG", ".JPG", ".JPEG", ".WEBP"} {
			cand := stemPath + ext
			if st, statErr := os.Stat(cand); statErr == nil && !st.IsDir() {
				imgPath = cand
				break
			}
		}
		if imgPath == "" {
			return nil
		}
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return nil
		}
		var doc struct {
			ID       string `json:"id"`
			AssetUID string `json:"asset_uid"`
			PoseID   string `json:"pose_id"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			return nil
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		for _, tok := range []string{doc.ID, doc.AssetUID, doc.PoseID, stem} {
			t := strings.TrimSpace(tok)
			if t == "" {
				continue
			}
			if _, exists := idx[t]; !exists {
				idx[t] = imgPath
			}
			if parts := strings.SplitN(t, ":", 2); len(parts) == 2 && parts[1] != "" {
				if _, exists := idx[parts[1]]; !exists {
					idx[parts[1]] = imgPath
				}
			}
		}
		return nil
	})
	return idx
}

func sanitizeVisualAssetFileName(uid, srcPath string) string {
	ext := strings.ToLower(filepath.Ext(srcPath))
	if ext == "" {
		ext = ".png"
	}
	base := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
	if strings.TrimSpace(base) == "" {
		base = uid
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_", "?", "_", "#", "_", "&", "_", "%", "_")
	cleanBase := strings.TrimSpace(replacer.Replace(base))
	if cleanBase == "" {
		sum := sha1.Sum([]byte(uid))
		cleanBase = hex.EncodeToString(sum[:8])
	}
	return cleanBase + ext
}

func copyVisualAssetToManagedDir(dstDir, fileName, srcPath string) (string, error) {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	dstPath := filepath.Join(dstDir, fileName)
	srcAbs, _ := filepath.Abs(srcPath)
	dstAbs, _ := filepath.Abs(dstPath)
	if srcAbs != "" && srcAbs == dstAbs {
		return dstPath, nil
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer in.Close()

	tmp := dstPath + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dstPath, nil
}

func sanitizeVisualGroupDirName(groupID string) string {
	g := strings.TrimSpace(groupID)
	if g == "" {
		return ""
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_", "?", "_", "#", "_", "&", "_", "%", "_", " ", "_")
	clean := strings.Trim(strings.TrimSpace(replacer.Replace(g)), ".")
	if clean == "" || clean == "." || clean == ".." {
		sum := sha1.Sum([]byte(g))
		return "grp_" + hex.EncodeToString(sum[:8])
	}
	return clean
}

func buildVisualAssetRelFileURL(kind, relSlash string) string {
	cleaned := strings.Trim(strings.TrimSpace(filepath.ToSlash(relSlash)), "/")
	if cleaned == "" {
		return fmt.Sprintf("/api/jd/graphic/visual-assets/files/%s", url.PathEscape(kind))
	}
	parts := strings.Split(cleaned, "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	return fmt.Sprintf("/api/jd/graphic/visual-assets/files/%s/%s", url.PathEscape(kind), strings.Join(escaped, "/"))
}

// extractVisualV8RelPath 从 v8.1 类目分层路径（动作/<一级类目>/... 或 场景/<一级类目>/...）提取安全相对子路径，供本地与 TOS 镜像同构存储。
func extractVisualV8RelPath(rawFilePath, zhRootDir string) (string, string, string) {
	norm := strings.Trim(strings.TrimSpace(filepath.ToSlash(rawFilePath)), "/")
	prefix := strings.Trim(zhRootDir, "/") + "/"
	if !strings.HasPrefix(norm, prefix) {
		return "", "", ""
	}
	rel := strings.TrimPrefix(norm, prefix)
	segs := strings.Split(rel, "/")
	if len(segs) < 5 || len(segs) > 7 {
		return "", "", ""
	}
	for _, s := range segs {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "\\\r\n\t") {
			return "", "", ""
		}
	}
	return rel, segs[0], segs[1]
}

func buildVisualAssetFileURL(kind, fileName string) string {
	return fmt.Sprintf("/api/jd/graphic/visual-assets/files/%s/%s", url.PathEscape(kind), url.PathEscape(fileName))
}

func buildVisualAssetGroupFileURL(kind, groupDir, fileName string) string {
	if strings.TrimSpace(groupDir) == "" {
		return buildVisualAssetFileURL(kind, fileName)
	}
	return fmt.Sprintf("/api/jd/graphic/visual-assets/files/%s/%s/%s", url.PathEscape(kind), url.PathEscape(groupDir), url.PathEscape(fileName))
}

func deriveColorCardImportMeta(rawBucket, canonBucket string, rule map[string]any) (catL3, bodyZone, primaryHex, baseBucket, colorFamily string, isUniversal bool) {
	catL3 = strings.TrimSpace(jsonStringField(rule, "cat_l3"))
	if catL3 == "" {
		catL3 = strings.TrimSpace(jsonStringField(rule, "cate3"))
	}
	if catL3 == "" || catL3 == "通用基础色桶" || strings.EqualFold(catL3, "universal") || strings.EqualFold(catL3, "all") {
		catL3 = "通用基础"
	}
	ruleID := strings.ToUpper(strings.TrimSpace(jsonStringField(rule, "id")))
	if iu, ok := rule["is_universal"].(bool); ok {
		isUniversal = iu
	} else {
		isUniversal = (catL3 == "通用基础") || (!strings.HasPrefix(ruleID, "COLOR-DYN-") && !strings.HasPrefix(canonBucket, "dyn_"))
	}
	if isUniversal {
		catL3 = "通用基础"
	}

	bodyZone = strings.ToLower(strings.TrimSpace(jsonStringField(rule, "body_zone")))
	if bodyZone == "all" {
		bodyZone = ""
	}
	if bodyZone == "" && !isUniversal {
		cand := strings.ToLower(canonBucket + "_" + rawBucket)
		for _, bz := range []string{"headwear", "handwear", "upper_body", "lower_body", "footwear", "object"} {
			if strings.Contains(cand, "_"+bz) {
				bodyZone = bz
				break
			}
		}
	}

	primaryHex = strings.TrimSpace(jsonStringField(rule, "primary_hex"))
	if primaryHex == "" {
		if zo, ok := rule["zone_overrides"].(map[string]any); ok {
			var zMap map[string]any
			if bodyZone != "" {
				zMap, _ = zo[bodyZone].(map[string]any)
			}
			if zMap == nil {
				zMap, _ = zo["upper_body"].(map[string]any)
			}
			if zMap != nil {
				switch bodyZone {
				case "lower_body":
					primaryHex = strings.TrimSpace(jsonStringField(zMap, "lower_garment_hex"))
				case "footwear":
					primaryHex = strings.TrimSpace(jsonStringField(zMap, "footwear_hex"))
				default:
					primaryHex = strings.TrimSpace(jsonStringField(zMap, "upper_garment_hex"))
					if primaryHex == "" {
						primaryHex = strings.TrimSpace(jsonStringField(zMap, "outerwear_hex"))
					}
				}
			}
		}
	}

	rule["cat_l3"] = catL3
	rule["body_zone"] = bodyZone
	if primaryHex != "" {
		rule["primary_hex"] = strings.ToUpper(primaryHex)
	}
	rule["is_universal"] = isUniversal
	baseBucket = store.ExtractVisualColorBaseBucket(rule, canonBucket)
	if baseBucket == "" {
		baseBucket = "earth_neutral"
	}
	rule["base_bucket"] = baseBucket
	if primaryHex == "" {
		switch baseBucket {
		case "dark_tone":
			primaryHex = "#2A2C30"
		case "light_white":
			primaryHex = "#EDEBE5"
		case "vivid_accent":
			primaryHex = "#C84B31"
		case "cool_outdoor":
			primaryHex = "#5B7888"
		default:
			primaryHex = "#8B7B65"
		}
		rule["primary_hex"] = primaryHex
	}

	colorFamily = strings.TrimSpace(jsonStringField(rule, "color_family"))
	if colorFamily == "" && !isUniversal {
		lbl := strings.TrimSpace(jsonStringField(rule, "label"))
		if idx := strings.Index(lbl, "·"); idx > 0 {
			colorFamily = strings.TrimSpace(lbl[:idx])
		}
	}
	if colorFamily != "" {
		rule["color_family"] = colorFamily
	}
	return catL3, bodyZone, primaryHex, baseBucket, colorFamily, isUniversal
}

// resolveFirstExistingVisualPackFile 按候选相对路径顺序返回首个存在的常规文件路径（优先 v6.2.0 规则/ 目录，兼容 v6.1.0 与旧版）。
func resolveFirstExistingVisualPackFile(packRoot string, relCandidates ...string) string {
	for _, rel := range relCandidates {
		p := filepath.Join(packRoot, rel)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return filepath.Join(packRoot, relCandidates[len(relCandidates)-1])
}

func (s *Server) collectAndStageVisualAssets(packRoot, sourceBatch string) ([]model.JdVisualAssetItem, int, error) {
	return s.collectAndStageVisualAssetsWithTombstones(packRoot, sourceBatch, nil, nil)
}

func moveOrCopyVisualAssetsStage(srcRoot, dstRoot string) error {
	cleanSrc := filepath.Clean(srcRoot)
	cleanDst := filepath.Clean(dstRoot)
	return filepath.WalkDir(cleanSrc, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(cleanSrc, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return err
		}
		target := filepath.Join(cleanDst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.Rename(p, target); err == nil {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return writeFileAtomicBytes(target, raw)
	})
}

func (s *Server) collectAndStageVisualAssetsWithTombstones(packRoot, sourceBatch string, tombUIDs, tombGroups map[string]bool) ([]model.JdVisualAssetItem, int, error) {
	managedRoot := s.store.JdVisualAssetsDir()
	return s.collectAndStageVisualAssetsWithRoots(packRoot, sourceBatch, managedRoot, managedRoot, tombUIDs, tombGroups)
}

func (s *Server) collectAndStageVisualAssetsWithRoots(packRoot, sourceBatch, finalRoot, stageRoot string, tombUIDs, tombGroups map[string]bool) ([]model.JdVisualAssetItem, int, error) {
	byBase := buildVisualAssetFileIndex(packRoot)
	managedRoot := stageRoot
	finalStagePath := func(diskPath string) string {
		if diskPath == "" || stageRoot == finalRoot {
			return diskPath
		}
		rel, rErr := filepath.Rel(stageRoot, diskPath)
		if rErr != nil || strings.HasPrefix(rel, "..") {
			return diskPath
		}
		return filepath.Join(finalRoot, rel)
	}
	items := make([]model.JdVisualAssetItem, 0)
	skipped := 0
	usedPoseNames := make(map[string]string)

	// 增量同步快路径：仅当原地直接导入（stageRoot == finalRoot）且 DB 中已记录同 UID 云端 URL 时复用，免去无改动文件的磁盘重拷与 JPEG 重编
	var existingURLByUID map[string]string
	var objCfgQuick yuntuembed.ObjectStorageConfig
	var objQuickReady bool
	var assetsPrefixQuick string
	if stageRoot == finalRoot && s != nil && s.store != nil {
		existingURLByUID = s.store.GetJdVisualAssetURLMapByUID()
		var cfgOk bool
		objCfgQuick, _, cfgOk, _ = s.ResolveEffectiveStorageConfig()
		objQuickReady = cfgOk && objCfgQuick.Enabled
		assetsPrefixQuick = s.ResolveEffectiveJdAssetsPrefix()
	}

	// 1. 解析 pose_singles
	type rawPoseMeta struct {
		ID                 string `json:"id"`
		PoseID             string `json:"pose_id"`
		AssetUID           string `json:"asset_uid"`
		Title              string `json:"title"`
		Slot               string `json:"slot"`
		Placement          string `json:"placement"`
		BodyZone           string `json:"body_zone"`
		CatL1              string `json:"cat_l1"`
		CatL2              string `json:"cat_l2"`
		Cate3              string `json:"cate3"`
		CatL3              string `json:"cat_l3"`
		SuitableCategories any    `json:"suitable_categories"`
		SuitableTags       any    `json:"suitable_tags"`
		ProductMode        string `json:"product_mode"`
		SourceTier         string `json:"source_tier"`
		WireframePath      string `json:"wireframe_path"`
		ImagePath          string `json:"image_path"`
		FilePath           string `json:"file_path"`
		Gender             string `json:"gender"`
		AgeGroup           string `json:"age_group"`
		BodyBuild          string `json:"body_build"`
		ShotScale          string `json:"shot_scale"`
		CameraAngle        string `json:"camera_angle"`
		CameraPitch        string `json:"camera_pitch"`
		HeadDirection      string `json:"head_direction"`
		HandGesture        string `json:"hand_gesture"`
		HasProp            bool   `json:"has_prop"`
		PropGenericDesc    string   `json:"prop_generic_desc"`
		PropTag            string   `json:"prop_tag"`
		AccessoryTags      []string `json:"accessory_tags"`
		AccessoryDescCN    string   `json:"accessory_desc_cn"`
		PoseFamily         string `json:"pose_family"`
		GazeMode           string `json:"gaze_mode"`
		ExpressionVibe     string `json:"expression_vibe"`
		ExpressionCue      string `json:"expression_cue"`
		MicroActionCue     string `json:"micro_action_cue"`
		SceneEnv           string `json:"scene_env"`
		IsIndoor           bool   `json:"is_indoor"`
		RequiresSeating    bool   `json:"requires_seating"`
		HasBakedBench      bool   `json:"has_baked_bench"`
		SceneTags          any    `json:"scene_tags"`
		HasBackPose        *bool  `json:"has_back_pose"`
		ActionPromptCN     string `json:"action_prompt_cn"`
		PosePool           string `json:"pose_pool"`
		PoseCategory       string `json:"pose_category"`
		StrictCatOnly      bool   `json:"strict_cat_only"`
		IsShapeArchetype   bool   `json:"is_shape_archetype"`
		ShapeArchetype     string `json:"shape_archetype"`
		StyleVibe          string   `json:"style_vibe"`
		CameraHeightMode   string   `json:"camera_height_mode"`
		ContactPhysicsCN   string   `json:"contact_physics_cn"`
		ScaleAnchorCN      string   `json:"scale_anchor_cn"`
		CandidMicroExprCN  string   `json:"candid_micro_expr_cn"`
		ThirdsAnchor       string   `json:"thirds_anchor"`
		SubjectHeightRatio *float64 `json:"subject_height_ratio"`
		HeadroomRatio      *float64 `json:"headroom_ratio"`
		CompositionCN      string   `json:"composition_cn"`
		SceneGroupID       string   `json:"scene_group_id"`
		PairedSceneGroupID string   `json:"paired_scene_group_id"`
		GroupID            string   `json:"group_id"`
		AssetStatus        string   `json:"asset_status"`
		AdjustNote         string `json:"adjust_note"`
		PassCount          int    `json:"pass_count"`
		ExcellentCount     int    `json:"excellent_count"`
		RejectCount        int    `json:"reject_count"`
		SingleDeleteCount  int    `json:"single_delete_count"`
	}
	poseDirPath := filepath.Join(packRoot, "动作")
	if _, dErr := os.Stat(poseDirPath); dErr != nil {
		if _, legErr := os.Stat(filepath.Join(packRoot, "pose_singles")); legErr == nil {
			poseDirPath = filepath.Join(packRoot, "pose_singles")
		}
	}
	poseIndexPath := resolveFirstExistingVisualPackFile(
		packRoot,
		filepath.Join("规则", "动作索引.json"),
		filepath.Join("动作", "动作索引.json"),
		filepath.Join("pose_singles", "pose_index.json"),
	)
	poseSidecarMap := buildVisualAssetSidecarIDIndex(poseDirPath)
	var rawPoses []rawPoseMeta
	if raw, err := os.ReadFile(poseIndexPath); err == nil {
		_ = json.Unmarshal(raw, &rawPoses)
	} else {
		// 兜底扫描动作子目录下的单条 metadata json
		_ = filepath.WalkDir(poseDirPath, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
				return nil
			}
			if d.Name() == "pose_index.json" || d.Name() == "动作索引.json" {
				return nil
			}
			if b, rErr := os.ReadFile(path); rErr == nil {
				var p rawPoseMeta
				if json.Unmarshal(b, &p) == nil && (p.ID != "" || p.PoseID != "" || p.AssetUID != "") {
					rawPoses = append(rawPoses, p)
				}
			}
			return nil
		})
	}
	for _, p := range rawPoses {
		uid := strings.TrimSpace(p.AssetUID)
		if uid == "" {
			uid = strings.TrimSpace(p.ID)
		}
		if uid == "" {
			uid = strings.TrimSpace(p.PoseID)
		}
		if uid == "" {
			skipped++
			continue
		}
		if !strings.HasPrefix(uid, "pose:") {
			uid = "pose:" + uid
		}
		bareID := strings.TrimPrefix(uid, "pose:")
		if len(tombUIDs) > 0 && (tombUIDs[uid] || (bareID != "" && tombUIDs[bareID])) {
			skipped++
			continue
		}
		catL3 := strings.TrimSpace(p.CatL3)
		if catL3 == "" {
			catL3 = strings.TrimSpace(p.Cate3)
		}
		slot := strings.ToUpper(strings.TrimSpace(p.Slot))
		if slot == "" {
			slot = "FULL_BODY"
		}
		baseGuess := ""
		if p.PoseID != "" {
			baseGuess = filepath.Join("pose_singles", slot, p.PoseID+".png")
		} else if bareID != "" {
			baseGuess = filepath.Join("pose_singles", slot, bareID+".png")
		}
		srcImg := resolveAssetSourceImage(packRoot, byBase, p.WireframePath, p.ImagePath, p.FilePath, baseGuess, filepath.Join("pose_singles", bareID+".png"))
		if srcImg == "" {
			for _, lk := range []string{p.ID, p.AssetUID, p.PoseID, bareID} {
				if hit := poseSidecarMap[strings.TrimSpace(lk)]; hit != "" {
					srcImg = hit
					break
				}
			}
		}
		if srcImg == "" {
			skipped++
			continue
		}
		v8PoseRel, v8PoseL1, v8PoseL2 := extractVisualV8RelPath(p.FilePath, "动作")
		poseCatL1 := strings.TrimSpace(p.CatL1)
		poseCatL2 := strings.TrimSpace(p.CatL2)
		if poseCatL1 == "" {
			poseCatL1 = v8PoseL1
		}
		if poseCatL2 == "" {
			poseCatL2 = v8PoseL2
		}
		var (
			poseDstDir string
			safeName   string
			fileURL    string
			poseRelKey string
		)
		if v8PoseRel != "" {
			poseRelKey = v8PoseRel
			poseDstDir = filepath.Join(managedRoot, model.JdVisualAssetKindPoseSingle, filepath.FromSlash(filepath.Dir(v8PoseRel)))
			safeName = filepath.Base(v8PoseRel)
			fileURL = buildVisualAssetRelFileURL(model.JdVisualAssetKindPoseSingle, v8PoseRel)
		} else {
			safeName = sanitizeVisualAssetFileName(uid, srcImg)
			poseDstDir = filepath.Join(managedRoot, model.JdVisualAssetKindPoseSingle)
			lowSafe := strings.ToLower(safeName)
			if prevUID, exists := usedPoseNames[lowSafe]; exists && prevUID != uid {
				safeName = sanitizeVisualAssetFileName(uid, bareID+"_"+filepath.Base(srcImg))
				lowSafe = strings.ToLower(safeName)
			} else if stageRoot == finalRoot && s != nil && s.store != nil {
				candFinal := filepath.Join(finalRoot, model.JdVisualAssetKindPoseSingle, safeName)
				if _, stErr := os.Stat(candFinal); stErr == nil {
					if existing, gErr := s.store.GetJdVisualAssetByLocalPath(candFinal); gErr == nil && existing != nil && existing.AssetUID != uid {
						safeName = sanitizeVisualAssetFileName(uid, bareID+"_"+filepath.Base(srcImg))
						lowSafe = strings.ToLower(safeName)
					}
				}
			}
			usedPoseNames[lowSafe] = uid
			poseRelKey = safeName
			fileURL = buildVisualAssetFileURL(model.JdVisualAssetKindPoseSingle, safeName)
		}
		poseDstFull := filepath.Join(poseDstDir, safeName)
		var diskPath string
		if stageRoot == finalRoot && existingURLByUID != nil && existingURLByUID[uid] != "" {
			if stExist, stErr := os.Stat(poseDstFull); stErr == nil && !stExist.IsDir() && stExist.Size() > 0 {
				diskPath = poseDstFull
			}
		}
		if diskPath == "" {
			copiedPath, cErr := copyVisualAssetToManagedDir(poseDstDir, safeName, srcImg)
			if cErr != nil {
				skipped++
				continue
			}
			diskPath = copiedPath
		}
		dstPath := finalStagePath(diskPath)
		_ = poseRelKey
		hasBack := inferBackPoseFromFields(p.HasBackPose, p.CameraAngle, p.HeadDirection, p.ActionPromptCN)
		bodyZone := strings.TrimSpace(p.BodyZone)
		prodMode := inferVisualAssetProductMode(p.ProductMode, catL3, p.ActionPromptCN)
		if strings.EqualFold(bodyZone, "object") {
			prodMode = "object"
		}
		// 通用新类目入库防呆门禁：拦截伪 MACRO_DETAIL 全身线稿与明显怪异失重动作
		joinedPoseText := strings.TrimSpace(p.Title) + " " + strings.TrimSpace(p.ActionPromptCN)
		if strings.EqualFold(strings.TrimSpace(p.ShotScale), "MACRO_DETAIL") && prodMode != "object" {
			for _, badTok := range []string{"全身", "单腿", "倚栏", "站立", "蹲", "跪"} {
				if strings.Contains(joinedPoseText, badTok) {
					skipped++
					joinedPoseText = "__SKIPPED__"
					break
				}
			}
			if joinedPoseText == "__SKIPPED__" {
				continue
			}
		}
		if prodMode == "wearable" {
			weirdPoseRejected := false
			for _, badTok := range []string{"悬空", "单腿抬", "抬脚", "手扶脚踝", "举过头顶", "双臂平展", "单膝跪", "跪坐", "马步", "腾空"} {
				if strings.Contains(joinedPoseText, badTok) {
					weirdPoseRejected = true
					break
				}
			}
			if weirdPoseRejected {
				skipped++
				continue
			}
		}
		title := strings.TrimSpace(p.Title)
		ageGroup := strings.TrimSpace(p.AgeGroup)
		shotScale := strings.TrimSpace(p.ShotScale)
		placement := strings.ToLower(strings.TrimSpace(p.Placement))
		camPitch := strings.ToLower(strings.TrimSpace(p.CameraPitch))
		requiresSeating := p.RequiresSeating || placement == "wear_seat"
		rawFamily := strings.TrimSpace(p.PoseFamily)
		if strings.EqualFold(shotScale, "MACRO_DETAIL") && prodMode != "object" {
			if !strings.EqualFold(strings.TrimSpace(p.PoseCategory), "detail_closeup") &&
				strings.ContainsAny(joinedPoseText, "鞋靴足踝脚踝小腿") &&
				!strings.ContainsAny(joinedPoseText, "上衣领口袖口门襟帽") {
				bodyZone = "footwear"
				shotScale = "LOW_ANGLE_SHOE"
				if strings.TrimSpace(p.PoseCategory) == "" || strings.EqualFold(p.PoseCategory, "human_upper") {
					p.PoseCategory = "footwear_legs"
				}
				if strings.EqualFold(rawFamily, "") {
					rawFamily = "walk_stride"
				}
			} else if strings.EqualFold(rawFamily, "walk_stride") || strings.EqualFold(rawFamily, "step_climb") || strings.TrimSpace(rawFamily) == "" {
				rawFamily = "touch_garment"
			}
		}
		poseFamily, gazeMode, exprVibe, propTag := inferPoseSeedingSemanticsGo(
			title, p.ActionPromptCN, shotScale, slot, hasBack, requiresSeating, camPitch,
			p.HeadDirection, p.HandGesture, p.ExpressionCue, p.HasProp, p.PropGenericDesc,
			rawFamily, p.GazeMode, p.ExpressionVibe, p.PropTag,
		)
		posePool := strings.ToUpper(strings.TrimSpace(p.PosePool))
		if posePool == "" {
			if prodMode == "object" {
				if strings.Contains(joinedPoseText, "鞋") || strings.Contains(joinedPoseText, "靴") {
					posePool = "STILL_PAIR"
				} else {
					posePool = "STILL_ITEM"
				}
			} else if strings.EqualFold(bodyZone, "footwear") || strings.EqualFold(shotScale, "LOW_ANGLE_SHOE") {
				posePool = "WEAR_FOOT"
			} else if !strings.EqualFold(bodyZone, "lower_body") &&
				(strings.EqualFold(slot, "HALF_BODY") ||
					strings.EqualFold(shotScale, "CHEST_HALF") ||
					strings.EqualFold(shotScale, "UPPER_BODY") ||
					strings.EqualFold(shotScale, "HALF_BODY") ||
					strings.EqualFold(shotScale, "WAIST_UP") ||
					strings.EqualFold(shotScale, "HEAD_CLOSEUP") ||
					strings.EqualFold(shotScale, "MACRO_DETAIL") ||
					strings.EqualFold(shotScale, "HAND_DETAIL")) {
				posePool = "WEAR_UPPER"
			} else {
				posePool = "WEAR_FULL"
			}
		}
		poseCategory := strings.ToLower(strings.TrimSpace(p.PoseCategory))
		strictCatOnly := p.StrictCatOnly
		relPoseNorm := strings.ReplaceAll(firstNonEmptySkillText(p.FilePath, p.ImagePath, p.WireframePath, srcImg), "\\", "/")
		shapeArchetype := strings.ToLower(strings.TrimSpace(p.ShapeArchetype))
		isShapeArchetype := p.IsShapeArchetype || catL3 == "_通用形态桶" || strings.Contains(relPoseNorm, "/_通用形态桶/")
		if pcatFromPath, subCatDir, pathShape := extractPoseSubdirFromRelPath(relPoseNorm); pcatFromPath != "" {
			if poseCategory == "" {
				poseCategory = pcatFromPath
			}
			if pathShape {
				isShapeArchetype = true
			}
			if catL3 == "" && subCatDir != "" {
				catL3 = subCatDir
			}
		}
		if isShapeArchetype {
			catL3 = "_通用形态桶"
			strictCatOnly = false
			prodMode = "object"
			bodyZone = "object"
		} else if (poseCategory == "handheld_closeup" || poseCategory == "still_layout" || poseCategory == "floor_layout") && catL3 != "" {
			strictCatOnly = true
		}
		if poseCategory == "floor_layout" && placement == "" {
			placement = "floor_stand"
		}
		assetStatus := strings.ToLower(strings.TrimSpace(p.AssetStatus))
		if assetStatus != "needs_adjust" {
			assetStatus = "active"
		}
		poseEnabled := assetStatus != "needs_adjust"
		normAccTags := make([]string, 0, len(p.AccessoryTags))
		seenAccTag := make(map[string]bool, len(p.AccessoryTags))
		for _, at := range p.AccessoryTags {
			cleaned := strings.ToLower(strings.TrimSpace(at))
			if cleaned == "" || cleaned == "none" || seenAccTag[cleaned] {
				continue
			}
			seenAccTag[cleaned] = true
			normAccTags = append(normAccTags, cleaned)
		}
		if len(normAccTags) == 0 && propTag != "" && propTag != "none" {
			normAccTags = append(normAccTags, propTag)
		}
		accDescCN := strings.TrimSpace(p.AccessoryDescCN)
		if accDescCN == "" {
			accDescCN = strings.TrimSpace(p.PropGenericDesc)
		}
		metaMap := map[string]any{
			"id":                  strings.TrimSpace(p.ID),
			"pose_id":             p.PoseID,
			"asset_uid":           uid,
			"title":               title,
			"slot":                slot,
			"pose_pool":           posePool,
			"pose_category":       poseCategory,
			"strict_cat_only":     strictCatOnly,
			"is_shape_archetype":  isShapeArchetype,
			"shape_archetype":     shapeArchetype,
			"asset_status":        assetStatus,
			"body_zone":           bodyZone,
			"shot_scale":          shotScale,
			"cat_l1":              poseCatL1,
			"cat_l2":              poseCatL2,
			"cat_l3":              catL3,
			"suitable_categories": p.SuitableCategories,
			"suitable_tags":       p.SuitableTags,
			"product_mode":        prodMode,
			"source_tier":         p.SourceTier,
			"gender":              p.Gender,
			"age_group":           ageGroup,
			"body_build":          p.BodyBuild,
			"camera_angle":        p.CameraAngle,
			"head_direction":      p.HeadDirection,
			"hand_gesture":        p.HandGesture,
			"has_prop":            p.HasProp || propTag != "none" || len(normAccTags) > 0,
			"prop_generic_desc":   p.PropGenericDesc,
			"pose_family":         poseFamily,
			"gaze_mode":           gazeMode,
			"expression_vibe":     exprVibe,
			"prop_tag":            propTag,
			"accessory_tags":      normAccTags,
			"accessory_desc_cn":   accDescCN,
			"expression_cue":      strings.TrimSpace(p.ExpressionCue),
			"micro_action_cue":    strings.TrimSpace(p.MicroActionCue),
			"scene_env":           p.SceneEnv,
			"is_indoor":           p.IsIndoor,
			"requires_seating":    requiresSeating,
			"has_baked_bench":     p.HasBakedBench,
			"scene_tags":          p.SceneTags,
			"has_back_pose":       hasBack,
			"action_prompt_cn":    p.ActionPromptCN,
			"file_path":           dstPath,
			"file_url":            fileURL,
		}
		if note := strings.TrimSpace(p.AdjustNote); note != "" {
			metaMap["adjust_note"] = note
		}
		if p.PassCount > 0 {
			metaMap["pass_count"] = p.PassCount
		}
		if p.ExcellentCount > 0 {
			metaMap["excellent_count"] = p.ExcellentCount
		}
		if p.RejectCount > 0 {
			metaMap["reject_count"] = p.RejectCount
		}
		if p.SingleDeleteCount > 0 {
			metaMap["single_delete_count"] = p.SingleDeleteCount
		}
		if placement != "" {
			metaMap["placement"] = placement
		}
		if camPitch != "" {
			metaMap["camera_pitch"] = camPitch
		}
		if sv := strings.ToLower(strings.TrimSpace(p.StyleVibe)); sv != "" {
			metaMap["style_vibe"] = sv
		}
		if chm := strings.ToLower(strings.TrimSpace(p.CameraHeightMode)); chm != "" {
			metaMap["camera_height_mode"] = chm
		}
		if cp := strings.TrimSpace(p.ContactPhysicsCN); cp != "" {
			metaMap["contact_physics_cn"] = cp
		}
		if sa := strings.TrimSpace(p.ScaleAnchorCN); sa != "" {
			metaMap["scale_anchor_cn"] = sa
		}
		if cme := strings.TrimSpace(p.CandidMicroExprCN); cme != "" {
			metaMap["candid_micro_expr_cn"] = cme
		}
		if ta := strings.ToLower(strings.TrimSpace(p.ThirdsAnchor)); ta != "" {
			metaMap["thirds_anchor"] = ta
		}
		if p.SubjectHeightRatio != nil && *p.SubjectHeightRatio > 0 {
			metaMap["subject_height_ratio"] = *p.SubjectHeightRatio
		}
		if p.HeadroomRatio != nil && *p.HeadroomRatio >= 0 {
			metaMap["headroom_ratio"] = *p.HeadroomRatio
		}
		if comp := strings.TrimSpace(p.CompositionCN); comp != "" {
			metaMap["composition_cn"] = comp
		}
		poseSceneGroupID := firstNonEmptySkillText(p.SceneGroupID, p.PairedSceneGroupID, p.GroupID)
		if poseSceneGroupID != "" {
			metaMap["scene_group_id"] = poseSceneGroupID
		}
		metaBytes, _ := json.Marshal(metaMap)
		items = append(items, model.JdVisualAssetItem{
			AssetUID:          uid,
			AssetKind:         model.JdVisualAssetKindPoseSingle,
			Title:             title,
			Slot:              slot,
			BodyZone:          bodyZone,
			ShotScale:         shotScale,
			AgeGroup:          ageGroup,
			SceneGroupID:      poseSceneGroupID,
			CatL3:             catL3,
			ProductMode:       prodMode,
			Gender:            strings.TrimSpace(p.Gender),
			HasBackPose:       hasBack,
			PosePool:          posePool,
			PoseCategory:      poseCategory,
			AssetStatus:       assetStatus,
			AdjustNote:        strings.TrimSpace(p.AdjustNote),
			PassCount:         p.PassCount,
			ExcellentCount:    p.ExcellentCount,
			RejectCount:       p.RejectCount,
			SingleDeleteCount: p.SingleDeleteCount,
			PromptText:        strings.TrimSpace(p.ActionPromptCN),
			MetaJSON:          string(metaBytes),
			FilePath:          dstPath,
			FileURL:           fileURL,
			SourceBatch:       sourceBatch,
			Enabled:           poseEnabled,
		})
	}

	// 2. 解析 env_sheets
	type rawEnvMeta struct {
		ID                 string   `json:"id"`
		AssetUID           string   `json:"asset_uid"`
		Title              string   `json:"title"`
		Slot               string   `json:"slot"`
		GroupID            string   `json:"group_id"`
		SceneGroupID       string   `json:"scene_group_id"`
		ViewIndex          any      `json:"view_index"`
		TotalViews         any      `json:"total_views"`
		LightingTag        string   `json:"lighting_tag"`
		EnvVariant         string   `json:"env_variant"`
		IsIndoor           *bool    `json:"is_indoor"`
		SpaceType          string   `json:"space_type"`
		Placement          string   `json:"placement"`
		HasSeating         *bool    `json:"has_seating"`
		HasBench           *bool    `json:"has_bench"`
		SeatingType        string   `json:"seating_type"`
		HasWallOrRail      *bool    `json:"has_wall_or_rail"`
		HasSteps           *bool    `json:"has_steps"`
		OpenWalkway        *bool    `json:"open_walkway"`
		IsToneOutlier      *bool    `json:"is_tone_outlier"`
		CarrierTagV2       bool     `json:"carrier_tag_v2"`
		AestheticTier      string   `json:"aesthetic_tier"`
		SceneStyle         string   `json:"scene_style"`
		HasInpaintArtifact *bool    `json:"has_inpaint_artifact"`
		ViewUsable         *bool    `json:"view_usable"`
		AestheticAuditV1   bool     `json:"aesthetic_audit_v1"`
		CameraPitch        string   `json:"camera_pitch"`
		SceneTags          any      `json:"scene_tags"`
		BodyZone           string   `json:"body_zone"`
		SuitableZones      any      `json:"suitable_zones"`
		SuitableCategories any      `json:"suitable_categories"`
		SuitableTags       any      `json:"suitable_tags"`
		SceneType          string   `json:"scene_type"`
		Path               string   `json:"path"`
		ImagePath          string   `json:"image_path"`
		FilePath           string   `json:"file_path"`
		PostID             string   `json:"post_id"`
		CatL1              string   `json:"cat_l1"`
		CatL2              string   `json:"cat_l2"`
		Cate3              string   `json:"cate3"`
		CatL3              string   `json:"cat_l3"`
		ProductMode        string   `json:"product_mode"`
		Palettes           any      `json:"palettes"`
		EnvPromptCN        string   `json:"env_prompt_cn"`
		SceneUsage         string   `json:"scene_usage"`
		SpaceEnv           string   `json:"space_env"`
		CarrierType        string   `json:"carrier_type"`
		SubSurface         string   `json:"sub_surface"`
		StyleVibe          string   `json:"style_vibe"`
		CameraHeightMode   string   `json:"camera_height_mode"`
		SeasonTag          string   `json:"season_tag"`
		AssetStatus        string   `json:"asset_status"`
		AdjustNote         string   `json:"adjust_note"`
		PassCount          int      `json:"pass_count"`
		ExcellentCount     int      `json:"excellent_count"`
		RejectCount        int      `json:"reject_count"`
		SingleDeleteCount  int      `json:"single_delete_count"`
		DHash              string   `json:"dhash"`
		GreenFoliageRatio  *float64 `json:"green_foliage_ratio"`
		FloorY             *float64 `json:"floor_y"`
		CompositionCN      string   `json:"composition_cn"`
	}
	envDirPath := filepath.Join(packRoot, "场景")
	if _, dErr := os.Stat(envDirPath); dErr != nil {
		if _, legErr := os.Stat(filepath.Join(packRoot, "env_sheets")); legErr == nil {
			envDirPath = filepath.Join(packRoot, "env_sheets")
		}
	}
	envIndexPath := resolveFirstExistingVisualPackFile(
		packRoot,
		filepath.Join("规则", "场景索引.json"),
		filepath.Join("场景", "场景索引.json"),
		filepath.Join("env_sheets", "env_index.json"),
	)
	envSidecarMap := buildVisualAssetSidecarIDIndex(envDirPath)
	var rawEnvs []rawEnvMeta
	if raw, err := os.ReadFile(envIndexPath); err == nil {
		_ = json.Unmarshal(raw, &rawEnvs)
	} else {
		_ = filepath.WalkDir(envDirPath, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
				return nil
			}
			if d.Name() == "env_index.json" || d.Name() == "场景索引.json" {
				return nil
			}
			if b, rErr := os.ReadFile(path); rErr == nil {
				var e rawEnvMeta
				if json.Unmarshal(b, &e) == nil && (e.ID != "" || e.PostID != "" || e.Path != "" || e.AssetUID != "") {
					rawEnvs = append(rawEnvs, e)
				}
			}
			return nil
		})
	}
	for _, e := range rawEnvs {
		uid := strings.TrimSpace(e.AssetUID)
		if uid == "" {
			uid = strings.TrimSpace(e.ID)
		}
		if uid == "" {
			uid = strings.TrimSpace(e.PostID)
		}
		if uid == "" && e.Path != "" {
			uid = strings.TrimSuffix(filepath.Base(e.Path), filepath.Ext(e.Path))
		}
		if uid == "" && e.ImagePath != "" {
			uid = strings.TrimSuffix(filepath.Base(e.ImagePath), filepath.Ext(e.ImagePath))
		}
		if uid == "" {
			skipped++
			continue
		}
		if !strings.HasPrefix(uid, "env:") {
			uid = "env:" + uid
		}
		bareID := strings.TrimPrefix(uid, "env:")
		sceneGroupID := strings.TrimSpace(e.SceneGroupID)
		if sceneGroupID == "" {
			sceneGroupID = strings.TrimSpace(e.GroupID)
		}
		viewIdx := parseEnvViewIndex(e.ViewIndex, uid)
		if viewIdx <= 0 {
			viewIdx = 1
		}
		if sceneGroupID == "" && strings.HasPrefix(strings.ToUpper(bareID), "ENV-") {
			if idx := strings.LastIndex(strings.ToUpper(bareID), "_V"); idx > 0 {
				sceneGroupID = bareID[:idx]
			} else if strings.Count(bareID, "-") >= 2 {
				if idx := strings.LastIndex(bareID, "-"); idx > 0 {
					sceneGroupID = bareID[:idx]
				}
			} else {
				sceneGroupID = bareID
			}
		}
		if (len(tombUIDs) > 0 && (tombUIDs[uid] || (bareID != "" && tombUIDs[bareID]))) ||
			(len(tombGroups) > 0 && sceneGroupID != "" && tombGroups[sceneGroupID]) {
			skipped++
			continue
		}
		catL3 := strings.TrimSpace(e.CatL3)
		if catL3 == "" {
			catL3 = strings.TrimSpace(e.Cate3)
		}
		baseGuess := ""
		if e.PostID != "" {
			baseGuess = filepath.Join("env_sheets", "env_"+e.PostID+".png")
		} else if bareID != "" {
			baseGuess = filepath.Join("env_sheets", bareID+".png")
		}
		srcImg := resolveAssetSourceImage(packRoot, byBase, e.Path, e.ImagePath, e.FilePath, baseGuess)
		if srcImg == "" {
			for _, lk := range []string{e.ID, e.AssetUID, bareID} {
				if hit := envSidecarMap[strings.TrimSpace(lk)]; hit != "" {
					srcImg = hit
					break
				}
			}
		}
		if srcImg == "" {
			skipped++
			continue
		}
		v8EnvRel, v8EnvL1, v8EnvL2 := extractVisualV8RelPath(e.FilePath, "场景")
		envCatL1 := strings.TrimSpace(e.CatL1)
		envCatL2 := strings.TrimSpace(e.CatL2)
		if envCatL1 == "" {
			envCatL1 = v8EnvL1
		}
		if envCatL2 == "" {
			envCatL2 = v8EnvL2
		}
		var (
			safeName     string
			safeGroupDir string
			targetDir    string
			expectedRel  string
		)
		if v8EnvRel != "" {
			safeName = filepath.Base(v8EnvRel)
			v8RelDir := filepath.Dir(v8EnvRel)
			targetDir = filepath.Join(managedRoot, model.JdVisualAssetKindEnvSheet, filepath.FromSlash(v8RelDir))
			expectedRel = filepath.ToSlash(filepath.Join(v8RelDir, replaceExtWithJPG(safeName)))
		} else {
			safeName = sanitizeVisualAssetFileName(uid, srcImg)
			safeGroupDir = sanitizeVisualGroupDirName(sceneGroupID)
			targetDir = filepath.Join(managedRoot, model.JdVisualAssetKindEnvSheet)
			if safeGroupDir != "" {
				targetDir = filepath.Join(targetDir, safeGroupDir)
			}
			expectedJPG := replaceExtWithJPG(safeName)
			expectedRel = expectedJPG
			if safeGroupDir != "" {
				expectedRel = safeGroupDir + "/" + expectedJPG
			}
		}
		var (
			dstPath       string
			envDHash      string
			envGreenRatio float64
			hasEnvStats   bool
		)
		if stageRoot == finalRoot && existingURLByUID != nil && objQuickReady && existingURLByUID[uid] != "" &&
			strings.TrimSpace(e.DHash) != "" && e.GreenFoliageRatio != nil {
			expectedJPG := replaceExtWithJPG(safeName)
			expKey := buildDeterministicJdObjectKey(assetsPrefixQuick, resolveJdVisualAssetCloudFolder(model.JdVisualAssetKindEnvSheet), expectedRel)
			expURL := strings.TrimSpace(yuntuembed.PermanentObjectURL(objCfgQuick, expKey))
			if expURL != "" && existingURLByUID[uid] == expURL {
				dstPath = filepath.Join(targetDir, expectedJPG)
				envDHash = strings.TrimSpace(e.DHash)
				envGreenRatio = *e.GreenFoliageRatio
				hasEnvStats = true
			}
		}
		if dstPath == "" {
			if slimPath, _, dh, gr, sErr := stageCompressedPhotoToManagedDir(targetDir, safeName, srcImg, true); sErr == nil {
				dstPath = finalStagePath(slimPath)
				envDHash = dh
				envGreenRatio = gr
				hasEnvStats = true
			} else {
				copiedPath, cErr := copyVisualAssetToManagedDir(targetDir, safeName, srcImg)
				if cErr != nil {
					skipped++
					continue
				}
				dstPath = finalStagePath(copiedPath)
			}
		}
		stagedBase := filepath.Base(dstPath)
		var fileURL string
		if v8EnvRel != "" {
			fileURL = buildVisualAssetRelFileURL(model.JdVisualAssetKindEnvSheet, filepath.ToSlash(filepath.Join(filepath.Dir(v8EnvRel), stagedBase)))
		} else {
			fileURL = buildVisualAssetGroupFileURL(model.JdVisualAssetKindEnvSheet, safeGroupDir, stagedBase)
		}
		prodMode := inferVisualAssetProductMode(e.ProductMode, catL3, e.EnvPromptCN)
		envSlot := strings.ToUpper(strings.TrimSpace(e.Slot))
		if envSlot == "" {
			if e.SuitableZones != nil || strings.TrimSpace(e.SceneType) != "" || strings.TrimSpace(e.Title) != "" {
				envSlot = "ENV_CLEAN"
			} else {
				envSlot = "ENV_2X2"
			}
		}
		title := strings.TrimSpace(e.Title)
		bodyZone := strings.TrimSpace(e.BodyZone)
		lightingTag := strings.TrimSpace(e.LightingTag)
		spaceType := strings.ToLower(strings.TrimSpace(e.SpaceType))
		placement := strings.ToLower(strings.TrimSpace(e.Placement))
		camPitch := strings.ToLower(strings.TrimSpace(e.CameraPitch))
		envVariant := strings.ToLower(strings.TrimSpace(e.EnvVariant))
		if envVariant != "single" && envVariant != "multi_angle" {
			if viewIdx > 1 || strings.Contains(strings.ToUpper(bareID), "ENV-PACK-") {
				envVariant = "multi_angle"
			} else {
				envVariant = "single"
			}
		}
		sceneUsage := strings.ToLower(strings.TrimSpace(e.SceneUsage))
		if sceneUsage != "human" && sceneUsage != "still" {
			if prodMode == "object" {
				sceneUsage = "still"
			} else {
				sceneUsage = "human"
			}
		}
		relEnvNorm := strings.ReplaceAll(firstNonEmptySkillText(e.FilePath, e.Path, e.ImagePath, srcImg), "\\", "/")
		spaceEnv := strings.ToLower(strings.TrimSpace(e.SpaceEnv))
		if spaceEnv != "indoor" && spaceEnv != "outdoor" {
			switch {
			case (e.IsIndoor != nil && *e.IsIndoor) || spaceType == "indoor" || strings.Contains(relEnvNorm, "/室内/"):
				spaceEnv = "indoor"
			case strings.Contains(relEnvNorm, "/室外/"):
				spaceEnv = "outdoor"
			default:
				spaceEnv = "outdoor"
			}
		}
		seasonTag := strings.ToLower(strings.TrimSpace(e.SeasonTag))
		if spaceEnv == "indoor" {
			seasonTag = "all_season"
		} else if seasonTag != "all_season" && seasonTag != "autumn_winter" && seasonTag != "spring_summer" {
			seasonTag = "all_season"
		}
		carrierType := strings.ToLower(strings.TrimSpace(e.CarrierType))
		if carrierType != "human_space" && carrierType != "tabletop" && carrierType != "handheld_bg" && carrierType != "floor_surface" {
			switch {
			case strings.Contains(relEnvNorm, "/桌面台面/"):
				carrierType = "tabletop"
			case strings.Contains(relEnvNorm, "/手持近景/"):
				carrierType = "handheld_bg"
			case strings.Contains(relEnvNorm, "/地面落地/") || placement == "floor_stand":
				carrierType = "floor_surface"
			case strings.Contains(relEnvNorm, "/人物空间/") || strings.Contains(relEnvNorm, "/适合穿搭/"):
				carrierType = "human_space"
			case strings.Contains(relEnvNorm, "/静物摆拍/") || sceneUsage == "still" || placement == "flatlay":
				carrierType = "tabletop"
			default:
				carrierType = "human_space"
			}
		}
		if carrierType == "tabletop" || carrierType == "handheld_bg" || carrierType == "floor_surface" {
			sceneUsage = "still"
			prodMode = "object"
			if placement == "" {
				if carrierType == "floor_surface" {
					placement = "floor_stand"
				} else {
					placement = "flatlay"
				}
			}
		}
		subSurface := ""
		if carrierType == "tabletop" {
			subSurface = inferVisualEnvSubSurfaceGo(e.SubSurface, spaceEnv, title, e.EnvPromptCN, catL3)
		}
		envAssetStatus := strings.ToLower(strings.TrimSpace(e.AssetStatus))
		if envAssetStatus != "needs_adjust" {
			envAssetStatus = "active"
		}
		envEnabled := envAssetStatus != "needs_adjust"
		metaMap := map[string]any{
			"id":                  strings.TrimSpace(e.ID),
			"group_id":            strings.TrimSpace(e.GroupID),
			"asset_uid":           uid,
			"title":               title,
			"slot":                envSlot,
			"scene_group_id":      sceneGroupID,
			"view_index":          viewIdx,
			"lighting_tag":        lightingTag,
			"env_variant":         envVariant,
			"scene_usage":         sceneUsage,
			"space_env":           spaceEnv,
			"carrier_type":        carrierType,
			"season_tag":          seasonTag,
			"asset_status":        envAssetStatus,
			"is_indoor":           e.IsIndoor,
			"has_seating":         e.HasSeating,
			"scene_tags":          e.SceneTags,
			"body_zone":           bodyZone,
			"suitable_zones":      e.SuitableZones,
			"suitable_categories": e.SuitableCategories,
			"suitable_tags":       e.SuitableTags,
			"scene_type":          strings.TrimSpace(e.SceneType),
			"post_id":             e.PostID,
			"cat_l1":              envCatL1,
			"cat_l2":              envCatL2,
			"cat_l3":              catL3,
			"product_mode":        prodMode,
			"palettes":            e.Palettes,
			"env_prompt_cn":       e.EnvPromptCN,
			"file_path":           dstPath,
			"file_url":            fileURL,
		}
		if subSurface != "" {
			metaMap["sub_surface"] = subSurface
		}
		if e.HasBench != nil {
			metaMap["has_bench"] = *e.HasBench
		}
		if st := strings.ToLower(strings.TrimSpace(e.SeatingType)); st != "" {
			metaMap["seating_type"] = st
		}
		if e.HasWallOrRail != nil {
			metaMap["has_wall_or_rail"] = *e.HasWallOrRail
		}
		if e.HasSteps != nil {
			metaMap["has_steps"] = *e.HasSteps
		}
		if e.OpenWalkway != nil {
			metaMap["open_walkway"] = *e.OpenWalkway
		}
		if e.IsToneOutlier != nil {
			metaMap["is_tone_outlier"] = *e.IsToneOutlier
		}
		if e.CarrierTagV2 {
			metaMap["carrier_tag_v2"] = true
		}
		if at := strings.ToUpper(strings.TrimSpace(e.AestheticTier)); at != "" {
			metaMap["aesthetic_tier"] = at
		}
		if ss := strings.ToLower(strings.TrimSpace(e.SceneStyle)); ss != "" {
			metaMap["scene_style"] = ss
		}
		if e.HasInpaintArtifact != nil {
			metaMap["has_inpaint_artifact"] = *e.HasInpaintArtifact
		}
		if e.ViewUsable != nil {
			metaMap["view_usable"] = *e.ViewUsable
		}
		if e.AestheticAuditV1 {
			metaMap["aesthetic_audit_v1"] = true
		}
		if note := strings.TrimSpace(e.AdjustNote); note != "" {
			metaMap["adjust_note"] = note
		}
		if e.PassCount > 0 {
			metaMap["pass_count"] = e.PassCount
		}
		if e.ExcellentCount > 0 {
			metaMap["excellent_count"] = e.ExcellentCount
		}
		if e.RejectCount > 0 {
			metaMap["reject_count"] = e.RejectCount
		}
		if e.SingleDeleteCount > 0 {
			metaMap["single_delete_count"] = e.SingleDeleteCount
		}
		if e.TotalViews != nil {
			metaMap["total_views"] = e.TotalViews
		}
		if spaceType != "" {
			metaMap["space_type"] = spaceType
		}
		if placement != "" {
			metaMap["placement"] = placement
		}
		if camPitch != "" {
			metaMap["camera_pitch"] = camPitch
		}
		if sv := strings.ToLower(strings.TrimSpace(e.StyleVibe)); sv != "" {
			metaMap["style_vibe"] = sv
		}
		if chm := strings.ToLower(strings.TrimSpace(e.CameraHeightMode)); chm != "" {
			metaMap["camera_height_mode"] = chm
		}
		if e.FloorY != nil && *e.FloorY > 0 {
			metaMap["floor_y"] = *e.FloorY
		}
		if comp := strings.TrimSpace(e.CompositionCN); comp != "" {
			metaMap["composition_cn"] = comp
		}
		if envDHash != "" {
			metaMap["dhash"] = envDHash
		} else if strings.TrimSpace(e.DHash) != "" {
			metaMap["dhash"] = strings.TrimSpace(e.DHash)
		}
		if hasEnvStats {
			metaMap["green_foliage_ratio"] = envGreenRatio
			metaMap["has_green_foliage_stat"] = true
		} else if e.GreenFoliageRatio != nil {
			metaMap["green_foliage_ratio"] = *e.GreenFoliageRatio
			metaMap["has_green_foliage_stat"] = true
		}
		metaBytes, _ := json.Marshal(metaMap)
		items = append(items, model.JdVisualAssetItem{
			AssetUID:          uid,
			AssetKind:         model.JdVisualAssetKindEnvSheet,
			Title:             title,
			Slot:              envSlot,
			BodyZone:          bodyZone,
			SceneGroupID:      sceneGroupID,
			ViewIndex:         viewIdx,
			LightingTag:       lightingTag,
			EnvVariant:        envVariant,
			SceneUsage:        sceneUsage,
			CarrierType:       carrierType,
			SpaceEnv:          spaceEnv,
			SeasonTag:         seasonTag,
			AssetStatus:       envAssetStatus,
			AdjustNote:        strings.TrimSpace(e.AdjustNote),
			PassCount:         e.PassCount,
			ExcellentCount:    e.ExcellentCount,
			RejectCount:       e.RejectCount,
			SingleDeleteCount: e.SingleDeleteCount,
			CatL3:             catL3,
			ProductMode:       prodMode,
			PromptText:        strings.TrimSpace(e.EnvPromptCN),
			MetaJSON:          string(metaBytes),
			FilePath:          dstPath,
			FileURL:           fileURL,
			SourceBatch:       sourceBatch,
			Enabled:           envEnabled,
		})
	}

	// 3. 解析 规则/色卡矩阵.json（兼容 色卡/色卡矩阵.json 与 color_harmony/color_harmony_matrix.json）
	colorMatrixPath := resolveFirstExistingVisualPackFile(
		packRoot,
		filepath.Join("规则", "色卡矩阵.json"),
		filepath.Join("色卡", "色卡矩阵.json"),
		filepath.Join("color_harmony", "color_harmony_matrix.json"),
	)
	if raw, err := os.ReadFile(colorMatrixPath); err == nil {
		var matrix map[string]map[string]any
		if json.Unmarshal(raw, &matrix) == nil && len(matrix) > 0 {
			boardDstPath := ""
			boardFileURL := ""
			boardSrc := resolveAssetSourceImage(packRoot, byBase, filepath.Join("color_harmony", "color_harmony_board.png"))
			if boardSrc != "" {
				if staged, cErr := copyVisualAssetToManagedDir(filepath.Join(managedRoot, model.JdVisualAssetKindColorHarmony), "color_harmony_board.png", boardSrc); cErr == nil {
					boardDstPath = finalStagePath(staged)
					boardFileURL = buildVisualAssetFileURL(model.JdVisualAssetKindColorHarmony, "color_harmony_board.png")
				}
			}
			for bucket, rule := range matrix {
				bName := strings.TrimSpace(bucket)
				if bName == "" || rule == nil {
					continue
				}
				ruleCopy := make(map[string]any, len(rule)+4)
				for k, v := range rule {
					ruleCopy[k] = v
				}
				ruleID := jsonStringField(ruleCopy, "id")
				rawBucket := strings.TrimPrefix(bName, "color:")
				canonBucket := strings.TrimSpace(jsonStringField(ruleCopy, "bucket"))
				if canonBucket == "" {
					if strings.HasPrefix(strings.ToUpper(rawBucket), "COLOR-") {
						canonBucket = strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(strings.ToUpper(rawBucket), "COLOR-"), "-", "_"))
					} else {
						canonBucket = strings.ToLower(strings.ReplaceAll(rawBucket, "-", "_"))
					}
				}
				upperSlug := strings.ToUpper(strings.ReplaceAll(canonBucket, "_", "-"))
				uid := "color:" + rawBucket
				catL3, bodyZone, primaryHex, baseBucket, colorFamily, isUniversal := deriveColorCardImportMeta(rawBucket, canonBucket, ruleCopy)
				safeCatDir := sanitizeVisualGroupDirName(catL3)
				if isUniversal && (catL3 == "" || catL3 == "通用基础") {
					safeCatDir = ""
				}
				srcColor := resolveAssetSourceImage(
					packRoot,
					byBase,
					jsonStringField(ruleCopy, "image_path"),
					jsonStringField(ruleCopy, "file_path"),
					jsonStringField(ruleCopy, "path"),
					filepath.Join("色卡", rawBucket+".png"),
					filepath.Join("色卡", ruleID+".png"),
					filepath.Join("color_harmony", rawBucket+".png"),
					filepath.Join("color_harmony", ruleID+".png"),
					filepath.Join("color_harmony", "COLOR-"+upperSlug+".png"),
					filepath.Join("color_harmony", canonBucket+".png"),
				)
				dstPath := boardDstPath
				fileURL := boardFileURL
				if srcColor != "" {
					safeName := sanitizeVisualAssetFileName(uid, srcColor)
					targetColorDir := filepath.Join(managedRoot, model.JdVisualAssetKindColorHarmony)
					if safeCatDir != "" {
						targetColorDir = filepath.Join(targetColorDir, safeCatDir)
					}
					if staged, cErr := copyVisualAssetToManagedDir(targetColorDir, safeName, srcColor); cErr == nil {
						dstPath = finalStagePath(staged)
						fileURL = buildVisualAssetGroupFileURL(model.JdVisualAssetKindColorHarmony, safeCatDir, safeName)
					}
				}
				if dstPath != "" {
					ruleCopy["file_path"] = dstPath
				}
				if fileURL != "" {
					ruleCopy["file_url"] = fileURL
				}
				ruleCopy["bucket"] = canonBucket
				title := jsonStringField(ruleCopy, "title")
				label := jsonStringField(ruleCopy, "label")
				if title == "" {
					title = label
				}
				bgDesc := jsonStringField(ruleCopy, "background_desc")
				promptTxt := strings.Trim(strings.Join([]string{title, bgDesc}, "："), "：")
				metaObj := map[string]any{
					"asset_uid":      uid,
					"bucket":         canonBucket,
					"base_bucket":    baseBucket,
					"primary_hex":    primaryHex,
					"color_family":   colorFamily,
					"cat_l3":         catL3,
					"body_zone":      bodyZone,
					"is_universal":   isUniversal,
					"title":          title,
					"rule":           ruleCopy,
					"zone_overrides": ruleCopy["zone_overrides"],
					"file_path":      dstPath,
					"file_url":       fileURL,
				}
				colorProdMode := "wearable"
				if bodyZone == "object" {
					colorProdMode = "object"
				}
				metaBytes, _ := json.Marshal(metaObj)
				items = append(items, model.JdVisualAssetItem{
					AssetUID:    uid,
					AssetKind:   model.JdVisualAssetKindColorHarmony,
					Title:       title,
					Slot:        canonBucket,
					BodyZone:    bodyZone,
					CatL3:       catL3,
					ProductMode: colorProdMode,
					PromptText:  promptTxt,
					MetaJSON:    string(metaBytes),
					FilePath:    dstPath,
					FileURL:     fileURL,
					SourceBatch: sourceBatch,
					Enabled:     true,
				})
			}
		}
	}

	// 4. 解析 规则/素人骨相卡.json 或 cards/persona_cards.json
	personaPath := filepath.Join(packRoot, "规则", "素人骨相卡.json")
	if _, err := os.Stat(personaPath); err != nil {
		personaPath = filepath.Join(packRoot, "cards", "persona_cards.json")
	}
	if raw, err := os.ReadFile(personaPath); err == nil {
		var cards []map[string]any
		if json.Unmarshal(raw, &cards) == nil {
			for idx, c := range cards {
				cid := jsonStringField(c, "id")
				if cid == "" {
					cid = fmt.Sprintf("persona_%d", idx+1)
				}
				uid := "persona:" + cid
				if strings.HasPrefix(cid, "persona:") {
					uid = cid
					cid = strings.TrimPrefix(cid, "persona:")
				}
				cardCopy := make(map[string]any, len(c)+4)
				for k, v := range c {
					cardCopy[k] = v
				}
				isPromptOnlyDynamic := strings.Contains(strings.ToUpper(uid), "PERSONA-DYN-")
				if po, ok := cardCopy["prompt_only"].(bool); ok && po {
					isPromptOnlyDynamic = true
				}
				dstPath := ""
				fileURL := ""
				if isPromptOnlyDynamic {
					// 动态人设严格保持纯文本骨相锚点（零真人照片输入），清理任何历史遗留 file_path/file_url
					delete(cardCopy, "file_path")
					delete(cardCopy, "file_url")
					delete(cardCopy, "fileUrl")
					delete(cardCopy, "image_path")
					cardCopy["prompt_only"] = true
				} else {
					srcPersona := resolveAssetSourceImage(
						packRoot,
						byBase,
						jsonStringField(cardCopy, "image_path"),
						jsonStringField(cardCopy, "file_path"),
						jsonStringField(cardCopy, "path"),
						filepath.Join("cards", "personas", cid+".png"),
						filepath.Join("cards", "personas", "PERSONA-"+cid+".png"),
						filepath.Join("cards", cid+".png"),
					)
					if srcPersona != "" {
						safeName := sanitizeVisualAssetFileName(uid, srcPersona)
						personaDir := filepath.Join(managedRoot, model.JdVisualAssetKindPersonaCard)
						if slimPath, _, _, _, sErr := stageCompressedPhotoToManagedDir(personaDir, safeName, srcPersona, false); sErr == nil {
							dstPath = finalStagePath(slimPath)
							fileURL = buildVisualAssetFileURL(model.JdVisualAssetKindPersonaCard, filepath.Base(slimPath))
						} else if staged, cErr := copyVisualAssetToManagedDir(personaDir, safeName, srcPersona); cErr == nil {
							dstPath = finalStagePath(staged)
							fileURL = buildVisualAssetFileURL(model.JdVisualAssetKindPersonaCard, safeName)
						}
					}
				}
				cardCopy["asset_uid"] = uid
				if dstPath != "" {
					cardCopy["file_path"] = dstPath
				}
				if fileURL != "" {
					cardCopy["file_url"] = fileURL
				}
				if jsonStringField(cardCopy, "multiview_prompt_cn") == "" {
					if mpFile := jsonStringField(cardCopy, "multiview_prompt_file"); mpFile != "" {
						var mpPath string
						if filepath.IsAbs(mpFile) {
							mpPath = filepath.Clean(mpFile)
						} else {
							mpPath = filepath.Clean(filepath.Join(packRoot, filepath.FromSlash(mpFile)))
						}
						if rawTxt, rErr := os.ReadFile(mpPath); rErr == nil && strings.TrimSpace(string(rawTxt)) != "" {
							cardCopy["multiview_prompt_cn"] = strings.TrimSpace(string(rawTxt))
						} else {
							altPath := filepath.Clean(filepath.Join(packRoot, "cards", "personas", filepath.Base(mpFile)))
							if rawTxt2, rErr2 := os.ReadFile(altPath); rErr2 == nil && strings.TrimSpace(string(rawTxt2)) != "" {
								cardCopy["multiview_prompt_cn"] = strings.TrimSpace(string(rawTxt2))
							}
						}
					}
				}
				if jsonStringField(cardCopy, "prompt_anchor") == "" {
					paParts := make([]string, 0, 4)
					if ap := strings.TrimSpace(jsonStringField(cardCopy, "distilled_appearance_cn")); ap != "" {
						paParts = append(paParts, strings.TrimRight(ap, "。 "))
					} else {
						ageStr := strings.TrimSpace(jsonStringField(cardCopy, "age"))
						gStr := strings.ToLower(strings.TrimSpace(jsonStringField(cardCopy, "gender")))
						gCN := "东亚女性素人"
						if gStr == "male" || gStr == "男" {
							gCN = "东亚男性素人"
						}
						if ageStr != "" {
							paParts = append(paParts, ageStr+gCN)
						} else {
							paParts = append(paParts, gCN)
						}
						if fb := strings.TrimSpace(jsonStringField(cardCopy, "face_bone")); fb != "" {
							paParts = append(paParts, fb)
						}
						if hr := strings.TrimSpace(jsonStringField(cardCopy, "hair")); hr != "" {
							paParts = append(paParts, hr)
						}
					}
					if ex := strings.TrimSpace(jsonStringField(cardCopy, "expression")); ex != "" {
						paParts = append(paParts, ex)
					}
					if len(paParts) > 0 {
						cardCopy["prompt_anchor"] = strings.Join(paParts, "，")
					}
				}
				gender := jsonStringField(cardCopy, "gender")
				title := jsonStringField(cardCopy, "title")
				ageGroup := jsonStringField(cardCopy, "age_group")
				catL3 := jsonStringField(cardCopy, "cat_l3")
				if catL3 == "" {
					catL3 = jsonStringField(cardCopy, "cate3")
				}
				promptTxt := strings.TrimSpace(strings.Join([]string{
					title,
					jsonStringField(cardCopy, "age"),
					jsonStringField(cardCopy, "face_bone"),
					jsonStringField(cardCopy, "hair"),
					jsonStringField(cardCopy, "expression"),
				}, " · "))
				metaBytes, _ := json.Marshal(cardCopy)
				items = append(items, model.JdVisualAssetItem{
					AssetUID:    uid,
					AssetKind:   model.JdVisualAssetKindPersonaCard,
					Title:       title,
					Slot:        "PERSONA",
					AgeGroup:    ageGroup,
					CatL3:       catL3,
					ProductMode: "wearable",
					Gender:      gender,
					PromptText:  promptTxt,
					MetaJSON:    string(metaBytes),
					FilePath:    dstPath,
					FileURL:     fileURL,
					SourceBatch: sourceBatch,
					Enabled:     true,
				})
			}
		}
	}

	// 5. 解析 规则/机位规则.json 或 cards/camera_rules.json / camera_lighting_cards.json
	cameraCandidates := []string{
		filepath.Join(packRoot, "规则", "机位规则.json"),
		filepath.Join(packRoot, "cards", "camera_rules.json"),
		filepath.Join(packRoot, "cards", "camera_lighting_cards.json"),
	}
	for _, camFile := range cameraCandidates {
		raw, err := os.ReadFile(camFile)
		if err != nil {
			continue
		}
		var cards []map[string]any
		if json.Unmarshal(raw, &cards) != nil || len(cards) == 0 {
			continue
		}
		isPureCameraRules := strings.HasSuffix(camFile, "camera_rules.json") || strings.HasSuffix(camFile, "机位规则.json")
		for idx, c := range cards {
			cid := jsonStringField(c, "id")
			if cid == "" {
				cid = fmt.Sprintf("camera_%d", idx+1)
			}
			uid := "camera:" + cid
			if strings.HasPrefix(cid, "camera:") {
				uid = cid
				cid = strings.TrimPrefix(cid, "camera:")
			}
			cardCopy := make(map[string]any, len(c)+6)
			for k, v := range c {
				cardCopy[k] = v
			}
			dstPath := ""
			fileURL := ""
			if !isPureCameraRules {
				srcCam := resolveAssetSourceImage(
					packRoot,
					byBase,
					jsonStringField(cardCopy, "image_path"),
					jsonStringField(cardCopy, "file_path"),
					jsonStringField(cardCopy, "path"),
					filepath.Join("cards", "cameras", cid+".png"),
					filepath.Join("cards", "cameras", "CAM-"+cid+".png"),
					filepath.Join("cards", cid+".png"),
				)
				if srcCam != "" {
					safeName := sanitizeVisualAssetFileName(uid, srcCam)
					if staged, cErr := copyVisualAssetToManagedDir(filepath.Join(managedRoot, model.JdVisualAssetKindCameraCard), safeName, srcCam); cErr == nil {
						dstPath = finalStagePath(staged)
						fileURL = buildVisualAssetFileURL(model.JdVisualAssetKindCameraCard, safeName)
					}
				}
			}
			cardCopy["asset_uid"] = uid
			if dstPath != "" {
				cardCopy["file_path"] = dstPath
			} else {
				delete(cardCopy, "image_path")
				delete(cardCopy, "file_path")
			}
			if fileURL != "" {
				cardCopy["file_url"] = fileURL
			} else {
				delete(cardCopy, "file_url")
			}
			promptOnly := true
			if rawPO, ok := cardCopy["prompt_only"].(bool); ok {
				promptOnly = rawPO
			}
			cardCopy["prompt_only"] = promptOnly
			title := jsonStringField(cardCopy, "title")
			slotVal := "CAMERA_RULE"
			if !isPureCameraRules {
				slotVal = "CAMERA"
			}
			promptTxt := joinNonEmptyVisualFields(
				title,
				firstNonEmptySkillText(jsonStringField(cardCopy, "focal_length"), jsonStringField(cardCopy, "device")),
				jsonStringField(cardCopy, "dof"),
				jsonStringField(cardCopy, "shooting_rule"),
				jsonStringField(cardCopy, "light"),
				jsonStringField(cardCopy, "color_rule"),
			)
			metaBytes, _ := json.Marshal(cardCopy)
			items = append(items, model.JdVisualAssetItem{
				AssetUID:    uid,
				AssetKind:   model.JdVisualAssetKindCameraCard,
				Title:       title,
				Slot:        slotVal,
				PromptOnly:  promptOnly,
				ProductMode: inferVisualAssetProductMode(jsonStringField(cardCopy, "product_mode"), "", promptTxt),
				PromptText:  promptTxt,
				MetaJSON:    string(metaBytes),
				FilePath:    dstPath,
				FileURL:     fileURL,
				SourceBatch: sourceBatch,
				Enabled:     true,
			})
		}
		break
	}

	// 6. 解析 规则/光影规则.json 或 cards/lighting_rules.json（纯文本光影规则，不要求配图）
	lightingPath := filepath.Join(packRoot, "规则", "光影规则.json")
	if _, err := os.Stat(lightingPath); err != nil {
		lightingPath = filepath.Join(packRoot, "cards", "lighting_rules.json")
	}
	if raw, err := os.ReadFile(lightingPath); err == nil {
		var rules []map[string]any
		if json.Unmarshal(raw, &rules) == nil {
			for idx, c := range rules {
				lid := jsonStringField(c, "id")
				if lid == "" {
					lid = fmt.Sprintf("light_%d", idx+1)
				}
				uid := "lighting:" + lid
				if strings.HasPrefix(lid, "lighting:") {
					uid = lid
				}
				ruleCopy := make(map[string]any, len(c)+4)
				for k, v := range c {
					ruleCopy[k] = v
				}
				ruleCopy["asset_uid"] = uid
				ruleCopy["asset_kind"] = model.JdVisualAssetKindLightingRule
				ruleCopy["prompt_only"] = true
				delete(ruleCopy, "image_path")
				delete(ruleCopy, "file_path")
				delete(ruleCopy, "file_url")

				title := jsonStringField(ruleCopy, "title")
				lightingTag := jsonStringField(ruleCopy, "lighting_tag")
				promptTxt := joinNonEmptyVisualFields(
					title,
					lightingTag,
					jsonStringField(ruleCopy, "light"),
					jsonStringField(ruleCopy, "color_temperature"),
					jsonStringField(ruleCopy, "exposure_rule"),
					jsonStringField(ruleCopy, "color_rule"),
				)
				metaBytes, _ := json.Marshal(ruleCopy)
				items = append(items, model.JdVisualAssetItem{
					AssetUID:    uid,
					AssetKind:   model.JdVisualAssetKindLightingRule,
					Title:       title,
					Slot:        "LIGHTING_RULE",
					LightingTag: lightingTag,
					PromptOnly:  true,
					ProductMode: inferVisualAssetProductMode(jsonStringField(ruleCopy, "product_mode"), "", promptTxt),
					PromptText:  promptTxt,
					MetaJSON:    string(metaBytes),
					SourceBatch: sourceBatch,
					Enabled:     true,
				})
			}
		}
	}

	// 6.5 解析 规则/类目镜头配方.json（兼容 cards/category_shot_recipes.json）并持久化至托管根目录
	recipesPath := resolveFirstExistingVisualPackFile(
		packRoot,
		filepath.Join("规则", "类目镜头配方.json"),
		filepath.Join("cards", "category_shot_recipes.json"),
	)
	if rawRec, err := os.ReadFile(recipesPath); err == nil && len(rawRec) > 0 {
		var recipesMap map[string]any
		if json.Unmarshal(rawRec, &recipesMap) == nil && len(recipesMap) > 0 {
			if normRec, mErr := json.MarshalIndent(recipesMap, "", "  "); mErr == nil {
				_ = os.MkdirAll(managedRoot, 0o755)
				_ = writeFileAtomicBytes(filepath.Join(managedRoot, "category_shot_recipes.json"), normRec)
			}
		}
	}

	// 7. 若开启了平台对象存储，使用 8 并发池确定性上传至云端并回写永久 URL 与 object_key（增量导入自动复用已有完全一致的云端 URL，秒级同步）
	if s != nil && len(items) > 0 {
		obj, _, configured, _ := s.ResolveEffectiveStorageConfig()
		if configured && obj.Enabled {
			assetsPrefix := s.ResolveEffectiveJdAssetsPrefix()
			if existingURLByUID == nil && stageRoot == finalRoot && s.store != nil {
				existingURLByUID = s.store.GetJdVisualAssetURLMapByUID()
			}
			var wg sync.WaitGroup
			sem := make(chan struct{}, 8)
			for idx := range items {
				wg.Add(1)
				sem <- struct{}{}
				go func(i int) {
					defer wg.Done()
					defer func() { <-sem }()
					it := &items[i]
					cloudFolder := resolveJdVisualAssetCloudFolder(it.AssetKind)
					if strings.TrimSpace(it.FilePath) == "" {
						raw := buildJdVisualAssetRuleJSON(*it)
						ruleName := resolveJdVisualAssetRuleFilename(*it)
						finalURL, objKey, uploaded, uErr := s.uploadDeterministicJdObject(
							context.Background(),
							cloudFolder,
							ruleName,
							"application/json; charset=utf-8",
							raw,
							"",
						)
						if uErr != nil || !uploaded || finalURL == "" {
							return
						}
						var meta map[string]any
						if json.Unmarshal([]byte(it.MetaJSON), &meta) != nil || meta == nil {
							meta = map[string]any{}
						}
						meta["rule_url"] = finalURL
						meta["object_key"] = objKey
						if updatedMeta, mErr := json.Marshal(meta); mErr == nil {
							it.MetaJSON = string(updatedMeta)
						}
						return
					}
					kindRoot := filepath.Clean(filepath.Join(finalRoot, it.AssetKind))
					rel, relErr := filepath.Rel(kindRoot, filepath.Clean(it.FilePath))
					if relErr != nil || strings.HasPrefix(rel, "..") {
						rel = filepath.Base(it.FilePath)
					}
					expectedKey := buildDeterministicJdObjectKey(assetsPrefix, cloudFolder, filepath.ToSlash(rel))
					expectedURL := strings.TrimSpace(yuntuembed.PermanentObjectURL(obj, expectedKey))
					if existingURLByUID != nil && expectedURL != "" && existingURLByUID[it.AssetUID] == expectedURL {
						it.FileURL = expectedURL
						var meta map[string]any
						if json.Unmarshal([]byte(it.MetaJSON), &meta) == nil && meta != nil {
							meta["file_url"] = expectedURL
							meta["object_key"] = expectedKey
							if rule, ok := meta["rule"].(map[string]any); ok {
								rule["file_url"] = expectedURL
							}
							if updatedMeta, mErr := json.Marshal(meta); mErr == nil {
								it.MetaJSON = string(updatedMeta)
							}
						}
						return
					}
					readPath := it.FilePath
					if stageRoot != finalRoot {
						if relDisk, relErr := filepath.Rel(finalRoot, filepath.Clean(it.FilePath)); relErr == nil && !strings.HasPrefix(relDisk, "..") {
							readPath = filepath.Join(stageRoot, relDisk)
						}
					}
					raw, rErr := os.ReadFile(readPath)
					if rErr != nil || len(raw) == 0 {
						return
					}
					ct := http.DetectContentType(raw)
					finalURL, objKey, uploaded, uErr := s.uploadDeterministicJdObject(
						context.Background(),
						cloudFolder,
						filepath.ToSlash(rel),
						ct,
						raw,
						it.FileURL,
					)
					if uErr != nil || !uploaded || finalURL == "" {
						return
					}
					it.FileURL = finalURL
					var meta map[string]any
					if json.Unmarshal([]byte(it.MetaJSON), &meta) == nil && meta != nil {
						meta["file_url"] = finalURL
						meta["object_key"] = objKey
						if rule, ok := meta["rule"].(map[string]any); ok {
							rule["file_url"] = finalURL
						}
						if updatedMeta, mErr := json.Marshal(meta); mErr == nil {
							it.MetaJSON = string(updatedMeta)
						}
					}
				}(idx)
			}
			wg.Wait()
			s.maybeEnforceJdLocalAssetCacheQuotaAsync()
		}
	}

	// 5. 解析自然语言摄影剧本库 (scene_recipe)：纯文本 JSON，绝不携带任何原帖参考图
	if recipeItems := collectSceneRecipeAssetsFromDir(packRoot, sourceBatch, tombUIDs); len(recipeItems) > 0 {
		items = append(items, recipeItems...)
	}

	return items, skipped, nil
}

func parseEnvViewIndex(raw any, uid string) int {
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		s := strings.ToUpper(strings.TrimSpace(v))
		s = strings.TrimPrefix(s, "V")
		if n, err := strconv.Atoi(s); err == nil {
			return n
		}
	}
	low := strings.ToLower(strings.TrimSpace(uid))
	for _, sep := range []string{"_v", "-v"} {
		if idx := strings.LastIndex(low, sep); idx >= 0 {
			if n, err := strconv.Atoi(low[idx+len(sep):]); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func extractPoseSubdirFromRelPath(relNorm string) (poseCategory string, catDir string, isShapeBucket bool) {
	anchors := []struct {
		token string
		pcat  string
	}{
		{"/手部特写/", "handheld_closeup"},
		{"动作/手部特写/", "handheld_closeup"},
		{"/静物平铺/", "still_layout"},
		{"/静物平铺/", "still_layout"},
		{"动作/静物平铺/", "still_layout"},
		{"/地面落地/", "floor_layout"},
		{"动作/地面落地/", "floor_layout"},
		{"/地面构图/", "floor_layout"},
		{"动作/地面构图/", "floor_layout"},
		{"/手部特写/", "handheld_closeup"},
		{"动作/手部特写/", "handheld_closeup"},
		{"/静物构图/", "still_layout"},
		{"动作/静物构图/", "still_layout"},
		{"/人物全身/", "human_full"},
		{"动作/人物全身/", "human_full"},
		{"/人物穿搭/全身/", "human_full"},
		{"/人物坐姿/", "human_seated"},
		{"动作/人物坐姿/", "human_seated"},
		{"/人物穿搭/坐姿/", "human_seated"},
		{"/人物上半身/", "human_upper"},
		{"动作/人物上半身/", "human_upper"},
		{"/人物穿搭/上半身/", "human_upper"},
		{"/细节展示/", "detail_closeup"},
		{"动作/细节展示/", "detail_closeup"},
		{"/人物下半身/", "footwear_legs"},
		{"动作/人物下半身/", "footwear_legs"},
		{"/人物穿搭/下半身/", "footwear_legs"},
	}
	for _, a := range anchors {
		if idx := strings.Index(relNorm, a.token); idx >= 0 {
			rest := relNorm[idx+len(a.token):]
			if slash := strings.Index(rest, "/"); slash > 0 {
				sub := strings.TrimSpace(rest[:slash])
				switch sub {
				case "女", "男", "全身", "坐姿", "上半身", "下半身", "细节展示", "静物平铺", "手部特写", "地面落地", "人物穿搭", "静物构图":
					return a.pcat, "", false
				}
				return a.pcat, sub, sub == "_通用形态桶"
			}
			return a.pcat, "", false
		}
	}
	return "", "", false
}

func inferVisualEnvSubSurfaceGo(rawSub, spaceEnv, title, envPrompt, catL3 string) string {
	explicit := strings.ToLower(strings.TrimSpace(rawSub))
	switch explicit {
	case "desk_office", "kitchen_dining", "vanity_bath", "tea_living", "bed_fabric", "outdoor_table":
		return explicit
	}
	txt := strings.ToLower(strings.Join([]string{title, envPrompt, catL3}, " "))
	if spaceEnv == "outdoor" || stringsContainsAny(txt, "外摆", "蛋卷桌", "石桌", "野餐", "露营桌", "营地桌", "outdoor_table") {
		return "outdoor_table"
	}
	if stringsContainsAny(txt, "书桌", "办公桌", "电脑桌", "键盘", "鼠标", "显示器", "笔记本", "平板", "手机", "图书", "文具", "潮玩", "积木", "desk") {
		return "desk_office"
	}
	if stringsContainsAny(txt, "餐桌", "厨房", "岛台", "灶台", "厨具", "餐具", "砧板", "菜板", "生鲜", "粮油", "调料", "零食", "酒", "饮品", "水果", "kitchen", "dining") {
		return "kitchen_dining"
	}
	if stringsContainsAny(txt, "梳妆台", "洗漱台", "浴室柜", "镜台", "大理石台", "护肤", "美妆", "口红", "面霜", "香水", "首饰", "珠宝", "腕表", "眼镜", "vanity") {
		return "vanity_bath"
	}
	if stringsContainsAny(txt, "床单", "床面", "被褥", "布艺", "沙发面", "毛绒", "枕头", "bed_fabric", "sofa") {
		return "bed_fabric"
	}
	return "tea_living"
}

func stringsContainsAny(haystack string, subs ...string) bool {
	for _, s := range subs {
		if strings.Contains(haystack, s) {
			return true
		}
	}
	return false
}

func joinNonEmptyVisualFields(parts ...string) string {
	filtered := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			filtered = append(filtered, s)
		}
	}
	return strings.Join(filtered, " · ")
}

// inferPoseSeedingSemanticsGo 为入库动作线稿提供四维种草语义（pose_family / gaze_mode / expression_vibe / prop_tag）推断与归一化兜底。
func inferPoseSeedingSemanticsGo(
	title, actionCN, shotScale, slot string,
	hasBackPose, requiresSeating bool,
	cameraPitch, headDir, handGesture, exprCue string,
	hasProp bool,
	propGenericDesc, rawFamily, rawGaze, rawExpr, rawPropTag string,
) (string, string, string, string) {
	blob := strings.Join([]string{title, actionCN, handGesture, propGenericDesc}, " ")
	cleanBlob := blob
	for _, noise := range []string{"靠近", "走势", "走线", "平行", "同步"} {
		cleanBlob = strings.ReplaceAll(cleanBlob, noise, "")
	}

	normFamily := func(raw string) string {
		f := strings.ToLower(strings.TrimSpace(raw))
		switch f {
		case "standing_casual":
			return "stand_casual"
		case "walking_stride":
			return "walk_stride"
		case "seated_casual":
			return "seated_chill"
		case "garment_adjust", "upper_detail_interact":
			return "touch_garment"
		default:
			return f
		}
	}

	poseFamily := normFamily(rawFamily)
	upperScale := strings.ToUpper(strings.TrimSpace(shotScale))
	if poseFamily == "" {
		switch {
		case requiresSeating || upperScale == "SEATED_FULL" || strings.ToUpper(strings.TrimSpace(slot)) == "DYNAMIC_SEATED":
			poseFamily = "seated_chill"
		case strings.Contains(cleanBlob, "攀") || strings.Contains(cleanBlob, "登") || strings.Contains(cleanBlob, "踏阶") || strings.Contains(cleanBlob, "台阶"):
			poseFamily = "step_climb"
		case strings.Contains(cleanBlob, "倚靠") || strings.Contains(cleanBlob, "靠墙") || strings.Contains(cleanBlob, "靠栏") || strings.Contains(cleanBlob, "倚栏") || strings.Contains(cleanBlob, "扶栏") || strings.Contains(cleanBlob, "护栏"):
			poseFamily = "lean_rest"
		case strings.Contains(cleanBlob, "插兜") || strings.Contains(cleanBlob, "叉腰"):
			poseFamily = "pocket_casual"
		case strings.ContainsAny(cleanBlob, "拉链衣领领口袖口整理") || upperScale == "CHEST_HALF":
			poseFamily = "touch_garment"
		case strings.Contains(cleanBlob, "迈步") || strings.Contains(cleanBlob, "行走") || strings.Contains(cleanBlob, "步行") || strings.Contains(cleanBlob, "大步") || strings.Contains(cleanBlob, "走路") || strings.Contains(cleanBlob, "回头") || strings.Contains(cleanBlob, "回眸") || upperScale == "LOW_ANGLE_SHOE":
			poseFamily = "walk_stride"
		default:
			poseFamily = "stand_casual"
		}
	}
	if (upperScale == "MACRO_DETAIL" || upperScale == "HAND_DETAIL") && (poseFamily == "walk_stride" || poseFamily == "step_climb" || poseFamily == "lean_rest") {
		poseFamily = "touch_garment"
	} else if upperScale == "LOW_ANGLE_SHOE" {
		poseFamily = "walk_stride"
	}

	gazeMode := strings.TrimSpace(rawGaze)
	if gazeMode == "" {
		gazeBlob := strings.Join([]string{title, actionCN, headDir, exprCue}, " ")
		switch {
		case hasBackPose || strings.Contains(gazeBlob, "背影") || strings.Contains(gazeBlob, "背对"):
			gazeMode = "back_turn"
		case strings.Contains(gazeBlob, "看镜头") || strings.Contains(gazeBlob, "直视镜头") || strings.Contains(gazeBlob, "平视镜头"):
			gazeMode = "camera_eye_contact"
		case strings.ContainsAny(gazeBlob, "低头垂眸向下低垂看鞋看包看手"):
			gazeMode = "look_down_focus"
		default:
			gazeMode = "candid_away"
		}
	}

	exprVibe := strings.TrimSpace(rawExpr)
	if exprVibe == "" {
		switch {
		case hasBackPose:
			exprVibe = "背影氛围留白"
		case strings.ContainsAny(exprCue, "笑嘴角"):
			exprVibe = "松弛浅笑"
		case gazeMode == "look_down_focus":
			exprVibe = "垂眸专注"
		case cameraPitch == "low_angle_up":
			exprVibe = "随性抬头轻瞥"
		default:
			exprVibe = "日常松弛平淡"
		}
	}

	propTag := strings.ToLower(strings.TrimSpace(rawPropTag))
	if propTag == "" {
		if !hasProp && strings.TrimSpace(propGenericDesc) == "" {
			propTag = "none"
		} else if strings.Contains(blob, "帽") {
			propTag = "cap_or_hat"
		} else if strings.Contains(blob, "口罩") {
			propTag = "face_mask"
		} else if strings.Contains(blob, "墨镜") || strings.Contains(blob, "太阳镜") {
			if strings.Contains(blob, "头顶") || strings.Contains(blob, "发顶") || strings.Contains(blob, "领口") || strings.Contains(blob, "挂") {
				propTag = "sunglasses_perched"
			} else {
				propTag = "sunglasses_worn"
			}
		} else if strings.Contains(blob, "眼镜") || strings.Contains(blob, "平光镜") {
			propTag = "clear_glasses"
		} else if strings.Contains(blob, "帆布包") || strings.Contains(blob, "托特") {
			propTag = "canvas_tote"
		} else if strings.Contains(blob, "斜挎") || strings.Contains(blob, "腰包") {
			propTag = "crossbody_or_waist_bag"
		} else if strings.Contains(blob, "健身包") || strings.Contains(blob, "运动包") {
			propTag = "sport_duffel"
		} else if strings.Contains(blob, "背包") || strings.Contains(blob, "双肩包") || strings.Contains(blob, "肩带") {
			propTag = "backpack_strap"
		} else if strings.Contains(blob, "咖啡") || strings.Contains(blob, "热饮") {
			propTag = "coffee_cup"
		} else if strings.Contains(blob, "水壶") || strings.Contains(blob, "水杯") || strings.Contains(blob, "耳机") || strings.Contains(blob, "球拍") || strings.Contains(blob, "登山杖") {
			propTag = "water_bottle_or_gear"
		} else if strings.Contains(blob, "护栏") || strings.Contains(blob, "栏杆") || strings.Contains(blob, "岩石") {
			propTag = "rail_or_rock_touch"
		} else {
			propTag = "none"
		}
	}

	return poseFamily, gazeMode, exprVibe, propTag
}

func jsonStringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func normalizeSceneRecipeMapToAssetItem(raw map[string]any, sourceBatch string) (model.JdVisualAssetItem, bool) {
	if len(raw) == 0 {
		return model.JdVisualAssetItem{}, false
	}
	rt, _ := raw["routing_tags"].(map[string]any)
	pickTag := func(key, fallback string) string {
		if v := jsonStringField(raw, key); v != "" {
			return v
		}
		if rt != nil {
			if v := jsonStringField(rt, key); v != "" {
				return v
			}
		}
		return fallback
	}
	recipeID := jsonStringField(raw, "recipe_id")
	assetUID := jsonStringField(raw, "asset_uid")
	if assetUID == "" && recipeID != "" {
		assetUID = "recipe:" + recipeID
	}
	if recipeID == "" && assetUID != "" {
		recipeID = strings.TrimPrefix(assetUID, "recipe:")
	}
	if assetUID == "" {
		return model.JdVisualAssetItem{}, false
	}
	if !strings.HasPrefix(assetUID, "recipe:") {
		assetUID = "recipe:" + assetUID
	}

	domain := strings.ToLower(pickTag("category_domain", "apparel_outerwear"))
	catL1 := strings.TrimSpace(pickTag("cat_l1", ""))
	catL2 := strings.TrimSpace(pickTag("cat_l2", ""))
	sceneCategory := strings.TrimSpace(pickTag("scene_category", ""))
	ageGroup := strings.ToLower(pickTag("age_group", "adult"))
	subjectMode := strings.ToLower(pickTag("subject_mode", "wearable_single"))
	presenceMode := strings.ToLower(pickTag("presence_mode", ""))
	if presenceMode != "with_person" && presenceMode != "no_person" {
		if strings.Contains(subjectMode, "flatlay") || strings.Contains(subjectMode, "still") {
			presenceMode = "no_person"
		} else {
			presenceMode = "with_person"
		}
	}
	gender := strings.ToLower(pickTag("gender", "unisex"))
	if presenceMode == "no_person" {
		gender = "none"
	}
	silhouetteFit := strings.ToLower(pickTag("silhouette_fit", "any"))
	collarHood := strings.ToLower(pickTag("collar_hood_required", "none"))
	styleCluster := strings.ToLower(pickTag("style_cluster", "casual_street"))
	sensorPreset := strings.ToLower(pickTag("sensor_preset", "iphone_overcast"))
	toneKey := strings.ToLower(pickTag("tone_key", ""))
	if toneKey == "" {
		if cd, ok := raw["color_dna"].(map[string]any); ok {
			toneKey = strings.ToLower(jsonStringField(cd, "tone_key"))
		}
	}
	seasonTag := strings.ToLower(pickTag("season_tag", "all_season"))
	switch seasonTag {
	case "冬季", "autumn_winter":
		seasonTag = "winter"
	case "春秋":
		seasonTag = "spring_autumn"
	case "夏季", "spring_summer":
		seasonTag = "summer"
	case "四季通用":
		seasonTag = "all_season"
	}

	hasBackPose := false
	if v, ok := raw["has_back_pose"].(bool); ok {
		hasBackPose = v
	} else if rt != nil {
		if v, ok := rt["has_back_pose"].(bool); ok {
			hasBackPose = v
		}
	}

	title := jsonStringField(raw, "title")
	if title == "" {
		title = fmt.Sprintf("%s_%s_%s", domain, styleCluster, recipeID)
	}
	recipeObj, _ := raw["recipe"].(map[string]any)
	promptSummary := jsonStringField(raw, "prompt_text")
	if promptSummary == "" && recipeObj != nil {
		var parts []string
		for _, k := range []string{
			"camera_and_optics", "atmosphere_and_vibe", "environment_world", "lighting_and_contrast",
			"camera_device_and_optics", "scene_environment_prose", "lighting_and_color_prose",
		} {
			if p := jsonStringField(recipeObj, k); p != "" {
				parts = append(parts, p)
			}
		}
		promptSummary = strings.Join(parts, " ")
	}
	productMode := "wearable"
	if strings.Contains(subjectMode, "still") || domain == "electronics_3c" || domain == "home_living" || domain == "beauty" {
		productMode = "object"
	}

	meta := make(map[string]any, len(raw)+10)
	for k, v := range raw {
		// 严格过滤任何可能误带入的原帖本地路径或图片字段，保障 0 原图入库
		lk := strings.ToLower(k)
		if lk == "local_audit_board" || lk == "audit_board_path" || lk == "source_images" || lk == "image_path" || lk == "file_path" || lk == "file_url" {
			continue
		}
		meta[k] = v
	}
	meta["recipe_id"] = recipeID
	meta["asset_uid"] = assetUID
	meta["title"] = title
	meta["prompt_only"] = true
	meta["category_domain"] = domain
	meta["presence_mode"] = presenceMode
	meta["age_group"] = ageGroup
	meta["subject_mode"] = subjectMode
	meta["gender"] = gender
	meta["silhouette_fit"] = silhouetteFit
	meta["collar_hood_required"] = collarHood
	meta["has_back_pose"] = hasBackPose
	meta["style_cluster"] = styleCluster
	meta["sensor_preset"] = sensorPreset
	if catL1 != "" {
		meta["cat_l1"] = catL1
	}
	if catL2 != "" {
		meta["cat_l2"] = catL2
	}
	if sceneCategory != "" {
		meta["scene_category"] = sceneCategory
	}
	if toneKey != "" {
		meta["tone_key"] = toneKey
	}
	meta["season_tag"] = seasonTag
	meta["routing_tags"] = map[string]any{
		"cat_l1":               catL1,
		"cat_l2":               catL2,
		"scene_category":       sceneCategory,
		"season_tag":           seasonTag,
		"category_domain":      domain,
		"presence_mode":        presenceMode,
		"age_group":            ageGroup,
		"subject_mode":         subjectMode,
		"gender":               gender,
		"silhouette_fit":       silhouetteFit,
		"collar_hood_required": collarHood,
		"has_back_pose":        hasBackPose,
		"style_cluster":        styleCluster,
	}
	if _, ok := meta["qa_stats"]; !ok {
		meta["qa_stats"] = map[string]any{
			"qa_pass_count":       0,
			"qa_warn_count":       0,
			"qa_fail_count":       0,
			"human_approved":      0,
			"human_excellent":     0,
			"human_rejected":      0,
			"qa_pass_rate":        0.80,
			"effective_weight":    1.0,
			"consecutive_qa_fail": 0,
		}
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return model.JdVisualAssetItem{}, false
	}
	return model.JdVisualAssetItem{
		AssetUID:      assetUID,
		AssetKind:     model.JdVisualAssetKindSceneRecipe,
		Slot:          "RECIPE_GRID",
		CatL1:         catL1,
		CatL2:         catL2,
		CatL3:         domain,
		SceneCategory: sceneCategory,
		SeasonTag:     seasonTag,
		ProductMode:   productMode,
		Gender:        gender,
		HasBackPose: hasBackPose,
		PromptText:  promptSummary,
		MetaJSON:    string(metaBytes),
		FilePath:    "",
		FileURL:     "",
		SourceBatch: sourceBatch,
		Enabled:     true,
	}, true
}

func collectSceneRecipeAssetsFromDir(packRoot, sourceBatch string, tombUIDs map[string]bool) []model.JdVisualAssetItem {
	seen := make(map[string]struct{})
	out := make([]model.JdVisualAssetItem, 0)
	addRaw := func(raw map[string]any) {
		it, ok := normalizeSceneRecipeMapToAssetItem(raw, sourceBatch)
		if !ok {
			return
		}
		if _, dup := seen[it.AssetUID]; dup {
			return
		}
		bare := strings.TrimPrefix(it.AssetUID, "recipe:")
		if tombUIDs != nil && (tombUIDs[it.AssetUID] || tombUIDs[bare]) {
			return
		}
		seen[it.AssetUID] = struct{}{}
		out = append(out, it)
	}
	parseJSONFile := func(p string) {
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			return
		}
		var obj map[string]any
		if json.Unmarshal(b, &obj) == nil && len(obj) > 0 {
			if arr, ok := obj["recipes"].([]any); ok {
				for _, el := range arr {
					if m, ok2 := el.(map[string]any); ok2 {
						addRaw(m)
					}
				}
				return
			}
			if jsonStringField(obj, "recipe_id") != "" || jsonStringField(obj, "asset_uid") != "" {
				addRaw(obj)
				return
			}
		}
		var arr []map[string]any
		if json.Unmarshal(b, &arr) == nil {
			for _, m := range arr {
				addRaw(m)
			}
		}
	}

	// 1. 优先读取独立剧本目录 摄影剧本/**/*.json（兼容旧 recipes/**/*.json）
	for _, dirName := range []string{"摄影剧本", "recipes"} {
		recipesDir := filepath.Join(packRoot, dirName)
		if st, err := os.Stat(recipesDir); err == nil && st.IsDir() {
			_ = filepath.WalkDir(recipesDir, func(p string, d os.DirEntry, wErr error) error {
				if wErr != nil || d == nil || d.IsDir() {
					return nil
				}
				if strings.HasSuffix(strings.ToLower(d.Name()), ".json") && !strings.HasPrefix(d.Name(), ".") {
					parseJSONFile(p)
				}
				return nil
			})
		}
	}
	// 2. 兼容统一导出包与规则包路径
	for _, rel := range []string{
		filepath.Join("导出汇总", "摄影剧本汇总包.json"),
		"摄影剧本汇总包.json",
		filepath.Join("exports", "scene_recipes_bundle.json"),
		"scene_recipes_bundle.json",
		filepath.Join("规则", "摄影剧本库.json"),
		filepath.Join("cards", "scene_recipes.json"),
	} {
		fp := filepath.Join(packRoot, rel)
		if st, err := os.Stat(fp); err == nil && !st.IsDir() {
			parseJSONFile(fp)
		}
	}
	return out
}

// POST /api/jd/graphic/visual-assets/scene-recipes/import
// 专用于外置技能 jd-scene-recipe-extractor 或后台界面增量导入纯文本自然语言摄影剧本（0 原图入库，保留线上 QA 飞轮数据）。
func (s *Server) handleImportJdSceneRecipes(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SourceBatch    string           `json:"sourceBatch"`
		Recipes        []map[string]any `json:"recipes"`
		Items          []map[string]any `json:"items"`
		SkipTombstones *bool            `json:"skipTombstones"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "解析摄影剧本 JSON 失败："+err.Error())
		return
	}
	rawList := body.Recipes
	if len(rawList) == 0 {
		rawList = body.Items
	}
	if len(rawList) == 0 {
		writeErr(w, http.StatusBadRequest, "请提供非空的 recipes 数组")
		return
	}
	batch := strings.TrimSpace(body.SourceBatch)
	if batch == "" {
		batch = fmt.Sprintf("scene_recipes_%d", time.Now().Unix())
	}
	items := make([]model.JdVisualAssetItem, 0, len(rawList))
	invalidCount := 0
	for _, raw := range rawList {
		it, ok := normalizeSceneRecipeMapToAssetItem(raw, batch)
		if !ok {
			invalidCount++
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		writeErr(w, http.StatusBadRequest, "没有合法的摄影剧本条目（缺少 recipe_id / asset_uid）")
		return
	}
	skipTombstones := true
	if body.SkipTombstones != nil {
		skipTombstones = *body.SkipTombstones
	}
	imported, updated, err := s.store.UpsertJdVisualAssetsBatchSkippingTombstones(items, skipTombstones)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "摄影剧本入库失败", err)
		return
	}
	s.store.PurgeAllJdOrchestrateCaches()
	stats, _ := s.store.GetJdVisualAssetStats()
	writeOK(w, map[string]any{
		"sourceBatch": batch,
		"received":    len(rawList),
		"imported":    imported,
		"updated":     updated,
		"invalid":     invalidCount,
		"skipped":     len(items) - imported - updated,
		"stats":       stats,
	})
}
