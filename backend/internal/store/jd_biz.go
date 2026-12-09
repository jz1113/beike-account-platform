package store

import (
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"meituan-novel-backend/internal/model"
)

const jdCols = `
	id, biz_type, item_code, sku_id, product_name, product_url, category, channel,
	title, body_text, cover_url, media_files_json, media_count, total_size,
	duration_sec, aspect_ratio, uploader_id, uploader_name, org_id, org_name,
	audit_status, audit_note, auditor_name, audited_at,
	published_online, online_content_id, created_at, updated_at,
	slot_index, direction_tag, quality_grade, cat_l1, cat_l2, cat_l3,
	sku_pool_id, assign_date
`

type jdScanner interface {
	Scan(dest ...interface{}) error
}

func scanJdContent(sc jdScanner) (model.JdContentItem, error) {
	var item model.JdContentItem
	var mediaJSON string
	var onlineInt int
	err := sc.Scan(
		&item.ID,
		&item.BizType,
		&item.ItemCode,
		&item.SkuID,
		&item.ProductName,
		&item.ProductURL,
		&item.Category,
		&item.Channel,
		&item.Title,
		&item.BodyText,
		&item.CoverURL,
		&mediaJSON,
		&item.MediaCount,
		&item.TotalSize,
		&item.DurationSec,
		&item.AspectRatio,
		&item.UploaderID,
		&item.UploaderName,
		&item.OrgID,
		&item.OrgName,
		&item.AuditStatus,
		&item.AuditNote,
		&item.AuditorName,
		&item.AuditedAt,
		&onlineInt,
		&item.OnlineContentID,
		&item.CreatedAt,
		&item.UpdatedAt,
		&item.SlotIndex,
		&item.DirectionTag,
		&item.QualityGrade,
		&item.CatL1,
		&item.CatL2,
		&item.CatL3,
		&item.SkuPoolID,
		&item.AssignDate,
	)
	if err != nil {
		return item, err
	}
	item.PublishedOnline = onlineInt == 1
	if item.BizType == "graphic" || item.BizType == "" {
		item.Title = strings.TrimSpace(item.Title)
		item.BodyText = StripJdGraphicLeadingIndent(item.BodyText)
	}
	item.MediaFiles = make([]model.JdMediaFile, 0)
	if strings.TrimSpace(mediaJSON) != "" {
		_ = json.Unmarshal([]byte(mediaJSON), &item.MediaFiles)
	}
	for i := range item.MediaFiles {
		if item.MediaFiles[i].URL == "" && item.MediaFiles[i].StoredName != "" {
			item.MediaFiles[i].URL = fmt.Sprintf("/api/jd/files/%d/%s", item.ID, item.MediaFiles[i].StoredName)
		}
	}
	return item, nil
}

