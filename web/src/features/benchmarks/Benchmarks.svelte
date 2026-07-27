<script lang="ts">
  import { onMount } from 'svelte';
  import type { ApiClient } from '../../lib/api';
  import type { Task, WorkspaceSnapshot } from '../../lib/workspace';
  import {
    eligibleBenchmarkRunners,
    filterAndSortCases,
    formatMilliseconds,
    readBenchmark,
    startBenchmark,
    type BenchmarkRead,
    type BenchmarkRole,
    type BenchmarkSort,
  } from './benchmarks';

  let {
    api,
    snapshot,
    taskBusy,
    onCancelTask,
    onRefresh,
    onActivity,
    onAnnounce,
  }: {
    api?: ApiClient;
    snapshot?: WorkspaceSnapshot;
    taskBusy: Readonly<Record<string, boolean>>;
    onCancelTask: (id: string) => void;
    onRefresh: () => Promise<void>;
    onActivity: (message: string, tone: 'neutral' | 'success' | 'warning' | 'danger') => void;
    onAnnounce: (message: string) => void;
  } = $props();

  let role = $state<BenchmarkRole>('main');
  let runnerId = $state('');
  let current = $state<BenchmarkRead>({});
  let pendingTaskId = $state('');
  let loading = $state(true);
  let starting = $state(false);
  let error = $state('');
  let filter = $state('');
  let sort = $state<BenchmarkSort>('rank');
  let direction = $state<'ascending' | 'descending'>('ascending');
  let loadedTerminal = $state('');
  let loadEpoch = 0;

  const candidates = () => eligibleBenchmarkRunners(snapshot?.runners ?? [], role);
  const selectedTask = (): Task | undefined => {
    const id = pendingTaskId || current.task?.id || current.result?.taskId || '';
    return snapshot?.tasks.find((task) => task.id === id) ?? current.task;
  };
  const active = () => selectedTask()?.status === 'pending' || selectedTask()?.status === 'running';
  const rows = () => filterAndSortCases(current.result?.report.cases ?? [], filter, sort, direction);
  const selectSort = (next: BenchmarkSort) => {
    if (sort === next) direction = direction === 'ascending' ? 'descending' : 'ascending';
    else { sort = next; direction = 'ascending'; }
  };

  $effect(() => {
    const available = candidates();
    if (!available.some((runner) => runner.id === runnerId)) runnerId = available[0]?.id ?? '';
  });
  $effect(() => {
    const task = selectedTask();
    if (api !== undefined && task !== undefined && ['completed', 'failed', 'cancelled'].includes(task.status) && loadedTerminal !== task.id) {
      loadedTerminal = task.id;
      void load(task.id);
    }
  });

  onMount(() => void load());

  async function load(taskId = ''): Promise<void> {
    if (api === undefined) { loading = false; return; }
    const epoch = ++loadEpoch;
    try {
      const next = await readBenchmark(api, taskId);
      if (epoch !== loadEpoch) return;
      current = next;
      const result = next.result;
      if (result !== undefined) {
        role = result.report.role;
        runnerId = result.report.runnerId;
        pendingTaskId = result.taskId;
      } else if (next.task !== undefined) pendingTaskId = next.task.id;
      error = next.task?.error ?? '';
    } catch (reason) {
      if (epoch !== loadEpoch) return;
      error = reason instanceof Error ? reason.message : 'Benchmark state could not be loaded.';
    } finally {
      if (epoch === loadEpoch) loading = false;
    }
  }

  async function run(): Promise<void> {
    if (api === undefined || runnerId === '' || starting || active()) return;
    loadEpoch += 1;
    loading = false;
    starting = true;
    error = '';
    try {
      const response = await startBenchmark(api, runnerId, role);
      pendingTaskId = response.taskId;
      current = {};
      loadedTerminal = '';
      await onRefresh();
      onActivity(`Benchmark started for ${runnerId}.`, 'neutral');
      onAnnounce(`Benchmark started for ${runnerId}.`);
    } catch (reason) {
      error = reason instanceof Error ? reason.message : 'Benchmark could not start.';
      onActivity(error, 'danger');
      onAnnounce(error);
    } finally {
      starting = false;
    }
  }
