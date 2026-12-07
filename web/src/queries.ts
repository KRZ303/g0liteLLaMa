import { QueryObserver, queryOptions, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useState } from 'react';
import { ApiError, type ApiClient, type FetchLike } from '@/lib/api/client';
import { subscribeEvents, type CommittedEvent, type EventAction } from '@/lib/api/sse';
import { subscribeLogsAndStatus, type LogEntry, type StatusSnapshot } from '@/lib/api/websocket';
import { createLaunchAPI } from '@/features/launch/launch';
import { readBenchmark } from '@/features/benchmarks/benchmarks';
import { readRuntimeInventory, resourceTaskActive, type HostConfiguration } from '@/features/resources/resources';
import { parseChatState, type ChatState } from '@/features/chat/chat';
import {
  MAX_WORKSPACE_COLLECTION_BYTES,
  modelsProjection,
  readinessProjection,
  runnerProjection,
  taskProjection,
  tasksProjection,
  type Task,
} from '@/lib/workspace';

const prefix = '/g0litellama/v1';
const paths = {
  account: '/account',
  health: '/health',
  status: '/status',
  runners: '/state/runners',
  tasks: '/state',
  models: '/models',
  'runtime-installs': '/runtime-installs',
  readiness: '/backend-readiness',
  discovery: '/launch/discovery',
  recovery: '/launch/recovery',
  hardware: '/hardware',
  'host-configuration': '/host-configuration',
  'chat-sessions': '/chat/sessions',
  benchmark: '/benchmarks',
} as const;

type QueryName = keyof typeof paths;
const allQueries = Object.keys(paths) as QueryName[];
const chatQueryKey = ['chat-sessions'] as const;
const chatQueryFilters = { queryKey: chatQueryKey, exact: true };
const emptyChatState: ChatState = { version: 1, activeSessionId: '', sessions: {} };

export const queryDefaults = {
  gcTime: Infinity,
  staleTime: Infinity,
  retry: false,
  networkMode: 'always',
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
} as const;

export function readChatCache(client: QueryClient): ChatState {
  return client.getQueryData(chatQueryKey) ?? emptyChatState;
}

export function commitChatCache(client: QueryClient, update: (current: ChatState | undefined) => ChatState): void {
  const interrupted = client.getQueryState(chatQueryKey)?.fetchStatus === 'fetching';
  // An older list read must not win after an acknowledged write.
  if (interrupted) void client.cancelQueries(chatQueryFilters);
  client.setQueryData(chatQueryKey, update);
  if (interrupted) void client.invalidateQueries({ ...chatQueryFilters, refetchType: 'all' });
}

export async function refreshChatCache(client: QueryClient, api: ApiClient): Promise<void> {
  await client.cancelQueries(chatQueryFilters);
  await client.fetchQuery({ ...createQueries(api).chatSessions, staleTime: 0 });
}

export function watchChatCache(client: QueryClient, onUpdate: (state: ChatState) => void): () => void {
  return client.getQueryCache().subscribe(({ query, type }) => {
    if ((type === 'updated' || type === 'removed') && query.queryKey.length === 1 && query.queryKey[0] === chatQueryKey[0]) {
      onUpdate(readChatCache(client));
    }
  });
}

export function readRunnerQueryState(client: QueryClient) {
  return client.getQueryState<ReturnType<typeof runnerProjection>>(['runners']);
}

export function readTaskCancellationState(client: QueryClient, mutationKey: readonly unknown[]) {
  return client.getMutationCache().findAll({ mutationKey, exact: true }).at(-1)?.state.status;
}

export async function waitForTaskResult(client: QueryClient, api: ApiClient, id: string): Promise<Task> {
  const queries = createQueries(api);
  // Poll while the dialog waits so it can finish if the event stream disconnects.
  const observer = new QueryObserver(client, { ...queries.task(id), staleTime: 0, refetchInterval: 1000 });
  let stop: (() => void) | undefined;
  let task: Task;
  try {
    task = await new Promise<Task>((resolve, reject) => {
      const settle = ({ data, error }: ReturnType<typeof observer.getCurrentResult>) => {
        if (error) reject(error);
        else if (data && !resourceTaskActive(data)) resolve(data);
      };
      stop = observer.subscribe(settle);
      settle(observer.getCurrentResult());
    });
  } finally {
    stop?.();
  }
  const listed = client.getQueryData(queries.tasks.queryKey)?.items.find((item) => item.id === id);
  if (listed?.status !== task.status) {
    commitTaskSnapshot(client, queries, task);
    void invalidate(client, finishedTaskQueries(task));
  }
  return task;
}

