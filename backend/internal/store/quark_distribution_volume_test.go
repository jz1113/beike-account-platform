package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestDistributionFiveThousandRows(t *testing.T) {
	st := openTempTestStore(t)
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	insert, err := tx.Prepare(`INSERT INTO quark_accounts
		(source_row_id, platform, nickname, account_id, homepage, url_key, status, created_at)
		VALUES (?, '抖音', '测试账号', ?, ?, ?, 'EXPORTED', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	defer insert.Close()
	input := make([]model.DistributionRow, 5000)
	for i := range input {
		url := fmt.Sprintf("https://www.douyin.com/user/rating-%d", i)
		if i < 4980 {
			if _, err := insert.Exec(i+1, fmt.Sprint(i), url, url); err != nil {
				t.Fatal(err)
			}
		}
		input[i] = model.DistributionRow{RowNo: i + 2, Homepage: url, Level: "A", AuditStatus: "审核通过"}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	sum, rows, err := st.MatchDistributionRows(input)
	if err != nil || sum.MatchedRows != 4980 || sum.UnmatchedRows != 20 {
		t.Fatalf("批量匹配结果错误：%+v，%v", sum, err)
	}
	matchTime := time.Since(start)
	start = time.Now()
	batch, err := st.ConfirmDistributionBatch(1, "测试", "评级.xlsx", rows, nil)
	if err != nil || batch.Synced != 4980 || batch.Total != 5000 {
		t.Fatalf("同步结果错误：%+v，%v", batch, err)
	}
	t.Logf("5000 行本机 SQLite：匹配 %s，含重新匹配的完整数据库同步 %s", matchTime, time.Since(start))
}

func TestDistributionAtomicRetryAndAttribution(t *testing.T) {
	st := openTempTestStore(t)
	const url = "https://www.douyin.com/user/rollback"
	const historical = "https://www.douyin.com/user/history"
	if _, err := st.db.Exec(`INSERT INTO quark_accounts (source_row_id, platform, nickname, account_id, homepage, url_key, status, created_at)
		VALUES (1,'抖音','甲','one',?,?,'EXPORTED',1), (2,'抖音','乙','two',?,?,'REJECTED',2)`, url, url, url, url); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO quark_source_rows(batch_id,org_id,row_no,url_key,outcome) VALUES (1,5,2,?,'ACCEPTED'),(2,6,2,?,'ACCEPTED')`, historical, historical); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`CREATE TRIGGER fail_calibration BEFORE INSERT ON quark_rating_calibration BEGIN SELECT RAISE(ABORT,'测试同步回滚'); END`); err != nil {
		t.Fatal(err)
	}
	rows := []model.DistributionRow{{Homepage: url, Level: "B"}, {Homepage: historical}, {Homepage: "无效主页",
		DistributionMatch: model.DistributionMatch{Matched: true, MatchedExported: true, MatchedInternalID: 2}}}
	importRows := func() (DistributionResult, error) {
		return st.ImportDistribution(1, "测试", "原表.xlsx", "same-key", "same-hash", map[string][]int{"Sheet1": {0, 1}}, slices.Clone(rows), nil, true)
	}
	if _, err := importRows(); err == nil {
		t.Fatal("评级校准写入失败时必须整批回滚")
	}
	var written int
	if err := st.db.QueryRow(`SELECT (SELECT COUNT(*) FROM quark_distribution_batches) + (SELECT COUNT(*) FROM quark_distribution_requests) + (SELECT COUNT(*) FROM quark_accounts WHERE customer_level<>'')`).Scan(&written); err != nil || written != 0 {
		t.Fatalf("回滚后仍有导入痕迹：%d，%v", written, err)
	}
	if _, err := st.db.Exec("DROP TRIGGER fail_calibration"); err != nil {
		t.Fatal(err)
	}
	type attempt struct {
		res DistributionResult
		err error
	}
	done := make(chan attempt, 2)
	for range 2 {
		go func() { res, err := importRows(); done <- attempt{res, err} }()
	}
	first, second := <-done, <-done
	if first.err != nil || second.err != nil || first.res.Batch == nil || second.res.Batch == nil || first.res.Batch.ID != second.res.Batch.ID {
		t.Fatalf("并发重试应获得同批次：%+v，%+v", first, second)
	}
	sum := first.res.Summary
	if sum.HistoryMatchedRows != 1 || sum.MatchedRows != 2 || sum.UnmatchedRows != 1 || first.res.Batch.Synced != 1 {
		t.Fatalf("来源或服务端重新匹配结果错误：%+v", first.res)
	}
	if _, err := st.GetDistributionExport(2, "same-key", "same-hash"); err == nil {
		t.Fatal("其他操作人不得获取这次导出的快照")
	}
	if _, err := st.GetDistributionExport(1, "same-key", "different-hash"); err == nil {
		t.Fatal("其他文件不得使用这次导出的快照")
	}
	if _, err := st.db.Exec(`UPDATE quark_accounts SET org_id=9`); err != nil {
		t.Fatal(err)
	}
	snap, err := st.GetDistributionExport(1, "same-key", "same-hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := snap.Restore(rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].MatchedOrgID != 1 || !rows[1].Matched || rows[1].MatchedOrgID != 5 || rows[2].Matched {
		t.Fatalf("导出未保留原机构或历史归属：%+v", rows)
	}
}
