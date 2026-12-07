import { expect, type Page } from '@playwright/test';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

const response = (page: Page) => page.getByRole('region', { name: 'Response', exact: true });
const body = (page: Page) => response(page).locator('pre[aria-label="Response body"]');
const send = (page: Page) => page.getByRole('button', { name: 'Send', exact: true });
const stop = (page: Page) => page.getByRole('button', { name: 'Stop', exact: true });

async function select(page: Page, method: string, path: string) {
  await page.getByRole('searchbox', { name: 'Find an endpoint' }).fill(path);
  await page.getByRole('button', { name: `${method} ${path}`, exact: true }).click();
}

test('tries real inference and control requests with separate credential modes', async ({ core, page }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/api-explorer`);
  await expect(page.getByRole('heading', { name: 'API explorer', level: 1 })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Inference access' })).toContainText(`${core.origin}/v1`);
  await expect(page.getByRole('heading', { name: 'Callable models' })).toBeVisible();

  await send(page).click();
  await expect(response(page)).toContainText('HTTP 200');
  await expect(body(page)).toContainText('"object": "list"');
  const credentials = page.getByLabel('Credentials', { exact: true });
  await credentials.selectOption('key');
  const invalidKey = 'wrong-inference-key';
  await page.getByLabel('Inference API key', { exact: true }).fill(invalidKey);
  await send(page).click();
  await expect(response(page)).toContainText('HTTP 401');
  await expect(page).toHaveURL(`${core.origin}/api-explorer`);

  const apiKeyResponse = await page.request.get(`${core.origin}${prefix}/account/api-key`);
  expect(apiKeyResponse.ok()).toBe(true);
  const apiKey = (await apiKeyResponse.json() as { apiKey: string }).apiKey;
  await page.getByLabel('Inference API key', { exact: true }).fill(apiKey);
  await send(page).click();
  await expect(response(page)).toContainText('HTTP 200');
  await page.getByText('cURL example', { exact: true }).click();
  const example = page.locator('details[open] pre').filter({ hasText: 'curl' });
  await expect(example).toContainText('Bearer API_KEY');
  await expect(example).not.toContainText(apiKey);

  await credentials.selectOption('none');
  await send(page).click();
  await expect(response(page)).toContainText('HTTP 401');
  await select(page, 'GET', `${prefix}/health`);
  await send(page).click();
  await expect(response(page)).toContainText('HTTP 200');
  await expect(body(page)).toContainText('"ok"');

  await select(page, 'POST', `${prefix}/desktop/native/quit`);
  await expect(page.getByText('Available in the desktop app.', { exact: true })).toBeVisible();
  await expect(send(page)).toBeDisabled();
});

test('inspects real event streams and WebSocket messages and confirms state changes', async ({ core, page }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.goto(`${core.origin}/api-explorer`);
  await select(page, 'POST', `${prefix}/chat/sessions`);
  await page.getByLabel('Request body (JSON)', { exact: true }).fill('{"label":"API explorer request"}');
  await send(page).click();
  const confirmation = page.getByRole('dialog', { name: 'Send this request?' });
  await expect(confirmation).toBeVisible();
  expect(await (await page.request.get(`${core.origin}${prefix}/chat/sessions`)).text()).not.toContain('API explorer request');
  await confirmation.getByRole('button', { name: 'Send request' }).click();
  await expect(response(page)).toContainText('HTTP 201');

  await select(page, 'GET', `${prefix}/events/stream`);
  await send(page).click();
  await expect(response(page)).toContainText('HTTP 200');
  await expect(body(page)).toContainText('API explorer request');
  await stop(page).click();
  await expect(response(page)).toContainText('Stopped.');

  await select(page, 'GET', `${prefix}/ws`);
  await expect(page.getByLabel('Message (JSON)', { exact: true })).toHaveValue(/status\.get/);
  await page.getByRole('button', { name: 'Connect and send' }).click();
  await expect(response(page)).toContainText('WebSocket connected');
  await expect(body(page)).toContainText('"type":"status"');
  await stop(page).click();
  await expect(response(page)).toContainText('Stopped.');
});
