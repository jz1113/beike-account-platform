package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/auth/application"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/httpx"
)

// HandleSendEmailCode preserves the public envelope while delegating the use case.
func (s *Service) HandleSendEmailCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return
	}
	result, err := s.emailCodes.Send(r.Context(), application.SendEmailCodeCommand{Email: body.Email, Purpose: body.Purpose, RequestIP: ClientIP(r)})
	if err != nil {
		status := http.StatusInternalServerError
		response := map[string]any{"success": false, "error": err.Error()}
		var failure *apperrors.Error
		if errors.As(err, &failure) {
			statuses := map[apperrors.Code]int{apperrors.InvalidInput: 400, apperrors.Conflict: 409, apperrors.NotFound: 404, apperrors.Forbidden: 403, apperrors.RateLimited: 429, apperrors.Unavailable: 503, apperrors.Upstream: 502}
			if value, ok := statuses[failure.Code]; ok {
				status = value
			}
			if failure.RetryAfterSec > 0 {
				response["retryAfterSec"] = failure.RetryAfterSec
			}
		}
		httpx.WriteJSON(w, status, response)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "cooldownSec": result.CooldownSec, "expiresInSec": result.ExpiresInSec})
}

func (s *Service) newEmailCodeService() *application.EmailCodeService {
	return application.NewEmailCodeService(application.EmailCodeDependencies{
		Open:            s.openEmailCodeRepository,
		PrepareDelivery: s.prepareCodeDelivery,
		NewCode:         func() (string, error) { return NewNumericCode(6) },
		NewID:           func() (string, error) { return NewID("ec") },
		Now:             s.now,
		Observe: func(ctx context.Context, event string, err error) {
			logging.From(ctx).ErrorContext(ctx, event, "error_type", fmt.Sprintf("%T", err))
		},
	}, application.EmailCodePolicy{Cooldown: EmailCodeCooldown, TTL: EmailCodeTTL, IPHourlyLimit: EmailCodeIPHourlyLimit})
}

func (s *Service) prepareCodeDelivery(ctx context.Context) (application.CodeSender, error) {
	smtp, err := s.loadCodeSMTP(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(smtp.Host) == "" {
		return nil, &apperrors.Error{Code: apperrors.Unavailable, Message: "服务端尚未配置 SMTP 邮件服务器，请联系管理员在后台完成配置"}
	}
	return func(ctx context.Context, email, purpose, code string) error {
		subject, html := BuildVerificationCodeEmail(purpose, code)
		return s.mailer.Send(ctx, smtp, EmailMessage{To: email, Subject: subject, HTML: html})
	}, nil
}
