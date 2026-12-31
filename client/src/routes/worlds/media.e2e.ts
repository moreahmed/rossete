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
import type { MediaAsset, MediaUsage } from '#lib/api/media.ts';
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
			'Playwright Media tests need super-admin credentials from server/.env or ROSSETE_SUPERADMIN_* environment variables.'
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

function makeMediaAsset(worldId: string, overrides: Partial<MediaAsset> = {}): MediaAsset {
	return {
		id: '66666666-6666-4666-8666-666666666666',
		worldId,
		name: 'Harbor Map',
		tags: [],
		kind: 'image',
		mimeType: 'image/png',
		byteSize: 68,
		width: 1,
		height: 1,
		originalFilename: 'harbor-map.png',
		status: 'active',
		usageCount: 0,
		createdBy: '99999999-9999-4999-8999-999999999999',
		updatedBy: '99999999-9999-4999-8999-999999999999',
		createdAt: '2026-01-01T12:00:00.000Z',
		updatedAt: '2026-01-02T12:00:00.000Z',
		deletedAt: null,
		version: 1,
		...overrides
	};
}

const TINY_PNG = Buffer.from(
	'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
	'base64'
);

async function fulfillMediaContent(route: Route): Promise<void> {
	await route.fulfill({
		status: 200,
		headers: { 'content-type': 'image/png', etag: '"content-1"' },
		body: TINY_PNG
	});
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

test('Media gallery navigates from World Info, loads pages, filters, validates uploads, retries with the same idempotency key, and uploads dropped files', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '20000000-2000-4000-8000-200000000001';
	const world = makeWorld({ id: worldId, name: 'Media Gallery World' });
	const harborAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666801',
		name: 'Harbor Map',
		tags: ['map'],
		width: 1200,
		height: 800,
		byteSize: 4096,
		usageCount: 1
	});
	const sketchAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666802',
		name: 'Field Sketch',
		tags: ['sketch'],
		width: 640,
		height: 480,
		byteSize: 2048,
		originalFilename: 'field-sketch.png'
	});
	const ridgeAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666803',
		name: 'Ridge Panorama',
		tags: ['map', 'sketch'],
		width: 2048,
		height: 1024,
		byteSize: 8192,
		originalFilename: 'ridge.png'
	});
	const uploadedAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666804',
		name: 'Uploaded Token',
		width: 1,
		height: 1,
		byteSize: TINY_PNG.length,
		originalFilename: 'uploaded.png'
	});
	const droppedAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666805',
		name: 'Dropped Token',
		width: 1,
		height: 1,
		byteSize: TINY_PNG.length,
		originalFilename: 'dropped.png'
	});
	const mediaBase = `/api/v1/worlds/${worldId}/media`;
	const activeAssets = [harborAsset, sketchAsset, ridgeAsset];
	const listRequests: string[] = [];
	const uploadKeys: string[] = [];
	let uploadedAvailable = false;
	let droppedAvailable = false;
	let uploadAttempts = 0;
	let listFailuresRemaining = 1;
	let paginate = true;
	let holdInitialList = true;
	let releaseInitialList = () => {};
	const initialListGate = new Promise<void>((resolve) => {
		releaseInitialList = resolve;
	});

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/media-tags`) {
				return fulfillJson(route, 200, {
					items: [
						{ tag: 'map', count: 2 },
						{ tag: 'sketch', count: 2 }
					]
				});
			}
			if (request.method() === 'GET' && url.pathname === mediaBase) {
				listRequests.push(`${url.pathname}${url.search}`);
				const hasFilters =
					url.searchParams.has('query') ||
					url.searchParams.has('tag') ||
					url.searchParams.has('usage');
				if (holdInitialList && !url.searchParams.has('cursor') && !hasFilters) {
					holdInitialList = false;
					await initialListGate;
					if (listFailuresRemaining > 0) {
						listFailuresRemaining -= 1;
						return fulfillJson(route, 503, {
							code: 'service_unavailable',
							message: 'Media service is temporarily unavailable.'
						});
					}
				}
				const available = [
					...activeAssets,
					...(uploadedAvailable ? [uploadedAsset] : []),
					...(droppedAvailable ? [droppedAsset] : [])
				];
				const query = (url.searchParams.get('query') ?? '').trim().toLowerCase();
				const tags = url.searchParams.getAll('tag');
				const usage = url.searchParams.get('usage');
				let items = available.filter((asset) => !query || asset.name.toLowerCase().includes(query));
				if (tags.length > 0) {
					items = items.filter((asset) => tags.every((tag) => asset.tags.includes(tag)));
				}
				if (usage === 'used') items = items.filter((asset) => asset.usageCount > 0);
				if (usage === 'unused') items = items.filter((asset) => asset.usageCount === 0);
				let nextCursor: string | null = null;
				if (paginate && !hasFilters && items.length > 2) {
					const cursor = url.searchParams.get('cursor');
					if (!cursor) {
						items = items.slice(0, 2);
						nextCursor = 'page-2';
					} else if (cursor === 'page-2') {
						items = items.slice(2);
					}
				}
				return fulfillJson(
					route,
					200,
					{ items, nextCursor },
					{ 'x-rossete-can-manage-media': 'true' }
				);
			}
			if (request.method() === 'POST' && url.pathname === mediaBase) {
				uploadAttempts += 1;
				uploadKeys.push(request.headers()['idempotency-key'] ?? '');
				if (uploadAttempts === 1) {
					return fulfillJson(route, 503, {
						code: 'service_unavailable',
						message: 'Media upload is temporarily unavailable.'
					});
				}
				if (uploadAttempts === 2) {
					uploadedAvailable = true;
					return fulfillJson(route, 201, uploadedAsset, { etag: '"1"' });
				}
				droppedAvailable = true;
				return fulfillJson(route, 201, droppedAsset, { etag: '"1"' });
			}
			if (request.method() === 'GET' && url.pathname.startsWith(`${mediaBase}/`)) {
				const rest = url.pathname.slice(mediaBase.length + 1);
				if (rest.endsWith('/content')) {
					return fulfillMediaContent(route);
				}
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}`);
	await expect(page.getByRole('heading', { name: world.name, level: 1 })).toBeVisible();
	await page.getByRole('link', { name: 'Media gallery' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/media$`));
	await expect(page.getByRole('heading', { name: 'Media gallery', level: 1 })).toBeVisible();
	await expect(page.getByRole('status').filter({ hasText: 'Loading media gallery' })).toBeVisible();
	releaseInitialList();
	await expect(
		page.getByRole('alert').filter({ hasText: 'Media service is temporarily unavailable.' })
	).toBeVisible();
	await page.getByRole('button', { name: 'Retry', exact: true }).click();
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Field Sketch/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Ridge Panorama/ })).toHaveCount(0);

	await page.getByRole('button', { name: 'Load more images' }).click();
	await expect(page.getByRole('button', { name: /Ridge Panorama/ })).toBeVisible();
	expect(listRequests.some((entry) => entry.includes('cursor=page-2'))).toBe(true);
	paginate = false;

	await page.locator('#media-search').fill('Field');
	await page.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page.getByRole('button', { name: /Field Sketch/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toHaveCount(0);

	await page.locator('#media-search').fill('zzz');
	await page.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'No images match your filters' })).toBeVisible();
	await page.getByRole('button', { name: 'Clear filters' }).last().click();
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toBeVisible();

	await page.getByRole('button', { name: /^map\b/ }).click();
	await expect(page.getByRole('button', { name: /Ridge Panorama/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Field Sketch/ })).toHaveCount(0);
	expect(listRequests.some((entry) => entry.includes('tag=map'))).toBe(true);
	await page.getByRole('button', { name: 'Clear filters' }).first().click();

	await page.locator('#media-usage-filter').selectOption('used');
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Field Sketch/ })).toHaveCount(0);
	expect(listRequests.some((entry) => entry.includes('usage=used'))).toBe(true);
	await page.locator('#media-usage-filter').selectOption('');
	await expect(page.getByRole('button', { name: /Field Sketch/ })).toBeVisible();

	await page.locator('#media-gallery-upload').setInputFiles({
		name: 'uploaded.png',
		mimeType: 'image/png',
		buffer: TINY_PNG
	});
	await page.getByRole('button', { name: 'Upload images', exact: true }).click();
	await expect(
		page.getByRole('alert').filter({ hasText: 'Media upload is temporarily unavailable.' })
	).toBeVisible();
	await expect(page.getByText('uploaded.png')).toBeVisible();
	await page.getByRole('button', { name: 'Upload images', exact: true }).click();
	await expect(page.getByText('Uploaded "Uploaded Token".')).toBeVisible();
	await expect(page.getByRole('button', { name: /Uploaded Token/ })).toBeVisible();
	expect(uploadKeys).toHaveLength(2);
	expect(uploadKeys[0]).toBeTruthy();
	expect(uploadKeys[0]).toBe(uploadKeys[1]);

	const dataTransfer = await page.evaluateHandle(() => {
		const dt = new DataTransfer();
		dt.items.add(new File([new Uint8Array([1, 2, 3])], 'dropped.png', { type: 'image/png' }));
		return dt;
	});
	await page
		.getByRole('group', { name: 'Upload media images' })
		.dispatchEvent('drop', { dataTransfer });
	await expect(page.getByText('dropped.png')).toBeVisible();
	await page.getByRole('button', { name: 'Upload images', exact: true }).click();
	await expect(page.getByText('Uploaded "Dropped Token".')).toBeVisible();
	await expect(page.getByRole('button', { name: /Dropped Token/ })).toBeVisible();
	expect(uploadKeys).toHaveLength(3);
	expect(uploadKeys[2]).toBeTruthy();
	expect(uploadKeys[2]).not.toBe(uploadKeys[0]);

	await page.locator('#media-gallery-upload').setInputFiles({
		name: 'vector.svg',
		mimeType: 'image/svg+xml',
		buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"></svg>')
	});
	await expect(
		page.getByRole('alert').filter({ hasText: 'Unsupported image type.' })
	).toBeVisible();

	const largeTransfer = await page.evaluateHandle(() => {
		const dt = new DataTransfer();
		dt.items.add(
			new File([new Uint8Array(20 * 1024 * 1024 + 1)], 'huge.png', { type: 'image/png' })
		);
		return dt;
	});
	await page
		.getByRole('group', { name: 'Upload media images' })
		.dispatchEvent('drop', { dataTransfer: largeTransfer });
	await expect(
		page.getByRole('alert').filter({ hasText: 'maximum upload size is 20 MiB' })
	).toBeVisible();
	expect(uploadAttempts).toBe(3);
});

test('Media detail edits, shows mapped field errors, keeps stale input until reload, removes in-use images with confirmation, and restores them from the Removed view', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '20000000-2000-4000-8000-200000000002';
	const world = makeWorld({ id: worldId, name: 'Media Detail World' });
	const mediaId = '66666666-6666-4666-8666-666666666901';
	const cardUsageId = '44444444-4444-4444-8444-444444444901';
	const templateUsageId = '55555555-5555-4555-8555-555555555902';
	const mediaBase = `/api/v1/worlds/${worldId}/media`;
	let currentAsset = makeMediaAsset(worldId, {
		id: mediaId,
		name: 'Harbor Map',
		tags: ['map'],
		width: 1200,
		height: 800,
		byteSize: 4096,
		usageCount: 2,
		version: 1
	});
	let isDeleted = false;
	let patchMode: 'success' | 'fieldErrors' | 'stale' = 'fieldErrors';
	const patchBodies: Record<string, unknown>[] = [];
	const patchEtags: string[] = [];
	const deleteCalls: { confirmInUse: boolean; ifMatch: string }[] = [];
	const restoreEtags: string[] = [];
	const usages: MediaUsage[] = [
		{
			resourceType: 'card',
			resourceId: cardUsageId,
			resourceName: 'Aria',
			role: 'cover',
			blockId: null
		},
		{
			resourceType: 'cardTemplate',
			resourceId: templateUsageId,
			resourceName: 'World Template',
			role: 'contentBlock',
			blockId: 'c3333333-3333-4333-8333-333333333333'
		}
	];

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/media-tags`) {
				return fulfillJson(route, 200, {
					items: isDeleted
						? []
						: [
								{ tag: 'map', count: 1 },
								{ tag: 'revised', count: 1 }
							]
				});
			}
			if (request.method() === 'GET' && url.pathname === mediaBase) {
				const status = url.searchParams.get('status') ?? 'active';
				const inDeletedView = status === 'deleted';
				const items = inDeletedView === isDeleted ? [currentAsset] : [];
				return fulfillJson(
					route,
					200,
					{ items, nextCursor: null },
					{ 'x-rossete-can-manage-media': 'true' }
				);
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${mediaId}/content`) {
				return fulfillMediaContent(route);
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${mediaId}/usages`) {
				return fulfillJson(route, 200, { items: usages, nextCursor: null });
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${mediaId}`) {
				return fulfillJson(route, 200, currentAsset, {
					etag: `"${currentAsset.version}"`,
					'x-rossete-can-manage-media': 'true'
				});
			}
			if (request.method() === 'PATCH' && url.pathname === `${mediaBase}/${mediaId}`) {
				const body = request.postDataJSON() as Record<string, unknown>;
				patchBodies.push(body);
				patchEtags.push(request.headers()['if-match'] ?? '');
				if (patchMode === 'fieldErrors') {
					patchMode = 'success';
					return fulfillJson(route, 422, {
						code: 'validation_failed',
						message: 'The media request could not be validated.',
						fieldErrors: [
							{ field: 'name', message: 'Name must not contain blocked words.' },
							{ field: 'tags[1]', message: 'Tag is not allowed.' },
							{ field: 'request', message: 'Fix the highlighted fields.' }
						]
					});
				}
				if (patchMode === 'stale') {
					currentAsset = {
						...currentAsset,
						name: 'Harbor Atlas Latest',
						tags: ['map', 'revised'],
						version: currentAsset.version + 1,
						updatedAt: '2026-01-05T12:00:00.000Z'
					};
					return fulfillJson(route, 412, {
						code: 'precondition_failed',
						message: 'The image was changed by another user.'
					});
				}
				currentAsset = {
					...currentAsset,
					name: typeof body.name === 'string' ? body.name : currentAsset.name,
					tags: Array.isArray(body.tags) ? (body.tags as string[]) : currentAsset.tags,
					version: currentAsset.version + 1,
					updatedAt: '2026-01-06T12:00:00.000Z'
				};
				return fulfillJson(route, 200, currentAsset, {
					etag: `"${currentAsset.version}"`,
					'x-rossete-can-manage-media': 'true'
				});
			}
			if (request.method() === 'DELETE' && url.pathname === `${mediaBase}/${mediaId}`) {
				const confirmInUse = url.searchParams.get('confirmInUse') === 'true';
				deleteCalls.push({
					confirmInUse,
					ifMatch: request.headers()['if-match'] ?? ''
				});
				if (!confirmInUse) {
					return fulfillJson(route, 409, {
						code: 'media_in_use',
						message: 'This image is still used by hidden content.'
					});
				}
				isDeleted = true;
				currentAsset = {
					...currentAsset,
					status: 'deleted',
					deletedAt: '2026-01-07T12:00:00.000Z',
					version: currentAsset.version + 1
				};
				return route.fulfill({ status: 204 });
			}
			if (request.method() === 'POST' && url.pathname === `${mediaBase}/${mediaId}/restore`) {
				restoreEtags.push(request.headers()['if-match'] ?? '');
				isDeleted = false;
				currentAsset = {
					...currentAsset,
					status: 'active',
					deletedAt: null,
					version: currentAsset.version + 1,
					updatedAt: '2026-01-08T12:00:00.000Z'
				};
				return fulfillJson(route, 200, currentAsset, {
					etag: `"${currentAsset.version}"`,
					'x-rossete-can-manage-media': 'true'
				});
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/media`);
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toBeVisible();
	await page.getByRole('button', { name: /Harbor Map/ }).click();
	await expect(page.getByRole('heading', { name: 'Image details' })).toBeVisible();
	await expect(page.getByRole('img', { name: 'Harbor Map' }).last()).toBeVisible();
	await expect(page.getByText('1200 × 800 px', { exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: /Aria/ })).toHaveAttribute(
		'href',
		`/worlds/${worldId}/cards/${cardUsageId}`
	);
	await expect(page.getByRole('link', { name: /World Template/ })).toHaveAttribute(
		'href',
		`/worlds/${worldId}/cards/types?editTemplate=${templateUsageId}`
	);

	await page.locator('#media-detail-name').fill('Blocked Draft');
	await page.locator('#media-detail-tags').fill('map, forbidden');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('Name must not contain blocked words.')).toBeVisible();
	await expect(page.getByText('Tag is not allowed.')).toBeVisible();
	await expect(
		page.getByRole('alert').filter({ hasText: 'Fix the highlighted fields.' })
	).toBeVisible();
	await expect(page.locator('#media-detail-name')).toHaveValue('Blocked Draft');
	await expect(page.locator('#media-detail-tags')).toHaveValue('map, forbidden');
	expect(patchBodies[0]).toEqual({ name: 'Blocked Draft', tags: ['map', 'forbidden'] });
	expect(patchEtags[0]).toBe('"1"');

	await page.locator('#media-detail-name').fill('Harbor Atlas');
	await page.locator('#media-detail-tags').fill('map, revised');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('Image details saved.')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Harbor Atlas', level: 3 })).toBeVisible();
	expect(patchBodies[1]).toEqual({ name: 'Harbor Atlas', tags: ['map', 'revised'] });
	expect(patchEtags[1]).toBe('"1"');

	patchMode = 'stale';
	await page.locator('#media-detail-name').fill('Stale Draft');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByRole('alert').filter({ hasText: 'changed elsewhere' })).toBeVisible();
	await expect(page.locator('#media-detail-name')).toHaveValue('Stale Draft');
	expect(patchEtags[2]).toBe('"2"');

	await page.getByRole('button', { name: 'Reload latest' }).click();
	await expect(page.locator('#media-detail-name')).toHaveValue('Harbor Atlas Latest');
	await expect(page.getByText('Loaded the latest image details.')).toBeVisible();

	patchMode = 'success';
	await page.locator('#media-detail-name').fill('Harbor Atlas Final');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('Image details saved.')).toBeVisible();
	expect(patchEtags[3]).toBe('"3"');

	await page.getByRole('button', { name: 'Remove image' }).click();
	const removeDialog = page.getByRole('dialog', { name: 'Remove image' });
	await expect(removeDialog).toBeVisible();
	await expect(removeDialog.getByText('Aria')).toBeVisible();
	await removeDialog.getByRole('button', { name: 'Remove image' }).click();
	await expect(removeDialog.getByRole('alert').filter({ hasText: 'still used' })).toBeVisible();
	await expect(removeDialog.getByRole('button', { name: 'Remove anyway' })).toBeVisible();
	expect(deleteCalls).toHaveLength(1);
	expect(deleteCalls[0]).toEqual({ confirmInUse: false, ifMatch: '"4"' });

	await removeDialog.getByRole('button', { name: 'Remove anyway' }).click();
	await expect(removeDialog).toBeHidden();
	await expect(page.getByText(/Image "Harbor Atlas Final" removed/)).toBeVisible();
	await expect(page.getByRole('heading', { name: 'No media images yet' })).toBeVisible();
	expect(deleteCalls).toHaveLength(2);
	expect(deleteCalls[1]).toEqual({ confirmInUse: true, ifMatch: '"4"' });

	await page
		.getByRole('group', { name: 'Gallery view' })
		.getByRole('button', { name: 'Removed', exact: true })
		.click();
	await expect(
		page
			.getByRole('list', { name: 'Media images' })
			.getByRole('button', { name: /Harbor Atlas Final/ })
	).toBeVisible();
	await page
		.getByRole('list', { name: 'Media images' })
		.getByRole('button', { name: /Harbor Atlas Final/ })
		.click();
	await expect(page.getByRole('button', { name: 'Restore image' })).toBeVisible();
	await page.getByRole('button', { name: 'Restore image' }).click();
	await expect(page.getByText(/Image "Harbor Atlas Final" restored/)).toBeVisible();
	expect(restoreEtags).toEqual(['"5"']);

	await page
		.getByRole('group', { name: 'Gallery view' })
		.getByRole('button', { name: 'Active', exact: true })
		.click();
	await expect(
		page
			.getByRole('list', { name: 'Media images' })
			.getByRole('button', { name: /Harbor Atlas Final/ })
	).toBeVisible();
});

