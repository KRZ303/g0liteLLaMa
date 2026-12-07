import { describe, expect, test } from 'bun:test';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { ApiError, createApiClient, type ApiClient } from '@/lib/api/client';
import {
  activityEvent,
  applyEventToQueries,
  applyStatusFrame,
  createQueries,
  refreshAfterEventGap,
  refreshAfterLocalChange,
  retryFailedStartupReads,
  waitForTaskResult,
} from './queries';

test('keeps up to 64 KiB of serialized event payload without changing the source event', () => {
  const atLimit = 'é'.repeat(32 * 1024 - 1);
  const overLimit = `${atLimit}é`;
  const event = { kind: 'event' as const, revision: 4, action: { id: 'sized', type: 'test', payload: atLimit } };
  expect(activityEvent(event)).toBe(event);
  event.action.payload = overLimit;
  expect(activityEvent(event)).toEqual({ ...event, action: { ...event.action, payload: 'Payload omitted (65538 bytes)' } });
  expect(event.action.payload).toBe(overLimit);
});

test('an Activity serialization failure preserves the action for query updates', () => {
  const payload = { toJSON() { throw new RangeError('Fixture serialization limit'); } };
  const event = { kind: 'event' as const, revision: 4, action: { id: 'invalid', type: 'runner:start', payload } };
  expect(activityEvent(event).action).toEqual({ ...event.action, payload: 'Payload omitted (could not be serialized)' });
  expect(event.action.payload).toBe(payload);
});

test('opens inventory, activity, and launch discovery when model collections exceed 1 MiB', async () => {
  const models = Array.from({ length: 1_200 }, (_, index) => ({
    id: String(index),
    relativePath: `${'a'.repeat(1_000)}/${index}.gguf`,
    role: 'main',
    runtime: 'llamacpp',
    state: 'present',
  }));
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async (url) => {
    const path = new URL(String(url)).pathname;
    if (path.endsWith('/models')) return Response.json({ models, inventory: models, suggestions: [] });
    if (path.endsWith('/state')) return Response.json({ revision: 1, models: { models } });
    if (path.endsWith('/launch/discovery')) return Response.json({ discovery: { models, defaultSelection: {} } });
    throw new Error(`Unexpected request path: ${path}`);
  } });
  const query = createQueries(api);
  const cache = new QueryClient();
  const [inventory, tasks, discovery] = await Promise.all([
    cache.fetchQuery(query.models), cache.fetchQuery(query.tasks), cache.fetchQuery(query.discovery),
  ]);
  expect(inventory.inventory).toHaveLength(models.length);
  expect(tasks.revision).toBe(1);
  expect(discovery.models).toHaveLength(models.length);
});

test('a peer Chat action refreshes the transcript while the Chat observer unmounts', async () => {
  let beginRead!: () => void;
  let finishRead!: (payload: unknown) => void;
  const readStarted = new Promise<void>((resolve) => { beginRead = resolve; });
  const heldRead = new Promise<unknown>((resolve) => { finishRead = resolve; });
  let reads = 0;
  const fixture = setup(() => {
    if (++reads === 1) return { sessions: { first: { id: 'first', label: 'First chat' } } };
    beginRead();
    return heldRead;
  });
  const observer = new QueryObserver(fixture.client, fixture.queries.chatSessions);
  const stop = observer.subscribe(() => {});
  await observer.refetch();
  expect(fixture.client.getQueryData(fixture.queries.chatSessions.queryKey)?.sessions).toHaveProperty('first');
  const refresh = fixture.event('chat:update-session');
  await readStarted;
  stop();
  finishRead({ sessions: {} });
  await refresh;
  expect(fixture.client.getQueryData(fixture.queries.chatSessions.queryKey)?.sessions).toEqual({});
  expect(fixture.paths).toEqual(['/g0litellama/v1/chat/sessions', '/g0litellama/v1/chat/sessions']);
});

const names = [
  'account', 'health', 'status', 'runners', 'tasks', 'models', 'runtime-installs',
  'readiness', 'discovery', 'recovery', 'hardware', 'host-configuration', 'chat-sessions', 'benchmark',
];

