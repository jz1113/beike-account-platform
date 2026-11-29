package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// ==================== 测试辅助 ====================

type testReply struct {
	Success      bool            `json:"success"`
	Msg          string          `json:"msg"`
	ErrorMessage string          `json:"errorMessage"`
	Data         json.RawMessage `json:"data"`
}

// newWorkOrderTestServer 创建基于临时目录 SQLite 的最小 Server；无 CGO 环境自动跳过。
func newWorkOrderTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "work_order_test.db"), DataDir: dir})
	if err != nil {
		if strings.Contains(err.Error(), "CGO") {
			t.Skipf("当前构建未启用 SQLite(CGO)，跳过: %v", err)
		}
		t.Fatalf("初始化测试存储失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, "work-order-test-secret", ""), st
}

func mustCreateWorkOrderTestUser(t *testing.T, st *store.Store, u model.User) *model.User {
	t.Helper()
	created, err := st.CreateUser(u, "Test@12345")
	if err != nil {
		t.Fatalf("创建测试用户 %s 失败: %v", u.Username, err)
	}
	return created
}

func newJdLeadUser(t *testing.T, st *store.Store) *model.User {
	return mustCreateWorkOrderTestUser(t, st, model.User{
		Username: "jd_lead", Nickname: "京东主管", Role: "biz_lead",
		BizLine: "jd_graphic", ProjectScopes: "jd_graphic,jd_video", DeptCode: "jd",
	})
}

func newJdSupplierUser(t *testing.T, st *store.Store) *model.User {
	return mustCreateWorkOrderTestUser(t, st, model.User{
		Username: "jd_supplier", Nickname: "供应商甲", Role: "biz_uploader",
		BizLine: "jd_graphic", ProjectScopes: "jd_graphic", DeptCode: "supplier", OrgID: 2,
		HasExplicitYuntu: true, YuntuEnabled: true,
	})
}

// callAs 以指定用户身份直接调用处理器（绕过 requireAuth，注入与其一致的 claims 与 user 上下文）。
func callAs(t *testing.T, h http.HandlerFunc, u *model.User, method, target string, body any, pathValues map[string]string) (*httptest.ResponseRecorder, testReply) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range pathValues {
		req.SetPathValue(k, v)
	}
	claims := &auth.Claims{
		UserID: u.ID, Username: u.Username, Role: u.Role, BizLine: u.BizLine, DeptCode: u.DeptCode,
		AllowedProjects: u.AllowedProjects, OrgID: u.OrgID, GroupID: u.GroupID,
	}
	ctx := context.WithValue(req.Context(), claimsKey, claims)
	ctx = context.WithValue(ctx, userKey, u)
	rec := httptest.NewRecorder()
	h(rec, req.WithContext(ctx))
	var reply testReply
	_ = json.Unmarshal(rec.Body.Bytes(), &reply)
	return rec, reply
}

func buildWorkOrderItems(n int, withSku bool, prefix string) []map[string]any {
	items := make([]map[string]any, 0, n)
	for i := 1; i <= n; i++ {
		it := map[string]any{
			"title":       fmt.Sprintf("%s种草稿%d", prefix, i),
			"productName": fmt.Sprintf("%s商品%d", prefix, i),
		}
		if withSku {
			it["skuId"] = fmt.Sprintf("%s-SKU-%d", prefix, i)
		}
		items = append(items, it)
	}
	return items
}

func testPngMedia(name string) yuntuembed.ProjectDeliveryMediaItem {
	return yuntuembed.ProjectDeliveryMediaItem{Filename: name, MimeType: "image/png", Data: []byte("fake-png-bytes-" + name)}
}

func assertNoPendingJdDirs(t *testing.T, st *store.Store) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(st.DataDir(), "jd"))
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pending_") {
			t.Fatalf("投递失败后不应残留暂存目录: %s", e.Name())
		}
	}
}

// ==================== 1. 批量派单 → 工单可见性 ====================

