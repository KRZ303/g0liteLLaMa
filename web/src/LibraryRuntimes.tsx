import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router';
import { Badge } from '@/components/ui/badge';
import { Button, buttonVariants } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import {
  deleteRuntime, installRuntime, libraryRuntimeCandidates, resourceTask, runtimeInstallAction, runtimePrerequisites, runtimeTaskPath,
  selectRuntime, uvLabels, type RuntimeCandidate, type RuntimeCandidateStatus, type UVState,
} from '@/features/resources/resources';
import { hardwareSummary } from '@/features/setup/setup';
import {
  backendEvidence, backendProbeTask, canProbeBackend, effectiveBackendState, hasBackendOverride, operationLogSource,
  runtimeCheckFailure, setOverride, startBackendProbe, type BackendOverrideAction,
} from '@/features/system/system';
import { ApiError, type ApiClient } from '@/lib/api/client';
import type { BackendReadinessRecord, BackendReadinessState, Task } from '@/lib/workspace';
import { ConfirmDialog, feedbackError, InlineError, trackTaskNotice, useFeedbackMutation } from './feedback';
import {
  LibraryQueryError, LibraryTaskProgress, rememberProbeTask, useLibraryTask, useRememberedProbeBackend,
} from './LibraryFeedback';
import { SectionHeading } from './SectionHeading';
import { createQueries, waitForTaskResult } from './queries';

const runtimeKinds = [
  { id: 'litert', name: 'LiteRT-LM' },
  { id: 'llamacpp', name: 'llama.cpp' },
] as const;
type ProbeTarget = Parameters<typeof startBackendProbe>[1];

const readinessColors: Record<BackendReadinessState, string> = {
  available: 'text-success', likely: 'text-warning', degraded: 'text-warning',
  missing: 'text-destructive', unsupported: 'text-destructive', blocked: 'text-destructive', unknown: 'text-secondary-text',
};

const overrideChoices: { action: BackendOverrideAction; label: string; detail: string }[] = [
  { action: 'clear', label: 'Use detected state', detail: 'The app decides from what it detects and probes.' },
  { action: 'enable', label: 'Force on', detail: 'Offer this backend in New runner even if detection or a probe says no.' },
  { action: 'disable', label: 'Force off', detail: 'Hide this backend from New runner.' },
];

function ReadinessWord({ state }: { state: BackendReadinessState }) {
  return <Badge variant="outline" className={`capitalize ${readinessColors[state]}`}>{state}</Badge>;
}

