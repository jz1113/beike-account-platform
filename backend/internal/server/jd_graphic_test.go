package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type mockJdCollector struct {
	called int
	fail   error
}

func (m *mockJdCollector) SyncUserQuota(context.Context, *model.User) error { return nil }
func (m *mockJdCollector) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, false
}
func (m *mockJdCollector) SyncChannels(context.Context) error { return nil }
func (m *mockJdCollector) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (m *mockJdCollector) CollectEcommerceProduct(_ context.Context, _ *http.Request, skuOrURL, _, _ string, _ bool) (*model.JdSkuPoolItem, int, error) {
	m.called++
	if m.fail != nil {
		return nil, http.StatusBadGateway, m.fail
	}
	return &model.JdSkuPoolItem{
		CollectedTitle: "华为 MateDock 3 多功能扩展坞 官方自营",
		CoverURL:       "https://img10.360buyimg.com/n1/s450x450_jfs/t1/mock.jpg",
		Price:          299,
		Brand:          "华为（HUAWEI）",
		ShopName:       "华为京东自营官方旗舰店",
		MainImages:     []string{"https://img10.360buyimg.com/n1/s450x450_jfs/t1/mock.jpg"},
		Props:          map[string]string{"接口": "Type-C / HDMI / USB3.0", "颜色": "白色"},
		CollectStatus:  "success",
		CollectSource:  "mock-wanbang",
		CollectedAt:    1700000000000,
	}, http.StatusOK, nil
}

func TestJdSkuNormalizeClampAndMaxQuota(t *testing.T) {
	if got := store.NormalizeJdSkuID(`="100007751145"`); got != "100007751145" {
		t.Fatalf("公式包裹 SKU 清洗失败，实际: %q", got)
	}
	if got := store.NormalizeJdSkuID("https://item.jd.com/100014541175.html"); got != "100014541175" {
		t.Fatalf("URL 提取 SKU 失败，实际: %q", got)
	}
	if store.ClampJdMaxCount(0) != 1 || store.ClampJdMaxCount(99) != 5 || store.ClampJdMaxCount(3) != 3 {
		t.Fatalf("ClampJdMaxCount 边界错误")
	}

	st, err := store.New(filepath.Join(t.TempDir(), "jd_sku.db"))
	if err != nil {
		t.Fatalf("初始化临时数据库失败: %v", err)
	}
	defer st.Close()

	_, err = st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:    `="100007751145"`,
		SkuName:  "华为 MateDock 3 扩展坞",
		CatL1:    "电脑、办公",
		CatL2:    "外设产品",
		CatL3:    "扩展坞",
		MaxCount: 2,
	})
	if err != nil {
		t.Fatalf("写入 SKU 池失败: %v", err)
	}

	// 第 1、2 条均应成功并自动分配槽位 1、2
	id1, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", Title: "桌面一根线搞定双屏输出", BodyText: "实测扩展坞接口稳不掉帧。",
	})
	if err != nil || id1 <= 0 {
		t.Fatalf("第 1 条图文写入失败: %v", err)
	}
	id2, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", Title: "出差背包里的轻薄扩展坞", BodyText: "重量轻便塞包里不占地。",
	})
	if err != nil || id2 <= 0 {
		t.Fatalf("第 2 条图文写入失败: %v", err)
	}
	// 第 3 条超过该 SKU 的 maxCount=2 应被拦截
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", Title: "超额第3条", BodyText: "应被拦截",
	}); err == nil {
		t.Fatalf("超出单 SKU 最大可制作数时应拦截写入")
	}

	// 四档质检流转：excellent -> approved，low_quality -> rejected
	if _, err := st.AuditJdContentsWithGrade("graphic", []int64{id1}, "", "excellent", "优质标杆", "质检员"); err != nil {
		t.Fatalf("标记优质失败: %v", err)
	}
	if _, err := st.AuditJdContentsWithGrade("graphic", []int64{id2}, "", "low_quality", "画面偏暗", "质检员"); err != nil {
		t.Fatalf("标记低质失败: %v", err)
	}
	it1, _ := st.GetJdContent(id1)
	it2, _ := st.GetJdContent(id2)
	if it1 == nil || it1.AuditStatus != "approved" || it1.QualityGrade != "excellent" || it1.SlotIndex != 1 {
		t.Fatalf("id1 状态或槽位异常: %+v", it1)
	}
	if it2 == nil || it2.AuditStatus != "rejected" || it2.QualityGrade != "low_quality" || it2.SlotIndex != 2 {
		t.Fatalf("id2 状态或槽位异常: %+v", it2)
	}
}

