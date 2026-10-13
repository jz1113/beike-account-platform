package backfill

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

// summaryCol 是汇总表里一个字段的列号。-1 表示这张表没有该列。
type summaryCol struct {
	submit, nickname, accountID, homepage, fans, reporter   int
	category, works, internal, internalDate, internalRemark int
	upload, audit, customerRemark, level, sync              int
	// placeholderFans 为真时，粉丝量 1019 和 1091 视为占位值，不换算人数。
	placeholderFans bool
	// retrialRejected 为真时，「待复审」按客户审核不通过处理。
	retrialRejected bool
	headers         map[int]string
}

func summarySheet(name string) (summaryCol, bool) {
	return sheetSpec("", name)
}

func sheetSpec(layout, name string) (summaryCol, bool) {
	if layout == "sibaier-dy" {
		if name != "抖音账号提报表" {
			return summaryCol{}, false
		}
		return summaryCol{
			submit: -1, nickname: 0, accountID: 1, homepage: 2, category: 3, fans: 4, reporter: 5,
			upload: 7, audit: 8, customerRemark: 9, level: 10, sync: 11,
			internal: -1, internalDate: -1, internalRemark: -1, works: -1,
			retrialRejected: true,
			headers: map[int]string{
				0: "账号昵称", 1: "账号id", 2: "主页链接", 3: "类目", 4: "粉丝数", 5: "提报人",
				7: "上传日期", 8: "后台审核", 9: "备注", 10: "账号等级", 11: "同步等级时间",
			},
		}, true
	}
	switch name {
	case "小红书意向提报", "抖音意向提报":
		return summaryCol{
			submit: 0, nickname: 1, accountID: 2, homepage: 3, fans: 4, reporter: 5,
			internal: 6, internalDate: 7, internalRemark: 8,
			upload: 9, audit: 10, customerRemark: 11, level: 12, sync: 13,
			category: -1, works: -1,
			headers: map[int]string{
				0: "提报日期", 1: "账号昵称", 2: "账号id", 3: "主页链接", 4: "粉丝总数", 5: "提报人",
				6: "贝壳内审", 7: "初审日期", 8: "备注", 9: "上传日期", 10: "后台审核", 11: "备注",
				12: "账号等级", 13: "同步等级时间",
			},
		}, true
	case "小红书账号提报表", "抖音账号提报表":
		return summaryCol{
			submit: 0, nickname: 1, accountID: 2, homepage: 3, category: 4, fans: 5, reporter: 6,
			upload: 9, audit: 10, customerRemark: 11, level: 12, sync: 13,
			internal: -1, internalDate: -1, internalRemark: -1, works: -1,
			headers: map[int]string{
				0: "提报日期", 1: "账号昵称", 2: "账号id", 3: "主页链接", 4: "类目", 5: "粉丝量", 6: "提报人",
				9: "上传日期", 10: "后台审核", 11: "备注", 12: "账号等级", 13: "同步等级时间",
			},
		}, true
	case "小红书已建联，未审核名单":
		return summaryCol{
			submit: 0, reporter: 1, nickname: 2, accountID: 3, homepage: 4, works: 5, fans: 7,
			internal: 8, internalDate: 9, internalRemark: 10,
			audit: 12, customerRemark: 13, level: 14, sync: 15, upload: 16,
			category: -1,
			headers: map[int]string{
				0: "时间", 1: "归属人", 2: "账号名称", 3: "小红书ID", 4: "小红书主页链接", 5: "笔记数",
				7: "粉丝总数", 8: "贝壳内审", 9: "初审日期", 10: "备注",
				12: "后台审核", 13: "备注", 14: "等级", 16: "上传日期",
			},
		}, true
	case "抖音已建联，未审核名单":
		return summaryCol{
			submit: 0, reporter: 1, nickname: 2, accountID: 3, homepage: 4, category: 5, works: 6, fans: 8,
			audit: 10, customerRemark: 11, level: 12, upload: 13, sync: 15,
			internal: -1, internalDate: -1, internalRemark: -1,
			headers: map[int]string{
				0: "提报日期", 1: "归属人", 2: "抖音昵称", 3: "抖音ID", 4: "抖音主页链接", 5: "类型", 6: "作品数",
				8: "粉丝总数", 10: "审核情况", 11: "备注", 12: "等级", 13: "上传日期",
			},
		}, true
	case "抖音意向提报表", "小红书意向提报表":
		return summaryCol{
			submit: 0, nickname: 1, accountID: 2, homepage: 3, fans: 4, category: 5, reporter: 6,
			internal: 8, internalDate: 9, internalRemark: 10,
			upload: 11, audit: 12, customerRemark: 13, level: 14, sync: 15,
			works: -1, placeholderFans: true,
			headers: map[int]string{
				0: "提报日期", 1: "账号昵称", 2: "账号id", 3: "主页链接", 4: "粉丝量", 5: "类目", 6: "提报人",
				7: "沟通截图", 8: "贝壳内审", 9: "初审日期", 10: "备注", 11: "上传日期", 12: "后台审核", 13: "备注",
				14: "账号等级", 15: "同步等级时间",
			},
		}, true
	case "小红书提报表", "抖音提报表":
		return summaryCol{
			submit: 0, nickname: 1, accountID: 2, homepage: 3, fans: 4, reporter: 5,
			upload: 7, audit: 8, customerRemark: 9, level: 10, sync: 11,
			category: -1, works: -1, internal: -1, internalDate: -1, internalRemark: -1,
			placeholderFans: true,
			headers: map[int]string{
				0: "提报日期", 1: "账号昵称", 2: "账号id", 3: "主页链接", 4: "粉丝量", 5: "提报人",
				6: "备注", 7: "上传日期", 8: "后台审核", 9: "备注", 10: "账号等级", 11: "同步等级时间",
			},
		}, true
	default:
		return summaryCol{}, false
	}
}

