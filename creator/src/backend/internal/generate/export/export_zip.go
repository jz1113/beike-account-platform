package export

import (
	"archive/zip"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/generate"
	"beike.local/cloud/src/backend/internal/httpx"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	exportRequestLimit  = 36 << 20
	maxExportTotalBytes = 512 << 20
)

var (
	errNotImage               = errors.New("not image")
	exportMaxTotalBytes int64 = maxExportTotalBytes
)

func trackExportMediaBytes(total *int64, size int) (string, int) {
	*total += int64(size)
	if *total > exportMaxTotalBytes {
		return "媒体总大小超过 512 MB，请分批导出", http.StatusRequestEntityTooLarge
	}
	return "", 0
}

func ExportZip(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, exportRequestLimit+1))
		if err != nil || len(body) == 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "导出请求为空"})
			return
		}
		if len(body) > exportRequestLimit {
			httpx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"success": false, "error": "导出请求超过 36 MB，请将内嵌媒体保存为链接后重试"})
			return
		}
		var payload map[string]any
		if json.Unmarshal(body, &payload) != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"})
			return
		}
		if metadataSize, ok := exportMetadataBytes(payload); ok && metadataSize > 4*1024*1024 {
			httpx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"success": false, "error": "分卷文案超过 4 MB，请减少每卷条目数量"})
			return
		}
		if serveNamedMediaExport(cfg, w, r, payload) {
			return
		}
		if offlineMatrixNeedsUpstream(payload) {
			if shots, ok := matrixShotCount(payload); ok && shots > 500 {
				httpx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"success": false, "error": "一次最多导出 500 个媒体文件，请分批导出"})
				return
			}
			name, files, message, status, summary := buildTextMatrix(cfg, r, payload)
			if message != "" {
				httpx.WriteJSON(w, status, map[string]any{"success": false, "error": message})
				return
			}
			if files == nil {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"})
				return
			}
			writeExportStatistics(w, summary)
			writeExportArchive(w, name, files)
			return
		}
		name, files, message, status := buildExportEntries(cfg, r, payload)
		if message != "" {
			httpx.WriteJSON(w, status, map[string]any{"success": false, "error": message})
			return
		}
		writeExportArchive(w, name, files)
	})
}

func writeExportArchive(w http.ResponseWriter, name string, files map[string][]byte) {
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+url.QueryEscape(name)+`.zip"; filename*=UTF-8''`+url.QueryEscape(name+".zip"))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, Content-Length, X-Export-Total, X-Export-Succeeded, X-Export-Failed, X-Export-Partial")
	w.WriteHeader(http.StatusOK)
	writer := zip.NewWriter(w)
	for _, path := range paths {
		content := files[path]
		files[path] = nil
		entry, err := writer.Create(path)
		if err != nil {
			_ = writer.Close()
			return
		}
		if _, err := entry.Write(content); err != nil {
			_ = writer.Close()
			return
		}
	}
	_ = writer.Close()
}

func buildExportEntries(cfg config.Config, r *http.Request, payload map[string]any) (string, map[string][]byte, string, int) {
	files := map[string][]byte{}
	products, _ := payload["products"].([]any)
	if len(products) > 0 {
		title, _ := payload["batchTitle"].(string)
		root := sanitizeExportName(title, "批量导出")
		seen := map[string]struct{}{}
		count := 0
		var totalBytes int64
		var items []matrixSummaryItem
		var manifest []exportManifestRow
		for index, item := range products {
			product, ok := item.(map[string]any)
			if !ok {
				continue
			}
			current, _ := product["currentName"].(string)
			if current == "" {
				current = generate.Itoa(index + 1)
			}
			folder := sanitizeExportName(current, generate.Itoa(index+1))
			base := folder
			for suffix := 2; ; suffix++ {
				if _, exists := seen[strings.ToLower(folder)]; !exists {
					break
				}
				folder = base + "_" + generate.Itoa(suffix)
			}
			seen[strings.ToLower(folder)] = struct{}{}
			copy := copywritingText(product)
			if copy != "" {
				files[root+"/"+folder+"/小红书种草文案.txt"] = []byte(copy)
			}
			added, batch, message, status := addMedia(cfg, r, files, root+"/"+folder, mediaList(product["images"]), videoList(product), &totalBytes)
			if message != "" {
				return "", nil, message, status
			}
			count += added
			items = append(items, batch...)
			manifest = append(manifest, exportManifestRow{
				name: folder, title: manifestTitle(product), link: exportString(product, "sourceUrl"), cover: manifestCover(product),
			})
		}
		if count == 0 {
			message, status := exportNothingPacked(len(items))
			return "", nil, message, status
		}
		if count > 500 {
			return "", nil, "一次最多导出 500 个媒体文件，请分批导出", http.StatusRequestEntityTooLarge
		}
		writeExportReport(files, items, count)
		if sheet, err := exportManifest(manifest); err == nil {
			files[root+"/采集清单.xlsx"] = sheet
		}
		return root, files, "", 0
	}
	name, _ := payload["folderName"].(string)
	if name == "" {
		name, _ = payload["currentName"].(string)
	}
	root := sanitizeExportName(name, "1")
	copy := copywritingText(payload)
	if copy != "" {
		files[root+"/小红书种草文案.txt"] = []byte(copy)
	}
	var totalBytes int64
	added, items, message, status := addMedia(cfg, r, files, root, mediaList(payload["images"]), videoList(payload), &totalBytes)
	if message != "" {
		return "", nil, message, status
	}
	if added == 0 {
		message, status = exportNothingPacked(len(items))
		return "", nil, message, status
	}
	if added > 500 {
		return "", nil, "一次最多导出 500 个媒体文件，请分批导出", http.StatusRequestEntityTooLarge
	}
	writeExportReport(files, items, added)
	if sheet, err := exportManifest([]exportManifestRow{{
		name: root, title: manifestTitle(payload), link: exportString(payload, "sourceUrl"), cover: manifestCover(payload),
	}}); err == nil {
		files[root+"/采集清单.xlsx"] = sheet
	}
	return root, files, "", 0
}

