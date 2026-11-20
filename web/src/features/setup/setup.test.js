import { expect, test } from 'bun:test';
import { hardwareSummary } from './setup';

test('formats one hardware line with the supplied core count and NPU evidence', () => {
  const hardware = {
    os: 'linux', architecture: 'amd64', cpu: { model: 'Fixture CPU', logicalCores: 12 },
    gpus: [{ name: 'Fixture GPU' }], accelerators: [{ id: 'cuda' }, { name: 'Fixture NPU' }],
  };
  expect(hardwareSummary(hardware, true)).toBe('linux amd64 · Fixture CPU · 12 logical cores · Fixture GPU · cuda · Fixture NPU');
  expect(hardwareSummary({ ...hardware, accelerators: [] }, true)).toContain('NPU not reported');
  expect(hardwareSummary(hardware)).toBe('linux amd64 · Fixture CPU · Fixture GPU · cuda · Fixture NPU');
  expect(hardwareSummary({}, true)).toBe('No hardware inventory reported.');
});
