import { describe, expect, test } from 'bun:test';

import { createApiClient } from './api/client';
import { createNativeBridge } from './native';

const BASE_ORIGIN = 'http://127.0.0.1:49152';
const SELECT_DIRECTORY_URL = `${BASE_ORIGIN}/g0litellama/v1/desktop/native/select-directory`;
const QUIT_URL = `${BASE_ORIGIN}/g0litellama/v1/desktop/native/quit`;

describe('native bridge', () => {
  test('selects a directory through the desktop native route', async () => {
    const requests = [];
    const bridge = createNativeBridge({
      baseOrigin: BASE_ORIGIN,
      fetch: async (input, init) => {
        requests.push({ url: String(input), init });
        return Response.json({ path: '/Users/example/models' });
      },
    });

    expect(await bridge.selectDirectory()).toBe('/Users/example/models');
    expect(requests).toHaveLength(1);
    expect(requests[0].url).toBe(SELECT_DIRECTORY_URL);
    expect(requests[0].init.method).toBe('POST');
  });

  test('returns null when the picker is cancelled', async () => {
    const bridge = createNativeBridge({
      baseOrigin: BASE_ORIGIN,
      fetch: async () => Response.json({ path: null }),
    });

    expect(await bridge.selectDirectory()).toBeNull();
  });

  test('returns null for a payload without a path string', async () => {
    const bridge = createNativeBridge({
      baseOrigin: BASE_ORIGIN,
      fetch: async () => Response.json({ path: 42 }),
    });

    expect(await bridge.selectDirectory()).toBeNull();
  });

  test('quits the desktop application through the accepted response', async () => {
    const requests = [];
    const bridge = createNativeBridge({
      baseOrigin: BASE_ORIGIN,
      fetch: async (input, init) => {
        requests.push({ url: String(input), init });
        return new Response(null, { status: 202 });
      },
    });

    await bridge.quitApplication();
    expect(requests).toHaveLength(1);
    expect(requests[0].url).toBe(QUIT_URL);
    expect(requests[0].init.method).toBe('POST');
  });

  test('reuses an injected API client instead of building a second transport', async () => {
    let calls = 0;
    const client = createApiClient({
      baseOrigin: BASE_ORIGIN,
      fetch: async () => {
        calls += 1;
        return Response.json({ path: null });
      },
    });
    const bridge = createNativeBridge({ client });

    expect(await bridge.selectDirectory()).toBeNull();
    expect(calls).toBe(1);
  });

  test('exposes only the host actions', () => {
    const bridge = createNativeBridge({
      baseOrigin: BASE_ORIGIN,
      fetch: async () => Response.json({ path: null }),
    });

    expect(Object.keys(bridge).sort()).toEqual(['quitApplication', 'selectDirectory']);
  });
});
