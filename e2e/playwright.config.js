// Run through scripts/check.sh e2e: it prepares the instance, starts serve
// and runs this suite in the Playwright container that shares its network.
import { defineConfig, devices } from '@playwright/test';

const ci = Boolean(process.env.CI);

export default defineConfig({
  testDir: '.',
  testMatch: '*.spec.js',
  forbidOnly: ci,
  retries: ci ? 2 : 0,
  fullyParallel: true,
  reporter: ci ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    // "localhost", not 127.0.0.1: the app registers its service worker only
    // on https or localhost.
    baseURL: process.env.BASE_URL || 'http://localhost:8080',
    locale: 'de-DE',
    timezoneId: 'Europe/Berlin',
    trace: 'on-first-retry',
  },
  projects: [
    { name: 'chromium', use: { ...devices['Desktop Chrome'] } },
    { name: 'firefox', use: { ...devices['Desktop Firefox'] } },
    { name: 'webkit', use: { ...devices['Desktop Safari'] } },
  ],
});
