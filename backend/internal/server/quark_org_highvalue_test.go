package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestUpdateQuarkAccountOrgAndRouteAuth(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	defer db.Close()

	orgA, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "机构甲", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建机构甲失败: %v", err)
	}
	orgB, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "机构乙", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建机构乙失败: %v", err)
	}
	orgInactive, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "停用机构", Kind: "SUPPLIER", Active: false})
	if err != nil {
		t.Fatalf("创建停用机构失败: %v", err)
	}
	grpA, err := st.SaveQuarkGroup(model.QuarkGroup{OrgID: orgA, Name: "甲一组"})
	if err != nil {
		t.Fatalf("创建小组甲失败: %v", err)
	}
	grpB, err := st.SaveQuarkGroup(model.QuarkGroup{OrgID: orgB, Name: "乙一组"})
	if err != nil {
		t.Fatalf("创建小组乙失败: %v", err)
	}

	leadUser, err := st.CreateUser(model.User{
		Username:        "quark_org_edit_lead",
		Nickname:        "内部审核主管",
		Role:            "biz_lead",
		BizLine:         "quark_account",
		AllowedProjects: []string{"quark_account"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建内部审核账号失败: %v", err)
	}
	supUser, err := st.CreateUser(model.User{
		Username:        "quark_org_edit_sup",
		Nickname:        "供应商主理人",
		Role:            "biz_lead",
		DeptCode:        "supplier",
		BizLine:         "quark_supplier",
		AllowedProjects: []string{"quark_account"},
		OrgID:           orgA,
		OrgName:         "机构甲",
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建供应商账号失败: %v", err)
	}

	batch, err := st.SubmitSingleQuarkAccount(orgA, grpA, leadUser.ID, leadUser.Nickname, []string{
		"2026-12-10", "修改机构测试号", "org_edit_01",
		"https://www.xiaohongshu.com/user/profile/orgedit01", "6万", "88", "科技", "张三",
	})
	if err != nil || batch.Accepted != 1 {
		t.Fatalf("创建测试提报账号失败: batch=%+v err=%v", batch, err)
	}
	items, total, err := st.ListQuarkAccounts(store.QuarkAccountFilter{OrgID: orgA, Keyword: "org_edit_01"})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("查询测试提报账号失败: total=%d len=%d err=%v", total, len(items), err)
	}
	accID := items[0].ID

	// 写入一条终审记录与一次人工评级，验证同步更新 org_id，同时验证置空 works 后跨机构仍能回填历史作品数
	if err := st.ReviewSingleQuarkAccount(accID, leadUser.ID, leadUser.Nickname, "APPROVED", "初审通过"); err != nil {
		t.Fatalf("终审通过失败: %v", err)
	}
	if _, err := db.Exec(`UPDATE quark_accounts SET status = 'EXPORTED', works = '' WHERE id = ?`, accID); err != nil {
		t.Fatalf("更新状态失败: %v", err)
	}
	if err := st.SaveCustomerRatingManual(accID, leadUser.ID, leadUser.Nickname, model.CustomerRatingState{
		AuditStatus: "审核通过", Level: "A",
	}, "同步测试"); err != nil {
		t.Fatalf("写入客户评级修正失败: %v", err)
	}

	tokSup := makeAuthToken(t, secret, supUser)
	tokLead := makeAuthToken(t, secret, leadUser)

	// 1. 供应商无权修改账号所属机构（403）
	reqBody, _ := json.Marshal(map[string]any{"orgId": orgB})
	reqSup := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/accounts/%d/org", accID), bytes.NewReader(reqBody))
	reqSup.Header.Set("Authorization", "Bearer "+tokSup)
	recSup := httptest.NewRecorder()
	h.ServeHTTP(recSup, reqSup)
	if recSup.Code != http.StatusForbidden {
		t.Fatalf("供应商修改所属机构应被 403 拦截，实际 %d: %s", recSup.Code, recSup.Body.String())
	}

	// 2. 非法跨机构小组与停用机构应返回 400
	badGrpBody, _ := json.Marshal(map[string]any{"orgId": orgB, "groupId": grpA})
	reqBadGrp := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/accounts/%d/org", accID), bytes.NewReader(badGrpBody))
	reqBadGrp.Header.Set("Authorization", "Bearer "+tokLead)
	recBadGrp := httptest.NewRecorder()
	h.ServeHTTP(recBadGrp, reqBadGrp)
	if recBadGrp.Code != http.StatusBadRequest {
		t.Fatalf("跨机构错误小组应返回 400，实际 %d: %s", recBadGrp.Code, recBadGrp.Body.String())
	}

	inactiveBody, _ := json.Marshal(map[string]any{"orgId": orgInactive})
	reqInactive := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/accounts/%d/org", accID), bytes.NewReader(inactiveBody))
	reqInactive.Header.Set("Authorization", "Bearer "+tokLead)
	recInactive := httptest.NewRecorder()
	h.ServeHTTP(recInactive, reqInactive)
	if recInactive.Code != http.StatusBadRequest {
		t.Fatalf("停用机构应返回 400，实际 %d: %s", recInactive.Code, recInactive.Body.String())
	}

	// 3. 仅传 orgId 切换至机构乙：旧小组自动清零、关联表同步更新、历史 works 回填正常
	reqOk := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/accounts/%d/org", accID), bytes.NewReader(reqBody))
	reqOk.Header.Set("Authorization", "Bearer "+tokLead)
	recOk := httptest.NewRecorder()
	h.ServeHTTP(recOk, reqOk)
	if recOk.Code != http.StatusOK {
		t.Fatalf("内部审核修改机构应成功，实际 %d: %s", recOk.Code, recOk.Body.String())
	}

	updatedItems, _, err := st.ListQuarkAccounts(store.QuarkAccountFilter{OrgID: orgB, Keyword: "org_edit_01"})
	if err != nil || len(updatedItems) != 1 {
		t.Fatalf("机构乙下未查询到已变更账号: len=%d err=%v", len(updatedItems), err)
	}
	if updatedItems[0].OrgID != orgB || updatedItems[0].OrgName != "机构乙" || updatedItems[0].GroupID != 0 {
		t.Fatalf("账号归属变更异常: %+v", updatedItems[0])
	}
	if updatedItems[0].Works != "88" {
		t.Fatalf("跨机构变更后历史 works 回填丢失，期望 88，实际 %q", updatedItems[0].Works)
	}

	var revOrgID, editOrgID int64
	_ = db.QueryRow(`SELECT org_id FROM quark_account_reviews WHERE account_id = ?`, accID).Scan(&revOrgID)
	_ = db.QueryRow(`SELECT org_id FROM quark_customer_edits WHERE account_id = ?`, accID).Scan(&editOrgID)
	if revOrgID != orgB || editOrgID != orgB {
		t.Fatalf("关联表 org_id 未同步更新: review=%d edit=%d want=%d", revOrgID, editOrgID, orgB)
	}

	// 4. 指定机构乙下合法小组 grpB 成功
	withGrpBody, _ := json.Marshal(map[string]any{"orgId": orgB, "groupId": grpB})
	reqWithGrp := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/accounts/%d/org", accID), bytes.NewReader(withGrpBody))
	reqWithGrp.Header.Set("Authorization", "Bearer "+tokLead)
	recWithGrp := httptest.NewRecorder()
	h.ServeHTTP(recWithGrp, reqWithGrp)
	if recWithGrp.Code != http.StatusOK {
		t.Fatalf("指定同机构小组修改失败 %d: %s", recWithGrp.Code, recWithGrp.Body.String())
	}
	updatedWithGrp, _, _ := st.ListQuarkAccounts(store.QuarkAccountFilter{OrgID: orgB, Keyword: "org_edit_01"})
	if len(updatedWithGrp) != 1 || updatedWithGrp[0].GroupID != grpB || updatedWithGrp[0].GroupName != "乙一组" {
		t.Fatalf("小组未正确更新: %+v", updatedWithGrp)
	}
}

func TestAssignQuarkHighValueBatchChunked(t *testing.T) {
	_, st, _ := setupTestServer(t)
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	defer db.Close()

	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "大批量高价值机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}

	const total = 1250
	inputs := make([]store.HighValueBatchInput, 0, total)
	for i := 0; i < total; i++ {
		inputs = append(inputs, store.HighValueBatchInput{
			Item: model.QuarkHighValueItem{
				Platform:   "抖音",
				Nickname:   fmt.Sprintf("高价值测试_%d", i),
				Homepage:   fmt.Sprintf("https://www.douyin.com/user/hv_batch_%d", i),
				URLKey:     fmt.Sprintf("https://www.douyin.com/user/hv_batch_%d", i),
				ExternalID: fmt.Sprintf("hv_batch_%d", i),
			},
		})
	}
	created, _, _, err := st.UpsertQuarkHighValueBatch(inputs)
	if err != nil || created != total {
		t.Fatalf("批量写入高价值账号失败: created=%d err=%v", created, err)
	}

	list, err := st.ListQuarkHighValueScoped(0)
	if err != nil || len(list) != total {
		t.Fatalf("读取高价值列表失败: len=%d err=%v", len(list), err)
	}
	ids := make([]int64, 0, len(list)+1)
	for _, it := range list {
		ids = append(ids, it.ID)
	}
	// 附加一个重复 ID 验证去重逻辑不重复写流转日志
	ids = append(ids, list[0].ID)

	if err := st.AssignQuarkHighValueToOrg(ids, orgID, "大批量高价值机构", "全量下发", "测试主管"); err != nil {
		t.Fatalf("大批量分块派发失败: %v", err)
	}

	assignedList, err := st.ListQuarkHighValueScoped(orgID)
	if err != nil || len(assignedList) != total {
		t.Fatalf("批量派发后机构命中数量不符: got=%d want=%d err=%v", len(assignedList), total, err)
	}
	var evCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM quark_hv_events WHERE action = '定向下发'`).Scan(&evCount); err != nil || evCount != total {
		t.Fatalf("批量派发流转日志条数不符: got=%d want=%d err=%v", evCount, total, err)
	}

	if err := st.AssignQuarkHighValueToOrg(ids, 0, "", "全量收回", "测试主管"); err != nil {
		t.Fatalf("大批量分块收回失败: %v", err)
	}
	afterRecall, err := st.ListQuarkHighValueScoped(orgID)
	if err != nil || len(afterRecall) != 0 {
		t.Fatalf("批量收回后仍残留归属机构账号: len=%d err=%v", len(afterRecall), err)
	}
	var recallEvCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM quark_hv_events WHERE action = '收回公海'`).Scan(&recallEvCount); err != nil || recallEvCount != total {
		t.Fatalf("批量收回流转日志条数不符: got=%d want=%d err=%v", recallEvCount, total, err)
	}
}
