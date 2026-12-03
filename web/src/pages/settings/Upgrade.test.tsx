import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';

import SettingsUpgrade from './Upgrade';
import { server } from '@/test/msw-server';

const amd64Command = [
  'curl -fL -O https://artifacts.aiops.cgzair.com/dl/nexus-hilbert-v0.11.1-linux-amd64.tar.xz || wget https://artifacts.aiops.cgzair.com/dl/nexus-hilbert-v0.11.1-linux-amd64.tar.xz',
  'tar xf nexus-hilbert-v0.11.1-linux-amd64.tar.xz && cd nexus-hilbert-v0.11.1-linux-amd64',
  'sudo ./upgrade.sh',
].join('\n');

const arm64Command = amd64Command.replace(/amd64/g, 'arm64');
const autoCommand = 'auto-detect command';

describe('SettingsUpgrade', () => {
  beforeEach(() => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    server.use(
      http.get('/api/v1/system-settings', () => HttpResponse.json({ items: [], total: 0 })),
      http.post('/api/v1/system/upgrade/check', () =>
        HttpResponse.json({
          current_version: 'v0.11.0',
          latest_version: 'v0.11.1',
          update_available: true,
          comparison_supported: true,
          checked_at: '2026-08-04T08:00:00Z',
          commands: [
            {
              id: 'linux-amd64',
              label: 'Linux amd64',
              arch: 'linux-amd64',
              command: amd64Command,
            },
            {
              id: 'linux-arm64',
              label: 'Linux arm64',
              arch: 'linux-arm64',
              command: arm64Command,
            },
            {
              id: 'auto',
              label: 'Auto-detect Linux arch',
              arch: 'linux',
              command: autoCommand,
            },
          ],
        }),
      ),
    );
  });

  it('按照原页面展示 AMD64、ARM64 和自动识别命令', async () => {
    render(<SettingsUpgrade />);

    expect(await screen.findByLabelText('版本元数据地址')).toBeInTheDocument();
    expect(await screen.findByText('Linux amd64 服务器')).toBeInTheDocument();
    expect(screen.getByText('Linux arm64 服务器')).toBeInTheDocument();
    expect(screen.getByText('自动识别 Linux 架构')).toBeInTheDocument();
    expect(screen.getByText((_, element) => (
      element?.tagName === 'CODE' && element.textContent === amd64Command
    ))).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: '复制命令' })).toHaveLength(3);
    const labels = screen.getAllByText(
      /Linux (amd64|arm64) 服务器|自动识别 Linux 架构/,
    );
    expect(labels.map((node) => node.textContent)).toEqual([
      'Linux amd64 服务器',
      'Linux arm64 服务器',
      '自动识别 Linux 架构',
    ]);
  });

  it('发布源不可达时显示友好提示并保留原始错误', async () => {
    server.use(
      http.post('/api/v1/system/upgrade/check', () =>
        HttpResponse.json(
          {
            error:
              'fetch latest release: https://api.github.com/repos/abelit/nexus-hilbert/releases/latest: dial tcp 20.205.243.168:443: connect: connection refused',
            code: 'upstream',
          },
          { status: 502 },
        ),
      ),
    );

    render(<SettingsUpgrade />);

    expect(await screen.findByLabelText('版本元数据地址')).toBeInTheDocument();
    expect(await screen.findByText('无法获取最新版本')).toBeInTheDocument();
    expect(
      screen.getByText(/dial tcp 20\.205\.243\.168:443: connect: connection refused/),
    ).toBeInTheDocument();
  });

  it('保存界面配置的发布源并回写设置', async () => {
    const puts: Array<{ category: string; key: string; value: string }> = [];
    let checks = 0;
    server.use(
      http.post('/api/v1/system/upgrade/check', () => {
        checks += 1;
        return HttpResponse.json({
          current_version: 'v0.11.0',
          latest_version: 'v0.11.1',
          update_available: true,
          comparison_supported: true,
          checked_at: '2026-08-04T08:00:00Z',
          commands: [],
        });
      }),
      http.put('/api/v1/system-settings/:category/:key', async ({ request, params }) => {
        const body = (await request.json()) as { value: string };
        puts.push({
          category: String(params.category),
          key: String(params.key),
          value: body.value,
        });
        return HttpResponse.json({
          category: params.category,
          key: params.key,
          value: body.value,
          sensitive: false,
          updated_at: '',
        });
      }),
    );
    const user = userEvent.setup();
    render(<SettingsUpgrade />);

    await user.type(
      await screen.findByLabelText('版本元数据地址'),
      'https://mirror.example.com/nexus-hilbert/latest.json',
    );
    await user.type(
      screen.getByLabelText('下载基址'),
      'https://mirror.example.com/nexus-hilbert/releases/download',
    );
    await user.click(screen.getByRole('button', { name: '保存发布源' }));

    expect(await screen.findByText('已保存')).toBeInTheDocument();
    await waitFor(() => expect(checks).toBe(2));
    expect(puts).toEqual([
      {
        category: 'upgrade',
        key: 'release_api_urls',
        value: 'https://mirror.example.com/nexus-hilbert/latest.json',
      },
      {
        category: 'upgrade',
        key: 'download_base',
        value: 'https://mirror.example.com/nexus-hilbert/releases/download',
      },
    ]);
  });
});
