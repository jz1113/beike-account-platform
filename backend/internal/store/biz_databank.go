package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

// ==================== 1. 多业务动态导入模板目录与引擎 ====================

type bizTemplateSpec struct {
	BizLine  string
	Category string
	Spec     templateSpec
}

var bizTemplateCatalog = []bizTemplateSpec{
	{
		BizLine:  "meituan_novel",
		Category: "SUBMISSION",
		Spec: templateSpec{
			Kind:       "MEITUAN_BOOK_BATCH",
			Title:      "书目批量立项模板",
			Filename:   "meituan-book-batch-template.xlsx",
			Fields:     []string{"外部书号", "书名", "作者名", "一级分类", "二级分类", "三级分类", "书籍简介", "关键词", "标签"},
			Required:   []string{"书名", "作者名", "一级分类"},
			TextFields: []int{0},
			Widths:     []float64{22, 26, 18, 14, 14, 14, 40, 22, 20},
		},
	},
	{
		BizLine:  "meituan_novel",
		Category: "DATABANK",
		Spec: templateSpec{
			Kind:       "MEITUAN_DATABANK",
			Title:      "书目版权与历史查重底库模板",
			Filename:   "meituan-databank-template.xlsx",
			Fields:     []string{"外部书号", "书名", "作者名", "分类频道", "版权方", "源站链接", "备注"},
			Required:   []string{"书名"},
			TextFields: []int{0},
			Widths:     []float64{22, 28, 18, 16, 20, 42, 26},
		},
	},
	{
		BizLine:  "jd_graphic",
		Category: "SUBMISSION",
		Spec: templateSpec{
			Kind:       "JD_GRAPHIC_IMPORT",
			Title:      "京东图文批量供稿模板",
			Filename:   "jd-graphic-template.xlsx",
			Fields:     []string{"京东SKU编号", "关联商品名称", "商品链接", "商品一级类目", "投放阵地", "种草图文标题", "种草正文内容"},
			Required:   []string{"种草图文标题"},
			TextFields: []int{0},
			Widths:     []float64{22, 26, 40, 18, 18, 30, 48},
		},
	},
	{
		BizLine:  "jd_graphic",
		Category: "DATABANK",
		Spec: templateSpec{
			Kind:       "JD_GRAPHIC_DATABANK",
			Title:      "京东图文历史SKU与稿件底库模板",
			Filename:   "jd-graphic-databank-template.xlsx",
			Fields:     []string{"京东SKU编号", "种草图文标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注"},
			Required:   []string{"京东SKU编号"},
			TextFields: []int{0, 5},
			Widths:     []float64{22, 30, 26, 18, 40, 24, 26},
		},
	},
	{
		BizLine:  "jd_video",
		Category: "SUBMISSION",
		Spec: templateSpec{
			Kind:       "JD_VIDEO_IMPORT",
			Title:      "京东视频批量供稿模板",
			Filename:   "jd-video-template.xlsx",
			Fields:     []string{"京东SKU编号", "关联商品名称", "商品链接", "商品一级类目", "投放阵地", "短视频标题", "分镜与口播脚本", "视频时长(秒)", "画面比例"},
			Required:   []string{"短视频标题"},
			TextFields: []int{0},
			Widths:     []float64{22, 26, 40, 18, 18, 30, 46, 16, 14},
		},
	},
	{
		BizLine:  "jd_video",
		Category: "DATABANK",
		Spec: templateSpec{
			Kind:       "JD_VIDEO_DATABANK",
			Title:      "京东视频历史SKU与稿件底库模板",
			Filename:   "jd-video-databank-template.xlsx",
			Fields:     []string{"京东SKU编号", "短视频标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注"},
			Required:   []string{"京东SKU编号"},
			TextFields: []int{0, 5},
			Widths:     []float64{22, 30, 26, 18, 40, 24, 26},
		},
	},
}

func lookupBizTemplateSpec(bizLine, kind string) (bizTemplateSpec, error) {
	for _, item := range bizTemplateCatalog {
		if item.BizLine == bizLine && item.Spec.Kind == kind {
			return item, nil
		}
	}
	return bizTemplateSpec{}, errors.New("不支持的业务模板类型")
}

