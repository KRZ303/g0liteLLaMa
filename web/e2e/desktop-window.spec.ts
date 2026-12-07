import { expect, type Page } from '@playwright/test';
import { prefix, seedBrowserSession, submitLogin, test } from './headless-core.fixture';

const controls = (page: Page) => page.getByRole('group', { name: 'Window controls', exact: true });
type WindowCall = { command: string; generation: number };

async function fakeWindow(page: Page, platform: 'darwin' | 'windows', initiallyFullscreen = false) {
  await page.addInitScript(({ platform, initiallyFullscreen }) => {
    let maximized = !initiallyFullscreen;
    let fullscreen = initiallyFullscreen;
    const calls: WindowCall[] = [];
    Object.defineProperty(window, 'testWindowCalls', { value: calls });
    const port = {
      postMessage(message: string) {
        const action = message.replace(/^g0litellama:window:/, '');
        const separator = action.lastIndexOf(':');
        const command = action.slice(0, separator);
        const generation = Number(action.slice(separator + 1));
        calls.push({ command, generation });
        if (command === 'toggle-maximize' || command === 'double-click') {
          if (fullscreen) fullscreen = false;
          else maximized = !maximized;
        }
        if (command === 'toggle-fullscreen') fullscreen = !fullscreen;
        if (['ready', 'toggle-maximize', 'double-click', 'toggle-fullscreen'].includes(command)) {
          window.dispatchEvent(new CustomEvent('g0lite-window-state', {
            detail: { platform, maximized, fullscreen, generation, requestControls: command === 'ready' },
          }));
        }
      },
    };
    if (platform === 'darwin') {
      Object.defineProperty(window, 'webkit', { value: { messageHandlers: { external: port } } });
    } else {
      Object.defineProperty(window, 'chrome', { value: { webview: port } });
    }
  }, { platform, initiallyFullscreen });
}

async function expectCommand(page: Page, command: string) {
  await expect.poll(async () => (await windowCalls(page)).map((item) => item.command)).toContain(command);
}

function windowCalls(page: Page) {
  return page.evaluate(() => Reflect.get(window, 'testWindowCalls') as WindowCall[]);
}

function publishMacState(page: Page, generation: number, maximized: boolean, requestControls: boolean) {
  return page.evaluate(async (detail) => {
    window.dispatchEvent(new CustomEvent('g0lite-window-state', { detail }));
    await new Promise<void>((done) => requestAnimationFrame(() => { requestAnimationFrame(() => done()); }));
  }, { generation, maximized, requestControls, platform: 'darwin', fullscreen: false });
}

