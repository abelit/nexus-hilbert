package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"sync"
	"testing"
)

// resetKeyForTest clears the cached key so a test can exercise a different
// environment. Tests that use it must not run in parallel.
func resetKeyForTest() {
	keyOnce = sync.Once{}
	keyVal = [32]byte{}
	keyWeak = false
}

// sealWith encrypts plaintext with an explicit key, producing the same wire
// format as Encrypt. Used to simulate rows written under a previous key.
func sealWith(t *testing.T, key [32]byte, plaintext string) string {
	t.Helper()
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatalf("nonce: %v", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed)
}

// Regression: rows written while neither NEXUS_HILBERT_SECRET_KEY nor a real
// NEXUS_HILBERT_JWT_SECRET was configured use the fixed legacy key. Once a
// dedicated key is added but the JWT secret is still the weak default, the
// JWT-derived candidate equals the legacy candidate, and the old dedup logic
// skipped both, making those rows permanently undecryptable.
func TestDecryptFallsBackToLegacyWhenJWTIsWeak(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_SECRET_KEY", "a-real-dedicated-secret")
	t.Setenv("NEXUS_HILBERT_JWT_SECRET", "change-me-to-a-long-random-string")
	resetKeyForTest()
	t.Cleanup(resetKeyForTest)

	const plaintext = `{"storage_backend":"s3","s3_secret_key":"x"}`
	legacyKey := sha256.Sum256([]byte(legacyFallback))
	enc := sealWith(t, legacyKey, plaintext)

	got, err := Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt legacy-key row = %v, want nil", err)
	}
	if got != plaintext {
		t.Fatalf("Decrypt = %q, want %q", got, plaintext)
	}
}

// Regression: before the rebrand, the fixed fallback literal still named the
// legacy ONGRID env prefix. Rows sealed back then (an install that had no real
// secret yet) went unreadable when the literal was renamed, because Decrypt no
// longer considers that key. A real dedicated key is configured here, matching
// an upgraded install whose old rows predate it.
func TestDecryptFallsBackToPreRebrandLegacyKey(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_SECRET_KEY", "a-real-dedicated-secret")
	t.Setenv("NEXUS_HILBERT_JWT_SECRET", "change-me-to-a-long-random-string")
	resetKeyForTest()
	t.Cleanup(resetKeyForTest)

	const plaintext = `{"preview_service":"kkfileview"}`
	preRebrandKey := sha256.Sum256([]byte("ongrid-insecure-default-secret-key-set-ONGRID_SECRET_KEY"))
	enc := sealWith(t, preRebrandKey, plaintext)

	got, err := Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt pre-rebrand legacy-key row = %v, want nil", err)
	}
	if got != plaintext {
		t.Fatalf("Decrypt = %q, want %q", got, plaintext)
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	cases := []string{"", "x", `{"secret_id":"AKID123","secret_key":"abc/def+ghi=="}`}
	for _, in := range cases {
		enc, err := Encrypt(in)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", in, err)
		}
		if in != "" && enc == in {
			t.Fatalf("ciphertext equals plaintext for %q", in)
		}
		got, err := Decrypt(enc)
		if err != nil {
			t.Fatalf("Decrypt: %v", err)
		}
		if got != in {
			t.Fatalf("round-trip = %q, want %q", got, in)
		}
	}
}

func TestDecryptLegacyPlaintextPassesThrough(t *testing.T) {
	// A value stored before encryption (no v1: prefix) reads through as-is.
	if got, err := Decrypt("legacy-plaintext"); err != nil || got != "legacy-plaintext" {
		t.Fatalf("legacy passthrough = %q, %v", got, err)
	}
}

func TestDeriveKeyUsesPersistedJWTWithoutDedicatedKey(t *testing.T) {
	got, weak := deriveKey("", "random-persisted-jwt-secret")
	want := sha256.Sum256([]byte("ongrid-secretbox-v1:random-persisted-jwt-secret"))
	if weak || got != want {
		t.Fatalf("deriveKey() = %x, weak=%v; want %x, false", got, weak, want)
	}
}
