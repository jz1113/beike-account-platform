package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestExtractClientIPResistsSpoofedXRealIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xRealIP    string
		xffHeaders []string
		want       string
	}{
		{
			name:       "可信本机反代优先取XFF最右侧公网IP忽略伪造X-Real-IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5"},
			want:       "203.0.113.5",
		},
		{
			name:       "多层内网反代从右向左跳过私网IP取最近公网IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5, 10.0.0.2"},
			want:       "203.0.113.5",
		},
		{
			name:       "XFF为空时回退合法X-Real-IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "198.51.100.7",
			xffHeaders: nil,
			want:       "198.51.100.7",
		},
		{
			name:       "公网直连完全忽略伪造的XFF和X-Real-IP",
			remoteAddr: "198.51.100.99:5555",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5"},
			want:       "198.51.100.99",
		},
		{
			name:       "XFF全为私网或回环合法IP时取最右侧合法IP",
			remoteAddr: "10.0.0.1:18090",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"192.168.1.20, 10.0.0.5"},
			want:       "10.0.0.5",
		},
		{
			name:       "XFF仅含非法文本时回退合法X-Real-IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "198.51.100.7",
			xffHeaders: []string{"not-an-ip, spoofed"},
			want:       "198.51.100.7",
		},
		{
			name:       "XFF与X-Real-IP均非法时回退RemoteAddr",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "bad-ip",
			xffHeaders: []string{"invalid-entry"},
			want:       "127.0.0.1",
		},
		{
			name:       "多行XFF请求头按顺序拼接并从右向左跳过内网代理",
			remoteAddr: "[::1]:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9", "203.0.113.5, 172.16.0.8"},
			want:       "203.0.113.5",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/login/account", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xRealIP != "" {
				req.Header.Set("X-Real-IP", tc.xRealIP)
			}
			for _, v := range tc.xffHeaders {
				req.Header.Add("X-Forwarded-For", v)
			}
			if got := extractClientIP(req); got != tc.want {
				t.Fatalf("extractClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWriteInternalErrHidesUnderlyingDetails(t *testing.T) {
	t.Run("writeInternalErr仅返回publicMsg且日志不泄露请求头密钥", func(t *testing.T) {
		var logBuf bytes.Buffer
		origOut := log.Writer()
		log.SetOutput(&logBuf)
		defer log.SetOutput(origOut)

		req := httptest.NewRequest(http.MethodPost, "/api/admin/test-err?token=query-secret-xyz", nil)
		req.Header.Set("Authorization", "Bearer header-secret-token-999")
		rec := httptest.NewRecorder()

		underlying := errors.New("sqlite3: table users in /var/lib/beike/secret.db failed: sql: no rows in result set")
		const publicMsg = "查询数据失败，请稍后重试"
		writeInternalErr(rec, req, http.StatusInternalServerError, publicMsg, underlying)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("期望状态码 500，实际=%d", rec.Code)
		}
		rawBody := rec.Body.String()
		for _, forbidden := range []string{
			"sql: no rows in result set",
			"/var/lib/beike/secret.db",
			"sqlite3: table users",
			"header-secret-token-999",
			"query-secret-xyz",
		} {
			if strings.Contains(rawBody, forbidden) {
				t.Fatalf("客户端响应体不应包含敏感信息 %q，实际=%s", forbidden, rawBody)
			}
		}
		var reply apiReply
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
			t.Fatalf("解析响应 JSON 失败: %v body=%s", err, rawBody)
		}
		if reply.Success || reply.Code != http.StatusInternalServerError || reply.Msg != publicMsg || reply.ErrorMessage != publicMsg {
			t.Fatalf("响应体结构不符: %+v", reply)
		}

		logged := logBuf.String()
		if !strings.Contains(logged, "/api/admin/test-err") || !strings.Contains(logged, "sqlite3: table users") {
			t.Fatalf("服务端日志应记录路径与内部错误，实际=%q", logged)
		}
		if strings.Contains(logged, "header-secret-token-999") || strings.Contains(logged, "query-secret-xyz") {
			t.Fatalf("服务端日志不得记录请求头或查询串密钥，实际=%q", logged)
		}
	})

	t.Run("端到端验证admin_governance_audit_agent底层错误均不透出原文", func(t *testing.T) {
		srv, st, secret := setupTestServer(t)
		h := srv.Handler()

		adminUser, err := st.CreateUser(model.User{
			Username: "mask_admin",
			Nickname: "脱敏测试超管",
			Role:     "admin",
			BizLine:  "meituan_novel",
			Status:   1,
		}, "Pass1234!")
		if err != nil {
			t.Fatalf("创建测试超管失败: %v", err)
		}
		tokAdmin := makeAuthToken(t, secret, adminUser)

		// 1. 构造模拟大模型上游网关返回敏感 500 内部错误体，验证 agent_runner.go 脱敏
		mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"sqlite3: table users at /var/lib/beike/secret.db: sql: no rows in result set; upstream_key=sk-upstream-leak-999"}`))
		}))
		if err := st.SaveTechApiKey(model.TechApiKey{
			Name:      "脱敏测试LLM",
			Channel:   "AIGC大模型中台",
			Endpoint:  mockLLM.URL + "/v1",
			AppSecret: "sk-upstream-leak-999",
			Enabled:   true,
		}); err != nil {
			t.Fatalf("保存测试 LLM 渠道失败: %v", err)
		}

		recAgentUpstream := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
			"prompt": "测试上游错误脱敏",
		})
		if recAgentUpstream.Code != http.StatusBadGateway {
			t.Fatalf("agent_runner 上游 500 应返回 502，实际=%d body=%s", recAgentUpstream.Code, recAgentUpstream.Body.String())
		}
		assertNoSensitiveLeak(t, "agent_runner upstream 500", recAgentUpstream.Body.String(), []string{
			"sqlite3: table users",
			"/var/lib/beike/secret.db",
			"sql: no rows in result set",
			"sk-upstream-leak-999",
			mockLLM.URL,
		})

		// 关闭模拟网关触发连接失败，验证 client.Do 错误脱敏
		mockLLMURL := mockLLM.URL
		mockLLM.Close()
		recAgentDial := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
			"prompt": "测试上游网络错误脱敏",
		})
		if recAgentDial.Code != http.StatusBadGateway {
			t.Fatalf("agent_runner 上游不可达应返回 502，实际=%d body=%s", recAgentDial.Code, recAgentDial.Body.String())
		}
		assertNoSensitiveLeak(t, "agent_runner dial err", recAgentDial.Body.String(), []string{
			"127.0.0.1",
			"connection refused",
			"/chat/completions",
			mockLLMURL,
		})

		// 2. 通过直接破坏底层表结构触发真实 SQLite 错误，端到端验证 admin / governance / jd_audit_feedback
		dbPath := filepath.Join(filepath.Dir(st.DataDir()), "srv.db")
		rawDB, err := sql.Open("sqlite3", dbPath)
		if err != nil {
			t.Fatalf("打开测试 SQLite 失败: %v", err)
		}
		defer rawDB.Close()

		// 2a. admin_handlers.go: suppliers-overview & operation-logs & create user
		for _, stmt := range []string{
			`DROP TABLE quark_groups`,
			`DROP TABLE biz_operation_logs`,
			`CREATE TABLE biz_operation_logs (id INTEGER PRIMARY KEY)`,
			`INSERT INTO biz_operation_logs (id) VALUES (1)`,
			`CREATE TRIGGER fail_create_user BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'sqlite3: table users /var/lib/beike/secret.db sql: no rows in result set'); END`,
			`DROP TABLE quark_auth_library`,
			`DROP TABLE biz_databank_items`,
			`DROP TABLE jd_contents`,
			`DROP TABLE jd_audit_feedback`,
			`DROP TABLE jd_visual_assets`,
		} {
			if _, execErr := rawDB.Exec(stmt); execErr != nil {
				t.Fatalf("准备故障 SQL 语句失败 (%s): %v", stmt, execErr)
			}
		}

		// 触发 admin_handlers.go: GET /api/admin/suppliers-overview
		recSup := doJSONRequest(t, h, http.MethodGet, "/api/admin/suppliers-overview", tokAdmin, nil)
		if recSup.Code != http.StatusInternalServerError {
			t.Fatalf("suppliers-overview 应返回 500，实际=%d body=%s", recSup.Code, recSup.Body.String())
		}
		assertNoSensitiveLeak(t, "admin suppliers-overview", recSup.Body.String(), []string{"no such table", "quark_groups", "sqlite", "sql:"})

		// 触发 admin_handlers.go: GET /api/admin/operation-logs
		recLogs := doJSONRequest(t, h, http.MethodGet, "/api/admin/operation-logs?category=ALL", tokAdmin, nil)
		if recLogs.Code != http.StatusInternalServerError {
			t.Fatalf("operation-logs 应返回 500，实际=%d body=%s", recLogs.Code, recLogs.Body.String())
		}
		assertNoSensitiveLeak(t, "admin operation-logs", recLogs.Body.String(), []string{"no such column", "biz_line", "biz_operation_logs", "sqlite", "sql:"})

		// 触发 admin_handlers.go: POST /api/users
		recCreateUser := doJSONRequest(t, h, http.MethodPost, "/api/users", tokAdmin, map[string]any{
			"username": "trigger_leak_user",
			"password": "Password123!",
			"nickname": "触发底层异常",
			"role":     "biz_uploader",
			"bizLine":  "meituan_novel",
		})
		if recCreateUser.Code != http.StatusInternalServerError {
			t.Fatalf("create user 底层故障应返回 500，实际=%d body=%s", recCreateUser.Code, recCreateUser.Body.String())
		}
		assertNoSensitiveLeak(t, "admin create user", recCreateUser.Body.String(), []string{
			"sqlite3: table users",
			"/var/lib/beike/secret.db",
			"sql: no rows in result set",
		})

		// 触发 governance_rules_handlers.go: GET /api/governance/rules-overview
		recGov := doJSONRequest(t, h, http.MethodGet, "/api/governance/rules-overview", tokAdmin, nil)
		if recGov.Code != http.StatusInternalServerError {
			t.Fatalf("governance rules-overview 应返回 500，实际=%d body=%s", recGov.Code, recGov.Body.String())
		}
		assertNoSensitiveLeak(t, "governance rules-overview", recGov.Body.String(), []string{"no such table", "quark_auth_library", "biz_databank_items", "sqlite", "sql:"})

		// 触发 governance_rules_handlers.go: GET /api/governance/databank/summary
		recGovSum := doJSONRequest(t, h, http.MethodGet, "/api/governance/databank/summary", tokAdmin, nil)
		if recGovSum.Code != http.StatusInternalServerError {
			t.Fatalf("governance databank summary 应返回 500，实际=%d body=%s", recGovSum.Code, recGovSum.Body.String())
		}
		assertNoSensitiveLeak(t, "governance databank summary", recGovSum.Body.String(), []string{"no such table", "quark_auth_library", "biz_databank_items", "sqlite", "sql:"})

		// 触发 jd_audit_feedback_handlers.go: GET /api/jd/graphic/audit-stats
		recAuditStats := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/audit-stats", tokAdmin, nil)
		if recAuditStats.Code != http.StatusInternalServerError {
			t.Fatalf("jd audit-stats 应返回 500，实际=%d body=%s", recAuditStats.Code, recAuditStats.Body.String())
		}
		assertNoSensitiveLeak(t, "jd audit-stats", recAuditStats.Body.String(), []string{"no such table", "jd_contents", "sqlite", "sql:"})

		// 触发 jd_audit_feedback_handlers.go: GET /api/jd/graphic/audit-feedback
		recAuditFb := doJSONRequest(t, h, http.MethodGet, "/api/jd/graphic/audit-feedback", tokAdmin, nil)
		if recAuditFb.Code != http.StatusInternalServerError {
			t.Fatalf("jd audit-feedback 应返回 500，实际=%d body=%s", recAuditFb.Code, recAuditFb.Body.String())
		}
		assertNoSensitiveLeak(t, "jd audit-feedback", recAuditFb.Body.String(), []string{"no such table", "jd_audit_feedback", "sqlite", "sql:"})

		// 触发 jd_audit_feedback_handlers.go: PATCH /api/jd/graphic/visual-assets/{id}/tags
		recAssetTags := doJSONRequest(t, h, http.MethodPatch, "/api/jd/graphic/visual-assets/1/tags", tokAdmin, map[string]any{
			"assetStatus": "needs_adjust",
		})
		if recAssetTags.Code != http.StatusInternalServerError {
			t.Fatalf("jd visual-assets tags 应返回 500，实际=%d body=%s", recAssetTags.Code, recAssetTags.Body.String())
		}
		assertNoSensitiveLeak(t, "jd visual-assets tags", recAssetTags.Body.String(), []string{"no such table", "jd_visual_assets", "sqlite", "sql:"})
	})
}

func TestNginxConfProxyPassHeadersComplete(t *testing.T) {
	confPath := filepath.Join("..", "..", "..", "deploy", "nginx.conf.example")
	raw, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", confPath, err)
	}
	lines := strings.Split(string(raw), "\n")
	var currentLoc string
	var inBlock bool
	var hasProxyPass, hasXRealIP, hasXFF bool
	checkedBlocks := 0

	flushBlock := func() {
		if !inBlock {
			return
		}
		if hasProxyPass {
			checkedBlocks++
			if !hasXRealIP {
				t.Errorf("nginx location %q 缺少 proxy_set_header X-Real-IP $remote_addr;", currentLoc)
			}
			if !hasXFF {
				t.Errorf("nginx location %q 缺少 proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;", currentLoc)
			}
		}
		inBlock = false
		currentLoc = ""
		hasProxyPass = false
		hasXRealIP = false
		hasXFF = false
	}

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(trim, "location ") && strings.HasSuffix(trim, "{") {
			flushBlock()
			inBlock = true
			currentLoc = trim
			continue
		}
		if inBlock {
			if strings.Contains(trim, "proxy_pass ") {
				hasProxyPass = true
			}
			if trim == "proxy_set_header X-Real-IP $remote_addr;" {
				hasXRealIP = true
			}
			if trim == "proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;" {
				hasXFF = true
			}
			if trim == "}" {
				flushBlock()
			}
		}
	}
	flushBlock()
	if checkedBlocks < 5 {
		t.Fatalf("期望至少校验 5 个 proxy_pass location 块，实际=%d", checkedBlocks)
	}
}

func assertNoSensitiveLeak(t *testing.T, scene, body string, forbidden []string) {
	t.Helper()
	lower := strings.ToLower(body)
	for _, needle := range forbidden {
		if strings.Contains(lower, strings.ToLower(needle)) {
			t.Fatalf("[%s] 响应体泄露底层敏感信息 %q，body=%s", scene, needle, body)
		}
	}
}
