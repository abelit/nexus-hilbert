import { useCallback, useEffect, useState } from 'react';
import QRCode from 'qrcode';
import { Check, Copy, Loader2, ShieldCheck } from 'lucide-react';
import {
  beginTotpSetup,
  confirmTotpSetup,
  disableTotp,
  getTotpStatus,
  regenerateRecoveryCodes,
  type TotpEnrollBegin,
  type TotpStatus,
} from '@/api/auth';
import { ApiError } from '@/api/client';
import { Button, Card, Input, Label, PageHeader } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { useAssistantPage } from '@/lib/assistantPage';
import { RecoveryCodesPanel } from './login/RecoveryCodesPanel';

function errorText(err: unknown, tr: (zh: string, en: string) => string): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'password_invalid':
        return tr('当前密码错误', 'Current password is incorrect');
      case 'totp_invalid':
        return tr('验证码错误', 'Invalid verification code');
      case 'recovery_code_invalid':
        return tr('恢复码无效或已使用', 'Invalid or already-used recovery code');
      case 'totp_enforced':
        return tr('管理员已强制要求两步验证，无法关闭', 'Two-factor authentication is required by policy and cannot be disabled');
      case 'totp_already_enabled':
        return tr('两步验证已经启用', 'Two-factor authentication is already enabled');
      case 'totp_not_enabled':
        return tr('两步验证尚未启用', 'Two-factor authentication is not enabled');
      case 'totp_enroll_expired':
      case 'totp_pending_expired':
        return tr('绑定已过期，请重新开始', 'Enrolment expired; please start again');
      case 'locked_out':
      case 'user_locked_out':
      case 'ip_locked_out':
        return tr('尝试次数过多，请稍后再试', 'Too many attempts; please try again later');
    }
  }
  return err instanceof Error ? err.message : tr('操作失败，请重试', 'Operation failed; please try again');
}

