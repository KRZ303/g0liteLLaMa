import { expect, type Locator, type Page, type WebSocketRoute } from '@playwright/test';
import { fillPassword, prefix, seedBrowserSession, test } from './headless-core.fixture';

const activity = (page: Page) => page.getByRole('button', { name: /^Activity\b/ });
const panel = (page: Page) => page.getByRole('region', { name: 'Activity', exact: true });
const palette = (page: Page) => page.getByRole('dialog', { name: 'Command palette', exact: true });
const connected = (page: Page) => page.getByRole('button', { name: 'Connected', exact: true });

async function renderedContrast(text: Locator) {
  return text.evaluate((element) => {
    const context = document.createElement('canvas').getContext('2d')!;
    function rgba(color: string) {
      context.clearRect(0, 0, 1, 1);
      context.fillStyle = color;
      context.fillRect(0, 0, 1, 1);
      return context.getImageData(0, 0, 1, 1).data;
    }
    function composite(color: Uint8ClampedArray, background: number[]) {
      const alpha = color[3] / 255;
      return background.map((channel, index) => channel * (1 - alpha) + color[index] * alpha);
    }
    const layers: Uint8ClampedArray[] = [];
    for (let node: Element | null = element; node; node = node.parentElement) {
      layers.unshift(rgba(getComputedStyle(node).backgroundColor));
    }
    const background = layers.reduce((color, layer) => composite(layer, color), [255, 255, 255]);
    const foreground = composite(rgba(getComputedStyle(element).color), background);
    function luminance(color: number[]) {
      const [red, green, blue] = color.map((value) => {
        const channel = value / 255;
        return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
    }
    const first = luminance(foreground);
    const second = luminance(background);
    return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05);
  });
}

async function commitAction(page: Page, origin: string, type: string, payload: Record<string, unknown>) {
  const response = await page.request.post(`${origin}${prefix}/actions`, {
    data: { type, source: 'api', payload },
  });
  expect(response.ok(), type).toBe(true);
  return await response.json() as { actionId: string; revision: number };
}

test('shows active tasks and failures while the Activity panel is closed', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const running = 'fixture-running';
  const failed = 'fixture-failed';
  const statePath = (task: string) => `runners.${task}.start`;
  async function createTask(taskId: string) {
    await commitAction(page, core.origin, 'task:create', {
      taskId, statePath: statePath(taskId), kind: 'runnerStart', status: 'running',
    });
  }
  await createTask(running);
  const largeEvent = await commitAction(page, core.origin, 'task:progress', {
    taskId: running, progress: { percent: 10, message: 'x'.repeat(80 * 1024) },
  });
  await commitAction(page, core.origin, 'task:progress', {
    taskId: running, progress: { percent: 42, message: 'Preparing runner' },
  });

  const eventStream = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream?`) && response.ok());
  await page.goto(`${core.origin}/chat`);
  await eventStream;
  await expect(panel(page)).toBeHidden();
  await expect(activity(page)).toContainText('1');
  await expect(activity(page)).toHaveAccessibleName(/1 running task/);

  await page.getByRole('button', { name: /^Search and run/ }).click();
  const search = palette(page).getByRole('combobox', { name: 'Search commands' });
  await search.fill(running);
  await palette(page).getByRole('option', { name: new RegExp(`^${running}\\b`) }).click();
  await expect(palette(page)).toBeHidden();
  await expect(panel(page)).toBeVisible();
  await expect(panel(page).getByRole('tab')).toHaveText(['Tasks and events', 'Logs']);
  await expect(panel(page).getByText('Local feedback', { exact: true })).toHaveCount(0);
  const task = panel(page).getByRole('article', { name: new RegExp(running) });
  await expect(task).toHaveAttribute('data-selected', 'true');
  await expect(task).toContainText('Preparing runner');
  await expect(task.getByRole('progressbar')).toHaveAttribute('value', '42');

  const cancelPath = `${core.origin}${prefix}/tasks/${running}/cancel`;
  const methods: string[] = [];
  page.on('request', (request) => {
    if (request.url() === cancelPath) methods.push(request.method());
  });
  const cancellation = page.waitForResponse((response) => response.url() === cancelPath);
  await task.getByRole('button', { name: 'Cancel', exact: true }).click();
  expect((await cancellation).ok()).toBe(true);
  await expect(task).toContainText(/cancelled/i);
  expect(methods).toEqual(['POST']);
  await expect(page.getByText(`runnerStart ${statePath(running)} cancellation requested.`, { exact: true })).toBeVisible();

  await activity(page).click();
  await expect(panel(page)).toBeHidden();
  await createTask(failed);
  const event = await commitAction(page, core.origin, 'task:fail', {
    taskId: failed, error: 'Fixture runner failed',
  });
  await expect(activity(page)).toHaveAccessibleName(/fail/i);
  await expect(panel(page)).toBeHidden();
  await activity(page).click();
  await expect(activity(page)).not.toHaveAccessibleName(/fail/i);
  const row = panel(page).getByRole('button', { name: new RegExp(`task:fail.*r${event.revision}\\b`) });
  await row.click();
  await expect(panel(page).getByText(event.actionId, { exact: true })).toBeVisible();
  let snapshotRequests = 0;
  page.on('request', (request) => {
    if (request.url() === `${core.origin}${prefix}/state`) snapshotRequests++;
  });
  await page.reload();
  const largeRow = panel(page).getByRole('button', {
    name: new RegExp(`task:progress.*r${largeEvent.revision}\\b`),
  });
  await largeRow.click();
  await expect(panel(page).getByText(/Payload omitted \(\d+ bytes\)/)).toBeVisible();
  await row.click();
  await expect(panel(page).getByText(event.actionId, { exact: true })).toBeVisible();
  expect(snapshotRequests).toBe(1);
});

test('a failed task from the initial snapshot does not mark Activity on reload', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/chat`);
  await expect(connected(page)).toBeVisible();
  const taskId = 'fixture-historical-failure';
  await commitAction(page, core.origin, 'task:create', {
    taskId, statePath: 'runners.historical.start', kind: 'runnerStart', status: 'running',
  });
  await commitAction(page, core.origin, 'task:fail', { taskId, error: 'Historical failure' });
  await expect(activity(page)).toHaveAccessibleName(/fail/i);

  const snapshot = page.waitForResponse(`${core.origin}${prefix}/state`);
  const replay = page.waitForResponse((response) => response.url().startsWith(`${core.origin}${prefix}/events/stream?`));
  await page.reload();
  expect((await (await snapshot).json()).tasks.items[taskId]?.status).toBe('failed');
  await replay;
  await expect(activity(page)).not.toHaveAccessibleName(/fail/i);
});

