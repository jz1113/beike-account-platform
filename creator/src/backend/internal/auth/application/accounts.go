package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

// AccountReader is shared by ordinary reads and transaction-scoped reads.
type AccountReader interface {
	AccountByEmail(context.Context, string) (domain.Account, bool, error)
}

type AccountRepository interface {
	AccountReader
	PasswordAttempt(context.Context, string, string) (LoginAttempt, error)
	Close() error
	Begin(context.Context) (AccountTransaction, error)
	Policy(context.Context) domain.RegistrationPolicy
	Profile(context.Context, string) (domain.Profile, error)
	Quota(context.Context, string) (domain.KeyQuota, error)
	Session(context.Context, string) (domain.SessionIdentity, bool, error)
	DeleteSession(context.Context, string) error
}

// AccountTransaction keeps code consumption, account writes and session issuance
// in the same transaction. Failed code attempts are explicitly committed.
type AccountTransaction interface {
	AccountReader
	PasswordAttempt(context.Context, string, string) (LoginAttempt, error)
	SavePasswordAttempt(context.Context, string, string, LoginAttempt) error
	ClearPasswordAttemptsByEmail(context.Context, string) error
	Commit() error
	Rollback() error
	CountEmail(context.Context, string) (int, error)
	InsertAccount(context.Context, domain.Account) error
	LatestCode(context.Context, string, string) (domain.VerificationCode, bool, error)
	IncrementCodeAttempts(context.Context, string) error
	ConsumeCode(context.Context, string, time.Time) error
	InsertSession(context.Context, domain.Session) error
	TouchAccount(context.Context, string, time.Time) error
	UpdatePassword(context.Context, string, string, time.Time) error
	DeleteUserSessions(context.Context, string) error
}

type AccountDependencies struct {
	Open           func(context.Context) (AccountRepository, error)
	HashPassword   func(string) (string, error)
	VerifyPassword func(string, string) bool
	EqualDigest    func(string, string) bool
	HashToken      func(string) string
	NewID          func(string) (string, error)
	NewToken       func() (string, string, error)
	Now            func() time.Time
	Observe        func(context.Context, string, error)
}

type AccountPolicy struct {
	SessionTTL      time.Duration
	CodeMaxAttempts int
	SMTPConfigured  bool
}

type AccountService struct {
	deps   AccountDependencies
	policy AccountPolicy
}

func NewAccountService(deps AccountDependencies, policy AccountPolicy) *AccountService {
	return &AccountService{deps: deps, policy: policy}
}

type ClientInfo struct{ IP, UserAgent string }
type RegisterCommand struct {
	Email, Code, Password, Nickname string
	Client                          ClientInfo
}
type LoginCommand struct {
	Email, Password string
	Client          ClientInfo
}
type CodeLoginCommand struct {
	Email, Code, Password string
	ResetPassword         bool
	Client                ClientInfo
}
type AccountResult struct {
	User   domain.Profile
	Quota  domain.KeyQuota
	Token  string
	Policy *domain.RegistrationPolicy
}

type EmailCodeRequiredError struct{ Policy domain.RegistrationPolicy }

func (*EmailCodeRequiredError) Error() string { return "请输入 6 位邮箱验证码" }

// EmailAlreadyRegisteredError 表示邮箱已存在，用于引导前端无缝切换登录。
type EmailAlreadyRegisteredError struct{}

func (*EmailAlreadyRegisteredError) Error() string { return "该邮箱已注册，请直接登录" }

// VerifyEnterpriseRegistration 校验注册资料并核销验证码，账号由宿主创建。
func (s *AccountService) VerifyEnterpriseRegistration(ctx context.Context, cmd RegisterCommand) (email, nickname string, err error) {
	email, err = domain.NormalizeEmail(cmd.Email)
	if err != nil {
		return "", "", failure(apperrors.InvalidInput, err.Error(), err)
	}
	if err := domain.ValidatePassword(cmd.Password); err != nil {
		return "", "", failure(apperrors.InvalidInput, err.Error(), err)
	}
	nickname, err = domain.RegistrationNickname(email, cmd.Nickname)
	if err != nil {
		return "", "", failure(apperrors.InvalidInput, err.Error(), err)
	}
	repo, err := s.open(ctx)
	if err != nil {
		return "", "", err
	}
	defer s.close(ctx, repo)
	policy := repo.Policy(ctx)
	if !policy.RequireEmailCodeOnRegister {
		return email, nickname, nil
	}
	code := strings.TrimSpace(cmd.Code)
	if len(code) != 6 {
		return "", "", &EmailCodeRequiredError{Policy: policy}
	}
	tx, err := repo.Begin(ctx)
	if err != nil {
		return "", "", failure(apperrors.Internal, "启动注册验证事务失败", err)
	}
	defer tx.Rollback()
	if err := s.verifyCode(ctx, tx, email, "register", code, s.deps.Now()); err != nil {
		return "", "", err
	}
	if err := tx.Commit(); err != nil {
		return "", "", failure(apperrors.Internal, "保存注册验证结果失败", err)
	}
	return email, nickname, nil
}

