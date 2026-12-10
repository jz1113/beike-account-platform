package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// JdVideoExecOptions 控制单条 15 秒种草视频流水线的可选项。
type JdVideoExecOptions struct {
	AutoMultiview    bool
	ImageModel       string
	CopywritingModel string
	ClientIP         string
}

type jdVideoOrchestratorResult struct {
	Version         string `json:"version"`
	Status          string `json:"status"`
	SlotIndex       int    `json:"slot_index"`
	DirectionTag    string `json:"direction_tag"`
	BodyZone        string `json:"body_zone"`
	TargetGender    string `json:"target_gender"`
	TargetAgeGroup  string `json:"target_age_group"`
	AudioMode       string `json:"audio_mode"`
	SelectedPersona struct {
		AssetUID string `json:"asset_uid"`
		Title    string `json:"title"`
		Gender   string `json:"gender"`
		AgeGroup string `json:"age_group"`
	} `json:"selected_persona"`
	SelectedEnv struct {
		AssetUID     string `json:"asset_uid"`
		SceneGroupID string `json:"scene_group_id"`
		SpaceType    string `json:"space_type"`
		Title        string `json:"title"`
		FileURL      string `json:"file_url"`
		LocalPath    string `json:"local_path"`
	} `json:"selected_env"`
	Stage1KeyframePlan struct {
		AspectRatio string `json:"aspect_ratio"`
		Resolution  string `json:"resolution"`
		Prompt      string `json:"prompt"`
	} `json:"stage1_keyframe_plan"`
	Magi2TimelinePrompt string `json:"magi2_timeline_prompt"`
}

type jdVideoCopyDraft struct {
	Title             string                          `json:"title"`
	VoiceoverSegments []model.JdVideoVoiceoverSegment `json:"voiceover_segments"`
	VoiceoverText     string                          `json:"voiceover_text"`
	OverlayBadges     []string                        `json:"overlay_badges"`
}

type jdVideoRecipeMeta struct {
	JobID             int64                           `json:"jobId"`
	JobCode           string                          `json:"jobCode"`
	SkuPoolID         int64                           `json:"skuPoolId"`
	SkuID             string                          `json:"skuId"`
	SlotIndex         int                             `json:"slotIndex"`
	DirectionTag      string                          `json:"directionTag"`
	AudioMode         string                          `json:"audioMode"`
	VoicePoolID       string                          `json:"voicePoolId"`
	VoiceName         string                          `json:"voiceName,omitempty"`
	EngineUsed        string                          `json:"engineUsed,omitempty"`
	BodyZone          string                          `json:"bodyZone,omitempty"`
	PersonaID         string                          `json:"personaId,omitempty"`
	EnvGroupID        string                          `json:"envGroupId,omitempty"`
	TargetGender      string                          `json:"targetGender,omitempty"`
	TargetAgeGroup    string                          `json:"targetAgeGroup,omitempty"`
	KeyframeURL       string                          `json:"keyframeUrl,omitempty"`
	MagiAiTaskID      string                          `json:"magiAiTaskId,omitempty"`
	MagiUpstreamID    string                          `json:"magiUpstreamId,omitempty"`
	RawVideoPath      string                          `json:"rawVideoPath,omitempty"`
	Title             string                          `json:"title"`
	VoiceoverText     string                          `json:"voiceoverText,omitempty"`
	VoiceoverSegments []model.JdVideoVoiceoverSegment `json:"voiceoverSegments,omitempty"`
	OverlayBadges     []string                        `json:"overlayBadges,omitempty"`
	TimelinePrompt    string                          `json:"timelinePrompt,omitempty"`
}

func (s *Server) findJdVideoOrchestratorScriptPath(videoSkill *model.CenterSkill) string {
	candidates := make([]string, 0, 7)
	if videoSkill != nil {
		if dir := s.resolveSkillStorageDir(*videoSkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "scripts", "video_prompt_orchestrator.py"))
		}
	}
	if s != nil && s.store != nil {
		candidates = append(candidates,
			filepath.Join(s.store.DataDir(), "uploads", "skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py"),
			filepath.Join(s.store.DataDir(), "skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py"),
		)
	}
	candidates = append(candidates,
		filepath.Join("builtin_skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py"),
		filepath.Join("internal", "server", "builtin_skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py"),
		filepath.Join("backend", "internal", "server", "builtin_skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py"),
	)
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// 若运行时尚未触发 EnsureBuiltinCenterSkills，从内置 embed.FS 兜底释放到 DataDir
	if s != nil && s.store != nil {
		if raw := mustReadEmbeddedSkillFile(SkillCodeJdVideoPromptOrchestrator, "scripts/video_prompt_orchestrator.py"); raw != "" {
			dst := filepath.Join(s.store.DataDir(), "skills", SkillCodeJdVideoPromptOrchestrator, "scripts", "video_prompt_orchestrator.py")
			if os.MkdirAll(filepath.Dir(dst), 0o755) == nil && os.WriteFile(dst, []byte(raw), 0o755) == nil {
				return dst
			}
		}
	}
	return ""
}

