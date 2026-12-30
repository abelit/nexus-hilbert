// Mirrors internal/pkg/loginpolicy: keys, defaults and option lists for the
// admin "Login & security" settings page. Keep in sync with the Go package.
export const AUTH_SETTINGS_CATEGORY = 'auth';

export const LOGIN_PAGE_OPTIONS = [
  { value: 'ai_brain', zh: 'AI Brain（默认）', en: 'AI Brain (default)' },
  { value: 'classic', zh: '经典模式', en: 'Classic' },
] as const;

export const CAPTCHA_MODE_OPTIONS = [
  { value: 'off', zh: '关闭', en: 'Off' },
  { value: 'after_fail', zh: '失败后触发', en: 'After failed attempts' },
  { value: 'always', zh: '始终要求', en: 'Always' },
] as const;

export const TOTP_MODE_OPTIONS = [
  { value: 'off', zh: '关闭（不强制，已绑定用户仍会验证）', en: 'Off (not enforced; enrolled users are still challenged)' },
  { value: 'all', zh: '全部用户强制绑定', en: 'All users must enrol' },
  { value: 'role', zh: '按角色强制绑定', en: 'Enforce for selected roles' },
] as const;

export const AUTH_ROLES = [
  { value: 'admin', zh: '管理员 (admin)', en: 'Admin' },
  { value: 'user', zh: '普通用户 (user)', en: 'User' },
  { value: 'viewer', zh: '只读用户 (viewer)', en: 'Viewer' },
] as const;

export type AuthSettings = {
  login_page: string;
  captcha_mode: string;
  captcha_fail_threshold: string;
  captcha_tolerance: string;
  captcha_ttl: string;
  captcha_piece_size: string;
  captcha_lockout_threshold: string;
  captcha_lockout_ttl: string;
  captcha_ip_fail_threshold: string;
  captcha_ip_lockout_ttl: string;
  captcha_user_fail_threshold: string;
  captcha_user_lockout_ttl: string;
  captcha_challenge_rate_limit: string;
  totp_mode: string;
  totp_enforced_roles: string;
  totp_issuer: string;
  totp_window: string;
  totp_pending_ttl: string;
  totp_max_tries: string;
  totp_recovery_code_count: string;
};

export const AUTH_SETTING_DEFAULTS: AuthSettings = {
  login_page: 'ai_brain',
  captcha_mode: 'off',
  captcha_fail_threshold: '3',
  captcha_tolerance: '6',
  captcha_ttl: '120',
  captcha_piece_size: '50',
  captcha_lockout_threshold: '10',
  captcha_lockout_ttl: '900',
  captcha_ip_fail_threshold: '50',
  captcha_ip_lockout_ttl: '300',
  captcha_user_fail_threshold: '30',
  captcha_user_lockout_ttl: '300',
  captcha_challenge_rate_limit: '60',
  totp_mode: 'off',
  totp_enforced_roles: '',
  totp_issuer: 'Nexus Hilbert',
  totp_window: '1',
  totp_pending_ttl: '120',
  totp_max_tries: '5',
  totp_recovery_code_count: '10',
};

export const AUTH_SETTING_KEYS = Object.keys(AUTH_SETTING_DEFAULTS) as (keyof AuthSettings)[];
