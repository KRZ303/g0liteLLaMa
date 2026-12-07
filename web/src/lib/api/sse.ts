import {
  ApiError,
  apiErrorFromResponse,
  createApiClient,
  DEFAULT_MAX_JSON_BYTES,
  mergeSessionHeaders,
  parseBaseOrigin,
  resolveApiURL,
  type FetchLike,
} from './client';
import { DEFAULT_MAX_STREAM_LINE_BYTES, responseBodyChunks, StreamLimitError, streamLines, type StreamLineOverflow } from './stream';

const EVENTS_PATH = '/g0litellama/v1/events/stream';
const API_PREFIX = '/g0litellama/v1';
const HISTORY_IDLE_MS = 5_000;

export interface EventAction {
  id: string;
  type: string;
  source?: string;
  payload?: unknown;
  time?: string;
}

export interface CommittedEvent {
  kind: 'event';
  action: EventAction;
  revision: number;
}

export interface EventGap {
  kind: 'gap';
  after: number;
  revision: number;
}

export type InvalidationCause = CommittedEvent | EventGap;
export type EventConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'stopped';

export interface EventStreamOptions {
  baseOrigin: string;
  after?: number;
  fetch?: FetchLike;
  headers?: HeadersInit;
  signal?: AbortSignal;
  onInvalidate(targets: readonly string[], cause?: InvalidationCause): void | Promise<void>;
  onEvent?(event: CommittedEvent): void | Promise<void>;
  onGap?(gap: EventGap): void | Promise<void>;
  onError?(error: unknown): void;
  onState?(state: EventConnectionState): void;
  onMode?(mode: string): void;
  minReconnectMs?: number;
  maxReconnectMs?: number;
  maxLineBytes?: number;
  maxEventBytes?: number;
  historicalReplayThrough?: number;
  nativeReplay?: typeof EventSource;
}

export interface EventStreamSubscription {
  readonly done: Promise<void>;
  revision(): number;
  stop(): void;
}

