import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  applicationHomeNotice, storageRestartRequired, storageSettings, updateHost, storageFields,
  type HostConfiguration,
} from '@/features/resources/resources';
import type { ApiClient } from '@/lib/api/client';
import type { NativeBridge } from '@/lib/native';
import { ConfirmDialog, InlineError, feedbackError, useFeedbackMutation } from './feedback';
import { LibraryQueryError } from './LibraryFeedback';
import { createQueries, refreshAfterLocalChange } from './queries';
import { SectionHeading } from './SectionHeading';
import { canSaveFolder, selectedFolder, storageSubfolder } from './settings-decisions';

export function StorageSettings({ api, bridge }: { api: ApiClient; bridge?: NativeBridge }) {
  const host = useQuery(createQueries(api).hostConfiguration);
  const [quitOpen, setQuitOpen] = useState(false);
  const quit = useFeedbackMutation({
    request: async () => { await bridge?.quitApplication(); },
    object: 'Application', success: 'quit requested.', failure: 'could not quit.',
  });

  return <div className="grid gap-3">
    <section className="glass-card grid gap-2 p-[var(--card-pad)]">
      <SectionHeading>Storage</SectionHeading>
      {bridge && <p className="text-secondary-text">Choose a parent folder to use its <code>{storageSubfolder}</code> subfolder, or enter an exact path.</p>}
      <p className="text-secondary-text">Saved paths apply on the next start. Existing files stay in place.</p>
      <p className="text-secondary-text" role="status">
        {host.data && storageRestartRequired(host.data) && <strong className="text-warning">Restart required. </strong>}
        {bridge ? 'Start the app again to apply.' : 'Restart the core to apply.'}
      </p>
      {bridge && host.data && storageRestartRequired(host.data) && <ConfirmDialog
        open={quitOpen} onOpenChange={setQuitOpen} title="Quit g0liteLLaMa?"
        effect="Quitting closes the app and stops its local runners. Start the app again to apply." confirm="Quit"
        onConfirm={() => quit.mutateAsync()} trigger={<Button className="w-fit" variant="outline">Quit</Button>} />}
    </section>
    <LibraryQueryError error={host.error} message="Storage could not be loaded." retry={host.refetch} />
    {!host.data && host.isPending && <p role="status">Loading storage…</p>}
    {host.data && <div className="grid grid-cols-2 gap-3">
      {storageSettings(host.data).map((row) => <FolderCard key={row.field} api={api} bridge={bridge} row={row} host={host.data} />)}
    </div>}
  </div>;
}

function FolderCard({ api, bridge, row, host }: { api: ApiClient; bridge?: NativeBridge;
  row: ReturnType<typeof storageSettings>[number]; host: HostConfiguration }) {
  const { field, label, setting } = row;
  const client = useQueryClient();
  const [draft, setDraft] = useState<string>();
  const [choosing, setChoosing] = useState(false);
  const [chooseError, setChooseError] = useState('');
  const save = useFeedbackMutation({
    request: (path: string) => updateHost(api, field, path),
    object: storageFields[field], success: 'saved for next start.', failure: 'could not be saved.',
  });

  async function choose() {
    if (choosing || save.isPending || !bridge) return;
    setChoosing(true);
    setChooseError('');
    save.reset();
    try {
      const chosen = selectedFolder(await bridge.selectDirectory());
      if (chosen !== undefined) setDraft(chosen);
    } catch (error) {
      setChooseError(feedbackError(error, 'The folder picker failed.'));
    }
    setChoosing(false);
  }

  const path = draft ?? setting.savedNextStart;
  const busy = save.isPending || choosing;
  return <article className="glass-card flex min-w-0 flex-col gap-2 p-[var(--card-pad)]" aria-label={label}>
    <h3 className="font-display text-base font-semibold">{label}</h3>
    <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1">
      <dt className="text-secondary-text">Current</dt><dd className="wrap-anywhere"><code>{setting.current}</code></dd>
      <dt className="text-secondary-text">Saved next start</dt><dd className="wrap-anywhere"><code>{setting.savedNextStart}</code></dd>
      <dt className="text-secondary-text">Source</dt><dd>{setting.source}{setting.overrideActive && ' · active override'}</dd>
    </dl>
    {field === 'applicationHome' && <div className="grid gap-1 text-secondary-text">
      <p>{applicationHomeNotice(host.runtimeFolderFollowsApplicationHome)}</p>
      {!bridge && <p>Run <code>g0litellama set-password</code> for the new home before the next start.</p>}
    </div>}
    <form className="mt-auto flex items-end gap-2 pt-1" method="post" onSubmit={(event) => {
      event.preventDefault();
      if (!busy && canSaveFolder(path, setting.savedNextStart)) {
        void save.mutateAsync(path).then(async () => {
          await refreshAfterLocalChange(client, 'hostConfiguration');
          setDraft((current) => current === path ? undefined : current);
        }, () => undefined);
      }
    }}>
      <Field className="min-w-0 gap-1">
        <FieldLabel htmlFor={field}>{label} path</FieldLabel>
        <Input id={field} className="font-mono" value={path} spellCheck={false} autoComplete="off"
          disabled={busy} onChange={(event) => { setDraft(event.target.value); save.reset(); setChooseError(''); }} />
      </Field>
      {bridge && <Button aria-label={`Choose ${label.toLowerCase()}`} variant="outline" type="button"
        disabled={busy} onClick={() => void choose()}>Choose</Button>}
      <Button aria-label={`Save ${label.toLowerCase()}`} type="submit" disabled={busy || !canSaveFolder(path, setting.savedNextStart)}>Save</Button>
    </form>
    <InlineError message={chooseError || (save.error && feedbackError(save.error, 'Choose an absolute writable directory, then retry.')) || undefined}
      onDismiss={() => { setChooseError(''); save.reset(); }} />
  </article>;
}
