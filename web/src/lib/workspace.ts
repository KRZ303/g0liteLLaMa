import type { ApiClient } from './api';

export interface Runner {
  id: string;
  runtime: string;
  role: string;
  backend: string;
  device?: string;
  modelId?: string;
  modelPath?: string;
  host?: string;
  state: string;
  launch: boolean;
  port?: number;
  pid?: number;
  health?: string;
  detail?: string;
  lastError?: string;
  logSequence?: number;
  lastHealthCheck?: string;
  healthFailures?: number;
  restartPolicy?: string;
  restartAttempts?: number;
  command?: string[];
  capabilities?: Record<string, string>;
}

export interface Task {
  id: string;
  parentId?: string;
  kind: string;
  status: string;
  statePath?: string;
  progress?: { percent?: number; completed?: number; total?: number; message?: string };
  summary?: string;
  error?: string;
  events?: Array<{ at?: string; message?: string }>;
  createdAt?: string;
  updatedAt?: string;
}

export interface Model {
  id: string;
  role: string;
  runtime: string;
  state: string;
  required: boolean;
}

export type BackendReadinessState = 'available' | 'likely' | 'missing' | 'unsupported' | 'unknown' | 'degraded' | 'blocked';

export interface BackendReadinessRecord {
  runtime: string;
  backend: string;
  state: BackendReadinessState;
  key: string;
  detectedState: BackendReadinessState;
  detectedDetail: string;
  probeState: BackendReadinessState;
  probeDetail: string;
  probeMetadata: Record<string, string>;
  operatorOverride: string;
  effectiveState: BackendReadinessState;
  devices: string[];
  lastEvidenceAt: string;
  reason: string;
  sources: string[];
  metadata: Record<string, string>;
  doctorMessages: string[];
}

export interface BackendReadinessReport {
  backends: BackendReadinessRecord[];
  doctorMessages: string[];
  revision: number;
}

export const LOG_SEVERITIES = ['trace', 'debug', 'info', 'warn', 'error', 'fatal', 'unlabeled'] as const;
export type LogSeverity = typeof LOG_SEVERITIES[number];

export interface WorkspaceSnapshot {
  status: Record<string, unknown>;
  state: Record<string, unknown>;
  hardware: Record<string, unknown>;
  readiness: BackendReadinessReport;
  runners: Runner[];
  routes: Record<string, string>;
  tasks: Task[];
  models: Model[];
}

export interface HealthSummary {
  state: 'ready' | 'degraded' | 'failed' | 'unknown';
  checks: string[];
}

export async function loadWorkspaceSnapshot(client: ApiClient): Promise<WorkspaceSnapshot> {
  const [status, state, hardware, readiness, runnerState, modelState] = await Promise.all([
    client.request<Record<string, unknown>>('/g0litellama/v1/status'),
    client.request<Record<string, unknown>>('/g0litellama/v1/state'),
    client.request<Record<string, unknown>>('/g0litellama/v1/hardware'),
    client.request<unknown>('/g0litellama/v1/backend-readiness'),
    client.request<Record<string, unknown>>('/g0litellama/v1/state/runners'),
    client.request<Record<string, unknown>>('/g0litellama/v1/state/models'),
  ]);
  return {
    status,
    state,
    hardware,
    readiness: readinessProjection(readiness),
    ...runnerProjection(state, runnerState),
    tasks: tasksProjection(state),
    models: modelsProjection(modelState),
  };
}

export function runnerProjection(
  state: Record<string, unknown>,
  runnerState: Record<string, unknown>,
): Pick<WorkspaceSnapshot, 'runners' | 'routes'> {
  const runnerSource = array(runnerState.runners).map(asRunner).filter((runner): runner is Runner => runner !== undefined);
  const stateRunners = array(asRecord(state.runners)?.runners)
    .map(asRunner)
    .filter((runner): runner is Runner => runner !== undefined);
  const routeSource = asRecord(runnerState.routes) ?? asRecord(asRecord(state.runners)?.routes) ?? {};
  return { runners: Array.isArray(runnerState.runners) ? runnerSource : stateRunners, routes: stringEntries(routeSource) };
}

export function tasksProjection(state: Record<string, unknown>): Task[] {
  return values(asRecord(state.tasks)?.items).flatMap((item) => asTask(item) ?? []);
}

