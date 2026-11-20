import { create } from 'zustand';
import type { LogEntry } from '@shared/lib/api/websocket';
import { boundedAppend, parseLeadingLogSeverity, type LogSeverity } from '@shared/lib/workspace';

const openKey = 'g0litellama.shell.log-open.v2';
const sizeKey = 'g0litellama.shell.log-size.v1';
const defaultHeight = 216;
export const minActivityHeight = 160;
const maxLogLines = 500;

type Tab = 'tasks' | 'logs';
type LogRow = LogEntry & { key: number; severity: LogSeverity };
type Viewport = { viewportWidth: number; viewportHeight: number; dpr: number };

function currentViewport(): Viewport {
  return { viewportWidth: window.innerWidth, viewportHeight: window.innerHeight, dpr: window.devicePixelRatio };
}

export function maxActivityHeight(viewportHeight: number): number {
  return Math.max(minActivityHeight, Math.min(360, viewportHeight - 360));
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
  logs: LogRow[];
  pending: LogRow[];
  paused: boolean;
  setOpen(open: boolean): void;
  setHeight(height: number): void;
  setTab(tab: Tab): void;
  selectTask(id: string): void;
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
    logs: [],
    pending: [],
    paused: false,
    setOpen: (open) => {
      savePreference(openKey, String(open));
      set({ open });
    },
    setHeight: (height) => {
      const viewport = currentViewport();
      const value = Math.max(minActivityHeight, Math.min(maxActivityHeight(viewport.viewportHeight), Math.round(height)));
      savePreference(sizeKey, JSON.stringify({ value, ...viewport }));
      set({ height: value });
    },
    setTab: (tab) => set({ tab }),
    selectTask: (id) => {
      savePreference(openKey, 'true');
      set({ open: true, tab: 'tasks', selectedTask: id });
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
