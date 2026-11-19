import { appendFile, mkdir } from 'node:fs/promises';

import { expect, test, type Page, type Route } from '@playwright/test';
import type { RuntimeCandidate, UVState } from '../src/features/resources/resources';

type HealthReply = 'online' | 'offline' | 'degraded' | 'invalid';

const backendOrigin = 'http://127.0.0.1:4174';
const frontendOrigin = 'http://127.0.0.1:4173';
const screenshotDir = '/tmp/g0litellama-spec-075';
const launchScreenshotDir = '/tmp/g0litellama-spec-076';
const benchmarkScreenshotDir = '/tmp/g0litellama-spec-077';
const resourceScreenshotDir = '/tmp/g0litellama-spec-078';
const systemScreenshotDir = '/tmp/g0litellama-spec-079';
const liteRTScreenshotDir = '/tmp/g0litellama-litert-015';

interface MockChatMessage {
  role: string;
  content: string;
  status: 'final' | 'partial' | 'interrupted' | 'error';
}

interface MockChatSession {
  id: string;
  label: string;
  source: string;
  revision: number;
  messages: MockChatMessage[];
  draft: string;
  systemPrompt: string;
  targetRole: string;
  runnerId: string;
  temperature?: number;
  topP?: number;
	 topK?: number;
	 seed?: number;
  maxTokens?: number;
  stream: boolean;
  thinking: boolean;
	 reasoningEffort?: string;
  thinkingText: string;
  showThinking: boolean;
  busy: boolean;
  status: string;
  assistantIndex: number;
  createdAt: string;
  updatedAt: string;
}

interface WorkspaceOptions {
  actionDelayMs?: number;
  allRecoveryFailures?: boolean;
  backendState?: 'available' | 'likely' | 'missing' | 'unsupported' | 'unknown';
  chatConflictOnce?: boolean;
  chatConflictOnMessages?: boolean;
  chatOmitDone?: boolean;
  chatRunnerFailure?: boolean;
  chatSSEUpdate?: boolean;
  chatStreamDelayMs?: number;
  chatTarget?: 'ready' | 'unselected' | 'missing' | 'stopped' | 'incompatible' | 'legacy';
  chatTranscriptMessages?: number;
	 chatRuntime?: 'litert' | 'llamacpp';
  failAction?: string;
  modelState?: string;
  setupFresh?: boolean;
  removeOnClose?: boolean;
  sseAction?: { id: string; type: string; source: string; payload?: unknown };
  sseUniqueRevisions?: boolean;
  benchmarkStatus?: 'running' | 'completed' | 'failed';
  benchmarkFailOnce?: boolean;
  benchmarkNoReady?: boolean;
  benchmarkInitialGetDelayMs?: number;
}

interface LaunchFixtureOptions {
  recovery?: boolean;
  runnerId?: string;
  staleOnce?: boolean;
  taskStatus?: 'running' | 'completed' | 'failed';
}

async function mockHealth(
  page: Page,
  replies: HealthReply[] = ['online'],
  delayAfterFirstMs = 0,
): Promise<void> {
  await mockAccount(page);
  let call = 0;
  await page.route(`${backendOrigin}/g0litellama/v1/health`, async (route) => {
    const reply = replies[Math.min(call, replies.length - 1)];
    call += 1;
    if (call > 1 && delayAfterFirstMs > 0) {
      await new Promise((resolve) => setTimeout(resolve, delayAfterFirstMs));
    }
    if (reply === 'offline') {
      await route.abort('connectionfailed');
      return;
    }
    const status = reply === 'degraded' ? 503 : 200;
    const body =
      reply === 'online'
        ? { ok: true }
        : reply === 'invalid'
          ? { ok: false }
          : { error: reply, code: reply };
    await route.fulfill({
      status,
      contentType: 'application/json',
      headers: {
        'access-control-allow-origin': frontendOrigin,
        'access-control-allow-credentials': 'true',
      },
      body: JSON.stringify(body),
    });
  });
}

async function mockAccount(page: Page, authorize: () => boolean = () => true): Promise<void> {
  await page.route(`${backendOrigin}/g0litellama/v1/account`, (route) => {
    const authorized = authorize();
    return route.fulfill({
      status: authorized ? 200 : 401,
      headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' },
      json: authorized ? { configured: true, username: 'operator' } : { error: 'unauthorized' },
    });
  });
}

async function installMockWebSocket(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const host = window as typeof window & {
      __wsConnections: number;
      __emitLog: (entry: unknown) => void;
      __emitStatus: () => void;
      __disconnectWS: () => void;
    };
    const sockets: Array<{ onmessage: ((event: { data: string }) => void) | null; onclose: (() => void) | null }> = [];
    host.__wsConnections = 0;
    class MockWebSocket {
      readyState = 0;
      onopen: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      onerror: (() => void) | null = null;
      onclose: (() => void) | null = null;
      constructor(_url: string) {
        sockets.push(this);
        host.__wsConnections += 1;
        const connection = host.__wsConnections;
        setTimeout(() => {
          this.readyState = 1;
          this.onopen?.();
          this.onmessage?.({ data: JSON.stringify({ type: 'log', entry: { seq: connection, source: 'runner:main-runner', stream: 'stdout', line: connection === 1 ? 'INFO ready' : 'INFO reconnected' } }) });
        });
      }
      send(_value: string) {}
      close() { this.readyState = 3; }
    }
    host.__emitLog = (entry) => sockets.at(-1)?.onmessage?.({ data: JSON.stringify({ type: 'log', entry }) });
    host.__emitStatus = () => sockets.at(-1)?.onmessage?.({ data: JSON.stringify({ type: 'status', status: {} }) });
    host.__disconnectWS = () => sockets.at(-1)?.onclose?.();
    Object.defineProperty(window, 'WebSocket', { configurable: true, value: MockWebSocket });
  });
}

