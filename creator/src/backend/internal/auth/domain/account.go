package domain

import (
	"errors"
	"net/mail"
	"strings"
	"time"
)

// Profile is an account's public business state, independent of wire DTOs.
type Profile struct {
	ID, Email, Nickname, Status, WorkspaceID, ActiveKeyID string
	LastActiveAt, CreatedAt                               string
}

type Account struct {
	Profile
	PasswordHash          string
	LegacyEnterpriseLogin bool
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

type Session struct {
	ID, UserID, TokenHash, IP, UserAgent string
	CreatedAt, ExpiresAt                 time.Time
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
