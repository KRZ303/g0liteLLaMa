import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { ApiClient } from '@/lib/api/client';
import { InlineError, TaskProgress, useTaskCancellation } from './feedback';
import { runnerActionText, type RunnerActions } from './runner-actions';

export function RunnerBadge({ value, kind }: { value: string; kind?: 'state' | 'health' }) {
  return <Badge variant="outline" data-value={value}
    className={cn(
      'inline-block h-auto w-auto max-w-full truncate rounded-sm border-current px-[5px] py-px align-middle font-mono text-[11px] leading-[normal] font-normal text-secondary-text transition-none',
      'data-[value=running]:text-success data-[value=healthy]:text-success data-[value=starting]:text-warning data-[value=degraded]:text-warning data-[value=failed]:text-danger data-[value=unavailable]:text-danger',
    )}
    aria-label={`${kind === 'health' ? 'Health' : 'State'}: ${value}`}>{value}</Badge>;
}

export function RunnerSourceBadge() {
  return <Badge variant="secondary" className="h-auto rounded-sm px-[5px] py-px text-[11px] font-normal">File-sourced</Badge>;
}

export function RunnerProgress({ api, actions, id }: { api: ApiClient; actions: RunnerActions; id: string }) {
  const operation = actions.operations.get(id);
  const task = actions.taskFor(id);
  const taskId = operation?.status === 'pending' ? operation.taskId ?? task?.id : task?.id;
  const { cancel, cancelling, error, dismissError } = useTaskCancellation(taskId, api, task ?? {
    kind: 'runnerStart', statePath: `runners.${id}.start`,
  });
  const message = task?.progress?.message ?? (operation ? runnerActionText[operation.action].pending : 'Runner operation in progress…');
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-2">
        <TaskProgress percent={task?.progress?.percent} message={message} />
        {taskId && <Button variant="outline" size="xs" disabled={cancelling} onClick={cancel}>{cancelling ? 'Cancelling…' : 'Cancel task'}</Button>}
      </div>
      <InlineError message={error} onDismiss={dismissError} />
    </div>
  );
}
