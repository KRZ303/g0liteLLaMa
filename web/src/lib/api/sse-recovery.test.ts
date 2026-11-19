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