func addMedia(cfg config.Config, r *http.Request, files map[string][]byte, folder string, images []string, videos []string, totalBytes *int64) (int, []matrixSummaryItem, string, int) {
	count := 0
	var items []matrixSummaryItem
	var limitMsg string
	var limitStatus int
	record := func(number int, raw string, video bool) {
		if limitMsg != "" {
			return
		}
		body, ext, err := readExportMedia(cfg, r, raw, video)
		requested := generate.Itoa(number) + "." + exportMediaExt(raw, video)
		if err == nil && len(body) > 0 && !video {
			if sniffed, ok := sniffedImageExt(body); ok {
				ext = sniffed
			} else {
				err = errNotImage
			}
		}
		if err != nil || len(body) == 0 {
			note := requested + ".error.txt"
			reason := matrixFailureReason(raw, err)
			if err == errNotImage {
				reason = "下载内容不是有效图片或视频文件"
			}
			files[folder+"/"+note] = []byte(reason + "\n原始URL: " + matrixFailureSource(raw))
			items = append(items, matrixSummaryItem{Filename: note, Status: "failure", Error: reason})
			return
		}
		if msg, st := trackExportMediaBytes(totalBytes, len(body)); msg != "" {
			limitMsg, limitStatus = msg, st
			return
		}
		name := generate.Itoa(number) + "." + ext
		files[folder+"/"+name] = body
		items = append(items, matrixSummaryItem{Filename: name, Status: "success"})
		count++
	}
	for index, raw := range images {
		record(index+1, raw, false)
	}
	for index, raw := range videos {
		record(len(images)+index+1, raw, true)
	}
	if limitMsg != "" {
		return 0, nil, limitMsg, limitStatus
	}
	return count, items, "", 0
}

func exportMediaExt(raw string, video bool) string {
	if comma := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && comma > 0 {
		mimeType := strings.ToLower(raw[:comma])
		switch {
		case strings.Contains(mimeType, "png"):
			return "png"
		case strings.Contains(mimeType, "webp"):
			return "webp"
		case strings.Contains(mimeType, "gif"):
			return "gif"
		case strings.Contains(mimeType, "quicktime"):
			return "mov"
		case strings.Contains(mimeType, "webm"):
			return "webm"
		case strings.Contains(mimeType, "mp4"):
			return "mp4"
		}
	}
	if video {
		return "mp4"
	}
	return "jpg"
}

func writeExportReport(files map[string][]byte, items []matrixSummaryItem, succeeded int) {
	failed := len(items) - succeeded
	files["导出结果.txt"] = []byte("下载成功：" + generate.Itoa(succeeded) + " 项\n下载失败：" + generate.Itoa(failed) + " 项")
	if failed == 0 {
		return
	}
	summary, err := json.MarshalIndent(matrixSummary{Total: len(items), Succeeded: succeeded, Failed: failed, Items: items, Partial: true}, "", "  ")
	if err != nil {
		return
	}
	files["export-summary.json"] = summary
}

func exportNothingPacked(attempted int) (string, int) {
	if attempted == 0 {
		return "没有可打包的图片或视频素材", http.StatusBadRequest
	}
	return "所有媒体文件均未能下载，请检查文件地址后重试", http.StatusBadGateway
}

var exportUnsafe = regexp.MustCompile(`[\x00-\x1f\\/:*?"<>|]+`)
