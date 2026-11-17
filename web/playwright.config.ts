import { defineConfig } from '@playwright/test';
const origin = `http://127.0.0.1:${process.env.WEB_PORT ?? '5173'}`;
export default defineConfig({
  testDir: './tests',
  workers: 1,
  timeout: 90000,
  use: {
    baseURL: origin,
    headless: true,
    trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env.CHROMIUM_EXECUTABLE_PATH },
  },
  webServer: {
    command: 'make -C .. web-dev',
    url: origin,
    reuseExistingServer: false,
    env: { API_TARGET: process.env.API_TARGET ?? 'http://127.0.0.1:8080' },
  },
});