</script>

<section class="benchmark-layout" aria-label="Benchmarks workspace" aria-busy={loading || starting}>
  <section class="benchmark-card target-card" aria-labelledby="benchmark-target-title">
    <header><div><p class="eyebrow">Built-in evidence</p><h2 id="benchmark-target-title">Retrieval benchmark</h2></div><span>24 docs · 12 queries</span></header>
    <p class="benchmark-copy">One relevant document per hard-negative query. Embedding uses asymmetric retrieval prefixes; main uses the chat rerank adapter; reranking uses native rerank.</p>
    <div class="benchmark-controls">
      <label>Role<select bind:value={role} disabled={active()}><option value="main">Main</option><option value="embedding">Embedding</option><option value="reranking">Reranking</option></select></label>
      <label>Runner<select bind:value={runnerId} disabled={active() || candidates().length === 0}>{#each candidates() as runner}<option value={runner.id}>{runner.id} · {runner.modelId || 'model unset'}</option>{/each}</select></label>
      {#if active()}
        <button type="button" class="danger" disabled={taskBusy[selectedTask()?.id ?? '']} onclick={() => onCancelTask(selectedTask()?.id ?? '')}>{taskBusy[selectedTask()?.id ?? ''] ? 'Cancelling…' : 'Cancel'}</button>
      {:else}<button type="button" disabled={runnerId === '' || starting || api === undefined} onclick={() => void run()}>{starting ? 'Starting…' : 'Run benchmark'}</button>{/if}
    </div>
    {#if candidates().length === 0}<p class="benchmark-notice" role="status">No managed, running, healthy {role} runner is ready.</p>{/if}
    {#if selectedTask()}
      {@const task = selectedTask()!}
      <div class="benchmark-task" role="status">
        <div><strong>{task.status}</strong><span>{task.progress?.message || task.summary || task.id}</span></div>
        <progress max="100" value={task.progress?.percent ?? 0}>{task.progress?.percent ?? 0}%</progress>
        {#if task.progress?.total}<small>{task.progress.completed ?? 0} of {task.progress.total} queries complete</small>{/if}
      </div>
    {/if}
    {#if error}<p class="operation-error" role="alert">{error} Select a ready runner and retry.</p>{/if}
  </section>

  {#if current.result}
    {@const report = current.result.report}
    <section class="benchmark-card metric-card" aria-labelledby="benchmark-metrics-title">
      <header><div><p class="eyebrow">Exact result</p><h2 id="benchmark-metrics-title">{report.runnerId} · {report.role}</h2></div><span>{formatMilliseconds(report.durationMs)}</span></header>
      <div class="metric-grid">
        {#each [['Hit@1', report.hitAt1], ['Recall@3', report.recallAt3], ['MRR', report.mrr], ['nDCG@10', report.ndcgAt10]] as [label, value]}
          <article><span>{label}</span><strong>{Number(value).toFixed(3)}</strong><div class="metric-bar" aria-hidden="true"><i style={`width:${Number(value) * 100}%`}></i></div></article>
        {/each}
      </div>
      <dl class="performance-list"><div><dt>Throughput</dt><dd>{report.throughput.toFixed(2)} {report.throughputUnit}</dd></div><div><dt>p50 latency</dt><dd>{formatMilliseconds(report.p50Ms)}</dd></div><div><dt>p95 latency</dt><dd>{formatMilliseconds(report.p95Ms)}</dd></div></dl>
      <p class="metric-help"><strong>Metric meaning:</strong> Hit@1 finds the relevant document first; Recall@3 finds it in the top three; MRR rewards earlier ranks; nDCG@10 discounts ranks through ten. Higher is better.</p>
    </section>
    <section class="benchmark-card rank-card" aria-labelledby="benchmark-ranks-title">
      <header><div><p class="eyebrow">Semantic result table</p><h2 id="benchmark-ranks-title">Per-query relevant ranks</h2></div><label>Filter<input bind:value={filter} placeholder="Query or rank" /></label></header>
      <div class="benchmark-table-wrap"><table><thead><tr><th aria-sort={sort === 'query' ? direction : 'none'}><button type="button" onclick={() => selectSort('query')}>Query</button></th><th>Relevant doc</th><th aria-sort={sort === 'rank' ? direction : 'none'}><button type="button" onclick={() => selectSort('rank')}>Rank</button></th></tr></thead><tbody>{#each rows() as item (item.query)}<tr><td>{item.query}</td><td>{item.relevantDocument + 1}</td><td>{item.rank === 0 ? 'Miss' : `#${item.rank}`}</td></tr>{:else}<tr><td colspan="3">No query ranks match the filter.</td></tr>{/each}</tbody></table></div>
    </section>
  {:else if !loading && !active()}
    <section class="benchmark-card empty-result"><p class="eyebrow">No service-lifetime result</p><h2>Run the complete built-in dataset.</h2><p>Results survive renderer hide, reload, and reconnect while this Go service stays alive. A full service restart intentionally clears them.</p></section>
  {/if}
</section>

<style>
  .benchmark-layout{display:grid;grid-template-columns:minmax(0,1fr) minmax(20rem,.72fr);gap:1rem;align-items:start}.benchmark-card{border:1px solid var(--line);background:var(--surface);border-radius:var(--radius);padding:1rem;box-shadow:var(--shadow)}.benchmark-card header{display:flex;justify-content:space-between;gap:1rem;align-items:start}.benchmark-card h2{margin:.15rem 0}.target-card,.rank-card{grid-column:1}.metric-card{grid-column:2;grid-row:1/3}.benchmark-copy,.metric-help{color:var(--muted);line-height:1.5}.benchmark-controls{display:grid;grid-template-columns:10rem minmax(12rem,1fr) auto;gap:.75rem;align-items:end}.benchmark-controls label,.rank-card label{display:grid;gap:.3rem;font-size:.8rem;color:var(--muted)}.benchmark-controls select,.rank-card input{min-height:2.5rem}.benchmark-controls button{min-height:2.5rem}.benchmark-notice,.benchmark-task{margin:.9rem 0 0;padding:.75rem;border:1px solid var(--line);background:var(--surface-raised)}.benchmark-task div{display:flex;justify-content:space-between;gap:1rem}.benchmark-task progress{width:100%;margin-top:.55rem}.metric-grid{display:grid;grid-template-columns:1fr 1fr;gap:.65rem}.metric-grid article{padding:.8rem;border:1px solid var(--line);background:var(--surface-raised)}.metric-grid span{display:block;color:var(--muted);font-size:.78rem}.metric-grid strong{font-size:1.35rem}.metric-bar{height:.35rem;background:var(--line);margin-top:.5rem;overflow:hidden;border-radius:1rem}.metric-bar i{display:block;height:100%;background:var(--accent)}.performance-list{display:grid;gap:.4rem}.performance-list div{display:flex;justify-content:space-between;gap:1rem;border-bottom:1px solid var(--line);padding:.45rem 0}.performance-list dd{margin:0;font-variant-numeric:tabular-nums}.rank-card header label{min-width:13rem}.benchmark-table-wrap{overflow:auto;max-height:28rem}.benchmark-table-wrap table{width:100%;border-collapse:collapse}.benchmark-table-wrap th,.benchmark-table-wrap td{text-align:left;padding:.65rem;border-bottom:1px solid var(--line)}.benchmark-table-wrap th:nth-child(n+2),.benchmark-table-wrap td:nth-child(n+2){white-space:nowrap;text-align:right}.benchmark-table-wrap th button{font:inherit;color:inherit;background:none;border:0;padding:0}.empty-result{grid-column:1/-1}.danger{color:var(--danger)}@media(max-width:900px){.benchmark-layout{grid-template-columns:1fr}.target-card,.metric-card,.rank-card{grid-column:1;grid-row:auto}.benchmark-controls{grid-template-columns:1fr}.benchmark-card header{align-items:stretch;flex-direction:column}.rank-card header label{min-width:0}.metric-grid{grid-template-columns:1fr 1fr}}
</style>
