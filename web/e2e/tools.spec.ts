import { expect, type Page } from '@playwright/test';
import type { Runner } from '../src/lib/workspace';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

const native = (origin: string, path: string) => `${origin}${prefix}${path}`;
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const runnerPicker = (page: Page) => page.getByRole('combobox', { name: 'Runner', exact: true });
const tab = (page: Page, name: string) => page.getByRole('tab', { name, exact: true });
const png = { name: 'pixel.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a9l8AAAAASUVORK5CYII=', 'base64') };

const main: Runner = { id: 'fixture-main', runtime: 'litert', role: 'main', backend: 'cpu', modelId: 'fixture-main-model',
  state: 'running', health: 'degraded', launch: true };
const ranker: Runner = { ...main, id: 'fixture-ranker', role: 'reranking', runtime: 'llamacpp', modelId: 'fixture-rank-model' };
const decider: Runner = { ...ranker, id: 'LM-D-1', role: 'decision', modelId: 'julia-1-gguf', capabilities: { decisions: 'true' } };
const image: Runner = { ...ranker, id: 'fixture-embed-image', role: 'embedding', modelId: 'embeddinggemma2-gguf' };
const text: Runner = { ...image, id: 'fixture-embed-text', modelId: 'qwen3-embedding-iq4-mungert', health: 'healthy' };
const runnerLabel = ({ id, modelId }: Runner) => `${id} · ${modelId}`;

async function routeRunners(page: Page, origin: string, runners: () => readonly Runner[]) {
  await page.route(native(origin, '/state/runners'), (route) => route.fulfill({ json: { runners: runners() } }));
}

async function selectRunner(page: Page, runner: Runner) {
  await runnerPicker(page).click();
  await page.getByRole('option', { name: runnerLabel(runner), exact: true }).click();
  await expect(runnerPicker(page)).toHaveText(runnerLabel(runner));
}

async function action(page: Page, origin: string, type: string, payload: Record<string, unknown>) {
  const response = await page.request.post(native(origin, '/actions'), { data: { type, source: 'api', payload } });
  expect(response.ok(), `fixture action ${type}`).toBe(true);
  return await response.json() as { actionId: string; revision: number };
}

async function capture(page: Page, name: string) {
  if (process.env.G0LITELLAMA_E2E_CAPTURE_TOOLS === '1') {
    await page.screenshot({ path: test.info().outputPath(name), animations: 'disabled' });
  }
}

test('links the four tools and presets New runner with a return to the originating tool', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await routeRunners(page, core.origin, () => []);
  await page.goto(`${core.origin}/tools`);
  await expect(page).toHaveURL(`${core.origin}/tools/embeddings`);
  await expect(tab(page, 'Embeddings')).toHaveAttribute('aria-selected', 'true');
  for (const [name, role] of [['Embeddings', 'Embedding'], ['Rerank', 'Reranking'], ['Decisions', 'Decision'], ['Benchmark', 'Main']]) {
    await button(page, 'Search and run').click();
    const palette = page.getByRole('dialog', { name: 'Command palette', exact: true });
    await palette.getByRole('combobox', { name: 'Search commands', exact: true }).fill(name);
    await palette.getByRole('option', { name: new RegExp(`^Tools, ${name}`) }).click();
    const address = `${core.origin}/tools/${name.toLowerCase()}`;
    await expect(page).toHaveURL(address);
    await page.reload();
    await expect(tab(page, name)).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByText('No usable runner for this tool.', { exact: true })).toBeVisible();
    if (name === 'Embeddings') {
      await page.getByRole('textbox', { name: 'Embedding text' }).fill('Text without a runner');
      await expect(button(page, 'Create embedding')).toBeDisabled();
      await expect(button(page, 'Add files')).toBeDisabled();
    }
    await button(page, 'Launch one').click();
    const newRunner = page.getByRole('region', { name: 'New runner', exact: true });
    await expect(newRunner.getByRole('combobox', { name: 'Role', exact: true })).toHaveText(role);
    await expect(page).toHaveURL(`${core.origin}/runners/new`);
    if (name === 'Embeddings') await capture(page, 'tools-launch-embedding.png');
    await newRunner.getByRole('button', { name: 'Back', exact: true }).click();
    await expect(page).toHaveURL(address);
  }
});