test('a connection check retries a failed first status read', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const status = `${core.origin}${prefix}/status`;
  await page.routeWebSocket(`ws://${new URL(core.origin).host}${prefix}/ws`, () => {});
  await page.route(status, (route) => route.fulfill({ status: 503, json: {} }), { times: 1 });
  const failedRead = page.waitForResponse(status);
  await page.goto(`${core.origin}/chat`);
  expect((await failedRead).status()).toBe(503);
  await connected(page).click();
  const retry = page.waitForResponse(status, { timeout: 5_000 });
  await page.getByRole('button', { name: 'Check connection', exact: true }).click();
  expect((await retry).ok()).toBe(true);
});

test('theme controls work when theme storage is blocked', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript(() => {
    const { getItem, setItem } = Storage.prototype;
    const check = (key: string) => {
      if (key === 'g0litellama.shell.theme.v1') throw new DOMException('Storage is disabled', 'SecurityError');
    };
    Storage.prototype.getItem = function (key) { check(key); return getItem.call(this, key); };
    Storage.prototype.setItem = function (key, value) { check(key); setItem.call(this, key, value); };
  });
  await page.goto(`${core.origin}/chat`);
  await expect(connected(page)).toBeVisible();
  for (const theme of ['dark', 'light']) {
    await page.getByRole('button', { name: /^Search and run/ }).click();
    await palette(page).getByRole('combobox').fill('Cycle theme');
    await palette(page).getByRole('option', { name: /Cycle theme/ }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
  }
});

test('body, secondary and primary button text meet AA contrast in every theme and accent', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(`${core.origin}${prefix}/state/runners`, (route) => route.fulfill({ json: { runners: [], routes: {} } }));
  await page.goto(`${core.origin}/settings/appearance`);
  const rail = page.getByRole('navigation', { name: 'Workspace', exact: true });
  for (const theme of ['Dark', 'Light']) {
    await page.getByRole('radio', { name: theme, exact: true }).check();
    for (const accent of ['Bone', 'Iris', 'Peony']) {
      await page.getByRole('radio', { name: accent, exact: true }).check();
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme.toLowerCase());
      await expect(page.locator('html')).toHaveAttribute('data-accent', accent.toLowerCase());
      await rail.getByRole('link', { name: 'Runners', exact: true }).click();
      for (const [label, locator] of [
        ['body', page.getByText('Launch a runner to serve requests.', { exact: true })],
        ['secondary', page.getByText('Which runner answers each role on /v1.', { exact: true })],
        ['primary button', page.getByRole('button', { name: 'New runner', exact: true })],
      ] as const) {
        await expect(locator).toBeVisible();
        expect(await renderedContrast(locator), `${theme}, ${accent}, ${label}`).toBeGreaterThanOrEqual(4.5);
      }
      await rail.getByRole('link', { name: 'Settings', exact: true }).click();
      await expect(page).toHaveURL(`${core.origin}/settings/appearance`);
    }
  }
});

