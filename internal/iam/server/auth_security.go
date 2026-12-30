package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/totp"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

type authErr struct {
	status  int
	code    string
	message string
}

// authErrFor maps login-security errors to stable HTTP codes. Clients branch
// on `code`, never on the localized message.
func authErrFor(err error) authErr {
	switch {
	case errors.Is(err, captcha.ErrCaptchaRequired):
		return authErr{http.StatusBadRequest, "captcha_required", "captcha required"}
	case errors.Is(err, captcha.ErrCaptchaFailed):
		return authErr{http.StatusBadRequest, "captcha_failed", "captcha verification failed"}
	case errors.Is(err, captcha.ErrCaptchaExpired):
		return authErr{http.StatusBadRequest, "captcha_expired", "captcha expired"}
	case errors.Is(err, captcha.ErrChallengeRateLimited):
		return authErr{http.StatusTooManyRequests, "challenge_rate_limited", "too many captcha challenges"}
	case errors.Is(err, captcha.ErrLockedOut):
		return authErr{http.StatusTooManyRequests, "locked_out", "too many failed attempts"}
	case errors.Is(err, captcha.ErrUserLockedOut):
		return authErr{http.StatusTooManyRequests, "user_locked_out", "account temporarily locked"}
	case errors.Is(err, captcha.ErrIPLockedOut):
		return authErr{http.StatusTooManyRequests, "ip_locked_out", "source temporarily locked"}
	case errors.Is(err, totp.ErrInvalid):
		return authErr{http.StatusBadRequest, "totp_invalid", "invalid verification code"}
	case errors.Is(err, totp.ErrRecoveryInvalid):
		return authErr{http.StatusBadRequest, "recovery_code_invalid", "invalid recovery code"}
	case errors.Is(err, totp.ErrPendingExpired):
		return authErr{http.StatusBadRequest, "totp_pending_expired", "verification expired; sign in again"}
	case errors.Is(err, totp.ErrEnrollExpired):
		return authErr{http.StatusBadRequest, "totp_enroll_expired", "enrollment expired"}
	case errors.Is(err, totp.ErrAlreadyEnabled):
		return authErr{http.StatusBadRequest, "totp_already_enabled", "two-factor authentication is already enabled"}
	case errors.Is(err, totp.ErrNotEnabled):
		return authErr{http.StatusBadRequest, "totp_not_enabled", "two-factor authentication is not enabled"}
	case errors.Is(err, totp.ErrEnforced):
		return authErr{http.StatusForbidden, "totp_enforced", "two-factor authentication is required by policy"}
	case errors.Is(err, totp.ErrSecretUnreadable):
		return authErr{http.StatusInternalServerError, "totp_secret_unreadable", "two-factor secret is unavailable"}
	case errors.Is(err, totp.ErrInvalidPassword):
		return authErr{http.StatusBadRequest, "password_invalid", "invalid password"}
	case errors.Is(err, errs.ErrUnauthorized):
		return authErr{http.StatusUnauthorized, "invalid_credentials", "invalid email or password"}
	case errors.Is(err, errs.ErrForbidden):
		return authErr{http.StatusForbidden, "forbidden", "forbidden"}
	case errors.Is(err, errs.ErrNotFound):
		return authErr{http.StatusNotFound, "not_found", "not found"}
	case errors.Is(err, errs.ErrConflict):
		return authErr{http.StatusConflict, "conflict", "conflict"}
	case errors.Is(err, errs.ErrTooManyAttempts):
		return authErr{http.StatusTooManyRequests, "too_many_attempts", "too many attempts"}
	case errors.Is(err, errs.ErrInvalid):
		return authErr{http.StatusBadRequest, "invalid_argument", "invalid argument"}
	case errors.Is(err, errs.ErrNotWiredYet):
		return authErr{http.StatusNotImplemented, "not_wired_yet", "not enabled"}
	default:
		return authErr{http.StatusInternalServerError, "internal_error", "internal server error"}
	}
}

func writeAuthErr(w http.ResponseWriter, err error) {
	m := authErrFor(err)
	writeJSON(w, m.status, errorBody{Error: m.message, Code: m.code})
}

