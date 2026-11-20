import { useQuery } from '@tanstack/react-query';
import { useRef } from 'react';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { embeddingFileTypes, embeddingModalities, requestEmbedding } from '@/features/embeddings/embeddings';
import { formatBytes } from '@/features/resources/resources';
import type { ApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';
import { SectionHeading } from './SectionHeading';
import { ToolRunnerPicker } from './ToolRunnerPicker';
import { feedbackError, InlineError, toastResult } from './feedback';
import { createQueries } from './queries';
import { embeddingInputState, toolRunnerRoles, toolRunnerSelection } from './tool-decisions';
import { setEmbedding, useTools } from './tool-store';

const { roles, launchRole } = toolRunnerRoles('Embeddings');

export function EmbeddingsTool({ api, runners }: { api: ApiClient; runners: readonly Runner[] }) {
  const state = useTools(({ embedding }) => embedding);
  const picker = useRef<HTMLInputElement>(null);
  const { data: inventory } = useQuery(createQueries(api).models);
  const models = inventory?.models ?? [];
  const selection = toolRunnerSelection(runners, roles, state.runnerId);
  const { selected } = selection;
  const modalities = embeddingModalities(selected, models);
  const fileTypes = embeddingFileTypes(modalities);
  const input = embeddingInputState(state.text, state.files, modalities);
  const busy = state.controller !== undefined;
  const json = state.result ? JSON.stringify(state.result, null, 2) : '';

  function addFiles(files: File[]) {
    if (!files.length) return;
    const next = [...state.files, ...files];
    const validation = embeddingInputState(state.text, next, modalities);
    setEmbedding(validation.ready ? { files: next, error: undefined } : { error: validation.error });
  }

  async function run() {
    if (useTools.getState().embedding.controller || !selected || !input.ready) return;
    const controller = new AbortController();
    setEmbedding({ controller, runnerId: selected.id, error: undefined, status: 'Creating one embedding…' });
    await requestEmbedding(api, selected, models, state.text, state.files, controller.signal).then((result) => {
      if (useTools.getState().embedding.controller !== controller) return;
      controller.signal.throwIfAborted();
      setEmbedding({ result, status: `Created one embedding with ${result.dimensions} dimensions.` });
      toastResult('Embedding', 'completed.');
    }).catch((error: unknown) => {
      if (useTools.getState().embedding.controller !== controller) return;
      if (controller.signal.aborted) {
        setEmbedding({ status: 'Embedding request cancelled.' });
        toastResult('Embedding', 'cancelled.');
      } else {
        setEmbedding({ status: undefined, error: feedbackError(error, 'The embedding could not be created.') });
        toastResult('Embedding', 'failed.', { error: true, detail: feedbackError(error, '') || undefined });
      }
    }).finally(() => {
      if (useTools.getState().embedding.controller === controller) setEmbedding({ controller: undefined });
    });
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(json);
      toastResult('Embedding JSON', 'copied.');
    } catch {
      setEmbedding({ error: 'The embedding could not be copied. Select the JSON and copy it manually.' });
    }
  }

  return <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,0.85fr)] items-start gap-3">
    <form className="glass-card grid gap-3 p-[var(--card-pad)]" onSubmit={(event) => { event.preventDefault(); void run(); }}>
      <SectionHeading>Create one embedding</SectionHeading>
      <p className="text-muted-foreground">Combine text and local files into one vector. Files stay in memory and go only to the selected runner.</p>
      <ToolRunnerPicker {...selection} remember={!state.runnerId} launchRole={launchRole} disabled={busy}
        onChange={(runnerId) => setEmbedding({ runnerId, error: undefined })} />
      <p className="text-xs text-muted-foreground">
        Supported inputs: {modalities.join(', ') || 'none'}.
        {modalities.includes('image') && ' Images: PNG, JPEG.'}
        {modalities.includes('audio') && ' Audio: WAV.'}
        {modalities.includes('video') && ' MP4 input uses video frames and excludes its audio.'}
      </p>
      <div className="grid gap-1.5">
        <Label htmlFor="embedding-text">Embedding text</Label>
        <Textarea id="embedding-text" className="min-h-24 max-h-52" placeholder="Enter text, choose files, or combine both."
          value={state.text} disabled={busy} onChange={(event) => setEmbedding({ text: event.target.value, error: undefined })} />
      </div>
      <div className="grid gap-2">
        <input type="file" aria-label="Embedding files" hidden ref={picker} multiple accept={fileTypes}
          onChange={(event) => { addFiles(Array.from(event.target.files ?? [])); event.target.value = ''; }} />
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" disabled={busy || !selected || fileTypes === ''} onClick={() => picker.current?.click()}>Add files</Button>
          {state.files.length > 0 && <Button variant="ghost" disabled={busy} onClick={() => setEmbedding({ files: [], error: undefined })}>Clear files</Button>}
        </div>
        <p className="text-xs text-muted-foreground">Up to 20 MiB combined and 16 parts, including text.</p>
      </div>
      {state.files.length > 0 && <ul className="grid max-h-36 gap-1 overflow-auto" aria-label="Selected embedding files">
        {state.files.map((file, index) => <li className="flex items-center justify-between gap-2" key={`${index}-${file.name}`}>
          <span className="min-w-0 wrap-anywhere">{file.name} <span className="text-muted-foreground">({formatBytes(file.size)})</span></span>
          <Button variant="ghost" size="sm" aria-label={`Remove ${file.name}`} disabled={busy}
            onClick={() => setEmbedding({ files: state.files.filter((_, position) => position !== index), error: undefined })}>Remove</Button>
        </li>)}
      </ul>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" disabled={busy || !selected || !input.ready}>{busy ? 'Creating embedding…' : 'Create embedding'}</Button>
        {busy && <Button variant="outline" onClick={() => state.controller?.abort()}>Cancel</Button>}
      </div>
      {input.error && <p className="text-destructive" role="alert">{input.error}</p>}
      <InlineError message={state.error} onDismiss={() => setEmbedding({ error: undefined })} />
      <p className="empty:hidden text-muted-foreground" role="status">{state.status}</p>
    </form>
    <section className="glass-card grid min-w-0 gap-3 p-[var(--card-pad)]" aria-labelledby="embedding-result">
      <SectionHeading id="embedding-result">Embedding result</SectionHeading>
      {state.result ? <>
        <dl className="grid gap-1">
          <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Model</dt><dd className="wrap-anywhere">{state.result.model || 'Not reported'}</dd></div>
          <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Dimensions</dt><dd>{state.result.dimensions}</dd></div>
        </dl>
        <Button variant="outline" className="justify-self-start" onClick={() => void copy()}>Copy JSON</Button>
        <div className="grid gap-1.5">
          <Label htmlFor="embedding-json">Embedding JSON</Label>
          <Textarea id="embedding-json" className="h-72 field-sizing-fixed font-mono" value={json} readOnly spellCheck={false} />
        </div>
      </> : <p className="text-muted-foreground">The model, dimensions, and vector will appear here.</p>}
    </section>
  </div>;
}
