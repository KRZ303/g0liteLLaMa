import { createApiClient, type ApiClient, type FetchLike } from './api/client';

export { isNativeSession } from './session';

const SELECT_DIRECTORY_PATH = '/g0litellama/v1/desktop/native/select-directory';
const QUIT_PATH = '/g0litellama/v1/desktop/native/quit';

export interface NativeBridge {
  selectDirectory(): Promise<string | null>;
  quitApplication(): Promise<void>;
}

export interface NativeBridgeOptions {
  /** Existing API client; reused so the session header is applied exactly once. */
  client?: ApiClient;
  baseOrigin?: string;
  fetch?: FetchLike;
}

/**
 * Desktop host actions served by the Go shell over the core origin. Both
 * actions are authenticated by the API client's session header.
 */
export function createNativeBridge(options: NativeBridgeOptions = {}): NativeBridge {
  const client =
    options.client ??
    createApiClient({
      baseOrigin: options.baseOrigin ?? window.location.origin,
      fetch: options.fetch,
    });

  return {
    async selectDirectory(): Promise<string | null> {
      const body = await client.request<{ path?: unknown } | undefined>(SELECT_DIRECTORY_PATH, {
        method: 'POST',
      });
      return typeof body?.path === 'string' ? body.path : null;
    },
    async quitApplication(): Promise<void> {
      await client.request<void>(QUIT_PATH, { method: 'POST' });
    },
  };
}
