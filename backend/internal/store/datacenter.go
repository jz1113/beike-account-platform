package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// ==================== 数据中心（中台：真实文件级存储） ====================

func scanCenterSkill(scanner interface{ Scan(dest ...any) error }) (model.CenterSkill, error) {
	var sk model.CenterSkill
	var filesJSON string
	var en int
	err := scanner.Scan(
		&sk.ID, &sk.SkillCode, &sk.Name, &sk.BizScope, &sk.Version,
		&sk.Description, &sk.PromptContent, &sk.StorageDir, &filesJSON,
		&sk.FileCount, &sk.TotalSize, &en, &sk.UpdatedBy, &sk.UpdatedAt,
	)
	sk.Enabled = en == 1
	_ = json.Unmarshal([]byte(filesJSON), &sk.Files)
	if sk.Files == nil {
		sk.Files = []model.SkillFileEntry{}
	}
	return sk, err
}

const skillCols = `id, skill_code, name, biz_scope, version, description, prompt_content, storage_dir, files_json, file_count, total_size, enabled, updated_by, updated_at`

func (s *Store) ListCenterSkills() ([]model.CenterSkill, error) {
	rows, err := s.db.Query(`SELECT ` + skillCols + ` FROM center_skills ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.CenterSkill, 0)
	for rows.Next() {
		sk, err := scanCenterSkill(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, sk)
	}
	return list, nil
}

func (s *Store) GetCenterSkill(id int64) (*model.CenterSkill, error) {
	row := s.db.QueryRow(`SELECT `+skillCols+` FROM center_skills WHERE id = ?`, id)
	sk, err := scanCenterSkill(row)
	if err != nil {
		return nil, err
	}
	return &sk, nil
}

func (s *Store) GetCenterSkillByCode(code string) (*model.CenterSkill, error) {
	row := s.db.QueryRow(`SELECT `+skillCols+` FROM center_skills WHERE skill_code = ?`, strings.TrimSpace(code))
	sk, err := scanCenterSkill(row)
	if err != nil {
		return nil, err
	}
	return &sk, nil
}

func (s *Store) SaveCenterSkill(sk model.CenterSkill) (int64, error) {
	now := time.Now().UnixMilli()
	if sk.Files == nil {
		sk.Files = []model.SkillFileEntry{}
	}
	fb, _ := json.Marshal(sk.Files)
	sk.FileCount = len(sk.Files)
	var total int64
	for _, f := range sk.Files {
		total += f.Size
	}
	sk.TotalSize = total

	if sk.ID > 0 {
		_, err := s.db.Exec(`
			UPDATE center_skills
			SET skill_code = ?, name = ?, biz_scope = ?, version = ?, description = ?, prompt_content = ?,
			    storage_dir = CASE WHEN ? <> '' THEN ? ELSE storage_dir END,
			    files_json = CASE WHEN ? > 0 THEN ? ELSE files_json END,
			    file_count = CASE WHEN ? > 0 THEN ? ELSE file_count END,
			    total_size = CASE WHEN ? > 0 THEN ? ELSE total_size END,
			    enabled = ?, updated_by = ?, updated_at = ?
			WHERE id = ?`,
			sk.SkillCode, sk.Name, sk.BizScope, sk.Version, sk.Description, sk.PromptContent,
			sk.StorageDir, sk.StorageDir,
			sk.FileCount, string(fb),
			sk.FileCount, sk.FileCount,
			sk.FileCount, sk.TotalSize,
			boolToInt(sk.Enabled), sk.UpdatedBy, now, sk.ID,
		)
		return sk.ID, err
	}
	res, err := s.db.Exec(`
		INSERT INTO center_skills (skill_code, name, biz_scope, version, description, prompt_content, storage_dir, files_json, file_count, total_size, enabled, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sk.SkillCode, sk.Name, sk.BizScope, sk.Version, sk.Description, sk.PromptContent,
		sk.StorageDir, string(fb), sk.FileCount, sk.TotalSize, boolToInt(sk.Enabled), sk.UpdatedBy, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteCenterSkill(id int64) error {
	existing, _ := s.GetCenterSkill(id)
	if _, err := s.db.Exec(`DELETE FROM center_skills WHERE id = ?`, id); err != nil {
		return err
	}
	if existing != nil && existing.StorageDir != "" && strings.HasPrefix(existing.StorageDir, s.dataDir) {
		_ = os.RemoveAll(existing.StorageDir)
	}
	return nil
}

const matCols = `id, title, biz_scope, category, tags, summary, content, file_name, file_path, mime_type, file_size, file_sha256, updated_by, updated_at`

func scanCenterMaterial(scanner interface{ Scan(dest ...any) error }) (model.CenterMaterial, error) {
	var m model.CenterMaterial
	err := scanner.Scan(
		&m.ID, &m.Title, &m.BizScope, &m.Category, &m.Tags, &m.Summary, &m.Content,
		&m.FileName, &m.FilePath, &m.MimeType, &m.FileSize, &m.FileSha256, &m.UpdatedBy, &m.UpdatedAt,
	)
	return m, err
}

func (s *Store) ListCenterMaterials() ([]model.CenterMaterial, error) {
	rows, err := s.db.Query(`SELECT ` + matCols + ` FROM center_materials ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.CenterMaterial, 0)
	for rows.Next() {
		m, err := scanCenterMaterial(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

func (s *Store) GetCenterMaterial(id int64) (*model.CenterMaterial, error) {
	row := s.db.QueryRow(`SELECT `+matCols+` FROM center_materials WHERE id = ?`, id)
	m, err := scanCenterMaterial(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Store) SaveCenterMaterial(m model.CenterMaterial) (int64, error) {
	now := time.Now().UnixMilli()
	if m.ID > 0 {
		existing, _ := s.GetCenterMaterial(m.ID)
		if m.FilePath != "" && existing != nil && existing.FilePath != "" && existing.FilePath != m.FilePath && strings.HasPrefix(existing.FilePath, s.dataDir) {
			_ = os.Remove(existing.FilePath)
		}
		_, err := s.db.Exec(`
			UPDATE center_materials
			SET title = ?, biz_scope = ?, category = ?, tags = ?, summary = ?, content = ?,
			    file_name = CASE WHEN ? <> '' THEN ? ELSE file_name END,
			    file_path = CASE WHEN ? <> '' THEN ? ELSE file_path END,
			    mime_type = CASE WHEN ? <> '' THEN ? ELSE mime_type END,
			    file_size = CASE WHEN ? > 0 THEN ? ELSE file_size END,
			    file_sha256 = CASE WHEN ? <> '' THEN ? ELSE file_sha256 END,
			    updated_by = ?, updated_at = ?
			WHERE id = ?`,
			m.Title, m.BizScope, m.Category, m.Tags, m.Summary, m.Content,
			m.FileName, m.FileName,
			m.FilePath, m.FilePath,
			m.MimeType, m.MimeType,
			m.FileSize, m.FileSize,
			m.FileSha256, m.FileSha256,
			m.UpdatedBy, now, m.ID,
		)
		return m.ID, err
	}
	res, err := s.db.Exec(`
		INSERT INTO center_materials (title, biz_scope, category, tags, summary, content, file_name, file_path, mime_type, file_size, file_sha256, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Title, m.BizScope, m.Category, m.Tags, m.Summary, m.Content,
		m.FileName, m.FilePath, m.MimeType, m.FileSize, m.FileSha256, m.UpdatedBy, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteCenterMaterial(id int64) error {
	existing, _ := s.GetCenterMaterial(id)
	if _, err := s.db.Exec(`DELETE FROM center_materials WHERE id = ?`, id); err != nil {
		return err
	}
	if existing != nil && existing.FilePath != "" && strings.HasPrefix(existing.FilePath, s.dataDir) {
		_ = os.Remove(existing.FilePath)
	}
	return nil
}

// ==================== 技术中心（API 密钥仓） ====================

func (s *Store) ListTechApiKeys() ([]model.TechApiKey, error) {
	rows, err := s.db.Query(`SELECT id, channel, name, endpoint, app_key, app_secret, extra_config, enabled, remark, updated_at FROM tech_api_keys ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.TechApiKey, 0)
	for rows.Next() {
		var k model.TechApiKey
		var en int
		if err := rows.Scan(&k.ID, &k.Channel, &k.Name, &k.Endpoint, &k.AppKey, &k.AppSecret, &k.ExtraConfig, &en, &k.Remark, &k.UpdatedAt); err != nil {
			return nil, err
		}
		k.Enabled = en == 1
		list = append(list, k)
	}
	return list, nil
}

func (s *Store) SaveTechApiKey(k model.TechApiKey) error {
	now := time.Now().UnixMilli()
	if k.ID > 0 {
		_, err := s.db.Exec(`
			UPDATE tech_api_keys SET channel = ?, name = ?, endpoint = ?, app_key = ?, app_secret = ?, extra_config = ?, enabled = ?, remark = ?, updated_at = ?
			WHERE id = ?`,
			k.Channel, k.Name, k.Endpoint, k.AppKey, k.AppSecret, k.ExtraConfig, boolToInt(k.Enabled), k.Remark, now, k.ID,
		)
		return err
	}
	_, err := s.db.Exec(`
		INSERT INTO tech_api_keys (channel, name, endpoint, app_key, app_secret, extra_config, enabled, remark, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.Channel, k.Name, k.Endpoint, k.AppKey, k.AppSecret, k.ExtraConfig, boolToInt(k.Enabled), k.Remark, now,
	)
	return err
}

func (s *Store) DeleteTechApiKey(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tech_api_keys WHERE id = ?`, id)
	return err
}

// ==================== 工作台按部门与机构隔离统计 ====================

func (s *Store) GetScopedDashboardStats(viewerRole, viewerBizLine string, allowedProjects []string, viewerOrgID int64) (model.DashboardStats, error) {
	isAdmin := viewerRole == "admin"
	hasProj := func(key string) bool {
		if isAdmin {
			return true
		}
		for _, p := range allowedProjects {
			if p == key {
				return true
			}
		}
		return viewerBizLine == key || (key == "quark_account" && viewerBizLine == "quark_supplier")
	}
	stats := model.DashboardStats{
		ViewerBizLine:       viewerBizLine,
		Cate1Counts:         map[string]int{"男频": 0, "女频": 0, "出版": 0},
		RecentLogs:          []model.PullLog{},
		RecentBooks:         []model.Book{},
		RecentQuarkAccounts: []model.QuarkAccount{},
		RecentQuark:         []model.QuarkAuthItem{},
		RecentJdGraphic:     []model.JdContentItem{},
		RecentJdVideo:       []model.JdContentItem{},
	}

	if hasProj("meituan_novel") {
		scopedOrg := int64(0)
		if !isAdmin && viewerOrgID > 1 {
			scopedOrg = viewerOrgID
		}
		books, _ := s.ListBooksScoped(false, scopedOrg)
		stats.TotalBooks = len(books)
		for _, b := range books {
			if b.PublishedToMeituan {
				stats.PublishedBooks++
			}
			if b.AuditStatus == "pending" {
				stats.MeituanPendingAudit++
			}
			if b.IsPaid {
				stats.PaidBooks++
			}
			if b.BookStatus == 1 {
				stats.SerialBooks++
			} else if b.BookStatus == 3 {
				stats.FinishedBooks++
			}
			stats.TotalWords += b.WordCount
			stats.TotalChapters += b.ChapterCount
			stats.Cate1Counts[b.Cate1Name]++
		}
		if len(books) > 6 {
			stats.RecentBooks = books[:6]
		} else {
			stats.RecentBooks = books
		}
	}

	if hasProj("quark_account") {
		orgScope := int64(0)
		if viewerBizLine == "quark_supplier" {
			if viewerOrgID > 1 {
				orgScope = viewerOrgID
			} else {
				orgScope = -1
			}
		} else if !isAdmin && viewerOrgID > 1 {
			orgScope = viewerOrgID
		}
		accSum, _ := s.GetQuarkAccountSummary(orgScope)
		stats.QuarkAccountTotal = accSum.Total
		stats.QuarkAccountPending = accSum.PendingReview
		stats.QuarkAccountExported = accSum.Exported
		accs, _, _ := s.ListQuarkAccounts(QuarkAccountFilter{OrgID: orgScope, Limit: 6})
		stats.RecentQuarkAccounts = accs

		qkSum, _ := s.GetQuarkSummaryScoped(orgScope)
		stats.QuarkTotal = qkSum.Total
		stats.QuarkAuthSuccess = qkSum.AuthSuccess
		stats.QuarkHighValue = qkSum.HighValueCount
		stats.QuarkPendingAudit = qkSum.PendingAuditCount
		qkList, _, _ := s.ListQuarkAuthsPaged(QuarkAuthFilter{
			OrgID:        orgScope,
			SupplierOnly: orgScope != 0,
			SourceFilter: func() string { if orgScope == 0 { return "SUPPLIER" }; return "" }(),
			Page:         1,
			Limit:        6,
		})
		stats.RecentQuark = qkList
	}

	if hasProj("jd_graphic") {
		scopedOrg := int64(0)
		if !isAdmin && viewerOrgID > 1 {
			scopedOrg = viewerOrgID
		}
		gSum, _ := s.GetJdSummaryScoped("graphic", scopedOrg)
		stats.JdGraphicTotal = gSum.Total
		stats.JdGraphicPendingAudit = gSum.Pending
		stats.JdGraphicApproved = gSum.Approved
		stats.JdGraphicOnline = gSum.Online
		gList, _ := s.ListJdContentsScoped("graphic", "", "", "", "", scopedOrg, 6)
		stats.RecentJdGraphic = gList
	}

	if hasProj("jd_video") {
		scopedOrg := int64(0)
		if !isAdmin && viewerOrgID > 1 {
			scopedOrg = viewerOrgID
		}
		vSum, _ := s.GetJdSummaryScoped("video", scopedOrg)
		stats.JdVideoTotal = vSum.Total
		stats.JdVideoPendingAudit = vSum.Pending
		stats.JdVideoApproved = vSum.Approved
		stats.JdVideoOnline = vSum.Online
		vList, _ := s.ListJdContentsScoped("video", "", "", "", "", scopedOrg, 6)
		stats.RecentJdVideo = vList
	}

	if isAdmin {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM center_skills`).Scan(&stats.SkillCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM center_materials`).Scan(&stats.MaterialCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM tech_api_keys`).Scan(&stats.TechKeyCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&stats.UserCount)

		var totalPulls, validPulls int
		var avgDur sql.NullFloat64
		_ = s.db.QueryRow(`
			SELECT COUNT(*),
			       COALESCE(SUM(CASE WHEN sign_valid = 1 AND status_code = 200 THEN 1 ELSE 0 END), 0),
			       AVG(duration_ms)
			FROM pull_logs`).Scan(&totalPulls, &validPulls, &avgDur)
		stats.TotalPullCount = totalPulls
		if totalPulls > 0 {
			stats.SuccessPullRate = float64(validPulls) * 100.0 / float64(totalPulls)
		} else {
			stats.SuccessPullRate = 100.0
		}
		if avgDur.Valid {
			stats.AvgLatencyMs = avgDur.Float64
		}
		logs, _ := s.ListPullLogs(6)
		stats.RecentLogs = logs
	}

	return stats, nil
}
