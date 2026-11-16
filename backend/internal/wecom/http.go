package wecom

import (
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"beike/internal/platform"
)

func forbid(u platform.User) error {
	if u.Role != platform.RoleSuperAdmin {
		return platform.ErrForbidden
	}
	return nil
}

// Config 返回日报开关和群机器人地址。仅高级管理员可调用。
func Config(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := forbid(u); err != nil {
		return err
	}
	enabled, webhook, deadline, err := loadConfig(r.Context())
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"enabled": enabled, "webhook_url": webhook, "deadline": deadline})
	return nil
}

// SaveConfig 保存日报开关和群机器人地址。仅高级管理员可调用。
func SaveConfig(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := forbid(u); err != nil {
		return err
	}
	var in struct {
		Enabled    bool   `json:"enabled"`
		WebhookURL string `json:"webhook_url"`
		Deadline   string `json:"deadline"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	webhook := strings.TrimSpace(in.WebhookURL)
	if webhook != "" {
		if err := validateWebhook(webhook); err != nil {
			return err
		}
	}
	if in.Enabled && webhook == "" {
		return platform.Invalid("启用每日发送前请填写群机器人 Webhook")
	}
	deadline, err := parseDeadline(in.Deadline)
	if err != nil {
		return err
	}
	clock := formatClock(deadline)
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE settings SET wecom_enabled=$1, wecom_webhook_url=$2, wecom_deadline=$3::time WHERE id=1`, in.Enabled, webhook, clock); err != nil {
			return err
		}
		return platform.Audit(r.Context(), tx, u, "企业微信日报配置", map[string]any{"enabled": in.Enabled, "webhook_set": webhook != "", "deadline": clock})
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"enabled": in.Enabled, "webhook_url": webhook, "deadline": clock})
	return nil
}
