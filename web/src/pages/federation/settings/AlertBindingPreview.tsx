import { useState } from 'react';

import { Button, Chip, Label, Textarea } from '@/components/ui';
import { useDialogs } from '@/components/ui/useDialogs';
import { ApiError } from '@/api/client';
import { useI18n } from '@/i18n/locale';
import {
  previewAlertBinding,
  type AlertBindingDefinition,
  type AlertBindingPreviewAlertError,
  type AlertBindingPreviewResult,
  type AlertBindingTestSendResult,
} from '@/api/alertBindings';
import { SAMPLE_ALERT_PAYLOAD } from './alertPaths';

type FieldError = { field?: string; reason: string };

function extractFieldErrors(payload: unknown): FieldError[] {
  if (!payload || typeof payload !== 'object') return [];
  const raw = (payload as { errors?: unknown }).errors;
  if (!Array.isArray(raw)) return [];
  return raw.map((item) => {
    if (typeof item === 'string') return { reason: item };
    if (item && typeof item === 'object') {
      const obj = item as { field?: unknown; reason?: unknown; message?: unknown };
      return {
        field: typeof obj.field === 'string' ? obj.field : undefined,
        reason:
          typeof obj.reason === 'string'
            ? obj.reason
            : typeof obj.message === 'string'
              ? obj.message
              : JSON.stringify(item),
      };
    }
    return { reason: String(item) };
  });
}

function describePreviewError(error: AlertBindingPreviewAlertError): string {
  if (typeof error === 'string') return error;
  const field = error.field?.trim();
  const reason = error.reason?.trim() ?? '';
  if (field && reason) return `${field}: ${reason}`;
  return field || reason || JSON.stringify(error);
}

function formatFormDataJson(raw: unknown): string {
  if (typeof raw === 'string') return raw;
  if (raw === null || raw === undefined) return '';
  try {
    return JSON.stringify(raw) ?? String(raw);
  } catch {
    return String(raw);
  }
}

