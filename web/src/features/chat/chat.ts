import { ApiError, type ApiClient } from '../../lib/api/client';
import { streamLines, streamingFetch } from '../../lib/api/stream';
import type { Runner } from '../../lib/workspace';
import { runnerUsable } from '../runners/runners';

export const MAX_CHAT_MESSAGES = 500;
export const CHAT_PAINT_INTERVAL_MS = 50;
export const CHAT_PERSIST_INTERVAL_MS = 300;
export const CHAT_SETTINGS_SAVE_DELAY_MS = 300;
export const CHAT_SETTINGS_RETRY_DELAY_MS = 1000;

export type ChatMessageStatus = 'final' | 'partial' | 'interrupted' | 'error';

export interface ChatMessage {
  id?: string;
  role: string;
  content: string;
  status?: ChatMessageStatus;
}

export interface ChatSession {
  id: string;
  label: string;
  source: string;
  revision: number;
  messages: ChatMessage[];
  draft: string;
  systemPrompt: string;
  targetRole: string;
  runnerId: string;
  temperature?: number;
  topP?: number;
  topK?: number;
  seed?: number;
  maxTokens?: number;
  stream: boolean;
  thinking: boolean;
	reasoningEffort: string;
  thinkingText: string;
  showThinking: boolean;
  busy: boolean;
  status: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface ChatState {
  version: number;
  activeSessionId: string;
  sessions: Record<string, ChatSession>;
}

export type ChatPatch = Record<string, unknown>;

export function createChatPatchQueue() {
  type Save = (patch: ChatPatch) => Promise<void>;
  interface SaveEntry {
    patch: ChatPatch;
    save: Save;
    retryable: Set<string>;
    timer: ReturnType<typeof setTimeout>;
    done?: Promise<void>;
  }
  const pending = new Map<string, SaveEntry>();
  const inFlight = new Map<string, Set<SaveEntry>>();
  let cancelled = false;

  function arm(id: string, patch: ChatPatch, save: Save, retryable: Set<string>, delay: number) {
    clearTimeout(pending.get(id)?.timer);
    const timer = setTimeout(() => { void flush(id).catch(() => undefined); }, delay);
    pending.set(id, { patch, save, retryable, timer });
  }

  function supersede(id: string, ...fields: string[]) {
    for (const entry of inFlight.get(id) ?? []) {
      for (const field of fields) entry.retryable.delete(field);
    }
    const queued = pending.get(id);
    if (!queued) return;
    for (const field of fields) {
      queued.retryable.delete(field);
      delete queued.patch[field];
    }
    if (!Object.keys(queued.patch).length) {
      clearTimeout(queued.timer);
      pending.delete(id);
    }
  }

  function schedule(id: string, patch: ChatPatch, save: Save) {
    if (cancelled) return;
    const fields = Object.keys(patch);
    supersede(id, ...fields);
    const queued = pending.get(id);
    arm(id, { ...queued?.patch, ...patch }, save, new Set([...(queued?.retryable ?? []), ...fields]), CHAT_SETTINGS_SAVE_DELAY_MS);
  }

  function discard(id: string) {
    clearTimeout(pending.get(id)?.timer);
    pending.delete(id);
    inFlight.delete(id);
  }

  async function flush(id: string) {
    const queued = pending.get(id);
    if (!queued) return;
    clearTimeout(queued.timer);
    pending.delete(id);
    const active = inFlight.get(id) ?? new Set<SaveEntry>();
    active.add(queued);
    inFlight.set(id, active);
    queued.done = save(id, queued, active);
    await queued.done;
  }

  async function save(id: string, queued: SaveEntry, active: Set<SaveEntry>) {
    try {
      await queued.save(queued.patch);
    } catch (error) {
      if (inFlight.get(id) === active && queued.retryable.size) {
        const failed = Object.fromEntries([...queued.retryable].map((field) => [field, queued.patch[field]]));
        const newer = pending.get(id);
        if (newer) newer.patch = { ...failed, ...newer.patch };
        else arm(id, failed, queued.save, new Set(), CHAT_SETTINGS_RETRY_DELAY_MS);
      }
      throw error;
    } finally {
      active.delete(queued);
      if (!active.size && inFlight.get(id) === active) inFlight.delete(id);
    }
  }

  async function settle(id: string) {
    while (pending.has(id) || inFlight.has(id)) {
      const saves = [...inFlight.get(id) ?? []].map(({ done }) => done);
      if (pending.has(id)) saves.push(flush(id));
      await Promise.allSettled(saves);
    }
  }

  return {
    schedule,
    flush,
    settle,
    discard,
    supersede,
    read: (id: string) => pending.get(id)?.patch,
    cancel() {
      cancelled = true;
      for (const { timer } of pending.values()) clearTimeout(timer);
      pending.clear();
      inFlight.clear();
    },
  };
}

export interface RunnerAvailability {
  state: 'ready' | 'unselected' | 'missing' | 'stopped' | 'unready' | 'incompatible';
  detail: string;
  runner?: Runner;
}

export interface ChatStreamDelta {
  content: string;
  reasoning: string;
  done: boolean;
}

interface StreamBatcherOptions {
  onPaint(content: string, reasoning: string): void;
  onPersist(): void;
  schedule?: (callback: () => void, delay: number) => ReturnType<typeof setTimeout>;
  cancel?: (timer: ReturnType<typeof setTimeout>) => void;
  paintIntervalMs?: number;
  persistIntervalMs?: number;
}

export interface StreamBatcher {
  push(delta: Pick<ChatStreamDelta, 'content' | 'reasoning'>): void;
  finish(): void;
  cancel(): void;
}

export interface SendGuard {
  begin(sessionID: string): AbortController | undefined;
  release(controller: AbortController): void;
  abort(): void;
  current(): AbortController | undefined;
}

export function parseChatState(value: unknown): ChatState {
  const state = record(value);
  const rawSessions = state === undefined ? undefined : state.sessions;
  const entries = Array.isArray(rawSessions)
    ? rawSessions.map((session) => [string(record(session)?.id), session] as const)
    : Object.entries(record(rawSessions) ?? {});
  const sessions: Record<string, ChatSession> = {};
  for (const [fallbackID, raw] of entries) {
    const session = parseChatSession(raw, fallbackID);
    if (session !== undefined) sessions[session.id] = session;
  }
  const active = string(state?.activeSessionId);
  return {
    version: integer(state?.version) ?? 1,
    activeSessionId: active in sessions ? active : Object.keys(sessions)[0] ?? '',
    sessions,
  };
}

export function parseChatSession(value: unknown, fallbackID = ''): ChatSession | undefined {
  const session = record(value);
  const id = string(session?.id) || fallbackID;
  if (session === undefined || id === '') return undefined;
	const effort = reasoningEffort(session.reasoningEffort);
  return {
    id,
    label: string(session.label) || 'Untitled chat',
    source: string(session.source),
    revision: integer(session.revision) ?? 0,
    messages: array(session.messages).flatMap((message) => parseChatMessage(message) ?? []),
    draft: string(session.draft),
    systemPrompt: string(session.systemPrompt),
    targetRole: string(session.targetRole) || 'main',
    runnerId: string(session.runnerId),
    temperature: finiteNumber(session.temperature),
    topP: finiteNumber(session.topP),
    topK: positiveInteger(session.topK),
    seed: integer(session.seed),
    maxTokens: positiveInteger(session.maxTokens),
    stream: session.stream !== false,
	thinking: effort === '' ? session.thinking === true : effort !== 'none',
	reasoningEffort: effort,
    thinkingText: string(session.thinkingText),
    showThinking: session.showThinking === true,
    busy: session.busy === true,
    status: string(session.status) || 'idle',
    createdAt: optionalString(session.createdAt),
    updatedAt: optionalString(session.updatedAt),
  };
}

export function mergeChatMessages(remote: readonly ChatMessage[], local: readonly ChatMessage[]): ChatMessage[] {
  const merged: ChatMessage[] = [];
  let index = 0;
  while (index < remote.length && index < local.length && mergeableMessage(remote[index], local[index])) {
    merged.push(preferredMessage(remote[index], local[index]));
    index += 1;
  }
  return [...merged, ...remote.slice(index), ...local.slice(index)];
}

export function hasChatTranscriptPrefix(messages: readonly ChatMessage[], prefix: readonly ChatMessage[]): boolean {
  return prefix.every((message, index) => {
    const current = messages[index];
    return current?.role === message.role && current.content === message.content &&
      (current.status ?? 'final') === (message.status ?? 'final');
  });
}

export function removePendingChatTurn(messages: readonly ChatMessage[], prompt: string): ChatMessage[] {
  for (let index = messages.length - 2; index >= 0; index -= 1) {
    const user = messages[index];
    const assistant = messages[index + 1];
    if (
      user.role === 'user' && user.content === prompt && (user.status === undefined || user.status === 'final') &&
      assistant.role === 'assistant' && assistant.content === '' && assistant.status === 'partial'
    ) {
      return [...messages.slice(0, index), ...messages.slice(index + 2)];
    }
  }
  return [...messages];
}

export function runnerAvailability(session: ChatSession | undefined, runners: readonly Runner[]): RunnerAvailability {
  if (session !== undefined && session.targetRole !== 'main') {
    return { state: 'incompatible', detail: `Legacy ${session.targetRole} target requires a main runner. Choose one to keep this session and its history.` };
  }
  if (session === undefined || session.runnerId === '') {
    return { state: 'unselected', detail: 'Choose a concrete main runner. Global routes will not change.' };
  }
  const runner = runners.find((candidate) => candidate.id === session.runnerId);
  if (runner === undefined) return { state: 'missing', detail: `Runner ${session.runnerId} is no longer registered.` };
  if (!chatRunnerEligible(runner)) {
    return { state: 'incompatible', detail: `${runner.id} cannot serve ${session.targetRole || 'chat'} requests.`, runner };
  }
  if (runner.state !== 'running') return { state: 'stopped', detail: `${runner.id} is ${runner.state}; start it before sending.`, runner };
  if (!runnerUsable(runner)) return { state: 'unready', detail: `${runner.id} health is ${runner.health || 'unknown'}.`, runner };
  return { state: 'ready', detail: `${runner.id} is ready for direct chat inference.`, runner };
}

export function chatRunnerEligible(runner: Runner): boolean {
  return runner.role === 'main' && runner.launch && runner.capabilities?.chat !== 'false';
}

export function chatRunnerPatch(runnerId: string, runtime?: string): ChatPatch {
  return {
    runnerId,
    ...(runnerId === '' ? {} : { targetRole: 'main' }),
    ...(runtime?.toLowerCase() === 'llamacpp' ? { reasoningEffort: '' } : {}),
  };
}

export function chatReasoningEffortPatch(reasoningEffort: string): ChatPatch {
  return {
    reasoningEffort,
    ...(reasoningEffort === '' ? {} : { thinking: reasoningEffort !== 'none' }),
  };
}

export function applyChatPatch(session: ChatSession, patch: ChatPatch): ChatSession {
  const next = { ...session };
  for (const [field, value] of Object.entries(patch)) {
    if (field === 'temperature' || field === 'topP' || field === 'topK' || field === 'seed' || field === 'maxTokens') {
      next[field] = typeof value === 'number' ? value : undefined;
    } else if (field in next) {
      Object.assign(next, { [field]: value });
    }
  }
  return next;
}

export function parseChatMutationSession(value: unknown): ChatSession | undefined {
  return parseChatSession(value) ?? parseChatSession(record(value)?.session);
}

export function isChatRevisionConflict(error: unknown): boolean {
  return error instanceof ApiError && error.status === 409 && (error.code === 'revision_conflict' || error.code === 'chat_revision_conflict');
}

export async function retryChatRevision<T>(attempt: (retry: boolean) => Promise<T>, refresh: () => Promise<unknown>): Promise<T> {
  try {
    return await attempt(false);
  } catch (error) {
    if (!isChatRevisionConflict(error)) throw error;
    await refresh();
    return attempt(true);
  }
}

export function isChatRunnerRecoveryError(error: unknown): boolean {
  return error instanceof ApiError && (error.code === 'runner_not_found' || error.status === 404 || error.status === 503);
}

export function chatMessageKey(message: ChatMessage, index: number): string {
  return message.id ?? `${message.role}-${message.status ?? 'final'}-${message.content.slice(0, 24)}-${index}`;
}

export function latestAssistantIndex(messages: readonly ChatMessage[]): number {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index].role === 'assistant') return index;
  }
  return -1;
}

