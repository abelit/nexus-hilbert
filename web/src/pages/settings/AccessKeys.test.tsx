import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import AccessKeysPage from './AccessKeys';
import { createAccessKey, deleteAccessKey, listAccessKeys, updateAccessKey } from '@/api/accessKeys';

vi.mock('@/api/accessKeys', () => ({
  createAccessKey: vi.fn(),
  listAccessKeys: vi.fn(),
  deleteAccessKey: vi.fn(),
  updateAccessKey: vi.fn(),
}));

const key = {
  public_id: 'test-public-id',
  name: 'Consul sync',
  scopes: ['alerts:read', 'cmdb:read', 'cmdb:write', 'devices:read', 'logs:read'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: null,
  last_used_at: '2026-01-02T03:04:05Z',
};
const list = {
  items: [key],
  total: 1,
  scopes: ['alerts:read', 'cmdb:read', 'cmdb:write', 'devices:read', 'logs:read', 'traces:read'],
};

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.setItem('nexus-hilbert-locale', 'en-US');
  vi.mocked(listAccessKeys).mockResolvedValue(list);
  vi.mocked(createAccessKey).mockResolvedValue({
    item: key,
    access_key: 'ak_fixture',
    secret_key: 'fixture-only-secret',
  });
  vi.mocked(deleteAccessKey).mockResolvedValue();
  vi.mocked(updateAccessKey).mockResolvedValue({ item: key });
});

it('lists the AK, name, scopes and last use without exposing a secret', async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, 'writeText');
  render(<AccessKeysPage />);

  expect(await screen.findByText('Consul sync')).toBeInTheDocument();
  expect(screen.getByText('ak_test-public-id')).toBeInTheDocument();
  expect(screen.getByText('cmdb:read')).toBeInTheDocument();
  expect(screen.getByText(/Last used:/)).toHaveTextContent(
    new Date(key.last_used_at).toLocaleString(),
  );
  expect(screen.queryByText('fixture-only-secret')).not.toBeInTheDocument();

  await user.click(screen.getByRole('button', { name: 'Copy AK' }));
  expect(writeText).toHaveBeenCalledWith('ak_test-public-id');
  expect(await screen.findByRole('status')).toHaveTextContent('Copied');
});

it('creates with the default permanent expiry and shows the secret only once', async () => {
  const user = userEvent.setup();
  const writeText = vi.spyOn(navigator.clipboard, 'writeText');
  render(<AccessKeysPage />);
  await screen.findByText('Consul sync');

  await user.click(screen.getByRole('button', { name: 'Create access key' }));
  expect(screen.getByRole('combobox', { name: 'Expiry' })).toHaveTextContent('Never');
  expect(screen.getByRole('checkbox', { name: 'CMDB resources: Read' })).toBeChecked();
  await user.type(screen.getByLabelText('Name'), 'My sync job');
  await user.click(screen.getByRole('button', { name: 'Create' }));

  await waitFor(() =>
    expect(createAccessKey).toHaveBeenCalledWith({
      name: 'My sync job',
      scopes: ['cmdb:read'],
      expires_at: null,
    }),
  );
  expect(await screen.findByLabelText('Access key (AK)')).toHaveValue('ak_fixture');
  expect(screen.getByLabelText('Secret key (SK)')).toHaveValue('fixture-only-secret');
  await user.click(screen.getByRole('button', { name: 'Copy SK' }));
  expect(writeText).toHaveBeenCalledWith('fixture-only-secret');

  await user.click(screen.getByRole('button', { name: 'Saved, close' }));
  expect(screen.queryByLabelText('Secret key (SK)')).not.toBeInTheDocument();
  expect(screen.queryByText('fixture-only-secret')).not.toBeInTheDocument();
});

