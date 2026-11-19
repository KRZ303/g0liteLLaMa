import { expect, test } from '@playwright/test';

test('palette follows service and theme changes without changing its search', async ({ page }) => {
  let releaseHealth!: () => void;
  const healthReady = new Promise<void>((resolve) => { releaseHealth = resolve; });
  await page.routeWebSocket('ws://127.0.0.1:4174/g0litellama/v1/ws', (socket) => socket.close());
  await page.route('http://127.0.0.1:4174/g0litellama/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/health')) await healthReady;
    const bodies: Record<string, unknown> = {
      '/account': { configured: true, username: 'operator' },
      '/health': { ok: true },
      '/state': { revision: 0 },
      '/state/runners': { runners: [], routes: {} },
      '/state/models': { models: [] },
      '/backend-readiness': { backends: [] },
      '/launch/discovery': { runtimes: [], variants: [], models: [], options: [], profiles: [], presets: [] },
    };
    await route.fulfill({
      contentType: path.endsWith('/events/stream') ? 'text/event-stream' : 'application/json',
      headers: {
        'access-control-allow-origin': 'http://127.0.0.1:4173',
        'access-control-allow-credentials': 'true',
      },
      body: path.endsWith('/events/stream') ? ': idle\n\n' : JSON.stringify(bodies[path.replace('/g0litellama/v1', '')] ?? {}),
    });
  });
  await page.goto('/');
  const trigger = page.getByRole('button', { name: 'Search workspaces and actions' });
  await trigger.click();
  const input = page.getByRole('combobox', { name: 'Search commands' });
  await expect(input).toHaveValue('');
  await expect(page.getByRole('option', { name: /Desktop service/ })).toHaveCount(0);

  releaseHealth();
  await expect(page.getByRole('option', { name: /Desktop service/ })).toBeVisible();
  await expect(input).toHaveValue('');
  await page.keyboard.press('Escape');

  await page.getByLabel('Theme', { exact: true }).selectOption('light');
  await trigger.click();
  await expect(page.getByRole('option', { name: /Cycle theme/ })).toContainText('Current choice: light');
  await page.getByRole('option', { name: /Cycle theme/ }).click();
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await expect(page.getByLabel('Theme', { exact: true })).toHaveValue('system');
  await page.keyboard.press('Control+K');
  await expect(page.getByRole('option', { name: /Cycle theme/ })).toContainText('Current choice: system');
  await expect(input).toHaveValue('');
});