func TestJdSkuImportCollectAndAiStatus(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	collector := &mockJdCollector{}
	srv.SetYuntuHook(collector)

	// 1. 构建 6 列真实分配表 .xlsx 并上传导入
	xl := excelize.NewFile()
	defer xl.Close()
	sheet := xl.GetSheetName(0)
	headers := []string{"商品一级分类名称", "商品二级分类名称", "商品三级分类名称", "商品sku编号", "Sku名称", "最大可制作"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = xl.SetCellValue(sheet, cell, h)
	}
	rows := [][]any{
		{"电脑、办公", "外设产品", "扩展坞", `="100007751145"`, "华为 MateDock 3 扩展坞", 2},
		{"电脑、办公", "电脑组件", "CPU", `="100014541175"`, "英特尔 i5-12600K 处理器", 9},
	}
	for rIdx, row := range rows {
		for cIdx, v := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+2)
			_ = xl.SetCellValue(sheet, cell, v)
		}
	}
	xlBuf, err := xl.WriteToBuffer()
	if err != nil {
		t.Fatalf("生成 Excel 缓冲失败: %v", err)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "分配测试.xlsx")
	if err != nil {
		t.Fatalf("创建表单文件失败: %v", err)
	}
	_, _ = fw.Write(xlBuf.Bytes())
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/skus/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	claims := &auth.Claims{
		UserID: lead.ID, Username: lead.Username, Role: lead.Role, BizLine: lead.BizLine, DeptCode: lead.DeptCode,
		AllowedProjects: lead.AllowedProjects, OrgID: lead.OrgID, GroupID: lead.GroupID,
	}
	ctx := context.WithValue(req.Context(), claimsKey, claims)
	ctx = context.WithValue(ctx, userKey, lead)
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	srv.handleImportJdSkus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("导入 6 列 Excel 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 查询 SKU 列表验证清洗后 SKU 与 maxCount=5 钳制
	listRec, listReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("查询 SKU 池失败: %d %s", listRec.Code, listReply.ErrorMessage)
	}
	rawData, _ := json.Marshal(listReply.Data)
	var listPayload struct {
		Items []model.JdSkuPoolItem `json:"items"`
	}
	_ = json.Unmarshal(rawData, &listPayload)
	if len(listPayload.Items) != 2 {
		t.Fatalf("期望导入 2 条 SKU，实际 %d", len(listPayload.Items))
	}
	if listPayload.Items[0].SkuID != "100007751145" || listPayload.Items[0].MaxCount != 2 {
		t.Fatalf("第 1 条 SKU 清洗异常: %+v", listPayload.Items[0])
	}
	if listPayload.Items[1].SkuID != "100014541175" || listPayload.Items[1].MaxCount != 5 {
		t.Fatalf("第 2 条 SKU 上限钳制异常（9 应钳制为 5）: %+v", listPayload.Items[1])
	}

	// 3. 触发单条商品采集并验证持久化落库
	colRec, colReply := callAs(t, srv.handleCollectJdSku, lead, http.MethodPost, "/api/jd/graphic/skus/1/collect", map[string]any{}, map[string]string{"id": "1"})
	if colRec.Code != http.StatusOK || collector.called != 1 {
		t.Fatalf("触发 SKU 采集失败: code=%d called=%d msg=%s", colRec.Code, collector.called, colReply.ErrorMessage)
	}
	collected, _ := st.GetJdSkuPoolItem(1)
	if collected == nil || collected.CollectStatus != "success" || collected.Price != 299 || collected.Brand != "华为（HUAWEI）" {
		t.Fatalf("采集结果未正确持久化: %+v", collected)
	}

	// 4. 查询 AI 状态接口（未上传正式生成 Skill 时应返回 builtin_sop_planner）
	aiRec, aiReply := callAs(t, srv.handleGetJdGraphicAiStatus, lead, http.MethodGet, "/api/jd/graphic/ai-status", nil, nil)
	if aiRec.Code != http.StatusOK {
		t.Fatalf("查询 AI 状态失败: %d %s", aiRec.Code, aiReply.ErrorMessage)
	}
	aiBytes, _ := json.Marshal(aiReply.Data)
	if !bytes.Contains(aiBytes, []byte("builtin_sop_planner")) {
		t.Fatalf("期望返回 builtin_sop_planner 预研引擎标识，实际: %s", string(aiBytes))
	}
}

func TestJdSkuPreviewDetailManualCollectAndExport(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	collector := &mockJdCollector{}
	srv.SetYuntuHook(collector)

	// 1. 预解析预览 dryRun=1（不应提前写入数据库，且识别出超 5 条限流和 SOP 禁做警告）
	rawPaste := "电脑、办公\t外设产品\t扩展坞\t100007751145\t华为扩展坞\t8\n服饰内衣\t内衣\t文胸\t100099998888\t舒适无痕文胸\t3"
	dryRec, dryReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?dryRun=1", map[string]any{
		"rawText": rawPaste,
		"dryRun":  true,
	}, nil)
	if dryRec.Code != http.StatusOK {
		t.Fatalf("预解析预览失败: code=%d msg=%s", dryRec.Code, dryReply.ErrorMessage)
	}
	dryBytes, _ := json.Marshal(dryReply.Data)
	var dryOut struct {
		DryRun       bool `json:"dryRun"`
		TotalRows    int  `json:"totalRows"`
		WillCreate   int  `json:"willCreate"`
		ClampedCount int  `json:"clampedCount"`
		RiskCount    int  `json:"riskCount"`
		TotalSlots   int  `json:"totalSlots"`
	}
	_ = json.Unmarshal(dryBytes, &dryOut)
	if !dryOut.DryRun || dryOut.TotalRows != 2 || dryOut.WillCreate != 2 || dryOut.ClampedCount != 1 || dryOut.RiskCount != 1 || dryOut.TotalSlots != 8 {
		t.Fatalf("干跑预览统计不符合预期: %+v", dryOut)
	}
	// 确认干跑未写入数据库
	existingBefore, _ := st.ListJdSkuPoolWithItems(0, "", "", "", "", "", "", 0)
	if len(existingBefore) != 0 {
		t.Fatalf("dryRun=1 不应写入数据库，实际写入 %d 条", len(existingBefore))
	}

	// 2. 正式入库 2 条 SKU
	impRec, _ := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import", map[string]any{
		"rawText": rawPaste,
	}, nil)
	if impRec.Code != http.StatusOK {
		t.Fatalf("正式导入失败: %d", impRec.Code)
	}

	// 3. 验证单条详情与上下导航接口
	detRec, detReply := callAs(t, srv.handleGetJdSkuDetail, lead, http.MethodGet, "/api/jd/graphic/skus/1", nil, map[string]string{"id": "1"})
	if detRec.Code != http.StatusOK {
		t.Fatalf("查询单条详情失败: %d %s", detRec.Code, detReply.ErrorMessage)
	}
	detBytes, _ := json.Marshal(detReply.Data)
	var detOut store.JdSkuPoolDetailResult
	_ = json.Unmarshal(detBytes, &detOut)
	if detOut.Item == nil || detOut.Item.SkuID != "100007751145" || detOut.Position != 1 || detOut.Total != 2 || detOut.NextID != 2 {
		t.Fatalf("详情分页信息异常: %+v", detOut)
	}

	// 4. 测试 ParseJdSpecText 与人工采编建档
	specMap := store.ParseJdSpecText("品牌：华为\n型号\tMateDock 3\n分辨率: 4K@60Hz")
	if specMap["品牌"] != "华为" || specMap["型号"] != "MateDock 3" || specMap["分辨率"] != "4K@60Hz" {
		t.Fatalf("规格文本解析结果异常: %+v", specMap)
	}
	manRec, manReply := callAs(t, srv.handleManualCollectJdSku, lead, http.MethodPost, "/api/jd/graphic/skus/1/manual-collect", map[string]any{
		"collectedTitle": "华为 MateDock 3 多功能扩展坞 白色",
		"price":          269,
		"rawSpecText":    "品牌：华为\n接口类型：Type-C / HDMI / USB3.0\n重量：约98g",
		"mainImages":     []string{"https://img10.360buyimg.com/n1/s450x450_jfs/t1/manual.jpg"},
	}, map[string]string{"id": "1"})
	if manRec.Code != http.StatusOK {
		t.Fatalf("人工采编建档失败: %d %s", manRec.Code, manReply.ErrorMessage)
	}
	savedSku, _ := st.GetJdSkuPoolItem(1)
	if savedSku == nil || savedSku.CollectStatus != "manual" || savedSku.Brand != "华为" || savedSku.Props["重量"] != "约98g" {
		t.Fatalf("人工建档未持久化预期字段: %+v", savedSku)
	}

	// 5. 测试万邦测试连接与 Excel 导出
	probeRec, probeReply := callAs(t, srv.handleTestJdWanbangConfig, lead, http.MethodPost, "/api/jd/graphic/wanbang-config/test", map[string]any{
		"apiKey":    "test-k",
		"apiSecret": "test-s",
		"skuId":     "100007751145",
	}, nil)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("万邦测试连接失败: %d %s", probeRec.Code, probeReply.ErrorMessage)
	}

	expReq := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/skus/export.xlsx", nil)
	expClaims := &auth.Claims{
		UserID: lead.ID, Username: lead.Username, Role: lead.Role, BizLine: lead.BizLine, DeptCode: lead.DeptCode,
		AllowedProjects: lead.AllowedProjects, OrgID: lead.OrgID, GroupID: lead.GroupID,
	}
	expCtx := context.WithValue(expReq.Context(), claimsKey, expClaims)
	expCtx = context.WithValue(expCtx, userKey, lead)
	expRec := httptest.NewRecorder()
	srv.handleExportJdSkusXlsx(expRec, expReq.WithContext(expCtx))
	if expRec.Code != http.StatusOK || expRec.Body.Len() < 1000 {
		t.Fatalf("SKU 池导出 Excel 异常: code=%d size=%d", expRec.Code, expRec.Body.Len())
	}
}

