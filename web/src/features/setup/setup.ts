import type { WorkspaceSnapshot } from '../../lib/workspace';
import type { RuntimeCandidate } from '../resources/resources';

export function setupSteps(snapshot: Pick<WorkspaceSnapshot, 'models' | 'runners'> | undefined, candidates: readonly RuntimeCandidate[]) {
  return [
    { label: 'Install a runtime', done: candidates.some((candidate) => candidate.installed), destination: '/resources', control: 'Open Resources' },
    { label: 'Download a model', done: snapshot?.models.some((model) => model.state === 'present') ?? false, destination: '/resources', control: 'Open Resources' },
    // A disconnected implicit runner only preserves the legacy proxy target.
    { label: 'Launch a runner', done: snapshot?.runners.some((runner) => !runner.implicit || runner.health === 'healthy') ?? false, destination: '/launch', control: 'Open Launch' },
  ] as const;
}

export function hardwareSummary(hardware: Record<string, unknown>): string {
  const { os, osVersion, architecture, cpu, gpus, accelerators } = hardware;
  const platform = [os, osVersion, architecture].filter(isText).join(' ');
  const model = (cpu as { model?: unknown } | undefined)?.model;
  const devices = [gpus, accelerators].flatMap((group) => Array.isArray(group)
    ? group.map((device) => device?.name || device?.id).filter(isText)
    : []);
  return [...new Set([platform, model, ...devices].filter(isText))].join(' · ') || 'No hardware inventory reported.';
}

function isText(value: unknown): value is string {
  return typeof value === 'string' && value.trim() !== '';
}
