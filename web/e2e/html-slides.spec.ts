import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test, type BrowserContext, type Locator, type Page, type Route } from '@playwright/test';

test.use({ storageState: { cookies: [], origins: [] } });

const fixturePath = resolve(dirname(fileURLToPath(import.meta.url)), 'fixtures/slides-deck.html');
const fixtureHtml = readFileSync(fixturePath, 'utf8');
const denseFixturePath = resolve(dirname(fileURLToPath(import.meta.url)), 'fixtures/slides-deck-dense.html');
const denseFixtureHtml = readFileSync(denseFixturePath, 'utf8');

const slideId = 'bbbbbbbbbbbbbbbbbbbbbbbb';
const pageId = 'aaaaaaaaaaaaaaaaaaaaaaaa';

const slideArtifact = {
  id: slideId,
  title: '季度运维回顾',
  kind: 'slides',
  slide_count: 9,
  created_at: '2026-12-20T00:00:00Z',
  url: `/api/pages/${slideId}`,
  source: 'workflow',
};

const pageArtifact = {
  id: pageId,
  title: '工作流巡检报告',
  kind: 'page',
  created_at: '2026-12-18T00:00:00Z',
  url: `/api/pages/${pageId}`,
  source: 'chat',
};

const pageHtml = '<!doctype html><html lang="zh"><head><meta charset="utf-8"><title>工作流巡检报告</title></head><body><h1>PAGE-ARTIFACT-MARKER</h1></body></html>';

// Must match internal/manager/server/pages/http.go slidesCSP.
const slidesCSP =
  "sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'";

let shareHtml = fixtureHtml;

function serveDeck(route: Route, body: string) {
  return route.fulfill({
    contentType: 'text/html; charset=utf-8',
    headers: { 'Content-Security-Policy': slidesCSP },
    body,
  });
}

function servePage(route: Route, body: string) {
  return route.fulfill({
    contentType: 'text/html; charset=utf-8',
    headers: { 'Content-Security-Policy': 'sandbox allow-popups allow-downloads' },
    body,
  });
}

const toolbarLabels = {
  'zh-CN': ['全屏放映', '下载 HTML', '生成分享链接'],
  'en-US': ['Present full screen', 'Download HTML', 'Share link'],
} as const;

type SlidesLocale = keyof typeof toolbarLabels;
type SlidesTheme = 'light' | 'dark';

// Register one init script per page. Multiple addInitScript calls have
// undefined evaluation order, so locale/theme must not be split across scripts.
async function installSession(page: Page, locale: SlidesLocale = 'zh-CN', theme: SlidesTheme = 'light') {
  await page.addInitScript(({ locale, theme }) => {
    try {
      if (window.top !== window) return;
      localStorage.setItem('nexus-hilbert-locale', locale);
      localStorage.setItem('nexus-hilbert-theme-preference', theme);
      localStorage.setItem('nexus-hilbert.auth', JSON.stringify({
        state: { token: 'fixture', role: 'admin', email: 'test@example.invalid' }, version: 0,
      }));
    } catch {
      // Storage can be unavailable in opaque/sandboxed documents.
    }
  }, { locale, theme });
}

async function installMocks(page: Page) {
  await page.route('https://fonts.googleapis.com/**', route => route.fulfill({ body: '', contentType: 'text/css' }));
  await page.route(url => url.pathname.startsWith('/api/'), async route => {
    const path = new URL(route.request().url()).pathname;
    if (path === '/api/p/share-token') {
      return serveDeck(route, shareHtml);
    }
    if (path === `/api/pages/${slideId}`) {
      return serveDeck(route, fixtureHtml);
    }
    if (path === `/api/pages/${pageId}`) {
      return servePage(route, pageHtml);
    }
    if (path === `/api/v1/pages/${slideId}`) {
      return route.fulfill({ json: slideArtifact });
    }
    if (path === `/api/v1/pages/${pageId}`) {
      return route.fulfill({ json: pageArtifact });
    }
    if (path === '/api/v1/pages') {
      const items = [slideArtifact, pageArtifact];
      return route.fulfill({ json: { items, total: items.length } });
    }
    return route.fulfill({ json: path === '/api/v1/me' ? { id: 1, role: 'admin' } : { items: [], total: 0 } });
  });
}

test.beforeEach(async ({ page }) => {
  shareHtml = fixtureHtml;
  await installMocks(page);
});

