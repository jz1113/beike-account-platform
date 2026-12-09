package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
func (m *mockJdCollector) RecordHostAiTask(context.Context, any) error { return nil }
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
func (f *flakyRetryCollector) RecordHostAiTask(context.Context, any) error { return nil }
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
func (p *presetMockCollector) RecordHostAiTask(context.Context, any) error { return nil }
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

	// 验证 categories / categoryCounts 按 progress 范围收敛（有啥筛啥）
	collectedRec, collectedReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?progress=collected", nil, nil)
	if collectedRec.Code != http.StatusOK {
		t.Fatalf("查询已采集池失败: %d %s", collectedRec.Code, collectedReply.ErrorMessage)
	}
	rawCollected, _ := json.Marshal(collectedReply.Data)
	var collectedOut struct {
		Categories struct {
			CatL3 []string `json:"catL3"`
		} `json:"categories"`
		CategoryCounts struct {
			CatL3    map[string]int `json:"catL3"`
			MaxCount map[string]int `json:"maxCount"`
		} `json:"categoryCounts"`
	}
	_ = json.Unmarshal(rawCollected, &collectedOut)
	if len(collectedOut.Categories.CatL3) != 2 || collectedOut.CategoryCounts.CatL3["乒乓球"] != 0 || collectedOut.CategoryCounts.CatL3["冲锋衣裤"] != 101 || collectedOut.CategoryCounts.CatL3["运动老爹鞋"] != 2 {
		t.Fatalf("progress=collected 应只返回已采集类目: categories=%+v counts=%+v", collectedOut.Categories.CatL3, collectedOut.CategoryCounts.CatL3)
	}

	pendingRec, pendingReply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?progress=pending_collect", nil, nil)
	if pendingRec.Code != http.StatusOK {
		t.Fatalf("查询待采集池失败: %d %s", pendingRec.Code, pendingReply.ErrorMessage)
	}
	rawPending, _ := json.Marshal(pendingReply.Data)
	var pendingOut struct {
		Categories struct {
			CatL3 []string `json:"catL3"`
		} `json:"categories"`
		CategoryCounts struct {
			CatL3 map[string]int `json:"catL3"`
		} `json:"categoryCounts"`
	}
	_ = json.Unmarshal(rawPending, &pendingOut)
	if len(pendingOut.Categories.CatL3) != 1 || pendingOut.Categories.CatL3[0] != "乒乓球" || pendingOut.CategoryCounts.CatL3["乒乓球"] != 2 {
		t.Fatalf("progress=pending_collect 应只返回待采集类目: categories=%+v counts=%+v", pendingOut.Categories.CatL3, pendingOut.CategoryCounts.CatL3)
	}

	// 验证在 progress=collected 下选中单个 catL3，categories.catL3 仍保留同池同级类目便于切换，且 maxCount 按当前条件统计
	l3Rec, l3Reply := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus?progress=collected&catL3=冲锋衣裤", nil, nil)
	if l3Rec.Code != http.StatusOK {
		t.Fatalf("按三级类目查询已采集池失败: %d %s", l3Rec.Code, l3Reply.ErrorMessage)
	}
	rawL3, _ := json.Marshal(l3Reply.Data)
	var l3Out struct {
		Items      []model.JdSkuPoolItem `json:"items"`
		Categories struct {
			CatL3 []string `json:"catL3"`
		} `json:"categories"`
		CategoryCounts struct {
			MaxCount map[string]int `json:"maxCount"`
		} `json:"categoryCounts"`
	}
	_ = json.Unmarshal(rawL3, &l3Out)
	if len(l3Out.Items) != 101 || len(l3Out.Categories.CatL3) != 2 || l3Out.CategoryCounts.MaxCount["1"] != 101 {
		t.Fatalf("progress=collected&catL3=冲锋衣裤 返回异常: len=%d categories=%+v maxCount=%+v", len(l3Out.Items), l3Out.Categories.CatL3, l3Out.CategoryCounts.MaxCount)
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
func (r *replenishMockCollector) RecordHostAiTask(context.Context, any) error { return nil }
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

type mockRoundTripFunc func(*http.Request) (*http.Response, error)

func (f mockRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeSolid800JPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 800, 800))
	c := color.RGBA{R: 220, G: 60, B: 40, A: 255}
	for y := 0; y < 800; y += 8 {
		for x := 0; x < 800; x += 8 {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("生成 800x800 JPEG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestJdImageLocalSaveAndProxyDiskCache(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	imgBytes := makeSolid800JPEG(t)
	if len(imgBytes) < 1024 {
		t.Fatalf("测试 JPEG 过小: %d", len(imgBytes))
	}

	origVerifyTransport := jdVerifyImageClient.Transport
	origProxyTransport := jdImageHTTPClient.Transport
	defer func() {
		jdVerifyImageClient.Transport = origVerifyTransport
		jdImageHTTPClient.Transport = origProxyTransport
	}()

	var failUpstream bool
	jdVerifyImageClient.Transport = mockRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:       io.NopCloser(bytes.NewReader(imgBytes)),
		}, nil
	})
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(_ *http.Request) (*http.Response, error) {
		if failUpstream {
			return nil, errors.New("upstream unavailable")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:       io.NopCloser(bytes.NewReader(imgBytes)),
		}, nil
	})

	id, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, []model.JdSkuPoolItem{{
		SkuID:      "100064964372",
		SkuName:    "早行客马扎折叠",
		CatL1:      "运动户外",
		CatL3:      "军迷用品",
		MaxCount:   2,
		AssignDate: "2026-11-30",
	}})
	if err != nil || id == 0 {
		t.Fatalf("创建测试 SKU 失败: %v", err)
	}
	items, _ := st.ListJdSkuPoolRange(lead.OrgID, "", "", "", "", "", "", "", "", "", "", 0)
	if len(items) == 0 {
		t.Fatalf("未查到测试 SKU")
	}
	poolID := items[0].ID

	remoteImg := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/472055/26/512/121846/test_local_cache.jpg"
	savedRemote := srv.ensureStrict800JdImages(context.Background(), poolID, []string{remoteImg}, false)
	if len(savedRemote) != 1 || savedRemote[0] != remoteImg {
		t.Fatalf("应仅做内存校验并保留京东原链接而不落盘，实际: %v", savedRemote)
	}
	if _, statErr := os.Stat(filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", poolID))); !os.IsNotExist(statErr) {
		t.Fatalf("不应再将京东 CDN 图片下载写入本地 jd_sku_pool 目录")
	}

	// 验证手动上传参考图仍可通过 /api/jd/graphic/sku-files/{id}/{name} 读取
	manualDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", poolID))
	if mkErr := os.MkdirAll(manualDir, 0o755); mkErr != nil {
		t.Fatalf("创建测试目录失败: %v", mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(manualDir, "ref_manual.jpg"), imgBytes, 0o644); wErr != nil {
		t.Fatalf("写入测试参考图失败: %v", wErr)
	}
	reqFile := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jd/graphic/sku-files/%d/ref_manual.jpg", poolID), nil)
	reqFile.SetPathValue("id", fmt.Sprintf("%d", poolID))
	reqFile.SetPathValue("name", "ref_manual.jpg")
	reqFile = reqFile.WithContext(contextWithUserForTest(lead))
	recFile := httptest.NewRecorder()
	srv.handleServeJdSkuRefImage(recFile, reqFile)
	if recFile.Code != http.StatusOK || !bytes.Equal(recFile.Body.Bytes(), imgBytes) {
		t.Fatalf("读取手工上传本地参考图失败: code=%d len=%d", recFile.Code, recFile.Body.Len())
	}

	// 验证 /api/jd/proxy-image 纯内存流式透传 + 内存 LRU 命中（不写本地 jd_proxy_cache 磁盘缓存）
	clearJdProxyMemCache()
	proxyTarget := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/405807/40/337/102437/test_proxy_disk_cache.jpg"
	reqProxy1 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+proxyTarget, nil).WithContext(contextWithUserForTest(lead))
	recProxy1 := httptest.NewRecorder()
	srv.handleJdProxyImage(recProxy1, reqProxy1)
	if recProxy1.Code != http.StatusOK || !bytes.Equal(recProxy1.Body.Bytes(), imgBytes) {
		t.Fatalf("代理拉取失败: code=%d body=%s", recProxy1.Code, recProxy1.Body.String())
	}
	if _, statErr := os.Stat(filepath.Join(st.DataDir(), "jd_proxy_cache")); !os.IsNotExist(statErr) {
		t.Fatalf("代理透传不应再生成本地 jd_proxy_cache 目录")
	}

	// 上游断开时命中纯内存 LRU 缓存直接秒回
	failUpstream = true
	reqProxyHit := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+proxyTarget, nil).WithContext(contextWithUserForTest(lead))
	recProxyHit := httptest.NewRecorder()
	srv.handleJdProxyImage(recProxyHit, reqProxyHit)
	if recProxyHit.Code != http.StatusOK || recProxyHit.Header().Get("X-Proxy-Cache") != "HIT" || !bytes.Equal(recProxyHit.Body.Bytes(), imgBytes) {
		t.Fatalf("内存 LRU 缓存应命中: code=%d cache=%s len=%d", recProxyHit.Code, recProxyHit.Header().Get("X-Proxy-Cache"), recProxyHit.Body.Len())
	}

	// 清空纯内存缓存后，上游断开且无磁盘缓存时不应返回成功
	clearJdProxyMemCache()
	reqProxy2 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+proxyTarget, nil).WithContext(contextWithUserForTest(lead))
	recProxy2 := httptest.NewRecorder()
	srv.handleJdProxyImage(recProxy2, reqProxy2)
	if recProxy2.Code == http.StatusOK {
		t.Fatalf("上游断开且无内存/磁盘缓存时不应返回成功，实际 code=%d", recProxy2.Code)
	}
}

