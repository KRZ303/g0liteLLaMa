import { expect, test, type Page, type Route } from '@playwright/test';

const prefix = '/g0litellama/v1';
const headers = {
  'access-control-allow-origin': 'http://127.0.0.1:4173',
  'access-control-allow-credentials': 'true',
};
const png = { name: 'pixel.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a9l8AAAAASUVORK5CYII=', 'base64') };

async function openEmbeddings(page: Page, embedding: (route: Route) => Promise<void>, ready = true) {
  await page.routeWebSocket('ws://127.0.0.1:4174/g0litellama/v1/ws', (socket) => socket.close());
  const runners = [
    { id: 'embed-llama', modelId: 'embeddinggemma2-gguf', runtime: 'llamacpp', health: 'healthy' },
    { id: 'embed-litert', modelId: 'embeddinggemma2-litert', runtime: 'litert', health: 'degraded' },
    { id: 'embed-litert-270m', modelId: 'embeddinggemma2-270m-litert', runtime: 'litert', health: 'healthy' },
    { id: 'embed-litert-440m', modelId: 'embeddinggemma2-440m-litert', runtime: 'litert', health: 'healthy' },
    { id: 'embed-text', modelId: 'qwen3-embedding-iq4-mungert', runtime: 'llamacpp', health: 'healthy' },
  ].map((runner) => ({ ...runner, launch: true, role: 'embedding', backend: 'cpu', state: ready ? 'running' : 'stopped' }));
  await page.route(`http://127.0.0.1:4174${prefix}/**`, async (route) => {
    const path = new URL(route.request().url()).pathname.slice(prefix.length);
    if (path.endsWith('/embeddings')) { await embedding(route); return; }
    const replies: Record<string, unknown> = {
      '/account': { configured: true, username: 'operator' },
      '/health': { ok: true }, '/state': { revision: 0 }, '/status': { state: 'available' },
      '/state/runners': { runners, routes: { embedding: 'embed-llama' } },
      '/state/models': { models: runners.map((runner) => ({
        id: runner.modelId, runtime: runner.runtime, role: 'embedding', state: 'present', required: false,
        inputModalities: runner.id === 'embed-llama' ? ['text', 'image', 'audio', 'video']
          : runner.id === 'embed-litert' ? ['text', 'image', 'audio']
            : runner.id === 'embed-litert-440m' ? ['text', 'image'] : ['text'],
      })) },
      '/backend-readiness': { backends: [], revision: 0 },
      '/runtime-installs': { candidates: [{ key: 'macos-arm64', installed: true }] },
      '/launch/discovery': { runtimes: [], variants: [], models: [], options: [], profiles: [] },
    };
    await route.fulfill({ headers, contentType: path.endsWith('/events/stream') ? 'text/event-stream' : 'application/json',
      body: path.endsWith('/events/stream') ? ': idle\n\n' : JSON.stringify(replies[path] ?? {}) });
  });
  await page.goto('/');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Benchmarks', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Retrieval benchmark', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Embeddings', exact: true }).press('Enter');
  return page.getByRole('region', { name: 'Embeddings', exact: true });
}

