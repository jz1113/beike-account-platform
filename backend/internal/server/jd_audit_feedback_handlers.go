package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// extractJdContentRecipeAssets 从成片 recipe_meta.json 提取空镜组 ID 与各分镜动作 UID。
func (s *Server) extractJdContentRecipeAssets(contentID int64) (sceneGroupID string, poseUIDs []string, panelLabels []string) {
	if s == nil || s.store == nil || contentID <= 0 {
		return "", nil, nil
	}
	recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "recipe_meta.json")
	raw, err := os.ReadFile(recipePath)
	if err != nil || len(raw) == 0 {
		return "", nil, nil
	}
	var rm map[string]any
	if json.Unmarshal(raw, &rm) != nil {
		return "", nil, nil
	}
	sceneGroupID, _, _ = extractRecipeEnvGroupAndSpace(rm)
	if sel, ok := rm["selected_assets"].(map[string]any); ok {
		if sceneGroupID == "" {
			if sg := strings.TrimSpace(fmt.Sprintf("%v", sel["scene_group_id"])); sg != "" && sg != "<nil>" {
				sceneGroupID = sg
			}
		}
		if ruid := strings.TrimSpace(fmt.Sprintf("%v", sel["recipe_uid"])); ruid != "" && ruid != "<nil>" {
			poseUIDs = append(poseUIDs, ruid)
		}
	}
	if ruidTop := strings.TrimSpace(fmt.Sprintf("%v", rm["recipe_uid"])); ruidTop != "" && ruidTop != "<nil>" {
		found := false
		for _, existing := range poseUIDs {
			if existing == ruidTop {
				found = true
				break
			}
		}
		if !found {
			poseUIDs = append(poseUIDs, ruidTop)
		}
	}
	if rawShots, ok := rm["shots_plan"].([]any); ok {
		for _, item := range rawShots {
			sm, ok2 := item.(map[string]any)
			if !ok2 {
				continue
			}
			pu := strings.TrimSpace(fmt.Sprintf("%v", sm["pose_uid"]))
			if pu == "<nil>" {
				pu = ""
			}
			lbl := strings.TrimSpace(fmt.Sprintf("%v", sm["shot_label"]))
			if lbl == "<nil>" {
				lbl = ""
			}
			poseUIDs = append(poseUIDs, pu)
			panelLabels = append(panelLabels, lbl)
		}
	}
	return sceneGroupID, poseUIDs, panelLabels
}

func (s *Server) lookupVisualAssetByAnyUID(kindPrefix, uid string) *model.JdVisualAssetItem {
	clean := strings.TrimSpace(uid)
	if clean == "" || s == nil || s.store == nil {
		return nil
	}
	if it, err := s.store.GetJdVisualAssetByUID(clean); err == nil && it != nil {
		return it
	}
	if kindPrefix != "" && !strings.HasPrefix(clean, kindPrefix+":") {
		if it, err := s.store.GetJdVisualAssetByUID(kindPrefix + ":" + clean); err == nil && it != nil {
			return it
		}
	}
	return nil
}

