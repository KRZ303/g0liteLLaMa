import type { Runner } from '@shared/lib/workspace';

export function selectedFolder(path: string | null) {
  return path?.trim() ? path : undefined;
}

export function canSaveFolder(path: string, saved: string) {
  return path.trim() !== '' && path !== saved;
}

export function currentProcesses(runners: readonly Runner[]) {
  return runners.filter(({ launch, state }) => launch && (state === 'running' || state === 'starting' || state === 'stopping'));
}

export function inventoryRecords(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value) ? value.filter((item) => item !== null && typeof item === 'object' && !Array.isArray(item)) : [];
}
