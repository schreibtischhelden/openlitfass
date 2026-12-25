// Run through scripts/check.sh e2e: it prepares the instance, starts serve
// and runs this suite in the Playwright container that shares its network.
import { defineConfig, devices } from '@playwright/test';

const ci = Boolean(process.env.CI);
// axe runs on one engine only, see axe.spec.js.
const oneEngine = 'axe.spec.js';

export default defineConfig({
  testDir: '.',
  outputDir: `test-results/${process.env.E2E_LANGUAGE || 'de'}`,
  testMatch: '*.spec.js',
  // The pictures come from the pinned Playwright image, so without the platform.
  snapshotPathTemplate: '{testDir}/snapshots/{arg}{ext}',
  forbidOnly: ci,
  retries: ci ? 2 : 0,
  fullyParallel: true,
  reporter: ci ? [['list'], ['html', { open: 'never', outputFolder: `playwright-report/${process.env.E2E_LANGUAGE || 'de'}` }]] : 'list',
  use: {
    // The service worker needs a secure context: https or this machine.
    baseURL: process.env.BASE_URL || 'http://localhost:8080',
    locale: process.env.E2E_LANGUAGE === 'en' ? 'en-GB' : 'de-DE',
    timezoneId: 'Europe/Berlin',
    trace: 'on-first-retry',
  },
  projects: [
    { name: 'chromium', use: { ...devices['Desktop Chrome'] } },
    { name: 'firefox', testIgnore: oneEngine, use: { ...devices['Desktop Firefox'] } },
    { name: 'webkit', testIgnore: oneEngine, use: { ...devices['Desktop Safari'] } },
  ],
});
