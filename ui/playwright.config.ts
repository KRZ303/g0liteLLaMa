import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { defineConfig } from '@playwright/test';

export default defineConfig<object, { releaseUI: 'react' }>({
  testDir: './e2e',
  forbidOnly: true,
  retries: 0,
  workers: 1,
  reporter: 'line',
  outputDir: join(tmpdir(), 'g0litellama-react-ui', 'playwright-results'),
  use: {
    browserName: 'chromium',
    colorScheme: 'dark',
    viewport: { width: 1920, height: 1080 },
    launchOptions: { executablePath: process.env.G0LITELLAMA_E2E_CHROMIUM },
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
  projects: [{ name: 'react-ui', use: { releaseUI: 'react' } }],
});
