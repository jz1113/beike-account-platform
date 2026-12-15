package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// JdVisualAssetTagPatch 描述单个资产或整组空镜的标签与状态更新请求。
type JdVisualAssetTagPatch struct {
	PosePool           string `json:"posePool"`
	PoseCategory       string `json:"poseCategory"`
	SceneUsage         string `json:"sceneUsage"`
	CarrierType        string `json:"carrierType"`
	SpaceEnv           string `json:"spaceEnv"`
	SeasonTag          string `json:"seasonTag"`
	AssetStatus        string `json:"assetStatus"`
	AdjustNote         string `json:"adjustNote"`
	HasNote            bool   `json:"hasNote"`
	Title              string `json:"title"`
	CategoryDomain     string `json:"categoryDomain"`
	AgeGroup           string `json:"ageGroup"`
	SubjectMode        string `json:"subjectMode"`
	Gender             string `json:"gender"`
	SilhouetteFit      string `json:"silhouetteFit"`
	CollarHoodRequired string `json:"collarHoodRequired"`
	StyleCluster       string `json:"styleCluster"`
	SensorPreset       string `json:"sensorPreset"`
	PromptText         string `json:"promptText"`
}

func scanJdAuditFeedback(scanner interface{ Scan(dest ...any) error }) (model.JdAuditFeedback, error) {
	var fb model.JdAuditFeedback
	var reasonsRaw, posesRaw, dispRaw, deletedRaw string
	err := scanner.Scan(
		&fb.ID,
		&fb.ContentID,
		&fb.SkuPoolID,
		&fb.SkuID,
		&fb.SlotIndex,
		&fb.ActionType,
		&reasonsRaw,
		&fb.CustomNote,
		&fb.SceneGroupID,
		&posesRaw,
		&dispRaw,
		&deletedRaw,
		&fb.AuditorName,
		&fb.CreatedAt,
	)
	if err != nil {
		return fb, err
	}
	_ = json.Unmarshal([]byte(reasonsRaw), &fb.Reasons)
	_ = json.Unmarshal([]byte(posesRaw), &fb.AffectedPoseUIDs)
	_ = json.Unmarshal([]byte(dispRaw), &fb.AssetDispositions)
	_ = json.Unmarshal([]byte(deletedRaw), &fb.DeletedMedia)
	if fb.Reasons == nil {
		fb.Reasons = []string{}
	}
	if fb.AffectedPoseUIDs == nil {
		fb.AffectedPoseUIDs = []string{}
	}
	return fb, nil
}

const jdAuditFeedbackCols = `id, content_id, sku_pool_id, sku_id, slot_index, action_type,
	reasons_json, custom_note, scene_group_id, affected_pose_uids_json,
	asset_dispositions_json, COALESCE(deleted_media_json, '[]'), auditor_name, created_at`

// InsertJdAuditFeedback 持久化记录图文单图删除、整组驳回或资产/SKU 删图回传轨迹，供重生成定向纠偏与日志面板读取。
func (s *Store) InsertJdAuditFeedback(fb model.JdAuditFeedback) (int64, error) {
	now := time.Now().UnixMilli()
	if fb.CreatedAt <= 0 {
		fb.CreatedAt = now
	}
	if strings.TrimSpace(fb.ActionType) == "" {
		fb.ActionType = "reject"
	}
	reasonsJSON, _ := json.Marshal(fb.Reasons)
	if len(reasonsJSON) == 0 || string(reasonsJSON) == "null" {
		reasonsJSON = []byte("[]")
	}
	posesJSON, _ := json.Marshal(fb.AffectedPoseUIDs)
	if len(posesJSON) == 0 || string(posesJSON) == "null" {
		posesJSON = []byte("[]")
	}
	dispJSON, _ := json.Marshal(fb.AssetDispositions)
	if len(dispJSON) == 0 || string(dispJSON) == "null" {
		dispJSON = []byte("[]")
	}
	deletedJSON, _ := json.Marshal(fb.DeletedMedia)
	if len(deletedJSON) == 0 || string(deletedJSON) == "null" {
		deletedJSON = []byte("[]")
	}
	id, err := s.db.InsertReturningID(
		`INSERT INTO jd_audit_feedback (
			content_id, sku_pool_id, sku_id, slot_index, action_type,
			reasons_json, custom_note, scene_group_id, affected_pose_uids_json,
			asset_dispositions_json, deleted_media_json, auditor_name, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		fb.ContentID,
		fb.SkuPoolID,
		strings.TrimSpace(fb.SkuID),
		fb.SlotIndex,
		strings.TrimSpace(fb.ActionType),
		string(reasonsJSON),
		strings.TrimSpace(fb.CustomNote),
		strings.TrimSpace(fb.SceneGroupID),
		string(posesJSON),
		string(dispJSON),
		string(deletedJSON),
		strings.TrimSpace(fb.AuditorName),
		fb.CreatedAt,
	)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ListJdAuditFeedbackBySku 按 skuPoolID 或 skuID 拉取最近 N 条驳回与删图反馈记录。
func (s *Store) ListJdAuditFeedbackBySku(skuPoolID int64, skuID string, limit int) ([]model.JdAuditFeedback, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	cleanSku := strings.TrimSpace(skuID)
	if skuPoolID <= 0 && cleanSku == "" {
		return nil, nil
	}
	var rows *sql.Rows
	var err error
	if skuPoolID > 0 && cleanSku != "" {
		rows, err = s.db.Query(
			`SELECT `+jdAuditFeedbackCols+`
			 FROM jd_audit_feedback
			 WHERE sku_pool_id = ? OR sku_id = ?
			 ORDER BY created_at DESC, id DESC LIMIT ?`,
			skuPoolID, cleanSku, limit,
		)
	} else if skuPoolID > 0 {
		rows, err = s.db.Query(
			`SELECT `+jdAuditFeedbackCols+`
			 FROM jd_audit_feedback
			 WHERE sku_pool_id = ?
			 ORDER BY created_at DESC, id DESC LIMIT ?`,
			skuPoolID, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT `+jdAuditFeedbackCols+`
			 FROM jd_audit_feedback
			 WHERE sku_id = ?
			 ORDER BY created_at DESC, id DESC LIMIT ?`,
			cleanSku, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdAuditFeedback, 0)
	for rows.Next() {
		fb, sErr := scanJdAuditFeedback(rows)
		if sErr == nil {
			out = append(out, fb)
		}
	}
	return out, nil
}