func TestBatchWorkOrderDispatchAndVisibility(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	supplier := newJdSupplierUser(t, st)

	// 内部主管派发 2 条京东图文工单
	rec, reply := callAs(t, srv.handleBatchCreateWorkOrders, lead, http.MethodPost, "/api/biz/work-orders/batch", map[string]any{
		"bizLine": "jd_graphic", "idempotencyKey": "batch-1", "items": buildWorkOrderItems(2, true, "A"),
	}, nil)
	if rec.Code != http.StatusOK || !reply.Success {
		t.Fatalf("批量派单应成功: code=%d msg=%s", rec.Code, reply.ErrorMessage)
	}
	var created struct {
		Created int `json:"created"`
	}
	_ = json.Unmarshal(reply.Data, &created)
	if created.Created != 2 {
		t.Fatalf("期望创建 2 条工单，实际 %d", created.Created)
	}

	// 同一幂等键重试不应重复建单
	if rec, _ = callAs(t, srv.handleBatchCreateWorkOrders, lead, http.MethodPost, "/api/biz/work-orders/batch", map[string]any{
		"bizLine": "jd_graphic", "idempotencyKey": "batch-1", "items": buildWorkOrderItems(2, true, "A"),
	}, nil); rec.Code != http.StatusOK {
		t.Fatalf("幂等重试应返回 200，实际 %d", rec.Code)
	}
	all, err := st.ListBizWorkOrders("jd_graphic", 0, "", "", 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("幂等重试后工单总数应保持 2，实际 %d err=%v", len(all), err)
	}

	// 缺 SKU 拒绝；超过 200 条拒绝；外部供应商无权派单
	if rec, _ = callAs(t, srv.handleBatchCreateWorkOrders, lead, http.MethodPost, "/api/biz/work-orders/batch", map[string]any{
		"bizLine": "jd_graphic", "items": buildWorkOrderItems(1, false, "B"),
	}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("缺少 SKU 应返回 400，实际 %d", rec.Code)
	}
	if rec, _ = callAs(t, srv.handleBatchCreateWorkOrders, lead, http.MethodPost, "/api/biz/work-orders/batch", map[string]any{
		"bizLine": "jd_graphic", "items": buildWorkOrderItems(maxWorkOrderBatchSize+1, true, "C"),
	}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("超过 %d 条应返回 400，实际 %d", maxWorkOrderBatchSize, rec.Code)
	}
	if rec, _ = callAs(t, srv.handleBatchCreateWorkOrders, supplier, http.MethodPost, "/api/biz/work-orders/batch", map[string]any{
		"bizLine": "jd_graphic", "items": buildWorkOrderItems(1, true, "D"),
	}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("外部供应商派单应返回 403，实际 %d", rec.Code)
	}
	if all, _ = st.ListBizWorkOrders("jd_graphic", 0, "", "", 0); len(all) != 2 {
		t.Fatalf("被拒绝的请求不得写入工单，实际总数 %d", len(all))
	}

	// 额外为供应商机构 2 派一条专属工单（直接走存储层）
	if _, err := st.CreateBizWorkOrdersBatch([]model.BizWorkOrder{{
		BizLine: "jd_graphic", OrgID: 2, OrgName: "测试供应商", Title: "供应商专属工单", SkuID: "SUP-SKU-1", CreatedBy: "测试",
	}}); err != nil {
		t.Fatalf("创建供应商专属工单失败: %v", err)
	}

	// 列表接口：主管可见全部 3 条；供应商仅见本机构 1 条；供应商越权查询其他业务线 403
	rec, reply = callAs(t, srv.handleListBizWorkOrders, lead, http.MethodGet, "/api/biz/work-orders?bizLine=jd_graphic", nil, nil)
	var leadList []model.BizWorkOrder
	_ = json.Unmarshal(reply.Data, &leadList)
	if rec.Code != http.StatusOK || len(leadList) != 3 {
		t.Fatalf("主管应看到 3 条工单，实际 %d (code=%d)", len(leadList), rec.Code)
	}
	rec, reply = callAs(t, srv.handleListBizWorkOrders, supplier, http.MethodGet, "/api/biz/work-orders?bizLine=jd_graphic", nil, nil)
	var supList []model.BizWorkOrder
	_ = json.Unmarshal(reply.Data, &supList)
	if rec.Code != http.StatusOK || len(supList) != 1 || supList[0].OrgID != 2 {
		t.Fatalf("供应商仅应看到本机构 1 条工单，实际 %d (code=%d)", len(supList), rec.Code)
	}
	if rec, _ = callAs(t, srv.handleListBizWorkOrders, supplier, http.MethodGet, "/api/biz/work-orders?bizLine=meituan_novel", nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("供应商越权查看其他业务线应返回 403，实际 %d", rec.Code)
	}

	// 创作空间视角：供应商仅领取本机构工单；主管可见本项目全部未完结工单；无权项目返回空
	if list, err := st.ListWorkspaceWorkOrders(supplier, "jd_graphic"); err != nil || len(list) != 1 {
		t.Fatalf("供应商创作空间应仅见 1 条工单，实际 %d err=%v", len(list), err)
	}
	if list, err := st.ListWorkspaceWorkOrders(lead, "jd_graphic"); err != nil || len(list) != 3 {
		t.Fatalf("主管创作空间应见 3 条工单，实际 %d err=%v", len(list), err)
	}
	if list, err := st.ListWorkspaceWorkOrders(lead, "meituan_novel"); err != nil || len(list) != 0 {
		t.Fatalf("无权业务线应返回空列表，实际 %d err=%v", len(list), err)
	}
}

