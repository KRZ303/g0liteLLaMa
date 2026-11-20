import { describe, expect, test } from 'bun:test';

import { ApiError } from '../../lib/api/client';
import {
  MAX_CHAT_MESSAGES,
  appendChatDelta,
  applyChatPatch,
  buildChatCompletionRequest,
  chatTranscriptPatch,
  chatRunnerEligible,
  chatSessionPatchRequest,
  createChatPatchQueue,
  createSendGuard,
  createStreamBatcher,
  finalizeChatAssistant,
  hasChatTranscriptPrefix,
  mergeChatMessages,
  parseChatCompletion,
  parseChatState,
  parseOpenAIStreamLine,
  removePendingChatTurn,
  retryChatRevision,
  runnerAvailability,
} from './chat';

const runner = {
  id: 'main-runner',
  role: 'main',
  runtime: 'llamacpp',
  backend: 'metal',
  state: 'running',
  health: 'healthy',
  launch: true,
  modelId: 'qwen-main',
};

/** @param {Partial<import('./chat').ChatSession>} overrides
 * @returns {import('./chat').ChatSession} */
function session(overrides = {}) {
  return {
    id: 'chat-1',
    label: 'One',
    source: 'api',
    revision: 4,
    messages: [],
    draft: '',
    systemPrompt: '',
    targetRole: 'main',
    runnerId: 'main-runner',
    stream: true,
    thinking: false,
    reasoningEffort: '',
    thinkingText: '',
    showThinking: true,
    busy: false,
    status: 'idle',
    ...overrides,
  };
}

