package captcha_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/data/authstore"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
)

func newUsecase(t *testing.T) (*captcha.Usecase, *authstore.Repo) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "captcha.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, authstore.Migrate(db))
	repo := authstore.NewRepo(db)
	return captcha.NewUsecase(repo, nil), repo
}

func challengeOffset(t *testing.T, repo *authstore.Repo, token string) int {
	t.Helper()
	row, err := repo.GetChallenge(context.Background(), token)
	require.NoError(t, err)
	return row.GapX - row.PieceX0
}

func TestModeOffRequiresNothing(t *testing.T) {
	u, _ := newUsecase(t)
	ctx := context.Background()
	cfg := loginpolicy.Default()
	res, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
	require.NoError(t, err)
	require.False(t, res.Enabled)
	require.Empty(t, res.Token)
	_, _, err = u.Verify(ctx, cfg, "1.2.3.4", "00000000000000000000000000000000", 1)
	require.ErrorIs(t, err, captcha.ErrCaptchaRequired)
	require.NoError(t, u.Guard(ctx, cfg, "1.2.3.4", "a@b.c", ""))
}

func TestChallengeVerifyAndGuardAlways(t *testing.T) {
	u, repo := newUsecase(t)
	ctx := context.Background()
	cfg := loginpolicy.Default()
	cfg.CaptchaMode = loginpolicy.CaptchaModeAlways

	res, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
	require.NoError(t, err)
	require.True(t, res.Enabled)
	require.NotEmpty(t, res.Token)
	require.Contains(t, res.Background, "data:image/png;base64,")
	require.Contains(t, res.Piece, "data:image/png;base64,")
	require.Greater(t, res.PieceX, 0)
	need := challengeOffset(t, repo, res.Token)

	// Wrong offset consumes the challenge and does not issue a ticket.
	_, _, err = u.Verify(ctx, cfg, "1.2.3.4", res.Token, need+cfg.CaptchaTolerance+1)
	require.ErrorIs(t, err, captcha.ErrCaptchaFailed)
	_, _, err = u.Verify(ctx, cfg, "1.2.3.4", res.Token, need)
	require.ErrorIs(t, err, captcha.ErrCaptchaRequired, "challenge must be single use")

	// Wrong source IP is refused and consumes the challenge.
	res2, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
	require.NoError(t, err)
	need2 := challengeOffset(t, repo, res2.Token)
	_, _, err = u.Verify(ctx, cfg, "5.6.7.8", res2.Token, need2)
	require.ErrorIs(t, err, captcha.ErrCaptchaFailed)

	// Correct answer issues a one-time ticket accepted by Guard.
	res3, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
	require.NoError(t, err)
	need3 := challengeOffset(t, repo, res3.Token)
	ticket, ttl, err := u.Verify(ctx, cfg, "1.2.3.4", res3.Token, need3+cfg.CaptchaTolerance)
	require.NoError(t, err)
	require.NotEmpty(t, ticket)
	require.Equal(t, cfg.CaptchaTTL, ttl)

	require.ErrorIs(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ""), captcha.ErrCaptchaRequired)
	require.NoError(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ticket))
	require.ErrorIs(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ticket), captcha.ErrCaptchaRequired)
}

func TestAfterFailThreshold(t *testing.T) {
	u, _ := newUsecase(t)
	ctx := context.Background()
	cfg := loginpolicy.Default()
	cfg.CaptchaMode = loginpolicy.CaptchaModeAfterFail
	cfg.CaptchaFailThreshold = 3
	cfg.LockoutThreshold = 100
	cfg.IPFailThreshold = 100
	cfg.UserFailThreshold = 100

	require.NoError(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ""), "below threshold no captcha")
	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "1.2.3.4", "u@example.test"))
	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "1.2.3.4", "u@example.test"))
	require.NoError(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ""))
	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "1.2.3.4", "u@example.test"))
	err := u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", "")
	require.ErrorIs(t, err, captcha.ErrCaptchaRequired)

	// Success clears only the pair dimension.
	require.NoError(t, u.ClearPairOnSuccess(ctx, "1.2.3.4", "u@example.test"))
	require.NoError(t, u.Guard(ctx, cfg, "1.2.3.4", "u@example.test", ""))
}

func TestLockoutAndUnlock(t *testing.T) {
	u, _ := newUsecase(t)
	ctx := context.Background()
	cfg := loginpolicy.Default()
	cfg.LockoutThreshold = 2
	cfg.LockoutTTL = 60
	cfg.UserFailThreshold = 100
	cfg.IPFailThreshold = 100

	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "1.2.3.4", "u@example.test"))
	require.NoError(t, u.CheckLockout(ctx, "1.2.3.4", "u@example.test"))
	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "1.2.3.4", "u@example.test"))
	require.ErrorIs(t, u.CheckLockout(ctx, "1.2.3.4", "u@example.test"), captcha.ErrLockedOut)
	// A different source with the same email is not pair-locked.
	require.NoError(t, u.CheckLockout(ctx, "9.9.9.9", "u@example.test"))

	// Unlock by email clears the pair lockout too.
	n, err := u.Unlock(ctx, "u@example.test", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.NoError(t, u.CheckLockout(ctx, "1.2.3.4", "u@example.test"))

	// IP-only lockout dimension.
	cfg.IPFailThreshold = 1
	require.NoError(t, u.RecordCredentialFailure(ctx, cfg, "7.7.7.7", "x@example.test"))
	require.ErrorIs(t, u.CheckLockout(ctx, "7.7.7.7", "x@example.test"), captcha.ErrIPLockedOut)
	n, err = u.Unlock(ctx, "", "7.7.7.7")
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, int64(1))
	require.NoError(t, u.CheckLockout(ctx, "7.7.7.7", "x@example.test"))
}

func TestChallengeRateLimit(t *testing.T) {
	u, _ := newUsecase(t)
	ctx := context.Background()
	cfg := loginpolicy.Default()
	cfg.CaptchaMode = loginpolicy.CaptchaModeAlways
	cfg.ChallengeRateLimit = 2
	for i := 0; i < 2; i++ {
		_, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
		require.NoError(t, err, "call %d", i)
	}
	_, err := u.CreateChallenge(ctx, cfg, "1.2.3.4")
	require.ErrorIs(t, err, captcha.ErrChallengeRateLimited)
}

func TestClientIPAndKeys(t *testing.T) {
	require.Equal(t, "unknown", captcha.NormalizeIP("evil\nkey"))
	require.Equal(t, "1.2.3.4", captcha.NormalizeIP("1.2.3.4"))
	require.Equal(t, captcha.UserKey("A@B.C"), captcha.UserKey("a@b.c"))
	_, err := captcha.Unlock(context.Background(), nil, "", "not-an-ip")
	require.True(t, errors.Is(err, errs.ErrInvalid))
	_, err = captcha.Unlock(context.Background(), nil, "", "")
	require.True(t, errors.Is(err, errs.ErrInvalid))
}
