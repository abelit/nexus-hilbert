package service

import (
	"context"
	"errors"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	totpbiz "github.com/abelit/nexus-hilbert/internal/iam/biz/totp"
	biz "github.com/abelit/nexus-hilbert/internal/iam/biz/user"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// LoginPolicy returns the current login security policy. Missing wiring falls
// back to built-in defaults so existing tests and older deployments keep
// working with captcha/TOTP off.
func (s *Service) LoginPolicy(ctx context.Context) loginpolicy.Config {
	if s.policy != nil {
		return s.policy(ctx)
	}
	return loginpolicy.Default()
}

// LoginInput is one interactive login attempt.
type LoginInput struct {
	Email         string
	Password      string
	TenantID      string
	IP            string
	CaptchaTicket string
}

// LoginOutcome is either a completed login (Pair) or a request for a second
// factor / forced enrolment (PendingTicket).
type LoginOutcome struct {
	Pair                   *biz.TokenPair
	TOTPRequired           bool
	TOTPEnrollmentRequired bool
	PendingTicket          string
	TTL                    int
}

// PublicLoginConfig is the unauthenticated subset of the policy the login
// page needs before signing in.
type PublicLoginConfig struct {
	LoginPage   string `json:"login_page"`
	CaptchaMode string `json:"captcha_mode"`
	TotpMode    string `json:"totp_mode"`
}

// PublicLoginConfig returns the policy fields safe to expose publicly.
func (s *Service) PublicLoginConfig(ctx context.Context) PublicLoginConfig {
	cfg := s.LoginPolicy(ctx)
	return PublicLoginConfig{
		LoginPage:   cfg.LoginPage,
		CaptchaMode: cfg.CaptchaMode,
		TotpMode:    cfg.TotpMode,
	}
}

// AttemptLogin runs the full interactive login: lockout check → captcha guard
// → credential check → TOTP requirement → token issuance (or a pending ticket
// when a second factor/enrolment is still owed).
func (s *Service) AttemptLogin(ctx context.Context, in LoginInput) (*LoginOutcome, error) {
	cfg := s.LoginPolicy(ctx)
	ip := in.IP
	if s.captcha != nil {
		if err := s.captcha.CheckLockout(ctx, ip, in.Email); err != nil {
			return nil, err
		}
		if err := s.captcha.Guard(ctx, cfg, ip, in.Email, in.CaptchaTicket); err != nil {
			return nil, err
		}
	}

	user, err := s.user.Authenticate(ctx, in.Email, in.Password)
	if err != nil {
		if s.captcha != nil && isCredentialFailure(err) {
			_ = s.captcha.RecordCredentialFailure(ctx, cfg, ip, in.Email)
		}
		return nil, err
	}

	tenantID := strings.TrimSpace(in.TenantID)
	if tenantID == "" {
		tenantID = tenantctx.DefaultTenantID
	}

	if s.totp != nil {
		required, enrollRequired, err := s.totp.RequiredFor(ctx, cfg, user)
		if err != nil {
			return nil, err
		}
		if required {
			if enrollRequired {
				ticket, ttl, err := s.totp.BeginLoginEnroll(ctx, user, ip, tenantID)
				if err != nil {
					return nil, err
				}
				return &LoginOutcome{TOTPEnrollmentRequired: true, PendingTicket: ticket, TTL: ttl}, nil
			}
			ticket, ttl, err := s.totp.BeginVerify(ctx, cfg, user, ip, tenantID)
			if err != nil {
				return nil, err
			}
			return &LoginOutcome{TOTPRequired: true, PendingTicket: ticket, TTL: ttl}, nil
		}
	}

	if s.captcha != nil {
		_ = s.captcha.ClearPairOnSuccess(ctx, ip, in.Email)
	}
	pair, err := s.user.IssuePairForUser(ctx, user.ID, tenantID, s.validateTenant)
	if err != nil {
		return nil, err
	}
	return &LoginOutcome{Pair: pair}, nil
}

func isCredentialFailure(err error) bool {
	return errors.Is(err, errs.ErrUnauthorized) || errors.Is(err, errs.ErrInvalid)
}

// ---- captcha endpoints ----

// CaptchaChallenge issues a new puzzle for the client's IP.
func (s *Service) CaptchaChallenge(ctx context.Context, ip string) (*captcha.ChallengeResponse, error) {
	if s.captcha == nil {
		return &captcha.ChallengeResponse{Enabled: false}, nil
	}
	return s.captcha.CreateChallenge(ctx, s.LoginPolicy(ctx), ip)
}

// CaptchaVerify checks a released drag and returns a one-time pass ticket.
func (s *Service) CaptchaVerify(ctx context.Context, ip, token string, x int) (string, int, error) {
	if s.captcha == nil {
		return "", 0, captcha.ErrCaptchaRequired
	}
	return s.captcha.Verify(ctx, s.LoginPolicy(ctx), ip, token, x)
}

// Unlock clears login lockouts/counters for an email and/or IP.
func (s *Service) Unlock(ctx context.Context, email, ip string) (int64, error) {
	if s.captcha == nil {
		return 0, errs.ErrNotWiredYet
	}
	return s.captcha.Unlock(ctx, email, ip)
}

// ---- TOTP endpoints ----

// VerifyTOTP completes a pending login with a TOTP or recovery code.
func (s *Service) VerifyTOTP(ctx context.Context, ticket, ip, code, method string) (*biz.TokenPair, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	done, err := s.totp.VerifyLogin(ctx, s.LoginPolicy(ctx), ticket, ip, code, method)
	if err != nil {
		return nil, err
	}
	return s.user.IssuePairForUser(ctx, done.User.ID, done.TenantID, s.validateTenant)
}

// BeginLoginEnroll returns the candidate secret for forced enrolment.
func (s *Service) BeginLoginEnroll(ctx context.Context, ticket, ip string) (*totpbiz.EnrollBegin, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.totp.EnrollLogin(ctx, s.LoginPolicy(ctx), ticket, ip)
}

// ActivateLoginEnroll confirms forced enrolment and completes login.
func (s *Service) ActivateLoginEnroll(ctx context.Context, ticket, ip, code string) (*biz.TokenPair, []string, error) {
	if s.totp == nil {
		return nil, nil, errs.ErrNotWiredYet
	}
	done, err := s.totp.ActivateLoginEnroll(ctx, s.LoginPolicy(ctx), ticket, ip, code)
	if err != nil {
		return nil, nil, err
	}
	pair, err := s.user.IssuePairForUser(ctx, done.User.ID, done.TenantID, s.validateTenant)
	if err != nil {
		return nil, nil, err
	}
	return pair, done.RecoveryCodes, nil
}

// TOTPStatus returns the signed-in user's second-factor state.
func (s *Service) TOTPStatus(ctx context.Context, user *model.User) (*totpbiz.Status, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.totp.Status(ctx, s.LoginPolicy(ctx), user)
}

// BeginTOTPSetup starts self-service enrolment for the signed-in user.
func (s *Service) BeginTOTPSetup(ctx context.Context, user *model.User, ip string) (*totpbiz.EnrollBegin, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.totp.BeginSelfSetup(ctx, s.LoginPolicy(ctx), user, ip)
}

// ConfirmTOTPSetup verifies the first code and returns recovery codes.
func (s *Service) ConfirmTOTPSetup(ctx context.Context, user *model.User, ip, ticket, code string) ([]string, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.totp.ConfirmSelfSetup(ctx, s.LoginPolicy(ctx), user, ip, ticket, code)
}

// DisableTOTP turns off self-enrolled two-factor auth.
func (s *Service) DisableTOTP(ctx context.Context, user *model.User, ip, password, code string) error {
	if s.totp == nil {
		return errs.ErrNotWiredYet
	}
	return s.totp.Disable(ctx, s.LoginPolicy(ctx), user, ip, password, code)
}

// RegenerateRecoveryCodes replaces the user's recovery codes.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, user *model.User, ip, password, code string) ([]string, error) {
	if s.totp == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.totp.RegenerateRecoveryCodes(ctx, s.LoginPolicy(ctx), user, ip, password, code)
}

// ResetUserTOTP clears a user's second factor (admin action).
func (s *Service) ResetUserTOTP(ctx context.Context, userID uint64) error {
	if s.totp == nil {
		return errs.ErrNotWiredYet
	}
	return s.totp.ResetByAdmin(ctx, userID)
}
