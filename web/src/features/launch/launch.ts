import { ApiError, type ApiClient } from '../../lib/api';
import { MAX_WORKSPACE_COLLECTION_BYTES, readinessProjection, type BackendReadinessReport } from '../../lib/workspace';

export type LaunchRole = 'main' | 'embedding' | 'reranking' | 'decision';

export interface LaunchSelection {
  runtime: string;
  backend: string;
  role: LaunchRole;
  variant: string;
  modelId: string;
  device: string;
  offloadMode: string;
  optionOverrides: Record<string, string>;
  customArgs: string[];
  removedDefaults: string[];
  portAuto: boolean;
  port: number;
}

export interface LaunchRuntime {
  id: string;
  label: string;
  installed: boolean;
  ready: boolean;
  supportedRoles: LaunchRole[];
  backends: string[];
  error: string;
}

export interface LaunchDevice {
  id: string;
  target: string;
  description: string;
  verified: boolean;
}

export interface LaunchVariant {
  name: string;
  backend: string;
  ready: boolean;
  error: string;
  devices: LaunchDevice[];
}

export interface LaunchModel {
  id: string;
  filename: string;
  targetPath: string;
  runtime: string;
  role: LaunchRole;
  state: string;
  required?: boolean;
  inputModalities?: string[];
}

export interface LaunchOption {
  id: string;
  runtime: string;
  backends: string[];
  roles: LaunchRole[];
  short: string;
  long: string;
  kind: 'bool' | 'enum' | 'int' | 'string';
  defaultText: string;
  enums: string[];
  description: string;
  fixed?: boolean;
}

export type LaunchProfile = Omit<LaunchSelection, 'port' | 'portAuto'>;
export type LaunchProfileKey = Pick<LaunchSelection, 'runtime' | 'backend' | 'device' | 'role'>;
export type LaunchPreset = Partial<Pick<LaunchSelection, 'runtime' | 'role' | 'modelId'>>;

export interface LaunchDiscovery {
  runtimes: LaunchRuntime[];
  variants: LaunchVariant[];
  models: LaunchModel[];
  options: LaunchOption[];
  profiles: LaunchProfile[];
  defaultSelection: LaunchSelection;
  backendReadiness?: BackendReadinessReport;
  errors: string[];
}

export interface LaunchRunnerSpec {
  id: string;
  role: string;
  runtime: string;
  backend: string;
  variant?: string;
  modelId?: string;
  modelPath?: string;
  host?: string;
  port?: number;
  device?: string;
  litert?: {
    gpuDecodeStepsPerSync: number;
    upstreamDefaults: string[];
  };
}

export interface RecoveryCandidate {
  confirmationId: string;
  expiresAt: string;
  port: number;
  pid?: number;
  command: string;
  killable: boolean;
  reason: string;
}

export interface LaunchPlan {
  id: string;
  expiresAt: string;
  spec: LaunchRunnerSpec;
  argv: string[];
  displayCommand: string;
  upstream?: string;
  requestedPort?: number;
  blockedPort?: number;
  warnings: string[];
  blockers: string[];
  recovery?: RecoveryCandidate;
  estimates?: Record<string, string | number>;
}

export interface LaunchMutation {
  actionId: string;
  taskId: string;
  runnerId: string;
  revision?: number;
}

export interface RecoveryResult {
  port: number;
  pid?: number;
  released: boolean;
  escalated: boolean;
}

export interface LaunchAPI {
  discover(signal?: AbortSignal): Promise<LaunchDiscovery>;
  plan(selection: LaunchSelection, signal?: AbortSignal): Promise<LaunchPlan>;
  launch(planId: string): Promise<LaunchMutation>;
  saveProfile(selection: LaunchSelection): Promise<LaunchProfile>;
  resetProfile(selection: LaunchSelection): Promise<void>;
  recoveryCandidates(signal?: AbortSignal): Promise<RecoveryCandidate[]>;
  recover(confirmationId: string): Promise<RecoveryResult>;
}