function findStreamingAssistant(messages: readonly ChatMessage[]): number {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index].role === 'assistant' && messages[index].status === 'partial') return index;
  }
  return -1;
}

export function appendChatDelta(session: ChatSession, content: string, reasoning: string) {
  const messages = [...session.messages];
  const index = findStreamingAssistant(messages);
  if (index >= 0) messages[index] = { ...messages[index], content: messages[index].content + content, status: 'partial' };
  return { messages, thinkingText: session.thinkingText + reasoning };
}

export function finalizeChatAssistant(session: ChatSession, status: Exclude<ChatMessageStatus, 'partial'>, fallback = '') {
  const messages = [...session.messages];
  const index = findStreamingAssistant(messages);
  if (index >= 0) messages[index] = { ...messages[index], content: messages[index].content || fallback, status };
  return { messages, busy: false, status: 'idle' };
}

export function chatTranscriptPatch(session: ChatSession, busy: boolean): ChatPatch {
  return {
    messages: session.messages,
    draft: session.draft,
    thinkingText: session.thinkingText,
    busy,
    status: busy ? 'responding' : 'idle',
    assistantIndex: busy ? findStreamingAssistant(session.messages) : -1,
  };
}

export function chatSessionPatchRequest(patch: ChatPatch, expectedRevision: number): ChatPatch {
  // The core only accepts role, content, and status. Message IDs belong to the UI.
  const messages = Array.isArray(patch.messages)
    ? patch.messages.map(({ role, content, status }: ChatMessage) => ({ role, content, status }))
    : undefined;
  return { ...patch, expectedRevision, ...(messages === undefined ? {} : { messages }) };
}

