package distribution

import (
	"beike/internal/normalize"
	"beike/internal/platform"
	"beike/internal/schema"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xuri/excelize/v2"
)

const (
	maxDistributionRows     = 300000
	maxDistributionFile     = 50 << 20
	distributionInsertBatch = 400
)

func distributionInsertBounds(n, size int) [][2]int {
	if n <= 0 || size <= 0 {
		return nil
	}
	out := make([][2]int, 0, (n+size-1)/size)
	for start := 0; start < n; start += size {
		end := start + size
		if end > n {
			end = n
		}
		out = append(out, [2]int{start, end})
	}
	return out
}

// DistributionRow 客户评级表单行数据及库内对准结果。
type DistributionRow = schema.DistributionRow

// CustomerState 账号当前的客户评级字段。
type CustomerState = schema.CustomerState

// DistributionSummary 汇总统计信息。
type DistributionSummary struct {
	TotalRows         int                 `json:"total_rows"`
	MatchedRows       int                 `json:"matched_rows"`
	UnmatchedRows     int                 `json:"unmatched_rows"`
	ApprovedRows      int                 `json:"approved_rows"`
	RejectedRows      int                 `json:"rejected_rows"`
	PendingRows       int                 `json:"pending_rows"`
	ConflictRows      int                 `json:"conflict_rows"`
	LevelStats        map[string]int      `json:"level_stats"`
	OrgStats          []OrgDistributeStat `json:"org_stats"`
	HighlightColumns  []string            `json:"highlight_columns"`
	CurrentBeijingDay string              `json:"current_beijing_day"`
}

type OrgDistributeStat struct {
	OrgId    int64  `json:"org_id"`
	OrgName  string `json:"org_name"`
	Total    int    `json:"total"`
	Approved int    `json:"approved"`
	Rejected int    `json:"rejected"`
	Pending  int    `json:"pending"`
}

type DistributionMatchResult struct {
	Summary DistributionSummary `json:"summary"`
	Rows    []DistributionRow   `json:"rows"`
}

// internalAccountInfo 是匹配到的库内账号（来自 accounts，或仅存在于 source_rows 的历史记录）。
type internalAccountInfo struct {
	id           int64
	orgId        int64
	orgName      string
	platform     string
	nickname     string
	accountId    string
	homepage     string
	urlKey       string
	reporter     string
	category     string
	fromAccounts bool
	exported     bool
	manual       bool
	rating       CustomerState
	manualAt     *time.Time
}

func distributionSamplesEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("DISTRIBUTION_SAMPLES")))
	return v != "0" && v != "false" && v != "no"
}

func distributionSampleFile(kind string) (string, error) {
	fileName := "审核通过.xlsx"
	if kind == "fail" {
		fileName = "审核不通过.xlsx"
	}
	for _, base := range []string{
		filepath.Join("testdata", "distribution"),
		filepath.Join("backend", "testdata", "distribution"),
	} {
		target := filepath.Join(base, fileName)
		if _, err := os.Stat(target); err == nil {
			return target, nil
		}
	}
	return "", platform.Invalid("样本文件未找到，请直接上传客户评级 Excel")
}

// ---------- 库内匹配（按键集合查询，不再全表加载） ----------

type matchTable struct {
	selectSQL string
	order     string
	accounts  bool
}

var matchTables = []matchTable{
	{
		// 优先取未被驳回、较新的账号。
		selectSQL: `SELECT x.id,x.org_id,o.name,x.platform,x.nickname,x.account_id,x.homepage,x.url_key,x.reporter,x.category,x.customer_manual,x.customer_level,x.customer_audit_status,x.customer_reject_reason,x.customer_note,x.status='EXPORTED',x.customer_manual_at FROM accounts x JOIN organizations o ON o.id=x.org_id `,
		order:     ` ORDER BY (x.status='REJECTED'), x.id DESC`,
		accounts:  true,
	},
	{
		selectSQL: `SELECT x.id,x.org_id,o.name,x.platform,x.nickname,x.account_id,x.homepage,x.url_key,x.reporter,x.category,false,'','','','',false,NULL::timestamptz FROM source_rows x JOIN organizations o ON o.id=x.org_id `,
		order:     ` ORDER BY x.id ASC`,
	},
}

// lookupIndex 仅按规范截断后的主页链接索引同一来源的记录。
type lookupIndex struct {
	byURL map[string]internalAccountInfo
}

func newLookupIndex() lookupIndex {
	return lookupIndex{
		byURL: map[string]internalAccountInfo{},
	}
}

// accountIndex 把账号库和历史库分开。同一行先在账号库按主页链接查找，都没有才回落历史库。
type accountIndex struct {
	accounts lookupIndex
	history  lookupIndex
}

