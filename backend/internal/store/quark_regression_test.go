package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"

	"github.com/xuri/excelize/v2"
)

func openTempTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatalf("打开临时数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	return st
}

func TestTemplateSanitizeRejectsDirtyRows(t *testing.T) {
	wbDirty := excelize.NewFile()
	defer wbDirty.Close()
	_ = wbDirty.SetCellStr("Sheet1", "A1", "账号昵称")
	_ = wbDirty.SetCellStr("Sheet1", "B1", "主页链接")
	_ = wbDirty.SetCellStr("Sheet1", "A2", "残留示例账号")
	_ = wbDirty.SetCellStr("Sheet1", "B2", "https://www.douyin.com/user/demo")
	dirtyBuf, err := wbDirty.WriteToBuffer()
	if err != nil {
		t.Fatalf("生成脏模板失败: %v", err)
	}
	if _, _, err := quarknorm.SanitizeTemplateWorkbook(dirtyBuf.Bytes(), "SUPPLIER"); err == nil {
		t.Fatalf("第2行存在数据时应拒绝导入模板，但实际通过了校验")
	}

	wbClean := excelize.NewFile()
	defer wbClean.Close()
	_ = wbClean.SetCellStr("Sheet1", "A1", "账号昵称")
	_ = wbClean.SetCellStr("Sheet1", "B1", "主页链接")
	cleanBuf, err := wbClean.WriteToBuffer()
	if err != nil {
		t.Fatalf("生成干净模板失败: %v", err)
	}
	cleaned, headers, err := quarknorm.SanitizeTemplateWorkbook(cleanBuf.Bytes(), "SUPPLIER")
	if err != nil {
		t.Fatalf("干净模板清洗失败: %v", err)
	}
	if len(cleaned) == 0 || len(headers) != 2 {
		t.Fatalf("期望清洗后返回 2 列表头，实际=%v", headers)
	}
}

func TestMinWorksEnforcementAndCaseInsensitiveDedup(t *testing.T) {
	st := openTempTestStore(t)

	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{
		Name:   "测试供应商机构A",
		Kind:   "SUPPLIER",
		Active: true,
	})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}

	rules, err := st.GetQuarkSettings()
	if err != nil {
		t.Fatalf("读取门槛规则失败: %v", err)
	}
	if rules.MinWorks <= 0 {
		t.Fatalf("默认 MinWorks 应大于 0，实际=%d", rules.MinWorks)
	}

	// 1. 作品数为空时，必须拦截，不能绕过 MinWorks 校验
	emptyWorksBatch, err := st.SubmitSingleQuarkAccount(orgID, 0, 1, "tester", []string{
		"2026-11-27",
		"测试空作品达人",
		"DY_Empty_1",
		"https://www.douyin.com/user/MS4wLjABAAAAemptyworks111",
		"1.2w",
		"",
		"剧情",
		"张三",
	})
	if err != nil {
		t.Fatalf("提报调用失败: %v", err)
	}
	if emptyWorksBatch.Accepted != 0 || emptyWorksBatch.Rejected != 1 {
		t.Fatalf("作品数为空时应被驳回，实际 accepted=%d rejected=%d", emptyWorksBatch.Accepted, emptyWorksBatch.Rejected)
	}

	// 2. 正常提报大写账号 ID，再用小写相同账号 ID 提交，应触发查重
	okBatch, err := st.SubmitSingleQuarkAccount(orgID, 0, 1, "tester", []string{
		"2026-11-27",
		"达人甲",
		"CASE_ID_9988",
		"https://www.douyin.com/user/MS4wLjABAAAAcaseurl111",
		"2.5w",
		"60",
		"影视",
		"张三",
	})
	if err != nil {
		t.Fatalf("首次提报失败: %v", err)
	}
	if okBatch.Accepted != 1 {
		t.Fatalf("首次合规提报应入库 1 条，实际=%+v", okBatch)
	}

	dupBatch, err := st.SubmitSingleQuarkAccount(orgID, 0, 1, "tester", []string{
		"2026-11-27",
		"达人乙",
		"case_id_9988",
		"https://www.douyin.com/user/MS4wLjABAAAAcaseurl222",
		"3w",
		"80",
		"影视",
		"李四",
	})
	if err != nil {
		t.Fatalf("大小写变体提报失败: %v", err)
	}
	if dupBatch.Duplicates != 1 || dupBatch.Accepted != 0 {
		t.Fatalf("相同账号 ID 的小写变体应触发跨大小写查重，实际 accepted=%d duplicates=%d", dupBatch.Accepted, dupBatch.Duplicates)
	}
}