func extractVisualAssetMetaStr(metaJSON, key string) string {
	var m map[string]any
	if strings.TrimSpace(metaJSON) == "" || json.Unmarshal([]byte(metaJSON), &m) != nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func resolveVisualAssetTitle(item *model.JdVisualAssetItem) string {
	if item == nil {
		return ""
	}
	if t := strings.TrimSpace(item.Title); t != "" {
		return t
	}
	if t := extractVisualAssetMetaStr(item.MetaJSON, "title"); t != "" {
		return t
	}
	return strings.TrimSpace(item.AssetUID)
}

func (s *Server) deleteVisualAssetPhysicalFiles(ctx context.Context, item *model.JdVisualAssetItem, shouldRemoveFile bool) model.JdAuditDeletedMedia {
	if item == nil {
		return model.JdAuditDeletedMedia{}
	}
	rec := model.JdAuditDeletedMedia{
		Scope:       "visual_asset",
		FileName:    filepath.Base(strings.TrimSpace(item.FilePath)),
		OriginalURL: strings.TrimSpace(item.FileURL),
		AssetUID:    strings.TrimSpace(item.AssetUID),
		AssetTitle:  resolveVisualAssetTitle(item),
		PosePool:    strings.TrimSpace(item.PosePool),
	}
	if rec.FileName == "" || rec.FileName == "." || rec.FileName == ".." {
		rec.FileName = remoteBaseNameFromURL(item.FileURL, item.AssetUID)
	}

	keyCandidates := make([]string, 0, 3)
	seenKeys := make(map[string]struct{}, 3)
	addKey := func(k string) {
		ck := strings.TrimPrefix(strings.TrimSpace(k), "/")
		if ck == "" {
			return
		}
		if _, ok := seenKeys[ck]; !ok {
			seenKeys[ck] = struct{}{}
			keyCandidates = append(keyCandidates, ck)
		}
	}
	addKey(extractObjectKeyFromMetaJSON(item.MetaJSON))
	addKey(s.resolveManagedObjectKeyFromURL(item.FileURL))
	if ruleURL := extractVisualAssetMetaStr(item.MetaJSON, "rule_url"); ruleURL != "" {
		addKey(s.resolveManagedObjectKeyFromURL(ruleURL))
	}

	cloudAttempted := false
	cloudAllDeleted := true
	for _, k := range keyCandidates {
		if rec.ObjectKey == "" {
			rec.ObjectKey = k
		}
		if cnt, cErr := s.store.CountJdVisualAssetObjectRefs(k, item.FileURL); cErr == nil && cnt == 0 {
			attempted, deleted := s.deleteJdObjectTracked(ctx, k)
			if attempted {
				cloudAttempted = true
				if !deleted {
					cloudAllDeleted = false
				}
			}
		}
	}
	rec.CloudDeleted = cloudAttempted && cloudAllDeleted

	baseRoot := filepath.Clean(s.store.JdVisualAssetsDir())
	localMissingOrRemoved := true
	if shouldRemoveFile && strings.TrimSpace(item.FilePath) != "" {
		target := filepath.Clean(item.FilePath)
		if strings.HasPrefix(target, baseRoot+string(filepath.Separator)) {
			if rErr := os.Remove(target); rErr == nil || os.IsNotExist(rErr) {
				rec.LocalDeleted = true
			} else {
				localMissingOrRemoved = false
			}
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(target))
		}
	}
	if cachePath := s.resolveVisualAssetCachePath(*item); cachePath != "" && strings.HasPrefix(cachePath, baseRoot+string(filepath.Separator)) {
		cleanFP := filepath.Clean(strings.TrimSpace(item.FilePath))
		if shouldRemoveFile || cachePath != cleanFP {
			if rErr := os.Remove(cachePath); rErr == nil {
				rec.LocalDeleted = true
			} else if !os.IsNotExist(rErr) {
				localMissingOrRemoved = false
			}
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(cachePath))
		}
	}
	if !rec.LocalDeleted && strings.TrimSpace(item.FilePath) == "" {
		rec.LocalDeleted = true
	}
	rec.PurgeConfirmed = localMissingOrRemoved && (!cloudAttempted || cloudAllDeleted)
	return rec
}

