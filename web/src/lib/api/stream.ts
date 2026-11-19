import {
  apiErrorFromResponse,
  DEFAULT_MAX_JSON_BYTES,
  mergeSessionHeaders,
  parseBaseOrigin,
  resolveApiURL,
  type FetchLike,
} from './client';

export const DEFAULT_MAX_STREAM_CHUNK_BYTES = 64 * 1024;
export const DEFAULT_MAX_STREAM_LINE_BYTES = 64 * 1024;

export class StreamLimitError extends RangeError {}

export interface StreamingFetchOptions {
  baseOrigin: string;
  path: string;
  init?: RequestInit;
  signal?: AbortSignal;
  fetch?: FetchLike;
  maxErrorBytes?: number;
  maxChunkBytes?: number;
}

/** Incremental same-origin fetch for OpenAI-compatible streaming responses. */
export async function* streamingFetch(options: StreamingFetchOptions): AsyncGenerator<Uint8Array> {
  const origin = parseBaseOrigin(options.baseOrigin);
  const signal = options.signal ?? options.init?.signal ?? undefined;
  signal?.throwIfAborted();
  const response = await (options.fetch ?? fetch)(resolveApiURL(origin, options.path), {
    ...options.init,
    headers: mergeSessionHeaders(options.init?.headers),
    credentials: 'include',
    signal,
  });
  if (!response.ok) {
    throw await apiErrorFromResponse(response, options.maxErrorBytes ?? DEFAULT_MAX_JSON_BYTES);
  }
  if (response.body === null) return;
  yield* responseBodyChunks(response.body, signal, options.maxChunkBytes);
}

export async function* responseBodyChunks(
  body: ReadableStream<Uint8Array>,
  signal?: AbortSignal,
  maxChunkBytes = DEFAULT_MAX_STREAM_CHUNK_BYTES,
): AsyncGenerator<Uint8Array> {
  const limit = positiveLimit(maxChunkBytes, 'maxChunkBytes');
  const reader = body.getReader();
  let complete = false;
  const abort = (): void => {
    void reader.cancel(signal?.reason).catch(() => undefined);
  };
  signal?.addEventListener('abort', abort, { once: true });
  try {
    for (;;) {
      signal?.throwIfAborted();
      const { done, value } = await reader.read();
      signal?.throwIfAborted();
      if (done) {
        complete = true;
        return;
      }
      for (let offset = 0; offset < value.byteLength; offset += limit) {
        signal?.throwIfAborted();
        yield value.slice(offset, Math.min(offset + limit, value.byteLength));
      }
    }
  } finally {
    signal?.removeEventListener('abort', abort);
    if (!complete) await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}

/** UTF-8 lines with bounded carry, suitable for SSE/OpenAI line streams. */
export async function* streamLines(
  chunks: AsyncIterable<Uint8Array>,
  maxLineBytes = DEFAULT_MAX_STREAM_LINE_BYTES,
): AsyncGenerator<string> {
  const limit = positiveLimit(maxLineBytes, 'maxLineBytes');
  let carry: Uint8Array<ArrayBufferLike> = new Uint8Array();
  const decoder = new TextDecoder();

  for await (const chunk of chunks) {
    let start = 0;
    for (let index = 0; index < chunk.byteLength; index += 1) {
      if (chunk[index] !== 0x0a) continue;
      if (carry.byteLength + index - start > limit) throw new StreamLimitError(`stream line exceeds ${limit} bytes`);
      const line = joinBytes(carry, chunk.subarray(start, index));
      const end = line.at(-1) === 0x0d ? line.byteLength - 1 : line.byteLength;
      yield decoder.decode(line.subarray(0, end));
      carry = new Uint8Array();
      start = index + 1;
    }
    if (carry.byteLength + chunk.byteLength - start > limit) {
      throw new StreamLimitError(`stream line exceeds ${limit} bytes`);
    }
    carry = joinBytes(carry, chunk.subarray(start));
  }

  if (carry.byteLength > 0) {
    const end = carry.at(-1) === 0x0d ? carry.byteLength - 1 : carry.byteLength;
    yield decoder.decode(carry.subarray(0, end));
  }
}

function joinBytes(left: Uint8Array<ArrayBufferLike>, right: Uint8Array<ArrayBufferLike>): Uint8Array<ArrayBufferLike> {
  if (left.byteLength === 0) return right.slice();
  if (right.byteLength === 0) return left;
  const joined = new Uint8Array(left.byteLength + right.byteLength);
  joined.set(left);
  joined.set(right, left.byteLength);
  return joined;
}

function positiveLimit(value: number, name: string): number {
  if (!Number.isSafeInteger(value) || value <= 0) throw new RangeError(`${name} must be positive`);
  return value;
}
