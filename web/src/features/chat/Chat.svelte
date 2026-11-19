<script lang="ts">
  import { MessageSquarePlus, Pencil, Send, Square, Trash2 } from '@lucide/svelte';
  import { onDestroy, onMount, tick } from 'svelte';
  import {
    ApiError,
    streamLines,
    streamingFetch,
    type ApiClient,
  } from '../../lib/api';
  import type { WorkspaceSnapshot } from '../../lib/workspace';
  import {
    MAX_CHAT_MESSAGES,
    buildChatCompletionRequest,
    chatRunnerEligible,
    createSendGuard,
    createStreamBatcher,
    mergeChatMessages,
    parseChatCompletion,
    parseChatSession,
    parseChatState,
    parseOpenAIStreamLine,
    removePendingChatTurn,
    runnerAvailability,
    type ChatMessage,
    type ChatSession,
    type ChatState,
    type StreamBatcher,
  } from './chat';

  type ActivityTone = 'neutral' | 'success' | 'warning' | 'danger';
  type NavigationPath = '/runners' | '/launch' | '/resources' | '/system';

  export let api: ApiClient | undefined;
  export let baseOrigin: string;
  export let snapshot: WorkspaceSnapshot | undefined;
  export let onActivity: (message: string, tone: ActivityTone) => void;
  export let onAnnounce: (message: string) => void;
  export let onNavigate: (path: NavigationPath) => void;
  export let onStartRunner: (id: string) => Promise<void> | void;

  let state: ChatState = { version: 1, activeSessionId: '', sessions: {} };
  let selectedID = '';
  let loading = true;
  let loadError = '';
  let requestError = '';
  let sessionBusy = false;
  let renameID = '';
  let renameLabel = '';
  let closeID = '';
  let renameDialog: HTMLDialogElement | undefined;
  let closeDialog: HTMLDialogElement | undefined;
  let renameInput: HTMLInputElement | undefined;
  let closeCancel: HTMLButtonElement | undefined;
  let dialogTrigger: HTMLElement | undefined;
  const sendGuard = createSendGuard();
  let activeRequestSessionID = '';
  let messageSequence = 0;
  // Local turns get an id so removing a failed pending turn cannot re-key the
  // rest of the transcript. Server messages fall back to a composite key.
  const nextMessageID = () => `local-${(messageSequence += 1)}`;
  const messageKey = (message: ChatMessage, index: number): string =>
    message.id ?? `${message.role}-${message.status ?? 'final'}-${message.content.slice(0, 24)}-${index}`;
  // Reactive mirror of sendGuard.current() for composer, Clear, and Abort rendering.
  let requestController: AbortController | undefined;
  let transcript: HTMLDivElement | undefined;
  let transcriptPinned = true;
  let runnerSelect: HTMLSelectElement | undefined;
  let pendingPatches: Record<string, Record<string, unknown>> = {};
  let patchTimers: Record<string, ReturnType<typeof setTimeout>> = {};
  let patchRetries: Record<string, boolean> = {};
  let dirtyDrafts: Record<string, boolean> = {};
  let localDrafts: Record<string, string> = {};
	let numericDrafts: Record<string, string> = {};
	let numericErrors: Record<string, string> = {};
  let mutationQueue: Promise<void> = Promise.resolve();
  let loadSequence = 0;

  $: sessions = Object.values(state.sessions).sort((left, right) =>
    (left.updatedAt ?? left.createdAt ?? left.id).localeCompare(right.updatedAt ?? right.createdAt ?? right.id)).reverse();
  $: selected = state.sessions[selectedID];
  $: availability = runnerAvailability(selected, snapshot?.runners ?? []);
	$: selectedRuntime = availability.runner?.runtime.toLowerCase() ?? '';
  $: visibleMessages = selected?.messages.slice(-MAX_CHAT_MESSAGES) ?? [];
  $: reasoningMessageIndex = latestAssistantIndex(visibleMessages);
  $: defaultRunnerID = defaultMainRunnerID(selected, snapshot);
  $: {
    if (defaultRunnerID !== '') updateSetting('runnerId', defaultRunnerID);
  }

  onMount(() => {
    void refreshFromServer().catch(() => undefined);
  });

  onDestroy(() => {
    sendGuard.abort();
    for (const timer of Object.values(patchTimers)) clearTimeout(timer);
  });

  export async function refreshFromServer(): Promise<void> {
    if (api === undefined) return;
    const sequence = ++loadSequence;
    try {
      const incoming = parseChatState(await api.request('/g0litellama/v1/chat/sessions'));
      if (sequence !== loadSequence) return;
      for (const [id, session] of Object.entries(incoming.sessions)) {
        const local = state.sessions[id];
        const pending = pendingPatches[id];
        if (local !== undefined && activeRequestSessionID === id) {
          session.messages = mergeChatMessages(session.messages, local.messages);
          if (local.thinkingText.length > session.thinkingText.length) session.thinkingText = local.thinkingText;
          session.busy = true;
          session.status = local.status;
        }
        if (pending !== undefined) applyPatchLocally(session, pending);
        if (dirtyDrafts[id]) session.draft = localDrafts[id] ?? local?.draft ?? session.draft;
      }
      state = incoming;
      selectedID = incoming.activeSessionId || selectedID;
      if (!(selectedID in incoming.sessions)) selectedID = Object.keys(incoming.sessions)[0] ?? '';
      loadError = '';
    } catch (error) {
      loadError = errorMessage(error, 'Chat sessions could not be loaded.');
      throw error;
    } finally {
      if (sequence === loadSequence) loading = false;
    }
  }

  async function createSession(): Promise<void> {
    if (api === undefined || sessionBusy) return;
    sessionBusy = true;
    try {
      const response = await api.request<unknown>('/g0litellama/v1/chat/sessions', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ label: `Chat ${sessions.length + 1}`, thinking: selected?.thinking ?? false }),
      });
      const created = responseSession(response);
      if (created !== undefined) {
        state = { ...state, activeSessionId: created.id, sessions: { ...state.sessions, [created.id]: created } };
        selectedID = created.id;
      } else {
        await refreshFromServer();
      }
      onActivity('Created a chat session.', 'success');
      onAnnounce('Chat session created.');
    } catch (error) {
      requestError = errorMessage(error, 'Session creation failed.');
      onActivity(requestError, 'danger');
    } finally {
      sessionBusy = false;
    }
  }

  function defaultMainRunnerID(session: ChatSession | undefined, current: WorkspaceSnapshot | undefined): string {
    if (session === undefined || session.runnerId !== '' || session.targetRole !== 'main' || current === undefined) return '';
    const runnerID = current.routes.main;
    if (runnerID === undefined || runnerAvailability({ ...session, runnerId: runnerID }, current.runners).state !== 'ready') return '';
    return runnerID;
  }

  async function selectSession(id: string): Promise<void> {
    if (api === undefined || id === selectedID) return;
    const session = state.sessions[id];
    if (session === undefined) return;
    selectedID = id;
    requestError = '';
    await tick();
    scrollTranscript(true);
    try {
      await enqueueMutation(async () => {
        await api!.request(`/g0litellama/v1/chat/sessions/${encodeURIComponent(id)}/select`, {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          body: JSON.stringify({ expectedRevision: state.sessions[id]?.revision ?? session.revision }),
        });
      });
      state = { ...state, activeSessionId: id };
    } catch (error) {
      if (isRevisionConflict(error)) await handleRevisionConflict();
      else requestError = errorMessage(error, 'Session selection failed.');
    }
  }

  async function beginRename(session: ChatSession, trigger: HTMLElement): Promise<void> {
    renameID = session.id;
    renameLabel = session.label;
    dialogTrigger = trigger;
    await tick();
    renameDialog?.showModal();
    renameInput?.focus();
  }

  async function dismissRename(): Promise<void> {
    if (renameDialog?.open) renameDialog.close();
    renameID = '';
    renameLabel = '';
    await tick();
    dialogTrigger?.focus();
  }

  async function beginClose(id: string, trigger: HTMLElement): Promise<void> {
    closeID = id;
    dialogTrigger = trigger;
    await tick();
    closeDialog?.showModal();
    closeCancel?.focus();
  }

  async function dismissClose(): Promise<void> {
    if (closeDialog?.open) closeDialog.close();
    closeID = '';
    await tick();
    dialogTrigger?.focus();
  }

  async function renameSession(): Promise<void> {
    const label = renameLabel.trim();
    if (renameID === '' || label === '') return;
    try {
      await patchSession(renameID, { label });
      await dismissRename();
      onAnnounce(`Chat renamed to ${label}.`);
    } catch (error) {
      requestError = errorMessage(error, 'Rename failed.');
    }
  }

  async function closeSession(): Promise<void> {
    if (api === undefined || closeID === '') return;
    const id = closeID;
    await dismissClose();
    try {
      await flushPendingPatch(id);
      const revision = state.sessions[id]?.revision ?? 0;
      await enqueueMutation(async () => {
        await api!.request(`/g0litellama/v1/chat/sessions/${encodeURIComponent(id)}`, {
          method: 'DELETE',
          headers: { 'content-type': 'application/json' },
          body: JSON.stringify({ expectedRevision: revision }),
        });
      });
      delete dirtyDrafts[id];
      const { [id]: _localDraft, ...remainingLocalDrafts } = localDrafts;
      localDrafts = remainingLocalDrafts;
      const { [`${id}:topK`]: _topK, [`${id}:seed`]: _seed, ...remainingNumericDrafts } = numericDrafts;
      numericDrafts = remainingNumericDrafts;
      const { [`${id}:topK`]: _topKError, [`${id}:seed`]: _seedError, ...remainingNumericErrors } = numericErrors;
      numericErrors = remainingNumericErrors;
      await refreshFromServer();
      onActivity(`Closed chat ${id}.`, 'warning');
      onAnnounce('Chat session closed.');
    } catch (error) {
      if (isRevisionConflict(error)) await handleRevisionConflict();
      else requestError = errorMessage(error, 'Close failed.');
    }
  }

  function updateDraft(value: string): void {
    if (selected === undefined) return;
    updateSession(selected.id, { draft: value });
    dirtyDrafts = { ...dirtyDrafts, [selected.id]: true };
    localDrafts = { ...localDrafts, [selected.id]: value };
    schedulePatch(selected.id, { draft: value });
  }

  function updateSetting(field: string, value: unknown): void {
    if (selected === undefined) return;
    updateSession(selected.id, { [field]: value });
    schedulePatch(selected.id, { [field]: value });
  }

	function updateRunner(runnerID: string): void {
		if (selected === undefined) return;
		const runner = snapshot?.runners.find((candidate) => candidate.id === runnerID);
		if (runnerID !== '' && (runner === undefined || !chatRunnerEligible(runner))) return;
		if (runnerID === '' && selected.targetRole !== 'main') return;
		const patch = {
			runnerId: runnerID,
			...(runnerID !== '' ? { targetRole: 'main' } : {}),
			...(runner?.runtime.toLowerCase() === 'llamacpp' ? { reasoningEffort: '' } : {}),
		};
		updateSession(selected.id, patch);
		schedulePatch(selected.id, patch);
	}

	function updateReasoningEffort(value: string): void {
		if (selected === undefined) return;
		const patch = {
			reasoningEffort: value,
			...(value === '' ? {} : { thinking: value !== 'none' }),
		};
		updateSession(selected.id, patch);
		schedulePatch(selected.id, patch);
	}

  function schedulePatch(id: string, patch: Record<string, unknown>): void {
    pendingPatches = { ...pendingPatches, [id]: { ...pendingPatches[id], ...patch } };
    if (patchTimers[id] !== undefined) clearTimeout(patchTimers[id]);
    patchTimers = {
      ...patchTimers,
      [id]: setTimeout(() => void flushPendingPatch(id), 300),
    };
  }

  async function flushPendingPatch(id: string): Promise<void> {
    const patch = pendingPatches[id];
    if (patch === undefined) return;
    const { [id]: _pending, ...remainingPatches } = pendingPatches;
    pendingPatches = remainingPatches;
    if (patchTimers[id] !== undefined) clearTimeout(patchTimers[id]);
    const { [id]: _timer, ...remainingTimers } = patchTimers;
    patchTimers = remainingTimers;
    try {
      await patchSession(id, patch);
      if (patchRetries[id]) {
        const { [id]: _retry, ...remainingRetries } = patchRetries;
        patchRetries = remainingRetries;
      }
      if ('draft' in patch && state.sessions[id]?.draft === patch.draft) {
        const { [id]: _dirty, ...remainingDirty } = dirtyDrafts;
        dirtyDrafts = remainingDirty;
        const { [id]: _localDraft, ...remainingLocalDrafts } = localDrafts;
        localDrafts = remainingLocalDrafts;
      }
    } catch (error) {
      requestError = errorMessage(error, 'Session settings could not be saved.');
      // A failed patch must not silently diverge from the server. Re-queue it
      // once with a short delay unless a newer patch already replaced it.
      if (pendingPatches[id] === undefined && patchRetries[id] !== true) {
        patchRetries = { ...patchRetries, [id]: true };
        pendingPatches = { ...pendingPatches, [id]: patch };
        patchTimers = {
          ...patchTimers,
          [id]: setTimeout(() => void flushPendingPatch(id), 1000),
        };
      }
    }
  }

  async function patchSession(
    id: string,
    originalPatch: Record<string, unknown>,
    rebuildPatch?: (session: ChatSession) => Record<string, unknown>,
  ): Promise<ChatSession | undefined> {
    if (api === undefined) return undefined;
    return enqueueMutation(async () => {
      let patch = originalPatch;
      for (let attempt = 0; attempt < 2; attempt += 1) {
        const session = state.sessions[id];
        if (session === undefined) return undefined;
        if (rebuildPatch !== undefined) {
          patch = rebuildPatch(session);
          updateSession(id, patch);
        }
        try {
          const response = await api!.request<unknown>(`/g0litellama/v1/chat/sessions/${encodeURIComponent(id)}`, {
            method: 'PATCH',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify({ expectedRevision: session.revision, ...patch }),
          });
          const saved = responseSession(response);
          if (saved !== undefined) applyServerSession(saved);
          return saved;
        } catch (error) {
          if (!isRevisionConflict(error) || attempt > 0) throw error;
          await handleRevisionConflict();
          if (rebuildPatch === undefined) patch = rebasePatch(id, patch);
        }
      }
      return undefined;
    });
  }

  async function sendMessage(): Promise<void> {
    if (api === undefined || selected === undefined || requestController !== undefined) return;
    const id = selected.id;
    const prompt = selected.draft;
    requestError = '';
    if (prompt.trim() === '') {
      requestError = 'Enter a message before sending.';
      return;
    }
    if (availability.state !== 'ready' || availability.runner === undefined) {
      requestError = availability.detail;
      onAnnounce(`Cannot send: ${availability.detail}`);
      return;
    }
    const runner = availability.runner;
    // Take the send slot synchronously, before the first await, so a second
    // Enter in the same task cannot start a duplicate completion.
    const controller = sendGuard.begin(id);
    if (controller === undefined) return;
    requestController = controller;
    activeRequestSessionID = id;
    let originalThinking = '';
    let gotResponse = false;
    let batcher: StreamBatcher | undefined;
    let batcherFinished = false;
    let terminalizing = false;
    const finishBatcher = () => {
      if (batcher === undefined || batcherFinished) return;
      batcherFinished = true;
      batcher.finish();
    };
    try {
      await flushPendingPatch(id);
      const before = state.sessions[id];
      if (before === undefined) return;
      originalThinking = before.thinkingText;
      const messages: ChatMessage[] = [
        ...before.messages,
        { id: nextMessageID(), role: 'user', content: prompt, status: 'final' },
        { id: nextMessageID(), role: 'assistant', content: '', status: 'partial' },
      ];
      updateSession(id, {
        messages,
        draft: '',
        thinkingText: '',
        busy: true,
        status: 'responding',
      });
      const { [id]: _dirty, ...remainingDirty } = dirtyDrafts;
      dirtyDrafts = remainingDirty;
      const { [id]: _localDraft, ...remainingLocalDrafts } = localDrafts;
      localDrafts = remainingLocalDrafts;
      await patchSession(id, streamPatch(id));
      const current = state.sessions[id];
      if (current === undefined) return;
      const path = `/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/chat/completions`;
      const body = JSON.stringify(buildChatCompletionRequest(current, runner));
      if (current.stream) {
        batcher = createStreamBatcher({
          onPaint: (content, reasoning) => {
            gotResponse ||= content !== '' || reasoning !== '';
            appendStreamDelta(id, content, reasoning);
          },
          onPersist: () => {
            if (terminalizing) return;
            void patchSession(id, streamPatch(id)).catch((error) => {
              requestError = errorMessage(error, 'Streaming progress could not be saved.');
            });
          },
        });
        const chunks = streamingFetch({
          baseOrigin,
          path,
          signal: controller.signal,
          init: { method: 'POST', headers: { 'content-type': 'application/json' }, body },
        });
        let sawDone = false;
        for await (const line of streamLines(chunks)) {
          const delta = parseOpenAIStreamLine(line);
          if (delta === undefined) continue;
          if (delta.done) {
            sawDone = true;
            break;
          }
          batcher.push(delta);
        }
        terminalizing = true;
        finishBatcher();
        if (!sawDone) throw new Error('Chat stream ended before [DONE]; partial output was retained.');
      } else {
        const delta = parseChatCompletion(await api.request(path, {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          body,
          signal: controller.signal,
        }));
        gotResponse = true;
        appendStreamDelta(id, delta.content, delta.reasoning);
      }
      finalizeAssistant(id, 'final');
      await patchSession(id, finalPatch(id));
      onActivity(`Chat response completed on ${runner.id}.`, 'success');
      onAnnounce('Assistant response completed.');
    } catch (error) {
      terminalizing = true;
      finishBatcher();
      if (!gotResponse && isRunnerRecoveryError(error)) {
        const current = state.sessions[id];
        const recoveryPatch = (session: ChatSession): Record<string, unknown> => ({
          messages: removePendingChatTurn(session.messages, prompt),
          draft: prompt,
          thinkingText: session.thinkingText || originalThinking,
          busy: false,
          status: 'idle',
          assistantIndex: -1,
        });
        activeRequestSessionID = '';
        dirtyDrafts = { ...dirtyDrafts, [id]: true };
        localDrafts = { ...localDrafts, [id]: prompt };
        if (current !== undefined) {
          const patch = recoveryPatch(current);
          updateSession(id, patch);
          await patchSession(id, patch, recoveryPatch);
        }
      } else {
        const aborted = error instanceof DOMException && error.name === 'AbortError';
        finalizeAssistant(id, aborted ? 'interrupted' : 'error', aborted ? 'Generation aborted.' : errorMessage(error, 'Generation failed.'));
        await patchSession(id, finalPatch(id));
      }
      requestError = error instanceof DOMException && error.name === 'AbortError'
        ? 'Generation aborted; partial output is marked interrupted.'
        : errorMessage(error, 'Generation failed.');
      onActivity(requestError, error instanceof DOMException && error.name === 'AbortError' ? 'warning' : 'danger');
      onAnnounce(requestError);
    } finally {
      batcher?.cancel();
      // Runs on success, error, abort, and the early return above, so the slot
      // always frees. A superseded send releases nothing.
      const superseded = sendGuard.current() !== controller;
      sendGuard.release(controller);
      requestController = sendGuard.current();
      if (!superseded) activeRequestSessionID = '';
    }
  }

  function abortMessage(): void {
    sendGuard.abort();
  }

  async function clearTranscript(): Promise<void> {
    if (api === undefined || selected === undefined || requestController !== undefined) return;
    if (selected.messages.length === 0) return;
    const id = selected.id;
    requestError = '';
    try {
      await flushPendingPatch(id);
      await patchSession(id, { messages: [], thinkingText: '', assistantIndex: -1, status: 'idle' });
      onActivity('Cleared chat transcript.', 'warning');
      onAnnounce('Chat transcript cleared.');
    } catch (error) {
      if (isRevisionConflict(error)) await handleRevisionConflict();
      else requestError = errorMessage(error, 'Clear failed.');
    }
  }

  function appendStreamDelta(id: string, content: string, reasoning: string): void {
    const session = state.sessions[id];
    if (session === undefined) return;
    const messages = [...session.messages];
    const index = findStreamingAssistant(messages);
    if (index >= 0) messages[index] = { ...messages[index], content: messages[index].content + content, status: 'partial' };
    updateSession(id, { messages, thinkingText: session.thinkingText + reasoning });
    void tick().then(() => scrollTranscript(false));
  }

  function finalizeAssistant(id: string, status: 'final' | 'interrupted' | 'error', fallback = ''): void {
    const session = state.sessions[id];
    if (session === undefined) return;
    const messages = [...session.messages];
    const index = findStreamingAssistant(messages);
    if (index >= 0) {
      messages[index] = {
        ...messages[index],
        content: messages[index].content || fallback,
        status,
      };
    }
    updateSession(id, { messages, busy: false, status: 'idle' });
  }

  function streamPatch(id: string): Record<string, unknown> {
    const session = state.sessions[id];
    return session === undefined ? {} : {
      messages: session.messages,
      draft: session.draft,
      thinkingText: session.thinkingText,
      busy: true,
      status: 'responding',
      assistantIndex: findStreamingAssistant(session.messages),
    };
  }

  function finalPatch(id: string): Record<string, unknown> {
    const session = state.sessions[id];
    return session === undefined ? {} : {
      messages: session.messages,
      draft: session.draft,
      thinkingText: session.thinkingText,
      busy: false,
      status: 'idle',
      assistantIndex: -1,
    };
  }

  function updateSession(id: string, patch: Record<string, unknown>): void {
    const session = state.sessions[id];
    if (session === undefined) return;
    const next = { ...session };
    applyPatchLocally(next, patch);
    state = { ...state, sessions: { ...state.sessions, [id]: next } };
  }

  function applyServerSession(incoming: ChatSession): void {
    const local = state.sessions[incoming.id];
    if (local !== undefined && activeRequestSessionID === incoming.id) {
      incoming.messages = mergeChatMessages(incoming.messages, local.messages);
      if (local.thinkingText.length > incoming.thinkingText.length) incoming.thinkingText = local.thinkingText;
    }
    if (dirtyDrafts[incoming.id]) incoming.draft = localDrafts[incoming.id] ?? local?.draft ?? incoming.draft;
    state = { ...state, sessions: { ...state.sessions, [incoming.id]: incoming } };
  }

  function applyPatchLocally(session: ChatSession, patch: Record<string, unknown>): void {
    for (const [field, value] of Object.entries(patch)) {
	  if (field === 'temperature' || field === 'topP') session[field] = typeof value === 'number' ? value : undefined;
	  else if (field === 'topK' || field === 'seed' || field === 'maxTokens') session[field] = typeof value === 'number' ? value : undefined;
      else if (field === 'messages' && Array.isArray(value)) session.messages = value as ChatMessage[];
      else if (field in session) Object.assign(session, { [field]: value });
    }
  }

  function rebasePatch(id: string, patch: Record<string, unknown>): Record<string, unknown> {
    const current = state.sessions[id];
    if (current === undefined) return patch;
    return {
      ...patch,
      ...('messages' in patch ? { messages: current.messages } : {}),
      ...('draft' in patch ? { draft: current.draft } : {}),
      ...('thinkingText' in patch ? { thinkingText: current.thinkingText } : {}),
    };
  }

  async function handleRevisionConflict(): Promise<void> {
    onActivity('Chat changed in another client; refreshed and preserved local draft work.', 'warning');
    onAnnounce('Chat changed elsewhere. Local draft work was preserved.');
    await refreshFromServer();
  }

  function enqueueMutation<T>(work: () => Promise<T>): Promise<T> {
    const current = mutationQueue.then(work, work);
    mutationQueue = current.then(() => undefined, () => undefined);
    return current;
  }

  function responseSession(value: unknown): ChatSession | undefined {
    return parseChatSession(value) ?? parseChatSession(asRecord(value)?.session);
  }

  function isRevisionConflict(error: unknown): boolean {
    return error instanceof ApiError && error.status === 409 && (error.code === 'revision_conflict' || error.code === 'chat_revision_conflict');
  }

  function isRunnerRecoveryError(error: unknown): boolean {
    return error instanceof ApiError && (error.code === 'runner_not_found' || error.status === 404 || error.status === 503);
  }

  function errorMessage(error: unknown, fallback: string): string {
    return error instanceof Error && error.message.trim() !== '' ? error.message : fallback;
  }

  function findStreamingAssistant(messages: readonly ChatMessage[]): number {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      const message = messages[index];
      if (message.role === 'assistant' && message.status === 'partial') return index;
    }
    return -1;
  }

  function latestAssistantIndex(messages: readonly ChatMessage[]): number {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      if (messages[index].role === 'assistant') return index;
    }
    return -1;
  }

  function asRecord(value: unknown): Record<string, unknown> | undefined {
    return typeof value === 'object' && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
  }

  function optionalFloat(value: string, minimum: number, maximum: number): number | null {
    if (value.trim() === '') return null;
    const parsed = Number(value);
    return Number.isFinite(parsed) ? Math.min(maximum, Math.max(minimum, parsed)) : null;
  }

  function optionalInteger(value: string): number | null {
    if (value.trim() === '') return null;
    const parsed = Number(value);
    return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : null;
  }

	function numericKey(field: 'topK' | 'seed'): string {
		return `${selected?.id ?? ''}:${field}`;
	}

	function clearNumericState(key: string): void {
		const nextDrafts = { ...numericDrafts };
		const nextErrors = { ...numericErrors };
		delete nextDrafts[key];
		delete nextErrors[key];
		numericDrafts = nextDrafts;
		numericErrors = nextErrors;
	}

	function updateIntegerSetting(field: 'topK' | 'seed', value: string): void {
		const key = numericKey(field);
		if (value.trim() === '') {
			clearNumericState(key);
			updateSetting(field, null);
			return;
		}
		const parsed = Number(value);
		const valid = Number.isSafeInteger(parsed) && (field === 'topK' ? parsed > 0 : parsed >= 0);
		if (!valid) {
			numericDrafts = { ...numericDrafts, [key]: value };
			numericErrors = { ...numericErrors, [key]: field === 'topK'
				? 'Top K must be a positive integer.'
				: 'Seed must be a non-negative integer.' };
			return;
		}
		clearNumericState(key);
		updateSetting(field, parsed);
	}

  function onTranscriptScroll(): void {
    if (transcript === undefined) return;
    transcriptPinned = transcript.scrollTop + transcript.clientHeight >= transcript.scrollHeight - 24;
  }

  function scrollTranscript(force: boolean): void {
    if (transcript === undefined || (!force && !transcriptPinned)) return;
    transcript.scrollTo({ top: transcript.scrollHeight });
  }

  function onComposerKey(event: KeyboardEvent): void {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      void sendMessage();
    }
  }
