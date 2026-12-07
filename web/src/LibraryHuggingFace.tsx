import { useMutation } from '@tanstack/react-query';
import { Download } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Field, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { NativeSelect } from '@/components/ui/native-select';
import { downloadHuggingFaceFiles, formatBytes, modelFailureReason, resolveHuggingFaceFiles, resourceTaskActive } from '@/features/resources/resources';
import { runnerRoleLabel, runnerRoles } from '@/features/runners/runners';
import type { ApiClient } from '@/lib/api/client';
import type { Task } from '@/lib/workspace';
import { feedbackError, InlineError, trackTaskNotice, useFeedbackMutation } from './feedback';
import { LibraryTaskProgress, useLibraryTask } from './LibraryFeedback';

const filesPerPage = 100;

export function HuggingFaceDownload({ api }: { api: ApiClient }) {
  const [open, setOpen] = useState(false);
  const [url, setURL] = useState('');
  const [find, setFind] = useState('');
  const [page, setPage] = useState(0);
  const [paths, setPaths] = useState<string[]>([]);
  const [role, setRole] = useState('main');
  const resolve = useMutation({ mutationFn: (url: string) => resolveHuggingFaceFiles(api, url) });
  const download = useFeedbackMutation({
    request: (selection: Parameters<typeof downloadHuggingFaceFiles>[1]) => downloadHuggingFaceFiles(api, selection),
    object: ({ repo }) => repo,
    success: 'download accepted.',
    failure: 'download could not start.',
    change: 'taskStarted',
  });
  const repo = resolve.data;
  const prompt = find.trim().toLowerCase();
  const files = repo?.files.filter(({ path }) => path.toLowerCase().includes(prompt));
  const from = page * filesPerPage;
  const pageFiles = files?.slice(from, from + filesPerPage);

  function resetResults() {
    resolve.reset();
    download.reset();
    setPaths([]);
    setFind('');
    setPage(0);
  }

  function inspectLink() {
    if (!url.trim() || resolve.isPending || download.isPending) return;
    resetResults();
    resolve.mutate(url.trim(), {
      onSuccess: ({ selectedPath, files }) => {
        if (!selectedPath) return;
        setPaths([selectedPath]);
        const index = files.findIndex(({ path }) => path === selectedPath);
        if (index >= 0) setPage(Math.floor(index / filesPerPage));
      },
    });
  }

  function submitDownload() {
    if (!repo || !paths.length || download.isPending) return;
    void download.mutateAsync({ repo: repo.repo, revision: repo.revision, paths, role })
      .then(({ taskId }) => {
        trackTaskNotice(taskId, repo.repo);
        setOpen(false);
        setURL('');
        setRole('main');
        resetResults();
      }).catch(() => undefined);
  }

  const error = resolve.error ?? download.error;

  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger render={<Button />}><Download data-icon="inline-start" />Download from Hugging Face</DialogTrigger>
    <DialogContent className="max-h-[calc(100dvh-3rem)] overflow-auto sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>Download from Hugging Face</DialogTitle>
        <DialogDescription>Paste a model repository or file link, then select the files to download.</DialogDescription>
      </DialogHeader>
      <form className="flex items-end gap-2" onSubmit={(event) => {
        event.preventDefault();
        inspectLink();
      }}>
        <Field className="min-w-0 flex-1">
          <FieldLabel htmlFor="hf-model-link">Hugging Face link</FieldLabel>
          <Input id="hf-model-link" type="url" required autoComplete="off" spellCheck={false}
            placeholder="https://huggingface.co/owner/model"
            disabled={resolve.isPending || download.isPending}
            value={url} onChange={(event) => { setURL(event.currentTarget.value); resetResults(); }} />
        </Field>
        <Button type="submit" variant="outline" disabled={!url.trim() || resolve.isPending || download.isPending}>
          {resolve.isPending ? 'Loading files…' : 'Find files'}
        </Button>
      </form>

      <InlineError message={error ? (resolve.isError ? 'The repository files could not be loaded.' : 'The download could not start.') : undefined}
        detail={error ? modelFailureReason(feedbackError(error, 'Try again.'), true) : undefined} />

      {repo && files && pageFiles && <>
        <FieldSet className="gap-2">
          <FieldLegend>{repo.repo}</FieldLegend>
          <Input type="search" aria-label="Filter repository files" placeholder="Filter files"
            value={find} onChange={(event) => { setFind(event.currentTarget.value); setPage(0); }} />
          {pageFiles.length ? <ul className="max-h-64 overflow-auto rounded-md border border-border">
            {pageFiles.map(({ path, sizeBytes }, index) => {
              const label = `hf-file-${from + index}`;
              return <li key={path} className="flex min-w-0 items-center gap-3 border-b border-border px-3 py-1.5 last:border-0">
                <Checkbox id={label} aria-labelledby={`${label}-name`} checked={paths.includes(path)}
                  disabled={download.isPending}
                  onCheckedChange={(checked) => setPaths((current) => checked ? [...current, path] : current.filter((value) => value !== path))} />
                <FieldLabel id={`${label}-name`} htmlFor={label} className="min-w-0 flex-1 cursor-pointer wrap-anywhere">{path}</FieldLabel>
                <span className="shrink-0 font-mono text-xs text-secondary-text">{formatBytes(sizeBytes)}</span>
              </li>;
            })}
          </ul> : <p className="text-secondary-text">
            {repo.files.length ? 'No files match this filter.' : 'This repository has no downloadable files.'}
          </p>}
          {files.length > filesPerPage && <div className="flex items-center justify-end gap-2">
            <span className="text-xs text-secondary-text">{from + 1}–{from + pageFiles.length} of {files.length} files</span>
            <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
            <Button size="sm" variant="outline" disabled={from + filesPerPage >= files.length} onClick={() => setPage(page + 1)}>Next</Button>
          </div>}
        </FieldSet>
        {repo.files.length > 0 && <Field orientation="horizontal" className="w-fit">
          <FieldLabel htmlFor="hf-model-role">Runner role</FieldLabel>
          <NativeSelect id="hf-model-role" value={role} disabled={download.isPending}
            onChange={(event) => setRole(event.currentTarget.value)}>
            {runnerRoles.map((value) => <option key={value} value={value}>{runnerRoleLabel(value)}</option>)}
          </NativeSelect>
        </Field>}
      </>}

      <DialogFooter>
        <DialogClose render={<Button variant="outline" />}>Close</DialogClose>
        <Button disabled={!repo || !paths.length || download.isPending} onClick={submitDownload}>
          {download.isPending ? 'Starting…' : paths.length ? `Download ${paths.length} ${paths.length === 1 ? 'file' : 'files'}` : 'Download selected files'}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>;
}

function Transfer({ api, task }: { api: ApiClient; task: Task }) {
  const progress = useLibraryTask(api, task);
  if (!progress.active) return null;
  return <article className="grid gap-1">
    <h3 className="font-medium wrap-anywhere">{task.summary || 'Hugging Face download'}</h3>
    <LibraryTaskProgress progress={progress} />
  </article>;
}

export function HuggingFaceTransfers({ api, tasks }: { api: ApiClient; tasks: readonly Task[] }) {
  const active = tasks.filter((task) => task.kind === 'modelDownload' &&
    task.statePath?.startsWith('models.hf-') && resourceTaskActive(task));
  if (!active.length) return null;
  return <section className="grid grid-cols-1 gap-2 border-b border-(--hairline) pb-3" aria-label="Hugging Face downloads">
    {active.map((task) => <Transfer key={task.id} api={api} task={task} />)}
  </section>;
}
