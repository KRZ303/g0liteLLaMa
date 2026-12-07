import { expect, type Locator, type Page, type Response } from '@playwright/test';
import { CHAT_SETTINGS_SAVE_DELAY_MS, type ChatMessage, type ChatSession, type ChatState } from '../src/features/chat/chat';
import type { Runner } from '../src/lib/workspace';
import { prefix, seedBrowserSession, test as releaseTest } from './headless-core.fixture';

const llama: Runner = {
  id: 'fixture-chat-llama', runtime: 'llamacpp', role: 'main', backend: 'cpu', modelId: 'fixture-chat-model',
  launch: true, state: 'running', health: 'healthy', capabilities: { chat: 'true' },
};
const liteRT: Runner = { ...llama, id: 'fixture-chat-litert', runtime: 'litert' };
const completionPath = `${prefix}/runners/${llama.id}/chat/completions`;
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const rail = (page: Page) => page.getByRole('navigation', { name: 'Workspace', exact: true });
const tab = (page: Page, name: string) => page.getByRole('navigation', { name: 'Conversation tabs', exact: true })
  .getByRole('button', { name, exact: true });
const composer = (page: Page) => page.getByRole('textbox', { name: 'Message', exact: true });
const transcript = (page: Page) => page.getByRole('log', { name: 'Transcript', exact: true });
const runnerPicker = (page: Page) => page.locator('header').getByRole('combobox', { name: 'Runner', exact: true });
const runnerLabel = ({ id, state }: Runner) => `${id} · ${state}`;
const reasoningEffort = (page: Page) => page.getByRole('combobox', { name: 'Reasoning effort', exact: true });
const selectedOption = (picker: Locator, label: string) => picker.getByText(label, { exact: true });

async function selectOption(page: Page, picker: Locator, label: string) {
  await picker.press('Enter');
  await page.getByRole('option', { name: label, exact: true }).click();
}

type ChatFixture = {
  sessions: string;
  create(label: string, values?: Partial<ChatSession>): Promise<ChatSession>;
  read(id: string): Promise<ChatSession>;
  update(session: ChatSession, values: Partial<ChatSession>): Promise<ChatSession>;
};

const test = releaseTest.extend<{ chat: ChatFixture }>({
  chat: async ({ page, core }, use) => {
    await seedBrowserSession(page, core.origin, core.credentials);
    const sessions = `${core.origin}${prefix}/chat/sessions`;
    const ids = new Set<string>();
    const initial = await page.request.get(sessions);
    expect(initial.ok()).toBe(true);
    const previous = (await initial.json() as ChatState).activeSessionId;
    const createdByBrowser: Promise<void>[] = [];
    const trackBrowserCreate = (response: Response) => {
      if (response.url() === sessions && response.status() === 201 && response.request().method() === 'POST') {
        createdByBrowser.push(response.json().then(({ session }: { session: ChatSession }) => { ids.add(session.id); }));
      }
    };
    page.on('response', trackBrowserCreate);

    async function update(session: ChatSession, values: Partial<ChatSession>) {
      const response = await page.request.patch(`${sessions}/${session.id}`, {
        data: { ...values, expectedRevision: session.revision },
      });
      expect(response.status(), 'fixture session update').toBe(200);
      return (await response.json() as { session: ChatSession }).session;
    }
    try {
      await use({
        sessions,
        async create(label, values) {
          const response = await page.request.post(sessions, { data: { label } });
          expect(response.status(), 'fixture session create').toBe(201);
          const { session } = await response.json() as { session: ChatSession };
          ids.add(session.id);
          return values ? update(session, values) : session;
        },
        async read(id) {
          const response = await page.request.get(`${sessions}/${id}`);
          expect(response.status(), 'fixture session read').toBe(200);
          return await response.json() as ChatSession;
        },
        update,
      });
    } finally {
      await page.goto('about:blank');
      page.off('response', trackBrowserCreate);
      await Promise.all(createdByBrowser);
      for (const id of ids) {
        const address = `${sessions}/${id}`;
        const current = await page.request.get(address);
        if (current.status() === 404) continue;
        expect.soft(current.status(), 'read fixture session for cleanup').toBe(200);
        if (!current.ok()) continue;
        const { revision } = await current.json() as ChatSession;
        const deleted = await page.request.delete(address, { data: { expectedRevision: revision } });
        expect.soft(deleted.status(), 'remove fixture session').toBe(200);
      }
      if (previous) {
        const restored = await page.request.post(`${sessions}/${previous}/select`);
        expect.soft(restored.ok(), 'restore the earlier fixture selection').toBe(true);
      }
    }
  },
});

async function routeRunners(page: Page, origin: string, snapshot: () => { runners: Runner[]; routes: Record<string, string> }) {
  await page.route(`${origin}${prefix}/state/runners`, (route) => route.fulfill({ json: snapshot() }));
}

async function openChat(page: Page, origin: string) {
  const events = page.waitForResponse((response) =>
    response.url().startsWith(`${origin}${prefix}/events/stream?`) && response.ok());
  await page.goto(`${origin}/chat`);
  await events;
}

async function installChatStream(page: Page) {
  await page.addInitScript((path) => {
    const originalFetch = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const url = new URL(input instanceof Request ? input.url : String(input), location.href);
      const method = init?.method ?? (input instanceof Request ? input.method : 'GET');
      if (url.origin !== location.origin || url.pathname !== path || method !== 'POST') {
        return originalFetch(input, init);
      }
      const request = new Request(input, init);
      const signal = init?.signal ?? request.signal;
      const data = document.documentElement.dataset;
      data.fixtureChatRequests = String(Number(data.fixtureChatRequests ?? 0) + 1);
      data.fixtureChatRequest = JSON.stringify(await request.json());
      const encoder = new TextEncoder();
      let disconnect = () => {};
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          const receive = (event: Event) => {
            const { content, reasoning, done } = (event as CustomEvent<{ content: string; reasoning?: string; done: boolean }>).detail;
            controller.enqueue(encoder.encode(`data: ${JSON.stringify({ choices: [{ delta: { content, reasoning_content: reasoning } }] })}\n\n`));
            if (done) {
              controller.enqueue(encoder.encode('data: [DONE]\n\n'));
              disconnect();
              controller.close();
            }
          };
          const abort = () => {
            data.fixtureChatAborted = 'true';
            disconnect();
            controller.error(signal.reason);
          };
          disconnect = () => {
            document.removeEventListener('fixture-chat-chunk', receive);
            signal.removeEventListener('abort', abort);
          };
          document.addEventListener('fixture-chat-chunk', receive);
          signal.addEventListener('abort', abort, { once: true });
          data.fixtureChatReady = data.fixtureChatRequests;
        },
        cancel() { disconnect(); },
      });
      return new Response(body, { headers: { 'Content-Type': 'text/event-stream' } });
    };
  }, completionPath);
}

