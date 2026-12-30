package captcha

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
)

// Sentinel errors mapped to HTTP codes by the iam server.
var (
	ErrCaptchaRequired      = errors.New("captcha required")
	ErrCaptchaFailed        = errors.New("captcha verification failed")
	ErrCaptchaExpired       = errors.New("captcha expired")
	ErrChallengeRateLimited = errors.New("challenge rate limited")
	ErrLockedOut            = errors.New("locked out")
	ErrUserLockedOut        = errors.New("user locked out")
	ErrIPLockedOut          = errors.New("ip locked out")
)

const (
	// failureWindow is the rolling window each failed-attempt counter lives for.
	// Every failure extends the window (900s), matching cantor's fail_ttl.
	failureWindow = 900 * time.Second
	// rateWindow is the fixed challenge-issuance window per IP.
	rateWindow = 60 * time.Second
)

// NormalizeEmail lowercases and trims an email for identity keys.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// EmailHash returns the SHA-256 hex digest used in guard keys so raw emails
// never appear in key names and key length stays bounded.
func EmailHash(email string) string {
	sum := sha256.Sum256([]byte(NormalizeEmail(email)))
	return hex.EncodeToString(sum[:])
}

// NormalizeIP validates an IP literal, returning "unknown" for anything else
// (empty, hostname, injected key separators).
func NormalizeIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return "unknown"
}

// ClientIP returns the request's source IP from X-Forwarded-For (first hop,
// overwritten by nginx in production) or RemoteAddr, validated as an IP
// literal so a forged header cannot poison the guard key space.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := xff
		if i := strings.IndexByte(xff, ','); i > 0 {
			first = xff[:i]
		}
		if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
			return ip.String()
		}
	}
	if ip := net.ParseIP(remoteHost(r.RemoteAddr)); ip != nil {
		return ip.String()
	}
	return "unknown"
}

func remoteHost(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// PairKey is the (ip, email) dimension.
func PairKey(ip, email string) string { return "pair:" + NormalizeIP(ip) + ":" + EmailHash(email) }

// UserKey is the account-wide dimension.
func UserKey(email string) string { return "user:" + EmailHash(email) }

// IPKey is the source-wide dimension.
func IPKey(ip string) string { return "ip:" + NormalizeIP(ip) }

// CheckLockout returns the first active lockout in pair → user → ip order.
func CheckLockout(ctx context.Context, repo Repo, ip, email string, now time.Time) error {
	checks := []struct {
		key string
		err error
	}{
		{PairKey(ip, email), ErrLockedOut},
		{UserKey(email), ErrUserLockedOut},
		{IPKey(ip), ErrIPLockedOut},
	}
	for _, c := range checks {
		locked, err := repo.IsLocked(ctx, c.key, now)
		if err != nil {
			return err
		}
		if locked {
			return c.err
		}
	}
	return nil
}

// RecordCredentialFailure bumps all three failure dimensions and writes any
// lockout that reaches its threshold.
func RecordCredentialFailure(ctx context.Context, repo Repo, cfg loginpolicy.Config, ip, email string, now time.Time) error {
	dims := []FailureDimension{
		{Key: PairKey(ip, email), Threshold: cfg.LockoutThreshold, LockoutTTL: time.Duration(cfg.LockoutTTL) * time.Second},
		{Key: IPKey(ip), Threshold: cfg.IPFailThreshold, LockoutTTL: time.Duration(cfg.IPLockoutTTL) * time.Second},
		{Key: UserKey(email), Threshold: cfg.UserFailThreshold, LockoutTTL: time.Duration(cfg.UserLockoutTTL) * time.Second},
	}
	return repo.RecordFailure(ctx, now, failureWindow, dims)
}

// ClearPairOnSuccess clears only the (ip, email) counter. Aggregate ip/user
// counters and lockouts are deliberately left alone: one successful login does
// not wash away a distributed attack.
func ClearPairOnSuccess(ctx context.Context, repo Repo, ip, email string) error {
	return repo.ClearFailure(ctx, PairKey(ip, email))
}

// Unlock removes lockouts and counters for the given email and/or IP.
// An email clears its account-wide key and every pair:*:<hash> row; an IP
// clears its source-wide key and every pair:<ip>:* row.
func Unlock(ctx context.Context, repo Repo, email, ip string) (int64, error) {
	var exact, patterns []string
	email = NormalizeEmail(email)
	ip = strings.TrimSpace(ip)
	if email == "" && ip == "" {
		return 0, errors.Join(errs.ErrInvalid, errors.New("email or ip required"))
	}
	if email != "" {
		h := EmailHash(email)
		exact = append(exact, "user:"+h)
		patterns = append(patterns, "pair:%:"+h)
	}
	if ip != "" {
		if net.ParseIP(ip) == nil {
			return 0, errors.Join(errs.ErrInvalid, errors.New("invalid ip"))
		}
		ip = NormalizeIP(ip)
		exact = append(exact, "ip:"+ip)
		patterns = append(patterns, "pair:"+ip+":%")
	}
	return repo.Unlock(ctx, exact, patterns)
}

// CheckChallengeRate enforces the per-IP fixed-window issuance quota.
func CheckChallengeRate(ctx context.Context, repo Repo, cfg loginpolicy.Config, ip string, now time.Time) error {
	allowed, err := repo.CheckAndIncrementChallengeRate(ctx, NormalizeIP(ip), cfg.ChallengeRateLimit, rateWindow, now)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrChallengeRateLimited
	}
	return nil
}
