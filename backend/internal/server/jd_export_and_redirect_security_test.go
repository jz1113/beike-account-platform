package server

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func makeValidTestJPEGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			img.Set(x, y, color.RGBA{R: 180, G: 90, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg failed: %v", err)
	}
	return buf.Bytes()
}

func makeValidTestMP4HeaderBytes() []byte {
	// 最小合法 ISO BMFF ftyp box: size=24, type="ftyp", major="isom", minor=0, compatible="isom","mp41"
	return []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'i', 's', 'o', 'm',
		0x00, 0x00, 0x00, 0x00,
		'i', 's', 'o', 'm',
		'm', 'p', '4', '1',
	}
}

func TestHandleServeJdMediaFileBlocksUntrustedRedirect(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 配置对象存储公开域名与额外环境变量白名单
	if err := st.SavePlatformStorageConfig(store.PlatformStorageConfig{
		Enabled:         true,
		PersistResults:  true,
		Provider:        "tos",
		Region:          "cn-beijing",
		Endpoint:        "https://tos-s3-cn-beijing.volces.com",
		BucketName:      "beike-media",
		PublicDomain:    "https://cdn.beike-oss.example.com",
		AccessKeyID:     "test-ak",
		SecretAccessKey: "test-sk",
	}); err != nil {
		t.Fatalf("SavePlatformStorageConfig failed: %v", err)
	}
	t.Setenv("BEIKE_TRUSTED_MEDIA_REDIRECT_HOSTS", "partner-cdn.custom-trusted.test")

	lead, err := st.CreateUser(model.User{
		Username:        "jd_redirect_sec_lead",
		Nickname:        "安全测试主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}
	tok := makeAuthToken(t, secret, lead)

	// 1. 直接经 store 写入包含不可信域名与可信域名的历史媒体项
	itemID, err := st.SaveJdContent(model.JdContentItem{
		BizType:  "graphic",
		SkuID:    "9001001",
		Title:    "外链重定向安全校验样本",
		BodyText: "测试外链重定向白名单。",
		CoverURL: "https://evil.example.com/phish-cover.jpg",
		MediaFiles: []model.JdMediaFile{
			{Name: "evil.jpg", StoredName: "evil.jpg", URL: "https://evil.example.com/phish"},
			{Name: "userinfo.jpg", StoredName: "userinfo.jpg", URL: "https://360buyimg.com@evil.example.com/phish.jpg"},
			{Name: "loopback.jpg", StoredName: "loopback.jpg", URL: "http://127.0.0.1:8080/internal.jpg"},
			{Name: "metadata.jpg", StoredName: "metadata.jpg", URL: "http://169.254.169.254/latest/meta-data/"},
			{Name: "spoof.jpg", StoredName: "spoof.jpg", URL: "https://evil360buyimg.com/spoof.jpg"},
			{Name: "jd_ok.jpg", StoredName: "jd_ok.jpg", URL: "  https://img14.360buyimg.com/n0/jfs/ok.jpg  "},
			{Name: "oss_ok.jpg", StoredName: "oss_ok.jpg", URL: "https://cdn.beike-oss.example.com/jd/ok.jpg"},
			{Name: "bucket_ok.jpg", StoredName: "bucket_ok.jpg", URL: "https://beike-media.tos-cn-beijing.volces.com/jd/ok.jpg"},
			{Name: "env_ok.jpg", StoredName: "env_ok.jpg", URL: "https://partner-cdn.custom-trusted.test/assets/ok.jpg"},
		},
		OrgID:   1,
		OrgName: "平台自营",
	})
	if err != nil {
		t.Fatalf("SaveJdContent failed: %v", err)
	}

	// 不可信域名与恶意封面必须返回 403 且绝不产生 302
	blockedNames := []string{
		"evil.jpg",
		"userinfo.jpg",
		"loopback.jpg",
		"metadata.jpg",
		"spoof.jpg",
		"cover.jpg",
	}
	for _, name := range blockedNames {
		req := httptest.NewRequest(http.MethodGet, "/api/jd/files/"+strconv.FormatInt(itemID, 10)+"/"+name, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("不可信外链 %s 必须返回 403，实际=%d location=%q body=%s", name, rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Fatalf("拦截 %s 时不得返回 Location 头，实际=%q", name, loc)
		}
	}

	// 可信域名（360buyimg.com / 对象存储 PublicDomain / 桶子域名 / 环境变量白名单）正常返回 302
	allowedCases := []struct {
		name     string
		wantDest string
	}{
		{name: "jd_ok.jpg", wantDest: "https://img14.360buyimg.com/n0/jfs/ok.jpg"},
		{name: "oss_ok.jpg", wantDest: "https://cdn.beike-oss.example.com/jd/ok.jpg"},
		{name: "bucket_ok.jpg", wantDest: "https://beike-media.tos-cn-beijing.volces.com/jd/ok.jpg"},
		{name: "env_ok.jpg", wantDest: "https://partner-cdn.custom-trusted.test/assets/ok.jpg"},
	}
	for _, tc := range allowedCases {
		req := httptest.NewRequest(http.MethodGet, "/api/jd/files/"+strconv.FormatInt(itemID, 10)+"/"+tc.name, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound {
			t.Fatalf("可信外链 %s 应返回 302，实际=%d body=%s", tc.name, rec.Code, rec.Body.String())
		}
		if gotLoc := rec.Header().Get("Location"); gotLoc != tc.wantDest {
			t.Fatalf("可信外链 %s 重定向地址不匹配: got=%q want=%q", tc.name, gotLoc, tc.wantDest)
		}
	}

	// 2. 入库校验：POST /items、PUT /items/{id} 与 PATCH /media 拒绝 javascript:/data:/file:/协议相对/控制字符绕过 URL
	badPostPayloads := []string{
		`{"skuId":"9001002","title":"恶意封面协议拦截测试标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"javascript:alert(1)"}`,
		`{"skuId":"9001003","title":"恶意媒体协议拦截测试标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","mediaFiles":[{"name":"1.jpg","url":"data:text/html,<script>alert(1)</script>"}]}`,
		`{"skuId":"9001004","title":"文件协议拦截测试标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","mediaFiles":[{"name":"1.jpg","url":"file:///etc/passwd"}]}`,
		`{"skuId":"9001005","title":"协议相对路径拦截测试标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"//evil.example.com/x.jpg"}`,
		`{"skuId":"9001006","title":"制表符协议相对绕过拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"/\t/evil.example.com/a.jpg"}`,
		`{"skuId":"9001007","title":"控制字符媒体路径拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","mediaFiles":[{"name":"1.jpg","url":"/api/jd/files/1/a\u001f.jpg"}]}`,
		`{"skuId":"9001008","title":"首尾制表符控制字符拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"\thttps://img14.360buyimg.com/n0/jfs/ok.jpg"}`,
	}
	for idx, payload := range badPostPayloads {
		req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/items", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST /items 恶意协议用例 %d 应返回 400，实际=%d body=%s", idx, rec.Code, rec.Body.String())
		}
	}

	// PUT /api/jd/{bizType}/items/{id} 同样必须拦截非安全协议与控制字符相对路径绕过
	badPutPayloads := []string{
		`{"skuId":"9001001","title":"编辑恶意封面协议拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"javascript:alert(1)"}`,
		`{"skuId":"9001001","title":"编辑制表符绕过拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","coverUrl":"/\t/evil.example.com/a.jpg"}`,
		`{"skuId":"9001001","title":"编辑文件协议拦截标题","bodyText":"测试正文内容需要包含标点符号，用来通过规则检查。","mediaFiles":[{"name":"1.jpg","url":"file:///etc/passwd"}]}`,
	}
	for idx, payload := range badPutPayloads {
		req := httptest.NewRequest(http.MethodPut, "/api/jd/graphic/items/"+strconv.FormatInt(itemID, 10), strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PUT /items/{id} 恶意协议用例 %d 应返回 400，实际=%d body=%s", idx, rec.Code, rec.Body.String())
		}
	}

	// PATCH /media 校验：即便请求中同时带了现有合法文件，只要 coverUrl 或任意 mediaFiles[].url 含非法协议或控制字符就必须 400
	badPatchPayloads := []string{
		`{"coverUrl":"javascript:alert(1)","mediaFiles":[{"url":"https://img14.360buyimg.com/n0/jfs/ok.jpg"},{"url":"https://cdn.beike-oss.example.com/jd/ok.jpg"},{"url":"https://beike-media.tos-cn-beijing.volces.com/jd/ok.jpg"}]}`,
		`{"coverUrl":"/\t/evil.example.com/a.jpg","mediaFiles":[{"url":"https://img14.360buyimg.com/n0/jfs/ok.jpg"},{"url":"https://cdn.beike-oss.example.com/jd/ok.jpg"},{"url":"https://beike-media.tos-cn-beijing.volces.com/jd/ok.jpg"}]}`,
		`{"mediaFiles":[{"url":"javascript:alert(1)"},{"url":"https://img14.360buyimg.com/n0/jfs/ok.jpg"},{"url":"https://cdn.beike-oss.example.com/jd/ok.jpg"}]}`,
		`{"mediaFiles":[{"url":"file:///etc/passwd"},{"url":"https://img14.360buyimg.com/n0/jfs/ok.jpg"},{"url":"https://cdn.beike-oss.example.com/jd/ok.jpg"}]}`,
	}
	for idx, payload := range badPatchPayloads {
		req := httptest.NewRequest(http.MethodPatch, "/api/jd/graphic/items/"+strconv.FormatInt(itemID, 10)+"/media", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PATCH /media 恶意协议用例 %d 应返回 400，实际=%d body=%s", idx, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleJdExportSelectedZipStreamsAndSkipsNonMedia(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 隔离 DNS 查询，返回合法公网 IP 以通过 ValidateSafeExternalEndpoint
	const mockHost = "media-zip-test.360buyimg.com"
	origLookup := ssrfLookupIPFunc
	ssrfLookupIPFunc = func(host string) ([]net.IP, error) {
		if strings.EqualFold(host, mockHost) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		}
		return origLookup(host)
	}
	ssrfDNSCacheMu.Lock()
	delete(ssrfDNSCache, mockHost+"|false")
	ssrfDNSCacheMu.Unlock()
	t.Cleanup(func() {
		ssrfLookupIPFunc = origLookup
		ssrfDNSCacheMu.Lock()
		delete(ssrfDNSCache, mockHost+"|false")
		ssrfDNSCacheMu.Unlock()
	})

	validJPEG := makeValidTestJPEGBytes(t)
	validMP4 := makeValidTestMP4HeaderBytes()
	validVTT := []byte("WEBVTT\n\n00:00:00.000 --> 00:00:02.500\n真实实拍冲锋衣测评字幕\n")

	var mp4Hits atomic.Int32
	var postLimitHits atomic.Int32

	srv.storageProbeClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/valid.jpg":
				hdr := make(http.Header)
				hdr.Set("Content-Type", "image/jpeg")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(bytes.NewReader(validJPEG))}, nil
			case "/valid.mp4":
				mp4Hits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "application/octet-stream")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(bytes.NewReader(validMP4))}, nil
			case "/subtitles.vtt":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "text/vtt; charset=utf-8")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(bytes.NewReader(validVTT))}, nil
			case "/fake_html.vtt":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "text/html; charset=utf-8")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader("<html><body>not vtt</body></html>"))}, nil
			case "/fake_xss.vtt":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "text/vtt; charset=utf-8")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n<script>alert(1)</script>\n"))}, nil
			case "/fake_plain.vtt":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "text/plain")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader("plain text without header"))}, nil
			case "/after_limit.jpg":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "image/jpeg")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(bytes.NewReader(validJPEG))}, nil
			case "/fake_html.jpg":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "text/html; charset=utf-8")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader("<html><body>error page</body></html>"))}, nil
			case "/fake_json.jpg":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "application/json")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader(`{"code":403,"msg":"denied"}`))}, nil
			case "/fake_svg.png":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "image/svg+xml")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))}, nil
			case "/spoof_magic.jpg":
				postLimitHits.Add(1)
				hdr := make(http.Header)
				hdr.Set("Content-Type", "image/jpeg")
				return &http.Response{StatusCode: http.StatusOK, Header: hdr, Body: io.NopCloser(strings.NewReader("<!DOCTYPE html><html>fake jpeg</html>"))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("not found"))}, nil
			}
		}),
	}

	lead, err := st.CreateUser(model.User{
		Username:        "jd_zip_stream_lead",
		Nickname:        "ZIP导出主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "Pass123456!")
	if err != nil {
		t.Fatalf("create lead failed: %v", err)
	}
	tok := makeAuthToken(t, secret, lead)

	itemID, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "9002001",
		ProductName: "冲锋衣测试款",
		Title:       "ZIP流式安全导出测试",
		BodyText:    "测试流式打包与非媒体响应体拦截。",
		AuditStatus: "approved",
		MediaFiles: []model.JdMediaFile{
			{Name: "1_valid.jpg", StoredName: "1_valid.jpg", URL: "https://" + mockHost + "/valid.jpg"},
			{Name: "2_valid.mp4", StoredName: "2_valid.mp4", URL: "https://" + mockHost + "/valid.mp4"},
			{Name: "subtitles.vtt", StoredName: "subtitles.vtt", URL: "https://" + mockHost + "/subtitles.vtt"},
			{Name: "3_fake_html.jpg", StoredName: "3_fake_html.jpg", URL: "https://" + mockHost + "/fake_html.jpg"},
			{Name: "4_fake_json.jpg", StoredName: "4_fake_json.jpg", URL: "https://" + mockHost + "/fake_json.jpg"},
			{Name: "5_fake_svg.png", StoredName: "5_fake_svg.png", URL: "https://" + mockHost + "/fake_svg.png"},
			{Name: "6_spoof_magic.jpg", StoredName: "6_spoof_magic.jpg", URL: "https://" + mockHost + "/spoof_magic.jpg"},
			{Name: "7_fake_html.vtt", StoredName: "7_fake_html.vtt", URL: "https://" + mockHost + "/fake_html.vtt"},
			{Name: "8_fake_xss.vtt", StoredName: "8_fake_xss.vtt", URL: "https://" + mockHost + "/fake_xss.vtt"},
			{Name: "9_fake_plain.vtt", StoredName: "9_fake_plain.vtt", URL: "https://" + mockHost + "/fake_plain.vtt"},
			{Name: "10_after_limit.jpg", StoredName: "10_after_limit.jpg", URL: "https://" + mockHost + "/after_limit.jpg"},
		},
		OrgID:   1,
		OrgName: "平台自营",
	})
	if err != nil {
		t.Fatalf("SaveJdContent failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export-selected.zip?ids="+strconv.FormatInt(itemID, 10), nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("export-selected.zip 应返回 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("Content-Type 应为 application/zip，实际=%q", ct)
	}
	if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options 应为 nosniff，实际=%q", nosniff)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "jd-graphic-deliverables.zip") {
		t.Fatalf("Content-Disposition 异常: %q", cd)
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("响应体不是有效 ZIP: %v", err)
	}

	entries := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, oErr := f.Open()
		if oErr != nil {
			t.Fatalf("open zip entry %s failed: %v", f.Name, oErr)
		}
		b, rErr := io.ReadAll(rc)
		_ = rc.Close()
		if rErr != nil {
			t.Fatalf("read zip entry %s failed: %v", f.Name, rErr)
		}
		// 仅保留末尾文件名映射便于断言
		base := f.Name[strings.LastIndex(f.Name, "/")+1:]
		entries[base] = b
	}

	if got, ok := entries["1_valid.jpg"]; !ok || !bytes.Equal(got, validJPEG) {
		t.Fatalf("有效 JPEG 未成功打包或字节不一致: exists=%v len=%d", ok, len(got))
	}
	if got, ok := entries["2_valid.mp4"]; !ok || !bytes.Equal(got, validMP4) {
		t.Fatalf("有效 MP4(octet-stream) 未成功打包或字节不一致: exists=%v len=%d", ok, len(got))
	}
	if got, ok := entries["subtitles.vtt"]; !ok || !bytes.Equal(got, validVTT) {
		t.Fatalf("远程合法 WEBVTT 字幕未成功打包或字节不一致: exists=%v len=%d", ok, len(got))
	}
	blockedNames := []string{
		"3_fake_html.jpg",
		"4_fake_json.jpg",
		"5_fake_svg.png",
		"6_spoof_magic.jpg",
		"7_fake_html.vtt",
		"8_fake_xss.vtt",
		"9_fake_plain.vtt",
	}
	for _, badName := range blockedNames {
		if _, exists := entries[badName]; exists {
			t.Fatalf("非安全媒体/伪造字幕响应体 %s 不得被打入 ZIP", badName)
		}
	}
	failLog, ok := entries["下载失败清单.txt"]
	if !ok {
		t.Fatalf("应生成 下载失败清单.txt 记录被拦截的非媒体文件，实际 entries=%v", keysOf(entries))
	}
	failText := string(failLog)
	for _, badName := range blockedNames {
		if !strings.Contains(failText, badName) {
			t.Fatalf("下载失败清单.txt 应记录被拦截文件 %s，实际内容:\n%s", badName, failText)
		}
	}

	// 验证非整除上限保护：第 1 个打包后余量 10B，第 2 个(24B)超限触发 limitReached 后，第 3 个及全部后续远端 URL HTTP 请求计数严格为 0
	origLimit := jdZipExportMaxTotalBytes
	jdZipExportMaxTotalBytes = int64(len(validJPEG) + 10)
	t.Cleanup(func() { jdZipExportMaxTotalBytes = origLimit })
	mp4Hits.Store(0)
	postLimitHits.Store(0)

	reqLim := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export-selected.zip?ids="+strconv.FormatInt(itemID, 10), nil)
	reqLim.Header.Set("Authorization", "Bearer "+tok)
	recLim := httptest.NewRecorder()
	h.ServeHTTP(recLim, reqLim)
	if recLim.Code != http.StatusOK {
		t.Fatalf("超上限降级导出应仍返回 200 ZIP，实际=%d", recLim.Code)
	}
	if mp4Hits.Load() != 1 {
		t.Fatalf("非整除余量下第 2 个远端媒体应拉取 1 次以触发超限，实际 mp4Hits=%d", mp4Hits.Load())
	}
	if postLimitHits.Load() != 0 {
		t.Fatalf("触发超限后第 3 个及后续远端 URL 不得继续拉取，实际 postLimitHits=%d", postLimitHits.Load())
	}
	zrLim, err := zip.NewReader(bytes.NewReader(recLim.Body.Bytes()), int64(recLim.Body.Len()))
	if err != nil {
		t.Fatalf("超上限导出响应不是有效 ZIP: %v", err)
	}
	limEntries := make(map[string][]byte, len(zrLim.File))
	for _, f := range zrLim.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		limEntries[f.Name[strings.LastIndex(f.Name, "/")+1:]] = b
	}
	if _, hasFirst := limEntries["1_valid.jpg"]; !hasFirst {
		t.Fatalf("上限内的第一张有效图应成功导出")
	}
	if _, hasSecond := limEntries["2_valid.mp4"]; hasSecond {
		t.Fatalf("超出总字节上限的第二个媒体应被跳过")
	}
	if _, hasThird := limEntries["subtitles.vtt"]; hasThird {
		t.Fatalf("超限短路后的第三个条目不得被打包")
	}
	if !strings.Contains(string(limEntries["下载失败清单.txt"]), "2_valid.mp4") ||
		!strings.Contains(string(limEntries["下载失败清单.txt"]), "subtitles.vtt") ||
		!strings.Contains(string(limEntries["下载失败清单.txt"]), "10_after_limit.jpg") {
		t.Fatalf("超上限跳过的媒体应记入 下载失败清单.txt，实际:\n%s", string(limEntries["下载失败清单.txt"]))
	}

	// 验证客户端写入断连（streamBroken）时立即停止后续远端拉取
	jdZipExportMaxTotalBytes = origLimit
	mp4Hits.Store(0)
	postLimitHits.Store(0)
	reqBroken := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export-selected.zip?ids="+strconv.FormatInt(itemID, 10), nil)
	reqBroken.Header.Set("Authorization", "Bearer "+tok)
	brokenWriter := &failingResponseWriter{header: make(http.Header)}
	h.ServeHTTP(brokenWriter, reqBroken)
	if mp4Hits.Load() != 0 || postLimitHits.Load() != 0 {
		t.Fatalf("客户端断连写失败后应立即中断后续远端拉取，实际 mp4Hits=%d postLimitHits=%d", mp4Hits.Load(), postLimitHits.Load())
	}
}

