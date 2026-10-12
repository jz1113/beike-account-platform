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
	item := report{Day: "2026-10-11", Deadline: "18:00", Orgs: []orgStat{
		{Name: "荭芯", Submitted: 40, Approved: 31, Exported: 28},
		{Name: "别家", Submitted: 0, Approved: 2, Exported: 0},
	}}
	messages := formatMessages(item)
	if len(messages) != 1 {
		t.Fatalf("两条机构应合成一条，得到 %d", len(messages))
	}
	body := messages[0]
	for _, part := range []string{"【夸克提报日报】2026-10-11 截至 18:00", "新提报 40", "终审通过 33", "最终提报 28", "荭芯　新提报 40　终审通过 31　最终提报 28", "别家　新提报 0　终审通过 2　最终提报 0"} {
		if !strings.Contains(body, part) {
			t.Fatalf("正文缺少 %s\n%s", part, body)
		}
	}

	long := report{Day: "2026-10-11", Deadline: "18:00"}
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

func TestReportingWindowUsesDeadline(t *testing.T) {
	deadline := 18 * time.Hour
	before := time.Date(2026, 10, 12, 17, 59, 0, 0, platform.Beijing)
	day, start, end, ready := reportingWindow(before, deadline)
	if day != "2026-10-12" || ready || !end.Equal(start.Add(deadline)) {
		t.Fatalf("截止前不应发送: %s %v %s %s", day, ready, start, end)
	}
	atDeadline := time.Date(2026, 10, 12, 18, 0, 0, 0, platform.Beijing)
	day, start, end, ready = reportingWindow(atDeadline, deadline)
	if day != "2026-10-12" || !ready || !end.Equal(start.Add(deadline)) {
		t.Fatalf("到截止时间应发送当天: %s %v %s %s", day, ready, start, end)
	}
}

func TestPreviewStopsAtDeadline(t *testing.T) {
	deadline := 18 * time.Hour
	early := time.Date(2026, 10, 12, 11, 40, 0, 0, platform.Beijing)
	day, start, end := previewWindow(early, deadline)
	if day != "2026-10-12" || !start.Equal(time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)) || !end.Equal(early) {
		t.Fatalf("截止前应截到当前时刻: %s %s %s", day, start, end)
	}
	late := time.Date(2026, 10, 12, 19, 5, 0, 0, platform.Beijing)
	_, start, end = previewWindow(late, deadline)
	if !end.Equal(start.Add(deadline)) {
		t.Fatalf("截止后应停在截止时间: %s %s", start, end)
	}
}

func TestParseDeadline(t *testing.T) {
	got, err := parseDeadline("18:00")
	if err != nil || got != 18*time.Hour {
		t.Fatalf("18:00 解析错误: %s %v", got, err)
	}
	for _, raw := range []string{"", "24:00", "18:60", "9:00"} {
		if _, err := parseDeadline(raw); err == nil {
			t.Fatalf("应拒绝 %s", raw)
		}
	}
}
