import { defineConfig } from '@playwright/test';

const documentsApi = process.env.ROSSETE_E2E_DOCUMENTS_API;

export default defineConfig({
	use: {
		baseURL: 'http://127.0.0.1:4173'
	},
	webServer: [
		...(documentsApi
			? []
			: [
					{
						command: 'go run ./cmd/server',
						cwd: '../server',
						url: 'http://127.0.0.1:8080/healthz',
						reuseExistingServer: !process.env.CI,
						timeout: 120_000
					}
				]),
		{
			command: 'npm run build && npm run preview -- --host 127.0.0.1',
			env: documentsApi ? { ROSSETE_API_URL: documentsApi } : undefined,
			port: 4173,
			reuseExistingServer: !documentsApi && !process.env.CI,
			timeout: 120_000
		}
	],
	testMatch: '**/*.e2e.{ts,js}',
	// Search uses its own isolated SSR session fixture (npm run test:search).
	testIgnore: ['**/search.e2e.ts', '**/card-enrichment.e2e.ts', '**/relationships.e2e.ts']
});
