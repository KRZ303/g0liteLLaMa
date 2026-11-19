<script lang="ts">
  import { onDestroy } from 'svelte';
  import type { ApiClient } from '../../lib/api';
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import {
    eligibleEmbeddingRunners,
    embeddingModalities,
    requestEmbedding,
    validateEmbeddingInput,
    type EmbeddingResult,
  } from './embeddings';

  let { api, snapshot, onAnnounce, onActivity }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    onAnnounce: (message: string) => void;
    onActivity: (message: string, tone: 'neutral' | 'success' | 'warning' | 'danger') => void;
  } = $props();

  let runnerId = $state('');
  let text = $state('');
  let files = $state<File[]>([]);
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  let result = $state<EmbeddingResult>();
  let controller: AbortController | undefined;
  const runners = $derived(eligibleEmbeddingRunners(snapshot?.runners ?? []));
  const selected = $derived(runners.find((runner) => runner.id === runnerId));
  const modalities = $derived(embeddingModalities(selected, snapshot?.models ?? []));
  const accept = $derived([
    ...(modalities.includes('image') ? ['image/png', 'image/jpeg'] : []),
    ...(modalities.includes('audio') ? ['audio/wav', 'audio/x-wav'] : []),
    ...(modalities.includes('video') ? ['video/mp4'] : []),
  ].join(','));
  const resultJSON = $derived(result === undefined ? '' : JSON.stringify(result, null, 2));

  $effect(() => {
    if (!runners.some((runner) => runner.id === runnerId)) {
      if (busy) controller?.abort(new Error('The selected embedding runner is no longer available.'));
      runnerId = runners[0]?.id ?? '';
    }
  });
  onDestroy(() => controller?.abort());

  function chooseFiles(event: Event): void {
    const input = event.currentTarget as HTMLInputElement;
    const next = [...files, ...Array.from(input.files ?? [])];
    input.value = '';
    try {
      validateEmbeddingInput(text, next, modalities);
      files = next;
      error = '';
    } catch (reason) {
      error = reason instanceof Error ? reason.message : 'The files could not be selected.';
      onAnnounce(error);
    }
  }

  async function run(): Promise<void> {
    if (busy || api === undefined || selected === undefined) return;
    const operation = new AbortController();
    controller = operation;
    busy = true;
    error = '';
    result = undefined;
    status = 'Creating one embedding…';
    onAnnounce(status);
    try {
      const next = await requestEmbedding(api, selected, snapshot?.models ?? [], text, files, operation.signal);
      result = next;
      status = `Created one embedding with ${next.dimensions} dimensions.`;
      onActivity(status, 'success');
      onAnnounce(status);
    } catch (reason) {
      if (operation.signal.aborted && operation.signal.reason?.name === 'AbortError') {
        status = 'Embedding request cancelled.';
        onAnnounce(status);
      } else {
        error = reason instanceof Error ? reason.message : 'The embedding could not be created.';
        status = '';
        onActivity(error, 'danger');
        onAnnounce(error);
      }
    } finally {
      if (controller === operation) { controller = undefined; busy = false; }
    }
  }

  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(resultJSON);
      onAnnounce('Embedding JSON copied.');
    } catch {
      error = 'The embedding could not be copied. Select the JSON and copy it manually.';
      onAnnounce(error);
    }
  }
</script>

