package store

import (
	"database/sql"
	"encoding/json"
	"errors"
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
		&q.ScreenshotURL, &q.AuditStatus, &q.AuditNote, &q.Source, &q.CreatedAt, &q.UpdatedAt,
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
	screenshot_url, audit_status, audit_note, source, created_at, updated_at`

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
		conds = append(conds, "org_id = ?")
		args = append(args, f.OrgID)
	}
	if f.Platform != "" {
		conds = append(conds, "platform = ?")
		args = append(args, f.Platform)
	}
	if f.Nature != "" {
		conds = append(conds, "nature = ?")
		args = append(args, f.Nature)
	}
	if f.Tag == "year_2025" {
		conds = append(conds, "customer_level = '2'")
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
	var sum model.QuarkSummary
	cond := "1=1"
	args := []any{}
	if orgID != 0 {
		cond = "org_id = ? AND nature <> '' AND NOT (source = 'CUSTOMER' AND quark_id = '')"
		args = append(args, orgID)
	}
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
		       COALESCE(SUM(CASE WHEN platform = '抖音' AND auth_douyin = '授权成功' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN platform = '抖音' AND auth_douyin = '授权失败' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN platform = '小红书' AND auth_xiaohongshu = '授权成功' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN platform = '小红书' AND auth_xiaohongshu = '授权失败' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END), 0)
		FROM quark_authorizations
		WHERE `+cond, args...,
	).Scan(
		&sum.Total, &sum.PendingLink, &sum.LinkedCount,
		&sum.AuthSuccess, &sum.AuthPending, &sum.AuthFailed, &sum.AuthRevoked,
		&sum.Year2025Count, &sum.HighValueCount,
		&sum.DouyinSuccess, &sum.DouyinFailed, &sum.XhsSuccess, &sum.XhsFailed,
		&sum.PendingAuditCount,
	)
	if err != nil {
		return sum, err
	}
	if orgID == 0 {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_auth_library`).Scan(&sum.LibraryTotal)
	}
	return sum, nil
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
	plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(item.Homepage, false)
	if normErr != nil {
		return false, normErr
	}
	if item.Platform != "" && item.Platform != plat {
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
	if strings.TrimSpace(item.SupplierName) == "" {
		_ = s.db.QueryRow(`SELECT name FROM quark_orgs WHERE id = ?`, item.OrgID).Scan(&item.SupplierName)
	}
	if strings.TrimSpace(item.Nature) == "" {
		item.Nature = "普通账号"
	}
	if item.AuditStatus == "" {
		item.AuditStatus = "approved"
	}
	if item.Source == "" {
		item.Source = "SUPPLIER"
	}
	if strings.TrimSpace(item.SubmitAuthAt) == "" {
		item.SubmitAuthAt = time.Now().Format("2006-01-02 15:04:05")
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
	qErr := s.db.QueryRow(`
		SELECT id, org_id, account_level_manual, account_level
		FROM quark_authorizations
		WHERE platform = ? AND url_key = ? AND nature = ?
		LIMIT 1`, item.Platform, item.URLKey, item.Nature).Scan(&existingID, &existingOrgID, &manualLock, &curLevel)

	if qErr == sql.ErrNoRows {
		// 同样检查是否存在未认领的客户表单独建档记录（nature=''）并直接认领
		_ = s.db.QueryRow(`SELECT id, org_id, account_level_manual, account_level FROM quark_authorizations WHERE platform = ? AND url_key = ? AND nature = '' LIMIT 1`, item.Platform, item.URLKey).Scan(&existingID, &existingOrgID, &manualLock, &curLevel)
	}

	if existingID > 0 && existingOrgID > 1 && item.OrgID > 1 && existingOrgID != item.OrgID {
		return false, errors.New("该达人主页已由其他合作机构登记建档，不可跨机构覆盖")
	}

	if existingID == 0 {
		res, execErr := s.db.Exec(`
			INSERT INTO quark_authorizations (
				org_id, supplier_name, nature, reporter, quark_nickname, quark_id, domain, platform,
				external_nickname, external_id, homepage, url_key, supplier_level,
				submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
				customer_level, account_level, account_level_manual, screenshot_url,
				audit_status, audit_note, source, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.OrgID, item.SupplierName, item.Nature, item.Reporter, item.QuarkNickname, item.QuarkID,
			item.Domain, item.Platform, item.ExternalNickname, item.ExternalID, item.Homepage, item.URLKey,
			item.SupplierLevel, item.SubmitAuthAt, item.LinkedAt, item.AuthDouyin, item.AuthXiaohongshu,
			item.AuthDianping, item.AuthCtrip, item.CustomerLevel, item.AccountLevel,
			boolToInt(item.AccountLevelManual), item.ScreenshotURL, item.AuditStatus, item.AuditNote,
			item.Source, now, now,
		)
		if execErr != nil {
			return false, execErr
		}
		newID, _ := res.LastInsertId()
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
			screenshot_url = CASE WHEN ? <> '' THEN ? ELSE screenshot_url END,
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
		item.ScreenshotURL, item.ScreenshotURL,
		now, existingID,
	)
	s.recordQuarkAuthEvent(existingID, actorName, "档案更新", "自动认领或更新授权信息")
	return false, execErr
}

