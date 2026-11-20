import type { BenchmarkRead, BenchmarkResult, BenchmarkRole } from '@shared/features/benchmarks/benchmarks';
import { validateEmbeddingInput } from '@shared/features/embeddings/embeddings';
import { runnerUsable } from '@shared/features/runners/runners';
import type { ApiClient } from '@shared/lib/api/client';
import type { InputModality, Runner } from '@shared/lib/workspace';

export const toolTabs = ['Embeddings', 'Rerank', 'Benchmark'] as const;
export type ToolTab = (typeof toolTabs)[number];

export function toolRunnerRoles(tab: ToolTab, benchmarkRole: BenchmarkRole = 'main') {
  const launchRole = tab === 'Embeddings' ? 'embedding' : tab === 'Rerank' ? 'reranking' : benchmarkRole;
  return { launchRole, roles: launchRole === 'reranking' ? ['reranking', 'main'] : [launchRole] };
}

export function toolRunnerSelection(runners: readonly Runner[], roles: readonly string[], selectedId: string) {
  const candidates = runners.filter((runner) => runnerUsable(runner) && roles.includes(runner.role));
  return { candidates, selected: candidates.find(({ id }) => id === selectedId) ?? candidates.at(0) };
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

export async function requestRerank(api: ApiClient, runner: Runner, input: RerankInput): Promise<RankedDocument[]> {
  const { populated, limit, ready, error } = rerankSubmission(input);
  if (!runner.modelId?.trim()) throw new Error('The selected runner has no model identity.');
  if (!ready) throw new Error(error ?? 'Enter a query and at least two documents.');
  const response = await api.request(`/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/rerank`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ model: runner.modelId, query: input.query, documents: populated.map(({ document }) => document), top_n: limit }),
  });
  return rankDocuments(response, populated);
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