func TestJdSkuDailySheetsAndThreeDayCycleNodes(t *testing.T) {
	if got := store.ExtractDateFromFilename("分配_2026-12-01.xlsx", 2026); got != "2026-12-01" {
		t.Fatalf("文件名完整日期识别失败: %q", got)
	}
	if got := store.ExtractDateFromFilename("12.03京东图文分配.xlsx", 2026); got != "2026-12-03" {
		t.Fatalf("文件名短日期识别失败: %q", got)
	}

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	// 1. 分别导入 11-30、12-01（同属第 1 节点）和 12-03（第 2 节点）三天的分配表，且包含相同 SKU
	day1 := "电脑、办公\t外设产品\t扩展坞\t100007751145\t华为扩展坞\t1"
	day2 := "电脑、办公\t外设产品\t扩展坞\t100007751145\t华为扩展坞\t2"
	day4 := "电脑、办公\t电脑组件\tCPU\t100014541175\t英特尔CPU\t3"

	callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import", map[string]any{
		"rawText": day1, "assignDate": "2026-11-30", "sourceSheet": "11月30日表.xlsx",
	}, nil)
	callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import", map[string]any{
		"rawText": day2, "assignDate": "2026-12-01", "sourceSheet": "12月01日表.xlsx",
	}, nil)
	callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import", map[string]any{
		"rawText": day4, "assignDate": "2026-12-03", "sourceSheet": "12月03日表.xlsx",
	}, nil)

	// 2. 验证返回 2 个三天节点，且同一 SKU 跨日不覆盖、各自拥有独立 ID
	listRec, listReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("列表查询失败: %d %s", listRec.Code, listReply.ErrorMessage)
	}
	raw, _ := json.Marshal(listReply.Data)
	var out struct {
		Items    []model.JdSkuPoolItem `json:"items"`
		Schedule struct {
			EffectiveAnchorDate string                     `json:"effectiveAnchorDate"`
			Nodes               []model.JdCycleNodeSummary `json:"nodes"`
		} `json:"schedule"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Items) != 3 {
		t.Fatalf("相同 SKU 跨日导入应保留 3 条独立记录，实际 %d", len(out.Items))
	}
	if out.Schedule.EffectiveAnchorDate != "2026-11-30" || len(out.Schedule.Nodes) != 2 {
		t.Fatalf("三天节点计算异常: anchor=%s nodes=%d", out.Schedule.EffectiveAnchorDate, len(out.Schedule.Nodes))
	}
	if out.Schedule.Nodes[0].ImportedDays != 2 || len(out.Schedule.Nodes[0].Days) != 3 {
		t.Fatalf("第 1 节点应包含 3 个自然日且已导表 2 天: %+v", out.Schedule.Nodes[0])
	}
	if out.Schedule.Nodes[1].NodeIndex != 2 || out.Schedule.Nodes[1].StartDate != "2026-12-03" {
		t.Fatalf("第 2 节点边界错误: %+v", out.Schedule.Nodes[1])
	}

	// 找到 11-30 与 12-01 的两个同 SKU 池记录 ID
	var idDay1, idDay2 int64
	for _, it := range out.Items {
		if it.AssignDate == "2026-11-30" {
			idDay1 = it.ID
		} else if it.AssignDate == "2026-12-01" {
			idDay2 = it.ID
		}
	}

	// 3. 验证成片通过 skuPoolId 按日期隔离：11-30 写满 1 篇后拦截，但 12-01 仍可写入
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", SkuPoolID: idDay1, AssignDate: "2026-11-30",
		Title: "11月30日首篇成片，接口稳定流畅", BodyText: "今天先实测这台扩展坞的多口传输表现，非常稳定。",
	}); err != nil {
		t.Fatalf("11-30 日表首篇成片保存失败: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", SkuPoolID: idDay1, AssignDate: "2026-11-30",
		Title: "11月30日超额第2篇", BodyText: "应被 maxCount=1 拦截",
	}); err == nil {
		t.Fatalf("11-30 日表上限 1 篇应拦截超额写入")
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType: "graphic", SkuID: "100007751145", SkuPoolID: idDay2, AssignDate: "2026-12-01",
		Title: "12月01日新日表成片，互不串表", BodyText: "次日分配表同 SKU 应独立统计配额与成片。",
	}); err != nil {
		t.Fatalf("12-01 日表成片写入被误拦截: %v", err)
	}

	// 4. 验证按 nodeKey 筛选（第 1 节点仅含 11-30 与 12-01 共 2 条）
	nodeRec, nodeReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?nodeKey="+out.Schedule.Nodes[0].NodeKey, nil, nil)
	if nodeRec.Code != http.StatusOK {
		t.Fatalf("按 nodeKey 筛选失败: %d", nodeRec.Code)
	}
	nRaw, _ := json.Marshal(nodeReply.Data)
	var nOut struct {
		Items []model.JdSkuPoolItem `json:"items"`
	}
	_ = json.Unmarshal(nRaw, &nOut)
	if len(nOut.Items) != 2 {
		t.Fatalf("第 1 节点筛选应返回 2 条日表记录，实际 %d", len(nOut.Items))
	}
}

func TestJdSkuFiveColDefaultOneAndApplianceRiskFilter(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	// 1. 5 列无「最大可制作」列的分配表应默认 maxCount = 1，且家电内衣洗衣机/雾化加湿器不被误判为禁做类目
	xl := excelize.NewFile()
	defer xl.Close()
	sheet := xl.GetSheetName(0)
	headers := []string{"商品一级分类名称", "商品二级分类名称", "商品三级分类名称", "商品sku编号", "Sku名称"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = xl.SetCellValue(sheet, cell, h)
	}
	data := [][]any{
		{"家用电器", "大 家 电", "迷你洗衣机", "10133341129290", "扬子迷你洗衣机全自动小型内衣内裤懒人洗衣机"},
		{"家用电器", "生活电器", "加湿器", "10011223344556", "美的加湿器卧室婴儿空气加湿器桌面低噪雾化器"},
		{"服饰内衣", "内衣", "文胸", "100099998888", "舒适无痕文胸"},
	}
	for rIdx, row := range data {
		for cIdx, v := range row {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+2)
			_ = xl.SetCellValue(sheet, cell, v)
		}
	}
	xlBuf, err := xl.WriteToBuffer()
	if err != nil {
		t.Fatalf("生成 5 列 Excel 缓冲失败: %v", err)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "sku.xlsx")
	if err != nil {
		t.Fatalf("创建表单文件失败: %v", err)
	}
	_, _ = fw.Write(xlBuf.Bytes())
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/skus/import?assignDate=2026-11-30", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	claims := &auth.Claims{
		UserID: lead.ID, Username: lead.Username, Role: lead.Role, BizLine: lead.BizLine, DeptCode: lead.DeptCode,
		AllowedProjects: lead.AllowedProjects, OrgID: lead.OrgID, GroupID: lead.GroupID,
	}
	ctx := context.WithValue(req.Context(), claimsKey, claims)
	ctx = context.WithValue(ctx, userKey, lead)
	rec := httptest.NewRecorder()
	srv.handleImportJdSkus(rec, req.WithContext(ctx))
	if rec.Code != http.StatusOK {
		t.Fatalf("导入 5 列 Excel 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}

	listRec, listReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?catL2=大%20家%20电", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("按二级类目查询失败: %d %s", listRec.Code, listReply.ErrorMessage)
	}
	raw, _ := json.Marshal(listReply.Data)
	var out struct {
		Items      []model.JdSkuPoolItem `json:"items"`
		Categories struct {
			CatL3 []string `json:"catL3"`
		} `json:"categories"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Items) != 1 || out.Items[0].MaxCount != 1 || out.Items[0].ForbiddenRisk != "" {
		t.Fatalf("家电内衣洗衣机默认值或误报判定异常: %+v", out.Items)
	}
	if len(out.Categories.CatL3) != 1 || out.Categories.CatL3[0] != "迷你洗衣机" {
		t.Fatalf("二级类目筛选时三级类目联动收敛异常: %+v", out.Categories.CatL3)
	}

	allRec, allReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if allRec.Code != http.StatusOK {
		t.Fatalf("全量查询失败: %d", allRec.Code)
	}
	allRaw, _ := json.Marshal(allReply.Data)
	var allOut struct {
		Items []model.JdSkuPoolItem `json:"items"`
	}
	_ = json.Unmarshal(allRaw, &allOut)
	if len(allOut.Items) != 3 {
		t.Fatalf("期望 3 条 SKU，实际 %d", len(allOut.Items))
	}
	for _, it := range allOut.Items {
		if it.MaxCount != 1 {
			t.Fatalf("5 列默认条数应为 1，实际 %s -> %d", it.SkuID, it.MaxCount)
		}
		if it.SkuID == "10011223344556" && it.ForbiddenRisk != "" {
			t.Fatalf("空气加湿器不应误判医疗器械: %+v", it)
		}
		if it.SkuID == "100099998888" && it.ForbiddenRisk == "" {
			t.Fatalf("服饰内衣>内衣>文胸 应保留禁做风险提醒")
		}
	}
}

