package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type jdVideoBatchJobStatus struct {
	Running        bool     `json:"running"`
	StopRequested  bool     `json:"stopRequested"`
	Total          int      `json:"total"`
	Done           int      `json:"done"`
	Succeeded      int      `json:"succeeded"`
	Failed         int      `json:"failed"`
	CurrentSkuIDs  []string `json:"currentSkuIds"`
	RecentJobIDs   []int64  `json:"recentJobIds"`
	LastError      string   `json:"lastError,omitempty"`
	StartedAt      int64    `json:"startedAt"`
	FinishedAt     int64    `json:"finishedAt"`
}

type jdVideoBatchJobState struct {
	mu     sync.Mutex
	status jdVideoBatchJobStatus
	cancel context.CancelFunc
}

var globalJdVideoBatchState = &jdVideoBatchJobState{}

func (st *jdVideoBatchJobState) snapshot() jdVideoBatchJobStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.status
	cp.CurrentSkuIDs = append([]string(nil), st.status.CurrentSkuIDs...)
	cp.RecentJobIDs = append([]int64(nil), st.status.RecentJobIDs...)
	return cp
}

// GET /api/jd/video/skus 返回视频独立商品 SKU 池（与图文池物理隔离），对齐 JdSkuPoolListResponse 全量契约。
func (s *Server) handleListJdVideoSkus(w http.ResponseWriter, r *http.Request) {
	s.listJdSkusByBiz(w, r, "video")
}

// GET /api/jd/video/skus/{id} 查询单个视频 SKU 详情、成片槽位与上下条导航。
func (s *Server) handleGetJdVideoSkuDetail(w http.ResponseWriter, r *http.Request) {
	s.getJdSkuDetailByBiz(w, r, "video")
}

// GET /api/jd/video/skus/export.xlsx 导出视频独立 SKU 采集与产能台账。
func (s *Server) handleExportJdVideoSkusXlsx(w http.ResponseWriter, r *http.Request) {
	s.exportJdSkusXlsxByBiz(w, r, "video")
}

// POST /api/jd/video/skus & PUT /api/jd/video/skus/{id} 新增或编辑视频独立 SKU（手工建档与主图录入）。
func (s *Server) handleSaveJdVideoSku(w http.ResponseWriter, r *http.Request) {
	s.saveJdSkuByBiz(w, r, "video")
}

// DELETE /api/jd/video/skus/{id} 删除视频独立 SKU。
func (s *Server) handleDeleteJdVideoSku(w http.ResponseWriter, r *http.Request) {
	s.deleteJdSkuByBiz(w, r, "video")
}

// POST /api/jd/video/skus/import 批量导入每日视频 SKU 分配表（与图文池物理隔离）。
func (s *Server) handleImportJdVideoSkus(w http.ResponseWriter, r *http.Request) {
	s.importJdSkusByBiz(w, r, "video")
}

// POST /api/jd/video/skus/{id}/collect 触发单个视频 SKU 万邦商详采集。
func (s *Server) handleCollectJdVideoSku(w http.ResponseWriter, r *http.Request) {
	s.collectJdSkuByBiz(w, r, "video")
}

// POST /api/jd/video/skus/collect-batch 批量采集视频 SKU 商详（单批上限 20 条）。
func (s *Server) handleCollectJdVideoSkusBatch(w http.ResponseWriter, r *http.Request) {
	s.collectJdSkusBatchByBiz(w, r, "video")
}

// POST /api/jd/video/skus/{id}/manual-collect 保存视频 SKU 人工采编与粘贴规格文本。
func (s *Server) handleManualCollectJdVideoSku(w http.ResponseWriter, r *http.Request) {
	s.manualCollectJdSkuByBiz(w, r, "video")
}

// POST /api/jd/video/skus/{id}/reference-images 为视频 SKU 上传本地商品参考图。
func (s *Server) handleUploadJdVideoSkuRefImages(w http.ResponseWriter, r *http.Request) {
	s.uploadJdSkuRefImagesByBiz(w, r, "video")
}

