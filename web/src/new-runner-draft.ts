import { create } from 'zustand';
import {
  applicableLaunchOptions,
  selectionForLaunchProfile,
  withConcreteLaunchDevice,
  type LaunchDiscovery,
  type LaunchModel,
  type LaunchMutation,
  type LaunchPlan,
  type LaunchPreset,
  type LaunchRole,
  type LaunchSelection,
  type LaunchVariant,
} from '@/features/launch/launch';
import { runnerRoles, runnerUsable, visibleRunners } from '@/features/runners/runners';
import type { RuntimeCandidate } from '@/features/resources/resources';
import type { Model, WorkspaceSnapshot } from '@/lib/workspace';

interface Draft {
  preset: LaunchPreset;
  pendingPreset?: LaunchPreset;
  choices: Partial<LaunchSelection>;
  route: boolean | undefined;
  planDelay: number;
}

function emptyDraft(): Draft {
  return { preset: {}, pendingPreset: undefined, choices: {}, route: undefined, planDelay: 0 };
}

export const useNewRunnerDraft = create<Draft>(emptyDraft);

export function prepareNewRunner(preset?: LaunchPreset) {
  if (preset && (preset.role || preset.runtime || preset.modelId)) useNewRunnerDraft.setState({ pendingPreset: preset });
}

export function discardNewRunner() {
  useNewRunnerDraft.setState(emptyDraft());
}

export function editNewRunner(choices: Partial<LaunchSelection>, planDelay = 0) {
  useNewRunnerDraft.setState((draft) => ({ choices: { ...draft.choices, ...choices }, planDelay }));
}

type LaunchModelListItem = Pick<LaunchModel, 'id' | 'role' | 'runtime' | 'state'> & Pick<Model, 'filename' | 'verification' | 'managed'>;

export function launchModels(discovery: LaunchDiscovery, models: readonly Model[] = []): LaunchModelListItem[] {
  const byID = new Map(discovery.models.map((model) => [model.id, model]));
  const catalog = new Map<string, LaunchModelListItem>(byID);
  for (const { role, ...model } of models) {
    const catalogRole = runnerRoles.find((value) => value === role);
    if (catalogRole) {
      catalog.set(model.id, { ...byID.get(model.id), ...model, role: catalogRole });
    }
  }
  return [...catalog.values()];
}

export function orderLaunchModels(models: LaunchModelListItem[], recommended: readonly string[]) {
  return [...models].sort((left, right) => Number(recommended.includes(right.id)) - Number(recommended.includes(left.id)));
}

export function launchRuntimeOffersRole(discovery: LaunchDiscovery, models: LaunchModelListItem[], runtime: string, role: LaunchRole) {
  return discovery.runtimes.some((item) => item.id === runtime && item.supportedRoles.includes(role)) ||
    models.some((model) => model.runtime === runtime && model.role === role);
}

function defaultLaunchRuntime(discovery: LaunchDiscovery, models: LaunchModelListItem[], role: LaunchRole, preferred: string) {
  return [preferred, discovery.defaultSelection.runtime, ...discovery.runtimes.map(({ id }) => id)]
    .find((runtime) => launchRuntimeOffersRole(discovery, models, runtime, role)) ??
    discovery.defaultSelection.runtime;
}

function launchPresetRole(discovery: LaunchDiscovery, models: LaunchModelListItem[], preset: LaunchPreset, current: LaunchRole): LaunchRole {
  if (preset.role) return preset.role;
  if (!preset.runtime || launchRuntimeOffersRole(discovery, models, preset.runtime, current)) return current;
  const roles = discovery.runtimes.find(({ id }) => id === preset.runtime)?.supportedRoles;
  return roles?.includes(discovery.defaultSelection.role) ? discovery.defaultSelection.role : (roles?.[0] ?? current);
}

export function launchContextPatch(discovery: LaunchDiscovery, models: LaunchModelListItem[], selection: LaunchSelection, preset: LaunchPreset): Partial<LaunchSelection> {
  const presetModel = models.find(({ id }) => id === preset.modelId);
  const role = presetModel?.role ?? launchPresetRole(discovery, models, preset, selection.role);
  const runtime = presetModel?.runtime ?? preset.runtime ?? (role === selection.role ? selection.runtime :
    defaultLaunchRuntime(discovery, models, role, selection.runtime));
  const model = presetModel ?? models.find(({ id }) => id === selection.modelId);
  return {
    role, runtime, modelId: model?.role === role && model.runtime === runtime ? model.id : undefined,
    ...(runtime !== selection.runtime ? { backend: undefined, variant: undefined, device: undefined } : {}),
  };
}

