import { describe, expect, test } from 'bun:test';

import {
  applyTargetedUpdates,
  createRefreshCoordinator,
  refreshPlan,
  targetsForCause,
} from './connection';

function deferred() {
  let resolve;
  const promise = new Promise((settle) => {
    resolve = settle;
  });
  return { promise, resolve };
}

function tick() {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

describe('refresh coordinator coalescing', () => {
  test('N rapid full refreshes collapse to a bounded number of loads', async () => {
    const gate = deferred();
    let loads = 0;
    let applied = -1;
    let revision = 0;
    const coordinator = createRefreshCoordinator({
      loadFull: async () => {
        loads += 1;
        const observed = revision;
        if (loads === 1) await gate.promise;
        applied = observed;
      },
      loadTargets: async () => undefined,
    });

    const requests = [];
    for (let index = 0; index < 40; index += 1) {
      revision = index + 1;
      requests.push(coordinator.refreshAll());
    }
    gate.resolve();
    await Promise.all(requests);

    expect(loads).toBeLessThanOrEqual(3);
    expect(loads).toBeGreaterThanOrEqual(1);
    // The final state must still be current: the last request's revision wins.
    expect(applied).toBe(40);
  });

  test('targets requested during an in-flight load are unioned, not dropped', async () => {
    const gate = deferred();
    const batches = [];
    const coordinator = createRefreshCoordinator({
      loadFull: async () => undefined,
      loadTargets: async (targets) => {
        batches.push([...targets].sort());
        if (batches.length === 1) await gate.promise;
      },
    });

    const first = coordinator.refreshTargets(['/g0litellama/v1/state/runners']);
    await tick();
    const rest = [
      coordinator.refreshTargets(['/g0litellama/v1/state/models']),
      coordinator.refreshTargets(['/g0litellama/v1/tasks/a']),
      coordinator.refreshTargets(['/g0litellama/v1/state/models']),
      coordinator.refreshTargets(['/g0litellama/v1/tasks/b']),
    ];
    gate.resolve();
    await Promise.all([first, ...rest]);

    expect(batches).toHaveLength(2);
    expect(batches[0]).toEqual(['/g0litellama/v1/state/runners']);
    // Every target asked for while the first load ran is still covered exactly once.
    expect(batches[1]).toEqual([
      '/g0litellama/v1/state/models',
      '/g0litellama/v1/tasks/a',
      '/g0litellama/v1/tasks/b',
    ]);
  });

  test('a mixed batch runs the full load and still covers pending targets', async () => {
    const gate = deferred();
    const order = [];
    const coordinator = createRefreshCoordinator({
      loadFull: async () => {
        order.push('full');
        if (order.length === 1) await gate.promise;
      },
      loadTargets: async (targets) => {
        order.push(`targets:${[...targets].sort().join(',')}`);
      },
    });

    const first = coordinator.refreshAll();
    await tick();
    const rest = [
      coordinator.refreshAll(),
      coordinator.refreshTargets(['/g0litellama/v1/launch/discovery']),
    ];
    gate.resolve();
    await Promise.all([first, ...rest]);

    expect(order).toEqual(['full', 'full', 'targets:/g0litellama/v1/launch/discovery']);
  });

  test('a rejecting targeted load rejects its batch and keeps draining', async () => {
    let calls = 0;
    const coordinator = createRefreshCoordinator({
      loadFull: async () => undefined,
      loadTargets: async () => {
        calls += 1;
        if (calls === 1) throw new Error('targeted refresh failed');
      },
    });

    await expect(coordinator.refreshTargets(['/g0litellama/v1/state/models'])).rejects.toThrow(
      'targeted refresh failed',
    );
    await coordinator.refreshTargets(['/g0litellama/v1/state/models']);
    expect(calls).toBe(2);
  });

  test('a failing targeted load does not reject a full refresh merged into the same batch', async () => {
    /** @type {(value?: unknown) => void} */
    let releaseFirst = () => {};
    const gate = new Promise((resolve) => {
      releaseFirst = resolve;
    });
    let fullLoads = 0;
    const coordinator = createRefreshCoordinator({
      loadFull: async () => {
        fullLoads += 1;
        if (fullLoads === 1) await gate;
      },
      loadTargets: async () => {
        throw new Error('targeted refresh failed');
      },
    });

    // Occupy the coordinator so the next two requests merge into one batch.
    const inFlight = coordinator.refreshAll();
    const mergedFull = coordinator.refreshAll();
    const mergedTargets = coordinator.refreshTargets(['/g0litellama/v1/state/models']);
    releaseFirst();

    // Merging is an internal optimisation: only the caller that asked for the
    // failing work sees the failure. Otherwise `void refreshWorkspace()` in the
    // shell turns an unrelated targeted failure into an unhandled rejection.
    await expect(mergedTargets).rejects.toThrow('targeted refresh failed');
    await expect(inFlight).resolves.toBeUndefined();
    await expect(mergedFull).resolves.toBeUndefined();
  });
});

describe('refresh planning', () => {
  test('a missing snapshot always forces a full load', () => {
    expect(refreshPlan(['/g0litellama/v1/state/models'], false)).toEqual({
      full: true,
      chat: false,
      launch: false,
    });
  });

  test('state and chat session targets refresh chat, discovery refreshes launch', () => {
    expect(refreshPlan(['/g0litellama/v1/state'], true)).toEqual({
      full: true,
      chat: true,
      launch: false,
    });
    expect(refreshPlan(['/g0litellama/v1/state/chat/sessions/abc'], true)).toEqual({
      full: false,
      chat: true,
      launch: false,
    });
    expect(refreshPlan(['/g0litellama/v1/launch/discovery'], true)).toEqual({
      full: false,
      chat: false,
      launch: true,
    });
  });
});

describe('targetsForCause', () => {
  /** @type {import('./api').CommittedEvent} */
  const probeCause = {
    kind: 'event',
    revision: 3,
    action: { id: 'a', type: 'task:complete', payload: { taskId: 'probe-1' } },
  };

  test('backend probe completion widens targets to readiness and discovery', () => {
    const widened = targetsForCause(['/g0litellama/v1/state'], probeCause, [
      { id: 'probe-1', kind: 'backendProbe', status: 'succeeded' },
    ]);
    expect([...widened].sort()).toEqual([
      '/g0litellama/v1/backend-readiness',
      '/g0litellama/v1/launch/discovery',
      '/g0litellama/v1/state',
    ]);
  });

  test('unrelated tasks and non-event causes leave targets untouched', () => {
    const targets = ['/g0litellama/v1/state'];
    expect(targetsForCause(targets, probeCause, [{ id: 'probe-1', kind: 'launch', status: 'succeeded' }])).toBe(targets);
    expect(targetsForCause(targets, { kind: 'gap', revision: 4, after: 2 }, [])).toBe(targets);
    expect(targetsForCause(targets, undefined, [])).toBe(targets);
  });
});

describe('applyTargetedUpdates', () => {
  function baseSnapshot() {
    return {
      status: { state: 'available' },
      state: {},
      hardware: {},
      readiness: { backends: [], doctorMessages: [], revision: 0 },
      runners: [],
      routes: {},
      tasks: [{ id: 'old', kind: 'launch', status: 'running' }],
      models: [],
    };
  }

  test('only the named slices are refetched', async () => {
    const requested = [];
    const client = {
      /** @returns {Promise<any>} */
      request: async (path) => {
        requested.push(path);
        if (path === '/g0litellama/v1/status') return { state: 'degraded' };
        if (path === '/g0litellama/v1/state/models') return { models: [] };
        if (path === '/g0litellama/v1/tasks/new') {
          return { id: 'new', kind: 'launch', status: 'succeeded' };
        }
        throw new Error(`unexpected request ${path}`);
      },
    };

    const next = await applyTargetedUpdates(client, baseSnapshot(), [
      '/g0litellama/v1/status',
      '/g0litellama/v1/state/models',
      '/g0litellama/v1/tasks/new',
    ]);

    expect(requested.sort()).toEqual([
      '/g0litellama/v1/state/models',
      '/g0litellama/v1/status',
      '/g0litellama/v1/tasks/new',
    ]);
    expect(next.status).toEqual({ state: 'degraded' });
    expect(next.tasks.map((task) => task.id).sort()).toEqual(['new', 'old']);
  });

  test('an empty target list leaves the snapshot identical', async () => {
    const snapshot = baseSnapshot();
    const client = {
      request: async () => {
        throw new Error('must not request');
      },
    };
    expect(await applyTargetedUpdates(client, snapshot, [])).toBe(snapshot);
  });

  test('a readiness target refreshes only the readiness projection', async () => {
    const requested = [];
    const client = {
      /** @returns {Promise<any>} */
      request: async (path) => {
        requested.push(path);
        if (path === '/g0litellama/v1/backend-readiness') {
          return { backends: [{ runtime: 'llamacpp', backend: 'metal', state: 'available' }], doctorMessages: ['ok'], revision: 4 };
        }
        throw new Error(`unexpected request ${path}`);
      },
    };

    const next = await applyTargetedUpdates(client, baseSnapshot(), ['/g0litellama/v1/backend-readiness']);

    expect(requested).toEqual(['/g0litellama/v1/backend-readiness']);
    expect(next.readiness.revision).toBe(4);
    expect(next.readiness.backends[0]).toMatchObject({ runtime: 'llamacpp', backend: 'metal', state: 'available' });
  });
});
