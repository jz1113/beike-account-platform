package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

// 目前仅美团小说业务具备标准三方供稿拉取接口；阿里夸克、京东业务均走表格/平台导入导出流程，不虚构拉取网关
var platformPullBizOrder = []string{
	"meituan_novel",
}

func isValidPlatformPullBiz(bizLine string) bool {
	return strings.TrimSpace(bizLine) == "meituan_novel"
}

// sanitizeGatewayHost 清理用户误填的协议头、多余路径与首尾空白，仅保留 host(:port)
func sanitizeGatewayHost(raw string) string {
	h := strings.TrimSpace(raw)
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	h = strings.TrimPrefix(h, "//")
	if idx := strings.IndexAny(h, "/?#"); idx >= 0 {
		h = h[:idx]
	}
	return strings.TrimRight(strings.TrimSpace(h), "/")
}

// ensurePlatformPullConfigs 清理非美团业务的残留假拉取配置，并幂等初始化 meituan_novel 网关配置
func (s *Store) ensurePlatformPullConfigs() {
	_, _ = s.db.Exec(`DELETE FROM platform_pull_configs WHERE biz_line <> 'meituan_novel'`)

	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM platform_pull_configs WHERE biz_line = 'meituan_novel'`).Scan(&exists); err != nil || exists > 0 {
		return
	}

	now := time.Now().UnixMilli()
	baseCfg, _ := s.GetConfig()
	baseSupplier := strings.TrimSpace(baseCfg.SupplierName)
	if baseSupplier == "" {
		baseSupplier = "贝壳AIGC内容管理平台"
	}
	baseProto := strings.ToLower(strings.TrimSpace(baseCfg.Protocol))
	if baseProto != "http" {
		baseProto = "https"
	}
	baseHost := sanitizeGatewayHost(baseCfg.Host)

	_, _ = s.db.Exec(`
		INSERT INTO platform_pull_configs (
			biz_line, enabled, supplier_name, supplier_code, protocol, host,
			auth_mode, app_key, app_secret, app_sever_auth_static_key,
			strict_sign_check, required_date_param, ip_whitelist, rate_limit_qps,
			contact_note, updated_at
		) VALUES ('meituan_novel', 1, ?, '', ?, ?, 'meituan_hmac_md5', '', ?, ?, ?, ?, '', 50, '', ?)
		ON CONFLICT (biz_line) DO NOTHING`,
		baseSupplier,
		baseProto,
		baseHost,
		baseCfg.AppSecret,
		baseCfg.AppSeverAuthStaticKey,
		boolToInt(baseCfg.StrictSignCheck),
		baseCfg.RequiredDateParam,
		now,
	)
}

func (s *Store) countReadyItemsByBiz(bizLine string) int {
	var cnt int
	if bizLine == "meituan_novel" {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM books WHERE published_to_meituan = 1`).Scan(&cnt)
	}
	return cnt
}

const platformPullSelectCols = `
	biz_line, enabled, supplier_name, supplier_code, protocol, host,
	auth_mode, app_key, app_secret, app_sever_auth_static_key,
	strict_sign_check, required_date_param, ip_whitelist, rate_limit_qps,
	contact_note, updated_at
`

func scanPlatformPullConfig(sc interface{ Scan(dest ...any) error }) (model.PlatformPullConfig, error) {
	var cfg model.PlatformPullConfig
	var enabledInt, strictInt int
	err := sc.Scan(
		&cfg.BizLine,
		&enabledInt,
		&cfg.SupplierName,
		&cfg.SupplierCode,
		&cfg.Protocol,
		&cfg.Host,
		&cfg.AuthMode,
		&cfg.AppKey,
		&cfg.AppSecret,
		&cfg.AppSeverAuthStaticKey,
		&strictInt,
		&cfg.RequiredDateParam,
		&cfg.IPWhitelist,
		&cfg.RateLimitQps,
		&cfg.ContactNote,
		&cfg.UpdatedAt,
	)
	if err != nil {
		return cfg, err
	}
	cfg.Enabled = enabledInt == 1
	cfg.StrictSignCheck = strictInt == 1
	if cfg.RateLimitQps <= 0 {
		cfg.RateLimitQps = 50
	}
	return cfg, nil
}

