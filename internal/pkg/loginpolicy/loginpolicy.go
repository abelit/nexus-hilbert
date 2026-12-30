// Package loginpolicy holds the single source of truth for administrator
// editable login-page, captcha and TOTP policy stored in system_settings
// category "auth". Both the settings write path (manager) and the login
// enforcement path (iam) read the same keys, enums, defaults and bounds so
// the two bounded contexts cannot drift apart.
package loginpolicy

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Category is the system_settings category for login security policy.
const Category = "auth"

// Setting keys.
const (
	KeyLoginPage             = "login_page"
	KeyCaptchaMode           = "captcha_mode"
	KeyCaptchaFailThreshold  = "captcha_fail_threshold"
	KeyCaptchaTolerance      = "captcha_tolerance"
	KeyCaptchaTTL            = "captcha_ttl"
	KeyCaptchaPieceSize      = "captcha_piece_size"
	KeyLockoutThreshold      = "captcha_lockout_threshold"
	KeyLockoutTTL            = "captcha_lockout_ttl"
	KeyIPFailThreshold       = "captcha_ip_fail_threshold"
	KeyIPLockoutTTL          = "captcha_ip_lockout_ttl"
	KeyUserFailThreshold     = "captcha_user_fail_threshold"
	KeyUserLockoutTTL        = "captcha_user_lockout_ttl"
	KeyChallengeRateLimit    = "captcha_challenge_rate_limit"
	KeyTotpMode              = "totp_mode"
	KeyTotpEnforcedRoles     = "totp_enforced_roles"
	KeyTotpIssuer            = "totp_issuer"
	KeyTotpWindow            = "totp_window"
	KeyTotpPendingTTL        = "totp_pending_ttl"
	KeyTotpMaxTries          = "totp_max_tries"
	KeyTotpRecoveryCodeCount = "totp_recovery_code_count"
)

// Login page styles.
const (
	LoginPageAiBrain = "ai_brain"
	LoginPageClassic = "classic"
)

// Captcha modes.
const (
	CaptchaModeOff       = "off"
	CaptchaModeAfterFail = "after_fail"
	CaptchaModeAlways    = "always"
)

// TOTP enforcement modes.
const (
	TotpModeOff  = "off"
	TotpModeAll  = "all"
	TotpModeRole = "role"
)

// Default issuer shown by authenticator apps.
const DefaultIssuer = "Nexus Hilbert"

// Config is the resolved login security policy. Numeric fields are always
// within the bounds accepted by Validate.
type Config struct {
	LoginPage string

	CaptchaMode          string
	CaptchaFailThreshold int
	CaptchaTolerance     int
	CaptchaTTL           int
	CaptchaPieceSize     int

	LockoutThreshold   int
	LockoutTTL         int
	IPFailThreshold    int
	IPLockoutTTL       int
	UserFailThreshold  int
	UserLockoutTTL     int
	ChallengeRateLimit int

	TotpMode              string
	TotpEnforcedRoles     []string
	TotpIssuer            string
	TotpWindow            int
	TotpPendingTTL        int
	TotpMaxTries          int
	TotpRecoveryCodeCount int
}

// Default returns the built-in defaults. Captcha and TOTP are off by default
// so enabling this feature does not change existing sign-in behaviour; the
// login page defaults to the AI Brain style.
func Default() Config {
	return Config{
		LoginPage:             LoginPageAiBrain,
		CaptchaMode:           CaptchaModeOff,
		CaptchaFailThreshold:  3,
		CaptchaTolerance:      6,
		CaptchaTTL:            120,
		CaptchaPieceSize:      50,
		LockoutThreshold:      10,
		LockoutTTL:            900,
		IPFailThreshold:       50,
		IPLockoutTTL:          300,
		UserFailThreshold:     30,
		UserLockoutTTL:        300,
		ChallengeRateLimit:    60,
		TotpMode:              TotpModeOff,
		TotpIssuer:            DefaultIssuer,
		TotpWindow:            1,
		TotpPendingTTL:        120,
		TotpMaxTries:          5,
		TotpRecoveryCodeCount: 10,
	}
}

