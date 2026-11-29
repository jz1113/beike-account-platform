package auth

import (
	"beike.local/cloud/src/backend/internal/auth/application"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
	"context"
	"fmt"
	"strings"
	"time"
)

// ServiceOption 配置认证服务的可选依赖。
type ServiceOption func(*Service)

// WithMailer 替换认证服务使用的邮件发送器（主要用于单元测试）。
func WithMailer(mailer Mailer) ServiceOption {
	return func(s *Service) {
		if mailer != nil {
			s.mailer = mailer
		}
	}
}

// WithClock 替换认证服务使用的时钟（主要用于限流与过期测试）。
func WithClock(now func() time.Time) ServiceOption {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// Service 封装用户与管理员认证、SMTP 发信及会话鉴权逻辑。
type Service struct {
	emailCodes *application.EmailCodeService
	accounts   *application.AccountService
	admin      *application.AdminSessions
	cfg        config.Config
	mailer     Mailer
	now        func() time.Time
}

// NewService 创建认证服务实例。
func NewService(cfg config.Config, opts ...ServiceOption) *Service {
	s := &Service{
		cfg:    cfg,
		mailer: defaultMailer,
		now:    func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(s)
	}
	s.emailCodes = s.newEmailCodeService()
	s.accounts = s.newAccountService()
	s.admin = s.newAdminSessions()
	return s
}

func (s *Service) newAdminSessions() *application.AdminSessions {
	username := strings.TrimSpace(s.cfg.AdminUsername)
	if username == "" {
		username = "jinzhuo"
	}
	validHash := func(hash string) bool { return hash != "" && !config.IsPlaceholderToken(hash) }
	passwordHash := strings.TrimSpace(s.cfg.AdminPasswordHash)
	if !validHash(passwordHash) {
		passwordHash = ""
	}
	return application.NewAdminSessions(application.AdminSessionsConfig{
		Username: username, PasswordHash: passwordHash, SessionTTL: AdminSessionTTL,
		LockDuration: AdminLockDuration, MaxFailures: AdminMaxFailures,
	}, application.AdminSessionsDependencies{
		Open: func() (application.AdminSessionRepository, error) {
			db, err := database.OpenRequired(s.cfg.SQLiteFile())
			if err != nil {
				return nil, err
			}
			return dbauth.AdminSessions{DB: db}, nil
		},
		HashPassword: HashPassword, VerifyPassword: VerifyPassword, ValidHash: validHash,
		HashToken: HashToken, NewID: NewID, NewToken: NewSessionToken, Now: s.now,
		Observe: func(ctx context.Context, event string, err error) {
			logging.From(ctx).ErrorContext(ctx, event, "error_type", fmt.Sprintf("%T", err))
		},
	})
}

func (s *Service) newAccountService() *application.AccountService {
	return application.NewAccountService(application.AccountDependencies{
		Open: func(context.Context) (application.AccountRepository, error) {
			db, err := database.OpenRequired(s.cfg.SQLiteFile())
			if err != nil {
				return nil, err
			}
			return &dbauth.Accounts{DB: db, SMTPConfigured: strings.TrimSpace(s.cfg.SMTPHost) != ""}, nil
		},
		HashPassword: HashPassword, VerifyPassword: VerifyPassword, EqualDigest: EqualConstantTime,
		HashToken: HashToken, NewID: NewID, NewToken: NewSessionToken, Now: s.now,
		Observe: func(ctx context.Context, event string, err error) {
			logging.From(ctx).ErrorContext(ctx, event, "error_type", fmt.Sprintf("%T", err))
		},
	}, application.AccountPolicy{SessionTTL: UserSessionTTL, CodeMaxAttempts: EmailCodeMaxAttempts, SMTPConfigured: strings.TrimSpace(s.cfg.SMTPHost) != ""})
}
