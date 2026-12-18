import { defineConfig } from '@playwright/test';

export default defineConfig({
	use: {
		baseURL: 'http://127.0.0.1:4173'
	},
	webServer: [
		{
			command: 'go run ./cmd/server',
			cwd: '../server',
			url: 'http://127.0.0.1:8080/healthz',
			reuseExistingServer: !process.env.CI,
			timeout: 120_000
		},
		{
			command: 'npm run build && npm run preview -- --host 127.0.0.1',
			port: 4173,
			reuseExistingServer: !process.env.CI,
			timeout: 120_000
		}
	],
	testMatch: '**/*.e2e.{ts,js}'
});
