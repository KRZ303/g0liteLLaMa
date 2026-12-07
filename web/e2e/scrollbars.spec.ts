import { expect, type Locator, type Page } from '@playwright/test';
import { seedBrowserSession, test } from './headless-core.fixture';

test.use({
  launchOptions: { executablePath: process.env.G0LITELLAMA_E2E_CHROMIUM, ignoreDefaultArgs: ['--hide-scrollbars'] },
});

function scrollGeometry(box: Locator) {
  return box.evaluate((element) => {
    const { clientWidth, clientHeight, scrollLeft, scrollTop, scrollWidth, scrollHeight } = element;
    return {
      clientWidth, clientHeight, scrollLeft, scrollTop, scrollWidth, scrollHeight,
      thumbX: Math.round(clientWidth * (scrollLeft + clientWidth / 2) / scrollWidth),
      thumbY: Math.round(clientHeight * (scrollTop + clientHeight / 2) / scrollHeight),
    };
  });
}

async function thumbPixels(page: Page, box: Locator, thumbX: number, thumbY: number, capture?: string) {
  const png = await box.screenshot({ animations: 'disabled', scale: 'css', path: capture });
  return page.evaluate(async ({ bytes, thumbX, thumbY }) => {
    const image = new Image();
    image.src = `data:image/png;base64,${bytes}`;
    await image.decode();
    const canvas = document.createElement('canvas');
    canvas.width = image.width;
    canvas.height = image.height;
    const context = canvas.getContext('2d')!;
    context.drawImage(image, 0, 0);
    const pixel = (x: number, y: number) => Array.from(context.getImageData(x, y, 1, 1).data).slice(0, 3);
    return {
      vertical: pixel(canvas.width - 6, thumbY),
      horizontal: pixel(thumbX, canvas.height - 6),
      gutter: pixel(canvas.width - 1, thumbY),
    };
  }, { bytes: png.toString('base64'), thumbX, thumbY });
}

test('paints slim scrollbar pills for real scroll input and keeps nested native scrolling usable', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/library/models`);
  await page.getByRole('button', { name: 'Download from Hugging Face', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Download from Hugging Face' });
  await dialog.evaluate((popup) => {
    const outer = document.createElement('div');
    outer.id = 'scrollbar-parent';
    Object.assign(outer.style, { overflow: 'auto', width: '300px', height: '205px' });
    const box = document.createElement('div');
    box.id = 'scrollbar-fixture';
    box.tabIndex = 0;
    box.setAttribute('aria-label', 'Nested scroll area');
    Object.assign(box.style, { overflow: 'auto', width: '240px', height: '160px', background: 'var(--surface)' });
    const fill = document.createElement('div');
    Object.assign(fill.style, { width: '720px', height: '560px' });
    box.append(fill);
    const tail = document.createElement('div');
    tail.style.height = '240px';
    outer.append(box, tail);
    popup.append(outer);
  });

  const box = page.locator('#scrollbar-fixture');
  const parent = page.locator('#scrollbar-parent');
  await expect.poll(async () => (await box.boundingBox())?.width).toBe(240);
  const bounds = (await box.boundingBox())!;
  const start = await scrollGeometry(box);
  expect([bounds.width - start.clientWidth, bounds.height - start.clientHeight]).toEqual([12, 12]);
  await page.mouse.move(bounds.x + 120, bounds.y + 80);
  await page.mouse.wheel(70, 120);
  await expect(box).toHaveAttribute('data-scrollbar-active', '');
  const moving = await scrollGeometry(box);
  expect(moving.scrollTop).toBeGreaterThan(0);
  expect(moving.scrollLeft).toBeGreaterThan(0);
  await expect(parent).not.toHaveAttribute('data-scrollbar-active');
  const capture = process.env.G0LITELLAMA_E2E_CAPTURE_SCROLLBARS === '1' ? test.info() : undefined;
  const active = await thumbPixels(page, box, moving.thumbX, moving.thumbY, capture?.outputPath('scrollbars-visible.png'));
  expect(active.vertical).toEqual([161, 161, 170]);
  expect(active.horizontal).toEqual(active.vertical);
  expect(active.gutter).not.toEqual(active.vertical);

  await expect(box).not.toHaveAttribute('data-scrollbar-active');
  const idle = await thumbPixels(page, box, moving.thumbX, moving.thumbY, capture?.outputPath('scrollbars-idle.png'));
  expect(idle.vertical).toEqual(active.gutter);
  expect(idle.horizontal).toEqual(active.gutter);
  expect(await scrollGeometry(box)).toEqual(moving);

  // The thumb stays draggable even when the pill is hidden.
  await page.mouse.move(bounds.x + bounds.width - 6, bounds.y + moving.thumbY);
  const thumbColor = () => box.evaluate((element) => getComputedStyle(element, '::-webkit-scrollbar-thumb').backgroundColor);
  await expect.poll(thumbColor).toBe('rgb(250, 250, 250)');
  await page.mouse.down();
  await page.mouse.move(bounds.x + bounds.width - 6, bounds.y + moving.thumbY + 28);
  await page.mouse.up();
  await expect.poll(async () => (await scrollGeometry(box)).scrollTop).toBeGreaterThan(moving.scrollTop);

  await page.mouse.move(bounds.x + moving.thumbX, bounds.y + bounds.height - 6);
  await page.mouse.down();
  await page.mouse.move(bounds.x + moving.thumbX + 28, bounds.y + bounds.height - 6);
  await page.mouse.up();
  await expect.poll(async () => (await scrollGeometry(box)).scrollLeft).toBeGreaterThan(moving.scrollLeft);

  await page.mouse.move(bounds.x + 120, bounds.y + 80);
  const afterDrag = await scrollGeometry(box);
  await box.focus();
  await page.keyboard.press('ArrowDown');
  await expect.poll(async () => (await scrollGeometry(box)).scrollTop).toBeGreaterThan(afterDrag.scrollTop);
  await expect(box).not.toHaveAttribute('data-scrollbar-active');
  const keyboardIdle = await scrollGeometry(box);
  expect((await thumbPixels(page, box, keyboardIdle.thumbX, keyboardIdle.thumbY)).vertical).toEqual(idle.vertical);
  await expect(box).toBeFocused();

  await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await box.press('ArrowDown');
  await expect(box).toHaveAttribute('data-scrollbar-active', '');
  const light = await scrollGeometry(box);
  expect((await thumbPixels(page, box, light.thumbX, light.thumbY)).vertical).toEqual([59, 70, 104]);
  await page.emulateMedia({ forcedColors: 'active' });
  await expect(page.locator('html')).not.toHaveAttribute('data-workbench-scrollbars');
  await expect(box).not.toHaveAttribute('data-scrollbar-active');
  await expect(box).toHaveCSS('scrollbar-color', 'auto');
});
