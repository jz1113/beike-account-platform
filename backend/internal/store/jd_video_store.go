package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const jdVideoJobCols = `id, job_code, sku_pool_id, sku_id, org_id, slot_index, status, audio_mode, voice_pool_id, engine_used, keyframe_url, magi_ai_task_id, magi_upstream_id, raw_video_path, muxed_video_path, vtt_path, cover_path, duration_sec, title, voiceover_json, overlay_badges_json, timeline_prompt, recipe_json, content_id, error_msg, creator_id, creator_name, created_at, updated_at`

func scanJdVideoJob(scanner interface{ Scan(dest ...any) error }) (model.JdVideoJob, error) {
	var job model.JdVideoJob
	var voJSON, badgeJSON string
	err := scanner.Scan(
		&job.ID, &job.JobCode, &job.SkuPoolID, &job.SkuID, &job.OrgID, &job.SlotIndex,
		&job.Status, &job.AudioMode, &job.VoicePoolID, &job.EngineUsed, &job.KeyframeURL,
		&job.MagiAiTaskID, &job.MagiUpstreamID, &job.RawVideoPath, &job.MuxedVideoPath,
		&job.VttPath, &job.CoverPath, &job.DurationSec, &job.Title, &voJSON, &badgeJSON,
		&job.TimelinePrompt, &job.RecipeJSON, &job.ContentID, &job.ErrorMsg,
		&job.CreatorID, &job.CreatorName, &job.CreatedAt, &job.UpdatedAt,
	)
	if err != nil {
		return job, err
	}
	_ = json.Unmarshal([]byte(voJSON), &job.VoiceoverSegments)
	_ = json.Unmarshal([]byte(badgeJSON), &job.OverlayBadges)
	if job.VoiceoverSegments == nil {
		job.VoiceoverSegments = []model.JdVideoVoiceoverSegment{}
	}
	if job.OverlayBadges == nil {
		job.OverlayBadges = []string{}
	}
	return job, nil
}

