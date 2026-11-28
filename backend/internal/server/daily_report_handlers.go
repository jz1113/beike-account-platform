package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const dailyReportPollInterval = 45 * time.Second

func (s *Server) reportHTTPClient() *http.Client {
	if s.dailyReportHTTPClient != nil {
		return s.dailyReportHTTPClient
	}
	return &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (s *Server) postWebhookChunk(ctx context.Context, channelType, webhookURL, content string) error {
	var bodyMap map[string]any
	switch strings.ToLower(strings.TrimSpace(channelType)) {
	case "feishu":
		bodyMap = map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": content},
		}
	case "dingtalk":
		bodyMap = map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"title": "贝壳AIGC业务日报",
				"text":  content,
			},
		}
	default:
		// 企业微信群机器人标准 markdown 报文（与原夸克系统保持一致）
		bodyMap = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"content": content},
		}
	}

	payload, err := json.Marshal(bodyMap)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := s.reportHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("机器人平台返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
	}
	if len(rawResp) > 0 && json.Unmarshal(rawResp, &out) == nil {
		if out.ErrCode != 0 {
			return fmt.Errorf("机器人返回错误 %d: %s", out.ErrCode, out.ErrMsg)
		}
		if out.Code != 0 {
			return fmt.Errorf("飞书返回错误 %d: %s", out.Code, out.Msg)
		}
	}
	return nil
}

func (s *Server) dispatchDailyReport(
	ctx context.Context,
	cfg model.DailyReportConfig,
	triggerType string,
	actorName string,
	now time.Time,
) (model.DailyReportPreview, error) {
	resolvedChannel, cleanWebhook, err := store.ValidateDailyReportWebhook(cfg.ChannelType, cfg.WebhookURL)
	if err != nil {
		return model.DailyReportPreview{}, err
	}
	if cleanWebhook == "" {
		return model.DailyReportPreview{}, fmt.Errorf("未配置群机器人 Webhook 地址")
	}

	useRealtime := triggerType == "test"
	preview, err := s.store.BuildDailyReport(cfg.BizLine, now, cfg.Deadline, useRealtime)
	if err != nil {
		return model.DailyReportPreview{}, err
	}

	startAt := time.Now()
	var sendErr error
	for _, chunk := range preview.Chunks {
		if sendErr = s.postWebhookChunk(ctx, resolvedChannel, cleanWebhook, chunk); sendErr != nil {
			break
		}
	}
	costMs := time.Since(startAt).Milliseconds()
	if costMs < 1 {
		costMs = 1
	}

	status := "ok"
	errMsg := ""
	statusCode := 200
	logMsg := fmt.Sprintf("日报推送成功（共 %d 段）", len(preview.Chunks))
	if sendErr != nil {
		status = "error"
		errMsg = sendErr.Error()
		statusCode = 502
		logMsg = errMsg
	}

	_ = s.store.RecordDailyReportSend(model.DailyReportSendLog{
		BizLine:        cfg.BizLine,
		ReportDate:     preview.ReportDate,
		TriggerType:    triggerType,
		Deadline:       cfg.Deadline,
		Status:         status,
		ContentPreview: preview.Content,
		ErrorMsg:       errMsg,
		DurationMs:     costMs,
		ActorName:      actorName,
		CreatedAt:      time.Now().UnixMilli(),
	})

	_ = s.store.InsertPullLog(model.PullLog{
		Direction:  "outbound",
		ScopeType:  "project",
		Channel:    platformChannelLabel(cfg.BizLine),
		Endpoint:   "daily-report:" + resolvedChannel,
		Query:      "trigger=" + triggerType + "&date=" + preview.ReportDate,
		ClientIP:   "127.0.0.1",
		SignValid:  sendErr == nil,
		StatusCode: statusCode,
		Message:    logMsg,
		DurationMs: costMs,
	})

	if sendErr == nil && (triggerType == "auto" || triggerType == "manual") {
		_ = s.store.MarkAutoReportSent(cfg.BizLine, preview.ReportDate, time.Now().UnixMilli())
	}

	return preview, sendErr
}

// runDailyReportWorker 后台按分钟轮询检查已启用的业务日报，到达截止时间后自动推送且当天不重复发送
func (s *Server) runDailyReportWorker(ctx context.Context) {
	s.runDailyReportTick(ctx, time.Now())
	ticker := time.NewTicker(dailyReportPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.runDailyReportTick(ctx, now)
		}
	}
}