test('Media viewer permissions hide mutations, keep read-only browser access, and show forbidden, unavailable, and offline cached image states', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '20000000-2000-4000-8000-200000000003';
	const world = makeWorld({ id: worldId, name: 'Media Viewer World' });
	const harborAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666a01',
		name: 'Harbor Map',
		tags: ['map']
	});
	const missingAsset = makeMediaAsset(worldId, {
		id: '66666666-6666-4666-8666-666666666a02',
		name: 'Missing Mural',
		tags: []
	});
	const mediaBase = `/api/v1/worlds/${worldId}/media`;
	const contentRequests: string[] = [];
	let forbiddenList = false;
	let offline = false;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (await mockWorldBasics(route, url, world, worldId)) return;
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/media-tags`) {
				return fulfillJson(route, 200, { items: [{ tag: 'map', count: 1 }] });
			}
			if (request.method() === 'GET' && url.pathname === mediaBase) {
				if (forbiddenList) {
					return fulfillJson(route, 403, {
						code: 'forbidden',
						message: 'You do not have permission to manage media in this World.'
					});
				}
				return fulfillJson(
					route,
					200,
					{ items: [harborAsset, missingAsset], nextCursor: null },
					{ 'x-rossete-can-manage-media': 'false' }
				);
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${harborAsset.id}/content`) {
				contentRequests.push(`${url.pathname}${url.search}`);
				if (offline) return route.abort('internetdisconnected');
				return fulfillMediaContent(route);
			}
			if (
				request.method() === 'GET' &&
				url.pathname === `${mediaBase}/${missingAsset.id}/content`
			) {
				contentRequests.push(`${url.pathname}${url.search}`);
				if (offline) return route.abort('internetdisconnected');
				return fulfillJson(route, 404, { code: 'not_found', message: 'Media not found.' });
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${harborAsset.id}/usages`) {
				return fulfillJson(route, 200, { items: [], nextCursor: null });
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${harborAsset.id}`) {
				return fulfillJson(route, 200, harborAsset, {
					etag: '"1"',
					'x-rossete-can-manage-media': 'false'
				});
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${missingAsset.id}/usages`) {
				return fulfillJson(route, 200, { items: [], nextCursor: null });
			}
			if (request.method() === 'GET' && url.pathname === `${mediaBase}/${missingAsset.id}`) {
				return fulfillJson(route, 200, missingAsset, {
					etag: '"1"',
					'x-rossete-can-manage-media': 'false'
				});
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/media`);
	await expect(page.getByRole('button', { name: /Harbor Map/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Missing Mural/ })).toBeVisible();
	await expect(page.locator('#media-gallery-upload')).toHaveCount(0);
	await expect(page.getByRole('group', { name: 'Gallery view' })).toHaveCount(0);
	await expect(
		page.getByText(
			'You can browse and view images in this World. Uploading, editing, removing, and restoring'
		)
	).toBeVisible();
	await expect(page.getByText(/Image unavailable\. Media not found\./)).toBeVisible();

	await page.getByRole('button', { name: /Harbor Map/ }).click();
	await expect(page.getByRole('heading', { name: 'Image details' })).toBeVisible();
	await expect(
		page.getByText(
			'You have read-only access to this image. Uploading, editing, removing, and restoring'
		)
	).toBeVisible();
	await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Remove image' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Restore image' })).toHaveCount(0);
	expect(contentRequests.some((entry) => entry.includes(harborAsset.id))).toBe(true);

	await page.getByRole('button', { name: 'Close details' }).click();
	await expect(page.getByText('You are offline.')).toHaveCount(0);
	offline = true;
	await page.evaluate(() => window.dispatchEvent(new Event('offline')));
	await expect(page.getByText('You are offline.')).toBeVisible();
	await expect(page.getByRole('img', { name: 'Harbor Map' })).toBeVisible();

	await page.getByRole('button', { name: /Harbor Map/ }).click();
	await expect(page.getByRole('heading', { name: 'Image details' })).toBeVisible();
	await expect(page.getByRole('img', { name: 'Harbor Map' }).last()).toBeVisible();

	await page.getByRole('button', { name: /Missing Mural/ }).click();
	await expect(page.getByText(/Unable to load the media image/)).toBeVisible();
	offline = false;
	await page.evaluate(() => window.dispatchEvent(new Event('online')));

	forbiddenList = true;
	await page.goto(`/worlds/${worldId}/media`);
	await expect(page.getByRole('heading', { name: 'Permission denied' })).toBeVisible();
	await expect(
		page.getByRole('alert').filter({
			hasText: 'You do not have permission to manage media in this World.'
		})
	).toBeVisible();
});