export function AlertBindingPreview({
  definition,
  payloadText: controlledPayloadText,
  onPayloadChange,
  hidePayloadInput = false,
  onResultChange,
  previewDisabledReason,
  testSend,
}: {
  definition: AlertBindingDefinition;
  payloadText?: string;
  onPayloadChange?(value: string): void;
  hidePayloadInput?: boolean;
  onResultChange?(result: AlertBindingPreviewResult | null): void;
  previewDisabledReason?: string;
  testSend?: {
    disabledReason?: string;
    publishedVersion?: number;
    onSend(payload: unknown): Promise<AlertBindingTestSendResult>;
  };
}) {
  const { tr } = useI18n();
  const { confirmAction, dialog } = useDialogs();
  const [localPayloadText, setLocalPayloadText] = useState('');
  const payloadText = controlledPayloadText ?? localPayloadText;
  const setPayloadText = (value: string) => {
    if (onPayloadChange) onPayloadChange(value);
    else setLocalPayloadText(value);
  };
  const [result, setResult] = useState<AlertBindingPreviewResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<FieldError[]>([]);
  const [notConfigured, setNotConfigured] = useState(false);
  const [previewing, setPreviewing] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testError, setTestError] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<AlertBindingTestSendResult | null>(null);

  function parsePayload(): { payload: unknown | null; error: string | null } {
    let payload: unknown;
    try {
      payload = JSON.parse(payloadText);
    } catch {
      return { payload: null, error: tr('载荷必须是合法 JSON。', 'Payload must be valid JSON.') };
    }
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) {
      return {
        payload: null,
        error: tr(
          '载荷必须是 Alertmanager webhook JSON 对象。',
          'Payload must be an Alertmanager webhook JSON object.',
        ),
      };
    }
    return { payload, error: null };
  }

  async function runPreview() {
    if (previewing || notConfigured) return;
    const parsed = parsePayload();
    if (parsed.error) {
      setError(parsed.error);
      setFieldErrors([]);
      setResult(null);
      onResultChange?.(null);
      return;
    }
    const payload = parsed.payload;

    setPreviewing(true);
    setError(null);
    setFieldErrors([]);
    setResult(null);
    onResultChange?.(null);
    try {
      const res = await previewAlertBinding(definition, payload);
      const normalized: AlertBindingPreviewResult = {
        results: Array.isArray(res?.results) ? res.results : [],
        warnings: Array.isArray(res?.warnings) ? res.warnings : [],
      };
      setResult(normalized);
      onResultChange?.(normalized);
    } catch (e) {
      setResult(null);
      onResultChange?.(null);
      if (e instanceof ApiError) {
        if (e.status === 409 || e.code === 'morse_connection_not_configured') {
          setNotConfigured(true);
          setError(
            tr(
              '请先在外部数据源配置 nexus-morse 告警源连接',
              'Configure the nexus-morse alert source connection under Federated sources first',
            ),
          );
        } else if (e.status === 400) {
          setFieldErrors(extractFieldErrors(e.payload));
          setError(
            e.message || tr('映射校验失败', 'Mapping validation failed'),
          );
        } else if (e.status === 502) {
          setError(`${tr('Morse 上游错误：', 'Morse upstream error: ')}${e.message}`);
        } else if (e.status === 504) {
          setError(`${tr('预览超时，请稍后重试：', 'Preview timed out, try again later: ')}${e.message}`);
        } else {
          setError(e.message);
        }
      } else {
        setError((e as Error).message);
      }
    } finally {
      setPreviewing(false);
    }
  }

  async function runTestSend() {
    if (!testSend || testing || testSend.disabledReason) return;
    const parsed = parsePayload();
    if (parsed.error) {
      setTestError(parsed.error);
      setTestResult(null);
      return;
    }
    const versionLabel = testSend.publishedVersion
      ? tr(`已发布版本 v${testSend.publishedVersion}`, `published version v${testSend.publishedVersion}`)
      : tr('已发布版本', 'the published version');
    const payloadRecord = parsed.payload as Record<string, unknown>;
    const alertCount = Array.isArray(payloadRecord.alerts) ? payloadRecord.alerts.length : 1;
    const confirmed = await confirmAction(
      tr(
        `将通过${versionLabel}真实发送 ${alertCount} 条告警到宜搭，并创建对应的测试流程实例。\n\n发送时会生成新的告警唯一标识、把告警状态设为 firing，并在标题前加「[测试] 」。是否继续？`,
        `This will send ${alertCount} real test alert(s) through ${versionLabel} and create corresponding Yida process instances.\n\nEach test alert gets a fresh unique identifier, status=firing, and a "[测试] " title prefix. Continue?`,
      ),
    );
    if (!confirmed) return;
    setTesting(true);
    setTestError(null);
    setTestResult(null);
    try {
      const res = await testSend.onSend(parsed.payload);
      setTestResult({
        binding_key: res?.binding_key ?? '',
        binding_version: Number(res?.binding_version ?? 0),
        results: Array.isArray(res?.results) ? res.results : [],
      });
    } catch (e) {
      if (e instanceof ApiError) {
        if (e.status === 409 && (e.code === 'morse_connection_not_configured' || e.code === 'morse_not_configured')) {
          setNotConfigured(true);
          setTestError(
            tr(
              '请先在外部数据源配置 nexus-morse 告警源连接',
              'Configure the nexus-morse alert source connection under Federated sources first',
            ),
          );
        } else if (e.status === 502) {
          setTestError(`${tr('测试发送失败：', 'Test send failed: ')}${e.message}`);
        } else if (e.status === 504) {
          setTestError(`${tr('测试发送超时，请稍后重试：', 'Test send timed out, try again later: ')}${e.message}`);
        } else {
          setTestError(e.message);
        }
      } else {
        setTestError((e as Error).message);
      }
    } finally {
      setTesting(false);
    }
  }

  return (
    <div className="space-y-3">
      {!hidePayloadInput && (
        <div>
          <Label htmlFor="ab-preview-payload">{tr('Alertmanager 载荷 JSON', 'Alertmanager payload JSON')}</Label>
          <Textarea
            id="ab-preview-payload"
            rows={8}
            value={payloadText}
            onChange={(e) => setPayloadText(e.target.value)}
            placeholder={SAMPLE_ALERT_PAYLOAD}
            className="mt-1 font-mono text-[11px]"
          />
        </div>
      )}
      <div className="flex items-center gap-2">
        <Button
          variant="primary"
          size="sm"
          type="button"
          onClick={() => void runPreview()}
          disabled={previewing || notConfigured || Boolean(previewDisabledReason)}
        >
          {previewing ? tr('预览中…', 'Previewing…') : tr('预览', 'Preview')}
        </Button>
        {testSend && (
          <Button
            variant="outline"
            size="sm"
            type="button"
            onClick={() => void runTestSend()}
            disabled={testing || Boolean(testSend.disabledReason)}
          >
            {testing ? tr('发送中…', 'Sending…') : tr('测试发送', 'Send test')}
          </Button>
        )}
        {previewDisabledReason && (
          <span className="text-xs text-amber-300">{previewDisabledReason}</span>
        )}
        {testSend?.disabledReason && testSend.disabledReason !== previewDisabledReason && (
          <span className="text-xs text-amber-300">{testSend.disabledReason}</span>
        )}
        {testSend && !testSend.disabledReason && testSend.publishedVersion ? (
          <span className="text-xs text-text-faint">
            {tr(
              `测试发送使用已发布版本 v${testSend.publishedVersion}`,
              `Test send uses published version v${testSend.publishedVersion}`,
            )}
          </span>
        ) : null}
        {notConfigured && (
          <span className="text-xs text-amber-300">
            {tr('预览不可用，请先配置 Morse 连接。', 'Preview unavailable until the Morse connection is configured.')}
          </span>
        )}
      </div>

      {error && (
        <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
          <div>{error}</div>
          {fieldErrors.length > 0 && (
            <ul className="mt-1 list-inside list-disc space-y-0.5">
              {fieldErrors.map((item, index) => (
                <li key={`${item.field ?? 'error'}-${index}`}>
                  {item.field ? `${item.field}: ` : ''}{item.reason}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      {testError && (
        <div role="alert" className="rounded-md border border-red-500/40 bg-red-500/5 px-3 py-2 text-xs text-red-300">
          {testError}
        </div>
      )}

      {testResult && (
        <div className="space-y-2">
          {testResult.results.length === 0 ? (
            <div className="rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs text-amber-300">
              {tr(
                '没有产生投递结果，未创建宜搭实例（可能未匹配当前绑定或被跳过）。',
                'No delivery result was returned; no Yida instance was created (it may not match the binding or was skipped).',
              )}
            </div>
          ) : (
            testResult.results.map((item, index) => {
              const status = item.notify_status || item.status || '—';
              const ok = status === 'success';
              return (
                <div
                  key={`${item.alert_id ?? item.form_instance_id ?? index}`}
                  className="space-y-1 rounded-md border border-zinc-800 bg-zinc-900/60 p-3 text-xs"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <Chip tone={ok ? 'success' : 'danger'}>{status}</Chip>
                    {item.binding_version ? (
                      <span className="text-text-muted">v{item.binding_version}</span>
                    ) : null}
                  </div>
                  {item.form_instance_id && (
                    <div className="break-all font-mono text-[11px] text-text">
                      {tr('宜搭实例 ID：', 'Yida instance ID: ')}
                      {item.form_instance_id}
                    </div>
                  )}
                  {item.alert_id && (
                    <div className="break-all font-mono text-[11px] text-text-muted">
                      {tr('告警 ID：', 'Alert ID: ')}
                      {item.alert_id}
                    </div>
                  )}
                  {item.reason && <div className="text-amber-300">{item.reason}</div>}
                </div>
              );
            })
          )}
        </div>
      )}

      {result && (
        <div className="space-y-2">
          {result.warnings.length > 0 && (
            <div className="rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs text-amber-300">
              <ul className="list-inside list-disc space-y-0.5">
                {result.warnings.map((warning, index) => (
                  <li key={`warning-${index}`}>{warning}</li>
                ))}
              </ul>
            </div>
          )}
          {result.results.length === 0 ? (
            <p className="text-xs text-text-faint">
              {tr(
                '没有预览结果。请确认载荷包含非空 alerts 数组，并已选择至少一条告警。',
                'No preview results. Check that the payload has a non-empty alerts array and at least one alert is selected.',
              )}
            </p>
          ) : (
            result.results.map((item) => {
              const itemErrors = Array.isArray(item.errors)
                ? item.errors.map(describePreviewError)
                : [];
              return (
                <div
                  key={`${item.alert_index}-${item.fingerprint}`}
                  className="rounded-md border border-zinc-800 bg-zinc-900/60 p-3 text-xs"
                >
                  <div className="mb-2 flex flex-wrap items-center gap-2">
                    <span className="font-mono text-text">#{item.alert_index}</span>
                    <span className="font-mono text-[11px] text-text-muted">{item.fingerprint || '—'}</span>
                    {item.matched ? (
                      <Chip tone="success">{tr('匹配', 'Matched')}</Chip>
                    ) : (
                      <Chip>{tr('未匹配', 'Not matched')}</Chip>
                    )}
                  </div>
                  {item.form_data_json !== undefined &&
                    item.form_data_json !== null &&
                    item.form_data_json !== '' && (
                      <pre className="overflow-x-auto rounded bg-black/30 p-2 font-mono text-[11px] text-text-muted">
                        {formatFormDataJson(item.form_data_json)}
                      </pre>
                    )}
                  {itemErrors.length > 0 && (
                    <ul className="mt-2 list-inside list-disc space-y-0.5 text-red-300">
                      {itemErrors.map((message, index) => (
                        <li key={`err-${index}`}>{message}</li>
                      ))}
                    </ul>
                  )}
                </div>
              );
            })
          )}
        </div>
      )}
      {dialog}
    </div>
  );
}
