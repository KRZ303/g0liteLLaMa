import { mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, type Page } from '@playwright/test';
import type { LaunchDiscovery } from '../src/features/launch/launch';
import { fillPassword, prefix, randomPassword, seedBrowserSession, submitLogin, test } from './headless-core.fixture';

const endpoint = (origin: string, path: string) => `${origin}${prefix}${path}`;

test('chooses storage during desktop account creation and recovers when the successful retry loses its response', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript(() => sessionStorage.setItem('g0litellama.desktop.origin', location.origin));
  const submitted: unknown[] = [];
  let created = false;
  await page.route(endpoint(core.origin, '/account'), async (route) => {
    if (route.request().method() === 'GET') {
      return created ? route.continue() : route.fulfill({ json: { configured: false } });
    }
    submitted.push(route.request().postDataJSON().storage);
    if (submitted.length === 1) {
      return route.fulfill({ status: 400, json: { error: 'The model folder is read-only.', code: 'invalid_storage_path' } });
    }
    created = true;
    return route.abort('connectionclosed');
  });
  let selected: string | null = '/disk';
  await page.route(endpoint(core.origin, '/desktop/native/select-directory'), (route) => route.fulfill({ json: { path: selected } }));
  let navigations = 0;
  page.on('request', (request) => { if (request.isNavigationRequest() && request.frame() === page.mainFrame()) navigations++; });
  await page.goto(core.origin);

  const overrides = page.getByRole('checkbox', { name: 'Override the other storage folders' });
  await expect(overrides).not.toBeChecked();
  await expect(page.getByRole('button', { name: /^Choose / })).toHaveCount(1);
  await page.getByRole('button', { name: 'Choose application home' }).click();
  await expect(page.getByLabel('Application home path')).toHaveValue('/disk/.g0litellama');
  await overrides.check();
  await expect(page.getByRole('button', { name: /^Choose / })).toHaveCount(5);
  const models = page.getByLabel('Model folder path');
  await models.fill('/existing/models');
  selected = null;
  await page.getByRole('button', { name: 'Choose model folder' }).click();
  await expect(models).toHaveValue('/existing/models');
  await page.getByLabel('Username', { exact: true }).fill(core.credentials.username);
  await fillPassword(page.getByLabel('Password', { exact: true }), core.credentials.password);
  const submit = page.getByRole('button', { name: 'Create account', exact: true });
  await submit.click();
  await expect(page.getByRole('main').getByRole('alert')).toContainText('The model folder is read-only.');
  expect(submitted).toEqual([{ applicationHome: '/disk/.g0litellama', modelFolder: '/existing/models' }]);
  await overrides.uncheck();
  await submit.click();
  await expect(page.getByRole('navigation', { name: 'Workspace', exact: true })).toBeVisible();
  expect(submitted[1]).toEqual({ applicationHome: '/disk/.g0litellama' });
  expect(navigations).toBe(1);
});

