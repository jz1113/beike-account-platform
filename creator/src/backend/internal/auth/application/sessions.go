package application

import (
	"context"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
)

func (s *AccountService) createSession(ctx context.Context, tx AccountTransaction, userID string, client ClientInfo, now time.Time) (string, error) {
	id, err := s.deps.NewID("ses")
	if err != nil {
		return "", err
	}
	raw, hash, err := s.deps.NewToken()
	if err != nil {
		return "", err
	}
	ua := strings.TrimSpace(client.UserAgent)
	if len(ua) > 256 {
		ua = ua[:256]
	}
	err = tx.InsertSession(ctx, domain.Session{ID: id, UserID: userID, TokenHash: hash, IP: client.IP, UserAgent: ua, CreatedAt: now, ExpiresAt: now.Add(s.sessionTTL)})
	if err != nil {
		return "", err
	}
	return raw, nil
}

func (s *AccountService) Authenticate(ctx context.Context, token string) (domain.Identity, bool) {
	if strings.TrimSpace(token) == "" {
		return domain.Identity{}, false
	}
	repo, err := s.open(ctx)
	if err != nil {
		s.observe(ctx, "auth.session_store_open_failed", err)
		return domain.Identity{}, false
	}
	defer s.close(ctx, repo)
	return s.authenticate(ctx, repo, token)
}

func (s *AccountService) authenticate(ctx context.Context, repo AccountRepository, token string) (domain.Identity, bool) {
	if strings.TrimSpace(token) == "" {
		return domain.Identity{}, false
	}
	hash := s.deps.HashToken(token)
	session, found, err := repo.Session(ctx, hash)
	if err != nil {
		s.observe(ctx, "auth.session_read_failed", err)
		return domain.Identity{}, false
	}
	if !found || session.Status != "active" {
		return domain.Identity{}, false
	}
	if !session.ExpiresAt.After(s.deps.Now()) {
		s.observe(ctx, "auth.expired_session_delete_failed", repo.DeleteSession(ctx, hash))
		return domain.Identity{}, false
	}
	identity := session.Identity
	if strings.TrimSpace(identity.WorkspaceID) == "" {
		identity.WorkspaceID = "ws_" + strings.TrimPrefix(identity.UserID, "usr_")
	}
	return identity, true
}

// Logout keeps the historical best-effort revocation contract while exposing
// storage failures to the observer. The transport always expires its cookie.
func (s *AccountService) Logout(ctx context.Context, token string) {
	if strings.TrimSpace(token) == "" {
		return
	}
	repo, err := s.open(ctx)
	if err != nil {
		s.observe(ctx, "auth.logout_store_open_failed", err)
		return
	}
	defer s.close(ctx, repo)
	s.observe(ctx, "auth.logout_revoke_failed", repo.DeleteSession(ctx, s.deps.HashToken(token)))
}

type CurrentAccount struct {
	Authenticated bool
	User          domain.Profile
	Quota         domain.KeyQuota
}

func (s *AccountService) Current(ctx context.Context, token string) (CurrentAccount, error) {
	var result CurrentAccount
	if strings.TrimSpace(token) == "" {
		return result, nil
	}
	repo, err := s.open(ctx)
	if err != nil {
		s.observe(ctx, "auth.current_store_open_failed", err)
		return result, nil
	}
	defer s.close(ctx, repo)
	identity, ok := s.authenticate(ctx, repo, token)
	if !ok {
		return result, nil
	}
	profile, err := repo.Profile(ctx, identity.UserID)
	if err != nil {
		s.observe(ctx, "auth.current_profile_read_failed", err)
		return result, nil
	}
	result.Authenticated, result.User = true, profile
	result.Quota = s.quota(ctx, repo, profile.ActiveKeyID)
	return result, nil
}

func (s *AccountService) quota(ctx context.Context, repo AccountRepository, key string) domain.KeyQuota {
	quota, err := repo.Quota(ctx, key)
	if err != nil {
		s.observe(ctx, "auth.quota_read_failed", err)
	}
	return quota
}
