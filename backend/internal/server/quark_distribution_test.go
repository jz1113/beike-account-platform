package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var distributionTestHeaders = []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "小红书号/抖音号", "账号等级", "粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"}

func distributionUploadTest(t *testing.T, handler http.Handler, token, route string, workbook []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	part, err := form.CreateFormFile("file", "客户回执.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(workbook); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/quark/distribution/"+route, &b)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%s 响应 %d：%s", route, rec.Code, rec.Body.String())
	}
	return rec
}

type distributionPreviewTest struct {
	Data struct {
		Rows    []model.DistributionRow
		Batch   *model.DistributionBatch
		Summary model.DistributionSummary
		Sheets  []distributionSheet
	}
}

func TestDistributionWorkbookMultipleSheetsAndConflicts(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)
	org, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "评级测试机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	const url = "https://www.douyin.com/user/ms4wratingtest"
	added, err := st.SubmitSingleQuarkAccount(org, 0, 1, "测试", []string{"2026-11-27", "评级达人", "REG_A", url, "2w", "66", "影视", "测试"})
	if err != nil || added.Accepted != 1 {
		t.Fatalf("提报失败：%+v，%v", added, err)
	}
	accounts, _, err := st.ListQuarkAccounts(store.QuarkAccountFilter{Keyword: "REG_A", Page: 1, Limit: 10})
	if err != nil || len(accounts) != 1 {
		t.Fatalf("查询测试账号失败：%+v，%v", accounts, err)
	}
	id := accounts[0].ID
	if err := st.ReviewSingleQuarkAccount(id, 1, "审核", "APPROVED", "通过"); err != nil {
		t.Fatal(err)
	}
	exp, err := st.CreateDeliveryExport(1, "审核", "rating-delivery", "", true)
	if err != nil || exp.Accepted != 1 {
		t.Fatalf("交付测试账号失败：%+v，%v", exp, err)
	}
	xl := excelize.NewFile()
	defer xl.Close()
	for _, sh := range []string{"空表", "华东", "华南", "隐藏明细"} {
		if _, err := xl.NewSheet(sh); err != nil {
			t.Fatal(err)
		}
	}
	set := func(sh, cell string, vals []string) {
		t.Helper()
		if err := xl.SetSheetRow(sh, cell, &vals); err != nil {
			t.Fatal(err)
		}
	}
	set("Sheet1", "A1", []string{"说明"})
	set("Sheet1", "A2", []string{"这张表在导入时不匹配评级模板"})
	set("华东", "A1", distributionTestHeaders)
	set("华东", "A2", []string{"1", "抖音", "", "无匹配", "非主页", "", "", "D"})
	reordered := slices.Clone(distributionTestHeaders)
	reordered[3], reordered[4] = reordered[4], reordered[3]
	set("华南", "A2", reordered)
	set("华南", "A4", []string{"2", "抖音", "", url, "评级达人", "", "REG_A", "A"})
	set("隐藏明细", "A1", distributionTestHeaders)
	set("隐藏明细", "A2", []string{"1", "抖音", "", "不应导入", url})
	if err := xl.SetSheetVisible("隐藏明细", false); err != nil {
		t.Fatal(err)
	}
	buf, err := xl.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	upload := func(route string, fields map[string]string) *httptest.ResponseRecorder {
		return distributionUploadTest(t, h, token, route, buf.Bytes(), fields)
	}
	match := func(fields map[string]string) distributionPreviewTest {
		t.Helper()
		var p distributionPreviewTest
		if err := json.Unmarshal(upload("match", fields).Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	legacy := match(nil)
	if len(legacy.Data.Rows) != 2 || legacy.Data.Rows[1].SheetName != "华南" || legacy.Data.Rows[1].RowNo != 4 || !legacy.Data.Rows[1].Matched {
		t.Fatalf("原始行位置或跨表映射错误：%+v", legacy)
	}
	auto := map[string]string{"autoConfirm": "true", "requestKey": "rating-001"}
	res := match(auto)
	wantSheets := []distributionSheet{{Name: "Sheet1", Status: "unrecognized"}, {Name: "空表", Status: "empty"}, {Name: "华东", Status: "imported", Rows: 1}, {Name: "华南", Status: "imported", Rows: 1}}
	if !slices.Equal(res.Data.Sheets, wantSheets) || res.Data.Summary.ApprovedRows != 1 || res.Data.Summary.RejectedRows != 1 || res.Data.Batch == nil || res.Data.Batch.Synced != 1 || len(res.Data.Rows) != 0 {
		t.Fatalf("自动导入、工作表报告或计数错误：%+v", res)
	}
	replayed := match(auto)
	if replayed.Data.Batch == nil || replayed.Data.Batch.ID != res.Data.Batch.ID {
		t.Fatal("重试未返回同一批次")
	}
	if err := st.SaveCustomerRatingManual(id, 1, "测试", model.CustomerRatingState{AuditStatus: "审核通过", Level: "S"}, "复核"); err != nil {
		t.Fatal(err)
	}
	auto["requestKey"] = "rating-002"
	conflict := match(auto)
	if conflict.Data.Batch != nil || conflict.Data.Summary.ConflictRows != 1 || len(conflict.Data.Rows) != 1 || conflict.Data.Rows[0].SheetName != "华南" {
		t.Fatalf("回执应等待人工冲突处理：%+v", conflict)
	}
	history, err := st.ListDistributionBatches()
	if err != nil || len(history) != 1 {
		t.Fatalf("预览或重试错误写入批次：%+v，%v", history, err)
	}
	confirm := func(key, overrides string) model.DistributionBatch {
		t.Helper()
		var out struct{ Data model.DistributionBatch }
		if err := json.Unmarshal(upload("confirm", map[string]string{"requestKey": key, "overrideIds": overrides}).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data
	}
	retained := confirm("rating-002", "[]")
	if retained.Synced != 0 {
		t.Fatalf("不应覆盖人工评级：%+v", retained)
	}
	overridden := confirm("rating-003", fmt.Sprintf("[%d]", id))
	if overridden.Synced != 1 {
		t.Fatalf("显式覆盖未写入：%+v", overridden)
	}
	edits, err := st.ListCustomerRatingHistory(id)
	if err != nil || len(edits) != 2 || edits[0].Before.Level != "S" || edits[0].After.Level != "A" {
		t.Fatalf("人工评级覆盖记录错误：%+v，%v", edits, err)
	}
	// 导入后即使更新人工评级或发布了能识别说明表的新模板，历史导出仍复现已确认批次。
	if _, err := st.PublishImportTemplate("DISTRIBUTION", []model.ImportTemplateColumn{{Header: "说明", Field: "主页链接"}}, nil); err != nil {
		t.Fatal(err)
	}
	export := upload("export", map[string]string{"orgId": "0", "requestKey": "rating-002", "overrideIds": "[]"})
	exported, err := excelize.OpenReader(export.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer exported.Close()
	rows, err := exported.GetRows(exported.GetSheetName(0))
	if err != nil || len(rows) != 2 || rows[1][7] != "S" || rows[1][4] != url {
		t.Fatalf("合并分发表错误：%v，%v", rows, err)
	}

}

func TestDistributionWorkbook5000RowsCompactResponse(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	xl := excelize.NewFile()
	defer xl.Close()
	if _, err := xl.NewSheet("第二组"); err != nil {
		t.Fatal(err)
	}
	for _, sh := range xl.GetSheetList() {
		stream, err := xl.NewStreamWriter(sh)
		if err != nil {
			t.Fatal(err)
		}
		headers := make([]any, len(distributionTestHeaders))
		for i, h := range distributionTestHeaders {
			headers[i] = h
		}
		if err := stream.SetRow("A1", headers); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2500; i++ {
			n := strconv.Itoa(i)
			row := []any{n, "抖音", "", "回执样本", "https://www.douyin.com/user/" + n + sh, "", n, "A级", "1w", "50", "通过", "无", "", "", "", "备注"}
			if err := stream.SetRow("A"+strconv.Itoa(i+2), row); err != nil {
				t.Fatal(err)
			}
		}
		if err := stream.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	buf, err := xl.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)
	start := time.Now()
	res := distributionUploadTest(t, srv.Handler(), token, "match", buf.Bytes(), map[string]string{"autoConfirm": "true", "requestKey": "volume"})
	elapsed := time.Since(start)
	var out distributionPreviewTest
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.Batch == nil || out.Data.Batch.Total != 5000 || out.Data.Summary.UnmatchedRows != 5000 || len(out.Data.Sheets) != 2 || len(out.Data.Rows) != 0 || res.Body.Len() > 16<<10 {
		t.Fatalf("大批次返回结果错误：行数 %d，响应 %d 字节", out.Data.Summary.TotalRows, res.Body.Len())
	}
	t.Logf("本机两张工作表合计 5000 行，上传处理含解析、匹配与批次提交耗时 %s，HTTP 回包 %d 字节", elapsed, res.Body.Len())
}

func TestDistributionWorkbookPlatformIdHeaderCompat(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)

	headers := slices.Clone(distributionTestHeaders)
	headers[6] = "平台Id"

	xl := excelize.NewFile()
	defer xl.Close()
	sh := xl.GetSheetName(0)
	if err := xl.SetSheetRow(sh, "A1", &headers); err != nil {
		t.Fatal(err)
	}
	row := []string{"1", "抖音", "正常", "锋途", "https://www.douyin.com/user/MS4wLjABAAAAcompat", "正常", "51ZD7", "B", "10000", "20", "审核通过", "未重复", "2026-12-01 10:00:00", "已上传", "", ""}
	if err := xl.SetSheetRow(sh, "A2", &row); err != nil {
		t.Fatal(err)
	}
	buf, err := xl.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}

	res := distributionUploadTest(t, srv.Handler(), token, "match", buf.Bytes(), map[string]string{"autoConfirm": "true", "requestKey": "compat-plat-id"})
	var out distributionPreviewTest
	if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.Batch == nil || out.Data.Batch.Total != 1 || out.Data.Summary.ApprovedRows != 1 {
		t.Fatalf("第 7 列为 平台Id 的工作簿应正常匹配并导入，实际=%+v", out.Data)
	}
}
