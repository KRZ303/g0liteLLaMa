import { execFile, spawn } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { mkdir, mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

import { expect, test as base, type Locator, type Page } from '@playwright/test';

const repo = fileURLToPath(new URL('../../', import.meta.url));
const windows = process.platform === 'win32';
const targetOS = windows ? 'windows' : process.platform;
const targetArch = process.arch === 'x64' ? 'amd64' : process.arch;
const prefix = '/g0litellama/v1';
const account = `${prefix}/account`;
const hostConfiguration = `${prefix}/host-configuration`;
const releaseBuildTimeout = 600_000;

type Credentials = { username: string; password: string };
type AccountCommand = (args: string[], input?: string) => Promise<string>;

function randomPassword(): string {
  return randomBytes(32).toString('base64url');
}

const test = base.extend<object, { core: { origin: string; home: string; credentials: Credentials; accountCommand: AccountCommand } }>({
  core: [async ({}, use) => {
    const home = await mkdtemp(join(tmpdir(), 'g0litellama-headless-e2e-'));
    try {
      const existingRelease = process.env.G0LITELLAMA_E2E_RELEASE_DIR;
      const release = existingRelease ? resolve(repo, existingRelease) : join(home, 'release');
      if (!existingRelease) {
        const command = windows ? 'powershell.exe' : 'bash';
        const args = windows
          ? ['-NoProfile', '-File', 'scripts/build-release.ps1', '-OutDir', release]
          : ['scripts/build-release.sh', release];
        await promisify(execFile)(command, args, { cwd: repo, timeout: releaseBuildTimeout });
      }

      const executable = join(release, `g0litellama-${targetOS}-${targetArch}`, windows ? 'g0litellama.exe' : 'g0litellama');
      const env = {
        ...process.env,
        HOME: home,
        USERPROFILE: home,
        G0LITELLAMA_HOME: '',
        G0LITELLAMA_DB_PATH: '',
        LLAMA_RUNTIME_ROOT: '',
        LITERT_LM_DIR: '',
        LLAMA_CACHE: '',
        RUNTIME_BACKEND_CONFIG: '',
        G0LITELLAMA_EMIT_READINESS: '1',
      };
      const accountCommand: AccountCommand = async (args, input) => {
        const command = spawn(executable, args, { cwd: home, env, stdio: ['pipe', 'pipe', 'ignore'] });
        const commandClosed = once(command, 'close');
        let output = '';
        command.stdout.setEncoding('utf8').on('data', (chunk: string) => { output += chunk; });
        command.stdin.on('error', () => {});
        command.stdin.end(input);
        const [code] = await commandClosed;
        expect(code, `fixture ${args.join(' ')}`).toBe(0);
        return output.trim();
      };
      const credentials = { username: 'browser-operator', password: randomPassword() };
      await accountCommand(['set-password'], `${credentials.username}\n${credentials.password}\n`);
      expect(await accountCommand(['account']) === credentials.username, 'fixture account command prints the username').toBe(true);

      const core = spawn(executable, ['-addr=127.0.0.1:0', '-launch-runtime=false'], {
        cwd: home,
        env,
        stdio: ['ignore', 'pipe', 'inherit'],
      });
      const closed = once(core, 'close');
      const stdout = createInterface({ input: core.stdout });
      try {
        const { baseURL } = await Promise.race([
          once(stdout, 'line', { signal: AbortSignal.timeout(30_000) })
            .then(([line]) => JSON.parse(line) as { baseURL: string }),
          closed.then(([code, signal]) => { throw new Error(`Release core exited before readiness (${signal ?? code})`); }),
        ]);
        await use({ origin: baseURL, home, credentials, accountCommand });
      } finally {
        stdout.close();
        core.kill('SIGTERM');
        await closed;
      }
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  }, { scope: 'worker', timeout: releaseBuildTimeout + 30_000 }],
});

test.beforeAll(() => {
  // Playwright failure snapshots can include a revealed key.
  process.env.PLAYWRIGHT_NO_COPY_PROMPT = '1';
});

async function loginCookie(origin: string, credentials: Credentials): Promise<string> {
  const response = await fetch(`${origin}${account}/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(credentials),
  });
  expect(response.status, 'fixture login').toBe(204);
  const cookie = response.headers.get('set-cookie')?.split(';', 1)[0];
  if (!cookie?.startsWith('g0litellama_session=')) throw new Error('Fixture login did not issue a session cookie');
  return cookie;
}

async function seedBrowserSession(page: Page, origin: string, credentials: Credentials) {
  const cookie = await loginCookie(origin, credentials);
  await page.context().addCookies([{
    name: 'g0litellama_session',
    value: cookie.slice('g0litellama_session='.length),
    url: `${origin}/`,
    httpOnly: true,
    sameSite: 'Strict',
  }]);
}

async function fillPassword(field: Locator, value: string) {
  // Locator.fill can include its value in Playwright diagnostics.
  await field.evaluate((node, password) => {
    const input = node as HTMLInputElement;
    input.value = password;
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }, value);
}

async function submitLogin(page: Page, origin: string, credentials: Credentials): Promise<number> {
  await page.getByLabel('Username', { exact: true }).fill(credentials.username);
  await fillPassword(page.getByLabel('Password', { exact: true }), credentials.password);
  const result = page.waitForResponse((response) => response.url() === `${origin}${account}/login` && response.request().method() === 'POST');
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  return (await result).status();
}

async function responseAPIKey(response: { json(): Promise<unknown> }): Promise<string> {
  const payload = await response.json().catch(() => undefined) as { apiKey?: unknown } | undefined;
  if (typeof payload?.apiKey !== 'string' || payload.apiKey === '') throw new Error('Response did not contain an API key');
  return payload.apiKey;
}

async function browserSessionCookie(page: Page, origin: string): Promise<string> {
  const cookie = (await page.context().cookies(origin)).find(({ name }) => name === 'g0litellama_session');
  if (!cookie) throw new Error('Browser did not retain its session cookie');
  expect(cookie.httpOnly && cookie.sameSite === 'Strict', 'login session cookie protection').toBe(true);
  return `${cookie.name}=${cookie.value}`;
}

test('first browser sign-in opens Setup on the fresh release core', async ({ page, core }, testInfo) => {
  await page.goto(`${core.origin}/`);
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  const storage = page.getByRole('region', { name: 'Storage' });
  await expect(storage.getByRole('article')).toHaveCount(5);
  await expect(storage.getByText('Restart required')).toHaveCount(0);
  await expect(storage).toContainText('The new home starts without your account, database, probe results, and runtimes stored in this home.');
  await expect(storage).toContainText('Run g0litellama set-password for the new home before the next start.');
  const checks = page.getByRole('region', { name: 'Checks' });
  await expect(checks.getByText('uv', { exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Recommended' }).getByRole('button', { name: 'Install recommended' })).toBeEnabled();
  await expect(checks).toContainText('Detected hardware');
  await expect(checks).toContainText('Runtime candidates for this host');
  const steps = page.getByRole('region', { name: 'Steps' });
  await expect(steps.getByText('Open', { exact: true })).toHaveCount(3);
  await page.screenshot({ path: testInfo.outputPath('browser-setup.png'), animations: 'disabled' });
  await steps.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('browser-setup-checks.png'), animations: 'disabled' });
});

test('the release core serves its web UI and updates the open page', async ({ page, core }, testInfo) => {
  const request = page.request;
  await seedBrowserSession(page, core.origin, core.credentials);
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.on('console', (message) => {
    const text = message.text();
    // Full Chromium may request an implicit favicon. The UI ships without one.
    if (message.location().url === `${core.origin}/favicon.ico` && text.endsWith('404 (Not Found)')) return;
    if (message.type() === 'error' || message.type() === 'warning') pageErrors.push(text);
  });
  const receivedStatus = new Set<string>();
  page.on('websocket', (socket) => {
    socket.on('framereceived', ({ payload }) => {
      if (typeof payload === 'string' && JSON.parse(payload).type === 'status') receivedStatus.add(socket.url());
    });
  });

  const root = await page.goto(`${core.origin}/`);
  expect(root?.status()).toBe(200);
  await expect(page).toHaveTitle('g0liteLLaMa Command Center');
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();

  await page.getByRole('button', { name: 'Resources', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Storage' })).toBeVisible();
  await expect(page.getByText('Restart the core to apply.')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Browse/ })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Quit', exact: true })).toHaveCount(0);
  const modelPath = page.getByLabel('Model folder path');
  const modelFolder = page.getByRole('article').filter({ has: modelPath });
  const typedPath = join(core.home, 'Typed model folder');
  await mkdir(typedPath);
  await modelPath.fill(typedPath);
  const saved = page.waitForResponse((response) => response.url() === `${core.origin}${hostConfiguration}` && response.request().method() === 'PATCH');
  await modelFolder.getByRole('button', { name: 'Save next start' }).click();
  const saveResponse = await saved;
  expect(saveResponse.status()).toBe(200);
  expect((await saveResponse.request().allHeaders()).origin).toBe(core.origin);
  await expect(modelFolder.getByText('Restart required', { exact: true })).toBeVisible();
  await expect(modelFolder.getByText(typedPath, { exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Storage' }).getByText('Restart the core to apply.')).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('browser-resources.png'), animations: 'disabled' });

  const rejected = await request.patch(`${core.origin}${hostConfiguration}`, {
    headers: { Origin: 'https://foreign.example' },
    data: { modelFolder: join(core.home, 'Foreign model folder') },
  });
  expect(rejected.status()).toBe(403);
  const configuration = await request.get(`${core.origin}${hostConfiguration}`);
  expect(configuration.status()).toBe(200);
  expect((await configuration.json()).modelFolder.savedNextStart).toBe(typedPath);

  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  for (const id of ['browser-main-a', 'browser-main-b']) {
    const created = await request.post(`${core.origin}${prefix}/runners`, {
      data: { id, role: 'main', runtime: 'llamacpp', backend: 'cpu', modelId: id, launch: false, upstream: 'http://127.0.0.1:9' },
    });
    expect(created.ok(), 'runner registration').toBe(true);
  }

  await expect(page.getByText('Route: browser-main-b', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Open Activity & Logs' }).click();
  const activity = page.getByLabel('Replayable activity');
  await expect(activity).toHaveAttribute('data-event-stream-state', 'connected');
  await expect.poll(() => [...receivedStatus]).toContain(`${core.origin.replace('http:', 'ws:')}${prefix}/ws`);

  const registryUpdates = activity.getByRole('button', { name: /runners:registry-set/ });
  await expect(registryUpdates).toHaveCount(2);
  const routed = await request.post(`${core.origin}${prefix}/runners/browser-main-a/route`, { data: { role: 'main' } });
  expect(routed.ok(), 'runner route change').toBe(true);
  await expect(registryUpdates).toHaveCount(3);
  await expect(page.getByText('Route: browser-main-a', { exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('browser-live-route.png'), animations: 'disabled' });
  await page.getByRole('button', { name: 'Close Activity & Logs' }).last().click();

  expect(pageErrors).toEqual([]);

  const localhost = core.origin.replace('127.0.0.1', 'localhost');
  await seedBrowserSession(page, localhost, core.credentials);
  await page.goto(`${localhost}/`);
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await expect.poll(() => [...receivedStatus]).toContain(`${localhost.replace('http:', 'ws:')}${prefix}/ws`);
});

test('browser recovery ignores a leftover desktop cookie and stale handoff fragment', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.context().addCookies([{ name: 'g0litellama_desktop', value: '1', url: core.origin }]);
  await page.route(`${core.origin}${prefix}/health`, (route) => route.fulfill({ json: { ok: false } }));
  await page.goto(`${core.origin}/#g0token=${'A'.repeat(43)}`);
  await expect(page).toHaveURL(`${core.origin}/`);
  await expect(page.getByRole('button', { name: 'Reload shell' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Quit', exact: true })).toHaveCount(0);
});

test('browser login, credential changes, and sign out use the release core', async ({ page, core }, testInfo) => {
  const { credentials, origin, accountCommand } = core;
  let workspaceRequests = 0;
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin === origin && url.pathname.startsWith(`${prefix}/`) &&
        url.pathname !== `${prefix}/health` && !url.pathname.startsWith(account)) workspaceRequests++;
  });

  await page.goto(`${origin}/`);
  const signIn = page.getByRole('heading', { name: 'Sign in', exact: true });
  const dashboard = page.getByRole('button', { name: 'Dashboard', exact: true });
  await expect(signIn).toBeVisible();
  await expect(dashboard).toHaveCount(0);
  expect(workspaceRequests).toBe(0);
  await page.screenshot({ path: testInfo.outputPath('browser-sign-in.png'), animations: 'disabled' });

  const wrongPassword = randomPassword();
  expect(await submitLogin(page, origin, { ...credentials, password: wrongPassword })).toBe(401);
  await expect.poll(() => page.getByText('Username or password is incorrect.', { exact: true }).isVisible()).toBe(true);
  expect(await dashboard.count()).toBe(0);
  expect(await submitLogin(page, origin, credentials)).toBe(204);
  await expect(dashboard).toBeVisible();

  const system = page.getByRole('button', { name: 'System', exact: true });
  await system.click();
  const accountSection = page.getByRole('region', { name: 'Account', exact: true });
  await expect(accountSection.getByText(credentials.username, { exact: true })).toBeVisible();
  await expect(accountSection.getByText(`${origin}/v1`, { exact: true })).toBeVisible();
  await expect(accountSection.getByRole('button', { name: 'Show API key', exact: true })).toBeVisible();
  await page.screenshot({ path: testInfo.outputPath('browser-account.png'), animations: 'disabled' });

  const keyPath = `${origin}${account}/api-key`;
  const reveal = page.waitForResponse((response) => response.url() === keyPath && response.request().method() === 'GET');
  await accountSection.getByRole('button', { name: 'Show API key', exact: true }).click();
  const oldKeyResponse = await reveal;
  expect(oldKeyResponse.status()).toBe(200);
  const oldKey = await responseAPIKey(oldKeyResponse);
  const keyField = accountSection.getByLabel('API key', { exact: true });
  expect(await keyField.evaluate((node, key) => (node as HTMLInputElement).value === key, oldKey)).toBe(true);
  // Exercise the copy action without replacing the user's clipboard.
  await page.evaluate((key) => {
    Object.defineProperty(navigator.clipboard, 'writeText', {
      value: async (value: string) => {
        if (value !== key) throw new Error('Unexpected clipboard value');
      },
    });
  }, oldKey);
  await accountSection.getByRole('button', { name: 'Copy API key', exact: true }).click();
  await expect.poll(() => accountSection.getByText('API key copied.', { exact: true }).isVisible()).toBe(true);
  await accountSection.getByRole('button', { name: 'Hide API key', exact: true }).click();

  const keyStatus = async (key: string) => (await fetch(`${origin}/v1/models`, {
    headers: { Authorization: `Bearer ${key}` },
  })).status;
  expect(await keyStatus(oldKey)).toBe(200);
  const rotation = page.waitForResponse((response) => response.url() === keyPath && response.request().method() === 'POST');
  await accountSection.getByRole('button', { name: 'Replace API key', exact: true }).click();
  const keyResponse = await rotation;
  expect(keyResponse.status()).toBe(200);
  const newKey = await responseAPIKey(keyResponse);
  expect(await keyStatus(oldKey)).toBe(401);
  expect(await keyStatus(newKey)).toBe(200);
  await accountSection.getByRole('button', { name: 'Hide API key', exact: true }).click();
  expect(await accountCommand(['api-key']) === newKey, 'CLI can read the key set in the UI').toBe(true);
  const cliKey = await accountCommand(['api-key', '--new']);
  expect(await keyStatus(newKey)).toBe(401);
  expect(await keyStatus(cliKey)).toBe(200);

  const statusURL = `${origin}${prefix}/status`;
  const otherSession = await loginCookie(origin, credentials);
  const sessionStatus = async (cookie: string) => (await fetch(statusURL, { headers: { Cookie: cookie } })).status;
  expect(await sessionStatus(otherSession)).toBe(200);
  const preChangeSession = await browserSessionCookie(page, origin);
  const passwordURL = `${origin}${account}/password`;
  let passwordWrites = 0;
  page.on('request', (request) => {
    if (request.url() === passwordURL && request.method() === 'PATCH') passwordWrites++;
  });
  await accountSection.getByRole('button', { name: 'Change password', exact: true }).click();
  await fillPassword(accountSection.getByLabel('Current password', { exact: true }), credentials.password);
  const newPasswordField = accountSection.getByLabel('New password', { exact: true });
  const savePassword = accountSection.getByRole('button', { name: 'Save password', exact: true });
  const shortPassword = String.fromCodePoint(...Array.from(randomBytes(7), (value) => 0x1f300 + value));
  await fillPassword(newPasswordField, shortPassword);
  await savePassword.click();
  await expect(accountSection.getByRole('alert')).toHaveText('Use at least 8 characters.');
  expect(passwordWrites).toBe(0);
  expect(await sessionStatus(preChangeSession)).toBe(200);
  expect(await sessionStatus(otherSession)).toBe(200);
  const postRejectionSession = await loginCookie(origin, credentials);

  const nextPassword = randomPassword();
  await fillPassword(newPasswordField, nextPassword);
  const changed = page.waitForResponse((response) => response.url() === passwordURL && response.request().method() === 'PATCH');
  await savePassword.click();
  expect((await changed).status()).toBe(204);
  credentials.password = nextPassword;
  expect(await sessionStatus(postRejectionSession)).toBe(401);
  expect(await sessionStatus(otherSession)).toBe(401);
  expect(await sessionStatus(preChangeSession)).toBe(401);
  await expect.poll(() => signIn.isVisible()).toBe(true);
  expect(await dashboard.count()).toBe(0);
  const eventsReconnected = page.waitForResponse((response) =>
    response.url().startsWith(`${origin}${prefix}/events/stream`) && response.status() === 200);
  expect(await submitLogin(page, origin, credentials)).toBe(204);
  await eventsReconnected;

  await expect(dashboard).toBeVisible();
  const cliChangedSession = await browserSessionCookie(page, origin);
  const cliOtherSession = await loginCookie(origin, credentials);
  const cliPassword = randomPassword();
  await accountCommand(['set-password'], `${credentials.username}\n${cliPassword}\n`);
  credentials.password = cliPassword;
  expect(await sessionStatus(cliChangedSession)).toBe(401);
  expect(await sessionStatus(cliOtherSession)).toBe(401);
  await expect.poll(() => signIn.isVisible(), { timeout: 10_000 }).toBe(true);
  expect(await dashboard.count()).toBe(0);
  expect(await submitLogin(page, origin, credentials)).toBe(204);

  await system.click();
  const currentSession = await browserSessionCookie(page, origin);
  const retainedSession = await loginCookie(origin, credentials);
  const logout = page.waitForResponse((response) => response.url() === `${origin}${account}/logout` && response.request().method() === 'POST');
  await accountSection.getByRole('button', { name: 'Sign out', exact: true }).click();
  expect((await logout).status()).toBe(204);
  expect(await sessionStatus(currentSession)).toBe(401);
  expect(await sessionStatus(retainedSession)).toBe(200);
  await expect(signIn).toBeVisible();
});
