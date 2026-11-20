import { expect, test } from 'bun:test';
import { MutationObserver, QueryClient } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { toast } from 'sonner';
import { ApiError } from '@/lib/api/client';
import { useActivityPanel } from './activity-store';
import {
  feedbackError, feedbackMutationOptions, InlineError, isActiveTask, reportTaskNotice, TaskProgress, taskProgressSource, toastResult, trackTaskNotice,
} from './feedback';

test('success feedback expires and failure feedback can be dismissed', () => {
  const successId = toastResult('API address', 'copied.');
  const errorId = toastResult('API address', 'could not be copied.', {
    error: true,
    link: { label: 'Account and API key', href: '/settings/account' },
  });

  expect(toast.getHistory().find(({ id }) => id === successId)).toMatchObject({
    title: 'API address copied.', type: 'success', duration: 4000,
  });
  expect(toast.getHistory().find(({ id }) => id === errorId)).toMatchObject({
    title: 'API address could not be copied.', type: 'error', duration: Infinity, closeButton: true,
    action: { props: { to: '/settings/account', children: 'Account and API key' } },
  });
});

test('only an accepted request invalidates its named projection', async () => {
  const client = new QueryClient();
  client.setQueryData(['host-configuration'], {});
  client.setQueryData(['account'], {});
  const failure = new Error('Folder is read-only.');
  const mutation = new MutationObserver(client, feedbackMutationOptions(client, {
    object: 'Storage folders',
    success: 'saved.',
    failure: 'could not be saved.',
    change: 'hostConfiguration',
    request: async (folder: string) => {
      if (folder === '/read-only') throw failure;
      return folder;
    },
  }));

  await expect(mutation.mutate('/read-only')).rejects.toBe(failure);
  expect(client.getQueryState(['host-configuration'])?.isInvalidated).toBe(false);
  expect(toast.getHistory().at(-1)).toMatchObject({
    title: 'Storage folders could not be saved.', description: 'Folder is read-only.', type: 'error',
  });

  await expect(mutation.mutate('/writable')).resolves.toBe('/writable');
  expect(client.getQueryState(['host-configuration'])?.isInvalidated).toBe(true);
  expect(client.getQueryState(['account'])?.isInvalidated).toBe(false);
  expect(toast.getHistory().at(-1)).toMatchObject({ title: 'Storage folders saved.', type: 'success' });
});

test('runtime failure feedback opens Logs with the exact output source', async () => {
  const client = new QueryClient();
  const source = 'runtime:litert-apple-silicon';
  let modalOpen = true;
  const mutation = new MutationObserver(client, feedbackMutationOptions(client, {
    object: 'LiteRT-LM', success: 'selected.', failure: 'could not be selected.', failureOutputSource: source,
    request: async () => { throw new Error('Version check failed.'); },
    onShowOutput: () => { modalOpen = false; },
  }));

  await expect(mutation.mutate(undefined)).rejects.toThrow('Version check failed.');
  const failure = toast.getHistory().at(-1);
  const action = failure && 'action' in failure ? failure.action : undefined;
  expect(action).toMatchObject({ label: 'Show output' });
  if (!action || typeof action !== 'object' || !('onClick' in action)) throw new Error('Expected the Show output action.');
  const initial = useActivityPanel.getState();
  try {
    action.onClick({} as Parameters<typeof action.onClick>[0]);
    expect(modalOpen).toBe(false);
    expect(useActivityPanel.getState()).toMatchObject({ open: true, tab: 'logs', logFilters: { source } });
  } finally {
    useActivityPanel.setState(initial);
  }
  expect(renderToStaticMarkup(<InlineError message="The runtime check failed." outputSource={source} />)).toContain('Show output');
});

test('the shared task notice deduplicates a failure observed by both the page and the shell', () => {
  const id = 'runtime-install-notice-test';
  const source = 'runtime:litert-apple-silicon';
  trackTaskNotice(id, 'LiteRT-LM', source);
  expect(reportTaskNotice(id, 'LiteRT-LM', 'running')).toBe(false);
  expect(reportTaskNotice(id, 'LiteRT-LM', 'failed', 'Installer failed.', source)).toBe(true);
  expect(reportTaskNotice(id, 'LiteRT-LM', 'failed', 'Installer failed.', source)).toBe(true);

  const notices = toast.getHistory().filter((notice) => notice.id === `library-task-${id}`);
  expect(notices).toHaveLength(1);
  expect(notices[0]).toMatchObject({ title: 'LiteRT-LM task failed.', action: { label: 'Show output' } });
});

test('task progress has a semantic value and inline feedback has an accessible dismissal', () => {
  expect(['pending', 'running', 'completed', 'failed', 'cancelled'].filter((status) => isActiveTask({ status })))
    .toEqual(['pending', 'running']);
  const progress = renderToStaticMarkup(<TaskProgress percent={40} message="Installing runtime" />);
  expect(progress).toContain('aria-label="Task progress"');
  expect(progress).toContain('value="40"');
  expect(progress).toContain('Installing runtime');
  expect(renderToStaticMarkup(<TaskProgress />)).not.toContain('value=');

  const error = renderToStaticMarkup(<InlineError message="The folder is read-only." onDismiss={() => undefined} />);
  expect(error).toContain('role="alert"');
  expect(error).toContain('The folder is read-only.');
  expect(error).toContain('Dismiss error');
});

test('puts the app error before sanitized server detail', () => {
  const message = feedbackError(new Error('Failed to fetch\nBearer example-token'), 'The catalog could not be loaded.');
  const error = renderToStaticMarkup(<InlineError message={message} />);
  expect(error).toContain('<p>The catalog could not be loaded.</p>');
  expect(error).toContain('Failed to fetch\nBearer [redacted]');
  expect(error.indexOf('The catalog could not be loaded.')).toBeLessThan(error.indexOf('Failed to fetch'));
  expect(error).not.toContain('example-token');
  expect(feedbackError(new Error('Same error.'), 'Same error.')).toBe('Same error.');
});

test('a task 404 supersedes its cached running data', async () => {
  const client = new QueryClient();
  const queryKey = ['tasks', 'removed'];
  const running = { id: 'removed', kind: 'benchmark', status: 'running' };
  const notFound = new ApiError('Task not found.', { status: 404 });
  await client.fetchQuery({ queryKey, queryFn: async () => running });
  await expect(client.fetchQuery({ queryKey, queryFn: async () => { throw notFound; } })).rejects.toBe(notFound);
  const individual = client.getQueryState<typeof running, Error>(queryKey)!;
  expect(individual.data).toEqual(running);
  expect(taskProgressSource(undefined, individual)).toEqual({ task: undefined, taskMissing: true });
  expect(taskProgressSource(running, individual)).toEqual({ task: running, taskMissing: false });
});
