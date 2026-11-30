package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
)

func TestPostgresMigrationReplayOptional(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("未指定临时 PostgreSQL 测试库")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		CREATE TEMP TABLE users(id bigint PRIMARY KEY, username text UNIQUE, role text, org_id bigint, group_id bigint, password text);
		CREATE TEMP TABLE quark_accounts(id bigint PRIMARY KEY, nickname text, followers bigint, works text);
		CREATE TEMP TABLE quark_import_templates(kind text, version bigint, workbook bytea, PRIMARY KEY(kind,version));
	`); err != nil {
		t.Fatal(err)
	}
	dst := migrationTarget{tx: tx}
	member := func(id int, name string) error {
		return dst.row(ctx, "users", "id, username, role, org_id, group_id, password", id, name, "biz_lead", 8, 10, "fixture-old")
	}
	account := func(id, followers int, works string) error {
		return dst.row(ctx, "quark_accounts", "id, nickname, followers, works", id, "fixture", followers, works)
	}
	template := func(blob []byte) error {
		return dst.row(ctx, "quark_import_templates", "kind, version, workbook", "sheet", 5, blob)
	}
	requireOK := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conflict := func(err error, detail string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), detail) {
			t.Fatalf("应报告 %s 对应记录，实际为 %v", detail, err)
		}
	}
	requireOK(member(41, "member"))
	requireOK(account(71, 10, ""))
	requireOK(account(73, 10, ""))
	data := []byte{0, 0xfc, 0xff, 0x25}
	requireOK(template(data))
	_, err = tx.Exec("UPDATE users SET password='fixture-new' WHERE id=41; UPDATE quark_accounts SET works='manual' WHERE id=71")
	requireOK(err)
	for _, checkOnly := range []bool{true, false} {
		dst.checkOnly = checkOnly
		requireOK(member(41, "member"))
		requireOK(account(71, 10, "75"))
		requireOK(account(73, 10, "0"))
		var works string
		requireOK(tx.QueryRow("SELECT works FROM quark_accounts WHERE id=73").Scan(&works))
		if (checkOnly && works != "") || (!checkOnly && works != "0") {
			t.Fatalf("补录作品数错误：只读=%t，结果=%q", checkOnly, works)
		}
		requireOK(template(data))
		conflict(account(71, 20, "75"), "quark_accounts 主键 71")
		conflict(member(42, " MEMBER "), "41")
		conflict(template([]byte{1}), "sheet/5")
		if checkOnly {
			requireOK(account(72, 0, ""))
		}
	}
	var intact bool
	requireOK(tx.QueryRow(`SELECT (SELECT password FROM users WHERE id=41)='fixture-new'
		AND (SELECT works FROM quark_accounts WHERE id=71)='manual'
		AND (SELECT followers FROM quark_accounts WHERE id=71)=10
		AND (SELECT encode(workbook,'hex') FROM quark_import_templates)='00fcff25'
		AND NOT EXISTS (SELECT 1 FROM quark_accounts WHERE id=72)`).Scan(&intact))
	if !intact {
		t.Fatal("重跑后目标人工资料、原始文件或只读模式发生变化")
	}
}
