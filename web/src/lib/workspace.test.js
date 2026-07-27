import { describe, expect, test } from 'bun:test';

import {
  boundedAppend,
  filterRunners,
  healthSummary,
  loadWorkspaceSnapshot,
  matchesLog,
  parseLeadingLogSeverity,
  redactCommandForDisplay,
  sanitizeStructuredEvidence,
  runnerProjection,
  sanitizeURLForDisplay,
} from './workspace';

function readySnapshot() {
  return {
    status: { state: 'available', persistence: 'sqlite' },
    state: {},
    hardware: {},
    readiness: {
      backends: [{ runtime: 'llamacpp', backend: 'cpu', state: 'available', reason: 'probe passed', sources: ['probe'], metadata: {}, doctorMessages: [] }],
      doctorMessages: [],
    },
    runners: ['main', 'embedding', 'reranking'].map((role) => ({
      id: `${role}-runner`,
      role,
      runtime: 'llamacpp',
      backend: 'cpu',
      state: 'running',
      launch: true,
      health: 'healthy',
    })),
    routes: { main: 'main-runner', embedding: 'embedding-runner', reranking: 'reranking-runner' },
    tasks: [],
    models: [{ id: 'required-model', role: 'main', runtime: 'llamacpp', state: 'present', required: true }],
  };
}

