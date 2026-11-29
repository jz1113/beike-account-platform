package auth

import (
	"context"
	"strings"

	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

func (s *Service) mergeRuntimePolicy(ctx context.Context, base AuthPolicy) AuthPolicy {
	if strings.TrimSpace(s.cfg.SQLiteFile()) == "" {
		base.AllowPublicRegister = s.cfg.Enterprise == nil
		return base
	}
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		base.AllowPublicRegister = s.cfg.Enterprise == nil
		return base
	}
	defer db.Close()
	allowReg, reqMember := dbauth.ReadRuntimePolicy(ctx, db, s.cfg.Enterprise != nil)
	base.AllowPublicRegister = allowReg
	base.RequireMembershipForByok = reqMember
	return base
}

func (s *Service) standaloneUserSummary(ctx context.Context, user domain.Profile, policy AuthPolicy) UserSummary {
	summary := accountUserResponse(user)
	summary.EnterpriseMode = s.cfg.Enterprise != nil
	summary.CanUseCustomApiKey = !policy.RequireMembershipForByok || summary.ActiveKeyID != ""
	if strings.TrimSpace(s.cfg.SQLiteFile()) == "" {
		return summary
	}
	db, err := database.OpenRequired(s.cfg.SQLiteFile())
	if err != nil {
		return summary
	}
	defer db.Close()
	avatar, sig := dbauth.ReadUserProfileExtra(ctx, db, user.ID)
	summary.Avatar = avatar
	summary.Signature = sig
	return summary
}

func (s *Service) updateStandaloneProfile(ctx context.Context, userID, nickname, avatar, signature string) (domain.Profile, string, string, error) {
	db, err := s.adminDatabase()
	if err != nil {
		return domain.Profile{}, "", "", err
	}
	defer db.Close()
	cleanNick := strings.TrimSpace(nickname)
	if len([]rune(cleanNick)) > 40 {
		return domain.Profile{}, "", "", &apperrors.Error{Code: apperrors.InvalidInput, Message: "昵称长度不能超过 40 个字符"}
	}
	cleanSig := strings.TrimSpace(signature)
	if len([]rune(cleanSig)) > 120 {
		return domain.Profile{}, "", "", &apperrors.Error{Code: apperrors.InvalidInput, Message: "个性签名长度不能超过 120 个字符"}
	}
	prof, uErr := dbauth.SaveUserProfileExtra(ctx, db, userID, cleanNick, strings.TrimSpace(avatar), cleanSig, formatTS(s.now()))
	if uErr != nil {
		return domain.Profile{}, "", "", &apperrors.Error{Code: apperrors.Internal, Message: "保存个人资料失败", Cause: uErr}
	}
	savedAvatar, savedSig := dbauth.ReadUserProfileExtra(ctx, db, userID)
	return prof, savedAvatar, savedSig, nil
}

func (s *Service) changeStandalonePassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	if err := domain.ValidatePassword(newPassword); err != nil {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	db, err := s.adminDatabase()
	if err != nil {
		return err
	}
	defer db.Close()
	currentHash, err := dbauth.ReadStandaloneUserPasswordHash(ctx, db, userID)
	if err != nil {
		return &apperrors.Error{Code: apperrors.NotFound, Message: err.Error(), Cause: err}
	}
	if !VerifyPassword(oldPassword, currentHash) {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: "原密码校验不正确"}
	}
	nextHash, err := HashPassword(newPassword)
	if err != nil {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	if err := dbauth.UpdateStandaloneUserPassword(ctx, db, userID, nextHash, formatTS(s.now())); err != nil {
		return &apperrors.Error{Code: apperrors.Internal, Message: "更新密码失败", Cause: err}
	}
	return nil
}
