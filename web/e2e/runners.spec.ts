import { join } from 'node:path';
import { expect, type Locator, type Page, type WebSocketRoute } from '@playwright/test';
import type { LaunchDiscovery, LaunchSelection } from '../src/features/launch/launch';
import type { Runner } from '../src/lib/workspace';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

const newRunner = (page: Page) => page.getByRole('region', { name: 'New runner', exact: true });
const detail = (page: Page) => page.getByRole('complementary', { name: 'Runner detail', exact: true });
const activity = (page: Page) => page.getByRole('region', { name: 'Activity', exact: true });
const routesPanel = (page: Page) => page.getByRole('region', { name: 'API routes', exact: true });
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const row = (page: Page, id: string) => page.getByRole('rowgroup', { name: id, exact: true });
const link = (page: Page, name: string) => page.getByRole('link', { name, exact: true });
const native = (origin: string, path: string) => `${origin}${prefix}${path}`;
const defaultModel = { id: 'fixture-main-model', runtime: 'litert', role: 'main', state: 'present' };
const installedRuntime = { key: 'fixture-litert', kind: 'litert', backend: 'cpu', installed: true, recommended: true };

async function chooseSelect(page: Page, trigger: Locator, name: string | RegExp) {
  await trigger.click();
  await page.getByRole('option', { name, exact: typeof name === 'string' }).click();
  await expect(trigger).toHaveAttribute('aria-expanded', 'false');
}

async function commitAction(page: Page, origin: string, type: string, payload: Record<string, unknown>) {
  const response = await page.request.post(native(origin, '/actions'), { data: { type, source: 'api', payload } });
  expect(response.ok(), `fixture action ${type}`).toBe(true);
  return await response.json() as { actionId: string; revision: number };
}

async function createRunner(page: Page, core: { origin: string; home: string }, id: string, port: number, launch: boolean) {
  const response = await page.request.post(native(core.origin, '/runners'), {
    data: {
      id, runtime: 'llamacpp', role: 'main', backend: 'cpu', host: '127.0.0.1', port, launch,
      modelId: 'fixture-original-model',
      ...(launch ? { modelPath: join(core.home, 'missing-fixture-model.gguf') } : { upstream: core.origin }),
    },
  });
  expect(response.status(), `create fixture runner ${id}`).toBe(201);
}

async function openPaletteCommand(page: Page, search: string, name: string | RegExp = search) {
  await button(page, 'Search and run').click();
  const palette = page.getByRole('dialog', { name: 'Command palette', exact: true });
  await palette.getByRole('combobox', { name: 'Search commands', exact: true }).fill(search);
  await palette.getByRole('option', { name, exact: typeof name === 'string' }).click();
  await expect(palette).toBeHidden();
}

async function rowAction(page: Page, id: string, action: string) {
  await row(page, id).getByRole('button', { name: `Actions for ${id}`, exact: true }).click();
  await page.getByRole('menuitem', { name: action, exact: true }).click();
}

function waitForEvents(page: Page, origin: string) {
  return page.waitForResponse((response) => response.url().startsWith(native(origin, '/events/stream?')) && response.ok());
}

async function capture(page: Page, name: string) {
  if (process.env.G0LITELLAMA_E2E_CAPTURE_RUNNERS === '1') {
    await page.screenshot({ path: test.info().outputPath(name), animations: 'disabled' });
  }
}

async function seedSetupInventory(page: Page, origin: string) {
  await page.route(native(origin, '/models'), (route) => route.fulfill({ json: { models: [defaultModel] } }));
  await page.route(native(origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates: [installedRuntime] } }));
}

test('shows the Runners home and routes, edits, and removes runners through the release core', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedSetupInventory(page, core.origin);
  const id = 'fixture-managed-a';
  const fixtures = [
    { id: 'fixture-managed-b', port: 49156, launch: true },
    { id, port: 49155, launch: true },
    { id: 'fixture-external-a', port: 0, launch: false },
    { id: 'fixture-external-b', port: 0, launch: false },
  ];
  try {
    for (const fixture of fixtures) {
      await createRunner(page, core, fixture.id, fixture.port, fixture.launch);
    }
    // The missing model makes Start fail before spawning a process. Stop gives the runner a stopped state.
    const start = await page.request.post(native(core.origin, `/runners/${id}/start`));
    expect(start.ok()).toBe(true);
    const { taskId } = await start.json() as { taskId: string };
    await expect.poll(async () => {
      const response = await page.request.get(native(core.origin, `/tasks/${taskId}`));
      return (await response.json()).status as string;
    }).toBe('failed');
    const stop = await page.request.post(native(core.origin, `/runners/${id}/stop`));
    expect(stop.ok()).toBe(true);
    expect((await stop.json()).runner.state).toBe('stopped');

    const events = waitForEvents(page, core.origin);
    await page.goto(`${core.origin}/`);
    await events;
    await link(page, 'Runners').click();
    await expect(page.getByRole('heading', { name: 'Runners', level: 1 })).toBeVisible();
    await expect(page.getByRole('heading', { name: /This machine|Hardware|Runtimes/ })).toHaveCount(0);
    const apiRoutes = routesPanel(page);
    await expect(apiRoutes).toContainText('/v1');
    await expect(apiRoutes.getByRole('article')).toHaveCount(4);
    const decision = apiRoutes.getByRole('article', { name: 'Decision', exact: true });
    await expect(decision).toContainText('No runner');
    await decision.getByRole('button', { name: 'Launch', exact: true }).click();
    await expect(newRunner(page).getByRole('combobox', { name: 'Role', exact: true })).toHaveText('Decision');
    await newRunner(page).getByRole('button', { name: 'Back', exact: true }).click();
    await expect(newRunner(page)).toBeHidden();
    await capture(page, 'runners-decision-slot.png');
    const embedding = apiRoutes.getByRole('article', { name: 'Embedding', exact: true });
    await expect(embedding).toContainText('No runner');
    await embedding.getByRole('button', { name: 'Launch', exact: true }).click();
    await expect(newRunner(page).getByRole('combobox', { name: 'Role', exact: true })).toHaveText('Embedding');
    await newRunner(page).getByRole('button', { name: 'Back', exact: true }).click();
    await expect(newRunner(page)).toBeHidden();

    await expect(page.getByRole('row').getByRole('link', { name: /^fixture-managed-[ab]$/ })).toHaveText([
      'fixture-managed-a', 'fixture-managed-b',
    ]);
    const external = row(page, 'fixture-external-a');
    await expect(external.getByRole('button', { name: /^(Start|Stop)$/ })).toHaveCount(0);
    const main = apiRoutes.getByRole('combobox', { name: 'Main route', exact: true });
    await expect(main).toHaveText('fixture-external-b');
    const requests: unknown[] = [];
    const routeURL = native(core.origin, '/runners/fixture-external-a/route');
    page.on('request', (request) => {
      if (request.url().startsWith(native(core.origin, '/runners/')) && request.url().endsWith('/route') && request.method() === 'POST') {
        requests.push(request.postDataJSON());
      }
    });
    const list = page.getByRole('listbox');
    const firstChoice = list.getByRole('option', { name: 'fixture-external-a', exact: true });
    const secondChoice = list.getByRole('option', { name: 'fixture-external-b', exact: true });
    await main.press('ArrowDown');
    await expect(secondChoice).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(firstChoice).toBeFocused();
    await page.keyboard.press('ArrowDown');
    await expect(secondChoice).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(firstChoice).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(list).toBeHidden();
    await expect(main).toHaveText('fixture-external-b');
    expect(requests).toEqual([]);
    await main.press('ArrowDown');
    await expect(secondChoice).toBeFocused();
    await page.keyboard.press('ArrowUp');
    await expect(firstChoice).toBeFocused();
    expect(requests).toEqual([]);
    const routeResponse = page.waitForResponse((response) => response.url() === routeURL, { timeout: 5_000 });
    await page.keyboard.press('Enter');
    expect((await routeResponse).ok()).toBe(true);
    await expect(external).toContainText(/routed/i);
    await expect(main).toHaveText('fixture-external-a');
    expect(requests).toEqual([{ role: 'main' }]);
    await expect(list).toBeHidden();

    await chooseSelect(page, main, id);
    await expect(apiRoutes.getByRole('article', { name: 'Main', exact: true })
      .getByRole('button', { name: 'Start', exact: true })).toBeVisible();
    const state = await page.request.get(native(core.origin, '/state'));
    expect(state.ok()).toBe(true);
    expect(await state.json()).toMatchObject({
      runners: { routes: { main: 'fixture-external-a' } },
      runnerRegistry: { routes: { main: id } },
    });
    await link(page, id).click();
    await expect(page).toHaveURL(`${core.origin}/?runner=${id}`);
    await expect(detail(page).getByRole('heading', { name: id, exact: true })).toBeVisible();
    await page.reload();
    await expect(detail(page).getByRole('heading', { name: id, exact: true })).toBeVisible();
    await expect(main).toHaveText(id);
    await capture(page, 'react-runners-detail.png');
    await detail(page).getByRole('button', { name: 'Edit', exact: true }).click();
    const modelID = detail(page).getByLabel('Model ID', { exact: true });
    const port = detail(page).getByLabel('Port', { exact: true });
    const save = detail(page).getByRole('button', { name: 'Save changes', exact: true });
    const editURL = native(core.origin, `/runners/${id}`);
    await modelID.fill('fixture-edited-model');
    await port.fill('49156');
    const rejected = page.waitForResponse((response) => response.url() === editURL && response.request().method() === 'PATCH');
    await save.click();
    expect((await rejected).status()).toBe(400);
    await expect(detail(page).getByRole('alert')).toContainText('49156');
    await expect(modelID).toHaveValue('fixture-edited-model');
    await expect(port).toHaveValue('49156');
    await port.fill('49155');
    await save.click();
    await expect(save).toBeHidden();
    await expect(page.getByText(/Restart applies/).first()).toBeVisible();
    await expect(detail(page)).toContainText('fixture-edited-model');

    await rowAction(page, id, 'Remove');
    const confirm = page.getByRole('dialog', { name: `Remove ${id}?`, exact: true });
    await expect(confirm).toBeVisible();
    const removed = page.waitForResponse((response) => response.url() === native(core.origin, `/runners/${id}/close`));
    await confirm.getByRole('button', { name: 'Remove', exact: true }).click();
    expect((await removed).ok()).toBe(true);
    await expect(row(page, id)).toHaveCount(0);
    await expect(detail(page)).toBeHidden();
  } finally {
    for (const fixture of fixtures) {
      const response = await page.request.post(native(core.origin, `/runners/${fixture.id}/close`));
      expect.soft([200, 404], `remove fixture runner ${fixture.id}`).toContain(response.status());
    }
  }
});

