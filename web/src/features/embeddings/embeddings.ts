import type { ApiClient } from '../../lib/api';
import type { InputModality, Model, Runner } from '../../lib/workspace';
import { runnerUsable } from '../runners/runners';

export const MAX_EMBEDDING_BYTES = 20 * 1024 * 1024;
export const MAX_EMBEDDING_PARTS = 16;

const fileModalities: Record<string, InputModality> = {
  'image/png': 'image',
  'image/jpeg': 'image',
  'audio/wav': 'audio',
  'audio/x-wav': 'audio',
  'video/mp4': 'video',
};

export interface EmbeddingResult {
  model: string;
  dimensions: number;
  embedding: number[];
}

export function eligibleEmbeddingRunners(runners: readonly Runner[]): Runner[] {
  return runners.filter((runner) => runner.role === 'embedding' && runnerUsable(runner));
}

export function embeddingFileTypes(modalities: readonly InputModality[]): string {
  return Object.entries(fileModalities).filter(([, modality]) => modalities.includes(modality)).map(([type]) => type).join(',');
}

const mediaEmbeddingModels = new Map<string, readonly InputModality[]>([
  ['llamacpp/embeddinggemma2-gguf', ['text', 'image', 'audio', 'video']],
  ['llamacpp/qwen3-vl-embedding-2b-gguf', ['text', 'image', 'video']],
  ['litert/embeddinggemma2-litert', ['text', 'image', 'audio']],
  ['litert/embeddinggemma2-440m-litert', ['text', 'image']],
]);

export function embeddingModalities(runner: Runner | undefined, models: readonly Model[]): InputModality[] {
  if (runner === undefined) return ['text'];
  const supported = mediaEmbeddingModels.get(`${runner.runtime}/${runner.modelId}`) ?? ['text'] as const;
  const declared = models.find((model) => model.id === runner.modelId && model.runtime === runner.runtime)?.inputModalities;
  return declared === undefined ? ['text'] : supported.filter((modality) => declared.includes(modality));
}

export function validateEmbeddingInput(
  text: string,
  files: readonly Pick<File, 'name' | 'size' | 'type'>[],
  modalities: readonly InputModality[],
): void {
  const hasText = text.trim() !== '';
  if (!hasText && files.length === 0) throw new Error('Enter text or choose at least one file.');
  if (hasText && !modalities.includes('text')) throw new Error('The selected model does not support text input.');
  if (files.length + Number(hasText) > MAX_EMBEDDING_PARTS) throw new Error('Use at most 16 parts, including text.');
  const bytes = new TextEncoder().encode(text).byteLength + files.reduce((sum, file) => sum + file.size, 0);
  if (bytes > MAX_EMBEDDING_BYTES) throw new Error('Keep the combined text and files within 20 MiB.');
  for (const file of files) {
    const modality = fileModalities[file.type];
    if (modality === undefined) throw new Error(`${file.name}: use PNG, JPEG, WAV, or MP4 files.`);
    if (!modalities.includes(modality)) throw new Error(`${file.name}: the selected model does not support ${modality} input.`);
    if (file.size === 0) throw new Error(`${file.name}: the file is empty.`);
  }
}

export async function requestEmbedding(
  api: ApiClient,
  runner: Runner,
  models: readonly Model[],
  text: string,
  files: readonly File[],
  signal: AbortSignal,
): Promise<EmbeddingResult> {
  if (!eligibleEmbeddingRunners([runner]).length) throw new Error('Select a managed, running embedding runner with healthy or degraded health.');
  if (!runner.modelId?.trim()) throw new Error('The selected embedding runner has no model identity.');
  validateEmbeddingInput(text, files, embeddingModalities(runner, models));
  signal.throwIfAborted();
  let input: unknown = text;
  if (files.length > 0) {
    const content: unknown[] = text.trim() === '' ? [] : [{ type: 'text', text }];
    for (const file of files) {
      const dataURL = await readDataURL(file, signal);
      if (fileModalities[file.type] === 'image') content.push({ type: 'image_url', image_url: { url: dataURL } });
      else if (fileModalities[file.type] === 'audio') content.push({ type: 'input_audio', input_audio: { data: dataURL.slice(dataURL.indexOf(',') + 1), format: 'wav' } });
      else content.push({ type: 'input_video', input_video: { url: dataURL } });
    }
    input = [{ content }];
  }
  signal.throwIfAborted();
  const value = await api.request<unknown>(`/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/embeddings`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ model: runner.modelId, input, encoding_format: 'float' }),
    signal,
  });
  signal.throwIfAborted();
  const response = value as { model?: unknown; data?: Array<{ embedding?: unknown }> } | undefined;
  const vector = response?.data?.length === 1 ? response.data[0]?.embedding : undefined;
  if (!Array.isArray(vector) || vector.length === 0 || !vector.every((item) => typeof item === 'number' && Number.isFinite(item))) {
    throw new Error('The runner did not return one finite embedding vector.');
  }
  return {
    model: typeof response?.model === 'string' ? response.model : runner.modelId ?? '',
    dimensions: vector.length,
    embedding: vector as number[],
  };
}

function readDataURL(file: File, signal: AbortSignal): Promise<string> {
  signal.throwIfAborted();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    const abort = () => reader.abort();
    signal.addEventListener('abort', abort, { once: true });
    reader.onload = () => typeof reader.result === 'string' ? resolve(reader.result) : reject(new Error(`${file.name}: the file could not be read.`));
    reader.onerror = () => reject(reader.error ?? new Error(`${file.name}: the file could not be read.`));
    reader.onabort = () => reject(signal.reason ?? new DOMException('Embedding request cancelled.', 'AbortError'));
    reader.onloadend = () => signal.removeEventListener('abort', abort);
    try { reader.readAsDataURL(file); }
    catch (reason) { signal.removeEventListener('abort', abort); reject(reason); }
  });
}