export function taskProjection(value: unknown): Task | undefined {
  return asTask(value);
}

export function modelsProjection(modelState: Record<string, unknown>): Model[] {
  return array(modelState.models).flatMap((value) => {
    const model = asRecord(value);
    const id = string(model?.id);
    return id === '' ? [] : [{
      id,
      role: string(model?.role),
      runtime: string(model?.runtime),
      state: string(model?.state) || 'unknown',
      required: model?.required === true,
    }];
  });
}

export function readinessProjection(value: unknown): BackendReadinessReport {
  const report = asRecord(value);
  return {
    backends: array(report?.backends).flatMap((value) => asBackendReadiness(value) ?? []),
    doctorMessages: strings(report?.doctorMessages),
    revision: number(report?.revision) ?? 0,
  };
}

export function healthSummary(snapshot: WorkspaceSnapshot): HealthSummary {
  const checks: string[] = [];
  let state: HealthSummary['state'] = 'ready';
  // A known failure outranks degradation, which outranks incomplete evidence.
  const precedence: Record<HealthSummary['state'], number> = { ready: 0, unknown: 1, degraded: 2, failed: 3 };
  const report = (next: HealthSummary['state'], message: string) => {
    checks.push(message);
    if (precedence[next] > precedence[state]) state = next;
  };

  const service = string(snapshot.status.state);
  if (service === '') report('unknown', 'service status is unknown');
  else if (service !== 'available') report('failed', `service is ${service}`);

  const persistence = string(snapshot.status.persistence);
  const persistenceError = string(snapshot.status.persistenceError);
  if (persistenceError) report('failed', `persistence reports an error: ${persistenceError}`);
  else if (persistence === 'memory') report('degraded', 'persistence is memory-backed');
  else if (persistence !== 'sqlite') report('unknown', 'persistence mode is unknown');

  if (snapshot.readiness.backends.length === 0) report('unknown', 'backend readiness is unknown');
  for (const role of ['main', 'embedding', 'reranking']) {
    const runnerID = snapshot.routes[role];
    if (!runnerID) {
      report('degraded', `${role} route is not configured`);
      continue;
    }
    const runner = snapshot.runners.find((candidate) => candidate.id === runnerID);
    if (runner === undefined) {
      report('failed', `${role} route points to missing runner ${runnerID}`);
      continue;
    }
    if (runner.state === 'unavailable' || runner.state === 'exited') report('failed', `${role} runner is ${runner.state}`);
    else if (runner.state === 'created' || runner.state === 'starting' || runner.state === 'stopped') report('degraded', `${role} runner is ${runner.state}`);
    else if (runner.state !== 'running' && runner.state !== 'external') report('unknown', `${role} runner state is unknown`);

    if (runner.health === 'failed') report('failed', `${role} runner health failed`);
    else if (runner.health === 'degraded') report('degraded', `${role} runner health is degraded`);
    else if (runner.health !== 'healthy') report('unknown', `${role} runner health is unknown`);

    if (runner.launch) {
      const backend = snapshot.readiness.backends.find((candidate) =>
        candidate.runtime === runner.runtime && candidate.backend === readinessBackend(runner.backend));
      if (backend === undefined || backend.state === 'unknown') report('unknown', `${role} backend readiness is unknown`);
      else if (backend.state === 'likely') report('degraded', `${role} backend ${backend.backend} is only likely available`);
      else if (backend.state === 'degraded') report('degraded', `${role} backend ${backend.backend} is degraded`);
      else if (backend.state === 'missing' || backend.state === 'unsupported' || backend.state === 'blocked') report('failed', `${role} backend ${backend.backend} is ${backend.state}`);
    }
  }
  for (const task of snapshot.tasks) {
    if (task.status === 'failed') report('failed', `task ${task.id} failed${task.error ? `: ${task.error}` : ''}`);
  }
  for (const model of snapshot.models.filter((candidate) => candidate.required)) {
    if (model.state === 'missing' || model.state === 'error') report('failed', `required model ${model.id} is ${model.state}`);
    else if (model.state === 'downloading') report('degraded', `required model ${model.id} is downloading`);
    else if (model.state !== 'present') report('unknown', `required model ${model.id} state is unknown`);
  }
  return state === 'ready' ? { state, checks: ['all displayed checks are ready'] } : { state, checks };
}

