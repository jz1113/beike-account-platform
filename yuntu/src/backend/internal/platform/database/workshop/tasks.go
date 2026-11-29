package workshop

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"unicode/utf16"

	"beike.local/cloud/src/backend/internal/platform/database"
)

const promptSummaryLength = 120

type TaskQuery struct {
	ProductID string
	Status    string
	Search    string
	Detail    bool
	Page      int
	PageSize  int
}

func ListImageTasks(ctx context.Context, db *sql.DB, workspace string, query TaskQuery) (int, []map[string]any, error) {
	where := []string{`t."workspaceId" = ?`, `t."historyRemoved" = 0`, `(t."expiredHistoryUrl" IS NULL OR t."expiredHistoryUrl" IS NOT t."resultUrl")`}
	args := []any{workspace}
	if query.ProductID != "" {
		where = append(where, `t."productId" = ?`)
		args = append(args, query.ProductID)
	}
	if query.Status != "" && query.Status != "all" {
		where = append(where, `t."status" = ?`)
		args = append(args, query.Status)
	}
	if query.Search != "" {
		where = append(where, `t."prompt" LIKE ? ESCAPE '\'`)
		args = append(args, "%"+database.EscapeLike(query.Search)+"%")
	}
	filter := strings.Join(where, " AND ")
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "ImageTask" t WHERE `+filter, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT t."id", t."taskId", t."prompt", t."model", t."mediaType", t."size", t."quality", t."status", t."resultUrl", t."failReason", t."createdAt", t."canvasProjectId",
		       p."id", p."title", p."picUrl", p."platform"
		FROM "ImageTask" t
		LEFT JOIN "Product" p ON p."id" = t."productId" AND p."workspaceId" = t."workspaceId"
		WHERE `+filter+`
		ORDER BY t."createdAt" DESC
		LIMIT ? OFFSET ?`, append(append([]any{}, args...), query.PageSize, (query.Page-1)*query.PageSize)...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	tasks, err := scanTasks(rows, query.Detail)
	if err != nil {
		return 0, nil, err
	}
	return total, tasks, rows.Err()
}