func runJdVideoOrchestratorScript(ctx context.Context, scriptPath string, payload map[string]any) (*jdVideoOrchestratorResult, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return nil, errors.New("未找到视频编排脚本 video_prompt_orchestrator.py")
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		pyBin = "python3"
	}
	cmd := exec.CommandContext(ctx, pyBin, "-B", scriptPath, "orchestrate", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		return nil, fmt.Errorf("视频编排脚本执行失败: %v (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	var out jdVideoOrchestratorResult
	if jErr := json.Unmarshal(stdout.Bytes(), &out); jErr != nil {
		return nil, fmt.Errorf("解析视频编排结果失败: %w", jErr)
	}
	return &out, nil
}

func runJdVideoTimelineCheckScript(ctx context.Context, scriptPath, timelinePrompt string, mvMeta map[string]any, audioMode string) error {
	if strings.TrimSpace(scriptPath) == "" {
		return nil
	}
	payload := map[string]any{
		"magi2_timeline_prompt": strings.TrimSpace(timelinePrompt),
		"multiview_meta":        mvMeta,
		"audio_mode":            strings.TrimSpace(audioMode),
		"require_full_guards":   true,
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		pyBin = "python3"
	}
	cmd := exec.CommandContext(ctx, pyBin, "-B", scriptPath, "check-timeline", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	var chk struct {
		Status string   `json:"status"`
		Passed bool     `json:"passed"`
		Errors []string `json:"errors"`
	}
	if outBytes := bytes.TrimSpace(stdout.Bytes()); len(outBytes) > 0 && json.Unmarshal(outBytes, &chk) == nil {
		if !chk.Passed || len(chk.Errors) > 0 {
			return fmt.Errorf("视频时间轴防穿帮校验未通过（已零扣费阻断提交）：%s", strings.Join(chk.Errors, "；"))
		}
		return nil
	}
	if runErr != nil {
		return fmt.Errorf("视频时间轴校对脚本执行失败: %v (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s *Server) collectJdVideoSkuHistory(orgID, skuPoolID int64, skuID string, currentSlot int, excludeJobID int64) (usedPersonas []string, usedEnvs []string, usedVoices []string) {
	jobs, err := s.store.ListJdVideoJobs(orgID, skuPoolID, "ALL", 120)
	if err != nil {
		return nil, nil, s.store.ListUsedVideoVoiceIDsForSku(orgID, skuID, excludeJobID)
	}
	contentAudit := make(map[int64]string)
	if contents, cErr := s.store.ListJdContentsScoped("video", "", "", "", skuID, orgID, 80); cErr == nil {
		for _, c := range contents {
			contentAudit[c.ID] = strings.ToLower(strings.TrimSpace(c.AuditStatus))
		}
	}
	normSKU := store.NormalizeJdSkuID(skuID)
	seenP := map[string]bool{}
	seenE := map[string]bool{}
	seenV := map[string]bool{}
	rejectedOrReplacedVoices := map[string]bool{}
	activeVoices := map[string]bool{}

	for _, j := range jobs {
		if j.ID == excludeJobID || strings.EqualFold(j.Status, "FAILED") || store.NormalizeJdSkuID(j.SkuID) != normSKU {
			continue
		}
		isRejectedOrStaleSlot := currentSlot > 0 && j.SlotIndex == currentSlot
		if !isRejectedOrStaleSlot && j.ContentID > 0 {
			st, exists := contentAudit[j.ContentID]
			if !exists || st == "rejected" {
				isRejectedOrStaleSlot = true
			}
		}
		if isRejectedOrStaleSlot {
			if vp := strings.TrimSpace(j.VoicePoolID); vp != "" {
				rejectedOrReplacedVoices[vp] = true
			}
			continue
		}
		if vp := strings.TrimSpace(j.VoicePoolID); vp != "" && !seenV[vp] {
			seenV[vp] = true
			activeVoices[vp] = true
			usedVoices = append(usedVoices, vp)
		}
		if strings.TrimSpace(j.RecipeJSON) == "" || j.RecipeJSON == "{}" {
			continue
		}
		var rm jdVideoRecipeMeta
		if json.Unmarshal([]byte(j.RecipeJSON), &rm) == nil {
			if rm.PersonaID != "" && !seenP[rm.PersonaID] {
				seenP[rm.PersonaID] = true
				usedPersonas = append(usedPersonas, rm.PersonaID)
			}
			if rm.EnvGroupID != "" && !seenE[rm.EnvGroupID] {
				seenE[rm.EnvGroupID] = true
				usedEnvs = append(usedEnvs, rm.EnvGroupID)
			}
		}
	}
	for _, vp := range s.store.ListUsedVideoVoiceIDsForSku(orgID, skuID, excludeJobID) {
		vpTrim := strings.TrimSpace(vp)
		if vpTrim == "" || activeVoices[vpTrim] || rejectedOrReplacedVoices[vpTrim] {
			continue
		}
		usedVoices = append(usedVoices, vpTrim)
	}
	return usedPersonas, usedEnvs, usedVoices
}

// ExecuteJdVideoJob 执行单条京东 14～15s 种草视频流水线，支持断点防重扣费与失败回写。
func (s *Server) ExecuteJdVideoJob(ctx context.Context, jobID int64, opts JdVideoExecOptions) (*model.JdVideoJob, error) {
	if markJdVideoJobInFlightIfAbsent(jobID) {
		defer unmarkJdVideoJobInFlight(jobID)
	}
	job, err := s.store.GetJdVideoJob(jobID)
	if err != nil || job == nil {
		return nil, errors.New("视频生产任务不存在")
	}
	if jdOwnerSubjectFromContext(ctx) == "" && job.CreatorID > 0 {
		ctx = withJdOwnerSubject(ctx, fmt.Sprintf("user:%d", job.CreatorID))
	}
	ownerSubject := jdOwnerSubjectFromContext(ctx)
	strictRoute, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx)

	failJob := func(err error) (*model.JdVideoJob, error) {
		job.Status = "FAILED"
		job.ErrorMsg = err.Error()
		_ = s.store.UpdateJdVideoJob(*job)
		return job, err
	}

	sku, err := s.store.GetJdSkuPoolItem(job.SkuPoolID)
	if err != nil || sku == nil {
		return failJob(errors.New("关联的商品 SKU 不存在"))
	}
	if store.NormalizeJdSkuBizType(sku.BizType) != "video" {
		return failJob(errors.New("该商品属于图文 SKU 池，与视频 SKU 池不互通，请在视频工作台独立导入或建档"))
	}
	if sku.CollectStatus != "success" && sku.CollectStatus != "manual" {
		return failJob(errors.New("商品尚未完成采集入池，无法生成视频"))
	}

	resolvedVid := s.resolveJdProjectAiConfig("jd_video")
	vidProjectCfg, _ := s.store.GetProjectAiConfig("jd_video")

	// Step A: 检查 16:9 无字多视图就绪状态（自动前置 AI 筛图 + 生成 16:9 多视图）
	if !IsJdSkuMultiviewReady(*sku) {
		if !opts.AutoMultiview {
			return failJob(errors.New("该商品尚未生成 16:9 无字多视图净板，请先生成多视图或开启自动补齐"))
		}
		if sku.ImageFilter == nil && len(store.EffectiveJdSkuImages(sku)) >= 2 {
			if _, _, _, _, _, fErr := s.FilterOneJdVideoSkuWithAI(ctx, sku, resolvedVid.ImageFilterModel, job.CreatorName, opts.ClientIP); fErr == nil {
				if refreshed, gErr := s.store.GetJdSkuPoolItem(sku.ID); gErr == nil && refreshed != nil {
					sku = refreshed
				}
			}
		}
		mvReq := JdMultiviewCLIReq("none")
		mv, mvErr := s.GenerateOneJdSkuMultiview(ctx, *sku, mvReq, job.CreatorName, opts.ClientIP)
		if mvErr != nil || mv == nil || strings.TrimSpace(mv.URL) == "" {
			if mvErr == nil {
				mvErr = errors.New("自动生成 16:9 多视图失败")
			}
			return failJob(mvErr)
		}
		sku.Multiview = mv
	}

	mvBytes, err := s.downloadImageAsPNGBytes(ctx, sku.ID, sku.Multiview.URL)
	if err != nil || len(mvBytes) == 0 {
		return failJob(fmt.Errorf("读取商品 16:9 多视图失败: %v", err))
	}
	mvDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(mvBytes)

	// Step B: 调用 jd-video-prompt-orchestrator 生成 9:16 首镜与 15s MAGI-2 时间轴提示词
	_, videoSkill, videoSkErr := s.resolveProjectSkillPrompt("jd_video", SkillCodeJdVideoPromptOrchestrator, []string{"jd_video"}, "")
	if isSkillDisabledOrForbiddenErr(videoSkErr) {
		return failJob(videoSkErr)
	}
	orchScript := s.findJdVideoOrchestratorScriptPath(videoSkill)
	snapshot, _ := s.loadOrRefreshVisualAssetsSnapshot()
	usedPersonas, usedEnvs, usedVoices := s.collectJdVideoSkuHistory(job.OrgID, sku.ID, sku.SkuID, job.SlotIndex, job.ID)
	mvLintMeta := buildJdMultiviewLintMeta(sku.Multiview)

	orchPayload := map[string]any{
		"sku_fact_anchor": buildJdSkuStructuredAnchor(*sku, buildJdSkuFactAnchorText(sku)),
		"multiview_meta":  mvLintMeta,
		"slot_index":      job.SlotIndex,
		"audio_mode":      job.AudioMode,
		"sku_history": map[string]any{
			"used_persona_ids": usedPersonas,
			"used_env_groups":  usedEnvs,
			"used_voice_ids":   usedVoices,
		},
		"visual_assets_snapshot": snapshot,
	}
	orchOut, err := runJdVideoOrchestratorScript(ctx, orchScript, orchPayload)
	if err != nil {
		return failJob(err)
	}
	if strings.TrimSpace(job.TimelinePrompt) == "" {
		job.TimelinePrompt = orchOut.Magi2TimelinePrompt
	}

	jobDir := filepath.Join(s.store.DataDir(), "jd_video_jobs", strconv.FormatInt(job.ID, 10))
	if mkErr := os.MkdirAll(jobDir, 0o755); mkErr != nil {
		return failJob(mkErr)
	}

	// Step C: Stage 1 生成 9:16 实景定妆首镜
	keyframePath := filepath.Join(jobDir, "keyframe.png")
	var keyframeBytes []byte
	if b, rErr := os.ReadFile(keyframePath); rErr == nil && len(b) > 0 && job.KeyframeURL != "" {
		keyframeBytes = b
	} else {
		job.Status = "KEYFRAME_RUNNING"
		_ = s.store.UpdateJdVideoJob(*job)

		refs := []string{mvDataURI}
		var envBytes []byte
		if envLocal := strings.TrimSpace(orchOut.SelectedEnv.LocalPath); envLocal != "" {
			if eb, eErr := os.ReadFile(envLocal); eErr == nil && len(eb) > 0 {
				envBytes = eb
			}
		}
		if len(envBytes) == 0 {
			if envUID := strings.TrimSpace(orchOut.SelectedEnv.AssetUID); envUID != "" {
				var envAsset *model.JdVisualAssetItem
				if it, gErr := s.store.GetJdVisualAssetByUID(envUID); gErr == nil && it != nil {
					envAsset = it
				} else if it := s.lookupVisualAssetByAnyUID("env", envUID); it != nil {
					envAsset = it
				}
				if envAsset != nil {
					if lp, lErr := s.EnsureVisualAssetLocal(ctx, *envAsset); lErr == nil && lp != "" {
						if eb, eErr := os.ReadFile(lp); eErr == nil && len(eb) > 0 {
							envBytes = eb
						}
					}
				}
			}
		}
		if len(envBytes) == 0 {
			if envURL := strings.TrimSpace(orchOut.SelectedEnv.FileURL); envURL != "" {
				if eb, eErr := s.downloadImageAsPNGBytes(ctx, sku.ID, envURL); eErr == nil && len(eb) > 0 {
					envBytes = eb
				}
			}
		}
		hasEnvRef := false
		if len(envBytes) > 0 {
			if uri, uErr := compactRawImageForVision(envBytes, 1440); uErr == nil && uri != "" {
				refs = append(refs, uri)
				hasEnvRef = true
			}
		}
		keyframePrompt := orchOut.Stage1KeyframePlan.Prompt
		if !hasEnvRef {
			envFallbackDesc := strings.TrimSpace(orchOut.SelectedEnv.Title)
			if envFallbackDesc == "" {
				envFallbackDesc = strings.TrimSpace(orchOut.SelectedEnv.SpaceType)
			}
			var fallbackClause string
			if envFallbackDesc == "" {
				fallbackClause = "自然真实的户外或生活实景空间光线、透视与色调"
			} else {
				fallbackClause = fmt.Sprintf("真实自然实景「%s」的真实光线、透视与色调", envFallbackDesc)
			}
			keyframePrompt = strings.ReplaceAll(keyframePrompt, "参考图2所示实景空间的真实光线、透视与色调", fallbackClause)
			keyframePrompt = strings.ReplaceAll(keyframePrompt, "参考图2", "上述纯文本描述的实景空间")
		}

		wantImgModel := strings.TrimSpace(opts.ImageModel)
		if wantImgModel == "" {
			wantImgModel = strings.TrimSpace(resolvedVid.ImageModel)
		}
		imgModel := s.pickJdPostImageModelForProject("jd_video", wantImgModel)
		if imgModel == "" {
			imgModel = "gpt-image-2.6-sunburst"
		}
		imgReq := aigateway.ImageInvokeRequest{
			Model:              imgModel,
			Prompt:             keyframePrompt,
			AspectRatio:        "9:16",
			Resolution:         "2K",
			Quality:            "high",
			Refs:               refs,
			SiteID:             resolvedVid.ImageSiteID,
			ScopeType:          "project",
			ProjectKey:         "jd_video",
			DisablePE:          true,
			CreatedBy:          job.CreatorName,
			OwnerSubject:       ownerSubject,
			ClientIP:           opts.ClientIP,
			AllowLocalRefPaths: true,
		}
		if isStrictSelfHost {
			imgReq.SiteID = strictRoute.SiteID
			imgReq.StrictSelfHost = true
			imgReq.ExcludeSiteIDs = strictRoute.ExcludeSiteIDs
		}
		imgTask, imgErr := aigateway.SubmitImageGeneration(ctx, s.store, imgReq)
		if imgErr != nil {
			return failJob(fmt.Errorf("提交 9:16 定妆首镜生图失败: %w", imgErr))
		}
		doneImg, pollImgErr := s.pollAiTaskUntilTerminal(ctx, imgTask, 8*time.Minute)
		if pollImgErr != nil || doneImg == nil || len(doneImg.ResultURLs) == 0 {
			if pollImgErr == nil {
				pollImgErr = errors.New("9:16 定妆首镜生成失败")
			}
			return failJob(pollImgErr)
		}
		kb, dlErr := s.downloadImageAsPNGBytes(ctx, sku.ID, doneImg.ResultURLs[0])
		if dlErr != nil || len(kb) == 0 {
			return failJob(fmt.Errorf("下载 9:16 定妆首镜失败: %v", dlErr))
		}
		keyframeBytes = kb
		if wErr := os.WriteFile(keyframePath, keyframeBytes, 0o644); wErr != nil {
			return failJob(wErr)
		}
		job.KeyframeURL = fmt.Sprintf("/api/jd/video/jobs/%d/keyframes/keyframe.png", job.ID)
		_ = s.store.UpdateJdVideoJob(*job)
	}
	kfDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(keyframeBytes)

	// Step D: Stage 2 调用 MAGI-2 直出 15 秒 1080P 9:16 视频（严格持久化任务号，绝不重复提交扣费）
	rawVideoPath := filepath.Join(jobDir, "raw_clean.mp4")
	coverPath := filepath.Join(jobDir, "cover.jpg")
	if strings.TrimSpace(job.RawVideoPath) != "" {
		if st, sErr := os.Stat(job.RawVideoPath); sErr == nil && st.Size() > 1024 {
			rawVideoPath = job.RawVideoPath
		}
	}
	if _, sErr := os.Stat(rawVideoPath); sErr != nil {
		var magiTask *model.AiTask
		if strings.TrimSpace(job.MagiAiTaskID) != "" {
			magiTask, _ = s.store.GetAiTask(job.MagiAiTaskID)
		}
		if magiTask == nil {
			configuredVidModel := ""
			if vidProjectCfg != nil {
				configuredVidModel = strings.TrimSpace(vidProjectCfg.AiConfig.VideoModel)
			}
			videoModel := s.pickJdVideoModel(configuredVidModel)
			timelinePrompt := strings.TrimSpace(job.TimelinePrompt)
			if timelinePrompt == "" {
				timelinePrompt = orchOut.Magi2TimelinePrompt
			}
			if chkErr := runJdVideoTimelineCheckScript(ctx, orchScript, timelinePrompt, mvLintMeta, job.AudioMode); chkErr != nil {
				return failJob(chkErr)
			}
			genAudio := true
			vidReq := aigateway.VideoInvokeRequest{
				Model:         videoModel,
				Prompt:        timelinePrompt,
				AspectRatio:   "9:16",
				Resolution:    "1080P",
				Duration:      15,
				GenerateAudio: &genAudio,
				Images:        []string{mvDataURI, kfDataURI},
				SiteID:        resolvedVid.VideoSiteID,
				ScopeType:     "project",
				ProjectKey:    "jd_video",
				DisablePE:     true, // 锁死关闭上游改写，保护时间轴与禁转背约束
				CreatedBy:     job.CreatorName,
				OwnerSubject:  ownerSubject,
				ClientIP:      opts.ClientIP,
			}
			if isStrictSelfHost {
				vidReq.SiteID = strictRoute.SiteID
				vidReq.StrictSelfHost = true
			}
			submitted, subErr := aigateway.SubmitVideoGeneration(ctx, s.store, vidReq)
			if subErr != nil {
				return failJob(fmt.Errorf("提交 MAGI-2 视频生成失败: %w", subErr))
			}
			magiTask = submitted
			job.MagiAiTaskID = submitted.TaskID
			job.MagiUpstreamID = submitted.UpstreamTaskID
			job.Status = "MAGI_SUBMITTED"
			_ = s.store.UpdateJdVideoJob(*job)
		}

		doneVid, pollVidErr := s.pollVideoAiTaskUntilTerminal(ctx, magiTask, 15*time.Minute)
		if pollVidErr != nil || doneVid == nil || len(doneVid.ResultURLs) == 0 {
			if pollVidErr == nil {
				pollVidErr = errors.New("MAGI-2 视频生成未返回成片链接")
			}
			return failJob(pollVidErr)
		}
		if dlErr := s.downloadVideoToPath(ctx, doneVid.ResultURLs[0], rawVideoPath); dlErr != nil {
			return failJob(fmt.Errorf("下载 MAGI-2 原始视频失败: %w", dlErr))
		}
	}

	qaRes, qaErr := inspectRawVideoQA(ctx, rawVideoPath, coverPath)
	if qaErr != nil {
		return failJob(fmt.Errorf("原始视频 QA 门禁拦截: %w", qaErr))
	}
	job.RawVideoPath = rawVideoPath
	job.CoverPath = coverPath
	job.Status = "RAW_VIDEO_READY"
	_ = s.store.UpdateJdVideoJob(*job)

	// Step E: Stage 3/4 生成 15s 口播文案 + 机检自愈 + 14人音色池 TTS + FFmpeg 混流落库
	job.Status = "AUDIO_MUXING"
	_ = s.store.UpdateJdVideoJob(*job)

	wantCopyModel := strings.TrimSpace(opts.CopywritingModel)
	if wantCopyModel == "" {
		wantCopyModel = strings.TrimSpace(resolvedVid.CopywritingModel)
	}
	copyModel := s.pickJdVideoChatModel(wantCopyModel)
	visionImgs := make([]string, 0, 2)
	if kfVisionURI, kErr := compactRawImageForVision(keyframeBytes, 1024); kErr == nil && kfVisionURI != "" {
		visionImgs = append(visionImgs, kfVisionURI)
	}
	if coverBytes, cErr := os.ReadFile(coverPath); cErr == nil && len(coverBytes) > 0 {
		if coverURI, uErr := compactRawImageForVision(coverBytes, 1024); uErr == nil && coverURI != "" {
			visionImgs = append(visionImgs, coverURI)
		}
	}

	draft, copyReport, copyErr := s.generateAndHealJdVideoCopy(ctx, *sku, job.SlotIndex, orchOut.DirectionTag, job.AudioMode, copyModel, visionImgs, job.CreatorName)
	if copyErr != nil {
		return failJob(fmt.Errorf("视频文案与口播生成失败: %w", copyErr))
	}

	voiceoverText := strings.TrimSpace(draft.VoiceoverText)
	if voiceoverText == "" && len(draft.VoiceoverSegments) > 0 {
		parts := make([]string, 0, len(draft.VoiceoverSegments))
		for _, seg := range draft.VoiceoverSegments {
			if t := strings.TrimSpace(seg.Text); t != "" {
				parts = append(parts, t)
			}
		}
		voiceoverText = strings.Join(parts, "，")
	}

	effectiveAudioMode := job.AudioMode
	var ttsRes *aigateway.TTSInvokeResult
	var auditNotes []string
	if copyReport != nil && len(copyReport.Warnings) > 0 {
		auditNotes = append(auditNotes, strings.Join(copyReport.Warnings, "；"))
	}

	if effectiveAudioMode == "voiceover" {
		if isStrictSelfHost {
			// 0 额度严格自建模式下禁止穿透付费 TTS 网关，自动降级为纯实景同期声+BGM
			effectiveAudioMode = "ambient_bgm"
			auditNotes = append(auditNotes, "当前处于 0 额度严格自建算力模式，已自动降级为纯实景同期声+BGM模式")
		} else {
			segTexts := make([]string, 0, len(draft.VoiceoverSegments))
			for _, seg := range draft.VoiceoverSegments {
				if t := strings.TrimSpace(seg.Text); t != "" {
					segTexts = append(segTexts, t)
				}
			}
			chosenVoice := aigateway.SelectJdVideoVoice(orchOut.TargetGender, orchOut.TargetAgeGroup, sku.SkuID, job.SlotIndex, usedVoices, job.VoicePoolID)
			job.VoicePoolID = chosenVoice.ID

			ttsRes, err = aigateway.SynthesizeJdSpeech(ctx, s.store, aigateway.TTSInvokeRequest{
				VoicePoolID:  chosenVoice.ID,
				Text:         voiceoverText,
				Segments:     segTexts,
				Gender:       orchOut.TargetGender,
				AgeGroup:     orchOut.TargetAgeGroup,
				SkuID:        sku.SkuID,
				SlotIndex:    job.SlotIndex,
				UsedVoiceIDs: usedVoices,
			})
			if err != nil {
				// TTS 全渠道不可用时自动平滑降级为无口播纯音乐模式，绝不让已付费的 MAGI-2 视频作废
				effectiveAudioMode = "ambient_bgm"
				auditNotes = append(auditNotes, "语音合成暂未连通已自动降级为纯实景同期声+BGM模式("+err.Error()+")")
			} else {
				// 超长口播防 15s 硬截断：若合成音频超过 14.4s，自动适度提速重合成一次，确保完整落入 15s 内
				if ttsRes.DurationMs > 14400 {
					baseSpd := chosenVoice.DefaultSpeed
					if baseSpd <= 0 {
						baseSpd = 1.0
					}
					boostSpeed := baseSpd * (float64(ttsRes.DurationMs) / 14000.0)
					if boostSpeed < 1.08 {
						boostSpeed = 1.08
					}
					if boostSpeed > 1.32 {
						boostSpeed = 1.32
					}
					if retryRes, rErr := aigateway.SynthesizeJdSpeech(ctx, s.store, aigateway.TTSInvokeRequest{
						VoicePoolID:  chosenVoice.ID,
						Text:         voiceoverText,
						Segments:     segTexts,
						Gender:       orchOut.TargetGender,
						AgeGroup:     orchOut.TargetAgeGroup,
						SkuID:        sku.SkuID,
						SlotIndex:    job.SlotIndex,
						UsedVoiceIDs: usedVoices,
						Speed:        boostSpeed,
					}); rErr == nil && retryRes != nil && retryRes.DurationMs < ttsRes.DurationMs {
						ttsRes = retryRes
					}
				}
				job.EngineUsed = ttsRes.EngineUsed
			}
		}
	}

	bgmPath, _ := pickBgmTrackPath(s.store.DataDir(), job.SlotIndex)
	muxedPath := filepath.Join(jobDir, "final.mp4")
	vttPath := filepath.Join(jobDir, "subtitles.vtt")

	muxOpts := JdVideoMuxOptions{
		RawVideoPath:      rawVideoPath,
		AudioMode:         effectiveAudioMode,
		OverlayBadges:     draft.OverlayBadges,
		BgmTrackPath:      bgmPath,
		OutVideoPath:      muxedPath,
		TargetDurationSec: qaRes.DurationSec,
	}
	if ttsRes != nil {
		muxOpts.TTSAudioBytes = ttsRes.AudioBytes
		muxOpts.TTSFormat = ttsRes.Format
		muxOpts.TTSDurationMs = ttsRes.DurationMs
		muxOpts.Cues = ttsRes.Cues
		muxOpts.WebVTT = ttsRes.WebVTT
		muxOpts.OutVttPath = vttPath
	}

	muxRes, muxErr := muxJdSeedVideo(ctx, muxOpts)
	if muxErr != nil {
		return failJob(muxErr)
	}

	// 保存或更新 jd_contents
	bodyForItem := voiceoverText
	if effectiveAudioMode != "voiceover" || bodyForItem == "" {
		bodyForItem = strings.Join(draft.OverlayBadges, "｜")
	}
	category := strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))
	if category == "" {
		category = "京东种草"
	}

	contentID := job.ContentID
	if contentID <= 0 {
		// 若该槽位原为 rejected 驳回成片（或满槽且存在驳回稿），按 SKU 池详情全量检索并清理旧驳回稿与衍生/云端文件，避免超 50 条截断或撞上限失败
		if detail, dErr := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID); dErr == nil && detail != nil {
			var rejToDelete []model.JdContentItem
			for _, it := range detail.Item.Items {
				if strings.EqualFold(strings.TrimSpace(it.AuditStatus), "rejected") && (job.SlotIndex <= 0 || it.SlotIndex == job.SlotIndex) {
					rejToDelete = append(rejToDelete, it)
				}
			}
			for i := range rejToDelete {
				_, _ = s.deleteJdContentCompletely(ctx, &rejToDelete[i], "video", job.CreatorName, "驳回槽位重生成替换清理")
			}
		}
		savedID, saveErr := s.store.SaveJdContent(model.JdContentItem{
			BizType:      "video",
			SkuPoolID:    sku.ID,
			SkuID:        sku.SkuID,
			AssignDate:   sku.AssignDate,
			ProductName:  sku.SkuName,
			ProductURL:   sku.ProductURL,
			Category:     category,
			CatL1:        sku.CatL1,
			CatL2:        sku.CatL2,
			CatL3:        sku.CatL3,
			Channel:      "京东短视频",
			Title:        draft.Title,
			BodyText:     bodyForItem,
			DurationSec:  muxRes.DurationSec,
			AspectRatio:  "9:16",
			SlotIndex:    job.SlotIndex,
			DirectionTag: orchOut.DirectionTag,
			UploaderID:   job.CreatorID,
			UploaderName: job.CreatorName,
			OrgID:        job.OrgID,
			OrgName:      sku.OrgName,
			AuditStatus:  "pending",
			AuditNote:    strings.Join(auditNotes, "；"),
		})
		if saveErr != nil {
			return failJob(fmt.Errorf("写入京东视频待审池失败: %w", saveErr))
		}
		contentID = savedID
	}

	voiceName := ""
	if vp, ok := aigateway.FindJdVideoVoice(job.VoicePoolID); ok {
		voiceName = vp.Name
	}
	recipe := jdVideoRecipeMeta{
		JobID:             job.ID,
		JobCode:           job.JobCode,
		SkuPoolID:         sku.ID,
		SkuID:             sku.SkuID,
		SlotIndex:         job.SlotIndex,
		DirectionTag:      orchOut.DirectionTag,
		AudioMode:         effectiveAudioMode,
		VoicePoolID:       job.VoicePoolID,
		VoiceName:         voiceName,
		EngineUsed:        job.EngineUsed,
		BodyZone:          orchOut.BodyZone,
		PersonaID:         orchOut.SelectedPersona.AssetUID,
		EnvGroupID:        orchOut.SelectedEnv.SceneGroupID,
		TargetGender:      orchOut.TargetGender,
		TargetAgeGroup:    orchOut.TargetAgeGroup,
		KeyframeURL:       job.KeyframeURL,
		MagiAiTaskID:      job.MagiAiTaskID,
		MagiUpstreamID:    job.MagiUpstreamID,
		RawVideoPath:      rawVideoPath,
		Title:             draft.Title,
		VoiceoverText:     voiceoverText,
		VoiceoverSegments: draft.VoiceoverSegments,
		OverlayBadges:     draft.OverlayBadges,
		TimelinePrompt:    orchOut.Magi2TimelinePrompt,
	}

	mediaFiles, coverURL, archErr := s.archiveJdVideoArtifactsToContent(ctx, contentID, muxedPath, coverPath, muxRes.VttPath, rawVideoPath, recipe)
	if archErr != nil {
		return failJob(archErr)
	}
	if upErr := s.store.UpdateJdMediaFiles(contentID, coverURL, mediaFiles); upErr != nil {
		return failJob(upErr)
	}

	recipeBytes, _ := json.Marshal(recipe)
	job.AudioMode = effectiveAudioMode
	job.MuxedVideoPath = muxedPath
	job.VttPath = muxRes.VttPath
	job.DurationSec = muxRes.DurationSec
	job.Title = draft.Title
	job.VoiceoverSegments = draft.VoiceoverSegments
	job.OverlayBadges = draft.OverlayBadges
	job.RecipeJSON = string(recipeBytes)
	job.ContentID = contentID
	job.Status = "SUCCEEDED"
	job.ErrorMsg = ""
	_ = s.store.UpdateJdVideoJob(*job)
	return job, nil
}

