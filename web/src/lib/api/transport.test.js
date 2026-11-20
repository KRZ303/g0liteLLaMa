import { afterEach, describe, expect, mock, test } from 'bun:test';

// The desktop shell authenticates every request with the fragment token. Mock
// the session module so the transport assertions do not depend on browser
// history or on test-file ordering.
const SESSION_TOKEN = 'C'.repeat(43);
let activeToken = SESSION_TOKEN;
mock.module(new URL('../session.ts', import.meta.url).pathname, () => ({
  consumeNativeToken: () => activeToken,
  nativeSessionToken: () => activeToken,
  nativeSessionHeaders: () => (activeToken === '' ? {} : { Authorization: `Bearer ${activeToken}` }),
  isNativeSession: () => activeToken !== '',
}));

afterEach(() => {
  activeToken = SESSION_TOKEN;
});

const {
  ApiError,
  createApiClient,
  invalidationTargetsForAction,
  streamLines,
  streamingFetch,
  subscribeEvents,
  subscribeLogsAndStatus,
} = await import('./index');

const encoder = new TextEncoder();
const decoder = new TextDecoder();

describe('fetch client', () => {
  test('uses explicit origin, cookies, typed JSON, and AbortSignal', async () => {
    let request;
    const client = createApiClient({
      baseOrigin: 'http://127.0.0.1:49152',
      fetch: async (input, init) => {
        request = { input: String(input), init };
        return Response.json({ revision: 3 });
      },
    });

    const controller = new AbortController();
    expect(await client.request('/g0litellama/v1/state', { signal: controller.signal })).toEqual({ revision: 3 });
    expect(request.input).toBe('http://127.0.0.1:49152/g0litellama/v1/state');
    expect(request.init.credentials).toBe('include');
    expect(request.init.signal).toBe(controller.signal);
    expect(new Headers(request.init.headers).get('authorization')).toBe(`Bearer ${SESSION_TOKEN}`);

    let overrideHeaders;
    const overridden = createApiClient({
      baseOrigin: 'http://127.0.0.1:49152',
      fetch: async (_input, init) => {
        overrideHeaders = new Headers(init.headers);
        return Response.json({ ok: true });
      },
    });
    await overridden.request('/g0litellama/v1/health', {
      headers: { authorization: 'Bearer caller-supplied' },
    });
    expect(overrideHeaders.get('authorization')).toBe('Bearer caller-supplied');

    const aborted = createApiClient({
      baseOrigin: 'http://127.0.0.1:49152',
      fetch: (_input, init) =>
        new Promise((_resolve, reject) => {
          init.signal.addEventListener('abort', () => reject(init.signal.reason), { once: true });
        }),
    });
    const pending = aborted.request('/g0litellama/v1/status', { signal: controller.signal });
    controller.abort();
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
  });

  test('normalizes native and OpenAI errors and bounds JSON before parsing', async () => {
    const native = createApiClient({
      baseOrigin: 'http://127.0.0.1:9379',
      fetch: async () => Response.json({ error: 'invalid runner', code: 'bad_request' }, { status: 400 }),
    });
    const openAI = createApiClient({
      baseOrigin: 'http://127.0.0.1:9379',
      fetch: async () =>
        Response.json(
          { error: { message: 'runner unavailable', type: 'api_error', param: null, code: 'internal_error' } },
          { status: 502 },
        ),
    });
    const bounded = createApiClient({
      baseOrigin: 'http://127.0.0.1:9379',
      maxJsonBytes: 8,
      fetch: async () => new Response('{"too":"large"}'),
    });

    await expect(native.request('/g0litellama/v1/runners')).rejects.toMatchObject({
      name: 'ApiError',
      status: 400,
      code: 'bad_request',
      message: 'invalid runner',
    });
    await expect(openAI.request('/v1/models')).rejects.toMatchObject({
      name: 'ApiError',
      status: 502,
      code: 'internal_error',
      type: 'api_error',
      message: 'runner unavailable',
    });
    try {
      await bounded.request('/g0litellama/v1/state');
      throw new Error('expected bound failure');
    } catch (error) {
      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({ code: 'response_too_large' });
    }
  });
});