export function readSessionAccount(client: QueryClient, queries: ReturnType<typeof createQueries>) {
  return client.fetchQuery({ ...queries.account, staleTime: 0 });
}

export function readServiceHealth(client: QueryClient, queries: ReturnType<typeof createQueries>) {
  return client.fetchQuery({ ...queries.health, staleTime: 0 });
}

function selectedRunnerRoutes(registry: unknown) {
  const routes = (registry as { routes?: unknown } | null)?.routes;
  return runnerProjection({}, { routes }).routes;
}

async function readTaskState(api: ApiClient, signal: AbortSignal) {
  const state = await api.request<Record<string, unknown>>(`${prefix}${paths.tasks}`, {
    signal, maxResponseBytes: MAX_WORKSPACE_COLLECTION_BYTES,
  });
  const revision = state?.revision;
  if (typeof revision !== 'number' || !Number.isSafeInteger(revision) || revision < 0) {
    throw new Error('The core returned an invalid state revision.');
  }
  return { revision, items: tasksProjection(state), selectedRoutes: selectedRunnerRoutes(state.runnerRegistry) };
}

export function createQueries(api: ApiClient) {
  const launch = createLaunchAPI(api);
  function get<T>(name: QueryName, signal: AbortSignal) {
    return api.request<T>(`${prefix}${paths[name]}`, { signal });
  }
  const query = <Name extends QueryName, Data>(name: Name, read: (signal: AbortSignal) => Promise<Data>) =>
    queryOptions({ queryKey: [name] as const, queryFn: ({ signal }) => read(signal), staleTime: Infinity });

  return {
    account: query('account', (signal) => get<{ configured: boolean; username?: string }>('account', signal)),
    health: query('health', (signal) => get<{ ok?: unknown }>('health', signal)),
    status: query('status', (signal) => get<StatusSnapshot>('status', signal)),
    runners: query('runners', async (signal) => runnerProjection({}, await get<Record<string, unknown>>('runners', signal))),
    tasks: query('tasks', (signal) => readTaskState(api, signal)),
    task: (id: string) => queryOptions({
      queryKey: ['tasks', id] as const,
      staleTime: Infinity,
      queryFn: async ({ signal }) => {
        try {
          const task = taskProjection(await api.request(`${prefix}/tasks/${encodeURIComponent(id)}`, { signal }));
          if (task?.id !== id) throw new Error('The core returned an invalid task.');
          return task;
        } catch (error) {
          if (signal.aborted || (error instanceof ApiError && error.status === 401)) throw error;
          // SSE advances after a failed callback. Recover this task before the event is lost.
          const { items } = await readTaskState(api, signal);
          const task = items.find((item) => item.id === id);
          if (task === undefined) throw error;
          return task;
        }
      },
    }),
    models: query('models', async (signal) => {
      const payload = await api.request<Record<string, unknown>>(`${prefix}${paths.models}`, {
        signal, maxResponseBytes: MAX_WORKSPACE_COLLECTION_BYTES,
      });
      const ids = payload?.defaultSetupModelIDs;
      const models = modelsProjection(payload);
      return {
        models,
        inventory: Array.isArray(payload.inventory)
          ? modelsProjection({ models: payload.inventory }) : models.filter(({ state }) => state === 'present'),
        suggestions: Array.isArray(payload.suggestions) ? modelsProjection({ models: payload.suggestions }) : models,
        modelFolder: typeof payload.modelFolder === 'string' ? payload.modelFolder : undefined,
        inventoryError: typeof payload.inventoryError === 'string' ? payload.inventoryError : undefined,
        defaultSetupModelIDs: Array.isArray(ids) ? ids.filter((id): id is string => typeof id === 'string') : [],
      };
    }),
    runtimeInstalls: query('runtime-installs', (signal) => readRuntimeInventory(api, signal)),
    readiness: query('readiness', async (signal) => readinessProjection(await get('readiness', signal))),
    discovery: query('discovery', launch.discover),
    recovery: query('recovery', launch.recoveryCandidates),
    hardware: query('hardware', (signal) => get<Record<string, unknown>>('hardware', signal)),
    hostConfiguration: query('host-configuration', (signal) => get<HostConfiguration>('host-configuration', signal)),
    chatSessions: queryOptions({
      queryKey: chatQueryKey,
      // Saves and peer clears can outlive the Chat page's last observer.
      queryFn: async () => parseChatState(await api.request(`${prefix}${paths['chat-sessions']}`)),
      staleTime: Infinity,
    }),
    benchmark: query('benchmark', (signal) => readBenchmark(api, '', { signal })),
    benchmarkDetail: (id: string) => queryOptions({
      queryKey: ['benchmark', id] as const,
      queryFn: ({ signal }) => readBenchmark(api, id, { signal }),
      staleTime: Infinity,
    }),
  };
}

