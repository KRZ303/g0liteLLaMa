import { expect, test } from 'bun:test';
import type { LaunchDiscovery, LaunchPlan } from '@/features/launch/launch';
import { runnerProjection, type Model, type Runner, type Task } from '@/lib/workspace';
import type { RuntimeCandidate } from '@/features/resources/resources';
import { recommendedItems } from '@/features/setup/setup';
import { activeMainStart, needsFirstChat, setupChatReady, setupInstallDecision, setupLaunchDecision,
  setupLaunchProblem, setupLaunchTask, setupRunnerChoice, setupState } from './setup-decisions';

const model: Model = { id: 'gemma', role: 'main', runtime: 'litert', state: 'present', required: true };
const runner: Runner = { id: 'gemma', modelId: 'gemma', runtime: 'litert', backend: 'cpu', role: 'main', launch: true,
  state: 'running', health: 'healthy' };
const candidate: RuntimeCandidate = {
  key: 'litert', kind: 'litert', backend: 'cpu', installed: true, selected: true, recommended: true,
  label: 'LiteRT-LM', platform: 'macOS', version: 'test', updateState: 'current', targetFolder: '/runtime',
};
const discovery: LaunchDiscovery = {
  defaultSelection: { role: 'main', runtime: 'litert', backend: 'cpu', device: '', variant: '', modelId: 'other',
    port: 8000, portAuto: false, offloadMode: 'fit-to-memory', customArgs: [], optionOverrides: {}, removedDefaults: [] },
  runtimes: [{ id: 'litert', label: 'LiteRT-LM', installed: true, ready: true, supportedRoles: ['main'], backends: ['cpu', 'gpu'], error: '' }],
  variants: [], models: [{ ...model, role: 'main', targetPath: '/fixtures/main.litertlm', filename: 'main.litertlm' }],
  profiles: [], options: [], errors: [],
};
const launch: Task = { id: 'start', kind: 'runnerStart', statePath: 'runners.gemma.start', status: 'running' };

test('keeps the WU-22 three-check landing rule while data arrives', () => {
  expect(setupState(undefined, undefined, undefined, [])).toMatchObject({ open: null, incomplete: null });
  expect(setupState(undefined, undefined, [], [])).toMatchObject({ open: null, incomplete: true });
  expect(setupState([], [], [], [])).toMatchObject({ open: 3, incomplete: true });
  expect(setupState([model], [runner], [candidate], [])).toMatchObject({ open: 0, incomplete: false });
  expect(setupState([model], [], [candidate], [])).toMatchObject({ open: 1, incomplete: true });
  expect(setupState([model], [{ ...runner, role: 'embedding' }], [candidate], [])).toMatchObject({ open: 1, incomplete: true });
});

test('keeps Setup complete for a managed Main runner from an earlier version without a retained start task', () => {
  for (const state of ['created', 'stopped', 'starting', 'unavailable']) {
    const restored = { ...runner, state, health: 'unknown' };
    expect(setupState([model], [restored], [candidate], [])).toMatchObject({ open: 0, incomplete: false, chatReady: false });
    expect(setupState([model], [restored], [candidate], [{ ...launch, statePath: 'runners.other.start' }])).toMatchObject({
      open: 0, incomplete: false, chatReady: false,
    });
  }
});

test('keeps Setup open while a first launch is pending, active, failed or cancelled', () => {
  const first = { ...runner, state: 'starting', health: 'unknown' };
  for (const status of ['pending', 'running', 'failed', 'cancelled']) {
    expect(setupState([model], [first], [candidate], [{ ...launch, status }]))
      .toMatchObject({ open: 1, incomplete: true, chatReady: false });
  }
});

