package server

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestSecurityGuardRateLimitsAndSSRF(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "sec_admin",
		Nickname: "安全管理员",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	tokAdmin := makeAuthToken(t, secret, adminUser)

	// 1. 畸形 NULL 字节请求直接被拦截
	reqNull := httptest.NewRequest(http.MethodGet, "/api/health?q=abc%00def", nil)
	reqNull.URL.RawQuery = "q=abc\x00def"
	recNull := httptest.NewRecorder()
	h.ServeHTTP(recNull, reqNull)
	if recNull.Code != http.StatusBadRequest {
		t.Fatalf("期望畸形空字节参数返回 400，实际=%d", recNull.Code)
	}

	// 2. 高频 DELETE 触发防毁库熔断 (25次放行，第26次拦截返回 429 并记录安全日志)
	for i := 0; i < 25; i++ {
		rec := doJSONRequest(t, h, http.MethodDelete, fmt.Sprintf("/api/tech/keys/%d", 9000+i), tokAdmin, nil)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("第 %d 次删除不应被误限流", i+1)
		}
	}
	recBlocked := doJSONRequest(t, h, http.MethodDelete, "/api/tech/keys/9999", tokAdmin, nil)
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("第 26 次高频删除应触发 429 防毁库熔断，实际=%d body=%s", recBlocked.Code, recBlocked.Body.String())
	}

	// 3. 登录暴力破解锁定 + 内存上限淘汰
	lim := newLoginLimiter()
	for i := 0; i < 6; i++ {
		lim.recordFailure("sec_admin", "203.0.113.10")
	}
	if ok, _ := lim.check("SEC_ADMIN", "203.0.113.10"); ok {
		t.Fatalf("同一账号+IP连续失败6次应锁定")
	}
	for i := 0; i < 10500; i++ {
		lim.recordFailure(fmt.Sprintf("brute_%d", i), fmt.Sprintf("198.51.100.%d", i%250))
	}
	lim.mu.Lock()
	entryCount := len(lim.entries)
	lim.mu.Unlock()
	if entryCount > 10000 {
		t.Fatalf("loginLimiter 内存条目超过上限 10000: got=%d", entryCount)
	}

	// 4. 生产模式 SSRF 拦截内网、回环与云元数据地址
	unsafeURLs := []string{
		"http://127.0.0.1:55434",
		"https://127.0.0.1/v1",
		"https://localhost:8080",
		"https://169.254.169.254/latest/meta-data",
		"https://100.100.100.200/latest/meta-data",
		"https://192.168.1.10/v1",
		"https://10.0.0.1/v1",
		"file:///etc/passwd",
		"https://user:pass@api.openai.com/v1",
	}
	for _, u := range unsafeURLs {
		if err := ValidateSafeExternalEndpoint(u, false); err == nil {
			t.Fatalf("生产 SSRF 校验未能拦截危险地址: %s", u)
		}
	}
	if err := ValidateSafeExternalEndpoint("https://1.1.1.1/v1", false); err != nil {
		t.Fatalf("合法公网 HTTPS 地址被误杀: %v", err)
	}

	// 5. 美团网关错签错误日志按 IP 节流（防止洪泛写爆 pull_logs）
	for i := 0; i < 10; i++ {
		if !srv.guard.AllowPullErrorLog("198.51.100.88") {
			t.Fatalf("前10次错误日志应允许记录")
		}
	}
	if srv.guard.AllowPullErrorLog("198.51.100.88") {
		t.Fatalf("超过10次同IP错签错误日志应节流丢弃")
	}
}

