package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"meituan-novel-backend/internal/model"
)

// ErrDeliveryCommitUnknown 表示数据库连接未能确认提交结果，保留已经落盘的附件供幂等重试核对。
var ErrDeliveryCommitUnknown = errors.New("无法确认投递事务提交状态")

type deliveryDB interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
	InsertReturningID(string, ...any) (int64, error)
}

// DeliveryWriter 将稿件、工单与幂等回执写进同一个数据库事务。
type DeliveryWriter struct {
	tx *txAdapter
}

func (w *DeliveryWriter) InsertJd(item model.JdContentItem) (int64, error) {
	return insertJdContent(w.tx, item, time.Now().UnixMilli())
}

func (w *DeliveryWriter) LinkJdMedia(id int64, coverURL string, files []model.JdMediaFile) error {
	return updateJdMediaFiles(w.tx, id, coverURL, files)
}

func (w *DeliveryWriter) InsertMaterial(m model.CenterMaterial) (int64, error) {
	m.AssetCode = "mat-" + uuid.NewString()
	m.FullText = m.Content
	return insertCenterMaterial(w.tx, m, strings.Join(m.ProjectKeys, ","), time.Now().UnixMilli())
}

func (w *DeliveryWriter) SetBookCover(bookID, coverURL string, supplierOrg int64, forceReview bool) error {
	query := `UPDATE books SET cover_image_url = ?, audit_status = CASE WHEN ? = 1 OR published_to_meituan = 1 OR audit_status = 'approved' THEN 'pending' ELSE audit_status END, published_to_meituan = 0 WHERE book_id = ?`
	args := []any{coverURL, boolToInt(forceReview), bookID}
	if supplierOrg != 0 {
		query += " AND org_id = ?"
		args = append(args, supplierOrg)
	}
	res, err := w.tx.Exec(query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("目标书籍不存在或归属已变更")
	}
	return err
}

func requireUpdatedWorkOrder(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("工单不存在、已完结或不属于当前机构")
	}
	return err
}

// CommitProjectDelivery 先占用唯一回执键与待处理工单，再创建产物；多进程重试读取首次成功的回执。
func (s *Store) CommitProjectDelivery(userID int64, key, target string, orderID int64, write func(*DeliveryWriter) (recordID, receipt string, err error)) (string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if key != "" {
		res, err := tx.Exec(`INSERT INTO delivery_idempotency(user_id, idempotency_key, target_project, result_json, created_at) VALUES(?, ?, ?, '', ?) ON CONFLICT(user_id, idempotency_key) DO NOTHING`, userID, key, target, time.Now().UnixMilli())
		if err != nil {
			return "", err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return "", err
		}
		if count == 0 {
			var project, receipt string
			if err := tx.QueryRow(`SELECT target_project, result_json FROM delivery_idempotency WHERE user_id = ? AND idempotency_key = ?`, userID, key).Scan(&project, &receipt); err != nil {
				return "", err
			}
			if project != target {
				return "", errors.New("该投递编号已用于其他目标项目")
			}
			return receipt, nil
		}
	}
	if orderID != 0 {
		if err := requireUpdatedWorkOrder(tx.Exec(`UPDATE biz_work_orders SET status = 'delivered' WHERE id = ? AND biz_line = ? AND status = 'open'`, orderID, target)); err != nil {
			return "", err
		}
	}
	recordID, receipt, err := write(&DeliveryWriter{tx: tx})
	if err != nil {
		return "", err
	}
	if orderID != 0 {
		if err := requireUpdatedWorkOrder(tx.Exec(`UPDATE biz_work_orders SET delivered_record_id = ?, updated_at = ? WHERE id = ?`, recordID, time.Now().UnixMilli(), orderID)); err != nil {
			return "", err
		}
	}
	if key != "" {
		if _, err := tx.Exec(`UPDATE delivery_idempotency SET result_json = ? WHERE user_id = ? AND idempotency_key = ?`, receipt, userID, key); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("%w: %w", ErrDeliveryCommitUnknown, err)
	}
	return receipt, nil
}
