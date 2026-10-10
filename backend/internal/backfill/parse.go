// Package backfill 把机构台账（13 列）回填成已有的导入批次、账号和查重键。
//
// 这是一次性服务器端工具，不走页面上传。已提报给客户、且查重键仍属于历史导入的行，
// 会把查重键的归属转到本机构（捞回）。尚未提报、但已经在查重库里的行按重复处理，不建账号。
package backfill

import (
	"errors"
	"fmt"
	"math/big"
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
)

// ledgerHeaders 是台账的 13 列。表头比对前会去掉首尾空白，因此「 账号等级」也能通过。
var ledgerHeaders = []string{
	"提报日期", "平台", "账号昵称", "账号id", "主页链接", "粉丝量", "提报人", "备注",
	"上传日期", "后台审核", "备注", "账号等级", "同步等级时间",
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
	Followers        *int64
	FansRaw          string
	Pgy              bool
	BrokenKept       bool

	CustomerAudit  string
	CustomerLevel  string
	CustomerReason string
	DistributeAt   time.Time
	DistributeOK   bool

	Outcome string
	Reason  string

	// Reclaim 是本行要转走的历史查重键，只在已提报且键属于历史导入时填。
	Reclaim []ExistingKey
}

// Submitted 表示 I 列是日期：这一行已经提报给客户。
func (r Row) Submitted() bool { return r.UploadOK }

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
func ParseFile(path string, today time.Time) ([]Row, error) {
	today = beijingDate(today)
	f, err := excelize.OpenFile(path, excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 256 << 20})
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet, err := singleVisibleSheet(f)
	if err != nil {
		return nil, err
	}
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, errors.New("工作簿为空")
	}
	header, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if err = checkHeader(header); err != nil {
		return nil, err
	}
	out := []Row{}
	rowNo := 1
	for rows.Next() {
		rowNo++
		cols, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		if rowEmpty(cols) {
			continue
		}
		if len(out) >= maxLedgerRows {
			return nil, fmt.Errorf("超过单批 %d 行限制", maxLedgerRows)
		}
		out = append(out, parseRow(rowNo, cols, today))
	}
	if err = rows.Error(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("台账中没有可导入的数据行")
	}
	applyFileDedup(out)
	return out, nil
}

func checkHeader(header []string) error {
	if len(header) != len(ledgerHeaders) {
		return fmt.Errorf("表头须为 %d 列且与台账一致", len(ledgerHeaders))
	}
	for i, want := range ledgerHeaders {
		if strings.TrimSpace(header[i]) != want {
			return fmt.Errorf("第 %d 列应为 %s", i+1, want)
		}
	}
	return nil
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

func parseRow(rowNo int, cols []string, today time.Time) Row {
	for len(cols) < len(ledgerHeaders) {
		cols = append(cols, "")
	}
	rawSubmit := strings.TrimSpace(cell(cols, 0))
	platformName := strings.TrimSpace(cell(cols, 1))
	nickname := strings.TrimSpace(cell(cols, 2))
	accountID := strings.TrimSpace(cell(cols, 3))
	homepageRaw := strings.TrimSpace(cell(cols, 4))
	fansRaw := strings.TrimSpace(cell(cols, 5))
	reporter := strings.TrimSpace(cell(cols, 6))
	remark := strings.TrimSpace(cell(cols, 7))
	uploadRaw := strings.TrimSpace(cell(cols, 8))
	auditRaw := strings.TrimSpace(cell(cols, 9))
	customerRemark := strings.TrimSpace(cell(cols, 10))
	levelRaw := cell(cols, 11)
	syncRaw := strings.TrimSpace(cell(cols, 12))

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
	if len(cols) > len(ledgerHeaders) {
		for _, extra := range cols[len(ledgerHeaders):] {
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
	case "":
	case "未审核":
		row.PendingReview = true
	default:
		if upload, ok := parseLedgerDate(uploadRaw, true); ok && dateAllowed(upload, today) {
			row.UploadDate, row.UploadOK = upload, true
		} else {
			reasons = append(reasons, "上传日期无法识别")
		}
	}
	if platformName != "抖音" && platformName != "小红书" {
		reasons = append(reasons, "平台必须是抖音或小红书")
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
	home, key, site, pgy, broken := resolveHomepage(homepageRaw, platformName, row.UploadOK)
	row.Homepage, row.URLKey, row.Pgy, row.BrokenKept = home, key, pgy, broken
	if site != "" {
		if platformName != "" && platformName != site {
			row.PlatformFromLink = true
		}
		row.Platform = site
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
	s := strings.ToUpper(strings.TrimSpace(raw))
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
	seenID := map[string]int{}
	seenURL := map[string]int{}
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
		seenID[idKey] = row.No
		if urlKey != "" {
			seenURL[urlKey] = row.No
		}
	}
}

func fileDedupLess(a, b Row) bool {
	if a.Submitted() != b.Submitted() {
		return a.Submitted()
	}
	return a.No < b.No
}

func markFileDuplicate(row *Row, kept int) {
	row.Outcome = outcomeDuplicate
	row.Reason = fmt.Sprintf("本文件重复的账号，保留第 %d 行", kept)
	row.BrokenKept = false
}
