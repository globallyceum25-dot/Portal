// End-to-end tests: the real site in a real browser against the Go backend
// (in-memory store, so nothing touches Supabase). Ports 8185/8190 are used so
// a running local dev setup on 8085/8090 is never reused by accident.
//   npm run test:e2e
const { defineConfig, devices } = require('@playwright/test');

module.exports = defineConfig({
  testDir: 'e2e',
  timeout: 45_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: 'http://localhost:8185',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    serviceWorkers: 'block', // always test the files on disk, never a cached copy
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: [
    {
      command: 'go run ./cmd/server',
      cwd: 'backend',
      url: 'http://localhost:8190/api/healthz',
      timeout: 180_000,
      reuseExistingServer: false,
      env: {
        PORT: '8190',
        DATABASE_URL: '', // in-memory store
        DEV_AUTH: 'true',
        BOOTSTRAP_SUPER_ADMINS: 'admin@ci.test',
        JWT_SECRET: 'e2e-only-secret',
        ALLOWED_ORIGIN: 'http://localhost:8185',
        RATE_LIMIT_PER_SECOND: '1000',
      },
    },
    {
      command: 'python3 -m http.server 8185 --bind 127.0.0.1',
      url: 'http://localhost:8185/login.html',
      stdout: 'ignore',
      stderr: 'ignore',
      reuseExistingServer: false,
    },
  ],
});
