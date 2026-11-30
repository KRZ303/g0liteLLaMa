import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
import {
  decisionSubmission, decisionTypes, newDecisionCriterion, newDecisionQuestion, requestDecisions,
  type DecisionAnswer, type DecisionInputFormat, type DecisionQuestion,
} from '@/features/decisions/decisions';
import type { ApiClient } from '@/lib/api/client';
import type { Runner } from '@/lib/workspace';
import { SectionHeading } from './SectionHeading';
import { ToolRunnerPicker } from './ToolRunnerPicker';
import { feedbackError, InlineError, toastResult } from './feedback';
import { toolRunnerRoles, toolRunnerSelection } from './tool-decisions';
import { setDecisions, useTools } from './tool-store';

const { roles, launchRole } = toolRunnerRoles('Decisions');

function QuestionEditor({ index, question, removable, onChange, onRemove }: {
  index: number;
  question: DecisionQuestion;
  removable: boolean;
  onChange: (patch: Partial<DecisionQuestion>) => void;
  onRemove: () => void;
}) {
  const { id, instructions, type } = question;
  const prefix = `decision-q${id}`;
  const choice = type === 'choice';
  const criteriaKey = choice ? 'choices' : 'levels';
  const criteria = question[criteriaKey];
  return <fieldset className="glass-inset grid min-w-0 gap-3 rounded-surface px-3 pb-3">
    <legend className="px-1 font-medium">Question {index + 1}</legend>
    <div className="flex items-end gap-2">
      <div className="grid min-w-0 flex-1 gap-1.5">
        <Label htmlFor={`${prefix}-type`}>Type</Label>
        <NativeSelect id={`${prefix}-type`} value={type} className="w-full" onChange={(event) => {
          onChange({ type: event.target.value as DecisionQuestion['type'] });
        }}>
          {Object.entries(decisionTypes).map(([value, label]) => <NativeSelectOption key={value} value={value}>{label}</NativeSelectOption>)}
        </NativeSelect>
      </div>
      {removable && <Button variant="ghost" size="sm" aria-label={`Remove question ${index + 1}`} onClick={onRemove}>Remove</Button>}
    </div>
    <div className="grid gap-1.5">
      <Label htmlFor={`${prefix}-instructions`}>Instructions</Label>
      <Input id={`${prefix}-instructions`} value={instructions} onChange={(event) => onChange({ instructions: event.target.value })} />
    </div>
    {type !== 'noul' && <div className="grid min-w-0 gap-2">
      {criteria.map((item, position) => {
        const label = choice ? `Option ${position + 1}` : `Level ${position}`;
        const input = `${prefix}-criterion-${item.id}`;
        const update = (patch: Pick<Partial<typeof item>, 'label' | 'description'>) =>
          onChange({ [criteriaKey]: criteria.map((other) => other.id === item.id ? { ...item, ...patch } : other) });
        return <div className="flex items-end gap-2" key={item.id}>
          <div className="grid min-w-0 flex-1 gap-1.5">
            <Label htmlFor={input}>{label}</Label>
            <Input id={input} value={item.label} onChange={(event) => update({ label: event.target.value })} />
          </div>
          {choice && <div className="grid min-w-0 flex-[2] gap-1.5">
            <Label htmlFor={`${input}-description`} className="sr-only">{label} description</Label>
            <Input id={`${input}-description`} placeholder="Description (optional)" value={item.description}
              onChange={(event) => update({ description: event.target.value })} />
          </div>}
          {criteria.length > 2 && <Button variant="ghost" size="sm" aria-label={`Remove ${label.toLowerCase()}`}
            onClick={() => onChange({ [criteriaKey]: criteria.filter((other) => other.id !== item.id) })}>Remove</Button>}
        </div>;
      })}
      {(choice || criteria.length < 10) && <Button variant="outline" size="sm" className="justify-self-start" onClick={() =>
        onChange({ [criteriaKey]: [...criteria, newDecisionCriterion((criteria.at(-1)?.id ?? 0) + 1)] })}>
        {choice ? 'Add option' : 'Add level'}
      </Button>}
    </div>}
  </fieldset>;
}

const percent = new Intl.NumberFormat(undefined, { style: 'percent', maximumFractionDigits: 2 });

function DecisionResult({ answer }: { answer: DecisionAnswer }) {
  const { choice, score, confidence, instructions, probabilities } = answer;
  return <article className="grid min-w-0 gap-2 border-b border-(--hairline) pb-3 last:border-b-0 last:pb-0">
    <h3 className="font-medium wrap-anywhere">{instructions}</h3>
    {choice !== undefined && <p className="wrap-anywhere">Choice <strong>{choice}</strong></p>}
    {score !== undefined && <p>Score <strong className="font-mono">{score.toFixed(2)}</strong></p>}
    {probabilities.length > 0 && <dl className="grid gap-1">
      {probabilities.map(({ key, label, value }) => <div key={key} className="flex justify-between gap-2">
        <dt className="min-w-0 wrap-anywhere">{label}</dt><dd className="font-mono tabular-nums">{percent.format(value)}</dd>
      </div>)}
    </dl>}
    {confidence !== undefined && <p className="text-sm text-secondary-text">Confidence {percent.format(confidence)}</p>}
  </article>;
}