test('a first health check stays in the runner projection and keeps Setup complete through every runner state', () => {
  const firstHealthyAt = '2026-11-20T00:00:00Z';
  for (const state of ['created', 'external', 'starting', 'running', 'stopping', 'stopped', 'exited', 'unavailable']) {
    const { runners } = runnerProjection({}, { runners: [{ ...runner, state, health: 'failed', firstHealthyAt }] });
    expect(runners[0]?.firstHealthyAt).toBe(firstHealthyAt);
    for (const status of ['running', 'completed', 'failed', 'cancelled']) {
      expect(setupState([model], runners, [candidate], [{ ...launch, status }]))
        .toMatchObject({ open: 0, incomplete: false, chatReady: false });
    }
  }
});

test('counts a usable external or healthy implicit Main for Setup, and requires a managed Main to open Chat', () => {
  const external = { ...runner, launch: false, state: 'external', health: 'unknown' };
  expect(setupState([model], [external], [candidate], [])).toMatchObject({ open: 1, incomplete: true, chatReady: false });
  expect(setupState([model], [{ ...external, implicit: true }], [candidate], [])).toMatchObject({
    open: 1, incomplete: true, chatReady: false,
  });
  expect(setupState([model], [{ ...external, health: 'degraded' }], [candidate], [])).toMatchObject({ open: 0, chatReady: false });
  expect(setupState([model], [{ ...external, health: 'healthy', implicit: true }], [candidate], [])).toMatchObject({ open: 0, chatReady: false });
});

test('uses the first present default Main model and the shared backend resolver', () => {
  const models = [{ ...model, id: 'embedding', role: 'embedding' }, model, { ...model, id: 'other' }];
  const ids = ['embedding', 'missing', 'gemma', 'other'];
  expect(setupRunnerChoice(models, ids, [], discovery)).toMatchObject({ model, installed: false, selection: undefined });
  expect(setupRunnerChoice(models, ids, [candidate], discovery).selection).toMatchObject({
    role: 'main', modelId: 'gemma', runtime: 'litert', backend: 'cpu', portAuto: true,
  });
  const hiddenCPU = { ...discovery, runtimes: discovery.runtimes.map((runtime) => ({ ...runtime, backends: ['gpu'] })) };
  expect(setupRunnerChoice(models, ids, [candidate], hiddenCPU).selection?.backend).toBe('');
});

test('Setup can launch a copied LiteRT model without downloading any suggestion', () => {
  const local = { ...model, id: 'local-example', role: 'main' as const, filename: 'Copied.LITERTLM',
    targetPath: '/fixtures/Copied.LITERTLM', required: false };
  const missing = { ...model, state: 'missing' };
  const unavailable = { ...model, runtime: 'llamacpp' };
  const available = { ...discovery, models: [local] };
  for (const suggestion of [missing, unavailable]) {
    const choice = setupRunnerChoice([suggestion, local], [suggestion.id], [candidate], available);
    expect(choice).toMatchObject({ model: { id: local.id }, installed: true, selection: { modelId: local.id, backend: 'cpu' } });
    expect(setupLaunchDecision({ discovery: available, selection: choice.selection, runnerDone: false, mainStarting: false,
      pending: false, task: { active: false }, requestError: undefined }).canLaunch).toBe(true);
  }
});

test('restores launch progress and failures using the task receipt or the matching runner', () => {
  const starting: Task = { id: 'starting', kind: 'runnerStart', status: 'running', statePath: 'runners.gemma.start' };
  const failed: Task = { ...starting, id: 'failed', status: 'failed', error: 'Startup failed.' };
  const unrelated = { ...starting, id: 'unrelated', statePath: 'runners.embedding.start' };
  const wrongKind = { ...starting, id: 'wrong-kind', kind: 'modelDownload' };
  const unavailable = { ...runner, state: 'unavailable' };
  expect(setupLaunchTask([failed, unrelated, wrongKind], [unavailable], model)).toBe(failed);
  expect(setupLaunchTask([starting, unrelated], [], model, starting.id)).toBe(starting);
  expect(setupLaunchTask([starting, failed], [unavailable], model, failed.id)).toBe(starting);
  expect(setupLaunchTask([unrelated, wrongKind], [unavailable], model, wrongKind.id)).toBeUndefined();
});

