import fs from 'node:fs';
import path from 'node:path';
import {
	expect,
	test,
	type APIRequestContext,
	type BrowserContext,
	type Page,
	type Route
} from '@playwright/test';
import type { Card, CardPage } from '#lib/api/cards.ts';
import type { World, WorldPage } from '#lib/api/worlds.ts';

const APP_ORIGIN = 'http://127.0.0.1:4173';
const API_ORIGIN = 'http://127.0.0.1:8080';

interface LoginResult {
	token: string;
	account: {
		id: string;
		email: string;
		displayName: string;
		platformRole: string;
	};
}

function readServerEnv(): Record<string, string> {
	const candidate = path.resolve(process.cwd(), 'server/.env');
	const values: Record<string, string> = {};
	const candidates = [path.resolve(process.cwd(), '../server/.env'), candidate];
	for (const file of candidates) {
		if (!fs.existsSync(file)) continue;
		for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
			const match = /^([A-Z0-9_]+)=(.*)$/.exec(line.trim());
			if (!match) continue;
			let value = match[2].trim();
			if (
				(value.startsWith('"') && value.endsWith('"')) ||
				(value.startsWith("'") && value.endsWith("'"))
			) {
				value = value.slice(1, -1);
			}
			values[match[1]] = value;
		}
		break;
	}
	return values;
}

function superAdminCredentials(): { email: string; password: string } {
	const fileEnv = readServerEnv();
	const email = process.env.ROSSETE_SUPERADMIN_USERNAME || fileEnv.ROSSETE_SUPERADMIN_USERNAME;
	const password = process.env.ROSSETE_SUPERADMIN_PASSWORD || fileEnv.ROSSETE_SUPERADMIN_PASSWORD;
	if (!email || !password) {
		throw new Error(
			'Playwright sync tests need super-admin credentials from server/.env or ROSSETE_SUPERADMIN_* environment variables.'
		);
	}
	return { email, password };
}

async function apiLogin(
	request: APIRequestContext,
	email: string,
	password: string
): Promise<LoginResult> {
	const response = await request.post(`${API_ORIGIN}/api/v1/auth/login`, {
		data: { email, password }
	});
	expect(response.ok(), await response.text()).toBeTruthy();
	const payload = (await response.json()) as {
		accessToken?: string;
		account?: LoginResult['account'];
	};
	expect(payload.accessToken).toBeTruthy();
	expect(payload.account?.id).toBeTruthy();
	return {
		token: payload.accessToken as string,
		account: payload.account as LoginResult['account']
	};
}

async function loginSuperAdmin(page: Page, context: BrowserContext): Promise<LoginResult> {
	if (process.env.ROSSETE_E2E_SYNC_FIXTURE === '1') {
		const session = {
			token: 'sync-test-session',
			account: {
				id: '99999999-9999-4999-8999-999999999999',
				email: 'sync@example.test',
				displayName: 'Sync test account',
				platformRole: 'super_admin'
			}
		};
		await context.addCookies([{ name: 'rossete_token', value: session.token, url: APP_ORIGIN }]);
		return session;
	}
	const { email, password } = superAdminCredentials();
	const session = await apiLogin(page.request, email, password);
	await context.addCookies([{ name: 'rossete_token', value: session.token, url: APP_ORIGIN }]);
	return session;
}

async function fulfillJson(
	route: Route,
	status: number,
	body: unknown,
	headers: Record<string, string> = {}
): Promise<void> {
	await route.fulfill({
		status,
		headers: { 'content-type': 'application/json', ...headers },
		body: JSON.stringify(body)
	});
}

function makeWorld(overrides: Partial<World> = {}): World {
	return {
		id: '11111111-1111-4111-8111-111111111111',
		ownerAccountId: '99999999-9999-4999-8999-999999999999',
		name: 'Aether',
		description: 'A shared world for stories.',
		genre: 'Fantasy',
		theme: { colorMode: 'dark', accentColor: '#4A88A0' },
		status: 'active',
		createdAt: '2026-01-01T12:00:00.000Z',
		updatedAt: '2026-01-02T12:00:00.000Z',
		deletedAt: null,
		version: 1,
		...overrides
	};
}

function worldPage(items: World[]): WorldPage {
	return { items, nextCursor: null };
}

