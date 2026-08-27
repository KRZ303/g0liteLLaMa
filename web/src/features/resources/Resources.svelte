<script lang="ts">
  import { onMount, tick } from 'svelte';
  import type { ApiClient } from '../../lib/api';
  import type { Task, WorkspaceSnapshot } from '../../lib/workspace';
  import {
    deleteModel,
    deleteRuntime,
    downloadModel,
    formatBytes,
    installRuntime,
    modelMatches,
    readResources,
    resourceTask,
    resourceTaskDetail,
    selectRuntime,
    updateHost,
    type ModelResource,
    type ResourceState,
    type RuntimeCandidate,
  } from './resources';

  type Tone = 'neutral' | 'success' | 'warning' | 'danger';
  type PathField = 'applicationHome' | 'modelFolder';

  let {
    api,
    snapshot,
    focusRuntime = '',
    taskBusy,
    onBrowse,
    onCancelTask,
    onRefresh,
    onActivity,
    onAnnounce,
  }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    focusRuntime?: string;
    taskBusy: Readonly<Record<string, boolean>>;
    onBrowse?: () => Promise<string | null>;
    onCancelTask: (id: string) => void;
    onRefresh: () => Promise<void>;
    onActivity: (message: string, tone: Tone) => void;
    onAnnounce: (message: string) => void;
  } = $props();

  const defaultModelIDs = ['gemma4-litert', 'qwen3-embedding-iq4-mungert', 'qwen3-reranker-q4km'];
  let resources = $state<ResourceState>();
  let loading = $state(true);
  let loadError = $state('');
  let loadEpoch = 0;
  let applicationPath = $state('');
  let modelPath = $state('');
  let pathBusy = $state<PathField>();
  let runtimeBusy = $state<Record<string, boolean>>({});
  let modelBusy = $state<Record<string, boolean>>({});
  let errors = $state<Record<string, string>>({});
  let modelQuery = $state('');
  let modelRole = $state('all');
  let modelRuntime = $state('all');
  let modelState = $state('all');
  let nextcloudURL = $state('');
  let selectedModels = $state<string[]>([]);
  let deleteRuntimeKey = $state('');
  let appliedRuntimeFocus = $state('');
  let deleteModelID = $state('');
  let runtimeDeleteDialog = $state<HTMLDialogElement>();
  let modelDeleteDialog = $state<HTMLDialogElement>();
  let runtimeDeleteTrigger: HTMLElement | null = null;
  let modelDeleteTrigger: HTMLElement | null = null;
  let lastTaskSignature = '';

  const tasks = (): readonly Task[] => snapshot?.tasks ?? [];
  const runtimeTask = (candidate: RuntimeCandidate) => resourceTask(tasks(), `runtimeInstalls.${candidate.key}`);
  const modelTask = (model: ModelResource) => resourceTask(tasks(), `models.${model.id}.download`);
  const active = (task?: Task) => task?.status === 'pending' || task?.status === 'running';
  const visibleModels = () => (resources?.models ?? []).filter((model) => modelMatches(model, modelQuery, modelRole, modelRuntime, modelState));
  const selectedRuntimeCount = () => (resources?.runtimes ?? []).filter((candidate) => candidate.selected).length;
  const readyModelCount = () => (resources?.models ?? []).filter((model) => model.state === 'present').length;
  const sourceLabel = () => nextcloudURL.trim() === '' ? 'Hugging Face · credentials from environment only' : 'Nextcloud public share · renderer memory only';
  const storageSettings = () => resources === undefined ? [] : [
    { field: 'applicationHome' as const, label: 'Application home', setting: resources.host.applicationHome },
    { field: 'modelFolder' as const, label: 'Model folder', setting: resources.host.modelFolder },
  ];

  onMount(() => void load());

  $effect(() => {
    if (resources !== undefined && focusRuntime !== '' && focusRuntime !== appliedRuntimeFocus) {
      appliedRuntimeFocus = focusRuntime;
      void tick().then(() => {
        const target = document.querySelector<HTMLElement>(`[data-runtime-kind="${CSS.escape(focusRuntime)}"]`);
        target?.scrollIntoView({ block: 'center' });
        target?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus();
      });
    }
  });
  $effect(() => {
    const signature = tasks().map((task) => `${task.id}:${task.status}:${task.progress?.percent ?? ''}`).join('|');
    if (resources !== undefined && signature !== lastTaskSignature) {
      lastTaskSignature = signature;
      void load(false);
    }
  });

  async function load(showLoading = true): Promise<void> {
    if (api === undefined) { loading = false; return; }
    const epoch = ++loadEpoch;
    if (showLoading) loading = true;
    try {
      const next = await readResources(api);
      if (epoch !== loadEpoch) return;
      resources = next;
      applicationPath = next.host.applicationHome.savedNextStart;
      modelPath = next.host.modelFolder.savedNextStart;
      loadError = '';
    } catch (error) {
      if (epoch === loadEpoch) {
        const failure = message(error, 'Resources could not be loaded.');
        const changed = loadError !== failure;
        loadError = failure;
        if (resources !== undefined && changed) {
          onActivity(`Resources refresh failed: ${failure}`, 'danger');
          onAnnounce(`Resources refresh failed: ${failure} Existing data remains visible.`);
        }
      }
    } finally {
      if (epoch === loadEpoch) loading = false;
    }
  }

  async function savePath(field: PathField, chosen?: string): Promise<void> {
    if (api === undefined || pathBusy !== undefined) return;
    const value = chosen ?? (field === 'applicationHome' ? applicationPath : modelPath);
    pathBusy = field;
    clearError(field);
    try {
      const host = await updateHost(api, field, value);
      if (resources !== undefined) resources = { ...resources, host };
      applicationPath = host.applicationHome.savedNextStart;
      modelPath = host.modelFolder.savedNextStart;
      onActivity(`${field === 'applicationHome' ? 'Application home' : 'Model folder'} saved for next start.`, 'success');
      onAnnounce('Storage path saved for next start. Existing files were not moved.');
    } catch (error) {
      setError(field, message(error, 'Path could not be saved.'));
    } finally {
      pathBusy = undefined;
    }
  }

  async function browse(field: PathField): Promise<void> {
    clearError(field);
    try {
      const chosen = await onBrowse?.();
      if (chosen === null || chosen === undefined) return;
      if (field === 'applicationHome') applicationPath = chosen;
      else modelPath = chosen;
      await savePath(field, chosen);
    } catch (error) {
      setError(field, message(error, 'Directory picker failed. Enter an absolute writable path or retry Browse.'));
    }
  }

  async function runRuntime(candidate: RuntimeCandidate): Promise<void> {
    if (api === undefined || runtimeBusy[candidate.key] || active(runtimeTask(candidate))) return;
    runtimeBusy = { ...runtimeBusy, [candidate.key]: true };
    clearError(`runtime:${candidate.key}`);
    try {
      await installRuntime(api, candidate.key);
      await onRefresh();
      onActivity(`${candidate.label} ${candidate.installed ? 'update' : 'install'} accepted.`, 'neutral');
    } catch (error) {
      setError(`runtime:${candidate.key}`, message(error, 'Runtime operation failed.'));
    } finally {
      runtimeBusy = { ...runtimeBusy, [candidate.key]: false };
    }
  }

  async function chooseRuntime(candidate: RuntimeCandidate): Promise<void> {
    if (api === undefined || runtimeBusy[candidate.key] || active(runtimeTask(candidate))) return;
    runtimeBusy = { ...runtimeBusy, [candidate.key]: true };
    clearError(`runtime:${candidate.key}`);
    try {
      await selectRuntime(api, candidate.key);
      await load(false);
      onActivity(`${candidate.label} selected.`, 'success');
    } catch (error) {
      setError(`runtime:${candidate.key}`, message(error, 'Runtime selection failed.'));
    } finally {
      runtimeBusy = { ...runtimeBusy, [candidate.key]: false };
    }
  }

  async function confirmRuntimeDelete(): Promise<void> {
    const candidate = resources?.runtimes.find((item) => item.key === deleteRuntimeKey);
    await closeRuntimeDelete();
    if (api === undefined || candidate === undefined) return;
    runtimeBusy = { ...runtimeBusy, [candidate.key]: true };
    try {
      await deleteRuntime(api, candidate.key);
      await onRefresh();
      onActivity(`Delete accepted for ${candidate.targetFolder}.`, 'warning');
    } catch (error) {
      setError(`runtime:${candidate.key}`, message(error, 'Runtime delete failed.'));
    } finally {
      runtimeBusy = { ...runtimeBusy, [candidate.key]: false };
    }
  }

  async function startModel(model: ModelResource): Promise<void> {
    if (api === undefined || modelBusy[model.id] || active(modelTask(model))) return;
    modelBusy = { ...modelBusy, [model.id]: true };
    clearError(`model:${model.id}`);
    try {
      await downloadModel(api, model.id, nextcloudURL);
      await onRefresh();
      onActivity(`${model.id} download accepted.`, 'neutral');
    } catch (error) {
      setError(`model:${model.id}`, message(error, 'Model download failed.'));
    } finally {
      modelBusy = { ...modelBusy, [model.id]: false };
    }
  }

  async function downloadSelection(): Promise<void> {
    for (const id of selectedModels) {
      const model = resources?.models.find((item) => item.id === id);
      if (model !== undefined && !active(modelTask(model))) await startModel(model);
    }
  }

  async function confirmModelDelete(): Promise<void> {
    const model = resources?.models.find((item) => item.id === deleteModelID);
    await closeModelDelete();
    if (api === undefined || model === undefined) return;
    modelBusy = { ...modelBusy, [model.id]: true };
    try {
      await deleteModel(api, model.id);
      await load(false);
      await onRefresh();
      onActivity(`Deleted ${model.targetPath}.`, 'warning');
    } catch (error) {
      setError(`model:${model.id}`, message(error, 'Model delete failed.'));
    } finally {
      modelBusy = { ...modelBusy, [model.id]: false };
    }
  }

  function selectModels(kind: 'defaults' | 'required'): void {
    selectedModels = (resources?.models ?? [])
      .filter((model) => kind === 'required' ? model.required : defaultModelIDs.includes(model.id))
      .map((model) => model.id);
  }

  function toggleModel(id: string): void {
    selectedModels = selectedModels.includes(id) ? selectedModels.filter((item) => item !== id) : [...selectedModels, id];
  }

  async function openRuntimeDelete(key: string, trigger: HTMLElement): Promise<void> {
    runtimeDeleteTrigger = trigger;
    deleteRuntimeKey = key;
    await tick();
    runtimeDeleteDialog?.showModal();
  }

  async function closeRuntimeDelete(): Promise<void> {
    if (runtimeDeleteDialog?.open) runtimeDeleteDialog.close();
    deleteRuntimeKey = '';
    await tick();
    runtimeDeleteTrigger?.focus();
    runtimeDeleteTrigger = null;
  }

  async function openModelDelete(id: string, trigger: HTMLElement): Promise<void> {
    modelDeleteTrigger = trigger;
    deleteModelID = id;
    await tick();
    modelDeleteDialog?.showModal();
  }

  async function closeModelDelete(): Promise<void> {
    if (modelDeleteDialog?.open) modelDeleteDialog.close();
    deleteModelID = '';
    await tick();
    modelDeleteTrigger?.focus();
    modelDeleteTrigger = null;
  }

  function setError(key: string, value: string): void {
    errors = { ...errors, [key]: value };
    onActivity(value, 'danger');
    onAnnounce(value);
  }

  function clearError(key: string): void {
    const { [key]: _removed, ...rest } = errors;
    errors = rest;
  }

  function message(error: unknown, fallback: string): string {
    const detail = typeof error === 'string' ? error : error instanceof Error ? error.message : '';
    return detail.trim() !== '' ? detail : fallback;
  }