test('opens each Settings address on reload, preserves preferences, and saves browser storage separately', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/settings`);
  await expect(page).toHaveURL(`${core.origin}/settings/account`);
  const sections = page.getByRole('navigation', { name: 'Settings sections' });
  for (const [slug, label] of [
    ['account', 'Account and API key'], ['storage', 'Storage'], ['appearance', 'Appearance'],
    ['maintenance', 'Maintenance'], ['about', 'About this machine'],
  ]) {
    await sections.getByRole('link', { name: label, exact: true }).click();
    await page.reload();
    await expect(page).toHaveURL(`${core.origin}/settings/${slug}`);
    await expect(page.getByRole('heading', { name: label, exact: true, level: 2 })).toBeVisible();
    await expect(sections.getByRole('link', { name: label, exact: true })).toHaveAttribute('aria-current', 'page');
  }

  const about = page.getByRole('main');
  for (const label of ['Hardware inventory', 'CPU', 'GPUs', 'Accelerators', 'Database', 'LiteRT runtimes', 'llama.cpp runtimes', 'Backend config', 'Persistence']) {
    await expect(about.getByText(label, { exact: true })).toBeVisible();
  }
  await expect(about.getByText(/g0litellama version|app version/i)).toHaveCount(0);

  await sections.getByRole('link', { name: 'Appearance' }).click();
  await page.getByRole('radio', { name: 'Light', exact: true }).check();
  await page.getByRole('radio', { name: 'Peony', exact: true }).check();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'peony');
  await page.reload();
  await expect(page.getByRole('radio', { name: 'Light', exact: true })).toBeChecked();
  await expect(page.getByRole('radio', { name: 'Peony', exact: true })).toBeChecked();

  await sections.getByRole('link', { name: 'Storage' }).click();
  await expect(page.getByText('Restart the core to apply.', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: /^Choose / })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Quit', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Restart', exact: true })).toHaveCount(0);
  const modelFolder = page.getByRole('article', { name: 'Model folder', exact: true });
  const newFolder = join(core.home, 'setup-fixture-models');
  await mkdir(newFolder);
  let updates = 0;
  page.on('request', (request) => {
    if (request.url() === endpoint(core.origin, '/host-configuration') && request.method() === 'PATCH') updates++;
  });
  await modelFolder.getByLabel('Model folder path').fill(newFolder);
  expect(updates).toBe(0);
  await modelFolder.getByRole('button', { name: 'Save model folder' }).click();
  await expect(modelFolder.getByText(newFolder, { exact: true })).toBeVisible();
  await expect(page.getByText('Model folder saved for next start.', { exact: true })).toBeVisible();
  expect(updates).toBe(1);
});

test('preserves a newer folder edit while the saved path refreshes', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const configuration = endpoint(core.origin, '/host-configuration');
  const saved = join(core.home, 'delayed-save');
  const draft = join(core.home, 'newer-draft');
  await mkdir(saved);
  let saving = false;
  let finishRefresh!: () => void;
  const release = new Promise<void>((resolve) => { finishRefresh = resolve; });
  await page.route(configuration, async (route) => {
    if (route.request().method() === 'PATCH') saving = true;
    else if (saving) await release;
    await route.continue();
  });

  await page.goto(`${core.origin}/settings/storage`);
  const modelFolder = page.getByRole('article', { name: 'Model folder', exact: true });
  const input = modelFolder.getByLabel('Model folder path');
  await input.fill(saved);
  const refresh = page.waitForRequest((request) => request.url() === configuration && request.method() === 'GET');
  await modelFolder.getByRole('button', { name: 'Save model folder' }).click();
  await refresh;
  try {
    await input.fill(draft);
  } finally {
    finishRefresh();
  }
  await expect(modelFolder.getByText(saved, { exact: true })).toBeVisible();
  await expect(input).toHaveValue(draft);
  await expect(modelFolder.getByRole('button', { name: 'Save model folder' })).toBeEnabled();
});

test('keeps both password fields on failure and explains a successful password change at browser sign-in', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/settings/account`);
  await page.getByRole('button', { name: 'Change password' }).click();
  const previous = page.getByLabel('Current password', { exact: true });
  const next = page.getByLabel('New password', { exact: true });
  const incorrect = randomPassword();
  const replacement = randomPassword();
  await fillPassword(previous, incorrect);
  await fillPassword(next, replacement);
  const save = page.getByRole('button', { name: 'Save password' });
  await save.click();
  await expect(page.getByRole('alert').filter({ hasText: 'Current password is incorrect.' })).toBeVisible();
  expect(await previous.inputValue() === incorrect, 'current input was retained').toBe(true);
  expect(await next.inputValue() === replacement, 'replacement input was retained').toBe(true);
  await fillPassword(previous, core.credentials.password);
  try {
    await save.click();
    await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
    await expect(page.getByText('Your password changed. Sign in with your new password.', { exact: true })).toBeVisible();
  } finally {
    await core.accountCommand(['set-password'], `${core.credentials.username}\n${core.credentials.password}\n`);
  }
});

