import { expect, test, type Page } from '@playwright/test';

// Regression coverage for the custom skill catalog on narrow viewports:
// the page itself must not overflow, the dense table may scroll inside its
// own container, and the row actions must remain reachable.
const skills = {
  items: [
    {
      key: 'my_custom',
      name: 'my_custom',
      description: '自定义巡检技能：按步骤检查服务健康并给出建议',
      class: 'safe',
      scope: 'manager',
      category: 'skill',
      params: [],
      inventory_only: true,
      editable: true,
      source: 'manual',
    },
  ],
  total: 1,
};

async function mockSkillsApi(page: Page) {
  await page.addInitScript(() => {
    localStorage.setItem('nexus-hilbert-locale', 'zh-CN');
    localStorage.setItem(
      'nexus-hilbert.auth',
      JSON.stringify({
        state: { token: 'tok', refreshToken: 'ref', email: 'admin@example.com', role: 'admin' },
        version: 0,
      }),
    );
  });
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const method = request.method();
    if (path === '/api/v1/skills' && method === 'GET') {
      await route.fulfill({ json: skills });
      return;
    }
    if (path === '/api/v1/skills/custom/my_custom' && method === 'GET') {
      await route.fulfill({
        json: {
          name: 'my_custom',
          description: '自定义巡检技能：按步骤检查服务健康并给出建议',
          body: '# Body\n',
          content: '---\nname: my_custom\ndescription: 自定义巡检技能：按步骤检查服务健康并给出建议\n---\n\n# Body\n',
          source: 'manual',
        },
      });
      return;
    }
    await route.fulfill({ json: { items: [], total: 0 } });
  });
}

for (const width of [390, 768]) {
  test(`custom skill row actions stay reachable at ${width}px without page overflow`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 });
    await mockSkillsApi(page);
    await page.goto('/skills');
    await expect(page.getByText('自定义巡检技能', { exact: false }).first()).toBeVisible();

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(0);

    const table = await page.evaluate(() => {
      const el = document.querySelector('table');
      const wrapper = el?.parentElement;
      return {
        scrollWidth: wrapper?.scrollWidth ?? 0,
        clientWidth: wrapper?.clientWidth ?? 0,
        overflowX: wrapper ? getComputedStyle(wrapper).overflowX : '',
      };
    });
    expect(table.scrollWidth).toBeGreaterThanOrEqual(table.clientWidth);
    expect(table.overflowX).toMatch(/auto|scroll/);
    if (width === 390) {
      expect(table.scrollWidth).toBeGreaterThan(table.clientWidth);
    }

    await page.evaluate(() => {
      const el = document.querySelector('table');
      if (el?.parentElement) el.parentElement.scrollLeft = el.parentElement.scrollWidth;
    });
    const edit = page.getByRole('button', { name: /编辑/ }).first();
    await expect(edit).toBeVisible();
    await edit.click();
    await expect(page.getByLabel('描述')).toHaveValue('自定义巡检技能：按步骤检查服务健康并给出建议');
  });
}