test('SSE advances the revision and survives a consumer callback failure', async () => {
  const abort = new AbortController();
  const urls = [];
  const invalidations = [];
  const errors = [];
  let fetchCount = 0;

  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    fetch: async (input, init) => {
      urls.push(String(input));
      expect(init.credentials).toBe('include');
      fetchCount += 1;
      if (fetchCount <= 2) {
        return new Response(
          `data: ${JSON.stringify({
            action: { id: 'runner-6', type: 'runner:start', source: 'api', payload: { runnerId: 'main' } },
            revision: 6,
          })}\n\n`,
          { headers: { 'content-type': 'text/event-stream', 'X-G0LiteLLaMa-Event-Stream-Mode': 'replayable' } },
        );
      }
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: (targets, event) => {
      invalidations.push({ targets: [...targets], event });
      if (invalidations.length === 1) throw new Error('consumer did not commit');
    },
    onError: (error) => errors.push(error),
  });

  await subscription.done;
  expect(urls.map((value) => new URL(value).searchParams.get('after'))).toEqual(['5', '6', '6']);
  expect(subscription.revision()).toBe(6);
  expect(invalidations[0].targets).toEqual([
    '/g0litellama/v1/state/runners',
    '/g0litellama/v1/status',
    '/g0litellama/v1/tasks/runner-6',
  ]);
  expect(invalidations[0].event).toMatchObject({ kind: 'event', revision: 6 });
  expect(errors).toHaveLength(1);
  expect(
    invalidationTargetsForAction({ id: 'task', type: 'task:progress', payload: { taskId: 'download/1' } }),
  ).toEqual(['/g0litellama/v1/tasks/download%2F1']);
  expect(
    invalidationTargetsForAction({ id: 'action/task', type: 'runner:start', payload: { runnerId: 'main' } }),
  ).toContain('/g0litellama/v1/tasks/action%2Ftask');
  expect(invalidationTargetsForAction({ id: 'override', type: 'backend:override', payload: { runtime: 'llamacpp', backend: 'cuda' } })).toEqual([
    '/g0litellama/v1/backend-readiness',
    '/g0litellama/v1/launch/discovery',
  ]);
  expect(errors).toHaveLength(1);
});

test('SSE gap advances the committed cursor and resumes from the gap revision', async () => {
  const abort = new AbortController();
  const afters = [];
  const invalidations = [];
  let fetchCount = 0;

  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    fetch: async (input) => {
      afters.push(new URL(String(input)).searchParams.get('after'));
      fetchCount += 1;
      if (fetchCount === 1) {
        return new Response('event: gap\ndata: {"after":5,"revision":9}\n\n', {
          headers: { 'content-type': 'text/event-stream' },
        });
      }
      if (fetchCount === 2) {
        return new Response(
          `data: ${JSON.stringify({
            action: { id: 'runner-10', type: 'runner:start', source: 'api', payload: { runnerId: 'main' } },
            revision: 10,
          })}\n\n`,
          { headers: { 'content-type': 'text/event-stream' } },
        );
      }
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: (targets, cause) => {
      invalidations.push({ targets: [...targets], cause });
    },
  });

  await subscription.done;
  // After the gap, the client resumes from the gap revision (9), not the stale 5,
  // so the contiguous event at 10 is delivered instead of provoking another gap.
  expect(afters).toEqual(['5', '9', '10']);
  expect(subscription.revision()).toBe(10);
  expect(invalidations[0].cause).toMatchObject({ kind: 'gap', after: 5, revision: 9 });
  expect(invalidations[0].targets).toEqual(['/g0litellama/v1/state']);
  expect(invalidations[1].cause).toMatchObject({ kind: 'event', revision: 10 });
});

test('SSE line and event buffers are bounded', async () => {
  const lineFailure = await captureSSEFailure('data: 123456789\n\n', {
    maxLineBytes: 8,
    maxEventBytes: 32,
  });
  expect(lineFailure).toBeInstanceOf(RangeError);
  expect(lineFailure.message).toContain('stream line exceeds 8 bytes');

  const eventFailure = await captureSSEFailure('data: 1234\ndata: 5678\n\n', {
    maxLineBytes: 16,
    maxEventBytes: 16,
  });
  expect(eventFailure).toBeInstanceOf(RangeError);
  expect(eventFailure.message).toContain('SSE event exceeds 16 bytes');
});

test('WebSocket uses cookie-compatible URL, existing protocol, and bounded reconnect delay', async () => {
  const sockets = [];
  const urls = [];
  const offered = [];
  const logs = [];
  const statuses = [];
  const states = [];
  const subscription = subscribeLogsAndStatus({
    baseOrigin: 'https://127.0.0.1:49152',
    minReconnectMs: 10,
    maxReconnectMs: 10,
    createSocket: (url, protocols) => {
      urls.push(url);
      offered.push(protocols);
      const socket = new FakeSocket();
      sockets.push(socket);
      return socket;
    },
    onLog: (entry) => logs.push(entry),
    onStatus: (status) => statuses.push(status),
    onState: (state) => states.push(state),
  });

  expect(urls).toEqual(['wss://127.0.0.1:49152/g0litellama/v1/ws']);
  expect(offered).toEqual([[`g0session.${SESSION_TOKEN}`]]);
  sockets[0].open();
  expect(sockets[0].sent.map(JSON.parse)).toEqual([{ type: 'status.get' }, { type: 'logs.subscribe' }]);
  sockets[0].message({ type: 'status', status: { runtime: { state: 'running' } } });
  sockets[0].message({
    type: 'log',
    entry: { seq: 1, source: 'runtime', stream: 'stdout', line: 'ready' },
  });
  expect(statuses).toEqual([{ runtime: { state: 'running' } }]);
  expect(logs).toEqual([{ seq: 1, source: 'runtime', stream: 'stdout', line: 'ready' }]);

  sockets[0].disconnect();
  expect(sockets).toHaveLength(1);
  await delay(20);
  expect(sockets).toHaveLength(2);
  subscription.stop();
  await subscription.done;
  expect(sockets[1].closed).toBe(true);
  expect(states).toEqual(['connecting', 'open', 'reconnecting', 'stopped']);
});