function makeCard(worldId: string, overrides: Partial<Card> = {}): Card {
	return {
		id: '44444444-4444-4444-8444-444444444444',
		worldId,
		name: 'Card',
		aliases: [],
		typeId: null,
		subtypeId: null,
		parentDocumentId: null,
		coverImage: null,
		properties: {},
		contentBlocks: [],
		status: 'active',
		createdBy: '99999999-9999-4999-8999-999999999999',
		updatedBy: '99999999-9999-4999-8999-999999999999',
		createdAt: '2026-01-01T12:00:00.000Z',
		updatedAt: '2026-01-02T12:00:00.000Z',
		deletedAt: null,
		version: 1,
		...overrides
	};
}

function cardPage(items: Card[]): CardPage {
	return { items, nextCursor: null };
}

function isWorldsApi(url: URL): boolean {
	return url.pathname.startsWith('/api/v1/worlds');
}

async function mockBasicWorlds(route: Route, url: URL, worlds: World[]): Promise<boolean> {
	const request = route.request();
	if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
		await fulfillJson(route, 200, worldPage(worlds));
		return true;
	}
	if (request.method() === 'GET') {
		const world = worlds.find((entry) => url.pathname === `/api/v1/worlds/${entry.id}`);
		if (world) {
			await fulfillJson(route, 200, world, { etag: `"${world.version}"` });
			return true;
		}
	}
	return false;
}

async function waitForSyncDatabase(page: Page): Promise<void> {
	await page.waitForFunction(async () => {
		const databases = await indexedDB.databases();
		return databases.some((database) => database.name === 'rossete-sync');
	});
}

async function seedSyncRows(
	page: Page,
	resources: Record<string, unknown>[],
	operations: Record<string, unknown>[]
): Promise<void> {
	await page.evaluate(
		async ({ resources, operations }) => {
			const database = await new Promise<IDBDatabase>((resolve, reject) => {
				const request = indexedDB.open('rossete-sync');
				request.onsuccess = () => resolve(request.result);
				request.onerror = () =>
					reject(request.error ?? new Error('Sync database could not be opened.'));
			});
			await new Promise<void>((resolve, reject) => {
				const transaction = database.transaction(['resources', 'operations'], 'readwrite');
				const resourceStore = transaction.objectStore('resources');
				const operationStore = transaction.objectStore('operations');
				for (const row of resources) resourceStore.put(row);
				for (const row of operations) operationStore.put(row);
				transaction.oncomplete = () => resolve();
				transaction.onerror = () =>
					reject(transaction.error ?? new Error('Sync transaction failed.'));
				transaction.onabort = () =>
					reject(transaction.error ?? new Error('Sync transaction was aborted.'));
			});
			database.close();
		},
		{ resources, operations }
	);
}

test('Card edits autosave without submitting, survive a failed connection and resume after reload', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const world = makeWorld();
	let card = makeCard(world.id, { name: 'Autosave Card' });
	let connected = false;
	const patches: { name?: string; etag: string }[] = [];
	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [world])) return;
			if (request.method() === 'GET' && /\/(card-types|card-templates)$/.test(url.pathname))
				return fulfillJson(route, 200, { items: [] });
			if (url.pathname === `/api/v1/worlds/${world.id}/cards/${card.id}`) {
				if (request.method() === 'GET')
					return fulfillJson(route, 200, card, {
						etag: `"${card.version}"`,
						'x-rossete-can-update-cards': 'true'
					});
				if (request.method() === 'PATCH') {
					if (!connected) return route.abort('internetdisconnected');
					const body = request.postDataJSON() as { name?: string };
					patches.push({ ...body, etag: request.headers()['if-match'] ?? '' });
					card = { ...card, ...body, version: card.version + 1 };
					return fulfillJson(route, 200, card, { etag: `"${card.version}"` });
				}
			}
			return route.continue();
		}
	);
	const editor = `/worlds/${world.id}/cards/${card.id}/edit`;
	await page.goto(editor);
	await page.locator('#card-name').fill('Recovered automatic edit');
	await expect(page.locator('[data-testid="sync-status"]')).toHaveAttribute(
		'data-sync-state',
		'error'
	);
	await expect(page.locator('#card-name')).toHaveValue('Recovered automatic edit');
	// The atomic sync draft remains recoverable even without the older editor store.
	await page.evaluate(async () => {
		const database = await new Promise<IDBDatabase>((resolve, reject) => {
			const request = indexedDB.open('rossete-cards');
			request.onsuccess = () => resolve(request.result);
			request.onerror = () => reject(request.error ?? new Error('Draft database unavailable.'));
		});
		await new Promise<void>((resolve, reject) => {
			const transaction = database.transaction('drafts', 'readwrite');
			transaction.objectStore('drafts').clear();
			transaction.oncomplete = () => resolve();
			transaction.onerror = () => reject(transaction.error ?? new Error('Draft cleanup failed.'));
		});
		database.close();
	});
	await page.reload();
	await expect(page.locator('#card-name')).toHaveValue('Recovered automatic edit');
	connected = true;
	await page.evaluate(() => window.dispatchEvent(new Event('online')));
	await expect(page.locator('[data-testid="sync-status"]')).toHaveAttribute(
		'data-sync-state',
		'saved'
	);
	await expect(page).toHaveURL(new RegExp(`${editor}$`));
	await expect(page.locator('#card-name')).toHaveValue('Recovered automatic edit');
	expect(patches).toEqual([{ name: 'Recovered automatic edit', etag: '"1"' }]);
});

