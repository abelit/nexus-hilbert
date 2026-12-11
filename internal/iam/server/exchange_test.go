package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/integrationtoken"
	bizuser "github.com/abelit/nexus-hilbert/internal/iam/biz/user"
	store "github.com/abelit/nexus-hilbert/internal/iam/data/integrationtoken"
	users "github.com/abelit/nexus-hilbert/internal/iam/data/user/sqlite"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	iamserver "github.com/abelit/nexus-hilbert/internal/iam/server"
	iamservice "github.com/abelit/nexus-hilbert/internal/iam/service"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/integrationauth"
)

const exchangeTestSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type exchangeFixture struct {
	ctx       context.Context
	db        *gorm.DB
	repo      *store.Store
	uc        *integrationtoken.Usecase
	signer    *auth.Signer
	user      *model.User
	handler   http.Handler
	lastEvent auditctx.Event
	hasEvent  bool
}

func newExchangeFixture(t *testing.T) *exchangeFixture {
	t.Helper()
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "exchange.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, store.Migrate(db))
	user := &model.User{Email: "admin@example.test", Role: model.RoleAdmin, Status: model.StatusActive}
	require.NoError(t, db.Create(user).Error)

	f := &exchangeFixture{
		ctx:    ctx,
		db:     db,
		repo:   store.New(db),
		uc:     integrationtoken.New(store.New(db), users.NewRepo(db), &auditRecorder{}),
		signer: auth.NewSigner(exchangeTestSecret, 15*time.Minute, time.Hour),
		user:   user,
	}
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestCtx := auditctx.WithSlot(r.Context())
			next.ServeHTTP(w, r.WithContext(requestCtx))
			f.lastEvent, f.hasEvent = auditctx.GetAuditEvent(requestCtx)
		})
	})
	iamserver.NewExchangeHandler(f.uc, f.signer).RegisterPublic(router)
	f.handler = router
	return f
}

func (f *exchangeFixture) doRaw(t *testing.T, raw string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/aksk/token", bytes.NewReader([]byte(raw)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func (f *exchangeFixture) do(t *testing.T, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	return f.doRaw(t, string(raw))
}

func (f *exchangeFixture) exchange(t *testing.T, accessKey, secretKey string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, map[string]any{"access_key": accessKey, "secret_key": secretKey})
}

// createKey mints a credential through the real usecase and returns the row's
// public id, the "ak_"-prefixed access key and the one-time secret.
func (f *exchangeFixture) createKey(t *testing.T, audience string, scopes []string) (string, string, string) {
	t.Helper()
	item, secret, err := f.uc.Create(f.ctx, f.user.ID, audience, integrationtoken.CreateInput{Name: "exchange fixture", Scopes: scopes})
	require.NoError(t, err)
	return item.PublicID, "ak_" + item.PublicID, secret
}

func TestExchangeSuccessRoundTripsClaimsAndTouchesLastUsed(t *testing.T) {
	f := newExchangeFixture(t)
	publicID, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"devices:read", "cmdb:read"})

	rec := f.exchange(t, accessKey, secret)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), secret)
	require.NotContains(t, rec.Body.String(), "secret_key")
	require.NotContains(t, rec.Body.String(), "secret_hash")

	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out, 3, "exchange response must only carry the access token: %v", out)
	require.NotContains(t, out, "refresh_token")
	require.Equal(t, "Bearer", out["token_type"])
	require.EqualValues(t, 900, out["expires_in"])

	token, _ := out["access_token"].(string)
	require.NotEmpty(t, token)
	require.False(t, f.hasEvent, "successful exchanges are logged, not audited as failures")

	claims, err := f.signer.Verify(token)
	require.NoError(t, err)
	require.Equal(t, "api", claims.Kind)
	require.Equal(t, "api", claims.Role)
	require.False(t, claims.IsSuperuser)
	require.Equal(t, f.user.ID, claims.UserID)
	require.Equal(t, f.user.Email, claims.Email)
	require.Equal(t, publicID, claims.TokenID)
	require.Equal(t, []string{"cmdb:read", "devices:read"}, claims.Scopes)

	row, err := f.repo.Get(f.ctx, publicID)
	require.NoError(t, err)
	require.NotNil(t, row.LastUsedAt, "successful exchange must update last_used_at")
	require.WithinDuration(t, time.Now(), *row.LastUsedAt, time.Minute)
}

