import { defineConfig } from '@playwright/test';

process.env.ROSSETE_E2E_SYNC_FIXTURE = '1';
process.env.ROSSETE_E2E_DOCUMENTS_API = 'http://127.0.0.1:8088';
process.env.ROSSETE_SUPERADMIN_USERNAME = 'sync@example.test';
process.env.ROSSETE_SUPERADMIN_PASSWORD = 'isolated-test-fixture';

export default defineConfig({
	use: { baseURL: 'http://127.0.0.1:4173' },
	testMatch: ['**/worlds/sync.e2e.ts', '**/worlds/worlds.e2e.ts'],
	// Keep the default run isolated from the backend integration cases in worlds.e2e.ts.
	grep: /Card edits autosave|typing during a Card|offline-card-style|pending changes groups|local persistence failure|settings autosave|ROS-053 automatically saves block/,
	webServer: [
		{ command: 'node tests/fixtures/sync-api.mjs', url: 'http://127.0.0.1:8088/healthz' },
		{
			command: 'npm run build && npm run preview -- --host 127.0.0.1 --port 4173',
			env: { ROSSETE_API_URL: 'http://127.0.0.1:8088' },
			port: 4173,
			timeout: 120_000
		}
	]
});
