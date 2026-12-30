package totp

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/data/authstore"
	users "github.com/abelit/nexus-hilbert/internal/iam/data/user/sqlite"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
	"github.com/abelit/nexus-hilbert/internal/pkg/passwd"
)

type fixture struct {
	db   *gorm.DB
	u    *Usecase
	capt *captcha.Usecase
	user *model.User
	cfg  loginpolicy.Config
	now  time.Time
	ctx  context.Context
}

func newFixture(t *testing.T, role string) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "totp.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, authstore.Migrate(db))

	hash, err := passwd.Hash("password123")
	require.NoError(t, err)
	user := &model.User{Email: "u@example.test", PassHash: hash, Role: role, Status: model.StatusActive}
	require.NoError(t, db.Create(user).Error)

	repo := authstore.NewRepo(db)
	capUC := captcha.NewUsecase(repo, nil)
	key := DeriveKey("jwt-secret")
	uc := NewUsecase(repo, users.NewRepo(db), capUC, key, nil)
	f := &fixture{
		db: db, u: uc, capt: capUC, user: user, cfg: loginpolicy.Default(),
		now: time.Unix(1700000000, 0), ctx: ctx,
	}
	uc.now = func() time.Time { return f.now }
	return f
}

func (f *fixture) enroll(t *testing.T) (secret, ticket string, recovery []string) {
	t.Helper()
	ticket, _, err := f.u.BeginLoginEnroll(f.ctx, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	begin, err := f.u.EnrollLogin(f.ctx, f.cfg, ticket, "1.2.3.4")
	require.NoError(t, err)
	code, err := CodeAt(begin.Secret, f.now)
	require.NoError(t, err)
	done, err := f.u.ActivateLoginEnroll(f.ctx, f.cfg, ticket, "1.2.3.4", code)
	require.NoError(t, err)
	return begin.Secret, ticket, done.RecoveryCodes
}

func TestRequiredForAndEnrollmentFlow(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	req, enrollReq, err := f.u.RequiredFor(f.ctx, f.cfg, f.user)
	require.NoError(t, err)
	require.False(t, req)
	require.False(t, enrollReq)

	// Forced by role policy when not enrolled.
	f.cfg.TotpMode = loginpolicy.TotpModeRole
	f.cfg.TotpEnforcedRoles = []string{model.RoleUser}
	req, enrollReq, err = f.u.RequiredFor(f.ctx, f.cfg, f.user)
	require.NoError(t, err)
	require.True(t, req)
	require.True(t, enrollReq)

	secret, _, recovery := f.enroll(t)
	require.NotEmpty(t, secret)
	require.Len(t, recovery, f.cfg.TotpRecoveryCodeCount)

	// Enrolled users are required in any mode, but no longer need enrolment.
	off := loginpolicy.Default()
	req, enrollReq, err = f.u.RequiredFor(f.ctx, off, f.user)
	require.NoError(t, err)
	require.True(t, req)
	require.False(t, enrollReq)
}

func TestVerifyLoginTOTPAndReplay(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	secret, _, _ := f.enroll(t)
	f.now = f.now.Add(30 * time.Second)

	code, err := CodeAt(secret, f.now)
	require.NoError(t, err)
	ticket, ttl, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	require.NotEmpty(t, ticket)
	require.Equal(t, f.cfg.TotpPendingTTL, ttl)

	done, err := f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", code, "totp")
	require.NoError(t, err)
	require.Equal(t, f.user.ID, done.User.ID)
	require.Equal(t, "default", done.TenantID)

	// Same time step cannot be replayed in a fresh session.
	ticket2, _, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket2, "1.2.3.4", code, "totp")
	require.ErrorIs(t, err, ErrInvalid)

	// Wrong code keeps the ticket usable until the attempt cap.
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket2, "1.2.3.4", "000000", "totp")
	require.ErrorIs(t, err, ErrInvalid)
	f.now = f.now.Add(30 * time.Second)
	code2, _ := CodeAt(secret, f.now)
	done, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket2, "1.2.3.4", code2, "totp")
	require.NoError(t, err)
	require.Equal(t, f.user.ID, done.User.ID)
}

func TestVerifyLoginTicketProtections(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	secret, _, _ := f.enroll(t)
	code, _ := CodeAt(secret, f.now)

	// Wrong IP is rejected.
	ticket, _, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "5.6.7.8", code, "totp")
	require.ErrorIs(t, err, ErrPendingExpired)

	// Expired ticket is rejected.
	ticket, _, err = f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	f.now = f.now.Add(time.Duration(f.cfg.TotpPendingTTL+1) * time.Second)
	code, _ = CodeAt(secret, f.now)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", code, "totp")
	require.ErrorIs(t, err, ErrPendingExpired)

	// Attempt cap kills the ticket.
	f.cfg.TotpMaxTries = 2
	ticket, _, err = f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", "000000", "totp")
	require.ErrorIs(t, err, ErrInvalid)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", "000000", "totp")
	require.ErrorIs(t, err, ErrInvalid)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", code, "totp")
	require.ErrorIs(t, err, ErrPendingExpired)
}