// ==================== 2. 投递幂等 + 工单回填 + 质检同步 ====================

func TestDeliverToProjectIdempotencyAndWorkOrderClosure(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	admin, err := st.GetUserByUsername("金卓")
	if err != nil || admin == nil {
		t.Fatalf("读取种子超管失败: %v", err)
	}
	if !srv.isUserYuntuEffective(admin) {
		t.Skip("当前环境超管未开通创作空间权限，跳过投递闭环测试")
	}
	if err := st.SaveBizRuleConfig(model.BizRuleConfig{BizLine: "jd_graphic", EnableDatabankDedup: false}); err != nil {
		t.Fatalf("初始化业务规则失败: %v", err)
	}
	orders, err := st.CreateBizWorkOrdersBatch([]model.BizWorkOrder{{
		BizLine: "jd_graphic", Title: "闭环工单", SkuID: "CLOSE-SKU-1", ProductName: "闭环商品", CreatedBy: "测试",
	}})
	if err != nil || len(orders) != 1 {
		t.Fatalf("创建闭环工单失败: %v", err)
	}
	woID := orders[0].ID

	br := NewYuntuBridge(srv)
	ctx := context.Background()
	items, err := br.ListWorkspaceWorkOrders(ctx, admin.ID, "jd_graphic")
	if err != nil || len(items) != 1 || items[0].ID != woID || items[0].Status != "open" {
		t.Fatalf("创作空间应可见刚派发的工单: items=%v err=%v", items, err)
	}

	input := yuntuembed.ProjectDeliveryInput{
		TargetProject:  "jd_graphic",
		IdempotencyKey: "idem-closure-1",
		WorkOrderID:    strconv.FormatInt(woID, 10),
		MediaItems:     []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("a.png")},
	}
	res1, err := br.DeliverToProject(ctx, admin.ID, input)
	if err != nil || res1.RecordID == "" {
		t.Fatalf("首次投递应成功: %v", err)
	}
	// 工单应回填稿件 ID 并置为 delivered，且工单要求（SKU/标题）已补全到稿件
	wo, _ := st.GetBizWorkOrder(woID)
	if wo == nil || wo.Status != model.WorkOrderStatusDelivered || wo.DeliveredRecordID != res1.RecordID {
		t.Fatalf("工单应置为 delivered 并回填稿件: %+v", wo)
	}
	recordID, _ := strconv.ParseInt(res1.RecordID, 10, 64)
	jdItem, _ := st.GetJdContent(recordID)
	if jdItem == nil || jdItem.SkuID != "CLOSE-SKU-1" || jdItem.Title != "闭环工单" {
		t.Fatalf("稿件应继承工单 SKU 与标题: %+v", jdItem)
	}

	// 同一幂等键重试：返回缓存回执，不重复建档
	res2, err := br.DeliverToProject(ctx, admin.ID, input)
	if err != nil || res2.RecordID != res1.RecordID {
		t.Fatalf("幂等重试应返回同一回执: res1=%s res2=%s err=%v", res1.RecordID, res2.RecordID, err)
	}
	if list, _ := st.ListJdContents("graphic", "", "", "", "", 0); len(list) != 1 {
		t.Fatalf("幂等重试后稿件数应保持 1，实际 %d", len(list))
	}

	// 已完结工单不再出现在创作空间，也不可用新的幂等键重复投递
	if left, _ := br.ListWorkspaceWorkOrders(ctx, admin.ID, "jd_graphic"); len(left) != 0 {
		t.Fatalf("已投递工单不应再出现在创作空间，实际 %d", len(left))
	}
	input.IdempotencyKey = "idem-closure-2"
	if _, err := br.DeliverToProject(ctx, admin.ID, input); err == nil || !strings.Contains(err.Error(), "已完结") {
		t.Fatalf("已完结工单重复投递应被拒绝，实际 err=%v", err)
	}

	// 质检通过 → 工单 approved；撤回待审 → 回到 delivered
	lead := newJdLeadUser(t, st)
	pathVals := map[string]string{"bizType": "graphic"}
	rec, reply := callAs(t, srv.handleBatchAuditJdItems, lead, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": []int64{recordID}, "status": "approved",
	}, pathVals)
	if rec.Code != http.StatusOK {
		t.Fatalf("批量质检通过应成功: %d %s", rec.Code, reply.ErrorMessage)
	}
	if wo, _ = st.GetBizWorkOrder(woID); wo == nil || wo.Status != model.WorkOrderStatusApproved {
		t.Fatalf("质检通过后工单应为 approved: %+v", wo)
	}
	if rec, _ = callAs(t, srv.handleBatchAuditJdItems, lead, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": []int64{recordID}, "status": "pending",
	}, pathVals); rec.Code != http.StatusOK {
		t.Fatalf("撤回待审应成功: %d", rec.Code)
	}
	if wo, _ = st.GetBizWorkOrder(woID); wo == nil || wo.Status != model.WorkOrderStatusDelivered {
		t.Fatalf("撤回待审后工单应回到 delivered: %+v", wo)
	}
}