func FindImageTask(ctx context.Context, db *sql.DB, workspace, id string) (map[string]any, bool, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT t."id", t."taskId", t."prompt", t."model", t."mediaType", t."size", t."quality", t."status", t."resultUrl", t."failReason", t."createdAt", t."canvasProjectId",
		       p."id", p."title", p."picUrl", p."platform"
		FROM "ImageTask" t
		LEFT JOIN "Product" p ON p."id" = t."productId" AND p."workspaceId" = t."workspaceId"
		WHERE t."workspaceId" = ? AND t."historyRemoved" = 0 AND (t."expiredHistoryUrl" IS NULL OR t."expiredHistoryUrl" IS NOT t."resultUrl")
		  AND (t."id" = ? OR (t."taskId" = ? AND (
		    SELECT COUNT(*) FROM "ImageTask" candidate WHERE candidate."workspaceId" = t."workspaceId" AND candidate."historyRemoved" = 0 AND candidate."taskId" = t."taskId"
		  ) = 1))
		ORDER BY (t."id" = ?) DESC LIMIT 1`, workspace, id, id, id)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	tasks, err := scanTasks(rows, true)
	if err != nil {
		return nil, false, err
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(tasks) == 0 {
		return nil, false, nil
	}
	return tasks[0], true, nil
}

func scanTasks(rows *sql.Rows, detail bool) ([]map[string]any, error) {
	tasks := []map[string]any{}
	for rows.Next() {
		var id, prompt, status, createdAt string
		var taskID, model, mediaType, size, quality, resultURL, failReason sql.NullString
		var canvasProjectID, productID, productTitle, productPic, platform sql.NullString
		if err := rows.Scan(&id, &taskID, &prompt, &model, &mediaType, &size, &quality, &status, &resultURL, &failReason, &createdAt, &canvasProjectID, &productID, &productTitle, &productPic, &platform); err != nil {
			return nil, err
		}
		reason := database.NullText(failReason)
		if !detail {
			if text, ok := reason.(string); ok && text != "" {
				reason = truncateJS(text)
			} else {
				reason = nil
			}
		}
		var product any
		if productID.Valid {
			product = map[string]any{"id": productID.String, "title": database.NullText(productTitle), "picUrl": database.NullText(productPic), "platform": database.NullText(platform)}
		}
		tasks = append(tasks, map[string]any{
			"id": id, "taskId": database.NullText(taskID), "prompt": prompt, "promptSnippet": truncateJS(prompt),
			"model": database.NullText(model), "mediaType": database.NullText(mediaType), "size": database.NullText(size), "quality": database.NullText(quality),
			"status": status, "resultUrl": database.NullText(resultURL), "failReason": reason,
			"canvasProjectId": database.NullText(canvasProjectID), "createdAt": database.FormatSQLiteTime(createdAt), "product": product,
		})
	}
	return tasks, nil
}

func truncateJS(value string) string {
	units := utf16.Encode([]rune(value))
	if len(units) <= promptSummaryLength {
		return value
	}
	return string(utf16.Decode(units[:promptSummaryLength])) + "…"
}

type TaskRemoval struct {
	Count        int          `json:"count"`
	MediaCleanup MediaCleanup `json:"mediaCleanup"`
	Warning      string       `json:"warning,omitempty"`
}

type MediaCleanup struct {
	Deleted  int `json:"deleted"`
	Errors   int `json:"errors"`
	Skipped  int `json:"skipped"`
	Deferred int `json:"deferred"`
}

type TaskRemovalSelection struct {
	All       bool
	Failed    bool
	IDs       []string
	RecordIDs []string
	URLs      []string
}

func RemoveImageTasks(ctx context.Context, db *sql.DB, workspace string, selection TaskRemovalSelection, protect []string, queue func([]string, []string) error, production bool) (TaskRemoval, error) {
	records, err := selectImageTasks(ctx, db, workspace, selection)
	if err != nil {
		return TaskRemoval{}, err
	}
	if len(records) == 0 {
		return TaskRemoval{MediaCleanup: MediaCleanup{}}, nil
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.id)
	}
	count, err := deleteImageTasks(ctx, db, workspace, ids)
	if err != nil || count == 0 {
		return TaskRemoval{}, err
	}
	referenced, err := referencedResultURLs(ctx, db, workspace, resultURLs(records))
	if err != nil {
		return TaskRemoval{}, err
	}
	cleanup, warning := queueTaskMedia(records, protect, referenced, queue, workspace, production)
	return TaskRemoval{Count: int(count), MediaCleanup: cleanup, Warning: warning}, nil
}

type imageTaskRecord struct {
	id, resultURL string
}

func selectImageTasks(ctx context.Context, db *sql.DB, workspace string, selection TaskRemovalSelection) ([]imageTaskRecord, error) {
	query := `SELECT "id", "resultUrl" FROM "ImageTask" WHERE "workspaceId" = ? AND "historyRemoved" = 0`
	args := []any{workspace}
	switch {
	case selection.All:
	case selection.Failed:
		query += ` AND "status" = 'FAILURE'`
	default:
		clauses := []string{}
		// A record explicitly selected in the UI stays exact even on a retry after deletion.
		records := make(map[string]bool, len(selection.RecordIDs))
		for _, id := range selection.RecordIDs {
			records[id] = true
		}
		var legacy []string
		for _, id := range selection.IDs {
			if !records[id] {
				legacy = append(legacy, id)
			}
		}
		allIDs := append(legacy, selection.RecordIDs...)
		if len(allIDs) > 0 {
			clauses = append(clauses, `"id" IN (`+database.QuestionMarks(len(allIDs))+`)`)
			args = append(args, database.StringsToAny(allIDs)...)
		}
		if len(legacy) > 0 {
			clauses = append(clauses, `("taskId" IN (`+database.QuestionMarks(len(legacy))+`) AND NOT EXISTS (
				SELECT 1 FROM "ImageTask" exact WHERE exact."workspaceId" = "ImageTask"."workspaceId" AND exact."historyRemoved" = 0 AND exact."id" = "ImageTask"."taskId"
			))`)
			args = append(args, database.StringsToAny(legacy)...)
		}
		if len(selection.URLs) > 0 {
			clauses = append(clauses, `"resultUrl" IN (`+database.QuestionMarks(len(selection.URLs))+`)`)
			for _, item := range selection.URLs {
				args = append(args, item)
			}
		}
		if len(clauses) == 0 {
			return nil, nil
		}
		query += ` AND (` + strings.Join(clauses, ` OR `) + `)`
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []imageTaskRecord{}
	for rows.Next() {
		var record imageTaskRecord
		var result sql.NullString
		if err := rows.Scan(&record.id, &result); err != nil {
			return nil, err
		}
		if result.Valid {
			record.resultURL = result.String
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

func referencedResultURLs(ctx context.Context, db *sql.DB, workspace string, urls []string) (map[string]struct{}, error) {
	referenced := map[string]struct{}{}
	if len(urls) == 0 {
		return referenced, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT "resultUrl" FROM "ImageTask" WHERE "workspaceId" = ? AND "resultUrl" IN (`+database.QuestionMarks(len(urls))+`)`,
		append([]any{workspace}, database.StringsToAny(urls)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var result sql.NullString
		if err := rows.Scan(&result); err != nil {
			return nil, err
		}
		if result.Valid && result.String != "" {
			referenced[result.String] = struct{}{}
		}
	}
	return referenced, rows.Err()
}