function payloadOf(action: EventAction): Record<string, unknown> {
  return action.payload && typeof action.payload === 'object' ? action.payload as Record<string, unknown> : {};
}

function taskID(action: EventAction): string | undefined {
  const { taskId } = payloadOf(action);
  return typeof taskId === 'string' && taskId !== '' ? taskId : undefined;
}

function eventQueries(action: EventAction, ownChatAction: boolean): readonly QueryName[] {
  const { type } = action;
  if (type.startsWith('runner:') || type.startsWith('runners:')) return ['status', 'runners'];
  if (type === 'projection:refresh') {
    const payload = payloadOf(action);
    const queries: QueryName[] = [];
    if ('runtime' in payload) queries.push('status');
    if ('runners' in payload) queries.push('runners');
    if ('models' in payload) queries.push('models');
    return queries;
  }
  if (type.startsWith('task:')) return taskID(action) ? [] : ['tasks'];
  if (type === 'models:dismiss-suggestion') return ['models'];
  if (type === 'backend:override') return ['readiness', 'discovery'];
  if (type === 'wizard:state') return ['discovery'];
  if (type.startsWith('chat:')) return ownChatAction ? [] : ['chat-sessions'];
  if (type === 'settings:update' || type.startsWith('ui:') || type.startsWith('proxy:')) return [];
  return allQueries;
}

function finishedTaskQueries(task: Task): readonly QueryName[] {
  if (!['completed', 'failed', 'cancelled'].includes(task.status)) return [];
  switch (task.kind) {
    case 'modelDownload': return ['models', 'discovery'];
    case 'runtimeInstall':
    case 'runtimeDelete': return ['runtime-installs', 'readiness', 'discovery'];
    case 'backendProbe': return ['readiness', 'discovery'];
    case 'runnerStart': return ['status', 'runners', 'recovery'];
    case 'benchmark': return ['benchmark'];
    default: return [];
  }
}

function invalidate(client: QueryClient, names: readonly QueryName[], refreshCached = false): Promise<unknown> {
  return Promise.all(names.map(async (name) => {
    const filters = { queryKey: [name], exact: name === 'tasks' && !refreshCached };
    // TanStack will join an initial fetch during invalidation unless we cancel it first.
    await client.cancelQueries({
      ...filters,
      predicate: ({ state }) => state.fetchStatus !== 'idle' && state.data === undefined,
    });
    await client.invalidateQueries({ ...filters, refetchType: refreshCached ? 'all' : 'active' });
  }));
}

const localChanges = {
  account: ['account'],
  reconnect: ['health'],
  recover: ['recovery'],
  launchProfile: ['discovery'],
  runner: ['runners', 'status'],
  hostConfiguration: ['host-configuration'],
  runtimeSelection: ['runtime-installs', 'readiness', 'discovery'],
  backendOverride: ['readiness', 'discovery'],
  modelDelete: ['models', 'discovery'],
  modelDismiss: ['models'],
  taskStarted: ['tasks'],
  taskCancellation: ['tasks'],
  maintenanceReset: ['runners', 'status', 'tasks', 'recovery', 'readiness', 'discovery', 'chat-sessions', 'benchmark'],
} as const;

export function refreshAfterLocalChange(client: QueryClient, change: keyof typeof localChanges) {
  if (change === 'maintenanceReset') {
    client.removeQueries({ queryKey: ['tasks'], predicate: ({ queryKey }) => queryKey.length > 1 });
    client.removeQueries({ queryKey: ['benchmark'], type: 'inactive' });
  }
  return invalidate(client, localChanges[change]);
}

export function refreshAfterEventGap(client: QueryClient) {
  return invalidate(client, allQueries, true);
}

const startupReads: readonly QueryName[] = ['status', 'tasks', 'models', 'runners', 'runtime-installs'];

export async function retryFailedStartupReads(client: QueryClient) {
  const reads = client.getQueryCache().findAll({
    type: 'active',
    predicate: ({ queryKey, state }) => queryKey.length === 1 && state.data === undefined &&
      startupReads.some((name) => name === queryKey[0]),
  });
  await Promise.all(reads.map(async ({ queryKey, promise }) => {
    // A request started before the reconnect can still fail after the probe succeeds.
    await promise?.catch(() => undefined);
    await client.refetchQueries({
      queryKey,
      exact: true,
      type: 'active',
      predicate: ({ state }) => state.status === 'error' && state.data === undefined,
    }, { cancelRefetch: false });
  }));
}