</script>

{#if loading && resources === undefined}
  <section class="workspace-empty" aria-live="polite"><p>Loading host, runtime, and model resources…</p></section>
{:else if resources === undefined}
  <section class="resource-error" role="alert"><h2>Resources unavailable</h2><p>{loadError}</p><button type="button" onclick={() => void load()}>Retry</button></section>
{:else}
  {#if loadError}
    <section class="resource-refresh-error" role="alert"><strong>Resource refresh failed.</strong><span>{loadError} Existing data remains visible.</span><button type="button" onclick={() => void load(false)}>Retry refresh</button></section>
  {/if}
  <section class="resource-summary" aria-label="Resource readiness">
    <article>
      <span>Storage</span>
      <strong>{resources.host.applicationHome.restartRequired || resources.host.modelFolder.restartRequired ? 'Restart pending' : 'Current'}</strong>
      <small>{resources.host.applicationHome.overrideActive || resources.host.modelFolder.overrideActive ? 'Active override' : 'Saved defaults effective'}</small>
      <div class="kpi-meter" aria-hidden="true"><i style="width: 100%"></i></div>
    </article>
    <article>
      <span>Runtimes</span>
      <strong>{resources.runtimes.filter((item) => item.installed).length}/{resources.runtimes.length} installed</strong>
      <small>{selectedRuntimeCount()} selected</small>
      <div class="kpi-meter" aria-hidden="true"><i style={`width: ${resources.runtimes.length ? (resources.runtimes.filter((item) => item.installed).length / resources.runtimes.length) * 100 : 0}%`}></i></div>
    </article>
    <article>
      <span>Models</span>
      <strong>{readyModelCount()}/{resources.models.length} ready</strong>
      <small>{resources.models.filter((item) => item.required && item.state !== 'present').length} required missing</small>
      <div class="kpi-meter" aria-hidden="true"><i style={`width: ${resources.models.length ? (readyModelCount() / resources.models.length) * 100 : 0}%`}></i></div>
    </article>
  </section>

  <section class="resource-section storage-section" aria-labelledby="storage-title">
    <header><div><p class="eyebrow">Next-start configuration</p><h2 id="storage-title">Storage</h2></div><span>No data movement</span></header>
    {#each storageSettings() as item (item.field)}
      <article class="path-card">
        <div><h3>{item.label}</h3>{#if item.setting.restartRequired}<span class="status warning">Restart required</span>{:else}<span class="status">Current</span>{/if}</div>
        <dl><div><dt>Current</dt><dd><code>{item.setting.current}</code></dd></div><div><dt>Saved next start</dt><dd><code>{item.setting.savedNextStart}</code></dd></div><div><dt>Source</dt><dd>{item.setting.source}{item.setting.overrideActive ? ' · active override' : ''}</dd></div></dl>
        <form onsubmit={(event) => { event.preventDefault(); void savePath(item.field); }}>
          <label><span>{item.label} path</span><input value={item.field === 'applicationHome' ? applicationPath : modelPath} oninput={(event) => item.field === 'applicationHome' ? applicationPath = event.currentTarget.value : modelPath = event.currentTarget.value} spellcheck="false" /></label>
          {#if onBrowse !== undefined}<button type="button" onclick={() => void browse(item.field)}>Browse…</button>{/if}
          <button class="btn-primary" type="submit" disabled={pathBusy !== undefined}>{pathBusy === item.field ? 'Saving…' : 'Save next start'}</button>
        </form>
        {#if errors[item.field]}<p class="operation-error" role="alert">{errors[item.field]} Choose an absolute writable directory, then retry.</p>{/if}
      </article>
    {/each}
    <dl class="derived-paths"><div><dt>Database</dt><dd><code>{resources.host.database.path}</code><small>{resources.host.database.source}{resources.host.database.overrideActive ? ' override' : ''}</small></dd></div><div><dt>LiteRT runtimes</dt><dd><code>{resources.host.liteRTRuntimes.path}</code><small>{resources.host.liteRTRuntimes.source}</small></dd></div><div><dt>llama.cpp runtimes</dt><dd><code>{resources.host.llamaRuntimes.path}</code><small>{resources.host.llamaRuntimes.source}{resources.host.llamaRuntimes.overrideActive ? ' override' : ''}</small></dd></div><div><dt>Backend config</dt><dd><code>{resources.host.backendConfig.path}</code><small>{resources.host.backendConfig.source}{resources.host.backendConfig.overrideActive ? ' override' : ''}</small></dd></div></dl>
  </section>

  <section class="resource-section" aria-labelledby="runtimes-title">
    <header><div><p class="eyebrow">Managed installations</p><h2 id="runtimes-title">Runtimes</h2></div><span>Go-owned filesystem operations</span></header>
    <div class="resource-grid">
      {#each resources.runtimes as candidate (candidate.key)}
        {@const task = runtimeTask(candidate)}
        <article class:runtime-focus={candidate.kind === focusRuntime} class="resource-card" data-runtime-kind={candidate.kind}>
          <header><div><h3>{candidate.label}</h3><small>{candidate.platform} · {candidate.kind}/{candidate.backend} · {candidate.version}</small></div><span class:selected={candidate.selected}>{candidate.selected ? 'Selected' : candidate.installed ? 'Installed' : candidate.unavailableReason ? 'Unavailable' : 'Available'}</span></header>
          <p><code>{candidate.targetFolder}</code></p><p>Update: {candidate.updateState}{candidate.unavailableReason ? ` · ${candidate.unavailableReason}` : candidate.missingPrerequisites?.length ? ` · needs ${candidate.missingPrerequisites.join(', ')}` : ''}</p>
          {#if task}<div class="resource-task"><strong>{task.status}</strong><span>{resourceTaskDetail(task)}</span>{#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}</div>{/if}
          <div class="resource-actions">
            {#if active(task)}<button type="button" disabled={taskBusy[task!.id]} onclick={() => onCancelTask(task!.id)}>{taskBusy[task!.id] ? 'Cancelling…' : 'Cancel'}</button>{:else if !candidate.unavailableReason}<button type="button" disabled={runtimeBusy[candidate.key] || (candidate.missingPrerequisites?.length ?? 0) > 0} onclick={() => void runRuntime(candidate)}>{runtimeBusy[candidate.key] ? 'Working…' : candidate.installed ? 'Update' : 'Install'}</button>{/if}
            {#if candidate.installed && !candidate.selected}<button type="button" disabled={runtimeBusy[candidate.key] || active(task)} onclick={() => void chooseRuntime(candidate)}>Select</button>{/if}
            {#if candidate.installed}<button class="danger" type="button" disabled={runtimeBusy[candidate.key] || active(task)} onclick={(event) => void openRuntimeDelete(candidate.key, event.currentTarget)}>Delete…</button>{/if}
          </div>
          {#if errors[`runtime:${candidate.key}`]}<p class="operation-error" role="alert">{errors[`runtime:${candidate.key}`]} Check prerequisites and active runners, then retry.</p>{/if}
        </article>
      {/each}
    </div>
  </section>

  <section class="resource-section" aria-labelledby="models-title">
    <header><div><p class="eyebrow">Verified catalog</p><h2 id="models-title">Models</h2></div><span>{sourceLabel()}</span></header>
    <div class="model-source"><label>Nextcloud public share URL<input bind:value={nextcloudURL} type="url" placeholder="https://cloud.example/s/share-token" autocomplete="off" spellcheck="false" /></label><button type="button" disabled={nextcloudURL === ''} onclick={() => (nextcloudURL = '')}>Clear source</button><p>Blank uses Hugging Face. `HF_TOKEN` and `HUGGING_FACE_HUB_TOKEN` remain environment-only.</p></div>
    <div class="model-tools" aria-label="Model filters"><label>Find<input bind:value={modelQuery} placeholder="Model, repo, variant" /></label><label>Role<select bind:value={modelRole}><option value="all">All roles</option><option value="main">Main</option><option value="embedding">Embedding</option><option value="reranking">Reranking</option></select></label><label>Runtime<select bind:value={modelRuntime}><option value="all">All runtimes</option><option value="litert">LiteRT</option><option value="llamacpp">llama.cpp</option></select></label><label>State<select bind:value={modelState}><option value="all">All states</option><option value="missing">Missing</option><option value="downloading">Downloading</option><option value="present">Present</option><option value="error">Error</option></select></label></div>
    <div class="selection-actions"><button type="button" onclick={() => selectModels('defaults')}>Select defaults</button><button type="button" onclick={() => selectModels('required')}>Select required</button><button type="button" disabled={selectedModels.length === 0} onclick={() => void downloadSelection()}>Download selected ({selectedModels.length})</button></div>
    <div class="resource-grid model-grid">
      {#each visibleModels() as model (model.id)}
        {@const task = modelTask(model)}
        <article class="resource-card model-card">
          <header><label><input type="checkbox" checked={selectedModels.includes(model.id)} onchange={() => toggleModel(model.id)} aria-label={`Select ${model.id}`} /><span><strong>{model.id}</strong><small>{model.runtime}/{model.role} · {model.variant || 'default variant'}</small></span></label><span>{model.state}</span></header>
          <p>{model.repo}<br /><code>{model.targetPath}</code></p><dl><div><dt>Required</dt><dd>{model.required ? 'Yes' : 'No'}</dd></div><div><dt>Source</dt><dd>{model.source || 'huggingface'}</dd></div><div><dt>Size</dt><dd>{formatBytes(model.bytesDownloaded)}{model.sizeBytes ? ` / ${formatBytes(model.sizeBytes)}` : ''}</dd></div><div><dt>Integrity</dt><dd>{model.state === 'present' ? 'SHA-256 verified' : model.sha256 ? `Expected ${model.sha256.slice(0, 12)}…` : 'Unavailable'}</dd></div></dl>
          {#if task}<div class="resource-task"><strong>{task.status}</strong><span>{resourceTaskDetail(task)}</span>{#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}</div>{/if}
          <div class="resource-actions">{#if active(task)}<button type="button" disabled={taskBusy[task!.id]} onclick={() => onCancelTask(task!.id)}>{taskBusy[task!.id] ? 'Cancelling…' : 'Cancel'}</button>{:else if model.state !== 'present'}<button type="button" disabled={modelBusy[model.id]} onclick={() => void startModel(model)}>{modelBusy[model.id] ? 'Starting…' : model.state === 'error' ? 'Retry' : 'Download'}</button>{/if}{#if model.state === 'present' || model.state === 'error'}<button class="danger" type="button" disabled={modelBusy[model.id] || active(task)} onclick={(event) => void openModelDelete(model.id, event.currentTarget)}>Delete…</button>{/if}</div>
          {#if model.lastError}<p class="operation-error" role="alert">{model.lastError}</p>{/if}{#if errors[`model:${model.id}`]}<p class="operation-error" role="alert">{errors[`model:${model.id}`]} Check source, free space, and integrity evidence, then retry.</p>{/if}
        </article>
      {:else}<p class="workspace-muted">No catalog models match these filters.</p>{/each}
    </div>
  </section>

  {#if deleteRuntimeKey}
    {@const candidate = resources.runtimes.find((item) => item.key === deleteRuntimeKey)}
    <dialog bind:this={runtimeDeleteDialog} class="resource-confirm" aria-labelledby="runtime-delete-title" oncancel={(event) => { event.preventDefault(); void closeRuntimeDelete(); }} onclick={(event) => { if (event.target === event.currentTarget) void closeRuntimeDelete(); }}><h2 id="runtime-delete-title">Delete {candidate?.label}?</h2><p>Exact managed root: <code>{candidate?.targetFolder}</code></p><p>Active managed runners block deletion.</p><button class="danger" type="button" onclick={() => void confirmRuntimeDelete()}>Delete runtime</button><button type="button" autofocus onclick={() => void closeRuntimeDelete()}>Keep runtime</button></dialog>
  {/if}
  {#if deleteModelID}
    {@const model = resources.models.find((item) => item.id === deleteModelID)}
    <dialog bind:this={modelDeleteDialog} class="resource-confirm" aria-labelledby="model-delete-title" oncancel={(event) => { event.preventDefault(); void closeModelDelete(); }} onclick={(event) => { if (event.target === event.currentTarget) void closeModelDelete(); }}><h2 id="model-delete-title">Delete {model?.id}?</h2><p>Exact managed artifact: <code>{model?.targetPath}</code></p><button class="danger" type="button" onclick={() => void confirmModelDelete()}>Delete model</button><button type="button" autofocus onclick={() => void closeModelDelete()}>Keep model</button></dialog>
  {/if}
{/if}

<style>
  .resource-summary{display:grid;grid-template-columns:repeat(3,1fr);gap:.65rem}.resource-summary article,.resource-section,.path-card{background:color-mix(in srgb,var(--surface) 92%,transparent);border-radius:var(--radius-surface);box-shadow:var(--edge)}.resource-card{background:var(--raised);border-radius:9px;box-shadow:var(--edge)}.resource-summary article{padding:.7rem .85rem;display:grid;gap:.15rem;animation:rise 360ms cubic-bezier(.16,1,.3,1) both}.resource-summary article:nth-child(2){animation-delay:45ms}.resource-summary article:nth-child(3){animation-delay:90ms}.resource-summary span,.resource-summary small,.resource-section header>span,.resource-card small{color:var(--muted)}.resource-summary span{font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase}.resource-summary strong{font-size:1.05rem;font-weight:600}.kpi-meter{height:3px;background:var(--border);margin-top:.35rem;overflow:hidden;border-radius:1rem}.kpi-meter i{display:block;height:100%;background:var(--accent);transition:width 320ms cubic-bezier(.2,.8,.2,1)}.resource-refresh-error{display:flex;align-items:center;gap:.6rem;padding:.7rem;border-radius:9px;background:color-mix(in srgb,var(--danger) 9%,transparent);box-shadow:inset 2px 0 0 var(--danger);color:var(--danger)}.resource-refresh-error span{flex:1}.resource-section{margin-top:.8rem;padding:.9rem}.resource-section>header,.resource-card>header,.path-card>div{display:flex;align-items:flex-start;justify-content:space-between;gap:1rem}.resource-section>header{padding-bottom:.55rem;border-bottom:1px solid var(--hairline);margin-bottom:.7rem}.resource-section h2,.resource-card h3,.path-card h3{margin:.05rem 0;font-size:15px}.resource-card h3{font-size:13px}.path-card{margin-top:.7rem;padding:.8rem}.path-card dl,.derived-paths,.model-card dl{display:grid;gap:.3rem}.path-card dl div,.derived-paths div,.model-card dl div{display:grid;grid-template-columns:9rem minmax(0,1fr);gap:.75rem}.path-card dd,.derived-paths dd,.model-card dd{margin:0;min-width:0}.path-card dt,.derived-paths dt,.model-card dt{color:var(--muted)}.path-card code,.derived-paths code,.resource-card code,.resource-confirm code{overflow-wrap:anywhere;font-size:11px}.path-card form{display:grid;grid-template-columns:minmax(0,1fr) auto auto;gap:.55rem;align-items:end}.path-card label,.model-source label,.model-tools label{display:grid;gap:.25rem;color:var(--muted);font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase}.path-card input,.model-source input,.model-tools input,.model-tools select{min-height:34px;padding:0 .6rem;border:1px solid transparent;border-radius:var(--radius-control);color:var(--primary-text);background:var(--raised);box-shadow:var(--edge);font-size:12px;letter-spacing:0;text-transform:none}.status{padding:.15rem .5rem;border-radius:999px;background:var(--raised);color:var(--muted);font-size:10px;font-weight:600;letter-spacing:.05em;text-transform:uppercase}.status.warning{color:var(--warning)}.derived-paths{grid-template-columns:1fr 1fr;margin-top:.85rem}.derived-paths div{grid-template-columns:7rem 1fr}.derived-paths small{display:block;color:var(--muted)}.resource-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.65rem;margin-top:.7rem}.resource-card{padding:.8rem}.resource-card header>span{padding:.15rem .5rem;border-radius:999px;background:color-mix(in srgb,var(--canvas) 55%,transparent);font-size:10px;font-weight:600;letter-spacing:.05em;text-transform:uppercase}.resource-card header>span.selected{color:var(--success)}.resource-actions,.selection-actions{display:flex;flex-wrap:wrap;gap:.45rem;margin-top:.7rem}.resource-actions button,.selection-actions button,.path-card button,.model-source button{min-height:30px;padding:0 11px;border-radius:var(--radius-control);font-size:12px;font-weight:500}.resource-actions .danger,.resource-confirm .danger{color:var(--danger)}.resource-task{display:grid;grid-template-columns:auto 1fr;gap:.3rem .75rem;padding:.55rem;border-radius:8px;background:var(--raised);box-shadow:var(--edge)}.resource-task progress{grid-column:1/-1;width:100%}.model-source{display:grid;grid-template-columns:minmax(15rem,1fr) auto;gap:.55rem;align-items:end;padding:.7rem;border-radius:9px;background:var(--raised);box-shadow:var(--edge);margin-top:.7rem}.model-source p{grid-column:1/-1;margin:0;color:var(--muted);font-size:11px}.model-tools{display:grid;grid-template-columns:minmax(12rem,1fr) repeat(3,9rem);gap:.55rem;margin-top:.7rem}.model-card header label{display:flex;gap:.5rem;align-items:flex-start}.model-card header label span{display:grid}.model-card dl{grid-template-columns:1fr 1fr}.model-card dl div{grid-template-columns:auto 1fr}.resource-confirm{max-width:min(34rem,calc(100vw - 2rem));border:0;border-radius:14px;background:var(--raised);color:var(--text);padding:1rem;box-shadow:var(--shadow),var(--edge);z-index:20;animation:dialog-in 220ms cubic-bezier(.16,1,.3,1)}.resource-confirm::backdrop{background:var(--overlay);backdrop-filter:blur(4px);animation:fade-in 200ms ease}.resource-error{padding:.9rem;border-radius:9px;background:color-mix(in srgb,var(--danger) 9%,transparent);box-shadow:inset 2px 0 0 var(--danger)}@media(max-width:900px){.resource-summary,.resource-grid{grid-template-columns:1fr}.resource-refresh-error{align-items:flex-start;flex-direction:column}.resource-section{padding:.75rem}.path-card form,.model-source,.model-tools,.derived-paths{grid-template-columns:1fr}.path-card dl div,.derived-paths div{grid-template-columns:1fr}.model-card dl{grid-template-columns:1fr}.resource-section>header{flex-direction:column}.resource-section header>span{text-align:left}.model-source p{grid-column:1}}
</style>
