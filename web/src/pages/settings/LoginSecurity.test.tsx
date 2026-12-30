import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';

import SettingsLoginSecurity from './LoginSecurity';
import { server } from '@/test/msw-server';

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'en-US');
});

describe('SettingsLoginSecurity', () => {
  it('loads defaults, saves the login page style and unlocks lockouts', async () => {
    const saved: Array<{ key: string; body: unknown }> = [];
    let unlockBody: unknown = null;
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({
        items: [{ category: 'auth', key: 'login_page', value: 'ai_brain', sensitive: false, updated_at: '' }],
        total: 1,
      })),
      http.put('/api/v1/system-settings/auth/:key', async ({ params, request }) => {
        saved.push({ key: String(params.key), body: await request.json() });
        return HttpResponse.json({});
      }),
      http.delete('/api/v1/auth/lockouts', async ({ request }) => {
        unlockBody = await request.json();
        return HttpResponse.json({ cleared: 2 });
      }),
    );
    render(<MemoryRouter><SettingsLoginSecurity /></MemoryRouter>);
    const user = userEvent.setup();
    await screen.findByText('Login page style');

    await act(async () => { await user.click(screen.getByLabelText('Classic')); });
    await act(async () => { await user.click(screen.getByRole('button', { name: 'Save' })); });
    await waitFor(() => expect(screen.getByText('Saved')).toBeInTheDocument());
    expect(saved.find((s) => s.key === 'login_page')?.body).toEqual({ value: 'classic', sensitive: false });
    expect(saved.find((s) => s.key === 'captcha_mode')?.body).toEqual({ value: 'off', sensitive: false });

    await user.type(screen.getByLabelText('Email'), 'locked@example.test');
    await user.click(screen.getByRole('button', { name: 'Unlock' }));
    await waitFor(() => expect(unlockBody).toEqual({ email: 'locked@example.test' }));
    expect(await screen.findByText('Cleared 2 lockout entries')).toBeInTheDocument();
  });

  it('shows a backend validation error without claiming success', async () => {
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({ items: [], total: 0 })),
      http.put('/api/v1/system-settings/auth/:key', () => HttpResponse.json({ error: 'invalid_argument' }, { status: 400 })),
    );
    render(<MemoryRouter><SettingsLoginSecurity /></MemoryRouter>);
    const user = userEvent.setup();
    await screen.findByText('Login page style');
    await act(async () => { await user.click(screen.getByRole('button', { name: 'Save' })); });
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid_argument');
    expect(screen.queryByText('Saved')).not.toBeInTheDocument();
  });
});
