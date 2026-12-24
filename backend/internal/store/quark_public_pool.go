package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

const publicPoolSelectCols = `
	id, serial_no, platform, invalid_data, nickname, homepage, url_key,
	cross_platform_dup, external_id, account_level, followers_total, works_total,
	audit_status, duplicate_status, submit_time, upload_status, machine_reject_reason,
	note, distribution_status, assigned_org_id, assigned_supplier, assigned_at,
	last_review_note, offshelf_note, offshelf_at, source_batch_id, updated_at`

type publicPoolScanner interface {
	Scan(dest ...any) error
}

func scanPublicPoolItem(scanner publicPoolScanner) (model.QuarkPublicPoolItem, error) {
	var item model.QuarkPublicPoolItem
	err := scanner.Scan(
		&item.ID, &item.SerialNo, &item.Platform, &item.InvalidData, &item.Nickname,
		&item.Homepage, &item.URLKey, &item.CrossPlatformDup, &item.ExternalID,
		&item.AccountLevel, &item.FollowersTotal, &item.WorksTotal, &item.AuditStatus,
		&item.DuplicateStatus, &item.SubmitTime, &item.UploadStatus, &item.MachineRejectReason,
		&item.Note, &item.DistributionStatus, &item.AssignedOrgID, &item.AssignedSupplier,
		&item.AssignedAt, &item.LastReviewNote, &item.OffshelfNote, &item.OffshelfAt,
		&item.SourceBatchID, &item.UpdatedAt,
	)
	return item, err
}

type QuarkPublicPoolFilter struct {
	Platform string
	Status   string
	Level    string
	Keyword  string
	Page     int
	Limit    int
}

func buildPublicPoolWhere(f QuarkPublicPoolFilter, includeStatus, global bool) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	if !global {
		// 已下架账号不再对供应商展示或分发。
		conds = append(conds, "distribution_status <> 'OFFLINE'")
	}
	if p := quarknorm.NormalizePlatform(f.Platform); p != "" && !strings.EqualFold(p, "ALL") {
		conds = append(conds, "platform = ?")
		args = append(args, p)
	}
	if lvl := strings.TrimSpace(f.Level); lvl != "" && !strings.EqualFold(lvl, "ALL") {
		conds = append(conds, "account_level = ?")
		args = append(args, lvl)
	}
	if includeStatus {
		switch strings.ToUpper(strings.TrimSpace(f.Status)) {
		case "AVAILABLE", "ALLOCATED", "OFFLINE":
			conds = append(conds, "distribution_status = ?")
			args = append(args, strings.ToUpper(strings.TrimSpace(f.Status)))
		}
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		if global {
			conds = append(conds, "(nickname LIKE ? OR external_id LIKE ? OR homepage LIKE ? OR note LIKE ? OR assigned_supplier LIKE ?)")
			args = append(args, like, like, like, like, like)
		} else {
			conds = append(conds, "(nickname LIKE ? OR external_id LIKE ? OR homepage LIKE ? OR note LIKE ?)")
			args = append(args, like, like, like, like)
		}
	}
	return strings.Join(conds, " AND "), args
}

func publicPoolPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return "?" + strings.Repeat(",?", n-1)
}