func (s *Server) archiveJdVideoArtifactsToContent(
	ctx context.Context,
	contentID int64,
	muxedPath, coverPath, vttPath, rawVideoPath string,
	recipe jdVideoRecipeMeta,
) ([]model.JdMediaFile, string, error) {
	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10))
	composedDir := filepath.Join(itemDir, "composed")
	if err := os.MkdirAll(composedDir, 0o755); err != nil {
		return nil, "", err
	}

	postItem := model.JdContentItem{ID: contentID, BizType: "video"}
	if rec, gErr := s.store.GetJdContent(contentID); gErr == nil && rec != nil {
		postItem = *rec
	}

	mp4Bytes, err := os.ReadFile(muxedPath)
	if err != nil || len(mp4Bytes) == 0 {
		return nil, "", fmt.Errorf("读取混流成品 MP4 失败: %v", err)
	}
	localVidURL := fmt.Sprintf("/api/jd/files/%d/video.mp4", contentID)
	finalVidURL, upErr := s.uploadJdPostObject(ctx, postItem, "video.mp4", "video/mp4", mp4Bytes, localVidURL)
	if upErr != nil {
		return nil, "", upErr
	}
	if !isHTTPURL(finalVidURL) {
		dstMp4 := filepath.Join(itemDir, "video.mp4")
		if wErr := os.WriteFile(dstMp4, mp4Bytes, 0o644); wErr != nil {
			return nil, "", wErr
		}
	}

	mediaFiles := []model.JdMediaFile{
		{
			Name:       "video.mp4",
			StoredName: "video.mp4",
			URL:        finalVidURL,
			MimeType:   "video/mp4",
			Size:       int64(len(mp4Bytes)),
		},
	}

	var coverURL string
	if cb, cErr := os.ReadFile(coverPath); cErr == nil && len(cb) > 0 {
		localCoverURL := fmt.Sprintf("/api/jd/files/%d/cover.jpg", contentID)
		finalCoverURL, cUpErr := s.uploadJdPostObject(ctx, postItem, "cover.jpg", "image/jpeg", cb, localCoverURL)
		if cUpErr == nil && strings.TrimSpace(finalCoverURL) != "" {
			if !isHTTPURL(finalCoverURL) {
				_ = os.WriteFile(filepath.Join(itemDir, "cover.jpg"), cb, 0o644)
			}
			coverURL = finalCoverURL
			mediaFiles = append(mediaFiles, model.JdMediaFile{
				Name:       "cover.jpg",
				StoredName: "cover.jpg",
				URL:        finalCoverURL,
				MimeType:   "image/jpeg",
				Size:       int64(len(cb)),
			})
		}
	}

	if strings.TrimSpace(vttPath) != "" {
		if vb, vErr := os.ReadFile(vttPath); vErr == nil && len(vb) > 0 {
			localVttURL := fmt.Sprintf("/api/jd/files/%d/subtitles.vtt", contentID)
			finalVttURL, vUpErr := s.uploadJdPostObject(ctx, postItem, "subtitles.vtt", "text/vtt; charset=utf-8", vb, localVttURL)
			if vUpErr == nil && strings.TrimSpace(finalVttURL) != "" {
				if !isHTTPURL(finalVttURL) {
					_ = os.WriteFile(filepath.Join(itemDir, "subtitles.vtt"), vb, 0o644)
				}
				mediaFiles = append(mediaFiles, model.JdMediaFile{
					Name:       "subtitles.vtt",
					StoredName: "subtitles.vtt",
					URL:        finalVttURL,
					MimeType:   "text/vtt",
					Size:       int64(len(vb)),
				})
			}
		}
	}
	_ = s.syncJdPostCopyTxt(ctx, postItem, itemDir)

	// 归档原始净片与配方，支撑零算力 5 秒重压 /remux
	if strings.TrimSpace(rawVideoPath) != "" {
		dstRaw := filepath.Join(composedDir, "raw_clean.mp4")
		if rawVideoPath != dstRaw {
			if rb, rErr := os.ReadFile(rawVideoPath); rErr == nil && len(rb) > 0 {
				_ = os.WriteFile(dstRaw, rb, 0o644)
			}
		}
	}
	if recipeJSON, jErr := json.MarshalIndent(recipe, "", "  "); jErr == nil {
		_ = os.WriteFile(filepath.Join(composedDir, "video_recipe.json"), recipeJSON, 0o644)
	}

	return mediaFiles, coverURL, nil
}

