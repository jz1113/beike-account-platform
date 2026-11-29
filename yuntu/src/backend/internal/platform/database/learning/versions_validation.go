package learning

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

// Compare actual, explicitly rated outputs, never a model's self-assessment.
// Pair keys contain product images, reference hash, model and generation settings.
func Validate(version Version, feedback []Feedback) Validation {
	result := Validation{Reason: "需要至少 3 款商品，以相同商品图和生成设置完成新旧技能的实际成图评分对照"}
	holdouts := map[string]bool{}
	for _, s := range version.Manifest.Samples {
		if s.Role == "holdout" || s.Role == "training" {
			holdouts[s.ID] = true
		}
	}
	baseline := map[string]Feedback{}
	candidate := map[string]Feedback{}
	for _, f := range feedback {
		skillOnly := version.FolderID != "" && f.GroupID == "skill:"+version.FolderID
		if (!holdouts[f.GroupID] && !skillOnly) || !validScores(f.Scores) || f.ComparisonKey == "" {
			continue
		}
		if f.VersionID == version.ParentVersionID {
			baseline[f.ComparisonKey] = f
		}
		if f.VersionID == version.ID {
			candidate[f.ComparisonKey] = f
		}
	}
	totals := map[string]int{}
	products := map[string]bool{}
	acceptedOld, acceptedNew := 0, 0
	keys := []string{}
	for key := range candidate {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		next := candidate[key]
		old, ok := baseline[key]
		if !ok || old.GroupID != next.GroupID {
			continue
		}
		result.Pairs++
		products[strings.SplitN(key, ":", 2)[0]] = true
		if old.Decision == "accepted" {
			acceptedOld++
		}
		if next.Decision == "accepted" {
			acceptedNew++
		}
		for _, metric := range []string{"productFidelity", "composition", "aesthetic", "consistency"} {
			totals[metric] += next.Scores[metric] - old.Scores[metric]
		}
		if next.Decision != "accepted" || next.Scores["productFidelity"] < 80 || next.Scores["composition"] < 70 || next.Scores["aesthetic"] < 70 || next.Scores["consistency"] < 70 {
			result.Reason = "候选成图存在未采用结果或未达到商品保真/构图/真实感/一致性评分要求"
			return result
		}
	}
	result.Products = len(products)
	if result.Products < 3 {
		return result
	}
	for _, metric := range []string{"productFidelity", "composition", "aesthetic", "consistency"} {
		if totals[metric] < 0 {
			result.Reason = "候选在实际对照中有评分维度退步，暂不升级"
			return result
		}
	}
	improvement := acceptedNew > acceptedOld
	for _, delta := range totals {
		if delta > 0 {
			improvement = true
		}
	}
	if !improvement {
		result.Reason = "对照尚未显示优于生产版，保留当前版本"
		return result
	}
	result.Passed = true
	result.Reason = "至少 3 款商品的实际成图对照通过，各维度无退步且存在提升"
	return result
}
func validScores(scores map[string]int) bool {
	if len(scores) != 4 {
		return false
	}
	for _, key := range []string{"productFidelity", "composition", "aesthetic", "consistency"} {
		value, ok := scores[key]
		if !ok || value < 0 || value > 100 {
			return false
		}
	}
	return true
}

// Held-out images, observations and feedback never enter rule-writing prompts.
func TrainingFeedback(dataset Dataset, feedback []Feedback) []Feedback {
	allowed := map[string]bool{}
	if dataset.Folder.ID != "" {
		allowed["skill:"+dataset.Folder.ID] = true
	}
	for _, s := range dataset.Samples {
		if s.Role == "training" {
			allowed[s.ID] = true
		}
	}
	result := []Feedback{}
	for _, f := range feedback {
		if allowed[f.GroupID] {
			result = append(result, f)
		}
	}
	return result
}

func ReadScope(ctx context.Context, db *sql.DB, workspace, folder string) (Scope, error) {
	s := Scope{FolderID: folder, MinSamples: 1}
	err := db.QueryRowContext(ctx, `SELECT "autoAnalyze","autoPublish","minSamples","activeVersionId","trialVersionId","comparisonVersionId","revision","runningToken","runningAt","progress","lastAttempt","error" FROM "CategorySkillScope" WHERE "workspaceId"=? AND "folderId"=?`, workspace, folder).Scan(&s.AutoAnalyze, &s.AutoPublish, &s.MinSamples, &s.ActiveVersionID, &s.TrialVersionID, &s.ComparisonVersionID, &s.Revision, &s.RunningToken, &s.RunningAt, &s.Progress, &s.LastAttempt, &s.Error)
	if err == sql.ErrNoRows {
		return s, nil
	}
	return s, err
}

