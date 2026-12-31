import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { CaseReportEvidence } from './CaseReportEvidence';
import { getAlertCaseReportEvidence, type AlertCaseEvidenceCheck } from '@/api/alertCases';
import { ApiError } from '@/api/client';

vi.mock('@/api/alertCases', () => ({ getAlertCaseReportEvidence: vi.fn() }));
vi.mock('@/i18n/locale', () => ({ useI18n: () => ({ tr: (zh: string) => zh, locale: 'zh-CN' }), getLocale: () => 'zh-CN' }));

const check: AlertCaseEvidenceCheck = {
  version: 1,
  status: 'partial',
  issues: ['ai_output_requires_manual_verification'],
  root_cause: { source_ids: ['E1'], status: 'partial', issues: ['timeout:E2'] },
  sources: [
    {
      id: 'E1',
      session_id: 'sess-case',
      tool_call_id: 'call-1',
      tool: 'query_promql',
      state: 'available',
      target: 'device_id=42',
      started_at: '2026-12-30T12:00:00Z',
      data_start: '2026-12-30T11:50:00Z',
      data_end: '2026-12-30T12:00:00Z',
    },
    { id: 'E2', session_id: 'sess-case', tool_call_id: 'call-2', tool: 'query_logql', state: 'timeout' },
  ],
};

describe('CaseReportEvidence', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('loads the selected raw observation only on demand', async () => {
    vi.mocked(getAlertCaseReportEvidence).mockResolvedValue({
      source: {
        id: 'E1',
        tool_call_id: 'call-1',
        session_id: 'sess-case',
        tool: 'query_promql',
        state: 'available',
        started_at: '2026-12-30T12:00:00Z',
      },
      arguments: '{"expr":"up"}',
      result: '{"value":1}',
      truncated: false,
    });
    render(<CaseReportEvidence caseId={9} reportId={3} check={check} />);
    expect(screen.getByText('引用部分可追溯')).toBeInTheDocument();
    expect(screen.getByText(/引用的查询超时/)).toBeInTheDocument();
    expect(screen.getByText(/不能证明根因成立/)).toBeInTheDocument();
    expect(getAlertCaseReportEvidence).not.toHaveBeenCalled();

    await userEvent.click(screen.getAllByRole('button', { name: '查看查询与结果' })[0]);
    expect(getAlertCaseReportEvidence).toHaveBeenCalledWith(9, 3, 'E1');
    expect(await screen.findByText(/"value": 1/)).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: '收起结果' }));
    expect(screen.queryByText(/"value": 1/)).not.toBeInTheDocument();
  });

  it.each([403, 404, 500])('distinguishes access or availability failures (%d)', async (status) => {
    vi.mocked(getAlertCaseReportEvidence).mockRejectedValue(new ApiError('internal message', status));
    render(<CaseReportEvidence caseId={9} reportId={3} check={check} />);
    await userEvent.click(screen.getAllByRole('button', { name: '查看查询与结果' })[0]);
    const message = await screen.findByRole('alert');
    expect(message.textContent).toContain(status === 403 ? '访问权限' : status === 404 ? '来源已不可用' : '读取原始结果失败');
    expect(message.textContent).not.toContain('internal message');
  });

  it('renders nothing when there is no evidence check', () => {
    const view = render(<CaseReportEvidence caseId={9} reportId={3} />);
    expect(view.container).toBeEmptyDOMElement();
  });
});
