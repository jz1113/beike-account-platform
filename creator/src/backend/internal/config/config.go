// Package config reads the Go API environment and resolves application data paths.
package config

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

const AppIdentifier = "com.azhuo.workbench"

type Config struct {
	Hostname    string
	Port        int
	NodeEnv     string
	AccessToken string
	AdminToken  string
	PublicWeb   bool

	CanvasMCPToken     string
	CanvasMCPWorkspace string
	CanvasPublicURL    string

	WebDistDir   string
	DatabasePath string
	DatabaseURL  string
	Root         string
	ExtraOrigins []string

	AdminUsername     string
	AdminPasswordHash string
	RelaySecretKey    string
	PreviousRelayKeys []string
	// 宿主身份派生材料保持原有来源，独立于可轮换的渠道凭据主密钥。
	EnterpriseIdentitySecret string

	// values is a private snapshot. Config literals retain legacy environment defaults.
	values     map[string]string
	sources    map[string]string
	Policy     Policy
	Enterprise EnterpriseBridge
}

// SetDefaultEnv 在配置快照未显式指定 key 时注入默认值，避免修改全局进程环境变量污染并发测试。
func (c *Config) SetDefaultEnv(key, value string) {
	if c == nil {
		return
	}
	k := strings.TrimSpace(key)
	v := strings.TrimSpace(value)
	if k == "" || v == "" {
		return
	}
	if c.values == nil {
		c.values = make(map[string]string)
	}
	if strings.TrimSpace(c.values[k]) == "" {
		c.values[k] = v
	}
}

func (c Config) Production() bool { return c.NodeEnv == "production" }

// IsPlaceholderToken 识别示例模板中的占位符和仅用于本机开发的公开令牌。
func IsPlaceholderToken(token string) bool {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "请改成随机长令牌", "请替换为_openssl_rand_hex_32_生成的64位随机字符串", "change-me", "changeme", "replace-me", "your-token-here", "example-token", "azhuo-local-dev":
		return true
	default:
		return false
	}
}

// ValidateProduction 在生产模式启动 HTTP 服务前校验访问令牌与管理员令牌不为占位符。
func (c Config) ValidateProduction() error {
	if !c.Production() {
		return nil
	}
	if strings.TrimSpace(c.AccessToken) == "" || IsPlaceholderToken(c.AccessToken) {
		return errors.New("LOCAL_ACCESS_TOKEN 未设置或仍为示例占位值，请先改为随机强令牌")
	}
	if IsPlaceholderToken(c.AdminToken) {
		return errors.New("ADMIN_ACCESS_TOKEN 仍为示例占位值，请改为独立强令牌或清空留空")
	}
	if IsPlaceholderToken(c.AdminPasswordHash) {
		return errors.New("BEIKE_ADMIN_PASSWORD_HASH 仍为示例占位值，请改为 bcrypt 哈希或清空留空")
	}
	if IsPlaceholderToken(c.RelaySecretKey) {
		return errors.New("BEIKE_RELAY_SECRET 仍为示例占位值，请改为独立强随机密钥或清空留空")
	}
	return nil
}

func (c Config) Addr() string { return net.JoinHostPort(c.Hostname, strconv.Itoa(c.Port)) }

func splitOrigins(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
