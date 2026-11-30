package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const (
	defaultDailyReportDeadline = "18:00"
	dailyReportMaxChunkBytes   = 3800
	dailyReportKeepLogCount    = 100
)

// ShanghaiTZ 固定使用东八区北京时间，避免依赖运行容器内的 tzdata 文件
var ShanghaiTZ = time.FixedZone("CST", 8*3600)

var dailyReportBizOrder = []string{
	"quark_account",
	"meituan_novel",
	"jd_graphic",
	"jd_video",
}

func isValidDailyReportBiz(bizLine string) bool {
	for _, b := range dailyReportBizOrder {
		if b == bizLine {
			return true
		}
	}
	return false
}

// MaskWebhookURL 对群机器人 Webhook 敏感 token 做脱敏展示
func MaskWebhookURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		if len(trimmed) <= 12 {
			return "••••••••"
		}
		return trimmed[:12] + "••••"
	}
	q := parsed.Query()
	for _, k := range []string{"key", "access_token", "token"} {
		if val := q.Get(k); val != "" {
			masked := "••••"
			if len(val) > 8 {
				masked = val[:4] + "••••" + val[len(val)-4:]
			}
			q.Set(k, masked)
			parsed.RawQuery = q.Encode()
			return parsed.String()
		}
	}
	p := parsed.Path
	if idx := strings.LastIndex(p, "/"); idx >= 0 && len(p)-idx-1 > 8 {
		tok := p[idx+1:]
		parsed.Path = p[:idx+1] + tok[:4] + "••••" + tok[len(tok)-4:]
		return parsed.String()
	}
	return trimmed
}

// ParseReportDeadline 校验并标准化 HH:MM（00:00 ~ 23:59）
func ParseReportDeadline(raw string) (time.Duration, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = defaultDailyReportDeadline
	}
	if len(trimmed) != 5 || trimmed[2] != ':' {
		return 0, "", errors.New("推送截止时间格式应为 HH:MM（例如 18:00）")
	}
	parsed, err := time.Parse("15:04", trimmed)
	if err != nil {
		return 0, "", errors.New("推送截止时间格式应为 HH:MM（例如 18:00）")
	}
	offset := time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute
	clock := fmt.Sprintf("%02d:%02d", parsed.Hour(), parsed.Minute())
	return offset, clock, nil
}

// ValidateDailyReportWebhook 严格校验企业微信/飞书/钉钉群机器人 Webhook，防范 SSRF
func ValidateDailyReportWebhook(channelType, rawURL string) (string, string, error) {
	clean := strings.TrimSpace(rawURL)
	ch := strings.ToLower(strings.TrimSpace(channelType))
	if ch == "" {
		ch = "wecom"
	}
	if clean == "" {
		return ch, "", nil
	}
	parsed, err := url.Parse(clean)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" || parsed.Port() != "" {
		return ch, "", errors.New("仅支持官方群机器人 HTTPS Webhook 地址，且不能包含端口或特殊认证段")
	}

	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	path := parsed.EscapedPath()
	query := parsed.Query()

	switch host {
	case "qyapi.weixin.qq.com":
		if path != "/cgi-bin/webhook/send" {
			return ch, "", errors.New("企业微信群机器人地址路径应为 /cgi-bin/webhook/send")
		}
		key := query.Get("key")
		if len(query) != 1 || len(key) < 8 || len(key) > 128 || strings.ContainsAny(key, " \t\r\n") {
			return ch, "", errors.New("企业微信 Webhook 缺少有效 key 参数")
		}
		return "wecom", clean, nil
	case "open.feishu.cn", "open.larksuite.com":
		if !strings.HasPrefix(path, "/open-apis/bot/v2/hook/") {
			return ch, "", errors.New("飞书群机器人地址路径应以 /open-apis/bot/v2/hook/ 开头")
		}
		tok := strings.TrimPrefix(path, "/open-apis/bot/v2/hook/")
		if len(tok) < 8 || len(tok) > 128 || strings.Contains(tok, "/") || strings.ContainsAny(tok, " \t\r\n") {
			return ch, "", errors.New("飞书群机器人 Webhook 缺少有效 hook token")
		}
		return "feishu", clean, nil
	case "oapi.dingtalk.com":
		if path != "/robot/send" {
			return ch, "", errors.New("钉钉群机器人地址路径应为 /robot/send")
		}
		tok := query.Get("access_token")
		if len(tok) < 8 || len(tok) > 256 || strings.ContainsAny(tok, " \t\r\n") {
			return ch, "", errors.New("钉钉群机器人 Webhook 缺少有效 access_token 参数")
		}
		return "dingtalk", clean, nil
	default:
		return ch, "", errors.New("出于安全限制，仅允许企业微信 (qyapi.weixin.qq.com)、飞书 (open.feishu.cn) 或钉钉 (oapi.dingtalk.com) 官方群机器人 Webhook")
	}
}

