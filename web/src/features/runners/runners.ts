import type { LaunchRole } from '../launch/launch';
import type { ApiClient } from '../../lib/api/client';
import { redactCommandForDisplay, type Runner } from '../../lib/workspace';

export const runnerRoles = ['main', 'embedding', 'reranking', 'decision'] as const satisfies readonly LaunchRole[];
const roleLabels: Record<LaunchRole, string> = {
  main: 'Main', embedding: 'Embedding', reranking: 'Reranking', decision: 'Decision',
};

export function runnerRoleLabel(role: string): string {
  const key = runnerRoles.find((key) => key === role);
  return key === undefined ? role : roleLabels[key];
}

export type RunnerAction = 'start' | 'stop' | 'restart' | 'remove' | 'route' | 'edit';

export function runnerUsable(runner: Runner): boolean {
  return runner.launch && runner.state === 'running' && (runner.health === 'healthy' || runner.health === 'degraded');
}

export function visibleRunners(runners: readonly Runner[]): Runner[] {
  return runners.filter((runner) => !runner.implicit || runner.health === 'healthy');
}

export function runnerErrorText(message: string): string {
  return message === '[REDACTED]' ? 'The core hid the detail of this error.' : message;
}

const zeroHealthCheck = Date.parse('0001-01-01T00:00:00Z');

export function runnerHealthCheckTime(timestamp: string | undefined): Date | undefined {
  const time = Date.parse(timestamp ?? '');
  return Number.isFinite(time) && time !== zeroHealthCheck ? new Date(time) : undefined;
}

export function primaryRunnerAction(runner: Runner): 'start' | 'stop' | undefined {
  if (!runner.launch) return undefined;
  return runner.state === 'running' || runner.state === 'starting' ? 'stop' : 'start';
}

export function canRunnerAction(runner: Runner, action: RunnerAction): boolean {
  if (runner.sourcePath && (action === 'edit' || action === 'remove')) return false;
  if (action === 'remove' || action === 'route') return true;
  if (action === 'start' || action === 'stop') return primaryRunnerAction(runner) === action;
  return runner.launch;
}

export function runnersByRole(runners: readonly Runner[], role: LaunchRole) {
  return runners.filter((runner) => runner.role === role);
}

export function runnerOptionsByRole(runners: readonly Runner[], role: LaunchRole) {
  return sortRunners(runnersByRole(runners, role), 'id', 'ascending');
}

export const runnerSortColumns = [
  ['id', 'Name'], ['model', 'Model'], ['role', 'Role'], ['runtime', 'Runtime'],
  ['backend', 'Backend'], ['state', 'State'], ['health', 'Health'],
] as const;
export type RunnerSortKey = typeof runnerSortColumns[number][0];
export type SortDirection = 'ascending' | 'descending';

function runnerSortValue(runner: Runner, key: RunnerSortKey): string {
  if (key === 'model') return runner.modelId ?? '';
  if (key === 'backend') return `${runner.backend} ${runner.device ?? ''}`;
  return runner[key] ?? '';
}

export function sortRunners(runners: readonly Runner[], key: RunnerSortKey, direction: SortDirection) {
  const multiplier = direction === 'ascending' ? 1 : -1;
  return [...runners].sort((left, right) => multiplier * runnerSortValue(left, key).localeCompare(runnerSortValue(right, key)));
}

export function runnerRuntimeLabel(runtime: string): string {
  if (runtime === 'litert' || runtime === 'litert-lm') return 'LiteRT-LM';
  if (runtime === 'llamacpp') return 'llama.cpp';
  return runtime;
}

export function runnerCommandPreview(runner: Runner): string {
  if (runner.command?.length) return redactCommandForDisplay(runner.command).join(' ');
  return runner.launch ? 'Server did not expose a local command.' : 'External endpoint; no local command applies.';
}

export function runnerEndpointEvidence(runner: Runner): string {
  if (!runner.launch) return 'External endpoint hidden';
  return runner.port === undefined ? 'Managed port not reported' : `Managed port ${runner.port}`;
}

export function runnerEditValues(runner: Runner) {
  return {
    modelId: runner.modelId ?? '',
    backend: runner.backend,
    device: runner.device ?? '',
    host: runner.host ?? '',
    port: runner.port === undefined ? '' : String(runner.port),
    restartPolicy: runner.restartPolicy ?? 'never',
    // The visible command is redacted. Never send it back as an override.
    commandLine: '',
  };
}

export type RunnerEditValues = ReturnType<typeof runnerEditValues>;
export type RunnerPatch = Omit<RunnerEditValues, 'port' | 'commandLine'> & { port?: number; commandLine?: string };

export function parseRunnerPatch(values: RunnerEditValues):
  { patch: RunnerPatch } | { field: keyof RunnerEditValues; message: string } {
  const modelId = values.modelId.trim();
  if (modelId === '') return { field: 'modelId', message: 'Model ID is required.' };
  const backend = values.backend.trim();
  if (backend === '') return { field: 'backend', message: 'Backend is required.' };
  const patch: RunnerPatch = { modelId, backend, device: values.device.trim(), host: values.host.trim(), restartPolicy: values.restartPolicy };
  if (values.port.trim() !== '') {
    const port = Number(values.port);
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      return { field: 'port', message: 'Port must be a whole number between 1 and 65535.' };
    }
    patch.port = port;
  }
  const commandLine = values.commandLine.trim();
  if (commandLine !== '') patch.commandLine = commandLine;
  return { patch };
}

export function requestRunnerAction(api: ApiClient, id: string, action: RunnerAction, body?: RunnerPatch | { role: string }) {
  const prefix = `/g0litellama/v1/runners/${encodeURIComponent(id)}`;
  const path = action === 'edit' ? prefix : `${prefix}/${action === 'remove' ? 'close' : action}`;
  return api.request<{ taskId?: string }>(path, {
    method: action === 'edit' ? 'PATCH' : 'POST',
    headers: body === undefined ? undefined : { 'content-type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export function routeRunner(api: ApiClient, id: string, role: string) {
  return requestRunnerAction(api, id, 'route', { role });
}

export interface RunnerFileDefinition {
  path: string;
  definition: Record<string, unknown>;
}

export interface UnlockedRunnerFileDefinition extends RunnerFileDefinition {
  revision: string;
}

export function runnerFileDefinitionPath(id: string) {
  return `/g0litellama/v1/runners/${encodeURIComponent(id)}/file-definition`;
}
