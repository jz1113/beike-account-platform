package application

import (
	"context"
	"crypto/subtle"
	"fmt"
	"strings"
	"time"

	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

type AdminSession struct {
	ID, Username, TokenHash, IP, ExpiresAt, CreatedAt string
	Expiry                                            time.Time
}

type AdminSessionRepository interface {
	Close() error
	PasswordHash(context.Context) string
	Attempt(context.Context, string) (LoginAttempt, error)
	UpdateAttempt(context.Context, string, time.Time, func(LoginAttempt) LoginAttempt) (LoginAttempt, error)
	FindSession(context.Context, string) (AdminSession, error)
	CreateSession(context.Context, AdminSession) error
	DeleteSession(context.Context, string) error
	ChangePassword(context.Context, string, string, string) error
}

type AdminSessionsConfig struct {
	Username, PasswordHash   string
	SessionTTL, LockDuration time.Duration
	MaxFailures              int
}

type AdminSessionsDependencies struct {
	Open           func() (AdminSessionRepository, error)
	HashPassword   func(string) (string, error)
	VerifyPassword func(string, string) bool
	ValidHash      func(string) bool
	HashToken      func(string) string
	NewID          func(string) (string, error)
	NewToken       func() (string, string, error)
	Now            func() time.Time
	Observe        func(context.Context, string, error)
}

type AdminSessions struct {
	cfg  AdminSessionsConfig
	deps AdminSessionsDependencies
}

func NewAdminSessions(cfg AdminSessionsConfig, deps AdminSessionsDependencies) *AdminSessions {
	return &AdminSessions{cfg: cfg, deps: deps}
}

type AdminLoginCommand struct {
	Username, Password, IP string
}

type AdminLoginResult struct {
	Session AdminSession
	Token   string
}

type AdminInvalidCredentials struct {
	failure           *apperrors.Error
	RemainingAttempts int
}

func (e *AdminInvalidCredentials) Error() string { return e.failure.Error() }
func (e *AdminInvalidCredentials) Unwrap() error { return e.failure }

func (s *AdminSessions) Login(ctx context.Context, cmd AdminLoginCommand) (AdminLoginResult, error) {
	repo, err := s.deps.Open()
	if err != nil {
		return AdminLoginResult{}, failure(apperrors.Internal, "数据库尚未就绪，请稍后重试", err)
	}
	defer repo.Close()
	hash := s.effectiveHash(ctx, repo)
	if hash == "" {
		return AdminLoginResult{}, failure(apperrors.Unavailable, "管理后台尚未在环境变量中配置 BEIKE_ADMIN_PASSWORD_HASH 密钥，无法登录", nil)
	}
	now := s.deps.Now()
	attempt, err := repo.Attempt(ctx, cmd.IP)
	if err != nil {
		return AdminLoginResult{}, failure(apperrors.Internal, "检查管理员登录锁定状态失败", err)
	}
	if attempt.LockedUntil.After(now) {
		return AdminLoginResult{}, &apperrors.Error{
			Code:          apperrors.RateLimited,
			Message:       "连续登录失败次数过多，该 IP 已被锁定 15 分钟，请稍后再试",
			RetryAfterSec: max(1, int(attempt.LockedUntil.Sub(now).Seconds())),
		}
	}
	userMatch := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(cmd.Username)), []byte(s.cfg.Username)) == 1
	passwordMatch := s.deps.VerifyPassword(hash, cmd.Password)
	if !userMatch || !passwordMatch {
		return AdminLoginResult{}, s.failLogin(ctx, repo, cmd.IP, now)
	}
	return s.startSession(ctx, repo, cmd.IP, now)
}

func (s *AdminSessions) failLogin(ctx context.Context, repo AdminSessionRepository, ip string, now time.Time) error {
	attempt, err := repo.UpdateAttempt(ctx, ip, now, func(current LoginAttempt) LoginAttempt {
		return current.nextFailure(now, s.cfg.MaxFailures, s.cfg.LockDuration)
	})
	if err != nil {
		s.deps.Observe(ctx, "auth.admin_login_attempt_write_failed", err)
		return failure(apperrors.Internal, "记录管理员登录尝试失败", err)
	}
	if !attempt.LockedUntil.IsZero() {
		return &apperrors.Error{
			Code:          apperrors.RateLimited,
			Message:       fmt.Sprintf("连续失败 %d 次，该 IP 已被锁定 15 分钟", s.cfg.MaxFailures),
			RetryAfterSec: max(1, int(attempt.LockedUntil.Sub(now).Seconds())),
		}
	}
	return &AdminInvalidCredentials{
		failure:           &apperrors.Error{Code: apperrors.Unauthorized, Message: "管理员账号或密码错误"},
		RemainingAttempts: s.cfg.MaxFailures - attempt.Failures,
	}
}