func putFirst(m map[string]internalAccountInfo, key string, info internalAccountInfo) {
	if _, ok := m[key]; !ok {
		m[key] = info
	}
}

func scanMatchRows(rows pgx.Rows, fromAccounts bool, collect func(internalAccountInfo)) error {
	defer rows.Close()
	for rows.Next() {
		var info internalAccountInfo
		if err := rows.Scan(&info.id, &info.orgId, &info.orgName, &info.platform, &info.nickname, &info.accountId, &info.homepage, &info.urlKey, &info.reporter, &info.category, &info.manual, &info.rating.Level, &info.rating.AuditStatus, &info.rating.RejectReason, &info.rating.Note, &info.exported, &info.manualAt); err != nil {
			return err
		}
		info.fromAccounts = fromAccounts
		collect(info)
	}
	return rows.Err()
}

// distributionURLKey 把评级表里的主页链接规范成查重键（自动截断 ? 及其后参数）。
func distributionURLKey(home string) string {
	if home == "" {
		return ""
	}
	if _, key, err := normalize.HomepageURL(home); err == nil {
		return key
	}
	return ""
}

func collectMatchURLs(rows []DistributionRow) []string {
	urlSet := map[string]bool{}
	for _, row := range rows {
		if k := distributionURLKey(row.Homepage); k != "" {
			urlSet[k] = true
		}
	}
	urls := make([]string, 0, len(urlSet))
	for k := range urlSet {
		urls = append(urls, k)
	}
	return urls
}

func fillLookup(ctx context.Context, tx pgx.Tx, table matchTable, dest *lookupIndex, urls []string, forWrite bool) error {
	if len(urls) > 0 {
		query := table.selectSQL + `WHERE x.url_key=ANY($1)` + table.order
		if forWrite && table.accounts {
			query += ` FOR UPDATE OF x`
		}
		rs, err := tx.Query(ctx, query, urls)
		if err != nil {
			return err
		}
		if err = scanMatchRows(rs, table.accounts, func(i internalAccountInfo) { putFirst(dest.byURL, i.urlKey, i) }); err != nil {
			return err
		}
	}
	return nil
}

// loadAccountIndex 只查询评级表里出现过的主页链接。先查账号库，只有没对上的行才查历史库。
func loadAccountIndex(ctx context.Context, tx pgx.Tx, rows []DistributionRow, forWrite bool) (*accountIndex, error) {
	ix := &accountIndex{accounts: newLookupIndex(), history: newLookupIndex()}
	if err := fillLookup(ctx, tx, matchTables[0], &ix.accounts, collectMatchURLs(rows), forWrite); err != nil {
		return nil, err
	}
	unmatched := make([]DistributionRow, 0)
	for _, row := range rows {
		if _, ok := ix.accounts.find(row); !ok {
			unmatched = append(unmatched, row)
		}
	}
	if len(unmatched) == 0 {
		return ix, nil
	}
	if err := fillLookup(ctx, tx, matchTables[1], &ix.history, collectMatchURLs(unmatched), false); err != nil {
		return nil, err
	}
	return ix, nil
}

// find 在同一来源内严格按截断后的主页链接匹配（不使用昵称或账号 ID 兜底）。
func (ix lookupIndex) find(row DistributionRow) (internalAccountInfo, bool) {
	if k := distributionURLKey(row.Homepage); k != "" {
		if info, ok := ix.byURL[k]; ok {
			return info, true
		}
	}
	return internalAccountInfo{}, false
}

// find 先找账号库。历史库命中不能挡住同一行上的账号写回。
func (ix *accountIndex) find(row DistributionRow) (internalAccountInfo, bool) {
	if info, ok := ix.accounts.find(row); ok {
		return info, true
	}
	return ix.history.find(row)
}

// ratingDiffers 判断评级表数值是否与库内当前值不同。
func ratingDiffers(row DistributionRow, cur CustomerState) bool {
	return row.Level != cur.Level || row.AuditStatus != cur.AuditStatus || row.RejectReason != cur.RejectReason || row.Note != cur.Note
}

// shouldSaveDistributionSnapshot 判断可写回账号的分发记录是否属于首次分发或评级字段变更。
// 与库内当前客户评级完全一致的重复全量行不再重复写入 distribution_items，避免全量表反复上传导致快照无限膨胀。
func shouldSaveDistributionSnapshot(row DistributionRow, before CustomerState) bool {
	if before.AuditStatus == "" {
		return true
	}
	return ratingDiffers(row, before)
}

