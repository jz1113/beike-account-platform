package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

var ErrQuotaConflict = errors.New("机构预算不足或配额申请状态已变更")

const approvalCols = "id, org_id, org_name, target_user_id, target_user_name, requester_id, requester_name, biz_line, old_micros, delta_micros, new_micros, reason, status, reviewer_id, reviewer_name, review_note, created_at, reviewed_at, yuntu_enabled"

const allocatedOrgQuotaSQL = `(SELECT COALESCE(SUM(CASE WHEN u.ai_quota_micros > 0 THEN u.ai_quota_micros ELSE 0 END), 0) FROM users u WHERE u.org_id = o.id)`

func scanQuotaApproval(row interface{ Scan(...any) error }) (model.QuotaApprovalRequest, error) {
	var a model.QuotaApprovalRequest
	var enabled int
	err := row.Scan(&a.ID, &a.OrgID, &a.OrgName, &a.TargetUserID, &a.TargetUserName,
		&a.RequesterID, &a.RequesterName, &a.BizLine, &a.OldMicros, &a.DeltaMicros, &a.NewMicros,
		&a.Reason, &a.Status, &a.ReviewerID, &a.ReviewerName, &a.ReviewNote, &a.CreatedAt, &a.ReviewedAt, &enabled)
	a.YuntuEnabled = enabled == 1
	a.TargetNickname = a.TargetUserName
	a.OldQuotaPoints = float64(a.OldMicros) / float64(model.MicrosPerAiPoint)
	a.NewQuotaPoints = float64(a.NewMicros) / float64(model.MicrosPerAiPoint)
	return a, err
}

func hydrateOrgBudget(o *model.QuarkOrg, allocated int64) {
	o.AiAllocatedMicros = allocated
	o.AiBudgetPoints = float64(o.AiBudgetMicros) / float64(model.MicrosPerAiPoint)
	o.AiAllocatedPoints = float64(allocated) / float64(model.MicrosPerAiPoint)
	o.AiRemainingPoints = float64(max(0, o.AiBudgetMicros-allocated)) / float64(model.MicrosPerAiPoint)
}

func (s *Store) GetOrgAiBudgetStats(orgID int64) (*model.QuarkOrg, error) {
	return s.GetOrgByID(orgID)
}

func (s *Store) CanReadBookCover(coverURL string, orgID int64) bool {
	if strings.TrimSpace(coverURL) == "" {
		return false
	}
	query := "SELECT 1 FROM books WHERE cover_image_url = ?"
	args := []any{coverURL}
	if orgID > 0 {
		query += " AND org_id = ?"
		args = append(args, orgID)
	}
	var found int
	return s.db.QueryRow(query+" LIMIT 1", args...).Scan(&found) == nil
}

