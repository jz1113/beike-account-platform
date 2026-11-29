package library

import (
	"net/http"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func stopDeconstructJobs(cfg config.Config, w http.ResponseWriter, r *http.Request, jobID string) {
	store, err := openLibraryStore(cfg)
	if err != nil {
		writeJobError(w, http.StatusInternalServerError, "后台反推提交失败", "internal_error")
		return
	}
	defer store.close()
	if err := store.stopDeconstructJob(r.Context(), httpx.WorkspaceFrom(r), jobID); err == errJobMissing {
		writeJobError(w, http.StatusNotFound, "后台反推任务不存在", "job_not_found")
		return
	} else if err != nil {
		writeJobError(w, http.StatusInternalServerError, "后台反推提交失败", "internal_error")
		return
	}
	job, _, err := store.deconstructJob(r.Context(), httpx.WorkspaceFrom(r), jobStorageRoot(cfg), jobID)
	if err != nil {
		writeJobError(w, http.StatusInternalServerError, "后台反推提交失败", "internal_error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "job": job})
}
