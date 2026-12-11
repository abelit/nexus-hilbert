package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/integrationtoken"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/integrationauth"
)

const (
	exchangeMaxBody   = 8 << 10
	exchangeIPLimit   = 20
	exchangeIPWindow  = 5 * time.Minute
	exchangeAKLimit   = 6
	exchangeAKWindow  = 15 * time.Minute
	exchangeTouchWait = 2 * time.Second
)

// accessKeyThrottle caps failed AK/SK exchanges by client IP and by access key,
// mirroring loginThrottle. It is in-process and intentionally drains on
// restart; the endpoint is a credential oracle, so short bursts are what matter.
type accessKeyThrottle struct {
	mu   sync.Mutex
	byIP map[string]*throttleSlot
	byAK map[string]*throttleSlot
}

func newAccessKeyThrottle() *accessKeyThrottle {
	return &accessKeyThrottle{byIP: map[string]*throttleSlot{}, byAK: map[string]*throttleSlot{}}
}

// check reports ErrTooManyAttempts when either window is exhausted. It does
// not consume budget; recordFailure runs after the exchange attempt.
func (t *accessKeyThrottle) check(ip, accessKey string) error {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if exceeded(t.byIP[ip], now, exchangeIPLimit, exchangeIPWindow) {
		return errs.ErrTooManyAttempts
	}
	if exceeded(t.byAK[accessKey], now, exchangeAKLimit, exchangeAKWindow) {
		return errs.ErrTooManyAttempts
	}
	return nil
}

func (t *accessKeyThrottle) recordFailure(ip, accessKey string) {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.byIP[ip] = bump(t.byIP[ip], now, exchangeIPWindow)
	t.byAK[accessKey] = bump(t.byAK[accessKey], now, exchangeAKWindow)
}

// recordSuccess clears the access-key slot only: a working credential should
// not stay punished by an earlier typo, while the IP counter keeps watching
// the source in case it is attacking other keys.
func (t *accessKeyThrottle) recordSuccess(accessKey string) {
	t.mu.Lock()
	delete(t.byAK, accessKey)
	t.mu.Unlock()
}

// ExchangeHandler trades an administrator-owned AK/SK pair for a short-lived,
// scope-limited JWT. It is intentionally public: possession of the credential
// pair is the authentication. Management of those keys stays behind the
// JWT-authenticated access-key routes.
type ExchangeHandler struct {
	tokens   *integrationtoken.Usecase
	signer   *auth.Signer
	throttle *accessKeyThrottle
	log      *slog.Logger
}

func NewExchangeHandler(tokens *integrationtoken.Usecase, signer *auth.Signer) *ExchangeHandler {
	return &ExchangeHandler{
		tokens:   tokens,
		signer:   signer,
		throttle: newAccessKeyThrottle(),
		log:      slog.Default(),
	}
}

// RegisterPublic mounts POST /v1/auth/aksk/token next to login and refresh.
func (h *ExchangeHandler) RegisterPublic(r chi.Router) {
	r.Post("/v1/auth/aksk/token", h.exchange)
}

type exchangeRequest struct {
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
}

type exchangeResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

func (h *ExchangeHandler) exchange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	var in exchangeRequest
	r.Body = http.MaxBytesReader(w, r.Body, exchangeMaxBody)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	decodeErr := d.Decode(&in)
	if decodeErr == nil {
		var extra json.RawMessage
		if err := d.Decode(&extra); err != io.EOF {
			decodeErr = err
		}
	}
	in.AccessKey = strings.TrimSpace(in.AccessKey)
	in.SecretKey = strings.TrimSpace(in.SecretKey)

	ip := clientIP(r)
	if err := h.throttle.check(ip, in.AccessKey); err != nil {
		h.reject(w, r, in.AccessKey, "rate limited", err)
		return
	}
	if decodeErr != nil || in.AccessKey == "" || in.SecretKey == "" {
		h.throttle.recordFailure(ip, in.AccessKey)
		h.reject(w, r, in.AccessKey, "invalid request", errs.ErrUnauthorized)
		return
	}

	// AuthenticateKey enforces audience=api, expiry, revocation and a current
	// active-admin owner in constant time with respect to the secret. Every
	// failure is reported as the same 401 so the endpoint cannot be used to
	// probe which half of the pair was wrong.
	identity, err := h.tokens.AuthenticateKey(r.Context(), in.AccessKey, in.SecretKey, integrationauth.AudienceAPI)
	if err != nil {
		h.throttle.recordFailure(ip, in.AccessKey)
		h.reject(w, r, in.AccessKey, "authentication failed", errs.ErrUnauthorized)
		return
	}
	h.throttle.recordSuccess(in.AccessKey)

	claims := auth.Claims{
		UserID:      identity.Owner.UserID,
		Email:       identity.Owner.Email,
		Role:        "api",
		IsSuperuser: false,
		Kind:        "api",
		Scopes:      identity.Scopes,
		TokenID:     identity.TokenID,
	}
	token, err := h.signer.SignAccess(claims)
	if err != nil {
		h.log.Error("access key exchange signing failed", "access_key_fingerprint", accessKeyFingerprint(in.AccessKey))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	fingerprint := accessKeyFingerprint(in.AccessKey)
	h.touchLastUsed(r, identity.TokenID, fingerprint)
	h.log.Info("access key exchanged", "access_key_fingerprint", fingerprint, "user_id", identity.Owner.UserID)
	writeJSON(w, http.StatusOK, exchangeResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int64(h.signer.AccessTTL() / time.Second),
	})
}

// reject records the failed exchange without ever putting the full AK or SK in
// the audit payload or response. The short fingerprint lets operators
// correlate repeated attempts without exposing the credential.
func (h *ExchangeHandler) reject(w http.ResponseWriter, r *http.Request, accessKey, reason string, err error) {
	fingerprint := accessKeyFingerprint(accessKey)
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionAccessKeyExchangeFailed,
		ResourceType: auditctx.ResourceAuth,
		ResourceID:   fingerprint,
		Status:       auditctx.StatusFailure,
		ErrorMessage: reason,
		Payload:      map[string]any{"access_key_fingerprint": fingerprint},
	})
	h.log.Warn("access key exchange failed", "access_key_fingerprint", fingerprint, "reason", reason)
	writeErr(w, err)
}

// touchLastUsed is best-effort: a slow or failing timestamp update must never
// fail an otherwise valid exchange. The token id comes from the authenticated
// identity, never from request input.
func (h *ExchangeHandler) touchLastUsed(r *http.Request, tokenID, fingerprint string) {
	if tokenID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), exchangeTouchWait)
	defer cancel()
	if err := h.tokens.TouchLastUsed(ctx, tokenID, time.Now()); err != nil {
		h.log.Warn("access key last-used update failed", "access_key_fingerprint", fingerprint, "error", err)
	}
}

// accessKeyFingerprint is a truncated SHA-256 of the presented access key. It
// is stable enough to correlate failures and too short to recover the key.
func accessKeyFingerprint(accessKey string) string {
	sum := sha256.Sum256([]byte(accessKey))
	return hex.EncodeToString(sum[:])[:12]
}