test('sends mixed questions to the selected Decision runner and keeps results through editing and cancellation', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const alternate = { ...decider, id: 'LM-D-2' };
  let runners = [main, decider, alternate];
  await routeRunners(page, core.origin, () => runners);
  const path = native(core.origin, `/runners/${alternate.id}/systemone`);
  await page.route(path, (route) => {
    expect(route.request().postDataJSON()).toEqual({ model: alternate.modelId, state: { ticket: 'Overcharged' }, questions: {
      q1: { type: 'choice', instructions: 'Which team?', criteria: { billing: 'Money issues', shipping: null } },
      q2: { type: 'noul', instructions: 'Is it resolved?' },
      q3: { type: 'score', instructions: 'How urgent?', criteria: ['Can wait', 'Urgent'] },
    } });
    return route.fulfill({ json: { model: alternate.modelId, answers: {
      q1: { type: 'choice', choice: 'billing', probabilities: { billing: 0.85, shipping: 0.15 }, confidence: 0.72 },
      q2: { type: 'noul', noul: 0.26 },
      q3: { type: 'score', score: 0.65, probabilities: { 0: 0.35, 1: 0.65 }, confidence: 0.5 },
    }, usage: { output_tokens: 0 } } });
  });
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.goto(`${core.origin}/tools/decisions`);
  await runnerPicker(page).click();
  const choices = page.getByRole('listbox');
  await expect(choices.getByRole('option')).toHaveText([runnerLabel(decider), runnerLabel(alternate)]);
  await choices.getByRole('option', { name: runnerLabel(alternate), exact: true }).click();
  await expect(runnerPicker(page)).toHaveText(runnerLabel(alternate));
  await expect(choices).toBeHidden();
  const input = page.getByLabel('State', { exact: true });
  await page.getByLabel('State format', { exact: true }).selectOption('json');
  await input.fill('{');
  await expect(page.getByRole('alert')).toContainText('State must be a valid JSON object or array.');
  await expect(button(page, 'Run decisions')).toBeDisabled();
  await input.fill('{"ticket":"Overcharged"}');
  const question = (index: number) => page.getByRole('group', { name: `Question ${index}`, exact: true });
  await question(1).getByLabel('Instructions', { exact: true }).fill('Which team?');
  await question(1).getByLabel('Option 1', { exact: true }).fill('billing');
  await question(1).getByLabel('Option 1 description', { exact: true }).fill('Money issues');
  await question(1).getByLabel('Option 2', { exact: true }).fill('shipping');
  await button(page, 'Add question').click();
  await question(2).getByLabel('Type', { exact: true }).selectOption('noul');
  await question(2).getByLabel('Instructions', { exact: true }).fill('Is it resolved?');
  await button(page, 'Add question').click();
  await question(3).getByLabel('Type', { exact: true }).selectOption('score');
  await question(3).getByLabel('Instructions', { exact: true }).fill('How urgent?');
  await question(3).getByLabel('Level 0', { exact: true }).fill('Can wait');
  await question(3).getByLabel('Level 1', { exact: true }).fill('Urgent');
  await button(page, 'Run decisions').click();
  const results = page.getByRole('region', { name: 'Decision results', exact: true });
  await expect(results.getByRole('heading', { level: 3 })).toHaveText(['Which team?', 'Is it resolved?', 'How urgent?']);
  for (const text of [`Runner: ${alternate.id}`, 'Choice billing', 'Score 0.65', '85%', '26%', '74%', '0 · Can wait', 'Confidence 72%']) {
    await expect(results.getByText(text, { exact: true })).toBeVisible();
  }
  await page.locator('#main-content').evaluate((element) => { element.scrollTop = 0; });
  await capture(page, 'tools-decisions-result.png');

  await question(1).getByLabel('Instructions', { exact: true }).fill('Edited instructions');
  await tab(page, 'Benchmark').click();
  await expect(page.getByLabel('Role', { exact: true }).getByRole('option', { name: 'Decision', exact: true })).toHaveCount(0);
  await tab(page, 'Decisions').click();
  await expect(input).toHaveValue('{"ticket":"Overcharged"}');
  await expect(question(1).getByLabel('Instructions', { exact: true })).toHaveValue('Edited instructions');
  await expect(results.getByRole('heading', { name: 'Which team?', exact: true })).toBeVisible();

  await page.route(path, (route) => route.fulfill({ status: 502, json: { error: { message: 'The fixture could not decide.' } } }));
  await button(page, 'Run decisions').click();
  await expect(page.getByRole('alert').filter({ hasText: 'The fixture could not decide.' })).toBeVisible();
  await expect(results.getByRole('heading', { name: 'Which team?', exact: true })).toBeVisible();

  let releaseRequest!: () => void;
  const waiting = new Promise<void>((resolve) => { releaseRequest = resolve; });
  await page.route(path, async (route) => { await waiting; await route.abort().catch(() => {}); });
  try {
    const started = page.waitForRequest(path, { timeout: 5_000 });
    await button(page, 'Run decisions').click();
    await started;
    await button(page, 'Cancel').click();
    await expect(page.getByText('Decisions request cancelled.', { exact: true })).toBeVisible();
  } finally {
    releaseRequest();
  }
  await expect(button(page, 'Run decisions')).toBeEnabled();
  await expect(results.getByRole('heading', { name: 'Which team?', exact: true })).toBeVisible();
  runners = [main, decider, { ...alternate, capabilities: {} }];
  await action(page, core.origin, 'runners:registry-set', { registry: { version: 1, runners: [], routes: {} } });
  await expect(runnerPicker(page)).toHaveText(runnerLabel(alternate));
  await expect(page.getByText(`${alternate.id} is not ready.`, { exact: true })).toBeVisible();
  await expect(button(page, 'Run decisions')).toBeDisabled();
  expect(pageErrors).toEqual([]);
});