async function mockWorkspace(page: Page, options: WorkspaceOptions = {}) {
  const json = async (route: Route, body: unknown, status = 200) => {
    await route.fulfill({
      status,
      contentType: 'application/json',
      headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' },
      body: JSON.stringify(body),
    });
  };
  const state = { tasks: { items: { 'task-1': { id: 'task-1', kind: 'runtimeInstall', status: 'running', statePath: 'runtimes.llamacpp.install', progress: { percent: 42, message: 'Installing runtime' }, events: [] } } } };
  const runnerState = {
    runners: [
		{ id: 'main-runner', role: 'main', runtime: options.chatRuntime ?? 'llamacpp', backend: options.allRecoveryFailures ? 'cuda12' : options.chatRuntime === 'litert' ? 'gpu' : 'metal', device: 'GPU.0', modelId: 'qwen-main', state: options.benchmarkNoReady ? 'stopped' : 'running', launch: true, port: 9482, pid: 4242, health: options.benchmarkNoReady ? 'unknown' : 'healthy', healthFailures: 0, restartPolicy: 'on-failure', restartAttempts: 1, logSequence: 19, lastHealthCheck: '2026-07-22T10:00:00Z', command: ['runner', '--token=secret', '--endpoint=https://user:pass@127.0.0.1:9482/v1?token=secret'], capabilities: { chat: 'true' } },
      { id: 'embed-runner', role: 'embedding', runtime: 'litert', backend: 'cpu', modelId: 'embed', state: options.benchmarkNoReady ? 'stopped' : 'running', launch: true, port: 9483, health: options.benchmarkNoReady ? 'unknown' : 'healthy' },
      { id: 'rank-runner', role: 'reranking', runtime: 'llamacpp', backend: 'cpu', modelId: 'rerank', state: options.benchmarkNoReady ? 'stopped' : 'running', launch: true, port: 9484, health: options.benchmarkNoReady ? 'unknown' : 'healthy' },
      { id: 'remote-rerank', role: 'reranking', runtime: 'remote', backend: 'remote', modelId: 'rerank', state: 'external', launch: false, port: 9484, health: 'healthy' },
      { id: 'warming-runner', role: 'main', runtime: 'llamacpp', backend: 'cpu', modelId: 'warming', state: 'starting', launch: true, health: 'unknown' },
      { id: 'broken-runner', role: 'embedding', runtime: 'litert', backend: 'cpu', modelId: 'broken', state: 'unavailable', launch: true, health: 'failed', lastError: 'model missing' },
    ],
    routes: { main: 'main-runner', embedding: 'embed-runner', ...(options.allRecoveryFailures ? {} : { reranking: 'remote-rerank' }) },
  };
  const transcriptCount = options.chatTranscriptMessages ?? 2;
  const transcript = transcriptCount === 2
    ? [
        { role: 'user', content: 'Summarize the local runner contract.', status: 'final' as const },
        { role: 'assistant', content: 'This session targets one concrete runner without changing routes.', status: 'final' as const },
      ]
    : Array.from({ length: transcriptCount }, (_, index) => ({
        role: index % 2 === 0 ? 'user' : 'assistant',
        content: `bounded transcript ${index}`,
        status: 'final' as const,
      }));
  const chatState: { version: number; activeSessionId: string; sessions: Record<string, MockChatSession> } = {
    version: 1,
    activeSessionId: 'chat-1',
    sessions: {
      'chat-1': {
        id: 'chat-1', label: 'Primary session', source: 'tui', revision: 3, messages: transcript, draft: '',
        systemPrompt: 'Be precise and cite measured state.', targetRole: options.chatTarget === 'legacy' ? 'embedding' : 'main',
        runnerId: options.chatTarget === 'unselected' ? '' : options.chatTarget === 'missing' ? 'missing-runner' : options.chatTarget === 'stopped' ? 'warming-runner' : options.chatTarget === 'incompatible' || options.chatTarget === 'legacy' ? 'embed-runner' : 'main-runner',
		temperature: 0.4, topP: 0.9, topK: 24, seed: 0, maxTokens: 512, stream: true, thinking: true, reasoningEffort: options.chatRuntime === 'litert' ? 'high' : '',
        thinkingText: 'Existing reasoning evidence.', showThinking: true, busy: false, status: 'idle', assistantIndex: -1,
        createdAt: '2026-07-22T09:00:00Z', updatedAt: '2026-07-22T10:00:00Z',
      },
      'chat-2': {
        id: 'chat-2', label: 'Research notes', source: 'api', revision: 1, messages: [], draft: '',
        systemPrompt: '', targetRole: 'main', runnerId: 'main-runner', stream: false, thinking: false,
        thinkingText: '', showThinking: true, busy: false, status: 'idle', assistantIndex: -1,
        createdAt: '2026-07-22T08:00:00Z', updatedAt: '2026-07-22T08:00:00Z',
      },
    },
  };
  const calls = {
    status: 0,
    runners: 0,
    tasks: 0,
    actions: [] as string[],
    sse: 0,
    chatCreates: 0,
    chatSelects: [] as Array<{ id: string; body: Record<string, unknown> }>,
    chatPatches: [] as Array<{ id: string; body: Record<string, unknown> }>,
    chatDeletes: [] as Array<{ id: string; body: Record<string, unknown> }>,
    chatRequests: [] as Array<{ id: string; body: Record<string, unknown> }>,
    benchmarkStarts: [] as Array<Record<string, unknown>>,
  };
  await page.route(`${backendOrigin}/g0litellama/v1/status`, (route) => { calls.status += 1; return json(route, { state: 'available', persistence: 'sqlite', ...(options.allRecoveryFailures ? { persistenceError: 'disk unavailable' } : {}) }); });
  await page.route(`${backendOrigin}/g0litellama/v1/state`, (route) => json(route, state));
  await page.route(`${backendOrigin}/g0litellama/v1/hardware`, (route) => json(route, { os: 'darwin', architecture: 'arm64' }));
  await page.route(`${backendOrigin}/g0litellama/v1/backend-readiness`, (route) => json(route, { backends: [
    { runtime: 'llamacpp', backend: options.allRecoveryFailures ? 'cuda' : 'metal', state: options.allRecoveryFailures ? 'missing' : options.backendState ?? 'available', reason: 'fixture', sources: ['fixture'] },
    { runtime: 'llamacpp', backend: 'cpu', state: 'available', reason: 'fixture', sources: ['fixture'] },
    { runtime: 'llamacpp', backend: 'openvino', state: 'unknown', reason: 'OpenVINO support was not reported.', sources: ['fixture'] },
    { runtime: 'litert', backend: 'cpu', state: 'available', reason: 'fixture', sources: ['fixture'] },
  ], doctorMessages: [] }));
  await page.route(`${backendOrigin}/g0litellama/v1/state/runners`, (route) => {
    calls.runners += 1;
    return json(route, options.setupFresh ? {
      runners: [{ id: 'main-litert', role: 'main', runtime: 'litert', backend: 'cpu', state: 'external', launch: false, implicit: true, health: 'unknown' }],
      routes: { main: 'main-litert' },
    } : runnerState);
  });
  await page.route(`${backendOrigin}/g0litellama/v1/state/models`, (route) => json(route, { models: [{ id: 'qwen-main', role: 'main', runtime: 'llamacpp', state: options.allRecoveryFailures || options.setupFresh ? 'missing' : options.modelState ?? 'present', required: true }] }));
  await page.route(`${backendOrigin}/g0litellama/v1/runtime-installs`, (route) => json(route, { candidates: [{ key: 'macos-arm64', kind: 'llamacpp', label: 'llama.cpp Metal', installed: true }] }));
  await page.route(`${backendOrigin}/g0litellama/v1/tasks/**`, async (route) => {
    calls.tasks += 1;
    const id = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-1) ?? '');
    if (id === 'cancel') {
      const taskID = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-2) ?? '');
      const task = state.tasks.items[taskID as keyof typeof state.tasks.items];
      if (task) task.status = 'cancelled';
      await json(route, { actionId: 'cancel-1', revision: 2 });
      return;
    }
    await json(route, state.tasks.items[id as keyof typeof state.tasks.items] ?? { id, kind: 'runnerStart', status: 'running', statePath: 'runners.main-runner.start', progress: { percent: 10, message: 'Starting' }, events: [] });
  });
  let benchmarkResult: Record<string, unknown> | undefined;
  let benchmarkGets = 0;
  await page.route(`${backendOrigin}/g0litellama/v1/benchmarks**`, async (route) => {
    const request = route.request();
    if (request.method() === 'POST') {
      const body = request.postDataJSON() as Record<string, unknown>;
      calls.benchmarkStarts.push(body);
      const fail = options.benchmarkFailOnce === true && calls.benchmarkStarts.length === 1;
      const status = fail ? 'failed' : options.benchmarkStatus ?? 'completed';
      const task = {
        id: 'benchmark-task', kind: 'benchmark', status, statePath: 'benchmarks.current',
        progress: { percent: status === 'running' ? 42 : 100, completed: status === 'running' ? 5 : 12, total: 12, message: status === 'running' ? 'completed 5 of 12 queries' : status === 'failed' ? 'benchmark failed' : 'benchmark completed' },
        ...(status === 'failed' ? { error: 'runner upstream failed' } : {}), events: [],
      };
      (state.tasks.items as Record<string, unknown>)['benchmark-task'] = task;
      benchmarkResult = status === 'completed' ? {
        taskId: 'benchmark-task', report: {
          runnerId: body.runnerId, role: body.role, durationMs: 1250, throughput: 230.4,
          throughputUnit: body.role === 'embedding' ? 'texts/s' : 'docs/s', p50Ms: 42, p95Ms: 73,
          hitAt1: 0.917, recallAt3: 1, mrr: 0.958, ndcgAt10: 0.969,
          cases: Array.from({ length: 12 }, (_, index) => ({ query: `Synthetic retrieval question ${String(index + 1).padStart(2, '0')}`, relevantDocument: index * 2, rank: index === 11 ? 0 : (index % 4) + 1 })),
        },
      } : undefined;
      await json(route, { actionId: 'benchmark-action', taskId: 'benchmark-task', revision: 9 }, 202);
      return;
    }
    const task = (state.tasks.items as Record<string, unknown>)['benchmark-task'];
    const response = { ...(task === undefined ? {} : { task }), ...(benchmarkResult === undefined ? {} : { result: benchmarkResult }) };
    const delay = benchmarkGets === 0 ? options.benchmarkInitialGetDelayMs ?? 0 : 0;
    benchmarkGets += 1;
    if (delay > 0) await new Promise((resolve) => setTimeout(resolve, delay));
    await json(route, response);
  });
  let conflictPending = options.chatConflictOnce === true;
  await page.route(`${backendOrigin}/g0litellama/v1/chat/sessions**`, async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    const suffix = path.slice('/g0litellama/v1/chat/sessions'.length);
    const parts = suffix.split('/').filter(Boolean).map(decodeURIComponent);
    if (request.method() === 'GET' && parts.length === 0) {
      await json(route, chatState);
      return;
    }
    if (request.method() === 'POST' && parts.length === 0) {
      calls.chatCreates += 1;
      const body = request.postDataJSON() as Record<string, unknown>;
      const id = `chat-${Object.keys(chatState.sessions).length + 1}`;
      const created: MockChatSession = {
        id,
        label: typeof body.label === 'string' ? body.label : 'Untitled chat',
        source: 'api', revision: 1, messages: [], draft: '', systemPrompt: '', targetRole: 'main', runnerId: 'main-runner',
        stream: true, thinking: body.thinking === true, thinkingText: '', showThinking: true, busy: false, status: 'idle', assistantIndex: -1,
        createdAt: '2026-07-22T11:00:00Z', updatedAt: '2026-07-22T11:00:00Z',
      };
      chatState.sessions[id] = created;
      chatState.activeSessionId = id;
      await json(route, created, 201);
      return;
    }
    const id = parts[0] ?? '';
    const session = chatState.sessions[id];
    if (session === undefined) {
      await route.fulfill({ status: 404, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'chat_not_found', error: 'chat session not found' }) });
      return;
    }
    const body = request.postData() ? request.postDataJSON() as Record<string, unknown> : {};
    if (request.method() === 'POST' && parts[1] === 'select') {
      calls.chatSelects.push({ id, body });
      if (body.expectedRevision !== session.revision) {
        await route.fulfill({ status: 409, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'revision_conflict', error: 'chat revision conflict' }) });
        return;
      }
      chatState.activeSessionId = id;
      await json(route, session);
      return;
    }
    if (request.method() === 'PATCH') {
      calls.chatPatches.push({ id, body });
      if (conflictPending && (!options.chatConflictOnMessages || 'messages' in body)) {
        conflictPending = false;
        session.revision += 1;
        session.messages.push({ role: 'assistant', content: 'Remote conflict update.', status: 'final' });
        await route.fulfill({ status: 409, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'revision_conflict', error: 'chat revision conflict' }) });
        return;
      }
      if (body.expectedRevision !== session.revision) {
        await route.fulfill({ status: 409, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'revision_conflict', error: 'chat revision conflict' }) });
        return;
      }
      for (const [field, value] of Object.entries(body)) {
        if (field === 'expectedRevision') continue;
		if ((field === 'temperature' || field === 'topP' || field === 'topK' || field === 'seed' || field === 'maxTokens') && value === null) delete session[field];
        else Object.assign(session, { [field]: value });
      }
      session.revision += 1;
      session.updatedAt = '2026-07-22T11:01:00Z';
      await json(route, session);
      return;
    }
    if (request.method() === 'DELETE') {
      calls.chatDeletes.push({ id, body });
      if (body.expectedRevision !== session.revision) {
        await route.fulfill({ status: 409, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'revision_conflict', error: 'chat revision conflict' }) });
        return;
      }
      delete chatState.sessions[id];
      chatState.activeSessionId = Object.keys(chatState.sessions)[0] ?? '';
      await json(route, chatState);
      return;
    }
    if (request.method() === 'GET') {
      await json(route, session);
      return;
    }
    await route.abort('failed');
  });
  await page.route(`${backendOrigin}/g0litellama/v1/runners/**`, async (route) => {
    const path = new URL(route.request().url()).pathname.split('/');
    if (path.at(-2) === 'chat' && path.at(-1) === 'completions') {
      const id = decodeURIComponent(path.at(-3) ?? '');
      const body = route.request().postDataJSON() as Record<string, unknown>;
      calls.chatRequests.push({ id, body });
      if (options.chatRunnerFailure) {
        await route.fulfill({ status: 503, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'runner_unavailable', error: 'selected runner unavailable' }) });
        return;
      }
      if (options.chatStreamDelayMs) await new Promise((resolve) => setTimeout(resolve, options.chatStreamDelayMs));
      if (body.stream === true) {
        await route.fulfill({
          status: 200,
          contentType: 'text/event-stream',
          headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' },
          body: [
            'data: {"choices":[{"delta":{"reasoning_content":"plan "}}]}',
            '',
            'data: {"choices":[{"delta":{"reasoning":"safely","content":"Hello "}}]}',
            '',
            `data: {"choices":[{"delta":{"content":"from ${id}."}}]}`,
            '',
            ...(options.chatOmitDone ? [] : ['data: [DONE]', '']),
          ].join('\n'),
        }).catch(() => undefined);
      } else {
        await json(route, { choices: [{ message: { content: `Hello from ${id}.`, thinking: 'plan safely' } }] });
      }
      return;
    }
    const id = decodeURIComponent(path.at(-2) ?? path.at(-1) ?? '');
    const action = route.request().method() === 'PATCH' ? 'patch' : path.at(-1) ?? '';
    calls.actions.push(`${id}:${action}`);
    if (options.actionDelayMs) await new Promise((resolve) => setTimeout(resolve, options.actionDelayMs));
    if (options.failAction === action) {
      await route.fulfill({ status: 409, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify({ code: 'runner_busy', error: `${action} rejected by fixture` }) });
      return;
    }
    if (action === 'close' && options.removeOnClose) {
      runnerState.runners = runnerState.runners.filter((runner) => runner.id !== id);
      for (const role of Object.keys(runnerState.routes)) {
        if (runnerState.routes[role as keyof typeof runnerState.routes] === id) delete runnerState.routes[role as keyof typeof runnerState.routes];
      }
    }
    await json(route, action === 'start' ? { actionId: 'start-task', taskId: 'start-task', revision: 2 } : { runner: { id }, revision: 2 });
  });
  let sseAction = options.sseAction ?? { id: 'fixture-event', type: 'projection:refresh', source: 'system', payload: { runners: true } };
  let sseRevision = 2;
  let chatSSEApplied = false;
  await page.route(`${backendOrigin}/g0litellama/v1/events/stream**`, async (route) => {
    calls.sse += 1;
    let action = sseAction;
    let revision = options.sseUniqueRevisions ? calls.sse + 1 : sseRevision;
    if (options.chatSSEUpdate && calls.sse >= 2) {
      if (!chatSSEApplied) {
        await new Promise((resolve) => setTimeout(resolve, 800));
        chatSSEApplied = true;
        const session = chatState.sessions['chat-1'];
        if (session !== undefined) {
          session.revision += 1;
          session.messages.push({ role: 'assistant', content: 'Remote SSE update.', status: 'final' });
        }
      }
      action = { id: 'remote-chat-update', type: 'chat:update-session', source: 'api', payload: { id: 'chat-1' } };
      revision = 3;
    }
    await route.fulfill({ status: 200, contentType: 'text/event-stream', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true', 'X-G0LiteLLaMa-Event-Stream-Mode': 'replayable' }, body: `event: event\ndata: ${JSON.stringify({ action, revision })}\n\n` });
  });
  return {
    state, runnerState, chatState, calls,
    emitSSE: (action: typeof sseAction) => { sseAction = action; sseRevision += 1; },
  };
}

async function mockLaunch(
  page: Page,
  workspace: Awaited<ReturnType<typeof mockWorkspace>>,
  options: LaunchFixtureOptions = {},
) {
  type MockLaunchProfile = {
    runtime: string;
    backend: string;
    role: string;
    variant: string;
    modelId: string;
    device: string;
    offloadMode: string;
    optionOverrides: Record<string, string>;
    customArgs: string[];
    removedDefaults: string[];
  };
  const json = async (route: Route, body: unknown, status = 200) => route.fulfill({
    status,
    contentType: 'application/json',
    headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' },
    body: JSON.stringify(body),
  });
  const defaultProfile: MockLaunchProfile = {
    runtime: 'llamacpp', backend: 'metal', role: 'main', variant: 'macos-arm64', modelId: 'qwen-main',
    device: 'Metal', offloadMode: 'fit-to-memory', optionOverrides: { 'ctx-size': '6144' },
    customArgs: [], removedDefaults: [],
  };
  const secondaryDeviceProfile: MockLaunchProfile = {
    ...defaultProfile,
    device: 'Metal.1',
    offloadMode: 'offload-all',
    optionOverrides: { 'ctx-size': '2048' },
    removedDefaults: ['flash-attn'],
  };
  const defaultSelection = { ...defaultProfile, portAuto: true, port: 0 };
  const sameProfileKey = (left: Partial<MockLaunchProfile>, right: Partial<MockLaunchProfile>) =>
    left.runtime === right.runtime && left.backend === right.backend && left.device === right.device && left.role === right.role;
  const discovery = {
    runtimes: [
      { id: 'litert', label: 'LiteRT-LM', installed: true, ready: true, supportedRoles: ['main', 'embedding'], backends: ['cpu', 'gpu'], error: '' },
      { id: 'llamacpp', label: 'llama.cpp', installed: true, ready: true, supportedRoles: ['main', 'embedding', 'reranking'], backends: ['cpu', 'metal', 'cuda12', 'vulkan', 'openvino'], error: '' },
      { id: 'missing', label: 'Missing runtime', installed: false, ready: false, supportedRoles: ['main'], backends: [], error: 'Install this runtime first.' },
    ],
    variants: [
      { name: 'macos-arm64', backend: 'metal', ready: true, error: '', devices: [
        { id: 'Metal', target: 'Metal', description: 'Apple GPU', verified: true },
        { id: 'Metal.1', target: 'Metal.1', description: 'External Apple GPU', verified: true },
        { id: 'Metal.2', target: 'Metal.2', description: 'Spare Apple GPU', verified: true },
      ] },
      { name: 'cuda-12.9', backend: 'cuda12', ready: true, error: '', devices: [{ id: 'CUDA0', target: 'CUDA0', description: 'NVIDIA GPU', verified: true }] },
      { name: 'vulkan', backend: 'vulkan', ready: true, error: '', devices: [{ id: 'Vulkan0', target: 'Vulkan0', description: 'Vulkan GPU', verified: true }] },
      { name: 'openvino', backend: 'openvino', ready: false, error: 'GPU target fell back to CPU.', devices: [{ id: 'OPENVINO0', target: 'GPU', description: 'OpenVINO GPU', verified: false }] },
    ],
    models: [
      { id: 'qwen-main', filename: 'qwen-main.gguf', targetPath: '/models/qwen-main.gguf', runtime: 'llamacpp', role: 'main', state: 'present', required: true },
      { id: 'gemma-main', filename: 'gemma-main.litertlm', targetPath: '/models/gemma-main.litertlm', runtime: 'litert', role: 'main', state: 'present', required: true },
      { id: 'embeddinggemma2-litert', filename: 'embeddinggemma-2-740m.litertlm', targetPath: '/models/embeddinggemma-2-740m.litertlm', runtime: 'litert', role: 'embedding', state: 'present', required: false, inputModalities: ['text', 'image', 'audio'] },
      { id: 'embeddinggemma2-440m-litert', filename: 'embeddinggemma-2-text-vision-440m.litertlm', targetPath: '/models/embeddinggemma-2-text-vision-440m.litertlm', runtime: 'litert', role: 'embedding', state: 'present', required: false, inputModalities: ['text', 'image'] },
      { id: 'embeddinggemma2-270m-litert', filename: 'embeddinggemma-2-text-270m.litertlm', targetPath: '/models/embeddinggemma-2-text-270m.litertlm', runtime: 'litert', role: 'embedding', state: 'present', required: false, inputModalities: ['text'] },
      { id: 'qwen-embed', filename: 'qwen-embed.gguf', targetPath: '/models/qwen-embed.gguf', runtime: 'llamacpp', role: 'embedding', state: 'present', required: true },
      { id: 'qwen-rerank', filename: 'qwen-rerank.gguf', targetPath: '/models/qwen-rerank.gguf', runtime: 'llamacpp', role: 'reranking', state: 'present', required: true },
      { id: 'pending-main', filename: 'pending.gguf', targetPath: '/models/pending.gguf', runtime: 'llamacpp', role: 'main', state: 'downloading', required: false },
    ],
    options: [
      { id: 'host', runtime: 'llamacpp', backends: [], roles: [], short: '', long: '--host', kind: 'string', defaultText: '127.0.0.1', enums: [], description: 'Fixed listen host.', fixed: true },
      { id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size', kind: 'int', defaultText: '4096', enums: [], description: 'Context size.' },
      { id: 'flash-attn', runtime: 'llamacpp', backends: ['metal', 'cuda12', 'vulkan'], roles: [], short: '-fa', long: '--flash-attn', kind: 'enum', defaultText: 'auto', enums: ['on', 'off', 'auto'], description: 'Flash Attention mode.' },
      { id: 'verbose', runtime: 'litert', backends: [], roles: [], short: '', long: '--verbose', kind: 'bool', defaultText: 'off', enums: [], description: 'Verbose server logging.' },
      { id: 'cpu-thread-count', runtime: 'litert', backends: [], roles: ['main', 'embedding'], short: '', long: '', kind: 'int', defaultText: 'upstream default', enums: [], description: 'CPU worker thread count.' },
	  { id: 'speculative-decoding', runtime: 'litert', backends: [], roles: [], short: '', long: '', kind: 'bool', defaultText: 'upstream default', enums: [], description: 'LiteRT-LM speculative decoding mode.' },
	  { id: 'audio-backend', runtime: 'litert', backends: [], roles: [], short: '', long: '', kind: 'enum', defaultText: 'upstream default', enums: ['cpu', 'gpu', 'npu'], description: 'Audio encoder backend.' },
      { id: 'vision-on-cpu', runtime: 'litert', backends: ['gpu'], roles: ['embedding'], short: '', long: '', kind: 'bool', defaultText: 'off', enums: [], description: 'Keep the vision encoder on CPU.' },
      { id: 'audio-on-cpu', runtime: 'litert', backends: ['gpu'], roles: ['embedding'], short: '', long: '', kind: 'bool', defaultText: 'off', enums: [], description: 'Keep the audio encoder on CPU.' },
	  { id: 'thinking', runtime: 'litert', backends: [], roles: [], short: '', long: '', kind: 'bool', defaultText: 'upstream default', enums: [], description: 'Default thinking mode.' },
	  { id: 'thinking-budget', runtime: 'litert', backends: [], roles: [], short: '', long: '', kind: 'int', defaultText: 'upstream default', enums: [], description: 'Default thinking token budget.' },
    ],
    profiles: [secondaryDeviceProfile, defaultProfile],
    defaultSelection: { ...defaultSelection },
    backendReadiness: { backends: [], doctorMessages: [] },
    errors: [],
  };
  const calls = {
    discoveries: 0,
    plans: [] as Array<Record<string, unknown>>,
	planResponses: [] as Array<Record<string, unknown>>,
    launches: [] as Array<Record<string, unknown>>,
    profileSaves: [] as Array<Record<string, unknown>>,
    profileResets: [] as Array<Record<string, unknown>>,
    recoveries: [] as string[],
    recoveryScans: 0,
  };
  let stalePending = options.staleOnce === true;
  let recoveryPending = options.recovery === true;
  const recoveryCandidate = {
    confirmationId: 'recover-once', expiresAt: '2026-07-22T12:05:00Z', port: 9482, pid: 7331,
    command: 'llama-server [arguments redacted]', killable: true, reason: 'Recognized g0liteLLaMa runner.',
  };

  await page.route(`${backendOrigin}/g0litellama/v1/launch/discovery`, (route) => {
    calls.discoveries += 1;
    return json(route, { discovery });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/profiles`, async (route) => {
    if (route.request().method() === 'GET') return json(route, { profiles: discovery.profiles });
    const profile = route.request().postDataJSON() as MockLaunchProfile;
    calls.profileSaves.push(profile);
    discovery.defaultSelection = { ...profile, portAuto: true, port: 0 };
    discovery.profiles = [...discovery.profiles.filter((candidate) => !sameProfileKey(candidate, profile)), profile];
    return json(route, { profile });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/profiles/reset`, async (route) => {
    const key = route.request().postDataJSON() as Partial<MockLaunchProfile>;
    calls.profileResets.push(key as Record<string, unknown>);
    discovery.profiles = discovery.profiles.filter((candidate) => !sameProfileKey(candidate, key));
    discovery.defaultSelection = {
      ...defaultSelection,
      offloadMode: 'fit-to-memory',
      optionOverrides: {},
      customArgs: [],
      removedDefaults: [],
    };
    await route.fulfill({ status: 204, headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' } });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/plans`, async (route) => {
    const selection = route.request().postDataJSON() as Record<string, unknown>;
    calls.plans.push(selection);
    const manuallyBlocked = recoveryPending && selection.portAuto === false;
    const plannedPort = manuallyBlocked ? recoveryCandidate.port : 9485;
    const optionOverrides = selection.optionOverrides as Record<string, string> | undefined;
	const plan = {
      id: `opaque-plan-${calls.plans.length}`, expiresAt: '2026-07-22T12:05:00Z',
	  spec: {
		id: 'LM-M-2', role: selection.role, runtime: selection.runtime, backend: selection.backend,
		variant: selection.variant, modelId: selection.modelId, device: selection.device,
		host: '127.0.0.1', port: plannedPort,
		...(selection.runtime === 'litert' ? { litert: {
			visionBackend: optionOverrides?.['vision-on-cpu'] === 'true' ? 'cpu' : selection.backend,
			audioBackend: optionOverrides?.['audio-on-cpu'] === 'true' ? 'cpu' : selection.backend,
			thinking: optionOverrides?.thinking === 'true',
			speculativeDecoding: optionOverrides?.['speculative-decoding'] === 'true',
			gpuDecodeStepsPerSync: 0,
			upstreamDefaults: ['gpuDecodeStepsPerSync'],
		} } : {}),
	  },
      argv: ['/safe/llama-server', '--host', '127.0.0.1', '--port', String(plannedPort)],
      displayCommand: `'/safe/llama-server' '--host' '127.0.0.1' '--port' '${plannedPort}'`,
      warnings: selection.offloadMode === 'offload-all' ? ['Offload all may exceed measured device memory.'] : [],
      blockers: manuallyBlocked ? ['Port 9482 is occupied.'] : [],
      ...(recoveryPending ? { blockedPort: recoveryCandidate.port } : {}),
      ...(recoveryPending && calls.plans.length > 1 && selection.portAuto === true ? { recovery: recoveryCandidate } : {}),
      estimates: { contextTokens: 4096 },
	};
	calls.planResponses.push(plan);
	return json(route, { plan });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/recovery/**`, async (route) => {
    const confirmationID = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-1) ?? '');
    calls.recoveries.push(confirmationID);
    recoveryPending = false;
    await json(route, { port: 9482, pid: 7331, released: true, escalated: false });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/recovery`, (route) => {
    calls.recoveryScans += 1;
    return json(route, { candidates: recoveryPending ? [recoveryCandidate] : [] });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launches`, async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    calls.launches.push(body);
    if (stalePending) {
      stalePending = false;
      await json(route, { code: 'launch_plan_not_found', error: 'launch plan was evicted' }, 404);
      return;
    }
    const status = options.taskStatus ?? 'completed';
    const tasks = workspace.state.tasks.items as Record<string, { id: string; kind: string; status: string; statePath: string; progress: { percent: number; message: string }; error?: string; events: unknown[] }>;
    tasks['launch-task'] = {
      id: 'launch-task', kind: 'runnerLaunch', status, statePath: 'runners.LM-M-2.start',
      progress: { percent: status === 'completed' ? 100 : status === 'failed' ? 64 : 38, message: status === 'failed' ? 'Runtime exited during readiness.' : status === 'completed' ? 'Runner ready.' : 'Waiting for health.' },
      ...(status === 'failed' ? { error: 'readiness probe failed' } : {}), events: [],
    };
    if (status === 'completed') {
      (workspace.runnerState.runners as Array<Record<string, unknown>>).push({ id: 'LM-M-2', role: 'main', runtime: 'llamacpp', backend: 'metal', device: 'Metal', modelId: 'qwen-main', state: 'running', launch: true, port: 9485, health: 'healthy' });
    }
    await json(route, {
      actionId: 'launch-action', taskId: 'launch-task', runnerId: options.runnerId ?? 'LM-M-2', revision: 8,
    }, 202);
  });
  return { calls, discovery };
}

async function mockResources(page: Page, workspace: Awaited<ReturnType<typeof mockWorkspace>>, fresh = false) {
  const json = async (route: Route, body: unknown, status = 200) => route.fulfill({
    status,
    contentType: 'application/json',
    headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' },
    body: JSON.stringify(body),
  });
  const host = {
    applicationHome: { current: '/Users/example/override-home', savedNextStart: '/Users/example/.g0liteLLaMa', source: 'environment', overrideActive: true, restartRequired: true },
    modelFolder: { current: '/Users/example/models current', savedNextStart: '/Volumes/Model Store', source: 'config', overrideActive: false, restartRequired: true },
    runtimeFolder: { current: '/Users/example/override-home', savedNextStart: '/Users/example/.g0liteLLaMa', source: 'application home', overrideActive: false, restartRequired: true },
    runtimeFolderFollowsApplicationHome: true,
    liteRTCacheFolder: { current: '/Volumes/Override LiteRT Cache', savedNextStart: '/Users/example/.litert-lm', source: 'environment', overrideActive: true, restartRequired: false },
    llamaCacheFolder: { current: '/Users/example/Library/Caches/llama.cpp', savedNextStart: '/Users/example/Library/Caches/llama.cpp', source: 'default', overrideActive: false, restartRequired: false },
    database: { path: '/Users/example/override-home/g0litellama.db', source: 'application home', overrideActive: false },
    liteRTRuntimes: { path: '/Users/example/override-home/litert-runtimes', source: 'application home', overrideActive: false },
    llamaRuntimes: { path: '/Volumes/Runtime Store', source: 'environment', overrideActive: true },
    backendConfig: { path: '/Users/example/override-home/runtime-config/backends.json', source: 'application home', overrideActive: false },
    configPath: '/Users/example/.g0liteLLaMa/config.json',
  };
  const runtimes: RuntimeCandidate[] = [
    { key: 'litert-macos-arm64', kind: 'litert', backend: 'cpu', platform: 'darwin/arm64', version: '0.18.1', updateState: 'current', label: 'LiteRT-LM Apple Silicon', targetFolder: '/Users/example/override-home/litert-runtimes/litert-macos-arm64', sourcePackage: 'litert-lm==0.18.1', installed: true, selected: true, missingPrerequisites: [] },
    { key: 'macos-arm64', kind: 'llamacpp', backend: 'metal', platform: 'darwin/arm64', version: 'b11669', updateState: 'current', label: 'llama.cpp Metal', targetFolder: '/Volumes/Runtime Store/llama-macos-arm64', installed: true, selected: false, missingPrerequisites: [] },
    { key: 'macos-vulkan-arm64', kind: 'llamacpp', backend: 'vulkan', platform: 'darwin/arm64', version: 'latest', updateState: 'not-installed', label: 'llama.cpp Vulkan', targetFolder: '/Volumes/Runtime Store/llama-macos-vulkan-arm64', installed: false, selected: false, missingPrerequisites: [] },
  ];
  const models = [
    { id: 'gemma4-litert', repo: 'litert-community/gemma-4', filename: 'gemma-4-E2B-it.litertlm', targetPath: '/Volumes/Model Store/litert/main/gemma-4-E2B-it.litertlm', runtime: 'litert', role: 'main', variant: 'E2B', required: true, source: 'huggingface', state: 'present', bytesDownloaded: 2_400_000_000, sizeBytes: 2_400_000_000, sha256: '181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c' },
    { id: 'qwen3-embedding-iq4-mungert', repo: 'Mungert/Qwen3-Embedding', filename: 'Qwen3-Embedding-IQ4.gguf', targetPath: '/Volumes/Model Store/llamacpp/embedding/Qwen3-Embedding-IQ4.gguf', runtime: 'llamacpp', role: 'embedding', variant: 'IQ4_NL', required: true, source: 'nextcloud', state: 'downloading', bytesDownloaded: 340_000_000, sizeBytes: 600_000_000, sha256: '2cb2b1feb724fa6feb997133a5577fe9bdc9f1fbaad38f0bd8ac77652507cd7e' },
    { id: 'qwen3-reranker-q4km', repo: 'Voodisss/Qwen3-Reranker', filename: 'Qwen3-Reranker-Q4_K_M.gguf', targetPath: '/Volumes/Model Store/llamacpp/reranking/Qwen3-Reranker-Q4_K_M.gguf', runtime: 'llamacpp', role: 'reranking', variant: 'Q4_K_M', required: true, source: 'huggingface', state: 'error', bytesDownloaded: 0, sizeBytes: 500_000_000, sha256: 'c04f5f5657c52e04538c455e8c62817db3d3b795b39e9f547f8581510445f075', lastError: 'checksum mismatch; retry the verified download' },
  ];
  const tasks = workspace.state.tasks.items as Record<string, Record<string, unknown>>;
  tasks['runtime-active'] = { id: 'runtime-active', kind: 'runtimeInstall', status: 'running', statePath: 'runtimeInstalls.macos-arm64', progress: { percent: 35, message: 'Downloading latest release' }, createdAt: '2026-07-22T10:00:00Z', updatedAt: '2026-07-22T10:05:00Z', events: [] };
  tasks['model-active'] = { id: 'model-active', kind: 'modelDownload', status: 'running', statePath: 'models.qwen3-embedding-iq4-mungert.download', progress: { percent: 58, message: 'Verifying model bytes' }, createdAt: '2026-07-22T10:00:00Z', updatedAt: '2026-07-22T10:05:00Z', events: [] };
  tasks['model-failed-new'] = { id: 'model-failed-new', kind: 'modelDownload', status: 'failed', statePath: 'models.qwen3-reranker-q4km.download', progress: { percent: 63, message: 'stale progress detail' }, summary: 'stale summary detail', error: 'checksum task failed; choose a verified source and retry', createdAt: '2026-07-22T11:00:00Z', updatedAt: '2026-07-22T12:00:00Z', events: [] };
  tasks['model-failed-old'] = { id: 'model-failed-old', kind: 'modelDownload', status: 'failed', statePath: 'models.qwen3-reranker-q4km.download', error: 'old failure', createdAt: '2026-07-22T10:00:00Z', updatedAt: '2026-07-22T11:00:00Z', events: [] };
  const calls = {
    hostPatches: [] as Array<Record<string, string>>,
    runtimeInstalls: [] as string[], runtimeSelects: [] as string[], runtimeDeletes: [] as Array<{ key: string; confirm: string }>,
    modelDownloads: [] as Array<Record<string, unknown>>, modelDeletes: [] as Array<Record<string, unknown>>,
  };
  let failHostReadOnce = false;
  const inventory = { candidates: runtimes, uvState: 'path' as UVState };
  const defaultSetupModelIDs = models.map((model) => model.id);
  runtimes[0].recommended = true;
  runtimes[1].recommended = true;
  if (fresh) {
    for (const candidate of runtimes) { candidate.installed = false; candidate.selected = false; }
    for (const model of models) { model.state = 'missing'; model.bytesDownloaded = 0; model.lastError = ''; }
    for (const id of Object.keys(tasks)) delete tasks[id];
    inventory.uvState = 'first-install';
    await page.route(`${backendOrigin}/g0litellama/v1/state/models`, (route) => json(route, { models }));
  }

  await page.route(`${backendOrigin}/g0litellama/v1/host-configuration`, async (route) => {
    if (route.request().method() === 'GET') {
      if (failHostReadOnce) {
        failHostReadOnce = false;
        return json(route, { code: 'internal_error', error: 'host configuration temporarily unavailable' }, 503);
      }
      return json(route, host);
    }
    const body = route.request().postDataJSON() as Record<string, string>;
    calls.hostPatches.push(body);
    for (const field of ['applicationHome', 'modelFolder', 'runtimeFolder', 'liteRTCacheFolder', 'llamaCacheFolder'] as const) {
      if (body[field] !== undefined) {
        host[field].savedNextStart = body[field];
        host[field].restartRequired = host[field].current !== body[field];
      }
    }
    return json(route, host);
  });
  await page.route(`${backendOrigin}/g0litellama/v1/runtime-installs`, (route) => json(route, inventory));
  await page.route(`${backendOrigin}/g0litellama/v1/runtime-installs/**`, async (route) => {
    const request = route.request();
    const parts = new URL(request.url()).pathname.split('/').filter(Boolean);
    const key = decodeURIComponent(parts.at(-1) === 'install' || parts.at(-1) === 'select' ? parts.at(-2) ?? '' : parts.at(-1) ?? '');
    const suffix = parts.at(-1);
    const candidate = runtimes.find((item) => item.key === key);
    if (candidate === undefined) return json(route, { code: 'bad_request', error: 'runtime not found' }, 400);
    if (suffix === 'select') {
      calls.runtimeSelects.push(key);
      for (const item of runtimes) if (item.kind === candidate.kind) item.selected = item.key === key;
      return json(route, { candidate });
    }
    if (request.method() === 'DELETE') {
      const body = request.postDataJSON() as { confirm: string };
      calls.runtimeDeletes.push({ key, confirm: body.confirm });
      candidate.installed = false;
      candidate.selected = false;
      return json(route, { actionId: `delete-${key}`, taskId: `delete-${key}`, revision: 10 });
    }
    const activeTask = Object.values(tasks).find((task) => task.statePath === `runtimeInstalls.${key}` && (task.status === 'running' || task.status === 'pending'));
    if (activeTask !== undefined) return json(route, { code: 'conflict', error: 'runtime operation already active' }, 409);
    calls.runtimeInstalls.push(key);
    if (!fresh) candidate.installed = true;
    const id = `runtime-${key}-${calls.runtimeInstalls.length}`;
    tasks[id] = { id, kind: 'runtimeInstall', status: 'running', statePath: `runtimeInstalls.${key}`, progress: { percent: 12, message: 'Runtime download started' }, events: [] };
    return json(route, { actionId: id, taskId: id, revision: 11 }, 202);
  });
  await page.route(`${backendOrigin}/g0litellama/v1/models`, (route) => json(route, { models, defaultSetupModelIDs }));
  await page.route(`${backendOrigin}/g0litellama/v1/models/download`, async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    const id = String(body.id ?? '');
    const activeTask = Object.values(tasks).find((task) => task.statePath === `models.${id}.download` && (task.status === 'running' || task.status === 'pending'));
    if (activeTask !== undefined) return json(route, { code: 'conflict', error: 'model already downloading' }, 409);
    calls.modelDownloads.push(body);
    const model = models.find((item) => item.id === id);
    if (model !== undefined) { model.state = 'downloading'; model.lastError = ''; }
    const taskID = `download-${id}-${calls.modelDownloads.length}`;
    tasks[taskID] = { id: taskID, kind: 'modelDownload', status: 'running', statePath: `models.${id}.download`, progress: { percent: 14, message: 'Downloading verified model' }, events: [] };
    return json(route, { actionId: taskID, taskId: taskID, revision: 12 }, 202);
  });
  await page.route(`${backendOrigin}/g0litellama/v1/models/delete`, async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    calls.modelDeletes.push(body);
    const ids = Array.isArray(body.ids) ? body.ids : [];
    for (const model of models) if (ids.includes(model.id)) { model.state = 'missing'; model.bytesDownloaded = 0; }
    return json(route, { models });
  });
  return { calls, host, runtimes, models, tasks, inventory, defaultSetupModelIDs, failNextRead: () => { failHostReadOnce = true; } };
}

async function openOnlineShell(page: Page, options: WorkspaceOptions = {}) {
  await installMockWebSocket(page);
  await mockHealth(page);
	const workspace = await mockWorkspace(page, options);
  await page.goto('/');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  return workspace;
}

async function openLaunch(page: Page, options: LaunchFixtureOptions = {}) {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const launch = await mockLaunch(page, workspace, options);
  await page.goto('/launch');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await expect(page.getByLabel('Launch Runner workspace')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Choose a role and local model' })).toBeVisible();
  return { workspace, launch };
}

async function openLaunchForRuntime(page: Page, runtime: 'llamacpp' | 'litert', options: LaunchFixtureOptions = {}) {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const launch = await mockLaunch(page, workspace, options);
  await page.goto('/');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: runtime === 'litert' ? 'Launch LiteRT-LM' : 'Launch llama.cpp' }).click();
  await expect(page.getByLabel('Launch Runner workspace')).toBeVisible();
  return { workspace, launch };
}

async function prepareLlamaLaunch(page: Page) {
  const launch = page.getByLabel('Launch Runner workspace');
  await launch.getByLabel('Backend', { exact: true }).selectOption('metal');
  await launch.getByLabel('Installed variant').selectOption('macos-arm64');
  return launch;
}

async function openBenchmarks(page: Page, options: WorkspaceOptions = {}) {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page, options);
  await page.goto('/benchmarks');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const benchmarks = page.getByLabel('Benchmarks workspace');
  await expect(benchmarks.getByRole('heading', { name: 'Retrieval benchmark' })).toBeVisible();
  return { workspace, benchmarks };
}

const nativeTestToken = 'N'.repeat(43);

async function installNativeDirectoryMock(page: Page, results: string[]) {
  const calls = { exchanges: 0, selections: [] as Array<{ bearer: string; cookie: string }> };
  const headers = {
    'access-control-allow-origin': frontendOrigin,
    'access-control-allow-credentials': 'true',
    'access-control-allow-headers': 'authorization,content-type',
    'access-control-allow-methods': 'POST,OPTIONS',
  };
  await page.route(`${backendOrigin}/g0litellama/v1/desktop/session`, async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers });
      return;
    }
    expect(route.request().method()).toBe('POST');
    expect(route.request().headers().authorization).toBe(`Bearer ${nativeTestToken}`);
    calls.exchanges += 1;
    await page.context().addCookies([
      { name: 'g0litellama_session', value: nativeTestToken, url: backendOrigin, httpOnly: true, sameSite: 'Strict' },
    ]);
    await route.fulfill({ status: 204, headers });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/desktop/native/select-directory`, async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers });
      return;
    }
    expect(route.request().method()).toBe('POST');
    const requestHeaders = await route.request().allHeaders();
    const bearer = requestHeaders.authorization ?? '';
    const cookie = requestHeaders.cookie ?? '';
    expect(bearer === `Bearer ${nativeTestToken}` || cookie.includes(`g0litellama_session=${nativeTestToken}`)).toBe(true);
    calls.selections.push({ bearer, cookie });
    const result = results.shift();
    await route.fulfill({
      status: result === '__reject__' ? 500 : 200,
      contentType: 'application/json',
      headers,
      body: JSON.stringify(result === '__reject__'
        ? { error: 'select directory failed' }
        : { path: result === '__cancel__' ? null : result }),
    });
  });
  return calls;
}

async function openResources(page: Page, options: WorkspaceOptions = {}, native = false) {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page, options);
  const resources = await mockResources(page, workspace);
  await page.goto(native ? `/resources#g0token=${nativeTestToken}` : '/resources');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Storage' })).toBeVisible();
  return { workspace, resources };
}

async function mockSystem(page: Page, workspace: Awaited<ReturnType<typeof mockWorkspace>>) {
  const json = async (route: Route, body: unknown, status = 200) => route.fulfill({
    status, contentType: 'application/json', headers: { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' }, body: JSON.stringify(body),
  });
  const readiness = {
    revision: 4,
    backends: [
      { key: 'llamacpp/metal', runtime: 'llamacpp', backend: 'metal', state: 'blocked', detectedState: 'likely', detectedDetail: 'Apple GPU and Metal accelerator detected.', probeState: 'available', probeDetail: 'llama-server version probe passed', probeMetadata: { command: 'llama-server --version' }, operatorOverride: 'disabled', effectiveState: 'blocked', devices: ['gpu-0 Apple M4 Max'], lastEvidenceAt: '2026-07-23T10:00:00Z', reason: 'Operator disabled this backend; evidence remains.', sources: ['hardware.gpus:apple', 'runtime-config:llamacpp/metal'], doctorMessages: [] },
      { key: 'llamacpp/cuda', runtime: 'llamacpp', backend: 'cuda', state: 'degraded', detectedState: 'unknown', detectedDetail: 'No NVIDIA tools reported.', probeState: 'missing', probeDetail: 'nvidia driver unavailable', probeMetadata: { command: 'llama-server --version' }, operatorOverride: 'enabled', effectiveState: 'degraded', devices: [], lastEvidenceAt: '2026-07-23T09:00:00Z', reason: 'Operator enabled without working proof.', sources: ['hardware.gpus', 'runtime-config:llamacpp/cuda13'], doctorMessages: ['Install a compatible NVIDIA driver, then rerun the probe.'] },
      { key: 'litert/cpu', runtime: 'litert', backend: 'cpu', state: 'available', detectedState: 'available', detectedDetail: 'CPU backend needs no accelerator.', probeState: 'unknown', probeDetail: '', probeMetadata: {}, operatorOverride: 'default', effectiveState: 'available', devices: ['Apple M4 Max (16 cores)'], reason: 'CPU backend works without GPU acceleration.', sources: ['hardware.cpu'], doctorMessages: [] },
    ],
    doctorMessages: ['CUDA evidence is missing; check driver reporting and rerun probes.'],
  };
  const hardware = { os: 'darwin', osVersion: '15.5', architecture: 'arm64', cpu: { model: 'Apple M4 Max', logicalCores: 16 }, gpus: [{ id: 'gpu-0', name: 'Apple M4 Max', vendor: 'Apple', accelerators: ['metal'] }], accelerators: [{ id: 'metal', state: 'available', source: 'system_profiler' }] };
  const recovery = [
    { confirmationId: 'recover-system', expiresAt: '2026-07-23T12:05:00Z', port: 9482, pid: 7331, command: 'llama-server [arguments redacted]', killable: true, reason: 'recognized runner' },
    { port: 9483, pid: 8112, command: 'python unrelated.py', killable: false, reason: 'executable_not_allowed' },
  ];
  const calls = { probes: [] as Array<{ managed?: Array<{ runtime: string; backend: string }>; markFailed?: boolean }>, overrides: [] as Array<Record<string, unknown>>, recoveries: [] as string[], resets: 0 };
  let failReset = false;
  let failRecovery = false;
  const tasks = workspace.state.tasks.items as Record<string, Record<string, unknown>>;
  tasks['probe-visible'] = { id: 'probe-visible', kind: 'backendProbe', status: 'running', statePath: 'backendProbes', progress: { percent: 48, completed: 1, total: 3, message: 'Testing llama.cpp Metal' }, createdAt: '2026-07-23T10:00:00Z', updatedAt: '2026-07-23T10:01:00Z', events: [] };

  await page.route(`${backendOrigin}/g0litellama/v1/hardware`, (route) => json(route, hardware));
  await page.route(`${backendOrigin}/g0litellama/v1/backend-readiness`, (route) => json(route, readiness));
  await page.route(`${backendOrigin}/g0litellama/v1/backend-overrides`, async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>; calls.overrides.push(body);
    if (Number(body.revision) !== readiness.revision) return json(route, { code: 'conflict', error: `stale revision ${body.revision}` }, 409);
    const backend = readiness.backends.find((item) => item.runtime === body.runtime && item.backend === body.backend);
    if (!backend) return json(route, { code: 'bad_request', error: 'unknown runtime/backend' }, 400);
    readiness.revision += 1; backend.operatorOverride = body.action === 'clear' ? 'default' : body.action === 'enable' ? 'enabled' : 'disabled';
    backend.effectiveState = backend.operatorOverride === 'disabled' ? 'blocked' : backend.probeState === 'missing' ? 'degraded' : 'available'; backend.state = backend.effectiveState;
    return json(route, { runtime: body.runtime, backend: body.backend, override: backend.operatorOverride, revision: readiness.revision });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/backend-probes`, async (route) => {
    const body = route.request().postDataJSON() as { managed?: Array<{ runtime: string; backend: string }>; markFailed?: boolean }; calls.probes.push(body);
    const id = `probe-${calls.probes.length}`; tasks[id] = { id, kind: 'backendProbe', status: 'running', statePath: 'backendProbes', progress: { percent: 10, message: body.markFailed ? 'Probe started; failures will be recorded' : 'Probe started' }, updatedAt: new Date().toISOString(), events: [] };
    return json(route, { actionId: id, taskId: id, revision: 8 }, 202);
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/recovery/**`, async (route) => {
    const id = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-1) ?? ''); calls.recoveries.push(id);
    if (failRecovery) { failRecovery = false; return json(route, { code: 'conflict', error: 'process identity changed; inspect again or skip' }, 409); }
    recovery.splice(0, 1); return json(route, { port: 9482, pid: 7331, released: true, escalated: false });
  });
  await page.route(`${backendOrigin}/g0litellama/v1/launch/recovery`, (route) => json(route, { candidates: recovery }));
  await page.route(`${backendOrigin}/g0litellama/v1/maintenance/reset`, async (route) => {
    calls.resets += 1;
    if ((route.request().postDataJSON() as { confirm?: string }).confirm !== 'RESET APP STATE') return json(route, { code: 'bad_request', error: 'confirmation required' }, 400);
    if (failReset) { failReset = false; return json(route, { code: 'internal_error', error: 'database reset failed; original state remains' }, 500); }
    for (const key of Object.keys(tasks)) delete tasks[key]; readiness.revision = 0; return json(route, { cleared: ['app state', 'runtime-config/backends.json'] });
  });
  return { calls, readiness, recovery, tasks, failNextRecovery: () => { failRecovery = true; }, failNextReset: () => { failReset = true; } };
}

async function openSystem(page: Page, options: WorkspaceOptions = {}) {
  await installMockWebSocket(page); await mockHealth(page);
  const workspace = await mockWorkspace(page, options);
  await mockResources(page, workspace);
  const system = await mockSystem(page, workspace);
  await page.goto('/system');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Backend readiness matrix' })).toBeVisible();
  return { workspace, system };
}

async function closeShellPanels(page: Page): Promise<void> {
  const inspector = page.locator('.topbar').getByRole('button', { name: 'Close inspector' });
  if (await inspector.isVisible()) await inspector.click();
  const logs = page.locator('.topbar').getByRole('button', { name: 'Close Activity & Logs' });
  if (await logs.isVisible()) await logs.click();
}

test('Setup shows all open steps and updates runtime and uv readiness', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page, { setupFresh: true });
  const resources = await mockResources(page, workspace);
  await mockLaunch(page, workspace);
  for (const candidate of resources.runtimes) candidate.installed = false;
  resources.inventory.uvState = 'first-install';
  resources.runtimes[2].unavailableReason = 'Vulkan loader missing';

  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  const storage = page.getByRole('region', { name: 'Storage' });
  const checks = page.getByRole('region', { name: 'Checks' });
  const steps = page.getByRole('region', { name: 'Steps' });
  await expect(storage.getByRole('article')).toHaveCount(5);
  const cache = storage.getByRole('article').filter({ has: page.getByRole('heading', { name: 'LiteRT-LM cache folder' }) });
  await expect(cache.getByText('/Volumes/Override LiteRT Cache', { exact: true })).toBeVisible();
  await expect(cache).toContainText('environment · active override');
  await expect(storage).toContainText('probe results, and runtimes stored in this home.');
  await expect(storage).toContainText('Run g0litellama set-password for the new home before the next start.');
  await expect(storage.getByText('Restart the core to apply.')).toBeVisible();
  await expect(storage.getByRole('button', { name: 'Quit', exact: true })).toHaveCount(0);
  await expect(checks.getByText('Downloaded on the first LiteRT-LM install', { exact: true })).toBeVisible();
  await expect(checks).toContainText('darwin arm64');
  await expect(checks).toContainText('Vulkan loader missing');
  await expect(steps.getByText('Open', { exact: true })).toHaveCount(3);

  resources.runtimes[0].installed = true;
  resources.inventory.uvState = 'path';
  await page.reload();
  await expect(checks.getByText('On the path', { exact: true })).toBeVisible();
  const runtime = steps.getByRole('listitem').filter({ hasText: 'Install a runtime' });
  const model = steps.getByRole('listitem').filter({ hasText: 'Download a model' });
  await expect(runtime.getByText('Done', { exact: true })).toBeVisible();
  await expect(steps.getByText('Open', { exact: true })).toHaveCount(2);

  for (const step of [runtime, model]) {
    await step.getByRole('button', { name: 'Open Resources' }).click();
    await expect(page).toHaveURL(/\/resources$/);
    await expect(storage.getByRole('article')).toHaveCount(5);
    await page.getByRole('button', { name: 'Setup', exact: true }).click();
  }
  await steps.getByRole('button', { name: 'Open Launch' }).click();
  await expect(page).toHaveURL(/\/launch$/);
  await expect(page.getByLabel('Launch Runner workspace')).toBeVisible();
});

test('a complete setup opens Dashboard and remains reachable from navigation', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const resources = await mockResources(page, workspace);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Dashboard', exact: true, level: 1 })).toBeVisible();
  await expect(page).toHaveURL(`${frontendOrigin}/`);
  await page.getByRole('button', { name: 'Setup', exact: true }).click();
  await expect(page.getByRole('region', { name: 'Steps' }).getByText('Done', { exact: true })).toHaveCount(3);

  for (const candidate of resources.runtimes) candidate.installed = false;
  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  await expect(page.getByRole('region', { name: 'Steps' }).getByText('Done', { exact: true })).toHaveCount(2);
});

test('Install recommended starts independent tasks, reattaches after reload, and retries only the failed model', async ({ page }, testInfo) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page, { setupFresh: true });
  const { calls, inventory, runtimes, models, tasks, defaultSetupModelIDs } = await mockResources(page, workspace, true);
  models.push({ ...models[0], id: 'non-default-fixture' });
  const publish = () => page.evaluate(() => (window as typeof window & { __emitStatus: () => void }).__emitStatus());

  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  const recommended = page.getByRole('region', { name: 'Recommended', exact: true });
  const steps = page.getByRole('region', { name: 'Steps' });
  const checks = page.getByRole('region', { name: 'Checks' });
  const install = recommended.getByRole('button', { name: 'Install recommended' });
  await expect(recommended.getByText('Missing', { exact: true })).toHaveCount(5);
  await expect(recommended).toContainText('2.2 GiB');
  await expect(recommended).not.toContainText('non-default-fixture');
  await expect(recommended).not.toContainText('llama.cpp Vulkan');
  await recommended.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('browser-guided-install-fresh.png') });
  await install.click();
  await expect.poll(() => [...calls.runtimeInstalls].sort()).toEqual(['litert-macos-arm64', 'macos-arm64']);
  await expect.poll(() => calls.modelDownloads.map((call) => String(call.id)).sort()).toEqual([...defaultSetupModelIDs].sort());
  expect(Object.values(tasks)).toHaveLength(5);
  await expect(recommended.getByText('Running', { exact: true })).toHaveCount(5);
  await expect(install).toBeDisabled();

  await page.reload();
  await expect(recommended.getByText('Running', { exact: true })).toHaveCount(5);
  await expect(install).toBeDisabled();
  expect(calls.runtimeInstalls).toHaveLength(2);
  expect(calls.modelDownloads).toHaveLength(3);

  const gatedModel = models[0];
  const gatedTask = Object.values(tasks).find((task) => task.statePath === `models.${gatedModel.id}.download`)!;
  const failure = 'Hugging Face token is required for this gated model.';
  gatedTask.status = 'failed';
  gatedTask.error = failure;
  gatedModel.state = 'error';
  gatedModel.lastError = failure;
  await publish();
  const failed = recommended.getByRole('listitem').filter({ hasText: gatedModel.id });
  await expect(failed.getByText('Failed', { exact: true })).toBeVisible();
  await expect(failed.getByText(failure, { exact: true })).toBeVisible();
  await expect(recommended.getByText('Running', { exact: true })).toHaveCount(4);

  for (const task of Object.values(tasks)) if (task !== gatedTask) task.status = 'completed';
  for (const candidate of runtimes) candidate.installed = candidate.recommended === true;
  for (const model of models) if (model !== gatedModel && defaultSetupModelIDs.includes(model.id)) model.state = 'present';
  inventory.uvState = 'managed';
  await publish();
  await expect(recommended.getByText('Installed', { exact: true })).toHaveCount(4);
  await expect(checks.getByText('Managed copy present', { exact: true })).toBeVisible();
  await expect(steps.getByText('Done', { exact: true })).toHaveCount(2);
  await expect(steps.getByText('Open', { exact: true })).toHaveCount(1);
  await recommended.scrollIntoViewIfNeeded();
  await page.screenshot({ path: testInfo.outputPath('browser-guided-install-partial-failure.png') });

  await failed.getByRole('button', { name: `Retry ${gatedModel.id}` }).click();
  await expect.poll(() => calls.modelDownloads.length).toBe(4);
  expect(calls.modelDownloads.at(-1)).toEqual({ id: gatedModel.id, source: { type: 'huggingface' } });
  expect(calls.runtimeInstalls).toHaveLength(2);
  await expect(failed.getByText('Running', { exact: true })).toBeVisible();
  const retryTask = Object.values(tasks).find((task) => task.statePath === gatedTask.statePath && task !== gatedTask)!;
  retryTask.status = 'completed';
  gatedModel.state = 'present';
  await publish();
  await expect(recommended.getByText('Installed', { exact: true })).toHaveCount(5);
  await expect(install).toHaveCount(0);

  await page.getByRole('button', { name: 'Resources', exact: true }).click();
  const candidates = page.getByRole('region', { name: 'Runtimes', exact: true });
  await expect(candidates.getByText('Recommended', { exact: true })).toHaveCount(2);
});

test('a startup data failure keeps landing pending until the checks can run', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const resources = await mockResources(page, workspace);
  for (const candidate of resources.runtimes) candidate.installed = false;
  const headers = { 'access-control-allow-origin': frontendOrigin, 'access-control-allow-credentials': 'true' };
  let failStatus = true;
  let failRuntimes = true;
  await page.route(`${backendOrigin}/g0litellama/v1/status`, (route) => failStatus
    ? route.fulfill({ status: 503, headers, json: { error: 'Fixture status unavailable' } }) : route.fallback());
  await page.route(`${backendOrigin}/g0litellama/v1/runtime-installs`, (route) => failRuntimes
    ? route.fulfill({ status: 503, headers, json: { error: 'Fixture runtime inventory unavailable' } }) : route.fallback());

  await page.goto('/');
  const retry = page.getByRole('button', { name: 'Retry setup checks' });
  await expect(page.getByText('Workspace data could not be loaded.', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toHaveCount(0);
  failStatus = false;
  await retry.click();
  await expect(page.getByText(/Setup checks could not be loaded:.*Fixture runtime inventory unavailable/)).toBeVisible();
  failRuntimes = false;
  await page.evaluate(() => (window as typeof window & { __emitStatus: () => void }).__emitStatus());
  await expect(page).toHaveURL(/\/setup$/);
  const runtimeStep = page.getByRole('region', { name: 'Steps' }).getByRole('listitem').filter({ hasText: 'Install a runtime' });
  await expect(runtimeStep.getByText('Open', { exact: true })).toBeVisible();
  await page.goto('/runners');
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible();
});

test('System screenshots show readiness and confirmation at supported landscape sizes', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await openSystem(page); await closeShellPanels(page);
  await expect(page.getByLabel('Backend probes').getByText('Testing llama.cpp Metal')).toBeVisible();
  await expect(page.getByText(/Operator override changes Launch visibility/).first()).toBeVisible();
  await expect(page.getByRole('dialog', { name: 'Factory Reset confirmation' })).not.toBeVisible();
  const reset = page.getByRole('button', { name: 'Factory Reset…' });
  await reset.click();
  await expect(page.getByRole('dialog', { name: 'Factory Reset confirmation' })).toBeVisible();
  await mkdir(systemScreenshotDir, { recursive: true });
  await page.screenshot({ path: `${systemScreenshotDir}/system-full-hd.png`, fullPage: true, animations: 'disabled' });
  await page.keyboard.press('Escape');
  await page.setViewportSize({ width: 2560, height: 1440 });
  await reset.click();
  await expect(page.getByRole('dialog', { name: 'Factory Reset confirmation' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: `${systemScreenshotDir}/system-large.png`, fullPage: true, animations: 'disabled' });
});

test('workspace actions and cards retain visual chrome', async ({ page }) => {
  await openSystem(page);
  const chrome = async (selector: ReturnType<Page['locator']>) =>
    selector.evaluate((element) => {
      const style = getComputedStyle(element);
      return {
        background: style.backgroundColor !== 'rgba(0, 0, 0, 0)',
        border: Number.parseFloat(style.borderTopWidth) > 0,
        padding: Number.parseFloat(style.paddingInlineStart) > 0,
        radius: Number.parseFloat(style.borderTopLeftRadius) > 0,
      };
    });

  const systemAction = page.locator('.system-actions button').first();
  await expect(systemAction).toBeVisible();
  expect(await chrome(systemAction)).toEqual({
    background: true,
    border: true,
    padding: true,
    radius: true,
  });
  await expect.poll(() => chrome(page.locator('.backend-card').first())).toMatchObject({
    background: true,
    border: true,
    radius: true,
  });
  const progressChrome = await page.locator('.probe-task progress').evaluate((element) => {
    const accentProbe = document.createElement('span');
    accentProbe.style.color = 'var(--accent)';
    document.body.append(accentProbe);
    const accent = getComputedStyle(accentProbe).color;
    accentProbe.remove();
    return {
      appearance: getComputedStyle(element).appearance,
      accentColor: getComputedStyle(element).accentColor,
      accent,
    };
  });
  expect(progressChrome.appearance).toBe('none');
  expect(progressChrome.accentColor).toBe(progressChrome.accent);

  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const inspector = page.getByRole('complementary', { name: 'main-runner inspector' });
  await expect.poll(() => chrome(inspector.getByRole('button', { name: 'Start', exact: true }))).toEqual({
    background: true,
    border: true,
    padding: true,
    radius: true,
  });
  await inspector.getByRole('button', { name: 'Close', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Close main-runner?' });
  const dialogBox = await dialog.boundingBox();
  const viewport = page.viewportSize();
  expect(dialogBox).not.toBeNull();
  expect(viewport).not.toBeNull();
  expect(dialogBox!.height).toBeLessThan(320);
  expect(Math.abs(dialogBox!.x + dialogBox!.width / 2 - viewport!.width / 2)).toBeLessThan(16);
  expect(Math.abs(dialogBox!.y + dialogBox!.height / 2 - viewport!.height / 2)).toBeLessThan(16);
  const actions = dialog.getByRole('button');
  const gap = await actions.evaluateAll(([first, second]) => {
    const firstBox = first.getBoundingClientRect();
    const secondBox = second.getBoundingClientRect();
    return secondBox.left - firstBox.right;
  });
  expect(gap).toBeGreaterThanOrEqual(7.5);
  await expect(actions).toHaveCount(2);
  expect(await actions.evaluateAll((buttons) => buttons.every((button) => button.getBoundingClientRect().height <= 40))).toBe(true);
});

test('System handles probe lifecycle, overrides, restricted recovery, reset failure/success, reconnect, and keyboard controls', async ({ page }) => {
  const { system, workspace } = await openSystem(page, { allRecoveryFailures: true });
  const matrix = page.locator('.system-section').filter({ has: page.getByRole('heading', { name: 'Backend readiness matrix' }) });
  await expect(matrix.getByText('No NVIDIA tools reported.')).toBeVisible();
  await expect(matrix.getByText('nvidia driver unavailable')).toBeVisible();
  await expect(matrix.getByLabel('Effective state degraded')).toBeVisible();
  await expect(page.getByText('disk unavailable')).toBeVisible();

  await expect(page.getByText('Both actions run managed LiteRT CPU and GPU probes with the selected runtime and default main model.')).toBeVisible();
  const cancel = page.getByRole('button', { name: 'Cancel probe' });
  const cancellation = page.waitForRequest((request) => request.method() === 'POST' && request.url().endsWith('/tasks/probe-visible/cancel'));
  await cancel.focus(); await page.keyboard.press('Enter');
  await cancellation;
  await expect.poll(() => system.tasks['probe-visible'].status).toBe('cancelled');
  expect(system.calls.probes).toEqual([]);
  await expect(page.getByRole('button', { name: 'Run probes' })).toBeVisible();
  await page.getByRole('button', { name: 'Run and mark failed' }).click();
  await expect.poll(() => system.calls.probes).toEqual([{
    managed: [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }], markFailed: true,
  }]);
  const activeTask = Object.values(system.tasks).find((task) => task.kind === 'backendProbe' && task.id !== 'probe-visible')!;
  activeTask.status = 'failed'; activeTask.progress = { percent: 32, message: 'stale progress' }; activeTask.error = 'Metal probe failed; inspect runtime path and retry'; activeTask.updatedAt = '2026-07-23T12:00:00Z';
  system.readiness.backends[2].probeState = 'missing'; system.readiness.backends[2].probeDetail = 'CPU probe failed'; system.readiness.backends[2].effectiveState = 'degraded'; system.readiness.backends[2].state = 'degraded';
  workspace.emitSSE({ id: 'probe-failed', type: 'task:fail', source: 'task', payload: { taskId: activeTask.id } });
  await expect(page.locator('.probe-task')).toContainText('Metal probe failed; inspect runtime path and retry');
  await expect(page.locator('.probe-task')).not.toContainText('stale progress');
  await expect(matrix.getByText('CPU probe failed')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cancel probe' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Run probes' })).toBeEnabled();
  await expect(page.getByRole('button', { name: 'Run and mark failed' })).toBeEnabled();
  await page.getByRole('button', { name: 'Run probes' }).click();
  await expect.poll(() => system.calls.probes).toEqual([
    { managed: [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }], markFailed: true },
    { managed: [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }], markFailed: false },
  ]);
  const successTask = Object.values(system.tasks).find((task) => task.id === 'probe-2')!; successTask.status = 'completed'; successTask.progress = { percent: 100, message: 'All selected probes passed' }; successTask.updatedAt = '2026-07-23T13:00:00Z';
  system.readiness.backends[2].probeState = 'available'; system.readiness.backends[2].probeDetail = 'CPU probe passed'; system.readiness.backends[2].effectiveState = 'available'; system.readiness.backends[2].state = 'available';
  workspace.emitSSE({ id: 'probe-completed', type: 'task:complete', source: 'task', payload: { taskId: successTask.id } });
  await expect(page.locator('.probe-task')).toContainText('All selected probes passed');
  await expect(matrix.getByText('CPU probe passed')).toBeVisible();

  const cuda = page.locator('.backend-card').filter({ hasText: 'llamacpp/cuda' });
  const clear = cuda.getByRole('button', { name: 'Clear override' }); await clear.focus(); await page.keyboard.press('Enter');
  await expect.poll(() => system.calls.overrides.at(-1)).toMatchObject({ runtime: 'llamacpp', backend: 'cuda', action: 'clear', revision: 4 });
  await expect(cuda.getByText(/Operator override changes Launch visibility/)).toBeHidden();
  await expect(page.getByText('Apple M4 Max · Apple')).toBeVisible();
  await expect(page.getByText('metal · available · system_profiler')).toBeVisible();
  await expect(page.getByText('/Users/example/override-home/g0litellama.db')).toBeVisible();

  await expect(page.getByText(/Not killable · executable_not_allowed/)).toBeVisible();
  const recover = page.getByRole('button', { name: 'Inspect and recover…' }); await recover.click();
  const recoveryDialog = page.getByRole('dialog', { name: 'Recover exact stale runner?' });
  await expect(recoveryDialog.getByRole('button', { name: 'Skip and keep process' })).toBeFocused();
  await page.keyboard.press('Escape'); await expect(recover).toBeFocused();
  system.failNextRecovery(); await recover.click(); await recoveryDialog.getByRole('button', { name: 'Recover exact process' }).click();
  await expect(recoveryDialog.getByRole('alert')).toContainText('process identity changed; inspect again or skip');
  await recoveryDialog.getByRole('button', { name: 'Retry exact process' }).click();
  await expect.poll(() => system.calls.recoveries).toEqual(['recover-system', 'recover-system']);

  const reset = page.getByRole('button', { name: 'Factory Reset…' });
  system.failNextReset(); await reset.click();
  const resetDialog = page.getByRole('dialog', { name: 'Factory Reset confirmation' });
  await expect(resetDialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await resetDialog.getByLabel('Type RESET APP STATE').fill('RESET APP STATE');
  await resetDialog.getByRole('button', { name: 'Clear database state and probe config' }).click();
  await expect(resetDialog.getByRole('status')).toContainText('database reset failed; original state remains');
  const sseBeforeReset = workspace.calls.sse;
  const socketsBeforeReset = await page.evaluate(() => (window as typeof window & { __wsConnections: number }).__wsConnections);
  await resetDialog.getByRole('button', { name: 'Clear database state and probe config' }).click();
  await expect(resetDialog.getByRole('status')).toContainText('app state, runtime-config/backends.json cleared');
  await expect.poll(() => system.calls.resets).toBe(2);
  await expect.poll(() => workspace.calls.sse).toBeGreaterThan(sseBeforeReset);
  await expect.poll(() => page.evaluate(() => (window as typeof window & { __wsConnections: number }).__wsConnections)).toBeGreaterThan(socketsBeforeReset);
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
});

test('mounted Launch refreshes backend choices after an API override event', async ({ page }) => {
  await installMockWebSocket(page); await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const launch = await mockLaunch(page, workspace);
  await page.goto('/launch');
  await expect(page.getByRole('heading', { name: 'Choose a role and local model' })).toBeVisible();
  const backend = page.getByLabel('Launch Runner workspace').getByLabel('Backend');
  await expect(backend).toHaveValue('');
  await backend.selectOption('metal');
  const discoveries = launch.calls.discoveries;
  const llama = launch.discovery.runtimes.find((runtime) => runtime.id === 'llamacpp')!;
  llama.backends = ['cpu'];
  launch.discovery.defaultSelection.backend = 'cpu';
  launch.discovery.defaultSelection.variant = '';
  launch.discovery.defaultSelection.device = '';
  workspace.emitSSE({ id: 'api-override', type: 'backend:override', source: 'api', payload: { runtime: 'llamacpp', backend: 'metal', override: 'disabled' } });
  await expect.poll(() => launch.calls.discoveries).toBeGreaterThan(discoveries);
  await expect(backend).toHaveValue('');
  await expect(backend.locator('option[value="cpu"]')).toHaveCount(1);
  await expect(backend.locator('option[value="metal"]')).toHaveCount(0);
});

test('Resources renders storage override and active download at supported landscape sizes', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await openResources(page);
  await closeShellPanels(page);
  await expect(page.getByText('Restart required').first()).toBeVisible();
  const applicationHome = page.getByRole('article').filter({ has: page.getByRole('heading', { name: 'Application home' }) });
  await expect(applicationHome.getByText('environment · active override')).toBeVisible();
  await expect(page.locator('.resource-section').filter({ has: page.getByRole('heading', { name: 'Models' }) }).getByText('Verifying model bytes')).toBeVisible();
  await mkdir(resourceScreenshotDir, { recursive: true });
  await page.screenshot({ path: `${resourceScreenshotDir}/resources-full-hd.png`, fullPage: true, animations: 'disabled' });

  await page.setViewportSize({ width: 2560, height: 1440 });
  await expect(page.getByRole('heading', { name: 'Storage' })).toBeVisible();
  await expect(page.locator('.resource-section').filter({ has: page.getByRole('heading', { name: 'Models' }) }).getByText('Verifying model bytes')).toBeVisible();
  await page.screenshot({ path: `${resourceScreenshotDir}/resources-large.png`, fullPage: true, animations: 'disabled' });
});

test('Resources controls reuse tasks, validate confirmations, and recover after navigation and reload', async ({ page }) => {
  const { resources } = await openResources(page);
  const applicationHome = page.locator('.path-card').filter({ has: page.getByRole('heading', { name: 'Application home' }) });
  await applicationHome.getByLabel('Application home path').fill('/Users/example/Next Home');
  await applicationHome.getByRole('button', { name: 'Save next start' }).click();
  await expect.poll(() => resources.calls.hostPatches.at(-1)).toEqual({ applicationHome: '/Users/example/Next Home' });

  const metal = page.locator('.resource-card').filter({ has: page.getByRole('heading', { name: 'llama.cpp Metal' }) });
  await metal.getByRole('button', { name: 'Cancel' }).click();
  await expect(metal.getByRole('button', { name: 'Update' })).toBeVisible();
  resources.failNextRead();
  await metal.getByRole('button', { name: 'Select' }).click();
  await expect.poll(() => resources.calls.runtimeSelects).toContain('macos-arm64');
  const refreshFailure = page.locator('.resource-refresh-error');
  await expect(refreshFailure).toContainText('host configuration temporarily unavailable');
  await expect(page.getByLabel('Local feedback')).toContainText('Resources refresh failed');
  await refreshFailure.getByRole('button', { name: 'Retry refresh' }).click();
  await expect(refreshFailure).toBeHidden();
  await metal.getByRole('button', { name: 'Update' }).click();
  await expect.poll(() => resources.calls.runtimeInstalls).toContain('macos-arm64');
  await metal.getByRole('button', { name: 'Cancel' }).click();
  const runtimeDelete = metal.getByRole('button', { name: 'Delete…' });
  await runtimeDelete.click();
  const runtimeDialog = page.getByRole('dialog', { name: 'Delete llama.cpp Metal?' });
  await expect(runtimeDialog.getByText('/Volumes/Runtime Store/llama-macos-arm64', { exact: true })).toBeVisible();
  expect(await runtimeDialog.evaluate((dialog) => dialog.matches(':modal'))).toBe(true);
  await page.keyboard.press('Escape');
  await expect(runtimeDialog).toBeHidden();
  await expect(runtimeDelete).toBeFocused();
  await runtimeDelete.click();
  await page.getByRole('button', { name: 'Delete runtime' }).click();
  await expect.poll(() => resources.calls.runtimeDeletes.at(-1)).toEqual({ key: 'macos-arm64', confirm: 'DELETE RUNTIME' });

  const vulkan = page.locator('.resource-card').filter({ has: page.getByRole('heading', { name: 'llama.cpp Vulkan' }) });
  await vulkan.getByRole('button', { name: 'Install' }).click();
  await expect.poll(() => resources.calls.runtimeInstalls).toContain('macos-vulkan-arm64');
  await expect(vulkan.getByRole('button', { name: 'Cancel' })).toBeVisible();

  await page.getByRole('button', { name: 'Select defaults' }).click();
  await expect(page.locator('.model-card input[type="checkbox"]:checked')).toHaveCount(3);
  await page.getByRole('button', { name: 'Select required' }).click();
  await expect(page.locator('.model-card input[type="checkbox"]:checked')).toHaveCount(3);
  await page.getByLabel('Model filters').getByLabel('Role').selectOption('reranking');
  await expect(page.locator('.model-card')).toHaveCount(1);
  await page.getByLabel('Model filters').getByLabel('Role').selectOption('all');

  const embedding = page.locator('.model-card').filter({ hasText: 'qwen3-embedding-iq4-mungert' });
  await embedding.getByRole('button', { name: 'Cancel' }).click();
  await expect(embedding.getByRole('button', { name: 'Download' })).toBeVisible();
  await page.getByLabel('Nextcloud public share URL').fill('https://cloud.example/s/public-token');
  const reranker = page.locator('.model-card').filter({ hasText: 'qwen3-reranker-q4km' });
  await expect(reranker.locator('.resource-task')).toContainText('checksum task failed; choose a verified source and retry');
  await expect(reranker.locator('.resource-task')).not.toContainText('stale progress detail');
  await expect(page.getByLabel('Task status')).toContainText('checksum task failed; choose a verified source and retry');
  await reranker.getByRole('button', { name: 'Retry' }).click();
  await expect.poll(() => resources.calls.modelDownloads.at(-1)).toMatchObject({ id: 'qwen3-reranker-q4km', source: { type: 'nextcloud', publicShareUrl: 'https://cloud.example/s/public-token' } });
  await expect(reranker.getByRole('button', { name: 'Cancel' })).toBeVisible();
  const duplicateStatus = await page.evaluate(async (origin) => (await fetch(`${origin}/g0litellama/v1/models/download`, { method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ id: 'qwen3-reranker-q4km' }) })).status, backendOrigin);
  expect(duplicateStatus).toBe(409);
  await page.getByRole('button', { name: 'Clear source' }).click();
  await expect(page.getByLabel('Nextcloud public share URL')).toHaveValue('');

  const gemma = page.locator('.model-card').filter({ hasText: 'gemma4-litert' });
  await expect(gemma.getByText('SHA-256 verified')).toBeVisible();
  const modelDelete = gemma.getByRole('button', { name: 'Delete…' });
  await modelDelete.click();
  const modelDialog = page.getByRole('dialog', { name: 'Delete gemma4-litert?' });
  await expect(modelDialog.getByText('/Volumes/Model Store/litert/main/gemma-4-E2B-it.litertlm', { exact: true })).toBeVisible();
  await modelDialog.getByRole('button', { name: 'Keep model' }).click();
  await expect(modelDialog).toBeHidden();
  await expect(modelDelete).toBeFocused();
  await modelDelete.click();
  await page.getByRole('button', { name: 'Delete model' }).click();
  await expect.poll(() => resources.calls.modelDeletes.at(-1)).toEqual({ confirm: 'DELETE MODELS', ids: ['gemma4-litert'] });

  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  await page.getByRole('button', { name: 'Resources', exact: true }).click();
  await expect(page.locator('.resource-card').filter({ has: page.getByRole('heading', { name: 'llama.cpp Vulkan' }) }).getByText('Runtime download started')).toBeVisible();
  await page.getByLabel('Nextcloud public share URL').fill('https://cloud.example/s/not-persisted');
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Storage' })).toBeVisible();
  await expect(page.locator('.resource-card').filter({ has: page.getByRole('heading', { name: 'llama.cpp Vulkan' }) }).getByText('Runtime download started')).toBeVisible();
  await expect(page.getByLabel('Nextcloud public share URL')).toHaveValue('');
});

test('Resources native picker, hide/Show, and SSE reconnect converge through typed APIs', async ({ page }) => {
  const native = await installNativeDirectoryMock(page, ['/Volumes/Native Model Store', '__cancel__', '__reject__']);
  const { workspace, resources } = await openResources(page, {
    sseAction: { id: 'resource-progress', type: 'task:progress', source: 'task', payload: { taskId: 'model-active' } },
    sseUniqueRevisions: true,
  }, true);
  await expect.poll(() => native.exchanges).toBe(1);
  const modelFolder = page.locator('.path-card').filter({ has: page.getByRole('heading', { name: 'Model folder' }) });
  const browse = modelFolder.getByRole('button', { name: 'Browse…' });
  await browse.click();
  await expect.poll(() => resources.calls.hostPatches.at(-1)).toEqual({ modelFolder: '/Volumes/Native Model Store' });
  await expect(modelFolder.getByLabel('Model folder path')).toHaveValue('/Volumes/Native Model Store');
  const patchCount = resources.calls.hostPatches.length;
  await browse.click();
  await expect(modelFolder.getByLabel('Model folder path')).toHaveValue('/Volumes/Native Model Store');
  expect(resources.calls.hostPatches).toHaveLength(patchCount);
  await browse.click();
  await expect(modelFolder.getByRole('alert')).toContainText('select directory failed');
  await expect(page.getByLabel('Local feedback')).toContainText('select directory failed');
  expect(native.selections).toHaveLength(3);

  const embedding = page.locator('.model-card').filter({ hasText: 'qwen3-embedding-iq4-mungert' });
  await expect(embedding.getByRole('button', { name: 'Cancel' })).toBeVisible();
  const reconnectsBeforeHide = workspace.calls.sse;
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  Object.assign(resources.tasks['model-active'], {
    status: 'completed',
    progress: { percent: 100, message: 'Verified model download completed' },
    summary: 'downloaded model qwen3-embedding-iq4-mungert',
    updatedAt: '2026-07-22T12:30:00Z',
  });
  const model = resources.models.find((item) => item.id === 'qwen3-embedding-iq4-mungert');
  if (model !== undefined) {
    model.state = 'present';
    model.bytesDownloaded = model.sizeBytes;
  }
  await expect.poll(() => workspace.calls.sse).toBeGreaterThan(reconnectsBeforeHide);
  await expect(embedding.locator('.resource-task')).toContainText('completed');
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect(embedding.getByText('present', { exact: true })).toBeVisible();
  await expect(embedding.getByText('SHA-256 verified')).toBeVisible();
});

test('desktop session survives reload without exposing the session cookie', async ({ page }) => {
  const native = await installNativeDirectoryMock(page, ['/Volumes/Reloaded Models']);
  await openResources(page, {}, true);
  await expect.poll(() => native.exchanges).toBe(1);
  await expect(page).toHaveURL(`${frontendOrigin}/resources`);
  expect(await page.evaluate(() => document.cookie)).not.toContain(nativeTestToken);
  expect(await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain(nativeTestToken);

  await page.reload();
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const modelFolder = page.locator('.path-card').filter({ has: page.getByRole('heading', { name: 'Model folder' }) });
  await modelFolder.getByRole('button', { name: 'Browse…' }).click();
  await expect(modelFolder.getByLabel('Model folder path')).toHaveValue('/Volumes/Reloaded Models');
  expect(native.exchanges).toBe(1);
  expect(native.selections).toHaveLength(1);
  expect(native.selections[0].bearer).toBe('');
  expect(native.selections[0].cookie).toContain(`g0litellama_session=${nativeTestToken}`);
});

test('desktop recovery retains native Quit after an invalid health response', async ({ page }) => {
  await installNativeDirectoryMock(page, []);
  await mockHealth(page, ['invalid']);
  await page.goto(`/#g0token=${nativeTestToken}`);
  await expect(page.getByRole('button', { name: 'Quit', exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('button', { name: 'Quit', exact: true })).toBeVisible();
});

test('requires account creation before the workspace loads', async ({ page }) => {
  await installNativeDirectoryMock(page, []);
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page, { setupFresh: true });
  const resources = await mockResources(page, workspace);
  for (const candidate of resources.runtimes) candidate.installed = false;
  let configured = false;
  let prematureRequests = 0;
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (!configured && path.startsWith('/g0litellama/v1/') && !path.endsWith('/account') && !path.endsWith('/desktop/session')) {
      prematureRequests += 1;
    }
  });
  await page.route(`${backendOrigin}/g0litellama/v1/account`, async (route) => {
    const headers = {
      'access-control-allow-origin': frontendOrigin,
      'access-control-allow-credentials': 'true',
      'access-control-allow-headers': 'authorization',
      'access-control-allow-methods': 'GET,OPTIONS',
    };
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers });
    } else {
      await route.fulfill({ headers, json: configured ? { configured, username: 'operator' } : { configured } });
    }
  });
  await page.goto(`/#g0token=${nativeTestToken}`);
  await expect(page.getByRole('heading', { name: 'Create account' })).toBeVisible();
  await expect(page.getByLabel('Password', { exact: true })).toHaveAccessibleDescription('Use at least 8 characters.');
  await expect(page.getByRole('navigation', { name: 'Workspaces' })).toHaveCount(0);
  expect(prematureRequests).toBe(0);

  configured = true;
  await page.reload();
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: /Create account|Sign in/ })).toHaveCount(0);
  await expect(page).toHaveURL(/\/setup$/);
  const storage = page.getByRole('region', { name: 'Storage' });
  await expect(storage.getByRole('article')).toHaveCount(5);
  await expect(storage.getByText('Start the app again to apply.')).toBeVisible();
  await expect(storage.getByRole('button', { name: 'Quit', exact: true })).toBeVisible();
  await expect(storage.getByText('Run g0litellama set-password', { exact: false })).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Steps' }).getByText('Open', { exact: true })).toHaveCount(3);
});

test('keyboard-only navigation reaches every stable destination', async ({ page }) => {
  await openOnlineShell(page);
  for (const destination of [
    { name: 'Chat', description: 'Runner-targeted conversations' },
    { name: 'Benchmarks', description: 'Retrieval and latency evidence' },
    { name: 'Setup', description: 'Storage folders, host checks, and first-run steps' },
    { name: 'Resources', description: 'Models, runtimes, and host resources' },
    { name: 'System', description: 'Service readiness and maintenance' },
    { name: 'Dashboard', description: 'Hardware, runtimes, models, and active routes' },
  ]) {
    const button = page.getByRole('button', { name: destination.name, exact: true });
    await button.focus();
    await page.keyboard.press('Enter');
    const topbar = page.locator('.topbar');
    await expect(topbar.getByRole('heading', { level: 1, name: destination.name })).toBeVisible();
    await expect(topbar.getByText(destination.description, { exact: true })).toBeVisible();
    await expect(page.locator('.workspace-header, .phase-badge')).toHaveCount(0);
    await expect(page.locator('.unavailable-panel[data-state="empty"]')).toBeHidden();
  }
});

test('System replaces the phase placeholder with actionable load failure', async ({ page }) => {
  await openOnlineShell(page);
  await page.getByRole('button', { name: 'System', exact: true }).click();
  await expect(page.locator('.unavailable-panel[data-state="empty"]')).toBeHidden();
  await expect(page.locator('.system-error')).toContainText('Failed to fetch');
  await expect(page.locator('.system-error').getByRole('button', { name: 'Retry' })).toBeVisible();
});

test('Benchmarks covers every role, exact metrics, sorting, filtering, runner changes, and reconnect', async ({ page }) => {
  const { workspace, benchmarks } = await openBenchmarks(page);
  const role = benchmarks.getByLabel('Role');
  const runner = benchmarks.getByRole('combobox', { name: 'Runner', exact: true });
  await expect(role).toHaveValue('main');
  await expect(runner).toHaveValue('main-runner');
  const run = benchmarks.getByRole('button', { name: 'Run benchmark' });
  await run.click();
  await expect(benchmarks.getByRole('heading', { name: 'main-runner · main' })).toBeVisible();
  await role.selectOption('embedding');
  await expect(runner).toHaveValue('embed-runner');
  await run.click();
  await expect(benchmarks.getByRole('heading', { name: 'embed-runner · embedding' })).toBeVisible();
  await expect(benchmarks.getByText('230.40 texts/s', { exact: true })).toBeVisible();
  await role.selectOption('reranking');
  await expect(runner.locator('option')).toHaveCount(2);
  await runner.selectOption('rank-runner');
  await run.focus();
  await page.keyboard.press('Enter');
  await expect(benchmarks.getByRole('heading', { name: 'rank-runner · reranking' })).toBeVisible();
  await expect(benchmarks.getByText('0.917', { exact: true })).toBeVisible();
  await expect(benchmarks.getByText('230.40 docs/s', { exact: true })).toBeVisible();
  await expect(benchmarks.getByText(/Hit@1 finds the relevant document first/)).toBeVisible();
  await expect(benchmarks.locator('tbody tr')).toHaveCount(12);
  const rankSort = benchmarks.getByRole('button', { name: 'Rank' });
  await rankSort.focus();
  await page.keyboard.press('Enter');
  await expect(benchmarks.locator('th').filter({ hasText: 'Rank' })).toHaveAttribute('aria-sort', 'descending');
  await benchmarks.getByLabel('Filter').fill('question 12');
  await expect(benchmarks.locator('tbody tr')).toHaveCount(1);
  expect(workspace.calls.benchmarkStarts).toEqual([
    { runnerId: 'main-runner', role: 'main' },
    { runnerId: 'embed-runner', role: 'embedding' },
    { runnerId: 'rank-runner', role: 'reranking' },
  ]);
  await page.reload();
  await expect(page.getByLabel('Benchmarks workspace').getByText('0.917', { exact: true })).toBeVisible();
});

test('Benchmarks shows unready, cancel, failure, and retry recovery states', async ({ page, context }) => {
  const unready = await openBenchmarks(page, { benchmarkNoReady: true });
  await expect(unready.benchmarks.getByText(/No managed, running, healthy main runner is ready/)).toBeVisible();
  await expect(unready.benchmarks.getByRole('button', { name: 'Run benchmark' })).toBeDisabled();

  const runningPage = await context.newPage();
  const running = await openBenchmarks(runningPage, { benchmarkStatus: 'running' });
  await running.benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(running.benchmarks.getByText('5 of 12 queries complete')).toBeVisible();
  await runningPage.reload();
  await expect(runningPage.getByLabel('Benchmarks workspace').getByText('5 of 12 queries complete')).toBeVisible();
  const cancel = running.benchmarks.getByRole('button', { name: 'Cancel' });
  await cancel.focus();
  await runningPage.keyboard.press('Enter');
  await expect(running.benchmarks.getByText('cancelled', { exact: true })).toBeVisible();
  await runningPage.close();

  const retryPage = await context.newPage();
  const retry = await openBenchmarks(retryPage, { benchmarkFailOnce: true });
  await retry.benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(retry.benchmarks.getByRole('alert')).toContainText('runner upstream failed');
  await retry.benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(retry.benchmarks.getByText('0.917', { exact: true })).toBeVisible();
  await retryPage.close();
});

test('Benchmarks ignores stale initial hydration after a new run starts', async ({ page }) => {
  const { benchmarks } = await openBenchmarks(page, { benchmarkInitialGetDelayMs: 250 });
  await benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(benchmarks.getByRole('heading', { name: 'main-runner · main' })).toBeVisible();
  await page.waitForTimeout(300);
  await expect(benchmarks.getByRole('heading', { name: 'main-runner · main' })).toBeVisible();
});

test('launch modal keeps dependent role-model state, advanced profiles, and exact copy server-owned', async ({ page, context }) => {
  const fixture = await openLaunch(page);
  const launch = page.getByLabel('Launch Runner workspace');
  await expect(launch.getByLabel('Role', { exact: true })).toHaveValue('main');
  await expect(launch.getByLabel('Local model', { exact: true })).toHaveValue('qwen-main');
  await expect(launch.getByRole('heading', { name: 'Choose runtime and device' })).toBeVisible();
  await expect(launch.getByLabel('Runtime', { exact: true })).toHaveText('llama.cpp');

  await launch.getByLabel('Role', { exact: true }).selectOption('embedding');
  await launch.getByLabel('Local model', { exact: true }).selectOption('qwen-embed');
  await expect(launch.getByRole('heading', { name: 'Choose runtime and device' })).toBeVisible();
  await expect(launch.getByLabel('Runtime', { exact: true })).toHaveText('llama.cpp');
  await expect(launch.getByLabel('Role', { exact: true })).toHaveValue('embedding');
  await expect(launch.getByLabel('Local model', { exact: true })).toHaveValue('qwen-embed');

  await launch.getByLabel('Role', { exact: true }).selectOption('main');
  await launch.getByLabel('Local model', { exact: true }).selectOption('qwen-main');
  await expect(launch.getByLabel('Runtime', { exact: true })).toHaveText('llama.cpp');
  await launch.getByLabel('Backend', { exact: true }).selectOption('openvino');
  await expect(launch.getByLabel('Installed variant').locator('option[value="openvino"]')).toHaveAttribute('disabled', '');
  await launch.getByLabel('Backend', { exact: true }).selectOption('metal');
  await launch.getByLabel('Installed variant').selectOption('macos-arm64');
  await expect(launch.getByLabel('Device', { exact: true })).toHaveValue('Metal');
  await expect(launch.getByLabel('Device', { exact: true }).locator('option[value=""]')).toHaveCount(0);
  await launch.getByText(/Advanced options/).click();
  await expect(launch.getByText(/Advanced options/)).toContainText('2');
  await expect(launch.getByLabel('host')).toHaveCount(0);
  await expect(launch.getByText('Remove catalog default')).toHaveCount(2);
  await launch.getByLabel('ctx-size').fill('8192');
  await launch.getByLabel('Offload').selectOption('offload-all');
  await launch.getByRole('button', { name: 'Save profile' }).click();
  await expect(launch.getByText('Selected profile saved.')).toBeVisible();
  expect(fixture.launch.calls.profileSaves.at(-1)).toMatchObject({ runtime: 'llamacpp', backend: 'metal', role: 'main', optionOverrides: { 'ctx-size': '8192' } });
  expect(fixture.launch.calls.profileSaves.at(-1)).not.toHaveProperty('selection');
  expect(fixture.launch.calls.profileSaves.at(-1)).not.toHaveProperty('port');

  await launch.getByRole('button', { name: 'Reset selected profile' }).click();
  await expect(launch.getByText('Selected profile reset to server defaults.')).toBeVisible();
  expect(fixture.launch.calls.profileResets.at(-1)).toEqual({ runtime: 'llamacpp', backend: 'metal', device: 'Metal', role: 'main' });
  await expect(launch.getByLabel('ctx-size')).toHaveValue('');
  await expect(launch.getByLabel('Offload')).toHaveValue('fit-to-memory');
  await launch.getByLabel('Device', { exact: true }).selectOption('Metal.1');
  await expect(launch.getByLabel('ctx-size')).toHaveValue('2048');
  await expect(launch.getByLabel('Offload')).toHaveValue('offload-all');
  await launch.getByLabel('Device', { exact: true }).selectOption('Metal.2');
  await expect(launch.getByLabel('ctx-size')).toHaveValue('');
  await expect(launch.getByLabel('Offload')).toHaveValue('fit-to-memory');
  await launch.getByLabel('Device', { exact: true }).selectOption('Metal.1');
  await expect(launch.getByLabel('ctx-size')).toHaveValue('2048');
  await launch.getByLabel('Device', { exact: true }).selectOption('Metal');
  await expect(launch.getByLabel('ctx-size')).toHaveValue('');
  expect(fixture.launch.discovery.profiles).toContainEqual(expect.objectContaining({
    device: 'Metal.1', role: 'main', optionOverrides: { 'ctx-size': '2048' },
  }));
  await launch.getByLabel('ctx-size').fill('8192');
  await launch.getByLabel('Offload').selectOption('offload-all');
  await expect(launch.getByRole('heading', { name: 'Review the server plan' })).toBeVisible();
  await expect(launch.getByLabel('Plan warnings')).toContainText('Offload all');
  await expect(launch.locator('.launch-summary').getByText('9485', { exact: true })).toBeVisible();
  await expect(launch.getByLabel('Exact command preview').locator('code')).toContainText("'--port' '9485'");
  expect(fixture.launch.calls.plans.at(-1)).toMatchObject({ modelId: 'qwen-main', optionOverrides: { 'ctx-size': '8192' }, offloadMode: 'offload-all' });
  expect(fixture.launch.calls.plans.at(-1)).not.toHaveProperty('selection');

  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: frontendOrigin });
  await launch.getByRole('button', { name: 'Copy command' }).click();
  await expect(launch.getByText('Command copied.')).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("'/safe/llama-server' '--host' '127.0.0.1' '--port' '9485'");
});

test('launch renders LiteRT discovery options without runtime-specific duplicate controls', async ({ page }) => {
	const fixture = await openLaunchForRuntime(page, 'litert');
	const launch = page.getByLabel('Launch Runner workspace');
	await launch.getByLabel('Local model', { exact: true }).selectOption('gemma-main');
	await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
	await expect(launch.getByLabel('Backend', { exact: true })).toHaveValue('gpu');
	await launch.getByText(/Advanced options/).click();

	await expect(launch.getByLabel('audio-backend')).toBeVisible();
	await expect(launch.getByLabel('thinking-budget')).toBeVisible();
	const thinking = launch.locator('.launch-option-grid article').filter({ hasText: 'Default thinking mode.' });
	const speculative = launch.locator('.launch-option-grid article').filter({ hasText: 'LiteRT-LM speculative decoding mode.' });
	const optionFilter = launch.getByLabel('Filter advanced options');
	const optionResultCount = launch.locator('.option-result-count');
	const totalOptions = await launch.locator('.launch-option-grid article').count();
	await expect(optionResultCount).toHaveText(`${totalOptions} of ${totalOptions} options shown.`);
	await optionFilter.fill(' thinking ');
	await expect(thinking).toBeVisible();
	await expect(launch.getByLabel('audio-backend')).toBeHidden();
	const filteredOptionCount = await launch.locator('.launch-option-grid article').count();
	await expect(optionResultCount).toHaveText(`${filteredOptionCount} of ${totalOptions} options shown.`);
	await optionFilter.fill('');
	await expect(thinking.getByRole('combobox', { name: 'thinking' })).toHaveCount(1);
	await launch.getByLabel('audio-backend').selectOption('npu');
	await launch.getByLabel('thinking-budget').fill('2048');
	await thinking.getByRole('combobox', { name: 'thinking' }).selectOption('false');
	await speculative.getByRole('combobox', { name: 'speculative-decoding' }).selectOption('false');
	await expect(launch.getByLabel('audio-backend')).toHaveValue('npu');
	await expect(launch.getByLabel('thinking-budget')).toHaveValue('2048');
	await expect(thinking.getByRole('combobox', { name: 'thinking' })).toHaveValue('false');
	await expect(speculative.getByRole('combobox', { name: 'speculative-decoding' })).toHaveValue('false');
	await expect.poll(() => fixture.launch.calls.plans.at(-1)?.backend).toBe('gpu');
  await expect.poll(() => fixture.launch.calls.plans.at(-1)).toMatchObject({
		runtime: 'litert', backend: 'gpu', modelId: 'gemma-main',
		optionOverrides: { 'audio-backend': 'npu', 'thinking-budget': '2048', thinking: 'false', 'speculative-decoding': 'false' },
	});
	expect(fixture.launch.calls.planResponses.at(-1)).toMatchObject({
		spec: { runtime: 'litert', backend: 'gpu', modelId: 'gemma-main', litert: { thinking: false, speculativeDecoding: false } },
	});
	await launch.getByRole('button', { name: 'Save profile' }).click();
	await expect(launch.getByText('Selected profile saved.')).toBeVisible();
	expect(fixture.launch.calls.profileSaves.at(-1)).toMatchObject({
		runtime: 'litert', backend: 'gpu', modelId: 'gemma-main',
		optionOverrides: { thinking: 'false', 'speculative-decoding': 'false' },
	});
	await expect(thinking.getByRole('combobox', { name: 'thinking' })).toHaveValue('false');
	await expect(speculative.getByRole('combobox', { name: 'speculative-decoding' })).toHaveValue('false');
});

test('LiteRT advanced controls omit GPU decode tuning and save supported CPU threads', async ({ page }) => {
	const fixture = await openLaunchForRuntime(page, 'litert');
	const launch = page.getByLabel('Launch Runner workspace');
	await launch.getByLabel('Local model', { exact: true }).selectOption('gemma-main');
	await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
	await launch.getByText(/Advanced options/).click();
	await expect(launch.getByLabel('gpu-decode-steps-per-sync')).toHaveCount(0);
	const input = launch.getByLabel('cpu-thread-count');
	await expect(input).toBeVisible();
	await input.fill('4');
	await expect.poll(() => fixture.launch.calls.plans.at(-1)?.optionOverrides).toMatchObject({
		'cpu-thread-count': '4',
	});
	await launch.getByRole('button', { name: 'Save profile' }).click();
	await expect(launch.getByText('Selected profile saved.')).toBeVisible();
	expect(fixture.launch.calls.profileSaves.at(-1)?.optionOverrides).toEqual({ 'cpu-thread-count': '4' });
	await input.fill('');
	await expect.poll(() => fixture.launch.calls.plans.at(-1)?.optionOverrides).toEqual({});
	await expect(launch.getByLabel('gpu-decode-steps-per-sync')).toHaveCount(0);
});

test('LiteRT embedding GPU controls preserve independent CPU choices across model and profile changes', async ({ page }) => {
  const fixture = await openLaunchForRuntime(page, 'litert');
  const launch = page.getByLabel('Launch Runner workspace');
  await launch.getByLabel('Role', { exact: true }).selectOption('embedding');
  await launch.getByLabel('Local model', { exact: true }).selectOption('embeddinggemma2-litert');
  await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
  await launch.getByText(/Advanced options/).click();
  const vision = launch.getByRole('checkbox', { name: 'Keep the vision encoder on CPU.' });
  const audio = launch.getByRole('checkbox', { name: 'Keep the audio encoder on CPU.' });
  await expect(vision).not.toBeChecked();
  await expect(audio).not.toBeChecked();
  await expect.poll(() => fixture.launch.calls.planResponses.at(-1)).toMatchObject({
    spec: { backend: 'gpu', litert: { visionBackend: 'gpu', audioBackend: 'gpu' } },
  });

  await vision.check();
  await expect.poll(() => fixture.launch.calls.plans.at(-1)).toMatchObject({
    optionOverrides: { 'vision-on-cpu': 'true' },
  });
  await expect.poll(() => fixture.launch.calls.planResponses.at(-1)).toMatchObject({
    spec: { litert: { visionBackend: 'cpu', audioBackend: 'gpu' } },
  });
  await audio.focus();
  await page.keyboard.press('Space');
  await expect(audio).toBeChecked();
  await expect.poll(() => fixture.launch.calls.planResponses.at(-1)).toMatchObject({
    spec: { litert: { visionBackend: 'cpu', audioBackend: 'cpu' } },
  });
  await launch.getByLabel('Local model', { exact: true }).selectOption('embeddinggemma2-440m-litert');
  await expect(vision).toBeChecked();
  await expect(audio).toHaveCount(0);
  await launch.getByLabel('Local model', { exact: true }).selectOption('embeddinggemma2-270m-litert');
  await expect(vision).toHaveCount(0);
  await expect(audio).toHaveCount(0);
  await launch.getByLabel('Local model', { exact: true }).selectOption('embeddinggemma2-litert');
  await expect(vision).toBeChecked();
  await expect(audio).toBeChecked();

  await vision.uncheck();
  await expect.poll(() => fixture.launch.calls.planResponses.at(-1)).toMatchObject({
    spec: { litert: { visionBackend: 'gpu', audioBackend: 'cpu' } },
  });
  await launch.getByRole('button', { name: 'Save profile' }).click();
  await expect(launch.getByText('Selected profile saved.')).toBeVisible();
  expect(fixture.launch.calls.profileSaves.at(-1)).toMatchObject({
    runtime: 'litert', backend: 'gpu', role: 'embedding', modelId: 'embeddinggemma2-litert',
    optionOverrides: { 'vision-on-cpu': 'false', 'audio-on-cpu': 'true' },
  });
  await launch.getByLabel('Backend', { exact: true }).selectOption('cpu');
  await expect(vision).toHaveCount(0);
  await expect(audio).toHaveCount(0);
  await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
  await expect(vision).not.toBeChecked();
  await expect(audio).toBeChecked();

  const savedProfile = fixture.launch.discovery.profiles.find((profile) => profile.runtime === 'litert' && profile.role === 'embedding');
  expect(savedProfile).toBeDefined();
  if (savedProfile === undefined) throw new Error('Saved embedding profile is missing');
  savedProfile.optionOverrides = { 'vision-on-cpu': ' TRUE ', 'audio-on-cpu': ' On ' };
  await page.getByRole('button', { name: 'Close launch modal' }).click();
  await page.getByRole('button', { name: 'Launch LiteRT-LM' }).click();
  await launch.getByLabel('Role', { exact: true }).selectOption('embedding');
  await launch.getByLabel('Local model', { exact: true }).selectOption('embeddinggemma2-litert');
  await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
  await launch.getByText(/Advanced options/).click();
  await expect(vision).toBeChecked();
  await expect(audio).toBeChecked();
});

test('stale plans replan and successful task completion opens the exact new runner', async ({ page }) => {
  const fixture = await openLaunch(page, { staleOnce: true, taskStatus: 'completed' });
  const launch = await prepareLlamaLaunch(page);
  await launch.getByRole('button', { name: 'Launch Runner' }).click();
  await expect(launch.getByRole('alert')).toContainText('plan expired or changed');
  await expect(launch.getByRole('heading', { name: 'Choose runtime and device' })).toBeVisible();
  await launch.getByRole('button', { name: 'Launch Runner' }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole('complementary', { name: 'LM-M-2 inspector' })).toBeVisible();
  expect(fixture.launch.calls.launches).toEqual([{ planId: 'opaque-plan-1' }, { planId: 'opaque-plan-2' }]);
});

test('launch response runner identity drift requires a new plan', async ({ page }) => {
  await openLaunch(page, { runnerId: 'unexpected-runner' });
  const launch = await prepareLlamaLaunch(page);
  await launch.getByRole('button', { name: 'Launch Runner' }).click();
  await expect(launch.getByRole('alert')).toContainText('did not match the planned runner');
  await expect(launch.getByRole('heading', { name: 'Choose runtime and device' })).toBeVisible();
  await expect(page).toHaveURL(/\/launch$/);
});

test('restricted recovery confirms only opaque evidence or skips to server replanning', async ({ page, context }) => {
  const confirmed = await openLaunch(page, { recovery: true });
  let launch = await prepareLlamaLaunch(page);
  let dialog = page.getByRole('dialog', { name: 'Port 9482 is occupied' });
  await expect(dialog).toContainText('Recognized g0liteLLaMa runner.');
  const confirm = dialog.getByRole('button', { name: 'Confirm cleanup' });
  await expect(confirm).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  expect(confirmed.launch.calls.recoveries).toEqual([]);
  await confirm.click();
  await expect(dialog).toBeHidden();
  expect(confirmed.launch.calls.recoveries).toEqual(['recover-once']);
  await expect(launch.getByRole('button', { name: 'Launch Runner' })).toBeEnabled();

  const skippedPage = await context.newPage();
  const skipped = await openLaunch(skippedPage, { recovery: true });
  launch = await prepareLlamaLaunch(skippedPage);
  dialog = skippedPage.getByRole('dialog', { name: 'Port 9482 is occupied' });
  await dialog.getByRole('button', { name: 'Skip and choose another port' }).click();
  await expect(dialog).toBeHidden();
  expect(skipped.launch.calls.recoveries).toEqual([]);
  expect(skipped.launch.calls.plans).toHaveLength(1);
  await expect(launch.getByRole('button', { name: 'Launch Runner' })).toBeEnabled();
  await skippedPage.close();

  const manualPage = await context.newPage();
  const manual = await openLaunch(manualPage, { recovery: true });
  launch = await prepareLlamaLaunch(manualPage);
  dialog = manualPage.getByRole('dialog', { name: 'Port 9482 is occupied' });
  await dialog.getByRole('button', { name: 'Skip and choose another port' }).click();
  await expect(dialog).toBeHidden();
  await launch.getByLabel('Choose an available port automatically').uncheck();
  await launch.getByLabel('Manual port').fill('9482');
  dialog = manualPage.getByRole('dialog', { name: 'Port 9482 is occupied' });
  await dialog.getByRole('button', { name: 'Skip and choose another port' }).click();
  await expect(dialog).toBeHidden();
  expect(manual.launch.calls.plans).toHaveLength(3);
  expect(manual.launch.calls.plans[1]).toMatchObject({ portAuto: false });
  expect(manual.launch.calls.plans.at(-1)).toMatchObject({ portAuto: true, port: 0 });
  expect(manual.launch.calls.recoveryScans).toBe(2);
  await expect(launch.getByRole('button', { name: 'Launch Runner' })).toBeEnabled();
  await manualPage.close();
});

test('launch task progress supports cancel and failure recovery without a frontend task state machine', async ({ page, context }) => {
  const running = await openLaunch(page, { taskStatus: 'running' });
  let launch = await prepareLlamaLaunch(page);
  await launch.getByRole('button', { name: 'Launch Runner' }).click();
  const task = launch.getByLabel('Launch task');
  await expect(task).toContainText('Waiting for health.');
  await expect(task.locator('progress')).toHaveAttribute('value', '38');
  await task.getByRole('button', { name: 'Cancel launch' }).click();
  await expect(task).toContainText('cancelled');
  expect((running.workspace.state.tasks.items as Record<string, { status: string }>)['launch-task'].status).toBe('cancelled');

  const failedPage = await context.newPage();
  await openLaunch(failedPage, { taskStatus: 'failed' });
  launch = await prepareLlamaLaunch(failedPage);
  await launch.getByRole('button', { name: 'Launch Runner' }).click();
  await expect(launch.getByLabel('Launch task')).toContainText('readiness probe failed');
  await launch.getByRole('button', { name: 'Review and plan again' }).click();
  await expect(launch.getByRole('heading', { name: 'Choose runtime and device' })).toBeVisible();
  await failedPage.close();
});

test('chat settings and multiline send use one fixed concrete-runner route', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page);
  await page.goto('/chat');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const chat = page.getByLabel('Chat workspace');
  const tabs = chat.getByLabel('Conversation tabs');
  await expect(tabs).toBeVisible();
  await expect(tabs.getByRole('button', { name: /^Primary session/ })).toHaveAttribute('aria-current', 'page');
  await expect(chat.locator('.chat-sessions')).toHaveCount(0);
  const tabBox = await tabs.boundingBox();
  const targetBox = await chat.locator('.chat-target').boundingBox();
  expect(tabBox).not.toBeNull();
  expect(targetBox).not.toBeNull();
  expect(tabBox!.y).toBeLessThan(targetBox!.y);
  const tabActionSizes = await tabs.locator('li').first().locator('.icon-action').evaluateAll((elements) =>
    elements.map((element) => ({ width: element.getBoundingClientRect().width, height: element.getBoundingClientRect().height })),
  );
  expect(tabActionSizes).toHaveLength(2);
  for (const size of tabActionSizes) {
    expect(size.width).toBeGreaterThanOrEqual(24);
    expect(size.height).toBeGreaterThanOrEqual(24);
  }
  const composer = chat.getByLabel('Message');
  await composer.evaluate((element) => {
    const textarea = element as HTMLTextAreaElement;
    textarea.value = 'first line\nsecond line';
    textarea.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertFromPaste', data: textarea.value }));
  });
  await expect(composer).toHaveValue('first line\nsecond line');

  const settings = chat.getByLabel('Chat settings');
  await expect(settings.getByRole('checkbox', { name: /Show reasoning/ })).toHaveCount(0);
  await settings.getByLabel('System prompt').fill('Answer from measured evidence.');
  await expect(settings.getByLabel('Concrete main runner').locator('option')).toHaveText([
    'Choose runner', 'main-runner · running', 'warming-runner · starting',
  ]);
  await expect(composer).toHaveValue('first line\nsecond line');
  await settings.getByLabel('Concrete main runner').selectOption('main-runner');
  await settings.getByLabel('Temperature').fill('0.2');
  await settings.getByLabel('Top P').fill('0.8');
  await settings.getByLabel('Max tokens').fill('128');
  const stream = settings.getByRole('checkbox', { name: /Stream response/ });
  await stream.uncheck();
  await stream.check();
  const thinking = settings.getByRole('checkbox', { name: /Enable thinking/ });
  await thinking.uncheck();
  await thinking.check();
  await expect.poll(() => fixture.calls.chatPatches.length).toBeGreaterThan(0);

  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toBeVisible();
  const reasoning = chat.locator('details.reasoning-row');
  await expect(reasoning).toHaveCount(1);
  await expect(reasoning).not.toHaveAttribute('open', '');
  await expect(reasoning.locator('summary')).toContainText('Thinking');
  await expect(reasoning.locator('pre')).toBeHidden();
  await reasoning.locator('summary').click();
  await expect(reasoning.locator('pre')).toContainText('plan safely');
  const userBox = await chat.locator('.message-user').last().boundingBox();
  const reasoningBox = await reasoning.boundingBox();
  const assistantBox = await chat.locator('.message-assistant').last().boundingBox();
  expect(userBox).not.toBeNull();
  expect(reasoningBox).not.toBeNull();
  expect(assistantBox).not.toBeNull();
  expect(reasoningBox!.y).toBeGreaterThan(userBox!.y);
  expect(reasoningBox!.y).toBeLessThan(assistantBox!.y);
  await expect.poll(() => fixture.calls.chatRequests.length).toBe(1);
  const request = fixture.calls.chatRequests[0];
  expect(request.id).toBe('main-runner');
  expect(request.body).toMatchObject({
    model: 'qwen-main', stream: true, thinking: true, temperature: 0.2, top_p: 0.8, max_tokens: 128,
    chat_template_kwargs: { enable_thinking: true },
  });
  expect(request.body.messages).toContainEqual({ role: 'system', content: 'Answer from measured evidence.' });
  expect(request.body.messages).toContainEqual({ role: 'user', content: 'first line\nsecond line' });
  expect(JSON.stringify(request.body)).not.toContain('upstream');
  expect(JSON.stringify(request.body)).not.toContain('user:pass');
});

test('LiteRT chat settings persist sampler and reasoning controls without a second thinking control', async ({ page }) => {
	await installMockWebSocket(page);
	await mockHealth(page);
	const fixture = await mockWorkspace(page, { chatRuntime: 'litert' });
	await page.goto('/chat');

	const chat = page.getByLabel('Chat workspace');
	const settings = chat.getByLabel('Chat settings');
	await expect(settings.getByLabel('Top K')).toHaveValue('24');
	await expect(settings.getByLabel('Seed')).toHaveValue('0');
	await expect(settings.getByLabel('Reasoning effort')).toHaveValue('high');
	await expect(settings.getByRole('checkbox', { name: /Enable thinking/ })).toHaveCount(0);

	await settings.getByLabel('Top K').fill('12');
	await settings.getByLabel('Seed').fill('42');
	await settings.getByLabel('Reasoning effort').selectOption('minimal');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].reasoningEffort).toBe('minimal');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].thinking).toBe(true);

	await chat.getByLabel('Message').fill('Use exact LiteRT controls.');
	await chat.getByRole('button', { name: 'Send', exact: true }).click();
	await expect.poll(() => fixture.calls.chatRequests.length).toBe(1);
	expect(fixture.calls.chatRequests[0].body).toMatchObject({
		reasoning_effort: 'minimal', top_k: 12, seed: 42, max_completion_tokens: 512,
	});
	expect(fixture.calls.chatRequests[0].body).not.toHaveProperty('thinking');
	expect(fixture.calls.chatRequests[0].body).not.toHaveProperty('max_tokens');
});

test('chat runtime switching clears LiteRT reasoning effort without restoring stale state', async ({ page }) => {
	await installMockWebSocket(page);
	await mockHealth(page);
	const fixture = await mockWorkspace(page, { chatRuntime: 'litert' });
	await page.goto('/chat');

	const settings = page.getByLabel('Chat settings');
	const runner = settings.getByLabel('Concrete main runner');
	await expect(settings.getByLabel('Reasoning effort')).toHaveValue('high');
	await runner.selectOption('warming-runner');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].reasoningEffort).toBe('');
	await expect(settings.getByRole('checkbox', { name: /Enable thinking/ })).toBeVisible();
	const llamaPatch = fixture.calls.chatPatches.at(-1)?.body;
	expect(llamaPatch).toMatchObject({ runnerId: 'warming-runner', reasoningEffort: '' });

	await runner.selectOption('main-runner');
	await expect(settings.getByLabel('Reasoning effort')).toHaveValue('');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].runnerId).toBe('main-runner');
	expect(fixture.chatState.sessions['chat-1'].reasoningEffort).toBe('');
});

test('invalid Top K and Seed edits preserve committed values until correction or deliberate clearing', async ({ page }) => {
	await installMockWebSocket(page);
	await mockHealth(page);
	const fixture = await mockWorkspace(page, { chatRuntime: 'litert' });
	await page.goto('/chat');

	const settings = page.getByLabel('Chat settings');
	const topK = settings.getByLabel('Top K');
	const seed = settings.getByLabel('Seed');
	const patchCount = fixture.calls.chatPatches.length;
	await topK.fill('0');
	await seed.fill('-1');
	await expect(topK).toHaveValue('0');
	await expect(seed).toHaveValue('-1');
	await expect(topK).toHaveAttribute('aria-invalid', 'true');
	await expect(seed).toHaveAttribute('aria-invalid', 'true');
	await expect(topK).toHaveAttribute('aria-describedby', 'chat-top-k-error');
	await expect(seed).toHaveAttribute('aria-describedby', 'chat-seed-error');
	await expect(settings.getByText('Top K must be a positive integer.')).toHaveAttribute('aria-live', 'polite');
	await expect(settings.getByText('Seed must be a non-negative integer.')).toHaveAttribute('aria-live', 'polite');
	await page.waitForTimeout(400);
	expect(fixture.calls.chatPatches.slice(patchCount).some((call) => 'topK' in call.body || 'seed' in call.body)).toBe(false);
	expect(fixture.chatState.sessions['chat-1']).toMatchObject({ topK: 24, seed: 0 });

	await topK.fill('12');
	await seed.fill('42');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].topK).toBe(12);
	await expect.poll(() => fixture.chatState.sessions['chat-1'].seed).toBe(42);
	await expect(topK).not.toHaveAttribute('aria-invalid', 'true');
	await expect(seed).not.toHaveAttribute('aria-invalid', 'true');

	await topK.fill('');
	await seed.fill('');
	await expect.poll(() => fixture.chatState.sessions['chat-1'].topK).toBeUndefined();
	await expect.poll(() => fixture.chatState.sessions['chat-1'].seed).toBeUndefined();
});

test.describe('Retina Chat settings layout', () => {
  test.use({ deviceScaleFactor: 2 });

  test('paired numeric inputs fit the settings panel at supported logical sizes', async ({ page }) => {
    await installMockWebSocket(page);
    await mockHealth(page);
    await mockWorkspace(page, { chatRuntime: 'litert' });
    await page.goto('/chat');
    const settings = page.getByLabel('Chat settings');

    for (const viewport of [{ width: 1440, height: 917 }, { width: 1280, height: 768 }]) {
      await page.setViewportSize(viewport);
      expect(await page.evaluate(() => window.devicePixelRatio)).toBe(2);
      const panel = await settings.boundingBox();
      expect(panel).not.toBeNull();
      for (const field of ['Temperature', 'Top P', 'Top K', 'Seed']) {
        const input = await settings.getByLabel(field).boundingBox();
        expect(input).not.toBeNull();
        expect(input!.x).toBeGreaterThanOrEqual(panel!.x);
        expect(input!.x + input!.width).toBeLessThanOrEqual(panel!.x + panel!.width + 1);
      }
      expect(await settings.evaluate((element) => element.scrollWidth)).toBeLessThanOrEqual(
        await settings.evaluate((element) => element.clientWidth),
      );
    }
  });
});

test('chat preselects the healthy routed main runner for an unselected session', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatTarget: 'unselected' });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  await expect(chat.getByLabel('Chat settings').getByLabel('Concrete main runner')).toHaveValue('main-runner');
  await expect.poll(() => fixture.chatState.sessions['chat-1'].runnerId).toBe('main-runner');
});

test('two chat sends in the same tick start exactly one completion', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatStreamDelayMs: 400 });
  await page.goto('/chat');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('double enter must send once');
  await expect(chat.getByRole('button', { name: 'Send', exact: true })).toBeEnabled();

  // Both Enter presses land inside the same synchronous task, which is the window
  // before the send path reaches its first await.
  await composer.evaluate((element) => {
    const press = () => element.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    press();
    press();
  });

  await expect(chat.getByRole('button', { name: 'Abort', exact: true })).toBeVisible();
  await expect(chat.getByText('Hello from main-runner.', { exact: true }).first()).toBeVisible();
  expect(fixture.calls.chatRequests).toHaveLength(1);
  await expect(chat.getByRole('button', { name: 'Abort', exact: true })).toHaveCount(0);
  await expect(composer).toBeEnabled();
  await expect(chat.getByText('double enter must send once', { exact: true })).toHaveCount(1);
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toHaveCount(1);
  expect(fixture.calls.chatRequests).toHaveLength(1);
});

test('navigating away mid-stream keeps the generation alive and inert', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatStreamDelayMs: 700 });
  await page.goto('/chat');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('survive navigation');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.getByRole('button', { name: 'Abort', exact: true })).toBeVisible();

  // Leave chat while the completion is still streaming.
  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  await expect(page.locator('.topbar').getByRole('heading', { name: 'Dashboard', exact: true })).toBeVisible();
  await expect(chat).toBeHidden();
  await expect(composer).toBeHidden();
  // Hidden must mean inert: no keyboard or assistive-technology reach.
  expect(await chat.evaluate((node) => node.closest('[inert]') !== null)).toBe(true);

  // The stream lands while the user is on another destination.
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toHaveCount(1);
  await expect(chat.getByRole('button', { name: 'Abort', exact: true })).toHaveCount(0);

  await page.getByRole('button', { name: 'Chat', exact: true }).click();
  await expect(chat).toBeVisible();
  await expect(chat.locator('.chat-message.status-final').filter({ hasText: 'Hello from main-runner.' })).toBeVisible();
  await expect(chat.getByText('survive navigation', { exact: true })).toHaveCount(1);
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toHaveCount(1);
  expect(fixture.calls.chatRequests).toHaveLength(1);
});

test('chat clear empties the active transcript through a revision-checked patch', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page);
  await page.goto('/chat');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  const chat = page.getByLabel('Chat workspace');
  const transcriptText = 'This session targets one concrete runner without changing routes.';
  await expect(chat.getByText(transcriptText, { exact: true })).toBeVisible();
  const clear = chat.getByRole('button', { name: 'Clear', exact: true });
  await expect(clear).toBeEnabled();
  await clear.click();
  await expect
    .poll(() => fixture.calls.chatPatches.filter((patch) => Array.isArray(patch.body.messages) && patch.body.messages.length === 0).length)
    .toBeGreaterThan(0);
  await expect(chat.getByText(transcriptText, { exact: true })).toHaveCount(0);
  await expect(clear).toBeDisabled();
});

test('chat session create select rename and confirmed close converge', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page);
  await page.goto('/chat');
  await expect(page.getByLabel('Chat workspace')).toBeVisible();
  await page.getByRole('button', { name: 'New chat' }).click();
  await expect(page.getByRole('heading', { name: 'Chat 3', exact: true })).toBeVisible();
  expect(fixture.calls.chatCreates).toBe(1);

  const renameTrigger = page.getByRole('button', { name: 'Rename Chat 3' });
  await renameTrigger.click();
  const rename = page.getByRole('dialog', { name: 'Rename chat' });
  await expect(rename.getByLabel('Session label')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(renameTrigger).toBeFocused();
  await renameTrigger.click();
  await rename.getByLabel('Session label').fill('Release investigation');
  await rename.getByRole('button', { name: 'Save name' }).click();
  await expect(page.getByRole('heading', { name: 'Release investigation', exact: true })).toBeVisible();

  const closeTrigger = page.getByRole('button', { name: 'Close Release investigation' });
  await closeTrigger.click();
  const close = page.getByRole('dialog', { name: 'Close Release investigation?' });
  await close.getByRole('button', { name: 'Keep chat' }).click();
  await expect(closeTrigger).toBeFocused();
  await expect(page.getByRole('heading', { name: 'Release investigation', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Close Release investigation' }).click();
  await page.getByRole('dialog', { name: 'Close Release investigation?' }).getByRole('button', { name: 'Close chat' }).click();
  await expect(page.getByText('Release investigation', { exact: true })).toHaveCount(0);
  expect(fixture.calls.chatDeletes).toHaveLength(1);

  const research = page.getByRole('button', { name: /Research notes/ }).first();
  await research.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Research notes', exact: true })).toBeVisible();
  expect(fixture.calls.chatSelects.at(-1)?.id).toBe('chat-2');
});

test('missing stopped and incompatible chat targets preserve draft and routes', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatTarget: 'missing' });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('draft must survive target recovery');
  await expect(chat.locator('.chat-recovery')).toContainText('missing-runner is no longer registered');
  await expect(chat.getByRole('button', { name: 'Send', exact: true })).toBeDisabled();

  const runner = chat.getByLabel('Chat settings').getByLabel('Concrete main runner');
  await runner.selectOption('warming-runner');
  await expect(chat.locator('.chat-recovery')).toContainText('warming-runner is starting');
  await chat.getByRole('button', { name: 'Start chosen runner' }).click();
  await expect.poll(() => fixture.calls.actions.filter((value) => value === 'warming-runner:start').length).toBe(1);
  await expect(runner.locator('option[value="embed-runner"]')).toHaveCount(0);
  await runner.selectOption('main-runner');
  await expect(chat.locator('.chat-recovery')).toHaveCount(0);
  await expect(composer).toHaveValue('draft must survive target recovery');
  expect(fixture.runnerState.routes).toEqual({ main: 'main-runner', embedding: 'embed-runner', reranking: 'remote-rerank' });
});

test('legacy non-main Chat keeps history until explicit main runner selection', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatTarget: 'legacy' });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('keep this draft');
  await expect(chat.locator('.chat-recovery')).toContainText('Legacy embedding target requires a main runner');
  await expect(chat.getByText('Summarize the local runner contract.')).toBeVisible();
  await expect(chat.getByRole('button', { name: 'Send', exact: true })).toBeDisabled();
  expect(fixture.chatState.sessions['chat-1'].targetRole).toBe('embedding');
  const runner = chat.getByLabel('Chat settings').getByLabel('Concrete main runner');
  await expect(runner.locator('option[value="embed-runner"]')).toHaveCount(0);
  await runner.selectOption('main-runner');
  await expect(chat.locator('.chat-recovery')).toHaveCount(0);
  await expect(composer).toHaveValue('keep this draft');
  await expect(chat.getByText('Summarize the local runner contract.')).toBeVisible();
  await expect.poll(() => fixture.calls.chatPatches.some(({ body }) => body.targetRole === 'main' && body.runnerId === 'main-runner')).toBe(true);
});

test('chat abort marks partial output and a later stream continues while hidden', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatStreamDelayMs: 600 });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('abort this generation');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect.poll(() => fixture.calls.chatRequests.length).toBe(1);
  await chat.getByRole('button', { name: 'Abort', exact: true }).click();
  await expect(chat.getByRole('alert')).toContainText('partial output is marked interrupted');
  await expect(chat.locator('.chat-message.status-interrupted')).toBeVisible();

  await composer.fill('continue through hide and show');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toBeVisible();
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect(chat.locator('.chat-message.status-final').filter({ hasText: 'Hello from main-runner.' })).toBeVisible();
  expect(fixture.calls.chatRequests).toHaveLength(2);
});

test('chat clean EOF before DONE retains partial output as an error', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  await mockWorkspace(page, { chatOmitDone: true });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  await chat.getByLabel('Message').fill('exercise truncated stream');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.getByRole('alert')).toContainText('ended before [DONE]');
  const partial = chat.locator('.chat-message.status-error').filter({ hasText: 'Hello from main-runner.' });
  await expect(partial).toBeVisible();
  await expect(partial).toContainText('error');
});

test('chat stale writes and SSE replay preserve local draft without duplicate messages', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatConflictOnce: true, chatSSEUpdate: true });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('locally edited unsent draft');
  await chat.getByLabel('Chat settings').getByLabel('System prompt').fill('Locally edited system prompt.');
  await expect(page.getByLabel('Local feedback')).toContainText('Chat changed in another client');
  await expect(composer).toHaveValue('locally edited unsent draft');
  await expect(chat.getByText('Remote conflict update.', { exact: true })).toHaveCount(1);
  await expect(chat.getByText('Remote SSE update.', { exact: true })).toHaveCount(1);
  await expect(composer).toHaveValue('locally edited unsent draft');
  await expect.poll(() => fixture.calls.chatPatches.length).toBeGreaterThanOrEqual(2);
  expect(fixture.calls.chatPatches[0].body.expectedRevision).toBe(3);
  expect(Number(fixture.calls.chatPatches[1].body.expectedRevision)).toBeGreaterThan(3);
});

test('chat rebases a concurrent initial-send conflict without dropping the prompt', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { chatConflictOnce: true, chatConflictOnMessages: true });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  await chat.getByLabel('Message').fill('prompt survives initial CAS conflict');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.getByText('Hello from main-runner.', { exact: true })).toBeVisible();
  await expect(chat.getByText('Remote conflict update.', { exact: true })).toHaveCount(1);
  await expect.poll(() => fixture.calls.chatRequests.length).toBe(1);
  expect(fixture.calls.chatRequests[0].body.messages).toContainEqual({ role: 'user', content: 'prompt survives initial CAS conflict' });
});

test('chat runner recovery after a send conflict preserves remote history and restores only the local draft', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, {
    chatConflictOnce: true,
    chatConflictOnMessages: true,
    chatRunnerFailure: true,
  });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  const composer = chat.getByLabel('Message');
  await composer.fill('retry after runner recovery');
  await chat.getByRole('button', { name: 'Send', exact: true }).click();
  await expect(chat.getByRole('alert')).toContainText('selected runner unavailable');
  await expect(composer).toHaveValue('retry after runner recovery');
  await expect(chat.getByText('Remote conflict update.', { exact: true })).toHaveCount(1);
  await expect(chat.getByLabel('Transcript').getByText('retry after runner recovery', { exact: true })).toHaveCount(0);
  await expect.poll(() => fixture.chatState.sessions['chat-1'].draft).toBe('retry after runner recovery');
  expect(fixture.chatState.sessions['chat-1'].messages.map((message) => message.content)).toContain('Remote conflict update.');
  expect(fixture.chatState.sessions['chat-1'].messages.map((message) => message.content)).not.toContain('retry after runner recovery');
});

test('chat renders only the bounded transcript window without truncating canonical count', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  await mockWorkspace(page, { chatTranscriptMessages: 620 });
  await page.goto('/chat');
  const chat = page.getByLabel('Chat workspace');
  await expect(chat.locator('.chat-message')).toHaveCount(500);
  await expect(chat.getByText('620 messages', { exact: false })).toBeVisible();
  await expect(chat.getByText('bounded transcript 619', { exact: true })).toBeVisible();
  await expect(chat.getByText('bounded transcript 0', { exact: true })).toHaveCount(0);
});

test('backend failures stay explicit while active route models remain selectable', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  await mockWorkspace(page, { backendState: 'missing', modelState: 'missing' });
  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  await expect(page.locator('.runtime-ledger').filter({ hasText: 'llama.cpp' }).locator('li.muted')).toContainText('missing');
  await expect(page.locator('.runtime-ledger').filter({ hasText: 'llama.cpp' }).locator('li.unsupported')).toContainText('openvino');
  await expect(page.getByLabel('Main agent model').locator('option')).toHaveCount(2);
  await expect(page.getByLabel('Main agent model')).toHaveValue('qwen-main');
});

test('all runtime and runner failures stay visible without extra dashboard panels', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  await mockWorkspace(page, { allRecoveryFailures: true });
  await page.goto('/');
  await expect(page).toHaveURL(/\/setup$/);
  await page.getByRole('button', { name: 'Dashboard', exact: true }).click();
  await expect(page.locator('.dashboard-tile')).toHaveCount(2);
  const runtimeRows = await page.locator('.runtime-ledger').evaluateAll((sections) =>
    sections.map((section) => section.getBoundingClientRect().top),
  );
  const roleRows = await page.locator('.role-ledger').evaluateAll((sections) =>
    sections.map((section) => section.getBoundingClientRect().top),
  );
  expect(new Set(runtimeRows.map(Math.round)).size).toBe(1);
  expect(new Set(roleRows.map(Math.round)).size).toBe(1);
  await expect(page.getByRole('heading', { name: 'Reranking' })).toBeVisible();
  await expect(page.locator('.runtime-ledger').filter({ hasText: 'llama.cpp' })).toContainText('missing');
  await expect(page.locator('.runners-ledger')).toContainText('cuda12');
});

test('runner actions stay visible and inspector yields table width', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await openOnlineShell(page);

  const tableWrap = page.locator('.runners-ledger .runner-table-wrap');
  const inspector = page.locator('.runners-ledger .runner-inspector');
  const restart = tableWrap.getByRole('button', { name: 'Restart broken-runner' });
  const remove = tableWrap.getByRole('button', { name: 'Delete broken-runner' });
  const [tableBox, inspectorBox, restartBox, removeBox] = await Promise.all([
    tableWrap.boundingBox(),
    inspector.boundingBox(),
    restart.boundingBox(),
    remove.boundingBox(),
  ]);

  expect(tableBox).not.toBeNull();
  expect(inspectorBox).not.toBeNull();
  expect(restartBox).not.toBeNull();
  expect(removeBox).not.toBeNull();
  expect(inspectorBox!.y).toBeGreaterThanOrEqual(tableBox!.y + tableBox!.height - 1);
  expect(restartBox!.x).toBeGreaterThanOrEqual(tableBox!.x);
  expect(removeBox!.x + removeBox!.width).toBeLessThanOrEqual(tableBox!.x + tableBox!.width);

  await page.setViewportSize({ width: 2560, height: 1440 });
  const [wideTableBox, wideInspectorBox] = await Promise.all([
    tableWrap.boundingBox(),
    inspector.boundingBox(),
  ]);
  expect(wideTableBox).not.toBeNull();
  expect(wideInspectorBox).not.toBeNull();
  expect(wideInspectorBox!.x).toBeGreaterThanOrEqual(wideTableBox!.x + wideTableBox!.width - 1);
});

test('dashboard and runners use real projections and REST-only controls', async ({ page }) => {
  await openOnlineShell(page);
  await expect(page.getByRole('heading', { name: 'This machine' })).toBeVisible();
  await expect(page.getByLabel('Main agent runtime')).toHaveValue('llamacpp');
  await expect(page.getByLabel('Main agent model')).toHaveValue('qwen-main');
  await expect(page.locator('.role-ledger[data-role="main"]').getByRole('button', { name: 'Active' })).toBeDisabled();
  await expect(page.locator('.role-ledger[data-role="reranking"]')).toContainText('Route: remote-rerank');
  await expect(page.locator('.runners-ledger')).toContainText('main-runner');
  await expect(page.locator('.runners-ledger')).toContainText('remote-rerank');
  await page.getByRole('button', { name: 'warming-runner', exact: true }).click();
  const dashboardRouteRequest = page.waitForRequest((request) => request.url().endsWith('/runners/warming-runner/route'));
  await page.getByRole('complementary', { name: 'warming-runner inspector' }).getByRole('button', { name: 'Route' }).click();
  expect((await dashboardRouteRequest).postDataJSON()).toEqual({ role: 'main' });
  await page.locator('.topbar').getByRole('button', { name: 'Open Activity & Logs' }).click();
  const cancelRequest = page.waitForRequest((request) => request.url().endsWith('/tasks/task-1/cancel'));
  await page.locator('.drawer-task').getByRole('button', { name: 'Cancel' }).click();
  expect((await cancelRequest).method()).toBe('POST');
  await expect(page.locator('.sr-only[role="status"]')).toContainText('Task task-1 is cancelled.');
  await page.locator('.topbar').getByRole('button', { name: 'Close Activity & Logs' }).click();

  const runnerTable = page.getByLabel('Runners');
  const restartRowAction = runnerTable.getByRole('button', { name: 'Restart main-runner', exact: true });
  const stopRowAction = runnerTable.getByRole('button', { name: 'Stop main-runner', exact: true });
  const deleteRowAction = runnerTable.getByRole('button', { name: 'Delete broken-runner', exact: true });
  await expect(restartRowAction).toBeEnabled();
  await expect(stopRowAction).toBeEnabled();
  await expect(runnerTable.getByRole('button', { name: 'Delete main-runner', exact: true })).toHaveCount(0);
  await expect(runnerTable.getByRole('button', { name: 'Restart broken-runner', exact: true })).toBeEnabled();
  await expect(deleteRowAction).toBeEnabled();
  await expect(runnerTable.getByRole('button', { name: 'Stop broken-runner', exact: true })).toHaveCount(0);
  await expect(runnerTable.getByRole('button', { name: 'Restart remote-rerank', exact: true })).toHaveCount(0);
  await expect(runnerTable.getByRole('button', { name: 'Delete remote-rerank', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const inspector = page.getByRole('complementary', { name: 'main-runner inspector' });
  await expect(inspector).toBeVisible();
  await expect(inspector).toContainText('Managed port 9482');
  const startRequest = page.waitForRequest((request) => request.url().endsWith('/runners/main-runner/start'));
  await inspector.getByRole('button', { name: 'Start', exact: true }).click();
  expect((await startRequest).method()).toBe('POST');
  await expect(inspector.getByRole('button', { name: 'Stop', exact: true })).toBeEnabled();
  const stopRequest = page.waitForRequest((request) => request.url().endsWith('/runners/main-runner/stop'));
  await inspector.getByRole('button', { name: 'Stop', exact: true }).click();
  expect((await stopRequest).method()).toBe('POST');
  const restartRequest = page.waitForRequest((request) => request.url().endsWith('/runners/main-runner/restart'));
  await restartRowAction.click();
  expect((await restartRequest).method()).toBe('POST');
  await expect(inspector.getByRole('button', { name: 'Route', exact: true })).toBeEnabled();
  const routeRequest = page.waitForRequest((request) => request.url().endsWith('/runners/main-runner/route'));
  await inspector.getByRole('button', { name: 'Route', exact: true }).click();
  expect((await routeRequest).postDataJSON()).toEqual({ role: 'main' });
  await expect(inspector.getByRole('button', { name: 'Edit', exact: true })).toBeEnabled();
  await inspector.getByRole('button', { name: 'Edit', exact: true }).click();
  await page.getByLabel('Model ID').fill('qwen-main-updated');
  await inspector.getByLabel('Host').fill('127.0.0.1');
  // An out-of-range port is rejected client-side before any request is issued.
  await inspector.getByLabel('Port', { exact: true }).fill('70000');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(inspector.getByText('Port must be a whole number between 1 and 65535.')).toBeVisible();
  await inspector.getByLabel('Port', { exact: true }).fill('9600');
  await inspector.getByLabel('Restart policy').selectOption('on-failure');
  await inspector.getByLabel('Command-line override').fill('llama-server --port 9600');
  const patchRequest = page.waitForRequest((request) => request.url().endsWith('/runners/main-runner') && request.method() === 'PATCH');
  await page.getByRole('button', { name: 'Save changes' }).click();
  expect((await patchRequest).postDataJSON()).toMatchObject({
    modelId: 'qwen-main-updated', backend: 'metal', device: 'GPU.0',
    host: '127.0.0.1', port: 9600, restartPolicy: 'on-failure', commandLine: 'llama-server --port 9600',
  });
  await expect(inspector).toContainText('--token=[redacted]');
  await expect(inspector).not.toContainText('user:pass');
  await expect(inspector).not.toContainText('token=secret');
  const closeTrigger = deleteRowAction;
  await closeTrigger.click();
  await expect(page.getByRole('dialog', { name: 'Close broken-runner?' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Keep runner' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(closeTrigger).toBeFocused();
  await closeTrigger.click();
  const closeRequest = page.waitForRequest((request) => request.url().endsWith('/runners/broken-runner/close'));
  await page.getByRole('button', { name: 'Close runner' }).click();
  expect((await closeRequest).method()).toBe('POST');

  await page.getByRole('button', { name: 'remote-rerank', exact: true }).click();
  await expect(page.getByRole('complementary', { name: 'remote-rerank inspector' })).toContainText('External endpoint hidden');
  await expect(page.getByRole('button', { name: 'Start', exact: true })).toBeDisabled();
  await expect(page.getByText(/External runner: lifecycle and configuration controls are unavailable/)).toBeVisible();
});

test('dashboard runtime and model selectors populate each other and prefill launch', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  await mockLaunch(page, workspace);
  await page.goto('/');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();

  const main = page.locator('.role-ledger[data-role="main"]');
  await expect(main.getByLabel('Main agent runtime')).toHaveValue('llamacpp');
  await expect(main.getByLabel('Main agent model')).toHaveValue('qwen-main');
  await main.getByRole('button', { name: 'Clear Main agent selection' }).first().click();
  await main.getByLabel('Main agent model').selectOption('gemma-main');
  await expect(main.getByLabel('Main agent runtime')).toHaveValue('litert');
  await main.getByRole('button', { name: 'Start' }).click();

  const launch = page.getByLabel('Launch Runner workspace');
  await expect(launch.getByLabel('Runtime', { exact: true })).toHaveText('LiteRT-LM');
  await expect(launch.getByLabel('Local model', { exact: true })).toHaveValue('gemma-main');
  await expect(launch.getByRole('button', { name: 'Advanced options' })).toBeDisabled();
  await page.getByRole('button', { name: 'Close launch modal' }).click();

  await main.getByRole('button', { name: 'Clear Main agent selection' }).first().click();
  await main.getByLabel('Main agent runtime').selectOption('llamacpp');
  await expect(main.getByLabel('Main agent model')).toHaveValue('qwen-main');
  await expect(main.getByRole('button', { name: 'Active' })).toBeDisabled();
});

test('missing runtime pill opens the focused installer', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const workspace = await mockWorkspace(page);
  const launch = await mockLaunch(page, workspace);
  await mockResources(page, workspace);
  const liteRT = launch.discovery.runtimes.find((runtime) => runtime.id === 'litert')!;
  liteRT.installed = false;
  liteRT.ready = false;
  await page.goto('/');

  await page.getByRole('button', { name: 'Install LiteRT-LM' }).click();
  await expect(page).toHaveURL(/\/resources$/);
  await expect(page.locator('.resource-card.runtime-focus[data-runtime-kind="litert"]')).toBeVisible();
});

test('runner mutation failure stays near its control with recovery guidance', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  await mockWorkspace(page, { failAction: 'restart' });
  await page.goto('/runners');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const inspector = page.getByRole('complementary', { name: 'main-runner inspector' });
  await inspector.getByRole('button', { name: 'Restart', exact: true }).click();
  await expect(inspector.getByRole('alert')).toContainText('restart rejected by fixture');
  await expect(inspector.getByRole('alert')).toContainText('then retry the control');
  await expect(page.getByLabel('Local feedback')).toContainText('restart rejected by fixture');
});

test('runner operations converge once and stale selection clears without retargeting', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { actionDelayMs: 250, removeOnClose: true });
  await page.goto('/runners');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const inspector = page.getByRole('complementary', { name: 'main-runner inspector' });
  await inspector.getByRole('button', { name: 'Start', exact: true }).click();
  await expect(inspector.getByRole('button', { name: 'Start', exact: true })).toBeDisabled();
  await expect(inspector.getByRole('button', { name: 'Stop', exact: true })).toBeDisabled();
  expect(fixture.calls.actions.filter((value) => value === 'main-runner:start')).toHaveLength(1);
  await expect(inspector.getByRole('button', { name: 'Close', exact: true })).toBeEnabled();
  await inspector.getByRole('button', { name: 'Close', exact: true }).click();
  await page.getByRole('button', { name: 'Close runner' }).click();
  await expect(page.getByRole('complementary', { name: 'main-runner inspector' })).toBeHidden();
  await expect(page.getByText('Select a runner for real configuration and control evidence.')).toBeVisible();
  await page.locator('.topbar').getByRole('button', { name: 'Open Activity & Logs' }).click();
  await expect(page.getByLabel('Local feedback').getByText('Runner main-runner is no longer present. Selection cleared.')).toBeVisible();
  await expect(page.getByRole('complementary', { name: 'remote-rerank inspector' })).toBeHidden();
});

test('SSE replay, targeted convergence, and WebSocket logs stay bounded and controllable', async ({ page }) => {
  await installMockWebSocket(page);
  await mockHealth(page);
  const fixture = await mockWorkspace(page, { sseAction: { id: 'start/task', type: 'runner:start', source: 'api', payload: { runnerId: 'main-runner' } } });
  await page.goto('/');
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();
  await page.locator('.topbar').getByRole('button', { name: 'Open Activity & Logs' }).click();
  await expect.poll(() => fixture.calls.sse).toBeGreaterThanOrEqual(2);
  await expect.poll(() => fixture.calls.runners).toBeGreaterThanOrEqual(2);
  await expect.poll(() => fixture.calls.status).toBeGreaterThanOrEqual(2);
  await expect.poll(() => fixture.calls.tasks).toBeGreaterThanOrEqual(1);
  const durableEvent = page.locator('.durable-event-list').getByRole('button');
  await expect(durableEvent.getByText('runner:start', { exact: true })).toHaveCount(1);
  const durableEventRows = await durableEvent.locator('time, strong, small').evaluateAll((items) => items.map((item) => Math.round(item.getBoundingClientRect().y)));
  expect(Math.max(...durableEventRows) - Math.min(...durableEventRows)).toBeLessThanOrEqual(2);
  await durableEvent.click();
  await expect(page.locator('.event-detail')).toContainText('start/task');
  await expect(page.locator('.event-detail')).toContainText('Revision');
  await expect(page.getByText(/^SSE:/)).toHaveCount(0);
  await expect(page.getByText(/^WebSocket:/)).toHaveCount(0);

  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const rawLogs = page.getByLabel('Volatile raw logs');
  const filterToggle = rawLogs.getByRole('button', { name: 'Show raw log filters' });
  await expect(filterToggle).toHaveAttribute('aria-expanded', 'false');
  await expect(rawLogs.getByLabel('Source')).toBeHidden();
  await filterToggle.focus();
  await page.keyboard.press('Enter');
  await expect(rawLogs.getByRole('button', { name: 'Hide raw log filters' })).toHaveAttribute('aria-expanded', 'true');
  await expect(rawLogs.getByLabel('Source')).toBeVisible();
  await expect(rawLogs.getByLabel('Source')).toHaveValue('runner:main-runner');
  const runnerInspector = page.getByRole('complementary', { name: 'main-runner inspector' });
  await expect(runnerInspector.getByRole('button', { name: 'Start', exact: true })).toBeDisabled();
  await expect(runnerInspector.getByText('runnerStart · running')).toBeVisible();
  const cancelRunnerTask = page.waitForRequest((request) => request.url().endsWith('/tasks/start%2Ftask/cancel'));
  await runnerInspector.getByRole('button', { name: 'Cancel task' }).click();
  expect((await cancelRunnerTask).method()).toBe('POST');
  await expect(page.getByText(/^INFO (ready|reconnected)$/)).toBeVisible();
  await page.getByRole('button', { name: 'Pause logs' }).click();
  await page.evaluate(() => (window as typeof window & { __emitLog: (entry: unknown) => void }).__emitLog({ seq: 20, source: 'runner:main-runner', stream: 'stderr', line: 'ERROR paused sentinel' }));
  await expect(page.getByText('ERROR paused sentinel', { exact: true })).toBeHidden();
  await page.getByRole('button', { name: /Follow logs/ }).click();
  await expect(page.getByText('ERROR paused sentinel', { exact: true })).toBeVisible();
  await page.getByLabel('Volatile raw logs').getByLabel('Level').selectOption('error');
  await page.getByLabel('Volatile raw logs').getByLabel('Stream').selectOption('stderr');
  await expect(page.getByText('ERROR paused sentinel', { exact: true })).toBeVisible();
  await page.getByLabel('Volatile raw logs').getByLabel('Level').selectOption('all');
  await page.getByLabel('Volatile raw logs').getByLabel('Stream').selectOption('all');

  await page.evaluate(() => {
    const emit = (window as typeof window & { __emitLog: (entry: unknown) => void }).__emitLog;
    for (let seq = 100; seq < 601; seq += 1) emit({ seq, source: 'runner:main-runner', stream: 'stdout', line: `INFO bounded ${seq}` });
  });
  await expect(page.locator('.raw-log-list li')).toHaveCount(500);
  expect(await page.locator('.raw-log-list').evaluate((element) => element.scrollTop + element.clientHeight >= element.scrollHeight - 2)).toBe(true);
  await page.evaluate(() => (window as typeof window & { __disconnectWS: () => void }).__disconnectWS());
  await expect(rawLogs).toHaveAttribute('data-websocket-state', 'reconnecting');
  await expect.poll(() => page.evaluate(() => (window as typeof window & { __wsConnections: number }).__wsConnections)).toBeGreaterThanOrEqual(2);
  await expect(rawLogs).toHaveAttribute('data-websocket-state', 'open');
  await page.getByRole('button', { name: 'Clear logs' }).click();
  await expect(page.getByText('No buffered raw logs match these filters.')).toBeVisible();
});

test('runner sorting, selection, and inspector state work by pointer and keyboard', async ({ page }) => {
  await openOnlineShell(page);
  await expect(page.getByLabel('Runner filters')).toHaveCount(0);
  const stateSort = page.getByRole('table').getByRole('button', { name: 'State', exact: true });
  await stateSort.focus();
  await page.keyboard.press('Enter');
  const stateHeader = page.getByRole('columnheader', { name: /State/ });
  await expect(stateHeader).toHaveAttribute('aria-sort', 'ascending');
  await stateHeader.getByRole('button').click();
  await expect(stateHeader).toHaveAttribute('aria-sort', 'descending');
  await expect(page.getByRole('button', { name: 'warming-runner', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'broken-runner', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const capabilities = page.getByRole('tab', { name: 'capabilities' });
  await capabilities.click();
  await expect(capabilities).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('button', { name: 'embed-runner', exact: true }).click();
  await expect(page.getByRole('tab', { name: 'overview' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByRole('tab', { name: 'capabilities' })).toHaveCount(0);
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  const configuration = page.getByRole('tab', { name: 'configuration' });
  await configuration.click();
  await page.getByRole('button', { name: 'embed-runner', exact: true }).click();
  await expect(configuration).toHaveAttribute('aria-selected', 'true');
  await page.locator('.topbar').getByRole('button', { name: 'Open Activity & Logs' }).click();
  await page.locator('.topbar').getByRole('button', { name: 'Close Activity & Logs' }).click();
  await expect(configuration).toHaveAttribute('aria-selected', 'true');
  await configuration.focus();
  await page.setViewportSize({ width: 2560, height: 1440 });
  await expect(configuration).toBeFocused();
  await expect(page.getByRole('complementary', { name: 'embed-runner inspector' })).toBeVisible();
});

test('palette searches, escapes, restores focus, and opens loaded entities', async ({ page }) => {
  await openOnlineShell(page);
  const trigger = page.getByRole('button', { name: 'Search workspaces and actions' });
  await trigger.focus();
  await page.keyboard.press('Control+K');
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Navigate', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Actions', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Entities', exact: true })).toBeVisible();
  const input = page.getByRole('combobox', { name: 'Search commands' });
  await expect(input).toBeFocused();
  for (let index = 0; index < 10; index += 1) await page.keyboard.press('ArrowDown');
  const activeOption = page.locator('[role="option"][aria-selected="true"]');
  expect(
    await activeOption.evaluate((option) => {
      const results = option.closest('.palette-results');
      if (results === null) return false;
      const optionBounds = option.getBoundingClientRect();
      const resultsBounds = results.getBoundingClientRect();
      // `scrollIntoView({ block: 'nearest' })` can leave the option flush with a
      // container edge, so compare with a sub-pixel tolerance.
      return (
        optionBounds.top >= resultsBounds.top - 0.5 &&
        optionBounds.bottom <= resultsBounds.bottom + 0.5
      );
    }),
  ).toBe(true);
  await input.fill('Desktop service');
  await expect(page.getByRole('option', { name: /Desktop service/ })).toBeVisible();
  await input.fill('runners');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'Dashboard' })).toBeVisible();

  await trigger.focus();
  await page.keyboard.press('Control+K');
  await page.keyboard.press('Escape');
  await expect(trigger).toBeFocused();

  await page.keyboard.press('Control+K');
  await input.fill('Desktop service');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'System' })).toBeVisible();
  await expect(page.getByText('Desktop service connection', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/system$/);
});

test('invalid saved panel dimensions reset and keyboard resize persists', async ({ page }) => {
  await page.addInitScript(() => {
    const invalid = JSON.stringify({
      value: 9999,
      viewportWidth: 1920,
      viewportHeight: 1080,
      dpr: 1,
    });
    if (localStorage.getItem('g0litellama.shell.inspector-size.v1') === null) {
      localStorage.setItem('g0litellama.shell.inspector-size.v1', invalid);
    }
    if (localStorage.getItem('g0litellama.shell.log-size.v1') === null) {
      localStorage.setItem('g0litellama.shell.log-size.v1', invalid);
    }
  });
  await openOnlineShell(page);
  await page.getByRole('button', { name: 'Open inspector' }).click();
  await page.getByRole('button', { name: 'Open Activity & Logs' }).click();
  const inspector = page.locator('.inspector');
  const logs = page.locator('.activity-drawer');
  await expect(inspector).toHaveAttribute('data-width', '320');
  await expect(logs).toHaveAttribute('data-height', '216');

  await page.getByRole('button', { name: /Resize inspector/ }).focus();
  await page.keyboard.press('ArrowLeft');
  await expect(inspector).toHaveAttribute('data-width', '336');
  await page.reload();
  await expect(inspector).toHaveAttribute('data-width', '336');
});

test('Full HD layout preserves controls without horizontal overflow', async ({ page }) => {
  await openOnlineShell(page);
  await page.setViewportSize({ width: 1920, height: 1080 });
  await expect(page.locator('.inspector')).toHaveAttribute('data-mode', 'docked');
  await expect(page.getByRole('heading', { level: 1, name: 'Dashboard' })).toBeVisible();
  await expect(page.locator('.inspector')).toBeHidden();
  await expect(page.locator('.activity-drawer')).toBeHidden();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('activity actions use a vertical rail and scrollbars auto-hide globally', async ({ page }) => {
  await openOnlineShell(page);
  await page.getByRole('button', { name: 'Open Activity & Logs' }).click();
  const drawer = page.locator('.activity-drawer');
  const header = page.locator('.activity-header');
  const grid = page.locator('.activity-log-grid');
  await expect(drawer).toBeVisible();
  await page.waitForTimeout(250);
  const [drawerBox, headerBox, gridBox] = await Promise.all([
    drawer.boundingBox(),
    header.boundingBox(),
    grid.boundingBox(),
  ]);
  expect(headerBox!.width).toBeLessThanOrEqual(64);
  expect(Math.abs(gridBox!.y - drawerBox!.y)).toBeLessThanOrEqual(1);

  const actionBoxes = await header.getByRole('button').evaluateAll((buttons) =>
    buttons.map((button) => {
      const box = button.getBoundingClientRect();
      return { y: box.y, width: box.width, height: box.height };
    }),
  );
  expect(actionBoxes).toHaveLength(4);
  expect(actionBoxes.every((box) => box.width <= 40 && box.height <= 40)).toBe(true);
  expect(actionBoxes.every((box, index) => index === 0 || box.y > actionBoxes[index - 1].y)).toBe(true);

  const scroller = page.locator('.local-feedback');
  await expect(scroller).toHaveCSS('scrollbar-width', 'thin');
  await scroller.evaluate((element) => element.dispatchEvent(new Event('scroll')));
  await expect(scroller).toHaveClass(/scrollbar-active/);
  await expect(scroller).not.toHaveClass(/scrollbar-active/, { timeout: 2_500 });
});

test('frontend initialization and bounded long logs stay within soft memory ceilings', async ({ page }) => {
  const session = await page.context().newCDPSession(page);
  await session.send('Performance.enable');
  await openOnlineShell(page);
  const initialization = await page.evaluate(() => performance.getEntriesByName('g0litellama:frontend-init').at(-1)?.duration ?? -1);
  expect(initialization).toBeGreaterThanOrEqual(0);
  expect(initialization).toBeLessThan(300);
  const before = await session.send('Performance.getMetrics');
  const heapBefore = before.metrics.find((metric) => metric.name === 'JSHeapUsedSize')?.value ?? 0;
  await page.evaluate(() => {
    const emit = (window as typeof window & { __emitLog: (entry: unknown) => void }).__emitLog;
    for (let seq = 1; seq <= 5000; seq += 1) emit({ seq, source: 'runner:load', stream: 'stdout', line: `INFO long-log measurement ${seq}` });
  });
  await expect(page.locator('.raw-log-list li')).toHaveCount(500);
  const after = await session.send('Performance.getMetrics');
  const heapAfter = after.metrics.find((metric) => metric.name === 'JSHeapUsedSize')?.value ?? 0;
  const heapDelta = heapAfter - heapBefore;
  expect(heapDelta).toBeLessThan(32 * 1024 * 1024);
  if (process.env.G0LITELLAMA_PERF_OUTPUT) {
    await appendFile(process.env.G0LITELLAMA_PERF_OUTPUT, `frontend_init_ms=${initialization.toFixed(3)}\nlong_log_heap_delta_bytes=${Math.round(heapDelta)}\n`);
  }
});

test('light and dark themes retain AA text contrast and reduced motion', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await openOnlineShell(page);
  await page.getByRole('combobox', { name: 'Theme' }).selectOption('light');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  const lightColors = await page.evaluate(() => {
    const style = getComputedStyle(document.documentElement);
    return { background: style.getPropertyValue('--canvas'), foreground: style.getPropertyValue('--primary-text') };
  });
  expect(lightColors).toEqual({ background: '#f3f5fd', foreground: '#0c1021' });
  expect(contrastRatio(lightColors.background, lightColors.foreground)).toBeGreaterThanOrEqual(4.5);

  await page.getByRole('combobox', { name: 'Theme' }).selectOption('dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const darkColors = await page.evaluate(() => {
    const style = getComputedStyle(document.documentElement);
    return { background: style.getPropertyValue('--canvas'), foreground: style.getPropertyValue('--primary-text') };
  });
  expect(darkColors).toEqual({ background: '#09090b', foreground: '#fafafa' });
  expect(contrastRatio(darkColors.background, darkColors.foreground)).toBeGreaterThanOrEqual(4.5);
  await expect(page.locator('meta[name="theme-color"]')).toHaveAttribute('content', '#09090b');
  const transitionSeconds = await page.locator('.app-shell').evaluate((element) =>
    Number.parseFloat(getComputedStyle(element).transitionDuration),
  );
  expect(transitionSeconds).toBeLessThan(0.01);
});

test('every accent keeps AA contrast in both themes, persists, and stays off the role hues', async ({ page }) => {
  await openOnlineShell(page);
  const accentControl = page.getByRole('combobox', { name: 'Accent' });
  const themeControl = page.getByRole('combobox', { name: 'Theme' });
  for (const choice of ['bone', 'iris', 'peony'] as const) {
    await accentControl.selectOption(choice);
    await expect(page.locator('html')).toHaveAttribute('data-accent', choice);
    for (const mode of ['light', 'dark'] as const) {
      await themeControl.selectOption(mode);
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      const tokens = await page.evaluate(() => {
        const style = getComputedStyle(document.documentElement);
        return {
          canvas: style.getPropertyValue('--canvas').trim(),
          accent: style.getPropertyValue('--accent').trim(),
          reranking: style.getPropertyValue('--role-reranking').trim(),
        };
      });
      expect(contrastRatio(tokens.canvas, tokens.accent)).toBeGreaterThanOrEqual(4.5);
      expect(tokens.accent).not.toBe(tokens.reranking);
    }
  }
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-accent', 'peony');
});

test('supported landscape viewports fill the workspace, scale the shell, and navigate without a fade', async ({ page }) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await openOnlineShell(page);
  await closeShellPanels(page);
  const baseFont = await page.evaluate(() => Number.parseFloat(getComputedStyle(document.body).fontSize));
  await page.setViewportSize({ width: 2560, height: 1440 });
  const wide = await page.evaluate(() => {
    const workspace = document.querySelector('.workspace') as HTMLElement;
    const dashboard = document.querySelector('.dashboard-workspace') as HTMLElement;
    const style = getComputedStyle(workspace);
    return {
      font: Number.parseFloat(getComputedStyle(document.body).fontSize),
      available:
        workspace.clientWidth -
        Number.parseFloat(style.paddingLeft) -
        Number.parseFloat(style.paddingRight),
      dashboardWidth: dashboard.getBoundingClientRect().width,
    };
  });
  expect(wide.font).toBeGreaterThan(baseFont);
  expect(wide.dashboardWidth).toBeGreaterThan(wide.available - 1);

  // Navigation used to re-fade the whole workspace surface, which read as the
  // background flashing. The first child must already be opaque on first paint.
  await page.locator('.rail-item').filter({ hasText: 'Benchmarks' }).click();
  const opacity = await page.evaluate(
    () => getComputedStyle(document.querySelector('.workspace')!.firstElementChild!).opacity,
  );
  expect(opacity).toBe('1');
});

test('service disconnect reconnect and session expiry have recovery actions', async ({ page }) => {
  await mockHealth(page, ['offline', 'online'], 200);
  await page.goto('/');
  const serviceBanner = page.locator('.service-banner');
  await expect(serviceBanner.getByText('offline', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Retry service' }).click();
  await expect(serviceBanner.getByText('reconnecting', { exact: true })).toBeVisible();
  await expect(page.getByText('Service connected', { exact: true })).toBeVisible();

  const expired = await page.context().newPage();
  await mockHealth(expired);
  await expired.addInitScript((origin) => sessionStorage.setItem('g0litellama.desktop.origin', origin), backendOrigin);
  let exchanged = false;
  await mockAccount(expired, () => exchanged);
  await expired.route(`${backendOrigin}/g0litellama/v1/desktop/session`, async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({
        status: 204,
        headers: {
          'access-control-allow-origin': frontendOrigin,
          'access-control-allow-credentials': 'true',
          'access-control-allow-headers': 'content-type',
          'access-control-allow-methods': 'POST,OPTIONS',
        },
      });
      return;
    }
    expect(route.request().postDataJSON()).toEqual({ capability: 'one-time-capability' });
    exchanged = true;
    await route.fulfill({
      status: 204,
      headers: {
        'access-control-allow-origin': frontendOrigin,
        'access-control-allow-credentials': 'true',
      },
    });
  });
  await expired.goto('/');
  await expect(expired.locator('.service-banner').getByText('unauthorized', { exact: true })).toBeVisible();
  await expired.getByLabel('One-time development capability').fill('one-time-capability');
  await expired.getByRole('button', { name: 'Exchange capability' }).click();
  await expect(expired.getByText('Service connected', { exact: true })).toBeVisible();
  await expired.close();
});

test('captures fresh default, advanced, and recovery-confirm Launch screenshots', async ({ page, context }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await openLaunch(page);
  await mkdir(launchScreenshotDir, { recursive: true });
  await closeShellPanels(page);
  await page.screenshot({ path: `${launchScreenshotDir}/launch-default-1920x1080.png` });

  const launch = page.getByLabel('Launch Runner workspace');
  await launch.getByLabel('Backend', { exact: true }).selectOption('metal');
  await launch.getByLabel('Installed variant').selectOption('macos-arm64');
  await launch.getByText(/Advanced options/).click();
  await expect(launch.getByLabel('ctx-size')).toBeVisible();
  await page.screenshot({ path: `${launchScreenshotDir}/launch-advanced-1920x1080.png` });

  const recoveryPage = await context.newPage();
  await recoveryPage.emulateMedia({ reducedMotion: 'reduce' });
  await openLaunch(recoveryPage, { recovery: true });
  await prepareLlamaLaunch(recoveryPage);
  await closeShellPanels(recoveryPage);
  await expect(recoveryPage.getByRole('dialog', { name: 'Port 9482 is occupied' })).toBeVisible();
  const recoveryDialog = recoveryPage.getByRole('dialog', { name: 'Port 9482 is occupied' });
  const recoveryBox = await recoveryDialog.boundingBox();
  expect(recoveryBox).not.toBeNull();
  expect(recoveryBox!.height).toBeLessThan(520);
  await recoveryPage.screenshot({ path: `${launchScreenshotDir}/launch-recovery-confirm-1920x1080.png` });
  await recoveryPage.close();
});

test('captures Full HD and larger landscape running and result Benchmark screenshots', async ({ page, context }) => {
  await mkdir(benchmarkScreenshotDir, { recursive: true });
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const running = await openBenchmarks(page, { benchmarkStatus: 'running' });
  await closeShellPanels(page);
  await running.benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(running.benchmarks.getByText('5 of 12 queries complete')).toBeVisible();
  await page.screenshot({ path: `${benchmarkScreenshotDir}/benchmark-running-1920x1080.png` });
  await page.setViewportSize({ width: 2560, height: 1440 });
  await page.screenshot({ path: `${benchmarkScreenshotDir}/benchmark-running-2560x1440.png` });

  const resultPage = await context.newPage();
  await resultPage.emulateMedia({ reducedMotion: 'reduce' });
  const result = await openBenchmarks(resultPage);
  await closeShellPanels(resultPage);
  await result.benchmarks.getByRole('button', { name: 'Run benchmark' }).click();
  await expect(result.benchmarks.getByText('0.917', { exact: true })).toBeVisible();
  await resultPage.screenshot({ path: `${benchmarkScreenshotDir}/benchmark-result-1920x1080.png` });
  await resultPage.setViewportSize({ width: 2560, height: 1440 });
  await resultPage.screenshot({ path: `${benchmarkScreenshotDir}/benchmark-result-2560x1440.png` });
  await resultPage.close();
});

test('captures fresh Full HD review screenshots', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.setViewportSize({ width: 1920, height: 1080 });
	const workspace = await openOnlineShell(page, { chatRuntime: 'litert' });
  await mockLaunch(page, workspace);
  await mkdir(screenshotDir, { recursive: true });
	await mkdir(liteRTScreenshotDir, { recursive: true });
  await expect(page.getByRole('heading', { name: 'This machine' })).toBeVisible();
  await page.getByRole('button', { name: 'Open Activity & Logs' }).click();
  const logResizer = page.getByRole('button', { name: /Resize Activity & Logs/ });
  await logResizer.focus();
  for (let index = 0; index < 4; index += 1) await page.keyboard.press('ArrowUp');
  await page.locator('.topbar').getByRole('button', { name: 'Close Activity & Logs' }).click();
  // The shell animates `grid-template-rows` when the drawer collapses, so the
  // drawer track still measures its old height on the frame the class changes.
  // Wait for the track to reach zero before reading any box, or `boundingBox`
  // reports the pre-collapse workspace height.
  await expect(page.locator('.activity-drawer')).toBeHidden();
  await expect
    .poll(() =>
      page
        .locator('.app-shell')
        .evaluate((element) => getComputedStyle(element).gridTemplateRows.split(' ').at(-1)),
    )
    .toBe('0px');
  await expect(page.locator('.runners-ledger tbody tr')).toHaveCount(6);
  const firstRunnerRow = page.locator('.runners-ledger tbody tr').first();
  await expect(firstRunnerRow).toBeVisible();
  const firstRunnerBounds = await firstRunnerRow.boundingBox();
  const workspaceBounds = await page.locator('.workspace').boundingBox();
  expect(firstRunnerBounds).not.toBeNull();
  expect(workspaceBounds).not.toBeNull();
  expect(firstRunnerBounds!.y + firstRunnerBounds!.height).toBeLessThanOrEqual(workspaceBounds!.y + workspaceBounds!.height + 1);
  await page.screenshot({ path: `${screenshotDir}/dashboard-full-hd-1920x1080.png` });
  await page.getByRole('button', { name: 'main-runner', exact: true }).click();
  await expect(page.getByRole('complementary', { name: 'main-runner inspector' })).toBeVisible();
  await page.screenshot({ path: `${screenshotDir}/runners-full-hd-1920x1080.png` });
  await page.getByRole('button', { name: 'Delete broken-runner', exact: true }).click();
  const deleteDialog = page.getByRole('dialog', { name: 'Close broken-runner?' });
  await expect(deleteDialog).toBeVisible();
  await page.screenshot({ path: `${screenshotDir}/runners-delete-confirm-full-hd-1920x1080.png` });
  await deleteDialog.getByRole('button', { name: 'Keep runner' }).click();
  await page.getByRole('button', { name: 'Launch llama.cpp', exact: true }).click();
  let launch = page.getByLabel('Launch Runner workspace');
  await expect(launch.getByRole('heading', { name: 'Choose a role and local model' })).toBeVisible();
  await page.screenshot({ path: `${screenshotDir}/runners-launch-full-hd-1920x1080.png` });
	await page.getByRole('button', { name: 'Close launch modal' }).click();
	await page.getByRole('button', { name: 'Launch LiteRT-LM', exact: true }).click();
	launch = page.getByLabel('Launch Runner workspace');
	await launch.getByLabel('Local model', { exact: true }).selectOption('gemma-main');
	await launch.getByLabel('Backend', { exact: true }).selectOption('gpu');
	await expect(launch.getByLabel('Backend', { exact: true })).toHaveValue('gpu');
	await launch.getByText(/Advanced options/).click();
	await launch.getByLabel('thinking', { exact: true }).selectOption('false');
	await launch.getByLabel('speculative-decoding').selectOption('false');
	await expect(launch.getByLabel('thinking', { exact: true })).toHaveValue('false');
	await expect(launch.getByLabel('speculative-decoding')).toHaveValue('false');
	await page.screenshot({ path: `${liteRTScreenshotDir}/web-launch-litert-advanced-1920x1080.png`, animations: 'disabled' });
  await page.getByRole('button', { name: 'Close launch modal' }).click();
  await page.getByRole('button', { name: 'Chat', exact: true }).click();
  await expect(page.getByLabel('Chat workspace')).toBeVisible();
  const wideReasoningPane = page.locator('.reasoning-row');
  await page.getByLabel('Chat settings').evaluate((element) => { element.scrollTop = element.scrollHeight; });
  await expect(wideReasoningPane).toBeVisible();
  await page.screenshot({ path: `${screenshotDir}/chat-full-hd-1920x1080.png` });
	await page.screenshot({ path: `${liteRTScreenshotDir}/web-chat-litert-controls-1920x1080.png`, animations: 'disabled' });
});

function contrastRatio(first: string, second: string): number {
  const luminance = (hex: string): number => {
    const channels = hex.match(/[a-f\d]{2}/gi)?.map((value) => Number.parseInt(value, 16) / 255) ?? [];
    const linear = channels.map((value) =>
      value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4,
    );
    return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
  };
  const [lighter, darker] = [luminance(first), luminance(second)].sort((a, b) => b - a);
  return (lighter + 0.05) / (darker + 0.05);
}
