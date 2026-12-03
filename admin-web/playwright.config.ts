import { defineConfig } from '@playwright/test';

const baseURL = 'http://127.0.0.1:3296';
export default defineConfig({
  testDir: './tests/browser',
  outputDir: 'e2e-out/results',
  reporter: [
    ['list'],
    ['html', { outputFolder: 'e2e-out/playwright-report', open: 'never' }],
  ],
  use: { baseURL, browserName: 'chromium', trace: 'retain-on-failure' },
  webServer: {
    command:
      'npm run build && npm exec -- vite preview --base /manage/ --host 127.0.0.1 --port 3296 --strictPort',
    url: `${baseURL}/manage/`,
    timeout: 180_000,
  },
});