test('embeds text and an image on a degraded runner, copies JSON, and keeps both draft and result through Chat', async ({ page, context, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: core.origin });
  await routeRunners(page, core.origin, () => [image, text]);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [
    { id: image.modelId, runtime: image.runtime, role: image.role, state: 'present', inputModalities: ['text', 'image', 'audio', 'video'] },
    { id: text.modelId, runtime: text.runtime, role: text.role, state: 'present', inputModalities: ['text'] },
  ] } }));
  let calls = 0;
  await page.route(native(core.origin, `/runners/${image.id}/embeddings`), async (route) => {
    expect(route.request().postDataJSON()).toEqual({ model: image.modelId, encoding_format: 'float', input: [{ content: [
      { type: 'text', text: 'A fixture image' }, { type: 'image_url', image_url: { url: `data:image/png;base64,${png.buffer.toString('base64')}` } },
    ] }] });
    if (++calls === 1) await route.fulfill({ json: { model: image.modelId, data: [{ embedding: [0.25, -0.5, 0.125] }] } });
  });

  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.goto(`${core.origin}/tools`);
  await selectRunner(page, image);
  await expect(button(page, 'Create embedding')).toBeDisabled();
  await page.getByRole('textbox', { name: 'Embedding text' }).fill('A fixture image');
  const chooser = page.waitForEvent('filechooser');
  await button(page, 'Add files').click();
  await (await chooser).setFiles(png);
  await button(page, 'Create embedding').click();
  await expect(page.getByText('Created one embedding with 3 dimensions.', { exact: true })).toBeVisible();
  await expect(page.getByText('Embedding completed.', { exact: true })).toBeVisible();
  await button(page, 'Copy JSON').click();
  await expect(page.getByText('Embedding JSON copied.', { exact: true })).toBeVisible();
  expect(JSON.parse(await page.evaluate(() => navigator.clipboard.readText()))).toEqual({ model: image.modelId, dimensions: 3, embedding: [0.25, -0.5, 0.125] });
  await capture(page, 'tools-embedding-result.png');

  await page.getByRole('link', { name: 'Chat', exact: true }).click();
  await page.getByRole('link', { name: 'Tools', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Embedding text' })).toHaveValue('A fixture image');
  await expect(page.getByRole('textbox', { name: 'Embedding JSON' })).toHaveValue(/"dimensions": 3/);
  await expect(page.getByRole('list', { name: 'Selected embedding files' })).toContainText(png.name);
  await button(page, 'Create embedding').click();
  await button(page, 'Cancel').click();
  await expect(page.getByText('Embedding request cancelled.', { exact: true })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Embedding JSON' })).toHaveValue(/"dimensions": 3/);

  await selectRunner(page, text);
  await expect(page.getByRole('alert').filter({ hasText: 'pixel.png: the selected model does not support image input.' })).toBeVisible();
  await expect(button(page, 'Create embedding')).toBeDisabled();
  await expect(button(page, 'Add files')).toBeDisabled();
  await capture(page, 'tools-embedding-file-check.png');
  await button(page, 'Clear files').click();
  await expect(button(page, 'Create embedding')).toBeEnabled();
  expect(pageErrors).toEqual([]);
});

test('Qwen VL Embeddings rejects audio, accepts the same image again, and reports a 502 response', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const qwen = { ...image, modelId: 'qwen3-vl-embedding-2b-gguf' };
  await routeRunners(page, core.origin, () => [qwen]);
  await page.route(native(core.origin, '/models'), (route) => route.fulfill({ json: { models: [
    { id: qwen.modelId, runtime: qwen.runtime, role: qwen.role, state: 'present', inputModalities: ['text', 'image', 'video'] },
  ] } }));
  const error = 'Fixture encoder is unavailable.';
  const embeddingsPath = native(core.origin, `/runners/${qwen.id}/embeddings`);
  await page.route(embeddingsPath, (route) => route.fulfill({ status: 502, json: { error: { message: error } } }));
  await page.goto(`${core.origin}/tools/embeddings`);
  await expect(button(page, 'Add files')).toBeEnabled();
  const input = page.getByLabel('Embedding files', { exact: true });
  await expect(input).toHaveAttribute('accept', 'image/png,image/jpeg,video/mp4');
  await input.setInputFiles({ name: 'unsupported.wav', mimeType: 'audio/wav', buffer: Buffer.from('wav') });
  await expect(page.getByRole('alert')).toContainText('unsupported.wav: the selected model does not support audio input.');
  await input.setInputFiles({ name: 'unsupported.webp', mimeType: 'image/webp', buffer: Buffer.from('webp') });
  await expect(page.getByRole('alert')).toContainText('unsupported.webp: use PNG, JPEG, WAV, or MP4 files.');
  await expect(input).toHaveValue('');
  await expect(button(page, 'Create embedding')).toBeDisabled();
  await input.setInputFiles(png);
  await button(page, `Remove ${png.name}`).click();
  await input.setInputFiles(png);
  const selected = page.getByRole('list', { name: 'Selected embedding files' }).getByRole('listitem');
  await expect(selected).toHaveCount(1);
  await expect(selected).toContainText(png.name);
  const response = page.waitForResponse(embeddingsPath);
  await button(page, 'Create embedding').click();
  expect((await response).status()).toBe(502);
  await expect(page.getByRole('alert').filter({ hasText: error })).toBeVisible();
  await expect(page.getByText('Embedding failed.', { exact: true })).toBeVisible();
  await expect(selected).toHaveCount(1);
  await expect(button(page, 'Create embedding')).toBeEnabled();
});

