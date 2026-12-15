package store

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"meituan-novel-backend/internal/model"
)

// ==================== AI效能中心（Skill技能 & AI数据库真实文件存储） ====================

var validAiProjectOrder = []string{"quark_account", "meituan_novel", "jd_graphic", "jd_video"}

var aiProjectLabelMap = map[string]string{
	"quark_account": "阿里 · 夸克引入",
	"meituan_novel": "美团 · 美团小说",
	"jd_graphic":    "京东 · 京东图文",
	"jd_video":      "京东 · 京东视频",
}

// NormalizeAiCenterScope 统一归一化「全局通用」与「指定子项目」作用域及可读标签
func NormalizeAiCenterScope(scopeType string, projectKeys []string, bizScope string) (string, []string, string) {
	seen := make(map[string]bool)
	cleaned := make([]string, 0, len(projectKeys))
	for _, raw := range projectKeys {
		k := strings.TrimSpace(raw)
		if _, ok := aiProjectLabelMap[k]; ok && !seen[k] {
			seen[k] = true
			cleaned = append(cleaned, k)
		}
	}
	if len(cleaned) == 0 && strings.TrimSpace(scopeType) != "global" {
		bs := strings.TrimSpace(bizScope)
		switch {
		case strings.Contains(bs, "夸克"):
			cleaned = append(cleaned, "quark_account")
		case strings.Contains(bs, "美团") || strings.Contains(bs, "小说"):
			cleaned = append(cleaned, "meituan_novel")
		case strings.Contains(bs, "图文"):
			cleaned = append(cleaned, "jd_graphic")
		case strings.Contains(bs, "视频"):
			cleaned = append(cleaned, "jd_video")
		}
	}
	st := strings.TrimSpace(scopeType)
	if st != "global" && st != "project" {
		if len(cleaned) > 0 {
			st = "project"
		} else {
			st = "global"
		}
	}
	if st == "global" || len(cleaned) == 0 {
		return "global", []string{}, "全局通用"
	}
	// 按标准业务序稳定排序
	ordered := make([]string, 0, len(cleaned))
	cleanSet := make(map[string]bool, len(cleaned))
	for _, k := range cleaned {
		cleanSet[k] = true
	}
	for _, k := range validAiProjectOrder {
		if cleanSet[k] {
			ordered = append(ordered, k)
		}
	}
	labels := make([]string, 0, len(ordered))
	for _, k := range ordered {
		labels = append(labels, aiProjectLabelMap[k])
	}
	return "project", ordered, strings.Join(labels, " / ")
}

func splitProjectKeysCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

var validAiCapabilityOrder = []string{"multimodal", "image", "video", "skill_agent", "ai_databank"}

var validAiCapabilitySet = map[string]bool{
	"multimodal":  true,
	"image":       true,
	"video":       true,
	"skill_agent": true,
	"ai_databank": true,
}

// NormalizeAiCapabilities 按标准序去重归一化 AI 能力枚举列表
func NormalizeAiCapabilities(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		k := strings.ToLower(strings.TrimSpace(item))
		if validAiCapabilitySet[k] {
			seen[k] = true
		}
	}
	out := make([]string, 0, len(seen))
	for _, k := range validAiCapabilityOrder {
		if seen[k] {
			out = append(out, k)
		}
	}
	return out
}

// InferSkillCapabilities 根据显式勾选或内置工具推断 Skill 所需 AI 能力标签
func InferSkillCapabilities(explicit []string, builtinTools []string) []string {
	caps := append([]string{}, explicit...)
	for _, bt := range builtinTools {
		switch bt {
		case "generate_image":
			caps = append(caps, "image")
		case "generate_video":
			caps = append(caps, "video")
		case "search_ai_database":
			caps = append(caps, "ai_databank")
		case "run_skill_script", "query_business_snapshot":
			caps = append(caps, "skill_agent")
		}
	}
	norm := NormalizeAiCapabilities(caps)
	if len(norm) == 0 {
		return []string{"multimodal"}
	}
	return norm
}

const skillCols = `id, skill_code, name, scope_type, project_keys, biz_scope, version, description, trigger_desc, auto_invoke, prompt_content, linked_material_ids, builtin_tools_json, capabilities_json, required_tools_json, env_status, env_dir, env_log, env_updated_at, storage_dir, files_json, file_count, total_size, enabled, updated_by, updated_at`

func scanCenterSkill(scanner interface{ Scan(dest ...any) error }) (model.CenterSkill, error) {
	var sk model.CenterSkill
	var projCSV, linkedJSON, builtinJSON, capsJSON, reqToolsJSON, filesJSON string
	var autoInv, en int
	err := scanner.Scan(
		&sk.ID, &sk.SkillCode, &sk.Name, &sk.ScopeType, &projCSV, &sk.BizScope,
		&sk.Version, &sk.Description, &sk.TriggerDesc, &autoInv, &sk.PromptContent,
		&linkedJSON, &builtinJSON, &capsJSON, &reqToolsJSON,
		&sk.EnvStatus, &sk.EnvDir, &sk.EnvLog, &sk.EnvUpdatedAt,
		&sk.StorageDir, &filesJSON, &sk.FileCount, &sk.TotalSize,
		&en, &sk.UpdatedBy, &sk.UpdatedAt,
	)
	sk.AutoInvoke = autoInv == 1
	sk.Enabled = en == 1
	sk.ScopeType, sk.ProjectKeys, sk.BizScope = NormalizeAiCenterScope(sk.ScopeType, splitProjectKeysCSV(projCSV), sk.BizScope)
	_ = json.Unmarshal([]byte(linkedJSON), &sk.LinkedMaterialIDs)
	if sk.LinkedMaterialIDs == nil {
		sk.LinkedMaterialIDs = []int64{}
	}
	_ = json.Unmarshal([]byte(builtinJSON), &sk.BuiltinTools)
	if sk.BuiltinTools == nil {
		sk.BuiltinTools = []string{}
	}
	var rawCaps []string
	_ = json.Unmarshal([]byte(capsJSON), &rawCaps)
	sk.Capabilities = InferSkillCapabilities(rawCaps, sk.BuiltinTools)
	_ = json.Unmarshal([]byte(reqToolsJSON), &sk.RequiredTools)
	if sk.RequiredTools == nil {
		sk.RequiredTools = []model.SkillToolSpec{}
	}
	_ = json.Unmarshal([]byte(filesJSON), &sk.Files)
	if sk.Files == nil {
		sk.Files = []model.SkillFileEntry{}
	}
	if sk.EnvStatus == "" {
		sk.EnvStatus = "none"
	}
	return sk, err
}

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

