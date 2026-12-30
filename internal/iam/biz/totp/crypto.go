package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

const keyContext = "nexus-hilbert/totp/v1|"

// DeriveKey derives the 32-byte AES key from the deployment's JWT secret.
// Rotation of the JWT secret therefore makes existing TOTP secrets
// undecryptable; operators must reset those users' TOTP (admin reset) — this
// trade-off is documented in the design spec.
func DeriveKey(jwtSecret string) []byte {
	sum := sha256.Sum256([]byte(keyContext + jwtSecret))
	return sum[:]
}

// EncryptSecret encrypts a base32 secret with AES-256-GCM and returns
// base64(nonce || ciphertext).
func EncryptSecret(key []byte, secret string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("totp encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(secret), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptSecret reverses EncryptSecret.
func DecryptSecret(key []byte, enc string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("totp encryption key must be 32 bytes")
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", fmt.Errorf("decode secret: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}