func (h *Handler) registerPublicAuthSecurity(r chi.Router) {
	r.Get("/v1/auth/login-config", h.loginConfig)
	r.Get("/v1/auth/captcha/mode", h.captchaMode)
	r.Get("/v1/auth/captcha/challenge", h.captchaChallenge)
	r.Post("/v1/auth/captcha/verify", h.captchaVerify)
	r.Post("/v1/auth/totp/verify", h.totpVerify)
	r.Post("/v1/auth/totp/enroll", h.totpEnroll)
	r.Post("/v1/auth/totp/activate", h.totpActivate)
}

func (h *Handler) registerProtectedAuthSecurity(r chi.Router) {
	r.Get("/v1/auth/totp/status", h.totpStatus)
	r.Post("/v1/auth/totp/setup", h.totpSetup)
	r.Post("/v1/auth/totp/setup/confirm", h.totpSetupConfirm)
	r.Post("/v1/auth/totp/disable", h.totpDisable)
	r.Post("/v1/auth/totp/recovery-codes", h.totpRegenerateRecovery)
	r.Delete("/v1/auth/lockouts", h.unlockLockouts)
	r.Post("/v1/users/{id}/totp/reset", h.resetUserTOTP)
}

// ---- public endpoints ----

func (h *Handler) loginConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.PublicLoginConfig(r.Context()))
}

func (h *Handler) captchaMode(w http.ResponseWriter, r *http.Request) {
	cfg := h.svc.LoginPolicy(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"mode": cfg.CaptchaMode})
}

func (h *Handler) captchaChallenge(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CaptchaChallenge(r.Context(), captcha.ClientIP(r))
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type captchaVerifyReq struct {
	CaptchaToken string `json:"captcha_token"`
	CaptchaX     *int   `json:"captcha_x"`
}

func (h *Handler) captchaVerify(w http.ResponseWriter, r *http.Request) {
	var in captchaVerifyReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	if in.CaptchaX == nil {
		writeAuthErr(w, errs.ErrInvalid)
		return
	}
	ticket, ttl, err := h.svc.CaptchaVerify(r.Context(), captcha.ClientIP(r), in.CaptchaToken, *in.CaptchaX)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "ttl": ttl})
}

type totpVerifyReq struct {
	PendingTicket string `json:"pending_ticket"`
	Code          string `json:"code"`
	Method        string `json:"method"`
}

func (h *Handler) totpVerify(w http.ResponseWriter, r *http.Request) {
	var in totpVerifyReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	pair, err := h.svc.VerifyTOTP(r.Context(), in.PendingTicket, captcha.ClientIP(r), in.Code, in.Method)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, loginResp{
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
		ExpiresIn:    pair.ExpiresIn,
		Role:         pair.Role,
	})
}

type totpEnrollReq struct {
	PendingTicket string `json:"pending_ticket"`
}

func (h *Handler) totpEnroll(w http.ResponseWriter, r *http.Request) {
	var in totpEnrollReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	out, err := h.svc.BeginLoginEnroll(r.Context(), in.PendingTicket, captcha.ClientIP(r))
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type totpActivateReq struct {
	PendingTicket string `json:"pending_ticket"`
	Code          string `json:"code"`
}

func (h *Handler) totpActivate(w http.ResponseWriter, r *http.Request) {
	var in totpActivateReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	pair, codes, err := h.svc.ActivateLoginEnroll(r.Context(), in.PendingTicket, captcha.ClientIP(r), in.Code)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, loginResp{
		AccessToken:   pair.AccessToken,
		RefreshToken:  pair.RefreshToken,
		ExpiresIn:     pair.ExpiresIn,
		Role:          pair.Role,
		RecoveryCodes: codes,
	})
}

// ---- authenticated self-service endpoints ----

func (h *Handler) currentAuthUser(w http.ResponseWriter, r *http.Request) (*model.User, bool) {
	t, ok := tenantctx.From(r.Context())
	if !ok {
		writeAuthErr(w, errs.ErrUnauthorized)
		return nil, false
	}
	u, err := h.svc.GetByIDForAuth(r.Context(), t.UserID)
	if err != nil {
		writeAuthErr(w, err)
		return nil, false
	}
	return u, true
}