var summarySheetOrder = []string{
	"小红书意向提报", "抖音意向提报", "小红书账号提报表", "抖音账号提报表", "小红书已建联，未审核名单", "抖音已建联，未审核名单",
}

var yuanSheetOrder = []string{
	"抖音意向提报表", "小红书意向提报表", "小红书提报表", "抖音提报表",
}

func summaryOrder(layout string) ([]string, error) {
	switch layout {
	case "summary":
		return summarySheetOrder, nil
	case "yuan":
		return yuanSheetOrder, nil
	case "sibaier-dy":
		return []string{"抖音账号提报表"}, nil
	default:
		return nil, fmt.Errorf("未知汇总表布局 %s", layout)
	}
}

// ParseSummary 读取多工作表汇总表。layout 为 summary 或 yuan。today 是提报日期的上限（北京时间的日期）。
func ParseSummary(path string, today time.Time, layout string) ([]Row, Shape, error) {
	order, err := summaryOrder(layout)
	if err != nil {
		return nil, Shape{}, err
	}
	today = beijingDate(today)
	path, cleanup, err := slimWorkbook(path)
	if err != nil {
		return nil, Shape{}, err
	}
	if cleanup != nil {
		defer cleanup()
	}
	f, err := excelize.OpenFile(path, excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 256 << 20})
	if err != nil {
		return nil, Shape{}, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != len(order) {
		return nil, Shape{}, fmt.Errorf("汇总表应有 %d 个工作表，实际 %d 个", len(order), len(sheets))
	}
	for i, name := range order {
		if sheets[i] != name {
			return nil, Shape{}, fmt.Errorf("第 %d 个工作表应为 %s，实际是 %s", i+1, name, sheets[i])
		}
	}
	out := []Row{}
	global := 0
	for _, name := range sheets {
		spec, ok := sheetSpec(layout, name)
		if !ok {
			return nil, Shape{}, fmt.Errorf("工作表 %s 不属于布局 %s", name, layout)
		}
		rows, err := f.Rows(name)
		if err != nil {
			return nil, Shape{}, err
		}
		if !rows.Next() {
			rows.Close()
			return nil, Shape{}, fmt.Errorf("工作表 %s 为空", name)
		}
		header, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, Shape{}, err
		}
		if err = assertSummaryHeader(name, header, spec.headers); err != nil {
			rows.Close()
			return nil, Shape{}, err
		}
		excelRow := 1
		for rows.Next() {
			excelRow++
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil {
				rows.Close()
				return nil, Shape{}, err
			}
			if rowEmpty(cols) {
				continue
			}
			global++
			if global > maxLedgerRows {
				rows.Close()
				return nil, Shape{}, fmt.Errorf("超过单批 %d 行限制", maxLedgerRows)
			}
			row := parseSummaryRow(global, excelRow, name, cols, today, spec)
			out = append(out, row)
		}
		if err = rows.Error(); err != nil {
			rows.Close()
			return nil, Shape{}, err
		}
		rows.Close()
	}
	if len(out) == 0 {
		return nil, Shape{}, errors.New("汇总表中没有可导入的数据行")
	}
	applyFileDedup(out)
	return out, Shape{Summary: true}, nil
}

