import { describe, expect, it } from 'vitest';
import type { Approval } from '@/api/approvals';
import type { ChatMessage } from '@/api/chat';
import { pendingApprovalCards } from './pendingApprovals';

function approval(id: string, sessionId = 'session-1'): Approval {
  return {
    id,
    kind: 'install_skill',
    title: `install ${id}`,
    summary: 'git',
    payload: '{}',
    source: 'agent',
    session_id: sessionId,
    status: 'pending',
    proposed_by: 1,
    created_at: '2027-01-02T11:00:00Z',
  };
}

describe('pendingApprovalCards', () => {
  it('skips approvals already represented by a tool message result', () => {
    const items: ChatMessage[] = [
      {
        id: 'tool-1',
        role: 'tool',
        tool_call: {
          name: 'install_skill',
          status: 'pending',
          result: { status: 'pending_approval', approval_id: 'a1' },
        },
      },
      {
        id: 'tool-2',
        role: 'tool',
        content: JSON.stringify({ status: 'pending_approval', approval_id: 'a2' }),
      },
    ];
    const pending = [approval('a1'), approval('a2'), approval('a3'), approval('other', 'session-2')];
    expect(pendingApprovalCards(items, pending, 'session-1').map((a) => a.id)).toEqual(['a3']);
  });

  it('detects approval ids in raw tool result payloads', () => {
    const items: ChatMessage[] = [
      {
        id: 'tool-1',
        role: 'tool',
        tool_call: {
          name: 'install_skill',
          status: 'pending',
          result_raw: JSON.stringify({ status: 'pending_approval', approval_id: 'a1' }),
        },
      },
    ];
    expect(pendingApprovalCards(items, [approval('a1')], 'session-1')).toEqual([]);
  });
});