export function isModelContextMessage(message: ChatMessage): boolean {
  return (message.role === 'user' || message.role === 'assistant') &&
    message.content.trim() !== '' &&
    (message.status === undefined || message.status === 'final');
}

export function buildChatCompletionRequest(session: ChatSession, runner: Runner): Record<string, unknown> {
  const messages = session.messages.filter(isModelContextMessage)
    .map((message) => ({ role: message.role, content: message.content }));
  if (session.systemPrompt.trim() !== '') messages.unshift({ role: 'system', content: session.systemPrompt.trim() });
  const liteRT = runner.runtime.toLowerCase() === 'litert';
  return {
    model: runner.modelId || runner.id,
    messages,
    stream: session.stream,
	...(liteRT ? { reasoning_effort: session.reasoningEffort || (session.thinking ? 'high' : 'none') } : { thinking: session.thinking }),
    ...(runner.runtime.toLowerCase() === 'llamacpp'
      ? { chat_template_kwargs: { enable_thinking: session.thinking } }
      : {}),
    ...(session.temperature === undefined ? {} : { temperature: session.temperature }),
    ...(session.topP === undefined ? {} : { top_p: session.topP }),
    ...(session.topK === undefined ? {} : { top_k: session.topK }),
    ...(session.seed === undefined ? {} : { seed: session.seed }),
    ...(session.maxTokens === undefined ? {} : liteRT
      ? { max_completion_tokens: session.maxTokens }
      : { max_tokens: session.maxTokens }),
  };
}