func contextWithUserForTest(u *model.User) context.Context {
	ctx := context.WithValue(context.Background(), claimsKey, &auth.Claims{
		UserID:          u.ID,
		Username:        u.Username,
		Role:            u.Role,
		BizLine:         u.BizLine,
		AllowedProjects: u.AllowedProjects,
		OrgID:           u.OrgID,
	})
	return context.WithValue(ctx, userKey, u)
}

func TestJdDemoClean100And5TwoWaveAndPrune(t *testing.T) {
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

	rows := make([]model.JdSkuPoolItem, 0, 125)
	// 1. 头部超额类目「户外照明」：105 条已采成功 + 3 条待采 + 1 条 failed
	for i := 1; i <= 109; i++ {
		it := model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009201%04d", i),
			SkuName:    fmt.Sprintf("户外照明-%d", i),
			CatL1:      "运动户外",
			CatL2:      "户外装备",
			CatL3:      "户外照明",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		}
		if i <= 105 {
			it.CollectStatus = "success"
			it.CoverURL = fmt.Sprintf("/api/jd/graphic/sku-files/mock_light_%d.jpg", i)
			it.MainImages = []string{it.CoverURL}
		} else if i == 109 {
			it.CollectStatus = "failed"
			it.CollectError = "历史失败项"
		}
		rows = append(rows, it)
	}
	// 2. 0 成功长尾小类目「跳绳」：7 条待采（目标 5 条）
	for i := 1; i <= 7; i++ {
		rows = append(rows, model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009202%04d", i),
			SkuName:    fmt.Sprintf("跳绳-%d", i),
			CatL1:      "运动户外",
			CatL2:      "健身训练",
			CatL3:      "跳绳",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		})
	}
	// 3. 头部大类目「跑步鞋」：6 条已采成功 + 4 条待采（属于 Wave 2，应在「跳绳」之后采集）
	for i := 1; i <= 10; i++ {
		it := model.JdSkuPoolItem{
			SkuID:      fmt.Sprintf("10009203%04d", i),
			SkuName:    fmt.Sprintf("跑步鞋-%d", i),
			CatL1:      "运动户外",
			CatL2:      "运动鞋包",
			CatL3:      "跑步鞋",
			MaxCount:   1,
			AssignDate: "2026-11-30",
		}
		if i <= 6 {
			it.CollectStatus = "success"
			it.CoverURL = fmt.Sprintf("/api/jd/graphic/sku-files/mock_shoe_%d.jpg", i)
			it.MainImages = []string{it.CoverURL}
		}
		rows = append(rows, it)
	}
	if _, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "", lead.ID, lead.Username, rows); err != nil {
		t.Fatalf("写入 Demo 清理测试数据失败: %v", err)
	}
	inserted, err := st.ListJdSkuPoolRange(lead.OrgID, "", "", "", "", "", "", "", "", "", "", 0)
	if err != nil {
		t.Fatalf("读取 Demo 清理测试数据失败: %v", err)
	}
	for _, it := range inserted {
		switch {
		case strings.HasPrefix(it.SkuID, "10009201"):
			var seq int
			_, _ = fmt.Sscanf(it.SkuID, "10009201%04d", &seq)
			if seq >= 1 && seq <= 105 {
				u := fmt.Sprintf("/api/jd/graphic/sku-files/mock_light_%d.jpg", seq)
				_ = st.UpdateJdSkuCollectResult(it.ID, model.JdSkuPoolItem{
					CollectedTitle: it.SkuName,
					CoverURL:       u,
					MainImages:     []string{u},
					CollectStatus:  "success",
					CollectSource:  "mock-wanbang",
					CollectedAt:    1700000000000,
				})
			} else if seq == 109 {
				_ = st.UpdateJdSkuCollectResult(it.ID, model.JdSkuPoolItem{
					CollectStatus: "failed",
					CollectSource: "mock-wanbang",
					CollectError:  "历史失败项",
				})
			}
		case strings.HasPrefix(it.SkuID, "10009203"):
			var seq int
			_, _ = fmt.Sscanf(it.SkuID, "10009203%04d", &seq)
			if seq >= 1 && seq <= 6 {
				u := fmt.Sprintf("/api/jd/graphic/sku-files/mock_shoe_%d.jpg", seq)
				_ = st.UpdateJdSkuCollectResult(it.ID, model.JdSkuPoolItem{
					CollectedTitle: it.SkuName,
					CoverURL:       u,
					MainImages:     []string{u},
					CollectStatus:  "success",
					CollectSource:  "mock-wanbang",
					CollectedAt:    1700000000000,
				})
			}
		}
	}

	// 单并发严格校验 Wave1 (跳绳) 先于 Wave2 (跑步鞋) 执行
	startRec, startReply := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"presetScope": "demo_clean_100_and_5",
		"concurrency": 1,
		"maxAttempts": 2,
	}, nil)
	if startRec.Code != http.StatusOK {
		t.Fatalf("启动 Demo 精简补采失败: %d %s", startRec.Code, startReply.ErrorMessage)
	}

	// 启动即应把户外照明从 105 裁至 100，并删净 failed 记录
	lightAfterStart, _ := st.ListJdSkuPoolFiltered(lead.OrgID, "", "", "", "", "", "", "户外照明", "", "", "", "", 0)
	if len(lightAfterStart) != 100 {
		t.Fatalf("启动预清理后户外照明应恰好为 100 条，实际=%d", len(lightAfterStart))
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
	if finalJob.Running || finalJob.Total != 9 || finalJob.Succeeded != 9 {
		t.Fatalf("Demo 精简补采结束状态异常: %+v", finalJob)
	}

	// 校验 Wave1 (10009202*) 5 次调用均先于 Wave2 (10009203*) 发生
	col.mu.Lock()
	calledCopy := append([]string(nil), col.called...)
	col.mu.Unlock()
	if len(calledCopy) != 9 {
		t.Fatalf("期望调用 9 次，实际=%d (%v)", len(calledCopy), calledCopy)
	}
	for i := 0; i < 5; i++ {
		if !strings.HasPrefix(calledCopy[i], "10009202") {
			t.Fatalf("第 %d 次应优先采集 Wave1 跳绳，实际顺序=%v", i, calledCopy)
		}
	}
	for i := 5; i < 9; i++ {
		if !strings.HasPrefix(calledCopy[i], "10009203") {
			t.Fatalf("第 %d 次应采集 Wave2 跑步鞋，实际顺序=%v", i, calledCopy)
		}
	}

	// 最终核验：全池仅留成功有图商品（户外照明 100、跑步鞋 10、跳绳 5 -> 共 115 条），pending=0、failed=0、配额分布含多档 1~5
	allFinal, err := st.ListJdSkuPoolRange(lead.OrgID, "", "", "", "", "", "", "", "", "", "", 0)
	if err != nil || len(allFinal) != 115 {
		t.Fatalf("终态总条数应为 115（pending/failed/超额已清零），实际=%d err=%v", len(allFinal), err)
	}
	seenMax := map[int]bool{}
	for _, it := range allFinal {
		if it.CollectStatus != "success" || !hasValidJdSkuImages(it) {
			t.Fatalf("终态残留未成功或无图记录: %+v", it)
		}
		seenMax[it.MaxCount] = true
	}
	if len(seenMax) < 4 {
		t.Fatalf("收尾自动洗牌后 maxCount 应分散在 1~5 档，实际=%v", seenMax)
	}
}