// SyncCustomerRowToQuark 同步官方客户授权表行：写入「夸克官方授权库」并无时间门槛覆盖匹配到的授权档案
func (s *Store) SyncCustomerRowToQuark(row model.QuarkAuthItem, batchID int64, filename, actorName string) (matched bool, err error) {
	plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(row.Homepage, false)
	if normErr != nil {
		return false, normErr
	}
	now := time.Now().UnixMilli()

	// 1. 无条件覆盖写入独立「夸克官方授权库」 quark_auth_library
	_, libErr := s.db.Exec(`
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
	)
	if libErr != nil {
		return false, libErr
	}

	// 2. 匹配所有相同 (platform, url_key) 的已提报授权档案并无门槛覆盖渠道授权结果
	rows, err := s.db.Query(`SELECT id, account_level_manual, account_level FROM quark_authorizations WHERE platform = ? AND url_key = ?`, plat, canonical)
	if err != nil {
		return false, err
	}
	type hit struct {
		id     int64
		manual int
		level  string
	}
	hits := []hit{}
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.id, &h.manual, &h.level); err == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()

	if len(hits) == 0 {
		// 未挂接供应商时保留在 quark_auth_library，同时建一条待认领记录供后续认领
		nextLevel := row.AccountLevel
		if row.CustomerLevel == "2" && nextLevel == "" {
			nextLevel = "25年账号"
		}
		_, execErr := s.db.Exec(`
			INSERT INTO quark_authorizations (
				org_id, supplier_name, nature, reporter, quark_nickname, quark_id, domain, platform,
				external_nickname, external_id, homepage, url_key, supplier_level,
				submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
				customer_level, account_level, account_level_manual, screenshot_url,
				audit_status, audit_note, source, created_at, updated_at
			) VALUES (0, '官方未认领', '', '', ?, '', ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, 0, '', 'approved', '', 'CUSTOMER', ?, ?)`,
			row.QuarkNickname, row.Domain, plat, row.ExternalNickname, extID, canonical, canonical,
			row.SubmitAuthAt, row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip,
			row.CustomerLevel, nextLevel, now, now,
		)
		return false, execErr
	}

	for _, h := range hits {
		nextLevel := h.level
		if h.manual == 0 {
			if row.CustomerLevel == "2" {
				nextLevel = "25年账号"
			} else if row.AccountLevel != "" {
				nextLevel = row.AccountLevel
			}
		}
		_, _ = s.db.Exec(`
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
		)
		s.recordQuarkAuthEvent(h.id, actorName, "官方表覆盖同步", "来源文件："+filename)
	}
	return true, nil
}

func (s *Store) ListQuarkLibraryFiltered(platform, linked, channelResult, keyword string) ([]model.QuarkAuthLibraryItem, error) {
	list, _, err := s.ListQuarkLibraryPaged(platform, linked, channelResult, keyword, 1, 30000)
	return list, err
}