func (s *Store) SaveCenterSkill(sk model.CenterSkill) (int64, error) {
	now := time.Now().UnixMilli()
	sk.ScopeType, sk.ProjectKeys, sk.BizScope = NormalizeAiCenterScope(sk.ScopeType, sk.ProjectKeys, sk.BizScope)
	projCSV := strings.Join(sk.ProjectKeys, ",")
	if sk.LinkedMaterialIDs == nil {
		sk.LinkedMaterialIDs = []int64{}
	}
	if sk.BuiltinTools == nil {
		sk.BuiltinTools = []string{}
	}
	if sk.RequiredTools == nil {
		sk.RequiredTools = []model.SkillToolSpec{}
	}
	if sk.Files == nil {
		sk.Files = []model.SkillFileEntry{}
	}
	if sk.EnvStatus == "" {
		sk.EnvStatus = "none"
	}
	sk.Capabilities = InferSkillCapabilities(sk.Capabilities, sk.BuiltinTools)
	linkedB, _ := json.Marshal(sk.LinkedMaterialIDs)
	builtinB, _ := json.Marshal(sk.BuiltinTools)
	capsB, _ := json.Marshal(sk.Capabilities)
	reqToolsB, _ := json.Marshal(sk.RequiredTools)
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
			SET skill_code = ?, name = ?, scope_type = ?, project_keys = ?, biz_scope = ?, version = ?,
			    description = ?, trigger_desc = ?, auto_invoke = ?, prompt_content = ?,
			    linked_material_ids = ?, builtin_tools_json = ?, capabilities_json = ?, required_tools_json = ?,
			    storage_dir = CASE WHEN ? <> '' THEN ? ELSE storage_dir END,
			    files_json = CASE WHEN ? > 0 THEN ? ELSE files_json END,
			    file_count = CASE WHEN ? > 0 THEN ? ELSE file_count END,
			    total_size = CASE WHEN ? > 0 THEN ? ELSE total_size END,
			    enabled = ?, updated_by = ?, updated_at = ?
			WHERE id = ?`,
			sk.SkillCode, sk.Name, sk.ScopeType, projCSV, sk.BizScope, sk.Version,
			sk.Description, sk.TriggerDesc, boolToInt(sk.AutoInvoke), sk.PromptContent,
			string(linkedB), string(builtinB), string(capsB), string(reqToolsB),
			sk.StorageDir, sk.StorageDir,
			sk.FileCount, string(fb),
			sk.FileCount, sk.FileCount,
			sk.FileCount, sk.TotalSize,
			boolToInt(sk.Enabled), sk.UpdatedBy, now, sk.ID,
		)
		return sk.ID, err
	}
	return s.db.InsertReturningID(`
		INSERT INTO center_skills (
			skill_code, name, scope_type, project_keys, biz_scope, version,
			description, trigger_desc, auto_invoke, prompt_content,
			linked_material_ids, builtin_tools_json, capabilities_json, required_tools_json,
			env_status, env_dir, env_log, env_updated_at,
			storage_dir, files_json, file_count, total_size, enabled, updated_by, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sk.SkillCode, sk.Name, sk.ScopeType, projCSV, sk.BizScope, sk.Version,
		sk.Description, sk.TriggerDesc, boolToInt(sk.AutoInvoke), sk.PromptContent,
		string(linkedB), string(builtinB), string(capsB), string(reqToolsB),
		sk.EnvStatus, sk.EnvDir, sk.EnvLog, sk.EnvUpdatedAt,
		sk.StorageDir, string(fb), sk.FileCount, sk.TotalSize, boolToInt(sk.Enabled), sk.UpdatedBy, now,
	)
}

func (s *Store) UpdateCenterSkillEnv(id int64, envStatus, envDir, envLog string, requiredTools []model.SkillToolSpec) error {
	now := time.Now().UnixMilli()
	if requiredTools == nil {
		requiredTools = []model.SkillToolSpec{}
	}
	reqB, _ := json.Marshal(requiredTools)
	_, err := s.db.Exec(`
		UPDATE center_skills
		SET env_status = ?, env_dir = CASE WHEN ? <> '' THEN ? ELSE env_dir END,
		    env_log = ?, env_updated_at = ?, required_tools_json = ?
		WHERE id = ?`,
		envStatus, envDir, envDir, envLog, now, string(reqB), id,
	)
	return err
}

func (s *Store) DeleteCenterSkill(id int64) error {
	existing, _ := s.GetCenterSkill(id)
	if _, err := s.db.Exec(`DELETE FROM center_skills WHERE id = ?`, id); err != nil {
		return err
	}
	if existing != nil {
		if existing.StorageDir != "" && strings.HasPrefix(existing.StorageDir, s.dataDir) {
			_ = os.RemoveAll(existing.StorageDir)
		}
		if existing.EnvDir != "" && strings.HasPrefix(existing.EnvDir, s.dataDir) {
			_ = os.RemoveAll(existing.EnvDir)
		}
	}
	return nil
}

const disabledBuiltinSkillsRuleKey = "platform_disabled_builtin_skills"

type disabledBuiltinSkillsDoc struct {
	DisabledIDs []string `json:"disabledIds"`
}

// GetDisabledBuiltinSkillIDs 读取平台管理员在 Skill 总控中停用的系统内置技能 ID 列表。
func (s *Store) GetDisabledBuiltinSkillIDs() ([]string, error) {
	var rawJSON string
	err := s.db.QueryRow(`SELECT config_json FROM biz_rule_configs WHERE biz_line = ?`, disabledBuiltinSkillsRuleKey).Scan(&rawJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []string{}, nil
		}
		return nil, err
	}
	var doc disabledBuiltinSkillsDoc
	_ = json.Unmarshal([]byte(rawJSON), &doc)
	if doc.DisabledIDs == nil {
		return []string{}, nil
	}
	return doc.DisabledIDs, nil
}

