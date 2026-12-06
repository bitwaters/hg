import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './tests', workers: 1, timeout: 40000,
  outputDir: '../.cache/browser-results',
  use: { baseURL: process.env.TEST_BASE_URL || 'http://127.0.0.1:17891', headless: true,
    viewport: { width: 1440, height: 1000 },
    launchOptions: { executablePath: process.env.BROWSER_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' },
  },
});
