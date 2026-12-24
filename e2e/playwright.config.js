// Golden paths in a real browser at phone size. They sign up a new business,
// so run them against a local or staging site, never production.
const { defineConfig } = require("@playwright/test");

module.exports = defineConfig({
  testDir: ".",
  timeout: 60_000,
  fullyParallel: true,
  retries: 0,
  reporter: "list",
  use: {
    baseURL: process.env.E2E_BASE_URL || "http://localhost:8082",
    viewport: { width: 360, height: 740 },
    hasTouch: true,
    isMobile: true,
    actionTimeout: 8_000,
    navigationTimeout: 10_000,
    trace: "retain-on-failure",
  },
  projects: [{ name: "phone", use: { browserName: "chromium" } }],
});