async function verifyDesktopFrame(page: Page, workspace: boolean) {
  const frame = page.locator('.desktop-window-frame');
  const titlebar = frame.locator(':scope > .desktop-window-titlebar');
  await expect(titlebar.getByText('g0liteLLaMa', { exact: true })).toBeVisible();
  await expect(titlebar.getByRole('group', { name: 'Window controls' })).toBeVisible();
  await expect(frame).toHaveCSS('border-radius', '0px');
  const viewport = page.viewportSize()!;
  expect(await frame.boundingBox()).toEqual({ x: 0, y: 0, ...viewport });
  const bar = (await titlebar.boundingBox())!;
  expect(bar).toMatchObject({ x: 1, y: 1, width: viewport.width - 2 });
  expect((await page.getByRole('main').boundingBox())!.y).toBeGreaterThanOrEqual(bar.y + bar.height);
  if (workspace) {
    await expect(titlebar.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(titlebar.getByRole('button', { name: /^Search and run/ })).toBeVisible();
    const rail = (await page.getByRole('navigation', { name: 'Workspace', exact: true }).boundingBox())!;
    expect(rail.y).toBeGreaterThanOrEqual(bar.y + bar.height);
  }

  const capture = await page.screenshot({ animations: 'disabled', scale: 'css' });
  const { borderColor, mismatches, samples } = await frame.evaluate(async (element, encoded) => {
    const bytes = Uint8Array.from(atob(encoded), (character) => character.charCodeAt(0));
    const image = await createImageBitmap(new Blob([bytes], { type: 'image/png' }));
    const { width, height } = image;
    const canvas = new OffscreenCanvas(width, height);
    const context = canvas.getContext('2d')!;
    context.drawImage(image, 0, 0);
    const pixels = context.getImageData(0, 0, width, height).data;
    const borderColor = getComputedStyle(element).borderTopColor;
    context.fillStyle = borderColor;
    context.fillRect(0, 0, 1, 1);
    const expected = context.getImageData(0, 0, 1, 1).data;
    let mismatches = 0;
    const samples: Array<{ x: number; y: number; expected: number[]; actual: number[] }> = [];
    function check(x: number, y: number) {
      const offset = (y * width + x) * 4;
      if (expected.some((value, channel) => value !== pixels[offset + channel])) {
        mismatches += 1;
        if (samples.length < 5) samples.push({ x, y, expected: [...expected], actual: [...pixels.slice(offset, offset + 4)] });
      }
    }
    for (let x = 0; x < width; x += 1) {
      check(x, 0);
      check(x, height - 1);
    }
    for (let y = 1; y < height - 1; y += 1) {
      check(0, y);
      check(width - 1, y);
    }
    return { borderColor, mismatches, samples };
  }, capture.toString('base64'));
  expect(mismatches, `every pixel on the four outer edges uses the themed border: ${JSON.stringify(samples)}`).toBe(0);
  return borderColor;
}

test('keeps desktop window controls available through loading, sign-in, workspace, and error states', async ({ page, core }) => {
  await fakeWindow(page, 'darwin');
  let releaseAccount = () => {};
  const accountReady = new Promise<void>((resolve) => { releaseAccount = resolve; });
  const accountURL = `${core.origin}${prefix}/account`;
  await page.route(accountURL, async (route) => {
    await accountReady;
    await route.continue();
  });
  try {
    await page.goto(`${core.origin}/`);
    await expect(page.getByRole('main', { name: 'Service connection' })).toContainText('Connecting');
    await expect(controls(page).getByRole('button', { name: 'Restore window' })).toBeVisible();
    await expectCommand(page, 'controls-rendered');
    await verifyDesktopFrame(page, false);
    await page.evaluate(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
      window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
    });
    await expect.poll(async () => (await windowCalls(page)).slice(-3).map((item) => item.command))
      .toEqual(['unready', 'ready', 'controls-rendered']);
    const [retired, active, rendered] = (await windowCalls(page)).slice(-3);
    expect(active.generation).toBeGreaterThan(retired.generation);
    expect(rendered.generation).toBe(active.generation);
    const commitCount = async () => (await windowCalls(page)).filter(({ command }) => command === 'controls-rendered').length;
    const priorCommits = await commitCount();
    await publishMacState(page, retired.generation, false, true);
    await expect(controls(page).getByRole('button', { name: 'Restore window' })).toBeVisible();
    expect(await commitCount()).toBe(priorCommits);
    await publishMacState(page, active.generation, true, true);
    await expect.poll(commitCount).toBe(priorCommits + 1);
    await publishMacState(page, active.generation, true, false);
    expect(await commitCount()).toBe(priorCommits + 1);
    await controls(page).getByRole('button', { name: 'Minimize window' }).press('Enter');
    await expectCommand(page, 'minimize');
  } finally {
    releaseAccount();
  }

  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await page.locator('[data-window-drag]').dblclick();
  await expectCommand(page, 'double-click');
  await expect(controls(page).getByRole('button', { name: 'Maximize window' })).toBeVisible();
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(page.getByRole('navigation', { name: 'Workspace' })).toBeVisible();
  await page.getByRole('button', { name: /^Search and run/ }).click();
  await expect(page.getByRole('dialog', { name: 'Command palette' })).toBeVisible();
  await page.keyboard.press('Escape');

  await page.keyboard.press('Control+Meta+f');
  await expectCommand(page, 'toggle-fullscreen');
  await controls(page).getByRole('button', { name: 'Restore window' }).click();
  await expectCommand(page, 'toggle-maximize');
  await expect(controls(page).getByRole('button', { name: 'Maximize window' })).toBeVisible();

  await page.unroute(accountURL);
  await page.route(accountURL, (route) => route.fulfill({ status: 400, json: { error: 'Fixture account error' } }));
  await page.reload();
  await expect(page.getByRole('main', { name: 'Service connection' })).toContainText('Server error');
  await controls(page).getByRole('button', { name: 'Close window' }).click();
  await expectCommand(page, 'close');
});

test('sends Windows title movement and edge resize after restoring from fullscreen', async ({ page, core }) => {
  await fakeWindow(page, 'windows', true);
  await page.setViewportSize({ width: 1512, height: 982 });
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/chat`);
  await expect(page.getByRole('heading', { name: 'Chat', level: 1 })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const darkBorder = await verifyDesktopFrame(page, true);
  await expect(page.locator('[data-window-resize]')).toHaveCount(0);
  await controls(page).getByRole('button', { name: 'Restore window' }).click();
  await expectCommand(page, 'toggle-maximize');
  await expect(page.locator('[data-window-resize]')).toHaveCount(8);
  expect(await verifyDesktopFrame(page, true)).toBe(darkBorder);

  const drag = await page.locator('[data-window-drag]').boundingBox();
  expect(drag).not.toBeNull();
  await page.mouse.move(drag!.x + drag!.width - 2, drag!.y + 15);
  await page.mouse.down();
  await page.mouse.move(drag!.x + drag!.width + 10, drag!.y + 15);
  await page.mouse.up();
  await expectCommand(page, 'drag');

  const corner = await page.locator('[data-window-resize="se"]').boundingBox();
  expect(corner).not.toBeNull();
  await page.mouse.move(corner!.x + 5, corner!.y + 5);
  await page.mouse.down();
  await page.mouse.move(corner!.x - 5, corner!.y - 5);
  await page.mouse.up();
  await expectCommand(page, 'resize:se-resize');

  await page.emulateMedia({ colorScheme: 'light' });
  await page.reload();
  await expect(controls(page).getByRole('button', { name: 'Restore window' })).toBeVisible();
  await expectCommand(page, 'controls-rendered');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  expect(await verifyDesktopFrame(page, true)).not.toBe(darkBorder);
});

test('uses the browser frame without a desktop window acknowledgement', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript(() => {
    Object.defineProperty(window, 'chrome', { value: { webview: { postMessage() {} } } });
  });
  await page.goto(`${core.origin}/chat`);
  await expect(page.getByRole('heading', { name: 'Chat', level: 1 })).toBeVisible();
  await expect(controls(page)).toHaveCount(0);
  await expect(page.locator('.desktop-window-frame, .desktop-window-titlebar')).toHaveCount(0);
  await expect(page.locator('[data-window-drag], [data-window-resize]')).toHaveCount(0);
});
