import { afterEach, expect, test } from 'bun:test';
import type { LaunchDiscovery, LaunchPlan, LaunchProfile, LaunchSelection } from '@/features/launch/launch';
import type { RuntimeCandidate } from '@/features/resources/resources';
import {
  applyLaunchPreset,
  canPlanLaunch,
  discardNewRunner,
  editNewRunner,
  editNewRunnerContext,
  launchContextPatch,
  launchModels,
  launchPortRecovery,
  launchResponseMatchesRunner,
  launchRouteChoice,
  prepareNewRunner,
  prepareNewRunnerFromSelection,
  orderLaunchModels,
  resolveLaunchDraft,
  shouldRouteLaunchedRunner,
  useNewRunnerDraft,
} from './new-runner-draft';

const defaults: LaunchSelection = {
  role: 'main', runtime: 'llamacpp', backend: 'cpu', device: '', variant: 'arm64-cpu', modelId: 'main',
  port: 0, portAuto: true, offloadMode: 'fit-to-memory', customArgs: [], optionOverrides: {}, removedDefaults: [],
};
const recommended: RuntimeCandidate = {
  key: 'metal-pinned', kind: 'llamacpp', backend: 'metal', recommended: true, installed: true,
  selected: true, platform: 'darwin-arm64', version: 'test', updateState: 'current', targetFolder: 'metal', label: 'Metal',
};
const discovery: LaunchDiscovery = {
  defaultSelection: defaults,
  runtimes: [{
    id: 'llamacpp', label: 'llama.cpp', installed: true, ready: true, supportedRoles: ['main', 'embedding', 'reranking', 'decision'],
    backends: ['cpu', 'metal'], error: '',
  }, {
    id: 'litert', label: 'LiteRT-LM', installed: false, ready: false, supportedRoles: ['main'],
    backends: ['cpu'], error: '',
  }],
  variants: [
    { name: 'arm64-cpu', backend: 'cpu', ready: true, error: '', devices: [] },
    { name: 'arm64-metal', backend: 'metal', ready: true, error: '',
      devices: [{ id: 'MTL0', target: 'Metal', description: 'Apple GPU', verified: true }] },
  ],
  models: [{ id: 'main', filename: 'Main.gguf', runtime: 'llamacpp', role: 'main', state: 'present', targetPath: 'Main.gguf' }],
  options: [{
    id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size', kind: 'int',
    defaultText: '4096', enums: [], description: 'Context length',
  }],
  profiles: [],
  errors: [],
};

afterEach(discardNewRunner);

test('preselects llama.cpp and Julia-1 for a Decision launch', () => {
  const model = { id: 'julia-1-gguf', filename: 'Julia-1-Q8_0.gguf', runtime: 'llamacpp', role: 'decision' as const,
    state: 'present', targetPath: 'Julia-1-Q8_0.gguf', required: false };
  const withDecision = { ...discovery, models: [...discovery.models, model], defaultSelection: { ...defaults, runtime: 'litert' } };
  const selection = resolveLaunchDraft(withDecision, launchModels(withDecision, [{ ...model, verification: 'verified' }]), [recommended],
    { preset: { role: 'decision' }, choices: {} });
  expect(selection).toMatchObject({ role: 'decision', runtime: 'llamacpp', modelId: model.id, port: 0, portAuto: true });
  expect(canPlanLaunch(withDecision, selection)).toBe(true);
});

function applyPreset(preset: Parameters<typeof prepareNewRunner>[0]) {
  prepareNewRunner(preset);
  useNewRunnerDraft.setState((current) => applyLaunchPreset(discovery, launchModels(discovery), [recommended], current));
}

test('uses a ready recommendation and keeps the latest saved profile first', () => {
  const models = launchModels(discovery);
  const empty = { preset: {}, choices: {} };
  const selected = resolveLaunchDraft(discovery, models, [recommended], empty);
  expect(selected).toMatchObject({ backend: 'metal', variant: 'arm64-metal', device: 'Metal', modelId: 'main' });
  expect(canPlanLaunch(discovery, selected)).toBe(true);

  const { port: _port, portAuto: _portAuto, ...cpu }: LaunchProfile & Pick<LaunchSelection, 'port' | 'portAuto'> = defaults;
  const saved = { ...cpu, customArgs: ['--legacy-flag'], optionOverrides: { 'ctx-size': '2048' } };
  expect(resolveLaunchDraft({ ...discovery, profiles: [saved] }, models, [recommended], empty))
    .toMatchObject({ backend: 'cpu', variant: 'arm64-cpu', customArgs: [], optionOverrides: { 'ctx-size': '2048' } });

  const changed = { ...discovery, variants: discovery.variants.map((item) => item.backend === 'metal' ? { ...item, ready: false } : item) };
  expect(resolveLaunchDraft(changed, models, [recommended], empty).backend).toBe('cpu');
});