test('typing during a Card autosave preserves the active form and chains acknowledged versions', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const world = makeWorld();
	let card = makeCard(world.id, { name: 'Typing Card' });
	let releaseFirst!: () => void;
	const firstResponse = new Promise<void>((resolve) => {
		releaseFirst = resolve;
	});
	const patches: { name?: string; etag: string }[] = [];
	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [world])) return;
			if (request.method() === 'GET' && /\/(card-types|card-templates)$/.test(url.pathname))
				return fulfillJson(route, 200, { items: [] });
			if (url.pathname === `/api/v1/worlds/${world.id}/cards/${card.id}`) {
				if (request.method() === 'GET')
					return fulfillJson(route, 200, card, {
						etag: `"${card.version}"`,
						'x-rossete-can-update-cards': 'true'
					});
				if (request.method() === 'PATCH') {
					const body = request.postDataJSON() as { name?: string };
					patches.push({ ...body, etag: request.headers()['if-match'] ?? '' });
					if (patches.length === 1) await firstResponse;
					card = { ...card, ...body, version: card.version + 1 };
					return fulfillJson(route, 200, card, { etag: `"${card.version}"` });
				}
			}
			return route.continue();
		}
	);
	await page.goto(`/worlds/${world.id}/cards/${card.id}/edit`);
	await page.locator('#card-name').fill('First automatic edit');
	await expect.poll(() => patches.length).toBe(1);
	await page.locator('#card-name').fill('Latest automatic edit');
	await expect(page.locator('#card-name')).toBeFocused();
	releaseFirst();
	await expect(page.locator('[data-testid="sync-status"]')).toHaveAttribute(
		'data-sync-state',
		'saved'
	);
	await expect(page.locator('#card-name')).toHaveValue('Latest automatic edit');
	await expect(page.locator('#card-name')).toBeFocused();
	expect(patches).toEqual([
		{ name: 'First automatic edit', etag: '"1"' },
		{ name: 'Latest automatic edit', etag: '"2"' }
	]);
});

