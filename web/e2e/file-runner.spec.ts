import { expect } from '@playwright/test';
import type { Runner } from '../src/lib/workspace';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

test('locks a file-sourced runner and saves only confirmed edits against the current file', async ({ page, core }) => {
  const id = 'fixture-qwen';
  const path = '/etc/g0litellama/config.json';
  const base = `${core.origin}${prefix}`;
  const command = ['--pooling', 'last', '--label', ' two words ', ''];
  const runner: Runner = {
    id, role: 'embedding', runtime: 'llamacpp', backend: 'vulkan', launch: true,
    state: 'stopped', sourcePath: path, autostart: false, restartPolicy: 'on-failure',
  };
  const unavailable = { ...runner, id: 'fixture-gemma', state: 'unavailable', lastError: 'Projector file is missing.' };
  const serving = { ...runner, id: 'fixture-active', state: 'running', health: 'healthy', sourcePath: undefined };
  let definition: Record<string, unknown> = {
    id, role: runner.role, runtime: runner.runtime, backend: runner.backend, args: command,
    env: { GGML_VK_SERIALIZE_SUBMISSIONS: '1' }, modelId: 'original',
  };
  let revision = 'revision-1';
  let unlocks = 0;
  let cancels = 0;
  let rejectCancel = true;
  let writes = 0;
  let readonly = true;
  let selection = serving.id;
  const faults: string[] = [];
  page.on('pageerror', (error) => faults.push(error.message));
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(`${base}/models`, (route) => route.fulfill({
    json: { models: [{ id: 'fixture-main-model', runtime: 'litert', role: 'main', state: 'present' }] },
  }));
  await page.route(`${base}/runtime-installs`, (route) => route.fulfill({
    json: { candidates: [{ key: 'fixture-litert', kind: 'litert', backend: 'cpu', installed: true, recommended: true }] },
  }));
  await page.route(`${base}/state/runners`, (route) => route.fulfill({
    json: {
      runners: [{ ...runner, modelId: definition.modelId }, unavailable, serving],
      routes: selection === serving.id ? { embedding: serving.id } : {},
      selectedRoutes: { embedding: selection },
    },
  }));
  await page.route(`${base}/runners/${id}/route`, (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postDataJSON()).toEqual({ role: 'embedding' });
    selection = id;
    return route.fulfill({ json: { runner } });
  });
  await page.route(`${base}/runners/${id}/file-definition`, async (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: { path, definition } });
    if (route.request().method() === 'POST') {
      unlocks++;
      return route.fulfill({ json: { path, definition, revision } });
    }
    if (route.request().method() === 'DELETE') {
      cancels++;
      if (rejectCancel) return route.fulfill({ status: 500, json: { error: 'Cancel failed.' } });
      return route.fulfill({ status: 204 });
    }
    expect(route.request().method()).toBe('PUT');
    writes++;
    const request = route.request().postDataJSON() as { revision: string; definition: Record<string, unknown> };
    if (readonly) return route.fulfill({ status: 403, json: { error: 'The service file is read-only.' } });
    if (request.revision !== revision) return route.fulfill({
      status: 409, json: { error: 'Read the current file before saving.', code: 'service_file_conflict' },
    });
    expect(request.definition.args).toEqual(command);
    expect(request.definition.env).toEqual({ GGML_VK_SERIALIZE_SUBMISSIONS: '1' });
    definition = request.definition;
    revision = 'revision-3';
    return route.fulfill({ json: {} });
  });

  await page.goto(`${core.origin}/`);
  await page.getByRole('link', { name: 'Runners', exact: true }).click();
  const row = page.getByRole('rowgroup', { name: id, exact: true });
  await expect(row.getByText('File-sourced', { exact: true })).toBeVisible();
  await expect(page.getByRole('rowgroup', { name: unavailable.id })).toContainText('Projector file is missing.');
  await expect(page.getByRole('rowgroup', { name: unavailable.id }).getByText('File-sourced', { exact: true })).toBeVisible();
  const embedding = page.getByRole('article', { name: 'Embedding', exact: true });
  const picker = embedding.getByRole('combobox', { name: 'Embedding route', exact: true });
  await expect(picker).toContainText(serving.id);
  await picker.click();
  await page.getByRole('option', { name: id, exact: true }).click();
  await expect(picker).toContainText(id);
  await expect(embedding).toContainText('No active route.');
  await row.getByRole('button', { name: `Actions for ${id}` }).click();
  await expect(page.getByRole('menuitem', { name: 'Remove', exact: true })).toHaveCount(0);
  await page.getByRole('menuitem', { name: 'View file', exact: true }).click();
  const detail = page.getByRole('complementary', { name: 'Runner detail' });
  await expect(detail.getByRole('button', { name: 'Start', exact: true })).toBeEnabled();
  await expect(detail.getByRole('button', { name: 'Restart', exact: true })).toBeEnabled();
  const field = detail.getByRole('textbox', { name: 'Runner definition (JSON)' });
  await expect(field).toHaveAttribute('readonly', '');
  await expect(field).toHaveValue(JSON.stringify(definition, null, 2));
  const unlock = detail.getByRole('button', { name: 'Unlock edits' });
  const dialog = page.getByRole('dialog', { name: `Unlock ${id}?` });
  await unlock.click();
  await expect(dialog).toContainText(`Save changes the runner definition in the service file at ${path}.`);
  if (process.env.G0LITELLAMA_E2E_CAPTURE_FILE_RUNNER === '1') {
    await page.screenshot({ path: test.info().outputPath('file-runner-unlock.png'), animations: 'disabled' });
  }
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
  expect(unlocks).toBe(0);
  await unlock.click();
  await dialog.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(field).toBeEditable();
  const draft = JSON.stringify({ ...definition, modelId: 'cancelled' });
  await field.fill(draft);
  const cancel = detail.getByRole('button', { name: 'Cancel', exact: true });
  await cancel.click();
  await expect(detail.getByRole('alert')).toContainText('Cancel failed.');
  await expect(field).toBeEditable();
  await expect(field).toHaveValue(draft);
  rejectCancel = false;
  await cancel.click();
  await expect(field).toHaveAttribute('readonly', '');
  await expect(field).toHaveValue(JSON.stringify(definition, null, 2));
  expect(cancels).toBe(2);
  expect(writes).toBe(0);

  await unlock.click();
  await dialog.getByRole('button', { name: 'Unlock', exact: true }).click();
  await field.fill('[]');
  const save = detail.getByRole('button', { name: 'Save changes' });
  await save.click();
  await expect(detail.getByRole('alert')).toContainText('Enter a valid JSON object.');
  expect(writes).toBe(0);
  const proposed = { ...definition, modelId: 'local-edit' };
  await field.fill(JSON.stringify(proposed));
  await save.click();
  await expect(detail.getByRole('alert')).toContainText('The service file is read-only.');
  await expect(field).toHaveValue(JSON.stringify(proposed));
  expect(definition.modelId).toBe('original');

  readonly = false;
  revision = 'revision-2';
  definition = { ...definition, modelId: 'external-edit' };
  await save.click();
  await expect(detail.getByRole('alert')).toContainText('The service file changed.');
  await expect(save).toBeDisabled();
  await detail.getByRole('button', { name: 'Read current file' }).click();
  await expect(field).toHaveValue(JSON.stringify(definition, null, 2));
  await field.fill(JSON.stringify({ ...definition, modelId: 'saved' }));
  await save.click();
  await expect(field).toHaveAttribute('readonly', '');
  await expect(field).toHaveValue(JSON.stringify(definition, null, 2));
  await expect(row).toContainText('saved');
  expect(definition.modelId).toBe('saved');
  expect(writes).toBe(3);
  expect(faults).toEqual([]);
  if (process.env.G0LITELLAMA_E2E_CAPTURE_FILE_RUNNER === '1') {
    await page.screenshot({ path: test.info().outputPath('file-runner-locked.png'), animations: 'disabled' });
  }
});