// ==================== 3. 京东直投校验与原子落盘 ====================

func TestDeliverToJDRejectsMissingSkuAndCleansStaging(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	admin, err := st.GetUserByUsername("金卓")
	if err != nil || admin == nil {
		t.Fatalf("读取种子超管失败: %v", err)
	}
	if !srv.isUserYuntuEffective(admin) {
		t.Skip("当前环境超管未开通创作空间权限，跳过京东直投测试")
	}
	br := NewYuntuBridge(srv)
	ctx := context.Background()

	// 缺 SKU：明确拒绝，且不产生稿件与暂存目录
	_, err = br.DeliverToProject(ctx, admin.ID, yuntuembed.ProjectDeliveryInput{
		TargetProject: "jd_graphic", Title: "无 SKU 稿件",
		MediaItems: []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("nosku.png")},
	})
	if err == nil || !strings.Contains(err.Error(), "SKU") {
		t.Fatalf("缺 SKU 应被拒绝并提示填写 SKU，实际 err=%v", err)
	}
	if list, _ := st.ListJdContents("graphic", "", "", "", "", 0); len(list) != 0 {
		t.Fatalf("缺 SKU 不得产生稿件，实际 %d", len(list))
	}
	assertNoPendingJdDirs(t, st)

	// 业务规则校验失败（图片数不足）：文件已落到暂存目录后必须整体清理，且不留稿件记录
	if err := st.SaveBizRuleConfig(model.BizRuleConfig{BizLine: "jd_graphic", MinImageCount: 5, EnableDatabankDedup: false}); err != nil {
		t.Fatalf("设置业务规则失败: %v", err)
	}
	_, err = br.DeliverToProject(ctx, admin.ID, yuntuembed.ProjectDeliveryInput{
		TargetProject: "jd_graphic", Title: "图片不足稿件", SkuID: "RULE-SKU-1",
		MediaItems: []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("only-one.png")},
	})
	if err == nil || !strings.Contains(err.Error(), "实拍图") {
		t.Fatalf("图片数量不足应被业务规则拦截，实际 err=%v", err)
	}
	if list, _ := st.ListJdContents("graphic", "", "", "", "", 0); len(list) != 0 {
		t.Fatalf("规则校验失败不得残留稿件，实际 %d", len(list))
	}
	assertNoPendingJdDirs(t, st)

	// 规则满足后正常投递：稿件与全部媒体文件齐全，暂存目录已改名为正式 ID 目录
	if err := st.SaveBizRuleConfig(model.BizRuleConfig{BizLine: "jd_graphic", MinImageCount: 2, EnableDatabankDedup: false}); err != nil {
		t.Fatalf("设置业务规则失败: %v", err)
	}
	res, err := br.DeliverToProject(ctx, admin.ID, yuntuembed.ProjectDeliveryInput{
		TargetProject: "jd_graphic", Title: "合规稿件", SkuID: "RULE-SKU-2",
		MediaItems: []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("one.png"), testPngMedia("two.png")},
	})
	if err != nil {
		t.Fatalf("合规投递应成功: %v", err)
	}
	id, _ := strconv.ParseInt(res.RecordID, 10, 64)
	item, _ := st.GetJdContent(id)
	if item == nil || item.MediaCount != 2 || len(res.SavedURLs) != 2 {
		t.Fatalf("稿件应包含 2 个媒体文件: %+v", item)
	}
	for _, f := range item.MediaFiles {
		if _, statErr := os.Stat(filepath.Join(st.DataDir(), "jd", res.RecordID, f.StoredName)); statErr != nil {
			t.Fatalf("媒体文件应已落盘: %s (%v)", f.StoredName, statErr)
		}
	}
	assertNoPendingJdDirs(t, st)
}