function CandidateRow({ api, candidate, task, status, canSelect }: {
  api: ApiClient;
  candidate: RuntimeCandidate;
  task?: Task;
  status: RuntimeCandidateStatus;
  canSelect: boolean;
}) {
  const { key, label, platform, version, releaseVersion, installed, unavailableReason, recommended, selected } = candidate;
  const displayVersion = releaseVersion ? `${releaseVersion} (${version})` : version;
  const outputSource = operationLogSource('runtime', key);
  const checkFailure = runtimeCheckFailure(candidate);
  const client = useQueryClient();
  const [removeOpen, setRemoveOpen] = useState(false);
  const closeRemove = () => setRemoveOpen(false);
  const operation = useFeedbackMutation({
    request: async (action: 'install' | 'remove') => {
      const receipt = await (action === 'install' ? installRuntime(api, key) : deleteRuntime(api, key));
      trackTaskNotice(receipt.taskId, label, outputSource, action === 'remove' ? closeRemove : undefined);
      return receipt;
    },
    object: label, success: 'task accepted.', failure: 'task could not start.', change: 'taskStarted',
    failureOutputSource: outputSource, onShowOutput: closeRemove,
  });
  const selection = useFeedbackMutation({
    request: () => selectRuntime(api, key), object: label, success: 'selected.', failure: 'could not be selected.', change: 'runtimeSelection',
    failureOutputSource: outputSource,
  });
  const progress = useLibraryTask(api, task, operation.data?.taskId, label, outputSource);
  const installAction = runtimeInstallAction(candidate);
  const prerequisites = runtimePrerequisites(candidate);

  async function remove() {
    const { taskId } = await operation.mutateAsync('remove');
    const result = await waitForTaskResult(client, api, taskId);
    if (result.status === 'failed') {
      throw new Error(result.error || 'The runtime removal failed.');
    }
    if (result.status === 'cancelled') throw new Error('The runtime removal was cancelled.');
  }

  return <article className="grid grid-cols-1 gap-2 border-b border-(--hairline) pb-3" aria-label={label}>
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="min-w-0">
        <h3 className="font-semibold">{label}</h3>
        <p className="text-xs text-secondary-text">{[platform, displayVersion].filter(Boolean).join(' · ')}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={status === 'Unavailable' ? 'destructive' : 'outline'} className={installed ? 'text-success' : undefined}>{status}</Badge>
        {recommended && <Badge variant="secondary">Recommended</Badge>}
        {selected && <Badge variant="secondary">Selected</Badge>}
      </div>
    </div>
    {unavailableReason && unavailableReason !== checkFailure && <p className="text-secondary-text">{unavailableReason}</p>}
    {prerequisites && prerequisites !== unavailableReason && <p className="text-warning">Install {prerequisites} before installing this runtime.</p>}
    {(progress.active || operation.isPending) && !removeOpen ? <LibraryTaskProgress progress={progress} /> : <div className="flex flex-wrap gap-2">
      {installAction && <Button variant="outline" size="sm" disabled={!!prerequisites || selection.isPending}
        onClick={() => operation.mutate('install')}>{installAction}</Button>}
      {canSelect && <Button variant="outline" size="sm" disabled={selection.isPending}
        onClick={() => selection.mutate()}>Select</Button>}
      {installed && <ConfirmDialog open={removeOpen} onOpenChange={setRemoveOpen} title={`Remove ${label}?`}
        effect={`Exact managed root: ${candidate.targetFolder}. Active managed runners block deletion.`}
        confirm="Remove runtime" onConfirm={remove} failureMessage="The runtime removal failed." outputSource={outputSource}
        trigger={<Button variant="outline" size="sm" className="text-destructive" disabled={selection.isPending}>Remove</Button>} />}
    </div>}
    <InlineError message={operation.error ? feedbackError(operation.error, 'The runtime task could not start.') : undefined}
      onDismiss={operation.reset} outputSource={outputSource} />
    <InlineError message={selection.error ? feedbackError(selection.error, 'The runtime could not be selected.') : undefined}
      onDismiss={selection.reset} outputSource={outputSource} />
    {checkFailure && <InlineError message="The runtime did not pass its check." detail={checkFailure} outputSource={outputSource} />}
    {progress.failureVisible && <InlineError
      message={progress.task?.kind === 'runtimeDelete' ? 'The runtime removal failed.' : 'The runtime installation failed.'}
      detail={progress.message} onDismiss={progress.dismissFailure} outputSource={outputSource} />}
  </article>;
}