// ListRecentJdAuditFeedback 拉取全局最近审核反馈记录（供审核页与数据看板追溯）。
func (s *Store) ListRecentJdAuditFeedback(limit int) ([]model.JdAuditFeedback, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(
		`SELECT `+jdAuditFeedbackCols+`
		 FROM jd_audit_feedback
		 ORDER BY created_at DESC, id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdAuditFeedback, 0)
	for rows.Next() {
		fb, sErr := scanJdAuditFeedback(rows)
		if sErr == nil {
			out = append(out, fb)
		}
	}
	return out, nil
}

// JdAuditFeedbackQuery 描述审核与删图反馈日志查询条件。
type JdAuditFeedbackQuery struct {
	ActionType  string
	OnlyDeleted bool
	SkuID       string
	Keyword     string
	OrgID       int64
	Limit       int
}

func jdAuditFeedbackOrgFilter(orgID int64) (string, []any) {
	if orgID == 0 {
		return "", nil
	}
	cond := `(
		EXISTS (SELECT 1 FROM jd_contents c WHERE c.id = jd_audit_feedback.content_id AND c.org_id = ?)
		OR (
			NOT EXISTS (SELECT 1 FROM jd_contents c WHERE c.id = jd_audit_feedback.content_id)
			AND jd_audit_feedback.sku_pool_id > 0
			AND EXISTS (SELECT 1 FROM jd_sku_pool p WHERE p.id = jd_audit_feedback.sku_pool_id AND p.org_id = ?)
		)
	)`
	return cond, []any{orgID, orgID}
}

// QueryJdAuditFeedback 按操作类型、是否含删图、SKU 与关键词筛选审核及删图回传日志。
func (s *Store) QueryJdAuditFeedback(q JdAuditFeedbackQuery) ([]model.JdAuditFeedback, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	conds := []string{"1=1"}
	args := make([]any, 0, 12)
	if orgCond, orgArgs := jdAuditFeedbackOrgFilter(q.OrgID); orgCond != "" {
		conds = append(conds, orgCond)
		args = append(args, orgArgs...)
	}
	if at := strings.TrimSpace(q.ActionType); at != "" && !strings.EqualFold(at, "ALL") {
		conds = append(conds, "action_type = ?")
		args = append(args, at)
	}
	if q.OnlyDeleted {
		conds = append(conds, "(action_type IN ('single_delete', 'content_delete', 'asset_delete', 'sku_image_delete') OR (COALESCE(deleted_media_json, '[]') <> '[]' AND COALESCE(deleted_media_json, '[]') <> ''))")
	}
	if sid := strings.TrimSpace(q.SkuID); sid != "" {
		conds = append(conds, "sku_id = ?")
		args = append(args, sid)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		likeKw := "%" + kw + "%"
		conds = append(conds, `(sku_id LIKE ? OR custom_note LIKE ? OR reasons_json LIKE ? OR scene_group_id LIKE ? OR affected_pose_uids_json LIKE ? OR COALESCE(deleted_media_json, '[]') LIKE ? OR auditor_name LIKE ?)`)
		args = append(args, likeKw, likeKw, likeKw, likeKw, likeKw, likeKw, likeKw)
	}
	args = append(args, limit)
	rows, err := s.db.Query(
		`SELECT `+jdAuditFeedbackCols+`
		 FROM jd_audit_feedback
		 WHERE `+strings.Join(conds, " AND ")+`
		 ORDER BY created_at DESC, id DESC LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdAuditFeedback, 0)
	for rows.Next() {
		fb, sErr := scanJdAuditFeedback(rows)
		if sErr == nil {
			out = append(out, fb)
		}
	}
	return out, nil
}

