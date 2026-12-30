package captcha

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"time"

	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
)

// Repo is the persistence surface the captcha usecase depends on; the concrete
// implementation lives in internal/iam/data/authstore.
type Repo interface {
	CreateChallenge(ctx context.Context, c *model.CaptchaChallenge) error
	GetChallenge(ctx context.Context, token string) (*model.CaptchaChallenge, error)
	ConsumeChallenge(ctx context.Context, token string, now time.Time) (bool, error)
	CreateTicket(ctx context.Context, t *model.CaptchaTicket) error
	ConsumeTicket(ctx context.Context, ticket, ip string, now time.Time) (bool, error)
	IsLocked(ctx context.Context, key string, now time.Time) (bool, error)
	GetFailureCount(ctx context.Context, key string, now time.Time) (int, error)
	RecordFailure(ctx context.Context, now time.Time, window time.Duration, dims []FailureDimension) error
	ClearFailure(ctx context.Context, key string) error
	Unlock(ctx context.Context, exactKeys, likePatterns []string) (int64, error)
	CheckAndIncrementChallengeRate(ctx context.Context, ip string, limit int, window time.Duration, now time.Time) (bool, error)
}

// FailureDimension describes one dimension of the failed-attempt guard.
type FailureDimension struct {
	Key        string
	Threshold  int
	LockoutTTL time.Duration
}

// Usecase implements challenge issuance, verification, the login guard and
// operator unlock.
type Usecase struct {
	repo Repo
	log  *slog.Logger
	now  func() time.Time
	seed func() (int64, error)
}

// NewUsecase builds the captcha usecase. log may be nil.
func NewUsecase(repo Repo, log *slog.Logger) *Usecase {
	return &Usecase{repo: repo, log: log, now: time.Now, seed: NewSeed}
}