func (s *AccountService) Register(ctx context.Context, cmd RegisterCommand) (AccountResult, error) {
	email, err := domain.NormalizeEmail(cmd.Email)
	if err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	if err := domain.ValidatePassword(cmd.Password); err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	nickname, err := domain.RegistrationNickname(email, cmd.Nickname)
	if err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	repo, err := s.open(ctx)
	if err != nil {
		return AccountResult{}, err
	}
	defer s.close(ctx, repo)
	policy := repo.Policy(ctx)
	code := strings.TrimSpace(cmd.Code)
	if policy.RequireEmailCodeOnRegister && len(code) != 6 {
		return AccountResult{}, &EmailCodeRequiredError{Policy: policy}
	}
	existing, found, err := repo.AccountByEmail(ctx, email)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "检查邮箱唯一性失败", err)
	}
	if found {
		if !policy.RequireEmailCodeOnRegister && withinRegistrationRecoveryWindow(existing.CreatedAt, s.deps.Now(), 5*time.Minute) {
			return s.recoverExistingRegistration(ctx, repo, existing, cmd.Password, policy, cmd.Client)
		}
		return AccountResult{}, &EmailAlreadyRegisteredError{}
	}
	hash, err := s.deps.HashPassword(cmd.Password)
	if err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	now := s.deps.Now()
	tx, err := repo.Begin(ctx)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "启动注册事务失败", err)
	}
	defer tx.Rollback()
	count, err := tx.CountEmail(ctx, email)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "检查邮箱唯一性失败", err)
	}
	if count > 0 {
		return AccountResult{}, &EmailAlreadyRegisteredError{}
	}
	if policy.RequireEmailCodeOnRegister {
		if err := s.verifyCode(ctx, tx, email, "register", code, now); err != nil {
			return AccountResult{}, err
		}
	}
	userID, err := s.deps.NewID("usr")
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "生成用户标识失败", err)
	}
	user := domain.Profile{ID: userID, Email: email, Nickname: nickname, Status: "active", WorkspaceID: "ws_" + strings.TrimPrefix(userID, "usr_"), LastActiveAt: accountTimestamp(now), CreatedAt: accountTimestamp(now)}
	if err := tx.InsertAccount(ctx, domain.Account{Profile: user, PasswordHash: hash}); err != nil {
		return AccountResult{}, failure(apperrors.Internal, "创建用户失败", err)
	}
	token, err := s.createSession(ctx, tx, user.ID, cmd.Client, now)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "签发登录会话失败", err)
	}
	if err := tx.Commit(); err != nil {
		return AccountResult{}, failure(apperrors.Internal, "提交注册失败", err)
	}
	return AccountResult{User: user, Token: token, Policy: &policy}, nil
}