test('reduced motion disables Activity and toast animation', async ({ page, core }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/chat`);
  await activity(page).click();
  await expect(panel(page)).toBeVisible();
  await expect(panel(page)).toHaveCSS('transition-duration', '0s');
  await expect(panel(page)).toHaveCSS('animation-name', 'none');
  await activity(page).click();

  await page.getByRole('button', { name: /^Search and run/ }).click();
  await expect(palette(page)).toHaveCSS('animation-name', 'none');
  await palette(page).getByRole('option', { name: 'Cycle theme', exact: true }).click();
  const toast = page.locator('[data-sonner-toast]').filter({ hasText: /^Theme set to / });
  await expect(toast).toBeVisible();
  await expect(toast).toHaveCSS('transition-duration', '0s');
  await expect(toast).toHaveCSS('animation-duration', '0s');
});

test('redacts a credential-shaped field in a selected event payload', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript((streamPath) => {
    const fetchCore = window.fetch.bind(window);
    window.fetch = (input, init) => {
      const url = new URL(input instanceof Request ? input.url : input, location.href);
      if (url.origin !== location.origin || url.pathname !== streamPath) return fetchCore(input, init);

      const revision = Number(url.searchParams.get('after')) + 1;
      const event = {
        revision,
        action: {
          id: 'fixture-event',
          source: 'fixture-source',
          type: 'ui:fixture-event',
          payload: { visible: 'Fixture details', password: 'redaction-canary' },
        },
      };
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          const send = () => controller.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(event)}\n\n`));
          window.addEventListener('emit-fixture-event', send, { once: true, signal: init?.signal ?? undefined });
          document.documentElement.dataset.fixtureEventRevision = String(revision);
        },
      });
      return Promise.resolve(new Response(stream, {
        headers: {
          'Content-Type': 'text/event-stream',
          'X-G0LiteLLaMa-Event-Stream-Mode': 'replayable',
        },
      }));
    };
  }, `${prefix}/events/stream`);
  await page.goto(`${core.origin}/chat`);
  await activity(page).click();
  const fixtureReady = page.locator('html[data-fixture-event-revision]');
  await expect(fixtureReady).toHaveCount(1);
  const revision = await fixtureReady.getAttribute('data-fixture-event-revision');
  const event = panel(page).getByRole('button', { name: /ui:fixture-event/ });
  await expect(event).toHaveCount(0);
  await page.evaluate(() => window.dispatchEvent(new Event('emit-fixture-event')));
  await expect(event).toHaveAccessibleName(new RegExp(`r${revision}\\b`));
  await event.click();
  await expect(panel(page).getByText('fixture-event', { exact: true })).toBeVisible();
  await expect(panel(page).getByText('fixture-source', { exact: true })).toBeVisible();
  await expect(panel(page).getByText(/Fixture details/)).toContainText('[redacted]');
  await expect(panel(page)).not.toContainText('redaction-canary');
});

