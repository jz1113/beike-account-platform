package auth

import (
	"context"

	"beike.local/cloud/src/backend/internal/auth/application"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

func (s *Service) openEmailCodeRepository(_ context.Context) (application.EmailCodeRepository, error) {
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return nil, err
	}
	return &dbauth.EmailCodes{DB: db}, nil
}
func (s *Service) loadCodeSMTP(ctx context.Context) (SMTPConfig, error) {
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return SMTPConfig{}, &apperrors.Error{Code: apperrors.Internal, Message: "数据库尚未就绪，请稍后重试", Cause: err}
	}
	defer db.Close()
	smtp, err := LoadSMTPConfig(ctx, db, s.cfg)
	if err != nil {
		return SMTPConfig{}, &apperrors.Error{Code: apperrors.Internal, Message: err.Error(), Cause: err}
	}
	return smtp, nil
}
