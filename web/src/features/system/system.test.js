import { describe, expect, test } from 'bun:test';

import { backendEvidence, backendProbeTask, canProbeBackend, hasBackendOverride, operationLogSource, runtimeCheckFailure, setOverride, startBackendProbe } from './system';

/** @returns {import('../../lib/api').ApiClient} */
const api = (calls) => ({
  async request(path, init) {
    calls.push({ path, init });
    return /** @type {any} */ ({});
  },
});

describe('system workspace contracts', () => {
  test('uses the candidate key or backend in the log source', () => {
    expect(operationLogSource('runtime', 'linux-cuda-13')).toBe('runtime:linux-cuda-13');
    expect(operationLogSource('probe', 'gpu')).toBe('probe:gpu');
  });

  test('distinguishes failed runtime checks from missing runtimes and update notices', () => {
    const candidate = { installed: false, updateState: 'update-needed', diagnostic: 'Version check failed.' };
    expect(runtimeCheckFailure(candidate)).toBe('Version check failed.');
    expect(runtimeCheckFailure({ ...candidate, installed: true })).toBeUndefined();
    expect(runtimeCheckFailure({ ...candidate, updateState: 'not-installed' })).toBeUndefined();
  });

  test('offers runtime output for the glibc subprocess check without treating static gates as check errors', () => {
    const candidate = { installed: false, updateState: 'not-installed' };
    const unavailableReason = 'managed LiteRT-LM on Linux requires glibc 2.27 or newer';
    expect(runtimeCheckFailure({ ...candidate, unavailableReason })).toBe(unavailableReason);
    expect(runtimeCheckFailure({ ...candidate, unavailableReason: 'Requires an NVIDIA GPU.' })).toBeUndefined();
  });

  test('backend override is narrow, typed, and revisioned', async () => {
    const calls = [];
    await setOverride(api(calls), 'llamacpp', 'cuda', 'disable', 4);
    expect(calls[0].path).toBe('/g0litellama/v1/backend-overrides');
    expect(JSON.parse(calls[0].init.body)).toEqual({ runtime: 'llamacpp', backend: 'cuda', action: 'disable', revision: 4 });
  });

  test('Library probes one supported backend without markFailed', async () => {
    const calls = [];
    for (const backend of ['cpu', 'gpu']) {
      const entry = { runtime: 'litert', backend };
      if (!canProbeBackend(entry)) throw new Error(`Expected a managed backend: ${backend}`);
      await startBackendProbe(api(calls), entry);
      expect(calls.at(-1).path).toBe('/g0litellama/v1/backend-probes');
      expect(calls.at(-1).init.method).toBe('POST');
      expect(JSON.parse(calls.at(-1).init.body)).toEqual({ managed: [entry] });
    }
    expect(canProbeBackend({ runtime: 'litert', backend: 'npu' })).toBe(false);
    expect(canProbeBackend({ runtime: 'llamacpp', backend: 'cpu' })).toBe(false);
  });

  test('keeps backend detection, probe details, sources, and override status distinct', () => {
    const backend = { reason: 'Detected reason', sources: ['hardware', 'probe'], doctorMessages: ['Install driver'], detectedDetail: '', probeDetail: '', operatorOverride: '' };
    expect(backendEvidence(backend)).toEqual({ detected: 'Detected reason', probe: 'No probe evidence', sources: 'hardware, probe', messages: ['Install driver'] });
    expect(backendEvidence({ ...backend, detectedDetail: 'System evidence', probeDetail: 'Probe passed' })).toMatchObject({ detected: 'System evidence', probe: 'Probe passed' });
    expect(hasBackendOverride(backend)).toBe(false);
    expect(hasBackendOverride({ ...backend, operatorOverride: 'default' })).toBe(false);
    expect(hasBackendOverride({ ...backend, operatorOverride: 'disabled' })).toBe(true);
  });

  test('the shared probe task projection selects the latest cancellable task', () => {
    const tasks = [
      { id: 'old', kind: 'backendProbe', status: 'running', updatedAt: '2026-07-23T10:00:00Z' },
      { id: 'new', kind: 'backendProbe', status: 'failed', updatedAt: '2026-07-23T11:00:00Z' },
    ];
    expect(backendProbeTask(tasks)?.id).toBe('old');
    expect(backendProbeTask(tasks.slice(1))?.id).toBe('new');
  });
});
