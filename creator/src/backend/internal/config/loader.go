package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
)

const DefaultGatewayURL = gatewaydomain.DefaultComflyBaseURL

// Policy groups process-wide budgets. Long-running generation has its own budget.
type Policy struct {
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration
	SettlementTimeout time.Duration
}

var policyDefaults = map[string]time.Duration{
	"BEIKE_READ_HEADER_TIMEOUT": 10 * time.Second,
	"BEIKE_SHUTDOWN_TIMEOUT":    5 * time.Second,
	"BEIKE_SETTLEMENT_TIMEOUT":  15 * time.Second,
	"BEIKE_DEPTH_ENV_TIMEOUT":   2 * time.Minute,
	// Keep validating these fields in existing explicit configuration files.
	"BEIKE_IMAGE_TASK_TIMEOUT":         20 * time.Minute,
	"BEIKE_IMAGE_POLL_INTERVAL":        2 * time.Second,
	"BEIKE_VIDEO_POLL_INITIAL":         3 * time.Second,
	"BEIKE_VIDEO_POLL_INTERVAL":        5 * time.Second,
	"BEIKE_VIDEO_POLL_BACKOFF":         15 * time.Second,
	"BEIKE_MEDIA_JOB_TIMEOUT":          2 * time.Hour,
	"BEIKE_CATEGORY_SKILL_TIMEOUT":     2 * time.Hour,
	"BEIKE_MEDIA_JOB_FINALIZE_TIMEOUT": 5 * time.Second,
	"BEIKE_DECONSTRUCT_STORE_TIMEOUT":  15 * time.Second,
	"BEIKE_DECONSTRUCT_IMAGE_TIMEOUT":  20 * time.Second,
	"BEIKE_WORKER_DRAIN_TIMEOUT":       5 * time.Second,
	"BEIKE_MAINTENANCE_INTERVAL":       time.Minute,
	"BEIKE_MAINTENANCE_IO_TIMEOUT":     30 * time.Second,
	"BEIKE_ORPHAN_GENERATION_AGE":      25 * time.Minute,
	"BEIKE_PENDING_RECEIPT_AGE":        15 * time.Minute,
	"BEIKE_ORPHAN_RESERVATION_AGE":     30 * time.Minute,
}

// Environment reads the startup snapshot. Programmatic Config literals retain
// the historic environment fallback; production entrypoints must call Load.
func (c Config) Environment(key string) string {
	if c.values != nil {
		return c.values[key]
	}
	return os.Getenv(key)
}

// Sources reports the names and origins of explicit settings, without their values.
func (c Config) Sources() map[string]string {
	return maps.Clone(c.sources)
}

func (c Config) GatewayURL() string {
	if value := strings.TrimSpace(c.Environment("AI_DRAWING_BASE_URL")); value != "" {
		return value
	}
	return DefaultGatewayURL
}

func (c Config) Budget(key string) time.Duration {
	if value, err := time.ParseDuration(c.Environment(key)); err == nil && value > 0 {
		return value
	}
	return policyDefaults[key]
}

// Load captures environment once and validates before any database or listener
// is opened. File values use the same names and schema as environment variables.
func Load() (Config, error) {
	return load("")
}

// LoadEmbedded 在校验前选用宿主分配给创作引擎的 SQLite，管理库连接仅供宿主使用。
func LoadEmbedded(databasePath string) (Config, error) {
	path := filepath.ToSlash(databasePath)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return load((&url.URL{Scheme: "file", Path: path}).String())
}

func load(embeddedDatabaseURL string) (Config, error) {
	root, err := os.Getwd()
	if err != nil {
		return Config{}, errors.New("无法确定应用根目录")
	}
	values := make(map[string]string)
	sources := make(map[string]string)
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = value
			if knownFileKey(key) {
				sources[key] = "environment"
			}
		}
	}
	if err := mergeConfigFile(root, values); err != nil {
		return Config{}, err
	}
	for key := range values {
		if _, explicit := sources[key]; !explicit && knownFileKey(key) {
			sources[key] = "file"
		}
	}
	if embeddedDatabaseURL != "" {
		values["DATABASE_URL"] = embeddedDatabaseURL
		sources["DATABASE_URL"] = "host"
	}
	values["BEIKE_DEFAULT_DATA_DIR"] = DefaultAppDataDir()
	cfg, err := loadValues(root, values)
	cfg.sources = sources
	return cfg, err
}

