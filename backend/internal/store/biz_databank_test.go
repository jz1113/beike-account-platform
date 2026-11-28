package store

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
)

func TestMultiBizTemplatesAndMapping(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "test_tpl.db"))
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	// 1. 查询美团与京东默认模板
	mtTpls, err := st.ListBizImportTemplates("meituan_novel")
	if err != nil || len(mtTpls) != 2 {
		t.Fatalf("期望美团小说 2 套模板，实际=%d err=%v", len(mtTpls), err)
	}
	jdTpls, err := st.ListBizImportTemplates("jd_graphic")
	if err != nil || len(jdTpls) != 2 {
		t.Fatalf("期望京东图文 2 套模板，实际=%d err=%v", len(jdTpls), err)
	}

	// 2. 自定义发布京东图文导入模板并递增版本号
	customCols := []model.ImportTemplateColumn{
		{Field: "种草图文标题", Header: "文章标题"},
		{Field: "京东SKU编号", Header: "商品SKU"},
		{Field: "种草正文内容", Header: "正文内容"},
		{Field: "", Header: "运营备注(忽略)"},
	}
	ver, err := st.PublishBizImportTemplate("jd_graphic", "JD_GRAPHIC_IMPORT", customCols, nil, "金卓")
	if err != nil || ver != 1 {
		t.Fatalf("发布自定义模板失败: ver=%d err=%v", ver, err)
	}

	// 3. 按自定义表头映射回系统字段顺序
	pos, ok := st.MapBizRowByTemplate("jd_graphic", "JD_GRAPHIC_IMPORT", []string{"文章标题", "商品SKU", "正文内容", "运营备注(忽略)"})
	if !ok || pos[5] != 0 || pos[0] != 1 || pos[6] != 2 {
		t.Fatalf("自定义模板列映射异常: ok=%v pos=%v", ok, pos)
	}

	// 4. 构建模板字节流与恢复默认
	wbBytes, fname, err := st.BuildBizTemplateWorkbookBytes("jd_graphic", "JD_GRAPHIC_IMPORT")
	if err != nil || len(wbBytes) == 0 || fname != "jd-graphic-template.xlsx" {
		t.Fatalf("生成自定义模板字节流失败: len=%d fname=%s err=%v", len(wbBytes), fname, err)
	}
	resetVer, err := st.ResetBizImportTemplate("jd_graphic", "JD_GRAPHIC_IMPORT", "金卓")
	if err != nil || resetVer != 2 {
		t.Fatalf("恢复默认模板失败: ver=%d err=%v", resetVer, err)
	}
}

