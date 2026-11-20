import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useRef, useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field';
import { Textarea } from '@/components/ui/textarea';
import { ConfirmDialog, InlineError, feedbackError, toastResult } from '@/feedback';
import { ApiError, type ApiClient } from '@/lib/api/client';
import { refreshAfterLocalChange } from '@/queries';
import { runnerFileDefinitionPath, type RunnerFileDefinition, type UnlockedRunnerFileDefinition } from './runners';

export function FileRunnerConfiguration({ api, id, sourcePath }: { api: ApiClient; id: string; sourcePath: string }) {
  const client = useQueryClient();
  const input = useId();
  const path = runnerFileDefinitionPath(id);
  const queryKey = ['runner-file-definition', id, sourcePath];
  const read = useQuery({
    queryKey,
    queryFn: ({ signal }) => api.request<RunnerFileDefinition>(path, { cache: 'no-store', signal }),
    gcTime: 0,
    retry: false,
  });
  const [confirming, setConfirming] = useState(false);
  const [edit, setEdit] = useState<{ revision: string; text: string }>();
  const [error, setError] = useState<string>();
  const [conflict, setConflict] = useState(false);
  const [pending, setPending] = useState<'save' | 'cancel' | 'reread'>();
  const operation = useRef(false);

  async function unlock() {
    const { revision, path: file, definition } = await api.request<UnlockedRunnerFileDefinition>(path, { method: 'POST', cache: 'no-store' });
    client.setQueryData<RunnerFileDefinition>(queryKey, { path: file, definition });
    setError(undefined);
    setConflict(false);
    setEdit({ revision, text: JSON.stringify(definition, null, 2) });
  }

  async function reread() {
    if (operation.current) return;
    operation.current = true;
    setPending('reread');
    try {
      await unlock();
    } catch (cause) {
      setError(feedbackError(cause, 'The service file could not be read again.'));
    }
    operation.current = false;
    setPending(undefined);
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!edit || conflict || operation.current) return;
    let definition: unknown;
    try {
      definition = JSON.parse(edit.text);
    } catch {
      setError('Enter a valid JSON object.');
      return;
    }
    if (!definition || typeof definition !== 'object' || Array.isArray(definition)) {
      setError('Enter a valid JSON object.');
      return;
    }
    if (!('id' in definition) || definition.id !== id) {
      setError(`Keep the runner ID as "${id}".`);
      return;
    }
    operation.current = true;
    setPending('save');
    setError(undefined);
    try {
      await api.request(path, {
        method: 'PUT',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ revision: edit.revision, definition }),
      });
      setEdit(undefined);
      toastResult(`Runner ${id}`, 'saved to the service file.');
      void read.refetch();
      void refreshAfterLocalChange(client, 'runner');
    } catch (cause) {
      const stale = cause instanceof ApiError && (
        cause.code === 'service_file_conflict' || cause.code === 'service_file_locked' ||
        (cause.status === 409 && !cause.code)
      );
      setConflict(stale);
      setError(feedbackError(cause, stale
        ? 'The service file changed. Copy any edits you want to keep before reading the current file.'
        : 'The runner could not be saved to the service file.'));
    }
    operation.current = false;
    setPending(undefined);
  }

  async function cancel() {
    if (operation.current) return;
    operation.current = true;
    setPending('cancel');
    setError(undefined);
    try {
      await api.request(path, { method: 'DELETE' });
      setEdit(undefined);
      setConflict(false);
      void read.refetch();
    } catch (cause) {
      setError(feedbackError(cause, 'The runner could not be locked again.'));
    }
    operation.current = false;
    setPending(undefined);
  }

  return (
    <form aria-label="Service file configuration" onSubmit={save} className="flex min-w-0 flex-col gap-2">
      <Field>
        <FieldLabel htmlFor={input}>Runner definition (JSON)</FieldLabel>
        <FieldDescription id={`${input}-source`} className="wrap-anywhere"><code>{read.data?.path ?? sourcePath}</code></FieldDescription>
        {(edit || read.data) && <Textarea id={input} aria-describedby={`${input}-source`}
          className="field-sizing-fixed min-h-0 resize-y font-mono text-xs leading-relaxed md:text-xs"
          rows={9} readOnly={!edit} disabled={!!pending} spellCheck={false} autoComplete="off"
          value={edit?.text ?? JSON.stringify(read.data?.definition, null, 2) ?? ''}
          onChange={({ target }) => {
            if (edit) setEdit({ ...edit, text: target.value });
            if (!conflict) setError(undefined);
          }} />}
      </Field>
      {edit ? <>
        <InlineError message={error} />
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={!!pending || conflict}>{pending === 'save' ? 'Saving…' : 'Save changes'}</Button>
          <Button type="button" variant="outline" onClick={cancel} disabled={!!pending}>
            {pending === 'cancel' ? 'Cancelling…' : 'Cancel'}
          </Button>
          {conflict && <Button type="button" variant="outline" onClick={reread} disabled={!!pending}>
            {pending === 'reread' ? 'Reading…' : 'Read current file'}
          </Button>}
        </div>
      </> : <>
        {read.isPending && <p role="status">Reading the service file…</p>}
        {read.isError && <InlineError message={feedbackError(read.error, 'The service file could not be read.')} />}
        {read.isError && <Button type="button" variant="outline" className="self-start" disabled={read.isFetching}
          onClick={() => void read.refetch()}>Read again</Button>}
        {read.data && <ConfirmDialog open={confirming} onOpenChange={setConfirming}
          title={`Unlock ${id}?`} effect={`Save changes the runner definition in the service file at ${read.data.path}.`}
          confirm="Unlock" onConfirm={unlock} failureMessage="The runner could not be unlocked."
          trigger={<Button type="button" variant="outline" className="self-start">Unlock edits</Button>} />}
      </>}
    </form>
  );
}
