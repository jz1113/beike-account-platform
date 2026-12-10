package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func jdBizLineForType(bizType string) (string, bool) {
	switch bizType {
	case "graphic":
		return "jd_graphic", true
	case "video":
		return "jd_video", true
	default:
		return "", false
	}
}

func (s *Server) validateJdRules(bizLine string, item model.JdContentItem, mediaCount int, checkMedia bool, checkDatabank bool) string {
	rules, err := s.store.GetBizRuleConfig(bizLine)
	if err != nil {
		return "读取业务规则失败，暂无法提交"
	}
	if rules.RequireSkuId && strings.TrimSpace(item.SkuID) == "" {
		return "业务规则要求必须绑定京东商品 SKU 编号"
	}
	if hit := store.CheckForbiddenWordsWithCrossScan(rules.ForbiddenWords, rules.EnableCrossWordScan, item.Title, item.BodyText); hit != "" {
		return fmt.Sprintf("内容标题或正文命中违禁词规则：「%s」", hit)
	}
	if checkDatabank && rules.EnableDatabankDedup {
		if dup, detail := s.store.CheckBizDatabankSubmission(bizLine, item.SkuID, item.Title, item.ProductName, item.OnlineContentID, item.ProductURL); dup {
			label := "京东图文"
			if bizLine == "jd_video" {
				label = "京东视频"
			}
			return fmt.Sprintf("内容命中%s历史查重底库（「%s」），已自动拦截重复提交", label, detail)
		}
	}
	if bizLine == "jd_graphic" {
		titleLen := store.CountJdCopyWords(item.Title)
		if rules.MinTitleWords > 0 && titleLen < rules.MinTitleWords {
			return fmt.Sprintf("业务规则要求标题不少于 %d 字（当前 %d 字）", rules.MinTitleWords, titleLen)
		}
		if rules.MaxTitleWords > 0 && titleLen > rules.MaxTitleWords {
			return fmt.Sprintf("业务规则要求标题不超过 %d 字（当前 %d 字）", rules.MaxTitleWords, titleLen)
		}
		if rules.ForbidTitleSpaceBreak && store.HasChineseSpaceBreak(item.Title) {
			return "标题禁止使用空格充当断句（请使用中文标点或“｜”，或合成通顺单句）"
		}
		bodyTrimmed := strings.TrimSpace(item.BodyText)
		bodyLen := store.CountJdCopyWords(bodyTrimmed)
		if rules.MinBodyWords > 0 && bodyLen < rules.MinBodyWords {
			return fmt.Sprintf("业务规则要求种草正文不少于 %d 字（当前 %d 字）", rules.MinBodyWords, bodyLen)
		}
		if rules.MaxBodyWords > 0 && bodyLen > rules.MaxBodyWords {
			return fmt.Sprintf("业务规则要求种草正文不超过 %d 字（当前 %d 字）", rules.MaxBodyWords, bodyLen)
		}
		if rules.RequireBodyPunctuation && bodyTrimmed != "" && !store.HasChinesePunctuation(bodyTrimmed) {
			return "种草正文必须包含规范标点符号（无标点直接判低质）"
		}
		if checkMedia && rules.MinImageCount > 0 && mediaCount < rules.MinImageCount {
			return fmt.Sprintf("业务规则要求至少上传 %d 张实拍图素材", rules.MinImageCount)
		}
		if checkMedia && rules.MaxImageCount > 0 && mediaCount > rules.MaxImageCount {
			return fmt.Sprintf("业务规则要求实拍图素材不超过 %d 张（当前 %d 张）", rules.MaxImageCount, mediaCount)
		}
		if rules.MaxPostsPerSku > 0 && strings.TrimSpace(item.SkuID) != "" {
			if cnt, cErr := s.store.CountJdActivePostsBySku("graphic", item.OrgID, item.SkuID, item.ID); cErr == nil && cnt >= rules.MaxPostsPerSku {
				return fmt.Sprintf("同一京东 SKU 最多生成 %d 篇种草内容（当前已存在 %d 篇）", rules.MaxPostsPerSku, cnt)
			}
		}
	}
	if bizLine == "jd_video" {
		if rules.MinDurationSec > 0 && (checkMedia || item.DurationSec > 0) && item.DurationSec < rules.MinDurationSec {
			return fmt.Sprintf("业务规则要求短视频时长不少于 %d 秒", rules.MinDurationSec)
		}
		if rules.MaxDurationSec > 0 && item.DurationSec > rules.MaxDurationSec {
			return fmt.Sprintf("业务规则要求短视频时长不超过 %d 秒", rules.MaxDurationSec)
		}
	}
	return ""
}

func (s *Server) requireAnyJdBiz(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		claims := getClaims(r)
		if claims == nil {
			writeErr(w, http.StatusUnauthorized, "未登录")
			return
		}
		if claims.Role == "admin" || claims.HasProject("jd_graphic") || claims.HasProject("jd_video") {
			next(w, r)
			return
		}
		writeErr(w, http.StatusForbidden, "无权访问京东业务媒体代理资源")
	})
}

func (s *Server) requireJdBiz(allowedBizRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleSet := make(map[string]bool, len(allowedBizRoles))
	for _, r := range allowedBizRoles {
		roleSet[r] = true
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			bizType := strings.TrimSpace(r.PathValue("bizType"))
			expectedBizLine, ok := jdBizLineForType(bizType)
			if !ok {
				writeErr(w, http.StatusBadRequest, "不支持的京东业务类型")
				return
			}
			claims := getClaims(r)
			if claims == nil {
				writeErr(w, http.StatusUnauthorized, "未登录")
				return
			}
			if claims.Role == "admin" {
				next(w, r)
				return
			}
			if !claims.HasProject(expectedBizLine) {
				writeErr(w, http.StatusForbidden, "无权跨业务部访问其他京东业务板块数据")
				return
			}
			if len(roleSet) > 0 && !roleSet[claims.Role] {
				writeErr(w, http.StatusForbidden, "当前运营岗位无此质检或管理权限")
				return
			}
			next(w, r)
		})
	}
}

func (s *Server) requireInternalJdBiz(allowedBizRoles ...string) func(http.HandlerFunc) http.HandlerFunc {
	roleSet := make(map[string]bool, len(allowedBizRoles))
	for _, r := range allowedBizRoles {
		roleSet[r] = true
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
			bizType := strings.TrimSpace(r.PathValue("bizType"))
			expectedBizLine, ok := jdBizLineForType(bizType)
			if !ok {
				writeErr(w, http.StatusBadRequest, "不支持的京东业务类型")
				return
			}
			claims := getClaims(r)
			if claims == nil {
				writeErr(w, http.StatusUnauthorized, "未登录")
				return
			}
			if claims.Role == "admin" {
				next(w, r)
				return
			}
			if getCurrentUser(r).IsExternalSupplier() {
				writeErr(w, http.StatusForbidden, "外部供应商无权执行内部质检、排期或管理删除操作")
				return
			}
			if !claims.HasProject(expectedBizLine) {
				writeErr(w, http.StatusForbidden, "无权跨业务部访问其他京东业务板块数据")
				return
			}
			if len(roleSet) > 0 && !roleSet[claims.Role] {
				writeErr(w, http.StatusForbidden, "当前运营岗位无此质检或管理权限")
				return
			}
			next(w, r)
		})
	}
}

func (s *Server) handleJdSummary(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	sum, err := s.store.GetJdSummaryScoped(bizType, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询京东业务汇总失败")
		return
	}
	writeOK(w, sum)
}

func (s *Server) handleListJdItems(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := s.store.ListJdContentsScoped(
		bizType,
		strings.TrimSpace(q.Get("auditStatus")),
		strings.TrimSpace(q.Get("online")),
		strings.TrimSpace(q.Get("channel")),
		strings.TrimSpace(q.Get("keyword")),
		orgID,
		limit,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询京东内容列表失败")
		return
	}
	if bizType == "graphic" && len(list) > 0 {
		s.enqueueJdContentItemsPrewarm(list, 20)
	}
	writeOK(w, list)
}

func saveJdUploadedFile(dstDir string, fh *multipart.FileHeader, prefix string, idx int) (*model.JdMediaFile, error) {
	src, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()

	origName := filepath.Base(strings.TrimSpace(fh.Filename))
	ext := strings.ToLower(filepath.Ext(origName))
	if ext == "" {
		ext = ".bin"
	}
	storedName := fmt.Sprintf("%s_%d_%d%s", prefix, time.Now().UnixMilli(), idx, ext)
	fullPath := filepath.Join(dstDir, storedName)
	out, err := os.Create(fullPath)
	if err != nil {
		return nil, err
	}
	defer out.Close()

	written, err := io.Copy(out, src)
	if err != nil {
		return nil, err
	}

	mtype := fh.Header.Get("Content-Type")
	if mtype == "" || mtype == "application/octet-stream" {
		if guessed := mime.TypeByExtension(ext); guessed != "" {
			mtype = guessed
		} else {
			mtype = "application/octet-stream"
		}
	}

	return &model.JdMediaFile{
		Name:       origName,
		StoredName: storedName,
		MimeType:   mtype,
		Size:       written,
	}, nil
}

func isAllowedJdExt(bizType, ext string) bool {
	ext = strings.ToLower(ext)
	imgExts := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true}
	vidExts := map[string]bool{".mp4": true, ".mov": true, ".webm": true, ".m4v": true, ".vtt": true}
	if bizType == "graphic" {
		return imgExts[ext]
	}
	return vidExts[ext] || imgExts[ext]
}

func (s *Server) handleSaveJdItem(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	var id int64
	if rawID := r.PathValue("id"); rawID != "" {
		parsed, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || parsed <= 0 {
			writeErr(w, http.StatusBadRequest, "无效的内容 ID")
			return
		}
		id = parsed
	}

	uid, orgID, orgName, uploaderName, isSupplier := s.actorOrgScope(r)
	var prev *model.JdContentItem
	if id > 0 {
		prev, _ = s.store.GetJdContent(id)
		if isSupplier && prev != nil && prev.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权编辑其他供应商的内容稿件")
			return
		}
	}
	nextAuditStatus := "pending"
	nextPublishedOnline := false
	if id > 0 && prev != nil {
		nextAuditStatus = prev.AuditStatus
		if nextAuditStatus == "" {
			nextAuditStatus = "pending"
		}
		nextPublishedOnline = prev.PublishedOnline
		if prev.AuditStatus == "rejected" || (isSupplier && (prev.AuditStatus == "approved" || prev.PublishedOnline)) {
			nextAuditStatus = "pending"
			nextPublishedOnline = false
		}
	}

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(256 << 20); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传表单失败，请确认文件体积不超过 256MB")
			return
		}
		durationSec, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("durationSec")))
		slotIndex, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("slotIndex")))
		skuPoolID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("skuPoolId")), 10, 64)
		item := model.JdContentItem{
			ID:              id,
			BizType:         bizType,
			SkuID:           strings.TrimSpace(r.FormValue("skuId")),
			ProductName:     strings.TrimSpace(r.FormValue("productName")),
			ProductURL:      strings.TrimSpace(r.FormValue("productUrl")),
			Category:        strings.TrimSpace(r.FormValue("category")),
			Channel:         strings.TrimSpace(r.FormValue("channel")),
			Title:           strings.TrimSpace(r.FormValue("title")),
			BodyText:        r.FormValue("bodyText"),
			DurationSec:     durationSec,
			AspectRatio:     strings.TrimSpace(r.FormValue("aspectRatio")),
			SlotIndex:       slotIndex,
			DirectionTag:    strings.TrimSpace(r.FormValue("directionTag")),
			CatL1:           strings.TrimSpace(r.FormValue("catL1")),
			CatL2:           strings.TrimSpace(r.FormValue("catL2")),
			CatL3:           strings.TrimSpace(r.FormValue("catL3")),
			SkuPoolID:       skuPoolID,
			AssignDate:      strings.TrimSpace(r.FormValue("assignDate")),
			OnlineContentID: strings.TrimSpace(r.FormValue("onlineContentId")),
			UploaderID:      uid,
			UploaderName:    uploaderName,
			OrgID:           orgID,
			OrgName:         orgName,
			AuditStatus:     nextAuditStatus,
			PublishedOnline: nextPublishedOnline,
		}
		if bizType == "graphic" {
			item.BodyText = cleanJdGraphicExportBody(item.BodyText)
		}

		// 先校验附件扩展名合法性与业务规则
		fileHeaders := r.MultipartForm.File["files"]
		coverHeaders := r.MultipartForm.File["cover"]
		existingMediaCount := len(fileHeaders)
		checkDatabank := id == 0
		if id > 0 && prev != nil {
			if !isSupplier && prev.OrgID > 0 {
				item.OrgID = prev.OrgID
				item.OrgName = prev.OrgName
			}
			if r.FormValue("replaceMedia") != "1" {
				existingMediaCount += prev.MediaCount
			}
			if !strings.EqualFold(prev.SkuID, item.SkuID) || !strings.EqualFold(prev.Title, item.Title) || !strings.EqualFold(prev.OnlineContentID, item.OnlineContentID) {
				checkDatabank = true
			}
		}
		if errMsg := s.validateJdRules(bizLine, item, existingMediaCount, true, checkDatabank); errMsg != "" {
			writeErr(w, http.StatusBadRequest, errMsg)
			return
		}
		for _, fh := range fileHeaders {
			ext := strings.ToLower(filepath.Ext(fh.Filename))
			if !isAllowedJdExt(bizType, ext) {
				if bizType == "graphic" {
					writeErr(w, http.StatusBadRequest, "京东图文业务仅支持上传 JPG/PNG/WEBP/GIF 图片素材")
				} else {
					writeErr(w, http.StatusBadRequest, "京东视频业务仅支持上传 MP4/MOV/WEBM 视频或封面图片文件")
				}
				return
			}
		}
		for _, fh := range coverHeaders {
			ext := strings.ToLower(filepath.Ext(fh.Filename))
			if !isAllowedJdExt("graphic", ext) {
				writeErr(w, http.StatusBadRequest, "封面仅支持 JPG/PNG/WEBP/GIF 图片格式")
				return
			}
		}

		savedID, err := s.store.SaveJdContent(item)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}

		existing, _ := s.store.GetJdContent(savedID)
		postItem := item
		postItem.ID = savedID
		if existing != nil {
			postItem = *existing
		}
		keepExisting := r.FormValue("replaceMedia") != "1"
		var finalFiles []model.JdMediaFile
		coverURL := ""
		if existing != nil && keepExisting {
			finalFiles = append(finalFiles, existing.MediaFiles...)
			coverURL = existing.CoverURL
		}

		itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10))
		if len(fileHeaders) > 0 || len(coverHeaders) > 0 || !keepExisting {
			if !keepExisting {
				_ = os.RemoveAll(itemDir)
			}
			if err := os.MkdirAll(itemDir, 0o755); err != nil {
				writeErr(w, http.StatusInternalServerError, "创建素材存储目录失败")
				return
			}
			if len(coverHeaders) > 0 {
				cf, err := saveJdUploadedFile(itemDir, coverHeaders[0], "cover", 0)
				if err != nil {
					writeErr(w, http.StatusInternalServerError, "保存封面文件失败")
					return
				}
				localCoverURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, cf.StoredName)
				if rawBytes, rErr := os.ReadFile(filepath.Join(itemDir, cf.StoredName)); rErr == nil {
					uploadName := cf.StoredName
					if bizType == "graphic" {
						ext := strings.ToLower(filepath.Ext(cf.StoredName))
						if ext == "" {
							ext = ".jpg"
						}
						uploadName = "cover" + ext
					}
					uploadedURL, upErr := s.uploadJdPostObject(r.Context(), postItem, uploadName, cf.MimeType, rawBytes, localCoverURL)
					if upErr != nil {
						writeErr(w, http.StatusBadGateway, upErr.Error())
						return
					}
					if isHTTPURL(uploadedURL) {
						_ = os.Remove(filepath.Join(itemDir, cf.StoredName))
					}
					coverURL = uploadedURL
				} else {
					coverURL = localCoverURL
				}
			}
			for i, fh := range fileHeaders {
				mf, err := saveJdUploadedFile(itemDir, fh, "media", i+1)
				if err != nil {
					writeErr(w, http.StatusInternalServerError, "保存媒体文件失败")
					return
				}
				localFileURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, mf.StoredName)
				uploadName := mf.StoredName
				if bizType == "graphic" {
					ext := strings.ToLower(filepath.Ext(mf.StoredName))
					if ext == "" {
						ext = ".jpg"
					}
					uploadName = fmt.Sprintf("%d%s", len(finalFiles)+1, ext)
					mf.Name = uploadName
				}
				if rawBytes, rErr := os.ReadFile(filepath.Join(itemDir, mf.StoredName)); rErr == nil {
					uploadedURL, upErr := s.uploadJdPostObject(r.Context(), postItem, uploadName, mf.MimeType, rawBytes, localFileURL)
					if upErr != nil {
						writeErr(w, http.StatusBadGateway, upErr.Error())
						return
					}
					if isHTTPURL(uploadedURL) {
						_ = os.Remove(filepath.Join(itemDir, mf.StoredName))
					}
					mf.URL = uploadedURL
				} else {
					mf.URL = localFileURL
				}
				finalFiles = append(finalFiles, *mf)
			}
			if err := s.store.UpdateJdMediaFiles(savedID, coverURL, finalFiles); err != nil {
				writeErr(w, http.StatusInternalServerError, "更新媒体文件索引失败")
				return
			}
		}
		_ = s.syncJdPostCopyTxt(r.Context(), postItem, itemDir)

		updated, _ := s.store.GetJdContent(savedID)
		action := "提交内容"
		if id > 0 {
			action = "编辑内容"
		}
		s.store.RecordBizLog(bizLine, orgID, orgName, uid, uploaderName, action, item.Title, fmt.Sprintf("SKU=%s, 附件=%d", item.SkuID, len(finalFiles)))
		writeOK(w, updated)
		return
	}

	var req model.JdContentItem
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := validateJdItemMediaURLs(req.CoverURL, req.MediaFiles); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = id
	req.BizType = bizType
	req.UploaderID = uid
	req.UploaderName = uploaderName
	req.OrgID = orgID
	req.OrgName = orgName
	req.AuditStatus = nextAuditStatus
	req.PublishedOnline = nextPublishedOnline
	req.Title = strings.TrimSpace(req.Title)
	if bizType == "graphic" {
		req.BodyText = cleanJdGraphicExportBody(req.BodyText)
	}
	mediaCnt := 0
	checkDatabank := id == 0
	if id > 0 && prev != nil {
		if !isSupplier && prev.OrgID > 0 {
			req.OrgID = prev.OrgID
			req.OrgName = prev.OrgName
		}
		mediaCnt = prev.MediaCount
		if !strings.EqualFold(prev.SkuID, req.SkuID) || !strings.EqualFold(prev.Title, req.Title) || !strings.EqualFold(prev.OnlineContentID, req.OnlineContentID) {
			checkDatabank = true
		}
	}
	if errMsg := s.validateJdRules(bizLine, req, mediaCnt, true, checkDatabank); errMsg != "" {
		writeErr(w, http.StatusBadRequest, errMsg)
		return
	}
	savedID, err := s.store.SaveJdContent(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, _ := s.store.GetJdContent(savedID)
	if saved != nil {
		_ = s.syncJdPostCopyTxt(r.Context(), *saved, filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10)))
	}
	action := "提交内容"
	if id > 0 {
		action = "编辑内容"
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, uploaderName, action, req.Title, "SKU="+req.SkuID)
	writeOK(w, saved)
}