describe('chat workspace contracts', () => {
  test('coalesces a draft and settings and retries one failed save', async () => {
    const queue = createChatPatchQueue();
    const attempts = [];
    const save = async (patch) => {
      attempts.push(patch);
      throw new Error('save rejected');
    };
    queue.schedule('chat-1', { draft: 'old draft', topP: 0.8 }, save);
    queue.schedule('chat-1', { draft: 'current draft' }, save);
    await expect(queue.flush('chat-1')).rejects.toThrow('save rejected');
    await expect(queue.flush('chat-1')).rejects.toThrow('save rejected');
    await queue.flush('chat-1');
    expect(attempts).toEqual([
      { draft: 'current draft', topP: 0.8 },
      { draft: 'current draft', topP: 0.8 },
    ]);
    queue.cancel();
  });

  test('retries only unsuperseded fields when newer draft and older save are both in flight', async () => {
    const queue = createChatPatchQueue();
    const attempts = [];
    let rejectOld = () => {};
    let finishNew = () => {};
    queue.schedule('chat-1', { draft: 'old draft', topP: 0.8 }, async (patch) => {
      attempts.push(patch);
      if (patch.draft) await new Promise((_, reject) => { rejectOld = () => reject(new Error('old save rejected')); });
    });
    const oldSave = queue.flush('chat-1');
    queue.schedule('chat-1', { draft: 'new draft' }, async (patch) => {
      attempts.push(patch);
      await new Promise((resolve) => { finishNew = () => resolve(undefined); });
    });
    const newSave = queue.flush('chat-1');
    rejectOld();
    await expect(oldSave).rejects.toThrow('old save rejected');
    finishNew();
    await newSave;
    await queue.flush('chat-1');
    expect(attempts).toEqual([
      { draft: 'old draft', topP: 0.8 }, { draft: 'new draft' }, { topP: 0.8 },
    ]);
    queue.cancel();
  });

  test('settles an in-flight draft and any retry before a destructive confirmation', async () => {
    const queue = createChatPatchQueue();
    const attempts = [];
    let rejectFirst = () => {};
    queue.schedule('chat-1', { draft: 'new draft' }, async (patch) => {
      attempts.push(patch);
      if (attempts.length === 1) await new Promise((_, reject) => { rejectFirst = () => reject(new Error('Network changed')); });
    });
    const first = queue.flush('chat-1');
    const confirmed = queue.settle('chat-1');
    rejectFirst();
    await expect(first).rejects.toThrow('Network changed');
    await confirmed;
    expect(attempts).toEqual([{ draft: 'new draft' }, { draft: 'new draft' }]);
    expect(queue.read('chat-1')).toBeUndefined();
    queue.cancel();
  });

  test('discard prevents an in-flight failure from retrying after a newer write', async () => {
    const queue = createChatPatchQueue();
    const attempts = [];
    let rejectDiscarded = () => {};
    queue.schedule('chat-1', { draft: 'old draft', topP: 0.8 }, async (patch) => {
      attempts.push(patch);
      await new Promise((_, reject) => { rejectDiscarded = () => reject(new Error('old save rejected')); });
    });
    const oldSave = queue.flush('chat-1');
    queue.discard('chat-1');
    queue.schedule('chat-1', { draft: 'new draft' }, async (patch) => { attempts.push(patch); });
    await queue.flush('chat-1');
    rejectDiscarded();
    await expect(oldSave).rejects.toThrow('old save rejected');
    await queue.flush('chat-1');
    expect(attempts).toEqual([{ draft: 'old draft', topP: 0.8 }, { draft: 'new draft' }]);
    queue.cancel();
  });

  test.each(['in flight', 'queued to retry'])('Send retires the consumed draft when its old save is %s', async (state) => {
    const queue = createChatPatchQueue();
    const attempts = [];
    let rejectOld = () => {};
    queue.schedule('chat-1', { draft: 'consumed prompt', topP: 0.8 }, async (patch) => {
      attempts.push(patch);
      if ('draft' in patch) await new Promise((_, reject) => { rejectOld = () => reject(new Error('old save rejected')); });
    });
    const oldSave = queue.flush('chat-1');
    if (state === 'queued to retry') {
      rejectOld();
      await expect(oldSave).rejects.toThrow('old save rejected');
    } else {
      await queue.flush('chat-1');
    }
    queue.supersede('chat-1', 'draft');
    attempts.push({ draft: '', messages: [{ role: 'user', content: 'consumed prompt' }] });
    if (state === 'in flight') {
      rejectOld();
      await expect(oldSave).rejects.toThrow('old save rejected');
    }
    await queue.flush('chat-1');
    expect(attempts).toEqual([
      { draft: 'consumed prompt', topP: 0.8 },
      { draft: '', messages: [{ role: 'user', content: 'consumed prompt' }] },
      { topP: 0.8 },
    ]);
    queue.cancel();
  });

  test('refreshes only a chat revision conflict before retrying with the latest revision', async () => {
    const revisions = [];
    let revision = 4;
    const draft = 'locally typed';
    const saved = await retryChatRevision(async (retry) => {
      revisions.push(revision);
      if (!retry) throw new ApiError('stale', { status: 409, code: 'revision_conflict' });
      return { expectedRevision: revision, draft };
    }, async () => { revision = 5; });
    expect(revisions).toEqual([4, 5]);
    expect(saved).toEqual({ expectedRevision: 5, draft });
  });

  test('retains streamed text but excludes an interrupted assistant from the next request', () => {
    const initial = session({ messages: [
      { role: 'user', content: 'Hello', status: 'final' },
      { role: 'assistant', content: '', status: 'partial' },
    ] });
    const partial = applyChatPatch(initial, appendChatDelta(initial, 'Partial reply', 'Thinking'));
    expect(chatTranscriptPatch(partial, true)).toMatchObject({ busy: true, assistantIndex: 1, thinkingText: 'Thinking' });
    const stopped = applyChatPatch(partial, finalizeChatAssistant(partial, 'interrupted'));
    expect(chatTranscriptPatch(stopped, false)).toMatchObject({ busy: false, assistantIndex: -1 });
    expect(stopped.messages.at(-1)).toEqual({ role: 'assistant', content: 'Partial reply', status: 'interrupted' });
    expect(buildChatCompletionRequest(stopped, runner).messages).toEqual([{ role: 'user', content: 'Hello' }]);
    expect(initial.messages.at(-1).content).toBe('');
  });

  test('keeps renderer message IDs out of strict core PATCH bodies', () => {
    const messages = [{ id: 'local-1', role: 'assistant', content: 'Partial reply', status: 'partial' }];
    const patch = chatSessionPatchRequest({ messages, assistantIndex: 0 }, 5);
    expect(patch).toEqual({
      messages: [{ role: 'assistant', content: 'Partial reply', status: 'partial' }],
      assistantIndex: 0,
      expectedRevision: 5,
    });
    expect(messages[0].id).toBe('local-1');
    expect(chatSessionPatchRequest({ draft: 'unchanged' }, 6)).toEqual({ draft: 'unchanged', expectedRevision: 6 });
  });

  test('identifies acknowledged history across UI IDs and peer appends but rejects clearing or replacement', () => {
    /** @type {import('./chat').ChatMessage[]} */
    const acknowledged = [{ id: 'local-1', role: 'user', content: 'Original', status: 'final' }];
    expect(hasChatTranscriptPrefix([
      { role: 'user', content: 'Original' },
      { role: 'assistant', content: 'Another reply', status: 'partial' },
    ], acknowledged)).toBe(true);
    expect(hasChatTranscriptPrefix([], acknowledged)).toBe(false);
    expect(hasChatTranscriptPrefix([{ role: 'user', content: 'Replacement' }], acknowledged)).toBe(false);
  });

  test('parses canonical map or array projections without truncating persisted history', () => {
    const messages = Array.from({ length: MAX_CHAT_MESSAGES + 5 }, (_, index) => ({ role: index % 2 ? 'assistant' : 'user', content: String(index), status: 'final' }));
    const map = parseChatState({ version: 1, activeSessionId: 'chat-1', sessions: { 'chat-1': { ...session(), messages } } });
    expect(map.activeSessionId).toBe('chat-1');
    expect(map.sessions['chat-1'].messages).toHaveLength(MAX_CHAT_MESSAGES + 5);
    expect(buildChatCompletionRequest(map.sessions['chat-1'], runner).messages).toHaveLength(MAX_CHAT_MESSAGES + 5);
    const array = parseChatState({ sessions: [{ ...session(), id: 'chat-2' }] });
    expect(array.activeSessionId).toBe('chat-2');
    const identified = parseChatState({ sessions: { 'chat-1': { ...session(), messages: [{ id: 'm-1', role: 'user', content: 'Hi', status: 'final' }] } } });
    expect(identified.sessions['chat-1'].messages[0].id).toBe('m-1');
  });

  test('reports concrete runner recovery without changing target selection', () => {
    expect(runnerAvailability(session({ runnerId: '' }), [runner]).state).toBe('unselected');
    expect(runnerAvailability(session({ runnerId: 'gone' }), [runner]).state).toBe('missing');
    expect(runnerAvailability(session(), [{ ...runner, state: 'stopped' }]).state).toBe('stopped');
    expect(runnerAvailability(session(), [{ ...runner, health: 'degraded' }]).state).toBe('ready');
    expect(runnerAvailability(session(), [{ ...runner, health: 'unknown' }]).state).toBe('unready');
    expect(runnerAvailability(session({ targetRole: 'embedding' }), [runner]).state).toBe('incompatible');
    expect(runnerAvailability(session({ targetRole: 'embedding', runnerId: '' }), [runner]).detail).toContain('Legacy embedding target');
    expect(runnerAvailability(session(), [runner])).toMatchObject({ state: 'ready', runner: { id: 'main-runner' } });
  });

  test('offers only launchable main runners with Chat capability', () => {
    expect([
      runner,
      { ...runner, role: 'embedding' },
      { ...runner, launch: false },
      { ...runner, capabilities: { chat: 'false' } },
    ].filter(chatRunnerEligible)).toEqual([runner]);
  });

  test('builds only an OpenAI body for the fixed typed route', () => {
    const untrustedRunner = { ...runner, upstream: 'https://user:pass@example.test/v1?token=secret' };
    const body = buildChatCompletionRequest(session({
      systemPrompt: 'Be concise.',
      thinking: true,
      temperature: 0.2,
      topP: 0.9,
      maxTokens: 256,
      messages: [
        { role: 'user', content: 'Hello', status: 'final' },
        { role: 'assistant', content: 'partial answer', status: 'partial' },
        { role: 'assistant', content: 'interrupted answer', status: 'interrupted' },
        { role: 'assistant', content: 'failed answer', status: 'error' },
        { role: 'user', content: 'partial prompt', status: 'partial' },
      ],
    }), untrustedRunner);
    expect(body).toEqual({
      model: 'qwen-main',
      messages: [{ role: 'system', content: 'Be concise.' }, { role: 'user', content: 'Hello' }],
      stream: true,
      thinking: true,
      chat_template_kwargs: { enable_thinking: true },
      temperature: 0.2,
      top_p: 0.9,
      max_tokens: 256,
    });
    expect(JSON.stringify(body)).not.toContain('upstream');
    expect(JSON.stringify(body)).not.toContain('example.test');
  });

  test('builds LiteRT-LM generation fields without llama.cpp compatibility fields', () => {
    const body = buildChatCompletionRequest(session({
      thinking: false,
	  reasoningEffort: 'xhigh',
      temperature: 0.1,
      topP: 0.7,
      topK: 12,
      seed: 42,
      maxTokens: 128,
      messages: [{ role: 'user', content: 'Hello', status: 'final' }],
    }), { ...runner, runtime: 'litert' });
    expect(body).toEqual({
      model: 'qwen-main',
      messages: [{ role: 'user', content: 'Hello' }],
      stream: true,
	  reasoning_effort: 'xhigh',
      temperature: 0.1,
      top_p: 0.7,
      top_k: 12,
      seed: 42,
      max_completion_tokens: 128,
    });
  });

	 test('restores persisted LiteRT controls and rejects invalid numeric projections', () => {
	   const parsed = parseChatState({ sessions: [{ ...session(), topK: 20, seed: 0, reasoningEffort: 'medium' }] });
	   expect(parsed.sessions['chat-1']).toMatchObject({ topK: 20, seed: 0, reasoningEffort: 'medium', thinking: true });

	   const invalid = parseChatState({ sessions: [{ ...session(), topK: 0, seed: -1, reasoningEffort: 'extreme' }] });
	   expect(invalid.sessions['chat-1'].topK).toBeUndefined();
	   expect(invalid.sessions['chat-1'].seed).toBeUndefined();
	   expect(invalid.sessions['chat-1'].reasoningEffort).toBe('');
	 });

  test('parses streamed and non-streamed content plus reasoning', () => {
    expect(parseOpenAIStreamLine('event: message')).toBeUndefined();
    expect(parseOpenAIStreamLine('data: {"choices":[{"delta":{"content":"Hi","reasoning_content":"think"}}]}')).toEqual({ content: 'Hi', reasoning: 'think', done: false });
    expect(parseOpenAIStreamLine('data: [DONE]')).toEqual({ content: '', reasoning: '', done: true });
    expect(parseChatCompletion({ choices: [{ message: { content: 'Done', thinking: 'why' } }] })).toEqual({ content: 'Done', reasoning: 'why', done: true });
  });

  test('coalesces burst paint and persistence work and deduplicates replay', () => {
    const jobs = [];
    const cancelled = new Set();
    const painted = [];
    let persisted = 0;
    const batcher = createStreamBatcher({
      schedule(callback, delay) {
        jobs.push({ callback, delay });
        return /** @type {ReturnType<typeof setTimeout>} */ (/** @type {unknown} */ (jobs.length));
      },
      cancel(timer) { cancelled.add(timer); },
      onPaint(content, reasoning) { painted.push({ content, reasoning }); },
      onPersist() { persisted += 1; },
    });
    for (let index = 0; index < 100; index += 1) batcher.push({ content: 'x', reasoning: 'r' });
    expect(jobs).toHaveLength(2);
    expect(jobs.map((job) => job.delay)).toEqual([50, 300]);
    batcher.finish();
    expect(painted).toEqual([{ content: 'x'.repeat(100), reasoning: 'r'.repeat(100) }]);
    expect(persisted).toBe(1);
    expect(cancelled.size).toBe(2);
    expect(mergeChatMessages(
      [{ role: 'assistant', content: 'Hel', status: 'partial' }],
      [{ role: 'assistant', content: 'Hello', status: 'final' }],
    )).toEqual([{ role: 'assistant', content: 'Hello', status: 'final' }]);
    expect(mergeChatMessages(
      [{ role: 'user', content: 'repeat', status: 'final' }, { role: 'user', content: 'repeat', status: 'final' }],
      [{ role: 'user', content: 'repeat', status: 'final' }, { role: 'user', content: 'repeat', status: 'final' }],
    )).toHaveLength(2);
  });

  test('preserves a divergent remote turn and the active local partial turn on reconnect', () => {
    /** @type {import('./chat').ChatMessage} */
    const base = { role: 'user', content: 'base', status: 'final' };
    /** @type {import('./chat').ChatMessage[]} */
    const remoteTurn = [
      { role: 'user', content: 'remote prompt', status: 'final' },
      { role: 'assistant', content: 'remote answer', status: 'final' },
    ];
    /** @type {import('./chat').ChatMessage[]} */
    const localTurn = [
      { role: 'user', content: 'local prompt', status: 'final' },
      { role: 'assistant', content: '', status: 'partial' },
    ];

    expect(mergeChatMessages([base, ...remoteTurn], [base, ...localTurn])).toEqual([
      base,
      ...remoteTurn,
      ...localTurn,
    ]);
  });

  test('keeps merged assistant status paired with the retained content', () => {
    // Longer partial vs shorter final: retain the longer partial content and its status,
    // never a final status stapled onto still-partial content.
    expect(mergeChatMessages(
      [{ role: 'assistant', content: 'Hello world', status: 'partial' }],
      [{ role: 'assistant', content: 'Hello', status: 'final' }],
    )).toEqual([{ role: 'assistant', content: 'Hello world', status: 'partial' }]);

    // Equal content, partial vs final: the terminal status wins.
    expect(mergeChatMessages(
      [{ role: 'assistant', content: 'Hello', status: 'partial' }],
      [{ role: 'assistant', content: 'Hello', status: 'final' }],
    )).toEqual([{ role: 'assistant', content: 'Hello', status: 'final' }]);
  });

  test('admits exactly one concurrent send per session and ignores the rest', () => {
    const guard = createSendGuard();
    const first = guard.begin('chat-1');
    expect(first).toBeDefined();
    expect(guard.begin('chat-1')).toBeUndefined();
    expect(guard.begin('chat-1')).toBeUndefined();
    expect(guard.current()).toBe(first);
    expect(first.signal.aborted).toBe(false);
  });

  test('clears the guard after success, failure, and abort so the next send is admitted', () => {
    const guard = createSendGuard();
    const completed = guard.begin('chat-1');
    guard.release(completed);
    expect(guard.current()).toBeUndefined();

    const failed = guard.begin('chat-1');
    expect(failed).toBeDefined();
    guard.release(failed);
    expect(guard.current()).toBeUndefined();

    const aborted = guard.begin('chat-1');
    guard.abort();
    expect(aborted.signal.aborted).toBe(true);
    // Abort alone does not free the slot; the send path releases in its finally.
    expect(guard.current()).toBe(aborted);
    guard.release(aborted);
    expect(guard.current()).toBeUndefined();
    expect(guard.begin('chat-1')).toBeDefined();
  });

  test('refuses concurrent sends across sessions and ignores stale releases', () => {
    const guard = createSendGuard();
    const first = guard.begin('chat-1');
    expect(guard.begin('chat-2')).toBeUndefined();
    expect(guard.current()).toBe(first);
    expect(first.signal.aborted).toBe(false);
    guard.release(first);

    const next = guard.begin('chat-2');
    guard.release(first);
    expect(guard.current()).toBe(next);
    expect(next.signal.aborted).toBe(false);
    guard.release(next);
    expect(guard.current()).toBeUndefined();
  });

  test('aborting an idle guard is a no-op', () => {
    const guard = createSendGuard();
    guard.abort();
    expect(guard.current()).toBeUndefined();
  });

  test('removes only the pending local turn after a divergent remote turn', () => {
    /** @type {import('./chat').ChatMessage[]} */
    const remote = [
      { role: 'user', content: 'base', status: 'final' },
      { role: 'user', content: 'remote prompt', status: 'final' },
      { role: 'assistant', content: 'remote answer', status: 'final' },
    ];
    expect(removePendingChatTurn([
      ...remote,
      { role: 'user', content: 'local prompt', status: 'final' },
      { role: 'assistant', content: '', status: 'partial' },
    ], 'local prompt')).toEqual(remote);
  });
});
