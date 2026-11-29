package auth

import (
	"context"
	"fmt"
	"strings"
	"time"

	authdomain "beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

// ErrUserAccountNotFound 表示按邮箱或标识未找到对应的普通用户账号。
var ErrUserAccountNotFound = &apperrors.Error{Code: apperrors.NotFound, Message: "未找到该邮箱对应的用户账号"}

// UnlockUserByEmail 清除指定邮箱的密码登录失败计数与锁定状态。
func UnlockUserByEmail(ctx context.Context, cfg config.Config, rawEmail string) (int64, error) {
	email, err := authdomain.NormalizeEmail(rawEmail)
	if err != nil {
		return 0, &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return 0, &apperrors.Error{Code: apperrors.Internal, Message: "读取数据库失败", Cause: err}
	}
	defer db.Close()
	cleared, err := dbauth.ClearEmailPasswordAttempts(ctx, db, email)
	if err != nil {
		return 0, &apperrors.Error{Code: apperrors.Internal, Message: "解除登录限制失败", Cause: err}
	}
	return cleared, nil
}

// UnlockAllUsers 清除所有账号的密码登录失败计数与锁定状态（用于服务端紧急恢复）。
func UnlockAllUsers(ctx context.Context, cfg config.Config) (int64, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return 0, &apperrors.Error{Code: apperrors.Internal, Message: "读取数据库失败", Cause: err}
	}
	defer db.Close()
	cleared, err := dbauth.ClearAllPasswordAttempts(ctx, db)
	if err != nil {
		return 0, &apperrors.Error{Code: apperrors.Internal, Message: "解除全部登录限制失败", Cause: err}
	}
	return cleared, nil
}

// ResetUserPasswordByEmail 重置指定邮箱用户的登录密码，吊销其旧会话并解除登录限制。
func ResetUserPasswordByEmail(ctx context.Context, cfg config.Config, rawEmail, newPassword string) error {
	email, err := authdomain.NormalizeEmail(rawEmail)
	if err != nil {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	if strings.TrimSpace(newPassword) == "" {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: "请输入新密码"}
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return &apperrors.Error{Code: apperrors.InvalidInput, Message: err.Error(), Cause: err}
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return &apperrors.Error{Code: apperrors.Internal, Message: "读取数据库失败", Cause: err}
	}
	defer db.Close()
	found, err := dbauth.ResetUserPasswordAndUnlock(ctx, db, email, hash, time.Now().UTC())
	if err != nil {
		return &apperrors.Error{Code: apperrors.Internal, Message: fmt.Sprintf("重置用户密码失败: %v", err), Cause: err}
	}
	if !found {
		return ErrUserAccountNotFound
	}
	return nil
}

// PurgeExpiredState 清理已过期的认证会话和超过保留期的陈旧密码登录失败记录。
func PurgeExpiredState(ctx context.Context, cfg config.Config, now time.Time) error {
	if strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return nil
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	return dbauth.PurgeExpiredAuthRecords(ctx, db, now)
}
