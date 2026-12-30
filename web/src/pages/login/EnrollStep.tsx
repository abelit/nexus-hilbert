import { useEffect, useState, type FormEvent } from 'react';
import QRCode from 'qrcode';
import { Check, Copy, Loader2, ShieldCheck } from 'lucide-react';
import { activateTotp, beginTotpEnrollment, type LoginResponse, type TotpEnrollBegin } from '@/api/auth';
import { ApiError } from '@/api/client';
import { Button, Input, Label } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { RecoveryCodesPanel } from './RecoveryCodesPanel';

type Props = {
  ticket: string;
  onCompleted: (res: LoginResponse) => void;
  onExpired: () => void;
};

const EXPIRED_CODES = new Set(['totp_pending_expired', 'totp_enroll_expired']);

/** Forced (or self-service) authenticator enrolment: show QR + secret, verify
 *  the first code, then display the one-time recovery codes before finishing. */
export function EnrollStep({ ticket, onCompleted, onExpired }: Props) {
  const { tr } = useI18n();
  const [enrollment, setEnrollment] = useState<TotpEnrollBegin | null>(null);
  const [qr, setQr] = useState('');
  const [code, setCode] = useState('');
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState('');
  const [copied, setCopied] = useState(false);
  const [done, setDone] = useState<LoginResponse | null>(null);

  useEffect(() => {
    let cancelled = false;
    beginTotpEnrollment(ticket)
      .then((res) => { if (!cancelled) setEnrollment(res); })
      .catch((err: unknown) => {
        if (cancelled) return;
        const errCode = err instanceof ApiError ? err.code : undefined;
        if (errCode && EXPIRED_CODES.has(errCode)) {
          onExpired();
          return;
        }
        if (errCode === 'totp_already_enabled') {
          onExpired();
          return;
        }
        setNotice(tr('无法开始绑定，请重试', 'Could not start enrolment; please try again'));
      });
    return () => { cancelled = true; };
    // onExpired is rebuilt each render; only react to the ticket.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ticket]);

  useEffect(() => {
    if (!enrollment) return;
    let cancelled = false;
    QRCode.toDataURL(enrollment.otpauth_url, { width: 180, margin: 1 })
      .then((url) => { if (!cancelled) setQr(url); })
      .catch(() => { if (!cancelled) setQr(''); });
    return () => { cancelled = true; };
  }, [enrollment]);

  async function copySecret() {
    if (!enrollment) return;
    try {
      await navigator.clipboard.writeText(enrollment.secret);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  }

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (pending) return;
    if (!/^\d{6}$/.test(code)) {
      setNotice(tr('请输入 6 位验证码', 'Enter the 6-digit code'));
      return;
    }
    setPending(true);
    setNotice('');
    try {
      const res = await activateTotp(ticket, code);
      if (res.recovery_codes && res.recovery_codes.length > 0) {
        setDone(res);
      } else {
        onCompleted(res);
      }
    } catch (err) {
      const errCode = err instanceof ApiError ? err.code : undefined;
      if (errCode && EXPIRED_CODES.has(errCode)) {
        onExpired();
        return;
      }
      if (errCode === 'totp_invalid') {
        setNotice(tr('验证码错误，请重试', 'Invalid verification code'));
      } else {
        setNotice(err instanceof Error ? err.message : tr('绑定失败，请重试', 'Enrolment failed; please try again'));
      }
    } finally {
      setPending(false);
    }
  }

  if (done) {
    return (
      <div className="space-y-4">
        <div className="space-y-1.5">
          <div className="flex items-center gap-2 text-sm font-medium text-zinc-100">
            <ShieldCheck size={15} className="text-accent" />
            {tr('两步验证已启用', 'Two-step verification enabled')}
          </div>
          <p className="text-xs text-zinc-500">
            {tr('请保存以下恢复码，用于丢失认证器时登录。', 'Save these recovery codes for when you lose your authenticator.')}
          </p>
        </div>
        <RecoveryCodesPanel
          codes={done.recovery_codes ?? []}
          onConfirmed={() => onCompleted(done)}
          confirmLabel={tr('完成并继续登录', 'Finish and continue')}
        />
      </div>
    );
  }

  if (!enrollment) {
    return (
      <div className="flex h-40 items-center justify-center text-xs text-zinc-500" role="status">
        {notice ? (
          <span role="alert" className="text-red-400">{notice}</span>
        ) : (
          <>
            <Loader2 size={16} className="mr-2 animate-spin" />
            {tr('正在准备绑定…', 'Preparing enrolment…')}
          </>
        )}
      </div>
    );
  }

  return (
    <form onSubmit={onSubmit} className="grid gap-4" noValidate>
      <div className="space-y-1.5">
        <div className="flex items-center gap-2 text-sm font-medium text-zinc-100">
          <ShieldCheck size={15} className="text-accent" />
          {tr('设置两步验证', 'Set up two-step verification')}
        </div>
        <p className="text-xs leading-relaxed text-zinc-500">
          {tr(
            '使用认证器 App 扫描二维码，然后输入生成的 6 位验证码完成绑定。',
            'Scan the QR code with an authenticator app, then enter its 6-digit code to finish.',
          )}
        </p>
      </div>

      <div className="flex flex-col items-center gap-3 rounded-lg border border-zinc-800 bg-zinc-950 p-4 sm:flex-row sm:items-start">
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
            <code className="min-w-0 flex-1 break-all rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1.5 font-mono text-[11px] text-zinc-200">
              {enrollment.secret}
            </code>
            <Button variant="outline" size="sm" onClick={() => void copySecret()} aria-label={tr('复制密钥', 'Copy secret')}>
              {copied ? <Check size={12} /> : <Copy size={12} />}
            </Button>
          </div>
          <div className="text-zinc-500">
            {tr('账号', 'Account')}: <span className="text-zinc-300">{enrollment.account}</span>
          </div>
        </div>
      </div>

      <div>
        <Label htmlFor="enroll-code" className="mb-1 block text-xs text-zinc-400">
          {tr('验证码', 'Verification code')}
        </Label>
        <Input
          id="enroll-code"
          autoFocus
          autoComplete="one-time-code"
          inputMode="numeric"
          maxLength={6}
          value={code}
          onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
          placeholder="123456"
          aria-label={tr('验证码', 'Verification code')}
          className="w-full text-center font-mono tracking-[0.4em]"
        />
      </div>

      {notice && (
        <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          {notice}
        </div>
      )}

      <Button variant="primary" type="submit" disabled={pending || code.length !== 6} className="inline-flex w-full items-center justify-center gap-2 px-3 py-2 font-medium">
        {pending && <Loader2 size={14} className="animate-spin" />}
        {tr('确认绑定', 'Confirm enrolment')}
      </Button>
    </form>
  );
}
