import type { ApiClient } from '../../lib/api';
import type { BackendReadinessReport, Task } from '../../lib/workspace';

export interface HostConfiguration {
  database: { path: string; source: string; overrideActive: boolean };
  liteRTRuntimes: { path: string; source: string; overrideActive: boolean };
  llamaRuntimes: { path: string; source: string; overrideActive: boolean };
  backendConfig: { path: string; source: string; overrideActive: boolean };
}

export interface RuntimeCandidate {
  key: string;
  label: string;
  kind: string;
  backend: string;
  targetFolder: string;
  installed: boolean;
  selected: boolean;
  missingPrerequisites?: string[];
}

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

export interface TaskMutation { actionId: string; taskId: string; revision: number }

export async function readSystem(api: ApiClient): Promise<SystemState> {
  const [host, runtimes, recovery] = await Promise.all([
    api.request<HostConfiguration>('/g0litellama/v1/host-configuration'),
    api.request<{ candidates: RuntimeCandidate[] }>('/g0litellama/v1/runtime-installs'),
    api.request<{ candidates: RecoveryCandidate[] }>('/g0litellama/v1/launch/recovery'),
  ]);
  return { host, runtimes: runtimes.candidates ?? [], recovery: recovery.candidates ?? [] };
}

export function startProbe(api: ApiClient, markFailed: boolean): Promise<TaskMutation> {
  return api.request('/g0litellama/v1/backend-probes', {
    method: 'POST', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({
      managed: [{ runtime: 'litert', backend: 'cpu' }, { runtime: 'litert', backend: 'gpu' }],
      markFailed,
    }),
  });
}

export function setOverride(api: ApiClient, runtime: string, backend: string, action: 'enable' | 'disable' | 'clear', revision: number): Promise<{ revision: number }> {
  return api.request('/g0litellama/v1/backend-overrides', {
    method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ runtime, backend, action, revision }),
  });
}

export function recoverRunner(api: ApiClient, confirmationId: string): Promise<{ released: boolean; escalated: boolean }> {
  return api.request(`/g0litellama/v1/launch/recovery/${encodeURIComponent(confirmationId)}`, { method: 'POST' });
}

export function factoryReset(api: ApiClient): Promise<{ cleared: string[] }> {
  return api.request('/g0litellama/v1/maintenance/reset', {
    method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ confirm: 'RESET APP STATE' }),
  });
}

export function backendProbeTask(tasks: readonly Task[]): Task | undefined {
  const candidates = tasks.filter((task) => task.kind === 'backendProbe');
  return candidates.reduce<Task | undefined>((latest, task) => !latest || (task.updatedAt ?? '') >= (latest.updatedAt ?? '') ? task : latest, undefined);
}

export function readinessCounts(report: BackendReadinessReport): { ready: number; warning: number; blocked: number } {
  return report.backends.reduce((counts, backend) => {
    const state = backend.effectiveState || backend.state;
    if (state === 'available') counts.ready += 1;
    else if (state === 'blocked' || state === 'missing' || state === 'unsupported') counts.blocked += 1;
    else counts.warning += 1;
    return counts;
  }, { ready: 0, warning: 0, blocked: 0 });
}