func TestJdGraphicFourModelSlotsAndBackendLock(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	admin := &model.User{ID: 99, Username: "sysadmin", Role: "admin"}

	// 1. 准备带真实本地图片的 SKU，便于验证 filter-images 与 draft_copy
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:          "100088991122",
		SkuName:        "测试无线降噪耳机 黑色",
		CollectedTitle: "测试无线降噪耳机 黑色",
		CatL1:          "数码",
		CatL2:          "影音娱乐",
		CatL3:          "蓝牙耳机",
		MaxCount:       2,
		AssignDate:     "2026-12-01",
		Props:          map[string]string{"品牌": "TEST", "颜色": "黑色"},
		CollectStatus:  "success",
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("写入测试 SKU 失败: %v", err)
	}
	skuDir := filepath.Join(st.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuID))
	if err := os.MkdirAll(skuDir, 0o755); err != nil {
		t.Fatalf("创建 SKU 图片目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skuDir, "img1.jpg"), makePatternJPEG(t, "black_stripes"), 0o644); err != nil {
		t.Fatalf("写入测试图 1 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skuDir, "img2.jpg"), makePatternJPEG(t, "white_grid"), 0o644); err != nil {
		t.Fatalf("写入测试图 2 失败: %v", err)
	}
	u1 := fmt.Sprintf("/api/jd/graphic/sku-files/%d/img1.jpg", skuID)
	u2 := fmt.Sprintf("/api/jd/graphic/sku-files/%d/img2.jpg", skuID)
	if err := st.UpdateJdSkuCollectResult(skuID, model.JdSkuPoolItem{
		CollectedTitle: "测试无线降噪耳机 黑色",
		CoverURL:       u1,
		MainImages:     []string{u1, u2},
		Props:          map[string]string{"品牌": "TEST", "颜色": "黑色"},
		CollectStatus:  "success",
		CollectSource:  "test",
		CollectedAt:    time.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("更新测试 SKU 图片失败: %v", err)
	}

	// 2. 启动 Mock 多模态站点，记录每次请求的 model 与系统提示词特征
	var mu sync.Mutex
	var recordedModels []string
	mockAiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sysText := ""
		for _, m := range body.Messages {
			if m.Role == "system" {
				if s, ok := m.Content.(string); ok {
					sysText = s
				}
			}
		}

		mu.Lock()
		recordedModels = append(recordedModels, body.Model)
		mu.Unlock()

		var content string
		switch {
		case strings.Contains(sysText, "商品图精准质检专家") || strings.Contains(sysText, "京东商品池智能筛图技能"):
			content = `{"summary":"保留黑色款图1，剔除图2","items":[{"index":1,"keep":true,"role":"primary","reason":"黑色款正视图"},{"index":2,"keep":false,"reason":"杂图"}]}`
		case strings.Contains(sysText, "视觉分镜提示词专家"):
			content = `{"imagePrompts":["3:4竖图，黑色降噪耳机极简桌面实拍，四周留白10%","3:4竖图，黑色耳机耳罩细节特写"]}`
		case strings.Contains(sysText, "不要生成 imagePrompts"):
			content = `{"title":"通勤戴它静下来，黑色降噪耳机真好用","bodyText":"第一段痛点切入。第二段细节参数实测体验扎实。第三段选型小贴士实用。","overlayTags":["通勤降噪"],"complianceNote":"参数已核对"}`
		default:
			content = `{"title":"合并调用合规标题，黑色降噪耳机实测","bodyText":"第一段痛点切入。第二段细节参数实测体验扎实。第三段选型小贴士实用。","overlayTags":["单次合并"],"imagePrompts":["合并生成的3:4封面提示词"],"complianceNote":"单次合并完成"}`
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "mock-chat-id",
			"choices": []any{
				map[string]any{
					"message": map[string]any{"content": content},
				},
			},
		})
	}))
	defer mockAiSrv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockMultiSlotSite",
		BaseURL:         mockAiSrv.URL,
		APIKey:          "sk-test-multi",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash", "claude-fable-5-2", "gemini-4-neon"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("注册 Mock 站点失败: %v", err)
	}

	// 3. 通过项目 AI 配置接口设定 4 个不同槽位模型
	putRec, putReply := callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "image", "skill_agent", "ai_databank"},
		"aiRemark":       "四槽位分环节测试",
		"aiConfig": map[string]any{
			"chatModel":        "claude-fable-5-2",
			"imageFilterModel": "glm-5.3-flash",
			"copywritingModel": "claude-fable-5-2",
			"promptGenModel":   "gemini-4-neon",
			"imageModel":       "gpt-image-2.6-sunburst",
			"imageResolution":  "4K",
			"imageAspectRatio": "3:4",
			"imageQuality":     "high",
		},
	}, map[string]string{"projectKey": "jd_graphic"})
	if putRec.Code != http.StatusOK || !putReply.Success {
		t.Fatalf("更新 jd_graphic 配置失败: code=%d msg=%s", putRec.Code, putReply.ErrorMessage)
	}

	// 4. 校验 ai-status 准确返回 4 槽位
	stRec, stReply := callAs(t, srv.handleGetJdGraphicAiStatus, lead, http.MethodGet, "/api/jd/graphic/ai-status", nil, nil)
	if stRec.Code != http.StatusOK || !stReply.Success {
		t.Fatalf("查询 ai-status 失败: %d %s", stRec.Code, stReply.ErrorMessage)
	}
	stBytes, _ := json.Marshal(stReply.Data)
	var statusOut struct {
		ImageFilterModel string `json:"imageFilterModel"`
		CopywritingModel string `json:"copywritingModel"`
		PromptGenModel   string `json:"promptGenModel"`
		ImageModel       string `json:"imageModel"`
	}
	_ = json.Unmarshal(stBytes, &statusOut)
	if statusOut.ImageFilterModel != "glm-5.3-flash" ||
		statusOut.CopywritingModel != "claude-fable-5-2" ||
		statusOut.PromptGenModel != "gemini-4-neon" ||
		statusOut.ImageModel != "gpt-image-2.6-sunburst" {
		t.Fatalf("ai-status 返回槽位不符合预期: %+v", statusOut)
	}

	// 5. 验证异款拆分并发调用（前端故意传入被忽略的 model 字段）
	mu.Lock()
	recordedModels = nil
	mu.Unlock()
	draftRec, draftReply := callAs(t, srv.handleJdGraphicAiAssist, lead, http.MethodPost, "/api/jd/graphic/ai-assist", map[string]any{
		"mode":         "draft_copy",
		"skuPoolId":    skuID,
		"slotIndex":    1,
		"directionTag": "通勤降噪",
		"model":        "ignored-client-model",
	}, nil)
	if draftRec.Code != http.StatusOK || !draftReply.Success {
		t.Fatalf("异款拆分 draft_copy 失败: code=%d msg=%s", draftRec.Code, draftReply.ErrorMessage)
	}
	mu.Lock()
	gotModels := append([]string(nil), recordedModels...)
	mu.Unlock()
	if len(gotModels) != 2 {
		t.Fatalf("文案与提示词模型不同时应发起 2 次并发请求，实际=%v", gotModels)
	}
	seenCopy, seenPrompt := false, false
	for _, m := range gotModels {
		if m == "claude-fable-5-2" {
			seenCopy = true
		}
		if m == "gemini-4-neon" {
			seenPrompt = true
		}
	}
	if !seenCopy || !seenPrompt {
		t.Fatalf("期望分别调用 claude-fable-5-2 与 gemini-4-neon，实际=%v", gotModels)
	}
	draftBytes, _ := json.Marshal(draftReply.Data)
	var draftOut struct {
		Title            string   `json:"title"`
		ImagePrompts     []string `json:"imagePrompts"`
		CopywritingModel string   `json:"copywritingModel"`
		PromptGenModel   string   `json:"promptGenModel"`
	}
	_ = json.Unmarshal(draftBytes, &draftOut)
	if draftOut.Title == "" || len(draftOut.ImagePrompts) != 2 ||
		draftOut.CopywritingModel != "claude-fable-5-2" || draftOut.PromptGenModel != "gemini-4-neon" {
		t.Fatalf("异款拆分合并响应异常: %+v", draftOut)
	}

	// 6. 验证设成同款模型时自动合并为单次请求
	_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
		"aiEnabled":      true,
		"aiCapabilities": []string{"multimodal", "image", "skill_agent", "ai_databank"},
		"aiConfig": map[string]any{
			"chatModel":        "claude-fable-5-2",
			"imageFilterModel": "glm-5.3-flash",
			"copywritingModel": "claude-fable-5-2",
			"promptGenModel":   "claude-fable-5-2",
			"imageModel":       "gpt-image-2.6-sunburst",
		},
	}, map[string]string{"projectKey": "jd_graphic"})

	mu.Lock()
	recordedModels = nil
	mu.Unlock()
	mergedRec, mergedReply := callAs(t, srv.handleJdGraphicAiAssist, lead, http.MethodPost, "/api/jd/graphic/ai-assist", map[string]any{
		"mode":         "draft_copy",
		"skuPoolId":    skuID,
		"slotIndex":    1,
		"directionTag": "通勤降噪",
	}, nil)
	if mergedRec.Code != http.StatusOK || !mergedReply.Success {
		t.Fatalf("同款合并 draft_copy 失败: code=%d msg=%s", mergedRec.Code, mergedReply.ErrorMessage)
	}
	mu.Lock()
	mergedCalls := append([]string(nil), recordedModels...)
	mu.Unlock()
	if len(mergedCalls) != 1 || mergedCalls[0] != "claude-fable-5-2" {
		t.Fatalf("同款模型应自动合并为 1 次请求(claude-fable-5-2)，实际=%v", mergedCalls)
	}

	// 7. 验证视觉选图强制忽略客户端传入 model，严格使用后台锁定的 imageFilterModel
	mu.Lock()
	recordedModels = nil
	mu.Unlock()
	fltRec, fltReply := callAs(t, srv.handleFilterJdSkuImages, lead, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/filter-images", skuID), map[string]any{
		"mode":  "ai",
		"model": "ignored-client-model",
	}, map[string]string{"id": fmt.Sprintf("%d", skuID)})
	if fltRec.Code != http.StatusOK || !fltReply.Success {
		t.Fatalf("视觉选图锁定校验失败: code=%d msg=%s", fltRec.Code, fltReply.ErrorMessage)
	}
	mu.Lock()
	fltCalls := append([]string(nil), recordedModels...)
	mu.Unlock()
	if len(fltCalls) != 1 || fltCalls[0] != "glm-5.3-flash" {
		t.Fatalf("视觉选图应强制锁定后台配置的 glm-5.3-flash，实际=%v", fltCalls)
	}
}

