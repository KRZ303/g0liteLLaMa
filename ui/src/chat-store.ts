import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { create } from 'zustand';
import type { ApiClient } from '@shared/lib/api/client';
import {
  appendChatDelta,
  chatRunnerPatch,
  chatSessionPatchRequest,
  createChatPatchQueue,
  createSendGuard,
  finalizeChatAssistant,
  hasChatTranscriptPrefix,
  isChatRevisionConflict,
  parseChatMutationSession,
  parseChatState,
  readChatReply,
  removePendingChatTurn,
  retryChatRevision,
  runnerAvailability,
  type ChatMessage,
  type ChatPatch,
  type ChatSession,
  type ChatState,
} from '@shared/features/chat/chat';
import type { Runner } from '@shared/lib/workspace';
import {
  ChatTranscriptChanged, checkChatRevision, coalesceChatProgress, defaultChatRunner, discardChangedReply,
  editFields, ownsChatAction, prepareChatTranscript, renderedSession, replyOutcome, replyRetryFailure, retryReplyPatch,
  retryableReply, staleChatRevision, type Transcript, type UnsavedReply,
} from './chat-decisions';
import { dismissToast, feedbackError, toastResult } from './feedback';
import { commitChatCache, createQueries, readChatCache, refreshChatCache, watchChatCache } from './queries';

const chatPath = '/g0litellama/v1/chat/sessions';
const jsonHeaders = { 'content-type': 'application/json' };
const emptyState: ChatState = { version: 1, activeSessionId: '', sessions: {} };

type ChatResponse = { actionId?: string; session?: unknown; chat?: unknown };
type ChatErrors = Record<string, string | undefined>;
type QueuedChatEdits = Record<string, { value: unknown; explicit: boolean }>;

interface ChatLocal {
  selectedId?: string;
  generatingSessionId: string;
  sessionBusy: boolean;
  edits: Record<string, ChatPatch>;
  transcripts: Record<string, Transcript>;
  unsaved: Record<string, UnsavedReply>;
  errors: Record<string, ChatErrors>;
}

const useChatLocal = create<ChatLocal>(() => ({
  generatingSessionId: '', sessionBusy: false, edits: {}, transcripts: {}, unsaved: {}, errors: {},
}));

const guard = createSendGuard();
let sequence = 0;
let mutationQueue: Promise<unknown> = Promise.resolve();
const patchQueue = createChatPatchQueue();

const actionIds = new Set<string>();
const pendingActions = new Set<Promise<unknown>>();
const progressErrors = new Set<string>();

export function isOwnChatAction(id: string): boolean | Promise<boolean> {
  return ownsChatAction(id, actionIds, pendingActions);
}

function chatMutation(api: ApiClient, path: string, method: string, body?: ChatPatch) {
  const request = api.request<ChatResponse>(path, {
    method,
    ...(body === undefined ? {} : { headers: jsonHeaders, body: JSON.stringify(body) }),
  }).then((response) => {
    if (response?.actionId) {
      actionIds.add(response.actionId);
      if (actionIds.size > 300) {
        const oldest = actionIds.values().next().value;
        if (oldest !== undefined) actionIds.delete(oldest);
      }
    }
    return response;
  });
  pendingActions.add(request);
  const settled = () => { pendingActions.delete(request); };
  void request.then(settled, settled);
  return request;
}

function enqueue<T>(work: () => Promise<T>): Promise<T> {
  const result = mutationQueue.then(work, work);
  mutationQueue = result.then(() => undefined, () => undefined);
  return result;
}

function setError(id: string, detail?: string, scope = 'message') {
  useChatLocal.setState((state) => {
    const errors = state.errors[id];
    if (errors?.[scope] === detail) return state;
    return { errors: { ...state.errors, [id]: { ...errors, [scope]: detail } } };
  });
}

function fail(id: string, error: unknown, fallback: string) {
  const detail = feedbackError(error, fallback);
  setError(id, detail);
  toastResult('Chat', fallback, { error: true, detail });
}

function forgetUnsavedReply(id: string) {
  const reply = useChatLocal.getState().unsaved[id];
  if (!reply) return;
  reply.stopWatching();
  useChatLocal.setState(({ unsaved, transcripts }) => {
    const { [id]: _reply, ...remaining } = unsaved;
    const { [id]: _transcript, ...otherTranscripts } = transcripts;
    return { unsaved: remaining, transcripts: otherTranscripts };
  });
}

