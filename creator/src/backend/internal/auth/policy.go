package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

// AuthPolicy 描述对前端公开的注册、邮件验证及未来商业化策略开关。
type AuthPolicy struct {
	RequireEmailCodeOnRegister bool `json:"requireEmailCodeOnRegister"`
	SMTPConfigured             bool `json:"smtpConfigured"`
	AllowPublicRegister        bool `json:"allowPublicRegister"`
	RequireMembershipForByok   bool `json:"requireMembershipForByok"`
}

// RuntimePolicy 读取运行时当前使用的认证策略。
func RuntimePolicy(ctx context.Context, cfg config.Config) AuthPolicy {
	if cfg.SQLiteFile() == "" {
		return LoadAuthPolicy(ctx, nil, cfg)
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return LoadAuthPolicy(ctx, nil, cfg)
	}
	defer db.Close()
	return LoadAuthPolicy(ctx, db, cfg)
}

// LoadAuthPolicy reads the same effective registration policy as user sign-in.
func LoadAuthPolicy(ctx context.Context, db *sql.DB, cfg config.Config) AuthPolicy {
	configured := strings.TrimSpace(cfg.SMTPHost) != ""
	enterpriseMode := cfg.Enterprise != nil
	if db == nil {
		return AuthPolicy{
			SMTPConfigured:      configured,
			AllowPublicRegister: !enterpriseMode,
		}
	}
	repository := dbauth.Accounts{DB: db, SMTPConfigured: configured}
	out := accountPolicyResponse(repository.Policy(ctx))
	allowReg, reqMember := dbauth.ReadRuntimePolicy(ctx, db, enterpriseMode)
	out.AllowPublicRegister = allowReg
	out.RequireMembershipForByok = reqMember
	return out
}

func SaveRegisterEmailCodePolicy(ctx context.Context, db *sql.DB, cfg config.Config, required bool, nowTS string) (AuthPolicy, error) {
	if required && !LoadAuthPolicy(ctx, db, cfg).SMTPConfigured {
		return AuthPolicy{}, errors.New("请先保存有效的 SMTP 邮件服务器配置后再开启注册邮箱验证")
	}
	repository := dbauth.Accounts{DB: db}
	if err := repository.SetRegistrationEmailCode(ctx, required, nowTS); err != nil {
		return AuthPolicy{}, fmt.Errorf("保存注册验证策略失败: %w", err)
	}
	return LoadAuthPolicy(ctx, db, cfg), nil
}

func SaveRuntimePolicySettings(ctx context.Context, db *sql.DB, cfg config.Config, requireEmailCode, allowPublicRegister, requireMembershipForByok *bool, nowTS string) (AuthPolicy, error) {
	if requireEmailCode != nil {
		if _, err := SaveRegisterEmailCodePolicy(ctx, db, cfg, *requireEmailCode, nowTS); err != nil {
			return AuthPolicy{}, err
		}
	}
	if allowPublicRegister != nil || requireMembershipForByok != nil {
		if err := dbauth.WriteRuntimePolicy(ctx, db, allowPublicRegister, requireMembershipForByok, nowTS); err != nil {
			return AuthPolicy{}, fmt.Errorf("保存开放策略失败: %w", err)
		}
	}
	return LoadAuthPolicy(ctx, db, cfg), nil
}