test('offline-card-style retry state stays scoped to its World and can be retried from pending changes', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldAId = '20000000-2000-4000-8000-200000000001';
	const worldBId = '20000000-2000-4000-8000-200000000002';
	const worldA = makeWorld({ id: worldAId, name: 'Sync World A' });
	const worldB = makeWorld({ id: worldBId, name: 'Sync World B' });
	const cardId = '40000000-4000-4000-8000-400000000001';
	let currentCard = makeCard(worldAId, {
		id: cardId,
		name: 'Original Name',
		version: 2
	});
	let patchAttempts = 0;
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [worldA, worldB])) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldAId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldAId}/card-types`) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldAId}/cards/${cardId}`
			) {
				return fulfillJson(route, 200, currentCard, {
					etag: `"${currentCard.version}"`,
					'x-rossete-can-update-cards': 'true'
				});
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldAId}/cards/${cardId}`
			) {
				patchAttempts += 1;
				patchBodies.push(request.postDataJSON());
				patchEtags.push(request.headers()['if-match'] ?? '');
				if (patchAttempts === 1) {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'Card service is temporarily unavailable. Try again shortly.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				const body = patchBodies.at(-1) as Record<string, unknown>;
				currentCard = makeCard(worldAId, {
					...currentCard,
					name: typeof body.name === 'string' ? body.name : currentCard.name,
					version: currentCard.version + 1
				});
				return fulfillJson(route, 200, currentCard, { etag: `"${currentCard.version}"` });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldAId}/cards`) {
				return fulfillJson(route, 200, cardPage([currentCard]));
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldAId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Original Name', level: 1 })).toBeVisible();
	await page.locator('#card-name').fill('Offline Draft');

	const unavailable = page.getByRole('alert').filter({
		hasText: 'Card service is temporarily unavailable'
	});
	await expect(unavailable).toContainText('Try again in 5 seconds.');
	await expect(page.locator('#card-name')).toHaveValue('Offline Draft');
	await expect(page.getByText(/Pending — your changes have not been saved/)).toBeVisible();
	await expect(page.locator('[data-testid="sync-status"]')).toHaveAttribute(
		'data-sync-state',
		'error'
	);
	await expect(page.locator(`a.rs-world-sync[data-sync-state="error"]`)).toBeVisible();
	expect(patchAttempts).toBe(1);

	// A different World does not show or replay World A's pending queue.
	await page.goto(`/worlds/${worldBId}/sync`);
	await expect(page.getByRole('heading', { name: 'Pending changes', level: 1 })).toBeVisible();
	await expect(page.getByText('No pending changes in this World.')).toBeVisible();
	await expect(page.getByRole('list', { name: 'Pending changes grouped by resource' })).toHaveCount(
		0
	);
	await expect(page.locator('a.rs-world-sync')).toHaveCount(0);
	expect(patchAttempts).toBe(1);

	await page.goto(`/worlds/${worldAId}/sync`);
	const group = page.getByRole('listitem').filter({ hasText: cardId });
	await expect(group).toBeVisible();
	await expect(group).toContainText('Card · ' + cardId);
	await expect(group).toContainText('1 operation');
	await expect(group).toContainText('Card service is temporarily unavailable');
	await expect(group).toContainText('dependency_unavailable');
	await group.getByRole('button', { name: 'Retry sync' }).click();

	await expect(page.getByText('No pending changes in this World.')).toBeVisible();
	await expect(
		page.getByText('Everything in this World is synchronized with the server.')
	).toBeVisible();
	await expect(page.locator('a.rs-world-sync')).toHaveCount(0);
	expect(patchAttempts).toBe(2);
	expect(patchEtags).toEqual(['"2"', '"2"']);
	expect(patchBodies).toEqual([{ name: 'Offline Draft' }, { name: 'Offline Draft' }]);
});

