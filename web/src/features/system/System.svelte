<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Account from '../account/Account.svelte';
  import type { ApiClient } from '../../lib/api';
  import type { Task, WorkspaceSnapshot } from '../../lib/workspace';
  import { backendProbeTask, factoryReset, readSystem, readinessCounts, recoverRunner, setOverride, startProbe, type RecoveryCandidate, type SystemState } from './system';

  type Tone = 'neutral' | 'success' | 'warning' | 'danger';
  let { api, username, apiAddress, desktop, onSignOut, snapshot, taskBusy, onCancelTask, onRefresh, onReconnect, onNavigate, onActivity, onAnnounce }: {
    api?: ApiClient; snapshot?: WorkspaceSnapshot; taskBusy: Readonly<Record<string, boolean>>;
    username: string; apiAddress: string; desktop: boolean; onSignOut: () => void;
    onCancelTask: (id: string) => void; onRefresh: () => Promise<void>; onReconnect: () => Promise<void>;
    onNavigate: (path: '/' | '/runners' | '/launch' | '/resources' | '/system') => void; onActivity: (message: string, tone: Tone) => void; onAnnounce: (message: string) => void;
  } = $props();

  let system = $state<SystemState>();
  let loading = $state(true);
  let loadError = $state('');
  let busy = $state('');
  let actionError = $state('');
  let selectedRecovery = $state<RecoveryCandidate>();
  let recoveryError = $state('');
  let recoveryDialog = $state<HTMLDialogElement>();
  let recoveryCancel = $state<HTMLButtonElement>();
  let recoveryTrigger: HTMLElement | null = null;
  let resetDialog = $state<HTMLDialogElement>();
  let resetCancel = $state<HTMLButtonElement>();
  let resetTrigger: HTMLElement | null = null;
  let resetText = $state('');
  let resetResult = $state('');
  let lastTaskSignature = '';
  let loadEpoch = 0;

  const probeTask = (): Task | undefined => backendProbeTask(snapshot?.tasks ?? []);
  const active = (task?: Task): boolean => task?.status === 'pending' || task?.status === 'running';
  const counts = () => readinessCounts(snapshot?.readiness ?? { backends: [], doctorMessages: [], revision: 0 });
  const persistence = () => String(snapshot?.status.persistence ?? 'unknown');
  const persistenceError = () => String(snapshot?.status.persistenceError ?? '');
  const records = (value: unknown): Record<string, unknown>[] => Array.isArray(value) ? value.filter((item): item is Record<string, unknown> => typeof item === 'object' && item !== null) : [];
  const strings = (value: unknown): string[] => Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
  const taskDetail = (task: Task): string => task.status === 'failed' && task.error ? task.error : task.progress?.message || task.summary || task.error || task.id;

  onMount(() => void load());
  $effect(() => {
    const signature = (snapshot?.tasks ?? []).map((task) => `${task.id}:${task.status}`).join('|');
    if (system !== undefined && signature !== lastTaskSignature) { lastTaskSignature = signature; void load(false); }
  });

  async function load(showLoading = true): Promise<void> {
    if (api === undefined) { loading = false; return; }
    const epoch = ++loadEpoch;
    if (showLoading) loading = true;
    try { const next = await readSystem(api); if (epoch === loadEpoch) { system = next; loadError = ''; } }
    catch (error) { if (epoch === loadEpoch) loadError = message(error, 'System evidence could not be loaded.'); }
    finally { if (epoch === loadEpoch) loading = false; }
  }

  async function probe(markFailed: boolean): Promise<void> {
    if (api === undefined || busy || active(probeTask())) return;
    busy = markFailed ? 'probe-failed' : 'probe'; actionError = '';
    try {
      const result = await startProbe(api, markFailed);
      onActivity(`Backend probe accepted: ${result.taskId}`, 'neutral'); onAnnounce('Backend probe accepted.'); await onRefresh();
    } catch (error) { actionError = message(error, 'Backend probe could not start.'); onAnnounce(actionError); }
    finally { busy = ''; }
  }

  async function override(runtime: string, backend: string, action: 'enable' | 'disable' | 'clear'): Promise<void> {
    if (api === undefined || busy) return;
    busy = `override:${runtime}/${backend}`; actionError = '';
    try {
      await setOverride(api, runtime, backend, action, snapshot?.readiness.revision ?? 0);
      await Promise.all([onRefresh(), load(false)]); onActivity(`${runtime}/${backend} override ${action}d.`, 'warning');
    } catch (error) { actionError = message(error, 'Backend override failed. Refresh evidence and retry.'); onAnnounce(actionError); await onRefresh(); }
    finally { busy = ''; }
  }

  async function openRecovery(candidate: RecoveryCandidate, trigger: HTMLElement): Promise<void> {
    selectedRecovery = candidate; recoveryError = ''; recoveryTrigger = trigger; await tick(); recoveryDialog?.showModal(); recoveryCancel?.focus();
  }
  async function closeRecovery(): Promise<void> { recoveryDialog?.close(); selectedRecovery = undefined; recoveryError = ''; await tick(); recoveryTrigger?.focus(); }
  async function confirmRecovery(): Promise<void> {
    if (api === undefined || !selectedRecovery?.confirmationId || busy) return;
    busy = 'recovery'; actionError = '';
    try { await recoverRunner(api, selectedRecovery.confirmationId); onActivity(`Released stale runner on port ${selectedRecovery.port}.`, 'success'); await closeRecovery(); await load(false); }
    catch (error) { recoveryError = message(error, 'Stale runner recovery failed.'); onActivity(recoveryError, 'danger'); onAnnounce(recoveryError); }
    finally { busy = ''; }
  }

  async function openReset(trigger: HTMLElement): Promise<void> { resetTrigger = trigger; resetText = ''; resetResult = ''; await tick(); resetDialog?.showModal(); resetCancel?.focus(); }
  async function closeReset(): Promise<void> { resetDialog?.close(); await tick(); resetTrigger?.focus(); }
  async function reset(): Promise<void> {
    if (api === undefined || resetText !== 'RESET APP STATE' || busy) return;
    busy = 'reset'; actionError = '';
    try {
      const result = await factoryReset(api); resetResult = `Completed: ${result.cleared.join(', ')} cleared.`; onActivity('Factory reset completed.', 'warning'); onAnnounce(resetResult);
      await onReconnect(); await load(false);
    } catch (error) { actionError = message(error, 'Factory reset failed. State was not reported as cleared.'); resetResult = `Failed: ${actionError}`; onActivity(actionError, 'danger'); onAnnounce(actionError); }
    finally { busy = ''; }
  }

  function message(error: unknown, fallback: string): string { return error instanceof Error && error.message ? error.message : fallback; }
