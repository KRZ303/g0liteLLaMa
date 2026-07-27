import { describe, expect, test } from 'bun:test';

import {
  createNativeBridge,
  describeNativeRetryError,
  isNativeBootstrapOrigin,
  NativeBridgeUnavailableError,
} from './native';

describe('native bridge', () => {
  test('returns selected and cancelled directory paths', async () => {
    const selected = createNativeBridge({ invoke: async () => '/Users/example/models' });
    const cancelled = createNativeBridge({ invoke: async () => null });

    expect(await selected.selectDirectory()).toBe('/Users/example/models');
    expect(await cancelled.selectDirectory()).toBeNull();
  });

  test('uses only approved commands with no renderer arguments', async () => {
    const calls = [];
    const bridge = createNativeBridge({
      invoke: async (command, args) => {
        calls.push([command, args]);
      },
    });

    await bridge.selectDirectory();
    await bridge.retryDesktopService();
    await bridge.quitApplication();

    expect(calls).toEqual([
      ['select_directory', undefined],
      ['retry_desktop_service', undefined],
      ['quit_application', undefined],
    ]);
    expect(Object.keys(bridge).sort()).toEqual([
      'onBootstrapStatus',
      'quitApplication',
      'retryDesktopService',
      'selectDirectory',
    ]);
  });

  test('relays only typed desktop bootstrap statuses', async () => {
    let event;
    const unlisten = () => undefined;
    const bridge = createNativeBridge({
      invoke: async () => undefined,
      listen: async (name, listener) => {
        expect(name).toBe('desktop-bootstrap-status');
        event = listener;
        return unlisten;
      },
    });
    const received = [];

    expect(await bridge.onBootstrapStatus((status) => received.push(status))).toBe(unlisten);
    event({ state: 'starting', detail: 'Launching local service.' });

    expect(received).toEqual([{ state: 'starting', detail: 'Launching local service.' }]);
  });

  test('distinguishes the bootstrap page from the navigated Go service', () => {
    expect(isNativeBootstrapOrigin({ protocol: 'tauri:', hostname: 'localhost', port: '' })).toBeTrue();
    expect(isNativeBootstrapOrigin({ protocol: 'http:', hostname: 'tauri.localhost', port: '' })).toBeTrue();
    expect(isNativeBootstrapOrigin({ protocol: 'http:', hostname: '127.0.0.1', port: '5173' })).toBeTrue();
    expect(isNativeBootstrapOrigin({ protocol: 'http:', hostname: '127.0.0.1', port: '49152' })).toBeFalse();
  });

  test('keeps a concurrent bootstrap pending and surfaces real startup errors', () => {
    expect(describeNativeRetryError('desktop service is already starting')).toEqual({
      waiting: true,
      detail: 'Waiting for the secure local desktop service.',
    });
    expect(describeNativeRetryError('desktop service readiness timed out')).toEqual({
      waiting: false,
      detail: 'desktop service readiness timed out',
    });
  });

  test('fails safely outside Tauri', async () => {
    const bridge = createNativeBridge();
    await expect(bridge.selectDirectory()).rejects.toBeInstanceOf(NativeBridgeUnavailableError);
  });
});
