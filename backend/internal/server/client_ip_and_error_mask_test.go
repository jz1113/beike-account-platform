package server

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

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
		{
			name:       "XFF中0.0.0.0未指定地址不被误认公网IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5, 0.0.0.0"},
			want:       "203.0.113.5",
		},
		{
			name:       "XFF中169.254.1.1链路本地地址不被误认公网IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5, 169.254.1.1"},
			want:       "203.0.113.5",
		},
		{
			name:       "XFF中组播地址不被误认公网IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "1.2.3.4",
			xffHeaders: []string{"9.9.9.9, 203.0.113.5, 224.0.0.1"},
			want:       "203.0.113.5",
		},
		{
			name:       "XFF仅含0.0.0.0和链路本地时回退合法X-Real-IP",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "198.51.100.7",
			xffHeaders: []string{"0.0.0.0, 169.254.1.1"},
			want:       "198.51.100.7",
		},
		{
			name:       "XFF与X-Real-IP均为未指定或链路本地时回退RemoteAddr",
			remoteAddr: "127.0.0.1:43210",
			xRealIP:    "169.254.1.1",
			xffHeaders: []string{"0.0.0.0"},
			want:       "127.0.0.1",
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
			_, _ = w.Write([]byte(`{"error":"sqlite3: table users at /var/lib/beike/secret.db: sql: no rows in result set; upstream_key=fixture-upstream-leak-999"}`))
		}))
		if err := st.SaveTechApiKey(model.TechApiKey{
			Name:      "脱敏测试LLM",
			Channel:   "AIGC大模型中台",
			Endpoint:  mockLLM.URL + "/v1",
			AppSecret: "fixture-upstream-leak-999",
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
			"fixture-upstream-leak-999",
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

func TestWriteInternalErrClientOrInternalAndTruncateHelpers(t *testing.T) {
	t.Run("结构化底层错误均降级500脱敏", func(t *testing.T) {
		var logBuf bytes.Buffer
		origOut := log.Writer()
		log.SetOutput(&logBuf)
		defer log.SetOutput(origOut)

		cases := []struct {
			name      string
			err       error
			forbidden []string
		}{
			{
				name:      "PostgreSQL PgError",
				err:       &pgconn.PgError{Code: "42P01", Message: "relation users_internal does not exist"},
				forbidden: []string{"42P01", "users_internal", "does not exist"},
			},
			{
				name:      "os.PathError",
				err:       &os.PathError{Op: "open", Path: "/app/secrets/private.pem", Err: errors.New("custom fs failure")},
				forbidden: []string{"/app/secrets/private.pem", "custom fs failure"},
			},
			{
				name:      "net.OpError",
				err:       &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset by peer internal")},
				forbidden: []string{"reset by peer", "tcp"},
			},
			{
				name:      "url.Error",
				err:       &url.Error{Op: "Post", URL: "http://10.0.0.9:8080/internal", Err: errors.New("upstream broke")},
				forbidden: []string{"10.0.0.9", "/internal", "upstream broke"},
			},
			{
				name:      "driver.ErrBadConn",
				err:       driver.ErrBadConn,
				forbidden: []string{"driver:", "bad connection"},
			},
			{
				name:      "sql.ErrConnDone",
				err:       sql.ErrConnDone,
				forbidden: []string{"sql:", "connection"},
			},
			{
				name:      "sql.ErrTxDone",
				err:       sql.ErrTxDone,
				forbidden: []string{"sql:", "transaction"},
			},
			{
				name:      "context.DeadlineExceeded",
				err:       context.DeadlineExceeded,
				forbidden: []string{"deadline exceeded"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, "/api/test/internal-err", nil)
				rec := httptest.NewRecorder()
				writeClientOrInternalErr(rec, req, http.StatusBadRequest, "操作失败，请稍后重试", tc.err)
				if rec.Code != http.StatusInternalServerError {
					t.Fatalf("期望 %s 降级为 500，实际=%d body=%s", tc.name, rec.Code, rec.Body.String())
				}
				assertNoSensitiveLeak(t, tc.name, rec.Body.String(), tc.forbidden)
				if !strings.Contains(rec.Body.String(), "操作失败，请稍后重试") {
					t.Fatalf("期望返回脱敏提示文案，实际=%s", rec.Body.String())
				}
			})
		}
	})

	t.Run("正常中文业务校验错误保持400且err为nil不panic", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/users", nil)

		recBiz := httptest.NewRecorder()
		writeClientOrInternalErr(recBiz, req, http.StatusBadRequest, "创建账号失败", errors.New("该手机号已被其他账号绑定"))
		if recBiz.Code != http.StatusBadRequest {
			t.Fatalf("正常业务错误应保持 400，实际=%d body=%s", recBiz.Code, recBiz.Body.String())
		}
		if !strings.Contains(recBiz.Body.String(), "该手机号已被其他账号绑定") {
			t.Fatalf("正常业务错误应返回明确中文提示，实际=%s", recBiz.Body.String())
		}

		recNil := httptest.NewRecorder()
		writeClientOrInternalErr(recNil, req, http.StatusBadRequest, "参数异常", nil)
		if recNil.Code != http.StatusBadRequest || !strings.Contains(recNil.Body.String(), "参数异常") {
			t.Fatalf("err==nil 时应安全返回 400 fallback 文案，实际 code=%d body=%s", recNil.Code, recNil.Body.String())
		}
	})

	t.Run("truncateLogBody中文UTF-8安全截断与sanitizeLogBody跨界密钥完整脱敏", func(t *testing.T) {
		zh := strings.Repeat("中文日志内容", 40)
		truncated := truncateLogBody([]byte(zh), 25)
		if !utf8.ValidString(truncated) {
			t.Fatalf("截断后的中文日志必须保持合法 UTF-8，实际=%q", truncated)
		}
		if !strings.HasSuffix(truncated, "...(truncated)") {
			t.Fatalf("期望包含截断后缀，实际=%q", truncated)
		}

		apiKey := "test-cross-boundary-secret-token-abcdef123456"
		// 构造 500 字节前缀使 apiKey 横跨 512 字节截断边界
		raw := []byte(strings.Repeat("A", 500) + apiKey + strings.Repeat("Z", 100))
		sanitized := sanitizeLogBody(raw, 512, apiKey)
		if !utf8.ValidString(sanitized) {
			t.Fatalf("脱敏截断后必须为合法 UTF-8")
		}
		if strings.Contains(sanitized, apiKey) || strings.Contains(sanitized, "test-cross-b") {
			t.Fatalf("跨 512 字节边界的密钥未被完整脱敏，实际=%q", sanitized)
		}
		if !strings.Contains(sanitized, "[REDACTED]") {
			t.Fatalf("期望日志包含 [REDACTED] 占位符，实际=%q", sanitized)
		}
	})
}

