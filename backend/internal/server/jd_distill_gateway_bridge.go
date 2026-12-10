package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

// ImportJdVisualAssetsFromLocalDir 直接从本地目录解析 system_assets_pack/ 或根目录并导入 jd_visual_assets 表与快照文件。
func (s *Server) ImportJdVisualAssetsFromLocalDir(packRoot, sourceBatch string) (int, int, int, model.JdVisualAssetStats, error) {
	effectiveRoot := resolveEffectiveVisualAssetPackRoot(packRoot)
	items, skipped, err := s.collectAndStageVisualAssets(effectiveRoot, sourceBatch)
	if err != nil {
		return 0, 0, skipped, model.JdVisualAssetStats{}, err
	}
	if len(items) == 0 {
		return 0, 0, skipped, model.JdVisualAssetStats{}, fmt.Errorf("未在 %s 中检测到有效视觉资产", packRoot)
	}
	imported, updated, err := s.store.UpsertJdVisualAssetsBatch(items)
	if err != nil {
		return 0, 0, skipped, model.JdVisualAssetStats{}, err
	}
	_, stats, err := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{})
	if err != nil {
		return imported, updated, skipped, model.JdVisualAssetStats{}, err
	}
	return imported, updated, skipped, stats, nil
}

// PruneMissingJdEnvAssetsFromPackDir 对比资产包 规则/场景索引.json，安全清理数据库中已被淘汰隔离的 env_sheet 记录，
// 并按零引用门禁并发删除对应的火山 TOS 孤儿空镜对象与本地缓存副本。
func (s *Server) PruneMissingJdEnvAssetsFromPackDir(ctx context.Context, packDir string) (deletedDB int, deletedCloud int, deletedLocal int, err error) {
	if s == nil || s.store == nil {
		return 0, 0, 0, fmt.Errorf("store 未初始化")
	}
	effectiveRoot := resolveEffectiveVisualAssetPackRoot(packDir)
	envIndexPath := resolveFirstExistingVisualPackFile(
		effectiveRoot,
		filepath.Join("规则", "场景索引.json"),
		filepath.Join("场景", "场景索引.json"),
		filepath.Join("env_sheets", "env_index.json"),
	)
	raw, rErr := os.ReadFile(envIndexPath)
	if rErr != nil {
		return 0, 0, 0, fmt.Errorf("读取场景索引失败 (%s): %w", envIndexPath, rErr)
	}
	var envEntries []struct {
		ID        string `json:"id"`
		PostID    string `json:"post_id"`
		AssetUID  string `json:"asset_uid"`
		Path      string `json:"path"`
		ImagePath string `json:"image_path"`
	}
	if uErr := json.Unmarshal(raw, &envEntries); uErr != nil {
		return 0, 0, 0, fmt.Errorf("解析场景索引失败: %w", uErr)
	}
	keepUIDs := make(map[string]bool, len(envEntries))
	for _, e := range envEntries {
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
			continue
		}
		if !strings.HasPrefix(uid, "env:") {
			uid = "env:" + uid
		}
		keepUIDs[uid] = true
	}
	if len(keepUIDs) == 0 {
		return 0, 0, 0, fmt.Errorf("场景索引有效 UID 为空，触发安全锁中止清理")
	}

	existingEnvs, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind: model.JdVisualAssetKindEnvSheet,
	})
	if lErr != nil {
		return 0, 0, 0, lErr
	}
	staleItems := make([]model.JdVisualAssetItem, 0)
	staleIDs := make([]int64, 0)
	for _, it := range existingEnvs {
		if !keepUIDs[strings.TrimSpace(it.AssetUID)] {
			staleItems = append(staleItems, it)
			staleIDs = append(staleIDs, it.ID)
		}
	}
	if len(staleIDs) == 0 {
		return 0, 0, 0, nil
	}

	delCnt, dErr := s.store.DeleteJdVisualAssetsByIDs(staleIDs)
	if dErr != nil && delCnt == 0 {
		return 0, 0, 0, dErr
	}
	if dErr != nil {
		log.Printf("[jd_prune] 删除 %d 条失效空镜资产后刷新快照失败，将继续清理 TOS 与本地物理文件: %v", delCnt, dErr)
	}
	deletedDB = int(delCnt)

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	sem := make(chan struct{}, 12)
	for idx := range staleItems {
		wg.Add(1)
		sem <- struct{}{}
		go func(item model.JdVisualAssetItem) {
			defer wg.Done()
			defer func() { <-sem }()
			rec := s.deleteVisualAssetPhysicalFiles(ctx, &item, true)
			mu.Lock()
			if rec.CloudDeleted {
				deletedCloud++
			}
			if rec.LocalDeleted {
				deletedLocal++
			}
			mu.Unlock()
		}(staleItems[idx])
	}
	wg.Wait()
	return deletedDB, deletedCloud, deletedLocal, dErr
}

