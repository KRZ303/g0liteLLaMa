import { expect, test } from 'bun:test';

import { subscribeEvents } from './sse';

const prefix = '/g0litellama/v1';
const successor = 'data: {"revision":10,"action":{"id":"next","type":"ui:select-tab"}}\n\n';

for (const [name, malformed] of [
  ['JSON', 'data: {\n\n'],
  ['action with a valid revision', 'data: {"revision":6,"action":null}\n\n'],
  ['gap', 'event: gap\ndata: {"after":5,"revision":"invalid"}\n\n'],
] as const) {
  test(`SSE recovers a malformed ${name} tail from an authoritative revision`, async () => {
    const abort = new AbortController();
    const requests: string[] = [];
    const errors: unknown[] = [];
    const invalidations: string[][] = [];
    let streams = 0;
    const subscription = subscribeEvents({
      baseOrigin: 'http://127.0.0.1:49152',
      after: 5,
      signal: abort.signal,
      minReconnectMs: 0,
      maxReconnectMs: 0,
      headers: { authorization: 'Bearer recovery-test' },
      fetch: async (input, init) => {
        const url = new URL(String(input));
        requests.push(url.pathname + url.search);
        expect(init?.credentials).toBe('include');
        expect(new Headers(init?.headers).get('authorization')).toBe('Bearer recovery-test');
        if (url.pathname === `${prefix}/state`) return Response.json({ revision: 9 });
        streams += 1;
        if (streams === 1) return new Response(malformed);
        if (streams === 2) return new Response(successor);
        abort.abort();
        throw abort.signal.reason;
      },
      onInvalidate: (targets) => { invalidations.push([...targets]); },
      onEvent: () => { throw new Error('event callback failed'); },
      onError: (error) => errors.push(error),
    });
    await subscription.done;
    expect(requests).toEqual([
      `${prefix}/events/stream?after=5`, `${prefix}/state`,
      `${prefix}/events/stream?after=9`, `${prefix}/events/stream?after=10`,
    ]);
    expect(subscription.revision()).toBe(10);
    expect(invalidations).toEqual([[`${prefix}/state`]]);
    expect(errors).toHaveLength(2);
  });
}

test('SSE retries failed authoritative recovery without replaying the malformed tail', async () => {
  const abort = new AbortController();
  const requests: string[] = [];
  const errors: unknown[] = [];
  let states = 0;
  let streams = 0;
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    signal: abort.signal,
    minReconnectMs: 1,
    maxReconnectMs: 2,
    fetch: async (input) => {
      const url = new URL(String(input));
      requests.push(url.pathname + url.search);
      if (url.pathname === `${prefix}/state`) {
        states += 1;
        if (states === 1) return Response.json({ error: 'temporarily unavailable' }, { status: 503 });
        if (states === 2) return Response.json({ revision: -1 });
        return Response.json({ revision: 9 });
      }
      streams += 1;
      if (streams === 1) return new Response('data: {\n\n');
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: () => { throw new Error('refresh callback failed'); },
    onError: (error) => errors.push(error),
  });
  // Bound the regression even if the broken client repeatedly opens the stream.
  const timeout = setTimeout(() => abort.abort(), 1000);
  try {
    await subscription.done;
  } finally {
    clearTimeout(timeout);
  }
  expect(requests).toEqual([
    `${prefix}/events/stream?after=5`, `${prefix}/state`, `${prefix}/state`, `${prefix}/state`,
    `${prefix}/events/stream?after=9`,
  ]);
  expect(subscription.revision()).toBe(9);
  expect(errors).toHaveLength(4);
});

for (const [name, body, limits] of [
  ['line', `data: ${'x'.repeat(30)}\n\n`, { maxLineBytes: 20 }],
  ['event', 'data: 1234567890\ndata: 1234567890\n\n', { maxEventBytes: 20 }],
] as const) {
  test(`SSE recovers an oversized ${name} tail before reconnecting`, async () => {
    const abort = new AbortController();
    const requests: string[] = [];
    const errors: unknown[] = [];
    let streams = 0;
    const subscription = subscribeEvents({
      baseOrigin: 'http://127.0.0.1:49152',
      after: 5,
      signal: abort.signal,
      minReconnectMs: 0,
      maxReconnectMs: 0,
      ...limits,
      fetch: async (input) => {
        const url = new URL(String(input));
        requests.push(url.pathname + url.search);
        if (url.pathname === `${prefix}/state`) return Response.json({ revision: 9 });
        streams += 1;
        if (streams === 1) return new Response(body);
        abort.abort();
        throw abort.signal.reason;
      },
      onInvalidate: () => undefined,
      onError: (error) => errors.push(error),
    });
    await subscription.done;
    expect(requests).toEqual([
      `${prefix}/events/stream?after=5`, `${prefix}/state`, `${prefix}/events/stream?after=9`,
    ]);
    expect(subscription.revision()).toBe(9);
    expect(errors).toHaveLength(1);
    expect(errors[0]).toBeInstanceOf(RangeError);
  });
}

