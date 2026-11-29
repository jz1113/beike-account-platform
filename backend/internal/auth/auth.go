package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Claims 登录令牌载荷（含角色、一级部门、授权子项目列表、供应商机构归属与令牌版本号）
type Claims struct {
	UserID          int64    `json:"uid"`
	Username        string   `json:"sub"`
	Role            string   `json:"role"`
	BizLine         string   `json:"biz"`
	DeptCode        string   `json:"dept,omitempty"`
	AllowedProjects []string `json:"projs,omitempty"`
	OrgID           int64    `json:"org"`
	GroupID         int64    `json:"grp"`
	TokenVer        int      `json:"tv,omitempty"`
	Exp             int64    `json:"exp"`
}

func (c *Claims) HasProject(projectKey string) bool {
	if c == nil {
		return false
	}
	if c.Role == "admin" {
		return true
	}
	if len(c.AllowedProjects) > 0 {
		for _, p := range c.AllowedProjects {
			if p == projectKey {
				return true
			}
		}
		return false
	}
	return c.BizLine == projectKey || (projectKey == "quark_account" && c.BizLine == "quark_supplier")
}

func GenerateSalt() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func IsBcryptHash(hash string) bool {
	return strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$")
}

func legacyHashPassword(password, salt string) string {
	h := sha256.Sum256([]byte(salt + ":" + password))
	for i := 0; i < 1000; i++ {
		h = sha256.Sum256(append(h[:], []byte(salt)...))
	}
	return hex.EncodeToString(h[:])
}

func HashPassword(password, salt string) string {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err == nil {
		return string(hashed)
	}
	return legacyHashPassword(password, salt)
}

func VerifyPassword(password, salt, expectedHash string) bool {
	if IsBcryptHash(expectedHash) {
		return bcrypt.CompareHashAndPassword([]byte(expectedHash), []byte(password)) == nil
	}
	actual := legacyHashPassword(password, salt)
	return hmac.Equal([]byte(actual), []byte(expectedHash))
}

func SignToken(secret string, userID int64, username, role, bizLine string) (string, error) {
	return SignTokenWithVer(secret, userID, username, role, bizLine, 0)
}

func SignTokenWithVer(secret string, userID int64, username, role, bizLine string, tokenVer int) (string, error) {
	claims := Claims{
		UserID:   userID,
		Username: username,
		Role:     role,
		BizLine:  bizLine,
		TokenVer: tokenVer,
		Exp:      time.Now().Add(7 * 24 * time.Hour).Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payloadB64 + "." + sigB64, nil
}

func ParseToken(secret, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, errors.New("令牌格式无效")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(actualSig, expectedSig) {
		return nil, errors.New("令牌签名无效")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("令牌载荷损坏")
	}

	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("令牌解析失败")
	}
	if time.Now().Unix() > claims.Exp {
		return nil, errors.New("登录已过期，请重新登录")
	}
	return &claims, nil
}

// HandoffClaims 跨子域/跨端口 60 秒一次性 SSO 免登跳转票据载荷
type HandoffClaims struct {
	UserID   int64  `json:"uid"`
	TokenVer int    `json:"tv"`
	Nonce    string `json:"nonce"`
	Exp      int64  `json:"exp"`
}

// SignHandoffTicket 签发有效期 60 秒的跨端免登票据
func SignHandoffTicket(secret string, userID int64, tokenVer int) (string, error) {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	claims := HandoffClaims{
		UserID:   userID,
		TokenVer: tokenVer,
		Nonce:    hex.EncodeToString(buf),
		Exp:      time.Now().Add(60 * time.Second).Unix(),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)
	mac := hmac.New(sha256.New, []byte("beike-handoff:"+secret))
	mac.Write([]byte(payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payloadB64 + "." + sigB64, nil
}

// ParseHandoffTicket 校验跨端免登票据签名与时效
func ParseHandoffTicket(secret, ticket string) (*HandoffClaims, error) {
	parts := strings.Split(strings.TrimSpace(ticket), ".")
	if len(parts) != 2 {
		return nil, errors.New("免登票据格式无效")
	}
	mac := hmac.New(sha256.New, []byte("beike-handoff:"+secret))
	mac.Write([]byte(parts[0]))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(actualSig, expectedSig) {
		return nil, errors.New("免登票据签名无效")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("免登票据载荷损坏")
	}
	var claims HandoffClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, errors.New("免登票据解析失败")
	}
	if time.Now().Unix() > claims.Exp {
		return nil, errors.New("免登票据已过期")
	}
	return &claims, nil
}