// GetDeletedVisualAssetTombstones 汇总已被人工明确永删的动作线稿 UID 与空镜组 ID（防目录增量同步复活）。
func (s *Store) GetDeletedVisualAssetTombstones() (uidSet map[string]bool, groupSet map[string]bool, err error) {
	uidSet = make(map[string]bool)
	groupSet = make(map[string]bool)
	rows, qErr := s.db.Query(`SELECT scene_group_id, asset_dispositions_json, COALESCE(deleted_media_json, '[]') FROM jd_audit_feedback`)
	if qErr != nil {
		return uidSet, groupSet, qErr
	}
	defer rows.Close()

	addUID := func(raw string) {
		u := strings.TrimSpace(raw)
		if u == "" {
			return
		}
		uidSet[u] = true
		bare := strings.TrimPrefix(u, "pose:")
		bare = strings.TrimPrefix(bare, "env:")
		if bare != "" {
			uidSet[bare] = true
			uidSet["pose:"+bare] = true
			uidSet["env:"+bare] = true
		}
	}

	for rows.Next() {
		var fbSceneGroupID, dispRaw, delRaw string
		if rows.Scan(&fbSceneGroupID, &dispRaw, &delRaw) != nil {
			continue
		}
		var disps []model.JdAuditAssetDisposition
		if json.Unmarshal([]byte(dispRaw), &disps) == nil {
			for _, d := range disps {
				disp := strings.ToLower(strings.TrimSpace(d.Disposition))
				if disp != "delete" && disp != "delete_asset" {
					continue
				}
				if strings.TrimSpace(d.SceneGroupID) != "" {
					groupSet[strings.TrimSpace(d.SceneGroupID)] = true
				}
				if strings.TrimSpace(d.AssetUID) != "" {
					addUID(d.AssetUID)
				}
			}
		}
		var dels []model.JdAuditDeletedMedia
		if json.Unmarshal([]byte(delRaw), &dels) == nil {
			hasSceneGroupScope := false
			for _, dm := range dels {
				switch strings.TrimSpace(dm.Scope) {
				case "visual_asset":
					addUID(dm.AssetUID)
				case "scene_group":
					hasSceneGroupScope = true
					if u := strings.TrimSpace(dm.AssetUID); u != "" {
						addUID(u)
						if !strings.HasPrefix(u, "env:") && !strings.HasPrefix(u, "pose:") {
							groupSet[u] = true
						} else {
							bare := strings.TrimPrefix(u, "env:")
							if idx := strings.LastIndex(strings.ToUpper(bare), "_V"); idx > 0 {
								groupSet[bare[:idx]] = true
							}
						}
					}
				}
			}
			if hasSceneGroupScope && strings.TrimSpace(fbSceneGroupID) != "" {
				groupSet[strings.TrimSpace(fbSceneGroupID)] = true
			}
		}
	}
	return uidSet, groupSet, nil
}