func TestAdminUserValidationAndErrorMasking(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "user_val_admin",
		Nickname: "账号校验超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建测试超管失败: %v", err)
	}
	tokAdmin := makeAuthToken(t, secret, adminUser)

	// 1. 正常创建首个账号
	recFirst := doJSONRequest(t, h, http.MethodPost, "/api/users", tokAdmin, map[string]any{
		"username": "dup_biz_user",
		"password": "Password123!",
		"nickname": "首个成员",
		"phone":    "13900139001",
		"role":     "biz_uploader",
		"bizLine":  "meituan_novel",
	})
	if recFirst.Code != http.StatusOK {
		t.Fatalf("首次创建账号应返回 200，实际=%d body=%s", recFirst.Code, recFirst.Body.String())
	}

	// 2. 重名创建应返回 400 及明确中文提示（不得被吞为 500）
	recDupName := doJSONRequest(t, h, http.MethodPost, "/api/users", tokAdmin, map[string]any{
		"username": "DUP_BIZ_USER",
		"password": "Password123!",
		"nickname": "重名成员",
		"role":     "biz_uploader",
		"bizLine":  "meituan_novel",
	})
	if recDupName.Code != http.StatusBadRequest {
		t.Fatalf("重名创建账号应返回 400，实际=%d body=%s", recDupName.Code, recDupName.Body.String())
	}
	if !strings.Contains(recDupName.Body.String(), "该登录账号已存在") {
		t.Fatalf("重名创建账号应返回明确中文提示，实际=%s", recDupName.Body.String())
	}

	// 3. 重复手机号创建应返回 400 及明确中文提示
	recDupPhone := doJSONRequest(t, h, http.MethodPost, "/api/users", tokAdmin, map[string]any{
		"username": "dup_phone_user",
		"password": "Password123!",
		"nickname": "重手机成员",
		"phone":    "13900139001",
		"role":     "biz_uploader",
		"bizLine":  "meituan_novel",
	})
	if recDupPhone.Code != http.StatusBadRequest {
		t.Fatalf("重复手机号创建账号应返回 400，实际=%d body=%s", recDupPhone.Code, recDupPhone.Body.String())
	}
	if !strings.Contains(recDupPhone.Body.String(), "该手机号已被其他账号绑定") {
		t.Fatalf("重复手机号应返回明确中文提示，实际=%s", recDupPhone.Body.String())
	}

	// 4. 更新不存在的用户应返回 404 "用户不存在"
	recMissing := doJSONRequest(t, h, http.MethodPut, "/api/users/999999", tokAdmin, map[string]any{
		"nickname": "不存在的账号",
		"role":     "biz_uploader",
		"bizLine":  "meituan_novel",
		"status":   1,
	})
	if recMissing.Code != http.StatusNotFound || !strings.Contains(recMissing.Body.String(), "用户不存在") {
		t.Fatalf("更新不存在的用户应返回 404 用户不存在，实际=%d body=%s", recMissing.Code, recMissing.Body.String())
	}
}

