type NativeCommand = 'select_directory' | 'retry_desktop_service' | 'quit_application';

export type NativeInvoke = (command: NativeCommand, args?: undefined) => Promise<unknown>;
export type NativeBootstrapStatus = {
  state: 'starting' | 'ready' | 'failed';
  detail: string;
};
export type NativeBootstrapListener = (status: NativeBootstrapStatus) => void;
export type NativeListen = (
  event: 'desktop-bootstrap-status',
  listener: NativeBootstrapListener,
) => Promise<() => void>;

export interface NativeBridge {
  selectDirectory(): Promise<string | null>;
  retryDesktopService(): Promise<void>;
  quitApplication(): Promise<void>;
  onBootstrapStatus(listener: NativeBootstrapListener): Promise<() => void>;
}

export interface NativeBridgeOptions {
  invoke?: NativeInvoke;
  listen?: NativeListen;
}

export class NativeBridgeUnavailableError extends Error {
  constructor() {
    super('native desktop bridge is unavailable');
    this.name = 'NativeBridgeUnavailableError';
  }
}

export function describeNativeRetryError(error: unknown): { waiting: boolean; detail: string } {
  const raw =
    typeof error === 'string'
      ? error
      : error instanceof Error
        ? error.message
        : 'The desktop service did not start.';
  const detail = raw.replace(/\s+/g, ' ').trim().slice(0, 512) || 'The desktop service did not start.';
  if (detail.includes('desktop service is already starting')) {
    return {
      waiting: true,
      detail: 'Waiting for the secure local desktop service.',
    };
  }
  return { waiting: false, detail };
}

export function createNativeBridge(options: NativeBridgeOptions = {}): NativeBridge {
  const invoke = options.invoke ?? tauriInvoke;
  const listen = options.listen ?? tauriListen;
  return {
    selectDirectory: () => invoke('select_directory') as Promise<string | null>,
    retryDesktopService: () => invoke('retry_desktop_service') as Promise<void>,
    quitApplication: () => invoke('quit_application') as Promise<void>,
    onBootstrapStatus: (listener) => listen('desktop-bootstrap-status', listener),
  };
}

async function tauriInvoke(command: NativeCommand): Promise<unknown> {
  if (!isNativeDesktop()) throw new NativeBridgeUnavailableError();
  const { invoke } = await import('@tauri-apps/api/core');
  return invoke(command);
}

async function tauriListen(
  event: 'desktop-bootstrap-status',
  listener: NativeBootstrapListener,
): Promise<() => void> {
  if (!isNativeDesktop()) throw new NativeBridgeUnavailableError();
  const { listen } = await import('@tauri-apps/api/event');
  return listen(event, (nativeEvent) => {
    const status = nativeEvent.payload;
    const payload = typeof status === 'object' && status !== null ? status as Record<string, unknown> : undefined;
    if (
      payload !== undefined &&
      (payload.state === 'starting' || payload.state === 'ready' || payload.state === 'failed') &&
      typeof payload.detail === 'string'
    ) {
      listener({ state: payload.state, detail: payload.detail });
    }
  });
}

export function isNativeBootstrap(): boolean {
  return isNativeDesktop() && isNativeBootstrapOrigin(window.location);
}

export function isNativeBootstrapOrigin(
  location: Pick<Location, 'protocol' | 'hostname' | 'port'>,
): boolean {
  return (
    (location.protocol === 'tauri:' && location.hostname === 'localhost') ||
    ((location.protocol === 'http:' || location.protocol === 'https:') &&
      location.hostname === 'tauri.localhost' &&
      location.port === '') ||
    (location.protocol === 'http:' &&
      location.hostname === '127.0.0.1' &&
      location.port === '5173')
  );
}

export function isNativeDesktop(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}
