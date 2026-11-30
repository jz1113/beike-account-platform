package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

type distributionReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

type distributionCandidate struct {
	model.DistributionMatch
	manual int
}

type DistributionResult struct {
	Summary model.DistributionSummary `json:"summary"`
	Rows    []model.DistributionRow   `json:"rows,omitempty"`
	Batch   *model.DistributionBatch  `json:"batch,omitempty"`
}

func (s *Store) MatchDistributionRows(rows []model.DistributionRow) (model.DistributionSummary, []model.DistributionRow, error) {
	sum, err := matchDistributionRows(s.db, rows, false)
	return sum, rows, err
}

// 一次查一组主页，保留旧规则：优先非驳回的最新提报账号，再回退到最早的历史记录。
func loadDistributionCandidates(db distributionReader, keys []string, lockAccounts bool) (map[string]distributionCandidate, error) {
	hits := make(map[string]distributionCandidate, len(keys))
	// 不同工作簿按相同顺序锁账号，避免多批同时导入时反向等待。
	slices.Sort(keys)
	for chunk := range slices.Chunk(keys, 400) {
		args := make([]any, len(chunk))
		for i, key := range chunk {
			args[i] = key
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
		query := `SELECT a.url_key, a.id, a.org_id, COALESCE(o.name, ''), a.reporter, a.category, a.status,
			a.customer_manual, a.customer_level, a.customer_audit_status, a.customer_reject_reason, a.customer_note, a.distribute_time
			FROM quark_accounts a LEFT JOIN quark_orgs o ON o.id = a.org_id WHERE a.url_key IN (` + placeholders + `)
			ORDER BY a.url_key, CASE WHEN a.status = 'REJECTED' THEN 1 ELSE 0 END, a.id DESC`
		if lockAccounts {
			query += " FOR UPDATE OF a"
		}
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var c distributionCandidate
			var status string
			var cur model.CustomerRatingState
			if err := rows.Scan(&c.URLKey, &c.MatchedInternalID, &c.MatchedOrgID, &c.MatchedOrgName, &c.MatchedReporter, &c.MatchedCategory,
				&status, &c.manual, &cur.Level, &cur.AuditStatus, &cur.RejectReason, &cur.Note, &c.PreviousDay); err != nil {
				rows.Close()
				return nil, err
			}
			if _, exists := hits[c.URLKey]; !exists {
				c.Matched, c.MatchedFromAccounts, c.MatchedExported, c.CurrentRating = true, true, status == "EXPORTED", &cur
				hits[c.URLKey] = c
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		args = args[:0]
		for _, key := range chunk {
			if _, ok := hits[key]; !ok {
				args = append(args, key)
			}
		}
		if len(args) == 0 {
			continue
		}
		placeholders = strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
		history, err := db.Query(`SELECT s.url_key, s.id, s.org_id, COALESCE(o.name, ''), s.reporter, s.category
			FROM quark_source_rows s LEFT JOIN quark_orgs o ON o.id = s.org_id
			WHERE s.url_key IN (`+placeholders+`) ORDER BY s.url_key, s.id`, args...)
		if err != nil {
			return nil, err
		}
		for history.Next() {
			var c distributionCandidate
			if err := history.Scan(&c.URLKey, &c.MatchedInternalID, &c.MatchedOrgID, &c.MatchedOrgName, &c.MatchedReporter, &c.MatchedCategory); err != nil {
				history.Close()
				return nil, err
			}
			if _, ok := hits[c.URLKey]; !ok {
				c.Matched = true
				hits[c.URLKey] = c
			}
		}
		history.Close()
		if err := history.Err(); err != nil {
			return nil, err
		}
	}
	return hits, nil
}

func distributionRating(r *model.DistributionRow) model.CustomerRatingState {
	return model.CustomerRatingState{Level: strings.ToUpper(strings.TrimSpace(r.Level)), AuditStatus: r.AuditStatus, RejectReason: r.RejectReason, Note: r.Note}
}

func matchDistributionRows(db distributionReader, rows []model.DistributionRow, lockAccounts bool) (model.DistributionSummary, error) {
	today := time.Now().In(quarknorm.BeijingLocation()).Format("2006-01-02")
	sum := model.DistributionSummary{TotalRows: len(rows), LevelStats: map[string]int{}, OrgStats: []model.OrgDistributeStat{},
		HighlightColumns: []string{"账号昵称", "主页链接", "小红书号/抖音号", "账号等级", "审核状态", "重复状态", "机审不通过原因", "备注"}, CurrentBeijingDay: today}
	keys := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for i := range rows {
		r := &rows[i]
		r.DistributionMatch = model.DistributionMatch{}
		if r.DistributeTime == "" {
			r.DistributeTime = today
		}
		platform, key, _, err := quarknorm.NormalizeHomepage(r.Homepage, true)
		if err != nil {
			continue
		}
		if r.Platform == "" {
			r.Platform = platform
		}
		r.URLKey = key
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	hits, err := loadDistributionCandidates(db, keys, lockAccounts)
	if err != nil {
		return sum, err
	}
	orgs := map[int64]*model.OrgDistributeStat{}
	for i := range rows {
		r := &rows[i]
		c, matched := hits[r.URLKey]
		switch r.AuditStatus {
		case "审核通过":
			sum.ApprovedRows++
		case "审核不通过":
			sum.RejectedRows++
		default:
			sum.PendingRows++
		}
		if r.Level != "" {
			sum.LevelStats[strings.ToUpper(r.Level)]++
		}
		if !matched {
			sum.UnmatchedRows++
			continue
		}
		r.DistributionMatch = c.DistributionMatch
		sum.MatchedRows++
		if !r.MatchedFromAccounts {
			sum.HistoryMatchedRows++
		}
		if r.MatchedFromAccounts && !r.MatchedExported {
			sum.SkippedUnexported++
		}
		if r.MatchedExported && c.manual == 1 && distributionRating(r) != *c.CurrentRating {
			r.Conflict = true
			sum.ConflictRows++
		}
		st := orgs[r.MatchedOrgID]
		if st == nil {
			st = &model.OrgDistributeStat{OrgID: r.MatchedOrgID, OrgName: r.MatchedOrgName}
			orgs[r.MatchedOrgID] = st
		}
		st.Total++
		switch r.AuditStatus {
		case "审核通过":
			st.Approved++
		case "审核不通过":
			st.Rejected++
		default:
			st.Pending++
		}
	}
	for _, st := range orgs {
		sum.OrgStats = append(sum.OrgStats, *st)
	}
	slices.SortFunc(sum.OrgStats, func(a, b model.OrgDistributeStat) int {
		if a.Total != b.Total {
			return b.Total - a.Total
		}
		return strings.Compare(a.OrgName, b.OrgName)
	})
	return sum, nil
}

func (s *Store) ConfirmDistributionBatch(actorID int64, actorName, filename string, rows []model.DistributionRow, overrideIDs []int64) (*model.DistributionBatch, error) {
	res, err := s.ImportDistribution(actorID, actorName, filename, "", "", nil, rows, overrideIDs, false)
	return res.Batch, err
}

// ImportDistribution 在同一事务内匹配、保护人工评级、落库和登记批次。自动导入遇冲突时整批仅预览。
func (s *Store) ImportDistribution(actorID int64, actorName, filename, requestKey, fileHash string, columns map[string][]int, rows []model.DistributionRow, overrideIDs []int64, pauseOnConflict bool) (DistributionResult, error) {
	var res DistributionResult
	if len(rows) == 0 {
		return res, errors.New("没有可同步的评级数据")
	}
	if len(requestKey) > 128 {
		return res, errors.New("导入请求标识过长")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if requestKey != "" {
		claim, err := tx.Exec(`INSERT INTO quark_distribution_requests (actor_id, request_key, file_hash) VALUES (?,?,?) ON CONFLICT(actor_id, request_key) DO NOTHING`, actorID, requestKey, fileHash)
		if err != nil {
			return res, err
		}
		inserted, err := claim.RowsAffected()
		if err != nil {
			return res, err
		}
		if inserted == 0 {
			var hash, receipt string
			if err := tx.QueryRow(`SELECT file_hash, result_json FROM quark_distribution_requests WHERE actor_id = ? AND request_key = ?`, actorID, requestKey).Scan(&hash, &receipt); err != nil {
				return res, err
			}
			if hash != fileHash {
				return res, errors.New("本次导入标识已用于其他文件，请重新选择文件")
			}
			err := json.Unmarshal([]byte(receipt), &res)
			return res, err
		}
	}
	res.Summary, err = matchDistributionRows(tx, rows, s.isPostgres())
	if err != nil {
		return res, err
	}
	if pauseOnConflict && res.Summary.ConflictRows > 0 {
		for _, row := range rows {
			if row.Conflict {
				res.Rows = append(res.Rows, row)
			}
		}
		return res, nil
	}
	now := time.Now().UnixMilli()
	overrides := make(map[int64]bool, len(overrideIDs))
	for _, id := range overrideIDs {
		overrides[id] = true
	}
	synced, err := applyDistributionRows(tx, rows, overrides, actorID, actorName, filename, now)
	if err != nil {
		return res, err
	}
	sum := res.Summary
	id, err := tx.InsertReturningID(`INSERT INTO quark_distribution_batches (actor_id, actor_name, filename, total, matched, synced, skipped_unexported, approved, rejected, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, actorID, actorName, filename, sum.TotalRows, sum.MatchedRows, synced, sum.SkippedUnexported, sum.ApprovedRows, sum.RejectedRows, now)
	if err != nil {
		return res, err
	}
	res.Batch = &model.DistributionBatch{ID: id, ActorName: actorName, Filename: filename, Total: sum.TotalRows, Matched: sum.MatchedRows, Synced: synced, SkippedUnexported: sum.SkippedUnexported, Approved: sum.ApprovedRows, Rejected: sum.RejectedRows, CreatedAt: now}
	if requestKey != "" {
		receipt, err := json.Marshal(distributionReceipt{DistributionResult: res, Export: newDistributionExport(columns, rows, overrides, sum.CurrentBeijingDay)})
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`UPDATE quark_distribution_requests SET result_json = ? WHERE actor_id = ? AND request_key = ?`, string(receipt), actorID, requestKey); err != nil {
			return res, err
		}
	}
	return res, tx.Commit()
}

type distributionUpdate struct {
	row         *model.DistributionRow
	rating      model.CustomerRatingState
	day         string
	clearManual bool
}

func applyDistributionRows(tx *txAdapter, rows []model.DistributionRow, overrides map[int64]bool, actorID int64, actorName, filename string, now int64) (int, error) {
	// 同一账号可出现在多张回执，以工作簿原顺序应用，最终只写一次。
	byID := map[int64]*distributionUpdate{}
	updates := make([]*distributionUpdate, 0)
	synced := 0
	for i := range rows {
		r := &rows[i]
		if !r.MatchedExported || (r.Conflict && !overrides[r.MatchedInternalID]) {
			continue
		}
		u := byID[r.MatchedInternalID]
		if u == nil {
			u = &distributionUpdate{rating: *r.CurrentRating, day: r.PreviousDay}
			byID[r.MatchedInternalID] = u
			updates = append(updates, u)
		}
		rating := distributionRating(r)
		if u.day == "" || rating != u.rating {
			u.day = r.DistributeTime
		}
		if r.Conflict && !u.clearManual {
			before, _ := json.Marshal(u.rating)
			after, _ := json.Marshal(rating)
			_, err := tx.Exec(`INSERT INTO quark_customer_edits (account_id, org_id, actor_id, actor_name, source, before_json, after_json, reason, created_at)
				VALUES (?, ?, ?, ?, 'SHEET_OVERRIDE', ?, ?, ?, ?)`, r.MatchedInternalID, r.MatchedOrgID, actorID, actorName, string(before), string(after), "上传评级表确认覆盖人工修正："+filename, now)
			if err != nil {
				return 0, err
			}
			u.clearManual = true
		}
		u.row, u.rating = r, rating
		synced++
	}
	for chunk := range slices.Chunk(updates, 100) {
		accountArgs := make([]any, 0, len(chunk)*7+1)
		calibrationArgs := make([]any, 0, len(chunk)*7)
		for _, u := range chunk {
			r := u.row
			accountArgs = append(accountArgs, r.MatchedInternalID, u.rating.Level, u.rating.AuditStatus, u.day, u.rating.RejectReason, u.rating.Note, boolToInt(u.clearManual))
			calibrationArgs = append(calibrationArgs, r.URLKey, r.Platform, r.URLKey, r.Nickname, u.rating.Level, u.rating.AuditStatus, now)
		}
		accountArgs = append(accountArgs, now)
		// 显式类型同时支持 PostgreSQL 的 VALUES 类型推断与 SQLite。
		valueRow := "(CAST(? AS BIGINT),CAST(? AS TEXT),CAST(? AS TEXT),CAST(? AS TEXT),CAST(? AS TEXT),CAST(? AS TEXT),CAST(? AS INTEGER)),"
		_, err := tx.Exec(`WITH incoming (id, lvl, audit, day, reason, note, clear_manual) AS (VALUES `+strings.TrimSuffix(strings.Repeat(valueRow, len(chunk)), ",")+`)
			UPDATE quark_accounts SET customer_level = i.lvl, customer_audit_status = i.audit, distribute_time = i.day,
			customer_reject_reason = i.reason, customer_note = i.note, customer_manual = CASE WHEN i.clear_manual = 1 THEN 0 ELSE customer_manual END,
			distributed_at = ? FROM incoming AS i WHERE quark_accounts.id = i.id`, accountArgs...)
		if err != nil {
			return 0, err
		}
		_, err = tx.Exec(`INSERT INTO quark_rating_calibration (url_key, platform, homepage, nickname, level, audit_status, updated_at) VALUES `+
			strings.TrimSuffix(strings.Repeat("(?,?,?,?,?,?,?),", len(chunk)), ",")+
			` ON CONFLICT(url_key) DO UPDATE SET level = excluded.level, audit_status = excluded.audit_status, updated_at = excluded.updated_at`, calibrationArgs...)
		if err != nil {
			return 0, err
		}
	}
	return synced, nil
}
