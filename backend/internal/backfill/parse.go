// Package backfill 把机构台账回填成已有的导入批次、账号和查重键。
//
// 台账可以是 13 列（含平台），也可以是 12 列（无平台，平台由主页或工作表名推断）。
// 这是一次性服务器端工具，不走页面上传。已提报给客户、且查重键仍属于历史导入的行，
// 会把查重键的归属转到本机构（捞回）。尚未提报、但已经在查重库里的行按重复处理，不建账号。
// 予安汇总表例外：未提报、未被内审驳回、且能从历史库捞回的行，按上传日期「/」视为已提报后再捞回。
package backfill

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"beike/internal/importjob"
	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

const (
	outcomeAccepted  = "ACCEPTED"
	outcomeRejected  = "REJECTED"
	outcomeDuplicate = "DUPLICATE"

	customerApproved = "审核通过"
	customerRejected = "审核不通过"

	maxLedgerRows = 300000

	platformSourceColumn = "column"
	platformSourceLink   = "link"
	platformSourceSheet  = "sheet"
)

// 两种台账表头。比对前会去掉首尾空白，因此「 账号等级」也能通过。
// 「备注」出现两次：第一次是提报备注，第二次是客户审核原因。
var (
	ledgerHeaders13 = []string{
		"提报日期", "平台", "账号昵称", "账号id", "主页链接", "粉丝量", "提报人", "备注",
		"上传日期", "后台审核", "备注", "账号等级", "同步等级时间",
	}
	ledgerHeaders12 = []string{
		"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "提报人", "备注",
		"上传日期", "后台审核", "备注", "账号等级", "同步等级时间",
	}
)

// Shape 描述这份台账用的是哪一种表头。
type Shape struct {
	Columns int
	Summary bool
}

// ledgerLayout 按表头名称定位列。platform 为 -1 表示表里没有平台列。
type ledgerLayout struct {
	columns        int
	submit         int
	platform       int
	nickname       int
	accountID      int
	homepage       int
	fans           int
	reporter       int
	remark         int
	upload         int
	audit          int
	customerRemark int
	level          int
	sync           int
}

var (
	followerNumber = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
	pgyHomepage    = regexp.MustCompile(`(?i)^https://pgy\.xiaohongshu\.com/solar/pre-trade/blogger-detail/([0-9a-f]{24})(?:[/?#].*)?$`)
	levelSet       = map[string]bool{"S": true, "A": true, "B": true, "C": true, "D": true}
)

// Row 是解析并完成文件内查重后的一行。库内查重在写入事务里补上。
type Row struct {
	No            int
	Raw           []string
	SubmitDate    time.Time
	SubmitOK      bool
	UploadDate    time.Time
	UploadOK      bool
	PendingReview bool

	Platform  string
	Nickname  string
	AccountID string
	Homepage  string
	URLKey    string
	Reporter  string
	// PlatformFromLink 表示表格里的平台和主页不一致，已按主页更正。
	PlatformFromLink bool
	// PlatformSource 是最终平台的来源：column、link 或 sheet。
	PlatformSource string
	// SlashAsSubmit 表示上传日期写的是 /，交付日期改用提报日期。
	SlashAsSubmit bool
	// BlankReclaimed 表示原本没有上传日期，因能从历史库捞回而按 / 计为已提报。
	BlankReclaimed bool
	Followers      *int64
	FansRaw        string
	Pgy            bool
	BrokenKept     bool

	CustomerAudit  string
	CustomerLevel  string
	CustomerReason string
	DistributeAt   time.Time
	DistributeOK   bool

	// 汇总表才使用的字段。单表台账保持零值，去重和状态都走原规则。
	Sheet            string
	SheetRow         int
	Category         string
	Works            string
	DedupRank        int
	InternalRejected bool
	RejectReason     string
	AmbiguousDate    bool
	Undated          bool
	BlockOrgs        []string

	Outcome string
	Reason  string

	// Reclaim 是本行要转走的历史查重键，只在已提报且键属于历史导入时填。
	Reclaim []ExistingKey
}

