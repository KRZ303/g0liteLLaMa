import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import {
  Activity, ChevronRight, CircleAlert, Copy, FlaskConical, LibraryBig, MessageSquare,
  Server, Settings, UserRound, Wrench,
} from 'lucide-react';
import { Link, Navigate, useLocation, useNavigate } from 'react-router';
import type { ApiClient } from '@/lib/api/client';
import type { NativeBridge } from '@/lib/native';
import type { CommittedEvent } from '@/lib/api/sse';
import type { Task, WorkspaceSnapshot } from '@/lib/workspace';
import { canRunnerAction, visibleRunners } from '@/features/runners/runners';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { cn } from '@/lib/utils';
import { ActivityPanel, useActivityPanel } from './Activity';
import { BrandMark } from './BrandMark';
import { Chat } from './Chat';
import { CommandPalette } from './CommandPalette';
import { resolveAddress } from './addresses';
import { InlineError, toastResult } from './feedback';
import { connectionLabel, type ServiceConnection } from './gates';
import { NewRunner } from './NewRunner';
import { openNewRunner } from './new-runner-draft';
import { RunnerConfirmation, Runners } from './Runners';
import { useRunnerActions } from './runner-actions';
import { cycleAccent, cycleTheme } from './theme';
import { Settings as SettingsPage } from './Settings';
import { Setup } from './Setup';
import { Library } from './Library';
import { Tools } from './Tools';

const links = [
  { page: 'Runners', to: '/', icon: Server },
  { page: 'Chat', to: '/chat', icon: MessageSquare },
  { page: 'Tools', to: '/tools/embeddings', icon: FlaskConical },
  { page: 'Library', to: '/library/models', icon: LibraryBig },
  { page: 'Settings', to: '/settings/account', icon: Settings },
] as const;

function trackWorkspaceBottom(workspace: HTMLElement | null) {
  if (!workspace) return;
  const root = document.documentElement;
  const observer = new ResizeObserver(() => {
    root.style.setProperty('--toast-workspace-bottom', `${window.innerHeight - workspace.getBoundingClientRect().bottom}px`);
  });
  observer.observe(workspace, { box: 'border-box' });
  return () => {
    observer.disconnect();
    root.style.removeProperty('--toast-workspace-bottom');
  };
}

interface FrameProps {
  api: ApiClient;
  baseOrigin: string;
  connectionState: ServiceConnection['state'];
  connectionDetail: string;
  eventConnected: boolean;
  logConnected: boolean;
  onCheckConnection: () => void;
  onSignOut?: () => Promise<void>;
  onPasswordChanged: () => void;
  nativeBridge?: NativeBridge;
  setupOpen: number | null;
  setupIncomplete: boolean | null;
  apiAddress: string;
  tasks: readonly Task[];
  snapshotReady: boolean;
  events: CommittedEvent[];
  runners?: Pick<WorkspaceSnapshot, 'runners' | 'routes'>;
  runnersError?: Error | null;
  selectedRoutes?: Record<string, string>;
  children?: ReactNode;
}

function Rail({ activePage, setupOpen, addresses }: {
  activePage: string; setupOpen: number | null; addresses: Record<string, string>;
}) {
  const destinations = setupOpen ? [{ page: 'Setup', to: '/setup', icon: Wrench }, ...links] : links;
  return (
    <aside className="glass-chrome row-span-full min-h-0 overflow-auto rounded-xl">
      <div className="flex min-h-[var(--topbar-height)] items-center gap-3 border-b border-[color:var(--hairline)] px-4 font-display tracking-[-0.03em]">
        <BrandMark />
        <strong>g0liteLLaMa</strong>
      </div>
      <nav className="grid gap-1 px-2.5 pt-3 pb-3.5" aria-label="Workspace">
        {destinations.map(({ page, to, icon: Icon }) => {
          const active = activePage === page;
          return (
            <Link
              className={cn(
                'relative grid min-h-[var(--nav-item-height)] grid-cols-[var(--nav-icon)_minmax(0,1fr)_auto] items-center gap-[var(--nav-gap)] rounded-md border pr-3 pl-4 text-[calc(var(--ui-font)_-_0.5px)]',
                active ? [
                  'border-[color:color-mix(in_srgb,var(--identity-end)_30%,transparent)] font-semibold text-primary-text',
                  'bg-[color:color-mix(in_srgb,var(--identity-end)_12%,var(--glass-inset-bg))]',
                  'bg-[linear-gradient(100deg,color-mix(in_srgb,var(--identity-start)_20%,transparent),color-mix(in_srgb,var(--identity-end)_16%,transparent))]',
                  '[box-shadow:var(--glass-highlight),0_8px_22px_-12px_color-mix(in_srgb,var(--identity-end)_70%,transparent)]',
                  "before:absolute before:inset-[22%_auto_22%_6px] before:w-[3px] before:rounded-full before:bg-[linear-gradient(180deg,var(--identity-start),var(--identity-end))] before:[box-shadow:0_0_12px_color-mix(in_srgb,var(--identity-start)_70%,transparent)] before:content-['']",
                ] : 'border-transparent font-medium text-secondary-text hover:border-border hover:bg-[var(--hover)] hover:text-primary-text',
              )}
              key={page}
              to={addresses[page] ?? to}
              aria-current={active ? 'page' : undefined}
            >
              <Icon className="size-[var(--nav-icon)]" aria-hidden="true" />
              <span>{page}</span>
              {page === 'Setup' ? (
                <>
                  <span className="font-mono text-[smaller] text-secondary-text" aria-hidden="true">{setupOpen}</span>
                  <span className="sr-only">{setupOpen} open steps</span>
                </>
              ) : active ? <ChevronRight className="size-[var(--nav-icon)] text-[color:var(--identity-end)]" aria-hidden="true" /> : null}
            </Link>
          );
        })}
      </nav>
    </aside>
  );
}