func TestJdSkuImage800AndBackgroundCollectJob(t *testing.T) {
	want := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/590363/33/8315/demo.jpg"
	cases := []string{
		"https://img13.360buyimg.com/n1/s450x450_jfs/t1/590363/33/8315/demo.jpg",
		"//img10.360buyimg.com/n7/jfs/t1/590363/33/8315/demo.jpg!q70.dpg",
		"https://img14.360buyimg.com/pcpubliccms/s1440x1440_jfs/t1/590363/33/8315/demo.jpg.webp",
		"jfs/t1/590363/33/8315/demo.jpg.dpg",
	}
	for _, raw := range cases {
		if got := store.NormalizeJdImage800(raw); got != want {
			t.Fatalf("NormalizeJdImage800(%q) = %q, want %q", raw, got, want)
		}
	}

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	collector := &mockJdCollector{}
	srv.SetYuntuHook(collector)
	if err := st.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    "test-key",
		APISecret: "test-secret",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("保存测试万邦配置失败: %v", err)
	}

	_, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, []model.JdSkuPoolItem{
		{SkuID: "100001112221", SkuName: "美的冰箱 A", CatL1: "家用电器", CatL2: "大 家 电", CatL3: "冰箱", MaxCount: 1, AssignDate: "2026-11-30"},
		{SkuID: "100001112222", SkuName: "容声冰箱 B", CatL1: "家用电器", CatL2: "大 家 电", CatL3: "冰箱", MaxCount: 1, AssignDate: "2026-11-30"},
		{SkuID: "100001112223", SkuName: "海尔洗衣机 C", CatL1: "家用电器", CatL2: "大 家 电", CatL3: "洗衣机", MaxCount: 1, AssignDate: "2026-11-30"},
	})
	if err != nil {
		t.Fatalf("批量写入测试 SKU 失败: %v", err)
	}

	startRec, startReply := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"catL3":       "冰箱",
		"concurrency": 2,
	}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("启动后台批量采集失败: %d %s", startRec.Code, startReply.ErrorMessage)
	}

	deadline := time.Now().Add(5 * time.Second)
	var finalJob jdCollectJobStatus
	for time.Now().Before(deadline) {
		getRec, getReply := callAs(t, srv.handleGetJdCollectJob, lead, http.MethodGet, "/api/jd/graphic/skus/collect-job", nil, nil)
		if getRec.Code != http.StatusOK {
			t.Fatalf("查询后台采集任务失败: %d", getRec.Code)
		}
		b, _ := json.Marshal(getReply.Data)
		_ = json.Unmarshal(b, &finalJob)
		if !finalJob.Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalJob.Running || finalJob.Total != 2 || finalJob.Succeeded != 2 || finalJob.Failed != 0 {
		t.Fatalf("冰箱类目后台采集状态异常: %+v", finalJob)
	}

	fridges, _ := st.ListJdSkuPoolScoped(lead.OrgID, "", "", "", "", "冰箱", "", "", "", 0)
	if len(fridges) != 2 || fridges[0].CollectStatus != "success" || fridges[1].CollectStatus != "success" {
		t.Fatalf("冰箱类目采集状态未落库: %+v", fridges)
	}
	wantMock800 := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/mock.jpg"
	if fridges[0].CoverURL != wantMock800 {
		t.Fatalf("采集主图未清洗为 800x800，实际: %q", fridges[0].CoverURL)
	}
}

