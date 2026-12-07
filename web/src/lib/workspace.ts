export const MAX_WORKSPACE_COLLECTION_BYTES = 8 * 1024 * 1024;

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
  implicit?: boolean;
  sourcePath?: string;
  autostart?: boolean;
  port?: number;
  pid?: number;
  health?: string;
  detail?: string;
  lastError?: string;
  logSequence?: number;
  lastHealthCheck?: string;
  firstHealthyAt?: string;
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
  progress?: { percent?: number; completed?: number; total?: number; message?: string; indeterminate?: boolean };
  summary?: string;
  error?: string;
  events?: Array<{ at?: string; message?: string }>;
  createdAt?: string;
  updatedAt?: string;
}

export type InputModality = 'text' | 'image' | 'audio' | 'video';

export interface Model {
  id: string;
  filename?: string;
  repo?: string;
  variant?: string;
  targetPath?: string;
  relativePath?: string;
  files?: Array<{ relativePath: string; sizeBytes: number }>;
  managed?: boolean;
  launchUnavailableReason?: string;
  source?: string;
  sizeBytes?: number;
  bytesDownloaded?: number;
  lastError?: string;
  verification?: 'verified' | 'mismatch';
  actualSha256?: string;
  role: string;
  runtime: string;
  state: string;
  required: boolean;
  inputModalities?: InputModality[];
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
  runners: Runner[];
  routes: Record<string, string>;
  selectedRoutes?: Record<string, string>;
  serviceMode?: boolean;
}

export function runnerProjection(
  state: Record<string, unknown>,
  runnerState: Record<string, unknown>,
): WorkspaceSnapshot {
  const runnerSource = array(runnerState.runners).map(asRunner).filter((runner): runner is Runner => runner !== undefined);
  const stateRunners = array(asRecord(state.runners)?.runners)
    .map(asRunner)
    .filter((runner): runner is Runner => runner !== undefined);
  const routeSource = asRecord(runnerState.routes) ?? asRecord(asRecord(state.runners)?.routes) ?? {};
  const selectionSource = asRecord(runnerState.selectedRoutes) ?? asRecord(asRecord(state.runners)?.selectedRoutes);
  return {
    runners: Array.isArray(runnerState.runners) ? runnerSource : stateRunners,
    routes: stringEntries(routeSource),
    ...(selectionSource && { selectedRoutes: stringEntries(selectionSource) }),
    ...(runnerState.serviceMode === true || asRecord(state.runners)?.serviceMode === true ? { serviceMode: true } : {}),
  };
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
    const sizeBytes = number(model?.sizeBytes);
    const bytesDownloaded = number(model?.bytesDownloaded);
    const files = array(model?.files).flatMap((value) => {
      const file = asRecord(value);
      const relativePath = string(file?.relativePath);
      const sizeBytes = number(file?.sizeBytes);
      return relativePath && sizeBytes !== undefined ? [{ relativePath, sizeBytes }] : [];
    });
    return id === '' ? [] : [{
      id,
      ...(typeof model?.filename === 'string' ? { filename: model.filename } : {}),
      ...(typeof model?.repo === 'string' ? { repo: model.repo } : {}),
      ...(typeof model?.variant === 'string' ? { variant: model.variant } : {}),
      ...(typeof model?.targetPath === 'string' ? { targetPath: model.targetPath } : {}),
      ...(typeof model?.relativePath === 'string' ? { relativePath: model.relativePath } : {}),
      ...(files.length > 0 ? { files } : {}),
      ...(typeof model?.managed === 'boolean' ? { managed: model.managed } : {}),
      ...(typeof model?.launchUnavailableReason === 'string' ? { launchUnavailableReason: model.launchUnavailableReason } : {}),
      ...(typeof model?.source === 'string' ? { source: model.source } : {}),
      ...(sizeBytes !== undefined ? { sizeBytes } : {}),
      ...(bytesDownloaded !== undefined ? { bytesDownloaded } : {}),
      ...(typeof model?.lastError === 'string' ? { lastError: model.lastError } : {}),
      ...(model?.verification === 'verified' || model?.verification === 'mismatch' ? { verification: model.verification } : {}),
      ...(model?.verification === 'mismatch' && typeof model.actualSha256 === 'string' ? { actualSha256: model.actualSha256 } : {}),
      role: string(model?.role),
      runtime: string(model?.runtime),
      state: string(model?.state) || 'unknown',
      required: model?.required === true,
      ...(Array.isArray(model?.inputModalities) ? {
        inputModalities: model.inputModalities.filter((value): value is InputModality =>
          value === 'text' || value === 'image' || value === 'audio' || value === 'video'),
      } : {}),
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
  entry: { source: string; stream: string; line: string; severity?: LogSeverity },
  source: string,
  stream: string,
  severity: string,
  text: string,
): boolean {
  return (
    (source === 'all' || entry.source === source) &&
    (stream === 'all' || entry.stream === stream) &&
    (severity === 'all' || (entry.severity ?? parseLeadingLogSeverity(entry.line)) === severity) &&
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
    ...(runner.implicit === true ? { implicit: true } : {}),
    ...(typeof runner.sourcePath === 'string' && runner.sourcePath !== '' && { sourcePath: runner.sourcePath }),
    ...(typeof runner.autostart === 'boolean' && { autostart: runner.autostart }),
    port: typeof runner.port === 'number' ? runner.port : undefined,
    pid: number(runner.pid),
    health: string(runner.health) || undefined,
    detail: string(runner.detail) || undefined,
    lastError: string(runner.lastError) || undefined,
    logSequence: number(runner.logSequence),
    lastHealthCheck: string(runner.lastHealthCheck) || undefined,
    firstHealthyAt: string(runner.firstHealthyAt) || undefined,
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
      ...(progress.indeterminate === true ? { indeterminate: true } : {}),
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
