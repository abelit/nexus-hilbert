import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { LoginFlow } from './LoginFlow';
import LoginPage from '@/pages/Login';
import type { LoginConfig } from '@/api/auth';
import { server } from '@/test/msw-server';
import { useAuth } from '@/store/auth';

vi.mock('./GapCaptcha', () => ({
  GapCaptcha: ({ onChange }: { onChange: (a: { ticket: string } | null) => void }) => (
    <button type="button" onClick={() => onChange({ ticket: 'SOLVED_TICKET' })}>solve-captcha</button>
  ),
}));
vi.mock('qrcode', () => ({
  default: { toDataURL: vi.fn().mockResolvedValue('data:image/png;base64,QR') },
}));

const OFF_CONFIG: LoginConfig = { login_page: 'ai_brain', captcha_mode: 'off', totp_mode: 'off' };

function renderFlow(config: LoginConfig = OFF_CONFIG) {
  return render(
    <MemoryRouter initialEntries={['/login']}>
      <Routes>
        <Route path="/login" element={<LoginFlow config={config} />} />
        <Route path="/" element={<div>signed-in-home</div>} />
      </Routes>
    </MemoryRouter>,
  );
}

const tokenResponse = { access_token: 'tok-1', refresh_token: 'ref-1', expires_in: 900, role: 'admin' };

async function fillPassword() {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText('Email'), 'user@example.test');
  await user.type(screen.getByLabelText('Password'), 'password123');
  return user;
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'en-US');
  localStorage.removeItem('nexus-hilbert.auth');
  useAuth.getState().logout();
});

afterEach(() => {
  localStorage.removeItem('nexus-hilbert.auth');
  useAuth.getState().logout();
});

describe('LoginPage style selection', () => {
  it('renders the AI Brain layout by default', async () => {
    server.use(
      http.get('/api/v1/auth/login-config', () => HttpResponse.json({ login_page: 'ai_brain', captcha_mode: 'off', totp_mode: 'off' })),
    );
    render(<MemoryRouter><LoginPage /></MemoryRouter>);
    expect(await screen.findByRole('heading', { name: /Welcome back/ })).toBeInTheDocument();
    expect(screen.getAllByText('Nexus Hilbert').length).toBeGreaterThan(0);
    expect(screen.getByText('AI-driven · Self-healing ops loop')).toBeInTheDocument();
  });

  it('renders the classic layout when configured', async () => {
    server.use(
      http.get('/api/v1/auth/login-config', () => HttpResponse.json({ login_page: 'classic', captcha_mode: 'off', totp_mode: 'off' })),
    );
    render(<MemoryRouter><LoginPage /></MemoryRouter>);
    expect(await screen.findByRole('heading', { name: 'Sign in to Nexus Hilbert' })).toBeInTheDocument();
  });
});

describe('LoginPage icon-only switches', () => {
  it('cycles theme preference through system, light and dark and persists it', async () => {
    localStorage.removeItem('nexus-hilbert-theme-preference');
    server.use(
      http.get('/api/v1/auth/login-config', () => HttpResponse.json({ login_page: 'ai_brain', captcha_mode: 'off', totp_mode: 'off' })),
    );
    render(<MemoryRouter><LoginPage /></MemoryRouter>);
    const user = userEvent.setup();
    const trigger = await screen.findByRole('button', { name: /Switch theme \(current: System\)/ });
    expect(trigger).toHaveTextContent('');

    await user.click(trigger);
    expect(localStorage.getItem('nexus-hilbert-theme-preference')).toBe('light');
    expect(screen.getByRole('button', { name: /Switch theme \(current: Light\)/ })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Switch theme \(current: Light\)/ }));
    expect(localStorage.getItem('nexus-hilbert-theme-preference')).toBe('dark');
    expect(screen.getByRole('button', { name: /Switch theme \(current: Dark\)/ })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Switch theme \(current: Dark\)/ }));
    expect(localStorage.getItem('nexus-hilbert-theme-preference')).toBe('system');
    localStorage.removeItem('nexus-hilbert-theme-preference');
  });

  it('uses an icon-only language switch with an accessible current-language label', async () => {
    localStorage.setItem('nexus-hilbert-locale', 'en-US');
    server.use(
      http.get('/api/v1/auth/login-config', () => HttpResponse.json({ login_page: 'ai_brain', captcha_mode: 'off', totp_mode: 'off' })),
    );
    render(<MemoryRouter><LoginPage /></MemoryRouter>);
    const user = userEvent.setup();
    const lang = await screen.findByRole('button', { name: /Switch language \(Current: English, switch to Chinese\)/ });
    expect(lang).toHaveTextContent('');
    expect(lang.querySelector('svg[data-flag="en-US"]')).not.toBeNull();
    await user.click(lang);
    expect(localStorage.getItem('nexus-hilbert-locale')).toBe('zh-CN');
    const zhLang = screen.getByRole('button', { name: /切换语言（当前中文，切换到英文）/ });
    expect(zhLang.querySelector('svg[data-flag="zh-CN"]')).not.toBeNull();
    localStorage.setItem('nexus-hilbert-locale', 'en-US');
  });
});

