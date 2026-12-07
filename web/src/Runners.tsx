import { ChevronDown, ChevronUp, Ellipsis, Plus } from 'lucide-react';
import { useState, type ComponentProps } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Select, SelectContent, SelectGroup, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { cn } from '@/lib/utils';
import type { LaunchRole } from '@/features/launch/launch';
import type { ApiClient } from '@/lib/api/client';
import type { Runner, WorkspaceSnapshot } from '@/lib/workspace';
import { ConfirmDialog, InlineError, feedbackError } from './feedback';
import { useOpenNewRunner } from './new-runner-navigation';
import { RunnerBadge, RunnerProgress, RunnerSourceBadge } from './RunnerDisplay';
import { RunnerDetail } from './RunnerDetail';
import { runnerActionText, type RunnerActions } from './runner-actions';
import {
  primaryRunnerAction, runnerErrorText, runnerOptionsByRole, runnerRoles, runnerRoleLabel, runnerRuntimeLabel, runnerSortColumns,
  sortRunners, visibleRunners, type RunnerSortKey, type SortDirection,
} from '@/features/runners/runners';
import { SectionHeading } from './SectionHeading';

export function RunnerConfirmation({ actions }: { actions: RunnerActions }) {
  const { confirmation, confirm, setConfirmation } = actions;
  if (!confirmation) return null;
  const { action, runner } = confirmation;
  const label = runnerActionText[action].label;
  const effect = action === 'stop'
    ? `Stopping this runner interrupts the ${runnerRoleLabel(runner.role)} route.`
    : 'Removing this runner clears its route and stops its managed process when applicable.';
  return <ConfirmDialog open onOpenChange={(open) => { if (!open) setConfirmation(undefined); }}
    title={`${label} ${runner.id}?`} effect={effect} confirm={label} onConfirm={confirm} />;
}

function RoleRoute({ api, role, runners, selection, serving, actions }: {
  api: ApiClient;
  role: LaunchRole;
  runners: readonly Runner[];
  selection?: string;
  serving?: string;
  actions: RunnerActions;
}) {
  const openNewRunner = useOpenNewRunner();
  const options = runnerOptionsByRole(runners, role);
  const selected = options.find(({ id }) => id === (selection || serving));
  const label = runnerRoleLabel(role);
  const targetId = actions.roleTargets[role];
  const operation = targetId ? actions.operations.get(targetId) : undefined;
  const roleOperation = operation?.role === role ? operation : undefined;
  const pending = roleOperation?.status === 'pending';
  return (
    <article className="glass-inset flex min-w-0 flex-col gap-1.5 px-3 py-2.5" aria-label={label}>
      <h3 className="text-[13px] font-[650]">{label}</h3>
      <div className="flex min-h-8 items-center gap-1.5">
        {options.length > 0 ? <>
          <Select value={selected?.id ?? null} disabled={pending || actions.routeBusy(role)} onValueChange={(id, details) => {
            // Closed-trigger typeahead can change the value without an explicit selection.
            if (details.reason !== 'item-press') return;
            const runner = options.find((option) => option.id === id);
            if (runner && runner.id !== selected?.id) actions.request('route', runner, role);
          }}>
            <SelectTrigger aria-label={`${label} route`}
              className="inline-flex min-w-0 grow shrink-0 border-border bg-background bg-clip-padding py-0 font-medium transition-all hover:bg-muted hover:text-foreground disabled:pointer-events-none aria-expanded:bg-muted aria-expanded:text-foreground data-placeholder:text-inherit dark:border-input [&_svg]:text-current">
              <SelectValue className="block! min-w-0 truncate" placeholder="Choose a runner" />
            </SelectTrigger>
            <SelectContent align="start" alignItemWithTrigger={false} className="min-w-32">
              <SelectGroup>
                {options.map((runner) => <SelectItem key={runner.id} value={runner.id}
                  disabled={actions.busy(runner.id)}>{runner.id}</SelectItem>)}
              </SelectGroup>
            </SelectContent>
          </Select>
          {selected && <RunnerBadge value={selected.state} />}
          {selected && primaryRunnerAction(selected) === 'start' && (
            <Button variant="outline" size="sm" disabled={pending || actions.busy(selected.id)}
              onClick={() => actions.request('start', selected, role)}>Start</Button>
          )}
        </> : <>
          <span className="text-muted-foreground">No runner</span>
          <Button variant="outline" size="sm" onClick={() => openNewRunner({ role })}>Launch</Button>
        </>}
      </div>
      {selected && selected.id !== serving && <p className="text-xs text-secondary-text">
        {serving ? <>Serving <strong className="font-medium">{serving}</strong> until the selected runner starts.</> : 'No active route.'}
      </p>}
      {pending && targetId && <RunnerProgress api={api} actions={actions} id={targetId} />}
      {roleOperation?.status === 'error' && targetId && <InlineError message={roleOperation.message} onDismiss={() => actions.dismiss(targetId)} />}
    </article>
  );
}