func renderTemplateWorkbookBytes(sp templateSpec, cols []model.ImportTemplateColumn) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "工作表1"
	_ = f.SetSheetName("Sheet1", sheet)
	hdrStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E5EEF8"}, Pattern: 1},
	})
	hlStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "7C2D12"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"FFF2CC"}, Pattern: 1},
	})
	textFmt := "@"
	textStyle, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &textFmt})

	for i, c := range cols {
		colName, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellStr(sheet, colName+"1", c.Header)
		fieldIdx := slices.Index(sp.Fields, c.Field)
		if fieldIdx >= 0 && fieldIdx < len(sp.Widths) {
			_ = f.SetColWidth(sheet, colName, colName, sp.Widths[fieldIdx])
		} else {
			_ = f.SetColWidth(sheet, colName, colName, 22)
		}
		if fieldIdx >= 0 && slices.Contains(sp.TextFields, fieldIdx) {
			_ = f.SetColStyle(sheet, colName, textStyle)
		}
		if fieldIdx >= 0 && slices.Contains(sp.Highlight, fieldIdx) {
			_ = f.SetCellStyle(sheet, colName+"1", colName+"1", hlStyle)
		} else {
			_ = f.SetCellStyle(sheet, colName+"1", colName+"1", hdrStyle)
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ListBizImportTemplates 查询指定子项目的导入模板列表（夸克桥接旧表，其余业务读取 biz_import_templates）
func (s *Store) ListBizImportTemplates(bizLine string) ([]model.ImportTemplateInfo, error) {
	var catalog []bizTemplateSpec
	query := `SELECT kind, version, columns_json, COALESCE(LENGTH(workbook), 0), updated_at
		FROM biz_import_templates WHERE biz_line = ? AND (kind, version) IN (
			SELECT kind, MAX(version) FROM biz_import_templates WHERE biz_line = ? GROUP BY kind
		)`
	args := []any{bizLine, bizLine}
	if bizLine == "quark_account" {
		for _, spec := range templateCatalog {
			catalog = append(catalog, bizTemplateSpec{BizLine: bizLine, Category: quarkTemplateCategory(spec.Kind), Spec: spec})
		}
		query = `SELECT kind, version, columns_json, COALESCE(LENGTH(workbook), 0), updated_at
			FROM quark_import_templates WHERE (kind, version) IN (
				SELECT kind, MAX(version) FROM quark_import_templates GROUP BY kind
			)`
		args = nil
	} else {
		for _, entry := range bizTemplateCatalog {
			if entry.BizLine == bizLine {
				catalog = append(catalog, entry)
			}
		}
	}

	out := make([]model.ImportTemplateInfo, 0, len(catalog))
	positions := make(map[string]int, len(catalog))
	for _, entry := range catalog {
		sp := entry.Spec
		positions[sp.Kind] = len(out)
		out = append(out, model.ImportTemplateInfo{
			Kind: sp.Kind, BizLine: bizLine, Category: entry.Category, Title: sp.Title, Filename: sp.Filename,
			SystemFields: slices.Clone(sp.Fields), RequiredFields: slices.Clone(sp.Required), Columns: defaultTemplateColumns(sp),
		})
	}
	if len(out) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, cols string
		var version, workbookSize int
		var updatedAt int64
		if err := rows.Scan(&kind, &version, &cols, &workbookSize, &updatedAt); err != nil {
			return nil, err
		}
		i, ok := positions[kind]
		if !ok {
			continue
		}
		out[i].Version = version
		out[i].UpdatedAt = updatedAt
		out[i].HasCustomFile = workbookSize > 0
		var customCols []model.ImportTemplateColumn
		if json.Unmarshal([]byte(cols), &customCols) == nil && len(customCols) > 0 {
			out[i].Columns = customCols
		}
	}
	return out, rows.Err()
}

// ListAuthorizedImportTemplates 按授权子项目列表汇聚全部导入模板
func (s *Store) ListAuthorizedImportTemplates(bizLines []string) ([]model.ImportTemplateInfo, error) {
	out := make([]model.ImportTemplateInfo, 0, 16)
	for _, bl := range bizLines {
		items, err := s.ListBizImportTemplates(bl)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func (s *Store) BuildBizTemplateWorkbookBytes(bizLine, kind string) ([]byte, string, error) {
	if bizLine == "quark_account" {
		return s.BuildTemplateWorkbookBytes(kind)
	}
	entry, err := lookupBizTemplateSpec(bizLine, kind)
	if err != nil {
		return nil, "", err
	}
	sp := entry.Spec
	cols := defaultTemplateColumns(sp)
	var colsJSON string
	var customWB []byte
	if qErr := s.db.QueryRow(`
		SELECT columns_json, workbook
		FROM biz_import_templates
		WHERE biz_line = ? AND kind = ?
		ORDER BY version DESC LIMIT 1`,
		bizLine, sp.Kind,
	).Scan(&colsJSON, &customWB); qErr == nil {
		if len(customWB) > 0 {
			return customWB, sp.Filename, nil
		}
		var parsed []model.ImportTemplateColumn
		if json.Unmarshal([]byte(colsJSON), &parsed) == nil && len(parsed) > 0 {
			cols = parsed
		}
	}
	data, err := renderTemplateWorkbookBytes(sp, cols)
	return data, sp.Filename, err
}

func (s *Store) PublishBizImportTemplate(bizLine, kind string, cols []model.ImportTemplateColumn, customWorkbook []byte, actorName string) (int, error) {
	if bizLine == "quark_account" {
		return s.PublishImportTemplate(kind, cols, customWorkbook)
	}
	entry, err := lookupBizTemplateSpec(bizLine, kind)
	if err != nil {
		return 0, err
	}
	sp := entry.Spec
	if err := validateTemplateColumns(sp, cols); err != nil {
		return 0, err
	}
	if len(customWorkbook) > 2<<20 {
		return 0, errors.New("模板工作簿大小不能超过 2MB")
	}
	if len(customWorkbook) > 0 {
		cleanWB, fileHeaders, sErr := quarknorm.SanitizeTemplateWorkbook(customWorkbook, sp.Kind)
		if sErr != nil {
			return 0, sErr
		}
		if len(fileHeaders) != len(cols) {
			return 0, fmt.Errorf("上传的工作簿首行共 %d 列，与提交的 %d 列配置不一致", len(fileHeaders), len(cols))
		}
		for i, fh := range fileHeaders {
			ch := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(cols[i].Header), "*"))
			if !strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(fh), "*"), ch) {
				return 0, fmt.Errorf("第 %d 列表头「%s」与工作簿首行「%s」不一致，请重新识别后发布", i+1, cols[i].Header, fh)
			}
		}
		customWorkbook = cleanWB
	}

	sig := templateHeaderSignature(cols)
	histRows, qErr := s.db.Query(`SELECT columns_json FROM biz_import_templates WHERE biz_line = ? AND kind = ?`, bizLine, sp.Kind)
	if qErr == nil {
		var conflict bool
		for histRows.Next() {
			var cj string
			if histRows.Scan(&cj) == nil {
				var oldCols []model.ImportTemplateColumn
				if json.Unmarshal([]byte(cj), &oldCols) == nil && len(oldCols) > 0 {
					if templateHeaderSignature(oldCols) == sig && !templateMappingEqual(oldCols, cols) {
						conflict = true
						break
					}
				}
			}
		}
		histRows.Close()
		if conflict {
			return 0, errors.New("该组表头列名已在历史版本绑定过其他系统字段，请调整列名后发布以避免旧数据解析歧义")
		}
	}

	var maxVer int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM biz_import_templates WHERE biz_line = ? AND kind = ?`, bizLine, sp.Kind).Scan(&maxVer)
	nextVer := maxVer + 1
	b, _ := json.Marshal(cols)
	_, err = s.db.Exec(`
		INSERT INTO biz_import_templates (biz_line, kind, version, columns_json, workbook, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		bizLine, sp.Kind, nextVer, string(b), customWorkbook, strings.TrimSpace(actorName), time.Now().UnixMilli(),
	)
	return nextVer, err
}

func (s *Store) ResetBizImportTemplate(bizLine, kind, actorName string) (int, error) {
	if bizLine == "quark_account" {
		return s.ResetImportTemplate(kind)
	}
	entry, err := lookupBizTemplateSpec(bizLine, kind)
	if err != nil {
		return 0, err
	}
	return s.PublishBizImportTemplate(bizLine, entry.Spec.Kind, defaultTemplateColumns(entry.Spec), nil, actorName)
}

func (s *Store) MapBizRowByTemplate(bizLine, kind string, rawHeaders []string) (positions []int, ok bool) {
	if bizLine == "quark_account" {
		return s.MapRowByTemplate(kind, rawHeaders)
	}
	entry, err := lookupBizTemplateSpec(bizLine, kind)
	if err != nil {
		return nil, false
	}
	sp := entry.Spec
	trimmed := make([]string, len(rawHeaders))
	for i, h := range rawHeaders {
		trimmed[i] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(h), "*"))
	}
	for len(trimmed) > 0 && trimmed[len(trimmed)-1] == "" {
		trimmed = trimmed[:len(trimmed)-1]
	}

	versions := [][]model.ImportTemplateColumn{defaultTemplateColumns(sp)}
	rows, qErr := s.db.Query(`SELECT columns_json FROM biz_import_templates WHERE biz_line = ? AND kind = ? ORDER BY version DESC`, bizLine, sp.Kind)
	if qErr == nil {
		for rows.Next() {
			var cj string
			if rows.Scan(&cj) == nil {
				var cols []model.ImportTemplateColumn
				if json.Unmarshal([]byte(cj), &cols) == nil && len(cols) > 0 {
					versions = append(versions, cols)
				}
			}
		}
		rows.Close()
	}

	for _, cols := range versions {
		if len(cols) != len(trimmed) {
			continue
		}
		match := true
		for i, c := range cols {
			ch := strings.TrimSuffix(strings.TrimSpace(c.Header), "*")
			if !strings.EqualFold(ch, trimmed[i]) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		pos := make([]int, len(sp.Fields))
		for i := range pos {
			pos[i] = -1
		}
		for colIdx, c := range cols {
			if fIdx := slices.Index(sp.Fields, c.Field); fIdx >= 0 {
				pos[fIdx] = colIdx
			}
		}
		return pos, true
	}
	return nil, false
}

