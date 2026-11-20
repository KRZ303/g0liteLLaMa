import { create } from 'zustand';
import type { LogEntry } from '@/lib/api/websocket';
import { boundedAppend, parseLeadingLogSeverity, type LogSeverity, type Task } from '@/lib/workspace';

const openKey = 'g0litellama.shell.log-open.v2';
const sizeKey = 'g0litellama.shell.log-size.v1';
const defaultHeight = 216;
export const minActivityHeight = 160;
export const activityBarHeight = 32;
const maxLogLines = 2_000;

type Tab = 'tasks' | 'logs';
type LogRow = LogEntry & { key: number; severity: LogSeverity };
type Viewport = { viewportWidth: number; viewportHeight: number; dpr: number };
const defaultLogFilters = { source: 'all', stream: 'all', level: 'all', text: '' };

function currentViewport(): Viewport {
  return { viewportWidth: window.innerWidth, viewportHeight: window.innerHeight, dpr: window.devicePixelRatio };
}

export function maxActivityHeight(viewportHeight: number): number {
  return Math.max(minActivityHeight, Math.min(360, viewportHeight - 360 - activityBarHeight));
}

export function activityDragHeight(startHeight: number, distance: number, viewportHeight: number): number {
  return Math.max(minActivityHeight, Math.min(maxActivityHeight(viewportHeight), Math.round(startHeight + distance)));
}

export function activityBarText(
  tasks: readonly Pick<Task, 'id' | 'status'>[],
  acknowledged: ReadonlySet<string> | undefined,
  latest: Pick<LogEntry, 'source' | 'line'> | undefined,
) {
  let running = 0;
  const failures: string[] = [];
  for (const { status, id } of tasks) {
    if (status === 'running' || status === 'pending') running++;
    if (status === 'failed' && !acknowledged?.has(id)) failures.push(id);
  }
  return {
    running,
    runningText: `${running} running ${running === 1 ? 'task' : 'tasks'}`,
    failures,
    output: latest ? `${latest.source} · ${latest.line}` : 'No output yet.',
  };
}

export function readActivityHeight(saved: string | null, viewport: Viewport): number {
  const maximum = maxActivityHeight(viewport.viewportHeight);
  const fallback = Math.min(defaultHeight, maximum);
  if (saved === null) return fallback;
  try {
    const size: Viewport & { value: number } = JSON.parse(saved);
    return [size.value, size.viewportWidth, size.viewportHeight, size.dpr].every(Number.isFinite) &&
      size.value >= minActivityHeight && size.value <= maximum &&
      Math.abs(size.viewportWidth - viewport.viewportWidth) <= size.viewportWidth * 0.34 &&
      Math.abs(size.viewportHeight - viewport.viewportHeight) <= size.viewportHeight * 0.34 &&
      Math.abs(size.dpr - viewport.dpr) <= 0.05 ? size.value : fallback;
  } catch {
    return fallback;
  }
}

function storedPreference(key: string): string | null {
  try {
    return globalThis.localStorage?.getItem(key) ?? null;
  } catch {
    return null;
  }
}

function savePreference(key: string, value: string): void {
  try {
    globalThis.localStorage?.setItem(key, value);
  } catch {
    // The panel still works when browser storage is unavailable.
  }
}

interface ActivityState {
  open: boolean;
  height: number;
  tab: Tab;
  selectedTask?: string;
  logFilters: typeof defaultLogFilters;
  logs: LogRow[];
  pending: LogRow[];
  paused: boolean;
  setOpen(open: boolean): void;
  setHeight(startHeight: number, distance: number): void;
  setTab(tab: Tab): void;
  selectTask(id: string): void;
  setLogFilter(filter: keyof typeof defaultLogFilters, value: string): void;
  showOutput(source: string): void;
  appendLog(entry: LogEntry): void;
  togglePause(): void;
  clearLogs(): void;
}

export const useActivityPanel = create<ActivityState>()((set, get) => {
  let nextLogKey = 0;
  return {
    open: storedPreference(openKey) === 'true',
    height: typeof window === 'undefined' ? defaultHeight : readActivityHeight(storedPreference(sizeKey), currentViewport()),
    tab: 'tasks',
    logFilters: defaultLogFilters,
    logs: [],
    pending: [],
    paused: false,
    setOpen: (open) => {
      savePreference(openKey, String(open));
      set({ open });
    },
    setHeight: (startHeight, distance) => {
      const viewport = currentViewport();
      const value = activityDragHeight(startHeight, distance, viewport.viewportHeight);
      if (value === get().height) return;
      savePreference(sizeKey, JSON.stringify({ value, ...viewport }));
      set({ height: value });
    },
    setTab: (tab) => set({ tab }),
    selectTask: (id) => {
      savePreference(openKey, 'true');
      set({ open: true, tab: 'tasks', selectedTask: id });
    },
    setLogFilter: (filter, value) => set(({ logFilters }) => ({ logFilters: { ...logFilters, [filter]: value } })),
    showOutput: (source) => {
      savePreference(openKey, 'true');
      set({ open: true, tab: 'logs', logFilters: { ...defaultLogFilters, source } });
    },
    appendLog: (entry) => {
      const { logs, pending, paused } = get();
      const matchesEntry = (row: LogRow) => row.seq === entry.seq && row.source === entry.source &&
        row.stream === entry.stream && row.line === entry.line;
      // A reconnect can replay the server ring, or restart the sequence if the core changed.
      if (logs.some(matchesEntry) || pending.some(matchesEntry)) return;
      const row: LogRow = { ...entry, key: nextLogKey++, severity: parseLeadingLogSeverity(entry.line) };
      set(paused ? { pending: boundedAppend(pending, row, maxLogLines) } : { logs: boundedAppend(logs, row, maxLogLines) });
    },
    togglePause: () => set(({ paused, logs, pending }) => paused
      ? { paused: false, logs: [...logs, ...pending].slice(-maxLogLines), pending: [] }
      : { paused: true }),
    clearLogs: () => set({ logs: [], pending: [] }),
  };
});
