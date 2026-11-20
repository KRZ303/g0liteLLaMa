import { expect, test } from 'bun:test';
import { MutationObserver, QueryClient } from '@tanstack/react-query';
import { renderToStaticMarkup } from 'react-dom/server';
import { toast } from 'sonner';
import { feedbackMutationOptions, InlineError, isActiveTask, TaskProgress, toastResult } from './feedback';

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
