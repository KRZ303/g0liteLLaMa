import { useMutation, useMutationState, useQuery, useQueryClient, type QueryClient, type UseMutationOptions } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useId, useRef, useState, type ComponentProps, type ReactElement } from 'react';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { create } from 'zustand';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog';
import { resourceTask } from '@/features/resources/resources';
import { ApiError, type ApiClient } from '@/lib/api/client';
import { sanitizeStructuredEvidence, type Task } from '@/lib/workspace';
import { useActivityPanel } from './activity-store';
import { createQueries, readTaskCancellationState, refreshAfterLocalChange } from './queries';

type DetailLink = { label: string; href: string };

export const dismissToast = toast.dismiss;

function showOutput(source: string, onShowOutput?: () => void) {
  onShowOutput?.();
  useActivityPanel.getState().showOutput(source);
}

export function toastResult(object: string, result: string, { error = false, detail, link, id, outputSource, onShowOutput }: {
  error?: boolean;
  detail?: string;
  link?: DetailLink;
  id?: string;
  outputSource?: string;
  onShowOutput?: () => void;
} = {}) {
  return (error ? toast.error : toast.success)(`${object} ${result}`, {
    duration: error ? Infinity : 4000,
    closeButton: error,
    id,
    description: detail,
    action: error && outputSource !== undefined ? { label: 'Show output', onClick: () => showOutput(outputSource, onShowOutput) }
      : link ? <Link className="text-primary underline" to={link.href}>{link.label}</Link> : undefined,
  });
}

export function feedbackError(error: unknown, fallback: string): string {
  if (!(error instanceof Error) || !error.message) return fallback;
  const detail = String(sanitizeStructuredEvidence(error.message));
  return fallback && fallback !== detail ? `${fallback}\n${detail}` : detail;
}

type TaskNotice = { object: string; outputSource?: string; onShowOutput?: () => void };

const useTaskNotices = create<{
  reported: ReadonlySet<string>;
  tracked: ReadonlyMap<string, TaskNotice>;
}>(() => ({ reported: new Set(), tracked: new Map() }));

export function reportTaskNotice(id: string, object: string, status: string | undefined, detail?: string, outputSource?: string) {
  if (status !== 'completed' && status !== 'failed' && status !== 'cancelled') return false;
  const { reported, tracked } = useTaskNotices.getState();
  if (reported.has(id)) return true;
  useTaskNotices.setState({ reported: new Set(reported).add(id) });
  toastResult(object, `task ${status}.`, {
    error: status === 'failed',
    detail: status === 'failed' && detail ? feedbackError(new Error(detail), '') : undefined,
    id: `library-task-${id}`,
    outputSource,
    onShowOutput: tracked.get(id)?.onShowOutput,
  });
  return true;
}

export function trackTaskNotice(taskId: string, object: string, outputSource?: string, onShowOutput?: () => void) {
  useTaskNotices.setState(({ tracked }) => ({ tracked: new Map(tracked).set(taskId, { object, outputSource, onShowOutput }) }));
}

export function useTrackedTaskNotices(tasks: readonly Task[]) {
  const tracked = useTaskNotices((state) => state.tracked);
  useEffect(() => {
    if (tracked.size === 0) return;
    const finished: string[] = [];
    for (const task of tasks) {
      const notice = tracked.get(task.id);
      if (notice && reportTaskNotice(task.id, notice.object, task.status, task.error, notice.outputSource)) finished.push(task.id);
    }
    if (finished.length === 0) return;
    useTaskNotices.setState((state) => {
      const remaining = new Map(state.tracked);
      for (const id of finished) remaining.delete(id);
      return { tracked: remaining };
    });
  }, [tracked, tasks]);
}

type LocalChange = Parameters<typeof refreshAfterLocalChange>[1];

interface FeedbackMutation<Variables, Result> {
  request: (variables: Variables) => Promise<Result>;
  object: string | ((variables: Variables) => string);
  success: string;
  failure: string;
  change?: LocalChange;
  link?: DetailLink;
  failureOutputSource?: string | ((variables: Variables) => string | undefined);
  onShowOutput?: () => void;
  mutationKey?: readonly unknown[];
}