func TestJdSkuCumulative10AttemptsAbandonAndWorkplaceSync(t *testing.T) {
	origBase, origExtra, origMax := jdCollectRetryBaseDelay, jdCollectRateLimitExtraDelay, jdCollectRetryMaxDelay
	jdCollectRetryBaseDelay = 10 * time.Millisecond
	jdCollectRateLimitExtraDelay = 15 * time.Millisecond
	jdCollectRetryMaxDelay = 30 * time.Millisecond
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

	_, _, err := st.UpsertJdSkuPoolBatch(lead.OrgID, "测试机构", lead.ID, lead.Username, []model.JdSkuPoolItem{
		{SkuID: "100009990002", SkuName: "累计10次放弃测试商品", CatL1: "运动户外", CatL2: "户外装备", CatL3: "户外照明", MaxCount: 2, AssignDate: "2026-12-01"},
	})
	if err != nil {
		t.Fatalf("写入测试 SKU 失败: %v", err)
	}
	items, err := st.ListJdSkuPoolScoped(lead.OrgID, "", "", "", "", "", "", "", "", 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("查询初始 SKU 失败: len=%d err=%v", len(items), err)
	}
	targetID := items[0].ID

	waitJob := func() jdCollectJobStatus {
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			rec, rep := callAs(t, srv.handleGetJdCollectJob, lead, http.MethodGet, "/api/jd/graphic/skus/collect-job", nil, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("查询采集任务状态失败: %d", rec.Code)
			}
			var stResp jdCollectJobStatus
			b, _ := json.Marshal(rep.Data)
			_ = json.Unmarshal(b, &stResp)
			if !stResp.Running {
				return stResp
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("等待批量采集任务结束超时")
		return jdCollectJobStatus{}
	}

	// 1. 第 1 批设置 maxAttempts=4：失败 4 次后应保持 pending，不提前放弃
	r1, rep1 := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"ids":         []int64{targetID},
		"concurrency": 1,
		"maxAttempts": 4,
	}, nil)
	if r1.Code != http.StatusOK {
		t.Fatalf("第 1 批采集启动失败: %d %s", r1.Code, rep1.ErrorMessage)
	}
	_ = waitJob()

	collector.mu.Lock()
	aAfterFirst := collector.attempts["100009990002"]
	collector.mu.Unlock()
	if aAfterFirst != 4 {
		t.Fatalf("第 1 批尝试次数应为 4，实际=%d", aAfterFirst)
	}
	midItem, _ := st.GetJdSkuPoolItem(targetID)
	if midItem == nil || midItem.CollectStatus != "pending" || midItem.CollectAttempts != 4 {
		t.Fatalf("未满 10 次不应提前放弃，实际状态=%+v", midItem)
	}

	// 2. 第 2 批设置 maxAttempts=10：仅再尝试 6 次（累计 10 次）即触发永久放弃并移出待采池
	r2, rep2 := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"ids":         []int64{targetID},
		"concurrency": 1,
		"maxAttempts": 10,
	}, nil)
	if r2.Code != http.StatusOK {
		t.Fatalf("第 2 批采集启动失败: %d %s", r2.Code, rep2.ErrorMessage)
	}
	_ = waitJob()

	collector.mu.Lock()
	aTotal := collector.attempts["100009990002"]
	collector.mu.Unlock()
	if aTotal != 10 {
		t.Fatalf("两批累计尝试次数应严格等于 10（第 2 批仅再试 6 次），实际=%d", aTotal)
	}
	finalItem, _ := st.GetJdSkuPoolItem(targetID)
	if finalItem == nil || finalItem.CollectStatus != "failed" || finalItem.CollectAttempts != 10 {
		t.Fatalf("累计 10 次后应标为 failed 且记录次数=10，实际=%+v", finalItem)
	}

	// 3. 放弃后从任务池列表中消失，且 summary 同步为 pendingCollectSkus=0、failedCollectSkus=1
	listRec, listRep := callAs(t, srv.handleListJdSkus, lead, http.MethodGet, "/api/jd/graphic/skus", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("查询列表失败: %d", listRec.Code)
	}
	var listOut struct {
		Items   []model.JdSkuPoolItem `json:"items"`
		Summary struct {
			PendingCollectSkus int `json:"pendingCollectSkus"`
			FailedCollectSkus  int `json:"failedCollectSkus"`
		} `json:"summary"`
	}
	lb, _ := json.Marshal(listRep.Data)
	_ = json.Unmarshal(lb, &listOut)
	if len(listOut.Items) != 0 || listOut.Summary.PendingCollectSkus != 0 || listOut.Summary.FailedCollectSkus != 1 {
		t.Fatalf("放弃后列表应隐藏且统计应同步，实际=%+v", listOut)
	}

	// 4. 再次显式传入其 ID 发起批量采集或单条采集均被拒绝/跳过
	r3, _ := callAs(t, srv.handleStartJdCollectJob, lead, http.MethodPost, "/api/jd/graphic/skus/collect-job", map[string]any{
		"ids": []int64{targetID},
	}, nil)
	if r3.Code != http.StatusBadRequest {
		t.Fatalf("已放弃 SKU 再次批量采集应被拒绝(400)，实际=%d", r3.Code)
	}
	rSingle, _ := callAs(t, srv.handleCollectJdSku, lead, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/collect", targetID), map[string]any{}, map[string]string{"id": fmt.Sprintf("%d", targetID)})
	if rSingle.Code != http.StatusBadRequest {
		t.Fatalf("已放弃 SKU 单条采集应被拒绝(400)，实际=%d", rSingle.Code)
	}

	// 5. 工作台汇总、每日看板、放弃明细列表及操作日志全链路同步
	wpStats, wErr := st.GetWorkplaceBusinessStats()
	if wErr != nil || wpStats.JdGraphicSkuFailed != 1 || wpStats.JdGraphicSkuPending != 0 {
		t.Fatalf("工作台总览同步异常: err=%v stats=%+v", wErr, wpStats)
	}
	board, bErr := st.GetBizDashboardAnalytics("jd_graphic", lead.OrgID)
	if bErr != nil || board.SkuPoolFailed != 1 || board.SkuPoolPending != 0 || len(board.SkuAbandonedItems) != 1 || board.SkuAbandonedItems[0].CollectAttempts != 10 {
		t.Fatalf("业务看板同步放弃记录异常: err=%v board=%+v", bErr, board)
	}
	logs, _, lErr := st.ListBizLogs("jd_graphic", 0, "", "", 1, 20)
	if lErr != nil {
		t.Fatalf("查询操作日志失败: %v", lErr)
	}
	foundAbandonLog := false
	for _, lg := range logs {
		if lg.ActionType == "商详采集超限放弃" && strings.Contains(lg.Detail, "100009990002") {
			foundAbandonLog = true
			break
		}
	}
	if !foundAbandonLog {
		t.Fatalf("未记录「商详采集超限放弃」操作日志，logs=%+v", logs)
	}
}

