import { nativeSessionHeaders } from '../session';

export const DEFAULT_MAX_JSON_BYTES = 1024 * 1024;

export type FetchLike = typeof fetch;

export interface ApiErrorOptions {
  status: number;
  code?: string;
  type?: string;
  param?: unknown;
  body?: unknown;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly type?: string;
  readonly param?: unknown;
  readonly body?: unknown;

  constructor(message: string, options: ApiErrorOptions) {
    super(message);
    this.name = 'ApiError';
    this.status = options.status;
    this.code = options.code;
    this.type = options.type;
    this.param = options.param;
    this.body = options.body;
  }
}

export interface JsonRequestInit extends RequestInit {
  maxResponseBytes?: number;
}

export interface ApiClient {
  request<T = unknown>(path: string, init?: JsonRequestInit): Promise<T>;
}

export interface ApiClientOptions {
  /** Exact readiness origin in desktop mode, or explicit dev/server origin. */
  baseOrigin: string;
  fetch?: FetchLike;
  maxJsonBytes?: number;
}

/**
 * Session headers are applied first so an explicit caller header wins on any
 * shared key, including a case-different `authorization`.
 */
export function mergeSessionHeaders(...layers: Array<HeadersInit | undefined>): Headers {
  const merged = new Headers(nativeSessionHeaders());
  for (const layer of layers) {
    if (layer === undefined) continue;
    new Headers(layer).forEach((value, key) => merged.set(key, value));
  }
  return merged;
}

export function createApiClient(options: ApiClientOptions): ApiClient {
  const origin = parseBaseOrigin(options.baseOrigin);
  const fetcher = options.fetch ?? fetch;
  const defaultLimit = positiveLimit(options.maxJsonBytes ?? DEFAULT_MAX_JSON_BYTES);

  return {
    async request<T>(path: string, init: JsonRequestInit = {}): Promise<T> {
      const { maxResponseBytes = defaultLimit, ...requestInit } = init;
      const response = await fetcher(resolveApiURL(origin, path), {
        ...requestInit,
        headers: mergeSessionHeaders(requestInit.headers),
        credentials: 'include',
      });
      return responseJSON<T>(response, positiveLimit(maxResponseBytes));
    },
  };
}

export function parseBaseOrigin(value: string): URL {
  const url = new URL(value);
  if (
    (url.protocol !== 'http:' && url.protocol !== 'https:') ||
    url.username !== '' ||
    url.password !== '' ||
    (url.pathname !== '' && url.pathname !== '/') ||
    url.search !== '' ||
    url.hash !== ''
  ) {
    throw new TypeError('baseOrigin must be an HTTP(S) origin without credentials, path, query, or fragment');
  }
  return new URL(url.origin);
}

export function resolveApiURL(baseOrigin: string | URL, path: string): URL {
  const origin = typeof baseOrigin === 'string' ? parseBaseOrigin(baseOrigin) : baseOrigin;
  const url = new URL(path, origin);
  if (url.origin !== origin.origin) {
    throw new TypeError('API path must stay on baseOrigin');
  }
  return url;
}

export async function responseJSON<T>(response: Response, maxBytes = DEFAULT_MAX_JSON_BYTES): Promise<T> {
  let bytes: Uint8Array;
  try {
    bytes = await readBoundedResponse(response, positiveLimit(maxBytes));
  } catch (error) {
    if (error instanceof ResponseTooLargeError) {
      throw new ApiError(error.message, {
        status: response.status,
        code: 'response_too_large',
      });
    }
    throw error;
  }

  const text = new TextDecoder().decode(bytes);
  const body = text === '' ? undefined : parseJSON(text);
  if (!response.ok) {
    throw apiError(response, body ?? text);
  }
  if (text !== '' && body === undefined) {
    throw new ApiError('response was not valid JSON', {
      status: response.status,
      code: 'invalid_response',
      body: text,
    });
  }
  return body as T;
}

export async function apiErrorFromResponse(
  response: Response,
  maxBytes = DEFAULT_MAX_JSON_BYTES,
): Promise<ApiError> {
  try {
    const text = new TextDecoder().decode(await readBoundedResponse(response, positiveLimit(maxBytes)));
    return apiError(response, parseJSON(text) ?? text);
  } catch (error) {
    if (error instanceof ResponseTooLargeError) {
      return new ApiError(error.message, {
        status: response.status,
        code: 'response_too_large',
      });
    }
    throw error;
  }
}

function apiError(response: Response, body: unknown): ApiError {
  const fallback = response.statusText || `HTTP ${response.status}`;
  if (isRecord(body)) {
    if (typeof body.error === 'string') {
      return new ApiError(body.error, {
        status: response.status,
        code: stringValue(body.code),
        body,
      });
    }
    if (isRecord(body.error)) {
      return new ApiError(stringValue(body.error.message) ?? fallback, {
        status: response.status,
        code: stringValue(body.error.code),
        type: stringValue(body.error.type),
        param: body.error.param,
        body,
      });
    }
  }
  return new ApiError(typeof body === 'string' && body.trim() !== '' ? body.trim() : fallback, {
    status: response.status,
    body,
  });
}

async function readBoundedResponse(response: Response, maxBytes: number): Promise<Uint8Array> {
  const declaredLength = response.headers.get('content-length');
  if (declaredLength !== null && Number(declaredLength) > maxBytes) {
    throw new ResponseTooLargeError(maxBytes);
  }
  if (response.body === null) {
    return new Uint8Array();
  }

  const reader = response.body.getReader();
  const chunks: Uint8Array[] = [];
  let length = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      length += value.byteLength;
      if (length > maxBytes) {
        await reader.cancel();
        throw new ResponseTooLargeError(maxBytes);
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }

  const body = new Uint8Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    body.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return body;
}

class ResponseTooLargeError extends Error {
  constructor(maxBytes: number) {
    super(`response body exceeds ${maxBytes} bytes`);
  }
}

function positiveLimit(value: number): number {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new RangeError('byte limit must be a positive safe integer');
  }
  return value;
}

function parseJSON(text: string): unknown | undefined {
  if (text === '') return undefined;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return undefined;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function stringValue(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined;
}