func TestMultiBizDatabankImportDedupAndCheck(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "test_databank.db"))
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	// 1. 导入美团小说历史版权底库（含 1 条重复行）
	mtRows := [][]string{
		{"外部书号", "书名", "作者名", "分类频道", "版权方", "源站链接", "备注"},
		{"MT-1001", "山海秘闻录", "林深", "男频", "贝壳签约", "https://example.com/book/1001", "首期"},
		{"MT-1001", "山海秘闻录", "林深", "男频", "贝壳签约", "https://example.com/book/1001", "重复行"},
		{"MT-1002", "星河破晓", "苏青", "女频", "合作方A", "https://example.com/book/1002", ""},
	}
	batch, err := st.ImportBizDatabankRows("meituan_novel", "HISTORY", "mt_history.xlsx", []byte("mt-raw"), 1, "金卓", mtRows)
	if err != nil {
		t.Fatalf("导入美团底库失败: %v", err)
	}
	if batch.Accepted != 2 || batch.Duplicates != 1 || batch.KeysAdded == 0 {
		t.Fatalf("美团底库导入统计异常: %+v", batch)
	}

	// 2. 导入京东图文历史 SKU 与稿件底库
	jdRows := [][]string{
		{"京东SKU编号", "种草图文标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注"},
		{"1000889911", "春季空气炸锅深度实测", "旗舰空气炸锅", "京东发现好货", "https://item.jd.com/1000889911.html", "JD-ON-99", "已上线"},
	}
	jdBatch, err := st.ImportBizDatabankRows("jd_graphic", "HISTORY", "jd_history.xlsx", []byte("jd-raw"), 1, "金卓", jdRows)
	if err != nil || jdBatch.Accepted != 1 {
		t.Fatalf("导入京东底库失败: batch=%+v err=%v", jdBatch, err)
	}

	// 3. 业务侧强排重命中验证
	if hit, detail := st.CheckBizDatabankSubmission("meituan_novel", "MT-1001", "山海秘闻录", "林深", "", ""); !hit || detail == "" {
		t.Fatalf("期望命中美团历史底库，实际 hit=%v detail=%s", hit, detail)
	}
	if hit, _ := st.CheckBizDatabankSubmission("jd_graphic", "1000889911", "春季空气炸锅深度实测", "", "", ""); !hit {
		t.Fatalf("期望命中京东图文历史底库")
	}

	// 4. 跨项目统一分页查询与专属字段断言
	items, total, _, err := st.ListUnifiedDatabankItems(UnifiedDatabankFilter{
		AuthorizedProjects: []string{"meituan_novel", "jd_graphic"},
		DatabankKind:       "HISTORY",
		Page:               1,
		PageSize:           20,
	})
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("统一底库查询异常: total=%d len=%d err=%v", total, len(items), err)
	}
	var checkedMT, checkedJD bool
	for _, it := range items {
		if it.BizLine == "meituan_novel" && it.PrimaryCode == "MT-1001" {
			checkedMT = true
			if it.CopyrightHolder != "贝壳签约" || it.AuthorName != "林深" || it.Note != "首期" {
				t.Fatalf("美团专属字段异常: %+v", it)
			}
		}
		if it.BizLine == "jd_graphic" && it.PrimaryCode == "1000889911" {
			checkedJD = true
			if it.OnlineID != "JD-ON-99" || it.Note != "已上线" {
				t.Fatalf("京东专属字段异常: %+v", it)
			}
		}
	}
	if !checkedMT || !checkedJD {
		t.Fatalf("未匹配到预期的美团或京东测试条目: checkedMT=%v checkedJD=%v", checkedMT, checkedJD)
	}

	// 4.1 按业务原生表头导出工作簿断言
	mtXlsx, err := st.ExportUnifiedDatabankXlsx(UnifiedDatabankFilter{
		AuthorizedProjects: []string{"meituan_novel", "jd_graphic"},
		BizLine:            "meituan_novel",
		DatabankKind:       "HISTORY",
	})
	if err != nil || len(mtXlsx) == 0 {
		t.Fatalf("导出美团底库失败: err=%v", err)
	}
	mtWb, err := excelize.OpenReader(bytes.NewReader(mtXlsx))
	if err != nil {
		t.Fatalf("打开美团导出工作簿失败: %v", err)
	}
	mtSheetRows, _ := mtWb.GetRows(mtWb.GetSheetList()[0])
	_ = mtWb.Close()
	wantMTHeader := []string{"外部书号", "书名", "作者名", "分类频道", "版权方", "源站链接", "备注", "底库类型", "导入批次文件", "操作人", "入库时间"}
	if len(mtSheetRows) < 2 || !slices.Equal(mtSheetRows[0], wantMTHeader) {
		t.Fatalf("美团导出表头不匹配: got=%v want=%v", mtSheetRows[0], wantMTHeader)
	}

	jdXlsx, err := st.ExportUnifiedDatabankXlsx(UnifiedDatabankFilter{
		AuthorizedProjects: []string{"meituan_novel", "jd_graphic"},
		BizLine:            "jd_graphic",
		DatabankKind:       "HISTORY",
	})
	if err != nil || len(jdXlsx) == 0 {
		t.Fatalf("导出京东图文底库失败: err=%v", err)
	}
	jdWb, err := excelize.OpenReader(bytes.NewReader(jdXlsx))
	if err != nil {
		t.Fatalf("打开京东导出工作簿失败: %v", err)
	}
	jdSheetRows, _ := jdWb.GetRows(jdWb.GetSheetList()[0])
	_ = jdWb.Close()
	wantJDHeader := []string{"京东SKU编号", "种草图文标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注", "底库类型", "导入批次文件", "操作人", "入库时间"}
	if len(jdSheetRows) < 2 || !slices.Equal(jdSheetRows[0], wantJDHeader) {
		t.Fatalf("京东图文导出表头不匹配: got=%v want=%v", jdSheetRows[0], wantJDHeader)
	}

	outXlsx, err := st.CheckBizDatabankReadonlyRows("jd_graphic", [][]string{
		{"京东SKU编号", "种草图文标题"},
		{"1000889911", "春季空气炸锅深度实测"},
		{"9999999999", "全新未入库种草稿"},
	})
	if err != nil || len(outXlsx) == 0 {
		t.Fatalf("只读批量查重失败: len=%d err=%v", len(outXlsx), err)
	}

	// 5. 验证删除底库记录并释放排重键
	var delID int64
	for _, it := range items {
		if it.BizLine == "jd_graphic" {
			delID = it.ID
			break
		}
	}
	if err := st.DeleteBizDatabankItem("jd_graphic", delID); err != nil {
		t.Fatalf("删除底库条目失败: %v", err)
	}
	if hit, _ := st.CheckBizDatabankSubmission("jd_graphic", "1000889911", "春季空气炸锅深度实测", "", "", ""); hit {
		t.Fatalf("删除底库条目后应释放对应排重键")
	}

	// 6. 验证规则默认开启底库排重且支持显式关闭持久化
	defCfg, err := st.GetBizRuleConfig("meituan_novel")
	if err != nil || !defCfg.EnableDatabankDedup {
		t.Fatalf("期望默认开启数据底库排重，实际=%+v err=%v", defCfg, err)
	}
	defCfg.EnableDatabankDedup = false
	defCfg.UpdatedBy = "金卓"
	if err := st.SaveBizRuleConfig(defCfg); err != nil {
		t.Fatalf("保存业务规则失败: %v", err)
	}
	savedCfg, err := st.GetBizRuleConfig("meituan_novel")
	if err != nil || savedCfg.EnableDatabankDedup {
		t.Fatalf("期望关闭数据底库排重后持久化生效，实际=%+v err=%v", savedCfg, err)
	}
}