test('Embeddings groups ordered local media and text into one vector with copy', async ({ page, context }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('console', (message) => { if (message.type() === 'error') errors.push(message.text()); });
  let request: { model: string; input: Array<{ content: Array<Record<string, unknown>> }> } | undefined;
  let path = '';
  const panel = await openEmbeddings(page, async (route) => {
    path = new URL(route.request().url()).pathname;
    request = route.request().postDataJSON();
    await route.fulfill({ headers, contentType: 'application/json', body: JSON.stringify({ model: 'embeddinggemma2-gguf', data: [{ embedding: Array(768).fill(0.125) }] }) });
  });
  await panel.getByLabel('Embedding text', { exact: true }).fill('A quiet beach');
  const input = panel.getByLabel('Embedding files', { exact: true });
  await input.setInputFiles([png,
    { name: 'sound.wav', mimeType: 'audio/wav', buffer: Buffer.from('RIFF fixture WAV') },
    { name: 'scene.mp4', mimeType: 'video/mp4', buffer: Buffer.from('MP4 fixture') },
  ]);
  await expect(input).toHaveValue('');
  await panel.getByRole('button', { name: 'Create embedding', exact: true }).click();
  await expect(panel.getByText('Created one embedding with 768 dimensions.', { exact: true })).toBeVisible();
  expect(path).toBe(`${prefix}/runners/embed-llama/embeddings`);
  expect(request!.model).toBe('embeddinggemma2-gguf');
  expect(request!.input).toHaveLength(1);
  expect(request!.input[0].content.map((part) => part.type)).toEqual(['text', 'image_url', 'input_audio', 'input_video']);
  expect(request!.input[0].content[1]).toMatchObject({ image_url: { url: `data:image/png;base64,${png.buffer.toString('base64')}` } });
  expect(request!.input[0].content[2]).toMatchObject({ input_audio: { format: 'wav', data: Buffer.from('RIFF fixture WAV').toString('base64') } });
  expect(request!.input[0].content[3]).toMatchObject({ input_video: { url: `data:video/mp4;base64,${Buffer.from('MP4 fixture').toString('base64')}` } });
  const result = JSON.parse(await panel.getByLabel('Embedding JSON', { exact: true }).inputValue());
  expect(result).toMatchObject({ dimensions: 768, model: 'embeddinggemma2-gguf' });
  expect(result.embedding).toHaveLength(768);
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await panel.getByRole('button', { name: 'Copy JSON' }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain('"dimensions": 768');
  await page.screenshot({ path: '/tmp/g0litellama-embeddings-browser-result.png' });
  await page.setViewportSize({ width: 1512, height: 900 });
  await expect(panel.getByRole('button', { name: 'Create embedding', exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: '/tmp/g0litellama-embeddings-browser-result-1512x900.png' });
  expect(errors).toEqual([]);
  await expect(page.locator('vite-error-overlay')).toHaveCount(0);
});

test('Embeddings gates files by model, rejects invalid files, and permits selecting the same file again', async ({ page }) => {
  let calls = 0;
  const panel = await openEmbeddings(page, async (route) => { calls += 1; await route.abort(); });
  const input = panel.getByLabel('Embedding files', { exact: true });
  await input.setInputFiles({ name: 'wrong.webp', mimeType: 'image/webp', buffer: Buffer.from('webp') });
  await expect(panel.getByRole('alert')).toContainText('use PNG, JPEG, WAV, or MP4');
  await expect(input).toHaveValue('');
  await input.setInputFiles(png);
  await panel.getByRole('button', { name: 'Remove pixel.png' }).click();
  await input.setInputFiles(png);
  await expect(panel.getByRole('list', { name: 'Selected embedding files' }).getByRole('listitem')).toHaveCount(1);
  await panel.getByRole('button', { name: 'Clear files' }).click();
  await panel.getByLabel('Embedding runner', { exact: true }).selectOption('embed-litert');
  await expect(input).not.toHaveAttribute('accept', /video/);
  await expect(panel.getByText(/Supported inputs:/)).not.toContainText('Video:');
  await input.setInputFiles({ name: 'scene.mp4', mimeType: 'video/mp4', buffer: Buffer.from('MP4') });
  await expect(panel.getByRole('alert')).toContainText('does not support video');
  await panel.getByLabel('Embedding runner', { exact: true }).selectOption('embed-litert-440m');
  await expect(input).toHaveAttribute('accept', 'image/png,image/jpeg');
  await input.setInputFiles(png);
  await expect(panel.getByRole('list', { name: 'Selected embedding files' }).getByRole('listitem')).toHaveCount(1);
  await panel.getByRole('button', { name: 'Clear files' }).click();
  await input.setInputFiles({ name: 'sound.wav', mimeType: 'audio/wav', buffer: Buffer.from('RIFF fixture WAV') });
  await expect(panel.getByRole('alert')).toContainText('does not support audio');
  await input.setInputFiles({ name: 'scene.mp4', mimeType: 'video/mp4', buffer: Buffer.from('MP4') });
  await expect(panel.getByRole('alert')).toContainText('does not support video');
  await panel.getByLabel('Embedding runner', { exact: true }).selectOption('embed-litert-270m');
  await expect(input).toBeDisabled();
  await expect(panel.getByText(/Supported inputs:/)).toHaveText('Supported inputs: text.');
  await panel.getByLabel('Embedding runner', { exact: true }).selectOption('embed-text');
  await expect(input).toBeDisabled();
  await expect(panel.getByText(/Supported inputs:/)).toHaveText('Supported inputs: text.');
  expect(calls).toBe(0);
});

test('Embeddings reports upstream errors, cancels requests, and aborts when switching tools', async ({ page }) => {
  let calls = 0;
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => { release = resolve; });
  const panel = await openEmbeddings(page, async (route) => {
    calls += 1;
    if (calls === 1) {
      await route.fulfill({ status: 502, headers, contentType: 'application/json', body: JSON.stringify({ error: { message: 'Encoder unavailable' } }) });
    } else {
      await waiting;
      await route.fulfill({ headers, contentType: 'application/json', body: JSON.stringify({ data: [{ embedding: [0.5] }] }) }).catch(() => {});
    }
  });
  await panel.getByLabel('Embedding text', { exact: true }).fill('Keep this draft');
  await panel.getByLabel('Embedding files', { exact: true }).setInputFiles(png);
  await panel.getByRole('button', { name: 'Create embedding', exact: true }).click();
  await expect(panel.getByRole('alert')).toContainText('Encoder unavailable');
  await panel.getByRole('button', { name: 'Create embedding', exact: true }).click();
  await expect.poll(() => calls).toBe(2);
  const cancelled = page.waitForEvent('requestfailed', (request) => request.url().endsWith('/embeddings'));
  await panel.getByRole('button', { name: 'Cancel embedding' }).click();
  await cancelled;
  await expect(panel.getByText('Embedding request cancelled.', { exact: true })).toBeVisible();
  await expect(panel.getByRole('button', { name: 'Create embedding', exact: true })).toBeEnabled();
  await expect(panel.getByLabel('Embedding text', { exact: true })).toHaveValue('Keep this draft');
  await panel.getByRole('button', { name: 'Create embedding', exact: true }).click();
  await expect.poll(() => calls).toBe(3);
  const unmounted = page.waitForEvent('requestfailed', (request) => request.url().endsWith('/embeddings'));
  await page.getByRole('button', { name: 'Retrieval benchmark', exact: true }).click();
  await unmounted;
  release();
  await page.getByRole('button', { name: 'Embeddings', exact: true }).click();
  await expect(panel.getByLabel('Embedding text', { exact: true })).toHaveValue('');
  await expect(panel.getByRole('list', { name: 'Selected embedding files' })).toHaveCount(0);
});

test('Embeddings cannot submit when no managed embedding runner is ready', async ({ page }) => {
  const panel = await openEmbeddings(page, async () => { throw new Error('No request is allowed'); }, false);
  await expect(panel.getByRole('button', { name: 'Create embedding', exact: true })).toBeDisabled();
  await expect(panel.getByText(/No managed, running embedding runner/)).toBeVisible();
});
