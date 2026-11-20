import { useLayoutEffect, useRef, useState, type ComponentProps } from 'react';
import {
  chatReasoningEffortPatch,
  type ChatSession,
} from '@shared/features/chat/chat';
import { Field, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { InlineError } from './feedback';

const numberFields = [
  { key: 'temperature', label: 'Temperature', min: 0, max: 2, step: 0.05 },
  { key: 'topP', label: 'Top P', min: 0, max: 1, step: 0.05 },
  { key: 'topK', label: 'Top K', min: 1, step: 1, error: 'Top K must be a positive integer.' },
  { key: 'seed', label: 'Seed', min: 0, step: 1, error: 'Seed must be a non-negative integer.' },
  { key: 'maxTokens', label: 'Max tokens', min: 1, step: 1, error: 'Max tokens must be a positive integer.' },
] as const;

function parseChatNumber(field: (typeof numberFields)[number], text: string, badInput: boolean) {
  if (text.trim() === '' && !badInput) return { value: null };
  const number = badInput ? Number.NaN : Number(text);
  if ('error' in field) {
    return Number.isSafeInteger(number) && number >= field.min ? { value: number } : { error: field.error };
  }
  return { value: Number.isFinite(number) ? Math.min(field.max, Math.max(field.min, number)) : null };
}

const reasoningEfforts = [
  ['none', 'None'], ['minimal', 'Minimal'], ['low', 'Low'],
  ['medium', 'Medium'], ['high', 'High'], ['xhigh', 'Extra high'],
] as const;

let generationScrollTop = 0;

export function ChatTextarea(props: ComponentProps<typeof Textarea>) {
  return <Textarea {...props}
    className="block field-sizing-fixed min-h-(--control-height) max-h-48 resize-y rounded-[var(--radius-control)] border-border bg-(--well-bg) px-2.5 py-1.5 [font:inherit] focus-visible:[--focus-outline:1px_none_var(--accent)] focus-visible:border-[color:var(--accent)] disabled:bg-(--well-bg) disabled:opacity-100 md:[font:inherit] dark:bg-(--well-bg) dark:disabled:bg-(--well-bg)"
  />;
}

export function ChatGeneration({ session, runtime, onEdit, errors, dismissError }: {
  session: ChatSession;
  runtime?: string;
  onEdit: (patch: Record<string, unknown>) => void;
  errors?: Record<string, string | undefined>;
  dismissError: (field: string) => void;
}) {
  const scroll = useRef<HTMLElement>(null);
  const [invalid, setInvalid] = useState<Record<string, { text: string; error: string }>>({});
  useLayoutEffect(() => {
    if (scroll.current) scroll.current.scrollTop = generationScrollTop;
  }, []);
  const feedback = (field: string, id: string) => errors?.[field] && (
    <div id={`${id}-save-error`}>
      <InlineError message={errors[field]} onDismiss={() => dismissError(field)} />
    </div>
  );
  const describedBy = (field: string, id: string) => errors?.[field] ? `${id}-save-error` : undefined;
  const effortItems = [
    { value: '', label: `Default · ${session.thinking ? 'high' : 'none'}` },
    ...reasoningEfforts.map(([value, label]) => ({ value, label })),
  ];

  return (
    <aside ref={scroll} className="glass-card flex min-h-0 min-w-0 flex-col gap-3 overflow-auto p-(--card-pad)"
      aria-labelledby="chat-generation-heading"
      onScroll={(event) => { generationScrollTop = event.currentTarget.scrollTop; }}>
      <h2 id="chat-generation-heading" className="font-display text-base font-semibold">Generation</h2>
      <FieldGroup className="gap-3">
        <Field data-invalid={!!errors?.systemPrompt}>
          <FieldLabel htmlFor="chat-system-prompt">System prompt</FieldLabel>
          <ChatTextarea id="chat-system-prompt" rows={4} value={session.systemPrompt}
            aria-invalid={!!errors?.systemPrompt} aria-describedby={describedBy('systemPrompt', 'chat-system-prompt')}
            onChange={(event) => onEdit({ systemPrompt: event.currentTarget.value })} />
          {feedback('systemPrompt', 'chat-system-prompt')}
        </Field>
        <div className="grid grid-cols-2 gap-3">
          {numberFields.map((field) => {
            const id = `chat-${field.key}`;
            const draftKey = `${session.id}:${field.key}`;
            const draft = invalid[draftKey];
            return (
              <Field key={field.key} data-invalid={!!draft || !!errors?.[field.key]}
                className={field.key === 'maxTokens' ? 'col-span-2' : undefined}>
                <FieldLabel htmlFor={id}>{field.label}</FieldLabel>
                <Input id={id} type="number" min={field.min} max={'max' in field ? field.max : undefined}
                  step={field.step} value={draft?.text ?? session[field.key] ?? ''} placeholder="Default"
                  aria-invalid={!!draft || !!errors?.[field.key]}
                  aria-describedby={draft ? `${id}-error` : describedBy(field.key, id)}
                  onChange={(event) => {
                    const input = event.currentTarget;
                    const parsed = parseChatNumber(field, input.value, input.validity.badInput);
                    if (parsed.error) {
                      setInvalid((current) => ({ ...current, [draftKey]: { text: input.value, error: parsed.error } }));
                    } else {
                      if (draft) setInvalid((current) => {
                        const next = { ...current };
                        delete next[draftKey];
                        return next;
                      });
                      onEdit({ [field.key]: parsed.value });
                    }
                  }} />
                {draft ? <FieldError id={`${id}-error`}>{draft.error}</FieldError> : feedback(field.key, id)}
              </Field>
            );
          })}
        </div>
        <div>
          <Field orientation="horizontal" data-invalid={!!errors?.stream}>
            <Checkbox id="chat-streaming" checked={session.stream} aria-labelledby="chat-streaming-label"
              aria-invalid={!!errors?.stream} aria-describedby={describedBy('stream', 'chat-streaming')}
              onCheckedChange={(stream) => onEdit({ stream })} />
            <FieldLabel id="chat-streaming-label" htmlFor="chat-streaming">Streaming</FieldLabel>
          </Field>
          {feedback('stream', 'chat-streaming')}
        </div>
        {runtime === 'litert' ? (
          <Field data-invalid={!!errors?.reasoningEffort}>
            <FieldLabel id="chat-reasoning-effort-label" htmlFor="chat-reasoning-effort">Reasoning effort</FieldLabel>
            <Select items={effortItems} value={session.reasoningEffort}
              onValueChange={(effort) => {
                if (effort !== null && effort !== session.reasoningEffort) onEdit(chatReasoningEffortPatch(effort));
              }}>
              <SelectTrigger id="chat-reasoning-effort" aria-labelledby="chat-reasoning-effort-label"
                aria-invalid={!!errors?.reasoningEffort} aria-describedby={describedBy('reasoningEffort', 'chat-reasoning-effort')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {effortItems.map(({ value, label }) => <SelectItem key={value} value={value}>{label}</SelectItem>)}
                </SelectGroup>
              </SelectContent>
            </Select>
            {feedback('reasoningEffort', 'chat-reasoning-effort')}
          </Field>
        ) : (
          <div>
            <Field orientation="horizontal" data-invalid={!!errors?.thinking}>
              <Checkbox id="chat-thinking" checked={session.thinking} aria-labelledby="chat-thinking-label"
                aria-invalid={!!errors?.thinking} aria-describedby={describedBy('thinking', 'chat-thinking')}
                onCheckedChange={(thinking) => onEdit({ thinking })} />
              <FieldLabel id="chat-thinking-label" htmlFor="chat-thinking">Thinking</FieldLabel>
            </Field>
            {feedback('thinking', 'chat-thinking')}
          </div>
        )}
      </FieldGroup>
    </aside>
  );
}
