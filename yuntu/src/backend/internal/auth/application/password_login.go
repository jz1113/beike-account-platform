package application

import (
	"context"
	"fmt"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

// dummyVerificationHash 用于邮箱不存在时执行等耗时校验，避免响应耗时泄露账号存在性。
const dummyVerificationHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

type LoginAttempt struct {
	Failures    int
	LockedUntil time.Time
}

// InvalidPasswordError 表示普通密码校验失败，附带距下次短暂冷却的剩余次数。
type InvalidPasswordError struct {
	Err               *apperrors.Error
	RemainingAttempts int
}

func (e *InvalidPasswordError) Error() string { return e.Err.Error() }
func (e *InvalidPasswordError) Unwrap() error { return e.Err }

func (a LoginAttempt) nextFailure(now time.Time, limit int, duration time.Duration) LoginAttempt {
	if a.LockedUntil.After(now) {
		return a
	}
	if !a.LockedUntil.IsZero() {
		a = LoginAttempt{}
	}
	a.Failures++
	if a.Failures >= limit {
		a.LockedUntil = now.Add(duration)
	}
	return a
}

// nextStepFailure 实现普通密码登录阶梯式冷却：
// 1-4 次不锁，第 5 次锁 1m，第 6 次放行 1 次重试，第 7 次锁 3m，第 8 次放行 1 次，第 9 次锁 5m，10 次及以上每次锁 15m。
func (a LoginAttempt) nextStepFailure(now time.Time) (LoginAttempt, int) {
	if a.LockedUntil.After(now) {
		return a, 0
	}
	a.LockedUntil = time.Time{}
	a.Failures++
	switch {
	case a.Failures < 5:
		return a, 5 - a.Failures
	case a.Failures == 5:
		a.LockedUntil = now.Add(1 * time.Minute)
		return a, 0
	case a.Failures == 6:
		return a, 1
	case a.Failures == 7:
		a.LockedUntil = now.Add(3 * time.Minute)
		return a, 0
	case a.Failures == 8:
		return a, 1
	case a.Failures == 9:
		a.LockedUntil = now.Add(5 * time.Minute)
		return a, 0
	default:
		a.LockedUntil = now.Add(15 * time.Minute)
		return a, 0
	}
}

func formatRetryWaitText(retrySec int) string {
	if retrySec < 60 {
		return fmt.Sprintf("请在 %d 秒后再试", retrySec)
	}
	mins := retrySec / 60
	secs := retrySec % 60
	if secs == 0 {
		return fmt.Sprintf("请在 %d 分钟后再试", mins)
	}
	return fmt.Sprintf("请在 %d 分 %d 秒后再试", mins, secs)
}

func passwordLock(attempt LoginAttempt, now time.Time) error {
	if !attempt.LockedUntil.After(now) {
		return nil
	}
	retrySec := max(1, int((attempt.LockedUntil.Sub(now)+time.Second-1)/time.Second))
	return &apperrors.Error{
		Code:          apperrors.RateLimited,
		Message:       "连续登录失败次数过多，" + formatRetryWaitText(retrySec),
		RetryAfterSec: retrySec,
	}
}

func (s *AccountService) LoginPassword(ctx context.Context, cmd LoginCommand) (AccountResult, error) {
	email, err := domain.NormalizeEmail(cmd.Email)
	if err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	if cmd.Password == "" {
		return AccountResult{}, failure(apperrors.InvalidInput, "请输入登录密码", nil)
	}
	repo, err := s.open(ctx)
	if err != nil {
		return AccountResult{}, err
	}
	defer s.close(ctx, repo)
	attempt, err := repo.PasswordAttempt(ctx, email, cmd.Client.IP)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "检查登录状态失败", err)
	}
	if err := passwordLock(attempt, s.deps.Now()); err != nil {
		return AccountResult{}, err
	}
	user, found, err := repo.AccountByEmail(ctx, email)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "登录校验失败", err)
	}
	return s.verifyPasswordAndIssueSession(ctx, repo, email, cmd.Password, cmd.Client, found, user, nil, nil)
}

