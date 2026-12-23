package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
)

// ==================== 夸克授权、官方授权库与高价值账号池存储引擎 ====================

type QuarkAuthFilter struct {
	OrgID         int64
	SupplierOnly  bool   // 外部供应商隔离：隐藏未认领客户表记录
	SourceFilter  string // ALL | SUPPLIER | CUSTOMER
	Platform      string
	Nature        string
	Linked        string // pending | linked
	ChannelResult string // 授权成功 | 授权中 | 授权失败 | 解除授权
	AccountLevel  string
	Tag           string // year_2025
	AuditStatus   string
	SubmitStart   string
	SubmitEnd     string
	LinkedStart   string
	LinkedEnd     string
	Keyword       string
	Page          int
	Limit         int
}

func computePlatformAuth(platform, dy, xhs string) string {
	val := ""
	if platform == "抖音" {
		val = dy
	} else if platform == "小红书" {
		val = xhs
	}
	if strings.TrimSpace(val) == "" {
		return "授权中"
	}
	return val
}

func scanQuarkAuth(scanner interface{ Scan(dest ...any) error }) (model.QuarkAuthItem, error) {
	var q model.QuarkAuthItem
	var manual int
	err := scanner.Scan(
		&q.ID, &q.OrgID, &q.SupplierName, &q.Nature, &q.Reporter, &q.QuarkNickname, &q.QuarkID,
		&q.Domain, &q.Platform, &q.ExternalNickname, &q.ExternalID, &q.Homepage, &q.URLKey,
		&q.SupplierLevel, &q.SubmitAuthAt, &q.LinkedAt, &q.AuthDouyin, &q.AuthXiaohongshu,
		&q.AuthDianping, &q.AuthCtrip, &q.CustomerLevel, &q.AccountLevel, &manual,
		&q.AuditStatus, &q.AuditNote, &q.Source, &q.CreatedAt, &q.UpdatedAt,
	)
	q.AccountLevelManual = manual == 1
	q.PlatformAuth = computePlatformAuth(q.Platform, q.AuthDouyin, q.AuthXiaohongshu)
	return q, err
}

const quarkSelectCols = `
	id, org_id, supplier_name, nature, reporter, quark_nickname, quark_id,
	domain, platform, external_nickname, external_id, homepage, url_key,
	supplier_level, submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu,
	auth_dianping, auth_ctrip, customer_level, account_level, account_level_manual,
	audit_status, audit_note, source, created_at, updated_at`

func buildQuarkAuthWhere(f QuarkAuthFilter) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	if f.SupplierOnly {
		conds = append(conds, "nature <> '' AND NOT (source = 'CUSTOMER' AND quark_id = '')")
	}
	switch f.SourceFilter {
	case "SUPPLIER":
		conds = append(conds, "nature <> '' AND NOT (source = 'CUSTOMER' AND quark_id = '')")
	case "CUSTOMER":
		conds = append(conds, "(nature = '' OR (source = 'CUSTOMER' AND quark_id = ''))")
	}
	if f.OrgID != 0 {
		if !f.SupplierOnly && f.OrgID == 1 {
			conds = append(conds, "org_id IN (0, 1)")
		} else {
			conds = append(conds, "org_id = ?")
			args = append(args, f.OrgID)
		}
	}
	if f.Platform != "" {
		conds = append(conds, "platform = ?")
		args = append(args, quarknorm.NormalizePlatform(f.Platform))
	}
	if f.Nature != "" {
		conds = append(conds, "nature = ?")
		args = append(args, f.Nature)
	}
	if f.Tag == "year_2025" {
		conds = append(conds, "(customer_level = '2' OR account_level LIKE '%25年%')")
	}
	switch f.Linked {
	case "pending":
		conds = append(conds, "linked_at = ''")
	case "linked":
		conds = append(conds, "linked_at <> ''")
	}
	if f.ChannelResult != "" {
		if f.ChannelResult == "授权中" {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) IN ('', '授权中')")
		} else {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) = ?")
			args = append(args, f.ChannelResult)
		}
	}
	if f.AccountLevel != "" {
		conds = append(conds, "(account_level = ? OR nature = ?)")
		args = append(args, f.AccountLevel, f.AccountLevel)
	}
	if f.AuditStatus != "" {
		conds = append(conds, "audit_status = ?")
		args = append(args, f.AuditStatus)
	}
	if f.SubmitStart != "" {
		conds = append(conds, "substr(submit_auth_at, 1, 10) >= ?")
		args = append(args, f.SubmitStart)
	}
	if f.SubmitEnd != "" {
		conds = append(conds, "substr(submit_auth_at, 1, 10) <= ?")
		args = append(args, f.SubmitEnd)
	}
	if f.LinkedStart != "" {
		conds = append(conds, "linked_at <> '' AND substr(linked_at, 1, 10) >= ?")
		args = append(args, f.LinkedStart)
	}
	if f.LinkedEnd != "" {
		conds = append(conds, "linked_at <> '' AND substr(linked_at, 1, 10) <= ?")
		args = append(args, f.LinkedEnd)
	}
	if q := strings.TrimSpace(f.Keyword); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(supplier_name LIKE ? OR quark_nickname LIKE ? OR quark_id LIKE ? OR external_nickname LIKE ? OR external_id LIKE ? OR homepage LIKE ? OR reporter LIKE ?)")
		args = append(args, like, like, like, like, like, like, like)
	}
	return strings.Join(conds, " AND "), args
}

func (s *Store) ListQuarkAuths() ([]model.QuarkAuthItem, error) {
	return s.ListQuarkAuthsFiltered(QuarkAuthFilter{})
}

func (s *Store) ListQuarkAuthsFiltered(f QuarkAuthFilter) ([]model.QuarkAuthItem, error) {
	list, _, err := s.ListQuarkAuthsPaged(f)
	return list, err
}

func (s *Store) ListQuarkAuthsPaged(f QuarkAuthFilter) ([]model.QuarkAuthItem, int, error) {
	where, args := buildQuarkAuthWhere(f)
	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_authorizations WHERE `+where, args...).Scan(&total)

	limit := f.Limit
	if limit <= 0 || limit > 30000 {
		limit = 50
	}
	offset := 0
	if f.Page > 1 {
		offset = (f.Page - 1) * limit
	}
	qArgs := append(append([]any{}, args...), limit, offset)
	sqlText := `
		SELECT ` + quarkSelectCols + `
		FROM quark_authorizations
		WHERE id IN (SELECT id FROM quark_authorizations WHERE ` + where + ` ORDER BY id DESC LIMIT ? OFFSET ?)
		ORDER BY id DESC`
	rows, err := s.db.Query(sqlText, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := make([]model.QuarkAuthItem, 0)
	for rows.Next() {
		item, err := scanQuarkAuth(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, item)
	}
	return list, total, nil
}

func (s *Store) GetQuarkSummaryScoped(orgID int64) (model.QuarkSummary, error) {
	return s.GetQuarkSummaryFiltered(QuarkAuthFilter{
		OrgID:        orgID,
		SupplierOnly: orgID != 0,
	})
}

func (s *Store) GetQuarkSummaryFiltered(f QuarkAuthFilter) (model.QuarkSummary, error) {
	f.ChannelResult = ""
	f.Page = 0
	f.Limit = 0
	f.Keyword = strings.TrimSpace(f.Keyword)
	cacheKey := fmt.Sprintf("quark:auth_summary:%d:%t:%s:%s:%s:%s:%s:%s:%s:%s:%s:%s:%s:%s",
		f.OrgID, f.SupplierOnly, f.SourceFilter, f.Platform, f.Nature, f.Linked,
		f.AccountLevel, f.Tag, f.AuditStatus, f.SubmitStart, f.SubmitEnd, f.LinkedStart, f.LinkedEnd, f.Keyword)
	return cacheLoadData(s, cacheKey, 2*time.Minute, func() (model.QuarkSummary, error) {
		var sum model.QuarkSummary
		where, args := buildQuarkAuthWhere(f)
		pAuthExpr := "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END)"
		err := s.db.QueryRow(`
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN TRIM(linked_at) = '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN TRIM(linked_at) <> '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '授权成功' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` IN ('', '授权中') THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '授权失败' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '解除授权' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN customer_level = '2' OR account_level LIKE '%25年%' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN nature = '高价值账号' OR account_level LIKE '%高价值%' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '抖音' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '抖音' AND auth_douyin = '授权成功' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '抖音' AND auth_douyin = '授权失败' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '小红书' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '小红书' AND auth_xiaohongshu = '授权成功' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN platform = '小红书' AND auth_xiaohongshu = '授权失败' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END), 0)
			FROM quark_authorizations
			WHERE `+where, args...,
		).Scan(
			&sum.Total, &sum.PendingLink, &sum.LinkedCount,
			&sum.AuthSuccess, &sum.AuthPending, &sum.AuthFailed, &sum.AuthRevoked,
			&sum.Year2025Count, &sum.HighValueCount,
			&sum.DouyinTotal, &sum.DouyinSuccess, &sum.DouyinFailed,
			&sum.XhsTotal, &sum.XhsSuccess, &sum.XhsFailed,
			&sum.PendingAuditCount,
		)
		if err != nil {
			return sum, err
		}
		if f.OrgID == 0 && !f.SupplierOnly {
			libSum, lErr := s.GetQuarkLibrarySummary(QuarkLibraryFilter{})
			if lErr == nil {
				sum.LibraryTotal = libSum.Total
			}
		}
		return sum, nil
	})
}

