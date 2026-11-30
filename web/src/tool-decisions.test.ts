import { expect, test } from 'bun:test';
import type { BenchmarkResult } from '@/features/benchmarks/benchmarks';
import { createApiClient } from '@/lib/api/client';
import type { Runner, Task } from '@/lib/workspace';
import { benchmarkResult, benchmarkRunnerForRole, benchmarkRunnerNotice, benchmarkRunnerSelection, benchmarkTaskId, benchmarkTaskState,
  embeddingInputState, rankDocuments, requestRerank, rerankSubmission, toolRunnerRoles, toolRunnerSelection, toolRunnerState } from './tool-decisions';
import { clearTools, setBenchmark, setDecisions, setEmbedding, setRerank, useTools } from './tool-store';

const main: Runner = { id: 'main/tool', role: 'main', runtime: 'litert', backend: 'cpu', modelId: 'main-model',
  launch: true, state: 'running', health: 'degraded' };
const embedding: Runner = { ...main, id: 'embed', role: 'embedding' };
const reranker: Runner = { ...main, id: 'rank', role: 'reranking' };
const decision: Runner = { ...main, id: 'judge', role: 'decision', runtime: 'llamacpp', capabilities: { decisions: 'true' } };

test('one picker lists compatible managed usable runners and retains its selection when it cannot use it', () => {
  const stopped = { ...main, id: 'stopped', state: 'stopped', health: 'healthy' };
  const runners = [main, embedding, reranker, decision, stopped,
    { ...main, id: 'unhealthy', health: 'failed' },
    { ...main, id: 'external', launch: false },
  ];
  expect(toolRunnerSelection(runners, toolRunnerRoles('Embeddings').roles, '').candidates).toEqual([embedding]);
  expect(toolRunnerSelection(runners, toolRunnerRoles('Rerank').roles, reranker.id)).toMatchObject({ candidates: [main, reranker], selected: reranker });
  expect(toolRunnerSelection(runners, toolRunnerRoles('Benchmark').roles, 'missing')).toMatchObject({ candidates: [main], retained: 'missing' });
  const retained = toolRunnerSelection(runners, ['main'], stopped.id);
  expect(retained).toEqual({ candidates: [main], selected: undefined, retained: stopped.id, unavailable: stopped });
  expect(toolRunnerState(retained.unavailable)).toBe('stopped');
  expect(toolRunnerState()).toBe('unavailable');
  expect(toolRunnerState({ ...main, health: 'failed' })).toBe('unhealthy');
  expect(toolRunnerSelection(runners, toolRunnerRoles('Benchmark', 'reranking').roles, '').candidates).toEqual([main, reranker]);
  expect(toolRunnerRoles('Embeddings').launchRole).toBe('embedding');
  expect(toolRunnerRoles('Rerank').launchRole).toBe('reranking');
  expect(toolRunnerSelection(runners, toolRunnerRoles('Decisions').roles, '')).toMatchObject({ candidates: [decision], selected: decision });
  expect(toolRunnerRoles('Benchmark', 'embedding').launchRole).toBe('embedding');
  expect(toolRunnerSelection([], ['main'], '')).toMatchObject({ candidates: [], retained: '' });
});

test('Decision retains a runner that loses the upstream capability but offers only capable llama.cpp runners', () => {
  const degraded = { ...decision, capabilities: {} };
  const liteRT = { ...decision, id: 'lite', runtime: 'litert' };
  const selected = toolRunnerSelection([degraded, liteRT], toolRunnerRoles('Decisions').roles, decision.id);
  expect(selected).toEqual({ candidates: [], selected: undefined, retained: decision.id, unavailable: degraded });
  expect(toolRunnerState(selected.unavailable)).toBe('not ready');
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

test('rerank forwards an abort signal to the request', async () => {
  const controller = new AbortController();
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async (_url, init) => {
    expect(init?.signal).toBe(controller.signal);
    init?.signal?.throwIfAborted();
    throw new Error('The request remained active.');
  } });
  controller.abort();
  await expect(requestRerank(api, main, { query: 'query', documents: ['one', 'two'], topN: '' }, controller.signal))
    .rejects.toHaveProperty('name', 'AbortError');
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
  expect(benchmarkRunnerSelection([embedding, main], undefined, '', previous)).toMatchObject({ role: 'main', selected: main });
  expect(benchmarkRunnerSelection([embedding, main], 'embedding', embedding.id, previous)).toMatchObject({
    role: 'embedding', launchRole: 'embedding', selected: embedding,
  });
  expect(benchmarkRunnerSelection([main], undefined, '', undefined)).toMatchObject({ role: 'main', selected: main });
  expect(benchmarkRunnerForRole([main], main.id, 'reranking')).toBe(main.id);
  expect(benchmarkRunnerForRole([main], main.id, 'embedding')).toBe('');
});

test('a benchmark chooses a stored receipt and becomes idle when that task is gone', () => {
  const task: Task = { id: 'latest', kind: 'benchmark', status: 'running' };
  const latest = { task };
  expect(benchmarkTaskId(latest, 'receipt')).toBe('receipt');
  expect(benchmarkTaskId(latest, undefined)).toBe(task.id);
  expect(benchmarkTaskState(latest, 'receipt', undefined, false)).toEqual({ task: undefined, active: true });
  expect(benchmarkTaskState(latest, 'receipt', undefined, true)).toEqual({ task: undefined, active: false });
  expect(benchmarkTaskState(latest, task.id, undefined, false)).toEqual({ task, active: true });
  const completed = { ...task, status: 'completed' };
  expect(benchmarkTaskState(latest, task.id, completed, false)).toEqual({ task: completed, active: false });
  expect(benchmarkTaskState(undefined, undefined, undefined, false).active).toBe(false);
});

test('a Factory Reset clears Tools and aborts requests from the cleared state', () => {
  const embedding = new AbortController();
  const rerank = new AbortController();
  const decisions = new AbortController();
  setEmbedding({ text: 'Draft', controller: embedding });
  setRerank({ query: 'Draft', controller: rerank });
  setDecisions({ state: 'Draft', controller: decisions });
  setBenchmark({ starting: true, taskId: 'benchmark' });
  clearTools();
  expect(embedding.signal.aborted).toBe(true);
  expect(rerank.signal.aborted).toBe(true);
  expect(decisions.signal.aborted).toBe(true);
  expect(useTools.getState()).toEqual(useTools.getInitialState());
});
