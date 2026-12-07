import { matchRoutes } from 'react-router';

export const newRunnerPath = '/runners/new';

export const destinations = {
  '/': { page: 'Runners', unit: 'WU-26' },
  [newRunnerPath]: { page: 'New runner', unit: 'WU-26' },
  '/chat': { page: 'Chat', unit: 'WU-27' },
  '/api-explorer': { page: 'API explorer' },
  '/tools/embeddings': { page: 'Tools', section: 'Embeddings', unit: 'WU-29' },
  '/tools/rerank': { page: 'Tools', section: 'Rerank', unit: 'WU-29' },
  '/tools/decisions': { page: 'Tools', section: 'Decisions', unit: 'WU-29' },
  '/tools/benchmark': { page: 'Tools', section: 'Benchmark', unit: 'WU-29' },
  '/library/models': { page: 'Library', section: 'Models', unit: 'WU-28' },
  '/library/suggestions': { page: 'Library', section: 'Suggestions', unit: 'WU-28' },
  '/library/runtimes': { page: 'Library', section: 'Runtimes', unit: 'WU-28' },
  '/settings/account': { page: 'Settings', section: 'Account and API key', unit: 'WU-30' },
  '/settings/storage': { page: 'Settings', section: 'Storage', unit: 'WU-30' },
  '/settings/appearance': { page: 'Settings', section: 'Appearance', unit: 'WU-30' },
  '/settings/maintenance': { page: 'Settings', section: 'Maintenance', unit: 'WU-30' },
  '/settings/about': { page: 'Settings', section: 'About this machine', unit: 'WU-30' },
  '/setup': { page: 'Setup', unit: 'WU-30' },
} as const;

const redirects = {
  '/tools': '/tools/embeddings',
  '/library': '/library/models',
  '/settings': '/settings/account',
  '/runners': '/',
  '/launch': newRunnerPath,
  '/benchmarks': '/tools/benchmark',
  '/resources': '/library/models',
  '/system': '/settings/account',
} as const satisfies Record<string, keyof typeof destinations>;

type ResolvedAddress =
  | { destination: (typeof destinations)[keyof typeof destinations] }
  | { redirect: string }
  | { pending: true };

const routes = [
  ...Object.entries(destinations).map(([path, destination]) => ({ path, destination, caseSensitive: true })),
  ...Object.entries(redirects).map(([path, redirect]) => ({ path, redirect, caseSensitive: true })),
];

export function resolveAddress(pathname: string, setupIncomplete: boolean | null): ResolvedAddress {
  const route = matchRoutes(routes, pathname)?.[0]?.route;
  if (!route) return { redirect: '/' };
  if ('redirect' in route) return { redirect: route.redirect };
  if (route.path === '/') {
    if (setupIncomplete === null) return { pending: true };
    if (setupIncomplete) return { redirect: '/setup' };
  }
  return { destination: route.destination };
}
