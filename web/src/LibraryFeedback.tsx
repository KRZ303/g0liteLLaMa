import { useEffect, useRef } from 'react';
import { create } from 'zustand';
import { Button } from '@/components/ui/button';
import { libraryTaskActive, libraryTaskId, type RuntimeCandidate } from '@/features/resources/resources';
import { operationLogSource, runtimeCheckFailure, type startBackendProbe } from '@/features/system/system';
import type { ApiClient } from '@/lib/api/client';
import type { Task } from '@/lib/workspace';
import { feedbackError, InlineError, reportTaskNotice, TaskProgress, toastResult, useTaskProgress } from './feedback';
import { closeNewRunner } from './new-runner-draft';

type ProbeBackend = Parameters<typeof startBackendProbe>[1]['backend'];

const useLibraryTaskReceipts = create<{
  dismissed: ReadonlySet<string>;
  probes: ReadonlyMap<ProbeBackend, string>;
}>(() => ({ dismissed: new Set(), probes: new Map() }));

export function rememberProbeTask(taskId: string, backend: ProbeBackend) {
  useLibraryTaskReceipts.setState(({ probes }) => ({ probes: new Map(probes).set(backend, taskId) }));
}

export function useRememberedProbeBackend(taskId: string | undefined) {
  return useLibraryTaskReceipts(({ probes }) => [...probes].find(([, id]) => id === taskId)?.[0]);
}

export function useRuntimeCheckNotices(candidates: readonly RuntimeCandidate[] | undefined) {
  const previous = useRef(new Map<string, string>());
  useEffect(() => {
    if (candidates === undefined) return;
    const failures = new Map<string, string>();
    for (const candidate of candidates) {
      const diagnostic = runtimeCheckFailure(candidate);
      if (!diagnostic) continue;
      failures.set(candidate.key, diagnostic);
      if (previous.current.get(candidate.key) === diagnostic) continue;
      toastResult(candidate.label, 'check failed.', {
        error: true, detail: feedbackError(new Error(diagnostic), ''), id: `runtime-check-${candidate.key}`,
        outputSource: operationLogSource('runtime', candidate.key),
        onShowOutput: closeNewRunner,
      });
    }
    previous.current = failures;
  }, [candidates]);
}

export function LibraryQueryError({ error, message, retry }: { error: unknown; message: string; retry: () => unknown }) {
  if (!error) return null;
  return <div className="glass-card flex items-start justify-between gap-2 p-3">
    <InlineError message={message} detail={feedbackError(error, '')} />
    <Button variant="outline" size="sm" onClick={() => void retry()}>Retry</Button>
  </div>;
}

export function useLibraryTask(api: ApiClient, observed: Task | undefined, acceptedId?: string, object?: string, outputSource?: string) {
  const id = libraryTaskId(observed, acceptedId);
  const progress = useTaskProgress(id, api);
  const active = libraryTaskActive(id, progress.task, progress.taskMissing);
  const dismissed = useLibraryTaskReceipts(({ dismissed }) => id !== undefined && dismissed.has(id));
  function dismissFailure() {
    if (id !== undefined) useLibraryTaskReceipts.setState(({ dismissed }) => ({ dismissed: new Set(dismissed).add(id) }));
  }

  useEffect(() => {
    if (object !== undefined && id !== undefined && id === acceptedId) {
      reportTaskNotice(id, object, progress.state, progress.message, outputSource);
    }
  }, [acceptedId, id, object, progress.state, progress.message, outputSource]);
  return { ...progress, id, active, failureVisible: progress.state === 'failed' && !dismissed, dismissFailure };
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