// SetDisabledBuiltinSkillIDs 持久化管理员配置的内置技能停用列表。
func (s *Store) SetDisabledBuiltinSkillIDs(ids []string, updatedBy string) error {
	seen := make(map[string]bool, len(ids))
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	rawBytes, _ := json.Marshal(disabledBuiltinSkillsDoc{DisabledIDs: clean})
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO biz_rule_configs (biz_line, config_json, updated_by, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(biz_line) DO UPDATE SET
			config_json = excluded.config_json,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		disabledBuiltinSkillsRuleKey, string(rawBytes), strings.TrimSpace(updatedBy), now,
	)
	return err
}

const matCols = `id, asset_code, title, scope_type, project_keys, biz_scope, category, tags, summary, content, full_text, file_name, file_path, mime_type, file_size, file_sha256, updated_by, updated_at`

func scanCenterMaterial(scanner interface{ Scan(dest ...any) error }) (model.CenterMaterial, error) {
	var m model.CenterMaterial
	var projCSV string
	err := scanner.Scan(
		&m.ID, &m.AssetCode, &m.Title, &m.ScopeType, &projCSV, &m.BizScope,
		&m.Category, &m.Tags, &m.Summary, &m.Content, &m.FullText,
		&m.FileName, &m.FilePath, &m.MimeType, &m.FileSize, &m.FileSha256, &m.UpdatedBy, &m.UpdatedAt,
	)
	m.ScopeType, m.ProjectKeys, m.BizScope = NormalizeAiCenterScope(m.ScopeType, splitProjectKeysCSV(projCSV), m.BizScope)
	txt := m.FullText
	if txt == "" {
		txt = m.Content
	}
	m.IndexedChars = utf8.RuneCountInString(txt)
	m.LinkedSkillNames = []string{}
	return m, err
}

func (s *Store) loadMaterialSkillLinks() map[int64][]string {
	links := make(map[int64][]string)
	rows, err := s.db.Query(`SELECT name, linked_material_ids FROM center_skills ORDER BY id ASC`)
	if err != nil {
		return links
	}
	defer rows.Close()
	for rows.Next() {
		var name, idsJSON string
		if rows.Scan(&name, &idsJSON) != nil {
			continue
		}
		var ids []int64
		if json.Unmarshal([]byte(idsJSON), &ids) == nil {
			for _, mid := range ids {
				links[mid] = append(links[mid], name)
			}
		}
	}
	return links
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
	links := s.loadMaterialSkillLinks()
	for i := range list {
		if names, ok := links[list[i].ID]; ok {
			list[i].LinkedSkillCount = len(names)
			list[i].LinkedSkillNames = names
		}
	}
	return list, nil
}

func (s *Store) GetCenterMaterial(id int64) (*model.CenterMaterial, error) {
	row := s.db.QueryRow(`SELECT `+matCols+` FROM center_materials WHERE id = ?`, id)
	m, err := scanCenterMaterial(row)
	if err != nil {
		return nil, err
	}
	links := s.loadMaterialSkillLinks()
	if names, ok := links[m.ID]; ok {
		m.LinkedSkillCount = len(names)
		m.LinkedSkillNames = names
	}
	return &m, nil
}

func (s *Store) SaveCenterMaterial(m model.CenterMaterial) (int64, error) {
	now := time.Now().UnixMilli()
	m.ScopeType, m.ProjectKeys, m.BizScope = NormalizeAiCenterScope(m.ScopeType, m.ProjectKeys, m.BizScope)
	projCSV := strings.Join(m.ProjectKeys, ",")
	if strings.TrimSpace(m.FullText) == "" && strings.TrimSpace(m.Content) != "" {
		m.FullText = m.Content
	}
	if strings.TrimSpace(m.AssetCode) == "" {
		m.AssetCode = fmt.Sprintf("mat-%d", now)
	}
	if m.ID > 0 {
		existing, err := s.GetCenterMaterial(m.ID)
		if err != nil {
			return 0, err
		}
		if existing == nil {
			return 0, errors.New("找不到指定素材")
		}
		_, err = s.db.Exec(`
			UPDATE center_materials
			SET asset_code = ?, title = ?, scope_type = ?, project_keys = ?, biz_scope = ?,
			    category = ?, tags = ?, summary = ?, content = ?,
			    full_text = CASE WHEN ? <> '' THEN ? ELSE full_text END,
			    file_name = CASE WHEN ? <> '' THEN ? ELSE file_name END,
			    file_path = CASE WHEN ? <> '' THEN ? ELSE file_path END,
			    mime_type = CASE WHEN ? <> '' THEN ? ELSE mime_type END,
			    file_size = CASE WHEN ? > 0 THEN ? ELSE file_size END,
			    file_sha256 = CASE WHEN ? <> '' THEN ? ELSE file_sha256 END,
			    updated_by = ?, updated_at = ?
			WHERE id = ?`,
			m.AssetCode, m.Title, m.ScopeType, projCSV, m.BizScope,
			m.Category, m.Tags, m.Summary, m.Content,
			m.FullText, m.FullText,
			m.FileName, m.FileName,
			m.FilePath, m.FilePath,
			m.MimeType, m.MimeType,
			m.FileSize, m.FileSize,
			m.FileSha256, m.FileSha256,
			m.UpdatedBy, now, m.ID,
		)
		if err == nil && m.FilePath != "" && m.FilePath != existing.FilePath {
			s.removeMaterialFile(existing.FilePath)
		}
		return m.ID, err
	}
	return insertCenterMaterial(s.db, m, projCSV, now)
}

