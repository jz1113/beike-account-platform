package delivery

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

const (
	maxDeliveryMediaCount = 12
	maxDeliveryFileBytes  = 64 << 20
)

// ResolveMediaItems 将前端传入的云图画布资源地址（/storage/...、data:、http(s)://）解析为物理字节，供直接落库投递。
func ResolveMediaItems(ctx context.Context, cfg config.Config, workspace string, rawURLs []string) ([]config.ProjectDeliveryMediaItem, error) {
	items := make([]config.ProjectDeliveryMediaItem, 0, len(rawURLs))
	root := cfg.StorageRoot()
	seen := map[string]bool{}

	for idx, raw := range rawURLs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		if len(items) >= maxDeliveryMediaCount {
			return nil, fmt.Errorf("单次最多支持投递 %d 个媒体文件", maxDeliveryMediaCount)
		}

		// 若前端传入代理地址（/api/system/proxy-image?url=... 或 proxy-video?url=...），解包还原真实来源。
		if strings.HasPrefix(trimmed, "/api/system/proxy-image") || strings.HasPrefix(trimmed, "/api/system/proxy-video") {
			if u, err := url.Parse(trimmed); err == nil {
				if inner := strings.TrimSpace(u.Query().Get("url")); inner != "" {
					trimmed = inner
				}
			}
		}

		var item config.ProjectDeliveryMediaItem
		var err error
		switch {
		case strings.HasPrefix(trimmed, "data:"):
			item, err = decodeDataURL(trimmed, idx)
		case strings.HasPrefix(trimmed, "/storage/"):
			item, err = readLocalStorageFile(cfg, root, workspace, trimmed)
		case strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://"):
			item, err = downloadRemoteMedia(ctx, cfg, trimmed, idx)
		default:
			if parsed, pErr := url.Parse(trimmed); pErr == nil && strings.HasPrefix(parsed.Path, "/storage/") {
				item, err = readLocalStorageFile(cfg, root, workspace, parsed.Path)
			} else {
				err = fmt.Errorf("不支持的媒体地址格式：%s", trimmed)
			}
		}
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func readLocalStorageFile(cfg config.Config, root, workspace, rawPath string) (config.ProjectDeliveryMediaItem, error) {
	cleanPath := rawPath
	if idx := strings.IndexAny(cleanPath, "?#"); idx >= 0 {
		cleanPath = cleanPath[:idx]
	}
	rel := strings.TrimPrefix(cleanPath, "/storage/")
	decoded, err := url.PathUnescape(rel)
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, errors.New("本地媒体路径格式非法")
	}
	if !storage.WorkspaceRel(decoded, workspace, cfg.Enterprise == nil && !cfg.Production()) {
		return config.ProjectDeliveryMediaItem{}, errors.New("无权访问其他工作区的本地媒体文件")
	}
	target := storage.StoredFileAt(root, decoded)
	if target == "" {
		target = storage.SafeWithin(root, decoded)
	}
	if target == "" {
		return config.ProjectDeliveryMediaItem{}, errors.New("找不到待投递的本地媒体文件")
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, fmt.Errorf("读取本地媒体文件失败: %w", err)
	}
	if len(data) == 0 || int64(len(data)) > maxDeliveryFileBytes {
		return config.ProjectDeliveryMediaItem{}, errors.New("媒体文件为空或超过 64MB 大小上限")
	}
	ext := strings.ToLower(filepath.Ext(target))
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	return config.ProjectDeliveryMediaItem{
		Filename: filepath.Base(target),
		MimeType: mimeType,
		Data:     data,
	}, nil
}

func decodeDataURL(raw string, idx int) (config.ProjectDeliveryMediaItem, error) {
	comma := strings.IndexByte(raw, ',')
	if comma <= 5 {
		return config.ProjectDeliveryMediaItem{}, errors.New("无效的 Base64 媒体内容")
	}
	meta := raw[5:comma]
	b64Part := raw[comma+1:]
	mimeType := "image/png"
	if semi := strings.IndexByte(meta, ';'); semi > 0 {
		mimeType = strings.TrimSpace(meta[:semi])
	}
	rawBytes, err := base64.StdEncoding.DecodeString(b64Part)
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, fmt.Errorf("解码媒体数据失败: %w", err)
	}
	if len(rawBytes) == 0 || int64(len(rawBytes)) > maxDeliveryFileBytes {
		return config.ProjectDeliveryMediaItem{}, errors.New("媒体文件为空或超过 64MB 大小上限")
	}
	ext := ".png"
	if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
		ext = exts[0]
	}
	return config.ProjectDeliveryMediaItem{
		Filename: fmt.Sprintf("yuntu_item_%d%s", idx+1, ext),
		MimeType: mimeType,
		Data:     rawBytes,
	}, nil
}

func downloadRemoteMedia(ctx context.Context, cfg config.Config, rawURL string, idx int) (config.ProjectDeliveryMediaItem, error) {
	if cfg.Production() && !network.SafeURL(rawURL) {
		return config.ProjectDeliveryMediaItem{}, errors.New("远程媒体地址未通过安全校验")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, err
	}
	resp, err := network.MediaClient(reqCtx).Do(req)
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, fmt.Errorf("拉取远程媒体失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return config.ProjectDeliveryMediaItem{}, fmt.Errorf("远程媒体返回异常状态码: %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDeliveryFileBytes+1))
	if err != nil {
		return config.ProjectDeliveryMediaItem{}, err
	}
	if len(data) == 0 || int64(len(data)) > maxDeliveryFileBytes {
		return config.ProjectDeliveryMediaItem{}, errors.New("远程媒体为空或超过 64MB 限制")
	}
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	filename := ""
	if u, uErr := url.Parse(rawURL); uErr == nil {
		filename = path.Base(u.Path)
	}
	if filename == "" || filename == "/" || filename == "." {
		ext := ".png"
		if strings.HasPrefix(mimeType, "video/") {
			ext = ".mp4"
		} else if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
			ext = exts[0]
		}
		filename = fmt.Sprintf("yuntu_remote_%d%s", idx+1, ext)
	}
	return config.ProjectDeliveryMediaItem{
		Filename: filename,
		MimeType: mimeType,
		Data:     data,
	}, nil
}