async function chunk(page: Page, content: string, done = false, reasoning?: string) {
  await page.evaluate((detail) => document.dispatchEvent(new CustomEvent('fixture-chat-chunk', { detail })), { content, done, reasoning });
}

function streamedSession(chat: ChatFixture, label: string) {
  return chat.create(label, { runnerId: llama.id, stream: true, targetRole: 'main' });
}

async function capture(page: Page, name: string) {
  if (process.env.G0LITELLAMA_E2E_CAPTURE_CHAT === '1') {
    await page.screenshot({ path: test.info().outputPath(name), animations: 'disabled' });
  }
}

test('streams and saves without reloading its own sessions, even after leaving Chat', async ({ page, core, chat }) => {
  const first = await streamedSession(chat, 'Fixture streaming chat');
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await installChatStream(page);
  let listReads = 0;
  page.on('request', (request) => {
    if (request.url() === chat.sessions && request.method() === 'GET') listReads += 1;
  });
  await openChat(page, core.origin);
  await expect(tab(page, first.label)).toHaveAttribute('aria-current', 'page');
  await expect(selectedOption(runnerPicker(page), runnerLabel(llama))).toBeVisible();

  const message = composer(page);
  await message.fill('first line');
  await message.press('Shift+Enter');
  await message.pressSequentially('second line');
  await expect(message).toHaveValue('first line\nsecond line');
  const sessionAddress = `${chat.sessions}/${first.id}`;
  const started = page.waitForResponse((response) => {
    if (response.url() !== sessionAddress || response.request().method() !== 'PATCH') return false;
    return (response.request().postDataJSON() as { messages?: ChatMessage[] }).messages?.at(-1)?.status === 'partial';
  });
  await message.press('Enter');
  expect((await started).status(), 'save the initial streaming turn through the core').toBe(200);
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '1');
  const request = JSON.parse((await page.locator('html').getAttribute('data-fixture-chat-request'))!) as {
    stream: boolean; messages: ChatMessage[];
  };
  expect(request).toMatchObject({
    stream: true, messages: [{ role: 'user', content: 'first line\nsecond line' }],
  });
  await chunk(page, 'Fixture reply', false, 'Fixture reasoning');
  await expect(transcript(page)).toContainText('Fixture reply');
  await expect.poll(async () => (await chat.read(first.id)).messages.at(-1)).toMatchObject({
    role: 'assistant', content: 'Fixture reply', status: 'partial',
  });

  await rail(page).getByRole('link', { name: 'Runners', exact: true }).click();
  await expect(page).toHaveURL(`${core.origin}/`);
  const finished = page.waitForResponse((response) => {
    if (response.url() !== sessionAddress || response.request().method() !== 'PATCH' || !response.ok()) return false;
    return (response.request().postDataJSON() as { messages?: ChatMessage[] }).messages?.at(-1)?.status === 'final';
  });
  await chunk(page, ' completed off-page.', true);
  const { revision } = await (await finished).json() as { revision: number };
  await expect.poll(async () => (await chat.read(first.id)).messages.at(-1)).toMatchObject({
    role: 'assistant', content: 'Fixture reply completed off-page.', status: 'final',
  });
  await rail(page).getByRole('link', { name: 'Chat', exact: true }).click();
  await expect(transcript(page)).toContainText('Fixture reply completed off-page.');
  const thinking = transcript(page).getByRole('button', { name: 'Thinking · Reasoning details', exact: true });
  const reasoning = transcript(page).getByText('Fixture reasoning', { exact: true });
  await expect(thinking.locator('svg')).toBeVisible();
  await expect(thinking).toHaveAttribute('aria-expanded', 'false');
  await expect(reasoning).toBeHidden();
  await transcript(page).focus();
  await page.keyboard.press('Tab');
  await expect(thinking).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(thinking).toHaveAttribute('aria-expanded', 'true');
  await expect(reasoning).toBeVisible();
  await capture(page, 'react-chat-reply.png');
  await page.keyboard.press('Space');
  await expect(thinking).toHaveAttribute('aria-expanded', 'false');
  await expect(reasoning).toBeHidden();
  const activity = page.getByRole('button', { name: /^Activity\b/ });
  await activity.click();
  await expect(page.getByRole('button', { name: new RegExp(`chat:update-session.*r${revision}\\b`) })).toBeVisible();
  expect(listReads).toBe(1);

  await page.reload();
  await expect(tab(page, first.label)).toHaveAttribute('aria-current', 'page');
  await expect(transcript(page)).toContainText('Fixture reply completed off-page.');
  await button(page, 'Clear').click();
  const confirm = page.getByRole('dialog', { name: 'Clear transcript?', exact: true });
  await expect(confirm).toBeVisible();
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(transcript(page)).toContainText('Fixture reply completed off-page.');
  expect((await chat.read(first.id)).messages).toHaveLength(2);
});