func (s *Store) SetOrgAiBudget(orgID, micros int64, actor *model.User, note string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, _, name, err := lockQuotaOrg(tx, orgID)
	if err != nil {
		return err
	}
	var biz, scopes string
	if err := tx.QueryRow("UPDATE quark_orgs SET ai_budget_micros = ? WHERE id = ? RETURNING biz_line, COALESCE(project_scopes, '')", micros, orgID).Scan(&biz, &scopes); err != nil {
		return err
	}
	for _, project := range model.NormalizeSupplierProjects(scopes, biz) {
		if err := writeBizLog(tx, project, orgID, name, actor.ID, actor.Nickname, "ai_budget", name, quotaAuditDetail(old, micros-old, micros, note)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func lockQuotaOrg(tx *txAdapter, orgID int64) (budget, allocated int64, name string, err error) {
	// 先锁机构再读取成员已分配额度，使同一机构的配额写入串行化。
	err = tx.QueryRow("UPDATE quark_orgs SET ai_budget_micros = ai_budget_micros WHERE id = ? AND kind = 'SUPPLIER' RETURNING ai_budget_micros, name", orgID).Scan(&budget, &name)
	if err == nil {
		err = tx.QueryRow(`SELECT `+allocatedOrgQuotaSQL+` FROM quark_orgs o WHERE o.id = ?`, orgID).Scan(&allocated)
	}
	return
}

// CreateQuotaApproval 保存待审配额请求。
func (s *Store) CreateQuotaApproval(a model.QuotaApprovalRequest) (int64, error) {
	return insertQuotaApproval(s.db, a)
}

func insertQuotaApproval(db interface {
	InsertReturningID(string, ...any) (int64, error)
}, a model.QuotaApprovalRequest) (int64, error) {
	return db.InsertReturningID(`INSERT INTO quota_approval_requests
		(org_id, org_name, target_user_id, target_user_name, requester_id, requester_name, biz_line, old_micros, delta_micros, new_micros, reason, status, created_at, yuntu_enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		a.OrgID, a.OrgName, a.TargetUserID, a.TargetUserName, a.RequesterID, a.RequesterName, a.BizLine,
		a.OldMicros, a.DeltaMicros, a.NewMicros, a.Reason, time.Now().UnixMilli(), boolToInt(a.YuntuEnabled))
}

func (s *Store) SaveUserQuotaRequest(target, actor *model.User, enabled bool, micros int64, projects []string, reason string) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var budget, allocated int64
	orgName := target.OrgName
	if target.IsExternalSupplier() {
		budget, allocated, orgName, err = lockQuotaOrg(tx, target.OrgID)
		if err != nil {
			return 0, err
		}
	}
	current, err := lockQuotaUser(tx, target.ID)
	if err != nil {
		return 0, err
	}
	if current.OrgID != target.OrgID || current.AiQuotaMicros != target.AiQuotaMicros || current.YuntuEnabled != target.YuntuEnabled || current.Role != target.Role || current.ProjectScopes != target.ProjectScopes {
		return 0, ErrQuotaConflict
	}
	if enabled && (model.OnlyQuarkProject(current.AllowedProjects) || (!current.YuntuEnabled && model.OnlyQuarkProject(projects))) {
		return 0, model.ErrQuarkCreativeStudioLocked
	}
	if enabled && !current.YuntuEnabled && slices.Contains(projects, model.QuarkProjectKey) {
		projects = slices.DeleteFunc(slices.Clone(projects), func(p string) bool { return p == model.QuarkProjectKey })
	}
	delta := micros - current.AiQuotaMicros
	overBudget := delta > budget-allocated
	if target.IsExternalSupplier() && actor.Role == "biz_lead" && (overBudget || delta > 50*model.MicrosPerAiPoint) {
		a := model.QuotaApprovalRequest{
			OrgID: current.OrgID, OrgName: orgName, TargetUserID: current.ID, TargetUserName: current.Nickname,
			RequesterID: actor.ID, RequesterName: actor.Nickname, BizLine: projects[0], OldMicros: current.AiQuotaMicros,
			DeltaMicros: delta, NewMicros: micros, Reason: reason, YuntuEnabled: enabled,
		}
		id, err := insertQuotaApproval(tx, a)
		if err != nil {
			return 0, err
		}
		for _, project := range projects {
			if err := writeBizLog(tx, project, a.OrgID, a.OrgName, actor.ID, actor.Nickname, "ai_quota_pending", a.TargetUserName, quotaAuditDetail(a.OldMicros, a.DeltaMicros, a.NewMicros, a.Reason)); err != nil {
				return 0, err
			}
		}
		return id, tx.Commit()
	}
	if target.IsExternalSupplier() && overBudget && delta > 0 {
		return 0, ErrQuotaConflict
	}
	if err := updateQuotaInTx(tx, current, enabled, micros); err != nil {
		return 0, err
	}
	for _, project := range projects {
		detail := quotaAuditDetail(current.AiQuotaMicros, delta, micros, reason)
		if err := writeBizLog(tx, project, current.OrgID, orgName, actor.ID, actor.Nickname, "ai_quota", current.Nickname, detail); err != nil {
			return 0, err
		}
	}
	return 0, tx.Commit()
}

func lockQuotaUser(tx *txAdapter, id int64) (model.User, error) {
	var lockedID int64
	if err := tx.QueryRow("UPDATE users SET ai_quota_micros = ai_quota_micros WHERE id = ? RETURNING id", id).Scan(&lockedID); err != nil {
		return model.User{}, err
	}
	return scanUser(tx.QueryRow(userSelectFrom+" WHERE u.id = ?", lockedID))
}

func updateQuotaInTx(tx *txAdapter, current model.User, enabled bool, micros int64) error {
	_, err := tx.Exec("UPDATE users SET yuntu_enabled = ?, ai_quota_micros = ? WHERE id = ?", boolToInt(enabled), micros, current.ID)
	return err
}

func quotaAuditDetail(old, delta, next int64, reason string) string {
	return fmt.Sprintf("旧额度=%d · 增量=%+d · 新额度=%d 微积分 · %s", old, delta, next, reason)
}

func (s *Store) ListQuotaApprovals(status string) ([]model.QuotaApprovalRequest, error) {
	query := "SELECT " + approvalCols + " FROM quota_approval_requests"
	var args []any
	if status != "" {
		query += " WHERE status = ?"
		args = append(args, status)
	}
	rows, err := s.db.Query(query+" ORDER BY id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.QuotaApprovalRequest, 0)
	for rows.Next() {
		a, err := scanQuotaApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ReviewQuotaApproval(id int64, actor *model.User, approve bool, note string) (*model.User, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	status := "rejected"
	if approve {
		status = "approved"
	}
	a, err := scanQuotaApproval(tx.QueryRow(`UPDATE quota_approval_requests
		SET status = ?, reviewer_id = ?, reviewer_name = ?, review_note = ?, reviewed_at = ?
		WHERE id = ? AND status = 'pending' RETURNING `+approvalCols, status, actor.ID, actor.Nickname, note, time.Now().UnixMilli(), id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrQuotaConflict
	}
	if err != nil {
		return nil, err
	}
	var updated *model.User
	if approve {
		budget, allocated, _, err := lockQuotaOrg(tx, a.OrgID)
		if err != nil {
			return nil, err
		}
		target, err := lockQuotaUser(tx, a.TargetUserID)
		if err != nil {
			return nil, err
		}
		if target.OrgID != a.OrgID || !target.IsExternalSupplier() || !target.HasProject(a.BizLine) ||
			target.AiQuotaMicros != a.OldMicros || a.DeltaMicros > budget-allocated {
			return nil, ErrQuotaConflict
		}
		if a.YuntuEnabled && (model.OnlyQuarkProject(target.AllowedProjects) || (!target.YuntuEnabled && a.BizLine == model.QuarkProjectKey)) {
			return nil, model.ErrQuarkCreativeStudioLocked
		}
		if err := updateQuotaInTx(tx, target, a.YuntuEnabled, a.NewMicros); err != nil {
			return nil, err
		}
		target.HydrateQuotaFromRaw(boolToInt(a.YuntuEnabled), a.NewMicros)
		updated = &target
	}
	detail := quotaAuditDetail(a.OldMicros, a.DeltaMicros, a.NewMicros, a.Reason) + " · 审批备注：" + note
	if err := writeBizLog(tx, a.BizLine, a.OrgID, a.OrgName, actor.ID, actor.Nickname, "ai_quota_"+status, a.TargetUserName, detail); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return updated, nil
}
