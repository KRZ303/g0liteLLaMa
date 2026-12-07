import { useMutationState, useQueries, useQuery } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { Button, buttonVariants } from '@/components/ui/button';
import { createLaunchAPI, type LaunchDiscovery, type LaunchSelection } from '@/features/launch/launch';
import {
  formatBytes, uvLabels, type RuntimeCandidate, type TaskMutation,
} from '@/features/resources/resources';
import {
  hardwareSummary, recommendedItems, recommendedRow, startRecommended, type RecommendedItem,
} from '@/features/setup/setup';
import { operationLogSource, runtimeCheckFailure } from '@/features/system/system';
import { ApiError, type ApiClient } from '@/lib/api/client';
import type { Runner, Task } from '@/lib/workspace';
import { feedbackError, InlineError, TaskProgress, trackTaskNotice, useFeedbackMutation } from './feedback';
import { LibraryQueryError, useLibraryTask } from './LibraryFeedback';
import { prepareNewRunnerFromSelection } from './new-runner-draft';
import { useOpenNewRunner } from './new-runner-navigation';
import { createQueries } from './queries';
import { SectionHeading } from './SectionHeading';
import { activeMainStart, setupInstallDecision, setupLaunchDecision, setupLaunchProblem, setupLaunchTask, setupRunnerChoice, setupState } from './setup-decisions';

const installKey = ['setup-install'] as const;

function installOutputSource(item: RecommendedItem) {
  return item.kind === 'runtime' ? operationLogSource('runtime', item.id) : undefined;
}

export function Setup({ api, tasks, runners, ready }: { api: ApiClient; tasks: readonly Task[]; runners?: Runner[]; ready: boolean }) {
  const openNewRunner = useOpenNewRunner();
  const queries = createQueries(api);
  const inventory = useQuery({ ...queries.runtimeInstalls, enabled: false });
  const models = useQuery({ ...queries.models, enabled: false });
  const host = useQuery({ ...queries.hostConfiguration, enabled: ready });
  const hardware = useQuery({ ...queries.hardware, enabled: ready });
  const discovery = useQuery({ ...queries.discovery, enabled: ready });
  const candidates = inventory.data?.candidates;
  const { steps: [runtimeStep, modelStep, runnerStep], chatReady } = setupState(models.data?.models, runners, candidates, tasks);
  const choice = setupRunnerChoice(models.data?.models ?? [], models.data?.defaultSetupModelIDs ?? [], candidates ?? [], discovery.data);

  return <div className="grid gap-3">
    <section className="glass-card grid gap-2 p-[var(--card-pad)]">
      <div className="flex items-center justify-between gap-4">
        {host.data ? <p className="min-w-0 truncate text-secondary-text" title={host.data.applicationHome.current}>
          App data <code>{host.data.applicationHome.current}</code>
        </p> : <p className="text-secondary-text">Folders {host.isPending ? 'are loading…' : 'are unavailable.'}</p>}
        <Link className={buttonVariants({ variant: 'outline' })} to="/settings/storage">Change folders</Link>
      </div>
      <LibraryQueryError error={host.error} message="Folders could not be loaded." retry={host.refetch} />
    </section>
    <section className="glass-card grid gap-2 p-[var(--card-pad)]">
      <SectionHeading>Checks</SectionHeading>
      <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1">
        <dt className="text-secondary-text">uv</dt><dd>{inventory.data ? uvLabels[inventory.data.uvState] : 'Checking…'}</dd>
        <dt className="text-secondary-text">Detected hardware</dt><dd>{hardware.data ? hardwareSummary(hardware.data) : 'Checking…'}</dd>
        <dt className="text-secondary-text">Runtime candidates for this host</dt>
        <dd>{candidates === undefined ? 'Checking…' : candidates.length === 0 ? 'No candidate for this host.' :
          <ul>{candidates.map((candidate) => {
            const { key, label, unavailableReason } = candidate;
            const checkFailure = runtimeCheckFailure(candidate);
            return <li key={key}>
              {label}{unavailableReason && unavailableReason !== checkFailure && <span className="text-warning"> · {unavailableReason}</span>}
              {checkFailure && <InlineError message="The runtime did not pass its check." detail={checkFailure}
                outputSource={operationLogSource('runtime', key)} />}
            </li>;
          })}</ul>}
        </dd>
      </dl>
      <LibraryQueryError error={hardware.error} message="Hardware could not be loaded." retry={hardware.refetch} />
    </section>
    <SetupStep title="1. Install" done={runtimeStep.done && modelStep.done}>
      <LibraryQueryError error={inventory.error} message="Runtime candidates could not be loaded." retry={inventory.refetch} />
      <LibraryQueryError error={models.error} message="Models could not be loaded." retry={models.refetch} />
      {candidates && models.data
        ? <RecommendedSetup api={api} tasks={tasks} candidates={candidates} items={recommendedItems(candidates, models.data.models, models.data.defaultSetupModelIDs)} />
        : !inventory.error && !models.error && <p role="status">Checking recommended items…</p>}
    </SetupStep>
    <SetupStep title="2. Launch the first runner" done={runnerStep.done}>
      <LibraryQueryError error={discovery.error} message="Launch choices could not be loaded." retry={discovery.refetch} />
      <SetupLaunch api={api} choice={choice} tasks={tasks} runners={runners ?? []} runnerDone={runnerStep.done}
        discovery={discovery.data} onChange={(selection) => {
        if (!discovery.data) return;
        if (selection) {
          prepareNewRunnerFromSelection(selection, discovery.data, models.data?.models ?? [], candidates ?? []);
          openNewRunner();
        } else {
          openNewRunner({ role: 'main' });
        }
      }} />
    </SetupStep>
    <SetupStep title="3. First message" done={runnerStep.done}>
      <div className="flex items-center gap-3">
        {chatReady
          ? <Link className={buttonVariants()} to="/chat" state={{ fromSetup: true }}>Open Chat</Link>
          : <Button disabled>Open Chat</Button>}
        {!chatReady && <p className="text-secondary-text">A usable Main runner is required.</p>}
      </div>
    </SetupStep>
  </div>;
}