// ReportingWindow 计算北京时间当天 00:00 至截止时间的统计窗口
func ReportingWindow(now time.Time, deadline time.Duration) (day string, start, end time.Time, ready bool) {
	cstNow := now.In(ShanghaiTZ)
	y, m, d := cstNow.Date()
	start = time.Date(y, m, d, 0, 0, 0, 0, ShanghaiTZ)
	end = start.Add(deadline)
	day = start.Format("2006-01-02")
	ready = !cstNow.Before(end)
	return day, start, end, ready
}

// EnsureDailyReportConfigs 幂等初始化各业务线日报推送默认配置
func (s *Store) EnsureDailyReportConfigs() error {
	for _, biz := range dailyReportBizOrder {
		_, err := s.db.Exec(`
			INSERT INTO daily_report_configs (biz_line, enabled, channel_type, webhook_url, deadline, skip_weekend, updated_at)
			VALUES (?, 0, 'wecom', '', ?, 0, 0)
			ON CONFLICT (biz_line) DO NOTHING`,
			biz, defaultDailyReportDeadline,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

const dailyReportConfigCols = `
	biz_line, enabled, channel_type, webhook_url, deadline, skip_weekend,
	last_sent_date, last_sent_at, last_status, last_error, updated_by, updated_at,
	COALESCE((SELECT MAX(sent.report_date) FROM daily_report_auto_locks sent
	          WHERE sent.biz_line = daily_report_configs.biz_line), '')
`

func scanDailyReportConfig(sc interface{ Scan(dest ...any) error }) (model.DailyReportConfig, error) {
	var cfg model.DailyReportConfig
	var enabledInt, skipWeekendInt int
	err := sc.Scan(
		&cfg.BizLine,
		&enabledInt,
		&cfg.ChannelType,
		&cfg.WebhookURL,
		&cfg.Deadline,
		&skipWeekendInt,
		&cfg.LastSentDate,
		&cfg.LastSentAt,
		&cfg.LastStatus,
		&cfg.LastError,
		&cfg.UpdatedBy,
		&cfg.UpdatedAt,
		&cfg.LastOfficialSentDate,
	)
	if err != nil {
		return cfg, err
	}
	cfg.Enabled = enabledInt == 1
	cfg.SkipWeekend = skipWeekendInt == 1
	if strings.TrimSpace(cfg.ChannelType) == "" {
		cfg.ChannelType = "wecom"
	}
	if strings.TrimSpace(cfg.Deadline) == "" {
		cfg.Deadline = defaultDailyReportDeadline
	}
	cfg.WebhookURL = strings.TrimSpace(cfg.WebhookURL)
	cfg.HasWebhook = cfg.WebhookURL != ""
	cfg.WebhookMasked = MaskWebhookURL(cfg.WebhookURL)
	return cfg, nil
}

// ListDailyReportConfigs 按固定业务顺序返回全部日报推送配置
func (s *Store) ListDailyReportConfigs() ([]model.DailyReportConfig, error) {
	if err := s.EnsureDailyReportConfigs(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT ` + dailyReportConfigCols + ` FROM daily_report_configs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byBiz := make(map[string]model.DailyReportConfig, len(dailyReportBizOrder))
	for rows.Next() {
		cfg, scanErr := scanDailyReportConfig(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		byBiz[cfg.BizLine] = cfg
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]model.DailyReportConfig, 0, len(dailyReportBizOrder))
	for _, biz := range dailyReportBizOrder {
		if cfg, ok := byBiz[biz]; ok {
			out = append(out, cfg)
		}
	}
	return out, nil
}

// GetDailyReportConfig 读取单个业务的日报配置
func (s *Store) GetDailyReportConfig(bizLine string) (*model.DailyReportConfig, error) {
	bizLine = strings.TrimSpace(bizLine)
	if !isValidDailyReportBiz(bizLine) {
		return nil, errors.New("不支持的业务线标识")
	}
	if err := s.EnsureDailyReportConfigs(); err != nil {
		return nil, err
	}
	row := s.db.QueryRow(`SELECT `+dailyReportConfigCols+` FROM daily_report_configs WHERE biz_line = ?`, bizLine)
	cfg, err := scanDailyReportConfig(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("未找到该业务的日报配置")
		}
		return nil, err
	}
	return &cfg, nil
}

// SaveDailyReportConfig 校验并持久化指定业务的日报推送配置
func (s *Store) SaveDailyReportConfig(cfg model.DailyReportConfig, actorName string) (*model.DailyReportConfig, error) {
	bizLine := strings.TrimSpace(cfg.BizLine)
	if !isValidDailyReportBiz(bizLine) {
		return nil, errors.New("不支持的业务线标识")
	}
	_, clock, err := ParseReportDeadline(cfg.Deadline)
	if err != nil {
		return nil, err
	}
	resolvedChannel, cleanWebhook, err := ValidateDailyReportWebhook(cfg.ChannelType, cfg.WebhookURL)
	if err != nil {
		return nil, err
	}
	if cfg.Enabled && cleanWebhook == "" {
		return nil, errors.New("启用每日自动推送前请先填写群机器人 Webhook 地址")
	}

	now := time.Now().UnixMilli()
	_, err = s.db.Exec(`
		INSERT INTO daily_report_configs (
			biz_line, enabled, channel_type, webhook_url, deadline, skip_weekend, updated_by, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (biz_line) DO UPDATE SET
			enabled = excluded.enabled,
			channel_type = excluded.channel_type,
			webhook_url = excluded.webhook_url,
			deadline = excluded.deadline,
			skip_weekend = excluded.skip_weekend,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		bizLine,
		boolToInt(cfg.Enabled),
		resolvedChannel,
		cleanWebhook,
		clock,
		boolToInt(cfg.SkipWeekend),
		strings.TrimSpace(actorName),
		now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetDailyReportConfig(bizLine)
}

// HasAutoReportSent 查询当天自动日报是否已完成推送
func (s *Store) HasAutoReportSent(bizLine, reportDate string) (bool, error) {
	var cnt int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM daily_report_auto_locks WHERE biz_line = ? AND report_date = ?`,
		bizLine, reportDate,
	).Scan(&cnt)
	return cnt > 0, err
}

// MarkAutoReportSent 记录当天自动日报已完成推送（幂等锁）
func (s *Store) MarkAutoReportSent(bizLine, reportDate string, sentAt int64) error {
	if sentAt == 0 {
		sentAt = time.Now().UnixMilli()
	}
	_, err := s.db.Exec(`
		INSERT INTO daily_report_auto_locks (biz_line, report_date, sent_at)
		VALUES (?, ?, ?)
		ON CONFLICT (biz_line, report_date) DO UPDATE SET sent_at = excluded.sent_at`,
		bizLine, reportDate, sentAt,
	)
	return err
}

// RecordDailyReportSend 写入推送历史并更新配置表最近一次推送状态
func (s *Store) RecordDailyReportSend(entry model.DailyReportSendLog) error {
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().UnixMilli()
	}
	if strings.TrimSpace(entry.Status) == "" {
		entry.Status = "ok"
	}
	preview := entry.ContentPreview
	if len([]rune(preview)) > 2000 {
		preview = string([]rune(preview)[:2000]) + "\n…"
	}
	errMsg := entry.ErrorMsg
	if len([]rune(errMsg)) > 500 {
		errMsg = string([]rune(errMsg)[:500])
	}
	_, err := s.db.Exec(`
		INSERT INTO daily_report_sends (
			biz_line, report_date, trigger_type, deadline, status, content_preview, error_msg, duration_ms, actor_name, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.BizLine,
		entry.ReportDate,
		entry.TriggerType,
		entry.Deadline,
		entry.Status,
		preview,
		errMsg,
		entry.DurationMs,
		entry.ActorName,
		entry.CreatedAt,
	)
	if err != nil {
		return err
	}

	_, _ = s.db.Exec(`
		UPDATE daily_report_configs
		SET last_sent_date = ?, last_sent_at = ?, last_status = ?, last_error = ?
		WHERE biz_line = ?`,
		entry.ReportDate,
		entry.CreatedAt,
		entry.Status,
		errMsg,
		entry.BizLine,
	)

	// 仅保留每业务最近 100 条推送日志，避免长期积累膨胀
	_, _ = s.db.Exec(`
		DELETE FROM daily_report_sends
		WHERE biz_line = ? AND id NOT IN (
			SELECT id FROM daily_report_sends WHERE biz_line = ? ORDER BY id DESC LIMIT ?
		)`,
		entry.BizLine, entry.BizLine, dailyReportKeepLogCount,
	)
	return nil
}

// ListDailyReportSends 查询推送历史记录
func (s *Store) ListDailyReportSends(bizLine string, limit int) ([]model.DailyReportSendLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if strings.TrimSpace(bizLine) != "" {
		rows, err = s.db.Query(`
			SELECT id, biz_line, report_date, trigger_type, deadline, status, content_preview, error_msg, duration_ms, actor_name, created_at
			FROM daily_report_sends WHERE biz_line = ? ORDER BY id DESC LIMIT ?`,
			strings.TrimSpace(bizLine), limit,
		)
	} else {
		rows, err = s.db.Query(`
			SELECT id, biz_line, report_date, trigger_type, deadline, status, content_preview, error_msg, duration_ms, actor_name, created_at
			FROM daily_report_sends ORDER BY id DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.DailyReportSendLog, 0)
	for rows.Next() {
		var item model.DailyReportSendLog
		if scanErr := rows.Scan(
			&item.ID,
			&item.BizLine,
			&item.ReportDate,
			&item.TriggerType,
			&item.Deadline,
			&item.Status,
			&item.ContentPreview,
			&item.ErrorMsg,
			&item.DurationMs,
			&item.ActorName,
			&item.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// ==================== 分业务日报聚合与报文生成 ====================

type quarkOrgDigestStat struct {
	ID        int64
	Name      string
	Submitted int64
	Approved  int64
	Exported  int64
}

func chunkDailyLines(header, continuedHeader string, lines []string, maxBytes int) []string {
	if maxBytes <= 512 {
		maxBytes = dailyReportMaxChunkBytes
	}
	chunks := []string{header}
	for _, line := range lines {
		last := len(chunks) - 1
		candidate := chunks[last] + line + "\n"
		if len(candidate) <= maxBytes {
			chunks[last] = candidate
			continue
		}
		chunks = append(chunks, continuedHeader+line+"\n")
	}
	for i, chunk := range chunks {
		chunks[i] = strings.TrimRight(chunk, "\n")
	}
	return chunks
}

// BuildDailyReport 按指定业务线生成当日 00:00 至截止点（或当前实时）的日报内容
func (s *Store) BuildDailyReport(bizLine string, now time.Time, deadline string, useNowAsEnd bool) (model.DailyReportPreview, error) {
	bizLine = strings.TrimSpace(bizLine)
	if !isValidDailyReportBiz(bizLine) {
		return model.DailyReportPreview{}, errors.New("不支持的业务线标识")
	}
	offset, clock, err := ParseReportDeadline(deadline)
	if err != nil {
		offset = 18 * time.Hour
		clock = defaultDailyReportDeadline
	}
	day, start, deadlineEnd, _ := ReportingWindow(now, offset)
	cstNow := now.In(ShanghaiTZ)
	end := deadlineEnd
	windowLabel := fmt.Sprintf("截至 %s", clock)
	if useNowAsEnd {
		end = cstNow
		windowLabel = fmt.Sprintf("截至 %s（实时预览）", cstNow.Format("15:04"))
	}

	startMs := start.UnixMilli()
	endMs := end.UnixMilli()

	var chunks []string
	switch bizLine {
	case "quark_account":
		chunks, err = s.buildQuarkDailyChunks(day, windowLabel, startMs, endMs)
	case "meituan_novel":
		chunks, err = s.buildMeituanDailyChunks(day, windowLabel, startMs, endMs)
	case "jd_graphic":
		chunks, err = s.buildJDDailyChunks("jd_graphic", "京东图文", "篇", day, windowLabel, startMs, endMs)
	case "jd_video":
		chunks, err = s.buildJDDailyChunks("jd_video", "京东视频", "条", day, windowLabel, startMs, endMs)
	}
	if err != nil {
		return model.DailyReportPreview{}, err
	}

	return model.DailyReportPreview{
		BizLine:     bizLine,
		ReportDate:  day,
		WindowLabel: windowLabel,
		Content:     strings.Join(chunks, "\n\n---\n\n"),
		Chunks:      chunks,
	}, nil
}

// buildQuarkDailyChunks 100% 沿用原夸克系统日报统计口径：新提报 / 终审通过（账号最后一条终审决策）/ 最终提报（导出交付）与机构明细
func (s *Store) buildQuarkDailyChunks(day, windowLabel string, startMs, endMs int64) ([]string, error) {
	// 1. 终审事件按 (account_id, id) 升序扫描，仅保留每个账号在时间窗内最后一条决策为 APPROVED 的记录
	revRows, err := s.db.Query(`
		SELECT account_id, org_id, decision
		FROM quark_account_reviews
		WHERE created_at >= ? AND created_at < ?
		ORDER BY account_id ASC, id ASC`,
		startMs, endMs,
	)
	if err != nil {
		return nil, err
	}
	type revDecision struct {
		orgID    int64
		decision string
	}
	lastDecisionByAccount := make(map[int64]revDecision)
	for revRows.Next() {
		var accID, orgID int64
		var decision string
		if scanErr := revRows.Scan(&accID, &orgID, &decision); scanErr != nil {
			revRows.Close()
			return nil, scanErr
		}
		lastDecisionByAccount[accID] = revDecision{orgID: orgID, decision: strings.ToUpper(strings.TrimSpace(decision))}
	}
	if rowErr := revRows.Err(); rowErr != nil {
		revRows.Close()
		return nil, rowErr
	}
	revRows.Close()

	approvedByOrg := make(map[int64]int64)
	for _, ev := range lastDecisionByAccount {
		if ev.decision == "APPROVED" {
			approvedByOrg[ev.orgID]++
		}
	}

	// 2. 新提报按机构汇总
	submittedByOrg := make(map[int64]int64)
	subRows, err := s.db.Query(`
		SELECT org_id, COUNT(*)
		FROM quark_accounts
		WHERE created_at >= ? AND created_at < ?
		GROUP BY org_id`,
		startMs, endMs,
	)
	if err != nil {
		return nil, err
	}
	for subRows.Next() {
		var orgID, cnt int64
		if scanErr := subRows.Scan(&orgID, &cnt); scanErr != nil {
			subRows.Close()
			return nil, scanErr
		}
		submittedByOrg[orgID] = cnt
	}
	subRows.Close()

	// 3. 最终提报（导出交付给夸克侧）按机构汇总
	exportedByOrg := make(map[int64]int64)
	expRows, err := s.db.Query(`
		SELECT a.org_id, COUNT(*)
		FROM quark_export_items ei
		JOIN quark_exports e ON e.id = ei.export_id
		JOIN quark_accounts a ON a.id = ei.account_id
		WHERE e.created_at >= ? AND e.created_at < ?
		GROUP BY a.org_id`,
		startMs, endMs,
	)
	if err != nil {
		return nil, err
	}
	for expRows.Next() {
		var orgID, cnt int64
		if scanErr := expRows.Scan(&orgID, &cnt); scanErr != nil {
			expRows.Close()
			return nil, scanErr
		}
		exportedByOrg[orgID] = cnt
	}
	expRows.Close()

	// 4. 加载所有夸克供应商机构（兼容老数据 biz_line 为空或 project_scopes 含 quark_account）
	orgRows, err := s.db.Query(`
		SELECT id, name, active, biz_line, project_scopes
		FROM quark_orgs
		WHERE kind = 'SUPPLIER'
		ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer orgRows.Close()

	stats := make([]quarkOrgDigestStat, 0)
	var totalSubmitted, totalApproved, totalExported int64
	for orgRows.Next() {
		var id, activeInt int64
		var name, orgBiz, scopes string
		if scanErr := orgRows.Scan(&id, &name, &activeInt, &orgBiz, &scopes); scanErr != nil {
			return nil, scanErr
		}
		sub := submittedByOrg[id]
		app := approvedByOrg[id]
		exp := exportedByOrg[id]
		isQuarkOrg := orgBiz == "" || orgBiz == "quark_account" || orgBiz == "quark_supplier" || strings.Contains(scopes, "quark_account")
		if !isQuarkOrg && sub == 0 && app == 0 && exp == 0 {
			continue
		}
		if activeInt != 1 && sub == 0 && app == 0 && exp == 0 {
			continue
		}
		totalSubmitted += sub
		totalApproved += app
		totalExported += exp
		stats = append(stats, quarkOrgDigestStat{
			ID:        id,
			Name:      name,
			Submitted: sub,
			Approved:  app,
			Exported:  exp,
		})
	}
	if err := orgRows.Err(); err != nil {
		return nil, err
	}

	header := fmt.Sprintf("【夸克提报日报】%s %s\n\n总计\n新提报 %d　终审通过 %d　最终提报 %d\n\n机构\n", day, windowLabel, totalSubmitted, totalApproved, totalExported)
	continued := fmt.Sprintf("【夸克提报日报】%s %s（续）\n", day, windowLabel)
	lines := make([]string, 0, len(stats))
	if len(stats) == 0 {
		lines = append(lines, "暂无供应商机构")
	}
	for _, st := range stats {
		cleanName := strings.ReplaceAll(strings.ReplaceAll(st.Name, "\n", " "), "\r", " ")
		lines = append(lines, fmt.Sprintf("%s　新提报 %d　终审通过 %d　最终提报 %d", cleanName, st.Submitted, st.Approved, st.Exported))
	}
	return chunkDailyLines(header, continued, lines, dailyReportMaxChunkBytes), nil
}

func (s *Store) buildMeituanDailyChunks(day, windowLabel string, startMs, endMs int64) ([]string, error) {
	var totalBooks, publishedBooks, totalChapters, newChapters, pullTotal, pullOK int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM books`).Scan(&totalBooks)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM books WHERE published_to_meituan = 1`).Scan(&publishedBooks)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM chapters`).Scan(&totalChapters)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM chapters WHERE update_time >= ? AND update_time < ?`, startMs, endMs).Scan(&newChapters)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM pull_logs WHERE direction = 'inbound' AND channel = '美团-小说业务' AND created_at >= ? AND created_at < ?`, startMs, endMs).Scan(&pullTotal)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM pull_logs WHERE direction = 'inbound' AND channel = '美团-小说业务' AND status_code >= 200 AND status_code < 300 AND created_at >= ? AND created_at < ?`, startMs, endMs).Scan(&pullOK)

	msg := fmt.Sprintf(
		"【美团小说供稿日报】%s %s\n\n书库总览\n累计书库 %d 本　已开放美团拉取 %d 本　累计章节 %d 章\n\n当日动态\n今日新增/更新章节 %d 章\n今日美团接口拉取 %d 次（成功 %d 次）",
		day, windowLabel, totalBooks, publishedBooks, totalChapters, newChapters, pullTotal, pullOK,
	)
	return []string{msg}, nil
}

func (s *Store) buildJDDailyChunks(bizType, bizLabel, unit, day, windowLabel string, startMs, endMs int64) ([]string, error) {
	var todayCreated, todayApproved, todayRejected, pendingCount, publishedCount int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE biz_type = ? AND created_at >= ? AND created_at < ?`, bizType, startMs, endMs).Scan(&todayCreated)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE biz_type = ? AND audit_status = 'approved' AND audited_at >= ? AND audited_at < ?`, bizType, startMs, endMs).Scan(&todayApproved)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE biz_type = ? AND audit_status = 'rejected' AND audited_at >= ? AND audited_at < ?`, bizType, startMs, endMs).Scan(&todayRejected)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE biz_type = ? AND audit_status = 'pending'`, bizType).Scan(&pendingCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE biz_type = ? AND published_online = 1`, bizType).Scan(&publishedCount)

	msg := fmt.Sprintf(
		"【%s日报】%s %s\n\n当日流转\n新提报 %d %s　质检通过 %d %s　质检驳回 %d %s\n\n库存概况\n当前待审积压 %d %s　累计已上线 %d %s",
		bizLabel, day, windowLabel, todayCreated, unit, todayApproved, unit, todayRejected, unit, pendingCount, unit, publishedCount, unit,
	)
	return []string{msg}, nil
}