func TestJdProxyTransportBypassAndTimeouts(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:57777")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:57777")

	tr := newJdHTTPTransport()
	if tr.MaxIdleConns != 256 || tr.MaxIdleConnsPerHost != 64 {
		t.Fatalf("连接池配置不符合预期: MaxIdleConns=%d MaxIdleConnsPerHost=%d", tr.MaxIdleConns, tr.MaxIdleConnsPerHost)
	}
	if tr.TLSHandshakeTimeout != 10*time.Second || tr.ResponseHeaderTimeout != 18*time.Second {
		t.Fatalf("超时配置不符合预期: TLS=%v RespHeader=%v", tr.TLSHandshakeTimeout, tr.ResponseHeaderTimeout)
	}
	if tr.ForceAttemptHTTP2 || tr.TLSNextProto == nil || len(tr.TLSNextProto) != 0 ||
		tr.TLSClientConfig == nil || len(tr.TLSClientConfig.NextProtos) != 1 || tr.TLSClientConfig.NextProtos[0] != "http/1.1" {
		t.Fatalf("应强制纯 HTTP/1.1 多连接并发以防单条 HTTP/2 队头阻塞: ForceH2=%v TLSNextProto=%v TLSConfig=%+v",
			tr.ForceAttemptHTTP2, tr.TLSNextProto, tr.TLSClientConfig)
	}

	bypassURLs := []string{
		"https://360buyimg.com/a.jpg",
		"https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/1/2/3/a.jpg",
		"https://jd.com/index.html",
		"https://item.jd.com/100007751145.html",
		"https://img.alicdn.com/a.png",
		"https://g.tbcdn.cn/a.png",
		"https://sns-img-qc.xhscdn.com/a.jpg",
		"https://p3.byteimg.com/a.jpg",
		"https://jdtw.tos-cn-beijing.volces.com/demo/1.jpg",
		"https://cdn.volccdn.com/demo/1.jpg",
		"https://bucket.oss-cn-beijing.aliyuncs.com/demo/1.jpg",
		"https://bucket.cos.ap-beijing.myqcloud.com/demo/1.jpg",
		"https://cdn.qiniucdn.com/demo/1.jpg",
		"http://localhost:8080/api/health",
		"http://127.0.0.1:8080/api/health",
		"http://[::1]:8080/api/health",
	}
	for _, raw := range bypassURLs {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("构造请求失败 %s: %v", raw, err)
		}
		proxyURL, pErr := tr.Proxy(req)
		if pErr != nil || proxyURL != nil {
			t.Fatalf("国内 CDN 或本机回环地址应强制直连绕过系统代理 (%s)，实际 proxy=%v err=%v", raw, proxyURL, pErr)
		}
	}

	extReq, _ := http.NewRequest(http.MethodGet, "https://api.openai.com/v1/models", nil)
	extProxy, extErr := tr.Proxy(extReq)
	if extErr != nil || extProxy == nil || extProxy.String() != "http://127.0.0.1:57777" {
		t.Fatalf("非直连列表外部域名应回退系统代理，实际 proxy=%v err=%v", extProxy, extErr)
	}
}

