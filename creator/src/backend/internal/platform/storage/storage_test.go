package storage

import (
	"beike.local/cloud/src/backend/internal/config"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
)

func TestResolveObjectConfig(t *testing.T) {
	// 七牛云区域域名与抗脏端点覆盖
	qiniuCfg := ResolveObjectConfig(config.Config{}, map[string]any{
		"provider":        "qiniu",
		"bucketName":      "test-bucket",
		"accessKeyId":     "ak123",
		"secretAccessKey": "sk123",
		"zone":            "z2",
		"endpoint":        "https://oss-cn-beijing.aliyuncs.com",
		"publicDomain":    "th1b3suy7.hn-bkt.clouddn.com",
		"apiPrefix":       "seedance/",
		"materialsPrefix": "canvas-materials/",
	})
	if qiniuCfg == nil {
		t.Fatal("expected qiniuCfg not to be nil")
	}
	if qiniuCfg.Endpoint != "https://s3.cn-south-1.qiniucs.com" {
		t.Fatalf("expected standard z2 endpoint, got %s", qiniuCfg.Endpoint)
	}

	urlStr := PermanentObjectURL(*qiniuCfg, "canvas-materials/images/202610/test.png")
	if !strings.HasPrefix(urlStr, "https://th1b3suy7.hn-bkt.clouddn.com/canvas-materials/images/202610/test.png") {
		t.Fatalf("unexpected permanent URL: %s", urlStr)
	}

	// 已移除 Cloudinary，历史配置不再启用
	cloudCfg := ResolveObjectConfig(config.Config{}, map[string]any{
		"provider":        "cloudinary",
		"cloudName":       "my-cloud",
		"accessKeyId":     "key1",
		"secretAccessKey": "secret1",
	})
	if cloudCfg != nil {
		t.Fatalf("expected removed cloudinary provider to return nil, got %+v", cloudCfg)
	}
}

func TestObjectKeyWithConfig(t *testing.T) {
	cfg := ObjectConfig{
		ApiPrefix:       "seedance/",
		MaterialsPrefix: "canvas-materials/",
	}

	for _, category := range []string{"assets", "canvas-library", "canvas-storyboards", "canvas-scenes", "scene-assets", "canvas-showcase"} {
		keyMat := ObjectKeyWithConfig(cfg, category, ".png", "photo.png")
		if !strings.HasPrefix(keyMat, "canvas-materials/") {
			t.Fatalf("expected category %q under materialsPrefix, got %s", category, keyMat)
		}
	}

	keyGen := ObjectKeyWithConfig(cfg, "generated/videos", ".mp4", "output.mp4")
	if !strings.HasPrefix(keyGen, "seedance/generated/videos/") {
		t.Fatalf("expected api path, got %s", keyGen)
	}
}

type mockObjectStore struct {
	putCalls int
}