func (s *Store) ListQuarkLibraryPaged(platform, linked, channelResult, keyword string, page, limit int) ([]model.QuarkAuthLibraryItem, int, error) {
	conds := []string{"1=1"}
	args := []any{}
	if platform != "" {
		conds = append(conds, "platform = ?")
		args = append(args, platform)
	}
	switch linked {
	case "pending":
		conds = append(conds, "linked_at = ''")
	case "linked":
		conds = append(conds, "linked_at <> ''")
	}
	if channelResult != "" {
		if channelResult == "授权中" {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) IN ('', '授权中')")
		} else {
			conds = append(conds, "(CASE WHEN platform='抖音' THEN auth_douyin WHEN platform='小红书' THEN auth_xiaohongshu ELSE '' END) = ?")
			args = append(args, channelResult)
		}
	}
	if q := strings.TrimSpace(keyword); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(account_name LIKE ? OR author_name LIKE ? OR external_id LIKE ? OR homepage LIKE ? OR domain LIKE ? OR filename LIKE ?)")
		args = append(args, like, like, like, like, like, like)
	}
	where := strings.Join(conds, " AND ")
	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_auth_library WHERE `+where, args...).Scan(&total)

	if limit <= 0 || limit > 30000 {
		limit = 50
	}
	offset := 0
	if page > 1 {
		offset = (page - 1) * limit
	}
	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(`
		SELECT id, platform, url_key, homepage, external_id, account_name, author_name, domain,
		       customer_level, submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
		       batch_id, filename, updated_at
		FROM quark_auth_library
		WHERE id IN (SELECT id FROM quark_auth_library WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?)
		ORDER BY id DESC`, qArgs...)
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
	_, err := s.db.Exec(`
		UPDATE quark_authorizations SET
			supplier_name = ?, nature = ?, reporter = ?, quark_nickname = ?, quark_id = ?,
			domain = ?, external_nickname = ?, external_id = ?, account_level = ?,
			account_level_manual = ?, audit_status = ?, audit_note = ?, updated_at = ?
		WHERE id = ?`,
		item.SupplierName, item.Nature, item.Reporter, item.QuarkNickname, item.QuarkID,
		item.Domain, item.ExternalNickname, item.ExternalID, item.AccountLevel,
		boolToInt(item.AccountLevelManual), item.AuditStatus, item.AuditNote, time.Now().UnixMilli(), id,
	)
	if err == nil {
		s.recordQuarkAuthEvent(id, actorName, "人工编辑校准", "账号等级："+item.AccountLevel)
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
	rows, err := s.db.Query(`SELECT platform, url_key FROM quark_high_value`)
	if err != nil {
		return 0, 0, 0, err
	}
	type pair struct{ p, u string }
	var keys []pair
	for rows.Next() {
		var k pair
		if err := rows.Scan(&k.p, &k.u); err == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	poolTotal = len(keys)
	now := time.Now().UnixMilli()
	for _, k := range keys {
		var id int64
		var nature string
		e := s.db.QueryRow(`SELECT id, nature FROM quark_authorizations WHERE platform = ? AND url_key = ? LIMIT 1`, k.p, k.u).Scan(&id, &nature)
		if e == nil {
			if nature == "高价值账号" {
				alreadyMarked++
			} else {
				_, _ = s.db.Exec(`UPDATE quark_authorizations SET nature = '高价值账号', updated_at = ? WHERE id = ?`, now, id)
				newlyMarked++
			}
		}
	}
	return poolTotal, newlyMarked, alreadyMarked, nil
}

// CalibrateQuarkAccountLevels 按客户评级校准表自动回填未人工锁定的夸克授权账号等级
func (s *Store) CalibrateQuarkAccountLevels() (updated int, err error) {
	res, err := s.db.Exec(`
		UPDATE quark_authorizations
		SET account_level = (
			SELECT c.level FROM quark_rating_calibration c WHERE c.url_key = quark_authorizations.url_key
		),
		updated_at = ?
		WHERE account_level_manual = 0
		  AND EXISTS (SELECT 1 FROM quark_rating_calibration c WHERE c.url_key = quark_authorizations.url_key AND c.level <> '')`,
		time.Now().UnixMilli(),
	)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ==================== 高价值账号池 ====================

func (s *Store) ListQuarkHighValueScoped(orgID int64) ([]model.QuarkHighValueItem, error) {
	sqlText := `SELECT id, platform, nickname, homepage, url_key, external_id, assigned_org_id, assigned_supplier, assigned_at, note, updated_at FROM quark_high_value`
	args := []any{}
	if orgID != 0 {
		sqlText += ` WHERE assigned_org_id = ?`
		args = append(args, orgID)
	}
	sqlText += ` ORDER BY id DESC`
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.QuarkHighValueItem, 0)
	for rows.Next() {
		var hv model.QuarkHighValueItem
		if err := rows.Scan(&hv.ID, &hv.Platform, &hv.Nickname, &hv.Homepage, &hv.URLKey, &hv.ExternalID, &hv.AssignedOrgID, &hv.AssignedSupplier, &hv.AssignedAt, &hv.Note, &hv.UpdatedAt); err != nil {
			return nil, err
		}
		list = append(list, hv)
	}
	return list, nil
}

func (s *Store) UpsertQuarkHighValue(item model.QuarkHighValueItem) (created bool, err error) {
	plat, canonical, extID, normErr := quarknorm.NormalizeHomepage(item.Homepage, true)
	if normErr != nil {
		return false, normErr
	}
	if quarknorm.ContainsEmoji(item.Nickname) {
		return false, errors.New("昵称禁止包含表情符号")
	}
	now := time.Now().UnixMilli()
	var existingID int64
	_ = s.db.QueryRow(`SELECT id FROM quark_high_value WHERE platform = ? AND url_key = ?`, plat, canonical).Scan(&existingID)
	if existingID == 0 {
		_, err = s.db.Exec(`
			INSERT INTO quark_high_value (platform, nickname, homepage, url_key, external_id, assigned_org_id, assigned_supplier, assigned_at, note, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			plat, item.Nickname, canonical, canonical, extID, item.AssignedOrgID, item.AssignedSupplier, item.AssignedAt, item.Note, now,
		)
		return err == nil, err
	}
	_, err = s.db.Exec(`
		UPDATE quark_high_value SET
			nickname = CASE WHEN ? <> '' THEN ? ELSE nickname END,
			assigned_org_id = CASE WHEN ? > 0 THEN ? ELSE assigned_org_id END,
			assigned_supplier = CASE WHEN ? <> '' THEN ? ELSE assigned_supplier END,
			note = CASE WHEN ? <> '' THEN ? ELSE note END,
			updated_at = ?
		WHERE id = ?`,
		item.Nickname, item.Nickname,
		item.AssignedOrgID, item.AssignedOrgID,
		item.AssignedSupplier, item.AssignedSupplier,
		item.Note, item.Note,
		now, existingID,
	)
	return false, err
}

