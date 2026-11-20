import { expect, test, vi } from 'bun:test';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { parseChatSession, type ChatSession } from '@shared/features/chat/chat';
import { ApiError, type ApiClient } from '@shared/lib/api/client';
import type { Runner } from '@shared/lib/workspace';
import {
  ChatTranscriptChanged, checkChatRevision, coalesceChatProgress, defaultChatRunner, discardChangedReply,
  editFields, mainChatRunner, ownsChatAction, prepareChatTranscript, renderedSession, replyOutcome, replyRetryFailure,
  retryableReply, retryReplyPatch, sameChatTranscript, staleChatRevision, type Transcript,
} from './chat-decisions';
import { chatActions } from './chat-store';
import { commitChatCache, createQueries, queryDefaults, readChatCache } from './queries';

const runner: Runner = {
  id: 'long-reply-runner', role: 'main', runtime: 'llamacpp', backend: 'cpu', modelId: 'model',
  launch: true, state: 'running', health: 'healthy',
};
const session = parseChatSession({ id: 'long-reply-session', revision: 7, runnerId: runner.id, draft: 'Prompt', stream: false })!;

test('keeps a reply saveable after six minutes with no Chat observer', async () => {
  vi.useFakeTimers();
  const client = new QueryClient({ defaultOptions: { queries: queryDefaults } });
  let remote = session;
  let beginReply = () => {};
  let finish = () => {};
  const waitingForReply = new Promise<void>((resolve) => { beginReply = resolve; });
  const heldReply = new Promise<void>((resolve) => { finish = resolve; });
  const api: ApiClient = {
    async request<T>(path: string, options?: RequestInit) {
      if (path.endsWith('/chat/completions')) {
        beginReply();
        await heldReply;
        return { choices: [{ message: { content: 'Reply after six minutes' } }] } as T;
      }
      expect(path).toBe(`/g0litellama/v1/chat/sessions/${session.id}`);
      expect(options?.method).toBe('PATCH');
      const patch = JSON.parse(String(options?.body)) as Partial<ChatSession> & { expectedRevision: number };
      expect(patch.expectedRevision).toBe(remote.revision);
      remote = { ...remote, ...patch, revision: remote.revision + 1 };
      return { session: remote } as T;
    },
  };
  commitChatCache(client, () => ({ version: 1, activeSessionId: session.id, sessions: { [session.id]: session } }));
  const observer = new QueryObserver(client, createQueries(api).chatSessions);
  const unmountChat = observer.subscribe(() => {});
  const send = chatActions(client, api, 'http://127.0.0.1:9379').send(session.id, runner);
  try {
    await waitingForReply;
    unmountChat();
    expect(queryDefaults.gcTime).toBe(Infinity);
    vi.advanceTimersByTime(6 * 60 * 1000);
    expect(readChatCache(client).sessions[session.id]?.busy).toBe(true);
    finish();
    await send;
    expect(remote.messages.at(-1)).toMatchObject({ status: 'final', content: 'Reply after six minutes' });
    expect(readChatCache(client).sessions[session.id]?.revision).toBe(session.revision + 2);
  } finally {
    finish();
    await send;
    unmountChat();
    client.clear();
    vi.useRealTimers();
  }
});

test('chooses the terminal state and restores a prompt only when it can be retried', () => {
  const controller = new AbortController();
  const failure = { cause: new Error('Failed') };
  const gone = { cause: new ApiError('Runner gone', { status: 404 }) };
  expect(replyOutcome(controller.signal, true, true, 'Prompt')).toEqual({ status: 'final', recoverPrompt: undefined });
  expect(replyOutcome(controller.signal, false, false, 'Prompt', failure)).toEqual({ status: 'error', recoverPrompt: 'Prompt' });
  expect(replyOutcome(controller.signal, true, false, 'Prompt', failure)).toEqual({ status: 'error', recoverPrompt: undefined });
  expect(replyOutcome(controller.signal, true, false, 'Prompt', gone)).toEqual({ status: 'error', recoverPrompt: 'Prompt' });
  expect(replyOutcome(controller.signal, true, true, 'Prompt', gone)).toEqual({ status: 'error', recoverPrompt: undefined });
  controller.abort();
  expect(replyOutcome(controller.signal, true, false, 'Prompt', failure)).toEqual({ status: 'interrupted', recoverPrompt: undefined });
  const changed = new ChatTranscriptChanged();
  expect(() => replyOutcome(controller.signal, true, false, 'Prompt', { cause: changed })).toThrow(changed);
  expect(() => replyOutcome(AbortSignal.abort(changed), true, false, 'Prompt', failure)).toThrow(changed);
});