func (s *Server) handleUpdateJdItemMedia(w http.ResponseWriter, r *http.Request) {
	bizType := strings.TrimSpace(r.PathValue("bizType"))
	bizLine, _ := jdBizLineForType(bizType)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	existing, err := s.store.GetJdContent(id)
	if err != nil || existing == nil || existing.BizType != bizType {
		writeErr(w, http.StatusNotFound, "内容记录不存在")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权调整其他供应商的成品图片")
		return
	}

	var req struct {
		MediaFiles        []model.JdMediaFile `json:"mediaFiles"`
		CoverURL          string              `json:"coverUrl"`
		DeletedPanelIndex int                 `json:"deletedPanelIndex"`
		PoseUID           string              `json:"poseUid"`
		PoseDisposition   string              `json:"poseDisposition"` // keep | delete_asset | needs_adjust
		AdjustNote        string              `json:"adjustNote"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if err := validateJdItemMediaURLs(req.CoverURL, req.MediaFiles); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if disp := strings.ToLower(strings.TrimSpace(req.PoseDisposition)); disp != "" && disp != "keep" {
		claims := getClaims(r)
		if claims == nil || (claims.Role != "admin" && (isSupplier || (claims.Role != "biz_lead" && claims.Role != "biz_auditor"))) {
			writeErr(w, http.StatusForbidden, "仅内部审核员或业务主管可处置、标调或永删全局视觉资产")
			return
		}
	}

	existingByURL := make(map[string]model.JdMediaFile, len(existing.MediaFiles))
	existingByName := make(map[string]model.JdMediaFile, len(existing.MediaFiles))
	for _, mf := range existing.MediaFiles {
		if u := strings.TrimSpace(mf.URL); u != "" {
			existingByURL[u] = mf
		}
		if sn := strings.TrimSpace(mf.StoredName); sn != "" {
			existingByName[sn] = mf
		}
	}

	nextFiles := make([]model.JdMediaFile, 0, len(req.MediaFiles))
	seen := make(map[string]bool, len(req.MediaFiles))
	for _, item := range req.MediaFiles {
		u := strings.TrimSpace(item.URL)
		sn := strings.TrimSpace(item.StoredName)
		key := u
		if key == "" {
			key = sn
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if orig, ok := existingByURL[u]; ok {
			nextFiles = append(nextFiles, orig)
		} else if sn != "" {
			if orig, ok := existingByName[sn]; ok {
				nextFiles = append(nextFiles, orig)
				continue
			}
		} else {
			nextFiles = append(nextFiles, item)
		}
	}

	if bizType == "graphic" {
		minImg := 3
		if rules, rErr := s.store.GetBizRuleConfig(bizLine); rErr == nil && rules.MinImageCount > minImg {
			minImg = rules.MinImageCount
		}
		if len(nextFiles) < minImg {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("京东图文最少需保留 %d 张成品图", minImg))
			return
		}
	} else if len(nextFiles) == 0 {
		writeErr(w, http.StatusBadRequest, "至少保留 1 个媒体文件")
		return
	}

	nextCover := strings.TrimSpace(req.CoverURL)
	coverAlive := false
	if nextCover != "" {
		for _, f := range nextFiles {
			if f.URL == nextCover {
				coverAlive = true
				break
			}
		}
	}
	if !coverAlive {
		for _, f := range nextFiles {
			if f.URL == existing.CoverURL {
				nextCover = existing.CoverURL
				coverAlive = true
				break
			}
		}
	}
	if !coverAlive {
		nextCover = nextFiles[0].URL
	}

	if err := s.store.UpdateJdMediaFiles(id, nextCover, nextFiles); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新成品图片列表失败")
		return
	}
	if (isSupplier && (existing.AuditStatus == "approved" || existing.PublishedOnline)) || existing.AuditStatus == "rejected" {
		_ = s.store.ResetJdContentPending(id, bizType)
	}
	removedMedia := s.purgeRemovedJdContentMediaFiles(r.Context(), existing, nextFiles, nextCover, req.DeletedPanelIndex, actorName, req.AdjustNote)
	var allDeleted []model.JdAuditDeletedMedia
	if bizType == "graphic" && (len(removedMedia) > 0 || req.DeletedPanelIndex > 0 || strings.TrimSpace(req.PoseUID) != "" || strings.TrimSpace(req.PoseDisposition) != "") {
		_, allDeleted, _ = s.applySinglePanelDeleteDisposition(r.Context(), existing, req.DeletedPanelIndex, req.PoseUID, req.PoseDisposition, req.AdjustNote, actorName, removedMedia)
	} else {
		allDeleted = removedMedia
	}
	updated, _ := s.store.GetJdContent(id)
	delNames := make([]string, 0, len(allDeleted))
	localCleared := true
	cloudCleared := true
	cloudCount := 0
	for _, dm := range allDeleted {
		lbl := dm.FileName
		if lbl == "" {
			lbl = dm.AssetUID
		}
		if dm.PanelIndex > 0 {
			lbl = fmt.Sprintf("%s(第%d张)", lbl, dm.PanelIndex)
		}
		if lbl != "" {
			delNames = append(delNames, lbl)
		}
		if !dm.LocalDeleted {
			localCleared = false
		}
		if dm.ObjectKey != "" {
			cloudCount++
			if !dm.CloudDeleted {
				cloudCleared = false
			}
		}
	}
	purgeDesc := fmt.Sprintf("本地清理=%t", localCleared)
	if cloudCount > 0 {
		purgeDesc += fmt.Sprintf(" 云端清理=%t(%d个)", cloudCleared, cloudCount)
	}
	detailMsg := fmt.Sprintf("SKU=%s, 槽位=#%d, 保留=%d张, 删除=%v, %s",
		existing.SkuID, existing.SlotIndex, len(nextFiles), delNames, purgeDesc)
	if strings.TrimSpace(req.PoseUID) != "" {
		detailMsg += fmt.Sprintf(", 动作=%s(%s)", strings.TrimSpace(req.PoseUID), strings.TrimSpace(req.PoseDisposition))
	}
	if strings.TrimSpace(req.AdjustNote) != "" {
		detailMsg += ", 原因=" + strings.TrimSpace(req.AdjustNote)
	}
	actionName := "审核删图"
	if len(allDeleted) == 0 {
		actionName = "调整成品图"
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, actionName, existing.Title, detailMsg)
	writeOK(w, updated)
}

func (s *Server) handleAuditJdItem(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	var req struct {
		Status            string                          `json:"status"`
		QualityGrade      string                          `json:"qualityGrade"`
		Note              string                          `json:"note"`
		Reasons           []string                        `json:"reasons"`
		CustomNote        string                          `json:"customNote"`
		AssetDispositions []model.JdAuditAssetDisposition `json:"assetDispositions"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	uid, _, _, auditorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权执行质检审核")
		return
	}
	effectiveStatus := req.Status
	switch strings.ToLower(strings.TrimSpace(req.QualityGrade)) {
	case "excellent", "normal":
		effectiveStatus = "approved"
	case "low_quality", "rejected":
		effectiveStatus = "rejected"
	}
	if effectiveStatus == "pending" {
		if cur, _ := s.store.GetJdContent(id); cur != nil && cur.PublishedOnline {
			writeErr(w, http.StatusBadRequest, "已外投上线的内容请先取消外投后再撤回质检")
			return
		}
	}
	if _, err := s.store.AuditJdContentsWithGrade(bizType, []int64{id}, effectiveStatus, req.QualityGrade, req.Note, auditorName); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.GetJdContent(id)
	if updated != nil {
		customTxt := strings.TrimSpace(req.CustomNote)
		if customTxt == "" {
			customTxt = strings.TrimSpace(req.Note)
		}
		_ = s.applyAuditOutcomeAndDispositions(r.Context(), updated, effectiveStatus, req.QualityGrade, req.Reasons, customTxt, req.AssetDispositions, auditorName)
		if bizType == "graphic" && effectiveStatus == "approved" {
			_ = os.RemoveAll(filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(id, 10), "composed"))
		}
	}
	var targetOrgID int64
	var targetOrgName, targetTitle string
	if updated != nil {
		targetOrgID = updated.OrgID
		targetOrgName = updated.OrgName
		targetTitle = updated.Title
	}
	s.store.RecordBizLog(bizLine, targetOrgID, targetOrgName, uid, auditorName, "质检审核", targetTitle, fmt.Sprintf("结论=%s(%s) %s", effectiveStatus, req.QualityGrade, req.Note))
	_ = s.store.SyncWorkOrdersAuditByRecords(bizLine, []string{strconv.FormatInt(id, 10)}, effectiveStatus == "approved")
	writeOK(w, updated)
}

// maxJdBatchAuditSize 单次批量质检上限，防止超大批量操作拖垮数据库与误操作面过大。
const maxJdBatchAuditSize = 200

func (s *Server) handleBatchAuditJdItems(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	var req struct {
		IDs          []int64 `json:"ids"`
		Status       string  `json:"status"`
		QualityGrade string  `json:"qualityGrade"`
		Note         string  `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请先勾选需要批量质检的内容")
		return
	}
	if len(req.IDs) > maxJdBatchAuditSize {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("单次批量质检最多 %d 条，请分批操作", maxJdBatchAuditSize))
		return
	}
	uid, _, _, auditorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权执行批量质检")
		return
	}

	effectiveStatus := req.Status
	switch strings.ToLower(strings.TrimSpace(req.QualityGrade)) {
	case "excellent", "normal":
		effectiveStatus = "approved"
	case "low_quality", "rejected":
		effectiveStatus = "rejected"
	}

	// 逐条加载稿件：去重、剔除不属于当前京东业务类型的 ID，并为后续审计日志保留质检前快照
	seen := make(map[int64]bool, len(req.IDs))
	validIDs := make([]int64, 0, len(req.IDs))
	before := make(map[int64]model.JdContentItem, len(req.IDs))
	for _, id := range req.IDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		cur, _ := s.store.GetJdContent(id)
		if cur == nil || cur.BizType != bizType {
			continue
		}
		if effectiveStatus == "pending" && cur.PublishedOnline {
			writeErr(w, http.StatusBadRequest, "已外投上线的内容请先取消外投后再撤回质检")
			return
		}
		validIDs = append(validIDs, id)
		before[id] = *cur
	}
	if len(validIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "未找到可批量质检的内容")
		return
	}

	count, err := s.store.AuditJdContentsWithGrade(bizType, validIDs, effectiveStatus, req.QualityGrade, req.Note, auditorName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	// 对实际发生状态变更的稿件逐条留痕（含真实机构与标题），同步视觉资产正负反馈，并更新关联工单的质检状态
	changedRecordIDs := make([]string, 0, len(validIDs))
	for _, id := range validIDs {
		prev := before[id]
		if prev.AuditStatus == effectiveStatus {
			continue
		}
		if bizType == "graphic" && (effectiveStatus == "approved" || effectiveStatus == "rejected") {
			if updated, gErr := s.store.GetJdContent(id); gErr == nil && updated != nil {
				_ = s.applyAuditOutcomeAndDispositions(r.Context(), updated, effectiveStatus, req.QualityGrade, nil, strings.TrimSpace(req.Note), nil, auditorName)
			}
		}
		changedRecordIDs = append(changedRecordIDs, strconv.FormatInt(id, 10))
		s.store.RecordBizLog(bizLine, prev.OrgID, prev.OrgName, uid, auditorName, "批量质检", prev.Title,
			fmt.Sprintf("稿件ID=%d, %s -> %s %s", id, prev.AuditStatus, effectiveStatus, req.Note))
	}
	_ = s.store.SyncWorkOrdersAuditByRecords(bizLine, changedRecordIDs, effectiveStatus == "approved")
	if bizType == "graphic" && effectiveStatus == "approved" {
		for _, id := range validIDs {
			_ = os.RemoveAll(filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(id, 10), "composed"))
		}
	}
	s.store.RecordBizLog(bizLine, 0, "", uid, auditorName, "批量质检", fmt.Sprintf("%d 条内容", count), fmt.Sprintf("结论=%s %s", effectiveStatus, req.Note))
	writeOK(w, map[string]int{"updated": count})
}

func (s *Server) handleSetJdItemOnline(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	var req struct {
		PublishedOnline bool   `json:"publishedOnline"`
		OnlineContentID string `json:"onlineContentId"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	uid, _, _, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权操作京东外投上线状态")
		return
	}
	if err := s.store.SetJdContentOnline(id, bizType, req.PublishedOnline, req.OnlineContentID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.GetJdContent(id)
	var targetOrgID int64
	var targetOrgName, targetTitle string
	if updated != nil {
		targetOrgID = updated.OrgID
		targetOrgName = updated.OrgName
		targetTitle = updated.Title
	}
	action := "取消外投上线"
	if req.PublishedOnline {
		action = "标记外投上线"
	}
	s.store.RecordBizLog(bizLine, targetOrgID, targetOrgName, uid, actorName, action, targetTitle, "线上ID="+req.OnlineContentID)
	writeOK(w, updated)
}

var jdPanelIndexRegexp = regexp.MustCompile(`(?:^|/)0?([1-4])\.(?:jpe?g|png|webp)$`)

func parseJdPanelIndexFromMedia(mf model.JdMediaFile) int {
	for _, cand := range []string{mf.StoredName, mf.Name, mf.URL} {
		clean := strings.SplitN(strings.TrimSpace(cand), "?", 2)[0]
		if m := jdPanelIndexRegexp.FindStringSubmatch(strings.ToLower(clean)); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= 4 {
				return n
			}
		}
	}
	return 0
}

