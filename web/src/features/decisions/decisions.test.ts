import { expect, test } from 'bun:test';
import { createApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';
import { decisionSubmission, newDecisionQuestion, requestDecisions, type DecisionQuestion } from './decisions';

const choice: DecisionQuestion = { ...newDecisionQuestion(1), instructions: 'Which department?', choices: [
  { id: 1, label: 'billing', description: 'Billing and refunds' }, { id: 2, label: 'sales', description: '' },
] };
const binary: DecisionQuestion = { ...newDecisionQuestion(3), type: 'noul', instructions: 'Was it resolved?' };
const score: DecisionQuestion = { ...newDecisionQuestion(4), type: 'score', instructions: 'How urgent?', levels: [
  { id: 1, label: 'Low', description: '' }, { id: 2, label: 'High', description: '' },
] };
const runner: Runner = { id: 'decision/test', role: 'decision', runtime: 'llamacpp', backend: 'cpu', modelId: 'julia-1-gguf',
  launch: true, state: 'running', health: 'healthy' };

test('mixed questions use stable IDs and preserve exact JSON state', async () => {
  const state = '{ "ticket": 9007199254740993 }';
  const { request } = decisionSubmission('json', state, [choice, binary, score]);
  expect(request?.questions).toEqual({
    q1: { type: 'choice', instructions: 'Which department?', criteria: { billing: 'Billing and refunds', sales: null } },
    q3: { type: 'noul', instructions: 'Was it resolved?' },
    q4: { type: 'score', instructions: 'How urgent?', criteria: ['Low', 'High'] },
  });
  if (!request) throw new Error('Missing valid request.');
  const controller = new AbortController();
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async (url, init) => {
    expect(new URL(String(url)).pathname).toBe('/g0litellama/v1/runners/decision%2Ftest/systemone');
    expect(init?.method).toBe('POST');
    expect(init?.signal).toBe(controller.signal);
    expect(init?.body).toContain(`"state":${state}`);
    expect(JSON.parse(String(init?.body)).model).toBe(runner.modelId);
    return Response.json({ answers: {
      q4: { type: 'score', score: 0.75, probabilities: { 0: 0.25, 1: 0.75 } },
      q1: { type: 'choice', choice: 'billing', confidence: 0.6, probabilities: { billing: 0.8, sales: 0.2 } },
      q3: { type: 'noul', noul: 0.25 },
    } });
  } });
  expect(await requestDecisions(api, runner, request, controller.signal)).toEqual([
    { id: 'q1', instructions: choice.instructions, type: 'choice', choice: 'billing', confidence: 0.6, probabilities: [
      { key: 'billing', label: 'billing', value: 0.8 }, { key: 'sales', label: 'sales', value: 0.2 },
    ] },
    { id: 'q3', instructions: binary.instructions, type: 'noul', confidence: undefined, probabilities: [
      { key: 'yes', label: 'Yes', value: 0.25 }, { key: 'no', label: 'No', value: 0.75 },
    ] },
    { id: 'q4', instructions: score.instructions, type: 'score', score: 0.75, confidence: undefined, probabilities: [
      { key: '0', label: '0 · Low', value: 0.25 }, { key: '1', label: '1 · High', value: 0.75 },
    ] },
  ]);
});

test('rejects malformed JSON, pasted media, incomplete questions, and duplicate options', () => {
  expect(decisionSubmission('json', '{', [choice]).error).toContain('valid JSON object or array');
  expect(decisionSubmission('json', '27', [choice]).error).toContain('JSON object or array');
  expect(decisionSubmission('json', '{"messages":[{"content":[{"type":"video_url","video_url":"file"}]}]}', [choice]).error)
    .toBe('Submit media through the System One API.');
  expect(decisionSubmission('text', 'The state', [newDecisionQuestion(1)]).request).toBeUndefined();
  const duplicated = { ...choice, choices: choice.choices.map((option) => ({ ...option, label: 'billing' })) };
  expect(decisionSubmission('text', 'The state', [duplicated]).error).toContain('unique options');
});

test('response parsing rejects a missing decision or an option outside the submitted choices', async () => {
  const { request } = decisionSubmission('text', 'The state', [choice]);
  if (!request) throw new Error('Missing valid request.');
  const api = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async () =>
    Response.json({ answers: { q1: { type: 'choice', choice: 'support' } } }),
  });
  await expect(requestDecisions(api, runner, request)).rejects.toThrow('option that was not submitted');
  const empty = createApiClient({ baseOrigin: 'http://127.0.0.1:9379', fetch: async () => Response.json({ answers: {} }) });
  await expect(requestDecisions(empty, runner, request)).rejects.toThrow('did not return all requested decisions');
});