// GetJdAuditQualityStats 聚合统计京东图文全库通过率、优质率、待调整资产数量及最近驳回意见。
func (s *Store) GetJdAuditQualityStats(bizType string, orgID int64) (model.JdAuditQualityStats, error) {
	stats := model.JdAuditQualityStats{}
	cleanBiz := NormalizeJdSkuBizType(bizType)

	var query string
	var args []any
	if orgID != 0 {
		query = `SELECT id, COALESCE(audit_status, 'pending'), COALESCE(quality_grade, '') FROM jd_contents WHERE biz_type = ? AND org_id = ?`
		args = []any{cleanBiz, orgID}
	} else {
		query = `SELECT id, COALESCE(audit_status, 'pending'), COALESCE(quality_grade, '') FROM jd_contents WHERE biz_type = ?`
		args = []any{cleanBiz}
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return stats, err
	}
	defer rows.Close()

	fbRejectContentIDs := make(map[int64]bool)
	fbRejectNoContent := 0
	if cleanBiz == "graphic" && orgID == 0 {
		fbRows, fbErr := s.db.Query(`SELECT content_id FROM jd_audit_feedback WHERE action_type = 'reject'`)
		if fbErr == nil {
			for fbRows.Next() {
				var cid int64
				if fbRows.Scan(&cid) == nil {
					if cid > 0 {
						fbRejectContentIDs[cid] = true
					} else {
						fbRejectNoContent++
					}
				}
			}
			_ = fbRows.Close()
		}
	}

	legacyRejectedCount := 0
	for rows.Next() {
		var contentID int64
		var status, grade string
		if rows.Scan(&contentID, &status, &grade) != nil {
			continue
		}
		st := strings.ToLower(strings.TrimSpace(status))
		gr := strings.ToLower(strings.TrimSpace(grade))
		switch st {
		case "approved":
			stats.ApprovedCount++
			if gr == "excellent" {
				stats.ExcellentCount++
			}
		case "rejected":
			if orgID != 0 || !fbRejectContentIDs[contentID] {
				legacyRejectedCount++
			}
		default:
			stats.PendingCount++
		}
	}
	if orgID != 0 {
		stats.RejectedCount = legacyRejectedCount
	} else {
		stats.RejectedCount = len(fbRejectContentIDs) + fbRejectNoContent + legacyRejectedCount
	}
	stats.TotalAudited = stats.ApprovedCount + stats.RejectedCount
	if stats.TotalAudited > 0 {
		stats.PassRate = math.Round(float64(stats.ApprovedCount)*1000.0/float64(stats.TotalAudited)) / 10.0
		stats.ExcellentRate = math.Round(float64(stats.ExcellentCount)*1000.0/float64(stats.TotalAudited)) / 10.0
	}
	if vaStats, vErr := s.GetJdVisualAssetStats(); vErr == nil {
		stats.NeedsAdjustCount = vaStats.NeedsAdjustCount
	}
	delCond := `(action_type IN ('single_delete', 'content_delete', 'asset_delete', 'sku_image_delete') OR (COALESCE(deleted_media_json, '[]') <> '[]' AND COALESCE(deleted_media_json, '[]') <> ''))`
	var delArgs []any
	if orgCond, orgArgs := jdAuditFeedbackOrgFilter(orgID); orgCond != "" {
		delCond += " AND " + orgCond
		delArgs = append(delArgs, orgArgs...)
	}
	var deletedEvtCnt int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_audit_feedback WHERE `+delCond, delArgs...).Scan(&deletedEvtCnt)
	stats.DeletedEventCount = deletedEvtCnt
	if orgID != 0 {
		if recent, rErr := s.QueryJdAuditFeedback(JdAuditFeedbackQuery{OrgID: orgID, Limit: 20}); rErr == nil {
			stats.RecentFeedbacks = recent
		}
	} else if recent, rErr := s.ListRecentJdAuditFeedback(20); rErr == nil {
		stats.RecentFeedbacks = recent
	}
	return stats, nil
}

func applyVisualMetaTagPatch(meta map[string]any, patch JdVisualAssetTagPatch) (needEnableToggle bool, targetEnabled bool) {
	if meta == nil {
		meta = make(map[string]any)
	}
	if pc := strings.ToLower(strings.TrimSpace(patch.PoseCategory)); pc != "" {
		meta["pose_category"] = pc
		applyPoseCategoryMetaSync(meta, pc)
	}
	if pp := strings.ToUpper(strings.TrimSpace(patch.PosePool)); pp != "" {
		meta["pose_pool"] = pp
	}
	if ct := strings.ToLower(strings.TrimSpace(patch.CarrierType)); ct != "" {
		meta["carrier_type"] = ct
		applyCarrierTypeMetaSync(meta, ct)
	}
	if su := strings.ToLower(strings.TrimSpace(patch.SceneUsage)); su != "" {
		meta["scene_usage"] = su
	}
	if se := strings.ToLower(strings.TrimSpace(patch.SpaceEnv)); se != "" {
		meta["space_env"] = se
		meta["is_indoor"] = se == "indoor"
		if se == "indoor" {
			meta["season_tag"] = "all_season"
		}
	}
	if st := strings.ToLower(strings.TrimSpace(patch.SeasonTag)); st != "" {
		if curSpace, _ := meta["space_env"].(string); strings.EqualFold(curSpace, "indoor") {
			meta["season_tag"] = "all_season"
		} else {
			meta["season_tag"] = st
		}
	}
	if as := strings.ToLower(strings.TrimSpace(patch.AssetStatus)); as == "active" || as == "needs_adjust" {
		meta["asset_status"] = as
		needEnableToggle = true
		targetEnabled = as == "active"
	}
	if patch.HasNote || strings.TrimSpace(patch.AdjustNote) != "" {
		meta["adjust_note"] = strings.TrimSpace(patch.AdjustNote)
	}
	if t := strings.TrimSpace(patch.Title); t != "" {
		meta["title"] = t
	}
	rt, _ := meta["routing_tags"].(map[string]any)
	syncRoutingTag := func(key, val string) {
		val = strings.ToLower(strings.TrimSpace(val))
		if val == "" {
			return
		}
		meta[key] = val
		if rt != nil {
			rt[key] = val
		}
	}
	syncRoutingTag("category_domain", patch.CategoryDomain)
	syncRoutingTag("age_group", patch.AgeGroup)
	syncRoutingTag("subject_mode", patch.SubjectMode)
	syncRoutingTag("gender", patch.Gender)
	syncRoutingTag("silhouette_fit", patch.SilhouetteFit)
	syncRoutingTag("collar_hood_required", patch.CollarHoodRequired)
	syncRoutingTag("style_cluster", patch.StyleCluster)
	syncRoutingTag("sensor_preset", patch.SensorPreset)
	if rt != nil {
		meta["routing_tags"] = rt
	}
	return needEnableToggle, targetEnabled
}

func applyPoseCategoryMetaSync(meta map[string]any, poseCategory string) {
	curPool, _ := meta["pose_pool"].(string)
	curPool = strings.ToUpper(strings.TrimSpace(curPool))
	curZone, _ := meta["body_zone"].(string)
	curScale, _ := meta["shot_scale"].(string)
	curSlot, _ := meta["slot"].(string)
	curPlace, _ := meta["placement"].(string)

	switch poseCategory {
	case "human_full":
		meta["pose_pool"] = "WEAR_FULL"
		meta["requires_seating"] = false
		meta["product_mode"] = "wearable"
		if curZone == "" || curZone == "footwear" || curZone == "object" {
			meta["body_zone"] = "full_body"
		}
		if curScale == "" || curScale == "SEATED_FULL" || curScale == "LOW_ANGLE_SHOE" {
			meta["shot_scale"] = "FULL_BODY"
		}
		if curSlot == "DYNAMIC_SEATED" || curSlot == "HALF_BODY" {
			meta["slot"] = "FULL_BODY"
		}
		if curPlace == "wear_seat" || curPlace == "flatlay" || curPlace == "floor_stand" {
			meta["placement"] = "wear_stand"
		}
	case "human_seated":
		meta["pose_pool"] = "WEAR_FULL"
		meta["requires_seating"] = true
		meta["product_mode"] = "wearable"
		meta["slot"] = "DYNAMIC_SEATED"
		meta["shot_scale"] = "SEATED_FULL"
		meta["placement"] = "wear_seat"
	case "human_upper":
		meta["pose_pool"] = "WEAR_UPPER"
		meta["requires_seating"] = false
		meta["product_mode"] = "wearable"
		meta["slot"] = "HALF_BODY"
		if curZone == "" || curZone == "footwear" || curZone == "object" {
			meta["body_zone"] = "upper_body"
		}
		if curScale == "" || curScale == "FULL_BODY" || curScale == "SEATED_FULL" || curScale == "LOW_ANGLE_SHOE" || curScale == "MACRO_DETAIL" {
			meta["shot_scale"] = "CHEST_HALF"
		}
		if curPlace == "wear_seat" || curPlace == "flatlay" || curPlace == "floor_stand" {
			meta["placement"] = "wear_stand"
		}
	case "detail_closeup":
		meta["pose_pool"] = "WEAR_UPPER"
		meta["requires_seating"] = false
		meta["product_mode"] = "wearable"
		meta["slot"] = "HALF_BODY"
		meta["body_zone"] = "upper_body"
		meta["shot_scale"] = "MACRO_DETAIL"
		meta["pose_family"] = "touch_garment"
		meta["placement"] = "wear_stand"
	case "footwear_legs":
		meta["pose_pool"] = "WEAR_FOOT"
		meta["requires_seating"] = false
		meta["product_mode"] = "wearable"
		meta["body_zone"] = "footwear"
		meta["shot_scale"] = "LOW_ANGLE_SHOE"
		if curPlace == "wear_seat" || curPlace == "flatlay" || curPlace == "floor_stand" {
			meta["placement"] = "wear_stand"
		}
	case "still_layout", "handheld_closeup", "floor_layout":
		meta["requires_seating"] = false
		meta["product_mode"] = "object"
		meta["body_zone"] = "object"
		if curPool != "STILL_PAIR" && curPool != "STILL_ITEM" {
			meta["pose_pool"] = "STILL_ITEM"
		}
		if poseCategory == "floor_layout" {
			meta["placement"] = "floor_stand"
		} else {
			meta["placement"] = "flatlay"
		}
	}
}

func applyCarrierTypeMetaSync(meta map[string]any, carrierType string) {
	switch carrierType {
	case "human_space":
		meta["scene_usage"] = "human"
		meta["product_mode"] = "wearable"
		if curPlace, _ := meta["placement"].(string); curPlace == "flatlay" || curPlace == "floor_stand" {
			meta["placement"] = ""
		}
	case "tabletop", "handheld_bg":
		meta["scene_usage"] = "still"
		meta["product_mode"] = "object"
		meta["placement"] = "flatlay"
	case "floor_surface":
		meta["scene_usage"] = "still"
		meta["product_mode"] = "object"
		meta["placement"] = "floor_stand"
	}
}

func buildPatchedVisualAssetRowFields(it model.JdVisualAssetItem, patch JdVisualAssetTagPatch) (slot string, productMode string, enabledInt int, metaJSON string, err error) {
	meta := unmarshalVisualMeta(it.MetaJSON)
	if meta == nil {
		meta = make(map[string]any)
	}
	needEnableToggle, targetEnabled := applyVisualMetaTagPatch(meta, patch)
	newEnabled := it.Enabled
	if needEnableToggle {
		newEnabled = targetEnabled
	}
	if newEnabled {
		enabledInt = 1
	}
	slot = it.Slot
	if s := jsonMapString(meta, "slot"); s != "" {
		slot = s
	}
	productMode = it.ProductMode
	if pm := jsonMapString(meta, "product_mode"); pm != "" {
		productMode = strings.ToLower(pm)
	}
	mb, mErr := json.Marshal(meta)
	if mErr != nil {
		return "", "", 0, "", mErr
	}
	return slot, productMode, enabledInt, string(mb), nil
}

// UpdateJdVisualAssetMetaTags 更新单条视觉资产（动作池 / 分类 / 3 维标签 / 待调整状态）并刷新系统快照。
func (s *Store) UpdateJdVisualAssetMetaTags(id int64, patch JdVisualAssetTagPatch) (*model.JdVisualAssetItem, error) {
	cur, err := s.GetJdVisualAsset(id)
	if err != nil || cur == nil {
		return nil, err
	}
	newSlot, newProdMode, enInt, metaStr, err := buildPatchedVisualAssetRowFields(*cur, patch)
	if err != nil {
		return nil, err
	}
	newGender := cur.Gender
	if g := strings.ToLower(strings.TrimSpace(patch.Gender)); g != "" {
		newGender = g
	}
	newPromptText := cur.PromptText
	if pt := strings.TrimSpace(patch.PromptText); pt != "" {
		newPromptText = pt
	}
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE jd_visual_assets SET slot = ?, product_mode = ?, gender = ?, prompt_text = ?, meta_json = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		newSlot, newProdMode, newGender, newPromptText, metaStr, enInt, now, id,
	); err != nil {
		return nil, err
	}
	if _, err := s.RefreshJdVisualAssetsSnapshot(); err != nil {
		return nil, err
	}
	return s.GetJdVisualAsset(id)
}

// UpdateJdVisualSceneGroupMetaTags 整组更新同 scene_group_id 空镜视角的三维标签与待调整状态，并刷新系统快照。
func (s *Store) UpdateJdVisualSceneGroupMetaTags(sceneGroupID string, patch JdVisualAssetTagPatch) (int64, error) {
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
	var targets []model.JdVisualAssetItem
	for rows.Next() {
		it, sErr := scanJdVisualAsset(rows)
		if sErr != nil {
			_ = rows.Close()
			return 0, sErr
		}
		if resolveEnvItemSceneGroupID(it) == gid {
			targets = append(targets, it)
		}
	}
	_ = rows.Close()
	if len(targets) == 0 {
		return 0, nil
	}

	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var updated int64
	for _, it := range targets {
		newSlot, newProdMode, enInt, metaStr, mErr := buildPatchedVisualAssetRowFields(it, patch)
		if mErr != nil {
			return 0, mErr
		}
		res, uErr := tx.Exec(
			`UPDATE jd_visual_assets SET slot = ?, product_mode = ?, meta_json = ?, enabled = ?, updated_at = ? WHERE id = ?`,
			newSlot, newProdMode, metaStr, enInt, now, it.ID,
		)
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

// RecordJdVisualAssetAuditOutcome 根据人工审核通过/优质/驳回/单图删除结果回写资产健康度计数；
// 当累计负反馈 (reject_count + single_delete_count) >= 3 且通过率 < 30% 时自动熔断转入 needs_adjust 并停用。
func (s *Store) RecordJdVisualAssetAuditOutcome(
	poseUIDs []string,
	sceneGroupID string,
	outcome string, // approved | excellent | rejected | single_delete
	note string,
) (autoPausedUIDs []string, err error) {
	cleanOutcome := strings.ToLower(strings.TrimSpace(outcome))
	if cleanOutcome == "" {
		return nil, nil
	}
	seenUID := make(map[string]struct{})
	var targets []model.JdVisualAssetItem

	for _, rawUID := range poseUIDs {
		uid := strings.TrimSpace(rawUID)
		if uid == "" {
			continue
		}
		if _, ok := seenUID[uid]; ok {
			continue
		}
		seenUID[uid] = struct{}{}
		it, gErr := s.GetJdVisualAssetByUID(uid)
		if gErr == nil && it != nil {
			targets = append(targets, *it)
		} else if !strings.HasPrefix(uid, "pose:") && !strings.HasPrefix(uid, "recipe:") {
			if it2, gErr2 := s.GetJdVisualAssetByUID("pose:" + uid); gErr2 == nil && it2 != nil {
				targets = append(targets, *it2)
			} else if it3, gErr3 := s.GetJdVisualAssetByUID("recipe:" + uid); gErr3 == nil && it3 != nil {
				targets = append(targets, *it3)
			}
		}
	}

	gid := strings.TrimSpace(sceneGroupID)
	if gid != "" && cleanOutcome != "single_delete" {
		rows, qErr := s.db.Query(`SELECT `+jdVisualAssetCols+` FROM jd_visual_assets WHERE asset_kind = ?`, model.JdVisualAssetKindEnvSheet)
		if qErr == nil {
			for rows.Next() {
				it, sErr := scanJdVisualAsset(rows)
				if sErr == nil && resolveEnvItemSceneGroupID(it) == gid {
					targets = append(targets, it)
				}
			}
			_ = rows.Close()
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}

	now := time.Now().Unix()
	snapshotDirty := false
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	for _, it := range targets {
		meta := unmarshalVisualMeta(it.MetaJSON)
		if meta == nil {
			meta = make(map[string]any)
		}
		passCnt := int(jsonMapFloat(meta, "pass_count"))
		excCnt := int(jsonMapFloat(meta, "excellent_count"))
		rejCnt := int(jsonMapFloat(meta, "reject_count"))
		delCnt := int(jsonMapFloat(meta, "single_delete_count"))

		switch cleanOutcome {
		case "excellent":
			passCnt++
			excCnt++
		case "approved":
			passCnt++
		case "rejected":
			rejCnt++
		case "single_delete":
			delCnt++
		}

		meta["pass_count"] = passCnt
		meta["excellent_count"] = excCnt
		meta["reject_count"] = rejCnt
		meta["single_delete_count"] = delCnt
		if it.AssetKind == model.JdVisualAssetKindSceneRecipe {
			qaMap, _ := meta["qa_stats"].(map[string]any)
			if qaMap == nil {
				qaMap = make(map[string]any)
			}
			qaMap["human_approved"] = passCnt
			qaMap["human_excellent"] = excCnt
			qaMap["human_rejected"] = rejCnt + delCnt
			recomputeSceneRecipeQAStats(qaMap)
			meta["qa_stats"] = qaMap
		}
		snapshotDirty = true

		newEnabled := it.Enabled
		negCnt := rejCnt + delCnt
		totalObs := passCnt + negCnt
		if (cleanOutcome == "rejected" || cleanOutcome == "single_delete") && negCnt >= 3 && totalObs > 0 {
			passRatio := float64(passCnt) / float64(totalObs)
			if passRatio < 0.30 && !strings.EqualFold(jsonMapString(meta, "asset_status"), "needs_adjust") {
				meta["asset_status"] = "needs_adjust"
				if strings.TrimSpace(note) != "" {
					meta["adjust_note"] = "自动熔断（负反馈过多）：" + strings.TrimSpace(note)
				} else if jsonMapString(meta, "adjust_note") == "" {
					meta["adjust_note"] = "累计驳回/删图达 3 次且通过率低于 30%，系统已自动隔离"
				}
				newEnabled = false
				snapshotDirty = true
				autoPausedUIDs = append(autoPausedUIDs, it.AssetUID)
			}
		}

		enInt := 0
		if newEnabled {
			enInt = 1
		}
		mb, mErr := json.Marshal(meta)
		if mErr != nil {
			return autoPausedUIDs, mErr
		}
		if _, uErr := tx.Exec(
			`UPDATE jd_visual_assets SET meta_json = ?, enabled = ?, updated_at = ? WHERE id = ?`,
			string(mb), enInt, now, it.ID,
		); uErr != nil && !errors.Is(uErr, sql.ErrNoRows) {
			return autoPausedUIDs, uErr
		}
	}
	if err := tx.Commit(); err != nil {
		return autoPausedUIDs, err
	}
	s.InvalidateJdVisualAssetStatsCache()
	if snapshotDirty {
		_, _ = s.RefreshJdVisualAssetsSnapshot()
	}
	return autoPausedUIDs, nil
}

// recomputeSceneRecipeQAStats 按贝叶斯平滑计算摄影剧本过审率与有效路由权重。
func recomputeSceneRecipeQAStats(qaMap map[string]any) (passRate float64, totalObs int) {
	qaPass := int(jsonMapFloat(qaMap, "qa_pass_count"))
	qaWarn := int(jsonMapFloat(qaMap, "qa_warn_count"))
	qaFail := int(jsonMapFloat(qaMap, "qa_fail_count"))
	humanApp := int(jsonMapFloat(qaMap, "human_approved"))
	humanExc := int(jsonMapFloat(qaMap, "human_excellent"))
	humanRej := int(jsonMapFloat(qaMap, "human_rejected"))

	totalObs = qaPass + qaWarn + qaFail + humanApp + humanRej
	num := float64(qaPass) + float64(qaWarn)*0.55 + float64(humanApp)*1.5 + float64(humanExc)*0.5 + 2.0
	den := float64(qaPass+qaWarn+qaFail) + float64(humanApp+humanRej)*1.5 + 2.5
	passRate = num / den
	if passRate < 0.05 {
		passRate = 0.05
	}
	if passRate > 0.99 {
		passRate = 0.99
	}
	passRate = math.Round(passRate*1000) / 1000
	weight := math.Round((0.4+passRate*1.2)*1000) / 1000
	qaMap["qa_pass_rate"] = passRate
	qaMap["effective_weight"] = weight
	return passRate, totalObs
}

// RecordJdSceneRecipeQAOutcome 回写 glm-5.3-flash 甲方 7 项终检结果到指定摄影剧本；
// 当累计观测 >= 5 且平滑过审率 < 0.40，或连续 QA 失败 >= 3 次时自动熔断停用并刷新快照。
func (s *Store) RecordJdSceneRecipeQAOutcome(recipeUID, verdict string, issues []string) (autoPaused bool, err error) {
	if s == nil || s.db == nil {
		return false, nil
	}
	uid := strings.TrimSpace(recipeUID)
	if uid == "" {
		return false, nil
	}
	it, gErr := s.GetJdVisualAssetByUID(uid)
	if gErr != nil {
		return false, gErr
	}
	if it == nil && !strings.HasPrefix(uid, "recipe:") {
		it, gErr = s.GetJdVisualAssetByUID("recipe:" + uid)
		if gErr != nil {
			return false, gErr
		}
	}
	if it == nil {
		return false, nil
	}
	meta := unmarshalVisualMeta(it.MetaJSON)
	if meta == nil {
		meta = make(map[string]any)
	}
	qaMap, _ := meta["qa_stats"].(map[string]any)
	if qaMap == nil {
		qaMap = make(map[string]any)
	}
	qaPass := int(jsonMapFloat(qaMap, "qa_pass_count"))
	qaWarn := int(jsonMapFloat(qaMap, "qa_warn_count"))
	qaFail := int(jsonMapFloat(qaMap, "qa_fail_count"))
	consecFail := int(jsonMapFloat(qaMap, "consecutive_qa_fail"))

	switch strings.ToUpper(strings.TrimSpace(verdict)) {
	case "PASS":
		qaPass++
		consecFail = 0
	case "WARN":
		qaWarn++
		consecFail = 0
	case "FAIL":
		qaFail++
		consecFail++
	default:
		return false, nil
	}
	qaMap["qa_pass_count"] = qaPass
	qaMap["qa_warn_count"] = qaWarn
	qaMap["qa_fail_count"] = qaFail
	qaMap["consecutive_qa_fail"] = consecFail
	passRate, totalObs := recomputeSceneRecipeQAStats(qaMap)
	meta["qa_stats"] = qaMap

	newEnabled := it.Enabled
	if strings.EqualFold(verdict, "FAIL") && !strings.EqualFold(jsonMapString(meta, "asset_status"), "needs_adjust") {
		if consecFail >= 3 || (totalObs >= 5 && passRate < 0.40) {
			meta["asset_status"] = "needs_adjust"
			reason := strings.Join(issues, "；")
			if reason == "" {
				reason = "自动 QA 过审率偏低"
			}
			meta["adjust_note"] = "自动熔断（甲方终检不达标）：" + reason
			newEnabled = false
			autoPaused = true
		}
	}
	enInt := 0
	if newEnabled {
		enInt = 1
	}
	mb, mErr := json.Marshal(meta)
	if mErr != nil {
		return autoPaused, mErr
	}
	if _, err = s.db.Exec(
		`UPDATE jd_visual_assets SET meta_json = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		string(mb), enInt, time.Now().Unix(), it.ID,
	); err != nil {
		return autoPaused, err
	}
	s.InvalidateJdVisualAssetStatsCache()
	_, _ = s.RefreshJdVisualAssetsSnapshot()
	return autoPaused, nil
}