// purgeRemovedJdContentMediaFiles 物理清除本次从成片中删除的本地文件、composed 预览与四宫格母版，并同步删除云端 TOS 对象。
func (s *Server) purgeRemovedJdContentMediaFiles(
	ctx context.Context,
	existing *model.JdContentItem,
	nextFiles []model.JdMediaFile,
	nextCover string,
	deletedPanelIndex int,
	actorName string,
	adjustNote string,
) []model.JdAuditDeletedMedia {
	if s == nil || s.store == nil || existing == nil {
		return nil
	}
	keepURLs := make(map[string]bool, len(nextFiles)+1)
	keepStored := make(map[string]bool, len(nextFiles))
	keepNames := make(map[string]bool, len(nextFiles))
	for _, f := range nextFiles {
		if u := strings.TrimSpace(f.URL); u != "" {
			keepURLs[u] = true
		}
		if sn := strings.TrimSpace(f.StoredName); sn != "" {
			keepStored[sn] = true
		}
		if nm := strings.TrimSpace(f.Name); nm != "" {
			keepNames[nm] = true
		}
	}
	if strings.TrimSpace(nextCover) != "" {
		keepURLs[strings.TrimSpace(nextCover)] = true
	}

	var removed []model.JdMediaFile
	seenRemoved := make(map[string]bool)
	for _, mf := range existing.MediaFiles {
		u := strings.TrimSpace(mf.URL)
		sn := strings.TrimSpace(mf.StoredName)
		if (u != "" && keepURLs[u]) || (sn != "" && keepStored[sn]) {
			continue
		}
		key := u
		if key == "" {
			key = sn
		}
		if key == "" || seenRemoved[key] {
			continue
		}
		seenRemoved[key] = true
		removed = append(removed, mf)
	}
	if oldCover := strings.TrimSpace(existing.CoverURL); oldCover != "" && !keepURLs[oldCover] && !seenRemoved[oldCover] {
		removed = append(removed, model.JdMediaFile{
			Name:       filepath.Base(strings.SplitN(oldCover, "?", 2)[0]),
			StoredName: filepath.Base(strings.SplitN(oldCover, "?", 2)[0]),
			URL:        oldCover,
		})
	}
	if len(removed) == 0 {
		return nil
	}

	itemDir := filepath.Clean(filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(existing.ID, 10)))
	objCfg, jdPrefix, objConfigured, _ := s.ResolveEffectiveStorageConfig()

	// 读取并清理 recipe_meta.json 中对应分镜中间图及四宫格母版
	panelSet := make(map[int]bool)
	if deletedPanelIndex >= 1 && deletedPanelIndex <= 4 {
		panelSet[deletedPanelIndex] = true
	}
	for _, mf := range removed {
		if idx := parseJdPanelIndexFromMedia(mf); idx > 0 {
			panelSet[idx] = true
		}
	}
	shotLabels := make(map[int]string)
	var previewCloudKeys []string
	seenPreviewKeys := make(map[string]bool)
	collectPreviewCloudURL := func(rawU string) {
		u := strings.TrimSpace(rawU)
		if u == "" {
			return
		}
		if k := s.resolveManagedObjectKeyFromURL(u); k != "" && strings.Contains(k, "/构图取景预览/") && !seenPreviewKeys[k] {
			seenPreviewKeys[k] = true
			previewCloudKeys = append(previewCloudKeys, k)
		}
	}
	recipePath := filepath.Join(itemDir, "recipe_meta.json")
	func() {
		mu := getJdRecipeBackfillLock(existing.ID)
		mu.Lock()
		defer mu.Unlock()
		rawRecipe, rErr := os.ReadFile(recipePath)
		if rErr != nil || len(rawRecipe) == 0 {
			return
		}
		var rm map[string]any
		if json.Unmarshal(rawRecipe, &rm) != nil || rm == nil {
			return
		}
		recipeChanged := false
		for _, masterURLKey := range []string{"grid_master_url", "gridMasterUrl", "master_grid_url", "masterGridUrl", "four_grid_url", "fourGridUrl"} {
			if rawU, ok := rm[masterURLKey].(string); ok && strings.TrimSpace(rawU) != "" {
				if lp := s.resolveJdLocalPathFromServeURL(existing.ID, rawU); lp != "" {
					_ = os.Remove(lp)
				}
				collectPreviewCloudURL(rawU)
				delete(rm, masterURLKey)
				recipeChanged = true
			}
		}
		for _, mmKey := range []string{"multimodal_meta", "multimodalMeta"} {
			if mm, ok := rm[mmKey].(map[string]any); ok {
				for _, masterURLKey := range []string{"grid_master_url", "gridMasterUrl", "master_grid_url", "masterGridUrl"} {
					if rawU, ok2 := mm[masterURLKey].(string); ok2 && strings.TrimSpace(rawU) != "" {
						if lp := s.resolveJdLocalPathFromServeURL(existing.ID, rawU); lp != "" {
							_ = os.Remove(lp)
						}
						collectPreviewCloudURL(rawU)
						delete(mm, masterURLKey)
						recipeChanged = true
					}
				}
			}
		}
		if rawShots, ok := rm["shots_plan"].([]any); ok {
			for idx, item := range rawShots {
				sm, ok2 := item.(map[string]any)
				if !ok2 {
					continue
				}
				shotIdx := idx + 1
				if v, ok3 := sm["shot_index"].(float64); ok3 && int(v) > 0 {
					shotIdx = int(v)
				}
				if lbl, ok3 := sm["shot_label"].(string); ok3 && strings.TrimSpace(lbl) != "" {
					shotLabels[shotIdx] = strings.TrimSpace(lbl)
				}
				if panelSet[shotIdx] {
					for _, uKey := range []string{"viewfinder_url", "viewfinderUrl", "recomposed_pose_url", "recomposedPoseUrl", "zoomed_env_url", "zoomedEnvUrl"} {
						if rawU, ok3 := sm[uKey].(string); ok3 && strings.TrimSpace(rawU) != "" {
							if lp := s.resolveJdLocalPathFromServeURL(existing.ID, rawU); lp != "" {
								_ = os.Remove(lp)
							}
							collectPreviewCloudURL(rawU)
							delete(sm, uKey)
						}
					}
					sm["deleted"] = true
					sm["deleted_at"] = time.Now().UnixMilli()
					if strings.TrimSpace(actorName) != "" {
						sm["deleted_by"] = strings.TrimSpace(actorName)
					}
					if strings.TrimSpace(adjustNote) != "" {
						sm["delete_note"] = strings.TrimSpace(adjustNote)
					}
					recipeChanged = true
				}
			}
		}
		if recipeChanged {
			if updatedRaw, mErr := json.MarshalIndent(rm, "", "  "); mErr == nil {
				_ = writeFileAtomicBytes(recipePath, updatedRaw)
			}
		}
	}()
	for _, pk := range previewCloudKeys {
		_, _ = s.deleteJdObjectTracked(ctx, pk)
	}
	// 强制删除含废图的四宫格母版拼图
	for _, masterName := range []string{"grid_4k_master.jpg", "grid_4k_master.png"} {
		_ = os.Remove(filepath.Join(itemDir, "composed", masterName))
	}

	out := make([]model.JdAuditDeletedMedia, 0, len(removed))
	for _, mf := range removed {
		pIdx := parseJdPanelIndexFromMedia(mf)
		if pIdx == 0 && len(removed) == 1 && deletedPanelIndex > 0 {
			pIdx = deletedPanelIndex
		}
		fname := strings.TrimSpace(mf.StoredName)
		if fname == "" {
			fname = strings.TrimSpace(mf.Name)
		}
		if fname == "" && strings.TrimSpace(mf.URL) != "" {
			fname = filepath.Base(strings.SplitN(strings.TrimSpace(mf.URL), "?", 2)[0])
		}

		// 1. 删除本地磁盘文件
		localOK := true
		localRemoved := false
		for _, cand := range []string{
			s.resolveJdLocalPathFromServeURL(existing.ID, mf.URL),
			filepath.Join(itemDir, filepath.Base(strings.TrimSpace(mf.StoredName))),
			filepath.Join(itemDir, filepath.Base(strings.TrimSpace(mf.Name))),
		} {
			cleanPath := filepath.Clean(cand)
			if cleanPath == "" || cleanPath == "." || !strings.HasPrefix(cleanPath, itemDir+string(filepath.Separator)) {
				continue
			}
			if rErr := os.Remove(cleanPath); rErr == nil {
				localRemoved = true
			} else if !os.IsNotExist(rErr) {
				localOK = false
			}
		}
		if !localRemoved && localOK {
			localRemoved = true
		}

		// 2. 删除云端对象存储（先反解 URL，再检查是否无其他内容引用）
		objKey := s.resolveManagedObjectKeyFromURL(mf.URL)
		if objKey == "" && objConfigured && objCfg.Enabled && fname != "" && !keepNames[fname] && !keepStored[fname] {
			objKey = s.buildJdPostObjectKey(jdPrefix, *existing, fname)
		}
		cloudAttempted := false
		cloudDeleted := false
		if objKey != "" {
			refs := 0
			if isHTTPURL(mf.URL) {
				if cnt, cErr := s.store.CountJdContentURLRefs(existing.ID, mf.URL); cErr == nil {
					refs = cnt
				}
			}
			if refs == 0 {
				cloudAttempted, cloudDeleted = s.deleteJdObjectTracked(ctx, objKey)
			}
		}

		out = append(out, model.JdAuditDeletedMedia{
			Scope:          "post_panel",
			PanelIndex:     pIdx,
			ShotLabel:      shotLabels[pIdx],
			FileName:       fname,
			OriginalURL:    strings.TrimSpace(mf.URL),
			ObjectKey:      objKey,
			LocalDeleted:   localRemoved && localOK,
			CloudDeleted:   cloudDeleted,
			PurgeConfirmed: localRemoved && localOK && (!cloudAttempted || cloudDeleted),
		})
	}
	return out
}

// deleteJdContentCompletely 彻底删除单篇京东内容记录、本地 uploads/jd/<id> 全目录以及云端 TOS 成片/文案对象，并回传删图日志。
func (s *Server) deleteJdContentCompletely(ctx context.Context, existing *model.JdContentItem, bizType, actorName, reason string) ([]model.JdAuditDeletedMedia, error) {
	if s == nil || s.store == nil || existing == nil || existing.ID <= 0 {
		return nil, fmt.Errorf("待删除的内容不存在")
	}
	type cloudTarget struct {
		fileName string
		rawURL   string
		objKey   string
		panelIdx int
	}
	var targets []cloudTarget
	seenKeys := make(map[string]bool)
	addTarget := func(fname, rawURL, objKey string, panelIdx int) {
		k := strings.TrimPrefix(strings.TrimSpace(objKey), "/")
		if k == "" && strings.TrimSpace(rawURL) != "" {
			k = s.resolveManagedObjectKeyFromURL(rawURL)
		}
		if k != "" {
			if seenKeys[k] {
				return
			}
			seenKeys[k] = true
		}
		targets = append(targets, cloudTarget{
			fileName: fname,
			rawURL:   strings.TrimSpace(rawURL),
			objKey:   k,
			panelIdx: panelIdx,
		})
	}

	for idx, mf := range existing.MediaFiles {
		fname := strings.TrimSpace(mf.StoredName)
		if fname == "" {
			fname = strings.TrimSpace(mf.Name)
		}
		if fname == "" {
			fname = filepath.Base(strings.SplitN(strings.TrimSpace(mf.URL), "?", 2)[0])
		}
		pIdx := parseJdPanelIndexFromMedia(mf)
		if pIdx == 0 {
			pIdx = idx + 1
		}
		addTarget(fname, mf.URL, s.resolveManagedObjectKeyFromURL(mf.URL), pIdx)
	}
	if cov := strings.TrimSpace(existing.CoverURL); cov != "" {
		addTarget(filepath.Base(strings.SplitN(cov, "?", 2)[0]), cov, s.resolveManagedObjectKeyFromURL(cov), 0)
	}

	objCfg, jdPrefix, objConfigured, _ := s.ResolveEffectiveStorageConfig()
	if objConfigured && objCfg.Enabled {
		txtKey := s.buildJdPostObjectKey(jdPrefix, *existing, "文案.txt")
		addTarget("文案.txt", "", txtKey, 0)
		for _, mf := range existing.MediaFiles {
			if k := s.resolveManagedObjectKeyFromURL(mf.URL); k != "" {
				if dir := path.Dir(k); dir != "" && dir != "." && dir != "/" {
					addTarget("文案.txt", "", path.Clean(dir+"/文案.txt"), 0)
				}
			}
		}
	}

	var videoJobID int64
	if bizType == "video" {
		if job, jErr := s.store.GetJdVideoJobByContentID(existing.ID); jErr == nil && job != nil && job.ID > 0 {
			videoJobID = job.ID
		}
	}

	sceneGroupID, poseUIDs, _ := s.extractJdContentRecipeAssets(existing.ID)

	// 若配方中归档了独立专属的「构图取景预览/<id>/...」云端图，一并随删稿清理（绝不删除共享基础资产库原图）
	if s.store != nil {
		recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(existing.ID, 10), "recipe_meta.json")
		if rawRecipe, rErr := os.ReadFile(recipePath); rErr == nil && len(rawRecipe) > 0 {
			var rm map[string]any
			if json.Unmarshal(rawRecipe, &rm) == nil {
				addComposedCloudTarget := func(rawU any) {
					u, ok := rawU.(string)
					if !ok {
						return
					}
					u = strings.TrimSpace(u)
					if u == "" {
						return
					}
					k := s.resolveManagedObjectKeyFromURL(u)
					if k != "" && strings.Contains(k, "/构图取景预览/") {
						addTarget(filepath.Base(k), u, k, 0)
					}
				}
				addComposedCloudTarget(rm["persona_anchor_url"])
				addComposedCloudTarget(rm["personaAnchorUrl"])
				addComposedCloudTarget(rm["grid_master_url"])
				addComposedCloudTarget(rm["gridMasterUrl"])
				if rawShots, ok := rm["shots_plan"].([]any); ok {
					for _, rs := range rawShots {
						if sm, ok2 := rs.(map[string]any); ok2 {
							addComposedCloudTarget(sm["viewfinder_url"])
							addComposedCloudTarget(sm["viewfinderUrl"])
							addComposedCloudTarget(sm["recomposed_pose_url"])
							addComposedCloudTarget(sm["recomposedPoseUrl"])
							addComposedCloudTarget(sm["zoomed_env_url"])
							addComposedCloudTarget(sm["zoomedEnvUrl"])
						}
					}
				}
			}
		}
	}

	if err := s.store.DeleteJdContent(existing.ID, bizType); err != nil {
		return nil, err
	}
	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(existing.ID, 10))
	_ = os.RemoveAll(itemDir)
	_, statErr := os.Stat(itemDir)
	localCleared := os.IsNotExist(statErr)
	if videoJobID > 0 {
		jobsRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd_video_jobs"))
		jobDir := filepath.Clean(filepath.Join(jobsRoot, strconv.FormatInt(videoJobID, 10)))
		if strings.HasPrefix(jobDir, jobsRoot+string(filepath.Separator)) {
			_ = os.RemoveAll(jobDir)
		}
	}

	deletedMedia := make([]model.JdAuditDeletedMedia, 0, len(targets))
	for _, tgt := range targets {
		cloudAttempted := false
		cloudDeleted := false
		if tgt.objKey != "" {
			refs := 0
			if isHTTPURL(tgt.rawURL) {
				if cnt, cErr := s.store.CountJdContentURLRefs(existing.ID, tgt.rawURL); cErr == nil {
					refs = cnt
				}
			}
			if refs == 0 {
				cloudAttempted, cloudDeleted = s.deleteJdObjectTracked(ctx, tgt.objKey)
			}
		}
		deletedMedia = append(deletedMedia, model.JdAuditDeletedMedia{
			Scope:          "post_full",
			PanelIndex:     tgt.panelIdx,
			FileName:       tgt.fileName,
			OriginalURL:    tgt.rawURL,
			ObjectKey:      tgt.objKey,
			LocalDeleted:   localCleared,
			CloudDeleted:   cloudDeleted,
			PurgeConfirmed: localCleared && (!cloudAttempted || cloudDeleted),
		})
	}
	if len(deletedMedia) == 0 {
		deletedMedia = append(deletedMedia, model.JdAuditDeletedMedia{
			Scope:          "post_full",
			FileName:       fmt.Sprintf("content_%d", existing.ID),
			LocalDeleted:   localCleared,
			PurgeConfirmed: localCleared,
		})
	}

	note := strings.TrimSpace(reason)
	if note == "" {
		note = "整篇删除稿件并清理本地与云端图片"
	}
	_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
		ContentID:        existing.ID,
		SkuPoolID:        existing.SkuPoolID,
		SkuID:            existing.SkuID,
		SlotIndex:        existing.SlotIndex,
		ActionType:       "content_delete",
		Reasons:          []string{note},
		CustomNote:       existing.Title,
		SceneGroupID:     sceneGroupID,
		AffectedPoseUIDs: poseUIDs,
		DeletedMedia:     deletedMedia,
		AuditorName:      actorName,
	})
	return deletedMedia, nil
}