export function filterRunners(runners: readonly Runner[], query: string, role: string, state: string): Runner[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return runners
    .filter((runner) => (role === 'all' ? true : runner.role === role))
    .filter((runner) => (state === 'all' ? true : runner.state === state))
    .filter((runner) => {
      const text = [runner.id, runner.role, runner.runtime, runner.backend, runner.modelId, runner.state]
        .filter(Boolean)
        .join(' ')
        .toLowerCase();
      return terms.every((term) => text.includes(term));
    })
    .sort((left, right) => left.id.localeCompare(right.id));
}

export function boundedAppend<T>(items: readonly T[], next: T, maximum: number): T[] {
  return [...items, next].slice(-maximum);
}

export function sanitizeURLForDisplay(value: string): string {
  if (value === '') return '';
  try {
    const url = new URL(value);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return '[unsupported URL]';
    url.username = '';
    url.password = '';
    url.search = '';
    url.hash = '';
    return url.toString();
  } catch {
    return '[invalid URL]';
  }
}

export function redactCommandForDisplay(command: readonly string[]): string[] {
  let redactNext = false;
  return command.map((argument) => {
    if (redactNext) {
      redactNext = false;
      return '[redacted]';
    }
    const trimmed = argument.trim();
    const separator = trimmed.search(/[=:]/);
    if (separator > 0 && isCredentialName(trimmed.slice(0, separator))) {
      return `${trimmed.slice(0, separator + 1)}[redacted]`;
    }
    if (isCredentialName(trimmed) || /^bearer$/i.test(trimmed)) {
      redactNext = true;
      return argument;
    }
    return argument
      .replace(/\bbearer\s+\S+/gi, 'Bearer [redacted]')
      .replace(/https?:\/\/[^\s]+/gi, (url) => sanitizeURLForDisplay(url));
  });
}

export function sanitizeStructuredEvidence(value: unknown, key = ''): unknown {
  if (key !== '' && isCredentialName(key)) return '[redacted]';
  if (Array.isArray(value)) {
    return key.toLowerCase().includes('command') && value.every((item) => typeof item === 'string')
      ? redactCommandForDisplay(value as string[])
      : value.map((item) => sanitizeStructuredEvidence(item));
  }
  const record = asRecord(value);
  if (record !== undefined) {
    return Object.fromEntries(Object.entries(record).map(([name, item]) => [name, sanitizeStructuredEvidence(item, name)]));
  }
  if (typeof value !== 'string') return value;
  if (/^(?:upstream|endpoint|url)$/i.test(key)) return sanitizeURLForDisplay(value);
  return value
    .replace(/\bbearer\s+\S+/gi, 'Bearer [redacted]')
    .replace(/https?:\/\/[^\s]+/gi, (url) => sanitizeURLForDisplay(url));
}

export function parseLeadingLogSeverity(line: string): LogSeverity {
  const match = line.match(/^\s*(?:\[\s*)?(trace|debug|info|warn(?:ing)?|error|fatal)(?:\s*\])?(?=$|[\s:|=\->])/i);
  const severity = match?.[1]?.toLowerCase();
  if (severity === 'warning') return 'warn';
  return LOG_SEVERITIES.includes(severity as LogSeverity) && severity !== 'unlabeled' ? severity as LogSeverity : 'unlabeled';
}

export function matchesLog(
  entry: { source: string; stream: string; line: string },
  source: string,
  stream: string,
  severity: string,
  text: string,
): boolean {
  return (
    (source === 'all' || entry.source === source) &&
    (stream === 'all' || entry.stream === stream) &&
    (severity === 'all' || parseLeadingLogSeverity(entry.line) === severity) &&
    entry.line.toLowerCase().includes(text.trim().toLowerCase())
  );
}