test('keeps local tab selection and disables Send while another conversation generates', async ({ page, browser, core, chat }) => {
  const second = await streamedSession(chat, 'Fixture other chat');
  const first = await streamedSession(chat, 'Fixture active chat');
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await installChatStream(page);
  await openChat(page, core.origin);
  await expect(tab(page, first.label)).toHaveAttribute('aria-current', 'page');
  await composer(page).fill('first conversation prompt');
  await button(page, 'Send').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '1');
  await chunk(page, 'Fixture in-flight reply');
  await expect(transcript(page)).toContainText('Fixture in-flight reply');

  const selected = page.waitForResponse((response) => response.url() === `${chat.sessions}/${second.id}/select`);
  await tab(page, second.label).click();
  const selectedResponse = await selected;
  expect(selectedResponse.ok()).toBe(true);
  expect(selectedResponse.request().postData()).toBeNull();
  await expect(tab(page, second.label)).toHaveAttribute('aria-current', 'page');
  await composer(page).fill('second conversation prompt');
  await expect(button(page, 'Send')).toBeDisabled();
  await expect(button(page, 'Abort')).toHaveCount(0);
  await expect(page.getByText(/another (chat|session|conversation)/i)).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-requests', '1');

  const remote = await browser.newContext({ viewport: { width: 1920, height: 1080 } });
  try {
    const remotePage = await remote.newPage();
    await seedBrowserSession(remotePage, core.origin, core.credentials);
    await routeRunners(remotePage, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
    await openChat(remotePage, core.origin);
    await expect(tab(remotePage, second.label)).toHaveAttribute('aria-current', 'page');
    const invalidated = page.waitForResponse((response) =>
      response.url() === chat.sessions && response.request().method() === 'GET' && response.ok());
    await tab(remotePage, first.label).click();
    await expect(tab(remotePage, first.label)).toHaveAttribute('aria-current', 'page');
    await invalidated;
    await expect(tab(page, second.label)).toHaveAttribute('aria-current', 'page');
    await expect(composer(page)).toHaveValue('second conversation prompt');
  } finally {
    await remote.close();
  }

  await chunk(page, ' kept streaming.', true);
  await expect.poll(async () => (await chat.read(first.id)).messages.at(-1)).toMatchObject({
    content: 'Fixture in-flight reply kept streaming.', status: 'final',
  });
  await expect(button(page, 'Send')).toBeEnabled();

  await tab(page, first.label).click();
  await expect(transcript(page)).toContainText('Fixture in-flight reply kept streaming.');
  await composer(page).fill('abort this reply');
  await button(page, 'Send').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '2');
  await chunk(page, 'Fixture interrupted output');
  await expect(transcript(page)).toContainText('Fixture interrupted output');
  await button(page, 'Abort').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-aborted', 'true');
  await expect(transcript(page)).toContainText(/interrupted/i);
  await expect(transcript(page)).toContainText('Excluded from model context');
  await expect.poll(async () => (await chat.read(first.id)).messages.at(-1)).toMatchObject({
    content: 'Fixture interrupted output', status: 'interrupted',
  });

  await composer(page).fill('follow-up after interruption');
  await button(page, 'Send').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '3');
  const request = JSON.parse((await page.locator('html').getAttribute('data-fixture-chat-request'))!) as { messages: ChatMessage[] };
  expect(request.messages.map(({ content }) => content)).not.toContain('Fixture interrupted output');
  await chunk(page, 'Fixture follow-up output', true);
  await expect(transcript(page)).toContainText('Fixture follow-up output');
  await expect.poll(async () => (await chat.read(first.id)).messages.at(-1)?.status).toBe('final');
});

