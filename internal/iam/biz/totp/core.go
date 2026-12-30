// Package totp implements RFC 6238 TOTP (SHA1 / 6 digits / 30s step),
// recovery codes, secret encryption and the login-time second-factor
// lifecycle backed by authstore.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// Digits / Period are the interoperable authenticator-app defaults and
	// must not be changed.
	Digits    = 6
	Period    = 30
	Algorithm = "SHA1"
)

var codeRe = regexp.MustCompile(`^[0-9]{6}$`)

// GenerateSecret returns a 20-byte (160-bit) random secret, base32 encoded
// without padding.
func GenerateSecret() (string, error) {
	var raw [20]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("totp secret: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:]), nil
}

func decodeSecret(secret string) ([]byte, error) {
	clean := strings.ToUpper(strings.TrimSpace(secret))
	clean = strings.ReplaceAll(clean, " ", "")
	if clean == "" {
		return nil, fmt.Errorf("empty totp secret")
	}
	if rem := len(clean) % 8; rem != 0 {
		clean += strings.Repeat("=", 8-rem)
	}
	return base32.StdEncoding.DecodeString(clean)
}

func hotp(key []byte, counter uint64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < Digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", Digits, value%mod)
}

// CodeAt returns the TOTP code for secret at time t.
func CodeAt(secret string, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}
	step := t.Unix() / Period
	if step < 0 {
		step = 0
	}
	return hotp(key, uint64(step)), nil
}

// Verify checks code against secret for the current step ± window. It returns
// the matched time step so the caller can reject replays; ok is false for
// malformed codes, bad secrets or no match.
func Verify(secret, code string, now time.Time, window int) (int64, bool) {
	if !codeRe.MatchString(code) {
		return 0, false
	}
	key, err := decodeSecret(secret)
	if err != nil || len(key) == 0 {
		return 0, false
	}
	if window < 0 {
		window = 0
	}
	current := now.Unix() / Period
	for delta := -int64(window); delta <= int64(window); delta++ {
		step := current + delta
		if step < 0 {
			continue
		}
		expected := hotp(key, uint64(step))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// MakeOTPAuthURI builds the otpauth:// URI shown to authenticator apps.
func MakeOTPAuthURI(issuer, account, secret string) string {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		issuer = "Nexus Hilbert"
	}
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", Algorithm)
	q.Set("digits", fmt.Sprintf("%d", Digits))
	q.Set("period", fmt.Sprintf("%d", Period))
	return "otpauth://totp/" + label + "?" + q.Encode()
}
