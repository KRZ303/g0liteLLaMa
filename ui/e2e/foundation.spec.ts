import { expect, type APIRequestContext, type Page, type TestInfo } from '@playwright/test';
import {
  prefix,
  seedBrowserSession,
  submitLogin,
  test,
} from '../../web/e2e/headless-core.fixture';

const signIn = (page: Page) => page.getByRole('heading', { name: 'Sign in', exact: true });
const workspace = (page: Page) => page.getByRole('navigation', { name: 'Workspace', exact: true });
const connected = (page: Page) => page.getByRole('button', { name: 'Connected', exact: true });
const accountMenu = (page: Page) => page.getByRole('button', { name: 'Account menu', exact: true });

async function expectVariant(page: Page, variant: 'react' | 'svelte') {
  await expect(page.locator('meta[name="g0litellama-ui"]')).toHaveAttribute('content', variant);
}

async function registerRevision(request: APIRequestContext, origin: string) {
  const response = await request.post(`${origin}${prefix}/actions`, {
    data: {
      type: 'runners:registry-set',
      source: 'api',
      payload: { registry: { version: 1, runners: [], routes: {} } },
    },
  });
  expect(response.ok(), 'dispatch one runner registry event').toBe(true);
  return (await response.json() as { revision: number }).revision;
}