func (s *Server) handleDeleteJdItem(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权删除内容成片")
		return
	}
	existing, _ := s.store.GetJdContent(id)
	if existing == nil || existing.BizType != bizType {
		writeErr(w, http.StatusBadRequest, "待删除的内容不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权删除其他供应商的内容")
		return
	}
	delMedia, dErr := s.deleteJdContentCompletely(r.Context(), existing, bizType, actorName, "人工删除内容")
	if dErr != nil {
		writeErr(w, http.StatusBadRequest, dErr.Error())
		return
	}
	cloudDel := 0
	for _, dm := range delMedia {
		if dm.CloudDeleted {
			cloudDel++
		}
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, "删除内容", existing.Title,
		fmt.Sprintf("SKU=%s, 槽位=#%d, 清理文件=%d(云端=%d)", existing.SkuID, existing.SlotIndex, len(delMedia), cloudDel))
	writeOK(w, nil)
}

func (s *Server) handleBatchDeleteJdItems(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择需要批量删除的内容")
		return
	}
	if len(req.IDs) > maxJdBatchAuditSize {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("单次批量删除最多 %d 条，请分批操作", maxJdBatchAuditSize))
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权批量删除内容成片")
		return
	}
	seen := make(map[int64]bool, len(req.IDs))
	validItems := make([]model.JdContentItem, 0, len(req.IDs))
	for _, id := range req.IDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		existing, _ := s.store.GetJdContent(id)
		if existing == nil || existing.BizType != bizType {
			continue
		}
		if isSupplier && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权批量删除其他供应商的内容")
			return
		}
		validItems = append(validItems, *existing)
	}
	if len(validItems) == 0 {
		writeErr(w, http.StatusBadRequest, "未找到可删除的内容")
		return
	}
	deleted := 0
	cloudDelTotal := 0
	for i := range validItems {
		delMedia, dErr := s.deleteJdContentCompletely(r.Context(), &validItems[i], bizType, actorName, "批量删除内容")
		if dErr == nil {
			deleted++
			for _, dm := range delMedia {
				if dm.CloudDeleted {
					cloudDelTotal++
				}
			}
		}
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, "批量删除内容", fmt.Sprintf("%d 条内容", deleted),
		fmt.Sprintf("同步清理云端对象=%d", cloudDelTotal))
	writeOK(w, map[string]int{"deleted": deleted})
}

