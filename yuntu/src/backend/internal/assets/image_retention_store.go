package assets

import (
	"context"
	"database/sql"
	"net/url"
	"path"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/workshop"
)

func openImageRetentionStore(cfg config.Config, preview bool) (assetStore, error) {
	if preview {
		return openAssetStore(cfg)
	}
	db, err := database.OpenWriteImmediate(cfg.SQLiteFile())
	return assetStore{db: db}, err
}

type imageRetentionTx struct {
	tx *sql.Tx
}

func (s assetStore) beginImageRetention(ctx context.Context) (imageRetentionTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	return imageRetentionTx{tx: tx}, err
}

func (t imageRetentionTx) rollback() {
	_ = t.tx.Rollback()
}

func (t imageRetentionTx) commit() error {
	return t.tx.Commit()
}

func (t imageRetentionTx) deleteExpiredImages(ctx context.Context, cutoff time.Time) (int64, error) {
	return workshop.ExpireImageTaskHistory(ctx, t.tx, cutoff)
}

func (t imageRetentionTx) storageReferences(ctx context.Context) (map[string]struct{}, error) {
	rows, err := t.tx.QueryContext(ctx, `SELECT "name" FROM "sqlite_master" WHERE "type" = 'table' AND "name" NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return nil, err
		}
		switch name {
		case "_BeikeMigration", "CollectionCache", "KeywordLookupCache", "GenerationSubmission":
			continue
		default:
			tables = append(tables, name)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	refs := make(map[string]struct{})
	for _, table := range tables {
		if err := collectTableStorageRels(ctx, t.tx, table, refs); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

func collectTableStorageRels(ctx context.Context, tx *sql.Tx, table string, refs map[string]struct{}) error {
	escapedTable := strings.ReplaceAll(table, `"`, `""`)
	infoRows, err := tx.QueryContext(ctx, `PRAGMA table_info("`+escapedTable+`")`)
	if err != nil {
		return err
	}
	var cols []string
	for infoRows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := infoRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			_ = infoRows.Close()
			return err
		}
		if strings.Contains(strings.ToUpper(colType), "BLOB") {
			continue
		}
		cols = append(cols, name)
	}
	if err := infoRows.Err(); err != nil {
		_ = infoRows.Close()
		return err
	}
	_ = infoRows.Close()
	if len(cols) == 0 {
		return nil
	}

	selectParts := make([]string, len(cols))
	whereParts := make([]string, len(cols))
	for i, col := range cols {
		quoted := `"` + strings.ReplaceAll(col, `"`, `""`) + `"`
		selectParts[i] = `COALESCE(CAST(` + quoted + ` AS TEXT), '')`
		whereParts[i] = `COALESCE(instr(` + quoted + `, '/storage/'), 0) > 0`
	}
	query := `SELECT ` + strings.Join(selectParts, `, `) + ` FROM "` + escapedTable + `" WHERE ` + strings.Join(whereParts, ` OR `)
	dataRows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer dataRows.Close()

	values := make([]sql.NullString, len(cols))
	dests := make([]any, len(cols))
	for i := range values {
		dests[i] = &values[i]
	}
	for dataRows.Next() {
		if err := dataRows.Scan(dests...); err != nil {
			return err
		}
		for _, v := range values {
			if v.Valid && v.String != "" {
				extractStorageRels(v.String, refs)
			}
		}
	}
	return dataRows.Err()
}

func extractStorageRels(raw string, refs map[string]struct{}) {
	rest := raw
	for {
		idx := strings.Index(rest, "/storage/")
		if idx < 0 {
			return
		}
		rest = rest[idx+len("/storage/"):]
		end := strings.IndexAny(rest, " \t\r\n\"'\\<>)?#")
		token := rest
		if end >= 0 {
			token = rest[:end]
			rest = rest[end:]
		} else {
			rest = ""
		}
		if token == "" {
			continue
		}
		cleaned := strings.TrimPrefix(path.Clean("/"+strings.TrimLeft(token, "/")), "/")
		if cleaned != "" && cleaned != "." {
			refs[cleaned] = struct{}{}
		}
		if unescaped, err := url.PathUnescape(cleaned); err == nil {
			uClean := strings.TrimPrefix(path.Clean("/"+strings.TrimLeft(unescaped, "/")), "/")
			if uClean != "" && uClean != "." {
				refs[uClean] = struct{}{}
			}
		}
	}
}
