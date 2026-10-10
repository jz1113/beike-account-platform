package backfill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"beike/internal/distribution"
	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

// errDryRun 让事务回滚，同时把已经算好的对账结果带回调用方。
var errDryRun = errors.New("dry-run")

// Options 是一次回填的输入。Now 为空时用当前时间，只影响「今天」的日期上限和没有提报日期的异常行。
type Options struct {
	File    string
	OrgID   int64
	ActorID int64
	DryRun  bool
	DataDir string
	Now     time.Time
}

// BatchSummary 是一个导入批次或交付批次的计数。
type BatchSummary struct {
	Day        string `json:"day"`
	ID         int64  `json:"id,omitempty"`
	Total      int    `json:"total"`
	Accepted   int    `json:"accepted"`
	Rejected   int    `json:"rejected"`
	Duplicates int    `json:"duplicates"`
	Keys       int    `json:"keys,omitempty"`
}

// ReclaimRecord 记录一条被转走的历史查重键。演练时不填写新行 id。
type ReclaimRecord struct {
	Platform        string `json:"platform"`
	Kind            string `json:"kind"`
	Key             string `json:"key"`
	FromSourceRowID int64  `json:"from_source_row_id"`
	ToSourceRowID   int64  `json:"to_source_row_id,omitempty"`
	ExportID        int64  `json:"export_id,omitempty"`
	SheetRow        int    `json:"sheet_row"`
}

// Report 是对账结果。正式写入后带有新建记录的 id；演练时这些 id 为空。
type Report struct {
	FileName             string          `json:"file_name"`
	FileHash             string          `json:"file_hash"`
	DryRun               bool            `json:"dry_run"`
	OrgID                int64           `json:"org_id"`
	ActorID              int64           `json:"actor_id"`
	Total                int             `json:"total"`
	Accepted             int             `json:"accepted"`
	Rejected             int             `json:"rejected"`
	DuplicateFile        int             `json:"duplicate_file"`
	DuplicateLibrary     int             `json:"duplicate_library"`
	PendingReview        int             `json:"pending_review"`
	ReadyExport          int             `json:"ready_export"`
	Exported             int             `json:"exported"`
	PendingDistribution  int             `json:"pending_distribution"`
	CustomerApproved     int             `json:"customer_approved"`
	CustomerRejected     int             `json:"customer_rejected"`
	ReclaimedRows        int             `json:"reclaimed_rows"`
	ReclaimedKeys        int             `json:"reclaimed_keys"`
	InsertedKeys         int             `json:"inserted_keys"`
	FollowersParsed      int             `json:"followers_parsed"`
	FollowersBlank       int             `json:"followers_blank"`
	BrokenHomepageKept   int             `json:"broken_homepage_kept"`
	PgyConverted         int             `json:"pgy_converted"`
	PlatformFromLink     int             `json:"platform_from_link"`
	BlockedByLiveAccount int             `json:"blocked_by_live_account"`
	ImportBatches        []BatchSummary  `json:"import_batches"`
	ExportBatches        []BatchSummary  `json:"export_batches"`
	DistributionBatchID  int64           `json:"distribution_batch_id,omitempty"`
	Reclaimed            []ReclaimRecord `json:"reclaimed"`
}

// Text 返回给人看的对账摘要。
func (r Report) Text() string {
	var b strings.Builder
	mode := "已写入"
	if r.DryRun {
		mode = "演练，未写入"
	}
	fmt.Fprintf(&b, "文件 %s（%s）\n", r.FileName, mode)
	fmt.Fprintf(&b, "总行数 %d；接受 %d；文件内重复 %d；查重库重复 %d；异常 %d\n", r.Total, r.Accepted, r.DuplicateFile, r.DuplicateLibrary, r.Rejected)
	fmt.Fprintf(&b, "账号 %d：待终审 %d；待导出 %d；已导出 %d\n", r.Accepted, r.PendingReview, r.ReadyExport, r.Exported)
	fmt.Fprintf(&b, "已导出中：待分发 %d；客户通过 %d；客户不通过 %d\n", r.PendingDistribution, r.CustomerApproved, r.CustomerRejected)
	fmt.Fprintf(&b, "捞回 %d 行、%d 个查重键；新登记查重键 %d\n", r.ReclaimedRows, r.ReclaimedKeys, r.InsertedKeys)
	fmt.Fprintf(&b, "粉丝量已换算 %d；记为— %d\n", r.FollowersParsed, r.FollowersBlank)
	fmt.Fprintf(&b, "损坏主页仅按 ID 收录 %d；蒲公英链接已转换 %d；按主页更正平台 %d；被有效账号挡住 %d\n", r.BrokenHomepageKept, r.PgyConverted, r.PlatformFromLink, r.BlockedByLiveAccount)
	fmt.Fprintf(&b, "导入批次 %d；交付批次 %d；分发批次 ", len(r.ImportBatches), len(r.ExportBatches))
	if r.DistributionBatchID > 0 || r.CustomerApproved+r.CustomerRejected > 0 {
		fmt.Fprintf(&b, "1（客户结果 %d）\n", r.CustomerApproved+r.CustomerRejected)
	} else {
		b.WriteString("0\n")
	}
	for _, batch := range r.ImportBatches {
		fmt.Fprintf(&b, "  导入 %s 共 %d，接受 %d，重复 %d，异常 %d\n", batch.Day, batch.Total, batch.Accepted, batch.Duplicates, batch.Rejected)
	}
	return b.String()
}

