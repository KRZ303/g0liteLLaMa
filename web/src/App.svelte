<script lang="ts">
  import {
    Activity,
    ChartNoAxesCombined,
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
    Rocket,
    Search,
    Server,
    X,
  } from 'lucide-svelte';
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
  import CommandCenter from './features/command-center/CommandCenter.svelte';
  import Launch from './features/launch/Launch.svelte';
  import Benchmarks from './features/benchmarks/Benchmarks.svelte';
  import Runners from './features/runners/Runners.svelte';
  import Resources from './features/resources/Resources.svelte';
  import System from './features/system/System.svelte';
  import {
    boundedAppend,
    loadWorkspaceSnapshot,
    LOG_SEVERITIES,
    matchesLog,
    parseLeadingLogSeverity,
    sanitizeStructuredEvidence,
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
    describeNativeRetryError,
    isNativeBootstrap,
    isNativeDesktop,
    type NativeBootstrapStatus,
    type NativeBridge,
  } from './lib/native';
  import { onMount, tick } from 'svelte';

  type DestinationName =
    | 'Command Center'
    | 'Chat'
    | 'Runners'
    | 'Benchmarks'
    | 'Launch Runner'
    | 'Resources'
    | 'System';
  type DestinationGroup = 'Operate' | 'Launch' | 'Manage';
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

  const destinations: Destination[] = [
    {
      name: 'Command Center',
      group: 'Operate',
      path: '/',
      icon: Gauge,
      description: 'Operator overview and topology',
    },
    {
      name: 'Chat',
      group: 'Operate',
      path: '/chat',
      icon: MessageSquareText,
      description: 'Runner-targeted conversations',
    },
    {
      name: 'Runners',
      group: 'Operate',
      path: '/runners',
      icon: Server,
      description: 'Runtime processes and routes',
    },
    {
      name: 'Benchmarks',
      group: 'Operate',
      path: '/benchmarks',
      icon: ChartNoAxesCombined,
      description: 'Retrieval and latency evidence',
    },
    {
      name: 'Launch Runner',
      group: 'Launch',
      path: '/launch',
      icon: Rocket,
      description: 'Guided runner launch',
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
  const destinationGroups: DestinationGroup[] = ['Operate', 'Launch', 'Manage'];
  const paletteGroupOrder: PaletteGroup[] = ['Navigate', 'Actions', 'Entities'];
  const development = import.meta.env.DEV;
  const serviceOrigin = (
    development ? (import.meta.env.VITE_G0LITELLAMA_ORIGIN ?? '') : ''
  ).replace(/\/$/, '');
  const nativeDesktop = isNativeDesktop();
  const nativeBootstrap = isNativeBootstrap();
  const inspectorSizeKey = 'g0litellama.shell.inspector-size.v1';
  const logSizeKey = 'g0litellama.shell.log-size.v1';
  const inspectorOpenKey = 'g0litellama.shell.inspector-open.v1';
  const logOpenKey = 'g0litellama.shell.log-open.v1';
  const themeKey = 'g0litellama.shell.theme.v1';
  const defaultInspectorWidth = 320;
  const defaultLogHeight = 216;
  const minInspectorWidth = 280;
  const minLogHeight = 160;

  let activeDestination: DestinationName = 'Command Center';
  let selectedContext = 'Workspace overview';
  let inspectorOpen = true;
  let logsOpen = true;
  let inspectorWidth = defaultInspectorWidth;
  let logHeight = defaultLogHeight;
  let narrow = false;
  let serviceState: ServiceState = 'loading';
  let serviceDetail = 'Checking the local desktop service.';
  let themeChoice: ThemeChoice = 'system';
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
  let stopNativeStatus: (() => void) | undefined;
  let nativeDiagnosticsCopied = '';
  let developmentCapability = '';
  let exchangingCapability = false;
  let workspaceSnapshot: WorkspaceSnapshot | undefined;
  let selectedRunnerID = '';
  let logEntries: LogEntry[] = [];
  let pendingLogEntries: LogEntry[] = [];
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

    inspectorOpen = readBoolean(inspectorOpenKey, true);
    logsOpen = readBoolean(logOpenKey, true);
    updateViewport();
    inspectorWidth = readSize(
      inspectorSizeKey,
      defaultInspectorWidth,
      minInspectorWidth,
      maxInspectorWidth(),
    );
    logHeight = readSize(logSizeKey, defaultLogHeight, minLogHeight, maxLogHeight());
    setDestinationFromPath();
    addActivity('Command shell initialized.', 'neutral');
    if (nativeDesktop) void initializeNativeDesktop();
    if (nativeBootstrap) {
      serviceDetail = 'Starting the secure local desktop service.';
    } else {
      apiClient = createApiClient({ baseOrigin: serviceOrigin || window.location.origin });
      void probeService(false);
    }

    const onPopState = () => setDestinationFromPath();
    window.addEventListener('popstate', onPopState);
    window.addEventListener('resize', updateViewport);
    colorPreference.addEventListener('change', onColorPreference);
    return () => {
      window.removeEventListener('popstate', onPopState);
      window.removeEventListener('resize', updateViewport);
      colorPreference.removeEventListener('change', onColorPreference);
      probeController?.abort();
      stopNativeStatus?.();
      eventSubscription?.stop();
      logSubscription?.stop();
      if (reconnectTimer !== undefined) window.clearTimeout(reconnectTimer);
    };
  });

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
      theme === 'dark' ? '#070a12' : '#f4f7fb',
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

  function setDestinationFromPath(): void {
    const destination = destinations.find((item) => item.path === window.location.pathname);
    activeDestination = destination?.name ?? 'Command Center';
    selectedContext = 'Workspace overview';
  }

  function navigate(destination: DestinationName, context = 'Workspace overview'): void {
    const next = destinations.find((item) => item.name === destination)!;
    if (window.location.pathname !== next.path) history.pushState({}, '', next.path);
    activeDestination = destination;
    selectedContext = context;
    addActivity(`Opened ${destination}.`, 'neutral');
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
    if (logsPaused) {
      pendingLogEntries = boundedAppend(pendingLogEntries, entry, 500);
      return;
    }
    logEntries = boundedAppend(logEntries, entry, 500);
    void tick().then(() => {
      rawLogList?.scrollTo({ top: rawLogList.scrollHeight });
    });
  }

  function toggleLogPause(): void {
    logsPaused = !logsPaused;
    if (logsPaused || pendingLogEntries.length === 0) return;
    logEntries = [...logEntries, ...pendingLogEntries].slice(-500);
    pendingLogEntries = [];
    announce('Following live logs.');
    void tick().then(() => rawLogList?.scrollTo({ top: rawLogList.scrollHeight }));
  }

  async function refreshWorkspace(): Promise<void> {
    await refreshCoordinator.refreshAll();
  }

  async function reconnectAfterReset(): Promise<void> {
    eventSubscription?.stop();
    logSubscription?.stop();
    eventSubscription = undefined;
    logSubscription = undefined;
    durableActivities = [];
    selectedActivityRevision = undefined;
    await probeService(true);
  }

  function startWorkspaceStreams(): void {
    if (apiClient === undefined || eventSubscription !== undefined) return;
    const baseOrigin = serviceOrigin || window.location.origin;
    eventSubscription = subscribeEvents({
      baseOrigin,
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
    const destination = destinations.find((item) => item.path === path);
    if (destination !== undefined) navigate(destination.name);
  }

  function selectRunner(id: string): void {
    selectedRunnerID = id;
    logSource = `runner:${id}`;
  }

  function openLaunchedRunner(id: string): void {
    selectRunner(id);
    navigate('Runners', id);
  }

  async function initializeNativeDesktop(): Promise<void> {
    nativeBridge = createNativeBridge();
    try {
      stopNativeStatus = await nativeBridge.onBootstrapStatus(onNativeBootstrapStatus);
      if (nativeBootstrap) await retryNativeService();
    } catch {
      serviceState = 'fatal';
      serviceDetail = 'The desktop bridge could not start the local service.';
      addActivity('Desktop bootstrap bridge is unavailable.', 'danger');
    }
  }

  function onNativeBootstrapStatus(status: NativeBootstrapStatus): void {
    nativeDiagnosticsCopied = '';
    if (status.state === 'ready') {
      serviceState = 'loading';
      serviceDetail = 'Opening the authenticated local service.';
      return;
    }
    serviceState = status.state === 'failed' ? 'fatal' : 'loading';
    serviceDetail = status.detail || 'The desktop service did not report a diagnostic.';
    addActivity(
      status.state === 'failed' ? 'Desktop service startup failed.' : 'Desktop service is starting.',
      status.state === 'failed' ? 'danger' : 'neutral',
    );
  }

  async function retryNativeService(): Promise<void> {
    if (nativeBridge === undefined) return;
    nativeDiagnosticsCopied = '';
    serviceState = 'loading';
    serviceDetail = 'Starting the secure local desktop service.';
    try {
      await nativeBridge.retryDesktopService();
    } catch (error) {
      const failure = describeNativeRetryError(error);
      serviceState = failure.waiting ? 'loading' : 'fatal';
      serviceDetail = failure.detail;
      if (!failure.waiting) addActivity('Desktop service startup failed.', 'danger');
    }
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

  async function probeService(manual: boolean): Promise<void> {
    if (reconnectTimer !== undefined) window.clearTimeout(reconnectTimer);
    probeController?.abort();
    probeController = new AbortController();
    serviceState = manual ? 'reconnecting' : 'loading';
    serviceDetail = manual ? 'Re-establishing the local session.' : 'Checking the local desktop service.';
    try {
      if (apiClient === undefined) throw new Error('API client is not initialized');
      const body = await apiClient.request<{ ok?: unknown }>('/g0litellama/v1/health', {
        headers: { accept: 'application/json' },
        signal: probeController.signal,
      });
      if (body.ok !== true) {
        serviceState = 'fatal';
        serviceDetail = 'Health response was invalid. Reload the shell or restart the desktop companion.';
        addActivity('Service returned an invalid health response.', 'danger');
        return;
      }
      serviceState = 'online';
      serviceDetail = 'Authenticated same-origin service connected.';
      addActivity('Desktop service connected.', 'success');
      void refreshWorkspace().then(startWorkspaceStreams);
    } catch (error) {
      if (error instanceof DOMException && error.name === 'AbortError') return;
      if (error instanceof ApiError && error.status === 401) {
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
      addActivity('Desktop service disconnected.', 'danger');
      reconnectTimer = window.setTimeout(() => void probeService(true), 1500);
    }
  }

  function serviceAction(): void {
    if (nativeBootstrap) {
      void retryNativeService();
      return;
    }
    if (serviceState === 'fatal') {
      window.location.reload();
      return;
    }
    void probeService(true);
  }

  function serviceActionLabel(): string {
    if (nativeBootstrap) return 'Retry';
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
        id: 'action-launch-runner',
        group: 'Actions',
        label: 'Launch runner',
        detail: 'Open the launch workspace for an unconfigured role',
        keywords: 'runner create runtime role route',
        run: () => navigate('Launch Runner'),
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
          navigate('Runners', runner.id);
        },
      })),
      ...(workspaceSnapshot?.tasks ?? []).map((task) => ({
        id: `entity-task-${task.id}`,
        group: 'Entities' as const,
        label: task.id,
        detail: `${task.kind || 'task'} · ${task.status}`,
        keywords: `task ${task.kind} ${task.status} ${task.statePath ?? ''}`,
        run: () => navigate('Command Center', task.id),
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
    if ((event.metaKey || event.ctrlKey) && event.key.toLocaleLowerCase() === 'k') {
      event.preventDefault();
      void openPalette();
    }
  }
</script>

<svelte:window onkeydown={onGlobalKey} />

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
        <small>Command Center</small>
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
              <svelte:component this={destination.icon} size={19} strokeWidth={1.8} aria-hidden="true" />
              <span>{destination.name}</span>
              {#if activeDestination === destination.name}
                <ChevronRight class="rail-chevron" size={16} aria-hidden="true" />
              {/if}
            </button>
          {/each}
        </section>
      {/each}
    </nav>

    <div class="rail-footer">
      <span class:online={serviceState === 'online'} class="status-dot" aria-hidden="true"></span>
      <span>{serviceState === 'online' ? 'Local service' : 'Service attention'}</span>
    </div>
  </aside>

  <header class="topbar">
    <div class="topbar-context min-w-0">
      <span>{activeDestinationRecord.group}</span>
      <strong>{activeDestination}</strong>
    </div>

    <button class="command-trigger" type="button" onclick={() => void openPalette()}>
      <Search size={18} aria-hidden="true" />
      <span>Search workspaces and actions</span>
      <kbd>Ctrl K</kbd>
    </button>

    <div class="topbar-actions">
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

  <main id="main-content" class="workspace min-w-0" tabindex="-1">
    <section class={`service-banner service-${serviceState}`} role="status" aria-live="polite" aria-atomic="true">
      <span class="service-state-mark" aria-hidden="true"></span>
      <div>
        <strong>{serviceState === 'online' ? 'Service connected' : serviceState}</strong>
        <p>{serviceDetail}</p>
      </div>
      {#if nativeDesktop && serviceState === 'fatal'}
        <div class="native-recovery-actions">
          <button type="button" onclick={() => void retryNativeService()}>
            <RefreshCw size={17} aria-hidden="true" />
            Retry
          </button>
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
      {#if !nativeBootstrap && development && serviceState === 'unauthorized' && serviceOrigin !== ''}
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
    </section>

    <header class="workspace-header">
      <div>
        <p class="eyebrow">{activeDestinationRecord.group} workspace</p>
        <h1>{activeDestination}</h1>
        <p>{activeDestinationRecord.description}</p>
      </div>
      <span class="phase-badge">Command Center</span>
    </header>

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

    {#if activeDestination === 'Command Center'}
      <CommandCenter
        snapshot={workspaceSnapshot}
        recentEvents={durableActivities.slice(-6).reverse()}
        onNavigate={navigatePath}
        onCancelTask={(id) => void cancelTask(id)}
      />
    {:else if activeDestination === 'Chat'}
      <!-- Rendered above so it survives navigation; nothing to render here. -->
    {:else if activeDestination === 'Runners'}
      <Runners
        snapshot={workspaceSnapshot}
        selectedID={selectedRunnerID}
        logs={logEntries}
        busyByRunner={runnerInFlight}
        actionErrors={runnerActionErrors}
        taskBusy={taskInFlight}
        onSelect={selectRunner}
        onAction={(action, id, body) => void runRunnerAction(action, id, body)}
        onCancelTask={(id) => void cancelTask(id)}
      />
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
    {:else if activeDestination === 'Launch Runner'}
      <Launch
        bind:this={launchWorkspace}
        api={apiClient}
        snapshot={workspaceSnapshot}
        taskBusy={taskInFlight}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onRunnerReady={openLaunchedRunner}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else if activeDestination === 'Resources'}
      <Resources
        api={apiClient}
        snapshot={workspaceSnapshot}
        taskBusy={taskInFlight}
        onBrowse={nativeDesktop ? browseNativeDirectory : undefined}
        onCancelTask={(id) => void cancelTask(id)}
        onRefresh={refreshWorkspace}
        onActivity={addActivity}
        onAnnounce={announce}
      />
    {:else if activeDestination === 'System'}
      <System
        api={apiClient}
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

    <footer class="workspace-footer">
      <span><kbd>Ctrl K</kbd> command palette</span>
      <span>Route state stays local</span>
    </footer>
  </main>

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
        </dl>
      </section>
      <section>
        <h3>Connection</h3>
        <div class={`connection-summary service-${serviceState}`}>
          <span class="service-state-mark" aria-hidden="true"></span>
          <strong>{serviceState}</strong>
        </div>
        <code>{nativeBootstrap ? 'trusted service origin pending' : serviceOrigin || 'same origin'}</code>
        <button
          class="secondary-button"
          type="button"
          onclick={() => (nativeBootstrap ? void retryNativeService() : void probeService(true))}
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
        <header><h3>Local feedback</h3><small>Current session only</small></header>
        <p class="connection-evidence"><span>SSE: {eventStreamState}</span><span>WebSocket: {logStreamState}</span></p>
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
      <section class="activity-list" aria-label="Replayable activity">
        <header><h3>Durable Activity</h3><small>Replayable server events · SSE {eventStreamState}</small></header>
        {#if durableActivities.length === 0}
          <div class="empty-state"><Activity size={20} aria-hidden="true" /><p>No replayed server activity yet.</p></div>
        {:else}
          <ol class="durable-event-list">
            {#each durableActivities as item (item.revision)}
              <li><button class:active={selectedActivityRevision === item.revision} type="button" onclick={() => (selectedActivityRevision = item.revision)}><time>{new Date(item.time).toLocaleTimeString()}</time><strong>{item.type}</strong><small>revision {item.revision}</small></button></li>
            {/each}
          </ol>
          {#if selectedDurableActivity}
            <dl class="event-detail"><div><dt>Action</dt><dd>{selectedDurableActivity.id}</dd></div><div><dt>Source</dt><dd>{selectedDurableActivity.source || 'not reported'}</dd></div><div><dt>Revision</dt><dd>{selectedDurableActivity.revision}</dd></div><div><dt>Payload</dt><dd><code>{selectedDurableActivity.payload === undefined ? 'not reported' : JSON.stringify(sanitizeStructuredEvidence(selectedDurableActivity.payload))}</code></dd></div></dl>
          {/if}
        {/if}
      </section>
      <section class="raw-log-panel" aria-label="Volatile raw logs">
        <header><h3>Raw logs</h3><small>Volatile · 500-line bound · WebSocket {logStreamState}</small></header>
        <div class="log-filters">
          <label>Source<select bind:value={logSource}><option value="all">All</option>{#each logSources as source}<option value={source}>{source}</option>{/each}</select></label>
          <label>Stream<select bind:value={logStream}><option value="all">All</option>{#each logStreams as stream}<option value={stream}>{stream}</option>{/each}</select></label>
          <label>Level<select bind:value={logLevel}><option value="all">All</option>{#each LOG_SEVERITIES as level}<option value={level}>{level === 'unlabeled' ? 'Unlabeled' : level}</option>{/each}</select></label>
          <label>Text<input bind:value={logText} placeholder="Filter raw logs" /></label>
        </div>
        <ul class="raw-log-list" bind:this={rawLogList} aria-live="polite">{#each visibleLogs as entry (`${entry.source}-${entry.seq}`)}<li><code>{entry.source} · {entry.stream} · {parseLeadingLogSeverity(entry.line)}</code><span>{entry.line}</span></li>{:else}<li class="workspace-muted">No buffered raw logs match these filters.</li>{/each}</ul>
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