test('pending changes groups resources and offers explicit recovery actions', async ({
	page,
	context
}) => {
	const session = await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const worldId = '30000000-3000-4000-8000-300000000001';
	const world = makeWorld({ id: worldId, name: 'Recovery World' });
	const conflictCardId = '41111111-1111-4111-8111-111111111111';
	const serverCardId = '42222222-2222-4222-8222-222222222222';
	const localCardId = '43333333-3333-4333-8333-333333333333';
	const docId = '45555555-5555-4555-8555-555555555555';
	const latestConflictCard = makeCard(worldId, {
		id: conflictCardId,
		name: 'Remote latest',
		version: 3
	});
	const latestServerCard = makeCard(worldId, {
		id: serverCardId,
		name: 'Remote fallback',
		version: 5
	});
	const getRequests: string[] = [];
	const patchRequests: { path: string; ifMatch: string; body: unknown }[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [world])) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${conflictCardId}`
			) {
				getRequests.push(url.pathname);
				return fulfillJson(route, 200, latestConflictCard, { etag: '"3"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${serverCardId}`
			) {
				getRequests.push(url.pathname);
				return fulfillJson(route, 200, latestServerCard, { etag: '"5"' });
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${conflictCardId}`
			) {
				const body: unknown = request.postDataJSON();
				patchRequests.push({
					path: url.pathname,
					ifMatch: request.headers()['if-match'] ?? '',
					body
				});
				return fulfillJson(
					route,
					200,
					makeCard(worldId, {
						id: conflictCardId,
						name: 'Local conflict edit',
						version: 4
					}),
					{ etag: '"4"' }
				);
			}
			if (
				request.method() === 'GET' &&
				(url.pathname.endsWith(`/cards/${localCardId}`) || url.pathname.includes('/content-blocks'))
			) {
				return fulfillJson(route, 404, { code: 'not_found', message: 'Not found.' });
			}
			return route.continue();
		}
	);

	// Load the app shell once so Dexie creates the local sync schema.
	await page.goto(`/worlds/${worldId}/cards`);
	await expect(page.getByRole('heading', { name: 'Cards', level: 1 })).toBeVisible();
	await waitForSyncDatabase(page);

	const now = '2026-01-01T12:00:00.000Z';
	const keyFor = (type: string, id: string) => `${session.account.id}|${worldId}|${type}|${id}`;
	const conflictKey = keyFor('card', conflictCardId);
	const serverKey = keyFor('card', serverCardId);
	const localKey = keyFor('card', localCardId);
	const docKey = keyFor('document-node', docId);
	const baseOperation = {
		accountId: session.account.id,
		worldId,
		idempotencyKey: null,
		createdAt: now,
		nextAttemptAt: null,
		attemptCount: 1,
		autoFlush: false,
		tempResourceId: undefined
	};
	const resources = [
		{
			key: conflictKey,
			accountId: session.account.id,
			worldId,
			resourceType: 'card',
			resourceId: conflictCardId,
			localPayload: { form: { name: 'Local conflict edit' } },
			baseVersion: '"2"',
			localVersion: 1,
			serverVersion: '"2"',
			updatedAt: now,
			status: 'conflict'
		},
		{
			key: serverKey,
			accountId: session.account.id,
			worldId,
			resourceType: 'card',
			resourceId: serverCardId,
			localPayload: { form: { name: 'Server fallback draft' } },
			baseVersion: '"4"',
			localVersion: 1,
			serverVersion: '"4"',
			updatedAt: now,
			status: 'conflict'
		},
		{
			key: localKey,
			accountId: session.account.id,
			worldId,
			resourceType: 'card',
			resourceId: localCardId,
			localPayload: { form: { name: 'Blocked local draft' } },
			baseVersion: '"6"',
			localVersion: 1,
			serverVersion: '"6"',
			updatedAt: now,
			status: 'blocked'
		},
		{
			key: docKey,
			accountId: session.account.id,
			worldId,
			resourceType: 'document-node',
			resourceId: docId,
			localPayload: { name: 'New chapter' },
			baseVersion: null,
			localVersion: 1,
			serverVersion: null,
			updatedAt: now,
			status: 'local_pending'
		}
	];
	const operations = [
		{
			...baseOperation,
			operationId: '50000000-5000-4000-8000-500000000001',
			resourceKey: conflictKey,
			resourceType: 'card',
			resourceId: conflictCardId,
			sequence: 1,
			operationType: 'update',
			payload: { name: 'Local conflict edit' },
			baseVersion: '"2"',
			status: 'conflict',
			lastErrorCode: 'stale_version',
			lastErrorMessage: 'The Card was modified by another request. Reload and try again.',
			lastErrorStatus: 412
		},
		{
			...baseOperation,
			operationId: '50000000-5000-4000-8000-500000000002',
			resourceKey: serverKey,
			resourceType: 'card',
			resourceId: serverCardId,
			sequence: 1,
			operationType: 'update',
			payload: { name: 'Server fallback draft' },
			baseVersion: '"4"',
			status: 'conflict',
			lastErrorCode: 'stale_version',
			lastErrorMessage: 'The Card was modified by another request. Reload and try again.',
			lastErrorStatus: 412
		},
		{
			...baseOperation,
			operationId: '50000000-5000-4000-8000-500000000003',
			resourceKey: localKey,
			resourceType: 'card',
			resourceId: localCardId,
			sequence: 1,
			operationType: 'update',
			payload: { name: 'Blocked local draft' },
			baseVersion: '"6"',
			status: 'blocked',
			lastErrorCode: 'resource_access_denied',
			lastErrorMessage: 'You no longer have access to this Card.',
			lastErrorStatus: 403
		},
		{
			...baseOperation,
			operationId: '50000000-5000-4000-8000-500000000004',
			resourceKey: docKey,
			resourceType: 'document-node',
			resourceId: docId,
			// This is a held draft, rather than a previously submitted creation.
			attemptCount: 0,
			sequence: 1,
			operationType: 'create',
			payload: { name: 'New chapter' },
			baseVersion: null,
			status: 'queued',
			lastErrorCode: null,
			lastErrorMessage: null,
			lastErrorStatus: null
		}
	];
	await seedSyncRows(page, resources, operations);

	await page.goto(`/worlds/${worldId}/sync`);
	await expect(page.getByRole('heading', { name: 'Pending changes', level: 1 })).toBeVisible();
	await expect(
		page.getByRole('list', { name: 'Pending changes grouped by resource' })
	).toBeVisible();
	await expect(page.getByText('4 pending changes')).toBeVisible();

	const conflictGroup = page.getByRole('listitem').filter({ hasText: conflictCardId });
	const serverGroup = page.getByRole('listitem').filter({ hasText: serverCardId });
	const localGroup = page.getByRole('listitem').filter({ hasText: localCardId });
	const docGroup = page.getByRole('listitem').filter({ hasText: docId });
	await expect(conflictGroup).toContainText('Card · ' + conflictCardId);
	await expect(conflictGroup).toContainText('Conflict with a newer server version');
	await expect(serverGroup).toContainText('Conflict with a newer server version');
	await expect(localGroup).toContainText('You no longer have access to this Card.');
	await expect(docGroup).toContainText('Document · ' + docId);
	await expect(docGroup).toContainText('Saved on this device · Waiting to sync');

	// Inspect shows durable operation details without mutating server state.
	await conflictGroup.getByRole('button', { name: 'Inspect' }).click();
	await expect(conflictGroup).toContainText('1 Edit · conflict');
	await expect(conflictGroup).toContainText('Base version: "2"');
	await expect(conflictGroup.locator('pre')).toContainText('"name": "Local conflict edit"');

	// Copy draft exports the preserved local change.
	await conflictGroup.getByRole('button', { name: 'Copy draft' }).click();
	await expect(page.getByText('Local draft copied to the clipboard.')).toBeVisible();
	const clipboard = await page.evaluate(() => navigator.clipboard.readText());
	expect(clipboard).toContain('"name": "Local conflict edit"');
	expect(clipboard).toContain('"baseVersion": "\\"2\\""');

	// Apply to latest fetches the fresh ETag and submits the same local payload against it.
	await conflictGroup.getByRole('button', { name: 'Apply to latest' }).click();
	await expect(page.getByText('Re-applied your draft to the latest server version.')).toBeVisible();
	await expect(conflictGroup).toHaveCount(0);
	expect(getRequests).toContain(`/api/v1/worlds/${worldId}/cards/${conflictCardId}`);
	expect(patchRequests).toEqual([
		{
			path: `/api/v1/worlds/${worldId}/cards/${conflictCardId}`,
			ifMatch: '"3"',
			body: { name: 'Local conflict edit' }
		}
	]);

	// Use server version discards only the chosen local draft after confirmation.
	await serverGroup.getByRole('button', { name: 'Use server version' }).click();
	await expect(serverGroup.getByRole('alert')).toContainText(
		'Discard your local pending change and load the server version?'
	);
	await serverGroup.getByRole('button', { name: 'Confirm use server version' }).click();
	await expect(
		page.getByText('Loaded the server version and cleared the local pending change.')
	).toBeVisible();
	await expect(serverGroup).toHaveCount(0);
	expect(getRequests).toContain(`/api/v1/worlds/${worldId}/cards/${serverCardId}`);
	expect(patchRequests.some((entry) => entry.path.includes(serverCardId))).toBe(false);

	// Remove local draft drops a blocked draft locally without attempting a network write.
	await localGroup.getByRole('button', { name: 'Inspect' }).click();
	await localGroup.getByRole('button', { name: 'Remove local draft' }).click();
	await expect(
		localGroup.getByRole('alert').filter({ hasText: 'Remove this local draft' })
	).toContainText('Remove this local draft from this device without loading the server version?');
	await localGroup.getByRole('button', { name: 'Confirm remove local draft' }).click();
	await expect(page.getByText('Local draft removed from this device.')).toBeVisible();
	await expect(localGroup).toHaveCount(0);
	expect(patchRequests.some((entry) => entry.path.includes(localCardId))).toBe(false);

	// The pending document group is still isolated to its own resource.
	await docGroup.getByRole('button', { name: 'Inspect' }).click();
	await expect(docGroup.locator('pre')).toContainText('"name": "New chapter"');
	await docGroup.getByRole('button', { name: 'Remove local draft' }).click();
	await docGroup.getByRole('button', { name: 'Confirm remove local draft' }).click();
	await expect(docGroup).toHaveCount(0);
	await expect(page.getByText('No pending changes in this World.')).toBeVisible();
	await expect(
		page.getByText('Everything in this World is synchronized with the server.')
	).toBeVisible();
	expect(patchRequests).toHaveLength(1);
});

test('local persistence failure is shown in the UI and preserves the user draft for retry', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '40000000-4000-4000-8000-400000000001';
	const world = makeWorld({ id: worldId, name: 'Storage World' });
	const cardId = '46666666-6666-4666-8666-666666666666';
	let currentCard = makeCard(worldId, {
		id: cardId,
		name: 'Stored Card',
		version: 2
	});
	let patchAttempts = 0;
	const patchBodies: unknown[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [world])) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				return fulfillJson(route, 200, currentCard, {
					etag: `"${currentCard.version}"`,
					'x-rossete-can-update-cards': 'true'
				});
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				patchAttempts += 1;
				const body = request.postDataJSON() as { name: string };
				patchBodies.push(body);
				currentCard = makeCard(worldId, {
					...currentCard,
					name: body.name,
					version: currentCard.version + 1
				});
				return fulfillJson(route, 200, currentCard, { etag: `"${currentCard.version}"` });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Stored Card', level: 1 })).toBeVisible();
	await page.evaluate(() => {
		const state = window as unknown as {
			__syncFailWrites?: boolean;
			__originalIDBPut?: typeof IDBObjectStore.prototype.put;
		};
		state.__syncFailWrites = true;
		const original = Object.getOwnPropertyDescriptor(IDBObjectStore.prototype, 'put')!
			.value as typeof IDBObjectStore.prototype.put;
		state.__originalIDBPut = original;
		IDBObjectStore.prototype.put = function (
			this: IDBObjectStore,
			...args: Parameters<IDBObjectStore['put']>
		) {
			if (state.__syncFailWrites) {
				throw new DOMException('Local storage full', 'QuotaExceededError');
			}
			return original.apply(this, args);
		} as typeof IDBObjectStore.prototype.put;
	});

	await page.locator('#card-name').fill('Storage fail edit');
	await page.getByRole('button', { name: 'Save changes' }).click();
	const storageAlert = page
		.getByRole('alert')
		.filter({ hasText: 'Changes could not be saved on this device' })
		.first();
	await expect(storageAlert).toBeVisible();
	await expect(storageAlert).toContainText('Local storage may be full or unavailable');
	await expect(page.locator('#card-name')).toHaveValue('Storage fail edit');
	await expect(page.getByRole('button', { name: 'Save changes' })).toBeVisible();
	expect(patchAttempts).toBe(0);

	await page.evaluate(() => {
		(window as unknown as { __syncFailWrites?: boolean }).__syncFailWrites = false;
	});
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/cards/${cardId}\\?notice=updated$`));
	await expect(page.getByRole('heading', { name: 'Storage fail edit', level: 1 })).toBeVisible();
	await expect(page.getByText('Changes could not be saved on this device')).toHaveCount(0);
	expect(patchAttempts).toBe(1);
	expect(patchBodies).toEqual([{ name: 'Storage fail edit' }]);
});

