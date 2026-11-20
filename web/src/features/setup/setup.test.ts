import { expect, test } from 'bun:test';
import { recommendedItems, recommendedRow } from './setup';

test('maps recommended inventory to individual jobs and guards unavailable candidates', () => {
  const candidate = {
    key: 'unavailable-litert', kind: 'litert', recommended: true, label: 'LiteRT-LM', backend: 'cpu',
    platform: 'test', version: 'test', updateState: 'current', targetFolder: 'test',
    installed: false, selected: false, unavailableReason: 'No wheel for this platform.',
  };
  const model = { id: 'chat', role: 'main', runtime: 'litert', state: 'missing', sizeBytes: 1024, required: true };
  const rows = recommendedItems([candidate, { ...candidate, key: 'other', recommended: false }], [model], ['chat', 'other']);
  expect(rows.map(({ statePath }) => statePath)).toEqual(['runtimeInstalls.unavailable-litert', 'models.chat.download']);
  expect(recommendedRow(rows[0], undefined, false, undefined, true)).toEqual({
    state: 'Unavailable', failure: 'No wheel for this platform.',
  });
  expect(recommendedRow(rows[0], undefined, false)).toEqual({ state: 'Missing' });
  const task = { id: 'model-task', kind: 'modelDownload', status: 'failed', statePath: rows[1].statePath, error: 'Download interrupted' };
  expect(recommendedRow(rows[1], task, false, undefined, true)).toEqual({ state: 'Failed', failure: 'Download interrupted' });
  expect(recommendedRow(rows[1], task, true)).toEqual({ state: 'Running' });
});
