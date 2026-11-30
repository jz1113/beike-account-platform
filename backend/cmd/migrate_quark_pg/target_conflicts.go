package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type migrationTarget struct {
	tx        *sql.Tx
	checkOnly bool
}

var compositeKeys = map[string]string{
	"quark_import_templates":   "kind, version",
	"quark_dedup_keys":         "platform, kind, key_val",
	"quark_export_items":       "export_id, account_id",
	"quark_rating_calibration": "url_key",
}

// 重跑时保留目标已有的资料、凭据、默认值与落库时间，作品数仅允许补空。
var targetOwned = map[string]map[string]bool{
	"quark_groups":               {"created_at": true},
	"quark_source_rows":          {"works": true},
	"quark_accounts":             {"works": true},
	"quark_exports":              {"org_name": true},
	"quark_distribution_batches": {"skipped_unexported": true},
	"quark_authorizations":       {"audit_status": true, "audit_note": true},
}

func compareColumns(table string, fields []string) []string {
	if table == "users" {
		return []string{"username", "role", "org_id", "group_id"}
	}
	owned := targetOwned[table]
	cols := make([]string, 0, len(fields))
	for _, field := range fields {
		if !owned[field] {
			cols = append(cols, field)
		}
	}
	return cols
}

func (dst *migrationTarget) row(ctx context.Context, table, columns string, args ...any) error {
	return dst.batch(ctx, table, columns, [][]any{args})
}

// batch 使用同一份字段映射执行 dry-run 和 apply。只插入缺失主键，等值重复安全复用。
func (dst *migrationTarget) batch(ctx context.Context, table, columns string, batch [][]any) error {
	if len(batch) == 0 {
		return nil
	}
	fields := strings.Split(columns, ", ")
	keys := compositeKeys[table]
	if keys == "" {
		keys = "id"
	}
	records := make([]map[string]any, len(batch))
	for i, row := range batch {
		if len(row) != len(fields) {
			return fmt.Errorf("%s 的映射字段与数据个数不符", table)
		}
		record := make(map[string]any, len(row))
		for j, value := range row {
			// PostgreSQL bytea 的文本输入为十六进制；JSON 中直接编码 []byte 会变成 base64。
			if blob, ok := value.([]byte); ok {
				if blob == nil {
					value = nil
				} else {
					value = "\\x" + hex.EncodeToString(blob)
				}
			}
			record[fields[j]] = value
		}
		records[i] = record
	}
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	// 表、字段和键均为上述各业务迁移函数定义的常量，数据仅经绑定参数传入。
	source := "jsonb_populate_recordset(NULL::" + table + ", $1::jsonb)"
	if table == "users" {
		// 唯一用户名在同一主键之外被占用也不能合并。账号的现用密码和自改资料保留。
		var conflict int64
		err := dst.tx.QueryRowContext(ctx, "SELECT old.id FROM "+source+" incoming JOIN users old ON lower(trim(old.username)) = lower(trim(incoming.username)) WHERE old.id <> incoming.id LIMIT 1", string(raw)).Scan(&conflict)
		if err == nil {
			return fmt.Errorf("目标成员 %d 的用户名归属冲突，已保留目标；请核对两个账号的主键后重试", conflict)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if !dst.checkOnly {
		res, err := dst.tx.ExecContext(ctx, "INSERT INTO "+table+" ("+columns+") SELECT "+columns+" FROM "+source+" ON CONFLICT ("+keys+") DO NOTHING", string(raw))
		if err != nil {
			return fmt.Errorf("写入 %s 失败，目标唯一键或约束可能冲突；请核对源与目标记录后重试: %w", table, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == int64(len(records)) {
			return nil
		}
	}
	var srcCols, dstCols []string
	for _, col := range compareColumns(table, fields) {
		srcCols = append(srcCols, "incoming."+col)
		dstCols = append(dstCols, "existing."+col)
	}
	var showKeys []string
	for _, k := range strings.Split(keys, ", ") {
		showKeys = append(showKeys, "existing."+k+"::text")
	}
	query := "SELECT concat_ws('/'," + strings.Join(showKeys, ",") + ") FROM " + source + " incoming JOIN " + table + " existing USING (" + keys + ") WHERE ROW(" + strings.Join(srcCols, ",") + ") IS DISTINCT FROM ROW(" + strings.Join(dstCols, ",") + ") LIMIT 1"
	var id string
	err = dst.tx.QueryRowContext(ctx, query, string(raw)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if !dst.checkOnly && (table == "quark_source_rows" || table == "quark_accounts") {
			_, err := dst.tx.ExecContext(ctx, "UPDATE "+table+" AS existing SET works = incoming.works FROM "+source+
				" incoming WHERE existing.id = incoming.id AND trim(existing.works) = '' AND trim(incoming.works) <> ''", string(raw))
			return err
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("比对 %s 失败: %w", table, err)
	}
	return fmt.Errorf("%s 主键 %s 的字段或历史归属不一致，已保留目标；请核对两侧记录并确认一致后重试", table, id)
}

// 只有显式选定目标时才比较；两个事务均只读，空库不初始化任何表。
func checkMigrationTarget(ctx context.Context, src *sql.Tx, dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	dst, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer dst.Rollback()
	var populated bool
	if err := dst.QueryRowContext(ctx, "SELECT to_regclass('users') IS NOT NULL OR to_regclass('quark_accounts') IS NOT NULL").Scan(&populated); err != nil {
		return err
	}
	if !populated {
		return nil
	}
	return migrateBusinessTables(ctx, src, &migrationTarget{tx: dst, checkOnly: true}, false)
}
