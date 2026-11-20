import { create } from 'zustand';
import type {
  BenchmarkDirection, BenchmarkResult, BenchmarkRole, BenchmarkSort,
  EmbeddingBenchmarkFamily, EmbeddingBenchmarkFormat,
} from '@/features/benchmarks/benchmarks';
import type { EmbeddingResult } from '@/features/embeddings/embeddings';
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
  controller?: AbortController;
  error?: string;
  result?: { runnerId: string; documents: RankedDocument[] };
}

interface BenchmarkState {
  role?: BenchmarkRole;
  runnerId: string;
  format: EmbeddingBenchmarkFormat;
  modelFamily?: EmbeddingBenchmarkFamily;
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
  rerank: { runnerId: '', query: '', documents: [{ id: 1, text: '' }, { id: 2, text: '' }], topN: '' },
  benchmark: { runnerId: '', format: 'plain', starting: false, filter: '', sort: 'rank', direction: 'ascending' },
}));

export function clearTools() {
  const { embedding, rerank } = useTools.getState();
  embedding.controller?.abort();
  rerank.controller?.abort();
  useTools.setState(useTools.getInitialState(), true);
}

export function setEmbedding(patch: Partial<EmbeddingState>) {
  useTools.setState(({ embedding }) => ({ embedding: { ...embedding, ...patch } }));
}

export function setRerank(patch: Partial<RerankState>) {
  useTools.setState(({ rerank }) => ({ rerank: { ...rerank, ...patch } }));
}

export function setBenchmark(patch: Partial<BenchmarkState>) {
  useTools.setState(({ benchmark }) => ({ benchmark: { ...benchmark, ...patch } }));
}