func TestExchangeWrongSecretReturns401AndAuditsFingerprintOnly(t *testing.T) {
	f := newExchangeFixture(t)
	_, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})

	rec := f.exchange(t, accessKey, strings.Repeat("0", 64))
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), accessKey)
	require.NotContains(t, rec.Body.String(), secret)

	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
	require.Equal(t, auditctx.ResourceAuth, f.lastEvent.ResourceType)
	require.Equal(t, auditctx.StatusFailure, f.lastEvent.Status)
	require.NotEmpty(t, f.lastEvent.ResourceID)
	require.NotEqual(t, accessKey, f.lastEvent.ResourceID)
	payload, ok := f.lastEvent.Payload.(map[string]any)
	require.True(t, ok, "audit payload: %v", f.lastEvent.Payload)
	require.Len(t, payload, 1, "audit payload must only carry the short fingerprint: %v", payload)
	require.Contains(t, payload, "access_key_fingerprint")
	raw, err := json.Marshal(f.lastEvent)
	require.NoError(t, err)
	require.Contains(t, string(raw), "access_key_fingerprint")
	require.NotContains(t, string(raw), accessKey)
	require.NotContains(t, string(raw), secret)
}

func TestExchangeMissingOrUnknownCredentialsReturn401(t *testing.T) {
	f := newExchangeFixture(t)
	_, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})

	for name, body := range map[string]any{
		"empty body":    map[string]any{},
		"missing ak":    map[string]any{"secret_key": secret},
		"missing sk":    map[string]any{"access_key": accessKey},
		"unknown ak":    map[string]any{"access_key": "ak_does-not-exist", "secret_key": secret},
		"extra field":   map[string]any{"access_key": accessKey, "secret_key": secret, "extra": true},
		"no secret key": map[string]any{"access_key": accessKey},
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.NotContains(t, rec.Body.String(), secret)
			require.NotContains(t, rec.Body.String(), "refresh_token")
		})
	}

	t.Run("malformed json", func(t *testing.T) {
		rec := f.doRaw(t, `{"access_key":`)
		require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	})

	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
}

func TestExchangeExpiredKeyReturns401(t *testing.T) {
	f := newExchangeFixture(t)
	publicID, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})
	past := time.Now().Add(-time.Minute)
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", publicID).Update("expires_at", past).Error)

	rec := f.exchange(t, accessKey, secret)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
}

func TestExchangeRevokedKeyReturns401(t *testing.T) {
	f := newExchangeFixture(t)
	publicID, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", publicID).Update("revoked_at", time.Now()).Error)

	rec := f.exchange(t, accessKey, secret)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
}

func TestExchangeDisabledOwnerReturns401(t *testing.T) {
	f := newExchangeFixture(t)
	_, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})
	require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", f.user.ID).Update("status", model.StatusDisabled).Error)

	rec := f.exchange(t, accessKey, secret)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
}

func TestExchangeRejectsExternalMCPToken(t *testing.T) {
	f := newExchangeFixture(t)
	publicID, _, secret := f.createKey(t, integrationauth.Audience, []string{"devices:read"})

	// Present the MCP credential through the API exchange surface: the AK
	// prefix is stripped, the row resolves, and only the audience check can
	// reject it.
	rec := f.exchange(t, "ak_"+publicID, secret)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "access_token")
	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
}

func TestExchangeThrottlesRepeatedFailures(t *testing.T) {
	f := newExchangeFixture(t)
	_, accessKey, _ := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})

	wrong := strings.Repeat("0", 64)
	const akLimit = 6 // accessKeyThrottle AK window
	for i := 0; i < akLimit; i++ {
		rec := f.exchange(t, accessKey, wrong)
		require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	}
	rec := f.exchange(t, accessKey, wrong)
	require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
	require.True(t, f.hasEvent)
	require.Equal(t, auditctx.ActionAccessKeyExchangeFailed, f.lastEvent.Action)
}

// TestExchangeTokenCannotBeRefreshedIntoAdminSession is the regression test for
// the critical escalation path: a machine JWT carries the owner admin's user id,
// so the public refresh endpoint must never turn it into a full admin pair.
func TestExchangeTokenCannotBeRefreshedIntoAdminSession(t *testing.T) {
	f := newExchangeFixture(t)
	_, accessKey, secret := f.createKey(t, integrationauth.AudienceAPI, []string{"cmdb:read"})

	rec := f.exchange(t, accessKey, secret)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	machine, _ := out["access_token"].(string)
	require.NotEmpty(t, machine)

	userUC := bizuser.NewUsecase(users.NewRepo(f.db), f.signer, nil)
	pair, err := userUC.Refresh(f.ctx, machine)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	require.Nil(t, pair, "machine JWT must not yield a user token pair")

	// Handler-level assertion: POST /v1/auth/refresh returns 401 and leaks no
	// access or refresh token.
	handler := iamserver.NewHandler(iamservice.New(userUC, slog.Default()), slog.Default())
	router := chi.NewRouter()
	handler.RegisterPublic(router)
	body, err := json.Marshal(map[string]string{"refresh_token": machine})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	refreshRec := httptest.NewRecorder()
	router.ServeHTTP(refreshRec, req)
	require.Equal(t, http.StatusUnauthorized, refreshRec.Code, refreshRec.Body.String())
	require.NotContains(t, refreshRec.Body.String(), "access_token")
	require.NotContains(t, refreshRec.Body.String(), "refresh_token")
}
