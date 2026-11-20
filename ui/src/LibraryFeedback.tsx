import { useEffect, useEffectEvent, useRef } from 'react';
import { Button } from '@/components/ui/button';
import { resourceTaskActive } from '@shared/features/resources/resources';
import type { ApiClient } from '@shared/lib/api/client';
import type { Task } from '@shared/lib/workspace';
import { feedbackError, InlineError, TaskProgress, toastResult, useTaskProgress } from './feedback';

export function LibraryQueryError({ error, message, retry }: { error: unknown; message: string; retry: () => unknown }) {
  if (!error) return null;
  return <div className="glass-card flex items-center justify-between gap-2 p-3">
    <p role="alert" className="text-destructive">{feedbackError(error, message)}</p>
    <Button variant="outline" size="sm" onClick={() => void retry()}>Retry</Button>
  </div>;
}

export function useLibraryTask(api: ApiClient, observed: Task | undefined, acceptedId?: string, object?: string) {
  const id = resourceTaskActive(observed) ? observed?.id : acceptedId ?? observed?.id;
  const progress = useTaskProgress(id, api);
  const active = id !== undefined && (progress.state === undefined || resourceTaskActive(progress.task));
  const reported = useRef<string>(undefined);

  const report = useEffectEvent((state: string) => {
    if (object) toastResult(object, `task ${state}.`, {
      error: state === 'failed', detail: state === 'failed' && progress.message ? feedbackError(new Error(progress.message), '') : undefined,
    });
  });
  useEffect(() => {
    const state = progress.state;
    if (object === undefined || id === undefined || id !== acceptedId || id === reported.current ||
        (state !== 'completed' && state !== 'failed' && state !== 'cancelled')) return;
    reported.current = id;
    report(state);
  }, [acceptedId, id, object, progress.state]);
  return { ...progress, id, active };
}

type OperationProgress = ReturnType<typeof useLibraryTask>;

export function LibraryTaskProgress({ progress }: { progress: OperationProgress }) {
  return <div className="grid gap-1">
    <div className="flex items-center gap-3">
      <TaskProgress percent={progress.percent} message={progress.message || 'Starting…'} />
      <LibraryCancel progress={progress} />
    </div>
    <InlineError message={progress.error} onDismiss={progress.dismissError} />
  </div>;
}

export function LibraryCancel({ progress }: { progress: OperationProgress }) {
  return <Button variant="outline" size="sm" disabled={progress.id === undefined || progress.cancelling}
    onClick={progress.cancel}>{progress.cancelling ? 'Cancelling…' : 'Cancel'}</Button>;
}