type flakyRetryCollector struct {
	mu       sync.Mutex
	attempts map[string]int
}

func (f *flakyRetryCollector) SyncUserQuota(context.Context, *model.User) error { return nil }
func (f *flakyRetryCollector) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, false
}
func (f *flakyRetryCollector) SyncChannels(context.Context) error { return nil }
func (f *flakyRetryCollector) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (f *flakyRetryCollector) CollectEcommerceProduct(_ context.Context, _ *http.Request, skuOrURL, _, _ string, _ bool) (*model.JdSkuPoolItem, int, error) {
	f.mu.Lock()
	if f.attempts == nil {
		f.attempts = make(map[string]int)
	}
	f.attempts[skuOrURL]++
	n := f.attempts[skuOrURL]
	f.mu.Unlock()

	if skuOrURL == "100009990001" && n <= 3 {
		if n == 1 {
			return nil, http.StatusNotFound, errors.New("该商品未返回查询结果，请检查商品是否存在或已下架")
		}
		return nil, http.StatusTooManyRequests, errors.New("万邦采集接口请求受限，请稍后重试")
	}
	if skuOrURL == "100009990002" {
		return nil, http.StatusBadGateway, errors.New("连接万邦采集接口失败，请稍后重试")
	}
	return &model.JdSkuPoolItem{
		CollectedTitle: "户外强光头灯",
		CoverURL:       "https://img10.360buyimg.com/n1/s450x450_jfs/t1/mock.jpg",
		Price:          89,
		Brand:          "探路蜂",
		MainImages:     []string{"https://img10.360buyimg.com/n1/s450x450_jfs/t1/mock.jpg"},
		CollectStatus:  "success",
		CollectSource:  "mock-wanbang",
		CollectedAt:    1700000000000,
	}, http.StatusOK, nil
}

func TestJdSkuDateRangeFilterAndMax10RetryCollectJob(t *testing.T) {
	origBase, origExtra, origMax := jdCollectRetryBaseDelay, jdCollectRateLimitExtraDelay, jdCollectRetryMaxDelay
	jdCollectRetryBaseDelay = 15 * time.Millisecond
	jdCollectRateLimitExtraDelay = 20 * time.Millisecond
	jdCollectRetryMaxDelay = 60 * time.Millisecond
	defer func() {
		jdCollectRetryBaseDelay = origBase
		jdCollectRateLimitExtraDelay = origExtra
		jdCollectRetryMaxDelay = origMax
	}()

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	collector := &flakyRetryCollector{}
	srv.SetYuntuHook(collector)
	if err := st.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    "test-key",
		APISecret: "test-secret",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("保存测试万邦配置失败: %v", err)
	}

	_, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, []model.JdSkuPoolItem{
		{SkuID: "100009990001", SkuName: "重试第4次成功商品", CatL1: "运动户外", CatL2: "户外装备/旅行用品", CatL3: "户外照明", MaxCount: 1, AssignDate: "2026-11-28"},
		{SkuID: "100009990002", SkuName: "连续10次失败商品", CatL1: "运动户外", CatL2: "户外装备/旅行用品", CatL3: "户外照明", MaxCount: 1, AssignDate: "2026-11-29"},
		{SkuID: "100009990003", SkuName: "区间外商品", CatL1: "运动户外", CatL2: "户外装备/旅行用品", CatL3: "睡袋/吊床", MaxCount: 1, AssignDate: "2026-11-25"},
	})
	if err != nil {
		t.Fatalf("批量写入测试 SKU 失败: %v", err)
	}

	listRec, listReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?startDate=2026-11-28&endDate=2026-11-29", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("日期区间筛选失败: %d %s", listRec.Code, listReply.ErrorMessage)
	}
	rawList, _ := json.Marshal(listReply.Data)
	var listOut struct {
		Items   []model.JdSkuPoolItem `json:"items"`
		Summary struct {
			TotalSkus int `json:"totalSkus"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(rawList, &listOut)
	if len(listOut.Items) != 2 || listOut.Summary.TotalSkus != 2 {
		t.Fatalf("日期区间筛选结果异常，期望 2 条，实际 items=%d summary.totalSkus=%d", len(listOut.Items), listOut.Summary.TotalSkus)
	}

	startRec, startReply := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"startDate":   "2026-11-28",
		"endDate":     "2026-11-29",
		"concurrency": 2,
		"maxAttempts": 10,
	}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("启动区间批量采集失败: %d %s", startRec.Code, startReply.ErrorMessage)
	}

	deadline := time.Now().Add(40 * time.Second)
	var finalJob jdCollectJobStatus
	for time.Now().Before(deadline) {
		getRec, getReply := callAs(t, srv.handleGetJdCollectJob, lead, http.MethodGet, "/api/jd/graphic/skus/collect-job", nil, nil)
		if getRec.Code != http.StatusOK {
			t.Fatalf("查询采集任务状态失败: %d", getRec.Code)
		}
		b, _ := json.Marshal(getReply.Data)
		_ = json.Unmarshal(b, &finalJob)
		if !finalJob.Running {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if finalJob.Running || finalJob.Total != 2 || finalJob.Succeeded != 1 || finalJob.Failed != 1 || finalJob.RetriedPass != 1 {
		t.Fatalf("10次重试采集结果异常: %+v", finalJob)
	}
	collector.mu.Lock()
	a1 := collector.attempts["100009990001"]
	a2 := collector.attempts["100009990002"]
	collector.mu.Unlock()
	if a1 != 4 || a2 != 10 {
		t.Fatalf("重试次数不符合预期，sku1=%d(want 4), sku2=%d(want 10)", a1, a2)
	}

	// 验证采集失败的 100009990002 在后续作业列表中默认隐藏，仅保留采集成功的 100009990001
	afterRec, afterReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?startDate=2026-11-28&endDate=2026-11-29", nil, nil)
	if afterRec.Code != http.StatusOK {
		t.Fatalf("采集后查询区间列表失败: %d", afterRec.Code)
	}
	afterRaw, _ := json.Marshal(afterReply.Data)
	var afterOut struct {
		Items   []model.JdSkuPoolItem `json:"items"`
		Summary struct {
			TotalSkus     int `json:"totalSkus"`
			CollectedSkus int `json:"collectedSkus"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(afterRaw, &afterOut)
	if len(afterOut.Items) != 1 || afterOut.Items[0].SkuID != "100009990001" || afterOut.Summary.TotalSkus != 1 || afterOut.Summary.CollectedSkus != 1 {
		t.Fatalf("采集失败商品未隐藏或统计异常: %+v", afterOut)
	}

	// 验证工作台京东图文看板完整记录每日导入、成功、失败数
	board, bErr := st.GetBizDashboardAnalytics("jd_graphic", lead.OrgID)
	if bErr != nil {
		t.Fatalf("查询京东图文工作台统计失败: %v", bErr)
	}
	if board.SkuPoolTotal != 3 || board.SkuPoolSucceeded != 1 || board.SkuPoolFailed != 1 || board.SkuPoolPending != 1 {
		t.Fatalf("工作台京东图文商品池汇总异常: %+v", board)
	}
	dailyByDate := map[string]model.JdSkuDailyStat{}
	for _, ds := range board.SkuDailyStats {
		dailyByDate[ds.AssignDate] = ds
	}
	if d28 := dailyByDate["2026-11-28"]; d28.Imported != 1 || d28.Succeeded != 1 || d28.Failed != 0 {
		t.Fatalf("2026-11-28 每日统计异常: %+v", d28)
	}
	if d29 := dailyByDate["2026-11-29"]; d29.Imported != 1 || d29.Succeeded != 0 || d29.Failed != 1 {
		t.Fatalf("2026-11-29 每日统计异常: %+v", d29)
	}
}

func TestJdSkuImportMultiDateColumnsAndExtendedForbidden(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	rawText := "商品一级分类名称\t商品二级分类名称\t商品三级分类名称\t商品sku编号\tSku名称\t最大可制作\t归属日期\n" +
		"运动户外\t运动服饰\t运动羽绒服\t100088811101\t耐克男子羽绒服\t1\t2026-11-27\n" +
		"运动户外\t运动鞋\t跑步鞋\t100088811102\t李宁赤兔跑步鞋\t1\t2026-11-28\n" +
		"运动户外\t户外装备/旅行用品\t旅行装备/用品\t100088811103\t女士纯棉女内裤免洗款\t1\t2026-11-29"

	impRec, impReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import", map[string]any{
		"rawText": rawText,
	}, nil)
	if impRec.Code != http.StatusOK {
		t.Fatalf("多日合并导入失败: %d %s", impRec.Code, impReply.ErrorMessage)
	}

	items, err := st.ListJdSkuPoolScoped(lead.OrgID, "", "", "", "", "", "", "", "", 0)
	if err != nil || len(items) != 3 {
		t.Fatalf("查询导入结果异常: len=%d err=%v", len(items), err)
	}
	bySku := map[string]model.JdSkuPoolItem{}
	for _, it := range items {
		bySku[it.SkuID] = it
	}
	if bySku["100088811101"].AssignDate != "2026-11-27" || bySku["100088811102"].AssignDate != "2026-11-28" || bySku["100088811103"].AssignDate != "2026-11-29" {
		t.Fatalf("多日归属日期未被保留: %+v", bySku)
	}
	if bySku["100088811103"].ForbiddenRisk == "" {
		t.Fatalf("女内裤应被识别为 SOP 禁做项")
	}
}