// ==================== 2. 业务规则与模板全景聚合 ====================

func (s *Store) ListProjectRegistry() ([]model.BizProjectRegistryItem, error) {
	rows, err := s.db.Query(`
		SELECT project_key, dept_code, dept_label, project_label, unit_label, databank_enabled, sort_order, enabled,
		       ai_enabled, ai_capabilities_json, ai_config_json, ai_remark, ai_updated_by, ai_updated_at
		FROM biz_project_registry
		WHERE enabled = 1
		ORDER BY sort_order ASC, project_key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.BizProjectRegistryItem, 0, 8)
	for rows.Next() {
		var it model.BizProjectRegistryItem
		var dbEnabled, enabled, aiEnabled int
		var capJSON, cfgJSON string
		if err := rows.Scan(
			&it.ProjectKey, &it.DeptCode, &it.DeptLabel, &it.ProjectLabel, &it.UnitLabel,
			&dbEnabled, &it.SortOrder, &enabled,
			&aiEnabled, &capJSON, &cfgJSON, &it.AiRemark, &it.AiUpdatedBy, &it.AiUpdatedAt,
		); err != nil {
			return nil, err
		}
		it.DatabankEnabled = dbEnabled == 1
		it.Enabled = enabled == 1
		it.AiEnabled = aiEnabled == 1
		var rawCaps []string
		_ = json.Unmarshal([]byte(capJSON), &rawCaps)
		it.AiCapabilities = NormalizeAiCapabilities(rawCaps)
		if strings.TrimSpace(cfgJSON) != "" {
			if err := json.Unmarshal([]byte(cfgJSON), &it.AiConfig); err != nil {
				return nil, err
			}
		}
		// 兼容旧库中未配置、或曾显式开放创作的夸克项目。
		it.CreativeStudioLocked = it.ProjectKey == model.QuarkProjectKey
		if it.CreativeStudioLocked {
			it.AiConfig.CreativeStudioEnabled = boolPtr(false)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// GetGovernanceRulesOverview 聚合当前用户授权范围内的所有子项目准入规则、模板统计与底库体量
func (s *Store) GetGovernanceRulesOverview(authorizedProjects []string) (model.GovernanceRulesOverview, error) {
	out := model.GovernanceRulesOverview{
		Projects:  make([]model.GovernanceRuleProjectSummary, 0, len(authorizedProjects)),
		Templates: make([]model.ImportTemplateInfo, 0, 16),
	}

	regMap := map[string]model.BizProjectRegistryItem{}
	if regList, err := s.ListProjectRegistry(); err == nil {
		for _, item := range regList {
			regMap[item.ProjectKey] = item
		}
	}

	dbStats, err := s.GetGovernanceDatabankSummary(authorizedProjects)
	if err != nil {
		return out, err
	}
	statByBiz := map[string]model.DatabankProjectStat{}
	for _, st := range dbStats.ByBiz {
		statByBiz[st.BizLine] = st
	}

	for _, biz := range authorizedProjects {
		meta := findAdminBizMeta(biz)
		reg, ok := regMap[biz]
		deptLabel := meta.DeptLabel
		projLabel := meta.ProjectLabel
		unitLabel := meta.UnitLabel
		if ok {
			deptLabel = reg.DeptLabel
			projLabel = reg.ProjectLabel
			unitLabel = reg.UnitLabel
		}

		tpls, err := s.ListBizImportTemplates(biz)
		if err != nil {
			return out, err
		}
		out.Templates = append(out.Templates, tpls...)
		customTplCount := 0
		var latestTplAt int64
		for _, t := range tpls {
			if t.Version > 0 {
				customTplCount++
			}
			if t.UpdatedAt > latestTplAt {
				latestTplAt = t.UpdatedAt
			}
		}

		dbSt := statByBiz[biz]
		summary := model.GovernanceRuleProjectSummary{
			BizLine:                biz,
			DeptCode:               meta.DeptCode,
			DeptLabel:              deptLabel,
			ProjectLabel:           projLabel,
			UnitLabel:              unitLabel,
			TemplateCount:          len(tpls),
			CustomTemplateCount:    customTplCount,
			DatabankHistoryCount:   dbSt.HistoryCount,
			DatabankWhitelistCount: dbSt.WhitelistCount,
			DedupKeyCount:          dbSt.DedupKeyCount,
			UpdatedAt:              latestTplAt,
		}

		if biz == "quark_account" {
			qs, qErr := s.GetQuarkSettings()
			if qErr == nil {
				summary.QuarkSettings = &qs
			}
		} else if IsNonQuarkGovernanceBiz(biz) {
			br, bErr := s.GetBizRuleConfig(biz)
			if bErr == nil {
				summary.BizRule = &br
				summary.UpdatedBy = br.UpdatedBy
				if br.UpdatedAt > summary.UpdatedAt {
					summary.UpdatedAt = br.UpdatedAt
				}
			}
		}

		out.Projects = append(out.Projects, summary)
	}
	return out, nil
}

// ==================== 3. 多业务通用数据底库引擎（兼容夸克历史库 & 官方库） ====================

func normalizeKeyVal(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

func normalizeURLKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if _, canonical, _, err := quarknorm.NormalizeHomepage(s, false); err == nil && canonical != "" {
		return strings.ToLower(canonical)
	}
	s = strings.TrimSuffix(strings.ToLower(s), "/")
	if idx := strings.Index(s, "?"); idx > 0 {
		s = s[:idx]
	}
	return s
}

type databankKeyPair struct {
	Kind string
	Val  string
}

func extractBizDatabankKeys(bizLine, primaryCode, title, subTitle, onlineID, url string) []databankKeyPair {
	code := normalizeKeyVal(primaryCode)
	t := normalizeKeyVal(title)
	sub := normalizeKeyVal(subTitle)
	oid := normalizeKeyVal(onlineID)
	u := normalizeURLKey(url)

	keys := make([]databankKeyPair, 0, 4)
	add := func(k, v string) {
		if v == "" {
			return
		}
		for _, ex := range keys {
			if ex.Kind == k && ex.Val == v {
				return
			}
		}
		keys = append(keys, databankKeyPair{Kind: k, Val: v})
	}

	if bizLine == "meituan_novel" {
		if code != "" {
			add("CODE", code)
		}
		if t != "" && sub != "" {
			add("TITLE_AUTHOR", t+"|"+sub)
		} else if t != "" {
			add("TITLE_ONLY", t)
		}
		if u != "" {
			add("URL", u)
		}
		return keys
	}

	// 京东图文 / 京东视频 / 未来其他内容业务
	if oid != "" {
		add("ONLINE_ID", oid)
	}
	if code != "" && t != "" {
		add("SKU_TITLE", code+"|"+t)
	} else if code != "" {
		add("SKU_ONLY", code)
	} else if t != "" {
		add("TITLE_ONLY", t)
	}
	if u != "" {
		add("URL", u)
	}
	return keys
}

func buildSubmissionLookupKeys(bizLine, primaryCode, title, subTitle, onlineID, url string) []databankKeyPair {
	code := normalizeKeyVal(primaryCode)
	t := normalizeKeyVal(title)
	sub := normalizeKeyVal(subTitle)
	oid := normalizeKeyVal(onlineID)
	u := normalizeURLKey(url)

	keys := make([]databankKeyPair, 0, 5)
	add := func(k, v string) {
		if v == "" {
			return
		}
		keys = append(keys, databankKeyPair{Kind: k, Val: v})
	}

	if bizLine == "meituan_novel" {
		add("CODE", code)
		if t != "" && sub != "" {
			add("TITLE_AUTHOR", t+"|"+sub)
		}
		add("TITLE_ONLY", t)
		add("URL", u)
		return keys
	}

	add("ONLINE_ID", oid)
	add("SKU_ONLY", code)
	if code != "" && t != "" {
		add("SKU_TITLE", code+"|"+t)
	}
	add("TITLE_ONLY", t)
	add("URL", u)
	return keys
}

// CheckBizDatabankSubmission 校验新提报/新建内容是否命中指定业务的历史查重底库
func (s *Store) CheckBizDatabankSubmission(bizLine, primaryCode, title, subTitle, onlineID, url string) (bool, string) {
	candidates := buildSubmissionLookupKeys(bizLine, primaryCode, title, subTitle, onlineID, url)
	for _, k := range candidates {
		var itemID int64
		var hitTitle, hitCode, hitSub string
		err := s.db.QueryRow(`
			SELECT k.item_id, COALESCE(it.title, ''), COALESCE(it.primary_code, ''), COALESCE(it.sub_title, '')
			FROM biz_databank_keys k
			LEFT JOIN biz_databank_items it ON it.id = k.item_id
			WHERE k.biz_line = ? AND k.databank_kind = 'HISTORY' AND k.key_kind = ? AND k.key_val = ?
			LIMIT 1`,
			bizLine, k.Kind, k.Val,
		).Scan(&itemID, &hitTitle, &hitCode, &hitSub)
		if err == nil {
			parts := make([]string, 0, 3)
			if hitCode != "" {
				parts = append(parts, hitCode)
			}
			if hitTitle != "" {
				parts = append(parts, hitTitle)
			}
			if hitSub != "" {
				parts = append(parts, hitSub)
			}
			if len(parts) == 0 {
				return true, k.Val
			}
			return true, strings.Join(parts, " / ")
		}
	}
	return false, ""
}

type databankRowExtractor struct {
	idxCode    int
	idxTitle   int
	idxSub     int
	idxChannel int
	idxURL     int
	idxOnline  int
	idxNote    int
	idxStatus  int
}

func resolveDatabankHeaderIdx(bizLine string, headers []string, tplPos []int, tplOk bool) databankRowExtractor {
	ex := databankRowExtractor{
		idxCode: -1, idxTitle: -1, idxSub: -1, idxChannel: -1,
		idxURL: -1, idxOnline: -1, idxNote: -1, idxStatus: -1,
	}
	if tplOk {
		if bizLine == "meituan_novel" && len(tplPos) >= 7 {
			ex.idxCode, ex.idxTitle, ex.idxSub, ex.idxChannel, ex.idxStatus, ex.idxURL, ex.idxNote =
				tplPos[0], tplPos[1], tplPos[2], tplPos[3], tplPos[4], tplPos[5], tplPos[6]
			return ex
		}
		if (bizLine == "jd_graphic" || bizLine == "jd_video") && len(tplPos) >= 7 {
			ex.idxCode, ex.idxTitle, ex.idxSub, ex.idxChannel, ex.idxURL, ex.idxOnline, ex.idxNote =
				tplPos[0], tplPos[1], tplPos[2], tplPos[3], tplPos[4], tplPos[5], tplPos[6]
			return ex
		}
	}

	for i, raw := range headers {
		h := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "*")))
		switch {
		case strings.Contains(h, "sku") || strings.Contains(h, "书号") || strings.Contains(h, "bookid") || strings.Contains(h, "编号"):
			if ex.idxCode < 0 {
				ex.idxCode = i
			}
		case strings.Contains(h, "线上内容id") || strings.Contains(h, "线上id"):
			ex.idxOnline = i
		case strings.Contains(h, "书名") || strings.Contains(h, "图文标题") || strings.Contains(h, "视频标题") || strings.Contains(h, "标题"):
			if ex.idxTitle < 0 {
				ex.idxTitle = i
			}
		case strings.Contains(h, "作者") || strings.Contains(h, "商品名称") || strings.Contains(h, "关联商品"):
			if ex.idxSub < 0 {
				ex.idxSub = i
			}
		case strings.Contains(h, "频道") || strings.Contains(h, "分类") || strings.Contains(h, "阵地") || strings.Contains(h, "平台"):
			if ex.idxChannel < 0 {
				ex.idxChannel = i
			}
		case strings.Contains(h, "链接") || strings.Contains(h, "url"):
			if ex.idxURL < 0 {
				ex.idxURL = i
			}
		case strings.Contains(h, "版权") || strings.Contains(h, "状态") || strings.Contains(h, "授权"):
			if ex.idxStatus < 0 {
				ex.idxStatus = i
			}
		case strings.Contains(h, "备注"):
			if ex.idxNote < 0 {
				ex.idxNote = i
			}
		}
	}
	return ex
}

func safeRowCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

// ImportBizDatabankRows 导入非夸克多业务历史查重库或官方授权白名单库，自动写入排重主键
func (s *Store) ImportBizDatabankRows(bizLine, databankKind, filename string, rawBytes []byte, actorID int64, actorName string, sheetRows [][]string) (model.BizDatabankBatch, error) {
	if !IsNonQuarkGovernanceBiz(bizLine) {
		return model.BizDatabankBatch{}, errors.New("不支持该业务线的通用底库导入")
	}
	if databankKind != "HISTORY" && databankKind != "WHITELIST" {
		databankKind = "HISTORY"
	}
	if len(sheetRows) < 2 {
		return model.BizDatabankBatch{}, errors.New("上传表格至少需要包含表头行和 1 行数据")
	}

	sum := sha256.Sum256(rawBytes)
	fileHash := hex.EncodeToString(sum[:])

	tplKind := ""
	switch bizLine {
	case "meituan_novel":
		tplKind = "MEITUAN_DATABANK"
	case "jd_graphic":
		tplKind = "JD_GRAPHIC_DATABANK"
	case "jd_video":
		tplKind = "JD_VIDEO_DATABANK"
	}
	tplPos, tplOk := s.MapBizRowByTemplate(bizLine, tplKind, sheetRows[0])
	ex := resolveDatabankHeaderIdx(bizLine, sheetRows[0], tplPos, tplOk)

	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return model.BizDatabankBatch{}, err
	}
	defer tx.Rollback()

	batchID, err := tx.InsertReturningID(`
		INSERT INTO biz_databank_batches (biz_line, databank_kind, filename, file_hash, total, accepted, duplicates, rejected, keys_added, actor_id, actor_name, created_at)
		VALUES (?, ?, ?, ?, 0, 0, 0, 0, 0, ?, ?, ?)`,
		bizLine, databankKind, filename, fileHash, actorID, actorName, now,
	)
	if err != nil {
		return model.BizDatabankBatch{}, err
	}

	var total, accepted, duplicates, rejected, keysAdded int
	for _, row := range sheetRows[1:] {
		code := safeRowCell(row, ex.idxCode)
		title := safeRowCell(row, ex.idxTitle)
		sub := safeRowCell(row, ex.idxSub)
		channel := safeRowCell(row, ex.idxChannel)
		url := safeRowCell(row, ex.idxURL)
		onlineID := safeRowCell(row, ex.idxOnline)
		statusTag := safeRowCell(row, ex.idxStatus)
		note := safeRowCell(row, ex.idxNote)

		if code == "" && title == "" && sub == "" && url == "" && onlineID == "" {
			continue
		}
		total++

		if bizLine == "meituan_novel" && title == "" && code == "" {
			rejected++
			continue
		}
		if (bizLine == "jd_graphic" || bizLine == "jd_video") && code == "" && title == "" && onlineID == "" {
			rejected++
			continue
		}

		keys := extractBizDatabankKeys(bizLine, code, title, sub, onlineID, url)
		if len(keys) == 0 {
			rejected++
			continue
		}

		insertedKeys := make([]databankKeyPair, 0, len(keys))
		for _, kp := range keys {
			res, kErr := tx.Exec(`
				INSERT INTO biz_databank_keys (biz_line, databank_kind, key_kind, key_val, item_id)
				VALUES (?, ?, ?, ?, 0)
				ON CONFLICT (biz_line, databank_kind, key_kind, key_val) DO NOTHING`,
				bizLine, databankKind, kp.Kind, kp.Val,
			)
			if kErr != nil {
				continue
			}
			if aff, _ := res.RowsAffected(); aff > 0 {
				insertedKeys = append(insertedKeys, kp)
			}
		}

		if len(insertedKeys) == 0 {
			duplicates++
			continue
		}

		if statusTag == "" {
			if databankKind == "WHITELIST" {
				statusTag = "已授权白名单"
			} else {
				statusTag = "历史已沉淀"
			}
		}
		itemID, iErr := tx.InsertReturningID(`
			INSERT INTO biz_databank_items (batch_id, biz_line, databank_kind, channel, primary_code, title, sub_title, url, online_id, status_tag, extra_note, filename, actor_name, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			batchID, bizLine, databankKind, channel, code, title, sub, url, onlineID, statusTag, note, filename, actorName, now,
		)
		if iErr != nil {
			return model.BizDatabankBatch{}, iErr
		}
		for _, kp := range insertedKeys {
			_, _ = tx.Exec(`
				UPDATE biz_databank_keys SET item_id = ?
				WHERE biz_line = ? AND databank_kind = ? AND key_kind = ? AND key_val = ?`,
				itemID, bizLine, databankKind, kp.Kind, kp.Val,
			)
		}
		accepted++
		keysAdded += len(insertedKeys)
	}

	_, _ = tx.Exec(`
		UPDATE biz_databank_batches
		SET total = ?, accepted = ?, duplicates = ?, rejected = ?, keys_added = ?
		WHERE id = ?`,
		total, accepted, duplicates, rejected, keysAdded, batchID,
	)

	if err := tx.Commit(); err != nil {
		return model.BizDatabankBatch{}, err
	}

	batch := model.BizDatabankBatch{
		ID:           batchID,
		BizLine:      bizLine,
		DatabankKind: databankKind,
		Filename:     filename,
		FileHash:     fileHash,
		Total:        total,
		Accepted:     accepted,
		Duplicates:   duplicates,
		Rejected:     rejected,
		KeysAdded:    keysAdded,
		ActorID:      actorID,
		ActorName:    actorName,
		CreatedAt:    now,
	}
	s.RecordBizLog(bizLine, 0, "", actorID, actorName, "导入数据底库", filename, fmt.Sprintf("%s：新增 %d 条，重复 %d 条，跳过 %d 条", databankKind, accepted, duplicates, rejected))
	return batch, nil
}