// handleServeJdMediaFile 支持鉴权图片预览与 HTML5 <video> HTTP Range 206 流式播放，严格校验所属京东部门隔离
func (s *Server) handleServeJdMediaFile(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	item, err := s.store.GetJdContent(id)
	if err != nil || item == nil {
		writeErr(w, http.StatusNotFound, "媒体记录不存在")
		return
	}
	claims := getClaims(r)
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	expectedBizLine, ok := jdBizLineForType(item.BizType)
	if !ok || (claims.Role != "admin" && (!claims.HasProject(expectedBizLine) || (isSupplier && item.OrgID != orgID))) {
		writeErr(w, http.StatusForbidden, "无权跨业务部或跨机构查看该媒体素材")
		return
	}

	rawRel := strings.Trim(strings.TrimSpace(r.PathValue("name")), "/")
	if rawRel == "" || strings.Contains(rawRel, "\\") {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	parts := strings.Split(rawRel, "/")
	if len(parts) > 2 {
		writeErr(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	if len(parts) == 2 && parts[0] != "composed" {
		writeErr(w, http.StatusBadRequest, "不支持的子目录路径")
		return
	}
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." || filepath.Base(seg) != seg {
			writeErr(w, http.StatusBadRequest, "无效的文件名")
			return
		}
	}
	fullPath := filepath.Join(append([]string{s.store.DataDir(), "jd", strconv.FormatInt(id, 10)}, parts...)...)
	st, err := os.Stat(fullPath)
	if err != nil || st.IsDir() {
		if len(parts) == 1 {
			targetName := parts[0]
			for _, mf := range item.MediaFiles {
				if (mf.StoredName == targetName || mf.Name == targetName) && isHTTPURL(mf.URL) {
					dest := strings.TrimSpace(mf.URL)
					if !s.isTrustedJdMediaRedirectURL(dest) {
						writeErr(w, http.StatusForbidden, "不支持重定向至未受信任的外部媒体域名")
						return
					}
					http.Redirect(w, r, dest, http.StatusFound)
					return
				}
			}
			if strings.HasPrefix(strings.ToLower(targetName), "cover") && isHTTPURL(item.CoverURL) {
				dest := strings.TrimSpace(item.CoverURL)
				if !s.isTrustedJdMediaRedirectURL(dest) {
					writeErr(w, http.StatusForbidden, "不支持重定向至未受信任的外部媒体域名")
					return
				}
				http.Redirect(w, r, dest, http.StatusFound)
				return
			}
		}
		writeErr(w, http.StatusNotFound, "媒体文件不存在")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, fullPath)
}

// GET /api/jd/graphic/contents/{id}/recipe 读取单篇京东图文落盘的 AI 编排配方元数据（recipe_meta.json）。
func (s *Server) handleGetJdGraphicContentRecipe(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.store == nil {
		writeErr(w, http.StatusInternalServerError, "服务尚未初始化")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	item, err := s.store.GetJdContent(id)
	if err != nil || item == nil || item.BizType != "graphic" {
		writeErr(w, http.StatusNotFound, "京东图文内容不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权查看其他机构的编排配方")
		return
	}
	recipePath := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(id, 10), "recipe_meta.json")
	raw, rErr := os.ReadFile(recipePath)
	if rErr != nil {
		if os.IsNotExist(rErr) {
			writeErr(w, http.StatusNotFound, "该图文尚未落盘 AI 编排配方文件")
			return
		}
		writeErr(w, http.StatusInternalServerError, "读取编排配方失败："+rErr.Error())
		return
	}
	var recipe map[string]any
	if uErr := json.Unmarshal(raw, &recipe); uErr != nil {
		writeErr(w, http.StatusInternalServerError, "解析编排配方 JSON 失败")
		return
	}
	if recipe == nil {
		recipe = map[string]any{}
	}
	if _, loaded := jdRecipeAsyncBackfillRunning.LoadOrStore(id, struct{}{}); !loaded {
		recipeCloneBytes := append([]byte(nil), raw...)
		go func(contentID int64, rPath string, rawBytes []byte) {
			defer jdRecipeAsyncBackfillRunning.Delete(contentID)
			var asyncRecipe map[string]any
			if json.Unmarshal(rawBytes, &asyncRecipe) != nil || asyncRecipe == nil {
				return
			}
			bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, bErr := s.ensureJdRecipePhotographerAssets(bgCtx, contentID, rPath, asyncRecipe); bErr != nil {
				log.Printf("[jd-recipe-selfheal] 后台异步补全历史配方相机取景失败: content_id=%d err=%v", contentID, bErr)
			}
		}(id, recipePath, recipeCloneBytes)
	}
	s.hydrateAndSanitizeJdRecipeMeta(id, recipe)
	writeOK(w, recipe)
}

var (
	jdRecipeBackfillLocks        sync.Map
	jdRecipeAsyncBackfillRunning sync.Map
)

func getJdRecipeBackfillLock(contentID int64) *sync.Mutex {
	v, _ := jdRecipeBackfillLocks.LoadOrStore(contentID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

func expectedObjectShotScale(shotIndex int, shotLabel string) string {
	switch {
	case strings.Contains(shotLabel, "微距"), strings.Contains(shotLabel, "透镜"), strings.Contains(shotLabel, "开关"), strings.Contains(shotLabel, "按键"), strings.Contains(shotLabel, "细节"):
		return "OBJ_MACRO"
	case strings.Contains(shotLabel, "握持"), strings.Contains(shotLabel, "点亮"), strings.Contains(shotLabel, "手持"), strings.Contains(shotLabel, "拿取"):
		return "OBJ_HAND"
	case strings.Contains(shotLabel, "侧角"), strings.Contains(shotLabel, "挂载"), strings.Contains(shotLabel, "俯拍"):
		return "OBJ_SIDE45"
	case strings.Contains(shotLabel, "开箱"), strings.Contains(shotLabel, "主视角"), strings.Contains(shotLabel, "陈列"):
		return "OBJ_HERO"
	default:
		scales := []string{"OBJ_HERO", "OBJ_HAND", "OBJ_SIDE45", "OBJ_MACRO"}
		if shotIndex <= 0 {
			shotIndex = 1
		}
		return scales[(shotIndex-1)%4]
	}
}

func (s *Server) isJdRecipeShotViewfinderReady(contentID int64, rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return false
	}
	if isHTTPURL(u) {
		return true
	}
	if !isJdComposedPreviewURL(u) {
		return true
	}
	return jdLocalFileExists(s.resolveJdLocalPathFromServeURL(contentID, u))
}

func extractServeURLStem(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if idx := strings.IndexByte(u, '?'); idx >= 0 {
		u = u[:idx]
	}
	if unesc, err := url.PathUnescape(u); err == nil {
		u = unesc
	}
	base := filepath.Base(filepath.FromSlash(strings.ReplaceAll(u, "\\", "/")))
	if base == "" || base == "." || base == ".." || base == "/" {
		return ""
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	return strings.TrimSpace(stem)
}

func (s *Server) lookupVisualAssetByServeURLStem(assetKind, rawURL string) *model.JdVisualAssetItem {
	if s == nil || s.store == nil || strings.TrimSpace(assetKind) == "" {
		return nil
	}
	targetStem := extractServeURLStem(rawURL)
	if len([]rune(targetStem)) < 3 {
		return nil
	}
	items, _, err := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{Kind: assetKind})
	if err != nil {
		return nil
	}
	for i := range items {
		if extractServeURLStem(items[i].FileURL) == targetStem || extractServeURLStem(items[i].FilePath) == targetStem {
			cp := items[i]
			return &cp
		}
	}
	return nil
}

func visualAssetKindFromPrefix(kindPrefix string) string {
	switch strings.ToLower(strings.TrimSpace(kindPrefix)) {
	case "pose":
		return model.JdVisualAssetKindPoseSingle
	case "env":
		return model.JdVisualAssetKindEnvSheet
	case "persona":
		return model.JdVisualAssetKindPersonaCard
	case "color":
		return model.JdVisualAssetKindColorHarmony
	default:
		return ""
	}
}

func isJdViewfinderV2URL(rawURL string) bool {
	return strings.Contains(strings.TrimSpace(rawURL), "_viewfinder_v2.")
}

func assetMatchesExpectedStem(asset *model.JdVisualAssetItem, expectedServeURL string) bool {
	if asset == nil {
		return false
	}
	expectedStem := extractServeURLStem(expectedServeURL)
	if len([]rune(expectedStem)) < 3 {
		return true
	}
	return extractServeURLStem(asset.FileURL) == expectedStem || extractServeURLStem(asset.FilePath) == expectedStem
}

func (s *Server) cleanupLegacyLocalComposedShotFiles(contentID int64, shotIdx int, keepNames ...string) {
	if s == nil || s.store == nil || contentID <= 0 || shotIdx <= 0 {
		return
	}
	keep := make(map[string]bool, len(keepNames))
	for _, n := range keepNames {
		bn := strings.TrimSpace(filepath.Base(n))
		if bn != "" && bn != "." && bn != ".." {
			keep[bn] = true
		}
	}
	compDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed")
	candidates := []string{
		fmt.Sprintf("shot_%02d_viewfinder.png", shotIdx),
		fmt.Sprintf("shot_%02d_viewfinder.jpg", shotIdx),
		fmt.Sprintf("shot_%02d_pose.png", shotIdx),
		fmt.Sprintf("shot_%02d_scene.png", shotIdx),
	}
	for _, name := range candidates {
		if keep[name] {
			continue
		}
		_ = os.Remove(filepath.Join(compDir, name))
	}
}

func (s *Server) clearNonV2ViewfinderRef(contentID int64, shotIdx int, sm map[string]any) {
	if sm == nil {
		return
	}
	vfURL := firstNonEmptyRecipeStr(sm["viewfinder_url"], sm["viewfinderUrl"])
	if vfURL != "" && !isJdViewfinderV2URL(vfURL) {
		sm["viewfinder_url"] = ""
		if _, hasCamel := sm["viewfinderUrl"]; hasCamel {
			sm["viewfinderUrl"] = ""
		}
	}
	if s != nil && s.store != nil && contentID > 0 && shotIdx > 0 {
		compDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed")
		_ = os.Remove(filepath.Join(compDir, fmt.Sprintf("shot_%02d_viewfinder.png", shotIdx)))
		_ = os.Remove(filepath.Join(compDir, fmt.Sprintf("shot_%02d_viewfinder.jpg", shotIdx)))
	}
}

func (s *Server) recipeNeedsPhotographerBackfill(contentID int64, recipe map[string]any) bool {
	if len(recipe) == 0 {
		return false
	}
	rawShots, ok := recipe["shots_plan"].([]any)
	if !ok || len(rawShots) == 0 {
		return false
	}
	alreadyChecked, _ := recipe["viewfinder_v2_checked"].(bool)
	prodMode := strings.ToLower(firstNonEmptyRecipeStr(recipe["product_mode"], recipe["productMode"]))
	bodyZone := strings.ToLower(firstNonEmptyRecipeStr(recipe["body_zone"], recipe["bodyZone"]))
	isObject := prodMode == "object" || bodyZone == "object"

	for idx, item := range rawShots {
		sm, ok2 := item.(map[string]any)
		if !ok2 {
			continue
		}
		vfURL := firstNonEmptyRecipeStr(sm["viewfinder_url"], sm["viewfinderUrl"])
		if vfURL != "" {
			if !isJdViewfinderV2URL(vfURL) || !s.isJdRecipeShotViewfinderReady(contentID, vfURL) {
				return true
			}
		} else if !alreadyChecked {
			return true
		}
		if isObject && (vfURL != "" || !alreadyChecked) {
			shotIdx := idx + 1
			if v, okNum := sm["shot_index"].(float64); okNum && int(v) > 0 {
				shotIdx = int(v)
			}
			lbl := firstNonEmptyRecipeStr(sm["shot_label"], sm["shotLabel"])
			curScale := strings.ToUpper(firstNonEmptyRecipeStr(sm["shot_scale"], sm["shotScale"]))
			if curScale != expectedObjectShotScale(shotIdx, lbl) || firstNonEmptyRecipeStr(sm["zoom_factor"], sm["zoomFactor"]) == "" {
				return true
			}
		}
	}
	return false
}

// ensureJdRecipePhotographerAssets 按需为历史/缺失或旧版相机取景器的 recipe_meta.json 并发回源本地资源、重新合成 v2 取景图并归档至对象存储，并原子更新 recipe_meta.json。
func (s *Server) ensureJdRecipePhotographerAssets(ctx context.Context, contentID int64, recipePath string, recipe map[string]any) (bool, error) {
	return s.ensureJdRecipePhotographerAssetsWithForce(ctx, contentID, recipePath, recipe, false)
}

func (s *Server) ensureJdRecipePhotographerAssetsWithForce(ctx context.Context, contentID int64, recipePath string, recipe map[string]any, force bool) (bool, error) {
	if s == nil || s.store == nil || len(recipe) == 0 {
		return false, nil
	}
	if !force && !s.recipeNeedsPhotographerBackfill(contentID, recipe) {
		return false, nil
	}

	mu := getJdRecipeBackfillLock(contentID)
	mu.Lock()
	defer mu.Unlock()

	// 加锁后二次核验磁盘文件，避免并发请求重复合成
	if !force {
		if rawLatest, rErr := os.ReadFile(recipePath); rErr == nil {
			var latest map[string]any
			if json.Unmarshal(rawLatest, &latest) == nil && latest != nil {
				if !s.recipeNeedsPhotographerBackfill(contentID, latest) {
					for k := range recipe {
						delete(recipe, k)
					}
					for k, v := range latest {
						recipe[k] = v
					}
					return false, nil
				}
			}
		}
	}

	rawShots, ok := recipe["shots_plan"].([]any)
	if !ok || len(rawShots) == 0 {
		return false, nil
	}

	scriptPath := s.findJdPromptOrchestratorScriptPath(nil)
	if scriptPath == "" {
		if _, promptSk, _ := s.resolveOrchestratorSkillRules(0); promptSk != nil {
			scriptPath = s.findJdPromptOrchestratorScriptPath(promptSk)
		}
	}
	if scriptPath == "" {
		return false, errors.New("未找到 prompt_orchestrator.py 脚本")
	}

	shotPayloads := make([]map[string]any, 0, len(rawShots))
	hasRenderablePair := false
	for idx, item := range rawShots {
		sm, ok2 := item.(map[string]any)
		if !ok2 {
			continue
		}
		clone := make(map[string]any, len(sm)+4)
		for k, v := range sm {
			clone[k] = v
		}
		shotIdx := idx + 1
		if v, okNum := sm["shot_index"].(float64); okNum && int(v) > 0 {
			shotIdx = int(v)
		}
		clone["shot_index"] = shotIdx

		poseUID := firstNonEmptyRecipeStr(sm["pose_uid"], sm["poseUid"])
		poseURL := firstNonEmptyRecipeStr(sm["pose_url"], sm["poseUrl"])
		localPosePath := firstNonEmptyRecipeStr(sm["pose_path"])
		if !jdLocalFileExists(localPosePath) {
			var poseAsset *model.JdVisualAssetItem
			if poseURL != "" {
				poseAsset = s.lookupVisualAssetByServeURLStem(model.JdVisualAssetKindPoseSingle, poseURL)
			}
			if poseAsset == nil && poseUID != "" {
				if candidate := s.lookupVisualAssetByAnyUID("pose", poseUID); assetMatchesExpectedStem(candidate, poseURL) {
					poseAsset = candidate
				}
			}
			if poseAsset != nil {
				if jdLocalFileExists(poseAsset.FilePath) {
					localPosePath = poseAsset.FilePath
				} else if lp, lErr := s.EnsureVisualAssetLocal(ctx, *poseAsset); lErr == nil && jdLocalFileExists(lp) {
					localPosePath = lp
				}
			}
		}
		if !jdLocalFileExists(localPosePath) {
			recompPoseURL := firstNonEmptyRecipeStr(sm["recomposed_pose_url"], sm["recomposedPoseUrl"])
			poseCandidates := []string{
				s.resolveJdLocalPathFromServeURL(contentID, recompPoseURL),
				filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed", fmt.Sprintf("shot_%02d_pose.jpg", shotIdx)),
				filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed", fmt.Sprintf("shot_%02d_pose.png", shotIdx)),
			}
			for _, cand := range poseCandidates {
				if jdLocalFileExists(cand) {
					localPosePath = cand
					clone["_precomposed_pose"] = true
					break
				}
			}
		}
		if jdLocalFileExists(localPosePath) {
			clone["pose_path"] = localPosePath
		} else {
			delete(clone, "pose_path")
			delete(clone, "_precomposed_pose")
		}

		envUID := firstNonEmptyRecipeStr(sm["env_uid"], sm["envUid"])
		envURL := firstNonEmptyRecipeStr(sm["env_url"], sm["envUrl"])
		localEnvPath := firstNonEmptyRecipeStr(sm["env_path"])
		if !jdLocalFileExists(localEnvPath) {
			var envAsset *model.JdVisualAssetItem
			if envURL != "" {
				envAsset = s.lookupVisualAssetByServeURLStem(model.JdVisualAssetKindEnvSheet, envURL)
			}
			if envAsset == nil && envUID != "" {
				if candidate := s.lookupVisualAssetByAnyUID("env", envUID); assetMatchesExpectedStem(candidate, envURL) {
					envAsset = candidate
				}
			}
			if envAsset != nil {
				if jdLocalFileExists(envAsset.FilePath) {
					localEnvPath = envAsset.FilePath
				} else if lp, lErr := s.EnsureVisualAssetLocal(ctx, *envAsset); lErr == nil && jdLocalFileExists(lp) {
					localEnvPath = lp
				}
			}
		}
		if !jdLocalFileExists(localEnvPath) {
			zoomedEnvURL := firstNonEmptyRecipeStr(sm["zoomed_env_url"], sm["zoomedEnvUrl"])
			envCandidates := []string{
				s.resolveJdLocalPathFromServeURL(contentID, zoomedEnvURL),
				filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed", fmt.Sprintf("shot_%02d_scene.jpg", shotIdx)),
				filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed", fmt.Sprintf("shot_%02d_scene.png", shotIdx)),
			}
			for _, cand := range envCandidates {
				if jdLocalFileExists(cand) {
					localEnvPath = cand
					clone["_precomposed_env"] = true
					break
				}
			}
		}
		if jdLocalFileExists(localEnvPath) {
			clone["env_path"] = localEnvPath
		} else {
			delete(clone, "env_path")
			delete(clone, "_precomposed_env")
		}

		if jdLocalFileExists(localPosePath) && jdLocalFileExists(localEnvPath) {
			hasRenderablePair = true
		}
		shotPayloads = append(shotPayloads, clone)
	}

	if !hasRenderablePair {
		// 底层线稿/空镜已被永久清理且无已合成底图的历史贴：清空失效死链及非 v2 取景器，并落盘已核查标记，避免每次打开重复尝试
		s.hydrateAndSanitizeJdRecipeMeta(contentID, recipe)
		for idx, item := range rawShots {
			if sm, ok2 := item.(map[string]any); ok2 {
				shotIdx := idx + 1
				if v, okNum := sm["shot_index"].(float64); okNum && int(v) > 0 {
					shotIdx = int(v)
				}
				s.clearNonV2ViewfinderRef(contentID, shotIdx, sm)
			}
		}
		recipe["viewfinder_v2_checked"] = true
		if encoded, mErr := json.MarshalIndent(recipe, "", "  "); mErr == nil {
			_ = writeFileAtomicBytes(recipePath, encoded)
		}
		return false, nil
	}

	tmpOutDir := filepath.Join(s.store.JdVisualAssetsDir(), "composed_preview", fmt.Sprintf("backfill_%d_%d", contentID, time.Now().UnixNano()))
	if mkErr := os.MkdirAll(tmpOutDir, 0o755); mkErr != nil {
		return false, mkErr
	}
	defer os.RemoveAll(tmpOutDir)

	prodMode := firstNonEmptyRecipeStr(recipe["product_mode"], recipe["productMode"])
	bodyZone := firstNonEmptyRecipeStr(recipe["body_zone"], recipe["bodyZone"])
	renderedShots, _, runErr := runJdPromptRenderShotsScript(ctx, scriptPath, map[string]any{
		"product_mode":    prodMode,
		"body_zone":       bodyZone,
		"compose_out_dir": tmpOutDir,
		"shots_plan":      shotPayloads,
	})
	if runErr != nil {
		return false, runErr
	}

	renderedByIdx := make(map[int]map[string]any, len(renderedShots))
	for i, rs := range renderedShots {
		si := i + 1
		if v, okNum := rs["shot_index"].(float64); okNum && int(v) > 0 {
			si = int(v)
		}
		renderedByIdx[si] = rs
	}

	setSnakeAndOptionalCamel := func(target map[string]any, snakeKey, camelKey string, val any) {
		target[snakeKey] = val
		if _, hasCamel := target[camelKey]; hasCamel {
			target[camelKey] = val
		}
	}

	healedAny := false
	for idx, item := range rawShots {
		sm, ok2 := item.(map[string]any)
		if !ok2 {
			continue
		}
		shotIdx := idx + 1
		if v, okNum := sm["shot_index"].(float64); okNum && int(v) > 0 {
			shotIdx = int(v)
		}
		rs := renderedByIdx[shotIdx]
		if rs == nil && idx < len(renderedShots) {
			rs = renderedShots[idx]
		}
		if rs == nil {
			continue
		}

		for _, pair := range [][2]string{
			{"shot_scale", "shotScale"},
			{"zoom_factor", "zoomFactor"},
			{"focal_equiv", "focalEquiv"},
			{"camera_pitch_label", "cameraPitchLabel"},
			{"composition_rule", "compositionRule"},
			{"body_zone", "bodyZone"},
		} {
			if sv := strings.TrimSpace(fmt.Sprint(rs[pair[0]])); sv != "" && sv != "<nil>" {
				setSnakeAndOptionalCamel(sm, pair[0], pair[1], sv)
			}
		}
		if guards, okG := rs["anti_defect_guards"]; okG && guards != nil {
			setSnakeAndOptionalCamel(sm, "anti_defect_guards", "antiDefectGuards", guards)
		}

		var keepNames []string
		if rp := strings.TrimSpace(fmt.Sprint(rs["recomposed_pose_path"])); rp != "" && rp != "<nil>" {
			if archived := s.archiveJdComposedFile(ctx, contentID, rp, nil, ""); archived != "" {
				setSnakeAndOptionalCamel(sm, "recomposed_pose_url", "recomposedPoseUrl", archived)
				keepNames = append(keepNames, filepath.Base(archived))
			}
		}
		if zp := strings.TrimSpace(fmt.Sprint(rs["zoomed_env_path"])); zp != "" && zp != "<nil>" {
			if archived := s.archiveJdComposedFile(ctx, contentID, zp, nil, ""); archived != "" {
				setSnakeAndOptionalCamel(sm, "zoomed_env_url", "zoomedEnvUrl", archived)
				keepNames = append(keepNames, filepath.Base(archived))
			}
		}
		if vp := strings.TrimSpace(fmt.Sprint(rs["viewfinder_path"])); vp != "" && vp != "<nil>" {
			oldVF := firstNonEmptyRecipeStr(sm["viewfinder_url"], sm["viewfinderUrl"])
			if archived := s.archiveJdComposedFile(ctx, contentID, vp, nil, ""); archived != "" {
				setSnakeAndOptionalCamel(sm, "viewfinder_url", "viewfinderUrl", archived)
				healedAny = true
				keepNames = append(keepNames, filepath.Base(archived))
				s.cleanupLegacyLocalComposedShotFiles(contentID, shotIdx, keepNames...)
				if oldVF != "" && oldVF != archived {
					if oldKey := s.resolveManagedObjectKeyFromURL(oldVF); oldKey != "" && strings.Contains(oldKey, "/构图取景预览/") {
						_, _ = s.deleteJdObjectTracked(ctx, oldKey)
					}
				}
			}
		} else {
			// 单镜因缺已删资产未能合成新图时，清空其失效 /composed/ 死链与非 v2 取景器并清理旧本地文件
			s.sanitizeComposedRecipeURLMap(
				contentID,
				sm,
				"viewfinder_url",
				"viewfinderUrl",
				"recomposed_pose_url",
				"recomposedPoseUrl",
				"zoomed_env_url",
				"zoomedEnvUrl",
			)
			s.clearNonV2ViewfinderRef(contentID, shotIdx, sm)
		}

		for _, tmpKey := range []string{"pose_path", "env_path", "viewfinder_path", "recomposed_pose_path", "zoomed_env_path", "_precomposed_pose", "_precomposed_env"} {
			delete(sm, tmpKey)
		}
	}

	if !healedAny {
		s.hydrateAndSanitizeJdRecipeMeta(contentID, recipe)
	}
	recipe["viewfinder_v2_checked"] = true
	encoded, mErr := json.MarshalIndent(recipe, "", "  ")
	if mErr != nil {
		return false, mErr
	}
	if wErr := writeFileAtomicBytes(recipePath, encoded); wErr != nil {
		return false, wErr
	}
	return healedAny, nil
}

// POST /api/jd/graphic/recipes/backfill-viewfinders 扫描并批量自愈全量存量图文配方的相机取景预览图。
func (s *Server) handleBackfillJdGraphicRecipeViewfinders(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.store == nil {
		writeErr(w, http.StatusInternalServerError, "服务尚未初始化")
		return
	}
	jdRoot := filepath.Join(s.store.DataDir(), "jd")
	entries, err := os.ReadDir(jdRoot)
	if err != nil {
		if os.IsNotExist(err) {
			writeOK(w, map[string]any{"total": 0, "healed": 0, "already_ok": 0, "failed": 0, "errors": []string{}})
			return
		}
		writeErr(w, http.StatusInternalServerError, "扫描图文目录失败："+err.Error())
		return
	}

	type recipeTarget struct {
		contentID  int64
		recipePath string
	}
	var targets []recipeTarget
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		cid, pErr := strconv.ParseInt(ent.Name(), 10, 64)
		if pErr != nil || cid <= 0 {
			continue
		}
		rp := filepath.Join(jdRoot, ent.Name(), "recipe_meta.json")
		if jdLocalFileExists(rp) {
			targets = append(targets, recipeTarget{contentID: cid, recipePath: rp})
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].contentID < targets[j].contentID })

	var (
		mu        sync.Mutex
		healed    int
		alreadyOK int
		failed    int
		errMsgs   []string
	)
	jobs := make(chan recipeTarget, len(targets))
	for _, t := range targets {
		jobs <- t
	}
	close(jobs)

	workerCount := 4
	if len(targets) < workerCount {
		workerCount = len(targets)
	}
	if workerCount < 1 {
		workerCount = 1
	}

	force := strings.TrimSpace(r.URL.Query().Get("force")) == "1"

	var wg sync.WaitGroup
	for wIdx := 0; wIdx < workerCount; wIdx++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tgt := range jobs {
				raw, rErr := os.ReadFile(tgt.recipePath)
				if rErr != nil {
					mu.Lock()
					failed++
					if len(errMsgs) < 20 {
						errMsgs = append(errMsgs, fmt.Sprintf("id=%d 读取配方失败: %v", tgt.contentID, rErr))
					}
					mu.Unlock()
					continue
				}
				var recipe map[string]any
				if uErr := json.Unmarshal(raw, &recipe); uErr != nil || recipe == nil {
					mu.Lock()
					failed++
					if len(errMsgs) < 20 {
						errMsgs = append(errMsgs, fmt.Sprintf("id=%d 解析配方失败: %v", tgt.contentID, uErr))
					}
					mu.Unlock()
					continue
				}
				if force {
					delete(recipe, "viewfinder_v2_checked")
				}
				didHeal, hErr := s.ensureJdRecipePhotographerAssetsWithForce(r.Context(), tgt.contentID, tgt.recipePath, recipe, force)
				mu.Lock()
				if hErr != nil {
					failed++
					if len(errMsgs) < 20 {
						errMsgs = append(errMsgs, fmt.Sprintf("id=%d 自愈失败: %v", tgt.contentID, hErr))
					}
				} else if didHeal {
					healed++
				} else {
					alreadyOK++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if errMsgs == nil {
		errMsgs = []string{}
	}
	writeOK(w, map[string]any{
		"total":      len(targets),
		"healed":     healed,
		"already_ok": alreadyOK,
		"failed":     failed,
		"errors":     errMsgs,
	})
}

func (s *Server) resolveJdLocalPathFromServeURL(contentID int64, rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" || s == nil || s.store == nil {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	pathPart := u
	if strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://") {
		parsed, err := url.Parse(u)
		if err != nil {
			return ""
		}
		pathPart = parsed.Path
	} else if qIdx := strings.IndexByte(pathPart, '?'); qIdx >= 0 {
		pathPart = pathPart[:qIdx]
	}

	for _, prefix := range []string{
		fmt.Sprintf("/api/jd/files/%d/", contentID),
		fmt.Sprintf("/api/jd/media/%d/", contentID),
	} {
		if strings.HasPrefix(pathPart, prefix) {
			rel := strings.TrimPrefix(pathPart, prefix)
			if unesc, err := url.PathUnescape(rel); err == nil {
				rel = unesc
			}
			cleanRel := filepath.Clean(filepath.FromSlash(strings.Trim(rel, "/")))
			if cleanRel == "." || cleanRel == "" || strings.HasPrefix(cleanRel, "..") {
				return ""
			}
			root := filepath.Clean(filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10)))
			full := filepath.Clean(filepath.Join(root, cleanRel))
			if strings.HasPrefix(full, root+string(filepath.Separator)) {
				return full
			}
			return ""
		}
	}
	const vaPrefix = "/api/jd/graphic/visual-assets/files/"
	if strings.HasPrefix(pathPart, vaPrefix) {
		rel := strings.TrimPrefix(pathPart, vaPrefix)
		if unesc, err := url.PathUnescape(rel); err == nil {
			rel = unesc
		}
		cleanRel := filepath.Clean(filepath.FromSlash(strings.Trim(rel, "/")))
		if cleanRel == "." || cleanRel == "" || strings.HasPrefix(cleanRel, "..") {
			return ""
		}
		root := filepath.Clean(s.store.JdVisualAssetsDir())
		full := filepath.Clean(filepath.Join(root, cleanRel))
		if strings.HasPrefix(full, root+string(filepath.Separator)) {
			return full
		}
	}
	return ""
}