func (s *Server) deleteSceneGroupWithFiles(ctx context.Context, groupID string) ([]model.JdAuditDeletedMedia, int64) {
	gid := strings.TrimSpace(groupID)
	if gid == "" {
		return nil, 0
	}
	var preDeleteItems []model.JdVisualAssetItem
	if envItems, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindEnvSheet}); lErr == nil {
		for _, it := range envItems {
			if strings.TrimSpace(resolveEnvItemSceneGroupID(it)) == gid || strings.TrimSpace(it.SceneGroupID) == gid {
				preDeleteItems = append(preDeleteItems, it)
			}
		}
	}
	orphanPaths, deleted, err := s.store.DeleteJdVisualSceneGroup(gid)
	if err != nil || deleted == 0 {
		return nil, 0
	}

	orphanSet := make(map[string]bool, len(orphanPaths))
	baseRoot := filepath.Clean(s.store.JdVisualAssetsDir())
	localAllCleared := true
	for _, fp := range orphanPaths {
		target := filepath.Clean(fp)
		orphanSet[target] = true
		if strings.HasPrefix(target, baseRoot+string(filepath.Separator)) {
			if rErr := os.Remove(target); rErr != nil && !os.IsNotExist(rErr) {
				localAllCleared = false
			}
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(target))
		}
	}

	deletedMedia := make([]model.JdAuditDeletedMedia, 0, len(preDeleteItems))
	handledKeys := make(map[string]bool)
	for _, it := range preDeleteItems {
		rec := model.JdAuditDeletedMedia{
			Scope:        "scene_group",
			FileName:     filepath.Base(strings.TrimSpace(it.FilePath)),
			OriginalURL:  strings.TrimSpace(it.FileURL),
			AssetUID:     strings.TrimSpace(it.AssetUID),
			AssetTitle:   resolveVisualAssetTitle(&it),
			LocalDeleted: true,
		}
		if rec.FileName == "" || rec.FileName == "." || rec.FileName == ".." {
			rec.FileName = remoteBaseNameFromURL(it.FileURL, it.AssetUID)
		}
		if cachePath := s.resolveVisualAssetCachePath(it); cachePath != "" && strings.HasPrefix(cachePath, baseRoot+string(filepath.Separator)) {
			if rErr := os.Remove(cachePath); rErr != nil && !os.IsNotExist(rErr) {
				localAllCleared = false
				rec.LocalDeleted = false
			}
			cleanupEmptyEnvGroupDir(baseRoot, filepath.Dir(cachePath))
		}
		if fp := filepath.Clean(strings.TrimSpace(it.FilePath)); fp != "" && fp != "." && !orphanSet[fp] && strings.HasPrefix(fp, baseRoot+string(filepath.Separator)) {
			if _, statErr := os.Stat(fp); statErr == nil {
				rec.LocalDeleted = false
			}
		}

		var keyCandidates []string
		for _, k := range []string{extractObjectKeyFromMetaJSON(it.MetaJSON), s.resolveManagedObjectKeyFromURL(it.FileURL)} {
			ck := strings.TrimPrefix(strings.TrimSpace(k), "/")
			if ck != "" {
				keyCandidates = append(keyCandidates, ck)
			}
		}
		cloudAttempted := false
		cloudAllDeleted := true
		for _, k := range keyCandidates {
			if rec.ObjectKey == "" {
				rec.ObjectKey = k
			}
			if handledKeys[k] {
				cloudAttempted = true
				continue
			}
			if cnt, cErr := s.store.CountJdVisualAssetObjectRefs(k, it.FileURL); cErr == nil && cnt == 0 {
				handledKeys[k] = true
				attempted, okDel := s.deleteJdObjectTracked(ctx, k)
				if attempted {
					cloudAttempted = true
					if !okDel {
						cloudAllDeleted = false
					}
				}
			}
		}
		rec.CloudDeleted = cloudAttempted && cloudAllDeleted
		rec.PurgeConfirmed = rec.LocalDeleted && localAllCleared && (!cloudAttempted || cloudAllDeleted)
		deletedMedia = append(deletedMedia, rec)
	}

	if safeGroup := sanitizeVisualGroupDirName(gid); safeGroup != "" {
		cleanupEmptyEnvGroupDir(baseRoot, filepath.Join(baseRoot, model.JdVisualAssetKindEnvSheet, safeGroup))
	}
	return deletedMedia, deleted
}

func resolveEnvItemSceneGroupID(it model.JdVisualAssetItem) string {
	if sg := strings.TrimSpace(it.SceneGroupID); sg != "" {
		return sg
	}
	var m map[string]any
	if strings.TrimSpace(it.MetaJSON) != "" && json.Unmarshal([]byte(it.MetaJSON), &m) == nil {
		if sg, ok := m["scene_group_id"].(string); ok && strings.TrimSpace(sg) != "" {
			return strings.TrimSpace(sg)
		}
	}
	sg := strings.TrimPrefix(strings.TrimSpace(it.AssetUID), "env:")
	if idx := strings.LastIndex(strings.ToUpper(sg), "_V"); idx > 0 {
		sg = sg[:idx]
	}
	return strings.TrimSpace(sg)
}

