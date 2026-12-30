import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import AccountSecurity from './AccountSecurity';
import { server } from '@/test/msw-server';

vi.mock('qrcode', () => ({
  default: { toDataURL: vi.fn().mockResolvedValue('data:image/png;base64,QR') },
}));

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'en-US');
});

describe('AccountSecurity', () => {
  it('enrols TOTP, shows recovery codes once, and then shows the enabled state', async () => {
    let enabled = false;
    server.use(
      http.get('/api/v1/auth/totp/status', () => HttpResponse.json({ enabled, enforced: false, remaining_recovery_codes: enabled ? 10 : 0 })),
      http.post('/api/v1/auth/totp/setup', () => HttpResponse.json({
        ticket: 'setup-ticket',
        secret: 'JBSWY3DPEHPK3PXP',
        otpauth_url: 'otpauth://totp/Nexus:Hilbert?secret=JBSWY3DPEHPK3PXP',
        issuer: 'Nexus Hilbert', account: 'user@example.test', digits: 6, period: 30, algorithm: 'SHA1', ttl: 600,
      })),
      http.post('/api/v1/auth/totp/setup/confirm', async ({ request }) => {
        const body = await request.json() as { ticket: string; code: string };
        expect(body).toEqual({ ticket: 'setup-ticket', code: '123456' });
        enabled = true;
        return HttpResponse.json({ recovery_codes: ['AAAAA-BBBBB', 'CCCCC-DDDDD'] });
      }),
    );
    render(<MemoryRouter><AccountSecurity /></MemoryRouter>);
    const user = userEvent.setup();
    await screen.findByText('Disabled');
    await user.click(screen.getByRole('button', { name: 'Enable two-step verification' }));
    expect(await screen.findByText('JBSWY3DPEHPK3PXP')).toBeInTheDocument();
    await user.type(screen.getByLabelText('Verification code'), '123456');
    await user.click(screen.getByRole('button', { name: 'Confirm enrolment' }));
    expect(await screen.findByText('AAAAA-BBBBB')).toBeInTheDocument();
    await user.click(screen.getByText('I have saved these recovery codes'));
    await user.click(screen.getByRole('button', { name: 'Saved — close' }));
    await waitFor(() => expect(screen.queryByText('AAAAA-BBBBB')).not.toBeInTheDocument());
    expect(await screen.findByText('Enabled')).toBeInTheDocument();
  });

  it('disables the disable button when policy enforces 2FA and reports wrong passwords', async () => {
    server.use(
      http.get('/api/v1/auth/totp/status', () => HttpResponse.json({ enabled: true, enforced: true, remaining_recovery_codes: 3 })),
      http.post('/api/v1/auth/totp/recovery-codes', () => HttpResponse.json({ error: 'bad password', code: 'password_invalid' }, { status: 400 })),
    );
    render(<MemoryRouter><AccountSecurity /></MemoryRouter>);
    const user = userEvent.setup();
    await screen.findByText('Enabled');
    expect(screen.getByRole('button', { name: 'Disable two-step verification' })).toBeDisabled();

    const inputs = screen.getAllByRole('textbox');
    await user.type(screen.getByLabelText('Current password'), 'wrong');
    await act(async () => { await user.type(screen.getByLabelText('Verification code'), '123456'); });
    expect(inputs.length).toBeGreaterThan(0);
    await user.click(screen.getByRole('button', { name: 'Regenerate recovery codes' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Current password is incorrect');
  });
});
