import { describe, expect, test } from 'bun:test';
import type { ApiClient } from '@/lib/api/client';
import { runnerProjection, type Runner } from '@/lib/workspace';
import {
  canRunnerAction, parseRunnerPatch, primaryRunnerAction, requestRunnerAction, routeRunner,
  runnerCommandPreview, runnerEditValues, runnerErrorText, runnerHealthCheckTime, runnerOptionsByRole, runnerUsable, sortRunners, visibleRunners,
} from '@/features/runners/runners';

const stopped: Runner = { id: 'b', runtime: 'llamacpp', role: 'main', backend: 'cpu', state: 'stopped', launch: true };

describe('runner controls', () => {
  test('a usable runner is managed, running, and healthy or degraded', () => {
    const running = { ...stopped, state: 'running' };
    expect(runnerUsable({ ...running, health: 'healthy' })).toBe(true);
    expect(runnerUsable({ ...running, health: 'degraded' })).toBe(true);
    expect(runnerUsable({ ...running, health: 'unknown' })).toBe(false);
    expect(runnerUsable({ ...running, launch: false, health: 'healthy' })).toBe(false);
    expect(runnerUsable({ ...stopped, health: 'healthy' })).toBe(false);
  });

  test('gives managed runners one action and external runners only route and remove', () => {
    expect(primaryRunnerAction(stopped)).toBe('start');
    for (const state of ['running', 'starting']) {
      const runner = { ...stopped, state };
      expect(primaryRunnerAction(runner)).toBe('stop');
      expect(canRunnerAction(runner, 'start')).toBe(false);
    }
    const external = { ...stopped, launch: false, state: 'external' };
    expect(primaryRunnerAction(external)).toBeUndefined();
    expect(canRunnerAction(external, 'edit')).toBe(false);
    expect(canRunnerAction(external, 'restart')).toBe(false);
    expect(canRunnerAction(external, 'route')).toBe(true);
    expect(canRunnerAction(external, 'remove')).toBe(true);
  });

  test('shows explicit runners and includes the implicit runner only after a healthy check', () => {
    const implicit = { ...stopped, id: 'implicit', implicit: true, launch: false };
    expect(visibleRunners([stopped, { ...implicit, health: 'degraded' }])).toEqual([stopped]);
    expect(visibleRunners([stopped, { ...implicit, health: 'healthy' }]).map(({ id }) => id)).toEqual(['b', 'implicit']);
    expect(runnerErrorText('[REDACTED]')).toBe('The core hid the detail of this error.');
    expect(runnerErrorText('Process exited.')).toBe('Process exited.');
  });

  test('keeps file ownership and a stopped selection in the runner projection', () => {
    const projection = runnerProjection({}, {
      runners: [{ ...stopped, sourcePath: '/etc/g0litellama/config.json', autostart: false }],
      routes: {}, selectedRoutes: { main: stopped.id },
    });
    const [runner] = projection.runners;
    expect(runner.sourcePath).toBe('/etc/g0litellama/config.json');
    expect(runner.autostart).toBe(false);
    expect(projection.selectedRoutes).toEqual({ main: stopped.id });
    expect(projection.routes).toEqual({});
    expect(canRunnerAction(runner, 'edit')).toBe(false);
    expect(canRunnerAction(runner, 'remove')).toBe(false);
    expect(canRunnerAction(runner, 'start')).toBe(true);
    expect(canRunnerAction(runner, 'restart')).toBe(true);
    expect(canRunnerAction(runner, 'route')).toBe(true);
  });

  test('scopes role options and retains sortable backend and device evidence', () => {
    const a = { ...stopped, id: 'a', device: 'z' };
    const c = { ...stopped, id: 'c', role: 'embedding' };
    const unsorted = [stopped, c, a];
    expect(runnerOptionsByRole(unsorted, 'main').map(({ id }) => id)).toEqual(['a', 'b']);
    expect(sortRunners(unsorted, 'backend', 'descending').map(({ id }) => id)).toEqual(['a', 'b', 'c']);
    expect(unsorted.map(({ id }) => id)).toEqual(['b', 'c', 'a']);
  });

  test('treats missing, zero, and invalid runner health checks as unreported', () => {
    expect(runnerHealthCheckTime(undefined)).toBeUndefined();
    expect(runnerHealthCheckTime('0001-01-01T00:00:00Z')).toBeUndefined();
    expect(runnerHealthCheckTime('invalid')).toBeUndefined();
    expect(runnerHealthCheckTime('2026-11-19T12:00:00Z')).toEqual(new Date('2026-11-19T12:00:00Z'));
  });

  test('validates editable fields and never copies a redacted command into the patch', () => {
    const runner = { ...stopped, command: ['llama-server', '--api-key', 'secret'], modelId: 'model' };
    expect(runnerCommandPreview(runner)).toBe('llama-server --api-key [redacted]');
    const values = runnerEditValues(runner);
    expect(values.commandLine).toBe('');
    expect(parseRunnerPatch({ ...values, modelId: '  ' })).toMatchObject({ field: 'modelId' });
    expect(parseRunnerPatch({ ...values, backend: '' })).toMatchObject({ field: 'backend' });
    expect(parseRunnerPatch({ ...values, port: '65536' })).toMatchObject({ field: 'port' });
    expect(parseRunnerPatch({ ...values, port: ' 9123 ', device: ' device ' })).toEqual({
      patch: { modelId: 'model', backend: 'cpu', device: 'device', host: '', restartPolicy: 'never', port: 9123 },
    });
  });

  test('uses native action routes and encodes the runner id', async () => {
    const requests: Array<{ path: string; method?: string; body?: BodyInit | null }> = [];
    const api: ApiClient = { request: async <T>(path: string, init?: RequestInit) => {
      requests.push({ path, method: init?.method, body: init?.body });
      return {} as T;
    } };
    await routeRunner(api, 'a#b', 'embedding');
    await requestRunnerAction(api, 'a#b', 'remove');
    expect(requests).toEqual([
      { path: '/g0litellama/v1/runners/a%23b/route', method: 'POST', body: '{"role":"embedding"}' },
      { path: '/g0litellama/v1/runners/a%23b/close', method: 'POST', body: undefined },
    ]);
  });
});
