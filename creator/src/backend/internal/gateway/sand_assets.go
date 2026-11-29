package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func sandAssetFormatAllowed(kind, ext string, size int64) bool {
	if size <= 0 {
		return false
	}
	switch kind {
	case "image":
		return size < 30_000_000 && slices.Contains([]string{".jpeg", ".jpg", ".png", ".webp", ".gif", ".bmp", ".tif", ".tiff", ".heic", ".heif"}, ext)
	case "video":
		return size <= 200_000_000 && (ext == ".mp4" || ext == ".mov")
	case "audio":
		return size <= 15_000_000 && (ext == ".mp3" || ext == ".wav")
	}
	return false
}

// UploadSandAsset streams the file with a known multipart length. Sand's v1 asset
// IDs are JSON int64 numbers, unlike the string task IDs in v2.
func UploadSandAsset(ctx context.Context, base, key, kind, name string, file io.Reader, size int64) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !IsSandAIBase(base) {
		return "", errors.New("Sand AI 需要使用官方 API 地址")
	}
	key = NormalizeSandAPIKey(key)
	ext := strings.ToLower(filepath.Ext(name))
	if !sandAssetFormatAllowed(kind, ext, size) {
		return "", errors.New("参考素材格式或大小超出 Sand AI 上传限制")
	}
	var envelope bytes.Buffer
	writer := multipart.NewWriter(&envelope)
	if _, err := writer.CreateFormFile("file", "reference"+ext); err != nil {
		return "", err
	}
	prefixLen := envelope.Len()
	if err := writer.Close(); err != nil {
		return "", err
	}
	body := io.MultiReader(bytes.NewReader(envelope.Bytes()[:prefixLen]), io.LimitReader(file, size), bytes.NewReader(envelope.Bytes()[prefixLen:]))
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/assets", body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+key)
	req.ContentLength = int64(envelope.Len()) + size
	res, err := ModelQueueClient(ctx).Do(req)
	if err != nil {
		return "", errors.New("Sand AI 参考素材上传失败，请检查连接")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return "", errors.New("Sand AI 参考素材上传回执无法读取")
	}
	if res.StatusCode != http.StatusOK {
		var failure struct{ Code, Message string }
		if json.Unmarshal(raw, &failure) == nil && failure.Code != "" {
			detail := failure.Code + " " + failure.Message
			if key != "" {
				detail = strings.ReplaceAll(detail, key, "[已隐藏]")
			}
			return "", fmt.Errorf("Sand AI 拒绝参考素材上传（HTTP %d）：%s", res.StatusCode, PresentVideoError(detail))
		}
		return "", fmt.Errorf("Sand AI 拒绝参考素材上传（HTTP %d）", res.StatusCode)
	}
	var receipt struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(raw, &receipt) != nil || receipt.ID <= 0 {
		return "", errors.New("Sand AI 参考素材上传未返回有效 ID")
	}
	return fmt.Sprintf("asset://%d", receipt.ID), nil
}
