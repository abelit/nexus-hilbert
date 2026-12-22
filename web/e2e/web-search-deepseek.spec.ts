import { expect, test } from '@playwright/test';

test.use({ storageState: { cookies: [], origins: [] } });
for (const theme of ['light', 'dark']) {
  for (const width of [390, 768, 1280, 1920]) {
    test(`deepseek search settings ${theme} ${width}`, async ({ page }) => {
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
          const items = url.searchParams.get('category') === 'websearch'
            ? Object.entries(saved).map(([key, value]) => ({ category: 'websearch', key, value })) : [];
          return route.fulfill({ json: { items, total: items.length } });
        }
        if (url.pathname.endsWith('/reveal')) return route.fulfill({ json: { value: 'test-only-key' } });
        if (url.pathname === '/api/v1/integrations/websearch/test') {
          const body = route.request().postDataJSON();
          expect(body.provider).toBe('deepseek');
          expect(body.deepseek_api_key).toBe('test-only-key');
          expect(body.deepseek_base_url).toBe('https://api.deepseek.com/v1');
          return route.fulfill({ json: { status: 'ok', provider: 'deepseek', sample: 'Kubernetes' } });
        }
        if (url.pathname === '/api/v1/integrations/websearch/validate-and-save') {
          saved = route.request().postDataJSON();
          return route.fulfill({ json: { status: 'saved', provider: 'deepseek', sample: 'Kubernetes' } });
        }
        await route.fulfill({ json: { items: [], total: 0 } });
      });
      await page.goto('/settings/integrations');
      const card = page.locator('section').filter({ has: page.getByRole('heading', { name: en ? 'Web search (web_search skill)' : '联网搜索（web_search skill）', exact: true }) });
      await expect(card).toBeVisible();
      const fallback = card.getByRole('combobox', { name: en ? 'Backup search provider' : '备用搜索来源' });
      await fallback.click();
      await expect(page.getByRole('option', { name: 'DeepSeek', exact: true })).toBeVisible();
      await page.keyboard.press('Escape');

      await card.getByRole('radio', { name: /DeepSeek/ }).click();
      const key = card.getByLabel('DeepSeek API Key', { exact: false });
      const baseURL = card.getByLabel('DeepSeek Base URL', { exact: false });
      await expect(baseURL).toHaveValue('https://api.deepseek.com');
      await key.fill('test-only-key');
      await baseURL.fill('https://api.deepseek.com/v1');

      const probe = card.getByRole('button', { name: en ? 'Test connection' : '测试连接', exact: true });
      const save = card.getByRole('button', { name: en ? 'Save' : '保存', exact: true });
      await expect(save).toBeDisabled();
      await probe.click();
      await expect(save).toBeEnabled();
      await save.click();
      await expect.poll(() => saved.provider).toBe('deepseek');
      await expect.poll(() => saved.deepseek_api_key).toBe('test-only-key');
      await expect.poll(() => saved.deepseek_base_url).toBe('https://api.deepseek.com/v1');
      await expect(card.getByRole('button', { name: en ? 'Saved' : '已保存', exact: true })).toBeVisible();

      await baseURL.scrollIntoViewIfNeeded();
      await page.screenshot({ path: `/tmp/nexus-hilbert-search-deepseek-${theme}-${width}.png` });
      const box = await card.boundingBox();
      expect(box!.x).toBeGreaterThanOrEqual(0);
      expect(box!.x + box!.width).toBeLessThanOrEqual(width);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    });
  }
}