test('starts the chosen runner from Chat and returns there from New runner', async ({ page, core, chat }) => {
  const session = await streamedSession(chat, 'Fixture stopped runner chat');
  const pending = { ...llama, state: 'stopped', health: 'unknown' };
  let runner: Runner = pending;
  let taskCreated = false;
  const taskId = 'fixture-chat-start';
  const startAddress = `${core.origin}${prefix}/runners/${llama.id}/start`;
  const commitTask = async (type: string, payload: Record<string, unknown>) => {
    const response = await page.request.post(`${core.origin}${prefix}/actions`, {
      data: { type, source: 'api', payload: { taskId, ...payload } },
    });
    expect(response.ok(), type).toBe(true);
    return await response.json() as { actionId: string; revision: number };
  };
  await routeRunners(page, core.origin, () => ({ runners: [runner], routes: { main: llama.id } }));
  await page.route(startAddress, async (route) => {
    const accepted = await commitTask('task:create', { kind: 'runnerStart', statePath: `runners.${llama.id}.start`, status: 'running' });
    taskCreated = true;
    await commitTask('task:progress', { progress: { percent: 42, message: 'Waiting for fixture runner' } });
    await route.fulfill({ json: { ...accepted, taskId } });
  });
  try {
    await openChat(page, core.origin);
    await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');
    await expect(selectedOption(runnerPicker(page), runnerLabel(pending))).toBeVisible();
    const banner = page.getByRole('region', { name: 'Runner availability', exact: true });
    await expect(banner.getByRole('status')).toContainText(/stopped/i);
    await expect(rail(page).getByRole('link', { name: 'Runners', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Open Runners', exact: true })).toHaveCount(0);

    await banner.getByRole('button', { name: 'Launch another', exact: true }).click();
    const panel = page.getByRole('region', { name: 'New runner', exact: true });
    await expect(panel).toBeVisible();
    await expect(page).toHaveURL(`${core.origin}/runners/new`);
    await expect(selectedOption(panel.getByRole('combobox', { name: 'Role', exact: true }), 'Main')).toBeVisible();
    await panel.getByRole('button', { name: 'Back', exact: true }).click();
    await expect(panel).toBeHidden();
    await expect(page).toHaveURL(`${core.origin}/chat`);

    const accepted = page.waitForResponse((response) => response.url() === startAddress && response.request().method() === 'POST');
    await banner.getByRole('button', { name: 'Start', exact: true }).click();
    expect((await accepted).ok()).toBe(true);
    const progress = banner.getByRole('progressbar', { name: 'Task progress', exact: true });
    await expect(progress).toHaveAttribute('value', '42');
    await expect(page.getByText(/Waiting for fixture runner/).first()).toBeVisible();
    await capture(page, 'react-chat-starting-runner.png');
    runner = llama;
    await commitTask('task:complete', { summary: 'Fixture runner ready' });
    taskCreated = false;
    await expect(banner).toBeHidden();
    await expect(selectedOption(runnerPicker(page), runnerLabel(llama))).toBeVisible();
    await composer(page).fill('ready to send');
    await expect(button(page, 'Send')).toBeEnabled();
  } finally {
    if (taskCreated) {
      const response = await page.request.post(`${core.origin}${prefix}/tasks/${taskId}/cancel`);
      expect.soft(response.ok(), 'cancel the fixture start task').toBe(true);
    }
  }
});

test('keeps a draft after a real revision conflict and preserves messages on rename failure', async ({ page, core, chat }) => {
  const next = await chat.create('Fixture next chat', { runnerId: llama.id });
  const messages = Array.from({ length: 502 }, (_, index) => ({
    role: 'user', content: `Fixture transcript entry ${String(index).padStart(3, '0')}`, status: 'final' as const,
  }));
  const first = await chat.create('Fixture revision chat', { runnerId: llama.id, messages });
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  const address = `${chat.sessions}/${first.id}`;
  let triggerConflict = true;
  let failList = false;
  await page.route(chat.sessions, (route) => failList && route.request().method() === 'GET'
    ? route.fulfill({ status: 503, json: { code: 'unavailable', error: 'Fixture session list unavailable.' } })
    : route.continue());
  await page.route(address, async (route) => {
    const request = route.request();
    if (request.method() !== 'PATCH') return route.continue();
    const body = request.postDataJSON() as { draft?: string; label?: string };
    if (body.label === 'Fixture rejected label') {
      return route.fulfill({ status: 422, json: { code: 'invalid_label', error: 'The fixture rejected this name.' } });
    }
    if (triggerConflict && body.draft === 'unsent revision draft') {
      triggerConflict = false;
      await chat.update(await chat.read(first.id), { systemPrompt: 'Fixture change from another client.' });
    }
    await route.continue();
  });
  await openChat(page, core.origin);
  await expect(tab(page, first.label)).toHaveAttribute('aria-current', 'page');
  await expect(transcript(page).getByText('Fixture transcript entry 001', { exact: true })).toHaveCount(0);
  await expect(transcript(page).getByText('Fixture transcript entry 002', { exact: true })).toHaveCount(1);
  await expect(transcript(page).getByText('Fixture transcript entry 501', { exact: true })).toBeVisible();
  await expect(page.getByText(/500.*502|2 earlier/i).first()).toBeVisible();

  const conflict = page.waitForResponse((response) =>
    response.url() === address && response.request().method() === 'PATCH' && response.status() === 409);
  await composer(page).fill('unsent revision draft');
  await conflict;
  await expect(composer(page)).toHaveValue('unsent revision draft');
  await expect.poll(() => chat.read(first.id)).toMatchObject({
    draft: 'unsent revision draft', systemPrompt: 'Fixture change from another client.',
  });

  await button(page, `Rename ${first.label}`).click();
  const rename = page.getByRole('dialog', { name: 'Rename chat', exact: true });
  const label = rename.getByRole('textbox', { name: 'Session label', exact: true });
  await label.fill('Fixture rejected label');
  await rename.getByRole('button', { name: 'Save name', exact: true }).click();
  await expect(rename.getByRole('alert')).toContainText('The fixture rejected this name.');
  await expect(label).toHaveValue('Fixture rejected label');
  await expect((await chat.read(first.id)).messages).toHaveLength(502);
  await label.fill('Fixture accepted label');
  await rename.getByRole('button', { name: 'Save name', exact: true }).click();
  await expect(rename).toBeHidden();
  await expect(tab(page, 'Fixture accepted label')).toHaveAttribute('aria-current', 'page');

  failList = true;
  await chat.update(await chat.read(first.id), { systemPrompt: 'Fixture recovery reminder.' });
  await expect(page.getByRole('alert').filter({ hasText: 'Fixture session list unavailable.' })).toBeVisible();
  await expect(tab(page, 'Fixture accepted label')).toHaveAttribute('aria-current', 'page');
  expect(await composer(page).inputValue()).toBe('unsent revision draft');
  failList = false;
  await button(page, 'Retry').click();
  await expect(page.getByLabel('System prompt', { exact: true })).toHaveValue('Fixture recovery reminder.');

  await button(page, 'Clear').click();
  await page.getByRole('dialog', { name: 'Clear transcript?', exact: true })
    .getByRole('button', { name: 'Clear', exact: true }).click();
  await expect(transcript(page).getByText('Fixture transcript entry 501', { exact: true })).toHaveCount(0);
  await expect(composer(page)).toBeFocused();
  expect((await chat.read(first.id)).messages ?? []).toHaveLength(0);

  await button(page, 'Close Fixture accepted label').click();
  const close = page.getByRole('dialog', { name: 'Close Fixture accepted label?', exact: true });
  await close.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(tab(page, 'Fixture accepted label')).toBeVisible();
  await button(page, 'Close Fixture accepted label').click();
  await close.getByRole('button', { name: 'Close chat', exact: true }).click();
  await expect(tab(page, 'Fixture accepted label')).toHaveCount(0);
  await expect(tab(page, next.label)).toHaveAttribute('aria-current', 'page');
  await expect(composer(page)).toBeFocused();
  expect((await page.request.get(address)).status()).toBe(404);
});

test('focuses New chat after closing the last session', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture last chat');
  await routeRunners(page, core.origin, () => ({ runners: [], routes: {} }));
  await page.route(chat.sessions, async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    const response = await route.fetch();
    const current = await response.json() as ChatState;
    // The worker can retain a blank legacy session from an earlier test's cleanup.
    const last = current.sessions[session.id];
    return route.fulfill({ response, json: { ...current, sessions: last ? { [session.id]: last } : {} } });
  });
  await openChat(page, core.origin);
  await button(page, `Close ${session.label}`).click();
  await page.getByRole('dialog', { name: `Close ${session.label}?`, exact: true })
    .getByRole('button', { name: 'Close chat', exact: true }).click();
  await expect(button(page, 'New chat')).toBeFocused();
});

test('preserves the keyboard focus treatment on the Message field', async ({ page, core, chat }) => {
  await chat.create('Fixture keyboard focus', { runnerId: llama.id });
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await openChat(page, core.origin);
  await transcript(page).focus();
  await page.keyboard.press('Tab');
  const message = composer(page);
  await expect(message).toBeFocused();
  await expect(message).toHaveCSS('border-top-color', 'rgb(255, 255, 255)');
  await expect(message).toHaveCSS('outline-width', '1px');
  await expect(message).toHaveCSS('outline-style', 'solid');
  if (process.env.G0LITELLAMA_E2E_CAPTURE_CHAT === '1') {
    await page.locator('form').filter({ has: message }).screenshot({ path: test.info().outputPath('focused-message.png'), animations: 'disabled' });
  }
});

test('preserves a saved rename when a stale peer-triggered session list finishes later', async ({ page, core, chat }) => {
  const peer = await chat.create('Fixture peer original');
  const selected = await chat.create('Fixture local original');
  let holdNextRead = false;
  let held: ChatState | undefined;
  let release = () => {};
  const releaseOldList = new Promise<void>((resolve) => { release = resolve; });
  await page.route(chat.sessions, async (route) => {
    if (route.request().method() !== 'GET' || !holdNextRead) return route.continue();
    holdNextRead = false;
    const response = await route.fetch();
    held = await response.json() as ChatState;
    await releaseOldList;
    try {
      await route.fulfill({ response });
    } catch (error) {
      if (!route.request().failure()) throw error;
    }
  });
  try {
    await openChat(page, core.origin);
    await expect(tab(page, selected.label)).toHaveAttribute('aria-current', 'page');
    holdNextRead = true;
    await chat.update(peer, { label: 'Fixture peer renamed' });
    await expect.poll(() => held?.sessions[peer.id]?.label).toBe('Fixture peer renamed');
    expect(held?.sessions[selected.id]?.label).toBe(selected.label);

    await button(page, `Rename ${selected.label}`).click();
    const dialog = page.getByRole('dialog', { name: 'Rename chat', exact: true });
    await dialog.getByRole('textbox', { name: 'Session label', exact: true }).fill('Fixture local saved');
    await dialog.getByRole('button', { name: 'Save name', exact: true }).click();
    await expect(tab(page, 'Fixture local saved')).toHaveAttribute('aria-current', 'page');
    expect((await chat.read(selected.id)).label).toBe('Fixture local saved');
    release();
    await expect(tab(page, 'Fixture peer renamed')).toBeVisible();
    await expect(tab(page, 'Fixture local saved')).toHaveAttribute('aria-current', 'page');
    await expect(tab(page, selected.label)).toHaveCount(0);
  } finally {
    release();
  }
});

test('keeps Activity events flowing while a chat save response is pending', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture delayed chat acknowledgement');
  const address = `${chat.sessions}/${session.id}`;
  let committed = false;
  let acknowledged = false;
  let release = () => {};
  const releaseResponse = new Promise<void>((resolve) => { release = resolve; });
  await page.route(address, async (route) => {
    if (route.request().method() !== 'PATCH' || committed) return route.continue();
    const response = await route.fetch();
    expect(response.status()).toBe(200);
    committed = true;
    await releaseResponse;
    await route.fulfill({ response });
  });
  page.on('response', (response) => {
    if (response.url() === address && response.request().method() === 'PATCH') acknowledged = true;
  });
  try {
    await openChat(page, core.origin);
    await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');
    await composer(page).fill('Fixture draft with delayed response');
    await expect.poll(() => committed).toBe(true);
    expect((await chat.read(session.id)).draft).toBe('Fixture draft with delayed response');

    const event = await page.request.post(`${core.origin}${prefix}/actions`, {
      data: {
        type: 'task:create', source: 'api', payload: {
          taskId: 'fixture-chat-ack-independent-task', kind: 'runnerStart',
          statePath: 'runners.fixture-chat-ack.start', status: 'completed',
        },
      },
    });
    expect(event.ok()).toBe(true);
    const { revision } = await event.json() as { revision: number };
    await page.getByRole('button', { name: /^Activity\b/ }).click();
    await expect(page.getByRole('button', { name: new RegExp(`task:create.*r${revision}\\b`) })).toBeVisible();
    expect(acknowledged).toBe(false);
    release();
    await expect.poll(() => acknowledged).toBe(true);
  } finally {
    release();
  }
});

