import { defineConfig } from '@playwright/test';

// Coordinator tests exercise durable queue behavior without a running API or browser.
export default defineConfig({
	outputDir: 'test-results/coordinator',
	testMatch: '**/sync/coordinator.e2e.ts'
});
