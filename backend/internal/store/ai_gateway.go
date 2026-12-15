package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// ==================== API 中心：上游模型站点、模型目录与异步任务存储 ====================

// SanitizeAPIKey 清洗云图凭据库中可能残留的 JSON 数组/引号/多值，提取首条纯净密钥
func SanitizeAPIKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		var arr []string
		if json.Unmarshal([]byte(s), &arr) == nil {
			for _, item := range arr {
				if trimmed := strings.TrimSpace(item); trimmed != "" {
					s = trimmed
					break
				}
			}
		}
	}
	s = strings.TrimSpace(strings.Trim(s, `"'`))
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		if k := strings.TrimSpace(strings.Trim(part, `"'`)); k != "" {
			return k
		}
	}
	return s
}

// NormalizeDefaultSiteName 规整内置默认渠道名称并去除历史同步后缀，同时保留用户自定义的分组/项目名称
func NormalizeDefaultSiteName(name, baseURL string) string {
	trimmed := strings.TrimSpace(name)
	trimmed = strings.TrimSuffix(trimmed, "（贝壳云图同步）")
	trimmed = strings.TrimSuffix(trimmed, "（贝壳AGI同步）")
	trimmed = strings.TrimSpace(trimmed)
	lowerURL := strings.ToLower(strings.TrimSpace(baseURL))
	lowerName := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lowerURL, "api.sandai.cn") || strings.Contains(lowerURL, "api.sand.ai"):
		if trimmed == "" || lowerName == "sand ai" || lowerName == "sandai" || lowerName == "sand ai 中国站" || lowerName == "sand ai 中国站（magi-2 官方）" {
			return "Sand AI"
		}
	case strings.Contains(lowerURL, "ai.comfly.org"):
		if trimmed == "" || lowerName == "comfly" || lowerName == "comfly 主站" {
			return "Comfly"
		}
	case strings.Contains(lowerURL, "api.soonstudio.ai"):
		if trimmed == "" || lowerName == "soon studio" || lowerName == "soonstudio" {
			return "Soon Studio"
		}
	case strings.Contains(lowerURL, "api.openai.com"):
		if trimmed == "" || lowerName == "openai" || lowerName == "openai 官方" {
			return "OpenAI"
		}
	}
	return trimmed
}

func MaskAPIKey(raw string) string {
	s := SanitizeAPIKey(raw)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= 8 {
		return strings.Repeat("•", len(runes))
	}
	return string(runes[:4]) + "••••••••" + string(runes[len(runes)-4:])
}

// isKeyOptionalSite 判断站点是否属于免 API Key 直连的英伟达自建推理服务
func isKeyOptionalSite(protocolMode, baseURL string) bool {
	mode := strings.ToLower(strings.TrimSpace(protocolMode))
	if mode == "minimax_h3" || mode == "minimax-h3-selfhost" || mode == "nvidia_selfhost" || mode == "nvidia-selfhost" {
		return true
	}
	if mode != "" && mode != "auto" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (port == "6006" || port == "16006" || port == "6007" || port == "16007") && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return true
	}
	return strings.HasSuffix(host, ".seetacloud.com") || host == "seetacloud.com" ||
		strings.HasSuffix(host, ".autodl.com") || host == "autodl.com" ||
		strings.HasSuffix(host, ".autodl.pro") || host == "autodl.pro"
}

// sanitizeSiteKey 清洗站点密钥，并剔除免密自建服务误粘贴的 http(s):// 接口地址
func sanitizeSiteKey(protocolMode, baseURL, raw string) string {
	clean := SanitizeAPIKey(raw)
	if clean != "" && isKeyOptionalSite(protocolMode, baseURL) {
		low := strings.ToLower(clean)
		if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
			return ""
		}
	}
	return clean
}

