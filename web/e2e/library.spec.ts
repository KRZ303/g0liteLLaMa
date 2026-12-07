import { mkdir, rm, unlink, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect, type Locator, type Page } from '@playwright/test';
import type { LaunchDiscovery } from '../src/features/launch/launch';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

const native = (origin: string, path: string) => `${origin}${prefix}${path}`;
const tab = (page: Page, name: 'Models' | 'Runtimes') => page.getByRole('tab', { name: new RegExp(`^${name}\\b`) });
const button = (scope: Locator | Page, name: string) => scope.getByRole('button', { name, exact: true });
const runtime = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const candidate = (card: Locator, name: string) => card.getByRole('article', { name, exact: true });
const backend = (card: Locator, name: string) => card.getByRole('article', { name: `${name} backend`, exact: true });
const modelRow = (page: Page, name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
const suggestions = (page: Page) => page.getByRole('tab', { name: 'Suggestions', exact: true });
const dismissSuggestion = (row: Locator, filename: string) => button(row, `Dismiss suggestion for ${filename}`);

const onlineModel = {
  id: 'fixture-main', filename: 'Fixture Main.gguf', repo: 'fixture/main', runtime: 'litert', role: 'main',
  state: 'present', sizeBytes: 1024 ** 3, targetPath: '/fixture/models/main.gguf',
};
const defaultEmbedding = { ...onlineModel, id: 'fixture-embed', filename: 'Fixture Embedding.gguf', repo: 'fixture/embedding', runtime: 'llamacpp', role: 'embedding', state: 'missing' };
const defaultRerank = { ...onlineModel, id: 'fixture-rerank', filename: 'Fixture Reranking.gguf', repo: 'fixture/reranking', runtime: 'llamacpp', role: 'reranking', state: 'missing' };
const defaultModels = [onlineModel.id, defaultEmbedding.id, defaultRerank.id];
const llamaCPU = {
  key: 'linux-cpu', kind: 'llamacpp', backend: 'cpu', label: 'Linux CPU',
  platform: 'linux/amd64', version: 'b12774', releaseVersion: 'v1.1.0', installed: true, selected: true, recommended: true,
  targetFolder: '/fixture/runtimes/linux-cpu',
};
const llamaVulkan = { ...llamaCPU, key: 'linux-vulkan', label: 'Linux Vulkan', backend: 'vulkan', selected: false, recommended: false };
const llamaCUDA = { ...llamaCPU, key: 'linux-cuda', label: 'Linux CUDA', backend: 'cuda', installed: false, selected: false, recommended: false };
const liteRT = {
  ...llamaCPU, key: 'linux-litert', kind: 'litert', label: 'LiteRT Linux', installed: true, selected: true, recommended: true,
  version: '0.20.0', releaseVersion: undefined,
};
const runner = {
  id: 'fixture-model-runner', runtime: 'litert', backend: 'cpu', role: 'main', modelId: onlineModel.id,
  state: 'running', health: 'healthy', launch: true,
};

async function action(page: Page, origin: string, type: string, payload: Record<string, unknown>) {
  const response = await page.request.post(native(origin, '/actions'), { data: { type, source: 'api', payload } });
  expect(response.ok(), `fixture action ${type}`).toBe(true);
  return await response.json() as { actionId: string; revision: number };
}

async function task(page: Page, origin: string, taskId: string, kind: string, statePath: string, message: string, percent = 42) {
  await action(page, origin, 'task:create', { taskId, kind, statePath, status: 'running' });
  return action(page, origin, 'task:progress', { taskId, progress: { percent, message } });
}

async function capture(page: Page, name: string) {
  if (process.env.G0LITELLAMA_E2E_CAPTURE_LIBRARY === '1') {
    await page.screenshot({ path: test.info().outputPath(name), animations: 'disabled' });
  }
}

async function expectNoHorizontalOverflow(page: Page, view: string) {
  const overflow = await page.getByRole('main').evaluate((main) => {
    const scrollAreas = [...main.querySelectorAll<HTMLElement>('*')].filter((element) =>
      ['auto', 'scroll'].includes(getComputedStyle(element).overflowX));
    return [document.documentElement, document.body, main, ...scrollAreas]
      .filter(({ scrollWidth, clientWidth }) => scrollWidth > clientWidth + 1)
      .map((element) => `${element.id || element.getAttribute('data-slot') || element.tagName}: ${element.scrollWidth} > ${element.clientWidth}`);
  });
  expect.soft(overflow, `${view} fits in a ${page.viewportSize()?.width}px window`).toEqual([]);
}

test('fits model inventory at the minimum desktop window size', async ({ page, core }) => {
  await page.setViewportSize({ width: 1512, height: 900 });
  await seedBrowserSession(page, core.origin, core.credentials);
  const folder = `/fixture/models/${'LongModelCollection'.repeat(10)}`;
  const shardPath = `${folder}/${'QuantizedModel'.repeat(11)}-00001-of-00002.gguf`;
  const launchReason = `The runner cannot open ${shardPath}`;
  const model = { ...onlineModel, managed: true, targetPath: shardPath, launchUnavailableReason: launchReason,
    files: [{ relativePath: shardPath.slice(1), sizeBytes: 512 ** 3 }, { relativePath: 'pack-00002-of-00002.gguf', sizeBytes: 512 ** 3 }],
  };
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [model], modelFolder: folder } }));
  await page.goto(`${core.origin}/library/models`);

  const row = modelRow(page, model.filename);
  await expect(row.getByText(launchReason, { exact: true })).toBeVisible();
  await expectNoHorizontalOverflow(page, 'Models');
  await row.getByText('2 files', { exact: true }).click();
  await expect(row.getByText(model.files[0].relativePath, { exact: true })).toBeVisible();

  await page.setViewportSize({ width: 1280, height: 800 });
  await expectNoHorizontalOverflow(page, 'Models with expanded files');
  await capture(page, 'models-resized.png');
  await button(row, 'Delete').click();
  const deletion = page.getByRole('dialog', { name: `Delete ${model.filename}?`, exact: true });
  await expect(deletion).toContainText(shardPath);
  expect(await deletion.evaluate((dialog) => dialog.scrollWidth - dialog.clientWidth)).toBe(0);
  await button(deletion, 'Cancel').click();
  await expect(deletion).toBeHidden();
});