func (s *AdminSessions) startSession(ctx context.Context, repo AdminSessionRepository, ip string, now time.Time) (AdminLoginResult, error) {
	id, err := s.deps.NewID("adm")
	if err != nil {
		return AdminLoginResult{}, failure(apperrors.Internal, "创建管理员会话失败", err)
	}
	token, tokenHash, err := s.deps.NewToken()
	if err != nil {
		return AdminLoginResult{}, failure(apperrors.Internal, "生成管理员令牌失败", err)
	}
	expiry := now.Add(s.cfg.SessionTTL)
	session := AdminSession{
		ID: id, Username: s.cfg.Username, TokenHash: tokenHash, IP: ip,
		ExpiresAt: accountTimestamp(expiry), CreatedAt: accountTimestamp(now), Expiry: expiry,
	}
	if err := repo.CreateSession(ctx, session); err != nil {
		return AdminLoginResult{}, err
	}
	return AdminLoginResult{Session: session, Token: token}, nil
}

func (s *AdminSessions) Authenticate(ctx context.Context, token string) (AdminSession, bool) {
	if token == "" {
		return AdminSession{}, false
	}
	repo, err := s.deps.Open()
	if err != nil {
		return AdminSession{}, false
	}
	defer repo.Close()
	tokenHash := s.deps.HashToken(token)
	session, err := repo.FindSession(ctx, tokenHash)
	if err != nil {
		return AdminSession{}, false
	}
	if !session.Expiry.After(s.deps.Now()) {
		s.removeSession(ctx, repo, tokenHash)
		return AdminSession{}, false
	}
	return session, true
}

func (s *AdminSessions) Logout(ctx context.Context, token string) {
	if token == "" {
		return
	}
	repo, err := s.deps.Open()
	if err != nil {
		return
	}
	defer repo.Close()
	s.removeSession(ctx, repo, s.deps.HashToken(token))
}

func (s *AdminSessions) removeSession(ctx context.Context, repo AdminSessionRepository, tokenHash string) {
	if err := repo.DeleteSession(ctx, tokenHash); err != nil {
		s.deps.Observe(ctx, "auth.admin_session_delete_failed", err)
	}
}

func (s *AdminSessions) Configured(ctx context.Context) bool {
	repo, err := s.deps.Open()
	if err != nil {
		return s.effectiveHash(ctx, nil) != ""
	}
	defer repo.Close()
	return s.effectiveHash(ctx, repo) != ""
}

func (s *AdminSessions) effectiveHash(ctx context.Context, repo AdminSessionRepository) string {
	if repo != nil {
		if hash := strings.TrimSpace(repo.PasswordHash(ctx)); s.deps.ValidHash(hash) {
			return hash
		}
	}
	return s.cfg.PasswordHash
}

type AdminPasswordCommand struct {
	CurrentPassword, NewPassword, SessionToken string
}

func (s *AdminSessions) ChangePassword(ctx context.Context, cmd AdminPasswordCommand) error {
	if cmd.CurrentPassword == "" {
		return failure(apperrors.InvalidInput, "请输入当前管理员密码", nil)
	}
	nextHash, err := s.deps.HashPassword(cmd.NewPassword)
	if err != nil {
		return failure(apperrors.InvalidInput, err.Error(), err)
	}
	repo, err := s.deps.Open()
	if err != nil {
		return failure(apperrors.Internal, "读取数据库失败", err)
	}
	defer repo.Close()
	hash := s.effectiveHash(ctx, repo)
	if hash == "" || !s.deps.VerifyPassword(hash, cmd.CurrentPassword) {
		return failure(apperrors.Unauthorized, "当前管理员密码不正确", nil)
	}
	return repo.ChangePassword(ctx, nextHash, s.deps.HashToken(cmd.SessionToken), accountTimestamp(s.deps.Now()))
}
