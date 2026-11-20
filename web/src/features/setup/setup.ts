import type { ApiClient } from '../../lib/api/client';
import type { Runner, Task, WorkspaceSnapshot } from '../../lib/workspace';
import {
  downloadModel, installRuntime, modelTaskPath, resourceTaskActive, resourceTaskDetail, runtimeTaskPath,
  type RuntimeCandidate,
} from '../resources/resources';

// A disconnected implicit runner only preserves the legacy proxy target.
function legacySetupRunnerDone(runners: readonly Runner[]) {
  return runners.some((runner) => !runner.implicit || runner.health === 'healthy');
}

export function setupSteps(
  snapshot: { models: readonly WorkspaceSnapshot['models'][number][]; runners: readonly Runner[] } | undefined,
  candidates: readonly RuntimeCandidate[],
  runnerDone = legacySetupRunnerDone,
) {
  return [
    { label: 'Install a runtime', done: candidates.some((candidate) => candidate.installed), destination: '/resources', control: 'Open Resources' },
    { label: 'Download a model', done: snapshot?.models.some((model) => model.state === 'present') ?? false, destination: '/resources', control: 'Open Resources' },
    { label: 'Launch a runner', done: runnerDone(snapshot?.runners ?? []), destination: '/launch', control: 'Open Launch' },
  ] as const;
}

export function hardwareSummary(hardware: Record<string, unknown>, includeCoreCountAndNPU = false): string {
  const { os, osVersion, architecture, cpu, gpus, accelerators } = hardware;
  const platform = [os, osVersion, architecture].filter(isText).join(' ');
  const processor = cpu as { model?: unknown; logicalCores?: unknown } | undefined;
  const model = processor?.model;
  const devices = [gpus, accelerators].flatMap((group) => Array.isArray(group)
    ? group.map((device) => device?.name || device?.id).filter(isText)
    : []);
  const cores = processor?.logicalCores;
  const coreCount = includeCoreCountAndNPU && typeof cores === 'number' && cores > 0 ? `${cores} logical cores` : '';
  const summary = [...new Set([platform, model, coreCount, ...devices].filter(isText))];
  if (!summary.length) return 'No hardware inventory reported.';
  if (includeCoreCountAndNPU && !devices.some((name) => /\b(?:npu|ane)\b|neural engine/i.test(name))) summary.push('NPU not reported');
  return summary.join(' · ');
}

function isText(value: unknown): value is string {
  return typeof value === 'string' && value.trim() !== '';
}

export function setupTaskSignature(tasks: readonly Pick<Task, 'id' | 'status'>[]) {
  return tasks.map((task) => `${task.id}:${task.status}`).join('|');
}

export function recommendedItems(
  candidates: readonly RuntimeCandidate[], models: readonly WorkspaceSnapshot['models'][number][], ids: readonly string[],
) {
  return [
    ...candidates.filter((candidate) => candidate.recommended).map((candidate) => ({
      kind: 'runtime' as const, id: candidate.key, label: candidate.label,
      statePath: runtimeTaskPath(candidate.key), installed: candidate.installed,
      unavailableReason: candidate.unavailableReason,
    })),
    ...ids.flatMap((id) => {
      const model = models.find((candidate) => candidate.id === id);
      return model === undefined ? [] : [{
        kind: 'model' as const, id, label: id, statePath: modelTaskPath(id), sizeBytes: model.sizeBytes,
        installed: model.state === 'present', downloading: model.state === 'downloading',
        failure: model.state === 'error' ? model.lastError || 'The download failed.' : undefined,
      }];
    }),
  ];
}

export type RecommendedItem = ReturnType<typeof recommendedItems>[number];

export function recommendedRow(item: RecommendedItem, task: Task | undefined, submitting: boolean, requestFailure?: string,
  blockUnavailable = false): { state: 'Running' | 'Installed' | 'Unavailable' | 'Failed' | 'Missing'; failure?: string } {
  if (submitting || resourceTaskActive(task)) return { state: 'Running' };
  if (item.installed) return { state: 'Installed' };
  if (blockUnavailable && item.kind === 'runtime' && item.unavailableReason) {
    return { state: 'Unavailable', failure: item.unavailableReason };
  }
  const failure = requestFailure ?? (task?.status === 'failed' || (blockUnavailable && task?.status === 'cancelled')
    ? resourceTaskDetail(task) : item.kind === 'model' ? item.failure : undefined);
  if (failure) return { state: 'Failed', failure };
  return { state: item.kind === 'model' && item.downloading ? 'Running' : 'Missing' };
}

export function startRecommended(api: ApiClient, item: RecommendedItem) {
  return item.kind === 'runtime' ? installRuntime(api, item.id) : downloadModel(api, item.id);
}