const active = { id: 'fixture-active', role: 'main', runtime: 'llamacpp', backend: 'cpu', launch: true, state: 'running', health: 'healthy', capabilities: { chat: 'true' } };
const stopped = { ...active, id: 'fixture-stopped', state: 'stopped', health: 'unknown', capabilities: {} };
const unrouted = { ...active, id: 'fixture-unrouted' };

async function seedRunnerProjection(page: Page, origin: string, runners: Runner[], routes: Record<string, string>) {
  await page.route(native(origin, '/state/runners'), (route) => route.fulfill({ json: { runners, routes } }));
}

test('confirms routed Stop, shows lifecycle progress, and retains a failed Start on its row', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedSetupInventory(page, core.origin);
  await seedRunnerProjection(page, core.origin, [active, stopped, unrouted], { main: active.id });
  const requests: string[] = [];
  const startTask = 'fixture-failed-start';
  let finishRestart: () => void = () => {};
  const restartReleased = new Promise<void>((resolve) => { finishRestart = resolve; });
  await page.route(native(core.origin, '/runners/*/restart'), async (route) => {
    requests.push('restart');
    await restartReleased;
    await route.fulfill({ json: { runner: active } });
  });
  await page.route(native(core.origin, '/runners/*/stop'), (route) => {
    requests.push(new URL(route.request().url()).pathname);
    return route.fulfill({ json: { runner: { ...unrouted, state: 'stopped' } } });
  });
  await page.route(native(core.origin, `/runners/${stopped.id}/start`), async (route) => {
    const mutation = await beginTask(page, core.origin, startTask, 'runnerStart', `runners.${stopped.id}.start`, 'Waiting for fixture runner');
    await route.fulfill({ json: mutation });
  });

  const events = waitForEvents(page, core.origin);
  await page.goto(`${core.origin}/`);
  await events;
  const runningRow = row(page, active.id);
  const stoppedRow = row(page, stopped.id);
  await expect(runningRow.getByRole('button', { name: 'Stop', exact: true })).toBeVisible();
  await expect(runningRow.getByRole('button', { name: 'Start', exact: true })).toHaveCount(0);
  await stoppedRow.getByRole('button', { name: 'Start', exact: true }).click();
  await expect(stoppedRow.getByText(/Waiting for fixture runner/)).toBeVisible();
  await commitAction(page, core.origin, 'task:fail', { taskId: startTask, error: 'Fixture runtime did not become healthy.' });
  const error = stoppedRow.getByRole('alert');
  await expect(error).toContainText('Fixture runtime did not become healthy.');

  await runningRow.getByRole('button', { name: 'Stop', exact: true }).click();
  const stopDialog = page.getByRole('dialog', { name: `Stop ${active.id}?`, exact: true });
  await expect(stopDialog).toContainText('Main route');
  await stopDialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  expect(requests).toEqual([]);
  const stoppedUnrouted = page.waitForResponse((response) => response.url() === native(core.origin, `/runners/${unrouted.id}/stop`));
  await row(page, unrouted.id).getByRole('button', { name: 'Stop', exact: true }).click();
  expect((await stoppedUnrouted).ok()).toBe(true);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(error).toBeVisible();
  await stoppedRow.getByRole('button', { name: 'Dismiss error', exact: true }).click();
  await expect(error).toBeHidden();

  await rowAction(page, active.id, 'Restart');
  try {
    await expect(runningRow.getByRole('progressbar')).toBeVisible();
  } finally {
    finishRestart();
  }
  await expect(page.getByText(`Runner ${active.id} restarted.`, { exact: true })).toBeVisible();
  expect(requests).toEqual([`${prefix}/runners/${unrouted.id}/stop`, 'restart']);
});