export function parseOpenAIStreamLine(line: string): ChatStreamDelta | undefined {
  const trimmed = line.trim();
  if (!trimmed.startsWith('data:')) return undefined;
  const data = trimmed.slice(5).trim();
  if (data === '[DONE]') return { content: '', reasoning: '', done: true };
  let decoded: unknown;
  try {
    decoded = JSON.parse(data) as unknown;
  } catch {
    throw new TypeError('chat stream returned invalid JSON');
  }
  const choices = array(record(decoded)?.choices);
  let content = '';
  let reasoning = '';
  for (const choice of choices) {
    const delta = record(record(choice)?.delta);
    content += string(delta?.content);
    reasoning += string(delta?.reasoning_content) + string(delta?.reasoning) + string(delta?.thinking);
  }
  return { content, reasoning, done: false };
}

export function parseChatCompletion(value: unknown): ChatStreamDelta {
  const message = record(record(array(record(value)?.choices)[0])?.message);
  if (message === undefined) throw new TypeError('chat response had no message');
  const content = string(message.content);
  const reasoning = string(message.reasoning_content) + string(message.reasoning) + string(message.thinking);
  if (content === '' && reasoning === '') throw new TypeError('chat response was empty');
  return { content, reasoning, done: true };
}

export function createStreamBatcher(options: StreamBatcherOptions): StreamBatcher {
  const schedule = options.schedule ?? ((callback, delay) => setTimeout(callback, delay));
  const cancel = options.cancel ?? ((timer) => clearTimeout(timer));
  const paintInterval = options.paintIntervalMs ?? CHAT_PAINT_INTERVAL_MS;
  const persistInterval = options.persistIntervalMs ?? CHAT_PERSIST_INTERVAL_MS;
  let paintTimer: ReturnType<typeof setTimeout> | undefined;
  let persistTimer: ReturnType<typeof setTimeout> | undefined;
  let content = '';
  let reasoning = '';

  const paint = () => {
    paintTimer = undefined;
    if (content === '' && reasoning === '') return;
    const nextContent = content;
    const nextReasoning = reasoning;
    content = '';
    reasoning = '';
    options.onPaint(nextContent, nextReasoning);
  };
  const persist = () => {
    persistTimer = undefined;
    paint();
    options.onPersist();
  };
  const clear = () => {
    if (paintTimer !== undefined) cancel(paintTimer);
    if (persistTimer !== undefined) cancel(persistTimer);
    paintTimer = undefined;
    persistTimer = undefined;
  };

  return {
    push(delta) {
      content += delta.content;
      reasoning += delta.reasoning;
      if (paintTimer === undefined) paintTimer = schedule(paint, paintInterval);
      if (persistTimer === undefined) persistTimer = schedule(persist, persistInterval);
    },
    finish() {
      clear();
      paint();
      options.onPersist();
    },
    cancel: clear,
  };
}