func (m *mockObjectStore) Put(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error {
	m.putCalls++
	return nil
}

func (m *mockObjectStore) Delete(ctx context.Context, config ObjectConfig, key string) error {
	return nil
}

func TestProbeObjectStore(t *testing.T) {
	mock := &mockObjectStore{}
	Objects = mock
	defer func() { Objects = defaultObjectStore{} }()

	cfg := ObjectConfig{
		Provider:        "oss",
		BucketName:      "test-bucket",
		Endpoint:        "https://oss-cn-beijing.aliyuncs.com",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		ApiPrefix:       "seedance/",
	}

	urlStr, err := ProbeObjectStoreWithAccessCheck(t.Context(), cfg, nil)
	if err != nil {
		t.Fatalf("unexpected probe error: %v", err)
	}
	if mock.putCalls != 1 {
		t.Fatalf("expected 1 put call, got %d", mock.putCalls)
	}
	if !strings.Contains(urlStr, "seedance/health_check_") {
		t.Fatalf("expected health check url to include api prefix, got %s", urlStr)
	}
}

func TestS3ClientBlocksLoopbackAndPrivateEndpoints(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cfg := ObjectConfig{
		Provider:        "minio",
		BucketName:      "ssrf-probe",
		Endpoint:        server.URL,
		AccessKeyID:     "minioadmin",
		SecretAccessKey: "minioadmin",
		PublicDomain:    "https://cdn.example.com",
	}
	err := defaultObjectStore{}.Put(context.Background(), cfg, "probe.txt", "text/plain", []byte("ok"))
	if err == nil {
		t.Fatal("expected loopback S3/MinIO endpoint to be blocked by SafeClient")
	}
	if hits != 0 {
		t.Fatalf("expected 0 requests to reach loopback server, got %d", hits)
	}

	ossCfg := ObjectConfig{
		Provider:        "oss",
		BucketName:      "ssrf-probe",
		Endpoint:        server.URL,
		Region:          "cn-beijing",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	}
	if err := (defaultObjectStore{}).Put(context.Background(), ossCfg, "probe.txt", "text/plain", []byte("ok")); err == nil {
		t.Fatal("expected loopback OSS endpoint to be blocked by SafeClient")
	}
	if hits != 0 {
		t.Fatalf("expected 0 OSS requests to reach loopback server, got %d", hits)
	}
}

func TestOSSObjectStoreUsesNativeV4ForPutAndDelete(t *testing.T) {
	methods := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods <- r.Method
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "OSS4-HMAC-SHA256 Credential=test-key/") || !strings.Contains(auth, "/cn-beijing/oss/aliyun_v4_request") {
			t.Errorf("request used an incompatible signature: %s", auth)
		}
		if r.URL.Path != "/reference-bucket/上传/reference.mp4" {
			t.Errorf("unexpected object path: %q", r.URL.Path)
		}
		w.Header().Set("x-oss-request-id", "test-request")
		if r.Method == http.MethodPut {
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "video-bytes" || r.Header.Get("Content-Type") != "video/mp4" {
				t.Errorf("video upload changed: body=%q type=%q err=%v", body, r.Header.Get("Content-Type"), err)
			}
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	config := ObjectConfig{
		Provider: "oss", Endpoint: server.URL, Region: "cn-beijing",
		BucketName: "reference-bucket", AccessKeyID: "test-key", SecretAccessKey: "test-secret",
	}
	store := defaultObjectStore{client: server.Client()}
	if err := store.Put(context.Background(), config, "/上传/reference.mp4", "video/mp4", []byte("video-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(context.Background(), config, "/上传/reference.mp4"); err != nil {
		t.Fatal(err)
	}
	if first, second := <-methods, <-methods; first != "PUT" || second != "DELETE" || len(methods) != 0 {
		t.Fatalf("unexpected object operations: %s %s", first, second)
	}
}

func TestOSSClientDerivesSigningRegionFromEndpoint(t *testing.T) {
	for _, endpoint := range []string{"oss-cn-beijing.aliyuncs.com", "https://oss-cn-beijing.aliyuncs.com/", "https://oss-cn-beijing-internal.aliyuncs.com"} {
		t.Run(endpoint, func(t *testing.T) {
			client, err := (defaultObjectStore{}).newOSSClient(ObjectConfig{Endpoint: endpoint, Region: "auto", AccessKeyID: "test-key", SecretAccessKey: "test-secret"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.Presign(context.Background(), &oss.GetObjectRequest{Bucket: oss.Ptr("reference-bucket"), Key: oss.Ptr("video.mp4")})
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := url.Parse(result.URL)
			if err != nil {
				t.Fatal(err)
			}
			query := parsed.Query()
			if !strings.HasPrefix(parsed.Hostname(), "reference-bucket.oss-cn-beijing") || query.Get("x-oss-signature-version") != "OSS4-HMAC-SHA256" || !strings.HasSuffix(query.Get("x-oss-credential"), "/cn-beijing/oss/aliyun_v4_request") {
				t.Fatalf("incorrect OSS host or signing region: host=%q credential=%q", parsed.Host, query.Get("x-oss-credential"))
			}
		})
	}
}

func TestOSSClientRejectsUnknownSigningRegion(t *testing.T) {
	for _, endpoint := range []string{"", "https://oss-accelerate.aliyuncs.com", "https://cdn.example.com"} {
		if _, err := (defaultObjectStore{}).newOSSClient(ObjectConfig{Endpoint: endpoint, Region: "auto"}); err == nil {
			t.Fatalf("accepted an OSS endpoint without a signing region: %q", endpoint)
		}
	}
}

func TestOSSSignatureFailureExplainsMatchingAndChangedRequests(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "matching", true: "changed"}[changed], func(t *testing.T) {
			trace := &ossSigningTrace{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// The signer has completed before the HTTP request reaches this server.
				serverString := trace.stringToSign
				if changed {
					serverString += "changed-by-proxy"
				}
				w.WriteHeader(http.StatusForbidden)
				_ = xml.NewEncoder(w).Encode(struct {
					XMLName      xml.Name `xml:"Error"`
					Code         string   `xml:"Code"`
					StringToSign string   `xml:"StringToSign"`
				}{Code: "SignatureDoesNotMatch", StringToSign: serverString})
			}))
			defer server.Close()
			client, err := (defaultObjectStore{client: server.Client()}).newOSSClient(ObjectConfig{Endpoint: server.URL, Region: "cn-beijing", AccessKeyID: "private-key-id", SecretAccessKey: "private-secret"}, func(options *oss.Options) {
				trace.Signer = options.Signer
				options.Signer = trace
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.PutObject(context.Background(), &oss.PutObjectRequest{Bucket: oss.Ptr("test-bucket"), Key: oss.Ptr("test.txt"), Body: strings.NewReader("private-body")})
			err = trace.explain(err)
			want := "签名原文一致"
			if changed {
				want = "签名原文不一致"
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("missing diagnosis: %v", err)
			}
			for _, secret := range []string{"private-key-id", "private-secret", "private-body", trace.stringToSign} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("diagnosis exposed private signing details")
				}
			}
			var service *oss.ServiceError
			if !errors.As(err, &service) || service.Code != "SignatureDoesNotMatch" {
				t.Fatalf("lost original error: %v", err)
			}
		})
	}
}

