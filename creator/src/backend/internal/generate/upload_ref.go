package generate

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func UploadRef(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType := r.Header.Get("Content-Type")
		if !strings.Contains(contentType, "multipart/form-data") {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请使用 multipart/form-data 格式上传文件"})
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20+1))
		if err != nil || len(raw) > 32<<20 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "无法解析上传的数据"})
			return
		}
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "无法解析上传的数据"})
			return
		}
		form, err := multipart.NewReader(bytes.NewReader(raw), params["boundary"]).ReadForm(32 << 20)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "无法解析上传的数据"})
			return
		}
		defer form.RemoveAll()
		files := form.File["file"]
		if len(files) == 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少待上传文件 (file 字段)"})
			return
		}
		header := files[0]
		opened, err := header.Open()
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "素材上传异常"})
			return
		}
		defer opened.Close()
		body, err := io.ReadAll(io.LimitReader(opened, 32<<20+1))
		if err != nil || len(body) > 32<<20 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "无法解析上传的数据"})
			return
		}
		mimeType, isVideo, ok := detectSafeRefMedia(header.Header.Get("Content-Type"), header.Filename, body)
		if !ok {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "不支持的上传文件类型，仅支持 PNG/JPEG/WebP/GIF 图片或 MP4/WebM/MOV 视频"})
			return
		}
		if config := storage.ResolveObjectConfig(cfg, uploadRefStorageConfig(cfg, r, form)); config != nil && config.Enabled {
			safeName := ""
			if filepath.Ext(strings.TrimSpace(header.Filename)) != "" {
				safeName = header.Filename
			}
			key := storage.ObjectKeyWithConfig(*config, "refs", extension(mimeType, ""), safeName)
			if err := storage.Objects.Put(r.Context(), *config, key, mimeType, body); err != nil {
				if isVideo {
					httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "对象存储上传失败: 请检查存储配置"})
					return
				}
			} else if url, err := storage.ReferenceObjectURL(r.Context(), *config, key); err != nil {
				if isVideo {
					httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "参考文件已上传，但无法生成临时访问签名，请检查存储 Endpoint 与地域配置"})
					return
				}
			} else {
				httpx.WriteJSON(w, http.StatusOK, map[string]any{
					"success": true, "url": url,
					"mediaType": mediaKind(isVideo), "filename": header.Filename,
				})
				return
			}
		}
		if isVideo {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "当前未配置对象存储（火山引擎 TOS / 阿里云 OSS / 七牛云）。参考视频必须为公网可访问链接，请在系统【设置 -> 存储】中完成配置，或直接输入公网视频链接。"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true, "url": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(body),
			"mediaType": "image", "filename": header.Filename,
		})
	})
}

func allowCustomStorageConfig(ctx context.Context, cfg config.Config, r *http.Request) bool {
	if cfg.Enterprise == nil {
		return true
	}
	if ctx != nil {
		if admin, authenticated := httpx.EnterpriseAdmin(ctx); authenticated {
			return admin
		}
	}
	if r != nil {
		reqCtx := ctx
		if reqCtx == nil {
			reqCtx = r.Context()
		}
		ent, err := cfg.Enterprise.AuthenticateRequest(reqCtx, r)
		return err == nil && ent != nil && ent.YuntuEnabled && strings.EqualFold(ent.Role, "admin")
	}
	return false
}

func uploadRefStorageConfig(cfg config.Config, r *http.Request, form *multipart.Form) map[string]any {
	if !allowCustomStorageConfig(r.Context(), cfg, r) {
		return nil
	}
	if headerCfg := storageConfigHeader(r); headerCfg != nil {
		return headerCfg
	}
	if form == nil {
		return nil
	}
	for _, field := range []string{"storageConfig", "customConfig"} {
		if values := form.Value[field]; len(values) > 0 {
			raw := strings.TrimSpace(values[0])
			if raw == "" {
				continue
			}
			var payload map[string]any
			if err := json.Unmarshal([]byte(raw), &payload); err == nil && payload != nil {
				return payload
			}
		}
	}
	return nil
}