// ==================== 4. 美团小说覆盖封面：旧封面快照 + 重置待审 ====================

func TestDeliverToMeituanNovelOverwriteCoverRequeuesReview(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	admin, err := st.GetUserByUsername("金卓")
	if err != nil || admin == nil {
		t.Fatalf("读取种子超管失败: %v", err)
	}
	if !srv.isUserYuntuEffective(admin) {
		t.Skip("当前环境超管未开通创作空间权限，跳过美团小说封面测试")
	}
	const oldCover = "/api/covers/old-cover.png"
	if err := st.SaveBook(model.Book{
		BookID: "BK_WO_COVER_1", BookName: "封面测试书", AuthorName: "测试作者", CoverImageURL: oldCover,
		Introduction: "简介", Cate1Name: "都市", Cate2Name: "日常", BookStatus: 1, Rank: 1, Grade: "A",
		PublishedToMeituan: true, AuditStatus: "approved",
	}); err != nil {
		t.Fatalf("创建已上架测试书籍失败: %v", err)
	}

	br := NewYuntuBridge(srv)
	res, err := br.DeliverToProject(context.Background(), admin.ID, yuntuembed.ProjectDeliveryInput{
		TargetProject: "meituan_novel", BookID: "BK_WO_COVER_1",
		MediaItems: []yuntuembed.ProjectDeliveryMediaItem{testPngMedia("new-cover.png")},
	})
	if err != nil {
		t.Fatalf("覆盖封面应成功: %v", err)
	}
	bk, _ := st.GetBook("BK_WO_COVER_1")
	if bk == nil || bk.CoverImageURL == oldCover || !strings.HasPrefix(bk.CoverImageURL, "/api/covers/cover_") {
		t.Fatalf("封面应已更新为新文件: %+v", bk)
	}
	if bk.AuditStatus != "pending" || bk.PublishedToMeituan {
		t.Fatalf("已上架书籍被覆盖封面后，即使操作者是超管也必须退回待复审并下架: audit=%s published=%v", bk.AuditStatus, bk.PublishedToMeituan)
	}
	if _, statErr := os.Stat(filepath.Join(st.DataDir(), "covers", strings.TrimPrefix(bk.CoverImageURL, "/api/covers/"))); statErr != nil {
		t.Fatalf("新封面文件应已落盘: %v", statErr)
	}
	if len(res.SavedURLs) != 1 || res.SavedURLs[0] != bk.CoverImageURL {
		t.Fatalf("回执应返回新封面地址: %+v", res.SavedURLs)
	}

	logs, _, err := st.ListBizLogs("meituan_novel", 0, "云图直投封面", "", 1, 20)
	if err != nil || len(logs) == 0 {
		t.Fatalf("应记录云图直投封面审计日志: err=%v", err)
	}
	if !strings.Contains(logs[0].Detail, oldCover) || !strings.Contains(logs[0].Detail, "->") || !strings.Contains(logs[0].Detail, bk.CoverImageURL) {
		t.Fatalf("审计日志应包含旧封面 -> 新封面快照，实际: %s", logs[0].Detail)
	}
}

