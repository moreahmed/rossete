import { defineConfig } from '@playwright/test';

export default defineConfig({
	use: { baseURL: 'http://127.0.0.1:4184' },
	testMatch: '**/worlds/canvases.e2e.ts',
	webServer: [
		{
			command: 'node tests/fixtures/search-api.mjs',
			url: 'http://127.0.0.1:8087/healthz',
			reuseExistingServer: true
		},
		{
			command: 'npm run build && npm run preview -- --host 127.0.0.1 --port 4184',
			env: { ROSSETE_API_URL: 'http://127.0.0.1:8087' },
			port: 4184,
			timeout: 180_000
		}
	]
});