test('renders, filters, pauses, and clears WebSocket logs without reloading on status', async ({ page, core }) => {
  await page.setViewportSize({ width: 1512, height: 900 });
  await seedBrowserSession(page, core.origin, core.credentials);
  let logsSocket: WebSocketRoute | undefined;
  await page.routeWebSocket(`ws://${new URL(core.origin).host}${prefix}/ws`, (socket) => {
    socket.onMessage((text) => {
      if (JSON.parse(text.toString()).type === 'logs.subscribe') logsSocket = socket;
    });
  });
  const eventStream = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream?`) && response.ok());
  await page.goto(`${core.origin}/chat`);
  await eventStream;
  await expect.poll(() => Boolean(logsSocket)).toBe(true);
  if (!logsSocket) throw new Error('The shell did not subscribe to logs.');
  const socket = logsSocket;
  await expect(activity(page)).toContainText('No output yet.');
  await expect(page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: /Setup/ }))
    .toContainText('3');

  await connected(page).click();
  const connection = page.getByRole('dialog').filter({ hasText: 'Event stream' });
  for (const stream of ['Event stream', 'Log stream']) {
    const term = connection.getByText(stream, { exact: true });
    await expect(term.locator('xpath=following-sibling::dd[1]')).toHaveText('Connected');
  }
  await page.keyboard.press('Escape');

  const requests: string[] = [];
  page.on('request', (request) => {
    if (request.url().startsWith(`${core.origin}${prefix}/`) || request.isNavigationRequest()) requests.push(request.url());
  });
  await activity(page).click();
  await expect(panel(page).getByRole('group', { name: 'Log controls' })).toBeHidden();
  await panel(page).getByRole('tab', { name: 'Logs', exact: true }).click();
  const tabList = panel(page).getByRole('tablist');
  const controls = panel(page).getByRole('group', { name: 'Log controls' });
  await expect(tabList.getByRole('combobox')).toHaveCount(0);
  const tabBounds = (await tabList.boundingBox())!;
  const controlBounds = (await controls.boundingBox())!;
  const panelBounds = (await panel(page).boundingBox())!;
  expect(controlBounds.y).toBeCloseTo(tabBounds.y + (tabBounds.height - controlBounds.height) / 2);
  expect(controlBounds.x).toBeGreaterThan(tabBounds.x + tabBounds.width);
  expect(controlBounds.x + controlBounds.width).toBeLessThan(panelBounds.x + panelBounds.width);
  socket.send(JSON.stringify({ type: 'status', status: { fixture: 'status frame' } }));
  const send = (seq: number, source: string, stream: string, line: string) =>
    socket.send(JSON.stringify({ type: 'log', entry: { seq, source, stream, line } }));
  send(1, 'runner:fixture-a', 'stdout', '[INFO] Mango');
  send(2, 'runner:fixture-a', 'stderr', '[ERROR] Lime');
  send(3, 'runner:fixture-b', 'stdout', '[INFO] Kiwi');
  const mango = panel(page).getByText('[INFO] Mango', { exact: true });
  const lime = panel(page).getByText('[ERROR] Lime', { exact: true });
  const kiwi = panel(page).getByText('[INFO] Kiwi', { exact: true });
  await expect(mango).toBeVisible();
  await expect(lime).toBeVisible();
  await expect(kiwi).toBeVisible();
  await expect(activity(page)).toContainText('runner:fixture-b · [INFO] Kiwi');
  expect(requests).toEqual([]);

  const source = panel(page).getByRole('combobox', { name: 'Source' });
  await source.selectOption('runner:fixture-a');
  await expect(kiwi).toBeHidden();
  await expect(mango).toBeVisible();
  await source.selectOption({ label: 'All' });
  const stream = panel(page).getByRole('combobox', { name: 'Stream' });
  await stream.selectOption('stderr');
  await expect(mango).toBeHidden();
  await expect(lime).toBeVisible();
  await stream.selectOption({ label: 'All' });
  const level = panel(page).getByRole('combobox', { name: 'Level' });
  await level.selectOption('error');
  await expect(kiwi).toBeHidden();
  await expect(lime).toBeVisible();
  await level.selectOption({ label: 'All' });
  const filter = panel(page).getByRole('searchbox', { name: 'Text' });
  await filter.fill('mAnGo');
  await expect(lime).toBeHidden();
  await expect(mango).toBeVisible();
  await filter.clear();

  await panel(page).getByRole('button', { name: 'Pause', exact: true }).click();
  send(4, 'runner:fixture-b', 'stdout', '[INFO] Pear');
  const follow = panel(page).getByRole('button', { name: 'Follow (1 pending)', exact: true });
  const pear = panel(page).getByText('[INFO] Pear', { exact: true });
  await expect(follow).toBeVisible();
  await expect(pear).toBeHidden();
  await follow.click();
  await expect(pear).toBeVisible();

  const lines = panel(page).getByRole('list', { name: 'Log lines' });
  const distanceFromEnd = () => lines.evaluate((element) =>
    element.scrollHeight - element.scrollTop - element.clientHeight);
  for (let sequence = 5; sequence <= 30; sequence++) {
    send(sequence, 'runner:fixture-b', 'stdout', `[INFO] Line ${sequence}`);
  }
  await expect(lines).toContainText('[INFO] Line 30');
  await expect.poll(distanceFromEnd).toBe(0);
  await lines.evaluate((element) => {
    element.scrollTop = 0;
    element.dispatchEvent(new Event('scroll'));
  });
  send(31, 'runner:fixture-b', 'stdout', '[INFO] Line 31');
  await expect(lines).toContainText('[INFO] Line 31');
  expect(await distanceFromEnd()).toBeGreaterThan(24);
  await lines.evaluate((element) => {
    element.scrollTop = element.scrollHeight - element.clientHeight - 12;
    element.dispatchEvent(new Event('scroll'));
  });
  send(32, 'runner:fixture-b', 'stdout', '[INFO] Line 32');
  await expect(lines).toContainText('[INFO] Line 32');
  await expect.poll(distanceFromEnd).toBe(0);

  for (let sequence = 33; sequence <= 2012; sequence++) {
    send(sequence, 'runner:fixture-b', 'stdout', `[INFO] Line ${sequence}`);
  }
  const rows = lines.getByRole('listitem');
  await expect(rows.last()).toContainText('[INFO] Line 2012');
  await expect(rows).toHaveCount(2000);
  await expect(rows.first()).toContainText('[INFO] Line 13');
  await expect(mango).toHaveCount(0);

  await panel(page).getByRole('button', { name: 'Clear', exact: true }).click();
  await expect(mango).toBeHidden();
  await expect(pear).toBeHidden();
});

test('toggles and drags the Activity bar and keeps the resized panel on reload', async ({ page, core }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/chat`);
  const bar = activity(page);
  await expect(bar).toHaveAttribute('aria-controls', 'activity-panel');
  await expect(bar).toHaveAttribute('aria-expanded', 'false');
  await expect(panel(page)).toBeHidden();
  await bar.click();
  await expect(bar).toHaveAttribute('aria-expanded', 'true');
  await expect(panel(page)).toBeVisible();
  const openBar = (await bar.boundingBox())!;
  const expanded = (await panel(page).boundingBox())!;
  expect(expanded.y + expanded.height).toBeCloseTo(openBar.y);
  expect(expanded.x).toBeCloseTo(openBar.x);
  expect(expanded.width).toBeCloseTo(openBar.width);
  await bar.click();
  await expect(panel(page)).toBeHidden();
  await expect(page.locator('#activity-panel')).toHaveAttribute('inert', '');
  expect((await bar.boundingBox())!.y).toBeCloseTo(openBar.y);
  for (const key of ['Enter', 'Space']) {
    await bar.press(key);
    await expect(panel(page)).toBeVisible();
    await bar.press(key);
    await expect(panel(page)).toBeHidden();
  }

  const bounds = (await bar.boundingBox())!;
  const barX = bounds.x + bounds.width / 2;
  const barY = bounds.y + bounds.height / 2;
  await page.mouse.move(barX, barY);
  await page.mouse.down();
  await page.mouse.move(barX, barY - 248, { steps: 8 });
  await page.mouse.up();
  await expect(bar).toHaveAttribute('aria-expanded', 'true');
  const resize = panel(page).getByRole('separator', { name: 'Resize Activity panel' });
  await expect(resize).toHaveAttribute('aria-valuenow', '248');
  const startHeight = Number(await resize.getAttribute('aria-valuenow'));
  await resize.focus();
  await resize.press('ArrowUp');
  await expect.poll(async () => Number(await resize.getAttribute('aria-valuenow'))).toBeGreaterThan(startHeight);
  const keyboardHeight = Number(await resize.getAttribute('aria-valuenow'));
  const handle = await resize.boundingBox();
  if (!handle) throw new Error('Activity resize handle is missing.');
  const x = handle.x + handle.width / 2;
  const y = handle.y + handle.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x, y - 64);
  await page.mouse.up();
  await expect.poll(async () => Number(await resize.getAttribute('aria-valuenow'))).toBeGreaterThan(keyboardHeight);
  const pointerHeight = await resize.getAttribute('aria-valuenow');

  await page.reload();
  await expect(panel(page)).toBeVisible();
  await expect(resize).toHaveAttribute('aria-valuenow', pointerHeight!);
  await activity(page).click();
  await page.reload();
  await expect(activity(page)).toBeVisible();
  await expect(panel(page)).toBeHidden();
});