</script>

{#if api !== undefined}
  <section class="system-section account-section" aria-labelledby="account-title">
    <header><h2 id="account-title">Account</h2></header>
    <Account {api} {username} {apiAddress} {desktop} {onSignOut} />
  </section>
{/if}

{#if loading && system === undefined}<p class="system-state" role="status">Loading System evidence…</p>
{:else if system === undefined}<section class="system-error" role="alert"><strong>System unavailable</strong><p>{loadError}</p><button type="button" onclick={() => void load()}>Retry</button></section>
{:else}
  <section class="system-summary" aria-label="Readiness checklist">
    <article><span>Ready</span><strong>{counts().ready}</strong><small>effective available</small></article>
    <article><span>Needs evidence</span><strong>{counts().warning}</strong><small>unknown / likely / degraded</small></article>
    <article><span>Blocked</span><strong>{counts().blocked}</strong><small>missing / unsupported / override</small></article>
    <article class:danger={persistenceError() !== ''}><span>Persistence</span><strong>{persistence()}</strong><small>{persistenceError() || 'database projection healthy'}</small></article>
  </section>
  {#if loadError}<div class="system-refresh-error" role="alert"><span>{loadError} Existing evidence remains visible.</span><button type="button" onclick={() => void load(false)}>Retry refresh</button></div>{/if}
  {#if actionError}<p class="operation-error" role="alert">{actionError}</p>{/if}

  <section class="system-section" aria-labelledby="inventory-title"><header><div><p class="eyebrow">Host evidence</p><h2 id="inventory-title">Hardware inventory</h2></div><span>{String(snapshot?.hardware.os ?? 'unknown')} · {String(snapshot?.hardware.architecture ?? 'unknown')}</span></header>
    <dl class="inventory"><div><dt>CPU</dt><dd>{String((snapshot?.hardware.cpu as Record<string, unknown> | undefined)?.model ?? 'unknown')} · {String((snapshot?.hardware.cpu as Record<string, unknown> | undefined)?.logicalCores ?? '?')} logical cores</dd></div><div><dt>GPUs</dt><dd>{#each records(snapshot?.hardware.gpus) as gpu}{@const cuda = typeof gpu.cuda === 'object' && gpu.cuda !== null ? gpu.cuda as Record<string, unknown> : undefined}<p><strong>{String(gpu.id || 'unidentified')}</strong> · {String(gpu.name || 'unnamed')} · {String(gpu.vendor || 'unknown vendor')} · {strings(gpu.accelerators).join(', ') || 'no accelerators'}{cuda ? ` · driver CUDA ${String(cuda.driverSupportedVersion || 'unknown')} · toolkit CUDA ${String(cuda.toolkitVersion || 'unknown')}` : ''}</p>{:else}<p>No GPU evidence reported.</p>{/each}</dd></div><div><dt>Accelerators</dt><dd>{#each records(snapshot?.hardware.accelerators) as accelerator}<p><strong>{String(accelerator.id || 'unknown')}</strong> · {String(accelerator.state || 'unknown')} · {String(accelerator.source || 'source unavailable')}</p>{:else}<p>No accelerator evidence reported.</p>{/each}</dd></div></dl>
  </section>

  <section class="system-section" aria-labelledby="matrix-title"><header><div><p class="eyebrow">Truth stays separated</p><h2 id="matrix-title">Backend readiness matrix</h2></div><span>revision {snapshot?.readiness.revision ?? 0}</span></header>
    <div class="matrix" role="list">
      {#each snapshot?.readiness.backends ?? [] as backend (`${backend.runtime}/${backend.backend}`)}
        <article class="backend-card" data-state={backend.effectiveState || backend.state} role="listitem">
          <header><strong>{backend.runtime}/{backend.backend}</strong><span aria-label={`Effective state ${backend.effectiveState || backend.state}`}>● {backend.effectiveState || backend.state}</span></header>
          <dl><div><dt>Detected</dt><dd>{backend.detectedState || 'unknown'} · {backend.detectedDetail || backend.reason}</dd></div><div><dt>Probe</dt><dd>{backend.probeState || 'unknown'} · {backend.probeDetail || 'No probe evidence'}</dd></div><div><dt>Override</dt><dd>{backend.operatorOverride || 'default'}</dd></div><div><dt>Devices</dt><dd>{backend.devices?.join(', ') || 'none reported'}</dd></div><div><dt>Evidence</dt><dd>{backend.lastEvidenceAt || 'not recorded'}</dd></div></dl>
          {#if (backend.operatorOverride || 'default') !== 'default'}<p class="override-warning" role="note">⚠ Operator override changes Launch visibility. It does not prove this backend works.</p>{/if}
          <details><summary>Evidence and recovery</summary><p>{backend.reason}</p><p>{backend.sources.join(', ')}</p>{#each backend.doctorMessages ?? [] as item}<p>{item}</p>{/each}</details>
          <div class="system-actions"><button type="button" disabled={busy !== ''} onclick={() => void override(backend.runtime, backend.backend, 'disable')}>Disable</button><button type="button" disabled={busy !== ''} onclick={() => void override(backend.runtime, backend.backend, 'enable')}>Enable with warning</button><button type="button" disabled={busy !== '' || (backend.operatorOverride || 'default') === 'default'} onclick={() => void override(backend.runtime, backend.backend, 'clear')}>Clear override</button></div>
        </article>
      {/each}
    </div>
  </section>

  <section class="system-section" aria-labelledby="probe-title"><header><div><p class="eyebrow">Cancellable shared task</p><h2 id="probe-title">Backend probes</h2></div><span>{probeTask()?.status ?? 'not run'}</span></header>
    <p>Both actions run managed LiteRT CPU and GPU probes with the selected runtime and default main model.</p>
    {#if probeTask()}{@const task = probeTask()!}<div class="probe-task"><strong>{task.status}</strong><span>{taskDetail(task)}</span>{#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}</div>{/if}
    <div class="system-actions">{#if active(probeTask())}<button type="button" disabled={taskBusy[probeTask()!.id]} onclick={() => onCancelTask(probeTask()!.id)}>{taskBusy[probeTask()!.id] ? 'Cancelling…' : 'Cancel probe'}</button>{:else}<button type="button" disabled={busy !== ''} onclick={() => void probe(false)}>Run probes</button><button type="button" disabled={busy !== ''} onclick={() => void probe(true)}>Run and mark failed</button>{/if}</div>
    {#each snapshot?.readiness.doctorMessages ?? [] as item}<p class="doctor">Recovery: {item}</p>{/each}
  </section>

  <section class="system-section" aria-labelledby="paths-title"><header><div><p class="eyebrow">Recommended local paths</p><h2 id="paths-title">Runtime and persistence paths</h2></div><button type="button" onclick={() => onNavigate('/resources')}>Open Resources</button></header>
    <dl class="paths"><div><dt>Database</dt><dd><code>{system.host.database.path}</code></dd></div><div><dt>Backend evidence</dt><dd><code>{system.host.backendConfig.path}</code></dd></div><div><dt>LiteRT</dt><dd><code>{system.host.liteRTRuntimes.path}</code></dd></div><div><dt>llama.cpp</dt><dd><code>{system.host.llamaRuntimes.path}</code></dd></div></dl>
    {#each system.runtimes as runtime}<p><strong>{runtime.label}</strong> · {runtime.selected ? 'selected' : runtime.installed ? 'installed' : 'recommended'} · <code>{runtime.targetFolder}</code>{runtime.missingPrerequisites?.length ? ` · missing ${runtime.missingPrerequisites.join(', ')}` : ''}</p>{/each}
  </section>

  <section class="system-section danger-zone" aria-labelledby="maintenance-title"><header><div><p class="eyebrow">Danger zone</p><h2 id="maintenance-title">Maintenance</h2></div><span>Exact, restricted operations only</span></header>
    <h3>Known stale runner candidates</h3>
    {#if system.recovery.length === 0}<p>No configured/default runner ports currently need recovery.</p>{/if}
    {#each system.recovery as candidate}<article class="recovery"><span>Port {candidate.port} · PID {candidate.pid || 'unknown'} · {candidate.command || 'command unavailable'}</span>{#if candidate.killable}<button type="button" onclick={(event) => void openRecovery(candidate, event.currentTarget)}>Inspect and recover…</button>{:else}<strong>Not killable · {candidate.reason || 'restricted evidence failed'}</strong>{/if}</article>{/each}
    <h3>Factory Reset</h3><p>Clears database state and backend probe config. Models and runtime installs remain. Stop active managed runners first.</p><button class="danger" type="button" disabled={busy === 'reset'} onclick={(event) => void openReset(event.currentTarget)}>Factory Reset…</button>
  </section>

  {#if selectedRecovery}<dialog bind:this={recoveryDialog} class="system-confirm" aria-labelledby="recovery-confirm-title" oncancel={(event) => { event.preventDefault(); void closeRecovery(); }}><h2 id="recovery-confirm-title">Recover exact stale runner?</h2><p>Port <strong>{selectedRecovery.port}</strong>, PID <strong>{selectedRecovery.pid}</strong></p><p><code>{selectedRecovery.command}</code></p><p>Only this opaque, short-lived candidate can be terminated. Process identity is rechecked before action.</p>{#if recoveryError}<p class="system-confirm-error" role="alert">{recoveryError} Retry this exact process or skip and keep it.</p>{/if}<div class="system-confirm-actions"><button class="danger" type="button" disabled={busy === 'recovery'} onclick={() => void confirmRecovery()}>{busy === 'recovery' ? 'Recovering…' : recoveryError ? 'Retry exact process' : 'Recover exact process'}</button><button bind:this={recoveryCancel} type="button" onclick={() => void closeRecovery()}>Skip and keep process</button></div></dialog>{/if}
  <dialog bind:this={resetDialog} class="system-confirm" aria-labelledby="reset-confirm-title" oncancel={(event) => { event.preventDefault(); void closeReset(); }}><h2 id="reset-confirm-title">Factory Reset confirmation</h2><p>Destructive confirmation: database state and backend probe config are cleared. Models and runtime installs remain.</p><label><span>Type RESET APP STATE</span><input bind:value={resetText} autocomplete="off" /></label><div class="system-confirm-actions"><button class="danger" type="button" disabled={resetText !== 'RESET APP STATE' || busy === 'reset'} onclick={() => void reset()}>{busy === 'reset' ? 'Resetting…' : 'Clear database state and probe config'}</button><button bind:this={resetCancel} type="button" onclick={() => void closeReset()}>Cancel</button></div>{#if resetResult}<p role="status">{resetResult}</p>{/if}</dialog>
{/if}

<style>
  .account-section { margin-bottom: .8rem; }
  .system-summary{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:.65rem}.system-summary article,.system-section{background:color-mix(in srgb,var(--surface) 92%,transparent);border-radius:var(--radius-surface);box-shadow:var(--edge)}.backend-card{border:1px solid var(--border);background:var(--raised);border-radius:9px;box-shadow:var(--edge)}.system-summary article{padding:.7rem .85rem;display:grid;gap:.15rem;animation:rise 360ms cubic-bezier(.16,1,.3,1) both}.system-summary article:nth-child(2){animation-delay:40ms}.system-summary article:nth-child(3){animation-delay:80ms}.system-summary article:nth-child(4){animation-delay:120ms}.system-summary span,.system-summary small,.system-section header>span{color:var(--secondary-text)}.system-summary span{font-size:11px;font-weight:500;letter-spacing:.04em;text-transform:uppercase}.system-summary strong{font-size:1.1rem;font-weight:600}.system-summary .danger{box-shadow:var(--edge),inset 2px 0 0 var(--danger)}.system-section{margin-top:.8rem;padding:.9rem}.system-section>header,.backend-card>header,.recovery{display:flex;align-items:flex-start;justify-content:space-between;gap:1rem}.system-section>header{padding-bottom:.55rem;border-bottom:1px solid var(--hairline);margin-bottom:.7rem}.system-section h2,.system-section h3{margin:.1rem 0;font-size:15px}.inventory,.paths,.backend-card dl{display:grid;gap:.35rem}.inventory div,.paths div,.backend-card dl div{display:grid;grid-template-columns:8rem minmax(0,1fr);gap:.7rem}.inventory dt,.paths dt,.backend-card dt{color:var(--secondary-text);font-size:12px;font-weight:500}.inventory dd,.paths dd,.backend-card dd{margin:0;overflow-wrap:anywhere;font-size:12px;font-weight:400}.matrix{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.65rem;margin-top:.7rem}.backend-card{padding:.8rem}.backend-card>header{font-size:11px;font-weight:600;letter-spacing:.04em;text-transform:uppercase}.backend-card[data-state="available"]{border-color:color-mix(in srgb,var(--success) 35%,transparent);box-shadow:var(--edge),inset 2px 0 0 var(--success)}.backend-card[data-state="available"] header span{color:var(--success)}.backend-card[data-state="blocked"],.backend-card[data-state="missing"],.backend-card[data-state="unsupported"]{border-color:color-mix(in srgb,var(--danger) 45%,transparent);box-shadow:var(--edge),inset 2px 0 0 var(--danger)}.backend-card[data-state="degraded"]{border-color:color-mix(in srgb,var(--warning) 45%,transparent);box-shadow:var(--edge),inset 2px 0 0 var(--warning)}.backend-card[data-state="likely"],.backend-card[data-state="unknown"]{border-color:var(--border);box-shadow:var(--edge)}.backend-card details{margin-top:.5rem}.override-warning,.doctor{color:var(--warning);font-size:11px;font-weight:500}.system-actions{display:flex;flex-wrap:wrap;gap:.45rem;margin-top:.65rem}.system-actions button{min-height:30px;font-size:12px}.probe-task{display:grid;grid-template-columns:auto 1fr;gap:.35rem .8rem;padding:.6rem;border-radius:8px;background:var(--raised);box-shadow:var(--edge)}.probe-task progress{grid-column:1/-1;width:100%}.paths code,.system-confirm code{overflow-wrap:anywhere;font-size:11px}.danger-zone{box-shadow:var(--edge),inset 2px 0 0 var(--danger)}.recovery{padding:.6rem;border-block-start:1px solid var(--hairline)}.danger,.danger-zone .danger{color:var(--danger)}.system-confirm{position:fixed;inset:auto;top:50%;left:50%;width:min(38rem,calc(100vw - 2rem));max-height:calc(100vh - 2rem);margin:0;transform:translate(-50%,-50%);overflow:auto;border:0;border-radius:14px;background:var(--raised);color:var(--primary-text);padding:1rem;box-shadow:var(--shadow),inset 2px 0 0 var(--danger);z-index:30}.system-confirm[open]{display:flex;flex-direction:column;align-items:stretch;gap:1rem;animation:dialog-in 220ms cubic-bezier(.16,1,.3,1)}.system-confirm::backdrop{background:var(--overlay);backdrop-filter:blur(4px);animation:fade-in 200ms ease}.system-confirm h2,.system-confirm p{margin:0}.system-confirm label{display:flex;flex-direction:column;gap:.5rem}.system-confirm input{box-sizing:border-box;width:100%;min-height:38px;padding:.55rem;border:1px solid var(--border);border-radius:99px;background:var(--surface);color:var(--primary-text)}.system-confirm-error{padding:.7rem;border-radius:8px;background:color-mix(in srgb,var(--danger) 9%,transparent);box-shadow:inset 2px 0 0 var(--danger);color:var(--danger)}.system-confirm-actions{display:grid;grid-template-columns:1fr;gap:.6rem}.system-confirm-actions button{width:100%;padding:.6rem;border:1px solid var(--border);border-radius:9px;background:var(--surface);white-space:normal}.system-refresh-error,.system-error{padding:.8rem;border-radius:9px;background:color-mix(in srgb,var(--danger) 9%,transparent);box-shadow:inset 2px 0 0 var(--danger);margin-top:.7rem}@media(max-width:900px){.system-summary,.matrix{grid-template-columns:1fr}.system-section{padding:.75rem}.system-section>header,.recovery{flex-direction:column}.inventory div,.paths div,.backend-card dl div{grid-template-columns:1fr}}
</style>