func parseSiteProjectKeys(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []string{}
	}
	var items []string
	if strings.HasPrefix(s, "[") {
		_ = json.Unmarshal([]byte(s), &items)
	} else {
		items = strings.Split(s, ",")
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		k := strings.TrimSpace(item)
		low := strings.ToLower(k)
		if k != "" && !seen[low] {
			seen[low] = true
			out = append(out, k)
		}
	}
	return out
}

func normalizeSiteScopeAndProjects(scopeType string, keys []string) (string, []string) {
	if !strings.EqualFold(strings.TrimSpace(scopeType), "project") {
		return "global", []string{}
	}
	seen := make(map[string]bool, len(keys))
	out := make([]string, 0, len(keys))
	for _, item := range keys {
		k := strings.TrimSpace(item)
		low := strings.ToLower(k)
		if k != "" && !seen[low] {
			seen[low] = true
			out = append(out, k)
		}
	}
	return "project", out
}

const aiSiteCols = `id, name, base_url, api_key, protocol_mode, region, supported_models_json, model_mapping_json, model_prices_json, allow_any_model, priority, enabled, source, scope_type, project_keys, group_name, lock_models, last_check_status, last_check_msg, last_check_at, remark, updated_at`

func scanAiSite(scanner interface{ Scan(dest ...any) error }) (model.AiProviderSite, error) {
	var s model.AiProviderSite
	var modelsJSON, mapJSON, pricesJSON, projKeysRaw string
	var allowAny, enabled, lockModels int
	err := scanner.Scan(
		&s.ID, &s.Name, &s.BaseURL, &s.APIKey, &s.ProtocolMode, &s.Region,
		&modelsJSON, &mapJSON, &pricesJSON, &allowAny, &s.Priority, &enabled, &s.Source,
		&s.ScopeType, &projKeysRaw, &s.GroupName, &lockModels,
		&s.LastCheckStatus, &s.LastCheckMsg, &s.LastCheckAt, &s.Remark, &s.UpdatedAt,
	)
	if err != nil {
		return s, err
	}
	s.LockModels = lockModels == 1
	s.AllowAnyModel = allowAny == 1 && !s.LockModels
	s.Enabled = enabled == 1
	s.ScopeType, s.ProjectKeys = normalizeSiteScopeAndProjects(s.ScopeType, parseSiteProjectKeys(projKeysRaw))
	s.GroupName = strings.TrimSpace(s.GroupName)
	s.APIKey = sanitizeSiteKey(s.ProtocolMode, s.BaseURL, s.APIKey)
	s.HasAPIKey = s.APIKey != ""
	s.APIKeyMasked = MaskAPIKey(s.APIKey)
	_ = json.Unmarshal([]byte(modelsJSON), &s.SupportedModels)
	if s.SupportedModels == nil {
		s.SupportedModels = []string{}
	}
	_ = json.Unmarshal([]byte(mapJSON), &s.ModelMapping)
	if s.ModelMapping == nil {
		s.ModelMapping = map[string]string{}
	}
	_ = json.Unmarshal([]byte(pricesJSON), &s.ModelPrices)
	if s.ModelPrices == nil {
		s.ModelPrices = map[string]float64{}
	}
	return s, nil
}

