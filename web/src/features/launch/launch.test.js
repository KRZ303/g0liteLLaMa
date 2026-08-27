import { describe, expect, test } from 'bun:test';

import { ApiError } from '../../lib/api';
import {
  applicableLaunchOptions,
  copySelection,
  createLaunchAPI,
  isStaleLaunchPlan,
  selectionForLaunchProfile,
  validateGPUDecodeSteps,
} from './launch';

const selection = {
  runtime: 'llamacpp', backend: 'metal', role: 'main', variant: 'macos-arm64', modelId: 'qwen-main',
  device: 'Metal', offloadMode: 'fit-to-memory', optionOverrides: {}, customArgs: [], removedDefaults: [],
  portAuto: true, port: 0,
};

describe('launch workspace contracts', () => {
  test('validates optional GPU decode steps without rounding or overflow', () => {
    expect(validateGPUDecodeSteps('')).toBe('');
    expect(validateGPUDecodeSteps('7')).toBe('');
    expect(validateGPUDecodeSteps('0')).toBe('GPU decode steps must be at least 1.');
    expect(validateGPUDecodeSteps('-1')).toBe('GPU decode steps must be at least 1.');
    expect(validateGPUDecodeSteps('1.5')).toBe('GPU decode steps must be an integer.');
    expect(validateGPUDecodeSteps('999999999999999999999999999999')).toBe('GPU decode steps exceed the supported integer range.');
  });

  test('uses only server option metadata to choose the visible advanced controls', () => {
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

  test('applies only the exact profile key and clears unsaved-key advanced state', () => {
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
    const discovery = { defaultSelection: selection, runtimes: [], variants: [], models: [], options: [], profiles: [], errors: [] };
    const client = {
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
    expect(await api.plan(selection)).toEqual({ id: 'plan-1', argv: [], warnings: [], blockers: [] });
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