type intBound struct {
	key      string
	min, max int
	def      int
}

var intBounds = map[string]intBound{
	KeyCaptchaFailThreshold:  {KeyCaptchaFailThreshold, 1, 100, 3},
	KeyCaptchaTolerance:      {KeyCaptchaTolerance, 1, 30, 6},
	KeyCaptchaTTL:            {KeyCaptchaTTL, 30, 600, 120},
	KeyCaptchaPieceSize:      {KeyCaptchaPieceSize, 16, 144, 50},
	KeyLockoutThreshold:      {KeyLockoutThreshold, 1, 1000, 10},
	KeyLockoutTTL:            {KeyLockoutTTL, 60, 86400, 900},
	KeyIPFailThreshold:       {KeyIPFailThreshold, 1, 10000, 50},
	KeyIPLockoutTTL:          {KeyIPLockoutTTL, 30, 86400, 300},
	KeyUserFailThreshold:     {KeyUserFailThreshold, 1, 10000, 30},
	KeyUserLockoutTTL:        {KeyUserLockoutTTL, 30, 86400, 300},
	KeyChallengeRateLimit:    {KeyChallengeRateLimit, 1, 600, 60},
	KeyTotpWindow:            {KeyTotpWindow, 0, 2, 1},
	KeyTotpPendingTTL:        {KeyTotpPendingTTL, 60, 600, 120},
	KeyTotpMaxTries:          {KeyTotpMaxTries, 1, 20, 5},
	KeyTotpRecoveryCodeCount: {KeyTotpRecoveryCodeCount, 5, 20, 10},
}

func isKnownRole(role string) bool {
	switch role {
	case "admin", "user", "viewer":
		return true
	}
	return false
}

// Validate checks a single (key, value) pair written through the settings API.
func Validate(key, value string) error {
	switch key {
	case KeyLoginPage:
		if value != LoginPageAiBrain && value != LoginPageClassic {
			return fmt.Errorf("%w: %s must be %s or %s", errs.ErrInvalid, key, LoginPageAiBrain, LoginPageClassic)
		}
		return nil
	case KeyCaptchaMode:
		if value != CaptchaModeOff && value != CaptchaModeAfterFail && value != CaptchaModeAlways {
			return fmt.Errorf("%w: %s must be off, after_fail or always", errs.ErrInvalid, key)
		}
		return nil
	case KeyTotpMode:
		if value != TotpModeOff && value != TotpModeAll && value != TotpModeRole {
			return fmt.Errorf("%w: %s must be off, all or role", errs.ErrInvalid, key)
		}
		return nil
	case KeyTotpEnforcedRoles:
		_, err := parseRoles(value)
		return err
	case KeyTotpIssuer:
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || len([]rune(trimmed)) > 64 {
			return fmt.Errorf("%w: %s must be 1-64 characters", errs.ErrInvalid, key)
		}
		return nil
	}
	if b, ok := intBounds[key]; ok {
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("%w: %s must be an integer", errs.ErrInvalid, key)
		}
		if n < b.min || n > b.max {
			return fmt.Errorf("%w: %s must be between %d and %d", errs.ErrInvalid, key, b.min, b.max)
		}
		return nil
	}
	return fmt.Errorf("%w: unknown auth setting %q", errs.ErrInvalid, key)
}

// parseRoles parses a comma/whitespace separated role list. Empty means "no
// roles". Unknown role names are rejected so a typo cannot silently disable a
// forced-2FA policy.
func parseRoles(raw string) ([]string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		role := strings.ToLower(strings.TrimSpace(f))
		if role == "" {
			continue
		}
		if !isKnownRole(role) {
			return nil, fmt.Errorf("%w: unknown role %q", errs.ErrInvalid, role)
		}
		if _, ok := seen[role]; ok {
			continue
		}
		seen[role] = struct{}{}
		out = append(out, role)
	}
	return out, nil
}

