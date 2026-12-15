package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

var hybridSafeSlugRe = regexp.MustCompile(`[^a-zA-Z0-9_\-]+`)

func sanitizeHybridAssetSlug(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "recipe:")
	s = strings.TrimPrefix(s, "persona:")
	s = hybridSafeSlugRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_-")
	if s == "" || s == "." || s == ".." {
		return fallback
	}
	if len(s) > 72 {
		sum := sha256.Sum256([]byte(raw))
		s = s[:48] + "_" + hex.EncodeToString(sum[:6])
	}
	return s
}

func decodeAndNormalizeJPEGBytes(raw []byte, quality int) ([]byte, int, int, error) {
	if len(raw) == 0 {
		return nil, 0, 0, fmt.Errorf("空图片内容")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("图片解码失败: %w", err)
	}
	var buf bytes.Buffer
	if quality <= 0 || quality > 95 {
		quality = 92
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, fmt.Errorf("JPEG 编码失败: %w", err)
	}
	b := img.Bounds()
	return buf.Bytes(), b.Dx(), b.Dy(), nil
}

func readUploadedFormBytes(r *http.Request, fieldName string, maxBytes int64) ([]byte, bool, error) {
	f, _, err := r.FormFile(fieldName)
	if err != nil {
		if err == http.ErrMissingFile {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > maxBytes {
		return nil, true, fmt.Errorf("文件 %s 超出大小限制", fieldName)
	}
	return data, true, nil
}

func normalizePersonaGenderCN(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "male", "男", "男生", "m":
		return "男"
	case "female", "女", "女生", "f":
		return "女"
	default:
		return "通用"
	}
}

func buildTemplate9PersonaPromptCN(genderCN, appearance, baseOutfit string) string {
	genderWord := "中国成年男生"
	if genderCN == "女" {
		genderWord = "中国成年女生"
	}
	app := strings.TrimSpace(appearance)
	if app == "" {
		if genderCN == "女" {
			app = "23岁真实耐看中国成年女生（非网红锥子脸），柔和自然普通亚洲脸型、自然淡原生眉与轻微真实眼下微影，健康偏暖亚洲原生裸肌保留细微肤理，黑茶色齐胸日常直发带自然碎发，7.1头身自然放松成年身材"
		} else {
			app = "24岁真实普通耐看中国成年男生，微方自然亚洲脸型、原生黑眉与真实微内双眼皮带自然眼下微影，偏暖黄健康亚洲真人肤色保留细微毛孔与肤理，日常自然微乱偏分黑短发，7.1头身普通自然松弛成年体态"
		}
	}
	outfit := strings.TrimSpace(baseOutfit)
	if outfit == "" {
		if genderCN == "女" {
			outfit = "纯素浅米白色日常微皱圆领长袖打底衫（完全纯素无Logo印花），纯素深灰黑色垂感宽松直筒阔腿长裤，纯素微旧化白色休闲板鞋（无品牌标识），不戴耳饰项链"
		} else {
			outfit = "纯素深炭灰色微皱重磅纯棉圆领长袖打底衫（完全纯素无Logo字母或印花），纯素深黑色垂感宽松直筒长裤，纯素微旧化黑色圆头休闲皮鞋，不戴耳饰项链"
		}
	}
	return fmt.Sprintf(
		"自然光素人试镜实拍定妆四视图（Casting Polaroid Reference Sheet），35mm 镜头真实生活直拍，绝非影棚商业精修或韩剧爱豆。\n"+
			"固定横版 16:9 画幅、1行×4列等宽无边框排列，四格统一浅暖灰真实室内素色哑光白墙背景（#E8E6E1，可见极细微真实墙面微纹理，绝非刺眼纯白抠图底），左侧窗户射入自然偏软日常日光，人物脸部右侧与颈侧自带真实的浅灰立体微阴影，前三格脚底在浅灰地面留有真实柔和落地接触影；严禁分割线、网格框、色卡块、文字标签与水印，人物严禁跨格。\n"+
			"真实普通%s设定（像小红书真实素人穿搭博主而非虚拟偶像）：%s（严禁冷白瓷肌与商业磨皮，保留真实皮肤微纹理与生活微瑕）。\n"+
			"四格全身服装100%%统一（纯素净面带真实日常棉褶，方便后续外搭各类服饰商品）：%s。\n"+
			"从左到右四格固定顺序与严格景别隔离：\n"+
			"- 第1格（最左）：正面平视全身自然放松站立，双臂自然垂放不挡腰线，头顶与鞋底完整入画且基线对齐；\n"+
			"- 第2格（左二）：严格左侧 90° 正侧面全身（头、肩、髋、脚尖严格朝向左侧，严禁斜侧或扭头看镜头）；\n"+
			"- 第3格（左三）：严格 180° 正背面全身（背对镜头绝不回头，完整展现真实后脑碎发层次、上衣背影、下装与鞋跟）；\n"+
			"- 第4格（最右）：正面平视头肩脸部特写（头顶发冠至锁骨领口），柔和自然略带温和微暖神态（眼神放松带一丝轻淡笑意、嘴角自然微松微扬而非严肃冷漠证件照或露齿假笑，呈现健康年轻好气色），像朋友在窗边随手拍的试镜原图，保留单侧窗光真实微明暗。\n"+
			"负面提示词：儿童，童装比例，冷白皮，网红磨皮，韩系爱豆脸，锥子脸，精致完美对称五官，浓妆，夸张假睫毛，7.8头身超模比例，发廊精吹蓬松头，刺眼纯白无影灯背景，半身照冒充全身，裁切脚部，裁切头顶，只有三格，人物跨格重叠，粗黑分割框线，网格边框，色卡块，文字标签，四分之三斜侧充当正侧面，背面扭头露脸，四格变成不同的人，塑料皮肤，3D建模，二次元，广角畸变，水印，第三方品牌logo。",
		genderWord, app, outfit,
	)
}

// POST /api/jd/graphic/visual-assets/scene-recipes/import-media
// 为已有摄影剧本增量绑定「场景母版.jpg」与 4 张净切单镜「场景01~04.jpg」，支持 SHA-256 幂等跳过。
func (s *Server) handleImportJdSceneRecipeMedia(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(48 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析实拍空镜表单失败："+err.Error())
		return
	}
	uid := strings.TrimSpace(r.FormValue("assetUid"))
	if uid == "" {
		uid = strings.TrimSpace(r.FormValue("recipeUid"))
	}
	if uid == "" {
		writeErr(w, http.StatusBadRequest, "缺少 assetUid 参数")
		return
	}
	if !strings.HasPrefix(uid, "recipe:") {
		uid = "recipe:" + uid
	}
	item, err := s.store.GetJdVisualAssetByUID(uid)
	if err != nil || item == nil || item.AssetKind != model.JdVisualAssetKindSceneRecipe {
		writeErr(w, http.StatusNotFound, "未找到对应的摄影剧本资产："+uid)
		return
	}

	reqSha := strings.TrimSpace(r.FormValue("gridSha256"))
	var meta map[string]any
	_ = json.Unmarshal([]byte(item.MetaJSON), &meta)
	if meta == nil {
		meta = map[string]any{}
	}
	if reqSha != "" && item.FilePath != "" {
		if oldESA, ok := meta["empty_scene_assets"].(map[string]any); ok {
			if strings.EqualFold(jsonStringField(oldESA, "grid_sha256"), reqSha) {
				if st, sErr := os.Stat(item.FilePath); sErr == nil && !st.IsDir() && st.Size() > 1024 {
					writeOK(w, map[string]any{
						"assetUid": uid,
						"skipped":  true,
						"fileUrl":  item.FileURL,
					})
					return
				}
			}
		}
	}

	gridRaw, hasGrid, gErr := readUploadedFormBytes(r, "grid", 20<<20)
	if gErr != nil {
		writeErr(w, http.StatusBadRequest, "读取空镜母版失败："+gErr.Error())
		return
	}
	if !hasGrid || len(gridRaw) == 0 {
		writeErr(w, http.StatusBadRequest, "请上传 grid（2x2 实拍空镜母版图）")
		return
	}
	gridJPG, gw, gh, dErr := decodeAndNormalizeJPEGBytes(gridRaw, 93)
	if dErr != nil {
		writeErr(w, http.StatusBadRequest, "空镜母版解码失败："+dErr.Error())
		return
	}
	sum := sha256.Sum256(gridRaw)
	computedSha := reqSha
	if computedSha == "" {
		computedSha = hex.EncodeToString(sum[:])
	}

	slug := sanitizeHybridAssetSlug(uid, fmt.Sprintf("recipe_%d", item.ID))
	dstDir := filepath.Join(s.store.JdVisualAssetsDir(), model.JdVisualAssetKindSceneRecipe, slug)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "创建空镜托管目录失败", err)
		return
	}
	gridLocalPath := filepath.Join(dstDir, "scene_grid.jpg")
	if err := os.WriteFile(gridLocalPath, gridJPG, 0o644); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "保存空镜母版失败", err)
		return
	}
	localGridURL := buildVisualAssetFileURL(model.JdVisualAssetKindSceneRecipe, slug+"/scene_grid.jpg")
	finalGridURL := localGridURL
	if upURL, upErr := s.uploadJdAssetToObjectStore(r.Context(), "visual-assets/scene_recipe/"+slug, "scene_grid.jpg", "image/jpeg", gridJPG, localGridURL); upErr == nil && strings.TrimSpace(upURL) != "" {
		finalGridURL = strings.TrimSpace(upURL)
	}

	panelPaths := make([]string, 0, 4)
	panelURLs := make([]string, 0, 4)
	for i := 1; i <= 4; i++ {
		pRaw, hasP, pErr := readUploadedFormBytes(r, fmt.Sprintf("panel_%d", i), 15<<20)
		if pErr != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("读取空镜单图 panel_%d 失败：%v", i, pErr))
			return
		}
		if !hasP || len(pRaw) == 0 {
			continue
		}
		pJPG, _, _, pdErr := decodeAndNormalizeJPEGBytes(pRaw, 93)
		if pdErr != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("空镜单图 panel_%d 解码失败：%v", i, pdErr))
			return
		}
		fname := fmt.Sprintf("scene_0%d.jpg", i)
		pPath := filepath.Join(dstDir, fname)
		if err := os.WriteFile(pPath, pJPG, 0o644); err != nil {
			writeInternalErr(w, r, http.StatusInternalServerError, "保存空镜单图失败", err)
			return
		}
		pLocalURL := buildVisualAssetFileURL(model.JdVisualAssetKindSceneRecipe, slug+"/"+fname)
		pFinalURL := pLocalURL
		if upURL, upErr := s.uploadJdAssetToObjectStore(r.Context(), "visual-assets/scene_recipe/"+slug, fname, "image/jpeg", pJPG, pLocalURL); upErr == nil && strings.TrimSpace(upURL) != "" {
			pFinalURL = strings.TrimSpace(upURL)
		}
		panelPaths = append(panelPaths, pPath)
		panelURLs = append(panelURLs, pFinalURL)
	}

	cleanMethod := strings.TrimSpace(r.FormValue("cleanMethod"))
	if cleanMethod == "" {
		cleanMethod = "api_grid_16px_gutter"
	}
	gutterPx, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("gutterPx")))
	if gutterPx <= 0 {
		gutterPx = 16
	}
	meta["schema_version"] = "2.0.0"
	meta["prompt_only"] = false
	meta["empty_scene_assets"] = map[string]any{
		"status":           "ready",
		"clean_method":     cleanMethod,
		"gutter_px":        gutterPx,
		"grid_file_path":   gridLocalPath,
		"grid_file_url":    finalGridURL,
		"grid_sha256":      computedSha,
		"grid_size":        []int{gw, gh},
		"panel_file_paths": panelPaths,
		"panel_file_urls":  panelURLs,
		"qa_passed":        true,
		"updated_at":       time.Now().Unix(),
	}
	metaBytes, _ := json.Marshal(meta)
	if err := s.store.UpdateJdVisualAssetStorageMeta(item.ID, gridLocalPath, finalGridURL, string(metaBytes)); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "更新剧本空镜元数据失败", err)
		return
	}
	_, _ = s.store.RefreshJdVisualAssetsSnapshot()
	s.store.PurgeAllJdOrchestrateCaches()
	writeOK(w, map[string]any{
		"assetUid":       uid,
		"skipped":        false,
		"fileUrl":        finalGridURL,
		"emptyPanelUrls": panelURLs,
		"gridSize":       []int{gw, gh},
	})
}

