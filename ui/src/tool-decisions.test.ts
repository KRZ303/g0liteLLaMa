import { expect, test } from 'bun:test';
import type { BenchmarkResult } from '@shared/features/benchmarks/benchmarks';
import { createApiClient } from '@shared/lib/api/client';
import type { Runner } from '@shared/lib/workspace';
import { benchmarkResult, benchmarkRunnerNotice, embeddingInputState, rankDocuments, requestRerank,
  rerankSubmission, toolRunnerRoles, toolRunnerSelection } from './tool-decisions';

const main: Runner = { id: 'main/tool', role: 'main', runtime: 'litert', backend: 'cpu', modelId: 'main-model',
  launch: true, state: 'running', health: 'degraded' };
const embedding: Runner = { ...main, id: 'embed', role: 'embedding' };
const reranker: Runner = { ...main, id: 'rank', role: 'reranking' };

test('one picker keeps only compatible managed usable runners and preserves a valid explicit selection', () => {
  const runners = [main, embedding, reranker,
    { ...main, id: 'unhealthy', health: 'failed' }, { ...main, id: 'stopped', state: 'stopped', health: 'healthy' },
    { ...main, id: 'external', launch: false },
  ];
  expect(toolRunnerSelection(runners, toolRunnerRoles('Embeddings').roles, '').candidates).toEqual([embedding]);
  expect(toolRunnerSelection(runners, toolRunnerRoles('Rerank').roles, reranker.id)).toEqual({ candidates: [main, reranker], selected: reranker });
  expect(toolRunnerSelection(runners, toolRunnerRoles('Benchmark').roles, 'missing')).toEqual({ candidates: [main], selected: main });
  expect(toolRunnerSelection(runners, toolRunnerRoles('Benchmark', 'reranking').roles, '').candidates).toEqual([main, reranker]);
  expect(toolRunnerRoles('Embeddings').launchRole).toBe('embedding');
  expect(toolRunnerRoles('Rerank').launchRole).toBe('reranking');
  expect(toolRunnerRoles('Benchmark', 'embedding').launchRole).toBe('embedding');
  expect(toolRunnerSelection([], ['main'], '')).toEqual({ candidates: [], selected: undefined });
});

test('embedding readiness suppresses empty-input errors and revalidates on modality changes', () => {
  const png = { name: 'fixture.png', type: 'image/png', size: 42 };
  expect(embeddingInputState(' ', [], ['text'])).toEqual({ ready: false });
  expect(embeddingInputState('text', [png], ['text', 'image'])).toEqual({ ready: true });
  expect(embeddingInputState('text', [png], ['text'])).toEqual({ ready: false,
    error: 'fixture.png: the selected model does not support image input.' });
});

test('rerank validates the query, document count, and optional finite integer limit', () => {
  const input = { query: 'query', documents: ['first', ' ', 'third'], topN: '' };
  expect(rerankSubmission(input)).toMatchObject({ ready: true, populated: [{ document: 'first', position: 1 }, { document: 'third', position: 3 }] });
  expect(rerankSubmission({ ...input, query: ' ' }).ready).toBe(false);
  expect(rerankSubmission({ ...input, documents: ['one', ''] }).ready).toBe(false);
  for (const topN of ['0', '-1', '3', '1.2', 'Infinity']) {
    expect(rerankSubmission({ ...input, topN })).toMatchObject({ ready: false, error: expect.stringContaining('Top N') });
  }
  expect(rerankSubmission({ ...input, topN: '2' })).toMatchObject({ ready: true, limit: 2 });
});

test('rerank sends the selected model and optional limit and keeps the source positions after sorting scores', async () => {
  const requests: { path: string; method?: string; body: unknown }[] = [];
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async (url, init) => {
    requests.push({ path: new URL(String(url)).pathname, method: init?.method, body: JSON.parse(String(init?.body)) });
    return Response.json({ results: [{ index: 0, relevance_score: 0.25 }, { index: 1, relevance_score: 0.82 }] });
  } });
  const input = { query: ' exact query ', documents: [' first ', ' ', 'third'], topN: '' };
  const ordered = [{ document: 'third', position: 3, score: 0.82 }, { document: ' first ', position: 1, score: 0.25 }];
  expect(await requestRerank(api, main, input)).toEqual(ordered);
  expect(await requestRerank(api, main, { ...input, topN: '2' })).toEqual(ordered);
  await expect(requestRerank(api, { ...main, modelId: undefined }, input)).rejects.toThrow('no model identity');
  await expect(requestRerank(api, main, { ...input, query: '' })).rejects.toThrow('at least two documents');
  expect(requests).toEqual([
    { path: '/g0litellama/v1/runners/main%2Ftool/rerank', method: 'POST', body: { model: 'main-model', query: ' exact query ', documents: [' first ', 'third'] } },
    { path: '/g0litellama/v1/runners/main%2Ftool/rerank', method: 'POST', body: { model: 'main-model', query: ' exact query ', documents: [' first ', 'third'], top_n: 2 } },
  ]);
});

test('ranking rejects invalid indexes, duplicates, and nonfinite scores and preserves order for a tie', () => {
  const documents = [{ document: 'one', position: 1 }, { document: 'two', position: 2 }];
  const hit = { index: 0, relevance_score: 0.5 };
  expect(rankDocuments({ results: [{ ...hit, index: 1 }, hit] }, documents).map(({ position }) => position)).toEqual([1, 2]);
  for (const results of [[hit, hit], [{ ...hit, index: 3 }], [{ ...hit, relevance_score: Infinity }], [null]]) {
    expect(() => rankDocuments({ results }, documents)).toThrow('invalid ranking');
  }
  expect(() => rankDocuments({ results: [] }, documents)).toThrow('did not return a ranking');
});

test('a benchmark displays only the matching new report and retains its last result if the next task fails', () => {
  const previous: BenchmarkResult = { taskId: 'previous', report: {
    runnerId: main.id, role: 'main', durationMs: 20, throughput: 42, throughputUnit: 'docs/s', p50Ms: 7,
    p95Ms: 10, hitAt1: 1, recallAt3: 1, mrr: 1, ndcgAt10: 1, cases: [],
  } };
  const current = { ...previous, taskId: 'current' };
  expect(benchmarkResult({ result: previous }, {}, 'current', previous)).toBe(previous);
  expect(benchmarkResult({ result: previous }, { result: current }, 'current', previous)).toBe(current);
  expect(benchmarkResult({}, undefined, 'current', previous)).toBe(previous);
  expect(benchmarkRunnerNotice(previous, [main])).toBeUndefined();
  expect(benchmarkRunnerNotice(previous, [{ ...main, health: 'unknown' }])).toBe('main/tool is no longer usable.');
  expect(benchmarkRunnerNotice(previous, [{ ...main, state: 'stopped' }])).toBe('main/tool is not running.');
  expect(benchmarkRunnerNotice(previous, [])).toBe('main/tool is not running.');
});