<section class="embeddings-card" aria-labelledby="embeddings-title" aria-busy={busy}>
  <header><div><p class="eyebrow">Local model input</p><h2 id="embeddings-title">Embeddings</h2></div><span>One joint vector</span></header>
  <p class="embedding-copy">Combine optional text and local files into one embedding. Files stay in memory and go only to the selected local runner.</p>
  <div class="embedding-grid">
    <div class="embedding-inputs">
      <label>Embedding runner<select aria-label="Embedding runner" bind:value={runnerId} disabled={busy || runners.length === 0}>{#each runners as runner}<option value={runner.id}>{runner.id} · {runner.modelId || 'model unset'}</option>{/each}</select></label>
      {#if runners.length === 0}<p class="embedding-notice" role="status">No managed, running embedding runner has healthy or degraded health. Launch an embedding runner first.</p>{/if}
      <p class="embedding-support">Supported inputs: {modalities.join(', ') || 'none'}.{#if modalities.includes('image')}{' '}Images: PNG, JPEG.{/if}{#if modalities.includes('audio')}{' '}Audio: WAV.{/if}{#if modalities.includes('video')}{' '}Video: MP4.{/if}</p>
      {#if modalities.includes('video')}<p class="embedding-support">MP4 input uses video frames. Its audio is excluded.</p>{/if}
      <label>Embedding text<textarea bind:value={text} disabled={busy} rows="5" placeholder="Enter text, choose files, or combine both."></textarea></label>
      <label>Embedding files<input type="file" multiple {accept} disabled={busy || selected === undefined || accept === ''} onchange={chooseFiles} /></label>
      <p class="embedding-support">Up to 20 MiB combined and 16 parts, including text. Each submission produces one vector.</p>
      {#if files.length > 0}
        <ul aria-label="Selected embedding files">{#each files as file, index}<li><span>{file.name} <small>({(file.size / 1024).toFixed(1)} KiB)</small></span><button type="button" disabled={busy} aria-label={`Remove ${file.name}`} onclick={() => files = files.filter((_, position) => position !== index)}>Remove</button></li>{/each}</ul>
      {/if}
      <div class="embedding-actions">
        <button type="button" disabled={busy || api === undefined || selected === undefined} onclick={() => void run()}>{busy ? 'Creating embedding…' : 'Create embedding'}</button>
        {#if busy}<button type="button" onclick={() => controller?.abort(new DOMException('Embedding request cancelled.', 'AbortError'))}>Cancel embedding</button>{/if}
        {#if !busy && files.length > 0}<button type="button" onclick={() => files = []}>Clear files</button>{/if}
      </div>
      {#if error}<p class="operation-error" role="alert">{error}</p>{/if}
      {#if status}<p class="embedding-status" role="status">{status}</p>{/if}
    </div>
    <div class="embedding-output">
      {#if result}
        <dl><div><dt>Model</dt><dd>{result.model || 'Not reported'}</dd></div><div><dt>Dimensions</dt><dd>{result.dimensions}</dd></div></dl>
        <div class="embedding-actions"><button type="button" onclick={() => void copy()}>Copy JSON</button></div>
        <label>Embedding JSON<textarea readonly value={resultJSON} rows="14" spellcheck="false"></textarea></label>
      {:else}<p class="embedding-empty">The vector, dimensions, and model will appear here.</p>{/if}
    </div>
  </div>
</section>

<style>
  .embeddings-card{padding:.9rem;border-radius:var(--radius-surface);background:var(--surface);box-shadow:var(--edge)}header{display:flex;align-items:start;justify-content:space-between;gap:1rem;border-bottom:1px solid var(--hairline);padding-bottom:.6rem}header h2{margin:.1rem 0;font-size:15px}header>span,.embedding-copy,.embedding-support,.embedding-empty{color:var(--muted)}header>span{font-size:11px}.embedding-copy{line-height:1.5}.embedding-grid{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,.85fr);gap:1rem}.embedding-inputs,.embedding-output{min-width:0}label{display:grid;gap:.3rem;margin:.6rem 0;font-size:11px;font-weight:600}select,textarea,input[type=file]{width:100%;min-width:0;box-sizing:border-box;padding:.6rem;border:1px solid transparent;border-radius:var(--radius-control);background:var(--raised);color:var(--primary-text);box-shadow:var(--edge);font:inherit}textarea{resize:vertical;line-height:1.5}.embedding-support{font-size:11px;line-height:1.5}.embedding-actions{display:flex;gap:.6rem;align-items:center;flex-wrap:wrap;margin:.7rem 0}.embedding-notice,.embedding-status,.embedding-empty{padding:.7rem;border-radius:var(--radius-control);background:var(--raised)}.embedding-empty{margin-top:.6rem}.embedding-output textarea{font-family:var(--font-mono,monospace);font-size:11px;min-height:18rem}dl{margin:.6rem 0}dl>div{display:flex;justify-content:space-between;gap:.75rem;padding:.4rem 0;border-bottom:1px solid var(--hairline)}dd{margin:0;overflow-wrap:anywhere}ul{list-style:none;margin:.6rem 0;padding:0;max-height:10rem;overflow:auto}li{display:flex;align-items:center;justify-content:space-between;gap:.5rem;padding:.3rem 0}li>span{min-width:0;overflow-wrap:anywhere}li small{color:var(--muted)}li button{min-height:28px;font-size:11px}
</style>
