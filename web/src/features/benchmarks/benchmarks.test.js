import { describe, expect, test } from 'bun:test';

import {
  benchmarkSortChoice,
  filterAndSortCases,
  formatMilliseconds,
  readBenchmark,
  startBenchmark,
} from './benchmarks';

describe('benchmark workspace contracts', () => {
  test('uses typed start/read routes and explicit duration units', async () => {
    const calls = [];
    const cases = Array.from({ length: 13 }, (_, index) => ({ query: `query ${index}`, relevantDocument: index, rank: 13 - index }));
    const api = {
      /** @returns {Promise<any>} */
      async request(path, init = {}) {
      calls.push({ path, method: init.method ?? 'GET', body: init.body ? JSON.parse(init.body) : undefined });
      if (init.method === 'POST') return { actionId: 'a', taskId: 't', revision: 2 };
      return { task: { id: 't', kind: 'benchmark', status: 'completed', progress: { completed: 12, total: 12, percent: 100 } }, result: {
        taskId: 't', report: { runnerId: 'rank', role: 'reranking', durationMs: 1250, throughput: 230.5,
          throughputUnit: 'docs/s', p50Ms: 10, p95Ms: 20, hitAt1: 1, recallAt3: 1, mrr: 1, ndcgAt10: 1, cases },
      } };
    } };
    expect(await startBenchmark(api, 'rank', 'reranking')).toMatchObject({ taskId: 't' });
    const read = await readBenchmark(api, 't/slash');
    expect(read.result.report).toMatchObject({ durationMs: 1250, p50Ms: 10, throughputUnit: 'docs/s' });
    expect(read.result.report.cases).toEqual(cases);
    expect(read.task.progress).toMatchObject({ completed: 12, total: 12 });
    expect(calls).toEqual([
      { path: '/g0litellama/v1/benchmarks', method: 'POST', body: { runnerId: 'rank', role: 'reranking' } },
      { path: '/g0litellama/v1/benchmarks/t%2Fslash', method: 'GET', body: undefined },
    ]);
    expect(formatMilliseconds(1250)).toBe('1.25 s');
    expect((await readBenchmark(api, '', { caseLimit: 12 })).result.report.cases).toEqual(cases.slice(0, 12));
  });

  test('rejects partial final metrics and sorts/filter rows independently of color', async () => {
    const api = {
      /** @returns {Promise<any>} */
      async request() { return { result: { taskId: 't', report: { role: 'main', cases: [{ query: 'partial', rank: 1 }] } } }; } };
    expect((await readBenchmark(api)).result).toBeUndefined();
    const rows = [
      { query: 'Zulu question', relevantDocument: 2, rank: 1 },
      { query: 'Alpha question', relevantDocument: 1, rank: 3 },
      { query: 'Lost result', relevantDocument: 0, rank: 0 },
    ];
    expect(filterAndSortCases(rows, '', 'rank', 'ascending').map(({ rank }) => rank)).toEqual([1, 3, 0]);
    expect(filterAndSortCases(rows, 'miss', 'rank', 'ascending').map(({ rank }) => rank)).toEqual([0]);
    expect(filterAndSortCases(rows, 'alpha', 'query', 'descending').map(({ query }) => query)).toEqual(['Alpha question']);
    expect(benchmarkSortChoice('rank', 'ascending', 'rank')).toEqual({ sort: 'rank', direction: 'descending' });
    expect(benchmarkSortChoice('rank', 'descending', 'rank')).toEqual({ sort: 'rank', direction: 'ascending' });
    expect(benchmarkSortChoice('rank', 'descending', 'query')).toEqual({ sort: 'query', direction: 'ascending' });
  });

  test('sends embedding options and reads the effective format and family', async () => {
    const api = {
      /** @returns {Promise<any>} */
      async request(_path, init) {
        if (init.method === 'POST') {
          expect(JSON.parse(init.body)).toEqual({
            runnerId: 'local', role: 'embedding', format: 'retrieval', modelFamily: 'qwen',
          });
          return { actionId: 'a', taskId: 't', revision: 2 };
        }
        return { result: {
          taskId: 't', report: {
            runnerId: 'local', role: 'embedding', format: 'retrieval', modelFamily: 'qwen',
            durationMs: 1, throughput: 2, throughputUnit: 'texts/s', p50Ms: 1, p95Ms: 1,
            hitAt1: 1, recallAt3: 1, mrr: 1, ndcgAt10: 1, cases: [{ query: 'query', relevantDocument: 0, rank: 1 }],
          },
        } };
      },
    };
    expect(await startBenchmark(api, 'local', 'embedding', { format: 'retrieval', modelFamily: 'qwen' }))
      .toMatchObject({ taskId: 't' });
    expect((await readBenchmark(api, 't')).result.report).toMatchObject({ format: 'retrieval', modelFamily: 'qwen' });
  });
});
