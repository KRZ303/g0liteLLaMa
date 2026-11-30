import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { ChevronDown } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { benchmarkRoles, benchmarkSortChoice, filterAndSortCases, formatMilliseconds, startBenchmark,
  type BenchmarkReport, type BenchmarkRole, type BenchmarkSort, type EmbeddingBenchmarkFamily,
  type EmbeddingBenchmarkFormat, type EmbeddingBenchmarkOptions } from '@/features/benchmarks/benchmarks';
import { runnerRoleLabel } from '@/features/runners/runners';
import type { ApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';
import { SectionHeading } from './SectionHeading';
import { ToolRunnerPicker } from './ToolRunnerPicker';
import { feedbackError, InlineError, TaskProgress, useFeedbackMutation, useTaskProgress } from './feedback';
import { createQueries } from './queries';
import { benchmarkResult, benchmarkRunnerForRole, benchmarkRunnerNotice, benchmarkRunnerSelection, benchmarkTaskId, benchmarkTaskState } from './tool-decisions';
import { setBenchmark, useTools } from './tool-store';

const metrics = [
  { key: 'hitAt1', label: 'Hit@1', meaning: 'Finds the relevant document first.' },
  { key: 'recallAt3', label: 'Recall@3', meaning: 'Finds the relevant document in the top three.' },
  { key: 'mrr', label: 'MRR', meaning: 'Mean reciprocal rank rewards earlier results.' },
  { key: 'ndcgAt10', label: 'nDCG@10', meaning: 'Discounts relevance by position through rank ten.' },
] as const;

const embeddingFormatLabels = { plain: 'Plain text', retrieval: 'Retrieval' } as const;
const embeddingFamilyLabels = { qwen: 'Qwen', gemma: 'Gemma', unknown: 'Unknown' } as const;

export function BenchmarkTool({ api, runners }: { api: ApiClient; runners: readonly Runner[] }) {
  const state = useTools(({ benchmark }) => benchmark);
  const queries = createQueries(api);
  const latest = useQuery(queries.benchmark);
  const taskId = benchmarkTaskId(latest.data, state.taskId);
  const progress = useTaskProgress(taskId, api);
  const { task, active } = benchmarkTaskState(latest.data, taskId, progress.task, progress.taskMissing);
  const detail = useQuery({ ...queries.benchmarkDetail(taskId ?? ''), enabled: task?.status === 'completed' });
  const result = benchmarkResult(latest.data, detail.data, progress.taskMissing ? undefined : taskId, state.result);
  const { role, launchRole, preferred, ...selection } = benchmarkRunnerSelection(runners, state.role, state.runnerId, result);
  const { selected } = selection;
  const busy = state.starting || active;
  const embedding = role === 'embedding';
  const runnerNotice = benchmarkRunnerNotice(result, runners);
  useEffect(() => {
    if (progress.taskMissing && state.taskId !== undefined && useTools.getState().benchmark.taskId === state.taskId) {
      setBenchmark({ taskId: undefined });
    }
  }, [progress.taskMissing, state.taskId]);
  useEffect(() => {
    if (result && result !== state.result) setBenchmark({ result });
  }, [result, state.result]);

  const start = useFeedbackMutation({
    request: ({ runnerId, role, embedding }: { runnerId: string; role: BenchmarkRole; embedding?: EmbeddingBenchmarkOptions }) =>
      startBenchmark(api, runnerId, role, embedding).then(
        (accepted) => {
          setBenchmark({ taskId: accepted.taskId });
          return accepted;
        },
        (error: unknown) => {
          setBenchmark({ error: feedbackError(error, 'The benchmark could not start.') });
          throw error;
        },
      ).finally(() => setBenchmark({ starting: false })),
    object: 'Benchmark', success: 'started.', failure: 'could not start.', change: 'taskStarted',
  });

  function run() {
    if (busy || useTools.getState().benchmark.starting || !selected || !latest.data) return;
    setBenchmark({ starting: true, error: undefined, role, runnerId: selected.id });
    start.mutate({
      runnerId: selected.id,
      role,
      embedding: embedding ? { format: state.format, modelFamily: state.format === 'retrieval' ? state.modelFamily : undefined } : undefined,
    });
  }

  return <div className="grid items-start gap-3">
    <form className="glass-card grid gap-3 p-[var(--card-pad)]" onSubmit={(event) => { event.preventDefault(); run(); }}>
      <SectionHeading>Retrieval benchmark</SectionHeading>
      <p className="text-muted-foreground">Find the relevant document for each query. The built-in suite has 24 documents and 12 queries.</p>
      <div className={`grid items-end gap-3 ${embedding ? 'grid-cols-[10rem_minmax(0,1fr)_auto_auto]' : 'grid-cols-[10rem_minmax(0,1fr)_auto]'}`}>
        <div className="grid gap-1.5">
          <Label htmlFor="benchmark-role">Role</Label>
          <NativeSelect id="benchmark-role" className="w-full" value={role} disabled={busy}
            onChange={(event) => {
              const role = event.target.value as BenchmarkRole;
              const runnerId = benchmarkRunnerForRole(runners, selected?.id ?? preferred, role);
              setBenchmark({ role, runnerId, modelFamily: undefined, error: undefined });
            }}>
            {benchmarkRoles.map((value) => <NativeSelectOption key={value} value={value}>{runnerRoleLabel(value)}</NativeSelectOption>)}
          </NativeSelect>
        </div>
        <ToolRunnerPicker {...selection} launchRole={launchRole} disabled={busy}
          remember={!state.runnerId && latest.data !== undefined && (task?.status !== 'completed' || result !== undefined)}
          onChange={(runnerId) => setBenchmark({ runnerId, role, modelFamily: undefined, error: undefined })} />
        {embedding && <div className="flex gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="benchmark-format">Input format</Label>
            <NativeSelect id="benchmark-format" value={state.format} disabled={busy}
              onChange={(event) => setBenchmark({ format: event.target.value as EmbeddingBenchmarkFormat, error: undefined })}>
              <NativeSelectOption value="plain">{embeddingFormatLabels.plain}</NativeSelectOption>
              <NativeSelectOption value="retrieval">{embeddingFormatLabels.retrieval}</NativeSelectOption>
            </NativeSelect>
          </div>
          {state.format === 'retrieval' && <div className="grid gap-1.5">
            <Label htmlFor="benchmark-family">Model family</Label>
            <NativeSelect id="benchmark-family" value={state.modelFamily ?? ''} disabled={busy}
              onChange={(event) => setBenchmark({ modelFamily: (event.target.value || undefined) as EmbeddingBenchmarkFamily | undefined, error: undefined })}>
              <NativeSelectOption value="">Auto-detect</NativeSelectOption>
              <NativeSelectOption value="qwen">{embeddingFamilyLabels.qwen}</NativeSelectOption>
              <NativeSelectOption value="gemma">{embeddingFamilyLabels.gemma}</NativeSelectOption>
            </NativeSelect>
          </div>}
        </div>}
        {active ? <Button variant="outline" disabled={progress.cancelling} onClick={progress.cancel}>
          {progress.cancelling ? 'Cancelling…' : 'Cancel'}
        </Button> : <Button type="submit" disabled={!selected || busy || !latest.data}>
          {state.starting ? 'Starting…' : 'Run benchmark'}
        </Button>}
      </div>
      {latest.isPending && <p className="text-muted-foreground" role="status">Loading benchmark…</p>}
      {active && <TaskProgress percent={task?.progress?.percent} message={task?.progress?.message || 'Starting…'} />}
      {task?.status === 'completed' && <p className="text-muted-foreground" role="status">Benchmark completed.</p>}
      {task?.status === 'cancelled' && <p className="text-muted-foreground" role="status">Benchmark cancelled.</p>}
      {task?.status === 'failed' && <InlineError message="The benchmark failed." detail={task.error || task.summary} />}
      <InlineError message={state.error} onDismiss={() => setBenchmark({ error: undefined })} />
      <InlineError message={progress.error} onDismiss={progress.dismissError} />
      {(latest.error || detail.error) && <div className="flex flex-wrap items-center gap-2">
        <InlineError message={feedbackError(detail.error ?? latest.error, 'The benchmark could not be loaded.')} />
        <Button variant="outline" size="sm" onClick={() => void (detail.error ? detail.refetch() : latest.refetch())}>Retry</Button>
      </div>}
    </form>
    {result ? <BenchmarkResults report={result.report} runnerNotice={runnerNotice} /> : <BenchmarkGuide />}
  </div>;
}

function BenchmarkResults({ report, runnerNotice }: { report: BenchmarkReport; runnerNotice?: string }) {
  const { filter, sort, direction } = useTools(({ benchmark }) => benchmark);
  const rows = filterAndSortCases(report.cases, filter, sort, direction);
  function changeSort(next: BenchmarkSort) {
    setBenchmark(benchmarkSortChoice(sort, direction, next));
  }

  return <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,0.65fr)] items-start gap-3">
    <section className="glass-card grid min-w-0 gap-3 p-[var(--card-pad)]" aria-labelledby="benchmark-ranks">
      <div className="flex items-end justify-between gap-2">
        <SectionHeading id="benchmark-ranks">Per-query relevant ranks</SectionHeading>
        <div className="grid w-44 gap-1.5">
          <Label htmlFor="benchmark-filter">Filter</Label>
          <Input id="benchmark-filter" placeholder="Query or rank" value={filter} onChange={(event) => setBenchmark({ filter: event.target.value })} />
        </div>
      </div>
      <Table aria-labelledby="benchmark-ranks">
        <TableHeader><TableRow>
          <TableHead aria-sort={sort === 'query' ? direction : undefined}>
            <Button variant="ghost" size="sm" onClick={() => changeSort('query')}>Query</Button>
          </TableHead>
          <TableHead className="text-right">Relevant doc</TableHead>
          <TableHead className="text-right" aria-sort={sort === 'rank' ? direction : undefined}>
            <Button variant="ghost" size="sm" onClick={() => changeSort('rank')}>Rank</Button>
          </TableHead>
        </TableRow></TableHeader>
        <TableBody>{rows.map((item, index) => <TableRow key={`${item.query}-${index}`}>
          <TableCell className="wrap-anywhere whitespace-normal">{item.query}</TableCell>
          <TableCell className="text-right">{item.relevantDocument + 1}</TableCell>
          <TableCell className="text-right">{item.rank === 0 ? 'Miss' : `#${item.rank}`}</TableCell>
        </TableRow>)}
        {!rows.length && <TableRow><TableCell colSpan={3}>No query ranks match the filter.</TableCell></TableRow>}</TableBody>
      </Table>
    </section>
    <section className="glass-card grid gap-3 p-[var(--card-pad)]" aria-labelledby="benchmark-metrics">
      <SectionHeading id="benchmark-metrics">Benchmark metrics</SectionHeading>
      <p className="wrap-anywhere text-muted-foreground">{report.runnerId} · {runnerRoleLabel(report.role)} · {formatMilliseconds(report.durationMs)}</p>
      {runnerNotice && <p className="text-muted-foreground" role="status">{runnerNotice}</p>}
      <dl className="grid grid-cols-2 gap-2">
        {metrics.map(({ key, label }) => <div className="rounded-lg border p-2" key={key}>
          <dt className="text-muted-foreground">{label}</dt><dd className="text-lg font-semibold tabular-nums">{report[key].toFixed(3)}</dd>
        </div>)}
      </dl>
      <dl className="grid gap-2">
        {report.format && <div className="flex justify-between gap-2 border-b pb-1"><dt>Input format</dt><dd>{embeddingFormatLabels[report.format]}</dd></div>}
        {report.modelFamily && <div className="flex justify-between gap-2 border-b pb-1"><dt>Model family</dt><dd>{embeddingFamilyLabels[report.modelFamily]}</dd></div>}
        <div className="flex justify-between gap-2 border-b pb-1"><dt>Throughput</dt><dd>{report.throughput.toFixed(2)} {report.throughputUnit}</dd></div>
        <div className="flex justify-between gap-2 border-b pb-1"><dt>p50 latency</dt><dd>{formatMilliseconds(report.p50Ms)}</dd></div>
        <div className="flex justify-between gap-2"><dt>p95 latency</dt><dd>{formatMilliseconds(report.p95Ms)}</dd></div>
      </dl>
      <Collapsible>
        <CollapsibleTrigger render={<Button variant="ghost" />} className="group w-full justify-between">
          Metric guide
          <ChevronDown className="group-data-[panel-open]:rotate-180" data-icon="inline-end" aria-hidden="true" />
        </CollapsibleTrigger>
        <CollapsibleContent className="mt-2"><MetricGuide /></CollapsibleContent>
      </Collapsible>
    </section>
  </div>;
}

function MetricGuide() {
  return <dl className="grid grid-cols-2 gap-2 text-sm">
    {metrics.map(({ key, label, meaning }) => <div className="rounded-lg border p-2" key={key}>
      <dt className="font-medium">{label}</dt><dd className="text-muted-foreground">{meaning}</dd>
    </div>)}
  </dl>;
}

function BenchmarkGuide() {
  return <section className="glass-card grid gap-3 p-[var(--card-pad)]" aria-labelledby="benchmark-guide">
    <SectionHeading id="benchmark-guide">Benchmark guide</SectionHeading>
    <MetricGuide />
    <p className="text-muted-foreground">Embedding runs use plain text or model-specific retrieval formatting.
      Select the model family if the app cannot detect it.
      Main uses the chat rerank adapter. Reranking uses native scoring when you select a reranking runner.</p>
    <p className="text-muted-foreground">The local core keeps the latest report until the service stops.</p>
  </section>;
}