// PATCH /api/jd/graphic/visual-assets/{id}/tags
func (s *Server) handleUpdateJdVisualAssetTags(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的资产 ID")
		return
	}
	var rawMap map[string]any
	if err := decodeJSON(r, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	strField := func(k string) string {
		if v, ok := rawMap[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprintf("%v", v))
		}
		return ""
	}
	_, hasNote := rawMap["adjustNote"]
	patch := store.JdVisualAssetTagPatch{
		PosePool:           strField("posePool"),
		PoseCategory:       strField("poseCategory"),
		SceneUsage:         strField("sceneUsage"),
		CarrierType:        strField("carrierType"),
		SpaceEnv:           strField("spaceEnv"),
		SeasonTag:          strField("seasonTag"),
		AssetStatus:        strField("assetStatus"),
		AdjustNote:         strField("adjustNote"),
		HasNote:            hasNote,
		Title:              strField("title"),
		CategoryDomain:     strField("categoryDomain"),
		AgeGroup:           strField("ageGroup"),
		SubjectMode:        strField("subjectMode"),
		Gender:             strField("gender"),
		SilhouetteFit:      strField("silhouetteFit"),
		CollarHoodRequired: strField("collarHoodRequired"),
		StyleCluster:       strField("styleCluster"),
		SensorPreset:       strField("sensorPreset"),
		PromptText:         strField("promptText"),
	}

	item, err := s.store.UpdateJdVisualAssetMetaTags(id, patch)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "更新视觉资产标签失败", err)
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

// PATCH /api/jd/graphic/visual-assets/scene-groups/{groupId}/tags
func (s *Server) handleUpdateJdVisualSceneGroupTags(w http.ResponseWriter, r *http.Request) {
	groupID := strings.TrimSpace(r.PathValue("groupId"))
	if groupID == "" {
		writeErr(w, http.StatusBadRequest, "无效的空镜组 ID")
		return
	}
	var rawMap map[string]any
	if err := decodeJSON(r, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	strField := func(k string) string {
		if v, ok := rawMap[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprintf("%v", v))
		}
		return ""
	}
	_, hasNote := rawMap["adjustNote"]
	patch := store.JdVisualAssetTagPatch{
		SceneUsage:  strField("sceneUsage"),
		CarrierType: strField("carrierType"),
		SpaceEnv:    strField("spaceEnv"),
		SeasonTag:   strField("seasonTag"),
		AssetStatus: strField("assetStatus"),
		AdjustNote:  strField("adjustNote"),
		HasNote:     hasNote,
	}

	updated, err := s.store.UpdateJdVisualSceneGroupMetaTags(groupID, patch)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "更新空镜组标签失败", err)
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
		"updated":      updated,
		"stats":        stats,
	})
}

// GET /api/jd/graphic/items/{id}/recipe-assets
func (s *Server) handleGetJdItemRecipeAssets(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	content, err := s.store.GetJdContent(id)
	if err != nil || content == nil || content.BizType != "graphic" {
		writeErr(w, http.StatusNotFound, "内容记录不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && content.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权查看其他供应商的配方资产")
		return
	}
	sceneGroupID, poseUIDs, panelLabels := s.extractJdContentRecipeAssets(id)

	var envAsset *model.JdVisualAssetItem
	if sceneGroupID != "" {
		if envItems, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: model.JdVisualAssetKindEnvSheet}); lErr == nil {
			for i := range envItems {
				if strings.TrimSpace(envItems[i].SceneGroupID) == sceneGroupID {
					it := envItems[i]
					envAsset = &it
					break
				}
			}
		}
	}

	panels := make([]map[string]any, 0, len(poseUIDs))
	for idx, pu := range poseUIDs {
		var pa *model.JdVisualAssetItem
		if pu != "" {
			pa = s.lookupVisualAssetByAnyUID("pose", pu)
		}
		lbl := ""
		if idx < len(panelLabels) {
			lbl = panelLabels[idx]
		}
		panels = append(panels, map[string]any{
			"panelIndex": idx + 1,
			"shotLabel":  lbl,
			"poseUid":    pu,
			"poseAsset":  pa,
		})
	}

	writeOK(w, map[string]any{
		"contentId":    id,
		"sceneGroupId": sceneGroupID,
		"envAsset":     envAsset,
		"panels":       panels,
	})
}

// GET /api/jd/graphic/audit-stats
func (s *Server) handleGetJdAuditStats(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	var scopeOrg int64
	if isSupplier {
		scopeOrg = orgID
		if scopeOrg <= 0 {
			scopeOrg = -1
		}
	}
	stats, err := s.store.GetJdAuditQualityStats("graphic", scopeOrg)
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "查询图文审核统计失败", err)
		return
	}
	writeOK(w, stats)
}