func TestOSSSignatureDiagnosisPreservesOtherErrors(t *testing.T) {
	trace := &ossSigningTrace{stringToSign: "local"}
	for _, err := range []error{nil, errors.New("connection failed"), &oss.ServiceError{Code: "AccessDenied"}, &oss.ServiceError{Code: "SignatureDoesNotMatch", Snapshot: []byte("invalid xml")}} {
		if trace.explain(err) != err {
			t.Fatalf("unexpected error replacement: %v", err)
		}
	}
}

func TestQiniuNativeUploadDeleteAndDiagnostics(t *testing.T) {
	var seenUploadKey, seenFileMIME, seenToken, seenDeletePath, seenAuth string
	upStatus := http.StatusOK
	upResp := `{"key":"canvas-materials/sample.mp4","hash":"etag"}`
	upServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			t.Fatalf("unexpected content-type: %q err=%v", r.Header.Get("Content-Type"), err)
		}
		reader := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(part)
			switch part.FormName() {
			case "token":
				seenToken = string(raw)
			case "key":
				seenUploadKey = string(raw)
			case "file":
				seenFileMIME = part.Header.Get("Content-Type")
			}
		}
		w.WriteHeader(upStatus)
		_, _ = w.Write([]byte(upResp))
	}))
	defer upServer.Close()

	rsStatus := http.StatusOK
	rsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenDeletePath = r.URL.Path
		seenAuth = r.Header.Get("Authorization")
		w.WriteHeader(rsStatus)
	}))
	defer rsServer.Close()

	store := defaultObjectStore{client: upServer.Client(), qiniuUpBase: upServer.URL, qiniuRsBase: rsServer.URL}
	cfg := ObjectConfig{
		Provider: "qiniu", BucketName: "my-bucket", Zone: "z2",
		AccessKeyID: "ak-test", SecretAccessKey: "sk-test",
	}

	if err := store.Put(context.Background(), cfg, "/canvas-materials/sample.mp4", "video/mp4", []byte("mp4-data")); err != nil {
		t.Fatalf("qiniu Put failed: %v", err)
	}
	if seenUploadKey != "canvas-materials/sample.mp4" || seenFileMIME != "video/mp4" || !strings.HasPrefix(seenToken, "ak-test:") {
		t.Fatalf("unexpected upload fields key=%q mime=%q token=%q", seenUploadKey, seenFileMIME, seenToken)
	}

	// 验证 ManageToken + EncodedEntryURI 删除请求及 612 幂等处理
	rsStatus = 612
	if err := store.Delete(context.Background(), cfg, "canvas-materials/sample.mp4"); err != nil {
		t.Fatalf("qiniu idempotent delete failed: %v", err)
	}
	expectedPrefix := "/delete/"
	if !strings.HasPrefix(seenDeletePath, expectedPrefix) || !strings.HasPrefix(seenAuth, "Qiniu ak-test:") {
		t.Fatalf("unexpected qiniu delete request path=%q auth=%q", seenDeletePath, seenAuth)
	}

	// 验证区域不匹配诊断与 ProbeError 透传
	upStatus = http.StatusBadRequest
	upResp = `{"error":"incorrect region, please use up-z0.qiniup.com"}`
	err := store.Put(context.Background(), cfg, "a.png", "image/png", []byte("png"))
	var probeErr *ProbeError
	if !errors.As(err, &probeErr) || probeErr.Code != "storage_zone_mismatch" {
		t.Fatalf("expected storage_zone_mismatch ProbeError, got %v", err)
	}
}

