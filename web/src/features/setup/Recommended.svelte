<script lang="ts">
  import type { ApiClient } from '../../lib/api';
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import { downloadModel, formatBytes, installRuntime, resourceTask, resourceTaskActive, resourceTaskDetail, type ResourceState } from '../resources/resources';

  type Item = {
    kind: 'runtime' | 'model';
    id: string;
    label: string;
    statePath: string;
    sizeBytes?: number;
    installed: boolean;
    downloading?: boolean;
    failure?: string;
  };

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
  let items = $derived<Item[]>([
    ...resources.runtimes.filter((candidate) => candidate.recommended).map((candidate) => ({
      kind: 'runtime' as const, id: candidate.key, label: candidate.label,
      statePath: `runtimeInstalls.${candidate.key}`, installed: candidate.installed,
    })),
    ...resources.defaultSetupModelIDs.flatMap((id) => {
      const model = resources.models.find((candidate) => candidate.id === id);
      return model === undefined ? [] : [{
        kind: 'model' as const, id, label: id, statePath: `models.${id}.download`, sizeBytes: model.sizeBytes,
        installed: model.state === 'present', downloading: model.state === 'downloading',
        failure: model.state === 'error' ? model.lastError || 'The download failed.' : undefined,
      }];
    }),
  ]);

  let rows = $derived(items.map((item) => {
    const task = resourceTask(tasks, item.statePath);
    const failure = requestFailures[item.statePath] ?? (task?.status === 'failed' ? resourceTaskDetail(task) : item.failure);
    if (submissions[item.statePath] !== undefined || resourceTaskActive(task)) return { item, state: 'Running' };
    if (item.installed) return { item, state: 'Installed' };
    if (failure) return { item, state: 'Failed', failure };
    return { item, state: item.downloading ? 'Running' : 'Missing' };
  }));
  let running = $derived(rows.some(({ state }) => state === 'Running'));
  let missing = $derived(rows.filter(({ state }) => state === 'Missing'));
  let allInstalled = $derived(rows.every(({ state }) => state === 'Installed'));

  $effect(() => {
    for (const [path, id] of Object.entries(submissions)) {
      if (id && tasks.some((task) => task.id === id)) delete submissions[path];
    }
  });

  async function start(item: Item): Promise<void> {
    if (api === undefined || snapshot === undefined || submissions[item.statePath] !== undefined) return;
    submissions[item.statePath] = '';
    delete requestFailures[item.statePath];
    try {
      const result = await (item.kind === 'runtime' ? installRuntime(api, item.id) : downloadModel(api, item.id));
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
            {#if item.sizeBytes && item.sizeBytes > 0}<small>{formatBytes(item.sizeBytes)}</small>{/if}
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
