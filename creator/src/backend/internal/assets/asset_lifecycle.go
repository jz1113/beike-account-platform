package assets

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/storage"

	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func assetTasksHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store, err := openAssetStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "获取任务失败"})
			return
		}
		defer store.close()
		if id := r.URL.Query().Get("id"); id != "" {
			task, ok, err := store.findTask(r.Context(), httpx.WorkspaceFrom(r), id)
			if err != nil {
				httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "获取任务失败"})
				return
			}
			if !ok {
				httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "任务不存在"})
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "task": task})
			return
		}
		page := boundedInt(httpx.QueryInt(r, "page", 1), 1, 1_000_000)
		pageSize := boundedInt(httpx.QueryInt(r, "pageSize", 100), 1, 200)
		total, tasks, err := store.listTasks(r.Context(), httpx.WorkspaceFrom(r), assetTaskQuery{
			ProductID: r.URL.Query().Get("productId"),
			Status:    r.URL.Query().Get("status"),
			Search:    r.URL.Query().Get("search"),
			Detail:    r.URL.Query().Get("detail") == "true" || r.URL.Query().Get("detail") == "1",
			Page:      page,
			PageSize:  pageSize,
		})
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "获取任务失败"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "page": page, "pageSize": pageSize, "total": total, "tasks": tasks})
	}
}

func boundedInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// CleanupAssistantMedia removes expired assistant attachments under the storage root.
func CleanupAssistantMedia(root string, now time.Time) {
	directories := []string{filepath.Join(root, "assistant-attachments")}
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if entry.IsDir() {
			directories = append(directories, filepath.Join(root, entry.Name(), "assistant-attachments"))
		}
	}
	for _, directory := range directories {
		files, _ := os.ReadDir(directory)
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			match := attachmentExpiryPattern.FindStringSubmatch("assistant-attachments/" + file.Name())
			if match == nil {
				continue
			}
			expires, err := strconv.ParseInt(match[1], 10, 64)
			if err != nil || expires > now.UnixMilli() {
				continue
			}
			_ = os.Remove(filepath.Join(directory, file.Name()))
		}
	}
}

func Upload(cfg config.Config) http.Handler      { return storageUploadHandler(cfg) }
func TestStorage(cfg config.Config) http.Handler { return storageTestHandler(cfg) }
func Migrate(cfg config.Config) http.Handler     { return storageMigrateHandler(cfg) }
func Tasks(cfg config.Config) http.Handler       { return assetTasksHandler(cfg) }
func DeleteTasks(cfg config.Config) http.Handler { return assetTasksDeleteHandler(cfg) }
func Storage(cfg config.Config) http.Handler     { return storageHandler(cfg) }

func assetTasksDeleteHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil || len(body) > 1<<20 {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "操作失败，请稍后重试"})
			return
		}
		object := map[string]any{}
		if len(strings.TrimSpace(string(body))) > 0 && json.Unmarshal(body, &object) != nil {
			object = map[string]any{}
		}
		if target, ok := object["expiredImage"]; ok {
			removeExpiredImageResponse(w, r, cfg, target)
			return
		}
		clearAll := r.URL.Query().Get("clearAll") == "true" || object["clearAll"] == true
		clearFailed := r.URL.Query().Get("clearFailed") == "true" || object["clearFailed"] == true
		if clearAll && !taskAdminAuthorized(r, cfg) {
			httpx.WriteJSON(w, http.StatusForbidden, map[string]any{"success": false, "error": "clearAll requires admin token"})
			return
		}
		selection := assetTaskRemovalSelection{All: clearAll, Failed: !clearAll && clearFailed}
		if !selection.All && !selection.Failed {
			selection.IDs = uniqueTaskValues(r.URL.Query().Get("id"), r.URL.Query().Get("ids"), object["id"], object["ids"])
			selection.RecordIDs = uniqueTaskValues("", "", nil, object["recordIds"])
			selection.URLs = uniqueTaskValues(r.URL.Query().Get("url"), r.URL.Query().Get("urls"), object["url"], object["urls"])
			if len(selection.IDs) == 0 && len(selection.RecordIDs) == 0 && len(selection.URLs) == 0 {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少待删除的任务 ID 或 URL"})
				return
			}
		}
		store, err := openAssetStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "操作失败，请稍后重试"})
			return
		}
		defer store.close()
		result, err := store.removeTasks(r.Context(), httpx.WorkspaceFrom(r), selection, stringList(object["protectUrls"]), storage.MediaReviewQueue(cfg.MediaReviewRoot(), httpx.WorkspaceFrom(r)), cfg.Production())
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "操作失败，请稍后重试"})
			return
		}
		payload := map[string]any{"success": true, "count": result.Count, "mediaCleanup": result.MediaCleanup}
		if result.Warning != "" {
			payload["warning"] = result.Warning
		}
		httpx.WriteJSON(w, http.StatusOK, payload)
	}
}

func removeExpiredImageResponse(w http.ResponseWriter, r *http.Request, cfg config.Config, target any) {
	fields, _ := target.(map[string]any)
	id, _ := fields["id"].(string)
	source, _ := fields["resultUrl"].(string)
	if id == "" || len(id) > 512 || source == "" || len(source) > 16384 {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少有效的图片记录或原图地址"})
		return
	}
	store, err := openAssetStore(cfg)
	var count int64
	if err == nil {
		defer store.close()
		count, err = store.verifyExpiredImage(r.Context(), cfg, httpx.WorkspaceFrom(r), id, source)
	}
	if err != nil {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "检查过期图片失败"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "count": count, "mediaCleanup": map[string]int{"deleted": 0, "errors": 0, "skipped": 0, "deferred": 0}})
}

func taskAdminAuthorized(r *http.Request, cfg config.Config) bool {
	if cfg.Enterprise != nil {
		ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r)
		return err == nil && ent != nil && ent.YuntuEnabled && strings.EqualFold(ent.Role, "admin")
	}
	if !cfg.Production() {
		return true
	}
	return httpx.TokenMatches(httpx.RequestToken(r), cfg.AdminToken)
}

func uniqueTaskValues(single, csv string, bodySingle, bodyMany any) []string {
	values := []string{}
	seen := map[string]struct{}{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	add(single)
	for _, part := range strings.Split(csv, ",") {
		add(part)
	}
	if text, ok := bodySingle.(string); ok {
		add(text)
	}
	for _, item := range stringList(bodyMany) {
		add(item)
	}
	return values
}

func stringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	values := []string{}
	for _, item := range list {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}
	return values
}

// CleanupTempReceipts 清理超过 24 小时的视频延长临时源文件目录，避免小磁盘服务器空间占满。
func CleanupTempReceipts(cfg config.Config, now time.Time) int64 {
	dataDir := cfg.DataDir()
	if dataDir == "" && cfg.Root != "" {
		dataDir = filepath.Join(cfg.Root, ".local")
	}
	if dataDir == "" {
		return 0
	}
	extRoot := filepath.Join(dataDir, "submission-receipts", "video-extension")
	entries, err := os.ReadDir(extRoot)
	if err != nil {
		return 0
	}
	cutoff := now.Add(-24 * time.Hour)
	var removed int64
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(extRoot, entry.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		expired := true
		for _, file := range files {
			info, err := file.Info()
			if err != nil || info.ModTime().After(cutoff) {
				expired = false
				break
			}
		}
		if expired {
			if err := os.RemoveAll(dir); err == nil {
				removed++
			}
		}
	}
	return removed
}