func insertCenterMaterial(db deliveryDB, m model.CenterMaterial, projCSV string, now int64) (int64, error) {
	return db.InsertReturningID(`
		INSERT INTO center_materials (
			asset_code, title, scope_type, project_keys, biz_scope, category,
			tags, summary, content, full_text, file_name, file_path, mime_type,
			file_size, file_sha256, updated_by, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.AssetCode, m.Title, m.ScopeType, projCSV, m.BizScope, m.Category,
		m.Tags, m.Summary, m.Content, m.FullText, m.FileName, m.FilePath, m.MimeType,
		m.FileSize, m.FileSha256, m.UpdatedBy, now,
	)
}

func (s *Store) DeleteCenterMaterial(id int64) error {
	existing, _ := s.GetCenterMaterial(id)
	if _, err := s.db.Exec(`DELETE FROM center_materials WHERE id = ?`, id); err != nil {
		return err
	}
	if existing != nil {
		s.removeMaterialFile(existing.FilePath)
	}
	return nil
}

func (s *Store) removeMaterialFile(name string) {
	if name == "" {
		return
	}
	rel, err := filepath.Rel(s.dataDir, name)
	if err == nil && rel != "." && filepath.IsLocal(rel) {
		_ = os.Remove(name)
	}
}

// SearchScopedMaterials 按业务权限范围检索 AI 数据库资产正文与绑定片段
func (s *Store) SearchScopedMaterials(allowedProjects []string, isAdmin bool, materialIDs []int64, query string, category string, limit int) ([]model.MaterialSearchHit, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	all, err := s.ListCenterMaterials()
	if err != nil {
		return nil, err
	}
	allowSet := make(map[string]bool, len(allowedProjects))
	for _, p := range allowedProjects {
		allowSet[p] = true
	}
	linkedSet := make(map[int64]bool, len(materialIDs))
	for _, id := range materialIDs {
		linkedSet[id] = true
	}
	canSee := func(m model.CenterMaterial) bool {
		if isAdmin || m.ScopeType == "global" {
			return true
		}
		for _, pk := range m.ProjectKeys {
			if allowSet[pk] {
				return true
			}
		}
		return false
	}

	tokens := tokenizeSearchQuery(query)
	catFilter := strings.TrimSpace(category)
	hits := make([]model.MaterialSearchHit, 0)
	for _, m := range all {
		if !canSee(m) {
			continue
		}
		if catFilter != "" && m.Category != catFilter && !linkedSet[m.ID] {
			continue
		}
		body := m.FullText
		if body == "" {
			body = m.Content
		}
		score := 0
		matchedBy := "search"
		if linkedSet[m.ID] {
			score += 100
			matchedBy = "linked"
		}
		lowerTitle := strings.ToLower(m.Title + " " + m.AssetCode)
		lowerTags := strings.ToLower(m.Tags + " " + m.Category + " " + m.Summary)
		lowerBody := strings.ToLower(body)
		for _, tok := range tokens {
			if strings.Contains(lowerTitle, tok) {
				score += 20
			}
			if strings.Contains(lowerTags, tok) {
				score += 12
			}
			if strings.Contains(lowerBody, tok) {
				score += 6
			}
		}
		if len(tokens) == 0 && !linkedSet[m.ID] {
			// 无关键词时，若仅按分类过滤也给基础分
			if catFilter != "" {
				score += 10
			} else {
				continue
			}
		}
		if score == 0 {
			continue
		}
		hits = append(hits, model.MaterialSearchHit{
			ID:        m.ID,
			AssetCode: m.AssetCode,
			Title:     m.Title,
			ScopeType: m.ScopeType,
			BizScope:  m.BizScope,
			Category:  m.Category,
			Summary:   m.Summary,
			Snippet:   extractSearchSnippet(body, tokens, 360),
			Score:     score,
			MatchedBy: matchedBy,
		})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ID > hits[j].ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func tokenizeSearchQuery(q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	replacer := strings.NewReplacer(",", " ", "，", " ", "。", " ", "、", " ", "/", " ", "|", " ", "：", " ", ":", " ", "？", " ", "?", " ", "\n", " ", "\t", " ")
	q = replacer.Replace(q)
	raw := strings.Fields(q)
	seen := make(map[string]bool)
	out := make([]string, 0, len(raw))
	for _, w := range raw {
		if utf8.RuneCountInString(w) < 2 {
			continue
		}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
		// 对较长连续中文词做 2-gram 切分提升召回率
		runes := []rune(w)
		if len(runes) >= 4 && len(runes) <= 24 {
			for i := 0; i <= len(runes)-2; i++ {
				bg := string(runes[i : i+2])
				if !seen[bg] {
					seen[bg] = true
					out = append(out, bg)
				}
			}
		}
	}
	if len(out) == 0 && q != "" {
		out = append(out, q)
	}
	return out
}

func extractSearchSnippet(body string, tokens []string, maxRunes int) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	runes := []rune(body)
	if len(runes) <= maxRunes {
		return body
	}
	lower := strings.ToLower(body)
	bestBytePos := -1
	for _, tok := range tokens {
		if idx := strings.Index(lower, tok); idx >= 0 {
			bestBytePos = idx
			break
		}
	}
	if bestBytePos < 0 {
		return string(runes[:maxRunes]) + "..."
	}
	charStart := utf8.RuneCountInString(body[:bestBytePos]) - maxRunes/4
	if charStart < 0 {
		charStart = 0
	}
	charEnd := charStart + maxRunes
	if charEnd > len(runes) {
		charEnd = len(runes)
	}
	prefix := ""
	suffix := ""
	if charStart > 0 {
		prefix = "..."
	}
	if charEnd < len(runes) {
		suffix = "..."
	}
	return prefix + string(runes[charStart:charEnd]) + suffix
}

// migrateAiCenterScopesIfNeeded 幂等标准化存量 Skill 与 AI 数据库的作用域、引用编码与全文索引
func (s *Store) migrateAiCenterScopesIfNeeded() {
	skills, err := s.ListCenterSkills()
	if err == nil {
		for _, sk := range skills {
			st, keys, label := NormalizeAiCenterScope(sk.ScopeType, sk.ProjectKeys, sk.BizScope)
			name := strings.TrimSpace(sk.Name)
			if sk.SkillCode == "jd-seed-copywriting" && (name == "" || name == "京东种草标题与文案生成及合规质检" || name == "京东种草标题与文案生成") {
				name = "标题文案生成"
			}
			if st != sk.ScopeType || label != sk.BizScope || name != sk.Name {
				_, _ = s.db.Exec(
					`UPDATE center_skills SET name = ?, scope_type = ?, project_keys = ?, biz_scope = ? WHERE id = ?`,
					name, st, strings.Join(keys, ","), label, sk.ID,
				)
			}
		}
	}
	mats, err := s.ListCenterMaterials()
	if err == nil {
		for _, m := range mats {
			st, keys, label := NormalizeAiCenterScope(m.ScopeType, m.ProjectKeys, m.BizScope)
			code := strings.TrimSpace(m.AssetCode)
			if code == "" {
				code = fmt.Sprintf("mat-%d", m.ID)
			}
			cat := strings.TrimSpace(m.Category)
			if cat == "SOP规范" {
				cat = "SOP作业规范"
			}
			needFullText := strings.TrimSpace(m.FullText) == "" && strings.TrimSpace(m.Content) != ""
			if st != m.ScopeType || label != m.BizScope || code != m.AssetCode || cat != m.Category || needFullText {
				ft := m.FullText
				if needFullText {
					ft = m.Content
				}
				_, _ = s.db.Exec(
					`UPDATE center_materials SET asset_code = ?, scope_type = ?, project_keys = ?, biz_scope = ?, category = ?, full_text = ? WHERE id = ?`,
					code, st, strings.Join(keys, ","), label, cat, ft, m.ID,
				)
			}
		}
	}

	s.ensureDefaultProjectAiCapabilities()
}

func boolPtr(v bool) *bool {
	return &v
}

// isEmptyProjectAiMediaConfig 判断项目是否尚未配置模型与规格
func isEmptyProjectAiMediaConfig(cfg model.ProjectAiMediaConfig) bool {
	return strings.TrimSpace(cfg.ChatModel) == "" &&
		strings.TrimSpace(cfg.ImageFilterModel) == "" &&
		strings.TrimSpace(cfg.CopywritingModel) == "" &&
		strings.TrimSpace(cfg.PromptGenModel) == "" &&
		strings.TrimSpace(cfg.MultiviewModel) == "" &&
		strings.TrimSpace(cfg.ImageModel) == "" &&
		strings.TrimSpace(cfg.ImageResolution) == "" &&
		strings.TrimSpace(cfg.ImageAspectRatio) == "" &&
		strings.TrimSpace(cfg.ImageCustomSize) == "" &&
		strings.TrimSpace(cfg.VideoModel) == "" &&
		strings.TrimSpace(cfg.VideoResolution) == "" &&
		strings.TrimSpace(cfg.VideoAspectRatio) == "" &&
		strings.TrimSpace(cfg.TokenIsolationMode) == "" &&
		cfg.ChatSiteID == 0 &&
		cfg.ImageFilterSiteID == 0 &&
		cfg.CopywritingSiteID == 0 &&
		cfg.PromptGenSiteID == 0 &&
		cfg.MultiviewSiteID == 0 &&
		cfg.ImageSiteID == 0 &&
		cfg.VideoSiteID == 0 &&
		cfg.VideoDuration == 0
}

// normalizeProjectAiMediaConfig 规整项目默认 AI 模型、分辨率与画幅规格（magi-2 自动锁定 1080P）
func normalizeProjectAiMediaConfig(cfg model.ProjectAiMediaConfig) model.ProjectAiMediaConfig {
	isolationMode := strings.ToLower(strings.TrimSpace(cfg.TokenIsolationMode))
	if isolationMode != "strict" && isolationMode != "fallback_same_group" {
		isolationMode = ""
	}
	clampSiteID := func(id int64) int64 {
		if id < 0 {
			return 0
		}
		return id
	}
	pipelineMode := strings.ToLower(strings.TrimSpace(cfg.GraphicPipelineMode))
	if pipelineMode != "hybrid_scene_grid" && pipelineMode != "hybrid_single" && pipelineMode != "recipe_grid" && pipelineMode != "legacy" {
		pipelineMode = ""
	}
	costMode := strings.ToLower(strings.TrimSpace(cfg.CostRoutingMode))
	if costMode != "primary_failover" && costMode != "cheapest_ready" && costMode != "fixed_model" {
		costMode = ""
	}
	var cleanCands []string
	for _, m := range cfg.CandidateImageModels {
		if tm := strings.TrimSpace(m); tm != "" {
			cleanCands = append(cleanCands, tm)
		}
	}
	qaRetry := cfg.QARetryLimit
	if qaRetry < 0 {
		qaRetry = 0
	} else if qaRetry > 2 {
		qaRetry = 2
	}
	maxPanelRepairs := cfg.MaxPanelRepairsPerPost
	if maxPanelRepairs < 0 {
		maxPanelRepairs = 0
	} else if maxPanelRepairs > 2 {
		maxPanelRepairs = 2
	}
	out := model.ProjectAiMediaConfig{
		ChatModel:             strings.TrimSpace(cfg.ChatModel),
		ImageFilterModel:      strings.TrimSpace(cfg.ImageFilterModel),
		CopywritingModel:      strings.TrimSpace(cfg.CopywritingModel),
		PromptGenModel:        strings.TrimSpace(cfg.PromptGenModel),
		MultiviewModel:        strings.TrimSpace(cfg.MultiviewModel),
		ImageModel:            strings.TrimSpace(cfg.ImageModel),
		ImageResolution:       strings.ToUpper(strings.TrimSpace(cfg.ImageResolution)),
		ImageAspectRatio:      strings.TrimSpace(cfg.ImageAspectRatio),
		ImageCustomSize:       strings.ToLower(strings.TrimSpace(cfg.ImageCustomSize)),
		ImageQuality:          strings.ToLower(strings.TrimSpace(cfg.ImageQuality)),
		VideoModel:            strings.TrimSpace(cfg.VideoModel),
		VideoResolution:       strings.ToUpper(strings.TrimSpace(cfg.VideoResolution)),
		VideoAspectRatio:      strings.TrimSpace(cfg.VideoAspectRatio),
		VideoDuration:         cfg.VideoDuration,
		VideoAudio:            cfg.VideoAudio,
		CreativeStudioEnabled: cfg.CreativeStudioEnabled,
		TokenIsolationMode:    isolationMode,
		ChatSiteID:            clampSiteID(cfg.ChatSiteID),
		ImageFilterSiteID:     clampSiteID(cfg.ImageFilterSiteID),
		CopywritingSiteID:     clampSiteID(cfg.CopywritingSiteID),
		PromptGenSiteID:       clampSiteID(cfg.PromptGenSiteID),
		MultiviewSiteID:       clampSiteID(cfg.MultiviewSiteID),
		ImageSiteID:           clampSiteID(cfg.ImageSiteID),
		VideoSiteID:           clampSiteID(cfg.VideoSiteID),
		GraphicPipelineMode:   pipelineMode,
		CostRoutingMode:       costMode,
		CandidateImageModels:  cleanCands,
		EnableSensorSoften:      cfg.EnableSensorSoften,
		EnableClientQA:          cfg.EnableClientQA,
		QARetryLimit:            qaRetry,
		EnableSinglePanelRepair: cfg.EnableSinglePanelRepair,
		MaxPanelRepairsPerPost:  maxPanelRepairs,
	}
	if out.ChatModel == "" && out.CopywritingModel != "" {
		out.ChatModel = out.CopywritingModel
	}
	vLow := strings.ToLower(out.VideoModel)
	if vLow == "magi-2" || vLow == "magi2" {
		out.VideoResolution = "1080P"
	} else if (strings.Contains(vLow, "fast") || strings.Contains(vLow, "mini")) && out.VideoResolution != "" && out.VideoResolution != "480P" && out.VideoResolution != "720P" {
		out.VideoResolution = "720P"
	}
	if out.VideoDuration < 0 {
		out.VideoDuration = 0
	}
	return out
}

// ensureDefaultProjectAiCapabilities 幂等初始化各业务项目的默认 AI 能力矩阵与默认模型/尺寸规格
func (s *Store) ensureDefaultProjectAiCapabilities() {
	defaultProjectAi := map[string]struct {
		caps   []string
		remark string
		cfg    model.ProjectAiMediaConfig
	}{
		"quark_account": {
			caps:   []string{"multimodal", "skill_agent", "ai_databank"},
			remark: "账号评级辅助与引入规范检索",
			cfg:    model.ProjectAiMediaConfig{ChatModel: "glm-5.3-flash", CreativeStudioEnabled: boolPtr(false)},
		},
		"meituan_novel": {
			caps:   []string{"multimodal", "image", "skill_agent", "ai_databank"},
			remark: "章节合规巡检与小说封面生成",
			cfg: model.ProjectAiMediaConfig{
				ChatModel:        "glm-5.3-flash",
				ImageModel:       "gpt-image-2",
				ImageResolution:  "2K",
				ImageAspectRatio: "3:4",
				ImageQuality:     "high",
			},
		},
		"jd_graphic": {
			caps:   []string{"multimodal", "image", "skill_agent", "ai_databank"},
			remark: "图文违禁词预审改写与商品配图生成",
			cfg: model.ProjectAiMediaConfig{
				ChatModel:            "glm-5.3-flash",
				ImageFilterModel:     "glm-5.3-flash",
				CopywritingModel:     "glm-5.3-flash",
				PromptGenModel:       "glm-5.3-flash",
				MultiviewModel:       "gpt-image-2",
				ImageModel:           "gpt-image-2",
				ImageResolution:      "4K",
				ImageAspectRatio:     "3:4",
				ImageQuality:         "high",
				GraphicPipelineMode:     "hybrid_scene_grid",
				CostRoutingMode:         "primary_failover",
				CandidateImageModels:    []string{"gpt-image-2", "seedream-v5.5", "doubao-seedream-5-0-flash-260915"},
				EnableSensorSoften:      boolPtr(true),
				EnableClientQA:          boolPtr(true),
				QARetryLimit:            1,
				EnableSinglePanelRepair: boolPtr(true),
				MaxPanelRepairsPerPost:  1,
			},
		},
		"jd_video": {
			caps:   []string{"multimodal", "image", "video", "skill_agent", "ai_databank"},
			remark: "短视频脚本、AI视频生成与画面合规质检",
			cfg: model.ProjectAiMediaConfig{
				ChatModel:        "glm-5.3-flash",
				ImageFilterModel: "glm-5.3-flash",
				MultiviewModel:   "gpt-image-2",
				ImageModel:       "gpt-image-2.6-sunburst",
				ImageResolution:  "2K",
				ImageAspectRatio: "9:16",
				ImageQuality:     "high",
				VideoModel:       "magi-2",
				VideoResolution:  "1080P",
				VideoAspectRatio: "9:16",
				VideoDuration:    15,
				VideoAudio:       boolPtr(true),
			},
		},
	}
	if regs, rErr := s.ListProjectRegistry(); rErr == nil {
		for _, reg := range regs {
			def, ok := defaultProjectAi[reg.ProjectKey]
			if !ok {
				continue
			}
			if reg.AiUpdatedAt == 0 && len(reg.AiCapabilities) == 0 {
				capsB, _ := json.Marshal(NormalizeAiCapabilities(def.caps))
				remark := reg.AiRemark
				if strings.TrimSpace(remark) == "" {
					remark = def.remark
				}
				_, _ = s.db.Exec(
					`UPDATE biz_project_registry SET ai_capabilities_json = ?, ai_remark = ? WHERE project_key = ?`,
					string(capsB), remark, reg.ProjectKey,
				)
			}
			if isEmptyProjectAiMediaConfig(reg.AiConfig) {
				cfgB, _ := json.Marshal(def.cfg)
				_, _ = s.db.Exec(
					`UPDATE biz_project_registry SET ai_config_json = ? WHERE project_key = ?`,
					string(cfgB), reg.ProjectKey,
				)
			}
		}
	}
}

// GetProjectAiConfig 获取单个业务子项目的 AI 开通与多选能力配置
func (s *Store) GetProjectAiConfig(projectKey string) (*model.BizProjectRegistryItem, error) {
	pk := strings.TrimSpace(projectKey)
	if pk == "" {
		return nil, fmt.Errorf("业务项目编码不能为空")
	}
	regs, err := s.ListProjectRegistry()
	if err != nil {
		return nil, err
	}
	for _, it := range regs {
		if it.ProjectKey == pk {
			cp := it
			return &cp, nil
		}
	}
	return nil, nil
}

// ListAiProjectConfigs 汇总授权范围内的项目 AI 配置及关联 Skill/资产数量
func (s *Store) ListAiProjectConfigs(allowedProjects []string, isAdmin bool) ([]model.AiProjectConfigSummary, error) {
	regs, err := s.ListProjectRegistry()
	if err != nil {
		return nil, err
	}
	allowSet := make(map[string]bool, len(allowedProjects))
	for _, p := range allowedProjects {
		allowSet[p] = true
	}
	skillCountByProj := make(map[string]int)
	if skills, sErr := s.ListCenterSkills(); sErr == nil {
		for _, sk := range skills {
			if sk.ScopeType == "project" {
				for _, pk := range sk.ProjectKeys {
					skillCountByProj[pk]++
				}
			}
		}
	}
	matCountByProj := make(map[string]int)
	if mats, mErr := s.ListCenterMaterials(); mErr == nil {
		for _, m := range mats {
			if m.ScopeType == "project" {
				for _, pk := range m.ProjectKeys {
					matCountByProj[pk]++
				}
			}
		}
	}
	out := make([]model.AiProjectConfigSummary, 0, len(regs))
	for _, reg := range regs {
		if !isAdmin && !allowSet[reg.ProjectKey] {
			continue
		}
		out = append(out, model.AiProjectConfigSummary{
			BizProjectRegistryItem: reg,
			SkillCount:             skillCountByProj[reg.ProjectKey],
			MaterialCount:          matCountByProj[reg.ProjectKey],
		})
	}
	return out, nil
}

// UpdateProjectAiConfig 更新指定业务子项目的 AI 开关、多选能力矩阵与场景说明（向后兼容入口）
func (s *Store) UpdateProjectAiConfig(projectKey string, aiEnabled bool, capabilities []string, remark string, updatedBy string) (*model.BizProjectRegistryItem, error) {
	return s.UpdateProjectAiConfigWithMedia(projectKey, aiEnabled, capabilities, remark, nil, updatedBy)
}

// UpdateProjectAiConfigWithMedia 更新指定业务子项目的 AI 开关、多选能力、模型及分辨率尺寸规格与场景说明
func (s *Store) UpdateProjectAiConfigWithMedia(projectKey string, aiEnabled bool, capabilities []string, remark string, aiConfig *model.ProjectAiMediaConfig, updatedBy string) (*model.BizProjectRegistryItem, error) {
	pk := strings.TrimSpace(projectKey)
	existing, err := s.GetProjectAiConfig(pk)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("未找到业务项目: %s", pk)
	}
	normCaps := NormalizeAiCapabilities(capabilities)
	if aiEnabled && len(normCaps) == 0 {
		normCaps = []string{"multimodal"}
	}
	nextCfg := existing.AiConfig
	if aiConfig != nil {
		nextCfg = normalizeProjectAiMediaConfig(*aiConfig)
	}
	if existing.CreativeStudioLocked {
		if nextCfg.CreativeStudioEnabled != nil && *nextCfg.CreativeStudioEnabled {
			return nil, model.ErrQuarkCreativeStudioLocked
		}
		nextCfg.CreativeStudioEnabled = boolPtr(false)
	}
	capsB, _ := json.Marshal(normCaps)
	cfgB, _ := json.Marshal(nextCfg)
	now := time.Now().UnixMilli()
	_, err = s.db.Exec(
		`UPDATE biz_project_registry
		 SET ai_enabled = ?, ai_capabilities_json = ?, ai_config_json = ?, ai_remark = ?, ai_updated_by = ?, ai_updated_at = ?
		 WHERE project_key = ?`,
		boolToInt(aiEnabled), string(capsB), string(cfgB), strings.TrimSpace(remark), strings.TrimSpace(updatedBy), now, pk,
	)
	if err != nil {
		return nil, err
	}
	return s.GetProjectAiConfig(pk)
}

// ==================== API 凭证仓（对外签发 / 外部接入） ====================

// MaskTechApiSecret 对接口密钥执行不可逆脱敏展示，保留固定前缀与末尾 4 位以便辨识
func MaskTechApiSecret(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= 6 {
		return "••••"
	}
	suffix := string(runes[len(runes)-4:])
	for _, prefix := range []string{"bk_live_", "bk_gpu_", "sk_live_", "sk-"} {
		if strings.HasPrefix(s, prefix) && len(runes) >= len([]rune(prefix))+8 {
			return prefix + "••••" + suffix
		}
	}
	if len(runes) >= 10 {
		return string(runes[:4]) + "••••" + suffix
	}
	return "••••" + suffix
}

// IsMaskedOrEmptyTechSecret 判断传入密钥是否为空或属于脱敏占位符（更新时需保留原库明文）
func IsMaskedOrEmptyTechSecret(secret string) bool {
	s := strings.TrimSpace(secret)
	return s == "" || strings.Contains(s, "••••")
}

func normalizeTechKeyScope(k *model.TechApiKey) {
	if k.Direction != "inbound" && k.Direction != "outbound" {
		if strings.Contains(k.Channel, "美团") || strings.Contains(k.Channel, "开放") || strings.Contains(k.Name, "OpenAPI") {
			k.Direction = "inbound"
		} else {
			k.Direction = "outbound"
		}
	}
	st, pks, _ := NormalizeAiCenterScope(k.ScopeType, k.ProjectKeys, k.Channel)
	k.ScopeType = st
	k.ProjectKeys = pks
}

func (s *Store) GetTechApiKey(id int64) (*model.TechApiKey, error) {
	if id <= 0 {
		return nil, nil
	}
	var k model.TechApiKey
	var projCSV string
	var en int
	err := s.db.QueryRow(`SELECT id, direction, scope_type, project_keys, channel, name, endpoint, app_key, app_secret, extra_config, enabled, remark, updated_at FROM tech_api_keys WHERE id = ?`, id).
		Scan(&k.ID, &k.Direction, &k.ScopeType, &projCSV, &k.Channel, &k.Name, &k.Endpoint, &k.AppKey, &k.AppSecret, &k.ExtraConfig, &en, &k.Remark, &k.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	k.Enabled = en == 1
	k.HasSecret = strings.TrimSpace(k.AppSecret) != ""
	k.ProjectKeys = splitProjectKeysCSV(projCSV)
	normalizeTechKeyScope(&k)
	return &k, nil
}

func (s *Store) ListTechApiKeys() ([]model.TechApiKey, error) {
	rows, err := s.db.Query(`SELECT id, direction, scope_type, project_keys, channel, name, endpoint, app_key, app_secret, extra_config, enabled, remark, updated_at FROM tech_api_keys ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.TechApiKey, 0)
	for rows.Next() {
		var k model.TechApiKey
		var projCSV string
		var en int
		if err := rows.Scan(&k.ID, &k.Direction, &k.ScopeType, &projCSV, &k.Channel, &k.Name, &k.Endpoint, &k.AppKey, &k.AppSecret, &k.ExtraConfig, &en, &k.Remark, &k.UpdatedAt); err != nil {
			return nil, err
		}
		k.Enabled = en == 1
		k.HasSecret = strings.TrimSpace(k.AppSecret) != ""
		k.ProjectKeys = splitProjectKeysCSV(projCSV)
		normalizeTechKeyScope(&k)
		list = append(list, k)
	}
	return list, nil
}