export function createLaunchAPI(client: ApiClient): LaunchAPI {
  const json = (body: unknown): RequestInit => ({
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  });
  const discover = async (signal?: AbortSignal) => normalizeDiscovery(
    (await client.request<{ discovery: LaunchDiscovery }>('/g0litellama/v1/launch/discovery', {
      signal, maxResponseBytes: MAX_WORKSPACE_COLLECTION_BYTES,
    })).discovery,
  );
  return {
    discover,
    plan: async (selection, signal) => normalizePlan(
      (await client.request<{ plan: LaunchPlan }>('/g0litellama/v1/launch/plans', { ...json(selection), signal })).plan,
    ),
    launch: (planId) => client.request<LaunchMutation>('/g0litellama/v1/launches', json({ planId })),
    saveProfile: async (selection) => normalizeProfile((await client.request<{ profile: LaunchProfile }>(
        '/g0litellama/v1/launch/profiles',
        json(profileFromSelection(selection)),
      )).profile),
    resetProfile: (selection) => client.request('/g0litellama/v1/launch/profiles/reset', json({
        runtime: selection.runtime,
        backend: selection.backend,
        device: selection.device,
        role: selection.role,
      })),
    recoveryCandidates: async (signal) => (await client.request<{ candidates?: RecoveryCandidate[] | null }>(
      '/g0litellama/v1/launch/recovery', { signal },
    )).candidates ?? [],
    recover: (confirmationId) => client.request(
      `/g0litellama/v1/launch/recovery/${encodeURIComponent(confirmationId)}`,
      { method: 'POST' },
    ),
  };
}

function normalizeDiscovery(discovery: LaunchDiscovery): LaunchDiscovery {
  return {
    ...discovery,
    runtimes: (discovery.runtimes ?? []).map((runtime) => ({
      ...runtime,
      supportedRoles: runtime.supportedRoles ?? [],
      backends: runtime.backends ?? [],
    })),
    variants: (discovery.variants ?? []).map((variant) => ({ ...variant, devices: variant.devices ?? [] })),
    models: discovery.models ?? [],
    options: (discovery.options ?? []).map((option) => ({
      ...option,
      backends: option.backends ?? [],
      roles: option.roles ?? [],
      enums: option.enums ?? [],
      fixed: option.fixed === true,
    })),
    profiles: (discovery.profiles ?? []).map(normalizeProfile),
    defaultSelection: normalizeSelection(discovery.defaultSelection),
    ...(discovery.backendReadiness === undefined ? {} : { backendReadiness: readinessProjection(discovery.backendReadiness) }),
    errors: discovery.errors ?? [],
  };
}

function normalizePlan(plan: LaunchPlan): LaunchPlan {
  return {
    ...plan,
    argv: plan.argv ?? [],
    warnings: plan.warnings ?? [],
    blockers: plan.blockers ?? [],
  };
}

function normalizeSelection(selection: LaunchSelection): LaunchSelection {
  return {
    ...selection,
    runtime: selection.runtime ?? '',
    backend: selection.backend ?? '',
    role: selection.role ?? 'main',
    variant: selection.variant ?? '',
    modelId: selection.modelId ?? '',
    device: selection.device ?? '',
    offloadMode: selection.offloadMode ?? 'fit-to-memory',
    optionOverrides: { ...(selection.optionOverrides ?? {}) },
    customArgs: [...(selection.customArgs ?? [])],
    removedDefaults: [...(selection.removedDefaults ?? [])],
    portAuto: selection.portAuto === true,
    port: selection.port ?? 0,
  };
}

function normalizeProfile(profile: LaunchProfile): LaunchProfile {
  return {
    ...profile,
    runtime: profile.runtime ?? '',
    backend: profile.backend ?? '',
    role: profile.role ?? 'main',
    variant: profile.variant ?? '',
    modelId: profile.modelId ?? '',
    device: profile.device ?? '',
    offloadMode: profile.offloadMode ?? 'fit-to-memory',
    optionOverrides: { ...(profile.optionOverrides ?? {}) },
    customArgs: [...(profile.customArgs ?? [])],
    removedDefaults: [...(profile.removedDefaults ?? [])],
  };
}

function profileFromSelection(selection: LaunchSelection): LaunchProfile {
  const { port: _port, portAuto: _portAuto, ...profile } = copySelection(selection);
  return profile;
}

export function applicableLaunchOptions(
  options: readonly LaunchOption[],
  selection: LaunchSelection,
  model?: LaunchModel,
): LaunchOption[] {
  return options.filter((option) =>
    option.fixed !== true &&
    (option.runtime === '' || option.runtime === selection.runtime) &&
    (option.backends.length === 0 || option.backends.includes(selection.backend)) &&
    (option.roles.length === 0 || option.roles.includes(selection.role)) &&
    (option.id !== 'vision-on-cpu' || model?.inputModalities?.includes('image') === true) &&
    (option.id !== 'audio-on-cpu' || model?.inputModalities?.includes('audio') === true),
  );
}

