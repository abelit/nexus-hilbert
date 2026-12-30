import { useCallback, useEffect, useState } from 'react';
import { KeyRound, Loader2, ShieldCheck, Unlock } from 'lucide-react';
import { deleteSetting, listSettings, setSetting } from '@/api/settings';
import { unlockLockouts } from '@/api/auth';
import { Button, Card, Checkbox, Input, Label, Radio, Select } from '@/components/ui';
import {
  AUTH_ROLES,
  AUTH_SETTINGS_CATEGORY,
  AUTH_SETTING_DEFAULTS,
  AUTH_SETTING_KEYS,
  CAPTCHA_MODE_OPTIONS,
  LOGIN_PAGE_OPTIONS,
  TOTP_MODE_OPTIONS,
  type AuthSettings,
} from '@/lib/loginPolicy';
import { useI18n } from '@/i18n/locale';
import { useAssistantPage } from '@/lib/assistantPage';

type NumericKey = {
  key: keyof AuthSettings;
  zh: string;
  en: string;
  suffixZh?: string;
  suffixEn?: string;
};

const CAPTCHA_NUMBERS: NumericKey[] = [
  { key: 'captcha_fail_threshold', zh: '失败触发阈值', en: 'Failures before captcha' },
  { key: 'captcha_tolerance', zh: '拼图容差 (px)', en: 'Puzzle tolerance (px)' },
  { key: 'captcha_ttl', zh: '题目/票据有效期 (秒)', en: 'Challenge/ticket TTL (s)' },
  { key: 'captcha_piece_size', zh: '拼图块边长 (px)', en: 'Piece size (px)' },
  { key: 'captcha_lockout_threshold', zh: '来源+账号锁定阈值', en: 'IP+account lockout threshold' },
  { key: 'captcha_lockout_ttl', zh: '来源+账号锁定时长 (秒)', en: 'IP+account lockout TTL (s)' },
  { key: 'captcha_ip_fail_threshold', zh: '来源聚合阈值', en: 'IP aggregate threshold' },
  { key: 'captcha_ip_lockout_ttl', zh: '来源锁定时长 (秒)', en: 'IP lockout TTL (s)' },
  { key: 'captcha_user_fail_threshold', zh: '账号聚合阈值', en: 'Account aggregate threshold' },
  { key: 'captcha_user_lockout_ttl', zh: '账号锁定时长 (秒)', en: 'Account lockout TTL (s)' },
  { key: 'captcha_challenge_rate_limit', zh: '每 IP 每分钟出题上限', en: 'Challenges per IP per minute' },
];

const TOTP_NUMBERS: NumericKey[] = [
  { key: 'totp_window', zh: '容错步数 (±)', en: 'Window (± steps)' },
  { key: 'totp_pending_ttl', zh: '待验证票据 TTL (秒)', en: 'Pending ticket TTL (s)' },
  { key: 'totp_max_tries', zh: '单票据尝试上限', en: 'Max tries per ticket' },
  { key: 'totp_recovery_code_count', zh: '恢复码枚数', en: 'Recovery codes' },
];