// POST /api/jd/video/skus/{id}/filter-images 在 jd_video 项目上下文中执行视频 SKU 智能筛图。
func (s *Server) handleFilterJdVideoSkuImages(w http.ResponseWriter, r *http.Request) {
	s.filterJdSkuImagesByBiz(w, r, "video")
}

// PUT /api/jd/video/skus/{id}/image-filter 手动筛选或回捞放行视频 SKU 候选图。
func (s *Server) handleUpdateJdVideoSkuImageFilter(w http.ResponseWriter, r *http.Request) {
	s.updateJdSkuImageFilterByBiz(w, r, "video")
}

// POST /api/jd/video/skus/{id}/multiview 为视频 SKU 生成 16:9 无字多视图净板（jd_video 独立配额与归属）。
func (s *Server) handleGenerateJdVideoSkuMultiview(w http.ResponseWriter, r *http.Request) {
	s.generateJdSkuMultiviewByBiz(w, r, "video")
}

// GET /api/jd/video/skus/multiview-job 获取视频池批量 16:9 多视图后台任务进度。
func (s *Server) handleGetJdVideoMultiviewJob(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, s.getJdMultiviewJobStateByBiz("video").snapshot())
}

// POST /api/jd/video/skus/multiview-job/stop 停止视频池批量多视图后台任务。
func (s *Server) handleStopJdVideoMultiviewJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdMultiviewJobByBiz(w, r, "video")
}

// POST /api/jd/video/skus/multiview-job 启动视频池批量 16:9 多视图生成队列（严格仅限 video SKU）。
func (s *Server) handleStartJdVideoMultiviewJob(w http.ResponseWriter, r *http.Request) {
	s.startJdMultiviewJobByBiz(w, r, "video")
}

// GET /api/jd/video/voice-pool 返回 MiniMax 2.8 + 豆包 Seed-TTS 2.0 混编 14 人男女素人音色池与引擎就绪状态。
func (s *Server) handleGetJdVideoVoicePool(w http.ResponseWriter, r *http.Request) {
	minimaxReady, doubaoReady := aigateway.CheckTTSEngineAvailability(s.store)
	writeOK(w, map[string]any{
		"personas":     aigateway.BuiltinJdVideoVoicePool(),
		"minimaxReady": minimaxReady,
		"doubaoReady":  doubaoReady,
		"anyReady":     minimaxReady || doubaoReady,
	})
}