// ==================== 5. 批量质检守卫 ====================

func TestBatchAuditJdItemsGuards(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	supplier := newJdSupplierUser(t, st)
	pathVals := map[string]string{"bizType": "graphic"}

	newApproved := func(sku, title string) int64 {
		id, err := st.SaveJdContent(model.JdContentItem{
			BizType: "graphic", SkuID: sku, Title: title, AuditStatus: "pending", OrgName: "自营团队",
		})
		if err != nil {
			t.Fatalf("创建稿件失败: %v", err)
		}
		if _, err := st.AuditJdContents("graphic", []int64{id}, "approved", "", "测试"); err != nil {
			t.Fatalf("预置质检通过失败: %v", err)
		}
		return id
	}
	onlineID := newApproved("AUD-SKU-1", "已外投稿件")
	offlineID := newApproved("AUD-SKU-2", "未外投稿件")
	if err := st.SetJdContentOnline(onlineID, "graphic", true, "ONLINE-1"); err != nil {
		t.Fatalf("标记外投上线失败: %v", err)
	}

	// 撤回待审的批次含已外投上线稿件：整批拒绝，且其他稿件不得被部分修改
	rec, reply := callAs(t, srv.handleBatchAuditJdItems, lead, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": []int64{onlineID, offlineID}, "status": "pending",
	}, pathVals)
	if rec.Code != http.StatusBadRequest || !strings.Contains(reply.ErrorMessage, "取消外投") {
		t.Fatalf("含已外投稿件的撤回应被拒绝: code=%d msg=%s", rec.Code, reply.ErrorMessage)
	}
	if it, _ := st.GetJdContent(offlineID); it == nil || it.AuditStatus != "approved" {
		t.Fatalf("整批被拒后未外投稿件应保持 approved: %+v", it)
	}

	// 单独撤回未外投稿件成功，并为其写入含真实机构/标题的审计日志
	rec, reply = callAs(t, srv.handleBatchAuditJdItems, lead, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": []int64{offlineID}, "status": "pending", "note": "补充素材",
	}, pathVals)
	if rec.Code != http.StatusOK {
		t.Fatalf("撤回未外投稿件应成功: code=%d msg=%s", rec.Code, reply.ErrorMessage)
	}
	if it, _ := st.GetJdContent(offlineID); it == nil || it.AuditStatus != "pending" {
		t.Fatalf("稿件应被撤回为 pending: %+v", it)
	}
	logs, _, err := st.ListBizLogs("jd_graphic", 0, "批量质检", "未外投稿件", 1, 20)
	if err != nil || len(logs) == 0 {
		t.Fatalf("应为实际变更的稿件写入逐条审计日志: err=%v", err)
	}
	if logs[0].TargetTitle != "未外投稿件" || logs[0].OrgName != "自营团队" {
		t.Fatalf("审计日志应带真实标题与机构: %+v", logs[0])
	}

	// 超过 200 条拒绝；外部供应商无权批量质检
	tooMany := make([]int64, 0, maxJdBatchAuditSize+1)
	for i := 1; i <= maxJdBatchAuditSize+1; i++ {
		tooMany = append(tooMany, int64(i))
	}
	if rec, _ = callAs(t, srv.handleBatchAuditJdItems, lead, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": tooMany, "status": "approved",
	}, pathVals); rec.Code != http.StatusBadRequest {
		t.Fatalf("超过 %d 条应返回 400，实际 %d", maxJdBatchAuditSize, rec.Code)
	}
	if rec, _ = callAs(t, srv.handleBatchAuditJdItems, supplier, http.MethodPost, "/api/jd/graphic/audit-batch", map[string]any{
		"ids": []int64{offlineID}, "status": "approved",
	}, pathVals); rec.Code != http.StatusForbidden {
		t.Fatalf("外部供应商批量质检应返回 403，实际 %d", rec.Code)
	}
}
