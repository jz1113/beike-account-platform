package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
)

// ==================== 通用子业务治理（供应商、作业日志、准入规则、业务看板） ====================

func IsNonQuarkGovernanceBiz(bizLine string) bool {
	return bizLine == "meituan_novel" || bizLine == "jd_graphic" || bizLine == "jd_video"
}

func orgHasProjectSQL(alias string) string {
	return fmt.Sprintf(`(',' || COALESCE(NULLIF(%s.project_scopes, ''), CASE WHEN %s.biz_line IN ('', 'quark_supplier') THEN 'quark_account' ELSE %s.biz_line END) || ',') LIKE ?`, alias, alias, alias)
}

func userHasProjectSQL(alias string) string {
	return fmt.Sprintf(`(',' || COALESCE(NULLIF(%s.project_scopes, ''), CASE WHEN %s.biz_line IN ('', 'quark_supplier') THEN 'quark_account' ELSE %s.biz_line END) || ',') LIKE ?`, alias, alias, alias)
}

// ListBizSuppliers 查询指定业务线下的外部合作供应商机构（外部供应商视角仅见自身机构）
func (s *Store) ListBizSuppliers(bizLine string, scopedOrgID int64) ([]model.QuarkOrg, error) {
	if bizLine == "" {
		bizLine = "quark_account"
	}
	conds := []string{orgHasProjectSQL("o"), "o.kind = 'SUPPLIER'"}
	args := []any{"%," + bizLine + ",%"}
	if scopedOrgID > 0 {
		conds = append(conds, "o.id = ?")
		args = append(args, scopedOrgID)
	}

	countExpr := `(SELECT COUNT(*) FROM quark_accounts a WHERE a.org_id = o.id)`
	if bizLine == "meituan_novel" {
		countExpr = `(SELECT COUNT(*) FROM books b WHERE b.org_id = o.id)`
	} else if bizLine == "jd_graphic" {
		countExpr = `(SELECT COUNT(*) FROM jd_contents j WHERE j.biz_type = 'graphic' AND j.org_id = o.id)`
	} else if bizLine == "jd_video" {
		countExpr = `(SELECT COUNT(*) FROM jd_contents j WHERE j.biz_type = 'video' AND j.org_id = o.id)`
	}

	sqlText := fmt.Sprintf(`
		SELECT o.id, o.name, o.kind, o.biz_line, COALESCE(o.project_scopes, ''), o.active, o.created_at, o.ai_budget_micros, %s,
		       (SELECT COUNT(*) FROM quark_groups g WHERE g.org_id = o.id),
		       (SELECT COUNT(*) FROM users u WHERE u.org_id = o.id),
		       %s
		FROM quark_orgs o
		WHERE %s
		ORDER BY o.id DESC`, allocatedOrgQuotaSQL, countExpr, strings.Join(conds, " AND "))

	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.QuarkOrg, 0)
	for rows.Next() {
		var o model.QuarkOrg
		var active int
		var allocated int64
		if err := rows.Scan(&o.ID, &o.Name, &o.Kind, &o.BizLine, &o.ProjectScopes, &active, &o.CreatedAt, &o.AiBudgetMicros, &allocated, &o.GroupCount, &o.UserCount, &o.AccountCount); err != nil {
			return nil, err
		}
		o.Active = active == 1
		o.HydrateOrgScopes()
		hydrateOrgBudget(&o, allocated)
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) GetOrgByID(orgID int64) (*model.QuarkOrg, error) {
	var o model.QuarkOrg
	var active int
	var allocated int64
	err := s.db.QueryRow(`SELECT o.id, o.name, o.kind, o.biz_line, COALESCE(o.project_scopes, ''), o.active, o.created_at, o.ai_budget_micros,
        `+allocatedOrgQuotaSQL+` FROM quark_orgs o WHERE o.id = ?`, orgID).Scan(
		&o.ID, &o.Name, &o.Kind, &o.BizLine, &o.ProjectScopes, &active, &o.CreatedAt, &o.AiBudgetMicros, &allocated,
	)
	if err != nil {
		return nil, err
	}
	o.Active = active == 1
	o.HydrateOrgScopes()
	hydrateOrgBudget(&o, allocated)
	return &o, nil
}

