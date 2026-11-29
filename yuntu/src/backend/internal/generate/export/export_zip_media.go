package export

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/storage"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

func readExportMedia(cfg config.Config, r *http.Request, raw string, video bool) ([]byte, string, error) {
	if strings.HasPrefix(raw, "blob:") {
		return nil, "", errors.New("浏览器临时媒体需要先保存到媒体库再打包")
	}
	if strings.HasPrefix(raw, "data:") {
		comma := strings.Index(raw, ",")
		if comma < 0 {
			return nil, "", os.ErrInvalid
		}
		body, err := base64.StdEncoding.DecodeString(raw[comma+1:])
		if err != nil {
			return nil, "", err
		}
		ext := "jpg"
		if strings.Contains(raw[:comma], "png") {
			ext = "png"
		}
		if video {
			ext = "mp4"
		}
		return body, ext, nil
	}
	if strings.HasPrefix(raw, "/storage/") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return nil, "", err
		}
		rel := strings.TrimPrefix(parsed.Path, "/storage/")
		if !exportLocalMediaAllowed(cfg, r, rel) {
			return nil, "", errors.New("Host not allowed: local media workspace")
		}
		path := storage.StoredFileAt(cfg.StorageRoot(), rel)
		if path == "" {
			path = storage.SafeWithin(cfg.StorageRoot(), rel)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, "", err
		}
		defer file.Close()
		body, err := io.ReadAll(io.LimitReader(file, (200<<20)+1))
		if err != nil || len(body) > 200<<20 {
			return nil, "", errors.New("媒体文件超过 200 MB 导出上限")
		}
		return body, exportExt(rel, video), nil
	}
	return fetchRemoteExport(cfg, r, raw, video)
}

func mediaList(value any) []string {
	items, _ := value.([]any)
	out := []string{}
	for _, item := range items {
		switch typed := item.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				out = append(out, strings.TrimSpace(typed))
			}
		case map[string]any:
			if text, ok := typed["url"].(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
	}
	return out
}

