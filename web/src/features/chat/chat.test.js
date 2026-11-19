import { describe, expect, test } from 'bun:test';

import {
  MAX_CHAT_MESSAGES,
  buildChatCompletionRequest,
  chatRunnerEligible,
  createSendGuard,
  createStreamBatcher,
  mergeChatMessages,
  parseChatCompletion,
  parseChatState,
  parseOpenAIStreamLine,
  removePendingChatTurn,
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

  test('never replaces a controller without aborting it and ignores stale releases', () => {
    const guard = createSendGuard();
    const superseded = guard.begin('chat-1');
    const next = guard.begin('chat-2');
    expect(next).toBeDefined();
    expect(next).not.toBe(superseded);
    expect(superseded.signal.aborted).toBe(true);
    expect(guard.current()).toBe(next);

    // The superseded send's finally must not clear the newer controller.
    guard.release(superseded);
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