test('shows ranked documents for a dedicated or Main runner and reports a failure in place', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  let runners = [ranker, main];
  await routeRunners(page, core.origin, () => runners);
  const documents = ['First document', 'Second document', 'Third document'];
  for (const runner of [ranker, main]) {
    await page.route(native(core.origin, `/runners/${runner.id}/rerank`), (route) => {
      expect(route.request().postDataJSON()).toEqual({ model: runner.modelId, query: 'Find a relevant document', documents, top_n: 3 });
      return route.fulfill({ json: { results: [{ index: 0, relevance_score: 0.5 }, { index: 2, relevance_score: 0.9 }, { index: 1, relevance_score: 0.2 }] } });
    });
  }
  await page.goto(`${core.origin}/tools/rerank`);
  await expect(button(page, 'Rerank')).toBeDisabled();
  await page.getByRole('textbox', { name: 'Query', exact: true }).fill('Find a relevant document');
  await page.getByRole('textbox', { name: 'Document 1', exact: true }).fill(documents[0]);
  await expect(button(page, 'Rerank')).toBeDisabled();
  await page.getByRole('textbox', { name: 'Document 2', exact: true }).fill(documents[1]);
  await button(page, 'Add document').click();
  await page.getByRole('textbox', { name: 'Document 3', exact: true }).fill(documents[2]);
  await page.getByRole('spinbutton', { name: 'Top N (optional)' }).fill('3');
  await selectRunner(page, ranker);
  await button(page, 'Rerank').click();
  const rows = page.getByRole('table', { name: 'Ranking result' }).locator('tbody tr');
  await expect(rows).toHaveCount(3);
  expect(await rows.locator('td').allTextContents()).toEqual(['1', documents[2], '3', '0.900', '2', documents[0], '1', '0.500', '3', documents[1], '2', '0.200']);
  await expect(page.getByText(`Runner: ${ranker.id}`, { exact: true })).toBeVisible();
  await expect(page.getByText('Rerank completed.', { exact: true })).toBeVisible();
  await capture(page, 'tools-rerank-result.png');
  await selectRunner(page, main);
  const mainResponse = page.waitForResponse(native(core.origin, `/runners/${main.id}/rerank`));
  await button(page, 'Rerank').click();
  expect((await mainResponse).ok()).toBe(true);
  await expect(rows).toHaveCount(3);
  await tab(page, 'Benchmark').click();
  await tab(page, 'Rerank').click();
  await expect(page.getByRole('textbox', { name: 'Document 3', exact: true })).toHaveValue(documents[2]);
  await expect(rows).toHaveCount(3);

  await page.route(native(core.origin, `/runners/${main.id}/rerank`), (route) =>
    route.fulfill({ status: 502, json: { error: { message: 'Fixture runner did not rank the documents.' } } }));
  await button(page, 'Rerank').click();
  await expect(page.getByRole('alert').filter({ hasText: 'Fixture runner did not rank the documents.' })).toBeVisible();
  await expect(rows).toHaveCount(3);

  const path = native(core.origin, `/runners/${main.id}/rerank`);
  let releaseRequest!: () => void;
  const waiting = new Promise<void>((resolve) => { releaseRequest = resolve; });
  await page.route(path, async (route) => {
    await waiting;
    await route.abort().catch(() => {});
  });
  try {
    const started = page.waitForRequest(path);
    await button(page, 'Rerank').click();
    await started;
    const cancelled = page.waitForEvent('requestfailed', (request) => request.url() === path);
    await button(page, 'Cancel').click();
    await cancelled;
    await expect(page.getByText('Rerank cancelled.', { exact: true })).toBeVisible();
  } finally {
    releaseRequest();
  }
  await expect(button(page, 'Rerank')).toBeEnabled();
  runners = [ranker, { ...main, state: 'stopped' }];
  await action(page, core.origin, 'runners:registry-set', { registry: { version: 1, runners: [], routes: {} } });
  await expect(runnerPicker(page)).toHaveText(runnerLabel(main));
  await expect(page.getByText(`${main.id} is stopped.`, { exact: true })).toBeVisible();
  await expect(button(page, 'Rerank')).toBeDisabled();
});