function AccountMenu({ onSignOut, signingOut, error, dismissError }: {
  onSignOut?: () => void;
  signingOut: boolean;
  error: string;
  dismissError: () => void;
}) {
  return (
    <div className="relative">
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="outline" size="icon" aria-label="Account menu" />}>
          <UserRound aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuGroup>
            <DropdownMenuItem render={<Link to="/settings/account" />}>Account and API key</DropdownMenuItem>
            <DropdownMenuItem render={<Link to="/settings/appearance" />}>Appearance</DropdownMenuItem>
            {onSignOut && <DropdownMenuItem disabled={signingOut} onClick={onSignOut}>Sign out</DropdownMenuItem>}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      <FrameError message={error} onDismiss={dismissError} />
    </div>
  );
}

function FrameError({ message, onDismiss }: { message: string; onDismiss: () => void }) {
  return message ? (
    <div className="glass-chrome absolute top-full right-0 mt-2 w-max max-w-[280px] rounded-md px-3 py-2 text-danger">
      <InlineError message={message} onDismiss={onDismiss} />
    </div>
  ) : null;
}

function Connection({ connectionState, connectionDetail, eventConnected, logConnected, onCheckConnection }: Pick<
  FrameProps, 'connectionState' | 'connectionDetail' | 'eventConnected' | 'logConnected' | 'onCheckConnection'
>) {
  const label = connectionLabel[connectionState];

  return (
    <Popover>
      <PopoverTrigger render={<Button variant="outline" className="font-mono [font-size:calc(var(--ui-font)_-_4px)]" />}>
        <span
          className="size-[7px] rounded-full bg-danger [box-shadow:0_0_0_3px_color-mix(in_srgb,var(--danger)_15%,transparent)] data-[online=true]:bg-success data-[online=true]:[box-shadow:0_0_0_3px_color-mix(in_srgb,var(--success)_15%,transparent)]"
          data-online={connectionState === 'online'} aria-hidden="true" />
        {label}
      </PopoverTrigger>
      <PopoverContent align="end">
        <p className="text-secondary-text">{connectionDetail}</p>
        <dl className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-1 text-secondary-text">
          <dt>Event stream</dt><dd className="text-primary-text">{eventConnected ? 'Connected' : 'Disconnected'}</dd>
          <dt>Log stream</dt><dd className="text-primary-text">{logConnected ? 'Connected' : 'Disconnected'}</dd>
        </dl>
        <Button variant="outline" onClick={onCheckConnection}
          disabled={connectionState === 'loading' || connectionState === 'reconnecting'}>Check connection</Button>
      </PopoverContent>
    </Popover>
  );
}

function ApiAddress({ address }: { address: string }) {
  const [error, setError] = useState('');

  async function copyAddress() {
    setError('');
    try {
      await navigator.clipboard.writeText(address);
      toastResult('API address', 'copied.');
    } catch {
      setError('Select the address and copy it manually.');
      toastResult('API address', 'could not be copied.', { error: true });
    }
  }

  return (
    <div className="relative flex min-w-0 items-center gap-2">
      <code className="min-w-0 truncate text-[calc(var(--ui-font)_-_3px)] text-secondary-text" title={address}>{address}</code>
      <Button className="shrink-0" variant="outline" size="sm" onClick={copyAddress} aria-label="Copy API address">
        <Copy data-icon="inline-start" aria-hidden="true" />
        Copy
      </Button>
      <FrameError message={error} onDismiss={() => setError('')} />
    </div>
  );
}

