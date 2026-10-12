// Package wecom 汇总前一日提报数据，并发送到企业微信群机器人。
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
	retryWait       = 5 * time.Minute
	sendHour        = 9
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
	Day  string
	Orgs []orgStat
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
	header := fmt.Sprintf("【夸克提报日报】%s\n\n总计\n新提报 %d　终审通过 %d　最终提报 %d\n\n机构\n", item.Day, submitted, approved, exported)
	continued := fmt.Sprintf("【夸克提报日报】%s（续）\n", item.Day)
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

// schedule 返回应发送的报表日（昨天）、是否已到 09:00，以及距离下一次 09:00 的等待时间。
func schedule(now time.Time) (day string, ready bool, wait time.Duration) {
	beijing := now.In(platform.Beijing)
	year, month, dayOfMonth := beijing.Date()
	today := time.Date(year, month, dayOfMonth, 0, 0, 0, 0, platform.Beijing)
	nine := today.Add(sendHour * time.Hour)
	day = today.AddDate(0, 0, -1).Format(platform.DateLayout)
	if beijing.Before(nine) {
		return day, false, nine.Sub(beijing)
	}
	return day, true, nine.AddDate(0, 0, 1).Sub(beijing)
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

func loadReport(ctx context.Context, day string) (report, error) {
	start, err := time.ParseInLocation(platform.DateLayout, day, platform.Beijing)
	if err != nil {
		return report{}, err
	}
	end := start.AddDate(0, 0, 1)
	item := report{Day: day}
	err = withGlobal(ctx, func(tx pgx.Tx) error {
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

func loadConfig(ctx context.Context) (enabled bool, webhook string, err error) {
	err = platform.DB.QueryRow(ctx, `SELECT wecom_enabled, wecom_webhook_url FROM settings WHERE id=1`).Scan(&enabled, &webhook)
	return enabled, strings.TrimSpace(webhook), err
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

func deliver(ctx context.Context, day, webhook string) error {
	if err := validateWebhook(webhook); err != nil {
		return err
	}
	item, err := loadReport(ctx, day)
	if err != nil {
		return err
	}
	for _, message := range formatMessages(item) {
		if err = postMarkdown(ctx, webhook, message); err != nil {
			return err
		}
	}
	return markSent(ctx, day)
}

// Worker 在每天 09:00（北京时间）后发送前一天日报。已发送的日期不重复发送，更早的缺报不补。
func Worker(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		wait := runOnce(ctx)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func runOnce(ctx context.Context) time.Duration {
	day, ready, untilNine := schedule(time.Now())
	if !ready {
		return untilNine
	}
	enabled, webhook, err := loadConfig(ctx)
	if err != nil {
		log.Printf("wecom digest: 读取配置失败: %v", err)
		return retryWait
	}
	if !enabled || webhook == "" {
		return retryWait
	}
	sent, err := alreadySent(ctx, day)
	if err != nil {
		log.Printf("wecom digest: 读取发送记录失败: %v", err)
		return retryWait
	}
	if sent {
		return untilNine
	}
	if err = deliver(ctx, day, webhook); err != nil {
		log.Printf("wecom digest: 发送 %s 失败: %v", day, err)
		return retryWait
	}
	log.Printf("wecom digest: 已发送 %s", day)
	return untilNine
}
