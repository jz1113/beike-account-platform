package store

import (
	"path/filepath"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func newPerfTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dir, "perf_test.db"),
		DataDir: filepath.Join(dir, "data"),
	})
	if err != nil {
		t.Fatalf("初始化测试 Store 失败: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

// TestPerfCacheZeroStaleReadsAndLogIsolation 验证：
// 1. 相同业务写代际下查询稳定命中内存缓存；
// 2. 任意业务表写入（用户修改、提报/终审、导入等）后立刻读出最新结果，零脏读；
// 3. 仅写入 pull_logs 时只更新日志统计，不误清百万行业务统计缓存；
// 4. 修改返回结构体 slice/map 副本不会污染内部缓存。
func TestPerfCacheZeroStaleReadsAndLogIsolation(t *testing.T) {
	st := newPerfTestStore(t)

	// 1. 验证 GetUserByID 缓存命中、写后失效及副本隔离
	u1, err := st.GetUserByID(1)
	if err != nil || u1 == nil {
		t.Fatalf("读取默认管理员失败: %v", err)
	}
	origProjects := append([]string(nil), u1.AllowedProjects...)
	u1.AllowedProjects = append(u1.AllowedProjects, "tampered_project")

	u2, err := st.GetUserByID(1)
	if err != nil || u2 == nil {
		t.Fatalf("再次读取管理员失败: %v", err)
	}
	if len(u2.AllowedProjects) != len(origProjects) {
		t.Fatalf("缓存返回切片未做副本隔离: got=%v, want=%v", u2.AllowedProjects, origProjects)
	}

	_, err = st.UpdateUserProfile(1, model.User{Nickname: "性能测试管理员"}, true)
	if err != nil {
		t.Fatalf("更新管理员昵称失败: %v", err)
	}
	u3, err := st.GetUserByID(1)
	if err != nil || u3.Nickname != "性能测试管理员" {
		t.Fatalf("写入用户后缓存未即时更新: got=%+v", u3)
	}

	// 2. 验证写入 pull_logs 仅递增 logSeq，不递增 dataSeq
	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{
		Name:   "性能测试机构",
		Kind:   "SUPPLIER",
		Active: true,
	})
	if err != nil {
		t.Fatalf("创建测试机构失败: %v", err)
	}
	_, _ = st.GetQuarkAccountSummary(0)
	_, _ = st.GetQuarkDashboardAnalytics(0, "", "", "storage")
	_, _ = st.GetGovernanceDatabankSummary([]string{"quark_account", "meituan_novel"})
	_, _ = st.GetAdminSystemStatus(10)

	seqBeforePullData := st.db.DataSeq()
	seqBeforePullLog := st.db.LogSeq()

	if err := st.InsertPullLog(model.PullLog{
		Channel:    "美团-小说业务",
		Endpoint:   "/sign/book/list",
		StatusCode: 200,
		SignValid:  true,
		DurationMs: 3,
	}); err != nil {
		t.Fatalf("写入 pull_logs 失败: %v", err)
	}

	if st.db.DataSeq() != seqBeforePullData {
		t.Fatalf("仅写入 pull_logs 不应递增 dataSeq: before=%d, after=%d", seqBeforePullData, st.db.DataSeq())
	}
	if st.db.LogSeq() != seqBeforePullLog+1 {
		t.Fatalf("写入 pull_logs 应递增 logSeq: before=%d, after=%d", seqBeforePullLog, st.db.LogSeq())
	}

	sys2, err := st.GetAdminSystemStatus(12)
	if err != nil {
		t.Fatalf("读取系统状态失败: %v", err)
	}
	if sys2.PullTotal != 1 {
		t.Fatalf("写入 pull_logs 后系统状态 PullTotal 应立即变为 1，实际为 %d", sys2.PullTotal)
	}

	// 3. 验证写入业务账号 & 终审后，汇总/看板/分页计数全部实时更新且零脏读
	srcID, err := st.db.InsertReturningID(`
		INSERT INTO quark_source_rows (batch_id, org_id, row_no, raw_json, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, outcome, reason)
		VALUES (?, ?, ?, '[]', '抖音', '测试达人01', 'dy001', 'https://www.douyin.com/user/dy001', 'dy001', 12000, '88', '剧情', '测试运营', 'ACCEPTED', '')`,
		1, orgID, 1,
	)
	if err != nil {
		t.Fatalf("插入测试 source_row 失败: %v", err)
	}
	accID, err := st.db.InsertReturningID(`
		INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, status, review_state, created_at)
		VALUES (?, 0, 1, 1, ?, '抖音', '测试达人01', 'dy001', 'https://www.douyin.com/user/dy001', 'dy001', 12000, '88', '剧情', '测试运营', 'READY', 'PENDING', ?)`,
		orgID, srcID, time.Now().UnixMilli(),
	)
	if err != nil {
		t.Fatalf("插入测试账号失败: %v", err)
	}

	sumPending, err := st.GetQuarkAccountSummary(0)
	if err != nil {
		t.Fatalf("读取汇总失败: %v", err)
	}
	if sumPending.Total != 1 || sumPending.PendingReview != 1 {
		t.Fatalf("插入账号后缓存未失效或统计有误: %+v", sumPending)
	}

	// 验证 ListQuarkAccounts 走快速统计总数路径并与实际条目一致
	items, total, err := st.ListQuarkAccounts(QuarkAccountFilter{ReviewFilter: "pending", Page: 1, Limit: 20})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("待审分页统计不一致: total=%d, len=%d, err=%v", total, len(items), err)
	}

	// 验证单条终审通过后，待审数变 0、待导出数变 1，看板与筛选选项同步更新
	if err := st.ReviewSingleQuarkAccount(accID, 1, "审核员A", "APPROVED", "核验通过"); err != nil {
		t.Fatalf("单条终审通过失败: %v", err)
	}

	sumApproved, err := st.GetQuarkAccountSummary(0)
	if err != nil {
		t.Fatalf("读取终审后汇总失败: %v", err)
	}
	if sumApproved.PendingReview != 0 || sumApproved.ReadyExport != 1 {
		t.Fatalf("终审后汇总应为 pending=0, ready=1，实际=%+v", sumApproved)
	}

	dash, err := st.GetQuarkDashboardAnalytics(0, "", "", "storage")
	if err != nil {
		t.Fatalf("读取夸克看板分析失败: %v", err)
	}
	if dash.Summary.ReadyExport != 1 || len(dash.Organizations) != 1 || dash.Organizations[0].Approved != 1 || len(dash.Makers) != 1 {
		t.Fatalf("看板单次聚合统计结果有误: %+v", dash)
	}
	// 验证看板返回 map/slice 副本隔离
	dash.LevelStats["S"] = 999
	dash2, _ := st.GetQuarkDashboardAnalytics(0, "", "", "storage")
	if dash2.LevelStats["S"] != 0 {
		t.Fatalf("看板 LevelStats 未作副本隔离: got=%d", dash2.LevelStats["S"])
	}

	// 验证事务回滚不触发写代际递增
	seqBeforeTx := st.db.DataSeq()
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatalf("开启事务失败: %v", err)
	}
	_, _ = tx.Exec(`UPDATE quark_accounts SET reporter = '回滚测试' WHERE id = ?`, accID)
	_ = tx.Rollback()
	if st.db.DataSeq() != seqBeforeTx {
		t.Fatalf("事务回滚不应递增 dataSeq: before=%d, after=%d", seqBeforeTx, st.db.DataSeq())
	}

	// 4. 验证数据库内核级唯一部分索引 idx_qacc_active_plat_url_uniq
	// 当存在一条非 REJECTED 记录（哪怕 review_state = APPROVED）时，绕过应用层直接向 DB 插入同 (platform, url_key) 必须被唯一约束拒绝
	_, dupInsertErr := st.db.Exec(`
		INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, status, review_state, created_at)
		VALUES (?, 0, 1, 1, ?, '抖音', '重复达人01', 'dy001', 'https://www.douyin.com/user/dy001', 'dy001', 12000, '88', '剧情', '测试运营', 'READY', 'PENDING', ?)`,
		orgID, srcID+100, time.Now().UnixMilli(),
	)
	if dupInsertErr == nil || !IsUniqueViolation(dupInsertErr) {
		t.Fatalf("同 (platform, url_key) 非 REJECTED 重复记录应被数据库唯一部分索引拦截，实际 err=%v", dupInsertErr)
	}
	// 将原账号置为 REJECTED 后，同一 (platform, url_key) 允许重新提交入库
	if _, uErr := st.db.Exec(`UPDATE quark_accounts SET status = 'REJECTED', review_state = 'REJECTED' WHERE id = ?`, accID); uErr != nil {
		t.Fatalf("更新状态为 REJECTED 失败: %v", uErr)
	}
	if _, reErr := st.db.Exec(`
		INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, status, review_state, created_at)
		VALUES (?, 0, 1, 1, ?, '抖音', '释放重提达人01', 'dy001', 'https://www.douyin.com/user/dy001', 'dy001', 12000, '88', '剧情', '测试运营', 'READY', 'PENDING', ?)`,
		orgID, srcID+101, time.Now().UnixMilli(),
	); reErr != nil {
		t.Fatalf("原记录 REJECTED 后重提同主页应被部分索引放行，实际 err=%v", reErr)
	}
}
