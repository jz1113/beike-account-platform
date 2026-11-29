package store

import "testing"

func TestQuarkAccountTrackCountsAndPagination(t *testing.T) {
	st := openTempTestStore(t)
	rows := []struct {
		org                    int
		status, review, client string
	}{
		{2, "READY", "PENDING", ""},
		{2, "READY", "APPROVED", "审核通过"},
		{2, "REJECTED", "REJECTED", "审核不通过"},
		{3, "EXPORTED", "APPROVED", "审核通过"},
	}
	for i, row := range rows {
		_, err := st.db.Exec(`INSERT INTO quark_accounts (
			source_row_id, org_id, platform, nickname, account_id, homepage, url_key, status, review_state, customer_audit_status, created_at
		) VALUES (?, ?, '测试平台', '测试账号', '', '', '', ?, ?, ?, 1)`, i+1, row.org, row.status, row.review, row.client)
		if err != nil {
			t.Fatal(err)
		}
	}
	checkTracks := func(orgID int64, want QuarkAccountTracks) {
		t.Helper()
		got, err := st.GetQuarkAccountTracks(orgID)
		if err != nil || got != want {
			t.Fatalf("机构 %d 分项统计为 %+v，期望 %+v，错误 %v", orgID, got, want, err)
		}
	}
	checkList := func(filter QuarkAccountFilter, wantTotal, wantRows int) {
		t.Helper()
		items, total, err := st.ListQuarkAccounts(filter)
		if err != nil || total != wantTotal || len(items) != wantRows {
			t.Fatalf("筛选 %+v 总数 %d 行数 %d，期望 %d、%d，错误 %v", filter, total, len(items), wantTotal, wantRows, err)
		}
		for _, item := range items {
			if filter.OrgID != 0 && item.OrgID != filter.OrgID {
				t.Fatalf("机构 %d 的列表包含其他机构账号", filter.OrgID)
			}
		}
	}
	checkTracks(0, QuarkAccountTracks{Total: 4, PendingReview: 1, ReadyExport: 1, Rejected: 1, CustomerApproved: 2, CustomerRejected: 1})
	checkTracks(2, QuarkAccountTracks{Total: 3, PendingReview: 1, ReadyExport: 1, Rejected: 1, CustomerApproved: 1, CustomerRejected: 1})
	checkTracks(3, QuarkAccountTracks{Total: 1, CustomerApproved: 1})
	checkList(QuarkAccountFilter{Page: 2, Limit: 3}, 4, 1)
	checkList(QuarkAccountFilter{OrgID: 2, Page: 2, Limit: 2}, 3, 1)
	checkList(QuarkAccountFilter{ReviewFilter: "pending"}, 1, 1)
	checkList(QuarkAccountFilter{OrgID: 3, ReviewFilter: "ready"}, 0, 0)
	checkList(QuarkAccountFilter{OrgID: 2, ReviewFilter: "rejected", CustomerAuditStatus: "审核通过"}, 0, 0)
	checkList(QuarkAccountFilter{OrgID: 2, ReviewFilter: "rejected", CustomerAuditStatus: "审核不通过"}, 1, 1)

	if _, err := st.db.Exec("DELETE FROM quark_accounts WHERE review_state = 'PENDING'"); err != nil {
		t.Fatal(err)
	}
	checkTracks(0, QuarkAccountTracks{Total: 3, ReadyExport: 1, Rejected: 1, CustomerApproved: 2, CustomerRejected: 1})
	checkList(QuarkAccountFilter{Page: 2, Limit: 3}, 3, 0)
	checkList(QuarkAccountFilter{OrgID: 2, Page: 2, Limit: 2}, 2, 0)
	checkList(QuarkAccountFilter{ReviewFilter: "pending"}, 0, 0)
}

func TestQuarkScopedTracksRetryAfterAggregateFailure(t *testing.T) {
	st := openTempTestStore(t)
	_, err := st.db.Exec(`INSERT INTO quark_accounts
		(source_row_id, org_id, platform, nickname, account_id, homepage, url_key, created_at)
		VALUES (1, 2, '测试平台', '测试账号', '', '', '', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	// 用临时测试库原始连接模拟查询故障和恢复，不触发进程内缓存代际变化。
	if _, err := st.db.raw.Exec("ALTER TABLE quark_accounts RENAME TO quark_accounts_unavailable"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetQuarkAccountTracks(2); err == nil {
		t.Fatal("机构统计查询失败时应返回错误")
	}
	if _, err := st.GetQuarkAccountSummary(0); err == nil {
		t.Fatal("全局统计查询失败时应返回错误")
	}
	if _, err := st.db.raw.Exec("ALTER TABLE quark_accounts_unavailable RENAME TO quark_accounts"); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetQuarkAccountTracks(2)
	if err != nil || got.Total != 1 || got.PendingReview != 1 {
		t.Fatalf("查询恢复后应返回准确机构计数，实际 %+v，错误 %v", got, err)
	}
}

func TestQuarkGlobalSummaryPropagatesExtraCountFailure(t *testing.T) {
	st := openTempTestStore(t)
	if _, err := st.db.raw.Exec("ALTER TABLE quark_imports RENAME TO quark_imports_unavailable"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetQuarkAccountSummary(0); err == nil {
		t.Fatal("全局额外统计查询失败时应返回错误")
	}
	if _, err := st.GetQuarkAccountSummary(2); err != nil {
		t.Fatalf("机构统计不应读取全局额外统计，错误 %v", err)
	}
	if _, err := st.db.raw.Exec("ALTER TABLE quark_imports_unavailable RENAME TO quark_imports"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetQuarkAccountSummary(0); err != nil {
		t.Fatalf("额外统计恢复后应可重试，错误 %v", err)
	}
}