function SetupStep({ title, done, children }: { title: string; done: boolean; children: ReactNode }) {
  return <section className="glass-card grid gap-2 p-[var(--card-pad)]" aria-label={title}>
    <div className="flex items-center justify-between gap-3">
      <SectionHeading>{title}</SectionHeading>
      <span className={done ? 'text-success' : 'text-secondary-text'}>{done ? 'Done' : 'Open'}</span>
    </div>
    {children}
  </section>;
}

function RecommendedSetup({ api, tasks, candidates, items }: { api: ApiClient; tasks: readonly Task[];
  candidates: readonly RuntimeCandidate[]; items: RecommendedItem[] }) {
  const install = useFeedbackMutation({
    mutationKey: installKey,
    request: async (item: RecommendedItem) => {
      const receipt = await startRecommended(api, item);
      const source = installOutputSource(item);
      if (source !== undefined) trackTaskNotice(receipt.taskId, item.label, source);
      return receipt;
    },
    object: (item) => item.label, success: 'task accepted.', failure: 'task could not start.', change: 'taskStarted',
    failureOutputSource: installOutputSource,
  });
  const submissions = useMutationState({
    filters: { mutationKey: installKey, exact: true },
    select: ({ state }) => ({
      item: state.variables as RecommendedItem | undefined, status: state.status,
      data: state.data as TaskMutation | undefined, error: state.error,
    }),
  });
  const latest = items.map((item) => submissions.filter((entry) => entry.item?.statePath === item.statePath).at(-1));
  const queries = createQueries(api);
  const receipts = useQueries({ queries: latest.map((submission) => {
    const id = submission?.data?.taskId;
    return { ...queries.task(id ?? ''), enabled: id !== undefined && !tasks.some((task) => task.id === id), retryOnMount: false };
  }) });
  const rows = items.map((item, index) => {
    const receipt = receipts[index];
    const receiptMissing = receipt?.error instanceof ApiError && receipt.error.status === 404;
    const { row, task } = setupInstallDecision(item, tasks, latest[index], receipt?.data, receiptMissing);
    const unavailableReason = item.kind === 'runtime' ? (item.unavailableReason ?? '') : '';
    return { item, row, task, unavailableReason };
  });
  const missing = rows.filter(({ row }) => row.state === 'Missing');
  const running = rows.some(({ row }) => row.state === 'Running');
  const start = (item: RecommendedItem) => install.mutate(item);

  return <>
    {rows.length === 0 && <p className="text-secondary-text">No recommended items reported.</p>}
    {rows.some(({ row }) => row.state !== 'Installed') && <Button className="w-fit" disabled={running || missing.length === 0}
      onClick={() => missing.forEach(({ item }) => start(item))}>Install recommended</Button>}
    <ul className="divide-y divide-[color:var(--hairline)]">
      {rows.map(({ item, row, task, unavailableReason }) => <InstallRow
        key={item.statePath} item={item} row={row} task={task} start={start} unavailableReason={unavailableReason}
        size={item.kind === 'model' && item.sizeBytes ? formatBytes(item.sizeBytes) : undefined}
        version={item.kind === 'runtime' ? candidates.find(({ key }) => key === item.id)?.version : undefined}
      />)}
    </ul>
  </>;
}

