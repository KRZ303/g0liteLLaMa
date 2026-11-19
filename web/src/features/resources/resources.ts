import type { ApiClient } from '../../lib/api';
import type { Task } from '../../lib/workspace';

export interface HostPathSetting {
  current: string;
  savedNextStart: string;
  source: string;
  overrideActive: boolean;
  restartRequired: boolean;
}

export interface HostDerivedPath {
  path: string;
  source: string;
  overrideActive: boolean;
}

export interface HostConfiguration {
  applicationHome: HostPathSetting;
  modelFolder: HostPathSetting;
  runtimeFolder: HostPathSetting;
  runtimeFolderFollowsApplicationHome: boolean;
  liteRTCacheFolder: HostPathSetting;
  llamaCacheFolder: HostPathSetting;
  database: HostDerivedPath;
  liteRTRuntimes: HostDerivedPath;
  llamaRuntimes: HostDerivedPath;
  backendConfig: HostDerivedPath;
  configPath: string;
}

export const storageFields = {
  applicationHome: 'Application home',
  modelFolder: 'Model folder',
  runtimeFolder: 'Runtime folder',
  liteRTCacheFolder: 'LiteRT-LM cache folder',
  llamaCacheFolder: 'llama.cpp cache folder',
} as const;

export type HostPathField = keyof typeof storageFields;

export function storageSettings(host: HostConfiguration) {
  return (Object.keys(storageFields) as HostPathField[]).map((field) => ({
    field, label: storageFields[field], setting: host[field],
  }));
}

export interface RuntimeCandidate {
  key: string;
  kind: string;
  backend: string;
  platform: string;
  version: string;
  updateState: string;
  label: string;
  targetFolder: string;
  sourcePackage?: string;
  installed: boolean;
  selected: boolean;
  recommended?: boolean;
  missingPrerequisites?: string[];
  unavailableReason?: string;
}

export interface ModelResource {
  id: string;
  repo: string;
  filename: string;
  targetPath: string;
  runtime: string;
  role: string;
  variant: string;
  required: boolean;
  source: string;
  state: string;
  bytesDownloaded?: number;
  sizeBytes?: number;
  sha256: string;
  lastError?: string;
}

export interface ResourceState {
  host: HostConfiguration;
  runtimes: RuntimeCandidate[];
  models: ModelResource[];
  defaultSetupModelIDs: string[];
  uvState: UVState;
}

export type UVState = 'path' | 'managed' | 'first-install';

export interface TaskMutation {
  actionId: string;
  taskId: string;
  revision: number;
}

export async function readResources(api: ApiClient): Promise<ResourceState> {
  const [host, { candidates, uvState }, modelResponse] = await Promise.all([
    api.request<HostConfiguration>('/g0litellama/v1/host-configuration'),
    readRuntimeInventory(api),
    api.request<{ models: ModelResource[]; defaultSetupModelIDs: string[] }>('/g0litellama/v1/models'),
  ]);
  if (!host || storageSettings(host).some(({ setting }) => !setting)) {
    throw new Error('The core did not return all storage settings.');
  }
  return { host, runtimes: candidates, uvState, models: modelResponse.models ?? [], defaultSetupModelIDs: modelResponse.defaultSetupModelIDs ?? [] };
}

export async function readRuntimeInventory(api: ApiClient, signal?: AbortSignal) {
  const response = await api.request<{ candidates: RuntimeCandidate[]; uvState: UVState }>('/g0litellama/v1/runtime-installs', { signal });
  return { candidates: response.candidates ?? [], uvState: response.uvState ?? 'first-install' };
}

export function updateHost(api: ApiClient, field: HostPathField, path: string): Promise<HostConfiguration> {
  return api.request('/g0litellama/v1/host-configuration', {
    method: 'PATCH',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ [field]: path }),
  });
}

export function installRuntime(api: ApiClient, key: string): Promise<TaskMutation> {
  return api.request(`/g0litellama/v1/runtime-installs/${encodeURIComponent(key)}/install`, { method: 'POST' });
}

export function selectRuntime(api: ApiClient, key: string): Promise<{ candidate: RuntimeCandidate }> {
  return api.request(`/g0litellama/v1/runtime-installs/${encodeURIComponent(key)}/select`, { method: 'POST' });
}

export function deleteRuntime(api: ApiClient, key: string): Promise<TaskMutation> {
  return api.request(`/g0litellama/v1/runtime-installs/${encodeURIComponent(key)}`, {
    method: 'DELETE',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ confirm: 'DELETE RUNTIME' }),
  });
}

export function downloadModel(api: ApiClient, id: string, nextcloudURL = ''): Promise<TaskMutation> {
  const source = nextcloudURL.trim() === ''
    ? { type: 'huggingface' }
    : { type: 'nextcloud', publicShareUrl: nextcloudURL.trim() };
  return api.request('/g0litellama/v1/models/download', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ id, source }),
  });
}

export function deleteModel(api: ApiClient, id: string): Promise<{ models: ModelResource[] }> {
  return api.request('/g0litellama/v1/models/delete', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ confirm: 'DELETE MODELS', ids: [id] }),
  });
}

export function resourceTask(tasks: readonly Task[], statePath: string): Task | undefined {
  const matches = tasks.filter((task) => task.statePath === statePath);
  const active = matches.filter(resourceTaskActive);
  return newestTask(active) ?? newestTask(matches);
}

export function resourceTaskActive(task?: Task): boolean {
  return task?.status === 'pending' || task?.status === 'running';
}

export function resourceTaskDetail(task: Task): string {
  if (task.status === 'failed' && task.error) return task.error;
  return task.progress?.message || task.summary || task.error || task.id;
}

function newestTask(tasks: readonly Task[]): Task | undefined {
  return tasks.reduce<Task | undefined>((newest, task) => {
    if (newest === undefined) return task;
    return taskTime(task) >= taskTime(newest) ? task : newest;
  }, undefined);
}

function taskTime(task: Task): number {
  return Date.parse(task.updatedAt || task.createdAt || '') || 0;
}

export function formatBytes(value = 0): string {
  if (value < 1024) return `${value} B`;
  if (value < 1024 ** 2) return `${(value / 1024).toFixed(1)} KiB`;
  if (value < 1024 ** 3) return `${(value / 1024 ** 2).toFixed(1)} MiB`;
  return `${(value / 1024 ** 3).toFixed(1)} GiB`;
}

export function modelMatches(model: ModelResource, query: string, role: string, runtime: string, state: string): boolean {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const text = [model.id, model.repo, model.filename, model.role, model.runtime, model.variant, model.state].join(' ').toLowerCase();
  return (role === 'all' || model.role === role) &&
    (runtime === 'all' || model.runtime === runtime) &&
    (state === 'all' || model.state === state) && terms.every((term) => text.includes(term));
}
