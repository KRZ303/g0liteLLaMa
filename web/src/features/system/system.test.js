import { describe, expect, test } from 'bun:test';

import { backendProbeTask, readinessCounts, setOverride, startProbe } from './system';

const api = (calls) => ({ request: async (path, init) => { calls.push({ path, init }); return {}; } });

describe('system workspace contracts', () => {
  test('backend override is narrow, typed, and revisioned', async () => {
    const calls = [];
    await setOverride(api(calls), 'llamacpp', 'cuda', 'disable', 4);
    expect(calls[0].path).toBe('/g0litellama/v1/backend-overrides');
    expect(JSON.parse(calls[0].init.body)).toEqual({ runtime: 'llamacpp', backend: 'cuda', action: 'disable', revision: 4 });
  });

  test('probe mark-failed stays on the shared cancellable task path', async () => {
    const calls = [];
    await startProbe(api(calls), true);
    expect(calls[0].path).toBe('/g0litellama/v1/backend-probes');
    expect(JSON.parse(calls[0].init.body)).toEqual({ markFailed: true });
    const tasks = [
      { id: 'old', kind: 'backendProbe', status: 'failed', updatedAt: '2026-07-23T10:00:00Z' },
      { id: 'new', kind: 'backendProbe', status: 'running', updatedAt: '2026-07-23T11:00:00Z' },
    ];
    expect(backendProbeTask(tasks)?.id).toBe('new');
  });

  test('readiness counts effective state without calling it probe proof', () => {
    const report = { backends: [
      { state: 'available', effectiveState: 'available' },
      { state: 'missing', effectiveState: 'degraded' },
      { state: 'likely', effectiveState: 'blocked' },
    ] };
    expect(readinessCounts(report)).toEqual({ ready: 1, warning: 1, blocked: 1 });
  });
});
