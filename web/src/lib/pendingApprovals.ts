import type { Approval } from '@/api/approvals';
import type { ChatMessage } from '@/api/chat';

function collectApprovalIDs(value: unknown, out: Set<string>, depth = 0): void {
  if (!value || depth > 4) return;
  if (typeof value === 'string') {
    const trimmed = value.trim();
    if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return;
    try {
      collectApprovalIDs(JSON.parse(trimmed), out, depth + 1);
    } catch {
      /* not JSON */
    }
    return;
  }
  if (Array.isArray(value)) {
    for (const item of value) collectApprovalIDs(item, out, depth + 1);
    return;
  }
  if (typeof value !== 'object') return;
  const obj = value as Record<string, unknown>;
  if (obj.status === 'pending_approval' && typeof obj.approval_id === 'string') {
    out.add(obj.approval_id);
  }
  for (const key of ['result', 'result_raw', 'content', 'tool_calls']) {
    if (key in obj) collectApprovalIDs(obj[key], out, depth + 1);
  }
}

/** Returns the IDs of approvals already rendered by persisted/streamed tool cards. */
export function approvalIDsFromMessages(messages: ChatMessage[]): Set<string> {
  const ids = new Set<string>();
  for (const message of messages) {
    collectApprovalIDs(message.tool_call?.result, ids);
    collectApprovalIDs(message.tool_call?.result_raw, ids);
    collectApprovalIDs(message.content, ids);
    for (const call of message.tool_calls ?? []) {
      collectApprovalIDs(call.result, ids);
      collectApprovalIDs(call.result_raw, ids);
    }
  }
  return ids;
}

/**
 * Filters pending inbox approvals to those that need a synthetic card for
 * this session. Approvals already represented by a tool message's
 * pending_approval result are skipped so the thread never renders two cards
 * for the same approval.
 */
export function pendingApprovalCards(messages: ChatMessage[], approvals: Approval[], sessionId: string): Approval[] {
  const present = approvalIDsFromMessages(messages);
  return approvals.filter(
    (a) => a.session_id === sessionId && a.status === 'pending' && !present.has(a.id),
  );
}
