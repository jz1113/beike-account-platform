package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

// ==================== 1. 供应商机构、群组与准入设置 ====================

func (s *Store) ListQuarkOrgs() ([]model.QuarkOrg, error) {
	rows, err := s.db.Query(`
		SELECT o.id, o.name, o.kind, o.biz_line, COALESCE(o.project_scopes, ''), o.active, o.created_at, o.ai_budget_micros, (SELECT COALESCE(SUM(CASE WHEN u.ai_quota_micros > 0 THEN u.ai_quota_micros ELSE 0 END), 0) FROM users u WHERE u.org_id = o.id),
		       (SELECT COUNT(*) FROM quark_groups g WHERE g.org_id = o.id),
		       (SELECT COUNT(*) FROM users u WHERE u.org_id = o.id),
		       (SELECT COUNT(*) FROM quark_accounts a WHERE a.org_id = o.id)
		FROM quark_orgs o
		WHERE (`+orgHasProjectSQL("o")+` OR o.kind = 'BEIKE')
		ORDER BY o.id ASC`, "%,"+"quark_account"+",%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkOrg, 0)
	for rows.Next() {
		var o model.QuarkOrg
		var active int
		var allocated int64
		if err := rows.Scan(&o.ID, &o.Name, &o.Kind, &o.BizLine, &o.ProjectScopes, &active, &o.CreatedAt, &o.AiBudgetMicros, &allocated, &o.GroupCount, &o.UserCount, &o.AccountCount); err != nil {
			return nil, err
		}
		o.Active = active == 1
		o.HydrateOrgScopes()
		hydrateOrgBudget(&o, allocated)
		hydrateOrgBudget(&o, allocated)
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) SaveQuarkOrg(o model.QuarkOrg) (int64, error) {
	name := strings.TrimSpace(o.Name)
	if name == "" {
		return 0, errors.New("机构名称不能为空")
	}
	if o.Kind != "BEIKE" && o.Kind != "SUPPLIER" {
		o.Kind = "SUPPLIER"
	}
	now := time.Now().UnixMilli()
	if o.ID > 0 {
		existing, err := s.GetOrgByID(o.ID)
		if err != nil || existing == nil || !existing.HasProject("quark_account") {
			return 0, errors.New("目标机构不存在或未签约夸克引入业务")
		}
		_, err = s.db.Exec(`UPDATE quark_orgs SET name = ?, kind = ?, active = ? WHERE id = ?`, name, o.Kind, boolToInt(o.Active), o.ID)
		return o.ID, err
	}
	return s.db.InsertReturningID(`INSERT INTO quark_orgs (name, kind, biz_line, project_scopes, active, created_at) VALUES (?, ?, 'quark_account', 'quark_account', ?, ?)`, name, o.Kind, boolToInt(o.Active), now)
}

func (s *Store) DeleteQuarkOrg(id int64) error {
	if id == 1 {
		return errors.New("默认自营机构不可删除")
	}
	existing, err := s.GetOrgByID(id)
	if err != nil || existing == nil || !existing.HasProject("quark_account") {
		return errors.New("仅可删除夸克引入业务所属合作机构")
	}
	return s.DeleteGovernanceOrg(id)
}

func (s *Store) ListQuarkGroups(orgID int64) ([]model.QuarkGroup, error) {
	sqlText := `
		SELECT g.id, g.org_id, COALESCE(o.name, ''), g.name, g.created_at
		FROM quark_groups g
		JOIN quark_orgs o ON o.id = g.org_id
		WHERE ` + orgHasProjectSQL("o")
	args := []any{"%,quark_account,%"}
	if orgID > 0 {
		sqlText += ` AND g.org_id = ?`
		args = append(args, orgID)
	}
	sqlText += ` ORDER BY g.org_id ASC, g.id ASC`
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkGroup, 0)
	for rows.Next() {
		var g model.QuarkGroup
		if err := rows.Scan(&g.ID, &g.OrgID, &g.OrgName, &g.Name, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) SaveQuarkGroup(g model.QuarkGroup) (int64, error) {
	name := strings.TrimSpace(g.Name)
	if g.OrgID <= 0 || name == "" {
		return 0, errors.New("请选择所属机构并输入群组名称")
	}
	if g.ID > 0 {
		_, err := s.db.Exec(`UPDATE quark_groups SET org_id = ?, name = ? WHERE id = ?`, g.OrgID, name, g.ID)
		return g.ID, err
	}
	return s.db.InsertReturningID(`INSERT INTO quark_groups (org_id, name, created_at) VALUES (?, ?, ?)`, g.OrgID, name, time.Now().UnixMilli())
}

func (s *Store) DeleteQuarkGroup(id int64) error {
	_, err := s.db.Exec(`DELETE FROM quark_groups WHERE id = ?`, id)
	return err
}

func (s *Store) GetQuarkSettings() (model.QuarkAdmissionSettings, error) {
	var st model.QuarkAdmissionSettings
	err := s.db.QueryRow(`SELECT min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works FROM quark_settings WHERE id = 1`).Scan(
		&st.MinFollowersDouyin, &st.MinFollowersXiaohongshu, &st.MinFollowersBilibili, &st.MinWorks,
	)
	if err == sql.ErrNoRows {
		return model.QuarkAdmissionSettings{MinWorks: 50}, nil
	}
	return st, err
}

func (s *Store) SaveQuarkSettings(st model.QuarkAdmissionSettings) error {
	if st.MinFollowersDouyin < 0 || st.MinFollowersXiaohongshu < 0 || st.MinFollowersBilibili < 0 || st.MinWorks < 0 {
		return errors.New("准入门槛数值不能为负数")
	}
	_, err := s.db.Exec(`
		INSERT INTO quark_settings (id, min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works)
		VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			min_followers_douyin = excluded.min_followers_douyin,
			min_followers_xiaohongshu = excluded.min_followers_xiaohongshu,
			min_followers_bilibili = excluded.min_followers_bilibili,
			min_works = excluded.min_works`,
		st.MinFollowersDouyin, st.MinFollowersXiaohongshu, st.MinFollowersBilibili, st.MinWorks,
	)
	return err
}

// DefaultQuarkRejectReasons 夸克引入终审工作台默认快捷驳回原因列表。
var DefaultQuarkRejectReasons = []string{
	"粉丝数不符合要求",
	"作品数不符合要求",
	"主页链接无法访问",
	"主页信息与提报不符",
	"账号内容不符合要求",
	"账号已注销或异常",
	"账号内容重复",
	"账号资料不完整",
}

// NormalizeQuarkRejectReasons 校验并规范化快捷驳回原因列表，禁止空串、重复项与分号。
func NormalizeQuarkRejectReasons(reasons []string) ([]string, error) {
	if len(reasons) == 0 {
		return nil, errors.New("请至少保留一项快捷驳回原因")
	}
	seen := make(map[string]struct{}, len(reasons))
	cleaned := make([]string, 0, len(reasons))
	for _, raw := range reasons {
		r := strings.TrimSpace(raw)
		if r == "" {
			return nil, errors.New("快捷驳回原因不能为空")
		}
		if strings.ContainsAny(r, ";；") {
			return nil, errors.New("单条快捷驳回原因不能包含分号")
		}
		if utf8.RuneCountInString(r) > 40 {
			return nil, errors.New("单条快捷驳回原因最多支持 40 个字符")
		}
		if _, dup := seen[r]; dup {
			return nil, errors.New("存在重复的快捷驳回原因：" + r)
		}
		seen[r] = struct{}{}
		cleaned = append(cleaned, r)
	}
	if len(cleaned) > 30 {
		return nil, errors.New("快捷驳回原因最多支持 30 项")
	}
	return cleaned, nil
}

// GetQuarkRejectReasons 读取夸克终审快捷驳回原因列表，未配置时返回默认列表。
func (s *Store) GetQuarkRejectReasons() ([]string, error) {
	var raw string
	err := s.db.QueryRow(`SELECT reject_reasons_json FROM quark_settings WHERE id = 1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return slices.Clone(DefaultQuarkRejectReasons), nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return slices.Clone(DefaultQuarkRejectReasons), nil
	}
	var reasons []string
	if err := json.Unmarshal([]byte(raw), &reasons); err != nil || len(reasons) == 0 {
		return slices.Clone(DefaultQuarkRejectReasons), nil
	}
	return reasons, nil
}

// SaveQuarkRejectReasons 保存或重置夸克终审快捷驳回原因列表。
func (s *Store) SaveQuarkRejectReasons(reasons []string, reset bool) ([]string, error) {
	if reset {
		_, err := s.db.Exec(`
			INSERT INTO quark_settings (id, reject_reasons_json)
			VALUES (1, '')
			ON CONFLICT(id) DO UPDATE SET
				reject_reasons_json = excluded.reject_reasons_json`,
		)
		if err != nil {
			return nil, err
		}
		return slices.Clone(DefaultQuarkRejectReasons), nil
	}
	cleaned, err := NormalizeQuarkRejectReasons(reasons)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec(`
		INSERT INTO quark_settings (id, reject_reasons_json)
		VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET
			reject_reasons_json = excluded.reject_reasons_json`,
		string(payload),
	)
	if err != nil {
		return nil, err
	}
	return cleaned, nil
}

// ==================== 2. 6 套可配置 Excel 导入模板引擎 ====================

type templateSpec struct {
	Kind       string
	Title      string
	Filename   string
	Fields     []string
	Required   []string
	TextFields []int
	Widths     []float64
	Highlight  []int
}

var templateCatalog = []templateSpec{
	{
		Kind: "SUPPLIER", Title: "供应商账号提报", Filename: "supplier-template.xlsx",
		Fields:     []string{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"},
		Required:   []string{"账号昵称", "账号id", "主页链接"},
		TextFields: []int{2}, Widths: []float64{19, 24, 28, 48, 16, 16, 20, 20},
	},
	{
		Kind: "HISTORY", Title: "历史账号库", Filename: "history-template.xlsx",
		Fields:     []string{"平台", "账号昵称", "主页链接", "id"},
		Required:   []string{"平台", "主页链接", "id"},
		TextFields: []int{0, 1, 2, 3}, Widths: []float64{22, 22, 65, 30},
	},
	{
		Kind: "DISTRIBUTION", Title: "客户评级表", Filename: "distribution-template.xlsx",
		Fields: []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "小红书号/抖音号", "账号等级",
			"粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"},
		Required:   []string{"主页链接"},
		TextFields: []int{6}, Widths: []float64{10, 12, 14, 22, 36, 16, 20, 12, 14, 14, 16, 14, 22, 14, 32, 30},
		Highlight: []int{3, 4, 6, 7, 10, 11, 14, 15},
	},
	{
		Kind: "QUARK_SUPPLIER", Title: "夸克供应商授权", Filename: "quark-supplier-template.xlsx",
		Fields:     []string{"建联人", "提交授权时间", "夸克昵称", "夸克ID", "领域选择", "平台", "外站昵称", "外站id", "外站主页链接", "账号等级"},
		Required:   []string{"建联人", "夸克昵称", "夸克ID", "外站昵称", "外站id", "外站主页链接"},
		TextFields: []int{3, 7}, Widths: []float64{20, 22, 22, 24, 20, 16, 22, 24, 48, 16},
	},
	{
		Kind: "QUARK_CUSTOMER", Title: "夸克客户授权", Filename: "quark-customer-template.xlsx",
		Fields: []string{"平台", "账号名称", "作者名称", "领域", "主页链接", "操作时间", "关联时间", "作者等级",
			"抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态"},
		Required: []string{"主页链接", "操作时间"},
		Widths:   []float64{16, 24, 24, 20, 48, 22, 22, 16, 21, 21, 21, 21},
	},
	{
		Kind: "HIGH_VALUE", Title: "高价值账号", Filename: "high-value-template.xlsx",
		Fields: []string{"昵称", "链接", "等级"}, Required: []string{"链接"}, Widths: []float64{24, 55, 16},
	},
	{
		Kind: "PUBLIC_POOL", Title: "公共账号池", Filename: "public-pool-template.xlsx",
		Fields: []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "平台Id", "账号等级",
			"粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"},
		Required:   []string{"平台"},
		TextFields: []int{6}, Widths: []float64{10, 12, 14, 22, 36, 16, 20, 12, 14, 14, 16, 14, 22, 14, 32, 30},
		Highlight: []int{3, 4, 6, 7, 10, 11, 14, 15},
	},
}

func lookupTemplateSpec(kind string) (templateSpec, error) {
	for _, sp := range templateCatalog {
		if sp.Kind == kind {
			return sp, nil
		}
	}
	return templateSpec{}, errors.New("不支持的模板类型")
}

func defaultTemplateColumns(sp templateSpec) []model.ImportTemplateColumn {
	cols := make([]model.ImportTemplateColumn, len(sp.Fields))
	for i, f := range sp.Fields {
		cols[i] = model.ImportTemplateColumn{Field: f, Header: f}
	}
	return cols
}

func quarkTemplateCategory(kind string) string {
	switch kind {
	case "HISTORY", "QUARK_CUSTOMER", "HIGH_VALUE":
		return "DATABANK"
	case "DISTRIBUTION":
		return "CALIBRATION"
	default:
		return "SUBMISSION"
	}
}

func (s *Store) ListImportTemplates() ([]model.ImportTemplateInfo, error) {
	return s.ListBizImportTemplates("quark_account")
}

func (s *Store) BuildTemplateWorkbookBytes(kind string) ([]byte, string, error) {
	sp, err := lookupTemplateSpec(kind)
	if err != nil {
		return nil, "", err
	}
	cols := defaultTemplateColumns(sp)
	var colsJSON string
	var customWB []byte
	if qErr := s.db.QueryRow(`SELECT columns_json, workbook FROM quark_import_templates WHERE kind = ? ORDER BY version DESC LIMIT 1`, sp.Kind).Scan(&colsJSON, &customWB); qErr == nil {
		if len(customWB) > 0 {
			return customWB, sp.Filename, nil
		}
		var parsed []model.ImportTemplateColumn
		if json.Unmarshal([]byte(colsJSON), &parsed) == nil && len(parsed) > 0 {
			cols = parsed
		}
	}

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
		return nil, "", err
	}
	return buf.Bytes(), sp.Filename, nil
}

func validateTemplateColumns(sp templateSpec, cols []model.ImportTemplateColumn) error {
	if len(cols) == 0 || len(cols) > 100 {
		return errors.New("模板须包含 1-100 列")
	}
	seenHeaders := map[string]bool{}
	seenFields := map[string]bool{}
	for _, c := range cols {
		h := c.Header
		if h == "" || h != strings.TrimSpace(h) || utf8.RuneCountInString(h) > 80 || strings.ContainsFunc(h, unicode.IsControl) {
			return errors.New("表头须为 1-80 字，且不能包含首尾空格或控制字符")
		}
		lh := strings.ToLower(h)
		if seenHeaders[lh] {
			return errors.New("列名不能重复：" + h)
		}
		seenHeaders[lh] = true
		if c.Field == "" {
			cleanH := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(h), "*"))
			for _, sf := range sp.Fields {
				if strings.EqualFold(sf, cleanH) {
					return fmt.Errorf("「%s」为系统字段名，如需采集请绑定对应系统字段；如需作为忽略列请改用其他列名", cleanH)
				}
			}
		} else {
			if seenFields[c.Field] || !slices.Contains(sp.Fields, c.Field) {
				return errors.New("系统字段无效或重复绑定：" + c.Field)
			}
			seenFields[c.Field] = true
		}
	}
	var missing []string
	for _, req := range sp.Required {
		if !seenFields[req] {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return errors.New("缺少必填系统字段：" + strings.Join(missing, "、"))
	}
	return nil
}

func normalizeTemplateHeader(h string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(h), "*")))
}

func templateHeaderSignature(cols []model.ImportTemplateColumn) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = normalizeTemplateHeader(c.Header)
	}
	return strings.Join(parts, "\x00")
}

func templateMappingEqual(a, b []model.ImportTemplateColumn) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Field != b[i].Field {
			return false
		}
	}
	return true
}

func (s *Store) PublishImportTemplate(kind string, cols []model.ImportTemplateColumn, customWorkbook []byte) (int, error) {
	sp, err := lookupTemplateSpec(kind)
	if err != nil {
		return 0, err
	}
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

	// 检查历史版本表头冲突：相同列名序列不能在不同版本绑定不同系统字段
	sig := templateHeaderSignature(cols)
	histRows, qErr := s.db.Query(`SELECT columns_json FROM quark_import_templates WHERE kind = ?`, sp.Kind)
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
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM quark_import_templates WHERE kind = ?`, sp.Kind).Scan(&maxVer)
	nextVer := maxVer + 1
	b, _ := json.Marshal(cols)
	_, err = s.db.Exec(`INSERT INTO quark_import_templates (kind, version, columns_json, workbook, updated_at) VALUES (?, ?, ?, ?, ?)`,
		sp.Kind, nextVer, string(b), customWorkbook, time.Now().UnixMilli(),
	)
	return nextVer, err
}

func (s *Store) ResetImportTemplate(kind string) (int, error) {
	sp, err := lookupTemplateSpec(kind)
	if err != nil {
		return 0, err
	}
	return s.PublishImportTemplate(sp.Kind, defaultTemplateColumns(sp), nil)
}

// MapRowByTemplate 将任意已发布版本（或默认表头）的数据行映射到规范字段顺序
func (s *Store) MapRowByTemplate(kind string, rawHeaders []string) ([]int, bool) {
	match, err := s.LoadTemplateMatcher(kind)
	if err != nil {
		return nil, false
	}
	return match(rawHeaders)
}

// LoadTemplateMatcher 为同一工作簿的所有工作表固定模板版本，仅查询一次。
func (s *Store) LoadTemplateMatcher(kind string) (func([]string) ([]int, bool), error) {
	sp, err := lookupTemplateSpec(kind)
	if err != nil {
		return nil, err
	}
	versions := [][]model.ImportTemplateColumn{defaultTemplateColumns(sp)}
	if kind == "DISTRIBUTION" {
		// 兼容夸克客户后台导出的 16 列回执表（第 7 列名为「平台Id」而非「小红书号/抖音号」）。
		compat := defaultTemplateColumns(sp)
		for i := range compat {
			if compat[i].Field == "小红书号/抖音号" {
				compat[i].Header = "平台Id"
			}
		}
		versions = append(versions, compat)
	} else if kind == "PUBLIC_POOL" {
		// 兼容历史上使用「小红书号/抖音号」作为第 7 列表头的 16 列公共账号池数据。
		compat := defaultTemplateColumns(sp)
		for i := range compat {
			if compat[i].Field == "平台Id" {
				compat[i].Header = "小红书号/抖音号"
			}
		}
		versions = append(versions, compat)
	} else if kind == "HIGH_VALUE" {
		// 兼容历史 2 列「昵称 / 链接」高价值导入模板
		versions = append(versions, []model.ImportTemplateColumn{
			{Field: "昵称", Header: "昵称"},
			{Field: "链接", Header: "链接"},
		})
	}
	rows, err := s.db.Query(`SELECT columns_json FROM quark_import_templates WHERE kind = ? ORDER BY version DESC`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var cols []model.ImportTemplateColumn
		if err := json.Unmarshal([]byte(raw), &cols); err != nil {
			return nil, err
		}
		if len(cols) > 0 {
			versions = append(versions, cols)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return func(headers []string) ([]int, bool) {
		names := make([]string, len(headers))
		for i, h := range headers {
			names[i] = normalizeTemplateHeader(h)
		}
		for len(names) > 0 && names[len(names)-1] == "" {
			names = names[:len(names)-1]
		}
		if kind == "DISTRIBUTION" && len(names) == len(sp.Fields)+1 && names[len(sp.Fields)] == "分发时间" {
			names = names[:len(sp.Fields)]
		}
		byName := make(map[string]int, len(names))
		for i, name := range names {
			byName[name] = i
		}
		var reordered []int
		ambiguous := false
		for _, cols := range versions {
			if len(cols) != len(names) {
				continue
			}
			pos := make([]int, len(sp.Fields))
			for i := range pos {
				pos[i] = -1
			}
			complete, exact := true, true
			for i, c := range cols {
				idx, ok := byName[normalizeTemplateHeader(c.Header)]
				if !ok {
					complete = false
					break
				}
				exact = exact && idx == i
				if f := slices.Index(sp.Fields, c.Field); f >= 0 {
					pos[f] = idx
				}
			}
			if !complete {
				continue
			}
			if exact {
				return pos, true
			}
			// 评级回执可按机构调整列序，只有所有匹配版本的字段映射一致才接受。
			if reordered == nil {
				reordered = pos
			} else if !slices.Equal(reordered, pos) {
				ambiguous = true
			}
		}
		if (kind == "DISTRIBUTION" || kind == "HIGH_VALUE" || kind == "PUBLIC_POOL") && reordered != nil && !ambiguous {
			return reordered, true
		}
		return nil, false
	}, nil
}

func mapRowCells(raw []string, pos []int) []string {
	out := make([]string, len(pos))
	for i, p := range pos {
		if p >= 0 && p < len(raw) {
			out[i] = strings.TrimSpace(raw[p])
		}
	}
	return out
}

// ==================== 3. 供应商提报 / 历史查重库导入与双键查重引擎 ====================

func isBlankRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func (s *Store) ImportAccountsWorkbook(
	orgID, groupID, actorID int64,
	actorName, kind, filename, fileHash string,
	sheetRows [][]string,
	flags map[int]quarknorm.RowFlags,
) (*model.QuarkImportBatch, error) {
	if kind != "SUPPLIER" && kind != "HISTORY" {
		return nil, errors.New("不支持的导入类型")
	}
	if kind == "SUPPLIER" {
		if orgID <= 1 {
			return nil, errors.New("请选择一个有效的合作供应商机构后再提报")
		}
		orgObj, oErr := s.GetOrgByID(orgID)
		if oErr != nil || orgObj == nil || orgObj.Kind != "SUPPLIER" {
			return nil, errors.New("目标合作供应商机构不存在")
		}
		if !orgObj.Active {
			return nil, errors.New("所属合作机构已停用，暂停提报")
		}
		if groupID > 0 {
			if ok, gErr := s.ValidateGroupForOrg(groupID, orgID); gErr != nil || !ok {
				groupID = 0
			}
		}
	} else if orgID <= 0 {
		orgID = 1
	}

	// 同机构同类型原文件 SHA-256 幂等防重传；但若旧批次失败或 0 条入库（例如查重键刚被释放），清理旧空批次后允许重传
	var replaceOldBatchID int64
	if fileHash != "" {
		var existingID int64
		var state string
		var accCnt, rejCnt, dupCnt int
		if err := s.db.QueryRow(`SELECT id, state, accepted, rejected, duplicates FROM quark_imports WHERE org_id = ? AND kind = ? AND file_hash = ?`, orgID, kind, fileHash).Scan(&existingID, &state, &accCnt, &rejCnt, &dupCnt); err == nil && existingID > 0 {
			if state == "FAILED" || (accCnt == 0 && (dupCnt > 0 || rejCnt > 0)) {
				var linkedAccounts int
				_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_accounts WHERE batch_id = ?`, existingID).Scan(&linkedAccounts)
				if linkedAccounts == 0 {
					replaceOldBatchID = existingID
				} else {
					return s.GetQuarkImportBatch(existingID)
				}
			} else {
				return s.GetQuarkImportBatch(existingID)
			}
		}
	}

	if len(sheetRows) < 2 {
		return nil, errors.New("工作簿为空或缺少数据行")
	}
	pos, matched := s.MapRowByTemplate(kind, sheetRows[0])
	if !matched {
		return nil, errors.New("表头与已发布的导入模板不匹配，请下载最新模板或前往「导入模板配置」核对列名")
	}

	rules, _ := s.GetQuarkSettings()
	now := time.Now().UnixMilli()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if replaceOldBatchID > 0 {
		_, _ = tx.Exec(`DELETE FROM quark_source_rows WHERE batch_id = ?`, replaceOldBatchID)
		_, _ = tx.Exec(`DELETE FROM quark_imports WHERE id = ?`, replaceOldBatchID)
	}

	batchID, err := tx.InsertReturningID(`
		INSERT INTO quark_imports (org_id, group_id, actor_id, actor_name, kind, filename, file_hash, state, min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'COMPLETED', ?, ?, ?, ?, ?)`,
		orgID, groupID, actorID, actorName, kind, filename, fileHash, rules.MinFollowersDouyin, rules.MinFollowersXiaohongshu, rules.MinFollowersBilibili, rules.MinWorks, now,
	)
	if err != nil {
		return nil, err
	}

	var total, accepted, rejected, duplicates, keysAdded int
	batchSeenID := map[string]int{}
	batchSeenURL := map[string]int{}

	for rIdx := 1; rIdx < len(sheetRows); rIdx++ {
		rawRow := sheetRows[rIdx]
		if isBlankRow(rawRow) {
			continue
		}
		rowNo := rIdx + 1
		total++
		mapped := mapRowCells(rawRow, pos)
		rawJSON, _ := json.Marshal(rawRow)
		rf := flags[rowNo]

		var plat, nick, accID, home, urlKey, worksStr, category, reporter, reason string
		var fol *int64

		if rf.Formula {
			reason = "单元格禁止使用 Excel 公式，请粘贴纯文本值"
		}
		if reason == "" {
			for _, cellVal := range rawRow {
				if len(cellVal) > 8000 {
					reason = "存在单元格内容超过 8000 字节上限"
					break
				}
			}
		}

		if kind == "SUPPLIER" {
			// 字段顺序：0提报日期, 1账号昵称, 2账号id, 3主页链接, 4粉丝量, 5作品数, 6类目, 7提报人
			nick = mapped[1]
			accID = mapped[2]
			home = mapped[3]
			worksStr = mapped[5]
			category = mapped[6]
			reporter = mapped[7]

			if reason == "" {
				if nick == "" || accID == "" || home == "" {
					reason = "账号昵称、账号id、主页链接均为必填项"
				} else if quarknorm.ContainsEmoji(nick) {
					reason = "账号昵称禁止包含 Emoji 表情符号"
				} else if rf.NumericID && quarknorm.NumericIDHasPrecisionRisk(accID) {
					reason = "数字格式 ID 超过 Excel 15 位精度或含科学计数法，请将单元格设为文本格式"
				} else if !quarknorm.IsValidAccountID(accID) {
					reason = "账号 ID 格式无效（禁止含空格或超过 128 字符）"
				} else {
					p, can, _, uErr := quarknorm.NormalizeHomepage(home, true)
					if uErr != nil {
						reason = uErr.Error()
					} else {
						plat, home, urlKey = p, can, can
					}
				}
			}
			if reason == "" {
				parsedFol, fErr := quarknorm.ParseFollowers(mapped[4])
				if fErr != nil {
					reason = fErr.Error()
				} else {
					fol = parsedFol
					minF := int64(0)
					if plat == "抖音" {
						minF = rules.MinFollowersDouyin
					} else if plat == "小红书" {
						minF = rules.MinFollowersXiaohongshu
					} else if plat == "B站" {
						minF = rules.MinFollowersBilibili
					}
					if minF > 0 && (fol == nil || *fol < minF) {
						reason = fmt.Sprintf("%s粉丝量未达到准入门槛（最低 %d）", plat, minF)
					}
				}
			}
			if reason == "" {
				if worksStr == "" {
					if rules.MinWorks > 0 {
						reason = fmt.Sprintf("作品数未达到准入门槛（最低 %d）", rules.MinWorks)
					}
				} else if !quarknorm.IsNonNegativeInt(worksStr) {
					reason = "作品数须为非负整数"
				} else if rules.MinWorks > 0 {
					wNum, _ := strconv.ParseInt(worksStr, 10, 64)
					if wNum < rules.MinWorks {
						reason = fmt.Sprintf("作品数未达到准入门槛（最低 %d）", rules.MinWorks)
					}
				}
			}
		} else {
			// HISTORY 字段顺序：0平台, 1账号昵称, 2主页链接, 3id
			plat = quarknorm.NormalizePlatform(mapped[0])
			nick = mapped[1]
			home = mapped[2]
			accID = mapped[3]
			if reason == "" {
				if !quarknorm.IsSupportedPlatform(plat) {
					reason = "平台须为抖音、小红书或B站"
				} else if home == "" && accID == "" {
					reason = "历史记录须至少提供主页链接或账号 id"
				}
			}
			if reason == "" && home != "" {
				p, can, _, uErr := quarknorm.NormalizeHomepage(home, true)
				if uErr != nil {
					reason = uErr.Error()
				} else if p != plat {
					reason = "平台列与主页链接域名不一致"
				} else {
					home, urlKey = can, can
				}
			}
			if reason == "" && accID != "" {
				if rf.NumericID && quarknorm.NumericIDHasPrecisionRisk(accID) {
					reason = "数字格式 ID 超过 Excel 15 位精度或含科学计数法"
				} else if !quarknorm.IsValidAccountID(accID) {
					reason = "账号 ID 格式无效"
				}
			}
		}

		outcome := "ACCEPTED"
		if reason != "" {
			outcome = "REJECTED"
			rejected++
		} else {
			// 文件内重复与全局查重库双键查重
			idKey := plat + "|" + strings.ToLower(accID)
			uKey := plat + "|" + urlKey
			if accID != "" {
				if prev, ok := batchSeenID[idKey]; ok {
					outcome = "DUPLICATE"
					reason = fmt.Sprintf("与本文件第 %d 行账号 ID 重复", prev)
				}
			}
			if outcome == "ACCEPTED" && urlKey != "" {
				if prev, ok := batchSeenURL[uKey]; ok {
					outcome = "DUPLICATE"
					reason = fmt.Sprintf("与本文件第 %d 行主页链接重复", prev)
				}
			}
			if outcome == "ACCEPTED" {
				var hit int
				if accID != "" {
					_ = tx.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = ? AND kind = 'ID' AND key_val = ?`, plat, strings.ToLower(accID)).Scan(&hit)
				}
				if hit == 0 && urlKey != "" {
					_ = tx.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = ? AND kind = 'URL' AND key_val = ?`, plat, urlKey).Scan(&hit)
				}
				if hit > 0 {
					outcome = "DUPLICATE"
					reason = "命中全局查重库（其他机构已提报或历史库已存在）"
				}
			}
			if outcome == "DUPLICATE" {
				duplicates++
			} else {
				if accID != "" {
					batchSeenID[idKey] = rowNo
				}
				if urlKey != "" {
					batchSeenURL[uKey] = rowNo
				}
				accepted++
			}
		}

		srcID, sErr := tx.InsertReturningID(`
			INSERT INTO quark_source_rows (batch_id, org_id, row_no, raw_json, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, outcome, reason)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			batchID, orgID, rowNo, string(rawJSON), plat, nick, accID, home, urlKey, fol, worksStr, category, reporter, outcome, reason,
		)
		if sErr != nil {
			return nil, sErr
		}

		if outcome == "ACCEPTED" {
			confirmed := 0
			if kind == "HISTORY" {
				confirmed = 1
			}
			// 原子抢占查重键：高并发多人同时写入时通过唯一约束确保至多一人成功落库，其余转为 DUPLICATE
			claimed := true
			addedHere := 0
			if accID != "" {
				kRes, kErr := tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, confirmed) VALUES (?, 'ID', ?, ?, ?) ON CONFLICT (platform, kind, key_val) DO NOTHING`, plat, strings.ToLower(accID), srcID, confirmed)
				if kErr != nil {
					return nil, kErr
				}
				if aff, _ := kRes.RowsAffected(); aff > 0 {
					addedHere++
				} else {
					claimed = false
				}
			}
			if claimed && urlKey != "" {
				kRes, kErr := tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, confirmed) VALUES (?, 'URL', ?, ?, ?) ON CONFLICT (platform, kind, key_val) DO NOTHING`, plat, urlKey, srcID, confirmed)
				if kErr != nil {
					return nil, kErr
				}
				if aff, _ := kRes.RowsAffected(); aff > 0 {
					addedHere++
				} else {
					claimed = false
				}
			}
			if !claimed {
				if addedHere > 0 {
					_, _ = tx.Exec(`DELETE FROM quark_dedup_keys WHERE source_row_id = ?`, srcID)
				}
				dupReason := "命中全局查重库（并发或历史提报已占用）"
				_, _ = tx.Exec(`UPDATE quark_source_rows SET outcome = 'DUPLICATE', reason = ? WHERE id = ?`, dupReason, srcID)
				accepted--
				duplicates++
			} else {
				keysAdded += addedHere
				if kind == "SUPPLIER" {
					if _, aErr := tx.Exec(`
						INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, status, review_state, imported_at, created_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'READY', 'PENDING', ?, ?)`,
						orgID, groupID, actorID, batchID, srcID, plat, nick, accID, home, urlKey, fol, worksStr, category, reporter, now, now,
					); aErr != nil {
						return nil, aErr
					}
				}
			}
		}
	}

	if _, err := tx.Exec(`UPDATE quark_imports SET total = ?, accepted = ?, rejected = ?, duplicates = ?, keys_added = ? WHERE id = ?`,
		total, accepted, rejected, duplicates, keysAdded, batchID,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetQuarkImportBatch(batchID)
}

func (s *Store) SubmitSingleQuarkAccount(orgID, groupID, actorID int64, actorName string, row []string) (*model.QuarkImportBatch, error) {
	headers := []string{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"}
	hash := fmt.Sprintf("single-%d-%d-%s", actorID, time.Now().UnixNano(), row[3])
	return s.ImportAccountsWorkbook(orgID, groupID, actorID, actorName, "SUPPLIER", "单条在线提报", hash, [][]string{headers, row}, nil)
}

func (s *Store) GetQuarkImportBatch(id int64) (*model.QuarkImportBatch, error) {
	var b model.QuarkImportBatch
	err := s.db.QueryRow(`
		SELECT i.id, i.org_id, COALESCE(o.name, ''), i.group_id, COALESCE(g.name, ''), i.actor_id, i.actor_name,
		       i.kind, i.filename, i.file_hash, i.state, i.total, i.accepted, i.rejected, i.duplicates, i.keys_added,
		       i.min_followers_douyin, i.min_followers_xiaohongshu, i.min_followers_bilibili, i.min_works, i.error, i.created_at
		FROM quark_imports i
		LEFT JOIN quark_orgs o ON o.id = i.org_id
		LEFT JOIN quark_groups g ON g.id = i.group_id
		WHERE i.id = ?`, id).Scan(
		&b.ID, &b.OrgID, &b.OrgName, &b.GroupID, &b.GroupName, &b.ActorID, &b.ActorName,
		&b.Kind, &b.Filename, &b.FileHash, &b.State, &b.Total, &b.Accepted, &b.Rejected, &b.Duplicates, &b.KeysAdded,
		&b.MinFollowersDouyin, &b.MinFollowersXiaohongshu, &b.MinFollowersBilibili, &b.MinWorks, &b.Error, &b.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) ListQuarkImports(orgID int64, kind string) ([]model.QuarkImportBatch, error) {
	conds := []string{"1=1"}
	args := []any{}
	if orgID != 0 {
		conds = append(conds, "i.org_id = ?")
		args = append(args, orgID)
	}
	if kind != "" {
		conds = append(conds, "i.kind = ?")
		args = append(args, kind)
	}
	rows, err := s.db.Query(`
		SELECT i.id, i.org_id, COALESCE(o.name, ''), i.group_id, COALESCE(g.name, ''), i.actor_id, i.actor_name,
		       i.kind, i.filename, i.file_hash, i.state, i.total, i.accepted, i.rejected, i.duplicates, i.keys_added,
		       i.min_followers_douyin, i.min_followers_xiaohongshu, i.min_followers_bilibili, i.min_works, i.error, i.created_at
		FROM quark_imports i
		LEFT JOIN quark_orgs o ON o.id = i.org_id
		LEFT JOIN quark_groups g ON g.id = i.group_id
		WHERE `+strings.Join(conds, " AND ")+` ORDER BY i.id DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkImportBatch, 0)
	for rows.Next() {
		var b model.QuarkImportBatch
		if err := rows.Scan(
			&b.ID, &b.OrgID, &b.OrgName, &b.GroupID, &b.GroupName, &b.ActorID, &b.ActorName,
			&b.Kind, &b.Filename, &b.FileHash, &b.State, &b.Total, &b.Accepted, &b.Rejected, &b.Duplicates, &b.KeysAdded,
			&b.MinFollowersDouyin, &b.MinFollowersXiaohongshu, &b.MinFollowersBilibili, &b.MinWorks, &b.Error, &b.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *Store) ListQuarkImportRows(batchID int64, outcome string) ([]model.QuarkSourceRow, error) {
	rows, _, err := s.ListQuarkImportRowsPaged(batchID, outcome, 0, 0)
	return rows, err
}

func (s *Store) ListQuarkImportRowsPaged(batchID int64, outcome string, page, pageSize int) ([]model.QuarkSourceRow, int, error) {
	conds := []string{"s.batch_id = ?"}
	args := []any{batchID}
	if outcome != "" {
		conds = append(conds, "s.outcome = ?")
		args = append(args, outcome)
	}
	where := strings.Join(conds, " AND ")
	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_source_rows s WHERE `+where, args...).Scan(&total)

	querySQL := `
		SELECT s.id, s.batch_id, s.org_id, COALESCE(o.name, ''), s.row_no, s.raw_json, s.platform, s.nickname,
		       s.account_id, s.homepage, s.url_key, s.followers, s.works, s.category, s.reporter, s.outcome, s.reason
		FROM quark_source_rows s
		LEFT JOIN quark_orgs o ON o.id = s.org_id
		WHERE ` + where + ` ORDER BY s.row_no ASC`
	qArgs := slices.Clone(args)
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		if pageSize > 5000 {
			pageSize = 5000
		}
		querySQL += ` LIMIT ? OFFSET ?`
		qArgs = append(qArgs, pageSize, (page-1)*pageSize)
	}
	rows, err := s.db.Query(querySQL, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.QuarkSourceRow, 0)
	for rows.Next() {
		var r model.QuarkSourceRow
		var rawJSON string
		var fol sql.NullInt64
		if err := rows.Scan(
			&r.ID, &r.BatchID, &r.OrgID, &r.OrgName, &r.RowNo, &rawJSON, &r.Platform, &r.Nickname,
			&r.AccountID, &r.Homepage, &r.URLKey, &fol, &r.Works, &r.Category, &r.Reporter, &r.Outcome, &r.Reason,
		); err != nil {
			return nil, 0, err
		}
		if fol.Valid {
			v := fol.Int64
			r.Followers = &v
		}
		_ = json.Unmarshal([]byte(rawJSON), &r.Raw)
		out = append(out, r)
	}
	return out, total, nil
}

// ListGlobalRejectedRows 导出全局无法入库（REJECTED/DUPLICATE）及入库后驳回的账号明细
func (s *Store) ListGlobalRejectedRows(kind string) ([]model.QuarkSourceRow, error) {
	conds := []string{"s.outcome <> 'ACCEPTED'"}
	args := []any{}
	if kind != "" {
		conds = append(conds, "i.kind = ?")
		args = append(args, strings.ToUpper(strings.TrimSpace(kind)))
	}
	rows, err := s.db.Query(`
		SELECT s.id, s.batch_id, s.org_id, COALESCE(o.name, ''), s.row_no, s.platform, s.nickname,
		       s.account_id, s.homepage, s.outcome, s.reason
		FROM quark_source_rows s
		JOIN quark_imports i ON i.id = s.batch_id
		LEFT JOIN quark_orgs o ON o.id = s.org_id
		WHERE `+strings.Join(conds, " AND ")+`
		ORDER BY s.batch_id DESC, s.row_no ASC
		LIMIT 100000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkSourceRow, 0)
	for rows.Next() {
		var r model.QuarkSourceRow
		if err := rows.Scan(&r.ID, &r.BatchID, &r.OrgID, &r.OrgName, &r.RowNo, &r.Platform, &r.Nickname, &r.AccountID, &r.Homepage, &r.Outcome, &r.Reason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if kind == "" || strings.EqualFold(kind, "SUPPLIER") {
		aRows, aErr := s.db.Query(`
			SELECT s.batch_id, COALESCE(o.name, ''), s.row_no, a.platform, a.nickname, a.account_id, a.homepage, a.reason
			FROM quark_accounts a
			JOIN quark_source_rows s ON s.id = a.source_row_id
			LEFT JOIN quark_orgs o ON o.id = a.org_id
			WHERE s.outcome = 'ACCEPTED' AND a.status = 'REJECTED'
			ORDER BY s.batch_id DESC, s.row_no ASC
			LIMIT 50000`)
		if aErr == nil {
			for aRows.Next() {
				var r model.QuarkSourceRow
				if aRows.Scan(&r.BatchID, &r.OrgName, &r.RowNo, &r.Platform, &r.Nickname, &r.AccountID, &r.Homepage, &r.Reason) == nil {
					r.Outcome = "REJECTED_AFTER_IMPORT"
					out = append(out, r)
				}
			}
			aRows.Close()
		}
	}
	return out, nil
}

// QuarkDedupQuery 表示单行只读批量查重的归一化查询键
type QuarkDedupQuery struct {
	Platform    string
	AccountID   string
	URLPlatform string
	URLKey      string
}

// QuarkDedupResult 表示单行只读批量查重的命中结论
type QuarkDedupResult struct {
	Hit      bool
	Detail   string
	OrgName  string
	Reporter string
}

const (
	QuarkDedupScopeSubmission      = "submission"
	QuarkDedupScopeHistory         = "history"
	QuarkDedupScopeAuthorization   = "authorization"
	QuarkDedupScopeCustomerAuthLib = "customer_authorization"
)

// QuarkDedupAllScopes 保持固定顺序，便于稳定的上报与界面回显。
var QuarkDedupAllScopes = []string{
	QuarkDedupScopeSubmission,
	QuarkDedupScopeHistory,
	QuarkDedupScopeAuthorization,
	QuarkDedupScopeCustomerAuthLib,
}

// ParseQuarkDedupScopes 解析前端选择的比对库范围；缺省或 all 表示全库。
func ParseQuarkDedupScopes(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return append([]string{}, QuarkDedupAllScopes...), nil
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == ' '
	})
	selected := map[string]bool{}
	for _, p := range parts {
		v := strings.ToLower(strings.TrimSpace(p))
		if v == "" {
			continue
		}
		if v == "all" {
			return append([]string{}, QuarkDedupAllScopes...), nil
		}
		switch v {
		case QuarkDedupScopeSubmission, QuarkDedupScopeHistory, QuarkDedupScopeAuthorization, QuarkDedupScopeCustomerAuthLib:
			selected[v] = true
		default:
			return nil, errors.New("不支持的比对库范围：" + p)
		}
	}
	if len(selected) == 0 {
		return nil, errors.New("请至少选择一个比对库")
	}
	out := make([]string, 0, len(selected))
	for _, s := range QuarkDedupAllScopes {
		if selected[s] {
			out = append(out, s)
		}
	}
	return out, nil
}

func dedupKindHitLabel(kind, target string) string {
	if kind == "HISTORY" {
		return target + "命中历史查重库"
	}
	return target + "命中在途/已交付提报库"
}

func isConcreteQuarkSupplier(orgName, orgKind string, orgID int64) bool {
	name := strings.TrimSpace(orgName)
	if name == "" || name == "贝壳" || name == "官方客户授权库" || name == "官方未认领" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(orgKind), "SUPPLIER") || orgID > 1 || name != ""
}

func resolveQuarkAuthOrg(orgID int64, orgName, orgKind, supplierName, authSource string) (string, bool) {
	oName := strings.TrimSpace(orgName)
	sName := strings.TrimSpace(supplierName)
	if isConcreteQuarkSupplier(oName, orgKind, orgID) {
		return oName, true
	}
	if isConcreteQuarkSupplier(sName, "", orgID) {
		return sName, true
	}
	if sName == "官方未认领" || strings.EqualFold(strings.TrimSpace(authSource), "CUSTOMER") {
		return "官方客户授权库", false
	}
	if oName != "" {
		return oName, false
	}
	return "", false
}

func extractBilibiliDedupID(urlPlat, urlKey string) string {
	if urlPlat != "B站" {
		return ""
	}
	const prefix = "https://space.bilibili.com/"
	if !strings.HasPrefix(urlKey, prefix) {
		return ""
	}
	uid := strings.TrimSpace(strings.TrimPrefix(urlKey, prefix))
	if quarknorm.IsNonNegativeInt(uid) {
		return uid
	}
	return ""
}

// LookupDedupHit 只读查询单条平台+ID或主页链接是否命中查重库/夸克授权库/官方客户授权库及来源机构
func (s *Store) LookupDedupHit(platform, accountID, urlKey string) (hit bool, detail, orgName string) {
	res := s.LookupDedupHitsBatch([]QuarkDedupQuery{{
		Platform:    platform,
		AccountID:   accountID,
		URLPlatform: platform,
		URLKey:      urlKey,
	}})
	if len(res) == 0 {
		return false, "未重复", ""
	}
	return res[0].Hit, res[0].Detail, res[0].OrgName
}

// LookupDedupHitsBatch 批量只读查询多条账号在全库（quark_dedup_keys + quark_accounts + quark_authorizations + quark_auth_library）中的查重命中状态与供应商归属
func (s *Store) LookupDedupHitsBatch(queries []QuarkDedupQuery) []QuarkDedupResult {
	return s.LookupDedupHitsBatchScoped(queries, nil)
}

// LookupDedupHitsBatchScoped 按选定数据源范围执行批量只读查重；scopes 为空表示全库。
func (s *Store) LookupDedupHitsBatchScoped(queries []QuarkDedupQuery, scopes []string) []QuarkDedupResult {
	results := make([]QuarkDedupResult, len(queries))
	for i := range results {
		results[i] = QuarkDedupResult{Detail: "未重复"}
	}
	if len(queries) == 0 {
		return results
	}
	wantSubmission, wantHistory, wantAuth, wantCustomer := true, true, true, true
	if len(scopes) > 0 {
		wantSubmission, wantHistory, wantAuth, wantCustomer = false, false, false, false
		for _, sc := range scopes {
			switch sc {
			case QuarkDedupScopeSubmission:
				wantSubmission = true
			case QuarkDedupScopeHistory:
				wantHistory = true
			case QuarkDedupScopeAuthorization:
				wantAuth = true
			case QuarkDedupScopeCustomerAuthLib:
				wantCustomer = true
			}
		}
	}
	kindCond := ""
	if !wantSubmission && !wantHistory {
		kindCond = " AND 1=0"
	} else if wantSubmission && !wantHistory {
		kindCond = " AND i.kind <> 'HISTORY'"
	} else if !wantSubmission && wantHistory {
		kindCond = " AND i.kind = 'HISTORY'"
	}
	authCond := ""
	if !wantAuth {
		authCond = " AND 1=0"
	}

	type dedupHitInfo struct {
		hit              bool
		detail           string
		orgName          string
		reporter         string
		concreteSupplier bool
	}

	mergeHit := func(dst *dedupHitInfo, cand dedupHitInfo, upgradeDetail bool) {
		if !cand.hit {
			return
		}
		if !dst.hit {
			*dst = cand
			return
		}
		if !dst.concreteSupplier && cand.concreteSupplier {
			dst.orgName = cand.orgName
			dst.concreteSupplier = true
			if cand.reporter != "" {
				dst.reporter = cand.reporter
			}
			if upgradeDetail && cand.detail != "" {
				dst.detail = cand.detail
			}
			return
		}
		if dst.orgName == "" && cand.orgName != "" {
			dst.orgName = cand.orgName
		}
		if dst.reporter == "" && cand.reporter != "" {
			dst.reporter = cand.reporter
		}
	}
	buildAuthDedupHit := func(target string, orgID int64, orgName, orgKind, supName, authSource, reporter string) dedupHitInfo {
		resolvedOrg, concrete := resolveQuarkAuthOrg(orgID, orgName, orgKind, supName, authSource)
		detail := target + "命中夸克授权库"
		if !concrete && resolvedOrg == "官方客户授权库" {
			detail = target + "命中官方客户授权库"
		}
		return dedupHitInfo{
			hit:              true,
			detail:           detail,
			orgName:          resolvedOrg,
			reporter:         strings.TrimSpace(reporter),
			concreteSupplier: concrete,
		}
	}

	const batchSize = 400
	makePlaceholders := func(n int) string {
		if n <= 0 {
			return ""
		}
		return "?" + strings.Repeat(",?", n-1)
	}

	// 1. 收集去重后的待查键（B站无账号ID时自动补充提取数字 UID）
	effectiveIDs := make([]string, len(queries))
	idKeysByPlat := map[string][]string{}
	idKeySeen := map[string]struct{}{}
	urlKeysByPlat := map[string][]string{}
	urlKeySeen := map[string]struct{}{}
	allURLKeys := make([]string, 0, len(queries))
	allURLKeySeen := map[string]struct{}{}
	untypedURLKeys := make([]string, 0)
	untypedURLSeen := map[string]struct{}{}

	for i, q := range queries {
		idKey := strings.ToLower(strings.TrimSpace(q.AccountID))
		urlPlat := q.URLPlatform
		if urlPlat == "" {
			urlPlat = q.Platform
		}
		if idKey == "" && q.URLKey != "" {
			idKey = extractBilibiliDedupID(urlPlat, q.URLKey)
		}
		effectiveIDs[i] = idKey
		idPlat := q.Platform
		if idPlat == "" {
			idPlat = urlPlat
		}
		if idKey != "" && idPlat != "" {
			ck := idPlat + "\x00" + idKey
			if _, ok := idKeySeen[ck]; !ok {
				idKeySeen[ck] = struct{}{}
				idKeysByPlat[idPlat] = append(idKeysByPlat[idPlat], idKey)
			}
		}
		if q.URLKey != "" {
			if _, ok := allURLKeySeen[q.URLKey]; !ok {
				allURLKeySeen[q.URLKey] = struct{}{}
				allURLKeys = append(allURLKeys, q.URLKey)
			}
			if urlPlat != "" {
				ck := urlPlat + "\x00" + q.URLKey
				if _, ok := urlKeySeen[ck]; !ok {
					urlKeySeen[ck] = struct{}{}
					urlKeysByPlat[urlPlat] = append(urlKeysByPlat[urlPlat], q.URLKey)
				}
			} else if _, ok := untypedURLSeen[q.URLKey]; !ok {
				untypedURLSeen[q.URLKey] = struct{}{}
				untypedURLKeys = append(untypedURLKeys, q.URLKey)
			}
		}
	}

	// 2. 第 1 层：批量查 quark_dedup_keys（关联 quark_source_rows + 非驳回 quark_accounts + quark_orgs）
	dedupIDHits := map[string]dedupHitInfo{}
	for plat, keys := range idKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT d.key_val, i.kind,
				       COALESCE(ao.id, sr.org_id, 0),
				       COALESCE(NULLIF(ao.name, ''), o.name, ''),
				       COALESCE(NULLIF(ao.kind, ''), o.kind, ''),
				       COALESCE(NULLIF(a.reporter, ''), sr.reporter, '')
				FROM quark_dedup_keys d
				JOIN quark_source_rows sr ON sr.id = d.source_row_id
				JOIN quark_imports i ON i.id = sr.batch_id
				LEFT JOIN quark_orgs o ON o.id = sr.org_id
				LEFT JOIN quark_accounts a ON a.source_row_id = sr.id AND a.status <> 'REJECTED'
				LEFT JOIN quark_orgs ao ON ao.id = a.org_id
				WHERE d.platform = ? AND d.kind = 'ID' AND d.key_val IN (`+makePlaceholders(len(chunk))+`)`+kindCond,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var kVal, kind, orgName, orgKind, reporter string
				var orgID int64
				if rows.Scan(&kVal, &kind, &orgID, &orgName, &orgKind, &reporter) == nil {
					ck := plat + "\x00" + kVal
					cur := dedupIDHits[ck]
					mergeHit(&cur, dedupHitInfo{
						hit:              true,
						detail:           dedupKindHitLabel(kind, "账号ID"),
						orgName:          strings.TrimSpace(orgName),
						reporter:         strings.TrimSpace(reporter),
						concreteSupplier: isConcreteQuarkSupplier(orgName, orgKind, orgID),
					}, true)
					dedupIDHits[ck] = cur
				}
			}
			rows.Close()
		}
	}

	dedupURLHits := map[string]dedupHitInfo{}
	for plat, keys := range urlKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT d.key_val, i.kind,
				       COALESCE(ao.id, sr.org_id, 0),
				       COALESCE(NULLIF(ao.name, ''), o.name, ''),
				       COALESCE(NULLIF(ao.kind, ''), o.kind, ''),
				       COALESCE(NULLIF(a.reporter, ''), sr.reporter, '')
				FROM quark_dedup_keys d
				JOIN quark_source_rows sr ON sr.id = d.source_row_id
				JOIN quark_imports i ON i.id = sr.batch_id
				LEFT JOIN quark_orgs o ON o.id = sr.org_id
				LEFT JOIN quark_accounts a ON a.source_row_id = sr.id AND a.status <> 'REJECTED'
				LEFT JOIN quark_orgs ao ON ao.id = a.org_id
				WHERE d.platform = ? AND d.kind = 'URL' AND d.key_val IN (`+makePlaceholders(len(chunk))+`)`+kindCond,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var kVal, kind, orgName, orgKind, reporter string
				var orgID int64
				if rows.Scan(&kVal, &kind, &orgID, &orgName, &orgKind, &reporter) == nil {
					ck := plat + "\x00" + kVal
					cur := dedupURLHits[ck]
					mergeHit(&cur, dedupHitInfo{
						hit:              true,
						detail:           dedupKindHitLabel(kind, "主页链接"),
						orgName:          strings.TrimSpace(orgName),
						reporter:         strings.TrimSpace(reporter),
						concreteSupplier: isConcreteQuarkSupplier(orgName, orgKind, orgID),
					}, true)
					dedupURLHits[ck] = cur
				}
			}
			rows.Close()
		}
	}

	untypedDedupURLHits := map[string]dedupHitInfo{}
	for start := 0; start < len(untypedURLKeys); start += batchSize {
		end := start + batchSize
		if end > len(untypedURLKeys) {
			end = len(untypedURLKeys)
		}
		chunk := untypedURLKeys[start:end]
		args := make([]any, 0, len(chunk))
		for _, k := range chunk {
			args = append(args, k)
		}
		rows, err := s.db.Query(`
			SELECT d.key_val, i.kind,
			       COALESCE(ao.id, sr.org_id, 0),
			       COALESCE(NULLIF(ao.name, ''), o.name, ''),
			       COALESCE(NULLIF(ao.kind, ''), o.kind, ''),
			       COALESCE(NULLIF(a.reporter, ''), sr.reporter, '')
			FROM quark_dedup_keys d
			JOIN quark_source_rows sr ON sr.id = d.source_row_id
			JOIN quark_imports i ON i.id = sr.batch_id
			LEFT JOIN quark_orgs o ON o.id = sr.org_id
			LEFT JOIN quark_accounts a ON a.source_row_id = sr.id AND a.status <> 'REJECTED'
			LEFT JOIN quark_orgs ao ON ao.id = a.org_id
			WHERE d.kind = 'URL' AND d.key_val IN (`+makePlaceholders(len(chunk))+`)`+kindCond,
			args...,
		)
		if err != nil {
			continue
		}
		for rows.Next() {
			var kVal, kind, orgName, orgKind, reporter string
			var orgID int64
			if rows.Scan(&kVal, &kind, &orgID, &orgName, &orgKind, &reporter) == nil {
				cur := untypedDedupURLHits[kVal]
				mergeHit(&cur, dedupHitInfo{
					hit:              true,
					detail:           dedupKindHitLabel(kind, "主页链接"),
					orgName:          strings.TrimSpace(orgName),
					reporter:         strings.TrimSpace(reporter),
					concreteSupplier: isConcreteQuarkSupplier(orgName, orgKind, orgID),
				}, true)
				untypedDedupURLHits[kVal] = cur
			}
		}
		rows.Close()
	}

	// 3. 第 2 层：批量查 quark_accounts（走 idx_qacc_url 索引，补全缺失键或历史库占键后的真实供应商提报记录）
	accURLHits := map[string]dedupHitInfo{}
	untypedAccURLHits := map[string]dedupHitInfo{}
	if wantSubmission {
		for start := 0; start < len(allURLKeys); start += batchSize {
			end := start + batchSize
			if end > len(allURLKeys) {
				end = len(allURLKeys)
			}
			chunk := allURLKeys[start:end]
			args := make([]any, 0, len(chunk))
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
			SELECT a.platform, a.url_key, a.org_id, COALESCE(o.name, ''), COALESCE(o.kind, ''), a.reporter
			FROM quark_accounts a
			LEFT JOIN quark_orgs o ON o.id = a.org_id
			WHERE a.status <> 'REJECTED' AND a.url_key IN (`+makePlaceholders(len(chunk))+`)
			ORDER BY CASE WHEN COALESCE(o.kind, '') = 'SUPPLIER' OR a.org_id > 1 THEN 0 ELSE 1 END,
			         CASE WHEN a.status = 'EXPORTED' THEN 0 ELSE 1 END,
			         a.id DESC`,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var plat, uKey, orgName, orgKind, reporter string
				var orgID int64
				if rows.Scan(&plat, &uKey, &orgID, &orgName, &orgKind, &reporter) == nil && uKey != "" {
					cand := dedupHitInfo{
						hit:              true,
						detail:           "主页链接命中在途/已交付提报库",
						orgName:          strings.TrimSpace(orgName),
						reporter:         strings.TrimSpace(reporter),
						concreteSupplier: isConcreteQuarkSupplier(orgName, orgKind, orgID),
					}
					if plat != "" {
						ck := plat + "\x00" + uKey
						cur := accURLHits[ck]
						mergeHit(&cur, cand, true)
						accURLHits[ck] = cur
					}
					curUntyped := untypedAccURLHits[uKey]
					mergeHit(&curUntyped, cand, true)
					untypedAccURLHits[uKey] = curUntyped
				}
			}
			rows.Close()
		}
	}

	// 4. 第 3 层：批量查 quark_authorizations（走 idx_quark_auth_url 索引，补充授权认领供应商归属）
	authIDHits := map[string]dedupHitInfo{}
	for plat, keys := range idKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT LOWER(qa.external_id), qa.org_id, COALESCE(o.name, ''), COALESCE(o.kind, ''), qa.supplier_name, COALESCE(qa.source, ''), qa.reporter
				FROM quark_authorizations qa
				LEFT JOIN quark_orgs o ON o.id = qa.org_id
				WHERE qa.platform = ? AND LOWER(qa.external_id) IN (`+makePlaceholders(len(chunk))+`)`+authCond+`
				ORDER BY CASE WHEN COALESCE(o.kind, '') = 'SUPPLIER' OR qa.org_id > 1 THEN 0 ELSE 1 END, qa.id DESC`,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var extID, orgName, orgKind, supName, authSource, reporter string
				var orgID int64
				if rows.Scan(&extID, &orgID, &orgName, &orgKind, &supName, &authSource, &reporter) == nil && extID != "" {
					ck := plat + "\x00" + extID
					cur := authIDHits[ck]
					mergeHit(&cur, buildAuthDedupHit("账号ID", orgID, orgName, orgKind, supName, authSource, reporter), true)
					authIDHits[ck] = cur
				}
			}
			rows.Close()
		}
	}

	authURLHits := map[string]dedupHitInfo{}
	for plat, keys := range urlKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT qa.url_key, qa.org_id, COALESCE(o.name, ''), COALESCE(o.kind, ''), qa.supplier_name, COALESCE(qa.source, ''), qa.reporter
				FROM quark_authorizations qa
				LEFT JOIN quark_orgs o ON o.id = qa.org_id
				WHERE qa.platform = ? AND qa.url_key IN (`+makePlaceholders(len(chunk))+`)`+authCond+`
				ORDER BY CASE WHEN COALESCE(o.kind, '') = 'SUPPLIER' OR qa.org_id > 1 THEN 0 ELSE 1 END, qa.id DESC`,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var uKey, orgName, orgKind, supName, authSource, reporter string
				var orgID int64
				if rows.Scan(&uKey, &orgID, &orgName, &orgKind, &supName, &authSource, &reporter) == nil && uKey != "" {
					ck := plat + "\x00" + uKey
					cur := authURLHits[ck]
					mergeHit(&cur, buildAuthDedupHit("主页链接", orgID, orgName, orgKind, supName, authSource, reporter), true)
					authURLHits[ck] = cur
				}
			}
			rows.Close()
		}
	}

	untypedAuthURLHits := map[string]dedupHitInfo{}
	for start := 0; start < len(untypedURLKeys); start += batchSize {
		end := start + batchSize
		if end > len(untypedURLKeys) {
			end = len(untypedURLKeys)
		}
		chunk := untypedURLKeys[start:end]
		args := make([]any, 0, len(chunk))
		for _, k := range chunk {
			args = append(args, k)
		}
		rows, err := s.db.Query(`
			SELECT qa.url_key, qa.org_id, COALESCE(o.name, ''), COALESCE(o.kind, ''), qa.supplier_name, COALESCE(qa.source, ''), qa.reporter
			FROM quark_authorizations qa
			LEFT JOIN quark_orgs o ON o.id = qa.org_id
			WHERE qa.url_key IN (`+makePlaceholders(len(chunk))+`)`+authCond+`
			ORDER BY CASE WHEN COALESCE(o.kind, '') = 'SUPPLIER' OR qa.org_id > 1 THEN 0 ELSE 1 END, qa.id DESC`,
			args...,
		)
		if err != nil {
			continue
		}
		for rows.Next() {
			var uKey, orgName, orgKind, supName, authSource, reporter string
			var orgID int64
			if rows.Scan(&uKey, &orgID, &orgName, &orgKind, &supName, &authSource, &reporter) == nil && uKey != "" {
				cur := untypedAuthURLHits[uKey]
				mergeHit(&cur, buildAuthDedupHit("主页链接", orgID, orgName, orgKind, supName, authSource, reporter), true)
				untypedAuthURLHits[uKey] = cur
			}
		}
		rows.Close()
	}

	// 5. 合并前 3 层结果，并收集尚未命中的行继续查第 4 层 quark_auth_library
	mergedHits := make([]dedupHitInfo, len(queries))
	libIDKeysByPlat := map[string][]string{}
	libIDKeySeen := map[string]struct{}{}
	libURLKeysByPlat := map[string][]string{}
	libURLKeySeen := map[string]struct{}{}
	libUntypedURLKeys := make([]string, 0)
	libUntypedURLSeen := map[string]struct{}{}

	for i, q := range queries {
		var cur dedupHitInfo
		idKey := effectiveIDs[i]
		urlPlat := q.URLPlatform
		if urlPlat == "" {
			urlPlat = q.Platform
		}
		idPlat := q.Platform
		if idPlat == "" {
			idPlat = urlPlat
		}

		// 第 1 层：quark_dedup_keys
		if idKey != "" && idPlat != "" {
			if info, ok := dedupIDHits[idPlat+"\x00"+idKey]; ok {
				mergeHit(&cur, info, true)
			}
		}
		if q.URLKey != "" {
			if urlPlat != "" {
				if info, ok := dedupURLHits[urlPlat+"\x00"+q.URLKey]; ok {
					mergeHit(&cur, info, true)
				}
			} else if info, ok := untypedDedupURLHits[q.URLKey]; ok {
				mergeHit(&cur, info, true)
			}
		}

		// 第 2 层：quark_accounts（若前层未命中或未匹配到具体外部供应商，升级为提报库真实供应商）
		if q.URLKey != "" {
			if urlPlat != "" {
				if info, ok := accURLHits[urlPlat+"\x00"+q.URLKey]; ok {
					mergeHit(&cur, info, true)
				}
			} else if info, ok := untypedAccURLHits[q.URLKey]; ok {
				mergeHit(&cur, info, true)
			}
		}

		// 第 3 层：quark_authorizations（补充或升级具体外部供应商与提报人）
		if idKey != "" && idPlat != "" {
			if info, ok := authIDHits[idPlat+"\x00"+idKey]; ok {
				mergeHit(&cur, info, !cur.hit)
			}
		}
		if q.URLKey != "" {
			if urlPlat != "" {
				if info, ok := authURLHits[urlPlat+"\x00"+q.URLKey]; ok {
					mergeHit(&cur, info, !cur.hit)
				}
			} else if info, ok := untypedAuthURLHits[q.URLKey]; ok {
				mergeHit(&cur, info, !cur.hit)
			}
		}

		mergedHits[i] = cur
		if wantCustomer && idKey != "" && idPlat != "" {
			ck := idPlat + "\x00" + idKey
			if _, ok := libIDKeySeen[ck]; !ok {
				libIDKeySeen[ck] = struct{}{}
				libIDKeysByPlat[idPlat] = append(libIDKeysByPlat[idPlat], idKey)
			}
		}
		if wantCustomer && q.URLKey != "" {
			if urlPlat != "" {
				ck := urlPlat + "\x00" + q.URLKey
				if _, ok := libURLKeySeen[ck]; !ok {
					libURLKeySeen[ck] = struct{}{}
					libURLKeysByPlat[urlPlat] = append(libURLKeysByPlat[urlPlat], q.URLKey)
				}
			} else if _, ok := libUntypedURLSeen[q.URLKey]; !ok {
				libUntypedURLSeen[q.URLKey] = struct{}{}
				libUntypedURLKeys = append(libUntypedURLKeys, q.URLKey)
			}
		}
	}

	// 6. 第 4 层：官方客户授权库（quark_auth_library）兜底
	if !wantCustomer {
		libIDKeysByPlat = map[string][]string{}
		libURLKeysByPlat = map[string][]string{}
		libUntypedURLKeys = []string{}
	}
	libIDHits := map[string]struct{}{}
	for plat, keys := range libIDKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT LOWER(external_id)
				FROM quark_auth_library
				WHERE platform = ? AND LOWER(external_id) IN (`+makePlaceholders(len(chunk))+`)`,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var extID string
				if rows.Scan(&extID) == nil && extID != "" {
					libIDHits[plat+"\x00"+extID] = struct{}{}
				}
			}
			rows.Close()
		}
	}

	libURLHits := map[string]struct{}{}
	for plat, keys := range libURLKeysByPlat {
		for start := 0; start < len(keys); start += batchSize {
			end := start + batchSize
			if end > len(keys) {
				end = len(keys)
			}
			chunk := keys[start:end]
			args := make([]any, 0, len(chunk)+1)
			args = append(args, plat)
			for _, k := range chunk {
				args = append(args, k)
			}
			rows, err := s.db.Query(`
				SELECT url_key
				FROM quark_auth_library
				WHERE platform = ? AND url_key IN (`+makePlaceholders(len(chunk))+`)`,
				args...,
			)
			if err != nil {
				continue
			}
			for rows.Next() {
				var uKey string
				if rows.Scan(&uKey) == nil && uKey != "" {
					libURLHits[plat+"\x00"+uKey] = struct{}{}
				}
			}
			rows.Close()
		}
	}

	libUntypedURLHits := map[string]struct{}{}
	for start := 0; start < len(libUntypedURLKeys); start += batchSize {
		end := start + batchSize
		if end > len(libUntypedURLKeys) {
			end = len(libUntypedURLKeys)
		}
		chunk := libUntypedURLKeys[start:end]
		args := make([]any, 0, len(chunk))
		for _, k := range chunk {
			args = append(args, k)
		}
		rows, err := s.db.Query(`
			SELECT url_key
			FROM quark_auth_library
			WHERE url_key IN (`+makePlaceholders(len(chunk))+`)`,
			args...,
		)
		if err != nil {
			continue
		}
		for rows.Next() {
			var uKey string
			if rows.Scan(&uKey) == nil && uKey != "" {
				libUntypedURLHits[uKey] = struct{}{}
			}
		}
		rows.Close()
	}

	// 7. 按优先级合并结果：提报/历史/授权库优先，官方客户授权库兜底。
	for i, q := range queries {
		if cur := mergedHits[i]; cur.hit {
			results[i] = QuarkDedupResult{
				Hit:      true,
				Detail:   cur.detail,
				OrgName:  cur.orgName,
				Reporter: cur.reporter,
			}
			continue
		}
		if !wantCustomer {
			continue
		}
		idKey := effectiveIDs[i]
		urlPlat := q.URLPlatform
		if urlPlat == "" {
			urlPlat = q.Platform
		}
		idPlat := q.Platform
		if idPlat == "" {
			idPlat = urlPlat
		}
		if idKey != "" && idPlat != "" {
			if _, ok := libIDHits[idPlat+"\x00"+idKey]; ok {
				results[i] = QuarkDedupResult{
					Hit:     true,
					Detail:  "账号ID命中官方客户授权库",
					OrgName: "官方客户授权库",
				}
				continue
			}
		}
		if q.URLKey != "" {
			matched := false
			if urlPlat != "" {
				_, matched = libURLHits[urlPlat+"\x00"+q.URLKey]
			} else {
				_, matched = libUntypedURLHits[q.URLKey]
			}
			if matched {
				results[i] = QuarkDedupResult{
					Hit:     true,
					Detail:  "主页链接命中官方客户授权库",
					OrgName: "官方客户授权库",
				}
			}
		}
	}

	return results
}

// ==================== 4. 提报账号查询、终审与 4 列交付导出 ====================

type QuarkAccountFilter struct {
	OrgID               int64
	GroupID             int64
	ActorID             int64
	Platform            string
	Status              string
	ReviewFilter        string // pending | ready | exported | rejected | distributed | customer_approved | customer_rejected
	CustomerAuditStatus string
	CustomerLevel       string
	Reporter            string
	Keyword             string
	StartDate           string
	EndDate             string
	Page                int
	Limit               int
}

func buildAccountWhere(f QuarkAccountFilter) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	if f.OrgID != 0 {
		conds = append(conds, "a.org_id = ?")
		args = append(args, f.OrgID)
	}
	if f.GroupID > 0 {
		conds = append(conds, "a.group_id = ?")
		args = append(args, f.GroupID)
	}
	if f.ActorID > 0 {
		conds = append(conds, "a.actor_id = ?")
		args = append(args, f.ActorID)
	} else if f.ActorID == -1 {
		conds = append(conds, "a.actor_id = 0")
	}
	if f.Platform != "" {
		conds = append(conds, "a.platform = ?")
		args = append(args, f.Platform)
	}
	if f.Status != "" {
		conds = append(conds, "a.status = ?")
		args = append(args, f.Status)
	}
	switch f.ReviewFilter {
	case "pending":
		conds = append(conds, "a.status = 'READY' AND a.review_state = 'PENDING'")
	case "ready":
		conds = append(conds, "a.status = 'READY' AND a.review_state = 'APPROVED'")
	case "exported":
		conds = append(conds, "a.status = 'EXPORTED'")
	case "rejected":
		conds = append(conds, "a.status = 'REJECTED'")
	case "distributed":
		conds = append(conds, "a.distribute_time <> ''")
	case "customer_approved":
		conds = append(conds, "a.customer_audit_status = '审核通过'")
	case "customer_rejected":
		conds = append(conds, "a.customer_audit_status = '审核不通过'")
	}
	if f.CustomerAuditStatus != "" {
		conds = append(conds, "a.customer_audit_status = ?")
		args = append(args, f.CustomerAuditStatus)
	}
	if f.CustomerLevel != "" {
		lvl := strings.ToUpper(strings.TrimSpace(f.CustomerLevel))
		if lvl == "SA" {
			conds = append(conds, "UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) IN ('S', 'A')")
		} else {
			conds = append(conds, "UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = ?")
			args = append(args, lvl)
		}
	}
	if f.Reporter != "" {
		conds = append(conds, "a.reporter LIKE ?")
		args = append(args, "%"+f.Reporter+"%")
	}
	if q := strings.TrimSpace(f.Keyword); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(a.nickname LIKE ? OR a.account_id LIKE ? OR a.homepage LIKE ? OR a.reporter LIKE ? OR a.category LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	cst := time.FixedZone("CST", 8*3600)
	if f.StartDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", f.StartDate, cst); err == nil {
			conds = append(conds, "a.created_at >= ?")
			args = append(args, t.UnixMilli())
		}
	}
	if f.EndDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", f.EndDate, cst); err == nil {
			conds = append(conds, "a.created_at < ?")
			args = append(args, t.Add(24*time.Hour).UnixMilli())
		}
	}
	return strings.Join(conds, " AND "), args
}

type quarkGlobalExtraCounts struct {
	DedupKeyCount   int
	HistoryRowCount int
}

func (s *Store) GetQuarkAccountSummary(orgID int64) (model.QuarkAccountSummary, error) {
	sum, err := cacheLoadData(s, fmt.Sprintf("quark:account_summary:%d", orgID), 2*time.Minute, func() (model.QuarkAccountSummary, error) {
		var sum model.QuarkAccountSummary
		cond := ""
		args := []any{}
		if orgID != 0 {
			cond = " WHERE org_id = ?"
			args = append(args, orgID)
		}
		err := s.db.QueryRow(`
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN status='READY' AND review_state='PENDING' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN status='READY' AND review_state='APPROVED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN status='EXPORTED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN status='REJECTED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN distribute_time <> '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN customer_audit_status='审核通过' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN customer_audit_status='审核不通过' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN customer_audit_status='待审核' THEN 1 ELSE 0 END), 0)
			FROM quark_accounts`+cond, args...).Scan(
			&sum.Total, &sum.PendingReview, &sum.ReadyExport, &sum.Exported, &sum.Rejected,
			&sum.Distributed, &sum.CustomerApproved, &sum.CustomerRejected, &sum.CustomerPending,
		)
		return sum, err
	})
	if err != nil || orgID != 0 {
		return sum, err
	}
	extra, err := s.getQuarkGlobalExtraCounts()
	if err != nil {
		return model.QuarkAccountSummary{}, err
	}
	sum.DedupKeyCount = extra.DedupKeyCount
	sum.HistoryRowCount = extra.HistoryRowCount
	return sum, nil
}

func (s *Store) ListQuarkAccounts(f QuarkAccountFilter) ([]model.QuarkAccount, int, error) {
	where, args := buildAccountWhere(f)
	total, err := s.quarkAccountListTotal(f.OrgID, where, args)
	if err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 100000 {
		limit = 24
	}
	offset := 0
	if f.Page > 1 {
		offset = (f.Page - 1) * limit
	}
	qArgs := append(slices.Clone(args), limit, offset)
	rows, err := s.db.Query(`
		SELECT a.id, a.org_id, COALESCE(o.name, ''), a.group_id, COALESCE(g.name, ''), a.actor_id, COALESCE(u.nickname, ''),
		       a.source_row_id, a.platform, a.nickname, a.account_id, a.homepage, a.url_key, a.followers,
		       COALESCE(NULLIF(TRIM(a.works), ''), TRIM(sr.works), ''), a.category, a.reporter,
		       CASE WHEN imp.kind = 'SUPPLIER' AND imp.min_works > 0 THEN sr.raw_json ELSE '' END,
		       a.status, a.review_state, a.reason, a.customer_level, a.customer_audit_status, a.distribute_time,
		       a.customer_reject_reason, a.customer_note, a.customer_manual, a.customer_manual_at, a.distributed_at,
		       CASE WHEN a.imported_at > 0 THEN a.imported_at ELSE a.created_at END, a.created_at
		FROM (SELECT a.id FROM quark_accounts a WHERE `+where+` ORDER BY a.id DESC LIMIT ? OFFSET ?) page
		JOIN quark_accounts a ON a.id = page.id
		LEFT JOIN quark_source_rows sr ON TRIM(a.works) = '' AND sr.id = a.source_row_id
			AND sr.batch_id = a.batch_id AND sr.account_id = a.account_id AND sr.url_key = a.url_key
		LEFT JOIN quark_imports imp ON TRIM(sr.works) = '' AND imp.id = sr.batch_id AND imp.org_id = sr.org_id
		LEFT JOIN quark_orgs o ON o.id = a.org_id
		LEFT JOIN quark_groups g ON g.id = a.group_id
		LEFT JOIN users u ON u.id = a.actor_id
		ORDER BY a.id DESC`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.QuarkAccount, 0)
	for rows.Next() {
		var a model.QuarkAccount
		var rawJSON string
		var manual int
		if err := rows.Scan(
			&a.ID, &a.OrgID, &a.OrgName, &a.GroupID, &a.GroupName, &a.ActorID, &a.CreatorName,
			&a.SourceRowID, &a.Platform, &a.Nickname, &a.AccountID, &a.Homepage, &a.URLKey, &a.Followers, &a.Works, &a.Category, &a.Reporter, &rawJSON,
			&a.Status, &a.ReviewState, &a.Reason, &a.CustomerLevel, &a.CustomerAuditStatus, &a.DistributeTime,
			&a.CustomerRejectReason, &a.CustomerNote, &manual, &a.CustomerManualAt, &a.DistributedAt,
			&a.ImportedAt, &a.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		if a.Works == "" {
			a.Works = quarknorm.LegacySupplierWorks(rawJSON, a.Nickname, a.AccountID, a.Homepage, a.Followers, a.Category, a.Reporter)
		}
		a.CustomerManual = manual == 1
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// releaseUnreleasedQuarkDedupKeys 终审或导出复核驳回时释放未导出的查重键；
// 由历史库来源行承接的账号保留其历史占键，避免历史查重能力被误释放。
func releaseUnreleasedQuarkDedupKeys(tx interface {
	Exec(query string, args ...any) (sql.Result, error)
}, srcID int64) {
	_, _ = tx.Exec(`
		DELETE FROM quark_dedup_keys
		WHERE source_row_id = ? AND export_id = 0
		  AND NOT EXISTS (
			SELECT 1 FROM quark_source_rows sr
			JOIN quark_imports i ON i.id = sr.batch_id
			WHERE sr.id = ? AND i.kind = 'HISTORY'
		  )`, srcID, srcID)
}

// ReviewSingleQuarkAccount 单条终审（若驳回则释放该账号未导出的 dedup_keys 查重键）
func (s *Store) ReviewSingleQuarkAccount(accountID, actorID int64, reviewer, decision, note string) error {
	note = strings.TrimSpace(note)
	if decision != "APPROVED" && decision != "REJECTED" {
		return errors.New("请选择通过或驳回")
	}
	if decision == "REJECTED" && note == "" {
		return errors.New("驳回时必须填写原因")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var orgID, srcID int64
	var status, revState string
	if err := tx.QueryRow(`SELECT org_id, source_row_id, status, review_state FROM quark_accounts WHERE id = ?`, accountID).Scan(&orgID, &srcID, &status, &revState); err != nil {
		return errors.New("账号不存在")
	}
	if status != "READY" || revState != "PENDING" {
		return errors.New("该账号已处理，请刷新待审列表")
	}
	nextStatus := status
	if decision == "REJECTED" {
		nextStatus = "REJECTED"
	}
	if _, err := tx.Exec(`UPDATE quark_accounts SET review_state = ?, status = ?, reason = ? WHERE id = ?`, decision, nextStatus, note, accountID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO quark_account_reviews (account_id, org_id, actor_id, reviewer, decision, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		accountID, orgID, actorID, reviewer, decision, note, time.Now().UnixMilli(),
	); err != nil {
		return err
	}
	if decision == "REJECTED" {
		releaseUnreleasedQuarkDedupKeys(tx, srcID)
	}
	return tx.Commit()
}

// RevertQuarkAccountReview 导出交付前将已终审账号撤回待终审队列（若原为驳回则检查并恢复未冲突查重键）
func (s *Store) RevertQuarkAccountReview(accountID, actorID int64, reviewer string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var orgID, srcID int64
	var plat, aid, urlKey, status, revState string
	if err := tx.QueryRow(`
		SELECT org_id, source_row_id, platform, account_id, url_key, status, review_state
		FROM quark_accounts WHERE id = ?`, accountID,
	).Scan(&orgID, &srcID, &plat, &aid, &urlKey, &status, &revState); err != nil {
		return errors.New("账号不存在")
	}
	if status == "EXPORTED" {
		return errors.New("该账号已导出交付给客户，无法撤回终审结论")
	}
	if status == "READY" && revState == "PENDING" {
		return errors.New("该账号当前已在待终审队列中")
	}
	if status == "REJECTED" || revState == "REJECTED" {
		if aid != "" {
			var c int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = ? AND kind = 'ID' AND key_val = ? AND source_row_id <> ?`, plat, strings.ToLower(aid), srcID).Scan(&c)
			if c > 0 {
				return errors.New("该账号 ID 查重键已被后续提报占用，无法撤回待审")
			}
		}
		if urlKey != "" {
			var c int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = ? AND kind = 'URL' AND key_val = ? AND source_row_id <> ?`, plat, urlKey, srcID).Scan(&c)
			if c > 0 {
				return errors.New("该账号主页查重键已被后续提报占用，无法撤回待审")
			}
		}
		if aid != "" {
			if _, err := tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, export_id, confirmed) VALUES (?, 'ID', ?, ?, 0, 0) ON CONFLICT (platform, kind, key_val) DO NOTHING`, plat, strings.ToLower(aid), srcID); err != nil {
				return err
			}
			var ownerSrcID int64
			_ = tx.QueryRow(`SELECT source_row_id FROM quark_dedup_keys WHERE platform = ? AND kind = 'ID' AND key_val = ?`, plat, strings.ToLower(aid)).Scan(&ownerSrcID)
			if ownerSrcID != srcID {
				return errors.New("该账号 ID 查重键已被并发提报抢占，无法撤回待审")
			}
		}
		if urlKey != "" {
			if _, err := tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, export_id, confirmed) VALUES (?, 'URL', ?, ?, 0, 0) ON CONFLICT (platform, kind, key_val) DO NOTHING`, plat, urlKey, srcID); err != nil {
				return err
			}
			var ownerSrcID int64
			_ = tx.QueryRow(`SELECT source_row_id FROM quark_dedup_keys WHERE platform = ? AND kind = 'URL' AND key_val = ?`, plat, urlKey).Scan(&ownerSrcID)
			if ownerSrcID != srcID {
				return errors.New("该账号主页查重键已被并发提报抢占，无法撤回待审")
			}
		}
	}
	if _, err := tx.Exec(`UPDATE quark_accounts SET status = 'READY', review_state = 'PENDING', reason = '' WHERE id = ?`, accountID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO quark_account_reviews (account_id, org_id, actor_id, reviewer, decision, note, created_at) VALUES (?, ?, ?, ?, 'REVERT', '撤回至待终审重新核验', ?)`,
		accountID, orgID, actorID, reviewer, time.Now().UnixMilli(),
	); err != nil {
		return err
	}
	return tx.Commit()
}