func TestJdProxyImageThumbAndFallback(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	img800 := makeSolid800JPEG(t)
	img360 := makePatternJPEG(t, "thumb_360")

	origLookup := ssrfLookupIPFunc
	ssrfLookupIPFunc = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("111.13.100.1")}, nil
	}
	ssrfDNSCacheMu.Lock()
	delete(ssrfDNSCache, "img10.360buyimg.com|false")
	ssrfDNSCacheMu.Unlock()
	defer func() {
		ssrfLookupIPFunc = origLookup
		ssrfDNSCacheMu.Lock()
		delete(ssrfDNSCache, "img10.360buyimg.com|false")
		ssrfDNSCacheMu.Unlock()
	}()

	origProxyTransport := jdImageHTTPClient.Transport
	defer func() {
		jdImageHTTPClient.Transport = origProxyTransport
	}()

	var mu sync.Mutex
	var requestedURLs []string
	var mode string
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		mu.Lock()
		requestedURLs = append(requestedURLs, u)
		curMode := mode
		mu.Unlock()

		if curMode == "thumb_ok" && strings.Contains(u, "/s360x360_jfs/") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
				Body:       io.NopCloser(bytes.NewReader(img360)),
			}, nil
		}
		if curMode == "thumb_404_fallback" && strings.Contains(u, "/s360x360_jfs/") {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     http.Header{"Content-Type": []string{"text/plain"}},
				Body:       io.NopCloser(strings.NewReader("not found")),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:       io.NopCloser(bytes.NewReader(img800)),
		}, nil
	})

	// 1. thumb=1 时优先请求 s360x360 缩略图并直接返回
	target1 := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/200/thumb_ok.jpg"
	mu.Lock()
	mode = "thumb_ok"
	requestedURLs = nil
	mu.Unlock()

	req1 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+target1+"&thumb=1", nil).WithContext(contextWithUserForTest(lead))
	rec1 := httptest.NewRecorder()
	srv.handleJdProxyImage(rec1, req1)
	if rec1.Code != http.StatusOK || !bytes.Equal(rec1.Body.Bytes(), img360) {
		t.Fatalf("thumb=1 应优先返回 360 缩略图: code=%d len=%d", rec1.Code, rec1.Body.Len())
	}
	if len(requestedURLs) != 1 || !strings.Contains(requestedURLs[0], "/s360x360_jfs/") || !strings.HasSuffix(requestedURLs[0], ".jpg.webp") {
		t.Fatalf("thumb=1 成功时应仅请求 1 次 s360x360_jfs .webp 缩略图，实际=%v", requestedURLs)
	}

	// 2. thumb=1 若 360 缩略图返回 404，立即无缝回退原始 s800x800 URL
	target2 := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/201/thumb_fallback.jpg"
	mu.Lock()
	mode = "thumb_404_fallback"
	requestedURLs = nil
	mu.Unlock()

	req2 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+target2+"&thumb=1", nil).WithContext(contextWithUserForTest(lead))
	rec2 := httptest.NewRecorder()
	srv.handleJdProxyImage(rec2, req2)
	if rec2.Code != http.StatusOK || !bytes.Equal(rec2.Body.Bytes(), img800) {
		t.Fatalf("缩略图 404 后应无缝回退返回 800 原图: code=%d len=%d", rec2.Code, rec2.Body.Len())
	}
	if len(requestedURLs) != 2 || !strings.Contains(requestedURLs[0], "/s360x360_jfs/") || !strings.HasSuffix(requestedURLs[0], ".jpg.webp") || !strings.Contains(requestedURLs[1], "/s800x800_jfs/") {
		t.Fatalf("期望先请求 s360x360_jfs .webp 再回退 s800x800_jfs，实际=%v", requestedURLs)
	}

	// 3. 未传 thumb=1 时直接请求原始 s800x800 URL
	mu.Lock()
	mode = "thumb_ok"
	requestedURLs = nil
	mu.Unlock()
	req3 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+target1, nil).WithContext(contextWithUserForTest(lead))
	rec3 := httptest.NewRecorder()
	srv.handleJdProxyImage(rec3, req3)
	if rec3.Code != http.StatusOK || !bytes.Equal(rec3.Body.Bytes(), img800) {
		t.Fatalf("未传 thumb=1 时应返回原图: code=%d", rec3.Code)
	}
	if len(requestedURLs) != 1 || !strings.Contains(requestedURLs[0], "/s800x800_jfs/") {
		t.Fatalf("未传 thumb=1 时应直接请求 s800x800_jfs，实际=%v", requestedURLs)
	}

	// 4. 验证 loadJdProxyImageCachedOrFetch 预热写入纯内存 LRU 后，handleJdProxyImage 直接返回 HIT 且零磁盘缓存目录
	clearJdProxyMemCache()
	targetPrewarm := "https://img10.360buyimg.com/pcpubliccms/s800x800_jfs/t1/100/202/prewarm_ok.jpg"
	mu.Lock()
	mode = "thumb_ok"
	requestedURLs = nil
	mu.Unlock()
	preBody, _, preState, preCode, preErr := loadJdProxyImageCachedOrFetch(context.Background(), targetPrewarm, true)
	if preErr != "" || preCode != http.StatusOK || preState != "MISS" || !bytes.Equal(preBody, img360) {
		t.Fatalf("预热拉取失败: code=%d state=%s err=%s len=%d", preCode, preState, preErr, len(preBody))
	}
	mu.Lock()
	requestedURLs = nil
	mu.Unlock()
	req4 := httptest.NewRequest(http.MethodGet, "/api/jd/proxy-image?url="+targetPrewarm+"&thumb=1", nil).WithContext(contextWithUserForTest(lead))
	rec4 := httptest.NewRecorder()
	srv.handleJdProxyImage(rec4, req4)
	if rec4.Code != http.StatusOK || rec4.Header().Get("X-Proxy-Cache") != "HIT" || !bytes.Equal(rec4.Body.Bytes(), img360) {
		t.Fatalf("预热后应直接命中内存 LRU 返回 HIT: code=%d cache=%s len=%d", rec4.Code, rec4.Header().Get("X-Proxy-Cache"), rec4.Body.Len())
	}
	if len(requestedURLs) != 0 {
		t.Fatalf("命中内存缓存不应再发起上游请求，实际=%v", requestedURLs)
	}
	if _, statErr := os.Stat(filepath.Join(st.DataDir(), "jd_proxy_cache")); !os.IsNotExist(statErr) {
		t.Fatalf("预热与代理过程不应生成本地 jd_proxy_cache 磁盘目录")
	}
}

func TestJdValidateSafeExternalEndpointDNSCache(t *testing.T) {
	origLookup := ssrfLookupIPFunc
	defer func() {
		ssrfLookupIPFunc = origLookup
	}()

	const testHost = "cdn-cache-test.360buyimg.com"
	const blockedHost = "evil-private-dns.example.com"
	ssrfDNSCacheMu.Lock()
	delete(ssrfDNSCache, testHost+"|false")
	delete(ssrfDNSCache, blockedHost+"|false")
	ssrfDNSCacheMu.Unlock()
	defer func() {
		ssrfDNSCacheMu.Lock()
		delete(ssrfDNSCache, testHost+"|false")
		delete(ssrfDNSCache, blockedHost+"|false")
		ssrfDNSCacheMu.Unlock()
	}()

	var lookups atomic.Int32
	ssrfLookupIPFunc = func(host string) ([]net.IP, error) {
		lookups.Add(1)
		if host == blockedHost {
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		}
		time.Sleep(15 * time.Millisecond)
		return []net.IP{net.ParseIP("111.13.100.1")}, nil
	}

	var wg sync.WaitGroup
	errs := make(chan error, 30)
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := ValidateSafeExternalEndpoint(fmt.Sprintf("https://%s/img_%d.jpg", testHost, idx), false); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发 SSRF 校验不应报错: %v", err)
	}
	if got := lookups.Load(); got != 1 {
		t.Fatalf("30 次并发同域名校验应只触发 1 次 DNS Lookup，实际=%d", got)
	}

	// 命中缓存后的后续调用不应再次触发 DNS 查询
	if err := ValidateSafeExternalEndpoint("https://"+testHost+"/another.jpg", false); err != nil {
		t.Fatalf("缓存命中调用失败: %v", err)
	}
	if got := lookups.Load(); got != 1 {
		t.Fatalf("缓存期内不应再次触发 DNS Lookup，实际=%d", got)
	}

	// 内网解析域名仍应被拦截且绝不写入正缓存
	if err := ValidateSafeExternalEndpoint("https://"+blockedHost+"/x.jpg", false); err == nil {
		t.Fatalf("解析到内网 IP 的域名应被 SSRF 拦截")
	}
	if err := ValidateSafeExternalEndpoint("https://"+blockedHost+"/x.jpg", false); err == nil {
		t.Fatalf("被拦截域名不应被正缓存，第二次也必须拦截")
	}
}

func TestHostGatewayMediaReadRateLimit(t *testing.T) {
	srv, _ := newWorkOrderTestServer(t)
	h := srv.Handler()

	// 1. 连续 600 次静态媒体读取（proxy-image / files / sku-files）不应触发 480/min 的 429 限流
	for i := 0; i < 600; i++ {
		path := "/api/jd/proxy-image?url=https%3A%2F%2Fimg10.360buyimg.com%2Fa.jpg"
		if i%3 == 1 {
			path = "/api/jd/files/1/demo.jpg"
		} else if i%3 == 2 {
			path = "/api/jd/graphic/sku-files/1/ref.jpg"
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "198.51.100.77:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("第 %d 次只读静态媒体请求不应触发 429 限流 (%s)", i+1, path)
		}
	}

	// 2. 上述 600 次媒体读取不应消耗普通 API 480/min 限流额度
	for i := 0; i < 480; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.RemoteAddr = "198.51.100.77:12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("普通 API 第 %d 次请求不应提前触发 429", i+1)
		}
	}
	req481 := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req481.RemoteAddr = "198.51.100.77:12345"
	rec481 := httptest.NewRecorder()
	h.ServeHTTP(rec481, req481)
	if rec481.Code != http.StatusTooManyRequests {
		t.Fatalf("普通 API 第 481 次请求应触发 429，实际=%d", rec481.Code)
	}
}

