package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

type accountRepoStub struct {
	AccountRepository
	tx *accountTxStub
}

func (*accountRepoStub) PasswordAttempt(context.Context, string, string) (LoginAttempt, error) {
	return LoginAttempt{}, nil
}
func (*accountTxStub) PasswordAttempt(context.Context, string, string) (LoginAttempt, error) {
	return LoginAttempt{}, nil
}

func (*accountRepoStub) AccountByEmail(context.Context, string) (domain.Account, bool, error) {
	return domain.Account{Profile: domain.Profile{ID: "usr_1", Status: "active"}, PasswordHash: "prior"}, true, nil
}

func (*accountRepoStub) Close() error                                        { return nil }
func (r *accountRepoStub) Begin(context.Context) (AccountTransaction, error) { return r.tx, nil }
func (*accountRepoStub) Quota(context.Context, string) (domain.KeyQuota, error) {
	return domain.KeyQuota{}, nil
}

type accountTxStub struct {
	AccountTransaction
	events  []string
	session domain.Session
}

func (t *accountTxStub) Commit() error   { t.events = append(t.events, "commit"); return nil }
func (t *accountTxStub) Rollback() error { t.events = append(t.events, "rollback"); return nil }
func (*accountTxStub) AccountByEmail(context.Context, string) (domain.Account, bool, error) {
	return domain.Account{Profile: domain.Profile{ID: "usr_1", Status: "active"}}, true, nil
}
func (t *accountTxStub) TouchAccount(context.Context, string, time.Time) error {
	t.events = append(t.events, "touch")
	return nil
}
func (t *accountTxStub) InsertSession(_ context.Context, session domain.Session) error {
	t.events = append(t.events, "session")
	t.session = session
	return nil
}

func accountTestService(tx *accountTxStub, now time.Time) *AccountService {
	return NewAccountService(AccountDependencies{
		Open:     func(context.Context) (AccountRepository, error) { return &accountRepoStub{tx: tx}, nil },
		Now:      func() time.Time { return now },
		NewID:    func(prefix string) (string, error) { return prefix + "_1", nil },
		NewToken: func() (string, string, error) { return "token", "hash", nil },
	}, 30*24*time.Hour)
}

func TestPasswordLoginRequiresCurrentCredentialAtSessionIssuance(t *testing.T) {
	tx := &accountTxStub{}
	service := accountTestService(tx, time.Now())
	service.deps.VerifyPassword = func(stored, supplied string) bool { return stored == supplied }
	result, err := service.LoginPassword(context.Background(), LoginCommand{Email: "a@example.com", Password: "prior"})
	var failure *apperrors.Error
	if !errors.As(err, &failure) || failure.Code != apperrors.Unauthorized || result.Token != "" || tx.session.ID != "" {
		t.Fatalf("changed credential must leave session unsigned: %v", err)
	}
}

func TestPasswordAttemptPauseAndExpiry(t *testing.T) {
	now := time.Now()
	attempt := LoginAttempt{}
	for range 4 {
		attempt = attempt.nextFailure(now, 5, 15*time.Minute)
		if !attempt.LockedUntil.IsZero() {
			t.Fatal("paused before the configured limit")
		}
	}
	attempt = attempt.nextFailure(now, 5, 15*time.Minute)
	if attempt.Failures != 5 || !attempt.LockedUntil.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("pause: %+v", attempt)
	}
	if next := attempt.nextFailure(now.Add(time.Minute), 5, 15*time.Minute); next != attempt {
		t.Fatal("active pause was extended")
	}
	next := attempt.nextFailure(attempt.LockedUntil, 5, 15*time.Minute)
	if next.Failures != 1 || !next.LockedUntil.IsZero() {
		t.Fatalf("expired pause: %+v", next)
	}
}

func TestStepPasswordAttemptProgression(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	attempt := LoginAttempt{}
	wantDurations := map[int]time.Duration{
		5:  1 * time.Minute,
		7:  3 * time.Minute,
		9:  5 * time.Minute,
		10: 15 * time.Minute,
		11: 15 * time.Minute,
	}
	for i := 1; i <= 11; i++ {
		var remaining int
		attempt, remaining = attempt.nextStepFailure(now)
		if attempt.Failures != i {
			t.Fatalf("step %d: failures=%d", i, attempt.Failures)
		}
		if d, locked := wantDurations[i]; locked {
			if remaining != 0 || !attempt.LockedUntil.Equal(now.Add(d)) {
				t.Fatalf("step %d: expected lock %v remaining=0, got %+v remaining=%d", i, d, attempt, remaining)
			}
			now = attempt.LockedUntil
		} else if !attempt.LockedUntil.IsZero() {
			t.Fatalf("step %d: expected grace retry without lock, got %+v", i, attempt)
		}
	}

}