// Submitted 表示这一行已经提报给客户。终审不通过的行也可以是已提报，用来决定能否捞回。
func (r Row) Submitted() bool { return r.UploadOK }

// Delivered 表示这一行要写入交付批次。终审不通过只占查重，不进入交付。
func (r Row) Delivered() bool { return r.UploadOK && !r.InternalRejected }

func (r Row) dayKey() string {
	if !r.SubmitOK {
		return ""
	}
	return r.SubmitDate.Format(platform.DateLayout)
}

func (r Row) uploadKey() string {
	if !r.UploadOK {
		return ""
	}
	return r.UploadDate.Format(platform.DateLayout)
}

// ExistingKey 是库里已经占用的一条查重键。
type ExistingKey struct {
	Platform    string
	Kind        string
	Key         string
	SourceRowID int64
	ImportKind  string
	LiveAccount bool
}

// ParseFile 读取台账。today 用于判断提报日期是否落在允许范围内（北京时间的日期）。
func ParseFile(path string, today time.Time) ([]Row, Shape, error) {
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
	sheet, err := singleVisibleSheet(f)
	if err != nil {
		return nil, Shape{}, err
	}
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, Shape{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, Shape{}, errors.New("工作簿为空")
	}
	header, err := rows.Columns()
	if err != nil {
		return nil, Shape{}, err
	}
	layout, err := matchHeader(header)
	if err != nil {
		return nil, Shape{}, err
	}
	sheetPlat := sheetPlatform(sheet)
	out := []Row{}
	rowNo := 1
	for rows.Next() {
		rowNo++
		cols, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, Shape{}, err
		}
		if rowEmpty(cols) {
			continue
		}
		if len(out) >= maxLedgerRows {
			return nil, Shape{}, fmt.Errorf("超过单批 %d 行限制", maxLedgerRows)
		}
		out = append(out, parseRow(rowNo, cols, today, layout, sheetPlat))
	}
	if err = rows.Error(); err != nil {
		return nil, Shape{}, err
	}
	if len(out) == 0 {
		return nil, Shape{}, errors.New("台账中没有可导入的数据行")
	}
	applyFileDedup(out)
	return out, Shape{Columns: layout.columns}, nil
}

func matchHeader(header []string) (ledgerLayout, error) {
	got := make([]string, 0, len(header))
	for _, name := range header {
		got = append(got, strings.TrimSpace(name))
	}
	for len(got) > 0 && got[len(got)-1] == "" {
		got = got[:len(got)-1]
	}
	if layout, ok := layoutFrom(got, ledgerHeaders12); ok {
		return layout, nil
	}
	if layout, ok := layoutFrom(got, ledgerHeaders13); ok {
		return layout, nil
	}
	return ledgerLayout{}, errors.New("表头须与 12 列（无平台）或 13 列（含平台）台账一致")
}

func layoutFrom(got, want []string) (ledgerLayout, bool) {
	if len(got) != len(want) {
		return ledgerLayout{}, false
	}
	for i, name := range want {
		if got[i] != name {
			return ledgerLayout{}, false
		}
	}
	at := map[string][]int{}
	for i, name := range want {
		at[name] = append(at[name], i)
	}
	layout := ledgerLayout{
		columns: len(want), submit: at["提报日期"][0], platform: -1,
		nickname: at["账号昵称"][0], accountID: at["账号id"][0], homepage: at["主页链接"][0],
		fans: at["粉丝量"][0], reporter: at["提报人"][0], remark: at["备注"][0],
		upload: at["上传日期"][0], audit: at["后台审核"][0], customerRemark: at["备注"][1],
		level: at["账号等级"][0], sync: at["同步等级时间"][0],
	}
	if indexes, ok := at["平台"]; ok {
		layout.platform = indexes[0]
	}
	return layout, true
}

func sheetPlatform(name string) string {
	hasXHS := strings.Contains(name, "小红书")
	hasDY := strings.Contains(name, "抖音")
	switch {
	case hasXHS && !hasDY:
		return "小红书"
	case hasDY && !hasXHS:
		return "抖音"
	default:
		return ""
	}
}

