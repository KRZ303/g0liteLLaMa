import { afterEach, describe, expect, test } from 'bun:test';

const TOKEN = 'A'.repeat(43);
const CORE_ORIGIN = 'http://127.0.0.1:9379';
const sessionStorage = new Map();
let caseID = 0;

afterEach(() => {
  delete globalThis.window;
  delete globalThis.document;
  sessionStorage.clear();
});

function installWindow({ hash = '', pathname = '/', search = '' } = {}) {
  const replaceCalls = [];
  const windowStub = {
    location: { hash, pathname, search },
    sessionStorage: {
      getItem: (key) => sessionStorage.get(key) ?? null,
      setItem: (key, value) => sessionStorage.set(key, value),
    },
    history: {
      replaceState(state, _title, url) {
        replaceCalls.push({ state, url });
      },
    },
  };
  globalThis.window = /** @type {Window & typeof globalThis} */ (/** @type {unknown} */ (windowStub));
  return replaceCalls;
}

async function loadSession() {
  caseID += 1;
  return import(`./session.ts?case=${caseID}`);
}

describe('desktop session token', () => {
  test('exchanges the fragment before requests and preserves native controls after reload', async () => {
    installWindow({ hash: `#g0token=${TOKEN}` });
    const session = await loadSession();
    const calls = [];
    await session.establishNativeSession(CORE_ORIGIN, async (url, init) => {
      calls.push({ url: url.href, init });
      return new Response(null, { status: 204 });
    });
    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('http://127.0.0.1:9379/g0litellama/v1/desktop/session');
    expect(calls[0].init).toEqual({ method: 'POST', credentials: 'include', headers: { Authorization: `Bearer ${TOKEN}` } });
    installWindow();
    const reloaded = await loadSession();
    expect(reloaded.isNativeSession(CORE_ORIGIN)).toBeTrue();
    expect(reloaded.isNativeSession('http://127.0.0.1:9380')).toBeFalse();
    expect([...sessionStorage.values()]).toEqual([CORE_ORIGIN]);
    expect(reloaded.nativeSessionHeaders()).toEqual({});
    await reloaded.establishNativeSession('http://127.0.0.1:9379', () => { throw new Error('must not exchange without a token'); });
  });

  test('reports a failed token handoff without exposing the secret', async () => {
    installWindow({ hash: `#g0token=${TOKEN}` });
    const session = await loadSession();
    await expect(session.establishNativeSession('http://127.0.0.1:9379', async () => new Response(null, { status: 401 })))
      .rejects.toThrow('Restart the desktop shell.');
  });

  test('discards a handoff token when the core has no desktop session', async () => {
    installWindow({ hash: `#g0token=${TOKEN}` });
    const session = await loadSession();
    expect(await session.establishNativeSession(CORE_ORIGIN, async () => new Response(null, { status: 404 })))
      .toBeFalse();
    expect(session.nativeSessionHeaders()).toEqual({});
    expect(session.isNativeSession(CORE_ORIGIN)).toBeFalse();
  });
  test('returns an empty session when the fragment is absent', async () => {
    const replaceCalls = installWindow({ hash: '' });
    globalThis.document = /** @type {Document} */ ({ cookie: 'theme=dark; g0litellama_desktop=1' });
    const session = await loadSession();

    expect(session.consumeNativeToken()).toBe('');
    expect(replaceCalls).toHaveLength(0);
    expect(session.nativeSessionToken()).toBe('');
    expect(session.nativeSessionHeaders()).toEqual({});
    expect(session.isNativeSession(CORE_ORIGIN)).toBeFalse();
  });

  test('parses a valid fragment, strips it, and exposes a bearer header', async () => {
    const replaceCalls = installWindow({
      hash: `#g0token=${TOKEN}`,
      pathname: '/chat',
      search: '?runner=main',
    });
    const session = await loadSession();

    expect(session.consumeNativeToken()).toBe(TOKEN);
    expect(replaceCalls).toEqual([{ state: null, url: '/chat?runner=main' }]);
    expect(session.nativeSessionToken()).toBe(TOKEN);
    expect(session.nativeSessionHeaders()).toEqual({ Authorization: `Bearer ${TOKEN}` });
    expect(session.isNativeSession(CORE_ORIGIN)).toBeTrue();
  });

  test('accepts a single parameter-prefixed fragment', async () => {
    const replaceCalls = installWindow({ hash: `#?g0token=${TOKEN}`, pathname: '/' });
    const session = await loadSession();

    expect(session.consumeNativeToken()).toBe(TOKEN);
    expect(replaceCalls).toEqual([{ state: null, url: '/' }]);
  });

  test('rejects a malformed token and still removes it from history', async () => {
    const replaceCalls = installWindow({ hash: '#g0token=too-short', pathname: '/system' });
    const session = await loadSession();

    expect(session.consumeNativeToken()).toBe('');
    expect(replaceCalls).toEqual([{ state: null, url: '/system' }]);
    expect(session.nativeSessionHeaders()).toEqual({});
    expect(session.isNativeSession(CORE_ORIGIN)).toBeFalse();
  });

  test('rejects fragments with any additional parameter', async () => {
    const trailing = installWindow({ hash: `#g0token=${TOKEN}&theme=dark` });
    const trailingSession = await loadSession();

    expect(trailingSession.consumeNativeToken()).toBe('');
    expect(trailing).toEqual([{ state: null, url: '/' }]);

    delete globalThis.window;
    const leading = installWindow({ hash: `#theme=dark&g0token=${TOKEN}` });
    const leadingSession = await loadSession();

    expect(leadingSession.consumeNativeToken()).toBe('');
    expect(leading).toHaveLength(0);
  });

  test('is idempotent and never re-reads history after the first call', async () => {
    const replaceCalls = installWindow({ hash: `#g0token=${TOKEN}` });
    const session = await loadSession();

    expect(session.consumeNativeToken()).toBe(TOKEN);
    globalThis.window.location.hash = '#g0token=some-other-value-that-should-be-ignored';

    expect(session.consumeNativeToken()).toBe(TOKEN);
    expect(session.nativeSessionToken()).toBe(TOKEN);
    expect(replaceCalls).toHaveLength(1);
  });
});