// BatchReviewQuarkAccounts 两步安全批量终审（核对显式 ID 集合与 expectedCount，防止并发错审）
func (s *Store) BatchReviewQuarkAccounts(ids []int64, expectedCount int, actorID int64, reviewer, decision, note string) (int, error) {
	note = strings.TrimSpace(note)
	if len(ids) == 0 || len(ids) > 2000 {
		return 0, errors.New("单次批量审核数量须在 1-2000 条之间")
	}
	seenID := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seenID[id] {
			return 0, errors.New("待审集合包含无效或重复账号，请重新预览")
		}
		seenID[id] = true
	}
	if expectedCount != len(ids) {
		return 0, errors.New("预览范围数量与提交集合不一致，请重新预览")
	}
	if decision != "APPROVED" && decision != "REJECTED" {
		return 0, errors.New("请选择通过或驳回")
	}
	if decision == "REJECTED" && note == "" {
		return 0, errors.New("批量驳回必须填写原因")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	for _, id := range ids {
		var orgID, srcID int64
		var status, revState string
		if err := tx.QueryRow(`SELECT org_id, source_row_id, status, review_state FROM quark_accounts WHERE id = ?`, id).Scan(&orgID, &srcID, &status, &revState); err != nil {
			return 0, errors.New("部分账号不存在，请刷新预览")
		}
		if status != "READY" || revState != "PENDING" {
			return 0, errors.New("待审集合中有账号已被其他人处理，整批已取消，请刷新重新预览")
		}
		nextStatus := "READY"
		if decision == "REJECTED" {
			nextStatus = "REJECTED"
		}
		if _, err := tx.Exec(`UPDATE quark_accounts SET review_state = ?, status = ?, reason = ? WHERE id = ?`, decision, nextStatus, note, id); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO quark_account_reviews (account_id, org_id, actor_id, reviewer, decision, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, orgID, actorID, reviewer, decision, note, now,
		); err != nil {
			return 0, err
		}
		if decision == "REJECTED" {
			releaseUnreleasedQuarkDedupKeys(tx, srcID)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(ids), nil
}

func (s *Store) ListQuarkReviewLogs(orgID int64, decision, startDate, endDate, keyword string, page, limit int) ([]model.QuarkReviewLog, int, error) {
	conds := []string{"1=1"}
	args := []any{}
	if orgID > 0 {
		conds = append(conds, "l.org_id = ?")
		args = append(args, orgID)
	}
	if decision != "" {
		conds = append(conds, "l.decision = ?")
		args = append(args, decision)
	}
	cst := time.FixedZone("CST", 8*3600)
	if startDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", startDate, cst); err == nil {
			conds = append(conds, "l.created_at >= ?")
			args = append(args, t.UnixMilli())
		}
	}
	if endDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", endDate, cst); err == nil {
			conds = append(conds, "l.created_at < ?")
			args = append(args, t.Add(24*time.Hour).UnixMilli())
		}
	}
	needAccJoin := false
	if q := strings.TrimSpace(keyword); q != "" {
		needAccJoin = true
		like := "%" + q + "%"
		conds = append(conds, "(a.nickname LIKE ? OR a.account_id LIKE ? OR a.homepage LIKE ? OR l.reviewer LIKE ? OR l.note LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	where := strings.Join(conds, " AND ")
	var total int
	if needAccJoin {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_account_reviews l JOIN quark_accounts a ON a.id = l.account_id WHERE `+where, args...).Scan(&total)
	} else {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_account_reviews l WHERE `+where, args...).Scan(&total)
	}

	if limit <= 0 {
		limit = 20000
	} else if limit > 20000 {
		limit = 20000
	}
	offset := 0
	if page > 1 {
		offset = (page - 1) * limit
	}
	qArgs := append(slices.Clone(args), limit, offset)
	var sqlText string
	if needAccJoin {
		sqlText = `
			SELECT l.id, l.account_id, a.platform, a.nickname, a.account_id, a.homepage, COALESCE(o.name, ''), l.reviewer, l.decision, l.note, a.status, a.review_state, l.created_at
			FROM quark_account_reviews l
			JOIN quark_accounts a ON a.id = l.account_id
			LEFT JOIN quark_orgs o ON o.id = l.org_id
			WHERE ` + where + ` ORDER BY l.id DESC LIMIT ? OFFSET ?`
	} else {
		sqlText = `
			SELECT l.id, l.account_id, COALESCE(a.platform, ''), COALESCE(a.nickname, ''), COALESCE(a.account_id, ''), COALESCE(a.homepage, ''), COALESCE(o.name, ''), l.reviewer, l.decision, l.note, COALESCE(a.status, ''), COALESCE(a.review_state, ''), l.created_at
			FROM (SELECT l.id FROM quark_account_reviews l WHERE ` + where + ` ORDER BY l.id DESC LIMIT ? OFFSET ?) p
			JOIN quark_account_reviews l ON l.id = p.id
			LEFT JOIN quark_accounts a ON a.id = l.account_id
			LEFT JOIN quark_orgs o ON o.id = l.org_id
			ORDER BY l.id DESC`
	}
	rows, err := s.db.Query(sqlText, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.QuarkReviewLog, 0)
	for rows.Next() {
		var r model.QuarkReviewLog
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Platform, &r.Nickname, &r.ExtID, &r.Homepage, &r.OrgName, &r.Reviewer, &r.Decision, &r.Note, &r.AccountStatus, &r.ReviewState, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, nil
}

// ListBatchRejectedAccounts 查询某导入批次在入库后（终审或导出复核）被驳回的账号明细
func (s *Store) ListBatchRejectedAccounts(batchID int64) ([]model.QuarkSourceRow, error) {
	rows, err := s.db.Query(`
		SELECT s.batch_id, COALESCE(o.name, ''), s.row_no, a.platform, a.nickname, a.account_id, a.homepage, a.reason
		FROM quark_accounts a
		JOIN quark_source_rows s ON s.id = a.source_row_id
		LEFT JOIN quark_orgs o ON o.id = a.org_id
		WHERE s.batch_id = ? AND s.outcome = 'ACCEPTED' AND a.status = 'REJECTED'
		ORDER BY s.row_no ASC`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkSourceRow, 0)
	for rows.Next() {
		var r model.QuarkSourceRow
		if err := rows.Scan(&r.BatchID, &r.OrgName, &r.RowNo, &r.Platform, &r.Nickname, &r.AccountID, &r.Homepage, &r.Reason); err != nil {
			return nil, err
		}
		r.Outcome = "REJECTED_AFTER_IMPORT"
		out = append(out, r)
	}
	return out, nil
}

// CreateDeliveryExport 导出全部「终审通过且未导出」的账号为标准 4 列文本 ID XLSX
func (s *Store) CreateDeliveryExport(actorID int64, actorName, requestKey, note string, autoConfirm bool) (*model.QuarkExportBatch, error) {
	if requestKey == "" {
		requestKey = fmt.Sprintf("exp-%d-%d", actorID, time.Now().UnixNano())
	}
	var existing model.QuarkExportBatch
	var autoInt int
	if err := s.db.QueryRow(`SELECT id, actor_id, actor_name, request_key, auto_confirm, note, accepted, rejected, org_name, created_at FROM quark_exports WHERE actor_id = ? AND request_key = ?`, actorID, requestKey).Scan(
		&existing.ID, &existing.ActorID, &existing.ActorName, &existing.RequestKey, &autoInt, &existing.Note, &existing.Accepted, &existing.Rejected, &existing.OrgName, &existing.CreatedAt,
	); err == nil {
		existing.AutoConfirm = autoInt == 1
		existing.BatchDay = time.UnixMilli(existing.CreatedAt).Format("2006-01-02")
		return &existing, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	exportSelectSQL := `
		SELECT a.id, a.source_row_id, a.platform, a.nickname, a.account_id, a.homepage, a.url_key, COALESCE(o.name, '')
		FROM quark_accounts a
		LEFT JOIN quark_orgs o ON o.id = a.org_id
		WHERE a.status = 'READY' AND a.review_state = 'APPROVED'
		ORDER BY a.id ASC`
	if s.isPostgres() {
		exportSelectSQL += ` FOR UPDATE OF a SKIP LOCKED`
	}
	rows, err := tx.Query(exportSelectSQL)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id, src                     int64
		pl, nick, aid, url, key, on string
	}
	cands := []cand{}
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.src, &c.pl, &c.nick, &c.aid, &c.url, &c.key, &c.on); err == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()
	if len(cands) == 0 {
		return &model.QuarkExportBatch{
			Accepted: 0, Rejected: 0, AutoConfirm: autoConfirm, Note: note,
			BatchDay: time.Now().Format("2006-01-02"), CreatedAt: time.Now().UnixMilli(),
		}, nil
	}

	var okRows []cand
	var rejected int
	orgSet := map[string]bool{}
	seenBatch := map[string]int64{}

	for _, c := range cands {
		var conflict int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = ? AND ((kind = 'ID' AND key_val = ?) OR (kind = 'URL' AND key_val = ?)) AND source_row_id <> ?`,
			c.pl, strings.ToLower(c.aid), c.key, c.src,
		).Scan(&conflict)
		idK := c.pl + "|ID|" + strings.ToLower(c.aid)
		urlK := c.pl + "|URL|" + c.key
		if conflict > 0 || (seenBatch[idK] > 0 && seenBatch[idK] != c.src) || (seenBatch[urlK] > 0 && seenBatch[urlK] != c.src) {
			rejected++
			_, _ = tx.Exec(`UPDATE quark_accounts SET status = 'REJECTED', reason = '导出复核命中历史/其他机构查重键' WHERE id = ?`, c.id)
			releaseUnreleasedQuarkDedupKeys(tx, c.src)
			continue
		}
		seenBatch[idK] = c.src
		seenBatch[urlK] = c.src
		okRows = append(okRows, c)
		if c.on != "" {
			orgSet[c.on] = true
		}
	}

	if len(okRows) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return &model.QuarkExportBatch{
			Accepted: 0, Rejected: rejected, AutoConfirm: autoConfirm, Note: note,
			BatchDay: time.Now().Format("2006-01-02"), CreatedAt: time.Now().UnixMilli(),
		}, nil
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := "工作表1"
	_ = f.SetSheetName("Sheet1", sheet)
	textFmt := "@"
	textStyle, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &textFmt})
	_ = f.SetColStyle(sheet, "C", textStyle)
	_ = f.SetColWidth(sheet, "A", "A", 14)
	_ = f.SetColWidth(sheet, "B", "B", 24)
	_ = f.SetColWidth(sheet, "C", "C", 28)
	_ = f.SetColWidth(sheet, "D", "D", 54)
	for i, h := range []string{"平台", "账号昵称", "账号id", "主页链接"} {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellStr(sheet, col+"1", h)
	}
	for idx, r := range okRows {
		rn := strconv.Itoa(idx + 2)
		_ = f.SetCellStr(sheet, "A"+rn, quarkDeliveryPlatform(r.pl))
		_ = f.SetCellStr(sheet, "B"+rn, r.nick)
		_ = f.SetCellStr(sheet, "C"+rn, r.aid)
		_ = f.SetCellStr(sheet, "D"+rn, r.url)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}

	orgs := make([]string, 0, len(orgSet))
	for k := range orgSet {
		orgs = append(orgs, k)
	}
	slices.Sort(orgs)
	orgSummary := strings.Join(orgs, "、")
	now := time.Now().UnixMilli()

	expID, err := tx.InsertReturningID(`
		INSERT INTO quark_exports (actor_id, actor_name, request_key, auto_confirm, note, accepted, rejected, org_name, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		actorID, actorName, requestKey, boolToInt(autoConfirm), note, len(okRows), rejected, orgSummary, buf.Bytes(), now,
	)
	if err != nil {
		return nil, err
	}

	confInt := boolToInt(autoConfirm)
	for _, r := range okRows {
		_, _ = tx.Exec(`UPDATE quark_accounts SET status = 'EXPORTED' WHERE id = ?`, r.id)
		_, _ = tx.Exec(`INSERT INTO quark_export_items (export_id, account_id) VALUES (?, ?) ON CONFLICT (export_id, account_id) DO NOTHING`, expID, r.id)
		if r.aid != "" {
			_, _ = tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, export_id, confirmed) VALUES (?, 'ID', ?, ?, ?, ?) ON CONFLICT (platform, kind, key_val) DO NOTHING`, r.pl, strings.ToLower(r.aid), r.src, expID, confInt)
		}
		if r.key != "" {
			_, _ = tx.Exec(`INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, export_id, confirmed) VALUES (?, 'URL', ?, ?, ?, ?) ON CONFLICT (platform, kind, key_val) DO NOTHING`, r.pl, r.key, r.src, expID, confInt)
		}
		_, _ = tx.Exec(`UPDATE quark_dedup_keys SET export_id = ?, confirmed = ? WHERE source_row_id = ?`, expID, confInt, r.src)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.QuarkExportBatch{
		ID: expID, ActorID: actorID, ActorName: actorName, RequestKey: requestKey,
		AutoConfirm: autoConfirm, Note: note, Accepted: len(okRows), Rejected: rejected,
		OrgName: orgSummary, BatchDay: time.UnixMilli(now).Format("2006-01-02"), CreatedAt: now,
	}, nil
}

func (s *Store) ListQuarkExports() ([]model.QuarkExportBatch, error) {
	rows, err := s.db.Query(`SELECT id, actor_id, actor_name, request_key, auto_confirm, note, accepted, rejected, org_name, created_at FROM quark_exports ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkExportBatch, 0)
	for rows.Next() {
		var b model.QuarkExportBatch
		var auto int
		if err := rows.Scan(&b.ID, &b.ActorID, &b.ActorName, &b.RequestKey, &auto, &b.Note, &b.Accepted, &b.Rejected, &b.OrgName, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.AutoConfirm = auto == 1
		b.BatchDay = time.UnixMilli(b.CreatedAt).Format("2006-01-02")
		out = append(out, b)
	}
	return out, nil
}

func (s *Store) GetQuarkExportBytes(id int64) ([]byte, error) {
	var data []byte
	if err := s.db.QueryRow(`SELECT content FROM quark_exports WHERE id = ?`, id).Scan(&data); err != nil || len(data) == 0 {
		return data, err
	}
	return formatArchivedQuarkDelivery(data)
}

func (s *Store) ConfirmQuarkExport(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE quark_exports SET auto_confirm = 1 WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE quark_dedup_keys SET confirmed = 1 WHERE export_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ==================== 5. 16 列客户评级分发对准、冲突确认与人工修正 ====================

func (s *Store) ListDistributionBatches() ([]model.DistributionBatch, error) {
	rows, err := s.db.Query(`SELECT id, actor_name, filename, total, matched, synced, skipped_unexported, approved, rejected, created_at FROM quark_distribution_batches ORDER BY id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.DistributionBatch, 0)
	for rows.Next() {
		var b model.DistributionBatch
		if err := rows.Scan(&b.ID, &b.ActorName, &b.Filename, &b.Total, &b.Matched, &b.Synced, &b.SkippedUnexported, &b.Approved, &b.Rejected, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *Store) SaveCustomerRatingManual(accountID, actorID int64, actorName string, after model.CustomerRatingState, reason string) error {
	after.Level = strings.ToUpper(strings.TrimSpace(after.Level))
	after.AuditStatus = strings.TrimSpace(after.AuditStatus)
	after.RejectReason = strings.TrimSpace(after.RejectReason)
	after.Note = strings.TrimSpace(after.Note)
	reason = strings.TrimSpace(reason)

	if after.AuditStatus != "审核通过" && after.AuditStatus != "审核不通过" && after.AuditStatus != "待审核" {
		return errors.New("请选择审核通过、审核不通过或待审核")
	}
	if after.Level != "" && !slices.Contains([]string{"S", "A", "B", "C", "D"}, after.Level) {
		return errors.New("账号等级须为 S / A / B / C / D 或留空")
	}
	if after.AuditStatus == "审核不通过" && (after.RejectReason == "" || after.RejectReason == "-") {
		return errors.New("审核不通过时必须填写不通过原因")
	}
	if after.AuditStatus != "审核不通过" && after.RejectReason == "" {
		after.RejectReason = "-"
	}
	if reason == "" {
		return errors.New("必须填写人工修正原因")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var orgID int64
	var before model.CustomerRatingState
	var status, distTime, plat, nick, urlKey string
	if err := tx.QueryRow(`
		SELECT org_id, status, customer_level, customer_audit_status, customer_reject_reason, customer_note, distribute_time, platform, nickname, url_key
		FROM quark_accounts WHERE id = ?`, accountID).Scan(
		&orgID, &status, &before.Level, &before.AuditStatus, &before.RejectReason, &before.Note, &distTime, &plat, &nick, &urlKey,
	); err != nil {
		return errors.New("账号不存在")
	}
	if status != "EXPORTED" {
		return errors.New("仅已导出交付给客户的账号可修改客户评级")
	}
	if distTime == "" {
		distTime = time.Now().Format("2006-01-02")
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`
		UPDATE quark_accounts SET
			customer_level = ?, customer_audit_status = ?, customer_reject_reason = ?, customer_note = ?,
			distribute_time = ?, customer_manual = 1, customer_manual_at = ?
		WHERE id = ?`,
		after.Level, after.AuditStatus, after.RejectReason, after.Note, distTime, now, accountID,
	); err != nil {
		return err
	}
	if urlKey != "" {
		_, _ = tx.Exec(`
			INSERT INTO quark_rating_calibration (url_key, platform, homepage, nickname, level, audit_status, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(url_key) DO UPDATE SET level = excluded.level, audit_status = excluded.audit_status, updated_at = excluded.updated_at`,
			urlKey, plat, urlKey, nick, after.Level, after.AuditStatus, now,
		)
	}
	bf, _ := json.Marshal(before)
	af, _ := json.Marshal(after)
	if _, err := tx.Exec(`
		INSERT INTO quark_customer_edits (account_id, org_id, actor_id, actor_name, source, before_json, after_json, reason, created_at)
		VALUES (?, ?, ?, ?, 'MANUAL', ?, ?, ?, ?)`,
		accountID, orgID, actorID, actorName, string(bf), string(af), reason, now,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListCustomerRatingHistory(accountID int64) ([]model.CustomerRatingEdit, error) {
	rows, err := s.db.Query(`SELECT id, account_id, source, before_json, after_json, reason, actor_name, created_at FROM quark_customer_edits WHERE account_id = ? ORDER BY id DESC LIMIT 50`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.CustomerRatingEdit, 0)
	for rows.Next() {
		var e model.CustomerRatingEdit
		var bf, af string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.Source, &bf, &af, &e.Reason, &e.ActorName, &e.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(bf), &e.Before)
		_ = json.Unmarshal([]byte(af), &e.After)
		out = append(out, e)
	}
	return out, nil
}

// ListQuarkHistoryRecords 分页查询历史查重库有效记录
func (s *Store) ListQuarkHistoryRecords(platform, keyword string, page, limit int) ([]model.QuarkHistoryRecord, int, error) {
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
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_source_rows s JOIN quark_imports i ON i.id = s.batch_id WHERE `+where, args...).Scan(&total)

	if limit <= 0 || limit > 100000 {
		limit = 50
	}
	offset := 0
	if page > 1 {
		offset = (page - 1) * limit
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
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.QuarkHistoryRecord, 0)
	for rows.Next() {
		var rec model.QuarkHistoryRecord
		if err := rows.Scan(&rec.ID, &rec.BatchID, &rec.Filename, &rec.Platform, &rec.Nickname, &rec.AccountID, &rec.Homepage, &rec.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, rec)
	}
	return out, total, nil
}

func buildDashboardDateConds(orgScope int64, startDate, endDate, dateField string) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	if orgScope != 0 {
		conds = append(conds, "a.org_id = ?")
		args = append(args, orgScope)
	}
	cst := quarknorm.BeijingLocation()
	if dateField == "distribute" {
		if startDate != "" {
			conds = append(conds, "a.distribute_time <> '' AND SUBSTR(a.distribute_time, 1, 10) >= ?")
			args = append(args, startDate)
		}
		if endDate != "" {
			conds = append(conds, "a.distribute_time <> '' AND SUBSTR(a.distribute_time, 1, 10) <= ?")
			args = append(args, endDate)
		}
	} else {
		if startDate != "" {
			if t, err := time.ParseInLocation("2006-01-02", startDate, cst); err == nil {
				conds = append(conds, "a.created_at >= ?")
				args = append(args, t.UnixMilli())
			}
		}
		if endDate != "" {
			if t, err := time.ParseInLocation("2006-01-02", endDate, cst); err == nil {
				conds = append(conds, "a.created_at < ?")
				args = append(args, t.Add(24*time.Hour).UnixMilli())
			}
		}
	}
	return strings.Join(conds, " AND "), args
}

// GetQuarkDashboardAnalytics 提报数据看板多维指标（漏斗、等级分布、机构对比、制作人排行，单次聚合扫描 + 写代际缓存）
func (s *Store) GetQuarkDashboardAnalytics(orgScope int64, startDate, endDate, dateField string) (model.QuarkDashboardAnalytics, error) {
	cacheKey := fmt.Sprintf("quark:dash:%d:%s:%s:%s", orgScope, startDate, endDate, dateField)
	res, err := cacheLoadData(s, cacheKey, 2*time.Minute, func() (model.QuarkDashboardAnalytics, error) {
		out := model.QuarkDashboardAnalytics{
			LevelStats:    map[string]int{"S": 0, "A": 0, "B": 0, "C": 0, "D": 0},
			Organizations: []model.QuarkDashboardOrgStat{},
			Makers:        []model.QuarkDashboardMakerStat{},
		}
		orgCond, orgArgs := buildDashboardDateConds(orgScope, startDate, endDate, dateField)

		// 1. 加载轻量机构/小组/用户名称映射，彻底避免 43 万行大表上的多次 LEFT JOIN
		orgNames := map[int64]string{}
		if rows, qErr := s.db.Query(`SELECT id, name FROM quark_orgs`); qErr == nil {
			for rows.Next() {
				var id int64
				var name string
				if rows.Scan(&id, &name) == nil {
					orgNames[id] = name
				}
			}
			rows.Close()
		}
		groupNames := map[int64]string{}
		if rows, qErr := s.db.Query(`SELECT id, name FROM quark_groups`); qErr == nil {
			for rows.Next() {
				var id int64
				var name string
				if rows.Scan(&id, &name) == nil {
					groupNames[id] = name
				}
			}
			rows.Close()
		}
		userNicks := map[int64]string{}
		if rows, qErr := s.db.Query(`SELECT id, nickname FROM users`); qErr == nil {
			for rows.Next() {
				var id int64
				var nick string
				if rows.Scan(&id, &nick) == nil {
					userNicks[id] = nick
				}
			}
			rows.Close()
		}

		// 2. 单次 GROUP BY a.org_id 同时计算全盘 Summary、客户评级分布与机构对比明细
		var sum model.QuarkAccountSummary
		oRows, oErr := s.db.Query(`
			SELECT a.org_id,
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN a.status = 'READY' AND a.review_state = 'PENDING' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.status = 'READY' AND a.review_state = 'APPROVED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.review_state = 'APPROVED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.status = 'REJECTED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.status = 'EXPORTED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.distribute_time <> '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核不通过' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '待审核' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' AND UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = 'S' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' AND UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = 'A' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' AND UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = 'B' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' AND UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = 'C' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' AND UPPER(SUBSTR(TRIM(a.customer_level), 1, 1)) = 'D' THEN 1 ELSE 0 END), 0)
			FROM quark_accounts a
			WHERE `+orgCond+`
			GROUP BY a.org_id
			ORDER BY COUNT(*) DESC`, orgArgs...)
		if oErr != nil {
			log.Printf("[WARN] GetQuarkDashboardAnalytics summary/organizations 查询失败: %v", oErr)
		} else {
			for oRows.Next() {
				var st model.QuarkDashboardOrgStat
				var readyExport, custPending, lvlS, lvlA, lvlB, lvlC, lvlD int
				if oRows.Scan(
					&st.OrgID, &st.Total, &st.PendingReview, &readyExport, &st.Approved,
					&st.Rejected, &st.Exported, &st.Distributed, &st.CustomerApproved, &st.CustomerRejected,
					&custPending, &lvlS, &lvlA, &lvlB, &lvlC, &lvlD,
				) == nil {
					if name, ok := orgNames[st.OrgID]; ok && name != "" {
						st.OrgName = name
					} else {
						st.OrgName = "未知机构"
					}
					st.CustomerSA = lvlS + lvlA
					out.Organizations = append(out.Organizations, st)

					sum.Total += st.Total
					sum.PendingReview += st.PendingReview
					sum.ReadyExport += readyExport
					sum.Exported += st.Exported
					sum.Rejected += st.Rejected
					sum.Distributed += st.Distributed
					sum.CustomerApproved += st.CustomerApproved
					sum.CustomerRejected += st.CustomerRejected
					sum.CustomerPending += custPending

					out.LevelStats["S"] += lvlS
					out.LevelStats["A"] += lvlA
					out.LevelStats["B"] += lvlB
					out.LevelStats["C"] += lvlC
					out.LevelStats["D"] += lvlD
				}
			}
			oRows.Close()
		}
		out.Summary = sum

		// 3. 无 JOIN 单表聚合 Makers，再在内存中与字典映射后按 (org_id, group_id, reporter) 二次归并并取 TOP 100
		type makerKey struct {
			orgID    int64
			groupID  int64
			reporter string
		}
		makerMap := map[makerKey]*model.QuarkDashboardMakerStat{}
		mRows, mErr := s.db.Query(`
			SELECT a.org_id, a.group_id, a.actor_id, TRIM(a.reporter),
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN a.review_state = 'APPROVED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.status = 'REJECTED' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.distribute_time <> '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN a.customer_audit_status = '审核通过' THEN 1 ELSE 0 END), 0)
			FROM quark_accounts a
			WHERE `+orgCond+`
			GROUP BY a.org_id, a.group_id, a.actor_id, TRIM(a.reporter)`, orgArgs...)
		if mErr != nil {
			log.Printf("[WARN] GetQuarkDashboardAnalytics makers 查询失败: %v", mErr)
		} else {
			for mRows.Next() {
				var orgID, groupID, actorID int64
				var rawReporter string
				var tot, app, rej, dist, custApp int
				if mRows.Scan(&orgID, &groupID, &actorID, &rawReporter, &tot, &app, &rej, &dist, &custApp) != nil {
					continue
				}
				rep := rawReporter
				if rep == "" {
					if nick, ok := userNicks[actorID]; ok && nick != "" {
						rep = nick
					} else {
						rep = "未署名"
					}
				}
				k := makerKey{orgID: orgID, groupID: groupID, reporter: rep}
				agg, exists := makerMap[k]
				if !exists {
					agg = &model.QuarkDashboardMakerStat{
						OrgID:     orgID,
						OrgName:   orgNames[orgID],
						GroupName: groupNames[groupID],
						Reporter:  rep,
					}
					makerMap[k] = agg
				}
				agg.Total += tot
				agg.Approved += app
				agg.Rejected += rej
				agg.Distributed += dist
				agg.CustomerApproved += custApp
			}
			mRows.Close()
		}
		if len(makerMap) > 0 {
			makers := make([]model.QuarkDashboardMakerStat, 0, len(makerMap))
			for _, v := range makerMap {
				makers = append(makers, *v)
			}
			sort.Slice(makers, func(i, j int) bool {
				if makers[i].Total != makers[j].Total {
					return makers[i].Total > makers[j].Total
				}
				if makers[i].Approved != makers[j].Approved {
					return makers[i].Approved > makers[j].Approved
				}
				return makers[i].Reporter < makers[j].Reporter
			})
			if len(makers) > 100 {
				makers = makers[:100]
			}
			out.Makers = makers
		}
		return out, nil
	})
	if err != nil {
		return res, err
	}
	if orgScope == 0 {
		extra, err := s.getQuarkGlobalExtraCounts()
		if err != nil {
			return res, err
		}
		res.Summary.DedupKeyCount = extra.DedupKeyCount
		res.Summary.HistoryRowCount = extra.HistoryRowCount
	}
	return cloneQuarkDashboardAnalytics(res), nil
}

// GetQuarkReviewFilterOptions 终审工作台筛选项统计（待审总数、按提交人、按日期，写代际缓存）
func (s *Store) GetQuarkReviewFilterOptions(orgID, groupID int64) (model.QuarkReviewFilterOptions, error) {
	cacheKey := fmt.Sprintf("quark:review_opts:%d:%d", orgID, groupID)
	opts, err := cacheLoadData(s, cacheKey, 1*time.Minute, func() (model.QuarkReviewFilterOptions, error) {
		opts := model.QuarkReviewFilterOptions{}
		conds := []string{"a.status = 'READY'", "a.review_state = 'PENDING'"}
		args := []any{}
		if orgID > 0 {
			conds = append(conds, "a.org_id = ?")
			args = append(args, orgID)
		}
		if groupID > 0 {
			conds = append(conds, "a.group_id = ?")
			args = append(args, groupID)
		}
		where := strings.Join(conds, " AND ")
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_accounts a WHERE `+where, args...).Scan(&opts.Total)

		uRows, err := s.db.Query(`
			SELECT a.actor_id, COALESCE(NULLIF(u.nickname, ''), NULLIF(a.reporter, ''), '系统导入'), COUNT(*)
			FROM quark_accounts a
			LEFT JOIN users u ON u.id = a.actor_id
			WHERE `+where+`
			GROUP BY a.actor_id, COALESCE(NULLIF(u.nickname, ''), NULLIF(a.reporter, ''), '系统导入')
			ORDER BY COUNT(*) DESC`, args...)
		if err == nil {
			for uRows.Next() {
				var item struct {
					ID    int64  `json:"id"`
					Name  string `json:"name"`
					Count int    `json:"count"`
				}
				if uRows.Scan(&item.ID, &item.Name, &item.Count) == nil {
					opts.Users = append(opts.Users, item)
				}
			}
			uRows.Close()
		}

		dateExpr := "strftime('%Y-%m-%d', a.created_at / 1000, 'unixepoch', '+8 hours')"
		if s.isPostgres() {
			dateExpr = "to_char(to_timestamp(a.created_at / 1000.0) AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD')"
		}
		dRows, err := s.db.Query(`
			SELECT `+dateExpr+` AS d, COUNT(*)
			FROM quark_accounts a
			WHERE `+where+`
			GROUP BY d ORDER BY d DESC LIMIT 60`, args...)
		if err == nil {
			for dRows.Next() {
				var item struct {
					Date  string `json:"date"`
					Count int    `json:"count"`
				}
				if dRows.Scan(&item.Date, &item.Count) == nil && item.Date != "" {
					opts.Dates = append(opts.Dates, item)
				}
			}
			dRows.Close()
		}
		return opts, nil
	})
	if err != nil {
		return opts, err
	}
	return cloneQuarkReviewFilterOptions(opts), nil
}

func roundPercent1Decimal(num, den int) float64 {
	if num <= 0 || den <= 0 {
		return 0
	}
	return float64(int(float64(num)*1000/float64(den)+0.5)) / 10
}

// GetQuarkReviewDailyStats 查询指定日期（默认北京时间今日）的终审通过/驳回总数与分机构排行（与日报同口径：按账号当日最后一条终审决策计）
func (s *Store) GetQuarkReviewDailyStats(date string) (model.QuarkReviewDailyStats, error) {
	cst := quarknorm.BeijingLocation()
	trimmed := strings.TrimSpace(date)
	dayStart, err := time.ParseInLocation("2006-01-02", trimmed, cst)
	if trimmed == "" || err != nil {
		now := time.Now().In(cst)
		dayStart = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, cst)
	}
	resolvedDate := dayStart.Format("2006-01-02")
	cacheKey := "quark:review_daily:" + resolvedDate

	stats, err := cacheLoadData(s, cacheKey, 1*time.Minute, func() (model.QuarkReviewDailyStats, error) {
		out := model.QuarkReviewDailyStats{
			Date: resolvedDate,
			Orgs: []model.QuarkReviewDailyOrgStat{},
		}
		startMs := dayStart.UnixMilli()
		endMs := dayStart.Add(24 * time.Hour).UnixMilli()

		orgNames := map[int64]string{}
		if oRows, oErr := s.db.Query(`SELECT id, name FROM quark_orgs`); oErr == nil {
			for oRows.Next() {
				var id int64
				var name string
				if oRows.Scan(&id, &name) == nil {
					orgNames[id] = strings.TrimSpace(name)
				}
			}
			oRows.Close()
		}

		rows, qErr := s.db.Query(`
			SELECT r.account_id, COALESCE(NULLIF(r.org_id, 0), COALESCE(a.org_id, 0)), r.decision, r.note
			FROM quark_account_reviews r
			LEFT JOIN quark_accounts a ON a.id = r.account_id
			WHERE r.created_at >= ? AND r.created_at < ?
			ORDER BY r.account_id ASC, r.id ASC`,
			startMs, endMs,
		)
		if qErr != nil {
			return out, qErr
		}
		defer rows.Close()

		type dailyReviewEvent struct {
			orgID    int64
			decision string
			note     string
		}
		lastByAccount := make(map[int64]dailyReviewEvent)
		for rows.Next() {
			var accID, orgID int64
			var decision, note string
			if scanErr := rows.Scan(&accID, &orgID, &decision, &note); scanErr != nil {
				return out, scanErr
			}
			lastByAccount[accID] = dailyReviewEvent{
				orgID:    orgID,
				decision: strings.ToUpper(strings.TrimSpace(decision)),
				note:     strings.TrimSpace(note),
			}
		}
		if rowErr := rows.Err(); rowErr != nil {
			return out, rowErr
		}

		type orgAgg struct {
			stat    model.QuarkReviewDailyOrgStat
			reasons map[string]int
		}
		aggByOrg := make(map[int64]*orgAgg)
		getAgg := func(orgID int64) *orgAgg {
			if orgID <= 1 {
				orgID = 0
			}
			if existing, ok := aggByOrg[orgID]; ok {
				return existing
			}
			name := orgNames[orgID]
			if orgID == 0 || name == "" {
				if orgID == 0 {
					name = "自营 / 未归属"
				} else {
					name = fmt.Sprintf("机构#%d", orgID)
				}
			}
			item := &orgAgg{
				stat: model.QuarkReviewDailyOrgStat{
					OrgID:      orgID,
					OrgName:    name,
					TopReasons: []model.QuarkReviewReasonCount{},
				},
				reasons: make(map[string]int),
			}
			aggByOrg[orgID] = item
			return item
		}

		for _, ev := range lastByAccount {
			switch ev.decision {
			case "APPROVED":
				out.ApprovedCount++
				getAgg(ev.orgID).stat.Approved++
			case "REJECTED":
				out.RejectedCount++
				agg := getAgg(ev.orgID)
				agg.stat.Rejected++
				if ev.note != "" {
					parts := strings.FieldsFunc(ev.note, func(r rune) bool { return r == '；' || r == ';' })
					for _, p := range parts {
						reason := strings.TrimSpace(p)
						if reason != "" {
							agg.reasons[reason]++
						}
					}
				}
			}
		}
		out.ReviewedCount = out.ApprovedCount + out.RejectedCount

		orgs := make([]model.QuarkReviewDailyOrgStat, 0, len(aggByOrg))
		for _, agg := range aggByOrg {
			st := agg.stat
			st.Total = st.Approved + st.Rejected
			if st.Total == 0 {
				continue
			}
			st.ApproveRate = roundPercent1Decimal(st.Approved, st.Total)
			st.RejectRate = roundPercent1Decimal(st.Rejected, st.Total)
			st.RejectShare = roundPercent1Decimal(st.Rejected, out.RejectedCount)
			st.ApproveShare = roundPercent1Decimal(st.Approved, out.ApprovedCount)
			if len(agg.reasons) > 0 {
				reasons := make([]model.QuarkReviewReasonCount, 0, len(agg.reasons))
				for r, c := range agg.reasons {
					reasons = append(reasons, model.QuarkReviewReasonCount{Reason: r, Count: c})
				}
				sort.Slice(reasons, func(i, j int) bool {
					if reasons[i].Count != reasons[j].Count {
						return reasons[i].Count > reasons[j].Count
					}
					return reasons[i].Reason < reasons[j].Reason
				})
				if len(reasons) > 3 {
					reasons = reasons[:3]
				}
				st.TopReasons = reasons
			}
			orgs = append(orgs, st)
		}

		sort.Slice(orgs, func(i, j int) bool {
			if orgs[i].Rejected != orgs[j].Rejected {
				return orgs[i].Rejected > orgs[j].Rejected
			}
			if orgs[i].Approved != orgs[j].Approved {
				return orgs[i].Approved > orgs[j].Approved
			}
			return orgs[i].OrgID < orgs[j].OrgID
		})
		out.Orgs = orgs
		if len(orgs) > 0 && orgs[0].Rejected > 0 {
			topRej := cloneQuarkReviewDailyOrgStat(orgs[0])
			out.TopRejectedOrg = &topRej
		}

		var bestApp *model.QuarkReviewDailyOrgStat
		for i := range orgs {
			if orgs[i].Approved <= 0 {
				continue
			}
			if bestApp == nil ||
				orgs[i].Approved > bestApp.Approved ||
				(orgs[i].Approved == bestApp.Approved && orgs[i].Total > bestApp.Total) ||
				(orgs[i].Approved == bestApp.Approved && orgs[i].Total == bestApp.Total && orgs[i].OrgID < bestApp.OrgID) {
				cp := cloneQuarkReviewDailyOrgStat(orgs[i])
				bestApp = &cp
			}
		}
		out.TopApprovedOrg = bestApp
		return out, nil
	})
	if err != nil {
		return stats, err
	}
	return cloneQuarkReviewDailyStats(stats), nil
}

// UpdateQuarkAccountOrg 修改提报账号所属合作机构（及可选小组），并同步维护关联审核/修正记录的机构归属。
func (s *Store) UpdateQuarkAccountOrg(accountID, targetOrgID int64, groupID *int64) (string, string, error) {
	if accountID <= 0 || targetOrgID <= 1 {
		return "", "", errors.New("请选择有效的合作供应商机构")
	}
	targetOrg, err := s.GetOrgByID(targetOrgID)
	if err != nil || targetOrg == nil || targetOrg.Kind != "SUPPLIER" || !targetOrg.HasProject("quark_account") {
		return "", "", errors.New("目标合作机构不存在或未签约夸克引入业务")
	}
	if !targetOrg.Active {
		return "", "", errors.New("目标合作机构已停用，请选择启用中的机构")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()

	var curOrgID, curGroupID int64
	var prevOrgName string
	if err := tx.QueryRow(`
		SELECT a.org_id, a.group_id, COALESCE(o.name, '')
		FROM quark_accounts a
		LEFT JOIN quark_orgs o ON o.id = a.org_id
		WHERE a.id = ?`, accountID).Scan(&curOrgID, &curGroupID, &prevOrgName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", errors.New("提报账号不存在")
		}
		return "", "", err
	}

	nextGroupID := int64(0)
	if groupID != nil {
		if *groupID > 0 {
			var grpMatch int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM quark_groups WHERE id = ? AND org_id = ?`, *groupID, targetOrgID).Scan(&grpMatch); err != nil {
				return "", "", err
			}
			if grpMatch == 0 {
				return "", "", errors.New("所选小组不属于目标合作机构")
			}
			nextGroupID = *groupID
		}
	} else if curOrgID == targetOrgID {
		nextGroupID = curGroupID
	}

	if _, err := tx.Exec(`UPDATE quark_accounts SET org_id = ?, group_id = ? WHERE id = ?`, targetOrgID, nextGroupID, accountID); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(`UPDATE quark_account_reviews SET org_id = ? WHERE account_id = ?`, targetOrgID, accountID); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(`UPDATE quark_customer_edits SET org_id = ? WHERE account_id = ?`, targetOrgID, accountID); err != nil {
		return "", "", err
	}
	if err := tx.Commit(); err != nil {
		return "", "", err
	}
	return prevOrgName, targetOrg.Name, nil
}