func jdLocalFileExists(localPath string) bool {
	if localPath == "" {
		return false
	}
	st, err := os.Stat(localPath)
	return err == nil && !st.IsDir() && st.Size() > 0
}

func isJdComposedPreviewURL(rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	return strings.Contains(u, "/composed/") || strings.Contains(u, "/visual-assets/files/composed_preview/")
}

func (s *Server) sanitizeComposedRecipeURLMap(contentID int64, m map[string]any, keys ...string) {
	for _, k := range keys {
		raw, ok := m[k].(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || isHTTPURL(trimmed) || !isJdComposedPreviewURL(trimmed) {
			continue
		}
		localPath := s.resolveJdLocalPathFromServeURL(contentID, trimmed)
		if !jdLocalFileExists(localPath) {
			m[k] = ""
		}
	}
}

func (s *Server) resolveVisualAssetCloudURL(kindPrefix, uid, rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if isHTTPURL(trimmed) {
		return trimmed
	}
	if strings.TrimSpace(uid) != "" {
		if asset := s.lookupVisualAssetByAnyUID(kindPrefix, uid); asset != nil && isHTTPURL(asset.FileURL) {
			return strings.TrimSpace(asset.FileURL)
		}
	}
	if strings.HasPrefix(trimmed, "/api/jd/graphic/visual-assets/files/") {
		if lp := s.resolveJdLocalPathFromServeURL(0, trimmed); lp != "" {
			if asset, err := s.store.GetJdVisualAssetByLocalPath(lp); err == nil && asset != nil && isHTTPURL(asset.FileURL) {
				return strings.TrimSpace(asset.FileURL)
			}
		}
	}
	if kind := visualAssetKindFromPrefix(kindPrefix); kind != "" && trimmed != "" {
		if asset := s.lookupVisualAssetByServeURLStem(kind, trimmed); asset != nil && isHTTPURL(asset.FileURL) {
			return strings.TrimSpace(asset.FileURL)
		}
	}
	return trimmed
}

func (s *Server) upgradeVisualAssetMapFileURL(m map[string]any, kindPrefix string) {
	if m == nil {
		return
	}
	uid := firstNonEmptyRecipeStr(m["asset_uid"], m["assetUid"], m["id"])
	curURL := firstNonEmptyRecipeStr(m["fileUrl"], m["file_url"], m["url"])
	resolved := s.resolveVisualAssetCloudURL(kindPrefix, uid, curURL)
	if resolved != "" && resolved != curURL {
		if _, hasCamel := m["fileUrl"]; hasCamel || curURL == "" {
			m["fileUrl"] = resolved
		}
		if _, hasSnake := m["file_url"]; hasSnake {
			m["file_url"] = resolved
		}
		if _, hasPlain := m["url"]; hasPlain {
			m["url"] = resolved
		}
	}
}

func firstNonEmptyRecipeStr(vals ...any) string {
	for _, v := range vals {
		if sv, ok := v.(string); ok {
			if t := strings.TrimSpace(sv); t != "" {
				return t
			}
		}
	}
	return ""
}

// hydrateAndSanitizeJdRecipeMeta 在返回已落盘配方前，清理服务端已淘汰的 composed/ 中间图 404 链接，并将参考图路径刷新为云端 URL。
func (s *Server) hydrateAndSanitizeJdRecipeMeta(contentID int64, recipe map[string]any) {
	if s == nil || s.store == nil || len(recipe) == 0 {
		return
	}
	s.sanitizeComposedRecipeURLMap(
		contentID,
		recipe,
		"grid_master_url",
		"gridMasterUrl",
		"master_grid_url",
		"masterGridUrl",
		"four_grid_url",
		"fourGridUrl",
		"composed_pose_2x2_url",
		"composedPose2x2Url",
	)
	for _, mmKey := range []string{"multimodal_meta", "multimodalMeta"} {
		if mm, ok := recipe[mmKey].(map[string]any); ok {
			s.sanitizeComposedRecipeURLMap(
				contentID,
				mm,
				"grid_master_url",
				"gridMasterUrl",
				"master_grid_url",
				"masterGridUrl",
				"composed_pose_2x2_url",
				"composedPose2x2Url",
			)
		}
	}
	prodMode := strings.ToLower(firstNonEmptyRecipeStr(recipe["product_mode"], recipe["productMode"]))
	bodyZone := strings.ToLower(firstNonEmptyRecipeStr(recipe["body_zone"], recipe["bodyZone"]))
	isObject := prodMode == "object" || bodyZone == "object"
	setSnakeAndOptionalCamel := func(target map[string]any, snakeKey, camelKey, val string) {
		target[snakeKey] = val
		if _, hasCamel := target[camelKey]; hasCamel {
			target[camelKey] = val
		}
	}
	if rawShots, ok := recipe["shots_plan"].([]any); ok {
		for idx, item := range rawShots {
			sm, ok2 := item.(map[string]any)
			if !ok2 {
				continue
			}
			shotIdx := idx + 1
			if v, okNum := sm["shot_index"].(float64); okNum && int(v) > 0 {
				shotIdx = int(v)
			}
			shotLabel := firstNonEmptyRecipeStr(sm["shot_label"], sm["shotLabel"])
			curScale := strings.ToUpper(firstNonEmptyRecipeStr(sm["shot_scale"], sm["shotScale"]))
			scaleNormalized := false
			if isObject {
				if expScale := expectedObjectShotScale(shotIdx, shotLabel); expScale != "" && curScale != expScale {
					curScale = expScale
					setSnakeAndOptionalCamel(sm, "shot_scale", "shotScale", curScale)
					scaleNormalized = true
				}
			} else if curScale == "" {
				wearableScales := []string{"FULL_BODY", "THREE_QUARTER", "CHEST_HALF", "MACRO_DETAIL"}
				curScale = wearableScales[(shotIdx-1)%len(wearableScales)]
				setSnakeAndOptionalCamel(sm, "shot_scale", "shotScale", curScale)
				scaleNormalized = true
			}
			defZoom, defFocal, defComp := defaultPhotographerZoomByScale(curScale)
			if scaleNormalized || firstNonEmptyRecipeStr(sm["zoom_factor"], sm["zoomFactor"]) == "" {
				setSnakeAndOptionalCamel(sm, "zoom_factor", "zoomFactor", defZoom)
			}
			if scaleNormalized || firstNonEmptyRecipeStr(sm["focal_equiv"], sm["focalEquiv"]) == "" {
				setSnakeAndOptionalCamel(sm, "focal_equiv", "focalEquiv", defFocal)
			}
			if scaleNormalized || firstNonEmptyRecipeStr(sm["composition_rule"], sm["compositionRule"]) == "" {
				setSnakeAndOptionalCamel(sm, "composition_rule", "compositionRule", defComp)
			}
			s.sanitizeComposedRecipeURLMap(
				contentID,
				sm,
				"viewfinder_url",
				"viewfinderUrl",
				"recomposed_pose_url",
				"recomposedPoseUrl",
				"zoomed_env_url",
				"zoomedEnvUrl",
			)
			poseUID := firstNonEmptyRecipeStr(sm["pose_uid"], sm["poseUid"])
			poseURL := firstNonEmptyRecipeStr(sm["pose_url"], sm["poseUrl"])
			if resolvedPose := s.resolveVisualAssetCloudURL("pose", poseUID, poseURL); resolvedPose != "" && resolvedPose != poseURL {
				sm["pose_url"] = resolvedPose
				if _, hasCamel := sm["poseUrl"]; hasCamel {
					sm["poseUrl"] = resolvedPose
				}
			}
			envUID := firstNonEmptyRecipeStr(sm["env_uid"], sm["envUid"])
			envURL := firstNonEmptyRecipeStr(sm["env_url"], sm["envUrl"])
			if resolvedEnv := s.resolveVisualAssetCloudURL("env", envUID, envURL); resolvedEnv != "" && resolvedEnv != envURL {
				sm["env_url"] = resolvedEnv
				if _, hasCamel := sm["envUrl"]; hasCamel {
					sm["envUrl"] = resolvedEnv
				}
			}
		}
	}
	if sel, ok := recipe["selected_assets"].(map[string]any); ok {
		if es, ok2 := sel["env_sheet"].(map[string]any); ok2 {
			s.upgradeVisualAssetMapFileURL(es, "env")
		}
		for _, listKey := range []string{"env_sheets", "env_group_views"} {
			if arr, ok2 := sel[listKey].([]any); ok2 {
				for _, el := range arr {
					if em, ok3 := el.(map[string]any); ok3 {
						s.upgradeVisualAssetMapFileURL(em, "env")
					}
				}
			}
		}
		if arr, ok2 := sel["poses"].([]any); ok2 {
			for _, el := range arr {
				if pm, ok3 := el.(map[string]any); ok3 {
					s.upgradeVisualAssetMapFileURL(pm, "pose")
				}
			}
		}
		if pc, ok2 := sel["persona_card"].(map[string]any); ok2 {
			s.upgradeVisualAssetMapFileURL(pc, "persona")
		}
		if cc, ok2 := sel["color_card"].(map[string]any); ok2 {
			s.upgradeVisualAssetMapFileURL(cc, "color")
		}
		envUID := firstNonEmptyRecipeStr(sel["env_uid"])
		if envUID == "" {
			if es, ok2 := sel["env_sheet"].(map[string]any); ok2 {
				envUID = firstNonEmptyRecipeStr(es["asset_uid"], es["assetUid"])
			}
		}
		envURL := firstNonEmptyRecipeStr(sel["env_url"])
		if resolvedEnv := s.resolveVisualAssetCloudURL("env", envUID, envURL); resolvedEnv != "" && resolvedEnv != envURL {
			sel["env_url"] = resolvedEnv
		}
		var poseUIDs []string
		if rawUIDs, ok2 := sel["pose_uids"].([]any); ok2 {
			for _, v := range rawUIDs {
				if sv, ok3 := v.(string); ok3 {
					poseUIDs = append(poseUIDs, strings.TrimSpace(sv))
				} else {
					poseUIDs = append(poseUIDs, "")
				}
			}
		}
		if rawURLs, ok2 := sel["pose_urls"].([]any); ok2 {
			for idx, v := range rawURLs {
				sv, _ := v.(string)
				uid := ""
				if idx < len(poseUIDs) {
					uid = poseUIDs[idx]
				}
				if resolved := s.resolveVisualAssetCloudURL("pose", uid, sv); resolved != "" && resolved != sv {
					rawURLs[idx] = resolved
				}
			}
		}
	}
	upgradeLegacyJdGrid3RefPromptInRecipe(recipe)
}

var legacyGridHigherPicRe = regexp.MustCompile(`(?:<Picture\s*|@图)[4-9]>?`)

// upgradeLegacyJdGrid3RefPromptInRecipe 将历史落盘配方中旧版 3-ref 四宫格 Prompt（@图2 拼合线稿 + @图3 拼合空镜）无损升级为 1～9 独立序号映射，确保按左上/右上/左下/右下精准展示与对齐。
func upgradeLegacyJdGrid3RefPromptInRecipe(recipe map[string]any) {
	if len(recipe) == 0 {
		return
	}
	rawShots, ok := recipe["shots_plan"].([]any)
	if !ok || len(rawShots) < 4 {
		return
	}
	has4Poses := true
	hasEnv := false
	for i := 0; i < 4; i++ {
		sm, ok2 := rawShots[i].(map[string]any)
		if !ok2 {
			has4Poses = false
			break
		}
		if firstNonEmptyRecipeStr(sm["recomposed_pose_url"], sm["recomposedPoseUrl"], sm["pose_url"], sm["poseUrl"]) == "" {
			has4Poses = false
		}
		if firstNonEmptyRecipeStr(sm["zoomed_env_url"], sm["zoomedEnvUrl"], sm["env_url"], sm["envUrl"]) != "" {
			hasEnv = true
		}
	}
	if !has4Poses && !hasEnv {
		return
	}

	upgradeText := func(src string) string {
		trimmed := strings.TrimSpace(src)
		if trimmed == "" || legacyGridHigherPicRe.MatchString(trimmed) {
			return src
		}
		if !strings.Contains(trimmed, "@图2") && !strings.Contains(trimmed, "<Picture 2>") {
			return src
		}
		out := strings.ReplaceAll(trimmed, "<Picture 1>", "@图1")
		out = strings.ReplaceAll(out, "<Picture 2>", "@图2")
		out = strings.ReplaceAll(out, "<Picture 3>", "@图3")

		if has4Poses && hasEnv {
			out = strings.ReplaceAll(out,
				"@图2 为 2×2 四象限动作骨骼与三分构图导引（四象限分别锁死对应格子的全身/半身画幅占比与四肢骨骼姿态，成片绝不保留黑线条或取景框）",
				"@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立构图与动作线稿（分别锁死对应格子的画幅占比与姿态构图，成片绝不保留黑线条或取景框）",
			)
			out = strings.ReplaceAll(out,
				"@图3 为同一真实地点的 2×2 四视角纯净户外空镜（四象限分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）",
				"@图6、@图7、@图8、@图9 依次对应左上格、右上格、左下格、右下格的 4 张独立实景纯净空镜（分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）",
			)
			out = strings.ReplaceAll(out, "严格对齐@图3（", "严格对齐 @图6～@图9（")
			out = strings.ReplaceAll(out,
				"四格分镜严格对应 @图2 与 @图3 的四个象限位置（100% 满幅铺满至格子最边缘）：",
				"四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应线稿（@图2～@图5）与实景空镜（@图6～@图9），100% 满幅铺满至格子最边缘：",
			)
			quadShorts := [4]string{"左上", "右上", "左下", "右下"}
			quadHeaders := [4]string{"1. 左上格", "2. 右上格", "3. 左下格", "4. 右下格"}
			lines := strings.Split(out, "\n")
			for li, line := range lines {
				for qi := 0; qi < 4; qi++ {
					if strings.HasPrefix(line, quadHeaders[qi]) {
						line = strings.ReplaceAll(line, "@图2 对应象限骨架", fmt.Sprintf("@图%d（%s线稿）构图骨架", 2+qi, quadShorts[qi]))
						line = strings.ReplaceAll(line, "@图3 对应象限背景", fmt.Sprintf("@图%d（%s空镜）实景背景", 6+qi, quadShorts[qi]))
						lines[li] = line
						break
					}
				}
			}
			out = strings.Join(lines, "\n")
		} else if has4Poses {
			out = strings.ReplaceAll(out,
				"@图2 为 2×2 四象限动作骨骼与三分构图导引（四象限分别锁死对应格子的全身/半身画幅占比与四肢骨骼姿态，成片绝不保留黑线条或取景框）",
				"@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立构图与动作线稿（分别锁死对应格子的画幅占比与姿态构图，成片绝不保留黑线条或取景框）",
			)
			out = strings.ReplaceAll(out,
				"四格分镜严格对应 @图2 的四个象限位置（100% 满幅铺满至格子最边缘）：",
				"四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应线稿（@图2～@图5），100% 满幅铺满至格子最边缘：",
			)
			quadShorts := [4]string{"左上", "右上", "左下", "右下"}
			quadHeaders := [4]string{"1. 左上格", "2. 右上格", "3. 左下格", "4. 右下格"}
			lines := strings.Split(out, "\n")
			for li, line := range lines {
				for qi := 0; qi < 4; qi++ {
					if strings.HasPrefix(line, quadHeaders[qi]) {
						lines[li] = strings.ReplaceAll(line, "@图2 对应象限骨架", fmt.Sprintf("@图%d（%s线稿）构图骨架", 2+qi, quadShorts[qi]))
						break
					}
				}
			}
			out = strings.Join(lines, "\n")
		} else if hasEnv {
			out = strings.ReplaceAll(out,
				"@图2 为同一真实地点的 2×2 四视角纯净户外空镜（四象限分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）",
				"@图2、@图3、@图4、@图5 依次对应左上格、右上格、左下格、右下格的 4 张独立实景纯净空镜（分别对齐对应格子的实景地形透视、背景材质与自然光线方向，严禁出现白边文字）",
			)
			out = strings.ReplaceAll(out, "严格对齐@图2（", "严格对齐 @图2～@图5（")
			out = strings.ReplaceAll(out,
				"四格分镜严格对应 @图2 的四个象限背景位置（100% 满幅铺满至格子最边缘）：",
				"四格分镜严格按【左上 → 右上 → 左下 → 右下】顺序逐格一对一锁定对应实景空镜（@图2～@图5），100% 满幅铺满至格子最边缘：",
			)
			quadShorts := [4]string{"左上", "右上", "左下", "右下"}
			quadHeaders := [4]string{"1. 左上格", "2. 右上格", "3. 左下格", "4. 右下格"}
			lines := strings.Split(out, "\n")
			for li, line := range lines {
				for qi := 0; qi < 4; qi++ {
					if strings.HasPrefix(line, quadHeaders[qi]) {
						lines[li] = strings.ReplaceAll(line, "@图2 对应象限背景", fmt.Sprintf("@图%d（%s空镜）实景背景", 2+qi, quadShorts[qi]))
						break
					}
				}
			}
			out = strings.Join(lines, "\n")
		}
		return out
	}

	for _, gpKey := range []string{"grid_prompt", "gridPrompt"} {
		if rawGP, okGP := recipe[gpKey].(string); okGP && rawGP != "" {
			recipe[gpKey] = upgradeText(rawGP)
		}
	}
	for _, rmKey := range []string{"route_mode", "routeMode"} {
		if rm, okRM := recipe[rmKey].(string); okRM {
			if rm == "wearable-3ref" && has4Poses && hasEnv {
				recipe[rmKey] = "wearable-9ref"
			} else if rm == "object-3ref" && has4Poses && hasEnv {
				recipe[rmKey] = "object-9ref"
			}
		}
	}
}

func jdImportTemplateKind(bizType string) (string, string) {
	if bizType == "video" {
		return "jd_video", "JD_VIDEO_IMPORT"
	}
	return "jd_graphic", "JD_GRAPHIC_IMPORT"
}

func (s *Server) handleJdTemplateXlsx(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, tplKind := jdImportTemplateKind(bizType)
	data, fname, err := s.store.BuildBizTemplateWorkbookBytes(bizLine, tplKind)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
	_, _ = w.Write(data)
}

func (s *Server) handleJdImportXlsx(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请选择需要导入的 Excel 文件")
		return
	}
	defer file.Close()

	rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	xl, err := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{UnzipSizeLimit: MaxXlsxUnzipBytes})
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取 Excel 文件失败，请使用标准 .xlsx 模板")
		return
	}
	defer xl.Close()
	filename := hdr.Filename

	sheets := xl.GetSheetList()
	if len(sheets) == 0 {
		writeErr(w, http.StatusBadRequest, "Excel 工作簿为空")
		return
	}
	rows, err := xl.GetRows(sheets[0])
	if err != nil || len(rows) <= 1 {
		writeErr(w, http.StatusBadRequest, "未读取到有效数据行")
		return
	}

	uid, orgID, orgName, uploaderName, _ := s.actorOrgScope(r)
	bizLine, tplKind := jdImportTemplateKind(bizType)
	pos, tplMatched := s.store.MapBizRowByTemplate(bizLine, tplKind, rows[0])

	cellAt := func(row []string, fieldIdx int, fallbackIdx int) string {
		colIdx := fallbackIdx
		if tplMatched && fieldIdx >= 0 && fieldIdx < len(pos) {
			colIdx = pos[fieldIdx]
		}
		if colIdx >= 0 && colIdx < len(row) {
			return strings.TrimSpace(row[colIdx])
		}
		return ""
	}

	rules, _ := s.store.GetBizRuleConfig(bizLine)
	imported := 0
	skipped := 0
	duplicates := 0
	for _, row := range rows[1:] {
		title := cellAt(row, 5, 5)
		if title == "" {
			skipped++
			continue
		}
		item := model.JdContentItem{
			BizType:      bizType,
			SkuID:        cellAt(row, 0, 0),
			ProductName:  cellAt(row, 1, 1),
			ProductURL:   cellAt(row, 2, 2),
			Category:     cellAt(row, 3, 3),
			Channel:      cellAt(row, 4, 4),
			Title:        title,
			BodyText:     cellAt(row, 6, 6),
			UploaderID:   uid,
			UploaderName: uploaderName,
			OrgID:        orgID,
			OrgName:      orgName,
			AuditStatus:  "pending",
		}
		if bizType == "video" {
			dur, _ := strconv.Atoi(cellAt(row, 7, 7))
			item.DurationSec = dur
			item.AspectRatio = cellAt(row, 8, 8)
		}
		if rules.EnableDatabankDedup {
			if dup, _ := s.store.CheckBizDatabankSubmission(bizLine, item.SkuID, item.Title, item.ProductName, item.OnlineContentID, item.ProductURL); dup {
				duplicates++
				skipped++
				continue
			}
		}
		if errMsg := s.validateJdRules(bizLine, item, 0, false, false); errMsg != "" {
			skipped++
			continue
		}
		if _, err := s.store.SaveJdContent(item); err != nil {
			skipped++
			continue
		}
		imported++
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, uploaderName, "Excel 批量导入", filename, fmt.Sprintf("成功 %d 条，跳过 %d 条（其中底库查重 %d 条）", imported, skipped, duplicates))
	writeOK(w, map[string]int{"imported": imported, "skipped": skipped, "duplicates": duplicates})
}