test('keeps the Benchmark runner when the new role still supports it', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const secondMain = { ...main, id: 'fixture-main-second' };
  await routeRunners(page, core.origin, () => [main, secondMain, image]);
  await page.goto(`${core.origin}/tools/benchmark`);
  await expect(runnerPicker(page)).toHaveText(runnerLabel(main));
  await selectRunner(page, secondMain);
  const role = page.getByLabel('Role', { exact: true });
  await role.selectOption('reranking');
  await expect(runnerPicker(page)).toHaveText(runnerLabel(secondMain));
  await role.selectOption('embedding');
  await expect(runnerPicker(page)).toHaveText(runnerLabel(image));
  const format = page.getByLabel('Input format', { exact: true });
  const family = page.getByLabel('Model family', { exact: true });
  await expect(format).toHaveValue('plain');
  await expect(family).toBeHidden();
  await format.selectOption('retrieval');
  await expect(family).toHaveValue('');
  await family.selectOption('gemma');
  await expect(family).toHaveValue('gemma');
  await capture(page, 'tools-benchmark-embedding-format.png');

  const task = { id: 'wu29-role-report', kind: 'benchmark', status: 'completed' };
  const saved = { task, result: { taskId: task.id, report: {
    runnerId: secondMain.id, role: 'main', durationMs: 24, throughput: 50, throughputUnit: 'docs/s',
    p50Ms: 12, p95Ms: 24, hitAt1: 1, recallAt3: 1, mrr: 1, ndcgAt10: 1,
    cases: [{ query: 'Fixture query', relevantDocument: 0, rank: 1 }],
  } } };
  await page.route(native(core.origin, '/benchmarks'), (route) => route.fulfill({ json: saved }));
  await page.route(native(core.origin, `/benchmarks/${task.id}`), (route) => route.fulfill({ json: saved }));
  await page.route(native(core.origin, `/tasks/${task.id}`), (route) => route.fulfill({ json: task }));
  await page.reload();
  await expect(runnerPicker(page)).toHaveText(runnerLabel(secondMain));
  await role.selectOption('reranking');
  await expect(runnerPicker(page)).toHaveText(runnerLabel(secondMain));
  await expect(format).toBeHidden();
});

