/**
 * Desktop session handoff for the Go/Wails shell.
 *
 * The shell opens the core origin with `#g0token=<token>`. The fragment is the
 * initial carrier. The page strips it and exchanges it for an HttpOnly cookie.
 * The secret never enters browser storage, logs, or a query string.
 */

const TOKEN_KEY = 'g0token';
const TOKEN_VALUE = /^[A-Za-z0-9_-]{43}$/;

let consumed = false;
let storedToken = '';

/**
 * Reads the desktop token from the URL fragment, strips the fragment, and
 * caches the value for the lifetime of the document.
 *
 * The parser accepts exactly one `g0token=<43 base64url characters>` parameter,
 * optionally preceded by `?`. Any other fragment shape yields an empty session
 * instead of a partial token. A fragment that carries a `g0token` parameter is
 * always removed from history, even when its value is malformed.
 */
export function consumeNativeToken(): string {
  if (consumed) return storedToken;
  consumed = true;
  if (typeof window === 'undefined') return storedToken;

  const { hash, pathname, search } = window.location;
  if (hash === '') return storedToken;

  const fragment = hash.startsWith('#') ? hash.slice(1) : hash;
  const body = fragment.startsWith('?') ? fragment.slice(1) : fragment;
  if (!body.startsWith(`${TOKEN_KEY}=`)) return storedToken;

  const value = body.slice(TOKEN_KEY.length + 1);
  window.history.replaceState(null, '', pathname + search);
  if (TOKEN_VALUE.test(value)) storedToken = value;
  return storedToken;
}

export function nativeSessionToken(): string {
  return consumed ? storedToken : consumeNativeToken();
}

export function nativeSessionHeaders(): Record<string, string> {
  const token = nativeSessionToken();
  return token === '' ? {} : { Authorization: `Bearer ${token}` };
}

export function isNativeSession(): boolean {
  return nativeSessionToken() !== '' ||
    (typeof document !== 'undefined' && document.cookie.split(';').some(
      (cookie) => cookie.trim() === 'g0litellama_desktop=1',
    ));
}

/** Establish the cookie before starting HTTP, SSE, or WebSocket consumers. */
export async function establishNativeSession(baseOrigin: string, fetcher: typeof fetch = fetch): Promise<void> {
  const token = nativeSessionToken();
  if (token === '') return;
  const response = await fetcher(new URL('/g0litellama/v1/desktop/session', baseOrigin), {
    method: 'POST', credentials: 'include', headers: nativeSessionHeaders(),
  });
  if (!response.ok) throw new Error('The desktop session could not be established. Restart the desktop shell.');
}
