import { defineConfig } from '@playwright/test';
export default defineConfig({
	use: { baseURL: 'http://127.0.0.1:4175' },
	testMatch: '**/card-enrichment.e2e.ts',
	webServer: [
		{ command: 'node tests/fixtures/search-api.mjs', url: 'http://127.0.0.1:8087/healthz' },
		{
			command: 'npm run build && npm run preview -- --host 127.0.0.1 --port 4175',
			env: { ROSSETE_API_URL: 'http://127.0.0.1:8087' },
			port: 4175,
			timeout: 120_000
		}
	]
});
