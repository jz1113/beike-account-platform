// Package wecom 按每日截止时间汇总当天提报数据，并发送到企业微信群机器人。
package wecom

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"beike/internal/platform"
)

const (
	maxMessageBytes = 3800
	pollWait        = time.Minute
	defaultDeadline = "18:00"
)

type reviewEvent struct {
	AccountID int64
	OrgID     int64
	Decision  string
}

type orgStat struct {
	ID        int64
	Name      string
	Submitted int64
	Approved  int64
	Exported  int64
}

type report struct {
	Day      string
	Deadline string
	Orgs     []orgStat
}

func (r report) totals() (submitted, approved, exported int64) {
	for _, org := range r.Orgs {
		submitted += org.Submitted
		approved += org.Approved
		exported += org.Exported
	}
	return submitted, approved, exported
}

// countFinalApproved 按账号保留最后一条终审。调用方必须按 id 升序传入。
func countFinalApproved(events []reviewEvent) map[int64]int64 {
	last := make(map[int64]reviewEvent, len(events))
	for _, event := range events {
		last[event.AccountID] = event
	}
	counts := map[int64]int64{}
	for _, event := range last {
		if event.Decision == "APPROVED" {
			counts[event.OrgID]++
		}
	}
	return counts
}

func validateWebhook(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Hostname(), "qyapi.weixin.qq.com") || parsed.EscapedPath() != "/cgi-bin/webhook/send" || parsed.User != nil || parsed.Fragment != "" || parsed.Port() != "" {
		return platform.Invalid("请填写企业微信群机器人 Webhook")
	}
	query := parsed.Query()
	key := query.Get("key")
	if len(query) != 1 || len(key) < 8 || len(key) > 128 || strings.ContainsAny(key, " \t\r\n") {
		return platform.Invalid("Webhook 缺少有效 key")
	}
	return nil
}

func formatMessages(item report) []string {
	submitted, approved, exported := item.totals()
	header := fmt.Sprintf("【夸克提报日报】%s 截至 %s\n\n总计\n新提报 %d　终审通过 %d　最终提报 %d\n\n机构\n", item.Day, item.Deadline, submitted, approved, exported)
	continued := fmt.Sprintf("【夸克提报日报】%s 截至 %s（续）\n", item.Day, item.Deadline)
	lines := make([]string, 0, len(item.Orgs))
	if len(item.Orgs) == 0 {
		lines = append(lines, "暂无供应商机构")
	}
	for _, org := range item.Orgs {
		name := strings.ReplaceAll(strings.ReplaceAll(org.Name, "\n", " "), "\r", " ")
		lines = append(lines, fmt.Sprintf("%s　新提报 %d　终审通过 %d　最终提报 %d", name, org.Submitted, org.Approved, org.Exported))
	}
	chunks := []string{header}
	for _, line := range lines {
		last := len(chunks) - 1
		candidate := chunks[last] + line + "\n"
		if len(candidate) <= maxMessageBytes {
			chunks[last] = candidate
			continue
		}
		chunks = append(chunks, continued+line+"\n")
	}
	for i, chunk := range chunks {
		chunks[i] = strings.TrimRight(chunk, "\n")
	}
	return chunks
}

func parseDeadline(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) != 5 || raw[2] != ':' {
		return 0, platform.Invalid("截止时间格式应为 HH:MM")
	}
	parsed, err := time.Parse("15:04", raw)
	if err != nil {
		return 0, platform.Invalid("截止时间格式应为 HH:MM")
	}
	return time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute, nil
}

func formatClock(offset time.Duration) string {
	return time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC).Add(offset).Format("15:04")
}

// reportingWindow 返回当天 0 点到截止时间的窗口。ready 表示北京时间已经到达截止时间。
func reportingWindow(now time.Time, deadline time.Duration) (day string, start, end time.Time, ready bool) {
	beijing := now.In(platform.Beijing)
	year, month, dayOfMonth := beijing.Date()
	start = time.Date(year, month, dayOfMonth, 0, 0, 0, 0, platform.Beijing)
	end = start.Add(deadline)
	day = start.Format(platform.DateLayout)
	ready = !beijing.Before(end)
	return day, start, end, ready
}

// previewWindow 是立即推送的窗口：截止前截到当前时刻，截止后截到截止时间。
func previewWindow(now time.Time, deadline time.Duration) (day string, start, end time.Time) {
	day, start, deadlineEnd, ready := reportingWindow(now, deadline)
	if ready {
		return day, start, deadlineEnd
	}
	return day, start, now.In(platform.Beijing)
}

