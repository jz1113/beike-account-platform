package application

import (
	"context"
	"errors"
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
	Profile(context.Context, string) (domain.Profile, error)
	Quota(context.Context, string) (domain.KeyQuota, error)
	Session(context.Context, string) (domain.SessionIdentity, bool, error)
	DeleteSession(context.Context, string) error
}

// AccountTransaction 在同一事务内复核密码、更新登录尝试并签发会话。
type AccountTransaction interface {
	AccountReader
	PasswordAttempt(context.Context, string, string) (LoginAttempt, error)
	SavePasswordAttempt(context.Context, string, string, LoginAttempt) error
	Commit() error
	Rollback() error
	InsertSession(context.Context, domain.Session) error
	TouchAccount(context.Context, string, time.Time) error
}

type AccountDependencies struct {
	Open           func(context.Context) (AccountRepository, error)
	VerifyPassword func(string, string) bool
	HashToken      func(string) string
	NewID          func(string) (string, error)
	NewToken       func() (string, string, error)
	Now            func() time.Time
	Observe        func(context.Context, string, error)
}

type AccountService struct {
	deps       AccountDependencies
	sessionTTL time.Duration
}

func NewAccountService(deps AccountDependencies, sessionTTL time.Duration) *AccountService {
	return &AccountService{deps: deps, sessionTTL: sessionTTL}
}

type ClientInfo struct{ IP, UserAgent string }
type LoginCommand struct {
	LegacyEnterpriseLogin bool
	Email, Password       string
	Client                ClientInfo
}
type AccountResult struct {
	User  domain.Profile
	Quota domain.KeyQuota
	Token string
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

func failure(code apperrors.Code, message string, cause error) error {
	return &apperrors.Error{Code: code, Message: message, Cause: cause}
}