func assertSummaryHeader(sheet string, header []string, want map[int]string) error {
	for idx, name := range want {
		got := ""
		if idx < len(header) {
			got = strings.TrimSpace(header[idx])
		}
		if got != name {
			return fmt.Errorf("工作表 %s 第 %d 列应为 %s，实际是 %s", sheet, idx+1, name, got)
		}
	}
	return nil
}

func parseSummaryRow(no, excelRow int, sheet string, cols []string, today time.Time, spec summaryCol) Row {
	rawSubmit := colText(cols, spec.submit)
	nickname := clipCell(colText(cols, spec.nickname))
	accountID := cleanAccountID(colText(cols, spec.accountID))
	homepageRaw := clipCell(colText(cols, spec.homepage))
	fansRaw := colText(cols, spec.fans)
	fansForCount := fansRaw
	if spec.placeholderFans && placeholderFollower(fansRaw) {
		fansForCount = ""
	}
	reporter := clipCell(colText(cols, spec.reporter))
	category := cleanCategory(clipCell(colText(cols, spec.category)))
	works := colText(cols, spec.works)
	internalRaw := colText(cols, spec.internal)
	internalDateRaw := colText(cols, spec.internalDate)
	internalRemark := clipCell(colText(cols, spec.internalRemark))
	uploadRaw := colText(cols, spec.upload)
	auditRaw := colText(cols, spec.audit)
	customerRemark := clipCell(colText(cols, spec.customerRemark))
	levelRaw := cell(cols, spec.level)
	syncRaw := colText(cols, spec.sync)

	row := Row{
		No: no, Sheet: sheet, SheetRow: excelRow, Platform: sheetPlatform(sheet),
		Nickname: nickname, AccountID: accountID, Homepage: homepageRaw, Reporter: reporter,
		Category: category, Works: works, FansRaw: fansRaw, Outcome: outcomeAccepted,
	}
	reasons := []string{}
	submit, submitOK, submitAmb, submitReason := summarySubmit(rawSubmit, uploadRaw, internalDateRaw, today)
	row.SubmitDate, row.SubmitOK, row.AmbiguousDate = submit, submitOK, submitAmb
	if !submitOK && (uploadRaw == "/" || auditRaw != "") {
		row.SubmitDate = time.Date(2026, 1, 1, 0, 0, 0, 0, platform.Beijing)
		row.SubmitOK = true
		row.Undated = true
		submitReason = ""
	}
	if submitReason != "" {
		reasons = append(reasons, submitReason)
	}
	uploadReason, uploadAmb := applySummaryUpload(&row, uploadRaw, auditRaw, today)
	if uploadAmb {
		row.AmbiguousDate = true
	}
	if uploadReason != "" {
		reasons = append(reasons, uploadReason)
	}
	if nickname == "" && accountID != "" {
		nickname = accountID
		row.Nickname = nickname
	}
	if nickname == "" {
		reasons = append(reasons, "账号昵称不能为空")
	}
	if accountID == "" {
		reasons = append(reasons, "账号 ID 不能为空")
	} else if len(accountID) > 128 || strings.IndexFunc(accountID, unicode.IsSpace) >= 0 {
		reasons = append(reasons, "账号 ID 过长或包含空白")
	}
	row.Followers = parseFollowers(fansForCount)
	assignSummaryPlatform(&row, repairHomepage(homepageRaw), sheetPlatform(sheet), internalRaw == "不通过")
	if row.Platform != "抖音" && row.Platform != "小红书" {
		reasons = append(reasons, "平台必须是抖音或小红书")
	}
	if row.URLKey == "" && !row.BrokenKept {
		reasons = append(reasons, "主页链接无效")
	}
	if utf8.RuneCountInString(reporter) > 50 {
		reasons = append(reasons, "提报人不能超过 50 字")
	}
	auditNorm, auditKnown := normalizeSummaryAudit(auditRaw)
	if spec.retrialRejected && auditRaw == "待复审" {
		auditNorm = "不通过"
		if customerRemark == "" {
			customerRemark = "系统审核不通过"
		}
	}
	if auditRaw != "" && !auditKnown {
		reasons = append(reasons, "后台审核无法识别："+auditRaw)
	}
	switch internalRaw {
	case "", "通过", "不通过", "/":
	default:
		reasons = append(reasons, "贝壳内审无法识别："+internalRaw)
	}
	syncAmb := false
	if row.UploadOK && (auditNorm == "通过" || auditNorm == "不通过") {
		var atOK bool
		row.CustomerAudit, row.CustomerLevel, row.CustomerReason, row.DistributeAt, atOK = customerFields(auditNorm, customerRemark, levelRaw, syncRaw, row.UploadDate)
		row.DistributeOK = atOK
		if _, ok, amb := parseSummaryDate(syncRaw); ok && amb {
			syncAmb = true
		}
	}
	if syncAmb {
		row.AmbiguousDate = true
	}
	if row.CustomerAudit == "" && internalRaw == "不通过" {
		row.InternalRejected = true
		row.RejectReason = internalRemark
		if row.RejectReason == "" {
			row.RejectReason = "不符合准入标准"
		}
	}
	switch {
	case row.CustomerAudit != "":
		row.DedupRank = 1
	case row.Delivered():
		row.DedupRank = 2
	default:
		row.DedupRank = 3
	}
	if len(reasons) > 0 {
		row.Outcome = outcomeRejected
		row.Reason = strings.Join(reasons, "；")
		row.BrokenKept = false
		row.InternalRejected = false
	}
	shownSubmit := rawSubmit
	if shownSubmit == "" && row.SubmitOK {
		shownSubmit = row.SubmitDate.Format("2006.1.2")
	}
	row.Raw = []string{
		shownSubmit, nickname, accountID, homepageRaw, fansRaw, works, "", reporter,
		row.Platform, internalRemark, uploadRaw, auditRaw, customerRemark, strings.TrimSpace(levelRaw), syncRaw,
	}
	return row
}

