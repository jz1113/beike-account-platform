package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	OrgID         int64    `json:"orgId,omitempty"`
	Running       bool     `json:"running"`
	StopRequested bool     `json:"stopRequested"`
	Total         int      `json:"total"`
	Done          int      `json:"done"`
	Succeeded     int      `json:"succeeded"`
	Failed        int      `json:"failed"`
	CurrentSkuIDs []string `json:"currentSkuIds"`
	RecentJobIDs  []int64  `json:"recentJobIds"`
	LastError     string   `json:"lastError,omitempty"`
	StartedAt     int64    `json:"startedAt"`
	FinishedAt    int64    `json:"finishedAt"`
}

type jdVideoBatchJobState struct {
	mu     sync.Mutex
	status jdVideoBatchJobStatus
	cancel context.CancelFunc
}

var (
	jdVideoBatchStatesMu sync.Mutex
	jdVideoBatchStates   = make(map[*Server]*jdVideoBatchJobState)
)

func (s *Server) getJdVideoBatchJobState() *jdVideoBatchJobState {
	jdVideoBatchStatesMu.Lock()
	defer jdVideoBatchStatesMu.Unlock()
	st, ok := jdVideoBatchStates[s]
	if !ok {
		st = &jdVideoBatchJobState{
			status: jdVideoBatchJobStatus{
				CurrentSkuIDs: []string{},
				RecentJobIDs:  []int64{},
			},
		}
		jdVideoBatchStates[s] = st
	}
	return st
}

var (
	jdVideoInFlightMu    sync.Mutex
	jdVideoInFlightJobs  = make(map[int64]bool)
	jdVideoSlotMu        sync.Mutex
	jdVideoInFlightSlots = make(map[int64]map[int]time.Time)
	// jdVideoReconcileMu 保护跨库僵尸对账（写锁）与创建新任务+登记内存态（读锁）之间的竞态，避免持内存互斥锁执行慢 SQL
	jdVideoReconcileMu sync.RWMutex
	jdVideoRemuxLocks  sync.Map // contentID (int64) -> *sync.Mutex
)

func lockJdVideoRemux(contentID int64) func() {
	v, _ := jdVideoRemuxLocks.LoadOrStore(contentID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func markJdVideoJobInFlight(jobID int64) {
	if jobID <= 0 {
		return
	}
	jdVideoInFlightMu.Lock()
	jdVideoInFlightJobs[jobID] = true
	jdVideoInFlightMu.Unlock()
}

func markJdVideoJobInFlightIfAbsent(jobID int64) bool {
	if jobID <= 0 {
		return false
	}
	jdVideoInFlightMu.Lock()
	defer jdVideoInFlightMu.Unlock()
	if jdVideoInFlightJobs[jobID] {
		return false
	}
	jdVideoInFlightJobs[jobID] = true
	return true
}

func unmarkJdVideoJobInFlight(jobID int64) {
	if jobID <= 0 {
		return
	}
	jdVideoInFlightMu.Lock()
	delete(jdVideoInFlightJobs, jobID)
	jdVideoInFlightMu.Unlock()
}

func isJdVideoJobInFlight(jobID int64) bool {
	if jobID <= 0 {
		return false
	}
	jdVideoInFlightMu.Lock()
	defer jdVideoInFlightMu.Unlock()
	return jdVideoInFlightJobs[jobID]
}

func (s *Server) reconcileZombieJdVideoJobs() {
	if s == nil || s.store == nil {
		return
	}
	jdVideoReconcileMu.Lock()
	defer jdVideoReconcileMu.Unlock()

	jdVideoInFlightMu.Lock()
	activeIDs := make([]int64, 0, len(jdVideoInFlightJobs))
	for id, active := range jdVideoInFlightJobs {
		if active && id > 0 {
			activeIDs = append(activeIDs, id)
		}
	}
	jdVideoInFlightMu.Unlock()

	_, _ = s.store.FailZombieJdVideoJobs(activeIDs, "服务重启或任务意外中断，可通过断点续跑继续完成（已保留上游任务号不重复扣费）")
}

func releaseVideoSlotInFlight(skuPoolID int64, slotIndex int) {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return
	}
	jdVideoSlotMu.Lock()
	if m := jdVideoInFlightSlots[skuPoolID]; m != nil {
		delete(m, slotIndex)
		if len(m) == 0 {
			delete(jdVideoInFlightSlots, skuPoolID)
		}
	}
	jdVideoSlotMu.Unlock()
}

func (s *Server) allocateAndMarkJdVideoSlot(sku model.JdSkuPoolItem, wantSlot int) (int, int, error) {
	maxCount := store.ClampJdMaxCount(sku.MaxCount)
	// 先在锁外完成僵尸任务对账与数据库查询，绝不在持 jdVideoSlotMu 期间嵌套抢锁或执行慢 SQL
	s.reconcileZombieJdVideoJobs()
	activeJobs, _ := s.store.ListActiveJdVideoJobsForSku(sku.ID)
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID)

	activeSlots := make(map[int]bool, len(activeJobs))
	for _, aj := range activeJobs {
		if aj.SlotIndex > 0 {
			activeSlots[aj.SlotIndex] = true
		}
	}

	jdVideoSlotMu.Lock()
	defer jdVideoSlotMu.Unlock()

	now := time.Now()
	inFlight := jdVideoInFlightSlots[sku.ID]
	for sl, exp := range inFlight {
		if now.After(exp) {
			delete(inFlight, sl)
		}
	}

	if wantSlot >= 1 && wantSlot <= 5 {
		if wantSlot > maxCount {
			return 0, http.StatusBadRequest, fmt.Errorf("指定槽位（%d）超出该 SKU 最大制作上限（%d 条）", wantSlot, maxCount)
		}
		if (inFlight != nil && !inFlight[wantSlot].IsZero()) || activeSlots[wantSlot] {
			return 0, http.StatusConflict, fmt.Errorf("视频槽位 %d 正在生成中，请勿重复提交扣费", wantSlot)
		}
		if detail != nil && detail.Item != nil {
			for _, ct := range detail.Item.Items {
				if ct.SlotIndex == wantSlot && !strings.EqualFold(ct.AuditStatus, "rejected") {
					return 0, http.StatusConflict, fmt.Errorf("视频槽位 %d 已有有效成品，请勿重复覆盖", wantSlot)
				}
			}
		}
		if jdVideoInFlightSlots[sku.ID] == nil {
			jdVideoInFlightSlots[sku.ID] = make(map[int]time.Time)
		}
		jdVideoInFlightSlots[sku.ID][wantSlot] = now.Add(25 * time.Minute)
		return wantSlot, http.StatusOK, nil
	}

	occupiedSlots := make(map[int]bool, maxCount)
	rejectedSlots := make(map[int]bool, maxCount)
	activeNonRejectedCount := 0
	for sl, active := range activeSlots {
		if active {
			occupiedSlots[sl] = true
		}
	}
	for sl := range inFlight {
		occupiedSlots[sl] = true
	}
	if detail != nil && detail.Item != nil {
		for _, ct := range detail.Item.Items {
			if strings.EqualFold(ct.AuditStatus, "rejected") {
				if ct.SlotIndex > 0 {
					rejectedSlots[ct.SlotIndex] = true
				}
				continue
			}
			activeNonRejectedCount++
			if ct.SlotIndex > 0 {
				occupiedSlots[ct.SlotIndex] = true
			}
		}
	}
	inFlightCnt := 0
	for sl := range occupiedSlots {
		if (inFlight != nil && !inFlight[sl].IsZero()) || activeSlots[sl] {
			inFlightCnt++
		}
	}
	if activeNonRejectedCount+inFlightCnt < maxCount {
		for sCand := 1; sCand <= maxCount; sCand++ {
			if !occupiedSlots[sCand] && !rejectedSlots[sCand] {
				if jdVideoInFlightSlots[sku.ID] == nil {
					jdVideoInFlightSlots[sku.ID] = make(map[int]time.Time)
				}
				jdVideoInFlightSlots[sku.ID][sCand] = now.Add(25 * time.Minute)
				return sCand, http.StatusOK, nil
			}
		}
		// 若无全新空槽位，则原地接管已驳回槽位（执行入库前会先清理旧驳回稿）
		for sCand := 1; sCand <= maxCount; sCand++ {
			if !occupiedSlots[sCand] && rejectedSlots[sCand] {
				if jdVideoInFlightSlots[sku.ID] == nil {
					jdVideoInFlightSlots[sku.ID] = make(map[int]time.Time)
				}
				jdVideoInFlightSlots[sku.ID][sCand] = now.Add(25 * time.Minute)
				return sCand, http.StatusOK, nil
			}
		}
	}
	return 0, http.StatusConflict, fmt.Errorf("当前 SKU 视频槽位（上限 %d 条）已满或均在并发生成中，请勿重复提交", maxCount)
}