test('the command palette opens every Navigate address and supports keyboard selection', async ({ page, core }) => {
  test.setTimeout(60_000);
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  await page.route(`${api}/models`, (route) =>
    route.fulfill({ json: { models: [{ id: 'fixture-model', state: 'present' }] } }));
  await page.route(`${api}/state/runners`, (route) =>
    route.fulfill({ json: { runners: [{ id: 'fixture-runner', implicit: false }] } }));
  await page.route(`${api}/runtime-installs`, (route) =>
    route.fulfill({ json: { candidates: [{ installed: true }] } }));
  const destinations = [
    ['Runners', '/'],
    ['Chat', '/chat'],
    ['Tools, Embeddings', '/tools/embeddings'],
    ['Tools, Rerank', '/tools/rerank'],
    ['Tools, Decisions', '/tools/decisions'],
    ['Tools, Benchmark', '/tools/benchmark'],
    ['API explorer', '/api-explorer'],
    ['Library, Models', '/library/models'],
    ['Library, Suggestions', '/library/suggestions'],
    ['Library, Runtimes', '/library/runtimes'],
    ['Settings, Account and API key', '/settings/account'],
    ['Settings, Storage', '/settings/storage'],
    ['Settings, Appearance', '/settings/appearance'],
    ['Settings, Maintenance', '/settings/maintenance'],
    ['Settings, About this machine', '/settings/about'],
    ['Setup', '/setup'],
  ];
  await page.goto(`${core.origin}/chat`);
  const searchButton = page.getByRole('button', { name: /^Search and run/ });
  const search = palette(page).getByRole('combobox', { name: 'Search commands' });
  await searchButton.focus();
  await page.keyboard.press('ControlOrMeta+k');
  await expect(search).toBeFocused();
  await search.fill('Library');
  const options = palette(page).getByRole('option', { name: /^Library, (Models|Suggestions|Runtimes)\b/ });
  await expect(options).toHaveCount(3);
  await search.press('ArrowDown');
  const active = await search.getAttribute('aria-activedescendant');
  expect(active).toBeTruthy();
  await search.press('ArrowDown');
  await expect(search).not.toHaveAttribute('aria-activedescendant', active!);
  await search.press('ArrowUp');
  await expect(search).toHaveAttribute('aria-activedescendant', active!);
  await search.press('Enter');
  await expect(page).toHaveURL(/\/library\/(models|suggestions|runtimes)$/);
  await expect(palette(page)).toBeHidden();

  await activity(page).click();
  const workspace = page.locator('#main-content');
  const shellFits = () => workspace.evaluate((main) =>
    document.documentElement.scrollWidth <= window.innerWidth && main.scrollWidth <= main.clientWidth);
  for (const [name, address] of destinations) {
    await searchButton.click();
    await palette(page).getByRole('option', { name: new RegExp(`^${name}\\b`) }).click();
    await expect(page).toHaveURL(`${core.origin}${address}`);
    await expect(palette(page)).toBeHidden();
    await expect(activity(page)).toBeVisible();
    await expect(page.getByRole('banner').getByRole('button', { name: /^Activity\b/ })).toHaveCount(0);
    await expect(panel(page)).toBeVisible();
    for (const viewport of [{ width: 1920, height: 1080 }, { width: 1512, height: 982 }]) {
      await page.setViewportSize(viewport);
      await expect.poll(shellFits, { message: `${address} fits at ${viewport.width}×${viewport.height}` }).toBe(true);
    }
  }
  await activity(page).click();
  await expect(panel(page)).toBeHidden();
  await searchButton.click();
  await search.press('Escape');
  await expect(palette(page)).toBeHidden();
  await expect(searchButton).toBeFocused();

  async function runAction(name: string) {
    await searchButton.click();
    await palette(page).getByRole('option', { name, exact: true }).click();
    await expect(palette(page)).toBeHidden();
  }
  await runAction('Open Activity');
  await expect(panel(page)).toBeVisible();
  const opened = page.locator('[data-sonner-toast]').filter({ hasText: 'Activity opened.' });
  await expect(opened).toBeVisible();
  const toastAbovePanel = async () => (await panel(page).boundingBox())!.y
    - await opened.evaluate((toast) => toast.getBoundingClientRect().bottom);
  await expect.poll(toastAbovePanel).toBeGreaterThan(0);
  await panel(page).getByRole('separator', { name: 'Resize Activity panel' }).press('ArrowUp');
  await expect.poll(toastAbovePanel).toBeGreaterThan(0);
  await runAction('Close Activity');
  await expect(panel(page)).toBeHidden();
  await expect(page.getByText('Activity closed.', { exact: true })).toBeVisible();
  await runAction('Cycle theme');
  await runAction('Cycle theme');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await runAction('Cycle accent');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'iris');
  await runAction('Sign out');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(page.getByText('Account signed out.', { exact: true })).toBeVisible();
});