// applyMatches 由服务端为每一行重新计算匹配信息（含人工修正冲突）。
func applyMatches(ctx context.Context, tx pgx.Tx, rows []DistributionRow, forWrite bool) error {
	ix, err := loadAccountIndex(ctx, tx, rows, forWrite)
	if err != nil {
		return fmt.Errorf("加载库内账号索引失败: %w", err)
	}
	for i := range rows {
		row := &rows[i]
		row.Matched, row.MatchedOrgId, row.MatchedOrgName = false, 0, ""
		row.MatchedReporter, row.MatchedCategory = "", ""
		row.MatchedInternalId, row.MatchedFromAccounts, row.MatchedExported = 0, false, false
		row.Conflict, row.CurrentRating, row.ManualRatingAt = false, nil, nil
		info, ok := ix.find(*row)
		if !ok {
			continue
		}
		row.Matched = true
		row.MatchedOrgId, row.MatchedOrgName = info.orgId, info.orgName
		row.MatchedReporter, row.MatchedCategory = info.reporter, info.category
		row.MatchedInternalId, row.MatchedFromAccounts, row.MatchedExported = info.id, info.fromAccounts, info.exported
		if row.Platform == "" {
			row.Platform = info.platform
		}
		if info.fromAccounts {
			cur := info.rating
			row.CurrentRating = &cur
			if info.manual {
				row.ManualRatingAt = info.manualAt
				row.Conflict = ratingDiffers(*row, cur)
			}
		}
	}
	return nil
}

// ---------- Excel 解析 ----------

func inferPlatform(home string) string {
	if site, _, err := normalize.HomepageURL(home); err == nil {
		return site
	}
	switch {
	case strings.Contains(home, "xiaohongshu.com"):
		return "小红书"
	case strings.Contains(home, "douyin.com"):
		return "抖音"
	}
	return ""
}

func defaultAuditStatus(level, rejectReason string) string {
	switch {
	case level == "D" || (rejectReason != "-" && rejectReason != ""):
		return CustomerRejected
	case level != "":
		return CustomerApproved
	}
	return ""
}

func validCustomerAudit(status string) bool {
	return status == CustomerApproved || status == CustomerRejected || status == CustomerPending
}

func normalizeDistributionLevel(raw string) string {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if v == "未评级" {
		return ""
	}
	return v
}

func normalizeDistributionRating(row *DistributionRow) {
	row.Level = normalizeDistributionLevel(row.Level)
	row.AuditStatus = strings.TrimSpace(row.AuditStatus)
	if row.AuditStatus == "" {
		row.AuditStatus = defaultAuditStatus(row.Level, row.RejectReason)
	}
}

func rejectInvalidLevels(rows []DistributionRow) error {
	samples := []string{}
	invalid := 0
	for _, row := range rows {
		if row.Level == "" || customerLevels[row.Level] {
			continue
		}
		invalid++
		if len(samples) < 5 {
			samples = append(samples, fmt.Sprintf("第 %d 行账号等级为“%s”", row.RowNo, row.Level))
		}
	}
	if invalid == 0 {
		return nil
	}
	return platform.Invalid(strings.Join(samples, "、") + "。账号等级只能是 S / A / B / C / D 或留空")
}