func TestJdGraphicDetailPreviewAndRecipeBoundaries(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)

	// 1. 插入无多视图 SKU 并通过 /skus/{id} 与 /preview-prompt 验证空指针与边界安全性
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		SkuID:   "100378335648",
		SkuName: "回力女鞋黑色软底乐福鞋 39",
		CatL1:   "运动户外",
		CatL2:   "运动鞋",
		CatL3:   "其它运动休闲鞋",
		Props:   map[string]string{"品牌": "回力（Warrior）", "尺码": "39", "颜色": "黑色【简约款】"},
		SkuSpecs: map[string]map[string]string{
			"100378335648": {"尺码": "39", "颜色": "黑色【简约款】"},
		},
		OrgID:       lead.OrgID,
		OrgName:     lead.OrgName,
		CreatorID:   lead.ID,
		CreatorName: lead.Username,
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("保存测试 SKU 失败: id=%d err=%v", skuID, err)
	}

	detRec, _ := callAs(t, srv.handleGetJdSkuDetail, lead, http.MethodGet, fmt.Sprintf("/api/jd/graphic/skus/%d", skuID), nil, map[string]string{"id": fmt.Sprintf("%d", skuID)})
	if detRec.Code != http.StatusOK {
		t.Fatalf("GET /skus/{id} 应成功，实际=%d body=%s", detRec.Code, detRec.Body.String())
	}

	missRec, _ := callAs(t, srv.handleGetJdSkuDetail, lead, http.MethodGet, "/api/jd/graphic/skus/999999", nil, map[string]string{"id": "999999"})
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("不存在的 SKU 应返回 404，实际=%d", missRec.Code)
	}

	prevRec, prevReply := callAs(t, srv.handlePreviewJdSkuPostPrompt, lead, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/preview-prompt", skuID), map[string]any{}, map[string]string{"id": fmt.Sprintf("%d", skuID)})
	if prevRec.Code != http.StatusOK || prevReply.Data == nil {
		t.Fatalf("无多视图 SKU 调用 /preview-prompt 不应崩溃或失败: code=%d body=%s", prevRec.Code, prevRec.Body.String())
	}

	// 2. 验证 /contents/{id}/recipe 在空文件、null JSON 与有效 JSON 下的边界行为
	cid, err := st.SaveJdContent(model.JdContentItem{
		BizType:      "graphic",
		SkuID:        "100378335648",
		SkuPoolID:    skuID,
		Title:        "回力黑色乐福鞋日常通勤穿搭实测",
		BodyText:     "软底鞋面挺括，日常百搭好穿。",
		OrgID:        lead.OrgID,
		OrgName:      lead.OrgName,
		UploaderID:   lead.ID,
		UploaderName: lead.Username,
	})
	if err != nil || cid <= 0 {
		t.Fatalf("保存测试图文失败: id=%d err=%v", cid, err)
	}

	recMissing, _ := callAs(t, srv.handleGetJdGraphicContentRecipe, lead, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", cid), nil, map[string]string{"id": fmt.Sprintf("%d", cid)})
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("未落盘 recipe_meta.json 时应返回 404，实际=%d", recMissing.Code)
	}

	recipeDir := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", cid))
	if mkErr := os.MkdirAll(recipeDir, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(recipeDir, "recipe_meta.json"), []byte("null"), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	recNull, recNullReply := callAs(t, srv.handleGetJdGraphicContentRecipe, lead, http.MethodGet, fmt.Sprintf("/api/jd/graphic/contents/%d/recipe", cid), nil, map[string]string{"id": fmt.Sprintf("%d", cid)})
	if recNull.Code != http.StatusOK || recNullReply.Data == nil {
		t.Fatalf("null recipe_meta.json 应安全返回非 nil 对象: code=%d body=%s", recNull.Code, recNull.Body.String())
	}
}

func TestJdContentItemsPrewarmWarmsAllMediaThumbCache(t *testing.T) {
	clearJdProxyMemCache()
	defer clearJdProxyMemCache()

	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	imgThumb := makePatternJPEG(t, "tos_webp_thumb")

	const host = "jdtw.tos-cn-beijing.volces.com"
	origLookup := ssrfLookupIPFunc
	ssrfLookupIPFunc = func(h string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("111.13.100.2")}, nil
	}
	ssrfDNSCacheMu.Lock()
	delete(ssrfDNSCache, host+"|false")
	ssrfDNSCacheMu.Unlock()
	defer func() {
		ssrfLookupIPFunc = origLookup
		ssrfDNSCacheMu.Lock()
		delete(ssrfDNSCache, host+"|false")
		ssrfDNSCacheMu.Unlock()
	}()

	origTransport := jdImageHTTPClient.Transport
	defer func() {
		jdImageHTTPClient.Transport = origTransport
	}()

	var mu sync.Mutex
	var fetchedURLs []string
	jdImageHTTPClient.Transport = mockRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		fetchedURLs = append(fetchedURLs, req.URL.String())
		mu.Unlock()
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/webp"}},
			Body:       io.NopCloser(bytes.NewReader(imgThumb)),
		}, nil
	})

	mediaURLs := []string{
		"https://" + host + "/post/1/1.jpg",
		"https://" + host + "/post/1/2.jpg",
		"https://" + host + "/post/1/3.jpg",
		"https://" + host + "/post/1/4.jpg",
	}
	_, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "100065130876",
		ProductName: "探路蜂头灯",
		Title:       "探路蜂黑红头灯林间实测",
		BodyText:    "林间光线暗时开近光柔和不刺眼。",
		CoverURL:    mediaURLs[0],
		MediaFiles: []model.JdMediaFile{
			{Name: "1.jpg", StoredName: "1.jpg", URL: mediaURLs[0], MimeType: "image/jpeg", Size: 100},
			{Name: "2.jpg", StoredName: "2.jpg", URL: mediaURLs[1], MimeType: "image/jpeg", Size: 100},
			{Name: "3.jpg", StoredName: "3.jpg", URL: mediaURLs[2], MimeType: "image/jpeg", Size: 100},
			{Name: "4.jpg", StoredName: "4.jpg", URL: mediaURLs[3], MimeType: "image/jpeg", Size: 100},
		},
		MediaCount:   4,
		AuditStatus:  "pending",
		OrgID:        lead.OrgID,
		OrgName:      lead.OrgName,
		UploaderID:   lead.ID,
		UploaderName: lead.Username,
	})
	if err != nil {
		t.Fatalf("保存测试待审成品失败: %v", err)
	}

	prewarmCtx, cancelPrewarm := context.WithCancel(context.Background())
	defer cancelPrewarm()
	srv.StartJdImagePrewarmer(prewarmCtx)

	listRec, _ := callAs(t, srv.handleListJdItems, lead, http.MethodGet, "/api/jd/graphic/items?auditStatus=pending", nil, map[string]string{"bizType": "graphic"})
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/jd/graphic/items 失败: code=%d body=%s", listRec.Code, listRec.Body.String())
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		allCached := true
		for _, u := range mediaURLs {
			if _, _, hit := getJdProxyMemCache(jdProxyCacheKey(u, true)); !hit {
				allCached = false
				break
			}
		}
		if allCached || time.Now().After(deadline) {
			if !allCached {
				t.Fatalf("待审成品 4 张 MediaFiles 缩略图应在列表请求后预热进入内存 LRU，已请求=%v", fetchedURLs)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestJdSkuImportShortfallColumnsAndAutoEnqueue(t *testing.T) {
	srv, st := newWorkOrderTestServer(t)
	lead := newJdLeadUser(t, st)
	srv.jdAutoProduceOnce.Do(func() {
		srv.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceVideo = make(chan jdAutoProduceReq, 16)
		srv.jdAutoProduceActive.Store(true)
	})

	// 1. 含上限(5)+主图数量(8)+还缺(3条/2.0/缺4篇/0条) 的多表头分配表，以及目标-已产差额表与非标准列序表
	rawShortfall := "商品一级分类名称\t商品二级分类名称\t商品三级分类名称\t商品sku编号\tSku名称\t最大上限\t主图数量\t还缺条数\n" +
		"运动户外\t运动服饰\t羽绒服\t100011110001\t羽绒服A\t5\t8\t3条\n" +
		"运动户外\t运动服饰\t冲锋衣\t100011110002\t冲锋衣B\t5\t6\t2.0\n" +
		"运动户外\t运动鞋\t跑步鞋\t100011110003\t跑步鞋C\t5\t9\t缺4篇\n" +
		"运动户外\t运动鞋\t篮球鞋\t100011110004\t满额跳过品D\t5\t7\t0条\n"

	dryRec, dryReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?dryRun=1&assignDate=2026-12-09", map[string]any{
		"rawText": rawShortfall,
		"dryRun":  true,
	}, nil)
	if dryRec.Code != http.StatusOK {
		t.Fatalf("缺口表干跑失败: %d %s", dryRec.Code, dryReply.ErrorMessage)
	}
	dryBytes, _ := json.Marshal(dryReply.Data)
	var dryOut struct {
		TotalRows            int `json:"totalRows"`
		TotalSlots           int `json:"totalSlots"`
		ZeroShortfallSkipped int `json:"zeroShortfallSkipped"`
	}
	_ = json.Unmarshal(dryBytes, &dryOut)
	if dryOut.TotalRows != 3 || dryOut.TotalSlots != 9 || dryOut.ZeroShortfallSkipped != 1 {
		t.Fatalf("缺口表干跑统计不符合预期: %+v raw=%s", dryOut, string(dryBytes))
	}

	impRec, impReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?assignDate=2026-12-09", map[string]any{
		"rawText": rawShortfall,
	}, nil)
	if impRec.Code != http.StatusOK {
		t.Fatalf("缺口表入库失败: %d %s", impRec.Code, impReply.ErrorMessage)
	}

	// 2. 测试「目标篇数 + 已产出篇数」自动算差额（5-2=3，5-5=0跳过）与非标准列序（贝壳英文 4 列 + 3 列缺少条数）
	rawDiffAndCustom := "商品sku编号\tSku名称\t目标篇数\t已产出篇数\n" +
		"100022220001\t瑜伽裤E\t5\t2\n" +
		"100022220002\t瑜伽垫F\t5\t5\n"
	diffRec, diffReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?assignDate=2026-12-09", map[string]any{
		"rawText": diffAndTrim(rawDiffAndCustom),
	}, nil)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("目标-已产差额表入库失败: %d %s", diffRec.Code, diffReply.ErrorMessage)
	}
	diffBytes, _ := json.Marshal(diffReply.Data)
	var diffOut struct {
		Created              int `json:"created"`
		TotalSlots           int `json:"totalSlots"`
		ZeroShortfallSkipped int `json:"zeroShortfallSkipped"`
	}
	_ = json.Unmarshal(diffBytes, &diffOut)
	if diffOut.Created != 1 || diffOut.TotalSlots != 3 || diffOut.ZeroShortfallSkipped != 1 {
		t.Fatalf("目标-已产差额表统计异常: %+v raw=%s", diffOut, string(diffBytes))
	}

	// 贝壳英文 4 列不串列
	rawBeike := "sku_name\titem_first_cate_name\titem_second_cate_name\tsku_id\n" +
		"三合一冲锋衣G\t运动户外\t户外服饰\t100033330001\n"
	beikeRec, beikeReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?assignDate=2026-12-09&defaultMaxCount=2", map[string]any{
		"rawText": rawBeike,
	}, nil)
	if beikeRec.Code != http.StatusOK {
		t.Fatalf("贝壳英文4列导入失败: %d %s", beikeRec.Code, beikeReply.ErrorMessage)
	}

	// 3. 验证已采集就绪且已有 1 篇非驳回产出的 SKU 二次导入「缺口=2」时自动累加为 3 并入队自动补产
	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "100044440001",
		SkuName:       "存量二次补缺口冲锋衣",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		AssignDate:    "2026-12-09",
		MaxCount:      1,
		CollectStatus: "success",
		CoverURL:      "https://img14.360buyimg.com/n1/s800x800_jfs/t1/shortfall_ready.jpg",
		MainImages:    []string{"https://img14.360buyimg.com/n1/s800x800_jfs/t1/shortfall_ready.jpg"},
		ImageFilter:   &model.JdSkuImageFilter{Status: "ai_filtered"},
		OrgID:         lead.OrgID,
		OrgName:       lead.OrgName,
	})
	if err != nil {
		t.Fatalf("创建存量 SKU 失败: %v", err)
	}
	if _, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuPoolID:   skuPoolID,
		SkuID:       "100044440001",
		AssignDate:  "2026-12-09",
		SlotIndex:   1,
		Title:       "首篇已产出种草图",
		AuditStatus: "approved",
		OrgID:       lead.OrgID,
		OrgName:     lead.OrgName,
	}); err != nil {
		t.Fatalf("保存首篇成片失败: %v", err)
	}

	reImpText := "商品sku编号\tSku名称\t缺口\n100044440001\t存量二次补缺口冲锋衣\t2\n"
	reRec, reReply := callAs(t, srv.handleImportJdSkus, lead, http.MethodPost, "/api/jd/graphic/skus/import?assignDate=2026-12-09", map[string]any{
		"rawText": reImpText,
	}, nil)
	if reRec.Code != http.StatusOK {
		t.Fatalf("存量二次补缺口导入失败: %d %s", reRec.Code, reReply.ErrorMessage)
	}
	reBytes, _ := json.Marshal(reReply.Data)
	var reOut struct {
		Updated             int `json:"updated"`
		TotalSlots          int `json:"totalSlots"`
		AutoProduceEnqueued int `json:"autoProduceEnqueued"`
	}
	_ = json.Unmarshal(reBytes, &reOut)
	if reOut.Updated != 1 || reOut.TotalSlots != 3 || reOut.AutoProduceEnqueued != 1 {
		t.Fatalf("存量二次补缺口应累加至 3 条并入队自动补产，实际: %+v raw=%s", reOut, string(reBytes))
	}

	list, _ := st.ListJdSkuPoolRange(lead.OrgID, "2026-12-09", "", "", "", "", "", "", "", "", "", 0)
	bySku := make(map[string]model.JdSkuPoolItem, len(list))
	for _, it := range list {
		bySku[it.SkuID] = it
	}
	if bySku["100011110001"].MaxCount != 3 || bySku["100011110002"].MaxCount != 2 || bySku["100011110003"].MaxCount != 4 {
		t.Fatalf("缺口条数未按表格实际缺口入库: A=%d B=%d C=%d", bySku["100011110001"].MaxCount, bySku["100011110002"].MaxCount, bySku["100011110003"].MaxCount)
	}
	if _, hasZero := bySku["100011110004"]; hasZero {
		t.Fatalf("显式缺 0 条的商品不应入库")
	}
	if bySku["100022220001"].MaxCount != 3 {
		t.Fatalf("目标5-已产2 应入库为 3 条，实际 %d", bySku["100022220001"].MaxCount)
	}
	if itBeike := bySku["100033330001"]; itBeike.SkuName != "三合一冲锋衣G" || itBeike.CatL1 != "运动户外" || itBeike.CatL2 != "户外服饰" || itBeike.MaxCount != 2 {
		t.Fatalf("贝壳英文 4 列映射或 defaultMaxCount 异常: %+v", itBeike)
	}
	if bySku["100044440001"].MaxCount != 3 {
		t.Fatalf("存量已有 1 篇再导缺口 2 应更新 MaxCount=3，实际 %d", bySku["100044440001"].MaxCount)
	}
	if got := len(srv.jdAutoProduceGraphic); got != 1 {
		t.Fatalf("期望自动入队 1 条就绪 SKU 补产，实际入队 %d", got)
	}
}

func diffAndTrim(s string) string {
	return strings.TrimSpace(s)
}