test('settings autosave orders metadata and preferences against their shared World version', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '48888888-8888-4888-8888-888888888888';
	let currentWorld = makeWorld({ id: worldId, name: 'Settings autosave World' });
	let currentPreferences = {
		worldId,
		ai: { assistantEnabled: true, entityDetectionEnabled: true, autoLinkingEnabled: true },
		appearance: { colorMode: 'system', accentColor: null },
		updatedAt: '2026-01-01T00:00:00.000Z',
		version: 1
	};
	const mutations: { path: string; ifMatch: string | undefined }[] = [];
	let releaseMetadata!: () => void;
	const metadataResponse = new Promise<void>((resolve) => {
		releaseMetadata = resolve;
	});
	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockBasicWorlds(route, url, [currentWorld])) return;
			if (url.pathname === `/api/v1/worlds/${worldId}/preferences` && request.method() === 'GET') {
				return fulfillJson(
					route,
					200,
					{ ...currentPreferences, version: currentWorld.version },
					{
						etag: `"${currentWorld.version}"`,
						'x-rossete-can-update-preferences': 'true'
					}
				);
			}
			if (
				request.method() === 'PATCH' &&
				(url.pathname === `/api/v1/worlds/${worldId}` ||
					url.pathname === `/api/v1/worlds/${worldId}/preferences`)
			) {
				const ifMatch = request.headers()['if-match'];
				mutations.push({ path: url.pathname, ifMatch });
				if (ifMatch !== `"${currentWorld.version}"`) {
					return fulfillJson(route, 412, {
						code: 'stale_version',
						message: 'World version advanced.'
					});
				}
				const body = request.postDataJSON() as Partial<World> & {
					ai?: Partial<typeof currentPreferences.ai>;
					appearance?: Partial<typeof currentPreferences.appearance>;
				};
				if (url.pathname.endsWith('/preferences')) {
					currentWorld = { ...currentWorld, version: currentWorld.version + 1 };
					currentPreferences = {
						...currentPreferences,
						ai: { ...currentPreferences.ai, ...body.ai },
						appearance: { ...currentPreferences.appearance, ...body.appearance },
						version: currentWorld.version
					};
					return fulfillJson(route, 200, currentPreferences, { etag: `"${currentWorld.version}"` });
				}
				await metadataResponse;
				currentWorld = { ...currentWorld, ...body, version: currentWorld.version + 1 };
				return fulfillJson(route, 200, currentWorld, { etag: `"${currentWorld.version}"` });
			}
			return fulfillJson(route, 200, { items: [], nextCursor: null });
		}
	);
	await page.goto(`/worlds/${worldId}/settings`);
	const name = page.locator('#settings-world-name');
	const assistant = page.locator('#preferences-ai-assistant');
	await expect(name).toHaveValue('Settings autosave World');
	await expect(assistant).toBeChecked();
	await name.fill('Automatically saved settings');
	await expect.poll(() => mutations.length).toBe(1);
	await assistant.uncheck();
	await page.waitForFunction(async () => {
		const database = await new Promise<IDBDatabase>((resolve, reject) => {
			const opening = indexedDB.open('rossete-sync');
			opening.onsuccess = () => resolve(opening.result);
			opening.onerror = () => reject(opening.error ?? new Error('IndexedDB could not be opened'));
		});
		const operations = await new Promise<{ operationType: string }[]>((resolve, reject) => {
			const reading = database.transaction('operations').objectStore('operations').getAll();
			reading.onsuccess = () => resolve(reading.result);
			reading.onerror = () =>
				reject(reading.error ?? new Error('IndexedDB operations could not be read'));
		});
		database.close();
		return operations.some((operation) => operation.operationType === 'preferences-update');
	});
	releaseMetadata();
	await expect
		.poll(() => ({
			enabled: currentPreferences.ai.assistantEnabled,
			versions: mutations.map((mutation) => mutation.ifMatch)
		}))
		.toEqual({ enabled: false, versions: ['"1"', '"2"'] });
	await expect(name).toHaveValue('Automatically saved settings');
	await expect(assistant).not.toBeChecked();
	expect(mutations[0].ifMatch).toBe('"1"');
	expect(mutations[1].ifMatch).toBe('"2"');
	await page.reload();
	await expect(name).toHaveValue('Automatically saved settings');
	await expect(assistant).not.toBeChecked();
	await expect(page.getByRole('alert')).toHaveCount(0);

	// Incomplete input is durable but never becomes a replayable server mutation.
	await name.fill('');
	await expect(page.locator('#settings-world-name-error')).toHaveText('World name is required.');
	await page.waitForFunction(async () => {
		const database = await new Promise<IDBDatabase>((resolve) => {
			const opening = indexedDB.open('rossete-sync');
			opening.onsuccess = () => resolve(opening.result);
		});
		const rows = await new Promise<{ resourceType: string; localPayload: { name?: string } }[]>(
			(resolve) => {
				const reading = database.transaction('resources').objectStore('resources').getAll();
				reading.onsuccess = () => resolve(reading.result);
			}
		);
		database.close();
		return rows.some(
			(row) => row.resourceType === 'world-settings-draft' && row.localPayload?.name === ''
		);
	});
	await page.reload();
	await expect(name).toHaveValue('');
	expect(currentWorld.name).toBe('Automatically saved settings');
});