test('does not resurrect a transcript that a peer cleared during generation', async ({ page, core, chat }) => {
  const session = await streamedSession(chat, 'Fixture peer clear during generation');
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await installChatStream(page);
  await openChat(page, core.origin);
  await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');
  await composer(page).fill('Fixture prompt before peer clear');
  await button(page, 'Send').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '1');
  await chunk(page, 'Fixture partial before peer clear');
  await expect.poll(async () => (await chat.read(session.id)).messages.at(-1)).toMatchObject({
    content: 'Fixture partial before peer clear', status: 'partial',
  });

  const listRead = page.waitForResponse((response) =>
    response.ok() && response.url() === chat.sessions && response.request().method() === 'GET');
  const current = await chat.read(session.id);
  const cleared = await page.request.patch(`${chat.sessions}/${session.id}`, {
    data: { expectedRevision: current.revision, messages: [], draft: '', thinkingText: '', busy: false, status: 'idle', assistantIndex: -1 },
  });
  expect(cleared.status()).toBe(200);
  await listRead;
  await chunk(page, ' and a late network delta.', true);
  await expect(button(page, 'Abort')).toHaveCount(0);
  await expect(transcript(page)).not.toContainText(/Fixture (prompt|partial)|late network delta/);
  expect((await chat.read(session.id)).messages ?? []).toHaveLength(0);
});

for (const resolution of ['retry save', 'peer clear'] as const) {
  test(`retains an unsaved reply until ${resolution}`, async ({ page, core, chat }) => {
    const session = await streamedSession(chat, `Fixture failed final save: ${resolution}`);
    const path = `${chat.sessions}/${session.id}`;
    await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
    await installChatStream(page);
    let finalAttempts = 0;
    await page.route(path, (route) => {
      if (route.request().method() === 'PATCH') {
        const { messages } = route.request().postDataJSON() as { messages?: ChatMessage[] };
        if (messages?.at(-1)?.role === 'assistant' && messages.at(-1)?.status === 'final' && ++finalAttempts === 1) {
          return route.fulfill({ status: 503, json: { error: 'Fixture could not save the final reply.' } });
        }
      }
      return route.continue();
    });
    await openChat(page, core.origin);
    await composer(page).fill('Fixture prompt');
    await button(page, 'Send').click();
    await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '1');
    await chunk(page, 'Fixture unsaved answer', true);
    await expect(page.getByRole('alert').filter({ hasText: 'Fixture could not save the final reply.' })).toBeVisible();
    await expect(transcript(page)).toContainText('Fixture unsaved answer');
    expect((await chat.read(session.id)).messages.at(-1)?.status).toBe('partial');
    await composer(page).fill('Do not send while unsaved');
    await expect(button(page, 'Send')).toBeDisabled();
    await expect.poll(async () => (await chat.read(session.id)).draft).toBe('Do not send while unsaved');
    await expect(composer(page)).toHaveValue('Do not send while unsaved');

    if (resolution === 'retry save') {
      await button(page, 'Retry save').click();
      await expect(button(page, 'Retry save')).toHaveCount(0);
      expect((await chat.read(session.id)).messages.at(-1)).toMatchObject({ content: 'Fixture unsaved answer', status: 'final' });
      await expect(button(page, 'Send')).toBeEnabled();
      expect(finalAttempts).toBe(2);
    } else {
      await rail(page).getByRole('link', { name: 'Runners', exact: true }).click();
      await expect(page).toHaveURL(`${core.origin}/`);
      const current = await chat.read(session.id);
      const refreshed = page.waitForResponse((response) =>
        response.url() === chat.sessions && response.request().method() === 'GET' && response.ok());
      const cleared = await page.request.patch(path, {
        data: { expectedRevision: current.revision, messages: [], draft: '', thinkingText: '', busy: false, status: 'idle', assistantIndex: -1 },
      });
      expect(cleared.status()).toBe(200);
      await refreshed;
      await expect(page.getByText('Chat discarded the unsaved reply because the server transcript changed.')).toBeVisible();
      await rail(page).getByRole('link', { name: 'Chat', exact: true }).click();
      await expect(button(page, 'Retry save')).toHaveCount(0);
      await expect(transcript(page)).not.toContainText('Fixture unsaved answer');
      expect((await chat.read(session.id)).messages ?? []).toHaveLength(0);
      expect(finalAttempts).toBe(1);
    }
  });
}

