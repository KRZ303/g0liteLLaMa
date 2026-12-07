import { expect, test } from 'bun:test';
import spec from '../../docs/openapi/g0litellama.openapi.json';
import {
  accessLabel, availability, explorerOperations, exampleFor, previewLimit, readPreview,
  requestExample, requestInit, requestURL, requiresConfirmation, type ExplorerSpec,
} from './api-explorer';

const operations = explorerOperations(spec as unknown as ExplorerSpec);
const find = (key: string) => operations.find((operation) => operation.key === key)!;
const origin = 'http://127.0.0.1:9379';

test('covers the canonical routes, including proxy and desktop extensions', () => {
  const expected = Object.entries(spec.paths).flatMap(([path, item]) => 'x-any-method' in item ? [`ANY ${path}`] :
    Object.keys(item).filter((key) => /^(get|post|patch|put|delete|head|options)$/.test(key)).map((method) => `${method.toUpperCase()} ${path}`));
  expected.push(...spec['x-g0litellama-desktop-native-routes'].map(({ method, path }) => `${method} ${path}`));
  expect(operations.map((operation) => operation.key).sort()).toEqual(expected.sort());
  for (const proxy of spec['x-g0litellama-proxy-paths']) {
    expect(operations.find((operation) => operation.path === proxy.path)?.role).toBe(proxy.role);
  }
  for (const operation of operations) {
    if (operation.body) expect(operation.body.example).not.toEqual({});
    if (operation.transport !== 'websocket') {
      expect(requestExample(origin, operation, operation.method === 'ANY' ? 'GET' : operation.method)).toStartWith('curl');
    }
  }
});

test('isolates authentication modes and refuses changes to the core origin', () => {
  const desktop = { Authorization: 'Bearer desktop-secret' };
  const session = requestInit('GET', '', 'session', '', desktop);
  expect(session.credentials).toBe('include');
  expect(new Headers(session.headers).get('authorization')).toBe('Bearer desktop-secret');
  const inference = requestInit('GET', '', 'key', 'custom-key', desktop);
  expect(inference.credentials).toBe('omit');
  expect(new Headers(inference.headers).get('authorization')).toBe('Bearer custom-key');
  expect(inference.redirect).toBe('error');
  const anonymous = requestInit('GET', '', 'none', '', desktop);
  expect(anonymous.credentials).toBe('omit');
  expect(new Headers(anonymous.headers).has('authorization')).toBe(false);
  const wildcard = find('ANY /v1/{path}');
  for (const path of ['../settings', '%2e%2e/settings', '//example.com', 'foo\\..\\settings', 'x//y']) {
    expect(() => requestURL(origin, wildcard, { path })).toThrow();
  }
  expect(requestURL(origin, wildcard, { path: 'v1/test model' }).href).toBe(`${origin}/v1/v1/test%20model`);
});

test('shows access requirements, confirmations and an inference example with a live routed model', () => {
  const chat = find('POST /v1/chat/completions');
  const runners = {
    runners: [{ id: 'chat', modelId: 'live-chat', role: 'main', backend: 'cpu', runtime: 'llamacpp', state: 'running', launch: true, health: 'healthy' }],
    routes: { main: 'chat' },
  };
  expect(JSON.parse(exampleFor(chat, runners).body).model).toBe('live-chat');
  expect(accessLabel(chat)).toBe('Operator session or inference API key');
  expect(requestExample(origin, chat, 'POST', runners)).toContain('Bearer API_KEY');
  expect(requiresConfirmation(chat, 'POST', '{}')).toBe(false);
  expect(requiresConfirmation(find('POST /g0litellama/v1/maintenance/reset'), 'POST', '{}')).toBe(true);
  expect(availability(find('POST /g0litellama/v1/desktop/native/quit'), false, false)).toBeDefined();
  expect(availability(find('POST /g0litellama/v1/desktop/session'), true, false)).toContain('startup bearer');
  expect(availability(find('POST /g0litellama/v1/desktop/session'), true, false, true)).toBeUndefined();
  const external = {
    ...runners,
    runners: runners.runners.map((runner) => ({ ...runner, state: 'external', launch: false, health: 'unknown' })),
  };
  expect(JSON.parse(exampleFor(chat, external).body).model).toBe('live-chat');
  expect(exampleFor(find('POST /g0litellama/v1/runners/{id}/chat/completions'), external).fields.id).toBe('RUNNER_ID');
  const websocket = find('GET /g0litellama/v1/ws');
  expect(requiresConfirmation(websocket, 'GET', '{"type":"status.get"}')).toBe(false);
  expect(requiresConfirmation(websocket, 'GET', '{"type":"runtime.stop"}')).toBe(true);
});

test('bounds HTTP previews and displays streaming text on arrival', async () => {
  const encoder = new TextEncoder();
  const data = 'data: ready\n\n';
  let stream: ReadableStreamDefaultController<Uint8Array>;
  const response = new Response(new ReadableStream({ start(controller) { stream = controller; } }), {
    headers: { 'content-type': 'text/event-stream; charset=utf-8' },
  });
  const updates: string[] = [];
  let firstUpdate!: () => void;
  const firstChunk = new Promise<void>((resolve) => { firstUpdate = resolve; });
  const ready = readPreview(response, (body) => { updates.push(body); firstUpdate(); });
  stream!.enqueue(encoder.encode(data));
  await firstChunk;
  expect(updates).toEqual([data]);
  stream!.enqueue(encoder.encode('x'.repeat(previewLimit)));
  expect(await ready).toBe(true);
  expect(updates.at(-1)?.length).toBe(previewLimit);

  const compact = JSON.stringify(Array.from({ length: 20_000 }, () => 0));
  const json = new Response(compact, { headers: { 'content-type': 'application/json' } });
  expect(await readPreview(json, (body) => { expect(body).toBe(compact); })).toBe(false);
});
