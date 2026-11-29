package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// B2B 批量工单与创作空间投递幂等的数据访问层。
// 表结构见 sqlite.go / postgres_schema.go 中的 biz_work_orders 与 delivery_idempotency。

const bizWorkOrderColumns = `id, biz_line, org_id, org_name, assignee_user_id, title, book_id, book_title, sku_id,
	product_name, product_url, category, duration_sec, aspect_ratio, status, delivered_record_id,
	idempotency_key, created_by, created_at, updated_at`

func scanBizWorkOrder(scanner interface{ Scan(dest ...any) error }) (model.BizWorkOrder, error) {
	var o model.BizWorkOrder
	err := scanner.Scan(
		&o.ID, &o.BizLine, &o.OrgID, &o.OrgName, &o.AssigneeUserID, &o.Title, &o.BookID, &o.BookTitle, &o.SkuID,
		&o.ProductName, &o.ProductURL, &o.Category, &o.DurationSec, &o.AspectRatio, &o.Status, &o.DeliveredRecordID,
		&o.IdempotencyKey, &o.CreatedBy, &o.CreatedAt, &o.UpdatedAt,
	)
	return o, err
}

func (s *Store) findBizWorkOrderByIdempotency(bizLine, key string) (*model.BizWorkOrder, error) {
	row := s.db.QueryRow(`SELECT `+bizWorkOrderColumns+` FROM biz_work_orders WHERE biz_line = ? AND idempotency_key = ? LIMIT 1`, bizLine, key)
	o, err := scanBizWorkOrder(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &o, nil
}

// GetBizWorkOrder 按主键读取工单；不存在时返回 (nil, nil)。
func (s *Store) GetBizWorkOrder(id int64) (*model.BizWorkOrder, error) {
	if id <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+bizWorkOrderColumns+` FROM biz_work_orders WHERE id = ?`, id)
	o, err := scanBizWorkOrder(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &o, nil
}

// CreateBizWorkOrdersBatch 批量创建工单。
// - 带 IdempotencyKey 的工单若 (biz_line, key) 已存在则直接复用，保证批量派单可安全重试；
// - 任一条写入失败时回滚本次新建的全部工单，避免出现「半批工单」。
func (s *Store) CreateBizWorkOrdersBatch(orders []model.BizWorkOrder) ([]model.BizWorkOrder, error) {
	if len(orders) == 0 {
		return nil, errors.New("工单列表不能为空")
	}
	now := time.Now().UnixMilli()
	out := make([]model.BizWorkOrder, 0, len(orders))
	insertedIDs := make([]int64, 0, len(orders))
	rollback := func() {
		for _, id := range insertedIDs {
			_, _ = s.db.Exec(`DELETE FROM biz_work_orders WHERE id = ?`, id)
		}
	}

	for idx, o := range orders {
		o.BizLine = strings.TrimSpace(o.BizLine)
		o.Title = strings.TrimSpace(o.Title)
		o.BookID = strings.TrimSpace(o.BookID)
		o.BookTitle = strings.TrimSpace(o.BookTitle)
		o.SkuID = strings.TrimSpace(o.SkuID)
		o.ProductName = strings.TrimSpace(o.ProductName)
		o.ProductURL = strings.TrimSpace(o.ProductURL)
		o.Category = strings.TrimSpace(o.Category)
		o.AspectRatio = strings.TrimSpace(o.AspectRatio)
		o.IdempotencyKey = strings.TrimSpace(o.IdempotencyKey)
		if o.BizLine == "" {
			rollback()
			return nil, fmt.Errorf("第 %d 条工单缺少业务线", idx+1)
		}
		if o.Title == "" {
			o.Title = o.ProductName
		}
		if o.Title == "" {
			o.Title = o.BookTitle
		}
		if o.Title == "" {
			rollback()
			return nil, fmt.Errorf("第 %d 条工单缺少标题", idx+1)
		}
		if o.DurationSec < 0 {
			o.DurationSec = 0
		}
		o.Status = model.WorkOrderStatusOpen
		o.DeliveredRecordID = ""
		o.CreatedAt = now
		o.UpdatedAt = now

		if o.IdempotencyKey != "" {
			existing, err := s.findBizWorkOrderByIdempotency(o.BizLine, o.IdempotencyKey)
			if err != nil {
				rollback()
				return nil, err
			}
			if existing != nil {
				out = append(out, *existing)
				continue
			}
		}

		id, err := s.db.InsertReturningID(`
			INSERT INTO biz_work_orders (
				biz_line, org_id, org_name, assignee_user_id, title, book_id, book_title, sku_id,
				product_name, product_url, category, duration_sec, aspect_ratio, status, delivered_record_id,
				idempotency_key, created_by, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			o.BizLine, o.OrgID, o.OrgName, o.AssigneeUserID, o.Title, o.BookID, o.BookTitle, o.SkuID,
			o.ProductName, o.ProductURL, o.Category, o.DurationSec, o.AspectRatio, o.Status, o.DeliveredRecordID,
			o.IdempotencyKey, o.CreatedBy, o.CreatedAt, o.UpdatedAt,
		)
		if err != nil {
			// 并发重复提交同一幂等键时唯一索引兜底：回查已存在记录并复用
			if o.IdempotencyKey != "" && IsUniqueViolation(err) {
				if existing, qErr := s.findBizWorkOrderByIdempotency(o.BizLine, o.IdempotencyKey); qErr == nil && existing != nil {
					out = append(out, *existing)
					continue
				}
			}
			rollback()
			return nil, fmt.Errorf("创建第 %d 条工单失败: %w", idx+1, err)
		}
		o.ID = id
		insertedIDs = append(insertedIDs, id)
		out = append(out, o)
	}
	return out, nil
}

// ListBizWorkOrders 按业务线/机构/状态/关键词查询工单（orgID>0 时仅返回该机构工单）。
func (s *Store) ListBizWorkOrders(bizLine string, orgID int64, status string, keyword string, limit int) ([]model.BizWorkOrder, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	conds := []string{"1=1"}
	args := []any{}
	if v := strings.TrimSpace(bizLine); v != "" {
		conds = append(conds, "biz_line = ?")
		args = append(args, v)
	}
	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if v := strings.TrimSpace(status); v != "" {
		conds = append(conds, "status = ?")
		args = append(args, v)
	}
	if kw := strings.ToLower(strings.TrimSpace(keyword)); kw != "" {
		like := "%" + kw + "%"
		conds = append(conds, `(LOWER(title) LIKE ? OR LOWER(sku_id) LIKE ? OR LOWER(product_name) LIKE ? OR LOWER(book_title) LIKE ? OR LOWER(org_name) LIKE ?)`)
		args = append(args, like, like, like, like, like)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT `+bizWorkOrderColumns+` FROM biz_work_orders WHERE `+strings.Join(conds, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.BizWorkOrder, 0)
	for rows.Next() {
		o, err := scanBizWorkOrder(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

// ListWorkspaceWorkOrders 返回创作空间可领取的未完结（status='open'）工单：
// - 超管与内部员工：可见其有权项目下的全部未完成工单；
// - 外部供应商：仅可见派发给本机构或指派给自己的工单。
func (s *Store) ListWorkspaceWorkOrders(user *model.User, targetProject string) ([]model.BizWorkOrder, error) {
	if user == nil {
		return nil, errors.New("用户不能为空")
	}
	target := strings.TrimSpace(targetProject)
	isAdmin := user.Role == "admin"
	if target != "" && !isAdmin && !user.HasProject(target) {
		return []model.BizWorkOrder{}, nil
	}
	conds := []string{"status = 'open'"}
	args := []any{}
	if target != "" {
		conds = append(conds, "biz_line = ?")
		args = append(args, target)
	}
	if user.IsExternalSupplier() {
		conds = append(conds, "(org_id = ? OR assignee_user_id = ?)")
		args = append(args, user.OrgID, user.ID)
	}
	rows, err := s.db.Query(`SELECT `+bizWorkOrderColumns+` FROM biz_work_orders WHERE `+strings.Join(conds, " AND ")+` ORDER BY id ASC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.BizWorkOrder, 0)
	for rows.Next() {
		o, err := scanBizWorkOrder(rows)
		if err != nil {
			return nil, err
		}
		if !isAdmin && !user.HasProject(o.BizLine) {
			continue
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

// MarkWorkOrderDelivered 将 open 工单置为 delivered 并回填投递产出的业务记录 ID。
// orgID>1 表示外部供应商机构，要求工单必须归属该机构（派单时指派给个人的工单也会写入其所属机构）；
// orgID<=1 视为内部账号，不限机构。
func (s *Store) MarkWorkOrderDelivered(workOrderID int64, orgID int64, recordID string) error {
	if workOrderID <= 0 {
		return errors.New("无效的工单 ID")
	}
	now := time.Now().UnixMilli()
	scopeCond := ""
	scopeArgs := []any{}
	if orgID > 1 {
		scopeCond = ` AND org_id = ?`
		scopeArgs = append(scopeArgs, orgID)
	}
	var cnt int
	checkArgs := append([]any{workOrderID}, scopeArgs...)
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM biz_work_orders WHERE id = ? AND status = 'open'`+scopeCond, checkArgs...).Scan(&cnt); err != nil {
		return err
	}
	if cnt == 0 {
		return errors.New("工单不存在、已完结或不属于当前机构")
	}
	updateArgs := append([]any{strings.TrimSpace(recordID), now, workOrderID}, scopeArgs...)
	_, err := s.db.Exec(`UPDATE biz_work_orders SET status = 'delivered', delivered_record_id = ?, updated_at = ? WHERE id = ? AND status = 'open'`+scopeCond, updateArgs...)
	return err
}

// SyncWorkOrdersAuditByRecords 在质检结论变更后同步工单状态：
// approved=true 时 delivered→approved；否则（退回/撤回待审）approved→delivered。
func (s *Store) SyncWorkOrdersAuditByRecords(bizLine string, recordIDs []string, approved bool) error {
	bizLine = strings.TrimSpace(bizLine)
	if bizLine == "" || len(recordIDs) == 0 {
		return nil
	}
	from, to := model.WorkOrderStatusApproved, model.WorkOrderStatusDelivered
	if approved {
		from, to = model.WorkOrderStatusDelivered, model.WorkOrderStatusApproved
	}
	now := time.Now().UnixMilli()
	for _, rid := range recordIDs {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		if _, err := s.db.Exec(`UPDATE biz_work_orders SET status = ?, updated_at = ? WHERE biz_line = ? AND delivered_record_id = ? AND status = ?`,
			to, now, bizLine, rid, from); err != nil {
			return err
		}
	}
	return nil
}

// FindDeliveryIdempotency 查询 (user_id, key) 已缓存的成功投递回执；未命中返回 (nil, nil)。
func (s *Store) FindDeliveryIdempotency(userID int64, key string) (*model.DeliveryIdempotencyRecord, error) {
	key = strings.TrimSpace(key)
	if userID <= 0 || key == "" {
		return nil, nil
	}
	var rec model.DeliveryIdempotencyRecord
	err := s.db.QueryRow(`SELECT user_id, idempotency_key, target_project, result_json, created_at FROM delivery_idempotency WHERE user_id = ? AND idempotency_key = ?`,
		userID, key).Scan(&rec.UserID, &rec.IdempotencyKey, &rec.TargetProject, &rec.ResultJSON, &rec.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &rec, nil
}

// SaveDeliveryIdempotency 缓存成功投递回执 JSON；同一 (user_id, key) 已存在时保持首次回执不变。
func (s *Store) SaveDeliveryIdempotency(userID int64, key, targetProject, resultJSON string) error {
	key = strings.TrimSpace(key)
	if userID <= 0 || key == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO delivery_idempotency (user_id, idempotency_key, target_project, result_json, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (user_id, idempotency_key) DO NOTHING`,
		userID, key, strings.TrimSpace(targetProject), resultJSON, time.Now().UnixMilli())
	return err
}