test('finds a runner in the palette by name, role, runtime, backend and model', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const runner = {
    id: 'palette-worker', role: 'embedding', runtime: 'llamacpp', backend: 'vulkan',
    modelId: 'fixture-vector-model', state: 'stopped', launch: true,
  };
  await page.route(`${core.origin}${prefix}/state/runners`, (route) =>
    route.fulfill({ json: { runners: [runner], routes: {} } }));
  await page.goto(`${core.origin}/chat`);
  await page.getByRole('button', { name: /^Search and run/ }).click();
  const search = palette(page).getByRole('combobox', { name: 'Search commands' });
  const result = palette(page).getByRole('option', { name: /^palette-worker\b/ });
  for (const term of [runner.id, runner.role, 'llama.cpp', runner.backend, runner.modelId]) {
    await search.fill(term);
    await expect(result, `runner result for ${term}`).toBeVisible();
  }
  await result.click();
  await expect(page).toHaveURL(`${core.origin}/?runner=${runner.id}`);
  await expect(palette(page)).toBeHidden();
});

test('keeps failed sign-in input and feedback, then shows success across a deep-link redirect', async ({ page, core }) => {
  await page.clock.install();
  const apiLogin = `${core.origin}${prefix}/account/login`;
  await page.route(apiLogin, (route) => route.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.goto(`${core.origin}/chat`);
  const username = page.getByLabel('Username', { exact: true });
  const password = page.getByLabel('Password', { exact: true });
  const signIn = page.getByRole('button', { name: 'Sign in', exact: true });
  await username.fill(core.credentials.username);
  await fillPassword(password, core.credentials.password);
  await signIn.click();
  const toast = page.getByText('Account sign-in failed.', { exact: true });
  await expect(toast).toBeVisible();
  const description = page.locator('[data-sonner-toast] [data-description]');
  const contrast = () => description.evaluate((element) => {
    const surface = document.createElement('canvas').getContext('2d')!;
    const toast = element.closest('[data-sonner-toast]')!;
    surface.fillStyle = getComputedStyle(document.documentElement).getPropertyValue('--canvas');
    surface.fillRect(0, 0, 2, 1);
    surface.fillStyle = getComputedStyle(toast).backgroundColor;
    surface.fillRect(0, 0, 2, 1);
    surface.fillStyle = getComputedStyle(element).color;
    surface.fillRect(1, 0, 1, 1);
    const luminance = (offset: number) => [...surface.getImageData(offset, 0, 1, 1).data].slice(0, 3)
      .map((channel) => channel / 255)
      .map((channel) => channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4)
      .reduce((sum, channel, index) => sum + channel * [0.2126, 0.7152, 0.0722][index], 0);
    const colors = [luminance(0), luminance(1)];
    return (Math.max(...colors) + 0.05) / (Math.min(...colors) + 0.05);
  });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect.poll(contrast).toBeGreaterThanOrEqual(4.5);
  await page.emulateMedia({ colorScheme: 'light' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect.poll(contrast).toBeGreaterThanOrEqual(4.5);
  await expect(page.getByRole('main').getByRole('alert')).toHaveText('Sign-in failed. Check the service and try again.');
  await expect(username).toHaveValue(core.credentials.username);
  expect(await password.evaluate((input, expected) => (input as HTMLInputElement).value === expected,
    core.credentials.password)).toBe(true);
  await page.clock.fastForward(10_000);
  await expect(toast).toBeVisible();
  await page.getByRole('button', { name: 'Close toast', exact: true }).click();
  await expect(toast).toBeHidden();
  await signIn.click();
  await expect(page.getByRole('navigation', { name: 'Workspace' })).toBeVisible();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByText('Account signed in.', { exact: true })).toBeVisible();
});

test('allows desktop Quit dismissal until the request starts, then locks the confirmation', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript(() => sessionStorage.setItem('g0litellama.desktop.origin', location.origin));
  await page.route(`${core.origin}${prefix}/health`, (route) => route.fulfill({ json: { ok: false } }));
  let quitRequests = 0;
  let finishRequest!: () => void;
  const response = new Promise<void>((resolve) => { finishRequest = resolve; });
  await page.route(`${core.origin}${prefix}/desktop/native/quit`, async (route) => {
    quitRequests++;
    await response;
    return route.fulfill({ status: 204 });
  });
  await page.goto(`${core.origin}/chat`);
  const quit = page.getByRole('button', { name: 'Quit', exact: true });
  const confirmation = page.getByRole('dialog', { name: 'Quit g0liteLLaMa?', exact: true });
  await quit.click();
  await expect(confirmation).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(confirmation).toBeHidden();
  await quit.click();
  await confirmation.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(confirmation).toBeHidden();
  expect(quitRequests).toBe(0);
  const confirm = confirmation.getByRole('button', { name: 'Quit', exact: true });
  const cancel = confirmation.getByRole('button', { name: 'Cancel', exact: true });
  await quit.click();
  try {
    await confirm.click();
    await expect.poll(() => quitRequests).toBe(1);
    await expect(confirm).toBeDisabled();
    await expect(cancel).toBeDisabled();
    await page.keyboard.press('Escape');
    await expect(confirmation).toBeVisible();
    expect(quitRequests).toBe(1);
  } finally {
    finishRequest();
  }
  await expect(confirmation).toBeHidden();
});

test('probes the core when the log socket drops before events connect', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  await page.route(`${api}/state`, (route) => route.fulfill({ status: 503, json: {} }));
  await page.goto(`${core.origin}/chat`);
  await expect(page.getByText('Setup checks could not be loaded.')).toBeVisible();
  await connected(page).click();
  await expect(page.getByText('Event stream', { exact: true }).locator('+ dd')).toHaveText('Disconnected');
  await expect(page.getByText('Log stream', { exact: true }).locator('+ dd')).toHaveText('Connected');
  try {
    await core.stop();
    await expect(page.getByRole('button', { name: 'Offline', exact: true })).toBeVisible();
  } finally {
    await core.restart();
  }
});

