import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
  reporter: 'line',
  outputDir: '/tmp/g0litellama-spec-072/playwright-results',
  use: {
    browserName: 'chromium',
    colorScheme: 'dark',
    viewport: { width: 1920, height: 1080 },
    trace: 'retain-on-failure',
  },
  projects: [
    {
      name: 'vite-fixtures',
      testIgnore: '**/headless-core.spec.ts',
      use: { baseURL: 'http://127.0.0.1:4173' },
    },
    {
      name: 'headless-core',
      testMatch: '**/headless-core.spec.ts',
      use: { trace: 'off', screenshot: 'off', video: 'off' },
    },
  ],
  webServer: {
    command: 'bun run web:dev -- --port 4173',
    env: { VITE_G0LITELLAMA_ORIGIN: 'http://127.0.0.1:4174' },
    url: 'http://127.0.0.1:4173',
    reuseExistingServer: false,
    timeout: 120_000,
  },
});