type jdExportXlsxFilterReq struct {
	SkuPoolIDs  []int64 `json:"skuPoolIds"`
	AuditStatus string  `json:"auditStatus"`
	Online      string  `json:"online"`
	Channel     string  `json:"channel"`
	Keyword     string  `json:"keyword"`
	StartDate   string  `json:"startDate"`
	EndDate     string  `json:"endDate"`
	CatL1       string  `json:"catL1"`
	CatL2       string  `json:"catL2"`
	CatL3       string  `json:"catL3"`
	MaxCount    int     `json:"maxCount"`
}

func parseJdExportXlsxFilter(r *http.Request) jdExportXlsxFilterReq {
	q := r.URL.Query()
	req := jdExportXlsxFilterReq{
		AuditStatus: strings.TrimSpace(q.Get("auditStatus")),
		Online:      strings.TrimSpace(q.Get("online")),
		Channel:     strings.TrimSpace(q.Get("channel")),
		Keyword:     strings.TrimSpace(q.Get("keyword")),
		StartDate:   strings.TrimSpace(q.Get("startDate")),
		EndDate:     strings.TrimSpace(q.Get("endDate")),
		CatL1:       strings.TrimSpace(q.Get("catL1")),
		CatL2:       strings.TrimSpace(q.Get("catL2")),
		CatL3:       strings.TrimSpace(q.Get("catL3")),
	}
	if mc, err := strconv.Atoi(strings.TrimSpace(q.Get("maxCount"))); err == nil && mc > 0 {
		req.MaxCount = mc
	}
	if rawIDs := strings.TrimSpace(q.Get("skuPoolIds")); rawIDs != "" {
		for _, part := range strings.Split(rawIDs, ",") {
			if id, pErr := strconv.ParseInt(strings.TrimSpace(part), 10, 64); pErr == nil && id > 0 {
				req.SkuPoolIDs = append(req.SkuPoolIDs, id)
			}
		}
	}
	if r.Method == http.MethodPost {
		var body jdExportXlsxFilterReq
		if decodeJSON(r, &body) == nil {
			if len(body.SkuPoolIDs) > 0 {
				req.SkuPoolIDs = append(req.SkuPoolIDs, body.SkuPoolIDs...)
			}
			if strings.TrimSpace(body.AuditStatus) != "" {
				req.AuditStatus = strings.TrimSpace(body.AuditStatus)
			}
			if strings.TrimSpace(body.Online) != "" {
				req.Online = strings.TrimSpace(body.Online)
			}
			if strings.TrimSpace(body.Channel) != "" {
				req.Channel = strings.TrimSpace(body.Channel)
			}
			if strings.TrimSpace(body.Keyword) != "" {
				req.Keyword = strings.TrimSpace(body.Keyword)
			}
			if strings.TrimSpace(body.StartDate) != "" {
				req.StartDate = strings.TrimSpace(body.StartDate)
			}
			if strings.TrimSpace(body.EndDate) != "" {
				req.EndDate = strings.TrimSpace(body.EndDate)
			}
			if strings.TrimSpace(body.CatL1) != "" {
				req.CatL1 = strings.TrimSpace(body.CatL1)
			}
			if strings.TrimSpace(body.CatL2) != "" {
				req.CatL2 = strings.TrimSpace(body.CatL2)
			}
			if strings.TrimSpace(body.CatL3) != "" {
				req.CatL3 = strings.TrimSpace(body.CatL3)
			}
			if body.MaxCount > 0 {
				req.MaxCount = body.MaxCount
			}
		}
	}
	if strings.EqualFold(req.CatL1, "ALL") {
		req.CatL1 = ""
	}
	if strings.EqualFold(req.CatL2, "ALL") {
		req.CatL2 = ""
	}
	if strings.EqualFold(req.CatL3, "ALL") {
		req.CatL3 = ""
	}
	return req
}

func (s *Server) filterJdExportItems(bizType string, orgID int64, list []model.JdContentItem, req jdExportXlsxFilterReq) ([]model.JdContentItem, error) {
	hasSkuFilter := len(req.SkuPoolIDs) > 0 ||
		req.StartDate != "" ||
		req.EndDate != "" ||
		req.CatL1 != "" ||
		req.CatL2 != "" ||
		req.CatL3 != "" ||
		req.MaxCount > 0
	if !hasSkuFilter {
		return list, nil
	}

	skuList, err := s.store.ListJdSkuPoolRangeByBiz(store.NormalizeJdSkuBizType(bizType), orgID, "", "", "", "", "", "", "", "", "", "", 0)
	if err != nil {
		return nil, err
	}
	skuByID := make(map[int64]model.JdSkuPoolItem, len(skuList))
	skuByCode := make(map[string]model.JdSkuPoolItem, len(skuList))
	for _, sk := range skuList {
		skuByID[sk.ID] = sk
		if code := strings.TrimSpace(sk.SkuID); code != "" {
			if _, exists := skuByCode[code]; !exists {
				skuByCode[code] = sk
			}
		}
	}

	selectedIDs := make(map[int64]bool, len(req.SkuPoolIDs))
	selectedSkuCodes := make(map[string][]string)
	for _, id := range req.SkuPoolIDs {
		if id <= 0 {
			continue
		}
		selectedIDs[id] = true
		if sk, ok := skuByID[id]; ok {
			if code := strings.TrimSpace(sk.SkuID); code != "" {
				selectedSkuCodes[code] = append(selectedSkuCodes[code], strings.TrimSpace(sk.AssignDate))
			}
		}
	}

	resolveSku := func(it model.JdContentItem) (model.JdSkuPoolItem, bool) {
		if it.SkuPoolID > 0 {
			if sk, ok := skuByID[it.SkuPoolID]; ok {
				return sk, true
			}
		}
		if code := strings.TrimSpace(it.SkuID); code != "" {
			if sk, ok := skuByCode[code]; ok {
				return sk, true
			}
		}
		return model.JdSkuPoolItem{}, false
	}

	filtered := make([]model.JdContentItem, 0, len(list))
	for _, it := range list {
		sk, hasSku := resolveSku(it)
		if len(selectedIDs) > 0 {
			matchedID := it.SkuPoolID > 0 && selectedIDs[it.SkuPoolID]
			if !matchedID && it.SkuPoolID == 0 {
				if dates, ok := selectedSkuCodes[strings.TrimSpace(it.SkuID)]; ok {
					itemDate := strings.TrimSpace(it.AssignDate)
					for _, sd := range dates {
						if itemDate == "" || sd == "" || itemDate == sd {
							matchedID = true
							break
						}
					}
				}
			}
			if !matchedID {
				continue
			}
		}

		effDate := strings.TrimSpace(it.AssignDate)
		if effDate == "" && hasSku {
			effDate = strings.TrimSpace(sk.AssignDate)
		}
		if req.StartDate != "" && (effDate == "" || effDate < req.StartDate) {
			continue
		}
		if req.EndDate != "" && (effDate == "" || effDate > req.EndDate) {
			continue
		}

		if req.CatL1 != "" {
			if hasSku {
				if !strings.EqualFold(strings.TrimSpace(sk.CatL1), req.CatL1) {
					continue
				}
			} else if !strings.EqualFold(strings.TrimSpace(it.Category), req.CatL1) {
				continue
			}
		}
		if req.CatL2 != "" && (!hasSku || !strings.EqualFold(strings.TrimSpace(sk.CatL2), req.CatL2)) {
			continue
		}
		if req.CatL3 != "" && (!hasSku || !strings.EqualFold(strings.TrimSpace(sk.CatL3), req.CatL3)) {
			continue
		}
		if req.MaxCount > 0 && (!hasSku || store.ClampJdMaxCount(sk.MaxCount) != req.MaxCount) {
			continue
		}
		filtered = append(filtered, it)
	}
	return filtered, nil
}

// buildJdExportWorkbook 构建京东内容导出工作簿；后续接入客户正式表格模板时直接替换此函数内表头与样式映射即可。
func buildJdExportWorkbook(bizType string, list []model.JdContentItem) (*excelize.File, error) {
	f := excelize.NewFile()
	sheet := "京东内容台账"
	f.SetSheetName("Sheet1", sheet)

	var headers []string
	if bizType == "video" {
		headers = []string{"内容编号", "京东SKU", "槽位", "归属日期", "商品名称", "一级类目", "投放阵地", "短视频标题", "分镜与口播脚本", "时长(秒)", "画面比例", "媒体文件数", "媒体云端链接", "提报运营", "质检状态", "质检意见", "质检人", "外投状态", "线上内容ID", "更新时间"}
	} else {
		headers = []string{"内容编号", "京东SKU", "槽位", "归属日期", "商品名称", "一级类目", "投放阵地", "种草标题", "种草正文", "图片张数", "媒体云端链接", "提报运营", "质检状态", "质检意见", "质检人", "外投状态", "线上内容ID", "更新时间"}
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}

	auditLabel := func(st string) string {
		switch st {
		case "approved":
			return "质检通过"
		case "rejected":
			return "已驳回"
		default:
			return "待质检"
		}
	}

	formatMediaLinks := func(it model.JdContentItem) string {
		links := make([]string, 0, len(it.MediaFiles)+1)
		seen := make(map[string]bool)
		for _, mf := range it.MediaFiles {
			u := strings.TrimSpace(mf.URL)
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			lbl := strings.TrimSpace(mf.StoredName)
			if lbl == "" {
				lbl = strings.TrimSpace(mf.Name)
			}
			if lbl != "" {
				links = append(links, lbl+": "+u)
			} else {
				links = append(links, u)
			}
		}
		if cov := strings.TrimSpace(it.CoverURL); cov != "" && !seen[cov] {
			links = append(links, "cover: "+cov)
		}
		return strings.Join(links, "\n")
	}

	for rowIdx, it := range list {
		rNum := rowIdx + 2
		onlineStr := "未上线"
		if it.PublishedOnline {
			onlineStr = "已外投上线"
		}
		updatedStr := ""
		if it.UpdatedAt > 0 {
			updatedStr = time.UnixMilli(it.UpdatedAt).Format("2006-01-02 15:04")
		}
		slotStr := ""
		if it.SlotIndex > 0 {
			slotStr = fmt.Sprintf("#%d", it.SlotIndex)
		}
		mediaLinksStr := formatMediaLinks(it)
		var vals []interface{}
		if bizType == "video" {
			vals = []interface{}{
				it.ItemCode, it.SkuID, slotStr, it.AssignDate, it.ProductName, it.Category, it.Channel,
				it.Title, it.BodyText, it.DurationSec, it.AspectRatio, it.MediaCount, mediaLinksStr,
				it.UploaderName, auditLabel(it.AuditStatus), it.AuditNote, it.AuditorName,
				onlineStr, it.OnlineContentID, updatedStr,
			}
		} else {
			exportTitle := strings.TrimSpace(it.Title)
			exportBody := cleanJdGraphicExportBody(it.BodyText)
			vals = []interface{}{
				it.ItemCode, it.SkuID, slotStr, it.AssignDate, it.ProductName, it.Category, it.Channel,
				exportTitle, exportBody, it.MediaCount, mediaLinksStr,
				it.UploaderName, auditLabel(it.AuditStatus), it.AuditNote, it.AuditorName,
				onlineStr, it.OnlineContentID, updatedStr,
			}
		}
		for colIdx, val := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, rNum)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}
	_ = f.SetColWidth(sheet, "A", "T", 18)
	if bizType == "video" {
		_ = f.SetColWidth(sheet, "M", "M", 44)
	} else {
		_ = f.SetColWidth(sheet, "K", "K", 44)
	}
	return f, nil
}

func (s *Server) handleJdExportXlsx(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	req := parseJdExportXlsxFilter(r)
	list, err := s.store.ListJdContentsScoped(
		bizType,
		req.AuditStatus,
		req.Online,
		req.Channel,
		req.Keyword,
		orgID,
		0,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询导出数据失败")
		return
	}
	list, err = s.filterJdExportItems(bizType, orgID, list, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "筛选导出数据失败")
		return
	}

	f, err := buildJdExportWorkbook(bizType, list)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "构建导出表格失败")
		return
	}
	defer f.Close()

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		writeErr(w, http.StatusInternalServerError, "导出 Excel 失败")
		return
	}
	fname := fmt.Sprintf("jd-%s-export.xlsx", bizType)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
	_, _ = w.Write(buf.Bytes())
}