async function openSlidePreview(page: Page) {
  const titleButton = page.getByRole('button', { name: '季度运维回顾' });
  await expect(titleButton).toBeVisible();
  await titleButton.click();
  const dialog = page.getByRole('dialog', { name: '季度运维回顾' });
  await expect(dialog).toBeVisible();
  const frame = dialog.locator('iframe');
  await expect(frame).toBeVisible();
  const deck = frame.contentFrame();
  await expect(deck.locator('.slide[data-active]')).toHaveAttribute('data-slide', '1');
  return { dialog, frame, deck };
}

test('presents slides in a sandboxed preview and supports playback controls', async ({ page }) => {
  await installSession(page);
  await page.goto('/pages?tab=slides', { waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('tab', { name: '演示' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('button', { name: '季度运维回顾' })).toBeVisible();
  await expect(page.getByText('9 页')).toBeVisible();
  await expect(page.getByText('工作流巡检报告')).toHaveCount(0);

  const { frame, deck } = await openSlidePreview(page);

  // With the runtime active the playback chrome is revealed.
  await expect(deck.locator('html')).toHaveAttribute('data-deck-ready', 'true');
  await expect(deck.locator('.deck-controls')).toBeVisible();
  await expect(deck.locator('.deck-progress')).toBeVisible();

  // The preview iframe runs deck scripts in an opaque origin and can go fullscreen.
  await expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
  await expect(frame).not.toHaveAttribute('sandbox', /allow-same-origin/);
  await expect(frame).toHaveAttribute('allow', /fullscreen/);
  await expect(frame).toHaveAttribute('allowfullscreen', '');

  const activeSlide = deck.locator('.slide[data-active]');
  await expect(activeSlide).toHaveAttribute('data-slide', '1');
  await expect(activeSlide.locator('.cover-title')).toHaveText('季度运维回顾');
  await expect(activeSlide.locator('.cover-sub')).toHaveText('可用性、告警治理与自动化进展');

  // Put keyboard focus inside the deck frame, then drive the runtime.
  await deck.locator('.deck-stage').click({ position: { x: 8, y: 8 } });
  await page.keyboard.press('ArrowRight');
  await expect(activeSlide).toHaveAttribute('data-slide', '2');
  await expect(activeSlide.locator('.section-index')).toHaveText('01');

  await page.keyboard.press('End');
  await expect(activeSlide).toHaveAttribute('data-slide', '9');
  await expect(activeSlide.locator('.cover-title')).toHaveText('下一步讨论');

  await page.keyboard.press('Home');
  await expect(activeSlide).toHaveAttribute('data-slide', '1');

  await page.keyboard.press('o');
  const overview = deck.locator('.deck-overview');
  await expect(overview).toBeVisible();
  await deck.locator('[data-deck-goto="5"]').click();
  await expect(overview).toBeHidden();
  await expect(activeSlide).toHaveAttribute('data-slide', '5');
  await expect(activeSlide.locator('.chart-caption')).toHaveText('SLIDE-FIVE-CAPTION');

  await page.keyboard.press('n');
  const notes = deck.locator('.deck-notes');
  await expect(notes).toBeVisible();
  await expect(deck.locator('[data-deck-notes-body]')).toHaveText('SLIDE-FIVE-NOTES');
});

test('focused controls keep Space activation and do not advance slides', async ({ page }) => {
  await installSession(page);
  await page.goto('/pages?tab=slides', { waitUntil: 'domcontentloaded' });
  const { deck } = await openSlidePreview(page);
  const activeSlide = deck.locator('.slide[data-active]');

  // Space on the focused Overview button opens the overview; it must not
  // also advance the slide behind it.
  const overviewButton = deck.locator('[data-deck-action="overview"]');
  await overviewButton.focus();
  await expect(overviewButton).toBeFocused();
  await page.keyboard.press('Space');
  await expect(deck.locator('.deck-overview')).toBeVisible();
  await expect(activeSlide).toHaveAttribute('data-slide', '1');

  // Space on a focused overview entry activates that entry once: jump to the
  // target slide without a double advance.
  const gotoThird = deck.locator('[data-deck-goto="3"]');
  await gotoThird.focus();
  await expect(gotoThird).toBeFocused();
  await page.keyboard.press('Space');
  await expect(deck.locator('.deck-overview')).toBeHidden();
  await expect(activeSlide).toHaveAttribute('data-slide', '3');
  await expect(deck.locator('.deck-counter')).toHaveText('3 / 9');
});

async function expectInsideSlide(slide: Locator, target: Locator) {
  const slideBox = await slide.boundingBox();
  const targetBox = await target.boundingBox();
  expect(slideBox, 'slide bounding box').not.toBeNull();
  expect(targetBox, 'target bounding box').not.toBeNull();
  expect(targetBox!.width).toBeGreaterThan(0);
  expect(targetBox!.height).toBeGreaterThan(0);
  expect(targetBox!.x).toBeGreaterThanOrEqual(slideBox!.x - 0.5);
  expect(targetBox!.y).toBeGreaterThanOrEqual(slideBox!.y - 0.5);
  expect(targetBox!.x + targetBox!.width).toBeLessThanOrEqual(slideBox!.x + slideBox!.width + 0.5);
  expect(targetBox!.y + targetBox!.height).toBeLessThanOrEqual(slideBox!.y + slideBox!.height + 0.5);
}

async function nextLayoutFrames(page: Page) {
  await page.evaluate(() => new Promise<void>(resolve => {
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
  }));
}

test('dense decks fit the last bullet and column inside the stage in playback and print', async ({ page }, testInfo) => {
  shareHtml = denseFixtureHtml;
  await page.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('html')).toHaveAttribute('data-deck-ready', 'true');

  const activeSlide = page.locator('.slide[data-active]');
  await expect(activeSlide).toHaveAttribute('data-slide', '1');
  const denseBullets = page.locator('.slide[data-slide="1"]');
  await expect(denseBullets).toHaveAttribute('data-fitted', 'true');
  await expect(denseBullets.getByText('DENSE-BULLET-08')).toBeVisible();
  await expect(denseBullets.getByText('DENSE-DETAIL-08')).toBeVisible();
  await expectInsideSlide(denseBullets, denseBullets.locator('.bullet-item').last());
  await page.screenshot({ path: testInfo.outputPath('dense-light-slide1.png') });

  await page.keyboard.press('ArrowRight');
  await expect(activeSlide).toHaveAttribute('data-slide', '2');
  const denseColumns = page.locator('.slide[data-slide="2"]');
  await expect(denseColumns).toHaveAttribute('data-fitted', 'true');
  await expect(denseColumns.getByText('DENSE-COL-3-6')).toBeVisible();
  await expectInsideSlide(denseColumns, denseColumns.locator('.column-card').last());
  await page.screenshot({ path: testInfo.outputPath('dense-light-slide2.png') });

  // Narrow viewport: the stage rescales and the runtime must re-fit.
  await page.setViewportSize({ width: 390, height: 844 });
  await nextLayoutFrames(page);
  await expectInsideSlide(denseColumns, denseColumns.locator('.column-card').last());
  await page.screenshot({ path: testInfo.outputPath('dense-narrow-slide2.png'), fullPage: true });
  await page.setViewportSize({ width: 1280, height: 720 });
  await nextLayoutFrames(page);

  // Print uses the same 16:9 slide stage: every slide must still contain its
  // full content after the runtime fit is applied.
  await page.emulateMedia({ media: 'print' });
  await nextLayoutFrames(page);
  await expectInsideSlide(denseBullets, denseBullets.locator('.bullet-item').last());
  await expectInsideSlide(denseColumns, denseColumns.locator('.column-card').last());

  const pdf = await page.pdf({ path: testInfo.outputPath('dense-slides.pdf') });
  expect(pdfPageCount(pdf)).toBe(2);
  await page.emulateMedia({ media: 'screen' });

  // Dark theme (follows prefers-color-scheme in system mode) screenshots and fit.
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(activeSlide).toHaveAttribute('data-slide', '1');
  await expect(denseBullets).toHaveAttribute('data-fitted', 'true');
  await expectInsideSlide(denseBullets, denseBullets.locator('.bullet-item').last());
  await page.screenshot({ path: testInfo.outputPath('dense-dark-slide1.png') });
  await page.keyboard.press('ArrowRight');
  await expect(activeSlide).toHaveAttribute('data-slide', '2');
  await expectInsideSlide(denseColumns, denseColumns.locator('.column-card').last());
  await page.screenshot({ path: testInfo.outputPath('dense-dark-slide2.png') });
});

test('public share starts at the requested slide and stays isolated', async ({ page }) => {
  const response = await page.goto('/api/p/share-token#2', { waitUntil: 'domcontentloaded' });
  expect(response?.headers()['content-security-policy']).toBe(slidesCSP);
  const activeSlide = page.locator('.slide[data-active]');
  await expect(activeSlide).toHaveAttribute('data-slide', '2');
  await expect(activeSlide.locator('.section-title')).toHaveText('季度概览');

  await page.keyboard.press('ArrowLeft');
  await expect(activeSlide).toHaveAttribute('data-slide', '1');
  await expect(activeSlide.locator('.cover-sub')).toHaveText('可用性、告警治理与自动化进展');

  expect(await page.evaluate(() => {
    try {
      localStorage.getItem('x');
      return 'readable';
    } catch {
      return 'blocked';
    }
  })).toBe('blocked');
  expect(await page.evaluate(() => fetch('/api/v1/pages').then(() => 'ok', () => 'blocked'))).toBe('blocked');
});

async function expectPrintMarked(page: Page) {
  await page.evaluate(() => {
    window.addEventListener('beforeprint', () => {
      document.documentElement.dataset.printed = 'true';
    });
  });
  await page.locator('[data-deck-action="print"]').click();
  await expect(page.locator('html')).toHaveAttribute('data-printed', 'true');
}

function pdfPageCount(pdf: Buffer) {
  return pdf.toString('latin1').match(/\/Type\s*\/Page\b/g)?.length ?? 0;
}

// Chrome headless keeps the print job started by window.print() open, so a
// later page.pdf() on the same tab fails with "Page is already being printed".
// Render the PDF from a fresh tab that loaded the same share document.
async function openSharePdfTab(context: BrowserContext) {
  const pdfPage = await context.newPage();
  await installMocks(pdfPage);
  await pdfPage.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  await expect(pdfPage.locator('.slide[data-active]')).toHaveAttribute('data-slide', '1');
  return pdfPage;
}

test('prints one 16:9 page per slide', async ({ page, context }, testInfo) => {
  await page.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('.slide[data-active]')).toHaveAttribute('data-slide', '1');
  await expectPrintMarked(page);
  const pdfPage = await openSharePdfTab(context);
  const pdf = await pdfPage.pdf({ path: testInfo.outputPath('slides.pdf') });
  expect(pdfPageCount(pdf)).toBe(9);
  await pdfPage.close();
});

test('prints one page per slide with the dark theme preserved', async ({ page, context }, testInfo) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expectPrintMarked(page);
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const pdfPage = await openSharePdfTab(context);
  await pdfPage.emulateMedia({ colorScheme: 'dark' });
  await expect(pdfPage.locator('html')).toHaveAttribute('data-theme', 'dark');
  const pdf = await pdfPage.pdf({ path: testInfo.outputPath('slides-dark.pdf') });
  expect(pdfPageCount(pdf)).toBe(9);
  await expect(pdfPage.locator('html')).toHaveAttribute('data-theme', 'dark');
  await pdfPage.close();
});