func (s *Store) ListAiProviderSites(includeSecrets bool) ([]model.AiProviderSite, error) {
	rows, err := s.db.Query(`SELECT ` + aiSiteCols + ` FROM ai_provider_sites ORDER BY enabled DESC, priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AiProviderSite, 0)
	for rows.Next() {
		item, scanErr := scanAiSite(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if !includeSecrets {
			item.APIKey = ""
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) GetAiProviderSite(id int64, includeSecret bool) (*model.AiProviderSite, error) {
	row := s.db.QueryRow(`SELECT `+aiSiteCols+` FROM ai_provider_sites WHERE id = ?`, id)
	item, err := scanAiSite(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if !includeSecret {
		item.APIKey = ""
	}
	return &item, nil
}

// providerOrigin 将默认端口归一，路径变化不改变已有凭据的归属。
func providerOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (s *Store) SaveAiProviderSite(site model.AiProviderSite) (int64, error) {
	now := time.Now().UnixMilli()
	site.BaseURL = strings.TrimRight(strings.TrimSpace(site.BaseURL), "/")
	site.Name = NormalizeDefaultSiteName(site.Name, site.BaseURL)
	if site.ProtocolMode == "" {
		site.ProtocolMode = "auto"
	}
	if site.Region == "" {
		site.Region = "cn"
	}
	if site.Source == "" {
		site.Source = "manual"
	}
	site.ScopeType, site.ProjectKeys = normalizeSiteScopeAndProjects(site.ScopeType, site.ProjectKeys)
	site.GroupName = strings.TrimSpace(site.GroupName)
	if site.LockModels {
		site.AllowAnyModel = false
	}
	if site.SupportedModels == nil {
		site.SupportedModels = []string{}
	}
	if site.ModelMapping == nil {
		site.ModelMapping = map[string]string{}
	}
	cleanPrices := make(map[string]float64, len(site.ModelPrices))
	for k, v := range site.ModelPrices {
		ck := strings.TrimSpace(k)
		if ck != "" && v > 0 {
			cleanPrices[ck] = v
		}
	}
	site.ModelPrices = cleanPrices
	modelsB, _ := json.Marshal(site.SupportedModels)
	mapB, _ := json.Marshal(site.ModelMapping)
	pricesB, _ := json.Marshal(site.ModelPrices)
	projKeysB, _ := json.Marshal(site.ProjectKeys)

	if site.ID > 0 {
		tx, err := s.db.Begin()
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		query := "SELECT base_url, api_key FROM ai_provider_sites WHERE id = ?"
		if s.dialect == DialectPostgres {
			query += " FOR UPDATE"
		}
		var previousURL, previousKey string
		if err := tx.QueryRow(query, site.ID).Scan(&previousURL, &previousKey); err != nil {
			return 0, err
		}
		apiKey := sanitizeSiteKey(site.ProtocolMode, site.BaseURL, site.APIKey)
		prevClean := sanitizeSiteKey(site.ProtocolMode, previousURL, previousKey)
		if site.ClearAPIKey {
			apiKey = ""
			if !isKeyOptionalSite(site.ProtocolMode, site.BaseURL) {
				site.Enabled = false
			}
		} else if apiKey == "" && prevClean != "" {
			if previousURL != site.BaseURL && (providerOrigin(previousURL) == "" || providerOrigin(previousURL) != providerOrigin(site.BaseURL)) {
				if !isKeyOptionalSite(site.ProtocolMode, site.BaseURL) {
					return 0, errors.New("变更渠道来源时请重新填写该站点的 API Key")
				}
			} else {
				apiKey = prevClean
			}
		}
		_, err = tx.Exec(`
			UPDATE ai_provider_sites
			SET name = ?, base_url = ?, api_key = ?, protocol_mode = ?, region = ?,
			    supported_models_json = ?, model_mapping_json = ?, model_prices_json = ?, allow_any_model = ?,
			    priority = ?, enabled = ?, source = ?, scope_type = ?, project_keys = ?,
			    group_name = ?, lock_models = ?, remark = ?, updated_at = ?
			WHERE id = ?`,
			site.Name, site.BaseURL, apiKey, site.ProtocolMode, site.Region,
			string(modelsB), string(mapB), string(pricesB), boolToInt(site.AllowAnyModel),
			site.Priority, boolToInt(site.Enabled), site.Source, site.ScopeType, string(projKeysB),
			site.GroupName, boolToInt(site.LockModels), site.Remark, now, site.ID,
		)
		if err != nil {
			return 0, err
		}
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		if previousKey != "" && previousKey != apiKey {
			s.ScrubSQLiteWAL()
		}
		return site.ID, nil
	}
	cleanKey := sanitizeSiteKey(site.ProtocolMode, site.BaseURL, site.APIKey)
	return s.db.InsertReturningID(`
		INSERT INTO ai_provider_sites (
			name, base_url, api_key, protocol_mode, region,
			supported_models_json, model_mapping_json, model_prices_json, allow_any_model,
			priority, enabled, source, scope_type, project_keys, group_name, lock_models,
			last_check_status, last_check_msg, last_check_at, remark, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		site.Name, site.BaseURL, cleanKey, site.ProtocolMode, site.Region,
		string(modelsB), string(mapB), string(pricesB), boolToInt(site.AllowAnyModel),
		site.Priority, boolToInt(site.Enabled), site.Source, site.ScopeType, string(projKeysB), site.GroupName, boolToInt(site.LockModels),
		site.LastCheckStatus, site.LastCheckMsg, site.LastCheckAt, site.Remark, now,
	)
}

// CleanupLegacyAiSites 原地自愈历史同步遗留的渠道名称尾巴与 JSON 数组方括号密钥（保留自定义项目/分组渠道名称）
func (s *Store) CleanupLegacyAiSites() error {
	rows, err := s.db.Query(`SELECT id, name, base_url, api_key, protocol_mode, scope_type, group_name, lock_models FROM ai_provider_sites`)
	if err != nil {
		return err
	}
	type legacyFix struct {
		id                                     int64
		name                                   string
		apiKey                                 string
		originalURL, originalName, originalKey string
	}
	var fixes []legacyFix
	for rows.Next() {
		var id int64
		var lockModels int
		var name, baseURL, rawKey, protocolMode, scopeType, groupName string
		if rows.Scan(&id, &name, &baseURL, &rawKey, &protocolMode, &scopeType, &groupName, &lockModels) != nil {
			continue
		}
		cleanName := name
		if !strings.EqualFold(strings.TrimSpace(scopeType), "project") && strings.TrimSpace(groupName) == "" && lockModels == 0 {
			cleanName = NormalizeDefaultSiteName(name, baseURL)
		}
		cleanKey := sanitizeSiteKey(protocolMode, baseURL, rawKey)
		if cleanName != name || cleanKey != rawKey {
			fixes = append(fixes, legacyFix{id: id, name: cleanName, apiKey: cleanKey, originalURL: baseURL, originalName: name, originalKey: rawKey})
		}
	}
	rows.Close()
	for _, f := range fixes {
		if _, err := s.db.Exec(`UPDATE ai_provider_sites SET name = ?, api_key = ? WHERE id = ? AND base_url = ? AND name = ? AND api_key = ?`, f.name, f.apiKey, f.id, f.originalURL, f.originalName, f.originalKey); err != nil {
			return err
		}
	}
	if len(fixes) > 0 {
		s.ScrubSQLiteWAL()
	}
	return nil
}

// ScrubSQLiteWAL 截断 SQLite WAL 日志并触发空闲页回收，防止旧渠道密钥明文残留在磁盘日志中。
func (s *Store) ScrubSQLiteWAL() {
	if s == nil || s.db == nil || s.dialect != DialectSQLite {
		return
	}
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
}

// CalibrateAiSiteModels 只更新模型校准字段；并发编辑过的站点在下轮校准读取。
func (s *Store) CalibrateAiSiteModels(site model.AiProviderSite) error {
	models, err := json.Marshal(site.SupportedModels)
	if err != nil {
		return err
	}
	mapping, err := json.Marshal(site.ModelMapping)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE ai_provider_sites SET supported_models_json=?, model_mapping_json=?, allow_any_model=?, priority=?, updated_at=? WHERE id=? AND base_url=? AND updated_at=?`, string(models), string(mapping), boolToInt(site.AllowAnyModel), site.Priority, time.Now().UnixMilli(), site.ID, site.BaseURL, site.UpdatedAt)
	return err
}

func (s *Store) UpdateAiSiteCheck(id int64, status, msg string, discoveredModels []string) error {
	now := time.Now().UnixMilli()
	if len(discoveredModels) > 0 {
		modelsB, _ := json.Marshal(discoveredModels)
		_, err := s.db.Exec(`
			UPDATE ai_provider_sites
			SET last_check_status = ?, last_check_msg = ?, last_check_at = ?, supported_models_json = ?, updated_at = ?
			WHERE id = ?`,
			status, msg, now, string(modelsB), now, id,
		)
		return err
	}
	_, err := s.db.Exec(`
		UPDATE ai_provider_sites
		SET last_check_status = ?, last_check_msg = ?, last_check_at = ?, updated_at = ?
		WHERE id = ?`,
		status, msg, now, now, id,
	)
	return err
}

func (s *Store) DeleteAiProviderSite(id int64) error {
	_, err := s.db.Exec(`DELETE FROM ai_provider_sites WHERE id = ?`, id)
	if err == nil {
		s.ScrubSQLiteWAL()
	}
	return err
}

const aiModelCols = `id, model_id, display_name, modality, vendor, scope_type, project_keys, fixed_resolution, fixed_quality, region_note, pe_enabled, aliases_json, spec_json, enabled, sort_order, updated_at`

func scanAiModel(scanner interface{ Scan(dest ...any) error }) (model.AiModelCatalogItem, error) {
	var m model.AiModelCatalogItem
	var projCSV, aliasesJSON, specJSON string
	var peEn, enabled int
	err := scanner.Scan(
		&m.ID, &m.ModelID, &m.DisplayName, &m.Modality, &m.Vendor,
		&m.ScopeType, &projCSV, &m.FixedResolution, &m.FixedQuality, &m.RegionNote,
		&peEn, &aliasesJSON, &specJSON, &enabled, &m.SortOrder, &m.UpdatedAt,
	)
	if err != nil {
		return m, err
	}
	m.PEEnabled = peEn == 1
	m.Enabled = enabled == 1
	m.ScopeType, m.ProjectKeys, _ = NormalizeAiCenterScope(m.ScopeType, splitProjectKeysCSV(projCSV), "")
	_ = json.Unmarshal([]byte(aliasesJSON), &m.Aliases)
	if m.Aliases == nil {
		m.Aliases = []string{}
	}
	_ = json.Unmarshal([]byte(specJSON), &m.Spec)
	if m.Spec == nil {
		m.Spec = map[string]any{}
	}
	m.PreferredSiteIDs = extractPreferredSiteIDs(m.Spec)
	if len(m.PreferredSiteIDs) > 0 {
		m.PreferredSiteID = m.PreferredSiteIDs[0]
	}
	return m, nil
}

func normalizePreferredSiteIDs(ids []int64, single int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids)+1)
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 && single > 0 {
		out = append(out, single)
	}
	return out
}

func extractPreferredSiteIDs(spec map[string]any) []int64 {
	if len(spec) == 0 {
		return nil
	}
	seen := map[int64]bool{}
	out := []int64{}
	appendID := func(v any) {
		var id int64
		switch n := v.(type) {
		case int64:
			id = n
		case int:
			id = int64(n)
		case float64:
			id = int64(n)
		}
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if rawList, ok := spec["preferredSiteIds"]; ok {
		switch arr := rawList.(type) {
		case []int64:
			for _, v := range arr {
				appendID(v)
			}
		case []any:
			for _, v := range arr {
				appendID(v)
			}
		}
	}
	if len(out) == 0 {
		if rawSingle, ok := spec["preferredSiteId"]; ok {
			appendID(rawSingle)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Store) ListAiModels() ([]model.AiModelCatalogItem, error) {
	rows, err := s.db.Query(`SELECT ` + aiModelCols + ` FROM ai_model_catalog ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AiModelCatalogItem, 0)
	for rows.Next() {
		item, scanErr := scanAiModel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) GetAiModelByID(id int64) (*model.AiModelCatalogItem, error) {
	row := s.db.QueryRow(`SELECT `+aiModelCols+` FROM ai_model_catalog WHERE id = ?`, id)
	item, err := scanAiModel(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (s *Store) SaveAiModel(m model.AiModelCatalogItem) (int64, error) {
	now := time.Now().UnixMilli()
	m.ModelID = strings.TrimSpace(m.ModelID)
	m.DisplayName = strings.TrimSpace(m.DisplayName)
	if m.DisplayName == "" {
		m.DisplayName = m.ModelID
	}
	m.ScopeType, m.ProjectKeys, _ = NormalizeAiCenterScope(m.ScopeType, m.ProjectKeys, "")
	if m.Aliases == nil {
		m.Aliases = []string{}
	}
	if m.Spec == nil {
		m.Spec = map[string]any{}
	}
	if m.PreferredSiteIDs != nil || m.PreferredSiteID > 0 {
		prefs := normalizePreferredSiteIDs(m.PreferredSiteIDs, m.PreferredSiteID)
		if len(prefs) > 0 {
			m.Spec["preferredSiteIds"] = prefs
			m.Spec["preferredSiteId"] = prefs[0]
		} else {
			delete(m.Spec, "preferredSiteIds")
			delete(m.Spec, "preferredSiteId")
		}
	}
	aliasesB, _ := json.Marshal(m.Aliases)
	specB, _ := json.Marshal(m.Spec)
	projCSV := strings.Join(m.ProjectKeys, ",")
	if m.SortOrder <= 0 {
		m.SortOrder = 100
	}

	if m.ID > 0 {
		_, err := s.db.Exec(`
			UPDATE ai_model_catalog
			SET model_id = ?, display_name = ?, modality = ?, vendor = ?, scope_type = ?, project_keys = ?,
			    fixed_resolution = ?, fixed_quality = ?, region_note = ?, pe_enabled = ?,
			    aliases_json = ?, spec_json = ?, enabled = ?, sort_order = ?, updated_at = ?
			WHERE id = ?`,
			m.ModelID, m.DisplayName, m.Modality, m.Vendor, m.ScopeType, projCSV,
			m.FixedResolution, m.FixedQuality, m.RegionNote, boolToInt(m.PEEnabled),
			string(aliasesB), string(specB), boolToInt(m.Enabled), m.SortOrder, now, m.ID,
		)
		return m.ID, err
	}
	_, err := s.db.Exec(`
		INSERT INTO ai_model_catalog (
			model_id, display_name, modality, vendor, scope_type, project_keys,
			fixed_resolution, fixed_quality, region_note, pe_enabled, aliases_json, spec_json, enabled, sort_order, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(model_id) DO UPDATE SET
			display_name = excluded.display_name,
			modality = excluded.modality,
			vendor = excluded.vendor,
			fixed_resolution = excluded.fixed_resolution,
			fixed_quality = excluded.fixed_quality,
			region_note = excluded.region_note,
			pe_enabled = excluded.pe_enabled,
			aliases_json = excluded.aliases_json,
			spec_json = excluded.spec_json,
			sort_order = excluded.sort_order,
			updated_at = excluded.updated_at`,
		m.ModelID, m.DisplayName, m.Modality, m.Vendor, m.ScopeType, projCSV,
		m.FixedResolution, m.FixedQuality, m.RegionNote, boolToInt(m.PEEnabled),
		string(aliasesB), string(specB), boolToInt(m.Enabled), m.SortOrder, now,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	_ = s.db.QueryRow(`SELECT id FROM ai_model_catalog WHERE model_id = ?`, m.ModelID).Scan(&id)
	return id, nil
}

func (s *Store) DeleteAiModel(id int64) error {
	_, err := s.db.Exec(`DELETE FROM ai_model_catalog WHERE id = ?`, id)
	return err
}

const aiTaskCols = `task_id, modality, scope_type, project_key, model_id, wire_model, site_id, site_name, site_base_url, upstream_task_id, submit_url, poll_url, status, progress, pe_enabled, pe_mode, raw_prompt, final_prompt, request_json, result_urls_json, result_text, raw_response_json, error_msg, duration_ms, poll_count, last_polled_at, created_by, owner_subject, estimated_cost_rmb, created_at, updated_at`

func scanAiTask(scanner interface{ Scan(dest ...any) error }) (model.AiTask, error) {
	var t model.AiTask
	var urlsJSON string
	var peEn int
	err := scanner.Scan(
		&t.TaskID, &t.Modality, &t.ScopeType, &t.ProjectKey, &t.ModelID, &t.WireModel,
		&t.SiteID, &t.SiteName, &t.SiteBaseURL, &t.UpstreamTaskID, &t.SubmitURL, &t.PollURL,
		&t.Status, &t.Progress, &peEn, &t.PEMode, &t.RawPrompt, &t.FinalPrompt,
		&t.RequestJSON, &urlsJSON, &t.ResultText, &t.RawResponse, &t.ErrorMsg,
		&t.DurationMs, &t.PollCount, &t.LastPolledAt, &t.CreatedBy, &t.OwnerSubject, &t.EstimatedCostRMB, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	t.PEEnabled = peEn == 1
	_ = json.Unmarshal([]byte(urlsJSON), &t.ResultURLs)
	if t.ResultURLs == nil {
		t.ResultURLs = []string{}
	}
	return t, nil
}

// SetAiTaskObserver 注册 AI 任务保存回调，用于在任务成功落库后实时写入统一算力账单。
func (s *Store) SetAiTaskObserver(fn func(model.AiTask)) {
	if s == nil {
		return
	}
	s.aiTaskMu.Lock()
	s.onAiTaskSaved = fn
	s.aiTaskMu.Unlock()
}

func sanitizeUTF8Text(s string) string {
	if s == "" {
		return ""
	}
	if strings.ContainsRune(s, 0) {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	return strings.ToValidUTF8(s, "")
}

func (s *Store) SaveAiTask(t model.AiTask) error {
	now := time.Now().UnixMilli()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.ResultURLs == nil {
		t.ResultURLs = []string{}
	}
	urlsB, _ := json.Marshal(t.ResultURLs)
	t.RawPrompt = sanitizeUTF8Text(t.RawPrompt)
	t.FinalPrompt = sanitizeUTF8Text(t.FinalPrompt)
	t.RequestJSON = sanitizeUTF8Text(t.RequestJSON)
	t.ResultText = sanitizeUTF8Text(t.ResultText)
	t.RawResponse = sanitizeUTF8Text(t.RawResponse)
	t.ErrorMsg = sanitizeUTF8Text(t.ErrorMsg)
	if t.RequestJSON == "" {
		t.RequestJSON = "{}"
	}
	if t.RawResponse == "" {
		t.RawResponse = "{}"
	}
	res, err := s.db.Exec(`
		INSERT INTO ai_tasks (
			task_id, modality, scope_type, project_key, model_id, wire_model,
			site_id, site_name, site_base_url, upstream_task_id, submit_url, poll_url,
			status, progress, pe_enabled, pe_mode, raw_prompt, final_prompt,
			request_json, result_urls_json, result_text, raw_response_json, error_msg,
			duration_ms, poll_count, last_polled_at, created_by, owner_subject, estimated_cost_rmb, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(task_id) DO UPDATE SET
			wire_model = excluded.wire_model,
			site_id = excluded.site_id,
			site_name = excluded.site_name,
			site_base_url = excluded.site_base_url,
			upstream_task_id = excluded.upstream_task_id,
			submit_url = excluded.submit_url,
			poll_url = excluded.poll_url,
			status = excluded.status,
			progress = excluded.progress,
			pe_enabled = excluded.pe_enabled,
			pe_mode = excluded.pe_mode,
			raw_prompt = excluded.raw_prompt,
			final_prompt = excluded.final_prompt,
			request_json = excluded.request_json,
			result_urls_json = excluded.result_urls_json,
			result_text = excluded.result_text,
			raw_response_json = excluded.raw_response_json,
			error_msg = excluded.error_msg,
			duration_ms = excluded.duration_ms,
			poll_count = excluded.poll_count,
			last_polled_at = excluded.last_polled_at,
			estimated_cost_rmb = CASE WHEN excluded.estimated_cost_rmb > 0 THEN excluded.estimated_cost_rmb ELSE ai_tasks.estimated_cost_rmb END,
			updated_at = excluded.updated_at
		WHERE ai_tasks.status NOT IN ('SUCCEEDED', 'FAILED')`,
		t.TaskID, t.Modality, t.ScopeType, t.ProjectKey, t.ModelID, t.WireModel,
		t.SiteID, t.SiteName, t.SiteBaseURL, t.UpstreamTaskID, t.SubmitURL, t.PollURL,
		t.Status, t.Progress, boolToInt(t.PEEnabled), t.PEMode, t.RawPrompt, t.FinalPrompt,
		t.RequestJSON, string(urlsB), t.ResultText, t.RawResponse, t.ErrorMsg,
		t.DurationMs, t.PollCount, t.LastPolledAt, t.CreatedBy, t.OwnerSubject, t.EstimatedCostRMB, t.CreatedAt, t.UpdatedAt,
	)
	if err == nil {
		shouldNotify := true
		if res != nil {
			if affected, affErr := res.RowsAffected(); affErr == nil && affected == 0 {
				shouldNotify = false
			}
		}
		if shouldNotify {
			switch strings.ToUpper(strings.TrimSpace(t.Status)) {
			case "PENDING", "RUNNING", "SUCCEEDED", "FAILED":
				s.aiTaskMu.RLock()
				observer := s.onAiTaskSaved
				s.aiTaskMu.RUnlock()
				if observer != nil {
					observer(t)
				}
			}
		}
	}
	return err
}

func (s *Store) GetAiTask(idOrUpstream string) (*model.AiTask, error) {
	q := strings.TrimSpace(idOrUpstream)
	if q == "" {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+aiTaskCols+` FROM ai_tasks WHERE task_id = ? OR upstream_task_id = ? ORDER BY created_at DESC LIMIT 1`, q, q)
	t, err := scanAiTask(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

func (s *Store) ListAiTasks(modality, status, keyword string, limit int) ([]model.AiTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	conds := []string{"1=1"}
	args := []any{}
	if m := strings.TrimSpace(modality); m != "" && m != "all" {
		conds = append(conds, "modality = ?")
		args = append(args, m)
	}
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		conds = append(conds, "status = ?")
		args = append(args, st)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		conds = append(conds, "(task_id LIKE ? OR upstream_task_id LIKE ? OR model_id LIKE ? OR raw_prompt LIKE ? OR site_name LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	args = append(args, limit)
	rows, err := s.db.Query(`SELECT `+aiTaskCols+` FROM ai_tasks WHERE `+strings.Join(conds, " AND ")+` ORDER BY created_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AiTask, 0)
	for rows.Next() {
		t, scanErr := scanAiTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) ListPendingAiTasks(limit int) ([]model.AiTask, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(`
		SELECT `+aiTaskCols+` FROM ai_tasks
		WHERE status IN ('PENDING', 'RUNNING') AND upstream_task_id <> ''
		ORDER BY last_polled_at ASC, created_at ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AiTask, 0)
	for rows.Next() {
		t, scanErr := scanAiTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, t)
	}
	return out, nil
}

// ListAllSucceededAiTasksForBilling 按时间升序分页/全量读取所有已成功的 AI 任务，用于历史算力账单幂等回填。
func (s *Store) ListAllSucceededAiTasksForBilling() ([]model.AiTask, error) {
	rows, err := s.db.Query(`
		SELECT ` + aiTaskCols + ` FROM ai_tasks
		WHERE status = 'SUCCEEDED'
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.AiTask, 0)
	for rows.Next() {
		t, scanErr := scanAiTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, t)
	}
	return out, nil
}
