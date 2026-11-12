package distribution

import (
	"beike/internal/importjob"
	"beike/internal/platform"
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
type DistributionRow struct {
	RowNo             int    `json:"row_no"`
	Platform          string `json:"platform"`
	InvalidStatus     string `json:"invalid_status"`
	Nickname          string `json:"nickname"`
	Homepage          string `json:"homepage"`
	DupAcrossPlatform string `json:"dup_across_platform"`
	AccountId         string `json:"account_id"`
	Level             string `json:"level"`
	Followers         string `json:"followers"`
	Works             string `json:"works"`
	AuditStatus       string `json:"audit_status"`
	DupStatus         string `json:"dup_status"`
	SubmitTime        string `json:"submit_time"`
	UploadStatus      string `json:"upload_status"`
	RejectReason      string `json:"reject_reason"`
	Note              string `json:"note"`
	DistributeTime    string `json:"distribute_time"`

	// 库内匹配结果。以下字段只由服务端计算，客户端回传的值一律忽略。
	Matched             bool   `json:"matched"`
	MatchedOrgId        int64  `json:"matched_org_id"`
	MatchedOrgName      string `json:"matched_org_name"`
	MatchedReporter     string `json:"matched_reporter"`
	MatchedCategory     string `json:"matched_category"`
	MatchedInternalId   int64  `json:"matched_internal_id"`
	MatchedFromAccounts bool   `json:"matched_from_accounts"`
	MatchedExported     bool   `json:"matched_exported"`

	// 该账号曾被高级管理员人工修正，且评级表数值与库内不同。
	Conflict      bool           `json:"conflict"`
	CurrentRating *CustomerState `json:"current_rating,omitempty"`
}

// CustomerState 账号当前的客户评级字段。
type CustomerState struct {
	Level        string `json:"level"`
	AuditStatus  string `json:"audit_status"`
	RejectReason string `json:"reject_reason"`
	Note         string `json:"note"`
}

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
		selectSQL: `SELECT x.id,x.org_id,o.name,x.platform,x.nickname,x.account_id,x.homepage,x.url_key,x.reporter,x.category,x.customer_manual,x.customer_level,x.customer_audit_status,x.customer_reject_reason,x.customer_note,x.status='EXPORTED' FROM accounts x JOIN organizations o ON o.id=x.org_id `,
		order:     ` ORDER BY (x.status='REJECTED'), x.id DESC`,
		accounts:  true,
	},
	{
		selectSQL: `SELECT x.id,x.org_id,o.name,x.platform,x.nickname,x.account_id,x.homepage,x.url_key,x.reporter,x.category,false,'','','','',false FROM source_rows x JOIN organizations o ON o.id=x.org_id `,
		order:     ` ORDER BY x.id ASC`,
	},
}

// lookupIndex 按主页链接、平台+ID、平台+昵称索引同一来源的记录。
type lookupIndex struct {
	byURL  map[string]internalAccountInfo
	byID   map[string]internalAccountInfo
	byNick map[string]internalAccountInfo
}

func newLookupIndex() lookupIndex {
	return lookupIndex{
		byURL:  map[string]internalAccountInfo{},
		byID:   map[string]internalAccountInfo{},
		byNick: map[string]internalAccountInfo{},
	}
}

// accountIndex 把账号库和历史库分开。同一行先在账号库的三个键里找，都没有才回落历史库。
type accountIndex struct {
	accounts lookupIndex
	history  lookupIndex
}

func putFirst(m map[string]internalAccountInfo, key string, info internalAccountInfo) {
	if _, ok := m[key]; !ok {
		m[key] = info
	}
}

func idKey(plat, id string) string {
	return strings.TrimSpace(plat) + "|" + strings.ToLower(strings.TrimSpace(id))
}

func nickKey(plat, nick string) string {
	return strings.TrimSpace(plat) + "|" + strings.TrimSpace(nick)
}