function BackendRow({ backend, runtimeInstalled, probeBusy, probeProgress, probeError, onProbe, onDismissProbe,
  overrideBusy, overrideError, onOverride, onDismissOverride }: {
  backend: BackendReadinessRecord;
  runtimeInstalled: boolean;
  probeBusy: boolean;
  probeProgress?: ReturnType<typeof useLibraryTask>;
  probeError?: string;
  onProbe: (backend: ProbeTarget) => void;
  onDismissProbe: () => void;
  overrideBusy: boolean;
  overrideError?: string;
  onOverride: (action: BackendOverrideAction) => void;
  onDismissOverride: () => void;
}) {
  const evidence = backendEvidence(backend);
  const name = backend.backend.toUpperCase();
  const probeable = canProbeBackend(backend);
  return <article aria-label={`${name} backend`} className="grid grid-cols-1 gap-2 border-b border-(--hairline) py-2 last:border-0">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="font-semibold">{name}</h3>
      <div className="flex flex-wrap items-center justify-end gap-2 text-xs text-secondary-text">
        <span className="flex items-center gap-1">Effective <ReadinessWord state={effectiveBackendState(backend)} /></span>
        <span className="flex items-center gap-1">Detected <ReadinessWord state={backend.detectedState} /></span>
        <span className="flex items-center gap-1">Probe <ReadinessWord state={backend.probeState} /></span>
        {hasBackendOverride(backend) && <Badge variant="secondary" className="text-warning">Override active</Badge>}
      </div>
    </div>
    <div className="flex items-start justify-between gap-3">
      <Collapsible className="min-w-0 flex-1">
        <CollapsibleTrigger render={<Button variant="ghost" size="sm" />} className="-ml-2">
          Evidence and recovery <ChevronDown data-icon="inline-end" aria-hidden="true" />
        </CollapsibleTrigger>
        <CollapsibleContent hiddenUntilFound className="grid gap-1 text-sm wrap-anywhere text-secondary-text">
          {backend.reason && <p>{backend.reason}</p>}
          {evidence.sources && <p>Sources · {evidence.sources}</p>}
          {evidence.detected && evidence.detected !== backend.reason && <p>Detected · {evidence.detected}</p>}
          <p>Probe · {evidence.probe}</p>
          {evidence.messages.map((message, index) => <p key={index}>{message}</p>)}
        </CollapsibleContent>
      </Collapsible>
      <div className="flex shrink-0 items-center gap-2">
        {probeable && <Button variant="outline" size="sm" disabled={!runtimeInstalled || probeBusy}
          onClick={() => onProbe(backend)}>Probe</Button>}
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button variant="outline" size="sm" />} disabled={overrideBusy}>
            Override <ChevronDown data-icon="inline-end" aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-max max-w-lg backdrop-blur-md">
            <DropdownMenuGroup>
              {overrideChoices.map(({ action, label, detail }) => <DropdownMenuItem key={action} className="flex-col items-start gap-0.5"
                onClick={() => onOverride(action)}><span>{label}</span><span className="text-xs whitespace-normal text-secondary-text">{detail}</span></DropdownMenuItem>)}
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
    {probeProgress?.active && <LibraryTaskProgress progress={probeProgress} />}
    <InlineError message={probeError} onDismiss={onDismissProbe} outputSource={operationLogSource('probe', backend.backend)} />
    <InlineError message={overrideError} onDismiss={onDismissOverride} />
  </article>;
}

