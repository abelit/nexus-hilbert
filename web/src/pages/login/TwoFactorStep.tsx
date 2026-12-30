import { useState, type FormEvent } from 'react';
import { Loader2, ShieldCheck } from 'lucide-react';
import { verifyTotp, type LoginResponse, type TotpMethod } from '@/api/auth';
import { ApiError } from '@/api/client';
import { Button, Input, Label } from '@/components/ui';
import { useI18n } from '@/i18n/locale';

type Props = {
  ticket: string;
  onCompleted: (res: LoginResponse) => void;
  onExpired: () => void;
  onBack: () => void;
};

const NOTICE_KEYS: Record<string, [string, string]> = {
  totp_invalid: ['验证码错误，请重试', 'Invalid verification code'],
  recovery_code_invalid: ['恢复码无效或已使用', 'Invalid or already-used recovery code'],
  locked_out: ['尝试次数过多，请稍后再试', 'Too many attempts; try again later'],
  user_locked_out: ['尝试次数过多，请稍后再试', 'Too many attempts; try again later'],
  ip_locked_out: ['尝试次数过多，请稍后再试', 'Too many attempts; try again later'],
  password_invalid: ['验证失败，请重试', 'Verification failed, try again'],
};

const EXPIRED_CODES = new Set(['totp_pending_expired', 'totp_enroll_expired']);

export function TwoFactorStep({ ticket, onCompleted, onExpired, onBack }: Props) {
  const { tr } = useI18n();
  const [method, setMethod] = useState<TotpMethod>('totp');
  const [code, setCode] = useState('');
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState('');

  function switchMethod(next: TotpMethod) {
    setMethod(next);
    setCode('');
    setNotice('');
  }

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (pending) return;
    if (method === 'totp' && !/^\d{6}$/.test(code)) {
      setNotice(tr('请输入 6 位验证码', 'Enter the 6-digit code'));
      return;
    }
    if (method === 'recovery' && !code.trim()) {
      setNotice(tr('请输入恢复码', 'Enter a recovery code'));
      return;
    }
    setPending(true);
    setNotice('');
    try {
      const res = await verifyTotp({ ticket, code: code.trim(), method });
      onCompleted(res);
    } catch (err) {
      const errCode = err instanceof ApiError ? err.code : undefined;
      if (errCode && EXPIRED_CODES.has(errCode)) {
        onExpired();
        return;
      }
      const mapped = errCode ? NOTICE_KEYS[errCode] : undefined;
      setNotice(mapped ? tr(mapped[0], mapped[1]) : err instanceof Error ? err.message : tr('验证失败，请重试', 'Verification failed, try again'));
    } finally {
      setPending(false);
    }
  }

  return (
    <form onSubmit={onSubmit} className="grid gap-4" noValidate>
      <div className="space-y-1.5">
        <div className="flex items-center gap-2 text-sm font-medium text-zinc-100">
          <ShieldCheck size={15} className="text-accent" />
          {tr('两步验证', 'Two-step verification')}
        </div>
        <p className="text-xs leading-relaxed text-zinc-500">
          {method === 'totp'
            ? tr('打开认证器 App，输入当前 6 位验证码。', 'Open your authenticator app and enter the current 6-digit code.')
            : tr('输入一枚未使用过的恢复码。', 'Enter one unused recovery code.')}
        </p>
      </div>

      <div>
        <Label htmlFor="totp-code" className="mb-1 block text-xs text-zinc-400">
          {method === 'totp' ? tr('验证码', 'Verification code') : tr('恢复码', 'Recovery code')}
        </Label>
        <Input
          id="totp-code"
          autoFocus
          autoComplete="one-time-code"
          inputMode={method === 'totp' ? 'numeric' : 'text'}
          maxLength={method === 'totp' ? 6 : 32}
          value={code}
          onChange={(e) => {
            const next = method === 'totp' ? e.target.value.replace(/\D/g, '').slice(0, 6) : e.target.value;
            setCode(next);
          }}
          placeholder={method === 'totp' ? '123456' : 'XXXXX-XXXXX'}
          aria-label={method === 'totp' ? tr('验证码', 'Verification code') : tr('恢复码', 'Recovery code')}
          className={method === 'totp' ? 'w-full text-center font-mono tracking-[0.4em]' : 'w-full font-mono'}
        />
      </div>

      {notice && (
        <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
          {notice}
        </div>
      )}

      <Button variant="primary" type="submit" disabled={pending} className="inline-flex w-full items-center justify-center gap-2 px-3 py-2 font-medium">
        {pending && <Loader2 size={14} className="animate-spin" />}
        {tr('验证并登录', 'Verify and sign in')}
      </Button>

      <div className="flex items-center justify-between text-xs">
        <button
          type="button"
          className="text-accent hover:underline"
          onClick={() => switchMethod(method === 'totp' ? 'recovery' : 'totp')}
        >
          {method === 'totp' ? tr('使用恢复码', 'Use a recovery code') : tr('使用验证器验证码', 'Use authenticator code')}
        </button>
        <button type="button" className="text-zinc-500 hover:text-zinc-300 hover:underline" onClick={onBack}>
          {tr('返回密码登录', 'Back to password')}
        </button>
      </div>
    </form>
  );
}