func scanMatchRows(rows pgx.Rows, fromAccounts bool, collect func(internalAccountInfo)) error {
	defer rows.Close()
	for rows.Next() {
		var info internalAccountInfo
		if err := rows.Scan(&info.id, &info.orgId, &info.orgName, &info.platform, &info.nickname, &info.accountId, &info.homepage, &info.urlKey, &info.reporter, &info.category, &info.manual, &info.rating.Level, &info.rating.AuditStatus, &info.rating.RejectReason, &info.rating.Note, &info.exported); err != nil {
			return err
		}
		info.fromAccounts = fromAccounts
		collect(info)
	}
	return rows.Err()
}

// rowMatchPlatforms 返回按 ID 匹配时需要尝试的平台。
func rowMatchPlatforms(plat string) []string {
	if p := strings.TrimSpace(plat); p != "" {
		return []string{p}
	}
	return []string{"抖音", "小红书", "B站"}
}

// distributionURLKey 把评级表里的主页链接规范成查重键；带多余参数时容错重试。
func distributionURLKey(home string) string {
	if home == "" {
		return ""
	}
	if _, key, err := importjob.NormalizeURL(home); err == nil {
		return key
	}
	if _, key, err := importjob.NormalizeURL(strings.Split(home, "?")[0]); err == nil {
		return key
	}
	return ""
}

type matchKeys struct {
	urls              []string
	idPlat, idVal     []string
	nickPlat, nickVal []string
}

func collectMatchKeys(rows []DistributionRow) matchKeys {
	urlSet := map[string]bool{}
	idSeen := map[string]bool{}
	nickSeen := map[string]bool{}
	var keys matchKeys
	for _, row := range rows {
		if k := distributionURLKey(row.Homepage); k != "" {
			urlSet[k] = true
		}
		if id := strings.TrimSpace(row.AccountId); id != "" {
			for _, p := range rowMatchPlatforms(row.Platform) {
				key := idKey(p, id)
				if !idSeen[key] {
					idSeen[key] = true
					keys.idPlat = append(keys.idPlat, p)
					keys.idVal = append(keys.idVal, strings.ToLower(id))
				}
			}
		}
		if p, n := strings.TrimSpace(row.Platform), strings.TrimSpace(row.Nickname); p != "" && n != "" {
			key := nickKey(p, n)
			if !nickSeen[key] {
				nickSeen[key] = true
				keys.nickPlat = append(keys.nickPlat, p)
				keys.nickVal = append(keys.nickVal, n)
			}
		}
	}
	keys.urls = make([]string, 0, len(urlSet))
	for k := range urlSet {
		keys.urls = append(keys.urls, k)
	}
	return keys
}

func fillLookup(ctx context.Context, tx pgx.Tx, table matchTable, dest *lookupIndex, keys matchKeys) error {
	if len(keys.urls) > 0 {
		rs, err := tx.Query(ctx, table.selectSQL+`WHERE x.url_key=ANY($1)`+table.order, keys.urls)
		if err != nil {
			return err
		}
		if err = scanMatchRows(rs, table.accounts, func(i internalAccountInfo) { putFirst(dest.byURL, i.urlKey, i) }); err != nil {
			return err
		}
	}
	if len(keys.idVal) > 0 {
		rs, err := tx.Query(ctx, table.selectSQL+`JOIN unnest($1::text[],$2::text[]) k(p,i) ON x.platform=k.p AND lower(x.account_id)=k.i`+table.order, keys.idPlat, keys.idVal)
		if err != nil {
			return err
		}
		if err = scanMatchRows(rs, table.accounts, func(i internalAccountInfo) { putFirst(dest.byID, idKey(i.platform, i.accountId), i) }); err != nil {
			return err
		}
	}
	if len(keys.nickVal) > 0 {
		rs, err := tx.Query(ctx, table.selectSQL+`JOIN unnest($1::text[],$2::text[]) k(p,n) ON x.platform=k.p AND x.nickname=k.n`+table.order, keys.nickPlat, keys.nickVal)
		if err != nil {
			return err
		}
		if err = scanMatchRows(rs, table.accounts, func(i internalAccountInfo) { putFirst(dest.byNick, nickKey(i.platform, i.nickname), i) }); err != nil {
			return err
		}
	}
	return nil
}