describe('desktop workspace projections', () => {
  test('derives ready health only when every required projection is ready', () => {
    expect(healthSummary(readySnapshot())).toEqual({ state: 'ready', checks: ['all displayed checks are ready'] });
  });

  test('derives degraded health from known fallback or partial readiness', () => {
    const snapshot = readySnapshot();
    snapshot.status.persistence = 'memory';
    snapshot.readiness.backends[0].state = 'likely';
    snapshot.runners[0].health = 'degraded';
    expect(healthSummary(snapshot)).toEqual({
      state: 'degraded',
      checks: [
        'persistence is memory-backed',
        'main runner health is degraded',
        'main backend cpu is only likely available',
        'embedding backend cpu is only likely available',
        'reranking backend cpu is only likely available',
      ],
    });
  });

  test('derives failed health from required failures with highest precedence', () => {
    const snapshot = readySnapshot();
    snapshot.status.persistenceError = 'disk unavailable';
    snapshot.runners[0].health = 'failed';
    snapshot.readiness.backends[0].state = 'missing';
    snapshot.models[0].state = 'error';
    snapshot.tasks.push({ id: 'task-1', kind: 'runnerStart', status: 'failed', error: 'process exited' });
    const health = healthSummary(snapshot);
    expect(health.state).toBe('failed');
    expect(health.checks).toContain('persistence reports an error: disk unavailable');
    expect(health.checks).toContain('main backend cpu is missing');
    expect(health.checks).toContain('required model required-model is error');
    expect(health.checks).toContain('task task-1 failed: process exited');
  });

  test('derives unknown health when required evidence is inconclusive', () => {
    const snapshot = readySnapshot();
    snapshot.readiness.backends[0].state = 'unknown';
    snapshot.runners[0].health = 'unknown';
    expect(healthSummary(snapshot)).toEqual({
      state: 'unknown',
      checks: [
        'main runner health is unknown',
        'main backend readiness is unknown',
        'embedding backend readiness is unknown',
        'reranking backend readiness is unknown',
      ],
    });
  });

  test('keeps an authoritative empty runner list instead of stale aggregate state', () => {
    const stale = { runners: { runners: [{ id: 'stale', role: 'main', runtime: 'llamacpp', backend: 'cpu', state: 'running' }] } };
    expect(runnerProjection(stale, { runners: [], routes: {} })).toEqual({ runners: [], routes: {} });
  });

  test('does not expose runner upstreams to the renderer projection', () => {
    const projection = runnerProjection({}, { runners: [{
      id: 'main', role: 'main', runtime: 'llamacpp', backend: 'cpu', state: 'running', upstream: 'https://user:pass@example.test/v1?token=secret',
    }] });
    expect(projection.runners[0]).not.toHaveProperty('upstream');
  });

  test('filters runners and keeps logs bounded by source, stream, severity, and text', () => {
    expect(filterRunners([
      { id: 'main', role: 'main', runtime: 'llamacpp', backend: 'metal', state: 'running' },
      { id: 'embed', role: 'embedding', runtime: 'litert', backend: 'cpu', state: 'stopped' },
    ], 'main metal', 'all', 'running').map((runner) => runner.id)).toEqual(['main']);
    const entry = { source: 'main', stream: 'stderr', line: '[ERROR]: model missing' };
    expect(matchesLog(entry, 'main', 'stderr', 'error', 'missing')).toBeTrue();
    expect(matchesLog(entry, 'main', 'stdout', 'error', '')).toBeFalse();
    expect(matchesLog({ ...entry, line: 'model error without a leading label' }, 'main', 'stderr', 'error', '')).toBeFalse();
    expect(matchesLog({ ...entry, line: 'model error without a leading label' }, 'main', 'stderr', 'unlabeled', '')).toBeTrue();
    expect(boundedAppend([1, 2], 3, 2)).toEqual([2, 3]);
  });

  test('parses only explicit leading severity labels', () => {
    expect(parseLeadingLogSeverity('  [FaTaL] process exited')).toBe('fatal');
    expect(parseLeadingLogSeverity('WARNING: retrying')).toBe('warn');
    expect(parseLeadingLogSeverity('DeBuG | probing')).toBe('debug');
    expect(parseLeadingLogSeverity('stderr: ERROR later in the line')).toBe('unlabeled');
    expect(parseLeadingLogSeverity('erroring is not a label')).toBe('unlabeled');
  });

  test('sanitizes URL and command evidence before UI rendering', () => {
    expect(sanitizeURLForDisplay('https://user:pass@example.test/v1?token=secret#debug')).toBe('https://example.test/v1');
    expect(sanitizeURLForDisplay('not a URL with token=secret')).toBe('[invalid URL]');
    expect(redactCommandForDisplay([
      'runner', '--token=abc', '--password', 'def', 'HF_TOKEN=ghi', '--header=Authorization: Bearer jkl', 'Bearer mno', '--model', 'safe.gguf', '--endpoint=https://user:pass@example.test/v1?token=secret#debug',
    ])).toEqual([
      'runner', '--token=[redacted]', '--password', '[redacted]', 'HF_TOKEN=[redacted]', '--header=Authorization: Bearer [redacted]', 'Bearer [redacted]', '--model', 'safe.gguf', '--endpoint=https://example.test/v1',
    ]);
    expect(sanitizeStructuredEvidence({ token: 'secret', upstream: 'https://u:p@example.test/v1?q=x', command: ['runner', '--password=x'] })).toEqual({
      token: '[redacted]', upstream: 'https://example.test/v1', command: ['runner', '--password=[redacted]'],
    });
    expect(sanitizeStructuredEvidence({
      metadata: {
        huggingFaceToken: 'hf-secret',
        apiKey: 'api-secret',
        nested: { clientSecret: 'client-secret', accessToken: { value: 'nested-secret' } },
      },
      safeValue: 'visible',
    })).toEqual({
      metadata: {
        huggingFaceToken: '[redacted]',
        apiKey: '[redacted]',
        nested: { clientSecret: '[redacted]', accessToken: '[redacted]' },
      },
      safeValue: 'visible',
    });
  });

  test('loads actual API shapes and preserves operational evidence', async () => {
    const replies = {
      '/g0litellama/v1/status': { state: 'available', persistence: 'sqlite' },
      '/g0litellama/v1/state': { tasks: { items: { install: {
        id: 'install', kind: 'runtimeInstall', status: 'failed', progress: { percent: 25, message: 'Installing' }, error: 'checksum mismatch',
        events: [{ at: '2026-07-22T10:00:00Z', message: 'started' }], createdAt: '2026-07-22T09:59:00Z', updatedAt: '2026-07-22T10:00:00Z',
      } } } },
      '/g0litellama/v1/hardware': { os: 'darwin' },
      '/g0litellama/v1/backend-readiness': {
        backends: [{ runtime: 'llamacpp', backend: 'metal', state: 'likely', reason: 'Apple GPU detected', sources: ['hardware.gpus:apple'], doctorMessages: ['verify runtime'] }],
        doctorMessages: ['run backend probes'],
      },
      '/g0litellama/v1/state/runners': { runners: [{
        id: 'main', role: 'main', runtime: 'llamacpp', backend: 'metal', device: 'GPU.0', state: 'running', launch: true,
        pid: 42, health: 'degraded', logSequence: 9, lastHealthCheck: '2026-07-22T10:00:00Z', healthFailures: 2,
        restartPolicy: 'on-failure', restartAttempts: 1, lastError: 'probe timed out',
      }], routes: { main: 'main' } },
      '/g0litellama/v1/state/models': { models: [{ id: 'qwen', role: 'main', runtime: 'llamacpp', state: 'present', required: true }] },
    };
    const snapshot = await loadWorkspaceSnapshot({ request: (path) => Promise.resolve(replies[path]) });
    expect(snapshot.readiness.backends[0]).toMatchObject({ runtime: 'llamacpp', backend: 'metal', state: 'likely' });
    expect(snapshot.readiness.doctorMessages).toEqual(['run backend probes']);
    expect(snapshot.tasks[0]).toMatchObject({ id: 'install', error: 'checksum mismatch', progress: { percent: 25, message: 'Installing' }, updatedAt: '2026-07-22T10:00:00Z' });
    expect(snapshot.runners[0]).toMatchObject({ device: 'GPU.0', pid: 42, logSequence: 9, healthFailures: 2, restartPolicy: 'on-failure', restartAttempts: 1 });
    expect(snapshot.models[0]).toMatchObject({ id: 'qwen', state: 'present' });
  });
});