func (s *Store) queryPublicPoolItems(where string, args []any, limit, offset int) ([]model.QuarkPublicPoolItem, error) {
	sqlText := `SELECT ` + publicPoolSelectCols + ` FROM quark_public_pool WHERE ` + where + ` ORDER BY id DESC`
	qArgs := append([]any{}, args...)
	if limit > 0 {
		sqlText += ` LIMIT ? OFFSET ?`
		qArgs = append(qArgs, limit, offset)
	}
	rows, err := s.db.Query(sqlText, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkPublicPoolItem, 0)
	for rows.Next() {
		item, scanErr := scanPublicPoolItem(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) decoratePublicPoolItems(items []model.QuarkPublicPoolItem, actorOrgID int64, global bool) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]any, 0, len(items))
	byID := make(map[int64]int, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
		byID[items[i].ID] = i
	}
	ph := publicPoolPlaceholders(len(ids))
	if !global {
		rows, err := s.db.Query(`
			SELECT id, item_id, status, COALESCE(review_note, ''), COALESCE(request_note, '')
			FROM quark_public_pool_requests
			WHERE applicant_org_id = ? AND item_id IN (`+ph+`)
			ORDER BY CASE status WHEN 'PENDING' THEN 0 WHEN 'REJECTED' THEN 1 ELSE 2 END, id DESC`, append([]any{actorOrgID}, ids...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[int64]bool{}
		for rows.Next() {
			var rid, itemID int64
			var status, reviewNote, requestNote string
			if err := rows.Scan(&rid, &itemID, &status, &reviewNote, &requestNote); err != nil {
				return err
			}
			if seen[itemID] {
				continue
			}
			seen[itemID] = true
			if idx, ok := byID[itemID]; ok {
				items[idx].MyRequestID = rid
				items[idx].MyRequestStatus = status
				items[idx].MyRequestReviewNote = reviewNote
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range items {
			if items[i].AssignedOrgID == actorOrgID {
				items[i].AssignedToMe = true
			} else {
				items[i].AssignedOrgID = 0
				items[i].AssignedSupplier = ""
			}
			items[i].LastReviewNote = ""
			items[i].OffshelfNote = ""
			items[i].PendingRequestCount = 0
		}
		return nil
	}
	rows, err := s.db.Query(`
		SELECT item_id, COUNT(*) FROM quark_public_pool_requests
		WHERE status = 'PENDING' AND item_id IN (`+ph+`)
		GROUP BY item_id`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	byItem := map[int64]int{}
	for rows.Next() {
		var itemID int64
		var cnt int
		if err := rows.Scan(&itemID, &cnt); err != nil {
			return err
		}
		byItem[itemID] = cnt
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		items[i].PendingRequestCount = byItem[items[i].ID]
	}
	return nil
}

func (s *Store) ListQuarkPublicPool(f QuarkPublicPoolFilter, actorOrgID int64, global bool) (model.QuarkPublicPoolListResult, error) {
	where, args := buildPublicPoolWhere(f, true, global)
	baseWhere, baseArgs := buildPublicPoolWhere(f, false, global)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM quark_public_pool WHERE `+where, args...).Scan(&total); err != nil {
		return model.QuarkPublicPoolListResult{}, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 24
	}
	if limit > 200 {
		limit = 200
	}
	page := f.Page
	if page <= 0 {
		page = 1
	}
	items, err := s.queryPublicPoolItems(where, args, limit, (page-1)*limit)
	if err != nil {
		return model.QuarkPublicPoolListResult{}, err
	}
	if err := s.decoratePublicPoolItems(items, actorOrgID, global); err != nil {
		return model.QuarkPublicPoolListResult{}, err
	}
	stats := model.QuarkPublicPoolStats{}
	rows, err := s.db.Query(`SELECT distribution_status, COUNT(*) FROM quark_public_pool WHERE `+baseWhere+` GROUP BY distribution_status`, baseArgs...)
	if err != nil {
		return model.QuarkPublicPoolListResult{}, err
	}
	for rows.Next() {
		var st string
		var cnt int
		if err := rows.Scan(&st, &cnt); err != nil {
			rows.Close()
			return model.QuarkPublicPoolListResult{}, err
		}
		switch st {
		case "AVAILABLE":
			stats.Available = cnt
		case "ALLOCATED":
			stats.Allocated = cnt
		case "OFFLINE":
			stats.Offline = cnt
		}
	}
	rows.Close()
	if global {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_public_pool_requests WHERE status = 'PENDING'`).Scan(&stats.PendingRequests)
	}
	return model.QuarkPublicPoolListResult{Items: items, Total: total, Stats: stats}, nil
}

func (s *Store) ListQuarkPublicPoolForExport(f QuarkPublicPoolFilter, actorOrgID int64, global bool) ([]model.QuarkPublicPoolItem, error) {
	where, args := buildPublicPoolWhere(f, true, global)
	items, err := s.queryPublicPoolItems(where, args, 0, 0)
	if err != nil {
		return nil, err
	}
	if err := s.decoratePublicPoolItems(items, actorOrgID, global); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) ListQuarkPublicPoolRequests(orgID int64, status string) ([]model.QuarkPublicPoolRequest, error) {
	conds := []string{"1=1"}
	args := []any{}
	if orgID > 0 {
		conds = append(conds, "r.applicant_org_id = ?")
		args = append(args, orgID)
	}
	if st := strings.ToUpper(strings.TrimSpace(status)); st != "" && st != "ALL" {
		conds = append(conds, "r.status = ?")
		args = append(args, st)
	}
	rows, err := s.db.Query(`
		SELECT r.id, r.item_id, r.applicant_org_id, COALESCE(NULLIF(r.applicant_org_name, ''), o.name, ''),
		       r.applicant_user_id, r.applicant_user_name, r.request_note, r.status, r.review_note,
		       r.reviewer_id, r.reviewer_name, r.reviewed_at, r.created_at, r.updated_at,
		       i.platform, i.nickname, i.external_id, i.homepage, i.account_level, i.note
		FROM quark_public_pool_requests r
		JOIN quark_public_pool i ON i.id = r.item_id
		LEFT JOIN quark_orgs o ON o.id = r.applicant_org_id
		WHERE `+strings.Join(conds, " AND ")+`
		ORDER BY CASE WHEN r.status = 'PENDING' THEN 0 ELSE 1 END, r.id DESC
		LIMIT 1000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkPublicPoolRequest, 0)
	for rows.Next() {
		var r model.QuarkPublicPoolRequest
		if err := rows.Scan(
			&r.ID, &r.ItemID, &r.ApplicantOrgID, &r.ApplicantOrgName,
			&r.ApplicantUserID, &r.ApplicantUser, &r.RequestNote, &r.Status, &r.ReviewNote,
			&r.ReviewerID, &r.ReviewerName, &r.ReviewedAt, &r.CreatedAt, &r.UpdatedAt,
			&r.Platform, &r.Nickname, &r.ExternalID, &r.Homepage, &r.AccountLevel, &r.Note,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func isPublicPoolInvalid(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "是", "已失效", "失效", "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func publicPoolNoteLen(raw string) int {
	return len([]rune(strings.TrimSpace(raw)))
}

func getQuarkOrgForPublicPool(tx publicPoolTx, orgID int64) (*model.QuarkOrg, error) {
	var o model.QuarkOrg
	var active int
	err := tx.QueryRow(`SELECT id, name, kind, biz_line, project_scopes, active FROM quark_orgs WHERE id = ?`, orgID).Scan(
		&o.ID, &o.Name, &o.Kind, &o.BizLine, &o.ProjectScopes, &active,
	)
	if err != nil {
		return nil, errors.New("目标合作机构不存在")
	}
	o.Active = active == 1
	o.HydrateOrgScopes()
	if o.Kind != "SUPPLIER" || !o.Active || !o.HasProject("quark_account") {
		return nil, errors.New("目标合作机构不存在、已停用或未签约夸克引入业务")
	}
	return &o, nil
}

type publicPoolTx interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
	InsertReturningID(query string, args ...any) (int64, error)
}

func hasQuarkAuthorizationTx(tx publicPoolTx, platform, urlKey, externalID string) (bool, error) {
	var cnt int
	err := tx.QueryRow(`
		SELECT COUNT(*) FROM quark_authorizations
		WHERE platform = ? AND ((? <> '' AND url_key = ?) OR (? <> '' AND LOWER(external_id) = LOWER(?)))`,
		platform, urlKey, urlKey, externalID, externalID,
	).Scan(&cnt)
	return cnt > 0, err
}

func insertPublicPoolEvent(tx publicPoolTx, itemID, actorID int64, actorName, action, detail string, now int64) error {
	_, err := tx.Exec(`
		INSERT INTO quark_public_pool_events (item_id, actor_id, actor_name, action, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, itemID, actorID, actorName, action, detail, now)
	return err
}

func (s *Store) CreateQuarkPublicPoolRequest(itemID, orgID, userID int64, orgName, userName, note string) (int64, error) {
	note = strings.TrimSpace(note)
	if publicPoolNoteLen(note) > 500 {
		return 0, errors.New("申请说明最多 500 字")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	org, err := getQuarkOrgForPublicPool(tx, orgID)
	if err != nil {
		return 0, err
	}
	orgName = org.Name
	item, err := scanPublicPoolItem(tx.QueryRow(`SELECT `+publicPoolSelectCols+` FROM quark_public_pool WHERE id = ?`, itemID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errors.New("公共账号不存在")
		}
		return 0, err
	}
	if item.DistributionStatus != "AVAILABLE" || item.AssignedOrgID > 0 {
		return 0, errors.New("该账号当前不可申请")
	}
	if isPublicPoolInvalid(item.InvalidData) {
		return 0, errors.New("该账号已标记失效，不能申请")
	}
	if hit, aErr := hasQuarkAuthorizationTx(tx, item.Platform, item.URLKey, item.ExternalID); aErr != nil {
		return 0, aErr
	} else if hit {
		return 0, errors.New("该账号已经存在于【夸克授权库】")
	}
	var existingID int64
	if err := tx.QueryRow(`SELECT id FROM quark_public_pool_requests WHERE item_id = ? AND applicant_org_id = ? AND status = 'PENDING' LIMIT 1`, itemID, orgID).Scan(&existingID); err == nil {
		return 0, errors.New("该账号已提交申请，请等待审核")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	now := time.Now().UnixMilli()
	reqID, err := tx.InsertReturningID(`
		INSERT INTO quark_public_pool_requests
		(item_id, applicant_org_id, applicant_org_name, applicant_user_id, applicant_user_name, request_note, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)`,
		itemID, orgID, orgName, userID, userName, note, now, now)
	if err != nil {
		return 0, err
	}
	if err := insertPublicPoolEvent(tx, itemID, userID, userName, "申请分发", fmt.Sprintf("%s 申请分发：%s", orgName, note), now); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return reqID, nil
}

func (s *Store) CancelQuarkPublicPoolRequest(requestID, orgID, actorID int64, actorName string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var itemID, applicantOrgID int64
	var status string
	if err := tx.QueryRow(`SELECT item_id, applicant_org_id, status FROM quark_public_pool_requests WHERE id = ?`, requestID).Scan(&itemID, &applicantOrgID, &status); err != nil {
		return errors.New("分发申请不存在")
	}
	if applicantOrgID != orgID {
		return errors.New("无权撤回其他机构的申请")
	}
	if status != "PENDING" {
		return errors.New("仅待审核申请可以撤回")
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`UPDATE quark_public_pool_requests SET status = 'CANCELLED', updated_at = ? WHERE id = ? AND status = 'PENDING'`, now, requestID); err != nil {
		return err
	}
	if err := insertPublicPoolEvent(tx, itemID, actorID, actorName, "取消申请", "供应商撤回分发申请", now); err != nil {
		return err
	}
	return tx.Commit()
}

func closeOtherPublicPoolRequests(tx publicPoolTx, itemID, keepID, reviewerID int64, reviewerName, note string, now int64) error {
	_, err := tx.Exec(`
		UPDATE quark_public_pool_requests
		SET status = 'REJECTED', review_note = ?, reviewer_id = ?, reviewer_name = ?, reviewed_at = ?, updated_at = ?
		WHERE item_id = ? AND id <> ? AND status = 'PENDING'`,
		note, reviewerID, reviewerName, now, now, itemID, keepID)
	return err
}

func (s *Store) RejectQuarkPublicPoolRequest(requestID, reviewerID int64, reviewerName, note string, offshelf bool) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return errors.New("拒绝分发必须填写拒绝备注")
	}
	if publicPoolNoteLen(note) > 500 {
		return errors.New("拒绝备注最多 500 字")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var itemID, applicantOrgID int64
	var status, applicantOrgName string
	if err := tx.QueryRow(`SELECT item_id, applicant_org_id, COALESCE(applicant_org_name, ''), status FROM quark_public_pool_requests WHERE id = ?`, requestID).Scan(&itemID, &applicantOrgID, &applicantOrgName, &status); err != nil {
		return errors.New("分发申请不存在")
	}
	if status != "PENDING" {
		return errors.New("该申请已处理，请刷新后重试")
	}
	item, err := scanPublicPoolItem(tx.QueryRow(`SELECT `+publicPoolSelectCols+` FROM quark_public_pool WHERE id = ?`, itemID))
	if err != nil {
		return errors.New("公共账号不存在")
	}
	if offshelf && item.DistributionStatus != "AVAILABLE" {
		return errors.New("当前账号状态不可同时下架，请先仅拒绝申请")
	}
	now := time.Now().UnixMilli()
	res, err := tx.Exec(`
		UPDATE quark_public_pool_requests
		SET status = 'REJECTED', review_note = ?, reviewer_id = ?, reviewer_name = ?, reviewed_at = ?, updated_at = ?
		WHERE id = ? AND status = 'PENDING'`, note, reviewerID, reviewerName, now, now, requestID)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return errors.New("该申请已处理，请刷新后重试")
	}
	if offshelf {
		if _, err := tx.Exec(`
			UPDATE quark_public_pool SET distribution_status = 'OFFLINE', last_review_note = ?,
			       offshelf_note = ?, offshelf_by = ?, offshelf_at = ?, updated_at = ?
			WHERE id = ? AND distribution_status = 'AVAILABLE'`, note, note, reviewerName, now, now, itemID); err != nil {
			return err
		}
		if err := closeOtherPublicPoolRequests(tx, itemID, requestID, reviewerID, reviewerName, "账号已下架", now); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`UPDATE quark_public_pool SET last_review_note = ?, updated_at = ? WHERE id = ?`, note, now, itemID); err != nil {
			return err
		}
	}
	action := "拒绝分发"
	if offshelf {
		action = "拒绝分发并下架"
	}
	if err := insertPublicPoolEvent(tx, itemID, reviewerID, reviewerName, action, fmt.Sprintf("拒绝 %s 的申请：%s", applicantOrgName, note), now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) OffshelfQuarkPublicPoolItem(itemID, actorID int64, actorName, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return errors.New("下架账号必须填写下架备注")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	item, err := scanPublicPoolItem(tx.QueryRow(`SELECT `+publicPoolSelectCols+` FROM quark_public_pool WHERE id = ?`, itemID))
	if err != nil {
		return errors.New("公共账号不存在")
	}
	if item.DistributionStatus != "AVAILABLE" {
		return errors.New("仅可下架池内可申请账号")
	}
	now := time.Now().UnixMilli()
	res, err := tx.Exec(`
		UPDATE quark_public_pool SET distribution_status = 'OFFLINE', offshelf_note = ?, offshelf_by = ?, offshelf_at = ?, updated_at = ?
		WHERE id = ? AND distribution_status = 'AVAILABLE'`, note, actorName, now, now, itemID)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return errors.New("账号状态已变化，请刷新后重试")
	}
	if err := closeOtherPublicPoolRequests(tx, itemID, 0, actorID, actorName, "账号已下架", now); err != nil {
		return err
	}
	if err := insertPublicPoolEvent(tx, itemID, actorID, actorName, "下架账号", note, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RestoreQuarkPublicPoolItem(itemID, actorID int64, actorName string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status, oldNote string
	if err := tx.QueryRow(`SELECT distribution_status, COALESCE(offshelf_note, '') FROM quark_public_pool WHERE id = ?`, itemID).Scan(&status, &oldNote); err != nil {
		return errors.New("公共账号不存在")
	}
	if status != "OFFLINE" {
		return errors.New("仅已下架账号可以恢复上架")
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`
		UPDATE quark_public_pool SET distribution_status = 'AVAILABLE', offshelf_note = '', offshelf_by = '', offshelf_at = 0, updated_at = ?
		WHERE id = ? AND distribution_status = 'OFFLINE'`, now, itemID); err != nil {
		return err
	}
	if err := insertPublicPoolEvent(tx, itemID, actorID, actorName, "恢复上架", "原下架备注："+oldNote, now); err != nil {
		return err
	}
	return tx.Commit()
}

func parsePublicPoolFollowers(raw string) *int64 {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	if s == "" {
		return nil
	}
	v, err := quarknorm.ParseFollowers(s)
	if err != nil {
		return nil
	}
	return v
}

type publicPoolDedupOwner struct {
	sourceRowID  int64
	sourceExists bool
}

func lookupPublicPoolDedupOwner(tx publicPoolTx, platform, kind, key string) (publicPoolDedupOwner, bool, error) {
	if key == "" {
		return publicPoolDedupOwner{}, false, nil
	}
	var owner publicPoolDedupOwner
	var exists int
	err := tx.QueryRow(`
		SELECT d.source_row_id,
		       CASE WHEN sr.id IS NULL THEN 0 ELSE 1 END
		FROM quark_dedup_keys d
		LEFT JOIN quark_source_rows sr ON sr.id = d.source_row_id
		WHERE d.platform = ? AND d.kind = ? AND d.key_val = ?`,
		platform, kind, key,
	).Scan(&owner.sourceRowID, &exists)
	if errors.Is(err, sql.ErrNoRows) {
		return publicPoolDedupOwner{}, false, nil
	}
	if err != nil {
		return publicPoolDedupOwner{}, false, err
	}
	owner.sourceExists = exists == 1
	return owner, true, nil
}

func syncPublicPoolToSubmissionTx(tx publicPoolTx, item model.QuarkPublicPoolItem, req model.QuarkPublicPoolRequest, now int64) (string, string, error) {
	if strings.TrimSpace(item.Homepage) == "" || strings.HasPrefix(strings.TrimSpace(item.URLKey), "id:") {
		return "", "", errors.New("该账号缺少有效主页链接，无法写入账号提报")
	}
	platform, urlKey, normID, err := quarknorm.NormalizeHomepage(item.Homepage, true)
	if err != nil {
		return "", "", errors.New("该账号主页链接无效，无法写入账号提报")
	}
	accountID := strings.TrimSpace(item.ExternalID)
	if accountID == "" {
		accountID = normID
	}
	if strings.TrimSpace(accountID) == "" {
		return "", "", errors.New("该账号缺少平台账号 ID，无法写入账号提报")
	}
	nick := strings.TrimSpace(item.Nickname)
	if nick == "" {
		nick = accountID
	}
	followers := parsePublicPoolFollowers(item.FollowersTotal)
	works := strings.TrimSpace(item.WorksTotal)

	var acctID, curOrgID, curGroupID int64
	var curOrgName string
	orderClause := ` ORDER BY CASE WHEN a.status <> 'REJECTED' THEN 0 ELSE 1 END, a.id DESC LIMIT 1`
	accountFound := false
	err = tx.QueryRow(`
		SELECT a.id, a.org_id, a.group_id, COALESCE(o.name, '')
		FROM quark_accounts a LEFT JOIN quark_orgs o ON o.id = a.org_id
		WHERE a.platform = ? AND a.url_key = ?`+orderClause, platform, urlKey).Scan(&acctID, &curOrgID, &curGroupID, &curOrgName)
	if err == nil {
		accountFound = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	if !accountFound {
		err = tx.QueryRow(`
			SELECT a.id, a.org_id, a.group_id, COALESCE(o.name, '')
			FROM quark_accounts a LEFT JOIN quark_orgs o ON o.id = a.org_id
			WHERE a.platform = ? AND LOWER(a.account_id) = LOWER(?) AND a.account_id <> ''`+orderClause, platform, accountID).Scan(&acctID, &curOrgID, &curGroupID, &curOrgName)
		if err == nil {
			accountFound = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return "", "", err
		}
	}
	idKey := strings.ToLower(accountID)
	idOwner, idKeyExists, err := lookupPublicPoolDedupOwner(tx, platform, "ID", idKey)
	if err != nil {
		return "", "", err
	}
	urlOwner, urlKeyExists, err := lookupPublicPoolDedupOwner(tx, platform, "URL", urlKey)
	if err != nil {
		return "", "", err
	}
	if !accountFound {
		// 兼容查重键归属与提报账号字段存在归一化差异的历史数据：通过查重键反查已有提报账号，避免重复写入。
		for _, owner := range []publicPoolDedupOwner{idOwner, urlOwner} {
			if !owner.sourceExists {
				continue
			}
			err = tx.QueryRow(`
				SELECT a.id, a.org_id, a.group_id, COALESCE(o.name, '')
				FROM quark_accounts a LEFT JOIN quark_orgs o ON o.id = a.org_id
				WHERE a.source_row_id = ?`+orderClause, owner.sourceRowID).Scan(&acctID, &curOrgID, &curGroupID, &curOrgName)
			if err == nil {
				accountFound = true
				break
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return "", "", err
			}
		}
	}
	if accountFound {
		if curOrgName == "" {
			curOrgName = fmt.Sprintf("机构#%d", curOrgID)
		}
		if curOrgID == req.ApplicantOrgID {
			return "existing_same_org", curOrgName, nil
		}
		if _, err := tx.Exec(`UPDATE quark_accounts SET org_id = ?, group_id = 0 WHERE id = ?`, req.ApplicantOrgID, acctID); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(`UPDATE quark_account_reviews SET org_id = ? WHERE account_id = ?`, req.ApplicantOrgID, acctID); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(`UPDATE quark_customer_edits SET org_id = ? WHERE account_id = ?`, req.ApplicantOrgID, acctID); err != nil {
			return "", "", err
		}
		return "existing_reassigned", curOrgName, nil
	}
	var srcID int64
	reuseSourceRow := (idKeyExists && idOwner.sourceExists) || (urlKeyExists && urlOwner.sourceExists)
	if reuseSourceRow {
		// 历史库/历史提报已经占用查重键但尚无账号提报：复用原来源行承接账号提报，
		// 避免重复插入查重键冲突，同时保留历史库记录本身。
		if idKeyExists && idOwner.sourceExists {
			srcID = idOwner.sourceRowID
		} else {
			srcID = urlOwner.sourceRowID
		}
	} else {
		fileHash := fmt.Sprintf("public-pool-%d-%d", req.ID, item.ID)
		importID, err := tx.InsertReturningID(`
			INSERT INTO quark_imports
			(org_id, group_id, actor_id, actor_name, kind, filename, file_hash, state,
			 min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works,
			 total, accepted, rejected, duplicates, keys_added, created_at)
			VALUES (?, 0, ?, ?, 'SUPPLIER', '公共账号池分发', ?, 'COMPLETED', 0, 0, 0, 0, 1, 1, 0, 0, 2, ?)`,
			req.ApplicantOrgID, req.ApplicantUserID, req.ApplicantUser, fileHash, now)
		if err != nil {
			return "", "", err
		}
		rawBytes, _ := json.Marshal(map[string]any{
			"source":     "PUBLIC_POOL",
			"poolItemId": item.ID,
			"platform":   platform,
			"nickname":   nick,
			"accountId":  accountID,
			"homepage":   urlKey,
		})
		srcID, err = tx.InsertReturningID(`
			INSERT INTO quark_source_rows
			(batch_id, org_id, row_no, raw_json, platform, nickname, account_id, homepage, url_key,
			 followers, works, category, reporter, outcome, reason)
			VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 'ACCEPTED', '')`,
			importID, req.ApplicantOrgID, string(rawBytes), platform, nick, accountID, urlKey, urlKey,
			followers, works, req.ApplicantUser)
		if err != nil {
			return "", "", err
		}
	}
	for _, kp := range []struct {
		kind   string
		val    string
		owner  publicPoolDedupOwner
		exists bool
	}{
		{"ID", idKey, idOwner, idKeyExists},
		{"URL", urlKey, urlOwner, urlKeyExists},
	} {
		if kp.exists {
			if kp.owner.sourceRowID != srcID {
				res, uErr := tx.Exec(`
					UPDATE quark_dedup_keys SET source_row_id = ?
					WHERE platform = ? AND kind = ? AND key_val = ? AND source_row_id = ?`,
					srcID, platform, kp.kind, kp.val, kp.owner.sourceRowID)
				if uErr != nil {
					return "", "", uErr
				}
				if aff, _ := res.RowsAffected(); aff == 0 {
					return "", "", errors.New("该账号命中全局查重库（并发或历史提报已占用），无法写入账号提报")
				}
			}
			continue
		}
		res, kErr := tx.Exec(`
			INSERT INTO quark_dedup_keys (platform, kind, key_val, source_row_id, export_id, confirmed)
			VALUES (?, ?, ?, ?, 0, 0)
			ON CONFLICT (platform, kind, key_val) DO NOTHING`, platform, kp.kind, kp.val, srcID)
		if kErr != nil {
			return "", "", kErr
		}
		if aff, _ := res.RowsAffected(); aff == 0 {
			return "", "", errors.New("该账号命中全局查重库（并发或历史提报已占用），无法写入账号提报")
		}
	}
	if _, err := tx.Exec(`
		INSERT INTO quark_accounts
		(org_id, group_id, actor_id, source_row_id, platform, nickname, account_id,
		 homepage, url_key, followers, works, category, reporter, status, review_state,
		 created_at)
		VALUES (?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 'READY', 'PENDING', ?)`,
		req.ApplicantOrgID, req.ApplicantUserID, srcID, platform, nick, accountID,
		urlKey, urlKey, followers, works, req.ApplicantUser, now); err != nil {
		return "", "", err
	}
	return "created", "", nil
}

func (s *Store) ApproveQuarkPublicPoolRequest(requestID, reviewerID int64, reviewerName string) (syncAction, prevOrgName, nextOrgName string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", "", "", err
	}
	defer tx.Rollback()
	var req model.QuarkPublicPoolRequest
	if err := tx.QueryRow(`
		SELECT id, item_id, applicant_org_id, applicant_user_id, applicant_user_name, status
		FROM quark_public_pool_requests WHERE id = ?`, requestID).Scan(
		&req.ID, &req.ItemID, &req.ApplicantOrgID, &req.ApplicantUserID, &req.ApplicantUser, &req.Status,
	); err != nil {
		return "", "", "", errors.New("分发申请不存在")
	}
	if req.Status != "PENDING" {
		return "", "", "", errors.New("该申请已处理，请刷新后重试")
	}
	org, err := getQuarkOrgForPublicPool(tx, req.ApplicantOrgID)
	if err != nil {
		return "", "", "", err
	}
	item, err := scanPublicPoolItem(tx.QueryRow(`SELECT `+publicPoolSelectCols+` FROM quark_public_pool WHERE id = ?`, req.ItemID))
	if err != nil {
		return "", "", "", errors.New("公共账号不存在")
	}
	if item.DistributionStatus != "AVAILABLE" || item.AssignedOrgID > 0 {
		return "", "", "", errors.New("该账号已被分发或下架，无法再次分发")
	}
	if isPublicPoolInvalid(item.InvalidData) {
		return "", "", "", errors.New("该账号已标记失效，不能分发")
	}
	if hit, aErr := hasQuarkAuthorizationTx(tx, item.Platform, item.URLKey, item.ExternalID); aErr != nil {
		return "", "", "", aErr
	} else if hit {
		return "", "", "", errors.New("该账号已经存在于【夸克授权库】")
	}
	now := time.Now().UnixMilli()
	res, err := tx.Exec(`
		UPDATE quark_public_pool
		SET distribution_status = 'ALLOCATED', assigned_org_id = ?, assigned_supplier = ?, assigned_at = ?, updated_at = ?
		WHERE id = ? AND distribution_status = 'AVAILABLE' AND assigned_org_id = 0`,
		req.ApplicantOrgID, org.Name, now, now, item.ID)
	if err != nil {
		return "", "", "", err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return "", "", "", errors.New("该账号已被其他管理员处理，请刷新后重试")
	}
	actionCode, prevOrg, syncErr := syncPublicPoolToSubmissionTx(tx, item, req, now)
	if syncErr != nil {
		return "", "", "", syncErr
	}
	res, err = tx.Exec(`
		UPDATE quark_public_pool_requests
		SET status = 'APPROVED', review_note = '', reviewer_id = ?, reviewer_name = ?, reviewed_at = ?, updated_at = ?
		WHERE id = ? AND status = 'PENDING'`, reviewerID, reviewerName, now, now, requestID)
	if err != nil {
		return "", "", "", err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return "", "", "", errors.New("该申请已被处理，请刷新后重试")
	}
	if err := closeOtherPublicPoolRequests(tx, item.ID, requestID, reviewerID, reviewerName, "该账号已分发给其他供应商", now); err != nil {
		return "", "", "", err
	}
	switch actionCode {
	case "existing_reassigned":
		syncAction = fmt.Sprintf("已有账号提报，归属机构由「%s」改为「%s」", prevOrg, org.Name)
	case "existing_same_org":
		syncAction = "已有账号提报，归属机构保持不变"
	default:
		syncAction = "已新建账号提报记录（待终审）"
	}
	if err := insertPublicPoolEvent(tx, item.ID, reviewerID, reviewerName, "允许分发",
		fmt.Sprintf("允许分发给 %s；%s", org.Name, syncAction), now); err != nil {
		return "", "", "", err
	}
	if err := tx.Commit(); err != nil {
		return "", "", "", err
	}
	return syncAction, prevOrg, org.Name, nil
}

type PublicPoolImportEntry struct {
	RowNo   int
	Item    model.QuarkPublicPoolItem
	RawJSON string
}

func (s *Store) ImportQuarkPublicPoolBatch(entries []PublicPoolImportEntry, preExceptions []model.QuarkBatchException, totalRows int, filename, actorName string) (created, updated, rejected int, exceptions []model.QuarkBatchException, batchID int64, err error) {
	now := time.Now().UnixMilli()
	exceptions = append([]model.QuarkBatchException{}, preExceptions...)
	rejected = len(exceptions)
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, 0, nil, 0, err
	}
	defer tx.Rollback()
	batchID, err = tx.InsertReturningID(`
		INSERT INTO quark_batches
		(org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at)
		VALUES (1, 'PUBLIC_POOL', ?, '', ?, ?, 0, 0, 0, 0, '[]', ?)`, filename, actorName, totalRows, now)
	if err != nil {
		return 0, 0, 0, nil, 0, err
	}
	for _, entry := range entries {
		it := entry.Item
		if hit, aErr := hasQuarkAuthorizationTx(tx, it.Platform, it.URLKey, it.ExternalID); aErr != nil {
			return 0, 0, 0, nil, 0, aErr
		} else if hit {
			exceptions = append(exceptions, model.QuarkBatchException{
				Sheet: "公共账号池", RowNo: entry.RowNo, Platform: it.Platform, Homepage: it.Homepage,
				Reason: "该账号已经存在于【夸克授权库】",
			})
			rejected++
			continue
		}
		var existingID int64
		err := tx.QueryRow(`SELECT id FROM quark_public_pool WHERE platform = ? AND url_key = ?`, it.Platform, it.URLKey).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.Exec(`
				INSERT INTO quark_public_pool
				(serial_no, platform, invalid_data, nickname, homepage, url_key, cross_platform_dup,
				 external_id, account_level, followers_total, works_total, audit_status, duplicate_status,
				 submit_time, upload_status, machine_reject_reason, note, raw_json, distribution_status,
				 source_batch_id, source_filename, created_by, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'AVAILABLE', ?, ?, ?, ?, ?)`,
				it.SerialNo, it.Platform, it.InvalidData, it.Nickname, it.Homepage, it.URLKey, it.CrossPlatformDup,
				it.ExternalID, it.AccountLevel, it.FollowersTotal, it.WorksTotal, it.AuditStatus, it.DuplicateStatus,
				it.SubmitTime, it.UploadStatus, it.MachineRejectReason, it.Note, entry.RawJSON,
				batchID, filename, actorName, now, now); err != nil {
				return 0, 0, 0, nil, 0, err
			}
			created++
		} else if err != nil {
			return 0, 0, 0, nil, 0, err
		} else {
			if _, err := tx.Exec(`
				UPDATE quark_public_pool SET
					serial_no = ?, invalid_data = ?, nickname = ?, homepage = ?, cross_platform_dup = ?,
					external_id = ?, account_level = ?, followers_total = ?, works_total = ?, audit_status = ?,
					duplicate_status = ?, submit_time = ?, upload_status = ?, machine_reject_reason = ?, note = ?,
					raw_json = ?, source_batch_id = ?, source_filename = ?, updated_at = ?
				WHERE id = ?`,
				it.SerialNo, it.InvalidData, it.Nickname, it.Homepage, it.CrossPlatformDup,
				it.ExternalID, it.AccountLevel, it.FollowersTotal, it.WorksTotal, it.AuditStatus,
				it.DuplicateStatus, it.SubmitTime, it.UploadStatus, it.MachineRejectReason, it.Note,
				entry.RawJSON, batchID, filename, now, existingID); err != nil {
				return 0, 0, 0, nil, 0, err
			}
			updated++
		}
	}
	sort.SliceStable(exceptions, func(i, j int) bool { return exceptions[i].RowNo < exceptions[j].RowNo })
	eb, _ := json.Marshal(exceptions)
	total := totalRows
	if total <= 0 {
		total = created + updated + rejected
	}
	if _, err := tx.Exec(`
		UPDATE quark_batches SET total = ?, matched = ?, created_count = ?, rejected = ?, exceptions_json = ?
		WHERE id = ?`, total, updated, created, rejected, string(eb), batchID); err != nil {
		return 0, 0, 0, nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, 0, nil, 0, err
	}
	return created, updated, rejected, exceptions, batchID, nil
}