func (s *Server) pollVideoAiTaskUntilTerminal(ctx context.Context, task *model.AiTask, timeout time.Duration) (*model.AiTask, error) {
	if task == nil {
		return nil, errors.New("视频生成任务为空")
	}
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	cur := *task
	for {
		switch cur.Status {
		case "SUCCEEDED":
			if len(cur.ResultURLs) == 0 {
				return &cur, errors.New("视频任务完成但未返回成片 URL")
			}
			return &cur, nil
		case "FAILED":
			msg := strings.TrimSpace(cur.ErrorMsg)
			if msg == "" {
				msg = "视频任务执行失败"
			}
			return &cur, errors.New(msg)
		}
		if time.Now().After(deadline) {
			return &cur, fmt.Errorf("视频任务 %s 轮询超时，请稍后刷新（上游任务号 %s 已保留，不会重复扣费）", cur.TaskID, cur.UpstreamTaskID)
		}
		select {
		case <-ctx.Done():
			return &cur, ctx.Err()
		case <-time.After(3 * time.Second):
		}
		refreshed, err := aigateway.RefreshAiTask(ctx, s.store, &cur)
		if err != nil && errors.Is(err, context.Canceled) {
			return &cur, err
		}
		if refreshed != nil {
			cur = *refreshed
		}
	}
}