// POST /api/jd/graphic/visual-assets/personas/import
// 导入 16:9 1x4 横版人物多视图资产（支持 SHA-256 幂等去重与 TOS 同步）。
func (s *Server) handleImportJdVisualPersona(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(24 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析人物资产表单失败："+err.Error())
		return
	}
	meta := map[string]any{}
	if rawMeta := strings.TrimSpace(r.FormValue("metaJson")); rawMeta != "" {
		if err := json.Unmarshal([]byte(rawMeta), &meta); err != nil {
			writeErr(w, http.StatusBadRequest, "解析 metaJson 失败："+err.Error())
			return
		}
	}
	if v := strings.TrimSpace(r.FormValue("title")); v != "" {
		meta["title"] = v
	}
	if v := strings.TrimSpace(r.FormValue("gender")); v != "" {
		meta["gender"] = v
	}
	if v := strings.TrimSpace(r.FormValue("ageGroup")); v != "" {
		meta["age_group"] = v
	}
	if v := strings.TrimSpace(r.FormValue("baseOutfitCn")); v != "" {
		meta["base_outfit_cn"] = v
	}
	if v := strings.TrimSpace(r.FormValue("appearanceAnchorCn")); v != "" {
		meta["appearance_anchor_cn"] = v
	}
	if v := strings.TrimSpace(r.FormValue("seasonTags")); v != "" {
		parts := strings.Split(v, ",")
		tags := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				tags = append(tags, s)
			}
		}
		if len(tags) > 0 {
			meta["season_tags"] = tags
		}
	}
	if v := strings.TrimSpace(r.FormValue("styleClusters")); v != "" {
		parts := strings.Split(v, ",")
		clusters := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				clusters = append(clusters, s)
			}
		}
		if len(clusters) > 0 {
			meta["style_clusters"] = clusters
		}
	}

	rawUID := strings.TrimSpace(r.FormValue("assetUid"))
	if rawUID == "" {
		rawUID = jsonStringField(meta, "asset_uid")
	}
	if rawUID == "" {
		rawUID = jsonStringField(meta, "id")
	}
	if rawUID == "" {
		rawUID = fmt.Sprintf("MV-%d", time.Now().UnixNano()%10000000)
	}
	uid := rawUID
	if !strings.HasPrefix(uid, "persona:") {
		uid = "persona:" + uid
	}

	imgRaw, hasImg, iErr := readUploadedFormBytes(r, "image", 20<<20)
	if iErr != nil {
		writeErr(w, http.StatusBadRequest, "读取人物多视图失败："+iErr.Error())
		return
	}
	if !hasImg || len(imgRaw) == 0 {
		writeErr(w, http.StatusBadRequest, "请上传 16:9 人物多视图图片（字段名 image）")
		return
	}
	imgSum := sha256.Sum256(imgRaw)
	fileSha := jsonStringField(meta, "file_sha256")
	if fileSha == "" {
		fileSha = hex.EncodeToString(imgSum[:])
	}

	// SHA-256 幂等跳过
	if prev, pErr := s.store.GetJdVisualAssetByUID(uid); pErr == nil && prev != nil && prev.FilePath != "" {
		var oldMeta map[string]any
		_ = json.Unmarshal([]byte(prev.MetaJSON), &oldMeta)
		if strings.EqualFold(jsonStringField(oldMeta, "file_sha256"), fileSha) {
			if st, sErr := os.Stat(prev.FilePath); sErr == nil && !st.IsDir() && st.Size() > 1024 {
				writeOK(w, map[string]any{
					"assetUid": uid,
					"skipped":  true,
					"item":     prev,
				})
				return
			}
		}
	}

	jpgBytes, iw, ih, dErr := decodeAndNormalizeJPEGBytes(imgRaw, 94)
	if dErr != nil {
		writeErr(w, http.StatusBadRequest, "人物多视图图片解码失败："+dErr.Error())
		return
	}

	slug := sanitizeHybridAssetSlug(uid, fmt.Sprintf("persona_%d", time.Now().Unix()))
	personaDir := filepath.Join(s.store.JdVisualAssetsDir(), model.JdVisualAssetKindPersonaCard)
	if err := os.MkdirAll(personaDir, 0o755); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "创建人物资产目录失败", err)
		return
	}
	fileName := slug + ".jpg"
	localPath := filepath.Join(personaDir, fileName)
	if err := os.WriteFile(localPath, jpgBytes, 0o644); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "写入人物多视图失败", err)
		return
	}
	localURL := buildVisualAssetFileURL(model.JdVisualAssetKindPersonaCard, fileName)
	finalURL := localURL
	if upURL, upErr := s.uploadJdAssetToObjectStore(r.Context(), "visual-assets/persona_card", fileName, "image/jpeg", jpgBytes, localURL); upErr == nil && strings.TrimSpace(upURL) != "" {
		finalURL = strings.TrimSpace(upURL)
	}

	genderCN := normalizePersonaGenderCN(jsonStringField(meta, "gender"))
	title := jsonStringField(meta, "title")
	if title == "" {
		title = fmt.Sprintf("%s装虚拟人物_%s", genderCN, slug)
	}
	ageGroup := jsonStringField(meta, "age_group")
	if ageGroup == "" {
		ageGroup = "young_adult"
	}
	if _, ok := meta["season_tags"]; !ok {
		meta["season_tags"] = []string{"all_season"}
	}
	meta["asset_uid"] = uid
	meta["id"] = strings.TrimPrefix(uid, "persona:")
	meta["title"] = title
	meta["gender"] = genderCN
	meta["age_group"] = ageGroup
	meta["persona_mode"] = "multiview_16x9"
	meta["prompt_only"] = false
	meta["file_path"] = localPath
	meta["file_url"] = finalURL
	meta["file_sha256"] = fileSha
	meta["image_size"] = []int{iw, ih}
	metaBytes, _ := json.Marshal(meta)

	sourceBatch := strings.TrimSpace(r.FormValue("sourceBatch"))
	if sourceBatch == "" {
		sourceBatch = fmt.Sprintf("persona_pool_%s", time.Now().Format("20060102"))
	}
	assetItem := model.JdVisualAssetItem{
		AssetUID:    uid,
		AssetKind:   model.JdVisualAssetKindPersonaCard,
		Title:       title,
		Slot:        "PERSONA",
		AgeGroup:    ageGroup,
		ProductMode: "wearable",
		Gender:      genderCN,
		PromptText:  strings.TrimSpace(jsonStringField(meta, "appearance_anchor_cn") + " · " + jsonStringField(meta, "base_outfit_cn")),
		MetaJSON:    string(metaBytes),
		FilePath:    localPath,
		FileURL:     finalURL,
		SourceBatch: sourceBatch,
		Enabled:     true,
	}
	if _, _, err := s.store.UpsertJdVisualAssetsBatchSkippingTombstones([]model.JdVisualAssetItem{assetItem}, false); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "写入人物资产入库失败", err)
		return
	}
	_, _ = s.store.RefreshJdVisualAssetsSnapshot()
	s.store.PurgeAllJdOrchestrateCaches()
	saved, _ := s.store.GetJdVisualAssetByUID(uid)
	writeOK(w, map[string]any{
		"assetUid": uid,
		"skipped":  false,
		"item":     saved,
	})
}

