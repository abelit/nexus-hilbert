package authstore

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func newTestRepo(t *testing.T) (*Repo, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "auth.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, Migrate(db))
	return NewRepo(db), db
}

func TestChallengeAndTicketSingleUse(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, repo.CreateChallenge(ctx, &model.CaptchaChallenge{
		Token: "tok1", IP: "1.2.3.4", ExpiresAt: now.Add(time.Minute),
	}))
	ok, err := repo.ConsumeChallenge(ctx, "tok1", now)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.ConsumeChallenge(ctx, "tok1", now)
	require.NoError(t, err)
	require.False(t, ok, "challenge must be single-use")

	require.NoError(t, repo.CreateTicket(ctx, &model.CaptchaTicket{
		Ticket: "tik1", IP: "1.2.3.4", ExpiresAt: now.Add(time.Minute),
	}))
	ok, err = repo.ConsumeTicket(ctx, "tik1", "9.9.9.9", now)
	require.NoError(t, err)
	require.False(t, ok, "ticket is IP bound")
	ok, err = repo.ConsumeTicket(ctx, "tik1", "1.2.3.4", now)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.ConsumeTicket(ctx, "tik1", "1.2.3.4", now)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestFailureLockoutAndUnlock(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	dims := []FailureDimension{
		{Key: "pair:1.2.3.4:abc", Threshold: 2, LockoutTTL: time.Minute},
		{Key: "ip:1.2.3.4", Threshold: 10, LockoutTTL: time.Minute},
		{Key: "user:abc", Threshold: 10, LockoutTTL: time.Minute},
	}
	require.NoError(t, repo.RecordFailure(ctx, now, 15*time.Minute, dims))
	locked, err := repo.IsLocked(ctx, "pair:1.2.3.4:abc", now)
	require.NoError(t, err)
	require.False(t, locked)

	later := now.Add(time.Second)
	require.NoError(t, repo.RecordFailure(ctx, later, 15*time.Minute, dims))
	locked, err = repo.IsLocked(ctx, "pair:1.2.3.4:abc", later)
	require.NoError(t, err)
	require.True(t, locked)

	// A further failure must not extend the absolute TTL.
	require.NoError(t, repo.RecordFailure(ctx, later.Add(time.Second), 15*time.Minute, dims))
	var lock model.LoginLockout
	require.NoError(t, repo.db.Where("`key` = ?", "pair:1.2.3.4:abc").First(&lock).Error)
	require.WithinDuration(t, later.Add(time.Minute), lock.ExpiresAt, time.Second)

	// Unlock by email clears user and all pair rows for that email hash.
	cleared, err := repo.Unlock(ctx, []string{"user:abc"}, []string{"pair:%:abc"})
	require.NoError(t, err)
	require.Equal(t, int64(1), cleared)
	locked, err = repo.IsLocked(ctx, "pair:1.2.3.4:abc", later)
	require.NoError(t, err)
	require.False(t, locked)

	require.NoError(t, repo.ClearFailure(ctx, "ip:1.2.3.4"))
	var n int64
	require.NoError(t, repo.db.Model(&model.LoginFailure{}).Where("`key` = ?", "ip:1.2.3.4").Count(&n).Error)
	require.Zero(t, n)
}

func TestChallengeRateFixedWindow(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	for i := 0; i < 3; i++ {
		ok, err := repo.CheckAndIncrementChallengeRate(ctx, "1.2.3.4", 3, time.Minute, now)
		require.NoError(t, err)
		require.True(t, ok, "call %d", i)
	}
	ok, err := repo.CheckAndIncrementChallengeRate(ctx, "1.2.3.4", 3, time.Minute, now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, ok, "fourth call in window must be limited")
	// After the fixed window ends, a fresh window starts.
	ok, err = repo.CheckAndIncrementChallengeRate(ctx, "1.2.3.4", 3, time.Minute, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
}

func TestTOTPStorage(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, repo.UpsertUserTOTP(ctx, &model.UserTOTP{UserID: 7, SecretEnc: "enc", EnabledAt: now}))
	got, err := repo.GetUserTOTP(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, "enc", got.SecretEnc)

	ok, err := repo.UpdateLastUsedStep(ctx, 7, 100)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.UpdateLastUsedStep(ctx, 7, 100)
	require.NoError(t, err)
	require.False(t, ok, "same step must not be accepted twice")
	ok, err = repo.UpdateLastUsedStep(ctx, 7, 99)
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = repo.UpdateLastUsedStep(ctx, 7, 101)
	require.NoError(t, err)
	require.True(t, ok)

	require.NoError(t, repo.ReplaceRecoveryCodes(ctx, 7, []string{"h1", "h2", "h3"}))
	rows, err := repo.ListUnusedRecoveryCodes(ctx, 7)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	ok, err = repo.ConsumeRecoveryCode(ctx, rows[0].ID, now)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = repo.ConsumeRecoveryCode(ctx, rows[0].ID, now)
	require.NoError(t, err)
	require.False(t, ok)
	left, err := repo.CountUnusedRecoveryCodes(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, int64(2), left)

	require.NoError(t, repo.CreateSession(ctx, &model.TOTPSession{
		Ticket: "t1", UserID: 7, Purpose: "verify", Flow: "login", ExpiresAt: now.Add(time.Minute),
	}))
	tries, err := repo.IncrementSessionTries(ctx, "t1")
	require.NoError(t, err)
	require.Equal(t, 1, tries)
	tries, err = repo.IncrementSessionTries(ctx, "t1")
	require.NoError(t, err)
	require.Equal(t, 2, tries)

	require.NoError(t, repo.DeleteUserTOTP(ctx, 7))
	_, err = repo.GetUserTOTP(ctx, 7)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = repo.GetSession(ctx, "t1")
	require.ErrorIs(t, err, errs.ErrNotFound)
}

func TestCleanupOnceRemovesExpiredRows(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, repo.CreateChallenge(ctx, &model.CaptchaChallenge{
		Token: "expired", ExpiresAt: now.Add(-time.Minute),
	}))
	require.NoError(t, repo.CreateSession(ctx, &model.TOTPSession{
		Ticket: "expired", UserID: 1, Purpose: "verify", Flow: "login", ExpiresAt: now.Add(-time.Minute),
	}))
	require.NoError(t, CleanupOnce(ctx, db, now))
	var n int64
	require.NoError(t, db.Model(&model.CaptchaChallenge{}).Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, db.Model(&model.TOTPSession{}).Count(&n).Error)
	require.Zero(t, n)
}

// MySQL rejects DDL that attaches a DEFAULT to TEXT/BLOB columns. Keep the
// login-security models free of that combination so AutoMigrate works on
// both backends.
func TestModelsHaveNoTextColumnDefaults(t *testing.T) {
	models := []any{
		&model.CaptchaChallenge{}, &model.CaptchaTicket{}, &model.LoginFailure{},
		&model.LoginLockout{}, &model.ChallengeRate{}, &model.UserTOTP{},
		&model.TOTPRecoveryCode{}, &model.TOTPSession{},
	}
	for _, m := range models {
		v := reflect.TypeOf(m).Elem()
		for i := 0; i < v.NumField(); i++ {
			tag := v.Field(i).Tag.Get("gorm")
			if strings.Contains(tag, "type:text") && strings.Contains(tag, "default:") {
				t.Errorf("%s.%s has a default on a TEXT column: %s", v.Name(), v.Field(i).Name, tag)
			}
		}
	}
}
