package store

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
)

func TestQuarkDedupCountMigrationAndExternalWrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	other, err := sql.Open("sqlite3", "file:"+dbPath+"?_busy_timeout=4000")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, err := other.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expected int) {
		t.Helper()
		var actual int
		if err := other.QueryRow("SELECT COUNT(*) FROM quark_dedup_keys").Scan(&actual); err != nil || actual != expected {
			t.Fatalf("真实记录数 %d，预期 %d，错误 %v", actual, expected, err)
		}
		summary, err := st.GetQuarkAccountSummary(0)
		if err != nil || summary.DedupKeyCount != actual {
			t.Fatalf("账号汇总 %d，预期 %d，错误 %v", summary.DedupKeyCount, actual, err)
		}
		got, err := st.GetGovernanceRulesOverview([]string{"quark_account"})
		if err != nil || len(got.Projects) != 1 || got.Projects[0].DedupKeyCount != actual {
			t.Fatalf("规则总览不匹配 %d，错误 %v", actual, err)
		}
	}
	checkSaved := func(valid bool) {
		t.Helper()
		var saved sql.NullInt64
		if err := other.QueryRow("SELECT key_count FROM quark_dedup_totals WHERE singleton=1").Scan(&saved); err != nil || saved.Valid != valid {
			t.Fatalf("缓存是否有效 %t，预期 %t，错误 %v", saved.Valid, valid, err)
		}
	}

	// 从只有原表的旧库升级，再重复启动；跨库连接直接写不依赖内存写代际。
	exec(`DROP TRIGGER quark_dedup_count_insert; DROP TRIGGER quark_dedup_count_update;
		DROP TRIGGER quark_dedup_count_delete; DROP TABLE quark_dedup_totals;
		INSERT INTO quark_dedup_keys (rowid,platform,kind,key_val,source_row_id) VALUES (1,'test','ID','a',1),(2,'test','ID','b',2);`)
	if err := st.migrateQuarkDedupCount(); err != nil {
		t.Fatal(err)
	}
	if err := st.migrateQuarkDedupCount(); err != nil {
		t.Fatal(err)
	}
	check(2)
	exec("PRAGMA recursive_triggers=OFF")
	exec(`INSERT INTO quark_dedup_keys (platform,kind,key_val,source_row_id) VALUES ('test','ID','a',7)
		ON CONFLICT(platform,kind,key_val) DO NOTHING;
		UPDATE quark_dedup_keys SET confirmed=0, export_id=3 WHERE key_val='a'`)
	checkSaved(true)
	// 热读在其它连接持有未提交的写锁时应能继续读取上个已提交快照。
	exec("BEGIN IMMEDIATE; DELETE FROM quark_dedup_keys")
	values, err := st.getQuarkGlobalExtraCounts()
	if err != nil || values.DedupKeyCount != 2 {
		t.Fatalf("未提交删除泄露，计数 %d，错误 %v", values.DedupKeyCount, err)
	}
	exec("ROLLBACK")
	checkSaved(true)
	// REPLACE 同时碰撞两条记录的 rowid 和业务主键。
	exec(`INSERT OR REPLACE INTO quark_dedup_keys (rowid,platform,kind,key_val,source_row_id) VALUES (1,'test','ID','b',3)`)
	checkSaved(false)
	check(1)
	exec(`INSERT INTO quark_dedup_keys (platform,kind,key_val,source_row_id) VALUES ('test','ID','c',4),('test','ID','d',5);
		UPDATE OR REPLACE quark_dedup_keys SET key_val='c' WHERE key_val='d';`)
	check(2)
	exec("BEGIN; DELETE FROM quark_dedup_keys; COMMIT")
	checkSaved(false)

	// 多个业务读者同时发现缓存失效，均应取得同一个已提交的整型结果。
	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count, err := st.getQuarkGlobalExtraCounts()
			if err != nil || count.DedupKeyCount != 0 {
				t.Errorf("并发读取 %d，错误 %v", count.DedupKeyCount, err)
			}
		}()
	}
	wg.Wait()
	checkSaved(true)
	check(0)

	exec(`INSERT INTO quark_dedup_keys (platform,kind,key_val,source_row_id) VALUES ('test','ID','bak',6)`)
	backup := filepath.Join(t.TempDir(), "restored.db")
	if _, err := other.Exec("VACUUM INTO ?", backup); err != nil {
		t.Fatal(err)
	}
	restored, err := New(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	got, err := restored.getQuarkGlobalExtraCounts()
	if err != nil || got.DedupKeyCount != 1 {
		t.Fatalf("恢复备份后计数 %d，错误 %v", got.DedupKeyCount, err)
	}
	if _, err := restored.db.Exec("DELETE FROM quark_dedup_keys"); err != nil {
		t.Fatal(err)
	}
	got, err = restored.getQuarkGlobalExtraCounts()
	if err != nil || got.DedupKeyCount != 0 {
		t.Fatalf("恢复备份后失效异常 %d，错误 %v", got.DedupKeyCount, err)
	}
}
