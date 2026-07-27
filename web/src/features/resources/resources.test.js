import { describe, expect, test } from 'bun:test';

import { downloadModel, formatBytes, modelMatches, resourceTask, resourceTaskDetail, updateHost } from './resources';

const api = (calls) => ({ request: async (path, init) => { calls.push({ path, init }); return {}; } });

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
      { id: 'new-failure', status: 'failed', statePath: 'models.a.download', progress: { message: 'stale progress' }, error: 'actionable failure', updatedAt: '2026-07-22T12:00:00Z' },
      { id: 'old-failure', status: 'failed', statePath: 'models.a.download', updatedAt: '2026-07-22T11:00:00Z' },
    ];
    expect(resourceTask(tasks, 'models.a.download')?.id).toBe('new-failure');
    expect(resourceTaskDetail(tasks[0])).toBe('actionable failure');
    const model = { id: 'a', repo: 'org/repo', filename: 'A.gguf', role: 'embedding', runtime: 'llamacpp', variant: 'Q4', state: 'missing' };
    expect(modelMatches(model, 'repo q4', 'embedding', 'llamacpp', 'missing')).toBe(true);
    expect(formatBytes(2 * 1024 ** 3)).toBe('2.0 GiB');
  });
});