/** Replayable SSE; callback failures do not prevent a validated cursor from advancing. */
export function subscribeEvents(options: EventStreamOptions): EventStreamSubscription {
  const origin = parseBaseOrigin(options.baseOrigin);
  const fetcher = options.fetch ?? fetch;
  const client = createApiClient({ baseOrigin: options.baseOrigin, fetch: fetcher });
  const minReconnectMs = nonNegativeInteger(options.minReconnectMs ?? 250, 'minReconnectMs');
  const maxReconnectMs = nonNegativeInteger(options.maxReconnectMs ?? 10_000, 'maxReconnectMs');
  const maxLineBytes = positiveInteger(options.maxLineBytes ?? DEFAULT_MAX_STREAM_LINE_BYTES, 'maxLineBytes');
  const maxEventBytes = positiveInteger(options.maxEventBytes ?? 256 * 1024, 'maxEventBytes');
  const historicalReplayThrough = revision(options.historicalReplayThrough ?? 0);
  if (maxReconnectMs < minReconnectMs) throw new RangeError('maxReconnectMs must be at least minReconnectMs');

  let committedRevision = revision(options.after ?? 0);
  let reconnectAttempt = 0;
  let needsRecovery = false;
  const controller = new AbortController();
  const forwardAbort = (): void => controller.abort(options.signal?.reason);
  if (options.signal?.aborted) forwardAbort();
  else options.signal?.addEventListener('abort', forwardAbort, { once: true });

  async function deliverEvent(event: CommittedEvent): Promise<void> {
    try {
      await options.onEvent?.(event);
    } catch (error) {
      // A subscriber failure is not a transport failure.
      options.onError?.(error);
    }
    const targets = invalidationTargetsForAction(event.action);
    if (targets.length > 0) await invalidateSafely(options, targets, event);
    committedRevision = event.revision;
    reconnectAttempt = 0;
  }

  const done = (async (): Promise<void> => {
    while (!controller.signal.aborted) {
      options.onState?.(reconnectAttempt === 0 ? 'connecting' : 'reconnecting');
      let historyDeadline: ReturnType<typeof setTimeout> | undefined;
      let fallback: AbortController | undefined;
      const abortFallback = () => fallback?.abort(controller.signal.reason);
      try {
        if (needsRecovery) {
          const state = await client.request<unknown>(`${API_PREFIX}/state`, {
            headers: options.headers,
            signal: controller.signal,
          });
          const authoritativeRevision = revision(isRecord(state) ? state.revision : undefined);
          await invalidateSafely(options, [`${API_PREFIX}/state`]);
          committedRevision = authoritativeRevision;
          needsRecovery = false;
          reconnectAttempt = 0;
        }
        const url = resolveApiURL(origin, EVENTS_PATH);
        url.searchParams.set('after', String(committedRevision));
        if (options.nativeReplay && committedRevision < historicalReplayThrough) {
          const history = await readNativeHistory(options.nativeReplay, url, committedRevision, historicalReplayThrough,
            Math.min(maxLineBytes - 6, maxEventBytes - 7), controller.signal);
          for (const event of history.events) {
            controller.signal.throwIfAborted();
            await deliverEvent(event);
          }
          controller.signal.throwIfAborted();
          committedRevision = history.revision;
          url.searchParams.set('after', String(committedRevision));
          if (committedRevision < historicalReplayThrough) {
            fallback = new AbortController();
            controller.signal.addEventListener('abort', abortFallback, { once: true });
          }
        }
        const signal = fallback?.signal ?? controller.signal;
        function trackHistoryProgress() {
          clearTimeout(historyDeadline);
          if (fallback && committedRevision < historicalReplayThrough) {
            historyDeadline = setTimeout(() => fallback?.abort(), HISTORY_IDLE_MS);
          }
        }
        trackHistoryProgress();
        const response = await fetcher(url, {
          credentials: 'include',
          headers: mergeSessionHeaders({ Accept: 'text/event-stream' }, options.headers),
          signal,
        });
        if (!response.ok) throw await apiErrorFromResponse(response, DEFAULT_MAX_JSON_BYTES);
        if (response.body === null) {
          throw new ApiError('event stream response had no body', {
            status: response.status,
            code: 'invalid_response',
          });
        }

        const mode = response.headers.get('X-G0LiteLLaMa-Event-Stream-Mode') ?? '';
        options.onMode?.(mode);
        options.onState?.('connected');
        // Cross-origin desktop development cannot read the stream mode header.
        const inspectOverflow = () => (mode === 'replayable' || mode === '') && committedRevision < historicalReplayThrough;
        for await (const raw of parseEventStream(response.body, signal, maxLineBytes, maxEventBytes, inspectOverflow)) {
          if ('error' in raw) {
            const skippedRevision = oversizedNativeRevision(raw);
            if (skippedRevision === undefined || skippedRevision <= committedRevision || skippedRevision > historicalReplayThrough) {
              throw raw.error;
            }
            committedRevision = skippedRevision;
            reconnectAttempt = 0;
            trackHistoryProgress();
            continue;
          }
          if (raw.event === 'gap') {
            let gap: EventGap;
            try {
              gap = parseGap(raw.data);
            } catch (error) {
              options.onError?.(error);
              needsRecovery = true;
              break;
            }
            try {
              await options.onGap?.(gap);
            } catch (error) {
              options.onError?.(error);
            }
            await invalidateSafely(options, [`${API_PREFIX}/state`], gap);
            committedRevision = gap.revision;
            reconnectAttempt = 0;
            trackHistoryProgress();
            continue;
          }

          let event: CommittedEvent;
          try {
            event = parseCommittedEvent(raw.data);
          } catch (error) {
            // Recover an authoritative cursor before replaying a malformed tail.
            options.onError?.(error);
            needsRecovery = true;
            break;
          }
          if (event.revision <= committedRevision) continue;
          await deliverEvent(event);
          trackHistoryProgress();
        }
      } catch (error) {
        if (controller.signal.aborted) break;
        if (error instanceof StreamLimitError) needsRecovery = true;
        options.onError?.(error);
      } finally {
        clearTimeout(historyDeadline);
        controller.signal.removeEventListener('abort', abortFallback);
      }

      if (controller.signal.aborted) break;
      options.onState?.('reconnecting');
      try {
        await abortableDelay(backoff(reconnectAttempt, minReconnectMs, maxReconnectMs), controller.signal);
      } catch {
        break;
      }
      reconnectAttempt += 1;
    }
  })().finally(() => {
    options.signal?.removeEventListener('abort', forwardAbort);
    options.onState?.('stopped');
  });

  return {
    done,
    revision: () => committedRevision,
    stop: () => controller.abort(),
  };
}

