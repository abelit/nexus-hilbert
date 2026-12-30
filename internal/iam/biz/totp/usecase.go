package totp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
	"github.com/abelit/nexus-hilbert/internal/pkg/passwd"
)

// Sentinel errors mapped to HTTP codes by the iam server.
var (
	ErrInvalid          = errors.New("totp invalid")
	ErrRecoveryInvalid  = errors.New("recovery code invalid")
	ErrPendingExpired   = errors.New("totp pending expired")
	ErrEnrollExpired    = errors.New("totp enroll expired")
	ErrAlreadyEnabled   = errors.New("totp already enabled")
	ErrNotEnabled       = errors.New("totp not enabled")
	ErrEnforced         = errors.New("totp enforced")
	ErrSecretUnreadable = errors.New("totp secret unreadable")
	ErrInvalidPassword  = errors.New("password invalid")
)

const (
	// enrollSessionTTL is how long a half-bound enrolment secret survives.
	enrollSessionTTL = 600 * time.Second
	purposeVerify    = "verify"
	purposeEnroll    = "enroll"
	flowLogin        = "login"
	flowSelf         = "self"
)

// Repo is the persistence surface the TOTP usecase depends on.
type Repo interface {
	GetUserTOTP(ctx context.Context, userID uint64) (*model.UserTOTP, error)
	UpsertUserTOTP(ctx context.Context, row *model.UserTOTP) error
	UpdateLastUsedStep(ctx context.Context, userID uint64, step int64) (bool, error)
	ReplaceRecoveryCodes(ctx context.Context, userID uint64, hashes []string) error
	ListUnusedRecoveryCodes(ctx context.Context, userID uint64) ([]model.TOTPRecoveryCode, error)
	ConsumeRecoveryCode(ctx context.Context, id uint64, now time.Time) (bool, error)
	CountUnusedRecoveryCodes(ctx context.Context, userID uint64) (int64, error)
	DeleteUserTOTP(ctx context.Context, userID uint64) error
	CreateSession(ctx context.Context, s *model.TOTPSession) error
	GetSession(ctx context.Context, ticket string) (*model.TOTPSession, error)
	IncrementSessionTries(ctx context.Context, ticket string) (int, error)
	UpdateSessionCandidate(ctx context.Context, ticket, enc string) error
	DeleteSession(ctx context.Context, ticket string) error
	DeleteUserSessions(ctx context.Context, userID uint64, purpose string) error
}

// UserRepo looks up users by id.
type UserRepo interface {
	GetByID(ctx context.Context, id uint64) (*model.User, error)
}

// Guard is the subset of the captcha guard the TOTP flows reuse.
type Guard interface {
	CheckLockout(ctx context.Context, ip, email string) error
	RecordCredentialFailure(ctx context.Context, cfg loginpolicy.Config, ip, email string) error
	ClearPairOnSuccess(ctx context.Context, ip, email string) error
}

// Usecase implements TOTP enrollment and verification.
type Usecase struct {
	repo  Repo
	users UserRepo
	guard Guard
	key   []byte
	log   *slog.Logger
	now   func() time.Time
}

// NewUsecase builds the TOTP usecase. log may be nil.
func NewUsecase(repo Repo, users UserRepo, guard Guard, key []byte, log *slog.Logger) *Usecase {
	return &Usecase{repo: repo, users: users, guard: guard, key: key, log: log, now: time.Now}
}

// EnrollBegin is the payload for beginning authenticator enrolment.
type EnrollBegin struct {
	Ticket     string `json:"ticket,omitempty"`
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauth_url"`
	Issuer     string `json:"issuer"`
	Account    string `json:"account"`
	Digits     int    `json:"digits"`
	Period     int    `json:"period"`
	Algorithm  string `json:"algorithm"`
	TTL        int    `json:"ttl"`
}

// Status describes one user's two-factor state.
type Status struct {
	Enabled                bool  `json:"enabled"`
	Enforced               bool  `json:"enforced"`
	RemainingRecoveryCodes int64 `json:"remaining_recovery_codes"`
}

// Completed is returned when the second factor (or forced enrolment) finished.
type Completed struct {
	User          *model.User
	TenantID      string
	RecoveryCodes []string
}

var ticketRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func randomTicket() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// RequiredFor reports whether this login must prove a second factor and, if
// so, whether the user must enrol first. A user who already enrolled is always
// challenged in any mode.
func (u *Usecase) RequiredFor(ctx context.Context, cfg loginpolicy.Config, user *model.User) (required, enrollRequired bool, err error) {
	_, err = u.repo.GetUserTOTP(ctx, user.ID)
	if err == nil {
		return true, false, nil
	}
	if !errors.Is(err, errs.ErrNotFound) {
		return false, false, err
	}
	if cfg.TotpEnforcedFor(user.Role) {
		return true, true, nil
	}
	return false, false, nil
}

func (u *Usecase) hasTOTP(ctx context.Context, userID uint64) (bool, error) {
	_, err := u.repo.GetUserTOTP(ctx, userID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, errs.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// BeginVerify creates a pending ticket carrying "password accepted" to the
// second-factor step.
func (u *Usecase) BeginVerify(ctx context.Context, cfg loginpolicy.Config, user *model.User, ip, tenantID string) (string, int, error) {
	ticket, err := randomTicket()
	if err != nil {
		return "", 0, err
	}
	ttl := cfg.TotpPendingTTL
	now := u.now()
	s := &model.TOTPSession{
		Ticket:    ticket,
		UserID:    user.ID,
		IP:        captcha.NormalizeIP(ip),
		TenantID:  tenantID,
		Purpose:   purposeVerify,
		Flow:      flowLogin,
		ExpiresAt: now.Add(time.Duration(ttl) * time.Second),
	}
	if err := u.repo.CreateSession(ctx, s); err != nil {
		return "", 0, err
	}
	return ticket, ttl, nil
}

// BeginLoginEnroll creates a pending ticket for forced enrolment during login.
func (u *Usecase) BeginLoginEnroll(ctx context.Context, user *model.User, ip, tenantID string) (string, int, error) {
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return "", 0, err
	}
	if enabled {
		return "", 0, ErrAlreadyEnabled
	}
	ticket, err := randomTicket()
	if err != nil {
		return "", 0, err
	}
	ttl := int(enrollSessionTTL.Seconds())
	now := u.now()
	s := &model.TOTPSession{
		Ticket:    ticket,
		UserID:    user.ID,
		IP:        captcha.NormalizeIP(ip),
		TenantID:  tenantID,
		Purpose:   purposeEnroll,
		Flow:      flowLogin,
		ExpiresAt: now.Add(enrollSessionTTL),
	}
	if err := u.repo.CreateSession(ctx, s); err != nil {
		return "", 0, err
	}
	return ticket, ttl, nil
}

func (u *Usecase) loadValidSession(ctx context.Context, ticket, purpose, flow, ip string, now time.Time, expiredErr error) (*model.TOTPSession, error) {
	if !ticketRe.MatchString(ticket) {
		return nil, expiredErr
	}
	s, err := u.repo.GetSession(ctx, ticket)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil, expiredErr
		}
		return nil, err
	}
	if s.Purpose != purpose || s.Flow != flow || !now.Before(s.ExpiresAt) || s.IP != captcha.NormalizeIP(ip) {
		if !now.Before(s.ExpiresAt) {
			_ = u.repo.DeleteSession(ctx, ticket)
		}
		return nil, expiredErr
	}
	return s, nil
}

func (u *Usecase) countTry(ctx context.Context, cfg loginpolicy.Config, s *model.TOTPSession, expiredErr error) (int, error) {
	if s.Tries >= cfg.TotpMaxTries {
		_ = u.repo.DeleteSession(ctx, s.Ticket)
		return 0, expiredErr
	}
	tries, err := u.repo.IncrementSessionTries(ctx, s.Ticket)
	if err != nil {
		return 0, err
	}
	if tries > cfg.TotpMaxTries {
		_ = u.repo.DeleteSession(ctx, s.Ticket)
		return 0, expiredErr
	}
	return tries, nil
}

func (u *Usecase) userForSession(ctx context.Context, s *model.TOTPSession, expiredErr error) (*model.User, error) {
	user, err := u.users.GetByID(ctx, s.UserID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return nil, expiredErr
		}
		return nil, err
	}
	if user.Status != model.StatusActive {
		return nil, expiredErr
	}
	return user, nil
}

