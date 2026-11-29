package auth

import (
	"errors"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/auth/application"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func enterpriseUserFromIdentity(_ config.Config, ent *config.EnterpriseIdentity) UserSummary {
	status := "disabled"
	if ent.YuntuEnabled {
		status = "active"
	}
	uid := strings.TrimSpace(ent.YuntuUserID)
	if uid == "" {
		uid = "ent_u_0"
	}
	nickname := strings.TrimSpace(ent.Nickname)
	if nickname == "" {
		nickname = ent.Username
	}
	accountType := strings.TrimSpace(ent.AccountType)
	if accountType == "" {
		accountType = "internal"
		if ent.Role == "admin" {
			accountType = "admin"
		} else if ent.IsSupplier {
			accountType = "supplier"
		}
	}
	manageEntry := strings.TrimSpace(ent.ManageEntryPath)
	if manageEntry == "" {
		manageEntry = "/manage/"
	}
	return UserSummary{
		ID:                 uid,
		Email:              strings.TrimSpace(ent.Email),
		Nickname:           nickname,
		Status:             status,
		WorkspaceID:        ent.WorkspaceID,
		ActiveKeyID:        ent.YuntuKeyID,
		Avatar:             strings.TrimSpace(ent.Avatar),
		Signature:          strings.TrimSpace(ent.Signature),
		Phone:              strings.TrimSpace(ent.Phone),
		Department:         strings.TrimSpace(ent.Department),
		Title:              strings.TrimSpace(ent.Title),
		MustChangePwd:      ent.MustChangePwd,
		AccountType:        accountType,
		AIGCUserID:         ent.AIGCUserID,
		Username:           ent.Username,
		Role:               ent.Role,
		BizLine:            strings.TrimSpace(ent.BizLine),
		DeptCode:           strings.TrimSpace(ent.DeptCode),
		DeptAllProjects:    ent.DeptAllProjects,
		OrgID:              ent.OrgID,
		OrgName:            ent.OrgName,
		GroupName:          strings.TrimSpace(ent.GroupName),
		IsSupplier:         ent.IsSupplier,
		AllowedProjects:    ent.AllowedProjects,
		EnterpriseMode:     true,
		YuntuEnabled:       ent.YuntuEnabled,
		CanAccessManage:    ent.CanAccessManage || ent.Role != "c_user",
		ManageEntryPath:    manageEntry,
		CanUseCustomApiKey: ent.CanUseCustomApiKey || (ent.Role != "c_user" && ent.YuntuEnabled),
	}
}

func (s *Service) handleEnterpriseLoginPassword(w http.ResponseWriter, r *http.Request) {
	var body passwordLoginBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeAccountError(w, err)
		return
	}
	acct := body.account()
	ent, token, entErr := s.cfg.Enterprise.LoginWithCredentials(r.Context(), acct, body.Password, ClientIP(r))
	if entErr == nil && ent != nil {
		s.cfg.Enterprise.WriteSSOCookie(w, r, token)
		quota := s.syncEnterpriseUserQuota(r.Context(), ent)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"authenticated":  true,
			"enterpriseMode": true,
			"yuntuDisabled":  !ent.YuntuEnabled,
			"user":           enterpriseUserFromIdentity(s.cfg, ent),
			"quota":          quota,
		})
		return
	}
	// 独立账号使用原邮箱、密码和独立会话。
	if errors.Is(entErr, config.ErrEnterpriseAccountNotFound) && strings.Contains(acct, "@") {
		result, err := s.accounts.LoginPassword(r.Context(), application.LoginCommand{
			Email: acct, Password: body.Password, Client: accountClient(r), LegacyEnterpriseLogin: true,
		})
		if reporter, ok := s.cfg.Enterprise.(interface {
			RecordStandaloneLoginResult(account, clientIP string, success bool)
		}); ok {
			reporter.RecordStandaloneLoginResult(acct, ClientIP(r), err == nil)
		}
		if err != nil {
			writeAccountError(w, err)
			return
		}
		s.writeStandaloneLogin(w, r, result)
		return
	}
	if entErr == nil {
		entErr = errors.New("账号或密码错误")
	}
	httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
		"success":        false,
		"enterpriseMode": true,
		"error":          entErr.Error(),
	})
}

func (s *Service) handleEnterpriseLogout(w http.ResponseWriter, r *http.Request) {
	_ = s.cfg.Enterprise.Logout(r.Context(), r)
	s.cfg.Enterprise.ClearSSOCookie(w, r)
	s.accounts.Logout(r.Context(), readCookie(r, UserSessionCookieName))
	setSessionCookie(w, r, UserSessionCookieName, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "enterpriseMode": true})
}

func (s *Service) handleEnterpriseMe(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ssoTicket"))
	if ticket == "" {
		ticket = strings.TrimSpace(r.URL.Query().Get("sso_ticket"))
	}
	var ent *config.EnterpriseIdentity
	var err error
	if ticket != "" {
		var token string
		ent, token, err = s.cfg.Enterprise.ExchangeSSOTicket(r.Context(), ticket)
		if err == nil && ent != nil && ent.YuntuEnabled && token != "" {
			s.cfg.Enterprise.WriteSSOCookie(w, r, token)
		}
	} else {
		ent, err = s.cfg.Enterprise.AuthenticateRequest(r.Context(), r)
	}
	if err == nil && ent != nil {
		quota := s.syncEnterpriseUserQuota(r.Context(), ent)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":        true,
			"authenticated":  true,
			"yuntuDisabled":  !ent.YuntuEnabled,
			"enterpriseMode": true,
			"user":           enterpriseUserFromIdentity(s.cfg, ent),
			"quota":          quota,
		})
		return
	}
	if _, ok := s.AuthenticateUserRequest(r); ok {
		s.HandleMe(w, r)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"authenticated":  false,
		"enterpriseMode": true,
		"user":           nil,
	})
}