func summarySubmit(raw, upload, internal string, today time.Time) (time.Time, bool, bool, string) {
	if strings.TrimSpace(raw) != "" {
		t, ok, amb := parseSummaryDate(raw)
		if !ok {
			return time.Time{}, false, false, "提报日期无法识别：" + strings.TrimSpace(raw)
		}
		if !summaryDateAllowed(t, today) {
			return t, true, amb, "提报日期超出 2026-01-01 至今天的范围"
		}
		return t, true, amb, ""
	}
	if t, ok, amb := parseSummaryDate(upload); ok {
		if !summaryDateAllowed(t, today) {
			return t, true, amb, "提报日期超出 2026-01-01 至今天的范围"
		}
		return t, true, amb, ""
	}
	if t, ok, amb := parseSummaryDate(internal); ok {
		if !summaryDateAllowed(t, today) {
			return t, true, amb, "提报日期超出 2026-01-01 至今天的范围"
		}
		return t, true, amb, ""
	}
	return time.Time{}, false, false, "提报日期无法识别"
}

func applySummaryUpload(row *Row, upload, audit string, today time.Time) (string, bool) {
	switch strings.TrimSpace(upload) {
	case "", "未审核":
		if strings.TrimSpace(audit) == "" {
			return "", false
		}
		if !row.SubmitOK || !summaryDateAllowed(row.SubmitDate, today) {
			return "有客户审核结果，但没有可作交付日期的提报日期", false
		}
		row.UploadDate, row.UploadOK = row.SubmitDate, true
		return "", false
	case "/":
		if !row.SubmitOK || !summaryDateAllowed(row.SubmitDate, today) {
			return "上传日期为 /，但提报日期不能作为交付日期", false
		}
		row.UploadDate, row.UploadOK = row.SubmitDate, true
		row.SlashAsSubmit = true
		return "", false
	default:
		t, ok, amb := parseSummaryDate(upload)
		if !ok {
			return "上传日期无法识别：" + strings.TrimSpace(upload), false
		}
		if !summaryDateAllowed(t, today) {
			return "上传日期超出 2026-01-01 至今天的范围", amb
		}
		row.UploadDate, row.UploadOK = t, true
		return "", amb
	}
}

func normalizeSummaryAudit(raw string) (string, bool) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", true
	case "通过", "已通过":
		return "通过", true
	case "不通过", "未通过", "审核不通过":
		return "不通过", true
	case "待审核", "待复审", "授权中", "授权成功", "锁定":
		return "", true
	default:
		return "", false
	}
}