test('skips terminal progress and protects an unsaved reply from later transcript changes', () => {
  const base: ChatSession = { ...session, messages: [{ role: 'user', content: 'Prompt' }], draft: '' };
  const transcript: Transcript = { ...base, messages: [...base.messages, { role: 'assistant', content: 'Answer', status: 'final' }] };
  expect(prepareChatTranscript(base, undefined, base.messages, true)).toBeUndefined();
  expect(prepareChatTranscript(base, transcript, base.messages, true)).toBeUndefined();
  expect(prepareChatTranscript(base, { ...transcript, busy: true }, base.messages, true)?.patch.busy).toBe(true);
  expect(prepareChatTranscript(base, transcript, base.messages, false, undefined, base)?.patch.messages).toEqual(transcript.messages);
  const cleared = { ...base, messages: [] };
  expect(() => prepareChatTranscript(cleared, transcript, base.messages, false)).toThrow(ChatTranscriptChanged);
  const appended = { ...base, messages: [...base.messages, { role: 'user', content: 'Peer prompt' }] };
  expect(() => prepareChatTranscript(appended, transcript, base.messages, false, undefined, base)).toThrow(ChatTranscriptChanged);
  const peerDraft = { ...base, draft: 'New draft', revision: base.revision + 1 };
  expect(sameChatTranscript(peerDraft, base)).toBe(true);
  expect(prepareChatTranscript(peerDraft, transcript, base.messages, false, undefined, base)?.patch.draft).toBe('New draft');
  expect(sameChatTranscript({ ...base, thinkingText: 'Different reasoning' }, base)).toBe(false);
  expect(sameChatTranscript(undefined, base)).toBe(false);
});

test('saves the latest progress once after its in-flight save completes', async () => {
  let release = () => {};
  const first = new Promise<void>((resolve) => { release = resolve; });
  const saved: string[] = [];
  let text = 'first';
  const progress = coalesceChatProgress(async () => {
    saved.push(text);
    if (saved.length === 1) await first;
  });
  const writing = progress.request();
  text = 'second';
  await progress.request();
  text = 'third';
  await progress.request();
  expect(saved).toEqual(['first']);
  release();
  await writing;
  expect(saved).toEqual(['first', 'third']);
});

test('requires the acknowledged revision for Clear or Close', () => {
  expect(() => checkChatRevision(session, session.revision, false)).not.toThrow();
  expect(() => checkChatRevision(session, session.revision, true)).toThrow('Wait for the reply to finish.');
  expect(() => checkChatRevision(undefined, session.revision, false)).toThrow('This chat no longer exists.');
  expect(() => checkChatRevision(session, session.revision - 1, false)).toThrow(staleChatRevision);
});

test('recognizes only confirmed own actions even if their events arrive first', async () => {
  const settled = new Set(['earlier']);
  const pending = new Set<Promise<unknown>>();
  expect(ownsChatAction('earlier', settled, pending)).toBe(true);
  expect(ownsChatAction('peer', settled, pending)).toBe(false);
  let respond = () => {};
  pending.add(new Promise<void>((resolve) => { respond = resolve; }).then(() => settled.add('mine')));
  pending.add(Promise.reject(new Error('Failed to save')));
  const own = ownsChatAction('mine', settled, pending);
  const peer = ownsChatAction('peer', settled, pending);
  respond();
  await expect(own).resolves.toBe(true);
  await expect(peer).resolves.toBe(false);
});