func TestVerifyPublicObjectURLDiagnostics(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer server.Close()

	if err := verifyPublicObjectURL(context.Background(), server.Client(), "oss", server.URL); err != nil {
		t.Fatalf("expected 200 to pass: %v", err)
	}

	status = http.StatusForbidden
	err := verifyPublicObjectURL(context.Background(), server.Client(), "oss", server.URL)
	var probeErr *ProbeError
	if !errors.As(err, &probeErr) || probeErr.Code != "storage_public_read_denied" {
		t.Fatalf("expected storage_public_read_denied on 403, got %v", err)
	}

	// 校验 qiniuToken 在合法签名下为 3 段结构
	tok, err := qiniuUploadToken("ak", "sk", "bkt", "k.png", time.Unix(1700000000, 0))
	if err != nil || len(strings.Split(tok, ":")) != 3 {
		t.Fatalf("invalid upload token %q err=%v", tok, err)
	}

	// 验证 TOS 403 专属中文提示
	errTOS := verifyPublicObjectURL(context.Background(), server.Client(), "tos", server.URL)
	if !errors.As(errTOS, &probeErr) || probeErr.Code != "storage_public_read_denied" || !strings.Contains(probeErr.Message, "火山引擎 TOS") {
		t.Fatalf("expected TOS 403 hint, got %v", errTOS)
	}
}