function LedgerRow({ selected, ...props }: ComponentProps<typeof TableRow> & { selected?: boolean }) {
  return <TableRow data-selected={selected} className={cn(
    'border-0 transition-none',
    selected ? 'bg-(--selected) hover:bg-(--selected) has-aria-expanded:bg-(--selected)'
      : 'hover:bg-transparent has-aria-expanded:bg-transparent',
  )} {...props} />;
}

function RunnersTable({ api, rows, routes, selectedId, actions, onEdit }: {
  api: ApiClient;
  rows: readonly Runner[];
  routes: WorkspaceSnapshot['routes'];
  selectedId: string | null;
  actions: RunnerActions;
  onEdit: (runner: Runner) => void;
}) {
  const [sort, setSort] = useState<{ key: RunnerSortKey; direction: SortDirection }>({ key: 'id', direction: 'ascending' });
  const [parameters] = useSearchParams();
  return (
    <div className="glass-card min-w-0 overflow-auto [&>[data-slot=table-container]]:contents">
      <Table aria-label="Runners" className={cn(
        'min-w-[600px] table-fixed border-collapse text-left text-[12px]',
        '[&_th]:h-auto [&_th]:font-bold [&_th]:text-inherit',
        '[&_:is(th,td)]:truncate [&_:is(th,td)]:border-b [&_:is(th,td)]:border-[color:var(--hairline)]',
        '[&_:is(th,td)]:px-1.5 [&_:is(th,td)]:py-[7px] [&_tr>*:first-child]:ps-3 [&_tr>*:last-child]:pe-3',
        '[&_tbody:last-child_tr:last-child>*]:border-b-0 [&_tr:has(+_tr[data-feedback])>*]:border-b-0',
        '[&_tr[data-feedback]>td]:pt-px [&_tr[data-feedback]>td]:whitespace-normal',
        '[&_[data-column=id]]:w-[max(76px,13%)] [&_[data-column=role]]:w-[72px] [&_[data-column=runtime]]:w-[76px]',
        '[&_[data-column=backend]]:w-[66px] [&_[data-column=state]]:w-[90px] [&_[data-column=health]]:w-[78px]',
        '[&_thead_th:last-child]:w-[92px]',
      )}>
        <TableHeader className="bg-(--glass-inset-bg) text-secondary-text [&_tr]:border-0"><LedgerRow>
          {runnerSortColumns.map(([key, label]) => (
            <TableHead key={key} scope="col" data-column={key} aria-sort={key === sort.key ? sort.direction : undefined}>
              <Button type="button" variant="ghost"
                className="h-auto cursor-pointer gap-0.5 rounded-none border-0 p-0 text-[length:inherit] leading-[inherit] font-bold transition-none hover:bg-transparent hover:text-inherit focus-visible:ring-0 active:not-aria-[haspopup]:translate-y-0 dark:hover:bg-transparent"
                onClick={() => setSort({ key, direction: key === sort.key && sort.direction === 'ascending' ? 'descending' : 'ascending' })}>
                {label}
                {key === sort.key && (sort.direction === 'ascending' ? <ChevronUp className="size-3" aria-hidden="true" /> : <ChevronDown className="size-3" aria-hidden="true" />)}
              </Button>
            </TableHead>
          ))}
          <TableHead scope="col">Actions</TableHead>
        </LedgerRow></TableHeader>
        {sortRunners(rows, sort.key, sort.direction).map((runner) => {
          const { id, modelId, state, health, role, runtime, backend, device, lastError } = runner;
          const selected = id === selectedId;
          const primary = primaryRunnerAction(runner);
          const busy = actions.busy(id) || actions.routeBusy(role);
          const routed = routes[role] === id;
          const operation = actions.operations.get(id);
          const actionError = operation?.status === 'error' && operation.action !== 'route' ? operation.message : undefined;
          const detailSearch = new URLSearchParams(parameters);
          detailSearch.set('runner', id);
          if (detailSearch.get('tab') === 'capabilities' && Object.keys(runner.capabilities ?? {}).length === 0) detailSearch.delete('tab');
          return (
            <TableBody key={id} aria-label={id}>
              <LedgerRow selected={selected}>
                <TableHead scope="row" title={id}>
                  <Link className="block max-w-full truncate text-primary hover:underline" to={{ search: detailSearch.toString() }}
                    aria-current={selected ? 'true' : undefined}>{id}</Link>
                  {runner.sourcePath && <RunnerSourceBadge />}
                </TableHead>
                <TableCell title={modelId}>{modelId || '—'}</TableCell>
                <TableCell>{runnerRoleLabel(role)}</TableCell>
                <TableCell>{runnerRuntimeLabel(runtime)}</TableCell>
                <TableCell title={[backend, device].filter(Boolean).join(' · ')}>{backend || '—'}{device && <small className="block truncate text-muted-foreground">{device}</small>}</TableCell>
                <TableCell><RunnerBadge value={state} />{routed && <small className="block text-primary">Routed</small>}</TableCell>
                <TableCell><RunnerBadge value={health || 'unknown'} kind="health" /></TableCell>
                <TableCell>
                  <div className="flex items-center justify-end gap-1">
                    {primary && <Button variant="outline" size="xs" disabled={busy} onClick={() => actions.request(primary, runner)}>{runnerActionText[primary].label}</Button>}
                    <DropdownMenu>
                      <DropdownMenuTrigger render={<Button variant="outline" size="icon-xs" aria-label={`Actions for ${id}`} />} disabled={busy}>
                        <Ellipsis aria-hidden="true" />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuGroup>
                          {runner.launch && <>
                            <DropdownMenuItem onClick={() => actions.request('restart', runner)}>Restart</DropdownMenuItem>
                            <DropdownMenuItem onClick={() => onEdit(runner)}>{runner.sourcePath ? 'View file' : 'Edit'}</DropdownMenuItem>
                          </>}
                          <DropdownMenuItem onClick={() => actions.request('route', runner)}>Set as route</DropdownMenuItem>
                          {!runner.sourcePath && <DropdownMenuItem variant="destructive" onClick={() => actions.request('remove', runner)}>Remove</DropdownMenuItem>}
                        </DropdownMenuGroup>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </TableCell>
              </LedgerRow>
              {(actions.busy(id) || actionError || lastError) && (
                <LedgerRow data-feedback selected={selected}><TableCell colSpan={runnerSortColumns.length + 1}>
                  {actions.busy(id) && <RunnerProgress api={api} actions={actions} id={id} />}
                  {actionError && <InlineError message={actionError} onDismiss={() => actions.dismiss(id)} />}
                  {!actions.busy(id) && lastError && !actionError && <p className="text-xs text-destructive">{runnerErrorText(lastError)}</p>}
                </TableCell></LedgerRow>
              )}
            </TableBody>
          );
        })}
      </Table>
    </div>
  );
}

