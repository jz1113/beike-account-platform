// Package database opens the existing SQLite file without taking over its migration chain.
package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"beike.local/cloud/src/backend/internal/common/logging"
)

const OfficialWorkspace = "official"

var sqliteURIPathEscaper = strings.NewReplacer("%", "%25", "#", "%23", "?", "%3f")

const sqliteWriteOptions = "_pragma=busy_timeout(15000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"

type ErrText string

func (err ErrText) Error() string { return string(err) }

type Scanner interface {
	Scan(dest ...any) error
}

type RecordCounts struct {
	ImageTaskCount       int
	ProductCount         int
	SceneCount           int
	OutfitCount          int
	ActionCount          int
	PersonaCount         int
	StyleRecipeCount     int
	AssistantThreadCount int
	PromptRecordCount    int
}

// OpenRequired rejects an absent configured path. The caller retains ownership
// of closing the connection; migrations remain an explicit startup operation.
func OpenRequired(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("missing database")
	}
	return OpenWrite(path)
}

func OpenWrite(path string) (*sql.DB, error) {
	return openPooledDB(path, false, sqliteWriteOptions)
}

// OpenWriteImmediate starts write transactions before taking their read snapshot.
// This allows SQLite to wait for a concurrent writer before a read-modify-write.
func OpenWriteImmediate(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("missing database")
	}
	return openPooledDB(path, false, sqliteWriteOptions+"&_txlock=immediate")
}

// SQLiteDSN accepts a filesystem path, not an already escaped file URI.
// Migration, health and maintenance connections must resolve the same file.
func SQLiteDSN(path, options string) string {
	return "file:" + sqliteURIPathEscaper.Replace(path) + "?" + options
}

// Check opens the current database read-only and reports the latest _BeikeMigration version.
// Schema changes still run through the existing migration script before the API listens.
func Check(path string) error {
	db, err := openPooledDB(path, true, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	var version string
	err = db.QueryRowContext(ctx, `SELECT version FROM "_BeikeMigration" ORDER BY version DESC LIMIT 1`).Scan(&version)
	if err == sql.ErrNoRows {
		logging.From(ctx).InfoContext(ctx, "database.migration_history_empty", "database_path", path)
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取迁移记录: %w", err)
	}
	logging.From(ctx).InfoContext(ctx, "database.migration_version_read", "version", version)
	return nil
}

// FailOrphanTasks marks in-progress tasks that never received an upstream id as failed.
// Tasks that already have an upstream id are left running: failing them locally would
// cause a paid resubmit. Call once at startup before accepting requests so previous-process
// pending placeholders are also cleared.
func FailOrphanTasks(path string) (int, error) {
	return failOrphanTasks(path, time.Time{})
}

// FailStaleOrphanTasks marks empty/null orphan tasks immediately and clears pending_*
// placeholders only when their updatedAt predates staleBefore, avoiding false termination
// of active slow uploads during periodic sweeps.
func FailStaleOrphanTasks(path string, staleBefore time.Time) (int, error) {
	return failOrphanTasks(path, staleBefore)
}

func failOrphanTasks(path string, staleBefore time.Time) (int, error) {
	db, err := OpenWrite(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var (
		result sql.Result
	)
	if staleBefore.IsZero() {
		result, err = db.ExecContext(ctx, `
			UPDATE "ImageTask"
			SET "status" = 'FAILURE', "failReason" = '服务重启，未提交至云端的孤儿任务已自动终止'
			WHERE "status" = 'IN_PROGRESS' AND ("taskId" IS NULL OR "taskId" = '' OR "taskId" LIKE 'pending\_%' ESCAPE '\')`)
	} else {
		cutoff := staleBefore.UTC().Format("2006-01-02T15:04:05.000Z")
		result, err = db.ExecContext(ctx, `
			UPDATE "ImageTask"
			SET "status" = 'FAILURE', "failReason" = '服务重启，未提交至云端的孤儿任务已自动终止'
			WHERE "status" = 'IN_PROGRESS' AND (
				"taskId" IS NULL OR "taskId" = '' OR
				("taskId" LIKE 'pending\_%' ESCAPE '\' AND ("updatedAt" IS NULL OR "updatedAt" = '' OR julianday("updatedAt") <= julianday(?)))
			)`, cutoff)
	}
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func Checkpoint(path string) error {
	return checkpointMode(path, "PASSIVE", false)
}

// CheckpointTruncate 在关闭连接池后执行 WAL 截断检查点，仅用于服务退出阶段。
func CheckpointTruncate(path string) error {
	ClosePath(path)
	return checkpointMode(path, "TRUNCATE", true)
}

func checkpointMode(path, mode string, direct bool) error {
	var db *sql.DB
	var err error
	if direct {
		db, err = sql.Open("sqlite", SQLiteDSN(path, "_pragma=busy_timeout(5000)"))
	} else {
		db, err = openPooledDB(path, false, sqliteWriteOptions)
	}
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, `PRAGMA wal_checkpoint(`+mode+`)`)
	return err
}

func CountRecords(path, workspace string) (RecordCounts, error) {
	db, err := openPooledDB(path, true, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return RecordCounts{}, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var counts RecordCounts
	counts.ImageTaskCount = countRows(ctx, db, "ImageTask", workspace, false)
	counts.ProductCount = countRows(ctx, db, "Product", workspace, false)
	counts.SceneCount = countRows(ctx, db, "SceneAsset", workspace, true)
	counts.OutfitCount = countRows(ctx, db, "OutfitAsset", workspace, true)
	counts.ActionCount = countRows(ctx, db, "ActionAsset", workspace, true)
	counts.PersonaCount = countRows(ctx, db, "PersonaAsset", workspace, true)
	counts.StyleRecipeCount = countRows(ctx, db, "StyleRecipe", workspace, true)
	counts.AssistantThreadCount = countRows(ctx, db, "AssistantThread", workspace, false)
	counts.PromptRecordCount = countRows(ctx, db, "PromptRecord", workspace, false)
	return counts, nil
}

func countRows(ctx context.Context, db *sql.DB, table, workspace string, shared bool) int {
	query := `SELECT COUNT(*) FROM "` + table + `" WHERE "workspaceId" = ?`
	args := []any{workspace}
	if shared {
		query = `SELECT COUNT(*) FROM "` + table + `" WHERE "workspaceId" IN (?, ?)`
		args = []any{workspace, OfficialWorkspace}
	}
	var count int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0
	}
	return count
}

func ImageTaskOwners(ctx context.Context, db *sql.DB, resultURL string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT "workspaceId" FROM "ImageTask" WHERE "resultUrl" = ?`, resultURL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	owners := []string{}
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			return nil, err
		}
		owners = append(owners, owner)
	}
	return owners, rows.Err()
}

func UniqueIDs(ids []string) []string {
	seen := map[string]struct{}{}
	unique := []string{}
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique
}

func StringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func RandomHex() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func NewID() (string, error) {
	return RandomHex()
}

func FormatSQLiteTime(raw string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05.000Z"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC().Format("2006-01-02T15:04:05.000Z")
		}
	}
	return raw
}

func NullText(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

// NullIfEmpty maps an exactly empty string to SQL NULL or JSON null.
func NullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func QuestionMarks(count int) string {
	marks := make([]string, count)
	for i := range marks {
		marks[i] = "?"
	}
	return strings.Join(marks, ",")
}

func StringsToAny(values []string) []any {
	items := make([]any, len(values))
	for i, value := range values {
		items[i] = value
	}
	return items
}

func EscapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}