test('theme supports system, light and dark and switches from the toolbar or T', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/api/p/share-token', { waitUntil: 'domcontentloaded' });
  const root = page.locator('html');
  await expect(root).toHaveAttribute('data-theme-mode', 'system');
  await expect(root).toHaveAttribute('data-theme', 'dark');

  const themeButton = page.locator('[data-deck-action="theme"]');
  await expect(themeButton).toHaveAttribute('aria-label', '主题：跟随系统 / Theme: System');
  await themeButton.click();
  await expect(root).toHaveAttribute('data-theme', 'light');
  await expect(root).toHaveAttribute('data-theme-mode', 'light');
  await themeButton.click();
  await expect(root).toHaveAttribute('data-theme', 'dark');
  await expect(root).toHaveAttribute('data-theme-mode', 'dark');
  await themeButton.click();
  await expect(root).toHaveAttribute('data-theme-mode', 'system');
  await expect(root).toHaveAttribute('data-theme', 'dark');

  // System mode follows a live OS theme change.
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(root).toHaveAttribute('data-theme', 'light');
  await page.keyboard.press('t');
  await expect(root).toHaveAttribute('data-theme-mode', 'light');
  await expect(root).toHaveAttribute('data-theme', 'light');
  await page.keyboard.press('t');
  await expect(root).toHaveAttribute('data-theme-mode', 'dark');
  await expect(root).toHaveAttribute('data-theme', 'dark');
});

