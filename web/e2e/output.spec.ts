import { writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { expect } from '@playwright/test';
import { prefix, seedBrowserSession, test } from './headless-core.fixture';

test.use({ helperCommands: {
  uv: `printf 'Fixture install stdout\n'
printf 'Fixture install stderr\n' >&2
for tick in $(seq 1 150); do
  [ ! -e "$HOME/release-fixture-install" ] || break
  sleep 0.1
done
exit 7`,
  vulkaninfo: "printf 'Fixture successful system output\n'",
  rocminfo: "printf 'Fixture failing system output\n' >&2; exit 6",
  'fixture-probe': "printf 'Fixture probe stdout\n'; printf 'Fixture probe stderr\n' >&2",
} });
test.skip(process.platform === 'win32', 'This fixture uses POSIX helper scripts.');

test('streams process output from the core and opens the failed install logs from its toast', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  const candidates = await page.request.get(`${api}/runtime-installs`);
  expect(candidates.ok()).toBe(true);
  const { candidates: list, uvState } = await candidates.json() as {
    candidates: { key: string; kind: string; label: string; unavailableReason?: string }[];
    uvState: string;
  };
  const lite = list.find((item) => item.kind === 'litert' && !item.unavailableReason);
  test.skip(!lite, 'This host needs a supported LiteRT-LM install candidate.');
  expect(uvState).toBe('path');
  const runtimeSource = `runtime:${lite!.key}`;
  const pageErrors: Error[] = [];
  page.on('pageerror', (error) => pageErrors.push(error));
  await page.goto(`${core.origin}/library/runtimes`);
  await expect(page).toHaveURL(`${core.origin}/library/runtimes`);
  const bar = page.getByRole('button', { name: /^Activity\b/ });
  const panel = page.getByRole('region', { name: 'Activity', exact: true });
  const logs = panel.getByRole('tab', { name: 'Logs', exact: true });
  const source = panel.getByRole('combobox', { name: 'Source' });
  const rows = panel.getByRole('list', { name: 'Log lines' }).getByRole('listitem');
  const lines = (from: string, stream: string, line?: string | RegExp) => {
    const matching = rows.filter({ has: page.getByText(`${from} · ${stream} ·`, { exact: false }) });
    return line === undefined ? matching : matching.filter({ has: page.getByText(line, { exact: true }) });
  };
  await bar.click();
  await logs.click();
  await source.selectOption('system');
  await expect(lines('system', 'command', /vulkaninfo.*--summary/)).toHaveCount(1);
  await expect(lines('system', 'command', /rocminfo$/)).toHaveCount(1);
  await expect(lines('system', 'exit', /^exit code 0 \(.+\)$/).first()).toBeVisible();
  await expect(lines('system', 'exit', /^exit code 6 \(.+\)$/)).toHaveCount(1);
  await expect(lines('system', 'stderr', 'Fixture failing system output')).toBeVisible();
  await expect(lines('system', 'stdout', 'Fixture successful system output')).toHaveCount(0);
  await expect.poll(async () =>
    (await lines('system', 'command').count()) - (await lines('system', 'exit').count())).toBe(0);
  await bar.click();

  const runtime = page.getByRole('article', { name: lite!.label, exact: true });
  await runtime.getByRole('button', { name: 'Install', exact: true }).click();
  try {
    await expect(bar).toHaveAccessibleName(/1 running task/);
    await expect(bar).toContainText(runtimeSource);
    await bar.click();
    await source.selectOption(runtimeSource);
    await expect(lines(runtimeSource, 'command', /\buv tool install\b/)).toBeVisible();
    await expect(lines(runtimeSource, 'stdout', 'Fixture install stdout')).toBeVisible();
    await expect(lines(runtimeSource, 'stderr', 'Fixture install stderr')).toBeVisible();
    await expect(lines(runtimeSource, 'exit', /^exit code 7 /)).toHaveCount(0);
    await bar.click();
  } finally {
    await writeFile(join(core.home, 'release-fixture-install'), '');
  }

  const toast = page.locator('[data-sonner-toast]').filter({ hasText: 'task failed.' });
  await expect(bar).toHaveAccessibleName(/failure/i);
  await expect(panel).toBeHidden();
  await toast.getByRole('button', { name: 'Show output', exact: true }).click();
  await expect(logs).toHaveAttribute('aria-selected', 'true');
  await expect(source).toHaveValue(runtimeSource);
  await expect(lines(runtimeSource, 'exit', /^exit code 7 \(.+\)$/)).toBeVisible();

  const probe = await page.request.post(`${api}/backend-probes`, { data: {
    diagnostics: [{ runtime: 'litert', backend: 'cpu', command: ['fixture-probe'] }],
  } });
  expect(probe.ok()).toBe(true);
  await source.selectOption('probe:cpu');
  await expect(lines('probe:cpu', 'command', /fixture-probe$/)).toBeVisible();
  await expect(lines('probe:cpu', 'stdout', 'Fixture probe stdout')).toBeVisible();
  await expect(lines('probe:cpu', 'stderr', 'Fixture probe stderr')).toBeVisible();
  await expect(lines('probe:cpu', 'exit', /^exit code 0 \(.+\)$/)).toBeVisible();
  expect(pageErrors).toEqual([]);
});