func TestVolcengineTOSEndpointNormalizationAndURL(t *testing.T) {
	cases := []struct {
		rawEndpoint string
		bucket      string
		rawRegion   string
		wantS3      string
		wantPublic  string
		wantRegion  string
	}{
		{"tos-cn-beijing.volces.com", "my-bkt", "auto", "https://tos-s3-cn-beijing.volces.com", "tos-cn-beijing.volces.com", "cn-beijing"},
		{"https://my-bkt.tos-cn-shanghai.volces.com/", "my-bkt", "", "https://tos-s3-cn-shanghai.volces.com", "tos-cn-shanghai.volces.com", "cn-shanghai"},
		{"https://tos-s3-cn-guangzhou.ivolces.com", "my-bkt", "", "https://tos-s3-cn-guangzhou.ivolces.com", "tos-cn-guangzhou.volces.com", "cn-guangzhou"},
		{"", "my-bkt", "cn-beijing", "https://tos-s3-cn-beijing.volces.com", "tos-cn-beijing.volces.com", "cn-beijing"},
	}
	for _, tc := range cases {
		s3Ep, pubHost, reg, err := ResolveTOSEndpoints(tc.rawEndpoint, tc.bucket, tc.rawRegion)
		if err != nil {
			t.Fatalf("ResolveTOSEndpoints(%q) unexpected err: %v", tc.rawEndpoint, err)
		}
		if s3Ep != tc.wantS3 || pubHost != tc.wantPublic || reg != tc.wantRegion {
			t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", s3Ep, pubHost, reg, tc.wantS3, tc.wantPublic, tc.wantRegion)
		}
	}

	cfg := ObjectConfig{
		Provider: "tos", BucketName: "beike-media", Endpoint: "https://tos-cn-beijing.volces.com", Region: "auto",
	}
	gotURL := PermanentObjectURL(cfg, "jd-graphic/posts/1/01.jpg")
	if gotURL != "https://beike-media.tos-cn-beijing.volces.com/jd-graphic/posts/1/01.jpg" {
		t.Fatalf("unexpected TOS permanent URL: %s", gotURL)
	}
	if !AlreadyPermanent(gotURL, "") {
		t.Fatalf("expected TOS URL to be recognized as permanent: %s", gotURL)
	}
}

func TestVolcengineTOSPutDeleteAndPresign(t *testing.T) {
	methods := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods <- r.Method
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=tos-ak/") || !strings.Contains(auth, "/cn-beijing/s3/aws4_request") {
			t.Errorf("unexpected TOS SigV4 header: %s", auth)
		}
		if !strings.HasPrefix(r.URL.Path, "/beike-bkt/") {
			t.Errorf("expected loopback path or virtual host, got path %q", r.URL.Path)
		}
		w.Header().Set("ETag", `"etag-tos"`)
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	cfg := ObjectConfig{
		Provider:        "tos",
		Endpoint:        server.URL,
		Region:          "cn-beijing",
		BucketName:      "beike-bkt",
		AccessKeyID:     "tos-ak",
		SecretAccessKey: "tos-sk",
	}
	store := defaultObjectStore{client: server.Client()}
	if err := store.Put(context.Background(), cfg, "/seedance/demo.png", "image/png", []byte("png-bytes")); err != nil {
		t.Fatalf("TOS Put failed: %v", err)
	}
	if err := store.Delete(context.Background(), cfg, "/seedance/demo.png"); err != nil {
		t.Fatalf("TOS Delete failed: %v", err)
	}
	if m1, m2 := <-methods, <-methods; m1 != http.MethodPut || m2 != http.MethodDelete {
		t.Fatalf("unexpected methods: %s %s", m1, m2)
	}

	presigned, err := ReferenceObjectURL(context.Background(), ObjectConfig{
		Provider:        "tos",
		Endpoint:        "https://tos-cn-beijing.volces.com",
		BucketName:      "beike-bkt",
		AccessKeyID:     "tos-ak",
		SecretAccessKey: "tos-sk",
	}, "refs/test.mp4")
	if err != nil {
		t.Fatalf("ReferenceObjectURL failed: %v", err)
	}
	if !strings.HasPrefix(presigned, "https://beike-bkt.tos-s3-cn-beijing.volces.com/refs/test.mp4") || !strings.Contains(presigned, "X-Amz-Signature=") {
		t.Fatalf("unexpected virtual-hosted presigned URL: %s", presigned)
	}
}