func (s *Store) recordQuarkAuthEvent(authID int64, actor, action, detail string) {
	if authID <= 0 {
		return
	}
	_, _ = s.db.Exec(`INSERT INTO quark_auth_events (authorization_id, actor_name, action, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		authID, actor, action, detail, time.Now().UnixMilli(),
	)
}

func (s *Store) ListQuarkAuthEvents(authID int64) ([]model.QuarkAuthEvent, error) {
	rows, err := s.db.Query(`SELECT id, authorization_id, actor_name, action, detail, created_at FROM quark_auth_events WHERE authorization_id = ? ORDER BY id DESC LIMIT 50`, authID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkAuthEvent, 0)
	for rows.Next() {
		var ev model.QuarkAuthEvent
		if err := rows.Scan(&ev.ID, &ev.AuthorizationID, &ev.ActorName, &ev.Action, &ev.Detail, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

// SaveQuarkAuth 保存或更新单条夸克授权档案，并自动与「高价值池」「官方授权库」「客户评级校准库」碰撞对齐
func (s *Store) SaveQuarkAuth(item model.QuarkAuthItem, actorName string) (created bool, err error) {
	s.quarkAuthMu.Lock()
	defer s.quarkAuthMu.Unlock()
	plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(item.Homepage, false)
	if normErr != nil {
		return false, normErr
	}
	if item.Platform != "" && quarknorm.NormalizePlatform(item.Platform) != plat {
		return false, errors.New("所选平台与主页链接域名不匹配")
	}
	if quarknorm.ContainsEmoji(item.QuarkNickname) || quarknorm.ContainsEmoji(item.ExternalNickname) {
		return false, errors.New("夸克昵称或外站昵称禁止包含表情符号（Emoji）")
	}

	item.Platform = plat
	item.Homepage = canonical
	item.URLKey = canonical
	if strings.TrimSpace(item.ExternalID) == "" {
		item.ExternalID = extID
	}
	if item.OrgID <= 0 {
		item.OrgID = 1
	}
	if item.Source == "" {
		item.Source = "SUPPLIER"
	}
	if item.Source == "SUPPLIER" {
		if item.OrgID <= 1 && item.SupplierName == "" {
			return false, errors.New("请选择归属合作供应商机构")
		}
		if item.OrgID > 1 {
			orgObj, oErr := s.GetOrgByID(item.OrgID)
			if oErr != nil || orgObj == nil || !orgObj.Active {
				return false, errors.New("所属合作机构已停用或不存在，暂停登记")
			}
			if strings.TrimSpace(item.SupplierName) == "" {
				item.SupplierName = orgObj.Name
			}
		}
		if strings.TrimSpace(item.Reporter) == "" || strings.TrimSpace(item.QuarkNickname) == "" || strings.TrimSpace(item.QuarkID) == "" || strings.TrimSpace(item.ExternalNickname) == "" || strings.TrimSpace(item.ExternalID) == "" {
			return false, errors.New("建联人、夸克昵称、夸克ID、外站昵称、外站ID均为必填项")
		}
	}
	if strings.TrimSpace(item.SupplierName) == "" {
		_ = s.db.QueryRow(`SELECT name FROM quark_orgs WHERE id = ?`, item.OrgID).Scan(&item.SupplierName)
	}
	if strings.TrimSpace(item.Nature) == "" {
		item.Nature = "普通账号"
	}
	if item.AuditStatus == "" {
		item.AuditStatus = "approved"
	}
	if strings.TrimSpace(item.SubmitAuthAt) == "" {
		item.SubmitAuthAt = time.Now().In(quarknorm.BeijingLocation()).Format("2006-01-02 15:04:05")
	} else {
		subNorm, ok := quarknorm.NormalizeBeijingDateTime(item.SubmitAuthAt)
		if !ok {
			return false, errors.New("提交授权时间格式无法识别")
		}
		item.SubmitAuthAt = subNorm
	}
	if strings.TrimSpace(item.LinkedAt) != "" {
		linkNorm, ok := quarknorm.NormalizeBeijingDateTime(item.LinkedAt)
		if !ok {
			return false, errors.New("关联时间格式无法识别")
		}
		item.LinkedAt = linkNorm
	}

	// 校验全局 quark_id 唯一性（同一夸克 ID 不可绑定不同外站主页）
	if qid := strings.TrimSpace(item.QuarkID); qid != "" {
		var conflictURL string
		if cErr := s.db.QueryRow(`SELECT url_key FROM quark_authorizations WHERE quark_id = ? AND url_key <> ? LIMIT 1`, qid, item.URLKey).Scan(&conflictURL); cErr == nil && conflictURL != "" {
			return false, errors.New("该夸克ID已被其他外站主页档案占用，请核对后重试")
		}
	}

	// 1. 自动匹配高价值池
	var hvHit int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_high_value WHERE platform = ? AND url_key = ?`, item.Platform, item.URLKey).Scan(&hvHit)
	if hvHit > 0 {
		item.Nature = "高价值账号"
	}

	// 2. 自动认领匹配「夸克官方授权库」已有的客户授权结果与关联时间
	var lib model.QuarkAuthLibraryItem
	libErr := s.db.QueryRow(`
		SELECT submit_auth_at, linked_at, customer_level, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip, domain
		FROM quark_auth_library WHERE platform = ? AND url_key = ?`, item.Platform, item.URLKey,
	).Scan(&lib.SubmitAuthAt, &lib.LinkedAt, &lib.CustomerLevel, &lib.AuthDouyin, &lib.AuthXiaohongshu, &lib.AuthDianping, &lib.AuthCtrip, &lib.Domain)
	if libErr == nil {
		if lib.LinkedAt != "" {
			item.LinkedAt = lib.LinkedAt
		}
		if lib.CustomerLevel != "" {
			item.CustomerLevel = lib.CustomerLevel
		}
		if lib.AuthDouyin != "" {
			item.AuthDouyin = lib.AuthDouyin
		}
		if lib.AuthXiaohongshu != "" {
			item.AuthXiaohongshu = lib.AuthXiaohongshu
		}
		if lib.AuthDianping != "" {
			item.AuthDianping = lib.AuthDianping
		}
		if lib.AuthCtrip != "" {
			item.AuthCtrip = lib.AuthCtrip
		}
		if item.Domain == "" && lib.Domain != "" {
			item.Domain = lib.Domain
		}
	}

	// 3. 自动匹配客户评级校准等级
	if item.AccountLevel == "" {
		var calLevel string
		if err := s.db.QueryRow(`SELECT level FROM quark_rating_calibration WHERE url_key = ?`, item.URLKey).Scan(&calLevel); err == nil && calLevel != "" {
			item.AccountLevel = calLevel
		} else if item.CustomerLevel == "2" {
			item.AccountLevel = "25年账号"
		} else {
			item.AccountLevel = item.SupplierLevel
		}
	}

	now := time.Now().UnixMilli()
	var existingID, existingOrgID int64
	var manualLock int
	var curLevel string
	_ = s.db.QueryRow(`
		SELECT id, org_id, account_level_manual, account_level
		FROM quark_authorizations
		WHERE platform = ? AND url_key = ?
		ORDER BY CASE WHEN org_id <= 1 AND nature = '' THEN 1 ELSE 0 END ASC, id ASC LIMIT 1`, item.Platform, item.URLKey).Scan(&existingID, &existingOrgID, &manualLock, &curLevel)

	if existingID > 0 && existingOrgID > 1 && item.OrgID > 1 && existingOrgID != item.OrgID {
		return false, errors.New("该达人主页已由其他合作机构登记建档，不可跨机构覆盖")
	}

	if existingID == 0 {
		newID, execErr := s.db.InsertReturningID(`
			INSERT INTO quark_authorizations (
				org_id, supplier_name, nature, reporter, quark_nickname, quark_id, domain, platform,
				external_nickname, external_id, homepage, url_key, supplier_level,
				submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
				customer_level, account_level, account_level_manual,
				audit_status, audit_note, source, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.OrgID, item.SupplierName, item.Nature, item.Reporter, item.QuarkNickname, item.QuarkID,
			item.Domain, item.Platform, item.ExternalNickname, item.ExternalID, item.Homepage, item.URLKey,
			item.SupplierLevel, item.SubmitAuthAt, item.LinkedAt, item.AuthDouyin, item.AuthXiaohongshu,
			item.AuthDianping, item.AuthCtrip, item.CustomerLevel, item.AccountLevel,
			boolToInt(item.AccountLevelManual), item.AuditStatus, item.AuditNote,
			item.Source, now, now,
		)
		if execErr != nil {
			return false, execErr
		}
		s.recordQuarkAuthEvent(newID, actorName, "登记入库", item.SupplierName+" 登记 "+item.Platform+" 档案")
		return true, nil
	}

	finalLevel := item.AccountLevel
	if manualLock == 1 && !item.AccountLevelManual {
		finalLevel = curLevel
	}
	_, execErr := s.db.Exec(`
		UPDATE quark_authorizations SET
			org_id = CASE WHEN ? > 0 THEN ? ELSE org_id END,
			supplier_name = CASE WHEN ? <> '' THEN ? ELSE supplier_name END,
			nature = ?,
			reporter = CASE WHEN ? <> '' THEN ? ELSE reporter END,
			quark_nickname = CASE WHEN ? <> '' THEN ? ELSE quark_nickname END,
			quark_id = CASE WHEN ? <> '' THEN ? ELSE quark_id END,
			domain = CASE WHEN ? <> '' THEN ? ELSE domain END,
			external_nickname = CASE WHEN ? <> '' THEN ? ELSE external_nickname END,
			external_id = CASE WHEN ? <> '' THEN ? ELSE external_id END,
			supplier_level = CASE WHEN ? <> '' THEN ? ELSE supplier_level END,
			submit_auth_at = CASE WHEN ? <> '' THEN ? ELSE submit_auth_at END,
			linked_at = CASE WHEN ? <> '' THEN ? ELSE linked_at END,
			auth_douyin = CASE WHEN ? <> '' THEN ? ELSE auth_douyin END,
			auth_xiaohongshu = CASE WHEN ? <> '' THEN ? ELSE auth_xiaohongshu END,
			auth_dianping = CASE WHEN ? <> '' THEN ? ELSE auth_dianping END,
			auth_ctrip = CASE WHEN ? <> '' THEN ? ELSE auth_ctrip END,
			customer_level = CASE WHEN ? <> '' THEN ? ELSE customer_level END,
			account_level = ?,
			updated_at = ?
		WHERE id = ?`,
		item.OrgID, item.OrgID,
		item.SupplierName, item.SupplierName,
		item.Nature,
		item.Reporter, item.Reporter,
		item.QuarkNickname, item.QuarkNickname,
		item.QuarkID, item.QuarkID,
		item.Domain, item.Domain,
		item.ExternalNickname, item.ExternalNickname,
		item.ExternalID, item.ExternalID,
		item.SupplierLevel, item.SupplierLevel,
		item.SubmitAuthAt, item.SubmitAuthAt,
		item.LinkedAt, item.LinkedAt,
		item.AuthDouyin, item.AuthDouyin,
		item.AuthXiaohongshu, item.AuthXiaohongshu,
		item.AuthDianping, item.AuthDianping,
		item.AuthCtrip, item.AuthCtrip,
		item.CustomerLevel, item.CustomerLevel,
		finalLevel,
		now, existingID,
	)
	s.recordQuarkAuthEvent(existingID, actorName, "档案更新", "自动认领或更新授权信息")
	return false, execErr
}

// SyncCustomerRowToQuark 同步单条官方客户授权表行
func (s *Store) SyncCustomerRowToQuark(row model.QuarkAuthItem, batchID int64, filename, actorName string) (matched bool, err error) {
	m, _, _, err := s.SyncCustomerRowsChunk([]model.QuarkAuthItem{row}, batchID, filename, actorName)
	return m > 0, err
}

// SyncCustomerRowsChunk 在单个事务内同步最多 250 行官方客户授权数据至「夸克官方授权库」与「夸克授权台账」
func (s *Store) SyncCustomerRowsChunk(chunk []model.QuarkAuthItem, batchID int64, filename, actorName string) (matchedCnt, createdCnt int, exList []model.QuarkBatchException, err error) {
	if len(chunk) == 0 {
		return 0, 0, nil, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, nil, err
	}
	defer tx.Rollback()

	defaultOrgName := "官方未认领"
	_ = tx.QueryRow(`SELECT name FROM quark_orgs WHERE id = 1`).Scan(&defaultOrgName)
	if strings.TrimSpace(defaultOrgName) == "" {
		defaultOrgName = "官方未认领"
	}

	now := time.Now().UnixMilli()
	for _, row := range chunk {
		plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(row.Homepage, false)
		if normErr != nil {
			exList = append(exList, model.QuarkBatchException{Platform: row.Platform, Homepage: row.Homepage, Reason: normErr.Error()})
			continue
		}
		if subNorm, ok := quarknorm.NormalizeBeijingDateTime(row.SubmitAuthAt); ok {
			row.SubmitAuthAt = subNorm
		}
		if linkNorm, ok := quarknorm.NormalizeBeijingDateTime(row.LinkedAt); ok {
			row.LinkedAt = linkNorm
		}

		if _, libErr := tx.Exec(`
			INSERT INTO quark_auth_library (
				platform, url_key, homepage, external_id, account_name, author_name, domain,
				customer_level, submit_auth_at, linked_at,
				auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
				batch_id, filename, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(platform, url_key) DO UPDATE SET
				homepage = excluded.homepage,
				external_id = CASE WHEN excluded.external_id <> '' THEN excluded.external_id ELSE quark_auth_library.external_id END,
				account_name = CASE WHEN excluded.account_name <> '' THEN excluded.account_name ELSE quark_auth_library.account_name END,
				author_name = CASE WHEN excluded.author_name <> '' THEN excluded.author_name ELSE quark_auth_library.author_name END,
				domain = CASE WHEN excluded.domain <> '' THEN excluded.domain ELSE quark_auth_library.domain END,
				customer_level = excluded.customer_level,
				submit_auth_at = CASE WHEN excluded.submit_auth_at <> '' THEN excluded.submit_auth_at ELSE quark_auth_library.submit_auth_at END,
				linked_at = excluded.linked_at,
				auth_douyin = excluded.auth_douyin,
				auth_xiaohongshu = excluded.auth_xiaohongshu,
				auth_dianping = excluded.auth_dianping,
				auth_ctrip = excluded.auth_ctrip,
				batch_id = excluded.batch_id,
				filename = excluded.filename,
				updated_at = excluded.updated_at`,
			plat, canonical, canonical, extID, row.QuarkNickname, row.ExternalNickname, row.Domain,
			row.CustomerLevel, row.SubmitAuthAt, row.LinkedAt,
			row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip,
			batchID, filename, now,
		); libErr != nil {
			return 0, 0, nil, libErr
		}

		rows, qErr := tx.Query(`SELECT id, account_level_manual, account_level FROM quark_authorizations WHERE platform = ? AND url_key = ?`, plat, canonical)
		if qErr != nil {
			return 0, 0, nil, qErr
		}
		type hit struct {
			id     int64
			manual int
			level  string
		}
		var hits []hit
		for rows.Next() {
			var h hit
			if rows.Scan(&h.id, &h.manual, &h.level) == nil {
				hits = append(hits, h)
			}
		}
		rows.Close()

		if len(hits) == 0 {
			nextLevel := row.AccountLevel
			if row.CustomerLevel == "2" && nextLevel == "" {
				nextLevel = "25年账号"
			}
			if _, execErr := tx.Exec(`
				INSERT INTO quark_authorizations (
					org_id, supplier_name, nature, reporter, quark_nickname, quark_id, domain, platform,
					external_nickname, external_id, homepage, url_key, supplier_level,
					submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
					customer_level, account_level, account_level_manual,
					audit_status, audit_note, source, created_at, updated_at
				) VALUES (1, ?, '', '', ?, '', ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, 0, 'approved', '', 'CUSTOMER', ?, ?)`,
				defaultOrgName, row.QuarkNickname, row.Domain, plat, row.ExternalNickname, extID, canonical, canonical,
				row.SubmitAuthAt, row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip,
				row.CustomerLevel, nextLevel, now, now,
			); execErr != nil {
				return 0, 0, nil, execErr
			}
			createdCnt++
			continue
		}

		matchedCnt++
		for _, h := range hits {
			nextLevel := h.level
			if h.manual == 0 {
				if row.CustomerLevel == "2" {
					nextLevel = "25年账号"
				} else if row.AccountLevel != "" {
					nextLevel = row.AccountLevel
				}
			}
			if _, uErr := tx.Exec(`
				UPDATE quark_authorizations SET
					domain = CASE WHEN ? <> '' THEN ? ELSE domain END,
					submit_auth_at = CASE WHEN ? <> '' THEN ? ELSE submit_auth_at END,
					linked_at = ?,
					auth_douyin = ?,
					auth_xiaohongshu = ?,
					auth_dianping = ?,
					auth_ctrip = ?,
					customer_level = ?,
					account_level = ?,
					updated_at = ?
				WHERE id = ?`,
				row.Domain, row.Domain,
				row.SubmitAuthAt, row.SubmitAuthAt,
				row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip,
				row.CustomerLevel, nextLevel, now, h.id,
			); uErr != nil {
				return 0, 0, nil, uErr
			}
			_, _ = tx.Exec(`INSERT INTO quark_auth_events (authorization_id, actor_name, action, detail, created_at) VALUES (?, ?, '官方表覆盖同步', ?, ?)`,
				h.id, actorName, "来源文件："+filename, now,
			)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, nil, err
	}
	return matchedCnt, createdCnt, exList, nil
}

type QuarkLibraryFilter struct {
	Platform      string
	Linked        string
	ChannelResult string
	SubmitStart   string
	SubmitEnd     string
	LinkedStart   string
	LinkedEnd     string
	Keyword       string
	Page          int
	Limit         int
}

type QuarkLibrarySummary struct {
	Total       int `json:"total"`
	LinkedCount int `json:"linkedCount"`
	PendingLink int `json:"pendingLink"`
	AuthSuccess int `json:"authSuccess"`
	AuthPending int `json:"authPending"`
	AuthFailed  int `json:"authFailed"`
	AuthRevoked int `json:"authRevoked"`
}

func buildQuarkLibraryWhere(f QuarkLibraryFilter) (string, []any) {
	conds := []string{"1=1"}
	args := []any{}
	if f.Platform != "" {
		conds = append(conds, "platform = ?")
		args = append(args, quarknorm.NormalizePlatform(f.Platform))
	}
	switch f.Linked {
	case "pending":
		conds = append(conds, "linked_at = ''")
	case "linked":
		conds = append(conds, "linked_at <> ''")
	}
	if f.ChannelResult != "" {
		if f.ChannelResult == "授权中" {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) IN ('', '授权中')")
		} else {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) = ?")
			args = append(args, f.ChannelResult)
		}
	}
	if f.SubmitStart != "" {
		conds = append(conds, "substr(submit_auth_at, 1, 10) >= ?")
		args = append(args, f.SubmitStart)
	}
	if f.SubmitEnd != "" {
		conds = append(conds, "substr(submit_auth_at, 1, 10) <= ?")
		args = append(args, f.SubmitEnd)
	}
	if f.LinkedStart != "" {
		conds = append(conds, "linked_at <> '' AND substr(linked_at, 1, 10) >= ?")
		args = append(args, f.LinkedStart)
	}
	if f.LinkedEnd != "" {
		conds = append(conds, "linked_at <> '' AND substr(linked_at, 1, 10) <= ?")
		args = append(args, f.LinkedEnd)
	}
	if q := strings.TrimSpace(f.Keyword); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(account_name LIKE ? OR author_name LIKE ? OR external_id LIKE ? OR homepage LIKE ? OR domain LIKE ? OR filename LIKE ?)")
		args = append(args, like, like, like, like, like, like)
	}
	return strings.Join(conds, " AND "), args
}

func (s *Store) GetQuarkLibrarySummary(f QuarkLibraryFilter) (QuarkLibrarySummary, error) {
	cacheKey := fmt.Sprintf("quark:lib_summary:%s:%s:%s:%s:%s:%s:%s:%s",
		f.Platform, f.Linked, f.ChannelResult, f.SubmitStart, f.SubmitEnd, f.LinkedStart, f.LinkedEnd, strings.TrimSpace(f.Keyword))
	return cacheLoadData(s, cacheKey, 2*time.Minute, func() (QuarkLibrarySummary, error) {
		where, args := buildQuarkLibraryWhere(f)
		pAuthExpr := "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END)"
		var sum QuarkLibrarySummary
		err := s.db.QueryRow(`
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN TRIM(linked_at) <> '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN TRIM(linked_at) = '' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '授权成功' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` IN ('', '授权中') THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '授权失败' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN `+pAuthExpr+` = '解除授权' THEN 1 ELSE 0 END), 0)
			FROM quark_auth_library WHERE `+where, args...).Scan(
			&sum.Total, &sum.LinkedCount, &sum.PendingLink,
			&sum.AuthSuccess, &sum.AuthPending, &sum.AuthFailed, &sum.AuthRevoked,
		)
		return sum, err
	})
}

func (s *Store) ListQuarkLibraryFiltered(f QuarkLibraryFilter) ([]model.QuarkAuthLibraryItem, error) {
	f.Page = 1
	f.Limit = 30000
	list, _, err := s.ListQuarkLibraryPaged(f)
	return list, err
}

func (s *Store) ListQuarkLibraryPaged(f QuarkLibraryFilter) ([]model.QuarkAuthLibraryItem, int, error) {
	where, args := buildQuarkLibraryWhere(f)
	var total int
	if libSum, err := s.GetQuarkLibrarySummary(f); err == nil {
		total = libSum.Total
	} else {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_auth_library WHERE `+where, args...).Scan(&total)
	}

	limit := f.Limit
	if limit <= 0 || limit > 30000 {
		limit = 50
	}
	offset := 0
	if f.Page > 1 {
		offset = (f.Page - 1) * limit
	}
	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(`
		SELECT l.id, l.platform, l.url_key, l.homepage, l.external_id, l.account_name, l.author_name, l.domain,
		       l.customer_level, l.submit_auth_at, l.linked_at, l.auth_douyin, l.auth_xiaohongshu, l.auth_dianping, l.auth_ctrip,
		       l.batch_id, l.filename, l.updated_at
		FROM (SELECT id FROM quark_auth_library WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?) page
		JOIN quark_auth_library l ON l.id = page.id
		ORDER BY l.id DESC`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.QuarkAuthLibraryItem, 0)
	for rows.Next() {
		var it model.QuarkAuthLibraryItem
		if err := rows.Scan(
			&it.ID, &it.Platform, &it.URLKey, &it.Homepage, &it.ExternalID, &it.AccountName, &it.AuthorName, &it.Domain,
			&it.CustomerLevel, &it.SubmitAuthAt, &it.LinkedAt, &it.AuthDouyin, &it.AuthXiaohongshu, &it.AuthDianping, &it.AuthCtrip,
			&it.BatchID, &it.Filename, &it.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		it.PlatformAuth = computePlatformAuth(it.Platform, it.AuthDouyin, it.AuthXiaohongshu)
		out = append(out, it)
	}
	return out, total, nil
}

func (s *Store) UpdateQuarkAuth(id int64, item model.QuarkAuthItem, actorName string) error {
	if quarknorm.ContainsEmoji(item.QuarkNickname) || quarknorm.ContainsEmoji(item.ExternalNickname) {
		return errors.New("昵称禁止包含表情符号（Emoji）")
	}
	var existing model.QuarkAuthItem
	var manualInt int
	err := s.db.QueryRow(`
		SELECT supplier_name, nature, reporter, quark_nickname, quark_id, domain, external_nickname, external_id,
		       submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
		       customer_level, account_level, account_level_manual, audit_status, audit_note
		FROM quark_authorizations WHERE id = ?`, id).Scan(
		&existing.SupplierName, &existing.Nature, &existing.Reporter, &existing.QuarkNickname, &existing.QuarkID,
		&existing.Domain, &existing.ExternalNickname, &existing.ExternalID,
		&existing.SubmitAuthAt, &existing.LinkedAt, &existing.AuthDouyin, &existing.AuthXiaohongshu,
		&existing.AuthDianping, &existing.AuthCtrip,
		&existing.CustomerLevel, &existing.AccountLevel, &manualInt, &existing.AuditStatus, &existing.AuditNote,
	)
	if err != nil {
		return errors.New("授权档案不存在")
	}
	existing.AccountLevelManual = manualInt == 1

	subAt := existing.SubmitAuthAt
	if strings.TrimSpace(item.SubmitAuthAt) != "" {
		norm, ok := quarknorm.NormalizeBeijingDateTime(item.SubmitAuthAt)
		if !ok {
			return errors.New("提交授权时间格式无效")
		}
		subAt = norm
	}
	linkAt := strings.TrimSpace(item.LinkedAt)
	if linkAt != "" {
		norm, ok := quarknorm.NormalizeBeijingDateTime(linkAt)
		if !ok {
			return errors.New("后台关联时间格式无效")
		}
		linkAt = norm
	}

	pick := func(nextVal, curVal string) string {
		v := strings.TrimSpace(nextVal)
		if v == "" {
			return curVal
		}
		return v
	}

	supplierName := pick(item.SupplierName, existing.SupplierName)
	nature := pick(item.Nature, existing.Nature)
	reporter := pick(item.Reporter, existing.Reporter)
	quarkNick := pick(item.QuarkNickname, existing.QuarkNickname)
	quarkID := pick(item.QuarkID, existing.QuarkID)
	domain := pick(item.Domain, existing.Domain)
	extNick := pick(item.ExternalNickname, existing.ExternalNickname)
	extID := pick(item.ExternalID, existing.ExternalID)
	auditStatus := pick(item.AuditStatus, existing.AuditStatus)

	s.quarkAuthMu.Lock()
	defer s.quarkAuthMu.Unlock()
	if strings.TrimSpace(quarkID) != "" {
		var conflictID int64
		if cErr := s.db.QueryRow(`SELECT id FROM quark_authorizations WHERE quark_id = ? AND id <> ? LIMIT 1`, quarkID, id).Scan(&conflictID); cErr == nil && conflictID > 0 {
			return errors.New("该夸克ID已被其他授权档案占用，请核对后重试")
		}
	}

	_, err = s.db.Exec(`
		UPDATE quark_authorizations SET
			supplier_name = ?, nature = ?, reporter = ?, quark_nickname = ?, quark_id = ?,
			domain = ?, external_nickname = ?, external_id = ?,
			submit_auth_at = ?, linked_at = ?,
			auth_douyin = ?, auth_xiaohongshu = ?, auth_dianping = ?, auth_ctrip = ?,
			customer_level = ?, account_level = ?, account_level_manual = ?,
			audit_status = ?, audit_note = ?, updated_at = ?
		WHERE id = ?`,
		supplierName, nature, reporter, quarkNick, quarkID,
		domain, extNick, extID,
		subAt, linkAt,
		strings.TrimSpace(item.AuthDouyin), strings.TrimSpace(item.AuthXiaohongshu),
		strings.TrimSpace(item.AuthDianping), strings.TrimSpace(item.AuthCtrip),
		strings.TrimSpace(item.CustomerLevel), strings.TrimSpace(item.AccountLevel),
		boolToInt(item.AccountLevelManual),
		auditStatus, strings.TrimSpace(item.AuditNote), time.Now().UnixMilli(), id,
	)
	if err == nil {
		detail := fmt.Sprintf("关联：%s，等级：%s，抖音：%s，小红书：%s",
			func() string {
				if linkAt == "" {
					return "待关联"
				}
				return linkAt
			}(),
			item.AccountLevel, item.AuthDouyin, item.AuthXiaohongshu,
		)
		s.recordQuarkAuthEvent(id, actorName, "人工编辑校准", detail)
	}
	return err
}

func (s *Store) AuditQuarkAuth(id int64, status, note, level, actorName string) error {
	now := time.Now().UnixMilli()
	var err error
	if level != "" {
		_, err = s.db.Exec(`UPDATE quark_authorizations SET audit_status = ?, audit_note = ?, account_level = ?, account_level_manual = 1, updated_at = ? WHERE id = ?`, status, note, level, now, id)
	} else {
		_, err = s.db.Exec(`UPDATE quark_authorizations SET audit_status = ?, audit_note = ?, updated_at = ? WHERE id = ?`, status, note, now, id)
	}
	if err == nil {
		s.recordQuarkAuthEvent(id, actorName, "内部审核", status+" "+note)
	}
	return err
}

func (s *Store) DeleteQuarkAuth(id int64) error {
	_, err := s.db.Exec(`DELETE FROM quark_authorizations WHERE id = ?`, id)
	return err
}

func (s *Store) CalibrateQuarkHighValue() (poolTotal, newlyMarked, alreadyMarked int, err error) {
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM quark_high_value`).Scan(&poolTotal); err != nil {
		return 0, 0, 0, err
	}
	if poolTotal == 0 {
		return 0, 0, 0, nil
	}
	_ = s.db.QueryRow(`
		SELECT COUNT(*) FROM quark_authorizations a
		WHERE a.nature = '高价值账号'
		  AND EXISTS (SELECT 1 FROM quark_high_value hv WHERE hv.platform = a.platform AND hv.url_key = a.url_key)`).Scan(&alreadyMarked)
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`
		UPDATE quark_authorizations
		SET nature = '高价值账号', updated_at = ?
		WHERE nature <> '高价值账号'
		  AND EXISTS (SELECT 1 FROM quark_high_value hv WHERE hv.platform = quark_authorizations.platform AND hv.url_key = quark_authorizations.url_key)`,
		now,
	)
	if err != nil {
		return poolTotal, 0, alreadyMarked, err
	}
	n, _ := res.RowsAffected()
	return poolTotal, int(n), alreadyMarked, nil
}

// CalibrateQuarkAccountLevels 联合客户评级校准表与已分发账号评级，自动回填/清空未人工锁定的夸克授权账号等级
func (s *Store) CalibrateQuarkAccountLevels() (updated int, err error) {
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`
		UPDATE quark_authorizations
		SET account_level = COALESCE(
			(SELECT c.level FROM quark_rating_calibration c WHERE c.url_key = quark_authorizations.url_key LIMIT 1),
			(SELECT a.customer_level FROM quark_accounts a WHERE a.url_key = quark_authorizations.url_key AND a.status = 'EXPORTED' ORDER BY a.id DESC LIMIT 1),
			account_level
		),
		updated_at = ?
		WHERE account_level_manual = 0
		  AND (
		    EXISTS (SELECT 1 FROM quark_rating_calibration c WHERE c.url_key = quark_authorizations.url_key AND c.level <> quark_authorizations.account_level)
		    OR EXISTS (SELECT 1 FROM quark_accounts a WHERE a.url_key = quark_authorizations.url_key AND a.status = 'EXPORTED' AND a.customer_level <> '' AND a.customer_level <> quark_authorizations.account_level)
		  )`,
		now,
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ==================== 高价值账号池 ====================

func (s *Store) ListQuarkHighValueScoped(orgID int64) ([]model.QuarkHighValueItem, error) {
	return s.ListQuarkHighValueFilteredWithLevel(orgID, "", "", "", "")
}

func (s *Store) ListQuarkHighValueFiltered(orgID int64, platform, status, keyword string) ([]model.QuarkHighValueItem, error) {
	return s.ListQuarkHighValueFilteredWithLevel(orgID, platform, status, "", keyword)
}

type QuarkHighValueFilter struct {
	OrgID     int64
	Platform  string
	Status    string
	Level     string
	Keywords  []string
	Links     []string
	Note      string
	NoteEmpty bool
}

func isHighValueLinkTerm(term string) bool {
	lower := strings.ToLower(strings.TrimSpace(term))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// ListQuarkHighValueByFilter 支持普通关键字、批量主页链接与备注精确筛选。
// 返回 linkMatches 便于前端展示批量链接中已匹配与未匹配的明细。
func (s *Store) ListQuarkHighValueByFilter(f QuarkHighValueFilter) ([]model.QuarkHighValueItem, []model.QuarkHighValueLinkMatch, error) {
	conds := []string{"1=1"}
	args := []any{}
	if f.OrgID != 0 {
		conds = append(conds, "assigned_org_id = ?")
		args = append(args, f.OrgID)
	}
	if p := quarknorm.NormalizePlatform(f.Platform); p != "" {
		conds = append(conds, "platform = ?")
		args = append(args, p)
	}
	switch strings.TrimSpace(f.Status) {
	case "assigned":
		conds = append(conds, "assigned_org_id > 0")
	case "unassigned":
		conds = append(conds, "assigned_org_id = 0")
	}
	if lvl := strings.TrimSpace(f.Level); lvl != "" {
		conds = append(conds, "account_level = ?")
		args = append(args, lvl)
	}
	if f.NoteEmpty {
		conds = append(conds, "TRIM(note) = ''")
	} else if note := strings.TrimSpace(f.Note); note != "" {
		conds = append(conds, "TRIM(note) = ?")
		args = append(args, note)
	}

	keywordTerms := make([]string, 0, len(f.Keywords))
	for _, t := range f.Keywords {
		if v := strings.TrimSpace(t); v != "" && !isHighValueLinkTerm(v) {
			keywordTerms = append(keywordTerms, v)
		}
	}
	allLinks := make([]string, 0, len(f.Links)+len(f.Keywords))
	allLinks = append(allLinks, f.Links...)
	for _, t := range f.Keywords {
		if v := strings.TrimSpace(t); isHighValueLinkTerm(v) {
			allLinks = append(allLinks, v)
		}
	}
	linkMatches := make([]model.QuarkHighValueLinkMatch, 0, len(allLinks))
	type normalizedLink struct {
		input     string
		canonical string
	}
	validLinks := make([]normalizedLink, 0, len(allLinks))
	seenLink := map[string]struct{}{}
	for _, raw := range allLinks {
		input := strings.TrimSpace(raw)
		if input == "" {
			continue
		}
		match := model.QuarkHighValueLinkMatch{Input: input}
		_, canonical, _, err := quarknorm.NormalizeHomepage(input, true)
		if err != nil {
			match.Reason = err.Error()
			linkMatches = append(linkMatches, match)
			continue
		}
		match.NormalizedURL = canonical
		linkMatches = append(linkMatches, match)
		if _, ok := seenLink[canonical]; !ok {
			seenLink[canonical] = struct{}{}
			validLinks = append(validLinks, normalizedLink{input: input, canonical: canonical})
		}
	}

	searchTerms := len(keywordTerms) + len(validLinks)
	if searchTerms > 0 {
		orConds := make([]string, 0, searchTerms+len(validLinks))
		for _, kw := range keywordTerms {
			like := "%" + kw + "%"
			orConds = append(orConds, "(nickname LIKE ? OR homepage LIKE ? OR external_id LIKE ? OR assigned_supplier LIKE ? OR account_level LIKE ?)")
			args = append(args, like, like, like, like, like)
		}
		if len(validLinks) > 0 {
			ph := strings.TrimSuffix(strings.Repeat("?,", len(validLinks)), ",")
			orConds = append(orConds, "url_key IN ("+ph+")")
			for _, lk := range validLinks {
				args = append(args, lk.canonical)
			}
		}
		conds = append(conds, "("+strings.Join(orConds, " OR ")+")")
	} else if len(f.Keywords) > 0 || len(f.Links) > 0 {
		// 有搜索词但没有任何可用的普通关键字或合法链接时，明确返回空结果。
		hasRawTerm := false
		for _, t := range f.Keywords {
			if strings.TrimSpace(t) != "" {
				hasRawTerm = true
				break
			}
		}
		for _, t := range f.Links {
			if strings.TrimSpace(t) != "" {
				hasRawTerm = true
				break
			}
		}
		if hasRawTerm {
			conds = append(conds, "1=0")
		}
	}
	sqlText := `SELECT id, platform, nickname, homepage, url_key, external_id, account_level, assigned_org_id, assigned_supplier, assigned_at, note, updated_at FROM quark_high_value WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY id DESC`
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	list := make([]model.QuarkHighValueItem, 0)
	hitURLKeys := map[string]bool{}
	for rows.Next() {
		var hv model.QuarkHighValueItem
		if err := rows.Scan(&hv.ID, &hv.Platform, &hv.Nickname, &hv.Homepage, &hv.URLKey, &hv.ExternalID, &hv.AccountLevel, &hv.AssignedOrgID, &hv.AssignedSupplier, &hv.AssignedAt, &hv.Note, &hv.UpdatedAt); err != nil {
			return nil, nil, err
		}
		hitURLKeys[hv.URLKey] = true
		list = append(list, hv)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for i := range linkMatches {
		if linkMatches[i].NormalizedURL == "" {
			continue
		}
		if hitURLKeys[linkMatches[i].NormalizedURL] {
			linkMatches[i].Matched = true
		} else {
			linkMatches[i].Reason = "当前筛选条件下未命中高价值账号"
		}
	}
	return list, linkMatches, nil
}

func (s *Store) ListQuarkHighValueFilteredWithLevel(orgID int64, platform, status, level, keyword string) ([]model.QuarkHighValueItem, error) {
	keywords := make([]string, 0, 1)
	if q := strings.TrimSpace(keyword); q != "" {
		keywords = append(keywords, q)
	}
	list, _, err := s.ListQuarkHighValueByFilter(QuarkHighValueFilter{
		OrgID:    orgID,
		Platform: platform,
		Status:   status,
		Level:    level,
		Keywords: keywords,
	})
	return list, err
}

func (s *Store) ListQuarkHighValueNoteOptions(orgID int64) ([]model.QuarkHighValueNoteOption, error) {
	cond := ""
	args := []any{}
	if orgID != 0 {
		cond = " WHERE assigned_org_id = ?"
		args = append(args, orgID)
	}
	rows, err := s.db.Query(`
		SELECT TRIM(note) AS n, COUNT(*) AS cnt
		FROM quark_high_value`+cond+`
		GROUP BY TRIM(note)
		ORDER BY CASE WHEN TRIM(note) = '' THEN 1 ELSE 0 END, cnt DESC, n ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkHighValueNoteOption, 0)
	for rows.Next() {
		var opt model.QuarkHighValueNoteOption
		if err := rows.Scan(&opt.Note, &opt.Count); err != nil {
			return nil, err
		}
		out = append(out, opt)
	}
	return out, rows.Err()
}

// BatchUpdateQuarkHighValueNote 批量统一覆盖或清空高价值账号备注，并写入流转轨迹。
func (s *Store) BatchUpdateQuarkHighValueNote(ids []int64, note, actorName string) (int, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 500 {
		return 0, errors.New("备注最多 500 字")
	}
	seen := make(map[int64]struct{}, len(ids))
	cleanIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return 0, errors.New("请选择需要修改备注的高价值账号")
	}
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	updated := 0
	for start := 0; start < len(cleanIDs); start += 400 {
		end := start + 400
		if end > len(cleanIDs) {
			end = len(cleanIDs)
		}
		chunk := cleanIDs[start:end]
		ph := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		qArgs := make([]any, 0, len(chunk))
		for _, id := range chunk {
			qArgs = append(qArgs, id)
		}
		rows, err := tx.Query(`SELECT id, assigned_supplier FROM quark_high_value WHERE id IN (`+ph+`)`, qArgs...)
		if err != nil {
			return 0, err
		}
		type rowInfo struct {
			id   int64
			from string
		}
		found := make([]rowInfo, 0, len(chunk))
		for rows.Next() {
			var ri rowInfo
			if err := rows.Scan(&ri.id, &ri.from); err != nil {
				rows.Close()
				return 0, err
			}
			found = append(found, ri)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return 0, err
		}
		rows.Close()
		if len(found) == 0 {
			continue
		}
		idsForUpdate := make([]any, 0, len(found)+2)
		idsForUpdate = append(idsForUpdate, note, now)
		for _, ri := range found {
			idsForUpdate = append(idsForUpdate, ri.id)
		}
		res, err := tx.Exec(`UPDATE quark_high_value SET note = ?, updated_at = ? WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(found)), ",")+`)`, idsForUpdate...)
		if err != nil {
			return 0, err
		}
		aff, _ := res.RowsAffected()
		updated += int(aff)
		evNote := note
		if evNote == "" {
			evNote = "清空备注"
		}
		for evStart := 0; evStart < len(found); evStart += 100 {
			evEnd := evStart + 100
			if evEnd > len(found) {
				evEnd = len(found)
			}
			slice := found[evStart:evEnd]
			tuples := make([]string, 0, len(slice))
			evArgs := make([]any, 0, len(slice)*7)
			for _, ri := range slice {
				tuples = append(tuples, "(?, ?, ?, ?, ?, ?, ?)")
				evArgs = append(evArgs, ri.id, actorName, "批量备注", ri.from, ri.from, evNote, now)
			}
			if _, err := tx.Exec(`INSERT INTO quark_hv_events (account_id, actor_name, action, from_org, to_org, note, created_at) VALUES `+strings.Join(tuples, ","), evArgs...); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

type highValueRunner interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

func upsertQuarkHighValueWithRunner(runner highValueRunner, item model.QuarkHighValueItem, now int64) (created bool, err error) {
	plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(item.Homepage, true)
	if normErr != nil {
		return false, normErr
	}
	nick := strings.TrimSpace(item.Nickname)
	if quarknorm.ContainsEmoji(nick) {
		return false, errors.New("昵称禁止包含表情符号")
	}
	lvl := strings.TrimSpace(item.AccountLevel)
	note := strings.TrimSpace(item.Note)
	var existingID int64
	_ = runner.QueryRow(`SELECT id FROM quark_high_value WHERE platform = ? AND url_key = ?`, plat, canonical).Scan(&existingID)
	if existingID == 0 {
		_, err = runner.Exec(`
			INSERT INTO quark_high_value (platform, nickname, homepage, url_key, external_id, account_level, assigned_org_id, assigned_supplier, assigned_at, note, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			plat, nick, canonical, canonical, extID, lvl, item.AssignedOrgID, item.AssignedSupplier, item.AssignedAt, note, now,
		)
		return err == nil, err
	}
	var assignedAt int64
	if item.AssignedOrgID > 0 {
		assignedAt = item.AssignedAt
		if assignedAt == 0 {
			assignedAt = now
		}
	}
	_, err = runner.Exec(`
		UPDATE quark_high_value SET
			nickname = CASE WHEN ? <> '' THEN ? ELSE nickname END,
			account_level = CASE WHEN ? <> '' THEN ? ELSE account_level END,
			assigned_org_id = CASE WHEN ? > 0 THEN ? ELSE assigned_org_id END,
			assigned_supplier = CASE WHEN ? <> '' THEN ? ELSE assigned_supplier END,
			assigned_at = CASE WHEN ? > 0 AND assigned_org_id <> ? THEN ? ELSE assigned_at END,
			note = CASE WHEN ? <> '' THEN ? ELSE note END,
			updated_at = ?
		WHERE id = ?`,
		nick, nick,
		lvl, lvl,
		item.AssignedOrgID, item.AssignedOrgID,
		item.AssignedSupplier, item.AssignedSupplier,
		item.AssignedOrgID, item.AssignedOrgID, assignedAt,
		note, note,
		now, existingID,
	)
	return false, err
}

