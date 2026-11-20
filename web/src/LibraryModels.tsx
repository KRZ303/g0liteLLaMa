import { useMutationState } from '@tanstack/react-query';
import { ChevronDown } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { NativeSelect } from '@/components/ui/native-select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import {
  deleteModel, downloadModel, formatBytes, libraryModelDownloads, libraryModelState, modelDownloadFailure, modelDownloadTaskId,
  modelFailureReason, modelMatches, modelNoteDeadline, modelRunners, modelStates, modelTaskPath, modelVerificationWarning,
  resourceTask, type TaskMutation,
} from '@/features/resources/resources';
import { runnerRoleLabel } from '@/features/runners/runners';
import type { ApiClient } from '@/lib/api/client';
import type { Model, Runner, Task } from '@/lib/workspace';
import { ConfirmDialog, feedbackError, InlineError, TaskProgress, trackTaskNotice, useFeedbackMutation } from './feedback';
import { LibraryCancel, useLibraryTask } from './LibraryFeedback';
import { SectionHeading } from './SectionHeading';

const downloadKey = ['library-model-download'] as const;
const runtimeNames: Record<string, string> = { llamacpp: 'llama.cpp', litert: 'LiteRT-LM' };

function FinishedNote({ task }: { task?: Task }) {
  const deadline = modelNoteDeadline(task);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (deadline === undefined || deadline <= now) return;
    const timer = setTimeout(() => setNow(Date.now()), Math.max(0, deadline - Date.now()));
    return () => clearTimeout(timer);
  }, [deadline, now]);
  if (!task || deadline === undefined || deadline <= now || task.status === 'failed') return null;
  return <p className="text-xs text-secondary-text">{task.status === 'completed' ? 'Download completed.' : 'Download cancelled.'}</p>;
}

interface ModelRowState {
  model: Model;
  task?: Task;
  taskId?: string;
  pending: boolean;
  error?: Error;
  huggingFace: boolean;
}

function ModelRow({ api, row, runners, start }: {
  api: ApiClient;
  row: ModelRowState;
  runners?: readonly Runner[];
  start: () => void;
}) {
  const { model, task, taskId, pending, error, huggingFace } = row;
  const name = model.filename || model.id;
  const progress = useLibraryTask(api, task, taskId);
  const state = libraryModelState(model, progress.task, pending || progress.active, Boolean(error));
  const status = modelStates[state];
  const using = modelRunners(model, runners ?? []).map(({ id }) => id).join(', ');
  const [confirmOpen, setConfirmOpen] = useState(false);
  const remove = useFeedbackMutation({
    request: () => deleteModel(api, model.id), object: name, success: 'deleted.', failure: 'could not be deleted.', change: 'modelDelete',
  });
  const size = model.sizeBytes || model.bytesDownloaded;
  const warning = modelVerificationWarning(model);
  const reason = modelDownloadFailure(model.lastError, progress.task, error?.message);
  const safeReason = reason && feedbackError(new Error(reason), '');
  const deleteEffect = [model.targetPath && `Exact managed artifact: ${model.targetPath}.`, using && `Used by ${using}.`].filter(Boolean).join(' ');

  return <TableRow className="border-(--hairline)">
    <TableCell className="whitespace-normal">
      <p className="font-semibold wrap-anywhere">{name}</p>
      {warning && <p className="text-xs text-warning">{warning}</p>}
      {using && <p className="text-xs text-secondary-text">Used by {using}</p>}
    </TableCell>
    <TableCell>{runnerRoleLabel(model.role)}</TableCell>
    <TableCell>{runtimeNames[model.runtime] ?? model.runtime}</TableCell>
    <TableCell className="font-mono text-xs">{size ? formatBytes(size) : 'Unknown'}</TableCell>
    <TableCell className="w-[30%] min-w-40 whitespace-normal">
      <Badge variant={state === 'error' ? 'destructive' : 'outline'}
        className={state === 'present' ? 'text-success' : state === 'downloading' ? 'text-warning' : 'text-secondary-text'}>{status.label}</Badge>
      {warning && <Badge variant="outline" className="ml-1 text-warning">Unverified</Badge>}
      {state === 'downloading' && <div className="mt-1.5">
        <TaskProgress percent={progress.percent} message={progress.state === 'running' ? 'Downloading…' : 'Starting download…'} />
        <InlineError message={progress.error} onDismiss={progress.dismissError} />
      </div>}
      {state !== 'downloading' && (state === 'error' || reason) && <InlineError
        message={error ? 'The download could not start.' : 'The model download failed.'}
        detail={safeReason ? modelFailureReason(safeReason, huggingFace) : undefined} />}
      {state !== 'downloading' && <FinishedNote task={progress.task} />}
    </TableCell>
    <TableCell className="text-right">
      {state === 'downloading' ? <LibraryCancel progress={progress} /> : state === 'present' ? (
        <div className="flex flex-wrap justify-end gap-1">
          {warning && <Button variant="outline" size="sm" onClick={start}>Download again</Button>}
          <ConfirmDialog open={confirmOpen} onOpenChange={setConfirmOpen} title={`Delete ${name}?`}
            confirm="Delete model" effect={deleteEffect || 'Delete the managed model artifact.'} onConfirm={() => remove.mutateAsync()}
            trigger={<Button variant="outline" size="sm" className="text-destructive" disabled={!runners || remove.isPending}>Delete</Button>} />
        </div>
      ) : <Button variant="outline" size="sm" onClick={start}>{status.action}</Button>}
    </TableCell>
  </TableRow>;
}