// GET /api/jd/graphic/audit-feedback
func (s *Server) handleListJdAuditFeedback(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	var scopeOrg int64
	if isSupplier {
		scopeOrg = orgID
		if scopeOrg <= 0 {
			scopeOrg = -1
		}
	}
	q := r.URL.Query()
	limit := 50
	if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
		if n, err := strconv.Atoi(rawLim); err == nil && n > 0 {
			limit = n
		}
	}
	onlyDeleted := false
	switch strings.ToLower(strings.TrimSpace(q.Get("onlyDeleted"))) {
	case "1", "true", "yes":
		onlyDeleted = true
	}
	items, err := s.store.QueryJdAuditFeedback(store.JdAuditFeedbackQuery{
		ActionType:  strings.TrimSpace(q.Get("actionType")),
		OnlyDeleted: onlyDeleted,
		SkuID:       strings.TrimSpace(q.Get("skuId")),
		Keyword:     strings.TrimSpace(q.Get("keyword")),
		OrgID:       scopeOrg,
		Limit:       limit,
	})
	if err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "查询审核与删图反馈日志失败", err)
		return
	}
	writeOK(w, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) applySinglePanelDeleteDisposition(
	ctx context.Context,
	content *model.JdContentItem,
	deletedPanelIndex int,
	poseUID string,
	disposition string,
	adjustNote string,
	auditorName string,
	removedPanelMedia []model.JdAuditDeletedMedia,
) ([]string, []model.JdAuditDeletedMedia, error) {
	if s == nil || s.store == nil || content == nil {
		return nil, removedPanelMedia, nil
	}
	sceneGroupID, recipePoseUIDs, _ := s.extractJdContentRecipeAssets(content.ID)
	targetPoseUID := strings.TrimSpace(poseUID)
	if targetPoseUID == "" && deletedPanelIndex >= 1 && deletedPanelIndex <= len(recipePoseUIDs) {
		targetPoseUID = strings.TrimSpace(recipePoseUIDs[deletedPanelIndex-1])
	}

	allDeleted := append([]model.JdAuditDeletedMedia(nil), removedPanelMedia...)
	disp := strings.ToLower(strings.TrimSpace(disposition))
	if disp == "" {
		disp = "keep"
	}
	var dispList []model.JdAuditAssetDisposition
	if targetPoseUID != "" {
		var assetID int64
		var assetTitle, posePool string
		purgeConfirmed := false
		if pa := s.lookupVisualAssetByAnyUID("pose", targetPoseUID); pa != nil {
			assetID = pa.ID
			assetTitle = resolveVisualAssetTitle(pa)
			posePool = strings.TrimSpace(pa.PosePool)
			switch disp {
			case "delete", "delete_asset":
				if delIt, removeFile, dErr := s.store.DeleteJdVisualAsset(pa.ID); dErr == nil && delIt != nil {
					delRec := s.deleteVisualAssetPhysicalFiles(ctx, delIt, removeFile)
					purgeConfirmed = delRec.PurgeConfirmed
					allDeleted = append(allDeleted, delRec)
					s.store.PurgeAllJdOrchestrateCaches()
				}
			case "needs_adjust":
				_, _ = s.store.UpdateJdVisualAssetMetaTags(pa.ID, store.JdVisualAssetTagPatch{
					AssetStatus: "needs_adjust",
					AdjustNote:  adjustNote,
					HasNote:     true,
				})
				s.store.PurgeAllJdOrchestrateCaches()
			}
		}
		dispList = append(dispList, model.JdAuditAssetDisposition{
			AssetID:        assetID,
			AssetUID:       targetPoseUID,
			AssetKind:      model.JdVisualAssetKindPoseSingle,
			Disposition:    disp,
			AdjustNote:     strings.TrimSpace(adjustNote),
			AssetTitle:     assetTitle,
			PosePool:       posePool,
			PurgeConfirmed: purgeConfirmed,
		})
	}

	var poseList []string
	if targetPoseUID != "" {
		poseList = []string{targetPoseUID}
	}
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:         content.ID,
		SkuPoolID:         content.SkuPoolID,
		SkuID:             content.SkuID,
		SlotIndex:         content.SlotIndex,
		ActionType:        "single_delete",
		Reasons:           []string{"单图删除淘汰"},
		CustomNote:        strings.TrimSpace(adjustNote),
		SceneGroupID:      sceneGroupID,
		AffectedPoseUIDs:  poseList,
		AssetDispositions: dispList,
		DeletedMedia:      allDeleted,
		AuditorName:       auditorName,
	})
	if len(poseList) > 0 && disp == "keep" {
		paused, err := s.store.RecordJdVisualAssetAuditOutcome(poseList, "", "single_delete", adjustNote)
		return paused, allDeleted, err
	}
	return nil, allDeleted, nil
}