func detectSafeRefMedia(declared, filename string, body []byte) (string, bool, bool) {
	if len(body) == 0 {
		return "", false, false
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(body), ";")[0]))
	if strings.Contains(detected, "html") || strings.Contains(detected, "xml") || strings.Contains(detected, "javascript") {
		return "", false, false
	}
	headLen := len(body)
	if headLen > 256 {
		headLen = 256
	}
	lowerHead := strings.ToLower(strings.TrimSpace(string(body[:headLen])))
	if strings.HasPrefix(lowerHead, "<svg") || strings.HasPrefix(lowerHead, "<?xml") || strings.HasPrefix(lowerHead, "<!doctype") || strings.HasPrefix(lowerHead, "<html") || strings.HasPrefix(lowerHead, "<script") {
		return "", false, false
	}
	cleanedDeclared := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if cleanedDeclared != "" && cleanedDeclared != "application/octet-stream" && !isAllowedRefDeclaredMIME(cleanedDeclared) {
		return "", false, false
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(strings.TrimSpace(filename))), ".")
	if ext != "" && !isAllowedRefExt(ext) {
		return "", false, false
	}

	var mimeType string
	var isVideo bool
	switch detected {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		mimeType = detected
	default:
		if len(body) >= 4 && body[0] == 0x1a && body[1] == 0x45 && body[2] == 0xdf && body[3] == 0xa3 {
			mimeType = "video/webm"
			isVideo = true
		} else if isISOBMFFVideo(body) {
			isVideo = true
			if (string(body[4:8]) == "ftyp" && string(body[8:12]) == "qt  ") || string(body[4:8]) != "ftyp" || ext == "mov" || cleanedDeclared == "video/quicktime" {
				mimeType = "video/quicktime"
			} else {
				mimeType = "video/mp4"
			}
		} else {
			return "", false, false
		}
	}
	if ext != "" && hasVideoExt("."+ext) != isVideo {
		return "", false, false
	}
	if cleanedDeclared != "" && cleanedDeclared != "application/octet-stream" && strings.HasPrefix(cleanedDeclared, "video/") != isVideo {
		return "", false, false
	}
	return mimeType, isVideo, true
}

func isAllowedRefDeclaredMIME(cleaned string) bool {
	switch cleaned {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif", "video/mp4", "video/webm", "video/quicktime", "video/x-m4v":
		return true
	default:
		return false
	}
}

func isAllowedRefExt(ext string) bool {
	switch ext {
	case "png", "jpg", "jpeg", "webp", "gif", "mp4", "mov", "webm", "m4v":
		return true
	default:
		return false
	}
}

func isISOBMFFVideo(body []byte) bool {
	if len(body) < 12 {
		return false
	}
	switch string(body[4:8]) {
	case "ftyp", "moov", "wide", "mdat":
		return true
	default:
		return false
	}
}

func storageConfigHeader(r *http.Request) map[string]any {
	return storageConfigForHeaders(r.Header)
}

func storageConfigForHeaders(header http.Header) map[string]any {
	raw := strings.TrimSpace(header.Get("x-storage-config"))
	if raw == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil
	}
	return payload
}

func hasVideoExt(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".mp4") || strings.HasSuffix(lower, ".mov") || strings.HasSuffix(lower, ".webm") || strings.HasSuffix(lower, ".m4v")
}

func extension(contentType, name string) string {
	lower := strings.ToLower(contentType)
	switch {
	case strings.Contains(lower, "png"):
		return "png"
	case strings.Contains(lower, "webp"):
		return "webp"
	case strings.Contains(lower, "gif"):
		return "gif"
	case strings.Contains(lower, "quicktime"):
		return "mov"
	case strings.Contains(lower, "webm"):
		return "webm"
	case strings.Contains(lower, "video"):
		return "mp4"
	case strings.Contains(lower, "jpeg"), strings.Contains(lower, "jpg"):
		return "jpg"
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(strings.TrimSpace(name))), ".")
	if isAllowedRefExt(ext) {
		return ext
	}
	return "jpg"
}

func mediaKind(video bool) string {
	if video {
		return "video"
	}
	return "image"
}
