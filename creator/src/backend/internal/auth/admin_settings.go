package auth

import (
	"context"
	"database/sql"
	"strings"

	authdomain "beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

func (s *Service) adminDatabase() (*sql.DB, error) {
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return nil, &apperrors.Error{Code: apperrors.Internal, Message: "读取数据库失败", Cause: err}
	}
	return db, nil
}

func (s *Service) readAdminPolicy(ctx context.Context) (AuthPolicy, error) {
	db, err := s.adminDatabase()
	if err != nil {
		return AuthPolicy{}, err
	}
	defer db.Close()
	return LoadAuthPolicy(ctx, db, s.cfg), nil
}

func (s *Service) effectiveAuthPolicy(ctx context.Context) AuthPolicy {
	if strings.TrimSpace(s.cfg.SQLiteFile()) == "" {
		return AuthPolicy{
			SMTPConfigured:      strings.TrimSpace(s.cfg.SMTPHost) != "",
			AllowPublicRegister: s.cfg.Enterprise == nil,
		}
	}
	db, err := s.adminDatabase()
	if err != nil {
		return AuthPolicy{
			SMTPConfigured:      strings.TrimSpace(s.cfg.SMTPHost) != "",
			AllowPublicRegister: s.cfg.Enterprise == nil,
		}
	}
	defer db.Close()
	return LoadAuthPolicy(ctx, db, s.cfg)
}

func (s *Service) changeAdminPolicy(ctx context.Context, required, allowPublicRegister, requireMembershipForByok *bool) (AuthPolicy, error) {
	db, err := s.adminDatabase()
	if err != nil {
		return AuthPolicy{}, err
	}
	defer db.Close()
	policy, err := SaveRuntimePolicySettings(ctx, db, s.cfg, required, allowPublicRegister, requireMembershipForByok, formatTS(s.now()))
	if err != nil {
		return AuthPolicy{}, &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	return policy, nil
}

func (s *Service) readAdminSMTP(ctx context.Context) (SMTPConfig, error) {
	db, err := s.adminDatabase()
	if err != nil {
		return SMTPConfig{}, err
	}
	defer db.Close()
	return LoadSMTPConfig(ctx, db, s.cfg)
}

type smtpChange struct {
	Host, Secure, User, Password, From string
	Port                               int
	ClearPassword                      bool
}

func (s *Service) changeAdminSMTP(ctx context.Context, change smtpChange) (SMTPConfig, error) {
	settings, err := validateAdminSMTP(change)
	if err != nil {
		return SMTPConfig{}, err
	}
	db, err := s.adminDatabase()
	if err != nil {
		return SMTPConfig{}, err
	}
	defer db.Close()
	if _, err := dbauth.ReadSMTPSettings(ctx, db); err != nil {
		return SMTPConfig{}, &apperrors.Error{Code: apperrors.Internal, Message: "读取现有 SMTP 凭据失败", Cause: err}
	}
	if !change.ClearPassword && change.Password != "" {
		sealed, err := EncryptCredential(s.cfg, change.Password)
		if err != nil {
			return SMTPConfig{}, err
		}
		settings.Password = sealed
	}
	if err := dbauth.WriteSMTPSettings(ctx, db, settings, change.ClearPassword || change.Password != "", formatTS(s.now())); err != nil {
		return SMTPConfig{}, &apperrors.Error{Code: apperrors.Internal, Message: "保存 SMTP 配置失败", Cause: err}
	}
	return LoadSMTPConfig(ctx, db, s.cfg)
}

func validateAdminSMTP(change smtpChange) (dbauth.SMTPSettings, error) {
	host := strings.TrimSpace(change.Host)
	if host == "" {
		return dbauth.SMTPSettings{}, &apperrors.Error{Code: apperrors.InvalidInput, Message: "请填写 SMTP 服务器地址"}
	}
	if change.Port <= 0 || change.Port > 65535 {
		return dbauth.SMTPSettings{}, &apperrors.Error{Code: apperrors.InvalidInput, Message: "SMTP 端口需在 1 到 65535 之间"}
	}
	user, from := strings.TrimSpace(change.User), strings.TrimSpace(change.From)
	if from == "" {
		from = user
	}
	if from != "" {
		if _, err := parseBareAddress(from); err != nil {
			return dbauth.SMTPSettings{}, &apperrors.Error{Code: apperrors.InvalidInput, Message: "发件人地址格式无效", Cause: err}
		}
	}
	return dbauth.SMTPSettings{
		Host: host, Port: change.Port, Secure: normalizeSMTPSecure(change.Secure, change.Port), User: user, From: from,
	}, nil
}

func (s *Service) sendAdminSMTPTest(ctx context.Context, to string) (string, error) {
	recipient, err := authdomain.NormalizeEmail(to)
	if err != nil {
		return "", &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	smtp, err := s.readAdminSMTP(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(smtp.Host) == "" {
		return "", &apperrors.Error{Code: apperrors.InvalidInput, Message: "请先保存有效的 SMTP 配置后再发送测试邮件"}
	}
	htmlBody := `<div style="font-family:sans-serif;padding:24px;background:#111;color:#fff;border-radius:10px;">
		<h2 style="margin:0 0 12px;">贝壳AGI SMTP 发信测试成功</h2>
		<p style="margin:0;color:#bbb;">该测试邮件由管理后台发出，证明当前 SMTP 端口与加密模式已正确连通。</p>
	</div>`
	if err := s.mailer.Send(ctx, smtp, EmailMessage{
		To: recipient, Subject: "【贝壳AGI】SMTP 发信链路测试邮件", HTML: htmlBody,
	}); err != nil {
		return "", &apperrors.Error{Code: apperrors.Upstream, Message: "测试邮件发送失败: " + err.Error(), Cause: err}
	}
	return recipient, nil
}