async function invalidateSafely(
  options: EventStreamOptions,
  targets: readonly string[],
  cause?: InvalidationCause,
): Promise<void> {
  try {
    await options.onInvalidate(targets, cause);
  } catch (error) {
    // Invalidation failures are reported but never tear down the stream;
    // otherwise one flaky projection endpoint would cause a reconnect loop.
    options.onError?.(error);
  }
}

/** Read keys affected by documented action payloads in API.md/OpenAPI. */
export function invalidationTargetsForAction(action: EventAction): string[] {
  const payload = isRecord(action.payload) ? action.payload : {};
  if (action.type === 'projection:refresh') {
    const targets: string[] = [];
    if ('runners' in payload) targets.push(`${API_PREFIX}/state/runners`);
    if ('models' in payload) targets.push(`${API_PREFIX}/state/models`);
    if ('runtime' in payload) targets.push(`${API_PREFIX}/status`);
    return targets.length > 0 ? targets : [`${API_PREFIX}/state`];
  }
  if (action.type === 'backend:override') {
    return [`${API_PREFIX}/backend-readiness`, `${API_PREFIX}/launch/discovery`];
  }
  if (action.type === 'models:dismiss-suggestion') {
    return [`${API_PREFIX}/models`, `${API_PREFIX}/state/models`];
  }
  if (action.type === 'runners:registry-set') {
    return [`${API_PREFIX}/state`, `${API_PREFIX}/state/runners`];
  }
  if (action.type === 'runner:start') {
    const taskID = stringValue(payload.taskId) ?? action.id;
    return [
      `${API_PREFIX}/state/runners`,
      `${API_PREFIX}/status`,
      `${API_PREFIX}/tasks/${encodeURIComponent(taskID)}`,
    ];
  }
  if (action.type.startsWith('runner:') || action.type.startsWith('runners:')) {
    return [`${API_PREFIX}/state/runners`, `${API_PREFIX}/status`];
  }
  if (action.type.startsWith('chat:')) {
    const id = stringValue(payload.id);
    return id === undefined
      ? [`${API_PREFIX}/state`]
      : [`${API_PREFIX}/state`, `${API_PREFIX}/state/chat/sessions/${encodeURIComponent(id)}`];
  }
  if (action.type.startsWith('task:')) {
    const id = stringValue(payload.taskId);
    return id === undefined ? [`${API_PREFIX}/state`] : [`${API_PREFIX}/tasks/${encodeURIComponent(id)}`];
  }
  if (action.type === 'settings:update') return [`${API_PREFIX}/settings`];
  if (action.type === 'wizard:state') return [`${API_PREFIX}/state`];
  if (action.type.startsWith('ui:') || action.type.startsWith('proxy:')) return [];
  return [`${API_PREFIX}/state`];
}

interface RawEvent {
  event: string;
  data: string;
}

function oversizedNativeRevision(line: Pick<StreamLineOverflow, 'head' | 'tail'>): number | undefined {
  // Go writes one compact data line with action first and the revision last.
  if (!line.head.startsWith('data: {"action":{')) return;
  const value = Number(line.tail.match(/,"revision":(\d+)}$/)?.[1]);
  return Number.isSafeInteger(value) ? value : undefined;
}

function readNativeHistory(
  Source: typeof EventSource,
  url: URL,
  after: number,
  through: number,
  maxDataBytes: number,
  signal: AbortSignal,
): Promise<{ revision: number; events: CommittedEvent[] }> {
  // WebKit's EventSource delivers replay bytes that its Fetch reader can stall on.
  const source = new Source(url, { withCredentials: true });
  const encoder = new TextEncoder();
  const events: CommittedEvent[] = [];
  let revision = after;
  return new Promise((resolve) => {
    let finished = false;
    const finish = () => {
      if (finished) return;
      finished = true;
      clearTimeout(deadline);
      signal.removeEventListener('abort', finish);
      source.close();
      resolve({ events, revision });
    };
    // Fall back to the normal fetch path if the snapshot cannot be reached.
    let deadline = setTimeout(finish, HISTORY_IDLE_MS);
    signal.addEventListener('abort', finish, { once: true });
    source.onerror = finish;
    source.addEventListener('gap', finish, { once: true });
    source.onmessage = ({ data }: MessageEvent<string>) => {
      if (finished) return;
      try {
        const oversized = data.length > maxDataBytes || encoder.encode(data).byteLength > maxDataBytes;
        const event = oversized ? undefined : parseCommittedEvent(data);
        const next = event?.revision ?? oversizedNativeRevision({ head: `data: ${data.slice(0, 64)}`, tail: data.slice(-64) });
        if (next === undefined || next > through) {
          finish();
          return;
        }
        if (next <= revision) return;
        if (event) events.push(event);
        revision = next;
        if (revision === through) {
          finish();
          return;
        }
        clearTimeout(deadline);
        deadline = setTimeout(finish, HISTORY_IDLE_MS);
      } catch {
        finish();
      }
    };
    if (signal.aborted) finish();
  });
}

