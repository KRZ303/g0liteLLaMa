import { useMutation, useMutationState, useQuery, useQueryClient, type QueryClient, type UseMutationOptions } from '@tanstack/react-query';
import { useEffect, useEffectEvent, useRef, useState, type ComponentProps, type ReactElement } from 'react';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog';
import { resourceTask } from '@shared/features/resources/resources';
import type { ApiClient } from '@shared/lib/api/client';
import { sanitizeStructuredEvidence, type Task } from '@shared/lib/workspace';
import { createQueries, readTaskCancellationState, refreshAfterLocalChange } from './queries';

type DetailLink = { label: string; href: string };

export const dismissToast = toast.dismiss;

export function toastResult(object: string, result: string, { error = false, detail, link, id }: {
  error?: boolean;
  detail?: string;
  link?: DetailLink;
  id?: string;
} = {}) {
  return (error ? toast.error : toast.success)(`${object} ${result}`, {
    duration: error ? Infinity : 4000,
    closeButton: error,
    id,
    description: detail,
    action: link ? <Link className="text-primary underline" to={link.href}>{link.label}</Link> : undefined,
  });
}

export function feedbackError(error: unknown, fallback: string): string {
  if (!(error instanceof Error) || !error.message) return fallback;
  return String(sanitizeStructuredEvidence(error.message));
}

type LocalChange = Parameters<typeof refreshAfterLocalChange>[1];

interface FeedbackMutation<Variables, Result> {
  request: (variables: Variables) => Promise<Result>;
  object: string | ((variables: Variables) => string);
  success: string;
  failure: string;
  change?: LocalChange;
  link?: DetailLink;
  mutationKey?: readonly unknown[];
}

export function feedbackMutationOptions<Variables, Result>(client: QueryClient, {
  request, object, success, failure, change, link, mutationKey,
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
      toastResult(typeof object === 'string' ? object : object(variables), failure, { error: true, detail: feedbackError(error, '') || undefined, link });
    },
  };
}

export function useFeedbackMutation<Variables, Result>(options: FeedbackMutation<Variables, Result>) {
  return useMutation(feedbackMutationOptions(useQueryClient(), options));
}

export function InlineError({ message, onDismiss }: { message?: string; onDismiss: () => void }) {
  if (!message) return null;
  return (
    <div className="flex items-center gap-2 text-sm text-destructive">
      <span role="alert">{message}</span>
      <Button variant="ghost" size="xs" onClick={onDismiss}>Dismiss error</Button>
    </div>
  );
}

export function ConfirmDialog({ open, onOpenChange, title, effect, confirm, onConfirm, trigger, confirmationText }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  effect: string;
  confirm: string;
  onConfirm: () => Promise<unknown> | void;
  trigger?: ReactElement;
  confirmationText?: string;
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
      setError(feedbackError(cause, 'The request failed. Try again.'));
    }
    operation.current = false;
    setPending(false);
  }

  return (
    <Dialog open={open} onOpenChange={changeOpen} disablePointerDismissal={pending}>
      {trigger && <DialogTrigger render={trigger} />}
      <DialogContent showCloseButton={false} initialFocus={cancelButton}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{effect}</DialogDescription>
        </DialogHeader>
        {confirmationText && <Field>
          <FieldLabel htmlFor="dialog-confirmation">Type {confirmationText}</FieldLabel>
          <Input id="dialog-confirmation" autoComplete="off" disabled={pending} value={typed}
            onChange={(event) => setTyped(event.target.value)} />
        </Field>}
        <InlineError message={error} onDismiss={() => setError(undefined)} />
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

export function useTaskProgress(id: string | undefined, api: ApiClient, identity?: TaskIdentity) {
  const queries = createQueries(api);
  const { data: listedTask } = useQuery({
    ...queries.tasks,
    enabled: id !== undefined,
    select: ({ items }) => items.find((task) => task.id === id),
  });
  const { data: fetchedTask } = useQuery({
    ...queries.task(id ?? ''),
    enabled: id !== undefined && listedTask === undefined,
  });
  const task = listedTask ?? fetchedTask;

  return {
    task,
    state: task?.status,
    percent: task?.progress?.percent,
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
        <span className="text-xs text-muted-foreground">{value === undefined ? '' : `${value}%`}{value !== undefined && message ? ' · ' : ''}{message}</span>
      )}
    </div>
  );
}

export function TaskButton({ api, object, start, change, link, disabled, children, taskIdentity, alreadyAvailable, ...buttonProps }: Omit<
  ComponentProps<typeof Button>, 'type' | 'onClick'
> & {
  api: ApiClient;
  object: string;
  start: () => Promise<{ taskId: string }>;
  change?: LocalChange;
  link?: DetailLink;
  taskIdentity?: { kind: Task['kind']; statePath: string };
  alreadyAvailable?: boolean;
}) {
  const launch = useFeedbackMutation({ request: start, object, success: 'task accepted.', failure: 'task could not start.', change, link });
  const observed = useQuery({
    ...createQueries(api).tasks,
    enabled: taskIdentity !== undefined,
    select: ({ items }) => taskIdentity && resourceTask(
      items.filter(({ kind }) => kind === taskIdentity.kind), taskIdentity.statePath,
    ),
  });
  const acceptedId = launch.data?.taskId;
  const id = isActiveTask(observed.data) ? observed.data?.id : acceptedId ?? observed.data?.id;
  const { state, percent, message, cancel, cancelling, error: cancelError, dismissError } = useTaskProgress(id, api, taskIdentity);
  const active = id !== undefined && (state === undefined || isActiveTask({ status: state }));
  const reported = useRef<string>(undefined);

  const reportCompletion = useEffectEvent((status: string) => {
    toastResult(object, `task ${status}.`, { error: status === 'failed', detail: status === 'failed' ? message : undefined, link });
  });
  useEffect(() => {
    if (id === undefined || id !== acceptedId || reported.current === id ||
        (state !== 'completed' && state !== 'failed' && state !== 'cancelled')) return;
    reported.current = id;
    reportCompletion(state);
  }, [acceptedId, id, state]);

  const [dismissedTask, setDismissedTask] = useState<string>();
  const startError = launch.isError ? feedbackError(launch.error, 'The task could not start. Try again.') : undefined;
  const taskError = state === 'failed' && dismissedTask !== id ? message ?? 'The task failed.' : undefined;

  if (alreadyAvailable && !active && !launch.isPending && !startError && !cancelError && !taskError) return null;

  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-2">
        <Button {...buttonProps}
          disabled={disabled || alreadyAvailable || launch.isPending || active || (taskIdentity !== undefined && observed.isPending)}
          onClick={() => launch.mutate()}>
          {children}
        </Button>
        {active && <>
          <TaskProgress percent={percent} message={message ?? 'Starting…'} />
          <Button variant="outline" size="sm" disabled={cancelling} onClick={cancel}>{cancelling ? 'Cancelling…' : 'Cancel'}</Button>
        </>}
      </div>
      <InlineError message={startError ?? cancelError ?? taskError} onDismiss={() => {
        if (startError) launch.reset();
        else if (cancelError) dismissError();
        else setDismissedTask(id);
      }} />
    </div>
  );
}