func (s *Store) UpsertQuarkHighValue(item model.QuarkHighValueItem) (created bool, err error) {
	return upsertQuarkHighValueWithRunner(s.db, item, time.Now().UnixMilli())
}

// HighValueBatchInput 单条高价值批量导入输入（保留原始行号与链接用于异常明细回执）
type HighValueBatchInput struct {
	RowNo int
	Item  model.QuarkHighValueItem
}

// UpsertQuarkHighValueBatch 分段事务批量写入高价值账号，兼顾约 3 万级重导补齐等级的性能与单行异常隔离
func (s *Store) UpsertQuarkHighValueBatch(entries []HighValueBatchInput) (createdCnt, matchedCnt int, exceptions []model.QuarkBatchException, err error) {
	const chunkSize = 500
	exceptions = make([]model.QuarkBatchException, 0)
	now := time.Now().UnixMilli()
	for start := 0; start < len(entries); start += chunkSize {
		end := start + chunkSize
		if end > len(entries) {
			end = len(entries)
		}
		tx, txErr := s.db.Begin()
		if txErr != nil {
			return createdCnt, matchedCnt, exceptions, txErr
		}
		for _, entry := range entries[start:end] {
			created, uErr := upsertQuarkHighValueWithRunner(tx, entry.Item, now)
			if uErr != nil {
				exceptions = append(exceptions, model.QuarkBatchException{
					Sheet:    "高价值导入",
					RowNo:    entry.RowNo,
					Homepage: entry.Item.Homepage,
					Reason:   uErr.Error(),
				})
				continue
			}
			if created {
				createdCnt++
			} else {
				matchedCnt++
			}
		}
		if cErr := tx.Commit(); cErr != nil {
			_ = tx.Rollback()
			return createdCnt, matchedCnt, exceptions, cErr
		}
	}
	return createdCnt, matchedCnt, exceptions, nil
}