func TestAgentUpstreamLogRedactsCrossBoundaryAPIKey(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "agent_redact_admin",
		Nickname: "脱敏日志超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建测试超管失败: %v", err)
	}
	tokAdmin := makeAuthToken(t, secret, adminUser)

	const apiKey = "test-agent-cross-boundary-key-9876543210xyz"
	mode := "http500"
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "http500" {
			// prefix 共 10 + 488 = 498 字节，43 字节 apiKey 横跨 512 字节截断边界（498..541）
			payload := strings.Repeat("X", 488) + apiKey + strings.Repeat("Y", 80)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"` + payload + `"}`))
			return
		}
		// prefix 共 15 + 483 = 498 字节，43 字节 apiKey 同样横跨 512 字节截断边界（498..541）
		payload := strings.Repeat("X", 483) + apiKey + strings.Repeat("Y", 80)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not-valid-json-` + payload))
	}))
	defer mockLLM.Close()

	if err := st.SaveTechApiKey(model.TechApiKey{
		Name:      "跨界脱敏测试LLM",
		Channel:   "AIGC大模型中台",
		Endpoint:  mockLLM.URL + "/v1",
		AppSecret: apiKey,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("保存测试 LLM 渠道失败: %v", err)
	}

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	for _, testMode := range []string{"http500", "http200_invalid"} {
		t.Run(testMode, func(t *testing.T) {
			logBuf.Reset()
			mode = testMode
			rec := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tokAdmin, map[string]any{
				"prompt": "测试跨边界脱敏",
			})
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("%s 应返回 502，实际=%d body=%s", testMode, rec.Code, rec.Body.String())
			}
			assertNoSensitiveLeak(t, testMode+" response", rec.Body.String(), []string{
				apiKey,
				"test-agent-cross",
			})
			logged := logBuf.String()
			if strings.Contains(logged, apiKey) || strings.Contains(logged, "test-agent-cross") {
				t.Fatalf("%s 服务端日志泄露了跨边界 apiKey 或其前缀，logged=%q", testMode, logged)
			}
			if !strings.Contains(logged, "[REDACTED]") {
				t.Fatalf("%s 服务端日志应包含 [REDACTED]，logged=%q", testMode, logged)
			}
		})
	}
}

