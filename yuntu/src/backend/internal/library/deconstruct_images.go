package library

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/media"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

func prepareDeconstructImages(ctx context.Context, cfg config.Config, workspace string, images []string) ([]string, []string, error) {
	if len(images) == 0 || len(images) > 8 || (len(images) != 1 && len(images)%4 != 0) {
		return nil, nil, errors.New("完整母本需 4 张或 8 张图片；单图可独立反推")
	}
	selected := images
	var prepared, originals []string
	for _, image := range selected {
		data, err := loadDeconstructImage(ctx, cfg, workspace, image)
		if err != nil || data == "" {
			if len(selected) == 1 {
				return nil, nil, err
			}
			return nil, nil, errors.New("图组中有原图无法读取，未改变镜头顺序")
		}
		prepared = append(prepared, data)
		originals = append(originals, image)
	}
	return prepared, originals, nil
}

func loadDeconstructImage(ctx context.Context, cfg config.Config, workspace, image string) (string, error) {
	trimmed := strings.TrimSpace(image)
	if storageRel, ok := deconstructStorageRel(trimmed); ok {
		if !storage.WorkspaceRel(storageRel, workspace, !cfg.Production()) {
			return "", errors.New("无权读取其他工作区图片")
		}
		root := cfg.StorageRoot()
		return media.VisionImageURL(root, "/storage/"+storageRel)
	}
	if strings.HasPrefix(trimmed, "data:image/") {
		return media.VisionImageURL("", trimmed)
	}
	if !strings.HasPrefix(trimmed, "https://") && !strings.HasPrefix(trimmed, "http://") {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Budget("BEIKE_DECONSTRUCT_IMAGE_TIMEOUT"))
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmed, nil)
	if err != nil {
		return "", err
	}
	for key, value := range media.RemoteImageHeaders(trimmed) {
		request.Header.Set(key, value)
	}
	response, err := network.MediaClient(ctx).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil || len(body) == 0 || len(body) > 8<<20 {
		return "", errors.New("原图下载失败或超过 8 MB")
	}
	mime := http.DetectContentType(body)
	if !strings.HasPrefix(mime, "image/") {
		return "", errors.New("下载内容不是图片")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body), nil
}

func deconstructStorageRel(raw string) (string, bool) {
	rel := ""
	switch {
	case strings.HasPrefix(raw, "/storage/"):
		rel = strings.TrimPrefix(raw, "/storage/")
	case strings.HasPrefix(strings.ToLower(raw), "http://"), strings.HasPrefix(strings.ToLower(raw), "https://"):
		parsed, err := url.Parse(raw)
		if err != nil || parsed.User != nil || !strings.HasPrefix(parsed.Path, "/storage/") {
			return "", false
		}
		host := strings.ToLower(parsed.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", false
		}
		rel = strings.TrimPrefix(parsed.Path, "/storage/")
	default:
		return "", false
	}
	rel = strings.SplitN(rel, "?", 2)[0]
	rel = strings.SplitN(rel, "#", 2)[0]
	decoded, err := url.PathUnescape(rel)
	if err != nil {
		return "", true
	}
	if strings.ContainsRune(decoded, '\x00') || strings.Contains(decoded, "\\") {
		return "", true
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+strings.TrimLeft(decoded, "/")), "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", true
	}
	return cleaned, true
}