function setTranscript(id: string, transcript?: Transcript) {
  useChatLocal.setState(({ transcripts }) => {
    const next = { ...transcripts };
    if (transcript) next[id] = transcript;
    else delete next[id];
    return { transcripts: next };
  });
}

function clearAcceptedEdits(id: string, patch: ChatPatch) {
  useChatLocal.setState(({ edits }) => {
    const remaining = Object.fromEntries(Object.entries(edits[id] ?? {}).filter(([field, value]) => !Object.hasOwn(patch, field) || !Object.is(value, patch[field])));
    const next = { ...edits };
    if (Object.keys(remaining).length) next[id] = remaining;
    else delete next[id];
    return { edits: next };
  });
}

function sessionPath(id: string) {
  return `${chatPath}/${encodeURIComponent(id)}`;
}

function requireMutationSession(response: unknown, id?: string) {
  const saved = parseChatMutationSession(response);
  if (!saved || (id !== undefined && saved.id !== id)) throw new Error('The core returned an invalid chat session.');
  return saved;
}

export function chatActions(client: QueryClient, api: ApiClient, baseOrigin: string) {
  const read = () => readChatCache(client);

  function cacheSession(incoming: ChatSession, action: 'save' | 'select' | 'create' = 'save') {
    commitChatCache(client, (current = emptyState) => {
      const existing = current.sessions[incoming.id];
      if (!existing && action !== 'create') return current;
      return {
        ...current,
        activeSessionId: action === 'save' ? current.activeSessionId : incoming.id,
        sessions: existing && existing.revision > incoming.revision
          ? current.sessions : { ...current.sessions, [incoming.id]: incoming },
      };
    });
  }

  async function refreshConflict() {
    await refreshChatCache(client, api);
    toastResult('Chat', 'refreshed after another client edited the session. Local edits were kept.');
  }

  async function writePatch(id: string, values: ChatPatch, revision: number, onSaved?: () => void) {
    const response = await chatMutation(api, sessionPath(id), 'PATCH', chatSessionPatchRequest(values, revision));
    const saved = requireMutationSession(response, id);
    if (progressErrors.delete(id)) dismissToast(`chat-progress-${id}`);
    onSaved?.();
    cacheSession(saved);
  }

  function patchSession(id: string, patch: ChatPatch | ((current: ChatSession) => ChatPatch | undefined), onSaved?: () => void) {
    return enqueue(() => retryChatRevision(async () => {
      const current = read().sessions[id];
      if (!current) throw new Error('This chat no longer exists.');
      const values = typeof patch === 'function' ? patch(current) : patch;
      if (!values) return;
      await writePatch(id, values, current.revision, onSaved);
    }, refreshConflict));
  }

  async function saveEdits(id: string, edits: QueuedChatEdits) {
    if (!read().sessions[id]) return;
    const entries = Object.entries(edits);
    const patch = Object.fromEntries(entries.map(([field, edit]) => [field, edit.value]));
    const fields = entries.filter(([, edit]) => edit.explicit).map(([field]) => field);
    const settings = fields.some((field) => field !== 'draft');
    try {
      await patchSession(id, patch);
      clearAcceptedEdits(id, patch);
      for (const field of fields) setError(id, undefined, field === 'draft' ? 'message' : field);
      if (settings) toastResult('Chat settings', 'saved.');
    } catch (error) {
      if (!read().sessions[id]) return;
      const detail = feedbackError(error, 'Could not save changes.');
      for (const field of fields) setError(id, detail, field === 'draft' ? 'message' : field);
      toastResult(settings ? 'Chat settings' : 'Chat', 'could not save changes.', { error: true, detail });
      throw error;
    }
  }

  function edit(id: string, patch: ChatPatch) {
    if (!read().sessions[id]) return;
    const fields = editFields(patch);
    for (const field of fields) setError(id, undefined, field === 'draft' ? 'message' : field);
    useChatLocal.setState(({ edits }) => ({ edits: { ...edits, [id]: { ...edits[id], ...patch } } }));
    const queued = Object.fromEntries(Object.entries(patch).map(([field, value]) => [field, { value, explicit: fields.includes(field) }]));
    patchQueue.schedule(id, queued, (values) => saveEdits(id, values as QueuedChatEdits));
  }

  async function assignDefaultRunner(id: string, runner: Runner) {
    try {
      await patchSession(id, (current) => defaultChatRunner(current, runner) && chatRunnerPatch(runner.id, runner.runtime));
    } catch (error) {
      if (!read().sessions[id]) return;
      const detail = feedbackError(error, 'Could not choose the Main runner.');
      setError(id, detail, 'runnerId');
      toastResult('Chat', 'could not choose the Main runner.', { error: true, detail });
    }
  }

  async function select(id: string) {
    if (!read().sessions[id] || useChatLocal.getState().selectedId === id) return;
    useChatLocal.setState({ selectedId: id });
    setError(id);
    try {
      await enqueue(async () => {
        const response = await chatMutation(api, `${sessionPath(id)}/select`, 'POST');
        const selected = requireMutationSession(response, id);
        cacheSession(selected, 'select');
        toastResult(selected.label, 'selected.');
      });
    } catch (error) {
      fail(id, error, 'could not select the chat.');
    }
  }

  async function createSession() {
    const local = useChatLocal.getState();
    if (local.sessionBusy) return;
    useChatLocal.setState({ sessionBusy: true });
    setError(local.selectedId ?? '');
    let id = local.selectedId ?? '';
    try {
      const created = await enqueue(async () => {
        const current = read();
        const selected = current.sessions[id];
        const response = await chatMutation(api, chatPath, 'POST', {
          label: `Chat ${Object.keys(current.sessions).length + 1}`,
          thinking: selected?.thinking ?? false,
        });
        const session = requireMutationSession(response);
        cacheSession(session, 'create');
        return session;
      });
      id = created.id;
      useChatLocal.setState({ selectedId: id });
      toastResult('Chat', 'created.');
    } catch (error) {
      fail(id, error, 'could not complete chat setup.');
    } finally {
      useChatLocal.setState({ sessionBusy: false });
    }
  }

  async function rename(id: string, label: string) {
    try {
      await patchSession(id, { label: label.trim() });
      toastResult('Chat', 'renamed.');
    } catch (error) {
      toastResult('Chat', 'could not be renamed.', { error: true, detail: feedbackError(error, 'Rename failed.') });
      throw error;
    }
  }

  async function prepareDestructiveChange(id: string) {
    await mutationQueue;
    await patchQueue.settle(id);
    const current = read().sessions[id];
    return useChatLocal.getState().generatingSessionId !== id ? current : undefined;
  }

  function destructiveChange(id: string, confirmedRevision: number, write: () => Promise<void>) {
    return enqueue(async () => {
      checkChatRevision(read().sessions[id], confirmedRevision, useChatLocal.getState().generatingSessionId === id);
      try {
        await write();
      } catch (error) {
        if (!isChatRevisionConflict(error)) throw error;
        await refreshChatCache(client, api).catch(() => undefined);
        throw new Error(staleChatRevision);
      }
    });
  }

  async function close(id: string, confirmedRevision: number) {
    try {
      await destructiveChange(id, confirmedRevision, async () => {
        const response = await chatMutation(api, sessionPath(id), 'DELETE', { expectedRevision: confirmedRevision });
        if (!response?.chat) throw new Error('The core returned an invalid chat list.');
        const saved = parseChatState(response.chat);
        forgetUnsavedReply(id);
        commitChatCache(client, (current) => {
          if (!current) return saved;
          const { [id]: _closed, ...sessions } = current.sessions;
          return {
            ...current,
            activeSessionId: current.activeSessionId === id ? saved.activeSessionId : current.activeSessionId,
            sessions,
          };
        });
        patchQueue.discard(id);
      });
      clearAcceptedEdits(id, useChatLocal.getState().edits[id] ?? {});
      setTranscript(id);
      setError(id);
      toastResult('Chat', 'closed.');
    } catch (error) {
      toastResult('Chat', 'could not be closed.', { error: true, detail: feedbackError(error, 'Close failed.') });
      throw error;
    }
  }

  async function clear(id: string, confirmedRevision: number) {
    try {
      await destructiveChange(id, confirmedRevision, () => writePatch(id, {
        messages: [], thinkingText: '', assistantIndex: -1, busy: false, status: 'idle',
      }, confirmedRevision, () => forgetUnsavedReply(id)));
      setTranscript(id);
      setError(id);
      toastResult('Transcript', 'cleared.');
    } catch (error) {
      toastResult('Transcript', 'could not be cleared.', { error: true, detail: feedbackError(error, 'Clear failed.') });
      throw error;
    }
  }

  function saveTranscript(id: string, history: readonly ChatMessage[], progressOnly = false) {
    return patchSession(id, (remote) => {
      const transcript = useChatLocal.getState().transcripts[id];
      const prepared = prepareChatTranscript(remote, transcript, history, progressOnly);
      if (!prepared) return;
      setTranscript(id, prepared.merged);
      return prepared.patch;
    });
  }

  function discardReplyIfChanged(id: string, current: ChatSession | undefined, base: ChatSession) {
    discardChangedReply(current, base, () => {
      forgetUnsavedReply(id);
      toastResult('Chat', 'discarded the unsaved reply because the server transcript changed.');
    });
  }

  function markUnsaved(id: string, base: ChatSession, recoverPrompt: string | undefined, cause: unknown) {
    const error = feedbackError(cause, 'The reply could not be saved.');
    const stopWatching = watchChatCache(client, (state) => discardReplyIfChanged(id, state.sessions[id], base));
    useChatLocal.setState(({ unsaved }) => ({ unsaved: { ...unsaved, [id]: { base, recoverPrompt, error, stopWatching } } }));
    discardReplyIfChanged(id, read().sessions[id], base);
  }

  async function retrySave(id: string) {
    const reply = retryableReply(useChatLocal.getState().unsaved[id]);
    if (!reply) return;
    useChatLocal.setState(({ unsaved }) => ({ unsaved: { ...unsaved, [id]: { ...reply, retrying: true } } }));
    try {
      await patchSession(id, (remote) => {
        const local = useChatLocal.getState();
        return retryReplyPatch(remote, local.transcripts[id], reply, local.unsaved[id]);
      }, () => {
        if (!useChatLocal.getState().unsaved[id]) return;
        forgetUnsavedReply(id);
        toastResult('Chat', 'reply saved.');
      });
    } catch (cause) {
      const result = replyRetryFailure(useChatLocal.getState().unsaved[id], cause);
      if (result === 'discard') discardReplyIfChanged(id, read().sessions[id], reply.base);
      if (result === 'keep') {
        const error = feedbackError(cause, 'The reply could not be saved.');
        useChatLocal.setState(({ unsaved }) => ({ unsaved: { ...unsaved, [id]: { ...reply, error } } }));
      }
    }
  }

  async function send(id: string, runner: Runner) {
    const local = useChatLocal.getState();
    if (local.unsaved[id]) return;
    const remote = read().sessions[id];
    const session = remote && renderedSession(remote, local);
    const prompt = session?.draft;
    if (!prompt?.trim() || runnerAvailability(session, [runner]).state !== 'ready') return;
    const controller = guard.begin(id);
    if (!controller) return;
    useChatLocal.setState({ generatingSessionId: id });
    setError(id);
    try {
      await patchQueue.flush(id);
      controller.signal.throwIfAborted();
      const before = read().sessions[id];
      if (!before) throw new Error('This chat no longer exists.');
      const original = renderedSession(before, useChatLocal.getState());
      const userId = `local-${Date.now()}-${++sequence}`;
      patchQueue.supersede(id, 'draft');
      setTranscript(id, {
        messages: [
          ...original.messages,
          { id: userId, role: 'user', content: prompt, status: 'final' },
          { id: `local-${Date.now()}-${++sequence}`, role: 'assistant', content: '', status: 'partial' },
        ],
        draft: '', thinkingText: '', busy: true, status: 'responding',
      });

      let started = false;
      let gotResponse = false;
      let failure: { cause: unknown } | undefined;
      let confirmedHistory: readonly ChatMessage[] = before.messages;
      try {
        await saveTranscript(id, confirmedHistory);
        started = true;
        clearAcceptedEdits(id, { draft: prompt });
        const accepted = read().sessions[id];
        const submitted = useChatLocal.getState().transcripts[id].messages;
        const userIndex = submitted.findIndex(({ id: messageId }) => messageId === userId);
        if (!accepted || userIndex < 0) throw new ChatTranscriptChanged();
        confirmedHistory = submitted.slice(0, userIndex + 1);
        if (!hasChatTranscriptPrefix(accepted.messages, confirmedHistory)) throw new ChatTranscriptChanged();
        const stopWatching = watchChatCache(client, (state) => {
          const latest = state.sessions[id];
          if (!latest || !hasChatTranscriptPrefix(latest.messages, confirmedHistory)) controller.abort(new ChatTranscriptChanged());
        });
        const progress = coalesceChatProgress(async () => {
          if (controller.signal.aborted) return;
          try {
            await saveTranscript(id, confirmedHistory, true);
          } catch (error) {
            if (error instanceof ChatTranscriptChanged) controller.abort(error);
            else {
              progressErrors.add(id);
              toastResult('Chat', 'could not save streaming progress.', {
                error: true, detail: feedbackError(error, 'Streaming progress could not be saved.'), id: `chat-progress-${id}`,
              });
            }
          }
        });
        try {
          controller.signal.throwIfAborted();
          await readChatReply(api, baseOrigin, renderedSession(accepted, useChatLocal.getState()), runner, controller.signal, {
            onPaint(content, reasoning) {
              gotResponse ||= content !== '' || reasoning !== '';
              const current = useChatLocal.getState().transcripts[id];
              if (current) setTranscript(id, { ...current, ...appendChatDelta({ ...accepted, ...current }, content, reasoning) });
            },
            onPersist() {
              void progress.request();
            },
          });
        } finally {
          progress.stop();
          stopWatching();
        }
      } catch (error) {
        failure = { cause: error };
      }

      const { status: outcome, recoverPrompt } = replyOutcome(controller.signal, started, gotResponse, prompt, failure);
      const detail = outcome === 'final' ? '' : outcome === 'interrupted' ? 'Generation aborted.' :
        feedbackError(failure?.cause, 'Generation failed.');
      const transcript = useChatLocal.getState().transcripts[id];
      if (recoverPrompt !== undefined) {
        setTranscript(id, {
          ...transcript,
          messages: removePendingChatTurn(transcript.messages, recoverPrompt),
          draft: recoverPrompt,
          thinkingText: original.thinkingText,
          busy: false,
          status: 'idle',
        });
      } else {
        setTranscript(id, { ...transcript, ...finalizeChatAssistant({ ...original, ...transcript }, outcome, detail) });
      }
      let finalBase: ChatSession | undefined;
      try {
        await patchSession(id, (current) => {
          finalBase ??= current;
          const local = useChatLocal.getState().transcripts[id];
          return prepareChatTranscript(current, local, confirmedHistory, false, recoverPrompt, finalBase)?.patch;
        });
      } catch (error) {
        if (!finalBase || error instanceof ChatTranscriptChanged) throw error;
        markUnsaved(id, finalBase, recoverPrompt, error);
        return;
      }
      setTranscript(id);
      if (outcome === 'error') {
        setError(id, detail);
        toastResult('Chat', 'reply failed.', { error: true, detail });
      } else {
        setError(id);
        toastResult('Chat', outcome === 'interrupted' ? 'reply interrupted.' : 'reply completed.');
      }
    } catch (error) {
      if (error instanceof ChatTranscriptChanged) {
        setTranscript(id);
        fail(id, error, 'reply stopped after the transcript changed.');
      } else if (controller.signal.aborted && !useChatLocal.getState().transcripts[id]) toastResult('Chat', 'reply interrupted.');
      else fail(id, error, 'could not save the reply.');
    } finally {
      guard.release(controller);
      useChatLocal.setState({ generatingSessionId: '' });
    }
  }

  function abort(id: string) {
    if (useChatLocal.getState().generatingSessionId === id) guard.abort();
  }

  return { select, create: createSession, rename, prepareDestructiveChange, close, clear, edit, assignDefaultRunner, send, abort, retrySave };
}

