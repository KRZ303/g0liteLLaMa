import { expect, test } from 'bun:test';
import { applicationHomeNotice, derivedStoragePaths, storageRestartRequired, type HostConfiguration } from '@shared/features/resources/resources';
import type { Runner } from '@shared/lib/workspace';
import { canSaveFolder, currentProcesses, inventoryRecords, selectedFolder } from './settings-decisions';
import { accentChoices, themeChoices, validPreference } from './theme';

test('a canceled picker leaves the draft and only a changed nonempty path can be saved', () => {
  expect(selectedFolder(null)).toBeUndefined();
  expect(selectedFolder('  ')).toBeUndefined();
  expect(selectedFolder('/path with spaces')).toBe('/path with spaces');
  expect(canSaveFolder(' ', '/saved')).toBe(false);
  expect(canSaveFolder('/saved', '/saved')).toBe(false);
  expect(canSaveFolder('/chosen', '/saved')).toBe(true);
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