func TestPermanentObjectURLChineseKeyEscaping(t *testing.T) {
	rawKey := "产出图文内容/2026-12-05/秋冬百搭 羊毛大衣穿搭分享/1.jpg"
	cfg := ObjectConfig{
		Provider:   "tos",
		Region:     "cn-beijing",
		Endpoint:   "https://tos-s3-cn-beijing.volces.com",
		BucketName: "jdtw",
	}
	gotURL := PermanentObjectURL(cfg, rawKey)
	if !strings.HasPrefix(gotURL, "https://jdtw.tos-cn-beijing.volces.com/") {
		t.Fatalf("unexpected TOS host: %s", gotURL)
	}
	for i := 0; i < len(gotURL); i++ {
		if gotURL[i] >= 0x80 || gotURL[i] == ' ' {
			t.Fatalf("PermanentObjectURL must return pure ASCII URL without raw space/non-ASCII, got %q", gotURL)
		}
	}
	parsed, err := url.Parse(gotURL)
	if err != nil {
		t.Fatalf("url.Parse failed: %v", err)
	}
	if strings.TrimPrefix(parsed.Path, "/") != rawKey {
		t.Fatalf("decoded path mismatch: want %q, got %q", rawKey, strings.TrimPrefix(parsed.Path, "/"))
	}

	cdnCfg := cfg
	cdnCfg.PublicDomain = "https://cdn.example.com/"
	cdnURL := PermanentObjectURL(cdnCfg, rawKey)
	parsedCDN, err := url.Parse(cdnURL)
	if err != nil {
		t.Fatalf("url.Parse CDN failed: %v", err)
	}
	if strings.TrimPrefix(parsedCDN.Path, "/") != rawKey {
		t.Fatalf("CDN decoded path mismatch: want %q, got %q", rawKey, strings.TrimPrefix(parsedCDN.Path, "/"))
	}
}

type fakeEnterpriseStorageBridge struct {
	config.EnterpriseBridge
	storageCfg map[string]any
}

func (b fakeEnterpriseStorageBridge) ResolveEnterpriseObjectStorage(context.Context) map[string]any {
	return b.storageCfg
}

func TestResolveObjectConfigDoesNotReuseServerOrEnterpriseCredentialsForCustomOverride(t *testing.T) {
	t.Setenv("S3_ACCESS_KEY_ID", "env-ak")
	t.Setenv("S3_SECRET_ACCESS_KEY", "env-sk")
	t.Setenv("S3_BUCKET_NAME", "env-bucket")
	t.Setenv("S3_ENDPOINT", "https://oss-cn-beijing.aliyuncs.com")

	runtime := config.Config{
		Enterprise: fakeEnterpriseStorageBridge{
			storageCfg: map[string]any{
				"enabled":         true,
				"provider":        "tos",
				"endpoint":        "https://tos-cn-beijing.volces.com",
				"bucketName":      "ent-bucket",
				"accessKeyId":     "ent-ak",
				"secretAccessKey": "ent-sk",
			},
		},
	}

	// 未提供 custom 时应正常使用企业默认存储配置。
	defaultCfg := ResolveObjectConfig(runtime, nil)
	if defaultCfg == nil || defaultCfg.AccessKeyID != "ent-ak" || defaultCfg.SecretAccessKey != "ent-sk" || defaultCfg.BucketName != "ent-bucket" {
		t.Fatalf("expected enterprise default storage config when custom is nil, got %+v", defaultCfg)
	}

	// 客户端构造自定义 endpoint/bucketName 但未提供凭证时，严禁复用环境变量或企业密钥。
	override := map[string]any{
		"enabled":    true,
		"provider":   "oss",
		"endpoint":   "https://attacker.example.com",
		"bucketName": "attacker-bucket",
	}
	if resolved := ResolveObjectConfig(runtime, override); resolved != nil {
		t.Fatalf("custom override without credentials must not inherit server/enterprise keys, got %+v", resolved)
	}
	checked, err := ResolveObjectConfigChecked(runtime, override)
	if err != nil {
		t.Fatalf("unexpected error checking valid public endpoint: %v", err)
	}
	if checked == nil || checked.AccessKeyID != "" || checked.SecretAccessKey != "" {
		t.Fatalf("expected empty credentials on custom override, got ak=%q sk=%q", checked.AccessKeyID, checked.SecretAccessKey)
	}
}
