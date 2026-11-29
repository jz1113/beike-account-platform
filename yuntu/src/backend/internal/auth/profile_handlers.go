package auth

import (
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

// UpdateProfile 允许已登录用户（企业内部/供应商/C端）同步更新昵称、头像与个性签名。
func UpdateProfile(cfg config.Config) http.Handler {
	svc := NewService(cfg)
	return http.HandlerFunc(svc.HandleUpdateProfile)
}

// ChangePassword 允许已登录用户（企业内部/供应商/C端）在创作工作台直接修改登录密码。
func ChangePassword(cfg config.Config) http.Handler {
	svc := NewService(cfg)
	return http.HandlerFunc(svc.HandleChangePassword)
}

func (s *Service) HandleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Nickname   string  `json:"nickname"`
		Signature  *string `json:"signature"`
		Avatar     *string `json:"avatar"`
		Email      *string `json:"email"`
		Phone      *string `json:"phone"`
		Department *string `json:"department"`
		Title      *string `json:"title"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeAccountError(w, err)
		return
	}
	if s.cfg.Enterprise != nil {
		if ent, err := s.cfg.Enterprise.AuthenticateRequest(r.Context(), r); err == nil && ent != nil {
			updated, uErr := s.cfg.Enterprise.UpdateUserProfile(
				r.Context(), ent.AIGCUserID, config.EnterpriseProfileUpdate{
					Nickname:   body.Nickname,
					Signature:  body.Signature,
					Avatar:     body.Avatar,
					Email:      body.Email,
					Phone:      body.Phone,
					Department: body.Department,
					Title:      body.Title,
				},
			)
			if uErr != nil {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": uErr.Error()})
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success": true,
				"user":    enterpriseUserFromIdentity(s.cfg, updated),
			})
			return
		}
	}
	identity, ok := s.AuthenticateUserRequest(r)
	if !ok {
		httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "请先登录账号"})
		return
	}
	sigVal := ""
	if body.Signature != nil {
		sigVal = *body.Signature
	}
	avatarVal := ""
	if body.Avatar != nil {
		avatarVal = *body.Avatar
	}
	prof, avatar, sig, err := s.updateStandaloneProfile(r.Context(), identity.UserID, body.Nickname, avatarVal, sigVal)
	if err != nil {
		writeAccountError(w, err)
		return
	}
	policy := s.effectiveAuthPolicy(r.Context())
	summary := accountUserResponse(prof)
	summary.EnterpriseMode = s.cfg.Enterprise != nil
	summary.Avatar = avatar
	summary.Signature = sig
	summary.CanUseCustomApiKey = !policy.RequireMembershipForByok || summary.ActiveKeyID != ""
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "user": summary})
}

func (s *Service) HandleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeAccountError(w, err)
		return
	}
	if strings.TrimSpace(body.OldPassword) == "" || strings.TrimSpace(body.NewPassword) == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请输入原密码与新密码"})
		return
	}
	if s.cfg.Enterprise != nil {
		if ent, err := s.cfg.Enterprise.AuthenticateRequest(r.Context(), r); err == nil && ent != nil {
			if cErr := s.cfg.Enterprise.ChangeUserPassword(r.Context(), ent.AIGCUserID, body.OldPassword, body.NewPassword); cErr != nil {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": cErr.Error()})
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
			return
		}
	}
	identity, ok := s.AuthenticateUserRequest(r)
	if !ok {
		httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "请先登录账号"})
		return
	}
	if err := s.changeStandalonePassword(r.Context(), identity.UserID, body.OldPassword, body.NewPassword); err != nil {
		writeAccountError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}
