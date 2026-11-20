import type { ApiClient } from '../../lib/api';
import type { BackendReadinessRecord, BackendReadinessReport, Task } from '../../lib/workspace';
import { readRuntimeInventory, type HostConfiguration, type RuntimeCandidate, type TaskMutation } from '../resources/resources';

export interface RecoveryCandidate {
  confirmationId?: string;
  expiresAt?: string;
  port: number;
  pid?: number;
  command?: string;
  killable: boolean;
  reason?: string;
}

export interface SystemState {
  host: HostConfiguration;
  runtimes: RuntimeCandidate[];
  recovery: RecoveryCandidate[];
}

export async function readSystem(api: ApiClient): Promise<SystemState> {
  const [host, { candidates }, recovery] = await Promise.all([
    api.request<HostConfiguration>('/g0litellama/v1/host-configuration'),
    readRuntimeInventory(api),
    api.request<{ candidates: RecoveryCandidate[] }>('/g0litellama/v1/launch/recovery'),
  ]);
  return { host, runtimes: candidates, recovery: recovery.candidates ?? [] };
}

export function startProbe(api: ApiClient, markFailed: boolean): Promise<TaskMutation> {
  return requestBackendProbes(api, [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }], markFailed);
}

type ManagedBackend = { runtime: 'litert'; backend: 'cpu' | 'gpu' };

export function canProbeBackend(record: Pick<BackendReadinessRecord, 'runtime' | 'backend'>): record is ManagedBackend {
  return record.runtime === 'litert' && (record.backend === 'cpu' || record.backend === 'gpu');
}

export function startBackendProbe(api: ApiClient, { runtime, backend }: ManagedBackend): Promise<TaskMutation> {
  return requestBackendProbes(api, [{ runtime, backend }]);
}

function requestBackendProbes(api: ApiClient, managed: ManagedBackend[], markFailed?: boolean): Promise<TaskMutation> {
  return api.request('/g0litellama/v1/backend-probes', {
    method: 'POST', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ managed, markFailed }),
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
  const candidates = tasks.filter((task) => task.kind === 'backendProbe');
  return candidates.reduce<Task | undefined>((latest, task) => !latest || (task.updatedAt ?? '') >= (latest.updatedAt ?? '') ? task : latest, undefined);
}

export function readinessCounts(report: BackendReadinessReport): { ready: number; warning: number; blocked: number } {
  return report.backends.reduce((counts, backend) => {
    const state = effectiveBackendState(backend);
    if (state === 'available') counts.ready += 1;
    else if (state === 'blocked' || state === 'missing' || state === 'unsupported') counts.blocked += 1;
    else counts.warning += 1;
    return counts;
  }, { ready: 0, warning: 0, blocked: 0 });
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