func (s *Store) AssignQuarkHighValueToOrg(ids []int64, orgID int64, supplierName, note, actorName string) error {
	now := time.Now().UnixMilli()
	if orgID > 0 && supplierName == "" {
		_ = s.db.QueryRow(`SELECT name FROM quark_orgs WHERE id = ?`, orgID).Scan(&supplierName)
	}
	for _, id := range ids {
		var prevSupplier string
		_ = s.db.QueryRow(`SELECT assigned_supplier FROM quark_high_value WHERE id = ?`, id).Scan(&prevSupplier)
		assignedAt := now
		action := "定向下发"
		if orgID == 0 && supplierName == "" {
			assignedAt = 0
			action = "收回公海"
		}
		if _, err := s.db.Exec(`UPDATE quark_high_value SET assigned_org_id = ?, assigned_supplier = ?, assigned_at = ?, updated_at = ? WHERE id = ?`, orgID, supplierName, assignedAt, now, id); err != nil {
			return err
		}
		_, _ = s.db.Exec(`INSERT INTO quark_hv_events (account_id, actor_name, action, from_org, to_org, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, actorName, action, prevSupplier, supplierName, note, now,
		)
	}
	return nil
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
	_, _ = s.db.Exec(`DELETE FROM quark_hv_events WHERE account_id = ?`, id)
	_, err := s.db.Exec(`DELETE FROM quark_high_value WHERE id = ?`, id)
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
	res, err := s.db.Exec(`
		INSERT INTO quark_batches (org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.OrgID, b.Kind, b.Filename, b.SupplierName, b.OperatorName,
		b.Total, b.Matched, b.CreatedCount, b.Rejected, b.SheetIssues, string(eb), b.CreatedAt,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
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
