package application

import (
	"context"
	"errors"
	"reflect"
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
	code          domain.VerificationCode
	events        []string
	clearedEmails []string
	session       domain.Session
	sessionErr    error
}

func (t *accountTxStub) ClearPasswordAttemptsByEmail(_ context.Context, email string) error {
	t.events = append(t.events, "clear_attempts")
	t.clearedEmails = append(t.clearedEmails, email)
	return nil
}

func (t *accountTxStub) LatestCode(context.Context, string, string) (domain.VerificationCode, bool, error) {
	return t.code, true, nil
}
func (t *accountTxStub) IncrementCodeAttempts(context.Context, string) error {
	t.events = append(t.events, "attempt")
	return nil
}
func (t *accountTxStub) ConsumeCode(context.Context, string, time.Time) error {
	t.events = append(t.events, "consume")
	return nil
}
func (t *accountTxStub) Commit() error   { t.events = append(t.events, "commit"); return nil }
func (t *accountTxStub) Rollback() error { t.events = append(t.events, "rollback"); return nil }
func (*accountTxStub) AccountByEmail(context.Context, string) (domain.Account, bool, error) {
	return domain.Account{Profile: domain.Profile{ID: "usr_1", Status: "active"}}, true, nil
}
func (t *accountTxStub) UpdatePassword(context.Context, string, string, time.Time) error {
	t.events = append(t.events, "password")
	return nil
}
func (t *accountTxStub) DeleteUserSessions(context.Context, string) error {
	t.events = append(t.events, "revoke")
	return nil
}
func (t *accountTxStub) TouchAccount(context.Context, string, time.Time) error {
	t.events = append(t.events, "touch")
	return nil
}
func (t *accountTxStub) InsertSession(_ context.Context, session domain.Session) error {
	t.events = append(t.events, "session")
	t.session = session
	return t.sessionErr
}

func accountTestService(tx *accountTxStub, now time.Time) *AccountService {
	return NewAccountService(AccountDependencies{
		Open:         func(context.Context) (AccountRepository, error) { return &accountRepoStub{tx: tx}, nil },
		Now:          func() time.Time { return now },
		EqualDigest:  func(a, b string) bool { return a == b },
		HashPassword: func(string) (string, error) { return "new-hash", nil },
		NewID:        func(prefix string) (string, error) { return prefix + "_1", nil },
		NewToken:     func() (string, string, error) { return "token", "hash", nil },
	}, AccountPolicy{CodeMaxAttempts: 5, SessionTTL: 30 * 24 * time.Hour})
}

func TestWrongCodeCommitsAttemptWithoutIssuingSession(t *testing.T) {
	now := time.Now()
	tx := &accountTxStub{code: domain.VerificationCode{Hash: "different", ExpiresAt: now.Add(time.Minute)}}
	_, err := accountTestService(tx, now).LoginCode(context.Background(), CodeLoginCommand{Email: "a@example.com", Code: "123456"})
	var failure *apperrors.Error
	if !errors.As(err, &failure) || failure.Code != apperrors.InvalidInput {
		t.Fatalf("error = %v", err)
	}
	if !reflect.DeepEqual(tx.events, []string{"attempt", "commit", "rollback"}) {
		t.Fatalf("events = %v", tx.events)
	}
}

func TestResetPasswordKeepsRevocationAndNewSessionAtomic(t *testing.T) {
	for _, failSession := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "session_failure"}[failSession], func(t *testing.T) {
			now := time.Now()
			tx := &accountTxStub{code: domain.VerificationCode{Hash: domain.HashEmailCode("a@example.com", "reset", "123456"), ExpiresAt: now.Add(time.Minute)}}
			if failSession {
				tx.sessionErr = errors.New("write failed")
			}
			result, err := accountTestService(tx, now).LoginCode(context.Background(), CodeLoginCommand{Email: "a@example.com", Code: "123456", ResetPassword: true, Password: "new-password", Client: ClientInfo{IP: "127.0.0.1", UserAgent: " browser "}})
			want := []string{"consume", "password", "revoke", "clear_attempts", "session"}
			if failSession {
				if err == nil || result.Token != "" {
					t.Fatalf("failed session exposed success: %+v, %v", result, err)
				}
			} else {
				if err != nil || result.Token != "token" {
					t.Fatalf("login = %+v, %v", result, err)
				}
				want = append(want, "commit")
			}
			want = append(want, "rollback")
			if !reflect.DeepEqual(tx.events, want) {
				t.Fatalf("transaction events = %v", tx.events)
			}
			if tx.session.TokenHash != "hash" || tx.session.UserAgent != "browser" || !tx.session.ExpiresAt.Equal(now.Add(30*24*time.Hour)) {
				t.Fatalf("session = %+v", tx.session)
			}
		})
	}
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

func TestStepPasswordAttemptProgressionAndCodeClear(t *testing.T) {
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

	tx := &accountTxStub{code: domain.VerificationCode{Hash: domain.HashEmailCode("a@example.com", "login", "123456"), ExpiresAt: now.Add(time.Minute)}}
	if _, err := accountTestService(tx, now).LoginCode(context.Background(), CodeLoginCommand{Email: "a@example.com", Code: "123456"}); err != nil {
		t.Fatalf("login code: %v", err)
	}
	if len(tx.clearedEmails) != 1 || tx.clearedEmails[0] != "a@example.com" {
		t.Fatalf("expected LoginCode to clear password attempts, got %v", tx.clearedEmails)
	}
}
