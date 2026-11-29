package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

type EmailCodeRecord struct {
	ID, Email, Purpose, CodeHash, RequestIP string
	CreatedAt, ExpiresAt                    time.Time
}

type EmailCodeLimits interface {
	LastSent(context.Context, string, string) (time.Time, error)
	CountIP(context.Context, string, time.Time) (int, error)
}

type EmailCodeEligibility interface {
	EmailCodeLimits
	Account(context.Context, string) (exists bool, status string, err error)
}

type EmailCodeRepository interface {
	EmailCodeLimits
	Close() error
	Reserve(context.Context, EmailCodeRecord, func(EmailCodeEligibility) (bool, error)) (bool, error)
	DiscardFailed(context.Context, string, time.Time) error
}

type CodeSender func(ctx context.Context, email, purpose, code string) error

type EmailCodeDependencies struct {
	Open            func(context.Context) (EmailCodeRepository, error)
	PrepareDelivery func(context.Context) (CodeSender, error)
	NewCode         func() (string, error)
	NewID           func() (string, error)
	Now             func() time.Time
	Observe         func(context.Context, string, error)
}

type EmailCodePolicy struct {
	Cooldown, TTL time.Duration
	IPHourlyLimit int
}

type SendEmailCodeCommand struct{ Email, Purpose, RequestIP string }
type EmailCodeResult struct{ CooldownSec, ExpiresInSec int }

type EmailCodeService struct {
	deps   EmailCodeDependencies
	policy EmailCodePolicy
}

func NewEmailCodeService(deps EmailCodeDependencies, policy EmailCodePolicy) *EmailCodeService {
	return &EmailCodeService{deps: deps, policy: policy}
}

func (s *EmailCodeService) Send(ctx context.Context, cmd SendEmailCodeCommand) (EmailCodeResult, error) {
	email, err := domain.NormalizeEmail(cmd.Email)
	if err != nil {
		return EmailCodeResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	cmd.Email, cmd.Purpose = email, strings.ToLower(strings.TrimSpace(cmd.Purpose))
	if cmd.Purpose != "register" && cmd.Purpose != "login" && cmd.Purpose != "reset" {
		return EmailCodeResult{}, failure(apperrors.InvalidInput, "验证码用途仅支持 register、login 或 reset", nil)
	}
	repo, err := s.deps.Open(ctx)
	if err != nil {
		return EmailCodeResult{}, failure(apperrors.Internal, "数据库尚未就绪，请稍后重试", err)
	}
	defer func() {
		if err := repo.Close(); err != nil {
			s.observe(ctx, "auth.email_code_store_close_failed", err)
		}
	}()
	now := s.deps.Now()
	accepted := EmailCodeResult{CooldownSec: int(s.policy.Cooldown.Seconds()), ExpiresInSec: int(s.policy.TTL.Seconds())}
	if err := s.checkRate(ctx, repo, cmd, now); err != nil {
		return publicCodeResult(accepted, err)
	}
	send, err := s.deps.PrepareDelivery(ctx)
	if err != nil {
		return EmailCodeResult{}, err
	}
	return publicCodeResult(accepted, s.dispatch(ctx, repo, send, cmd, now))
}

func publicCodeResult(accepted EmailCodeResult, err error) (EmailCodeResult, error) {
	var failure *apperrors.Error
	if err == nil || errors.As(err, &failure) && failure.Code == apperrors.RateLimited {
		return accepted, nil
	}
	return EmailCodeResult{}, err
}

func (s *EmailCodeService) checkRate(ctx context.Context, repo EmailCodeLimits, cmd SendEmailCodeCommand, now time.Time) error {
	last, err := repo.LastSent(ctx, cmd.Email, cmd.Purpose)
	if err != nil {
		return failure(apperrors.Internal, "校验发信冷却失败", err)
	}
	if !last.IsZero() && now.Sub(last) < s.policy.Cooldown {
		wait := max(1, int((s.policy.Cooldown - now.Sub(last)).Seconds()))
		return &apperrors.Error{Code: apperrors.RateLimited, Message: "发送过于频繁，请稍后再试", RetryAfterSec: wait}
	}
	count, err := repo.CountIP(ctx, cmd.RequestIP, now.Add(-time.Hour))
	if err != nil {
		return failure(apperrors.Internal, "校验频率限制失败", err)
	}
	if count >= s.policy.IPHourlyLimit {
		return failure(apperrors.RateLimited, "当前 IP 请求验证码次数已达上限，请一小时后再试", nil)
	}
	return nil
}

func (s *EmailCodeService) dispatch(ctx context.Context, repo EmailCodeRepository, send CodeSender, cmd SendEmailCodeCommand, now time.Time) error {
	code, err := s.deps.NewCode()
	if err != nil {
		return failure(apperrors.Internal, "生成验证码失败", err)
	}
	id, err := s.deps.NewID()
	if err != nil {
		return failure(apperrors.Internal, "生成验证码标识失败", err)
	}
	record := EmailCodeRecord{ID: id, Email: cmd.Email, Purpose: cmd.Purpose, CodeHash: domain.HashEmailCode(cmd.Email, cmd.Purpose, code), RequestIP: cmd.RequestIP, CreatedAt: now, ExpiresAt: now.Add(s.policy.TTL)}
	eligible, err := repo.Reserve(ctx, record, func(reader EmailCodeEligibility) (bool, error) {
		if err := s.checkRate(ctx, reader, cmd, now); err != nil {
			return false, err
		}
		exists, status, err := reader.Account(ctx, cmd.Email)
		if err != nil {
			return false, failure(apperrors.Internal, "查询账号状态失败", err)
		}
		if cmd.Purpose == "register" {
			return !exists, nil
		}
		return exists && status == "active", nil
	})
	if err != nil {
		var known *apperrors.Error
		if errors.As(err, &known) {
			return err
		}
		return failure(apperrors.Internal, "保存验证码记录失败", err)
	}
	if !eligible {
		return nil
	}
	if err := send(ctx, cmd.Email, cmd.Purpose, code); err != nil {
		s.observe(ctx, "auth.email_code_delivery_failed", err)
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if cleanupErr := repo.DiscardFailed(cleanupCtx, id, now); cleanupErr != nil {
			s.observe(cleanupCtx, "auth.email_code_rollback_failed", cleanupErr)
		}
	}
	return nil
}

func (s *EmailCodeService) observe(ctx context.Context, event string, err error) {
	if s.deps.Observe != nil {
		s.deps.Observe(ctx, event, err)
	}
}

func failure(code apperrors.Code, message string, cause error) error {
	return &apperrors.Error{Code: code, Message: message, Cause: cause}
}