func singleVisibleSheet(f *excelize.File) (string, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return "", errors.New("请仅保留一张数据工作表")
	}
	visible := []string{}
	for _, name := range sheets {
		ok, err := f.GetSheetVisible(name)
		if err != nil {
			return "", err
		}
		if ok {
			visible = append(visible, name)
		}
	}
	if len(visible) != 1 || visible[0] != sheets[0] {
		return "", errors.New("请使用台账的首个工作表，且只保留一张可见工作表")
	}
	return visible[0], nil
}

func rowEmpty(cols []string) bool {
	for _, c := range cols {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func cell(cols []string, i int) string {
	if i < 0 || i >= len(cols) {
		return ""
	}
	return cols[i]
}

func parseRow(rowNo int, cols []string, today time.Time, layout ledgerLayout, sheetPlat string) Row {
	for len(cols) < layout.columns {
		cols = append(cols, "")
	}
	rawSubmit := strings.TrimSpace(cell(cols, layout.submit))
	platformName := ""
	if layout.platform >= 0 {
		platformName = strings.TrimSpace(cell(cols, layout.platform))
	}
	nickname := strings.TrimSpace(cell(cols, layout.nickname))
	accountID := strings.TrimSpace(cell(cols, layout.accountID))
	homepageRaw := strings.TrimSpace(cell(cols, layout.homepage))
	fansRaw := strings.TrimSpace(cell(cols, layout.fans))
	reporter := strings.TrimSpace(cell(cols, layout.reporter))
	remark := strings.TrimSpace(cell(cols, layout.remark))
	uploadRaw := strings.TrimSpace(cell(cols, layout.upload))
	auditRaw := strings.TrimSpace(cell(cols, layout.audit))
	customerRemark := strings.TrimSpace(cell(cols, layout.customerRemark))
	levelRaw := cell(cols, layout.level)
	syncRaw := strings.TrimSpace(cell(cols, layout.sync))

	row := Row{
		No: rowNo, Platform: platformName, Nickname: nickname, AccountID: accountID,
		Homepage: homepageRaw, Reporter: reporter, FansRaw: fansRaw, Outcome: outcomeAccepted,
	}
	reasons := []string{}
	for _, c := range cols {
		if len(c) > 8000 {
			reasons = append(reasons, "单元格超过 8000 字节限制")
			break
		}
	}
	if len(cols) > layout.columns {
		for _, extra := range cols[layout.columns:] {
			if strings.TrimSpace(extra) != "" {
				reasons = append(reasons, "存在模板外数据列")
				break
			}
		}
	}
	submit, ok := parseLedgerDate(rawSubmit, true)
	row.SubmitDate, row.SubmitOK = submit, ok
	if !ok {
		reasons = append(reasons, "提报日期无法识别")
	} else if !dateAllowed(submit, today) {
		reasons = append(reasons, "提报日期超出 2026-09-01 至今天的范围")
	}
	switch uploadRaw {
	case "", "未审核":
		row.PendingReview = true
	case "/":
		switch auditRaw {
		case "通过", "不通过", "审核不通过", "待审核":
			if row.SubmitOK && dateAllowed(row.SubmitDate, today) {
				row.UploadDate, row.UploadOK = row.SubmitDate, true
				row.SlashAsSubmit = true
			} else {
				reasons = append(reasons, "上传日期为 /，但提报日期不能作为交付日期")
			}
		case "":
			reasons = append(reasons, "上传日期为 /，但后台审核为空")
		default:
			reasons = append(reasons, "上传日期无法识别")
		}
	default:
		if upload, ok := parseLedgerDate(uploadRaw, true); ok && dateAllowed(upload, today) {
			row.UploadDate, row.UploadOK = upload, true
		} else {
			reasons = append(reasons, "上传日期无法识别")
		}
	}
	if nickname == "" {
		reasons = append(reasons, "账号昵称不能为空")
	}
	if accountID == "" {
		reasons = append(reasons, "账号 ID 不能为空")
	} else if len(accountID) > 128 || strings.IndexFunc(accountID, unicode.IsSpace) >= 0 {
		reasons = append(reasons, "账号 ID 过长或包含空白")
	}
	row.Followers = parseFollowers(fansRaw)
	fallback := platformName
	fallbackSource := platformSourceColumn
	if platformName != "抖音" && platformName != "小红书" {
		fallback = sheetPlat
		if sheetPlat != "" {
			fallbackSource = platformSourceSheet
		} else {
			fallbackSource = ""
		}
	}
	home, key, site, pgy, broken := resolveHomepage(homepageRaw, fallback, row.UploadOK)
	row.Homepage, row.URLKey, row.Pgy, row.BrokenKept = home, key, pgy, broken
	switch {
	case site != "":
		if platformName != "" && platformName != site {
			row.PlatformFromLink = true
			row.PlatformSource = platformSourceLink
		} else if platformName == "" {
			row.PlatformSource = platformSourceLink
		} else {
			row.PlatformSource = platformSourceColumn
		}
		row.Platform = site
	case broken:
		row.Platform = fallback
		row.PlatformSource = fallbackSource
	default:
		if platformName == "抖音" || platformName == "小红书" {
			row.Platform = platformName
			row.PlatformSource = platformSourceColumn
		} else if platformName == "" && sheetPlat != "" {
			row.Platform = sheetPlat
			row.PlatformSource = platformSourceSheet
		} else {
			row.Platform = platformName
		}
	}
	if row.Platform != "抖音" && row.Platform != "小红书" {
		reasons = append(reasons, "平台必须是抖音或小红书")
	}
	if row.URLKey == "" && !row.BrokenKept {
		reasons = append(reasons, "主页链接无效")
	}
	if utf8.RuneCountInString(reporter) > 50 {
		reasons = append(reasons, "提报人不能超过 50 字")
	}
	if row.UploadOK {
		row.CustomerAudit, row.CustomerLevel, row.CustomerReason, row.DistributeAt, row.DistributeOK = customerFields(auditRaw, customerRemark, levelRaw, syncRaw, row.UploadDate)
	}
	if len(reasons) > 0 {
		row.Outcome = outcomeRejected
		row.Reason = strings.Join(reasons, "；")
		row.BrokenKept = false
	}
	row.Raw = []string{
		rawSubmit, nickname, accountID, homepageRaw, fansRaw, "", "", reporter,
		platformName, remark, uploadRaw, auditRaw, customerRemark, strings.TrimSpace(levelRaw), syncRaw,
	}
	return row
}

// resolveHomepage 先按正常主页解析，再尝试蒲公英博主链接。
// 已经提报给客户、但链接被粘贴损坏的行保留原文，只按 ID 查重。
// site 是链接实际所属平台；调用方在链接与表格平台不一致时以链接为准。
func resolveHomepage(raw, platformName string, submitted bool) (homepage, key, site string, pgy, brokenKept bool) {
	if raw == "" {
		return "", "", "", false, false
	}
	if found, normalized, err := importjob.NormalizeURL(raw); err == nil {
		return normalized, normalized, found, false, false
	}
	if m := pgyHomepage.FindStringSubmatch(raw); m != nil {
		normalized := "https://www.xiaohongshu.com/user/profile/" + m[1]
		if platformName == "" || platformName == "小红书" {
			return normalized, normalized, "小红书", true, false
		}
	}
	if submitted && (platformName == "抖音" || platformName == "小红书") {
		return raw, "", "", false, true
	}
	return raw, "", "", false, false
}

func customerFields(audit, reason, level, synced string, upload time.Time) (status, cleanLevel, cleanReason string, at time.Time, atOK bool) {
	switch audit {
	case "通过":
		status = customerApproved
		cleanLevel = normalizeLevel(level)
		if t, ok := parseLedgerDate(synced, true); ok {
			return status, cleanLevel, "", t, true
		}
		return status, cleanLevel, "", upload, true
	case "不通过", "审核不通过":
		cleanReason = strings.TrimSpace(reason)
		if cleanReason == "" {
			cleanReason = "客户审核不通过"
		}
		return customerRejected, "", cleanReason, upload, true
	default:
		return "", "", "", time.Time{}, false
	}
}

func normalizeLevel(raw string) string {
	s := strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, raw))
	if levelSet[s] {
		return s
	}
	return ""
}