func TestExecRunSkillScriptMasksUnderlyingExecError(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	t.Setenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS", "1")

	if _, err := st.CreateUser(model.User{
		Username: "exec_mask_admin",
		Nickname: "脚本脱敏超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!"); err != nil {
		t.Fatalf("创建测试超管失败: %v", err)
	}

	skillDir := filepath.Join(st.DataDir(), "skills", "exec-mask-skill")
	if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
		t.Fatalf("创建脚本目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "scripts", "run.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatalf("写入脚本失败: %v", err)
	}

	// 构造不可执行的伪 venv python，稳定触发 os/exec 返回带宿主机路径的 permission denied 且 out == ""
	envDir := filepath.Join(t.TempDir(), "secret-venv-root")
	venvBinDir := filepath.Join(envDir, "venv", "bin")
	if err := os.MkdirAll(venvBinDir, 0o755); err != nil {
		t.Fatalf("创建 venv 目录失败: %v", err)
	}
	fakePy := filepath.Join(venvBinDir, "python")
	if err := os.WriteFile(fakePy, []byte("#!/bin/sh\necho nope\n"), 0o644); err != nil {
		t.Fatalf("写入不可执行伪 python 失败: %v", err)
	}

	skID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:    "exec-mask-skill",
		Name:         "脚本错误脱敏测试",
		ScopeType:    "global",
		BuiltinTools: []string{"run_skill_script"},
		StorageDir:   skillDir,
		EnvDir:       envDir,
		Files:        []model.SkillFileEntry{{Path: "scripts/run.py", Size: 12}},
		Enabled:      true,
		UpdatedBy:    "脚本脱敏超管",
	})
	if err != nil {
		t.Fatalf("保存测试 Skill 失败: %v", err)
	}
	sk, err := st.GetCenterSkill(skID)
	if err != nil || sk == nil {
		t.Fatalf("读取测试 Skill 失败: %v", err)
	}

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	// 1. fork/exec 失败时必须返回脱敏文案，绝不透出宿主机二进制路径或 fork/exec 原文
	out, ok := srv.executeSkillScript(context.Background(), *sk, "scripts/run.py", nil)
	if ok {
		t.Fatalf("不可执行解释器应失败，实际 ok=true out=%q", out)
	}
	const wantExecMsg = "脚本执行失败，请稍后重试或联系管理员检查运行环境"
	if out != wantExecMsg {
		t.Fatalf("executeSkillScript 失败文案=%q，want=%q", out, wantExecMsg)
	}
	assertNoSensitiveLeak(t, "executeSkillScript fork/exec", out, []string{
		"fork/exec",
		"permission denied",
		"secret-venv-root",
		fakePy,
	})
	if !strings.Contains(logBuf.String(), "exec-mask-skill") {
		t.Fatalf("服务端日志应记录底层脚本执行错误，logged=%q", logBuf.String())
	}

	// 2. 上下文超时时必须返回明确脱敏超时提示，绝不透出 context deadline exceeded 原文
	logBuf.Reset()
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	timeoutOut, timeoutOK := srv.executeSkillScript(expiredCtx, *sk, "scripts/run.py", nil)
	if timeoutOK {
		t.Fatalf("超时上下文应失败，实际 ok=true out=%q", timeoutOut)
	}
	const wantTimeoutMsg = "脚本执行超时（超过 30 秒）"
	if timeoutOut != wantTimeoutMsg {
		t.Fatalf("超时文案=%q，want=%q", timeoutOut, wantTimeoutMsg)
	}
	assertNoSensitiveLeak(t, "executeSkillScript timeout", timeoutOut, []string{
		"context deadline exceeded",
		"secret-venv-root",
		fakePy,
	})
}
