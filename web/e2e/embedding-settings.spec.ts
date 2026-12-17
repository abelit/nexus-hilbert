import { expect, test } from '@playwright/test';

test.use({ storageState: { cookies: [], origins: [] } });
for (const theme of ['light', 'dark']) {
  for (const width of [390, 768, 1280, 1920]) {
    test(`embedding settings ${theme} ${width}`, async ({ page }) => {
      const en = width === 768 || width === 1920;
      let saved: Record<string, string> = {};
      await page.setViewportSize({ width, height: 1000 });
      await page.addInitScript(({ theme, en }) => {
        localStorage.setItem('nexus-hilbert-theme-preference', theme);
        localStorage.setItem('nexus-hilbert-locale', en ? 'en-US' : 'zh-CN');
        localStorage.setItem('nexus-hilbert.auth', JSON.stringify({ state: { token: 'test-token', role: 'admin', email: 'e2e@example.com', refreshToken: null }, version: 0 }));
      }, { theme, en });
      await page.route('**/api/v1/**', async (route) => {
        const url = new URL(route.request().url());
        if (url.pathname === '/api/v1/system-settings') {
          const category = url.searchParams.get('category');
          const items = category === 'embedding'
            ? Object.entries(saved).map(([key, value]) => ({
                category: 'embedding',
                key,
                value: key === 'api_key' && value ? '••••••' : String(value ?? ''),
                sensitive: key === 'api_key',
                updated_at: '',
              }))
            : [];
          return route.fulfill({ json: { items, total: items.length } });
        }
        if (url.pathname.endsWith('/reveal')) return route.fulfill({ json: { value: 'test-only-key' } });
        if (url.pathname === '/api/v1/integrations/embedding/test') {
          const body = route.request().postDataJSON();
          expect(body.provider).toBe('openai');
          expect(body.base_url).toBe('https://dashscope.aliyuncs.com/compatible-mode/v1');
          expect(body.model).toBe('qwen3.7-text-embedding');
          expect(body.api_key).toBe('test-only-key');
          return route.fulfill({ json: { valid: true, code: 'ok', provider: 'openai', model: body.model, dim: 1024, latency_ms: 18, saved: false } });
        }
        if (url.pathname === '/api/v1/integrations/embedding/validate-and-save') {
          saved = route.request().postDataJSON();
          return route.fulfill({ json: { valid: true, code: 'ok', provider: saved.provider, model: saved.model, dim: 1024, latency_ms: 18, saved: true } });
        }
        await route.fulfill({ json: { items: [], total: 0, providers: [], models: [] } });
      });
      await page.goto('/settings/llm');
      const card = page.locator('section').filter({ has: page.getByRole('heading', { name: en ? 'Embedding model' : 'Embedding 模型', exact: true }) });
      await expect(card).toBeVisible();
      await card.scrollIntoViewIfNeeded();
      await card.getByRole('button', { name: en ? /Alibaba Bailian/ : /阿里云百炼/ }).click();
      await card.getByLabel(/^Model|^模型/).fill('qwen3.7-text-embedding');
      await card.getByLabel(/API Key/).fill('test-only-key');
      const probe = card.getByRole('button', { name: en ? 'Test configuration' : '测试配置', exact: true });
      const save = card.getByRole('button', { name: en ? 'Save' : '保存', exact: true });
      await expect(save).toBeEnabled();
      await probe.click();
      await expect(card.getByText(/1024/)).toBeVisible();
      await expect(save).toBeEnabled();
      await save.click();
      await expect.poll(() => saved.provider).toBe('openai');
      await expect.poll(() => saved.model).toBe('qwen3.7-text-embedding');
      await expect.poll(() => saved.tls_insecure).toBe(false);
      await expect(card.getByRole('button', { name: en ? 'Saved' : '已保存', exact: true })).toBeVisible();

      await card.scrollIntoViewIfNeeded();
      await page.screenshot({ path: `/tmp/nexus-hilbert-embedding-${theme}-${width}.png` });
      const box = await card.boundingBox();
      expect(box!.x).toBeGreaterThanOrEqual(0);
      expect(box!.x + box!.width).toBeLessThanOrEqual(width);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    });
  }
}