export function LibraryModels({ api, models, missing, tasks, runners, nextcloudURL, setNextcloudURL }: {
  api: ApiClient;
  models: readonly Model[];
  missing: readonly Model[];
  tasks: readonly Task[];
  runners?: readonly Runner[];
  nextcloudURL: string;
  setNextcloudURL: (url: string) => void;
}) {
  const [find, setFind] = useState('');
  const [role, setRole] = useState('all');
  const [runtime, setRuntime] = useState('all');
  const [state, setState] = useState('all');
  const starting = useRef(new Set<string>());
  const transfers = useMutationState({
    filters: { mutationKey: downloadKey, exact: true },
    select: ({ state }) => ({
      variables: state.variables as { id: string; huggingFace: boolean } | undefined,
      data: state.data as TaskMutation | undefined,
      status: state.status,
      error: state.error,
    }),
  });
  const download = useFeedbackMutation({
    request: ({ id }: { id: string; huggingFace: boolean }) => downloadModel(api, id, nextcloudURL),
    object: ({ id }) => models.find((model) => model.id === id)?.filename || id,
    success: 'download accepted.', failure: 'download could not start.', change: 'taskStarted', mutationKey: downloadKey,
  });
  const byID = new Map(transfers.flatMap((transfer) => transfer.variables ? [[transfer.variables.id, transfer] as const] : []));
  const rows = models.map((model): ModelRowState => {
    const transfer = byID.get(model.id);
    const task = resourceTask(tasks, modelTaskPath(model.id));
    return {
      model, task, pending: transfer?.status === 'pending', taskId: modelDownloadTaskId(tasks, task, transfer?.data?.taskId),
      error: transfer?.status === 'error' ? transfer.error ?? undefined : undefined,
      huggingFace: transfer?.variables?.huggingFace ?? model.source !== 'nextcloud',
    };
  });
  const { states, recommended } = libraryModelDownloads(missing, rows);
  const visible = rows.filter(({ model }) => modelMatches({ ...model, state: states.get(model.id) ?? model.state }, find, role, runtime, state));

  function start(id: string) {
    if (starting.current.has(id)) return;
    starting.current.add(id);
    const name = models.find((model) => model.id === id)?.filename || id;
    void download.mutateAsync({ id, huggingFace: !nextcloudURL.trim() })
      .then(({ taskId }) => trackTaskNotice(taskId, name))
      .catch(() => undefined).finally(() => starting.current.delete(id));
  }

  return <>
    {missing.length > 0 && <section className="glass-card flex items-center justify-between gap-3 p-(--card-pad)" aria-label="Recommended models">
      <div>
        <SectionHeading>Recommended models</SectionHeading>
        <p className="text-secondary-text">{missing.length} {missing.length === 1 ? 'model' : 'models'} missing</p>
      </div>
      <Button disabled={!recommended.length} onClick={() => recommended.forEach(start)}>Download recommended</Button>
    </section>}
    <section className="glass-card grid gap-3 p-(--card-pad)" aria-label="Models">
      <div className="grid grid-cols-[minmax(12rem,2fr)_repeat(3,minmax(7rem,1fr))] gap-3" aria-label="Model filters">
        <Field><FieldLabel htmlFor="model-find">Find</FieldLabel><Input id="model-find" value={find} onChange={(event) => setFind(event.currentTarget.value)} placeholder="Model, repo, variant" /></Field>
        <Field><FieldLabel htmlFor="model-role">Role</FieldLabel><NativeSelect className="w-full" id="model-role" value={role} onChange={(event) => setRole(event.currentTarget.value)}>
          <option value="all">All roles</option><option value="main">Main</option><option value="embedding">Embedding</option><option value="reranking">Reranking</option>
        </NativeSelect></Field>
        <Field><FieldLabel htmlFor="model-runtime">Runtime</FieldLabel><NativeSelect className="w-full" id="model-runtime" value={runtime} onChange={(event) => setRuntime(event.currentTarget.value)}>
          <option value="all">All runtimes</option><option value="llamacpp">llama.cpp</option><option value="litert">LiteRT-LM</option>
        </NativeSelect></Field>
        <Field><FieldLabel htmlFor="model-state">State</FieldLabel><NativeSelect className="w-full" id="model-state" value={state} onChange={(event) => setState(event.currentTarget.value)}>
          <option value="all">All states</option>{Object.entries(modelStates).map(([value, { label }]) => <option key={value} value={value}>{label}</option>)}
        </NativeSelect></Field>
      </div>
      {runners === undefined && models.some((model) => model.state === 'present') &&
        <p role="status" className="text-secondary-text">Delete is unavailable until runner assignments load.</p>}
      {visible.length ? <Table aria-label="Model catalog">
        <TableHeader><TableRow className="border-(--hairline)"><TableHead>Model</TableHead><TableHead>Role</TableHead><TableHead>Runtime</TableHead>
          <TableHead>Size</TableHead><TableHead>State</TableHead><TableHead className="text-right">Action</TableHead></TableRow></TableHeader>
        <TableBody>{visible.map((row) => <ModelRow key={row.model.id} api={api} row={row} runners={runners} start={() => start(row.model.id)} />)}</TableBody>
      </Table> : <p className="text-secondary-text">No catalog models match these filters.</p>}
    </section>
    <Collapsible className="glass-card grid gap-2 p-(--card-pad)">
      <CollapsibleTrigger render={<Button variant="ghost" />} className="w-full justify-between">
        <span>Download source · {nextcloudURL.trim() ? 'Nextcloud public share' : 'Hugging Face'}</span>
        <ChevronDown data-icon="inline-end" aria-hidden="true" />
      </CollapsibleTrigger>
      <CollapsibleContent className="flex items-end gap-2">
        <Field className="flex-1"><FieldLabel htmlFor="model-source">Nextcloud public share URL</FieldLabel>
          <Input id="model-source" type="url" value={nextcloudURL} onChange={(event) => setNextcloudURL(event.currentTarget.value)} autoComplete="off" spellCheck={false} />
        </Field>
        <Button variant="outline" disabled={nextcloudURL === ''} onClick={() => setNextcloudURL('')}>Clear source</Button>
      </CollapsibleContent>
    </Collapsible>
  </>;
}
