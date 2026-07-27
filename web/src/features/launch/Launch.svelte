<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { Check, ChevronLeft, ChevronRight, Clipboard, RefreshCw, Rocket, RotateCcw, Save, SlidersHorizontal } from 'lucide-svelte';

  import { ApiError, type ApiClient } from '../../lib/api';
  import type { Task, WorkspaceSnapshot } from '../../lib/workspace';
  import {
    applicableLaunchOptions,
    copySelection,
    createLaunchAPI,
    isStaleLaunchPlan,
    sameLaunchProfileKey,
    selectionForLaunchProfile,
    type LaunchDiscovery,
    type LaunchModel,
    type LaunchMutation,
    type LaunchOption,
    type LaunchPlan,
    type LaunchRole,
    type LaunchSelection,
    type RecoveryCandidate,
  } from './launch';

  type Tone = 'neutral' | 'success' | 'warning' | 'danger';

  let {
    api,
    snapshot,
    taskBusy,
    onCancelTask,
    onRefresh,
    onRunnerReady,
    onActivity,
    onAnnounce,
  }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    taskBusy: Readonly<Record<string, boolean>>;
    onCancelTask: (id: string) => void;
    onRefresh: () => Promise<void>;
    onRunnerReady: (id: string) => void;
    onActivity: (message: string, tone: Tone) => void;
    onAnnounce: (message: string) => void;
  } = $props();

  let stage = $state(0);
  let discovery = $state<LaunchDiscovery>();
  let selection = $state<LaunchSelection>();
  let plan = $state<LaunchPlan>();
  let launchMutation = $state<LaunchMutation>();
  let recovery = $state<RecoveryCandidate>();
  let loading = $state(true);
  let planning = $state(false);
  let launching = $state(false);
  let profileBusy = $state(false);
  let error = $state('');
  let profileMessage = $state('');
  let copyMessage = $state('');
  let openedRunnerID = $state('');
  let skippedRecoveryPort = $state<number>();
  let recoveryDialog = $state<HTMLDialogElement>();

  const launchAPI = () => api === undefined ? undefined : createLaunchAPI(api);
  const models = () => discovery?.models.filter((model) => model.role === selection?.role) ?? [];
  const selectedModel = () => discovery?.models.find((model) => model.id === selection?.modelId);
  const runtimeMatchesModel = (runtimeID: string) => {
    const model = selectedModel();
    return model === undefined || model.runtime === runtimeID;
  };
  const runtime = () => discovery?.runtimes.find((candidate) => candidate.id === selection?.runtime);
  const variants = () => selection?.runtime === 'llamacpp'
    ? discovery?.variants.filter((candidate) => candidate.backend === selection?.backend) ?? []
    : [];
  const variant = () => discovery?.variants.find((candidate) => candidate.name === selection?.variant);
  const devices = () => variant()?.devices ?? [];
  const options = () => selection === undefined || discovery === undefined
    ? []
    : applicableLaunchOptions(discovery.options, selection);
  const launchTask = (): Task | undefined => snapshot?.tasks.find((task) => task.id === launchMutation?.taskId);
  const roleLabel = (role: LaunchRole) => role === 'main' ? 'Main' : role === 'embedding' ? 'Embedding' : 'Reranking';
  const modelLabel = (model: LaunchModel) => model.filename || model.id;
  const stageReady = () => {
    if (selection === undefined) return false;
    if (stage === 0) return selection.modelId !== '';
    if (stage === 1) return selection.modelId !== '' && selection.runtime !== '' && selection.backend !== '' &&
      (selection.runtime !== 'llamacpp' || selection.variant !== '');
    return plan !== undefined && plan.blockers.length === 0 && recovery === undefined;
  };

  $effect(() => {
    const task = launchTask();
    const runnerID = launchMutation?.runnerId ?? '';
    const runnerPresent = snapshot?.runners.some((runner) => runner.id === runnerID) === true;
    if (task?.status === 'completed' && runnerPresent && runnerID !== '' && openedRunnerID !== runnerID) {
      openedRunnerID = runnerID;
      onActivity(`Runner ${runnerID} launched.`, 'success');
      onAnnounce(`Runner ${runnerID} launched and opened.`);
      onRunnerReady(runnerID);
    }
  });

  $effect(() => {
    if (recovery !== undefined && recoveryDialog !== undefined && !recoveryDialog.open) {
      recoveryDialog.showModal();
      void tick().then(() => recoveryDialog?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus());
    }
  });

  onMount(() => void refreshDiscovery());

  export async function refreshDiscovery(): Promise<void> {
    const client = launchAPI();
    if (client === undefined) {
      loading = false;
      error = 'Launch discovery is unavailable until the local service connects.';
      return;
    }
    loading = true;
    error = '';
    try {
      discovery = await client.discover();
      selection = copySelection(discovery.defaultSelection);
      if (discovery.errors.length > 0) error = discovery.errors.join(' ');
    } catch (failure) {
      error = message(failure, 'Launch discovery failed.');
    } finally {
      loading = false;
    }
  }

  function invalidatePlan(): void {
    plan = undefined;
    recovery = undefined;
    launchMutation = undefined;
    skippedRecoveryPort = undefined;
    copyMessage = '';
    error = '';
  }

  function chooseRole(role: LaunchRole): void {
    if (selection === undefined || discovery === undefined) return;
    selection.role = role;
    if (!models().some((model) => model.id === selection?.modelId)) selection.modelId = '';
    selection = selectionForLaunchProfile(discovery.profiles, selection);
    if (!models().some((model) => model.id === selection?.modelId)) selection.modelId = '';
    invalidatePlan();
  }

  function chooseRuntime(runtimeID: string): void {
    if (selection === undefined || discovery === undefined) return;
    if (!runtimeMatchesModel(runtimeID)) selection.modelId = '';
    selection.runtime = runtimeID;
    selection.backend = '';
    selection.variant = '';
    selection.device = '';
    selection = selectionForLaunchProfile(discovery.profiles, selection);
    invalidatePlan();
  }

  function chooseBackend(backend: string): void {
    if (selection === undefined || discovery === undefined) return;
    selection.backend = backend;
    selection.variant = '';
    selection.device = '';
    selection = selectionForLaunchProfile(discovery.profiles, selection);
    invalidatePlan();
  }

  function chooseVariant(name: string): void {
    if (selection === undefined || discovery === undefined) return;
    selection.variant = name;
    const selectedVariant = discovery.variants.find((candidate) => candidate.name === name);
    const device = selectedVariant?.devices.find((candidate) => candidate.verified);
    selection.device = device?.target || device?.id || '';
    selection = selectionForLaunchProfile(discovery.profiles, selection);
    selection.variant = name;
    invalidatePlan();
  }

  function chooseModel(id: string): void {
    if (selection === undefined || discovery === undefined) return;
    const model = discovery.models.find((candidate) => candidate.id === id);
    if (model !== undefined && model.runtime !== selection.runtime) {
      selection.runtime = model.runtime;
      selection.backend = '';
      selection.variant = '';
      selection.device = '';
      selection = selectionForLaunchProfile(discovery.profiles, selection);
    }
    selection.modelId = id;
    invalidatePlan();
  }

  function chooseDevice(target: string): void {
    if (selection === undefined || discovery === undefined) return;
    selection.device = target;
    selection = selectionForLaunchProfile(discovery.profiles, selection);
    invalidatePlan();
  }

  function concreteDeviceSelection(current: LaunchSelection): LaunchSelection {
    const selected = copySelection(current);
    if (selected.device !== '' || discovery === undefined) return selected;
    const selectedVariant = discovery.variants.find((candidate) => candidate.name === selected.variant);
    const device = selectedVariant?.devices.find((candidate) => candidate.verified);
    selected.device = device?.target || device?.id || '';
    return selected;
  }

  function setPortAuto(checked: boolean): void {
    if (selection === undefined) return;
    selection.portAuto = checked;
    invalidatePlan();
  }

  function setPort(value: string): void {
    if (selection === undefined) return;
    selection.port = Number.parseInt(value, 10) || 0;
    invalidatePlan();
  }

  function setOption(option: LaunchOption, value: string | boolean): void {
    if (selection === undefined) return;
    const overrides = { ...selection.optionOverrides };
    if (value === '' || value === false) delete overrides[option.id];
    else overrides[option.id] = value === true ? 'true' : value;
    selection.optionOverrides = overrides;
    selection.removedDefaults = selection.removedDefaults.filter((id) => id !== option.id);
    invalidatePlan();
  }

  function setDefaultRemoved(option: LaunchOption, removed: boolean): void {
    if (selection === undefined) return;
    selection.removedDefaults = removed
      ? [...new Set([...selection.removedDefaults, option.id])]
      : selection.removedDefaults.filter((id) => id !== option.id);
    if (removed) {
      const overrides = { ...selection.optionOverrides };
      delete overrides[option.id];
      selection.optionOverrides = overrides;
    }
    invalidatePlan();
  }

  async function next(): Promise<void> {
    if (stage === 0) {
      stage = 1;
      return;
    }
    if (stage === 1) await createPlan();
  }

  async function createPlan(): Promise<void> {
    const client = launchAPI();
    if (client === undefined || selection === undefined || discovery === undefined) return;
    planning = true;
    error = '';
    recovery = undefined;
    const skippedPort = skippedRecoveryPort;
    skippedRecoveryPort = undefined;
    try {
      plan = await client.plan(copySelection(selection));
      const skippedToSafeFallback = skippedPort === plan.blockedPort && plan.id !== '' &&
        plan.blockers.length === 0 && plan.spec.port !== undefined && plan.spec.port !== plan.blockedPort;
      recovery = skippedToSafeFallback ? undefined : plan.recovery;
      if (recovery === undefined && plan.blockedPort !== undefined && !skippedToSafeFallback) {
        recovery = (await client.recoveryCandidates()).find((candidate) => candidate.port === plan?.blockedPort);
      }
      stage = 2;
      onActivity('Launch plan prepared from current server evidence.', plan.blockers.length ? 'warning' : 'neutral');
      onAnnounce(plan.blockers.length ? 'Launch plan has blockers.' : 'Launch plan is ready for review.');
    } catch (failure) {
      const candidate = recoveryFromError(failure);
      if (candidate !== undefined) {
        recovery = candidate;
        stage = 2;
        onAnnounce('Port recovery requires confirmation.');
      } else {
        error = message(failure, 'Launch planning failed.');
      }
    } finally {
      planning = false;
    }
  }

  async function saveProfile(reset: boolean): Promise<void> {
    const client = launchAPI();
    if (client === undefined || selection === undefined || discovery === undefined) return;
    profileBusy = true;
    profileMessage = '';
    error = '';
    try {
      if (reset) {
        const selected = concreteDeviceSelection(selection);
        await client.resetProfile(selected);
        discovery = await client.discover();
        selection = selectionForLaunchProfile(discovery.profiles, selected);
      } else {
        const selected = concreteDeviceSelection(selection);
        const profile = await client.saveProfile(selected);
        discovery.profiles = [
          ...discovery.profiles.filter((candidate) => !sameLaunchProfileKey(candidate, profile)),
          profile,
        ];
        selection = selectionForLaunchProfile(discovery.profiles, { ...selected, device: profile.device });
      }
      invalidatePlan();
      profileMessage = reset ? 'Selected profile reset to server defaults.' : 'Selected profile saved.';
      onActivity(profileMessage, 'success');
    } catch (failure) {
      error = message(failure, reset ? 'Profile reset failed.' : 'Profile save failed.');
    } finally {
      profileBusy = false;
    }
  }

  async function confirmRecovery(): Promise<void> {
    const client = launchAPI();
    if (client === undefined || recovery === undefined) return;
    const confirmationID = recovery.confirmationId;
    planning = true;
    error = '';
    try {
      const candidatePort = recovery.port;
      await client.recover(confirmationID);
      recovery = undefined;
      onActivity(`Confirmed cleanup for port ${candidatePort}.`, 'warning');
      onAnnounce('Port cleanup completed and the launch plan was refreshed.');
      await createPlan();
    } catch (failure) {
      error = message(failure, 'Port cleanup failed; the port remains busy.');
    } finally {
      planning = false;
    }
  }

  async function skipRecovery(): Promise<void> {
    if (recovery === undefined || selection === undefined) return;
    const blockedPort = recovery.port;
    if (plan !== undefined && plan.id !== '' && plan.blockers.length === 0 &&
      plan.spec.port !== undefined && plan.spec.port !== blockedPort) {
      recovery = undefined;
      onAnnounce(`Kept the server-selected fallback port ${plan.spec.port}.`);
      return;
    }
    selection.portAuto = true;
    selection.port = 0;
    skippedRecoveryPort = blockedPort;
    recovery = undefined;
    await createPlan();
  }

  async function launch(): Promise<void> {
    const client = launchAPI();
    if (client === undefined || plan === undefined) return;
    const plannedRunnerID = plan.spec.id;
    launching = true;
    error = '';
    try {
      const mutation = await client.launch(plan.id);
      if (mutation.runnerId !== plannedRunnerID) {
        plan = undefined;
        stage = 1;
        error = 'The launch response did not match the planned runner. Review the current choices and plan again.';
        onActivity('Launch response runner mismatch; replan required.', 'warning');
        onAnnounce('The launch response changed runner identity. Replan before retrying.');
        return;
      }
      launchMutation = mutation;
      onActivity(`Launch accepted for ${mutation.runnerId}.`, 'success');
      onAnnounce(`Launch accepted. Task ${launchMutation.taskId} is in progress.`);
      await onRefresh();
    } catch (failure) {
      if (isStaleLaunchPlan(failure)) {
        plan = undefined;
        stage = 1;
        error = 'The launch plan expired or changed. Review the current choices and plan again.';
        onActivity('Stale launch plan rejected; replan required.', 'warning');
      } else {
        error = message(failure, 'Runner launch failed.');
      }
    } finally {
      launching = false;
    }
  }

  function cancelLaunchTask(): void {
    if (launchMutation !== undefined) onCancelTask(launchMutation.taskId);
  }

  async function copyCommand(): Promise<void> {
    if (plan === undefined) return;
    try {
      await navigator.clipboard.writeText(plan.displayCommand);
      copyMessage = 'Command copied.';
    } catch {
      copyMessage = 'Copy is unavailable. Select the command below.';
    }
  }

  function message(failure: unknown, fallback: string): string {
    return failure instanceof Error && failure.message.trim() !== '' ? failure.message : fallback;
  }

  function recoveryFromError(failure: unknown): RecoveryCandidate | undefined {
    if (!(failure instanceof ApiError) || typeof failure.body !== 'object' || failure.body === null) return undefined;
    const body = failure.body as Record<string, unknown>;
    const raw = (typeof body.recovery === 'object' && body.recovery !== null ? body.recovery : body.candidate) as Record<string, unknown> | undefined;
    if (raw === undefined || typeof raw.confirmationId !== 'string' || typeof raw.port !== 'number') return undefined;
    return {
      confirmationId: raw.confirmationId,
      expiresAt: typeof raw.expiresAt === 'string' ? raw.expiresAt : '',
      port: raw.port,
      pid: typeof raw.pid === 'number' ? raw.pid : undefined,
      command: typeof raw.command === 'string' ? raw.command : '',
      killable: raw.killable === true,
      reason: typeof raw.reason === 'string' ? raw.reason : '',
    };
  }
