package loginpolicy

import (
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestDefaults(t *testing.T) {
	c := Default()
	if c.LoginPage != LoginPageAiBrain || c.CaptchaMode != CaptchaModeOff || c.TotpMode != TotpModeOff {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.CaptchaFailThreshold != 3 || c.CaptchaTolerance != 6 || c.CaptchaTTL != 120 || c.CaptchaPieceSize != 50 {
		t.Fatalf("captcha defaults changed: %+v", c)
	}
	if c.LockoutThreshold != 10 || c.LockoutTTL != 900 || c.IPFailThreshold != 50 || c.IPLockoutTTL != 300 ||
		c.UserFailThreshold != 30 || c.UserLockoutTTL != 300 || c.ChallengeRateLimit != 60 {
		t.Fatalf("lockout defaults changed: %+v", c)
	}
	if c.TotpWindow != 1 || c.TotpPendingTTL != 120 || c.TotpMaxTries != 5 || c.TotpRecoveryCodeCount != 10 {
		t.Fatalf("totp defaults changed: %+v", c)
	}
	if c.TotpIssuer != DefaultIssuer {
		t.Fatalf("issuer = %q", c.TotpIssuer)
	}
}

func TestValidate(t *testing.T) {
	valid := map[string]string{
		KeyLoginPage:             LoginPageClassic,
		KeyCaptchaMode:           CaptchaModeAfterFail,
		KeyCaptchaFailThreshold:  "5",
		KeyCaptchaTolerance:      "1",
		KeyCaptchaTTL:            "600",
		KeyCaptchaPieceSize:      "16",
		KeyLockoutThreshold:      "1",
		KeyTotpMode:              TotpModeRole,
		KeyTotpEnforcedRoles:     "admin, user",
		KeyTotpIssuer:            "Acme",
		KeyTotpWindow:            "0",
		KeyTotpPendingTTL:        "60",
		KeyTotpMaxTries:          "20",
		KeyTotpRecoveryCodeCount: "20",
	}
	for k, v := range valid {
		if err := Validate(k, v); err != nil {
			t.Errorf("Validate(%q, %q) = %v", k, v, err)
		}
	}
	invalid := map[string]string{
		KeyLoginPage:             "fancy",
		KeyCaptchaMode:           "sometimes",
		KeyCaptchaFailThreshold:  "0",
		KeyCaptchaTolerance:      "31",
		KeyCaptchaTTL:            "abc",
		KeyCaptchaPieceSize:      "15",
		KeyTotpMode:              "yes",
		KeyTotpEnforcedRoles:     "root",
		KeyTotpIssuer:            "   ",
		KeyTotpWindow:            "3",
		KeyTotpRecoveryCodeCount: "4",
		"unknown_key":            "x",
	}
	for k, v := range invalid {
		err := Validate(k, v)
		if err == nil || !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("Validate(%q, %q) = %v, want ErrInvalid", k, v, err)
		}
	}
}

func TestResolveFallsBackOnBadValues(t *testing.T) {
	values := map[string]string{
		KeyLoginPage:            "bogus",
		KeyCaptchaMode:          CaptchaModeAlways,
		KeyCaptchaFailThreshold: "99999", // out of range
		KeyCaptchaTolerance:     "nope",
		KeyLockoutThreshold:     "7",
		KeyTotpMode:             TotpModeRole,
		KeyTotpEnforcedRoles:    "admin,admin,viewer",
		KeyTotpIssuer:           "  Acme  ",
		KeyTotpWindow:           "2",
	}
	c := Resolve(func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	})
	if c.LoginPage != LoginPageAiBrain {
		t.Errorf("bad login page should fall back to ai_brain, got %q", c.LoginPage)
	}
	if c.CaptchaMode != CaptchaModeAlways || c.CaptchaFailThreshold != 3 || c.CaptchaTolerance != 6 {
		t.Errorf("captcha resolve mismatch: %+v", c)
	}
	if c.LockoutThreshold != 7 || c.TotpWindow != 2 || c.TotpIssuer != "Acme" {
		t.Errorf("valid overrides not applied: %+v", c)
	}
	if len(c.TotpEnforcedRoles) != 2 || c.TotpEnforcedRoles[0] != "admin" || c.TotpEnforcedRoles[1] != "viewer" {
		t.Errorf("roles = %v", c.TotpEnforcedRoles)
	}
	if !c.TotpEnforcedFor("admin") || !c.TotpEnforcedFor("viewer") || c.TotpEnforcedFor("user") {
		t.Errorf("TotpEnforcedFor mismatch for roles %v", c.TotpEnforcedRoles)
	}
	if Resolve(nil).CaptchaMode != CaptchaModeOff {
		t.Errorf("nil getter must fall back to defaults")
	}
}

func TestTotpEnforcedModes(t *testing.T) {
	if Default().TotpEnforcedFor("admin") {
		t.Errorf("mode off must never enforce")
	}
	all := Default()
	all.TotpMode = TotpModeAll
	if !all.TotpEnforcedFor("viewer") {
		t.Errorf("mode all must enforce every role")
	}
	role := Default()
	role.TotpMode = TotpModeRole
	role.TotpEnforcedRoles = nil
	if role.TotpEnforcedFor("admin") {
		t.Errorf("mode role with empty list must not enforce")
	}
}