// loadAccountIndex 只查询评级表里出现过的键。先查账号库，只有没对上的行才查历史库。
func loadAccountIndex(ctx context.Context, tx pgx.Tx, rows []DistributionRow) (*accountIndex, error) {
	ix := &accountIndex{accounts: newLookupIndex(), history: newLookupIndex()}
	if err := fillLookup(ctx, tx, matchTables[0], &ix.accounts, collectMatchKeys(rows)); err != nil {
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
	if err := fillLookup(ctx, tx, matchTables[1], &ix.history, collectMatchKeys(unmatched)); err != nil {
		return nil, err
	}
	return ix, nil
}

// find 在同一来源内依次按主页链接、平台+ID、平台+昵称匹配。
func (ix lookupIndex) find(row DistributionRow) (internalAccountInfo, bool) {
	if k := distributionURLKey(row.Homepage); k != "" {
		if info, ok := ix.byURL[k]; ok {
			return info, true
		}
	}
	if id := strings.TrimSpace(row.AccountId); id != "" {
		for _, p := range rowMatchPlatforms(row.Platform) {
			if info, ok := ix.byID[idKey(p, id)]; ok {
				return info, true
			}
		}
	}
	if p, n := strings.TrimSpace(row.Platform), strings.TrimSpace(row.Nickname); p != "" && n != "" {
		if info, ok := ix.byNick[nickKey(p, n)]; ok {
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

// applyMatches 由服务端为每一行重新计算匹配信息（含人工修正冲突）。
func applyMatches(ctx context.Context, tx pgx.Tx, rows []DistributionRow) error {
	ix, err := loadAccountIndex(ctx, tx, rows)
	if err != nil {
		return fmt.Errorf("加载库内账号索引失败: %w", err)
	}
	for i := range rows {
		row := &rows[i]
		row.Matched, row.MatchedOrgId, row.MatchedOrgName = false, 0, ""
		row.MatchedReporter, row.MatchedCategory = "", ""
		row.MatchedInternalId, row.MatchedFromAccounts, row.MatchedExported = 0, false, false
		row.Conflict, row.CurrentRating = false, nil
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
			if info.manual && ratingDiffers(*row, cur) {
				row.Conflict = true
			}
		}
	}
	return nil
}

// ---------- Excel 解析 ----------

func rowIsEmpty(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func inferPlatform(home string) string {
	if site, _, err := importjob.NormalizeURL(home); err == nil {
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

func distributionCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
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
			if rowIsEmpty(row) {
				continue
			}
			if len(out) >= maxDistributionRows {
				return nil, platform.Invalid("单批最多 30 万行")
			}
			d := DistributionRow{
				RowNo:             len(out) + 1,
				Platform:          importjob.NormalizePlatform(distributionCell(row, 1)),
				InvalidStatus:     orDefault(distributionCell(row, 2), "正常"),
				Nickname:          distributionCell(row, 3),
				Homepage:          distributionCell(row, 4),
				DupAcrossPlatform: orDefault(distributionCell(row, 5), "正常"),
				AccountId:         distributionCell(row, 6),
				Level:             distributionCell(row, 7),
				Followers:         distributionCell(row, 8),
				Works:             distributionCell(row, 9),
				AuditStatus:       distributionCell(row, 10),
				DupStatus:         orDefault(distributionCell(row, 11), "正常"),
				SubmitTime:        distributionCell(row, 12),
				UploadStatus:      orDefault(distributionCell(row, 13), "未上传"),
				RejectReason:      orDefault(distributionCell(row, 14), "-"),
				Note:              distributionCell(row, 15),
				DistributeTime:    currentDay,
			}
			if d.Level == "未评级" {
				d.Level = ""
			}
			if d.AuditStatus == "" {
				d.AuditStatus = defaultAuditStatus(d.Level, d.RejectReason)
			}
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

// matchDistributionData 解析评级表并对准库内账号。
func matchDistributionData(ctx context.Context, tx pgx.Tx, f *excelize.File) (*DistributionMatchResult, error) {
	currentDay := time.Now().In(platform.Beijing).Format(platform.DateLayout)
	rows, err := parseDistributionRows(f, currentDay)
	if err != nil {
		return nil, err
	}
	if err = applyMatches(ctx, tx, rows); err != nil {
		return nil, err
	}
	return &DistributionMatchResult{Summary: summarizeDistribution(rows, currentDay), Rows: rows}, nil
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

	var result *DistributionMatchResult
	if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var e error
		result, e = matchDistributionData(r.Context(), tx, f)
		return e
	}); err != nil {
		return err
	}
	if !syncNow {
		platform.Respond(w, 200, result)
		return nil
	}
	var confirmed *DistributionConfirmResult
	if err := platform.HeavyTransaction(r.Context(), u, platform.Invalid("已有分发正在写入"), func(tx pgx.Tx) error {
		var e error
		confirmed, e = confirmDistributionData(r.Context(), tx, u, DistributionSyncRequest{
			Rows:         result.Rows,
			FilterOrg:    "ALL",
			FilterStatus: "ALL",
			FilterLevel:  "ALL",
			Filename:     filename,
		}, true)
		return e
	}); err != nil {
		return err
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, struct {
		*DistributionConfirmResult
		CurrentBeijingDay string `json:"current_beijing_day"`
	}{confirmed, result.Summary.CurrentBeijingDay})
	return nil
}

// ---------- 确认分发 ----------

// DistributionSyncRequest 确认分发 / 导出同步请求体。
type DistributionSyncRequest struct {
	Rows []DistributionRow `json:"rows"`
	// OverwriteAccountIDs 仅在评级表与人工修正冲突时生效。未列出的冲突账号保持人工结果。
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
	BatchId       int64  `json:"batch_id"`
	BatchDay      string `json:"batch_day"`
	DaySeq        int    `json:"day_seq"`
	BatchLabel    string `json:"batch_label"`
	Total         int    `json:"total"`
	Matched       int    `json:"matched"`
	Synced        int    `json:"synced"`
	Approved      int    `json:"approved"`
	Rejected      int    `json:"rejected"`
	SkippedManual int    `json:"skipped_manual"`
	Overwritten   int    `json:"overwritten"`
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

func confirmDistributionData(ctx context.Context, tx pgx.Tx, u platform.User, req DistributionSyncRequest, skipMatch bool) (*DistributionConfirmResult, error) {
	if len(req.Rows) > maxDistributionRows {
		return nil, platform.Invalid("单批最多 30 万行")
	}
	// 上传后立刻同步时，匹配已在同一次请求里算过，不再重跑。
	// 单独确认时必须由服务端按评级表内容重新计算，不信任客户端回传的账号 ID。
	if !skipMatch {
		if err := applyMatches(ctx, tx, req.Rows); err != nil {
			return nil, err
		}
	}
	rows := filterDistributionRows(req.Rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)
	if len(rows) == 0 {
		return nil, platform.Invalid("当前筛选条件下没有可确认分发的数据")
	}
	if err := rejectInvalidAudits(rows); err != nil {
		return nil, err
	}
	overwrite := map[int64]bool{}
	for _, id := range req.OverwriteAccountIDs {
		overwrite[id] = true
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
			res.SkippedManual++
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
	if err := tx.QueryRow(ctx, `INSERT INTO distribution_batches(actor_id,filename,total,matched,synced,approved,rejected,batch_day,day_seq) SELECT $1,$2,$3,$4,0,$5,$6,t.day,COALESCE((SELECT MAX(b.day_seq) FROM distribution_batches b WHERE b.batch_day=t.day),0)+1 FROM (SELECT ts,(ts AT TIME ZONE 'Asia/Shanghai')::date AS day FROM (SELECT clock_timestamp() AS ts) x) t RETURNING id,to_char(batch_day,'YYYY-MM-DD'),day_seq,to_char(batch_day,'YYYY-MM-DD') || ' 第' || day_seq::text || '批'`, u.ID, filename, len(rows), res.Matched, res.Approved, res.Rejected).Scan(&res.BatchId, &res.BatchDay, &res.DaySeq, &res.BatchLabel); err != nil {
		return nil, err
	}

	// 批量写入分发明细快照。
	rowNos := make([]int32, len(rows))
	accountIDs := make([]*int64, len(rows))
	matched := make([]bool, len(rows))
	snapshots := make([]string, len(rows))
	for i, row := range rows {
		snapshot, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		rowNos[i], matched[i], snapshots[i] = int32(row.RowNo), row.Matched, string(snapshot)
		if row.Matched && row.MatchedFromAccounts && row.MatchedInternalId > 0 {
			id := row.MatchedInternalId
			accountIDs[i] = &id
		}
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout','20000',true)`); err != nil {
		return nil, err
	}
	for _, span := range distributionInsertBounds(len(rowNos), distributionInsertBatch) {
		if _, err := tx.Exec(ctx, `INSERT INTO distribution_items(batch_id,account_id,row_no,matched,snapshot) SELECT $1,v.account_id,v.row_no,v.matched,v.snapshot::jsonb FROM unnest($2::bigint[],$3::int[],$4::bool[],$5::text[]) AS v(account_id,row_no,matched,snapshot)`, res.BatchId, accountIDs[span[0]:span[1]], rowNos[span[0]:span[1]], matched[span[0]:span[1]], snapshots[span[0]:span[1]]); err != nil {
			return nil, err
		}
	}

	if len(updates) > 0 {
		ids := make([]int64, 0, len(order))
		levels, audits, reasons, notes, times := []string{}, []string{}, []string{}, []string{}, []time.Time{}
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
		tag, err := tx.Exec(ctx, `UPDATE accounts a SET customer_level=v.level,customer_audit_status=v.audit,distribute_time=v.dist,customer_reject_reason=v.reason,customer_note=v.note,distributed_at=now(),distribution_batch_id=$1,customer_manual=CASE WHEN a.id=ANY($7::bigint[]) THEN false ELSE a.customer_manual END FROM unnest($2::bigint[],$3::text[],$4::text[],$5::text[],$6::text[],$8::timestamptz[]) AS v(id,level,audit,reason,note,dist) WHERE a.id=v.id AND a.status='EXPORTED'`, res.BatchId, ids, levels, audits, reasons, notes, editIDs, times)
		if err != nil {
			return nil, err
		}
		res.Synced = int(tag.RowsAffected())
		res.Overwritten = len(editIDs)
	}
	if _, err := tx.Exec(ctx, `UPDATE distribution_batches SET synced=$2 WHERE id=$1`, res.BatchId, res.Synced); err != nil {
		return nil, err
	}
	if err := platform.Audit(ctx, tx, u, "分发确认", map[string]any{"batch_id": res.BatchId, "total": res.Total, "matched": res.Matched, "synced": res.Synced, "approved": res.Approved, "rejected": res.Rejected, "skipped_manual": res.SkippedManual, "overwritten": res.Overwritten}); err != nil {
		return nil, err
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
		result, e = confirmDistributionData(r.Context(), tx, u, req, false)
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

func BatchDetail(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var batch map[string]any
	if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT `+distributionBatchColumns+` FROM distribution_batches b JOIN users u ON u.id=b.actor_id WHERE b.id=$1`, platform.PathID(r))
		if e != nil {
			return e
		}
		list, e := platform.Records(rows)
		if e != nil {
			return e
		}
		if len(list) == 0 {
			return pgx.ErrNoRows
		}
		batch = list[0]
		itemRows, e := tx.Query(r.Context(), `SELECT id,account_id,row_no,matched,snapshot FROM distribution_items WHERE batch_id=$1 ORDER BY row_no`, platform.PathID(r))
		if e != nil {
			return e
		}
		items, e := platform.Records(itemRows)
		if e != nil {
			return e
		}
		batch["items"] = items
		return nil
	}); err != nil {
		return err
	}
	platform.Respond(w, 200, batch)
	return nil
}
