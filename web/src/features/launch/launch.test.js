import { describe, expect, test } from 'bun:test';

import { ApiError } from '../../lib/api';
import {
  applicableLaunchOptions,
  copySelection,
  createLaunchAPI,
  filterLaunchOptions,
  isStaleLaunchPlan,
  recoveryFromError,
  selectionForLaunchProfile,
  updateLaunchOption,
  updateLaunchOptionDefault,
  withConcreteLaunchDevice,
} from './launch';

/** @type {import('./launch').LaunchSelection} */
const selection = {
  runtime: 'llamacpp', backend: 'metal', role: 'main', variant: 'macos-arm64', modelId: 'qwen-main',
  device: 'Metal', offloadMode: 'fit-to-memory', optionOverrides: {}, customArgs: [], removedDefaults: [],
  portAuto: true, port: 0,
};

describe('launch workspace contracts', () => {
  test('uses only server option metadata to choose the visible advanced controls', () => {
    /** @returns {import('./launch').LaunchOption} */
    const option = (id, fields = {}) => ({
      id, runtime: '', backends: [], roles: [], short: '', long: `--${id}`, kind: 'string',
      defaultText: '', enums: [], description: '', ...fields,
    });
    expect(applicableLaunchOptions([
      option('all'),
      option('llama', { runtime: 'llamacpp' }),
      option('litert', { runtime: 'litert' }),
      option('metal', { backends: ['metal'] }),
      option('embed', { roles: ['embedding'] }),
      option('fixed-host', { defaultText: '127.0.0.1', fixed: true }),
    ], selection).map(({ id }) => id)).toEqual(['all', 'llama', 'metal']);
  });

  test('copies nested selection state and recognizes stale server plans', () => {
    const copied = copySelection({ ...selection, optionOverrides: { timeout: '30' }, customArgs: ['--verbose'] });
    copied.optionOverrides.timeout = '60';
    copied.customArgs.push('--mlock');
    expect(selection.optionOverrides).toEqual({});
    expect(selection.customArgs).toEqual([]);
    expect(isStaleLaunchPlan(new ApiError('expired', { status: 409, code: 'launch_plan_stale' }))).toBe(true);
    expect(isStaleLaunchPlan(new ApiError('evicted', { status: 404, code: 'launch_plan_not_found' }))).toBe(true);
    expect(isStaleLaunchPlan(new ApiError('missing', { status: 404, code: 'not_found' }))).toBe(false);
    expect(isStaleLaunchPlan(new Error('offline'))).toBe(false);
  });

  test('preserves launch option and verified device behavior used by both renderers', () => {
    /** @type {import('./launch').LaunchOption} */
    const option = {
      id: 'ctx-size', runtime: 'llamacpp', backends: [], roles: [], short: '-c', long: '--ctx-size',
      kind: 'int', defaultText: '4096', enums: [], description: 'Context length',
    };
    expect(filterLaunchOptions([option], ' LENGTH ')).toEqual([option]);
    expect(filterLaunchOptions([option], 'audio')).toEqual([]);
    const changed = { ...selection, ...updateLaunchOption(selection, option, '8192') };
    expect(changed.optionOverrides).toEqual({ 'ctx-size': '8192' });
    expect(updateLaunchOptionDefault(changed, option, true)).toEqual({
      optionOverrides: {}, removedDefaults: ['ctx-size'],
    });
    expect(withConcreteLaunchDevice({ ...selection, device: '' }, [{
      name: selection.variant, backend: 'metal', ready: true, error: '', devices: [
        { id: 'unverified', target: 'unverified', description: '', verified: false },
        { id: 'verified', target: 'Metal.1', description: '', verified: true },
      ],
    }]).device).toBe('Metal.1');
    expect(recoveryFromError(new ApiError('busy', {
      status: 409, body: { recovery: { confirmationId: 'opaque', port: 9780, killable: true } },
    }))).toMatchObject({ confirmationId: 'opaque', port: 9780, killable: true });
  });

  test('applies only the exact profile key and clears unsaved-key advanced state', () => {
    /** @returns {import('./launch').LaunchProfile} */
    const profile = (device, role, value) => ({
      runtime: 'llamacpp', backend: 'metal', device, role, variant: 'macos-arm64',
      modelId: role === 'embedding' ? 'qwen-embed' : 'qwen-main', offloadMode: 'offload-all',
      optionOverrides: { 'ctx-size': value }, customArgs: [`--profile=${value}`], removedDefaults: ['flash-attn'],
    });
    const profiles = [
      profile('Metal', 'main', '6144'),
      profile('Metal.1', 'main', '2048'),
      profile('Metal', 'embedding', '1024'),
    ];
    expect(selectionForLaunchProfile(profiles, { ...selection, device: 'Metal.1' })).toMatchObject({
      device: 'Metal.1', role: 'main', modelId: 'qwen-main', offloadMode: 'offload-all',
      optionOverrides: { 'ctx-size': '2048' }, customArgs: ['--profile=2048'], removedDefaults: ['flash-attn'],
    });
    expect(selectionForLaunchProfile(profiles, { ...selection, role: 'embedding' })).toMatchObject({
      device: 'Metal', role: 'embedding', modelId: 'qwen-embed', optionOverrides: { 'ctx-size': '1024' },
    });
    expect(selectionForLaunchProfile(profiles, {
      ...selection, device: 'Metal.2', modelId: 'keep-model', optionOverrides: { leaked: 'true' },
      customArgs: ['--leaked'], removedDefaults: ['ctx-size'], offloadMode: 'offload-all',
    })).toMatchObject({
      device: 'Metal.2', modelId: 'keep-model', variant: 'macos-arm64', offloadMode: 'fit-to-memory',
      optionOverrides: {}, customArgs: [], removedDefaults: [],
    });
  });

  test('normalizes omitted Go slices before the renderer reads them', async () => {
    const sparseSelection = {
      runtime: 'llamacpp', backend: '', role: 'main', portAuto: false,
      optionOverrides: null, customArgs: undefined, removedDefaults: undefined,
    };
    const api = createLaunchAPI({
      /** @returns {Promise<any>} */
      async request() {
        return { discovery: {
          runtimes: [{ id: 'llamacpp', supportedRoles: null, backends: null }],
          variants: [{ name: 'cpu', devices: null }], models: null,
          options: [{ id: 'ctx', backends: null, roles: null, enums: null, fixed: true }],
          profiles: [], defaultSelection: sparseSelection, errors: null,
        } };
      },
    });
    const value = await api.discover();
    expect(value).toMatchObject({
      errors: [], models: [],
      runtimes: [{ supportedRoles: [], backends: [] }],
      variants: [{ devices: [] }], options: [{ backends: [], roles: [], enums: [], fixed: true }],
      defaultSelection: {
        variant: '', modelId: '', device: '', offloadMode: 'fit-to-memory', port: 0,
        optionOverrides: {}, customArgs: [], removedDefaults: [],
      },
    });
  });

  test('uses typed envelopes while launch and recovery accept only opaque identities', async () => {
    const calls = [];
    const { port: _port, portAuto: _portAuto, ...profile } = selection;
    /** @type {import('./launch').LaunchDiscovery} */
    const discovery = { defaultSelection: selection, runtimes: [], variants: [], models: [], options: [], profiles: [], errors: [] };
    const client = {
      /** @returns {Promise<any>} */
      async request(path, init = {}) {
        calls.push({ path, method: init.method ?? 'GET', body: init.body === undefined ? undefined : JSON.parse(init.body) });
        if (path.endsWith('/discovery')) return { discovery };
        if (path.endsWith('/plans')) return { plan: { id: 'plan-1' } };
        if (path.endsWith('/launches')) return { actionId: 'a', taskId: 't', runnerId: 'LM-M-2', revision: 2 };
        if (path.endsWith('/recovery')) return { candidates: [{ port: 9482, killable: false }] };
        if (path.includes('/recovery/')) return { port: 9482, pid: 2, released: true, escalated: false };
        if (path.endsWith('/profiles/reset')) return undefined;
        if (path.endsWith('/profiles')) return { profile };
        throw new Error(`unexpected ${path}`);
      },
    };
    const api = createLaunchAPI(client);
    expect(await api.discover()).toEqual(discovery);
    expect(/** @type {unknown} */ (await api.plan(selection))).toEqual({ id: 'plan-1', argv: [], warnings: [], blockers: [] });
    expect(await api.launch('plan-1')).toEqual({ actionId: 'a', taskId: 't', runnerId: 'LM-M-2', revision: 2 });
    expect(await api.recoveryCandidates()).toHaveLength(1);
    expect(await api.recover('confirm/once')).toMatchObject({ released: true });
    await api.saveProfile(selection);
    await api.resetProfile(selection);
    expect(calls).toEqual([
      { path: '/g0litellama/v1/launch/discovery', method: 'GET', body: undefined },
      { path: '/g0litellama/v1/launch/plans', method: 'POST', body: selection },
      { path: '/g0litellama/v1/launches', method: 'POST', body: { planId: 'plan-1' } },
      { path: '/g0litellama/v1/launch/recovery', method: 'GET', body: undefined },
      { path: '/g0litellama/v1/launch/recovery/confirm%2Fonce', method: 'POST', body: undefined },
      { path: '/g0litellama/v1/launch/profiles', method: 'POST', body: profile },
      { path: '/g0litellama/v1/launch/profiles/reset', method: 'POST', body: { runtime: 'llamacpp', backend: 'metal', device: 'Metal', role: 'main' } },
    ]);
  });
});