test('renders the embedded React frame after browser sign-in and signs out', async ({ page, core }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  await page.addInitScript(() => {
    window.addEventListener('securitypolicyviolation', (event) => {
      document.documentElement.dataset.cspViolation = event.violatedDirective;
    });
  });
  const response = await page.goto(`${core.origin}/`);
  expect(response?.status()).toBe(200);
  await expect(page).toHaveTitle('g0liteLLaMa Command Center');
  await expectVariant(page, 'react');
  await expect(signIn(page)).toBeVisible();
  await expect(workspace(page)).toHaveCount(0);

  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('heading', { name: 'Setup', level: 1 })).toBeVisible();
  for (const label of ['Runners', 'Chat', 'Tools', 'Library', 'Settings']) {
    await expect(workspace(page).getByRole('link', { name: label, exact: true })).toBeVisible();
  }
  await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
  await expect(page.getByRole('button', { name: /^Search and run/ })).toBeEnabled();
  await expect(page.getByRole('button', { name: /^Activity/ })).toBeEnabled();
  await workspace(page).getByRole('link', { name: 'Runners', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/`);
  await expect(page.getByRole('heading', { name: 'Runners', level: 1 })).toBeVisible();

  const apiAddress = `${core.origin}/v1`;
  await expect(page.getByText(apiAddress, { exact: true })).toBeVisible();
  // Observe the clipboard value without replacing clipboard data outside the browser.
  await page.evaluate(() => {
    const clipboard = { text: '' };
    Object.defineProperty(navigator.clipboard, 'writeText', {
      value: async (value: string) => { clipboard.text = value; },
    });
    Object.defineProperty(navigator.clipboard, 'readText', {
      value: async () => clipboard.text,
    });
  });
  await page.getByRole('button', { name: 'Copy API address' }).click();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(apiAddress);
  await expect(page.getByText('API address copied.', { exact: true })).toBeVisible();
  await expect(page.locator('html[data-csp-violation]')).toHaveCount(0);

  await connected(page).click();
  const checkedHealth = page.waitForResponse((item) => item.url() === `${core.origin}${prefix}/health` && item.ok());
  await page.getByRole('button', { name: 'Check connection', exact: true }).click();
  await checkedHealth;
  await expect(connected(page)).toBeVisible();
  await page.keyboard.press('Escape');

  for (const [label, path] of [['Appearance', '/settings/appearance'], ['Account and API key', '/settings/account']]) {
    await accountMenu(page).click();
    await page.getByRole('menuitem', { name: label, exact: true }).click();
    await expect(page).toHaveURL(`${core.origin}${path}`);
  }
  await accountMenu(page).click();
  const logout = page.waitForResponse((item) => item.url() === `${core.origin}${prefix}/account/logout`);
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click();
  expect((await logout).status()).toBe(204);
  await expect(signIn(page)).toBeVisible();
  await expect(page.getByText('Account signed out.', { exact: true })).toBeVisible();
  await expect(workspace(page)).toHaveCount(0);
  expect(errors).toEqual([]);
});

test('returns to Sign in when the release core rejects a revoked session', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream`) && response.status() === 200);
  await page.goto(`${core.origin}/chat`);
  await expect(connected(page)).toBeVisible();
  await events;

  const unauthorized = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/`) && response.status() === 401);
  const logout = await page.request.post(`${core.origin}${prefix}/account/logout`);
  expect(logout.status()).toBe(204);
  await unauthorized;
  await expect(signIn(page)).toBeVisible();
  await expect(workspace(page)).toHaveCount(0);
});

test('uses the root landing after signing in from a protected address', async ({ page, core }) => {
  await page.goto(`${core.origin}/chat`);
  await expect(signIn(page)).toBeVisible();
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('heading', { name: 'Setup', level: 1, exact: true })).toBeVisible();
});

test('keeps the authenticated frame during degraded and invalid health responses', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const healthPath = `${core.origin}${prefix}/health`;
  await page.route(healthPath, (route) => route.fulfill({ status: 503, json: {} }), { times: 1 });
  await page.goto(`${core.origin}/chat`);
  await expect(page.getByText(/Service responded with HTTP 503/)).toBeVisible();
  await expect(workspace(page)).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Chat', level: 1, exact: true })).toBeVisible();

  await page.route(healthPath, (route) => route.fulfill({ json: { ok: false } }), { times: 1 });
  await page.getByRole('button', { name: 'Retry service', exact: true }).click();
  await expect(page.getByText(/Health response was invalid/)).toBeVisible();
  await expect(workspace(page)).toBeVisible();

  await page.getByRole('button', { name: 'Reload shell', exact: true }).click();
  await expect(connected(page)).toBeVisible();
});

test('shows Offline, increases the retry delay, and reconnects after the release core returns', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream`) && response.status() === 200);
  await page.goto(`${core.origin}/chat`);
  await expect(connected(page)).toBeVisible();
  await events;

  const probes: number[] = [];
  page.on('request', (request) => {
    if (request.url() === `${core.origin}${prefix}/account`) probes.push(performance.now());
  });
  try {
    await core.stop();
    await expect(page.getByText(/Local service cannot be reached/)).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole('button', { name: 'Offline', exact: true })).toBeVisible();
    await expect.poll(() => probes.length, { timeout: 8_000 }).toBeGreaterThanOrEqual(3);
    const firstDelay = probes[1] - probes[0];
    const secondDelay = probes[2] - probes[1];
    expect(firstDelay).toBeGreaterThanOrEqual(900);
    expect(secondDelay).toBeGreaterThanOrEqual(1900);
    expect(secondDelay).toBeGreaterThan(firstDelay);
  } finally {
    await core.restart();
  }

  // The core keeps browser login sessions in memory. Restart revokes the old session.
  await expect(signIn(page)).toBeVisible({ timeout: 15_000 });
  expect(await submitLogin(page, core.origin, core.credentials)).toBe(204);
  await expect(connected(page)).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Setup', level: 1, exact: true })).toBeVisible();
});