// Run 解析台账并在一个事务里写入。演练会完整执行后再回滚。
func Run(ctx context.Context, opt Options) (*Report, error) {
	if opt.OrgID <= 0 || opt.ActorID <= 0 {
		return nil, errors.New("必须指定机构和提报用户")
	}
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}
	today := beijingDate(opt.Now)
	rows, err := ParseFile(opt.File, today)
	if err != nil {
		return nil, err
	}
	hash, err := hashFile(opt.File)
	if err != nil {
		return nil, err
	}
	blob, created, err := stageBlob(opt.File, opt.DataDir, hash)
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if created && !committed {
			os.Remove(blob)
		}
	}()
	actor := platform.User{ID: opt.ActorID, OrgID: opt.OrgID, Role: platform.RoleSuperAdmin}
	var report *Report
	err = platform.Transaction(ctx, actor, func(tx pgx.Tx) error {
		var e error
		report, e = applyTx(ctx, tx, opt, today, rows, hash, blob)
		if e != nil {
			return e
		}
		if opt.DryRun {
			return errDryRun
		}
		return nil
	})
	if errors.Is(err, errDryRun) {
		stripRolledBackIDs(report)
		return report, nil
	}
	if err != nil {
		return nil, err
	}
	committed = true
	return report, nil
}

func stripRolledBackIDs(report *Report) {
	if report == nil {
		return
	}
	for i := range report.ImportBatches {
		report.ImportBatches[i].ID = 0
	}
	for i := range report.ExportBatches {
		report.ExportBatches[i].ID = 0
	}
	report.DistributionBatchID = 0
	for i := range report.Reclaimed {
		report.Reclaimed[i].ToSourceRowID = 0
		report.Reclaimed[i].ExportID = 0
	}
}

