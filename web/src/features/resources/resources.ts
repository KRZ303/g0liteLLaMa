import type { ApiClient } from '../../lib/api';
import { MAX_WORKSPACE_COLLECTION_BYTES, type Model, type Runner, type Task } from '../../lib/workspace';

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

export function storageRestartRequired(host: HostConfiguration) {
  return storageSettings(host).some(({ setting }) => setting.restartRequired);
}

export function applicationHomeNotice(runtimeFollowsHome: boolean) {
  return runtimeFollowsHome
    ? 'The new home starts without your account, database, probe results, and runtimes stored in this home.'
    : 'The new home starts without your account, database, and probe results.';
}

export function derivedStoragePaths(host: HostConfiguration) {
  return { Database: host.database, 'LiteRT runtimes': host.liteRTRuntimes,
    'llama.cpp runtimes': host.llamaRuntimes, 'Backend config': host.backendConfig };
}

export interface RuntimeCandidate {
  key: string;
  kind: string;
  backend: string;
  platform: string;
  version: string;
  releaseVersion?: string;
  updateState: string;
  label: string;
  targetFolder: string;
  sourcePackage?: string;
  installed: boolean;
  selected: boolean;
  recommended?: boolean;
  missingPrerequisites?: string[];
  unavailableReason?: string;
  diagnostic?: string;
}

export interface ModelResource extends Model {
  repo: string;
  filename: string;
  targetPath: string;
  variant: string;
  source: string;
  bytesDownloaded?: number;
  sizeBytes?: number;
  sha256: string;
  lastError?: string;
}

export type UVState = 'path' | 'managed' | 'first-install';

export const uvLabels: Record<UVState, string> = {
  path: 'On the path',
  managed: 'Managed copy present',
  'first-install': 'Downloaded on the first LiteRT-LM install',
};

export interface TaskMutation {
  actionId: string;
  taskId: string;
  revision: number;
}

export interface HuggingFaceFiles {
  repo: string;
  revision: string;
  files: Array<{ path: string; sizeBytes: number }>;
  selectedPath?: string;
}

export function resolveHuggingFaceFiles(api: ApiClient, url: string): Promise<HuggingFaceFiles> {
  return api.request('/g0litellama/v1/models/huggingface/resolve', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ url }),
    maxResponseBytes: MAX_WORKSPACE_COLLECTION_BYTES,
  });
}

export function downloadHuggingFaceFiles(api: ApiClient, selection: Pick<HuggingFaceFiles, 'repo' | 'revision'> & {
  paths: string[];
  role: string;
}): Promise<TaskMutation> {
  return api.request('/g0litellama/v1/models/huggingface/download', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(selection),
  });
}

export async function readRuntimeInventory(api: ApiClient, signal?: AbortSignal) {
  const response = await api.request<{ candidates: RuntimeCandidate[]; uvState: UVState }>('/g0litellama/v1/runtime-installs', { signal });
  return { candidates: response.candidates ?? [], uvState: response.uvState ?? 'first-install' };
}

export function runtimeTaskPath(key: string) {
  return `runtimeInstalls.${key}`;
}

export function modelTaskPath(id: string) {
  return `models.${id}.download`;
}

export function runtimeInstallAction(candidate: Pick<RuntimeCandidate, 'installed' | 'unavailableReason'>) {
  if (!candidate.unavailableReason) return candidate.installed ? 'Update' : 'Install';
}

export type RuntimeCandidateStatus = 'Installed' | 'Unavailable' | 'Not installed';

export function libraryRuntimeCandidates<T extends Pick<RuntimeCandidate, 'kind' | 'installed' | 'selected' | 'unavailableReason'>>(
  candidates: readonly T[], kind: string,
) {
  const group = candidates.filter((candidate) => candidate.kind === kind);
  const installed = group.filter((candidate) => candidate.installed).length;
  const rows = group.map((candidate) => {
    const status: RuntimeCandidateStatus = candidate.installed ? 'Installed' : candidate.unavailableReason ? 'Unavailable' : 'Not installed';
    return { candidate, status, canSelect: installed > 1 && candidate.installed && !candidate.selected };
  });
  return { installed, rows };
}

export function runtimePrerequisites(candidate: Pick<RuntimeCandidate, 'missingPrerequisites'>) {
  return candidate.missingPrerequisites?.join(', ') || '';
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
  const publicShareUrl = nextcloudURL.trim();
  const source = publicShareUrl ? { type: 'nextcloud', publicShareUrl } : { type: 'huggingface' };
  return api.request('/g0litellama/v1/models/download', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ id, source }),
  });
}

export function dismissModelSuggestion(api: ApiClient, id: string): Promise<void> {
  return api.request('/g0litellama/v1/models/dismiss', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ id }),
  });
}

export function deleteModel(api: ApiClient, id: string): Promise<{ models: ModelResource[] }> {
  return api.request('/g0litellama/v1/models/delete', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ confirm: 'DELETE MODELS', ids: [id] }),
  });
}

export function resourceTask(tasks: readonly Task[], statePath: string | ReadonlySet<string>): Task | undefined {
  const matches = tasks.filter((task) => typeof statePath === 'string'
    ? task.statePath === statePath : task.statePath !== undefined && statePath.has(task.statePath));
  const active = matches.filter(resourceTaskActive);
  return newestTask(active) ?? newestTask(matches);
}

