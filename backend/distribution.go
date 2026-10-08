package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

// DistributionRow 客户评级表单行数据及库内对准结果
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

	// 库内匹配对准信息
	Matched           bool   `json:"matched"`
	MatchedOrgId      int64  `json:"matched_org_id"`
	MatchedOrgName    string `json:"matched_org_name"`
	MatchedReporter   string `json:"matched_reporter"`
	MatchedCategory   string `json:"matched_category"`
	MatchedInternalId   int64 `json:"matched_internal_id"`
	MatchedFromAccounts bool  `json:"matched_from_accounts"`
}

// DistributionSummary 汇总统计信息
type DistributionSummary struct {
	TotalRows         int                 `json:"total_rows"`
	MatchedRows       int                 `json:"matched_rows"`
	UnmatchedRows     int                 `json:"unmatched_rows"`
	ApprovedRows      int                 `json:"approved_rows"`
	RejectedRows      int                 `json:"rejected_rows"`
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
}

type DistributionMatchResult struct {
	Summary DistributionSummary `json:"summary"`
	Rows    []DistributionRow   `json:"rows"`
}

// 缓存账号快速索引信息
type internalAccountInfo struct {
	id        int64
	orgId     int64
	orgName   string
	platform  string
	nickname  string
	accountId string
	homepage  string
	urlKey    string
	reporter     string
	category     string
	fromAccounts bool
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
	return "", invalid("样本文件未找到，请直接上传客户评级 Excel")
}