func (s *Server) tryLockResumeVideoSlot(skuPoolID int64, slotIndex int, resumeJobID int64) error {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return errors.New("无效的视频槽位")
	}
	// 先在锁外完成 DB 活跃任务查询，保持 jdVideoSlotMu 为纯内存锁
	activeJobs, _ := s.store.ListActiveJdVideoJobsForSku(skuPoolID)

	jdVideoSlotMu.Lock()
	defer jdVideoSlotMu.Unlock()

	now := time.Now()
	inFlight := jdVideoInFlightSlots[skuPoolID]
	for sl, exp := range inFlight {
		if now.After(exp) {
			delete(inFlight, sl)
		}
	}
	if inFlight != nil && !inFlight[slotIndex].IsZero() {
		return fmt.Errorf("视频槽位 %d 正在并发执行中，请勿重复续跑", slotIndex)
	}
	for _, aj := range activeJobs {
		if aj.ID != resumeJobID && aj.SlotIndex == slotIndex {
			return fmt.Errorf("视频槽位 %d 已有其他活跃任务（#%d）正在运行", slotIndex, aj.ID)
		}
	}
	if jdVideoInFlightSlots[skuPoolID] == nil {
		jdVideoInFlightSlots[skuPoolID] = make(map[int]time.Time)
	}
	jdVideoInFlightSlots[skuPoolID][slotIndex] = now.Add(25 * time.Minute)
	return nil
}

func appendVideoCacheBustVersion(rawURL, version string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" || strings.TrimSpace(version) == "" {
		return u
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := parsed.Query()
	q.Set("v", version)
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

func (st *jdVideoBatchJobState) snapshot() jdVideoBatchJobStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.status
	cp.CurrentSkuIDs = append([]string(nil), st.status.CurrentSkuIDs...)
	cp.RecentJobIDs = append([]int64(nil), st.status.RecentJobIDs...)
	return cp
}

// filterJdVideoBatchJobSnapshotForOrg 按租户归属过滤批量视频任务快照，避免供应商窥探他机构 SKU、作业 ID 或报错详情。
func filterJdVideoBatchJobSnapshotForOrg(snap jdVideoBatchJobStatus, orgID int64, isSupplier bool) jdVideoBatchJobStatus {
	if !isSupplier || jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
		return snap
	}
	return jdVideoBatchJobStatus{
		CurrentSkuIDs: []string{},
		RecentJobIDs:  []int64{},
	}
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

