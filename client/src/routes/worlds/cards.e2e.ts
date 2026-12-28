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
import type {
	Card,
	CardPage,
	CardPropertyDefinition,
	CardSubtype,
	CardTemplate,
	CardType
} from '#lib/api/cards.ts';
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
	const candidates = [
		path.resolve(process.cwd(), '../server/.env'),
		path.resolve(process.cwd(), 'server/.env')
	];
	const values: Record<string, string> = {};
	for (const candidate of candidates) {
		if (!fs.existsSync(candidate)) continue;
		for (const line of fs.readFileSync(candidate, 'utf8').split(/\r?\n/)) {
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
			'Playwright Cards tests need super-admin credentials from server/.env or ROSSETE_SUPERADMIN_* environment variables.'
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

function makeSubtypes(): CardSubtype[] {
	return [{ id: '22222222-2222-4222-8222-222222222222', name: 'Hero', status: 'active' }];
}

function makePropertyDefinitions(): CardPropertyDefinition[] {
	return [
		{ key: 'age', label: 'Age', kind: 'number', required: true },
		{ key: 'born', label: 'Born', kind: 'dateTime', required: false },
		{ key: 'alive', label: 'Alive', kind: 'boolean', required: false },
		{ key: 'role', label: 'Role', kind: 'option', required: false, options: ['Mage', 'Rogue'] },
		{ key: 'rival', label: 'Rival', kind: 'cardReference', required: false },
		{ key: 'bio', label: 'Bio', kind: 'text', required: false }
	];
}

function makeCardType(worldId: string, overrides: Partial<CardType> = {}): CardType {
	return {
		id: '33333333-3333-4333-8333-333333333333',
		worldId,
		name: 'Character',
		subtypes: makeSubtypes(),
		propertyDefinitions: makePropertyDefinitions(),
		status: 'active',
		version: 1,
		...overrides
	};
}

function makeCard(worldId: string, overrides: Partial<Card> = {}): Card {
	return {
		id: '44444444-4444-4444-8444-444444444444',
		worldId,
		parentDocumentId: null,
		name: 'Aria',
		aliases: ['The Ember'],
		typeId: '33333333-3333-4333-8333-333333333333',
		subtypeId: '22222222-2222-4222-8222-222222222222',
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

function cardPage(items: Card[], nextCursor: string | null = null): CardPage {
	return { items, nextCursor };
}

function isWorldsApi(url: URL): boolean {
	return url.pathname.startsWith('/api/v1/worlds');
}

async function mockWorldBasics(
	route: Route,
	url: URL,
	world: World,
	worldId: string
): Promise<boolean> {
	if (route.request().method() === 'GET' && url.pathname === '/api/v1/worlds') {
		await fulfillJson(route, 200, worldPage([world]));
		return true;
	}
	if (route.request().method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
		await fulfillJson(route, 200, world, { etag: `"${world.version}"` });
		return true;
	}
	return false;
}

test('Cards list supports loading, pagination, filters, empty, no-match, and unavailable retry', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000001';
	const world = makeWorld({ id: worldId, name: 'Card List World' });
	const type = makeCardType(worldId);
	const cardA = makeCard(worldId, {
		id: '41111111-1111-4111-8111-111111111111',
		name: 'Aria',
		aliases: ['Ember']
	});
	const cardB = makeCard(worldId, {
		id: '42222222-2222-4222-8222-222222222222',
		name: 'Bram'
	});
	const cardC = makeCard(worldId, {
		id: '43333333-3333-4333-8333-333333333333',
		name: 'Cinder'
	});
	let emptyList = false;
	let listUnavailable = true;
	let delayedFirstList = true;
	const listRequests: URL[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(
					route,
					200,
					{ items: [type] },
					{
						'x-rossete-can-create-cards': 'true',
						'x-rossete-can-manage-card-types': 'true'
					}
				);
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				listRequests.push(url);
				if (delayedFirstList) {
					delayedFirstList = false;
					await new Promise((resolve) => setTimeout(resolve, 80));
				}
				if (listUnavailable) {
					return fulfillJson(route, 503, {
						code: 'service_unavailable',
						message: 'Card service is temporarily unavailable. Try again shortly.',
						retryAfterSeconds: 5
					});
				}
				if (emptyList) return fulfillJson(route, 200, cardPage([]));
				const query = url.searchParams.get('query');
				const cursor = url.searchParams.get('cursor');
				if (query === 'missing') return fulfillJson(route, 200, cardPage([]));
				if (query === 'Aria') return fulfillJson(route, 200, cardPage([cardC]));
				if (cursor === 'cursor-2') return fulfillJson(route, 200, cardPage([cardC]));
				return fulfillJson(route, 200, cardPage([cardA, cardB], 'cursor-2'));
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards`);
	await expect(page.getByRole('heading', { name: 'Cards', level: 1 })).toBeVisible();
	await expect(page.getByText('Loading Cards…').first()).toBeVisible();

	const unavailableAlert = page.getByRole('alert').filter({
		hasText: 'Card service is temporarily unavailable'
	});
	await expect(unavailableAlert).toBeVisible();
	await expect(unavailableAlert).toContainText('Try again in 5 seconds.');
	await expect(page.getByText('Create Card').first()).toBeVisible();

	listUnavailable = false;
	await unavailableAlert.getByRole('button', { name: 'Retry' }).click();
	await expect(page.getByRole('link', { name: 'Aria' })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Bram' })).toBeVisible();
	await expect(page.getByText('Card type filter')).toBeVisible();
	await expect(page.getByText('2 Cards on this page')).toBeVisible();

	await page.getByRole('button', { name: 'Next' }).click();
	await expect(page.getByRole('link', { name: 'Cinder' })).toBeVisible();
	expect(listRequests.at(-1)?.searchParams.get('cursor')).toBe('cursor-2');
	await page.getByRole('button', { name: 'Previous' }).click();
	await expect(page.getByRole('link', { name: 'Aria' })).toBeVisible();

	await page.getByLabel('Search Cards').fill('Aria');
	await page.getByLabel('Parent document ID filter').fill('not-a-uuid');
	await page.getByRole('button', { name: 'Apply filters' }).click();
	await expect(page.getByText('Enter a valid parent document UUID.')).toBeVisible();
	expect(listRequests.at(-1)?.searchParams.get('query')).toBeNull();

	await page.getByLabel('Parent document ID filter').fill('55555555-5555-4555-8555-555555555555');
	await page.getByLabel('Card type filter').selectOption(type.id);
	await page.getByRole('button', { name: 'Apply filters' }).click();
	await expect(page.getByRole('link', { name: 'Cinder' })).toBeVisible();
	const filtered = listRequests.at(-1);
	expect(filtered?.searchParams.get('query')).toBe('Aria');
	expect(filtered?.searchParams.get('typeId')).toBe(type.id);
	expect(filtered?.searchParams.get('parentDocumentId')).toBe(
		'55555555-5555-4555-8555-555555555555'
	);
	await expect(page).toHaveURL(/query=Aria/);

	await page.getByLabel('Search Cards').fill('missing');
	await page.getByRole('button', { name: 'Apply filters' }).click();
	await expect(
		page.getByRole('heading', { name: 'No Cards match this search or filters' })
	).toBeVisible();
	await page.getByRole('button', { name: 'Apply filters' }).click();
	await expect(
		page.getByRole('heading', { name: 'No Cards match this search or filters' })
	).toBeVisible();

	emptyList = true;
	await page.getByRole('button', { name: 'Clear filters' }).first().click();
	await expect(page.getByRole('heading', { name: 'No Cards yet' })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Create Card' }).first()).toBeVisible();
});

test('create form validates, keeps and restores draft, retries with one idempotency key, and saves typed Card', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000002';
	const world = makeWorld({ id: worldId, name: 'Card Create World' });
	const type = makeCardType(worldId);
	const subtypeId = type.subtypes[0].id;
	const parentId = '55555555-5555-4555-8555-555555555555';
	const coverId = '66666666-6666-4666-8666-666666666666';
	const rivalId = '77777777-7777-4777-8777-777777777777';
	const newCardId = '48888888-8888-4888-8888-888888888888';
	const rivalCard = makeCard(worldId, { id: rivalId, name: 'Rival Name', aliases: [] });
	let createdCard: Card | null = null;
	let postAttempts = 0;
	const idempotencyKeys: string[] = [];
	const postBodies: unknown[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [type] }, { 'x-rossete-can-create-cards': 'true' });
			}
			if (request.method() === 'POST' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				postAttempts += 1;
				idempotencyKeys.push(request.headers()['idempotency-key'] ?? '');
				postBodies.push(request.postDataJSON());
				if (postAttempts === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{ field: 'name', message: 'Name is rejected by server.' },
							{ field: 'properties.unknownKey', message: 'Unknown property.' }
						]
					});
				}
				if (postAttempts === 2) {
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
				if (postAttempts === 3) {
					return route.abort('failed');
				}
				const body = postBodies[0] as Record<string, unknown>;
				createdCard = makeCard(worldId, {
					id: newCardId,
					name: typeof body.name === 'string' ? body.name : '',
					aliases: Array.isArray(body.aliases) ? (body.aliases as string[]) : [],
					typeId: type.id,
					subtypeId,
					parentDocumentId: parentId,
					coverImage: body.coverImage as Card['coverImage'],
					properties: (body.properties ?? {}) as Card['properties'],
					contentBlocks: (body.contentBlocks ?? []) as Card['contentBlocks'],
					version: 1
				});
				return fulfillJson(route, 201, createdCard, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${newCardId}`
			) {
				if (!createdCard)
					return fulfillJson(route, 404, { code: 'not_found', message: 'Not found.' });
				return fulfillJson(route, 200, createdCard, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${rivalId}`
			) {
				return fulfillJson(route, 200, rivalCard, { etag: '"1"' });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([rivalCard]), { etag: '"1"' });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/new`);
	await expect(page.getByRole('heading', { name: 'Create Card', level: 1 })).toBeVisible();
	await page.locator('#card-name').fill('Ember');
	await page.locator('#card-type').selectOption(type.id);
	await page.locator('#card-subtype').selectOption(subtypeId);
	await page.locator('#card-parent-document').fill(parentId);
	await page.locator('#card-alias-0').fill('The Ember');
	await page.getByRole('button', { name: 'Add alias' }).click();
	await page.locator('#card-alias-1').fill('Ashborn');
	await page.locator('#card-cover-media').fill(coverId);
	await page.locator('#card-cover-rotation').selectOption('90');
	await page.getByLabel('Add crop metadata').check();
	await page.locator('#card-crop-x').fill('0.1');
	await page.locator('#card-crop-y').fill('0.2');
	await page.locator('#card-crop-width').fill('0.5');
	await page.locator('#card-crop-height').fill('0.6');
	await page.locator('#card-property-0').fill('42');
	await page.locator('#card-property-1').fill('2026-01-31T14:30:00Z');
	await page.locator('#card-property-2').selectOption('true');
	await page.locator('#card-property-3').selectOption('Mage');
	await page.locator('#card-property-4').selectOption(rivalId);
	await expect(page.locator('#card-property-4 option:checked')).toHaveText('Rival Name');
	await expect(page.getByText('Selected Card: Rival Name')).toBeVisible();
	await page.locator('#card-property-5').fill('Long bio');
	// Block validation retains editor state and shows an actionable error.
	await page.getByRole('button', { name: 'Add content block' }).click();
	const blockEditor = page.getByRole('group', { name: 'Add content block' });
	await blockEditor.getByRole('button', { name: 'Add block' }).click();
	await expect(blockEditor.getByText('Text content is required.')).toBeVisible();
	await blockEditor.getByLabel('Text content').fill('A watcher of the coast.');
	await blockEditor.getByRole('button', { name: 'Add block' }).click();
	await expect(page.getByText('Block 1 · Text')).toBeVisible();

	await page.getByRole('button', { name: 'Add content block' }).click();
	const referenceEditor = page.getByRole('group', { name: 'Add content block' });
	await referenceEditor.getByLabel('Block type').selectOption('cardReference');
	await referenceEditor.getByLabel('Referenced Card ID').fill(rivalId);
	await referenceEditor.getByRole('button', { name: 'Add block' }).click();
	await expect(page.getByText('Block 2 · Card reference')).toBeVisible();

	await page.getByRole('button', { name: 'Create Card' }).click();
	await expect(page.locator('#card-name-error')).toHaveText('Name is rejected by server.');
	await expect(page.getByRole('alert')).toContainText('properties.unknownKey: Unknown property.');
	await expect(page.locator('#card-name')).toHaveValue('Ember');
	expect(postAttempts).toBe(1);

	await page.getByRole('button', { name: 'Create Card' }).click();
	const unavailable = page.getByRole('alert').filter({
		hasText: 'Card service is temporarily unavailable'
	});
	await expect(unavailable).toContainText('Try again in 5 seconds.');
	await expect(
		page.getByText('Pending — this Card has not been saved to the server.')
	).toBeVisible();
	await expect(page.locator('#card-name')).toHaveValue('Ember');
	await expect(page.getByRole('button', { name: 'Retry create' })).toBeVisible();

	await page.getByRole('button', { name: 'Retry create' }).click();
	await expect(page.getByRole('alert')).toContainText(
		'Unable to reach the Card service. Check your connection and try again.'
	);
	await expect(page.locator('#card-name')).toHaveValue('Ember');
	await expect(page.locator('#card-cover-media')).toHaveValue(coverId);
	expect(postAttempts).toBe(3);

	// A reload restores the draft, pending marker, and the stable idempotency key.
	await page.reload();
	await expect(page.getByRole('heading', { name: 'Create Card', level: 1 })).toBeVisible();
	await expect(page.getByText(/Draft restored from this browser/)).toBeVisible();
	await expect(page.locator('#card-name')).toHaveValue('Ember');
	await expect(page.locator('#card-alias-1')).toHaveValue('Ashborn');
	await expect(page.locator('#card-property-4')).toHaveValue(rivalId);
	await expect(page.locator('#card-property-4 option:checked')).toHaveText('Rival Name');
	await expect(page.locator('#card-property-5')).toHaveValue('Long bio');
	await expect(page.getByText('Block 2 · Card reference')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Retry create' })).toBeVisible();

	await page.getByRole('button', { name: 'Retry create' }).click();
	await expect(page).toHaveURL(
		new RegExp(`/worlds/${worldId}/cards/${newCardId}\\?notice=created$`)
	);
	await expect(page.getByRole('heading', { name: 'Ember', level: 1 })).toBeVisible();
	await expect(page.getByRole('status').filter({ hasText: 'Card created.' })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Rival Name' }).first()).toBeVisible();

	expect(postAttempts).toBe(4);
	expect(idempotencyKeys.every((key) => key.length > 0)).toBe(true);
	expect(new Set(idempotencyKeys).size).toBe(1);
	const firstBody = postBodies[0] as Record<string, unknown>;
	expect(firstBody).toMatchObject({
		name: 'Ember',
		aliases: ['The Ember', 'Ashborn'],
		typeId: type.id,
		subtypeId,
		parentDocumentId: parentId,
		coverImage: {
			mediaId: coverId,
			rotation: 90,
			crop: { x: 0.1, y: 0.2, width: 0.5, height: 0.6 }
		},
		properties: {
			age: 42,
			born: '2026-01-31T14:30:00Z',
			alive: true,
			role: 'Mage',
			rival: { cardId: rivalId },
			bio: 'Long bio'
		}
	});
	const blocks = firstBody.contentBlocks as { type: string; data: Record<string, unknown> }[];
	expect(blocks).toHaveLength(2);
	expect(blocks[0]).toMatchObject({ type: 'text', data: { text: 'A watcher of the coast.' } });
	expect(blocks[1]).toMatchObject({ type: 'cardReference', data: { cardId: rivalId } });
});

test('Card detail resolves references and delete confirms tombstone, survives failures, reloads stale version, and soft deletes', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000003';
	const world = makeWorld({ id: worldId, name: 'Card Detail World' });
	const type = makeCardType(worldId);
	const cardId = '49999999-9999-4999-8999-999999999999';
	const activeRefId = '7aaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
	const deletedRefId = '7bbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
	const forbiddenRefId = '7ccccccc-cccc-4ccc-8ccc-cccccccccccc';
	const coverId = '8ddddddd-dddd-4ddd-8ddd-dddddddddddd';
	const baseCard = makeCard(worldId, {
		id: cardId,
		name: 'Aria',
		aliases: ['The Ember', 'Ashborn'],
		coverImage: {
			mediaId: coverId,
			rotation: 270,
			crop: { x: 0.1, y: 0.2, width: 0.5, height: 0.6 }
		},
		properties: { rival: { cardId: activeRefId }, restricted: { cardId: forbiddenRefId } },
		contentBlocks: [
			{ id: 'c1111111-1111-4111-8111-111111111111', type: 'text', data: { text: 'Watch.' } },
			{
				id: 'c2222222-2222-4222-8222-222222222222',
				type: 'cardReference',
				data: { cardId: deletedRefId }
			}
		],
		version: 2
	});
	const latestCard = makeCard(worldId, { ...baseCard, version: 3 });
	let serveLatest = false;
	let deleteAttempts = 0;
	const deleteEtags: string[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [type] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${activeRefId}`
			) {
				return fulfillJson(
					route,
					200,
					makeCard(worldId, { id: activeRefId, name: 'Rival Active', aliases: [] })
				);
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${deletedRefId}`
			) {
				return fulfillJson(route, 404, {
					code: 'not_found',
					message: 'Card is deleted or unavailable.'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${forbiddenRefId}`
			) {
				return fulfillJson(route, 403, {
					code: 'forbidden',
					message: 'Card access is restricted.'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				const current = serveLatest ? latestCard : baseCard;
				return fulfillJson(route, 200, current, {
					etag: `"${current.version}"`,
					'x-rossete-can-update-cards': 'true',
					'x-rossete-can-delete-cards': 'true'
				});
			}
			if (
				request.method() === 'DELETE' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				deleteAttempts += 1;
				deleteEtags.push(request.headers()['if-match'] ?? '');
				if (deleteAttempts === 1) {
					return fulfillJson(route, 503, {
						code: 'service_unavailable',
						message: 'Card service is temporarily unavailable. Try again shortly.'
					});
				}
				if (deleteAttempts === 2) {
					serveLatest = true;
					return fulfillJson(route, 412, {
						code: 'precondition_failed',
						message: 'The Card was modified by another request. Reload and try again.'
					});
				}
				return route.fulfill({ status: 204 });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([]));
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/${cardId}`);
	await expect(page.getByRole('heading', { name: 'Aria', level: 1 })).toBeVisible();
	await expect(page.getByText(coverId)).toBeVisible();
	await expect(page.getByText('270°')).toBeVisible();
	await expect(page.getByText('x 0.1, y 0.2, 0.5 × 0.6')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Rival Active' })).toBeVisible();
	await expect(page.getByText('Unavailable Card reference (permission restricted)')).toBeVisible();
	await expect(page.getByText('Unavailable or deleted Card reference').first()).toBeVisible();

	await page.getByRole('button', { name: 'Delete Card' }).click();
	const dialog = page.getByRole('dialog', { name: 'Delete Card' });
	await expect(dialog).toBeVisible();
	await expect(dialog).toContainText('marks it deleted');
	await expect(dialog).toContainText('tombstone');
	await expect(dialog).toContainText('No cascading deletion occurs.');

	await dialog.getByRole('button', { name: 'Delete Card' }).click();
	await expect(dialog.getByRole('alert')).toContainText('Card is still shown below');
	await expect(page.getByRole('heading', { name: 'Aria', level: 1 })).toBeVisible();
	expect(deleteAttempts).toBe(1);

	await dialog.getByRole('button', { name: 'Delete Card' }).click();
	await expect(dialog.getByRole('alert')).toContainText('Reload the latest Card');
	await expect(dialog.getByRole('button', { name: 'Delete Card' })).toHaveCount(0);
	await expect(page.getByRole('heading', { name: 'Aria', level: 1 })).toBeVisible();
	expect(deleteAttempts).toBe(2);
	expect(deleteEtags).toEqual(['"2"', '"2"']);

	await dialog.getByRole('button', { name: 'Reload latest' }).click();
	await expect(dialog).toBeHidden();
	await expect(page.getByRole('heading', { name: 'Aria', level: 1 })).toBeVisible();
	await page.getByRole('button', { name: 'Delete Card' }).click();
	const freshDialog = page.getByRole('dialog', { name: 'Delete Card' });
	await freshDialog.getByRole('button', { name: 'Delete Card' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/cards\\?notice=deleted$`));
	await expect(
		page.getByRole('status').filter({ hasText: 'Card deleted. It is hidden from normal lists' })
	).toBeVisible();
	await expect(page.getByRole('heading', { name: 'No Cards yet' })).toBeVisible();
	expect(deleteAttempts).toBe(3);
	expect(deleteEtags[2]).toBe('"3"');
});

test('edit sends merge patch with ETag, preserves and restores draft across errors, copies draft, reloads latest, and saves', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const worldId = '10000000-1000-4000-8000-100000000004';
	const world = makeWorld({ id: worldId, name: 'Card Edit World' });
	const type = makeCardType(worldId, {
		propertyDefinitions: [
			{ key: 'bio', label: 'Bio', kind: 'text', required: false },
			{ key: 'level', label: 'Level', kind: 'number', required: false }
		]
	});
	const cardId = '4aaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
	const blockId = 'c3333333-3333-4333-8333-333333333333';
	const baseCard = makeCard(worldId, {
		id: cardId,
		name: 'Old Name',
		aliases: ['Old Alias'],
		typeId: type.id,
		subtypeId: null,
		properties: { bio: 'Original bio', level: 1 },
		contentBlocks: [{ id: blockId, type: 'text', data: { text: 'Existing block' } }],
		version: 2
	});
	const latestCard = makeCard(worldId, {
		...baseCard,
		name: 'Server Latest',
		aliases: ['Server Alias'],
		properties: { bio: 'Server bio', level: 9 },
		version: 3
	});
	let currentCard = baseCard;
	let serveLatest = false;
	let patchAttempts = 0;
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];
	const patchHeaders: Record<string, string>[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [type] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				if (serveLatest) {
					currentCard = latestCard;
					serveLatest = false;
				}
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
				patchBodies.push(request.postDataJSON());
				patchEtags.push(request.headers()['if-match'] ?? '');
				patchHeaders.push(request.headers());
				if (patchAttempts === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{ field: 'name', message: 'Server rejected this name.' },
							{ field: 'properties.unknown', message: 'Unmapped property error.' }
						]
					});
				}
				if (patchAttempts === 2) {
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
				if (patchAttempts === 3 || patchAttempts === 4) {
					serveLatest = true;
					return fulfillJson(route, 412, {
						code: 'precondition_failed',
						message: 'The Card was modified by another request. Reload and try again.'
					});
				}
				const body = patchBodies.at(-1) as Record<string, unknown>;
				currentCard = makeCard(worldId, {
					...currentCard,
					name: typeof body.name === 'string' ? body.name : currentCard.name,
					properties: (body.properties ?? currentCard.properties) as Card['properties'],
					version: 4
				});
				return fulfillJson(route, 200, currentCard, { etag: '"4"' });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Old Name', level: 1 })).toBeVisible();
	await expect(page.getByText('Content blocks are read-only here')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Add content block' })).toHaveCount(0);
	await expect(page.getByText('Block 1')).toBeVisible();

	await page.locator('#card-name').fill('New Name');
	await page.locator('#card-alias-0').fill('New Alias');
	await page.locator('#card-property-0').fill('New bio');
	await page.locator('#card-property-1').fill('5');

	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.locator('#card-name-error')).toHaveText('Server rejected this name.');
	await expect(page.getByRole('alert')).toContainText(
		'properties.unknown: Unmapped property error.'
	);
	await expect(page.locator('#card-name')).toHaveValue('New Name');
	expect(patchAttempts).toBe(1);
	expect(patchBodies[0]).toEqual({
		name: 'New Name',
		aliases: ['New Alias'],
		properties: { bio: 'New bio', level: 5 }
	});
	expect(patchEtags[0]).toBe('"2"');
	expect(patchHeaders[0]['content-type']).toContain('application/merge-patch+json');

	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(
		page.getByRole('alert').filter({ hasText: 'Card service is temporarily unavailable' })
	).toContainText('Try again in 5 seconds.');
	await expect(page.getByText(/Pending — your changes have not been saved/)).toBeVisible();
	await expect(page.locator('#card-name')).toHaveValue('New Name');
	expect(patchAttempts).toBe(2);

	// Reload restores the full local draft and the captured base ETag.
	await page.reload();
	await expect(page.getByText(/Draft restored from this browser/)).toBeVisible();
	await expect(page.locator('#card-name')).toHaveValue('New Name');
	await expect(page.locator('#card-alias-0')).toHaveValue('New Alias');
	await expect(page.locator('#card-property-0')).toHaveValue('New bio');
	await expect(page.locator('#card-property-1')).toHaveValue('5');
	await expect(page.getByRole('button', { name: 'Retry save' })).toBeVisible();

	await page.getByRole('button', { name: 'Retry save' }).click();
	const conflictAlert = page.getByRole('alert').filter({
		hasText: 'The Card was modified by another request'
	});
	await expect(conflictAlert).toBeVisible();
	await expect(conflictAlert).toContainText('Your entire local draft is still in the form.');
	await expect(page.locator('#card-name')).toHaveValue('New Name');
	expect(patchAttempts).toBe(3);
	expect(patchEtags[2]).toBe('"2"');

	await conflictAlert.getByRole('button', { name: 'Copy Card draft' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'Card draft copied' })).toBeVisible();
	const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
	expect(clipboardText).toContain('"name": "New Name"');
	expect(clipboardText).toContain('"bio": "New bio"');
	expect(clipboardText).toContain('"baseEtag": "\\"2\\""');

	await conflictAlert.getByRole('button', { name: 'Keep my draft' }).click();
	await expect(conflictAlert).toBeHidden();
	await expect(page.locator('#card-name')).toHaveValue('New Name');

	await page.getByRole('button', { name: 'Retry save' }).click();
	await expect(conflictAlert).toBeVisible();
	expect(patchAttempts).toBe(4);
	expect(patchEtags[3]).toBe('"2"');

	await conflictAlert.getByRole('button', { name: 'Reload latest' }).click();
	await expect(
		page.getByRole('status').filter({ hasText: 'Loaded the latest server version' })
	).toBeVisible();
	await expect(page.locator('#card-name')).toHaveValue('Server Latest');
	await expect(page.locator('#card-alias-0')).toHaveValue('Server Alias');
	await expect(page.locator('#card-property-0')).toHaveValue('Server bio');
	await expect(page.locator('#card-property-1')).toHaveValue('9');

	await page.locator('#card-name').fill('Saved Name');
	await page.locator('#card-property-1').fill('10');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/cards/${cardId}\\?notice=updated$`));
	await expect(page.getByRole('heading', { name: 'Saved Name', level: 1 })).toBeVisible();
	await expect(page.getByRole('status').filter({ hasText: 'Card changes saved.' })).toBeVisible();
	expect(patchAttempts).toBe(5);
	expect(patchEtags[4]).toBe('"3"');
	expect(patchBodies[4]).toEqual({
		name: 'Saved Name',
		properties: { bio: 'Server bio', level: 10 }
	});
});

test('Card type management validates, preserves drafts, edits subtype IDs, archives, and reactivates types and subtypes', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const worldId = '10000000-1000-4000-8000-100000000005';
	const world = makeWorld({ id: worldId, name: 'Card Type World' });
	const subtypeId = '21111111-1111-4111-8111-111111111111';
	const typeId = '31111111-1111-4111-8111-111111111111';
	let types: CardType[] = [];
	let postAttempts = 0;
	let patchAttempts = 0;
	let deleteAttempts = 0;
	const postBodies: unknown[] = [];
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];
	const deleteEtags: string[] = [];

	function currentType(): CardType {
		return types.find((entry) => entry.id === typeId) ?? types[0];
	}

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(
					route,
					200,
					{ items: types },
					{ 'x-rossete-can-manage-card-types': 'true' }
				);
			}
			if (request.method() === 'POST' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				postAttempts += 1;
				const body = request.postDataJSON() as Record<string, unknown>;
				postBodies.push(body);
				if (postAttempts === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{ field: 'subtypes[0].name', message: 'Subtype name rejected.' },
							{ field: 'propertyDefinitions[0].key', message: 'Key rejected.' },
							{ field: 'propertyDefinitions[0].options[0]', message: 'Option rejected.' },
							{ field: 'unexpected', message: 'Unmapped type error.' }
						]
					});
				}
				if (postAttempts === 2) {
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
				const created: CardType = {
					id: typeId,
					worldId,
					name: typeof body.name === 'string' ? body.name : '',
					subtypes: [{ id: subtypeId, name: 'Guild', status: 'active' }],
					propertyDefinitions: [
						{
							key: 'tier',
							label: 'Tier',
							kind: 'option',
							required: false,
							options: ['Gold', 'Silver']
						}
					],
					status: 'active',
					version: 1
				};
				types = [created];
				return fulfillJson(route, 201, created, {
					etag: '"1"',
					'x-rossete-can-manage-card-types': 'true'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-types/${typeId}`
			) {
				const current = types.find((entry) => entry.id === typeId);
				if (!current) return fulfillJson(route, 404, { code: 'not_found', message: 'Not found.' });
				return fulfillJson(route, 200, current, {
					etag: `"${current.version}"`,
					'x-rossete-can-manage-card-types': 'true'
				});
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-types/${typeId}`
			) {
				patchAttempts += 1;
				patchBodies.push(request.postDataJSON());
				patchEtags.push(request.headers()['if-match'] ?? '');
				if (patchAttempts === 1) {
					return fulfillJson(route, 412, {
						code: 'precondition_failed',
						message: 'The Card type was modified by another request. Reload and try again.'
					});
				}
				const current = currentType();
				const body = patchBodies.at(-1) as Record<string, unknown>;
				let nextSubtypes = current.subtypes;
				if (Array.isArray(body.subtypes)) {
					const requested = body.subtypes as Array<{ id?: string; name: string }>;
					const byId = new Map(current.subtypes.map((entry) => [entry.id, entry]));
					const listedIds = new Set(requested.map((entry) => entry.id).filter(Boolean));
					nextSubtypes = [
						...requested.map((entry) => {
							const existing = entry.id ? byId.get(entry.id) : undefined;
							if (existing) return { ...existing, name: entry.name, status: 'active' as const };
							return {
								id: subtypeId,
								name: entry.name,
								status: 'active' as const
							};
						}),
						...current.subtypes
							.filter((entry) => !listedIds.has(entry.id))
							.map((entry) => ({ ...entry, status: 'archived' as const }))
					];
				}
				const updated: CardType = {
					...current,
					name: typeof body.name === 'string' ? body.name : current.name,
					status: body.status === 'active' ? 'active' : current.status,
					subtypes: nextSubtypes,
					propertyDefinitions: Array.isArray(body.propertyDefinitions)
						? (body.propertyDefinitions as CardPropertyDefinition[])
						: current.propertyDefinitions,
					version: current.version + 1
				};
				types = [updated];
				return fulfillJson(route, 200, updated, {
					etag: `"${updated.version}"`,
					'x-rossete-can-manage-card-types': 'true'
				});
			}
			if (
				request.method() === 'DELETE' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-types/${typeId}`
			) {
				deleteAttempts += 1;
				deleteEtags.push(request.headers()['if-match'] ?? '');
				const current = currentType();
				const archived: CardType = {
					...current,
					status: 'archived',
					version: current.version + 1
				};
				types = [archived];
				return route.fulfill({ status: 204 });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/types`);
	await expect(page.getByRole('heading', { name: 'Card types', level: 1 })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'No Card types yet' })).toBeVisible();

	await page.getByRole('button', { name: 'Create Card type' }).click();
	await expect(page.getByRole('heading', { name: 'Create Card type' })).toBeVisible();
	const typePanel = page.locator('section[aria-labelledby="card-type-form-heading"]');
	const typeForm = typePanel.locator('form');
	await typeForm.locator('#card-type-name').fill('Faction');
	await typeForm.getByRole('button', { name: 'Add subtype' }).click();
	await typeForm.locator('#subtype-name-0').fill('Guild');
	await typeForm.getByRole('button', { name: 'Add property' }).click();
	await typeForm.locator('#property-key-0').fill('tier');
	await typeForm.locator('#property-label-0').fill('Tier');
	await typeForm.locator('#property-kind-0').selectOption('option');
	await typeForm.locator('#property-options-0').fill('Gold\nSilver');

	await typeForm.getByRole('button', { name: 'Create Card type' }).click();
	await expect(typeForm.getByText('Subtype name rejected.')).toBeVisible();
	await expect(typeForm.getByText('Key rejected.')).toBeVisible();
	await expect(typeForm.getByText('Option rejected.')).toBeVisible();
	await expect(typePanel.getByRole('alert')).toContainText('unexpected: Unmapped type error.');
	await expect(typeForm.locator('#card-type-name')).toHaveValue('Faction');
	expect(postAttempts).toBe(1);

	await typeForm.getByRole('button', { name: 'Create Card type' }).click();
	await expect(
		typePanel.getByRole('alert').filter({ hasText: 'Card service is temporarily unavailable' })
	).toContainText('Try again in 5 seconds.');
	await expect(
		typePanel.getByText('Pending — this Card type draft has not been saved')
	).toBeVisible();
	await expect(typeForm.locator('#card-type-name')).toHaveValue('Faction');
	expect(postAttempts).toBe(2);

	await typeForm.getByRole('button', { name: 'Retry create' }).click();
	await expect(
		page.getByRole('status').filter({ hasText: 'Card type "Faction" created.' })
	).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Faction', level: 3 })).toBeVisible();
	await expect(page.getByText('Gold, Silver')).toBeVisible();
	await expect(typeForm).toHaveCount(0);
	expect(postAttempts).toBe(3);
	expect(postBodies[0]).toEqual({
		name: 'Faction',
		subtypes: [{ name: 'Guild' }],
		propertyDefinitions: [
			{
				key: 'tier',
				label: 'Tier',
				kind: 'option',
				required: false,
				options: ['Gold', 'Silver']
			}
		]
	});

	await page.getByRole('button', { name: 'Edit Faction' }).click();
	await expect(page.getByRole('heading', { name: 'Edit Faction' })).toBeVisible();
	const editPanel = page.locator('section[aria-labelledby="card-type-form-heading"]');
	const editForm = editPanel.locator('form');
	await expect(editForm.locator('#subtype-name-0')).toHaveValue('Guild');
	await editForm.locator('#card-type-name').fill('Faction Updated');
	await editForm.locator('#subtype-name-0').fill('Guild Updated');
	await editForm.getByRole('button', { name: 'Add property' }).click();
	await editForm.locator('#property-key-1').fill('founded');
	await editForm.locator('#property-label-1').fill('Founded');

	await editForm.getByRole('button', { name: 'Save Card type' }).click();
	const typeConflict = editPanel.getByRole('alert').filter({
		hasText: 'The Card type was modified by another request'
	});
	await expect(typeConflict).toBeVisible();
	await expect(editForm.locator('#card-type-name')).toHaveValue('Faction Updated');
	expect(patchAttempts).toBe(1);
	expect(patchEtags[0]).toBe('"1"');

	await typeConflict.getByRole('button', { name: 'Copy type draft' }).click();
	await expect(
		editPanel.getByRole('status').filter({ hasText: 'Card type draft copied' })
	).toBeVisible();
	const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
	expect(clipboardText).toContain('"name": "Faction Updated"');
	expect(clipboardText).toContain(subtypeId);
	await typeConflict.getByRole('button', { name: 'Keep my draft' }).click();

	await editForm.getByRole('button', { name: 'Save Card type' }).click();
	await expect(
		page.getByRole('status').filter({ hasText: 'Card type "Faction Updated" updated.' })
	).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Faction Updated', level: 3 })).toBeVisible();
	expect(patchAttempts).toBe(2);
	expect(patchEtags[1]).toBe('"1"');
	expect(patchBodies[1]).toMatchObject({
		name: 'Faction Updated',
		subtypes: [{ id: subtypeId, name: 'Guild Updated' }]
	});
	const secondPatch = patchBodies[1] as { propertyDefinitions: CardPropertyDefinition[] };
	expect(secondPatch.propertyDefinitions).toHaveLength(2);
	expect(secondPatch.propertyDefinitions[0]).toMatchObject({
		key: 'tier',
		options: ['Gold', 'Silver']
	});
	expect(secondPatch.propertyDefinitions[1]).toMatchObject({
		key: 'founded',
		label: 'Founded',
		kind: 'text'
	});

	// Archiving succeeds even when existing Cards reference the type.
	await page.getByRole('button', { name: 'Archive Faction Updated' }).click();
	const archiveDialog = page.getByRole('dialog', { name: 'Archive Card type' });
	await expect(archiveDialog).toBeVisible();
	await expect(archiveDialog).toContainText('Existing Cards that use this type stay readable');
	await expect(archiveDialog).toContainText('reactivate it later from Archived Card types');
	await archiveDialog.getByRole('button', { name: 'Archive Card type' }).click();
	await expect(archiveDialog).toBeHidden();
	await expect(
		page.getByRole('status').filter({ hasText: 'Card type "Faction Updated" archived.' })
	).toBeVisible();
	expect(deleteAttempts).toBe(1);
	expect(deleteEtags[0]).toBe('"2"');
	await expect(page.getByRole('heading', { name: 'No active Card types' })).toBeVisible();
	await expect(
		page.getByRole('region', { name: 'Archived Card types' }).getByRole('heading', {
			name: 'Faction Updated',
			level: 3
		})
	).toBeVisible();

	// Reactivating the type preserves subtype state.
	await page.getByRole('button', { name: 'Reactivate Faction Updated' }).click();
	await expect(
		page.getByRole('status').filter({ hasText: 'Card type "Faction Updated" reactivated.' })
	).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Faction Updated', level: 3 })).toBeVisible();
	await expect(page.getByRole('region', { name: 'Archived Card types' })).toHaveCount(0);
	expect(patchBodies[2]).toEqual({ status: 'active' });
	expect(patchEtags[2]).toBe('"3"');

	// Archiving a subtype requires confirmation and retains its ID for reactivation.
	await page.getByRole('button', { name: 'Archive subtype Guild Updated' }).click();
	const subtypeDialog = page.getByRole('dialog', { name: 'Archive subtype' });
	await expect(subtypeDialog).toBeVisible();
	await expect(subtypeDialog).toContainText('Existing Cards that use this subtype');
	await expect(subtypeDialog).toContainText('reactivate the subtype by ID');
	await subtypeDialog.getByRole('button', { name: 'Archive subtype' }).click();
	await expect(subtypeDialog).toBeHidden();
	await expect(
		page.getByRole('status').filter({ hasText: 'Subtype "Guild Updated" archived.' })
	).toBeVisible();
	expect(patchBodies[3]).toEqual({ subtypes: [] });
	await expect(page.getByText('Guild Updated (archived)')).toBeVisible();

	await page.getByRole('button', { name: 'Reactivate subtype Guild Updated' }).click();
	await expect(
		page.getByRole('status').filter({
			hasText: 'Subtype "Guild Updated" reactivated and is available'
		})
	).toBeVisible();
	expect(patchBodies[4]).toEqual({ subtypes: [{ id: subtypeId, name: 'Guild Updated' }] });
	await expect(page.getByRole('button', { name: 'Archive subtype Guild Updated' })).toBeVisible();
});

test('archived Card types and subtypes stay renderable and retain their classification on unrelated edits', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000007';
	const world = makeWorld({ id: worldId, name: 'Archived Card World' });
	const archivedSubtypeId = '2aaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
	const activeSubtypeId = '2bbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
	const type = makeCardType(worldId, {
		name: 'Character',
		status: 'archived',
		subtypes: [
			{ id: archivedSubtypeId, name: 'Legend', status: 'archived' },
			{ id: activeSubtypeId, name: 'Mentor', status: 'active' }
		],
		propertyDefinitions: [{ key: 'bio', label: 'Bio', kind: 'text', required: false }],
		version: 3
	});
	const cardId = '4bbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
	const baseCard = makeCard(worldId, {
		id: cardId,
		name: 'Archived Hero',
		aliases: [],
		typeId: type.id,
		subtypeId: archivedSubtypeId,
		properties: { bio: 'Old bio' },
		version: 2
	});
	let currentCard = baseCard;
	let typeFetches = 0;
	let patchAttempts = 0;
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				// Default list contains only active definitions; the archived type is fetched by ID.
				return fulfillJson(route, 200, { items: [] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-types/${type.id}`
			) {
				typeFetches += 1;
				return fulfillJson(route, 200, type, { etag: '"3"' });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([currentCard]));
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
				const body = request.postDataJSON() as Record<string, unknown>;
				patchBodies.push(body);
				patchEtags.push(request.headers()['if-match'] ?? '');
				currentCard = {
					...currentCard,
					name: typeof body.name === 'string' ? body.name : currentCard.name,
					version: currentCard.version + 1
				};
				return fulfillJson(route, 200, currentCard, { etag: `"${currentCard.version}"` });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards`);
	await expect(page.getByRole('link', { name: 'Archived Hero' })).toBeVisible();
	await expect(page.getByText('Character (archived)', { exact: true }).first()).toBeVisible();
	await expect(page.getByText('Legend (archived)', { exact: true }).first()).toBeVisible();
	await expect(page.getByLabel('Card type filter').locator('option')).toHaveCount(1);
	expect(typeFetches).toBeGreaterThan(0);

	await page.goto(`/worlds/${worldId}/cards/${cardId}`);
	await expect(page.getByRole('heading', { name: 'Archived Hero', level: 1 })).toBeVisible();
	await expect(page.getByText('Character (archived)', { exact: true }).first()).toBeVisible();
	await expect(page.getByText('Legend (archived)', { exact: true }).first()).toBeVisible();
	await expect(page.getByText('Old bio')).toBeVisible();

	await page.goto(`/worlds/${worldId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Archived Hero', level: 1 })).toBeVisible();
	await expect(page.locator('#card-type')).toHaveValue(type.id);
	await expect(page.locator('#card-type option:checked')).toHaveText('Character (archived)');
	await expect(page.locator('#card-type option:checked')).toBeDisabled();
	await expect(page.locator('#card-subtype')).toBeDisabled();
	await expect(page.locator('#card-subtype option:checked')).toHaveText('Legend (archived)');
	await expect(
		page.getByText('The subtype cannot change while this Card retains an archived type.')
	).toBeVisible();

	await page.locator('#card-name').fill('Renamed Archived Hero');
	await page.locator('#card-property-0').fill('Updated bio');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/cards/${cardId}\\?notice=updated$`));
	await expect(
		page.getByRole('heading', { name: 'Renamed Archived Hero', level: 1 })
	).toBeVisible();
	await expect(page.getByText('Character (archived)', { exact: true }).first()).toBeVisible();
	expect(patchAttempts).toBe(1);
	expect(patchEtags[0]).toBe('"2"');
	expect(patchBodies[0]).toEqual({
		name: 'Renamed Archived Hero',
		properties: { bio: 'Updated bio' }
	});
});

test('permissions hide mutation controls, detail 404 is safe, and capability fallbacks are explicit', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000006';
	const world = makeWorld({ id: worldId, name: 'Card Permission World' });
	const type = makeCardType(worldId, { propertyDefinitions: [] });
	const card = makeCard(worldId, { typeId: type.id, aliases: [] });
	const missingId = '4fffffff-ffff-4fff-8fff-ffffffffffff';

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(
					route,
					200,
					{ items: [type] },
					{
						'x-rossete-can-create-cards': 'false',
						'x-rossete-can-update-cards': 'false',
						'x-rossete-can-delete-cards': 'false',
						'x-rossete-can-manage-card-types': 'false'
					}
				);
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([card]), {
					'x-rossete-can-create-cards': 'false'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${card.id}`
			) {
				return fulfillJson(route, 200, card, {
					etag: '"1"',
					'x-rossete-can-update-cards': 'false',
					'x-rossete-can-delete-cards': 'false'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${missingId}`
			) {
				return fulfillJson(route, 404, {
					code: 'not_found',
					message: 'The requested Card was not found or is not visible to you.'
				});
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards`);
	await expect(page.getByRole('link', { name: 'Card type' })).toHaveCount(0);
	await expect(page.getByRole('link', { name: 'Create Card' })).toHaveCount(0);
	await expect(
		page.getByText(
			'You can view Cards in this World, but you do not have permission to create or change them.'
		)
	).toBeVisible();
	await expect(page.getByRole('link', { name: 'Aria' })).toBeVisible();

	await page.goto(`/worlds/${worldId}/cards/${card.id}`);
	await expect(page.getByRole('heading', { name: 'Aria', level: 1 })).toBeVisible();
	await expect(page.getByRole('link', { name: 'Edit Card' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Delete Card' })).toHaveCount(0);
	await expect(
		page.getByText('You can view this Card but do not have permission to edit or delete it.')
	).toBeVisible();

	await page.goto(`/worlds/${worldId}/cards/${missingId}`);
	const notFound = page.getByRole('alert').filter({ hasText: 'Card not found' });
	await expect(notFound).toBeVisible();
	await expect(notFound).toContainText(
		'The Card may have been deleted, moved, or may not exist in this World.'
	);
	await expect(page.getByRole('link', { name: 'Back to Cards' }).first()).toBeVisible();
	await expect(page.getByText('Aria')).toHaveCount(0);

	await page.goto(`/worlds/${worldId}/cards/types`);
	await expect(page.getByRole('heading', { name: 'Character', level: 3 })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Create Card type' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Edit Character' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Archive Character' })).toHaveCount(0);
	await expect(
		page.getByText(
			'You can view active Card types, but only World owners or administrators with Card-type management permission can create, edit, archive, or reactivate them.'
		)
	).toBeVisible();
});

test('Card reference picker presents visible same-World Cards, retries list failures, stores only cardId, and resolves canonical names', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000008';
	const world = makeWorld({ id: worldId, name: 'Card Reference Picker World' });
	const type = makeCardType(worldId, {
		propertyDefinitions: [{ key: 'rival', label: 'Rival', kind: 'cardReference', required: false }]
	});
	const heroAId = '7a000001-0000-4000-8000-000000000001';
	const heroBId = '7a000002-0000-4000-8000-000000000002';
	const newCardId = '7b000001-0000-4000-8000-000000000001';
	const heroA = makeCard(worldId, {
		id: heroAId,
		name: 'Visible Hero',
		aliases: [],
		subtypeId: null,
		properties: {}
	});
	const heroB = makeCard(worldId, {
		id: heroBId,
		name: 'Visible Ally',
		aliases: [],
		subtypeId: null,
		properties: {}
	});
	let listAttempts = 0;
	let excludeAllyFromList = false;
	let createdCard: Card | null = null;
	const postBodies: Record<string, unknown>[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [type] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				listAttempts += 1;
				if (listAttempts === 1) {
					return fulfillJson(route, 503, {
						code: 'service_unavailable',
						message: 'Card list is temporarily unavailable.'
					});
				}
				return fulfillJson(route, 200, cardPage(excludeAllyFromList ? [heroA] : [heroA, heroB]));
			}
			if (request.method() === 'POST' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				const postBody = request.postDataJSON() as Record<string, unknown>;
				postBodies.push(postBody);
				createdCard = makeCard(worldId, {
					id: newCardId,
					name: typeof postBody.name === 'string' ? postBody.name : 'Picker Tester',
					aliases: [],
					typeId: type.id,
					subtypeId: null,
					properties: (postBody.properties ?? {}) as Card['properties'],
					contentBlocks: [],
					version: 1
				});
				return fulfillJson(route, 201, createdCard, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${newCardId}`
			) {
				if (!createdCard) {
					return fulfillJson(route, 404, { code: 'not_found', message: 'Card not found.' });
				}
				return fulfillJson(route, 200, createdCard, {
					etag: `"${createdCard.version}"`,
					'x-rossete-can-update-cards': 'true'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${heroAId}`
			) {
				return fulfillJson(route, 200, heroA, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${heroBId}`
			) {
				return fulfillJson(route, 200, heroB, { etag: '"1"' });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/new`);
	await page.locator('#card-name').fill('Picker Tester');
	await page.locator('#card-type').selectOption(type.id);

	const listAlert = page.getByRole('alert').filter({
		hasText: 'Unable to load visible same-World Cards.'
	});
	await expect(listAlert).toContainText('Card list is temporarily unavailable.');
	await expect(page.locator('#card-property-0')).toHaveValue('');
	expect(listAttempts).toBe(1);

	await listAlert.getByRole('button', { name: 'Retry Card list' }).click();
	await page.locator('#card-property-0').selectOption(heroBId);
	await expect(page.locator('#card-property-0 option')).toHaveCount(3);
	const optionLabels = (await page.locator('#card-property-0 option').allTextContents()).map(
		(label) => label.trim()
	);
	expect(optionLabels).toEqual(['Not set', 'Visible Hero', 'Visible Ally']);
	await expect(page.locator('#card-property-0 option:checked')).toHaveText('Visible Ally');
	await expect(page.getByText('Selected Card: Visible Ally')).toBeVisible();

	await page.getByRole('button', { name: 'Create Card' }).click();
	await expect(page).toHaveURL(
		new RegExp(`/worlds/${worldId}/cards/${newCardId}\\?notice=created$`)
	);
	expect(postBodies).toHaveLength(1);
	expect(postBodies[0]?.properties).toEqual({ rival: { cardId: heroBId } });
	await expect(page.getByRole('link', { name: 'Visible Ally' })).toBeVisible();

	excludeAllyFromList = true;
	await page.goto(`/worlds/${worldId}/cards/${newCardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Picker Tester', level: 1 })).toBeVisible();
	await expect(page.locator('#card-property-0')).toHaveValue(heroBId);
	await expect(page.locator('#card-property-0 option:checked')).toHaveText('Visible Ally');
	await expect(page.getByText('Selected Card: Visible Ally')).toBeVisible();
});

test('Unavailable Card references stay safe and clearing removes only that property', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000009';
	const world = makeWorld({ id: worldId, name: 'Unavailable Reference World' });
	const type = makeCardType(worldId, {
		propertyDefinitions: [
			{ key: 'rival', label: 'Rival', kind: 'cardReference', required: false },
			{ key: 'bio', label: 'Bio', kind: 'text', required: false }
		]
	});
	const cardId = '7b000002-0000-4000-8000-000000000002';
	const hiddenRefId = '7a000005-0000-4000-8000-000000000005';
	let currentCard = makeCard(worldId, {
		id: cardId,
		name: 'Secret Keeper',
		aliases: [],
		typeId: type.id,
		subtypeId: null,
		properties: { rival: { cardId: hiddenRefId }, bio: 'Keep me' },
		version: 2
	});
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(route, 200, { items: [] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [type] });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				return fulfillJson(route, 200, cardPage([]));
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${hiddenRefId}`
			) {
				return fulfillJson(route, 403, {
					code: 'forbidden',
					message: 'Restricted target name must not leak.'
				});
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				return fulfillJson(route, 200, currentCard, {
					etag: `"${currentCard.version}"`,
					'x-rossete-can-update-cards': 'true',
					'x-rossete-can-delete-cards': 'true'
				});
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${cardId}`
			) {
				const body = request.postDataJSON() as Record<string, unknown>;
				patchBodies.push(body);
				patchEtags.push(request.headers()['if-match'] ?? '');
				currentCard = {
					...currentCard,
					properties: (body.properties ?? currentCard.properties) as Card['properties'],
					version: currentCard.version + 1
				};
				return fulfillJson(route, 200, currentCard, { etag: `"${currentCard.version}"` });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit Secret Keeper', level: 1 })).toBeVisible();
	await expect(page.locator('#card-property-0')).toHaveValue(hiddenRefId);
	await expect(page.locator('#card-property-0 option:checked')).toHaveText(
		'Unavailable Card reference (permission restricted)'
	);
	await expect(
		page.getByText(
			'Current reference is unavailable (permission restricted). Choose another Card or Not set.'
		)
	).toBeVisible();
	await expect(page.getByText('Restricted target name must not leak.')).toHaveCount(0);
	await expect(page.locator('#card-property-0')).not.toContainText('Secret Hidden Target');

	await page.locator('#card-property-0').selectOption('');
	await expect(page.locator('#card-property-0 option:checked')).toHaveText('Not set');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/cards/${cardId}\\?notice=updated$`));
	expect(patchBodies[0]).toEqual({ properties: { bio: 'Keep me' } });
	expect(patchEtags[0]).toBe('"2"');
});

test('Card template management supports type-scoped create, edit conflict recovery, view, duplicate, archive, and reactivate', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const worldId = '10000000-1000-4000-8000-100000000010';
	const world = makeWorld({ id: worldId, name: 'Template Types World' });
	const heroId = '22222222-2222-4222-8222-222222222221';
	const mentorId = '22222222-2222-4222-8222-222222222222';
	const charTypeId = '33333333-3333-4333-8333-333333333331';
	const speciesTypeId = '33333333-3333-4333-8333-333333333332';
	const investigatorId = '55555555-5555-4555-8555-555555555551';
	const retiredId = '55555555-5555-4555-8555-555555555552';
	const blockId = '66666666-6666-4666-8666-666666666661';
	const charType = makeCardType(worldId, {
		id: charTypeId,
		name: 'Character',
		version: 2,
		subtypes: [
			{ id: heroId, name: 'Hero', status: 'active' },
			{ id: mentorId, name: 'Mentor', status: 'active' }
		],
		propertyDefinitions: [
			{ key: 'bio', label: 'Bio', kind: 'text', required: false },
			{ key: 'age', label: 'Age', kind: 'number', required: false }
		]
	});
	const speciesType = makeCardType(worldId, {
		id: speciesTypeId,
		name: 'Species',
		subtypes: [],
		propertyDefinitions: [],
		version: 1
	});
	const makeTemplate = (overrides: Partial<CardTemplate>): CardTemplate => ({
		id: investigatorId,
		worldId,
		name: 'Investigator',
		typeId: charTypeId,
		subtypeId: heroId,
		propertyValues: { bio: 'Observant' },
		contentBlocks: [{ id: blockId, type: 'text', data: { text: 'Old template block' } }],
		status: 'active',
		createdAt: '2026-01-01T12:00:00.000Z',
		updatedAt: '2026-01-02T12:00:00.000Z',
		version: 1,
		...overrides
	});
	let templates: CardTemplate[] = [
		makeTemplate({}),
		makeTemplate({
			id: retiredId,
			name: 'Retired',
			subtypeId: null,
			propertyValues: {},
			contentBlocks: [],
			status: 'archived',
			version: 2
		})
	];
	let createdSeq = 0;
	let investigatorPatchAttempts = 0;
	const postBodies: unknown[] = [];
	const patchBodies: unknown[] = [];
	const patchEtags: string[] = [];
	const deleteEtags: string[] = [];
	const templatePathPrefix = `/api/v1/worlds/${worldId}/card-templates/`;

	function templateIdFrom(url: URL): string {
		return url.pathname.slice(templatePathPrefix.length);
	}

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(
					route,
					200,
					{ items: [charType, speciesType] },
					{ 'x-rossete-can-manage-card-types': 'true' }
				);
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				return fulfillJson(
					route,
					200,
					{ items: templates },
					{ 'x-rossete-can-manage-card-types': 'true' }
				);
			}
			if (
				request.method() === 'POST' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				const body = request.postDataJSON() as Record<string, unknown>;
				postBodies.push(body);
				createdSeq += 1;
				const created = makeTemplate({
					id: `50000000-0000-4000-8000-00000000000${createdSeq}`,
					name: typeof body.name === 'string' ? body.name : '',
					typeId: typeof body.typeId === 'string' ? body.typeId : '',
					subtypeId: typeof body.subtypeId === 'string' ? body.subtypeId : null,
					propertyValues: (body.propertyValues ?? {}) as CardTemplate['propertyValues'],
					contentBlocks: (body.contentBlocks ?? []) as CardTemplate['contentBlocks'],
					status: 'active',
					version: 1
				});
				templates = [...templates, created];
				return fulfillJson(route, 201, created, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname.startsWith(templatePathPrefix) &&
				!url.pathname.endsWith('/apply')
			) {
				const template = templates.find((entry) => entry.id === templateIdFrom(url));
				if (!template) {
					return fulfillJson(route, 404, { code: 'not_found', message: 'Template not found.' });
				}
				return fulfillJson(route, 200, template, { etag: `"${template.version}"` });
			}
			if (request.method() === 'PATCH' && url.pathname.startsWith(templatePathPrefix)) {
				const id = templateIdFrom(url);
				const body = request.postDataJSON() as Record<string, unknown>;
				patchBodies.push(body);
				patchEtags.push(request.headers()['if-match'] ?? '');
				if (id === investigatorId && investigatorPatchAttempts === 0) {
					investigatorPatchAttempts += 1;
					return fulfillJson(route, 412, {
						code: 'precondition_failed',
						message: 'The Card template changed since it was loaded.'
					});
				}
				const current = templates.find((entry) => entry.id === id);
				if (!current) {
					return fulfillJson(route, 404, { code: 'not_found', message: 'Template not found.' });
				}
				const updated: CardTemplate = {
					...current,
					name: typeof body.name === 'string' ? body.name : current.name,
					subtypeId:
						body.subtypeId === null || typeof body.subtypeId === 'string'
							? body.subtypeId
							: current.subtypeId,
					propertyValues:
						body.propertyValues && typeof body.propertyValues === 'object'
							? (body.propertyValues as CardTemplate['propertyValues'])
							: current.propertyValues,
					contentBlocks: Array.isArray(body.contentBlocks)
						? (body.contentBlocks as CardTemplate['contentBlocks'])
						: current.contentBlocks,
					status:
						body.status === 'active'
							? 'active'
							: body.status === 'archived'
								? 'archived'
								: current.status,
					updatedAt: '2026-01-03T12:00:00.000Z',
					version: current.version + 1
				};
				templates = templates.map((entry) => (entry.id === id ? updated : entry));
				return fulfillJson(route, 200, updated, { etag: `"${updated.version}"` });
			}
			if (request.method() === 'DELETE' && url.pathname.startsWith(templatePathPrefix)) {
				const id = templateIdFrom(url);
				deleteEtags.push(request.headers()['if-match'] ?? '');
				const current = templates.find((entry) => entry.id === id);
				if (current) {
					const archived: CardTemplate = {
						...current,
						status: 'archived',
						updatedAt: '2026-01-04T12:00:00.000Z',
						version: current.version + 1
					};
					templates = templates.map((entry) => (entry.id === id ? archived : entry));
				}
				await route.fulfill({ status: 204, body: '' });
				return;
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/types`);
	await expect(page.getByRole('heading', { name: 'Character', level: 3 })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Species', level: 3 })).toBeVisible();
	const charBlock = page.locator('[aria-label="Templates for Character"]');
	const speciesBlock = page.locator('[aria-label="Templates for Species"]');
	await expect(charBlock.getByText('Investigator')).toBeVisible();
	await expect(
		speciesBlock.getByText('Species has no starter subtypes or templates yet.')
	).toBeVisible();

	await charBlock.getByRole('button', { name: 'Create a new template for Character' }).click();
	await expect(page.getByRole('heading', { name: 'Create Card template' })).toBeVisible();
	await page.locator('#card-template-name').fill('Archivist');
	await page.locator('#card-template-subtype').selectOption(heroId);
	await page.locator('#template-property-0').fill('Keeper of records');
	await page.locator('#template-property-1').fill('32');
	await page.getByRole('button', { name: 'Add content block' }).click();
	const blockEditor = page.getByRole('group', { name: 'Add content block' });
	await blockEditor.getByLabel('Text content').fill('Template block');
	await blockEditor.getByRole('button', { name: 'Add block' }).click();
	await page.getByRole('button', { name: 'Create Card template' }).click();
	await expect(page.getByText('Card template "Archivist" created for Character.')).toBeVisible();
	expect(postBodies).toHaveLength(1);
	expect(postBodies[0]).toMatchObject({
		name: 'Archivist',
		typeId: charTypeId,
		subtypeId: heroId,
		propertyValues: { bio: 'Keeper of records', age: 32 }
	});
	const createdBlocks = (postBodies[0] as { contentBlocks: unknown[] }).contentBlocks;
	expect(createdBlocks).toHaveLength(1);
	expect(createdBlocks[0]).toMatchObject({ type: 'text', data: { text: 'Template block' } });
	await expect(charBlock.getByText('Archivist')).toBeVisible();

	await charBlock.getByRole('button', { name: 'View template Archivist' }).click();
	const viewDialog = page.getByRole('dialog');
	await expect(viewDialog.getByText('Keeper of records')).toBeVisible();
	await expect(viewDialog.getByText('Template block')).toBeVisible();
	await viewDialog.getByRole('button', { name: 'Close', exact: true }).last().click();

	await charBlock.getByRole('button', { name: 'Edit template Investigator' }).click();
	await expect(page.getByRole('heading', { name: 'Edit Investigator' })).toBeVisible();
	await page.locator('#template-property-0').fill('Observant lead');
	await page.getByRole('button', { name: 'Save Card template' }).click();
	await expect(page.getByText(/Conflict:/)).toBeVisible();
	await expect(page.locator('#template-property-0')).toHaveValue('Observant lead');
	await page.getByRole('button', { name: 'Keep my draft' }).click();
	await expect(page.getByText(/Conflict:/)).toHaveCount(0);
	await page.getByRole('button', { name: 'Save Card template' }).click();
	await expect(page.getByText('Card template "Investigator" updated.')).toBeVisible();
	expect(patchBodies[0]).toEqual({ propertyValues: { bio: 'Observant lead' } });
	expect(patchEtags[0]).toBe('"1"');
	expect(patchEtags[1]).toBe('"1"');

	await charBlock.getByRole('button', { name: 'Duplicate template Investigator' }).click();
	await expect(page.getByRole('heading', { name: 'Create Card template' })).toBeVisible();
	await expect(page.locator('#card-template-name')).toHaveValue('Investigator (copy)');
	await page.getByRole('button', { name: 'Create Card template' }).click();
	await expect(
		page.getByText('Card template "Investigator (copy)" created for Character.')
	).toBeVisible();
	expect(postBodies).toHaveLength(2);
	expect(postBodies[1]).toMatchObject({
		name: 'Investigator (copy)',
		typeId: charTypeId,
		subtypeId: heroId,
		propertyValues: { bio: 'Observant lead' }
	});

	await charBlock
		.getByRole('button', { name: 'Archive template Investigator', exact: true })
		.click();
	const archiveDialog = page.getByRole('dialog');
	await expect(archiveDialog.getByRole('heading', { name: 'Archive Card template' })).toBeVisible();
	await archiveDialog.getByRole('button', { name: 'Archive template' }).click();
	await expect(page.getByText(/Card template "Investigator" archived/)).toBeVisible();
	expect(deleteEtags[0]).toBe('"2"');

	const archivedSection = page.locator(
		'section[aria-labelledby="archived-card-templates-heading"]'
	);
	await expect(
		archivedSection.getByRole('heading', { name: 'Investigator', level: 3 })
	).toBeVisible();
	await archivedSection.getByRole('button', { name: 'Reactivate template Retired' }).click();
	await expect(page.getByText(/Card template "Retired" reactivated/)).toBeVisible();
	expect(patchBodies.at(-1)).toEqual({ status: 'active' });
	expect(patchEtags.at(-1)).toBe('"2"');
	await expect(archivedSection.getByRole('heading', { name: 'Retired', level: 3 })).toHaveCount(0);
});

test('Card creation template chooser loads independently, retries apply, initializes draft, and keeps subtype edits', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '10000000-1000-4000-8000-100000000011';
	const world = makeWorld({ id: worldId, name: 'Template Create World' });
	const heroId = '22222222-2222-4222-8222-222222222231';
	const mentorId = '22222222-2222-4222-8222-222222222232';
	const charTypeId = '33333333-3333-4333-8333-333333333341';
	const speciesTypeId = '33333333-3333-4333-8333-333333333342';
	const investigatorId = '55555555-5555-4555-8555-555555555561';
	const floraId = '55555555-5555-4555-8555-555555555562';
	const archivedId = '55555555-5555-4555-8555-555555555563';
	const blockId = '66666666-6666-4666-8666-666666666671';
	const newCardId = '48888888-8888-4888-8888-888888888891';
	const charType = makeCardType(worldId, {
		id: charTypeId,
		name: 'Character',
		subtypes: [
			{ id: heroId, name: 'Hero', status: 'active' },
			{ id: mentorId, name: 'Mentor', status: 'active' }
		],
		propertyDefinitions: [
			{ key: 'bio', label: 'Bio', kind: 'text', required: false },
			{ key: 'age', label: 'Age', kind: 'number', required: false }
		]
	});
	const speciesType = makeCardType(worldId, {
		id: speciesTypeId,
		name: 'Species',
		subtypes: [],
		propertyDefinitions: []
	});
	const investigatorTemplate: CardTemplate = {
		id: investigatorId,
		worldId,
		name: 'Investigator',
		typeId: charTypeId,
		subtypeId: heroId,
		propertyValues: { bio: 'Observant', age: 31 },
		contentBlocks: [{ id: blockId, type: 'text', data: { text: 'Template block' } }],
		status: 'active',
		createdAt: '2026-01-01T12:00:00.000Z',
		updatedAt: '2026-01-02T12:00:00.000Z',
		version: 1
	};
	const speciesTemplate: CardTemplate = {
		...investigatorTemplate,
		id: floraId,
		name: 'Flora',
		typeId: speciesTypeId,
		subtypeId: null,
		propertyValues: {},
		contentBlocks: []
	};
	const archivedTemplate: CardTemplate = {
		...investigatorTemplate,
		id: archivedId,
		name: 'Retired Investigator',
		status: 'archived',
		version: 2
	};
	let templateListAttempts = 0;
	let applyAttempts = 0;
	let createdCard: Card | null = null;
	const postBodies: Record<string, unknown>[] = [];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/card-types`) {
				return fulfillJson(route, 200, { items: [charType, speciesType] });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates`
			) {
				templateListAttempts += 1;
				if (templateListAttempts === 1) {
					return fulfillJson(route, 503, {
						code: 'service_unavailable',
						message: 'Template list is temporarily unavailable.'
					});
				}
				return fulfillJson(route, 200, {
					items: [investigatorTemplate, speciesTemplate, archivedTemplate]
				});
			}
			if (
				request.method() === 'POST' &&
				url.pathname === `/api/v1/worlds/${worldId}/card-templates/${investigatorId}/apply`
			) {
				applyAttempts += 1;
				if (applyAttempts === 1) {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'Template apply is temporarily unavailable.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				return fulfillJson(
					route,
					200,
					{
						templateId: investigatorId,
						templateVersion: 1,
						typeId: charTypeId,
						subtypeId: heroId,
						properties: { bio: 'Observant', age: 31 },
						contentBlocks: [{ id: blockId, type: 'text', data: { text: 'Template block' } }]
					},
					{ etag: '"1"' }
				);
			}
			if (request.method() === 'POST' && url.pathname === `/api/v1/worlds/${worldId}/cards`) {
				const body = request.postDataJSON() as Record<string, unknown>;
				postBodies.push(body);
				createdCard = makeCard(worldId, {
					id: newCardId,
					name: typeof body.name === 'string' ? body.name : 'Aria Draft',
					aliases: [],
					typeId: charTypeId,
					subtypeId: typeof body.subtypeId === 'string' ? body.subtypeId : null,
					properties: (body.properties ?? {}) as Card['properties'],
					contentBlocks: (body.contentBlocks ?? []) as Card['contentBlocks'],
					version: 1
				});
				return fulfillJson(route, 201, createdCard, { etag: '"1"' });
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `/api/v1/worlds/${worldId}/cards/${newCardId}`
			) {
				if (!createdCard) {
					return fulfillJson(route, 404, { code: 'not_found', message: 'Card not found.' });
				}
				return fulfillJson(route, 200, createdCard, { etag: '"1"' });
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/cards/new`);
	await expect(page.getByRole('heading', { name: 'Create Card', level: 1 })).toBeVisible();
	const templateAlert = page.getByRole('alert').filter({
		hasText: 'Unable to load Card templates.'
	});
	await expect(templateAlert).toContainText('Template list is temporarily unavailable.');
	expect(templateListAttempts).toBe(1);

	await page.locator('#card-name').fill('Aria Draft');
	await page.locator('#card-type').selectOption(charTypeId);
	await templateAlert.getByRole('button', { name: 'Retry template list' }).click();
	await expect(templateAlert).toHaveCount(0);

	const chooser = page.locator('#card-template-chooser');
	await expect(chooser.locator('option')).toHaveText(['Blank', 'Investigator — Character / Hero']);
	await page.locator('#card-template-search').fill('no such template');
	await expect(page.getByText('No templates match this search.')).toBeVisible();
	await page.locator('#card-template-search').fill('invest');
	await expect(chooser.locator('option')).toHaveCount(2);

	await chooser.selectOption(investigatorId);
	const applyAlert = page.getByRole('alert').filter({
		hasText: 'Template could not be applied.'
	});
	await expect(applyAlert).toContainText('Template apply is temporarily unavailable.');
	await expect(applyAlert).toContainText('Your Card draft is unchanged.');
	await expect(page.locator('#card-name')).toHaveValue('Aria Draft');
	await expect(page.locator('#card-type')).toHaveValue(charTypeId);
	await expect(page.locator('#card-subtype')).toHaveValue('');
	await expect(page.locator('#card-property-0')).toHaveValue('');
	expect(postBodies).toHaveLength(0);

	await applyAlert.getByRole('button', { name: 'Retry apply' }).click();
	await expect(page.getByText('Template "Investigator" applied to this Card draft.')).toBeVisible();
	await expect(page.locator('#card-type')).toHaveValue(charTypeId);
	await expect(page.locator('#card-subtype')).toHaveValue(heroId);
	await expect(page.locator('#card-property-0')).toHaveValue('Observant');
	await expect(page.locator('#card-property-1')).toHaveValue('31');
	await expect(page.getByText('Template block')).toBeVisible();
	expect(postBodies).toHaveLength(0);

	await page.locator('#card-subtype').selectOption(mentorId);
	await page.locator('#card-property-0').fill('Edited bio');
	await page.getByRole('button', { name: 'Create Card', exact: true }).click();
	await expect(page).toHaveURL(
		new RegExp(`/worlds/${worldId}/cards/${newCardId}\\?notice=created$`)
	);
	await expect(page.getByRole('heading', { name: 'Aria Draft', level: 1 })).toBeVisible();
	expect(postBodies).toHaveLength(1);
	expect(postBodies[0]).toMatchObject({
		name: 'Aria Draft',
		typeId: charTypeId,
		subtypeId: mentorId,
		properties: { bio: 'Edited bio', age: 31 }
	});
	const submittedBlocks = postBodies[0].contentBlocks as {
		type: string;
		data: Record<string, unknown>;
	}[];
	expect(submittedBlocks).toHaveLength(1);
	expect(submittedBlocks[0]).toMatchObject({ type: 'text', data: { text: 'Template block' } });
});
