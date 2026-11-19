<script lang="ts">
  import { onMount } from 'svelte';
  import Embeddings from '../embeddings/Embeddings.svelte';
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

  let tool = $state<'retrieval' | 'embeddings'>('retrieval');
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

<div class="benchmark-tools" role="group" aria-label="Benchmark tools">
  <button type="button" aria-pressed={tool === 'retrieval'} onclick={() => tool = 'retrieval'}>Retrieval benchmark</button>
  <button type="button" aria-pressed={tool === 'embeddings'} onclick={() => tool = 'embeddings'}>Embeddings</button>
</div>
{#if tool === 'embeddings'}
  <Embeddings {api} {snapshot} {onAnnounce} {onActivity} />
{:else}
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
    <section class="benchmark-card guide-card" aria-labelledby="benchmark-guide-title">
      <header><div><p class="eyebrow">Benchmark Guide</p><h2 id="benchmark-guide-title">Retrieval & Latency Evaluation</h2></div><span>Dataset: 24 docs · 12 queries</span></header>
      <div class="metric-grid guide-metric-grid">
        <article><span>Hit@1</span><strong>Top 1 Accuracy</strong><p>Measures whether the single relevant ground-truth document is retrieved at rank #1.</p></article>
        <article><span>Recall@3</span><strong>Top 3 Coverage</strong><p>Measures whether the relevant document is present within the top 3 ranked candidates.</p></article>
        <article><span>MRR</span><strong>Mean Reciprocal Rank</strong><p>Quantifies reciprocal rank penalty (1/rank). Rewards early placement of correct hits.</p></article>
        <article><span>nDCG@10</span><strong>Discounted Gain</strong><p>Evaluates graded relevance with logarithmic positional discount through rank 10.</p></article>
      </div>
      <div class="guide-details">
        <article>
          <h3>Evaluation Dataset Overview</h3>
          <p>The built-in evaluation suite challenges runners with 12 synthetic queries against 24 documents containing targeted semantic hard negatives. Embeddings evaluate asymmetric retrieval prefixes, main models test the chat rerank adapter, and rerankers use native rerank scoring.</p>
        </article>
        <article>
          <h3>Service-Lifetime Persistence</h3>
          <p>Benchmark results survive page reloads, tab navigation, and client reconnections while the local Go daemon stays active. Select any running runner above and click <strong>Run benchmark</strong> to execute the suite.</p>
        </article>
      </div>
    </section>
  {/if}
</section>

{/if}

<style>
  .benchmark-tools{display:flex;gap:.5rem;margin-bottom:.75rem}.benchmark-tools button[aria-pressed="true"]{background:var(--raised);box-shadow:var(--edge);color:var(--accent)}
  .benchmark-layout{display:grid;grid-template-columns:minmax(0,1fr) minmax(20rem,.72fr);gap:.75rem;align-items:start}.benchmark-card{background:color-mix(in srgb,var(--surface) 92%,transparent);border-radius:var(--radius-surface);padding:.9rem;box-shadow:var(--edge);animation:rise 380ms cubic-bezier(.16,1,.3,1) both}.benchmark-card:nth-child(2){animation-delay:50ms}.benchmark-card:nth-child(3){animation-delay:100ms}.benchmark-card header{display:flex;justify-content:space-between;gap:1rem;align-items:start;padding-bottom:.55rem;border-bottom:1px solid var(--hairline);margin-bottom:.75rem}.benchmark-card h2{margin:.1rem 0;font-size:15px}.target-card,.rank-card{grid-column:1}.metric-card{grid-column:2;grid-row:1/3}.benchmark-copy,.metric-help{color:var(--muted);line-height:1.5}.benchmark-controls{display:grid;grid-template-columns:10rem minmax(12rem,1fr) auto;gap:.65rem;align-items:end}.benchmark-controls label,.rank-card label{display:grid;gap:.25rem;font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase;color:var(--muted)}.benchmark-controls select,.rank-card input{min-height:34px;padding:0 .6rem;border:1px solid transparent;border-radius:var(--radius-control);color:var(--primary-text);background:var(--raised);box-shadow:var(--edge);font-size:12px;letter-spacing:0;text-transform:none}.benchmark-controls button{min-height:34px}.benchmark-notice,.benchmark-task{margin:.75rem 0 0;padding:.7rem;border-radius:9px;background:var(--raised);box-shadow:var(--edge)}.benchmark-task div{display:flex;justify-content:space-between;gap:1rem}.benchmark-task progress{width:100%;margin-top:.5rem}.metric-grid{display:grid;grid-template-columns:1fr 1fr;gap:.55rem;margin-bottom:0}.metric-grid article{padding:.7rem;border-radius:9px;background:var(--raised);box-shadow:var(--edge)}.metric-grid span{display:block;color:var(--muted);font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase}.metric-grid strong{font-size:1.3rem;font-weight:600}.metric-bar{height:3px;background:var(--border);margin-top:.45rem;overflow:hidden;border-radius:1rem}.metric-bar i{display:block;height:100%;background:var(--accent);transition:width 320ms cubic-bezier(.2,.8,.2,1)}.performance-list{display:grid;gap:.3rem}.performance-list div{display:flex;justify-content:space-between;gap:1rem;border-bottom:1px solid var(--hairline);padding:.4rem 0}.performance-list dd{margin:0;font-variant-numeric:tabular-nums;font-weight:600}.rank-card header label{min-width:13rem}.benchmark-table-wrap{overflow:auto;max-height:28rem;border-radius:9px;background:var(--raised);box-shadow:var(--edge)}.benchmark-table-wrap table{width:100%;border-collapse:collapse;font-size:12px}.benchmark-table-wrap th,.benchmark-table-wrap td{text-align:left;padding:.5rem .65rem;border-bottom:1px solid var(--hairline)}.benchmark-table-wrap th{position:sticky;top:0;background:var(--raised);color:var(--muted);font-size:10px;font-weight:600;letter-spacing:.07em;text-transform:uppercase}.benchmark-table-wrap tbody tr{transition:background 160ms ease}.benchmark-table-wrap tbody tr:hover{background:var(--hover)}.benchmark-table-wrap th:nth-child(n+2),.benchmark-table-wrap td:nth-child(n+2){white-space:nowrap;text-align:right}.benchmark-table-wrap th button{min-height:0;font:inherit;color:inherit;background:none;border:0;box-shadow:none;padding:0}.benchmark-table-wrap th button:hover{border:0;color:var(--secondary-text)}.guide-card{grid-column:1/-1}.guide-metric-grid{grid-template-columns:repeat(4,1fr);margin-top:.75rem}.guide-metric-grid article p{margin:.4rem 0 0;color:var(--muted);font-size:11px;line-height:1.45}.guide-metric-grid article strong{font-size:12px;font-weight:600;color:var(--primary-text);display:block;margin-top:2px}.guide-details{display:grid;grid-template-columns:1fr 1fr;gap:.75rem;margin-top:.75rem}.guide-details article{padding:.75rem;border-radius:9px;background:var(--raised);box-shadow:var(--edge)}.guide-details h3{margin:0 0 .35rem;font-size:12px;font-weight:600;color:var(--primary-text)}.guide-details p{margin:0;font-size:11px;color:var(--muted);line-height:1.5}.danger{color:var(--danger)}@media(max-width:900px){.benchmark-layout{grid-template-columns:1fr}.target-card,.metric-card,.rank-card,.guide-card{grid-column:1;grid-row:auto}.guide-metric-grid,.guide-details{grid-template-columns:1fr}.benchmark-controls{grid-template-columns:1fr}.benchmark-card header{align-items:stretch;flex-direction:column}.rank-card header label{min-width:0}.metric-grid{grid-template-columns:1fr 1fr}}
.guide-metric-grid p,.guide-details p{color:var(--secondary-text)}
</style>
