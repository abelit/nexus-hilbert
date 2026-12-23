import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { CMDBStatusActions, CMDBStatusChip } from './CMDBStatus';

const requestMock = vi.fn();
vi.mock('@/api/infraSync', () => ({
  requestInfraSync: (type: string, id: number) => requestMock(type, id),
}));

beforeEach(() => {
  localStorage.clear();
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
  requestMock.mockReset();
});

describe('CMDB sync status', () => {
  it('renders state labels for synced, conflict, and unavailable', () => {
    const { rerender } = render(<CMDBStatusChip status={{ state: 'synced', ci_id: 42 }} />);
    expect(screen.getByText('已同步')).toBeInTheDocument();
    rerender(<CMDBStatusChip status={{ state: 'conflict', reason: 'canonical_key_exists' }} />);
    expect(screen.getByText('冲突')).toBeInTheDocument();
    rerender(<CMDBStatusChip status={{ state: 'unavailable', reason: 'cmdb_unavailable' }} />);
    expect(screen.getByText('状态不可用')).toBeInTheDocument();
  });

  it('requests a manual sync and shows a queued override', async () => {
    requestMock.mockResolvedValue({ id: 7, status: 'pending', target_type: 'device', target_id: 3, source_id: 's' });
    const onRequested = vi.fn();
    const user = userEvent.setup();
    render(
      <CMDBStatusActions
        status={{ state: 'synced', ci_id: 9 }}
        targetType="device"
        targetId={3}
        entityLabel="host-3"
        canSync
        onRequested={onRequested}
      />,
    );
    await user.click(screen.getByRole('button', { name: '同步 host-3 到 CMDB' }));
    await waitFor(() => expect(requestMock).toHaveBeenCalledWith('device', 3));
    expect(await screen.findByText('排队中')).toBeInTheDocument();
    expect(onRequested).toHaveBeenCalled();
  });

  it('hides the sync action for non-admin users and reports failures', async () => {
    const { rerender } = render(
      <CMDBStatusActions status={{ state: 'never' }} targetType="device" targetId={3} canSync={false} />,
    );
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
    rerender(<CMDBStatusActions status={{ state: 'never' }} targetType="device" targetId={3} canSync />);
    requestMock.mockRejectedValueOnce(new Error('request failed'));
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: '同步到 CMDB' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('request failed');
  });
});