test('uses a GPU or verified OpenVINO CPU target without the standalone CPU package', () => {
  const { port: _port, portAuto: _portAuto, ...cpuProfile }: LaunchSelection = defaults;
  const cpu = { id: 'OPENVINO0', target: 'CPU', description: 'OpenVINO CPU', verified: true };
  const windows: LaunchDiscovery = {
    ...discovery,
    profiles: [cpuProfile],
    variants: [
      { name: 'windows-vulkan', backend: 'vulkan', ready: true, error: '',
        devices: [{ id: 'Vulkan0', target: '', description: 'Vulkan GPU', verified: true }] },
      { name: 'windows-openvino', backend: 'openvino', ready: true, error: '', devices: [cpu] },
    ],
    runtimes: [{ ...discovery.runtimes[0], backends: ['vulkan', 'openvino'] }],
  };
  const models = launchModels(windows);
  const gpu = resolveLaunchDraft(windows, models, [], { preset: {}, choices: {} });
  expect(gpu).toMatchObject({ backend: 'vulkan', variant: 'windows-vulkan', device: 'Vulkan0' });
  expect(canPlanLaunch(windows, gpu)).toBe(true);

  const alternate = resolveLaunchDraft(windows, models, [], { preset: {}, choices: { backend: 'openvino', device: 'CPU' } });
  expect(alternate).toMatchObject({ backend: 'openvino', variant: 'windows-openvino', device: 'CPU' });
  expect(canPlanLaunch(windows, alternate)).toBe(true);
  expect(canPlanLaunch(windows, { ...alternate, device: 'GPU' })).toBe(false);
});

test('keeps edited fields when discovery changes and across close, until discarded', () => {
  applyPreset({ runtime: 'llamacpp', role: 'main' });
  editNewRunner({ backend: 'metal', variant: 'arm64-metal', device: 'Metal', portAuto: false, port: 9009,
    optionOverrides: { 'ctx-size': '4096' } }, 300);
  applyPreset({ runtime: 'llamacpp', role: 'main' });
  const draft = useNewRunnerDraft.getState();
  expect(draft.planDelay).toBe(300);
  const variant = { name: 'another-metal', backend: 'metal', ready: true, error: '', devices: [] };
  const changed = { ...discovery, variants: [variant], defaultSelection: { ...defaults, port: 9099 } };
  const selected = resolveLaunchDraft(changed, launchModels(changed), [recommended], draft);
  expect(selected).toMatchObject({
    backend: 'metal', variant: 'arm64-metal', device: 'Metal', portAuto: false, port: 9009,
    optionOverrides: { 'ctx-size': '4096' },
  });
  expect(canPlanLaunch(changed, selected)).toBe(false);
  discardNewRunner();
  expect(useNewRunnerDraft.getState()).toMatchObject({ preset: {}, choices: {}, route: undefined });
});

test('applies each requested role and retains valid edited fields', () => {
  applyPreset({ role: 'main' });
  editNewRunner({ role: 'embedding', runtime: 'llamacpp', backend: 'metal', modelId: 'embedding', portAuto: false, port: 9099,
    offloadMode: 'offload-all', optionOverrides: { 'ctx-size': '2048' } });
  prepareNewRunner();
  expect(useNewRunnerDraft.getState().choices).toMatchObject({
    role: 'embedding', runtime: 'llamacpp', modelId: 'embedding', portAuto: false, port: 9099,
  });
  applyPreset({ role: 'main' });
  expect(useNewRunnerDraft.getState().choices).toMatchObject({
    role: 'main', runtime: 'llamacpp', backend: 'metal', portAuto: false, port: 9099,
    offloadMode: 'offload-all', optionOverrides: { 'ctx-size': '2048' },
  });
  expect(useNewRunnerDraft.getState().choices).not.toHaveProperty('modelId');
  expect(resolveLaunchDraft(discovery, launchModels(discovery), [recommended], useNewRunnerDraft.getState()).modelId).toBe('main');
  applyPreset({ role: 'reranking' });
  expect(useNewRunnerDraft.getState()).toMatchObject({
    preset: { role: 'reranking' }, choices: { role: 'reranking', runtime: 'llamacpp',
      backend: 'metal', portAuto: false, port: 9099, offloadMode: 'offload-all', optionOverrides: { 'ctx-size': '2048' } },
  });
});

test('keeps a role from an earlier preset when a runtime-only preset still supports it', () => {
  applyPreset({ role: 'embedding' });
  applyPreset({ runtime: 'llamacpp' });
  const result = resolveLaunchDraft(discovery, launchModels(discovery), [recommended], useNewRunnerDraft.getState());
  expect(result).toMatchObject({ role: 'embedding', runtime: 'llamacpp' });
});