export function resourceTaskActive(task?: Pick<Task, 'status'>): boolean {
  return task?.status === 'pending' || task?.status === 'running';
}

export function libraryTaskId(observed?: Pick<Task, 'id' | 'status'>, acceptedId?: string) {
  return resourceTaskActive(observed) ? observed?.id : acceptedId ?? observed?.id;
}

export function libraryTaskActive(id?: string, task?: Pick<Task, 'status'>, missing = false) {
  return id !== undefined && !missing && (task === undefined || resourceTaskActive(task));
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

function taskTime(task: Pick<Task, 'updatedAt' | 'createdAt'>): number {
  return Date.parse(task.updatedAt || task.createdAt || '') || 0;
}

export function formatBytes(value = 0): string {
  if (value < 1024) return `${value} B`;
  if (value < 1024 ** 2) return `${(value / 1024).toFixed(1)} KiB`;
  if (value < 1024 ** 3) return `${(value / 1024 ** 2).toFixed(1)} MiB`;
  return `${(value / 1024 ** 3).toFixed(1)} GiB`;
}

export function modelMatches(model: Model, query: string, role: string, runtime: string, state: string): boolean {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const text = [model.id, model.repo, model.filename, model.relativePath, model.role, model.runtime, model.variant, model.state,
    ...model.files?.map(({ relativePath }) => relativePath) ?? []].join(' ').toLowerCase();
  return (role === 'all' || model.role === role) &&
    (runtime === 'all' || model.runtime === runtime) &&
    (state === 'all' || model.state === state) && terms.every((term) => text.includes(term));
}

export function missingDefaultModels<T extends Pick<Model, 'id' | 'state'>>(models: readonly T[], ids: readonly string[]) {
  return [...new Set(ids)].flatMap((id) => {
    const model = models.find((item) => item.id === id);
    return model && model.state !== 'present' ? [model] : [];
  });
}

export function modelRunners(model: Pick<Model, 'id' | 'targetPath'>, runners: readonly Pick<Runner, 'id' | 'modelId' | 'modelPath'>[]) {
  return runners.filter(({ modelId, modelPath }) => modelId === model.id || (model.targetPath && modelPath === model.targetPath));
}

export const modelStates = {
  present: { label: 'Downloaded', action: 'Delete' },
  downloading: { label: 'Downloading', action: 'Cancel' },
  missing: { label: 'Not downloaded', action: 'Download' },
  error: { label: 'Failed', action: 'Retry' },
} as const;

export function modelVerificationWarning(model?: Pick<Model, 'state' | 'verification'>): string | undefined {
  if (model?.state === 'present' && model.verification === 'mismatch') {
    return 'This file differs from the pinned checksum. The publisher can have replaced it.';
  }
}

export function libraryModelState(model: Pick<Model, 'state'>, task?: Pick<Task, 'status'>, starting = false, failedToStart = false): keyof typeof modelStates {
  if (resourceTaskActive(task) || starting || model.state === 'downloading') return 'downloading';
  if (model.state === 'present') return 'present';
  return model.state === 'error' || task?.status === 'failed' || failedToStart ? 'error' : 'missing';
}

export function libraryModelDownloads(missing: readonly Pick<Model, 'id'>[], rows: readonly {
  model: Pick<Model, 'id' | 'state'>;
  task?: Pick<Task, 'id' | 'status'>;
  taskId?: string;
  pending: boolean;
  error?: unknown;
}[]) {
  const states = new Map(rows.map(({ model, task, pending, taskId, error }) => [
    model.id, libraryModelState(model, task, pending || (taskId !== undefined && taskId !== task?.id), !!error),
  ]));
  const recommended = missing.map(({ id }) => id).filter((id) => {
    const state = states.get(id);
    return state === 'missing' || state === 'error';
  });
  return { states, recommended };
}

export function modelDownloadTaskId(tasks: readonly Pick<Task, 'id'>[], observed?: Pick<Task, 'id'>, acceptedId?: string) {
  return acceptedId !== undefined && (observed?.id === acceptedId || !tasks.some(({ id }) => id === acceptedId))
    ? acceptedId : undefined;
}

export function modelDownloadFailure(lastError: string | undefined, task?: Task, requestDetail?: string) {
  if (requestDetail) return requestDetail;
  if (task?.status === 'failed') return task.error || task.progress?.message || task.summary || lastError;
  return lastError;
}

export function modelFailureReason(reason: string, huggingFace: boolean) {
  return huggingFace && !reason.includes('HF_TOKEN') && /gated|restricted|unauthorized|forbidden|\b(?:401|403)\b/i.test(reason)
    ? `${reason} Set HF_TOKEN for a Hugging Face account with access.` : reason;
}

export const finishedModelNoteMs = 10_000;

export function modelNoteDeadline(task: Pick<Task, 'status' | 'updatedAt' | 'createdAt'> | undefined) {
  if (task && ['completed', 'failed', 'cancelled'].includes(task.status)) {
    const timestamp = taskTime(task);
    if (timestamp) return timestamp + finishedModelNoteMs;
  }
}