test('reports five failed progress saves in one toast and dismisses it on recovery', async ({ page, core, chat }) => {
  const session = await streamedSession(chat, 'Fixture failed progress saves');
  const path = `${chat.sessions}/${session.id}`;
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await installChatStream(page);
  let failProgress = true;
  await page.route(path, (route) => {
    if (route.request().method() === 'PATCH') {
      const { messages } = route.request().postDataJSON() as { messages?: ChatMessage[] };
      if (failProgress && messages?.at(-1)?.status === 'partial' && messages.at(-1)?.content) {
        return route.fulfill({ status: 503, json: { error: 'Fixture progress save failed.' } });
      }
    }
    return route.continue();
  });
  await openChat(page, core.origin);
  await composer(page).fill('Fixture progress prompt');
  await button(page, 'Send').click();
  await expect(page.locator('html')).toHaveAttribute('data-fixture-chat-ready', '1');
  for (let count = 0; count < 5; count += 1) {
    const failure = page.waitForResponse((response) => response.url() === path && response.status() === 503);
    await chunk(page, ` part ${count}`);
    await failure;
  }
  const failureToast = page.getByText('Chat could not save streaming progress.', { exact: true });
  await expect(failureToast).toHaveCount(1);
  failProgress = false;
  await chunk(page, ' recovered');
  await expect.poll(async () => (await chat.read(session.id)).messages.at(-1)).toMatchObject({ content: / recovered$/, status: 'partial' });
  await expect(failureToast).toHaveCount(0);
  await chunk(page, ' done.', true);
  await expect.poll(async () => (await chat.read(session.id)).messages.at(-1)).toMatchObject({
    content: ' part 0 part 1 part 2 part 3 part 4 recovered done.', status: 'final',
  });
});

test('waits for its own draft save and locks the confirmation until Clear finishes', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture Clear after own save', {
    messages: [{ role: 'user', content: 'Fixture message to clear', status: 'final' }],
  });
  const path = `${chat.sessions}/${session.id}`;
  let entered = () => {};
  let release = () => {};
  const clearStarted = new Promise<void>((resolve) => { entered = resolve; });
  const hold = new Promise<void>((resolve) => { release = resolve; });
  let clears = 0;
  await page.route(path, async (route) => {
    if (route.request().method() === 'PATCH') {
      const { messages } = route.request().postDataJSON() as { messages?: ChatMessage[] };
      if (messages?.length === 0) {
        clears += 1;
        entered();
        await hold;
      }
    }
    await route.continue();
  });
  await openChat(page, core.origin);
  await composer(page).fill('Fixture own draft');
  await button(page, 'Clear').click();
  const dialog = page.getByRole('dialog', { name: 'Clear transcript?', exact: true });
  await expect(dialog).toBeVisible();
  expect((await chat.read(session.id)).draft).toBe('Fixture own draft');

  const result = page.waitForResponse((response) => response.url() === path && response.request().method() === 'PATCH');
  const confirm = dialog.getByRole('button', { name: 'Clear', exact: true });
  try {
    await confirm.click();
    await clearStarted;
    await expect(confirm).toBeDisabled();
    await expect(dialog.getByRole('button', { name: 'Cancel', exact: true })).toBeDisabled();
    await page.keyboard.press('Escape');
    await page.mouse.click(10, 10);
    await expect(dialog).toBeVisible();
    expect(clears).toBe(1);
  } finally {
    release();
  }
  expect((await result).status()).toBe(200);
  await expect(dialog).toBeHidden();
  expect((await chat.read(session.id)).messages ?? []).toHaveLength(0);
});

test('keeps the Chat composer visible with Activity open at both landscape sizes', async ({ page, core, chat }) => {
  await chat.create('Fixture Activity layout');
  await routeRunners(page, core.origin, () => ({ runners: [llama], routes: { main: llama.id } }));
  await openChat(page, core.origin);
  await page.getByRole('button', { name: /^Activity\b/ }).click();
  const panel = page.getByRole('region', { name: 'Activity', exact: true });
  await expect(panel).toBeVisible();
  const resize = panel.getByRole('separator', { name: 'Resize Activity panel' });
  for (let step = 0; step < 12; step++) await resize.press('ArrowUp');
  await expect(resize).toHaveAttribute('aria-valuenow', (await resize.getAttribute('aria-valuemax'))!);
  for (const viewport of [{ width: 1920, height: 1080 }, { width: 1512, height: 982 }]) {
    await page.setViewportSize(viewport);
    await expect(composer(page)).toBeInViewport({ ratio: 1 });
    await expect(button(page, 'Send')).toBeInViewport({ ratio: 1 });
  }
});