test('probes the core even if the log socket never opened', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  await page.route(`${api}/state`, (route) => route.fulfill({ status: 503, json: {} }));
  await page.addInitScript(() => {
    window.WebSocket = class extends WebSocket {
      constructor(url: string | URL, protocols?: string | string[]) {
        super(url, protocols);
        this.close();
      }
    };
  });
  await page.goto(`${core.origin}/chat`);
  await connected(page).click();
  await expect(page.getByText('Event stream', { exact: true }).locator('+ dd')).toHaveText('Disconnected');
  await expect(page.getByText('Log stream', { exact: true }).locator('+ dd')).toHaveText('Disconnected');
  try {
    await core.stop();
    await expect(page.getByRole('button', { name: 'Offline', exact: true })).toBeVisible({ timeout: 8_000 });
  } finally {
    await core.restart();
  }
});

test('automatically retries HTTP 503 with an increasing wait and recovers', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const probes: number[] = [];
  await page.route(`${core.origin}${prefix}/health`, (route) => {
    probes.push(performance.now());
    return probes.length <= 2 ? route.fulfill({ status: 503, json: {} }) : route.continue();
  });
  await page.goto(`${core.origin}/chat`);
  await expect(page.getByRole('button', { name: 'Server error', exact: true })).toBeVisible();
  await expect.poll(() => probes.length, { timeout: 8_000 }).toBeGreaterThanOrEqual(3);
  expect(probes[2] - probes[1]).toBeGreaterThanOrEqual(1_900);
  expect(probes[1] - probes[0]).toBeGreaterThanOrEqual(900);
  expect(probes[2] - probes[1]).toBeGreaterThan(probes[1] - probes[0]);
  await expect(connected(page)).toBeVisible();
  await expect(page).toHaveURL(`${core.origin}/chat`);
});