test('fits runtime inventory at the minimum desktop window size', async ({ page, core }) => {
  await page.setViewportSize({ width: 1512, height: 900 });
  await seedBrowserSession(page, core.origin, core.credentials);
  const unavailable = { ...llamaCUDA, unavailableReason: `No runtime found at /fixture/runtimes/${'MissingBackendFolder'.repeat(10)}` };
  await page.route(native(core.origin, '/runtime-installs'), (route) =>
    route.fulfill({ json: { candidates: [liteRT, llamaCPU, unavailable], uvState: 'path' } }));
  await page.route(native(core.origin, '/hardware'), (route) =>
    route.fulfill({ json: { os: 'linux', architecture: 'amd64' } }));
  await page.route(native(core.origin, '/backend-readiness'), (route) =>
    route.fulfill({ json: { revision: 1, backends: [] } }));
  await page.goto(`${core.origin}/library/runtimes`);
  const llama = runtime(page, 'llama.cpp');
  await expect(candidate(llama, unavailable.label)).toContainText(unavailable.unavailableReason);
  await expect(runtime(page, 'Hardware')).toContainText('linux amd64');
  await expectNoHorizontalOverflow(page, 'Runtimes');

  await page.setViewportSize({ width: 1280, height: 800 });
  await expectNoHorizontalOverflow(page, 'Runtimes');
  await capture(page, 'runtimes-resized.png');
  const installed = candidate(llama, llamaCPU.label);
  await expect(button(installed, 'Update')).toBeEnabled();
  await button(installed, 'Remove').click();
  const removal = page.getByRole('dialog', { name: `Remove ${llamaCPU.label}?`, exact: true });
  await expect(removal).toContainText(llamaCPU.targetFolder);
  await button(removal, 'Cancel').click();
});

test('keeps Library tabs at their addresses and opens the hardware details destination', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [onlineModel, defaultEmbedding], defaultSetupModelIDs: defaultModels } }));
  await page.route(native(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates: [liteRT], uvState: 'path' } }));
  await page.route(native(core.origin, '/hardware'), (route) => route.fulfill({ json: {
    os: 'linux', architecture: 'amd64', cpu: { model: 'Fixture processor', logicalCores: 12 },
    gpus: [{ name: 'Fixture GPU' }], accelerators: [{ id: 'vulkan' }, { id: 'npu' }],
  } }));
  await page.goto(`${core.origin}/library`);
  await expect(page).toHaveURL(`${core.origin}/library/models`);
  await expect(tab(page, 'Models')).toHaveAccessibleName('Models');
  await expect(page.getByRole('main').getByRole('tablist')).toHaveCount(1);
  await page.reload();
  await expect(tab(page, 'Models')).toHaveAttribute('aria-selected', 'true');
  await tab(page, 'Runtimes').click();
  await expect(page).toHaveURL(`${core.origin}/library/runtimes`);
  await page.reload();
  await expect(tab(page, 'Runtimes')).toHaveAttribute('aria-selected', 'true');
  await expect(tab(page, 'Runtimes')).toHaveAccessibleName('Runtimes 1 installed');
  const hardware = page.getByRole('region', { name: 'Hardware', exact: true });
  await expect(hardware.getByText('linux amd64 · Fixture processor · 12 logical cores · Fixture GPU · vulkan · npu', { exact: true })).toBeVisible();
  const workspace = page.locator('#main-content');
  await workspace.evaluate((element) => {
    element.style.height = '220px';
    element.scrollTop = 80;
    element.dispatchEvent(new Event('scroll'));
  });
  await expect.poll(() => workspace.evaluate((element) => element.scrollTop)).toBe(80);
  const rail = page.getByRole('navigation', { name: 'Workspace' });
  await rail.getByRole('link', { name: 'Chat', exact: true }).click();
  await rail.getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/library/runtimes`);
  await expect(tab(page, 'Runtimes')).toHaveAttribute('aria-selected', 'true');
  await expect.poll(() => workspace.evaluate((element) => element.scrollTop)).toBe(80);

  await hardware.getByRole('link', { name: 'Details', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/settings/about`);
});

test('filters Julia-1 as an optional Decision model', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const julia = { id: 'julia-1-gguf', filename: 'Julia-1-Q8_0.gguf', repo: 'ggml-org/Julia-1-GGUF', runtime: 'llamacpp',
    role: 'decision', state: 'missing', required: false };
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [onlineModel, julia], defaultSetupModelIDs: [onlineModel.id] } }));
  await page.goto(`${core.origin}/library/models`);
  await suggestions(page).click();
  await page.getByLabel('Role', { exact: true }).selectOption('decision');
  const row = modelRow(page, julia.filename);
  await expect(row.getByRole('cell', { name: 'Decision', exact: true })).toBeVisible();
  await expect(button(row, 'Download')).toBeEnabled();
  await expect(modelRow(page, onlineModel.filename)).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Recommended models' })).toHaveCount(0);
});