// recoverExistingRegistration 在免邮箱验证码注册场景下，若客户端因网络断流未收到首次注册响应，
// 允许凭相同邮箱与匹配密码幂等恢复会话，同时复用防爆破计数避免绕过登录锁定。
func (s *AccountService) recoverExistingRegistration(
	ctx context.Context,
	repo AccountRepository,
	existing domain.Account,
	password string,
	policy domain.RegistrationPolicy,
	client ClientInfo,
) (AccountResult, error) {
	attempt, err := repo.PasswordAttempt(ctx, existing.Email, client.IP)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "检查登录状态失败", err)
	}
	if err := passwordLock(attempt, s.deps.Now()); err != nil {
		return AccountResult{}, err
	}
	return s.verifyPasswordAndIssueSession(ctx, repo, existing.Email, password, client, true, existing, &EmailAlreadyRegisteredError{}, &policy)
}

func (s *AccountService) verifyPasswordAndIssueSession(
	ctx context.Context,
	repo AccountRepository,
	email string,
	password string,
	client ClientInfo,
	found bool,
	user domain.Account,
	invalidErr error,
	policy *domain.RegistrationPolicy,
) (AccountResult, error) {
	// 密码哈希校验放在事务外，避免耗时计算占用 SQLite 写锁；账号不存在时对常量哈希执行等耗时校验防枚举。
	valid := false
	if found {
		valid = s.deps.VerifyPassword(user.PasswordHash, password)
	} else if s.deps.VerifyPassword != nil {
		_ = s.deps.VerifyPassword(dummyVerificationHash, password)
	}
	tx, err := repo.Begin(ctx)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "创建会话失败", err)
	}
	defer tx.Rollback()
	now := s.deps.Now()
	attempt, err := tx.PasswordAttempt(ctx, email, client.IP)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "检查登录状态失败", err)
	}
	if err := passwordLock(attempt, now); err != nil {
		return AccountResult{}, err
	}
	if !valid {
		var remaining int
		attempt, remaining = attempt.nextStepFailure(now)
		if err := tx.SavePasswordAttempt(ctx, email, client.IP, attempt); err != nil {
			return AccountResult{}, failure(apperrors.Internal, "记录登录尝试失败", err)
		}
		if err := tx.Commit(); err != nil {
			return AccountResult{}, failure(apperrors.Internal, "记录登录尝试失败", err)
		}
		if err := passwordLock(attempt, now); err != nil {
			return AccountResult{}, err
		}
		if invalidErr != nil {
			return AccountResult{}, invalidErr
		}
		message := "邮箱或密码错误"
		if remaining > 0 && remaining <= 2 {
			message = fmt.Sprintf("邮箱或密码错误，再错 %d 次将触发短暂登录保护", remaining)
		}
		return AccountResult{}, &InvalidPasswordError{
			Err:               &apperrors.Error{Code: apperrors.Unauthorized, Message: message},
			RemainingAttempts: remaining,
		}
	}
	current, currentFound, err := tx.AccountByEmail(ctx, email)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "登录校验失败", err)
	}
	if !currentFound || current.ID != user.ID || current.PasswordHash != user.PasswordHash {
		if invalidErr != nil {
			return AccountResult{}, invalidErr
		}
		return AccountResult{}, failure(apperrors.Unauthorized, "邮箱或密码错误", nil)
	}
	if current.Status != "active" {
		return AccountResult{}, failure(apperrors.Forbidden, "该账号已被禁用，请联系管理员", nil)
	}
	if attempt.Failures != 0 {
		if err := tx.SavePasswordAttempt(ctx, email, client.IP, LoginAttempt{}); err != nil {
			return AccountResult{}, failure(apperrors.Internal, "清理登录尝试失败", err)
		}
	}
	token, err := s.createSession(ctx, tx, current.ID, client, now)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "创建会话失败", err)
	}
	s.observe(ctx, "auth.account_touch_failed", tx.TouchAccount(ctx, current.ID, now))
	if err := tx.Commit(); err != nil {
		return AccountResult{}, failure(apperrors.Internal, "创建会话失败", err)
	}
	current.LastActiveAt = accountTimestamp(now)
	return AccountResult{User: current.Profile, Token: token, Quota: s.quota(ctx, repo, current.ActiveKeyID), Policy: policy}, nil
}