function setup(read: (path: string) => unknown = (path) => { throw new Error(`Unexpected request: ${path}`); }) {
  const paths: string[] = [];
  const api: ApiClient = {
    async request<T>(path: string): Promise<T> {
      paths.push(path);
      return read(path) as T;
    },
  };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
  for (const name of names) client.setQueryData([name], {});
  client.setQueryData(['tasks'], { revision: 10, items: [] });
  client.setQueryData(['tasks', 'other'], { id: 'other' });
  client.setQueryData(['benchmark', 'other'], { id: 'other' });
  const queries = createQueries(api);
  const handledTaskStatuses = new Map<string, string>();
  return {
    api, client, queries, paths,
    invalidated: () => names.filter((name) => client.getQueryState([name])?.isInvalidated).sort(),
    event: (type: string, payload?: unknown, ownChatAction = false) =>
      applyEventToQueries(client, queries, { id: 'action', type, payload }, { handledTaskStatuses, ownChatAction }),
  };
}

describe('query invalidations', () => {
  test.each([
    ['runner:start', {}, ['runners', 'status']],
    ['runners:registry-set', {}, ['runners', 'status']],
    ['projection:refresh', { runtime: {} }, ['status']],
    ['projection:refresh', { runners: {} }, ['runners']],
    ['projection:refresh', { models: {} }, ['models']],
    ['projection:refresh', { runtime: {}, runners: {}, models: {} }, ['models', 'runners', 'status']],
    ['task:create', {}, ['tasks']],
    ['models:dismiss-suggestion', { id: 'example-model' }, ['models']],
    ['backend:override', {}, ['discovery', 'readiness']],
    ['wizard:state', {}, ['discovery']],
    ['chat:update-session', {}, ['chat-sessions']],
    ['settings:update', {}, []],
    ['ui:select-tab', {}, []],
    ['proxy:response-end', {}, []],
  ] as const)('%s %j invalidates the affected queries', async (type, payload, expected) => {
    const fixture = setup();
    await fixture.event(type, payload);
    expect(fixture.invalidated()).toEqual([...expected]);
    expect(fixture.client.getQueryState(['tasks', 'other'])?.isInvalidated).toBe(false);
    expect(fixture.paths).toEqual([]);
  });

  test('a chat action caused by this client preserves its chat query', async () => {
    const fixture = setup();
    await fixture.event('chat:update-session', {}, true);
    expect(fixture.invalidated()).toEqual([]);
  });

  test('retains inactive route selections from the snapshot and runner registry events', async () => {
    const { client, queries, event } = setup(() => ({
      revision: 10, runnerRegistry: { routes: { main: 'stopped-runner' } },
    }));
    const snapshot = await client.fetchQuery({ ...queries.tasks, staleTime: 0 });
    expect(snapshot.selectedRoutes).toEqual({ main: 'stopped-runner' });

    await event('runners:registry-set', { registry: { routes: { embedding: 'created-runner' } } });
    expect(client.getQueryData(queries.tasks.queryKey)?.selectedRoutes).toEqual({ embedding: 'created-runner' });
    await event('runners:registry-set', { registry: {} });
    expect(client.getQueryData(queries.tasks.queryKey)?.selectedRoutes).toEqual({});
  });

  test.each(['unknown event', 'event gap'] as const)('%s invalidates every query and its details', async (cause) => {
    const fixture = setup();
    if (cause === 'event gap') await refreshAfterEventGap(fixture.client);
    else await fixture.event('unknown:action');
    expect(fixture.invalidated()).toEqual([...names].sort());
    expect(fixture.client.getQueryState(['tasks', 'other'])?.isInvalidated).toBe(true);
    expect(fixture.client.getQueryState(['benchmark', 'other'])?.isInvalidated).toBe(true);
  });

  test.each([
    ['account', 'account'],
    ['reconnect', 'health'],
    ['recover', 'recovery'],
    ['hostConfiguration', 'host-configuration'],
    ['taskCancellation', 'tasks'],
  ] as const)('the local %s action invalidates %s', async (change, name) => {
    const fixture = setup();
    await refreshAfterLocalChange(fixture.client, change);
    expect(fixture.invalidated()).toEqual([name]);
  });

  test.each([
    ['runtimeSelection', ['discovery', 'readiness', 'runtime-installs']],
    ['backendOverride', ['discovery', 'readiness']],
    ['modelDelete', ['discovery', 'models']],
    ['modelDismiss', ['models']],
    ['taskStarted', ['tasks']],
  ] as const)('the local %s action refreshes only affected Library data', async (change, affected) => {
    const fixture = setup();
    await refreshAfterLocalChange(fixture.client, change);
    expect(fixture.invalidated()).toEqual([...affected]);
  });

  test('one runner event refetches observed status once and a pushed frame replaces it', async () => {
    const path = '/g0litellama/v1/status';
    const { client, queries, event, paths } = setup(() => ({ state: 'available' }));
    const observer = new QueryObserver(client, queries.status);
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      await event('runners:registry-set');
      expect(paths).toEqual([path]);
      expect(client.getQueryData(queries.status.queryKey)).toEqual({ state: 'available' });
      applyStatusFrame(client, { state: 'degraded' });
      expect(client.getQueryData(queries.status.queryKey)).toEqual({ state: 'degraded' });
      expect(paths).toEqual([path]);
    } finally {
      unsubscribe();
    }
  });

  test('an event arriving during the initial status read fetches a newer response', async () => {
    let resolveInitial!: (value: { state: string }) => void;
    const initial = new Promise<{ state: string }>((resolve) => { resolveInitial = resolve; });
    let requests = 0;
    const { client, queries, event, paths } = setup(() => ++requests === 1 ? initial : { state: 'new' });
    client.removeQueries({ queryKey: queries.status.queryKey });
    const observer = new QueryObserver(client, queries.status);
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      expect(paths).toEqual(['/g0litellama/v1/status']);
      await event('runners:registry-set');
      resolveInitial({ state: 'old' });
      await initial;
      expect(paths).toEqual(['/g0litellama/v1/status', '/g0litellama/v1/status']);
      expect(client.getQueryData(queries.status.queryKey)).toEqual({ state: 'new' });
    } finally {
      resolveInitial({ state: 'old' });
      unsubscribe();
    }
  });

  test.each(['initial load', 'event refetch'] as const)('a newer status frame supersedes the pending %s', async (cause) => {
    let resolveOldStatus!: (value: { state: string }) => void;
    const oldStatus = new Promise<{ state: string }>((resolve) => { resolveOldStatus = resolve; });
    let markStarted!: () => void;
    const started = new Promise<void>((resolve) => { markStarted = resolve; });
    let requests = 0;
    const { client, queries, event, paths } = setup(() => {
      if (++requests !== 1) return { state: 'later' };
      markStarted();
      return oldStatus;
    });
    const { queryKey } = queries.status;
    if (cause === 'initial load') client.removeQueries({ queryKey });
    const observer = new QueryObserver(client, queries.status);
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      const pending = cause === 'initial load' ? client.fetchQuery(queries.status) : event('runners:registry-set');
      await started;
      applyStatusFrame(client, { state: 'first frame' });
      expect(client.getQueryData(queryKey)).toEqual({ state: 'first frame' });
      applyStatusFrame(client, { state: 'second frame' });
      resolveOldStatus({ state: 'old' });
      await pending;
      expect(paths).toEqual(['/g0litellama/v1/status']);
      expect(client.getQueryState(queryKey)).toMatchObject({
        data: { state: 'second frame' }, error: null, fetchStatus: 'idle', status: 'success',
      });

      await event('runners:registry-set');
      expect(paths).toEqual(['/g0litellama/v1/status', '/g0litellama/v1/status']);
      expect(client.getQueryData(queryKey)).toEqual({ state: 'later' });
    } finally {
      resolveOldStatus({ state: 'old' });
      unsubscribe();
    }
  });

  test('an event gap refetches a previously loaded inactive query', async () => {
    let requests = 0;
    const { client, queries, paths } = setup(() => ({ state: ++requests }));
    await client.fetchQuery({ ...queries.status, staleTime: 0 });
    await refreshAfterEventGap(client);
    expect(paths).toEqual(['/g0litellama/v1/status', '/g0litellama/v1/status']);
    expect(client.getQueryData(queries.status.queryKey)).toEqual({ state: 2 });
  });
});

