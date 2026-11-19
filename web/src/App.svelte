<script lang="ts">
  import {
    Activity,
    ChartNoAxesCombined,
    ClipboardList,
    ChevronRight,
    Command,
    FileX2,
    Gauge,
    HardDrive,
    ListX,
    MessageSquareText,
    MonitorCog,
    Pause,
    PanelBottomClose,
    PanelBottomOpen,
    PanelRightClose,
    PanelRightOpen,
    Play,
    RefreshCw,
    Search,
    X,
  } from '@lucide/svelte';
  import {
    ApiError,
    createApiClient,
    subscribeEvents,
    subscribeLogsAndStatus,
    type ApiClient,
    type InvalidationCause,
    type LogEntry,
  } from './lib/api';
  import Chat from './features/chat/Chat.svelte';
  import SignIn from './features/account/SignIn.svelte';
  import CommandCenter from './features/command-center/CommandCenter.svelte';
  import Launch from './features/launch/Launch.svelte';
  import type { LaunchPreset } from './features/launch/launch';
  import Benchmarks from './features/benchmarks/Benchmarks.svelte';
  import Resources from './features/resources/Resources.svelte';
  import { readRuntimeInventory } from './features/resources/resources';
  import Setup from './features/setup/Setup.svelte';
  import { setupSteps } from './features/setup/setup';
  import System from './features/system/System.svelte';
  import {
    boundedAppend,
    loadWorkspaceSnapshot,
    LOG_SEVERITIES,
    matchesLog,
    parseLeadingLogSeverity,
    sanitizeStructuredEvidence,
    type LogSeverity,
    type WorkspaceSnapshot,
  } from './lib/workspace';
  import {
    applyTargetedUpdates,
    createRefreshCoordinator,
    refreshPlan,
    targetsForCause,
  } from './lib/connection';
  import {
    createNativeBridge,
    isNativeSession,
    type NativeBridge,
  } from './lib/native';
  import { onMount, tick } from 'svelte';
  import { establishNativeSession } from './lib/session';

  type DestinationName =
    | 'Dashboard'
    | 'Chat'
    | 'Benchmarks'
    | 'Setup'
    | 'Resources'
    | 'System';
  type DestinationGroup = 'Operate' | 'Manage';
  type IconComponent = typeof Gauge;
  type ServiceState =
    | 'loading'
    | 'online'
    | 'degraded'
    | 'offline'
    | 'reconnecting'
    | 'unauthorized'
    | 'fatal';
  type ThemeChoice = 'system' | 'dark' | 'light';
  type AccentChoice = 'bone' | 'iris' | 'peony';
  type PaletteGroup = 'Navigate' | 'Actions' | 'Entities';

  interface Destination {
    name: DestinationName;
    group: DestinationGroup;
    path: string;
    icon: IconComponent;
    description: string;
  }

  interface PaletteItem {
    id: string;
    group: PaletteGroup;
    label: string;
    detail: string;
    keywords: string;
    run: () => void;
  }

  interface ActivityItem {
    id: number;
    message: string;
    tone: 'neutral' | 'success' | 'warning' | 'danger';
    time: string;
  }

  interface DurableActivity {
    id: string;
    revision: number;
    type: string;
    source?: string;
    payload?: unknown;
    time: string;
  }

  interface StoredSize {
    value: number;
    viewportWidth: number;
    viewportHeight: number;
    dpr: number;
  }

  // Severity is parsed once when the line arrives so the filter and every
  // render read a cached value instead of re-running the label regex.
  type LogRow = LogEntry & { severity: LogSeverity };

  // Per-workspace hue. `--card-hue` cascades, so tagging the workspace gives
  // every floating widget inside it a matching wash, hover border, and accent
  // until a widget declares its own `data-hue`.
  const workspaceHues: Record<DestinationName, string> = {
    Dashboard: 'cyan',
    Chat: 'pink',
    Benchmarks: 'violet',
    Setup: 'emerald',
    Resources: 'emerald',
    System: 'amber',
  };

  const destinations: Destination[] = [
    {
      name: 'Dashboard',
      group: 'Operate',
      path: '/',
      icon: Gauge,
      description: 'Hardware, runtimes, models, and active routes',
    },
    {
      name: 'Chat',
      group: 'Operate',
      path: '/chat',
      icon: MessageSquareText,
      description: 'Runner-targeted conversations',
    },
    {
      name: 'Benchmarks',
      group: 'Operate',
      path: '/benchmarks',
      icon: ChartNoAxesCombined,
      description: 'Retrieval and latency evidence',
    },
    {
      name: 'Setup',
      group: 'Manage',
      path: '/setup',
      icon: ClipboardList,
      description: 'Storage folders, host checks, and first-run steps',
    },
    {
      name: 'Resources',
      group: 'Manage',
      path: '/resources',
      icon: HardDrive,
      description: 'Models, runtimes, and host resources',
    },
    {
      name: 'System',
      group: 'Manage',
      path: '/system',
      icon: MonitorCog,
      description: 'Service readiness and maintenance',
    },
  ];
  const destinationGroups: DestinationGroup[] = ['Operate', 'Manage'];
  const paletteGroupOrder: PaletteGroup[] = ['Navigate', 'Actions', 'Entities'];
  const development = import.meta.env.DEV;
  const serviceOrigin = (
    development ? (import.meta.env.VITE_G0LITELLAMA_ORIGIN ?? '') : ''
  ).replace(/\/$/, '');
  const baseOrigin = serviceOrigin || window.location.origin;
  const sessionClient = createApiClient({ baseOrigin });
  // Reading the session consumes the `#g0token` fragment and strips it from
  // history before any request is made.
  let nativeDesktop = isNativeSession(baseOrigin);
  const inspectorSizeKey = 'g0litellama.shell.inspector-size.v1';
  const logSizeKey = 'g0litellama.shell.log-size.v1';
  const inspectorOpenKey = 'g0litellama.shell.inspector-open.v2';
  const logOpenKey = 'g0litellama.shell.log-open.v2';
  const themeKey = 'g0litellama.shell.theme.v1';
  const accentKey = 'g0litellama.shell.accent.v1';
  const accentChoices: AccentChoice[] = ['bone', 'iris', 'peony'];
  const defaultInspectorWidth = 320;
  const defaultLogHeight = 216;
  const minInspectorWidth = 280;
  const minLogHeight = 160;

  let activeDestination: DestinationName = 'Dashboard';
  let landingPending = false;
  let landingBusy = false;
  let landingError = '';
  let selectedContext = 'Workspace overview';
  let inspectorOpen = false;
  let logsOpen = false;
  let inspectorWidth = defaultInspectorWidth;
  let logHeight = defaultLogHeight;
  let narrow = false;
  let serviceState: ServiceState = 'loading';
  let serviceDetail = 'Checking the local core.';
  let accountUsername: string | undefined;
  let accountForm: 'create' | 'login' | undefined;
  let themeChoice: ThemeChoice = 'system';
  let accentChoice: AccentChoice = 'bone';
  let systemDark = true;
  let activityItems: ActivityItem[] = [];
  let durableActivities: DurableActivity[] = [];
  let activitySequence = 0;
  let reconnectTimer: number | undefined;
  let probeController: AbortController | undefined;
  let paletteDialog: HTMLDialogElement;
  let paletteInput: HTMLInputElement;
  let paletteOpen = false;
  let paletteQuery = '';
  let activePaletteIndex = 0;
  let paletteTrigger: HTMLElement | null = null;
  let filteredPaletteItems: PaletteItem[] = [];
  let apiClient: ApiClient | undefined;
  let nativeBridge: NativeBridge | undefined;
  let nativeDiagnosticsCopied = '';
  let developmentCapability = '';
  let exchangingCapability = false;
  let workspaceSnapshot: WorkspaceSnapshot | undefined;
  let selectedRunnerID = '';
  let logEntries: LogRow[] = [];
  let pendingLogEntries: LogRow[] = [];
  let rawLogPinned = true;
  let logFiltersOpen = false;
  let logSource = 'all';
  let logStream = 'all';
  let logLevel = 'all';
  let logText = '';
  let logsPaused = false;
  let eventStreamState = 'idle';
  let logStreamState = 'idle';
  let selectedActivityRevision: number | undefined;
  let statusAnnouncement = '';
  let runnerInFlight: Record<string, string> = {};
  let runnerActionErrors: Record<string, string> = {};
  let taskInFlight: Record<string, boolean> = {};
  let rawLogList: HTMLUListElement | undefined;
  let eventSubscription: ReturnType<typeof subscribeEvents> | undefined;
  let logSubscription: ReturnType<typeof subscribeLogsAndStatus> | undefined;
  let chatWorkspace: Chat | undefined;
  let launchWorkspace: Launch | undefined;
  let launchDialog: HTMLDialogElement | undefined;
  let launchModalOpen = false;
  let launchPreset: LaunchPreset = {};
  let launchTrigger: HTMLElement | null = null;
  let resourceRuntimeFocus = '';
  let chatMounted = false;

  // Refreshes coalesce here: a chatty core can push faster than a snapshot
  // load completes, and every pile-up must collapse into one follow-up run.
  const refreshCoordinator = createRefreshCoordinator({
    loadFull: async () => {
      if (apiClient === undefined) return;
      try {
        applyWorkspaceSnapshot(await loadWorkspaceSnapshot(apiClient));
      } catch (error) {
        addActivity(error instanceof Error ? `Workspace refresh failed: ${error.message}` : 'Workspace refresh failed.', 'warning');
      }
    },
    loadTargets: async (targets) => {
      if (apiClient === undefined) return;
      const plan = refreshPlan(targets, workspaceSnapshot !== undefined);
      try {
        if (plan.full) {
          applyWorkspaceSnapshot(await loadWorkspaceSnapshot(apiClient));
          if (plan.chat) await chatWorkspace?.refreshFromServer();
          if (plan.launch) await launchWorkspace?.refreshDiscovery();
          return;
        }
        const next = await applyTargetedUpdates(apiClient, workspaceSnapshot!, targets);
        if (plan.chat) await chatWorkspace?.refreshFromServer();
        if (plan.launch) await launchWorkspace?.refreshDiscovery();
        applyWorkspaceSnapshot(next);
      } catch (error) {
        addActivity(error instanceof Error ? `Workspace update failed: ${error.message}` : 'Workspace update failed.', 'warning');
        throw error;
      }
    },
  });

  $: activeDestinationRecord = destinations.find((item) => item.name === activeDestination)!;
  $: if (activeDestination === 'Chat') chatMounted = true;
  $: resolvedTheme = themeChoice === 'system' ? (systemDark ? 'dark' : 'light') : themeChoice;
  $: {
    serviceState;
    inspectorOpen;
    logsOpen;
    themeChoice;
    accentChoice;
    workspaceSnapshot;
    selectedRunnerID;
    filteredPaletteItems = filterPaletteItems(paletteQuery);
  }
  $: if (activePaletteIndex >= filteredPaletteItems.length) activePaletteIndex = 0;
  $: visibleLogs = logEntries.filter((entry) => matchesLog(entry, logSource, logStream, logLevel, logText));
  $: logSources = [...new Set([
    ...logEntries.map((entry) => entry.source),
    ...(logSource === 'all' ? [] : [logSource]),
  ])].sort();
  $: logStreams = [...new Set(logEntries.map((entry) => entry.stream))].sort();
  $: selectedDurableActivity = durableActivities.find((item) => item.revision === selectedActivityRevision);

  onMount(() => {
    const colorPreference = window.matchMedia('(prefers-color-scheme: dark)');
    const onColorPreference = (event: MediaQueryListEvent) => {
      systemDark = event.matches;
      applyTheme();
    };
    systemDark = colorPreference.matches;
    themeChoice = readTheme();
    applyTheme();
    accentChoice = readAccent();
    applyAccent();

    inspectorOpen = readBoolean(inspectorOpenKey, false);
    logsOpen = readBoolean(logOpenKey, false);
    updateViewport();
    inspectorWidth = readSize(
      inspectorSizeKey,
      defaultInspectorWidth,
      minInspectorWidth,
      maxInspectorWidth(),
    );
    logHeight = readSize(logSizeKey, defaultLogHeight, minLogHeight, maxLogHeight());
    addActivity('Command shell initialized.', 'neutral');
    apiClient = createApiClient({ baseOrigin, fetch: workspaceFetch });
    if (nativeDesktop) initializeNativeDesktop();
    void connectService();

    const onPopState = () => { if (accountUsername !== undefined) setDestinationFromPath(); };
    const onPageShow = (event: PageTransitionEvent) => { if (event.persisted) endWorkspaceSession(); };
    window.addEventListener('popstate', onPopState);
    window.addEventListener('pageshow', onPageShow);
    window.addEventListener('resize', updateViewport);
    colorPreference.addEventListener('change', onColorPreference);
    return () => {
      window.removeEventListener('popstate', onPopState);
      window.removeEventListener('pageshow', onPageShow);
      window.removeEventListener('resize', updateViewport);
      colorPreference.removeEventListener('change', onColorPreference);
      probeController?.abort();
      stopWorkspaceStreams();
      if (reconnectTimer !== undefined) window.clearTimeout(reconnectTimer);
    };
  });

  async function connectService(): Promise<void> {
    try {
      nativeDesktop = await establishNativeSession(baseOrigin);
      await probeService(false);
    } catch {
      serviceState = 'fatal';
      serviceDetail = 'The desktop session could not be established. Restart the desktop shell.';
    }
  }

  async function workspaceFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
    const response = await fetch(input, init);
    if (response.status === 401) endWorkspaceSession();
    return response;
  }

  function endWorkspaceSession(): void {
    if (accountUsername === undefined) return;
    accountUsername = undefined;
    stopWorkspaceStreams();
    window.location.reload();
  }

  function clamp(value: number, minimum: number, maximum: number): number {
    return Math.min(Math.max(value, minimum), maximum);
  }

  function maxInspectorWidth(): number {
    return Math.max(minInspectorWidth, Math.min(480, window.innerWidth - 560));
  }

  function maxLogHeight(): number {
    return Math.max(minLogHeight, Math.min(360, window.innerHeight - 360));
  }

  function readSize(key: string, fallback: number, minimum: number, maximum: number): number {
    try {
      const stored = JSON.parse(localStorage.getItem(key) ?? '') as StoredSize;
      const viewportChanged =
        Math.abs(stored.viewportWidth - window.innerWidth) > stored.viewportWidth * 0.34 ||
        Math.abs(stored.viewportHeight - window.innerHeight) > stored.viewportHeight * 0.34;
      const densityChanged = Math.abs(stored.dpr - window.devicePixelRatio) > 0.05;
      if (
        !Number.isFinite(stored.value) ||
        !Number.isFinite(stored.viewportWidth) ||
        !Number.isFinite(stored.viewportHeight) ||
        !Number.isFinite(stored.dpr) ||
        stored.value < minimum ||
        stored.value > maximum ||
        viewportChanged ||
        densityChanged
      ) {
        return fallback;
      }
      return stored.value;
    } catch {
      return fallback;
    }
  }

  function saveSize(key: string, value: number): void {
    const stored: StoredSize = {
      value,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
      dpr: window.devicePixelRatio,
    };
    localStorage.setItem(key, JSON.stringify(stored));
  }

  function readBoolean(key: string, fallback: boolean): boolean {
    const value = localStorage.getItem(key);
    return value === null ? fallback : value === 'true';
  }

  function updateViewport(): void {
    const nextNarrow = window.innerWidth < 900;
    if (nextNarrow && !narrow) {
      inspectorOpen = false;
      logsOpen = false;
    }
    narrow = nextNarrow;
    if (!narrow) {
      inspectorWidth = clamp(inspectorWidth, minInspectorWidth, maxInspectorWidth());
      logHeight = clamp(logHeight, minLogHeight, maxLogHeight());
    }
  }

  function readTheme(): ThemeChoice {
    const value = localStorage.getItem(themeKey);
    return value === 'dark' || value === 'light' || value === 'system' ? value : 'system';
  }

  function applyTheme(): void {
    const theme = themeChoice === 'system' ? (systemDark ? 'dark' : 'light') : themeChoice;
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
    document.querySelector('meta[name="theme-color"]')?.setAttribute(
      'content',
      theme === 'dark' ? '#09090b' : '#f3f5fd',
    );
  }

  function changeTheme(): void {
    localStorage.setItem(themeKey, themeChoice);
    applyTheme();
    addActivity(`Theme set to ${themeChoice}.`, 'neutral');
  }

  function cycleTheme(): void {
    const choices: ThemeChoice[] = ['system', 'dark', 'light'];
    themeChoice = choices[(choices.indexOf(themeChoice) + 1) % choices.length];
    changeTheme();
  }

  function readAccent(): AccentChoice {
    const value = localStorage.getItem(accentKey);
    return accentChoices.includes(value as AccentChoice) ? (value as AccentChoice) : 'bone';
  }

  // The accent is orthogonal to light/dark: `data-accent` selects the brand
  // hue, `data-theme` selects the ground, and app.css resolves both together.
  function applyAccent(): void {
    document.documentElement.dataset.accent = accentChoice;
  }

  function changeAccent(): void {
    localStorage.setItem(accentKey, accentChoice);
    applyAccent();
    addActivity(`Accent set to ${accentChoice}.`, 'neutral');
  }

  function cycleAccent(): void {
    accentChoice = accentChoices[(accentChoices.indexOf(accentChoice) + 1) % accentChoices.length];
    changeAccent();
  }

  function setDestinationFromPath(): void {
    landingPending = false;
    if (window.location.pathname === '/launch') {
      activeDestination = 'Dashboard';
      selectedContext = 'Launch runner';
      void openLaunchModal({}, false);
      return;
    }
    if (launchDialog?.open) launchDialog.close();
    launchModalOpen = false;
    launchPreset = {};
    if (window.location.pathname === '/runners') {
      history.replaceState({}, '', '/');
      activeDestination = 'Dashboard';
      selectedContext = 'Workspace overview';
      return;
    }
    const destination = destinations.find((item) => item.path === window.location.pathname);
    activeDestination = destination?.name ?? 'Dashboard';
    selectedContext = 'Workspace overview';
  }

  function navigate(destination: DestinationName, context = 'Workspace overview'): void {
    landingPending = false;
    const next = destinations.find((item) => item.name === destination)!;
    if (window.location.pathname !== next.path) history.pushState({}, '', next.path);
    activeDestination = destination;
    selectedContext = context;
    addActivity(`Opened ${destination}.`, 'neutral');
  }

  async function openLaunchModal(preset: LaunchPreset = {}, updatePath = true): Promise<void> {
    landingPending = false;
    launchTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    launchPreset = { ...preset };
    launchModalOpen = true;
    activeDestination = 'Dashboard';
    selectedContext = 'Launch runner';
    if (updatePath && window.location.pathname !== '/launch') history.pushState({}, '', '/launch');
    await tick();
    if (launchDialog !== undefined && !launchDialog.open) launchDialog.showModal();
  }

  async function closeLaunchModal(): Promise<void> {
    if (launchDialog?.open) launchDialog.close();
    launchModalOpen = false;
    launchPreset = {};
    if (window.location.pathname === '/launch') history.replaceState({}, '', '/');
    selectedContext = 'Workspace overview';
    await tick();
    launchTrigger?.focus();
    launchTrigger = null;
  }

  function installRuntime(runtime: string): void {
    resourceRuntimeFocus = runtime;
    navigate('Resources', `Install ${runtime}`);
  }

  function toggleInspector(): void {
    inspectorOpen = !inspectorOpen;
    localStorage.setItem(inspectorOpenKey, String(inspectorOpen));
  }

  function toggleLogs(): void {
    logsOpen = !logsOpen;
    localStorage.setItem(logOpenKey, String(logsOpen));
  }

  function beginInspectorResize(event: PointerEvent): void {
    if (narrow) return;
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = inspectorWidth;
    const move = (next: PointerEvent) => {
      inspectorWidth = clamp(startWidth + startX - next.clientX, minInspectorWidth, maxInspectorWidth());
    };
    const stop = () => {
      saveSize(inspectorSizeKey, inspectorWidth);
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', stop);
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', stop, { once: true });
  }

  function resizeInspectorBy(delta: number): void {
    inspectorWidth = clamp(inspectorWidth + delta, minInspectorWidth, maxInspectorWidth());
    saveSize(inspectorSizeKey, inspectorWidth);
  }

  function onInspectorResizeKey(event: KeyboardEvent): void {
    if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      event.preventDefault();
      resizeInspectorBy(event.key === 'ArrowLeft' ? 16 : -16);
    }
  }

  function beginLogResize(event: PointerEvent): void {
    event.preventDefault();
    const startY = event.clientY;
    const startHeight = logHeight;
    const move = (next: PointerEvent) => {
      logHeight = clamp(startHeight + startY - next.clientY, minLogHeight, maxLogHeight());
    };
    const stop = () => {
      saveSize(logSizeKey, logHeight);
      window.removeEventListener('pointermove', move);
      window.removeEventListener('pointerup', stop);
    };
    window.addEventListener('pointermove', move);
    window.addEventListener('pointerup', stop, { once: true });
  }

  function resizeLogsBy(delta: number): void {
    logHeight = clamp(logHeight + delta, minLogHeight, maxLogHeight());
    saveSize(logSizeKey, logHeight);
  }

  function onLogResizeKey(event: KeyboardEvent): void {
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      event.preventDefault();
      resizeLogsBy(event.key === 'ArrowUp' ? 16 : -16);
    }
  }

  function addActivity(message: string, tone: ActivityItem['tone']): void {
    activitySequence += 1;
    activityItems = [
      ...activityItems.slice(-49),
      {
        id: activitySequence,
        message,
        tone,
        time: new Intl.DateTimeFormat(undefined, {
          hour: '2-digit',
          minute: '2-digit',
          second: '2-digit',
        }).format(new Date()),
      },
    ];
  }

  function clearActivity(): void {
    activityItems = [];
    durableActivities = [];
    selectedActivityRevision = undefined;
  }

  function clearLogs(): void {
    logEntries = [];
    pendingLogEntries = [];
    rawLogPinned = true;
  }

  function announce(message: string): void {
    statusAnnouncement = '';
    void tick().then(() => {
      statusAnnouncement = message;
    });
  }

  function applyWorkspaceSnapshot(next: WorkspaceSnapshot): void {
    const previous = workspaceSnapshot;
    workspaceSnapshot = next;
    if (selectedRunnerID !== '' && !next.runners.some((runner) => runner.id === selectedRunnerID)) {
      const missing = selectedRunnerID;
      selectedRunnerID = '';
      if (logSource === `runner:${missing}`) logSource = 'all';
      const message = `Runner ${missing} is no longer present. Selection cleared.`;
      addActivity(message, 'warning');
      announce(message);
    }
    if (previous !== undefined) {
      for (const task of next.tasks) {
        const prior = previous.tasks.find((candidate) => candidate.id === task.id);
        if (prior?.status !== task.status) {
          const message = `Task ${task.id} is ${task.status}.`;
          addActivity(message, task.status === 'failed' ? 'danger' : task.status === 'cancelled' ? 'warning' : 'neutral');
          announce(message);
        }
      }
    }
  }

  function activeRunnerTask(id: string): WorkspaceSnapshot['tasks'][number] | undefined {
    return workspaceSnapshot?.tasks.find((task) =>
      (task.status === 'pending' || task.status === 'running') && task.statePath?.startsWith(`runners.${id}.`),
    );
  }

  function taskDetail(task: WorkspaceSnapshot['tasks'][number]): string {
    if (task.status === 'failed' && task.error) return task.error;
    return task.progress?.message || task.summary || task.error || task.id;
  }

  function appendLog(entry: LogEntry): void {
    const row: LogRow = { ...entry, severity: parseLeadingLogSeverity(entry.line) };
    if (logsPaused) {
      pendingLogEntries = boundedAppend(pendingLogEntries, row, 500);
      return;
    }
    logEntries = boundedAppend(logEntries, row, 500);
    void tick().then(() => scrollRawLogs(false));
  }

  function onRawLogScroll(): void {
    if (rawLogList === undefined) return;
    rawLogPinned = rawLogList.scrollTop + rawLogList.clientHeight >= rawLogList.scrollHeight - 24;
  }

  function scrollRawLogs(force: boolean): void {
    if (rawLogList === undefined || (!force && !rawLogPinned)) return;
    rawLogList.scrollTo({ top: rawLogList.scrollHeight });
    rawLogPinned = true;
  }

  function toggleLogPause(): void {
    logsPaused = !logsPaused;
    if (logsPaused || pendingLogEntries.length === 0) return;
    logEntries = [...logEntries, ...pendingLogEntries].slice(-500);
    pendingLogEntries = [];
    announce('Following live logs.');
    void tick().then(() => scrollRawLogs(true));
  }

  async function refreshWorkspace(): Promise<void> {
    await refreshCoordinator.refreshAll();
    void resolveLanding();
  }

  function stopWorkspaceStreams(): void {
    eventSubscription?.stop();
    logSubscription?.stop();
    eventSubscription = undefined;
    logSubscription = undefined;
  }

  async function reconnectAfterReset(): Promise<void> {
    stopWorkspaceStreams();
    durableActivities = [];
    selectedActivityRevision = undefined;
    await probeService(true);
  }

  function startWorkspaceStreams(): void {
    if (accountUsername === undefined || eventSubscription !== undefined) return;
    eventSubscription = subscribeEvents({
      baseOrigin,
      fetch: workspaceFetch,
      onEvent: (event) => {
        if (durableActivities.some((item) => item.revision === event.revision)) return;
        durableActivities = [
          ...durableActivities.slice(-199),
          {
            id: event.action.id,
            revision: event.revision,
            type: event.action.type,
            source: event.action.source,
            payload: event.action.payload,
            time: event.action.time ?? new Date().toISOString(),
          },
        ];
      },
      onInvalidate: (targets, cause) => refreshWorkspaceForTargets(targets, cause),
      onError: () => addActivity('Activity stream reconnecting.', 'warning'),
      onState: (state) => {
        eventStreamState = state;
      },
    });
    logSubscription = subscribeLogsAndStatus({
      baseOrigin,
      onLog: appendLog,
      onStatus: () => void refreshWorkspace(),
      onError: () => addActivity('Log stream reconnecting.', 'warning'),
      onState: (state) => {
        logStreamState = state;
      },
    });
  }

  async function refreshWorkspaceForTargets(rawTargets: readonly string[], cause?: InvalidationCause): Promise<void> {
    const targets = targetsForCause(rawTargets, cause, workspaceSnapshot?.tasks ?? []);
    if (apiClient === undefined || targets.length === 0) return;
    await refreshCoordinator.refreshTargets(targets);
    void resolveLanding();
  }

  async function runRunnerAction(
    action: 'start' | 'stop' | 'restart' | 'route' | 'close' | 'patch',
    id: string,
    body?: Record<string, unknown>,
  ): Promise<void> {
    if (apiClient === undefined) return;
    if (runnerInFlight[id] !== undefined || activeRunnerTask(id) !== undefined) {
      announce(`Runner ${id} already has an operation in progress.`);
      return;
    }
    runnerInFlight = { ...runnerInFlight, [id]: action };
    const { [id]: _oldError, ...remainingErrors } = runnerActionErrors;
    runnerActionErrors = remainingErrors;
    const path = action === 'patch'
      ? `/g0litellama/v1/runners/${encodeURIComponent(id)}`
      : action === 'route'
        ? `/g0litellama/v1/runners/${encodeURIComponent(id)}/route`
        : `/g0litellama/v1/runners/${encodeURIComponent(id)}/${action}`;
    try {
      await apiClient.request(path, {
        method: action === 'patch' ? 'PATCH' : 'POST',
        headers: body === undefined ? undefined : { 'content-type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      addActivity(`Runner ${id}: ${action} accepted.`, 'success');
      announce(`Runner ${id} ${action} accepted.`);
      await refreshWorkspace();
    } catch (error) {
      const message = error instanceof Error ? error.message : `${action} failed`;
      runnerActionErrors = { ...runnerActionErrors, [id]: message };
      addActivity(`Runner ${id}: ${message}`, 'danger');
      announce(`Runner ${id} ${action} failed: ${message}`);
    } finally {
      const { [id]: _completed, ...remaining } = runnerInFlight;
      runnerInFlight = remaining;
    }
  }

  async function cancelTask(id: string): Promise<void> {
    if (apiClient === undefined || taskInFlight[id]) return;
    taskInFlight = { ...taskInFlight, [id]: true };
    try {
      await apiClient.request(`/g0litellama/v1/tasks/${encodeURIComponent(id)}/cancel`, { method: 'POST' });
      addActivity(`Task ${id}: cancellation requested.`, 'warning');
      announce(`Task ${id} cancellation requested.`);
      await refreshWorkspace();
    } catch (error) {
      const message = error instanceof Error ? error.message : 'cancellation failed';
      addActivity(`Task ${id}: ${message}`, 'danger');
      announce(`Task ${id} cancellation failed: ${message}`);
    } finally {
      const { [id]: _completed, ...remaining } = taskInFlight;
      taskInFlight = remaining;
    }
  }

  function navigatePath(path: '/' | '/runners' | '/launch' | '/resources' | '/system'): void {
    if (path === '/launch') {
      void openLaunchModal();
      return;
    }
    if (path === '/runners') {
      navigate('Dashboard');
      return;
    }
    const destination = destinations.find((item) => item.path === path);
    if (destination !== undefined) navigate(destination.name);
  }

  function selectRunner(id: string): void {
    selectedRunnerID = id;
    logSource = `runner:${id}`;
  }

  function openLaunchedRunner(id: string): void {
    selectRunner(id);
    void closeLaunchModal();
    navigate('Dashboard', id);
  }

  function initializeNativeDesktop(): void {
    if (apiClient === undefined) return;
    nativeBridge = createNativeBridge({ client: apiClient });
  }

  async function copyNativeDiagnostics(): Promise<void> {
    try {
      await navigator.clipboard.writeText(serviceDetail);
      nativeDiagnosticsCopied = 'Diagnostics copied.';
    } catch {
      nativeDiagnosticsCopied = 'Copy is unavailable. Select the diagnostic text above.';
    }
  }

  async function quitNativeApplication(): Promise<void> {
    await nativeBridge?.quitApplication();
  }

  async function browseNativeDirectory(): Promise<string | null> {
    return nativeBridge === undefined ? null : nativeBridge.selectDirectory();
  }

  async function resolveLanding(): Promise<void> {
    const signal = probeController?.signal;
    if (!landingPending || landingBusy || signal?.aborted || serviceState !== 'online' || apiClient === undefined) return;
    if (workspaceSnapshot === undefined) {
      landingError = 'Workspace data could not be loaded.';
      return;
    }
    landingBusy = true;
    try {
      const [, model, runner] = setupSteps(workspaceSnapshot, []);
      const candidates = model.done && runner.done ? (await readRuntimeInventory(apiClient, signal)).candidates : [];
      if (!landingPending || signal?.aborted) return;
      if (setupSteps(workspaceSnapshot, candidates).some(({ done }) => !done)) {
        history.replaceState({}, '', '/setup');
        setDestinationFromPath();
      }
      landingPending = false;
    } catch (error) {
      if (landingPending && !signal?.aborted) {
        landingError = error instanceof Error ? `Setup checks could not be loaded: ${error.message}` : 'Setup checks could not be loaded.';
      }
    } finally {
      landingBusy = false;
    }
  }

  async function probeService(manual: boolean): Promise<void> {
    if (reconnectTimer !== undefined) window.clearTimeout(reconnectTimer);
    probeController?.abort();
    const controller = new AbortController();
    probeController = controller;
    serviceState = manual ? 'reconnecting' : 'loading';
    serviceDetail = manual && nativeDesktop ? 'Re-establishing the local session.' : 'Checking the local core.';
    try {
      const account = await sessionClient.request<{ configured: boolean; username?: string }>('/g0litellama/v1/account', {
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      if (account?.configured === false && nativeDesktop) {
        if (accountUsername !== undefined) {
          endWorkspaceSession();
          return;
        }
        accountForm = 'create';
        return;
      }
      if (account?.configured !== true || typeof account.username !== 'string' || account.username === '') {
        serviceState = 'fatal';
        serviceDetail = 'The core returned an invalid account response. Reload the shell or restart the core.';
        return;
      }
      const firstConnection = accountUsername === undefined;
      const signedIn = accountForm !== undefined;
      accountUsername = account.username;
      accountForm = undefined;
      if (firstConnection) {
        if (signedIn && window.location.pathname !== '/') history.replaceState({}, '', '/');
        const chooseLanding = window.location.pathname === '/';
        setDestinationFromPath();
        landingPending = chooseLanding;
        landingError = '';
      }
      const body = await sessionClient.request<{ ok?: unknown }>('/g0litellama/v1/health', {
        headers: { accept: 'application/json' },
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      if (body.ok !== true) {
        landingPending = false;
        serviceState = 'fatal';
        serviceDetail = nativeDesktop
          ? 'Health response was invalid. Reload the shell or restart the desktop companion.'
          : 'Health response was invalid. Reload the page or restart the core.';
        addActivity('Service returned an invalid health response.', 'danger');
        return;
      }
      serviceState = 'online';
      serviceDetail = nativeDesktop ? 'Authenticated same-origin service connected.' : 'Local core connected.';
      addActivity(nativeDesktop ? 'Desktop service connected.' : 'Local core connected.', 'success');
      void refreshWorkspace().then(startWorkspaceStreams);
    } catch (error) {
      if (controller.signal.aborted) return;
      landingPending = false;
      if (error instanceof ApiError && error.status === 401) {
        if (accountUsername !== undefined) {
          endWorkspaceSession();
          return;
        }
        if (!nativeDesktop) {
          accountForm = 'login';
          return;
        }
        serviceState = 'unauthorized';
        serviceDetail = 'Desktop session expired. Retry after the companion restores access.';
        addActivity('Desktop session requires renewal.', 'warning');
        return;
      }
      if (error instanceof ApiError && error.status >= 500) {
        serviceState = 'degraded';
        serviceDetail = `Service responded with HTTP ${error.status}. Retry when local recovery completes.`;
        addActivity(`Service degraded with HTTP ${error.status}.`, 'warning');
        return;
      }
      if (error instanceof ApiError) {
        serviceState = 'fatal';
        serviceDetail = error.message || 'Service returned an invalid response.';
        addActivity('Service response could not initialize the shell.', 'danger');
        return;
      }
      serviceState = 'offline';
      serviceDetail = 'Local service cannot be reached. Automatic reconnect is scheduled.';
      addActivity(nativeDesktop ? 'Desktop service disconnected.' : 'Local core disconnected.', 'danger');
      reconnectTimer = window.setTimeout(() => void probeService(true), 1500);
    }
  }

  function serviceAction(): void {
    if (serviceState === 'fatal') {
      window.location.reload();
      return;
    }
    void probeService(true);
  }

  function serviceActionLabel(): string {
    switch (serviceState) {
      case 'unauthorized':
        return 'Retry session';
      case 'fatal':
        return 'Reload shell';
      case 'online':
        return 'Check connection';
      default:
        return 'Retry service';
    }
  }

  async function exchangeDevelopmentCapability(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const capability = developmentCapability.trim();
    if (apiClient === undefined || capability === '') return;
    exchangingCapability = true;
    serviceState = 'loading';
    serviceDetail = 'Exchanging the one-time development capability.';
    try {
      await apiClient.request<void>('/g0litellama/v1/desktop/session', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ capability }),
      });
      await probeService(true);
    } catch (error) {
      serviceState = error instanceof ApiError && error.status === 401 ? 'unauthorized' : 'fatal';
      serviceDetail =
        serviceState === 'unauthorized'
          ? 'Capability was rejected or expired. Restart the desktop service for a fresh value.'
          : 'Development session exchange failed. Check the configured service origin.';
    } finally {
      developmentCapability = '';
      exchangingCapability = false;
    }
  }

  function paletteItems(): PaletteItem[] {
    const navigation: PaletteItem[] = destinations.map((destination) => ({
      id: `navigate-${destination.path.replaceAll('/', '-') || 'home'}`,
      group: 'Navigate',
      label: destination.name,
      detail: destination.description,
      keywords: `${destination.group} ${destination.description}`,
      run: () => navigate(destination.name),
    }));
    const actions: PaletteItem[] = [
      {
        id: 'action-inspector',
        group: 'Actions',
        label: inspectorOpen ? 'Close inspector' : 'Open inspector',
        detail: 'Toggle contextual inspector',
        keywords: 'panel context sidebar',
        run: toggleInspector,
      },
      {
        id: 'action-logs',
        group: 'Actions',
        label: logsOpen ? 'Close Activity & Logs' : 'Open Activity & Logs',
        detail: 'Toggle global activity drawer',
        keywords: 'panel activity logs drawer',
        run: toggleLogs,
      },
      {
        id: 'action-theme',
        group: 'Actions',
        label: 'Cycle theme',
        detail: `Current choice: ${themeChoice}`,
        keywords: 'system dark light appearance',
        run: cycleTheme,
      },
      {
        id: 'action-accent',
        group: 'Actions',
        label: 'Cycle accent',
        detail: `Current accent: ${accentChoice}`,
        keywords: 'accent palette colour color bone iris peony appearance',
        run: cycleAccent,
      },
      {
        id: 'action-launch-runner',
        group: 'Actions',
        label: 'Launch runner',
        detail: 'Open the Dashboard launch modal',
        keywords: 'runner create runtime role route',
        run: () => void openLaunchModal(),
      },
    ];
    const selectedRunner = workspaceSnapshot?.runners.find((runner) => runner.id === selectedRunnerID);
    if (selectedRunner?.launch) {
      for (const action of ['start', 'stop', 'restart'] as const) {
        actions.push({
          id: `action-runner-${action}-${selectedRunner.id}`,
          group: 'Actions',
          label: `${action[0].toUpperCase()}${action.slice(1)} ${selectedRunner.id}`,
          detail: `Managed runner ${selectedRunner.role}`,
          keywords: `runner ${action} ${selectedRunner.role} ${selectedRunner.runtime}`,
          run: () => void runRunnerAction(action, selectedRunner.id),
        });
      }
    }
    const entities: PaletteItem[] = [
      ...(serviceState === 'online'
        ? [
            {
              id: 'entity-desktop-service',
              group: 'Entities' as const,
              label: 'Desktop service',
              detail: 'Connected local service',
              keywords: 'system health connection local',
              run: () => {
                inspectorOpen = true;
                navigate('System', 'Desktop service connection');
              },
            },
          ]
        : []),
      ...(workspaceSnapshot?.runners ?? []).map((runner) => ({
        id: `entity-runner-${runner.id}`,
        group: 'Entities' as const,
        label: runner.id,
        detail: `${runner.role} · ${runner.state} · ${runner.runtime}`,
        keywords: `runner ${runner.role} ${runner.state} ${runner.backend} ${runner.modelId ?? ''}`,
        run: () => {
          selectRunner(runner.id);
          navigate('Dashboard', runner.id);
        },
      })),
      ...(workspaceSnapshot?.tasks ?? []).map((task) => ({
        id: `entity-task-${task.id}`,
        group: 'Entities' as const,
        label: task.id,
        detail: `${task.kind || 'task'} · ${task.status}`,
        keywords: `task ${task.kind} ${task.status} ${task.statePath ?? ''}`,
        run: () => navigate('Dashboard', task.id),
      })),
    ];
    return [...navigation, ...actions, ...entities];
  }

  function filterPaletteItems(query: string): PaletteItem[] {
    const terms = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (terms.length === 0) return paletteItems();
    return paletteItems().filter((item) => {
      const haystack = `${item.label} ${item.detail} ${item.keywords} ${item.group}`.toLocaleLowerCase();
      return terms.every((term) => haystack.includes(term));
    });
  }

  async function openPalette(): Promise<void> {
    if (paletteDialog.open) return;
    paletteTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    paletteOpen = true;
    paletteQuery = '';
    activePaletteIndex = 0;
    paletteDialog.showModal();
    await tick();
    paletteInput.focus();
  }

  async function closePalette(): Promise<void> {
    if (paletteDialog.open) paletteDialog.close();
    paletteOpen = false;
    paletteQuery = '';
    activePaletteIndex = 0;
    await tick();
    paletteTrigger?.focus();
  }

  function selectPaletteItem(item: PaletteItem): void {
    void closePalette().then(item.run);
  }

  async function movePaletteSelection(delta: number): Promise<void> {
    activePaletteIndex =
      (activePaletteIndex + delta + filteredPaletteItems.length) % filteredPaletteItems.length;
    await tick();
    const item = filteredPaletteItems[activePaletteIndex];
    if (item !== undefined) {
      document.getElementById(`palette-${item.id}`)?.scrollIntoView({ block: 'nearest' });
    }
  }

  function onPaletteKey(event: KeyboardEvent): void {
    if (event.key === 'ArrowDown' && filteredPaletteItems.length > 0) {
      event.preventDefault();
      void movePaletteSelection(1);
    } else if (event.key === 'ArrowUp' && filteredPaletteItems.length > 0) {
      event.preventDefault();
      void movePaletteSelection(-1);
    } else if (event.key === 'Enter' && filteredPaletteItems[activePaletteIndex]) {
      event.preventDefault();
      selectPaletteItem(filteredPaletteItems[activePaletteIndex]);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      void closePalette();
    }
  }

  function onGlobalKey(event: KeyboardEvent): void {
    if (accountUsername !== undefined && (event.metaKey || event.ctrlKey) && event.key.toLocaleLowerCase() === 'k') {
      event.preventDefault();
      void openPalette();
    }
  }
</script>

<svelte:window onkeydown={onGlobalKey} />

{#snippet serviceBanner()}
  {#if serviceState !== 'online'}
    <section class={`service-banner service-${serviceState}`} role="status" aria-live="polite" aria-atomic="true">
      <span class="service-state-mark" aria-hidden="true"></span>
      <div>
        <strong>{serviceState}</strong>
        <p>{serviceDetail}</p>
      </div>
      {#if nativeDesktop && serviceState === 'fatal'}
        <div class="native-recovery-actions">
          <button type="button" onclick={() => void copyNativeDiagnostics()}>Copy diagnostics</button>
          <button type="button" onclick={() => void quitNativeApplication()}>Quit</button>
          {#if nativeDiagnosticsCopied}
            <p class="native-copy-status" role="status">{nativeDiagnosticsCopied}</p>
          {/if}
        </div>
      {:else if serviceState !== 'loading' && serviceState !== 'reconnecting'}
        <button type="button" onclick={serviceAction}>
          <RefreshCw size={17} aria-hidden="true" />
          {serviceActionLabel()}
        </button>
      {/if}
    </section>
  {/if}
{/snippet}

{#if accountForm !== undefined}
  <SignIn create={accountForm === 'create'} api={sessionClient} onComplete={() => probeService(false)} />
{:else if accountUsername === undefined}
  <main class="grid min-h-dvh place-items-center px-8" aria-label="Service connection">
    <div class="w-full max-w-2xl">
      {@render serviceBanner()}
      {#if development && serviceState === 'unauthorized' && serviceOrigin !== ''}
        <form class="development-session" onsubmit={(event) => void exchangeDevelopmentCapability(event)}>
          <label for="development-capability">One-time development capability</label>
          <input
            id="development-capability"
            bind:value={developmentCapability}
            type="password"
            autocomplete="off"
            spellcheck="false"
            required
          />
          <button type="submit" disabled={exchangingCapability}>Exchange capability</button>
        </form>
      {/if}
    </div>
  </main>
{:else}
<a class="skip-link" href="#main-content">Skip to workspace</a>

<div
  class:inspector-closed={!inspectorOpen}
  class:logs-closed={!logsOpen}
  class:narrow
  class="app-shell"
  data-narrow={narrow}
  style={`--inspector-width:${inspectorWidth}px;--log-height:${logHeight}px`}
>
  <aside class="rail" aria-label="Primary">
    <div class="brand" aria-label="g0liteLLaMa">
      <span class="brand-mark" aria-hidden="true">G0</span>
      <span class="brand-copy">
        <strong>g0liteLLaMa</strong>
        <small>Local AI runtime</small>
      </span>
    </div>

    <nav class="rail-navigation" aria-label="Workspaces">
      {#each destinationGroups as group}
        <section class="rail-group" aria-labelledby={`group-${group}`}>
          <h2 id={`group-${group}`}>{group}</h2>
          {#each destinations.filter((destination) => destination.group === group) as destination}
            <button
              class:active={activeDestination === destination.name}
              class="rail-item"
              type="button"
              aria-current={activeDestination === destination.name ? 'page' : undefined}
              aria-label={destination.name}
              title={narrow ? destination.name : undefined}
              onclick={() => navigate(destination.name)}
            >
              <!-- `size` is the floor; app.css sizes the glyph from
                   `--nav-icon` so it scales with the display step. -->
              <svelte:component this={destination.icon} size={20} strokeWidth={1.8} aria-hidden="true" />
              <span>{destination.name}</span>
              {#if activeDestination === destination.name}
                <ChevronRight class="rail-chevron" size={17} aria-hidden="true" />
              {/if}
            </button>
          {/each}
        </section>
      {/each}
    </nav>

  </aside>

  <header class="topbar">
    <div class="topbar-context min-w-0">
      <h1>{landingPending ? 'Checking setup' : activeDestination}</h1>
      <p>{activeDestinationRecord.description}</p>
    </div>

    <div class={`topbar-service service-${serviceState}`} role="status" title={serviceDetail}>
      <span class="service-state-mark" aria-hidden="true"></span>
      <strong>{serviceState === 'online' ? 'Service connected' : serviceState}</strong>
    </div>

    <button
      class="command-trigger"
      type="button"
      aria-label="Search workspaces and actions"
      onclick={() => void openPalette()}
    >
      <Search size={18} aria-hidden="true" />
      <span>Search workspaces and actions</span>
      <kbd>Ctrl K</kbd>
    </button>

    <div class="topbar-actions">
      <label class="theme-control">
        <span class="sr-only">Accent</span>
        <select bind:value={accentChoice} onchange={changeAccent} aria-label="Accent">
          <option value="bone">Bone</option>
          <option value="iris">Iris</option>
          <option value="peony">Peony</option>
        </select>
      </label>
      <label class="theme-control">
        <span class="sr-only">Theme</span>
        <select bind:value={themeChoice} onchange={changeTheme} aria-label="Theme">
          <option value="system">System</option>
          <option value="dark">Dark</option>
          <option value="light">Light</option>
        </select>
      </label>
      <button
        class="icon-button"
        type="button"
        aria-label={inspectorOpen ? 'Close inspector' : 'Open inspector'}
        aria-expanded={inspectorOpen}
        onclick={toggleInspector}
      >
        {#if inspectorOpen}
          <PanelRightClose size={19} aria-hidden="true" />
        {:else}
          <PanelRightOpen size={19} aria-hidden="true" />
        {/if}
      </button>
      <button
        class="icon-button"
        type="button"
        aria-label={logsOpen ? 'Close Activity & Logs' : 'Open Activity & Logs'}
        aria-expanded={logsOpen}
        onclick={toggleLogs}
      >
        {#if logsOpen}
          <PanelBottomClose size={19} aria-hidden="true" />
        {:else}
          <PanelBottomOpen size={19} aria-hidden="true" />
        {/if}
      </button>
    </div>
  </header>

  <main id="main-content" class="workspace min-w-0" tabindex="-1" data-hue={workspaceHues[activeDestination]}>
    {@render serviceBanner()}

    <!--
      Chat mounts lazily on first navigation and then stays mounted, hidden
      while another destination is active. Unmounting it would abort an
      in-flight generation on navigation; mounting it at boot would add a chat
      session request to every cold start.
    -->
    {#if chatMounted}
      <div
        class="chat-host"
        style={activeDestination === 'Chat' ? 'display: contents' : 'display: none'}
        hidden={activeDestination !== 'Chat'}
        inert={activeDestination !== 'Chat'}
      >
        <Chat
          bind:this={chatWorkspace}
          api={apiClient}
          baseOrigin={serviceOrigin || window.location.origin}
          snapshot={workspaceSnapshot}
          onActivity={addActivity}
          onAnnounce={announce}
          onNavigate={navigatePath}
          onStartRunner={(id) => runRunnerAction('start', id)}
        />
      </div>
    {/if}

    {#if landingPending}
      <section class="workspace-empty" aria-live="polite">
        <p>{landingError || 'Checking setup steps…'}</p>
        {#if landingError}<button class="btn-secondary" type="button" disabled={landingBusy} onclick={() => void refreshWorkspace()}>Retry setup checks</button>{/if}
      </section>
    {:else if activeDestination === 'Dashboard'}
      <CommandCenter
        api={apiClient}
        snapshot={workspaceSnapshot}
        selectedRunnerID={selectedRunnerID}
        logs={logEntries}
        busyByRunner={runnerInFlight}
        actionErrors={runnerActionErrors}
        taskBusy={taskInFlight}
        onSelectRunner={selectRunner}
        onRunnerAction={(action, id, body) => void runRunnerAction(action, id, body)}
        onCancelTask={(id) => void cancelTask(id)}
        onLaunch={(preset) => void openLaunchModal(preset)}
        onInstall={installRuntime}
        onActivity={addActivity}
      />
    {:else if activeDestination === 'Chat'}
      <!-- Rendered above so it survives navigation; nothing to render here. -->
    {:else if activeDestination === 'Benchmarks'}
      <Benchmarks
        api={apiClient}
        snapshot={workspaceSnapshot}
        taskBusy={taskInFlight}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else if activeDestination === 'Setup'}
      <Setup
        api={apiClient}
        snapshot={workspaceSnapshot}
        onBrowse={nativeDesktop ? browseNativeDirectory : undefined}
        onQuit={nativeDesktop ? quitNativeApplication : undefined}
        onNavigate={navigatePath}
        onRefresh={refreshWorkspace}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else if activeDestination === 'Resources'}
      <Resources
        api={apiClient}
        snapshot={workspaceSnapshot}
        focusRuntime={resourceRuntimeFocus}
        taskBusy={taskInFlight}
        onBrowse={nativeDesktop ? browseNativeDirectory : undefined}
        onQuit={nativeDesktop ? quitNativeApplication : undefined}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else if activeDestination === 'System'}
      <System
        api={apiClient}
        username={accountUsername}
        apiAddress={new URL('/v1', baseOrigin).href}
        desktop={nativeDesktop}
        onSignOut={endWorkspaceSession}
        snapshot={workspaceSnapshot}
        taskBusy={taskInFlight}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onReconnect={reconnectAfterReset}
        onNavigate={navigatePath}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else}
      <section class="unavailable-panel" data-state="empty" aria-labelledby="unavailable-title">
      <div class="unavailable-icon" aria-hidden="true">
        <svelte:component this={activeDestinationRecord.icon} size={28} strokeWidth={1.6} />
      </div>
      <p class="eyebrow">Workspace unavailable</p>
      <h2 id="unavailable-title">{activeDestination} parity is not implemented yet.</h2>
      <p>
        This phase establishes navigation, layout, themes, service recovery, and transport boundaries.
        Product data and actions arrive in their named parity phases.
      </p>
      <button class="primary-button" type="button" onclick={() => void openPalette()}>
        <Command size={18} aria-hidden="true" />
        Open command palette
      </button>
      </section>
    {/if}

  </main>

  <dialog
    bind:this={launchDialog}
    class="launch-modal"
    aria-labelledby="launch-modal-title"
    oncancel={(event) => { event.preventDefault(); void closeLaunchModal(); }}
  >
    {#if launchModalOpen}
      <header class="launch-modal-header">
        <div><p>Local runner</p><h2 id="launch-modal-title">Launch {launchPreset.runtime === 'litert' ? 'LiteRT-LM' : launchPreset.runtime === 'llamacpp' ? 'llama.cpp' : 'runner'}</h2></div>
        <button type="button" aria-label="Close launch modal" onclick={() => void closeLaunchModal()}><X size={18} /></button>
      </header>
      <Launch
        bind:this={launchWorkspace}
        api={apiClient}
        preset={launchPreset}
        snapshot={workspaceSnapshot}
        taskBusy={taskInFlight}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onRunnerReady={openLaunchedRunner}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {/if}
  </dialog>

  <div class="sr-only" role="status" aria-live="polite" aria-atomic="true">{statusAnnouncement}</div>

  <aside
    class:open={inspectorOpen}
    class="inspector"
    aria-label="Contextual inspector"
    data-mode={narrow ? 'drawer' : 'docked'}
    data-width={inspectorWidth}
    hidden={!inspectorOpen}
  >
    {#if !narrow}
      <button
        class="inspector-resizer"
        type="button"
        aria-label={`Resize inspector, ${inspectorWidth} pixels. Use Left and Right arrow keys.`}
        onpointerdown={beginInspectorResize}
        onkeydown={onInspectorResizeKey}
      ></button>
    {/if}
    <header class="panel-header">
      <div>
        <p class="eyebrow">Context</p>
        <h2>Inspector</h2>
      </div>
      <button class="icon-button" type="button" aria-label="Close inspector" onclick={toggleInspector}>
        <X size={18} aria-hidden="true" />
      </button>
    </header>
    <div class="inspector-content">
      <section>
        <h3>Selection</h3>
        <dl class="detail-list">
          <div><dt>Workspace</dt><dd>{activeDestination}</dd></div>
          <div><dt>Context</dt><dd>{selectedContext}</dd></div>
          <div><dt>Theme</dt><dd>{themeChoice} / {resolvedTheme}</dd></div>
          <div><dt>Accent</dt><dd>{accentChoice}</dd></div>
        </dl>
      </section>
      <section>
        <h3>Connection</h3>
        <div class={`connection-summary service-${serviceState}`}>
          <span class="service-state-mark" aria-hidden="true"></span>
          <strong>{serviceState}</strong>
        </div>
        <code>{serviceOrigin || 'same origin'}</code>
        <button
          class="secondary-button"
          type="button"
          onclick={() => void probeService(true)}
        >
          <RefreshCw size={16} aria-hidden="true" />
          Check connection
        </button>
      </section>
      <section>
        <h3>Role key</h3>
        <ul class="role-key">
          <li><span class="role-main" aria-hidden="true"></span><strong>Main</strong><small>generation</small></li>
          <li><span class="role-embedding" aria-hidden="true"></span><strong>Embedding</strong><small>retrieval</small></li>
          <li><span class="role-reranking" aria-hidden="true"></span><strong>Reranking</strong><small>ranking</small></li>
        </ul>
      </section>
    </div>
  </aside>

  <section class:open={logsOpen} class="activity-drawer" aria-labelledby="activity-title" hidden={!logsOpen} data-height={logHeight}>
    <button
      class="log-resizer"
      type="button"
      aria-label={`Resize Activity & Logs, ${logHeight} pixels. Use Up and Down arrow keys.`}
      onpointerdown={beginLogResize}
      onkeydown={onLogResizeKey}
    ></button>
    <header class="panel-header activity-header">
      <div class="activity-title">
        <Activity size={18} aria-hidden="true" />
        <div>
          <p class="eyebrow">Global</p>
          <h2 id="activity-title">Activity &amp; Logs</h2>
        </div>
      </div>
      <div class="panel-actions">
        <button class="icon-button activity-action" type="button" aria-label="Clear activity" title="Clear activity" onclick={clearActivity}>
          <ListX size={17} aria-hidden="true" />
        </button>
        <button class="icon-button activity-action" type="button" aria-label="Clear logs" title="Clear logs" onclick={clearLogs}>
          <FileX2 size={17} aria-hidden="true" />
        </button>
        <button class="icon-button activity-action" type="button" aria-label={logsPaused ? `Follow logs (${pendingLogEntries.length} pending)` : 'Pause logs'} title={logsPaused ? 'Follow logs' : 'Pause logs'} onclick={toggleLogPause}>
          {#if logsPaused}<Play size={17} aria-hidden="true" />{:else}<Pause size={17} aria-hidden="true" />{/if}
        </button>
        <button class="icon-button activity-action" type="button" aria-label="Close Activity & Logs" title="Close Activity & Logs" onclick={toggleLogs}>
          <X size={18} aria-hidden="true" />
        </button>
      </div>
    </header>
    <div class="activity-log-grid">
      <section class="local-feedback" aria-label="Local feedback" aria-live="polite" aria-relevant="additions">
        <header><h3>Local feedback</h3></header>
        {#if activityItems.length === 0}
          <div class="empty-state"><p>No local feedback yet.</p></div>
        {:else}
          {#each activityItems as item (item.id)}
            <article class={`activity-row tone-${item.tone}`}><time>{item.time}</time><span aria-hidden="true"></span><p>{item.message}</p></article>
          {/each}
        {/if}
        <div class="drawer-tasks" aria-label="Task status">
          {#each workspaceSnapshot?.tasks ?? [] as task (task.id)}
            <article class={`drawer-task task-${task.status}`}>
              <div><strong>{task.kind || 'task'} · {task.status}</strong><small>{taskDetail(task)}</small></div>
              {#if task.progress?.percent !== undefined}<progress max="100" value={task.progress.percent}>{task.progress.percent}%</progress>{/if}
              {#if task.status === 'pending' || task.status === 'running'}<button type="button" disabled={taskInFlight[task.id]} onclick={() => void cancelTask(task.id)}>{taskInFlight[task.id] ? 'Cancelling…' : 'Cancel'}</button>{/if}
            </article>
          {/each}
        </div>
      </section>
      <section class="activity-list" aria-label="Replayable activity" data-event-stream-state={eventStreamState}>
        <header><h3>Durable Activity</h3></header>
        {#if durableActivities.length === 0}
          <div class="empty-state"><Activity size={20} aria-hidden="true" /><p>No replayed server activity yet.</p></div>
        {:else}
          <ol class="durable-event-list">
            {#each durableActivities as item (item.revision)}
              <li><button class:active={selectedActivityRevision === item.revision} type="button" onclick={() => (selectedActivityRevision = item.revision)}><time>{new Date(item.time).toLocaleTimeString()}</time><strong>{item.type}</strong><small>r{item.revision}</small></button></li>
            {/each}
          </ol>
          {#if selectedDurableActivity}
            <dl class="event-detail"><div><dt>Action</dt><dd>{selectedDurableActivity.id}</dd></div><div><dt>Source</dt><dd>{selectedDurableActivity.source || 'not reported'}</dd></div><div><dt>Revision</dt><dd>{selectedDurableActivity.revision}</dd></div><div><dt>Payload</dt><dd><code>{selectedDurableActivity.payload === undefined ? 'not reported' : JSON.stringify(sanitizeStructuredEvidence(selectedDurableActivity.payload))}</code></dd></div></dl>
          {/if}
        {/if}
      </section>
      <section class="raw-log-panel" aria-label="Volatile raw logs" data-websocket-state={logStreamState}>
        <header class="raw-log-header">
          <h3>Raw logs</h3>
          <button
            class="log-filter-toggle"
            type="button"
            aria-label={logFiltersOpen ? 'Hide raw log filters' : 'Show raw log filters'}
            aria-controls="raw-log-filters"
            aria-expanded={logFiltersOpen}
            title={logFiltersOpen ? 'Hide raw log filters' : 'Show raw log filters'}
            onclick={() => (logFiltersOpen = !logFiltersOpen)}
          >
            <Search size={14} aria-hidden="true" />
            <span class:open={logFiltersOpen}><ChevronRight size={11} aria-hidden="true" /></span>
          </button>
        </header>
        <div class="log-filters" id="raw-log-filters" hidden={!logFiltersOpen}>
          <label>Source<select bind:value={logSource}><option value="all">All</option>{#each logSources as source}<option value={source}>{source}</option>{/each}</select></label>
          <label>Stream<select bind:value={logStream}><option value="all">All</option>{#each logStreams as stream}<option value={stream}>{stream}</option>{/each}</select></label>
          <label>Level<select bind:value={logLevel}><option value="all">All</option>{#each LOG_SEVERITIES as level}<option value={level}>{level === 'unlabeled' ? 'Unlabeled' : level}</option>{/each}</select></label>
          <label>Text<input bind:value={logText} placeholder="Filter raw logs" /></label>
        </div>
        <ul class="raw-log-list" bind:this={rawLogList} onscroll={onRawLogScroll} aria-live="polite">{#each visibleLogs as entry (`${entry.source}-${entry.seq}`)}<li><code>{entry.source} · {entry.stream} · {entry.severity}</code><span>{entry.line}</span></li>{:else}<li class="workspace-muted">No buffered raw logs match these filters.</li>{/each}</ul>
      </section>
    </div>
  </section>
</div>

<dialog
  class="command-dialog"
  bind:this={paletteDialog}
  aria-labelledby="palette-title"
  oncancel={(event) => {
    event.preventDefault();
    void closePalette();
  }}
  onclick={(event) => {
    if (event.target === event.currentTarget) void closePalette();
  }}
>
  <div class="command-panel">
    <header>
      <div>
        <p class="eyebrow">Command palette</p>
        <h2 id="palette-title">Navigate and act</h2>
      </div>
      <button class="icon-button" type="button" aria-label="Close command palette" onclick={() => void closePalette()}>
        <X size={18} aria-hidden="true" />
      </button>
    </header>
    <label class="palette-search">
      <span class="sr-only">Search commands</span>
      <Search size={19} aria-hidden="true" />
      <input
        bind:this={paletteInput}
        bind:value={paletteQuery}
        role="combobox"
        aria-label="Search commands"
        aria-autocomplete="list"
        aria-controls="palette-results"
        aria-expanded={paletteOpen}
        aria-activedescendant={filteredPaletteItems[activePaletteIndex]
          ? `palette-${filteredPaletteItems[activePaletteIndex].id}`
          : undefined}
        placeholder="Search workspaces, actions, and loaded entities"
        oninput={() => (activePaletteIndex = 0)}
        onkeydown={onPaletteKey}
      />
      <kbd>Esc</kbd>
    </label>
    <div id="palette-results" class="palette-results" role="listbox" aria-label="Command results">
      {#if filteredPaletteItems.length === 0}
        <div class="palette-empty">
          <p>No matching commands.</p>
          <button type="button" onclick={() => (paletteQuery = '')}>Clear search</button>
        </div>
      {:else}
        {#each paletteGroupOrder as group}
          {@const groupItems = filteredPaletteItems.filter((item) => item.group === group)}
          {#if groupItems.length > 0}
            <section role="group" aria-labelledby={`palette-group-${group}`}>
              <h3 id={`palette-group-${group}`}>{group}</h3>
              {#each groupItems as item}
                {@const itemIndex = filteredPaletteItems.indexOf(item)}
                <button
                  id={`palette-${item.id}`}
                  class:active={itemIndex === activePaletteIndex}
                  type="button"
                  role="option"
                  aria-selected={itemIndex === activePaletteIndex}
                  onmouseenter={() => (activePaletteIndex = itemIndex)}
                  onclick={() => selectPaletteItem(item)}
                >
                  <span><strong>{item.label}</strong><small>{item.detail}</small></span>
                  <ChevronRight size={17} aria-hidden="true" />
                </button>
              {/each}
            </section>
          {/if}
        {/each}
      {/if}
    </div>
  </div>
</dialog>
{/if}