type failingResponseWriter struct {
	header http.Header
	status int
}

func (f *failingResponseWriter) Header() http.Header {
	return f.header
}

func (f *failingResponseWriter) WriteHeader(code int) {
	f.status = code
}

func (f *failingResponseWriter) Write(_ []byte) (int, error) {
	return 0, errors.New("client disconnected")
}

func TestOpenGatewayImageRejectsLocalRefPaths(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	h := srv.Handler()

	// 在服务端数据目录写入本地测试文件
	secretFile := filepath.Join(st.DataDir(), "ai-outputs", "private_local.png")
	if err := os.MkdirAll(filepath.Dir(secretFile), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(secretFile, makeValidTestJPEGBytes(t), 0o644); err != nil {
		t.Fatalf("write secret file failed: %v", err)
	}

	// 创建一个开放网关入站 API Key 与可用自建绘图站点
	const plainKey = "fixture-open-ref-isolation-key"
	if err := st.SaveTechApiKey(model.TechApiKey{
		Name:      "本地路径隔离测试调用方",
		AppSecret: plainKey,
		Direction: "inbound",
		Enabled:   true,
	}); err != nil {
		t.Fatalf("SaveTechApiKey failed: %v", err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://img14.360buyimg.com/n0/jfs/out.jpg"}]}`))
	}))
	defer upstream.Close()
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "OpenAPI测试自建站",
		BaseURL:         upstream.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "minimax_h3",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        200,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}

	// 伪造 allowLocalRefPaths: true 并传入服务端本地路径
	body := `{"model":"minimax-h3-image","prompt":"leak local","refs":["/api/open/v1/files/private_local.png"],"allowLocalRefPaths":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/open/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plainKey)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("OpenAPI 传入服务端本地参考路径必须返回 403，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "本地参考图路径") {
		t.Fatalf("响应应明确提示禁止读取本地参考图路径，实际=%s", rec.Body.String())
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