func rejectInvalidAudits(rows []DistributionRow) error {
	samples := []string{}
	invalid := 0
	for _, row := range rows {
		if validCustomerAudit(row.AuditStatus) {
			continue
		}
		invalid++
		if len(samples) < 5 {
			shown := row.AuditStatus
			if shown == "" {
				shown = "空"
			}
			samples = append(samples, fmt.Sprintf("第 %d 行审核状态为“%s”", row.RowNo, shown))
		}
	}
	if invalid == 0 {
		return nil
	}
	return platform.Invalid(strings.Join(samples, "、") + "。评级表只接受审核通过、审核不通过或待审核")
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// distributionWorkbookOptions 与账号导入一致，避免大工作簿撞上 excelize 默认 16MB 解压上限。
func distributionWorkbookOptions() excelize.Options {
	return excelize.Options{UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 256 << 20}
}

// distributionHeadersMatch 判断一行是否为 16 列评级模板。允许末尾空列，以及旧模板多出的「分发时间」。
func distributionHeadersMatch(headers []string) bool {
	expected := distributionImportHeaders()
	trimmed := make([]string, 0, len(headers))
	for _, h := range headers {
		trimmed = append(trimmed, strings.TrimSpace(h))
	}
	for len(trimmed) > 0 && trimmed[len(trimmed)-1] == "" {
		trimmed = trimmed[:len(trimmed)-1]
	}
	if len(trimmed) == len(expected)+1 && trimmed[len(expected)] == "分发时间" {
		trimmed = trimmed[:len(expected)]
	}
	if len(trimmed) != len(expected) {
		return false
	}
	for i, h := range trimmed {
		if h != expected[i] {
			return false
		}
	}
	return true
}

// parseDistributionRows 解析客户评级表。表头合格的工作表全部导入，说明页和空表跳过。
func parseDistributionRows(f *excelize.File, currentDay string) ([]DistributionRow, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, platform.Invalid("Excel 工作簿未包含有效工作表")
	}
	out := make([]DistributionRow, 0)
	matchedSheets := 0
	for _, name := range sheets {
		rows, err := f.GetRows(name)
		if err != nil {
			return nil, platform.Invalid("读取工作表数据失败: " + err.Error())
		}
		if len(rows) == 0 || !distributionHeadersMatch(rows[0]) {
			continue
		}
		matchedSheets++
		for _, row := range rows[1:] {
			if normalize.RowEmpty(row) {
				continue
			}
			if len(out) >= maxDistributionRows {
				return nil, platform.Invalid("单批最多 30 万行")
			}
			d := DistributionRow{
				RowNo:             len(out) + 1,
				Platform:          normalize.Platform(normalize.TrimCell(row, 1)),
				InvalidStatus:     orDefault(normalize.TrimCell(row, 2), "正常"),
				Nickname:          normalize.TrimCell(row, 3),
				Homepage:          normalize.TrimCell(row, 4),
				DupAcrossPlatform: orDefault(normalize.TrimCell(row, 5), "正常"),
				AccountId:         normalize.TrimCell(row, 6),
				Level:             normalize.TrimCell(row, 7),
				Followers:         normalize.TrimCell(row, 8),
				Works:             normalize.TrimCell(row, 9),
				AuditStatus:       normalize.TrimCell(row, 10),
				DupStatus:         orDefault(normalize.TrimCell(row, 11), "正常"),
				SubmitTime:        normalize.TrimCell(row, 12),
				UploadStatus:      orDefault(normalize.TrimCell(row, 13), "未上传"),
				RejectReason:      orDefault(normalize.TrimCell(row, 14), "-"),
				Note:              normalize.TrimCell(row, 15),
				DistributeTime:    currentDay,
			}
			if k := distributionURLKey(d.Homepage); k != "" {
				// 统一截断主页链接 ? 及其后分享参数，展示和校准仅保留规范链接。
				d.Homepage = k
			}
			normalizeDistributionRating(&d)
			if d.Platform == "" {
				d.Platform = inferPlatform(d.Homepage)
			}
			out = append(out, d)
		}
	}
	if matchedSheets == 0 {
		return nil, platform.Invalid(fmt.Sprintf("没有可导入的评级表（%s）。表头须为 %d 列且与模板一致，请下载模板后填写", strings.Join(sheets, "、"), len(distributionImportHeaders())))
	}
	if len(out) == 0 {
		return nil, platform.Invalid("表格行数不足，请确保包含表头和数据行")
	}
	if err := rejectInvalidLevels(out); err != nil {
		return nil, err
	}
	if err := rejectInvalidAudits(out); err != nil {
		return nil, err
	}
	return out, nil
}

// summarizeDistribution 汇总匹配结果。
func summarizeDistribution(rows []DistributionRow, currentDay string) DistributionSummary {
	s := DistributionSummary{
		TotalRows:  len(rows),
		LevelStats: map[string]int{},
		HighlightColumns: []string{
			"账号昵称", "主页链接", "小红书号/抖音号", "账号等级",
			"审核状态", "重复状态", "机审不通过原因", "备注", "分发时间",
		},
		CurrentBeijingDay: currentDay,
	}
	orgStats := map[int64]*OrgDistributeStat{}
	order := []int64{}
	for _, row := range rows {
		if row.Level != "" {
			s.LevelStats[row.Level]++
		}
		switch row.AuditStatus {
		case CustomerApproved:
			s.ApprovedRows++
		case CustomerRejected:
			s.RejectedRows++
		case CustomerPending:
			s.PendingRows++
		}
		if row.Conflict {
			s.ConflictRows++
		}
		if !row.Matched {
			s.UnmatchedRows++
			continue
		}
		s.MatchedRows++
		stat, ok := orgStats[row.MatchedOrgId]
		if !ok {
			stat = &OrgDistributeStat{OrgId: row.MatchedOrgId, OrgName: row.MatchedOrgName}
			orgStats[row.MatchedOrgId] = stat
			order = append(order, row.MatchedOrgId)
		}
		stat.Total++
		switch row.AuditStatus {
		case CustomerApproved:
			stat.Approved++
		case CustomerRejected:
			stat.Rejected++
		case CustomerPending:
			stat.Pending++
		}
	}
	s.OrgStats = make([]OrgDistributeStat, 0, len(order))
	for _, id := range order {
		s.OrgStats = append(s.OrgStats, *orgStats[id])
	}
	return s
}

