import { nativeSessionToken } from '../session';
import { parseBaseOrigin } from './client';

const WEBSOCKET_PATH = '/g0litellama/v1/ws';

export const DEFAULT_MAX_WEBSOCKET_MESSAGE_BYTES = 1024 * 1024;

export interface LogEntry {
  seq: number;
  source: string;
  stream: string;
  line: string;
}

export type StatusSnapshot = Record<string, unknown>;
export type WebSocketConnectionState = 'connecting' | 'open' | 'reconnecting' | 'stopped';
export type WebSocketLike = Pick<
  WebSocket,
  'readyState' | 'send' | 'close' | 'onopen' | 'onmessage' | 'onerror' | 'onclose'
>;

export interface WebSocketSubscriptionOptions {
  baseOrigin: string;
  createSocket?: (url: string, protocols?: string[]) => WebSocketLike;
  signal?: AbortSignal;
  onLog?(entry: LogEntry): void;
  onStatus?(status: StatusSnapshot): void;
  onError?(error: unknown): void;
  onState?(state: WebSocketConnectionState): void;
  minReconnectMs?: number;
  maxReconnectMs?: number;
  maxMessageBytes?: number;
}

export interface WebSocketSubscription {
  readonly done: Promise<void>;
  stop(): void;
}

/** Existing API.md logs/status protocol; browser cookie handling stays native. */
export function subscribeLogsAndStatus(options: WebSocketSubscriptionOptions): WebSocketSubscription {
  const url = webSocketURL(options.baseOrigin);
  const sessionToken = nativeSessionToken();
  const protocols = sessionToken === '' ? undefined : [`g0session.${sessionToken}`];
  const createSocket =
    options.createSocket ??
    ((value: string, offered?: string[]) =>
      offered === undefined ? new WebSocket(value) : new WebSocket(value, offered));
  const minimum = nonNegativeInteger(options.minReconnectMs ?? 250, 'minReconnectMs');
  const maximum = nonNegativeInteger(options.maxReconnectMs ?? 10_000, 'maxReconnectMs');
  const maxMessageBytes = positiveInteger(
    options.maxMessageBytes ?? DEFAULT_MAX_WEBSOCKET_MESSAGE_BYTES,
    'maxMessageBytes',
  );
  if (maximum < minimum) throw new RangeError('maxReconnectMs must be at least minReconnectMs');

  let active: WebSocketLike | undefined;
  let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
  let reconnectAttempt = 0;
  let stopped = false;
  let resolveDone: () => void = () => undefined;
  const done = new Promise<void>((resolve) => {
    resolveDone = resolve;
  });

  const stop = (): void => {
    if (stopped) return;
    stopped = true;
    options.signal?.removeEventListener('abort', stop);
    if (reconnectTimer !== undefined) clearTimeout(reconnectTimer);
    reconnectTimer = undefined;
    const socket = active;
    active = undefined;
    if (socket !== undefined) {
      socket.onopen = null;
      socket.onmessage = null;
      socket.onerror = null;
      socket.onclose = null;
      socket.close(1000, 'client stop');
    }
    options.onState?.('stopped');
    resolveDone();
  };

  const scheduleReconnect = (): void => {
    if (stopped || reconnectTimer !== undefined) return;
    options.onState?.('reconnecting');
    const delay = Math.min(maximum, minimum * 2 ** Math.min(reconnectAttempt, 30));
    reconnectAttempt += 1;
    reconnectTimer = setTimeout(() => {
      reconnectTimer = undefined;
      connect();
    }, delay);
  };

  const connect = (): void => {
    if (stopped) return;
    options.onState?.(reconnectAttempt === 0 ? 'connecting' : 'reconnecting');
    let socket: WebSocketLike;
    try {
      socket = createSocket(url, protocols);
    } catch (error) {
      options.onError?.(error);
      scheduleReconnect();
      return;
    }
    active = socket;

    socket.onopen = () => {
      if (stopped || active !== socket) return;
      options.onState?.('open');
      try {
        socket.send(JSON.stringify({ type: 'status.get' }));
        socket.send(JSON.stringify({ type: 'logs.subscribe' }));
      } catch (error) {
        options.onError?.(error);
        socket.close();
      }
    };
    socket.onmessage = (message) => {
      if (stopped || active !== socket) return;
      try {
        handleMessage(message.data, maxMessageBytes, options);
        reconnectAttempt = 0;
      } catch (error) {
        options.onError?.(error);
      }
    };
    socket.onerror = () => {
      if (!stopped && active === socket) options.onError?.(new Error('WebSocket connection error'));
    };
    socket.onclose = () => {
      if (active === socket) active = undefined;
      scheduleReconnect();
    };
  };

  if (options.signal?.aborted) stop();
  else {
    options.signal?.addEventListener('abort', stop, { once: true });
    connect();
  }

  return { done, stop };
}

export function webSocketURL(baseOrigin: string): string {
  const url = parseBaseOrigin(baseOrigin);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  url.pathname = WEBSOCKET_PATH;
  return url.href;
}

function handleMessage(
  data: unknown,
  maxMessageBytes: number,
  options: WebSocketSubscriptionOptions,
): void {
  if (typeof data !== 'string') throw new TypeError('WebSocket message must be text');
  if (new TextEncoder().encode(data).byteLength > maxMessageBytes) {
    throw new RangeError(`WebSocket message exceeds ${maxMessageBytes} bytes`);
  }

  let message: unknown;
  try {
    message = JSON.parse(data) as unknown;
  } catch {
    throw new TypeError('WebSocket message is not valid JSON');
  }
  if (!isRecord(message) || typeof message.type !== 'string') {
    throw new TypeError('WebSocket message envelope is invalid');
  }

  if (message.type === 'status') {
    if (!isRecord(message.status)) throw new TypeError('WebSocket status payload is invalid');
    options.onStatus?.(message.status);
    return;
  }
  if (message.type === 'log') {
    if (!isLogEntry(message.entry)) throw new TypeError('WebSocket log payload is invalid');
    options.onLog?.(message.entry);
    return;
  }
  if (message.type === 'error' || message.type === 'api.error') {
    throw new Error(typeof message.message === 'string' ? message.message : 'WebSocket API error');
  }
  throw new TypeError(`unsupported WebSocket message type: ${message.type}`);
}

function isLogEntry(value: unknown): value is LogEntry {
  return (
    isRecord(value) &&
    typeof value.seq === 'number' &&
    Number.isSafeInteger(value.seq) &&
    value.seq >= 0 &&
    typeof value.source === 'string' &&
    typeof value.stream === 'string' &&
    typeof value.line === 'string'
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function nonNegativeInteger(value: number, name: string): number {
  if (!Number.isSafeInteger(value) || value < 0) throw new RangeError(`${name} must be non-negative`);
  return value;
}

function positiveInteger(value: number, name: string): number {
  if (!Number.isSafeInteger(value) || value <= 0) throw new RangeError(`${name} must be positive`);
  return value;
}
