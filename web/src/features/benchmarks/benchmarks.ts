import type { ApiClient } from '../../lib/api';
import type { Task } from '../../lib/workspace';

export const benchmarkRoles = ['main', 'embedding', 'reranking'] as const;
export type BenchmarkRole = (typeof benchmarkRoles)[number];
export type BenchmarkSort = 'query' | 'rank';
export type BenchmarkDirection = 'ascending' | 'descending';
export type EmbeddingBenchmarkFormat = 'plain' | 'retrieval';
export type EmbeddingBenchmarkFamily = 'qwen' | 'gemma';

export interface EmbeddingBenchmarkOptions {
  format: EmbeddingBenchmarkFormat;
  modelFamily?: EmbeddingBenchmarkFamily;
}

export interface BenchmarkCase {
  query: string;
  relevantDocument: number;
  rank: number;
}

export interface BenchmarkReport {
  runnerId: string;
  role: BenchmarkRole;
  format?: EmbeddingBenchmarkFormat;
  modelFamily?: EmbeddingBenchmarkFamily | 'unknown';
  durationMs: number;
  throughput: number;
  throughputUnit: string;
  p50Ms: number;
  p95Ms: number;
  hitAt1: number;
  recallAt3: number;
  mrr: number;
  ndcgAt10: number;
  cases: BenchmarkCase[];
}

export interface BenchmarkResult {
  taskId: string;
  report: BenchmarkReport;
}

export interface BenchmarkRead {
  task?: Task;
  result?: BenchmarkResult;
}

export interface BenchmarkStart {
  actionId: string;
  taskId: string;
  revision: number;
}

export async function startBenchmark(api: ApiClient, runnerId: string, role: BenchmarkRole, embedding?: EmbeddingBenchmarkOptions): Promise<BenchmarkStart> {
  return api.request<BenchmarkStart>('/g0litellama/v1/benchmarks', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ runnerId, role, ...embedding }),
  });
}

export async function readBenchmark(api: ApiClient, taskId = '', { signal, caseLimit }: { signal?: AbortSignal; caseLimit?: number } = {}): Promise<BenchmarkRead> {
  const value = await api.request<unknown>(taskId === ''
    ? '/g0litellama/v1/benchmarks'
    : `/g0litellama/v1/benchmarks/${encodeURIComponent(taskId)}`, { signal });
  return normalizeBenchmarkRead(value, caseLimit);
}

export function filterAndSortCases(
  cases: readonly BenchmarkCase[],
  query: string,
  sort: BenchmarkSort,
  direction: BenchmarkDirection,
): BenchmarkCase[] {
  const term = query.trim().toLowerCase();
  const multiplier = direction === 'ascending' ? 1 : -1;
  return cases
    .filter((item) => term === '' || item.query.toLowerCase().includes(term)
      || (item.rank === 0 ? 'miss' : String(item.rank)).includes(term))
    .sort((left, right) => multiplier * (sort === 'rank'
      ? (left.rank === 0 ? Number.POSITIVE_INFINITY : left.rank)
        - (right.rank === 0 ? Number.POSITIVE_INFINITY : right.rank)
        || left.query.localeCompare(right.query)
      : left.query.localeCompare(right.query)));
}

export function benchmarkSortChoice(sort: BenchmarkSort, direction: BenchmarkDirection, next: BenchmarkSort) {
  return { sort: next, direction: sort === next && direction === 'ascending' ? 'descending' : 'ascending' } as const;
}

export function formatMilliseconds(value: number): string {
  return value < 1000 ? `${value.toFixed(value < 10 ? 1 : 0)} ms` : `${(value / 1000).toFixed(2)} s`;
}

function normalizeBenchmarkRead(value: unknown, caseLimit?: number): BenchmarkRead {
  const source = record(value);
  const task = normalizeTask(source?.task);
  const resultSource = record(source?.result);
  const reportSource = record(resultSource?.report);
  const taskId = text(resultSource?.taskId);
  const role = text(reportSource?.role);
  const format = reportSource?.format;
  const modelFamily = reportSource?.modelFamily;
  const cases = Array.isArray(reportSource?.cases) ? reportSource.cases.slice(0, caseLimit).map(normalizeCase) : [];
  const completeMetrics = ['durationMs', 'throughput', 'p50Ms', 'p95Ms', 'hitAt1', 'recallAt3', 'mrr', 'ndcgAt10']
    .every((key) => typeof reportSource?.[key] === 'number' && Number.isFinite(reportSource[key]));
  const report = taskId !== '' && isRole(role) && cases.length > 0 && completeMetrics ? {
    runnerId: text(reportSource?.runnerId),
    role,
    ...(format === 'plain' || format === 'retrieval' ? { format } : {}),
    ...(modelFamily === 'qwen' || modelFamily === 'gemma' || modelFamily === 'unknown' ? { modelFamily } : {}),
    durationMs: finite(reportSource?.durationMs),
    throughput: finite(reportSource?.throughput),
    throughputUnit: text(reportSource?.throughputUnit),
    p50Ms: finite(reportSource?.p50Ms),
    p95Ms: finite(reportSource?.p95Ms),
    hitAt1: ratio(reportSource?.hitAt1),
    recallAt3: ratio(reportSource?.recallAt3),
    mrr: ratio(reportSource?.mrr),
    ndcgAt10: ratio(reportSource?.ndcgAt10),
    cases,
  } satisfies BenchmarkReport : undefined;
  return {
    ...(task === undefined ? {} : { task }),
    ...(report === undefined ? {} : { result: { taskId, report } }),
  };
}

function normalizeTask(value: unknown): Task | undefined {
  const source = record(value);
  const id = text(source?.id);
  if (id === '') return undefined;
  const progress = record(source?.progress);
  return {
    id,
    kind: text(source?.kind),
    status: text(source?.status),
    statePath: text(source?.statePath),
    summary: text(source?.summary),
    error: text(source?.error),
    progress: {
      percent: finite(progress?.percent),
      completed: integer(progress?.completed),
      total: integer(progress?.total),
      message: text(progress?.message),
    },
  };
}

function normalizeCase(value: unknown): BenchmarkCase {
  const source = record(value);
  return { query: text(source?.query), relevantDocument: integer(source?.relevantDocument), rank: integer(source?.rank) };
}

function record(value: unknown): Record<string, unknown> | undefined {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}
function text(value: unknown): string { return typeof value === 'string' ? value : ''; }
function finite(value: unknown): number { return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : 0; }
function integer(value: unknown): number { return Number.isInteger(value) && (value as number) >= 0 ? value as number : 0; }
function ratio(value: unknown): number { return Math.min(1, finite(value)); }
function isRole(value: string): value is BenchmarkRole { return benchmarkRoles.some((role) => role === value); }
