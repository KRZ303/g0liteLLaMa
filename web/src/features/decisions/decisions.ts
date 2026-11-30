import type { ApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';

export const decisionTypes = { choice: 'Choice', noul: 'Yes/No', score: 'Score' } as const;
type DecisionType = keyof typeof decisionTypes;

export interface DecisionCriterion { id: number; label: string; description: string }

export interface DecisionQuestion {
  id: number;
  type: DecisionType;
  instructions: string;
  choices: DecisionCriterion[];
  levels: DecisionCriterion[];
}

export function newDecisionCriterion(id: number): DecisionCriterion {
  return { id, label: '', description: '' };
}

export function newDecisionQuestion(id: number): DecisionQuestion {
  return {
    id, type: 'choice', instructions: '',
    choices: [newDecisionCriterion(1), newDecisionCriterion(2)],
    levels: [newDecisionCriterion(1), newDecisionCriterion(2)],
  };
}

export type DecisionInputFormat = 'text' | 'json';

type SubmittedQuestion = { instructions: string } & (
  | { type: 'noul' }
  | { type: 'choice'; criteria: Record<string, string | null> }
  | { type: 'score'; criteria: string[] }
);

type DecisionRequest = { stateJSON: string; questions: Record<string, SubmittedQuestion> };

export function decisionSubmission(format: DecisionInputFormat, state: string, questions: readonly DecisionQuestion[]):
  { request: DecisionRequest; error?: never } | { request?: never; error?: string } {
  if (!state.trim() || questions.length === 0) return {};
  let stateJSON = JSON.stringify(state);
  if (format === 'json') {
    try {
      const value: unknown = JSON.parse(state);
      if (value === null || typeof value !== 'object') return { error: 'State must be a JSON object or array.' };
      if (hasMedia(value)) return { error: 'Submit media through the System One API.' };
      // Preserve the number literals from the user's JSON.
      stateJSON = state;
    } catch {
      return { error: 'State must be a valid JSON object or array.' };
    }
  }

  const submitted: Record<string, SubmittedQuestion> = {};
  for (const [index, question] of questions.entries()) {
    const { id, type, choices, levels } = question;
    const instructions = question.instructions.trim();
    const idKey = `q${id}`;
    if (!instructions) return {};
    if (type === 'noul') submitted[idKey] = { instructions, type };
    else if (type === 'choice') {
      const labels = choices.map(({ label }) => label.trim());
      if (labels.length < 2 || labels.includes('')) return {};
      if (new Set(labels).size !== labels.length) return { error: `Question ${index + 1} needs unique options.` };
      const criteria = Object.fromEntries(labels.map((label, i) => [label, choices[i].description.trim() || null]));
      submitted[idKey] = { instructions, type, criteria };
    } else {
      const criteria = levels.map(({ label }) => label.trim());
      if (criteria.length < 2 || criteria.length > 10 || criteria.includes('')) return {};
      submitted[idKey] = { instructions, type, criteria };
    }
  }
  return { request: { stateJSON, questions: submitted } };
}

function hasMedia(state: object) {
  const messages: unknown = Array.isArray(state) ? state : record(state)?.messages;
  return Array.isArray(messages) && messages.some((message: unknown) => {
    const content = record(message)?.content;
    return Array.isArray(content) && content.some((part: unknown) => {
      const type = record(part)?.type;
      return type === 'image_url' || type === 'input_audio' || type === 'video_url';
    });
  });
}

export interface DecisionAnswer {
  id: string;
  instructions: string;
  type: DecisionType;
  choice?: string;
  score?: number;
  confidence?: number;
  probabilities: Array<{ key: string; label: string; value: number }>;
}

export async function requestDecisions(api: ApiClient, runner: Runner, request: DecisionRequest, signal?: AbortSignal) {
  const model = runner.modelId || runner.id;
  const { stateJSON, questions } = request;
  const value = await api.request(`/g0litellama/v1/runners/${encodeURIComponent(runner.id)}/systemone`, {
    method: 'POST', signal, headers: { 'Content-Type': 'application/json' },
    body: `{"model":${JSON.stringify(model)},"state":${stateJSON},"questions":${JSON.stringify(questions)}}`,
  });
  const answers = record(record(value)?.answers);
  return Object.entries(questions).map(([id, question]) => decisionAnswer(id, question, answers?.[id]));
}

function decisionAnswer(id: string, question: SubmittedQuestion, value: unknown): DecisionAnswer {
  const answer = record(value);
  const { instructions, type } = question;
  if (answer?.type !== type) throw new Error('The runner did not return all requested decisions.');
  const confidence = answer.confidence;
  if (confidence !== undefined && !isProbability(confidence)) throw new Error('The runner returned an invalid confidence value.');
  const common = { id, instructions, type, confidence };
  if (type === 'noul') {
    if (!isProbability(answer.noul)) throw new Error('The runner returned an invalid Yes/No probability.');
    return { ...common, probabilities: [
      { key: 'yes', label: 'Yes', value: answer.noul }, { key: 'no', label: 'No', value: 1 - answer.noul },
    ] };
  }
  const criteria: Array<[string, string]> = question.type === 'choice'
    ? Object.keys(question.criteria).map((key) => [key, key])
    : question.criteria.map((label, index) => [String(index), `${index} · ${label}`]);
  const rawProbabilities = record(answer.probabilities);
  const probabilities = criteria.flatMap(([key, label]) => {
    if (rawProbabilities === undefined) return [];
    const value = rawProbabilities[key];
    if (!isProbability(value)) throw new Error('The runner returned an invalid option probability.');
    return [{ key, label, value }];
  });
  if (question.type === 'choice') {
    if (typeof answer.choice !== 'string' || !Object.hasOwn(question.criteria, answer.choice)) {
      throw new Error('The runner returned an option that was not submitted.');
    }
    return { ...common, probabilities, choice: answer.choice };
  }
  const score = answer.score;
  if (typeof score !== 'number' || !Number.isFinite(score) || score < 0 || score > criteria.length - 1) {
    throw new Error('The runner returned an invalid rubric score.');
  }
  return { ...common, probabilities, score };
}

function record(value: unknown): Record<string, unknown> | undefined {
  return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

function isProbability(value: unknown): value is number {
  return typeof value === 'number' && value >= 0 && value <= 1;
}
