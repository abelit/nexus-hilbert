import { useState, type FormEvent, type ReactNode } from 'react';
import { Loader2 } from 'lucide-react';
import { useLocation, useNavigate } from 'react-router-dom';
import { login, type LoginConfig, type LoginResponse } from '@/api/auth';
import { ApiError } from '@/api/client';
import { Button, Input, Label } from '@/components/ui';
import { useI18n } from '@/i18n/locale';
import { safeLoginReturn } from '@/lib/loginReturn';
import { useAuth } from '@/store/auth';
import { CaptchaDialog } from './CaptchaDialog';
import { EnrollStep } from './EnrollStep';
import { TwoFactorStep } from './TwoFactorStep';

type Props = {
  config: LoginConfig;
  /** Rendered above the password form only (the AI Brain panel's welcome
   *  heading, or the classic logo + title block). */
  passwordHeader?: ReactNode;
  footer?: ReactNode;
};

/** Shared sign-in state machine used by both the classic and AI Brain login
 *  pages: password → optional slider captcha → TOTP / recovery / forced
 *  enrolment. `pending_ticket` lives only in component state and is never
 *  written to the persisted auth store. */
export function LoginFlow({ config, passwordHeader, footer }: Props) {
  const { tr } = useI18n();
  const navigate = useNavigate();
  const location = useLocation();
  const setSession = useAuth((s) => s.setSession);

  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [step, setStep] = useState<'password' | 'totp' | 'enroll'>('password');
  const [pendingTicket, setPendingTicket] = useState<string | null>(null);
  const [captchaOpen, setCaptchaOpen] = useState(false);

  function complete(res: LoginResponse) {
    if (!res.access_token) {
      setError(tr('登录失败，请稍后重试', 'Sign-in failed; please try again'));
      return;
    }
    setSession({
      access_token: res.access_token,
      refresh_token: res.refresh_token,
      role: res.user?.role ?? res.role ?? 'user',
      email: res.user?.email ?? res.email ?? email.trim(),
    });
    navigate(safeLoginReturn(location.state?.from), { replace: true });
  }

  function handleError(err: unknown) {
    const code = err instanceof ApiError ? err.code : undefined;
    switch (code) {
      case 'captcha_required':
        setError('');
        setCaptchaOpen(true);
        return;
      case 'captcha_failed':
      case 'captcha_expired':
        setCaptchaOpen(true);
        setError(tr('验证失败，请重新完成拼图', 'Verification failed; please solve the puzzle again'));
        return;
      case 'locked_out':
      case 'user_locked_out':
      case 'ip_locked_out':
        setCaptchaOpen(false);
        setError(tr('尝试次数过多，请稍后再试', 'Too many attempts; please try again later'));
        return;
      case 'challenge_rate_limited':
        setCaptchaOpen(false);
        setError(tr('验证请求过于频繁，请稍后再试', 'Too many verification requests; please try again later'));
        return;
      case 'invalid_credentials':
        setError(tr('邮箱或密码错误', 'Invalid email or password'));
        return;
      case 'totp_pending_expired':
      case 'totp_enroll_expired':
        setStep('password');
        setPendingTicket(null);
        setPassword('');
        setNotice(tr('验证已过期，请重新登录', 'Verification expired; please sign in again'));
        return;
      default:
        if (err instanceof ApiError && err.status === 401) {
          setError(tr('邮箱或密码错误', 'Invalid email or password'));
        } else {
          setError(err instanceof Error && err.message ? err.message : tr('登录失败，请稍后重试', 'Sign-in failed; please try again'));
        }
    }
  }

  async function attemptLogin(ticket: string | null) {
    setPending(true);
    setError('');
    setNotice('');
    try {
      const res = await login(email.trim(), password, ticket ?? undefined);
      if (res.totp_required || res.totp_enrollment_required) {
        setPendingTicket(res.pending_ticket ?? null);
        setStep(res.totp_enrollment_required ? 'enroll' : 'totp');
        return;
      }
      complete(res);
    } catch (err) {
      handleError(err);
    } finally {
      setPending(false);
    }
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!email.trim() || !password || pending) return;
    if (config.captcha_mode === 'always') {
      setError('');
      setNotice('');
      setCaptchaOpen(true);
      return;
    }
    void attemptLogin(null);
  }

  function onCaptchaSolved(attempt: { ticket: string }) {
    setCaptchaOpen(false);
    void attemptLogin(attempt.ticket);
  }

  function onExpired() {
    setStep('password');
    setPendingTicket(null);
    setPassword('');
    setNotice(tr('验证已过期，请重新登录', 'Verification expired; please sign in again'));
  }

  let body: ReactNode;
  if (step === 'totp' && pendingTicket) {
    body = (
      <TwoFactorStep
        ticket={pendingTicket}
        onCompleted={complete}
        onExpired={onExpired}
        onBack={() => {
          setStep('password');
          setPendingTicket(null);
          setNotice('');
          setPassword('');
        }}
      />
    );
  } else if (step === 'enroll' && pendingTicket) {
    body = <EnrollStep ticket={pendingTicket} onCompleted={complete} onExpired={onExpired} />;
  } else {
    body = (
      <>
        {passwordHeader}
        <form onSubmit={onSubmit} className="mt-6 space-y-3" noValidate>
          <div>
            <Label htmlFor="login-email" className="mb-1 block text-xs text-zinc-400">
              {tr('邮箱', 'Email')}
            </Label>
            <Input
              id="login-email"
              type="email"
              required
              autoComplete="email"
              autoFocus
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="w-full"
              placeholder="you@example.com"
            />
          </div>
          <div>
            <Label htmlFor="login-password" className="mb-1 block text-xs text-zinc-400">
              {tr('密码', 'Password')}
            </Label>
            <Input
              id="login-password"
              type="password"
              required
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full"
              placeholder="••••••••"
            />
          </div>

          {notice && (
            <div role="status" className="rounded-lg border border-amber-500/20 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
              {notice}
            </div>
          )}
          {error && (
            <div role="alert" className="rounded-lg border border-red-500/20 bg-red-500/10 px-3 py-2 text-xs text-red-300">
              {error}
            </div>
          )}

          <Button
            variant="primary"
            type="submit"
            disabled={pending || !email.trim() || !password}
            aria-label={tr('登录', 'Sign in')}
            className="inline-flex w-full items-center justify-center gap-2 px-3 py-2 font-medium transition disabled:cursor-not-allowed"
          >
            {pending && <Loader2 size={14} className="animate-spin" />}
            <span>{tr('登录', 'Sign in')}</span>
          </Button>
        </form>
      </>
    );
  }

  return (
    <>
      {body}
      {footer}
      <CaptchaDialog
        open={captchaOpen}
        onOpenChange={(open) => {
          if (!open) setError('');
          setCaptchaOpen(open);
        }}
        onSolved={onCaptchaSolved}
      />
    </>
  );
}