export function feedbackMutationOptions<Variables, Result>(client: QueryClient, {
  request, object, success, failure, change, link, failureOutputSource, onShowOutput, mutationKey,
}: FeedbackMutation<Variables, Result>): UseMutationOptions<Result, Error, Variables> {
  return {
    mutationKey,
    mutationFn: request,
    networkMode: 'always',
    onSuccess: (_data, variables) => {
      toastResult(typeof object === 'string' ? object : object(variables), success, { link });
      if (change !== undefined) void refreshAfterLocalChange(client, change);
    },
    onError: (error, variables) => {
      toastResult(typeof object === 'string' ? object : object(variables), failure, {
        error: true, detail: feedbackError(error, '') || undefined, link,
        outputSource: typeof failureOutputSource === 'function' ? failureOutputSource(variables) : failureOutputSource,
        onShowOutput,
      });
    },
  };
}

export function useFeedbackMutation<Variables, Result>(options: FeedbackMutation<Variables, Result>) {
  return useMutation(feedbackMutationOptions(useQueryClient(), options));
}

export function InlineError({ message, detail, onDismiss, outputSource, onShowOutput }: {
  message?: string; detail?: string; onDismiss?: () => void; outputSource?: string; onShowOutput?: () => void;
}) {
  if (!message) return null;
  const line = message.indexOf('\n');
  const title = line === -1 ? message : message.slice(0, line);
  const body = detail ?? (line === -1 ? undefined : message.slice(line + 1));
  return (
    <div className="flex min-w-0 items-start gap-2 text-sm text-destructive">
      <div role="alert" className="min-w-0 flex-1 wrap-anywhere">
        <p>{title}</p>
        {body && <InlineErrorDetail key={body} detail={String(sanitizeStructuredEvidence(body))} />}
        {outputSource !== undefined && <Button variant="link" size="xs" className="px-0 text-destructive"
          onClick={() => showOutput(outputSource, onShowOutput)}>Show output</Button>}
      </div>
      {onDismiss && <Button variant="ghost" size="xs" onClick={onDismiss}>Dismiss error</Button>}
    </div>
  );
}

function InlineErrorDetail({ detail }: { detail: string }) {
  const content = useRef<HTMLParagraphElement>(null);
  const id = useId();
  const [expanded, setExpanded] = useState(false);
  const [clipped, setClipped] = useState(false);
  useEffect(() => {
    const element = content.current;
    if (!element || expanded) return;
    const observer = new ResizeObserver(() => setClipped(element.scrollHeight > element.clientHeight));
    observer.observe(element);
    return () => observer.disconnect();
  }, [expanded]);

  return <>
    <p id={id} ref={content} className={expanded ? 'whitespace-pre-wrap' : 'line-clamp-3 whitespace-pre-wrap'}>{detail}</p>
    {(clipped || expanded) && <Button variant="link" size="xs" className="px-0 text-destructive"
      aria-expanded={expanded} aria-controls={id} onClick={() => setExpanded(!expanded)}>
      {expanded ? 'Show less' : 'Show more'}
    </Button>}
  </>;
}