// distributionMatch 接口：处理文件上传并对准。
func Match(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	filename := ""
	syncNow := r.URL.Query().Get("sync") == "1"
	var f *excelize.File
	if sample := r.URL.Query().Get("sample"); sample == "pass" || sample == "fail" {
		filename = sample + ".xlsx"
		if !distributionSamplesEnabled() {
			return platform.Invalid("样本载入已禁用，请直接上传客户评级 Excel")
		}
		target, err := distributionSampleFile(sample)
		if err != nil {
			return err
		}
		if f, err = excelize.OpenFile(target, distributionWorkbookOptions()); err != nil {
			return platform.Invalid("打开样本文件失败: " + err.Error())
		}
	} else {
		if err := r.ParseMultipartForm(maxDistributionFile); err != nil {
			return platform.Invalid("文件上传失败，文件不得超过 50MB")
		}
		defer r.MultipartForm.RemoveAll()
		file, h, err := r.FormFile("file")
		if err != nil {
			return platform.Invalid("请选择上传的客户评级 Excel 工作簿")
		}
		defer file.Close()
		if strings.ToLower(filepath.Ext(h.Filename)) != ".xlsx" || h.Size > maxDistributionFile {
			return platform.Invalid("仅支持不超过 50MB 的 .xlsx 文件")
		}
		filename = h.Filename
		if f, err = excelize.OpenReader(file, distributionWorkbookOptions()); err != nil {
			return platform.Invalid("解析 Excel 文件失败，请确认格式为 .xlsx")
		}
	}
	defer f.Close()

	currentDay := platform.CurrentDay()
	rows, err := parseDistributionRows(f, currentDay)
	if err != nil {
		return err
	}
	if !syncNow {
		if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
			return applyMatches(r.Context(), tx, rows, false)
		}); err != nil {
			return err
		}
		platform.Respond(w, 200, DistributionMatchResult{Summary: summarizeDistribution(rows, currentDay), Rows: rows})
		return nil
	}
	var confirmed *DistributionConfirmResult
	if err := platform.HeavyTransaction(r.Context(), u, platform.Invalid("已有分发正在写入"), func(tx pgx.Tx) error {
		var e error
		confirmed, e = confirmDistributionData(r.Context(), tx, u, DistributionSyncRequest{
			Rows:         rows,
			FilterOrg:    "ALL",
			FilterStatus: "ALL",
			FilterLevel:  "ALL",
			Filename:     filename,
		})
		return e
	}); err != nil {
		return err
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, struct {
		*DistributionConfirmResult
		CurrentBeijingDay string `json:"current_beijing_day"`
	}{confirmed, currentDay})
	return nil
}

// ---------- 确认分发 ----------

// DistributionSyncRequest 确认分发 / 导出同步请求体。
type DistributionSyncRequest struct {
	Rows []DistributionRow `json:"rows"`
	// OverwriteAccountIDs 仅允许覆盖仍与预览中相同的人工修订。
	OverwriteAccountIDs []int64 `json:"overwrite_account_ids"`
	FilterOrg           string  `json:"filter_org"`
	FilterStatus        string  `json:"filter_status"`
	FilterLevel         string  `json:"filter_level"`
	Filename            string  `json:"filename"`
}

// DistributionExportRequest 导出请求体。
type DistributionExportRequest struct {
	DistributionSyncRequest
	IncludeOrgCol bool `json:"include_org_col"`
	SyncOnExport  bool `json:"sync_on_export"`
}

type DistributionConfirmResult struct {
	BatchId           int64  `json:"batch_id"`
	BatchDay          string `json:"batch_day"`
	DaySeq            int    `json:"day_seq"`
	BatchLabel        string `json:"batch_label"`
	Total             int    `json:"total"`
	Matched           int    `json:"matched"`
	Synced            int    `json:"synced"`
	Approved          int    `json:"approved"`
	Rejected          int    `json:"rejected"`
	SkippedManual     int    `json:"skipped_manual"`
	SkippedUnexported int    `json:"skipped_unexported"`
	Overwritten       int    `json:"overwritten"`
	rows              []DistributionRow
}

func filterDistributionRows(rows []DistributionRow, filterOrg, filterStatus, filterLevel string) []DistributionRow {
	out := make([]DistributionRow, 0, len(rows))
	for _, row := range rows {
		if filterOrg != "" && filterOrg != "ALL" {
			if filterOrg == "UNMATCHED" && row.Matched {
				continue
			}
			if filterOrg != "UNMATCHED" && row.MatchedOrgName != filterOrg {
				continue
			}
		}
		if filterStatus != "" && filterStatus != "ALL" && row.AuditStatus != filterStatus {
			continue
		}
		if filterLevel != "" && filterLevel != "ALL" && row.Level != filterLevel {
			continue
		}
		out = append(out, row)
	}
	return out
}

func parseDistributeTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "北京时间") {
		return fallback
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006/01/02 15:04:05", "2006/01/02 15:04", platform.DateLayout, "2006/01/02"} {
		if t, err := time.ParseInLocation(layout, raw, platform.Beijing); err == nil {
			return t
		}
	}
	return fallback
}