func applyTx(ctx context.Context, tx pgx.Tx, opt Options, today time.Time, rows []Row, hash, blob string) (*Report, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout','600000',true)`); err != nil {
		return nil, err
	}
	// 与导入入库、导出、终审、分发确认互斥，避免查重键在写入过程中被改走。
	for _, lock := range []int{9811100, 9811101, 9811102} {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lock); err != nil {
			return nil, err
		}
	}
	orgName, err := lockOrgAndActor(ctx, tx, opt.OrgID, opt.ActorID)
	if err != nil {
		return nil, err
	}
	hits, err := loadHits(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	applyLibrary(rows, hits)
	report := summarize(rows, opt, hash)
	if report.Accepted+report.Rejected+report.DuplicateFile+report.DuplicateLibrary != report.Total {
		return nil, errors.New("行数对账不一致")
	}
	batches := groupBySubmitDay(rows, today)
	sort.Slice(batches, func(i, j int) bool { return batches[i].dayText < batches[j].dayText })
	hashes := make([]string, len(batches))
	for i := range batches {
		batches[i].hash = platform.Hash(hash + "\n" + batches[i].dayText)
		hashes[i] = batches[i].hash
	}
	var existing int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM imports WHERE org_id=$1 AND kind='SUPPLIER' AND file_hash = ANY($2::text[])`, opt.OrgID, hashes).Scan(&existing); err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, errors.New("该台账已经回填过，不能重复执行")
	}
	for i := range batches {
		if err = insertImport(ctx, tx, opt, blob, &batches[i]); err != nil {
			return nil, err
		}
	}
	sourceIDs, err := insertSourceRows(ctx, tx, opt.OrgID, rows, batches)
	if err != nil {
		return nil, err
	}
	accountIDs, err := insertAccounts(ctx, tx, opt, today, rows, sourceIDs)
	if err != nil {
		return nil, err
	}
	exports, err := insertExports(ctx, tx, opt.ActorID, hash, rows, accountIDs)
	if err != nil {
		return nil, err
	}
	reclaimed, inserted, records, err := writeDedupKeys(ctx, tx, rows, sourceIDs, exports)
	if err != nil {
		return nil, err
	}
	if reclaimed != report.ReclaimedKeys || inserted != report.InsertedKeys {
		return nil, fmt.Errorf("查重键对账不一致：捞回 %d/%d，新增 %d/%d", reclaimed, report.ReclaimedKeys, inserted, report.InsertedKeys)
	}
	report.Reclaimed = records
	distID, err := insertDistribution(ctx, tx, opt, orgName, rows, accountIDs)
	if err != nil {
		return nil, err
	}
	report.DistributionBatchID = distID
	if err = finishImports(ctx, tx, batches, rows, sourceIDs); err != nil {
		return nil, err
	}
	report.ImportBatches = importSummaries(batches, rows)
	report.ExportBatches = exportSummaries(exports)
	if err = platform.Audit(ctx, tx, platform.User{ID: opt.ActorID, OrgID: opt.OrgID}, "历史台账回填", map[string]any{
		"file_name": report.FileName, "file_hash": hash, "accepted": report.Accepted,
		"rejected": report.Rejected, "duplicate_file": report.DuplicateFile, "duplicate_library": report.DuplicateLibrary,
		"reclaimed_rows": report.ReclaimedRows, "reclaimed_keys": report.ReclaimedKeys,
	}); err != nil {
		return nil, err
	}
	return report, nil
}

func lockOrgAndActor(ctx context.Context, tx pgx.Tx, orgID, actorID int64) (string, error) {
	var userOrg int64
	var userActive bool
	if err := tx.QueryRow(ctx, `SELECT org_id, active FROM users WHERE id=$1 FOR SHARE`, actorID).Scan(&userOrg, &userActive); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", errors.New("提报用户不存在")
		}
		return "", err
	}
	if userOrg != orgID {
		return "", errors.New("提报用户不属于该机构")
	}
	if !userActive {
		return "", errors.New("提报用户已停用")
	}
	var kind, name string
	var active bool
	if err := tx.QueryRow(ctx, `SELECT kind, active, name FROM organizations WHERE id=$1 FOR SHARE`, orgID).Scan(&kind, &active, &name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", errors.New("机构不存在")
		}
		return "", err
	}
	if kind != "SUPPLIER" || !active {
		return "", errors.New("台账只能回填到启用中的供应商机构")
	}
	return name, nil
}

func loadHits(ctx context.Context, tx pgx.Tx, rows []Row) (map[string]libraryHit, error) {
	hits := map[string]libraryHit{}
	var platforms, kinds, keys []string
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Outcome != outcomeAccepted {
			continue
		}
		for _, key := range row.dedupKeys() {
			id := hitKey(key.Platform, key.Kind, key.Key)
			if seen[id] {
				continue
			}
			seen[id] = true
			platforms = append(platforms, key.Platform)
			kinds = append(kinds, key.Kind)
			keys = append(keys, key.Key)
		}
	}
	if len(keys) == 0 {
		return hits, nil
	}
	found, err := tx.Query(ctx, `SELECT d.platform,d.kind,d.key,d.source_row_id,i.kind,EXISTS(SELECT 1 FROM accounts a WHERE a.source_row_id=d.source_row_id AND a.status<>'REJECTED') FROM dedup_keys d JOIN source_rows s ON s.id=d.source_row_id JOIN imports i ON i.id=s.batch_id JOIN unnest($1::text[],$2::text[],$3::text[]) AS v(platform,kind,key) ON d.platform=v.platform AND d.kind=v.kind AND d.key=v.key`, platforms, kinds, keys)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	for found.Next() {
		var key ExistingKey
		if err = found.Scan(&key.Platform, &key.Kind, &key.Key, &key.SourceRowID, &key.ImportKind, &key.LiveAccount); err != nil {
			return nil, err
		}
		id := hitKey(key.Platform, key.Kind, key.Key)
		hit := hits[id]
		hit.HasKey = true
		hit.Existing = key
		hits[id] = hit
	}
	if err = found.Err(); err != nil {
		return nil, err
	}
	found.Close()
	accounts, err := tx.Query(ctx, `SELECT DISTINCT v.platform,v.kind,v.key FROM accounts a JOIN unnest($1::text[],$2::text[],$3::text[]) AS v(platform,kind,key) ON a.platform=v.platform AND a.status<>'REJECTED' AND ((v.kind='ID' AND a.account_id=v.key) OR (v.kind='URL' AND v.key<>'' AND a.url_key=v.key))`, platforms, kinds, keys)
	if err != nil {
		return nil, err
	}
	defer accounts.Close()
	for accounts.Next() {
		var platformName, kind, key string
		if err = accounts.Scan(&platformName, &kind, &key); err != nil {
			return nil, err
		}
		id := hitKey(platformName, kind, key)
		hit := hits[id]
		hit.AccountHit = true
		hits[id] = hit
	}
	return hits, accounts.Err()
}

type dayBatch struct {
	day     time.Time
	dayText string
	hash    string
	id      int64
	indexes []int
}

func groupBySubmitDay(rows []Row, today time.Time) []dayBatch {
	index := map[string]int{}
	var batches []dayBatch
	for i, row := range rows {
		day := today
		if row.SubmitOK {
			day = row.SubmitDate
		}
		text := day.Format(platform.DateLayout)
		at, ok := index[text]
		if !ok {
			at = len(batches)
			index[text] = at
			batches = append(batches, dayBatch{day: day, dayText: text})
		}
		batches[at].indexes = append(batches[at].indexes, i)
	}
	return batches
}

func insertImport(ctx context.Context, tx pgx.Tx, opt Options, blob string, batch *dayBatch) error {
	return tx.QueryRow(ctx, `INSERT INTO imports(org_id,actor_id,kind,filename,file_hash,blob_path,state,total,accepted,rejected,duplicates,keys_added,min_followers,min_followers_douyin,min_followers_xiaohongshu,min_works,created_at,finished_at,batch_day,day_seq) SELECT $1,$2,'SUPPLIER',$3,$4,$5,'COMPLETED',0,0,0,0,0,0,0,0,0,$6,clock_timestamp(),$7::date,COALESCE((SELECT MAX(i.day_seq) FROM imports i WHERE i.org_id=$1 AND i.kind='SUPPLIER' AND i.batch_day=$7::date),0)+1 RETURNING id`,
		opt.OrgID, opt.ActorID, "台账回填 "+batch.dayText, batch.hash, blob, batch.day, batch.dayText).Scan(&batch.id)
}

type sourceCopy struct {
	org      int64
	rows     []Row
	batchIDs []int64
	index    int
}

func (s *sourceCopy) Next() bool { s.index++; return s.index < len(s.rows) }
func (s *sourceCopy) Err() error { return nil }
func (s *sourceCopy) Values() ([]any, error) {
	row := s.rows[s.index]
	raw, err := json.Marshal(row.Raw)
	if err != nil {
		return nil, err
	}
	return []any{s.batchIDs[s.index], s.org, row.No, raw, row.Platform, row.Nickname, row.AccountID, row.Homepage, row.URLKey, row.Followers, row.Outcome, row.Reason, "", row.Reporter}, nil
}

func insertSourceRows(ctx context.Context, tx pgx.Tx, orgID int64, rows []Row, batches []dayBatch) (map[int]int64, error) {
	batchOf := map[int]int64{}
	for _, batch := range batches {
		for _, i := range batch.indexes {
			batchOf[i] = batch.id
		}
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = batchOf[i]
	}
	// 业务表开了行级安全，COPY 不能直接写入，先进入临时表再插入。
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE staged_ledger(batch_id bigint, org_id bigint, row_no integer, raw jsonb, platform text, nickname text, account_id text, homepage text, url_key text, followers bigint, outcome text, reason text, category text, reporter text) ON COMMIT DROP`); err != nil {
		return nil, err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"staged_ledger"}, []string{"batch_id", "org_id", "row_no", "raw", "platform", "nickname", "account_id", "homepage", "url_key", "followers", "outcome", "reason", "category", "reporter"}, &sourceCopy{org: orgID, rows: rows, batchIDs: ids, index: -1}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO source_rows(batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,followers,outcome,reason,category,reporter) SELECT batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,followers,outcome,reason,category,reporter FROM staged_ledger`); err != nil {
		return nil, err
	}
	batchIDs := make([]int64, len(batches))
	for i, batch := range batches {
		batchIDs[i] = batch.id
	}
	found, err := tx.Query(ctx, `SELECT id,row_no FROM source_rows WHERE batch_id = ANY($1::bigint[])`, batchIDs)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	byRow := map[int]int64{}
	for found.Next() {
		var id int64
		var rowNo int
		if err = found.Scan(&id, &rowNo); err != nil {
			return nil, err
		}
		byRow[rowNo] = id
	}
	if err = found.Err(); err != nil {
		return nil, err
	}
	if len(byRow) != len(rows) {
		return nil, errors.New("原始行写入数量不一致")
	}
	return byRow, nil
}

func accountState(row Row) (status, review string) {
	switch {
	case row.Submitted():
		return "EXPORTED", "APPROVED"
	case row.PendingReview:
		return "READY", "PENDING"
	default:
		return "READY", "APPROVED"
	}
}

func insertAccounts(ctx context.Context, tx pgx.Tx, opt Options, today time.Time, rows []Row, sourceIDs map[int]int64) (map[int]int64, error) {
	var sources []int64
	var platforms, nicknames, accountIDs, homepages, urlKeys, reporters, statuses, reviews []string
	var levels, audits, reasons []string
	var followers []*int64
	var created, distributed []*time.Time
	var indexes []int
	for i, row := range rows {
		if row.Outcome != outcomeAccepted {
			continue
		}
		status, review := accountState(row)
		when := today
		if row.SubmitOK {
			when = row.SubmitDate
		}
		var delivered *time.Time
		if row.CustomerAudit != "" && row.DistributeOK {
			t := row.DistributeAt
			delivered = &t
		}
		indexes = append(indexes, i)
		sources = append(sources, sourceIDs[row.No])
		platforms = append(platforms, row.Platform)
		nicknames = append(nicknames, row.Nickname)
		accountIDs = append(accountIDs, row.AccountID)
		homepages = append(homepages, row.Homepage)
		urlKeys = append(urlKeys, row.URLKey)
		reporters = append(reporters, row.Reporter)
		statuses = append(statuses, status)
		reviews = append(reviews, review)
		levels = append(levels, row.CustomerLevel)
		audits = append(audits, row.CustomerAudit)
		reasons = append(reasons, row.CustomerReason)
		followers = append(followers, row.Followers)
		created = append(created, &when)
		distributed = append(distributed, delivered)
	}
	out := map[int]int64{}
	if len(indexes) == 0 {
		return out, nil
	}
	found, err := tx.Query(ctx, `INSERT INTO accounts(org_id,actor_id,source_row_id,platform,nickname,account_id,homepage,url_key,followers,category,reporter,status,reason,created_at,review_state,customer_level,customer_audit_status,distribute_time,customer_reject_reason,customer_note) SELECT $1,$2,v.source_row_id,v.platform,v.nickname,v.account_id,v.homepage,v.url_key,v.followers,'',v.reporter,v.status,'',v.created_at,v.review_state,v.customer_level,v.customer_audit_status,v.distribute_time,v.customer_reason,'' FROM unnest($3::bigint[],$4::text[],$5::text[],$6::text[],$7::text[],$8::text[],$9::bigint[],$10::text[],$11::text[],$12::text[],$13::timestamptz[],$14::text[],$15::text[],$16::timestamptz[],$17::text[]) AS v(source_row_id,platform,nickname,account_id,homepage,url_key,followers,reporter,status,review_state,created_at,customer_level,customer_audit_status,distribute_time,customer_reason) RETURNING id,source_row_id`,
		opt.OrgID, opt.ActorID, sources, platforms, nicknames, accountIDs, homepages, urlKeys, followers, reporters, statuses, reviews, created, levels, audits, distributed, reasons)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	bySource := map[int64]int64{}
	for found.Next() {
		var id, source int64
		if err = found.Scan(&id, &source); err != nil {
			return nil, err
		}
		bySource[source] = id
	}
	if err = found.Err(); err != nil {
		return nil, err
	}
	if len(bySource) != len(indexes) {
		return nil, errors.New("账号写入数量不一致")
	}
	for _, i := range indexes {
		out[i] = bySource[sourceIDs[rows[i].No]]
	}
	return out, nil
}

type exportBatch struct {
	day     time.Time
	dayText string
	id      int64
	indexes []int
}

func insertExports(ctx context.Context, tx pgx.Tx, actorID int64, hash string, rows []Row, accountIDs map[int]int64) ([]exportBatch, error) {
	index := map[string]int{}
	var batches []exportBatch
	for i, row := range rows {
		if row.Outcome != outcomeAccepted || !row.Submitted() {
			continue
		}
		text := row.uploadKey()
		at, ok := index[text]
		if !ok {
			at = len(batches)
			index[text] = at
			batches = append(batches, exportBatch{day: row.UploadDate, dayText: text})
		}
		batches[at].indexes = append(batches[at].indexes, i)
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].dayText < batches[j].dayText })
	for i := range batches {
		content, err := deliveryWorkbook(rows, batches[i].indexes)
		if err != nil {
			return nil, err
		}
		requestKey := "backfill:" + hash + ":" + batches[i].dayText
		if err = tx.QueryRow(ctx, `INSERT INTO exports(actor_id,request_key,auto_confirm,accepted,rejected,content,created_at) VALUES($1,$2,true,$3,0,$4,$5) RETURNING id`, actorID, requestKey, len(batches[i].indexes), content, batches[i].day).Scan(&batches[i].id); err != nil {
			return nil, err
		}
		accountList := make([]int64, len(batches[i].indexes))
		for n, rowIndex := range batches[i].indexes {
			accountList[n] = accountIDs[rowIndex]
		}
		if _, err = tx.Exec(ctx, `INSERT INTO export_items(export_id,account_id) SELECT $1,unnest($2::bigint[])`, batches[i].id, accountList); err != nil {
			return nil, err
		}
	}
	return batches, nil
}

func deliveryWorkbook(rows []Row, indexes []int) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	f.SetSheetName("Sheet1", "工作表1")
	if err := f.SetSheetDimension("工作表1", ""); err != nil {
		return nil, err
	}
	sw, err := f.NewStreamWriter("工作表1")
	if err != nil {
		return nil, err
	}
	if err = sw.SetRow("A1", []any{"平台", "账号昵称", "账号id", "主页链接"}); err != nil {
		return nil, err
	}
	for n, i := range indexes {
		row := rows[i]
		if err = sw.SetRow(fmt.Sprintf("A%d", n+2), []any{row.Platform, row.Nickname, row.AccountID, row.Homepage}); err != nil {
			return nil, err
		}
	}
	if err = sw.Flush(); err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func exportOf(batches []exportBatch, day string) (int64, bool) {
	for _, batch := range batches {
		if batch.dayText == day {
			return batch.id, true
		}
	}
	return 0, false
}

func writeDedupKeys(ctx context.Context, tx pgx.Tx, rows []Row, sourceIDs map[int]int64, exports []exportBatch) (reclaimed, inserted int, records []ReclaimRecord, err error) {
	var reclaimPlatform, reclaimKind, reclaimKey []string
	var oldSource, newSource, exportIDs []int64
	var insPlatform, insKind, insKey []string
	var insSource []int64
	var insExport []*int64
	records = []ReclaimRecord{}
	for _, row := range rows {
		if row.Outcome != outcomeAccepted {
			continue
		}
		sourceID := sourceIDs[row.No]
		var exportID int64
		if row.Submitted() {
			var ok bool
			exportID, ok = exportOf(exports, row.uploadKey())
			if !ok {
				return 0, 0, nil, fmt.Errorf("第 %d 行缺少交付批次", row.No)
			}
		}
		moved := map[string]ExistingKey{}
		for _, key := range row.Reclaim {
			moved[key.Kind+"\x00"+key.Key] = key
		}
		for _, key := range row.dedupKeys() {
			if old, ok := moved[key.Kind+"\x00"+key.Key]; ok {
				reclaimPlatform = append(reclaimPlatform, key.Platform)
				reclaimKind = append(reclaimKind, key.Kind)
				reclaimKey = append(reclaimKey, key.Key)
				oldSource = append(oldSource, old.SourceRowID)
				newSource = append(newSource, sourceID)
				exportIDs = append(exportIDs, exportID)
				records = append(records, ReclaimRecord{Platform: key.Platform, Kind: key.Kind, Key: key.Key, FromSourceRowID: old.SourceRowID, ToSourceRowID: sourceID, ExportID: exportID, SheetRow: row.No})
				continue
			}
			insPlatform = append(insPlatform, key.Platform)
			insKind = append(insKind, key.Kind)
			insKey = append(insKey, key.Key)
			insSource = append(insSource, sourceID)
			if row.Submitted() {
				id := exportID
				insExport = append(insExport, &id)
			} else {
				insExport = append(insExport, nil)
			}
		}
	}
	if len(reclaimKey) > 0 {
		tag, err := tx.Exec(ctx, `UPDATE dedup_keys d SET source_row_id=v.new_source,export_id=v.export_id,confirmed=true FROM unnest($1::text[],$2::text[],$3::text[],$4::bigint[],$5::bigint[],$6::bigint[]) AS v(platform,kind,key,old_source,new_source,export_id) WHERE d.platform=v.platform AND d.kind=v.kind AND d.key=v.key AND d.source_row_id=v.old_source`, reclaimPlatform, reclaimKind, reclaimKey, oldSource, newSource, exportIDs)
		if err != nil {
			return 0, 0, nil, err
		}
		if int(tag.RowsAffected()) != len(reclaimKey) {
			return 0, 0, nil, errors.New("捞回查重键时数据已变化，已回滚")
		}
	}
	if len(insKey) > 0 {
		tag, err := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id,export_id,confirmed) SELECT platform,kind,key,source_row_id,export_id,true FROM unnest($1::text[],$2::text[],$3::text[],$4::bigint[],$5::bigint[]) AS v(platform,kind,key,source_row_id,export_id)`, insPlatform, insKind, insKey, insSource, insExport)
		if err != nil {
			return 0, 0, nil, err
		}
		if int(tag.RowsAffected()) != len(insKey) {
			return 0, 0, nil, errors.New("登记查重键时数据已变化，已回滚")
		}
	}
	return len(reclaimKey), len(insKey), records, nil
}