test('retries the initial state when setup checks cannot load', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(`${core.origin}${prefix}/state`, (route) =>
    route.fulfill({ status: 403, json: {} }), { times: 1 });
  await page.goto(`${core.origin}/`);
  const error = page.getByRole('alert');
  await expect(error).toContainText('Setup checks could not be loaded.');
  await error.getByRole('button', { name: 'Retry setup checks', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
});

test('recovers Setup and the event stream after the initial state retries run out', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  let stateAttempts = 0;
  let restored = false;
  await page.route(`${core.origin}${prefix}/account`, (route) =>
    stateAttempts > 0 && !restored ? route.abort() : route.continue());
  await page.route(`${core.origin}${prefix}/state`, (route) => {
    stateAttempts++;
    return restored ? route.continue() : route.abort();
  });
  await page.goto(`${core.origin}/`);
  await expect(page.getByText(/Local service cannot be reached/)).toBeVisible();
  await expect(page.getByRole('alert')).toContainText('Setup checks could not be loaded.');
  expect(stateAttempts).toBe(3);

  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream`) && response.ok());
  restored = true;
  await expect(connected(page)).toBeVisible();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await events;
  await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
  expect(stateAttempts).toBe(4);
});

test('recovers Setup inventory after an outage following the initial state response', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const api = `${core.origin}${prefix}`;
  const failedPaths = new Set<string>();
  let transport: 'startup' | 'offline' | 'restored' = 'startup';

  await page.route(`${api}/**`, (route) => {
    const path = new URL(route.request().url()).pathname.slice(prefix.length);
    if (transport === 'offline') {
      failedPaths.add(path);
      return route.abort();
    }
    // Let the real state response finish while the following requests fail.
    if (transport === 'startup' && path === '/state') transport = 'offline';
    return route.continue();
  });

  const state = page.waitForResponse((response) => response.url() === `${api}/state` && response.ok());
  await page.goto(`${core.origin}/`);
  await state;
  await expect(page.getByText(/Local service cannot be reached/)).toBeVisible();
  await expect(page.getByRole('alert')).toContainText('Setup checks could not be loaded.');
  await expect.poll(() => [...failedPaths]).toEqual(expect.arrayContaining([
    '/models', '/state/runners', '/runtime-installs', '/events/stream',
  ]));
  await expect(page).toHaveURL(`${core.origin}/`);

  const events = page.waitForResponse((response) => response.url().startsWith(`${api}/events/stream?`) && response.ok());
  transport = 'restored';
  await expect(connected(page)).toBeVisible();
  await events;
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
  await expect(page.getByRole('button', { name: 'Retry setup checks', exact: true })).toHaveCount(0);
});

test('keeps polling after an immediate offline retry fails', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.addInitScript((apiPrefix) => {
    const originalFetch = window.fetch.bind(window);
    let transport: 'startup' | 'offline' | 'restored' = 'startup';
    let failedProbes = 0;
    window.addEventListener('restore-fixture-transport', () => { transport = 'restored'; }, { once: true });
    window.fetch = async (input, init) => {
      const url = new URL(input instanceof Request ? input.url : input, location.href);
      const isCore = url.origin === location.origin && url.pathname.startsWith(`${apiPrefix}/`);
      if (isCore && transport === 'offline') {
        if (url.pathname === `${apiPrefix}/account`) {
          document.documentElement.dataset.fixtureFailedProbes = String(++failedProbes);
        }
        throw new TypeError('Simulated transport outage');
      }
      const response = await originalFetch(input, init);
      if (isCore && url.pathname === `${apiPrefix}/state` && response.ok && transport === 'startup') {
        transport = 'offline';
      }
      return response;
    };
  }, prefix);

  await page.goto(`${core.origin}/`);
  const offline = page.getByText(/Local service cannot be reached/);
  await expect(offline).toBeVisible();
  // The event disconnect probes once before the automatic offline timer runs.
  await expect.poll(async () => Number(await page.locator('html').getAttribute('data-fixture-failed-probes')))
    .toBeGreaterThanOrEqual(2);
  await expect(offline).toBeVisible();

  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream?`) && response.ok());
  await page.evaluate(() => window.dispatchEvent(new Event('restore-fixture-transport')));
  await expect(connected(page)).toBeVisible();
  await events;
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
});

test('checks Setup on a full reload after explicit Runners navigation', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const runners = page.getByRole('heading', { name: 'Runners', level: 1, exact: true });
  await page.goto(`${core.origin}/runners`);
  await expect(runners).toBeVisible();
  await expect(page).toHaveURL(`${core.origin}/`);

  await page.goto(`${core.origin}/launch`);
  const newRunner = page.getByRole('dialog', { name: 'New runner', exact: true });
  await expect(newRunner).toBeVisible();
  await newRunner.getByRole('button', { name: 'Cancel' }).click();
  await expect(runners).toBeVisible();

  await workspace(page).getByRole('link', { name: /Setup/ }).click();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await workspace(page).getByRole('link', { name: 'Runners', exact: true }).click();
  await expect(runners).toBeVisible();
  await page.reload();
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('heading', { name: 'Setup', level: 1, exact: true })).toBeVisible();
});

test('keeps the settled Runners landing when a runner event reopens a Setup step', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  let runners = [{ id: 'fixture-runner', launch: true, role: 'main', state: 'running', health: 'healthy' }];
  await page.route(`${core.origin}${prefix}/models`, (route) =>
    route.fulfill({ json: { models: [{ id: 'fixture-model', state: 'present' }] } }));
  await page.route(`${core.origin}${prefix}/state/runners`, (route) =>
    route.fulfill({ json: { runners } }));
  await page.route(`${core.origin}${prefix}/runtime-installs`, (route) =>
    route.fulfill({ json: { candidates: [{ installed: true }] } }));
  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${core.origin}${prefix}/events/stream`) && response.ok());
  await page.goto(`${core.origin}/`);
  const heading = page.getByRole('heading', { name: 'Runners', level: 1, exact: true });
  await expect(heading).toBeVisible();
  const setup = workspace(page).getByRole('link', { name: /Setup/ });
  await expect(setup).toHaveCount(0);
  await events;

  runners = [];
  await registerRevision(page.request, core.origin);
  await expect(setup).toContainText('1');
  await expect(heading).toBeVisible();
  await expect(page).toHaveURL(`${core.origin}/`);
});

test('opens Setup when a step is incomplete and the runtime inventory fails', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  await page.route(`${core.origin}${prefix}/runtime-installs`, (route) => route.abort(), { times: 1 });
  await page.goto(`${core.origin}/`);
  await expect(page).toHaveURL(`${core.origin}/setup`);
  await expect(page.getByRole('heading', { name: 'Setup', level: 1, exact: true })).toBeVisible();
  const setup = workspace(page).getByRole('link', { name: /Setup/ });
  await expect(setup).toHaveCount(0);

  await page.getByRole('button', { name: 'Retry setup checks', exact: true }).click();
  await expect(setup).toContainText('3');
  await expect(page).toHaveURL(`${core.origin}/setup`);
});

test('opens every address after reload, including legacy redirects and the completed Setup landing', async ({ page, core }) => {
  test.setTimeout(60_000);
  await seedBrowserSession(page, core.origin, core.credentials);
  // Only setup inventory is simulated. Navigation and all other requests use the release.
  await page.route(`${core.origin}${prefix}/models`, (route) =>
    route.fulfill({ json: { models: [{ id: 'fixture-model', state: 'present' }] } }));
  await page.route(`${core.origin}${prefix}/state/runners`, (route) =>
    route.fulfill({ json: { runners: [{ id: 'fixture-runner', launch: true, role: 'main', state: 'running', health: 'healthy' }] } }));
  await page.route(`${core.origin}${prefix}/runtime-installs`, (route) =>
    route.fulfill({ json: { candidates: [{ installed: true }] } }));

  const destinations = [
    ['/', 'Runners'],
    ['/chat', 'Chat'],
    ['/tools/embeddings', 'Tools', 'Embeddings'],
    ['/tools/rerank', 'Tools', 'Rerank'],
    ['/tools/benchmark', 'Tools', 'Benchmark'],
    ['/settings/account', 'Settings', 'Account and API key'],
    ['/settings/storage', 'Settings', 'Storage'],
    ['/settings/appearance', 'Settings', 'Appearance'],
    ['/settings/maintenance', 'Settings', 'Maintenance'],
    ['/settings/about', 'Settings', 'About this machine'],
    ['/setup', 'Setup'],
  ];
  for (const [path, pageTitle, sectionTitle] of destinations) {
    await page.goto(`${core.origin}${path}`);
    const heading = page.getByRole('heading', { name: pageTitle, level: 1, exact: true });
    await expect(heading).toBeVisible();
    await page.reload();
    await expect(page).toHaveURL(`${core.origin}${path}`);
    await expect(heading).toBeVisible();
    if (pageTitle === 'Tools') {
      await expect(page.getByRole('tab', { name: sectionTitle, exact: true, selected: true })).toBeVisible();
    } else if (sectionTitle) {
      await expect(page.getByRole('heading', { name: sectionTitle, exact: true })).toBeVisible();
    }
    if (pageTitle === 'Setup') {
      await expect(page.getByRole('main').getByText('Done', { exact: true })).toHaveCount(3);
    } else if (pageTitle === 'Runners') {
      await expect(page.getByRole('main').getByRole('heading', { name: 'API routes' })).toBeVisible();
    } else if (pageTitle === 'Chat') {
      await expect(page.getByRole('main').getByRole('button', { name: 'New chat', exact: true })).toBeVisible();
    }
    await expect(workspace(page).getByRole('link', { name: /Setup/ })).toHaveCount(0);
  }

  for (const [path, destination] of [
    ['/tools', '/tools/embeddings'],
    ['/library', '/library/models'],
    ['/settings', '/settings/account'],
    ['/runners', '/'],
    ['/launch', '/'],
    ['/benchmarks', '/tools/benchmark'],
    ['/resources', '/library/models'],
    ['/system', '/settings/account'],
  ]) {
    await page.goto(`${core.origin}${path}`);
    await expect(page).toHaveURL(`${core.origin}${destination}`);
    if (path === '/launch') await expect(page.getByRole('dialog', { name: 'New runner' })).toBeVisible();
  }
});

test('replays recent events and refetches status only for a live event', async ({ page, core }) => {
  await seedBrowserSession(page, core.origin, core.credentials);
  const revision = await registerRevision(page.request, core.origin);
  expect(revision).toBeGreaterThan(0);

  const statusPath = `${core.origin}${prefix}/status`;
  const statePath = `${core.origin}${prefix}/state`;
  const eventsPath = `${core.origin}${prefix}/events/stream`;
  // An early WebSocket status frame can satisfy the initial HTTP query.
  await page.routeWebSocket(`ws://${new URL(core.origin).host}${prefix}/ws`, () => {});
  let statusRequests = 0;
  let eventRequests = 0;
  page.on('request', (request) => {
    if (request.url() === statusPath) statusRequests++;
    if (request.url().startsWith(eventsPath)) eventRequests++;
  });
  const initialStatus = page.waitForResponse((response) => response.url() === statusPath && response.ok());
  const initialState = page.waitForResponse((response) => response.url() === statePath && response.ok());
  const events = page.waitForResponse((response) =>
    response.url().startsWith(eventsPath) && response.status() === 200);
  await page.goto(`${core.origin}/chat`);
  await (await initialStatus).finished();
  const cursor = Number(new URL((await events).url()).searchParams.get('after'));
  const loadedState = await (await initialState).json() as { revision: number };
  expect(cursor).toBe(Math.max(0, loadedState.revision - 200));
  expect(loadedState.revision).toBeGreaterThanOrEqual(revision);
  await expect(connected(page)).toBeVisible();
  await page.getByRole('button', { name: /^Activity\b/ }).click();
  await expect(page.getByRole('button', { name: new RegExp(`runners:registry-set.*r${revision}\\b`) })).toBeVisible();
  expect(statusRequests).toBe(1);
  const before = statusRequests;

  const refreshedStatus = page.waitForRequest((request) => request.url() === statusPath);
  await registerRevision(page.request, core.origin);
  await refreshedStatus;
  // Give any duplicate event-triggered refetch time to arrive.
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(statusRequests - before).toBe(1);
  expect(eventRequests).toBe(1);
});

const skinTokens = [
  '--canvas', '--surface', '--raised', '--primary-text', '--secondary-text',
  '--accent', '--identity-start', '--identity-end', '--font-sans', '--font-display',
  '--font-mono', '--radius-control', '--radius-surface', '--glass-chrome-bg',
  '--glass-chrome-blur', '--glass-border', '--glass-highlight', '--glass-drop',
  '--ui-font', '--rail-width', '--topbar-height', '--nav-item-height',
];

async function readSkin(page: Page) {
  return page.locator('html').evaluate((node, tokens) => {
    const style = getComputedStyle(node);
    return tokens.map((token) => style.getPropertyValue(token).trim());
  }, skinTokens);
}

function readGateStyle(page: Page) {
  return signIn(page).evaluate((heading) => {
    const title = getComputedStyle(heading);
    const panel = getComputedStyle(heading.parentElement!);
    return {
      titleFont: title.fontFamily,
      titleSize: title.fontSize,
      background: panel.backgroundColor,
      border: panel.borderColor,
      radius: panel.borderRadius,
      shadow: panel.boxShadow,
    };
  });
}

async function capture(page: Page, info: TestInfo, name: string) {
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  await page.screenshot({ path: info.outputPath(name), animations: 'disabled' });
}

test('preserves the legacy skin and carries a real Svelte theme selection into React', async ({ page, core }, info) => {
  test.setTimeout(660_000);
  await core.restart('svelte');
  try {
    await page.goto(`${core.origin}/`);
    await expectVariant(page, 'svelte');
    await expect(signIn(page)).toBeVisible();
    const dark = await readSkin(page);
    expect(dark.every(Boolean), 'Svelte exposes all compared theme tokens').toBe(true);
    const darkGate = await readGateStyle(page);
    await capture(page, info, 'svelte-dark-sign-in.png');
    await seedBrowserSession(page, core.origin, core.credentials);
    await page.goto(`${core.origin}/setup`);
    await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Steps' })).toBeVisible();
    await capture(page, info, 'svelte-dark-frame.png');

    await page.getByRole('combobox', { name: 'Theme', exact: true }).selectOption('light');
    await page.getByRole('combobox', { name: 'Accent', exact: true }).selectOption('peony');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect(page.locator('html')).toHaveAttribute('data-accent', 'peony');
    const light = await readSkin(page);
    await capture(page, info, 'svelte-light-frame.png');
    await page.goto('about:blank');
    await page.context().clearCookies();
    await page.goto(`${core.origin}/setup`);
    await expect(signIn(page)).toBeVisible();
    const lightGate = await readGateStyle(page);
    await capture(page, info, 'svelte-light-sign-in.png');
    await page.goto('about:blank');
    await core.restart();

    await page.goto(`${core.origin}/`);
    await expectVariant(page, 'react');
    await expect(signIn(page)).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect(page.locator('html')).toHaveAttribute('data-accent', 'peony');
    expect(await readSkin(page)).toEqual(light);
    expect(await readGateStyle(page)).toEqual(lightGate);
    await capture(page, info, 'react-light-sign-in.png');
    await seedBrowserSession(page, core.origin, core.credentials);
    await page.goto(`${core.origin}/setup`);
    await expect(connected(page)).toBeVisible();
    await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
    await capture(page, info, 'react-light-frame.png');

    await page.evaluate(() => {
      localStorage.removeItem('g0litellama.shell.theme.v1');
      localStorage.removeItem('g0litellama.shell.accent.v1');
    });
    await page.goto('about:blank');
    await page.context().clearCookies();
    await page.goto(`${core.origin}/setup`);
    await expect(signIn(page)).toBeVisible();
    expect(await readSkin(page)).toEqual(dark);
    expect(await readGateStyle(page)).toEqual(darkGate);
    await capture(page, info, 'react-dark-sign-in.png');
    await seedBrowserSession(page, core.origin, core.credentials);
    await page.goto(`${core.origin}/setup`);
    await expect(connected(page)).toBeVisible();
    await expect(workspace(page).getByRole('link', { name: /Setup/ })).toContainText('3');
    await capture(page, info, 'react-dark-frame.png');
  } finally {
    await page.close();
  }
});