type presetMockCollector struct {
	mu       sync.Mutex
	lastAuth string
}

func (p *presetMockCollector) SyncUserQuota(context.Context, *model.User) error { return nil }
func (p *presetMockCollector) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, false
}
func (p *presetMockCollector) SyncChannels(context.Context) error { return nil }
func (p *presetMockCollector) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (p *presetMockCollector) CollectEcommerceProduct(_ context.Context, srcReq *http.Request, skuOrURL, _, _ string, _ bool) (*model.JdSkuPoolItem, int, error) {
	if srcReq != nil {
		p.mu.Lock()
		p.lastAuth = srcReq.Header.Get("Authorization")
		p.mu.Unlock()
	}
	return &model.JdSkuPoolItem{
		CollectedTitle: "测试运动商品 " + skuOrURL,
		CoverURL:       "/api/jd/graphic/sku-files/mock_cover.jpg",
		Price:          199,
		Brand:          "TestBrand",
		MainImages:     []string{"/api/jd/graphic/sku-files/mock_cover.jpg"},
		CollectStatus:  "success",
		CollectSource:  "mock-preset",
		CollectedAt:    1700000000000,
	}, http.StatusOK, nil
}

func TestJdSkillClusterTaxonomyAndPresetCollect(t *testing.T) {
	cases := []struct {
		l1, l2, l3 string
		wantKey    string
	}{
		{"运动户外", "运动鞋", "跑步鞋", "footwear"},
		{"运动户外", "户外鞋靴", "徒步鞋/登山鞋", "footwear"},
		{"运动户外", "体育用品", "羽毛球鞋", "footwear"},
		{"运动户外", "运动鞋", "运动老爹鞋", "footwear"},
		{"运动户外", "瑜伽鞋服", "瑜伽鞋服", "apparel"},
		{"运动户外", "户外服饰", "冲锋衣裤", "apparel"},
		{"运动户外", "户外装备/旅行用品", "户外配饰", "wearable_bags_guards"},
		{"运动户外", "户外背包", "轻装背包", "wearable_bags_guards"},
		{"运动户外", "运动护具/护理", "运动护膝", "wearable_bags_guards"},
		{"运动户外", "户外装备/旅行用品", "户外照明", "camping_outdoor"},
		{"运动户外", "骑行运动", "自行车配件", "cycling_hardware"},
		{"运动户外", "体育用品", "羽毛球拍", "sports_fitness_gear"},
	}
	for _, tc := range cases {
		gotKey, _ := store.ResolveJdSkillCluster(tc.l1, tc.l2, tc.l3)
		if gotKey != tc.wantKey {
			t.Fatalf("ResolveJdSkillCluster(%s,%s,%s) = %q, want %q", tc.l1, tc.l2, tc.l3, gotKey, tc.wantKey)
		}
	}

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	presetCol := &presetMockCollector{}
	srv.SetYuntuHook(presetCol)
	if err := st.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    "test-key",
		APISecret: "test-secret",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("保存测试万邦配置失败: %v", err)
	}

	rows := make([]model.JdSkuPoolItem, 0, 105)
	for i := 1; i <= 101; i++ {
		rows = append(rows, model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009001%04d", i),
			SkuName:    fmt.Sprintf("主力冲锋衣-%d", i),
			CatL1:      "运动户外",
			CatL2:      "户外服饰",
			CatL3:      "冲锋衣裤",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		})
	}
	rows = append(rows,
		model.JdSkuPoolItem{SkuID: "100090020001", SkuName: "复古老爹鞋A", CatL1: "运动户外", CatL2: "运动鞋", CatL3: "运动老爹鞋", MaxCount: 1, AssignDate: "2026-11-30"},
		model.JdSkuPoolItem{SkuID: "100090020002", SkuName: "复古老爹鞋B", CatL1: "运动户外", CatL2: "运动鞋", CatL3: "运动老爹鞋", MaxCount: 1, AssignDate: "2026-11-30"},
		model.JdSkuPoolItem{SkuID: "100090030001", SkuName: "三星乒乓球拍A", CatL1: "运动户外", CatL2: "体育用品", CatL3: "乒乓球", MaxCount: 1, AssignDate: "2026-11-30"},
		model.JdSkuPoolItem{SkuID: "100090030002", SkuName: "三星乒乓球拍B", CatL1: "运动户外", CatL2: "体育用品", CatL3: "乒乓球", MaxCount: 1, AssignDate: "2026-11-30"},
	)
	if _, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, rows); err != nil {
		t.Fatalf("批量插入技能簇测试数据失败: %v", err)
	}

	// 验证全列表 categories.catL3 按数量从高到低排序且返回 categoryCounts
	allRec, allReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if allRec.Code != http.StatusOK {
		t.Fatalf("全量查询失败: %d %s", allRec.Code, allReply.ErrorMessage)
	}
	rawAll, _ := json.Marshal(allReply.Data)
	var allOut struct {
		Categories struct {
			CatL3 []string `json:"catL3"`
		} `json:"categories"`
		CategoryCounts struct {
			CatL3 map[string]int `json:"catL3"`
		} `json:"categoryCounts"`
	}
	_ = json.Unmarshal(rawAll, &allOut)
	if len(allOut.Categories.CatL3) != 3 || allOut.Categories.CatL3[0] != "冲锋衣裤" || allOut.CategoryCounts.CatL3["冲锋衣裤"] != 101 {
		t.Fatalf("三级类目按数量降序排序或计数返回异常: categories=%+v counts=%+v", allOut.Categories.CatL3, allOut.CategoryCounts.CatL3)
	}

	// 验证按 skillCluster=footwear 筛选接口返回与 skillClusters 聚合
	footRec, footReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?skillCluster=footwear", nil, nil)
	if footRec.Code != http.StatusOK {
		t.Fatalf("按鞋靴技能簇查询失败: %d %s", footRec.Code, footReply.ErrorMessage)
	}
	rawFoot, _ := json.Marshal(footReply.Data)
	var footOut struct {
		Items         []model.JdSkuPoolItem        `json:"items"`
		SkillClusters []model.JdSkillClusterOption `json:"skillClusters"`
	}
	_ = json.Unmarshal(rawFoot, &footOut)
	if len(footOut.Items) != 2 || footOut.Items[0].SkillCluster != "footwear" {
		t.Fatalf("footwear 筛选结果异常: len=%d items=%+v", len(footOut.Items), footOut.Items)
	}
	if len(footOut.SkillClusters) != 3 {
		t.Fatalf("期望返回 3 个技能簇统计，实际=%d (%+v)", len(footOut.SkillClusters), footOut.SkillClusters)
	}

	// 验证 presetScope=100plus_and_shoes 仅采集 101(>=100冲锋衣裤) + 2(<100运动老爹鞋) = 103 条，跳过 2 条乒乓球
	startRec, startReply := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"presetScope": "100plus_and_shoes",
		"concurrency": 5,
		"maxAttempts": 3,
	}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("启动 100plus_and_shoes 采集失败: %d %s", startRec.Code, startReply.ErrorMessage)
	}
	deadline := time.Now().Add(20 * time.Second)
	var finalJob jdCollectJobStatus
	for time.Now().Before(deadline) {
		getRec, getReply := callAs(t, srv.handleGetJdCollectJob, lead, http.MethodGet, "/api/jd/graphic/skus/collect-job", nil, nil)
		if getRec.Code != http.StatusOK {
			t.Fatalf("查询采集进度失败: %d", getRec.Code)
		}
		b, _ := json.Marshal(getReply.Data)
		_ = json.Unmarshal(b, &finalJob)
		if !finalJob.Running {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalJob.Running || finalJob.Total != 103 || finalJob.Succeeded != 103 || finalJob.Failed != 0 {
		t.Fatalf("100plus_and_shoes 采集结果异常: %+v", finalJob)
	}

	pingpong, err := st.ListJdSkuPoolFiltered(lead.OrgID, "", "", "", "", "", "", "乒乓球", "", "", "", "", 0)
	if err != nil || len(pingpong) != 2 {
		t.Fatalf("查询乒乓球状态失败: len=%d err=%v", len(pingpong), err)
	}
	for _, it := range pingpong {
		if it.CollectStatus != "pending" {
			t.Fatalf("非鞋类小于100条的三级类目不应被 presetScope 采集: %+v", it)
		}
	}

	// 验证内部自启动通道（r=nil）也能自动签发管理员 Bearer JWT 并通过鉴权
	if _, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, []model.JdSkuPoolItem{
		{SkuID: "100090020003", SkuName: "复古老爹鞋C", CatL1: "运动户外", CatL2: "运动鞋", CatL3: "运动老爹鞋", MaxCount: 1, AssignDate: "2026-11-30"},
	}); err != nil {
		t.Fatalf("写入内部自启动测试 SKU 失败: %v", err)
	}
	presetCol.mu.Lock()
	presetCol.lastAuth = ""
	presetCol.mu.Unlock()
	intSnap, intCode, intErr := srv.StartJdCollectJobInternal(jdCollectJobStartReq{
		PresetScope: "100plus_and_shoes",
		Limit:       1,
	}, nil, 0, 0, "系统", "系统自动采集", false)
	if intCode != http.StatusOK || intSnap.Total != 1 {
		t.Fatalf("内部自启动采集触发失败: code=%d err=%s snap=%+v", intCode, intErr, intSnap)
	}
	deadline2 := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline2) {
		snap := srv.getJdCollectJobState().snapshot()
		if !snap.Running {
			if snap.Succeeded != 1 {
				t.Fatalf("内部自启动采集未成功: %+v", snap)
			}
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	presetCol.mu.Lock()
	gotAuth := presetCol.lastAuth
	presetCol.mu.Unlock()
	if len(gotAuth) < 10 || gotAuth[:7] != "Bearer " {
		t.Fatalf("内部自启动采集未注入有效 Bearer 令牌: %q", gotAuth)
	}

	// 验证按三级类目分层均衡乱序分配 1~5 条配额
	shufRec, shufReply := callAs(t, srv.handleShuffleJdSkuMaxCount, lead, http.MethodPost, "/api/jd/graphic/skus/shuffle-max-count", map[string]any{
		"minCount": 1,
		"maxCount": 5,
	}, nil)
	if shufRec.Code != http.StatusOK {
		t.Fatalf("批量乱序分配 1~5 条失败: %d %s", shufRec.Code, shufReply.ErrorMessage)
	}
	rawShuf, _ := json.Marshal(shufReply.Data)
	var shufOut struct {
		Updated      int            `json:"updated"`
		Distribution map[string]int `json:"distribution"`
		TotalSlots   int            `json:"totalSlots"`
	}
	_ = json.Unmarshal(rawShuf, &shufOut)
	if shufOut.Updated != 106 || shufOut.TotalSlots <= 106 {
		t.Fatalf("乱序更新数量或槽位异常: %+v", shufOut)
	}
	for _, k := range []string{"1", "2", "3", "4", "5"} {
		if shufOut.Distribution[k] < 20 {
			t.Fatalf("档位 %s 分布不均衡（期望 >= 20）: %+v", k, shufOut.Distribution)
		}
	}
	afterShufRec, _ := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if afterShufRec.Code != http.StatusOK {
		t.Fatalf("乱序后查询列表失败: %d", afterShufRec.Code)
	}
}

type replenishMockCollector struct {
	mu     sync.Mutex
	called []string
}

func (r *replenishMockCollector) SyncUserQuota(context.Context, *model.User) error { return nil }
func (r *replenishMockCollector) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, false
}
func (r *replenishMockCollector) SyncChannels(context.Context) error { return nil }
func (r *replenishMockCollector) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (r *replenishMockCollector) CollectEcommerceProduct(_ context.Context, _ *http.Request, skuOrURL, _, _ string, _ bool) (*model.JdSkuPoolItem, int, error) {
	r.mu.Lock()
	r.called = append(r.called, skuOrURL)
	r.mu.Unlock()

	if skuOrURL == "100091010001" {
		return nil, http.StatusNotFound, errors.New("商品已下架")
	}
	if skuOrURL == "100091010002" {
		return &model.JdSkuPoolItem{
			CollectedTitle: "无图商品样本",
			CollectStatus:  "success",
			CollectSource:  "mock-wanbang",
			CollectedAt:    1700000000000,
		}, http.StatusOK, nil
	}
	return &model.JdSkuPoolItem{
		CollectedTitle: "高清有图商品 " + skuOrURL,
		CoverURL:       "/api/jd/graphic/sku-files/mock_" + skuOrURL + ".jpg",
		Price:          299,
		Brand:          "TestBrand",
		MainImages:     []string{"/api/jd/graphic/sku-files/mock_" + skuOrURL + ".jpg"},
		CollectStatus:  "success",
		CollectSource:  "mock-wanbang",
		CollectedAt:    1700000000000,
	}, http.StatusOK, nil
}