test('keeps Embedding for a runtime with a downloadable model but no advertised Embedding role', () => {
  const missing = { id: 'lite-embedding', role: 'embedding' as const, runtime: 'litert', state: 'missing', required: false,
    filename: 'Embedding.litertlm', targetPath: 'Embedding.litertlm' };
  const current = { ...defaults, role: 'embedding' as const };
  const context = { ...discovery, defaultSelection: current, runtimes: discovery.runtimes.map((runtime) => ({ ...runtime, installed: true })) };
  const models = launchModels(context, [missing]);
  const preset = { runtime: 'litert' };
  expect(launchContextPatch(context, models, current, preset)).toMatchObject({ role: 'embedding', runtime: 'litert' });
  const fromInitialPreset = resolveLaunchDraft(context, models, [], { preset, choices: {} });
  expect(fromInitialPreset).toMatchObject({ role: 'embedding', runtime: 'litert' });
  const selected = { ...fromInitialPreset, modelId: missing.id, backend: 'cpu' };
  expect(canPlanLaunch({ ...context, models: [...context.models, missing] }, selected)).toBe(false);
  expect(canPlanLaunch({ ...context, models: [...context.models, { ...missing, state: 'present' }] }, selected)).toBe(true);
});

test('a runtime-only preset replaces an unsupported role and clears old Advanced options', () => {
  applyPreset({ role: 'reranking' });
  editNewRunner({ optionOverrides: { 'ctx-size': '2048' }, removedDefaults: ['ctx-size'], portAuto: false, port: 9099 });
  applyPreset({ runtime: 'litert' });
  const draft = useNewRunnerDraft.getState();
  expect(draft.choices).toMatchObject({ role: 'main', runtime: 'litert', optionOverrides: {}, removedDefaults: [], port: 9099 });

  const rerankingDefault = { ...discovery, defaultSelection: { ...defaults, role: 'reranking' as const } };
  discardNewRunner();
  prepareNewRunner({ runtime: 'litert' });
  const models = launchModels(rerankingDefault);
  const first = applyLaunchPreset(rerankingDefault, models, [], useNewRunnerDraft.getState());
  expect(resolveLaunchDraft(rerankingDefault, models, [], first)).toMatchObject({ role: 'main', runtime: 'litert' });
});

test('changing runtimes discards invalid Advanced edits without resurrecting them on return', () => {
  const context = { ...discovery, options: [...discovery.options, { ...discovery.options[0], id: 'common', runtime: '' },
    { ...discovery.options[0], id: 'llama-default' }] };
  const models = launchModels(context);
  const resolve = () => resolveLaunchDraft(context, models, [], useNewRunnerDraft.getState());
  editNewRunner({ optionOverrides: { 'ctx-size': '2048', common: '4' }, removedDefaults: ['llama-default'] });
  editNewRunnerContext(context, models, [], launchContextPatch(context, models, resolve(), { runtime: 'litert' }));
  expect(useNewRunnerDraft.getState().choices).toMatchObject({ optionOverrides: { common: '4' }, removedDefaults: [] });
  editNewRunnerContext(context, models, [], launchContextPatch(context, models, resolve(), { modelId: 'main' }));
  expect(resolve()).toMatchObject({ runtime: 'llamacpp', modelId: 'main', optionOverrides: { common: '4' }, removedDefaults: [] });
  expect(resolve().optionOverrides).not.toHaveProperty('ctx-size');
});

test('lists a missing catalog model without planning it until discovery reports it present', () => {
  const missing = { id: 'missing', filename: 'Missing.litertlm', role: 'main' as const, runtime: 'litert', state: 'missing', required: false };
  const models = launchModels(discovery, [missing]);
  const selected = resolveLaunchDraft(discovery, models, [], { preset: { modelId: missing.id }, choices: {} });
  expect(models).toContainEqual(missing);
  expect(selected).toMatchObject({ modelId: missing.id, runtime: 'litert', role: 'main' });
  expect(canPlanLaunch(discovery, selected)).toBe(false);
});

test('applies a model preset and clears runtime-specific choices only on a runtime change', () => {
  const lite = { id: 'lite', role: 'main', runtime: 'litert', state: 'present', required: false };
  const models = launchModels(discovery, [lite]);
  expect(launchContextPatch(discovery, models, defaults, { role: 'main' })).toEqual({ role: 'main', runtime: 'llamacpp', modelId: 'main' });
  expect(launchContextPatch(discovery, models, defaults, { runtime: 'litert' })).toEqual({
    role: 'main', runtime: 'litert', modelId: undefined, backend: undefined, variant: undefined, device: undefined,
  });
  expect(launchContextPatch(discovery, models, defaults, { modelId: 'lite' })).toMatchObject({ role: 'main', runtime: 'litert', modelId: 'lite', backend: undefined });
  expect(orderLaunchModels(models, ['lite']).map(({ id }) => id)).toEqual(['lite', 'main']);
  expect(models.map(({ id }) => id)).toEqual(['main', 'lite']);
});

