import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useRef, useState } from 'react';
import type { LaunchRole } from '@shared/features/launch/launch';
import type { ApiClient } from '@shared/lib/api/client';
import type { Runner, Task } from '@shared/lib/workspace';
import { feedbackError, isActiveTask, toastResult } from './feedback';
import { createQueries, refreshAfterLocalChange } from './queries';
import { canRunnerAction, requestRunnerAction, routeRunner, runnerRoles, type RunnerAction, type RunnerPatch } from '@shared/features/runners/runners';

export const runnerActionText = {
  start: { label: 'Start', pending: 'Starting…', success: 'started.', failure: 'could not start.' },
  stop: { label: 'Stop', pending: 'Stopping…', success: 'stopped.', failure: 'could not stop.' },
  restart: { label: 'Restart', pending: 'Restarting…', success: 'restarted.', failure: 'could not restart.' },
  remove: { label: 'Remove', pending: 'Removing…', success: 'removed.', failure: 'could not be removed.' },
  route: { label: 'Set as route', pending: 'Setting as route…', success: 'set as route.', failure: 'could not be set as route.' },
  edit: { label: 'Edit', pending: 'Saving…', success: 'saved.', failure: 'could not be saved.' },
};

type RunnerOperation = { action: RunnerAction; role?: LaunchRole } & (
  { status: 'pending'; taskId?: string } | { status: 'error'; message: string }
);

type Confirmation = { action: 'stop' | 'remove'; runner: Runner };

export function useRunnerActions(api: ApiClient, routes?: Record<string, string>) {
  const client = useQueryClient();
  const queries = createQueries(api);
  const [operations, setOperations] = useState(() => new Map<string, RunnerOperation>());
  const [confirmation, setConfirmation] = useState<Confirmation>();
  const [roleTargets, setRoleTargets] = useState<Partial<Record<LaunchRole, string>>>({});
  const inFlight = useRef(new Set<string>());
  const routing = useRef(new Set<string>());
  const { data: tasks } = useQuery({ ...queries.tasks, enabled: false, select: ({ items }) => items });
  const startTasks = Array.from(operations).flatMap(([id, operation]) =>
    operation.status === 'pending' && operation.taskId ? [{ id, taskId: operation.taskId }] : []);
  const startTaskQueries = useQueries({ queries: startTasks.map(({ taskId }) => queries.task(taskId)) });
  const tasksById = new Map(tasks?.map((task) => [task.id, task]));
  const trackedTasks = new Map<string, Task>();
  const activeTasks = new Map<string, Task>();
  for (const task of tasks ?? []) {
    const runnerId = /^runners\.(.+)\.start$/.exec(task.statePath ?? '')?.[1];
    if (runnerId && isActiveTask(task)) activeTasks.set(runnerId, task);
  }
  startTasks.forEach(({ id, taskId }, index) => {
    const task = startTaskQueries[index].data ?? tasksById.get(taskId);
    if (task) trackedTasks.set(id, task);
  });

  function update(id: string, operation?: RunnerOperation) {
    setOperations((current) => {
      const next = new Map(current);
      if (operation) next.set(id, operation);
      else next.delete(id);
      return next;
    });
  }

  const finishTrackedTasks = useEffectEvent(() => {
    for (const [id, task] of trackedTasks) {
      const operation = operations.get(id);
      if (!operation || isActiveTask(task) || !inFlight.current.has(id)) continue;
      inFlight.current.delete(id);
      const messages = runnerActionText[operation.action];
      void refreshAfterLocalChange(client, 'runner').then(() => {
        if (task.status === 'completed') {
          update(id);
          toastResult(`Runner ${id}`, messages.success);
        } else if (task.status === 'cancelled') {
          update(id);
          toastResult(`Runner ${id}`, 'start cancelled.');
        } else {
          const message = feedbackError(new Error(task.error ?? task.summary ?? ''), 'The runner could not start.');
          update(id, { ...operation, status: 'error', message });
          toastResult(`Runner ${id}`, messages.failure, { error: true, detail: message });
        }
      });
    }
  });
  useEffect(() => { finishTrackedTasks(); }, [startTaskQueries, tasks]);

  function busy(id: string) {
    return operations.get(id)?.status === 'pending' || activeTasks.has(id);
  }

  async function run(action: RunnerAction, runner: Runner, body?: RunnerPatch, sourceRole?: LaunchRole) {
    const { id } = runner;
    if (inFlight.current.has(id) || activeTasks.has(id) || routing.current.has(runner.role)) {
      throw new Error('The runner already has an operation in progress.');
    }
    inFlight.current.add(id);
    if (action === 'route') routing.current.add(runner.role);
    const role = action === 'route' ? runnerRoles.find((key) => key === runner.role) : sourceRole;
    if (role) setRoleTargets((current) => ({ ...current, [role]: id }));
    update(id, { action, role, status: 'pending' });
    const messages = runnerActionText[action];
    const release = () => {
      if (action === 'route') routing.current.delete(runner.role);
      inFlight.current.delete(id);
    };
    const request = action === 'route'
      ? routeRunner(api, id, runner.role)
      : requestRunnerAction(api, id, action, body);
    await request.then(async (result) => {
      if (action === 'start' && result?.taskId) {
        update(id, { action, role, status: 'pending', taskId: result.taskId });
        return;
      }
      await refreshAfterLocalChange(client, 'runner');
      release();
      update(id);
      const detail = action === 'edit' ? 'Restart applies the changes.' : undefined;
      toastResult(`Runner ${id}`, messages.success, { detail });
    }).catch((cause: unknown) => {
      release();
      const message = feedbackError(cause, 'Try the runner action again.');
      update(id, { action, role, status: 'error', message });
      toastResult(`Runner ${id}`, messages.failure, { error: true, detail: message });
      throw cause;
    });
  }

  function request(action: Exclude<RunnerAction, 'edit'>, runner: Runner, role?: LaunchRole) {
    if (busy(runner.id) || inFlight.current.has(runner.id) || routing.current.has(runner.role) || !canRunnerAction(runner, action)) return;
    if (action === 'remove' || (action === 'stop' && routes?.[runner.role] === runner.id)) {
      setConfirmation({ action, runner });
      return;
    }
    void run(action, runner, undefined, role).catch(() => undefined);
  }

  function dismiss(id: string) {
    if (operations.get(id)?.status === 'error') update(id);
  }

  return {
    operations, roleTargets, confirmation, setConfirmation, busy, request, dismiss,
    taskFor: (id: string) => trackedTasks.get(id) ?? activeTasks.get(id),
    routeBusy: (role: string) => Array.from(operations.values()).some((op) =>
      op.action === 'route' && op.role === role && op.status === 'pending'),
    save: (runner: Runner, patch: RunnerPatch) => run('edit', runner, patch),
    confirm: () => confirmation && run(confirmation.action, confirmation.runner),
  };
}

export type RunnerActions = ReturnType<typeof useRunnerActions>;