export function useChat(api: ApiClient, baseOrigin: string) {
  const client = useQueryClient();
  const query = useQuery(createQueries(api).chatSessions);
  const local = useChatLocal();
  const sessions = Object.values(query.data?.sessions ?? {}).map((session) => renderedSession(session, local)).sort((left, right) =>
    (right.updatedAt ?? right.createdAt ?? right.id).localeCompare(left.updatedAt ?? left.createdAt ?? left.id));
  const availableId = local.selectedId ?? query.data?.activeSessionId;
  const selectedId = sessions.some(({ id }) => id === availableId) ? (availableId ?? '') : (sessions[0]?.id ?? '');
  useEffect(() => {
    if (selectedId && local.selectedId !== selectedId && useChatLocal.getState().selectedId === local.selectedId) {
      useChatLocal.setState({ selectedId });
    }
  }, [selectedId, local.selectedId]);
  return {
    sessions, session: sessions.find(({ id }) => id === selectedId), selectedId,
    generatingSessionId: local.generatingSessionId, sessionBusy: local.sessionBusy,
    loading: query.isPending,
    loadError: query.error ? feedbackError(query.error, 'Chat sessions could not be loaded.') : undefined,
    error: local.errors[selectedId]?.message,
    settingsErrors: local.errors[selectedId],
    dismissSettingsError: (field: string) => setError(selectedId, undefined, field),
    unsavedReply: local.unsaved[selectedId],
    retry: () => { void query.refetch(); },
    ...chatActions(client, api, baseOrigin),
  };
}