test('opens a runner from the palette and filters and pauses its logs independently of Activity', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedSetupInventory(page, core.origin);
  await seedRunnerProjection(page, core.origin, [active, unrouted], { main: active.id });
  let logsSocket: WebSocketRoute | undefined;
  await page.routeWebSocket(`ws://${new URL(core.origin).host}${prefix}/ws`, (socket) => {
    socket.onMessage((message) => {
      if (JSON.parse(message.toString()).type === 'logs.subscribe') logsSocket = socket;
    });
  });
  await page.goto(`${core.origin}/chat`);
  await expect.poll(() => Boolean(logsSocket)).toBe(true);
  if (!logsSocket) throw new Error('The browser did not subscribe to logs.');
  const socket = logsSocket;
  const send = (seq: number, id: string, line: string) =>
    socket.send(JSON.stringify({ type: 'log', entry: { seq, source: `runner:${id}`, stream: 'stdout', line } }));
  send(1, active.id, '[INFO] Mango');
  send(2, active.id, '[ERROR] Lime');
  send(3, unrouted.id, '[INFO] Kiwi');
  socket.send(JSON.stringify({ type: 'log', entry: {
    seq: 4, source: 'runtime:fixture', stream: 'stdout', line: 'Fixture helper output',
  } }));
  const bar = page.getByRole('button', { name: /^Activity\b/ });
  await expect(bar).toContainText('runtime:fixture · Fixture helper output');
  await bar.click();
  await activity(page).getByRole('tab', { name: 'Logs', exact: true }).click();
  const source = activity(page).getByRole('combobox', { name: 'Source', exact: true });
  await source.selectOption(`runner:${unrouted.id}`);
  await expect(activity(page).getByText('[INFO] Kiwi', { exact: true })).toBeVisible();

  await openPaletteCommand(page, active.id, new RegExp(`^${active.id}\\b`));
  await expect(page).toHaveURL(`${core.origin}/?runner=${active.id}`);
  await expect(source).toHaveValue(`runner:${unrouted.id}`);
  await detail(page).getByRole('tab', { name: 'Logs', exact: true }).click();
  const logs = detail(page).getByRole('tabpanel', { name: 'Logs', exact: true });
  await expect(logs).toContainText('[INFO] Mango');
  await expect(logs).toContainText('[ERROR] Lime');
  await expect(logs).not.toContainText('[INFO] Kiwi');
  await expect(logs).not.toContainText('Fixture helper output');
  const level = logs.getByRole('combobox', { name: 'Level', exact: true });
  await level.selectOption('error');
  await expect(logs).toContainText('[ERROR] Lime');
  await expect(logs).not.toContainText('[INFO] Mango');
  await level.selectOption('all');
  const filter = logs.getByLabel('Filter logs', { exact: true });
  await filter.fill('mango');
  await expect(logs).toContainText('[INFO] Mango');
  await expect(logs).not.toContainText('[ERROR] Lime');
  await filter.clear();
  await logs.getByRole('button', { name: 'Pause', exact: true }).click();
  send(5, active.id, '[INFO] Pear');
  send(6, unrouted.id, '[INFO] Grapes');
  await expect(activity(page)).toContainText('[INFO] Grapes');
  await expect(logs).not.toContainText('[INFO] Pear');
  await logs.getByRole('button', { name: /^(Resume|Follow)/ }).click();
  await expect(logs).toContainText('[INFO] Pear');
  await expect(logs).not.toContainText('[INFO] Grapes');
  await openPaletteCommand(page, 'stop', /^Stop\b/);
  const stopDialog = page.getByRole('dialog', { name: `Stop ${active.id}?`, exact: true });
  await expect(stopDialog).toContainText('Main route');
  await page.keyboard.press('Escape');
  await expect(stopDialog).toBeHidden();
});

const embeddingModel = {
  id: 'fixture-embed', filename: 'fixture-embed.gguf', targetPath: '/fixture/model.gguf',
  runtime: 'llamacpp', role: 'embedding', state: 'present',
} as const;
const recommended = { key: 'fixture-recommended', kind: 'llamacpp', backend: 'metal', installed: false, recommended: true };
const selection: LaunchSelection = {
  runtime: 'llamacpp', backend: 'cpu', role: 'main', modelId: '', variant: 'fixture-cpu', device: '',
  offloadMode: 'fit-to-memory', optionOverrides: {}, removedDefaults: [], customArgs: [], portAuto: true, port: 0,
};

async function seedLaunchInputs(page: Page, origin: string, installed: boolean) {
  const model = { ...embeddingModel, state: installed ? 'present' : 'missing' };
  const runtime = { ...recommended, installed };
  const discovery: LaunchDiscovery = {
    defaultSelection: { ...selection }, errors: [], options: [], profiles: [],
    models: [{ ...defaultModel, role: 'main', filename: 'fixture-main.litertlm', targetPath: '/fixture/main.litertlm' }],
    runtimes: [
      { id: 'llamacpp', label: 'llama.cpp', installed, ready: installed, supportedRoles: ['main', 'embedding', 'reranking'], backends: ['cpu', 'metal'], error: '' },
      { id: 'litert', label: 'LiteRT-LM', installed: true, ready: true, supportedRoles: ['main', 'embedding'], backends: ['cpu'], error: '' },
    ],
    variants: [
      { name: 'fixture-cpu', backend: 'cpu', ready: true, error: '', devices: [] },
      { name: 'fixture-metal', backend: 'metal', ready: true, error: '',
        devices: [{ id: 'MTL0', target: 'Metal', description: 'Fixture GPU', verified: true }] },
    ],
  };
  const discoveries: LaunchSelection[] = [];
  await page.route(native(origin, '/launch/discovery'), (route) => {
    discoveries.push({ ...discovery.defaultSelection });
    return route.fulfill({ json: { discovery: {
      ...discovery,
      models: [...discovery.models, ...(model.state === 'present' ? [embeddingModel] : [])],
    } } });
  });
  await page.route(native(origin, '/models'), (route) => route.fulfill({ json: { models: [defaultModel, model] } }));
  await page.route(native(origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates: [installedRuntime, runtime, { ...runtime, key: 'fixture-alternate', recommended: false }] } }));
  return { discovery, discoveries, model, runtime };
}

async function beginTask(page: Page, origin: string, taskId: string, kind: string, statePath: string, message: string, percent = 42) {
  const action = await commitAction(page, origin, 'task:create', { taskId, kind, statePath, status: 'running' });
  await commitAction(page, origin, 'task:progress', { taskId, progress: { percent, message } });
  return { ...action, taskId };
}

test('restores the Main default model after an Embedding preset and ignores a hidden route holder', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const hidden = { ...active, id: 'main-litert', implicit: true, health: 'degraded', launch: false, state: 'external' };
  await seedRunnerProjection(page, core.origin, [hidden], { main: hidden.id });
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  const main = { ...embeddingModel, id: 'fixture-main-gguf', filename: 'Fixture Main.gguf', role: 'main' as const };
  discovery.models.push(main);
  discovery.defaultSelection.modelId = main.id;
  await page.goto(`${core.origin}/`);
  await link(page, 'Runners').click();
  const embedding = routesPanel(page).getByRole('article', { name: 'Embedding', exact: true });
  const mainRoute = routesPanel(page).getByRole('article', { name: 'Main', exact: true });
  await expect(mainRoute.getByText('No runner', { exact: true })).toBeVisible();
  await embedding.getByRole('button', { name: 'Launch', exact: true }).click();
  const panel = newRunner(page);
  await expect(panel.getByRole('radio', { name: embeddingModel.filename, exact: true })).toBeChecked();
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await mainRoute.getByRole('button', { name: 'Launch', exact: true }).click();
  await expect(panel.getByRole('radio', { name: main.filename, exact: true })).toBeChecked();
  await expect(panel.getByText('This runner becomes the Main route when it is ready.', { exact: true })).toBeVisible();
  await expect(panel.getByRole('checkbox', { name: 'Route Main to this runner', exact: true })).toHaveCount(0);
});

