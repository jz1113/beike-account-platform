package system

import (
	"beike.local/cloud/src/backend/internal/platform/network"
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/media"
)

func TestResizeProxyThumbShrinksWidePNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	resized, contentType, ok := resizeProxyThumb(raw.Bytes(), 80)
	if !ok || contentType != "image/jpeg" || len(resized) == 0 {
		t.Fatalf("thumb ok=%v type=%s len=%d", ok, contentType, len(resized))
	}
	decoded, _, err := image.Decode(bytes.NewReader(resized))
	if err != nil || decoded.Bounds().Dx() != 80 {
		t.Fatalf("width %v %v", decoded, err)
	}
}

func TestProxyImageRequiresURLAndAllowlist(t *testing.T) {
	cfg := config.Config{AccessToken: "secret", Root: repoRoot(t)}
	handler := ProxyImage(cfg)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/system/proxy-image", nil)
	request.Header.Set("x-app-token", "secret")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || response.Body.String() != "Missing url parameter" {
		t.Fatalf("missing %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/api/system/proxy-image?url=https://evil.example/a.jpg", nil)
	request.Header.Set("x-app-token", "secret")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || response.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("blocked %d %s", response.Code, response.Header().Get("Content-Type"))
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/system/proxy-image?url=https://img.alicdn.com/a.jpg", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("auth %d", response.Code)
	}
}

func TestProxyImageAllowsAnyRoutesHost(t *testing.T) {
	cfg := config.Config{AccessToken: "secret", Root: repoRoot(t)}
	if !proxyHostAllowed(cfg, "files.anyroutes.cn") {
		t.Fatal("expected files.anyroutes.cn to be allowed by allowlist")
	}
	if !proxyHostAllowed(cfg, "cdn.anyroutes.com") {
		t.Fatal("expected cdn.anyroutes.com to be allowed by allowlist")
	}
}

func TestProxyImageMissingRemoteDoesNotDecodeAsPlaceholder(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone, http.StatusServiceUnavailable} {
		upstream := &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("upstream error")), Header: make(http.Header)}
		_, _, err := readProxyImageResponse(upstream)
		if err == nil {
			t.Fatal("upstream failure accepted as an image")
		}
		response := httptest.NewRecorder()
		writeProxyImageError(response, err)
		want := status
		if status == http.StatusServiceUnavailable {
			want = http.StatusBadGateway
		}
		if response.Code != want || strings.HasPrefix(response.Header().Get("Content-Type"), "image/") || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
		}
	}
}

func TestProxyImageRejectsSuccessfulHTMLAndEmptyResponses(t *testing.T) {
	for _, body := range []string{"<html>not an image</html>", ""} {
		upstream := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"text/html"}}}
		if _, _, err := readProxyImageResponse(upstream); err == nil {
			t.Fatal("invalid image response accepted")
		}
	}
	response := httptest.NewRecorder()
	writeProxyImageError(response, errors.New("network unavailable"))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("network error: %d", response.Code)
	}
}

func TestProxyImageStillAcceptsValidImage(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, declared := range []string{"", "application/octet-stream", "image/png"} {
		upstream := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw.Bytes())), Header: http.Header{"Content-Type": {declared}}}
		body, contentType, err := readProxyImageResponse(upstream)
		if err != nil || contentType != "image/png" || !bytes.Equal(body, raw.Bytes()) {
			t.Fatalf("valid image: %s %v", contentType, err)
		}
	}
}

func TestProxySVGIsIsolatedForFreshCachedAndNotModifiedResponses(t *testing.T) {
	body := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>inert image</text></svg>`)
	key := t.Name()
	const contentType = "image/svg+xml; charset=utf-8"
	const etag = `"svg-version"`
	proxyCache.Store(key, media.ProxyCacheEntry{Body: body, ContentType: contentType, ETag: etag})
	for _, mode := range []string{"fresh", "cached", "not-modified"} {
		t.Run(mode, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			if mode == "fresh" {
				writeProxyBytes(response, contentType, etag, body)
			} else {
				if mode == "not-modified" {
					request.Header.Set("If-None-Match", etag)
				}
				if !serveCachedProxy(response, request, key) {
					t.Fatal("cached SVG not found")
				}
			}
			if !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox") || response.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("SVG missing isolation: %v", response.Header())
			}
			if mode == "not-modified" && response.Code != http.StatusNotModified {
				t.Fatalf("conditional request returned %d", response.Code)
			}
		})
	}
}

func TestResizeProxyThumbRejectsOversizedPixelDimensions(t *testing.T) {
	// 构造 8000x8000 (64MP > maxProxyThumbPixels) 的 PNG 头部，确认 DecodeConfig 阶段直接拦截而不解压分配像素缓冲。
	var raw bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 8000, 8000))
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	if resized, contentType, ok := resizeProxyThumb(raw.Bytes(), 640); ok || resized != nil || contentType != "" {
		t.Fatalf("expected oversized dimensions to skip resize, got ok=%v type=%q len=%d", ok, contentType, len(resized))
	}
}

func TestProxyImageThumbCoalescesWithoutStoringFullOriginal(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 1000, 500))); err != nil {
		t.Fatal(err)
	}
	fetches := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches++
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw.Bytes())
	}))
	defer server.Close()

	cfg := config.Config{AccessToken: "secret"}
	target := server.URL + "/pic.png"
	cacheKey := target + "__thumb_320"
	req := httptest.NewRequestWithContext(network.WithMediaClient(t.Context(), server.Client()), http.MethodGet, "/api/system/proxy-image?url="+target+"&w=320", nil)
	body, ct, err := cachedOrFetchThumb(cfg, req, cacheKey, target, 320)
	if err != nil || ct != "image/jpeg" || len(body) == 0 || fetches != 1 {
		t.Fatalf("thumb fetch failed: err=%v ct=%q len=%d fetches=%d", err, ct, len(body), fetches)
	}
	// 第二次请求同一缩略图规格应命中缓存，不重复回源且不写入原图键。
	body2, ct2, err2 := cachedOrFetchThumb(cfg, req, cacheKey, target, 320)
	if err2 != nil || ct2 != "image/jpeg" || !bytes.Equal(body2, body) || fetches != 1 {
		t.Fatalf("second thumb fetch failed to reuse cache: err=%v ct=%q len=%d fetches=%d", err2, ct2, len(body2), fetches)
	}
	if _, hasFull := proxyCache.Load(target); hasFull {
		t.Fatal("thumbnail request unexpectedly cached full-size original entry")
	}
	if _, hasThumb := proxyCache.Load(cacheKey); !hasThumb {
		t.Fatal("expected thumbnail entry to be cached under thumb key")
	}
}