func mergeConfigFile(root string, values map[string]string) error {
	name := strings.TrimSpace(values["BEIKE_CONFIG_FILE"])
	if name == "" {
		return nil
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	file, err := os.Open(name)
	if err != nil {
		return errors.New("BEIKE_CONFIG_FILE 无法读取")
	}
	defer file.Close()
	const maxConfigBytes = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(raw) > maxConfigBytes {
		return errors.New("BEIKE_CONFIG_FILE 无法读取或超过 1 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var defaults map[string]string
	if err := decoder.Decode(&defaults); err != nil || defaults == nil {
		return errors.New("BEIKE_CONFIG_FILE 必须是配置名称到字符串的 JSON 对象")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return errors.New("BEIKE_CONFIG_FILE 包含多余内容或超过 1 MiB")
	}
	for key, value := range defaults {
		switch key {
		case "SMTP_HOST", "SMTP_PORT", "SMTP_SECURE", "SMTP_USER", "SMTP_PASS", "SMTP_FROM":
			// 忽略旧配置文件的邮件设置。
			continue
		case "EXTERNAL_SCRAPER_ID", "EXTERNAL_SCRAPER_SECRET", "QIYUN_APP_ID", "QIYUN_APP_KEY":
			// Older explicit configuration files can still load without enabling these providers.
			continue
		}
		if !knownFileKey(key) {
			return fmt.Errorf("BEIKE_CONFIG_FILE 未知配置项 %s", key)
		}
		if _, present := values[key]; !present {
			values[key] = value
		}
	}
	return nil
}

func knownFileKey(key string) bool {
	if _, ok := policyDefaults[key]; ok {
		return true
	}
	switch key {
	case "PORT", "HOSTNAME", "NODE_ENV", "LOCAL_ACCESS_TOKEN", "ADMIN_ACCESS_TOKEN", "BEIKE_PUBLIC_WEB",
		"CANVAS_MCP_TOKEN", "CANVAS_MCP_WORKSPACE_ID", "CANVAS_PUBLIC_URL", "WEB_DIST_DIR", "DATABASE_URL",
		"PUBLIC_WEB_ORIGIN", "PUBLIC_WEB_ORIGINS", "BEIKE_ADMIN_USERNAME", "BEIKE_ADMIN_PASSWORD_HASH",
		"BEIKE_RELAY_SECRET", "BEIKE_RELAY_PREVIOUS_SECRETS",
		"AZHUO_DATA_DIR", "AZHUO_CACHE_DIR", "AI_DRAWING_BASE_URL", "AI_DRAWING_API_KEY", "ALLOW_CUSTOM_BASE_URL",
		"AI_DRAWING_API_BASE_URL", "AI_API_BASE", "AI_BASE_URL", "WANBANG_API_KEY", "WANBANG_API_SECRET",
		"FAL_BASE_URL", "FAL_KEY", "FAL_API_KEY", "DEPTH_VIDEO_PYTHON", "OCR_PYTHON", "BEIKE_MODELS_DIR",
		"JIMENG_ACCESS_KEY_ID", "JIMENG_SECRET_ACCESS_KEY", "RUNNINGHUB_API_KEY", "MESHY_API_KEY",
		"BEIKE_LOG_LEVEL", "BEIKE_PRICING_URL", "AZHUO_STORAGE_DIR", "AZHUO_TMP_DIR",
		"STORAGE_ENABLED", "STORAGE_PERSIST_RESULTS", "STORAGE_FALLBACK_LOCAL", "STORAGE_PROVIDER", "STORAGE_API_PREFIX", "STORAGE_MATERIALS_PREFIX", "STORAGE_JD_PREFIX",
		"R2_ACCOUNT_ID", "CLOUDFLARE_ACCOUNT_ID", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY", "R2_BUCKET_NAME", "R2_PUBLIC_DOMAIN",
		"TOS_REGION", "TOS_ENDPOINT", "TOS_BUCKET", "TOS_BUCKET_NAME", "TOS_ACCESS_KEY_ID", "TOS_ACCESS_KEY", "TOS_SECRET_ACCESS_KEY", "TOS_SECRET_KEY", "TOS_PUBLIC_DOMAIN",
		"S3_ENDPOINT", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_BUCKET_NAME", "S3_BUCKET", "S3_PUBLIC_DOMAIN", "S3_REGION",
		"QINIU_ZONE", "AI_GATEWAY_URL",
		"OPENAI_BASE_URL", "OPENAI_API_BASE", "ANTHROPIC_BASE_URL", "GEMINI_BASE_URL", "DEEPSEEK_BASE_URL",
		"MIDJOURNEY_BASE_URL", "COMFYUI_BASE_URL", "ONEAPI_BASE_URL", "NEWAPI_BASE_URL":
		return true
	}
	return false
}

func loadValues(root string, values map[string]string) (Config, error) {
	read := func(key, fallback string) string {
		if value := strings.TrimSpace(values[key]); value != "" {
			return value
		}
		return fallback
	}
	port, err := configPort(read("PORT", "3000"), "PORT")
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Hostname: read("HOSTNAME", "127.0.0.1"), Port: port, NodeEnv: read("NODE_ENV", "development"),
		AccessToken: read("LOCAL_ACCESS_TOKEN", ""), AdminToken: read("ADMIN_ACCESS_TOKEN", ""),
		PublicWeb:      read("BEIKE_PUBLIC_WEB", "") == "1",
		CanvasMCPToken: read("CANVAS_MCP_TOKEN", ""), CanvasMCPWorkspace: read("CANVAS_MCP_WORKSPACE_ID", ""),
		CanvasPublicURL: read("CANVAS_PUBLIC_URL", ""), WebDistDir: read("WEB_DIST_DIR", ""),
		DatabaseURL: read("DATABASE_URL", ""), Root: root,
		ExtraOrigins:  splitOrigins(read("PUBLIC_WEB_ORIGIN", read("PUBLIC_WEB_ORIGINS", ""))),
		AdminUsername: read("BEIKE_ADMIN_USERNAME", "jinzhuo"), AdminPasswordHash: read("BEIKE_ADMIN_PASSWORD_HASH", ""),
		RelaySecretKey: read("BEIKE_RELAY_SECRET", ""), values: values,
	}
	if raw := read("BEIKE_RELAY_PREVIOUS_SECRETS", ""); raw != "" {
		var previous []string
		if err := json.Unmarshal([]byte(raw), &previous); err != nil || previous == nil {
			return Config{}, errors.New("BEIKE_RELAY_PREVIOUS_SECRETS 必须是历史密钥字符串的 JSON 数组")
		}
		for _, value := range previous {
			key := strings.TrimSpace(value)
			if key == "" {
				return Config{}, errors.New("BEIKE_RELAY_PREVIOUS_SECRETS 包含无效历史密钥")
			}
			cfg.PreviousRelayKeys = append(cfg.PreviousRelayKeys, key)
		}
	}
	if cfg.AccessToken == "" && !cfg.Production() {
		cfg.AccessToken = "azhuo-local-dev"
	}
	cfg.DatabasePath = cfg.SQLiteFile()
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	cfg.Policy = Policy{
		ReadHeaderTimeout: cfg.Budget("BEIKE_READ_HEADER_TIMEOUT"), ShutdownTimeout: cfg.Budget("BEIKE_SHUTDOWN_TIMEOUT"),
		SettlementTimeout: cfg.Budget("BEIKE_SETTLEMENT_TIMEOUT"),
	}
	return cfg, nil
}

func configPort(value, key string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%s 必须是 1–65535 的整数", key)
	}
	return port, nil
}

func (c Config) validate() error {
	for key, choices := range map[string][]string{
		"NODE_ENV":         {"", "development", "test", "production"},
		"BEIKE_PUBLIC_WEB": {"", "0", "1"}, "ALLOW_CUSTOM_BASE_URL": {"", "true", "false"},
		"BEIKE_LOG_LEVEL": {"", "debug", "info", "warn", "error"},
	} {
		value := strings.TrimSpace(c.Environment(key))
		valid := false
		for _, choice := range choices {
			valid = valid || value == choice
		}
		if !valid {
			return fmt.Errorf("%s 不是支持的配置值", key)
		}
	}
	if strings.ContainsAny(c.Hostname, " /\\\t\r\n") {
		return errors.New("HOSTNAME 必须是主机名或 IP 地址")
	}
	if c.DatabaseURL != "" && c.DatabasePath == "" {
		return errors.New("DATABASE_URL 必须是有效的 SQLite 文件路径")
	}
	for _, key := range []string{"AI_DRAWING_BASE_URL", "FAL_BASE_URL", "CANVAS_PUBLIC_URL", "BEIKE_PRICING_URL"} {
		if raw := strings.TrimSpace(c.Environment(key)); raw != "" && !validHTTPURL(raw) {
			return fmt.Errorf("%s 必须是无内嵌凭据的 HTTP(S) URL", key)
		}
	}
	if err := c.validateStorage(); err != nil {
		return err
	}
	for _, origin := range c.ExtraOrigins {
		parsed, err := url.Parse(origin)
		if err != nil || !validHTTPURL(origin) || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return errors.New("PUBLIC_WEB_ORIGIN(S) 必须是有效的 HTTP(S) origin")
		}
	}
	for key := range policyDefaults {
		if raw := strings.TrimSpace(c.Environment(key)); raw != "" {
			if duration, err := time.ParseDuration(raw); err != nil || duration <= 0 || duration > 24*time.Hour {
				return fmt.Errorf("%s 必须是大于零且不超过 24h 的 Go 时长", key)
			}
		}
	}
	return nil
}

func (c Config) validateStorage() error {
	for _, key := range []string{"STORAGE_ENABLED", "STORAGE_PERSIST_RESULTS"} {
		switch strings.ToLower(strings.TrimSpace(c.Environment(key))) {
		case "", "true", "false", "1", "0":
		default:
			return fmt.Errorf("%s 必须为 true、false、1 或 0", key)
		}
	}
	for _, key := range []string{"S3_ENDPOINT", "S3_PUBLIC_DOMAIN", "R2_PUBLIC_DOMAIN", "TOS_ENDPOINT", "TOS_PUBLIC_DOMAIN"} {
		value := strings.TrimSpace(c.Environment(key))
		if value == "" {
			continue
		}
		if !strings.Contains(value, "://") {
			value = "https://" + value
		}
		if !validHTTPURL(value) {
			return fmt.Errorf("%s 必须是主机名或无内嵌凭据的 HTTP(S) URL", key)
		}
	}
	return nil
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}
