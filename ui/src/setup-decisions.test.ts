import { expect, test } from 'bun:test';
import type { LaunchDiscovery, LaunchPlan } from '@shared/features/launch/launch';
import type { Model, Runner, Task } from '@shared/lib/workspace';
import type { RuntimeCandidate } from '@shared/features/resources/resources';
import { needsFirstChat, setupChatReady, setupLaunchProblem, setupLaunchTask, setupRunnerChoice, setupState } from './setup-decisions';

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
  variants: [], models: [], profiles: [], options: [], errors: [],
};

test('keeps the WU-22 three-check landing rule while data arrives', () => {
  expect(setupState(undefined, undefined, undefined, [])).toMatchObject({ open: null, incomplete: null });
  expect(setupState(undefined, undefined, [], [])).toMatchObject({ open: null, incomplete: true });
  expect(setupState([], [], [], [])).toMatchObject({ open: 3, incomplete: true });
  expect(setupState([model], [runner], [candidate], [])).toMatchObject({ open: 0, incomplete: false });
  for (const state of ['starting', 'unavailable']) {
    expect(setupState([model], [{ ...runner, state }], [candidate], [])).toMatchObject({ open: 1, incomplete: true });
  }
  expect(setupState([model], [{ ...runner, health: 'unknown' }], [candidate], [])).toMatchObject({ open: 1, incomplete: true });
});

test('keeps onboarding complete after a cold restore or stop without any retained launch task', () => {
  const launch: Task = { id: 'start', kind: 'runnerStart', statePath: 'runners.gemma.start',
    status: 'completed', summary: 'runner gemma started', updatedAt: '2026-11-19T00:00:00Z' };
  const stop = { ...launch, id: 'stop', summary: 'runner gemma stopped', updatedAt: '2026-11-19T00:02:00Z' };
  for (const state of ['created', 'stopped']) {
    const restored = { ...runner, state, health: 'unknown' };
    for (const tasks of [[], [launch, stop]]) {
      expect(setupState([model], [restored], [candidate], tasks)).toMatchObject({ open: 0, incomplete: false, chatReady: false });
    }
    for (const status of ['pending', 'running', 'failed', 'cancelled']) {
      const firstStart = { ...launch, status, id: 'new', updatedAt: '2026-11-19T00:01:00Z' };
      expect(setupState([model], [restored], [candidate], [firstStart])).toMatchObject({ open: 1, incomplete: true, chatReady: false });
      expect(setupState([model], [restored], [candidate], [{ ...firstStart, statePath: 'runners.other.start' }])).toMatchObject({
        open: 0, incomplete: false, chatReady: false,
      });
    }
  }
});

test('counts an explicit external runner for Setup but requires a usable Main for Open Chat', () => {
  const external = { ...runner, launch: false, state: 'external', health: 'unknown' };
  expect(setupState([model], [external], [candidate], [])).toMatchObject({ open: 0, incomplete: false, chatReady: false });
  expect(setupState([model], [{ ...external, implicit: true }], [candidate], [])).toMatchObject({
    open: 1, incomplete: true, chatReady: false,
  });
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

test('opens the first Chat composer only after setup has a usable Main runner and Chat has loaded', () => {
  expect(setupChatReady([runner])).toBe(true);
  expect(setupChatReady([{ ...runner, health: 'unknown' }, { ...runner, role: 'embedding' }])).toBe(false);
  expect(needsFirstChat(true, false, undefined, 0)).toBe(true);
  expect(needsFirstChat(true, false, undefined, 1)).toBe(false);
  expect(needsFirstChat(true, true, undefined, 0)).toBe(false);
  expect(needsFirstChat(true, false, 'Failed', 0)).toBe(false);
  expect(needsFirstChat(false, false, undefined, 0)).toBe(false);
});