// SaveGovernanceOrg 统一保存合作供应商机构（支持一机构签约多业务子项目，同名机构不可重复创建）
func (s *Store) SaveGovernanceOrg(o model.QuarkOrg) (int64, error) {
	name := strings.TrimSpace(o.Name)
	if name == "" {
		return 0, errors.New("供应商机构名称不能为空")
	}
	if o.Kind != "BEIKE" && o.Kind != "SUPPLIER" {
		o.Kind = "SUPPLIER"
	}
	if len(o.AllowedProjects) > 0 && strings.TrimSpace(o.ProjectScopes) == "" {
		o.ProjectScopes = strings.Join(o.AllowedProjects, ",")
	}
	o.HydrateOrgScopes()
	now := time.Now().UnixMilli()

	var dupID int64
	_ = s.db.QueryRow(`SELECT id FROM quark_orgs WHERE LOWER(TRIM(name)) = LOWER(?) AND id <> ? LIMIT 1`, name, o.ID).Scan(&dupID)
	if dupID > 0 {
		return 0, errors.New("已存在同名合作机构，如需合作多个业务请直接编辑该机构勾选更多业务子项目")
	}

	if o.ID > 0 {
		existing, err := s.GetOrgByID(o.ID)
		if err != nil || existing == nil {
			return 0, errors.New("目标合作机构不存在")
		}
		_, err = s.db.Exec(
			`UPDATE quark_orgs SET name = ?, biz_line = ?, project_scopes = ?, active = ? WHERE id = ?`,
			name, o.BizLine, o.ProjectScopes, boolToInt(o.Active), o.ID,
		)
		return o.ID, err
	}

	id, err := s.db.InsertReturningID(
		`INSERT INTO quark_orgs (name, kind, biz_line, project_scopes, active, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		name, o.Kind, o.BizLine, o.ProjectScopes, boolToInt(o.Active), now,
	)
	if err != nil {
		if IsUniqueViolation(err) {
			return 0, errors.New("已存在同名合作机构，请勿重复创建")
		}
		return 0, err
	}
	return id, nil
}

func (s *Store) SaveBizSupplier(o model.QuarkOrg) (int64, error) {
	name := strings.TrimSpace(o.Name)
	if name == "" {
		return 0, errors.New("供应商机构名称不能为空")
	}
	if o.BizLine == "" {
		o.BizLine = "quark_account"
	}
	if o.ID > 0 {
		existing, err := s.GetOrgByID(o.ID)
		if err != nil || existing == nil || !existing.HasProject(o.BizLine) {
			return 0, errors.New("目标合作供应商不存在或未签约当前业务板块")
		}
		_, err = s.db.Exec(`UPDATE quark_orgs SET name = ?, active = ? WHERE id = ?`, name, boolToInt(o.Active), o.ID)
		if IsUniqueViolation(err) {
			return 0, errors.New("已存在同名合作供应商机构，请勿重复创建")
		}
		return o.ID, err
	}
	o.Kind = "SUPPLIER"
	o.ProjectScopes = o.BizLine
	return s.SaveGovernanceOrg(o)
}

// DeleteGovernanceOrg 统一安全删除无历史业务与无成员的合作供应商机构
func (s *Store) DeleteGovernanceOrg(id int64) error {
	if id <= 1 {
		return errors.New("系统保留自营机构不可删除")
	}
	existing, err := s.GetOrgByID(id)
	if err != nil || existing == nil {
		return errors.New("待删除的供应商机构不存在")
	}
	var userCnt int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE org_id = ?`, id).Scan(&userCnt)
	if userCnt > 0 {
		return errors.New("该机构下仍有成员账号，请先移除成员或改为停用")
	}
	var qkCnt, mtCnt, jdCnt, qkAuthCnt, qkHvCnt int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_accounts WHERE org_id = ?`, id).Scan(&qkCnt)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM books WHERE org_id = ?`, id).Scan(&mtCnt)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM jd_contents WHERE org_id = ?`, id).Scan(&jdCnt)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_authorizations WHERE org_id = ?`, id).Scan(&qkAuthCnt)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM quark_high_value WHERE assigned_org_id = ?`, id).Scan(&qkHvCnt)
	if qkCnt+mtCnt+jdCnt+qkAuthCnt+qkHvCnt > 0 {
		return errors.New("该机构已有历史供稿/提报/授权或高价值派单数据，请停用而非删除")
	}
	_, _ = s.db.Exec(`DELETE FROM quark_groups WHERE org_id = ?`, id)
	_, err = s.db.Exec(`DELETE FROM quark_orgs WHERE id = ?`, id)
	return err
}

func (s *Store) DeleteBizSupplier(id int64, bizLine string) error {
	if id <= 1 {
		return errors.New("系统保留自营机构不可删除")
	}
	existing, err := s.GetOrgByID(id)
	if err != nil || existing == nil || !existing.HasProject(bizLine) {
		return errors.New("待删除的供应商机构不存在")
	}
	return s.DeleteGovernanceOrg(id)
}

func (s *Store) ListBizGroups(bizLine string, orgID int64) ([]model.QuarkGroup, error) {
	conds := []string{orgHasProjectSQL("o")}
	args := []any{"%," + bizLine + ",%"}
	if orgID > 0 {
		conds = append(conds, "g.org_id = ?")
		args = append(args, orgID)
	}
	rows, err := s.db.Query(`
		SELECT g.id, g.org_id, COALESCE(o.name, ''), g.name, g.created_at
		FROM quark_groups g
		JOIN quark_orgs o ON o.id = g.org_id
		WHERE `+strings.Join(conds, " AND ")+`
		ORDER BY g.org_id ASC, g.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuarkGroup, 0)
	for rows.Next() {
		var g model.QuarkGroup
		if err := rows.Scan(&g.ID, &g.OrgID, &g.OrgName, &g.Name, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) ListBizSupplierUsers(bizLine string, orgID int64) ([]model.User, error) {
	conds := []string{"u.org_id > 1", "u.role <> 'admin'", "(" + userHasProjectSQL("u") + " OR " + orgHasProjectSQL("o") + ")"}
	args := []any{"%," + bizLine + ",%", "%," + bizLine + ",%"}
	if orgID > 0 {
		conds = append(conds, "u.org_id = ?")
		args = append(args, orgID)
	}
	rows, err := s.db.Query(userSelectFrom+` WHERE `+strings.Join(conds, " AND ")+` ORDER BY u.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// ==================== 作业与审核日志 ====================

func (s *Store) RecordBizLog(bizLine string, orgID int64, orgName string, actorID int64, actorName, actionType, targetTitle, detail string) {
	if orgID > 0 && orgName == "" {
		_ = s.db.QueryRow(`SELECT name FROM quark_orgs WHERE id = ?`, orgID).Scan(&orgName)
	}
	if err := writeBizLog(s.db, bizLine, orgID, orgName, actorID, actorName, actionType, targetTitle, detail); err != nil {
		log.Printf("写入业务审计日志失败：业务=%s，机构=%d，操作人=%d，动作=%s，错误=%v", bizLine, orgID, actorID, actionType, err)
	}
}

func writeBizLog(db interface {
	Exec(string, ...any) (sql.Result, error)
}, bizLine string, orgID int64, orgName string, actorID int64, actorName, actionType, targetTitle, detail string) error {
	_, err := db.Exec(`
  INSERT INTO biz_operation_logs (biz_line, org_id, org_name, actor_id, actor_name, action_type, target_title, detail, created_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		bizLine, orgID, orgName, actorID, actorName, actionType, targetTitle, detail, time.Now().UnixMilli(),
	)
	return err
}

func (s *Store) ListBizLogs(bizLine string, orgID int64, actionType, keyword string, page, pageSize int) ([]model.BizOperationLog, int, error) {
	conds := []string{"biz_line = ?"}
	args := []any{bizLine}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if actionType != "" {
		conds = append(conds, "action_type = ?")
		args = append(args, actionType)
	}
	if q := strings.TrimSpace(keyword); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(actor_name LIKE ? OR target_title LIKE ? OR detail LIKE ? OR org_name LIKE ?)")
		args = append(args, like, like, like, like)
	}
	where := strings.Join(conds, " AND ")

	var total int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM biz_operation_logs WHERE `+where, args...).Scan(&total)

	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	qArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(`
		SELECT id, biz_line, org_id, org_name, actor_id, actor_name, action_type, target_title, detail, created_at
		FROM biz_operation_logs
		WHERE `+where+`
		ORDER BY id DESC
		LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.BizOperationLog, 0)
	for rows.Next() {
		var it model.BizOperationLog
		if err := rows.Scan(&it.ID, &it.BizLine, &it.OrgID, &it.OrgName, &it.ActorID, &it.ActorName, &it.ActionType, &it.TargetTitle, &it.Detail, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, nil
}

// ==================== 业务规则配置与真实校验 ====================

func (s *Store) GetBizRuleConfig(bizLine string) (model.BizRuleConfig, error) {
	cfg := model.BizRuleConfig{
		BizLine:             bizLine,
		EnableDatabankDedup: true,
	}
	var rawJSON, updatedBy string
	var updatedAt int64
	err := s.db.QueryRow(`SELECT config_json, updated_by, updated_at FROM biz_rule_configs WHERE biz_line = ?`, bizLine).Scan(&rawJSON, &updatedBy, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal([]byte(rawJSON), &cfg); err != nil {
		return cfg, err
	}
	cfg.BizLine = bizLine
	cfg.UpdatedBy = updatedBy
	cfg.UpdatedAt = updatedAt
	return cfg, nil
}

func (s *Store) SaveBizRuleConfig(cfg model.BizRuleConfig) error {
	if !IsNonQuarkGovernanceBiz(cfg.BizLine) {
		return errors.New("不支持的业务规则类型")
	}
	if cfg.MinChapterWords < 0 || cfg.MinPublishChapters < 0 || cfg.MinImageCount < 0 || cfg.MaxImageCount < 0 ||
		cfg.MinTitleWords < 0 || cfg.MaxTitleWords < 0 || cfg.MinBodyWords < 0 || cfg.MaxBodyWords < 0 ||
		cfg.MaxPostsPerSku < 0 || cfg.MinDurationSec < 0 || cfg.MaxDurationSec < 0 {
		return errors.New("规则数值门槛不能为负数")
	}
	if cfg.MaxImageCount > 0 && cfg.MinImageCount > cfg.MaxImageCount {
		return errors.New("最少实拍图张数不能大于最多实拍图张数")
	}
	if cfg.MaxTitleWords > 0 && cfg.MinTitleWords > cfg.MaxTitleWords {
		return errors.New("标题最少字数不能大于标题最多字数")
	}
	if cfg.MaxBodyWords > 0 && cfg.MinBodyWords > cfg.MaxBodyWords {
		return errors.New("正文最低字数不能大于正文最高字数")
	}
	if cfg.MaxDurationSec > 0 && cfg.MinDurationSec > cfg.MaxDurationSec {
		return errors.New("最短视频时长不能大于最长视频时长")
	}
	now := time.Now().UnixMilli()
	cfg.UpdatedAt = now
	rawBytes, _ := json.Marshal(cfg)
	_, err := s.db.Exec(`
		INSERT INTO biz_rule_configs (biz_line, config_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(biz_line) DO UPDATE SET
			config_json = excluded.config_json,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		cfg.BizLine, string(rawBytes), cfg.UpdatedBy, now,
	)
	return err
}

// CheckForbiddenWords 检查文本是否命中配置中的违禁词列表（支持中文/英文逗号与换行分隔）
func CheckForbiddenWords(forbiddenRaw string, texts ...string) string {
	return CheckForbiddenWordsWithCrossScan(forbiddenRaw, false, texts...)
}

// CheckForbiddenWordsWithCrossScan 检查违禁词，并在开启 crossScan 时额外执行去标点/空白跨词连读滑窗扫描
func CheckForbiddenWordsWithCrossScan(forbiddenRaw string, crossScan bool, texts ...string) string {
	raw := strings.NewReplacer("，", ",", "\n", ",", "\r", ",", "；", ",", ";", ",").Replace(forbiddenRaw)
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	joined := strings.ToLower(strings.Join(texts, "\n"))
	var compactJoined string
	if crossScan {
		compactParts := make([]string, 0, len(texts))
		for _, t := range texts {
			var b strings.Builder
			for _, r := range strings.ToLower(t) {
				if unicode.Is(unicode.Han, r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
					b.WriteRune(r)
				}
			}
			compactParts = append(compactParts, b.String())
		}
		// 各文本段之间保留换行符分隔，防止标题尾与正文首拼接产生假跨词命中
		compactJoined = strings.Join(compactParts, "\n")
	}
	for _, token := range strings.Split(raw, ",") {
		word := strings.TrimSpace(token)
		if word == "" {
			continue
		}
		lowerWord := strings.ToLower(word)
		if strings.Contains(joined, lowerWord) {
			return word
		}
		if crossScan && utf8.RuneCountInString(lowerWord) >= 2 && strings.Contains(compactJoined, lowerWord) {
			return word
		}
	}
	return ""
}

// HasChineseSpaceBreak 检测标题中是否使用空格隔断中文分句（SOP 规定空格不算断句）
func HasChineseSpaceBreak(title string) bool {
	runes := []rune(strings.TrimSpace(title))
	for i := 0; i < len(runes); i++ {
		if !unicode.Is(unicode.Han, runes[i]) {
			continue
		}
		j := i + 1
		hasSpace := false
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			hasSpace = true
			j++
		}
		if hasSpace && j < len(runes) && unicode.Is(unicode.Han, runes[j]) {
			return true
		}
	}
	return false
}

// CountJdCopyWords 计算京东种草标题/正文有效字数：
// 空白符不计；汉字与全角字符计 1 字；ASCII 可见字符（英文/数字/半角符号）每 2 个折算 1 字（向上取整）。
func CountJdCopyWords(text string) int {
	fullCount := 0
	asciiCount := 0
	for _, r := range strings.TrimSpace(text) {
		if unicode.IsSpace(r) {
			continue
		}
		if r >= 0x21 && r <= 0x7E {
			asciiCount++
		} else {
			fullCount++
		}
	}
	return fullCount + (asciiCount+1)/2
}

// HasChinesePunctuation 检测正文是否包含至少一个标准中文或英文标点符号
func HasChinesePunctuation(body string) bool {
	for _, r := range body {
		switch r {
		case '，', '。', '！', '？', '、', '；', '：', ',', '.', '!', '?', ';', ':':
			return true
		}
	}
	return false
}

// CountJdActivePostsBySku 统计同一机构下某个京东 SKU 当前有效篇数（排除已驳回及当前编辑记录）
func (s *Store) CountJdActivePostsBySku(bizType string, orgID int64, skuID string, excludeID int64) (int, error) {
	sku := strings.TrimSpace(skuID)
	if sku == "" {
		return 0, nil
	}
	var cnt int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM jd_contents
		 WHERE biz_type = ? AND org_id = ? AND LOWER(TRIM(sku_id)) = LOWER(?)
		   AND id <> ? AND audit_status <> 'rejected'`,
		strings.TrimSpace(bizType), orgID, sku, excludeID,
	).Scan(&cnt)
	return cnt, err
}

// ==================== 业务看板实时聚合 ====================

func (s *Store) GetBizDashboardAnalytics(bizLine string, scopedOrgID int64) (model.BizDashboardAnalytics, error) {
	out := model.BizDashboardAnalytics{
		BizLine:           bizLine,
		SkuDailyStats:     make([]model.JdSkuDailyStat, 0),
		SkuAbandonedItems: make([]model.JdSkuAbandonedItem, 0),
		Buckets:           make([]model.BizBucketStat, 0),
		Suppliers:         make([]model.BizSupplierStat, 0),
		Creators:          make([]model.BizCreatorStat, 0),
	}

	suppliers, _ := s.ListBizSuppliers(bizLine, scopedOrgID)
	out.SupplierCount = len(suppliers)

	if bizLine == "meituan_novel" {
		cond := "1=1"
		args := []any{}
		if scopedOrgID > 0 {
			cond = "org_id = ?"
			args = append(args, scopedOrgID)
		}
		_ = s.db.QueryRow(`
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN audit_status = 'rejected' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN published_to_meituan = 1 THEN 1 ELSE 0 END), 0),
			       COALESCE((SELECT COUNT(*) FROM chapters c JOIN books b2 ON b2.book_id = c.book_id WHERE `+cond+`), 0)
			FROM books WHERE `+cond, append(args, args...)...).Scan(
			&out.Total, &out.Pending, &out.Approved, &out.Rejected, &out.Online, &out.ExtraCount,
		)
		if out.Total > 0 {
			out.PassRate = float64(int(float64(out.Approved)*1000/float64(out.Total))) / 10
		}

		// 频道分布
		bRows, _ := s.db.Query(`SELECT COALESCE(NULLIF(cate1_name,''), '未分类'), COUNT(*) FROM books WHERE `+cond+` GROUP BY cate1_name ORDER BY COUNT(*) DESC`, args...)
		if bRows != nil {
			defer bRows.Close()
			for bRows.Next() {
				var bk model.BizBucketStat
				if err := bRows.Scan(&bk.Name, &bk.Count); err == nil {
					out.Buckets = append(out.Buckets, bk)
				}
			}
		}

		// 供应商贡献统计（仅内部视角或单机构视角）
		sRows, _ := s.db.Query(`
			SELECT b.org_id,
			       CASE WHEN b.org_id > 0 THEN COALESCE(NULLIF(MAX(b.org_name),''), COALESCE(MAX(o.name), '合作机构')) ELSE '贝壳自营团队' END,
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN b.audit_status = 'pending' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN b.audit_status = 'approved' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN b.audit_status = 'rejected' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN b.published_to_meituan = 1 THEN 1 ELSE 0 END), 0)
			FROM books b
			LEFT JOIN quark_orgs o ON o.id = b.org_id
			WHERE `+strings.ReplaceAll(cond, "org_id", "b.org_id")+`
			GROUP BY b.org_id
			ORDER BY COUNT(*) DESC`, args...)
		if sRows != nil {
			defer sRows.Close()
			for sRows.Next() {
				var sp model.BizSupplierStat
				if err := sRows.Scan(&sp.OrgID, &sp.OrgName, &sp.Total, &sp.Pending, &sp.Approved, &sp.Rejected, &sp.Online); err == nil {
					out.Suppliers = append(out.Suppliers, sp)
				}
			}
		}

		// 供稿运营 / 作者产出排行
		cRows, _ := s.db.Query(`
			SELECT COALESCE(NULLIF(uploader_name,''), COALESCE(NULLIF(author_name,''), '运营成员')),
			       CASE WHEN org_id > 0 THEN COALESCE(NULLIF(MAX(org_name),''), '合作机构') ELSE '贝壳自营团队' END,
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN published_to_meituan = 1 THEN 1 ELSE 0 END), 0)
			FROM books WHERE `+cond+`
			GROUP BY COALESCE(NULLIF(uploader_name,''), COALESCE(NULLIF(author_name,''), '运营成员')), org_id
			ORDER BY COUNT(*) DESC LIMIT 20`, args...)
		if cRows != nil {
			defer cRows.Close()
			for cRows.Next() {
				var cs model.BizCreatorStat
				if err := cRows.Scan(&cs.CreatorName, &cs.OrgName, &cs.Total, &cs.Approved, &cs.Online); err == nil {
					out.Creators = append(out.Creators, cs)
				}
			}
		}
		return out, nil
	}

	// 京东图文 / 京东视频
	jdType := "graphic"
	if bizLine == "jd_video" {
		jdType = "video"
	}
	cond := "biz_type = ?"
	args := []any{jdType}
	if scopedOrgID > 0 {
		cond += " AND org_id = ?"
		args = append(args, scopedOrgID)
	}
	_ = s.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN audit_status = 'rejected' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN published_online = 1 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN media_count > 0 THEN 1 ELSE 0 END), 0)
		FROM jd_contents WHERE `+cond, args...).Scan(
		&out.Total, &out.Pending, &out.Approved, &out.Rejected, &out.Online, &out.ExtraCount,
	)
	if out.Total > 0 {
		out.PassRate = float64(int(float64(out.Approved)*1000/float64(out.Total))) / 10
	}

	bRows, _ := s.db.Query(`SELECT COALESCE(NULLIF(channel,''), '未分配阵地'), COUNT(*) FROM jd_contents WHERE `+cond+` GROUP BY COALESCE(NULLIF(channel,''), '未分配阵地') ORDER BY COUNT(*) DESC`, args...)
	if bRows != nil {
		defer bRows.Close()
		for bRows.Next() {
			var bk model.BizBucketStat
			if err := bRows.Scan(&bk.Name, &bk.Count); err == nil {
				out.Buckets = append(out.Buckets, bk)
			}
		}
	}

	sRows, _ := s.db.Query(`
		SELECT j.org_id,
		       CASE WHEN j.org_id > 0 THEN COALESCE(NULLIF(MAX(j.org_name),''), COALESCE(MAX(o.name), '合作机构')) ELSE '贝壳自营团队' END,
		       COUNT(*),
		       COALESCE(SUM(CASE WHEN j.audit_status = 'pending' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN j.audit_status = 'approved' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN j.audit_status = 'rejected' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN j.published_online = 1 THEN 1 ELSE 0 END), 0)
		FROM jd_contents j
		LEFT JOIN quark_orgs o ON o.id = j.org_id
		WHERE j.biz_type = ?`+func() string {
		if scopedOrgID > 0 {
			return " AND j.org_id = ?"
		}
		return ""
	}()+`
		GROUP BY j.org_id
		ORDER BY COUNT(*) DESC`, args...)
	if sRows != nil {
		defer sRows.Close()
		for sRows.Next() {
			var sp model.BizSupplierStat
			if err := sRows.Scan(&sp.OrgID, &sp.OrgName, &sp.Total, &sp.Pending, &sp.Approved, &sp.Rejected, &sp.Online); err == nil {
				out.Suppliers = append(out.Suppliers, sp)
			}
		}
	}

	cRows, _ := s.db.Query(`
		SELECT COALESCE(NULLIF(uploader_name,''), '运营成员'),
		       CASE WHEN org_id > 0 THEN COALESCE(NULLIF(MAX(org_name),''), '合作机构') ELSE '贝壳自营团队' END,
		       COUNT(*),
		       COALESCE(SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN published_online = 1 THEN 1 ELSE 0 END), 0)
		FROM jd_contents WHERE `+cond+`
		GROUP BY COALESCE(NULLIF(uploader_name,''), '运营成员'), org_id
		ORDER BY COUNT(*) DESC LIMIT 20`, args...)
	if cRows != nil {
		defer cRows.Close()
		for cRows.Next() {
			var cs model.BizCreatorStat
			if err := cRows.Scan(&cs.CreatorName, &cs.OrgName, &cs.Total, &cs.Approved, &cs.Online); err == nil {
				out.Creators = append(out.Creators, cs)
			}
		}
	}

	if bizLine == "jd_graphic" || bizLine == "jd_video" {
		skuBiz := "graphic"
		if bizLine == "jd_video" {
			skuBiz = "video"
		}
		skuCond := "biz_type = ?"
		skuArgs := []any{skuBiz}
		if scopedOrgID > 0 {
			skuCond += " AND org_id = ?"
			skuArgs = append(skuArgs, scopedOrgID)
		}
		dRows, _ := s.db.Query(`
			SELECT COALESCE(NULLIF(TRIM(assign_date), ''), '未指定日期') AS d,
			       COALESCE(MAX(NULLIF(TRIM(source_sheet), '')), ''),
			       COUNT(*),
			       COALESCE(SUM(CASE WHEN collect_status IN ('success', 'manual') THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN collect_status = 'failed' OR (collect_status NOT IN ('success', 'manual') AND collect_attempts >= 10) THEN 1 ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN collect_status NOT IN ('success', 'manual', 'failed') AND collect_attempts < 10 THEN 1 ELSE 0 END), 0)
			FROM jd_sku_pool
			WHERE `+skuCond+`
			GROUP BY COALESCE(NULLIF(TRIM(assign_date), ''), '未指定日期')
			ORDER BY d DESC`, skuArgs...)
		if dRows != nil {
			defer dRows.Close()
			for dRows.Next() {
				var ds model.JdSkuDailyStat
				if err := dRows.Scan(&ds.AssignDate, &ds.SourceSheet, &ds.Imported, &ds.Succeeded, &ds.Failed, &ds.Pending); err == nil {
					if finished := ds.Succeeded + ds.Failed; finished > 0 {
						ds.SuccessRate = float64(int(float64(ds.Succeeded)*1000/float64(finished))) / 10
					}
					out.SkuDailyStats = append(out.SkuDailyStats, ds)
					out.SkuPoolTotal += ds.Imported
					out.SkuPoolSucceeded += ds.Succeeded
					out.SkuPoolFailed += ds.Failed
					out.SkuPoolPending += ds.Pending
				}
			}
		}

		abRows, _ := s.db.Query(`
			SELECT id, sku_id, sku_name, cat_l1,
			       COALESCE(NULLIF(TRIM(cat_l3), ''), cat_l2),
			       COALESCE(NULLIF(TRIM(assign_date), ''), '未指定日期'),
			       source_sheet,
			       CASE WHEN collect_attempts < 10 THEN 10 ELSE collect_attempts END,
			       collect_error,
			       updated_at
			FROM jd_sku_pool
			WHERE `+skuCond+`
			  AND (collect_status = 'failed' OR (collect_status NOT IN ('success', 'manual') AND collect_attempts >= 10))
			ORDER BY updated_at DESC, id DESC
			LIMIT 200`, skuArgs...)
		if abRows != nil {
			defer abRows.Close()
			for abRows.Next() {
				var ab model.JdSkuAbandonedItem
				if err := abRows.Scan(
					&ab.ID, &ab.SkuID, &ab.SkuName, &ab.CatL1, &ab.CatL3,
					&ab.AssignDate, &ab.SourceSheet, &ab.CollectAttempts, &ab.CollectError, &ab.UpdatedAt,
				); err == nil {
					out.SkuAbandonedItems = append(out.SkuAbandonedItems, ab)
				}
			}
		}
	}

	return out, nil
}

type adminBizMeta struct {
	DeptCode      string
	DeptLabel     string
	BizLine       string
	ProjectLabel  string
	BizLabel      string
	SupplierLabel string
	UnitLabel     string
	ManagePath    string
}

var adminBizOrder = []adminBizMeta{
	{DeptCode: "ali", DeptLabel: "阿里业务部", BizLine: "quark_account", ProjectLabel: "夸克引入", BizLabel: "阿里业务部 · 夸克引入", SupplierLabel: "阿里业务部 · 夸克引入供应商", UnitLabel: "个账号", ManagePath: "/suppliers/orgs?biz=quark_account"},
	{DeptCode: "meituan", DeptLabel: "美团业务部", BizLine: "meituan_novel", ProjectLabel: "美团小说", BizLabel: "美团业务部 · 美团小说", SupplierLabel: "美团业务部 · 美团小说供应商", UnitLabel: "本书籍", ManagePath: "/suppliers/orgs?biz=meituan_novel"},
	{DeptCode: "jd", DeptLabel: "京东业务部", BizLine: "jd_graphic", ProjectLabel: "京东图文", BizLabel: "京东业务部 · 京东图文", SupplierLabel: "京东业务部 · 京东图文供应商", UnitLabel: "篇图文", ManagePath: "/suppliers/orgs?biz=jd_graphic"},
	{DeptCode: "jd", DeptLabel: "京东业务部", BizLine: "jd_video", ProjectLabel: "京东视频", BizLabel: "京东业务部 · 京东视频", SupplierLabel: "京东业务部 · 京东视频供应商", UnitLabel: "条视频", ManagePath: "/suppliers/orgs?biz=jd_video"},
}

func findAdminBizMeta(bizLine string) adminBizMeta {
	for _, m := range adminBizOrder {
		if m.BizLine == bizLine {
			return m
		}
	}
	switch bizLine {
	case "ai_gateway":
		return adminBizMeta{
			DeptCode:     "platform",
			DeptLabel:    "平台中台",
			BizLine:      "ai_gateway",
			ProjectLabel: "AI接口",
			BizLabel:     "平台中台 · AI接口",
		}
	case "platform_api":
		return adminBizMeta{
			DeptCode:     "platform",
			DeptLabel:    "平台中台",
			BizLine:      "platform_api",
			ProjectLabel: "平台接口",
			BizLabel:     "平台中台 · 平台接口",
		}
	}
	return adminBizOrder[0]
}

// GetAdminSuppliersOverview 超级管理员跨业务汇总全平台合作供应商统计（各业务严格分离统计，接入写代际缓存）
func (s *Store) GetAdminSuppliersOverview() (model.AdminSuppliersOverview, error) {
	res, err := cacheLoadData(s, "admin:suppliers_overview", 2*time.Minute, func() (model.AdminSuppliersOverview, error) {
		out, err := s.adminSupplierOrgOverview()
		if err != nil {
			return out, err
		}
		return s.attachSupplierUsers(out)
	})
	if err != nil {
		return res, err
	}
	return cloneAdminSuppliersOverview(res), nil
}

// 工作台仅展示分业务指标，与机构管理共用聚合结果。
func (s *Store) GetAdminSupplierBusinessSummary() ([]model.AdminBizSupplierSummary, error) {
	out, err := s.adminSupplierOrgOverview()
	return slices.Clone(out.ByBiz), err
}

// GetAdminSupplierDirectory 返回机构页所需的明细，人员配额只在人员页读取。
func (s *Store) GetAdminSupplierDirectory() ([]model.AdminSupplierOrgItem, []model.QuarkGroup, error) {
	out, err := s.adminSupplierOrgOverview()
	if err != nil {
		return nil, nil, err
	}
	directory := cloneAdminSuppliersOverview(out)
	return directory.Organizations, directory.Groups, nil
}

func (s *Store) adminSupplierOrgOverview() (model.AdminSuppliersOverview, error) {
	return cacheLoadData(s, "admin:supplier_org_overview", 2*time.Minute, s.loadAdminSupplierOrgOverview)
}

func (s *Store) loadAdminSupplierOrgOverview() (model.AdminSuppliersOverview, error) {
	out := model.AdminSuppliersOverview{
		ByBiz:         make([]model.AdminBizSupplierSummary, 0, len(adminBizOrder)),
		Organizations: make([]model.AdminSupplierOrgItem, 0),
		Groups:        make([]model.QuarkGroup, 0),
		Users:         make([]model.AdminSupplierUserItem, 0),
	}

	summaryIdx := make(map[string]int, len(adminBizOrder))
	for i, m := range adminBizOrder {
		summaryIdx[m.BizLine] = i
		out.ByBiz = append(out.ByBiz, model.AdminBizSupplierSummary{
			DeptCode:     m.DeptCode,
			DeptLabel:    m.DeptLabel,
			BizLine:      m.BizLine,
			ProjectLabel: m.ProjectLabel,
			BizLabel:     m.BizLabel,
			UnitLabel:    m.UnitLabel,
			ManagePath:   m.ManagePath,
		})
	}

	projectCounts, err := s.adminSupplierSubmissionCounts()
	if err != nil {
		return out, err
	}

	groupCountByOrg := map[int64]int{}
	rows, err := s.db.Query(`
		SELECT g.id, g.org_id, COALESCE(o.name, ''), g.name, g.created_at
		FROM quark_groups g
		JOIN quark_orgs o ON o.id = g.org_id
		WHERE o.kind = 'SUPPLIER'
		ORDER BY g.org_id ASC, g.id ASC`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var g model.QuarkGroup
		if err := rows.Scan(&g.ID, &g.OrgID, &g.OrgName, &g.Name, &g.CreatedAt); err != nil {
			rows.Close()
			return out, err
		}
		groupCountByOrg[g.OrgID]++
		out.Groups = append(out.Groups, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	userCountByOrg := map[int64]int{}
	rows, err = s.db.Query(`SELECT org_id, COUNT(*) FROM users WHERE org_id > 1 AND role <> 'admin' GROUP BY org_id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var oid int64
		var cnt int
		if err := rows.Scan(&oid, &cnt); err != nil {
			rows.Close()
			return out, err
		}
		userCountByOrg[oid] = cnt
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	oRows, err := s.db.Query(`
		SELECT id, name, COALESCE(NULLIF(biz_line, ''), 'quark_account'), COALESCE(project_scopes, ''), active, created_at, ai_budget_micros, (SELECT COALESCE(SUM(CASE WHEN u.ai_quota_micros > 0 THEN u.ai_quota_micros ELSE 0 END), 0) FROM users u WHERE u.org_id = quark_orgs.id)
		FROM quark_orgs
		WHERE kind = 'SUPPLIER'
		ORDER BY CASE COALESCE(NULLIF(biz_line, ''), 'quark_account')
			WHEN 'quark_account' THEN 1
			WHEN 'meituan_novel' THEN 2
			WHEN 'jd_graphic' THEN 3
			WHEN 'jd_video' THEN 4
			ELSE 5 END, id ASC`)
	if err != nil {
		return out, err
	}
	defer oRows.Close()

	for oRows.Next() {
		var item model.AdminSupplierOrgItem
		var activeInt int
		var budget model.QuarkOrg
		var allocated int64
		if err := oRows.Scan(&item.ID, &item.Name, &item.BizLine, &item.ProjectScopes, &activeInt, &item.CreatedAt, &budget.AiBudgetMicros, &allocated); err != nil {
			return out, err
		}
		hydrateOrgBudget(&budget, allocated)
		item.AiBudgetMicros, item.AiAllocatedMicros = budget.AiBudgetMicros, budget.AiAllocatedMicros
		item.AiBudgetPoints, item.AiAllocatedPoints, item.AiRemainingPoints = budget.AiBudgetPoints, budget.AiAllocatedPoints, budget.AiRemainingPoints
		projs := model.NormalizeSupplierProjects(item.ProjectScopes, item.BizLine)
		item.AllowedProjects = projs
		item.ProjectScopes = strings.Join(projs, ",")
		primaryBiz := projs[0]
		meta := findAdminBizMeta(primaryBiz)
		item.DeptCode = meta.DeptCode
		item.DeptLabel = meta.DeptLabel
		item.BizLine = meta.BizLine
		item.ProjectLabel = meta.ProjectLabel
		item.BizLabel = meta.BizLabel
		item.UnitLabel = meta.UnitLabel
		item.ManagePath = meta.ManagePath
		item.Active = activeInt == 1
		item.GroupCount = groupCountByOrg[item.ID]
		item.UserCount = userCountByOrg[item.ID]

		for _, proj := range projs {
			st := projectCounts[supplierProjectKey{orgID: item.ID, project: proj}]
			item.TotalSubmitted += st.Total
			item.PendingReview += st.Pending
			item.TotalApproved += st.Approved
			item.TotalOnline += st.Online

			if idx, ok := summaryIdx[proj]; ok {
				out.ByBiz[idx].OrgCount++
				if item.Active {
					out.ByBiz[idx].ActiveOrgCount++
				}
				out.ByBiz[idx].GroupCount += item.GroupCount
				out.ByBiz[idx].UserCount += item.UserCount
				out.ByBiz[idx].TotalSubmitted += st.Total
				out.ByBiz[idx].TotalApproved += st.Approved
				out.ByBiz[idx].TotalOnline += st.Online
			}
		}

		out.Organizations = append(out.Organizations, item)
		out.TotalOrgs++
		if item.Active {
			out.ActiveOrgs++
		}
		out.TotalGroups += item.GroupCount
		out.TotalSubmitted += item.TotalSubmitted
		out.TotalApproved += item.TotalApproved
		out.TotalOnline += item.TotalOnline
	}

	return out, oRows.Err()
}

