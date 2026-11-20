import { useQuery } from '@tanstack/react-query';
import { useState, useSyncExternalStore } from 'react';
import { Link, NavLink } from 'react-router';
import { Button, buttonVariants } from '@/components/ui/button';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group';
import { cn } from '@/lib/utils';
import { derivedStoragePaths } from '@/features/resources/resources';
import { factoryReset, recoverRunner, resetConfirmation } from '@/features/system/system';
import type { Runner } from '@/lib/workspace';
import type { ApiClient } from '@/lib/api/client';
import type { NativeBridge } from '@/lib/native';
import { AccountSettings } from './AccountSettings';
import { destinations } from './addresses';
import { ConfirmDialog, useFeedbackMutation } from './feedback';
import { LibraryQueryError } from './LibraryFeedback';
import { createQueries } from './queries';
import { SectionHeading } from './SectionHeading';
import { currentProcesses, inventoryRecords } from './settings-decisions';
import { StorageSettings } from './StorageSettings';
import { clearTools } from './tool-store';
import {
  accentChoices, accentKey, readAccent, readTheme, setPreference, subscribeTheme, themeChoices, themeKey,
} from './theme';

const sections = Object.entries(destinations).flatMap(([address, value]) => value.page === 'Settings'
  ? [{ address, label: value.section }] : []);

export function Settings({ section, api, apiAddress, bridge, onSignOut, onPasswordChanged, runners }: {
  section: string; api: ApiClient; apiAddress: string; bridge?: NativeBridge;
  onSignOut?: () => Promise<void>; onPasswordChanged: () => void; runners?: Runner[];
}) {
  return <div className="grid grid-cols-[168px_minmax(0,1fr)] items-start gap-3">
    <nav aria-label="Settings sections" className="glass-card grid gap-1 p-2">
      {sections.map(({ address, label }) => <NavLink key={address} to={address}
        className="rounded-control px-2.5 py-2 text-secondary-text hover:bg-hover-active hover:text-primary-text aria-[current=page]:bg-hover-active aria-[current=page]:text-primary-text">
        {label}
      </NavLink>)}
    </nav>
    {section === 'Account and API key' && <AccountSettings api={api} apiAddress={apiAddress} onSignOut={onSignOut} onPasswordChanged={onPasswordChanged} />}
    {section === 'Storage' && <StorageSettings api={api} bridge={bridge} />}
    {section === 'Appearance' && <AppearanceSettings />}
    {section === 'Maintenance' && <MaintenanceSettings api={api} runners={runners} />}
    {section === 'About this machine' && <AboutSettings api={api} />}
  </div>;
}

function AppearanceSettings() {
  const theme = useSyncExternalStore(subscribeTheme, readTheme);
  const accent = useSyncExternalStore(subscribeTheme, readAccent);
  return <section className="glass-card grid gap-4 p-[var(--card-pad)]">
    <SectionHeading>Appearance</SectionHeading>
    <div className="grid gap-2">
      <h3 id="settings-theme" className="font-semibold">Theme</h3>
      <RadioGroup aria-labelledby="settings-theme" className="flex gap-3" value={theme} onValueChange={(value) => setPreference(themeKey, value)}>
        {themeChoices.map((choice) => <label key={choice} className="flex items-center gap-2 rounded-control bg-raised px-3 py-2 capitalize">
          <RadioGroupItem value={choice} />{choice[0].toUpperCase() + choice.slice(1)}
        </label>)}
      </RadioGroup>
    </div>
    <div className="grid gap-2">
      <h3 id="settings-accent" className="font-semibold">Accent</h3>
      <RadioGroup aria-labelledby="settings-accent" className="flex gap-3" value={accent} onValueChange={(value) => setPreference(accentKey, value)}>
        {accentChoices.map((choice) => <label key={choice} className="flex items-center gap-2 rounded-control bg-raised px-3 py-2 capitalize">
          <RadioGroupItem value={choice} />{choice[0].toUpperCase() + choice.slice(1)}
        </label>)}
      </RadioGroup>
    </div>
  </section>;
}