export function Runners({ api, projection, selectedRoutes, queryError, actions }: {
  api: ApiClient;
  projection?: WorkspaceSnapshot;
  selectedRoutes?: Record<string, string>;
  queryError?: Error | null;
  actions: RunnerActions;
}) {
  const openNewRunner = useOpenNewRunner();
  const [parameters, setParameters] = useSearchParams();
  const [editingId, setEditingId] = useState<string>();
  const rows = visibleRunners(projection?.runners ?? []);
  const selected = rows.find(({ id }) => id === parameters.get('runner'));
  const selections = projection?.selectedRoutes ?? selectedRoutes;
  function edit(runner: Runner) {
    actions.dismiss(runner.id);
    const next = new URLSearchParams(parameters);
    next.set('runner', runner.id);
    next.set('tab', 'configuration');
    setParameters(next);
    setEditingId(runner.sourcePath ? undefined : runner.id);
  }

  return (
    <div className="grid gap-3">
      <section className="glass-card grid gap-1 p-(--card-pad) [&_p]:text-secondary-text" aria-labelledby="runner-api-heading">
        <header className="flex min-w-0 items-center justify-between gap-2">
          <SectionHeading id="runner-api-heading">API routes</SectionHeading>
          <p>Which runner answers each role on <code>/v1</code>.</p>
        </header>
        {projection ? <div className="grid grid-cols-4 gap-2.5">
          {runnerRoles.map((role) => <RoleRoute key={role} api={api} role={role} runners={rows}
            selection={selections?.[role]} serving={projection.routes[role]} actions={actions} />)}
        </div> : queryError ? <InlineError message={feedbackError(queryError, 'The runners could not be loaded.')} />
          : <p role="status">Loading runners…</p>}
      </section>
      <section className="grid gap-3" aria-labelledby="runners-heading">
        <header className="flex min-w-0 items-center justify-between gap-2">
          <SectionHeading id="runners-heading">Runners</SectionHeading>
          <Button onClick={() => openNewRunner()}><Plus data-icon="inline-start" aria-hidden="true" />New runner</Button>
        </header>
        {projection && (rows.length > 0 ? (
          <div className="grid min-w-0 items-start gap-3 data-[detail=true]:grid-cols-[minmax(0,1fr)_minmax(330px,35%)]" data-detail={Boolean(selected)}>
            <RunnersTable api={api} rows={rows} routes={projection.routes} selectedId={selected?.id ?? null}
              actions={actions} onEdit={edit} />
            {selected && (
              <RunnerDetail key={selected.id} api={api} runner={selected} actions={actions}
                routed={projection.routes[selected.role] === selected.id} editing={editingId === selected.id}
                routeSelected={selections?.[selected.role] === selected.id}
                onEdit={() => edit(selected)} onEndEdit={() => setEditingId((current) => current === selected.id ? undefined : current)} />
            )}
          </div>
        ) : <p className="glass-card grid gap-1 p-(--card-pad)">Launch a runner to serve requests.</p>)}
      </section>
    </div>
  );
}
