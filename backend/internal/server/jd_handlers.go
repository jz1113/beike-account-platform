package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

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
	if id > 0 && isSupplier {
		existing, _ := s.store.GetJdContent(id)
		if existing != nil && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权编辑其他供应商的内容稿件")
			return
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
			AuditStatus:     "pending",
		}

		// 先校验附件扩展名合法性与业务规则
		fileHeaders := r.MultipartForm.File["files"]
		coverHeaders := r.MultipartForm.File["cover"]
		existingMediaCount := len(fileHeaders)
		checkDatabank := id == 0
		if id > 0 {
			if prev, _ := s.store.GetJdContent(id); prev != nil {
				if r.FormValue("replaceMedia") != "1" {
					existingMediaCount += prev.MediaCount
				}
				if !strings.EqualFold(prev.SkuID, item.SkuID) || !strings.EqualFold(prev.Title, item.Title) || !strings.EqualFold(prev.OnlineContentID, item.OnlineContentID) {
					checkDatabank = true
				}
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
	req.ID = id
	req.BizType = bizType
	req.UploaderID = uid
	req.UploaderName = uploaderName
	req.OrgID = orgID
	req.OrgName = orgName
	mediaCnt := 0
	checkDatabank := id == 0
	if id > 0 {
		if prev, _ := s.store.GetJdContent(id); prev != nil {
			mediaCnt = prev.MediaCount
			if !strings.EqualFold(prev.SkuID, req.SkuID) || !strings.EqualFold(prev.Title, req.Title) || !strings.EqualFold(prev.OnlineContentID, req.OnlineContentID) {
				checkDatabank = true
			}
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
	if bizType == "graphic" && (req.DeletedPanelIndex > 0 || strings.TrimSpace(req.PoseUID) != "" || strings.TrimSpace(req.PoseDisposition) != "") {
		_, _ = s.applySinglePanelDeleteDisposition(existing, req.DeletedPanelIndex, req.PoseUID, req.PoseDisposition, req.AdjustNote, actorName)
	}
	updated, _ := s.store.GetJdContent(id)
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, "调整成品图", existing.Title, fmt.Sprintf("保留=%d张", len(nextFiles)))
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
		_ = s.applyAuditOutcomeAndDispositions(updated, effectiveStatus, req.QualityGrade, req.Reasons, customTxt, req.AssetDispositions, auditorName)
		if effectiveStatus == "approved" {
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

	// 对实际发生状态变更的稿件逐条留痕（含真实机构与标题），并同步关联工单的质检状态
	changedRecordIDs := make([]string, 0, len(validIDs))
	for _, id := range validIDs {
		prev := before[id]
		if prev.AuditStatus == effectiveStatus {
			continue
		}
		changedRecordIDs = append(changedRecordIDs, strconv.FormatInt(id, 10))
		s.store.RecordBizLog(bizLine, prev.OrgID, prev.OrgName, uid, auditorName, "批量质检", prev.Title,
			fmt.Sprintf("稿件ID=%d, %s -> %s %s", id, prev.AuditStatus, effectiveStatus, req.Note))
	}
	_ = s.store.SyncWorkOrdersAuditByRecords(bizLine, changedRecordIDs, effectiveStatus == "approved")
	if effectiveStatus == "approved" {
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

func (s *Server) handleDeleteJdItem(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	bizLine, _ := jdBizLineForType(bizType)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, _ := s.store.GetJdContent(id)
	if existing != nil && isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权删除其他供应商的内容")
		return
	}
	if err := s.store.DeleteJdContent(id, bizType); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	title := strconv.FormatInt(id, 10)
	if existing != nil {
		title = existing.Title
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, "删除内容", title, "")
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
	seen := make(map[int64]bool, len(req.IDs))
	validIDs := make([]int64, 0, len(req.IDs))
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
		validIDs = append(validIDs, id)
	}
	if len(validIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "未找到可删除的内容")
		return
	}
	deleted, err := s.store.DeleteJdContents(validIDs, bizType)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.RecordBizLog(bizLine, orgID, orgName, uid, actorName, "批量删除内容", fmt.Sprintf("%d 条内容", deleted), "")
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
	_, orgID, _, _, _ := s.actorOrgScope(r)
	expectedBizLine, ok := jdBizLineForType(item.BizType)
	if !ok || (claims.Role != "admin" && (!claims.HasProject(expectedBizLine) || (orgID > 1 && item.OrgID != orgID))) {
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
					http.Redirect(w, r, mf.URL, http.StatusFound)
					return
				}
			}
			if strings.HasPrefix(strings.ToLower(targetName), "cover") && isHTTPURL(item.CoverURL) {
				http.Redirect(w, r, item.CoverURL, http.StatusFound)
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
	s.hydrateAndSanitizeJdRecipeMeta(id, recipe)
	writeOK(w, recipe)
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
	if rawShots, ok := recipe["shots_plan"].([]any); ok {
		for _, item := range rawShots {
			sm, ok2 := item.(map[string]any)
			if !ok2 {
				continue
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

func (s *Server) handleJdExportXlsx(w http.ResponseWriter, r *http.Request) {
	bizType := r.PathValue("bizType")
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	q := r.URL.Query()
	list, err := s.store.ListJdContentsScoped(
		bizType,
		strings.TrimSpace(q.Get("auditStatus")),
		strings.TrimSpace(q.Get("online")),
		strings.TrimSpace(q.Get("channel")),
		strings.TrimSpace(q.Get("keyword")),
		orgID,
		0,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询导出数据失败")
		return
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := "京东内容台账"
	f.SetSheetName("Sheet1", sheet)

	var headers []string
	if bizType == "video" {
		headers = []string{"内容编号", "京东SKU", "商品名称", "一级类目", "投放阵地", "短视频标题", "分镜与口播脚本", "时长(秒)", "画面比例", "媒体文件数", "提报运营", "质检状态", "质检意见", "质检人", "外投状态", "线上内容ID", "更新时间"}
	} else {
		headers = []string{"内容编号", "京东SKU", "商品名称", "一级类目", "投放阵地", "种草标题", "种草正文", "图片张数", "提报运营", "质检状态", "质检意见", "质检人", "外投状态", "线上内容ID", "更新时间"}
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
		var vals []interface{}
		if bizType == "video" {
			vals = []interface{}{
				it.ItemCode, it.SkuID, it.ProductName, it.Category, it.Channel,
				it.Title, it.BodyText, it.DurationSec, it.AspectRatio, it.MediaCount,
				it.UploaderName, auditLabel(it.AuditStatus), it.AuditNote, it.AuditorName,
				onlineStr, it.OnlineContentID, updatedStr,
			}
		} else {
			vals = []interface{}{
				it.ItemCode, it.SkuID, it.ProductName, it.Category, it.Channel,
				it.Title, it.BodyText, it.MediaCount,
				it.UploaderName, auditLabel(it.AuditStatus), it.AuditNote, it.AuditorName,
				onlineStr, it.OnlineContentID, updatedStr,
			}
		}
		for colIdx, val := range vals {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, rNum)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}
	_ = f.SetColWidth(sheet, "A", "Q", 18)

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