func TestAccountAndAssetUniquenessHardening(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. 登录账号大小写与首尾空格唯一、手机号/邮箱全局唯一
	_, err := st.CreateUser(model.User{
		Username: "SecUserA",
		Nickname: "安全测试A",
		Phone:    "13800138001",
		Email:    "SecA@example.com",
		Role:     "biz_uploader",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建首个用户失败: %v", err)
	}

	if _, err := st.CreateUser(model.User{
		Username: " secusera ",
		Nickname: "重复大小写",
		Role:     "biz_uploader",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!"); err == nil {
		t.Fatalf("相同登录账号大小写变体应被唯一索引拦截")
	}
	if _, err := st.CreateUser(model.User{
		Username: "SecUserB",
		Nickname: "重复手机",
		Phone:    " 13800138001 ",
		Role:     "biz_uploader",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!"); err == nil {
		t.Fatalf("重复手机号绑定应被唯一索引拦截")
	}
	if _, err := st.CreateUser(model.User{
		Username: "SecUserC",
		Nickname: "重复邮箱",
		Email:    "seca@example.com",
		Role:     "biz_uploader",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!"); err == nil {
		t.Fatalf("重复邮箱大小写变体应被唯一索引拦截")
	}

	// 验证大小写不敏感登录查询
	if gotU, gErr := st.GetUserByUsername("  secusera "); gErr != nil || gotU == nil || gotU.Username != "SecUserA" {
		t.Fatalf("大小写不敏感登录查询失败: u=%+v err=%v", gotU, gErr)
	}

	// 2. 美团书籍（书名+作者）大小写不敏感唯一性校验 + 原 bookId 正常编辑更新
	if err := st.SaveBook(model.Book{
		BookID:     "bk_uniq_001",
		BookName:   "星际奇航",
		AuthorName: "AuthorZero",
		Cate1Name:  "男频",
		Cate2Name:  "科幻",
	}); err != nil {
		t.Fatalf("创建首本书籍失败: %v", err)
	}
	if err := st.SaveBook(model.Book{
		BookID:     "bk_uniq_002",
		BookName:   " 星际奇航 ",
		AuthorName: "authorzero",
		Cate1Name:  "男频",
		Cate2Name:  "科幻",
	}); err == nil || !strings.Contains(err.Error(), "同名同作者") {
		t.Fatalf("不同 bookId 同名同作者应被拦截，实际 err=%v", err)
	}
	// 原 bookId 更新应正常放行
	if err := st.SaveBook(model.Book{
		BookID:     "bk_uniq_001",
		BookName:   "星际奇航",
		AuthorName: "AuthorZero",
		Cate1Name:  "男频",
		Cate2Name:  "星际科幻",
	}); err != nil {
		t.Fatalf("同一 bookId 正常更新失败: %v", err)
	}

	// 3. 夸克单条提报入口重复提交同一主页必被去重拦截（HTTP 端到端校验）
	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "唯一性机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建测试机构失败: %v", err)
	}
	supLead, err := st.CreateUser(model.User{
		Username: "uniq_sup_lead", Nickname: "主理人", Role: "biz_lead",
		BizLine: "quark_supplier", OrgID: orgID, Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建供应商主理人失败: %v", err)
	}
	tokSup := makeAuthToken(t, secret, supLead)
	payload := map[string]any{
		"nickname":  "唯一测试达人",
		"accountId": "dy_uniq_888",
		"homepage":  "https://www.douyin.com/user/MS4wLjABAAAA_uniq_888",
		"followers": "50000",
		"works":     "80",
		"category":  "科普",
	}
	r1 := doJSONRequest(t, h, http.MethodPost, "/api/quark/imports/single", tokSup, payload)
	if r1.Code != http.StatusOK {
		t.Fatalf("首次提报夸克达人应成功，实际=%d body=%s", r1.Code, r1.Body.String())
	}
	r2 := doJSONRequest(t, h, http.MethodPost, "/api/quark/imports/single", tokSup, payload)
	if r2.Code != http.StatusBadRequest {
		t.Fatalf("重复提报相同主页应返回 400 拦截，实际=%d body=%s", r2.Code, r2.Body.String())
	}
}

func TestValidateSafeExternalEndpointDNSFailureRejected(t *testing.T) {
	origLookup := ssrfLookupIPFunc
	defer func() {
		ssrfLookupIPFunc = origLookup
	}()

	const host = "dns-fail-ssrf.example.com"
	ssrfDNSCacheMu.Lock()
	delete(ssrfDNSCache, host+"|false")
	ssrfDNSCacheMu.Unlock()
	defer func() {
		ssrfDNSCacheMu.Lock()
		delete(ssrfDNSCache, host+"|false")
		ssrfDNSCacheMu.Unlock()
	}()

	// 1. DNS 查询报错时，生产模式必须拦截（Fail-Closed）且不得写入正缓存
	ssrfLookupIPFunc = func(string) ([]net.IP, error) {
		return nil, errors.New("dns lookup timeout")
	}
	if err := ValidateSafeExternalEndpoint("https://"+host+"/img.png", false); err == nil {
		t.Fatalf("生产模式 DNS 解析失败时必须阻断请求")
	}

	// 2. 空解析结果同样必须拦截
	ssrfLookupIPFunc = func(string) ([]net.IP, error) {
		return nil, nil
	}
	if err := ValidateSafeExternalEndpoint("https://"+host+"/img.png", false); err == nil {
		t.Fatalf("生产模式 DNS 返回空记录时必须阻断请求")
	}

	// 3. 解析恢复为合法公网 IP 后应能正常通过（证明前两次失败未写入错误缓存）
	ssrfLookupIPFunc = func(string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("111.13.100.1")}, nil
	}
	if err := ValidateSafeExternalEndpoint("https://"+host+"/img.png", false); err != nil {
		t.Fatalf("DNS 恢复合法公网 IP 后应放行，实际=%v", err)
	}
}