test('opens account settings from the menu and copies, cancels, then replaces a disposable API key', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/settings/appearance`);
  await page.getByRole('button', { name: 'Account menu' }).click();
  await page.getByRole('menuitem', { name: 'Account and API key', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/settings/account`);
  await page.evaluate(() => {
    let copied = '';
    Object.defineProperty(navigator.clipboard, 'writeText', { value: async (value: string) => { copied = value; } });
    Object.defineProperty(navigator.clipboard, 'readText', { value: async () => copied });
  });
  const key = page.getByRole('textbox', { name: 'API key', exact: true });
  await expect(key).toHaveCount(0);
  try {
    await page.getByRole('button', { name: 'Show API key' }).click();
    await expect(key).toBeVisible();
    const original = await key.inputValue();
    await page.getByRole('button', { name: 'Copy API key' }).click();
    expect(await page.evaluate((value) => navigator.clipboard.readText().then((copied) => copied === value), original),
      'clipboard received the current disposable key').toBe(true);
    let replacements = 0;
    page.on('request', (request) => {
      if (request.url() === endpoint(core.origin, '/account/api-key') && request.method() === 'POST') replacements++;
    });
    const replace = page.getByRole('main').getByRole('button', { name: 'Replace API key', exact: true });
    const dialog = page.getByRole('dialog', { name: 'Replace API key?' });
    await replace.click();
    await expect(dialog).toContainText('The current key stops working at once.');
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    expect(replacements).toBe(0);
    expect(await key.inputValue() === original, 'cancel retained the disposable key').toBe(true);
    await replace.click();
    await dialog.getByRole('button', { name: 'Replace API key' }).click();
    await expect(dialog).toBeHidden();
    expect(replacements).toBe(1);
    const rotated = await key.inputValue();
    expect(Boolean(rotated) && rotated !== original, 'replacement produced a different nonempty key').toBe(true);
    const oldStatus = await fetch(`${core.origin}/v1/models`, { headers: { Authorization: `Bearer ${original}` } });
    expect(oldStatus.status).toBe(401);
    const newStatus = await fetch(`${core.origin}/v1/models`, { headers: { Authorization: `Bearer ${rotated}` } });
    expect(newStatus.status).not.toBe(401);
    await page.getByRole('button', { name: 'Hide API key' }).click();
    await expect(key).toHaveCount(0);
  } finally {
    await page.evaluate(() => {
      const input = document.querySelector<HTMLInputElement>('input[aria-label="API key"]');
      if (input) input.value = '';
    });
  }
});

