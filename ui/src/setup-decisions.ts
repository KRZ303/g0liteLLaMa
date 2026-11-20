import { chatRunnerEligible } from '@shared/features/chat/chat';
import type { LaunchDiscovery, LaunchPlan } from '@shared/features/launch/launch';
import { modelRunners, resourceTask, resourceTaskActive, type RuntimeCandidate } from '@shared/features/resources/resources';
import { runnerUsable, visibleRunners } from '@shared/features/runners/runners';
import { setupSteps } from '@shared/features/setup/setup';
import type { Model, Runner, Task } from '@shared/lib/workspace';
import { launchModels, resolveLaunchDraft } from './new-runner-draft';

export function setupState(models: readonly Model[] | undefined, runners: readonly Runner[] | undefined,
  candidates: readonly RuntimeCandidate[] | undefined, tasks: readonly Task[]) {
  const chatReady = setupChatReady(runners ?? []);
  const steps = setupSteps({ models: models ?? [], runners: runners ?? [] }, candidates ?? [],
    (registered) => chatReady || hasRegisteredRunner(registered, tasks));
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

function hasRegisteredRunner(runners: readonly Runner[], tasks: readonly Task[]) {
  const starts = tasks.filter(({ kind }) => kind === 'runnerStart');
  return runners.some((runner) => {
    if (runner.implicit) return runner.health === 'healthy';
    if (runner.state === 'external' || runnerUsable(runner)) return true;
    if (runner.state !== 'created' && runner.state !== 'stopped') return false;
    // The core restores managed runners as created and clears its task projection at boot.
    const start = resourceTask(starts, `runners.${runner.id}.start`);
    return !resourceTaskActive(start) && start?.status !== 'failed' && start?.status !== 'cancelled';
  });
}

export function setupRunnerChoice(
  models: readonly Model[], ids: readonly string[], candidates: readonly RuntimeCandidate[], discovery?: LaunchDiscovery,
) {
  const model = ids.map((id) => models.find((item) => item.id === id && item.role === 'main' && item.state === 'present'))
    .find((item) => item !== undefined);
  const installed = model !== undefined && candidates.some((candidate) => candidate.kind === model.runtime && candidate.installed);
  const selection = discovery && model && installed
    ? resolveLaunchDraft(discovery, launchModels(discovery, models), candidates, {
      preset: { role: 'main', runtime: model.runtime, modelId: model.id }, choices: { portAuto: true },
    }) : undefined;
  return { model, installed, selection };
}

export function setupLaunchTask(tasks: readonly Task[], runners: readonly Runner[], model: Model, receiptId?: string) {
  const starts = tasks.filter((task) => task.kind === 'runnerStart');
  const main = runners.filter((runner) => runner.role === 'main' && runner.runtime === model.runtime && runner.launch);
  const paths = new Set(modelRunners(model, main)
    .map(({ id }) => `runners.${id}.start`));
  const observed = resourceTask(starts, paths);
  const receipt = starts.find(({ id }) => id === receiptId);
  return resourceTaskActive(receipt) ? receipt : resourceTaskActive(observed) ? observed : receipt ?? observed;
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