test('groups Linux candidates, selects an installed variant, and reports a runtime task in place', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const unavailable = { ...liteRT, installed: false, selected: false, unavailableReason: 'Requires glibc 2.27 or later.' };
  let candidates = [llamaCPU, llamaVulkan, llamaCUDA, unavailable];
  await page.route(native(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates, uvState: 'first-install' } }));
  const taskId = 'library-runtime-install';
  await page.route(native(core.origin, '/runtime-installs/linux-cuda/install'), async (route) => {
    expect(route.request().method()).toBe('POST');
    const result = await task(page, core.origin, taskId, 'runtimeInstall', 'runtimeInstalls.linux-cuda', 'Unpacking fixture CUDA runtime');
    await route.fulfill({ status: 202, json: { ...result, taskId } });
  });
  await page.route(native(core.origin, '/runtime-installs/linux-vulkan/select'), async (route) => {
    expect(route.request().method()).toBe('POST');
    candidates = candidates.map((item) => item.kind === 'llamacpp' ? { ...item, selected: item.key === llamaVulkan.key } : item);
    await route.fulfill({ json: { candidate: { ...llamaVulkan, selected: true } } });
  });
  await page.goto(`${core.origin}/library/runtimes`);
  const llama = runtime(page, 'llama.cpp');
  const lite = runtime(page, 'LiteRT-LM');
  await expect(llama.getByRole('article', { name: /^Linux / })).toHaveCount(3);
  await expect(candidate(llama, 'Linux CPU')).toContainText('Recommended');
  await expect(candidate(llama, 'Linux CPU').getByText('linux/amd64 · v1.1.0 (b12774)', { exact: true })).toBeVisible();
  await expect(lite.getByText('uv · Downloaded on the first LiteRT-LM install', { exact: true })).toBeVisible();
  const absent = candidate(lite, unavailable.label);
  await expect(absent.getByText('linux/amd64 · 0.20.0', { exact: true })).toBeVisible();
  await expect(absent).toContainText('Unavailable');
  await expect(absent).toContainText('Requires glibc 2.27 or later.');
  await expect(button(absent, 'Install')).toHaveCount(0);
  await button(candidate(llama, llamaVulkan.label), 'Select').click();
  await expect(candidate(llama, llamaVulkan.label).getByText('Selected', { exact: true })).toBeVisible();

  const cuda = candidate(llama, llamaCUDA.label);
  await expect(cuda.getByText('Not installed', { exact: true })).toBeVisible();
  await button(cuda, 'Install').click();
  await expect(cuda.getByRole('progressbar')).toHaveAttribute('value', '42');
  await expect(cuda).toContainText('Unpacking fixture CUDA runtime');
  await expect(button(cuda, 'Cancel')).toBeEnabled();
  await capture(page, 'runtime-install-progress.png');
  candidates = candidates.map((item) => item.key === llamaCUDA.key ? { ...item, installed: true } : item);
  await action(page, core.origin, 'task:complete', { taskId, summary: 'Fixture runtime installed' });
  await expect(cuda.getByText('Installed', { exact: true })).toBeVisible();
  await expect(page.getByText('Linux CUDA task completed.', { exact: true })).toBeVisible();
  await expect(button(cuda, 'Update')).toBeEnabled();

  await button(cuda, 'Remove').click();
  const confirm = page.getByRole('dialog', { name: 'Remove Linux CUDA?', exact: true });
  await expect(confirm).toContainText('Active managed runners block deletion.');
  await expect(confirm).toContainText(llamaCUDA.targetFolder);
  await expect(button(confirm, 'Cancel')).toBeFocused();
  await button(confirm, 'Cancel').click();
  await expect(confirm).toBeHidden();
  await capture(page, 'runtime-candidates.png');
});