func (s *Store) GetJdSummaryScoped(bizType string, orgID int64) (model.JdSummary, error) {
	var sum model.JdSummary
	cond := "biz_type = ?"
	args := []any{bizType}
	if orgID > 0 {
		cond += " AND org_id = ?"
		args = append(args, orgID)
	}
	err := s.db.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN audit_status = 'pending' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN audit_status = 'approved' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN audit_status = 'rejected' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN published_online = 1 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN media_count > 0 THEN 1 ELSE 0 END), 0)
		FROM jd_contents
		WHERE `+cond, args...,
	).Scan(&sum.Total, &sum.Pending, &sum.Approved, &sum.Rejected, &sum.Online, &sum.WithMedia)
	return sum, err
}

func (s *Store) ListJdContents(bizType, auditStatus, onlineFilter, channel, keyword string, limit int) ([]model.JdContentItem, error) {
	return s.ListJdContentsScoped(bizType, auditStatus, onlineFilter, channel, keyword, 0, limit)
}

func (s *Store) ListJdContentsScoped(bizType, auditStatus, onlineFilter, channel, keyword string, orgID int64, limit int) ([]model.JdContentItem, error) {
	conds := []string{"biz_type = ?"}
	args := []interface{}{bizType}

	if orgID > 0 {
		conds = append(conds, "org_id = ?")
		args = append(args, orgID)
	}
	if auditStatus != "" && auditStatus != "ALL" {
		conds = append(conds, "audit_status = ?")
		args = append(args, auditStatus)
	}
	if onlineFilter == "1" || onlineFilter == "true" {
		conds = append(conds, "published_online = 1")
	} else if onlineFilter == "0" || onlineFilter == "false" {
		conds = append(conds, "published_online = 0")
	}
	if channel != "" && channel != "ALL" {
		conds = append(conds, "channel = ?")
		args = append(args, channel)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		conds = append(conds, "(item_code LIKE ? OR sku_id LIKE ? OR product_name LIKE ? OR title LIKE ? OR uploader_name LIKE ? OR online_content_id LIKE ?)")
		args = append(args, like, like, like, like, like, like)
	}

	query := `SELECT ` + jdCols + ` FROM jd_contents WHERE ` + strings.Join(conds, " AND ") + ` ORDER BY id DESC`
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]model.JdContentItem, 0)
	for rows.Next() {
		item, err := scanJdContent(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, nil
}

func (s *Store) GetJdContent(id int64) (*model.JdContentItem, error) {
	row := s.db.QueryRow(`SELECT `+jdCols+` FROM jd_contents WHERE id = ?`, id)
	item, err := scanJdContent(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func generateJdItemCode(db deliveryDB, bizType string) (string, error) {
	prefix := "JDG"
	if bizType == "video" {
		prefix = "JDV"
	}
	datePart := time.Now().Format("20060102")
	var seq int
	err := db.QueryRow(`SELECT COALESCE(MAX(id), 0) + 1 FROM jd_contents`).Scan(&seq)
	return fmt.Sprintf("%s-%s-%04d", prefix, datePart, seq), err
}

func resolveJdSkuMaxAndSlot(db deliveryDB, item *model.JdContentItem, excludeID int64) error {
	if item.BizType != "graphic" && item.BizType != "video" {
		return nil
	}
	skuBizType := NormalizeJdSkuBizType(item.BizType)
	item.SkuID = NormalizeJdSkuID(item.SkuID)
	sku := strings.TrimSpace(item.SkuID)
	item.AssignDate = strings.TrimSpace(item.AssignDate)
	if sku == "" && item.SkuPoolID <= 0 {
		return nil
	}

	maxCount := 5
	var poolID int64
	var poolMax int
	var poolAssignDate string
	var poolSkuID string
	if item.SkuPoolID > 0 {
		if err := db.QueryRow(
			`SELECT id, sku_id, max_count, assign_date FROM jd_sku_pool WHERE id = ? AND biz_type = ?`,
			item.SkuPoolID, skuBizType,
		).Scan(&poolID, &poolSkuID, &poolMax, &poolAssignDate); err == nil && poolID > 0 {
			if sku == "" {
				sku = poolSkuID
				item.SkuID = poolSkuID
			}
			if item.AssignDate == "" {
				item.AssignDate = poolAssignDate
			}
			if poolMax > 0 {
				maxCount = ClampJdMaxCount(poolMax)
			}
		} else {
			return fmt.Errorf("商品池记录与当前业务线（%s）不匹配，禁止跨业务引用 SKU", skuBizType)
		}
	} else if item.AssignDate != "" {
		normDate := NormalizeJdAssignDate(item.AssignDate)
		item.AssignDate = normDate
		if err := db.QueryRow(
			`SELECT id, max_count, assign_date FROM jd_sku_pool WHERE biz_type = ? AND sku_id = ? AND assign_date = ? AND (org_id = ? OR ? = 0 OR org_id = 0) ORDER BY CASE WHEN org_id = ? THEN 0 ELSE 1 END, id DESC LIMIT 1`,
			skuBizType, sku, normDate, item.OrgID, item.OrgID, item.OrgID,
		).Scan(&poolID, &poolMax, &poolAssignDate); err == nil && poolID > 0 {
			item.SkuPoolID = poolID
			if poolMax > 0 {
				maxCount = ClampJdMaxCount(poolMax)
			}
		}
	} else {
		if err := db.QueryRow(
			`SELECT id, max_count, assign_date FROM jd_sku_pool WHERE biz_type = ? AND sku_id = ? AND (org_id = ? OR ? = 0 OR org_id = 0) ORDER BY CASE WHEN org_id = ? THEN 0 ELSE 1 END, assign_date DESC, id DESC LIMIT 1`,
			skuBizType, sku, item.OrgID, item.OrgID, item.OrgID,
		).Scan(&poolID, &poolMax, &poolAssignDate); err == nil && poolID > 0 {
			item.SkuPoolID = poolID
			if item.AssignDate == "" {
				item.AssignDate = poolAssignDate
			}
			if poolMax > 0 {
				maxCount = ClampJdMaxCount(poolMax)
			}
		}
	}

	var (
		rows *sql.Rows
		err  error
	)
	if item.SkuPoolID > 0 {
		if item.AssignDate != "" {
			rows, err = db.Query(
				`SELECT id, slot_index FROM jd_contents WHERE biz_type = ? AND (sku_pool_id = ? OR (sku_pool_id = 0 AND sku_id = ? AND assign_date = ?)) ORDER BY id ASC`,
				skuBizType, item.SkuPoolID, sku, item.AssignDate,
			)
		} else {
			rows, err = db.Query(
				`SELECT id, slot_index FROM jd_contents WHERE biz_type = ? AND sku_pool_id = ? ORDER BY id ASC`,
				skuBizType, item.SkuPoolID,
			)
		}
	} else if item.OrgID > 0 {
		rows, err = db.Query(`SELECT id, slot_index FROM jd_contents WHERE biz_type = ? AND sku_id = ? AND org_id = ? ORDER BY id ASC`, skuBizType, sku, item.OrgID)
	} else {
		rows, err = db.Query(`SELECT id, slot_index FROM jd_contents WHERE biz_type = ? AND sku_id = ? ORDER BY id ASC`, skuBizType, sku)
	}
	if err != nil {
		return err
	}
	defer rows.Close()

	usedCount := 0
	usedSlots := make(map[int]bool)
	for rows.Next() {
		var rid int64
		var sIdx int
		if sErr := rows.Scan(&rid, &sIdx); sErr != nil {
			continue
		}
		if excludeID > 0 && rid == excludeID {
			continue
		}
		usedCount++
		if sIdx >= 1 && sIdx <= 5 {
			usedSlots[sIdx] = true
		}
	}
	if usedCount >= maxCount {
		return fmt.Errorf("SKU「%s」在当前日期表最大可制作为 %d 篇图文，已达制作上限（SOP 规定单 SKU 最多 5 篇）", sku, maxCount)
	}
	if item.SlotIndex > maxCount {
		item.SlotIndex = maxCount
	}
	if item.SlotIndex <= 0 {
		for idx := 1; idx <= maxCount; idx++ {
			if !usedSlots[idx] {
				item.SlotIndex = idx
				break
			}
		}
		if item.SlotIndex <= 0 {
			item.SlotIndex = usedCount + 1
		}
	}
	return nil
}

func (s *Store) SaveJdContent(item model.JdContentItem) (int64, error) {
	now := time.Now().UnixMilli()
	if item.BizType != "graphic" && item.BizType != "video" {
		return 0, errors.New("无效的京东业务类型")
	}
	item.Title = strings.TrimSpace(item.Title)
	if item.BizType == "graphic" || item.BizType == "" {
		item.BodyText = StripJdGraphicLeadingIndent(item.BodyText)
	}
	if item.Title == "" {
		return 0, errors.New("内容标题不能为空")
	}
	item.SkuID = NormalizeJdSkuID(item.SkuID)

	if item.ID > 0 {
		existing, err := s.GetJdContent(item.ID)
		if err != nil || existing == nil || existing.BizType != item.BizType {
			return 0, errors.New("待编辑的京东内容不存在")
		}
		if (item.BizType == "graphic" || item.BizType == "video") && strings.TrimSpace(item.SkuID) != "" {
			if !strings.EqualFold(existing.SkuID, item.SkuID) || item.SlotIndex == 0 {
				if item.SlotIndex == 0 {
					item.SlotIndex = existing.SlotIndex
				}
				if err := resolveJdSkuMaxAndSlot(s.db, &item, item.ID); err != nil {
					return 0, err
				}
			}
		}
		if item.CatL1 == "" {
			item.CatL1 = existing.CatL1
		}
		if item.CatL2 == "" {
			item.CatL2 = existing.CatL2
		}
		if item.CatL3 == "" {
			item.CatL3 = existing.CatL3
		}
		if item.SkuPoolID <= 0 {
			item.SkuPoolID = existing.SkuPoolID
		}
		if item.AssignDate == "" {
			item.AssignDate = existing.AssignDate
		}
		auditStatus := strings.TrimSpace(item.AuditStatus)
		publishedOnline := item.PublishedOnline
		if auditStatus == "" {
			auditStatus = existing.AuditStatus
			if auditStatus == "" {
				auditStatus = "pending"
			}
			publishedOnline = existing.PublishedOnline
		} else if auditStatus != "approved" {
			publishedOnline = false
		}
		_, err = s.db.Exec(`
			UPDATE jd_contents
			SET sku_id = ?, product_name = ?, product_url = ?, category = ?, channel = ?,
			    title = ?, body_text = ?, duration_sec = ?, aspect_ratio = ?,
			    audit_status = ?, published_online = ?,
			    online_content_id = ?, slot_index = ?, direction_tag = ?,
			    cat_l1 = ?, cat_l2 = ?, cat_l3 = ?, sku_pool_id = ?, assign_date = ?, updated_at = ?
			WHERE id = ? AND biz_type = ?`,
			strings.TrimSpace(item.SkuID),
			strings.TrimSpace(item.ProductName),
			strings.TrimSpace(item.ProductURL),
			strings.TrimSpace(item.Category),
			strings.TrimSpace(item.Channel),
			item.Title,
			item.BodyText,
			item.DurationSec,
			strings.TrimSpace(item.AspectRatio),
			auditStatus,
			boolToInt(publishedOnline),
			strings.TrimSpace(item.OnlineContentID),
			item.SlotIndex,
			strings.TrimSpace(item.DirectionTag),
			strings.TrimSpace(item.CatL1),
			strings.TrimSpace(item.CatL2),
			strings.TrimSpace(item.CatL3),
			item.SkuPoolID,
			strings.TrimSpace(item.AssignDate),
			now,
			item.ID,
			item.BizType,
		)
		return item.ID, err
	}

	if item.AuditStatus == "" {
		item.AuditStatus = "pending"
	}
	return insertJdContent(s.db, item, now)
}

func insertJdContent(db deliveryDB, item model.JdContentItem, now int64) (int64, error) {
	if err := resolveJdSkuMaxAndSlot(db, &item, 0); err != nil {
		return 0, err
	}
	if strings.TrimSpace(item.ItemCode) == "" {
		code, err := generateJdItemCode(db, item.BizType)
		if err != nil {
			return 0, err
		}
		item.ItemCode = code
	}
	mediaBytes, err := json.Marshal(item.MediaFiles)
	if err != nil {
		return 0, err
	}
	if len(item.MediaFiles) == 0 {
		mediaBytes = []byte("[]")
	}
	createdAt := now
	if item.CreatedAt > 0 {
		createdAt = item.CreatedAt
	}
	auditNote := strings.TrimSpace(item.AuditNote)
	insert := func() (int64, error) {
		return db.InsertReturningID(`
		INSERT INTO jd_contents (
			biz_type, item_code, sku_id, product_name, product_url, category, channel,
			title, body_text, cover_url, media_files_json, media_count, total_size,
			duration_sec, aspect_ratio, uploader_id, uploader_name, org_id, org_name,
			audit_status, audit_note, auditor_name, audited_at,
			published_online, online_content_id, created_at, updated_at,
			slot_index, direction_tag, quality_grade, cat_l1, cat_l2, cat_l3,
			sku_pool_id, assign_date
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(item_code) DO NOTHING`,
			item.BizType,
			strings.TrimSpace(item.ItemCode),
			strings.TrimSpace(item.SkuID),
			strings.TrimSpace(item.ProductName),
			strings.TrimSpace(item.ProductURL),
			strings.TrimSpace(item.Category),
			strings.TrimSpace(item.Channel),
			item.Title,
			item.BodyText,
			item.CoverURL,
			string(mediaBytes),
			len(item.MediaFiles),
			item.TotalSize,
			item.DurationSec,
			strings.TrimSpace(item.AspectRatio),
			item.UploaderID,
			strings.TrimSpace(item.UploaderName),
			item.OrgID,
			strings.TrimSpace(item.OrgName),
			item.AuditStatus,
			auditNote,
			boolToInt(item.PublishedOnline),
			strings.TrimSpace(item.OnlineContentID),
			createdAt,
			now,
			item.SlotIndex,
			strings.TrimSpace(item.DirectionTag),
			strings.TrimSpace(item.QualityGrade),
			strings.TrimSpace(item.CatL1),
			strings.TrimSpace(item.CatL2),
			strings.TrimSpace(item.CatL3),
			item.SkuPoolID,
			strings.TrimSpace(item.AssignDate),
		)
	}
	id, err := insert()
	if errors.Is(err, sql.ErrNoRows) {
		item.ItemCode += "-" + uuid.NewString()
		return insert()
	}
	return id, err
}

func (s *Store) UpdateJdMediaFiles(id int64, coverURL string, files []model.JdMediaFile) error {
	return updateJdMediaFiles(s.db, id, coverURL, files)
}

func updateJdMediaFiles(db deliveryDB, id int64, coverURL string, files []model.JdMediaFile) error {
	var totalSize int64
	for i := range files {
		if strings.TrimSpace(files[i].URL) == "" {
			files[i].URL = fmt.Sprintf("/api/jd/files/%d/%s", id, files[i].StoredName)
		}
		totalSize += files[i].Size
	}
	if coverURL == "" && len(files) > 0 {
		for _, f := range files {
			if strings.HasPrefix(f.MimeType, "image/") {
				coverURL = f.URL
				break
			}
		}
	}
	mediaBytes, _ := json.Marshal(files)
	_, err := db.Exec(`
		UPDATE jd_contents
		SET cover_url = ?, media_files_json = ?, media_count = ?, total_size = ?, updated_at = ?
		WHERE id = ?`,
		coverURL, string(mediaBytes), len(files), totalSize, time.Now().UnixMilli(), id,
	)
	return err
}

func (s *Store) AuditJdContents(bizType string, ids []int64, status, note, auditorName string) (int, error) {
	return s.AuditJdContentsWithGrade(bizType, ids, status, "", note, auditorName)
}

func (s *Store) AuditJdContentsWithGrade(bizType string, ids []int64, status, qualityGrade, note, auditorName string) (int, error) {
	qualityGrade = strings.TrimSpace(strings.ToLower(qualityGrade))
	if qualityGrade != "" {
		switch qualityGrade {
		case "excellent", "normal":
			status = "approved"
		case "low_quality", "rejected":
			status = "rejected"
		default:
			return 0, errors.New("无效的质检档位")
		}
	}
	if status != "approved" && status != "rejected" && status != "pending" {
		return 0, errors.New("无效的质检状态")
	}
	if status == "pending" {
		qualityGrade = ""
	} else if qualityGrade == "" {
		if status == "approved" {
			qualityGrade = "normal"
		} else {
			qualityGrade = "rejected"
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	now := time.Now().UnixMilli()
	placeholders := make([]string, 0, len(ids))
	args := []interface{}{status, qualityGrade, strings.TrimSpace(note), strings.TrimSpace(auditorName), now, now, bizType}
	// 若质检驳回，同时取消外投上线标记
	onlinePatch := ""
	if status == "rejected" {
		onlinePatch = ", published_online = 0"
	}
	for _, id := range ids {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		UPDATE jd_contents
		SET audit_status = ?, quality_grade = ?, audit_note = ?, auditor_name = ?, audited_at = ?, updated_at = ?%s
		WHERE biz_type = ? AND id IN (%s)`,
		onlinePatch, strings.Join(placeholders, ","),
	)
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

