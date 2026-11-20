import { describe, expect, test } from 'bun:test';

import {
  downloadModel, formatBytes, libraryModelDownloads, libraryModelState, libraryRuntimeCandidates, libraryTaskActive, libraryTaskId,
  missingDefaultModels, modelDownloadFailure, modelDownloadTaskId, modelFailureReason, modelMatches, modelNoteDeadline, modelRunners,
  modelStates, modelTaskPath, modelVerificationWarning, resourceTask, resourceTaskDetail,
  runtimeInstallAction, runtimePrerequisites, runtimeTaskPath, updateHost,
} from './resources';

/** @returns {import('../../lib/api').ApiClient} */
const api = (calls) => ({
  async request(path, init) {
    calls.push({ path, init });
    return /** @type {any} */ ({});
  },
});

test('keeps an unverified present model installed and shows its warning', () => {
  const mismatch = /** @type {const} */ ({ id: 'main', state: 'present', verification: 'mismatch' });
  expect(libraryModelState(mismatch)).toBe('present');
  expect(missingDefaultModels([mismatch], ['main'])).toEqual([]);
  expect(modelVerificationWarning(mismatch)).toBe('This file differs from the pinned checksum. The publisher can have replaced it.');
  expect(modelVerificationWarning({ ...mismatch, state: 'error' })).toBeUndefined();
  expect(modelVerificationWarning({ ...mismatch, verification: 'verified' })).toBeUndefined();
});

test('chooses the active observed task and keeps an accepted task while it arrives', () => {
  const running = { id: 'observed', status: 'running' };
  const finished = { ...running, status: 'completed' };
  expect(libraryTaskId(running, 'accepted')).toBe('observed');
  expect(libraryTaskId(finished, 'accepted')).toBe('accepted');
  expect(libraryTaskId(finished)).toBe('observed');
  expect(libraryTaskActive('accepted')).toBe(true);
  expect(libraryTaskActive(running.id, running)).toBe(true);
  expect(libraryTaskActive(finished.id, finished)).toBe(false);
  expect(libraryTaskActive('missing', undefined, true)).toBe(false);
  expect(libraryTaskActive()).toBe(false);
});

test('keeps the accepted download ID until its task is superseded', () => {
  const finished = { id: 'accepted', status: 'completed' };
  const newer = { id: 'newer', status: 'running' };
  const model = { id: 'main', state: 'present' };
  expect(modelDownloadTaskId([], undefined, finished.id)).toBe(finished.id);
  expect(modelDownloadTaskId([finished], finished, finished.id)).toBe(finished.id);
  expect(modelDownloadTaskId([finished, newer], newer, finished.id)).toBeUndefined();
  expect(libraryModelDownloads([], [{ model, task: finished, taskId: finished.id, pending: false }]).states.get(model.id)).toBe('present');
});

test('prefers the start failure, then the failed task, then the catalog error', () => {
  const failed = { id: 'download', kind: 'modelDownload', status: 'failed', error: 'Task failed.' };
  expect(modelDownloadFailure('Catalog failure.', failed, 'Request failed.')).toBe('Request failed.');
  expect(modelDownloadFailure('Catalog failure.', failed)).toBe('Task failed.');
  expect(modelDownloadFailure('Catalog failure.', { ...failed, status: 'completed' })).toBe('Catalog failure.');
});

test('uses one action for each model state and excludes present defaults', () => {
  const installed = { id: 'installed', state: 'present' };
  const missing = { id: 'missing', state: 'missing' };
  const failed = { id: 'failed', state: 'error' };
  expect(missingDefaultModels([installed, missing, failed], ['failed', 'installed', 'missing', 'missing', 'other']))
    .toEqual([failed, missing]);
  expect(modelStates[libraryModelState(installed)].action).toBe('Delete');
  expect(modelStates[libraryModelState(missing)].action).toBe('Download');
  expect(modelStates[libraryModelState(failed)].action).toBe('Retry');
  expect(modelStates[libraryModelState(installed, { status: 'running' })].action).toBe('Cancel');
  expect(libraryModelState(missing, undefined, true)).toBe('downloading');
  expect(libraryModelState(missing, { status: 'failed' })).toBe('error');
  expect(libraryModelState(missing, undefined, false, true)).toBe('error');
  expect(libraryModelState(missing, { status: 'cancelled' })).toBe('missing');
});

test('recommends only missing or failed defaults without an active download', () => {
  const rows = [
    { model: { id: 'missing', state: 'missing' }, pending: false },
    { model: { id: 'present', state: 'present' }, pending: false },
    { model: { id: 'pending', state: 'missing' }, pending: true },
    { model: { id: 'accepted', state: 'missing' }, pending: false, taskId: 'accepted-task' },
    { model: { id: 'queued', state: 'missing' }, pending: false, task: { id: 'queued-task', status: 'pending' } },
    { model: { id: 'running', state: 'missing' }, pending: false, task: { id: 'running-task', status: 'running' } },
    { model: { id: 'downloading', state: 'downloading' }, pending: false },
    { model: { id: 'failed', state: 'missing' }, pending: false, task: { id: 'failed-task', status: 'failed' } },
    { model: { id: 'start-error', state: 'missing' }, pending: false, error: 'Request failed.' },
    { model: { id: 'optional', state: 'missing' }, pending: false },
  ];
  const missing = ['failed', 'missing', 'start-error', 'present', 'pending', 'accepted', 'queued', 'running', 'downloading', 'unknown']
    .map((id) => ({ id }));
  const { states, recommended } = libraryModelDownloads(missing, rows);

  expect(recommended).toEqual(['failed', 'missing', 'start-error']);
  expect(states.get('accepted')).toBe('downloading');
  expect(states.get('start-error')).toBe('error');
});