const replayHeaders = { 'X-G0LiteLLaMa-Event-Stream-Mode': 'replayable' };

function nativeEvent(revision: number, detail = ''): string {
  return `data: ${JSON.stringify({ action: { id: 'fixture', type: 'ui:select-tab', payload: detail }, revision })}\n\n`;
}

function replayFixture(onStart?: () => void) {
  const requests: string[] = [];
  let source: FakeEventSource | undefined;

  class FakeEventSource extends EventTarget {
    closed = false;
    onmessage?: (event: MessageEvent<string>) => void;

    constructor(input: URL, options: EventSourceInit) {
      super();
      expect(options.withCredentials).toBe(true);
      requests.push(input.pathname + input.search);
      source = this;
      if (onStart) queueMicrotask(onStart);
    }

    send(revision: number, detail?: string) {
      this.onmessage?.(new MessageEvent('message', { data: nativeEvent(revision, detail).slice(6, -2) }));
    }

    close() {
      this.closed = true;
    }
  }

  return {
    requests,
    get source() {
      if (source === undefined) throw new Error('Native replay did not start');
      return source;
    },
    nativeReplay: FakeEventSource as unknown as typeof EventSource,
  };
}

test.each([
  { name: 'snapshot reached', nativeLast: 8, fetchAfter: 8, live: nativeEvent(9) },
  { name: 'native packet beyond snapshot', nativeLast: 9, fetchAfter: 7, live: nativeEvent(8) + nativeEvent(9) },
])('native history skips oversized frames and resumes with fetch when $name', async ({ nativeLast, fetchAfter, live }) => {
  const fixture = replayFixture();
  const deliveries: number[] = [];
  const abort = new AbortController();
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    historicalReplayThrough: 8,
    nativeReplay: fixture.nativeReplay,
    maxLineBytes: 100,
    signal: abort.signal,
    fetch: async (input) => {
      const url = new URL(String(input));
      fixture.requests.push(url.pathname + url.search);
      if (fixture.requests.length > 2) abort.abort();
      abort.signal.throwIfAborted();
      return new Response(live, { headers: replayHeaders });
    },
    onInvalidate: () => undefined,
    onEvent: (event) => {
      deliveries.push(event.revision);
      if (event.revision === 9) abort.abort();
    },
  });
  fixture.source.send(6);
  fixture.source.send(7, 'é'.repeat(16));
  fixture.source.send(nativeLast);

  await subscription.done;
  expect(fixture.source.closed).toBe(true);
  expect(fixture.requests).toEqual([
    `${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=${fetchAfter}`,
  ]);
  expect(deliveries).toEqual([6, 8, 9]);
  expect(subscription.revision()).toBe(9);
});

test.each([503, 200])('native history retries from the last revision after fallback HTTP %i', async (status) => {
  const fixture = replayFixture(() => {
    if (fixture.requests.length !== 3) return;
    if (status === 503) fixture.source.send(7);
    fixture.source.send(8);
  });
  const deliveries: number[] = [];
  const abort = new AbortController();
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    historicalReplayThrough: 8,
    nativeReplay: fixture.nativeReplay,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    signal: abort.signal,
    fetch: async (input) => {
      const url = new URL(String(input));
      fixture.requests.push(url.pathname + url.search);
      if (fixture.requests.length === 2) {
        if (status === 503) return new Response(null, { status });
        return new Response(new ReadableStream({
          start(controller) { controller.enqueue(new TextEncoder().encode(nativeEvent(7))); },
        }), { headers: replayHeaders });
      }
      return new Response(nativeEvent(9), { headers: replayHeaders });
    },
    onInvalidate: () => undefined,
    onEvent: (event) => {
      deliveries.push(event.revision);
      if (event.revision === 9) abort.abort();
    },
  });
  const initialSource = fixture.source;
  initialSource.send(6);
  initialSource.dispatchEvent(new Event('gap'));

  await subscription.done;
  expect(initialSource.closed).toBe(true);
  expect(fixture.source.closed).toBe(true);
  expect(fixture.requests).toEqual([
    `${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=6`,
    `${prefix}/events/stream?after=${status === 503 ? 6 : 7}`, `${prefix}/events/stream?after=8`,
  ]);
  expect(deliveries).toEqual([6, 7, 8, 9]);
}, 10_000);