function InstallRow({ item, row, task, start, unavailableReason, size, version }: {
  item: RecommendedItem; row: ReturnType<typeof recommendedRow>; task?: Task;
  start: (item: RecommendedItem) => void; unavailableReason: string; size?: string; version?: string;
}) {
  const [dismissed, setDismissed] = useState<string>();
  const failure = row.state === 'Failed' ? row.failure : undefined;
  return <li className="grid grid-cols-[minmax(0,1fr)_minmax(8rem,1fr)_auto] items-center gap-3 py-1.5" aria-label={item.label}>
    <div className="min-w-0 wrap-anywhere">
      <strong>{item.label}</strong> <span className="text-secondary-text">· {[version, size ?? 'Size not reported'].filter(Boolean).join(' · ')}</span>
      {unavailableReason && <p className="text-warning">{unavailableReason}</p>}
      {failure !== undefined && failure !== dismissed && <InlineError
        message={item.kind === 'runtime' ? 'The runtime could not be installed.' : 'The model could not be downloaded.'}
        detail={failure} onDismiss={() => setDismissed(failure)}
        outputSource={row.state === 'Failed' && task?.status !== 'cancelled' ? installOutputSource(item) : undefined} />}
    </div>
    {row.state === 'Running' ? <TaskProgress percent={task?.progress?.indeterminate ? undefined : task?.progress?.percent} message={task?.progress?.message ?? 'Starting…'} />
      : <span className={row.state === 'Installed' ? 'text-success' : 'text-secondary-text'}>{row.state}</span>}
    {row.state === 'Failed' && !unavailableReason && <Button size="sm" variant="outline" aria-label={`Retry ${item.label}`}
      onClick={() => { setDismissed(undefined); start(item); }}>Retry</Button>}
  </li>;
}

function launchReceipt(modelId: string, taskId?: string) {
  const key = `g0litellama.setup.launch.${modelId}`;
  try {
    if (taskId !== undefined) sessionStorage.setItem(key, taskId);
    else return sessionStorage.getItem(key) ?? undefined;
  } catch {
    // The runner and task projections also restore launch state when available.
  }
}

function SetupLaunch({ api, choice: { model, installed, selection }, tasks, runners, runnerDone, discovery, onChange }: {
  api: ApiClient; choice: ReturnType<typeof setupRunnerChoice>; tasks: readonly Task[]; runners: readonly Runner[]; runnerDone: boolean; discovery?: LaunchDiscovery;
  onChange: (selection?: LaunchSelection) => void;
}) {
  const launch = useFeedbackMutation({
    mutationKey: ['setup-launch'],
    request: async (selected: LaunchSelection) => {
      const runtime = createLaunchAPI(api);
      const plan = await runtime.plan(selected);
      const problem = setupLaunchProblem(plan);
      if (problem) throw new Error(problem);
      const response = await runtime.launch(plan.id);
      if (response.runnerId !== plan.spec.id || !response.taskId) throw new Error('The core returned an invalid launch response.');
      launchReceipt(selected.modelId, response.taskId);
      return response;
    },
    object: 'First runner', success: 'launch accepted.', failure: 'launch failed.', change: 'taskStarted',
  });
  const observed = model && setupLaunchTask(tasks, runners, model, launchReceipt(model.id));
  const task = useLibraryTask(api, launch.data ? undefined : observed, launch.data?.taskId, 'First runner');
  const [dismissed, setDismissed] = useState<string>();
  const { busy, canLaunch, failure } = setupLaunchDecision({
    discovery, selection, runnerDone, mainStarting: activeMainStart(tasks, runners), pending: launch.isPending, task, requestError: launch.error,
  });
  const modelName = model?.filename || model?.id;
  return <>
    <p className="text-secondary-text">
      {selection ? [modelName, selection.runtime === 'litert' ? 'LiteRT-LM' : 'llama.cpp',
        selection.backend || 'No launchable backend'].join(' · ')
        : modelName ? installed ? modelName : `${modelName} needs its runtime.`
          : 'Choose a compatible Main model.'}
    </p>
    <div className="flex items-center gap-2">
      <Button disabled={!canLaunch}
        onClick={() => { if (selection) { setDismissed(undefined); launch.mutate(selection); } }}>Launch</Button>
      <Button variant="outline" disabled={!discovery || busy}
        onClick={() => onChange(selection)}>Change</Button>
    </div>
    {busy && <TaskProgress percent={task.percent} message={task.message ?? 'Starting…'} />}
    <InlineError message={failure === dismissed ? undefined : failure} onDismiss={() => setDismissed(failure)} />
  </>;
}
