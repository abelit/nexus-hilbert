package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/totp"
	userbiz "github.com/abelit/nexus-hilbert/internal/iam/biz/user"
	"github.com/abelit/nexus-hilbert/internal/iam/data/authstore"
	userstore "github.com/abelit/nexus-hilbert/internal/iam/data/user/sqlite"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	iamserver "github.com/abelit/nexus-hilbert/internal/iam/server"
	iamservice "github.com/abelit/nexus-hilbert/internal/iam/service"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
	"github.com/abelit/nexus-hilbert/internal/pkg/passwd"
)

type authFixture struct {
	t       *testing.T
	db      *gorm.DB
	repo    *authstore.Repo
	policy  loginpolicy.Config
	handler http.Handler
	admin   *model.User
	user    *model.User
}

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "auth.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, authstore.Migrate(db))

	hash, err := passwd.Hash("password123")
	require.NoError(t, err)
	admin := &model.User{Email: "admin@example.test", PassHash: hash, Role: model.RoleAdmin, IsSuperuser: true, Status: model.StatusActive}
	user := &model.User{Email: "user@example.test", PassHash: hash, Role: model.RoleUser, Status: model.StatusActive}
	require.NoError(t, db.Create(admin).Error)
	require.NoError(t, db.Create(user).Error)

	repo := authstore.NewRepo(db)
	signer := auth.NewSigner("test-secret", time.Minute, time.Hour)
	userRepo := userstore.NewRepo(db)
	userUC := userbiz.NewUsecase(userRepo, signer, slog.Default())
	capUC := captcha.NewUsecase(repo, nil)
	totpUC := totp.NewUsecase(repo, userRepo, capUC, totp.DeriveKey("test-secret"), nil)

	f := &authFixture{t: t, db: db, repo: repo, policy: loginpolicy.Default(), admin: admin, user: user}
	svc := iamservice.New(userUC, slog.Default())
	svc.SetLoginSecurity(func(context.Context) loginpolicy.Config { return f.policy }, capUC, totpUC)
	h := iamserver.NewHandler(svc, slog.Default())

	r := chi.NewRouter()
	h.RegisterPublic(r)
	r.Group(func(p chi.Router) {
		p.Use(auth.Middleware(signer))
		h.RegisterProtected(p)
	})
	f.handler = r
	return f
}

func (f *authFixture) do(method, path string, body any, token string) *httptest.ResponseRecorder {
	f.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(f.t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out
}

func (f *authFixture) login(email, password, ticket string) *httptest.ResponseRecorder {
	body := map[string]any{"email": email, "password": password}
	if ticket != "" {
		body["captcha_ticket"] = ticket
	}
	return f.do(http.MethodPost, "/v1/auth/login", body, "")
}

func (f *authFixture) loginToken(email string) string {
	f.t.Helper()
	rec := f.login(email, "password123", "")
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	out := decodeBody(f.t, rec)
	tok, _ := out["access_token"].(string)
	require.NotEmpty(f.t, tok)
	return tok
}

func (f *authFixture) solveCaptcha() string {
	f.t.Helper()
	rec := f.do(http.MethodGet, "/v1/auth/captcha/challenge", nil, "")
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	out := decodeBody(f.t, rec)
	require.Equal(f.t, true, out["enabled"])
	token, _ := out["token"].(string)
	require.NotEmpty(f.t, token)
	row, err := f.repo.GetChallenge(context.Background(), token)
	require.NoError(f.t, err)
	need := row.GapX - row.PieceX0
	rec = f.do(http.MethodPost, "/v1/auth/captcha/verify", map[string]any{
		"captcha_token": token,
		"captcha_x":     need,
	}, "")
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	ticket, _ := decodeBody(f.t, rec)["ticket"].(string)
	require.NotEmpty(f.t, ticket)
	return ticket
}

func TestLoginConfigAndCaptchaMode(t *testing.T) {
	f := newAuthFixture(t)
	rec := f.do(http.MethodGet, "/v1/auth/login-config", nil, "")
	require.Equal(t, http.StatusOK, rec.Code)
	out := decodeBody(t, rec)
	require.Equal(t, loginpolicy.LoginPageAiBrain, out["login_page"])
	require.Equal(t, loginpolicy.CaptchaModeOff, out["captcha_mode"])
	require.Equal(t, loginpolicy.TotpModeOff, out["totp_mode"])

	f.policy.LoginPage = loginpolicy.LoginPageClassic
	f.policy.CaptchaMode = loginpolicy.CaptchaModeAlways
	out = decodeBody(t, f.do(http.MethodGet, "/v1/auth/login-config", nil, ""))
	require.Equal(t, loginpolicy.LoginPageClassic, out["login_page"])
	require.Equal(t, loginpolicy.CaptchaModeAlways, out["captcha_mode"])

	out = decodeBody(t, f.do(http.MethodGet, "/v1/auth/captcha/mode", nil, ""))
	require.Equal(t, loginpolicy.CaptchaModeAlways, out["mode"])

	// mode=off challenge answers {enabled:false}.
	f.policy.CaptchaMode = loginpolicy.CaptchaModeOff
	out = decodeBody(t, f.do(http.MethodGet, "/v1/auth/captcha/challenge", nil, ""))
	require.Equal(t, false, out["enabled"])
}

func TestCaptchaAlwaysLoginFlow(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.CaptchaMode = loginpolicy.CaptchaModeAlways

	rec := f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "captcha_required", decodeBody(t, rec)["code"])

	ticket := f.solveCaptcha()
	rec = f.login(f.user.Email, "password123", ticket)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, decodeBody(t, rec)["access_token"])

	// The pass ticket is single-use.
	rec = f.login(f.user.Email, "password123", ticket)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "captcha_required", decodeBody(t, rec)["code"])
}