// POST /api/jd/video/voice-pool/preview 合成 14 人音色池试听短句音频。
func (s *Server) handlePreviewJdVideoVoice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VoicePoolID     string `json:"voicePoolId"`
		Text            string `json:"text"`
		PreferredEngine string `json:"preferredEngine"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数无效")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		text = "这件冲锋衣防风不闷汗，日常通勤出门随手抓起来穿特别省心。"
	}
	res, err := aigateway.SynthesizeJdSpeech(r.Context(), s.store, aigateway.TTSInvokeRequest{
		VoicePoolID:     strings.TrimSpace(body.VoicePoolID),
		Text:            text,
		PreferredEngine: strings.TrimSpace(body.PreferredEngine),
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, "音色试听合成失败："+err.Error())
		return
	}
	mimeType := "audio/mpeg"
	if res.Format == "wav" {
		mimeType = "audio/wav"
	}
	writeOK(w, map[string]any{
		"voicePoolId":     res.VoicePoolID,
		"voiceName":       res.VoiceName,
		"engineUsed":      res.EngineUsed,
		"modelUsed":       res.ModelUsed,
		"providerVoiceId": res.ProviderVoiceID,
		"durationMs":      res.DurationMs,
		"audioDataUrl":    fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(res.AudioBytes)),
	})
}

// POST /api/jd/video/skus/{id}/generate-video 异步发起单个商品 14～15s 种草视频生成流水线。
func (s *Server) handleGenerateJdSkuVideo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的商品 ID")
		return
	}
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "video" {
		writeErr(w, http.StatusNotFound, "视频商品 SKU 不存在（请先在视频工作台独立导表或建档）")
		return
	}
	uid, orgID, _, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的商品")
		return
	}

	var req struct {
		SlotIndex        int    `json:"slotIndex"`
		AudioMode        string `json:"audioMode"` // voiceover | ambient_bgm
		VoicePoolID      string `json:"voicePoolId"`
		AutoMultiview    bool   `json:"autoMultiview"`
		ImageModel       string `json:"imageModel"`
		CopywritingModel string `json:"copywritingModel"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	slotIdx := req.SlotIndex
	if slotIdx < 1 || slotIdx > 5 {
		detail, _ := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID)
		usedSlots := map[int]bool{}
		if detail != nil && detail.Item != nil {
			for _, ct := range detail.Item.Items {
				if ct.SlotIndex > 0 {
					usedSlots[ct.SlotIndex] = true
				}
			}
		}
		slotIdx = 1
		for sCand := 1; sCand <= 5; sCand++ {
			if !usedSlots[sCand] {
				slotIdx = sCand
				break
			}
		}
	}

	audioMode := strings.ToLower(strings.TrimSpace(req.AudioMode))
	if audioMode != "ambient_bgm" {
		audioMode = "voiceover"
	}
	if !IsJdSkuMultiviewReady(*sku) && !req.AutoMultiview {
		writeErr(w, http.StatusBadRequest, "该商品尚未完成 16:9 无字多视图生成，请先生成多视图或勾选自动补齐多视图")
		return
	}

	jobCode := fmt.Sprintf("JDV-%d-S%d-%d", sku.ID, slotIdx, time.Now().Unix()%100000)
	jobID, cErr := s.store.CreateJdVideoJob(model.JdVideoJob{
		JobCode:     jobCode,
		SkuPoolID:   sku.ID,
		SkuID:       sku.SkuID,
		OrgID:       sku.OrgID,
		SlotIndex:   slotIdx,
		Status:      "PENDING",
		AudioMode:   audioMode,
		VoicePoolID: strings.TrimSpace(req.VoicePoolID),
		CreatorID:   uid,
		CreatorName: actorName,
	})
	if cErr != nil {
		writeErr(w, http.StatusInternalServerError, "创建视频生成任务失败："+cErr.Error())
		return
	}

	execOpts := JdVideoExecOptions{
		AutoMultiview:    req.AutoMultiview,
		ImageModel:       strings.TrimSpace(req.ImageModel),
		CopywritingModel: strings.TrimSpace(req.CopywritingModel),
		ClientIP:         r.RemoteAddr,
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		_, _ = s.ExecuteJdVideoJob(bgCtx, jobID, execOpts)
	}()

	job, _ := s.store.GetJdVideoJob(jobID)
	writeOK(w, job)
}