export function applyStatusFrame(client: QueryClient, status: StatusSnapshot): void {
  const queryKey = ['status'] as const;
  // Cancel synchronously so a late HTTP result cannot replace this frame.
  void client.cancelQueries({ queryKey, exact: true });
  client.setQueryData(queryKey, status);
}

function commitTaskSnapshot(client: QueryClient, queries: ReturnType<typeof createQueries>, task: Task) {
  const queryKey = queries.tasks.queryKey;
  // Keep a first state read alive if a dialog task finishes before startup completes.
  if (client.getQueryData(queryKey) === undefined) return;
  void client.cancelQueries({ queryKey, exact: true });
  client.setQueryData(queryKey, (current) => {
    if (current === undefined) return current;
    const items = current.items.some(({ id }) => id === task.id)
      ? current.items.map((item) => item.id === task.id ? task : item)
      : [...current.items, task];
    return { ...current, items };
  });
}

export async function applyEventToQueries(
  client: QueryClient,
  queries: ReturnType<typeof createQueries>,
  action: EventAction,
  { handledTaskStatuses, signal, ownChatAction = false, revision }: {
    handledTaskStatuses: Map<string, string>;
    signal?: AbortSignal;
    ownChatAction?: boolean;
    revision?: number;
  },
) {
  if (signal?.aborted) return;
  if (action.type === 'runners:registry-set') {
    const { registry } = payloadOf(action);
    if (registry !== undefined) {
      client.setQueryData(queries.tasks.queryKey, (current) =>
        current && (revision === undefined || revision > current.revision)
          ? { ...current, selectedRoutes: selectedRunnerRoutes(registry) }
          : current);
    }
  }
  const id = action.type.startsWith('task:') ? taskID(action) : undefined;
  if (id === undefined) {
    const names = eventQueries(action, ownChatAction);
    return invalidate(client, names, names === allQueries || names.includes('chat-sessions'));
  }

  const taskOptions = queries.task(id);
  if (action.type === 'task:complete' || action.type === 'task:fail' || action.type === 'task:cancel') {
    // A terminal event must not join a detail read that started before the state changed.
    void client.cancelQueries({ queryKey: taskOptions.queryKey, exact: true });
  }
  const task = await client.fetchQuery({ ...taskOptions, staleTime: 0 });
  if (signal?.aborted) return;
  commitTaskSnapshot(client, queries, task);
  const names = finishedTaskQueries(task);
  if (names.length === 0) {
    handledTaskStatuses.delete(id);
  } else if (handledTaskStatuses.get(id) !== task.status) {
    await invalidate(client, names);
    handledTaskStatuses.set(id, task.status);
  }
}

interface SessionEventsOptions {
  api: ApiClient;
  baseOrigin: string;
  fetcher?: FetchLike;
  enabled: boolean;
  nativeReplay: boolean;
  onDisconnect?: () => void;
  onLog: (entry: LogEntry) => void;
  isOwnChatAction?: (actionId: string) => boolean | Promise<boolean>;
}

const emptyTasks: readonly Task[] = [];
const activityEventLimit = 200;
// JSON escaping can expand a persisted 1 MiB native action body.
const activityEventByteLimit = 8 * 1024 * 1024;
const activityPayloadByteLimit = 64 * 1024;

export function activityEvent(event: CommittedEvent): CommittedEvent {
  const { action } = event;
  let payload: string | undefined;
  try {
    payload = JSON.stringify(action.payload);
  } catch {
    return { ...event, action: { ...action, payload: 'Payload omitted (could not be serialized)' } };
  }
  if (payload === undefined) return event;
  const bytes = new TextEncoder().encode(payload).byteLength;
  return bytes <= activityPayloadByteLimit ? event : { ...event, action: { ...action, payload: `Payload omitted (${bytes} bytes)` } };
}

