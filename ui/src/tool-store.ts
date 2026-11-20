import { create } from 'zustand';
import type { BenchmarkDirection, BenchmarkResult, BenchmarkRole, BenchmarkSort } from '@shared/features/benchmarks/benchmarks';
import type { EmbeddingResult } from '@shared/features/embeddings/embeddings';
import type { RankedDocument } from './tool-decisions';

interface EmbeddingState {
  runnerId: string;
  text: string;
  files: File[];
  controller?: AbortController;
  error?: string;
  status?: string;
  result?: EmbeddingResult;
}

interface RerankState {
  runnerId: string;
  query: string;
  documents: { id: number; text: string }[];
  topN: string;
  pending: boolean;
  error?: string;
  result?: RankedDocument[];
}

interface BenchmarkState {
  role?: BenchmarkRole;
  runnerId: string;
  taskId?: string;
  result?: BenchmarkResult;
  starting: boolean;
  error?: string;
  filter: string;
  sort: BenchmarkSort;
  direction: BenchmarkDirection;
}

export const useTools = create<{ embedding: EmbeddingState; rerank: RerankState; benchmark: BenchmarkState }>(() => ({
  embedding: { runnerId: '', text: '', files: [] },
  rerank: { runnerId: '', query: '', documents: [{ id: 1, text: '' }, { id: 2, text: '' }], topN: '', pending: false },
  benchmark: { runnerId: '', starting: false, filter: '', sort: 'rank', direction: 'ascending' },
}));

export function setEmbedding(patch: Partial<EmbeddingState>) {
  useTools.setState(({ embedding }) => ({ embedding: { ...embedding, ...patch } }));
}

export function setRerank(patch: Partial<RerankState>) {
  useTools.setState(({ rerank }) => ({ rerank: { ...rerank, ...patch } }));
}

export function setBenchmark(patch: Partial<BenchmarkState>) {
  useTools.setState(({ benchmark }) => ({ benchmark: { ...benchmark, ...patch } }));
}
