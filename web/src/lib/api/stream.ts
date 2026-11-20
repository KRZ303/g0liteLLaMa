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

export interface StreamLineOverflow {
  head: string;
  tail: string;
  error: StreamLimitError;
}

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
export function streamLines(chunks: AsyncIterable<Uint8Array>, maxLineBytes?: number): AsyncGenerator<string>;
export function streamLines(
  chunks: AsyncIterable<Uint8Array>,
  maxLineBytes: number,
  inspectOverflow: () => boolean,
): AsyncGenerator<string | StreamLineOverflow>;
export async function* streamLines(
  chunks: AsyncIterable<Uint8Array>,
  maxLineBytes = DEFAULT_MAX_STREAM_LINE_BYTES,
  inspectOverflow?: () => boolean,
): AsyncGenerator<string | StreamLineOverflow> {
  const limit = positiveLimit(maxLineBytes, 'maxLineBytes');
  let carry = new Uint8Array();
  let carryLength = 0;
  let overflow: StreamLineOverflow | undefined;
  let tail: Uint8Array<ArrayBufferLike> = new Uint8Array();
  const decoder = new TextDecoder();
  const sampleBytes = 64;

  function append(part: Uint8Array): void {
    if (part.byteLength === 0) return;
    const length = carryLength + part.byteLength;
    if (!overflow && length > limit) {
      const error = new StreamLimitError(`stream line exceeds ${limit} bytes`);
      if (!inspectOverflow?.()) throw error;
      const head = joinBytes(carry.subarray(0, Math.min(carryLength, sampleBytes)), part.subarray(0, Math.max(0, sampleBytes - carryLength)));
      overflow = { head: decoder.decode(head), tail: '', error };
      tail = carry.slice(Math.max(0, carryLength - sampleBytes), carryLength);
      carry = new Uint8Array();
      carryLength = 0;
    }
    if (overflow) {
      tail = part.byteLength >= sampleBytes
        ? part.slice(-sampleBytes)
        : joinBytes(tail.subarray(Math.max(0, tail.byteLength + part.byteLength - sampleBytes)), part);
    } else {
      if (length > carry.byteLength) {
        const next = new Uint8Array(Math.min(limit, Math.max(length, carry.byteLength * 2)));
        next.set(carry.subarray(0, carryLength));
        carry = next;
      }
      carry.set(part, carryLength);
      carryLength = length;
    }
  }

  function takeLine(): string | StreamLineOverflow {
    if (overflow) {
      const line = { ...overflow, tail: decodeLine(tail) };
      overflow = undefined;
      tail = new Uint8Array();
      return line;
    }
    const line = decodeLine(carry.subarray(0, carryLength));
    carry = new Uint8Array();
    carryLength = 0;
    return line;
  }

  function decodeLine(bytes: Uint8Array): string {
    const end = bytes.at(-1) === 0x0d ? bytes.byteLength - 1 : bytes.byteLength;
    return decoder.decode(bytes.subarray(0, end));
  }

  for await (const chunk of chunks) {
    let start = 0;
    for (let index = 0; index < chunk.byteLength; index += 1) {
      if (chunk[index] !== 0x0a) continue;
      append(chunk.subarray(start, index));
      yield takeLine();
      start = index + 1;
    }
    append(chunk.subarray(start));
  }

  if (overflow || carryLength > 0) yield takeLine();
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