// PruneMissingJdPoseAssetsFromPackDir 对比资产包 规则/动作索引.json，安全清理数据库中已被隔离淘汰的 pose_single 记录，
// 并按零引用门禁并发删除对应的火山 TOS 孤儿动作对象与本地缓存副本。
func (s *Server) PruneMissingJdPoseAssetsFromPackDir(ctx context.Context, packDir string) (deletedDB int, deletedCloud int, deletedLocal int, err error) {
	if s == nil || s.store == nil {
		return 0, 0, 0, fmt.Errorf("store 未初始化")
	}
	effectiveRoot := resolveEffectiveVisualAssetPackRoot(packDir)
	poseIndexPath := resolveFirstExistingVisualPackFile(
		effectiveRoot,
		filepath.Join("规则", "动作索引.json"),
		filepath.Join("动作", "动作索引.json"),
		filepath.Join("pose_singles", "pose_index.json"),
	)
	raw, rErr := os.ReadFile(poseIndexPath)
	if rErr != nil {
		return 0, 0, 0, fmt.Errorf("读取动作索引失败 (%s): %w", poseIndexPath, rErr)
	}
	var poseEntries []struct {
		ID       string `json:"id"`
		PoseID   string `json:"pose_id"`
		AssetUID string `json:"asset_uid"`
	}
	if uErr := json.Unmarshal(raw, &poseEntries); uErr != nil {
		return 0, 0, 0, fmt.Errorf("解析动作索引失败: %w", uErr)
	}
	keepUIDs := make(map[string]bool, len(poseEntries))
	for _, p := range poseEntries {
		uid := strings.TrimSpace(p.AssetUID)
		if uid == "" {
			uid = strings.TrimSpace(p.ID)
		}
		if uid == "" {
			uid = strings.TrimSpace(p.PoseID)
		}
		if uid == "" {
			continue
		}
		if !strings.HasPrefix(uid, "pose:") {
			uid = "pose:" + uid
		}
		keepUIDs[uid] = true
	}
	if len(keepUIDs) == 0 {
		return 0, 0, 0, fmt.Errorf("动作索引有效 UID 为空，触发安全锁中止清理")
	}

	existingPoses, _, lErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{
		Kind: model.JdVisualAssetKindPoseSingle,
	})
	if lErr != nil {
		return 0, 0, 0, lErr
	}
	staleItems := make([]model.JdVisualAssetItem, 0)
	staleIDs := make([]int64, 0)
	for _, it := range existingPoses {
		if !keepUIDs[strings.TrimSpace(it.AssetUID)] {
			staleItems = append(staleItems, it)
			staleIDs = append(staleIDs, it.ID)
		}
	}
	if len(staleIDs) == 0 {
		return 0, 0, 0, nil
	}

	delCnt, dErr := s.store.DeleteJdVisualAssetsByIDs(staleIDs)
	if dErr != nil && delCnt == 0 {
		return 0, 0, 0, dErr
	}
	if dErr != nil {
		log.Printf("[jd_prune] 删除 %d 条失效动作资产后刷新快照失败，将继续清理 TOS 与本地物理文件: %v", delCnt, dErr)
	}
	deletedDB = int(delCnt)

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	sem := make(chan struct{}, 12)
	for idx := range staleItems {
		wg.Add(1)
		sem <- struct{}{}
		go func(item model.JdVisualAssetItem) {
			defer wg.Done()
			defer func() { <-sem }()
			rec := s.deleteVisualAssetPhysicalFiles(ctx, &item, true)
			mu.Lock()
			if rec.CloudDeleted {
				deletedCloud++
			}
			if rec.LocalDeleted {
				deletedLocal++
			}
			mu.Unlock()
		}(staleItems[idx])
	}
	wg.Wait()
	return deletedDB, deletedCloud, deletedLocal, dErr
}