test('defaults only an unassigned Main session to a usable route runner', () => {
  expect(mainChatRunner([runner], runner.id)).toBe(runner);
  expect(mainChatRunner([{ ...runner, state: 'stopped' }], runner.id)).toBeUndefined();
  expect(mainChatRunner([runner], 'other')).toBeUndefined();
  expect(defaultChatRunner({ ...session, runnerId: '' }, runner)).toBe(runner);
  expect(defaultChatRunner({ ...session, runnerId: '', targetRole: 'embedding' }, runner)).toBeUndefined();
  expect(defaultChatRunner(session, runner)).toBeUndefined();
});

const unsavedReply = { base: session, error: 'Failed', stopWatching: () => {} };
const unsavedTranscript: Transcript = {
  ...session, draft: 'Local prompt', messages: [{ role: 'assistant', content: 'Unsaved answer', status: 'final' }],
};

test('renders an unsaved transcript only over its original server transcript', () => {
  const local = { unsaved: {}, transcripts: {}, edits: {} };
  expect(renderedSession(session, local)).toBe(session);
  const transcripts = { [session.id]: unsavedTranscript };
  expect(renderedSession(session, { ...local, transcripts }).draft).toBe('Local prompt');
  const overlay = { ...local, transcripts, unsaved: { [session.id]: unsavedReply } };
  const changedDraft = { ...session, draft: 'Peer draft', revision: session.revision + 1 };
  expect(renderedSession(changedDraft, overlay)).toMatchObject({ draft: 'Peer draft', messages: unsavedTranscript.messages });
  expect(renderedSession(changedDraft, { ...overlay, edits: { [session.id]: { draft: 'New local draft' } } }).draft)
    .toBe('New local draft');
  const changedTranscript = { ...changedDraft, thinkingText: 'Peer reasoning' };
  expect(renderedSession(changedTranscript, overlay)).toBe(changedTranscript);
});

test('reports only explicit fields for combined settings edits', () => {
  expect(editFields({ runnerId: 'next', targetRole: 'main', reasoningEffort: 'none', thinking: false, draft: 'Later' }))
    .toEqual(['runnerId', 'draft']);
  expect(editFields({ reasoningEffort: 'low', thinking: true })).toEqual(['reasoningEffort']);
  expect(editFields({ thinking: false })).toEqual(['thinking']);
});

test('discards a marked reply when its server transcript changes or disappears', () => {
  const discard = vi.fn();
  discardChangedReply({ ...session, draft: 'Peer draft' }, session, discard);
  expect(discard).not.toHaveBeenCalled();
  discardChangedReply({ ...session, thinkingText: 'Peer reasoning' }, session, discard);
  discardChangedReply(undefined, session, discard);
  expect(discard).toHaveBeenCalledTimes(2);
});

test('retries the same unsaved reply once and classifies retry failures', () => {
  expect(retryableReply(undefined)).toBeUndefined();
  expect(retryableReply({ ...unsavedReply, retrying: true })).toBeUndefined();
  expect(retryableReply(unsavedReply)).toBe(unsavedReply);
  expect(retryReplyPatch(session, unsavedTranscript, unsavedReply)).toBeUndefined();
  const replaced = { ...unsavedReply, base: { ...session } };
  expect(retryReplyPatch(session, unsavedTranscript, unsavedReply, replaced)).toBeUndefined();
  expect(retryReplyPatch(session, unsavedTranscript, unsavedReply, unsavedReply)?.messages).toEqual(unsavedTranscript.messages);
  const changed = new ChatTranscriptChanged();
  expect(() => retryReplyPatch({ ...session, busy: true }, unsavedTranscript, unsavedReply, unsavedReply)).toThrow(ChatTranscriptChanged);
  expect(replyRetryFailure(undefined, changed)).toBe('ignore');
  expect(replyRetryFailure(unsavedReply, changed)).toBe('discard');
  expect(replyRetryFailure(unsavedReply, new Error('Temporary failure'))).toBe('keep');
});