func sanitizeZipEntrySegment(s string) string {
	s = strings.TrimSpace(s)
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_", "\r", "", "\n", "")
	s = strings.TrimSpace(replacer.Replace(s))
	if len([]rune(s)) > 48 {
		s = string([]rune(s)[:48])
	}
	return s
}

func (s *Server) handleJdExportSelectedZip(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	q := r.URL.Query()
	var reqIDs []int64
	if rawIDs := strings.TrimSpace(q.Get("ids")); rawIDs != "" {
		for _, part := range strings.Split(rawIDs, ",") {
			if id, pErr := strconv.ParseInt(strings.TrimSpace(part), 10, 64); pErr == nil && id > 0 {
				reqIDs = append(reqIDs, id)
			}
		}
	}
	if r.Method == http.MethodPost {
		var body struct {
			IDs []int64 `json:"ids"`
		}
		if decodeJSON(r, &body) == nil && len(body.IDs) > 0 {
			reqIDs = append(reqIDs, body.IDs...)
		}
	}

	auditStatus := strings.TrimSpace(q.Get("auditStatus"))
	if len(reqIDs) == 0 && auditStatus == "" {
		auditStatus = "approved"
	}
	list, err := s.store.ListJdContentsScoped(
		bizType,
		auditStatus,
		strings.TrimSpace(q.Get("online")),
		strings.TrimSpace(q.Get("channel")),
		strings.TrimSpace(q.Get("keyword")),
		orgID,
		0,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询打包内容失败")
		return
	}
	var targets []model.JdContentItem
	if len(reqIDs) > 0 {
		idSet := make(map[int64]bool, len(reqIDs))
		for _, id := range reqIDs {
			idSet[id] = true
		}
		if auditStatus != "" {
			allScoped, lErr := s.store.ListJdContentsScoped(bizType, "", "", "", "", orgID, 0)
			if lErr == nil {
				list = allScoped
			}
		}
		for _, it := range list {
			if idSet[it.ID] {
				targets = append(targets, it)
			}
		}
	} else {
		targets = list
	}
	if len(targets) == 0 {
		writeErr(w, http.StatusBadRequest, "当前没有可打包下载的成片内容")
		return
	}
	if len(targets) > 100 {
		targets = targets[:100]
	}

	fname := fmt.Sprintf("jd-%s-deliverables.zip", bizType)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", formatContentDisposition("attachment", fname, "jd-deliverables.zip"))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	zw := zip.NewWriter(w)
	usedFolders := make(map[string]int, len(targets))
	maxTotalBytes := jdZipExportMaxTotalBytes
	if maxTotalBytes <= 0 {
		maxTotalBytes = 1 << 30
	}
	var totalExportedBytes int64
	limitReached := false
	streamBroken := false

	for _, it := range targets {
		if r.Context().Err() != nil || streamBroken {
			break
		}
		baseName := fmt.Sprintf("%s_%s_槽位%d_%s",
			sanitizeZipEntrySegment(it.ItemCode),
			sanitizeZipEntrySegment(it.SkuID),
			it.SlotIndex,
			sanitizeZipEntrySegment(it.Title),
		)
		baseName = strings.Trim(baseName, "_")
		if baseName == "" {
			baseName = fmt.Sprintf("jd_%s_%d", bizType, it.ID)
		}
		usedFolders[baseName]++
		folder := baseName
		if usedFolders[baseName] > 1 {
			folder = fmt.Sprintf("%s(%d)", baseName, usedFolders[baseName])
		}

		exportTitle := strings.TrimSpace(it.Title)
		exportBody := it.BodyText
		if bizType == "graphic" {
			exportBody = cleanJdGraphicExportBody(it.BodyText)
		}
		copyTxt := fmt.Sprintf("内容编号：%s\n京东SKU：%s\n槽位：#%d\n归属日期：%s\n商品名称：%s\n类目：%s\n标题：%s\n正文/口播：\n%s\n",
			it.ItemCode, it.SkuID, it.SlotIndex, it.AssignDate, it.ProductName, it.Category, exportTitle, exportBody)
		if fw, fErr := zw.Create(folder + "/文案.txt"); fErr != nil {
			streamBroken = true
			break
		} else if _, wErr := fw.Write([]byte(copyTxt)); wErr != nil {
			streamBroken = true
			break
		} else if flushErr := zw.Flush(); flushErr != nil {
			streamBroken = true
			break
		}

		itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(it.ID, 10))
		seenEntryName := make(map[string]bool)
		var failedFiles []string

		streamLocalFileToZip := func(localPath, entryName, rawURL string) (handled bool) {
			if r.Context().Err() != nil || streamBroken {
				return true
			}
			f, oErr := os.Open(localPath)
			if oErr != nil {
				return false
			}
			defer f.Close()
			st, sErr := f.Stat()
			if sErr != nil || st.IsDir() || st.Size() <= 0 {
				return false
			}
			headBuf := make([]byte, 512)
			n, rErr := io.ReadFull(f, headBuf)
			if rErr != nil && !errors.Is(rErr, io.EOF) && !errors.Is(rErr, io.ErrUnexpectedEOF) {
				failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): 读取本地文件失败", entryName, rawURL))
				return true
			}
			head := headBuf[:n]
			if err := validateJdExportEntryPayload(entryName, head); err != nil {
				failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): %s", entryName, rawURL, err.Error()))
				return true
			}
			if limitReached || totalExportedBytes >= maxTotalBytes || totalExportedBytes+st.Size() > maxTotalBytes {
				limitReached = true
				failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): 超出单次导出总大小上限", entryName, rawURL))
				return true
			}
			fw, cErr := zw.Create(folder + "/" + entryName)
			if cErr != nil {
				streamBroken = true
				return true
			}
			nw, wErr := fw.Write(head)
			totalExportedBytes += int64(nw)
			if wErr != nil {
				streamBroken = true
				return true
			}
			remain := maxTotalBytes - totalExportedBytes
			if remain > 0 {
				copied, copyErr := io.Copy(fw, io.LimitReader(f, remain))
				totalExportedBytes += copied
				if copyErr != nil {
					streamBroken = true
					return true
				}
			}
			if flushErr := zw.Flush(); flushErr != nil {
				streamBroken = true
			}
			return true
		}

		appendMediaEntry := func(entryName string, rawURL string, storedName string) {
			if r.Context().Err() != nil || streamBroken {
				return
			}
			name := sanitizeZipEntrySegment(entryName)
			if name == "" {
				name = sanitizeZipEntrySegment(storedName)
			}
			if name == "" {
				name = "media.bin"
			}
			if seenEntryName[name] {
				return
			}
			seenEntryName[name] = true

			if storedName != "" {
				localPath := filepath.Join(itemDir, filepath.Base(storedName))
				if streamLocalFileToZip(localPath, name, rawURL) {
					return
				}
			}
			trimmedURL := strings.TrimSpace(rawURL)
			if trimmedURL == "" {
				failedFiles = append(failedFiles, fmt.Sprintf("%s (%s)", name, rawURL))
				return
			}
			if isHTTPURL(trimmedURL) {
				if limitReached || totalExportedBytes >= maxTotalBytes {
					limitReached = true
					failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): 超出单次导出总大小上限", name, rawURL))
					return
				}
				b, fErr := s.fetchJdExportObjectBytes(r.Context(), s.resolveManagedObjectKeyFromURL(trimmedURL), trimmedURL, name)
				if fErr != nil || len(b) == 0 {
					reason := "拉取失败"
					if fErr != nil {
						reason = fErr.Error()
					}
					failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): %s", name, rawURL, reason))
					return
				}
				if vErr := validateJdExportEntryPayload(name, b); vErr != nil {
					failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): %s", name, rawURL, vErr.Error()))
					return
				}
				if totalExportedBytes+int64(len(b)) > maxTotalBytes {
					limitReached = true
					failedFiles = append(failedFiles, fmt.Sprintf("%s (%s): 超出单次导出总大小上限", name, rawURL))
					return
				}
				fw, cErr := zw.Create(folder + "/" + name)
				if cErr != nil {
					streamBroken = true
					return
				}
				nw, wErr := fw.Write(b)
				totalExportedBytes += int64(nw)
				if wErr != nil {
					streamBroken = true
					return
				}
				if flushErr := zw.Flush(); flushErr != nil {
					streamBroken = true
				}
				return
			}
			cleanPath := strings.SplitN(trimmedURL, "?", 2)[0]
			localCandidate := filepath.Join(itemDir, filepath.Base(cleanPath))
			if streamLocalFileToZip(localCandidate, name, rawURL) {
				return
			}
			failedFiles = append(failedFiles, fmt.Sprintf("%s (%s)", name, rawURL))
		}

		for idx, mf := range it.MediaFiles {
			if r.Context().Err() != nil || streamBroken {
				break
			}
			eName := strings.TrimSpace(mf.Name)
			if eName == "" {
				eName = strings.TrimSpace(mf.StoredName)
			}
			if eName == "" {
				eName = fmt.Sprintf("media_%d", idx+1)
			}
			appendMediaEntry(eName, mf.URL, mf.StoredName)
		}
		if r.Context().Err() != nil || streamBroken {
			break
		}
		if cov := strings.TrimSpace(it.CoverURL); cov != "" && !seenEntryName["cover.jpg"] {
			covLoaded := false
			for _, mf := range it.MediaFiles {
				if strings.TrimSpace(mf.URL) == cov {
					covLoaded = true
					break
				}
			}
			if !covLoaded {
				appendMediaEntry("cover.jpg", cov, "cover.jpg")
			}
		}
		if r.Context().Err() != nil || streamBroken {
			break
		}
		if len(failedFiles) > 0 {
			if fw, fErr := zw.Create(folder + "/下载失败清单.txt"); fErr != nil {
				streamBroken = true
				break
			} else if _, wErr := fw.Write([]byte("以下云端或本地媒体未拉取成功：\n" + strings.Join(failedFiles, "\n") + "\n")); wErr != nil {
				streamBroken = true
				break
			}
		}
	}

	if !streamBroken && r.Context().Err() == nil {
		if cErr := zw.Close(); cErr != nil {
			log.Printf("[jd-export-zip] 流式写入打包 ZIP 结束失败: bizType=%s err=%v", bizType, cErr)
		}
	}
}

// jdZipExportMaxTotalBytes 限制单次流式 ZIP 导出的媒体总字节上限（默认 1 GiB），防止资源与带宽滥用。
var jdZipExportMaxTotalBytes int64 = 1 << 30

var trustedJdMediaRedirectHostSuffixes = []string{
	"360buyimg.com",
	"jd.com",
	"volces.com",
	"volccdn.com",
	"aliyuncs.com",
	"myqcloud.com",
	"qiniucdn.com",
	"qbox.me",
	"jcloudcs.com",
}

func normalizeHostCandidate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = u.Hostname()
		}
	} else if u, err := url.Parse("https://" + s); err == nil {
		s = u.Hostname()
	}
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	return s
}

func hostMatchesDomainSuffix(host, suffix string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	s := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(suffix), "*."), "."), "."))
	if h == "" || s == "" {
		return false
	}
	return h == s || strings.HasSuffix(h, "."+s)
}

func containsForbiddenURLControlOrBackslash(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return true
		}
	}
	return false
}

// isTrustedJdMediaRedirectURL 校验外部媒体重定向目标是否合法、安全且命中可信域名白名单，
// 防止通过 /api/jd/files/{id}/{name} 触发开放重定向钓鱼或跳往内网地址。
func (s *Server) isTrustedJdMediaRedirectURL(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || containsForbiddenURLControlOrBackslash(trimmed) {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil || u.Opaque != "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	if host == "" {
		return false
	}
	// 阻断内网、回环、云元数据 IP 及本机/内网保留域名
	if ip := net.ParseIP(host); ip != nil {
		if aigateway.IsBlockedExternalIP(ip) {
			return false
		}
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}

	// 1. 当前已配置对象存储的公开域名与 Endpoint 域名（含桶子域名）
	if s != nil {
		obj, _, configured, source := s.ResolveEffectiveStorageConfig()
		if configured || source != "none" || strings.TrimSpace(obj.PublicDomain) != "" {
			bucket := strings.ToLower(strings.TrimSpace(obj.BucketName))
			allowedExact := make(map[string]bool)
			addHost := func(h string) {
				if nh := normalizeHostCandidate(h); nh != "" {
					allowedExact[nh] = true
				}
			}
			addHost(obj.PublicDomain)
			if epHost := normalizeHostCandidate(obj.Endpoint); epHost != "" {
				allowedExact[epHost] = true
				if bucket != "" && !strings.HasPrefix(epHost, bucket+".") {
					allowedExact[bucket+"."+epHost] = true
				}
			}
			if probe := yuntuembed.PermanentObjectURL(obj, "__PROBE_REDIRECT_KEY__"); probe != "" {
				addHost(probe)
			}
			if strings.EqualFold(obj.Provider, "tos") && bucket != "" {
				if s3Ep, pubHost, _, epErr := yuntuembed.ResolveTOSEndpoints(obj.Endpoint, obj.BucketName, obj.Region); epErr == nil {
					addHost(pubHost)
					if s3Host := normalizeHostCandidate(s3Ep); s3Host != "" {
						allowedExact[s3Host] = true
						if !strings.HasPrefix(s3Host, bucket+".") {
							allowedExact[bucket+"."+s3Host] = true
						}
					}
				}
			}
			if allowedExact[host] {
				return true
			}
		}
	}

	// 2. 京东及平台可信图片/CDN 域名白名单
	for _, suffix := range trustedJdMediaRedirectHostSuffixes {
		if hostMatchesDomainSuffix(host, suffix) {
			return true
		}
	}

	// 3. 环境变量 BEIKE_TRUSTED_MEDIA_REDIRECT_HOSTS 额外白名单
	if extra := strings.TrimSpace(os.Getenv("BEIKE_TRUSTED_MEDIA_REDIRECT_HOSTS")); extra != "" {
		fields := strings.FieldsFunc(extra, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
		})
		for _, rawEntry := range fields {
			entry := strings.TrimSpace(rawEntry)
			if entry == "" {
				continue
			}
			if strings.Contains(entry, "://") {
				entry = normalizeHostCandidate(entry)
			}
			if hostMatchesDomainSuffix(host, entry) {
				return true
			}
		}
	}
	return false
}

// validateJdMediaURLField 校验入库的封面或媒体 URL：允许空值、站内单斜杠相对路径或合法 http(s) URL。
func validateJdMediaURLField(rawURL, fieldLabel string) error {
	if containsForbiddenURLControlOrBackslash(rawURL) {
		return fmt.Errorf("%s包含非法字符", fieldLabel)
	}
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return nil
	}
	if strings.HasPrefix(u, "/") {
		if strings.HasPrefix(u, "//") {
			return fmt.Errorf("%s禁止使用协议相对 URL", fieldLabel)
		}
		parsedRel, err := url.Parse(u)
		if err != nil || parsedRel == nil || parsedRel.Scheme != "" || parsedRel.Host != "" || parsedRel.Opaque != "" || parsedRel.User != nil {
			return fmt.Errorf("%s格式无效", fieldLabel)
		}
		return nil
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed == nil || parsed.Opaque != "" {
		return fmt.Errorf("%s格式无效", fieldLabel)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%s仅支持 http://、https:// 或站内相对路径", fieldLabel)
	}
	if parsed.User != nil {
		return fmt.Errorf("%s禁止包含内嵌认证凭据", fieldLabel)
	}
	if strings.TrimSpace(parsed.Hostname()) == "" {
		return fmt.Errorf("%s缺少有效域名", fieldLabel)
	}
	return nil
}

func validateJdItemMediaURLs(coverURL string, files []model.JdMediaFile) error {
	if err := validateJdMediaURLField(coverURL, "封面地址"); err != nil {
		return err
	}
	for i, mf := range files {
		if err := validateJdMediaURLField(mf.URL, fmt.Sprintf("第 %d 个媒体地址", i+1)); err != nil {
			return err
		}
	}
	return nil
}

func validateJdExportEntryPayload(entryName string, payload []byte) error {
	if len(payload) == 0 {
		return errors.New("空文件内容")
	}
	// 京东视频业务合法生成的字幕文件（.vtt）要求严格以 WEBVTT 开头且不含脚本/HTML 标签
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(entryName)), ".vtt") {
		return validateJdVTTPayload(payload)
	}
	return validateSafeJdMediaResponse("", payload)
}