func (s *Server) runDailyReportTick(ctx context.Context, now time.Time) {
	s.dailyReportMu.Lock()
	defer s.dailyReportMu.Unlock()

	configs, err := s.store.ListDailyReportConfigs()
	if err != nil {
		log.Printf("daily-report worker: 读取配置失败: %v", err)
		return
	}
	cstNow := now.In(store.ShanghaiTZ)
	weekday := cstNow.Weekday()

	for _, cfg := range configs {
		if ctx.Err() != nil {
			return
		}
		if !cfg.Enabled || strings.TrimSpace(cfg.WebhookURL) == "" {
			continue
		}
		if cfg.SkipWeekend && (weekday == time.Saturday || weekday == time.Sunday) {
			continue
		}
		offset, _, parseErr := store.ParseReportDeadline(cfg.Deadline)
		if parseErr != nil {
			continue
		}
		day, _, _, ready := store.ReportingWindow(cstNow, offset)
		if !ready {
			continue
		}
		sent, checkErr := s.store.HasAutoReportSent(cfg.BizLine, day)
		if checkErr != nil || sent {
			continue
		}
		if _, pushErr := s.dispatchDailyReport(ctx, cfg, "auto", "系统定时任务", cstNow); pushErr != nil {
			log.Printf("daily-report worker: %s (%s) 推送失败: %v", cfg.BizLine, day, pushErr)
		}
	}
}

// ==================== HTTP 管理端接口 ====================

func (s *Server) handleListDailyReports(w http.ResponseWriter, _ *http.Request) {
	configs, err := s.store.ListDailyReportConfigs()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询每日日报配置失败")
		return
	}
	sends, err := s.store.ListDailyReportSends("", 60)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询日报推送历史失败")
		return
	}
	writeOK(w, model.DailyReportsOverview{
		Configs: configs,
		Sends:   sends,
	})
}

func (s *Server) handleSaveDailyReportConfig(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	var req model.DailyReportConfig
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if bizLine != "" {
		req.BizLine = bizLine
	}
	actor := s.actorNameForLog(r)
	saved, err := s.store.SaveDailyReportConfig(req, actor)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.RecordBizLog(
		saved.BizLine,
		1,
		"平台管理部",
		0,
		actor,
		"config",
		"配置每日日报推送："+platformChannelLabel(saved.BizLine),
		fmt.Sprintf("启用=%v，平台=%s，截止时间=%s，周末免打扰=%v", saved.Enabled, saved.ChannelType, saved.Deadline, saved.SkipWeekend),
	)
	writeOK(w, saved)
}

func (s *Server) handlePreviewDailyReport(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	cfg, err := s.store.GetDailyReportConfig(bizLine)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	useRealtime := mode != "deadline"
	preview, err := s.store.BuildDailyReport(cfg.BizLine, time.Now(), cfg.Deadline, useRealtime)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成日报预览失败")
		return
	}
	writeOK(w, preview)
}

func (s *Server) handleSendDailyReport(w http.ResponseWriter, r *http.Request) {
	bizLine := strings.TrimSpace(r.PathValue("bizLine"))
	cfg, err := s.store.GetDailyReportConfig(bizLine)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	var req struct {
		TriggerType string `json:"triggerType"`
		ChannelType string `json:"channelType"`
		WebhookURL  string `json:"webhookUrl"`
		Deadline    string `json:"deadline"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	triggerType := "test"
	if strings.EqualFold(strings.TrimSpace(req.TriggerType), "manual") {
		triggerType = "manual"
	}
	effectiveCfg := *cfg
	if strings.TrimSpace(req.ChannelType) != "" {
		effectiveCfg.ChannelType = strings.TrimSpace(req.ChannelType)
	}
	if strings.TrimSpace(req.WebhookURL) != "" {
		effectiveCfg.WebhookURL = strings.TrimSpace(req.WebhookURL)
	}
	if strings.TrimSpace(req.Deadline) != "" {
		if _, clock, pErr := store.ParseReportDeadline(req.Deadline); pErr != nil {
			writeErr(w, http.StatusBadRequest, pErr.Error())
			return
		} else {
			effectiveCfg.Deadline = clock
		}
	}

	actor := s.actorNameForLog(r)
	preview, sendErr := s.dispatchDailyReport(r.Context(), effectiveCfg, triggerType, actor, time.Now())
	if sendErr != nil {
		writeErr(w, http.StatusBadGateway, sendErr.Error())
		return
	}
	actionTitle := "发送测试日报："
	if triggerType == "manual" {
		actionTitle = "手动推送今日日报："
	}
	s.store.RecordBizLog(
		effectiveCfg.BizLine,
		1,
		"平台管理部",
		0,
		actor,
		"push_daily_report",
		actionTitle+platformChannelLabel(effectiveCfg.BizLine),
		fmt.Sprintf("日期=%s，平台=%s，分段=%d", preview.ReportDate, effectiveCfg.ChannelType, len(preview.Chunks)),
	)
	writeOK(w, preview)
}