func insertDistribution(ctx context.Context, tx pgx.Tx, opt Options, orgName string, rows []Row, accountIDs map[int]int64) (int64, error) {
	indexes := []int{}
	approved, rejected := 0, 0
	for i, row := range rows {
		if row.Outcome != outcomeAccepted {
			continue
		}
		switch row.CustomerAudit {
		case customerApproved:
			approved++
			indexes = append(indexes, i)
		case customerRejected:
			rejected++
			indexes = append(indexes, i)
		}
	}
	if len(indexes) == 0 {
		return 0, nil
	}
	var id int64
	filename := "台账回填 " + strings.TrimSuffix(filepath.Base(opt.File), filepath.Ext(opt.File))
	if err := tx.QueryRow(ctx, `INSERT INTO distribution_batches(actor_id,filename,total,matched,synced,approved,rejected,batch_day,day_seq) SELECT $1,$2,$3,$3,$3,$4,$5,t.day,COALESCE((SELECT MAX(b.day_seq) FROM distribution_batches b WHERE b.batch_day=t.day),0)+1 FROM (SELECT (clock_timestamp() AT TIME ZONE 'Asia/Shanghai')::date AS day) t RETURNING id`, opt.ActorID, filename, len(indexes), approved, rejected).Scan(&id); err != nil {
		return 0, err
	}
	accountList := make([]int64, len(indexes))
	rowNos := make([]int32, len(indexes))
	snapshots := make([]string, len(indexes))
	for n, i := range indexes {
		row := rows[i]
		accountList[n] = accountIDs[i]
		rowNos[n] = int32(row.No)
		reason := row.CustomerReason
		if reason == "" {
			reason = "-"
		}
		snap, err := json.Marshal(distribution.DistributionRow{
			RowNo: row.No, Platform: row.Platform, InvalidStatus: "正常", Nickname: row.Nickname,
			Homepage: row.Homepage, DupAcrossPlatform: "正常", AccountId: row.AccountID, Level: row.CustomerLevel,
			Followers: row.FansRaw, AuditStatus: row.CustomerAudit, DupStatus: "正常",
			SubmitTime: row.dayKey(), UploadStatus: "已上传", RejectReason: reason,
			DistributeTime: row.DistributeAt.Format(platform.DateLayout),
			Matched:        true, MatchedOrgId: opt.OrgID, MatchedOrgName: orgName, MatchedReporter: row.Reporter,
			MatchedInternalId: accountIDs[i], MatchedFromAccounts: true,
		})
		if err != nil {
			return 0, err
		}
		snapshots[n] = string(snap)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO distribution_items(batch_id,account_id,row_no,matched,snapshot) SELECT $1,v.account_id,v.row_no,true,v.snapshot::jsonb FROM unnest($2::bigint[],$3::int[],$4::text[]) AS v(account_id,row_no,snapshot)`, id, accountList, rowNos, snapshots); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE accounts SET distribution_batch_id=$1,distributed_at=now() WHERE id = ANY($2::bigint[])`, id, accountList); err != nil {
		return 0, err
	}
	return id, nil
}

