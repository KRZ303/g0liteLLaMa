import type { BenchmarkRead, BenchmarkResult, BenchmarkRole } from '@/features/benchmarks/benchmarks';
import { validateEmbeddingInput } from '@/features/embeddings/embeddings';
import { resourceTaskActive } from '@/features/resources/resources';
import { runnerUsable } from '@/features/runners/runners';
import type { ApiClient } from '@/lib/api/client';
import type { InputModality, Runner, Task } from '@/lib/workspace';

export const toolTabs = ['Embeddings', 'Rerank', 'Decisions', 'Benchmark'] as const;
export type ToolTab = (typeof toolTabs)[number];

export function toolRunnerRoles(tab: ToolTab, benchmarkRole: BenchmarkRole = 'main') {
  const toolRoles = { Embeddings: 'embedding', Rerank: 'reranking', Decisions: 'decision', Benchmark: benchmarkRole } as const;
  const launchRole = toolRoles[tab];
  return { launchRole, roles: launchRole === 'reranking' ? ['reranking', 'main'] : [launchRole] };
}

export function toolRunnerSelection(runners: readonly Runner[], roles: readonly string[], selectedId: string) {
  const candidates = runners.filter((runner) => runnerUsable(runner) && roles.includes(runner.role) &&
    (runner.role !== 'decision' || (runner.runtime === 'llamacpp' && runner.capabilities?.decisions === 'true')));
  const selected = selectedId ? candidates.find(({ id }) => id === selectedId) : candidates[0];
  return { candidates, selected, retained: selectedId && !selected ? selectedId : '',
    unavailable: selectedId && !selected ? runners.find(({ id }) => id === selectedId) : undefined };
}

export function toolRunnerState(runner?: Runner) {
  if (runner?.state === 'running' && runner.launch) return runner.health === 'failed' ? 'unhealthy' : 'not ready';
  return runner?.state ?? 'unavailable';
}

export function embeddingInputState(text: string, files: readonly Pick<File, 'name' | 'type' | 'size'>[], modalities: readonly InputModality[]) {
  if (text.trim() === '' && files.length === 0) return { ready: false };
  try {
    validateEmbeddingInput(text, files, modalities);
    return { ready: true };
  } catch (error) {
    return { ready: false, error: (error as Error).message };
  }
}

type RerankInput = { query: string; documents: readonly string[]; topN: string };
export type RankedDocument = { document: string; position: number; score: number };

export function rerankSubmission({ query, documents, topN }: RerankInput) {
  const populated = documents.flatMap((document, index) => document.trim() === '' ? [] : [{ document, position: index + 1 }]);
  const limit = topN === '' ? undefined : Number(topN);
  const error = limit !== undefined && (!Number.isSafeInteger(limit) || limit < 1 || limit > populated.length)
    ? 'Top N must be a whole number between 1 and the number of documents.' : undefined;
  return { populated, limit, error, ready: query.trim() !== '' && populated.length >= 2 && !error };
}

export function rankDocuments(value: unknown, documents: readonly Omit<RankedDocument, 'score'>[]): RankedDocument[] {
  const results = (value as { results?: unknown } | null)?.results;
  if (!Array.isArray(results) || results.length === 0) throw new Error('The runner did not return a ranking.');
  const seen = new Set<number>();
  return results.map((result) => {
    const { index, relevance_score: score } = result ?? {};
    const document = Number.isInteger(index) ? documents[index] : undefined;
    if (document === undefined || seen.has(index) || !Number.isFinite(score)) throw new Error('The runner returned an invalid ranking.');
    seen.add(index);
    return { ...document, score };
  }).sort((left, right) => right.score - left.score || left.position - right.position);
}

export async function requestRerank(api: ApiClient, runner: Runner, input: RerankInput, signal?: AbortSignal): Promise<RankedDocument[]> {
  const { populated, limit, ready, error } = rerankSubmission(input);
  if (!runner.modelId?.trim()) throw new Error('The selected runner has no model identity.');
  if (!ready) throw new Error(error ?? 'Enter a query and at least two documents.');
  const response = await api.request(`/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/rerank`, {
    method: 'POST',
    signal,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ model: runner.modelId, query: input.query, documents: populated.map(({ document }) => document), top_n: limit }),
  });
  return rankDocuments(response, populated);
}

export function benchmarkTaskId(latest: BenchmarkRead | undefined, storedId: string | undefined) {
  return storedId ?? latest?.task?.id ?? latest?.result?.taskId;
}

export function benchmarkTaskState(latest: BenchmarkRead | undefined, taskId: string | undefined, observed: Task | undefined, missing: boolean) {
  const task = missing ? undefined : observed ?? (latest?.task?.id === taskId ? latest?.task : undefined);
  const active = !missing && taskId !== undefined && (task === undefined || resourceTaskActive(task));
  return { task, active };
}

export function benchmarkRunnerSelection(runners: readonly Runner[], roleChoice: BenchmarkRole | undefined,
  runnerId: string, result: BenchmarkResult | undefined) {
  const role = roleChoice ?? result?.report.role ?? 'main';
  const { roles, launchRole } = toolRunnerRoles('Benchmark', role);
  const preferred = roleChoice ? runnerId : result?.report.runnerId ?? runnerId;
  return { role, launchRole, preferred, ...toolRunnerSelection(runners, roles, preferred) };
}

export function benchmarkRunnerForRole(runners: readonly Runner[], runnerId: string, role: BenchmarkRole) {
  const { roles } = toolRunnerRoles('Benchmark', role);
  return runners.some(({ id, role }) => id === runnerId && roles.includes(role)) ? runnerId : '';
}

export function benchmarkResult(latest: BenchmarkRead | undefined, detail: BenchmarkRead | undefined,
  taskId: string | undefined, previous: BenchmarkResult | undefined) {
  return [detail?.result, latest?.result].find((result) => result && result.taskId === taskId) ?? previous;
}

export function benchmarkRunnerNotice(result: BenchmarkResult | undefined, runners: readonly Runner[]) {
  if (!result) return undefined;
  const { runnerId } = result.report;
  const runner = runners.find(({ id }) => id === runnerId);
  if (runner?.state !== 'running') return `${runnerId} is not running.`;
  if (!runnerUsable(runner)) return `${runnerId} is no longer usable.`;
}