for (const theme of ['dark', 'light'] as const) {
  test(`uses the New runner columns and checked control tokens in ${theme}`, async ({ page, core }) => {
    await page.emulateMedia({ colorScheme: theme });
    await seedBrowserSession(page, core.origin, core.credentials);
    await seedRunnerProjection(page, core.origin, [active], { main: active.id });
    await seedLaunchInputs(page, core.origin, true);
    await page.goto(`${core.origin}/`);
    await button(page, 'New runner').first().click();
    const panel = newRunner(page);
    const radio = panel.getByRole('radio', { name: 'fixture-main.litertlm', exact: true });
    await radio.check();
    const checkbox = panel.getByRole('checkbox', { name: 'Choose an available port automatically', exact: true });
    await expect(checkbox).toBeChecked();
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    const colors = await page.locator('html').evaluate((root) => {
      const swatch = document.createElement('span');
      swatch.style.color = 'var(--accent)';
      swatch.style.backgroundColor = 'var(--accent-contrast)';
      root.append(swatch);
      const { color, backgroundColor } = getComputedStyle(swatch);
      swatch.remove();
      return { primary: color, primaryForeground: backgroundColor };
    });
    await expect(checkbox).toHaveCSS('background-color', colors.primary);
    await expect(checkbox).toHaveCSS('color', colors.primaryForeground);
    await expect(radio).toHaveCSS('background-color', colors.primary);
    await expect(radio.locator('[data-slot="radio-group-indicator"] span')).toHaveCSS('background-color', colors.primaryForeground);
    const runtime = panel.getByRole('region', { name: 'Runtime and backend', exact: true });
    const role = panel.getByRole('combobox', { name: 'Role', exact: true });
    const port = panel.getByLabel('Port', { exact: true });
    const launch = panel.getByRole('button', { name: 'Launch', exact: true });
    const tokens = await runtime.evaluate((card) => {
      const root = getComputedStyle(document.documentElement);
      const swatch = document.createElement('span');
      swatch.style.color = 'var(--glass-border-strong)';
      card.append(swatch);
      const fieldBorder = getComputedStyle(swatch).color;
      swatch.remove();
      return { fieldRadius: root.getPropertyValue('--radius-md'), fieldBorder };
    });
    const modelBox = await panel.getByRole('group', { name: 'Model', exact: true }).boundingBox();
    const runtimeBox = await runtime.boundingBox();
    expect(modelBox!.y).toBe(runtimeBox!.y);
    expect(modelBox!.x + modelBox!.width).toBeLessThan(runtimeBox!.x);
    const modelRow = panel.getByRole('listitem').filter({ has: page.getByRole('radio', { name: 'fixture-main.litertlm', exact: true }) });
    await expect(modelRow).toHaveCSS('border-top-color', tokens.fieldBorder);
    await expect(port).toBeDisabled();
    await expect(port).toHaveValue('Automatic');
    for (const control of [role, port, launch]) await expect(control).toHaveCSS('border-top-left-radius', tokens.fieldRadius);
    for (const field of [role, port]) await expect(field).toHaveCSS('border-top-color', tokens.fieldBorder);
    await capture(page, `checked-controls-${theme}.png`);
  });
}

test('opens Advanced options when Chromium finds a match inside', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedRunnerProjection(page, core.origin, [active], { main: active.id });
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  discovery.options.push({ id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size',
    kind: 'int', defaultText: '4096', enums: [], description: 'Find the fixture context length' });
  await page.goto(`${core.origin}/`);
  await button(page, 'New runner').first().click();
  const panel = newRunner(page);
  const advanced = panel.getByRole('button', { name: 'Advanced options', exact: true });
  await expect(advanced).toHaveAttribute('aria-expanded', 'false');
  const advancedContent = panel.locator('[data-slot="collapsible-content"]');
  await expect(advancedContent).toHaveAttribute('hidden', 'until-found');
  await expect(advancedContent).toHaveCSS('margin-top', '0px');
  await expect(advancedContent).toHaveCSS('height', '0px');
  await expect(advanced.locator('svg')).toBeVisible();
  await page.evaluate(() => { location.hash = ':~:text=Find%20the%20fixture%20context%20length'; });
  await expect(advanced).toHaveAttribute('aria-expanded', 'true');
  await expect(panel.getByRole('spinbutton', { name: 'ctx-size', exact: true })).toBeVisible();
});