func TestCaptchaVerifyFailures(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.CaptchaMode = loginpolicy.CaptchaModeAlways
	out := decodeBody(t, f.do(http.MethodGet, "/v1/auth/captcha/challenge", nil, ""))
	token, _ := out["token"].(string)
	row, err := f.repo.GetChallenge(context.Background(), token)
	require.NoError(t, err)
	rec := f.do(http.MethodPost, "/v1/auth/captcha/verify", map[string]any{
		"captcha_token": token,
		"captcha_x":     row.GapX - row.PieceX0 + f.policy.CaptchaTolerance + 1,
	}, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "captcha_failed", decodeBody(t, rec)["code"])

	// Missing x is an invalid argument.
	rec = f.do(http.MethodPost, "/v1/auth/captcha/verify", map[string]any{"captcha_token": token}, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "invalid_argument", decodeBody(t, rec)["code"])
}

func TestLockoutAndAdminUnlock(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.LockoutThreshold = 2
	f.policy.UserFailThreshold = 100
	f.policy.IPFailThreshold = 100

	rec := f.login(f.user.Email, "wrong-password", "")
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Equal(t, "invalid_credentials", decodeBody(t, rec)["code"])

	rec = f.login(f.user.Email, "wrong-password", "")
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = f.login(f.user.Email, "wrong-password", "")
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	require.Equal(t, "locked_out", decodeBody(t, rec)["code"])

	// Even the correct password is refused while locked.
	rec = f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusTooManyRequests, rec.Code)

	token := f.loginToken(f.admin.Email)
	rec = f.do(http.MethodDelete, "/v1/auth/lockouts", map[string]any{"email": f.user.Email}, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.GreaterOrEqual(t, decodeBody(t, rec)["cleared"].(float64), float64(1))

	rec = f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestForcedTOTPEnrollmentAndVerify(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.TotpMode = loginpolicy.TotpModeAll

	rec := f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := decodeBody(t, rec)
	require.Equal(t, true, out["totp_enrollment_required"])
	ticket, _ := out["pending_ticket"].(string)
	require.NotEmpty(t, ticket)

	rec = f.do(http.MethodPost, "/v1/auth/totp/enroll", map[string]any{"pending_ticket": ticket}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	enroll := decodeBody(t, rec)
	secret, _ := enroll["secret"].(string)
	require.NotEmpty(t, secret)
	require.Contains(t, enroll["otpauth_url"], "otpauth://totp/")

	code, err := totp.CodeAt(secret, time.Now())
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/activate", map[string]any{"pending_ticket": ticket, "code": code}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	activated := decodeBody(t, rec)
	require.NotEmpty(t, activated["access_token"])
	codes, _ := activated["recovery_codes"].([]any)
	require.Len(t, codes, f.policy.TotpRecoveryCodeCount)

	// Next login now requires the second factor.
	rec = f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out = decodeBody(t, rec)
	require.Equal(t, true, out["totp_required"])
	require.Empty(t, out["access_token"])
	ticket, _ = out["pending_ticket"].(string)

	// Replaying the activation time step is rejected; the next step is accepted.
	rec = f.do(http.MethodPost, "/v1/auth/totp/verify", map[string]any{"pending_ticket": ticket, "code": code, "method": "totp"}, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "totp_invalid", decodeBody(t, rec)["code"])

	nextCode, err := totp.CodeAt(secret, time.Now().Add(30*time.Second))
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/verify", map[string]any{"pending_ticket": ticket, "code": nextCode, "method": "totp"}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, decodeBody(t, rec)["access_token"])

	// A recovery code completes a login exactly once.
	rec = f.login(f.user.Email, "password123", "")
	ticket, _ = decodeBody(t, rec)["pending_ticket"].(string)
	rec = f.do(http.MethodPost, "/v1/auth/totp/verify", map[string]any{"pending_ticket": ticket, "code": codes[0], "method": "recovery"}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, decodeBody(t, rec)["access_token"])

	rec = f.login(f.user.Email, "password123", "")
	ticket, _ = decodeBody(t, rec)["pending_ticket"].(string)
	rec = f.do(http.MethodPost, "/v1/auth/totp/verify", map[string]any{"pending_ticket": ticket, "code": codes[0], "method": "recovery"}, "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "recovery_code_invalid", decodeBody(t, rec)["code"])
}

func TestSelfServiceTOTPManagement(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.TotpWindow = 2
	token := f.loginToken(f.user.Email)

	out := decodeBody(t, f.do(http.MethodGet, "/v1/auth/totp/status", nil, token))
	require.Equal(t, false, out["enabled"])
	require.Equal(t, false, out["enforced"])

	rec := f.do(http.MethodPost, "/v1/auth/totp/setup", nil, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	setup := decodeBody(t, rec)
	setupTicket, _ := setup["ticket"].(string)
	secret, _ := setup["secret"].(string)
	require.NotEmpty(t, setupTicket)
	require.NotEmpty(t, secret)

	code0, err := totp.CodeAt(secret, time.Now())
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/setup/confirm", map[string]any{"ticket": setupTicket, "code": code0}, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, decodeBody(t, rec)["recovery_codes"], f.policy.TotpRecoveryCodeCount)

	// Regenerate requires the current password and a fresh TOTP code.
	code1, err := totp.CodeAt(secret, time.Now().Add(30*time.Second))
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/recovery-codes", map[string]any{"password": "wrong", "code": code1}, token)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "password_invalid", decodeBody(t, rec)["code"])
	rec = f.do(http.MethodPost, "/v1/auth/totp/recovery-codes", map[string]any{"password": "password123", "code": code1}, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, decodeBody(t, rec)["recovery_codes"], f.policy.TotpRecoveryCodeCount)

	// Enforced accounts cannot disable.
	f.policy.TotpMode = loginpolicy.TotpModeAll
	code2, err := totp.CodeAt(secret, time.Now().Add(60*time.Second))
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/disable", map[string]any{"password": "password123", "code": code2}, token)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, "totp_enforced", decodeBody(t, rec)["code"])

	f.policy.TotpMode = loginpolicy.TotpModeOff
	// The refused attempt above ran before code verification, so code2 is still fresh.
	rec = f.do(http.MethodPost, "/v1/auth/totp/disable", map[string]any{"password": "password123", "code": code2}, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	out = decodeBody(t, f.do(http.MethodGet, "/v1/auth/totp/status", nil, token))
	require.Equal(t, false, out["enabled"])
}

func TestAdminResetTOTP(t *testing.T) {
	f := newAuthFixture(t)
	f.policy.TotpMode = loginpolicy.TotpModeAll
	rec := f.login(f.user.Email, "password123", "")
	ticket, _ := decodeBody(t, rec)["pending_ticket"].(string)
	enroll := decodeBody(t, f.do(http.MethodPost, "/v1/auth/totp/enroll", map[string]any{"pending_ticket": ticket}, ""))
	secret, _ := enroll["secret"].(string)
	code, err := totp.CodeAt(secret, time.Now())
	require.NoError(t, err)
	rec = f.do(http.MethodPost, "/v1/auth/totp/activate", map[string]any{"pending_ticket": ticket, "code": code}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// A non-admin cannot reset.
	userToken := decodeBody(t, rec)["access_token"].(string)
	rec = f.do(http.MethodPost, "/v1/users/1/totp/reset", nil, userToken)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// Admin also passes the login page without forced enrolment in this test.
	f.policy.TotpMode = loginpolicy.TotpModeOff
	adminToken := f.loginToken(f.admin.Email)
	rec = f.do(http.MethodPost, "/v1/users/"+strconv.FormatUint(f.user.ID, 10)+"/totp/reset", nil, adminToken)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// After an admin reset the user can sign in with only their password.
	rec = f.login(f.user.Email, "password123", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, decodeBody(t, rec)["access_token"])
}