// POST /api/jd/video/skus/{id}/multiview/accept 人工回捞采用视频 SKU 已生成的失败多视图并返回制作池。
func (s *Server) handleAcceptJdVideoSkuMultiview(w http.ResponseWriter, r *http.Request) {
	s.acceptJdSkuMultiviewByBiz(w, r, "video")
}

// GET /api/jd/video/skus/multiview-job 获取视频池批量 16:9 多视图后台任务进度。
func (s *Server) handleGetJdVideoMultiviewJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdMultiviewJobSnapshotForOrg(s.getJdMultiviewJobStateByBiz("video").snapshot(), orgID, isSupplier))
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
	uid, _, _, _, _ := s.actorOrgScope(r)
	resolvedVid := s.resolveJdProjectAiConfig("jd_video")
	if resolvedVid.HasRecord && !resolvedVid.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
		return
	}
	ttsModel := "speech-2.8-hd"
	if strings.EqualFold(strings.TrimSpace(body.PreferredEngine), "doubao") {
		ttsModel = "doubao-seed-tts-2.0"
	}
	qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, ttsModel, 0, nil, "")
	if qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	}
	if forcedSiteID > 0 {
		releaseQuota()
		writeErr(w, http.StatusPaymentRequired, errQuotaInsufficient.Error())
		return
	}
	defer releaseQuota()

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
		ResumeJobID      int64  `json:"resumeJobId"`
		AudioMode        string `json:"audioMode"` // voiceover | ambient_bgm
		VoicePoolID      string `json:"voicePoolId"`
		AutoMultiview    bool   `json:"autoMultiview"`
		ImageModel       string `json:"imageModel"`
		CopywritingModel string `json:"copywritingModel"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	clientIP := extractClientIP(r)

	resolvedVid := s.resolveJdProjectAiConfig("jd_video")
	if resolvedVid.HasRecord && !resolvedVid.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
		return
	}
	videoModel := s.pickJdVideoModel(resolvedVid.VideoModel)
	qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, videoModel, resolvedVid.VideoSiteID, nil, "")
	if qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	}
	handedOffQuota := false
	defer func() {
		if !handedOffQuota {
			releaseQuota()
		}
	}()

	if req.ResumeJobID > 0 {
		s.reconcileZombieJdVideoJobs()
		existingJob, gErr := s.store.GetJdVideoJob(req.ResumeJobID)
		if gErr != nil || existingJob == nil || existingJob.SkuPoolID != sku.ID {
			writeErr(w, http.StatusNotFound, "待续跑的视频任务不存在或不属于当前 SKU")
			return
		}
		if isSupplier && existingJob.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权续跑其他机构的视频任务")
			return
		}
		if isJdVideoJobInFlight(existingJob.ID) {
			writeErr(w, http.StatusConflict, "该视频任务正在运行中，请勿重复续跑")
			return
		}
		if existingJob.Status == "SUCCEEDED" && existingJob.ContentID > 0 {
			writeErr(w, http.StatusBadRequest, "该视频任务已完成，无需断点续跑")
			return
		}
		if lockErr := s.tryLockResumeVideoSlot(sku.ID, existingJob.SlotIndex, existingJob.ID); lockErr != nil {
			writeErr(w, http.StatusConflict, lockErr.Error())
			return
		}
		if !markJdVideoJobInFlightIfAbsent(existingJob.ID) {
			releaseVideoSlotInFlight(sku.ID, existingJob.SlotIndex)
			writeErr(w, http.StatusConflict, "该视频任务正在运行中，请勿重复续跑")
			return
		}
		if am := strings.ToLower(strings.TrimSpace(req.AudioMode)); am == "voiceover" || am == "ambient_bgm" {
			existingJob.AudioMode = am
		}
		if vp := strings.TrimSpace(req.VoicePoolID); vp != "" {
			existingJob.VoicePoolID = vp
		}
		existingJob.Status = "PENDING"
		existingJob.ErrorMsg = ""
		if uErr := s.store.UpdateJdVideoJob(*existingJob); uErr != nil {
			unmarkJdVideoJobInFlight(existingJob.ID)
			releaseVideoSlotInFlight(sku.ID, existingJob.SlotIndex)
			writeErr(w, http.StatusInternalServerError, "重置续跑任务状态失败："+uErr.Error())
			return
		}
		execOpts := JdVideoExecOptions{
			AutoMultiview:    req.AutoMultiview,
			ImageModel:       strings.TrimSpace(req.ImageModel),
			CopywritingModel: strings.TrimSpace(req.CopywritingModel),
			ClientIP:         clientIP,
		}
		resumeID := existingJob.ID
		resumeSlot := existingJob.SlotIndex
		handedOffQuota = true
		go func() {
			defer releaseQuota()
			defer releaseVideoSlotInFlight(sku.ID, resumeSlot)
			defer unmarkJdVideoJobInFlight(resumeID)
			bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			bgCtx = withJdQuotaAlreadyReserved(bgCtx)
			if uid > 0 {
				bgCtx = withJdOwnerSubject(bgCtx, fmt.Sprintf("user:%d", uid))
			}
			if forcedSiteID > 0 {
				bgCtx = withJdStrictSelfHostRoute(bgCtx, forcedSiteID, s.nonSelfHostSiteIDs())
			}
			_, _ = s.ExecuteJdVideoJob(bgCtx, resumeID, execOpts)
		}()
		latestJob, _ := s.store.GetJdVideoJob(resumeID)
		writeOK(w, latestJob)
		return
	}

	audioMode := strings.ToLower(strings.TrimSpace(req.AudioMode))
	if audioMode != "ambient_bgm" {
		audioMode = "voiceover"
	}
	if !IsJdSkuMultiviewReady(*sku) && !req.AutoMultiview {
		writeErr(w, http.StatusBadRequest, "该商品尚未完成 16:9 无字多视图生成，请先生成多视图或勾选自动补齐多视图")
		return
	}

	slotIdx, allocStatus, allocErr := s.allocateAndMarkJdVideoSlot(*sku, req.SlotIndex)
	if allocErr != nil {
		writeErr(w, allocStatus, allocErr.Error())
		return
	}

	jobCode := fmt.Sprintf("JDV-%d-S%d-%d", sku.ID, slotIdx, time.Now().Unix()%100000)
	jdVideoReconcileMu.RLock()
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
	if cErr == nil && jobID > 0 {
		markJdVideoJobInFlight(jobID)
	}
	jdVideoReconcileMu.RUnlock()
	if cErr != nil {
		releaseVideoSlotInFlight(sku.ID, slotIdx)
		writeErr(w, http.StatusInternalServerError, "创建视频生成任务失败："+cErr.Error())
		return
	}

	execOpts := JdVideoExecOptions{
		AutoMultiview:    req.AutoMultiview,
		ImageModel:       strings.TrimSpace(req.ImageModel),
		CopywritingModel: strings.TrimSpace(req.CopywritingModel),
		ClientIP:         clientIP,
	}
	handedOffQuota = true
	go func() {
		defer releaseQuota()
		defer releaseVideoSlotInFlight(sku.ID, slotIdx)
		defer unmarkJdVideoJobInFlight(jobID)
		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		bgCtx = withJdQuotaAlreadyReserved(bgCtx)
		if uid > 0 {
			bgCtx = withJdOwnerSubject(bgCtx, fmt.Sprintf("user:%d", uid))
		}
		if forcedSiteID > 0 {
			bgCtx = withJdStrictSelfHostRoute(bgCtx, forcedSiteID, s.nonSelfHostSiteIDs())
		}
		_, _ = s.ExecuteJdVideoJob(bgCtx, jobID, execOpts)
	}()

	job, _ := s.store.GetJdVideoJob(jobID)
	writeOK(w, job)
}

// POST /api/jd/video/batch-job 批量队列发起 15s 种草视频生产（默认并发 2，保护 Sand AI 速率）。
func (s *Server) handleStartJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	uid, orgID, _, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && orgID <= 0 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效机构")
		return
	}
	clientIP := extractClientIP(r)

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
	resolvedVid := s.resolveJdProjectAiConfig("jd_video")
	if resolvedVid.HasRecord && !resolvedVid.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
		return
	}
	videoModel := s.pickJdVideoModel(resolvedVid.VideoModel)
	if qCode, qMsg, _, releasePre := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, videoModel, resolvedVid.VideoSiteID, nil, ""); qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	} else {
		releasePre()
	}
	if req.Concurrency <= 0 || req.Concurrency > 3 {
		req.Concurrency = 2
	}
	audioMode := strings.ToLower(strings.TrimSpace(req.AudioMode))
	if audioMode != "ambient_bgm" {
		audioMode = "voiceover"
	}

	type videoBatchPlan struct {
		sku       model.JdSkuPoolItem
		remaining int
	}
	plans := make([]videoBatchPlan, 0, len(req.SkuPoolIDs))
	totalPlannedSlots := 0
	invalidSkuCount := 0
	for _, sid := range req.SkuPoolIDs {
		sku, sErr := s.store.GetJdSkuPoolItem(sid)
		if sErr != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "video" || (isSupplier && (orgID <= 0 || sku.OrgID != orgID)) {
			invalidSkuCount++
			continue
		}
		maxSlots := store.ClampJdMaxCount(sku.MaxCount)
		nonRejected := 0
		if detail, dErr := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID); dErr == nil && detail != nil && detail.Item != nil {
			for _, ct := range detail.Item.Items {
				if !strings.EqualFold(strings.TrimSpace(ct.AuditStatus), "rejected") {
					nonRejected++
				}
			}
		}
		remaining := maxSlots - nonRejected
		if remaining <= 0 {
			continue
		}
		plans = append(plans, videoBatchPlan{sku: *sku, remaining: remaining})
		totalPlannedSlots += remaining
	}

	batchState := s.getJdVideoBatchJobState()
	batchState.mu.Lock()
	if batchState.status.Running {
		ownerOrg := batchState.status.OrgID
		batchState.mu.Unlock()
		if !jdBatchJobOwnedByOrg(ownerOrg, orgID, isSupplier) {
			writeErr(w, http.StatusConflict, "当前系统已有其他批量视频任务正在运行，请稍后再试")
			return
		}
		writeErr(w, http.StatusConflict, "当前已有批量视频任务正在运行，请等待完成或先停止")
		return
	}
	if totalPlannedSlots == 0 && invalidSkuCount == 0 {
		batchState.mu.Unlock()
		writeOK(w, jdVideoBatchJobStatus{
			Running:       false,
			Total:         0,
			CurrentSkuIDs: []string{},
			RecentJobIDs:  []int64{},
			FinishedAt:    time.Now().UnixMilli(),
		})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	batchState.cancel = cancel
	batchState.status = jdVideoBatchJobStatus{
		OrgID:         orgID,
		Running:       true,
		Total:         totalPlannedSlots + invalidSkuCount,
		Done:          invalidSkuCount,
		Failed:        invalidSkuCount,
		CurrentSkuIDs: []string{},
		RecentJobIDs:  []int64{},
		StartedAt:     time.Now().UnixMilli(),
	}
	if invalidSkuCount > 0 {
		batchState.status.LastError = "部分视频商品不存在、属图文池或无权限"
	}
	batchState.mu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			batchState.mu.Lock()
			batchState.status.Running = false
			batchState.status.CurrentSkuIDs = []string{}
			batchState.status.FinishedAt = time.Now().UnixMilli()
			batchState.cancel = nil
			batchState.mu.Unlock()
		}()

		sem := make(chan struct{}, req.Concurrency)
		var wg sync.WaitGroup
		for _, plan := range plans {
			if ctx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(p videoBatchPlan) {
				defer wg.Done()
				defer func() { <-sem }()

				sku := p.sku
				batchState.mu.Lock()
				batchState.status.CurrentSkuIDs = append(batchState.status.CurrentSkuIDs, sku.SkuID)
				batchState.mu.Unlock()

				for i := 0; i < p.remaining; i++ {
					if ctx.Err() != nil {
						return
					}
					var releaseSlotQuota func() = func() {}
					slotCtx := ctx
					if uid > 0 {
						slotCtx = withJdOwnerSubject(slotCtx, fmt.Sprintf("user:%d", uid))
						qCode, qMsg, forcedSiteID, rel := s.reserveActorAiQuotaForRequest(slotCtx, nil, uid, videoModel, resolvedVid.VideoSiteID, nil, "")
						if qCode != 0 {
							batchState.mu.Lock()
							batchState.status.Done++
							batchState.status.Failed++
							batchState.status.LastError = qMsg
							batchState.mu.Unlock()
							cancel()
							return
						}
						releaseSlotQuota = rel
						slotCtx = withJdQuotaAlreadyReserved(slotCtx)
						if forcedSiteID > 0 {
							slotCtx = withJdStrictSelfHostRoute(slotCtx, forcedSiteID, s.nonSelfHostSiteIDs())
						}
					}
					slotIdx, _, allocErr := s.allocateAndMarkJdVideoSlot(sku, 0)
					if allocErr != nil {
						releaseSlotQuota()
						batchState.mu.Lock()
						batchState.status.Done++
						batchState.status.Failed++
						batchState.status.LastError = allocErr.Error()
						batchState.mu.Unlock()
						continue
					}

					jobCode := fmt.Sprintf("JDV-B-%d-S%d-%d", sku.ID, slotIdx, time.Now().Unix()%100000)
					jdVideoReconcileMu.RLock()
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
					if cErr == nil && jobID > 0 {
						markJdVideoJobInFlight(jobID)
					}
					jdVideoReconcileMu.RUnlock()
					if cErr == nil && jobID > 0 {
						batchState.mu.Lock()
						batchState.status.RecentJobIDs = append(batchState.status.RecentJobIDs, jobID)
						batchState.mu.Unlock()
						_, runErr := s.ExecuteJdVideoJob(slotCtx, jobID, JdVideoExecOptions{
							AutoMultiview:    req.AutoMultiview,
							ImageModel:       req.ImageModel,
							CopywritingModel: req.CopywritingModel,
							ClientIP:         clientIP,
						})
						releaseSlotQuota()
						unmarkJdVideoJobInFlight(jobID)
						releaseVideoSlotInFlight(sku.ID, slotIdx)
						batchState.mu.Lock()
						batchState.status.Done++
						if runErr != nil {
							batchState.status.Failed++
							batchState.status.LastError = runErr.Error()
						} else {
							batchState.status.Succeeded++
						}
						batchState.mu.Unlock()
					} else {
						releaseSlotQuota()
						releaseVideoSlotInFlight(sku.ID, slotIdx)
						batchState.mu.Lock()
						batchState.status.Done++
						batchState.status.Failed++
						if cErr != nil {
							batchState.status.LastError = cErr.Error()
						}
						batchState.mu.Unlock()
					}
				}
			}(plan)
		}
		wg.Wait()
	}()

	writeOK(w, batchState.snapshot())
}

// GET /api/jd/video/batch-job 查询批量视频任务状态。
func (s *Server) handleGetJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdVideoBatchJobSnapshotForOrg(s.getJdVideoBatchJobState().snapshot(), orgID, isSupplier))
}

// POST /api/jd/video/batch-job/stop 停止批量视频任务队列。
func (s *Server) handleStopJdVideoBatchJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	batchState := s.getJdVideoBatchJobState()
	batchState.mu.Lock()
	if batchState.status.Running {
		if !jdBatchJobOwnedByOrg(batchState.status.OrgID, orgID, isSupplier) {
			batchState.mu.Unlock()
			writeErr(w, http.StatusForbidden, "无权停止其他机构的批量视频任务")
			return
		}
		if batchState.cancel != nil {
			batchState.status.StopRequested = true
			batchState.cancel()
		}
	}
	batchState.mu.Unlock()
	writeOK(w, filterJdVideoBatchJobSnapshotForOrg(batchState.snapshot(), orgID, isSupplier))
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
	s.reconcileZombieJdVideoJobs()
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
	s.reconcileZombieJdVideoJobs()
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
	claims := getClaims(r)
	if claims == nil || (claims.Role != "admin" && !claims.HasProject("jd_video")) {
		writeErr(w, http.StatusForbidden, "无京东视频业务访问权限")
		return
	}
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

func (s *Server) resolveJdVideoRecipeAndRawPath(contentID int64) (jdVideoRecipeMeta, string, *model.JdVideoJob) {
	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10))
	composedDir := filepath.Join(itemDir, "composed")
	var recipe jdVideoRecipeMeta
	hasRecipeFile := false
	if rb, rErr := os.ReadFile(filepath.Join(composedDir, "video_recipe.json")); rErr == nil && len(rb) > 0 {
		if json.Unmarshal(rb, &recipe) == nil {
			hasRecipeFile = true
		}
	}
	job, _ := s.store.GetJdVideoJobByContentID(contentID)
	if job != nil {
		if (!hasRecipeFile || (recipe.JobID == 0 && recipe.Title == "" && recipe.VoiceoverText == "")) && strings.TrimSpace(job.RecipeJSON) != "" {
			_ = json.Unmarshal([]byte(job.RecipeJSON), &recipe)
		}
		if recipe.JobID == 0 {
			recipe.JobID = job.ID
		}
		if recipe.JobCode == "" {
			recipe.JobCode = job.JobCode
		}
		if recipe.SkuPoolID == 0 {
			recipe.SkuPoolID = job.SkuPoolID
		}
		if recipe.SkuID == "" {
			recipe.SkuID = job.SkuID
		}
		if recipe.SlotIndex == 0 {
			recipe.SlotIndex = job.SlotIndex
		}
		if recipe.AudioMode == "" {
			recipe.AudioMode = job.AudioMode
		}
		if recipe.VoicePoolID == "" {
			recipe.VoicePoolID = job.VoicePoolID
		}
		if recipe.EngineUsed == "" {
			recipe.EngineUsed = job.EngineUsed
		}
		if recipe.Title == "" {
			recipe.Title = job.Title
		}
		if len(recipe.OverlayBadges) == 0 && len(job.OverlayBadges) > 0 {
			recipe.OverlayBadges = append([]string(nil), job.OverlayBadges...)
		}
		if len(recipe.VoiceoverSegments) == 0 && len(job.VoiceoverSegments) > 0 {
			recipe.VoiceoverSegments = append([]model.JdVideoVoiceoverSegment(nil), job.VoiceoverSegments...)
		}
		if recipe.TimelinePrompt == "" {
			recipe.TimelinePrompt = job.TimelinePrompt
		}
		if recipe.KeyframeURL == "" {
			recipe.KeyframeURL = job.KeyframeURL
		}
	}
	if recipe.VoiceoverText == "" && len(recipe.VoiceoverSegments) > 0 {
		parts := make([]string, 0, len(recipe.VoiceoverSegments))
		for _, seg := range recipe.VoiceoverSegments {
			if t := strings.TrimSpace(seg.Text); t != "" {
				parts = append(parts, t)
			}
		}
		recipe.VoiceoverText = strings.Join(parts, "，")
	}

	rawCandidates := []string{
		filepath.Join(composedDir, "raw_clean.mp4"),
		strings.TrimSpace(recipe.RawVideoPath),
	}
	if job != nil {
		rawCandidates = append(rawCandidates,
			strings.TrimSpace(job.RawVideoPath),
			filepath.Join(s.store.DataDir(), "jd_video_jobs", strconv.FormatInt(job.ID, 10), "raw_clean.mp4"),
		)
	}
	rawVideoPath := ""
	for _, cand := range rawCandidates {
		if cand == "" {
			continue
		}
		if st, sErr := os.Stat(cand); sErr == nil && !st.IsDir() && st.Size() > 0 {
			rawVideoPath = cand
			break
		}
	}
	return recipe, rawVideoPath, job
}

func splitVoiceoverTextSegments(text string) []string {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	for _, r := range cleaned {
		cur.WriteRune(r)
		if r == '。' || r == '！' || r == '？' || r == '；' || r == '\n' {
			if seg := strings.TrimSpace(cur.String()); seg != "" {
				out = append(out, seg)
			}
			cur.Reset()
		}
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		out = append(out, tail)
	}
	if len(out) <= 1 {
		var commaOut []string
		for _, part := range strings.Split(cleaned, "，") {
			if p := strings.TrimSpace(part); p != "" {
				commaOut = append(commaOut, p)
			}
		}
		if len(commaOut) > 1 {
			return commaOut
		}
	}
	return out
}

// POST /api/jd/video/items/{id}/remux 5 秒零视频算力重压接口（更换音色 / 改口播词 / 一键切换无口播版）。
func (s *Server) handleRemuxJdVideoItem(w http.ResponseWriter, r *http.Request) {
	contentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || contentID <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的内容 ID")
		return
	}
	uid, orgID, _, _, isSupplier := s.actorOrgScope(r)
	unlock := lockJdVideoRemux(contentID)
	defer unlock()

	item, err := s.store.GetJdContent(contentID)
	if err != nil || item == nil || item.BizType != "video" {
		writeErr(w, http.StatusNotFound, "视频成片记录不存在")
		return
	}
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的视频")
		return
	}

	var req struct {
		AudioMode         string                          `json:"audioMode"` // voiceover | ambient_bgm
		VoicePoolID       string                          `json:"voicePoolId"`
		Title             string                          `json:"title"`
		VoiceoverText     string                          `json:"voiceoverText"`
		VoiceoverSegments []model.JdVideoVoiceoverSegment `json:"voiceoverSegments,omitempty"`
		OverlayBadges     []string                        `json:"overlayBadges"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数无效")
		return
	}

	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(contentID, 10))
	composedDir := filepath.Join(itemDir, "composed")
	_ = os.MkdirAll(composedDir, 0o755)
	recipe, rawVideoPath, job := s.resolveJdVideoRecipeAndRawPath(contentID)
	if rawVideoPath == "" {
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

	// 无论口播或无口播模式，均执行标题/花字/台词机检校验（防止绕过违禁词）
	if audioMode == "voiceover" && voiceoverText == "" {
		writeErr(w, http.StatusBadRequest, "开启口播模式时，口播台词不能为空")
		return
	}
	{
		_, copySkill, _ := s.resolveProjectSkillPrompt("jd_video", SkillCodeJdSeedCopywriting, []string{"jd_graphic", "jd_video"}, jdSeedCopywritingFallbackMarkdown)
		lintScript := s.findJdCopyLintScriptPath(copySkill)
		if lintScript != "" {
			var sku *model.JdSkuPoolItem
			if item.SkuPoolID > 0 {
				sku, _ = s.store.GetJdSkuPoolItem(item.SkuPoolID)
			}
			lintBody := voiceoverText
			if audioMode != "voiceover" {
				skuNameForLint := item.ProductName
				if sku != nil && strings.TrimSpace(sku.SkuName) != "" {
					skuNameForLint = sku.SkuName
				}
				lintBody = padAmbientSummaryForLint(badges, skuNameForLint)
			}
			lintInput := map[string]any{
				"biz_mode":             "video_15s",
				"audio_mode":           audioMode,
				"remux_relaxed_length": audioMode != "voiceover",
				"title":                title,
				"body_text":            lintBody,
				"voiceover_text":       lintBody,
				"overlay_headline":     firstBadge(badges),
				"overlay_tags":         badges,
				"category":             item.Category,
				"ref_date":             time.Now().Format("2006-01-02"),
			}
			if sku != nil {
				lintInput["sku_fact_anchor"] = buildJdSkuStructuredAnchor(*sku, buildJdSkuFactAnchorText(sku))
				lintInput["multiview_meta"] = buildJdMultiviewLintMeta(sku.Multiview)
			}
			if rep, lErr := runJdCopyLintScript(r.Context(), lintScript, lintInput); lErr == nil && rep != nil && len(rep.Errors) > 0 {
				writeErr(w, http.StatusBadRequest, "文案质检未通过："+strings.Join(rep.Errors, "；"))
				return
			}
		}
	}

	// 透传原分段或按中文句读重新切段，保障字幕断句节拍不丢失
	activeSegments := req.VoiceoverSegments
	if len(activeSegments) == 0 && strings.TrimSpace(voiceoverText) == strings.TrimSpace(recipe.VoiceoverText) && len(recipe.VoiceoverSegments) > 0 {
		activeSegments = recipe.VoiceoverSegments
	}
	segTexts := make([]string, 0, len(activeSegments))
	for _, seg := range activeSegments {
		if t := strings.TrimSpace(seg.Text); t != "" {
			segTexts = append(segTexts, t)
		}
	}
	if len(segTexts) == 0 && audioMode == "voiceover" {
		segTexts = splitVoiceoverTextSegments(voiceoverText)
		if len(segTexts) > 0 {
			activeSegments = make([]model.JdVideoVoiceoverSegment, 0, len(segTexts))
			for i, st := range segTexts {
				activeSegments = append(activeSegments, model.JdVideoVoiceoverSegment{
					Slot: fmt.Sprintf("seg-%d", i+1),
					Text: st,
				})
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
		resolvedVid := s.resolveJdProjectAiConfig("jd_video")
		if resolvedVid.HasRecord && !resolvedVid.AiEnabled {
			writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
			return
		}
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, "speech-2.8-hd", 0, nil, "")
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		if forcedSiteID > 0 {
			releaseQuota()
			writeErr(w, http.StatusPaymentRequired, errQuotaInsufficient.Error())
			return
		}
		defer releaseQuota()

		chosen := aigateway.SelectJdVideoVoice(recipe.TargetGender, recipe.TargetAgeGroup, item.SkuID, item.SlotIndex, nil, voicePoolID)
		voicePoolID = chosen.ID
		var ttsErr error
		ttsRes, ttsErr = aigateway.SynthesizeJdSpeech(r.Context(), s.store, aigateway.TTSInvokeRequest{
			VoicePoolID: voicePoolID,
			Text:        voiceoverText,
			Segments:    segTexts,
			Gender:      recipe.TargetGender,
			AgeGroup:    recipe.TargetAgeGroup,
			SkuID:       item.SkuID,
			SlotIndex:   item.SlotIndex,
		})
		if ttsErr != nil {
			writeErr(w, http.StatusBadGateway, "重配 TTS 语音合成失败："+ttsErr.Error())
			return
		}
		if ttsRes.DurationMs > 14400 {
			baseSpd := chosen.DefaultSpeed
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
			if retryRes, rErr := aigateway.SynthesizeJdSpeech(r.Context(), s.store, aigateway.TTSInvokeRequest{
				VoicePoolID: voicePoolID,
				Text:        voiceoverText,
				Segments:    segTexts,
				Gender:      recipe.TargetGender,
				AgeGroup:    recipe.TargetAgeGroup,
				SkuID:       item.SkuID,
				SlotIndex:   item.SlotIndex,
				Speed:       boostSpeed,
			}); rErr == nil && retryRes != nil && retryRes.DurationMs < ttsRes.DurationMs {
				ttsRes = retryRes
			}
		}
		engineUsed = ttsRes.EngineUsed
	}

	coverPath := filepath.Join(itemDir, "cover.jpg")
	if _, cErr := os.Stat(coverPath); cErr != nil {
		if job != nil && strings.TrimSpace(job.CoverPath) != "" {
			if _, jcErr := os.Stat(job.CoverPath); jcErr == nil {
				coverPath = job.CoverPath
			}
		}
	}
	if _, cErr := os.Stat(coverPath); cErr != nil && strings.TrimSpace(item.CoverURL) != "" {
		if cb, fErr := s.fetchJdObjectBytes(r.Context(), s.resolveManagedObjectKeyFromURL(item.CoverURL), item.CoverURL); fErr == nil && len(cb) > 0 {
			_ = os.MkdirAll(itemDir, 0o755)
			_ = os.WriteFile(coverPath, cb, 0o644)
		}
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

	// 收集旧云端 objectKey，待新产物归档后清理陈旧对象（改标题旧目录 / 切无口播旧 subtitles.vtt）
	oldCloudKeys := make(map[string]bool)
	for _, mf := range item.MediaFiles {
		if k := s.resolveManagedObjectKeyFromURL(mf.URL); k != "" {
			oldCloudKeys[k] = true
		}
	}
	if covKey := s.resolveManagedObjectKeyFromURL(item.CoverURL); covKey != "" {
		oldCloudKeys[covKey] = true
	}
	objCfg, jdPrefix, objConfigured, _ := s.ResolveEffectiveStorageConfig()
	if objConfigured && objCfg.Enabled {
		if oldTxtKey := s.buildJdPostObjectKey(jdPrefix, *item, "文案.txt"); oldTxtKey != "" {
			oldCloudKeys[oldTxtKey] = true
		}
		if oldVttKey := s.buildJdPostObjectKey(jdPrefix, *item, "subtitles.vtt"); oldVttKey != "" {
			oldCloudKeys[oldVttKey] = true
		}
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
	if audioMode == "voiceover" {
		recipe.VoiceoverText = voiceoverText
		recipe.VoiceoverSegments = activeSegments
	}
	recipe.OverlayBadges = badges

	updatedItem := *item
	updatedItem.Title = title
	if audioMode == "voiceover" {
		updatedItem.BodyText = voiceoverText
	} else {
		updatedItem.BodyText = strings.Join(badges, "｜")
	}
	updatedItem.DurationSec = muxRes.DurationSec
	// 状态流转闭环：已驳回重压自动回流待审；外部供应商不可借重压免审篡改已通过/已上线成片
	shouldResetPending := strings.EqualFold(item.AuditStatus, "rejected") ||
		(isSupplier && (strings.EqualFold(item.AuditStatus, "approved") || item.PublishedOnline))
	if shouldResetPending {
		updatedItem.AuditStatus = "pending"
		updatedItem.AuditNote = ""
		updatedItem.AuditorName = ""
		updatedItem.AuditedAt = 0
		updatedItem.PublishedOnline = false
		updatedItem.OnlineContentID = ""
	}
	if _, sErr := s.store.SaveJdContent(updatedItem); sErr != nil {
		_ = os.Remove(outVideoPath)
		writeErr(w, http.StatusInternalServerError, "更新视频记录失败："+sErr.Error())
		return
	}
	if shouldResetPending {
		_ = s.store.ResetJdContentPending(contentID, "video")
	}

	if audioMode != "voiceover" {
		_ = os.Remove(filepath.Join(itemDir, "subtitles.vtt"))
	}

	mediaFiles, coverURL, archErr := s.archiveJdVideoArtifactsToContent(r.Context(), contentID, outVideoPath, coverPath, muxRes.VttPath, rawVideoPath, recipe)
	_ = os.Remove(outVideoPath)
	if archErr != nil {
		_, _ = s.store.SaveJdContent(*item)
		writeErr(w, http.StatusInternalServerError, "归档重压成片失败："+archErr.Error())
		return
	}
	remuxVer := strconv.FormatInt(time.Now().UnixMilli(), 10)
	for i := range mediaFiles {
		mediaFiles[i].URL = appendVideoCacheBustVersion(mediaFiles[i].URL, remuxVer)
	}
	if coverURL != "" {
		coverURL = appendVideoCacheBustVersion(coverURL, remuxVer)
	} else {
		coverURL = item.CoverURL
	}
	hasCoverEntry := false
	for _, mf := range mediaFiles {
		if mf.StoredName == "cover.jpg" || mf.Name == "cover.jpg" {
			hasCoverEntry = true
			break
		}
	}
	if !hasCoverEntry {
		var preservedCover *model.JdMediaFile
		for i := range item.MediaFiles {
			mf := item.MediaFiles[i]
			if mf.StoredName == "cover.jpg" || mf.Name == "cover.jpg" || strings.HasPrefix(strings.ToLower(mf.MimeType), "image/") {
				cp := mf
				preservedCover = &cp
				break
			}
		}
		if preservedCover != nil {
			mediaFiles = append(mediaFiles, *preservedCover)
			if coverURL == "" {
				coverURL = preservedCover.URL
			}
		} else if strings.TrimSpace(coverURL) != "" {
			mediaFiles = append(mediaFiles, model.JdMediaFile{
				Name:       "cover.jpg",
				StoredName: "cover.jpg",
				URL:        coverURL,
				MimeType:   "image/jpeg",
			})
		}
	}
	if uErr := s.store.UpdateJdMediaFiles(contentID, coverURL, mediaFiles); uErr != nil {
		writeErr(w, http.StatusInternalServerError, "更新视频媒体索引失败："+uErr.Error())
		return
	}

	if len(oldCloudKeys) > 0 {
		newCloudKeys := make(map[string]bool)
		for _, mf := range mediaFiles {
			if k := s.resolveManagedObjectKeyFromURL(mf.URL); k != "" {
				newCloudKeys[k] = true
			}
		}
		if k := s.resolveManagedObjectKeyFromURL(coverURL); k != "" {
			newCloudKeys[k] = true
		}
		if objConfigured && objCfg.Enabled {
			if curTxtKey := s.buildJdPostObjectKey(jdPrefix, updatedItem, "文案.txt"); curTxtKey != "" {
				newCloudKeys[curTxtKey] = true
			}
		}
		for oldKey := range oldCloudKeys {
			if newCloudKeys[oldKey] {
				continue
			}
			_, _ = s.deleteJdObjectTracked(r.Context(), oldKey)
		}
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
		if audioMode == "voiceover" {
			job.VoiceoverSegments = activeSegments
		}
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
	recipe, rawVideoPath, _ := s.resolveJdVideoRecipeAndRawPath(contentID)
	writeOK(w, map[string]any{
		"recipe":        recipe,
		"canQuickRemux": rawVideoPath != "",
	})
}
