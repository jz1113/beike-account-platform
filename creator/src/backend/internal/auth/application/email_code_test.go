package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
)

type codeStore struct {
	last       time.Time
	count      int
	saved      *EmailCodeRecord
	removed    string
	cleanupErr error
}

func (*codeStore) Close() error                                                  { return nil }
func (*codeStore) Account(context.Context, string) (bool, string, error)         { return false, "", nil }
func (s *codeStore) LastSent(context.Context, string, string) (time.Time, error) { return s.last, nil }
func (s *codeStore) CountIP(context.Context, string, time.Time) (int, error)     { return s.count, nil }
func (s *codeStore) Reserve(_ context.Context, code EmailCodeRecord, check func(EmailCodeEligibility) (bool, error)) (bool, error) {
	send, err := check(s)
	if err != nil {
		return false, err
	}
	s.saved = &code
	return send, nil
}
func (s *codeStore) DiscardFailed(_ context.Context, id string, _ time.Time) error {
	s.removed = id
	return s.cleanupErr
}

func TestEmailDeliveryFailureRollsBackAndObservesStorageFailure(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cleanupErr := errors.New("store failed")
	store := &codeStore{cleanupErr: cleanupErr}
	observed := map[string]error{}
	sendErr := errors.New("send failed")
	service := NewEmailCodeService(EmailCodeDependencies{
		Open:    func(context.Context) (EmailCodeRepository, error) { return store, nil },
		Now:     func() time.Time { return now },
		NewCode: func() (string, error) { return "123456", nil },
		NewID:   func() (string, error) { return "code", nil },
		PrepareDelivery: func(context.Context) (CodeSender, error) {
			return func(_ context.Context, email, purpose, code string) error {
				if email != "a@example.com" || purpose != "register" || code != "123456" {
					t.Fatal("delivery contract changed")
				}
				return sendErr
			}, nil
		},
		Observe: func(_ context.Context, event string, err error) { observed[event] = err },
	}, EmailCodePolicy{Cooldown: time.Minute, TTL: 10 * time.Minute, IPHourlyLimit: 20})
	_, err := service.Send(context.Background(), SendEmailCodeCommand{Email: " A@example.com ", Purpose: "REGISTER", RequestIP: "127.0.0.1"})
	if err != nil || store.removed != "code" || !errors.Is(observed["auth.email_code_rollback_failed"], cleanupErr) || !errors.Is(observed["auth.email_code_delivery_failed"], sendErr) {
		t.Fatalf("failure/rollback: %v %+v", err, store)
	}
	if store.saved.CodeHash != domain.HashEmailCode("a@example.com", "register", "123456") || store.saved.ExpiresAt != now.Add(10*time.Minute) {
		t.Fatal("stored code contract changed")
	}
}

func TestEmailCooldownPreventsEntropyAndDelivery(t *testing.T) {
	now := time.Now()
	store := &codeStore{last: now.Add(-30 * time.Second)}
	service := NewEmailCodeService(EmailCodeDependencies{
		Open:            func(context.Context) (EmailCodeRepository, error) { return store, nil },
		Now:             func() time.Time { return now },
		PrepareDelivery: func(context.Context) (CodeSender, error) { t.Fatal("limited request prepared mail"); return nil, nil },
		NewCode:         func() (string, error) { t.Fatal("limited request created code"); return "", nil },
	}, EmailCodePolicy{Cooldown: time.Minute, TTL: 10 * time.Minute, IPHourlyLimit: 20})
	result, err := service.Send(context.Background(), SendEmailCodeCommand{Email: "a@example.com", Purpose: "register"})
	if err != nil || result.CooldownSec != 60 || store.saved != nil {
		t.Fatalf("cooldown: %v", err)
	}
}