test('a successful probe retries a late startup failure once and preserves healthy or unrelated reads', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  let interrupt: (cause: TypeError) => void = () => {};
  const pending = new Promise<never>((_resolve, reject) => { interrupt = reject; });
  const reads: string[] = [];
  let restored = false;
  const options = (queryKey: string[]) => ({
    queryKey,
    queryFn: async () => {
      reads.push(queryKey.join('/'));
      return restored ? [] : pending;
    },
  });
  client.setQueryData(['tasks'], { revision: 1, items: [] });
  const stop = [['tasks'], ['models'], ['tasks', 'detail'], ['runners']].map((queryKey) =>
    new QueryObserver(client, options(queryKey)).subscribe(() => undefined),
  );
  stop.pop()?.();
  try {
    const recovery = retryFailedStartupReads(client);
    const duplicate = retryFailedStartupReads(client);
    restored = true;
    interrupt(new TypeError('Transport interrupted'));
    await Promise.all([recovery, duplicate]);
    expect(reads).toEqual(['models', 'tasks/detail', 'runners', 'models']);
    expect(client.getQueryData(['models'])).toEqual([]);
  } finally {
    for (const unsubscribe of stop) unsubscribe();
  }
});

describe('task events', () => {
  test.each([
    ['modelDownload', 'completed', ['discovery', 'models']],
    ['runtimeInstall', 'failed', ['discovery', 'readiness', 'runtime-installs']],
    ['runtimeDelete', 'cancelled', ['discovery', 'readiness', 'runtime-installs']],
    ['backendProbe', 'completed', ['discovery', 'readiness']],
    ['runnerStart', 'completed', ['recovery', 'runners', 'status']],
    ['benchmark', 'completed', ['benchmark']],
    ['modelDownload', 'running', []],
  ] as const)('%s %s updates the task and affected queries', async (kind, status, expected) => {
    const id = 'task/1';
    const item = { id, kind, status };
    const { client, queries, event, invalidated, paths } = setup(() => item);
    const oldItem = { id, kind, status: 'pending' };
    const sibling = { id: 'task/2', kind, status: 'completed' };
    client.setQueryData(queries.tasks.queryKey, { revision: 10, items: [oldItem, sibling], selectedRoutes: {} });
    await event('task:progress', { taskId: id });
    expect(paths).toEqual(['/g0litellama/v1/tasks/task%2F1']);
    expect(client.getQueryData(queries.task(id).queryKey)).toMatchObject(item);
    expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([item, sibling]);
    expect(invalidated()).toEqual([...expected]);
    expect(client.getQueryState(queries.benchmarkDetail('other').queryKey)?.isInvalidated).toBe(kind === 'benchmark');
  });

  test('a new task is added once and repeated terminal snapshots do not invalidate again', async () => {
    const id = 'new';
    const fixture = setup(() => ({ id, kind: 'modelDownload', status: 'completed' }));
    await fixture.event('task:create', { taskId: id });
    expect(fixture.invalidated()).toEqual(['discovery', 'models']);
    fixture.client.setQueryData(fixture.queries.models.queryKey, {
      models: [], inventory: [], suggestions: [], modelFolder: undefined, inventoryError: undefined, defaultSetupModelIDs: [],
    });
    fixture.client.setQueryData(['discovery'], {});
    await fixture.event('task:complete', { taskId: id });
    expect(fixture.invalidated()).toEqual([]);
    expect(fixture.client.getQueryData(fixture.queries.tasks.queryKey)?.items).toHaveLength(1);
    expect(fixture.paths).toHaveLength(2);
  });

  test('a late state read cannot restore a running task after completion', async () => {
    const finished = { id: 'download', kind: 'modelDownload', status: 'completed' };
    const running = { ...finished, status: 'running' };
    let releaseState!: (value: unknown) => void;
    const heldState = new Promise((resolve) => { releaseState = resolve; });
    const { client, queries, event } = setup((path) => path.endsWith('/state') ? heldState : finished);
    client.setQueryData(queries.tasks.queryKey, { revision: 10, items: [running], selectedRoutes: {} });
    const read = client.fetchQuery({ ...queries.tasks, staleTime: 0 }).catch(() => undefined);

    await event('task:complete', { taskId: finished.id });
    releaseState({ revision: 11, tasks: { items: [running] } });
    await read;

    expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([finished]);
  });

  test.each([
    ['task:complete', 'completed'], ['task:fail', 'failed'], ['task:cancel', 'cancelled'],
  ])('%s does not join a task detail read that started before the terminal event', async (action, status) => {
    const terminal = { id: 'download', kind: 'modelDownload', status };
    const running = { ...terminal, status: 'running' };
    let releaseDetail!: (value: unknown) => void;
    const heldDetail = new Promise((resolve) => { releaseDetail = resolve; });
    let reads = 0;
    const { client, queries, event } = setup(() => ++reads === 1 ? heldDetail : terminal);
    client.setQueryData(queries.tasks.queryKey, { revision: 10, items: [running], selectedRoutes: {} });
    const task = queries.task(terminal.id);
    const oldRead = client.fetchQuery(task).catch(() => undefined);

    const applyTerminal = event(action, { taskId: terminal.id });
    releaseDetail(running);
    await Promise.all([oldRead, applyTerminal]);

    expect(reads).toBe(2);
    expect(client.getQueryData(task.queryKey)).toMatchObject(terminal);
    expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([terminal]);
  });

  test('an accepted removal waits for the terminal task error and releases its observer', async () => {
    const task = { id: 'removal', kind: 'runtimeDelete', status: 'running' };
    const { api, client, queries } = setup(() => task);
    const result = waitForTaskResult(client, api, task.id);
    const queryKey = queries.task(task.id).queryKey;
    await client.fetchQuery(queries.task(task.id));
    expect(client.getQueryState(queryKey)?.data).toMatchObject({ status: 'running' });

    const failure = 'Permission denied.';
    const failed = { ...task, status: 'failed', error: failure };
    client.setQueryData(queryKey, failed);

    await expect(result).resolves.toMatchObject({ status: 'failed', error: failure });
    expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([failed]);
    expect(client.getQueryCache().find({ queryKey })?.getObserversCount()).toBe(0);
  });

  test('a removal that finishes during startup leaves the first state read in flight', async () => {
    const task = { id: 'removal', kind: 'runtimeDelete', status: 'completed' };
    let releaseState!: (value: unknown) => void;
    const heldState = new Promise((resolve) => { releaseState = resolve; });
    const { api, client, queries } = setup((path) => path.endsWith('/state') ? heldState : task);
    client.removeQueries({ queryKey: queries.tasks.queryKey, exact: true });
    const read = client.fetchQuery(queries.tasks);

    await waitForTaskResult(client, api, task.id);
    releaseState({ revision: 12, tasks: { items: [task] } });

    await expect(read).resolves.toMatchObject({ items: [task] });
  });

  test('a runtime completion refreshes inventory when state was already ahead of the stream', async () => {
    const id = 'installed';
    const completed = { id, kind: 'runtimeInstall', status: 'completed' };
    let installed = false;
    const { client, queries, event, paths } = setup((path) => {
      if (path.endsWith('/state')) return { revision: 12, tasks: { items: [completed] } };
      if (path.endsWith('/runtime-installs')) return { candidates: [{ installed }] };
      return completed;
    });
    await client.fetchQuery({ ...queries.runtimeInstalls, staleTime: 0 });
    const stopTasks = new QueryObserver(client, queries.tasks).subscribe(() => undefined);
    const stopRuntimeInstalls = new QueryObserver(client, queries.runtimeInstalls).subscribe(() => undefined);
    try {
      await event('task:create');
      expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([completed]);
      await client.fetchQuery(queries.task(id));
      installed = true;

      await event('task:complete', { taskId: id });
      await event('task:complete', { taskId: id });

      expect(client.getQueryData(queries.runtimeInstalls.queryKey)).toMatchObject({ candidates: [{ installed: true }] });
      expect(paths.filter((path) => path.endsWith('/runtime-installs'))).toHaveLength(2);
    } finally {
      stopTasks();
      stopRuntimeInstalls();
    }
  });

  test('a failed terminal task read recovers from state and refreshes the affected queries', async () => {
    const id = 'finished';
    const finished = { id, kind: 'modelDownload', status: 'completed' };
    const { client, queries, event, invalidated, paths } = setup((path) => {
      if (path.endsWith(`/tasks/${id}`)) throw new ApiError('Temporarily unavailable', { status: 503 });
      return { revision: 11, tasks: { items: [finished] } };
    });
    const sibling = { id: 'other', kind: 'runtimeInstall', status: 'running' };
    client.setQueryData(queries.tasks.queryKey, { revision: 10, items: [{ ...finished, status: 'running' }, sibling], selectedRoutes: {} });

    await event('task:complete', { taskId: id });

    expect(paths).toEqual([`/g0litellama/v1/tasks/${id}`, '/g0litellama/v1/state']);
    expect(client.getQueryData(queries.task(id).queryKey)).toMatchObject(finished);
    expect(client.getQueryData(queries.tasks.queryKey)?.items).toMatchObject([finished, sibling]);
    expect(invalidated()).toEqual(['discovery', 'models']);
  });

  test('a task authentication failure bypasses state recovery', async () => {
    const unauthorized = new ApiError('Unauthorized', { status: 401 });
    const fixture = setup(() => { throw unauthorized; });
    await expect(fixture.event('task:complete', { taskId: 'finished' })).rejects.toBe(unauthorized);
    expect(fixture.paths).toEqual(['/g0litellama/v1/tasks/finished']);
    expect(fixture.invalidated()).toEqual([]);
  });
});
