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
import { DEFAULT_MAX_STREAM_LINE_BYTES, responseBodyChunks, StreamLimitError, streamLines } from './stream';

const EVENTS_PATH = '/g0litellama/v1/events/stream';
const API_PREFIX = '/g0litellama/v1';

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
  if (maxReconnectMs < minReconnectMs) throw new RangeError('maxReconnectMs must be at least minReconnectMs');

  let committedRevision = revision(options.after ?? 0);
  let reconnectAttempt = 0;
  let needsRecovery = false;
  const controller = new AbortController();
  const forwardAbort = (): void => controller.abort(options.signal?.reason);
  if (options.signal?.aborted) forwardAbort();
  else options.signal?.addEventListener('abort', forwardAbort, { once: true });

  const done = (async (): Promise<void> => {
    while (!controller.signal.aborted) {
      options.onState?.(reconnectAttempt === 0 ? 'connecting' : 'reconnecting');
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
        const response = await fetcher(url, {
          credentials: 'include',
          headers: mergeSessionHeaders({ Accept: 'text/event-stream' }, options.headers),
          signal: controller.signal,
        });
        if (!response.ok) throw await apiErrorFromResponse(response, DEFAULT_MAX_JSON_BYTES);
        if (response.body === null) {
          throw new ApiError('event stream response had no body', {
            status: response.status,
            code: 'invalid_response',
          });
        }

        options.onMode?.(response.headers.get('X-G0LiteLLaMa-Event-Stream-Mode') ?? '');
        options.onState?.('connected');
        for await (const raw of parseEventStream(response.body, controller.signal, maxLineBytes, maxEventBytes)) {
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
          try {
            await options.onEvent?.(event);
          } catch (error) {
            // A subscriber failure is not a transport failure.
            options.onError?.(error);
          }
          const targets = invalidationTargetsForAction(event.action);
          if (targets.length > 0) {
            await invalidateSafely(options, targets, event);
          }
          committedRevision = event.revision;
          reconnectAttempt = 0;
        }
      } catch (error) {
        if (controller.signal.aborted) break;
        if (error instanceof StreamLimitError) needsRecovery = true;
        options.onError?.(error);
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

async function* parseEventStream(
  body: ReadableStream<Uint8Array>,
  signal: AbortSignal,
  maxLineBytes: number,
  maxEventBytes: number,
): AsyncGenerator<RawEvent> {
  let event = '';
  let data: string[] = [];
  let eventBytes = 0;
  const encoder = new TextEncoder();

  const dispatch = (): RawEvent | undefined => {
    if (data.length === 0) return undefined;
    const parsed = { event: event || 'message', data: data.join('\n') };
    event = '';
    data = [];
    eventBytes = 0;
    return parsed;
  };

  for await (const line of streamLines(responseBodyChunks(body, signal), maxLineBytes)) {
    if (line === '') {
      const parsed = dispatch();
      if (parsed !== undefined) yield parsed;
      else {
        event = '';
        eventBytes = 0;
      }
      continue;
    }

    eventBytes += encoder.encode(line).byteLength + 1;
    if (eventBytes > maxEventBytes) throw new StreamLimitError(`SSE event exceeds ${maxEventBytes} bytes`);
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