describe('desktop session headers', () => {
  test('SSE sends, omits, and lets the caller override the session header', async () => {
    expect((await captureSSEHeaders()).get('authorization')).toBe(`Bearer ${SESSION_TOKEN}`);

    activeToken = '';
    expect((await captureSSEHeaders()).get('authorization')).toBeNull();

    activeToken = SESSION_TOKEN;
    const overridden = await captureSSEHeaders({ headers: { authorization: 'Bearer caller-supplied' } });
    expect(overridden.get('authorization')).toBe('Bearer caller-supplied');
  });

  test('streaming fetch sends, omits, and lets the caller override the session header', async () => {
    expect((await captureStreamHeaders()).get('authorization')).toBe(`Bearer ${SESSION_TOKEN}`);

    activeToken = '';
    expect((await captureStreamHeaders()).get('authorization')).toBeNull();

    activeToken = SESSION_TOKEN;
    const overridden = await captureStreamHeaders({ headers: { authorization: 'Bearer caller-supplied' } });
    expect(overridden.get('authorization')).toBe('Bearer caller-supplied');
  });
});

async function captureSSEHeaders(options = {}) {
  const abort = new AbortController();
  let headers;
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:9379',
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    ...options,
    fetch: async (_input, init) => {
      headers = new Headers(init.headers);
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: () => undefined,
  });
  await subscription.done;
  return headers;
}

async function captureStreamHeaders(init) {
  let headers;
  for await (const _chunk of streamingFetch({
    baseOrigin: 'http://127.0.0.1:9379',
    path: '/v1/chat/completions',
    init,
    fetch: async (_input, requestInit) => {
      headers = new Headers(requestInit.headers);
      return new Response(null);
    },
  })) {
    // The empty body yields no chunks.
  }
  return headers;
}

describe('streaming fetch', () => {
  test('yields incremental bounded chunks with credentials', async () => {
    let credentials;
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(encoder.encode('abcd'));
        controller.enqueue(encoder.encode('ef'));
        controller.close();
      },
    });
    const chunks = [];
    for await (const chunk of streamingFetch({
      baseOrigin: 'http://127.0.0.1:9379',
      path: '/v1/chat/completions',
      maxChunkBytes: 3,
      fetch: async (_input, init) => {
        credentials = init.credentials;
        return new Response(body);
      },
    })) {
      chunks.push(decoder.decode(chunk));
    }
    expect(credentials).toBe('include');
    expect(chunks).toEqual(['abc', 'd', 'ef']);
  });

  test('aborts an active response stream and bounds line carry', async () => {
    let cancelled = false;
    const body = new ReadableStream({
      start(controller) {
        controller.enqueue(encoder.encode('one'));
      },
      cancel() {
        cancelled = true;
      },
    });
    const abort = new AbortController();
    const iterator = streamingFetch({
      baseOrigin: 'http://127.0.0.1:9379',
      path: '/v1/chat/completions',
      signal: abort.signal,
      fetch: async () => new Response(body),
    })[Symbol.asyncIterator]();

    expect(decoder.decode((await iterator.next()).value)).toBe('one');
    abort.abort();
    await expect(iterator.next()).rejects.toMatchObject({ name: 'AbortError' });
    expect(cancelled).toBe(true);

    async function* oversizedLine() {
      yield encoder.encode('1234');
    }
    const read = async () => {
      for await (const _line of streamLines(oversizedLine(), 3)) {
        // no-op
      }
    };
    await expect(read()).rejects.toThrow('stream line exceeds 3 bytes');
  });
});

class FakeSocket {
  /** @type {0 | 1 | 2 | 3} */
  readyState = 0;
  sent = [];
  closed = false;
  onopen = null;
  onmessage = null;
  onerror = null;
  onclose = null;

  send(data) {
    this.sent.push(data);
  }

  close() {
    this.closed = true;
    this.readyState = 3;
  }

  open() {
    this.readyState = 1;
    this.onopen?.({});
  }

  message(value) {
    this.onmessage?.({ data: JSON.stringify(value) });
  }

  disconnect() {
    this.readyState = 3;
    this.onclose?.({});
  }
}

function delay(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

async function captureSSEFailure(body, limits) {
  let subscription;
  let failure;
  subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:9379',
    minReconnectMs: 0,
    maxReconnectMs: 0,
    ...limits,
    fetch: async () => new Response(body),
    onInvalidate: () => undefined,
    onError: (error) => {
      failure = error;
      subscription.stop();
    },
  });
  await subscription.done;
  return failure;
}