test('keeps the server reason and adds the token hint for gated Hugging Face models', () => {
  expect(modelFailureReason('403: Access to this gated repository is restricted.', true))
    .toBe('403: Access to this gated repository is restricted. Set HF_TOKEN for a Hugging Face account with access.');
  expect(modelFailureReason('401: Nextcloud permission denied.', false)).toBe('401: Nextcloud permission denied.');
  expect(modelFailureReason('Digest mismatch.', true)).toBe('Digest mismatch.');
  expect(modelFailureReason('Set HF_TOKEN for access to the gated model.', true)).toBe('Set HF_TOKEN for access to the gated model.');
});

test('finds model assignments by catalog ID or the configured path', () => {
  const idMatch = { id: 'by-id', modelId: 'main' };
  const pathMatch = { id: 'by-path', modelPath: '/models/main.gguf' };
  const other = { id: 'other' };
  expect(modelRunners({ id: 'main', targetPath: '/models/main.gguf' }, [idMatch, pathMatch, other])).toEqual([idMatch, pathMatch]);
  expect(modelRunners({ id: 'main' }, [other])).toEqual([]);
});

test('expires finished task notes ten seconds after the core timestamps them', () => {
  expect(modelTaskPath('main')).toBe('models.main.download');
  expect(runtimeTaskPath('linux-vulkan')).toBe('runtimeInstalls.linux-vulkan');
  const updatedAt = '2026-11-20T12:00:00Z';
  expect(modelNoteDeadline({ status: 'completed', updatedAt })).toBe(Date.parse(updatedAt) + 10_000);
  expect(modelNoteDeadline({ status: 'running', updatedAt })).toBeUndefined();
  expect(modelNoteDeadline({ status: 'completed' })).toBeUndefined();
});

test('carries the runtime action and missing prerequisites from candidate inventory', () => {
  expect(runtimeInstallAction({ installed: true })).toBe('Update');
  expect(runtimeInstallAction({ installed: false })).toBe('Install');
  expect(runtimeInstallAction({ installed: false, unavailableReason: 'Requires glibc 2.27+' })).toBeUndefined();
  expect(runtimePrerequisites({ missingPrerequisites: ['a CUDA driver', 'Vulkan'] })).toBe('a CUDA driver, Vulkan');
});

test('selects only an unselected installed candidate with an installed peer in the same runtime', () => {
  const cpu = { key: 'cpu', kind: 'llamacpp', installed: true, selected: true };
  const vulkan = { ...cpu, key: 'vulkan', selected: false };
  const cuda = { ...vulkan, key: 'cuda', installed: false };
  const unavailable = { ...cuda, key: 'old-cuda', unavailableReason: 'Requires a newer driver' };
  const liteRT = { ...vulkan, key: 'litert', kind: 'litert' };
  const candidates = [cpu, liteRT, vulkan, cuda, unavailable];

  expect(libraryRuntimeCandidates(candidates, 'llamacpp')).toEqual({
    installed: 2,
    rows: [
      { candidate: cpu, status: 'Installed', canSelect: false },
      { candidate: vulkan, status: 'Installed', canSelect: true },
      { candidate: cuda, status: 'Not installed', canSelect: false },
      { candidate: unavailable, status: 'Unavailable', canSelect: false },
    ],
  });
  expect(libraryRuntimeCandidates(candidates, 'litert')).toEqual({
    installed: 1,
    rows: [{ candidate: liteRT, status: 'Installed', canSelect: false }],
  });
  expect(libraryRuntimeCandidates(candidates, 'other')).toEqual({ installed: 0, rows: [] });
});

describe('resources API', () => {
  test('manual and native-selected paths use the same typed mutation', async () => {
    const calls = [];
    await updateHost(api(calls), 'modelFolder', '/Users/me/Models');
    expect(calls[0].path).toBe('/g0litellama/v1/host-configuration');
    expect(JSON.parse(calls[0].init.body)).toEqual({ modelFolder: '/Users/me/Models' });
  });

  test('credentials stay out of requests and Nextcloud remains per-download', async () => {
    const calls = [];
    await downloadModel(api(calls), 'model-a');
    await downloadModel(api(calls), 'model-b', 'https://cloud.example/s/public-token');
    expect(JSON.parse(calls[0].init.body)).toEqual({ id: 'model-a', source: { type: 'huggingface' } });
    expect(JSON.parse(calls[1].init.body)).toEqual({ id: 'model-b', source: { type: 'nextcloud', publicShareUrl: 'https://cloud.example/s/public-token' } });
  });

  test('resource task and model filters converge from shared task state', () => {
    const tasks = [
      { id: 'new-failure', kind: 'modelDownload', status: 'failed', statePath: 'models.a.download', progress: { message: 'stale progress' }, error: 'actionable failure', updatedAt: '2026-07-22T12:00:00Z' },
      { id: 'old-failure', kind: 'modelDownload', status: 'failed', statePath: 'models.a.download', updatedAt: '2026-07-22T11:00:00Z' },
    ];
    expect(resourceTask(tasks, 'models.a.download')?.id).toBe('new-failure');
    expect(resourceTaskDetail(tasks[0])).toBe('actionable failure');
    const model = { id: 'a', repo: 'org/repo', filename: 'A.gguf', targetPath: '/models/A.gguf', required: true, source: 'huggingface', sha256: '', role: 'embedding', runtime: 'llamacpp', variant: 'Q4', state: 'missing' };
    expect(modelMatches(model, 'repo q4', 'embedding', 'llamacpp', 'missing')).toBe(true);
    expect(formatBytes(2 * 1024 ** 3)).toBe('2.0 GiB');
  });
});