func (s *Store) FindActiveInboundKey(token string) (*model.TechApiKey, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	keys, err := s.ListTechApiKeys()
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if !k.Enabled || k.Direction != "inbound" {
			continue
		}
		secret := strings.TrimSpace(k.AppSecret)
		if secret != "" && subtle.ConstantTimeCompare([]byte(secret), []byte(token)) == 1 {
			cp := k
			return &cp, nil
		}
	}
	return nil, nil
}

func (s *Store) SaveTechApiKey(k model.TechApiKey) error {
	_, err := s.SaveTechApiKeyReturning(k)
	return err
}

func (s *Store) SaveTechApiKeyReturning(k model.TechApiKey) (model.TechApiKey, error) {
	if k.ID < 0 {
		return k, errors.New("无效的接口凭证 ID")
	}
	now := time.Now().UnixMilli()
	normalizeTechKeyScope(&k)
	projCSV := strings.Join(k.ProjectKeys, ",")
	if k.ID > 0 {
		existing, err := s.GetTechApiKey(k.ID)
		if err != nil {
			return k, err
		}
		if existing == nil {
			return k, errors.New("接口凭证不存在")
		}
		// 更新时若 appSecret 为空或携带脱敏掩码，保留原库明文不被覆盖
		if IsMaskedOrEmptyTechSecret(k.AppSecret) {
			k.AppSecret = existing.AppSecret
		}
		_, err = s.db.Exec(`
			UPDATE tech_api_keys SET direction = ?, scope_type = ?, project_keys = ?, channel = ?, name = ?, endpoint = ?, app_key = ?, app_secret = ?, extra_config = ?, enabled = ?, remark = ?, updated_at = ?
			WHERE id = ?`,
			k.Direction, k.ScopeType, projCSV, k.Channel, k.Name, k.Endpoint, k.AppKey, k.AppSecret, k.ExtraConfig, boolToInt(k.Enabled), k.Remark, now, k.ID,
		)
		if err != nil {
			return k, err
		}
		k.UpdatedAt = now
		k.HasSecret = strings.TrimSpace(k.AppSecret) != ""
		return k, nil
	}
	id, err := s.db.InsertReturningID(`
		INSERT INTO tech_api_keys (direction, scope_type, project_keys, channel, name, endpoint, app_key, app_secret, extra_config, enabled, remark, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.Direction, k.ScopeType, projCSV, k.Channel, k.Name, k.Endpoint, k.AppKey, k.AppSecret, k.ExtraConfig, boolToInt(k.Enabled), k.Remark, now,
	)
	if err != nil {
		return k, err
	}
	k.ID = id
	k.UpdatedAt = now
	k.HasSecret = strings.TrimSpace(k.AppSecret) != ""
	return k, nil
}

func (s *Store) DeleteTechApiKey(id int64) error {
	_, err := s.db.Exec(`DELETE FROM tech_api_keys WHERE id = ?`, id)
	return err
}

// ==================== 工作台按部门与机构隔离统计 ====================

func (s *Store) GetScopedDashboardStats(viewerRole, viewerBizLine string, allowedProjects []string, viewerOrgID int64) (model.DashboardStats, error) {
	projsCopy := slices.Clone(allowedProjects)
	slices.Sort(projsCopy)
	cacheKey := fmt.Sprintf("dash:scoped:%s:%s:%s:%d", viewerRole, viewerBizLine, strings.Join(projsCopy, ","), viewerOrgID)
	res, err := cacheLoadDataAndLog(s, cacheKey, 30*time.Second, func() (model.DashboardStats, error) {
		return s.loadScopedDashboardStats(viewerRole, viewerBizLine, allowedProjects, viewerOrgID)
	})
	if err != nil {
		return res, err
	}
	return cloneDashboardStats(res), nil
}

func (s *Store) loadScopedDashboardStats(viewerRole, viewerBizLine string, allowedProjects []string, viewerOrgID int64) (model.DashboardStats, error) {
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
			SourceFilter: func() string {
				if orgScope == 0 {
					return "SUPPLIER"
				}
				return ""
			}(),
			Page:  1,
			Limit: 6,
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
		stats.JdGraphicSkuImported, stats.JdGraphicSkuSucceeded, stats.JdGraphicSkuFailed, stats.JdGraphicSkuPending = s.getJdGraphicSkuPoolCounts(scopedOrg)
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
		_ = s.db.QueryRow(`
			SELECT (SELECT COUNT(*) FROM ai_provider_sites WHERE enabled = 1 AND api_key <> '') +
			       (SELECT COUNT(*) FROM tech_api_keys WHERE enabled = 1) +
			       (SELECT CASE WHEN app_secret <> '' THEN 1 ELSE 0 END FROM configs WHERE id = 1)`).Scan(&stats.TechKeyCount)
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
