package assets

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
)

func TestLocalMediaServesWorkspaceFileAndRejectsEscape(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	if err := os.MkdirAll(filepath.Join(root, "generated/images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "generated/images/a.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := storageHandler(config.Config{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/storage/generated/images/a.png", nil)
	request.Header.Set("Range", "bytes=0-1")
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent || response.Body.String() != "pn" || response.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("status %d body %q type %s", response.Code, response.Body.String(), response.Header().Get("Content-Type"))
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/storage/../secret", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("escape %d", response.Code)
	}
}

func TestLocalAudioServesPlayableMimeAndByteRanges(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	if err := os.MkdirAll(filepath.Join(root, "generated/audio"), 0o755); err != nil {
		t.Fatal(err)
	}
	for extension, contentType := range map[string]string{
		"mp3": "audio/mpeg", "wav": "audio/wav", "m4a": "audio/mp4", "aac": "audio/aac",
		"ogg": "audio/ogg", "oga": "audio/ogg", "opus": "audio/ogg", "flac": "audio/flac",
	} {
		t.Run(extension, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, "generated/audio/sample."+extension), []byte("audio"), 0o644); err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/storage/generated/audio/sample."+extension, nil)
			request.Header.Set("Range", "bytes=1-3")
			storageHandler(config.Config{}).ServeHTTP(response, request)
			if response.Code != http.StatusPartialContent || response.Body.String() != "udi" || response.Header().Get("Content-Type") != contentType {
				t.Fatalf("status %d body %q type %s", response.Code, response.Body.String(), response.Header().Get("Content-Type"))
			}
			if response.Header().Get("Content-Range") != "bytes 1-3/5" || response.Header().Get("Accept-Ranges") != "bytes" {
				t.Fatalf("audio byte ranges unavailable: %v", response.Header())
			}
		})
	}
}

func TestLocalThumbnailPreservesOriginal(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	dir := filepath.Join(root, "generated/images")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var original bytes.Buffer
	if err := jpeg.Encode(&original, image.NewRGBA(image.Rect(0, 0, 800, 400)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scene.jpg"), original.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	handler := storageHandler(config.Config{})
	for _, query := range []string{"?thumb=1&w=320", "?thumb=1&w=96", ""} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/storage/generated/images/scene.jpg"+query, nil))
		if query == "" {
			if !bytes.Equal(response.Body.Bytes(), original.Bytes()) {
				t.Fatal("preview returned thumbnail instead of original")
			}
			continue
		}
		want := 320
		if query == "?thumb=1&w=96" {
			want = 96
		}
		cfg, _, err := image.DecodeConfig(response.Body)
		if err != nil || response.Code != 200 || cfg.Width != want || cfg.Height != want/2 {
			t.Fatalf("thumbnail %s: %+v %v", query, cfg, err)
		}
	}
}

func TestLocalMediaCacheHeadersAndNotModified(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	dir := filepath.Join(root, "generated/images")
	attachDir := filepath.Join(dir, "assistant-attachments")
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var sample bytes.Buffer
	if err := jpeg.Encode(&sample, image.NewRGBA(image.Rect(0, 0, 800, 400)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cached.jpg"), sample.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	tempName := fmt.Sprintf("%013d-abcd1234.jpg", time.Now().Add(time.Hour).UnixMilli())
	if err := os.WriteFile(filepath.Join(attachDir, tempName), sample.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	handler := storageHandler(config.Config{})

	// 常规持久化媒体应返回私有缓存头与 ETag，并在命中 If-None-Match 时返回 304
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/storage/generated/images/cached.jpg", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.Code)
	}
	if got := res.Header().Get("Cache-Control"); got != "private, max-age=300" {
		t.Fatalf("unexpected Cache-Control: %q", got)
	}
	if got := res.Header().Get("Vary"); got != "Cookie" {
		t.Fatalf("unexpected Vary: %q", got)
	}
	etag := res.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected non-empty ETag")
	}

	revalReq := httptest.NewRequest(http.MethodGet, "/storage/generated/images/cached.jpg", nil)
	revalReq.Header.Set("If-None-Match", etag)
	revalRes := httptest.NewRecorder()
	handler.ServeHTTP(revalRes, revalReq)
	if revalRes.Code != http.StatusNotModified || revalRes.Body.Len() != 0 {
		t.Fatalf("expected 304 empty body, got status=%d len=%d", revalRes.Code, revalRes.Body.Len())
	}

	// Range 请求即使带 If-None-Match 仍应正常返回 206 Partial Content
	rangeReq := httptest.NewRequest(http.MethodGet, "/storage/generated/images/cached.jpg", nil)
	rangeReq.Header.Set("If-None-Match", etag)
	rangeReq.Header.Set("Range", "bytes=0-3")
	rangeRes := httptest.NewRecorder()
	handler.ServeHTTP(rangeRes, rangeReq)
	if rangeRes.Code != http.StatusPartialContent || rangeRes.Body.Len() != 4 {
		t.Fatalf("expected 206 4 bytes, got status=%d len=%d", rangeRes.Code, rangeRes.Body.Len())
	}

	// 常规缩略图应允许缓存
	thumbRes := httptest.NewRecorder()
	handler.ServeHTTP(thumbRes, httptest.NewRequest(http.MethodGet, "/storage/generated/images/cached.jpg?thumb=1&w=320", nil))
	if thumbRes.Code != http.StatusOK || thumbRes.Header().Get("Cache-Control") != "private, max-age=300" {
		t.Fatalf("expected cached thumb 200, got status=%d cache=%q", thumbRes.Code, thumbRes.Header().Get("Cache-Control"))
	}

	// 带过期时间戳的临时附件及缩略图必须保持 no-store
	tempRes := httptest.NewRecorder()
	handler.ServeHTTP(tempRes, httptest.NewRequest(http.MethodGet, "/storage/generated/images/assistant-attachments/"+tempName, nil))
	if tempRes.Code != http.StatusOK || tempRes.Header().Get("Cache-Control") != "private, no-store" || tempRes.Header().Get("ETag") != "" {
		t.Fatalf("temporary attachment should stay no-store without ETag: status=%d cache=%q etag=%q",
			tempRes.Code, tempRes.Header().Get("Cache-Control"), tempRes.Header().Get("ETag"))
	}
	tempThumbRes := httptest.NewRecorder()
	handler.ServeHTTP(tempThumbRes, httptest.NewRequest(http.MethodGet, "/storage/generated/images/assistant-attachments/"+tempName+"?thumb=1&w=320", nil))
	if tempThumbRes.Code != http.StatusOK || tempThumbRes.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("temporary thumb should stay no-store: status=%d cache=%q", tempThumbRes.Code, tempThumbRes.Header().Get("Cache-Control"))
	}
}