describe('LoginFlow password + captcha', () => {
  it('opens the captcha dialog first in always mode and auto-resubmits with the ticket', async () => {
    const bodies: unknown[] = [];
    server.use(
      http.post('/api/v1/auth/login', async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json(tokenResponse);
      }),
    );
    renderFlow({ ...OFF_CONFIG, captcha_mode: 'always' });
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(bodies).toHaveLength(0);
    const solve = await screen.findByRole('button', { name: 'solve-captcha' });
    await user.click(solve);
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(bodies[0]).toMatchObject({ email: 'user@example.test', password: 'password123', captcha_ticket: 'SOLVED_TICKET' });
    expect(useAuth.getState().token).toBe('tok-1');
    expect(await screen.findByText('signed-in-home')).toBeInTheDocument();
  });

  it('opens the dialog on captcha_required and completes after solving', async () => {
    let calls = 0;
    server.use(
      http.post('/api/v1/auth/login', async ({ request }) => {
        calls++;
        const body = await request.json() as { captcha_ticket?: string };
        if (!body.captcha_ticket) {
          return HttpResponse.json({ error: 'captcha required', code: 'captcha_required' }, { status: 400 });
        }
        return HttpResponse.json(tokenResponse);
      }),
    );
    renderFlow();
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    await screen.findByRole('button', { name: 'solve-captcha' });
    expect(calls).toBe(1);
    await user.click(screen.getByRole('button', { name: 'solve-captcha' }));
    await waitFor(() => expect(calls).toBe(2));
    expect(useAuth.getState().token).toBe('tok-1');
  });

  it('shows a lockout error without opening the captcha dialog', async () => {
    server.use(
      http.post('/api/v1/auth/login', () => HttpResponse.json({ error: 'too many failures', code: 'locked_out' }, { status: 429 })),
    );
    renderFlow();
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many attempts');
    expect(screen.queryByRole('button', { name: 'solve-captcha' })).not.toBeInTheDocument();
    expect(useAuth.getState().token).toBeNull();
  });
});

describe('LoginFlow two-factor', () => {
  it('verifies a TOTP code and only then stores the session', async () => {
    const verifyBodies: unknown[] = [];
    server.use(
      http.post('/api/v1/auth/login', () => HttpResponse.json({ totp_required: true, pending_ticket: 'ticket-abc', ttl: 120 })),
      http.post('/api/v1/auth/totp/verify', async ({ request }) => {
        verifyBodies.push(await request.json());
        return HttpResponse.json(tokenResponse);
      }),
    );
    renderFlow();
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Two-step verification')).toBeInTheDocument();
    expect(useAuth.getState().token).toBeNull();
    expect(localStorage.getItem('nexus-hilbert.auth') ?? '').not.toContain('ticket-abc');

    await user.type(screen.getByLabelText('Verification code'), '123456');
    await user.click(screen.getByRole('button', { name: 'Verify and sign in' }));
    await waitFor(() => expect(verifyBodies).toEqual([{ pending_ticket: 'ticket-abc', code: '123456', method: 'totp' }]));
    expect(useAuth.getState().token).toBe('tok-1');
  });

  it('returns to the password step when the pending ticket expired', async () => {
    server.use(
      http.post('/api/v1/auth/login', () => HttpResponse.json({ totp_required: true, pending_ticket: 'ticket-exp', ttl: 120 })),
      http.post('/api/v1/auth/totp/verify', () => HttpResponse.json({ error: 'expired', code: 'totp_pending_expired' }, { status: 400 })),
    );
    renderFlow();
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    await screen.findByText('Two-step verification');
    await user.type(screen.getByLabelText('Verification code'), '123456');
    await user.click(screen.getByRole('button', { name: 'Verify and sign in' }));
    expect(await screen.findByText('Verification expired; please sign in again')).toBeInTheDocument();
    expect(screen.getByLabelText('Email')).toHaveValue('user@example.test');
    expect(screen.getByLabelText('Password')).toHaveValue('');
    expect(useAuth.getState().token).toBeNull();
  });

  it('forces enrolment and waits for recovery-code confirmation before signing in', async () => {
    let activateCalled = false;
    server.use(
      http.post('/api/v1/auth/login', () => HttpResponse.json({ totp_enrollment_required: true, pending_ticket: 'ticket-enroll', ttl: 600 })),
      http.post('/api/v1/auth/totp/enroll', () => HttpResponse.json({
        secret: 'JBSWY3DPEHPK3PXP',
        otpauth_url: 'otpauth://totp/Nexus:Hilbert?secret=JBSWY3DPEHPK3PXP',
        issuer: 'Nexus Hilbert', account: 'user@example.test', digits: 6, period: 30, algorithm: 'SHA1', ttl: 600,
      })),
      http.post('/api/v1/auth/totp/activate', () => {
        activateCalled = true;
        return HttpResponse.json({ ...tokenResponse, recovery_codes: ['AAAAA-BBBBB', 'CCCCC-DDDDD'] });
      }),
    );
    renderFlow();
    const user = await fillPassword();
    await user.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Set up two-step verification')).toBeInTheDocument();
    expect(screen.getByText('JBSWY3DPEHPK3PXP')).toBeInTheDocument();
    await user.type(screen.getByLabelText('Verification code'), '654321');
    await user.click(screen.getByRole('button', { name: 'Confirm enrolment' }));
    await waitFor(() => expect(activateCalled).toBe(true));
    expect(await screen.findByText('AAAAA-BBBBB')).toBeInTheDocument();
    // Still not signed in until the recovery codes are acknowledged.
    expect(useAuth.getState().token).toBeNull();
    await user.click(screen.getByText('I have saved these recovery codes'));
    await user.click(screen.getByRole('button', { name: 'Finish and continue' }));
    await waitFor(() => expect(useAuth.getState().token).toBe('tok-1'));
  });
});