test('offers New chat in the empty workspace and specific launch words when Main is missing', async ({ page, core, chat }) => {
  await routeRunners(page, core.origin, () => ({ runners: [], routes: {} }));
  await page.route(chat.sessions, (route) => route.request().method() === 'GET'
    ? route.fulfill({ json: { version: 1, activeSessionId: '', sessions: {} } }) : route.continue());
  await openChat(page, core.origin);
  const workspace = page.getByRole('region', { name: 'Chat workspace', exact: true });
  await expect(workspace.getByText('Create a chat to start a conversation.', { exact: true })).toBeVisible();
  await expect(workspace.getByRole('navigation', { name: 'Conversation tabs' })).toHaveCount(0);
  await workspace.getByRole('button', { name: 'New chat', exact: true }).click();
  await expect(workspace.getByRole('button', { name: 'Launch a runner', exact: true })).toBeVisible();
  await expect(workspace.getByText('unselected', { exact: true })).toHaveCount(0);
  await expect(workspace.getByText(/Showing \d+ of \d+/)).toHaveCount(0);
});

test('assigns the usable Main route to an existing session with no runner', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture session without a runner');
  const implicit = { ...llama, id: 'fixture-implicit-main', implicit: true, health: 'degraded' };
  await routeRunners(page, core.origin, () => ({ runners: [llama, liteRT, implicit], routes: { main: llama.id } }));
  await openChat(page, core.origin);
  await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');
  await expect(selectedOption(runnerPicker(page), runnerLabel(llama))).toBeVisible();
  await runnerPicker(page).press('Enter');
  await expect(page.getByRole('option', { name: runnerLabel(llama), exact: true })).toBeVisible();
  await expect(page.getByRole('option', { name: 'Choose runner', exact: true })).toBeDisabled();
  await expect(page.getByRole('option', { name: /fixture-implicit-main/ })).toHaveCount(0);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Escape');
  await expect(selectedOption(runnerPicker(page), runnerLabel(llama))).toBeVisible();
  await expect.poll(async () => (await chat.read(session.id)).runnerId).toBe(llama.id);
  const patches: string[] = [];
  page.on('request', (request) => {
    if (request.url() === `${chat.sessions}/${session.id}` && request.method() === 'PATCH') {
      patches.push(request.postDataJSON().runnerId);
    }
  });
  await selectOption(page, runnerPicker(page), runnerLabel(liteRT));
  await expect.poll(async () => (await chat.read(session.id)).runnerId).toBe(liteRT.id);
  expect(patches).toEqual([liteRT.id]);
});

test('keeps a peer runner choice when automatic Main assignment conflicts', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture session with concurrent runner assignment');
  const path = `${chat.sessions}/${session.id}`;
  await routeRunners(page, core.origin, () => ({ runners: [llama, liteRT], routes: { main: llama.id } }));
  let defaults = 0;
  await page.route(path, async (route) => {
    if (route.request().method() === 'PATCH' && route.request().postDataJSON()?.runnerId === llama.id && ++defaults === 1) {
      await chat.update(await chat.read(session.id), { runnerId: liteRT.id, targetRole: 'main' });
    }
    await route.continue();
  });
  const conflict = page.waitForResponse((response) => response.url() === path && response.status() === 409);
  await openChat(page, core.origin);
  await conflict;
  await expect(selectedOption(runnerPicker(page), runnerLabel(liteRT))).toBeVisible();
  expect((await chat.read(session.id)).runnerId).toBe(liteRT.id);
  expect(defaults).toBe(1);
});

test('asks again before clearing or closing a conversation that another client edited', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture destructive conflict', {
    messages: [{ role: 'user', content: 'Fixture original message', status: 'final' }],
  });
  const address = `${chat.sessions}/${session.id}`;
  const interrupted = new Set<string>();
  await page.route(address, async (route) => {
    const method = route.request().method();
    if ((method === 'PATCH' || method === 'DELETE') && !interrupted.has(method)) {
      interrupted.add(method);
      const current = await chat.read(session.id);
      await chat.update(current, {
        messages: [...(current.messages ?? []), { role: 'user', content: `Fixture peer ${method} message`, status: 'final' }],
      });
    }
    await route.continue();
  });
  await openChat(page, core.origin);
  await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');

  for (const { trigger, title, action, method } of [
    { trigger: 'Clear', title: 'Clear transcript?', action: 'Clear', method: 'PATCH' },
    { trigger: `Close ${session.label}`, title: `Close ${session.label}?`, action: 'Close chat', method: 'DELETE' },
  ]) {
    await button(page, trigger).click();
    const dialog = page.getByRole('dialog', { name: title, exact: true });
    const conflict = page.waitForResponse((response) =>
      response.url() === address && response.request().method() === method && response.status() === 409);
    await dialog.getByRole('button', { name: action, exact: true }).click();
    await conflict;
    await expect(dialog.getByRole('alert')).toContainText(/changed|revision|conflict/i);
    const peerMessage = `Fixture peer ${method} message`;
    expect((await chat.read(session.id)).messages.at(-1)?.content).toBe(peerMessage);

    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(transcript(page)).toContainText(peerMessage);
    await button(page, trigger).click();
    await dialog.getByRole('button', { name: action, exact: true }).click();
    await expect(dialog).toBeHidden();
    if (method === 'PATCH') {
      expect((await chat.read(session.id)).messages ?? []).toHaveLength(0);
    } else {
      expect((await page.request.get(address)).status()).toBe(404);
    }
  }
});

