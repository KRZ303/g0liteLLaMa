import { expect, test } from 'bun:test';
import type { Runner } from '../../lib/workspace';
import { setupSteps } from './setup';

test('Setup counts explicit runners and reachable implicit runners', () => {
  const runner: Runner = {
    id: 'main-litert', runtime: 'litert', role: 'main', backend: 'cpu', state: 'external', launch: false,
  };
  const done = (runner: Runner) => setupSteps({ models: [], runners: [runner] }, [])[2].done;
  expect(done({ ...runner, implicit: true, health: 'unknown' })).toBe(false);
  expect(done({ ...runner, implicit: true, health: 'failed' })).toBe(false);
  expect(done({ ...runner, implicit: true, health: 'healthy' })).toBe(true);
  expect(done({ ...runner, health: 'unknown' })).toBe(true);
});