</script>

{#if loading && sessions.length === 0}
  <section class="chat-empty" aria-live="polite"><p>Loading canonical chat sessions…</p></section>
{:else if loadError && sessions.length === 0}
  <section class="chat-empty" role="alert"><h2>Chat unavailable</h2><p>{loadError}</p><button type="button" onclick={() => void refreshFromServer()}>Retry</button></section>
{:else}
  <section class="chat-workspace" aria-label="Chat workspace">
    <section class="chat-conversation" aria-label="Conversation">
      <nav class="chat-tabs" aria-label="Conversation tabs">
        <ol>
          {#each sessions as session (session.id)}
            <li class:active={session.id === selectedID}>
              <button class="session-select" type="button" aria-label={session.label} aria-current={session.id === selectedID ? 'page' : undefined} onclick={() => void selectSession(session.id)}><strong>{session.label}</strong></button>
              <button class="icon-action" type="button" aria-label={`Rename ${session.label}`} onclick={(event) => void beginRename(session, event.currentTarget)}><Pencil size={13} aria-hidden="true" /></button>
              <button class="icon-action" type="button" aria-label={`Close ${session.label}`} disabled={activeRequestSessionID === session.id} onclick={(event) => void beginClose(session.id, event.currentTarget)}><Trash2 size={13} aria-hidden="true" /></button>
            </li>
          {:else}
            <li class="workspace-muted">No canonical sessions.</li>
          {/each}
        </ol>
        <button class="icon-action new-chat" type="button" aria-label="New chat" disabled={sessionBusy} onclick={() => void createSession()}><MessageSquarePlus size={18} aria-hidden="true" /></button>
      </nav>
      {#if selected}
        <header class="chat-target">
          <div><p class="eyebrow">Concrete runner</p><h2>{selected.label}</h2><p>{availability.detail} · {selected.messages.length} messages</p></div>
          <span class={`target-state target-${availability.state}`}>{availability.state}</span>
        </header>
        {#if availability.state !== 'ready'}
          <section class="chat-recovery" role="status">
            <strong>Target attention required</strong><p>{availability.detail} Your transcript and draft stay on this session.</p>
            {#if (availability.state === 'stopped' || availability.state === 'unready') && availability.runner?.launch}
              <button type="button" onclick={() => void onStartRunner(availability.runner!.id)}>Start chosen runner</button>
            {:else}
              <button type="button" onclick={() => { runnerSelect?.focus(); }}>Choose a compatible runner</button>
              <button type="button" onclick={() => onNavigate('/runners')}>Open Runners</button>
            {/if}
          </section>
        {/if}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex (focusable scroll region) -->
        <div class="chat-transcript" bind:this={transcript} onscroll={onTranscriptScroll} role="log" tabindex="0" aria-label="Transcript" aria-live="polite">
          {#each visibleMessages as message, index (messageKey(message, index))}
            {#if index === reasoningMessageIndex && (selected.thinking || selected.thinkingText !== '')}
              <details class="reasoning-row">
                <summary><strong>Thinking</strong><span>{selected.thinkingText === '' ? 'No reasoning tokens received' : 'Reasoning details'}</span></summary>
                <pre>{selected.thinkingText || 'No reasoning tokens received.'}</pre>
              </details>
            {/if}
            <article class={`chat-message message-${message.role} status-${message.status ?? 'final'}`}>
              <header><strong>{message.role === 'assistant' ? 'Assistant' : message.role === 'user' ? 'You' : message.role}</strong><small>{message.status ?? 'final'}</small></header>
              <p>{message.content || (message.status === 'partial' ? 'Waiting for first token…' : 'No visible content.')}</p>
            </article>
          {:else}
            <div class="chat-welcome"><MessageSquarePlus size={26} aria-hidden="true" /><h3>Start with this exact runner</h3><p>The selected runner is addressed directly. Global role routes remain unchanged.</p></div>
          {/each}
        </div>
        <form class="chat-composer" onsubmit={(event) => { event.preventDefault(); void sendMessage(); }}>
          <label for="chat-draft">Message</label>
          <textarea id="chat-draft" rows="4" value={selected.draft} disabled={requestController !== undefined} placeholder="Ask the selected runner…" oninput={(event) => updateDraft(event.currentTarget.value)} onkeydown={onComposerKey}></textarea>
          <div><small>Enter to send · Shift Enter for a new line · showing {Math.min(selected.messages.length, MAX_CHAT_MESSAGES)} of {selected.messages.length}</small>
            <span class="composer-actions">
              <button class="clear-button" type="button" disabled={requestController !== undefined || selected.messages.length === 0} onclick={() => void clearTranscript()}><Trash2 size={15} aria-hidden="true" />Clear</button>
              {#if requestController}<button class="abort-button" type="button" onclick={abortMessage}><Square size={15} fill="currentColor" aria-hidden="true" />Abort</button>
              {:else}<button class="send-button" type="submit" disabled={selected.draft.trim() === '' || availability.state !== 'ready'}><Send size={16} aria-hidden="true" />Send</button>{/if}
            </span>
          </div>
        </form>
        {#if requestError}<p class="chat-error" role="alert">{requestError}</p>{/if}
      {:else}
        <div class="chat-welcome"><h2>No chat selected</h2><p>Create a canonical session to begin.</p><button type="button" onclick={() => void createSession()}>New chat</button></div>
      {/if}
    </section>

    <aside class="chat-settings" aria-label="Chat settings">
      {#if selected}
        <header><p class="eyebrow">Session settings</p><h2>Generation</h2><small>Revision {selected.revision}</small></header>
        <label>System prompt<textarea rows="4" value={selected.systemPrompt} oninput={(event) => updateSetting('systemPrompt', event.currentTarget.value)}></textarea></label>
        <label>Concrete main runner<select bind:this={runnerSelect} value={selected.runnerId} onchange={(event) => updateRunner(event.currentTarget.value)}><option value="">Choose runner</option>{#each (snapshot?.runners ?? []).filter(chatRunnerEligible) as runner (runner.id)}<option value={runner.id}>{runner.id} · {runner.state}</option>{/each}</select></label>
		<div class="setting-pair"><label>Temperature<input type="number" min="0" max="2" step="0.05" value={selected.temperature ?? ''} placeholder="default" oninput={(event) => updateSetting('temperature', optionalFloat(event.currentTarget.value, 0, 2))} /></label><label>Top P<input type="number" min="0" max="1" step="0.05" value={selected.topP ?? ''} placeholder="default" oninput={(event) => updateSetting('topP', optionalFloat(event.currentTarget.value, 0, 1))} /></label></div>
		<div class="setting-pair">
			<label>Top K<input id="chat-top-k" type="number" min="1" step="1" value={Object.hasOwn(numericDrafts, `${selected.id}:topK`) ? numericDrafts[`${selected.id}:topK`] : selected.topK ?? ''} placeholder="default" aria-invalid={numericErrors[`${selected.id}:topK`] ? 'true' : undefined} aria-describedby={numericErrors[`${selected.id}:topK`] ? 'chat-top-k-error' : undefined} oninput={(event) => updateIntegerSetting('topK', event.currentTarget.value)} />{#if numericErrors[`${selected.id}:topK`]}<small id="chat-top-k-error" class="field-error" role="status" aria-live="polite">{numericErrors[`${selected.id}:topK`]}</small>{/if}</label>
			<label>Seed<input id="chat-seed" type="number" min="0" step="1" value={Object.hasOwn(numericDrafts, `${selected.id}:seed`) ? numericDrafts[`${selected.id}:seed`] : selected.seed ?? ''} placeholder="default" aria-invalid={numericErrors[`${selected.id}:seed`] ? 'true' : undefined} aria-describedby={numericErrors[`${selected.id}:seed`] ? 'chat-seed-error' : undefined} oninput={(event) => updateIntegerSetting('seed', event.currentTarget.value)} />{#if numericErrors[`${selected.id}:seed`]}<small id="chat-seed-error" class="field-error" role="status" aria-live="polite">{numericErrors[`${selected.id}:seed`]}</small>{/if}</label>
		</div>
		<label>Max tokens<input type="number" min="1" step="1" value={selected.maxTokens ?? ''} placeholder="default" oninput={(event) => updateSetting('maxTokens', optionalInteger(event.currentTarget.value))} /></label>
		<label class="toggle-setting"><input type="checkbox" checked={selected.stream} onchange={(event) => updateSetting('stream', event.currentTarget.checked)} /><span><strong>Stream response</strong><small>Renderer-owned token flow</small></span></label>
		{#if selectedRuntime === 'litert'}
			<label>Reasoning effort<select value={selected.reasoningEffort} onchange={(event) => updateReasoningEffort(event.currentTarget.value)}><option value="">Default · {selected.thinking ? 'high' : 'none'}</option><option value="none">None</option><option value="minimal">Minimal</option><option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option><option value="xhigh">Extra high</option></select><small>LiteRT-LM · non-none enables thinking</small></label>
		{:else}
			<label class="toggle-setting"><input type="checkbox" checked={selected.thinking} onchange={(event) => updateSetting('thinking', event.currentTarget.checked)} /><span><strong>Enable thinking</strong><small>Preserve llama.cpp template control</small></span></label>
		{/if}
      {/if}
    </aside>
  </section>
{/if}

{#if renameID}
  <dialog bind:this={renameDialog} class="chat-dialog" aria-labelledby="rename-chat-title" oncancel={(event) => { event.preventDefault(); void dismissRename(); }}><form onsubmit={(event) => { event.preventDefault(); void renameSession(); }}><h2 id="rename-chat-title">Rename chat</h2><label>Session label<input bind:this={renameInput} bind:value={renameLabel} required /></label><div><button type="submit">Save name</button><button type="button" onclick={() => void dismissRename()}>Cancel</button></div></form></dialog>
{/if}

{#if closeID}
  <dialog bind:this={closeDialog} class="chat-dialog" aria-labelledby="close-chat-title" oncancel={(event) => { event.preventDefault(); void dismissClose(); }}><section><h2 id="close-chat-title">Close {state.sessions[closeID]?.label ?? 'chat'}?</h2><p>This removes the canonical session after a revision check. Other sessions remain.</p><div><button type="button" onclick={() => void closeSession()}>Close chat</button><button bind:this={closeCancel} type="button" onclick={() => void dismissClose()}>Keep chat</button></div></section></dialog>
{/if}

<style>
  .chat-workspace{display:grid;grid-template-columns:minmax(212px,244px) minmax(340px,1fr) minmax(236px,276px);gap:10px;min-height:0;height:100%;flex:1 1 auto}.chat-conversation,.chat-settings{min-width:0;min-height:0;border-radius:var(--radius-surface);background:color-mix(in srgb,var(--surface) 92%,transparent);box-shadow:var(--edge);overflow:hidden}.chat-settings{display:flex;flex-direction:column;padding:12px}.chat-target{display:flex;align-items:flex-start;justify-content:space-between;gap:8px}.chat-settings header{display:grid;grid-template-columns:minmax(0,1fr) auto;align-items:baseline;gap:0 8px}.chat-settings header .eyebrow{grid-column:1/-1}.chat-settings header small{text-align:right}.chat-settings h2,.chat-target h2{font-size:15px;margin:1px 0}.session-select{display:grid;gap:1px;min-width:0;min-height:0;text-align:left;background:transparent;border:0;box-shadow:none;padding:7px 9px;font-weight:500}.session-select:hover{border:0}.session-select strong,.session-select small{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.session-select small,.chat-target p,.chat-settings small{color:var(--muted-text);font-size:10px}.icon-action{display:inline-grid;place-items:center;width:26px;min-width:26px;min-height:26px;padding:0;border:0;border-radius:6px;background:transparent;box-shadow:none;color:var(--muted-text);transition:color 160ms ease,background 160ms ease}.icon-action:hover{border:0;color:var(--accent);background:var(--hover)}.chat-conversation{display:flex;flex-direction:column}.chat-conversation>*{flex:0 0 auto}.chat-conversation>.chat-welcome{flex:1 1 auto}.chat-target{padding:11px 13px;border-bottom:1px solid var(--hairline)}.target-state{align-self:center;padding:3px 8px;border-radius:999px;font-size:9px;font-weight:700;text-transform:uppercase;letter-spacing:.09em;background:var(--raised)}.target-ready{color:var(--success)}.target-stopped,.target-unready,.target-incompatible,.target-missing,.target-unselected{color:var(--warning)}.chat-recovery{margin:10px 12px 0;padding:10px;border-radius:9px;background:color-mix(in srgb,var(--warning) 9%,transparent);box-shadow:inset 2px 0 0 var(--warning)}.chat-recovery p{margin:3px 0 8px;color:var(--muted-text);font-size:11px}.chat-recovery button{min-height:30px;margin-right:6px}.chat-transcript{flex:1 1 auto;display:flex;flex-direction:column;align-items:stretch;padding:14px;overflow:auto;outline:none;min-height:0}.chat-transcript>:first-child{margin-top:auto}.chat-transcript>.chat-welcome{margin:auto}.chat-message{position:relative;max-width:min(84%,72ch);margin:0 0 9px;padding:9px 12px;border-radius:11px;background:var(--raised);border:1px solid var(--hairline);box-shadow:var(--edge)}.chat-message.message-user{animation:rise 280ms cubic-bezier(.16,1,.3,1) both;margin-left:auto;background:color-mix(in srgb,var(--accent) 7%,var(--surface));border-color:color-mix(in srgb,var(--accent) 28%,transparent);box-shadow:var(--edge),inset -3px 0 0 var(--accent)}.chat-message.message-assistant{margin-right:auto;background:var(--raised);border-color:var(--hairline)}.chat-message.status-partial::before,.chat-message.status-error::before,.chat-message.status-interrupted::before{position:absolute;top:9px;bottom:9px;left:0;width:2px;border-radius:0 2px 2px 0;background:var(--accent);content:""}.chat-message.status-partial::before{animation:stream-pulse 1.5s ease-in-out infinite}.chat-message.status-error::before,.chat-message.status-interrupted::before{background:var(--danger)}.chat-message header{display:flex;justify-content:space-between;gap:8px;margin-bottom:3px;font-size:10px}.chat-message header strong{font-weight:600;letter-spacing:.04em;text-transform:uppercase}.chat-message header small{color:var(--muted-text)}.chat-message p{white-space:pre-wrap;overflow-wrap:anywhere;margin:0;line-height:1.55}.chat-welcome{display:grid;place-items:center;align-content:center;text-align:center;min-height:160px;padding:22px;color:var(--muted-text)}.chat-welcome h3{color:var(--primary-text);margin:8px 0 4px;font-size:16px}.chat-composer{position:sticky;bottom:0;padding:10px 12px 11px;border-top:1px solid var(--hairline);background:color-mix(in srgb,var(--surface) 94%,var(--canvas))}.chat-composer>label{display:block;font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase;color:var(--muted-text);margin-bottom:4px}.chat-composer textarea{width:100%;resize:vertical;min-height:56px;max-height:180px;padding:8px 10px;border:1px solid transparent;border-radius:9px;color:var(--primary-text);background:var(--raised);box-shadow:var(--edge);line-height:1.5}.chat-composer>div{display:flex;align-items:center;justify-content:space-between;gap:10px;margin-top:7px}.chat-composer small{color:var(--muted-text);font-size:11px}.send-button,.abort-button,.clear-button{display:inline-flex;align-items:center;min-height:30px;gap:6px}.send-button{border-color:transparent;color:var(--accent-contrast);background:var(--accent);font-weight:700}.send-button:hover:not(:disabled){border-color:transparent;filter:brightness(1.08)}.send-button:disabled{cursor:not-allowed;color:var(--muted-text);background:var(--raised);box-shadow:var(--edge)}.abort-button{color:var(--danger)}.composer-actions{display:flex;gap:8px;align-items:center}.clear-button{border-color:transparent;background:transparent;box-shadow:none;color:var(--muted-text);font-weight:500}.clear-button:hover:not(:disabled){border-color:transparent;color:var(--secondary-text);background:var(--hover)}.chat-error{margin:0;padding:8px 12px;color:var(--danger);font-size:11px;border-top:1px solid var(--hairline)}.chat-settings{overflow:auto}.chat-settings>label,.setting-pair label{display:grid;gap:4px;margin-top:10px;color:var(--secondary-text);font-size:11px;font-weight:500;letter-spacing:.04em;text-transform:uppercase}.chat-settings input,.chat-settings select,.chat-settings textarea{padding:7px 9px;border:1px solid transparent;border-radius:8px;color:var(--primary-text);background:var(--raised);box-shadow:var(--edge);font-size:12px;font-weight:500;letter-spacing:0;text-transform:none}.chat-settings textarea{resize:vertical;line-height:1.5}.setting-pair{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}.setting-pair label,.setting-pair input{min-width:0}.setting-pair input{width:100%}.chat-settings>label.toggle-setting{display:flex!important;grid-template-columns:none!important;align-items:flex-start;gap:9px;text-transform:none;letter-spacing:0;font-weight:400}.toggle-setting input{width:15px;height:15px;margin-top:2px;padding:0;accent-color:var(--accent);box-shadow:none}.toggle-setting span strong,.toggle-setting span small{display:block}.toggle-setting span strong{color:var(--primary-text);font-size:12px;font-weight:500}.chat-empty{min-height:280px;display:grid;place-items:center;text-align:center;gap:8px;border-radius:var(--radius-surface);background:color-mix(in srgb,var(--surface) 92%,transparent);box-shadow:var(--edge)}.chat-dialog{inset:0;margin:auto;max-width:min(420px,calc(100vw - 32px));border:0;border-radius:14px;background:var(--raised);color:var(--primary-text);box-shadow:var(--shadow),var(--edge);padding:0;animation:dialog-in 220ms cubic-bezier(.16,1,.3,1)}.chat-dialog::backdrop{background:var(--overlay);backdrop-filter:blur(4px);animation:fade-in 200ms ease}.chat-dialog form,.chat-dialog section{padding:18px}.chat-dialog h2{margin:0 0 12px;font-size:16px}.chat-dialog label{display:grid;gap:6px}.chat-dialog input{padding:8px 10px;border:1px solid var(--border);border-radius:8px;color:var(--primary-text);background:var(--surface)}.chat-dialog div{display:flex;justify-content:flex-end;gap:8px;margin-top:14px}@media(max-width:1100px){.chat-workspace{grid-template-columns:minmax(180px,212px) minmax(320px,1fr)}.chat-settings{grid-column:1/-1;display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;height:auto;max-height:320px}.chat-settings header,.chat-settings>label,.setting-pair{margin-top:0}}@media(max-width:700px){.chat-workspace{display:flex;flex-direction:column;height:auto;max-height:none}.chat-conversation{min-height:620px}.chat-settings{display:block;max-height:none}.setting-pair{display:grid}.chat-message{max-width:96%}}
  .chat-workspace{grid-template-columns:minmax(340px,1fr) minmax(236px,276px)}
  .chat-tabs{display:flex;align-items:flex-end;gap:6px;padding:8px 10px 0;border-bottom:1px solid var(--hairline);background:color-mix(in srgb,var(--canvas) 32%,transparent)}
  .chat-tabs ol{display:flex;align-items:flex-end;gap:3px;min-width:0;margin:0;padding:0;overflow-x:auto;list-style:none;scrollbar-width:thin}
  .chat-tabs li{display:grid;grid-template-columns:minmax(90px,1fr) auto auto;align-items:center;min-width:170px;max-width:280px;height:34px;margin-bottom:-1px;padding-right:3px;border:1px solid var(--hairline);border-radius:8px 8px 0 0;background:var(--raised)}
  .chat-tabs li.active{border-bottom-color:var(--surface);background:var(--surface);box-shadow:inset 0 2px 0 var(--accent)}
  .chat-tabs li.workspace-muted{display:flex;align-items:center;padding:0 10px}
  .chat-tabs .session-select{display:block;min-width:0;min-height:0;padding:8px 7px 8px 10px;overflow:hidden;border:0;background:transparent;box-shadow:none;text-align:left}
  .chat-tabs .session-select strong{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:12px}
  .chat-tabs .icon-action{width:24px;min-width:24px;min-height:24px}
  .chat-tabs .new-chat{width:30px;min-width:30px;min-height:30px;margin-bottom:3px}
  .reasoning-row{max-width:min(84%,72ch);margin:2px 0 10px;color:var(--muted-text)}
  .reasoning-row summary{display:inline-flex;align-items:center;gap:7px;min-height:26px;padding:3px 10px;border-radius:999px;background:color-mix(in srgb,var(--accent) 8%,var(--raised));border:1px solid color-mix(in srgb,var(--accent) 22%,transparent);overflow:hidden;cursor:pointer;list-style:none;font-size:11px;white-space:nowrap;transition:all 140ms ease}
  .reasoning-row summary:hover{border-color:color-mix(in srgb,var(--accent) 45%,transparent);background:color-mix(in srgb,var(--accent) 14%,var(--raised))}
  .reasoning-row summary::-webkit-details-marker{display:none}
  .reasoning-row summary::before{content:"›";display:inline-block;font-size:15px;line-height:1;transition:transform 140ms ease}
  .reasoning-row[open] summary::before{transform:rotate(90deg)}
  .reasoning-row summary strong{color:var(--primary-text);font-size:11px;font-weight:600}
  .reasoning-row summary span{overflow:hidden;text-overflow:ellipsis;color:var(--muted-text);font-size:10px}
  .reasoning-row pre{margin:6px 0 6px 4px;padding:8px 12px;border-radius:8px;background:var(--raised);border:1px solid var(--hairline);max-height:180px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;font-family:var(--font-mono);font-size:11px;line-height:1.55;color:var(--secondary-text)}
  @media(max-width:1100px){.chat-workspace{grid-template-columns:minmax(320px,1fr)}.chat-settings{grid-column:auto}}
  @media(max-width:700px){.reasoning-row{max-width:96%}}
</style>
