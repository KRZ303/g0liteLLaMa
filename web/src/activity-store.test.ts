import { beforeEach, expect, test } from 'bun:test';
import { maxActivityHeight, minActivityHeight, readActivityHeight, useActivityPanel } from './activity-store';

const state = useActivityPanel.getState;

beforeEach(() => {
  useActivityPanel.setState(useActivityPanel.getInitialState(), true);
});

function append(seq: number, line = `info: line ${seq}`) {
  state().appendLog({ seq, line, source: 'core', stream: 'stderr' });
}

test('retains recent logs, ignores exact replays, and accepts a reused number from a restarted core', () => {
  for (let seq = 1; seq <= 505; seq++) append(seq);
  append(20);
  append(20, 'warn: new core');

  expect(state().logs).toHaveLength(500);
  expect(state().logs[0].seq).toBe(7);
  expect(state().logs.filter((row) => row.seq === 20)).toHaveLength(2);
  expect(state().logs.at(-1)?.severity).toBe('warn');
});

test('pause holds new lines until follow, and clear empties both buffers', () => {
  append(1);
  state().togglePause();
  append(2);
  append(3);
  expect(state().logs.map((row) => row.seq)).toEqual([1]);
  expect(state().pending).toHaveLength(2);

  state().togglePause();
  expect(state().logs.map((row) => row.seq)).toEqual([1, 2, 3]);
  expect(state().pending).toHaveLength(0);

  state().togglePause();
  append(4);
  state().clearLogs();
  state().togglePause();
  expect(state().logs).toHaveLength(0);
  expect(state().pending).toHaveLength(0);
});

test('selecting a task opens its tab and the selection survives closing the panel', () => {
  state().setTab('logs');
  state().selectTask('task-1');
  expect(state()).toMatchObject({ open: true, tab: 'tasks', selectedTask: 'task-1' });

  state().setOpen(false);
  state().setOpen(true);
  expect(state().selectedTask).toBe('task-1');
});

test('uses the Svelte height preference only in a compatible viewport', () => {
  const viewport = { viewportWidth: 1512, viewportHeight: 880, dpr: 2 };
  const saved = JSON.stringify({ value: 300, ...viewport });

  expect(readActivityHeight(saved, viewport)).toBe(300);
  expect(readActivityHeight(saved, { ...viewport, dpr: 1 })).toBe(216);
  expect(readActivityHeight(saved, { ...viewport, viewportWidth: 2200 })).toBe(216);
  expect(readActivityHeight('{', viewport)).toBe(216);
  expect(maxActivityHeight(500)).toBe(minActivityHeight);
  expect(readActivityHeight(saved, { ...viewport, viewportHeight: 500 })).toBe(minActivityHeight);
});