test('rounds runtime task progress and retains a failed install on its entry after navigation', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(native(core.origin, '/runtime-installs'), (route) =>
    route.fulfill({ json: { candidates: [llamaCPU, llamaCUDA], uvState: 'path' } }));
  const taskId = 'library-runtime-failed-install';
  await page.route(native(core.origin, '/runtime-installs/linux-cuda/install'), async (route) => {
    const result = await task(page, core.origin, taskId, 'runtimeInstall', 'runtimeInstalls.linux-cuda', 'Unpacking fixture CUDA runtime', 9.0012);
    await route.fulfill({ status: 202, json: { ...result, taskId } });
  });
  await page.goto(`${core.origin}/library/runtimes`);
  const cuda = candidate(runtime(page, 'llama.cpp'), llamaCUDA.label);
  await button(cuda, 'Install').click();
  await expect(cuda.getByText('9% · Unpacking fixture CUDA runtime', { exact: true })).toBeVisible();
  await expect(cuda).not.toContainText('9.0012%');
  const error = 'The fixture CUDA archive could not be unpacked.';
  await action(page, core.origin, 'task:fail', { taskId, error });
  await expect(cuda).toContainText('The runtime installation failed.');
  await expect(cuda).toContainText(error);

  const rail = page.getByRole('navigation', { name: 'Workspace', exact: true });
  await rail.getByRole('link', { name: 'Chat', exact: true }).click();
  await rail.getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/library/runtimes`);
  await expect(cuda).toContainText(error);
  await button(cuda, 'Show output').click();
  const activityPanel = page.getByRole('region', { name: 'Activity', exact: true });
  await expect(activityPanel.getByRole('tab', { name: 'Logs' })).toHaveAttribute('aria-selected', 'true');
  await expect(activityPanel.getByRole('combobox', { name: 'Source' })).toHaveValue('runtime:linux-cuda');
  await button(cuda, 'Dismiss error').click();
  await expect(cuda).not.toContainText(error);
  await expect(button(cuda, 'Install')).toBeEnabled();
  await rail.getByRole('link', { name: 'Chat', exact: true }).click();
  await rail.getByRole('link', { name: 'Library', exact: true }).click();
  await expect(cuda).toBeVisible();
  await expect(cuda).not.toContainText(error);
});

test('keeps a failed runtime removal in the confirmation, candidate, and toast', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const fixture = { ...llamaVulkan, key: 'linux-vulkan-removal' };
  await page.route(native(core.origin, '/runtime-installs'), (route) =>
    route.fulfill({ json: { candidates: [fixture], uvState: 'path' } }));
  const taskId = 'library-runtime-failed-removal';
  await page.route(native(core.origin, `/runtime-installs/${fixture.key}`), async (route) => {
    expect(route.request().method()).toBe('DELETE');
    const result = await task(page, core.origin, taskId, 'runtimeDelete', `runtimeInstalls.${fixture.key}`, 'Removing fixture runtime');
    await route.fulfill({ status: 202, json: { ...result, taskId } });
  });
  await page.goto(`${core.origin}/library/runtimes`);
  const vulkan = candidate(runtime(page, 'llama.cpp'), fixture.label);
  await button(vulkan, 'Remove').click();
  const confirm = page.getByRole('dialog', { name: `Remove ${fixture.label}?`, exact: true });
  const accepted = page.waitForResponse(native(core.origin, `/runtime-installs/${fixture.key}`));
  await button(confirm, 'Remove runtime').click();
  expect((await accepted).status()).toBe(202);
  await expect(button(confirm, 'Remove runtime')).toBeDisabled();
  const error = 'The fixture runtime folder could not be removed.';
  await action(page, core.origin, 'task:fail', { taskId, error });
  await expect(confirm.getByRole('alert')).toContainText('The runtime removal failed.');
  await expect(confirm.getByRole('alert')).toContainText(error);
  await expect(button(confirm, 'Show output')).toBeVisible();
  const toast = page.locator('[data-sonner-toast]').filter({ hasText: `${fixture.label} task failed.` });
  await button(toast, 'Show output').click();
  await expect(confirm).toBeHidden();
  const activityPanel = page.getByRole('region', { name: 'Activity', exact: true });
  await expect(activityPanel.getByRole('tab', { name: 'Logs' })).toHaveAttribute('aria-selected', 'true');
  await expect(activityPanel.getByRole('combobox', { name: 'Source' })).toHaveValue(`runtime:${fixture.key}`);
  await expect(vulkan.getByRole('alert')).toContainText(error);
});

test('opens output for runtime check and backend probe failures', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const check = { ...liteRT, key: 'fixture-check', label: 'Fixture failed check', installed: false,
    selected: false, updateState: 'update-needed', diagnostic: 'Fixture runtime version check failed.' };
  await page.route(native(core.origin, '/runtime-installs'), (route) =>
    route.fulfill({ json: { candidates: [liteRT, check], uvState: 'path' } }));
  await page.route(native(core.origin, '/backend-readiness'), (route) => route.fulfill({ json: {
    revision: 1, backends: [{ runtime: 'litert', backend: 'gpu', detectedState: 'likely', effectiveState: 'likely',
      probeState: 'unknown', operatorOverride: 'default', sources: [] }],
  } }));
  const taskId = 'library-failed-gpu-probe';
  await page.route(native(core.origin, '/backend-probes'), async (route) => {
    const result = await task(page, core.origin, taskId, 'backendProbe', 'backendProbes', 'Running fixture GPU probe');
    await route.fulfill({ status: 202, json: { ...result, taskId } });
  });
  await page.goto(`${core.origin}/library/runtimes`);
  const lite = runtime(page, 'LiteRT-LM');
  const activityBar = page.getByRole('button', { name: /^Activity\b/ });
  const activityPanel = page.getByRole('region', { name: 'Activity', exact: true });
  const source = activityPanel.getByRole('combobox', { name: 'Source' });
  const toasts = page.locator('[data-sonner-toast]');
  await expect(candidate(lite, check.label).getByRole('alert')).toContainText(check.diagnostic);
  await button(toasts.filter({ hasText: `${check.label} check failed.` }), 'Show output').click();
  await expect(source).toHaveValue(`runtime:${check.key}`);
  await activityBar.click();
  await button(candidate(lite, check.label), 'Show output').click();
  await expect(source).toHaveValue(`runtime:${check.key}`);
  await activityBar.click();

  const gpu = backend(lite, 'GPU');
  await button(gpu, 'Probe').click();
  const progress = gpu.getByRole('progressbar');
  await expect(progress).toBeVisible();
  await expect(progress).toHaveAttribute('value', '42');
  const error = 'Fixture GPU probe failed.';
  await action(page, core.origin, 'task:fail', { taskId, error });
  await expect(gpu.getByRole('alert')).toContainText(error);
  await button(toasts.filter({ hasText: 'LiteRT-LM GPU probe task failed.' }), 'Show output').click();
  await expect(source).toHaveValue('probe:gpu');
  await activityBar.click();
  await button(gpu, 'Show output').click();
  await expect(source).toHaveValue('probe:gpu');
});

test('probes one backend, applies each revisioned override, and offers the probed backend in New runner', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [onlineModel] } }));
  await page.route(native(core.origin, '/state/runners'), (route) => route.fulfill({ json: { runners: [runner], routes: { main: runner.id } } }));
  await page.route(native(core.origin, '/runtime-installs'), (route) => route.fulfill({ json: { candidates: [llamaCPU, liteRT], uvState: 'managed' } }));
  let revision = 4;
  const records = [
    { runtime: 'llamacpp', backend: 'cpu', detectedState: 'available', effectiveState: 'available', probeState: 'unknown', operatorOverride: 'default' },
    { runtime: 'litert', backend: 'cpu', detectedState: 'available', effectiveState: 'available', probeState: 'unknown', operatorOverride: 'default' },
    { runtime: 'litert', backend: 'gpu', detectedState: 'likely', effectiveState: 'likely', probeState: 'unknown', probeDetail: '', operatorOverride: 'default' },
    { runtime: 'litert', backend: 'npu', detectedState: 'unsupported', effectiveState: 'unsupported', probeState: 'unknown', operatorOverride: 'default' },
  ];
  const report = () => ({ revision, backends: records.map((record) => ({
    ...record, reason: 'Fixture detection reason', sources: ['hardware fixture'], doctorMessages: ['Fixture diagnostic message'],
  })) });
  const overrides: unknown[] = [];
  const probes: unknown[] = [];
  await page.route(native(core.origin, '/backend-readiness'), (route) => route.fulfill({ json: report() }));
  const taskId = 'library-gpu-probe';
  await page.route(native(core.origin, '/backend-probes'), async (route) => {
    probes.push(route.request().postDataJSON());
    const result = await task(page, core.origin, taskId, 'backendProbe', 'backendProbes', 'Running fixture GPU probe');
    await route.fulfill({ status: 202, json: { ...result, taskId } });
  });
  const cpu = records[1];
  const gpu = records[2];
  await page.route(native(core.origin, '/backend-overrides'), async (route) => {
    const request = route.request().postDataJSON() as { revision: number; action: 'enable' | 'disable' | 'clear' };
    expect(route.request().method()).toBe('PATCH');
    expect(request.revision).toBe(revision);
    overrides.push(request);
    revision += 1;
    cpu.operatorOverride = { enable: 'enabled', disable: 'disabled', clear: 'default' }[request.action];
    cpu.effectiveState = request.action === 'disable' ? 'blocked' : 'available';
    await route.fulfill({ json: { revision, override: cpu.operatorOverride } });
  });
  await page.route(native(core.origin, '/launch/discovery'), (route) => {
    const discovery = {
      defaultSelection: { runtime: 'litert', backend: 'cpu', role: 'main', modelId: onlineModel.id, portAuto: true },
      runtimes: [{ id: 'litert', installed: true, ready: true, label: 'LiteRT-LM', supportedRoles: ['main'],
        backends: [cpu, gpu].filter(({ effectiveState }) => effectiveState === 'available').map(({ backend }) => backend), error: '' }],
      models: [onlineModel], variants: [], profiles: [], options: [], errors: [], backendReadiness: report(),
    } satisfies Omit<LaunchDiscovery, 'defaultSelection' | 'models' | 'backendReadiness'> & Record<string, unknown>;
    return route.fulfill({ json: { discovery } });
  });
  await page.goto(`${core.origin}/library/runtimes`);
  const lite = runtime(page, 'LiteRT-LM');
  const llama = runtime(page, 'llama.cpp');
  const gpuRow = backend(lite, 'GPU');
  const cpuRow = backend(lite, 'CPU');
  await expect(backend(llama, 'CPU')).toBeVisible();
  await expect(backend(lite, 'NPU')).toContainText('unsupported');
  await expect(button(lite, 'Probe')).toHaveCount(2);
  await expect(button(llama, 'Probe')).toHaveCount(0);
  await expect(button(backend(lite, 'NPU'), 'Probe')).toHaveCount(0);
  await expect(page.getByText(/Enable with warning|Run and mark failed/)).toHaveCount(0);
  await button(gpuRow, 'Evidence and recovery').click();
  await expect(gpuRow).toContainText('Fixture detection reason');
  await expect(gpuRow).toContainText('hardware fixture');
  await expect(gpuRow).toContainText('Fixture diagnostic message');
  await button(gpuRow, 'Probe').click();
  await expect(gpuRow.getByRole('progressbar')).toHaveAttribute('value', '42');
  await expect(gpuRow).toContainText('Running fixture GPU probe');
  expect(probes).toEqual([{ managed: [{ runtime: 'litert', backend: 'gpu' }] }]);
  const rail = page.getByRole('navigation', { name: 'Workspace', exact: true });
  await rail.getByRole('link', { name: 'Chat', exact: true }).click();
  await rail.getByRole('link', { name: 'Library', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/library/runtimes`);
  await expect(lite.getByRole('progressbar')).toHaveAttribute('value', '42');
  await expect(lite).toContainText('Running fixture GPU probe');
  await expect(button(gpuRow, 'Probe')).toBeDisabled();
  gpu.probeState = 'available';
  gpu.effectiveState = 'available';
  gpu.probeDetail = 'Fixture GPU probe passed';
  revision += 1;
  await action(page, core.origin, 'task:complete', { taskId, summary: 'Fixture GPU probe passed' });
  await expect(gpuRow).toContainText(/Probe\s+available/i);
  await button(gpuRow, 'Evidence and recovery').click();
  await expect(gpuRow).toContainText(gpu.probeDetail);

  async function setOverride(label: string) {
    await button(cpuRow, 'Override').click();
    await page.getByRole('menuitem', { name: new RegExp(`^${label}\\b`) }).click();
  }
  await setOverride('Force off');
  await expect(cpuRow).toContainText(/Effective\s+blocked/i);
  await expect(cpuRow.getByText('Override active', { exact: true })).toBeVisible();
  await setOverride('Force on');
  await expect(cpuRow).toContainText(/Effective\s+available/i);
  await expect(cpuRow.getByText('Override active', { exact: true })).toBeVisible();
  await setOverride('Use detected state');
  await expect(cpuRow.getByText('Override active', { exact: true })).toHaveCount(0);
  expect(overrides).toEqual([
    { runtime: 'litert', backend: 'cpu', action: 'disable', revision: 5 },
    { runtime: 'litert', backend: 'cpu', action: 'enable', revision: 6 },
    { runtime: 'litert', backend: 'cpu', action: 'clear', revision: 7 },
  ]);
  await capture(page, 'runtime-readiness-results.png');
  await page.getByRole('link', { name: 'Runners', exact: true }).click();
  await button(page, 'New runner').click();
  const panel = page.getByRole('region', { name: 'New runner', exact: true });
  const picker = panel.getByRole('combobox', { name: 'Backend', exact: true });
  await picker.click();
  await page.getByRole('option', { name: /^gpu\b/i }).click();
  await expect(picker).toContainText(/gpu/i);
});