// parseFollowers 只接受两种写法：带万/W/w 且能换算成整数人数，或大于等于 1000 的纯整数。
// 其余写法（不足 1000 的裸数字、无单位小数、带「个」或 k）返回空，页面显示为「—」。
func parseFollowers(raw string) *int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	mult := int64(1)
	for _, suffix := range []string{"万", "W", "w"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
			mult = 10000
			break
		}
	}
	if !followerNumber.MatchString(s) {
		return nil
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok || n.Sign() < 0 {
		return nil
	}
	n.Mul(n, new(big.Rat).SetInt64(mult))
	if !n.IsInt() || !n.Num().IsInt64() {
		return nil
	}
	v := n.Num().Int64()
	if mult == 1 && v < 1000 {
		return nil
	}
	return &v
}

// placeholderFollower 判断粉丝量是不是予安台账里的占位数字。这类格子不代表真实人数。
var contentOverride = regexp.MustCompile(`<Override\b[^>]*/>`)

// slimWorkbook 去掉台账里的截图和绘图。沟通截图不参与导入，原样打开会把解压体积撑到数 GB。
// 没有这些部件时返回原路径。
func slimWorkbook(path string) (string, func(), error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return "", nil, err
	}
	defer reader.Close()
	bulky := false
	for _, file := range reader.File {
		if skipLedgerPart(file.Name) {
			bulky = true
			break
		}
	}
	if !bulky {
		return path, nil, nil
	}
	tmp, err := os.CreateTemp("", "ledger-*.xlsx")
	if err != nil {
		return "", nil, err
	}
	remove := true
	defer func() {
		if remove {
			os.Remove(tmp.Name())
		}
	}()
	writer := zip.NewWriter(tmp)
	for _, file := range reader.File {
		if skipLedgerPart(file.Name) {
			continue
		}
		body, err := readZipFile(file)
		if err != nil {
			writer.Close()
			return "", nil, err
		}
		if file.Name == "[Content_Types].xml" {
			body = []byte(dropMediaOverrides(string(body)))
		}
		out, err := writer.Create(file.Name)
		if err != nil {
			writer.Close()
			return "", nil, err
		}
		if _, err = out.Write(body); err != nil {
			writer.Close()
			return "", nil, err
		}
	}
	if err = writer.Close(); err != nil {
		return "", nil, err
	}
	if err = tmp.Close(); err != nil {
		return "", nil, err
	}
	remove = false
	name := tmp.Name()
	return name, func() { os.Remove(name) }, nil
}

