import { expect, test } from 'bun:test';
import { applicationHomeNotice, derivedStoragePaths, storageRestartRequired, type HostConfiguration } from '@/features/resources/resources';
import type { Runner } from '@/lib/workspace';
import { canSaveFolder, currentProcesses, firstRunStorage, inventoryRecords, selectedFolder } from './settings-decisions';
import { accentChoices, themeChoices, validPreference } from './theme';

test('a canceled picker leaves the draft and only a changed nonempty path can be saved', () => {
  expect(selectedFolder(null)).toBeUndefined();
  expect(selectedFolder('  ')).toBeUndefined();
  expect(canSaveFolder(' ', '/saved')).toBe(false);
  expect(canSaveFolder('/saved', '/saved')).toBe(false);
  expect(canSaveFolder('/chosen', '/saved')).toBe(true);
});

test('a storage picker appends the app folder once using the native path separator', () => {
  for (const [chosen, expected] of [
    ['/', '/.g0litellama'],
    ['/path with spaces/', '/path with spaces/.g0litellama'],
    ['/folder\\name', '/folder\\name/.g0litellama'],
    ['/models/.g0litellama/', '/models/.g0litellama'],
    ['/models/.g0liteLLaMa', '/models/.g0liteLLaMa'],
    ['/models/.g0litellama-backup', '/models/.g0litellama-backup/.g0litellama'],
    ['D:\\', 'D:\\.g0litellama'],
    ['D:\\Models\\.g0litellama\\', 'D:\\Models\\.g0litellama'],
    ['\\\\server\\share', '\\\\server\\share\\.g0litellama'],
  ]) {
    expect(selectedFolder(chosen)).toBe(expected);
  }
});

test('storage notices track the actual restart flag and runtime location', () => {
  const setting = { current: '/current', savedNextStart: '/current', source: 'default', overrideActive: false, restartRequired: false };
  const path = { path: '/derived', source: 'default', overrideActive: false };
  const host: HostConfiguration = { applicationHome: setting, modelFolder: setting, runtimeFolder: setting,
    liteRTCacheFolder: setting, llamaCacheFolder: setting, runtimeFolderFollowsApplicationHome: true,
    database: path, liteRTRuntimes: path, llamaRuntimes: path, backendConfig: path, configPath: '/config' };
  expect(storageRestartRequired(host)).toBe(false);
  expect(storageRestartRequired({ ...host, modelFolder: { ...setting, restartRequired: true } })).toBe(true);
  expect(applicationHomeNotice(true)).toContain('runtimes stored in this home');
  expect(applicationHomeNotice(false)).toBe('The new home starts without your account, database, and probe results.');
  expect(Object.keys(derivedStoragePaths(host))).toEqual(['Database', 'LiteRT runtimes', 'llama.cpp runtimes', 'Backend config']);
});

test('first-run storage keeps derived defaults and submits only visible, editable changes', () => {
  const home = { current: 'C:\\Users\\operator\\.g0liteLLaMa', savedNextStart: 'C:\\old', source: 'default',
    overrideActive: false, restartRequired: false };
  const path = { path: 'C:\\unused', source: 'default', overrideActive: false };
  const host: HostConfiguration = {
    applicationHome: home,
    modelFolder: { ...home, current: `${home.current}\\models`, source: 'application home' },
    runtimeFolder: { ...home, source: 'application home' },
    liteRTCacheFolder: { ...home, current: 'C:\\LiteRT', source: 'environment', overrideActive: true },
    llamaCacheFolder: { ...home, current: 'C:\\HuggingFace', source: 'runtime default' },
    runtimeFolderFollowsApplicationHome: true,
    database: path, liteRTRuntimes: path, llamaRuntimes: path, backendConfig: path, configPath: 'C:\\config',
  };
  expect(firstRunStorage(host, {}, false).updates).toEqual({});
  const drafts = { applicationHome: 'D:\\Storage\\.g0litellama', liteRTCacheFolder: 'D:\\LiteRT', llamaCacheFolder: 'D:\\Drafts' };
  const collapsed = firstRunStorage(host, drafts, false);
  expect(collapsed.rows.map(({ field }) => field)).toEqual(['applicationHome']);
  expect(collapsed.updates).toEqual({ applicationHome: drafts.applicationHome });
  const expanded = firstRunStorage(host, drafts, true);
  expect(expanded.rows.map(({ value }) => value)).toEqual([
    drafts.applicationHome, `${drafts.applicationHome}\\models`, drafts.applicationHome, 'C:\\LiteRT', drafts.llamaCacheFolder,
  ]);
  expect(expanded.updates).toEqual({ applicationHome: drafts.applicationHome, llamaCacheFolder: drafts.llamaCacheFolder });
});

test('reports each active managed runner and filters malformed hardware rows', () => {
  const runner: Runner = { id: 'runner', launch: true, state: 'running', runtime: 'litert', backend: 'cpu', role: 'main' };
  expect(currentProcesses([runner, { ...runner, state: 'stopped' }, { ...runner, launch: false }])).toEqual([runner]);
  expect(inventoryRecords([null, false, [], { id: 'gpu' }])).toEqual([{ id: 'gpu' }]);
});

test('uses the saved theme and accent or their defaults', () => {
  expect(validPreference('light', themeChoices)).toBe('light');
  expect(validPreference(null, themeChoices)).toBe('system');
  expect(validPreference('iris', accentChoices)).toBe('iris');
  expect(validPreference('other', accentChoices)).toBe('bone');
});