func (s *Store) SetJdContentOnline(id int64, bizType string, online bool, onlineContentID string) error {
	existing, err := s.GetJdContent(id)
	if err != nil || existing == nil || existing.BizType != bizType {
		return errors.New("内容记录不存在")
	}
	if online && existing.AuditStatus != "approved" {
		return errors.New("仅质检通过的内容允许标记为京东外投上线")
	}
	cid := strings.TrimSpace(onlineContentID)
	if cid == "" {
		cid = existing.OnlineContentID
	}
	_, err = s.db.Exec(`
		UPDATE jd_contents
		SET published_online = ?, online_content_id = ?, updated_at = ?
		WHERE id = ? AND biz_type = ?`,
		boolToInt(online), cid, time.Now().UnixMilli(), id, bizType,
	)
	return err
}

// ResetJdContentPending 将被外部供应商编辑或重提的内容重置为待审核并取消外投上线标记。
func (s *Store) ResetJdContentPending(id int64, bizType string) error {
	_, err := s.db.Exec(
		`UPDATE jd_contents SET audit_status = 'pending', published_online = 0, updated_at = ? WHERE id = ? AND biz_type = ?`,
		time.Now().UnixMilli(), id, bizType,
	)
	return err
}

// ListRecentJdCategoryCopyPeers 查询同三级类目下近期其他 SKU 已生成的内容，用于跨 SKU 软性避让标题与首句同质化。
func (s *Store) ListRecentJdCategoryCopyPeers(bizType, catL3 string, excludeSkuPoolID int64, excludeSkuID string, limit int) ([]model.JdContentItem, error) {
	catL3 = strings.TrimSpace(catL3)
	if s == nil || s.db == nil || catL3 == "" || limit <= 0 {
		return nil, nil
	}
	fetchLimit := limit * 4
	if fetchLimit < 24 {
		fetchLimit = 24
	}
	rows, err := s.db.Query(
		`SELECT `+jdCols+` FROM jd_contents WHERE biz_type = ? AND cat_l3 = ? ORDER BY id DESC LIMIT ?`,
		bizType, catL3, fetchLimit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	normExcludeSku := strings.TrimSpace(excludeSkuID)
	seenSku := make(map[string]struct{}, limit)
	out := make([]model.JdContentItem, 0, limit)
	for rows.Next() {
		item, sErr := scanJdContent(rows)
		if sErr != nil {
			return nil, sErr
		}
		if excludeSkuPoolID > 0 && item.SkuPoolID > 0 && item.SkuPoolID == excludeSkuPoolID {
			continue
		}
		if normExcludeSku != "" && strings.EqualFold(strings.TrimSpace(item.SkuID), normExcludeSku) {
			continue
		}
		skuKey := ""
		if item.SkuPoolID > 0 {
			skuKey = "pool:" + strconv.FormatInt(item.SkuPoolID, 10)
		} else if strings.TrimSpace(item.SkuID) != "" {
			skuKey = "sku:" + strings.ToLower(strings.TrimSpace(item.SkuID))
		} else {
			skuKey = "id:" + strconv.FormatInt(item.ID, 10)
		}
		if _, dup := seenSku[skuKey]; dup {
			continue
		}
		seenSku[skuKey] = struct{}{}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// removeJdContentUploadDir 安全清理 uploads/jd/<id> 磁盘目录，严格校验正整数 ID 与路径边界。
func (s *Store) removeJdContentUploadDir(id int64) {
	if s == nil || id <= 0 {
		return
	}
	cleanDataDir := filepath.Clean(strings.TrimSpace(s.dataDir))
	if cleanDataDir == "" || cleanDataDir == "." || cleanDataDir == string(filepath.Separator) {
		return
	}
	if filepath.Base(cleanDataDir) != "uploads" {
		return
	}
	jdRoot := filepath.Clean(filepath.Join(cleanDataDir, "jd"))
	idStr := strconv.FormatInt(id, 10)
	itemDir := filepath.Clean(filepath.Join(jdRoot, idStr))
	if filepath.Base(itemDir) != idStr {
		return
	}
	if !strings.HasPrefix(itemDir, jdRoot+string(filepath.Separator)) {
		return
	}
	_ = os.RemoveAll(itemDir)
}

// CountJdContentURLRefs 统计除 excludeID 外仍有其他 jd_contents 引用该媒体或封面 URL 的次数。
func (s *Store) CountJdContentURLRefs(excludeID int64, rawURL string) (int, error) {
	cleanURL := strings.TrimSpace(rawURL)
	if cleanURL == "" || s == nil || s.db == nil {
		return 0, nil
	}
	likeURL := "%" + cleanURL + "%"
	rows, err := s.db.Query(
		`SELECT cover_url, COALESCE(media_files_json, '[]') FROM jd_contents WHERE id <> ? AND (cover_url = ? OR media_files_json LIKE ?)`,
		excludeID, cleanURL, likeURL,
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	cnt := 0
	for rows.Next() {
		var cover, mediaRaw string
		if rows.Scan(&cover, &mediaRaw) != nil {
			continue
		}
		if strings.TrimSpace(cover) == cleanURL {
			cnt++
			continue
		}
		var mfs []model.JdMediaFile
		if json.Unmarshal([]byte(mediaRaw), &mfs) == nil {
			for _, mf := range mfs {
				if strings.TrimSpace(mf.URL) == cleanURL {
					cnt++
					break
				}
			}
		}
	}
	return cnt, nil
}

func (s *Store) DeleteJdContent(id int64, bizType string) error {
	if id <= 0 {
		return errors.New("无效的内容 ID")
	}
	existing, err := s.GetJdContent(id)
	if err != nil || existing == nil || existing.BizType != bizType {
		return errors.New("待删除的内容不存在")
	}
	if _, err := s.db.Exec(`DELETE FROM jd_contents WHERE id = ? AND biz_type = ?`, id, bizType); err != nil {
		return err
	}
	s.removeJdContentUploadDir(id)
	return nil
}

// DeleteJdContents 批量删除指定京东内容记录并安全清理对应的 uploads/jd/<id> 磁盘目录。
func (s *Store) DeleteJdContents(ids []int64, bizType string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	seen := make(map[int64]struct{}, len(ids))
	validIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		existing, err := s.GetJdContent(id)
		if err != nil || existing == nil || existing.BizType != bizType {
			continue
		}
		validIDs = append(validIDs, id)
	}
	if len(validIDs) == 0 {
		return 0, nil
	}
	placeholders := make([]string, 0, len(validIDs))
	args := make([]any, 0, len(validIDs)+1)
	args = append(args, bizType)
	for _, id := range validIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	res, err := s.db.Exec(
		fmt.Sprintf(`DELETE FROM jd_contents WHERE biz_type = ? AND id IN (%s)`, strings.Join(placeholders, ",")),
		args...,
	)
	if err != nil {
		return 0, err
	}
	for _, id := range validIDs {
		s.removeJdContentUploadDir(id)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

// BackupAndPurgeJdGraphicContents 在线备份当前数据库（SQLite 使用 VACUUM INTO 原子快照，Postgres 导出 JSON 备份）后清空全部京东图文成片记录及本地目录。
func (s *Store) BackupAndPurgeJdGraphicContents() (backupPath string, deleted int64, err error) {
	ts := time.Now().Format("20060102-150405")
	if !s.isPostgres() && strings.TrimSpace(s.dbPath) != "" {
		rawBackupPath := filepath.Join(filepath.Dir(s.dbPath), fmt.Sprintf("%s.bak.%s.db", filepath.Base(s.dbPath), ts))
		if _, bErr := s.db.Exec(`VACUUM INTO ?`, rawBackupPath); bErr != nil {
			return "", 0, fmt.Errorf("在线备份 SQLite 数据库失败: %w", bErr)
		}
		if gzPath, cErr := CompressAndRotateSQLiteBackup(rawBackupPath, filepath.Base(s.dbPath), 2); cErr == nil && gzPath != "" {
			backupPath = gzPath
		} else {
			backupPath = rawBackupPath
		}
	} else {
		items, lErr := s.ListJdContents("graphic", "", "", "", "", 0)
		if lErr != nil {
			return "", 0, fmt.Errorf("导出 jd_contents 备份失败: %w", lErr)
		}
		backupDir := filepath.Join(s.dataDir, "backups")
		if mErr := os.MkdirAll(backupDir, 0o755); mErr != nil {
			return "", 0, mErr
		}
		backupPath = filepath.Join(backupDir, fmt.Sprintf("jd_graphic_contents.bak.%s.json", ts))
		payload, _ := json.MarshalIndent(items, "", "  ")
		if wErr := os.WriteFile(backupPath, payload, 0o644); wErr != nil {
			return "", 0, wErr
		}
	}

	var ids []int64
	rows, qErr := s.db.Query(`SELECT id FROM jd_contents WHERE biz_type = 'graphic'`)
	if qErr == nil {
		for rows.Next() {
			var rid int64
			if rows.Scan(&rid) == nil && rid > 0 {
				ids = append(ids, rid)
			}
		}
		_ = rows.Close()
	}

	res, dErr := s.db.Exec(`DELETE FROM jd_contents WHERE biz_type = 'graphic'`)
	if dErr != nil {
		return backupPath, 0, dErr
	}
	deleted, _ = res.RowsAffected()
	_, _ = s.db.Exec(`DELETE FROM jd_visual_asset_usage_events`)

	for _, id := range ids {
		s.removeJdContentUploadDir(id)
	}
	s.InvalidateStatsCache()
	return backupPath, deleted, nil
}

// CompressAndRotateSQLiteBackup 将刚生成的 SQLite 备份流式压缩为 .db.gz 并校验可读性，随后仅保留最新 keepCount 份归档。
func CompressAndRotateSQLiteBackup(rawBackupPath, dbBaseName string, keepCount int) (string, error) {
	in, err := os.Open(rawBackupPath)
	if err != nil {
		return "", err
	}
	gzPath := rawBackupPath + ".gz"
	tmpGz := gzPath + ".tmp"
	out, err := os.OpenFile(tmpGz, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		_ = in.Close()
		return "", err
	}
	gw := gzip.NewWriter(out)
	if _, err := io.Copy(gw, in); err != nil {
		_ = gw.Close()
		_ = out.Close()
		_ = in.Close()
		_ = os.Remove(tmpGz)
		return "", err
	}
	_ = in.Close()
	if err := gw.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpGz)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpGz)
		return "", err
	}
	// 校验 gzip CRC 完整性
	vr, vErr := os.Open(tmpGz)
	if vErr != nil {
		_ = os.Remove(tmpGz)
		return "", vErr
	}
	gr, gErr := gzip.NewReader(vr)
	if gErr != nil {
		_ = vr.Close()
		_ = os.Remove(tmpGz)
		return "", gErr
	}
	_, copyErr := io.Copy(io.Discard, gr)
	closeErr := gr.Close()
	_ = vr.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpGz)
		return "", fmt.Errorf("校验压缩备份失败: %v / %v", copyErr, closeErr)
	}
	if err := os.Rename(tmpGz, gzPath); err != nil {
		_ = os.Remove(tmpGz)
		return "", err
	}
	_ = os.Remove(rawBackupPath)
	_ = os.Remove(rawBackupPath + "-shm")
	_ = os.Remove(rawBackupPath + "-wal")

	if keepCount > 0 && strings.TrimSpace(dbBaseName) != "" {
		dir := filepath.Dir(gzPath)
		entries, rErr := os.ReadDir(dir)
		if rErr == nil {
			type bakFile struct {
				path    string
				modTime int64
			}
			var list []bakFile
			prefix := dbBaseName + ".bak."
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				name := ent.Name()
				if strings.HasPrefix(name, prefix) && (strings.HasSuffix(name, ".db") || strings.HasSuffix(name, ".db.gz")) {
					info, iErr := ent.Info()
					if iErr == nil {
						list = append(list, bakFile{path: filepath.Join(dir, name), modTime: info.ModTime().UnixNano()})
					}
				}
			}
			sort.Slice(list, func(i, j int) bool {
				if list[i].modTime != list[j].modTime {
					return list[i].modTime > list[j].modTime
				}
				return list[i].path > list[j].path
			})
			for i := keepCount; i < len(list); i++ {
				_ = os.Remove(list[i].path)
				_ = os.Remove(list[i].path + "-shm")
				_ = os.Remove(list[i].path + "-wal")
			}
		}
	}
	return gzPath, nil
}

// StripJdGraphicLeadingIndent 剥离种草正文自然段首的半角/全角缩进空格（如历史 \u3000\u3000），
// 保持顶格左对齐，同时完整保留人工调整的换行与至多单个段落空行。
func StripJdGraphicLeadingIndent(raw string) string {
	unescaped := strings.ReplaceAll(strings.ReplaceAll(raw, `\r\n`, "\n"), `\n`, "\n")
	normalized := strings.ReplaceAll(strings.ReplaceAll(unescaped, "\r\n", "\n"), "\r", "\n")
	normalized = strings.Trim(normalized, " \t　\n")
	if normalized == "" {
		return ""
	}
	lines := strings.Split(normalized, "\n")
	out := make([]string, 0, len(lines))
	blankStreak := 0
	for _, ln := range lines {
		cleaned := strings.Trim(ln, " \t　")
		if cleaned == "" {
			blankStreak++
			if blankStreak <= 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blankStreak = 0
		out = append(out, cleaned)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}