func skipLedgerPart(name string) bool {
	name = strings.TrimPrefix(name, "/")
	return strings.HasPrefix(name, "xl/media/") || strings.HasPrefix(name, "xl/drawings/") || strings.HasPrefix(name, "xl/worksheets/_rels/")
}

func dropMediaOverrides(xml string) string {
	return contentOverride.ReplaceAllStringFunc(xml, func(tag string) string {
		if strings.Contains(tag, "/xl/media/") || strings.Contains(tag, "/xl/drawings/") || strings.Contains(tag, "/xl/worksheets/_rels/") {
			return ""
		}
		return tag
	})
}

func readZipFile(file *zip.File) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func placeholderFollower(raw string) bool {
	s := strings.TrimSpace(raw)
	if strings.HasSuffix(s, ".0") {
		body := strings.TrimSuffix(s, ".0")
		if body != "" && strings.IndexFunc(body, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			s = body
		}
	}
	return s == "1019" || s == "1091"
}

// parseLedgerDate 识别台账里的日期。
// Excel 日期序列、2026.9.20 这类文本，以及 9.18 这种月.日都接受。
// 小数只有一位时，先按两位日期理解（9.3 视为 9 月 30 日），不成立再用个位。
func parseLedgerDate(raw string, allowMonthDay bool) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "未审核" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006.1.2", "2006.01.02", "2006-1-2", "2006-01-02", "2006/1/2", "2006/01/02"} {
		if t, err := time.ParseInLocation(layout, s, platform.Beijing); err == nil {
			return beijingDate(t), true
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return time.Time{}, false
	}
	if f >= 32 {
		t, err := excelize.ExcelDateToTime(f, false)
		if err != nil {
			return time.Time{}, false
		}
		return beijingDate(t), true
	}
	if !allowMonthDay {
		return time.Time{}, false
	}
	return parseMonthDay(s)
}