function asRunner(value: unknown): Runner | undefined {
  const runner = asRecord(value);
  if (runner === undefined || !string(runner.id)) return undefined;
  return {
    id: string(runner.id),
    runtime: string(runner.runtime),
    role: string(runner.role),
    backend: string(runner.backend),
    device: string(runner.device) || undefined,
    modelId: string(runner.modelId) || undefined,
    modelPath: string(runner.modelPath) || undefined,
    host: string(runner.host) || undefined,
    state: string(runner.state) || 'unknown',
    launch: runner.launch !== false,
    port: typeof runner.port === 'number' ? runner.port : undefined,
    pid: number(runner.pid),
    health: string(runner.health) || undefined,
    detail: string(runner.detail) || undefined,
    lastError: string(runner.lastError) || undefined,
    logSequence: number(runner.logSequence),
    lastHealthCheck: string(runner.lastHealthCheck) || undefined,
    healthFailures: number(runner.healthFailures),
    restartPolicy: string(runner.restartPolicy) || undefined,
    restartAttempts: number(runner.restartAttempts),
    command: array(runner.command).filter((part): part is string => typeof part === 'string'),
    capabilities: stringEntries(asRecord(runner.capabilities) ?? {}),
  };
}

function asTask(value: unknown): Task | undefined {
  const task = asRecord(value);
  if (task === undefined || !string(task.id)) return undefined;
  const progress = asRecord(task.progress);
  return {
    id: string(task.id),
    parentId: string(task.parentId) || undefined,
    kind: string(task.kind),
    status: string(task.status),
    statePath: string(task.statePath) || undefined,
    progress: progress === undefined ? undefined : {
      percent: number(progress.percent),
      completed: number(progress.completed),
      total: number(progress.total),
      message: string(progress.message) || undefined,
    },
    summary: string(task.summary) || undefined,
    error: string(task.error) || undefined,
    events: array(task.events).map(asRecord).filter((event): event is Record<string, unknown> => event !== undefined).map((event) => ({ at: string(event.at) || undefined, message: string(event.message) || undefined })),
    createdAt: string(task.createdAt) || undefined,
    updatedAt: string(task.updatedAt) || undefined,
  };
}

function asBackendReadiness(value: unknown): BackendReadinessRecord | undefined {
  const backend = asRecord(value);
  const runtime = string(backend?.runtime);
  const name = string(backend?.backend);
  if (runtime === '' || name === '') return undefined;
  const state = readinessState(backend?.state);
  return {
    key: string(backend?.key) || `${runtime}/${name}`,
    runtime,
    backend: name,
    state,
    detectedState: readinessState(backend?.detectedState),
    detectedDetail: string(backend?.detectedDetail),
    probeState: readinessState(backend?.probeState),
    probeDetail: string(backend?.probeDetail),
    probeMetadata: stringEntries(asRecord(backend?.probeMetadata) ?? {}),
    operatorOverride: string(backend?.operatorOverride) || 'default',
    effectiveState: readinessState(backend?.effectiveState ?? backend?.state),
    devices: strings(backend?.devices),
    lastEvidenceAt: string(backend?.lastEvidenceAt),
    reason: string(backend?.reason),
    sources: strings(backend?.sources),
    metadata: stringEntries(asRecord(backend?.metadata) ?? {}),
    doctorMessages: strings(backend?.doctorMessages),
  };
}

function readinessState(value: unknown): BackendReadinessState {
  const state = string(value);
  return ['available', 'likely', 'missing', 'unsupported', 'unknown', 'degraded', 'blocked'].includes(state)
    ? state as BackendReadinessState : 'unknown';
}

function readinessBackend(backend: string): string {
  return /^cuda\d+$/i.test(backend) ? 'cuda' : backend;
}

function isCredentialName(value: string): boolean {
  const name = value
    .replace(/^-+/, '')
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .toLowerCase();
  return /(?:^|[_-])(?:token|password|passwd|auth|authorization|key|secret)(?:$|[_-])/.test(name) ||
    /^(?:apikey|accesskey|secretkey)$/.test(name);
}

function asRecord(value: unknown): Record<string, unknown> | undefined {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

function array(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function values(value: unknown): unknown[] {
  if (Array.isArray(value)) return value;
  const record = asRecord(value);
  return record === undefined ? [] : Object.values(record);
}

function strings(value: unknown): string[] {
  return array(value).filter((item): item is string => typeof item === 'string');
}

function string(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function number(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

function stringEntries(value: Record<string, unknown>): Record<string, string> {
  return Object.fromEntries(Object.entries(value).filter((entry): entry is [string, string] => typeof entry[1] === 'string'));
}