func videoList(payload map[string]any) []string {
	out := []string{}
	if list, ok := payload["videos"].([]any); ok {
		for _, item := range list {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
	}
	for _, key := range []string{"video", "videoUrl"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

func copywritingText(payload map[string]any) string {
	title, _ := payload["copywritingTitle"].(string)
	if title == "" {
		title, _ = payload["title"].(string)
	}
	content, _ := payload["copywritingContent"].(string)
	lines := []string{}
	if strings.TrimSpace(title) != "" {
		lines = append(lines, "【小红书种草标题】：\n"+strings.TrimSpace(title)+"\n")
	}
	if strings.TrimSpace(content) != "" {
		lines = append(lines, "【小红书买家秀正文】：\n"+strings.TrimSpace(content)+"\n")
	}
	return strings.Join(lines, "\n")
}

func sanitizeExportName(name, fallback string) string {
	name = strings.TrimSpace(exportUnsafe.ReplaceAllString(name, "_"))
	name = strings.Trim(name, ". ")
	if name == "" {
		return fallback
	}
	for len(name) > 0 && utf8.RuneCountInString(name) > 0 && len([]byte(name)) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return strings.Trim(name, ". ")
}

func exportExt(path string, video bool) string {
	lower := strings.ToLower(path)
	for _, ext := range []string{"png", "webp", "gif", "jpg", "jpeg", "mp4", "mov", "webm"} {
		if strings.HasSuffix(lower, "."+ext) {
			if ext == "jpeg" {
				return "jpg"
			}
			return ext
		}
	}
	if video {
		return "mp4"
	}
	return "jpg"
}

func exportMetadataBytes(payload map[string]any) (int, bool) {
	products, ok := payload["products"].([]any)
	if !ok {
		text, ok := exportCopyText(payload)
		if !ok {
			return 0, false
		}
		return len(text), true
	}
	total := 0
	for _, item := range products {
		product, ok := item.(map[string]any)
		if !ok {
			return 0, false
		}
		text, ok := exportCopyText(product)
		if !ok {
			return 0, false
		}
		total += len(text)
	}
	return total, true
}

func exportCopyText(product map[string]any) (string, bool) {
	title := exportString(product, "copywritingTitle")
	content := exportString(product, "copywritingContent")
	description, ok := sourceDescription(product)
	if !ok {
		return "", false
	}
	tags, ok := exportTags(product["copywritingTags"])
	if !ok {
		return "", false
	}
	if title != "" || content != "" {
		lines := []string{}
		if title != "" {
			lines = append(lines, "【小红书种草标题】：\n"+strings.TrimSpace(title)+"\n")
		}
		if content != "" {
			lines = append(lines, "【小红书买家秀正文】：\n"+strings.TrimSpace(content)+"\n")
		}
		if len(tags) > 0 {
			parts := make([]string, len(tags))
			for index, tag := range tags {
				if strings.HasPrefix(tag, "#") {
					parts[index] = tag
				} else {
					parts[index] = "#" + tag
				}
			}
			lines = append(lines, "【话题标签】：\n"+strings.Join(parts, " ")+"\n")
		}
		if strings.TrimSpace(description) != "" {
			lines = append(lines, "【来源与说明】：\n"+strings.TrimSpace(description)+"\n")
		}
		return strings.Join(lines, "\n"), true
	}
	return strings.TrimSpace(description), true
}

func sourceDescription(product map[string]any) (string, bool) {
	description, ok := exportOptionalString(product, "description")
	if !ok {
		return "", false
	}
	source, ok := exportOptionalString(product, "sourceUrl")
	if !ok {
		return "", false
	}
	if source != "" && !strings.Contains(description, source) {
		if description != "" {
			return description + "\n来源链接：" + source, true
		}
		return "来源链接：" + source, true
	}
	return description, true
}

func offlineMatrixNeedsUpstream(payload map[string]any) bool {
	if payload["offlineMatrix"] != true {
		return false
	}
	value, ok := payload["products"]
	if !ok || value == nil {
		return false
	}
	products, ok := value.([]any)
	return !ok || len(products) > 0
}

func matrixShotCount(payload map[string]any) (int, bool) {
	products, ok := payload["products"].([]any)
	if !ok || len(products) == 0 {
		return 0, false
	}
	total := 0
	for _, item := range products {
		product, ok := item.(map[string]any)
		if !ok {
			return 0, false
		}
		images, ok := product["images"].([]any)
		if !ok {
			return 0, false
		}
		shots := map[int]struct{}{}
		for index, image := range images {
			shot := index + 1
			if object, ok := image.(map[string]any); ok {
				if number, ok := wholeNumber(object["shotNo"]); ok {
					shot = number
				}
			}
			if shot >= 1 && shot <= maxMatrixShot {
				shots[shot] = struct{}{}
			}
		}
		total += len(shots)
	}
	return total, true
}

func exportString(payload map[string]any, key string) string {
	value, _ := payload[key].(string)
	return value
}

func exportOptionalString(payload map[string]any, key string) (string, bool) {
	value, ok := payload[key]
	if !ok || value == nil {
		return "", true
	}
	text, ok := value.(string)
	return text, ok
}

func exportTags(value any) ([]string, bool) {
	if value == nil {
		return nil, true
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	tags := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		tags = append(tags, text)
	}
	return tags, true
}

func wholeNumber(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}
	return int(number), true
}

type exportManifestRow struct {
	name  string
	title string
	link  string
	cover string
}

func exportManifest(rows []exportManifestRow) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	const sheet = "采集清单"
	if err := file.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	headers := []string{"当前命名", "原标题", "链接", "封面图链接"}
	if err := file.SetSheetRow(sheet, "A1", &headers); err != nil {
		return nil, err
	}
	for index, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, index+2)
		if err != nil {
			return nil, err
		}
		values := []string{row.name, row.title, row.link, row.cover}
		if err := file.SetSheetRow(sheet, cell, &values); err != nil {
			return nil, err
		}
	}
	var buffer bytes.Buffer
	if err := file.Write(&buffer); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func manifestCover(product map[string]any) string {
	if cover := exportString(product, "coverImage"); cover != "" {
		return cover
	}
	images, _ := product["images"].([]any)
	if len(images) == 0 {
		return ""
	}
	switch image := images[0].(type) {
	case string:
		return image
	case map[string]any:
		text, _ := image["url"].(string)
		return text
	default:
		return ""
	}
}

func manifestTitle(product map[string]any) string {
	if title := exportString(product, "copywritingTitle"); title != "" {
		return title
	}
	if title := exportString(product, "title"); title != "" {
		return title
	}
	return exportString(product, "productTitle")
}
