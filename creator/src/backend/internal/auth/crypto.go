package auth

import (
	authdomain "beike.local/cloud/src/backend/internal/auth/domain"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"beike.local/cloud/src/backend/internal/config"
)

const (
	UserSessionCookieName  = "beike_user_session"
	AdminSessionCookieName = "beike_admin_session"

	UserSessionTTL         = 30 * 24 * time.Hour
	AdminSessionTTL        = 12 * time.Hour
	EmailCodeTTL           = 10 * time.Minute
	EmailCodeCooldown      = 60 * time.Second
	EmailCodeIPHourlyLimit = 20
	EmailCodeMaxAttempts   = 5
	AdminMaxFailures       = 5
	AdminLockDuration      = 15 * time.Minute
)

// bcryptSemaphore 限制进程内并发密码哈希校验数量，避免高并发登录耗尽服务器 CPU。
var bcryptSemaphore = make(chan struct{}, max(4, runtime.NumCPU()*2))

func acquireBcryptSlot() func() {
	bcryptSemaphore <- struct{}{}
	return func() { <-bcryptSemaphore }
}

// HashPassword 使用 bcrypt 对密码进行不可逆哈希。
func HashPassword(password string) (string, error) {
	if err := authdomain.ValidatePassword(password); err != nil {
		return "", err
	}
	release := acquireBcryptSlot()
	defer release()
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

// VerifyPassword 校验明文密码与 bcrypt 哈希是否匹配。
func VerifyPassword(hash, password string) bool {
	if strings.TrimSpace(hash) == "" || password == "" {
		return false
	}
	release := acquireBcryptSlot()
	defer release()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// NewID 生成带业务前缀的随机标识符。
func NewID(prefix string) (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(buf[:]), nil
}

// NewSessionToken 生成原始会话令牌及其 SHA-256 哈希。
func NewSessionToken() (raw string, hash string, err error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", err
	}
	raw = hex.EncodeToString(buf[:])
	return raw, HashToken(raw), nil
}

// HashToken 计算会话令牌的 SHA-256 十六进制摘要。
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// NewNumericCode 生成指定位数的密码学安全数字验证码。
func NewNumericCode(digits int) (string, error) {
	if digits <= 0 {
		digits = 6
	}
	var builder strings.Builder
	builder.Grow(digits)
	ten := big.NewInt(10)
	for i := 0; i < digits; i++ {
		n, err := rand.Int(rand.Reader, ten)
		if err != nil {
			return "", err
		}
		builder.WriteByte(byte('0' + n.Int64()))
	}
	return builder.String(), nil
}

// EqualConstantTime 对两个摘要字符串执行常量时间比对。
func EqualConstantTime(a, b string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// SecretMaterial 返回用于本地凭据加密的密钥材料（与管理员登录密码解耦，避免改密导致库内密文失效）。
func SecretMaterial(cfg config.Config) string {
	for _, candidate := range []string{cfg.RelaySecretKey, cfg.AccessToken} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func deriveAESKey(secretSource string) ([]byte, error) {
	if strings.TrimSpace(secretSource) == "" {
		return nil, errors.New("服务端未配置 BEIKE_RELAY_SECRET 或访问密钥，无法加密存储敏感凭据")
	}
	sum := sha256.Sum256([]byte("beike-cloud-graph:" + secretSource))
	return sum[:], nil
}

// EncryptSecret 使用 AES-256-GCM 加密敏感凭据。
func EncryptSecret(secretSource, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	key, err := deriveAESKey(secretSource)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptSecret 解密 AES-256-GCM 密文。
func DecryptSecret(secretSource, encoded string) (string, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return "", nil
	}
	if !strings.HasPrefix(trimmed, "v1:") {
		return "", errors.New("不支持的密文格式")
	}
	key, err := deriveAESKey(secretSource)
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "v1:"))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("密文长度无效")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("解密凭据失败: %w", err)
	}
	return string(plaintext), nil
}

func extractRemoteIP(remoteAddr string) (string, net.IP) {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return "", nil
	}
	host, _, err := net.SplitHostPort(trimmed)
	if err == nil {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			return ip.String(), ip
		}
		return host, nil
	}
	if ip := net.ParseIP(strings.Trim(trimmed, "[]")); ip != nil {
		return ip.String(), ip
	}
	return "", nil
}

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	raw := strings.TrimSpace(os.Getenv("BEIKE_TRUSTED_PROXIES"))
	if raw == "" {
		return false
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
			return true
		}
		if single := net.ParseIP(entry); single != nil && single.Equal(ip) {
			return true
		}
	}
	return false
}

func isPublicClientIP(ip net.IP) bool {
	return ip != nil &&
		!ip.IsLoopback() &&
		!ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() &&
		!ip.IsUnspecified()
}

// ClientIP 提取用于限流与锁定统计的规范化客户端 IP；仅在受信任的本机或配置反向代理转发时读取代理头。
func ClientIP(r *http.Request) string {
	remoteIP, parsedRemote := extractRemoteIP(r.RemoteAddr)
	if isTrustedProxyIP(parsedRemote) {
		forwardedParts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		realIP := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP")))

		// 1. 多跳反向代理场景下优先取 X-Forwarded-For 最右侧的公网客户端 IP。
		for i := len(forwardedParts) - 1; i >= 0; i-- {
			candidate := net.ParseIP(strings.TrimSpace(forwardedParts[i]))
			if candidate != nil && !isTrustedProxyIP(candidate) && isPublicClientIP(candidate) {
				return candidate.String()
			}
		}
		// 2. 其次采纳公网 X-Real-IP。
		if isPublicClientIP(realIP) {
			return realIP.String()
		}
		// 3. 内网或保留地址场景：优先取非受信代理的 X-Real-IP 或 X-Forwarded-For 末跳客户端 IP。
		if realIP != nil && !isTrustedProxyIP(realIP) {
			return realIP.String()
		}
		for i := len(forwardedParts) - 1; i >= 0; i-- {
			candidate := net.ParseIP(strings.TrimSpace(forwardedParts[i]))
			if candidate != nil && !isTrustedProxyIP(candidate) {
				return candidate.String()
			}
		}
		if realIP != nil {
			return realIP.String()
		}
		for _, part := range forwardedParts {
			if candidate := net.ParseIP(strings.TrimSpace(part)); candidate != nil {
				return candidate.String()
			}
		}
	}
	if remoteIP != "" {
		return remoteIP
	}
	return "unknown"
}
