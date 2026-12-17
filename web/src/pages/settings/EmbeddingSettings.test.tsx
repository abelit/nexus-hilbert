import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';

import EmbeddingSettings from './EmbeddingSettings';
import { server } from '@/test/msw-server';

type SettingRow = {
  category: string;
  key: string;
  value: string;
  sensitive: boolean;
  updated_at: string;
};

const now = '2026-12-18T00:00:00Z';
const embeddingKeys = ['provider', 'base_url', 'api_key', 'model', 'dim', 'tls_insecure'];

function rowsFrom(values: Record<string, string>): SettingRow[] {
  return Object.entries(values).map(([key, value]) => ({
    category: 'embedding',
    key,
    value: key === 'api_key' && value ? '••••' : value,
    sensitive: key === 'api_key',
    updated_at: now,
  }));
}

async function renderCard() {
  let view!: ReturnType<typeof render>;
  await act(async () => {
    view = render(<EmbeddingSettings />);
  });
  return view;
}

async function card() {
  const heading = await screen.findByRole('heading', { name: 'Embedding 模型' });
  return within(heading.closest('section')!);
}

beforeEach(() => {
  localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
});

describe('EmbeddingSettings', () => {
  it('configures Alibaba Bailian, probes, and saves the detected dimension', async () => {
    let rows: SettingRow[] = [];
    let probeBody: Record<string, unknown> | null = null;
    let saveBody: Record<string, unknown> | null = null;
    server.use(
      http.get('/api/v1/system-settings', ({ request }) => {
        const category = new URL(request.url).searchParams.get('category');
        return HttpResponse.json({ items: category === 'embedding' ? rows : [], total: rows.length });
      }),
      http.get('/api/v1/system-settings/embedding/api_key/reveal', () => HttpResponse.json({ value: 'sk-test' })),
      http.post('/api/v1/integrations/embedding/test', async ({ request }) => {
        probeBody = await request.json() as Record<string, unknown>;
        return HttpResponse.json({
          valid: true, code: 'ok', provider: 'openai', model: 'qwen3.7-text-embedding', dim: 1024, latency_ms: 17, saved: false,
        });
      }),
      http.post('/api/v1/integrations/embedding/validate-and-save', async ({ request }) => {
        saveBody = await request.json() as Record<string, unknown>;
        rows = rowsFrom({
          provider: 'openai',
          base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
          api_key: 'sk-test',
          model: 'qwen3.7-text-embedding',
          dim: '1024',
          tls_insecure: 'false',
        });
        return HttpResponse.json({
          valid: true, code: 'ok', provider: 'openai', model: 'qwen3.7-text-embedding', dim: 1024, latency_ms: 17, saved: true,
        });
      }),
    );

    await renderCard();
    const view = await card();
    await waitFor(() => expect(view.getByRole('button', { name: /阿里云百炼/ })).toBeInTheDocument());
    await userEvent.click(view.getByRole('button', { name: /阿里云百炼/ }));
    expect(view.getByLabelText(/^Base URL/)).toHaveValue('https://dashscope.aliyuncs.com/compatible-mode/v1');
    expect(view.getByLabelText(/^模型/)).toHaveValue('qwen3.7-text-embedding');
    await userEvent.type(view.getByLabelText(/API Key/), 'sk-test');

    await userEvent.click(view.getByRole('button', { name: '测试配置' }));
    expect(await view.findByText(/1024 维/)).toBeInTheDocument();
    expect(probeBody).toEqual({
      provider: 'openai',
      base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
      api_key: 'sk-test',
      model: 'qwen3.7-text-embedding',
      tls_insecure: false,
    });

    await userEvent.click(view.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(saveBody).toEqual(probeBody));
    expect(await view.findByRole('button', { name: '已保存' })).toBeDisabled();
    expect(view.getByText(/当前向量维度：1024/)).toBeInTheDocument();
  });

  it('supports a keyless self-hosted endpoint with TLS opt-in', async () => {
    let saveBody: Record<string, unknown> | null = null;
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({ items: [], total: 0 })),
      http.post('/api/v1/integrations/embedding/validate-and-save', async ({ request }) => {
        saveBody = await request.json() as Record<string, unknown>;
        return HttpResponse.json({
          valid: true, code: 'ok', provider: 'openai', model: 'bge-m3', dim: 1024, latency_ms: 12, saved: true,
        });
      }),
    );

    await renderCard();
    const view = await card();
    await waitFor(() => expect(view.getByRole('button', { name: /自建/ })).toBeInTheDocument());
    await userEvent.click(view.getByRole('button', { name: /自建/ }));
    await userEvent.type(view.getByLabelText(/^Base URL/), 'https://embed.internal/v1');
    await userEvent.type(view.getByLabelText(/^模型/), 'bge-m3');
    await userEvent.click(view.getByLabelText(/跳过 TLS 校验/));
    await userEvent.click(view.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveBody).toEqual({
      provider: 'openai',
      base_url: 'https://embed.internal/v1',
      api_key: '',
      model: 'bge-m3',
      tls_insecure: true,
    }));
    expect(await view.findByText(/bge-m3 · 1024 维/)).toBeInTheDocument();
  });

  it('saves the built-in local model provider', async () => {
    let saveBody: Record<string, unknown> | null = null;
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({ items: [], total: 0 })),
      http.post('/api/v1/integrations/embedding/validate-and-save', async ({ request }) => {
        saveBody = await request.json() as Record<string, unknown>;
        return HttpResponse.json({
          valid: true, code: 'ok', provider: 'local', model: saveBody.model, dim: 512, latency_ms: 30, saved: true,
        });
      }),
    );

    await renderCard();
    const view = await card();
    await waitFor(() => expect(view.getByRole('button', { name: /内置本地模型/ })).toBeInTheDocument());
    await userEvent.click(view.getByRole('button', { name: /内置本地模型/ }));
    await userEvent.click(view.getByRole('combobox', { name: '本地模型' }));
    await userEvent.click(await screen.findByRole('option', { name: /bge-small-en-v1.5/ }));
    await userEvent.click(view.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveBody).toEqual({
      provider: 'local',
      base_url: '',
      api_key: '',
      model: 'bge-small-en-v1.5',
      tls_insecure: false,
    }));
    expect(await view.findByText(/bge-small-en-v1.5 · 512 维/)).toBeInTheDocument();
  });

  it('shows a localized failure and preserves the draft when authentication fails', async () => {
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({ items: [], total: 0 })),
      http.post('/api/v1/integrations/embedding/validate-and-save', () => HttpResponse.json({
        valid: false,
        code: 'authentication-failed',
        provider: 'openai',
        model: 'qwen3.7-text-embedding',
        detail: 'invalid api key',
        dim: 0,
        latency_ms: 9,
        saved: false,
      })),
    );

    await renderCard();
    const view = await card();
    await waitFor(() => expect(view.getByRole('button', { name: /阿里云百炼/ })).toBeInTheDocument());
    await userEvent.click(view.getByRole('button', { name: /阿里云百炼/ }));
    await userEvent.type(view.getByLabelText(/API Key/), 'sk-wrong');
    await userEvent.click(view.getByRole('button', { name: '保存' }));

    expect(await view.findByText(/API Key 无效或已撤销/)).toBeInTheDocument();
    expect(view.getByText(/invalid api key/)).toBeInTheDocument();
    expect(view.getByLabelText(/API Key/)).toHaveValue('sk-wrong');
    expect(view.getByRole('button', { name: '保存' })).toBeEnabled();
  });

  it('loads saved configuration and reveals the masked API key for admins', async () => {
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({
        items: rowsFrom({
          provider: 'openai', base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
          api_key: 'sk-saved', model: 'qwen3.7-text-embedding', dim: '1024', tls_insecure: 'false',
        }),
        total: embeddingKeys.length,
      })),
      http.get('/api/v1/system-settings/embedding/api_key/reveal', () => HttpResponse.json({ value: 'sk-saved' })),
    );

    await renderCard();
    const view = await card();
    await waitFor(() => expect(view.getByLabelText(/^模型/)).toHaveValue('qwen3.7-text-embedding'));
    expect(view.getByLabelText(/API Key/)).toHaveValue('sk-saved');
    expect(view.getByText(/当前向量维度：1024/)).toBeInTheDocument();
    expect(view.queryByRole('button', { name: /保存/ })).toBeDisabled();
  });
});