async function* parseEventStream(
  body: ReadableStream<Uint8Array>,
  signal: AbortSignal,
  maxLineBytes: number,
  maxEventBytes: number,
  inspectOverflow: () => boolean,
): AsyncGenerator<RawEvent | StreamLineOverflow> {
  let event = '';
  let data: string[] = [];
  let eventBytes = 0;
  let oversized: StreamLineOverflow | undefined;
  const encoder = new TextEncoder();

  const dispatch = (): RawEvent | StreamLineOverflow | undefined => {
    const parsed = oversized ?? (data.length === 0 ? undefined : { event: event || 'message', data: data.join('\n') });
    event = '';
    data = [];
    eventBytes = 0;
    oversized = undefined;
    return parsed;
  };

  for await (const line of streamLines(responseBodyChunks(body, signal), maxLineBytes, inspectOverflow)) {
    if (line === '') {
      const parsed = dispatch();
      if (parsed !== undefined) yield parsed;
      continue;
    }

    if (oversized) throw oversized.error;
    if (typeof line !== 'string') {
      if (eventBytes !== 0) throw line.error;
      oversized = line;
      continue;
    }
    const lineBytes = encoder.encode(line).byteLength + 1;
    if (eventBytes + lineBytes > maxEventBytes) {
      const error = new StreamLimitError(`SSE event exceeds ${maxEventBytes} bytes`);
      if (eventBytes !== 0 || !inspectOverflow()) throw error;
      oversized = { head: line.slice(0, 64), tail: line.slice(-64), error };
      continue;
    }
    eventBytes += lineBytes;
    if (line.startsWith(':')) continue;
    const separator = line.indexOf(':');
    const field = separator < 0 ? line : line.slice(0, separator);
    const value = separator < 0 ? '' : line.slice(separator + 1).replace(/^ /, '');
    if (field === 'event') event = value;
    else if (field === 'data') data.push(value);
  }

  const parsed = dispatch();
  if (parsed !== undefined) yield parsed;
}

function parseCommittedEvent(data: string): CommittedEvent {
  const value = parseObject(data, 'event');
  if (!isRecord(value.action) || typeof value.action.id !== 'string' || typeof value.action.type !== 'string') {
    throw new TypeError('SSE event action is invalid');
  }
  return {
    kind: 'event',
    revision: revision(value.revision),
    action: {
      id: value.action.id,
      type: value.action.type,
      source: stringValue(value.action.source),
      payload: value.action.payload,
      time: stringValue(value.action.time),
    },
  };
}

function parseGap(data: string): EventGap {
  const value = parseObject(data, 'gap');
  return { kind: 'gap', after: revision(value.after), revision: revision(value.revision) };
}

function parseObject(data: string, name: string): Record<string, unknown> {
  let value: unknown;
  try {
    value = JSON.parse(data) as unknown;
  } catch {
    throw new TypeError(`SSE ${name} data is not valid JSON`);
  }
  if (!isRecord(value)) throw new TypeError(`SSE ${name} data is not an object`);
  return value;
}

function revision(value: unknown): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) {
    throw new TypeError('SSE revision must be a non-negative safe integer');
  }
  return value;
}

function backoff(attempt: number, minimum: number, maximum: number): number {
  return Math.min(maximum, minimum * 2 ** Math.min(attempt, 30));
}

function abortableDelay(milliseconds: number, signal: AbortSignal): Promise<void> {
  signal.throwIfAborted();
  return new Promise((resolve, reject) => {
    const onAbort = (): void => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', onAbort);
      resolve();
    }, milliseconds);
    signal.addEventListener('abort', onAbort, { once: true });
  });
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function stringValue(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined;
}

function nonNegativeInteger(value: number, name: string): number {
  if (!Number.isSafeInteger(value) || value < 0) throw new RangeError(`${name} must be non-negative`);
  return value;
}

function positiveInteger(value: number, name: string): number {
  if (!Number.isSafeInteger(value) || value <= 0) throw new RangeError(`${name} must be positive`);
  return value;
}