test('rejects blocked, expired, or missing plans', () => {
  const plan = { id: 'next', spec: { id: 'gemma' }, expiresAt: '2030-01-01T00:00:00Z', blockers: [] } as unknown as LaunchPlan;
  expect(setupLaunchProblem(plan, 0)).toBeUndefined();
  expect(setupLaunchProblem({ ...plan, blockers: ['Port unavailable.'] }, 0)).toBe('Port unavailable.');
  expect(setupLaunchProblem({ ...plan, expiresAt: 'invalid' }, 0)).toBe('The core did not return a current launch plan.');
});

test('disables Setup Launch during any Main start and reports the launch failure in place', () => {
  const selection = setupRunnerChoice([model], [model.id], [candidate], discovery).selection;
  const ready = { discovery, selection, runnerDone: false, mainStarting: false, pending: false, task: { active: false }, requestError: undefined };
  expect(setupLaunchDecision(ready).canLaunch).toBe(true);
  expect(activeMainStart([launch], [runner])).toBe(true);
  expect(activeMainStart([{ ...launch, status: 'failed' }], [runner])).toBe(false);
  expect(activeMainStart([launch], [{ ...runner, role: 'embedding' }])).toBe(false);
  expect(activeMainStart([launch], [{ ...runner, role: 'reranking' }])).toBe(false);
  expect(activeMainStart([launch], [{ ...runner, role: 'decision' }])).toBe(false);
  expect(activeMainStart([launch], [])).toBe(true);
  expect(activeMainStart([launch], [{ ...runner, id: 'another-runner', role: 'embedding' }])).toBe(true);
  expect(activeMainStart([{ ...launch, statePath: undefined }], [])).toBe(true);
  expect(setupLaunchDecision({ ...ready, mainStarting: true })).toMatchObject({ busy: true, canLaunch: false });
  expect(setupLaunchDecision({ ...ready, pending: true }).canLaunch).toBe(false);
  expect(setupLaunchDecision({ ...ready, task: { active: true } }).canLaunch).toBe(false);
  const task = { active: false, state: 'failed', message: 'Backend failed the health check.' };
  expect(setupLaunchDecision({ ...ready, task }).failure).toContain(task.message);
  expect(setupLaunchDecision({ ...ready, task, runnerDone: true })).toMatchObject({ canLaunch: false, failure: undefined });
});

test('an install row shows its failure and returns to idle when the accepted task is gone', () => {
  const [item] = recommendedItems([{ ...candidate, installed: false }], [], []);
  const pending = { status: 'pending', error: undefined };
  const accepted = { ...pending, status: 'success', data: { taskId: 'install', actionId: 'request', revision: 42 } };
  const receipt: Task = { id: 'install', kind: 'runtimeInstall', statePath: item.statePath, status: 'failed', error: 'Download failed.' };
  expect(setupInstallDecision(item, [], pending, undefined).row.state).toBe('Running');
  expect(setupInstallDecision(item, [], accepted, undefined).row.state).toBe('Running');
  expect(setupInstallDecision(item, [], accepted, undefined, true).row.state).toBe('Missing');
  expect(setupInstallDecision(item, [], accepted, receipt).row).toEqual({ state: 'Failed', failure: receipt.error });
  expect(setupInstallDecision(item, [], { status: 'error', error: new Error('Runtime unavailable.') }, undefined).row.failure)
    .toContain('Runtime unavailable.');
});

test('opens the first Chat composer only after setup has a usable Main runner and Chat has loaded', () => {
  expect(setupChatReady([runner])).toBe(true);
  expect(setupChatReady([{ ...runner, health: 'unknown' }, { ...runner, role: 'embedding' }])).toBe(false);
  expect(needsFirstChat(true, false, undefined, 0)).toBe(true);
  expect(needsFirstChat(true, false, undefined, 1)).toBe(false);
  expect(needsFirstChat(true, true, undefined, 0)).toBe(false);
  expect(needsFirstChat(true, false, 'Failed', 0)).toBe(false);
  expect(needsFirstChat(false, false, undefined, 0)).toBe(false);
});
