package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestAccessKeyThrottleNormalizesPrefixIntoOneBucket(t *testing.T) {
	throttle := newAccessKeyThrottle()
	for i := 0; i < exchangeAKLimit; i++ {
		throttle.recordFailure("10.0.0.1", "ak_abc123")
	}

	// Same key, bare spelling, different source IP: only the shared access-key
	// bucket can explain the rejection.
	if err := throttle.check("10.0.0.2", "abc123"); !errors.Is(err, errs.ErrTooManyAttempts) {
		t.Fatalf("bare spelling must share the ak_ bucket: got %v", err)
	}
	if err := throttle.check("10.0.0.3", "different-key"); err != nil {
		t.Fatalf("unrelated key must not be throttled: %v", err)
	}
	if accessKeyFingerprint("ak_abc123") != accessKeyFingerprint("abc123") {
		t.Fatal("fingerprint must normalize the ak_ prefix for audit correlation")
	}
}

func TestAccessKeyThrottleDoesNotRetainRawAccessKey(t *testing.T) {
	throttle := newAccessKeyThrottle()
	raw := "ak_" + strings.Repeat("A", 8000)
	throttle.recordFailure("10.0.0.1", raw)

	throttle.mu.Lock()
	defer throttle.mu.Unlock()
	if _, ok := throttle.byAK[raw]; ok {
		t.Fatal("raw access key must never be used as a throttle key")
	}
	for key := range throttle.byAK {
		if len(key) != 64 {
			t.Fatalf("throttle key length = %d, want a fixed 64-char SHA-256 hex digest", len(key))
		}
	}
}

func TestAccessKeyThrottleCapsMapSize(t *testing.T) {
	throttle := newAccessKeyThrottle()
	for i := 0; i < exchangeThrottleMaxEntries+64; i++ {
		throttle.recordFailure(fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255), fmt.Sprintf("key-%d", i))
	}

	throttle.mu.Lock()
	defer throttle.mu.Unlock()
	if len(throttle.byAK) > exchangeThrottleMaxEntries {
		t.Fatalf("byAK = %d entries, want at most %d", len(throttle.byAK), exchangeThrottleMaxEntries)
	}
	if len(throttle.byIP) > exchangeThrottleMaxEntries {
		t.Fatalf("byIP = %d entries, want at most %d", len(throttle.byIP), exchangeThrottleMaxEntries)
	}
}