func TestJdHead100WithImagesQuotaAndReplenish(t *testing.T) {
	origBase, origExtra, origMax := jdCollectRetryBaseDelay, jdCollectRateLimitExtraDelay, jdCollectRetryMaxDelay
	jdCollectRetryBaseDelay = 5 * time.Millisecond
	jdCollectRateLimitExtraDelay = 5 * time.Millisecond
	jdCollectRetryMaxDelay = 15 * time.Millisecond
	defer func() {
		jdCollectRetryBaseDelay = origBase
		jdCollectRateLimitExtraDelay = origExtra
		jdCollectRetryMaxDelay = origMax
	}()

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	col := &replenishMockCollector{}
	srv.SetYuntuHook(col)
	if err := st.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    "test-key",
		APISecret: "test-secret",
		UpdatedBy: "tester",
	}); err != nil {
		t.Fatalf("保存测试万邦配置失败: %v", err)
	}

	rows := make([]model.JdSkuPoolItem, 0, 15)
	for i := 1; i <= 12; i++ {
		rows = append(rows, model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009101%04d", i),
			SkuName:    fmt.Sprintf("大类目冲锋衣-%d", i),
			CatL1:      "运动户外",
			CatL2:      "户外服饰",
			CatL3:      "冲锋衣裤",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		})
	}
	for i := 1; i <= 3; i++ {
		rows = append(rows, model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009102%04d", i),
			SkuName:    fmt.Sprintf("小类目跳绳-%d", i),
			CatL1:      "运动户外",
			CatL2:      "健身训练",
			CatL3:      "跳绳",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		})
	}
	if _, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, rows); err != nil {
		t.Fatalf("写入定量替补测试数据失败: %v", err)
	}

	startRec, startReply := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"perCategoryTarget":   5,
		"minCategoryPoolSize": 10,
		"concurrency":         2,
		"maxAttempts":         2,
	}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("启动定量有图采集失败: %d %s", startRec.Code, startReply.ErrorMessage)
	}

	deadline := time.Now().Add(15 * time.Second)
	var finalJob jdCollectJobStatus
	for time.Now().Before(deadline) {
		getRec, getReply := callAs(t, srv.handleGetJdCollectJob, lead, http.MethodGet, "/api/jd/graphic/skus/collect-job", nil, nil)
		if getRec.Code != http.StatusOK {
			t.Fatalf("查询采集状态失败: %d", getRec.Code)
		}
		b, _ := json.Marshal(getReply.Data)
		_ = json.Unmarshal(b, &finalJob)
		if !finalJob.Running {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}

	if finalJob.Running || finalJob.Total != 5 || finalJob.Done != 5 || finalJob.Succeeded != 5 || finalJob.Failed != 2 {
		t.Fatalf("定量替补有图采集结果异常: %+v", finalJob)
	}

	succItems, err := st.ListJdSkuPoolFiltered(lead.OrgID, "", "", "", "", "", "", "冲锋衣裤", "", "success", "", "", 0)
	if err != nil || len(succItems) != 5 {
		t.Fatalf("冲锋衣裤采集成功且有图数应恰好为 5，实际=%d err=%v", len(succItems), err)
	}
	for _, it := range succItems {
		if len(it.MainImages) == 0 && it.CoverURL == "" {
			t.Fatalf("成功记录不允许无图: %+v", it)
		}
	}

	ropePending, err := st.ListJdSkuPoolFiltered(lead.OrgID, "", "", "", "", "", "", "跳绳", "", "pending", "", "", 0)
	if err != nil || len(ropePending) != 3 {
		t.Fatalf("小类目跳绳不应被本次定量采集触发，实际 pending=%d err=%v", len(ropePending), err)
	}
}
