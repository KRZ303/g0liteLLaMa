import { useState, type FormEvent, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import { Button } from '@/components/ui/button';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import type { ApiClient } from '@/lib/api/client';
import { LOG_SEVERITIES, matchesLog, type Runner } from '@/lib/workspace';
import { useActivityPanel } from './activity-store';
import { feedbackError, InlineError, toastResult } from './feedback';
import { LogList } from './LogList';
import { RunnerBadge, RunnerProgress, RunnerSourceBadge } from './RunnerDisplay';
import { runnerActionText, type RunnerActions } from './runner-actions';
import { parseRunnerPatch, primaryRunnerAction, runnerCommandPreview, runnerEditValues, runnerEndpointEvidence, runnerErrorText, runnerHealthCheckTime, runnerRoleLabel } from '@/features/runners/runners';
import { FileRunnerConfiguration } from '@/features/runners/FileRunnerConfiguration';
import { SectionHeading } from './SectionHeading';

function Details({ items }: { items: ReadonlyArray<readonly [string, ReactNode]> }) {
  return <dl>
    {items.map(([label, value]) => (
      <div key={label} className="grid grid-cols-[minmax(85px,105px)_minmax(0,1fr)] gap-2 border-b border-[color:var(--hairline)] py-1.5">
        <dt className="text-secondary-text">{label}</dt>
        <dd className="min-w-0 wrap-anywhere">{value}</dd>
      </div>
    ))}
  </dl>;
}

function RunnerLogs({ id }: { id: string }) {
  const source = `runner:${id}`;
  const logs = useActivityPanel((state) => state.logs);
  const pending = useActivityPanel((state) => state.pending);
  const [level, setLevel] = useState('all');
  const [text, setText] = useState('');
  const [frozen, setFrozen] = useState<typeof logs>();
  const current = [...logs, ...pending].filter((entry) => entry.source === source);
  const visible = (frozen ?? current).filter((entry) => matchesLog(entry, source, 'all', level, text));

  function pause() {
    setFrozen(frozen ? undefined : current);
    toastResult(`Runner ${id} logs`, frozen ? 'resumed.' : 'paused.');
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-end gap-2">
        <Field className="w-auto">
          <FieldLabel htmlFor="runner-log-level">Level</FieldLabel>
          <NativeSelect id="runner-log-level" value={level} onChange={({ target }) => setLevel(target.value)}>
            <NativeSelectOption value="all">All levels</NativeSelectOption>
            {LOG_SEVERITIES.map((option) => <NativeSelectOption key={option} value={option}>{option}</NativeSelectOption>)}
          </NativeSelect>
        </Field>
        <Field className="min-w-0 flex-1">
          <FieldLabel htmlFor="runner-log-text">Filter logs</FieldLabel>
          <Input type="search" id="runner-log-text" value={text} onChange={({ target }) => setText(target.value)} />
        </Field>
        <Button variant="outline" onClick={pause}>{frozen ? 'Resume' : 'Pause'}</Button>
      </div>
      <LogList className="h-[min(260px,30dvh)] min-h-[104px]" aria-label="Runner log lines" aria-live="polite" aria-relevant="additions">
        {visible.length > 0 ? visible.map(({ key, stream, severity, line }) => (
          <li key={key}><code>{stream} · {severity}</code><span>{line}</span></li>
        )) : <li>No buffered log lines match these filters.</li>}
      </LogList>
    </div>
  );
}

const editFields = [
  ['modelId', 'Model ID'], ['backend', 'Backend'], ['device', 'Device'], ['host', 'Host'], ['port', 'Port'],
] as const;

function EditRunner({ runner, actions, onSave, onCancel }: {
  runner: Runner;
  actions: RunnerActions;
  onSave: () => void;
  onCancel: () => void;
}) {
  const [values, setValues] = useState(() => runnerEditValues(runner));
  const [error, setError] = useState<{ field?: keyof typeof values; message: string }>();
  const pending = actions.busy(runner.id) || actions.routeBusy(runner.role);
  function change(key: keyof typeof values, value: string) {
    setValues((current) => ({ ...current, [key]: value }));
    setError(undefined);
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const parsed = parseRunnerPatch(values);
    if ('message' in parsed) {
      setError(parsed);
      toastResult(`Runner ${runner.id}`, 'could not be saved.', { error: true, detail: parsed.message });
      return;
    }
    setError(undefined);
    try {
      await actions.save(runner, parsed.patch);
      onSave();
    } catch (cause) {
      setError({ message: feedbackError(cause, 'Try saving the runner again.') });
    }
  }
  return (
    <form className="flex flex-col gap-3" aria-label="Edit runner" onSubmit={submit}>
      <FieldGroup className="grid grid-cols-2 gap-2.5">
        {editFields.map(([key, label]) => <Field key={key} data-invalid={error?.field === key || undefined}>
          <FieldLabel htmlFor={`runner-edit-${key}`}>{label}</FieldLabel>
          <Input id={`runner-edit-${key}`} value={values[key]} aria-invalid={error?.field === key || undefined}
            onChange={({ target }) => change(key, target.value)}
            inputMode={key === 'port' ? 'numeric' : undefined}
            placeholder={key === 'port' ? 'auto' : key === 'host' ? '127.0.0.1' : undefined}
            autoComplete="off" spellCheck={false} disabled={pending} />
        </Field>)}
        <Field>
          <FieldLabel htmlFor="runner-edit-restart-policy">Restart policy</FieldLabel>
          <NativeSelect id="runner-edit-restart-policy" value={values.restartPolicy} disabled={pending}
            onChange={({ target }) => change('restartPolicy', target.value)}>
            <NativeSelectOption value="never">never</NativeSelectOption>
            <NativeSelectOption value="on-failure">on-failure</NativeSelectOption>
          </NativeSelect>
        </Field>
        <Field className="col-span-full">
          <FieldLabel htmlFor="runner-edit-command">Command-line override</FieldLabel>
          <Textarea id="runner-edit-command" aria-describedby="runner-command-help"
            className="block field-sizing-fixed min-h-0 resize-y rounded-md border-[color:var(--border)] px-2 py-1.5 [font:inherit] text-[length:inherit] disabled:bg-transparent disabled:opacity-100 md:text-[length:inherit] dark:bg-transparent dark:disabled:bg-transparent"
            value={values.commandLine} onChange={({ target }) => change('commandLine', target.value)}
            rows={2} placeholder="Blank keeps the server-planned command" autoComplete="off" spellCheck={false} disabled={pending} />
          <FieldDescription id="runner-command-help">An override replaces the launch command. Use only a trusted command. An invalid command can prevent the runner from starting.</FieldDescription>
        </Field>
      </FieldGroup>
      <InlineError message={error?.message} onDismiss={() => setError(undefined)} />
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={pending}>{pending ? 'Saving…' : 'Save changes'}</Button>
        <Button type="button" variant="outline" onClick={onCancel} disabled={pending}>Cancel</Button>
      </div>
    </form>
  );
}

const detailTabs = [
  ['overview', 'Overview'], ['configuration', 'Configuration'], ['logs', 'Logs'], ['capabilities', 'Capabilities'],
] as const;

export function RunnerDetail({ api, runner, routed, routeSelected, editing, actions, onEdit, onEndEdit }: {
  api: ApiClient;
  runner: Runner;
  routed: boolean;
  routeSelected: boolean;
  editing: boolean;
  actions: RunnerActions;
  onEdit: () => void;
  onEndEdit: () => void;
}) {
  const [parameters, setParameters] = useSearchParams();
  const [saved, setSaved] = useState(false);
  const capabilities = Object.entries(runner.capabilities ?? {});
  const tabs = detailTabs.filter(([value]) => value !== 'capabilities' || capabilities.length > 0);
  const tab = tabs.find(([value]) => value === parameters.get('tab'))?.[0] ?? 'overview';
  const busy = actions.busy(runner.id) || actions.routeBusy(runner.role);
  const primary = primaryRunnerAction(runner);
  const operation = actions.operations.get(runner.id);
  const endpoint = runnerEndpointEvidence(runner);
  const detail = runner.lastError === '[REDACTED]' ? runner.lastError : runner.detail || runner.lastError;
  const healthCheck = runnerHealthCheckTime(runner.lastHealthCheck);
  return (
    <aside className="glass-card grid min-w-0 gap-1 p-(--card-pad) [&_p]:text-secondary-text" aria-label="Runner detail">
      <header className="flex min-w-0 items-center justify-between gap-2">
        <SectionHeading className="min-w-0 overflow-hidden text-ellipsis" title={runner.id}>{runner.id}</SectionHeading>
        <div className="flex flex-wrap justify-end gap-1">
          {runner.sourcePath && <RunnerSourceBadge />}
          <RunnerBadge value={runner.state} />
          <RunnerBadge value={runner.health || 'unknown'} kind="health" />
        </div>
      </header>
      <div className="flex flex-wrap gap-2">
        {primary && <Button variant="outline" size="sm" disabled={busy} onClick={() => actions.request(primary, runner)}>{runnerActionText[primary].label}</Button>}
        {runner.launch && <>
          <Button variant="outline" size="sm" disabled={busy} onClick={() => actions.request('restart', runner)}>Restart</Button>
          {!runner.sourcePath && <Button variant="outline" size="sm" disabled={busy || editing} onClick={onEdit}>Edit</Button>}
        </>}
        {!routeSelected && !routed && <Button variant="outline" size="sm" disabled={busy} onClick={() => actions.request('route', runner)}>Set as route</Button>}
        {!runner.sourcePath && <Button variant="destructive" size="sm" disabled={busy} onClick={() => actions.request('remove', runner)}>Remove</Button>}
      </div>
      {!runner.launch && <p className="text-xs">You can set this external runner as the route or remove it.</p>}
      {actions.busy(runner.id) && <RunnerProgress api={api} actions={actions} id={runner.id} />}
      {operation?.status === 'error' && operation.action !== 'route' && !editing && <InlineError message={operation.message} onDismiss={() => actions.dismiss(runner.id)} />}
      <Tabs value={tab} onValueChange={(value) => {
        const next = new URLSearchParams(parameters);
        if (value === 'overview') next.delete('tab');
        else next.set('tab', String(value));
        setParameters(next);
      }}>
        <TabsList variant="line" aria-label="Runner detail tabs">
          {tabs.map(([value, label]) => <TabsTrigger value={value} key={value}>{label}</TabsTrigger>)}
        </TabsList>
        <TabsContent value="overview">
          <Details items={[
            ['Endpoint', endpoint], ['PID', runner.pid || '—'], ['Health check', healthCheck
              ? <time dateTime={runner.lastHealthCheck}>{healthCheck.toLocaleString()}</time> : 'Not reported'],
            ['Restart policy', runner.restartPolicy || 'Not reported'],
            ...(runner.sourcePath ? [['Autostart', runner.autostart ? 'On' : 'Off'] as const] : []),
            ['Detail', runnerErrorText(detail || 'No detail supplied.')],
            ['Route', routed ? runnerRoleLabel(runner.role) : routeSelected ? 'Selected · inactive' : 'Inactive'],
          ]} />
        </TabsContent>
        <TabsContent value="configuration" className="min-w-0" keepMounted>
          {runner.sourcePath ? (tab === 'configuration' && <FileRunnerConfiguration api={api} id={runner.id} sourcePath={runner.sourcePath} />)
            : editing ? <EditRunner runner={runner} actions={actions} onCancel={onEndEdit} onSave={() => { setSaved(true); onEndEdit(); }} /> : <>
            <Details items={[
              ['Model', runner.modelId || '—'], ['Command', <code>{runnerCommandPreview(runner)}</code>], ['Endpoint', endpoint],
            ]} />
            {saved && <p role="status">Restart applies the changes.</p>}
          </>}
        </TabsContent>
        <TabsContent value="logs" keepMounted><RunnerLogs id={runner.id} /></TabsContent>
        {capabilities.length > 0 && <TabsContent value="capabilities"><Details items={capabilities} /></TabsContent>}
      </Tabs>
    </aside>
  );
}