// ServeLocalDistillGatewayBridge 启动本地轻量协议桥（/health, /vlm, /vlm_batch, /edit），
// 将 distiller_tool.py 请求安全转发至贝壳平台已配置的 aigateway 模型（如 glm-5.3-flash + gpt-image-2 4K）。
func (s *Server) ServeLocalDistillGatewayBridge(ctx context.Context, listenAddr, imageModel, vlmModel string) error {
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = "127.0.0.1:16008"
	}
	if strings.TrimSpace(imageModel) == "" {
		imageModel = "gpt-image-2"
	}
	if strings.TrimSpace(vlmModel) == "" {
		vlmModel = "glm-5.3-flash"
	}

	readUploadDataURI := func(raw []byte) string {
		mime := http.DetectContentType(raw)
		if !strings.HasPrefix(mime, "image/") {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	}

	var styleRefDataURI string
	if stylePath := resolveJdDistillStyleRefPath(); stylePath != "" {
		if styleBytes, sErr := os.ReadFile(stylePath); sErr == nil && len(styleBytes) > 0 {
			styleRefDataURI = readUploadDataURI(styleBytes)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"status":"ok","image_model":%q,"vlm_model":%q}`, imageModel, vlmModel)
	})

	mux.HandleFunc("POST /vlm", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(48 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompt"))
		fhs := r.MultipartForm.File["image"]
		if len(fhs) == 0 {
			fhs = r.MultipartForm.File["images"]
		}
		var imgRefs []string
		for _, fh := range fhs {
			f, err := fh.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 24<<20))
			_ = f.Close()
			if len(raw) > 0 {
				imgRefs = append(imgRefs, readUploadDataURI(raw))
			}
		}
		maxTokens := 6144
		if mt, pErr := strconv.Atoi(strings.TrimSpace(r.FormValue("max_tokens"))); pErr == nil && mt >= 256 && mt <= 16384 {
			maxTokens = mt
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:      vlmModel,
			Prompt:     prompt,
			Images:     imgRefs,
			MaxTokens:  maxTokens,
			ScopeType:  "project",
			ProjectKey: "jd_graphic",
			DisablePE:  true,
			CreatedBy:  "distill-bridge",
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"text": res.Content})
	})

	mux.HandleFunc("POST /vlm_batch", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(96 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompts"))
		if prompt == "" {
			prompt = strings.TrimSpace(r.FormValue("prompt"))
		}
		fhs := r.MultipartForm.File["images"]
		const (
			maxDistillVlmBatchFiles       = 64
			maxDistillVlmBatchConcurrency = 6
		)
		if len(fhs) > maxDistillVlmBatchFiles {
			http.Error(w, fmt.Sprintf("vlm_batch 单批最多允许 %d 张图片（当前 %d）", maxDistillVlmBatchFiles, len(fhs)), http.StatusBadRequest)
			return
		}
		texts := make([]string, len(fhs))
		sem := make(chan struct{}, maxDistillVlmBatchConcurrency)
		var wg sync.WaitGroup
	batchLoop:
		for i, fh := range fhs {
			select {
			case sem <- struct{}{}:
			case <-r.Context().Done():
				break batchLoop
			}
			idx := i
			header := fh
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				f, err := header.Open()
				if err != nil {
					return
				}
				raw, _ := io.ReadAll(io.LimitReader(f, 24<<20))
				_ = f.Close()
				if len(raw) == 0 {
					return
				}
				imgURI := readUploadDataURI(raw)
				res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
					Model:      vlmModel,
					Prompt:     prompt,
					Images:     []string{imgURI},
					MaxTokens:  6144,
					ScopeType:  "project",
					ProjectKey: "jd_graphic",
					DisablePE:  true,
					CreatedBy:  "distill-bridge",
				})
				if err == nil {
					texts[idx] = res.Content
				}
			}()
		}
		wg.Wait()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"texts": texts})
	})

	mux.HandleFunc("POST /edit", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(96 << 20); err != nil {
			http.Error(w, "parse multipart failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		prompt := strings.TrimSpace(r.FormValue("prompt"))
		prompt = strings.ReplaceAll(prompt, "<Picture 1>", "@图1 (Image 1)")
		prompt = strings.ReplaceAll(prompt, "<Picture 2>", "@图2 (Image 2)")
		prompt = strings.ReplaceAll(prompt, "<Picture 3>", "@图3 (Image 3)")
		prompt = strings.ReplaceAll(prompt, "<Picture 4>", "@图4 (Image 4)")
		fhs := r.MultipartForm.File["images"]
		if len(fhs) == 0 {
			fhs = r.MultipartForm.File["image"]
		}
		var refs []string
		for _, fh := range fhs {
			f, err := fh.Open()
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(f, 32<<20))
			_ = f.Close()
			if len(raw) > 0 {
				refs = append(refs, readUploadDataURI(raw))
			}
		}

		resTier := strings.ToUpper(strings.TrimSpace(r.FormValue("resolution")))
		if resTier != "1K" && resTier != "2K" && resTier != "4K" {
			resTier = "4K"
		}
		mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
		aspectRatio := strings.TrimSpace(r.FormValue("aspect_ratio"))
		if aspectRatio == "" {
			aspectRatio = "3:4"
		}
		sizeParam := strings.TrimSpace(r.FormValue("size"))
		if sizeParam == "" && aigateway.IsGptImageModel(imageModel) && resTier == "4K" && aspectRatio == "16:9" {
			sizeParam = "3840x2160"
		}
		quality := "high"
		if aigateway.IsGptImageModel(imageModel) {
			low := strings.ToLower(imageModel)
			if strings.Contains(low, "2.5") || strings.Contains(low, "2.6") {
				quality = "max"
			}
		}

		submitAndPoll := func(usePrompt string, useRefs []string) (*model.AiTask, error) {
			t, sErr := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
				Model:       imageModel,
				Prompt:      usePrompt,
				AspectRatio: aspectRatio,
				Resolution:  resTier,
				Size:        sizeParam,
				Quality:     quality,
				Refs:        useRefs,
				ScopeType:   "project",
				ProjectKey:  "jd_graphic",
				DisablePE:   true,
				CreatedBy:   "distill-bridge",
			})
			if sErr != nil {
				return nil, sErr
			}
			d, pErr := s.pollAiTaskUntilTerminal(r.Context(), t, 8*time.Minute)
			if pErr != nil || len(d.ResultURLs) == 0 {
				if pErr != nil {
					return nil, pErr
				}
				return nil, fmt.Errorf("empty result urls")
			}
			return d, nil
		}

		isDirectGen := mode == "direct" ||
			mode == "t2i" ||
			mode == "character_three_view" ||
			mode == "env_edit" ||
			strings.Contains(prompt, "2x2 grid") ||
			strings.Contains(prompt, "1×4") ||
			strings.Contains(prompt, "1x4")
		var done *model.AiTask
		var err error

		callVlmWithRetry := func(vlmPrompt string, maxTok int) string {
			if len(refs) == 0 {
				return ""
			}
			for attempt := 0; attempt < 2; attempt++ {
				if vRes, vErr := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
					Model:      vlmModel,
					Prompt:     vlmPrompt,
					Images:     []string{refs[0]},
					MaxTokens:  maxTok,
					ScopeType:  "project",
					ProjectKey: "jd_graphic",
					DisablePE:  true,
					CreatedBy:  "distill-bridge",
				}); vErr == nil {
					txt := strings.TrimSpace(vRes.Content)
					if txt != "" {
						return txt
					}
				}
			}
			return ""
		}

		if isDirectGen {
			done, err = submitAndPoll(prompt, refs)
			if err != nil {
				done, err = submitAndPoll(prompt, refs)
			}
		} else if mode == "obj_blueprint" {
			objSpec := callVlmWithRetry(
				"Describe ONLY the abstract 3D bounding geometry and camera framing of the main subject in this image (under 65 concise English words). "+
					"Output ONLY: 1) camera pitch & angle (e.g. eye-level front, 30-degree top-down 3/4 view), "+
					"2) main subject abstract 3D primitive shape(s) (e.g. upright rectangular prism, horizontal cylindrical tube, flat box) with relative aspect ratio and canvas position/tilt, "+
					"3) single supporting plane angle if resting on a flat surface (table/ground line). "+
					"ABSOLUTE PROHIBITION: NEVER mention shoes, laces, soles, jackets, clothes, fabrics, logos, hands, legs, people, grass, trees, or brand details.",
				180,
			)
			if objSpec == "" && len(refs) > 0 {
				http.Error(w, "vlm obj_blueprint extraction failed", http.StatusBadGateway)
				return
			}
			if objSpec == "" {
				objSpec = prompt
			}
			objPrompt := fmt.Sprintf(
				"Pure monochrome #000000 thin technical CAD wireframe on 100%% solid #FFFFFF pure white 3:4 canvas (~12%% clean white margins on all sides, ZERO gray shading, ZERO tonal fill, ZERO color). "+
					"Depict ONLY a minimalist unbranded 3D rectangular prism or cylinder geometric placeholder wireframe box with at most one clean horizontal horizon/surface line matching this camera angle and proportion: %s. "+
					"STRICTLY NO real shoes, NO shoelaces, NO clothes, NO human limbs/legs/hands, NO props, NO scenery, NO text, NO border.",
				objSpec,
			)
			done, err = submitAndPoll(objPrompt, nil)
			if err != nil {
				done, err = submitAndPoll(objPrompt, nil)
			}
		} else {
			// 动作素体线稿走「GLM-5.3 纯骨骼几何运动学提取 -> 固定标准纯黑线白底素体提示词绘制」，严禁泄露头发/眼镜/服饰/背包/树木背景
			poseSpec := callVlmWithRetry(
				"Extract ONLY pure geometric mannequin kinematics from the person in this image (under 110 concise English words; ZERO clothing, ZERO accessories, ZERO background). Output strictly these 7 numbered items: "+
					"1) framing_crop (full-body / three-quarter / chest-up / seated / OR headless_crop ONLY if the head is genuinely outside the frame or tightly cropped to hands/feet), "+
					"2) camera_angle (eye-level / slight low-angle / slight high-angle, frontal / 3-4 / profile), "+
					"3) bald_head_pitch_yaw (exact neck/head tilt and gaze direction, OR 'headless_crop' if no head in frame), "+
					"4) spine_shoulder_pelvis_angles (torso lean, shoulder tilt, hip shift; if seated, write ONLY 'seated on a single plain unshaded wireframe cube'), "+
					"5) left_right_arm_elbow_wrist_five_finger_angles (exact elbow bend, forearm angle, wrist angle, finger curl), "+
					"6) left_right_leg_knee_ankle_angles (stance width, knee bend, foot angle; omit if cropped out), "+
					"7) build ('gender: male' or 'gender: female'). "+
					"ABSOLUTE PROHIBITION: NEVER mention hair, bun, bangs, glasses, sunglasses, eyes, nose, mouth, ears, T-shirt, jacket, collar, sleeves, zipper, wrinkles, shoes, laces, backpack, bag, strap, cord, trekking pole, keychain, rock, bench, tree, leaves, grass, mountain, foreground blur, shadows, or colors.",
				260,
			)
			if poseSpec == "" && len(refs) > 0 {
				http.Error(w, "vlm pose kinematics extraction failed", http.StatusBadGateway)
				return
			}
			specText := poseSpec
			if specText == "" {
				specText = prompt
			}

			lowPrompt := strings.ToLower(prompt)
			lowSpec := strings.ToLower(specText)
			isHeadlessCrop := strings.Contains(lowPrompt, "headless crop only") ||
				strings.Contains(lowSpec, "headless_crop") ||
				strings.Contains(lowSpec, "headless closeup") ||
				strings.Contains(lowSpec, "headless close-up")

			var useRefs []string
			var mergedPrompt string
			const absoluteNegative = "ABSOLUTE NEGATIVE CONSTRAINTS: STRICTLY NO clothes, NO T-shirt, NO jacket, NO collar, NO sleeves, NO zippers, NO fabric folds, NO hair, NO bangs, NO bun, NO eyebrows, NO eyes, NO nose, NO mouth, NO ears, NO glasses/sunglasses, NO hat, NO shoes/laces/soles, NO backpack, NO shoulder/crossbody strap, NO trekking poles, NO bags/keychains, NO rocks/trees/leaves/grass/scenery, NO foreground blur, NO shadows, NO text, NO border."
			if isHeadlessCrop {
				mergedPrompt = fmt.Sprintf(
					"Pure monochrome technical art-school anatomical croquis close-up line drawing (#000000 crisp uniform black outlines ONLY on a 100%% solid #FFFFFF pure white 3:4 canvas; ZERO gray shading, ZERO tonal fill, ZERO cross-hatching, ZERO color). "+
						"Depict ONLY the bare, smooth, featureless white anatomical mannequin limb/hand/foot segments matching this exact cropped framing and joint geometry (do NOT zoom out or invent a head/full body): %s. "+
						"Use clean ball-joint segment rings and simple geometric contours ONLY. %s",
					specText, absoluteNegative,
				)
			} else if styleRefDataURI != "" {
				useRefs = []string{styleRefDataURI}
				mergedPrompt = fmt.Sprintf(
					"Pure monochrome technical art-school croquis mannequin line drawing (#000000 crisp uniform black outlines ONLY on a 100%% solid #FFFFFF pure white 3:4 canvas with ~10%% clean white margin on all sides; ZERO gray shading, ZERO tonal fill, ZERO color), matching the clean line-art style of Image 1. "+
						"Subject: A single bare, rigid, smooth white ball-jointed anatomical artist mannequin with clean torso/pelvis centerline axes, spherical ball-joint rings, articulated five-finger hands, and smooth featureless geometric wedge shoe-last feet. "+
						"Head Rule: Completely bald, smooth, featureless egg-shaped mannequin head with ONLY two thin perpendicular construction crosshair lines showing head tilt and facing direction. "+
						"Exact Pose Kinematics: %s. %s",
					specText, absoluteNegative,
				)
			} else {
				mergedPrompt = fmt.Sprintf(
					"Pure monochrome technical art-school croquis mannequin line drawing (#000000 crisp uniform black outlines ONLY on a 100%% solid #FFFFFF pure white 3:4 canvas with ~10%% clean white margin on all sides; ZERO gray shading, ZERO tonal fill, ZERO cross-hatching, ZERO color). "+
						"Subject: A single bare, rigid, smooth white ball-jointed anatomical artist mannequin with clean torso/pelvis centerline axes, spherical ball-joint rings at shoulders/elbows/wrists/hips/knees/ankles, articulated five-finger mannequin hands, and smooth featureless geometric wedge shoe-last feet (NO laces, NO sole treads). "+
						"Head Rule: Completely bald, smooth, featureless egg-shaped mannequin head with ONLY two thin perpendicular construction crosshair lines showing head tilt and facing direction (STRICTLY NO hair, NO bangs, NO bun, NO eyebrows, NO eyes, NO nose, NO mouth, NO ears, NO glasses/sunglasses, NO hat). "+
						"Exact Pose Kinematics: %s. %s",
					specText, absoluteNegative,
				)
			}

			done, err = submitAndPoll(mergedPrompt, useRefs)
			if err != nil {
				done, err = submitAndPoll(mergedPrompt, nil)
			}
		}

		if err != nil {
			http.Error(w, "image generation failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		img, err := s.decodeImageFromGatewayURL(r.Context(), 0, done.ResultURLs[0])
		if err != nil {
			http.Error(w, "decode upstream image failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			http.Error(w, "encode png failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Bridge-Model", imageModel)
		_, _ = w.Write(buf.Bytes())
	})

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sdCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sdCtx)
	}()
	log.Printf("▶ 本地资产提炼网关桥已启动: http://%s (生图=%s, VLM=%s)", listenAddr, imageModel, vlmModel)
	err := srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func resolveJdDistillStyleRefPath() string {
	// 默认不加载姿态参考图，避免 Comfly 模型照抄参考图固定站姿；仅在显式配置有效文件路径时启用。
	envPath := strings.TrimSpace(os.Getenv("JD_DISTILL_STYLE_REF_PATH"))
	if envPath == "" || envPath == "/dev/null" {
		return ""
	}
	if _, err := os.Stat(envPath); err != nil {
		return ""
	}
	return envPath
}