export function Frame(props: FrameProps) {
  const location = useLocation();
  const navigate = useNavigate();
  const [landingKey, setLandingKey] = useState<string | null>(location.key);
  const [signingOut, setSigningOut] = useState(false);
  const [signOutError, setSignOutError] = useState('');
  const [acknowledgedFailures, setAcknowledgedFailures] = useState<Set<string>>();
  const [addresses, setAddresses] = useState<Record<string, string>>({});
  const scrollOffsets = useRef(new Map<string, number>());
  const activityOpen = useActivityPanel((state) => state.open);
  const setActivityOpen = useActivityPanel((state) => state.setOpen);
  const selectTask = useActivityPanel((state) => state.selectTask);
  const runnerActions = useRunnerActions(props.api, props.runners?.routes);
  const legacyLaunch = location.pathname === '/' && location.state?.newRunner === true;
  useEffect(() => {
    if (!legacyLaunch) return;
    openNewRunner();
    void navigate({ pathname: '/', search: location.search, hash: location.hash }, { replace: true });
  }, [legacyLaunch, location.search, location.hash, navigate]);
  const running = props.tasks.filter(({ status }) => status === 'pending' || status === 'running').length;
  const failed = props.tasks.filter(({ status, id }) => status === 'failed' && !acknowledgedFailures?.has(id));
  if (props.snapshotReady && (!acknowledgedFailures || activityOpen && failed.length > 0)) {
    setAcknowledgedFailures(new Set([...(acknowledgedFailures ?? []), ...failed.map(({ id }) => id)]));
  }

  async function signOut() {
    if (!props.onSignOut || signingOut) return;
    setSigningOut(true);
    setSignOutError('');
    try {
      await props.onSignOut();
    } catch {
      setSignOutError('Try signing out again.');
      toastResult('Account', 'could not sign out.', { error: true });
    }
    setSigningOut(false);
  }
  const selectedId = location.pathname === '/' ? new URLSearchParams(location.search).get('runner') : null;
  const checkingLanding = landingKey === location.key && !selectedId;
  const address = resolveAddress(location.pathname, checkingLanding ? props.setupIncomplete : false);
  if (landingKey !== null && (!checkingLanding || 'destination' in address)) {
    setLandingKey(null);
  }

  const destination = 'destination' in address ? address.destination : undefined;
  const page = destination?.page ?? 'Checking setup';
  const section = destination && 'section' in destination ? destination.section : undefined;
  const onRunners = page === 'Runners';
  const workspacePath = destination ? location.pathname : '';
  const workspaceAddress = workspacePath + location.search;
  if (workspacePath && addresses[page] !== workspaceAddress) {
    setAddresses({ ...addresses, [page]: workspaceAddress });
  }
  useLayoutEffect(() => {
    if (workspacePath) document.getElementById('main-content')?.scrollTo(0, scrollOffsets.current.get(workspacePath) ?? 0);
  }, [workspacePath]);

  if ('redirect' in address) {
    return (
      <Navigate
        to={{ pathname: address.redirect, search: location.search, hash: location.hash }}
        state={address.state}
        replace
      />
    );
  }

  const runnersAddress = addresses.Runners ?? '/';
  const listedRunners = visibleRunners(props.runners?.runners ?? []);
  const selectedRunner = listedRunners.find(({ id }) => id === selectedId);
  const runnerCommands = selectedRunner && !runnerActions.busy(selectedRunner.id) && !runnerActions.routeBusy(selectedRunner.role)
    ? (['start', 'stop', 'restart'] as const).filter((action) => canRunnerAction(selectedRunner, action)).map((action) => ({
        id: `runner-action-${action}`,
        label: action === 'start' ? 'Start' : action === 'stop' ? 'Stop' : 'Restart',
        detail: selectedRunner.id,
        run: () => runnerActions.request(action, selectedRunner),
      }))
    : [];

  return (
    <div className={cn(
      'aurora grid h-dvh grid-cols-[var(--rail-width)_minmax(0,1fr)] gap-[var(--shell-gap)] p-[var(--shell-pad)]',
      activityOpen ? 'grid-rows-[var(--topbar-height)_minmax(0,1fr)_auto]' : 'grid-rows-[var(--topbar-height)_minmax(0,1fr)]',
    )}>
      <a className="fixed top-3 left-3 z-2 -translate-y-[180%] rounded-sm bg-primary px-3.5 py-[9px] font-bold text-primary-foreground focus:translate-y-0" href="#main-content" onClick={(event) => {
        event.preventDefault();
        document.getElementById('main-content')?.focus();
      }}>
        Skip to workspace
      </a>
      <Rail activePage={page} setupOpen={props.setupOpen} addresses={addresses} />
      <header className="glass-chrome z-1 grid min-w-0 grid-cols-[minmax(max-content,1fr)_minmax(0,max-content)_repeat(4,max-content)] items-center gap-2.5 rounded-xl pr-3.5 pl-5">
        <h1 className="font-display text-[calc(var(--ui-font)_+_1px)] font-bold">{page}</h1>
        <ApiAddress address={props.apiAddress} />
        <CommandPalette tasks={props.tasks} runners={listedRunners} runnerCommands={runnerCommands} runnersAddress={runnersAddress}
          activityOpen={activityOpen} onSelectTask={selectTask}
          onToggleActivity={() => {
            setActivityOpen(!activityOpen);
            toastResult('Activity', activityOpen ? 'closed.' : 'opened.');
          }}
          onCycleTheme={() => toastResult('Theme', `set to ${cycleTheme()}.`, { link: { href: '/settings/appearance', label: 'Appearance' } })}
          onCycleAccent={() => toastResult('Accent', `set to ${cycleAccent()}.`, { link: { href: '/settings/appearance', label: 'Appearance' } })}
          onSignOut={props.onSignOut ? signOut : undefined} />
        <Button variant="outline" aria-expanded={activityOpen} aria-controls={activityOpen ? 'activity-panel' : undefined}
          onClick={() => setActivityOpen(!activityOpen)}>
          <Activity data-icon="inline-start" aria-hidden="true" />
          Activity
          {running > 0 && <>
            <span className="rounded-sm bg-[var(--hover)] px-[5px] font-mono" aria-hidden="true">{running}</span>
            <span className="sr-only">{running} running {running === 1 ? 'task' : 'tasks'}</span>
          </>}
          {acknowledgedFailures && !activityOpen && failed.length > 0 && <CircleAlert className="text-danger" role="img" aria-label="New task failure" />}
        </Button>
        <Connection
          connectionState={props.connectionState}
          connectionDetail={props.connectionDetail}
          eventConnected={props.eventConnected}
          logConnected={props.logConnected}
          onCheckConnection={props.onCheckConnection}
        />
        <AccountMenu onSignOut={props.onSignOut ? () => void signOut() : undefined} signingOut={signingOut}
          error={signOutError} dismissError={() => setSignOutError('')} />
      </header>
      <main id="main-content" className="min-h-0 min-w-0 overflow-auto rounded-xl border border-[color:var(--hairline)] bg-[var(--well-bg)] px-[var(--workspace-pad-x)] py-[var(--workspace-pad-y)]" tabIndex={-1} ref={trackWorkspaceBottom} onScroll={(event) => {
        if (workspacePath) scrollOffsets.current.set(workspacePath, event.currentTarget.scrollTop);
      }}>
        {props.children}
        {onRunners ? (
          <Runners api={props.api} projection={props.runners} queryError={props.runnersError}
            selectedRoutes={props.selectedRoutes} actions={runnerActions} />
        ) : page === 'Chat' ? (
          <Chat api={props.api} baseOrigin={props.baseOrigin} projection={props.runners}
            runnerQueryError={props.runnersError} actions={runnerActions} fromSetup={location.state?.fromSetup === true} />
        ) : page === 'Library' && (section === 'Models' || section === 'Runtimes') ? (
          <Library api={props.api} tasks={props.tasks} runners={props.runners?.runners} section={section} />
        ) : page === 'Tools' && (section === 'Embeddings' || section === 'Rerank' || section === 'Benchmark') ? (
          <Tools api={props.api} section={section} ready={props.snapshotReady} />
        ) : page === 'Settings' && section ? (
          <SettingsPage section={section} api={props.api} apiAddress={props.apiAddress} bridge={props.nativeBridge}
            onSignOut={props.onSignOut} onPasswordChanged={props.onPasswordChanged} runners={props.runners?.runners} />
        ) : page === 'Setup' ? (
          <Setup api={props.api} tasks={props.tasks} runners={props.runners?.runners} ready={props.snapshotReady} />
        ) : <p role="status">Checking setup steps…</p>}
      </main>
      <ActivityPanel api={props.api} tasks={props.tasks} events={props.events} />
      <NewRunner api={props.api} />
      <RunnerConfirmation actions={runnerActions} />
    </div>
  );
}
