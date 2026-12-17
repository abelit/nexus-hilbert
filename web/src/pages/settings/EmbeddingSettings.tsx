import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Check,
  Cpu,
  Eye,
  EyeOff,
  Loader2,
  PlugZap,
  Save,
  Server,
  Sparkles,
} from 'lucide-react';
import { ApiError } from '@/api/client';
import {
  listSettings,
  revealSetting,
  saveEmbeddingConfiguration,
  testEmbeddingConfiguration,
  type EmbeddingConfigurationProbeInput,
  type EmbeddingConfigurationProbeResult,
  type SystemSetting,
} from '@/api/settings';
import { Button, Card, Chip, Input, Label, Select } from '@/components/ui';
import { cn } from '@/lib/cn';
import { useI18n } from '@/i18n/locale';

type EmbeddingProvider = 'openai' | 'local';

type EmbeddingForm = {
  provider: EmbeddingProvider;
  base_url: string;
  api_key: string;
  model: string;
  tls_insecure: boolean;
  dim: number;
};

const EMBEDDING_KEYS = ['provider', 'base_url', 'api_key', 'model', 'dim', 'tls_insecure'] as const;

const LOCAL_MODELS = [
  { value: 'bge-small-zh-v1.5', label: 'bge-small-zh-v1.5 · 中英混合，512 维' },
  { value: 'bge-small-en-v1.5', label: 'bge-small-en-v1.5 · 英文，384 维' },
  { value: 'bge-base-en-v1.5', label: 'bge-base-en-v1.5 · 英文，768 维' },
  { value: 'all-minilm-l6-v2', label: 'all-minilm-l6-v2 · 英文，384 维' },
];

type EmbeddingPreset = {
  id: 'bailian' | 'openai' | 'custom' | 'local';
  labelZh: string;
  labelEn: string;
  badge: string;
  descZh: string;
  descEn: string;
  provider: EmbeddingProvider;
  baseURL: string;
  model: string;
};

const PRESETS: EmbeddingPreset[] = [
  {
    id: 'bailian',
    labelZh: '阿里云百炼',
    labelEn: 'Alibaba Bailian',
    badge: 'qwen3.7-text-embedding',
    descZh: 'DashScope OpenAI 兼容接口，需要 API Key',
    descEn: 'DashScope OpenAI-compatible API; API key required',
    provider: 'openai',
    baseURL: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'qwen3.7-text-embedding',
  },
  {
    id: 'openai',
    labelZh: 'OpenAI',
    labelEn: 'OpenAI',
    badge: 'text-embedding-3-small',
    descZh: 'OpenAI 官方接口，Base URL 留空',
    descEn: 'Official OpenAI endpoint; leave Base URL blank',
    provider: 'openai',
    baseURL: '',
    model: 'text-embedding-3-small',
  },
  {
    id: 'custom',
    labelZh: '自建 / 其他兼容服务',
    labelEn: 'Self-hosted / compatible',
    badge: 'Ollama · vLLM · TEI',
    descZh: '任意 OpenAI 兼容 /v1/embeddings 服务',
    descEn: 'Any OpenAI-compatible /v1/embeddings service',
    provider: 'openai',
    baseURL: '',
    model: '',
  },
  {
    id: 'local',
    labelZh: '内置本地模型',
    labelEn: 'Built-in local model',
    badge: 'BGE · MiniLM',
    descZh: '进程内 ONNX 推理，无需网络与 API Key',
    descEn: 'In-process ONNX inference; no network or API key',
    provider: 'local',
    baseURL: '',
    model: 'bge-small-zh-v1.5',
  },
];

const emptyForm: EmbeddingForm = {
  provider: 'openai',
  base_url: '',
  api_key: '',
  model: '',
  tls_insecure: false,
  dim: 0,
};

type ProbeState =
  | { kind: 'idle' }
  | { kind: 'testing' }
  | { kind: 'ok'; result: EmbeddingConfigurationProbeResult }
  | { kind: 'error'; result: EmbeddingConfigurationProbeResult };

function normalizeProvider(raw: string): EmbeddingProvider {
  const p = raw.trim().toLowerCase();
  return p === 'local' || p === 'fastembed' || p === 'onnx' ? 'local' : 'openai';
}

function payloadFor(form: EmbeddingForm): EmbeddingConfigurationProbeInput {
  return {
    provider: form.provider,
    base_url: form.provider === 'openai' ? form.base_url.trim() : '',
    api_key: form.provider === 'openai' ? form.api_key : '',
    model: form.model.trim(),
    tls_insecure: form.provider === 'openai' ? form.tls_insecure : false,
  };
}

