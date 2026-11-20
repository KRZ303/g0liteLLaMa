<script lang="ts">
  import { X } from '@lucide/svelte';

  import type { ApiClient, LogEntry } from '../../lib/api';
  import type { BackendReadinessRecord, Runner, WorkspaceSnapshot } from '../../lib/workspace';
  import Runners from '../runners/Runners.svelte';
  import { runnersByRole } from '../runners/runners';
  import {
    createLaunchAPI,
    type LaunchDiscovery,
    type LaunchModel,
    type LaunchPreset,
  } from '../launch/launch';

  type Role = 'main' | 'embedding' | 'reranking';
  type RunnerAction = 'start' | 'stop' | 'restart' | 'route' | 'close' | 'patch';
  type Tone = 'neutral' | 'success' | 'warning' | 'danger';

  interface RoleSelection {
    runtime: string;
    modelId: string;
  }

  let {
    api,
    snapshot,
    selectedRunnerID,
    logs,
    busyByRunner,
    actionErrors,
    taskBusy,
    onSelectRunner,
    onRunnerAction,
    onCancelTask,
    onLaunch,
    onInstall,
    onActivity,
  }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    selectedRunnerID: string;
    logs: readonly LogEntry[];
    busyByRunner: Readonly<Record<string, string>>;
    actionErrors: Readonly<Record<string, string>>;
    taskBusy: Readonly<Record<string, boolean>>;
    onSelectRunner: (id: string) => void;
    onRunnerAction: (action: RunnerAction, id: string, body?: Record<string, unknown>) => void;
    onCancelTask: (id: string) => void;
    onLaunch: (preset: LaunchPreset) => void;
    onInstall: (runtime: string) => void;
    onActivity: (message: string, tone: Tone) => void;
  } = $props();

  const roles: Role[] = ['main', 'embedding', 'reranking'];
  const runtimeOrder = [
    { id: 'llamacpp', label: 'llama.cpp' },
    { id: 'litert', label: 'LiteRT-LM' },
  ];

  let discovery = $state<LaunchDiscovery>();
  let discoveryError = $state('');
  let discoveryAPI: ApiClient | undefined;
  let selections = $state<Record<Role, RoleSelection>>({
    main: { runtime: '', modelId: '' },
    embedding: { runtime: '', modelId: '' },
    reranking: { runtime: '', modelId: '' },
  });
  let initializedRoles = $state<Record<Role, boolean>>({ main: false, embedding: false, reranking: false });

  $effect(() => {
    if (api !== undefined && api !== discoveryAPI) {
      discoveryAPI = api;
      void loadDiscovery(api);
    }
  });

  $effect(() => {
    if (snapshot === undefined || (discovery === undefined && !discoveryError)) return;
    for (const role of roles) {
      if (initializedRoles[role]) continue;
      const runner = snapshot.runners.find((candidate) => candidate.id === snapshot.routes[role]);
      if (runner?.modelId) selections[role] = { runtime: runner.runtime, modelId: runner.modelId };
      initializedRoles[role] = true;
    }
  });

  async function loadDiscovery(client: ApiClient): Promise<void> {
    discoveryError = '';
    try {
      discovery = await createLaunchAPI(client).discover();
    } catch (error) {
      discoveryError = error instanceof Error ? error.message : 'Runtime discovery failed.';
      onActivity(`Dashboard runtime discovery failed: ${discoveryError}`, 'warning');
    }
  }

  const record = (value: unknown): Record<string, unknown> =>
    typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : {};
  const text = (value: unknown) => typeof value === 'string' && value.trim() !== '' ? value : '';
  const number = (value: unknown) => typeof value === 'number' && Number.isFinite(value) ? value : undefined;
  const records = (value: unknown) => Array.isArray(value) ? value.map(record) : [];
  const roleLabel = (role: Role) => role === 'main' ? 'Main agent' : role === 'embedding' ? 'Embeddings' : 'Reranking';
  const live = (runner: Runner) => ['running', 'external', 'starting'].includes(runner.state);

  function hardwareFacts(): Array<{ label: string; value: string; detail: string }> {
    const hardware = snapshot?.hardware ?? {};
    const cpu = record(hardware.cpu);
    const cores = number(cpu.logicalCores);
    const gpus = records(hardware.gpus);
    const accelerators = records(hardware.accelerators);
    const npus = accelerators.filter((item) => {
      const value = `${text(item.id)} ${text(item.name)} ${text(item.kind)}`.toLowerCase();
      return value.includes('npu') || value.includes('neural') || value.includes('ane');
    });
    return [
      {
        label: 'OS',
        value: [text(hardware.os), text(hardware.osVersion)].filter(Boolean).join(' ') || 'N/A',
        detail: text(hardware.architecture),
      },
      {
        label: 'CPU',
        value: text(cpu.model) || 'N/A',
        detail: cores === undefined ? '' : `${cores} logical cores`,
      },
      {
        label: 'GPUs',
        value: gpus.length ? gpus.map((gpu) => text(gpu.name) || text(gpu.id)).filter(Boolean).join(' · ') || 'N/A' : 'N/A',
        detail: gpus.map((gpu) => text(gpu.vendor)).filter(Boolean).join(' · '),
      },
      {
        label: 'NPUs',
        value: npus.length ? npus.map((npu) => text(npu.name) || text(npu.id)).filter(Boolean).join(' · ') || 'N/A' : 'N/A',
        detail: npus.map((npu) => text(npu.state)).filter(Boolean).join(' · '),
      },
    ];
  }

  const runtime = (id: string) => discovery?.runtimes.find((candidate) => candidate.id === id);
  const runtimeBackends = (id: string) => snapshot?.readiness.backends.filter((backend) => backend.runtime === id) ?? [];
  const installed = (id: string) => runtime(id)?.installed ?? runtimeBackends(id).some((backend) =>
    ['available', 'likely', 'degraded'].includes(backend.state));
  const backendClass = (backend: BackendReadinessRecord) => {
    const unprobed = backend.reason.toLowerCase().includes('requires a live');
    if (backend.state === 'unsupported' || (backend.state === 'unknown' && !unprobed)) return 'unsupported';
    return backend.state === 'available' || backend.state === 'likely' ? 'available' : 'muted';
  };

  function localModels(role: Role, runtimeID = ''): LaunchModel[] {
    if (discovery !== undefined) {
      return discovery.models.filter((model) =>
        model.role === role && model.state === 'present' && (runtimeID === '' || model.runtime === runtimeID));
    }
    return (snapshot?.models ?? [])
      .filter((model) => model.role === role && model.state === 'present' && (runtimeID === '' || model.runtime === runtimeID))
      .map((model) => ({ ...model, role: model.role as Role, filename: model.id, targetPath: '' }));
  }

  const roleRuntimes = (role: Role) => discovery === undefined
    ? runtimeOrder.filter((candidate) => installed(candidate.id) && localModels(role, candidate.id).length > 0)
    : discovery.runtimes.filter((candidate) => candidate.installed && candidate.supportedRoles.includes(role));
  const runtimeLabel = (id: string) => runtimeOrder.find((candidate) => candidate.id === id)?.label ?? id;

  function chooseRuntime(role: Role, runtimeID: string): void {
    const models = localModels(role, runtimeID);
    selections[role] = { runtime: runtimeID, modelId: models.length === 1 ? models[0].id : '' };
  }

  function chooseModel(role: Role, modelID: string): void {
    const model = localModels(role).find((candidate) => candidate.id === modelID);
    selections[role] = model === undefined
      ? { runtime: '', modelId: '' }
      : { runtime: model.runtime, modelId: model.id };
  }

  function clearSelection(role: Role): void {
    selections[role] = { runtime: '', modelId: '' };
  }

  const matchingRunner = (role: Role) => {
    const selected = selections[role];
    return runnersByRole(snapshot?.runners ?? [], role).find((runner) =>
      runner.runtime === selected.runtime && runner.modelId === selected.modelId && live(runner));
  };

  function runRoleAction(role: Role): void {
    const runner = matchingRunner(role);
    if (runner !== undefined) {
      onRunnerAction('route', runner.id, { role });
      return;
    }
    onLaunch({ role, runtime: selections[role].runtime, modelId: selections[role].modelId });
  }

  const roleAction = (role: Role) => {
    const runner = matchingRunner(role);
    if (runner === undefined) return 'Start';
    return snapshot?.routes[role] === runner.id ? 'Active' : 'Use';
  };