test('downloads the self-contained deck as HTML', async ({ page }) => {
  await installSession(page);
  await page.goto('/pages?tab=slides', { waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('button', { name: '季度运维回顾' })).toBeVisible();
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: '下载 HTML' }).click(),
  ]);
  expect(download.suggestedFilename()).toBe('季度运维回顾.html');
  const saved = await download.path();
  expect(saved).not.toBeNull();
  const content = readFileSync(saved!, 'utf8');
  expect(content.startsWith('<!doctype html>')).toBe(true);
  expect(content).toContain('Content-Security-Policy');
});

for (const theme of ['light', 'dark'] as const) {
  for (const locale of ['zh-CN', 'en-US'] as const) {
    test(`presentation preview stays within the viewport at every width (${theme}, ${locale})`, async ({ page }, testInfo) => {
      await page.emulateMedia({ colorScheme: theme });
      await installSession(page, locale, theme);

      await page.goto('/pages?tab=slides', { waitUntil: 'domcontentloaded' });
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await expect(page.getByRole('tab', { name: locale === 'zh-CN' ? '演示' : 'Presentations' })).toHaveAttribute('aria-selected', 'true');
      const titleButton = page.getByRole('button', { name: '季度运维回顾' });
      await expect(titleButton).toBeVisible();

      // Card thumbnails are rendered with scripts disabled (sandbox=""), so
      // they must show a clean static cover without playback chrome.
      const thumbnail = page.locator('iframe[title="thumbnail"]').first();
      await expect(thumbnail).toBeVisible();
      const thumbnailFrame = thumbnail.contentFrame();
      await expect(thumbnailFrame.locator('.slide[data-active]')).toBeVisible();
      expect(await thumbnailFrame.locator('html').getAttribute('data-deck-ready')).toBeNull();
      await expect(thumbnailFrame.locator('.deck-controls')).toBeHidden();
      await expect(thumbnailFrame.locator('.deck-progress')).toBeHidden();

      for (const width of [390, 768, 1280, 1920]) {
        await page.setViewportSize({ width, height: 900 });
        await page.mouse.move(0, 0);
        // Let the scaled thumbnail iframe re-rasterize after the resize before
        // capturing layout and screenshots.
        await page.evaluate(() => new Promise<void>(resolve => {
          let frames = 0;
          const tick = () => {
            if (++frames >= 8) resolve();
            else requestAnimationFrame(tick);
          };
          requestAnimationFrame(tick);
        }));
        const pageOverflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect(pageOverflow, `document overflow at ${width}px`).toBeLessThanOrEqual(1);
        await page.screenshot({
          path: testInfo.outputPath(`slides-${locale}-${theme}-${width}-list.png`),
          fullPage: true,
        });

        await titleButton.click();
        const dialog = page.getByRole('dialog', { name: '季度运维回顾' });
        await expect(dialog).toBeVisible();
        const frame = dialog.locator('iframe');
        await expect(frame).toBeVisible();
        await expect(frame.contentFrame().locator('.slide[data-active]')).toHaveAttribute('data-slide', '1');

        const metrics = await dialog.evaluate(el => {
          const content = el.children[1] as HTMLElement | undefined;
          return {
            pageOverflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
            dialogOverflow: el.scrollWidth - el.clientWidth,
            contentOverflow: content ? content.scrollWidth - content.clientWidth : 0,
          };
        });
        expect(metrics.pageOverflow, `document overflow with preview open at ${width}px`).toBeLessThanOrEqual(1);
        expect(metrics.dialogOverflow, `dialog overflow at ${width}px`).toBeLessThanOrEqual(1);
        expect(metrics.contentOverflow, `dialog content overflow at ${width}px`).toBeLessThanOrEqual(1);

        for (const label of toolbarLabels[locale]) {
          await expect(dialog.getByRole('button', { name: label })).toBeInViewport({ ratio: 1 });
        }
        await page.mouse.move(0, 0);
        await page.screenshot({ path: testInfo.outputPath(`slides-${locale}-${theme}-${width}-preview.png`) });

        await dialog.getByRole('button', { name: locale === 'zh-CN' ? '关闭' : 'Close' }).click();
        await expect(dialog).toBeHidden();
      }
    });
  }
}