export function filterLaunchOptions(options: readonly LaunchOption[], filter: string): readonly LaunchOption[] {
  const query = filter.trim().toLowerCase();
  if (!query) return options;
  return options.filter((option) => [option.long, option.short, option.id, option.description]
    .some((value) => value?.toLowerCase().includes(query)));
}

export function withConcreteLaunchDevice(selection: LaunchSelection, variants: readonly LaunchVariant[]): LaunchSelection {
  const selected = copySelection(selection);
  if (!selected.device) {
    const device = variants.find((variant) => variant.name === selected.variant)?.devices.find((item) => item.verified);
    selected.device = device?.target || device?.id || '';
  }
  return selected;
}

export function updateLaunchOption(selection: LaunchSelection, option: LaunchOption, value: string | boolean) {
  const optionOverrides = { ...selection.optionOverrides };
  if (value === '') delete optionOverrides[option.id];
  else optionOverrides[option.id] = String(value);
  return { optionOverrides, removedDefaults: selection.removedDefaults.filter((id) => id !== option.id) };
}

export function updateLaunchOptionDefault(selection: LaunchSelection, option: LaunchOption, removed: boolean) {
  const optionOverrides = { ...selection.optionOverrides };
  if (removed) delete optionOverrides[option.id];
  const removedDefaults = removed
    ? [...new Set([...selection.removedDefaults, option.id])]
    : selection.removedDefaults.filter((id) => id !== option.id);
  return { optionOverrides, removedDefaults };
}

export function recoveryFromError(error: unknown): RecoveryCandidate | undefined {
  if (!(error instanceof ApiError) || typeof error.body !== 'object' || error.body === null) return;
  const body = error.body as Record<string, unknown>;
  const raw = typeof body.recovery === 'object' && body.recovery !== null ? body.recovery : body.candidate;
  if (typeof raw !== 'object' || raw === null) return;
  const candidate = raw as Record<string, unknown>;
  if (typeof candidate.confirmationId !== 'string' || typeof candidate.port !== 'number') return;
  return {
    confirmationId: candidate.confirmationId,
    expiresAt: typeof candidate.expiresAt === 'string' ? candidate.expiresAt : '',
    port: candidate.port,
    pid: typeof candidate.pid === 'number' ? candidate.pid : undefined,
    command: typeof candidate.command === 'string' ? candidate.command : '',
    killable: candidate.killable === true,
    reason: typeof candidate.reason === 'string' ? candidate.reason : '',
  };
}

export function sameLaunchProfileKey(left: LaunchProfileKey, right: LaunchProfileKey): boolean {
  const normalize = (value: string) => value.trim().toLowerCase();
  return normalize(left.runtime) === normalize(right.runtime) &&
    normalize(left.backend) === normalize(right.backend) &&
    normalize(left.device) === normalize(right.device) &&
    normalize(left.role) === normalize(right.role);
}

export function selectionForLaunchProfile(
  profiles: readonly LaunchProfile[],
  selection: LaunchSelection,
): LaunchSelection {
  const current = copySelection(selection);
  let profile: LaunchProfile | undefined;
  for (let index = profiles.length - 1; index >= 0; index -= 1) {
    if (sameLaunchProfileKey(profiles[index], current)) {
      profile = profiles[index];
      break;
    }
  }
  if (profile === undefined) {
    return {
      ...current,
      offloadMode: 'fit-to-memory',
      optionOverrides: {},
      customArgs: [],
      removedDefaults: [],
    };
  }
  return {
    ...current,
    ...profile,
    runtime: current.runtime,
    backend: current.backend,
    device: current.device,
    role: current.role,
    variant: profile.variant || current.variant,
    modelId: profile.modelId || current.modelId,
    optionOverrides: { ...(profile.optionOverrides ?? {}) },
    customArgs: [...(profile.customArgs ?? [])],
    removedDefaults: [...(profile.removedDefaults ?? [])],
  };
}

export function copySelection(selection: LaunchSelection): LaunchSelection {
  return normalizeSelection(selection);
}

export function isStaleLaunchPlan(error: unknown): boolean {
  return error instanceof ApiError && (
    error.status === 409 || error.code === 'launch_plan_stale' || error.code === 'launch_plan_not_found'
  );
}