func finishImports(ctx context.Context, tx pgx.Tx, batches []dayBatch, rows []Row, sourceIDs map[int]int64) error {
	keysByBatch := map[int64]int{}
	if len(batches) > 0 {
		ids := make([]int64, len(batches))
		for i, batch := range batches {
			ids[i] = batch.id
		}
		found, err := tx.Query(ctx, `SELECT s.batch_id,count(*) FROM dedup_keys d JOIN source_rows s ON s.id=d.source_row_id WHERE s.batch_id = ANY($1::bigint[]) GROUP BY s.batch_id`, ids)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var id, n int64
			if err = found.Scan(&id, &n); err != nil {
				return err
			}
			keysByBatch[id] = int(n)
		}
		if err = found.Err(); err != nil {
			return err
		}
		found.Close()
	}
	for _, batch := range batches {
		total, accepted, rejected, duplicates := 0, 0, 0, 0
		for _, i := range batch.indexes {
			total++
			switch rows[i].Outcome {
			case outcomeAccepted:
				accepted++
			case outcomeRejected:
				rejected++
			default:
				duplicates++
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE imports SET total=$2,accepted=$3,rejected=$4,duplicates=$5,keys_added=$6,finished_at=clock_timestamp() WHERE id=$1`, batch.id, total, accepted, rejected, duplicates, keysByBatch[batch.id]); err != nil {
			return err
		}
	}
	return nil
}

func importSummaries(batches []dayBatch, rows []Row) []BatchSummary {
	out := make([]BatchSummary, len(batches))
	for i, batch := range batches {
		item := BatchSummary{Day: batch.dayText, ID: batch.id}
		for _, index := range batch.indexes {
			item.Total++
			switch rows[index].Outcome {
			case outcomeAccepted:
				item.Accepted++
			case outcomeRejected:
				item.Rejected++
			default:
				item.Duplicates++
			}
		}
		out[i] = item
	}
	return out
}

func exportSummaries(batches []exportBatch) []BatchSummary {
	out := make([]BatchSummary, len(batches))
	for i, batch := range batches {
		out[i] = BatchSummary{Day: batch.dayText, ID: batch.id, Total: len(batch.indexes), Accepted: len(batch.indexes)}
	}
	return out
}

func summarize(rows []Row, opt Options, hash string) *Report {
	accepted, rejected, fileDup, libraryDup := countOutcomes(rows)
	report := &Report{
		FileName: filepath.Base(opt.File), FileHash: hash, DryRun: opt.DryRun, OrgID: opt.OrgID, ActorID: opt.ActorID,
		Total: len(rows), Accepted: accepted, Rejected: rejected, DuplicateFile: fileDup, DuplicateLibrary: libraryDup,
		Reclaimed: []ReclaimRecord{},
	}
	reclaimedRows := map[int]bool{}
	for _, row := range rows {
		if row.Pgy {
			report.PgyConverted++
		}
		if row.PlatformFromLink {
			report.PlatformFromLink++
		}
		if row.Outcome != outcomeAccepted {
			if row.Submitted() && row.Outcome == outcomeDuplicate && strings.HasPrefix(row.Reason, "查重键已被") {
				report.BlockedByLiveAccount++
			}
			continue
		}
		if row.Followers == nil {
			report.FollowersBlank++
		} else {
			report.FollowersParsed++
		}
		if row.BrokenKept {
			report.BrokenHomepageKept++
		}
		switch {
		case row.PendingReview:
			report.PendingReview++
		case row.Submitted():
			report.Exported++
			switch row.CustomerAudit {
			case customerApproved:
				report.CustomerApproved++
			case customerRejected:
				report.CustomerRejected++
			default:
				report.PendingDistribution++
			}
		default:
			report.ReadyExport++
		}
		if len(row.Reclaim) > 0 {
			reclaimedRows[row.No] = true
			report.ReclaimedKeys += len(row.Reclaim)
		}
		report.InsertedKeys += len(row.dedupKeys()) - len(row.Reclaim)
	}
	report.ReclaimedRows = len(reclaimedRows)
	return report
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func stageBlob(src, dataDir, hash string) (string, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return "", false, errors.New("DATA_DIR 未设置，无法保存原文件")
	}
	dir := filepath.Join(dataDir, "uploads")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", false, err
	}
	dest := filepath.Join(dir, "backfill-"+hash+".xlsx")
	in, err := os.Open(src)
	if err != nil {
		return "", false, err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return dest, false, nil
	}
	if err != nil {
		return "", false, err
	}
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		os.Remove(dest)
		if copyErr != nil {
			return "", false, copyErr
		}
		if syncErr != nil {
			return "", false, syncErr
		}
		return "", false, closeErr
	}
	return dest, true, nil
}
