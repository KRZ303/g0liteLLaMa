import { beforeEach, expect, test } from 'bun:test';
import {
  activityBarHeight, activityBarText, activityDragHeight, maxActivityHeight, minActivityHeight,
  readActivityHeight, useActivityPanel,
} from './activity-store';

const state = useActivityPanel.getState;

beforeEach(() => {
  useActivityPanel.setState(useActivityPanel.getInitialState(), true);
});

function append(seq: number, line = `info: line ${seq}`) {
  state().appendLog({ seq, line, source: 'core', stream: 'stderr' });
}

test('retains recent logs, ignores exact replays, and accepts a reused number from a restarted core', () => {
  for (let seq = 1; seq <= 2_005; seq++) append(seq);
  append(20);
  append(20, 'warn: new core');

  expect(state().logs).toHaveLength(2_000);
  expect(state().logs[0].seq).toBe(7);
  expect(state().logs.filter((row) => row.seq === 20)).toHaveLength(2);
  expect(state().logs.at(-1)?.severity).toBe('warn');
});

test('caps both paused output and the combined ring when following again', () => {
  append(1);
  state().togglePause();
  for (let seq = 2; seq <= 2_002; seq++) append(seq);
  expect(state().pending).toHaveLength(2_000);
  state().togglePause();
  expect(state().logs).toHaveLength(2_000);
  expect(state().logs[0].seq).toBe(3);
  expect(state().logs.at(-1)?.seq).toBe(2_002);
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

test('Show output opens Logs for a source before its first line and removes stale filters', () => {
  state().setLogFilter('source', 'runner:other');
  state().setLogFilter('stream', 'stderr');
  state().setLogFilter('level', 'error');
  state().setLogFilter('text', 'previous text');
  state().showOutput('runtime:fixture');
  expect(state()).toMatchObject({
    open: true, tab: 'logs', logs: [],
    logFilters: { source: 'runtime:fixture', stream: 'all', level: 'all', text: '' },
  });
});

test('Activity bar counts active tasks and displays new failures and the latest output', () => {
  expect(activityBarText([], undefined, undefined)).toEqual({
    running: 0, runningText: '0 running tasks', failures: [], output: 'No output yet.',
  });
  expect(activityBarText([
    { id: 'running', status: 'running' },
    { id: 'pending', status: 'pending' },
    { id: 'old', status: 'failed' },
    { id: 'new', status: 'failed' },
    { id: 'done', status: 'succeeded' },
  ], new Set(['old']), { source: 'system', line: 'ready' })).toEqual({
    running: 2, runningText: '2 running tasks', failures: ['new'], output: 'system · ready',
  });
  expect(activityBarText([{ id: 'one', status: 'running' }], undefined, undefined).runningText).toBe('1 running task');
});

test('resizes from the bar or handle within viewport bounds that reserve space for the bar', () => {
  expect(activityDragHeight(0, 240, 982)).toBe(240);
  expect(activityDragHeight(240, -22.8, 982)).toBe(217);
  expect(activityDragHeight(216, -150, 982)).toBe(minActivityHeight);
  expect(activityDragHeight(216, 500, 982)).toBe(360);
  expect(activityDragHeight(216, 500, 680)).toBe(680 - 360 - activityBarHeight);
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