export default function AccountSecurity() {
  const { tr } = useI18n();
  const [status, setStatus] = useState<TotpStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  // Enrollment state
  const [setup, setSetup] = useState<TotpEnrollBegin | null>(null);
  const [qr, setQr] = useState('');
  const [setupCode, setSetupCode] = useState('');
  const [setupPending, setSetupPending] = useState(false);
  const [setupError, setSetupError] = useState('');
  const [copiedSecret, setCopiedSecret] = useState(false);

  // One-time recovery code display (after setup or regenerate)
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);

  // Regenerate / disable forms
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [actionPending, setActionPending] = useState(false);
  const [actionError, setActionError] = useState('');

  useAssistantPage('账号安全', 'Account security', {
    enabled: status?.enabled,
    enforced: status?.enforced,
  });

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      setStatus(await getTotpStatus());
    } catch (err) {
      setError(errorText(err, tr));
    } finally {
      setLoading(false);
    }
  }, [tr]);

  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    if (!setup) { setQr(''); return; }
    let cancelled = false;
    QRCode.toDataURL(setup.otpauth_url, { width: 180, margin: 1 })
      .then((url) => { if (!cancelled) setQr(url); })
      .catch(() => { if (!cancelled) setQr(''); });
    return () => { cancelled = true; };
  }, [setup]);

  async function startSetup() {
    setSetupError('');
    setError('');
    setNotice('');
    try {
      const res = await beginTotpSetup();
      setSetup(res);
      setSetupCode('');
    } catch (err) {
      setSetupError(errorText(err, tr));
    }
  }

  async function copySecret() {
    if (!setup) return;
    try {
      await navigator.clipboard.writeText(setup.secret);
      setCopiedSecret(true);
      window.setTimeout(() => setCopiedSecret(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  }

  async function confirmSetup() {
    if (!setup?.ticket) return;
    if (!/^\d{6}$/.test(setupCode)) {
      setSetupError(tr('请输入 6 位验证码', 'Enter the 6-digit code'));
      return;
    }
    setSetupPending(true);
    setSetupError('');
    try {
      const res = await confirmTotpSetup(setup.ticket, setupCode);
      setSetup(null);
      setRecoveryCodes(res.recovery_codes);
      setNotice(tr('两步验证已启用', 'Two-factor authentication enabled'));
      await load();
    } catch (err) {
      setSetupError(errorText(err, tr));
    } finally {
      setSetupPending(false);
    }
  }

  async function regenerate() {
    if (!password || !code) {
      setActionError(tr('请输入当前密码和验证码', 'Enter your current password and a verification code'));
      return;
    }
    setActionPending(true);
    setActionError('');
    setNotice('');
    try {
      const res = await regenerateRecoveryCodes(password, code);
      setRecoveryCodes(res.recovery_codes);
      setPassword('');
      setCode('');
      setNotice(tr('恢复码已重新生成', 'Recovery codes regenerated'));
    } catch (err) {
      setActionError(errorText(err, tr));
    } finally {
      setActionPending(false);
    }
  }

  async function disable() {
    if (!password || !code) {
      setActionError(tr('请输入当前密码和验证码', 'Enter your current password and a verification code'));
      return;
    }
    setActionPending(true);
    setActionError('');
    setNotice('');
    try {
      await disableTotp(password, code);
      setPassword('');
      setCode('');
      setNotice(tr('两步验证已关闭', 'Two-factor authentication disabled'));
      await load();
    } catch (err) {
      setActionError(errorText(err, tr));
    } finally {
      setActionPending(false);
    }
  }

  return (
    <main className="anim-fade flex flex-1 flex-col overflow-y-auto">
      <PageHeader
        title={tr('账号安全', 'Account security')}
        subtitle={tr('管理你的登录双因子认证（TOTP 认证器）', 'Manage two-factor authentication (TOTP authenticator) for your account')}
      />
      <div className="mx-auto w-full max-w-3xl space-y-4 px-6 py-6">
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

        {recoveryCodes && (
          <Card className="p-5">
            <h2 className="mb-3 text-sm font-medium text-zinc-100">{tr('恢复码', 'Recovery codes')}</h2>
            <RecoveryCodesPanel
              codes={recoveryCodes}
              onConfirmed={() => setRecoveryCodes(null)}
              confirmLabel={tr('我已保存，关闭', 'Saved — close')}
            />
          </Card>
        )}

        {loading ? (
          <Card className="flex items-center gap-2 p-5 text-xs text-zinc-500" role="status">
            <Loader2 size={14} className="animate-spin" />
            {tr('加载中…', 'Loading…')}
          </Card>
        ) : status ? (
          <>
            <Card className="p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2 text-sm font-medium text-zinc-100">
                    <ShieldCheck size={15} className={status.enabled ? 'text-emerald-400' : 'text-zinc-500'} />
                    {tr('两步验证', 'Two-step verification')}
                    <span className={status.enabled ? 'text-emerald-400' : 'text-zinc-500'}>
                      {status.enabled ? tr('已启用', 'Enabled') : tr('未启用', 'Disabled')}
                    </span>
                  </div>
                  <p className="mt-2 text-xs leading-relaxed text-zinc-500">
                    {status.enforced
                      ? tr('管理员已要求此账号必须启用两步验证。', 'Your administrator requires two-factor authentication for this account.')
                      : tr('启用后，登录时除密码外还需要输入认证器 App 生成的 6 位验证码。', 'When enabled, sign-in also requires the 6-digit code from your authenticator app.')}
                  </p>
                  {status.enabled && (
                    <p className="mt-1 text-xs text-zinc-500">
                      {tr('剩余恢复码', 'Remaining recovery codes')}: <span className="text-zinc-200">{status.remaining_recovery_codes}</span>
                    </p>
                  )}
                </div>
                {!status.enabled && !setup && (
                  <Button variant="primary" onClick={() => void startSetup()}>
                    {tr('启用两步验证', 'Enable two-step verification')}
                  </Button>
                )}
              </div>

              {setup && (
                <div className="mt-4 space-y-3 border-t border-zinc-800 pt-4">
                  <p className="text-xs leading-relaxed text-zinc-400">
                    {tr(
                      '使用认证器 App 扫描二维码，然后输入生成的 6 位验证码完成绑定。',
                      'Scan the QR code with an authenticator app, then enter its 6-digit code to finish.',
                    )}
                  </p>
                  <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
                    {qr ? (
                      <img src={qr} width={160} height={160} alt={tr('两步验证二维码', 'Two-factor QR code')} className="rounded-md bg-white p-1" />
                    ) : (
                      <div className="flex h-40 w-40 items-center justify-center rounded-md border border-zinc-800 text-[11px] text-zinc-500">
                        {tr('二维码生成中…', 'Generating QR…')}
                      </div>
                    )}
                    <div className="min-w-0 flex-1 space-y-2 text-xs">
                      <div className="text-zinc-500">{tr('无法扫码时手动输入密钥', 'Or enter this key manually')}</div>
                      <div className="flex items-center gap-2">
                        <code className="min-w-0 flex-1 break-all rounded-md border border-zinc-800 bg-zinc-950 px-2 py-1.5 font-mono text-[11px] text-zinc-200">
                          {setup.secret}
                        </code>
                        <Button variant="outline" size="sm" onClick={() => void copySecret()} aria-label={tr('复制密钥', 'Copy secret')}>
                          {copiedSecret ? <Check size={12} /> : <Copy size={12} />}
                        </Button>
                      </div>
                      <div className="text-zinc-500">
                        {tr('账号', 'Account')}: <span className="text-zinc-300">{setup.account}</span>
                      </div>
                    </div>
                  </div>
                  <div>
                    <Label htmlFor="account-setup-code" className="mb-1 block text-xs text-zinc-400">
                      {tr('验证码', 'Verification code')}
                    </Label>
                    <Input
                      id="account-setup-code"
                      autoComplete="one-time-code"
                      inputMode="numeric"
                      maxLength={6}
                      value={setupCode}
                      onChange={(e) => setSetupCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                      placeholder="123456"
                      className="w-full text-center font-mono tracking-[0.4em] sm:w-56"
                    />
                  </div>
                  {setupError && <p role="alert" className="text-xs text-red-400">{setupError}</p>}
                  <div className="flex gap-2">
                    <Button variant="primary" onClick={() => void confirmSetup()} disabled={setupPending || setupCode.length !== 6}>
                      {setupPending && <Loader2 size={13} className="mr-1 animate-spin" />}
                      {tr('确认绑定', 'Confirm enrolment')}
                    </Button>
                    <Button variant="outline" onClick={() => setSetup(null)} disabled={setupPending}>
                      {tr('取消', 'Cancel')}
                    </Button>
                  </div>
                </div>
              )}
            </Card>

            {status.enabled && (
              <Card className="p-5">
                <h2 className="mb-1 text-sm font-medium text-zinc-100">{tr('安全操作', 'Security actions')}</h2>
                <p className="mb-4 text-xs text-zinc-500">
                  {tr('以下操作需要输入当前密码和认证器中的 6 位验证码。', 'These actions require your current password and a 6-digit authenticator code.')}
                </p>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div>
                    <Label htmlFor="account-password" className="mb-1 block text-xs text-zinc-400">
                      {tr('当前密码', 'Current password')}
                    </Label>
                    <Input
                      id="account-password"
                      type="password"
                      autoComplete="current-password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      className="w-full"
                    />
                  </div>
                  <div>
                    <Label htmlFor="account-code" className="mb-1 block text-xs text-zinc-400">
                      {tr('验证码', 'Verification code')}
                    </Label>
                    <Input
                      id="account-code"
                      autoComplete="one-time-code"
                      value={code}
                      onChange={(e) => setCode(e.target.value)}
                      placeholder="123456"
                      className="w-full font-mono"
                    />
                  </div>
                </div>
                {actionError && <p role="alert" className="mt-2 text-xs text-red-400">{actionError}</p>}
                <div className="mt-4 flex flex-wrap gap-2">
                  <Button variant="outline" onClick={() => void regenerate()} disabled={actionPending}>
                    {tr('重新生成恢复码', 'Regenerate recovery codes')}
                  </Button>
                  <Button variant="danger" onClick={() => void disable()} disabled={actionPending || status.enforced}>
                    {tr('关闭两步验证', 'Disable two-step verification')}
                  </Button>
                </div>
                {status.enforced && (
                  <p className="mt-2 text-[11px] text-zinc-500">
                    {tr('管理员强制要求启用时不能自行关闭。', 'It cannot be disabled while required by policy.')}
                  </p>
                )}
              </Card>
            )}
          </>
        ) : null}
      </div>
    </main>
  );
}