func (s *AccountService) LoginCode(ctx context.Context, cmd CodeLoginCommand) (AccountResult, error) {
	email, err := domain.NormalizeEmail(cmd.Email)
	if err != nil {
		return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
	}
	code := strings.TrimSpace(cmd.Code)
	if len(code) != 6 {
		return AccountResult{}, failure(apperrors.InvalidInput, "请输入 6 位邮箱验证码", nil)
	}
	purpose, hash := "login", ""
	if cmd.ResetPassword {
		purpose = "reset"
		hash, err = s.deps.HashPassword(cmd.Password)
		if err != nil {
			return AccountResult{}, failure(apperrors.InvalidInput, err.Error(), err)
		}
	}
	repo, err := s.open(ctx)
	if err != nil {
		return AccountResult{}, err
	}
	defer s.close(ctx, repo)
	now := s.deps.Now()
	tx, err := repo.Begin(ctx)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "启动验证事务失败", err)
	}
	defer tx.Rollback()
	if err := s.verifyCode(ctx, tx, email, purpose, code, now); err != nil {
		return AccountResult{}, err
	}
	user, found, err := tx.AccountByEmail(ctx, email)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "读取账号信息失败", err)
	}
	if !found {
		return AccountResult{}, failure(apperrors.NotFound, "该邮箱尚未注册，请先完成注册", nil)
	}
	if user.Status != "active" {
		return AccountResult{}, failure(apperrors.Forbidden, "该账号已被禁用，请联系管理员", nil)
	}
	if hash != "" {
		if err := tx.UpdatePassword(ctx, user.ID, hash, now); err != nil {
			return AccountResult{}, failure(apperrors.Internal, "更新登录密码失败", err)
		}
		if err := tx.DeleteUserSessions(ctx, user.ID); err != nil {
			return AccountResult{}, failure(apperrors.Internal, "清理历史登录会话失败", err)
		}
	} else {
		s.observe(ctx, "auth.account_touch_failed", tx.TouchAccount(ctx, user.ID, now))
	}
	s.observe(ctx, "auth.clear_password_attempts_failed", tx.ClearPasswordAttemptsByEmail(ctx, email))
	token, err := s.createSession(ctx, tx, user.ID, cmd.Client, now)
	if err != nil {
		return AccountResult{}, failure(apperrors.Internal, "签发登录会话失败", err)
	}
	if err := tx.Commit(); err != nil {
		return AccountResult{}, failure(apperrors.Internal, "完成身份核验失败", err)
	}
	user.LastActiveAt = accountTimestamp(now)
	return AccountResult{User: user.Profile, Token: token, Quota: s.quota(ctx, repo, user.ActiveKeyID)}, nil
}

func (s *AccountService) verifyCode(ctx context.Context, tx AccountTransaction, email, purpose, code string, now time.Time) error {
	record, found, err := tx.LatestCode(ctx, email, purpose)
	if err != nil {
		return failure(apperrors.Internal, "校验验证码失败", err)
	}
	message := ""
	switch {
	case !found:
		message = "请先获取邮箱验证码"
	case !record.ExpiresAt.After(now):
		message = "验证码已过期，请重新获取"
	case record.Attempts >= s.policy.CodeMaxAttempts:
		message = "验证码错误次数过多，请重新发送验证码"
	case !s.deps.EqualDigest(record.Hash, domain.HashEmailCode(email, purpose, code)):
		if err := tx.IncrementCodeAttempts(ctx, record.ID); err != nil {
			return failure(apperrors.Internal, "更新验证码状态失败", err)
		}
		message = "邮箱验证码不正确，请重新输入"
	}
	if message != "" {
		// Retain failed-attempt accounting even though the login itself failed.
		s.observe(ctx, "auth.code_attempt_commit_failed", tx.Commit())
		return failure(apperrors.InvalidInput, message, nil)
	}
	if err := tx.ConsumeCode(ctx, record.ID, now); err != nil {
		return failure(apperrors.Internal, "核销验证码失败", err)
	}
	return nil
}

func (s *AccountService) open(ctx context.Context) (AccountRepository, error) {
	repo, err := s.deps.Open(ctx)
	if err != nil {
		return nil, failure(apperrors.Internal, "数据库尚未就绪，请稍后重试", err)
	}
	if repo == nil {
		return nil, failure(apperrors.Internal, "数据库尚未就绪，请稍后重试", errors.New("nil account repository"))
	}
	return repo, nil
}

func (s *AccountService) close(ctx context.Context, repo AccountRepository) {
	s.observe(ctx, "auth.account_store_close_failed", repo.Close())
}
func (s *AccountService) observe(ctx context.Context, event string, err error) {
	if err != nil && s.deps.Observe != nil {
		s.deps.Observe(ctx, event, err)
	}
}
func accountTimestamp(value time.Time) string { return value.UTC().Format("2006-01-02T15:04:05.000Z") }

func withinRegistrationRecoveryWindow(createdAt string, now time.Time, window time.Duration) bool {
	trimmed := strings.TrimSpace(createdAt)
	if trimmed == "" {
		return false
	}
	var created time.Time
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			created = parsed.UTC()
			break
		}
	}
	if created.IsZero() {
		return false
	}
	age := now.UTC().Sub(created)
	return age >= -time.Minute && age <= window
}