it('rejects a past custom expiry and then sends a future one', async () => {
  const user = userEvent.setup();
  render(<AccessKeysPage />);
  await screen.findByText('Consul sync');

  await user.click(screen.getByRole('button', { name: 'Create access key' }));
  await user.type(screen.getByLabelText('Name'), 'Future key');
  await user.click(screen.getByRole('combobox', { name: 'Expiry' }));
  expect(await screen.findByRole('option', { name: '30 days' })).toBeInTheDocument();
  expect(screen.getByRole('option', { name: '90 days' })).toBeInTheDocument();
  expect(screen.getByRole('option', { name: '365 days' })).toBeInTheDocument();
  await user.click(screen.getByRole('option', { name: 'Custom' }));

  fireEvent.change(screen.getByLabelText('Expiry time (local timezone)'), {
    target: { value: '2020-01-01T12:00' },
  });
  await user.click(screen.getByRole('button', { name: 'Create' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Choose a future expiry time.');
  expect(createAccessKey).not.toHaveBeenCalled();

  fireEvent.change(screen.getByLabelText('Expiry time (local timezone)'), {
    target: { value: '2099-01-01T12:00' },
  });
  await user.click(screen.getByRole('button', { name: 'Create' }));
  await waitFor(() =>
    expect(createAccessKey).toHaveBeenCalledWith({
      name: 'Future key',
      scopes: ['cmdb:read'],
      expires_at: new Date('2099-01-01T12:00').toISOString(),
    }),
  );
});

it('requires confirmation before deleting and shows the empty state afterwards', async () => {
  const user = userEvent.setup();
  vi.mocked(listAccessKeys)
    .mockResolvedValueOnce(list)
    .mockResolvedValue({ items: [], total: 0, scopes: list.scopes });
  render(<AccessKeysPage />);
  await screen.findByText('Consul sync');

  await user.click(screen.getByRole('button', { name: 'Delete' }));
  await user.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(deleteAccessKey).not.toHaveBeenCalled();

  await user.click(screen.getByRole('button', { name: 'Delete' }));
  await user.click(screen.getByRole('button', { name: 'Confirm' }));
  await waitFor(() => expect(deleteAccessKey).toHaveBeenCalledWith('test-public-id'));
  expect(await screen.findByText('No access keys yet')).toBeInTheDocument();
  expect(screen.queryByText('Consul sync')).not.toBeInTheDocument();
});

it('shows a retryable error when the list fails to load', async () => {
  vi.mocked(listAccessKeys).mockRejectedValue(new Error('offline'));
  render(<AccessKeysPage />);
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not load access keys. Try again.',
  );
});

it('offers creation from the empty state', async () => {
  const user = userEvent.setup();
  vi.mocked(listAccessKeys).mockResolvedValue({ items: [], total: 0, scopes: list.scopes });
  render(<AccessKeysPage />);
  expect(await screen.findByText('No access keys yet')).toBeInTheDocument();

  const createButtons = screen.getAllByRole('button', { name: 'Create access key' });
  await user.click(createButtons[createButtons.length - 1]);
  expect(screen.getByRole('dialog', { name: 'Create access key' })).toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: 'CMDB resources: Read' })).toBeChecked();
});

const localExpiry = (iso: string) => {
  const date = new Date(iso);
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}`;
};

it('edits the name, scopes and expiry without rotating or showing a secret', async () => {
  const user = userEvent.setup();
  render(<AccessKeysPage />);
  await screen.findByText('Consul sync');

  await user.click(screen.getByRole('button', { name: 'Edit' }));
  expect(screen.getByRole('dialog', { name: 'Edit access key' })).toBeInTheDocument();
  expect(screen.getByLabelText('Name')).toHaveValue('Consul sync');
  expect(screen.queryByText('fixture-only-secret')).not.toBeInTheDocument();

  await user.clear(screen.getByLabelText('Name'));
  await user.type(screen.getByLabelText('Name'), 'Renamed sync');
  await user.click(screen.getByRole('checkbox', { name: 'Logs: Read' }));
  await user.click(screen.getByRole('checkbox', { name: 'Traces: Read' }));
  await user.click(screen.getByRole('combobox', { name: 'Expiry' }));
  await user.click(await screen.findByRole('option', { name: '30 days' }));
  await user.click(screen.getByRole('button', { name: 'Save' }));

  await waitFor(() => expect(updateAccessKey).toHaveBeenCalledTimes(1));
  const [id, payload] = vi.mocked(updateAccessKey).mock.calls[0];
  expect(id).toBe('test-public-id');
  expect(payload.name).toBe('Renamed sync');
  expect(payload.scopes).toContain('cmdb:read');
  expect(payload.scopes).toContain('traces:read');
  expect(payload.scopes).not.toContain('logs:read');
  expect(payload.expires_at).not.toBeNull();
  expect(screen.queryByText('fixture-only-secret')).not.toBeInTheDocument();
  expect(screen.queryByLabelText('Secret key (SK)')).not.toBeInTheDocument();
  expect(await screen.findByRole('status')).toHaveTextContent('Changes saved.');
  expect(listAccessKeys).toHaveBeenCalledTimes(2);
});

it('prefills an existing expiry when editing', async () => {
  const user = userEvent.setup();
  const expiring = { ...key, expires_at: '2099-01-01T12:00:00Z' };
  vi.mocked(listAccessKeys).mockResolvedValue({ items: [expiring], total: 1, scopes: list.scopes });
  render(<AccessKeysPage />);
  await screen.findByText('Consul sync');

  await user.click(screen.getByRole('button', { name: 'Edit' }));
  expect(screen.getByRole('combobox', { name: 'Expiry' })).toHaveTextContent('Custom');
  expect(screen.getByLabelText('Expiry time (local timezone)')).toHaveValue(
    localExpiry(expiring.expires_at),
  );
});
