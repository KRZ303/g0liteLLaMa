import { storageSettings, type HostConfiguration, type HostPathField } from '@/features/resources/resources';
import type { Runner } from '@/lib/workspace';

export const storageSubfolder = '.g0litellama';
export type StorageDraft = Partial<Record<HostPathField, string>>;

export function selectedFolder(path: string | null) {
  if (!path?.trim()) return undefined;
  const windowsPath = path.startsWith('\\') || /^[A-Za-z]:\\/.test(path);
  const separator = windowsPath ? '\\' : '/';
  const parent = path.replace(windowsPath ? /\\+$/ : /\/+$/, '');
  const name = parent.slice(parent.lastIndexOf(separator) + 1);
  return name.toLowerCase() === storageSubfolder ? parent : `${parent}${separator}${storageSubfolder}`;
}

export function canSaveFolder(path: string, saved: string) {
  return path.trim() !== '' && path !== saved;
}

export function firstRunStorage(host: HostConfiguration, drafts: StorageDraft, overrideFolders: boolean) {
  const currentHome = host.applicationHome.current;
  const home = (!host.applicationHome.overrideActive && drafts.applicationHome?.trim()) || currentHome;
  const windows = !currentHome.startsWith('/');
  const modelDefault = windows ? `${home.replace(/[\\/]+$/, '')}\\models` : `${home.replace(/\/+$/, '')}/models`;
  const updates: StorageDraft = {};
  const rows = storageSettings(host).filter(({ field }) => field === 'applicationHome' || overrideFolders)
    .map((row) => {
      const { field, setting } = row;
      let defaultPath = setting.current;
      if (setting.source === 'application home') {
        if (field === 'modelFolder') defaultPath = modelDefault;
        if (field === 'runtimeFolder') defaultPath = home;
      }
      const value = (setting.overrideActive ? undefined : drafts[field]) ?? defaultPath;
      if (value !== defaultPath) updates[field] = value;
      return { ...row, value };
    });
  return { rows, updates };
}

export function currentProcesses(runners: readonly Runner[]) {
  return runners.filter(({ launch, state }) => launch && (state === 'running' || state === 'starting' || state === 'stopping'));
}

export function inventoryRecords(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value) ? value.filter((item) => item !== null && typeof item === 'object' && !Array.isArray(item)) : [];
}