test('keeps the New runner draft through discovery, download, install, and return to Chat', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedRunnerProjection(page, core.origin, [active], { main: active.id });
  const { discovery, discoveries, model, runtime } = await seedLaunchInputs(page, core.origin, false);
  const modelTask = 'fixture-model-download';
  const installTask = 'fixture-runtime-install';
  const requests: string[] = [];
  await page.route(native(core.origin, '/models/download'), async (route) => {
    requests.push((route.request().postDataJSON() as { id: string }).id);
    const mutation = await beginTask(page, core.origin, modelTask, 'modelDownload', `models.${model.id}.download`, 'Downloading fixture model', 9.0012);
    await route.fulfill({ status: 202, json: mutation });
  });
  await page.route(native(core.origin, '/runtime-installs/*/install'), async (route) => {
    requests.push(new URL(route.request().url()).pathname.split('/').at(-2) ?? '');
    const mutation = await beginTask(page, core.origin, installTask, 'runtimeInstall', `runtimeInstalls.${runtime.key}`, 'Installing fixture runtime');
    await route.fulfill({ status: 202, json: mutation });
  });

  const events = waitForEvents(page, core.origin);
  await page.goto(`${core.origin}/chat`);
  await events;
  await openPaletteCommand(page, 'New runner');
  await expect(page).toHaveURL(`${core.origin}/runners/new`);
  const panel = newRunner(page);
  const role = panel.getByRole('combobox', { name: 'Role', exact: true });
  const runtimeSelect = panel.getByRole('combobox', { name: 'Runtime', exact: true });
  const automatic = panel.getByRole('checkbox', { name: 'Choose an available port automatically', exact: true });
  const port = panel.getByLabel('Port', { exact: true });
  await chooseSelect(page, role, 'Embedding');
  await chooseSelect(page, runtimeSelect, 'LiteRT-LM');
  await chooseSelect(page, runtimeSelect, 'llama.cpp');
  await automatic.uncheck();
  await port.fill('49162');
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await openPaletteCommand(page, 'New runner');
  await expect(role).toHaveText('Embedding');
  await expect(port).toHaveValue('49162');

  const modelRow = panel.getByRole('listitem').filter({ hasText: 'fixture-embed' });
  await modelRow.getByRole('button', { name: 'Download', exact: true }).click();
  await expect(modelRow.getByText('9% · Downloading fixture model', { exact: true })).toBeVisible();
  await expect(modelRow.getByRole('button', { name: 'Download', exact: true })).toHaveCount(0);
  const modelTop = await modelRow.getByRole('radio').boundingBox();
  const progressBox = await modelRow.getByRole('progressbar').boundingBox();
  expect(progressBox!.y).toBeGreaterThanOrEqual(modelTop!.y + modelTop!.height);
  await chooseSelect(page, role, 'Main');
  await expect(modelRow).toHaveCount(0);
  await chooseSelect(page, role, 'Embedding');
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await openPaletteCommand(page, 'New runner');
  await expect(modelRow.getByRole('progressbar')).toHaveAttribute('value', '9.0012');
  await expect(modelRow.getByRole('button', { name: 'Cancel', exact: true })).toBeEnabled();
  model.state = 'present';
  await commitAction(page, core.origin, 'task:complete', { taskId: modelTask, summary: 'Fixture model downloaded' });
  await expect(panel.getByRole('button', { name: 'Download', exact: true })).toHaveCount(0);
  await expect(panel.getByRole('radio', { name: embeddingModel.filename, exact: true })).toBeVisible();

  const runtimeSection = panel.getByRole('region', { name: 'Runtime and backend', exact: true });
  await runtimeSection.getByRole('button', { name: 'Install', exact: true }).click();
  await expect(runtimeSection.getByText(/Installing fixture runtime/)).toBeVisible();
  await commitAction(page, core.origin, 'task:progress', { taskId: installTask,
    progress: { percent: 42, indeterminate: true, message: 'Extracting fixture runtime' } });
  await expect(runtimeSection.getByText('Extracting fixture runtime', { exact: true })).toBeVisible();
  await chooseSelect(page, runtimeSelect, 'LiteRT-LM');
  await expect(runtimeSection.getByRole('progressbar')).toHaveCount(0);
  await chooseSelect(page, runtimeSelect, 'llama.cpp');
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await openPaletteCommand(page, 'New runner');
  await expect(runtimeSection.getByRole('progressbar')).not.toHaveAttribute('value');
  await expect(runtimeSection.getByText('Extracting fixture runtime', { exact: true })).toBeVisible();
  await expect(runtimeSection.getByRole('button', { name: 'Cancel', exact: true })).toBeEnabled();
  runtime.installed = true;
  Object.assign(discovery.runtimes[0], { installed: true, ready: true });
  await commitAction(page, core.origin, 'task:complete', { taskId: installTask, summary: 'Fixture runtime installed' });
  await expect(panel.getByRole('button', { name: 'Install', exact: true })).toHaveCount(0);
  expect(requests).toEqual([embeddingModel.id, recommended.key]);

  const backend = panel.getByRole('combobox', { name: 'Backend', exact: true });
  await expect(backend).toHaveText(/^metal ·/);
  await chooseSelect(page, backend, /^cpu ·/);
  const priorDiscoveries = discoveries.length;
  discovery.defaultSelection.backend = 'metal';
  await commitAction(page, core.origin, 'wizard:state', { runtime: 'llamacpp', backend: 'metal' });
  await expect.poll(() => discoveries.length).toBeGreaterThan(priorDiscoveries);
  await expect(role).toHaveText('Embedding');
  await expect(runtimeSelect).toHaveText('llama.cpp');
  await expect(port).toHaveValue('49162');
  await expect(backend).toHaveText(/^cpu ·/);
  await panel.getByRole('button', { name: 'Discard', exact: true }).click();
  await expect(panel).toBeHidden();
  await openPaletteCommand(page, 'New runner');
  await expect(role).toHaveText('Main');
  await expect(automatic).toBeChecked();
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/chat`);
});

test('shows a failed install toast over New runner and reveals its output', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedRunnerProjection(page, core.origin, [active], { main: active.id });
  const { runtime } = await seedLaunchInputs(page, core.origin, false);
  const taskId = 'fixture-new-runner-install-failure';
  await page.route(native(core.origin, `/runtime-installs/${runtime.key}/install`), async (route) => {
    const mutation = await beginTask(page, core.origin, taskId, 'runtimeInstall', `runtimeInstalls.${runtime.key}`, 'Installing fixture runtime');
    await route.fulfill({ status: 202, json: mutation });
  });
  await page.goto(`${core.origin}/chat`);
  await openPaletteCommand(page, 'New runner');
  const panel = newRunner(page);
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Role', exact: true }), 'Embedding');
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Runtime', exact: true }), 'llama.cpp');
  const runtimeSection = panel.getByRole('region', { name: 'Runtime and backend', exact: true });
  await runtimeSection.getByRole('button', { name: 'Install', exact: true }).click();
  await expect(runtimeSection.getByRole('progressbar')).toBeVisible();
  const error = 'Fixture New runner installation failed.';
  await commitAction(page, core.origin, 'task:fail', { taskId, error });
  await expect(runtimeSection.getByRole('alert')).toContainText(error);
  const toast = page.locator('[data-sonner-toast]').filter({ hasText: 'llama.cpp task failed.' });
  await toast.getByRole('button', { name: 'Show output', exact: true }).click();
  await expect(panel).toBeVisible();
  await expect(activity(page).getByRole('tab', { name: 'Logs' })).toHaveAttribute('aria-selected', 'true');
  await expect(activity(page).getByRole('combobox', { name: 'Source' })).toHaveValue(`runtime:${runtime.key}`);
});

test('offers another llama.cpp package and plans both Vulkan and OpenVINO CPU without a CPU package', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  const { port: _port, portAuto: _portAuto, ...savedProfile } = selection;
  discovery.profiles = [{ ...savedProfile, role: 'embedding', modelId: embeddingModel.id }];
  discovery.runtimes[0].backends = ['vulkan'];
  discovery.variants = [{ name: 'windows-vulkan', backend: 'vulkan', ready: true, error: '',
    devices: [{ id: 'Vulkan0', target: '', description: 'Vulkan GPU', verified: true }] }];
  const vulkan = { key: 'windows-vulkan', kind: 'llamacpp', backend: 'vulkan', label: 'Vulkan', installed: true, recommended: true };
  const openvino = { key: 'windows-openvino', kind: 'llamacpp', backend: 'openvino', label: 'OpenVINO', installed: false };
  await page.route(native(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates: [vulkan, openvino] } }));
  const installId = 'fixture-openvino-install';
  await page.route(native(core.origin, `/runtime-installs/${openvino.key}/install`), async (route) => {
    const mutation = await beginTask(page, core.origin, installId, 'runtimeInstall', `runtimeInstalls.${openvino.key}`, 'Downloading OpenVINO');
    await route.fulfill({ status: 202, json: mutation });
  });
  await page.route(native(core.origin, '/launch/plans'), (route) => {
    const spec = route.request().postDataJSON() as LaunchSelection;
    return route.fulfill({ json: { plan: {
      id: 'fixture-variant-plan', expiresAt: new Date(Date.now() + 60_000).toISOString(),
      argv: [], displayCommand: `Fixture command for ${spec.backend} ${spec.device}`, warnings: [], blockers: [],
      spec: { ...spec, id: 'fixture-variant-launch', port: 49164 },
    } } });
  });

  await page.goto(`${core.origin}/runners/new`);
  const panel = newRunner(page);
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Role', exact: true }), 'Embedding');
  await expect(panel.getByText('Fixture command for vulkan Vulkan0', { exact: true })).toBeVisible();
  const packages = panel.getByRole('combobox', { name: 'Runtime package', exact: true });
  await expect(packages).toHaveText('Vulkan · installed · recommended');
  await chooseSelect(page, packages, 'OpenVINO');
  await button(page, 'Install').click();
  await expect(panel.getByText(/Downloading OpenVINO/)).toBeVisible();
  openvino.installed = true;
  discovery.runtimes[0].backends.push('openvino');
  discovery.variants.push({
    name: 'windows-openvino', backend: 'openvino', ready: true, error: '',
    devices: [{ id: 'OPENVINO0', target: 'CPU', description: 'OpenVINO CPU', verified: true }],
  });
  await commitAction(page, core.origin, 'task:complete', { taskId: installId });
  await expect(packages).toHaveText('OpenVINO · installed');
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Backend', exact: true }), /^openvino · available/);
  await expect(panel.getByRole('combobox', { name: 'Device', exact: true })).toHaveText('OpenVINO CPU · verified');
  await expect(panel.getByText('Fixture command for openvino CPU', { exact: true })).toBeVisible();
});

test('warns for an unverified model, resolves a busy port, and automatically routes the first runner of a role', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'], { origin: core.origin });
  const runners: Runner[] = [active];
  const routes: Record<string, string> = { main: active.id };
  await seedRunnerProjection(page, core.origin, runners, routes);
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: {
    models: [defaultModel, { ...embeddingModel, verification: 'mismatch', actualSha256: 'a'.repeat(64) }],
  } }));
  const { port: _port, portAuto: _portAuto, ...profile } = selection;
  discovery.profiles = [{ ...profile, role: 'embedding', modelId: embeddingModel.id }];
  const plans: LaunchSelection[] = [];
  const launches: unknown[] = [];
  const routing: unknown[] = [];
  const recoveries: string[] = [];
  let releasedPort: number | undefined;
  const unreleasedPort = 49163;
  const runnerId = 'fixture-new-embedding';
  const taskId = 'fixture-runner-launch';
  const expiresAt = (duration = 60_000) => new Date(Date.now() + duration).toISOString();
  await page.route(native(core.origin, '/launch/plans'), async (route) => {
    const request = route.request().postDataJSON() as LaunchSelection;
    plans.push(request);
    const port = request.portAuto ? 49164 : request.port;
    const blocked = !request.portAuto && port !== releasedPort;
    const fresh = recoveries.length > 0;
    const argv = ['llama-server', '--port', String(port)];
    await route.fulfill({ json: { plan: {
      id: `fixture-plan-${plans.length}`, expiresAt: expiresAt(plans.length === 1 ? 750 : undefined),
      argv, displayCommand: argv.join(' '),
      spec: { ...request, id: runnerId, host: '127.0.0.1', port },
      warnings: ['Fixture launch uses the CPU backend.'], blockers: blocked ? [`Port ${port} is occupied.`] : [],
      ...(blocked ? { blockedPort: port, recovery: {
        confirmationId: fresh ? 'fixture-fresh' : 'fixture-expired', expiresAt: expiresAt(), port, killable: true,
        command: 'llama-server', reason: fresh ? 'Fresh fixture process confirmation.' : 'Recognized fixture process.',
      } } : {}),
    } } });
  });
  await page.route(native(core.origin, '/launch/recovery/*'), (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-1) ?? '';
    recoveries.push(id);
    if (id === 'fixture-fresh') {
      releasedPort = unreleasedPort;
      return route.fulfill({ json: { port: releasedPort, released: true, escalated: false } });
    }
    return route.fulfill({ status: 409, json: {
      error: 'The port recovery confirmation expired.', code: 'recovery_confirmation_stale',
    } });
  });
  await page.route(native(core.origin, '/launches'), async (route) => {
    launches.push(route.request().postDataJSON());
    const mutation = await beginTask(page, core.origin, taskId, 'runnerStart', `runners.${runnerId}.start`, 'Preparing fixture runner');
    await route.fulfill({ status: 202, json: { ...mutation, runnerId } });
  });
  await page.route(native(core.origin, `/runners/${runnerId}/route`), async (route) => {
    routing.push(route.request().postDataJSON());
    routes.embedding = runnerId;
    await route.fulfill({ json: { runner: runners.at(-1) } });
  });

  const events = waitForEvents(page, core.origin);
  await page.goto(`${core.origin}/`);
  await events;
  await button(page, 'New runner').first().click();
  const panel = newRunner(page);
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Role', exact: true }), 'Embedding');
  const unverifiedModel = panel.getByRole('radio', { name: embeddingModel.filename, exact: true });
  await unverifiedModel.check();
  await expect(unverifiedModel).toBeChecked();
  await expect(panel.getByRole('listitem').filter({ has: page.getByRole('radio', { name: embeddingModel.filename, exact: true }) })
    .getByText('Unverified', { exact: true })).toBeVisible();
  await expect(panel.getByRole('list', { name: 'Plan warnings' }).getByText(/Unverified\. This file differs from the pinned checksum/)).toHaveCount(1);
  await expect(panel.getByRole('combobox', { name: 'Backend', exact: true })).toHaveText(/^cpu ·/);
  const auto = panel.getByRole('checkbox', { name: 'Choose an available port automatically', exact: true });
  const routeBox = panel.getByRole('checkbox', { name: 'Route Embedding to this runner', exact: true });
  const launch = panel.getByRole('button', { name: 'Launch', exact: true });
  await expect(routeBox).toHaveCount(0);
  await expect(panel).toContainText('This runner becomes the Embedding route when it is ready.');
  await expect(panel).toContainText('llama-server --port 49164');
  await expect.poll(() => plans.length).toBeGreaterThan(1);
  await expect(panel).toContainText('Fixture launch uses the CPU backend.');
  await panel.getByRole('button', { name: 'Copy', exact: true }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('llama-server --port 49164');
  await auto.uncheck();
  const manual = panel.getByLabel('Port', { exact: true });
  await manual.fill(String(unreleasedPort));
  await expect(panel).toContainText(`Port ${unreleasedPort} is occupied.`);
  const free = panel.getByRole('button', { name: 'Free the port', exact: true });
  await expect(free).toBeVisible();
  const anotherPort = panel.getByRole('button', { name: 'Use another port', exact: true });
  await expect(anotherPort).toBeVisible();
  await anotherPort.scrollIntoViewIfNeeded();
  await capture(page, 'react-new-runner-busy-port.png');
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await button(page, 'New runner').first().click();
  await free.click();
  await expect(panel).toContainText('Fresh fixture process confirmation.');
  const reviewAlert = panel.getByRole('region', { name: 'Review', exact: true }).getByRole('alert');
  await expect(reviewAlert).toContainText('The port recovery confirmation expired.');
  expect(recoveries).toEqual(['fixture-expired']);
  expect(releasedPort).toBeUndefined();
  await free.click();
  await expect(free).toBeHidden();
  await expect(reviewAlert).toBeHidden();
  await expect(launch).toBeEnabled();
  expect(recoveries).toEqual(['fixture-expired', 'fixture-fresh']);
  expect(releasedPort).toBe(unreleasedPort);

  await manual.fill('49165');
  await expect(panel).toContainText('Port 49165 is occupied.');
  await anotherPort.click();
  await expect(auto).toBeChecked();
  await expect(panel).toContainText('llama-server --port 49164');
  await expect(launch).toBeEnabled();
  await launch.click();
  const progress = panel.getByText(/Preparing fixture runner/);
  await expect(progress).toBeVisible();
  await expect(panel.getByRole('button', { name: 'Cancel', exact: true })).toBeVisible();
  await progress.scrollIntoViewIfNeeded();
  await capture(page, 'react-new-runner-launch-progress.png');
  expect(launches).toEqual([{ planId: `fixture-plan-${plans.length}` }]);
  expect(plans.at(-1)).toMatchObject({ role: 'embedding', modelId: embeddingModel.id, portAuto: true, customArgs: [] });

  runners.push({ ...active, id: runnerId, role: 'embedding', modelId: embeddingModel.id });
  routes.embedding = runnerId;
  await commitAction(page, core.origin, 'task:complete', { taskId, summary: 'Fixture runner ready' });
  await expect(panel).toBeHidden();
  await expect(page).toHaveURL(`${core.origin}/?runner=${runnerId}`);
  await expect(detail(page).getByRole('heading', { name: runnerId, exact: true })).toBeVisible();
  await expect(page.getByText(`Runner ${runnerId} launched.`, { exact: true })).toBeVisible();
  await expect(routesPanel(page).getByRole('combobox', { name: 'Embedding route' })).toHaveText(runnerId);
  expect(routing).toEqual([]);
});

for (const useRoute of [false, true]) {
  test(`launch ${useRoute ? 'changes the route after the user leaves' : 'preserves an existing route'}`, async ({ page, core }) => {
    await seedBrowserSession(page, core.origin, core.credentials);
    const current = { ...active, id: 'fixture-current-embedding', role: 'embedding' };
    const runnerId = 'fixture-next-embedding';
    const taskId = `fixture-route-launch-${useRoute ? 'change' : 'keep'}`;
    const runners = [current];
    const routes = { embedding: current.id };
    const routeRequests: unknown[] = [];
    await seedRunnerProjection(page, core.origin, runners, routes);
    await seedLaunchInputs(page, core.origin, true);
    await page.route(native(core.origin, '/launch/plans'), (route) => route.fulfill({ json: { plan: {
      id: 'fixture-route-plan', expiresAt: new Date(Date.now() + 60_000).toISOString(),
      argv: [], displayCommand: 'Fixture command', spec: { id: runnerId, role: 'embedding', runtime: 'llamacpp', backend: 'metal' },
      warnings: [], blockers: [],
    } } }));
    await page.route(native(core.origin, '/launches'), async (route) => {
      const mutation = await beginTask(page, core.origin, taskId, 'runnerStart', `runners.${runnerId}.start`, 'Preparing fixture runner');
      await route.fulfill({ status: 202, json: { ...mutation, runnerId } });
    });
    await page.route(native(core.origin, `/runners/${runnerId}/route`), (route) => {
      routeRequests.push(route.request().postDataJSON());
      routes.embedding = runnerId;
      return route.fulfill({ json: { runner: runners.at(-1) } });
    });

    const events = waitForEvents(page, core.origin);
    await page.goto(`${core.origin}/`);
    await events;
    await link(page, 'Runners').click();
    await button(page, 'New runner').first().click();
    const panel = newRunner(page);
    await chooseSelect(page, panel.getByRole('combobox', { name: 'Role', exact: true }), 'Embedding');
    await panel.getByRole('radio', { name: embeddingModel.filename, exact: true }).check();
    const routeBox = panel.getByRole('checkbox', { name: 'Route Embedding to this runner', exact: true });
    await expect(routeBox).not.toBeChecked();
    if (useRoute) await routeBox.check();
    await panel.getByRole('button', { name: 'Launch', exact: true }).click();
    await expect(panel.getByText('Preparing fixture runner')).toBeVisible();
    expect(routeRequests).toEqual([]);
    if (useRoute) await link(page, 'Chat').click();
    runners.push({ ...current, id: runnerId });
    await commitAction(page, core.origin, 'task:complete', { taskId });
    await expect(panel).toBeHidden();
    if (useRoute) {
      await expect(page.getByText(`Runner ${runnerId} launched.`, { exact: true })).toBeVisible();
      await expect(page).toHaveURL(`${core.origin}/chat`);
      await link(page, 'Runners').click();
    }
    await expect(routesPanel(page).getByRole('combobox', { name: 'Embedding route', exact: true })).toHaveText(useRoute ? runnerId : current.id);
    expect(routeRequests).toEqual(useRoute ? [{ role: 'embedding' }] : []);
  });
}

test('shows no runners on a fresh home, then includes the implicit runner when healthy', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const setup = page.getByRole('heading', { name: 'Setup', exact: true, level: 1 });
  const runnersLink = page.getByRole('link', { name: 'Runners', exact: true });
  await page.goto(`${core.origin}/`);
  await expect(setup).toBeVisible();
  await runnersLink.click();
  await expect(routesPanel(page).getByText('No runner', { exact: true })).toHaveCount(4);
  await expect(page.getByRole('table', { name: 'Runners', exact: true })).toHaveCount(0);

  const implicit = { ...active, id: 'main-litert', launch: false, runtime: 'litert', implicit: true, health: 'healthy', state: 'external' };
  await seedRunnerProjection(page, core.origin, [implicit], { main: implicit.id });
  await page.reload();
  await expect(setup).toBeVisible();
  await runnersLink.click();
  await expect(row(page, implicit.id)).toBeVisible();
  const route = routesPanel(page).getByRole('combobox', { name: 'Main route', exact: true });
  await expect(route).toHaveText(implicit.id);
  await route.click();
  await expect(page.getByRole('option', { name: implicit.id, exact: true, selected: true })).toBeVisible();
});

test('sets a route from its detail and keeps the route error in its role cell', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedSetupInventory(page, core.origin);
  const lastHealthCheck = '2026-11-19T12:00:00Z';
  const next = { ...unrouted, lastError: '[REDACTED]', detail: 'Fixture diagnostic is available.', lastHealthCheck };
  const routes = { main: active.id };
  await seedRunnerProjection(page, core.origin, [{ ...active, lastHealthCheck: '0001-01-01T00:00:00Z' }, next], routes);
  const path = native(core.origin, `/runners/${next.id}/route`);
  const requests: unknown[] = [];
  await page.route(path, (route) => {
    requests.push(route.request().postDataJSON());
    if (requests.length === 1) return route.fulfill({ status: 409, json: { error: 'Fixture route could not change.' } });
    routes.main = next.id;
    return route.fulfill({ json: { runner: next } });
  });
  await page.goto(`${core.origin}/?runner=${next.id}`);
  await expect(row(page, next.id)).toContainText('The core hid the detail of this error.');
  const panel = detail(page);
  await expect(panel).toContainText('The core hid the detail of this error.');
  const time = await page.evaluate((stamp) => new Date(stamp).toLocaleString(), lastHealthCheck);
  await expect(panel.getByText(time, { exact: true })).toHaveAttribute('datetime', lastHealthCheck);
  await expect(panel.getByText('Log sequence', { exact: true })).toHaveCount(0);
  const route = panel.getByRole('button', { name: 'Set as route', exact: true });
  await route.click();
  const main = routesPanel(page).getByRole('article', { name: 'Main', exact: true });
  await expect(main.getByRole('alert')).toContainText('Fixture route could not change.');
  await expect(row(page, next.id).getByRole('alert')).toHaveCount(0);
  await expect(panel.getByRole('alert')).toHaveCount(0);
  expect(requests).toEqual([{ role: 'main' }]);
  await route.click();
  await expect(route).toBeHidden();
  await expect(main.getByRole('combobox', { name: 'Main route', exact: true })).toHaveText(next.id);
  expect(requests).toEqual([{ role: 'main' }, { role: 'main' }]);
  await link(page, active.id).click();
  await expect(panel.getByText('Not reported', { exact: true })).toBeVisible();
});

test('recommends the default model first and keeps valid advanced fields across a role preset', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedRunnerProjection(page, core.origin, [active], { main: active.id });
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  const models = Array.from({ length: 7 }, (_, index) => ({ ...embeddingModel, id: `main-${index}`, filename: `Main ${index}.gguf`, role: 'main' as const }));
  const missing = { ...embeddingModel, id: 'fixture-embed-lite', filename: 'fixture-embed.litertlm', runtime: 'litert', state: 'missing' };
  discovery.runtimes = discovery.runtimes.map((runtime) => runtime.id === 'litert' ? { ...runtime, supportedRoles: ['main'] } : runtime);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [...models, missing], defaultSetupModelIDs: ['main-6'] } }));
  discovery.options.push({ id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size',
    kind: 'int', defaultText: '4096', enums: [], description: 'Context length' });
  await page.goto(`${core.origin}/`);
  await button(page, 'New runner').first().click();
  const panel = newRunner(page);
  const recommendedRadio = page.getByRole('radio', { name: 'Main 6.gguf', exact: true });
  const recommended = panel.getByRole('listitem').filter({ has: recommendedRadio });
  await expect(recommended).toContainText('Recommended');
  const radios = panel.getByRole('radio');
  await expect(radios.first()).toHaveAccessibleName('Main 6.gguf');
  const list = panel.getByRole('list').filter({ has: recommendedRadio });
  expect(await list.evaluate((element) => {
    const bottom = element.getBoundingClientRect().bottom + 0.5;
    return Array.from(element.children).filter((child) => child.getBoundingClientRect().height > 0 && child.getBoundingClientRect().bottom <= bottom).length;
  })).toBe(6);
  const role = panel.getByRole('combobox', { name: 'Role', exact: true });
  await recommendedRadio.check();
  await role.press('Tab');
  await expect(recommendedRadio).toBeFocused();
  await page.keyboard.press('ArrowDown');
  const nextRadio = panel.getByRole('radio', { name: 'fixture-main.litertlm', exact: true });
  await expect(nextRadio).toBeFocused();
  await expect(nextRadio).toBeChecked();
  await page.keyboard.press('ArrowUp');
  await expect(recommendedRadio).toBeChecked();
  await panel.getByRole('checkbox', { name: 'Choose an available port automatically', exact: true }).uncheck();
  await panel.getByLabel('Port', { exact: true }).fill('49162');
  const advanced = panel.getByRole('button', { name: 'Advanced options', exact: true });
  await advanced.press('Enter');
  await expect(advanced).toHaveAttribute('aria-expanded', 'true');
  await expect(panel.getByRole('checkbox', { name: 'Remove catalog default for --ctx-size', exact: true })).toBeVisible();
  const context = panel.getByLabel('ctx-size', { exact: true });
  await page.keyboard.press('Tab');
  await expect(context).toBeFocused();
  await context.fill('2048');
  await panel.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(panel).toBeHidden();
  await routesPanel(page).getByRole('article', { name: 'Embedding', exact: true }).getByRole('button', { name: 'Launch', exact: true }).click();
  await expect(role).toHaveText('Embedding');
  await expect(panel.getByLabel('Port', { exact: true })).toHaveValue('49162');
  await expect(context).toHaveValue('2048');
  const runtime = panel.getByRole('combobox', { name: 'Runtime', exact: true });
  await runtime.press('Enter');
  await expect(page.getByRole('option', { name: 'llama.cpp', exact: true })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(page.getByRole('option', { name: 'LiteRT-LM', exact: true })).toBeFocused();
  await expect(runtime).toHaveText('llama.cpp');
  await page.keyboard.press('Enter');
  await expect(runtime).toHaveText('LiteRT-LM');
  await expect(role).toHaveText('Embedding');
  const missingRow = panel.getByRole('listitem').filter({ hasText: missing.filename });
  await expect(missingRow.getByRole('button', { name: 'Download', exact: true })).toBeVisible();
  const backend = panel.getByRole('combobox', { name: 'Backend', exact: true });
  await backend.click();
  await expect(page.getByRole('option', { name: /^cpu · Not checked/ })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(backend).toHaveAttribute('aria-expanded', 'false');
  await expect(panel).toBeVisible();
  await panel.getByRole('radio', { name: embeddingModel.filename, exact: true }).check();
  await advanced.press('Enter');
  await expect(context).toBeVisible();
  await expect(context).toHaveValue('');
  await expect(panel.getByLabel('Port', { exact: true })).toHaveValue('49162');
});

test('preserves the draft on reselection, download arrows, and a pending profile save', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await seedRunnerProjection(page, core.origin, [active], { main: active.id });
  const { discovery } = await seedLaunchInputs(page, core.origin, true);
  const first = { ...embeddingModel, id: 'fixture-first', filename: 'First.gguf', role: 'main' as const };
  const second = { ...first, id: 'fixture-second', filename: 'Second.gguf' };
  const missing = { ...first, id: 'fixture-missing', filename: 'Missing.gguf', state: 'missing' };
  discovery.models.push(first, second);
  discovery.defaultSelection.modelId = first.id;
  discovery.options.push({ id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size',
    kind: 'int', defaultText: '4096', enums: [], description: 'Context length' });
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [defaultModel, first, second, missing] } }));
  const plans: LaunchSelection[] = [];
  await page.route(native(core.origin, '/launch/plans'), (route) => {
    const selected = route.request().postDataJSON() as LaunchSelection;
    plans.push(selected);
    return route.fulfill({ json: { plan: {
      id: 'fixture-preserved-plan', expiresAt: new Date(Date.now() + 60_000).toISOString(),
      argv: [], displayCommand: `Fixture plan for ${selected.modelId}`,
      spec: { ...selected, id: 'fixture-preserved-runner', host: '127.0.0.1', port: 49164 }, warnings: [], blockers: [],
    } } });
  });
  let releaseProfile = () => {};
  const profileHeld = new Promise<void>((resolve) => { releaseProfile = resolve; });
  await page.route(native(core.origin, '/launch/profiles'), async (route) => {
    await profileHeld;
    await route.fulfill({ json: { profile: route.request().postDataJSON() } });
  });

  await page.goto(`${core.origin}/`);
  await button(page, 'New runner').first().click();
  const panel = newRunner(page);
  const routeBox = panel.getByRole('checkbox', { name: 'Route Main to this runner', exact: true });
  await routeBox.check();
  await chooseSelect(page, panel.getByRole('combobox', { name: 'Role', exact: true }), 'Main');
  await expect(routeBox).toBeChecked();

  const selected = panel.getByRole('radio', { name: first.filename, exact: true });
  await selected.check();
  await expect(panel.getByText(`Fixture plan for ${first.id}`, { exact: true })).toBeVisible();
  const download = panel.getByRole('button', { name: 'Download', exact: true });
  await download.press('ArrowDown');
  await expect(download).toBeFocused();
  await expect(selected).toBeChecked();
  expect(plans.at(-1)?.modelId).toBe(first.id);

  const backend = panel.getByRole('combobox', { name: 'Backend', exact: true });
  const offload = panel.getByRole('combobox', { name: 'Offload', exact: true });
  const advanced = panel.getByRole('button', { name: 'Advanced options', exact: true });
  const context = panel.getByLabel('ctx-size', { exact: true });
  await chooseSelect(page, backend, /^cpu ·/);
  await chooseSelect(page, offload, 'Offload all');
  await advanced.click();
  await context.fill('2048');
  await chooseSelect(page, backend, /^cpu ·/);
  await expect(offload).toHaveText('Offload all');
  await expect(context).toHaveValue('2048');

  await advanced.click();
  try {
    const save = panel.getByRole('button', { name: 'Save as default', exact: true });
    const requested = page.waitForRequest(native(core.origin, '/launch/profiles'));
    await save.click();
    expect((await requested).postDataJSON()).toMatchObject({ offloadMode: 'offload-all', optionOverrides: { 'ctx-size': '2048' } });
    await expect(panel.getByRole('button', { name: 'Saving…', exact: true })).toBeDisabled();
    await advanced.press('Enter');
    await expect(advanced).toHaveAttribute('aria-expanded', 'true');
    await expect(context).toBeVisible();
    await expect(context).toBeDisabled();
  } finally {
    releaseProfile();
  }
});
