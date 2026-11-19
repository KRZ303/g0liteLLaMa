<script lang="ts">
  import { onMount } from 'svelte';
  import type { ApiClient } from '../../lib/api';
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import Storage from '../resources/Storage.svelte';
  import Recommended from './Recommended.svelte';
  import { readResources, type ResourceState } from '../resources/resources';
  import { hardwareSummary, setupSteps } from './setup';

  let { api, snapshot, onBrowse, onQuit, onNavigate, onRefresh, onActivity, onAnnounce }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    onBrowse?: () => Promise<string | null>;
    onQuit?: () => Promise<void>;
    onNavigate: (path: '/resources' | '/launch') => void;
    onRefresh: () => Promise<void>;
    onActivity: (message: string, tone: 'success' | 'danger') => void;
    onAnnounce: (message: string) => void;
  } = $props();

  let resources = $state<ResourceState>();
  let refreshing = $state(false);
  let loadError = $state('');
  let epoch = 0;
  let lastTaskSignature = '';

  let candidates = $derived(resources?.runtimes ?? []);
  const uvLabels = {
    path: 'On the path',
    managed: 'Managed copy present',
    'first-install': 'Downloaded on the first LiteRT-LM install',
  };
  let steps = $derived(setupSteps(snapshot, candidates));
  let taskSignature = $derived((snapshot?.tasks ?? []).map((task) => `${task.id}:${task.status}`).join('|'));

  onMount(() => {
    lastTaskSignature = taskSignature;
    void load();
  });

  $effect(() => {
    if (taskSignature !== lastTaskSignature) {
      lastTaskSignature = taskSignature;
      void load();
    }
  });

  async function load(): Promise<void> {
    if (api === undefined) return;
    const request = ++epoch;
    refreshing = true;
    try {
      const result = await readResources(api);
      if (request !== epoch) return;
      resources = result;
      loadError = '';
    } catch (error) {
      if (request === epoch) loadError = error instanceof Error ? error.message : 'Setup data could not be loaded.';
    } finally {
      if (request === epoch) refreshing = false;
    }
  }
</script>

{#if loadError}
  <section class="resource-error setup-section" role="alert">
    <p>{loadError}</p>
    <button type="button" onclick={() => void load()}>Retry</button>
  </section>
{/if}

{#if resources}
  <Storage {api} bind:host={resources.host} {onBrowse} {onQuit} {onActivity} {onAnnounce} />

  <section class="resource-section setup-section" aria-labelledby="setup-checks-title">
    <header><h2 id="setup-checks-title">Checks</h2></header>
    <dl class="checks">
      <div><dt>uv</dt><dd>{uvLabels[resources.uvState]}</dd></div>
      <div><dt>Detected hardware</dt><dd>{snapshot ? hardwareSummary(snapshot.hardware) : 'Loading hardware inventory…'}</dd></div>
      <div>
        <dt>Runtime candidates for this host</dt>
        <dd>
          <ul>
            {#each candidates as candidate (candidate.key)}
              <li>{candidate.label}{#if candidate.unavailableReason}<span class="warning"> · {candidate.unavailableReason}</span>{/if}</li>
            {:else}
              <li>No candidate for this host.</li>
            {/each}
          </ul>
        </dd>
      </div>
    </dl>
  </section>

  <Recommended {api} {resources} {snapshot} {refreshing} {onRefresh} />

  <section class="resource-section setup-section" aria-labelledby="setup-steps-title">
    <header><h2 id="setup-steps-title">Steps</h2></header>
    <ul class="steps">
      {#each steps as step (step.label)}
        <li>
          <strong>{step.label}</strong>
          <span class:done={step.done}>{step.done ? 'Done' : 'Open'}</span>
          <button type="button" onclick={() => onNavigate(step.destination)}>{step.control}</button>
        </li>
      {/each}
    </ul>
  </section>
{:else if !loadError}
  <section class="workspace-empty" aria-live="polite"><p>Loading setup…</p></section>
{/if}

<style>
  .setup-section { margin-top: .8rem; padding: .9rem; }
  header { padding-bottom: .55rem; border-bottom: 1px solid var(--hairline); }
  h2 { margin: .05rem 0; font-size: 15px; }
  .checks, .steps { margin: 0; }
  .checks > div, .steps > li { display: grid; align-items: start; gap: .6rem; padding: .6rem 0; }
  .checks > div { grid-template-columns: minmax(13rem, 1fr) 3fr; }
  .steps > li { grid-template-columns: 1fr auto auto; align-items: center; }
  .checks > div + div, .steps > li + li { border-top: 1px solid var(--hairline); }
  dt { font-weight: 600; }
  dd { margin: 0; }
  ul { margin: 0; padding: 0; list-style: none; }
  li + li { margin-top: .25rem; }
  .warning { color: var(--warning); }
  .done { color: var(--success); }
  button { min-height: 32px; padding: 0 11px; border-radius: var(--radius-control); font-size: 12px; font-weight: 500; }
</style>