test('sends and displays the selected retrieval family for a local embedding model', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const local = { ...image, id: 'fixture-local-embedding', modelId: 'local-model' };
  await routeRunners(page, core.origin, () => [local]);
  const task = { id: 'wu36-embedding-benchmark', kind: 'benchmark', status: 'completed' };
  const saved = { task, result: { taskId: task.id, report: {
    runnerId: local.id, role: 'embedding', format: 'retrieval', modelFamily: 'qwen',
    durationMs: 100, throughput: 360, throughputUnit: 'texts/s',
    p50Ms: 1, p95Ms: 2, hitAt1: 1, recallAt3: 1, mrr: 1, ndcgAt10: 1,
    cases: [{ query: 'Fixture query', relevantDocument: 0, rank: 1 }],
  } } };
  await page.route(native(core.origin, '/benchmarks'), async (route) => {
    if (route.request().method() === 'GET') return route.continue();
    expect(route.request().postDataJSON()).toEqual({
      runnerId: local.id, role: 'embedding', format: 'retrieval', modelFamily: 'qwen',
    });
    return route.fulfill({ status: 202, json: { taskId: task.id, actionId: task.id, revision: 1 } });
  });
  await page.route(native(core.origin, `/tasks/${task.id}`), (route) => route.fulfill({ json: task }));
  await page.route(native(core.origin, `/benchmarks/${task.id}`), (route) => route.fulfill({ json: saved }));

  await page.goto(`${core.origin}/tools/benchmark`);
  await page.getByLabel('Role', { exact: true }).selectOption('embedding');
  await page.getByLabel('Input format', { exact: true }).selectOption('retrieval');
  await page.getByLabel('Model family', { exact: true }).selectOption('qwen');
  await button(page, 'Run benchmark').click();
  const metrics = page.getByRole('region', { name: 'Benchmark metrics' });
  await expect(metrics.getByText('Retrieval', { exact: true })).toBeVisible();
  await expect(metrics.getByText('Qwen', { exact: true })).toBeVisible();
  await capture(page, 'tools-benchmark-embedding-result.png');
});