func (s *Server) applyAuditOutcomeAndDispositions(
	ctx context.Context,
	content *model.JdContentItem,
	effectiveStatus string,
	qualityGrade string,
	reasons []string,
	customNote string,
	dispositions []model.JdAuditAssetDisposition,
	auditorName string,
) (autoPaused []string) {
	if s == nil || s.store == nil || content == nil || content.BizType != "graphic" {
		return nil
	}
	sceneGroupID, poseUIDs, _ := s.extractJdContentRecipeAssets(content.ID)

	if effectiveStatus == "approved" {
		outcome := "approved"
		if strings.EqualFold(strings.TrimSpace(qualityGrade), "excellent") {
			outcome = "excellent"
		}
		paused, _ := s.store.RecordJdVisualAssetAuditOutcome(poseUIDs, sceneGroupID, outcome, "")
		return paused
	}
	if effectiveStatus != "rejected" {
		return nil
	}

	var affectedPoses []string
	handledPoses := make(map[string]bool)
	handledGroup := false
	var deletedMedia []model.JdAuditDeletedMedia
	enrichedDisps := make([]model.JdAuditAssetDisposition, 0, len(dispositions))

	for _, d := range dispositions {
		kind := strings.TrimSpace(d.AssetKind)
		disp := strings.ToLower(strings.TrimSpace(d.Disposition))
		if disp == "" || disp == "keep" {
			continue
		}
		if kind == model.JdVisualAssetKindEnvSheet || strings.TrimSpace(d.SceneGroupID) != "" {
			gid := strings.TrimSpace(d.SceneGroupID)
			if gid == "" {
				gid = sceneGroupID
			}
			if gid == "" {
				continue
			}
			switch disp {
			case "delete", "delete_asset":
				delEnvMedia, _ := s.deleteSceneGroupWithFiles(ctx, gid)
				deletedMedia = append(deletedMedia, delEnvMedia...)
				allPurged := len(delEnvMedia) > 0
				for _, dm := range delEnvMedia {
					if !dm.PurgeConfirmed {
						allPurged = false
						break
					}
				}
				d.SceneGroupID = gid
				d.PurgeConfirmed = allPurged
				s.store.PurgeAllJdOrchestrateCaches()
				handledGroup = true
			case "needs_adjust":
				_, _ = s.store.UpdateJdVisualSceneGroupMetaTags(gid, store.JdVisualAssetTagPatch{
					AssetStatus: "needs_adjust",
					AdjustNote:  d.AdjustNote,
					HasNote:     true,
				})
				s.store.PurgeAllJdOrchestrateCaches()
				handledGroup = true
			case "retag":
				_, _ = s.store.UpdateJdVisualSceneGroupMetaTags(gid, store.JdVisualAssetTagPatch{
					SceneUsage: d.SceneUsage,
					SpaceEnv:   d.SpaceEnv,
					SeasonTag:  d.SeasonTag,
				})
				s.store.PurgeAllJdOrchestrateCaches()
			}
			enrichedDisps = append(enrichedDisps, d)
			continue
		}

		var target *model.JdVisualAssetItem
		if d.AssetID > 0 {
			target, _ = s.store.GetJdVisualAsset(d.AssetID)
		}
		if target == nil && strings.TrimSpace(d.AssetUID) != "" {
			target = s.lookupVisualAssetByAnyUID("pose", d.AssetUID)
		}
		uidTok := strings.TrimSpace(d.AssetUID)
		if target != nil {
			uidTok = target.AssetUID
			d.AssetTitle = resolveVisualAssetTitle(target)
			d.PosePool = strings.TrimSpace(target.PosePool)
		}
		if uidTok != "" {
			affectedPoses = append(affectedPoses, uidTok)
		}
		if target == nil {
			enrichedDisps = append(enrichedDisps, d)
			continue
		}
		switch disp {
		case "delete", "delete_asset":
			if delIt, removeFile, dErr := s.store.DeleteJdVisualAsset(target.ID); dErr == nil && delIt != nil {
				delRec := s.deleteVisualAssetPhysicalFiles(ctx, delIt, removeFile)
				d.PurgeConfirmed = delRec.PurgeConfirmed
				deletedMedia = append(deletedMedia, delRec)
				s.store.PurgeAllJdOrchestrateCaches()
				handledPoses[uidTok] = true
			}
		case "needs_adjust":
			_, _ = s.store.UpdateJdVisualAssetMetaTags(target.ID, store.JdVisualAssetTagPatch{
				AssetStatus: "needs_adjust",
				AdjustNote:  d.AdjustNote,
				HasNote:     true,
			})
			s.store.PurgeAllJdOrchestrateCaches()
			handledPoses[uidTok] = true
		}
		enrichedDisps = append(enrichedDisps, d)
	}

	if len(affectedPoses) == 0 {
		for _, pu := range poseUIDs {
			if strings.TrimSpace(pu) != "" {
				affectedPoses = append(affectedPoses, pu)
			}
		}
	}

	noteText := strings.TrimSpace(customNote)
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:         content.ID,
		SkuPoolID:         content.SkuPoolID,
		SkuID:             content.SkuID,
		SlotIndex:         content.SlotIndex,
		ActionType:        "reject",
		Reasons:           reasons,
		CustomNote:        noteText,
		SceneGroupID:      sceneGroupID,
		AffectedPoseUIDs:  affectedPoses,
		AssetDispositions: enrichedDisps,
		DeletedMedia:      deletedMedia,
		AuditorName:       auditorName,
	})

	// 未被人工当场删除/待调整的关联资产累计一次 reject，触发健康度与自动熔断判定
	var countPoses []string
	for _, pu := range affectedPoses {
		if !handledPoses[pu] {
			countPoses = append(countPoses, pu)
		}
	}
	countGroup := sceneGroupID
	if handledGroup {
		countGroup = ""
	}
	paused, _ := s.store.RecordJdVisualAssetAuditOutcome(countPoses, countGroup, "rejected", noteText)
	return paused
}