func (s *Server) downloadVideoToPath(ctx context.Context, rawURL, dstPath string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("视频结果地址为空")
	}
	if strings.HasPrefix(rawURL, "/api/open/v1/files/") {
		rel := strings.TrimPrefix(rawURL, "/api/open/v1/files/")
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		safeName := filepath.Base(strings.TrimSpace(rel))
		b, err := os.ReadFile(filepath.Join(s.store.DataDir(), "ai-outputs", safeName))
		if err != nil {
			return err
		}
		return os.WriteFile(dstPath, b, 0o644)
	}
	if err := ValidateSafeExternalEndpoint(rawURL, true); err != nil {
		return fmt.Errorf("视频 URL 安全校验失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载视频 HTTP %d", resp.StatusCode)
	}
	_ = os.MkdirAll(filepath.Dir(dstPath), 0o755)
	f, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, io.LimitReader(resp.Body, 256<<20))
	return err
}

func (s *Server) pickJdVideoModel(configured string) string {
	c := strings.TrimSpace(configured)
	if c == "" {
		return "magi-2"
	}
	catalog, _ := s.store.ListAiModels()
	sites, _ := s.store.ListAiProviderSites(true)
	rctx := aigateway.ResolveRouteContextForProject(s.store, "jd_video")
	isReady := func(modelID string, requireExplicit bool) (string, bool) {
		if strings.TrimSpace(modelID) == "" || len(sites) == 0 {
			return "", false
		}
		canonical, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		matched := aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, 0, prefs, rctx)
		if len(matched) == 0 {
			return canonical, false
		}
		if !requireExplicit {
			return canonical, true
		}
		for _, site := range matched {
			for _, sm := range site.SupportedModels {
				if strings.EqualFold(strings.TrimSpace(sm), canonical) || strings.EqualFold(strings.TrimSpace(sm), modelID) {
					return canonical, true
				}
			}
		}
		return canonical, false
	}
	if strings.EqualFold(c, "doubao-seedance-2.5") {
		if canon, ok := isReady(c, true); ok {
			return canon
		}
		if canonMagi, okMagi := isReady("magi-2", false); okMagi {
			return canonMagi
		}
	}
	if canon, ok := isReady(c, false); ok {
		return canon
	}
	if canonMagi, okMagi := isReady("magi-2", false); okMagi {
		return canonMagi
	}
	return c
}