function choicesForLaunchContext(discovery: LaunchDiscovery, models: LaunchModelListItem[], candidates: readonly RuntimeCandidate[],
  draft: Pick<Draft, 'preset' | 'choices'>, patch: Partial<LaunchSelection>) {
  const choices = { ...draft.choices, ...patch };
  if (choices.modelId === undefined) delete choices.modelId;
  if (choices.optionOverrides === undefined && choices.removedDefaults === undefined) return choices;
  const selection = resolveLaunchDraft(discovery, models, candidates, { preset: draft.preset, choices });
  if (choices.optionOverrides !== undefined) choices.optionOverrides = selection.optionOverrides;
  if (choices.removedDefaults !== undefined) choices.removedDefaults = selection.removedDefaults;
  return choices;
}

export function editNewRunnerContext(discovery: LaunchDiscovery, models: LaunchModelListItem[],
  candidates: readonly RuntimeCandidate[], patch: Partial<LaunchSelection>) {
  useNewRunnerDraft.setState((draft) => ({ choices: choicesForLaunchContext(discovery, models, candidates, draft, patch), planDelay: 0 }));
}

export function applyLaunchPreset(discovery: LaunchDiscovery, models: LaunchModelListItem[], candidates: RuntimeCandidate[], draft: Draft): Draft {
  const preset = draft.pendingPreset;
  if (!preset) return draft;
  if (Object.keys(draft.preset).length === 0 && Object.keys(draft.choices).length === 0 && draft.route === undefined) {
    return { ...draft, preset, pendingPreset: undefined };
  }
  const selection = resolveLaunchDraft(discovery, models, candidates, draft);
  const patch = launchContextPatch(discovery, models, selection, preset);
  return { ...draft, preset, pendingPreset: undefined, choices: choicesForLaunchContext(discovery, models, candidates, { ...draft, preset }, patch),
    route: patch.role === selection.role ? draft.route : undefined };
}

export function launchRouteChoice(role: LaunchRole, projection: WorkspaceSnapshot | undefined,
  selectedRoutes: Record<string, string> | undefined, choice: boolean | undefined) {
  const selections = projection?.selectedRoutes ?? selectedRoutes;
  if (!projection || !selections) return undefined;
  const runners = visibleRunners(projection.runners);
  const serving = runners.find(({ id }) => id === projection.routes[role]);
  const pinned = runners.some((runner) => runner.id === selections[role] && runner.role === role);
  if (!serving && !pinned) return { automatic: true, checked: false };
  const preservePin = pinned && projection.serviceMode;
  return { automatic: false, checked: choice ?? (!preservePin && !(serving && runnerUsable(serving))) };
}

export function shouldRouteLaunchedRunner(requested: boolean, runnerId: string, serving: string | undefined) {
  return requested && serving !== runnerId;
}

export function launchResponseMatchesRunner(response: Pick<LaunchMutation, 'runnerId' | 'taskId'>, runnerId: string): boolean {
  return response.runnerId === runnerId && Boolean(response.taskId);
}

export function launchPortRecovery(plan: LaunchPlan | undefined, recoveryPort: number | undefined, skippedPort: number | undefined) {
  const port = plan?.blockedPort ?? recoveryPort;
  const fallback = plan?.id && plan.spec.port && plan.spec.port !== port && !plan.blockers.length ? plan.spec.port : undefined;
  return { port, fallback, visible: Boolean(port && !(fallback && skippedPort === port)) };
}

export function recommendedLaunchRuntime(candidates: readonly RuntimeCandidate[], runtime: string) {
  return candidates.find((candidate) => candidate.kind === runtime && candidate.recommended);
}

export function launchVariantReady(variant: LaunchVariant, device = '') {
  return variant.ready && (variant.backend === 'cpu' && !device || variant.devices.some((candidate) =>
    candidate.verified && (!device || (candidate.target || candidate.id) === device)));
}

export function launchBackends(discovery: LaunchDiscovery, runtime: string) {
  return (discovery.runtimes.find((item) => item.id === runtime)?.backends ?? []).map((backend) => {
    const record = discovery.backendReadiness?.backends.find((item) => item.runtime === runtime && item.backend === backend);
    const state = runtime === 'llamacpp'
      ? discovery.variants.some((variant) => variant.backend === backend && launchVariantReady(variant)) ? 'available' : 'unavailable'
      : record?.effectiveState ?? 'unknown';
    return { backend, state };
  });
}

