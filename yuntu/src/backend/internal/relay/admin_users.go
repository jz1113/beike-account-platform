package relay

import (
	"context"
	"database/sql"
	"errors"

	"beike.local/cloud/src/backend/internal/auth"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

func (s adminService) setUserStatus(ctx context.Context, userID string, next string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	res, err := db.ExecContext(ctx, `UPDATE "User" SET "status" = ?, "updatedAt" = ? WHERE "id" = ?`, next, nowTS(), userID)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "更新用户状态失败"}}
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到该用户"}}
	}
	return adminResult{body: map[string]any{"success": true}}
}

func (s adminService) lookupUserEmail(ctx context.Context, userID string) (string, *adminResult) {
	if userID == "" {
		res := adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到该用户"}}
		return "", &res
	}
	db, err := s.open()
	if err != nil {
		res := adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
		return "", &res
	}
	defer db.Close()

	var email string
	err = db.QueryRowContext(ctx, `SELECT "email" FROM "User" WHERE "id" = ?`, userID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		res := adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到该用户"}}
		return "", &res
	}
	if err != nil {
		res := adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "查询用户信息失败"}}
		return "", &res
	}
	return email, nil
}

func (s adminService) unlockUserLogin(ctx context.Context, userID string) adminResult {
	email, failRes := s.lookupUserEmail(ctx, userID)
	if failRes != nil {
		return *failRes
	}
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()
	if _, err := dbauth.ClearEmailPasswordAttempts(ctx, db, email); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "解除登录限制失败"}}
	}
	return adminResult{body: map[string]any{"success": true, "message": "已解除该账号的登录限制"}}
}

func (s adminService) resetUserPassword(ctx context.Context, userID, newPassword string) adminResult {
	email, failRes := s.lookupUserEmail(ctx, userID)
	if failRes != nil {
		return *failRes
	}
	if err := auth.ResetUserPasswordByEmail(ctx, s.cfg, email, newPassword); err != nil {
		code := apperrors.Internal
		var appErr *apperrors.Error
		if errors.As(err, &appErr) {
			code = appErr.Code
		}
		return adminResult{code: code, body: map[string]any{"success": false, "error": err.Error()}}
	}
	return adminResult{body: map[string]any{"success": true, "message": "已重置用户登录密码并解除登录限制"}}
}
