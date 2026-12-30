package totp

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/passwd"
)

const recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// GenerateRecoveryCodes returns n random codes formatted XXXXX-XXXXX (50 bits
// each). Plaintext is shown to the user once; only hashes are stored.
func GenerateRecoveryCodes(n int) ([]string, error) {
	if n < 1 {
		return nil, errors.New("recovery code count must be positive")
	}
	codes := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var raw [10]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, fmt.Errorf("recovery code: %w", err)
		}
		var b strings.Builder
		for j, v := range raw {
			if j == 5 {
				b.WriteByte('-')
			}
			b.WriteByte(recoveryAlphabet[int(v)%len(recoveryAlphabet)])
		}
		codes = append(codes, b.String())
	}
	return codes, nil
}

// NormalizeRecoveryCode uppercases a code and strips separators so users may
// type it with or without the dash/spaces.
func NormalizeRecoveryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return code
}

// HashRecoveryCode hashes a normalized recovery code with argon2id (the same
// password-hash scheme as user passwords).
func HashRecoveryCode(code string) (string, error) {
	return passwd.Hash(NormalizeRecoveryCode(code))
}

// VerifyRecoveryCode checks a user-supplied code against a stored hash.
func VerifyRecoveryCode(code, hash string) bool {
	if NormalizeRecoveryCode(code) == "" || hash == "" {
		return false
	}
	return passwd.Verify(NormalizeRecoveryCode(code), hash)
}