// ChallengeResponse is the wire payload for GET /auth/captcha/challenge.
type ChallengeResponse struct {
	Enabled    bool   `json:"enabled"`
	Token      string `json:"token,omitempty"`
	Background string `json:"background,omitempty"`
	Piece      string `json:"piece,omitempty"`
	PieceX     int    `json:"piece_x,omitempty"`
	PieceY     int    `json:"piece_y,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	PieceSize  int    `json:"piece_size,omitempty"`
	TTL        int    `json:"ttl,omitempty"`
}

var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

func randomToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// CreateChallenge renders a fresh puzzle bound to ip unless mode is off.
func (u *Usecase) CreateChallenge(ctx context.Context, cfg loginpolicy.Config, ip string) (*ChallengeResponse, error) {
	if cfg.CaptchaMode == loginpolicy.CaptchaModeOff {
		return &ChallengeResponse{Enabled: false}, nil
	}
	now := u.now()
	if err := CheckChallengeRate(ctx, u.repo, cfg, ip, now); err != nil {
		return nil, err
	}
	seed, err := u.seed()
	if err != nil {
		return nil, err
	}
	gen, err := Generate(seed, cfg.CaptchaPieceSize)
	if err != nil {
		return nil, err
	}
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	ttl := cfg.CaptchaTTL
	row := &model.CaptchaChallenge{
		Token:     token,
		IP:        NormalizeIP(ip),
		Seed:      seed,
		GapX:      gen.GapX,
		GapY:      gen.GapY,
		PieceX0:   gen.PieceX0,
		PieceSize: gen.PieceSize,
		Width:     gen.Width,
		Height:    gen.Height,
		ExpiresAt: now.Add(time.Duration(ttl) * time.Second),
	}
	if err := u.repo.CreateChallenge(ctx, row); err != nil {
		return nil, err
	}
	return &ChallengeResponse{
		Enabled:    true,
		Token:      token,
		Background: gen.Background,
		Piece:      gen.Piece,
		PieceX:     gen.PieceX0,
		PieceY:     gen.GapY,
		Width:      gen.Width,
		Height:     gen.Height,
		PieceSize:  gen.PieceSize,
		TTL:        ttl,
	}, nil
}

// Verify checks a released drag and exchanges a correct answer for a one-time
// pass ticket. Wrong/expired attempts consume the challenge; they never count
// toward the failed-attempt lockout.
func (u *Usecase) Verify(ctx context.Context, cfg loginpolicy.Config, ip, token string, x int) (string, int, error) {
	if cfg.CaptchaMode == loginpolicy.CaptchaModeOff {
		return "", 0, ErrCaptchaRequired
	}
	if !tokenRe.MatchString(token) {
		return "", 0, ErrCaptchaRequired
	}
	now := u.now()
	row, err := u.repo.GetChallenge(ctx, token)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return "", 0, ErrCaptchaRequired
		}
		return "", 0, err
	}
	if !now.Before(row.ExpiresAt) {
		_, _ = u.repo.ConsumeChallenge(ctx, token, now)
		return "", 0, ErrCaptchaExpired
	}
	consumed, err := u.repo.ConsumeChallenge(ctx, token, now)
	if err != nil {
		return "", 0, err
	}
	if !consumed {
		return "", 0, ErrCaptchaRequired
	}
	if NormalizeIP(ip) != row.IP || !InTolerance(x, row.GapX-row.PieceX0, cfg.CaptchaTolerance) {
		return "", 0, ErrCaptchaFailed
	}
	ticket, err := randomToken()
	if err != nil {
		return "", 0, err
	}
	ttl := cfg.CaptchaTTL
	if err := u.repo.CreateTicket(ctx, &model.CaptchaTicket{
		Ticket:    ticket,
		IP:        row.IP,
		ExpiresAt: now.Add(time.Duration(ttl) * time.Second),
	}); err != nil {
		return "", 0, err
	}
	return ticket, ttl, nil
}

// Guard enforces the captcha requirement at login time and consumes a pass
// ticket when one is required.
func (u *Usecase) Guard(ctx context.Context, cfg loginpolicy.Config, ip, email, ticket string) error {
	switch cfg.CaptchaMode {
	case loginpolicy.CaptchaModeOff:
		return nil
	case loginpolicy.CaptchaModeAlways:
		// required unconditionally
	case loginpolicy.CaptchaModeAfterFail:
		count, err := u.repo.GetFailureCount(ctx, PairKey(ip, email), u.now())
		if err != nil {
			return err
		}
		if count < cfg.CaptchaFailThreshold {
			return nil
		}
	default:
		return nil
	}
	if ticket == "" || !tokenRe.MatchString(ticket) {
		return ErrCaptchaRequired
	}
	ok, err := u.repo.ConsumeTicket(ctx, ticket, NormalizeIP(ip), u.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrCaptchaRequired
	}
	return nil
}

// CheckLockout exposes the guard's lockout check.
func (u *Usecase) CheckLockout(ctx context.Context, ip, email string) error {
	return CheckLockout(ctx, u.repo, ip, email, u.now())
}

// RecordCredentialFailure records one failed credential / second-factor
// attempt across all three dimensions and logs when a lockout is newly active.
func (u *Usecase) RecordCredentialFailure(ctx context.Context, cfg loginpolicy.Config, ip, email string) error {
	now := u.now()
	before := map[string]bool{}
	for _, k := range []string{PairKey(ip, email), UserKey(email), IPKey(ip)} {
		locked, err := u.repo.IsLocked(ctx, k, now)
		if err != nil {
			return err
		}
		before[k] = locked
	}
	if err := RecordCredentialFailure(ctx, u.repo, cfg, ip, email, now); err != nil {
		return err
	}
	if u.log != nil {
		checks := []struct {
			key    string
			dim    string
			ttlSec int
		}{
			{PairKey(ip, email), "pair", cfg.LockoutTTL},
			{IPKey(ip), "ip", cfg.IPLockoutTTL},
			{UserKey(email), "user", cfg.UserLockoutTTL},
		}
		for _, c := range checks {
			if before[c.key] {
				continue
			}
			locked, err := u.repo.IsLocked(ctx, c.key, now)
			if err == nil && locked {
				u.log.Warn("login lockout activated",
					slog.String("dimension", c.dim),
					slog.String("ip", NormalizeIP(ip)),
					slog.String("email", NormalizeEmail(email)),
					slog.Int("ttl_seconds", c.ttlSec),
				)
			}
		}
	}
	return nil
}

// ClearPairOnSuccess clears only the (ip, email) failed-attempt counter.
func (u *Usecase) ClearPairOnSuccess(ctx context.Context, ip, email string) error {
	return ClearPairOnSuccess(ctx, u.repo, ip, email)
}

// Unlock clears lockouts/counters for email and/or ip (operator action).
func (u *Usecase) Unlock(ctx context.Context, email, ip string) (int64, error) {
	return Unlock(ctx, u.repo, email, ip)
}
