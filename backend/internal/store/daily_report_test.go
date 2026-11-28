package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestValidateDailyReportWebhook(t *testing.T) {
	cases := []struct {
		name    string
		channel string
		url     string
		wantCh  string
		wantOK  bool
	}{
		{
			name:    "valid wecom",
			channel: "wecom",
			url:     "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678-abcd-efgh",
			wantCh:  "wecom",
			wantOK:  true,
		},
		{
			name:    "valid feishu auto-detect",
			channel: "wecom",
			url:     "https://open.feishu.cn/open-apis/bot/v2/hook/abcdef123456",
			wantCh:  "feishu",
			wantOK:  true,
		},
		{
			name:    "valid dingtalk auto-detect",
			channel: "wecom",
			url:     "https://oapi.dingtalk.com/robot/send?access_token=dingtok123456",
			wantCh:  "dingtalk",
			wantOK:  true,
		},
		{
			name:    "reject http protocol",
			channel: "wecom",
			url:     "http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=12345678",
			wantOK:  false,
		},
		{
			name:    "reject ssrf loopback",
			channel: "wecom",
			url:     "https://127.0.0.1:8080/cgi-bin/webhook/send?key=12345678",
			wantOK:  false,
		},
		{
			name:    "reject arbitrary host",
			channel: "wecom",
			url:     "https://evil.example.com/cgi-bin/webhook/send?key=12345678",
			wantOK:  false,
		},
		{
			name:    "reject custom port",
			channel: "wecom",
			url:     "https://qyapi.weixin.qq.com:8443/cgi-bin/webhook/send?key=12345678",
			wantOK:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ch, _, err := ValidateDailyReportWebhook(tc.channel, tc.url)
			if tc.wantOK && err != nil {
				t.Fatalf("expected ok, got err=%v", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if tc.wantOK && ch != tc.wantCh {
				t.Fatalf("channel mismatch: got %q want %q", ch, tc.wantCh)
			}
		})
	}
}

func TestQuarkDailyReportExactMetricsAndChunking(t *testing.T) {
	st, err := NewWithConfig(Config{
		DBPath: filepath.Join(t.TempDir(), "daily_report_store_test.db"),
	})
	if err != nil {
		t.Fatalf("init store failed: %v", err)
	}
	defer st.Close()

	if err := st.EnsureDailyReportConfigs(); err != nil {
		t.Fatalf("EnsureDailyReportConfigs failed: %v", err)
	}

	now := time.Date(2026, 11, 28, 17, 30, 0, 0, ShanghaiTZ)
	dayStart := time.Date(2026, 11, 28, 0, 0, 0, 0, ShanghaiTZ)
	yesterday := dayStart.Add(-2 * time.Hour).UnixMilli()
	inWindow := dayStart.Add(10 * time.Hour).UnixMilli()
	afterWindow := dayStart.Add(18*time.Hour + time.Minute).UnixMilli()

	_, err = st.db.Exec(`
		INSERT INTO quark_orgs (id, name, kind, biz_line, project_scopes, active, created_at) VALUES
		(10, '测试机构甲', 'SUPPLIER', 'quark_account', 'quark_account', 1, ?),
		(11, '测试机构乙', 'SUPPLIER', 'quark_account', 'quark_account', 1, ?)`,
		yesterday, yesterday,
	)
	if err != nil {
		t.Fatalf("insert quark_orgs: %v", err)
	}

	_, err = st.db.Exec(`
		INSERT INTO quark_accounts (id, org_id, source_row_id, platform, nickname, account_id, homepage, url_key, status, review_state, created_at) VALUES
		(101, 10, 101, '抖音', 'n1', 'a1', 'https://example.com/1', 'u1', 'READY', 'APPROVED', ?),
		(102, 10, 102, '抖音', 'n2', 'a2', 'https://example.com/2', 'u2', 'READY', 'REJECTED', ?),
		(103, 11, 103, '抖音', 'n3', 'a3', 'https://example.com/3', 'u3', 'READY', 'PENDING', ?),
		(104, 10, 104, '抖音', 'n4', 'a4', 'https://example.com/4', 'u4', 'READY', 'APPROVED', ?)`,
		inWindow, inWindow, yesterday, afterWindow,
	)
	if err != nil {
		t.Fatalf("insert quark_accounts: %v", err)
	}

	// 101 最终 APPROVED；102 先 APPROVED 后 REJECTED（不应算终审通过）；103 昨日账号今日终审通过
	_, err = st.db.Exec(`
		INSERT INTO quark_account_reviews (id, account_id, org_id, actor_id, decision, created_at) VALUES
		(1, 101, 10, 1, 'APPROVED', ?),
		(2, 102, 10, 1, 'APPROVED', ?),
		(3, 102, 10, 1, 'REJECTED', ?),
		(4, 103, 11, 1, 'APPROVED', ?)`,
		inWindow, inWindow, inWindow+1000, inWindow,
	)
	if err != nil {
		t.Fatalf("insert quark_account_reviews: %v", err)
	}

	_, err = st.db.Exec(`
		INSERT INTO quark_exports (id, actor_id, request_key, accepted, created_at) VALUES
		(1, 1, 'k1', 1, ?)`,
		inWindow,
	)
	if err != nil {
		t.Fatalf("insert quark_exports: %v", err)
	}
	_, err = st.db.Exec(`INSERT INTO quark_export_items (export_id, account_id) VALUES (1, 101)`)
	if err != nil {
		t.Fatalf("insert quark_export_items: %v", err)
	}

	preview, err := st.BuildDailyReport("quark_account", now, "18:00", false)
	if err != nil {
		t.Fatalf("BuildDailyReport failed: %v", err)
	}
	if !strings.Contains(preview.Content, "新提报 2　终审通过 2　最终提报 1") {
		t.Fatalf("unexpected quark totals in content:\n%s", preview.Content)
	}
	if !strings.Contains(preview.Content, "测试机构甲　新提报 2　终审通过 1　最终提报 1") {
		t.Fatalf("unexpected org甲 line in content:\n%s", preview.Content)
	}
	if !strings.Contains(preview.Content, "测试机构乙　新提报 0　终审通过 1　最终提报 0") {
		t.Fatalf("unexpected org乙 line in content:\n%s", preview.Content)
	}

	// 验证超长消息自动分片逻辑（<= 3800 字节每段且含续页标题）
	longLines := make([]string, 0, 120)
	for i := 0; i < 120; i++ {
		longLines = append(longLines, fmt.Sprintf("合作机构%03d_超长名称占位　新提报 10　终审通过 8　最终提报 5", i))
	}
	chunks := chunkDailyLines("【夸克提报日报】2026-11-28 截至 18:00\n\n机构\n", "【夸克提报日报】2026-11-28 截至 18:00（续）\n", longLines, 800)
	if len(chunks) < 2 {
		t.Fatalf("expected multi chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 800 {
			t.Fatalf("chunk %d exceeded maxBytes: %d", i, len(c))
		}
		if i > 0 && !strings.Contains(c, "（续）") {
			t.Fatalf("chunk %d missing continuation header", i)
		}
	}

	// 验证美团/京东业务日报均可正常生成且保存配置时启用校验生效
	if _, err := st.BuildDailyReport("meituan_novel", now, "18:00", true); err != nil {
		t.Fatalf("meituan daily report failed: %v", err)
	}
	if _, err := st.BuildDailyReport("jd_graphic", now, "18:00", true); err != nil {
		t.Fatalf("jd_graphic daily report failed: %v", err)
	}
	if _, err := st.BuildDailyReport("jd_video", now, "18:00", true); err != nil {
		t.Fatalf("jd_video daily report failed: %v", err)
	}
	if _, err := st.SaveDailyReportConfig(model.DailyReportConfig{
		BizLine:     "quark_account",
		Enabled:     true,
		ChannelType: "wecom",
		WebhookURL:  "",
		Deadline:    "18:00",
	}, "测试管理员"); err == nil {
		t.Fatalf("expected error when enabling daily report without webhook URL")
	}
}