func (s *Store) attachSupplierUsers(out model.AdminSuppliersOverview) (model.AdminSuppliersOverview, error) {
	orgBizMap := make(map[int64]string, len(out.Organizations))
	for _, org := range out.Organizations {
		orgBizMap[org.ID] = org.BizLine
	}
	rows, err := s.db.Query(userSelectFrom + `
		WHERE u.role NOT IN ('admin', 'c_user') AND (u.org_id > 1 OR u.biz_line = 'quark_supplier' OR u.dept_code = 'supplier')
		ORDER BY u.id ASC`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return out, err
		}
		// 无机构的旧账号按补全后的业务线判断，兼容旧部门码和多项目授权。
		if u.OrgID <= 1 && u.BizLine != "quark_supplier" {
			continue
		}
		bizLine := orgBizMap[u.OrgID]
		if bizLine == "" {
			if u.BizLine == "quark_supplier" || u.BizLine == "quark_account" || u.BizLine == "" {
				bizLine = "quark_account"
			} else {
				bizLine = u.BizLine
			}
		}
		meta := findAdminBizMeta(bizLine)
		out.Users = append(out.Users, model.AdminSupplierUserItem{
			User:             u,
			SupplierBizLine:  meta.BizLine,
			SupplierBizLabel: meta.SupplierLabel,
			ManagePath:       meta.ManagePath,
		})
		out.TotalUsers++
	}

	return out, rows.Err()
}