// GetPlatformPullConfig 查询指定已开通三方拉取网关的业务配置
func (s *Store) GetPlatformPullConfig(bizLine string) (*model.PlatformPullConfig, error) {
	bizLine = strings.TrimSpace(bizLine)
	if !isValidPlatformPullBiz(bizLine) {
		return nil, errors.New("该业务暂未开通标准三方拉取网关")
	}
	row := s.db.QueryRow(`SELECT `+platformPullSelectCols+` FROM platform_pull_configs WHERE biz_line = ?`, bizLine)
	cfg, err := scanPlatformPullConfig(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.ensurePlatformPullConfigs()
			row = s.db.QueryRow(`SELECT `+platformPullSelectCols+` FROM platform_pull_configs WHERE biz_line = ?`, bizLine)
			cfg, err = scanPlatformPullConfig(row)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	cfg.ReadyCount = s.countReadyItemsByBiz(bizLine)
	return &cfg, nil
}

// ListPlatformPullConfigs 返回当前已开通标准三方拉取网关的业务配置列表
func (s *Store) ListPlatformPullConfigs() ([]model.PlatformPullConfig, error) {
	s.ensurePlatformPullConfigs()
	out := make([]model.PlatformPullConfig, 0, len(platformPullBizOrder))
	for _, bizLine := range platformPullBizOrder {
		cfg, err := s.GetPlatformPullConfig(bizLine)
		if err != nil {
			return nil, err
		}
		out = append(out, *cfg)
	}
	return out, nil
}

// SavePlatformPullConfig 保存拉取网关配置并同步写回 configs(id=1) 与美团凭证条
func (s *Store) SavePlatformPullConfig(cfg model.PlatformPullConfig) (*model.PlatformPullConfig, error) {
	cfg.BizLine = strings.TrimSpace(cfg.BizLine)
	if !isValidPlatformPullBiz(cfg.BizLine) {
		return nil, errors.New("该业务暂未开通标准三方拉取网关")
	}
	cfg.SupplierName = strings.TrimSpace(cfg.SupplierName)
	if cfg.SupplierName == "" {
		return nil, errors.New("供应商签约主体名称不能为空")
	}
	cfg.SupplierCode = strings.TrimSpace(cfg.SupplierCode)
	proto := strings.ToLower(strings.TrimSpace(cfg.Protocol))
	if proto != "http" {
		proto = "https"
	}
	cfg.Protocol = proto
	cfg.Host = sanitizeGatewayHost(cfg.Host)
	cfg.AppKey = strings.TrimSpace(cfg.AppKey)
	cfg.AppSecret = strings.TrimSpace(cfg.AppSecret)
	cfg.AppSeverAuthStaticKey = strings.TrimSpace(cfg.AppSeverAuthStaticKey)
	cfg.RequiredDateParam = strings.TrimSpace(cfg.RequiredDateParam)
	cfg.IPWhitelist = strings.TrimSpace(cfg.IPWhitelist)
	cfg.ContactNote = strings.TrimSpace(cfg.ContactNote)
	if cfg.RateLimitQps <= 0 {
		cfg.RateLimitQps = 50
	}

	cfg.AuthMode = "meituan_hmac_md5"
	if cfg.AppSecret == "" || cfg.AppSeverAuthStaticKey == "" {
		return nil, errors.New("美团小说网关必须配置 APP_SECRET 与 appSeverAuthStaticKey")
	}

	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`
		INSERT INTO platform_pull_configs (
			biz_line, enabled, supplier_name, supplier_code, protocol, host,
			auth_mode, app_key, app_secret, app_sever_auth_static_key,
			strict_sign_check, required_date_param, ip_whitelist, rate_limit_qps,
			contact_note, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (biz_line) DO UPDATE SET
			enabled = excluded.enabled,
			supplier_name = excluded.supplier_name,
			supplier_code = excluded.supplier_code,
			protocol = excluded.protocol,
			host = excluded.host,
			auth_mode = excluded.auth_mode,
			app_key = excluded.app_key,
			app_secret = excluded.app_secret,
			app_sever_auth_static_key = excluded.app_sever_auth_static_key,
			strict_sign_check = excluded.strict_sign_check,
			required_date_param = excluded.required_date_param,
			ip_whitelist = excluded.ip_whitelist,
			rate_limit_qps = excluded.rate_limit_qps,
			contact_note = excluded.contact_note,
			updated_at = excluded.updated_at`,
		cfg.BizLine,
		boolToInt(cfg.Enabled),
		cfg.SupplierName,
		cfg.SupplierCode,
		cfg.Protocol,
		cfg.Host,
		cfg.AuthMode,
		cfg.AppKey,
		cfg.AppSecret,
		cfg.AppSeverAuthStaticKey,
		boolToInt(cfg.StrictSignCheck),
		cfg.RequiredDateParam,
		cfg.IPWhitelist,
		cfg.RateLimitQps,
		cfg.ContactNote,
		now,
	)
	if err != nil {
		return nil, err
	}

	_, _ = s.db.Exec(`
		UPDATE configs
		SET supplier_name = ?, protocol = ?, host = ?, app_secret = ?, app_sever_auth_static_key = ?, strict_sign_check = ?, required_date_param = ?
		WHERE id = 1`,
		cfg.SupplierName, cfg.Protocol, cfg.Host, cfg.AppSecret, cfg.AppSeverAuthStaticKey, boolToInt(cfg.StrictSignCheck), cfg.RequiredDateParam,
	)
	_, _ = s.db.Exec(`
		UPDATE tech_api_keys SET endpoint = ?, app_key = ?, app_secret = ?, updated_at = ?
		WHERE channel = '美团-小说业务'`,
		cfg.Protocol+"://"+cfg.Host, cfg.AppSeverAuthStaticKey, cfg.AppSecret, now,
	)

	return s.GetPlatformPullConfig(cfg.BizLine)
}