</script>

{#if snapshot === undefined}
  <section class="workspace-empty" aria-live="polite"><p>Loading dashboard evidence…</p></section>
{:else}
  <div class="dashboard-workspace">
    <section class="dashboard-tile system-tile" aria-label="System and runtime readiness">
      <section class="dashboard-ledger-section" aria-labelledby="machine-title">
        <header><h2 id="machine-title">This machine</h2><span>Local hardware inventory</span></header>
        <dl class="machine-ledger">
          {#each hardwareFacts() as fact}
            <div><dt>{fact.label}</dt><dd class:val-na={fact.value === 'N/A'}>{fact.value}{#if fact.detail}<small>{fact.detail}</small>{/if}</dd></div>
          {/each}
        </dl>
      </section>

      <div class="runtime-grid">
        {#each runtimeOrder as item}
          <section class="dashboard-ledger-section runtime-ledger" aria-labelledby={`runtime-${item.id}-title`}>
            <header>
              <h2 id={`runtime-${item.id}-title`}>{item.label}</h2>
              <strong class:installed={installed(item.id)}>{discovery === undefined && !discoveryError && !installed(item.id) ? 'Checking' : installed(item.id) ? 'Installed' : 'Missing'}</strong>
            </header>
            <ul aria-label={`${item.label} backends`}>
              {#each runtimeBackends(item.id) as backend (backend.key)}
                <li class={backendClass(backend)} title={backend.reason}>
                  <span>{backend.backend}</span><small>{backend.state}</small>
                </li>
              {:else}
                <li class="muted"><span>No backend evidence</span><small>unknown</small></li>
              {/each}
            </ul>
          </section>
        {/each}
      </div>
    </section>

    <section class="dashboard-tile workbench-tile" aria-label="Routes and runners">
      <div class="role-grid">
        {#each roles as role}
          {@const selection = selections[role]}
          {@const action = roleAction(role)}
          <section class="dashboard-ledger-section role-ledger" data-role={role} aria-labelledby={`role-${role}-title`}>
            <header><h2 id={`role-${role}-title`}>{roleLabel(role)}</h2><span>{snapshot.routes[role] ? `Route: ${snapshot.routes[role]}` : 'No active route'}</span></header>
            <div class="role-pair">
              <label>
                <span>Runtime</span>
                <span class="clearable-select">
                  <select aria-label={`${roleLabel(role)} runtime`} bind:value={selection.runtime} onchange={(event) => chooseRuntime(role, event.currentTarget.value)}>
                    <option value="">Choose runtime</option>
                    {#if selection.runtime && !roleRuntimes(role).some((candidate) => candidate.id === selection.runtime)}<option value={selection.runtime}>{runtimeLabel(selection.runtime)}</option>{/if}
                    {#each roleRuntimes(role) as candidate}<option value={candidate.id}>{candidate.label}</option>{/each}
                  </select>
                  <span class="clearable-select-value" class:placeholder={!selection.runtime} aria-hidden="true">{selection.runtime ? runtimeLabel(selection.runtime) : 'Choose runtime'}</span>
                  {#if selection.runtime}<button type="button" aria-label={`Clear ${roleLabel(role)} selection`} onclick={() => clearSelection(role)}><X size={13} /></button>{/if}
                </span>
              </label>
              <label>
                <span>Model</span>
                <span class="clearable-select">
                  <select aria-label={`${roleLabel(role)} model`} bind:value={selection.modelId} onchange={(event) => chooseModel(role, event.currentTarget.value)}>
                    <option value="">Choose model</option>
                    {#if selection.modelId && !localModels(role, selection.runtime).some((model) => model.id === selection.modelId)}<option value={selection.modelId}>{selection.modelId}</option>{/if}
                    {#each localModels(role, selection.runtime) as model}<option value={model.id}>{model.filename || model.id}</option>{/each}
                  </select>
                  <span class="clearable-select-value" class:placeholder={!selection.modelId} aria-hidden="true">{selection.modelId || 'Choose model'}</span>
                  {#if selection.modelId}<button type="button" aria-label={`Clear ${roleLabel(role)} selection`} onclick={() => clearSelection(role)}><X size={13} /></button>{/if}
                </span>
              </label>
              {#if selection.runtime && selection.modelId}
                <button class="role-action" type="button" disabled={action === 'Active'} onclick={() => runRoleAction(role)}>{action}</button>
              {/if}
            </div>
          </section>
        {/each}
      </div>

      <section class="dashboard-ledger-section runners-ledger" aria-labelledby="runners-title">
        <header>
          <h2 id="runners-title">Runners</h2>
          <div class="runtime-actions">
            {#each runtimeOrder as item}
              <button
                type="button"
                disabled={discovery === undefined && !discoveryError}
                onclick={() => installed(item.id) ? onLaunch({ runtime: item.id }) : onInstall(item.id)}
              >{installed(item.id) ? `Launch ${item.label}` : `Install ${item.label}`}</button>
            {/each}
          </div>
        </header>
        <Runners
          {snapshot}
          selectedID={selectedRunnerID}
          {logs}
          {busyByRunner}
          {actionErrors}
          {taskBusy}
          onSelect={onSelectRunner}
          onAction={onRunnerAction}
          {onCancelTask}
        />
      </section>
    </section>
  </div>
{/if}