// Resolve builds a Config from stored values. Missing, invalid or out-of-range
// values fall back to defaults so a corrupt settings row can never lock every
// user out of login.
func Resolve(get func(key string) (string, bool)) Config {
	c := Default()
	if v, ok := getValue(get, KeyLoginPage); ok && Validate(KeyLoginPage, v) == nil {
		c.LoginPage = v
	}
	if v, ok := getValue(get, KeyCaptchaMode); ok && Validate(KeyCaptchaMode, v) == nil {
		c.CaptchaMode = v
	}
	if v, ok := getValue(get, KeyTotpMode); ok && Validate(KeyTotpMode, v) == nil {
		c.TotpMode = v
	}
	c.TotpEnforcedRoles = resolveRoles(get)
	if v, ok := getValue(get, KeyTotpIssuer); ok {
		trimmed := strings.TrimSpace(v)
		if trimmed != "" && len([]rune(trimmed)) <= 64 {
			c.TotpIssuer = trimmed
		}
	}
	c.CaptchaFailThreshold = resolveInt(get, KeyCaptchaFailThreshold, c.CaptchaFailThreshold)
	c.CaptchaTolerance = resolveInt(get, KeyCaptchaTolerance, c.CaptchaTolerance)
	c.CaptchaTTL = resolveInt(get, KeyCaptchaTTL, c.CaptchaTTL)
	c.CaptchaPieceSize = resolveInt(get, KeyCaptchaPieceSize, c.CaptchaPieceSize)
	c.LockoutThreshold = resolveInt(get, KeyLockoutThreshold, c.LockoutThreshold)
	c.LockoutTTL = resolveInt(get, KeyLockoutTTL, c.LockoutTTL)
	c.IPFailThreshold = resolveInt(get, KeyIPFailThreshold, c.IPFailThreshold)
	c.IPLockoutTTL = resolveInt(get, KeyIPLockoutTTL, c.IPLockoutTTL)
	c.UserFailThreshold = resolveInt(get, KeyUserFailThreshold, c.UserFailThreshold)
	c.UserLockoutTTL = resolveInt(get, KeyUserLockoutTTL, c.UserLockoutTTL)
	c.ChallengeRateLimit = resolveInt(get, KeyChallengeRateLimit, c.ChallengeRateLimit)
	c.TotpWindow = resolveInt(get, KeyTotpWindow, c.TotpWindow)
	c.TotpPendingTTL = resolveInt(get, KeyTotpPendingTTL, c.TotpPendingTTL)
	c.TotpMaxTries = resolveInt(get, KeyTotpMaxTries, c.TotpMaxTries)
	c.TotpRecoveryCodeCount = resolveInt(get, KeyTotpRecoveryCodeCount, c.TotpRecoveryCodeCount)
	return c
}

func getValue(get func(string) (string, bool), key string) (string, bool) {
	if get == nil {
		return "", false
	}
	v, ok := get(key)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(v), true
}

func resolveInt(get func(string) (string, bool), key string, def int) int {
	raw, ok := getValue(get, key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if err := Validate(key, strconv.Itoa(n)); err != nil {
		return def
	}
	return n
}

func resolveRoles(get func(string) (string, bool)) []string {
	raw, ok := getValue(get, KeyTotpEnforcedRoles)
	if !ok {
		return nil
	}
	roles, err := parseRoles(raw)
	if err != nil {
		return nil
	}
	return roles
}

// TotpEnforcedFor reports whether TOTP enrolment is required for role under
// the current policy (ignoring whether the user is already enrolled).
func (c Config) TotpEnforcedFor(role string) bool {
	switch c.TotpMode {
	case TotpModeAll:
		return true
	case TotpModeRole:
		for _, r := range c.TotpEnforcedRoles {
			if r == role {
				return true
			}
		}
	}
	return false
}
