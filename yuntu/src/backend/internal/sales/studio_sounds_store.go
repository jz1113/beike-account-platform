package sales

import (
	"beike.local/cloud/src/backend/internal/platform/media"

	"context"
	"database/sql"
	"encoding/json"
	"strings"

	dbsales "beike.local/cloud/src/backend/internal/platform/database/sales"
)

const customBgmPresetCategory = dbsales.StudioBGMCategory

type studioVoiceRow = dbsales.StudioVoice

// Keep SQL result inspection in the store while preserving separate write and
// affected-row error handling in the application.
type studioSoundWrite struct{ result sql.Result }

func (w studioSoundWrite) affected() (int64, error) {
	return w.result.RowsAffected()
}

func (s salesStore) readStudioVoice(ctx context.Context, workspace, id string) (studioVoiceRow, error) {
	return dbsales.ReadStudioVoice(ctx, s.db, workspace, id)
}

func (s salesStore) updateStudioVoice(ctx context.Context, workspace, id string, voice studioVoiceRow) (studioSoundWrite, error) {
	result, err := dbsales.UpdateStudioVoice(ctx, s.db, workspace, id, voice)
	return studioSoundWrite{result}, err
}

func (s salesStore) readStudioBgmPreset(ctx context.Context, workspace, id string) (string, string, error) {
	return dbsales.ReadStudioBGM(ctx, s.db, workspace, id)
}

func (s salesStore) updateStudioBgm(ctx context.Context, workspace, id, title, raw, now string) (studioSoundWrite, error) {
	result, err := dbsales.UpdateStudioBGM(ctx, s.db, workspace, id, title, raw, now)
	return studioSoundWrite{result}, err
}

func (s salesStore) deleteStudioSound(ctx context.Context, workspace, id string) ([]string, bool, error) {
	return dbsales.DeleteStudioSound(ctx, s.db, workspace, id)
}

func (s salesStore) queryStudioBgms(ctx context.Context, workspace string) ([]studioBgm, error) {
	out := []studioBgm{}
	rows, err := s.db.QueryContext(ctx, `SELECT "id","name","configJson" FROM "SalesProductionPreset" WHERE "workspaceId"=? AND "category"=? ORDER BY "updatedAt" DESC`, workspace, customBgmPresetCategory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, raw string
		if err := rows.Scan(&id, &name, &raw); err != nil {
			return nil, err
		}
		if strings.TrimSpace(name) == "" {
			continue
		}
		var cfg map[string]any
		_ = json.Unmarshal([]byte(raw), &cfg)
		audioURL, _ := cfg["audioUrl"].(string)
		if strings.TrimSpace(audioURL) == "" {
			continue
		}
		desc, _ := cfg["description"].(string)
		license, _ := cfg["license"].(string)
		if strings.TrimSpace(license) == "" {
			license = "自有上传配乐"
		}
		bpm := 100
		if num, ok := cfg["bpm"].(float64); ok && num >= 30 && num <= 240 {
			bpm = int(num)
		}
		dur := 15.0
		if num, ok := cfg["durationSec"].(float64); ok && num >= 1 {
			dur = num
		}
		moodTags := []string{"BGM"}
		if list, ok := cfg["moodTags"].([]any); ok {
			parsed := []string{}
			for _, v := range list {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					parsed = append(parsed, strings.TrimSpace(s))
				}
			}
			moodTags = parsed
		}
		out = append(out, studioBgm{
			ID:                 id,
			Title:              strings.TrimSpace(name),
			Description:        strings.TrimSpace(desc),
			MoodTags:           moodTags,
			BPM:                bpm,
			DurationSec:        dur,
			SuitableCategories: []string{"fashion", "beauty", "home", "food", "tech", "other"},
			License:            license,
			AudioURL:           strings.TrimSpace(audioURL),
			Source:             "custom_bgm",
			Editable:           true,
		})
	}
	return out, rows.Err()
}

func (s salesStore) isStudioAudioFileReferenced(ctx context.Context, workspace, targetPath string) bool {
	voiceRows, err := s.db.QueryContext(ctx, `SELECT COALESCE("sampleAudioUrl",''),COALESCE("audioUrl",'') FROM "AvatarVoice" WHERE "workspaceId"=?`, workspace)
	if err != nil {
		return true
	}
	defer voiceRows.Close()
	for voiceRows.Next() {
		var sampleAudio, fullAudio string
		if voiceRows.Scan(&sampleAudio, &fullAudio) != nil {
			return true
		}
		for _, candidate := range []string{sampleAudio, fullAudio} {
			if p, pErr := media.WorkspaceAudioFile(ctx, candidate, workspace); pErr == nil && p == targetPath {
				return true
			}
		}
	}
	presetRows, err := s.db.QueryContext(ctx, `SELECT "configJson" FROM "SalesProductionPreset" WHERE "workspaceId"=? AND "category"=?`, workspace, customBgmPresetCategory)
	if err != nil {
		return true
	}
	defer presetRows.Close()
	for presetRows.Next() {
		var raw string
		if presetRows.Scan(&raw) != nil {
			return true
		}
		var parsed map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			audioURL, _ := parsed["audioUrl"].(string)
			if p, pErr := media.WorkspaceAudioFile(ctx, audioURL, workspace); pErr == nil && p == targetPath {
				return true
			}
		}
	}
	return false
}