// 加载库内账号建立索引（支持 accounts 与 source_rows）
func loadAccountIndexes(ctx context.Context, tx pgx.Tx) (map[string]internalAccountInfo, map[string]internalAccountInfo, map[string]internalAccountInfo, error) {
	byUrlKey := make(map[string]internalAccountInfo)
	byPlatformId := make(map[string]internalAccountInfo)
	byPlatformNick := make(map[string]internalAccountInfo)

	// 1. 查询 accounts 表
	rows, err := tx.Query(ctx, `
		SELECT a.id, a.org_id, o.name, a.platform, a.nickname, a.account_id, a.homepage, a.url_key, a.reporter, a.category
		FROM accounts a
		JOIN organizations o ON o.id = a.org_id
		ORDER BY a.id ASC
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var info internalAccountInfo
			if scanErr := rows.Scan(&info.id, &info.orgId, &info.orgName, &info.platform, &info.nickname, &info.accountId, &info.homepage, &info.urlKey, &info.reporter, &info.category); scanErr == nil {
				info.fromAccounts = true
				if info.urlKey != "" {
					byUrlKey[info.urlKey] = info
				}
				pId := strings.TrimSpace(info.platform) + "|" + strings.ToLower(strings.TrimSpace(info.accountId))
				if info.accountId != "" {
					byPlatformId[pId] = info
				}
				pNick := strings.TrimSpace(info.platform) + "|" + strings.TrimSpace(info.nickname)
				if info.nickname != "" {
					byPlatformNick[pNick] = info
				}
			}
		}
	}

	// 2. 补充查询 source_rows 表中历史数据或提报数据（补充 accounts 中不存在的记录）
	sRows, err := tx.Query(ctx, `
		SELECT s.id, s.org_id, o.name, s.platform, s.nickname, s.account_id, s.homepage, s.url_key, s.reporter, s.category
		FROM source_rows s
		JOIN organizations o ON o.id = s.org_id
		ORDER BY s.id ASC
	`)
	if err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var info internalAccountInfo
			if scanErr := sRows.Scan(&info.id, &info.orgId, &info.orgName, &info.platform, &info.nickname, &info.accountId, &info.homepage, &info.urlKey, &info.reporter, &info.category); scanErr == nil {
				info.fromAccounts = false
				if info.urlKey != "" {
					if _, exists := byUrlKey[info.urlKey]; !exists {
						byUrlKey[info.urlKey] = info
					}
				}
				pId := strings.TrimSpace(info.platform) + "|" + strings.ToLower(strings.TrimSpace(info.accountId))
				if info.accountId != "" {
					if _, exists := byPlatformId[pId]; !exists {
						byPlatformId[pId] = info
					}
				}
				pNick := strings.TrimSpace(info.platform) + "|" + strings.TrimSpace(info.nickname)
				if info.nickname != "" {
					if _, exists := byPlatformNick[pNick]; !exists {
						byPlatformNick[pNick] = info
					}
				}
			}
		}
	}

	return byUrlKey, byPlatformId, byPlatformNick, nil
}

// matchDistributionData 执行 Excel 评级数据解析与库内对准
func matchDistributionData(ctx context.Context, tx pgx.Tx, f *excelize.File) (*DistributionMatchResult, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, invalid("Excel 工作簿未包含有效工作表")
	}
	sheetName := sheets[0]

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, invalid("读取工作表数据失败: " + err.Error())
	}
	if len(rows) < 2 {
		return nil, invalid("表格行数不足，请确保包含表头和数据行")
	}
	if len(rows) > 300001 {
		return nil, invalid("单批最多 30 万行")
	}

	// 解析表头映射
	headerRow := rows[0]
	colIdx := make(map[string]int)
	for i, h := range headerRow {
		cleanH := strings.TrimSpace(h)
		colIdx[cleanH] = i
	}

	getVal := func(row []string, key string, altKeys ...string) string {
		if idx, ok := colIdx[key]; ok && idx < len(row) {
			return strings.TrimSpace(row[idx])
		}
		for _, alt := range altKeys {
			if idx, ok := colIdx[alt]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
		}
		return ""
	}

	// 加载库内索引
	byUrlKey, byPlatformId, byPlatformNick, err := loadAccountIndexes(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("加载库内账号索引失败: %w", err)
	}

	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	currentDay := time.Now().In(zone).Format("2006-01-02")

	var matchedRows, unmatchedRows, approvedRows, rejectedRows int
	levelStats := make(map[string]int)
	orgStatsMap := make(map[int64]*OrgDistributeStat)

	var distRows []DistributionRow

	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		// 检查是否空行
		allEmpty := true
		for _, v := range row {
			if strings.TrimSpace(v) != "" {
				allEmpty = false
				break
			}
		}
		if allEmpty {
			continue
		}

		platform := getVal(row, "平台")
		nick := getVal(row, "账号昵称", "昵称")
		home := getVal(row, "主页链接", "主页")
		accId := getVal(row, "小红书号/抖音号", "账号ID", "账号id", "id", "ID")
		level := getVal(row, "账号等级", "等级")
		auditStatus := getVal(row, "审核状态")
		dupStatus := getVal(row, "重复状态")
		followers := getVal(row, "粉丝总数", "粉丝量")
		works := getVal(row, "作品总数", "作品数")
		invalidStatus := getVal(row, "是否失效数据")
		if invalidStatus == "" {
			invalidStatus = "正常"
		}
		dupAcross := getVal(row, "跨平台昵称重复")
		if dupAcross == "" {
			dupAcross = "正常"
		}
		submitTime := getVal(row, "提交时间", "原提报日期", "提报日期")
		uploadStatus := getVal(row, "上传状态")
		if uploadStatus == "" {
			uploadStatus = "未上传"
		}
		rejectReason := getVal(row, "机审不通过原因", "不通过原因", "失败原因")
		if rejectReason == "" {
			rejectReason = "-"
		}
		note := getVal(row, "备注")
		distTime := getVal(row, "分发时间")
		if distTime == "" || strings.Contains(distTime, "北京时间") {
			distTime = currentDay
		}

		// 规范化 URL 查重 Key
		var urlKey string
		if home != "" {
			_, normKey, normErr := normalizeURL(home)
			if normErr == nil {
				urlKey = normKey
			} else {
				// 容错：如果链接带有额外参数，简单截取主路径匹配
				cleanHome := strings.Split(home, "?")[0]
				_, normKey2, normErr2 := normalizeURL(cleanHome)
				if normErr2 == nil {
					urlKey = normKey2
				}
			}
		}

		// 匹配库内账号
		var matchedInfo internalAccountInfo
		var isMatched bool

		// 1. URL 匹配
		if urlKey != "" {
			if info, ok := byUrlKey[urlKey]; ok {
				matchedInfo = info
				isMatched = true
			}
		}

		// 2. 平台 + 账号 ID 匹配
		if !isMatched && accId != "" {
			var pSearch string
			if platform != "" {
				pSearch = platform
			} else if matchedInfo.platform != "" {
				pSearch = matchedInfo.platform
			}
			if pSearch != "" {
				key := pSearch + "|" + strings.ToLower(accId)
				if info, ok := byPlatformId[key]; ok {
					matchedInfo = info
					isMatched = true
				}
			} else {
				// 尝试抖音和小红书
				if info, ok := byPlatformId["抖音|"+strings.ToLower(accId)]; ok {
					matchedInfo = info
					isMatched = true
				} else if info, ok := byPlatformId["小红书|"+strings.ToLower(accId)]; ok {
					matchedInfo = info
					isMatched = true
				}
			}
		}

		// 3. 平台 + 昵称 匹配
		if !isMatched && nick != "" && platform != "" {
			key := platform + "|" + nick
			if info, ok := byPlatformNick[key]; ok {
				matchedInfo = info
				isMatched = true
			}
		}

		// 补全平台
		if platform == "" && matchedInfo.platform != "" {
			platform = matchedInfo.platform
		}
		if platform == "" {
			if strings.Contains(home, "xiaohongshu.com") {
				platform = "小红书"
			} else if strings.Contains(home, "douyin.com") {
				platform = "抖音"
			}
		}

		if auditStatus == "" {
			if level == "D" || (rejectReason != "-" && rejectReason != "") {
				auditStatus = "审核不通过"
			} else if level != "" {
				auditStatus = "审核通过"
			} else {
				auditStatus = "待定"
			}
		}
		if dupStatus == "" {
			dupStatus = "正常"
		}

		if isMatched {
			matchedRows++
			stat, ok := orgStatsMap[matchedInfo.orgId]
			if !ok {
				stat = &OrgDistributeStat{
					OrgId:   matchedInfo.orgId,
					OrgName: matchedInfo.orgName,
				}
				orgStatsMap[matchedInfo.orgId] = stat
			}
			stat.Total++
			if auditStatus == "审核通过" {
				stat.Approved++
			} else if auditStatus == "审核不通过" {
				stat.Rejected++
			}
		} else {
			unmatchedRows++
		}

		if auditStatus == "审核通过" {
			approvedRows++
		} else if auditStatus == "审核不通过" {
			rejectedRows++
		}

		if level != "" {
			levelStats[level]++
		}

		dRow := DistributionRow{
			RowNo:             len(distRows) + 1,
			Platform:          platform,
			InvalidStatus:     invalidStatus,
			Nickname:          nick,
			Homepage:          home,
			DupAcrossPlatform: dupAcross,
			AccountId:         accId,
			Level:             level,
			Followers:         followers,
			Works:             works,
			AuditStatus:       auditStatus,
			DupStatus:         dupStatus,
			SubmitTime:        submitTime,
			UploadStatus:      uploadStatus,
			RejectReason:      rejectReason,
			Note:              note,
			DistributeTime:    distTime,

			Matched:           isMatched,
			MatchedOrgId:      matchedInfo.orgId,
			MatchedOrgName:    matchedInfo.orgName,
			MatchedReporter:   matchedInfo.reporter,
			MatchedCategory:   matchedInfo.category,
			MatchedInternalId:   matchedInfo.id,
			MatchedFromAccounts: isMatched && matchedInfo.fromAccounts,
		}

		distRows = append(distRows, dRow)
	}

	orgStatsList := make([]OrgDistributeStat, 0, len(orgStatsMap))
	for _, stat := range orgStatsMap {
		orgStatsList = append(orgStatsList, *stat)
	}

	result := &DistributionMatchResult{
		Summary: DistributionSummary{
			TotalRows:     len(distRows),
			MatchedRows:   matchedRows,
			UnmatchedRows: unmatchedRows,
			ApprovedRows:  approvedRows,
			RejectedRows:  rejectedRows,
			LevelStats:    levelStats,
			OrgStats:      orgStatsList,
			HighlightColumns: []string{
				"账号昵称", "主页链接", "小红书号/抖音号", "账号等级",
				"审核状态", "重复状态", "机审不通过原因", "备注", "分发时间",
			},
			CurrentBeijingDay: currentDay,
		},
		Rows: distRows,
	}

	return result, nil
}

// distributionMatch 接口：处理文件上传并对准
func distributionMatch(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}

	sampleKind := r.URL.Query().Get("sample")
	var f *excelize.File
	var err error

	if sampleKind == "pass" || sampleKind == "fail" {
		if !distributionSamplesEnabled() {
			return invalid("样本载入已禁用，请直接上传客户评级 Excel")
		}
		targetFile, sampleErr := distributionSampleFile(sampleKind)
		if sampleErr != nil {
			return sampleErr
		}
		f, err = excelize.OpenFile(targetFile)
		if err != nil {
			return invalid("打开样本文件失败: " + err.Error())
		}
	} else {
		// 普通文件上传
		if e := r.ParseMultipartForm(50 << 20); e != nil {
			return invalid("文件上传失败，文件不得超过 50MB")
		}
		defer r.MultipartForm.RemoveAll()
		file, h, uploadErr := r.FormFile("file")
		if uploadErr != nil {
			return invalid("请选择上传的客户评级 Excel 工作簿")
		}
		defer file.Close()
		if strings.ToLower(filepath.Ext(h.Filename)) != ".xlsx" || h.Size > 50<<20 {
			return invalid("仅支持不超过 50MB 的 .xlsx 文件")
		}

		f, err = excelize.OpenReader(file)
		if err != nil {
			return invalid("解析 Excel 文件失败，请确认格式为 .xlsx")
		}
	}
	defer f.Close()

	var result *DistributionMatchResult
	if err := transaction(r.Context(), u, func(tx pgx.Tx) error {
		var matchErr error
		result, matchErr = matchDistributionData(r.Context(), tx, f)
		return matchErr
	}); err != nil {
		return err
	}

	respond(w, 200, result)
	return nil
}

// DistributionSyncRequest 确认分发 / 导出同步请求体
type DistributionSyncRequest struct {
	Rows          []DistributionRow `json:"rows"`
	FilterOrg     string            `json:"filter_org"`
	FilterStatus  string            `json:"filter_status"`
	FilterLevel   string            `json:"filter_level"`
	Filename      string            `json:"filename"`
}

// DistributionExportRequest 导出请求体
type DistributionExportRequest struct {
	Rows          []DistributionRow `json:"rows"`
	FilterOrg     string            `json:"filter_org"`
	FilterStatus  string            `json:"filter_status"`
	FilterLevel   string            `json:"filter_level"`
	IncludeOrgCol bool              `json:"include_org_col"`
	SyncOnExport  bool              `json:"sync_on_export"`
	Filename      string            `json:"filename"`
}

type DistributionConfirmResult struct {
	BatchId  int64 `json:"batch_id"`
	Total    int   `json:"total"`
	Matched  int   `json:"matched"`
	Synced   int   `json:"synced"`
	Approved int   `json:"approved"`
	Rejected int   `json:"rejected"`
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
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "北京时间") {
		return fallback
	}
	for _, layout := range []string{"2006-01-02 HH:mm:ss", "2006-01-02", "2006/01/02"} {
		if t, err := time.ParseInLocation(layout, raw, zone); err == nil {
			return t
		}
	}
	return fallback
}

func confirmDistributionData(ctx context.Context, tx pgx.Tx, u User, req DistributionSyncRequest) (*DistributionConfirmResult, error) {
	rows := filterDistributionRows(req.Rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)
	if len(rows) == 0 {
		return nil, invalid("当前筛选条件下没有可确认分发的数据")
	}
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Now().In(zone)
	var matched, synced, approved, rejected int
	for _, row := range rows {
		if row.Matched {
			matched++
		}
		if row.AuditStatus == "审核通过" {
			approved++
		} else if row.AuditStatus == "审核不通过" {
			rejected++
		}
	}
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "客户评级分发表"
	}
	var batchId int64
	if e := tx.QueryRow(ctx, `INSERT INTO distribution_batches(actor_id,filename,total,matched,synced,approved,rejected) VALUES($1,$2,$3,$4,0,$5,$6) RETURNING id`, u.ID, filename, len(rows), matched, approved, rejected).Scan(&batchId); e != nil {
		return nil, e
	}
	for _, row := range rows {
		snapshot, e := json.Marshal(row)
		if e != nil {
			return nil, e
		}
		var accountId *int64
		if row.Matched && row.MatchedFromAccounts && row.MatchedInternalId > 0 {
			accountId = &row.MatchedInternalId
		}
		if _, e = tx.Exec(ctx, `INSERT INTO distribution_items(batch_id,account_id,row_no,matched,snapshot) VALUES($1,$2,$3,$4,$5)`, batchId, accountId, row.RowNo, row.Matched, snapshot); e != nil {
			return nil, e
		}
		if accountId != nil {
			distTime := parseDistributeTime(row.DistributeTime, now)
			tag, e := tx.Exec(ctx, `UPDATE accounts SET customer_level=$2,customer_audit_status=$3,distribute_time=$4,customer_reject_reason=$5,customer_note=$6,distributed_at=now(),distribution_batch_id=$7 WHERE id=$1`, *accountId, row.Level, row.AuditStatus, distTime, row.RejectReason, row.Note, batchId)
			if e != nil {
				return nil, e
			}
			if tag.RowsAffected() > 0 {
				synced++
			}
		}
	}
	if _, e := tx.Exec(ctx, `UPDATE distribution_batches SET synced=$2 WHERE id=$1`, batchId, synced); e != nil {
		return nil, e
	}
	if e := audit(ctx, tx, u, "分发确认", map[string]any{"batch_id": batchId, "total": len(rows), "matched": matched, "synced": synced, "approved": approved, "rejected": rejected}); e != nil {
		return nil, e
	}
	return &DistributionConfirmResult{BatchId: batchId, Total: len(rows), Matched: matched, Synced: synced, Approved: approved, Rejected: rejected}, nil
}

func distributionConfirm(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	var req DistributionSyncRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	var result *DistributionConfirmResult
	if err := transaction(r.Context(), u, func(tx pgx.Tx) error {
		var confirmErr error
		result, confirmErr = confirmDistributionData(r.Context(), tx, u, req)
		return confirmErr
	}); err != nil {
		return err
	}
	respond(w, 200, result)
	return nil
}

func distributionBatches(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	rows, err := db.Query(r.Context(), `SELECT b.id,b.filename,b.total,b.matched,b.synced,b.approved,b.rejected,b.created_at,u.nickname actor_name FROM distribution_batches b JOIN users u ON u.id=b.actor_id ORDER BY b.id DESC LIMIT 100`)
	if err != nil {
		return err
	}
	out, err := records(rows)
	if err != nil {
		return err
	}
	respond(w, 200, out)
	return nil
}

func distributionBatchDetail(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	var batch map[string]any
	if err := transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT b.id,b.filename,b.total,b.matched,b.synced,b.approved,b.rejected,b.created_at,u.nickname actor_name FROM distribution_batches b JOIN users u ON u.id=b.actor_id WHERE b.id=$1`, pathID(r))
		if e != nil {
			return e
		}
		list, e := records(rows)
		if e != nil {
			return e
		}
		if len(list) == 0 {
			return pgx.ErrNoRows
		}
		batch = list[0]
		itemRows, e := tx.Query(r.Context(), `SELECT id,account_id,row_no,matched,snapshot FROM distribution_items WHERE batch_id=$1 ORDER BY row_no`, pathID(r))
		if e != nil {
			return e
		}
		items, e := records(itemRows)
		if e != nil {
			return e
		}
		batch["items"] = items
		return nil
	}); err != nil {
		return err
	}
	respond(w, 200, batch)
	return nil
}