export function ConfirmDialog({ open, onOpenChange, title, effect, confirm, onConfirm, trigger, confirmationText, failureMessage, outputSource }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  effect: string;
  confirm: string;
  onConfirm: () => Promise<unknown> | void;
  trigger?: ReactElement;
  confirmationText?: string;
  failureMessage?: string;
  outputSource?: string;
}) {
  const cancelButton = useRef<HTMLButtonElement>(null);
  const operation = useRef(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();
  const [typed, setTyped] = useState('');
  const confirmed = confirmationText === undefined || typed === confirmationText;

  function changeOpen(next: boolean) {
    if (operation.current) return;
    setError(undefined);
    setTyped('');
    onOpenChange(next);
  }

  async function confirmAction() {
    if (operation.current || !confirmed) return;
    operation.current = true;
    setPending(true);
    setError(undefined);
    try {
      await onConfirm();
      setTyped('');
      onOpenChange(false);
    } catch (cause) {
      setError(feedbackError(cause, failureMessage ?? 'The request failed. Try again.'));
    }
    operation.current = false;
    setPending(false);
  }

  return (
    <Dialog open={open} onOpenChange={changeOpen} disablePointerDismissal={pending}>
      {trigger && <DialogTrigger render={trigger} />}
      <DialogContent showCloseButton={false} initialFocus={cancelButton} className="max-h-[calc(100dvh-3rem)] overflow-y-auto wrap-anywhere">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{effect}</DialogDescription>
        </DialogHeader>
        {confirmationText && <Field>
          <FieldLabel htmlFor="dialog-confirmation">Type {confirmationText}</FieldLabel>
          <Input id="dialog-confirmation" autoComplete="off" disabled={pending} value={typed}
            onChange={(event) => setTyped(event.target.value)} />
        </Field>}
        <InlineError message={error} onDismiss={() => setError(undefined)} outputSource={outputSource}
          onShowOutput={() => changeOpen(false)} />
        <DialogFooter>
          <DialogClose disabled={pending} render={<Button ref={cancelButton} variant="outline" />}>Cancel</DialogClose>
          <Button variant="destructive" disabled={pending || !confirmed} onClick={confirmAction}>{confirm}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function isActiveTask(task?: Pick<Task, 'status'>): boolean {
  return task?.status === 'pending' || task?.status === 'running';
}

type TaskIdentity = Pick<Task, 'kind' | 'statePath'>;

export function useTaskCancellation(id: string | undefined, api: ApiClient, task?: TaskIdentity) {
  const client = useQueryClient();
  const mutationKey = ['task-cancel', id] as const;
  const filters = { mutationKey, exact: true };
  const status = useMutationState({ filters, select: ({ state }) => state.status }).at(-1);
  const mutation = useFeedbackMutation({
    mutationKey,
    request: (taskId: string) => api.request(`/g0litellama/v1/tasks/${encodeURIComponent(taskId)}/cancel`, { method: 'POST' }),
    object: [task?.kind || 'Task', task?.statePath].filter(Boolean).join(' '),
    success: 'cancellation requested.',
    failure: 'cancellation failed.',
    change: 'taskCancellation',
  });

  function cancel() {
    if (id === undefined) return;
    // A task can show a Cancel button on its original control and in Activity.
    const latest = readTaskCancellationState(client, mutationKey);
    if (latest !== 'pending' && latest !== 'success') mutation.mutate(id);
  }

  return {
    cancel,
    cancelling: status === 'pending' || status === 'success',
    error: mutation.isError ? feedbackError(mutation.error, 'Cancellation failed. Try again.') : undefined,
    dismissError: mutation.reset,
  };
}

export function taskProgressSource(listedTask: Task | undefined, individual: { data?: Task; error: Error | null }) {
  const taskMissing = listedTask === undefined && individual.error instanceof ApiError && individual.error.status === 404;
  return { task: listedTask ?? (taskMissing ? undefined : individual.data), taskMissing };
}

export function useTaskProgress(id: string | undefined, api: ApiClient, identity?: TaskIdentity) {
  const queries = createQueries(api);
  const { data: listedTask } = useQuery({
    ...queries.tasks,
    enabled: id !== undefined,
    select: ({ items }) => items.find((task) => task.id === id),
  });
  const taskQuery = useQuery({
    ...queries.task(id ?? ''),
    enabled: id !== undefined && listedTask === undefined,
  });
  const { task, taskMissing } = taskProgressSource(listedTask, taskQuery);

  return {
    task,
    taskMissing,
    state: task?.status,
    percent: task?.progress?.indeterminate ? undefined : task?.progress?.percent,
    message: task?.error ?? task?.progress?.message ?? task?.summary,
    ...useTaskCancellation(id, api, task ?? identity),
  };
}

export function TaskProgress({ percent, message }: { percent?: number; message?: string }) {
  const value = percent !== undefined && Number.isFinite(percent) ? Math.min(100, Math.max(0, percent)) : undefined;
  return (
    <div className="flex min-w-20 flex-1 flex-col gap-1">
      <progress
        aria-label="Task progress"
        className="h-1.5 w-full accent-primary [&[value]]:appearance-none [&[value]]:overflow-hidden [&[value]]:rounded-sm [&[value]]:border-0 [&[value]]:bg-[color:var(--border)] [&[value]::-webkit-progress-bar]:bg-[color:var(--border)] [&[value]::-webkit-progress-value]:bg-primary [&[value]::-moz-progress-bar]:bg-primary"
        max={100}
        value={value}
      />
      {(value !== undefined || message) && (
        <span className="text-xs wrap-anywhere text-muted-foreground">{value === undefined ? '' : `${Math.round(value)}%`}{value !== undefined && message ? ' · ' : ''}{message}</span>
      )}
    </div>
  );
}

export function TaskButton({ api, object, start, change, link, disabled, children, taskIdentity, alreadyAvailable, hideActionWhileActive, failureMessage,
  outputSource, onShowOutput, ...buttonProps }: Omit<
  ComponentProps<typeof Button>, 'type' | 'onClick'
> & {
  api: ApiClient;
  object: string;
  start: () => Promise<{ taskId: string }>;
  change?: LocalChange;
  link?: DetailLink;
  taskIdentity?: { kind: Task['kind']; statePath: string };
  alreadyAvailable?: boolean;
  hideActionWhileActive?: boolean;
  failureMessage?: string;
  outputSource?: string;
  onShowOutput?: () => void;
}) {
  const launch = useFeedbackMutation({
    request: async () => {
      const receipt = await start();
      if (outputSource !== undefined) trackTaskNotice(receipt.taskId, object, outputSource, onShowOutput);
      return receipt;
    },
    object, success: 'task accepted.', failure: 'task could not start.', change, link, failureOutputSource: outputSource, onShowOutput,
  });
  const observed = useQuery({
    ...createQueries(api).tasks,
    enabled: taskIdentity !== undefined,
    select: ({ items }) => taskIdentity && resourceTask(
      items.filter(({ kind }) => kind === taskIdentity.kind), taskIdentity.statePath,
    ),
  });
  const acceptedId = launch.data?.taskId;
  const id = isActiveTask(observed.data) ? observed.data?.id : acceptedId ?? observed.data?.id;
  const { state, percent, message, cancel, cancelling, error: cancelError, dismissError, taskMissing } = useTaskProgress(id, api, taskIdentity);
  const active = id !== undefined && !taskMissing && (state === undefined || isActiveTask({ status: state }));
  const pending = active || launch.isPending;
  const reported = useRef<string>(undefined);

  const reportCompletion = useEffectEvent((taskId: string, status: string) => {
    if (outputSource !== undefined) {
      reportTaskNotice(taskId, object, status, message, outputSource);
      return;
    }
    toastResult(object, `task ${status}.`, { error: status === 'failed', detail: status === 'failed' ? message : undefined, link });
  });
  useEffect(() => {
    if (id === undefined || id !== acceptedId || reported.current === id ||
        (state !== 'completed' && state !== 'failed' && state !== 'cancelled')) return;
    reported.current = id;
    reportCompletion(id, state);
  }, [acceptedId, id, state]);

  const [dismissedTask, setDismissedTask] = useState<string>();
  const startError = launch.isError ? feedbackError(launch.error, 'The task could not start. Try again.') : undefined;
  const taskError = state === 'failed' && dismissedTask !== id ? feedbackError(new Error(message), failureMessage ?? 'The task failed.') : undefined;

  if (alreadyAvailable && !active && !launch.isPending && !startError && !cancelError && !taskError) return null;

  return (
    <div className="flex min-w-0 flex-col gap-1" data-task-active={pending || undefined}
      data-task-error={Boolean(startError || cancelError || taskError) || undefined}>
      <div className="flex items-center gap-2">
        {(!hideActionWhileActive || !pending) && <Button {...buttonProps}
          disabled={disabled || alreadyAvailable || launch.isPending || active || (taskIdentity !== undefined && observed.isPending)}
          onClick={() => launch.mutate()}>
          {children}
        </Button>}
        {pending && <>
          <TaskProgress percent={percent} message={message ?? 'Starting…'} />
          <Button variant="outline" size="sm" disabled={!active || cancelling} onClick={cancel}>{cancelling ? 'Cancelling…' : 'Cancel'}</Button>
        </>}
      </div>
      <InlineError message={startError ?? cancelError ?? taskError} outputSource={startError || taskError ? outputSource : undefined}
        onShowOutput={onShowOutput} onDismiss={() => {
        if (startError) launch.reset();
        else if (cancelError) dismissError();
        else setDismissedTask(id);
      }} />
    </div>
  );
}