func (s *Server) buildSkuAuditFeedbackPayload(sku model.JdSkuPoolItem) map[string]any {
	if s == nil || s.store == nil {
		return nil
	}
	fbs, err := s.store.ListJdAuditFeedbackBySku(sku.ID, sku.SkuID, 20)
	if err != nil || len(fbs) == 0 {
		return nil
	}
	sgSet := make(map[string]struct{})
	puSet := make(map[string]struct{})
	reasonSet := make(map[string]struct{})
	noteSet := make(map[string]struct{})
	var rejGroups, rejPoses, reasons, notes []string

	for _, fb := range fbs {
		if fb.ActionType != "reject" && fb.ActionType != "single_delete" {
			continue
		}
		if fb.ActionType == "reject" && fb.SceneGroupID != "" {
			if _, ok := sgSet[fb.SceneGroupID]; !ok {
				sgSet[fb.SceneGroupID] = struct{}{}
				rejGroups = append(rejGroups, fb.SceneGroupID)
			}
		}
		for _, pu := range fb.AffectedPoseUIDs {
			if pu == "" {
				continue
			}
			if _, ok := puSet[pu]; !ok {
				puSet[pu] = struct{}{}
				rejPoses = append(rejPoses, pu)
			}
		}
		for _, rs := range fb.Reasons {
			rs = strings.TrimSpace(rs)
			if rs != "" {
				if _, ok := reasonSet[rs]; !ok {
					reasonSet[rs] = struct{}{}
					reasons = append(reasons, rs)
				}
			}
		}
		if n := strings.TrimSpace(fb.CustomNote); n != "" {
			if _, ok := noteSet[n]; !ok {
				noteSet[n] = struct{}{}
				notes = append(notes, n)
			}
		}
	}
	if len(rejGroups) == 0 && len(rejPoses) == 0 && len(reasons) == 0 && len(notes) == 0 {
		return nil
	}
	return map[string]any{
		"rejected_scene_groups": rejGroups,
		"rejected_pose_uids":    rejPoses,
		"reasons":               reasons,
		"notes":                 notes,
	}
}
