package sales

import (
	"context"
	"database/sql"
	"encoding/json"
)

const StudioBGMCategory = "studio_bgm_asset"

type StudioVoice struct {
	Name, Audio, Prompt, VoiceID, Gender, Tags string
}

func UpdateStudioVoice(ctx context.Context, db *sql.DB, workspace, id string, v StudioVoice) (sql.Result, error) {
	return db.ExecContext(ctx, `UPDATE "AvatarVoice" SET "name"=?,"gender"=?,"tags"=?,"promptText"=?,"sampleAudioUrl"=?,"audioUrl"=?,"voiceId"=? WHERE "workspaceId"=? AND "id"=?`,
		v.Name, v.Gender, v.Tags, v.Prompt, v.Audio, v.Audio, v.VoiceID, workspace, id)
}

func ReadStudioVoice(ctx context.Context, db *sql.DB, workspace, id string) (value StudioVoice, err error) {
	err = db.QueryRowContext(ctx, `SELECT "name","gender",COALESCE("tags",'[]'),COALESCE("promptText",''),COALESCE("sampleAudioUrl",''),COALESCE("voiceId",'') FROM "AvatarVoice" WHERE "workspaceId"=? AND "id"=?`, workspace, id).Scan(&value.Name, &value.Gender, &value.Tags, &value.Prompt, &value.Audio, &value.VoiceID)
	return
}

func ReadStudioBGM(ctx context.Context, db *sql.DB, workspace, id string) (name, raw string, err error) {
	err = db.QueryRowContext(ctx, `SELECT "name","configJson" FROM "SalesProductionPreset" WHERE "workspaceId"=? AND "category"=? AND "id"=?`, workspace, StudioBGMCategory, id).Scan(&name, &raw)
	return
}

func UpdateStudioBGM(ctx context.Context, db *sql.DB, workspace, id, title, raw, at string) (sql.Result, error) {
	return db.ExecContext(ctx, `UPDATE "SalesProductionPreset" SET "name"=?,"configJson"=?,"updatedAt"=? WHERE "workspaceId"=? AND "category"=? AND "id"=?`, title, raw, at, workspace, StudioBGMCategory, id)
}

func DeleteStudioSound(ctx context.Context, db *sql.DB, workspace, id string) ([]string, bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	candidates := queryDeletedSoundAudioURLs(ctx, tx, workspace, id)
	voice, err := tx.ExecContext(ctx, `DELETE FROM "AvatarVoice" WHERE "workspaceId"=? AND "id"=?`, workspace, id)
	if err != nil {
		return nil, false, err
	}
	bgm, err := tx.ExecContext(ctx, `DELETE FROM "SalesProductionPreset" WHERE "workspaceId"=? AND "category"=? AND "id"=?`, workspace, StudioBGMCategory, id)
	if err != nil {
		return nil, false, err
	}
	voices, _ := voice.RowsAffected()
	bgms, _ := bgm.RowsAffected()
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return candidates, voices+bgms > 0, nil
}

func queryDeletedSoundAudioURLs(ctx context.Context, tx *sql.Tx, workspace, id string) []string {
	var candidates []string
	var sampleAudio, fullAudio string
	if tx.QueryRowContext(ctx, `SELECT COALESCE("sampleAudioUrl",''),COALESCE("audioUrl",'') FROM "AvatarVoice" WHERE "workspaceId"=? AND "id"=?`, workspace, id).Scan(&sampleAudio, &fullAudio) == nil {
		candidates = append(candidates, sampleAudio, fullAudio)
	}
	var raw string
	if tx.QueryRowContext(ctx, `SELECT "configJson" FROM "SalesProductionPreset" WHERE "workspaceId"=? AND "category"=? AND "id"=?`, workspace, StudioBGMCategory, id).Scan(&raw) == nil {
		var parsed map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			if audioURL, _ := parsed["audioUrl"].(string); audioURL != "" {
				candidates = append(candidates, audioURL)
			}
		}
	}
	return candidates
}