func distributionStandardHeaders() []string {
	return []string{
		"序号", "平台", "是否失效数据", "账号昵称", "主页链接",
		"跨平台昵称重复", "小红书号/抖音号", "账号等级", "粉丝总数", "作品总数",
		"审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因",
		"备注", "分发时间",
	}
}

func distributionYellowHeaderCols() map[int]bool {
	return map[int]bool{
		4: true, 5: true, 7: true, 8: true, 11: true, 12: true, 15: true, 16: true, 17: true,
	}
}

func writeDistributionHeaderRow(f *excelize.File, sheetName string, headers []string) error {
	yellowHeaderCols := distributionYellowHeaderCols()
	colWidths := map[string]float64{
		"A": 10.0, "B": 12.0, "C": 14.0, "D": 22.0, "E": 36.0,
		"F": 16.0, "G": 20.0, "H": 12.0, "I": 14.0, "J": 14.0,
		"K": 16.0, "L": 14.0, "M": 22.0, "N": 14.0, "O": 32.0,
		"P": 30.0, "Q": 18.0,
	}
	for col, width := range colWidths {
		if err := f.SetColWidth(sheetName, col, col, width); err != nil {
			return err
		}
	}
	yellowHeaderStyle, err := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#FFFF00"}, Pattern: 1},
		Font: &excelize.Font{Bold: true, Family: "Microsoft YaHei", Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#D0D0D0", Style: 1}, {Type: "top", Color: "#D0D0D0", Style: 1},
			{Type: "bottom", Color: "#D0D0D0", Style: 1}, {Type: "right", Color: "#D0D0D0", Style: 1},
		},
	})
	if err != nil {
		return err
	}
	normalHeaderStyle, err := f.NewStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#F2F4F7"}, Pattern: 1},
		Font: &excelize.Font{Bold: true, Family: "Microsoft YaHei", Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#D0D0D0", Style: 1}, {Type: "top", Color: "#D0D0D0", Style: 1},
			{Type: "bottom", Color: "#D0D0D0", Style: 1}, {Type: "right", Color: "#D0D0D0", Style: 1},
		},
	})
	if err != nil {
		return err
	}
	for cIdx, h := range headers {
		colLetter, _ := excelize.ColumnNumberToName(cIdx + 1)
		cellAxis := fmt.Sprintf("%s1", colLetter)
		if err := f.SetCellValue(sheetName, cellAxis, h); err != nil {
			return err
		}
		if yellowHeaderCols[cIdx+1] {
			if err := f.SetCellStyle(sheetName, cellAxis, cellAxis, yellowHeaderStyle); err != nil {
				return err
			}
		} else if err := f.SetCellStyle(sheetName, cellAxis, cellAxis, normalHeaderStyle); err != nil {
			return err
		}
	}
	return f.SetRowHeight(sheetName, 1, 26.0)
}