test('downloads only missing defaults and keeps model state, source, and delete feedback in Suggestions', async ({ page, core }) => {
  test.setTimeout(45_000);
  await seedBrowserSession(page, core.origin, core.credentials);
  const gated = { ...onlineModel, id: 'fixture-gated', filename: 'Fixture Gated.gguf', state: 'error',
    source: 'huggingface', lastError: 'Access to the gated model is restricted.' };
  let models = [onlineModel, defaultEmbedding, defaultRerank, gated];
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models, defaultSetupModelIDs: defaultModels } }));
  await page.route(native(core.origin, '/state/runners'), (route) => route.fulfill({ json: { runners: [runner], routes: { main: runner.id } } }));
  const downloads: unknown[] = [];
  await page.route(native(core.origin, '/models/download'), async (route) => {
    const request = route.request().postDataJSON() as { id: string; source: { type: string } };
    downloads.push(request);
    const taskId = `download-${request.id}`;
    const latest = await task(page, core.origin, taskId, 'modelDownload', `models.${request.id}.download`, 'Downloading fixture model');
    await route.fulfill({ status: 202, json: { ...latest, taskId } });
  });
  const deletes: unknown[] = [];
  await page.route(native(core.origin, '/models/delete'), async (route) => {
    deletes.push(route.request().postDataJSON());
    models = models.map((model) => model.id === onlineModel.id ? { ...model, state: 'missing' } : model);
    await route.fulfill({ json: { models } });
  });
  await page.goto(`${core.origin}/library/models`);
  await suggestions(page).click();
  const ready = modelRow(page, onlineModel.filename);
  const embedding = modelRow(page, defaultEmbedding.filename);
  const reranking = modelRow(page, defaultRerank.filename);
  const failure = modelRow(page, gated.filename);
  const recommended = page.getByRole('region', { name: 'Recommended models', exact: true });
  await expect(recommended).toContainText('2 models missing');
  for (const [row, state, action] of [[ready, 'Downloaded', 'Delete'], [embedding, 'Not downloaded', 'Download'], [failure, 'Failed', 'Retry']] as const) {
    await expect(row.getByText(state, { exact: true })).toBeVisible();
    await expect(row.getByRole('button', { name: /^Dismiss suggestion for / })).toBeEnabled();
    await expect(button(row, action)).toBeEnabled();
  }
  await expect(ready).toContainText('1.0 GiB');
  await expect(ready).toContainText(`Used by ${runner.id}`);
  await expect(failure).toContainText(gated.lastError);
  await expect(failure).toContainText('HF_TOKEN');
  await expect(button(page, 'Download source · Hugging Face')).toHaveAttribute('aria-expanded', 'false');
  await capture(page, 'model-suggestions.png');

  await page.getByLabel('Find', { exact: true }).fill('fixture main');
  await expect(ready).toBeVisible();
  await expect(embedding).toHaveCount(0);
  await page.getByLabel('Find', { exact: true }).fill('');
  await page.getByLabel('Role', { exact: true }).selectOption('embedding');
  await expect(embedding).toBeVisible();
  await expect(reranking).toHaveCount(0);
  await page.getByLabel('Role', { exact: true }).selectOption('all');
  await page.getByLabel('Runtime', { exact: true }).selectOption('litert');
  await expect(ready).toBeVisible();
  await expect(embedding).toHaveCount(0);
  await page.getByLabel('Runtime', { exact: true }).selectOption('all');
  await page.getByLabel('State', { exact: true }).selectOption('error');
  await expect(failure).toBeVisible();
  await expect(ready).toHaveCount(0);
  await page.getByLabel('State', { exact: true }).selectOption('all');

  await button(recommended, 'Download recommended').click();
  for (const row of [embedding, reranking]) {
    await expect(row.getByText('Downloading', { exact: true })).toBeVisible();
    await expect(row.getByRole('progressbar')).toHaveAttribute('value', '42');
    await expect(row.getByRole('button', { name: /^Dismiss suggestion for / })).toBeEnabled();
    await expect(button(row, 'Cancel')).toBeEnabled();
  }
  expect(downloads).toHaveLength(2);
  expect(downloads).toEqual(expect.arrayContaining([
    { id: defaultEmbedding.id, source: { type: 'huggingface' } }, { id: defaultRerank.id, source: { type: 'huggingface' } },
  ]));
  await expect(button(recommended, 'Download recommended')).toBeDisabled();

  await page.getByLabel('State', { exact: true }).selectOption('downloading');
  models = models.map((model) => model.id === defaultEmbedding.id ? { ...model, state: 'present' } : model);
  await action(page, core.origin, 'task:complete', { taskId: `download-${defaultEmbedding.id}`, summary: 'Fixture transfer verified' });
  await expect(embedding).toHaveCount(0);
  await expect(page.getByText(`${defaultEmbedding.filename} task completed.`, { exact: true })).toBeVisible();

  const rail = page.getByRole('navigation', { name: 'Workspace', exact: true });
  await rail.getByRole('link', { name: 'Chat', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/chat`);
  models = models.map((model) => model.id === defaultRerank.id ? { ...model, state: 'present' } : model);
  await action(page, core.origin, 'task:complete', { taskId: `download-${defaultRerank.id}`, summary: 'Fixture transfer verified' });
  const rerankNotice = page.getByText(`${defaultRerank.filename} task completed.`, { exact: true });
  await expect(rerankNotice).toBeVisible();
  await rail.getByRole('link', { name: 'Library', exact: true }).click();
  await suggestions(page).click();
  await expect(recommended).toHaveCount(0);
  await expect(rerankNotice).toHaveCount(1);
  const note = embedding.getByText('Download completed.', { exact: true });
  await expect(note).toBeVisible();
  await expect(note).toHaveCount(0, { timeout: 12_000 });
  await expect(button(embedding, 'Delete')).toBeEnabled();

  await button(ready, 'Delete').click();
  const confirm = page.getByRole('dialog', { name: `Delete ${onlineModel.filename}?`, exact: true });
  await expect(confirm).toContainText(runner.id);
  await expect(confirm).toContainText(onlineModel.targetPath);
  await capture(page, 'model-delete-confirmation.png');
  await button(confirm, 'Delete model').click();
  await expect(confirm).toBeHidden();
  await expect(button(ready, 'Download')).toBeEnabled();
  expect(deletes).toEqual([{ confirm: 'DELETE MODELS', ids: [onlineModel.id] }]);

  await button(page, 'Download source · Hugging Face').click();
  const url = page.getByLabel('Nextcloud public share URL', { exact: true });
  await url.fill('https://cloud.example/s/disposable');
  await button(failure, 'Retry').click();
  await expect(button(failure, 'Cancel')).toBeEnabled();
  expect(downloads.at(-1)).toEqual({ id: gated.id, source: { type: 'nextcloud', publicShareUrl: 'https://cloud.example/s/disposable' } });
  await button(page, 'Clear source').click();
  await expect(url).toHaveValue('');
  await url.fill('https://cloud.example/s/disposable');
  await page.reload();
  await suggestions(page).click();
  await button(page, 'Download source · Hugging Face').click();
  await expect(page.getByLabel('Nextcloud public share URL', { exact: true })).toHaveValue('');
  const cancelled = page.waitForResponse(native(core.origin, `/tasks/download-${gated.id}/cancel`));
  await button(failure, 'Cancel').click();
  expect((await cancelled).ok()).toBe(true);
  await expect(button(failure, 'Retry')).toBeEnabled();
});

test('dismisses a downloading suggestion and keeps its transfer in Activity', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const filename = 'Qwen3.5-0.8B-UD-Q8_K_XL.gguf';
  const taskId = 'download-during-dismissal';
  const statePath = 'models.qwen35-08b-gguf.download';
  const message = 'Downloading the fixture for active dismissal';
  await task(page, core.origin, taskId, 'modelDownload', statePath, message);
  try {
    const mutations: string[] = [];
    page.on('request', (request) => {
      if (request.method() !== 'GET' && request.url().startsWith(native(core.origin, '/'))) {
        mutations.push(new URL(request.url()).pathname);
      }
    });
    await page.goto(`${core.origin}/library/suggestions`);
    const row = modelRow(page, filename);
    await expect(row.getByText('Downloading', { exact: true })).toBeVisible();
    await expect(button(row, 'Cancel')).toBeEnabled();
    await dismissSuggestion(row, filename).click();
    await expect(row).toHaveCount(0);
    await expect(page.getByText(`${filename} suggestion dismissed.`, { exact: true })).toBeVisible();

    await page.getByRole('button', { name: /^Activity\b/ }).click();
    const activeTransfer = page.getByRole('article', { name: `modelDownload: ${statePath}`, exact: true });
    await expect(activeTransfer.getByText('running', { exact: true })).toBeVisible();
    await expect(activeTransfer.getByText(`42% · ${message}`, { exact: true })).toBeVisible();
    await expect(button(activeTransfer, 'Cancel')).toBeEnabled();
    expect(mutations.filter((path) => path.startsWith(`${prefix}/models/`) || path.endsWith('/cancel')))
      .toEqual([`${prefix}/models/dismiss`]);
  } finally {
    await action(page, core.origin, 'task:complete', { taskId, summary: 'Fixture transfer finished' });
  }
});

test('dismisses optional Qwen suggestions across a core restart and keeps the model files', async ({ page, core }) => {
  await page.setViewportSize({ width: 1512, height: 900 });
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await seedBrowserSession(page, core.origin, core.credentials);
  const embedding = 'Qwen3-VL-Embedding-2B-Q4_K_M.gguf';
  const reranker = 'Qwen3-VL-Reranker-2B-Q4_K_M.gguf';
  const projector = 'mmproj-Qwen3-VL-Reranker-2B-F16.gguf';
  const folder = join(core.home, '.g0liteLLaMa', 'models', 'llamacpp', 'reranking');
  await mkdir(folder, { recursive: true });
  const files = [join(folder, reranker), join(folder, projector)];
  try {
    for (const path of files) await writeFile(path, 'fixture model artifact', { flag: 'wx' });
    await page.goto(`${core.origin}/library/suggestions`);
    const region = page.getByRole('region', { name: 'Suggested models', exact: true });
    const embeddingRow = modelRow(page, embedding);
    const rerankerRow = modelRow(page, reranker);
    await expect(embeddingRow.getByRole('cell', { name: 'Embedding', exact: true })).toBeVisible();
    await expect(button(embeddingRow, 'Download')).toBeEnabled();
    await expect(rerankerRow.getByRole('cell', { name: 'Reranking', exact: true })).toBeVisible();
    await expect(rerankerRow.getByText('Downloaded', { exact: true })).toBeVisible();
    await expectNoHorizontalOverflow(page, 'Suggestions with dismissal controls');
    await page.getByLabel('Find', { exact: true }).fill('qwen3-vl');
    await capture(page, 'dismiss-model-suggestions.png');
    await dismissSuggestion(embeddingRow, embedding).focus();
    await page.keyboard.press('Enter');
    await expect(embeddingRow).toHaveCount(0);
    await expect(region).toBeFocused();
    await expect(page.getByText(`${embedding} suggestion dismissed.`, { exact: true })).toBeVisible();
    await capture(page, 'dismissed-qwen-embedding.png');
    await dismissSuggestion(rerankerRow, reranker).click();
    await expect(rerankerRow).toHaveCount(0);
    await tab(page, 'Models').click();
    await expect(rerankerRow.getByText('On disk', { exact: true })).toBeVisible();
    expect(pageErrors).toEqual([]);
    await expect(dismissSuggestion(rerankerRow, reranker)).toHaveCount(0);
    await rerankerRow.getByText('2 files', { exact: true }).click();
    await expect(rerankerRow.getByText(new RegExp(projector))).toBeVisible();

    await core.restart();
    await seedBrowserSession(page, core.origin, core.credentials);
    await page.goto(`${core.origin}/library/suggestions`);
    await expect(page.getByRole('table', { name: 'Model suggestions', exact: true })).toBeVisible();
    await expect(embeddingRow).toHaveCount(0);
    await expect(rerankerRow).toHaveCount(0);
    await tab(page, 'Models').click();
    await expect(rerankerRow.getByText('On disk', { exact: true })).toBeVisible();
  } finally {
    await Promise.all(files.map((path) => rm(path, { force: true })));
  }
});

test('shows inventory error details and marks a complete mismatched model as on disk', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(native(core.origin, '/state/runners'), (route) => route.fulfill({ json: { runners: [] } }));
  const detail = [
    'The fixture catalog is unavailable.',
    'The request reached the fixture server.',
    'The transfer ended before data arrived.',
    'Retry to read the fixture inventory.',
  ].join('\n');
  let fail = true;
  await page.route(native(core.origin, '/models'), (route) => fail
    ? route.fulfill({ status: 403, json: { error: { message: detail } } })
    : route.fulfill({ json: { models: [{ ...onlineModel, verification: 'mismatch', actualSha256: 'a'.repeat(64) }] } }));
  await page.goto(`${core.origin}/library/models`);
  const alert = page.getByRole('alert').filter({ hasText: 'The model inventory could not be loaded.' });
  await expect(alert).toContainText(detail);
  const serverText = alert.getByText(detail, { exact: true });
  await expect(serverText).toHaveCSS('-webkit-line-clamp', '3');
  await button(alert, 'Show more').click();
  await expect(serverText).toHaveCSS('-webkit-line-clamp', 'none');
  fail = false;
  await button(page, 'Retry').click();
  const row = modelRow(page, onlineModel.filename);
  await expect(row.getByText('On disk', { exact: true })).toBeVisible();
  await expect(row.getByText('Unverified', { exact: true })).toBeVisible();
  await expect(row).toContainText('This file differs from the pinned checksum. The publisher can have replaced it.');
  await expect(button(row, 'Download again')).toHaveCount(0);
  await expect(button(row, 'Delete')).toBeEnabled();
});

test('refreshes real files in the configured folder and offers a loose LiteRT-LM model to New runner', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const folder = join(core.home, '.g0liteLLaMa', 'models');
  const lite = 'Copied.LITERTLM';
  const unknown = 'weights.safetensors';
  const firstShard = 'pack-00001-of-00002.gguf';
  const secondShard = 'pack-00002-of-00002.gguf';
  const builtIn = 'gemma-4-E2B-it.litertlm';
  const nested = join(folder, 'copied-subdirectory');
  const standardLocation = join(folder, 'litert', 'main');
  const fixtureFiles: string[] = [];
  async function writeFixture(path: string, content: string) {
    await writeFile(path, content, { flag: 'wx' });
    fixtureFiles.push(path);
  }

  try {
    await mkdir(folder, { recursive: true });
    await page.goto(`${core.origin}/library/models`);
    await expect(tab(page, 'Models')).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByText(folder, { exact: true })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Storage settings', exact: true })).toHaveAttribute('href', '/settings/storage');
    await expect(page.getByText('No model files are present in this folder.', { exact: true })).toBeVisible();

    await mkdir(nested, { recursive: true });
    await writeFixture(join(folder, lite), 'fixture litert model');
    await writeFixture(join(nested, unknown), 'unknown format');
    await writeFixture(join(nested, firstShard), 'GGUF fixture first shard');
    await writeFixture(join(nested, secondShard), 'GGUF fixture second shard');
    await mkdir(standardLocation, { recursive: true });
    await writeFixture(join(standardLocation, builtIn), 'manually copied to the suggestion path');
    const liteRow = modelRow(page, lite);
    await expect(liteRow).toBeVisible({ timeout: 12_000 });
    await expect(liteRow).toContainText('LiteRT-LM');
    await expect(liteRow).toContainText('Install or select a LiteRT-LM runtime.');
    await expect(button(liteRow, 'Delete')).toHaveCount(0);
    const unsupported = modelRow(page, unknown);
    await expect(unsupported).toContainText('copied-subdirectory');
    await expect(unsupported).toContainText('14 B');
    await expect(unsupported).toContainText('No supported runtime can load this file format.');
    await expect(button(unsupported, 'Delete')).toHaveCount(0);
    const builtInRow = modelRow(page, builtIn);
    await expect(builtInRow).toContainText('On disk');
    await expect(button(builtInRow, 'Delete')).toHaveCount(0);
    await expect(button(builtInRow, 'Download again')).toHaveCount(0);
    await suggestions(page).click();
    await expect(builtInRow).toContainText('Downloaded');
    await expect(button(builtInRow, 'Delete')).toHaveCount(0);
    await expect(button(builtInRow, 'Download again')).toHaveCount(0);
    await tab(page, 'Models').click();
    const packageRow = page.getByRole('row').filter({ hasText: '2 files' });
    await expect(packageRow).toHaveCount(1);
    await packageRow.getByText('2 files', { exact: true }).click();
    await expect(packageRow.getByText(new RegExp(secondShard))).toBeVisible();
    await capture(page, 'model-inventory.png');

    const response = await page.request.get(native(core.origin, '/models'));
    const first = await response.json() as { inventory: Array<{ id: string; filename: string }> };
    const modelID = first.inventory.find(({ filename }) => filename === lite)?.id;
    expect(modelID).toBeTruthy();

    await page.goto(`${core.origin}/runners/new`);
    const runnerPage = page.getByRole('region', { name: 'New runner', exact: true });
    const radio = runnerPage.getByRole('radio', { name: lite, exact: true });
    await expect(radio).toBeVisible();
    await radio.click();
    await expect(radio).toBeChecked();
    await expect(runnerPage.getByRole('radio', { name: unknown, exact: true })).toHaveCount(0);
    await core.restart();
    await seedBrowserSession(page, core.origin, core.credentials);
    await page.goto(`${core.origin}/library/models`);
    await expect(liteRow).toBeVisible();

    const fresh = await page.request.get(native(core.origin, '/models'));
    const second = await fresh.json() as typeof first;
    expect(second.inventory.find(({ filename }) => filename === lite)?.id).toBe(modelID);
    await unlink(join(folder, lite));
    await button(page, 'Rescan').click();
    await expect(liteRow).toHaveCount(0);
    await expect(unsupported).toBeVisible();
  } finally {
    await Promise.all(fixtureFiles.map((path) => rm(path, { force: true })));
  }
});

test('lists Hugging Face repository files, preselects a linked file, and cancels selected-file downloads', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const repo = 'fixture/model';
  const revision = 'a'.repeat(40);
  const shard = 'main-00001-of-00002.gguf';
  const token = 'tokenizer.json';
  const fileLink = `https://huggingface.co/${repo}/blob/main/${shard}`;
  const repoLink = `https://huggingface.co/${repo}`;
  const taskId = 'custom-hf-download';
  const files = [{ path: shard, sizeBytes: 1024 ** 3 }, { path: token, sizeBytes: 512 }];
  const requested: unknown[] = [];
  await page.route(native(core.origin, '/models/huggingface/resolve'), (route) => {
    const { url } = route.request().postDataJSON() as { url: string };
    expect([fileLink, repoLink]).toContain(url);
    return route.fulfill({ json: { repo, revision, files, ...(url === fileLink && { selectedPath: shard }) } });
  });
  await page.route(native(core.origin, '/models/huggingface/download'), async (route) => {
    requested.push(route.request().postDataJSON());
    const receipt = await task(page, core.origin, taskId, 'modelDownload', 'models.hf-disposable.download', 'Downloading fixture files');
    await route.fulfill({ status: 202, json: { ...receipt, taskId } });
  });

  await page.goto(`${core.origin}/library/models`);
  await button(page, 'Download from Hugging Face').click();
  const dialog = page.getByRole('dialog', { name: 'Download from Hugging Face', exact: true });
  const link = dialog.getByLabel('Hugging Face link', { exact: true });
  await link.fill(fileLink);
  await button(dialog, 'Find files').click();
  await expect(dialog.getByRole('checkbox', { name: shard })).toBeChecked();
  await expect(dialog.getByRole('checkbox', { name: token })).not.toBeChecked();
  await link.fill(repoLink);
  await button(dialog, 'Find files').click();
  await expect(dialog.getByRole('checkbox', { name: shard })).not.toBeChecked();
  await expect(dialog.getByText('1.0 GiB', { exact: true })).toBeVisible();
  await dialog.getByRole('checkbox', { name: shard }).click();
  await dialog.getByLabel('Filter repository files', { exact: true }).fill('tokenizer');
  await expect(dialog.getByRole('checkbox', { name: shard })).toHaveCount(0);
  await dialog.getByText(token, { exact: true }).click();
  await expect(dialog.getByRole('checkbox', { name: token })).toBeChecked();
  await dialog.getByLabel('Filter repository files', { exact: true }).fill('');
  await expect(dialog.getByRole('checkbox', { name: shard })).toBeChecked();
  await dialog.getByLabel('Runner role', { exact: true }).selectOption('embedding');
  await capture(page, 'huggingface-file-picker.png');
  await button(dialog, 'Download 2 files').click();
  await expect(dialog).toBeHidden();
  expect(requested).toEqual([{ repo, revision, paths: [shard, token], role: 'embedding' }]);

  const transfer = page.getByRole('region', { name: 'Hugging Face downloads', exact: true });
  await expect(transfer.getByRole('progressbar')).toHaveAttribute('value', '42');
  await page.reload();
  await expect(transfer).toContainText('Downloading fixture files');
  await button(transfer, 'Cancel').click();
  await expect(transfer).toHaveCount(0);
});