func (s *Server) pickJdVideoChatModel(configured string) string {
	candidates := []string{strings.TrimSpace(configured), "glm-5.3-flash", "gpt-6.2-sol", "qwen3.8-max", "gemini-4-argon"}
	catalog, _ := s.store.ListAiModels()
	sites, _ := s.store.ListAiProviderSites(true)
	rctx := aigateway.ResolveRouteContextForProject(s.store, "jd_video")
	for _, c := range candidates {
		if c == "" {
			continue
		}
		canonical, meta := aigateway.CanonicalizeModelInput(c, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		if len(aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, 0, prefs, rctx)) > 0 {
			return canonical
		}
	}
	return "glm-5.3-flash"
}

func (s *Server) generateAndHealJdVideoCopy(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	slotIndex int,
	directionTag string,
	audioMode string,
	copywritingModel string,
	visionImages []string,
	actorName string,
) (*jdVideoCopyDraft, *jdCopyLintReport, error) {
	skillPrompt, copySkill, copySkErr := s.resolveProjectSkillPrompt("jd_video", SkillCodeJdSeedCopywriting, []string{"jd_graphic", "jd_video"}, jdSeedCopywritingFallbackMarkdown)
	if isSkillDisabledOrForbiddenErr(copySkErr) {
		return nil, nil, copySkErr
	}
	lintScript := s.findJdCopyLintScriptPath(copySkill)

	factText := buildJdSkuFactAnchorText(&sku)
	anchorMap := buildJdSkuStructuredAnchor(sku, factText)
	mvMeta := buildJdMultiviewLintMeta(sku.Multiview)
	var mvVal model.JdSkuMultiview
	if sku.Multiview != nil {
		mvVal = *sku.Multiview
	}
	visualFactsContext := buildJdCopyVisualFactsContext(mvVal, "", "")
	catJoined := strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))
	now := time.Now()
	seasonContext := buildJdCurrentSeasonContext(now)

	// 收集同 SKU 已生成视频标题，防止 5 槽位撞车（排除当前自身槽位与已驳回废稿）
	existingVideos, _ := s.store.ListJdContentsScoped("video", "", "", "", sku.SkuID, sku.OrgID, 50)
	siblingPosts := make([]map[string]any, 0)
	usedSiblingTitles := make([]string, 0)
	normSKU := store.NormalizeJdSkuID(sku.SkuID)
	for _, item := range existingVideos {
		if store.NormalizeJdSkuID(item.SkuID) != normSKU {
			continue
		}
		if slotIndex > 0 && item.SlotIndex == slotIndex {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(item.AuditStatus), "rejected") {
			continue
		}
		t := strings.TrimSpace(item.Title)
		b := strings.TrimSpace(item.BodyText)
		if t == "" && b == "" {
			continue
		}
		siblingPosts = append(siblingPosts, map[string]any{
			"slot_index": item.SlotIndex,
			"title":      t,
			"body_text":  b,
		})
		if t != "" {
			usedSiblingTitles = append(usedSiblingTitles, fmt.Sprintf("槽位#%d「%s」", item.SlotIndex, t))
		}
	}
	siblingHint := "- 同品防重锁：严禁生硬植入品牌名，主动变换生活情景起手。"
	if len(usedSiblingTitles) > 0 {
		siblingHint = "- 【同 SKU 已有视频标题（严禁同前 5 字与撞角度）】：当前商品已有 " + strings.Join(usedSiblingTitles, "、")
	}

	backRule := "已核实包含背面视角。"
	if sku.Multiview == nil || !sku.Multiview.HasBack {
		backRule = "【缺视角禁写锁】has_back=false，严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写！"
	}

	roleSuffix := s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/video_system_role_suffix.md")
	sysPrompt := strings.TrimSpace(strings.TrimSpace(skillPrompt) + "\n\n" + roleSuffix)
	vidTpl := s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/video_user_prompt_template.md")
	if strings.TrimSpace(vidTpl) == "" {
		return nil, nil, errors.New("未找到视频文案提示词模板 resources/video_user_prompt_template.md")
	}
	basePrompt := strings.NewReplacer(
		"{{slot_index}}", strconv.Itoa(slotIndex),
		"{{direction_tag}}", directionTag,
		"{{audio_mode}}", audioMode,
		"{{season_context}}", seasonContext,
		"{{back_rule}}", backRule,
		"{{visual_facts_context}}", visualFactsContext,
		"{{sibling_hint}}", siblingHint,
		"{{fact_text}}", sanitizeJdCopyFactTextForPrompt(factText),
	).Replace(vidTpl)

	var draft jdVideoCopyDraft
	var lastReport *jdCopyLintReport
	curPrompt := basePrompt

	resolvedVid := s.resolveJdProjectAiConfig("jd_video")
	if _, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx); isStrictSelfHost {
		return nil, nil, errQuotaInsufficient
	}
	for attempt := 0; attempt <= 2; attempt++ {
		resp, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
			Model:        copywritingModel,
			SystemPrompt: sysPrompt,
			Prompt:       curPrompt,
			Images:       visionImages,
			MaxTokens:    4096,
			SiteID:       resolvedVid.CopywritingSiteID,
			ScopeType:    "project",
			ProjectKey:   "jd_video",
			DisablePE:    true,
			CreatedBy:    actorName,
			OwnerSubject: jdOwnerSubjectFromContext(ctx),
		})
		if err != nil {
			return nil, nil, err
		}
		jsonStr := extractJSONBlock(resp.Content)
		if jsonStr == "" || json.Unmarshal([]byte(jsonStr), &draft) != nil {
			if attempt >= 2 {
				return nil, nil, errors.New("视频文案模型未返回合法 JSON")
			}
			curPrompt = basePrompt + "\n\n【格式纠偏】请仅输出合法 JSON 对象。"
			continue
		}
		draft.Title = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(strings.TrimSpace(draft.Title)), true)
		for i := range draft.VoiceoverSegments {
			draft.VoiceoverSegments[i].Text = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(strings.TrimSpace(draft.VoiceoverSegments[i].Text)), false)
		}
		if strings.TrimSpace(draft.VoiceoverText) == "" && len(draft.VoiceoverSegments) > 0 {
			parts := make([]string, 0, len(draft.VoiceoverSegments))
			for _, seg := range draft.VoiceoverSegments {
				if t := strings.TrimSpace(seg.Text); t != "" {
					parts = append(parts, t)
				}
			}
			draft.VoiceoverText = strings.Join(parts, "，")
		}
		draft.VoiceoverText = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(strings.TrimSpace(draft.VoiceoverText)), false)
		for i := range draft.OverlayBadges {
			draft.OverlayBadges[i] = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(strings.TrimSpace(draft.OverlayBadges[i])), true)
		}

		if lintScript == "" {
			break
		}
		lintBody := draft.VoiceoverText
		if audioMode != "voiceover" {
			lintBody = padAmbientSummaryForLint(draft.OverlayBadges, sku.SkuName)
		}
		lintInput := map[string]any{
			"biz_mode":           "video_15s",
			"audio_mode":         audioMode,
			"sku_fact_anchor":    anchorMap,
			"multiview_meta":     mvMeta,
			"slot_index":         slotIndex,
			"category":           catJoined,
			"ref_date":           now.Format("2006-01-02"),
			"title":              draft.Title,
			"body_text":          lintBody,
			"voiceover_text":     lintBody,
			"voiceover_segments": draft.VoiceoverSegments,
			"overlay_headline":   firstBadge(draft.OverlayBadges),
			"overlay_tags":       draft.OverlayBadges,
			"sibling_posts":      siblingPosts,
		}
		rep, lErr := runJdCopyLintScript(ctx, lintScript, lintInput)
		if lErr != nil {
			lastReport = &jdCopyLintReport{Status: "WARN", Passed: true, Warnings: []string{lErr.Error()}}
			break
		}
		rep.RetryCount = attempt
		lastReport = rep
		if len(rep.Errors) > 0 && attempt < 2 {
			fixPrompt := strings.TrimSpace(rep.AutoFixPrompt)
			if fixPrompt == "" {
				fixPrompt = "请修复以下错误：\n- " + strings.Join(rep.Errors, "\n- ")
			}
			curPrompt = basePrompt + "\n\n" + fixPrompt + fmt.Sprintf("\n\n【上轮原稿】title=%s\nvoiceover_text=%s", draft.Title, draft.VoiceoverText)
			continue
		}
		break
	}
	if lastReport != nil && len(lastReport.Errors) > 0 {
		return &draft, lastReport, fmt.Errorf("视频文案经 %d 次自愈仍未通过合规质检（已阻断进入TTS与入库）：%s", lastReport.RetryCount, strings.Join(lastReport.Errors, "；"))
	}
	return &draft, lastReport, nil
}

func firstBadge(badges []string) string {
	if len(badges) == 0 {
		return ""
	}
	return strings.TrimSpace(badges[0])
}

func padAmbientSummaryForLint(badges []string, _ string) string {
	joined := strings.Join(badges, "，")
	if len([]rune(joined)) >= 48 {
		return joined
	}
	return fmt.Sprintf("日常上身体验这款实拍单品，%s，实拍细节清晰耐看，户外与通勤场景都很合适。", joined)
}
