package wecom

import (
	"strings"
	"testing"
	"time"

	"beike/internal/platform"
)

func TestValidateWebhook(t *testing.T) {
	ok := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abcdef12-3456"
	if err := validateWebhook(ok); err != nil {
		t.Fatal(err)
	}
	rejected := []string{
		"",
		"http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abcdef12",
		"https://example.com/cgi-bin/webhook/send?key=abcdef12",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send",
		"https://user:secret@qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abcdef12",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=short",
		"https://qyapi.weixin.qq.com:443/cgi-bin/webhook/send?key=abcdef12",
	}
	for _, raw := range rejected {
		if err := validateWebhook(raw); err == nil {
			t.Fatalf("应拒绝 %s", raw)
		}
	}
}

func TestCountFinalApprovedKeepsLastDecision(t *testing.T) {
	events := []reviewEvent{
		{AccountID: 1, OrgID: 10, Decision: "APPROVED"},
		{AccountID: 1, OrgID: 10, Decision: "REJECTED"},
		{AccountID: 2, OrgID: 10, Decision: "REJECTED"},
		{AccountID: 2, OrgID: 10, Decision: "APPROVED"},
		{AccountID: 3, OrgID: 11, Decision: "APPROVED"},
	}
	got := countFinalApproved(events)
	if got[10] != 1 || got[11] != 1 || len(got) != 2 {
		t.Fatalf("最后一次终审计数错误: %+v", got)
	}
}

func TestFormatMessagesTotalsAndSplit(t *testing.T) {
	item := report{Day: "2026-10-11", Orgs: []orgStat{
		{Name: "荭芯", Submitted: 40, Approved: 31, Exported: 28},
		{Name: "别家", Submitted: 0, Approved: 2, Exported: 0},
	}}
	messages := formatMessages(item)
	if len(messages) != 1 {
		t.Fatalf("两条机构应合成一条，得到 %d", len(messages))
	}
	body := messages[0]
	for _, part := range []string{"【夸克提报日报】2026-10-11", "新提报 40", "终审通过 33", "最终提报 28", "荭芯　新提报 40　终审通过 31　最终提报 28", "别家　新提报 0　终审通过 2　最终提报 0"} {
		if !strings.Contains(body, part) {
			t.Fatalf("正文缺少 %s\n%s", part, body)
		}
	}

	long := report{Day: "2026-10-11"}
	for i := 0; i < 80; i++ {
		long.Orgs = append(long.Orgs, orgStat{Name: "机构名称机构名称机构名称机构名称", Submitted: int64(i), Approved: 1, Exported: 2})
	}
	parts := formatMessages(long)
	if len(parts) < 2 {
		t.Fatal("超长日报应拆成多条")
	}
	if !strings.Contains(parts[0], "总计") || !strings.Contains(parts[1], "（续）") {
		t.Fatalf("拆分后缺少总计或续页: %s | %s", parts[0], parts[1])
	}
	joined := strings.Join(parts, "\n")
	if strings.Count(joined, "机构名称机构名称机构名称机构名称") != 80 {
		t.Fatalf("机构行丢失: %d", strings.Count(joined, "机构名称机构名称机构名称机构名称"))
	}
	for _, part := range parts {
		if len(part) > maxMessageBytes {
			t.Fatalf("单条超过 %d 字节: %d", maxMessageBytes, len(part))
		}
	}
}

func TestScheduleUsesBeijingNine(t *testing.T) {
	before := time.Date(2026, 10, 12, 8, 59, 0, 0, platform.Beijing)
	day, ready, wait := schedule(before)
	if day != "2026-10-11" || ready || wait != time.Minute {
		t.Fatalf("09:00 前不应发送: %s %v %s", day, ready, wait)
	}
	atNine := time.Date(2026, 10, 12, 9, 0, 0, 0, platform.Beijing)
	day, ready, wait = schedule(atNine)
	if day != "2026-10-11" || !ready || wait != 24*time.Hour {
		t.Fatalf("09:00 应发送昨天: %s %v %s", day, ready, wait)
	}
}
