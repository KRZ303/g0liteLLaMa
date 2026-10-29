<script lang="ts">
  import { tick } from 'svelte';
  import type { LogEntry } from '../../lib/api';
  import type { Runner, Task, WorkspaceSnapshot } from '../../lib/workspace';
  import { redactCommandForDisplay } from '../../lib/workspace';

  type RunnerAction = 'start' | 'stop' | 'restart' | 'route' | 'close' | 'patch';
  type SortKey = 'state' | 'role' | 'id' | 'model' | 'runtime' | 'backend' | 'health';

  let {
    snapshot,
    selectedID,
    logs,
    busyByRunner,
    actionErrors,
    taskBusy,
    onSelect,
    onAction,
    onCancelTask,
  }: {
    snapshot?: WorkspaceSnapshot;
    selectedID: string;
    logs: readonly LogEntry[];
    busyByRunner: Readonly<Record<string, string>>;
    actionErrors: Readonly<Record<string, string>>;
    taskBusy: Readonly<Record<string, boolean>>;
    onSelect: (id: string) => void;
    onAction: (action: RunnerAction, id: string, body?: Record<string, unknown>) => void;
    onCancelTask: (id: string) => void;
  } = $props();

  let sortKey = $state<SortKey>('id');
  let sortDirection = $state<'ascending' | 'descending'>('ascending');
  let inspectorTab = $state<'overview' | 'configuration' | 'capabilities' | 'logs'>('overview');
  let closeID = $state('');
  let closeDialog = $state<HTMLDialogElement>();
  let closeCancel = $state<HTMLButtonElement>();
  let closeTrigger = $state<HTMLElement>();
  let editing = $state(false);
  let modelID = $state('');
  let backend = $state('');
  let device = $state('');
  let host = $state('');
  let port = $state('');
  let restartPolicy = $state('never');
  let commandLine = $state('');
  let validationError = $state('');

  const selected = () => snapshot?.runners.find((runner) => runner.id === selectedID);
  const taskMatches = (task: Task, runner: Runner) => task.statePath?.startsWith(`runners.${runner.id}.`) === true;
  const taskFor = (runner: Runner) => {
    const tasks = (snapshot?.tasks ?? []).filter((task) => taskMatches(task, runner));
    return tasks.find((task) => task.status === 'pending' || task.status === 'running') ?? tasks.at(-1);
  };
  const activeTaskFor = (runner: Runner) => {
    const task = taskFor(runner);
    return task?.status === 'pending' || task?.status === 'running' ? task : undefined;
  };
  const tabAvailable = (runner: Runner, tab: typeof inspectorTab) =>
    tab !== 'capabilities' || Object.keys(runner.capabilities ?? {}).length > 0;
  const tabsFor = (runner: Runner) => (['overview', 'configuration', 'capabilities', 'logs'] as const)
    .filter((tab) => tabAvailable(runner, tab));
  const tabID = (tab: typeof inspectorTab) => `runner-tab-${tab}`;
  const tabPanelID = (tab: typeof inspectorTab) => `runner-tab-panel-${tab}`;
  const onTabKey = (event: KeyboardEvent, runner: Runner) => {
    const available = tabsFor(runner);
    const index = available.indexOf(inspectorTab);
    let next = index;
    if (event.key === 'ArrowRight') next = (index + 1) % available.length;
    else if (event.key === 'ArrowLeft') next = (index - 1 + available.length) % available.length;
    else if (event.key === 'Home') next = 0;
    else if (event.key === 'End') next = available.length - 1;
    else return;
    event.preventDefault();
    const tab = available[next];
    inspectorTab = tab;
    void tick().then(() => document.getElementById(tabID(tab))?.focus());
  };
  const blocked = (runner: Runner) => busyByRunner[runner.id] !== undefined || activeTaskFor(runner) !== undefined;
  const isLiveManaged = (runner: Runner) => runner.launch && (runner.state === 'running' || runner.state === 'starting' || runner.state === 'restarting');
  const select = (runner: Runner) => {
    if (!tabAvailable(runner, inspectorTab)) inspectorTab = 'overview';
    onSelect(runner.id);
    editing = false;
    validationError = '';
  };
  $effect(() => {
    const runner = selected();
    if (runner !== undefined && !tabAvailable(runner, inspectorTab)) inspectorTab = 'overview';
  });
  const edit = (runner: Runner) => {
    editing = true;
    inspectorTab = 'configuration';
    modelID = runner.modelId ?? '';
    backend = runner.backend;
    device = runner.device ?? '';
    host = runner.host ?? '';
    port = runner.port !== undefined ? String(runner.port) : '';
    restartPolicy = runner.restartPolicy ?? 'never';
    // Command-line override is never pre-filled: the server redacts the command
    // for display, so echoing it back would persist a redacted argv.
    commandLine = '';
    validationError = '';
  };
  const saveEdit = (runner: Runner) => {
    if (modelID.trim() === '') {
      validationError = 'Model ID is required.';
      return;
    }
    if (backend.trim() === '') {
      validationError = 'Backend is required.';
      return;
    }
    const patch: Record<string, unknown> = {
      modelId: modelID.trim(),
      backend: backend.trim(),
      device: device.trim(),
      host: host.trim(),
      restartPolicy,
    };
    if (port.trim() !== '') {
      const parsed = Number(port);
      if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
        validationError = 'Port must be a whole number between 1 and 65535.';
        return;
      }
      patch.port = parsed;
    }
    if (commandLine.trim() !== '') patch.commandLine = commandLine.trim();
    onAction('patch', runner.id, patch);
    editing = false;
  };
  const setSort = (key: SortKey) => {
    if (sortKey === key) sortDirection = sortDirection === 'ascending' ? 'descending' : 'ascending';
    else {
      sortKey = key;
      sortDirection = 'ascending';
    }
  };
  const sortValue = (runner: Runner, key: SortKey): string | number => {
    switch (key) {
      case 'state': return runner.state;
      case 'role': return runner.role;
      case 'model': return runner.modelId ?? '';
      case 'runtime': return runner.runtime;
      case 'backend': return `${runner.backend} ${runner.device ?? ''}`;
      case 'health': return runner.health ?? '';
      default: return runner.id;
    }
  };
  const rows = () => [...(snapshot?.runners ?? [])].sort((left, right) => {
    const a = sortValue(left, sortKey);
    const b = sortValue(right, sortKey);
    const compared = typeof a === 'number' && typeof b === 'number' ? a - b : String(a).localeCompare(String(b));
    return sortDirection === 'ascending' ? compared : -compared;
  });
  const commandPreview = (runner: Runner) => runner.command?.length
    ? redactCommandForDisplay(runner.command).join(' ')
    : runner.launch
      ? 'Server did not expose a local command.'
      : 'External endpoint; no local command applies.';
  const endpointEvidence = (runner: Runner) => !runner.launch
    ? 'External endpoint hidden'
    : runner.port !== undefined
      ? `Managed port ${runner.port}`
      : 'Managed port not reported';
  const openClose = async (id: string, trigger: HTMLElement) => {
    closeID = id;
    closeTrigger = trigger;
    await tick();
    closeDialog?.showModal();
    closeCancel?.focus();
  };
  const dismissClose = async () => {
    if (closeDialog?.open) closeDialog.close();
    closeID = '';
    await tick();
    closeTrigger?.focus();
  };
  const confirmClose = async () => {
    const id = closeID;
    await dismissClose();
    onAction('close', id);
  };
