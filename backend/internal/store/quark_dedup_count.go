package store

import (
	"database/sql"
	"time"
)

// 计数与查重键一同提交或回滚。SQLite 的 REPLACE 可能隐式删除多条记录，
// 因此键集合变化只作废快照，下一次读取时从实际索引重建。
func (s *Store) migrateQuarkDedupCount() error {
	if s.dialect != DialectSQLite {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS quark_dedup_totals (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		key_count INTEGER CHECK (key_count IS NULL OR key_count >= 0)
	)`); err != nil {
		return err
	}
	var installed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger'
		AND tbl_name = 'quark_dedup_keys' AND name IN ('quark_dedup_count_insert', 'quark_dedup_count_delete', 'quark_dedup_count_update')`).Scan(&installed); err != nil {
		return err
	}
	if installed != 3 {
		if _, err := tx.Exec(`
			CREATE TRIGGER IF NOT EXISTS quark_dedup_count_insert AFTER INSERT ON quark_dedup_keys
			BEGIN UPDATE quark_dedup_totals SET key_count = NULL WHERE singleton = 1 AND key_count IS NOT NULL; END;
			CREATE TRIGGER IF NOT EXISTS quark_dedup_count_delete AFTER DELETE ON quark_dedup_keys
			BEGIN UPDATE quark_dedup_totals SET key_count = NULL WHERE singleton = 1 AND key_count IS NOT NULL; END;
			CREATE TRIGGER IF NOT EXISTS quark_dedup_count_update AFTER UPDATE ON quark_dedup_keys
			WHEN OLD.platform <> NEW.platform OR OLD.kind <> NEW.kind OR OLD.key_val <> NEW.key_val OR OLD.rowid <> NEW.rowid
			BEGIN UPDATE quark_dedup_totals SET key_count = NULL WHERE singleton = 1 AND key_count IS NOT NULL; END;
			DELETE FROM quark_dedup_totals WHERE singleton = 1;`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO quark_dedup_totals (singleton, key_count)
		SELECT 1, (SELECT COUNT(*) FROM quark_dedup_keys)
		WHERE NOT EXISTS (SELECT 1 FROM quark_dedup_totals WHERE singleton = 1)`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) getQuarkGlobalExtraCounts() (quarkGlobalExtraCounts, error) {
	var out quarkGlobalExtraCounts
	const history = `(SELECT COALESCE(SUM(accepted), 0) FROM quark_imports WHERE kind = 'HISTORY')`
	if s.dialect != DialectSQLite {
		return cacheLoadData(s, "quark:global_extra_counts", 5*time.Minute, func() (quarkGlobalExtraCounts, error) {
			err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM quark_dedup_keys), `+history).Scan(&out.DedupKeyCount, &out.HistoryRowCount)
			return out, err
		})
	}
	var saved sql.NullInt64
	err := s.db.QueryRow(`SELECT key_count, `+history+` FROM quark_dedup_totals WHERE singleton = 1`).Scan(&saved, &out.HistoryRowCount)
	if err != nil {
		return out, err
	}
	if saved.Valid {
		out.DedupKeyCount = int(saved.Int64)
		return out, nil
	}
	// 写锁内再次判断 NULL，多连接同时发现失效时只执行一次 COUNT。
	// RETURNING 与本次重建共享快照；热读仅执行上面的 SELECT。
	err = s.db.QueryRow(`UPDATE quark_dedup_totals
		SET key_count = COALESCE(key_count, (SELECT COUNT(*) FROM quark_dedup_keys))
		WHERE singleton = 1 RETURNING key_count, `+history).Scan(&out.DedupKeyCount, &out.HistoryRowCount)
	return out, err
}
