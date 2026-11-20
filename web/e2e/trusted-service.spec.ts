import { readFile } from 'node:fs/promises';
import { expect } from '@playwright/test';
import { prefix, seedBrowserSession, submitLogin, test } from './headless-core.fixture';

test.use({ trustedService: true });

test('opens the service workspace from its trusted peer and keeps explicit sign-out', async ({ page, core }, testInfo) => {
  let receivedWebSocketFrame = false;
  page.on('websocket', (socket) => {
    if (new URL(socket.url()).pathname === `${prefix}/ws`) {
      socket.on('framereceived', () => { receivedWebSocketFrame = true; });
    }
  });
  const trustedLogin = page.waitForResponse((response) =>
    response.url() === `${core.origin}${prefix}/account/trusted-login` && response.request().method() === 'POST');
  const models = page.waitForResponse(`${core.origin}${prefix}/models`);
  const runtimeInstalls = page.waitForResponse(`${core.origin}${prefix}/runtime-installs`);
  let release = () => {};
  const releaseRunners = new Promise<void>((resolve) => { release = resolve; });
  await page.route(`${core.origin}${prefix}/state/runners`, async (route) => {
    await releaseRunners;
    await route.continue();
  });
  await page.goto(core.origin);
  expect((await trustedLogin).status()).toBe(204);
  const signIn = page.getByRole('heading', { name: 'Sign in', exact: true });
  const workspace = page.getByRole('navigation', { name: 'Workspace', exact: true });
  await expect(workspace).toBeVisible();
  try {
    await Promise.all([models, runtimeInstalls]);
    await expect(page.getByRole('heading', { name: 'Checking setup', exact: true })).toBeVisible();
  } finally {
    release();
  }
  await expect(page).toHaveURL(core.origin + '/');
  await expect(page.getByRole('rowgroup', { name: 'service-fixture', exact: true })).toBeVisible();
  await expect(signIn).toHaveCount(0);
  await expect.poll(() => receivedWebSocketFrame).toBe(true);
  await page.screenshot({ path: testInfo.outputPath('trusted-service-workspace.png') });

  await page.getByRole('button', { name: 'Account menu', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click();
  await expect(signIn).toBeVisible();
  await expect(workspace).toHaveCount(0);
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(workspace).toBeVisible();
});

test('saves the runner from the browser into the real service file', async ({ page, core }) => {
  const path = core.serviceFile;
  if (!path) throw new Error('The test needs a disposable service file');
  const original = JSON.parse(await readFile(path, 'utf8'));
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(core.origin);
  await page.getByRole('link', { name: 'Runners', exact: true }).click();
  const row = page.getByRole('rowgroup', { name: 'service-fixture', exact: true });
  await expect(row.getByText('File-sourced', { exact: true })).toBeVisible();
  await row.getByRole('link', { name: 'service-fixture', exact: true }).click();
  await page.getByRole('tab', { name: 'Configuration', exact: true }).click();
  const field = page.getByRole('textbox', { name: 'Runner definition (JSON)' });
  await expect(field).toHaveAttribute('readonly', '');
  const fileURL = `${core.origin}${prefix}/runners/service-fixture/file-definition`;
  const unlock = page.getByRole('button', { name: 'Unlock edits', exact: true });
  const warning = page.getByRole('dialog', { name: 'Unlock service-fixture?' });
  const unlockResponse = page.waitForResponse((response) =>
    response.url() === fileURL && response.request().method() === 'POST');
  await unlock.click();
  await warning.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(field).toBeEditable();
  const { revision } = await (await unlockResponse).json();
  const edited = { ...JSON.parse(await field.inputValue()), modelId: 'saved-from-browser' };
  await field.fill(JSON.stringify(edited));
  await page.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(field).toHaveAttribute('readonly', '');
  const replay = await page.request.put(fileURL, { data: { revision, definition: edited } });
  expect(replay.status()).toBe(409);
  expect(await replay.json()).toMatchObject({ code: 'service_file_locked' });
  expect(JSON.parse(await readFile(path, 'utf8'))).toEqual(original);

  await unlock.click();
  await warning.getByRole('button', { name: 'Unlock', exact: true }).click();
  await expect(field).toBeEditable();
  await field.fill(JSON.stringify(edited));
  await page.getByRole('button', { name: 'Save changes', exact: true }).click();
  if (process.platform === 'win32') {
    await expect(page.getByRole('alert')).toContainText('atomic service file editing is unavailable');
    expect(JSON.parse(await readFile(path, 'utf8'))).toEqual(original);
    return;
  }
  await expect(field).toHaveAttribute('readonly', '');
  await expect(row).toContainText('saved-from-browser');
  const saved = JSON.parse(await readFile(path, 'utf8'));
  expect(saved).toEqual({ ...original, runners: [edited] });
});