function presetMatches(preset: EmbeddingPreset, form: EmbeddingForm): boolean {
  if (preset.provider === 'local') return form.provider === 'local';
  if (form.provider !== 'openai') return false;
  if (preset.id === 'custom') {
    return !PRESETS.some((other) => other.id !== 'custom' && other.provider === 'openai'
      && other.baseURL === form.base_url.trim() && other.model === form.model.trim());
  }
  return preset.baseURL === form.base_url.trim() && preset.model === form.model.trim();
}

export default function EmbeddingSettings() {
  const { tr } = useI18n();
  const [server, setServer] = useState<EmbeddingForm>(emptyForm);
  const [draft, setDraft] = useState<EmbeddingForm>(emptyForm);
  const [revealed, setRevealed] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [savedOk, setSavedOk] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [probe, setProbe] = useState<ProbeState>({ kind: 'idle' });
  const probeVersion = useRef(0);

  const refresh = useCallback(async () => {
    setLoading(true);
    setErr(null);
    try {
      const items = (await listSettings('embedding')).items as SystemSetting[];
      const next: EmbeddingForm = { ...emptyForm };
      for (const item of items) {
        if (!(EMBEDDING_KEYS as readonly string[]).includes(item.key)) continue;
        switch (item.key) {
          case 'provider':
            next.provider = normalizeProvider(item.value ?? '');
            break;
          case 'base_url':
            next.base_url = item.value ?? '';
            break;
          case 'model':
            next.model = item.value ?? '';
            break;
          case 'dim': {
            const dim = Number.parseInt(item.value ?? '', 10);
            next.dim = Number.isFinite(dim) && dim > 0 ? dim : 0;
            break;
          }
          case 'tls_insecure':
            next.tls_insecure = (item.value ?? '').trim().toLowerCase() === 'true';
            break;
          case 'api_key':
            break;
        }
      }
      const apiRow = items.find((item) => item.key === 'api_key');
      if (apiRow && (apiRow.value ?? '') !== '') {
        try {
          const real = await revealSetting('embedding', 'api_key');
          next.api_key = real.value ?? '';
        } catch {
          /* leave empty so user can paste a fresh key */
        }
      }
      if (next.provider === 'local' && !next.model) next.model = 'bge-small-zh-v1.5';
      setServer(next);
      setDraft(next);
      setRevealed(false);
    } catch (e) {
      setErr(e instanceof ApiError ? e.message : (e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const dirty =
    draft.provider !== server.provider ||
    draft.base_url !== server.base_url ||
    draft.api_key !== server.api_key ||
    draft.model !== server.model ||
    draft.tls_insecure !== server.tls_insecure;

  const configured = server.model.trim() !== '' && (
    server.provider === 'local' ||
    server.api_key.trim() !== '' ||
    server.base_url.trim() !== ''
  );

  const update = (patch: Partial<EmbeddingForm>) => {
    if (saving) return;
    probeVersion.current += 1;
    setProbe({ kind: 'idle' });
    setSavedOk(false);
    setDraft((current) => ({ ...current, ...patch }));
  };

  const applyPreset = (preset: EmbeddingPreset) => {
    if (preset.provider === 'local') {
      const model = LOCAL_MODELS.some((m) => m.value === draft.model) ? draft.model : preset.model;
      update({ provider: 'local', base_url: '', model, tls_insecure: false });
      return;
    }
    update({ provider: 'openai', base_url: preset.baseURL, model: preset.model });
  };

  const probeDraft = async () => {
    const version = probeVersion.current + 1;
    probeVersion.current = version;
    setProbe({ kind: 'testing' });
    setErr(null);
    setSavedOk(false);
    try {
      const result = await testEmbeddingConfiguration(payloadFor(draft));
      if (probeVersion.current !== version) return;
      setProbe(result.valid ? { kind: 'ok', result } : { kind: 'error', result });
    } catch (e) {
      if (probeVersion.current !== version) return;
      setProbe({
        kind: 'error',
        result: {
          valid: false,
          code: 'probe-request-failed',
          provider: draft.provider,
          model: draft.model.trim(),
          detail: e instanceof ApiError ? e.message : (e as Error).message,
          dim: 0,
          latency_ms: 0,
          saved: false,
        },
      });
    }
  };

  const submit = async () => {
    const version = probeVersion.current + 1;
    probeVersion.current = version;
    setSaving(true);
    setSavedOk(false);
    setErr(null);
    setProbe({ kind: 'testing' });
    try {
      const result = await saveEmbeddingConfiguration(payloadFor(draft));
      if (probeVersion.current !== version) return;
      if (!result.valid || !result.saved) {
        setProbe({ kind: 'error', result });
        return;
      }
      await refresh();
      setProbe({ kind: 'ok', result });
      setSavedOk(true);
    } catch (e) {
      if (probeVersion.current === version) {
        setProbe({
          kind: 'error',
          result: {
            valid: false,
            code: 'probe-request-failed',
            provider: draft.provider,
            model: draft.model.trim(),
            detail: e instanceof ApiError ? e.message : (e as Error).message,
            dim: 0,
            latency_ms: 0,
            saved: false,
          },
        });
      }
    } finally {
      setSaving(false);
    }
  };

  const needsKeyHint = draft.provider === 'openai' && (draft.base_url.trim() === '' || draft.base_url.includes('api.openai.com'));

  return (
    <Card className="p-5" data-testid="embedding-settings">
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <Sparkles size={14} className="text-zinc-400" />
        <h2 className="text-sm font-medium text-zinc-100">{tr('Embedding 模型', 'Embedding model')}</h2>
        {configured ? <Chip tone="success">{tr('已配置', 'Configured')}</Chip> : <Chip>{tr('未配置', 'Not configured')}</Chip>}
      </div>
      <p className="mb-4 text-[11px] text-zinc-500">
        {tr(
          '用于知识库与代码仓库（RAG）的向量生成。支持阿里云百炼、OpenAI 兼容接口、自建服务（Ollama / vLLM / TEI）和内置本地模型。保存前会实际调用模型并自动探测向量维度，保存后立即生效；更换模型后需重新同步知识库与代码仓库，旧向量不会自动转换。',
          'Generates vectors for the knowledge base and repositories (RAG). Supports Alibaba Bailian, OpenAI-compatible APIs, self-hosted services (Ollama / vLLM / TEI), and built-in local models. Save verifies the model and detects its vector dimension, then applies immediately. Changing models requires resyncing knowledge and repositories; existing vectors are not converted.',
        )}
      </p>

      {loading ? (
        <div className="flex h-24 items-center justify-center text-sm text-zinc-500">
          <Loader2 size={14} className="mr-2 animate-spin" /> {tr('加载中…', 'Loading…')}
        </div>
      ) : (
        <div className="space-y-4">
          <div>
            <Label className="mb-2 block text-xs text-zinc-400">{tr('模型来源', 'Model source')}</Label>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {PRESETS.map((preset) => {
                const active = presetMatches(preset, draft);
                const Icon = preset.provider === 'local' ? Cpu : Server;
                return (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => applyPreset(preset)}
                    aria-pressed={active}
                    className={cn(
                      'rounded-lg border p-3 text-left transition-colors',
                      active
                        ? 'border-emerald-700/60 bg-emerald-900/10'
                        : 'border-zinc-800 bg-zinc-950/40 hover:border-zinc-700',
                    )}
                  >
                    <span className="flex items-center gap-2">
                      <Icon size={13} className={active ? 'text-emerald-400' : 'text-zinc-500'} />
                      <span className="text-sm font-medium text-zinc-100">{tr(preset.labelZh, preset.labelEn)}</span>
                    </span>
                    <span className="mt-1 block rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
                      {preset.badge}
                    </span>
                    <span className="mt-1 block text-[11px] text-zinc-500">{tr(preset.descZh, preset.descEn)}</span>
                  </button>
                );
              })}
            </div>
          </div>

          {draft.provider === 'openai' ? (
            <>
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <EmbeddingField
                  label="Base URL"
                  hint={tr(
                    '留空 = OpenAI 官方端点；阿里云百炼填 https://dashscope.aliyuncs.com/compatible-mode/v1；自建服务填 OpenAI 兼容根路径（通常以 /v1 结尾）',
                    'Blank uses OpenAI; Alibaba Bailian uses https://dashscope.aliyuncs.com/compatible-mode/v1; self-hosted services use their OpenAI-compatible root (usually ending in /v1)',
                  )}
                  value={draft.base_url}
                  onChange={(v) => update({ base_url: v })}
                  placeholder="https://dashscope.aliyuncs.com/compatible-mode/v1"
                />
                <EmbeddingField
                  label={tr('模型', 'Model')}
                  hint={tr('填写提供商控制台中的模型 ID', 'Enter the model ID from the provider console')}
                  value={draft.model}
                  onChange={(v) => update({ model: v })}
                  placeholder="qwen3.7-text-embedding"
                />
                <div className="md:col-span-2">
                  <EmbeddingField
                    label="API Key"
                    hint={needsKeyHint
                      ? tr('必填；使用提供商控制台的 API Key', 'Required; use the API key from the provider console')
                      : tr('自建服务无需鉴权时可留空', 'Optional for keyless self-hosted services')}
                    sensitive
                    revealed={revealed}
                    onToggleReveal={() => setRevealed((v) => !v)}
                    value={draft.api_key}
                    onChange={(v) => update({ api_key: v })}
                    placeholder="sk-..."
                  />
                </div>
              </div>
              <div className="space-y-1">
                <label className="flex items-center gap-2 text-xs text-zinc-400">
                  <input
                    type="checkbox"
                    checked={draft.tls_insecure}
                    onChange={(event) => update({ tls_insecure: event.target.checked })}
                  />
                  {tr('跳过 TLS 校验（自签证书时勾选）', 'Skip TLS verification (for self-signed certificates)')}
                </label>
                {draft.tls_insecure && (
                  <p className="text-xs text-amber-500">
                    {tr('将不验证服务端证书，仅用于可信内网自建服务。测试和保存后的向量调用均生效。', 'Server certificates will not be verified. Use only for trusted internal services; applies to testing and saved embedding calls.')}
                  </p>
                )}
              </div>
            </>
          ) : (
            <div className="max-w-md space-y-2">
              <Label htmlFor="embedding-local-model" className="block text-xs text-zinc-400">
                {tr('本地模型', 'Local model')}
              </Label>
              <Select
                id="embedding-local-model"
                label={tr('本地模型', 'Local model')}
                value={draft.model || 'bge-small-zh-v1.5'}
                onValueChange={(v) => update({ model: v })}
                className="w-full"
              >
                {LOCAL_MODELS.map((model) => (
                  <option key={model.value} value={model.value}>{model.label}</option>
                ))}
              </Select>
              <p className="text-[11px] text-zinc-500">
                {tr(
                  '使用进程内 ONNX 推理（fastembed），无需联网与 API Key。模型缓存目录由部署环境变量 NEXUS_HILBERT_EMBEDDING_CACHE_DIR 控制。',
                  'Runs in-process ONNX inference (fastembed) without network or API key. The cache directory is controlled by NEXUS_HILBERT_EMBEDDING_CACHE_DIR.',
                )}
              </p>
            </div>
          )}

          {server.dim > 0 && (
            <p className="text-xs text-zinc-500">{tr(`当前向量维度：${server.dim}`, `Current vector dimension: ${server.dim}`)}</p>
          )}
        </div>
      )}

      <div className="mt-4 flex flex-wrap items-center gap-3">
        <Button
          onClick={() => void probeDraft()}
          disabled={saving || loading || probe.kind === 'testing' || draft.model.trim() === ''}
        >
          {probe.kind === 'testing' ? <Loader2 size={14} className="animate-spin" /> : <PlugZap size={14} />}
          <span>{probe.kind === 'testing' ? tr('检测中…', 'Testing…') : tr('测试配置', 'Test configuration')}</span>
        </Button>
        <Button
          variant="primary"
          onClick={() => void submit()}
          disabled={!dirty || saving || loading || probe.kind === 'testing' || draft.model.trim() === ''}
        >
          {savedOk && !dirty ? <Check size={14} /> : <Save size={14} />}
          <span>{saving
            ? tr('校验中…', 'Validating…')
            : savedOk && !dirty ? tr('已保存', 'Saved') : tr('保存', 'Save')}</span>
        </Button>
        <span className="text-xs text-zinc-500">
          {dirty ? tr('有未保存修改', 'Unsaved changes') : configured ? tr('配置已生效', 'Configuration active') : ''}
        </span>
        {err && <span className="break-all text-xs text-red-400">{err}</span>}
      </div>
      <EmbeddingProbeLine probe={probe} />
    </Card>
  );
}

function EmbeddingProbeLine({ probe }: { probe: ProbeState }) {
  const { tr } = useI18n();
  if (probe.kind === 'idle' || probe.kind === 'testing') return null;
  if (probe.kind === 'ok') {
    return (
      <p className="mt-3 text-xs text-emerald-500">
        ✓ {tr('配置可用', 'Configuration works')}
        {probe.result.model ? ` · ${probe.result.model}` : ''}
        {probe.result.dim > 0 ? tr(` · ${probe.result.dim} 维`, ` · ${probe.result.dim} dims`) : ''}
        {probe.result.latency_ms > 0 ? ` · ${probe.result.latency_ms} ms` : ''}
      </p>
    );
  }
  const copy = embeddingFailureCopy(probe.result.code);
  return (
    <div className="mt-3 space-y-1 text-xs">
      <p className="break-all text-red-500">
        ✗ {tr(copy.titleZh, copy.titleEn)}
        {probe.result.detail ? <span className="text-red-400"> · {probe.result.detail}</span> : null}
      </p>
      <p className="text-zinc-500">{tr(copy.hintZh, copy.hintEn)}</p>
    </div>
  );
}

function embeddingFailureCopy(code: string): { titleZh: string; titleEn: string; hintZh: string; hintEn: string } {
  const copies: Record<string, { titleZh: string; titleEn: string; hintZh: string; hintEn: string }> = {
    'unsupported-provider': { titleZh: '不支持的模型来源', titleEn: 'Unsupported provider', hintZh: '选择 OpenAI 兼容或内置本地模型后重试。', hintEn: 'Select an OpenAI-compatible or built-in local provider and retry.' },
    'missing-api-key': { titleZh: '缺少 API Key', titleEn: 'API key is missing', hintZh: '填写 API Key；自建服务无需鉴权时请填写 Base URL 并留空 Key。', hintEn: 'Enter a key; for keyless self-hosted services, set a Base URL and leave the key blank.' },
    'missing-model': { titleZh: '缺少模型', titleEn: 'Model is missing', hintZh: '填写要调用的 embedding 模型 ID。', hintEn: 'Enter the embedding model ID.' },
    'missing-base-url': { titleZh: '缺少 Base URL', titleEn: 'Base URL is missing', hintZh: '填写 OpenAI 兼容服务的根地址。', hintEn: 'Enter the OpenAI-compatible service root URL.' },
    'invalid-base-url': { titleZh: 'Base URL 格式错误', titleEn: 'Invalid Base URL', hintZh: '使用包含主机名的 http:// 或 https:// 地址，不要附带账号、查询参数或片段。', hintEn: 'Use an http:// or https:// URL with a host and no userinfo, query, or fragment.' },
    'authentication-failed': { titleZh: 'API Key 无效或已撤销', titleEn: 'API key was rejected', hintZh: '检查 Key 是否完整、属于当前服务，并确认未过期。', hintEn: 'Check that the key is complete, belongs to this service, and is not expired.' },
    'permission-denied': { titleZh: '账号没有模型访问权限', titleEn: 'Account lacks model access', hintZh: '确认账号已开通对应 embedding 模型。', hintEn: 'Confirm the account has access to this embedding model.' },
    'model-not-found': { titleZh: '模型不存在或名称错误', titleEn: 'Model was not found', hintZh: '核对模型 ID，例 qwen3.7-text-embedding / text-embedding-3-small。', hintEn: 'Verify the model ID, e.g. qwen3.7-text-embedding / text-embedding-3-small.' },
    'quota-exceeded': { titleZh: '额度或余额不足', titleEn: 'Quota or balance exhausted', hintZh: '检查账单与额度后重试。', hintEn: 'Check billing and quota, then retry.' },
    'rate-limited': { titleZh: '请求被限流', titleEn: 'Request was rate limited', hintZh: '稍后重试或检查服务限流配置。', hintEn: 'Retry later or check rate limits.' },
    timeout: { titleZh: '连接或模型响应超时', titleEn: 'Connection or model response timed out', hintZh: '检查网络、代理和服务负载；探测最长等待 20 秒。', hintEn: 'Check network, proxy, and service load; the probe waits up to 20 seconds.' },
    'request-canceled': { titleZh: '检测已取消', titleEn: 'Probe was canceled', hintZh: '保持页面打开并重新测试。', hintEn: 'Keep the page open and test again.' },
    'dns-failed': { titleZh: '域名解析失败', titleEn: 'DNS lookup failed', hintZh: '检查 Base URL 主机名与 Manager 所在环境的 DNS。', hintEn: 'Check the Base URL hostname and DNS available to the Manager.' },
    'connection-failed': { titleZh: '无法建立连接', titleEn: 'Could not connect', hintZh: '检查地址、端口、防火墙、代理以及服务是否启动。', hintEn: 'Check address, port, firewall, proxy, and whether the service is running.' },
    'tls-failed': { titleZh: 'TLS 证书校验失败', titleEn: 'TLS certificate validation failed', hintZh: '检查证书链与域名；可信内网自签证书可勾选跳过 TLS 校验。', hintEn: 'Check certificate chain and hostname; for trusted self-signed services, opt into skipping TLS verification.' },
    'endpoint-not-found': { titleZh: 'Embeddings 端点不存在', titleEn: 'Embeddings endpoint not found', hintZh: '检查 Base URL 是否指向 OpenAI 兼容 API 根路径（通常以 /v1 结尾）。', hintEn: 'Check that Base URL points to an OpenAI-compatible API root (usually ending in /v1).' },
    'provider-unavailable': { titleZh: '模型服务暂时不可用', titleEn: 'Provider is temporarily unavailable', hintZh: '稍后重试并检查服务状态。', hintEn: 'Retry later and check the service status.' },
    'invalid-request': { titleZh: '服务拒绝了请求参数', titleEn: 'Provider rejected the request', hintZh: '检查模型是否支持 /embeddings 以及 Base URL 是否匹配。', hintEn: 'Check that the model supports /embeddings and the Base URL matches.' },
    'invalid-response': { titleZh: '返回格式不是兼容的向量响应', titleEn: 'Provider returned an incompatible response', hintZh: '确认端点实现 OpenAI 兼容的 /embeddings 响应格式。', hintEn: 'Confirm the endpoint implements the OpenAI-compatible /embeddings response shape.' },
    'dimension-mismatch': { titleZh: '向量维度不匹配', titleEn: 'Vector dimension mismatch', hintZh: '使用探测到的实际维度后重试。', hintEn: 'Retry using the detected vector dimension.' },
    'vector-store-incompatible': { titleZh: '向量库与当前维度不兼容', titleEn: 'Vector store is incompatible with this dimension', hintZh: 'Qdrant 集合已有旧维度向量。请先备份并清空知识库集合，或选择相同维度的模型后再保存。', hintEn: 'The Qdrant collection already has vectors with another dimension. Back up and clear the collection, or choose a model with a matching dimension.' },
    'probe-request-failed': { titleZh: 'Manager 检测请求失败', titleEn: 'Manager probe request failed', hintZh: '检查 Manager 状态和当前登录权限后重试。', hintEn: 'Check Manager health and permissions, then retry.' },
    'upstream-error': { titleZh: '模型服务返回未知错误', titleEn: 'Provider returned an unknown error', hintZh: '根据上游详情检查服务状态。', hintEn: 'Use the upstream detail to check service status.' },
  };
  return copies[code] ?? copies['upstream-error'];
}

function EmbeddingField({
  label,
  hint,
  value,
  onChange,
  placeholder,
  sensitive,
  revealed,
  onToggleReveal,
}: {
  label: string;
  hint?: string;
  value: string;
  onChange(v: string): void;
  placeholder?: string;
  sensitive?: boolean;
  revealed?: boolean;
  onToggleReveal?: () => void;
}) {
  const inputType = sensitive ? (revealed ? 'text' : 'password') : 'text';
  return (
    <Label className="block">
      <span className="mb-1 flex items-center gap-1.5 text-xs text-zinc-400">
        {label}
        {sensitive && (
          <span className="rounded border border-amber-700/50 bg-amber-900/20 px-1 text-[10px] text-amber-300">
            sensitive
          </span>
        )}
      </span>
      <div className="relative">
        <Input
          type={inputType}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          className={cn('w-full', sensitive && 'pr-9')}
          autoComplete="off"
        />
        {sensitive && onToggleReveal && (
          <Button variant="subtle" size="sm"
            type="button"
            onClick={onToggleReveal}
            tabIndex={-1}
            aria-label={revealed ? 'Hide' : 'Show'}
            className="absolute right-2 top-1/2 -translate-y-1/2 p-1"
          >
            {revealed ? <EyeOff size={14} /> : <Eye size={14} />}
          </Button>
        )}
      </div>
      {hint && <span className="mt-1 block text-[11px] text-zinc-500">{hint}</span>}
    </Label>
  );
}