function MaintenanceSettings({ api, runners }: { api: ApiClient; runners?: Runner[] }) {
  const recovery = useQuery(createQueries(api).recovery);
  const [recoverId, setRecoverId] = useState<string>();
  const [resetOpen, setResetOpen] = useState(false);
  const recover = useFeedbackMutation({
    request: (id: string) => recoverRunner(api, id),
    object: 'Stale runner', success: 'recovery requested.', failure: 'recovery failed.', change: 'recover',
  });
  const reset = useFeedbackMutation({
    request: async () => {
      const result = await factoryReset(api);
      clearTools();
      return result;
    },
    object: 'Factory Reset', success: 'completed.', failure: 'failed.', change: 'maintenanceReset',
  });
  const active = currentProcesses(runners ?? []);
  return <section className="glass-card grid gap-4 p-[var(--card-pad)]">
    <SectionHeading>Maintenance</SectionHeading>
    <section className="grid gap-2">
      <div className="flex items-center justify-between gap-3">
        <h3 className="font-semibold">Stale runner processes</h3>
        <Button variant="outline" disabled={recovery.isFetching} onClick={() => void recovery.refetch()}>Check again</Button>
      </div>
      <LibraryQueryError error={recovery.error} message="Recovery information could not be loaded." retry={recovery.refetch} />
      {recovery.isPending && <p role="status">Checking for stale processes…</p>}
      {recovery.data?.length === 0 && <p className="text-secondary-text">No stale runner processes found.</p>}
      {recovery.data?.map((candidate) => <article key={candidate.port} className="flex items-center justify-between gap-3 border-b border-[color:var(--hairline)] py-2">
        <div className="grid min-w-0 gap-1">
          <p>Port {candidate.port} · PID {candidate.pid ?? 'unknown'}</p>
          {candidate.command && <code className="wrap-anywhere text-secondary-text">{candidate.command}</code>}
          {candidate.reason && <p className="text-secondary-text">{candidate.reason}</p>}
        </div>
        {candidate.killable && candidate.confirmationId && <ConfirmDialog
          open={recoverId === candidate.confirmationId}
          onOpenChange={(open) => setRecoverId(open ? candidate.confirmationId : undefined)}
          title="Recover stale runner?"
          effect={`Terminate the process on port ${candidate.port} with PID ${candidate.pid ?? 'unknown'}. The core checks its identity again.`}
          confirm="Recover" onConfirm={() => recover.mutateAsync(candidate.confirmationId)}
          trigger={<Button variant="outline">Recover</Button>} />}
      </article>)}
    </section>
    <section className="grid gap-2 border-t border-[color:var(--hairline)] pt-4">
      <h3 className="font-semibold">Factory Reset</h3>
      <p className="text-secondary-text">This clears database state and backend probe results. Models and installed runtimes stay on disk.</p>
      {runners === undefined ? <p>Checking runners…</p> : active.length === 0 ? <p>No runners are active.</p> : <>
        <p>Stop active managed runners before resetting.</p>
        <ul className="list-inside list-disc">{active.map((runner) => <li key={runner.id}>{runner.id} · {runner.state}</li>)}</ul>
      </>}
      <ConfirmDialog open={resetOpen} onOpenChange={setResetOpen} title="Factory Reset"
        effect="Clear database state and backend probe results." confirm="Factory Reset" confirmationText={resetConfirmation}
        onConfirm={() => reset.mutateAsync()} trigger={<Button className="w-fit" variant="destructive" disabled={runners === undefined}>Factory Reset</Button>} />
    </section>
    <Link className={cn(buttonVariants({ variant: 'outline' }), 'w-fit')} to="/setup">Open Setup</Link>
  </section>;
}

function AboutSettings({ api }: { api: ApiClient }) {
  const queries = createQueries(api);
  const hardware = useQuery(queries.hardware);
  const host = useQuery(queries.hostConfiguration);
  const status = useQuery(queries.status);
  const cpu = hardware.data?.cpu as Record<string, unknown> | undefined;
  const cores = cpu?.logicalCores;
  const gpus = inventoryRecords(hardware.data?.gpus);
  const accelerators = inventoryRecords(hardware.data?.accelerators);
  const persistenceError = String(status.data?.persistenceError ?? '');
  return <div className="grid gap-3">
    <section className="glass-card grid gap-3 p-[var(--card-pad)]">
      <SectionHeading>About this machine</SectionHeading>
      <h3 className="font-semibold">Hardware inventory</h3>
      <LibraryQueryError error={hardware.error} message="Hardware could not be loaded." retry={hardware.refetch} />
      {hardware.isPending && <p role="status">Loading hardware…</p>}
      {hardware.data && <dl className="grid grid-cols-[9rem_minmax(0,1fr)] gap-2">
        <dt className="text-secondary-text">System</dt>
        <dd>{[hardware.data.os, hardware.data.osVersion, hardware.data.architecture].filter(Boolean).join(' · ') || 'Unknown'}</dd>
        <dt className="text-secondary-text">CPU</dt><dd>{String(cpu?.model ?? 'Unknown')}
          {typeof cores === 'number' && cores > 0 && ` · ${cores} logical cores`}</dd>
        <dt className="text-secondary-text">GPUs</dt>
        <dd className="grid gap-1">{gpus.length === 0 ? 'No GPU evidence reported.' : gpus.map((gpu, index) => {
          const cuda = gpu.cuda as Record<string, unknown> | undefined;
          return <div key={String(gpu.id ?? index)}>
            {[gpu.name, gpu.id, gpu.vendor, gpu.kind, Array.isArray(gpu.accelerators) && gpu.accelerators.join(', ')].filter(Boolean).join(' · ')}
            {cuda && <div>Driver CUDA {String(cuda.driverSupportedVersion ?? 'unknown')} · Toolkit CUDA {String(cuda.toolkitVersion ?? 'unknown')}</div>}
          </div>;
        })}</dd>
        <dt className="text-secondary-text">Accelerators</dt>
        <dd className="grid gap-1">{accelerators.length === 0 ? 'No accelerator evidence reported.' : accelerators.map((item, index) =>
          <p key={String(item.id ?? index)}>{[item.id, item.state, item.source].filter(Boolean).join(' · ')}</p>)}</dd>
      </dl>}
    </section>
    <section className="glass-card grid gap-3 p-[var(--card-pad)]">
      <SectionHeading>Runtime and persistence paths</SectionHeading>
      <LibraryQueryError error={host.error} message="Paths could not be loaded." retry={host.refetch} />
      <LibraryQueryError error={status.error} message="Persistence could not be loaded." retry={status.refetch} />
      <dl className="grid grid-cols-[9rem_minmax(0,1fr)] gap-2">
        {host.data && Object.entries(derivedStoragePaths(host.data)).map(([label, item]) =>
          <div key={label} className="contents"><dt className="text-secondary-text">{label}</dt><dd className="wrap-anywhere"><code>{item.path}</code></dd></div>)}
        <dt className="text-secondary-text">Persistence</dt>
        <dd>{String(status.data?.persistence ?? 'Unknown')}{persistenceError && <p className="text-destructive">{persistenceError}</p>}</dd>
      </dl>
    </section>
  </div>;
}