// VerifyLogin verifies a TOTP code or recovery code against a pending ticket.
func (u *Usecase) VerifyLogin(ctx context.Context, cfg loginpolicy.Config, ticket, ip, code, method string) (*Completed, error) {
	now := u.now()
	s, err := u.loadValidSession(ctx, ticket, purposeVerify, flowLogin, ip, now, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	user, err := u.userForSession(ctx, s, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	if err := u.guard.CheckLockout(ctx, ip, user.Email); err != nil {
		return nil, err
	}
	if _, err := u.countTry(ctx, cfg, s, ErrPendingExpired); err != nil {
		return nil, err
	}

	if method == "recovery" {
		if err := u.verifyRecovery(ctx, user, code, now); err != nil {
			_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
			return nil, err
		}
	} else {
		if err := u.verifyTOTPForUser(ctx, cfg, user, code, now); err != nil {
			_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
			return nil, err
		}
	}

	_ = u.repo.DeleteUserSessions(ctx, user.ID, purposeVerify)
	_ = u.guard.ClearPairOnSuccess(ctx, ip, user.Email)
	return &Completed{User: user, TenantID: s.TenantID}, nil
}

func (u *Usecase) verifyTOTPForUser(ctx context.Context, cfg loginpolicy.Config, user *model.User, code string, now time.Time) error {
	row, err := u.repo.GetUserTOTP(ctx, user.ID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return ErrNotEnabled
		}
		return err
	}
	secret, err := DecryptSecret(u.key, row.SecretEnc)
	if err != nil || secret == "" {
		if u.log != nil {
			u.log.Error("decrypt totp secret failed", slog.Uint64("user_id", user.ID), slog.Any("err", err))
		}
		return ErrSecretUnreadable
	}
	step, ok := Verify(secret, code, now, cfg.TotpWindow)
	if !ok {
		return ErrInvalid
	}
	updated, err := u.repo.UpdateLastUsedStep(ctx, user.ID, step)
	if err != nil {
		return err
	}
	if !updated {
		return ErrInvalid // replay of an already-accepted time step
	}
	return nil
}

func (u *Usecase) verifyRecovery(ctx context.Context, user *model.User, code string, now time.Time) error {
	rows, err := u.repo.ListUnusedRecoveryCodes(ctx, user.ID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if !VerifyRecoveryCode(code, row.CodeHash) {
			continue
		}
		consumed, err := u.repo.ConsumeRecoveryCode(ctx, row.ID, now)
		if err != nil {
			return err
		}
		if !consumed {
			return ErrRecoveryInvalid
		}
		return nil
	}
	return ErrRecoveryInvalid
}

// EnrollLogin loads (or creates) the candidate secret for a forced-enrolment
// login session. The session flow is unchanged.
func (u *Usecase) EnrollLogin(ctx context.Context, cfg loginpolicy.Config, ticket, ip string) (*EnrollBegin, error) {
	now := u.now()
	s, err := u.loadValidSession(ctx, ticket, purposeEnroll, flowLogin, ip, now, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	user, err := u.userForSession(ctx, s, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if enabled {
		return nil, ErrAlreadyEnabled
	}
	return u.ensureCandidate(ctx, cfg, s, user, now)
}

// ActivateLoginEnroll confirms the forced enrolment during login.
func (u *Usecase) ActivateLoginEnroll(ctx context.Context, cfg loginpolicy.Config, ticket, ip, code string) (*Completed, error) {
	now := u.now()
	s, err := u.loadValidSession(ctx, ticket, purposeEnroll, flowLogin, ip, now, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	user, err := u.userForSession(ctx, s, ErrPendingExpired)
	if err != nil {
		return nil, err
	}
	if err := u.guard.CheckLockout(ctx, ip, user.Email); err != nil {
		return nil, err
	}
	if _, err := u.countTry(ctx, cfg, s, ErrPendingExpired); err != nil {
		return nil, err
	}
	codes, err := u.activateCandidate(ctx, cfg, s, user, code, now)
	if err != nil {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return nil, err
	}
	_ = u.guard.ClearPairOnSuccess(ctx, ip, user.Email)
	return &Completed{User: user, TenantID: s.TenantID, RecoveryCodes: codes}, nil
}

// Status returns the user's TOTP state.
func (u *Usecase) Status(ctx context.Context, cfg loginpolicy.Config, user *model.User) (*Status, error) {
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	remaining, err := u.repo.CountUnusedRecoveryCodes(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return &Status{
		Enabled:                enabled,
		Enforced:               cfg.TotpEnforcedFor(user.Role),
		RemainingRecoveryCodes: remaining,
	}, nil
}

// BeginSelfSetup starts enrolment from the signed-in user's security page.
func (u *Usecase) BeginSelfSetup(ctx context.Context, cfg loginpolicy.Config, user *model.User, ip string) (*EnrollBegin, error) {
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if enabled {
		return nil, ErrAlreadyEnabled
	}
	ticket, err := randomTicket()
	if err != nil {
		return nil, err
	}
	now := u.now()
	s := &model.TOTPSession{
		Ticket:    ticket,
		UserID:    user.ID,
		IP:        captcha.NormalizeIP(ip),
		Purpose:   purposeEnroll,
		Flow:      flowSelf,
		ExpiresAt: now.Add(enrollSessionTTL),
	}
	if err := u.repo.CreateSession(ctx, s); err != nil {
		return nil, err
	}
	begin, err := u.ensureCandidate(ctx, cfg, s, user, now)
	if err != nil {
		_ = u.repo.DeleteSession(ctx, ticket)
		return nil, err
	}
	begin.Ticket = ticket
	return begin, nil
}

// ConfirmSelfSetup verifies the first code and completes enrolment.
func (u *Usecase) ConfirmSelfSetup(ctx context.Context, cfg loginpolicy.Config, user *model.User, ip, ticket, code string) ([]string, error) {
	now := u.now()
	s, err := u.loadValidSession(ctx, ticket, purposeEnroll, flowSelf, ip, now, ErrEnrollExpired)
	if err != nil {
		return nil, err
	}
	if s.UserID != user.ID {
		return nil, ErrEnrollExpired
	}
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if enabled {
		return nil, ErrAlreadyEnabled
	}
	if err := u.guard.CheckLockout(ctx, ip, user.Email); err != nil {
		return nil, err
	}
	if _, err := u.countTry(ctx, cfg, s, ErrEnrollExpired); err != nil {
		return nil, err
	}
	codes, err := u.activateCandidate(ctx, cfg, s, user, code, now)
	if err != nil {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return nil, err
	}
	_ = u.guard.ClearPairOnSuccess(ctx, ip, user.Email)
	return codes, nil
}

// Disable turns the second factor off after re-proving password + code. It is
// refused while the account is enforced by policy.
func (u *Usecase) Disable(ctx context.Context, cfg loginpolicy.Config, user *model.User, ip, password, code string) error {
	now := u.now()
	if cfg.TotpEnforcedFor(user.Role) {
		return ErrEnforced
	}
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return err
	}
	if !enabled {
		return ErrNotEnabled
	}
	if err := u.guard.CheckLockout(ctx, ip, user.Email); err != nil {
		return err
	}
	if !passwd.Verify(password, user.PassHash) {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return ErrInvalidPassword
	}
	if err := u.verifyCodeOrRecovery(ctx, cfg, user, code, now); err != nil {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return err
	}
	if err := u.repo.DeleteUserTOTP(ctx, user.ID); err != nil {
		return err
	}
	if u.log != nil {
		u.log.Warn("totp disabled by user", slog.Uint64("user_id", user.ID))
	}
	return nil
}

// RegenerateRecoveryCodes replaces every unused recovery code. It requires the
// password and a live TOTP code (a recovery code cannot mint more codes).
func (u *Usecase) RegenerateRecoveryCodes(ctx context.Context, cfg loginpolicy.Config, user *model.User, ip, password, code string) ([]string, error) {
	now := u.now()
	enabled, err := u.hasTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, ErrNotEnabled
	}
	if err := u.guard.CheckLockout(ctx, ip, user.Email); err != nil {
		return nil, err
	}
	if !passwd.Verify(password, user.PassHash) {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return nil, ErrInvalidPassword
	}
	if err := u.verifyTOTPForUser(ctx, cfg, user, code, now); err != nil {
		_ = u.guard.RecordCredentialFailure(ctx, cfg, ip, user.Email)
		return nil, err
	}
	codes, err := GenerateRecoveryCodes(cfg.TotpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	hashes, err := hashCodes(codes)
	if err != nil {
		return nil, err
	}
	if err := u.repo.ReplaceRecoveryCodes(ctx, user.ID, hashes); err != nil {
		return nil, err
	}
	if u.log != nil {
		u.log.Warn("totp recovery codes regenerated", slog.Uint64("user_id", user.ID))
	}
	return codes, nil
}

// ResetByAdmin clears a user's second factor.
func (u *Usecase) ResetByAdmin(ctx context.Context, userID uint64) error {
	if err := u.repo.DeleteUserTOTP(ctx, userID); err != nil {
		return err
	}
	if u.log != nil {
		u.log.Warn("totp reset by operator", slog.Uint64("user_id", userID))
	}
	return nil
}

func (u *Usecase) verifyCodeOrRecovery(ctx context.Context, cfg loginpolicy.Config, user *model.User, code string, now time.Time) error {
	if err := u.verifyTOTPForUser(ctx, cfg, user, code, now); err == nil {
		return nil
	} else if errors.Is(err, ErrSecretUnreadable) {
		return err
	}
	return u.verifyRecovery(ctx, user, code, now)
}

func (u *Usecase) ensureCandidate(ctx context.Context, cfg loginpolicy.Config, s *model.TOTPSession, user *model.User, now time.Time) (*EnrollBegin, error) {
	secret := ""
	if s.CandidateSecretEnc != "" {
		dec, err := DecryptSecret(u.key, s.CandidateSecretEnc)
		if err == nil {
			secret = dec
		}
	}
	if secret == "" {
		gen, err := GenerateSecret()
		if err != nil {
			return nil, err
		}
		enc, err := EncryptSecret(u.key, gen)
		if err != nil {
			return nil, err
		}
		if err := u.repo.UpdateSessionCandidate(ctx, s.Ticket, enc); err != nil {
			return nil, err
		}
		s.CandidateSecretEnc = enc
		secret = gen
	}
	issuer := cfg.TotpIssuer
	if issuer == "" {
		issuer = loginpolicy.DefaultIssuer
	}
	ttl := int(time.Until(s.ExpiresAt).Seconds())
	if ttl < 0 {
		ttl = 0
	}
	return &EnrollBegin{
		Secret:     secret,
		OtpauthURL: MakeOTPAuthURI(issuer, user.Email, secret),
		Issuer:     issuer,
		Account:    user.Email,
		Digits:     Digits,
		Period:     Period,
		Algorithm:  Algorithm,
		TTL:        ttl,
	}, nil
}

func (u *Usecase) activateCandidate(ctx context.Context, cfg loginpolicy.Config, s *model.TOTPSession, user *model.User, code string, now time.Time) ([]string, error) {
	if s.CandidateSecretEnc == "" {
		return nil, ErrPendingExpired
	}
	secret, err := DecryptSecret(u.key, s.CandidateSecretEnc)
	if err != nil || secret == "" {
		return nil, ErrSecretUnreadable
	}
	step, ok := Verify(secret, code, now, cfg.TotpWindow)
	if !ok {
		return nil, ErrInvalid
	}
	codes, err := GenerateRecoveryCodes(cfg.TotpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	hashes, err := hashCodes(codes)
	if err != nil {
		return nil, err
	}
	row := &model.UserTOTP{
		UserID:       user.ID,
		SecretEnc:    s.CandidateSecretEnc,
		EnabledAt:    now,
		LastUsedStep: step,
	}
	if err := u.repo.UpsertUserTOTP(ctx, row); err != nil {
		return nil, err
	}
	if err := u.repo.ReplaceRecoveryCodes(ctx, user.ID, hashes); err != nil {
		return nil, err
	}
	_ = u.repo.DeleteUserSessions(ctx, user.ID, purposeEnroll)
	return codes, nil
}

func hashCodes(codes []string) ([]string, error) {
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		h, err := HashRecoveryCode(c)
		if err != nil {
			return nil, fmt.Errorf("hash recovery code: %w", err)
		}
		out = append(out, h)
	}
	return out, nil
}