func distributionTemplate(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}
	f := excelize.NewFile()
	defer f.Close()
	sheetName := "Sheet1"
	if err := writeDistributionHeaderRow(f, sheetName, distributionStandardHeaders()); err != nil {
		return err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="distribution-template.xlsx"`)
	w.WriteHeader(200)
	w.Write(buf.Bytes())
	return nil
}

// distributionExport 接口：生成与桌面标准格式及黄色标黄完全一致的 Excel 文件
func distributionExport(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() && u.Role != "SUPER_ADMIN" {
		return errForbidden
	}

	var req DistributionExportRequest
	if err := decode(r, &req); err != nil {
		return err
	}

	if req.SyncOnExport {
		var confirmResult *DistributionConfirmResult
		if err := transaction(r.Context(), u, func(tx pgx.Tx) error {
			var confirmErr error
			confirmResult, confirmErr = confirmDistributionData(r.Context(), tx, u, DistributionSyncRequest{
				Rows: req.Rows, FilterOrg: req.FilterOrg, FilterStatus: req.FilterStatus, FilterLevel: req.FilterLevel, Filename: req.Filename,
			})
			return confirmErr
		}); err != nil {
			return err
		}
		if confirmResult.Synced == 0 && confirmResult.Matched > 0 {
			return invalid("导出同步失败：没有可写回的库内账号")
		}
	}

	exportRows := filterDistributionRows(req.Rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)

	f := excelize.NewFile()
	defer f.Close()

	sheetName := "Sheet1"
	f.SetSheetName("Sheet1", sheetName)

	headers := distributionStandardHeaders()
	if req.IncludeOrgCol {
		headers = append(headers, "匹配机构", "提报人")
	}
	if err := writeDistributionHeaderRow(f, sheetName, headers); err != nil {
		return err
	}
	if req.IncludeOrgCol {
		if err := f.SetColWidth(sheetName, "R", "S", 20.0); err != nil {
			return err
		}
	}

	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	currentDay := time.Now().In(zone).Format("2006-01-02")

	// 写入数据
	currentRow := 2
	exportedNo := 1
	for _, row := range exportRows {
		distTime := row.DistributeTime
		if distTime == "" || strings.Contains(distTime, "北京时间") {
			distTime = currentDay
		}

		vals := []any{
			exportedNo,
			row.Platform,
			row.InvalidStatus,
			row.Nickname,
			row.Homepage,
			row.DupAcrossPlatform,
			row.AccountId,
			row.Level,
			row.Followers,
			row.Works,
			row.AuditStatus,
			row.DupStatus,
			row.SubmitTime,
			row.UploadStatus,
			row.RejectReason,
			row.Note,
			distTime,
		}
		if req.IncludeOrgCol {
			orgDisplay := row.MatchedOrgName
			if !row.Matched {
				orgDisplay = "库外未匹配"
			}
			vals = append(vals, orgDisplay, row.MatchedReporter)
		}

		for cIdx, val := range vals {
			colLetter, _ := excelize.ColumnNumberToName(cIdx + 1)
			cellAxis := fmt.Sprintf("%s%d", colLetter, currentRow)
			f.SetCellValue(sheetName, cellAxis, val)
		}

		currentRow++
		exportedNo++
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return fmt.Errorf("生成 Excel 数据流失败: %w", err)
	}

	fileName := fmt.Sprintf("账号数据分发表-%s.xlsx", currentDay)
	if req.FilterOrg != "" && req.FilterOrg != "ALL" {
		fileName = fmt.Sprintf("账号数据分发-%s-%s.xlsx", req.FilterOrg, currentDay)
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.WriteHeader(200)
	w.Write(buf.Bytes())
	return nil
}
