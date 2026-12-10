package generate

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/storage"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
)

type referenceObjectStore struct {
	key, contentType string
	body             []byte
	err              error
}

func (s *referenceObjectStore) Put(_ context.Context, _ storage.ObjectConfig, key, contentType string, body []byte) error {
	s.key, s.contentType, s.body = key, contentType, body
	return s.err
}

func (*referenceObjectStore) Delete(context.Context, storage.ObjectConfig, string) error { return nil }

var (
	sampleMP4Bytes = []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x00, 0x00, 0x02, 0x00, 'i', 's', 'o', 'm', 'm', 'p', '4', '1'}
	samplePNGBytes = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
)

func uploadOSSReference(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="reference.mp4"`)
	header.Set("Content-Type", "video/mp4")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(sampleMP4Bytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("x-storage-config", `{"provider":"oss","bucketName":"reference-bucket","endpoint":"oss-cn-beijing.aliyuncs.com","accessKeyId":"test-key","secretAccessKey":"test-secret","apiPrefix":"\u4e0a\u4f20/"}`)
	response := httptest.NewRecorder()
	UploadRef(config.Config{}).ServeHTTP(response, request)
	return response
}

func TestUploadRefOSSReturnsVideoURL(t *testing.T) {
	store := &referenceObjectStore{}
	original := storage.Objects
	storage.Objects = store
	t.Cleanup(func() { storage.Objects = original })
	response := uploadOSSReference(t)
	var result struct {
		Success   bool   `json:"success"`
		URL       string `json:"url"`
		MediaType string `json:"mediaType"`
		Filename  string `json:"filename"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || !result.Success || result.MediaType != "video" || result.Filename != "reference.mp4" {
		t.Fatalf("OSS reference upload failed: status=%d body=%s", response.Code, response.Body.String())
	}
	parsed, err := url.Parse(result.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(store.key, "上传/refs/") || parsed.Host != "reference-bucket.oss-cn-beijing.aliyuncs.com" || parsed.Path != "/"+store.key {
		t.Fatalf("reference URL or configured prefix lost: key=%q url=%q", store.key, result.URL)
	}
	if parsed.Query().Get("x-oss-signature") == "" || parsed.Query().Get("x-oss-expires") != "86400" {
		t.Fatal("OSS reference must include temporary read access for private buckets")
	}
	if store.contentType != "video/mp4" || !bytes.Equal(store.body, sampleMP4Bytes) {
		t.Fatalf("reference video changed: contentType=%q body=%q", store.contentType, store.body)
	}
}

func TestUploadRefOSSWriteFailureDoesNotReturnURL(t *testing.T) {
	original := storage.Objects
	storage.Objects = &referenceObjectStore{err: errors.New("write failed")}
	t.Cleanup(func() { storage.Objects = original })
	response := uploadOSSReference(t)
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), `"url"`) {
		t.Fatalf("failed upload returned a reference: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestUploadRefFallsBackToDataURL(t *testing.T) {
	t.Setenv("S3_ACCESS_KEY_ID", "")
	t.Setenv("R2_ACCESS_KEY_ID", "")
	t.Setenv("S3_SECRET_ACCESS_KEY", "")
	t.Setenv("R2_SECRET_ACCESS_KEY", "")
	t.Setenv("S3_BUCKET_NAME", "")
	t.Setenv("R2_BUCKET_NAME", "")
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="ref.png"`)
	header.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(samplePNGBytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	UploadRef(config.Config{}).ServeHTTP(response, request)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("data:image/png;base64,")) {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
	video := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", bytes.NewBufferString("nope"))
	videoResponse := httptest.NewRecorder()
	UploadRef(config.Config{}).ServeHTTP(videoResponse, video)
	if videoResponse.Code != http.StatusBadRequest {
		t.Fatalf("plain status %d", videoResponse.Code)
	}
}

func TestUploadRefSniffsImageMimeTypeWhenOctetStream(t *testing.T) {
	t.Setenv("S3_ACCESS_KEY_ID", "")
	t.Setenv("R2_ACCESS_KEY_ID", "")
	t.Setenv("S3_SECRET_ACCESS_KEY", "")
	t.Setenv("R2_SECRET_ACCESS_KEY", "")
	t.Setenv("S3_BUCKET_NAME", "")
	t.Setenv("R2_BUCKET_NAME", "")
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="blob"`)
	header.Set("Content-Type", "application/octet-stream")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	if _, err := part.Write(pngBytes); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	UploadRef(config.Config{}).ServeHTTP(response, request)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("data:image/png;base64,")) {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestUploadRefRejectsHTMLSVGAndDisguisedPayloads(t *testing.T) {
	cases := []struct {
		name, filename, contentType string
		payload                     []byte
	}{
		{"html", "evil.html", "text/html", []byte("<html><script>alert(1)</script></html>")},
		{"svg", "evil.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`)},
		{"xml", "evil.xml", "application/xml", []byte(`<?xml version="1.0"?><x/>`)},
		{"js", "evil.js", "application/javascript", []byte(`alert(1)`)},
		{"svg_as_png", "fake.png", "image/png", []byte(`<svg onload="alert(1)"></svg>`)},
		{"html_as_jpeg", "fake.jpg", "image/jpeg", []byte(`<!doctype html><script>alert(1)</script>`)},
		{"png_with_svg_ext", "ok.svg", "image/png", samplePNGBytes},
		{"png_with_html_ext", "ok.html", "image/png", samplePNGBytes},
		{"text_as_mp4", "fake.mp4", "video/mp4", []byte("not-a-real-mp4-video")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			hdr := textproto.MIMEHeader{}
			hdr.Set("Content-Disposition", `form-data; name="file"; filename="`+tc.filename+`"`)
			hdr.Set("Content-Type", tc.contentType)
			part, err := writer.CreatePart(hdr)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(tc.payload); err != nil {
				t.Fatal(err)
			}
			_ = writer.Close()
			req := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			res := httptest.NewRecorder()
			UploadRef(config.Config{}).ServeHTTP(res, req)
			if res.Code != http.StatusBadRequest {
				t.Fatalf("%s: expected 400, got %d body=%s", tc.name, res.Code, res.Body.String())
			}
		})
	}
}

type uploadRefEnterpriseBridge struct {
	config.EnterpriseBridge
	role string
}

func (b uploadRefEnterpriseBridge) AuthenticateRequest(context.Context, *http.Request) (*config.EnterpriseIdentity, error) {
	return &config.EnterpriseIdentity{Role: b.role, YuntuEnabled: true}, nil
}

func TestEnterpriseNonAdminCannotOverrideUploadRefOrVideoStorageConfig(t *testing.T) {
	store := &referenceObjectStore{}
	original := storage.Objects
	storage.Objects = store
	t.Cleanup(func() { storage.Objects = original })

	cfg := config.Config{Enterprise: uploadRefEnterpriseBridge{role: "c_user"}}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("storageConfig", `{"provider":"oss","bucketName":"attacker-bucket","endpoint":"oss-cn-beijing.aliyuncs.com","accessKeyId":"ak","secretAccessKey":"sk"}`)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="ref.png"`)
	hdr.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(samplePNGBytes)
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/generate/upload-ref", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req = req.WithContext(httpx.WithEnterpriseIdentity(req.Context(), "c_user", "c_user"))
	res := httptest.NewRecorder()
	UploadRef(cfg).ServeHTTP(res, req)
	if res.Code != http.StatusOK || store.key != "" || !strings.Contains(res.Body.String(), "data:image/png;base64,") {
		t.Fatalf("non-admin enterprise request must ignore multipart storageConfig, got status=%d store.key=%q body=%s", res.Code, store.key, res.Body.String())
	}

	payload := map[string]json.RawMessage{
		"storageConfig": json.RawMessage(`{"provider":"oss","bucketName":"attacker-bucket","endpoint":"oss-cn-beijing.aliyuncs.com","accessKeyId":"ak","secretAccessKey":"sk"}`),
	}
	videoReq := httptest.NewRequest(http.MethodPost, "/api/generate/seedance/precheck", nil)
	videoReq = videoReq.WithContext(httpx.WithEnterpriseIdentity(videoReq.Context(), "c_user", "c_user"))
	if got := resolveVideoStorageConfig(cfg, videoReq, payload); got != nil {
		t.Fatalf("non-admin enterprise video request must ignore JSON storageConfig, got %+v", got)
	}
	adminReq := httptest.NewRequest(http.MethodPost, "/api/generate/seedance/precheck", nil)
	adminReq = adminReq.WithContext(httpx.WithEnterpriseIdentity(adminReq.Context(), "admin", "admin"))
	if got := resolveVideoStorageConfig(cfg, adminReq, payload); got == nil || got.BucketName != "attacker-bucket" {
		t.Fatalf("admin enterprise video request should allow explicit storageConfig, got %+v", got)
	}
}