// CheckBizDatabankReadonlyRows 对非夸克业务待检 Excel 执行只读批量查重，不写入任何底库数据
func (s *Store) CheckBizDatabankReadonlyRows(bizLine string, sheetRows [][]string) ([]byte, error) {
	if !IsNonQuarkGovernanceBiz(bizLine) {
		return nil, errors.New("不支持该业务线的通用只读查重")
	}
	if len(sheetRows) == 0 {
		return nil, errors.New("待查重表格为空")
	}
	headers := sheetRows[0]
	ex := resolveDatabankHeaderIdx(bizLine, headers, nil, false)

	out := excelize.NewFile()
	defer out.Close()
	sh := "查重结果"
	_ = out.SetSheetName("Sheet1", sh)

	outHeaders := append(append([]string{}, headers...), "查重结果", "命中来源", "命中详情")
	for cIdx, h := range outHeaders {
		cell, _ := excelize.CoordinatesToCellName(cIdx+1, 1)
		_ = out.SetCellValue(sh, cell, h)
	}

	for rIdx := 1; rIdx < len(sheetRows); rIdx++ {
		row := sheetRows[rIdx]
		code := safeRowCell(row, ex.idxCode)
		title := safeRowCell(row, ex.idxTitle)
		sub := safeRowCell(row, ex.idxSub)
		url := safeRowCell(row, ex.idxURL)
		onlineID := safeRowCell(row, ex.idxOnline)

		statusText := "未重复（可入库）"
		sourceText := "-"
		detailText := "-"

		candidates := buildSubmissionLookupKeys(bizLine, code, title, sub, onlineID, url)
		hit := false
		for _, kp := range candidates {
			var dbKind, hitTitle, hitCode string
			err := s.db.QueryRow(`
				SELECT k.databank_kind, COALESCE(it.title, ''), COALESCE(it.primary_code, '')
				FROM biz_databank_keys k
				LEFT JOIN biz_databank_items it ON it.id = k.item_id
				WHERE k.biz_line = ? AND k.key_kind = ? AND k.key_val = ?
				LIMIT 1`,
				bizLine, kp.Kind, kp.Val,
			).Scan(&dbKind, &hitTitle, &hitCode)
			if err == nil {
				hit = true
				statusText = "命中底库重复"
				if dbKind == "WHITELIST" {
					sourceText = "官方授权/白名单库"
				} else {
					sourceText = "历史查重底库"
				}
				detailText = strings.TrimSpace(hitCode + " " + hitTitle)
				if detailText == "" {
					detailText = kp.Val
				}
				break
			}
		}

		// 若底库未命中，继续检查当前业务在库主表
		if !hit && (code != "" || title != "") {
			if bizLine == "meituan_novel" {
				var bID, bName string
				err := s.db.QueryRow(`
					SELECT book_id, book_name
					FROM books
					WHERE (? <> '' AND LOWER(book_id) = LOWER(?)) OR (? <> '' AND LOWER(book_name) = LOWER(?))
					LIMIT 1`,
					code, code, title, title,
				).Scan(&bID, &bName)
				if err == nil {
					statusText = "命中在库书目"
					sourceText = "美团小说书库"
					detailText = bID + " / " + bName
				}
			} else {
				jdType := "graphic"
				if bizLine == "jd_video" {
					jdType = "video"
				}
				var itemCode, jTitle string
				err := s.db.QueryRow(`
					SELECT item_code, title
					FROM jd_contents
					WHERE biz_type = ?
					  AND ((? <> '' AND LOWER(sku_id) = LOWER(?)) OR (? <> '' AND LOWER(title) = LOWER(?)))
					LIMIT 1`,
					jdType, code, code, title, title,
				).Scan(&itemCode, &jTitle)
				if err == nil {
					statusText = "命中在库稿件"
					sourceText = "京东内容在库表"
					detailText = itemCode + " / " + jTitle
				}
			}
		}

		outRow := make([]string, len(outHeaders))
		for i := 0; i < len(headers) && i < len(row); i++ {
			outRow[i] = row[i]
		}
		outRow[len(headers)] = statusText
		outRow[len(headers)+1] = sourceText
		outRow[len(headers)+2] = detailText

		for cIdx, val := range outRow {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			_ = out.SetCellValue(sh, cell, val)
		}
	}

	buf, err := out.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DeleteBizDatabankItem 删除非夸克通用底库条目并同步释放排重键
func (s *Store) DeleteBizDatabankItem(bizLine string, id int64) error {
	if !IsNonQuarkGovernanceBiz(bizLine) {
		return errors.New("夸克底层历史库为只读沉淀库，不支持单条删除")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM biz_databank_keys WHERE biz_line = ? AND item_id = ?`, bizLine, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM biz_databank_items WHERE biz_line = ? AND id = ?`, bizLine, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return errors.New("目标底库记录不存在")
	}
	return tx.Commit()
}

// GetGovernanceDatabankSummary 聚合返回授权子项目维度的数据底库统计（直取全球查重/历史计数，跳过 43 万行 quark_accounts 扫描）
func (s *Store) GetGovernanceDatabankSummary(authorizedProjects []string) (model.GovernanceDatabankSummary, error) {
	load := func() (model.GovernanceDatabankSummary, error) {
		out := model.GovernanceDatabankSummary{
			ByBiz: make([]model.DatabankProjectStat, 0, len(authorizedProjects)),
		}
		for _, biz := range authorizedProjects {
			meta := findAdminBizMeta(biz)
			stat := model.DatabankProjectStat{
				BizLine:      biz,
				DeptCode:     meta.DeptCode,
				DeptLabel:    meta.DeptLabel,
				ProjectLabel: meta.ProjectLabel,
				Channels:     []string{},
			}
			if biz == "quark_account" {
				extra, err := s.getQuarkGlobalExtraCounts()
				if err != nil {
					return out, err
				}
				// 规则与底库页面只展示总量，授权进展各状态留给授权库按筛选条件查询。
				if err := s.db.QueryRow(`SELECT COUNT(*) FROM quark_auth_library`).Scan(&stat.WhitelistCount); err != nil {
					return out, err
				}
				stat.HistoryCount = extra.HistoryRowCount
				stat.DedupKeyCount = extra.DedupKeyCount
				stat.Channels = []string{"抖音", "小红书", "B站"}
			} else {
				if err := s.db.QueryRow(`SELECT
					COUNT(CASE WHEN databank_kind = 'HISTORY' THEN 1 END),
					COUNT(CASE WHEN databank_kind = 'WHITELIST' THEN 1 END)
					FROM biz_databank_items WHERE biz_line = ?`, biz).Scan(&stat.HistoryCount, &stat.WhitelistCount); err != nil {
					return out, err
				}
				if err := s.db.QueryRow(`SELECT COUNT(*) FROM biz_databank_keys WHERE biz_line = ?`, biz).Scan(&stat.DedupKeyCount); err != nil {
					return out, err
				}
				chRows, chErr := s.db.Query(`SELECT DISTINCT channel FROM biz_databank_items WHERE biz_line = ? AND channel <> '' ORDER BY channel LIMIT 30`, biz)
				if chErr == nil {
					for chRows.Next() {
						var ch string
						if chRows.Scan(&ch) == nil && strings.TrimSpace(ch) != "" {
							stat.Channels = append(stat.Channels, strings.TrimSpace(ch))
						}
					}
					chRows.Close()
				}
			}
			out.TotalHistory += stat.HistoryCount
			out.TotalWhitelist += stat.WhitelistCount
			out.TotalDedupKeys += stat.DedupKeyCount
			out.ByBiz = append(out.ByBiz, stat)
		}
		return out, nil
	}
	if s.dialect == DialectSQLite {
		return load()
	}
	res, err := cacheLoadData(s, "gov:databank_summary:"+strings.Join(authorizedProjects, ","), 2*time.Minute, load)
	if err != nil {
		return res, err
	}
	return cloneGovernanceDatabankSummary(res), nil
}

type UnifiedDatabankFilter struct {
	AuthorizedProjects []string
	BizLine            string
	DatabankKind       string // HISTORY | WHITELIST
	Channel            string
	Keyword            string
	Linked             string
	ChannelResult      string
	SubmitStart        string
	SubmitEnd          string
	LinkedStart        string
	LinkedEnd          string
	Page               int
	PageSize           int
}

func (s *Store) listQuarkHistorySlice(platform, keyword string, limit, offset int) ([]model.QuarkHistoryRecord, int, error) {
	conds := []string{"i.kind = 'HISTORY'", "s.outcome = 'ACCEPTED'"}
	args := []any{}
	if platform != "" && platform != "ALL" {
		conds = append(conds, "s.platform = ?")
		args = append(args, platform)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		conds = append(conds, "(s.nickname LIKE ? OR s.account_id LIKE ? OR s.homepage LIKE ?)")
		args = append(args, like, like, like)
	}
	where := strings.Join(conds, " AND ")

	var total int
	if platform == "" || platform == "ALL" {
		if keyword == "" {
			_ = s.db.QueryRow(`SELECT COALESCE(SUM(accepted), 0) FROM quark_imports WHERE kind = 'HISTORY'`).Scan(&total)
		}
	}
	if total == 0 {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_source_rows s JOIN quark_imports i ON i.id = s.batch_id WHERE `+where, args...).Scan(&total)
	}

	if limit <= 0 {
		return []model.QuarkHistoryRecord{}, total, nil
	}
	qArgs := append(slices.Clone(args), limit, offset)
	rows, err := s.db.Query(`
		SELECT s.id, s.batch_id, i.filename, s.platform, s.nickname, s.account_id, s.homepage, i.created_at
		FROM (
			SELECT s.id
			FROM quark_source_rows s
			JOIN quark_imports i ON i.id = s.batch_id
			WHERE `+where+`
			ORDER BY s.id DESC
			LIMIT ? OFFSET ?
		) page
		JOIN quark_source_rows s ON s.id = page.id
		JOIN quark_imports i ON i.id = s.batch_id
		ORDER BY s.id DESC`, qArgs...)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]model.QuarkHistoryRecord, 0, limit)
	for rows.Next() {
		var rec model.QuarkHistoryRecord
		if err := rows.Scan(&rec.ID, &rec.BatchID, &rec.Filename, &rec.Platform, &rec.Nickname, &rec.AccountID, &rec.Homepage, &rec.CreatedAt); err != nil {
			return nil, total, err
		}
		out = append(out, rec)
	}
	return out, total, nil
}

func (s *Store) listQuarkLibrarySlice(f QuarkLibraryFilter, limit, offset int) ([]model.QuarkAuthLibraryItem, int, error) {
	where, args := buildQuarkLibraryWhere(f)
	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_auth_library WHERE `+where, args...).Scan(&total)
	if limit <= 0 {
		return []model.QuarkAuthLibraryItem{}, total, nil
	}
	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(`
		SELECT id, platform, url_key, homepage, external_id, account_name, author_name, domain,
		       customer_level, submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
		       batch_id, filename, updated_at
		FROM quark_auth_library
		WHERE id IN (SELECT id FROM quark_auth_library WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?)
		ORDER BY id DESC`, qArgs...)
	if err != nil {
		return nil, total, err
	}
	defer rows.Close()
	out := make([]model.QuarkAuthLibraryItem, 0, limit)
	for rows.Next() {
		var it model.QuarkAuthLibraryItem
		if err := rows.Scan(
			&it.ID, &it.Platform, &it.URLKey, &it.Homepage, &it.ExternalID, &it.AccountName, &it.AuthorName, &it.Domain,
			&it.CustomerLevel, &it.SubmitAuthAt, &it.LinkedAt, &it.AuthDouyin, &it.AuthXiaohongshu, &it.AuthDianping, &it.AuthCtrip,
			&it.BatchID, &it.Filename, &it.UpdatedAt,
		); err != nil {
			return nil, total, err
		}
		it.PlatformAuth = computePlatformAuth(it.Platform, it.AuthDouyin, it.AuthXiaohongshu)
		out = append(out, it)
	}
	return out, total, nil
}

func normalizeBizDatabankItemFields(it *model.UnifiedDatabankItem) {
	if it.OnlineID == "" && strings.HasPrefix(it.ExtraNote, "线上ID:") {
		rest := strings.TrimPrefix(it.ExtraNote, "线上ID:")
		if parts := strings.SplitN(rest, " · ", 2); len(parts) == 2 {
			it.OnlineID = strings.TrimSpace(parts[0])
			it.Note = strings.TrimSpace(parts[1])
		} else {
			it.OnlineID = strings.TrimSpace(rest)
			it.Note = ""
		}
	} else {
		it.Note = it.ExtraNote
	}
	if it.BizLine == "meituan_novel" {
		it.AuthorName = it.SubTitle
		if it.StatusTag != "" && it.StatusTag != "历史已沉淀" && it.StatusTag != "已授权白名单" {
			it.CopyrightHolder = it.StatusTag
		}
	}
}

// ListUnifiedDatabankItems 跨业务统一分页查询数据底库（避免百万行大表 UNION ALL 全扫描）
func (s *Store) ListUnifiedDatabankItems(f UnifiedDatabankFilter) ([]model.UnifiedDatabankItem, int, *QuarkLibrarySummary, error) {
	kind := strings.ToUpper(strings.TrimSpace(f.DatabankKind))
	if kind != "WHITELIST" {
		kind = "HISTORY"
	}
	page := f.Page
	if page <= 0 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize <= 0 || pageSize > 50000 {
		pageSize = 50
	}
	offset := (page - 1) * pageSize

	targetBiz := strings.TrimSpace(f.BizLine)
	if targetBiz == "all" {
		targetBiz = ""
	}

	includeQuark := false
	nonQuarkBizList := make([]string, 0, len(f.AuthorizedProjects))
	for _, p := range f.AuthorizedProjects {
		if targetBiz != "" && p != targetBiz {
			continue
		}
		if p == "quark_account" {
			includeQuark = true
		} else {
			nonQuarkBizList = append(nonQuarkBizList, p)
		}
	}

	var nonQuarkTotal int
	var nonQuarkWhere string
	var nonQuarkArgs []any
	if len(nonQuarkBizList) > 0 {
		ph := make([]string, len(nonQuarkBizList))
		for i, b := range nonQuarkBizList {
			ph[i] = "?"
			nonQuarkArgs = append(nonQuarkArgs, b)
		}
		conds := []string{
			fmt.Sprintf("biz_line IN (%s)", strings.Join(ph, ",")),
			"databank_kind = ?",
		}
		nonQuarkArgs = append(nonQuarkArgs, kind)
		if ch := strings.TrimSpace(f.Channel); ch != "" && ch != "ALL" {
			conds = append(conds, "channel = ?")
			nonQuarkArgs = append(nonQuarkArgs, ch)
		}
		if kw := strings.TrimSpace(f.Keyword); kw != "" {
			like := "%" + kw + "%"
			conds = append(conds, "(primary_code LIKE ? OR title LIKE ? OR sub_title LIKE ? OR online_id LIKE ? OR status_tag LIKE ? OR url LIKE ? OR extra_note LIKE ?)")
			nonQuarkArgs = append(nonQuarkArgs, like, like, like, like, like, like, like)
		}
		nonQuarkWhere = strings.Join(conds, " AND ")
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM biz_databank_items WHERE `+nonQuarkWhere, nonQuarkArgs...).Scan(&nonQuarkTotal)
	}

	out := make([]model.UnifiedDatabankItem, 0, pageSize)
	if len(nonQuarkBizList) > 0 && offset < nonQuarkTotal {
		take := pageSize
		if offset+take > nonQuarkTotal {
			take = nonQuarkTotal - offset
		}
		qArgs := append(slices.Clone(nonQuarkArgs), take, offset)
		rows, err := s.db.Query(`
			SELECT id, biz_line, databank_kind, channel, primary_code, title, sub_title, url, online_id, status_tag, extra_note, filename, actor_name, created_at
			FROM biz_databank_items
			WHERE `+nonQuarkWhere+`
			ORDER BY id DESC LIMIT ? OFFSET ?`, qArgs...)
		if err != nil {
			return nil, 0, nil, err
		}
		for rows.Next() {
			var it model.UnifiedDatabankItem
			if err := rows.Scan(
				&it.ID, &it.BizLine, &it.DatabankKind, &it.Channel, &it.PrimaryCode,
				&it.Title, &it.SubTitle, &it.URL, &it.OnlineID, &it.StatusTag, &it.ExtraNote,
				&it.Filename, &it.ActorName, &it.CreatedAt,
			); err == nil {
				it.UID = fmt.Sprintf("biz-%s-%d", it.BizLine, it.ID)
				it.Deletable = true
				normalizeBizDatabankItemFields(&it)
				out = append(out, it)
			}
		}
		rows.Close()
	}

	var quarkTotal int
	var libSummary *QuarkLibrarySummary
	if includeQuark {
		need := pageSize - len(out)
		quarkOffset := offset - nonQuarkTotal
		if quarkOffset < 0 {
			quarkOffset = 0
		}
		if kind == "HISTORY" {
			recs, total, err := s.listQuarkHistorySlice(strings.TrimSpace(f.Channel), strings.TrimSpace(f.Keyword), need, quarkOffset)
			if err != nil {
				return nil, 0, nil, err
			}
			quarkTotal = total
			for _, rec := range recs {
				out = append(out, model.UnifiedDatabankItem{
					UID:          fmt.Sprintf("qk-hist-%d", rec.ID),
					ID:           rec.ID,
					BizLine:      "quark_account",
					DatabankKind: "HISTORY",
					Channel:      rec.Platform,
					PrimaryCode:  rec.AccountID,
					Title:        rec.Nickname,
					SubTitle:     "",
					URL:          rec.Homepage,
					StatusTag:    "历史查重键已锁定",
					Filename:     rec.Filename,
					Deletable:    false,
					CreatedAt:    rec.CreatedAt,
				})
			}
		} else {
			qf := QuarkLibraryFilter{
				Platform:      strings.TrimSpace(f.Channel),
				Linked:        strings.TrimSpace(f.Linked),
				ChannelResult: strings.TrimSpace(f.ChannelResult),
				SubmitStart:   strings.TrimSpace(f.SubmitStart),
				SubmitEnd:     strings.TrimSpace(f.SubmitEnd),
				LinkedStart:   strings.TrimSpace(f.LinkedStart),
				LinkedEnd:     strings.TrimSpace(f.LinkedEnd),
				Keyword:       strings.TrimSpace(f.Keyword),
			}
			if sum, sErr := s.GetQuarkLibrarySummary(qf); sErr == nil {
				libSummary = &sum
			}
			recs, total, err := s.listQuarkLibrarySlice(qf, need, quarkOffset)
			if err != nil {
				return nil, 0, nil, err
			}
			quarkTotal = total
			for _, rec := range recs {
				sub := rec.AuthorName
				if rec.Domain != "" && sub != "" {
					sub = sub + " · " + rec.Domain
				}
				linkNote := "待关联"
				if rec.LinkedAt != "" {
					linkNote = "关联:" + rec.LinkedAt
				}
				if rec.SubmitAuthAt != "" {
					linkNote = "提交:" + rec.SubmitAuthAt + " / " + linkNote
				}
				out = append(out, model.UnifiedDatabankItem{
					UID:             fmt.Sprintf("qk-lib-%d", rec.ID),
					ID:              rec.ID,
					BizLine:         "quark_account",
					DatabankKind:    "WHITELIST",
					Channel:         rec.Platform,
					PrimaryCode:     rec.ExternalID,
					Title:           rec.AccountName,
					SubTitle:        sub,
					URL:             rec.Homepage,
					AuthorName:      rec.AuthorName,
					Domain:          rec.Domain,
					CustomerLevel:   rec.CustomerLevel,
					SubmitAuthAt:    rec.SubmitAuthAt,
					LinkedAt:        rec.LinkedAt,
					AuthDouyin:      rec.AuthDouyin,
					AuthXiaohongshu: rec.AuthXiaohongshu,
					AuthDianping:    rec.AuthDianping,
					AuthCtrip:       rec.AuthCtrip,
					StatusTag:       rec.PlatformAuth,
					ExtraNote:       linkNote,
					Filename:        rec.Filename,
					Deletable:       false,
					CreatedAt:       rec.UpdatedAt,
				})
			}
		}
	}

	return out, nonQuarkTotal + quarkTotal, libSummary, nil
}

// ExportUnifiedDatabankXlsx 按当前筛选条件按业务原生表头导出数据底库工作簿（最多导出 30000 条）
func (s *Store) ExportUnifiedDatabankXlsx(f UnifiedDatabankFilter) ([]byte, error) {
	f.Page = 1
	f.PageSize = 30000
	items, _, _, err := s.ListUnifiedDatabankItems(f)
	if err != nil {
		return nil, err
	}
	xl := excelize.NewFile()
	defer xl.Close()

	biz := strings.TrimSpace(f.BizLine)
	sh := "数据底库"
	var headers []string
	var widths []float64
	switch biz {
	case "meituan_novel":
		sh = "美团小说底库"
		headers = []string{"外部书号", "书名", "作者名", "分类频道", "版权方", "源站链接", "备注", "底库类型", "导入批次文件", "操作人", "入库时间"}
		widths = []float64{20, 26, 16, 14, 18, 38, 24, 16, 24, 14, 18}
	case "jd_graphic":
		sh = "京东图文底库"
		headers = []string{"京东SKU编号", "种草图文标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注", "底库类型", "导入批次文件", "操作人", "入库时间"}
		widths = []float64{20, 30, 26, 16, 38, 22, 24, 16, 24, 14, 18}
	case "jd_video":
		sh = "京东视频底库"
		headers = []string{"京东SKU编号", "短视频标题", "关联商品名称", "投放阵地", "商品链接", "线上内容ID", "备注", "底库类型", "导入批次文件", "操作人", "入库时间"}
		widths = []float64{20, 30, 26, 16, 38, 22, 24, 16, 24, 14, 18}
	default:
		headers = []string{"归属子项目", "底库类型", "平台/频道/阵地", "唯一标识(账号ID/书号/SKU)", "核心名称(昵称/书名/标题)", "关联主体(作者/商品)", "主页/源站链接", "线上内容ID", "状态/版权标签", "备注", "导入批次文件", "入库时间"}
		widths = []float64{16, 16, 16, 24, 28, 24, 38, 20, 18, 24, 24, 18}
	}
	_ = xl.SetSheetName("Sheet1", sh)

	hdrStyle, _ := xl.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E5EEF8"}, Pattern: 1},
	})
	for i, h := range headers {
		colName, _ := excelize.ColumnNumberToName(i + 1)
		_ = xl.SetCellValue(sh, colName+"1", h)
		_ = xl.SetCellStyle(sh, colName+"1", colName+"1", hdrStyle)
		w := 20.0
		if i < len(widths) {
			w = widths[i]
		}
		_ = xl.SetColWidth(sh, colName, colName, w)
	}

	for idx, it := range items {
		r := idx + 2
		kindLabel := "历史查重底库"
		if it.DatabankKind == "WHITELIST" {
			kindLabel = "官方授权/白名单库"
		}
		tsStr := ""
		if it.CreatedAt > 0 {
			tsStr = time.UnixMilli(it.CreatedAt).Format("2006-01-02 15:04")
		}
		var vals []any
		switch biz {
		case "meituan_novel":
			author := it.AuthorName
			if author == "" {
				author = it.SubTitle
			}
			vals = []any{
				it.PrimaryCode, it.Title, author, it.Channel, it.CopyrightHolder,
				it.URL, it.Note, kindLabel, it.Filename, it.ActorName, tsStr,
			}
		case "jd_graphic", "jd_video":
			vals = []any{
				it.PrimaryCode, it.Title, it.SubTitle, it.Channel, it.URL,
				it.OnlineID, it.Note, kindLabel, it.Filename, it.ActorName, tsStr,
			}
		default:
			meta := findAdminBizMeta(it.BizLine)
			vals = []any{
				meta.ProjectLabel, kindLabel, it.Channel, it.PrimaryCode,
				it.Title, it.SubTitle, it.URL, it.OnlineID, it.StatusTag, it.Note, it.Filename, tsStr,
			}
		}
		for cIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, r)
			_ = xl.SetCellValue(sh, cell, v)
		}
	}
	buf, err := xl.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