func parseMonthDay(raw string) (time.Time, bool) {
	parts := strings.Split(raw, ".")
	if len(parts) != 2 {
		return time.Time{}, false
	}
	month, err := strconv.Atoi(parts[0])
	if err != nil || month < 1 || month > 12 {
		return time.Time{}, false
	}
	frac := strings.TrimRight(parts[1], "0")
	if frac == "" || strings.IndexFunc(frac, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return time.Time{}, false
	}
	if len(frac) == 1 {
		tens := int(frac[0]-'0') * 10
		if t, ok := civilDate(2026, month, tens); ok {
			return t, true
		}
		return civilDate(2026, month, int(frac[0]-'0'))
	}
	day, err := strconv.Atoi(frac)
	if err != nil {
		return time.Time{}, false
	}
	return civilDate(2026, month, day)
}

func civilDate(year, month, day int) (time.Time, bool) {
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, platform.Beijing)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return time.Time{}, false
	}
	return t, true
}

func beijingDate(t time.Time) time.Time {
	t = t.In(platform.Beijing)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, platform.Beijing)
}

func dateAllowed(t, today time.Time) bool {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, platform.Beijing)
	return !t.Before(start) && !t.After(today)
}

// applyFileDedup 在文件内按平台+ID、平台+主页去重。已提报客户的行优先保留，其余保留行号更小的。
func applyFileDedup(rows []Row) {
	order := make([]int, 0, len(rows))
	for i := range rows {
		if rows[i].Outcome == outcomeAccepted {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		return fileDedupLess(rows[order[i]], rows[order[j]])
	})
	seenID := map[string]dedupKeep{}
	seenURL := map[string]dedupKeep{}
	for _, i := range order {
		row := &rows[i]
		idKey := row.Platform + "|ID|" + row.AccountID
		urlKey := ""
		if row.URLKey != "" {
			urlKey = row.Platform + "|URL|" + row.URLKey
		}
		if prev, ok := seenID[idKey]; ok {
			markFileDuplicate(row, prev)
			continue
		}
		if urlKey != "" {
			if prev, ok := seenURL[urlKey]; ok {
				markFileDuplicate(row, prev)
				continue
			}
		}
		kept := dedupKeep{no: row.No, sheet: row.Sheet, sheetRow: row.SheetRow}
		seenID[idKey] = kept
		if urlKey != "" {
			seenURL[urlKey] = kept
		}
	}
}

type dedupKeep struct {
	no       int
	sheet    string
	sheetRow int
}

func fileDedupLess(a, b Row) bool {
	if a.DedupRank != 0 || b.DedupRank != 0 {
		if a.DedupRank != b.DedupRank {
			return a.DedupRank < b.DedupRank
		}
		aHas, bHas := !a.UploadDate.IsZero(), !b.UploadDate.IsZero()
		if aHas != bHas {
			return aHas
		}
		if aHas && !a.UploadDate.Equal(b.UploadDate) {
			return a.UploadDate.After(b.UploadDate)
		}
		return a.No < b.No
	}
	if a.Submitted() != b.Submitted() {
		return a.Submitted()
	}
	return a.No < b.No
}

func markFileDuplicate(row *Row, kept dedupKeep) {
	row.Outcome = outcomeDuplicate
	row.BrokenKept = false
	if kept.sheet != "" {
		row.Reason = fmt.Sprintf("本文件重复的账号，保留「%s」第 %d 行", kept.sheet, kept.sheetRow)
		return
	}
	row.Reason = fmt.Sprintf("本文件重复的账号，保留第 %d 行", kept.no)
}