test('omits manual routing for an unselected role and honors an explicit checkbox choice', () => {
  const usable = { id: 'active', role: 'main', runtime: 'llamacpp', backend: 'cpu', launch: true, state: 'running', health: 'healthy' };
  const serving = { routes: { main: usable.id }, runners: [usable] };
  expect(launchRouteChoice('main', serving, undefined, undefined)).toBeUndefined();
  expect(launchRouteChoice('main', { ...serving, routes: {} }, {}, true)).toEqual({ automatic: true, checked: false });
  expect(launchRouteChoice('main', { ...serving, routes: {} }, { main: usable.id }, undefined)).toEqual({ automatic: false, checked: true });
  expect(launchRouteChoice('main', serving, {}, undefined)).toEqual({ automatic: false, checked: false });
  expect(launchRouteChoice('main', serving, {}, true)).toEqual({ automatic: false, checked: true });
  expect(launchRouteChoice('main', { ...serving, runners: [{ ...usable, health: 'failed' }] }, {}, false)).toEqual({ automatic: false, checked: false });
  expect(launchRouteChoice('main', { ...serving, runners: [{ ...usable, implicit: true, health: 'failed' }] }, { main: usable.id }, true))
    .toEqual({ automatic: true, checked: false });
  expect(shouldRouteLaunchedRunner(false, 'next', 'active')).toBe(false);
  expect(shouldRouteLaunchedRunner(true, 'next', 'next')).toBe(false);
  expect(shouldRouteLaunchedRunner(true, 'next', 'active')).toBe(true);
});

test('leaves the launch route unchecked when a service pins a stopped runner', () => {
  const stopped = { id: 'reserved', role: 'embedding', runtime: 'llamacpp', backend: 'gpu', launch: true, state: 'stopped' };
  const pinned = { embedding: stopped.id };
  const service = { routes: {}, selectedRoutes: pinned, runners: [stopped], serviceMode: true };
  expect(launchRouteChoice('embedding', service, undefined, undefined)).toEqual({ automatic: false, checked: false });
  expect(launchRouteChoice('embedding', service, {}, true)).toEqual({ automatic: false, checked: true });
  expect(launchRouteChoice('main', service, pinned, undefined)).toEqual({ automatic: true, checked: false });
  expect(launchRouteChoice('embedding', { routes: {}, runners: [stopped] }, pinned, undefined))
    .toEqual({ automatic: false, checked: true });
});

test('a launch response must name the planned runner and the accepted task', () => {
  expect(launchResponseMatchesRunner({ runnerId: 'planned', taskId: 'task' }, 'planned')).toBe(true);
  expect(launchResponseMatchesRunner({ runnerId: 'other', taskId: 'task' }, 'planned')).toBe(false);
  expect(launchResponseMatchesRunner({ runnerId: 'planned', taskId: '' }, 'planned')).toBe(false);
});

test('Use another port keeps only a launchable fallback and suppresses its matching busy-port prompt', () => {
  const plan: LaunchPlan = { id: 'pending', expiresAt: '', argv: [], displayCommand: '', warnings: [], blockers: [],
    spec: { id: 'runner', role: 'main', runtime: 'llamacpp', backend: 'cpu', port: 8092 }, blockedPort: 8091 };
  expect(launchPortRecovery(plan, undefined, undefined)).toEqual({ port: 8091, fallback: 8092, visible: true });
  expect(launchPortRecovery(plan, undefined, 8091)).toEqual({ port: 8091, fallback: 8092, visible: false });
  expect(launchPortRecovery({ ...plan, blockers: ['busy'] }, undefined, 8091)).toEqual({ port: 8091, fallback: undefined, visible: true });
  expect(launchPortRecovery(undefined, 8093, 8091)).toEqual({ port: 8093, fallback: undefined, visible: true });
});

test('Setup Change applies its choice and keeps valid fields from the New runner draft', () => {
  const models = launchModels(discovery);
  const selection = resolveLaunchDraft(discovery, models, [recommended], { preset: {}, choices: { portAuto: true } });
  prepareNewRunnerFromSelection(selection, discovery, [], [recommended]);
  expect(useNewRunnerDraft.getState()).toMatchObject({ choices: { backend: 'metal', modelId: 'main', portAuto: true } });

  editNewRunner({ backend: 'cpu', port: 9011, portAuto: false, optionOverrides: { 'ctx-size': '2048' } });
  prepareNewRunnerFromSelection(selection, discovery, [], [recommended]);
  expect(useNewRunnerDraft.getState()).toMatchObject({
    choices: { backend: 'metal', modelId: 'main', port: 9011, portAuto: false, optionOverrides: { 'ctx-size': '2048' } },
  });
});