</script>

{#if snapshot === undefined}
  <section class="workspace-empty" aria-live="polite"><p>Loading runner projection…</p></section>
{:else}
  <div class="runner-workspace">
    <section class="runner-table-wrap" aria-label="Runners">
      <table class="runner-table">
        <thead><tr>
          {#each [
            ['state', 'State'], ['role', 'Role'], ['id', 'Runner ID'], ['model', 'Model'],
            ['runtime', 'Runtime'], ['backend', 'Backend'], ['health', 'Health'],
          ] as [key, label]}
            <th aria-sort={sortKey === key ? sortDirection : 'none'}><button type="button" onclick={() => setSort(key as SortKey)}>{label}</button></th>
          {/each}
          <th>Actions</th>
        </tr></thead>
        <tbody>
          {#each rows() as runner (runner.id)}
            <tr class:selected={runner.id === selectedID}>
              <td>{runner.state}</td><td>{runner.role}</td><td><button type="button" onclick={() => select(runner)}>{runner.id}</button></td>
              <td>{runner.modelId || '—'}</td><td>{runner.runtime}</td><td>{runner.backend}{runner.device ? ` · ${runner.device}` : ''}</td>
              <td>{runner.health || 'unknown'}</td>
              <td class="runner-row-actions">{#if runner.launch}<button type="button" disabled={blocked(runner)} aria-label={`Restart ${runner.id}`} onclick={() => onAction('restart', runner.id)}>Restart</button>{/if}{#if isLiveManaged(runner)}<button type="button" disabled={blocked(runner)} aria-label={`Stop ${runner.id}`} onclick={() => onAction('stop', runner.id)}>Stop</button>{:else}<button class="runner-delete" type="button" disabled={blocked(runner)} aria-label={`Delete ${runner.id}`} onclick={(event) => void openClose(runner.id, event.currentTarget)}>Delete</button>{/if}</td>
            </tr>
          {:else}
            <tr><td colspan="8" class="workspace-muted">No runners.</td></tr>
          {/each}
        </tbody>
      </table>
    </section>
    {#if selected()}
      {@const runner = selected()!}
      {@const task = taskFor(runner)}
      {@const activeTask = activeTaskFor(runner)}
      <aside class="runner-inspector" aria-label={`${runner.id} inspector`}>
        <header><div><p class="eyebrow">Selected runner</p><h2>{runner.id}</h2></div><span>{runner.state} · {runner.health || 'unknown health'}</span></header>
        <div class="runner-controls">
          <button class="runner-btn-start" type="button" disabled={!runner.launch || blocked(runner)} onclick={() => onAction('start', runner.id)}>Start</button>
          <button type="button" disabled={!runner.launch || blocked(runner)} onclick={() => onAction('stop', runner.id)}>Stop</button>
          <button type="button" disabled={!runner.launch || blocked(runner)} onclick={() => onAction('restart', runner.id)}>Restart</button>
          <button type="button" disabled={blocked(runner)} onclick={() => onAction('route', runner.id, { role: runner.role })}>Route</button>
          <button type="button" disabled={!runner.launch || blocked(runner)} onclick={() => edit(runner)}>Edit</button>
          <button class="runner-btn-close" type="button" disabled={blocked(runner)} onclick={(event) => void openClose(runner.id, event.currentTarget)}>Close</button>
        </div>
        {#if busyByRunner[runner.id]}<p class="operation-note" role="status">{busyByRunner[runner.id]} request in progress…</p>{/if}
        {#if actionErrors[runner.id]}<p class="operation-error" role="alert">{actionErrors[runner.id]} Check the runner detail and resources, then retry the control.</p>{/if}
        {#if !runner.launch}<p class="restriction-note">External runner: lifecycle and configuration controls are unavailable. Route and Close remain available.</p>{/if}
        {#if task}
          <section class={`runner-task task-${task.status}`} aria-label="Runner task" role="status">
            <div><strong>{task.kind || 'task'} · {task.status}</strong><small>{task.progress?.message || task.summary || task.error || task.id}</small></div>
            {#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}
            {#if task.error}<p class="operation-error">{task.error}</p>{/if}
            {#if activeTask}<button type="button" disabled={taskBusy[activeTask.id]} onclick={() => onCancelTask(activeTask.id)}>{taskBusy[activeTask.id] ? 'Cancelling…' : 'Cancel task'}</button>{/if}
          </section>
        {/if}
        <div class="runner-tabs" role="tablist" aria-label="Runner details">
          {#each tabsFor(runner) as tab}
            <button
              id={tabID(tab)}
              type="button"
              role="tab"
              aria-selected={inspectorTab === tab}
              aria-controls={tabPanelID(tab)}
              tabindex={inspectorTab === tab ? 0 : -1}
              onclick={() => (inspectorTab = tab)}
              onkeydown={(event) => onTabKey(event, runner)}
            >{tab}</button>
          {/each}
        </div>
        <div
          class="runner-tab-panel"
          role="tabpanel"
          id={tabPanelID(inspectorTab)}
          aria-labelledby={tabID(inspectorTab)}
          tabindex="0"
        >
        {#if inspectorTab === 'overview'}
          <dl class="detail-list">
            <div><dt>Endpoint</dt><dd>{endpointEvidence(runner)}</dd></div><div><dt>PID</dt><dd>{runner.pid || '—'}</dd></div>
            <div><dt>Health check</dt><dd>{runner.lastHealthCheck || 'Not reported'}</dd></div><div><dt>Health failures</dt><dd>{runner.healthFailures ?? 0}</dd></div>
            <div><dt>Restart</dt><dd>{runner.restartPolicy || 'not reported'} · {runner.restartAttempts ?? 0} attempts</dd></div><div><dt>Log sequence</dt><dd>{runner.logSequence ?? 0}</dd></div>
            <div><dt>Detail</dt><dd>{runner.detail || runner.lastError || 'No detail supplied.'}</dd></div><div><dt>Route</dt><dd>{snapshot.routes[runner.role] === runner.id ? runner.role : 'not active'}</dd></div>
          </dl>
        {:else if inspectorTab === 'configuration'}
          {#if editing}
            <form class="runner-edit" onsubmit={(event) => { event.preventDefault(); saveEdit(runner); }}>
              <label>Model ID<input bind:value={modelID} aria-invalid={validationError.includes('Model')} /></label>
              <label>Backend<input bind:value={backend} aria-invalid={validationError.includes('Backend')} /></label>
              <label>Device<input bind:value={device} /></label>
              <label>Host<input bind:value={host} placeholder="127.0.0.1" autocomplete="off" spellcheck="false" /></label>
              <label>Port<input bind:value={port} inputmode="numeric" placeholder="auto" aria-invalid={validationError.includes('Port')} /></label>
              <label>Restart policy<select bind:value={restartPolicy}><option value="never">never</option><option value="on-failure">on-failure</option></select></label>
              <label class="command-override">Command-line override<textarea bind:value={commandLine} rows="2" placeholder="Blank keeps the server-planned command" autocomplete="off" spellcheck="false"></textarea></label>
              <p class="trust-note" role="note">Entering a command replaces the launch argv verbatim. Use only a trusted, correct command — a bad command can stop the runner from starting. The current command is redacted and is not pre-filled.</p>
              {#if validationError}<p class="operation-error" role="alert">{validationError}</p>{/if}
              <button type="submit">Save changes</button><button type="button" onclick={() => (editing = false)}>Cancel</button>
            </form>
          {:else}
            <dl class="detail-list"><div><dt>Model</dt><dd>{runner.modelId || '—'}</dd></div><div><dt>Command</dt><dd><code>{commandPreview(runner)}</code></dd></div><div><dt>Endpoint</dt><dd>{endpointEvidence(runner)}</dd></div></dl>
          {/if}
        {:else if inspectorTab === 'capabilities'}
          <dl class="detail-list">{#each Object.entries(runner.capabilities ?? {}) as [key, value]}<div><dt>{key}</dt><dd>{value}</dd></div>{/each}</dl>
        {:else}
          <ul class="scoped-log-list">{#each logs.filter((entry) => entry.source === `runner:${runner.id}`) as entry (`${entry.source}-${entry.seq}`)}<li><code>{entry.stream}</code> {entry.line}</li>{:else}<li class="workspace-muted">No buffered logs for this runner.</li>{/each}</ul>
        {/if}
        </div>
      </aside>
    {:else}
      <aside class="runner-inspector workspace-empty"><p>Select a runner for real configuration and control evidence.</p></aside>
    {/if}
  </div>
  {#if closeID}
    <dialog bind:this={closeDialog} class="confirmation" aria-labelledby="close-title" oncancel={(event) => { event.preventDefault(); void dismissClose(); }}><h2 id="close-title">Close {closeID}?</h2><p>Closing removes its route and stops its managed process when applicable.</p><div class="confirmation-actions"><button type="button" class="btn-destructive" onclick={() => void confirmClose()}>Close runner</button><button bind:this={closeCancel} type="button" class="btn-secondary" onclick={() => void dismissClose()}>Keep runner</button></div></dialog>
  {/if}
{/if}