export function DecisionsTool({ api, runners }: { api: ApiClient; runners: readonly Runner[] }) {
  const draft = useTools(({ decisions }) => decisions);
  const selection = toolRunnerSelection(runners, roles, draft.runnerId);
  const { selected } = selection;
  const busy = draft.controller !== undefined;
  const submission = decisionSubmission(draft.format, draft.state, draft.questions);

  async function run() {
    if (useTools.getState().decisions.controller || !selected || !submission.request) return;
    const controller = new AbortController();
    setDecisions({ controller, runnerId: selected.id, error: undefined });
    await requestDecisions(api, selected, submission.request, controller.signal).then((answers) => {
      if (useTools.getState().decisions.controller !== controller) return;
      controller.signal.throwIfAborted();
      setDecisions({ result: { runnerId: selected.id, answers } });
      toastResult('Decisions', 'completed.');
    }).catch((error: unknown) => {
      if (useTools.getState().decisions.controller !== controller) return;
      if (controller.signal.aborted) toastResult('Decisions request', 'cancelled.');
      else {
        setDecisions({ error: feedbackError(error, 'The decisions could not be completed.') });
        toastResult('Decisions', 'failed.', { error: true });
      }
    }).finally(() => {
      if (useTools.getState().decisions.controller === controller) setDecisions({ controller: undefined });
    });
  }

  return <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,0.85fr)] items-start gap-3">
    <form className="glass-card grid min-w-0 gap-3 p-(--card-pad)" onSubmit={(event) => { event.preventDefault(); void run(); }}>
      <SectionHeading>Ask decision questions</SectionHeading>
      <ToolRunnerPicker {...selection} remember={!draft.runnerId} disabled={busy} launchRole={launchRole}
        onChange={(runnerId) => setDecisions({ runnerId, error: undefined })} />
      <fieldset disabled={busy} className="grid min-w-0 gap-3">
        <div className="grid max-w-36 gap-1.5">
          <Label htmlFor="decision-format">State format</Label>
          <NativeSelect id="decision-format" value={draft.format} onChange={(event) =>
            setDecisions({ format: event.target.value as DecisionInputFormat, error: undefined })}>
            <NativeSelectOption value="text">Text</NativeSelectOption>
            <NativeSelectOption value="json">JSON</NativeSelectOption>
          </NativeSelect>
        </div>
        <div className="grid min-w-0 gap-1.5">
          <Label htmlFor="decision-state">State</Label>
          <Textarea id="decision-state" value={draft.state} onChange={(event) => setDecisions({ state: event.target.value, error: undefined })}
            className={draft.format === 'json' ? 'font-mono' : undefined} />
        </div>
        {draft.questions.map((question, index) => <QuestionEditor key={question.id} index={index} question={question}
          removable={draft.questions.length > 1} onChange={(patch) => setDecisions({ error: undefined,
            questions: draft.questions.map((item) => item.id === question.id ? { ...item, ...patch } : item),
          })} onRemove={() => setDecisions({ questions: draft.questions.filter((item) => item.id !== question.id), error: undefined })} />)}
        <Button variant="outline" className="justify-self-start" onClick={() => setDecisions({
          questions: [...draft.questions, newDecisionQuestion(draft.nextQuestionId)], nextQuestionId: draft.nextQuestionId + 1,
          error: undefined,
        })}>Add question</Button>
      </fieldset>
      <div className="flex items-center gap-2">
        <Button type="submit" disabled={busy || !selected || !submission.request}>{busy ? 'Deciding…' : 'Run decisions'}</Button>
        {busy && <Button variant="outline" onClick={() => draft.controller?.abort()}>Cancel</Button>}
      </div>
      {submission.error && <p className="text-destructive" role="alert">{submission.error}</p>}
      <InlineError message={draft.error} onDismiss={() => setDecisions({ error: undefined })} />
    </form>
    <section className="glass-card grid min-w-0 gap-3 p-(--card-pad)" aria-labelledby="decision-result-heading">
      <SectionHeading id="decision-result-heading">Decision results</SectionHeading>
      {draft.result ? <>
        <p className="text-secondary-text wrap-anywhere">Runner: {draft.result.runnerId}</p>
        {draft.result.answers.map((answer) => <DecisionResult key={answer.id} answer={answer} />)}
      </> : <p className="text-secondary-text">Answers will appear here.</p>}
    </section>
  </div>;
}