export function resolveLaunchDraft(
  discovery: LaunchDiscovery,
  models: ReturnType<typeof launchModels>,
  candidates: readonly RuntimeCandidate[],
  { preset, choices }: Pick<Draft, 'preset' | 'choices'>,
): LaunchSelection {
  const defaults = discovery.defaultSelection;
  const presetModel = models.find((model) => model.id === preset.modelId);
  const role = choices.role ?? presetModel?.role ?? launchPresetRole(discovery, models, preset, defaults.role);
  const presetRuntime = presetModel?.runtime ?? preset.runtime;
  const runtime = choices.runtime ??
    (presetRuntime && (choices.role === undefined || launchRuntimeOffersRole(discovery, models, presetRuntime, role)) ? presetRuntime : undefined) ??
    defaultLaunchRuntime(discovery, models, role, defaults.runtime);
  const backends = launchBackends(discovery, runtime);
  const recommended = recommendedLaunchRuntime(candidates, runtime)?.backend;
  const ready = backends.filter(({ state }) => state === 'available');
  const profiles = discovery.profiles.filter((profile) => profile.runtime === runtime && profile.role === role &&
    (runtime !== 'llamacpp' || ready.some(({ backend }) => backend === profile.backend) && discovery.variants.some((variant) =>
      variant.backend === profile.backend && (!profile.variant || variant.name === profile.variant) && launchVariantReady(variant, profile.device))));
  const savedDefault = profiles.at(-1);
  const unprobedCPU = role === 'main' && runtime === 'litert' && backends.some(({ backend, state }) => backend === 'cpu' && state === 'unknown')
    ? 'cpu' : '';
  const backend = choices.backend ?? savedDefault?.backend ??
    (ready.some((item) => item.backend === recommended) ? recommended : ready[0]?.backend) ?? unprobedCPU;
  const variants = runtime === 'llamacpp' ? discovery.variants.filter((item) => item.backend === backend) : [];
  const profile = profiles.filter((item) => item.backend === backend && (choices.device === undefined || item.device === choices.device) &&
    (choices.variant === undefined || !item.variant || item.variant === choices.variant)).at(-1);
  const variant = choices.variant ?? (profile?.variant || variants.find((item) => launchVariantReady(item))?.name || '');
  const device = choices.device ?? (profile?.variant === variant ? profile?.device : undefined) ?? '';
  const selected = withConcreteLaunchDevice({ ...defaults, runtime, role, backend, variant, device }, variants);
  const profiled = selectionForLaunchProfile(profiles, selected);
  const compatibleModel = (model: { runtime: string; role: string; id: string }) =>
    model.runtime === runtime && model.role === role;
  const defaultModelId = profile?.modelId || defaults.modelId;
  const modelId = choices.modelId ?? (presetModel !== undefined && compatibleModel(presetModel) ? presetModel.id : undefined) ??
    models.find((model) => model.id === defaultModelId && compatibleModel(model) && model.state === 'present')?.id ??
    models.find((model) => compatibleModel(model) && model.state === 'present')?.id ?? '';
  const selection: LaunchSelection = {
    ...profiled,
    ...choices,
    runtime,
    role,
    backend,
    variant,
    device: selected.device,
    modelId,
    customArgs: [],
    offloadMode: choices.offloadMode ?? profiled.offloadMode,
    optionOverrides: choices.optionOverrides ?? profiled.optionOverrides,
    removedDefaults: choices.removedDefaults ?? profiled.removedDefaults,
    port: choices.port ?? defaults.port,
    portAuto: choices.portAuto ?? defaults.portAuto,
  };
  const options = new Set(applicableLaunchOptions(
    discovery.options, selection, discovery.models.find((model) => model.id === modelId),
  ).map((option) => option.id));
  return {
    ...selection,
    optionOverrides: Object.fromEntries(Object.entries(selection.optionOverrides).filter(([id]) => options.has(id))),
    removedDefaults: selection.removedDefaults.filter((id) => options.has(id)),
  };
}

export function canPlanLaunch(discovery: LaunchDiscovery, selection: LaunchSelection) {
  return discovery.runtimes.some((item) => item.id === selection.runtime && item.installed &&
    item.backends.includes(selection.backend)) &&
    discovery.models.some((model) => model.id === selection.modelId && model.role === selection.role &&
      model.runtime === selection.runtime && model.state === 'present') &&
    (selection.runtime !== 'llamacpp' || discovery.variants.some((variant) =>
      variant.name === selection.variant && variant.backend === selection.backend && launchVariantReady(variant, selection.device))) &&
    (selection.portAuto || (Number.isInteger(selection.port) && selection.port >= 1 && selection.port <= 65535));
}

export function prepareNewRunnerFromSelection(
  selection: LaunchSelection, discovery: LaunchDiscovery, catalog: readonly Model[], candidates: readonly RuntimeCandidate[],
) {
  const models = launchModels(discovery, catalog);
  const { role, runtime, modelId, backend, variant, device } = selection;
  const preset = { role, runtime, modelId };
  useNewRunnerDraft.setState((draft) => {
    const previousRole = resolveLaunchDraft(discovery, models, candidates, draft).role;
    const choices = choicesForLaunchContext(discovery, models, candidates, { ...draft, preset }, {
      ...preset, backend, variant, device, portAuto: draft.choices.portAuto ?? selection.portAuto,
    });
    return { preset, choices, pendingPreset: undefined, planDelay: 0, route: previousRole === role ? draft.route : undefined };
  });
}