test('aborting native history closes EventSource without starting fetch', async () => {
  const fixture = replayFixture();
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    historicalReplayThrough: 8,
    nativeReplay: fixture.nativeReplay,
    fetch: async () => {
      fixture.requests.push('unexpected fetch');
      throw new Error('Unexpected fetch');
    },
    onInvalidate: () => undefined,
  });
  subscription.stop();
  await subscription.done;
  expect(fixture.source.closed).toBe(true);
  expect(fixture.requests).toEqual([`${prefix}/events/stream?after=5`]);
});

for (const [name, limits, headers] of [
  ['line', { maxLineBytes: 100 }, replayHeaders],
  ['line with a hidden mode', { maxLineBytes: 100 }, undefined],
  ['frame', { maxLineBytes: 150_000, maxEventBytes: 100 }, replayHeaders],
] as const) {
  test(`SSE skips only the oversized historical ${name} and delivers the following event`, async () => {
    const abort = new AbortController();
    const requests: string[] = [];
    const deliveries: number[] = [];
    const errors: unknown[] = [];
    const body = new TextEncoder().encode(nativeEvent(7, 'x'.repeat(140_000)) + nativeEvent(8));
    const subscription = subscribeEvents({
      baseOrigin: 'http://127.0.0.1:49152',
      after: 5,
      historicalReplayThrough: 8,
      signal: abort.signal,
      minReconnectMs: 0,
      maxReconnectMs: 0,
      ...limits,
      fetch: async (input) => {
        const url = new URL(String(input));
        requests.push(url.pathname + url.search);
        if (requests.length === 1) return new Response(body, { headers });
        abort.abort();
        throw abort.signal.reason;
      },
      onInvalidate: () => { throw new Error('Unexpected invalidation'); },
      onEvent: (event) => { deliveries.push(event.revision); },
      onError: (error) => { errors.push(error); },
    });
    await subscription.done;
    expect(requests).toEqual([`${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=8`]);
    expect(deliveries).toEqual([8]);
    expect(errors).toEqual([]);
  });
}

test('SSE reconnects after the verified revision of an oversized historical frame', async () => {
  const abort = new AbortController();
  const requests: string[] = [];
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    historicalReplayThrough: 8,
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    maxLineBytes: 100,
    fetch: async (input) => {
      const url = new URL(String(input));
      requests.push(url.pathname + url.search);
      if (requests.length === 1) return new Response(nativeEvent(7, 'x'.repeat(128)), { headers: replayHeaders });
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: () => undefined,
  });
  await subscription.done;
  expect(requests).toEqual([`${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=7`]);
});

test('an oversized live frame still uses authoritative recovery while the cursor is in the historical range', async () => {
  const abort = new AbortController();
  const requests: string[] = [];
  const invalidations: string[][] = [];
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    historicalReplayThrough: 8,
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    maxLineBytes: 100,
    fetch: async (input) => {
      const url = new URL(String(input));
      requests.push(url.pathname + url.search);
      if (requests.length === 1) return new Response(nativeEvent(9, 'x'.repeat(128)));
      if (url.pathname === `${prefix}/state`) return Response.json({ revision: 9 });
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: (targets) => { invalidations.push([...targets]); },
  });
  await subscription.done;
  expect(requests).toEqual([`${prefix}/events/stream?after=5`, `${prefix}/state`, `${prefix}/events/stream?after=9`]);
  expect(invalidations).toEqual([[`${prefix}/state`]]);
});

test('SSE preserves replay after a transport RangeError', async () => {
  const abort = new AbortController();
  const requests: string[] = [];
  let streams = 0;
  const transportError = new RangeError('network body read failed');
  const errors: unknown[] = [];
  const subscription = subscribeEvents({
    baseOrigin: 'http://127.0.0.1:49152',
    after: 5,
    signal: abort.signal,
    minReconnectMs: 0,
    maxReconnectMs: 0,
    fetch: async (input) => {
      const url = new URL(String(input));
      requests.push(url.pathname + url.search);
      streams += 1;
      if (streams === 1) return new Response(new ReadableStream({
        start(controller) { controller.error(transportError); },
      }));
      if (streams === 2) return new Response(successor);
      abort.abort();
      throw abort.signal.reason;
    },
    onInvalidate: () => undefined,
    onError: (error) => errors.push(error),
  });
  await subscription.done;
  expect(requests).toEqual([
    `${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=5`, `${prefix}/events/stream?after=10`,
  ]);
  expect(subscription.revision()).toBe(10);
  expect(errors).toEqual([transportError]);
});