test('saves all named generation settings with the runner picker and rejects invalid Max tokens', async ({ page, core, chat }) => {
  const runnerAddress = `${core.origin}${prefix}/state/runners`;
  let runnerRequestStarted = false;
  let release = () => {};
  const releaseRunnerProjection = new Promise<void>((resolve) => { release = resolve; });
  await page.route(runnerAddress, async (route) => {
    runnerRequestStarted = true;
    await releaseRunnerProjection;
    await route.fulfill({ json: { runners: [llama, liteRT], routes: { main: llama.id } } });
  });
  const loadedRunners = page.waitForResponse((response) => response.url() === runnerAddress && response.ok());
  const loadedSessions = page.waitForResponse((response) => response.url() === chat.sessions && response.ok());
  try {
    await openChat(page, core.origin);
    await loadedSessions;
    await expect.poll(() => runnerRequestStarted).toBe(true);
    await expect(button(page, 'New chat')).toBeDisabled();
  } finally {
    release();
  }
  await loadedRunners;
  await expect(button(page, 'New chat')).toBeEnabled();
  const created = page.waitForResponse((response) =>
    response.url() === chat.sessions && response.request().method() === 'POST' && response.status() === 201);
  await button(page, 'New chat').click();
  const { session } = await (await created).json() as { session: ChatSession };
  await expect(tab(page, session.label)).toHaveAttribute('aria-current', 'page');
  await expect(selectedOption(runnerPicker(page), runnerLabel(llama))).toBeVisible();
  await expect(page.getByRole('main')).not.toContainText(/Concrete|canonical|Renderer-owned/i);

  for (const [label, value] of [
    ['System prompt', 'Be brief.'], ['Temperature', '0.2'], ['Top P', '0.8'],
    ['Top K', '40'], ['Seed', '7'], ['Max tokens', '128'],
  ]) {
    await page.getByLabel(label, { exact: true }).fill(value);
  }
  await page.getByRole('checkbox', { name: 'Streaming', exact: true }).uncheck();
  await page.getByRole('checkbox', { name: 'Thinking', exact: true }).check();
  await expect.poll(() => chat.read(session.id)).toMatchObject({
    runnerId: llama.id, systemPrompt: 'Be brief.', temperature: 0.2, topP: 0.8, topK: 40, seed: 7,
    maxTokens: 128, stream: false, thinking: true,
  });
  await page.getByLabel('Max tokens', { exact: true }).fill('-1');
  await page.getByLabel('Max tokens', { exact: true }).blur();
  await expect(page.getByText('Max tokens must be a positive integer.', { exact: true })).toBeVisible();
  expect((await chat.read(session.id)).maxTokens).toBe(128);

  await selectOption(page, runnerPicker(page), runnerLabel(liteRT));
  await selectOption(page, reasoningEffort(page), 'Low');
  await expect.poll(() => chat.read(session.id)).toMatchObject({
    runnerId: liteRT.id, maxTokens: 128, reasoningEffort: 'low', thinking: true,
  });
  await page.reload();
  await expect(selectedOption(runnerPicker(page), runnerLabel(liteRT))).toBeVisible();
  await expect(selectedOption(reasoningEffort(page), 'Low')).toBeVisible();
  await expect(page.getByLabel('Max tokens', { exact: true })).toHaveValue('128');

  await page.route(`${chat.sessions}/${session.id}`, (route) => {
    if (route.request().method() === 'PATCH' && route.request().postDataJSON()?.systemPrompt === 'Fixture rejected prompt') {
      return route.fulfill({ status: 422, json: { error: 'Fixture rejected this system prompt.' } });
    }
    return route.continue();
  });
  await page.getByLabel('System prompt', { exact: true }).fill('Fixture rejected prompt');
  await expect(page.getByLabel('System prompt', { exact: true })).toHaveAccessibleDescription(/Fixture rejected this system prompt/);
  await expect(page.getByLabel('Max tokens', { exact: true })).not.toHaveAccessibleDescription(/Fixture rejected this system prompt/);

  const inventoryError = 'Fixture runner inventory is temporarily unavailable.';
  await page.route(runnerAddress, (route) => route.fulfill({ status: 503, json: { error: inventoryError } }));
  await page.reload();
  await expect(page.getByRole('alert').filter({ hasText: inventoryError })).toBeVisible();
  await expect(button(page, 'New chat')).toBeEnabled();
});

test('reselecting Runner or Reasoning effort leaves the saved session untouched', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture unchanged settings', {
    runnerId: liteRT.id, reasoningEffort: 'low', thinking: true,
  });
  const path = `${chat.sessions}/${session.id}`;
  await routeRunners(page, core.origin, () => ({ runners: [llama, liteRT], routes: { main: liteRT.id } }));
  let patches = 0;
  page.on('request', (request) => {
    if (request.url() === path && request.method() === 'PATCH') patches += 1;
  });
  await openChat(page, core.origin);
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 10_000));

  for (const [picker, label] of [[runnerPicker(page), runnerLabel(liteRT)], [reasoningEffort(page), 'Low']] as const) {
    await expect(selectedOption(picker, label)).toBeVisible();
    await picker.press('Enter');
    await page.clock.runFor(50);
    await expect(page.getByRole('option', { name: label, exact: true })).toBeFocused();
    await page.keyboard.press('Enter');
    await page.clock.runFor(CHAT_SETTINGS_SAVE_DELAY_MS);
    await expect(picker).toHaveAttribute('aria-expanded', 'false');
    expect((await chat.read(session.id)).revision, `${label} keeps the session revision`).toBe(session.revision);
    expect(patches, `${label} sends no PATCH`).toBe(0);
  }
});

test('shows the Thinking error when a combined runner and settings save fails', async ({ page, core, chat }) => {
  const session = await chat.create('Fixture combined settings save', {
    runnerId: liteRT.id, reasoningEffort: 'none', thinking: false,
  });
  const path = `${chat.sessions}/${session.id}`;
  const detail = 'The core rejected the combined settings save.';
  await routeRunners(page, core.origin, () => ({ runners: [llama, liteRT], routes: { main: liteRT.id } }));
  await page.route(path, (route) => route.request().method() === 'PATCH'
    ? route.fulfill({ status: 503, json: { error: detail } }) : route.continue());
  await openChat(page, core.origin);
  await expect(selectedOption(runnerPicker(page), runnerLabel(liteRT))).toBeVisible();
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 10_000));

  const rejection = page.waitForResponse((response) =>
    response.url() === path && response.request().method() === 'PATCH' && response.status() === 503);
  await runnerPicker(page).press('Enter');
  await page.clock.runFor(50);
  await expect(page.getByRole('option', { name: runnerLabel(liteRT), exact: true })).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await page.clock.runFor(50);
  await expect(page.getByRole('option', { name: runnerLabel(llama), exact: true })).toBeFocused();
  await page.keyboard.press('Enter');
  const thinking = page.getByRole('checkbox', { name: 'Thinking', exact: true });
  await thinking.press('Space');
  await expect(thinking).toBeChecked();
  await page.clock.runFor(300);
  expect((await rejection).request().postDataJSON()).toMatchObject({ runnerId: llama.id, reasoningEffort: '', thinking: true });
  await expect(runnerPicker(page)).toHaveAttribute('aria-invalid', 'true');
  await expect(thinking).toHaveAccessibleDescription(new RegExp(detail));
});
