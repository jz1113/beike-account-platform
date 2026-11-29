package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

// Profile is an account's public business state, independent of wire DTOs.
type Profile struct {
	ID, Email, Nickname, Status, WorkspaceID, ActiveKeyID string
	LastActiveAt, CreatedAt                               string
}

type Account struct {
	Profile
	PasswordHash string
}

type RegistrationPolicy struct {
	RequireEmailCodeOnRegister, SMTPConfigured bool
}

type KeyQuota struct {
	HasActiveKey                            bool
	KeyID, KeyPrefix, Status, ExpiresAt     string
	MicrosTotal, MicrosUsed, MicrosReserved int64
}

func (q KeyQuota) Available() int64 {
	return max(0, q.MicrosTotal-q.MicrosUsed-q.MicrosReserved)
}

type Identity struct{ UserID, Email, WorkspaceID, ActiveKeyID string }
type SessionIdentity struct {
	Identity
	Status    string
	ExpiresAt time.Time
}

type VerificationCode struct {
	ID, Hash  string
	Attempts  int
	ExpiresAt time.Time
}

type Session struct {
	ID, UserID, TokenHash, IP, UserAgent string
	CreatedAt, ExpiresAt                 time.Time
}

func RegistrationNickname(email, raw string) (string, error) {
	nickname := strings.TrimSpace(raw)
	if nickname == "" {
		nickname = strings.Split(email, "@")[0]
	}
	if utf8.RuneCountInString(nickname) > 40 {
		return "", errors.New("昵称长度不能超过 40 个字符")
	}
	return nickname, nil
}

// NormalizeEmail 规范化并校验邮箱地址格式。
func NormalizeEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" || len(trimmed) > 160 || strings.ContainsAny(trimmed, " \t\r\n<>") {
		return "", errors.New("请输入有效的邮箱地址")
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || parsed.Address != trimmed || !strings.Contains(trimmed, "@") {
		return "", errors.New("请输入有效的邮箱地址")
	}
	parts := strings.Split(trimmed, "@")
	if len(parts) != 2 || parts[0] == "" || !strings.Contains(parts[1], ".") {
		return "", errors.New("请输入有效的邮箱地址")
	}
	return trimmed, nil
}

// ValidatePassword 校验明文密码长度是否满足安全与 bcrypt 字节上限要求。
func ValidatePassword(password string) error {
	raw := []byte(password)
	if len(raw) < 8 || len(raw) > 72 {
		return errors.New("密码长度需在 8 到 72 字节之间")
	}
	return nil
}

// HashEmailCode 对邮箱、用途和验证码生成域隔离哈希。
func HashEmailCode(email, purpose, code string) string {
	payload := strings.ToLower(strings.TrimSpace(email)) + "|" + strings.TrimSpace(purpose) + "|" + strings.TrimSpace(code)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}
