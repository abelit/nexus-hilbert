import { useState } from 'react';

import { Button, Chip, Label, Textarea } from '@/components/ui';
import { ApiError } from '@/api/client';
import { useI18n } from '@/i18n/locale';
import {
  previewAlertBinding,
  type AlertBindingDefinition,
  type AlertBindingPreviewAlertError,
  type AlertBindingPreviewResult,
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
}: {
  definition: AlertBindingDefinition;
  payloadText?: string;
  onPayloadChange?(value: string): void;
  hidePayloadInput?: boolean;
  onResultChange?(result: AlertBindingPreviewResult | null): void;
}) {
  const { tr } = useI18n();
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

  async function runPreview() {
    if (previewing || notConfigured) return;
    let payload: unknown;
    try {
      payload = JSON.parse(payloadText);
    } catch {
      setError(tr('载荷必须是合法 JSON。', 'Payload must be valid JSON.'));
      setFieldErrors([]);
      setResult(null);
      onResultChange?.(null);
      return;
    }
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) {
      setError(tr('载荷必须是 Alertmanager webhook JSON 对象。', 'Payload must be an Alertmanager webhook JSON object.'));
      setFieldErrors([]);
      setResult(null);
      onResultChange?.(null);
      return;
    }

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
          disabled={previewing || notConfigured}
        >
          {previewing ? tr('预览中…', 'Previewing…') : tr('预览', 'Preview')}
        </Button>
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
            <p className="text-xs text-text-faint">{tr('没有预览结果。', 'No preview results.')}</p>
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
    </div>
  );
}