func ratingJSON(s CustomerState) string {
	b, _ := json.Marshal(map[string]string{
		"level": s.Level, "audit_status": s.AuditStatus, "reject_reason": s.RejectReason, "note": s.Note,
	})
	return string(b)
}

func confirmDistributionData(ctx context.Context, tx pgx.Tx, u platform.User, req DistributionSyncRequest) (*DistributionConfirmResult, error) {
	if len(req.Rows) > maxDistributionRows {
		return nil, platform.Invalid("单批最多 30 万行")
	}
	for i := range req.Rows {
		normalizeDistributionRating(&req.Rows[i])
	}

	// 覆盖授权绑定到预览中的具体人工修订。账号归属与当前评级在行锁内重新读取。
	preview := make(map[int64]DistributionRow, len(req.OverwriteAccountIDs))
	for _, id := range req.OverwriteAccountIDs {
		preview[id] = DistributionRow{}
	}
	for _, row := range req.Rows {
		if _, requested := preview[row.MatchedInternalId]; requested && row.CurrentRating != nil {
			preview[row.MatchedInternalId] = row
		}
	}

	if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout','3s',true)`); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811102)`); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55P03" {
			return nil, platform.Invalid("已有分发正在写入")
		}
		return nil, err
	}
	if err := applyMatches(ctx, tx, req.Rows, true); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55P03" {
			return nil, platform.Invalid("账号评级正在修改，请稍后重新分发")
		}
		return nil, err
	}
	rows := filterDistributionRows(req.Rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)
	if len(rows) == 0 {
		return nil, platform.Invalid("当前筛选条件下没有可确认分发的数据")
	}
	if err := rejectInvalidLevels(rows); err != nil {
		return nil, err
	}
	if err := rejectInvalidAudits(rows); err != nil {
		return nil, err
	}
	overwrite := make(map[int64]bool, len(preview))
	for _, row := range rows {
		expected, requested := preview[row.MatchedInternalId]
		if !row.MatchedFromAccounts || !requested {
			continue
		}
		if expected.ManualRatingAt == nil || row.ManualRatingAt == nil ||
			!row.ManualRatingAt.Equal(*expected.ManualRatingAt) ||
			expected.CurrentRating == nil || row.CurrentRating == nil || *expected.CurrentRating != *row.CurrentRating {
			return nil, platform.Invalid("人工评级已变化，请重新上传评级表并核对后再覆盖")
		}
		overwrite[row.MatchedInternalId] = true
	}

	now := time.Now().In(platform.Beijing)
	res := &DistributionConfirmResult{Total: len(rows)}
	// 同一账号被多行命中时，以最后一行为准。
	type update struct {
		row      DistributionRow
		before   CustomerState
		override bool
	}
	updates := map[int64]update{}
	order := []int64{}
	for _, row := range rows {
		if row.Matched {
			res.Matched++
		}
		switch row.AuditStatus {
		case CustomerApproved:
			res.Approved++
		case CustomerRejected:
			res.Rejected++
		}
		if !row.Matched || !row.MatchedFromAccounts || row.MatchedInternalId <= 0 {
			continue
		}
		if !row.MatchedExported {
			res.SkippedUnexported++
			continue
		}
		if row.Conflict && !overwrite[row.MatchedInternalId] {
			res.SkippedManual++
			continue
		}
		if _, seen := updates[row.MatchedInternalId]; !seen {
			order = append(order, row.MatchedInternalId)
		}
		up := update{row: row, override: row.Conflict}
		if row.CurrentRating != nil {
			up.before = *row.CurrentRating
		}
		updates[row.MatchedInternalId] = up
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "客户评级分发表"
	}
	if err := tx.QueryRow(ctx, `INSERT INTO distribution_batches(actor_id,filename,total,matched,synced,approved,rejected,batch_day,day_seq) SELECT $1,$2,$3,$4,0,$5,$6,t.day,COALESCE((SELECT MAX(b.day_seq) FROM distribution_batches b WHERE b.batch_day=t.day),0)+1 FROM (SELECT ts,(ts AT TIME ZONE 'Asia/Shanghai')::date AS day FROM (SELECT clock_timestamp() AS ts) x) t RETURNING id,to_char(batch_day,'YYYY-MM-DD'),day_seq,to_char(batch_day,'YYYY-MM-DD') || ' 第' || day_seq::text || '批'`, u.ID, filename, len(rows), res.Matched, res.Approved, res.Rejected).Scan(&res.BatchId, &res.BatchDay, &res.DaySeq, &res.BatchLabel); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout','20000',true)`); err != nil {
		return nil, err
	}

	// 仅对首次分发或评级发生变化的已匹配账号保留最新一条快照，按账号替换旧快照以防止全量表反复上传引发膨胀。
	var snapAccountIDs []int64
	var rowNos []int32
	var snapshots []string
	for _, id := range order {
		up := updates[id]
		if !shouldSaveDistributionSnapshot(up.row, up.before) {
			continue
		}
		snapshot, err := json.Marshal(up.row)
		if err != nil {
			return nil, err
		}
		snapAccountIDs = append(snapAccountIDs, id)
		rowNos = append(rowNos, int32(up.row.RowNo))
		snapshots = append(snapshots, string(snapshot))
	}
	if len(snapAccountIDs) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM distribution_items WHERE account_id = ANY($1::bigint[])`, snapAccountIDs); err != nil {
			return nil, err
		}
		for _, span := range distributionInsertBounds(len(rowNos), distributionInsertBatch) {
			if _, err := tx.Exec(ctx, `INSERT INTO distribution_items(batch_id,account_id,row_no,matched,snapshot) SELECT $1,v.account_id,v.row_no,true,v.snapshot::jsonb FROM unnest($2::bigint[],$3::int[],$4::text[]) AS v(account_id,row_no,snapshot)`, res.BatchId, snapAccountIDs[span[0]:span[1]], rowNos[span[0]:span[1]], snapshots[span[0]:span[1]]); err != nil {
				return nil, err
			}
		}
	}

	// 已分发账号以最终写回内容为准，包括显式清空的等级。其他行只有填写等级才进入校准库。
	type levelEntry struct {
		urlKey, platform, homepage, nickname, level, auditStatus string
	}
	levelMap := make(map[string]levelEntry, len(rows))
	levelOrder := make([]string, 0, len(rows))
	for _, row := range rows {
		urlKey := distributionURLKey(row.Homepage)
		if urlKey == "" {
			continue
		}
		if row.MatchedFromAccounts {
			if row.MatchedExported {
				up, accepted := updates[row.MatchedInternalId]
				if !accepted {
					continue
				}
				row = up.row
			} else if row.Conflict || row.Level == "" {
				continue
			}
		} else if row.Level == "" {
			continue
		}
		if _, seen := levelMap[urlKey]; !seen {
			levelOrder = append(levelOrder, urlKey)
		}
		plat := strings.TrimSpace(row.Platform)
		if plat == "" {
			plat = inferPlatform(urlKey)
		}
		levelMap[urlKey] = levelEntry{
			urlKey:      urlKey,
			platform:    plat,
			homepage:    urlKey,
			nickname:    strings.TrimSpace(row.Nickname),
			level:       row.Level,
			auditStatus: row.AuditStatus,
		}
	}
	if len(levelOrder) > 0 {
		lKeys := make([]string, 0, len(levelOrder))
		lPlats := make([]string, 0, len(levelOrder))
		lHomes := make([]string, 0, len(levelOrder))
		lNicks := make([]string, 0, len(levelOrder))
		lLevels := make([]string, 0, len(levelOrder))
		lAudits := make([]string, 0, len(levelOrder))
		for _, k := range levelOrder {
			e := levelMap[k]
			lKeys = append(lKeys, e.urlKey)
			lPlats = append(lPlats, e.platform)
			lHomes = append(lHomes, e.homepage)
			lNicks = append(lNicks, e.nickname)
			lLevels = append(lLevels, e.level)
			lAudits = append(lAudits, e.auditStatus)
		}
		for _, span := range distributionInsertBounds(len(levelOrder), distributionInsertBatch) {
			if _, err := tx.Exec(ctx, `INSERT INTO rating_calibration_levels(url_key,platform,homepage,nickname,level,audit_status,batch_id,updated_at)
				SELECT v.url_key,v.platform,v.homepage,v.nickname,v.level,v.audit_status,$1,now()
				FROM unnest($2::text[],$3::text[],$4::text[],$5::text[],$6::text[],$7::text[]) AS v(url_key,platform,homepage,nickname,level,audit_status)
				ON CONFLICT (url_key) DO UPDATE SET
					platform=EXCLUDED.platform,
					homepage=EXCLUDED.homepage,
					nickname=EXCLUDED.nickname,
					level=EXCLUDED.level,
					audit_status=EXCLUDED.audit_status,
					batch_id=EXCLUDED.batch_id,
					updated_at=now()`,
				res.BatchId, lKeys[span[0]:span[1]], lPlats[span[0]:span[1]], lHomes[span[0]:span[1]], lNicks[span[0]:span[1]], lLevels[span[0]:span[1]], lAudits[span[0]:span[1]]); err != nil {
				return nil, err
			}
		}
	}

	if len(updates) > 0 {
		ids := make([]int64, 0, len(order))
		levels, audits, reasons, notes, times, changed := []string{}, []string{}, []string{}, []string{}, []time.Time{}, []bool{}
		var editIDs []int64
		var editBefore, editAfter []string
		for _, id := range order {
			up := updates[id]
			ids = append(ids, id)
			levels = append(levels, up.row.Level)
			audits = append(audits, up.row.AuditStatus)
			reasons = append(reasons, up.row.RejectReason)
			notes = append(notes, up.row.Note)
			times = append(times, parseDistributeTime(up.row.DistributeTime, now))
			changed = append(changed, shouldSaveDistributionSnapshot(up.row, up.before))
			if up.override {
				editIDs = append(editIDs, id)
				editBefore = append(editBefore, ratingJSON(up.before))
				editAfter = append(editAfter, ratingJSON(CustomerState{Level: up.row.Level, AuditStatus: up.row.AuditStatus, RejectReason: up.row.RejectReason, Note: up.row.Note}))
			}
		}
		if len(editIDs) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO account_customer_edits(account_id,org_id,actor_id,source,before,after,reason) SELECT a.id,a.org_id,$1,'SHEET_OVERRIDE',v.bef::jsonb,v.aft::jsonb,$2 FROM accounts a JOIN unnest($3::bigint[],$4::text[],$5::text[]) AS v(id,bef,aft) ON v.id=a.id`, u.ID, fmt.Sprintf("评级表覆盖人工修正（分发批次 %d）", res.BatchId), editIDs, editBefore, editAfter); err != nil {
				return nil, err
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE accounts a SET customer_level=v.level,customer_audit_status=v.audit,distribute_time=CASE WHEN v.changed OR a.distribute_time IS NULL THEN v.dist ELSE a.distribute_time END,customer_reject_reason=v.reason,customer_note=v.note,distributed_at=CASE WHEN v.changed OR a.distributed_at IS NULL THEN now() ELSE a.distributed_at END,distribution_batch_id=CASE WHEN v.changed OR a.distribution_batch_id IS NULL THEN $1 ELSE a.distribution_batch_id END,customer_manual=CASE WHEN a.id=ANY($7::bigint[]) THEN false ELSE a.customer_manual END FROM unnest($2::bigint[],$3::text[],$4::text[],$5::text[],$6::text[],$8::timestamptz[],$9::bool[]) AS v(id,level,audit,reason,note,dist,changed) WHERE a.id=v.id AND a.status='EXPORTED'`, res.BatchId, ids, levels, audits, reasons, notes, editIDs, times, changed)
		if err != nil {
			return nil, err
		}
		res.Synced = int(tag.RowsAffected())
		res.Overwritten = len(editIDs)
	}
	if _, err := tx.Exec(ctx, `UPDATE distribution_batches SET synced=$2 WHERE id=$1`, res.BatchId, res.Synced); err != nil {
		return nil, err
	}
	if err := platform.Audit(ctx, tx, u, "分发确认", map[string]any{"batch_id": res.BatchId, "total": res.Total, "matched": res.Matched, "synced": res.Synced, "approved": res.Approved, "rejected": res.Rejected, "skipped_manual": res.SkippedManual, "skipped_unexported": res.SkippedUnexported, "overwritten": res.Overwritten}); err != nil {
		return nil, err
	}
	res.rows = rows
	for i := range res.rows {
		row := &res.rows[i]
		if !row.MatchedFromAccounts || !row.MatchedExported {
			continue
		}
		if up, accepted := updates[row.MatchedInternalId]; accepted {
			row.Level, row.AuditStatus = up.row.Level, up.row.AuditStatus
			row.RejectReason, row.Note = up.row.RejectReason, up.row.Note
		} else if saved := row.CurrentRating; saved != nil {
			row.Level, row.AuditStatus = saved.Level, saved.AuditStatus
			row.RejectReason, row.Note = saved.RejectReason, saved.Note
		}
	}
	return res, nil
}

func Confirm(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var req DistributionSyncRequest
	if err := platform.Decode(r, &req); err != nil {
		return err
	}
	var result *DistributionConfirmResult
	if err := platform.HeavyTransaction(r.Context(), u, platform.Invalid("已有分发正在写入"), func(tx pgx.Tx) error {
		var e error
		result, e = confirmDistributionData(r.Context(), tx, u, req)
		return e
	}); err != nil {
		return err
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, result)
	return nil
}

const distributionBatchColumns = `b.id,b.filename,b.total,b.matched,b.synced,b.approved,b.rejected,b.created_at,u.nickname actor_name,to_char(b.batch_day,'YYYY-MM-DD') batch_day,b.day_seq,to_char(b.batch_day,'YYYY-MM-DD') || ' 第' || b.day_seq::text || '批' batch_label`

func Batches(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var out []map[string]any
	if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT `+distributionBatchColumns+` FROM distribution_batches b JOIN users u ON u.id=b.actor_id ORDER BY b.id DESC LIMIT 100`)
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	}); err != nil {
		return err
	}
	platform.Respond(w, 200, out)
	return nil
}