// POST /api/jd/video/batch-job 批量队列发起 15s 种草视频生产（默认并发 2，保护 Sand AI 速率）。
func (s *Server) handleStartJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	uid, orgID, _, actorName, _ := s.actorOrgScope(r)

	var req struct {
		SkuPoolIDs       []int64 `json:"skuPoolIds"`
		AudioMode        string  `json:"audioMode"`
		VoicePoolID      string  `json:"voicePoolId"`
		AutoMultiview    bool    `json:"autoMultiview"`
		Concurrency      int     `json:"concurrency"`
		ImageModel       string  `json:"imageModel"`
		CopywritingModel string  `json:"copywritingModel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.SkuPoolIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择至少一个商品 SKU")
		return
	}
	if req.Concurrency <= 0 || req.Concurrency > 3 {
		req.Concurrency = 2
	}
	audioMode := strings.ToLower(strings.TrimSpace(req.AudioMode))
	if audioMode != "ambient_bgm" {
		audioMode = "voiceover"
	}

	globalJdVideoBatchState.mu.Lock()
	if globalJdVideoBatchState.status.Running {
		globalJdVideoBatchState.mu.Unlock()
		writeErr(w, http.StatusConflict, "当前已有批量视频任务正在运行，请等待完成或先停止")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	globalJdVideoBatchState.cancel = cancel
	globalJdVideoBatchState.status = jdVideoBatchJobStatus{
		Running:       true,
		Total:         len(req.SkuPoolIDs),
		CurrentSkuIDs: []string{},
		RecentJobIDs:  []int64{},
		StartedAt:     time.Now().UnixMilli(),
	}
	globalJdVideoBatchState.mu.Unlock()

	go func() {
		defer func() {
			globalJdVideoBatchState.mu.Lock()
			globalJdVideoBatchState.status.Running = false
			globalJdVideoBatchState.status.CurrentSkuIDs = []string{}
			globalJdVideoBatchState.status.FinishedAt = time.Now().UnixMilli()
			globalJdVideoBatchState.mu.Unlock()
		}()

		sem := make(chan struct{}, req.Concurrency)
		var wg sync.WaitGroup
		for _, sid := range req.SkuPoolIDs {
			if ctx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(skuPoolID int64) {
				defer wg.Done()
				defer func() { <-sem }()

				sku, sErr := s.store.GetJdSkuPoolItem(skuPoolID)
				if sErr != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "video" || (orgID > 1 && sku.OrgID != orgID) {
					globalJdVideoBatchState.mu.Lock()
					globalJdVideoBatchState.status.Done++
					globalJdVideoBatchState.status.Failed++
					globalJdVideoBatchState.status.LastError = "视频商品不存在、属图文池或无权限"
					globalJdVideoBatchState.mu.Unlock()
					return
				}

				globalJdVideoBatchState.mu.Lock()
				globalJdVideoBatchState.status.CurrentSkuIDs = append(globalJdVideoBatchState.status.CurrentSkuIDs, sku.SkuID)
				globalJdVideoBatchState.mu.Unlock()

				detail, _ := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID)
				slotIdx := 1
				if detail != nil && detail.Item != nil {
					used := map[int]bool{}
					for _, ct := range detail.Item.Items {
						if ct.SlotIndex > 0 {
							used[ct.SlotIndex] = true
						}
					}
					for sCand := 1; sCand <= 5; sCand++ {
						if !used[sCand] {
							slotIdx = sCand
							break
						}
					}
				}

				jobCode := fmt.Sprintf("JDV-B-%d-S%d-%d", sku.ID, slotIdx, time.Now().Unix()%100000)
				jobID, cErr := s.store.CreateJdVideoJob(model.JdVideoJob{
					JobCode:     jobCode,
					SkuPoolID:   sku.ID,
					SkuID:       sku.SkuID,
					OrgID:       sku.OrgID,
					SlotIndex:   slotIdx,
					Status:      "PENDING",
					AudioMode:   audioMode,
					VoicePoolID: strings.TrimSpace(req.VoicePoolID),
					CreatorID:   uid,
					CreatorName: actorName,
				})
				if cErr == nil {
					globalJdVideoBatchState.mu.Lock()
					globalJdVideoBatchState.status.RecentJobIDs = append(globalJdVideoBatchState.status.RecentJobIDs, jobID)
					globalJdVideoBatchState.mu.Unlock()
					_, runErr := s.ExecuteJdVideoJob(ctx, jobID, JdVideoExecOptions{
						AutoMultiview:    req.AutoMultiview,
						ImageModel:       req.ImageModel,
						CopywritingModel: req.CopywritingModel,
					})
					globalJdVideoBatchState.mu.Lock()
					globalJdVideoBatchState.status.Done++
					if runErr != nil {
						globalJdVideoBatchState.status.Failed++
						globalJdVideoBatchState.status.LastError = runErr.Error()
					} else {
						globalJdVideoBatchState.status.Succeeded++
					}
					globalJdVideoBatchState.mu.Unlock()
				}
			}(sid)
		}
		wg.Wait()
	}()

	writeOK(w, globalJdVideoBatchState.snapshot())
}

// GET /api/jd/video/batch-job 查询批量视频任务状态。
func (s *Server) handleGetJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	writeOK(w, globalJdVideoBatchState.snapshot())
}

// POST /api/jd/video/batch-job/stop 停止批量视频任务队列。
func (s *Server) handleStopJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	globalJdVideoBatchState.mu.Lock()
	if globalJdVideoBatchState.status.Running && globalJdVideoBatchState.cancel != nil {
		globalJdVideoBatchState.status.StopRequested = true
		globalJdVideoBatchState.cancel()
	}
	globalJdVideoBatchState.mu.Unlock()
	writeOK(w, globalJdVideoBatchState.snapshot())
}

// GET /api/jd/video/jobs 查询视频生产作业列表。
func (s *Server) handleListJdVideoJobs(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	skuPoolID, _ := strconv.ParseInt(r.URL.Query().Get("skuPoolId"), 10, 64)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	jobs, err := s.store.ListJdVideoJobs(orgID, skuPoolID, status, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询视频任务列表失败")
		return
	}
	writeOK(w, jobs)
}

// GET /api/jd/video/jobs/{id} 查询单个视频生产作业详情。
func (s *Server) handleGetJdVideoJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	job, err := s.store.GetJdVideoJob(id)
	if err != nil || job == nil {
		writeErr(w, http.StatusNotFound, "视频任务不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && job.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权访问该任务")
		return
	}
	writeOK(w, job)
}

// GET /api/jd/video/jobs/{id}/keyframes/{name} 鉴权预览 Stage 1 9:16 定妆首镜图。
func (s *Server) handleServeJdVideoJobKeyframe(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的任务 ID")
		return
	}
	job, err := s.store.GetJdVideoJob(id)
	if err != nil || job == nil {
		writeErr(w, http.StatusNotFound, "视频任务不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && job.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权访问该任务素材")
		return
	}
	name := filepath.Base(strings.TrimSpace(r.PathValue("name")))
	if name == "" || name == "." || name == ".." {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	fullPath := filepath.Join(s.store.DataDir(), "jd_video_jobs", strconv.FormatInt(id, 10), name)
	if _, sErr := os.Stat(fullPath); sErr != nil {
		writeErr(w, http.StatusNotFound, "定妆首镜文件不存在")
		return
	}
	http.ServeFile(w, r, fullPath)
}

// POST /api/jd/video/items/{id}/remux 5 秒零视频算力重压接口（更换音色 / 改口播词 / 一键切换无口播版）。
func (s *Server) handleRemuxJdVideoItem(w http.ResponseWriter, r *http.Request) {
	contentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || contentID <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	item, err := s.store.GetJdContent(contentID)
	if err != nil || item == nil || item.BizType != "video" {
		writeErr(w, http.StatusNotFound, "视频成片记录不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的视频")
		return
	}

	var req struct {
		AudioMode     string   `json:"audioMode"` // voiceover | ambient_bgm
		VoicePoolID   string   `json:"voicePoolId"`
		Title         string   `json:"title"`
		VoiceoverText string   `json:"voiceoverText"`
		OverlayBadges []string `json:"overlayBadges"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10))
	composedDir := filepath.Join(itemDir, "composed")
	rawVideoPath := filepath.Join(composedDir, "raw_clean.mp4")

	var recipe jdVideoRecipeMeta
	if rb, rErr := os.ReadFile(filepath.Join(composedDir, "video_recipe.json")); rErr == nil {
		_ = json.Unmarshal(rb, &recipe)
	}
	job, _ := s.store.GetJdVideoJobByContentID(contentID)
	if _, sErr := os.Stat(rawVideoPath); sErr != nil {
		if job != nil && strings.TrimSpace(job.RawVideoPath) != "" {
			rawVideoPath = job.RawVideoPath
		} else if strings.TrimSpace(recipe.RawVideoPath) != "" {
			rawVideoPath = recipe.RawVideoPath
		}
	}
	if _, sErr := os.Stat(rawVideoPath); sErr != nil {
		writeErr(w, http.StatusBadRequest, "未找到本地缓存的原始净片 raw_clean.mp4，无法免算力重压")
		return
	}

	audioMode := strings.ToLower(strings.TrimSpace(req.AudioMode))
	if audioMode == "" {
		audioMode = recipe.AudioMode
	}
	if audioMode != "ambient_bgm" {
		audioMode = "voiceover"
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = item.Title
	}
	voiceoverText := strings.TrimSpace(req.VoiceoverText)
	if voiceoverText == "" {
		voiceoverText = strings.TrimSpace(recipe.VoiceoverText)
	}
	if voiceoverText == "" && audioMode == "voiceover" {
		voiceoverText = strings.TrimSpace(item.BodyText)
	}
	badges := req.OverlayBadges
	if len(badges) == 0 {
		badges = recipe.OverlayBadges
	}
	if len(badges) == 0 {
		badges = []string{item.DirectionTag}
	}

	// 若在口播模式下修改了台词或标题，先走 jd_copy_lint.py 机检校验
	if audioMode == "voiceover" {
		if voiceoverText == "" {
			writeErr(w, http.StatusBadRequest, "开启口播模式时，口播台词不能为空")
			return
		}
		_, copySkill, _ := s.resolveProjectSkillPrompt("jd_video", SkillCodeJdSeedCopywriting, []string{"jd_graphic", "jd_video"}, jdSeedCopywritingFallbackMarkdown)
		lintScript := s.findJdCopyLintScriptPath(copySkill)
		if lintScript != "" {
			var sku *model.JdSkuPoolItem
			if item.SkuPoolID > 0 {
				sku, _ = s.store.GetJdSkuPoolItem(item.SkuPoolID)
			}
			lintInput := map[string]any{
				"biz_mode":       "video_15s",
				"title":          title,
				"voiceover_text": voiceoverText,
				"overlay_tags":   badges,
				"category":       item.Category,
				"ref_date":       time.Now().Format("2006-01-02"),
			}
			if sku != nil {
				lintInput["sku_fact_anchor"] = buildJdSkuStructuredAnchor(*sku, buildJdSkuFactAnchorText(sku))
				lintInput["multiview_meta"] = map[string]any{"has_back": sku.Multiview != nil && sku.Multiview.HasBack}
			}
			if rep, lErr := runJdCopyLintScript(r.Context(), lintScript, lintInput); lErr == nil && rep != nil && len(rep.Errors) > 0 {
				writeErr(w, http.StatusBadRequest, "口播文案质检未通过："+strings.Join(rep.Errors, "；"))
				return
			}
		}
	}

	voicePoolID := strings.TrimSpace(req.VoicePoolID)
	if voicePoolID == "" {
		voicePoolID = recipe.VoicePoolID
	}
	var ttsRes *aigateway.TTSInvokeResult
	var engineUsed string
	if audioMode == "voiceover" {
		chosen := aigateway.SelectJdVideoVoice(recipe.TargetGender, recipe.TargetAgeGroup, item.SkuID, item.SlotIndex, nil, voicePoolID)
		voicePoolID = chosen.ID
		var ttsErr error
		ttsRes, ttsErr = aigateway.SynthesizeJdSpeech(r.Context(), s.store, aigateway.TTSInvokeRequest{
			VoicePoolID: voicePoolID,
			Text:        voiceoverText,
		})
		if ttsErr != nil {
			writeErr(w, http.StatusBadGateway, "重配 TTS 语音合成失败："+ttsErr.Error())
			return
		}
		engineUsed = ttsRes.EngineUsed
	}

	coverPath := filepath.Join(itemDir, "cover.jpg")
	if _, cErr := os.Stat(coverPath); cErr != nil && job != nil && job.CoverPath != "" {
		coverPath = job.CoverPath
	}
	bgmPath, _ := pickBgmTrackPath(s.store.DataDir(), item.SlotIndex)
	outVideoPath := filepath.Join(itemDir, "video_remux.mp4")
	outVttPath := ""
	if ttsRes != nil {
		outVttPath = filepath.Join(itemDir, "subtitles.vtt")
	}

	muxOpts := JdVideoMuxOptions{
		RawVideoPath:  rawVideoPath,
		AudioMode:     audioMode,
		OverlayBadges: badges,
		BgmTrackPath:  bgmPath,
		OutVideoPath:  outVideoPath,
	}
	if ttsRes != nil {
		muxOpts.TTSAudioBytes = ttsRes.AudioBytes
		muxOpts.TTSFormat = ttsRes.Format
		muxOpts.TTSDurationMs = ttsRes.DurationMs
		muxOpts.Cues = ttsRes.Cues
		muxOpts.WebVTT = ttsRes.WebVTT
		muxOpts.OutVttPath = outVttPath
	}
	muxRes, muxErr := muxJdSeedVideo(r.Context(), muxOpts)
	if muxErr != nil {
		writeErr(w, http.StatusInternalServerError, "FFmpeg 重压混流失败："+muxErr.Error())
		return
	}

	recipe.AudioMode = audioMode
	recipe.VoicePoolID = voicePoolID
	if vp, ok := aigateway.FindJdVideoVoice(voicePoolID); ok {
		recipe.VoiceName = vp.Name
	}
	if engineUsed != "" {
		recipe.EngineUsed = engineUsed
	}
	recipe.Title = title
	recipe.VoiceoverText = voiceoverText
	recipe.OverlayBadges = badges

	mediaFiles, coverURL, archErr := s.archiveJdVideoArtifactsToContent(r.Context(), contentID, outVideoPath, coverPath, muxRes.VttPath, rawVideoPath, recipe)
	_ = os.Remove(outVideoPath)
	if archErr != nil {
		writeErr(w, http.StatusInternalServerError, "归档重压成片失败："+archErr.Error())
		return
	}

	updatedItem := *item
	updatedItem.Title = title
	if audioMode == "voiceover" {
		updatedItem.BodyText = voiceoverText
	} else {
		updatedItem.BodyText = strings.Join(badges, "｜")
	}
	updatedItem.DurationSec = muxRes.DurationSec
	if _, sErr := s.store.SaveJdContent(updatedItem); sErr != nil {
		writeErr(w, http.StatusInternalServerError, "更新视频记录失败："+sErr.Error())
		return
	}
	if coverURL == "" {
		coverURL = item.CoverURL
	}
	if uErr := s.store.UpdateJdMediaFiles(contentID, coverURL, mediaFiles); uErr != nil {
		writeErr(w, http.StatusInternalServerError, "更新视频媒体索引失败："+uErr.Error())
		return
	}

	if job != nil {
		recipeBytes, _ := json.Marshal(recipe)
		job.AudioMode = audioMode
		job.VoicePoolID = voicePoolID
		if engineUsed != "" {
			job.EngineUsed = engineUsed
		}
		job.Title = title
		job.DurationSec = muxRes.DurationSec
		job.OverlayBadges = badges
		job.RecipeJSON = string(recipeBytes)
		_ = s.store.UpdateJdVideoJob(*job)
	}

	latest, _ := s.store.GetJdContent(contentID)
	writeOK(w, map[string]any{
		"item":   latest,
		"recipe": recipe,
	})
}

// GET /api/jd/video/contents/{id}/recipe 获取单条京东视频的配方（音色、模式、口播台词、时间轴 Prompt、是否支持免算力重压）。
func (s *Server) handleGetJdVideoContentRecipe(w http.ResponseWriter, r *http.Request) {
	contentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || contentID <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	item, err := s.store.GetJdContent(contentID)
	if err != nil || item == nil || item.BizType != "video" {
		writeErr(w, http.StatusNotFound, "视频记录不存在")
		return
	}
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权访问")
		return
	}
	composedDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10), "composed")
	var recipe jdVideoRecipeMeta
	if rb, rErr := os.ReadFile(filepath.Join(composedDir, "video_recipe.json")); rErr == nil {
		_ = json.Unmarshal(rb, &recipe)
	}
	_, rawErr := os.Stat(filepath.Join(composedDir, "raw_clean.mp4"))
	writeOK(w, map[string]any{
		"recipe":        recipe,
		"canQuickRemux": rawErr == nil,
	})
}