</script>

<section class="launch-workspace" aria-label="Launch Runner workspace">
  <ol class="launch-progress" aria-label="Launch progress">
    {#each ['Role & model', 'Runtime & device', 'Review & launch'] as label, index}
      <li class:active={stage === index} class:complete={stage > index} aria-current={stage === index ? 'step' : undefined}>
        <span>{stage > index ? '✓' : index + 1}</span><strong>{label}</strong>
      </li>
    {/each}
  </ol>

  {#if loading}
    <div class="workspace-empty" aria-live="polite"><p>Discovering installed runtimes, models, and verified devices…</p></div>
  {:else if selection === undefined || discovery === undefined}
    <div class="launch-error" role="alert"><p>{error || 'Launch discovery returned no default selection.'}</p><button type="button" onclick={() => void refreshDiscovery()}><RefreshCw size={16} />Retry discovery</button></div>
  {:else}
    {#if error}<div class="launch-error" role="alert"><p>{error}</p></div>{/if}
    {#if discovery.errors.length > 0}
      <ul class="launch-notices" aria-label="Discovery errors">{#each discovery.errors as item}<li>{item}</li>{/each}</ul>
    {/if}

    {#if stage === 0}
      <section class="launch-stage" aria-labelledby="launch-role-title">
        <header><p class="eyebrow">Step 1</p><h2 id="launch-role-title">Choose a role and local model</h2><p>The service filters compatibility and owns every launch rule.</p></header>
        <fieldset class="launch-role-grid">
          <legend>Runner role</legend>
          {#each ['main', 'embedding', 'reranking'] as role}
            <label class:selected={selection.role === role}>
              <input type="radio" name="launch-role" value={role} checked={selection.role === role} onchange={() => chooseRole(role as LaunchRole)} />
              <strong>{roleLabel(role as LaunchRole)}</strong>
              <small>{role === 'main' ? 'Generation and chat' : role === 'embedding' ? 'Vector retrieval' : 'Result ranking'}</small>
            </label>
          {/each}
        </fieldset>
        <label class="launch-field"><span>Local model</span><select aria-label="Local model" value={selection.modelId} onchange={(event) => chooseModel(event.currentTarget.value)}>
          <option value="">Select a downloaded model</option>
          {#each models() as model}<option value={model.id} disabled={model.state !== 'present'}>{modelLabel(model)} · {model.state}</option>{/each}
        </select><small>{models().length === 0 ? `No downloaded ${selection.role} models are available.` : 'Only service-discovered compatible local models are listed.'}</small></label>
      </section>
    {:else if stage === 1}
      <section class="launch-stage" aria-labelledby="launch-runtime-title">
        <header><p class="eyebrow">Step 2</p><h2 id="launch-runtime-title">Choose runtime and device</h2><p>Readiness and device verification come directly from discovery.</p></header>
        {#if selection.modelId === ''}<div class="launch-error" role="alert"><p>The chosen runtime needs a compatible model. Go back and choose one from server discovery.</p></div>{/if}
        <div class="launch-form-grid">
          <label class="launch-field"><span>Runtime</span><select aria-label="Runtime" value={selection.runtime} onchange={(event) => chooseRuntime(event.currentTarget.value)}>
            <option value="">Select a runtime</option>
            {#each discovery.runtimes as item}<option value={item.id} disabled={!item.ready || !item.supportedRoles.includes(selection.role) || !runtimeMatchesModel(item.id)}>{item.label} · {item.ready ? 'ready' : item.error || 'unavailable'}</option>{/each}
          </select>{#if runtime()?.error}<small class="field-error">{runtime()?.error}</small>{/if}</label>
          <label class="launch-field"><span>Backend</span><select aria-label="Backend" value={selection.backend} onchange={(event) => chooseBackend(event.currentTarget.value)}>
            <option value="">Select a backend</option>{#each runtime()?.backends ?? [] as backend}<option value={backend}>{backend}</option>{/each}
          </select></label>
          {#if selection.runtime === 'llamacpp'}
            <label class="launch-field"><span>Installed variant</span><select aria-label="Installed variant" value={selection.variant} onchange={(event) => chooseVariant(event.currentTarget.value)}>
              <option value="">Select a variant</option>{#each variants() as item}<option value={item.name} disabled={!item.ready}>{item.name} · {item.ready ? 'ready' : item.error || 'unavailable'}</option>{/each}
            </select>{#if variant()?.error}<small class="field-error">{variant()?.error}</small>{/if}</label>
          {/if}
          {#if devices().length > 0}
            <label class="launch-field"><span>Device</span><select aria-label="Device" value={selection.device} onchange={(event) => chooseDevice(event.currentTarget.value)}>
              {#each devices() as device}<option value={device.target || device.id} disabled={!device.verified}>{device.description || device.id} · {device.verified ? 'verified' : 'unverified'}</option>{/each}
            </select></label>
          {/if}
          <label class="launch-field"><span>Offload</span><select aria-label="Offload" bind:value={selection.offloadMode} onchange={invalidatePlan}>
            <option value="fit-to-memory">Fit to memory</option><option value="offload-all">Offload all</option>
          </select></label>
          <div class="launch-field"><span>Port</span><label class="launch-checkbox"><input type="checkbox" checked={selection.portAuto} onchange={(event) => setPortAuto(event.currentTarget.checked)} />Choose an available port automatically</label><input aria-label="Manual port" type="number" min="1" max="65535" value={selection.port || ''} disabled={selection.portAuto} oninput={(event) => setPort(event.currentTarget.value)} /></div>
        </div>

        <details class="launch-advanced">
          <summary><SlidersHorizontal size={17} />Advanced CLI options <span>{options().length}</span></summary>
          <p>Controls come from the server catalog. Fixed host, port, model, executable, and safety arguments are not free text.</p>
          <div class="launch-option-grid">
            {#each options() as option (option.id)}
              <article>
                <header><strong>{option.long || option.short || option.id}</strong><small>{option.defaultText ? `Default: ${option.defaultText}` : 'No default'}</small></header>
                <p>{option.description}</p>
                {#if option.kind === 'bool'}
                  <label class="launch-checkbox"><input type="checkbox" checked={selection.optionOverrides[option.id] === 'true'} onchange={(event) => setOption(option, event.currentTarget.checked)} />Enable</label>
                {:else if option.kind === 'enum'}
                  <label><span class="sr-only">{option.id}</span><select aria-label={option.id} value={selection.optionOverrides[option.id] ?? ''} onchange={(event) => setOption(option, event.currentTarget.value)}><option value="">Use default</option>{#each option.enums as value}<option value={value}>{value}</option>{/each}</select></label>
                {:else}
                  <label><span class="sr-only">{option.id}</span><input aria-label={option.id} type={option.kind === 'int' ? 'number' : 'text'} value={selection.optionOverrides[option.id] ?? ''} placeholder={option.defaultText || 'Use default'} oninput={(event) => setOption(option, event.currentTarget.value)} /></label>
                {/if}
                {#if option.defaultText}<label class="launch-checkbox"><input type="checkbox" checked={selection.removedDefaults.includes(option.id)} onchange={(event) => setDefaultRemoved(option, event.currentTarget.checked)} />Remove catalog default</label>{/if}
              </article>
            {/each}
          </div>
        </details>
        <div class="launch-profile-actions"><button type="button" disabled={profileBusy} onclick={() => void saveProfile(false)}><Save size={16} />Save profile</button><button type="button" disabled={profileBusy} onclick={() => void saveProfile(true)}><RotateCcw size={16} />Reset selected profile</button><span aria-live="polite">{profileMessage}</span></div>
      </section>
    {:else}
      <section class="launch-stage launch-review" aria-labelledby="launch-review-title">
        <header><p class="eyebrow">Step 3</p><h2 id="launch-review-title">Review the server plan</h2><p>The opaque plan is the only launch input; the previewed argv is the executed argv.</p></header>
        {#if plan}
          <dl class="launch-summary"><div><dt>Runner</dt><dd>{plan.spec.id}</dd></div><div><dt>Role</dt><dd>{plan.spec.role}</dd></div><div><dt>Runtime</dt><dd>{plan.spec.runtime} / {plan.spec.backend}</dd></div><div><dt>Model</dt><dd>{plan.spec.modelId ?? selection.modelId}</dd></div><div><dt>Device</dt><dd>{plan.spec.device || 'runtime default'}</dd></div><div><dt>Port</dt><dd>{plan.spec.port ?? 'server assigned'}</dd></div><div><dt>Expires</dt><dd>{plan.expiresAt ? new Date(plan.expiresAt).toLocaleTimeString() : 'not reported'}</dd></div></dl>
          <section class="command-preview" aria-label="Exact command preview"><header><strong>Exact command</strong><button type="button" onclick={() => void copyCommand()}><Clipboard size={16} />Copy command</button></header><code>{plan.displayCommand}</code><p aria-live="polite">{copyMessage}</p></section>
          {#if plan.warnings.length}<ul class="launch-warnings" aria-label="Plan warnings">{#each plan.warnings as warning}<li>{warning}</li>{/each}</ul>{/if}
          {#if plan.blockers.length}<ul class="launch-blockers" aria-label="Plan blockers">{#each plan.blockers as blocker}<li>{blocker}</li>{/each}</ul>{/if}
          {#if plan.estimates && Object.keys(plan.estimates).length}<details class="launch-estimates"><summary>Measured estimates</summary><dl class="launch-summary">{#each Object.entries(plan.estimates) as [name, value]}<div><dt>{name}</dt><dd>{value}</dd></div>{/each}</dl></details>{/if}
        {:else if recovery === undefined}
          <div class="workspace-empty"><p>No current plan. Return to runtime choices and plan again.</p></div>
        {/if}

        {#if launchMutation}
          {@const task = launchTask()}
          <section class={`launch-task task-${task?.status ?? 'pending'}`} aria-label="Launch task" aria-live="polite">
            <header><strong>{task?.kind || 'runnerLaunch'} · {task?.status || 'pending'}</strong><small>{task?.id || launchMutation.taskId}</small></header>
            <p>{task?.error || task?.progress?.message || task?.summary || 'Waiting for server task progress.'}</p>
            {#if task?.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}
            {#if task === undefined || task.status === 'pending' || task.status === 'running'}<button type="button" disabled={taskBusy[launchMutation.taskId]} onclick={cancelLaunchTask}>{taskBusy[launchMutation.taskId] ? 'Cancelling…' : 'Cancel launch'}</button>{/if}
            {#if task?.status === 'failed' || task?.status === 'cancelled'}<button type="button" onclick={() => { launchMutation = undefined; stage = 1; }}>Review and plan again</button>{/if}
          </section>
        {/if}
      </section>
    {/if}

    <footer class="launch-actions">
      <button type="button" disabled={stage === 0 || planning || launching} onclick={() => (stage -= 1)}><ChevronLeft size={17} />Back</button>
      {#if stage < 2}<button class="launch-primary" type="button" disabled={!stageReady() || planning} onclick={() => void next()}>{planning ? 'Planning…' : stage === 0 ? 'Continue' : 'Review plan'}<ChevronRight size={17} /></button>{:else}<button class="launch-primary" type="button" disabled={!stageReady() || launching || launchMutation !== undefined} onclick={() => void launch()}><Rocket size={17} />{launching ? 'Launching…' : 'Launch Runner'}</button>{/if}
    </footer>
  {/if}
</section>

{#if recovery}
  <dialog
    class="confirmation launch-recovery"
    bind:this={recoveryDialog}
    aria-labelledby="recovery-title"
    oncancel={(event) => event.preventDefault()}
  >
    <p class="eyebrow">Restricted port recovery</p><h2 id="recovery-title">Port {recovery.port} is occupied</h2>
    <dl class="launch-summary"><div><dt>PID</dt><dd>{recovery.pid ?? 'not observable'}</dd></div><div><dt>Command</dt><dd><code>{recovery.command || 'not observable'}</code></dd></div><div><dt>Evidence</dt><dd>{recovery.reason || (recovery.killable ? 'Recognized managed runner' : 'Not eligible for cleanup')}</dd></div></dl>
    <p>Cleanup revalidates the server-issued candidate before touching the process. Skipping keeps this port busy and replans on another port.</p>
    <div>{#if recovery.killable}<button class="launch-primary" type="button" disabled={planning} onclick={() => void confirmRecovery()}><Check size={16} />Confirm cleanup</button>{/if}<button type="button" disabled={planning} onclick={() => void skipRecovery()}>Skip and choose another port</button></div>
  </dialog>
{/if}