test('keeps later history when a persisted event exceeds the browser limit', async ({ page, core }) => {
  test.setTimeout(60_000);
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  const sessions = `${api}/chat/sessions`;
  const created = await page.request.post(sessions, { data: { label: 'Replay size fixture' } });
  expect(created.status()).toBe(201);
  const { session } = await created.json() as { session: { id: string; revision: number } };
  const sessionAddress = `${sessions}/${session.id}`;
  // The core escapes each '<' as six bytes when it serializes the merged update.
  const content = '<'.repeat(800 * 1024);
  const first = await page.request.patch(sessionAddress, {
    data: { expectedRevision: session.revision, messages: [{ role: 'user', content, status: 'final' }] },
  });
  expect(first.status()).toBe(200);
  const firstUpdate = await first.json() as { session: { revision: number } };
  const second = await page.request.patch(sessionAddress, {
    data: { expectedRevision: firstUpdate.session.revision, draft: content },
  });
  expect(second.status()).toBe(200);
  const secondUpdate = await second.json() as { session: { revision: number } };
  const closed = await page.request.delete(sessionAddress, { data: { expectedRevision: secondUpdate.session.revision } });
  expect(closed.ok()).toBe(true);
  const taskId = 'fixture-after-oversized-event';
  const event = await commitAction(page, core.origin, 'task:create', {
    taskId, statePath: `runners.${taskId}.start`, kind: 'runnerStart', status: 'running',
  });
  let snapshotRequests = 0;
  page.on('request', (request) => {
    if (request.url() === `${api}/state`) snapshotRequests++;
  });
  await page.goto(`${core.origin}/chat`);
  await activity(page).click();
  await expect(panel(page).getByRole('button', {
    name: new RegExp(`task:create.*r${event.revision}\\b`),
  })).toBeVisible({ timeout: 15_000 });
  expect(snapshotRequests).toBe(1);
});