export function LibraryRuntimes({ api, tasks, candidates, uvState }: {
  api: ApiClient;
  tasks: readonly Task[];
  candidates: readonly RuntimeCandidate[];
  uvState: UVState;
}) {
  const queries = createQueries(api);
  const hardware = useQuery(queries.hardware);
  const readiness = useQuery(queries.readiness);
  const probe = useFeedbackMutation({
    request: async (backend: ProbeTarget) => {
      const receipt = await startBackendProbe(api, backend);
      rememberProbeTask(receipt.taskId, backend.backend);
      trackTaskNotice(receipt.taskId, `LiteRT-LM ${backend.backend.toUpperCase()} probe`, operationLogSource('probe', backend.backend));
      return receipt;
    },
    object: ({ backend }) => `LiteRT-LM ${backend.toUpperCase()} probe`, success: 'accepted.', failure: 'could not start.', change: 'taskStarted',
    failureOutputSource: ({ backend }) => operationLogSource('probe', backend),
  });
  const accepted = probe.data?.taskId;
  const observed = backendProbeTask(tasks);
  const submittedBackend = probe.variables?.backend;
  const progress = useLibraryTask(api, observed, accepted, submittedBackend ? `LiteRT-LM ${submittedBackend.toUpperCase()} probe` : undefined,
    submittedBackend ? operationLogSource('probe', submittedBackend) : undefined);
  const observedBackend = useRememberedProbeBackend(progress.id);
  const target = probe.isPending || probe.isError || (accepted !== undefined && progress.id === accepted) ? submittedBackend : observedBackend;
  const probeBusy = probe.isPending || progress.active;
  const override = useFeedbackMutation({
    request: async ({ backend, action }: { backend: BackendReadinessRecord; action: BackendOverrideAction }) => {
      if (!readiness.data) throw new Error('Backend readiness is unavailable.');
      try {
        return await setOverride(api, backend.runtime, backend.backend, action, readiness.data.revision);
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) await readiness.refetch();
        throw error;
      }
    },
    object: ({ backend }) => `${backend.backend.toUpperCase()} override`, success: 'saved.', failure: 'could not be saved.', change: 'backendOverride',
  });
  const summary = hardware.data ? hardwareSummary(hardware.data, true) : 'Loading hardware inventory…';

  return <>
    <LibraryQueryError error={hardware.error} message="Hardware inventory could not be loaded." retry={hardware.refetch} />
    {(hardware.data || hardware.isPending) && <section aria-label="Hardware" className="flex items-center justify-between gap-3">
      <p className="min-w-0 wrap-anywhere">{summary}</p>
      <Link to="/settings/about" className={buttonVariants({ variant: 'outline', size: 'sm' })}>Details</Link>
    </section>}
    <LibraryQueryError error={readiness.error} message="Backend readiness could not be loaded." retry={readiness.refetch} />
    {runtimeKinds.map(({ id, name }) => {
      const { installed, rows } = libraryRuntimeCandidates(candidates, id);
      const backends = readiness.data?.backends.filter(({ runtime }) => runtime === id) ?? [];
      return <section key={id} aria-labelledby={`library-runtime-${id}`} className="grid grid-cols-1 gap-3 border-t border-(--border-strong) pt-4 wrap-anywhere">
        <div className="flex items-center justify-between gap-2">
          <SectionHeading id={`library-runtime-${id}`}>{name}</SectionHeading>
          {id === 'litert' && <p className="text-secondary-text">uv · {uvLabels[uvState]}</p>}
        </div>
        {rows.map(({ candidate, status, canSelect }) => <CandidateRow key={candidate.key} api={api} candidate={candidate}
          task={resourceTask(tasks, runtimeTaskPath(candidate.key))} status={status} canSelect={canSelect} />)}
        {!rows.length && <p className="text-secondary-text">No runtime candidate is available for this host.</p>}
        <div className="grid gap-2" aria-label={`${name} backends`}>
          <h3 className="font-semibold">Backends</h3>
          {!installed && <p className="text-secondary-text">Backends are checked after installation.</p>}
          {readiness.isPending && <p role="status" className="text-secondary-text">Loading backend readiness…</p>}
          {id === 'litert' && target === undefined && progress.active && <LibraryTaskProgress progress={progress} />}
          {id === 'litert' && target === undefined && progress.failureVisible && <InlineError message="The probe failed."
            detail={progress.message} onDismiss={progress.dismissFailure} />}
          {backends.map((backend) => {
            const ownsProbe = id === 'litert' && backend.backend === target;
            const ownsOverride = override.variables?.backend.key === backend.key;
            return <BackendRow key={backend.key} backend={backend} runtimeInstalled={installed > 0}
              probeBusy={probeBusy} probeProgress={ownsProbe ? { ...progress, active: probeBusy } : undefined}
              probeError={ownsProbe ? probe.error ? feedbackError(probe.error, 'The probe could not start.') :
                progress.failureVisible ? feedbackError(new Error(progress.message), 'The probe failed.') : undefined : undefined}
              onProbe={probe.mutate} onDismissProbe={() => {
                if (progress.failureVisible) progress.dismissFailure();
                probe.reset();
              }}
              overrideBusy={override.isPending || readiness.isFetching}
              overrideError={ownsOverride && override.error ? feedbackError(override.error, 'The override could not be saved.') : undefined}
              onOverride={(action) => override.mutate({ backend, action })} onDismissOverride={override.reset} />;
          })}
        </div>
      </section>;
    })}
  </>;
}