// CreateJdVideoJob 创建单条京东种草视频流水线作业。
func (s *Store) CreateJdVideoJob(job model.JdVideoJob) (int64, error) {
	now := time.Now().UnixMilli()
	if job.CreatedAt <= 0 {
		job.CreatedAt = now
	}
	job.UpdatedAt = now
	if strings.TrimSpace(job.Status) == "" {
		job.Status = "PENDING"
	}
	if strings.TrimSpace(job.AudioMode) == "" {
		job.AudioMode = "voiceover"
	}
	if job.SlotIndex <= 0 {
		job.SlotIndex = 1
	}
	voB, _ := json.Marshal(job.VoiceoverSegments)
	badgeB, _ := json.Marshal(job.OverlayBadges)
	if strings.TrimSpace(job.RecipeJSON) == "" {
		job.RecipeJSON = "{}"
	}

	return s.db.InsertReturningID(`
		INSERT INTO jd_video_jobs (
			job_code, sku_pool_id, sku_id, org_id, slot_index, status, audio_mode,
			voice_pool_id, engine_used, keyframe_url, magi_ai_task_id, magi_upstream_id,
			raw_video_path, muxed_video_path, vtt_path, cover_path, duration_sec,
			title, voiceover_json, overlay_badges_json, timeline_prompt, recipe_json,
			content_id, error_msg, creator_id, creator_name, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		job.JobCode, job.SkuPoolID, job.SkuID, job.OrgID, job.SlotIndex, job.Status, job.AudioMode,
		job.VoicePoolID, job.EngineUsed, job.KeyframeURL, job.MagiAiTaskID, job.MagiUpstreamID,
		job.RawVideoPath, job.MuxedVideoPath, job.VttPath, job.CoverPath, job.DurationSec,
		job.Title, string(voB), string(badgeB), job.TimelinePrompt, job.RecipeJSON,
		job.ContentID, job.ErrorMsg, job.CreatorID, job.CreatorName, job.CreatedAt, job.UpdatedAt,
	)
}

// UpdateJdVideoJob 按 ID 更新视频流水线作业状态与各阶段产物指针。
func (s *Store) UpdateJdVideoJob(job model.JdVideoJob) error {
	job.UpdatedAt = time.Now().UnixMilli()
	voB, _ := json.Marshal(job.VoiceoverSegments)
	badgeB, _ := json.Marshal(job.OverlayBadges)
	if strings.TrimSpace(job.RecipeJSON) == "" {
		job.RecipeJSON = "{}"
	}
	_, err := s.db.Exec(`
		UPDATE jd_video_jobs
		SET status = ?, audio_mode = ?, voice_pool_id = ?, engine_used = ?,
		    keyframe_url = ?, magi_ai_task_id = ?, magi_upstream_id = ?,
		    raw_video_path = ?, muxed_video_path = ?, vtt_path = ?, cover_path = ?,
		    duration_sec = ?, title = ?, voiceover_json = ?, overlay_badges_json = ?,
		    timeline_prompt = ?, recipe_json = ?, content_id = ?, error_msg = ?, updated_at = ?
		WHERE id = ?`,
		job.Status, job.AudioMode, job.VoicePoolID, job.EngineUsed,
		job.KeyframeURL, job.MagiAiTaskID, job.MagiUpstreamID,
		job.RawVideoPath, job.MuxedVideoPath, job.VttPath, job.CoverPath,
		job.DurationSec, job.Title, string(voB), string(badgeB),
		job.TimelinePrompt, job.RecipeJSON, job.ContentID, job.ErrorMsg, job.UpdatedAt,
		job.ID,
	)
	return err
}

// GetJdVideoJob 按主键查询视频生成作业。
func (s *Store) GetJdVideoJob(id int64) (*model.JdVideoJob, error) {
	row := s.db.QueryRow(`SELECT `+jdVideoJobCols+` FROM jd_video_jobs WHERE id = ?`, id)
	job, err := scanJdVideoJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &job, nil
}

// GetJdVideoJobByContentID 按关联成片 content_id 查询最新一条视频生产作业。
func (s *Store) GetJdVideoJobByContentID(contentID int64) (*model.JdVideoJob, error) {
	if contentID <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+jdVideoJobCols+` FROM jd_video_jobs WHERE content_id = ? ORDER BY id DESC LIMIT 1`, contentID)
	job, err := scanJdVideoJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &job, nil
}

// ListJdVideoJobs 查询机构或指定 SKU 的视频流水线作业列表。
func (s *Store) ListJdVideoJobs(orgID, skuPoolID int64, status string, limit int) ([]model.JdVideoJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	conds := []string{"1=1"}
	args := make([]any, 0, 4)
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if skuPoolID > 0 {
		conds = append(conds, "sku_pool_id = ?")
		args = append(args, skuPoolID)
	}
	if st := strings.TrimSpace(status); st != "" && st != "ALL" {
		conds = append(conds, "status = ?")
		args = append(args, st)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT `+jdVideoJobCols+` FROM jd_video_jobs WHERE `+strings.Join(conds, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdVideoJob, 0)
	for rows.Next() {
		job, sErr := scanJdVideoJob(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

// ListUsedVideoVoiceIDsForSku 查询同一 SKU 历史已用过的音色槽位 ID，供 5 槽位防撞声轮转。
func (s *Store) ListUsedVideoVoiceIDsForSku(orgID int64, skuID string, excludeJobID int64) []string {
	normSKU := NormalizeJdSkuID(skuID)
	if normSKU == "" {
		return nil
	}
	conds := []string{"sku_id = ?", "voice_pool_id <> ''", "status <> 'FAILED'"}
	args := []any{normSKU}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if excludeJobID > 0 {
		conds = append(conds, "id <> ?")
		args = append(args, excludeJobID)
	}
	rows, err := s.db.Query(`SELECT DISTINCT voice_pool_id FROM jd_video_jobs WHERE `+strings.Join(conds, " AND "), args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var vid string
		if rows.Scan(&vid) == nil && strings.TrimSpace(vid) != "" {
			out = append(out, strings.TrimSpace(vid))
		}
	}
	return out
}

// ListActiveJdVideoJobsForSku 查询指定 SKU 当前处于中间态（非 SUCCEEDED/FAILED）的活跃视频任务。
func (s *Store) ListActiveJdVideoJobsForSku(skuPoolID int64) ([]model.JdVideoJob, error) {
	if skuPoolID <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(
		`SELECT `+jdVideoJobCols+` FROM jd_video_jobs WHERE sku_pool_id = ? AND status IN ('PENDING', 'KEYFRAME_RUNNING', 'MAGI_SUBMITTED', 'RAW_VIDEO_READY', 'AUDIO_MUXING') ORDER BY id DESC`,
		skuPoolID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.JdVideoJob, 0)
	for rows.Next() {
		job, sErr := scanJdVideoJob(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

// FailZombieJdVideoJobs 将无活跃协程托管的重启遗留中间态视频任务标记为 FAILED，释放槽位并允许断点续跑。
func (s *Store) FailZombieJdVideoJobs(activeJobIDs []int64, reason string) (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	msg := strings.TrimSpace(reason)
	if msg == "" {
		msg = "服务重启或任务意外中断，可通过断点续跑继续完成（已保留上游任务号不重复扣费）"
	}
	now := time.Now().UnixMilli()
	args := []any{msg, now}
	notInClause := ""
	if len(activeJobIDs) > 0 {
		placeholders := make([]string, 0, len(activeJobIDs))
		for _, id := range activeJobIDs {
			if id > 0 {
				placeholders = append(placeholders, "?")
				args = append(args, id)
			}
		}
		if len(placeholders) > 0 {
			notInClause = fmt.Sprintf(" AND id NOT IN (%s)", strings.Join(placeholders, ","))
		}
	}
	query := `
		UPDATE jd_video_jobs
		SET status = 'FAILED',
		    error_msg = CASE WHEN TRIM(error_msg) = '' THEN ? ELSE error_msg END,
		    updated_at = ?
		WHERE status IN ('PENDING', 'KEYFRAME_RUNNING', 'MAGI_SUBMITTED', 'RAW_VIDEO_READY', 'AUDIO_MUXING')` + notInClause
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