func withGlobal(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := platform.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT set_config('app.org','0',true),set_config('app.global','true',true)`); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func loadReport(ctx context.Context, start, end time.Time, day, deadline string) (report, error) {
	item := report{Day: day, Deadline: deadline}
	err := withGlobal(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT account_id, org_id, decision FROM account_reviews WHERE created_at >= $1 AND created_at < $2 ORDER BY account_id, id`, start, end)
		if err != nil {
			return err
		}
		var events []reviewEvent
		for rows.Next() {
			var event reviewEvent
			if err = rows.Scan(&event.AccountID, &event.OrgID, &event.Decision); err != nil {
				rows.Close()
				return err
			}
			events = append(events, event)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		approved := countFinalApproved(events)
		ids := make([]int64, 0, len(approved))
		for id := range approved {
			ids = append(ids, id)
		}
		orgRows, err := tx.Query(ctx, `WITH submitted AS (
  SELECT org_id, count(*)::bigint AS n FROM accounts WHERE created_at >= $1 AND created_at < $2 GROUP BY org_id
), exported AS (
  SELECT a.org_id, count(*)::bigint AS n FROM export_items ei JOIN exports e ON e.id = ei.export_id JOIN accounts a ON a.id = ei.account_id WHERE e.created_at >= $1 AND e.created_at < $2 GROUP BY a.org_id
)
SELECT o.id, o.name, COALESCE(submitted.n, 0), COALESCE(exported.n, 0)
FROM organizations o
LEFT JOIN submitted ON submitted.org_id = o.id
LEFT JOIN exported ON exported.org_id = o.id
WHERE o.kind = 'SUPPLIER' AND (o.active OR COALESCE(submitted.n, 0) > 0 OR COALESCE(exported.n, 0) > 0 OR o.id = ANY($3::bigint[]))
ORDER BY o.id`, start, end, ids)
		if err != nil {
			return err
		}
		defer orgRows.Close()
		for orgRows.Next() {
			var org orgStat
			if err = orgRows.Scan(&org.ID, &org.Name, &org.Submitted, &org.Exported); err != nil {
				return err
			}
			org.Approved = approved[org.ID]
			item.Orgs = append(item.Orgs, org)
		}
		return orgRows.Err()
	})
	return item, err
}

func loadConfig(ctx context.Context) (enabled bool, webhook, deadline string, err error) {
	err = platform.DB.QueryRow(ctx, `SELECT wecom_enabled, wecom_webhook_url, to_char(wecom_deadline, 'HH24:MI') FROM settings WHERE id=1`).Scan(&enabled, &webhook, &deadline)
	if err != nil {
		return false, "", "", err
	}
	if deadline == "" {
		deadline = defaultDeadline
	}
	return enabled, strings.TrimSpace(webhook), deadline, nil
}

func alreadySent(ctx context.Context, day string) (bool, error) {
	var sent bool
	err := platform.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM wecom_digest_sends WHERE report_date=$1::date)`, day).Scan(&sent)
	return sent, err
}

func markSent(ctx context.Context, day string) error {
	_, err := platform.DB.Exec(ctx, `INSERT INTO wecom_digest_sends(report_date, sent_at) VALUES($1::date, now()) ON CONFLICT (report_date) DO UPDATE SET sent_at=now()`, day)
	return err
}

func postMarkdown(ctx context.Context, webhook, content string) error {
	payload, err := json.Marshal(map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]string{"content": content},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return fmt.Errorf("企业微信响应无法解析")
	}
	if resp.StatusCode != http.StatusOK || out.ErrCode != 0 {
		return fmt.Errorf("企业微信返回 %d %s", out.ErrCode, out.ErrMsg)
	}
	return nil
}

func deliver(ctx context.Context, start, end time.Time, day, deadline, webhook string, record bool) error {
	if err := validateWebhook(webhook); err != nil {
		return err
	}
	item, err := loadReport(ctx, start, end, day, deadline)
	if err != nil {
		return err
	}
	for _, message := range formatMessages(item) {
		if err = postMarkdown(ctx, webhook, message); err != nil {
			return err
		}
	}
	if !record {
		return nil
	}
	return markSent(ctx, day)
}

// Worker 在每天截止时间后发送当天 0 点至截止时间的日报。已发送的日期不重复发送，更早的缺报不补。
func Worker(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		runOnce(ctx)
		timer := time.NewTimer(pollWait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func runOnce(ctx context.Context) {
	enabled, webhook, deadlineText, err := loadConfig(ctx)
	if err != nil {
		log.Printf("wecom digest: 读取配置失败: %v", err)
		return
	}
	deadline, err := parseDeadline(deadlineText)
	if err != nil {
		log.Printf("wecom digest: 截止时间无效: %v", err)
		return
	}
	day, start, end, ready := reportingWindow(time.Now(), deadline)
	if !ready || !enabled || webhook == "" {
		return
	}
	sent, err := alreadySent(ctx, day)
	if err != nil {
		log.Printf("wecom digest: 读取发送记录失败: %v", err)
		return
	}
	if sent {
		return
	}
	if err = deliver(ctx, start, end, day, formatClock(deadline), webhook, true); err != nil {
		log.Printf("wecom digest: 发送 %s 失败: %v", day, err)
		return
	}
	log.Printf("wecom digest: 已发送 %s 截至 %s", day, formatClock(deadline))
}
