<script lang="ts">
  import type { ApiClient } from '../../lib/api';
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import { formatBytes, resourceTask, type ResourceState } from '../resources/resources';
  import { recommendedItems, recommendedRow, startRecommended, type RecommendedItem } from './setup';

  let { api, resources, snapshot, refreshing, onRefresh }: {
    api?: ApiClient;
    resources: ResourceState;
    snapshot?: WorkspaceSnapshot;
    refreshing: boolean;
    onRefresh: () => Promise<void>;
  } = $props();

  let submissions = $state<Partial<Record<string, string>>>({});
  let requestFailures = $state<Partial<Record<string, string>>>({});
  let tasks = $derived(snapshot?.tasks ?? []);
  let items = $derived(recommendedItems(resources.runtimes, resources.models, resources.defaultSetupModelIDs));
  let rows = $derived(items.map((item) => ({
    item,
    ...recommendedRow(item, resourceTask(tasks, item.statePath),
      submissions[item.statePath] !== undefined, requestFailures[item.statePath]),
  })));
  let running = $derived(rows.some(({ state }) => state === 'Running'));
  let missing = $derived(rows.filter(({ state }) => state === 'Missing'));
  let allInstalled = $derived(rows.every(({ state }) => state === 'Installed'));

  $effect(() => {
    for (const [path, id] of Object.entries(submissions)) {
      if (id && tasks.some((task) => task.id === id)) delete submissions[path];
    }
  });

  async function start(item: RecommendedItem): Promise<void> {
    if (api === undefined || snapshot === undefined || submissions[item.statePath] !== undefined) return;
    submissions[item.statePath] = '';
    delete requestFailures[item.statePath];
    try {
      const result = await startRecommended(api, item);
      submissions[item.statePath] = result.taskId;
    } catch (error) {
      delete submissions[item.statePath];
      requestFailures[item.statePath] = error instanceof Error ? error.message : 'The task could not be started.';
    }
    await onRefresh();
  }
</script>

{#if rows.length > 0}
  <section class="resource-section recommended" aria-labelledby="setup-recommended-title">
    <header>
      <h2 id="setup-recommended-title">Recommended</h2>
      {#if !allInstalled}
        <button class="btn-primary" type="button" disabled={snapshot === undefined || refreshing || running || missing.length === 0} onclick={() => { for (const row of missing) void start(row.item); }}>Install recommended</button>
      {/if}
    </header>
    <ul>
      {#each rows as { item, state, failure } (item.statePath)}
        <li>
          <div class="item-details">
            <strong>{item.label}</strong>
            {#if item.kind === 'model' && item.sizeBytes && item.sizeBytes > 0}<small>{formatBytes(item.sizeBytes)}</small>{/if}
            {#if failure}<p class="operation-error">{failure}</p>{/if}
          </div>
          <span class:installed={state === 'Installed'} class:failed={state === 'Failed'}>{state}</span>
          {#if state === 'Failed'}
            <button type="button" aria-label={`Retry ${item.label}`} disabled={snapshot === undefined || refreshing} onclick={() => void start(item)}>Retry</button>
          {/if}
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .recommended { margin-top: .8rem; padding: .9rem; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding-bottom: .55rem; border-bottom: 1px solid var(--hairline); }
  h2 { margin: .05rem 0; font-size: 15px; }
  ul { margin: 0; padding: 0; list-style: none; }
  li { display: grid; grid-template-columns: minmax(0, 1fr) 5.5rem 3.5rem; align-items: center; gap: .6rem; padding: .6rem 0; }
  li + li { border-top: 1px solid var(--hairline); }
  .item-details { overflow-wrap: anywhere; }
  small { margin-left: .5rem; color: var(--secondary-text); }
  p { margin: .2rem 0 0; }
  .installed { color: var(--success); }
  .failed { color: var(--danger); }
  button { min-height: 32px; padding: 0 11px; border-radius: var(--radius-control); font-size: 12px; font-weight: 500; }
  button:disabled { cursor: not-allowed; opacity: .45; }
</style>
