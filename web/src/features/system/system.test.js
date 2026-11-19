import { describe, expect, test } from 'bun:test';

import { backendProbeTask, readinessCounts, setOverride, startProbe } from './system';

/** @returns {import('../../lib/api').ApiClient} */
const api = (calls) => ({
  async request(path, init) {
    calls.push({ path, init });
    return /** @type {any} */ ({});
  },
});

describe('system workspace contracts', () => {
  test('backend override is narrow, typed, and revisioned', async () => {
    const calls = [];
    await setOverride(api(calls), 'llamacpp', 'cuda', 'disable', 4);
    expect(calls[0].path).toBe('/g0litellama/v1/backend-overrides');
    expect(JSON.parse(calls[0].init.body)).toEqual({ runtime: 'llamacpp', backend: 'cuda', action: 'disable', revision: 4 });
  });

  for (const markFailed of [false, true]) {
    test(`managed LiteRT CPU/GPU probes preserve markFailed=${markFailed}`, async () => {
      const calls = [];
      await startProbe(api(calls), markFailed);
      expect(calls[0].path).toBe('/g0litellama/v1/backend-probes');
      expect(calls[0].init.method).toBe('POST');
      expect(JSON.parse(calls[0].init.body)).toEqual({
        managed: [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }],
        markFailed,
      });
    });
  }

  test('the shared probe task projection selects the latest cancellable task', () => {
    const tasks = [
      { id: 'old', kind: 'backendProbe', status: 'failed', updatedAt: '2026-07-23T10:00:00Z' },
      { id: 'new', kind: 'backendProbe', status: 'running', updatedAt: '2026-07-23T11:00:00Z' },
    ];
    expect(backendProbeTask(tasks)?.id).toBe('new');
  });

  test('readiness counts effective state without calling it probe proof', () => {
    /** @type {import('../../lib/workspace').BackendReadinessReport} */
    const report = { revision: 0, doctorMessages: [], backends: [
      readiness('available', 'available'),
      readiness('missing', 'degraded'),
      readiness('likely', 'blocked'),
    ] };
    expect(readinessCounts(report)).toEqual({ ready: 1, warning: 1, blocked: 1 });
  });
});

/** @param {import('../../lib/workspace').BackendReadinessState} state
 * @param {import('../../lib/workspace').BackendReadinessState} effectiveState
 * @returns {import('../../lib/workspace').BackendReadinessRecord} */
function readiness(state, effectiveState) {
  return {
    runtime: 'llamacpp', backend: 'cpu', key: 'llamacpp/cpu', state, effectiveState,
    detectedState: state, detectedDetail: '', probeState: state, probeDetail: '',
    probeMetadata: {}, operatorOverride: '', devices: [], lastEvidenceAt: '',
    reason: '', sources: [], metadata: {}, doctorMessages: [],
  };
}
