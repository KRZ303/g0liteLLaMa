import type { ApiClient } from '../../lib/api';
import type { BackendReadinessRecord, Task } from '../../lib/workspace';
import { resourceTaskActive, type RuntimeCandidate, type TaskMutation } from '../resources/resources';

type ManagedBackend = { runtime: 'litert'; backend: 'cpu' | 'gpu' };

export function operationLogSource(kind: 'runtime' | 'probe', key: string) {
  return `${kind}:${key}`;
}

export function runtimeCheckFailure({ installed, updateState, diagnostic, unavailableReason }: Pick<
  RuntimeCandidate, 'installed' | 'updateState' | 'diagnostic' | 'unavailableReason'
>) {
  // shortcut: inventory reports the libc check as an unavailable reason, use its code when available.
  if (unavailableReason === 'managed LiteRT-LM on Linux requires glibc 2.27 or newer') return unavailableReason;
  return !installed && updateState === 'update-needed' ? diagnostic : undefined;
}

export function canProbeBackend(record: Pick<BackendReadinessRecord, 'runtime' | 'backend'>): record is ManagedBackend {
  return record.runtime === 'litert' && (record.backend === 'cpu' || record.backend === 'gpu');
}

export function startBackendProbe(api: ApiClient, { runtime, backend }: ManagedBackend): Promise<TaskMutation> {
  return api.request('/g0litellama/v1/backend-probes', {
    method: 'POST', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ managed: [{ runtime, backend }] }),
  });
}

export type BackendOverrideAction = 'enable' | 'disable' | 'clear';

export function setOverride(api: ApiClient, runtime: string, backend: string, action: BackendOverrideAction, revision: number): Promise<{ revision: number }> {
  return api.request('/g0litellama/v1/backend-overrides', {
    method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ runtime, backend, action, revision }),
  });
}

export function recoverRunner(api: ApiClient, confirmationId: string): Promise<{ released: boolean; escalated: boolean }> {
  return api.request(`/g0litellama/v1/launch/recovery/${encodeURIComponent(confirmationId)}`, { method: 'POST' });
}

export const resetConfirmation = 'RESET APP STATE';

export function factoryReset(api: ApiClient): Promise<{ cleared: string[] }> {
  return api.request('/g0litellama/v1/maintenance/reset', {
    method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ confirm: resetConfirmation }),
  });
}

export function backendProbeTask(tasks: readonly Task[]): Task | undefined {
  return tasks.reduce<Task | undefined>((latest, task) => {
    if (task.kind !== 'backendProbe') return latest;
    if (!latest) return task;
    const active = resourceTaskActive(task);
    if (active !== resourceTaskActive(latest)) return active ? task : latest;
    return (task.updatedAt ?? task.createdAt ?? '') >= (latest.updatedAt ?? latest.createdAt ?? '') ? task : latest;
  }, undefined);
}

export function effectiveBackendState(backend: BackendReadinessRecord) {
  return backend.effectiveState || backend.state;
}

export function hasBackendOverride(backend: Partial<Pick<BackendReadinessRecord, 'operatorOverride'>>) {
  return (backend.operatorOverride || 'default') !== 'default';
}

export function backendEvidence(backend: Pick<BackendReadinessRecord, 'reason' | 'sources' | 'doctorMessages' | 'detectedDetail' | 'probeDetail'>) {
  return {
    detected: backend.detectedDetail || backend.reason,
    probe: backend.probeDetail || 'No probe evidence',
    sources: backend.sources.join(', '),
    messages: backend.doctorMessages ?? [],
  };
}