func TestDistributionSkipsUnexportedRows(t *testing.T) {
	st := openTempTestStore(t)

	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{
		Name:   "测试供应商机构B",
		Kind:   "SUPPLIER",
		Active: true,
	})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}

	url := "https://www.douyin.com/user/MS4wLjABAAAAunexported001"
	b, err := st.SubmitSingleQuarkAccount(orgID, 0, 1, "tester", []string{
		"2026-11-27",
		"未导出达人",
		"DY_UNEXP_1",
		url,
		"2w",
		"65",
		"生活",
		"王五",
	})
	if err != nil || b.Accepted != 1 {
		t.Fatalf("提报失败: err=%v batch=%+v", err, b)
	}
	accounts, _, err := st.ListQuarkAccounts(QuarkAccountFilter{Keyword: "DY_UNEXP_1", Page: 1, Limit: 10})
	if err != nil || len(accounts) != 1 {
		t.Fatalf("查询入库账号失败: err=%v len=%d", err, len(accounts))
	}
	// 即使已通过内审但尚未导出交付（status='READY'），分发回写仍应跳过
	if err := st.ReviewSingleQuarkAccount(accounts[0].ID, 1, "auditor", "APPROVED", "ok"); err != nil {
		t.Fatalf("终审通过失败: %v", err)
	}

	rows := []model.DistributionRow{
		{
			RowNo:       2,
			Platform:    "抖音",
			Nickname:    "未导出达人",
			Homepage:    url,
			AccountID:   "DY_UNEXP_1",
			Level:       "A",
			AuditStatus: "审核通过",
		},
	}
	sum, matchedRows, err := st.MatchDistributionRows(rows)
	if err != nil {
		t.Fatalf("MatchDistributionRows 失败: %v", err)
	}
	if sum.SkippedUnexported != 1 {
		t.Fatalf("应统计 SkippedUnexported=1，实际=%d", sum.SkippedUnexported)
	}
	distBatch, err := st.ConfirmDistributionBatch(1, "auditor", "dist.xlsx", matchedRows, nil)
	if err != nil {
		t.Fatalf("ConfirmDistributionBatch 失败: %v", err)
	}
	if distBatch.Synced != 0 || distBatch.SkippedUnexported != 1 {
		t.Fatalf("未导出账号不应回写同步，实际 synced=%d skipped=%d", distBatch.Synced, distBatch.SkippedUnexported)
	}
}

func TestHighValueAssignedCannotDeleteAndAuthSameURLNoDuplicate(t *testing.T) {
	st := openTempTestStore(t)

	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{
		Name:   "测试高价值供应商",
		Kind:   "SUPPLIER",
		Active: true,
	})
	if err != nil {
		t.Fatalf("创建机构失败: %v", err)
	}

	hvURL := "https://www.douyin.com/user/MS4wLjABAAAAhvaccount999"
	created, err := st.UpsertQuarkHighValue(model.QuarkHighValueItem{
		Platform:   "抖音",
		Nickname:   "高价值达人",
		Homepage:   hvURL,
		ExternalID: "HV_999",
	})
	if err != nil || !created {
		t.Fatalf("写入高价值失败: created=%v err=%v", created, err)
	}
	items, err := st.ListQuarkHighValueScoped(0)
	if err != nil || len(items) != 1 {
		t.Fatalf("查询高价值失败: err=%v len=%d", err, len(items))
	}
	if err := st.AssignQuarkHighValueToOrg([]int64{items[0].ID}, orgID, "测试高价值供应商", "优先跟进", "admin"); err != nil {
		t.Fatalf("派单高价值失败: %v", err)
	}
	if err := st.DeleteQuarkHighValue(items[0].ID); err == nil {
		t.Fatalf("已派发给供应商的高价值账号不应允许直接删除")
	}

	// 同 URL 不同性质写入授权库，应就地更新而非产生重复行
	authURL := "https://www.douyin.com/user/MS4wLjABAAAAauthsameurl888"
	if _, err := st.SaveQuarkAuth(model.QuarkAuthItem{
		OrgID:            orgID,
		SupplierName:     "测试高价值供应商",
		Platform:         "抖音",
		Nature:           "普通账号",
		ExternalNickname: "同链达人",
		Homepage:         authURL,
		QuarkNickname:    "夸克同链",
		QuarkID:          "QK888",
		Source:           "ADMIN",
	}, "admin"); err != nil {
		t.Fatalf("首次写入授权失败: %v", err)
	}
	createdSecond, err := st.SaveQuarkAuth(model.QuarkAuthItem{
		OrgID:            orgID,
		SupplierName:     "测试高价值供应商",
		Platform:         "抖音",
		Nature:           "高价值账号",
		ExternalNickname: "同链达人",
		Homepage:         authURL,
		QuarkNickname:    "夸克同链",
		QuarkID:          "QK888",
		Source:           "ADMIN",
	}, "admin")
	if err != nil {
		t.Fatalf("更新授权性质失败: %v", err)
	}
	if createdSecond {
		t.Fatalf("同一 (platform, url_key) 更新性质时不应重复新建档案")
	}
	authList, err := st.ListQuarkAuths()
	if err != nil || len(authList) != 1 || authList[0].Nature != "高价值账号" {
		t.Fatalf("期望只有 1 条授权档案且性质更新为高价值账号，实际 len=%d list=%+v", len(authList), authList)
	}
}

func TestSQLiteConcurrentWritesNoBusy(t *testing.T) {
	st := openTempTestStore(t)

	const workers = 10
	const perWorker = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers*perWorker)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				_, err := st.UpsertQuarkHighValue(model.QuarkHighValueItem{
					Platform:   "抖音",
					Nickname:   fmt.Sprintf("并发达人_%d_%d", workerID, i),
					Homepage:   fmt.Sprintf("https://www.douyin.com/user/MS4wLjABAAAAconc_%d_%d", workerID, i),
					ExternalID: fmt.Sprintf("CONC_%d_%d", workerID, i),
				})
				if err != nil {
					errs <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("高并发 SQLite 写入不应报错（含 SQLITE_BUSY）: %v", err)
	}
}
