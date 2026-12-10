package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func migrateDatabase(ctx context.Context, db *sql.DB, databasePath string) error {
	items := mustMigrations()
	applied, err := readApplied(ctx, db)
	if err != nil {
		return err
	}
	pending, err := pendingMigrations(applied, items)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return verifyBaseline(ctx, db)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()
	// WAL permits a reader on another connection while this connection
	// holds the write lock. No committed data can enter after the backup.
	applied, err = readApplied(ctx, conn)
	if err != nil {
		return err
	}
	pending, err = pendingMigrations(applied, items)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return verifyBaseline(ctx, conn)
	}
	backupPath, err := backupDatabase(ctx, db, databasePath, pending)
	if err != nil {
		return err
	}
	txCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	if err := applyPending(txCtx, conn, items); err != nil {
		return fmt.Errorf("Database upgrade rolled back; backup: %s. %w", backupPath, err)
	}
	if _, err := conn.ExecContext(txCtx, `COMMIT`); err != nil {
		return fmt.Errorf("Database upgrade rolled back; backup: %s. %w", backupPath, err)
	}
	committed = true
	return nil
}

func applyPending(ctx context.Context, db execer, items []migration) error {
	if err := exec(ctx, db, `CREATE TABLE IF NOT EXISTS "_BeikeMigration" (version TEXT PRIMARY KEY NOT NULL, checksum TEXT NOT NULL, appliedAt TEXT NOT NULL)`); err != nil {
		return err
	}
	applied, err := readApplied(ctx, db)
	if err != nil {
		return err
	}
	pending, err := pendingMigrations(applied, items)
	if err != nil {
		return err
	}
	for _, item := range pending {
		if err := item.apply(ctx, db); err != nil {
			return err
		}
		if err := exec(ctx, db, `INSERT INTO "_BeikeMigration" (version, checksum, appliedAt) VALUES (?, ?, ?)`, item.version, item.checksum, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return verifyBaseline(ctx, db)
}

func readApplied(ctx context.Context, db execer) (map[string]string, error) {
	exists, err := tableExists(ctx, db, "_BeikeMigration")
	if err != nil || !exists {
		return map[string]string{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT version, checksum FROM "_BeikeMigration"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[string]string{}
	for rows.Next() {
		var version, checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, err
		}
		applied[version] = checksum
	}
	return applied, rows.Err()
}

func backupDatabase(ctx context.Context, db *sql.DB, databasePath string, pending []migration) (string, error) {
	directory := filepath.Join(filepath.Dir(databasePath), "database-backups")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	backupPath := filepath.Join(directory, "before-"+pending[0].version+"-"+newUUID()+".db")
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, backupPath); err != nil {
		escaped := stringsReplace(backupPath)
		if _, err2 := db.ExecContext(ctx, `VACUUM INTO '`+escaped+`'`); err2 != nil {
			return "", err
		}
	}
	if err := os.Chmod(backupPath, 0o600); err != nil {
		return "", err
	}
	file, err := os.OpenFile(backupPath, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	err = file.Sync()
	file.Close()
	if err != nil {
		return "", err
	}
	for _, item := range pending {
		if item.version != "20260915_01_asset_organization" {
			continue
		}
		exists, err := tableExists(ctx, db, "FullPromptAsset")
		if err != nil {
			return "", err
		}
		if !exists {
			break
		}
		preview, err := previewAssetOrganization(ctx, db)
		if err != nil {
			return "", err
		}
		body, err := json.MarshalIndent(preview, "", "  ")
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(backupPath+".groups.json", append(body, '\n'), 0o600); err != nil {
			return "", err
		}
	}
	return backupPath, nil
}

func stringsReplace(path string) string {
	out := ""
	for _, char := range path {
		if char == '\'' {
			out += "''"
		} else {
			out += string(char)
		}
	}
	return out
}

func runSchemaAndSeed(ctx context.Context, db *sql.DB, databasePath, root string) error {
	for _, pragma := range []string{
		`PRAGMA busy_timeout = 10000`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA synchronous = NORMAL`,
		`PRAGMA wal_autocheckpoint = 1000`,
		`PRAGMA cache_size = -64000`,
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			return err
		}
	}
	if err := migrateDatabase(ctx, db, databasePath); err != nil {
		return err
	}
	return seedOfficialCatalog(ctx, db, root, databasePath)
}

func Run(databasePath, root string, adoptLocal bool) error {
	if strings.TrimSpace(databasePath) == "" {
		return fmt.Errorf("缺少数据库路径")
	}
	ctx := context.Background()
	if tryApplyTestTemplate(ctx, databasePath, root, adoptLocal) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(databasePath), 0o755); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", database.SQLiteDSN(databasePath, "_pragma=busy_timeout(10000)"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := runSchemaAndSeed(ctx, db, databasePath, root); err != nil {
		return err
	}
	if adoptLocal {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := AdoptLegacyWorkspaceRows(ctx, tx); err != nil {
			return fmt.Errorf("接管旧工作区失败：%w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("提交旧工作区接管失败：%w", err)
		}
	}
	logging.From(ctx).InfoContext(ctx, "database.migrations_verified", "database_path", databasePath)
	return nil
}
