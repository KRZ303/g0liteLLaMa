import { expect, test } from 'bun:test';
import { createApiClient } from '../../lib/api/client';
import type { Model, Runner } from '../../lib/workspace';
import {
  MAX_EMBEDDING_BYTES,
  eligibleEmbeddingRunners,
  embeddingFileTypes,
  embeddingModalities,
  requestEmbedding,
  validateEmbeddingInput,
} from './embeddings';

const runner: Runner = {
  id: 'embedding/one', runtime: 'llamacpp', role: 'embedding', modelId: 'embeddinggemma2-gguf',
  launch: true, state: 'running', health: 'healthy', backend: 'metal',
};
const png = { name: 'image.png', type: 'image/png', size: 4 };
const all = ['text', 'image', 'audio', 'video'] as const;

test('the picker accepts only the MIME types enabled by the selected model', () => {
  expect(embeddingFileTypes(['text'])).toBe('');
  expect(embeddingFileTypes(['text', 'image'])).toBe('image/png,image/jpeg');
  expect(embeddingFileTypes(all)).toBe('image/png,image/jpeg,audio/wav,audio/x-wav,video/mp4');
});

test('embedding runners require managed, running embedding role and usable health', () => {
  expect(eligibleEmbeddingRunners([
    runner, { ...runner, id: 'degraded', health: 'degraded' },
    { ...runner, id: 'external', launch: false }, { ...runner, role: 'main' },
    { ...runner, state: 'stopped' }, { ...runner, health: 'unknown' },
  ]).map(({ id }) => id)).toEqual(['embedding/one', 'degraded']);
});

test('model metadata narrows known runtime modalities and keeps other models text-only', () => {
  expect(embeddingModalities(runner, [])).toEqual(['text']);
  const model: Model = {
    id: runner.modelId!, runtime: runner.runtime, role: 'embedding', state: 'present', required: false,
    inputModalities: ['text', 'image'],
  };
  expect(embeddingModalities(runner, [model])).toEqual(['text', 'image']);
  expect(embeddingModalities(runner, [{ ...model, inputModalities: [...all] }])).toEqual([...all]);
  const qwen = 'qwen3-vl-embedding-2b-gguf';
  expect(embeddingModalities({ ...runner, modelId: qwen }, [{ ...model, id: qwen, inputModalities: [...all] }])).toEqual(['text', 'image', 'video']);
  expect(embeddingModalities({ ...runner, runtime: 'litert', modelId: 'embeddinggemma2-litert' }, [{ ...model, runtime: 'litert', id: 'embeddinggemma2-litert', inputModalities: [...all] }])).toEqual(['text', 'image', 'audio']);
  for (const [id, supported] of [
    ['embeddinggemma2-270m-litert', ['text']],
    ['embeddinggemma2-440m-litert', ['text', 'image']],
  ] as const) {
    const selected = { ...runner, runtime: 'litert', modelId: id };
    expect(embeddingModalities(selected, [])).toEqual(['text']);
    expect(embeddingModalities(selected, [{ ...model, runtime: 'litert', id, inputModalities: [...all] }])).toEqual([...supported]);
    expect(embeddingModalities(selected, [{ ...model, runtime: 'litert', id, inputModalities: ['text'] }])).toEqual(['text']);
  }
  expect(embeddingModalities({ ...runner, modelId: 'existing-text-model' }, [])).toEqual(['text']);
});

test('input validation bounds decoded bytes, text bytes, and the joint part count', () => {
  expect(() => validateEmbeddingInput('', [], all)).toThrow('Enter text');
  expect(() => validateEmbeddingInput('prompt', Array(15).fill(png), all)).not.toThrow();
  expect(() => validateEmbeddingInput('prompt', Array(16).fill(png), all)).toThrow('16 parts');
  expect(() => validateEmbeddingInput('', Array(16).fill(png), all)).not.toThrow();
  expect(() => validateEmbeddingInput('é', [{ ...png, size: MAX_EMBEDDING_BYTES - 2 }], all)).not.toThrow();
  expect(() => validateEmbeddingInput('é', [{ ...png, size: MAX_EMBEDDING_BYTES - 1 }], all)).toThrow('20 MiB');
});

test('input validation rejects MIME mismatches, empty files, WebP, and unavailable modalities', () => {
  expect(() => validateEmbeddingInput('', [{ ...png, type: 'application/pdf' }], all)).toThrow('PNG, JPEG, WAV, or MP4');
  expect(() => validateEmbeddingInput('', [{ ...png, type: 'image/webp' }], all)).toThrow('PNG, JPEG, WAV, or MP4');
  expect(() => validateEmbeddingInput('', [{ ...png, size: 0 }], all)).toThrow('empty');
  expect(() => validateEmbeddingInput('', [png], ['text'])).toThrow('does not support image');
  expect(() => validateEmbeddingInput('', [{ ...png, type: 'video/mp4' }], ['text', 'image', 'audio'])).toThrow('does not support video');
});

test('text requests preserve ordinary input and use the encoded concrete runner route', async () => {
  let requested = '';
  let body: unknown;
  const api = createApiClient({
    baseOrigin: 'http://127.0.0.1:9379',
    fetch: async (url, init) => {
      requested = String(url);
      body = JSON.parse(String(init?.body));
      return Response.json({ model: 'text-model', data: [{ embedding: [0.5, -0.2] }] });
    },
  });
  expect(await requestEmbedding(api, { ...runner, modelId: 'text-model' }, [], '  exact text  ', [], new AbortController().signal))
    .toEqual({ model: 'text-model', dimensions: 2, embedding: [0.5, -0.2] });
  expect(requested).toEndWith('/g0litellama/v1/runners/embedding%2Fone/embeddings');
  expect(body).toEqual({ model: 'text-model', input: '  exact text  ', encoding_format: 'float' });
});

test('unavailable runners and aborted requests cannot forward; malformed results remain explicit', async () => {
  let calls = 0;
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async () => {
    calls += 1;
    return Response.json({ data: [{ embedding: [null] }] });
  } });
  await expect(requestEmbedding(api, { ...runner, state: 'stopped' }, [], 'text', [], new AbortController().signal)).rejects.toThrow('managed, running');
  await expect(requestEmbedding(api, { ...runner, modelId: '' }, [], 'text', [], new AbortController().signal)).rejects.toThrow('no model identity');
  const aborted = new AbortController();
  aborted.abort();
  await expect(requestEmbedding(api, runner, [], 'text', [], aborted.signal)).rejects.toThrow();
  expect(calls).toBe(0);
  await expect(requestEmbedding(api, runner, [], 'text', [], new AbortController().signal)).rejects.toThrow('one finite embedding vector');
});

test('LiteRT requests include the selected model identity', async () => {
  let body: unknown;
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async (_url, init) => {
    body = JSON.parse(String(init?.body));
    return Response.json({ data: [{ embedding: [0.5] }] });
  } });
  const selected = { ...runner, runtime: 'litert', modelId: 'embeddinggemma2-litert' };
  await requestEmbedding(api, selected, [], 'native text', [], new AbortController().signal);
  expect(body).toEqual({ model: 'embeddinggemma2-litert', input: 'native text', encoding_format: 'float' });
});
