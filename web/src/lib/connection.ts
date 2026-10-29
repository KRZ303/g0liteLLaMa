import type { ApiClient, InvalidationCause } from './api';
import {
  modelsProjection,
  readinessProjection,
  runnerProjection,
  taskProjection,
  type Task,
  type WorkspaceSnapshot,
} from './workspace';

export const STATE_TARGET = '/g0litellama/v1/state';
export const STATUS_TARGET = '/g0litellama/v1/status';
export const READINESS_TARGET = '/g0litellama/v1/backend-readiness';
export const RUNNERS_TARGET = '/g0litellama/v1/state/runners';
export const MODELS_TARGET = '/g0litellama/v1/state/models';
export const DISCOVERY_TARGET = '/g0litellama/v1/launch/discovery';
export const TASK_TARGET_PREFIX = '/g0litellama/v1/tasks/';

const PROBE_CAUSE_TYPES = ['task:complete', 'task:fail', 'task:cancel'];

/**
 * Widens invalidation targets when a backend probe task settled, because probe
 * completion changes readiness and launch discovery without naming them.
 */
export function targetsForCause(
  targets: readonly string[],
  cause: InvalidationCause | undefined,
  tasks: readonly Task[],
): readonly string[] {
  if (cause?.kind !== 'event' || !PROBE_CAUSE_TYPES.includes(cause.action.type)) return targets;
  const payload = typeof cause.action.payload === 'object' && cause.action.payload !== null
    ? cause.action.payload as Record<string, unknown>
    : {};
  const taskID = typeof payload.taskId === 'string' ? payload.taskId : '';
  if (tasks.find((task) => task.id === taskID)?.kind !== 'backendProbe') return targets;
  return [...new Set([...targets, READINESS_TARGET, DISCOVERY_TARGET])];
}

export interface RefreshPlan {
  /** The whole snapshot must be reloaded rather than patched. */
  full: boolean;
  /** The chat workspace holds server-owned state that the targets invalidated. */
  chat: boolean;
  /** The launch workspace must re-run discovery. */
  launch: boolean;
}

export function refreshPlan(targets: readonly string[], hasSnapshot: boolean): RefreshPlan {
  return {
    full: !hasSnapshot || targets.includes(STATE_TARGET),
    chat: targets.some((target) => target === STATE_TARGET || target.includes('/state/chat/sessions/')),
    launch: targets.includes(DISCOVERY_TARGET),
  };
}

/**
 * Patches the parts of a snapshot the given targets invalidated, leaving
 * everything else untouched. Callers use this only when {@link refreshPlan}
 * reports the snapshot does not need a full reload.
 */
export async function applyTargetedUpdates(
  client: ApiClient,
  snapshot: WorkspaceSnapshot,
  targets: readonly string[],
): Promise<WorkspaceSnapshot> {
  let next = snapshot;
  if (targets.includes(STATUS_TARGET)) {
    next = { ...next, status: await client.request(STATUS_TARGET) };
  }
  if (targets.includes(READINESS_TARGET)) {
    next = { ...next, readiness: readinessProjection(await client.request(READINESS_TARGET)) };
  }
  if (targets.includes(RUNNERS_TARGET)) {
    const runnerState = await client.request<Record<string, unknown>>(RUNNERS_TARGET);
    next = { ...next, ...runnerProjection(next.state, runnerState) };
  }
  if (targets.includes(MODELS_TARGET)) {
    const modelState = await client.request<Record<string, unknown>>(MODELS_TARGET);
    next = { ...next, models: modelsProjection(modelState) };
  }
  for (const target of targets.filter((target) => target.startsWith(TASK_TARGET_PREFIX))) {
    const task = taskProjection(await client.request(target));
    if (task !== undefined) {
      next = { ...next, tasks: [...next.tasks.filter((item) => item.id !== task.id), task] };
    }
  }
  return next;
}

export interface RefreshCoordinatorOptions {
  /** Reloads the entire workspace snapshot. Must not reject. */
  loadFull(): Promise<void>;
  /** Applies a targeted refresh for the union of the given targets. */
  loadTargets(targets: readonly string[]): Promise<void>;
}

export interface RefreshCoordinator {
  refreshAll(): Promise<void>;
  refreshTargets(targets: readonly string[]): Promise<void>;
}

interface Waiter {
  resolve(): void;
  reject(error: unknown): void;
}

interface PendingBatch {
  full: boolean;
  targets: Set<string>;
  fullWaiters: Waiter[];
  targetWaiters: Waiter[];
}

/**
 * Serializes workspace refreshes and coalesces the ones that pile up while a
 * load is in flight. A chatty core previously chained one snapshot load per
 * push, so the queue grew without bound and the UI drifted arbitrarily far
 * behind. Requests that arrive during a load are merged into a single follow-up
 * run instead: nothing is dropped, targets are unioned, and the run that
 * finally executes reads the newest state, so the final state stays current.
 */
export function createRefreshCoordinator(options: RefreshCoordinatorOptions): RefreshCoordinator {
  let pending: PendingBatch | undefined;
  let draining = false;

  function openBatch(): PendingBatch {
    if (pending !== undefined) return pending;
    pending = { full: false, targets: new Set(), fullWaiters: [], targetWaiters: [] };
    return pending;
  }

  function settle(waiters: readonly Waiter[], error?: unknown): void {
    for (const waiter of waiters) {
      if (error === undefined) waiter.resolve();
      else waiter.reject(error);
    }
  }

  async function drain(): Promise<void> {
    draining = true;
    try {
      while (pending !== undefined) {
        const batch = pending;
        pending = undefined;
        // Full and targeted work settle their own waiters. Merging is an
        // internal optimisation, so a failing targeted load must not reject a
        // caller that only asked for a full refresh.
        if (batch.full) {
          try {
            await options.loadFull();
            settle(batch.fullWaiters);
          } catch (error) {
            settle(batch.fullWaiters, error);
          }
        }
        if (batch.targets.size > 0) {
          try {
            await options.loadTargets([...batch.targets]);
            settle(batch.targetWaiters);
          } catch (error) {
            settle(batch.targetWaiters, error);
          }
        }
      }
    } finally {
      draining = false;
    }
  }

  function request(kind: 'full' | 'targets', mutate: (batch: PendingBatch) => void): Promise<void> {
    const batch = openBatch();
    mutate(batch);
    const promise = new Promise<void>((resolve, reject) => {
      const waiter: Waiter = { resolve, reject };
      if (kind === 'full') batch.fullWaiters.push(waiter);
      else batch.targetWaiters.push(waiter);
    });
    if (!draining) void drain();
    return promise;
  }

  return {
    refreshAll: () => request('full', (batch) => {
      batch.full = true;
    }),
    refreshTargets: (targets) => request('targets', (batch) => {
      for (const target of targets) batch.targets.add(target);
    }),
  };
}