export default function SettingsLoginSecurity() {
  const { tr } = useI18n();
  const [settings, setSettings] = useState<AuthSettings>({ ...AUTH_SETTING_DEFAULTS });
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [unlockEmail, setUnlockEmail] = useState('');
  const [unlockIp, setUnlockIp] = useState('');
  const [unlockPending, setUnlockPending] = useState(false);
  const [unlockNotice, setUnlockNotice] = useState('');
  const [unlockError, setUnlockError] = useState('');

  useAssistantPage('登录与安全', 'Login & security', {
    login_page: settings.login_page,
    captcha_mode: settings.captcha_mode,
    totp_mode: settings.totp_mode,
  });

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await listSettings(AUTH_SETTINGS_CATEGORY);
      const next: AuthSettings = { ...AUTH_SETTING_DEFAULTS };
      for (const item of res.items) {
        if (item.key in next) {
          (next as Record<string, string>)[item.key] = item.value;
        }
      }
      setSettings(next);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void load(); }, [load]);

  function update<K extends keyof AuthSettings>(key: K, value: AuthSettings[K]) {
    setSettings((prev) => ({ ...prev, [key]: value }));
    setNotice('');
  }

  function toggleRole(role: string, checked: boolean) {
    const roles = settings.totp_enforced_roles.split(/[,\s]+/).map((r) => r.trim()).filter(Boolean);
    const next = checked ? Array.from(new Set([...roles, role])) : roles.filter((r) => r !== role);
    update('totp_enforced_roles', next.join(','));
  }

  async function save() {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      for (const key of AUTH_SETTING_KEYS) {
        await setSetting(AUTH_SETTINGS_CATEGORY, key, settings[key], false);
      }
      setNotice(tr('已保存', 'Saved'));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  async function resetDefaults() {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      for (const key of AUTH_SETTING_KEYS) {
        try { await deleteSetting(AUTH_SETTINGS_CATEGORY, key); } catch { /* row absent */ }
      }
      setSettings({ ...AUTH_SETTING_DEFAULTS });
      setNotice(tr('已恢复默认值', 'Defaults restored'));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  async function onUnlock() {
    const email = unlockEmail.trim();
    const ip = unlockIp.trim();
    if (!email && !ip) {
      setUnlockError(tr('请输入邮箱或 IP', 'Enter an email or IP'));
      setUnlockNotice('');
      return;
    }
    setUnlockPending(true);
    setUnlockError('');
    setUnlockNotice('');
    try {
      const res = await unlockLockouts({
        ...(email ? { email } : {}),
        ...(ip ? { ip } : {}),
      });
      setUnlockNotice(tr(`已清除 ${res.cleared} 条锁定记录`, `Cleared ${res.cleared} lockout entries`));
    } catch (err) {
      setUnlockError(err instanceof Error ? err.message : String(err));
    } finally {
      setUnlockPending(false);
    }
  }

  const enabledRoles = settings.totp_enforced_roles.split(/[,\s]+/).map((r) => r.trim()).filter(Boolean);

  if (loading) {
    return (
      <Card className="flex items-center gap-2 p-5 text-xs text-zinc-500" role="status">
        <Loader2 size={14} className="animate-spin" />
        {tr('加载中…', 'Loading…')}
      </Card>
    );
  }

  return (
    <div className="space-y-4">
      {error && (
        <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          {error}
        </div>
      )}
      {notice && (
        <div role="status" className="rounded-lg border border-emerald-500/20 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300">
          {notice}
        </div>
      )}

      {/* Login page style */}
      <Card className="p-5">
        <div className="mb-3 flex items-center gap-2">
          <ShieldCheck size={14} className="text-zinc-400" />
          <h2 className="text-sm font-medium text-zinc-100">{tr('登录页风格', 'Login page style')}</h2>
        </div>
        <p className="mb-3 text-xs text-zinc-500">
          {tr('全局生效；经典模式保留原登录页外观，AI Brain 使用动态运维场景。', 'Applies globally. Classic keeps the original login page; AI Brain uses the animated ops scene.')}
        </p>
        <div className="grid gap-2 sm:grid-cols-2">
          {LOGIN_PAGE_OPTIONS.map((opt) => (
            <label
              key={opt.value}
              className="flex cursor-pointer items-center gap-3 rounded-lg border border-zinc-800 bg-zinc-950/40 px-3 py-2.5 text-xs text-zinc-200 has-[:checked]:border-accent/60 has-[:checked]:bg-accent/10"
            >
              <Radio
                name="login_page"
                value={opt.value}
                checked={settings.login_page === opt.value}
                onChange={() => update('login_page', opt.value)}
              />
              <span>{tr(opt.zh, opt.en)}</span>
            </label>
          ))}
        </div>
      </Card>

      {/* Captcha */}
      <Card className="p-5">
        <div className="mb-3 flex items-center gap-2">
          <KeyRound size={14} className="text-zinc-400" />
          <h2 className="text-sm font-medium text-zinc-100">{tr('滑块验证码', 'Slider captcha')}</h2>
        </div>
        <p className="mb-4 rounded-lg border border-amber-500/20 bg-amber-500/10 px-3 py-2 text-[11px] leading-relaxed text-amber-200">
          {tr(
            '失败锁定与验证码模式无关，始终生效。验证码是交互门槛，防暴力破解的主防线是失败锁定与限流。',
            'Failed-attempt lockout is always active regardless of the captcha mode. The captcha is a UX threshold; lockout and rate limiting are the real brute-force defence.',
          )}
        </p>
        <div className="grid gap-4">
          <div>
            <Label htmlFor="captcha-mode" className="mb-1 block text-xs text-zinc-400">
              {tr('触发模式', 'Mode')}
            </Label>
            <Select
              id="captcha-mode"
              label={tr('触发模式', 'Mode')}
              value={settings.captcha_mode}
              onValueChange={(v) => update('captcha_mode', v)}
              options={CAPTCHA_MODE_OPTIONS.map((o) => ({ value: o.value, label: tr(o.zh, o.en) }))}
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            {CAPTCHA_NUMBERS.map((item) => (
              <div key={item.key}>
                <Label htmlFor={item.key} className="mb-1 block text-xs text-zinc-400">
                  {tr(item.zh, item.en)}
                </Label>
                <Input
                  id={item.key}
                  inputMode="numeric"
                  value={settings[item.key]}
                  onChange={(e) => update(item.key, e.target.value)}
                  className="w-full"
                />
              </div>
            ))}
          </div>
          <div className="rounded-lg border border-zinc-800 bg-zinc-950/40 p-3">
            <div className="mb-2 flex items-center gap-2 text-xs font-medium text-zinc-200">
              <Unlock size={13} />
              {tr('解除失败锁定', 'Unlock failed attempts')}
            </div>
            <div className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]">
              <Input
                aria-label={tr('邮箱', 'Email')}
                placeholder={tr('邮箱（可选）', 'Email (optional)')}
                value={unlockEmail}
                onChange={(e) => setUnlockEmail(e.target.value)}
              />
              <Input
                aria-label={tr('IP', 'IP')}
                placeholder={tr('IP（可选）', 'IP (optional)')}
                value={unlockIp}
                onChange={(e) => setUnlockIp(e.target.value)}
              />
              <Button variant="outline" onClick={() => void onUnlock()} disabled={unlockPending}>
                {unlockPending && <Loader2 size={12} className="mr-1 animate-spin" />}
                {tr('解除锁定', 'Unlock')}
              </Button>
            </div>
            {unlockError && <p role="alert" className="mt-2 text-xs text-red-400">{unlockError}</p>}
            {unlockNotice && <p role="status" className="mt-2 text-xs text-emerald-400">{unlockNotice}</p>}
          </div>
        </div>
      </Card>

      {/* TOTP */}
      <Card className="p-5">
        <div className="mb-3 flex items-center gap-2">
          <ShieldCheck size={14} className="text-zinc-400" />
          <h2 className="text-sm font-medium text-zinc-100">{tr('双因子认证（TOTP）', 'Two-factor authentication (TOTP)')}</h2>
        </div>
        <div className="grid gap-4">
          <div>
            <Label htmlFor="totp-mode" className="mb-1 block text-xs text-zinc-400">
              {tr('强制策略', 'Enforcement')}
            </Label>
            <Select
              id="totp-mode"
              label={tr('强制策略', 'Enforcement')}
              value={settings.totp_mode}
              onValueChange={(v) => update('totp_mode', v)}
              options={TOTP_MODE_OPTIONS.map((o) => ({ value: o.value, label: tr(o.zh, o.en) }))}
            />
          </div>
          {settings.totp_mode === 'role' && (
            <div>
              <div className="mb-1 text-xs text-zinc-400">{tr('强制绑定的角色', 'Enforced roles')}</div>
              <div className="flex flex-wrap gap-3">
                {AUTH_ROLES.map((role) => (
                  <label key={role.value} className="flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
                    <Checkbox
                      checked={enabledRoles.includes(role.value)}
                      onCheckedChange={(v) => toggleRole(role.value, Boolean(v))}
                      aria-label={tr(role.zh, role.en)}
                    />
                    {tr(role.zh, role.en)}
                  </label>
                ))}
              </div>
              <p className="mt-2 text-[11px] text-zinc-500">
                {tr('未选择任何角色时不会强制绑定；已绑定用户在任何模式下登录都需要验证码。', 'Selecting no roles enforces nothing; already-enrolled users are always challenged in any mode.')}
              </p>
            </div>
          )}
          <div>
            <Label htmlFor="totp_issuer" className="mb-1 block text-xs text-zinc-400">
              {tr('认证器显示名称（Issuer）', 'Authenticator issuer')}
            </Label>
            <Input
              id="totp_issuer"
              value={settings.totp_issuer}
              onChange={(e) => update('totp_issuer', e.target.value)}
              className="w-full"
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            {TOTP_NUMBERS.map((item) => (
              <div key={item.key}>
                <Label htmlFor={item.key} className="mb-1 block text-xs text-zinc-400">
                  {tr(item.zh, item.en)}
                </Label>
                <Input
                  id={item.key}
                  inputMode="numeric"
                  value={settings[item.key]}
                  onChange={(e) => update(item.key, e.target.value)}
                  className="w-full"
                />
              </div>
            ))}
          </div>
        </div>
      </Card>

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Button variant="outline" onClick={() => void resetDefaults()} disabled={saving}>
          {tr('恢复默认', 'Restore defaults')}
        </Button>
        <Button variant="primary" onClick={() => void save()} disabled={saving}>
          {saving && <Loader2 size={13} className="mr-1 animate-spin" />}
          {tr('保存', 'Save')}
        </Button>
      </div>
    </div>
  );
}