test('requires the reset phrase and closes after the disposable core resets', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/settings/maintenance`);
  await expect(page.getByText('No runners are active.', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Factory Reset' }).click();
  const dialog = page.getByRole('dialog', { name: 'Factory Reset' });
  const confirm = dialog.getByRole('button', { name: 'Factory Reset' });
  const phrase = dialog.getByLabel('Type RESET APP STATE');
  await expect(confirm).toBeDisabled();
  await phrase.fill('reset app state');
  await expect(confirm).toBeDisabled();
  await phrase.fill('RESET APP STATE');
  const reset = page.waitForResponse(endpoint(core.origin, '/maintenance/reset'));
  await confirm.click();
  expect((await reset).status()).toBe(200);
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Factory Reset completed.', { exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Open Setup' }).click();
  await expect(page).toHaveURL(`${core.origin}/setup`);
});

const recommended = { key: 'fixture-llama', kind: 'llamacpp', backend: 'metal', installed: false, selected: false, recommended: true,
  label: 'Fixture llama.cpp', platform: 'darwin-arm64', version: 'fixture', updateState: 'current', targetFolder: '/fixture' };
const unavailable = { ...recommended, key: 'fixture-litert-blocked', kind: 'litert', backend: 'cpu', label: 'Fixture LiteRT-LM',
  unavailableReason: 'This platform has no compatible LiteRT-LM wheel.' };
const main = { id: 'setup-main', filename: 'Fixture Chat.gguf', targetPath: '/fixture/main.gguf', runtime: 'llamacpp', role: 'main',
  state: 'missing', sizeBytes: 1024 ** 3 };
const embedding = { ...main, id: 'setup-embedding', filename: 'Fixture Embedding.gguf', role: 'embedding' };
const runner = { id: 'fixture-setup-runner', runtime: 'llamacpp', backend: 'metal', role: 'main', launch: true,
  modelId: main.id, state: 'running', health: 'healthy' };

async function dispatch(page: Page, origin: string, type: string, payload: Record<string, unknown>) {
  const response = await page.request.post(endpoint(origin, '/actions'), { data: { type, source: 'api', payload } });
  expect(response.ok(), `fixture action ${type}`).toBe(true);
  return await response.json() as { actionId: string; revision: number };
}

async function task(page: Page, origin: string, taskId: string, kind: string, statePath: string) {
  await dispatch(page, origin, 'task:create', { taskId, kind, statePath, status: 'running' });
  return { ...await dispatch(page, origin, 'task:progress', { taskId, progress: { percent: 53, message: 'Fixture progress' } }), taskId };
}

test('installs each missing available item in place, displays progress, and retries a failed item alone', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(endpoint(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: {
    candidates: [recommended, unavailable, {
      ...unavailable, key: 'unavailable-alternate', recommended: false, label: 'Alternate runtime',
      unavailableReason: 'The alternate runtime is incompatible.',
    }], uvState: 'first-install',
  } }));
  await page.route(endpoint(core.origin, '/models'), (route) => route.fulfill({ json: {
    models: [main, embedding], defaultSetupModelIDs: [main.id, embedding.id],
  } }));
  const installs: string[] = [];
  await page.route(`${endpoint(core.origin, '/runtime-installs')}/*/install`, async (route) => {
    const id = route.request().url().split('/').at(-2)!;
    installs.push(id);
    const mutation = await task(page, core.origin, id, 'runtimeInstall', `runtimeInstalls.${id}`);
    await route.fulfill({ status: 202, json: mutation });
  });
  const downloads: string[] = [];
  const latestDownload = new Map<string, string>();
  await page.route(endpoint(core.origin, '/models/download'), async (route) => {
    const { id } = route.request().postDataJSON() as { id: string };
    downloads.push(id);
    const mutation = await task(page, core.origin, `${id}-${downloads.length}`, 'modelDownload', `models.${id}.download`);
    latestDownload.set(id, mutation.taskId);
    await route.fulfill({ status: 202, json: mutation });
  });
  await page.goto(`${core.origin}/`);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('link', { name: 'Setup 3 open steps' })).toBeVisible();
  await expect(page.getByRole('listitem', { name: unavailable.label }).getByText(unavailable.unavailableReason, { exact: true })).toBeVisible();
  await expect(page.getByText('· The alternate runtime is incompatible.', { exact: true })).toBeVisible();
  const install = page.getByRole('button', { name: 'Install recommended' });
  await install.click();
  await expect(page.getByRole('progressbar', { name: 'Task progress' })).toHaveCount(3);
  await expect(install).toBeDisabled();
  expect(installs).toEqual([recommended.key]);
  expect([...downloads].sort()).toEqual([embedding.id, main.id].sort());
  await expect(page).toHaveURL(`${core.origin}/setup`);
  const state = await page.request.get(endpoint(core.origin, '/state')).then((response) => response.json());
  const failedId = Object.values(state.tasks.items as Record<string, { id: string; statePath: string }>).find((row) =>
    row.statePath === `models.${main.id}.download`)!.id;
  await dispatch(page, core.origin, 'task:fail', { taskId: failedId, error: 'Fixture download interrupted' });
  const row = page.getByRole('listitem', { name: main.id, exact: true });
  await expect(row.getByRole('alert')).toContainText('Fixture download interrupted');
  await row.getByRole('button', { name: `Retry ${main.id}` }).click();
  await expect(row.getByRole('progressbar')).toHaveAttribute('value', '53');
  expect(downloads.filter((id) => id === main.id)).toHaveLength(2);
  expect(downloads.filter((id) => id === embedding.id)).toHaveLength(1);
  for (const taskId of [recommended.key, ...latestDownload.values()]) {
    await dispatch(page, core.origin, 'task:complete', { taskId });
  }
});

test('returns an install row to idle when the accepted task no longer exists', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(endpoint(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: {
    candidates: [recommended], uvState: 'path',
  } }));
  await page.route(endpoint(core.origin, '/models'), (route) => route.fulfill({ json: { models: [], defaultSetupModelIDs: [] } }));
  const taskId = 'fixture-setup-missing';
  await page.route(endpoint(core.origin, `/runtime-installs/${recommended.key}/install`), (route) =>
    route.fulfill({ status: 202, json: { taskId, actionId: taskId, revision: 1 } }));
  await page.goto(`${core.origin}/setup`);
  const install = page.getByRole('button', { name: 'Install recommended' });
  const missing = page.waitForResponse(endpoint(core.origin, `/tasks/${taskId}`));
  await install.click();
  expect((await missing).status()).toBe(404);
  await expect(page.getByRole('listitem', { name: recommended.label }).getByText('Missing', { exact: true })).toBeVisible();
  await expect(install).toBeEnabled();
});

test('signs in, installs in Setup and receives the first reply through the Main route', async ({ page, core }) => {
  const installedMain = { ...main, state: 'present' };
  await page.route(endpoint(core.origin, '/models'), (route) => route.fulfill({ json: {
    models: [installedMain], defaultSetupModelIDs: [installedMain.id],
  } }));
  let installed = false;
  await page.route(endpoint(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: {
    candidates: [{ ...recommended, installed, selected: installed }], uvState: 'path',
  } }));
  const installTask = 'fixture-setup-install';
  await page.route(endpoint(core.origin, `/runtime-installs/${recommended.key}/install`), async (route) => {
    const started = await task(page, core.origin, installTask, 'runtimeInstall', `runtimeInstalls.${recommended.key}`);
    await route.fulfill({ status: 202, json: started });
  });
  const discovery: LaunchDiscovery = {
    runtimes: [{ id: 'llamacpp', label: 'llama.cpp', ready: true, installed: true, supportedRoles: ['main'], backends: ['metal'], error: '' }],
    variants: [{ name: 'fixture-metal', backend: 'metal', ready: true, error: '',
      devices: [{ id: 'MTL0', target: 'Metal', description: 'Fixture GPU', verified: true }] }],
    models: [installedMain as LaunchDiscovery['models'][number]], profiles: [], options: [], errors: [],
    defaultSelection: {
      runtime: 'llamacpp', role: 'main', backend: 'metal', device: '', variant: 'fixture-metal', modelId: '',
      port: 9000, portAuto: false, offloadMode: 'fit-to-memory', customArgs: [], optionOverrides: {}, removedDefaults: [],
    },
  };
  await page.route(endpoint(core.origin, '/launch/discovery'), (route) => route.fulfill({ json: { discovery } }));
  const plans: unknown[] = [];
  await page.route(endpoint(core.origin, '/launch/plans'), (route) => {
    plans.push(route.request().postDataJSON());
    return route.fulfill({ json: { plan: { id: 'fixture-plan', expiresAt: new Date(Date.now() + 120_000).toISOString(),
      spec: { id: runner.id, port: 9482, runtime: runner.runtime, backend: runner.backend, role: 'main' },
      argv: [], displayCommand: 'fixture plan', warnings: [], blockers: [] } } });
  });
  let runnerState = '';
  let firstHealthyAt: string | undefined;
  await page.route(endpoint(core.origin, '/state/runners'), (route) => route.fulfill({ json: {
    runners: runnerState ? [{ ...runner, state: runnerState, firstHealthyAt, health: runnerState === 'running' ? 'healthy' : 'unknown' }] : [],
    routes: runnerState === 'running' ? { main: runner.id } : {},
  } }));
  let launches = 0;
  const taskId = (attempt: number) => `fixture-setup-launch-${attempt}`;
  await page.route(endpoint(core.origin, '/launches'), async (route) => {
    launches++;
    if (launches === 1) return route.fulfill({ status: 409, json: { error: { message: 'Fixture first launch conflict' } } });
    runnerState = 'starting';
    const started = await task(page, core.origin, taskId(launches), 'runnerStart', `runners.${runner.id}.start`);
    return route.fulfill({ status: 202, json: { ...started, runnerId: runner.id } });
  });
  await page.goto(core.origin);
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  const install = page.getByRole('region', { name: '1. Install' });
  await install.getByRole('button', { name: 'Install recommended' }).click();
  await expect(install.getByRole('progressbar')).toHaveAttribute('value', '53');
  installed = true;
  await dispatch(page, core.origin, 'task:complete', { taskId: installTask });
  await expect(install.getByText('Done', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Change', exact: true }).click();
  const newRunner = page.getByRole('region', { name: 'New runner' });
  await expect(page).toHaveURL(`${core.origin}/runners/new`);
  await expect(newRunner.getByRole('radio', { name: /Fixture Chat\.gguf/ })).toBeChecked();
  await expect(newRunner.getByRole('combobox', { name: 'Runtime', exact: true })).toContainText('llama.cpp');
  await expect(newRunner.getByRole('combobox', { name: 'Backend' })).toContainText(/metal/i);
  await expect(newRunner.getByRole('checkbox', { name: 'Choose an available port automatically' })).toBeChecked();
  await newRunner.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  const launchStep = page.getByRole('region', { name: '2. Launch the first runner' });
  const launch = launchStep.getByRole('button', { name: 'Launch', exact: true });
  await launch.click();
  await expect(page.getByRole('alert').filter({ hasText: 'Fixture first launch conflict' })).toBeVisible();
  await expect(launch).toBeEnabled();
  await launch.click();
  await expect(launchStep.getByRole('progressbar', { name: 'Task progress' })).toHaveAttribute('value', '53');
  expect(plans.at(-1)).toMatchObject({ modelId: main.id, role: 'main', runtime: 'llamacpp', backend: 'metal', portAuto: true });
  await page.reload();
  await expect(launchStep.getByText('Open', { exact: true })).toBeVisible();
  const firstMessage = page.getByRole('region', { name: '3. First message' });
  await expect(firstMessage.getByText('Open', { exact: true })).toBeVisible();
  await expect(firstMessage.getByRole('button', { name: 'Open Chat' })).toBeDisabled();
  await expect(launchStep.getByRole('progressbar')).toHaveAttribute('value', '53');
  await expect(launch).toBeDisabled();
  await expect(page.getByRole('link', { name: 'Setup 1 open steps' })).toBeVisible();

  runnerState = 'unavailable';
  await dispatch(page, core.origin, 'task:fail', { taskId: taskId(2), error: 'Fixture runner startup failed' });
  await page.reload();
  await expect(launchStep.getByRole('alert')).toContainText('Fixture runner startup failed');
  await expect(launch).toBeEnabled();
  await expect(page.getByRole('link', { name: 'Setup 1 open steps' })).toBeVisible();
  const retry = page.waitForResponse((response) => response.url() === endpoint(core.origin, '/launches') && response.status() === 202);
  await launch.click();
  expect(await (await retry).json()).toMatchObject({ taskId: taskId(3) });
  await expect(launchStep.getByRole('progressbar')).toHaveAttribute('value', '53');
  runnerState = 'running';
  firstHealthyAt = new Date().toISOString();
  await dispatch(page, core.origin, 'task:complete', { taskId: taskId(3), summary: `runner ${runner.id} started` });
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: /Setup/ })).toHaveCount(0);
  for (const step of ['1. Install', '2. Launch the first runner', '3. First message']) {
    await expect(page.getByRole('region', { name: step }).getByText('Done', { exact: true })).toBeVisible();
  }
  await page.getByRole('link', { name: 'Open Chat' }).click();
  await expect(page).toHaveURL(`${core.origin}/chat`);
  await expect(page.getByRole('combobox', { name: 'Runner' })).toContainText(runner.id);
  await page.route(endpoint(core.origin, `/runners/${runner.id}/chat/completions`), (route) => {
    const content = 'Fixture first reply';
    return route.request().postDataJSON().stream
      ? route.fulfill({ contentType: 'text/event-stream', body: `data: ${JSON.stringify({ choices: [{ delta: { content } }] })}\n\ndata: [DONE]\n\n` })
      : route.fulfill({ json: { choices: [{ message: { role: 'assistant', content } }] } });
  });
  await page.getByRole('textbox', { name: 'Message' }).fill('Check the Main route.');
  await page.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(page.getByRole('log', { name: 'Transcript' })).toContainText('Fixture first reply');

  const restartTask = 'fixture-setup-restart';
  const rail = page.getByRole('navigation', { name: 'Workspace' });
  runnerState = 'starting';
  await task(page, core.origin, restartTask, 'runnerStart', `runners.${runner.id}.start`);
  await page.goto(core.origin);
  await expect(rail.getByRole('link', { name: /Setup/ })).toHaveCount(0);
  await expect(page).toHaveURL(`${core.origin}/`);
  runnerState = 'unavailable';
  await dispatch(page, core.origin, 'task:fail', { taskId: restartTask, error: 'Fixture restart failed' });
  await page.goto(core.origin);
  await expect(rail.getByRole('link', { name: /Setup/ })).toHaveCount(0);
  await expect(page).toHaveURL(`${core.origin}/`);
  runnerState = 'stopped';
  await page.reload();
  await expect(rail.getByRole('link', { name: /Setup/ })).toHaveCount(0);
  await expect(page).toHaveURL(`${core.origin}/`);

  firstHealthyAt = undefined;
  await page.route(endpoint(core.origin, '/state'), async (route) => {
    const snapshot = await route.fetch();
    await route.fulfill({ response: snapshot, json: { ...await snapshot.json(), tasks: {} } });
  });
  for (const state of ['created', 'stopped']) {
    runnerState = state;
    await page.goto(core.origin);
    await expect(page).toHaveURL(`${core.origin}/`);
    await expect(page.getByRole('heading', { name: 'Runners', level: 1 })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: /Setup/ })).toHaveCount(0);
    await page.goto(`${core.origin}/setup`);
    await expect(launchStep.getByText('Done', { exact: true })).toBeVisible();
    await expect(launch).toBeDisabled();
    await expect(firstMessage.getByRole('button', { name: 'Open Chat' })).toBeDisabled();
  }
});

test('keeps Setup complete when the core has a healthy registered external Main runner', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const id = 'fixture-setup-external';
  const register = await page.request.post(endpoint(core.origin, '/runners'), { data: {
    id, runtime: 'llamacpp', role: 'main', backend: 'cpu', launch: false, upstream: core.origin,
  } });
  expect(register.status()).toBe(201);
  try {
    expect((await register.json()).runner).toMatchObject({ id, state: 'external', launch: false });
    await page.route(endpoint(core.origin, '/state/runners'), async (route) => {
      const response = await route.fetch();
      const state = await response.json();
      await route.fulfill({ response, json: { ...state, runners: state.runners.map((item: { id: string }) =>
        item.id === id ? { ...item, health: 'healthy' } : item) } });
    });
    await page.route(endpoint(core.origin, '/models'), (route) => route.fulfill({ json: {
      models: [{ ...main, state: 'present' }], defaultSetupModelIDs: [main.id],
    } }));
    await page.route(endpoint(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: {
      candidates: [{ ...recommended, installed: true }], uvState: 'path',
    } }));
    await page.goto(core.origin);
    await expect(page.getByRole('row').filter({ hasText: id })).toContainText('external');
    await expect(page).toHaveURL(`${core.origin}/`);
    await expect(page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: /Setup/ })).toHaveCount(0);
    await page.goto(`${core.origin}/setup`);
    const launchStep = page.getByRole('region', { name: '2. Launch the first runner' });
    await expect(launchStep.getByText('Done', { exact: true })).toBeVisible();
    await expect(launchStep.getByRole('button', { name: 'Launch', exact: true })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Open Chat' })).toBeDisabled();
  } finally {
    const close = await page.request.post(endpoint(core.origin, `/runners/${id}/close`));
    expect(close.ok()).toBe(true);
  }
});

test('clears a missing benchmark receipt and resets Tools after Factory Reset', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(endpoint(core.origin, '/state/runners'), (route) => route.fulfill({ json: { runners: [runner] } }));
  const missingId = 'fixture-benchmark-missing';
  let benchmarkCalls = 0;
  await page.route(endpoint(core.origin, '/benchmarks'), async (route) => {
    if (route.request().method() === 'GET') return route.fallback();
    const accepted = ++benchmarkCalls === 1
      ? { taskId: missingId, actionId: missingId, revision: 1 }
      : await task(page, core.origin, 'fixture-benchmark-running', 'runnerStart', 'benchmarks.current');
    await route.fulfill({ status: 202, json: accepted });
  });
  await page.goto(`${core.origin}/tools/benchmark`);
  const run = page.getByRole('button', { name: 'Run benchmark', exact: true });
  const missing = page.waitForResponse(endpoint(core.origin, `/tasks/${missingId}`));
  await run.click();
  expect((await missing).status()).toBe(404);
  await expect(run).toBeEnabled();
  await run.click();
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '53');
  await page.getByRole('tab', { name: 'Rerank', exact: true }).click();
  await page.getByRole('textbox', { name: 'Query', exact: true }).fill('Draft to reset');

  await page.getByRole('button', { name: 'Search and run', exact: true }).click();
  const search = page.getByRole('combobox', { name: 'Search commands', exact: true });
  await search.fill('Settings Maintenance');
  await page.getByRole('option', { name: /Settings, Maintenance/ }).click();
  await page.getByRole('button', { name: 'Factory Reset', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Factory Reset', exact: true });
  await dialog.getByLabel('Type RESET APP STATE').fill('RESET APP STATE');
  await dialog.getByRole('button', { name: 'Factory Reset', exact: true }).click();
  await expect(page.getByText('Factory Reset completed.', { exact: true })).toBeVisible();

  await page.getByRole('link', { name: 'Tools', exact: true }).click();
  await page.getByRole('tab', { name: 'Rerank', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Query', exact: true })).toHaveValue('');
  await page.getByRole('tab', { name: 'Benchmark', exact: true }).click();
  await expect(run).toBeEnabled();
  await expect(page.getByRole('button', { name: 'Cancel', exact: true })).toHaveCount(0);
});