func TestRecoveryCodeSingleUse(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	_, _, recovery := f.enroll(t)
	f.now = f.now.Add(30 * time.Second)

	ticket, _, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	done, err := f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", recovery[0], "recovery")
	require.NoError(t, err)
	require.Equal(t, f.user.ID, done.User.ID)

	ticket, _, err = f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", recovery[0], "recovery")
	require.ErrorIs(t, err, ErrRecoveryInvalid)

	st, err := f.u.Status(f.ctx, f.cfg, f.user)
	require.NoError(t, err)
	require.True(t, st.Enabled)
	require.Equal(t, int64(len(recovery)-1), st.RemainingRecoveryCodes)
}

func TestSelfServiceSetupRegenerateDisable(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	begin, err := f.u.BeginSelfSetup(f.ctx, f.cfg, f.user, "1.2.3.4")
	require.NoError(t, err)
	require.NotEmpty(t, begin.Ticket)
	require.NotEmpty(t, begin.OtpauthURL)

	// Ticket from another flow/user cannot be confirmed.
	_, err = f.u.ConfirmSelfSetup(f.ctx, f.cfg, f.user, "1.2.3.4", begin.Ticket, "000000")
	require.ErrorIs(t, err, ErrInvalid)

	f.now = f.now.Add(30 * time.Second)
	code, _ := CodeAt(begin.Secret, f.now)
	codes, err := f.u.ConfirmSelfSetup(f.ctx, f.cfg, f.user, "1.2.3.4", begin.Ticket, code)
	require.NoError(t, err)
	require.Len(t, codes, f.cfg.TotpRecoveryCodeCount)

	// Second setup is refused.
	_, err = f.u.BeginSelfSetup(f.ctx, f.cfg, f.user, "1.2.3.4")
	require.ErrorIs(t, err, ErrAlreadyEnabled)

	// Regenerate requires password + live code.
	f.now = f.now.Add(30 * time.Second)
	code2, _ := CodeAt(begin.Secret, f.now)
	_, err = f.u.RegenerateRecoveryCodes(f.ctx, f.cfg, f.user, "1.2.3.4", "wrong-password", code2)
	require.ErrorIs(t, err, ErrInvalidPassword)
	newCodes, err := f.u.RegenerateRecoveryCodes(f.ctx, f.cfg, f.user, "1.2.3.4", "password123", code2)
	require.NoError(t, err)
	require.Len(t, newCodes, f.cfg.TotpRecoveryCodeCount)

	// Enforced accounts cannot disable.
	f.cfg.TotpMode = loginpolicy.TotpModeAll
	f.now = f.now.Add(30 * time.Second)
	code3, _ := CodeAt(begin.Secret, f.now)
	err = f.u.Disable(f.ctx, f.cfg, f.user, "1.2.3.4", "password123", code3)
	require.ErrorIs(t, err, ErrEnforced)

	// Voluntary enrolment can disable with password + recovery code.
	f.cfg.TotpMode = loginpolicy.TotpModeOff
	err = f.u.Disable(f.ctx, f.cfg, f.user, "1.2.3.4", "password123", newCodes[0])
	require.NoError(t, err)
	st, err := f.u.Status(f.ctx, f.cfg, f.user)
	require.NoError(t, err)
	require.False(t, st.Enabled)

	// Admin reset clears an existing binding.
	secret, _, _ := f.enroll(t)
	_ = secret
	require.NoError(t, f.u.ResetByAdmin(f.ctx, f.user.ID))
	st, err = f.u.Status(f.ctx, f.cfg, f.user)
	require.NoError(t, err)
	require.False(t, st.Enabled)
}

func TestVerifyLoginRecordsLockout(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	f.enroll(t)
	f.cfg.LockoutThreshold = 2
	f.cfg.UserFailThreshold = 100
	f.cfg.IPFailThreshold = 100
	f.now = f.now.Add(30 * time.Second)

	for i := 0; i < 2; i++ {
		ticket, _, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
		require.NoError(t, err)
		_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", "000000", "totp")
		require.True(t, errors.Is(err, ErrInvalid))
	}
	ticket, _, err := f.u.BeginVerify(f.ctx, f.cfg, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	_, err = f.u.VerifyLogin(f.ctx, f.cfg, ticket, "1.2.3.4", "000000", "totp")
	require.ErrorIs(t, err, captcha.ErrLockedOut)
}

func TestForceEnrollRejectsWrongCode(t *testing.T) {
	f := newFixture(t, model.RoleUser)
	ticket, _, err := f.u.BeginLoginEnroll(f.ctx, f.user, "1.2.3.4", "default")
	require.NoError(t, err)
	begin, err := f.u.EnrollLogin(f.ctx, f.cfg, ticket, "1.2.3.4")
	require.NoError(t, err)
	_, err = f.u.ActivateLoginEnroll(f.ctx, f.cfg, ticket, "1.2.3.4", "000000")
	require.ErrorIs(t, err, ErrInvalid)
	f.now = f.now.Add(30 * time.Second)
	code, _ := CodeAt(begin.Secret, f.now)
	done, err := f.u.ActivateLoginEnroll(f.ctx, f.cfg, ticket, "1.2.3.4", code)
	require.NoError(t, err)
	require.Len(t, done.RecoveryCodes, f.cfg.TotpRecoveryCodeCount)
}