// POST /api/jd/graphic/visual-assets/personas/generate
// 管理后台一键按 beike-character-three-view 母版 9 在线生成 16:9 1x4 纯素打底虚拟人物多视图并入库。
func (s *Server) handleGenerateJdVisualPersona(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title              string   `json:"title"`
		Gender             string   `json:"gender"`
		AgeGroup           string   `json:"ageGroup"`
		SeasonTags         []string `json:"seasonTags"`
		StyleClusters      []string `json:"styleClusters"`
		BaseOutfitCN       string   `json:"baseOutfitCn"`
		AppearanceAnchorCN string   `json:"appearanceAnchorCn"`
		ImageModel         string   `json:"imageModel"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "解析人物生成请求失败："+err.Error())
		return
	}
	genderCN := normalizePersonaGenderCN(body.Gender)
	if genderCN == "通用" {
		genderCN = "男"
	}
	ageGroup := strings.TrimSpace(body.AgeGroup)
	if ageGroup == "" {
		ageGroup = "young_adult"
	}
	seasonTags := body.SeasonTags
	if len(seasonTags) == 0 {
		seasonTags = []string{"winter", "spring_autumn"}
	}
	imageModel := strings.TrimSpace(body.ImageModel)
	if imageModel == "" {
		resolved := s.resolveJdGraphicAiConfig()
		imageModel = strings.TrimSpace(resolved.ImageModel)
		if imageModel == "" {
			imageModel = "gpt-image-2"
		}
	}
	prompt := buildTemplate9PersonaPromptCN(genderCN, body.AppearanceAnchorCN, body.BaseOutfitCN)

	claims := getClaims(r)
	actorName := "system"
	ownerSubject := ""
	if claims != nil {
		if strings.TrimSpace(claims.Username) != "" {
			actorName = claims.Username
			ownerSubject = claims.Username
		}
	}
	task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
		Model:        imageModel,
		Prompt:       prompt,
		AspectRatio:  "16:9",
		Resolution:   "4K",
		Size:         "3840x2160",
		Quality:      "high",
		ScopeType:    "project",
		ProjectKey:   "jd_graphic",
		DisablePE:    true,
		CreatedBy:    actorName,
		OwnerSubject: ownerSubject,
		ClientIP:     extractClientIP(r),
		Extra: map[string]any{
			"scene": "jd_persona_multiview_template9",
		},
	})
	if err != nil {
		writeErr(w, aiInvokeErrorStatus(err), "提交人物多视图生成任务失败："+err.Error())
		return
	}
	doneTask, pErr := s.pollAiTaskUntilTerminal(r.Context(), task, 6*time.Minute)
	if pErr != nil || doneTask == nil || len(doneTask.ResultURLs) == 0 {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("生成人物多视图失败：%v", pErr))
		return
	}
	img, dErr := s.decodeImageFromGatewayURL(r.Context(), 0, doneTask.ResultURLs[0])
	if dErr != nil {
		writeErr(w, http.StatusBadGateway, "下载人物多视图成品失败："+dErr.Error())
		return
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 94}); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "编码人物多视图失败", err)
		return
	}
	jpgBytes := jpgBuf.Bytes()
	sum := sha256.Sum256(jpgBytes)
	shortCode := strings.ToUpper(hex.EncodeToString(sum[:3]))
	gTag := "M"
	if genderCN == "女" {
		gTag = "F"
	}
	uid := fmt.Sprintf("persona:MV-%s-%s", gTag, shortCode)
	slug := sanitizeHybridAssetSlug(uid, "persona_"+shortCode)
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = fmt.Sprintf("%s款自然实拍博主_%s", genderCN, shortCode)
	}
	personaDir := filepath.Join(s.store.JdVisualAssetsDir(), model.JdVisualAssetKindPersonaCard)
	if err := os.MkdirAll(personaDir, 0o755); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "创建人物目录失败", err)
		return
	}
	fileName := slug + ".jpg"
	localPath := filepath.Join(personaDir, fileName)
	if err := os.WriteFile(localPath, jpgBytes, 0o644); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "保存人物多视图失败", err)
		return
	}
	localURL := buildVisualAssetFileURL(model.JdVisualAssetKindPersonaCard, fileName)
	finalURL := localURL
	if upURL, upErr := s.uploadJdAssetToObjectStore(r.Context(), "visual-assets/persona_card", fileName, "image/jpeg", jpgBytes, localURL); upErr == nil && strings.TrimSpace(upURL) != "" {
		finalURL = strings.TrimSpace(upURL)
	}

	b := img.Bounds()
	meta := map[string]any{
		"asset_uid":            uid,
		"id":                   strings.TrimPrefix(uid, "persona:"),
		"title":                title,
		"gender":               genderCN,
		"age_group":            ageGroup,
		"season_tags":          seasonTags,
		"style_clusters":       body.StyleClusters,
		"base_outfit_cn":       strings.TrimSpace(body.BaseOutfitCN),
		"appearance_anchor_cn": strings.TrimSpace(body.AppearanceAnchorCN),
		"persona_mode":         "multiview_16x9",
		"prompt_only":          false,
		"generator_template":   "beike-character-three-view:template_9_ugc_natural",
		"multiview_prompt_cn":  prompt,
		"image_model":          imageModel,
		"file_path":            localPath,
		"file_url":             finalURL,
		"file_sha256":          hex.EncodeToString(sum[:]),
		"image_size":           []int{b.Dx(), b.Dy()},
		"created_at":           time.Now().Unix(),
	}
	metaBytes, _ := json.Marshal(meta)
	item := model.JdVisualAssetItem{
		AssetUID:    uid,
		AssetKind:   model.JdVisualAssetKindPersonaCard,
		Title:       title,
		Slot:        "PERSONA",
		AgeGroup:    ageGroup,
		ProductMode: "wearable",
		Gender:      genderCN,
		PromptText:  strings.TrimSpace(body.AppearanceAnchorCN + " · " + body.BaseOutfitCN),
		MetaJSON:    string(metaBytes),
		FilePath:    localPath,
		FileURL:     finalURL,
		SourceBatch: "online_generate_" + time.Now().Format("20060102"),
		Enabled:     true,
	}
	if _, _, err := s.store.UpsertJdVisualAssetsBatchSkippingTombstones([]model.JdVisualAssetItem{item}, false); err != nil {
		writeInternalErr(w, r, http.StatusInternalServerError, "人物资产入库失败", err)
		return
	}
	_, _ = s.store.RefreshJdVisualAssetsSnapshot()
	s.store.PurgeAllJdOrchestrateCaches()
	saved, _ := s.store.GetJdVisualAssetByUID(uid)
	writeOK(w, map[string]any{
		"assetUid": uid,
		"taskId":   doneTask.TaskID,
		"item":     saved,
	})
}