func (h *Handler) totpStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := h.currentAuthUser(w, r)
	if !ok {
		return
	}
	st, err := h.svc.TOTPStatus(r.Context(), u)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *Handler) totpSetup(w http.ResponseWriter, r *http.Request) {
	u, ok := h.currentAuthUser(w, r)
	if !ok {
		return
	}
	out, err := h.svc.BeginTOTPSetup(r.Context(), u, captcha.ClientIP(r))
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type totpSetupConfirmReq struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

func (h *Handler) totpSetupConfirm(w http.ResponseWriter, r *http.Request) {
	u, ok := h.currentAuthUser(w, r)
	if !ok {
		return
	}
	var in totpSetupConfirmReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	codes, err := h.svc.ConfirmTOTPSetup(r.Context(), u, captcha.ClientIP(r), in.Ticket, in.Code)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionUserUpdate,
		ResourceType: auditctx.ResourceUser,
		ResourceID:   strconv.FormatUint(u.ID, 10),
		Status:       auditctx.StatusSuccess,
		Payload:      map[string]any{"field": "totp", "enabled": true},
	})
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

type totpCodeReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (h *Handler) totpDisable(w http.ResponseWriter, r *http.Request) {
	u, ok := h.currentAuthUser(w, r)
	if !ok {
		return
	}
	var in totpCodeReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	if err := h.svc.DisableTOTP(r.Context(), u, captcha.ClientIP(r), in.Password, in.Code); err != nil {
		writeAuthErr(w, err)
		return
	}
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionUserUpdate,
		ResourceType: auditctx.ResourceUser,
		ResourceID:   strconv.FormatUint(u.ID, 10),
		Status:       auditctx.StatusSuccess,
		Payload:      map[string]any{"field": "totp", "enabled": false},
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) totpRegenerateRecovery(w http.ResponseWriter, r *http.Request) {
	u, ok := h.currentAuthUser(w, r)
	if !ok {
		return
	}
	var in totpCodeReq
	if err := decode(r, &in); err != nil {
		writeAuthErr(w, err)
		return
	}
	codes, err := h.svc.RegenerateRecoveryCodes(r.Context(), u, captcha.ClientIP(r), in.Password, in.Code)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionUserUpdate,
		ResourceType: auditctx.ResourceUser,
		ResourceID:   strconv.FormatUint(u.ID, 10),
		Status:       auditctx.StatusSuccess,
		Payload:      map[string]any{"field": "totp_recovery_codes", "regenerated": true},
	})
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

type unlockReq struct {
	Email string `json:"email"`
	IP    string `json:"ip"`
}

func (h *Handler) unlockLockouts(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var in unlockReq
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	if in.Email == "" {
		in.Email = r.URL.Query().Get("email")
	}
	if in.IP == "" {
		in.IP = r.URL.Query().Get("ip")
	}
	if in.Email == "" && in.IP == "" {
		writeAuthErr(w, errs.ErrInvalid)
		return
	}
	cleared, err := h.svc.Unlock(r.Context(), in.Email, in.IP)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionUserUpdate,
		ResourceType: auditctx.ResourceUser,
		ResourceID:   in.Email,
		Status:       auditctx.StatusSuccess,
		Payload:      map[string]any{"field": "login_lockout_unlock", "ip": in.IP, "cleared": cleared},
	})
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cleared})
}

func (h *Handler) resetUserTOTP(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	id, err := parseID(r)
	if err != nil {
		writeAuthErr(w, err)
		return
	}
	if err := h.svc.ResetUserTOTP(r.Context(), id); err != nil {
		writeAuthErr(w, err)
		return
	}
	auditctx.SetAuditEvent(r, auditctx.Event{
		Action:       auditctx.ActionUserUpdate,
		ResourceType: auditctx.ResourceUser,
		ResourceID:   strconv.FormatUint(id, 10),
		Status:       auditctx.StatusSuccess,
		Payload:      map[string]any{"field": "totp", "reset": true},
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}