func EnsureScope(ctx context.Context, db *sql.DB, workspace, folder string) error {
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO "CategorySkillScope" ("workspaceId","folderId","minSamples") VALUES (?,?,1)`, workspace, folder)
	return err
}
func Configure(ctx context.Context, db *sql.DB, workspace, folder string, revision, min int, analyze, publish bool) error {
	if min < 1 || min > 30 {
		return errors.New("整体提炼阈值应在 1–30 套之间")
	}
	if err := EnsureScope(ctx, db, workspace, folder); err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, `UPDATE "CategorySkillScope" SET "autoAnalyze"=?,"autoPublish"=?,"minSamples"=?,"revision"="revision"+1 WHERE "workspaceId"=? AND "folderId"=? AND "revision"=? AND "runningToken"=''`, analyze, publish, min, workspace, folder, revision)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return nil
}
func BeginRun(ctx context.Context, db *sql.DB, workspace, folder, fingerprint string, force bool) (string, error) {
	if err := EnsureScope(ctx, db, workspace, folder); err != nil {
		return "", err
	}
	token := ID()
	result, err := db.ExecContext(ctx, `UPDATE "CategorySkillScope" SET "runningToken"=?,"runningAt"=?,"lastAttempt"=?,"progress"=0,"error"='' WHERE "workspaceId"=? AND "folderId"=? AND ("runningToken"='' OR "runningAt"<?) AND (? OR "lastAttempt"<>?)`, token, now(), fingerprint, workspace, folder, time.Now().Add(-30*time.Minute).UTC().Format(time.RFC3339Nano), force, fingerprint)
	if err != nil {
		return "", err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "", ErrConflict
	}
	return token, nil
}
func FinishRun(ctx context.Context, db *sql.DB, workspace, folder, token, message string) error {
	_, err := db.ExecContext(ctx, `UPDATE "CategorySkillScope" SET "runningToken"='',"error"=? WHERE "workspaceId"=? AND "folderId"=? AND "runningToken"=?`, message, workspace, folder, token)
	return err
}
func Progress(ctx context.Context, db *sql.DB, workspace, folder, token string, n int) error {
	result, err := db.ExecContext(ctx, `UPDATE "CategorySkillScope" SET "progress"=?,"runningAt"=? WHERE "workspaceId"=? AND "folderId"=? AND "runningToken"=?`, n, now(), workspace, folder, token)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return ErrConflict
	}
	return nil
}

func Observation(ctx context.Context, db *sql.DB, workspace, folder string, sample Sample) (json.RawMessage, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT "observationJson" FROM "CategorySkillObservation" WHERE "workspaceId"=? AND "folderId"=? AND "groupId"=? AND "fingerprint"=?`, workspace, folder, sample.ID, observationKey(sample)).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return json.RawMessage(raw), err
}
func SaveObservation(ctx context.Context, db *sql.DB, workspace, folder, model string, sample Sample, raw json.RawMessage) error {
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO "CategorySkillObservation" ("workspaceId","folderId","groupId","fingerprint","observationJson","model","createdAt") VALUES (?,?,?,?,?,?,?) ON CONFLICT ("workspaceId","folderId","groupId","fingerprint") DO UPDATE SET "observationJson"=excluded."observationJson","model"=excluded."model","createdAt"=excluded."createdAt"`, workspace, folder, sample.ID, observationKey(sample), string(raw), model, now())
	return err
}
func SaveRoles(ctx context.Context, db *sql.DB, workspace, folder string, samples []Sample) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	entries := []Sample{}
	for _, s := range samples {
		entries = append(entries, s, Sample{ID: sampleSourceRole(s), Role: s.Role})
	}
	for _, s := range entries {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO "CategorySkillSampleRole" ("workspaceId","folderId","groupId","role") VALUES (?,?,?,?)`, workspace, folder, s.ID, s.Role); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func Log(ctx context.Context, db *sql.DB, workspace, folder, version, kind, detail string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO "CategorySkillEvent" ("id","workspaceId","folderId","versionId","eventType","detail","createdAt") VALUES (?,?,?,?,?,?,?)`, ID(), workspace, folder, version, kind, detail, now())
	return err
}
func Events(ctx context.Context, db *sql.DB, workspace, folder string) ([]Event, error) {
	rows, err := db.QueryContext(ctx, `SELECT "id","versionId","eventType","detail","createdAt" FROM "CategorySkillEvent" WHERE "workspaceId"=? AND "folderId"=? ORDER BY "createdAt" DESC LIMIT 30`, workspace, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Event{}
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.VersionID, &event.Type, &event.Detail, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func observationKey(sample Sample) string {
	if sample.ObservationKey != "" {
		return Hash([]string{sample.Fingerprint, sample.ObservationKey})
	}
	return sample.Fingerprint
}
