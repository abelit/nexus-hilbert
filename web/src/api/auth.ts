import { request } from './client';

export type LoginPageStyle = 'ai_brain' | 'classic';
export type CaptchaMode = 'off' | 'after_fail' | 'always';
export type TotpMode = 'off' | 'all' | 'role';

export type LoginConfig = {
  login_page: LoginPageStyle;
  captcha_mode: CaptchaMode;
  totp_mode: TotpMode;
};

export type LoginResponse = {
  access_token?: string;
  refresh_token?: string;
  token_type?: string;
  expires_in?: number;
  role?: string;
  email?: string;
  user?: { email?: string; role?: string; id?: string };
  // Present instead of tokens when a second factor / forced enrolment is owed.
  totp_required?: boolean;
  totp_enrollment_required?: boolean;
  pending_ticket?: string;
  ttl?: number;
  recovery_codes?: string[];
};

export type SelfResponse = {
  email: string;
  role: string;
  id?: string;
};

export type CaptchaChallenge = {
  enabled: boolean;
  token?: string;
  background?: string;
  piece?: string;
  piece_x?: number;
  piece_y?: number;
  width?: number;
  height?: number;
  piece_size?: number;
  ttl?: number;
};

export type TotpMethod = 'totp' | 'recovery';

export type TotpEnrollBegin = {
  ticket?: string;
  secret: string;
  otpauth_url: string;
  issuer: string;
  account: string;
  digits: number;
  period: number;
  algorithm: string;
  ttl: number;
};

export type TotpStatus = {
  enabled: boolean;
  enforced: boolean;
  remaining_recovery_codes: number;
};

export function getLoginConfig() {
  return request<LoginConfig>('GET', '/auth/login-config', undefined, { noAuth: true });
}

export function login(email: string, password: string, captchaTicket?: string, tenantId?: string) {
  const body: Record<string, unknown> = { email, password };
  if (captchaTicket) body.captcha_ticket = captchaTicket;
  if (tenantId) body.tenant_id = tenantId;
  return request<LoginResponse>('POST', '/auth/login', body, { noAuth: true });
}

export function refresh(refreshToken: string) {
  return request<LoginResponse>('POST', '/auth/refresh', { refresh_token: refreshToken }, { noAuth: true });
}

export function getSelf() {
  return request<SelfResponse>('GET', '/auth/self');
}

// ---- captcha (public) ----

export function getCaptchaChallenge() {
  return request<CaptchaChallenge>('GET', '/auth/captcha/challenge', undefined, { noAuth: true });
}

export function verifyCaptcha(token: string, x: number) {
  return request<{ ticket: string; ttl: number }>(
    'POST',
    '/auth/captcha/verify',
    { captcha_token: token, captcha_x: x },
    { noAuth: true },
  );
}

// ---- TOTP login step (public, authenticated by pending_ticket) ----

export function verifyTotp(params: { ticket: string; code: string; method?: TotpMethod }) {
  return request<LoginResponse>(
    'POST',
    '/auth/totp/verify',
    { pending_ticket: params.ticket, code: params.code, method: params.method ?? 'totp' },
    { noAuth: true },
  );
}

export function beginTotpEnrollment(ticket: string) {
  return request<TotpEnrollBegin>(
    'POST',
    '/auth/totp/enroll',
    { pending_ticket: ticket },
    { noAuth: true },
  );
}

export function activateTotp(ticket: string, code: string) {
  return request<LoginResponse>(
    'POST',
    '/auth/totp/activate',
    { pending_ticket: ticket, code },
    { noAuth: true },
  );
}

// ---- TOTP self-service (signed in) ----

export function getTotpStatus() {
  return request<TotpStatus>('GET', '/auth/totp/status');
}

export function beginTotpSetup() {
  return request<TotpEnrollBegin>('POST', '/auth/totp/setup');
}

export function confirmTotpSetup(ticket: string, code: string) {
  return request<{ recovery_codes: string[] }>('POST', '/auth/totp/setup/confirm', { ticket, code });
}

export function disableTotp(password: string, code: string) {
  return request<{ status: string }>('POST', '/auth/totp/disable', { password, code });
}

export function regenerateRecoveryCodes(password: string, code: string) {
  return request<{ recovery_codes: string[] }>('POST', '/auth/totp/recovery-codes', { password, code });
}

// ---- admin ----

export function resetUserTotp(userId: number | string) {
  return request<{ status: string }>('POST', `/users/${encodeURIComponent(String(userId))}/totp/reset`);
}

export function unlockLockouts(body: { email?: string; ip?: string }) {
  return request<{ cleared: number }>('DELETE', '/auth/lockouts', body);
}
