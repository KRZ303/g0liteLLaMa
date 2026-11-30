import { describe, expect, test } from 'bun:test';
import { resolveAddress } from './addresses';

describe('workspace addresses', () => {
  test.each([
    ['/', 'Runners', undefined],
    ['/chat', 'Chat', undefined],
    ['/tools/embeddings', 'Tools', 'Embeddings'],
    ['/tools/rerank', 'Tools', 'Rerank'],
    ['/tools/decisions', 'Tools', 'Decisions'],
    ['/tools/benchmark', 'Tools', 'Benchmark'],
    ['/library/models', 'Library', 'Models'],
    ['/library/runtimes', 'Library', 'Runtimes'],
    ['/settings/account', 'Settings', 'Account and API key'],
    ['/settings/storage', 'Settings', 'Storage'],
    ['/settings/appearance', 'Settings', 'Appearance'],
    ['/settings/maintenance', 'Settings', 'Maintenance'],
    ['/settings/about', 'Settings', 'About this machine'],
    ['/setup', 'Setup', undefined],
  ])('%s opens %s', (path, page, section) => {
    const address = resolveAddress(path, false);
    expect(address).toMatchObject({ destination: section ? { page, section } : { page } });
  });

  test.each([
    ['/tools', '/tools/embeddings'],
    ['/library', '/library/models'],
    ['/settings', '/settings/account'],
    ['/runners', '/'],
    ['/launch', '/'],
    ['/benchmarks', '/tools/benchmark'],
    ['/resources', '/library/models'],
    ['/system', '/settings/account'],
    ['/unknown', '/'],
  ])('%s redirects to %s', (path, redirect) => {
    expect(resolveAddress(path, true)).toMatchObject({ redirect });
  });

  test('legacy Launch opens the New runner panel on Runners', () => {
    expect(resolveAddress('/launch', null)).toEqual({
      redirect: '/',
      state: { newRunner: true },
    });
  });

  test('waits for the Setup landing decision at the root', () => {
    expect(resolveAddress('/', null)).toEqual({ pending: true });
    expect(resolveAddress('/', true)).toEqual({ redirect: '/setup' });
    expect(resolveAddress('/', false)).toMatchObject({ destination: { page: 'Runners' } });
    expect(resolveAddress('/chat/', null)).toMatchObject({ destination: { page: 'Chat' } });
  });
});