func resultURLs(records []imageTaskRecord) []string {
	seen := map[string]struct{}{}
	urls := []string{}
	for _, record := range records {
		if record.resultURL == "" {
			continue
		}
		if _, ok := seen[record.resultURL]; ok {
			continue
		}
		seen[record.resultURL] = struct{}{}
		urls = append(urls, record.resultURL)
	}
	return urls
}

func queueTaskMedia(records []imageTaskRecord, protect []string, referenced map[string]struct{}, queue func([]string, []string) error, workspace string, production bool) (MediaCleanup, string) {
	cleanup := MediaCleanup{}
	protectedURLs := map[string]struct{}{}
	for _, item := range protect {
		if strings.TrimSpace(item) != "" {
			protectedURLs[strings.TrimSpace(item)] = struct{}{}
		}
	}
	for item := range referenced {
		protectedURLs[item] = struct{}{}
	}
	protectedKeys := map[string]struct{}{}
	for item := range protectedURLs {
		if key := localMediaIdentity(item, workspace, production); key != "" {
			protectedKeys[key] = struct{}{}
		}
	}
	eligible := []string{}
	ids := []string{}
	seen := map[string]struct{}{}
	for _, record := range records {
		ids = append(ids, record.id)
		if record.resultURL == "" {
			continue
		}
		if _, ok := seen[record.resultURL]; ok {
			continue
		}
		seen[record.resultURL] = struct{}{}
		key := localMediaIdentity(record.resultURL, workspace, production)
		if _, protected := protectedURLs[record.resultURL]; key == "" || protected || hasKey(protectedKeys, key) {
			cleanup.Skipped++
			continue
		}
		eligible = append(eligible, record.resultURL)
	}
	if len(eligible) == 0 {
		return cleanup, ""
	}
	if err := queue(eligible, ids); err != nil {
		cleanup.Errors = len(eligible)
		return cleanup, "记录已删除，但媒体清理复核暂不可用，原文件已保留"
	}
	cleanup.Deferred = len(eligible)
	return cleanup, ""
}

func localMediaIdentity(raw, workspace string, production bool) string {
	if !strings.HasPrefix(raw, "/storage/") || strings.ContainsAny(raw, "\\\x00") {
		return ""
	}
	pathOnly := raw
	if index := strings.IndexAny(pathOnly, "?#"); index >= 0 {
		pathOnly = pathOnly[:index]
	}
	if strings.Contains(pathOnly, "%") {
		return ""
	}
	relative, err := url.PathUnescape(strings.TrimPrefix(pathOnly, "/storage/"))
	if err != nil || strings.Contains(relative, "\\") {
		return ""
	}
	for _, char := range relative {
		if char < 32 {
			return ""
		}
	}
	for _, part := range strings.Split(relative, "/") {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	if !workspaceOwnsStorage(relative, workspace, production) {
		return ""
	}
	return "local:" + relative
}

func workspaceOwnsStorage(relative, workspace string, production bool) bool {
	clean := strings.TrimLeft(relative, "/")
	if clean == workspace || strings.HasPrefix(clean, workspace+"/") {
		return true
	}
	if production || workspace != "local" {
		return false
	}
	first := strings.Split(clean, "/")[0]
	if first == "official" || first == "legacy" || isHex64(first) {
		return false
	}
	return true
}

func isHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func hasKey(values map[string]struct{}, key string) bool {
	_, ok := values[key]
	return ok
}

type MigrationTask struct {
	ID        string
	TaskID    string
	ResultURL string
	MediaType string
}

func ListMigrationTasks(ctx context.Context, db *sql.DB, workspace, cursor string, limit int) ([]MigrationTask, error) {
	query := `
		SELECT "id", COALESCE("taskId", ''), COALESCE("resultUrl", ''), COALESCE("mediaType", '')
		FROM "ImageTask"
		WHERE "workspaceId" = ? AND "historyRemoved" = 0 AND "status" = 'SUCCESS' AND "resultUrl" IS NOT NULL`
	args := []any{workspace}
	if cursor != "" {
		query += ` AND "id" > ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY "id" ASC LIMIT ?`
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []MigrationTask{}
	for rows.Next() {
		var task MigrationTask
		if err := rows.Scan(&task.ID, &task.TaskID, &task.ResultURL, &task.MediaType); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func UpdateTaskResultURL(ctx context.Context, db *sql.DB, workspace, id, resultURL string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE "ImageTask" SET "resultUrl" = ? WHERE "workspaceId" = ? AND "id" = ?`, resultURL, workspace, id)
	return err
}
