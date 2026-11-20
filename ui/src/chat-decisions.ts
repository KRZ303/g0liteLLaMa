import {
  applyChatPatch, chatRunnerEligible, chatTranscriptPatch, hasChatTranscriptPrefix, isChatRunnerRecoveryError,
  mergeChatMessages, removePendingChatTurn, type ChatMessage, type ChatPatch, type ChatSession,
} from '@shared/features/chat/chat';
import { runnerUsable } from '@shared/features/runners/runners';
import type { Runner } from '@shared/lib/workspace';

export type Transcript = Pick<ChatSession, 'messages' | 'draft' | 'thinkingText' | 'busy' | 'status'>;

export interface UnsavedReply {
  base: ChatSession;
  recoverPrompt?: string;
  error: string;
  stopWatching: () => void;
  retrying?: boolean;
}

export class ChatTranscriptChanged extends Error {
  constructor() {
    super('Another client changed this transcript. The reply stopped.');
  }
}

export const staleChatRevision = 'The chat changed. Cancel and review the chat before confirming again.';

export function checkChatRevision(session: ChatSession | undefined, revision: number, generating: boolean) {
  if (generating) throw new Error('Wait for the reply to finish.');
  if (!session) throw new Error('This chat no longer exists.');
  if (session.revision !== revision) throw new Error(staleChatRevision);
}

export function ownsChatAction(id: string, actionIds: ReadonlySet<string>, pending: ReadonlySet<Promise<unknown>>) {
  if (actionIds.has(id)) return true;
  if (!pending.size) return false;
  // A committed event can arrive before its mutation response supplies the ID.
  return Promise.allSettled([...pending]).then(() => actionIds.has(id));
}

export function replyOutcome(signal: AbortSignal, started: boolean, gotResponse: boolean, prompt: string,
  failure?: { cause: unknown }) {
  if (failure?.cause instanceof ChatTranscriptChanged) throw failure.cause;
  if (signal.reason instanceof ChatTranscriptChanged) throw signal.reason;
  if (!failure) return { status: 'final', recoverPrompt: undefined } as const;
  return {
    status: signal.aborted ? 'interrupted' : 'error',
    recoverPrompt: !started || (!gotResponse && isChatRunnerRecoveryError(failure.cause)) ? prompt : undefined,
  } as const;
}

export function sameChatTranscript(current: ChatSession | undefined, base: ChatSession) {
  return current !== undefined && current.messages.length === base.messages.length &&
    hasChatTranscriptPrefix(current.messages, base.messages) && current.thinkingText === base.thinkingText &&
    current.busy === base.busy && current.status === base.status;
}

export function renderedSession(session: ChatSession, local: {
  unsaved: Record<string, UnsavedReply>;
  transcripts: Record<string, Transcript>;
  edits: Record<string, ChatPatch>;
}): ChatSession {
  const unsaved = local.unsaved[session.id];
  const transcript = !unsaved || sameChatTranscript(session, unsaved.base) ? local.transcripts[session.id] : undefined;
  const edits = local.edits[session.id];
  if (!transcript && !edits) return session;
  const newerDraft = unsaved && session.draft !== unsaved.base.draft ? { draft: session.draft } : undefined;
  return applyChatPatch(session, { ...transcript, ...newerDraft, ...edits });
}

export function editFields(patch: ChatPatch) {
  return Object.keys(patch).filter((field) => field !== 'targetRole' &&
    (field !== 'reasoningEffort' || !Object.hasOwn(patch, 'runnerId')) &&
    (field !== 'thinking' || !Object.hasOwn(patch, 'reasoningEffort')));
}

export function discardChangedReply(current: ChatSession | undefined, base: ChatSession, discard: () => void) {
  if (!sameChatTranscript(current, base)) discard();
}

export function retryableReply(reply: UnsavedReply | undefined) {
  if (reply && !reply.retrying) return reply;
}

export function retryReplyPatch(remote: ChatSession, transcript: Transcript | undefined, reply: UnsavedReply, current?: UnsavedReply) {
  if (current?.base !== reply.base) return;
  return prepareChatTranscript(remote, transcript, reply.base.messages, false, reply.recoverPrompt, reply.base)?.patch;
}

export function replyRetryFailure(reply: UnsavedReply | undefined, cause: unknown) {
  if (!reply) return 'ignore';
  return cause instanceof ChatTranscriptChanged ? 'discard' : 'keep';
}

export function prepareChatTranscript(remote: ChatSession, transcript: Transcript | undefined,
  history: readonly ChatMessage[], progressOnly: boolean, recoverPrompt?: string, base?: ChatSession) {
  if (!transcript || (progressOnly && !transcript.busy)) return;
  if (!hasChatTranscriptPrefix(remote.messages, history) || (base && !sameChatTranscript(remote, base))) {
    throw new ChatTranscriptChanged();
  }
  const messages = mergeChatMessages(remote.messages, transcript.messages);
  const merged = {
    ...transcript,
    messages: recoverPrompt === undefined ? messages : removePendingChatTurn(messages, recoverPrompt),
    draft: base && remote.draft !== base.draft ? remote.draft : transcript.draft,
  };
  return { merged, patch: chatTranscriptPatch({ ...remote, ...merged }, merged.busy) };
}

export function coalesceChatProgress(save: () => Promise<void>) {
  let pending = false;
  let requested = false;
  return {
    async request() {
      requested = true;
      if (pending) return;
      pending = true;
      try {
        while (requested) {
          requested = false;
          await save();
        }
      } finally {
        pending = false;
      }
    },
    stop() { requested = false; },
  };
}

export function mainChatRunner(runners: readonly Runner[], route: string | undefined) {
  return runners.find((runner) => runner.id === route && chatRunnerEligible(runner) && runnerUsable(runner));
}

export function defaultChatRunner(session: ChatSession | undefined, runner: Runner | undefined) {
  return session?.runnerId === '' && session.targetRole === 'main' ? runner : undefined;
}