func assignSummaryPlatform(row *Row, homepage, sheetPlat string, keepBroken bool) {
	home, key, site, pgy, broken := resolveHomepage(homepage, sheetPlat, row.UploadOK || keepBroken)
	row.Homepage, row.URLKey, row.Pgy, row.BrokenKept = home, key, pgy, broken
	switch {
	case site != "":
		if sheetPlat != "" && sheetPlat != site {
			row.PlatformFromLink = true
		}
		row.Platform = site
		row.PlatformSource = platformSourceLink
	case broken:
		row.Platform = sheetPlat
		row.PlatformSource = platformSourceSheet
	default:
		row.Platform = sheetPlat
		if sheetPlat != "" {
			row.PlatformSource = platformSourceSheet
		}
	}
}

func summaryDateAllowed(t, today time.Time) bool {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, platform.Beijing)
	return !t.Before(start) && !t.After(today)
}

func colText(cols []string, i int) string {
	return strings.TrimSpace(cell(cols, i))
}

func clipCell(s string) string {
	if len(s) <= 8000 {
		return s
	}
	for len(s) > 8000 {
		_, size := utf8.DecodeLastRuneInString(s)
		if size <= 0 {
			break
		}
		s = s[:len(s)-size]
	}
	return s
}

func cleanCategory(raw string) string {
	if raw == "" || raw == "#N/A" {
		return ""
	}
	return raw
}

func cleanAccountID(raw string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, raw)
	if strings.HasSuffix(s, ".0") {
		body := strings.TrimSuffix(s, ".0")
		if body != "" && strings.IndexFunc(body, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			return body
		}
	}
	return s
}

func repairHomepage(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "://")
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	return s
}

var (
	spacedZeroDay = regexp.MustCompile(`^(\d{1,2})\.(\d)\s+0$`)
	summaryDateAt = regexp.MustCompile(`^(\d{4}[./-]\d{1,2}[./-]\d{1,2}|\d{1,2}\.\d{1,2})`)
)

func cleanLedgerDate(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "，", ".")
	s = strings.ReplaceAll(s, "．", ".")
	if m := spacedZeroDay.FindStringSubmatch(s); m != nil {
		return m[1] + "." + m[2] + "0"
	}
	compact := strings.ReplaceAll(s, " ", "")
	if i := strings.Index(compact, "."); i > 0 && strings.Count(compact, ".") == 1 {
		frac := compact[i+1:]
		if len(frac) > 2 && strings.IndexFunc(frac, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			if f, err := strconv.ParseFloat(compact, 64); err == nil && f > 0 && f < 32 {
				compact = strconv.FormatFloat(f, 'f', -1, 64)
			}
		}
	}
	if head, ok := dateHead(compact); ok && head == strings.TrimRight(compact, ".") {
		return head
	}
	if head, ok := dateHead(s); ok {
		return head
	}
	if head, ok := dateHead(compact); ok {
		return head
	}
	return strings.TrimRight(compact, ".")
}

func dateHead(s string) (string, bool) {
	m := summaryDateAt.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	head := strings.TrimRight(m[1], ".")
	rest := strings.TrimPrefix(s, m[1])
	if rest == "" {
		return head, true
	}
	if rest[0] == '.' || (rest[0] >= '0' && rest[0] <= '9') {
		return "", false
	}
	return head, true
}

func parseSummaryDate(raw string) (time.Time, bool, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" || s == "未审核" {
		return time.Time{}, false, false
	}
	cleaned := cleanLedgerDate(s)
	if expanded, ok := expandCompactMonthDay(cleaned); ok {
		cleaned = expanded
	}
	t, ok := parseLedgerDate(cleaned, true)
	if !ok {
		return time.Time{}, false, false
	}
	return t, true, singleDigitDay(cleaned)
}

// expandCompactMonthDay 把 320 看成 3 月 20 日、1012 看成 10 月 12 日。
// 五位及以上的数字仍按 Excel 日期序列处理。
func expandCompactMonthDay(raw string) (string, bool) {
	if raw == "" || strings.IndexFunc(raw, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return "", false
	}
	var month, day int
	switch len(raw) {
	case 3:
		month = int(raw[0] - '0')
		day, _ = strconv.Atoi(raw[1:])
	case 4:
		month, _ = strconv.Atoi(raw[:2])
		day, _ = strconv.Atoi(raw[2:])
	default:
		return "", false
	}
	if _, ok := civilDate(2026, month, day); !ok {
		return "", false
	}
	return fmt.Sprintf("%d.%d", month, day), true
}

func singleDigitDay(raw string) bool {
	parts := strings.Split(raw, ".")
	if len(parts) != 2 || len(parts[1]) != 1 {
		return false
	}
	return parts[1][0] >= '0' && parts[1][0] <= '9'
}