test('tracks Benchmark progress, all ranks, a stopped runner, server errors, and cancellation', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  let runners = [main, ranker];
  await routeRunners(page, core.origin, () => runners);
  let run = 0;
  const taskId = () => `wu29-benchmark-${run}`;
  const reason = 'Fixture could not compare document six.';
  const cases = Array.from({ length: 13 }, (_, index) => ({ query: `Fixture query ${index + 1}`, relevantDocument: index, rank: index + 1 }));
  await page.route(native(core.origin, '/benchmarks'), async (route) => {
    if (route.request().method() === 'GET') return route.continue();
    ++run;
    const id = taskId();
    expect(route.request().postDataJSON()).toEqual({ runnerId: main.id, role: 'main' });
    const accepted = await action(page, core.origin, 'task:create', { taskId: id, kind: 'runnerStart', statePath: 'benchmarks.current', status: 'running' });
    await action(page, core.origin, 'task:progress', { taskId: id, progress: { percent: 42, message: 'Ranking fixture queries' } });
    return route.fulfill({ status: 202, json: { ...accepted, taskId: id } });
  });
  // The public action route reserves the benchmark kind for the real benchmark operation.
  await page.route(native(core.origin, '/tasks/wu29-benchmark-*'), async (route) => {
    const response = await route.fetch();
    if (!response.ok()) return route.fulfill({ response });
    return route.fulfill({ response, json: { ...await response.json(), kind: 'benchmark' } });
  });
  await page.route(native(core.origin, '/benchmarks/wu29-benchmark-1'), (route) => route.fulfill({ json: { result: {
    taskId: 'wu29-benchmark-1', report: { runnerId: main.id, role: 'main', durationMs: 1250, throughput: 13, throughputUnit: 'documents/s',
      p50Ms: 12, p95Ms: 36, hitAt1: 0.957, recallAt3: 1, mrr: 0.88, ndcgAt10: 0.93, cases },
  } } }));

  await page.goto(`${core.origin}/tools/benchmark`);
  await expect(page.getByRole('heading', { name: 'Benchmark guide', exact: true })).toBeVisible();
  await selectRunner(page, main);
  await button(page, 'Run benchmark').click();
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '42');
  await expect(button(page, 'Cancel')).toBeEnabled();
  await capture(page, 'tools-benchmark-progress.png');
  await tab(page, 'Embeddings').click();
  await action(page, core.origin, 'task:complete', { taskId: taskId(), summary: 'Fixture complete' });
  await tab(page, 'Benchmark').click();
  await expect(page.getByRole('heading', { name: 'Benchmark metrics' })).toBeVisible();
  await expect(page.getByText('0.957', { exact: true })).toBeVisible();
  const guide = button(page, 'Metric guide');
  const metricHelp = page.getByText('Finds the relevant document first.', { exact: true });
  await expect(guide).toHaveAttribute('aria-expanded', 'false');
  await expect(metricHelp).toBeHidden();
  await guide.click();
  await expect(metricHelp).toBeVisible();
  await guide.click();
  await expect(metricHelp).toBeHidden();
  const ranks = page.getByRole('table', { name: 'Per-query relevant ranks' });
  await expect(ranks.locator('tbody tr')).toHaveCount(13);
  await capture(page, 'tools-benchmark-result.png');
  await button(page, 'Rank').click();
  await expect(ranks.locator('tbody tr').first()).toContainText('Fixture query 13');
  await page.getByRole('textbox', { name: 'Filter', exact: true }).fill('query 13');
  await expect(ranks.locator('tbody tr')).toHaveCount(1);
  await tab(page, 'Rerank').click();
  await tab(page, 'Benchmark').click();
  await expect(page.getByRole('textbox', { name: 'Filter', exact: true })).toHaveValue('query 13');

  await button(page, 'Run benchmark').click();
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '42');
  await action(page, core.origin, 'task:fail', { taskId: taskId(), error: reason });
  await expect(page.getByRole('alert').filter({ hasText: reason })).toBeVisible();
  await expect(ranks.getByText('Fixture query 13', { exact: true })).toBeVisible();

  await button(page, 'Run benchmark').click();
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '42');
  const cancelled = page.waitForResponse(native(core.origin, `/tasks/${taskId()}/cancel`));
  await button(page, 'Cancel').click();
  expect((await cancelled).ok()).toBe(true);
  await expect(page.getByText('Benchmark cancelled.', { exact: true })).toBeVisible();

  runners = [{ ...main, state: 'stopped' }, ranker];
  const registryEvent = await page.request.post(native(core.origin, '/runners'), { data: {
    id: 'wu29-registry-fixture', runtime: 'llamacpp', role: 'main', backend: 'cpu', launch: false, upstream: core.origin,
  } });
  expect(registryEvent.status()).toBe(201);
  await expect(page.getByText(`${main.id} is not running.`, { exact: true })).toBeVisible();
  await expect(ranks.getByText('Fixture query 13', { exact: true })).toBeVisible();
});