export function useSessionEvents({ api, baseOrigin, fetcher, enabled, nativeReplay, onDisconnect, onLog, isOwnChatAction }: SessionEventsOptions) {
  const client = useQueryClient();
  const [events, setEvents] = useState<CommittedEvent[]>([]);
  const [eventConnected, setEventConnected] = useState(false);
  const [logConnected, setLogConnected] = useState(false);
  const tasks = createQueries(api).tasks;
  const { data, failureReason, isError, refetch } = useQuery({
    ...tasks,
    enabled,
    retry: (count, error) => count < 2 && client.getQueryData(tasks.queryKey) === undefined &&
      (error instanceof TypeError || (error instanceof ApiError && (error.status === 429 || error.status >= 500))),
    retryDelay: 1500,
  });
  const ready = enabled && data !== undefined;
  const failedInitialTransport = enabled && !ready && failureReason instanceof TypeError;
  const reportDisconnect = useEffectEvent(() => onDisconnect?.());
  const reportLogDisconnect = useEffectEvent(() => {
    if (!ready || !eventConnected) onDisconnect?.();
  });
  const ownsChatAction = useEffectEvent((id: string) => isOwnChatAction?.(id) ?? false);
  const readInitialRevision = useEffectEvent(() => data?.revision);
  const recordLog = useEffectEvent(onLog);

  useEffect(() => {
    if (failedInitialTransport) reportDisconnect();
  }, [failedInitialTransport]);

  useEffect(() => {
    if (!ready) return;
    const snapshotRevision = readInitialRevision();
    if (snapshotRevision === undefined) return;
    const controller = new AbortController();
    const { signal } = controller;
    const queries = createQueries(api);
    // A task snapshot can observe completion before the stream delivers it.
    const handledTaskStatuses = new Map<string, string>();
    let disconnected = false;
    let bestEffort = false;

    subscribeEvents({
      baseOrigin, fetch: fetcher, after: Math.max(0, snapshotRevision - activityEventLimit), signal,
      minReconnectMs: 1_000, maxReconnectMs: 30_000,
      maxLineBytes: activityEventByteLimit, maxEventBytes: activityEventByteLimit,
      historicalReplayThrough: snapshotRevision,
      nativeReplay: nativeReplay ? EventSource : undefined,
      onEvent: async (event) => {
        if (signal.aborted) return;
        const retained = activityEvent(event);
        setEvents((current) => current.some(({ revision }) => revision === event.revision)
          ? current : [...current.slice(1 - activityEventLimit), retained]);
        // The snapshot already includes these replayed events.
        if (event.revision <= snapshotRevision) return;
        const { action } = event;
        const ownership = action.type.startsWith('chat:') && ownsChatAction(action.id);
        const apply = (ownChatAction: boolean) => applyEventToQueries(client, queries, action, {
          handledTaskStatuses,
          signal,
          revision: event.revision,
          ownChatAction,
        });
        if (typeof ownership === 'boolean') await apply(ownership);
        // A chat response can lag behind the shared stream without delaying runner and task events.
        else void ownership.then(apply, () => apply(false)).catch(() => {
          if (!signal.aborted) return refreshAfterEventGap(client);
        });
      },
      // The shared client also emits a catch-all invalidation after malformed stream recovery.
      onInvalidate: async (_targets, cause) => {
        if (!signal.aborted && cause?.kind !== 'event') await refreshAfterEventGap(client);
      },
      onMode: (mode) => { bestEffort = mode === 'best-effort'; },
      onState: (state) => {
        if (signal.aborted) return;
        setEventConnected(state === 'connected');
        if (state === 'reconnecting' && !disconnected) {
          disconnected = true;
          reportDisconnect();
        }
        if (state !== 'connected') return;
        // Best-effort streams cannot replay the interval before subscription.
        if (bestEffort) void refreshAfterEventGap(client);
        else if (disconnected) void refreshAfterLocalChange(client, 'reconnect');
        disconnected = false;
      },
    });

    return () => controller.abort();
  }, [api, baseOrigin, client, fetcher, nativeReplay, ready]);

  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const { signal } = controller;
    subscribeLogsAndStatus({
      baseOrigin, signal,
      minReconnectMs: 1_000, maxReconnectMs: 30_000,
      onLog: (entry) => recordLog(entry),
      onState: (state) => {
        if (signal.aborted) return;
        if (state === 'reconnecting') reportLogDisconnect();
        setLogConnected(state === 'open');
      },
      onStatus: (status) => applyStatusFrame(client, status),
    });

    return () => controller.abort();
  }, [baseOrigin, client, enabled]);

  return {
    tasks: data?.items ?? emptyTasks, events, eventConnected: ready && eventConnected, logConnected: enabled && logConnected,
    selectedRoutes: data?.selectedRoutes,
    snapshotReady: ready, snapshotError: enabled && !ready && isError, retrySnapshot: refetch,
  };
}