export async function readChatReply(api: ApiClient, baseOrigin: string, session: ChatSession, runner: Runner,
  signal: AbortSignal, callbacks: StreamBatcherOptions): Promise<void> {
  const path = `/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/chat/completions`;
  const init = {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(buildChatCompletionRequest(session, runner)),
    signal,
  };
  if (!session.stream) {
    const delta = parseChatCompletion(await api.request(path, init));
    callbacks.onPaint(delta.content, delta.reasoning);
    return;
  }

  let terminalizing = false;
  const batcher = createStreamBatcher({
    ...callbacks,
    onPersist: () => { if (!terminalizing) callbacks.onPersist(); },
  });
  try {
    for await (const line of streamLines(streamingFetch({ baseOrigin, path, init, signal }))) {
      const delta = parseOpenAIStreamLine(line);
      if (delta === undefined) continue;
      if (delta.done) return;
      batcher.push(delta);
    }
    throw new Error('Chat stream ended before [DONE]; partial output was retained.');
  } finally {
    terminalizing = true;
    batcher.finish();
  }
}

// createSendGuard owns the single in-flight send slot. Callers take the slot
// synchronously before their first await, so a second send in the same task is
// ignored instead of starting a duplicate completion.
export function createSendGuard(): SendGuard {
  let controller: AbortController | undefined;

  return {
    begin() {
      if (controller !== undefined) return undefined;
      controller = new AbortController();
      return controller;
    },
    release(released) {
      if (controller !== released) return;
      controller = undefined;
    },
    abort() {
      controller?.abort();
    },
    current() {
      return controller;
    },
  };
}

function parseChatMessage(value: unknown): ChatMessage | undefined {
  const message = record(value);
  const role = string(message?.role);
  if (role === '') return undefined;
  const rawStatus = string(message?.status);
  const status = ['final', 'partial', 'interrupted', 'error'].includes(rawStatus)
    ? rawStatus as ChatMessageStatus
    : undefined;
  const id = string(message?.id);
  return { ...(id === '' ? {} : { id }), role, content: string(message?.content), ...(status === undefined ? {} : { status }) };
}

function preferredMessage(left: ChatMessage, right: ChatMessage): ChatMessage {
  const statusRank: Record<ChatMessageStatus, number> = { partial: 0, interrupted: 1, error: 2, final: 3 };
  const rank = (message: ChatMessage): number => (message.status === undefined ? 3 : statusRank[message.status]);
  // Keep content and status from the same message so status always describes the
  // content that was kept. Longer content wins; on a tie the higher-ranked status wins.
  const preferRight =
    right.content.length > left.content.length ||
    (right.content.length === left.content.length && rank(right) > rank(left));
  return preferRight ? right : left;
}

function mergeableMessage(left: ChatMessage, right: ChatMessage): boolean {
  if (left.role !== right.role) return false;
  if (left.content === right.content) return true;
  if (left.role !== 'assistant' || left.status !== 'partial' && right.status !== 'partial') return false;
  return left.content.startsWith(right.content) || right.content.startsWith(left.content);
}

function record(value: unknown): Record<string, unknown> | undefined {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

function array(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function string(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function optionalString(value: unknown): string | undefined {
  const result = string(value);
  return result === '' ? undefined : result;
}

function finiteNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

function integer(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

function positiveInteger(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : undefined;
}

function reasoningEffort(value: unknown): string {
	const effort = string(value).toLowerCase();
	return ['', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh'].includes(effort) ? effort : '';
}
