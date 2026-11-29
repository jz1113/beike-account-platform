package library

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

const deconstructBodyLimit = 84_000_000

func deconstructJobsPostHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, deconstructBodyLimit+1))
		if err != nil || len(body) == 0 || len(body) > deconstructBodyLimit {
			writeJobError(w, http.StatusRequestEntityTooLarge, "本批图集数据过大，请减少图集数量", "job_body_too_large")
			return
		}
		if !json.Valid(body) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求数据格式异常"})
			return
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(body, &payload) != nil || payload == nil {
			writeJobError(w, http.StatusBadRequest, "后台反推参数无效", "invalid_job_submission")
			return
		}
		rawAction, hasAction := payload["action"]
		if !hasAction {
			writeJobError(w, http.StatusGone, "后台反推已停止接收新任务", "job_submission_retired")
			return
		}
		var action, jobID string
		if json.Unmarshal(rawAction, &action) != nil || action != "stop" ||
			json.Unmarshal(payload["jobId"], &jobID) != nil ||
			strings.TrimSpace(jobID) == "" || len(strings.TrimSpace(jobID)) > 160 {
			writeJobError(w, http.StatusBadRequest, "停止任务参数无效", "invalid_job_stop")
			return
		}
		stopDeconstructJobs(cfg, w, r, jobID)
	}
}

func writeJobError(w http.ResponseWriter, status int, message string, code string) {
	httpx.WriteJSON(w, status, map[string]any{"success": false, "error": message, "code": code})
}

func deconstructJobsHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		jobID := r.URL.Query().Get("jobId")
		if len(jobID) > 160 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "任务 ID 无效"})
			return
		}
		store, err := openLibraryStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "读取后台反推任务失败"})
			return
		}
		defer store.close()
		if jobID == "" {
			jobs, err := store.listDeconstructJobs(r.Context(), httpx.WorkspaceFrom(r), jobStorageRoot(cfg))
			if err != nil {
				httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "读取后台反推任务失败"})
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "jobs": jobs})
			return
		}
		job, ok, err := store.deconstructJob(r.Context(), httpx.WorkspaceFrom(r), jobStorageRoot(cfg), jobID)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "读取后台反推任务失败"})
			return
		}
		if !ok {
			httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "后台反推任务不存在"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "job": job})
	}
}

func jobStorageRoot(cfg config.Config) string {
	return cfg.StorageRoot()
}