func (s *Store) AssignQuarkHighValueToOrg(ids []int64, orgID int64, supplierName, note, actorName string) error {
	seen := make(map[int64]struct{}, len(ids))
	cleanIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return nil
	}

	now := time.Now().UnixMilli()
	if orgID > 0 {
		if orgID == 1 {
			return errors.New("不可将高价值账号派发给系统内部机构")
		}
		orgObj, err := s.GetOrgByID(orgID)
		if err != nil || orgObj == nil || !orgObj.HasProject("quark_account") {
			return errors.New("目标供应商机构不存在或未签约夸克引入业务")
		}
		// 机构名称始终以服务端机构表为准，避免前端传入不一致的展示名称。
		supplierName = orgObj.Name
	} else {
		// orgId=0 一律按收回公海处理，忽略前端传入的机构名。
		supplierName = ""
	}

	assignedAt := now
	action := "定向下发"
	if orgID == 0 && supplierName == "" {
		assignedAt = 0
		action = "收回公海"
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const chunkSize = 500
	const eventBatchSize = 100
	for start := 0; start < len(cleanIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(cleanIDs) {
			end = len(cleanIDs)
		}
		chunk := cleanIDs[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		queryArgs := make([]any, 0, len(chunk))
		for _, id := range chunk {
			queryArgs = append(queryArgs, id)
		}

		prevByID := make(map[int64]string, len(chunk))
		rows, err := tx.Query(`SELECT id, assigned_supplier FROM quark_high_value WHERE id IN (`+placeholders+`)`, queryArgs...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var prev string
			if scanErr := rows.Scan(&id, &prev); scanErr != nil {
				rows.Close()
				return scanErr
			}
			prevByID[id] = prev
		}
		if rowErr := rows.Err(); rowErr != nil {
			rows.Close()
			return rowErr
		}
		rows.Close()

		matchedIDs := make([]int64, 0, len(prevByID))
		for _, id := range chunk {
			if _, ok := prevByID[id]; ok {
				matchedIDs = append(matchedIDs, id)
			}
		}
		if len(matchedIDs) == 0 {
			continue
		}

		updPlaceholders := strings.TrimSuffix(strings.Repeat("?,", len(matchedIDs)), ",")
		updArgs := make([]any, 0, 4+len(matchedIDs))
		updArgs = append(updArgs, orgID, supplierName, assignedAt, now)
		for _, id := range matchedIDs {
			updArgs = append(updArgs, id)
		}
		if _, err := tx.Exec(`UPDATE quark_high_value SET assigned_org_id = ?, assigned_supplier = ?, assigned_at = ?, updated_at = ? WHERE id IN (`+updPlaceholders+`)`, updArgs...); err != nil {
			return err
		}

		for evStart := 0; evStart < len(matchedIDs); evStart += eventBatchSize {
			evEnd := evStart + eventBatchSize
			if evEnd > len(matchedIDs) {
				evEnd = len(matchedIDs)
			}
			evSlice := matchedIDs[evStart:evEnd]
			valTuples := strings.TrimSuffix(strings.Repeat("(?, ?, ?, ?, ?, ?, ?),", len(evSlice)), ",")
			evArgs := make([]any, 0, len(evSlice)*7)
			for _, id := range evSlice {
				evArgs = append(evArgs, id, actorName, action, prevByID[id], supplierName, note, now)
			}
			if _, err := tx.Exec(`INSERT INTO quark_hv_events (account_id, actor_name, action, from_org, to_org, note, created_at) VALUES `+valTuples, evArgs...); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) ListQuarkHighValueEvents(accountID int64) ([]model.QuarkHighValueEvent, error) {
	rows, err := s.db.Query(`SELECT id, account_id, actor_name, action, from_org, to_org, note, created_at FROM quark_hv_events WHERE account_id = ? ORDER BY id DESC LIMIT 50`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkHighValueEvent, 0)
	for rows.Next() {
		var ev model.QuarkHighValueEvent
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.ActorName, &ev.Action, &ev.FromOrg, &ev.ToOrg, &ev.Note, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *Store) DeleteQuarkHighValue(id int64) error {
	var assignedOrgID int64
	err := s.db.QueryRow(`SELECT assigned_org_id FROM quark_high_value WHERE id = ?`, id).Scan(&assignedOrgID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("高价值账号不存在")
		}
		return err
	}
	if assignedOrgID > 0 {
		return errors.New("该高价值账号已定向下发给合作机构，请先收回公海后再删除")
	}
	_, _ = s.db.Exec(`DELETE FROM quark_hv_events WHERE account_id = ?`, id)
	_, err = s.db.Exec(`DELETE FROM quark_high_value WHERE id = ?`, id)
	return err
}

func (s *Store) InsertQuarkBatch(b model.QuarkBatchItem) (int64, error) {
	if b.CreatedAt == 0 {
		b.CreatedAt = time.Now().UnixMilli()
	}
	if b.Exceptions == nil {
		b.Exceptions = []model.QuarkBatchException{}
	}
	eb, _ := json.Marshal(b.Exceptions)
	return s.db.InsertReturningID(`
		INSERT INTO quark_batches (org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.OrgID, b.Kind, b.Filename, b.SupplierName, b.OperatorName,
		b.Total, b.Matched, b.CreatedCount, b.Rejected, b.SheetIssues, string(eb), b.CreatedAt,
	)
}

func (s *Store) ListQuarkBatchesScoped(orgID int64, kind string) ([]model.QuarkBatchItem, error) {
	conds := []string{"1=1"}
	args := []any{}
	if orgID != 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, kind)
	}
	rows, err := s.db.Query(`
		SELECT id, org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at
		FROM quark_batches WHERE `+strings.Join(conds, " AND ")+` ORDER BY id DESC LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.QuarkBatchItem, 0)
	for rows.Next() {
		var b model.QuarkBatchItem
		var exStr string
		if err := rows.Scan(&b.ID, &b.OrgID, &b.Kind, &b.Filename, &b.SupplierName, &b.OperatorName, &b.Total, &b.Matched, &b.CreatedCount, &b.Rejected, &b.SheetIssues, &exStr, &b.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(exStr), &b.Exceptions)
		if b.Exceptions == nil {
			b.Exceptions = []model.QuarkBatchException{}
		}
		list = append(list, b)
	}
	return list, nil
}

func (s *Store) GetQuarkBatch(id int64) (*model.QuarkBatchItem, error) {
	var b model.QuarkBatchItem
	var exStr string
	err := s.db.QueryRow(`
		SELECT id, org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at
		FROM quark_batches WHERE id = ?`, id).Scan(
		&b.ID, &b.OrgID, &b.Kind, &b.Filename, &b.SupplierName, &b.OperatorName, &b.Total, &b.Matched, &b.CreatedCount, &b.Rejected, &b.SheetIssues, &exStr, &b.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(exStr), &b.Exceptions)
	return &b, nil
}

func (s *Store) UpdateQuarkBatch(b model.QuarkBatchItem) error {
	if b.Exceptions == nil {
		b.Exceptions = []model.QuarkBatchException{}
	}
	eb, _ := json.Marshal(b.Exceptions)
	_, err := s.db.Exec(`
		UPDATE quark_batches
		SET total = ?, matched = ?, created_count = ?, rejected = ?, sheet_issues = ?, exceptions_json = ?
		WHERE id = ?`,
		b.Total, b.Matched, b.CreatedCount, b.Rejected, b.SheetIssues, string(eb), b.ID,
	)
	return err
}

func (s *Store) GetQuarkAuthOrgID(id int64) (int64, error) {
	var orgID int64
	err := s.db.QueryRow(`SELECT org_id FROM quark_authorizations WHERE id = ?`, id).Scan(&orgID)
	return orgID, err
}
