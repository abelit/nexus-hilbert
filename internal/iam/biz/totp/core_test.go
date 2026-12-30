package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestGenerateSecretAndCodeRoundTrip(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) < 32 {
		t.Fatalf("secret too short: %q", secret)
	}
	now := time.Unix(1700000000, 0)
	code, err := CodeAt(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 6 {
		t.Fatalf("code = %q", code)
	}
	step, ok := Verify(secret, code, now, 1)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("Verify = (%d, %v)", step, ok)
	}
	if _, ok := Verify(secret, code, now.Add(90*time.Second), 0); ok {
		t.Fatalf("code accepted outside window")
	}
	if _, ok := Verify(secret, "abcdef", now, 1); ok {
		t.Fatalf("malformed code accepted")
	}
	if _, ok := Verify("", code, now, 1); ok {
		t.Fatalf("empty secret accepted")
	}
}

func TestRFC6238Vectors(t *testing.T) {
	// Appendix B SHA1 secret: ASCII "12345678901234567890".
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).
		EncodeToString([]byte("12345678901234567890"))
	cases := []struct {
		unix int64
		code string // last 6 digits of the RFC's 8-digit vectors
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, c := range cases {
		got, err := CodeAt(secret, time.Unix(c.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != c.code {
			t.Errorf("CodeAt(%d) = %s, want %s", c.unix, got, c.code)
		}
		_, ok := Verify(secret, c.code, time.Unix(c.unix, 0), 0)
		if !ok {
			t.Errorf("Verify rejected RFC vector at %d", c.unix)
		}
	}
}

func TestVerifyWindow(t *testing.T) {
	secret, _ := GenerateSecret()
	now := time.Unix(1700000000, 0)
	prevCode, _ := CodeAt(secret, now.Add(-30*time.Second))
	nextCode, _ := CodeAt(secret, now.Add(30*time.Second))
	if _, ok := Verify(secret, prevCode, now, 1); !ok {
		t.Fatalf("prev step should be accepted with window=1")
	}
	if _, ok := Verify(secret, nextCode, now, 1); !ok {
		t.Fatalf("next step should be accepted with window=1")
	}
	if _, ok := Verify(secret, prevCode, now, 0); ok {
		t.Fatalf("prev step must be rejected with window=0")
	}
}

func TestMakeOTPAuthURI(t *testing.T) {
	uri := MakeOTPAuthURI("Nexus Hilbert", "a@b.test", "ABC234")
	for _, want := range []string{"otpauth://totp/", "secret=ABC234", "issuer=Nexus+Hilbert", "algorithm=SHA1", "digits=6", "period=30"} {
		if !strings.Contains(uri, want) {
			t.Errorf("uri %q missing %q", uri, want)
		}
	}
	if !strings.Contains(MakeOTPAuthURI("", "u", "S"), "Nexus+Hilbert") {
		t.Errorf("empty issuer should use default")
	}
}

func TestSecretEncryption(t *testing.T) {
	key := DeriveKey("jwt-secret")
	if len(key) != 32 {
		t.Fatalf("key len = %d", len(key))
	}
	secret, _ := GenerateSecret()
	enc, err := EncryptSecret(key, secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, secret) {
		t.Fatalf("ciphertext leaks plaintext")
	}
	dec, err := DecryptSecret(key, enc)
	if err != nil || dec != secret {
		t.Fatalf("DecryptSecret = (%q, %v)", dec, err)
	}
	if _, err := DecryptSecret(DeriveKey("other"), enc); err == nil {
		t.Fatalf("wrong key must fail")
	}
	if _, err := DecryptSecret(key, "not-base64!!"); err == nil {
		t.Fatalf("bad ciphertext must fail")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := GenerateRecoveryCodes(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 10 {
		t.Fatalf("len = %d", len(codes))
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("duplicate recovery code")
		}
		seen[c] = true
		if len(strings.ReplaceAll(c, "-", "")) != 10 {
			t.Fatalf("unexpected format %q", c)
		}
		hash, err := HashRecoveryCode(c)
		if err != nil {
			t.Fatal(err)
		}
		if !VerifyRecoveryCode(c, hash) {
			t.Fatalf("code did not verify")
		}
		// Dashes/spaces/case are normalized for user input.
		if !VerifyRecoveryCode(strings.ToLower(strings.ReplaceAll(c, "-", " ")), hash) {
			t.Fatalf("normalized code did not verify")
		}
		if VerifyRecoveryCode("WRONG-CODE00", hash) {
			t.Fatalf("wrong code verified")
		}
	}
	if _, err := GenerateRecoveryCodes(0); err == nil {
		t.Fatalf("zero count must fail")
	}
}
