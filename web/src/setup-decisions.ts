import { chatRunnerEligible } from '@/features/chat/chat';
import type { LaunchDiscovery, LaunchPlan, LaunchSelection } from '@/features/launch/launch';
import { modelRunners, resourceTask, resourceTaskActive, type RuntimeCandidate, type TaskMutation } from '@/features/resources/resources';
import { runnerUsable, visibleRunners } from '@/features/runners/runners';
import { recommendedRow, setupSteps, type RecommendedItem } from '@/features/setup/setup';
import type { Model, Runner, Task } from '@/lib/workspace';
import { feedbackError } from './feedback';
import { canPlanLaunch, launchModels, resolveLaunchDraft } from './new-runner-draft';

export function setupState(models: readonly Model[] | undefined, runners: readonly Runner[] | undefined,
  candidates: readonly RuntimeCandidate[] | undefined, tasks: readonly Task[]) {
  const chatReady = setupChatReady(runners ?? []);
  const steps = setupSteps(models ?? [], candidates ?? [], setupRunnerDone(runners ?? [], tasks));
  const allLoaded = models !== undefined && runners !== undefined && candidates !== undefined;
  const [runtime, model, runner] = steps;
  const incomplete = (candidates !== undefined && !runtime.done)
    || (models !== undefined && !model.done) || (runners !== undefined && !runner.done);
  return {
    steps,
    chatReady,
    open: allLoaded ? steps.filter(({ done }) => !done).length : null,
    incomplete: incomplete ? true : allLoaded ? false : null,
  };
}

function runnerStartTasks(tasks: readonly Task[]) {
  return tasks.filter(({ kind }) => kind === 'runnerStart');
}

function setupRunnerDone(runners: readonly Runner[], tasks: readonly Task[]) {
  const starts = runnerStartTasks(tasks);
  return runners.some((runner) => {
    if (runner.role !== 'main') return false;
    if (runner.firstHealthyAt || runnerUsable(runner)) return true;
    if (!runner.launch) return runner.state === 'external' &&
      (runner.health === 'healthy' || (!runner.implicit && runner.health === 'degraded'));
    if (runner.implicit) return false;
    return !starts.some(({ statePath }) => statePath === `runners.${runner.id}.start`);
  });
}

export function setupRunnerChoice(
  models: readonly Model[], ids: readonly string[], candidates: readonly RuntimeCandidate[], discovery?: LaunchDiscovery,
) {
  const present = new Map(models.filter((model) => model.role === 'main' && model.state === 'present' &&
    !model.launchUnavailableReason).map((model) => [model.id, model]));
  const ordered = [...new Set([...ids, ...present.keys()])].flatMap((id) => present.get(id) ?? []);
  const installed = new Set(candidates.filter(({ installed }) => installed).map(({ kind }) => kind));
  const launchableModels = discovery ? launchModels(discovery, models) : [];
  let firstInstalled: { model: Model; installed: true; selection?: LaunchSelection } | undefined;
  for (const model of ordered) {
    if (!installed.has(model.runtime)) continue;
    const selection = discovery ? resolveLaunchDraft(discovery, launchableModels, candidates, {
      preset: { role: 'main', runtime: model.runtime, modelId: model.id }, choices: { portAuto: true },
    }) : undefined;
    const choice = { model, installed: true as const, selection };
    if (discovery && selection && canPlanLaunch(discovery, selection)) return choice;
    firstInstalled ??= choice;
  }
  return firstInstalled ?? { model: ordered[0], installed: false, selection: undefined };
}

export function setupLaunchTask(tasks: readonly Task[], runners: readonly Runner[], model: Model, receiptId?: string) {
  const starts = runnerStartTasks(tasks);
  const main = runners.filter((runner) => runner.role === 'main' && runner.runtime === model.runtime && runner.launch);
  const paths = new Set(modelRunners(model, main)
    .map(({ id }) => `runners.${id}.start`));
  const observed = resourceTask(starts, paths);
  const receipt = starts.find(({ id }) => id === receiptId);
  return resourceTaskActive(receipt) ? receipt : resourceTaskActive(observed) ? observed : receipt ?? observed;
}

export function activeMainStart(tasks: readonly Task[], runners: readonly Runner[]) {
  const otherPaths = new Set(runners.filter(({ role }) => role !== 'main')
    .map(({ id }) => `runners.${id}.start`));
  // The start task can reach the UI before the runner projection identifies its role.
  return runnerStartTasks(tasks).some((task) => resourceTaskActive(task) && !otherPaths.has(task.statePath ?? ''));
}

export function setupLaunchDecision({ discovery, selection, runnerDone, mainStarting, pending, task, requestError }: {
  discovery?: LaunchDiscovery; selection?: LaunchSelection; runnerDone: boolean; mainStarting: boolean; pending: boolean;
  task: { active: boolean; state?: string; message?: string }; requestError: unknown;
}) {
  const busy = pending || mainStarting || task.active;
  const canLaunch = !busy && !runnerDone && discovery !== undefined && selection !== undefined && canPlanLaunch(discovery, selection);
  let failure: string | undefined;
  if (!runnerDone) {
    if (requestError) failure = feedbackError(requestError, 'Launch failed. Try again.');
    else if (task.state === 'failed' || task.state === 'cancelled') {
      failure = feedbackError(new Error(task.message ?? `Launch ${task.state}.`), 'Launch failed. Try again.');
    }
  }
  return { busy, canLaunch, failure };
}

type InstallSubmission = { status: string; data?: TaskMutation; error: unknown };

export function setupInstallDecision(item: RecommendedItem, tasks: readonly Task[], submission: InstallSubmission | undefined,
  receipt: Task | undefined, receiptMissing = false) {
  const acceptedId = receiptMissing ? undefined : submission?.data?.taskId;
  const accepted = acceptedId === undefined ? undefined : tasks.find(({ id }) => id === acceptedId) ?? receipt;
  const task = accepted ?? resourceTask(tasks, item.statePath);
  const starting = submission?.status === 'pending' || (acceptedId !== undefined && accepted === undefined && !item.installed);
  const failure = submission?.status === 'error' ? feedbackError(submission.error, '') || 'The task could not be started.' : undefined;
  return { task, row: recommendedRow(item, task, starting, failure, true) };
}

export function setupLaunchProblem(plan: LaunchPlan, now = Date.now()) {
  if (plan.blockers.length) return plan.blockers.join(' ');
  if (!plan.id || !plan.spec.id || !(Date.parse(plan.expiresAt) > now)) return 'The core did not return a current launch plan.';
}

export function setupChatReady(runners: readonly Runner[]) {
  return visibleRunners(runners).some((runner) => chatRunnerEligible(runner) && runnerUsable(runner));
}

export function needsFirstChat(fromSetup: boolean, loading: boolean, loadError: string | undefined, sessionCount: number) {
  return fromSetup && !loading && !loadError && sessionCount === 0;
}
