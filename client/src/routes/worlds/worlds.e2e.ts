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
import type { World, WorldPage, WorldPreferences } from '#lib/api/worlds.ts';
import type { DocumentNode, DocumentTreeNode } from '#lib/api/documents.ts';
import type { ContentBlock } from '#lib/documents/content-blocks.ts';
import type { Card } from '#lib/api/cards.ts';

const APP_ORIGIN = 'http://127.0.0.1:4173';
const API_ORIGIN = process.env.ROSSETE_E2E_DOCUMENTS_API ?? 'http://127.0.0.1:8080';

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
			'Playwright Worlds tests need super-admin credentials from server/.env or ROSSETE_SUPERADMIN_* environment variables.'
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

async function useToken(context: BrowserContext, token: string): Promise<void> {
	await context.addCookies([{ name: 'rossete_token', value: token, url: APP_ORIGIN }]);
}

async function loginSuperAdmin(page: Page, context: BrowserContext): Promise<LoginResult> {
	const { email, password } = superAdminCredentials();
	const session = await apiLogin(page.request, email, password);
	await useToken(context, session.token);
	return session;
}

function uniqueSuffix(): string {
	return `${Date.now()}-${Math.floor(Math.random() * 100000)}`;
}

test('ROS-009 retains hierarchy drafts on validation and stale versions and keeps cached items read-only', async ({
	page,
	context
}) => {
	const session = await loginSuperAdmin(page, context);
	const world = makeWorld({ ownerAccountId: session.account.id });
	const worldPath = `/worlds/${world.id}`;
	const apiPath = `/api/v1${worldPath}`;
	const documentId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
	const folderId = 'ffffffff-ffff-4fff-8fff-ffffffffffff';
	let current: DocumentNode = {
		id: documentId,
		worldId: world.id,
		name: 'First notes',
		kind: 'document',
		parentId: folderId,
		position: 0,
		status: 'active',
		archiveOperationId: null,
		archivedAt: null,
		createdBy: session.account.id,
		updatedBy: session.account.id,
		createdAt: '2026-01-01T12:00:00Z',
		updatedAt: '2026-01-01T12:00:00Z',
		version: 1
	};
	const caps = {
		'x-rossete-can-create-documents': 'true',
		'x-rossete-can-view-archived-documents': 'true',
		'x-rossete-can-update-document': 'true',
		'x-rossete-can-archive-document': 'true'
	};
	let attempts = 0;
	let offline = false;
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (url.pathname === '/api/v1/worlds') return route.fulfill({ json: worldPage([world]) });
		if (url.pathname === `${apiPath}/documents/tree`) {
			if (offline) return route.abort('internetdisconnected');
			const root: DocumentTreeNode = {
				id: folderId,
				worldId: world.id,
				kind: 'folder',
				name: 'Research',
				parentId: null,
				position: 0,
				status: 'active',
				children: [{ ...current, children: [] }]
			};
			return route.fulfill({ json: { roots: [root], truncated: false }, headers: caps });
		}
		if (url.pathname === `${apiPath}/documents/${documentId}`) {
			if (offline) return route.abort('internetdisconnected');
			if (request.method() === 'PATCH') {
				attempts += 1;
				expect(request.postDataJSON()).toEqual({ name: 'Revised notes' });
				if (attempts === 1) {
					expect(request.headers()['if-match']).toBe('"1"');
					return route.fulfill({
						status: 422,
						json: {
							code: 'validation_failed',
							message: 'Review the document fields.',
							fieldErrors: { name: ['Check the name.'], unexpected: ['Unexpected field issue.'] }
						}
					});
				}
				if (attempts === 2) {
					expect(request.headers()['if-match']).toBe('"1"');
					current = { ...current, name: 'Remote notes', version: 2 };
					return route.fulfill({
						status: 412,
						json: { code: 'precondition_failed', message: 'The document version changed.' }
					});
				}
				expect(request.headers()['if-match']).toBe('"2"');
				current = { ...current, name: 'Revised notes', version: 3 };
			}
			return route.fulfill({ json: current, headers: { ...caps, etag: `"${current.version}"` } });
		}
		return route.continue();
	});

	await page.goto(`${worldPath}/documents`);
	const tree = page.getByRole('navigation', { name: 'Document hierarchy' });
	await expect(tree.getByRole('link', { name: /First notes/ })).toHaveCount(0);
	await page.getByRole('button', { name: 'Expand Research' }).click();
	await page.getByRole('searchbox', { name: 'Search documents and folders' }).fill('unknown');
	await expect(page.getByText('No matching documents or folders.')).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search documents and folders' }).clear();
	await tree.getByRole('link', { name: /First notes/ }).click();
	await page.getByRole('button', { name: 'Rename', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Rename document' });
	await dialog.getByLabel('Name').fill('Revised notes');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(dialog.getByText('Check the name.')).toBeVisible();
	await expect(dialog.getByRole('alert')).toContainText('Unexpected field issue.');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(dialog.getByRole('alert')).toContainText('The document version changed.');
	await expect(dialog.getByLabel('Name')).toHaveValue('Revised notes');
	await expect(dialog.getByRole('button', { name: 'Rename' })).toBeDisabled();
	await dialog.getByRole('button', { name: 'Reload current version' }).click();
	await expect(dialog.getByLabel('Name')).toHaveValue('Revised notes');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByRole('heading', { name: 'Revised notes' })).toBeVisible();

	offline = true;
	await page.getByRole('link', { name: 'Active', exact: true }).click();
	await tree.getByRole('link', { name: /Revised notes/ }).click();
	await expect(page.getByRole('heading', { name: 'Revised notes' })).toBeVisible();
	await expect(
		page.getByText('Documents are read-only until you reconnect.', { exact: false })
	).toBeVisible();
	await expect(page.getByRole('button', { name: 'Rename', exact: true })).toHaveCount(0);
});

test('ROS-010 edits mixed blocks, recovers drafts and preserves unsupported content', async ({
	page,
	context
}) => {
	const { account } = await loginSuperAdmin(page, context);
	const world = makeWorld({ ownerAccountId: account.id });
	const worldPath = `/worlds/${world.id}`;
	const documentId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
	const mediaId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
	const collection = `/api/v1${worldPath}/documents/${documentId}/content-blocks`;
	const createdAt = '2026-01-01T12:00:00Z';
	const node: DocumentNode = {
		id: documentId,
		worldId: world.id,
		name: 'Field notes',
		kind: 'document',
		parentId: null,
		position: 0,
		status: 'active',
		archiveOperationId: null,
		archivedAt: null,
		createdBy: account.id,
		updatedBy: account.id,
		createdAt,
		updatedAt: createdAt,
		version: 1
	};
	const makeBlock = (type: string, data: ContentBlock['data'], position: number): ContentBlock => ({
		id: crypto.randomUUID(),
		documentId,
		type,
		schemaVersion: 1,
		position,
		data,
		createdAt,
		updatedAt: createdAt,
		createdBy: account.id,
		updatedBy: account.id
	});
	const opaque = makeBlock('tool.maps.map', { state: { zoom: 3 } }, 0);
	const textContent = (text: string) => ({
		content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text }] }] }
	});
	let items = [opaque];
	let version = 1;
	let edits = 0;
	let mediaCreate: { key: string; etag: string; block: ContentBlock } | undefined;
	const etag = () => ({ etag: `"blocks-${version}"` });
	const snapshot = () => ({ documentId, version, items });
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const { pathname } = new URL(request.url());
		const worldApi = `/api/v1${worldPath}`;
		if (pathname === '/api/v1/worlds') return route.fulfill({ json: worldPage([world]) });
		if (pathname === `${worldApi}/preferences`) {
			const preferences = makePreferences(world.id);
			preferences.ai.autoLinkingEnabled = false;
			return route.fulfill({ json: preferences });
		}
		if (pathname === `${worldApi}/documents/tree`) {
			return route.fulfill({ json: { roots: [{ ...node, children: [] }], truncated: false } });
		}
		if (pathname === `${worldApi}/documents/${documentId}`) {
			return route.fulfill({
				json: node,
				headers: { etag: '"1"', 'x-rossete-can-update-document': 'true' }
			});
		}
		if (pathname === `${worldApi}/media`) {
			return route.fulfill({
				json: {
					items: [{ id: mediaId, name: 'Mountain', tags: [], width: 80, height: 80 }],
					nextCursor: null
				},
				headers: { 'x-rossete-can-manage-media': 'true' }
			});
		}
		if (pathname === `${worldApi}/media/${mediaId}/content`) return route.fulfill({ status: 404 });
		if (!pathname.startsWith(collection)) return route.continue();
		if (request.method() === 'GET') return route.fulfill({ json: snapshot(), headers: etag() });
		if (pathname === collection && mediaCreate) {
			expect(request.headers()['if-match']).toBe(mediaCreate.etag);
			expect(request.headers()['idempotency-key']).toBe(mediaCreate.key);
			return route.fulfill({ status: 201, json: mediaCreate.block, headers: etag() });
		}
		expect(request.headers()['if-match']).toBe(etag().etag);
		if (pathname === collection) {
			expect(request.headers()['idempotency-key']).toMatch(/^[a-f0-9-]{36}$/);
			const { type, schemaVersion, data } = request.postDataJSON() as {
				type: string;
				schemaVersion: number;
				data: ContentBlock['data'];
			};
			expect(schemaVersion).toBe(1);
			if (type === 'text') {
				expect(data).toEqual({
					content: {
						type: 'doc',
						content: [
							{
								type: 'heading',
								attrs: { level: 2 },
								content: [{ type: 'text', text: 'Opening paragraph' }]
							}
						]
					}
				});
			}
			if (type === 'media') expect(data).toEqual({ mediaId, caption: 'North ridge' });
			const block = makeBlock(type, data, items.length);
			items.push(block);
			const baseEtag = etag().etag;
			version++;
			if (type === 'media') {
				mediaCreate = { key: request.headers()['idempotency-key'], etag: baseEtag, block };
				return route.abort('internetdisconnected');
			}
			return route.fulfill({ status: 201, json: block, headers: etag() });
		}
		const index = items.findIndex((block) => pathname.startsWith(`${collection}/${block.id}`));
		expect(index).toBeGreaterThanOrEqual(0);
		if (request.method() === 'PATCH') {
			expect(request.headers()['content-type']).toBe('application/merge-patch+json');
			expect(request.postDataJSON()).toEqual({ data: textContent('Local edit') });
			edits++;
			if (edits === 1) {
				return route.fulfill({
					status: 422,
					json: {
						code: 'validation_failed',
						message: 'Review the text.',
						fieldErrors: { 'data.content': ['Check the text.'], unexpected: null }
					}
				});
			}
			if (edits === 2) return route.abort('internetdisconnected');
			if (edits === 3) {
				items[index] = { ...items[index], data: textContent('Remote edit') };
				version++;
				return route.fulfill({
					status: 412,
					json: { code: 'precondition_failed', message: 'Stale version.' }
				});
			}
			const { data } = request.postDataJSON() as { data: ContentBlock['data'] };
			items[index] = { ...items[index], data };
			version++;
			return route.fulfill({ json: items[index], headers: etag() });
		}
		const [block] = items.splice(index, 1);
		if (pathname.endsWith('/move')) {
			const { position } = request.postDataJSON() as { position: number };
			items.splice(position, 0, block);
		}
		items = items.map((item, position) => ({ ...item, position }));
		version++;
		return pathname.endsWith('/move')
			? route.fulfill({ json: snapshot(), headers: etag() })
			: route.fulfill({ status: 204, headers: etag() });
	});

	await page.goto(`${worldPath}/documents/${documentId}`);
	const content = page.getByRole('region', { name: 'Document content' });
	const editor = content.getByRole('textbox', { name: 'Text block content' });
	const save = content.getByRole('button', { name: 'Save block', exact: true });
	await expect(content.getByText(/Unsupported block.*tool.maps.map/)).toBeVisible();
	await content.getByRole('button', { name: 'Add text block' }).click();
	await editor.fill('Opening paragraph');
	await content.getByRole('button', { name: 'Heading', exact: true }).click();
	await save.click();
	await expect(content.getByRole('heading', { name: 'Opening paragraph' })).toBeVisible();
	await content.getByRole('button', { name: 'Edit', exact: true }).click();
	await editor.fill('Local edit');
	await content.getByRole('button', { name: 'Heading', exact: true }).click();
	await save.click();
	await expect(editor).toHaveAccessibleDescription('Check the text.');
	await expect(content.getByText(/incomplete validation message/)).toBeVisible();
	await save.click();
	await expect(content.getByRole('alert')).toHaveText(/Check your connection/);
	await page.reload();
	await expect(editor).toHaveText('Local edit');
	// Autosave resumes the preserved operation after reload and detects the stale base.
	await expect(content.getByText('Remote edit')).toBeVisible();
	await expect(editor).toHaveText('Local edit');
	await content.getByRole('button', { name: 'Apply draft to latest' }).click();
	await expect(content.getByText('Local edit')).toBeVisible();
	await expect(editor).toHaveCount(0);

	await content.getByRole('button', { name: 'Add media block' }).click();
	await save.click();
	await expect(content.getByRole('button', { name: 'Choose media' })).toHaveAccessibleDescription(
		'Choose an existing image.'
	);
	await content.getByRole('button', { name: 'Choose media' }).click();
	const picker = page.getByRole('dialog', { name: 'Choose media' });
	await expect(picker.getByRole('button', { name: 'Upload image' })).toHaveCount(0);
	await picker.getByRole('button', { name: /Mountain/ }).click();
	await content.getByLabel('Caption').fill('North ridge');
	await save.click();
	await expect(content.getByRole('alert')).toHaveText(/Check your connection/);
	await page.reload();
	await expect(content.getByLabel('Caption')).toHaveValue('North ridge');
	await content.getByRole('button', { name: 'Retry save' }).click();
	await expect(content.getByLabel('Caption')).toHaveCount(0);
	await expect(content.getByText('North ridge')).toBeVisible();
	await expect(content.getByText('Media unavailable', { exact: true })).toBeVisible();
	const actions = (position: number) =>
		content.getByRole('group', { name: `Actions for block ${position}` });
	await actions(3).getByRole('button', { name: 'Move up' }).click();
	await expect(content.locator('ol > li').nth(1)).toContainText('North ridge');
	await actions(3).getByRole('button', { name: 'Remove' }).click();
	await actions(3).getByRole('button', { name: 'Confirm removal' }).click();
	await expect(content.getByText('Local edit')).toHaveCount(0);
	await page.reload();
	await expect(content.locator('ol > li')).toHaveCount(2);
	await expect(content.getByText('North ridge')).toBeVisible();
	expect(items[0]).toEqual(opaque);
});

test('ROS-009 real server creates, moves, reorders, archives, and restores documents from the workspace', async ({
	page,
	context
}) => {
	test.skip(
		process.env.ROSSETE_E2E_DOCUMENTS_LIVE !== '1',
		'Run explicitly against a disposable database fixture'
	);
	const { token } = await loginSuperAdmin(page, context);
	const authorization = `Bearer ${token}`;
	const response = await page.request.post(`${API_ORIGIN}/api/v1/worlds`, {
		headers: { authorization },
		data: { name: `ROS-009 browser fixture ${uniqueSuffix()}` }
	});
	expect(response.ok(), 'Create a World dedicated to this test').toBeTruthy();
	const world = (await response.json()) as World;
	const worldPath = `/worlds/${world.id}`;
	try {
		await page.goto(worldPath);
		await page.getByRole('link', { name: 'Documents', exact: true }).click();
		await page.getByRole('button', { name: 'New folder' }).click();
		const createFolder = page.getByRole('dialog', { name: 'Create folder' });
		await createFolder.getByLabel('Name').fill('Research');
		await createFolder.getByRole('button', { name: 'Create', exact: true }).click();
		await expect(page.getByRole('heading', { name: 'Research' })).toBeVisible();
		await page.getByRole('button', { name: 'Add child document' }).click();
		const createDocument = page.getByRole('dialog', { name: 'Create document' });
		await createDocument.getByLabel('Name').fill('Original notes');
		await createDocument.getByRole('button', { name: 'Create', exact: true }).click();
		await expect(page.getByRole('heading', { name: 'Original notes' })).toBeVisible();
		const canonicalPath = new URL(page.url()).pathname;
		await page.getByRole('button', { name: 'Rename', exact: true }).click();
		const rename = page.getByRole('dialog', { name: 'Rename document' });
		await rename.getByLabel('Name').fill('Research notes');
		await rename.getByRole('button', { name: 'Rename', exact: true }).click();
		await expect(page.getByRole('heading', { name: 'Research notes' })).toBeVisible();
		expect(new URL(page.url()).pathname).toBe(canonicalPath);

		await page.getByRole('button', { name: 'Move', exact: true }).click();
		const move = page.getByRole('dialog', { name: 'Move document' });
		await move.getByLabel('Parent').selectOption('');
		await move.getByRole('button', { name: 'Move', exact: true }).click();
		await expect(page.getByRole('status')).toContainText('Location updated.');
		await page.getByRole('button', { name: 'Move up' }).click();
		await expect(page.getByRole('status')).toContainText('Order updated.');
		expect(new URL(page.url()).pathname).toBe(canonicalPath);

		await page.getByRole('button', { name: 'Archive', exact: true }).click();
		await page
			.getByRole('dialog', { name: 'Archive document' })
			.getByRole('button', { name: 'Archive', exact: true })
			.click();
		await expect(
			page
				.getByRole('navigation', { name: 'Document hierarchy' })
				.getByRole('link', { name: /Research notes/ })
		).toHaveCount(0);
		await page.getByRole('link', { name: 'Archive', exact: true }).click();
		await page.getByRole('link', { name: /Research notes/ }).click();
		await page.getByRole('button', { name: 'Restore', exact: true }).click();
		await page
			.getByRole('dialog', { name: 'Restore document' })
			.getByRole('button', { name: 'Restore', exact: true })
			.click();
		await expect(page.getByRole('heading', { name: 'Research notes' })).toBeVisible();
		await expect(page.getByRole('status')).toContainText('Item restored.');
		expect(new URL(page.url()).pathname).toBe(canonicalPath);
	} finally {
		const url = `${API_ORIGIN}/api/v1${worldPath}`;
		const latest = await page.request.get(url, { headers: { authorization } });
		const etag = latest.headers()['etag'];
		if (latest.ok() && etag) {
			const deleted = await page.request.delete(url, {
				headers: { authorization, 'if-match': etag }
			});
			expect(deleted.ok(), 'Archive the World created for this test').toBeTruthy();
		}
	}
});

function hasNullEditorAttributes(value: unknown): boolean {
	if (!value || typeof value !== 'object') return false;
	if (Array.isArray(value)) return value.some(hasNullEditorAttributes);
	const record = value as Record<string, unknown>;
	if (
		record.attrs &&
		typeof record.attrs === 'object' &&
		Object.values(record.attrs).some((attribute: unknown) => attribute === null)
	)
		return true;
	return hasNullEditorAttributes(record.content) || hasNullEditorAttributes(record.marks);
}

async function mentionWorkspace(page: Page, context: BrowserContext) {
	const { account } = await loginSuperAdmin(page, context);
	const world = makeWorld({ ownerAccountId: account.id });
	const documentId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
	const worldApi = `/api/v1/worlds/${world.id}`;
	const collection = `${worldApi}/documents/${documentId}/content-blocks`;
	const timestamp = '2026-01-01T12:00:00Z';
	const node: DocumentNode = {
		id: documentId,
		worldId: world.id,
		name: 'Mention notes',
		kind: 'document',
		parentId: null,
		position: 0,
		status: 'active',
		archiveOperationId: null,
		archivedAt: null,
		createdBy: account.id,
		updatedBy: account.id,
		createdAt: timestamp,
		updatedAt: timestamp,
		version: 1
	};
	const card = (id: string, name: string, alias: string): Card => ({
		id,
		worldId: world.id,
		name,
		aliases: [alias],
		typeId: null,
		properties: {},
		contentBlocks: [],
		status: 'active',
		createdAt: timestamp,
		updatedAt: timestamp,
		version: 1
	});
	const queen = card('00000000-0000-4000-8000-000000000001', 'Queen Alys', 'Silver queen');
	const prince = card('00000000-0000-4000-8000-000000000002', 'Prince Ivo', 'Silver prince');
	const block: ContentBlock = {
		id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
		documentId,
		type: 'text',
		schemaVersion: 1,
		position: 0,
		data: {
			content: {
				type: 'doc',
				content: [{ type: 'paragraph', content: [{ type: 'text', text: 'Before ' }] }]
			}
		},
		createdBy: account.id,
		updatedBy: account.id,
		createdAt: timestamp,
		updatedAt: timestamp
	};
	const opaque: ContentBlock = {
		...block,
		id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
		position: 1,
		data: { content: { type: 'doc', content: [{ type: 'futureNode', attrs: { opaque: true } }] } }
	};
	const state = {
		items: [block, opaque],
		version: 1,
		failure: -1,
		searchMode: 'normal',
		queries: [] as string[],
		writes: [] as { data: ContentBlock['data'] }[],
		cardReads: 0,
		entityDetectionEnabled: false,
		entityResolution: 'new' as 'new' | 'existing_match' | 'ambiguous_existing_match',
		entityFailure: 0,
		entityDetections: 0,
		createdCards: [] as Card[],
		createFailure: 0,
		createBodies: [] as Record<string, unknown>[],
		autoLinkingEnabled: true,
		detectMentions: false,
		detectionFailure: 0,
		detections: [] as { mode: string; content: unknown }[],
		releaseDetection: undefined as (() => void) | undefined,
		delayDetection: false,
		releaseSlow: undefined as (() => void) | undefined
	};
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (
			request.method() === 'POST' &&
			(url.pathname.endsWith('/entity-detections') ||
				url.pathname.endsWith('/card-mention-detections'))
		) {
			const body = request.postDataJSON() as { content: unknown };
			if (hasNullEditorAttributes(body.content))
				return route.fulfill({
					status: 422,
					json: {
						code: 'validation_failed',
						message: 'Paragraph alignment is invalid.',
						fieldErrors: { 'content.attrs.textAlign': ['Paragraph alignment is invalid.'] }
					}
				});
		}
		if (url.pathname === '/api/v1/worlds') return route.fulfill({ json: worldPage([world]) });
		if (url.pathname === `${worldApi}/preferences`) {
			const preferences = makePreferences(world.id);
			preferences.ai.autoLinkingEnabled = state.autoLinkingEnabled;
			preferences.ai.entityDetectionEnabled = state.entityDetectionEnabled;
			return route.fulfill({ json: preferences });
		}
		if (url.pathname === `${worldApi}/documents/${documentId}/entity-detections`) {
			state.entityDetections++;
			if (state.entityFailure)
				return route.fulfill({
					status: state.entityFailure,
					json: {
						code: 'service_unavailable',
						message: 'Entity provider unavailable.',
						fieldErrors: { unexpected: ['Retry entity detection.'] }
					}
				});
			const body = request.postDataJSON() as {
				blockId: string;
				content: { content?: { content?: { type: string; text?: string }[] }[] };
			};
			expect(body.blockId).toBe(block.id);
			expect(request.headers()['if-match']).toBe(`"blocks-${state.version}"`);
			const text = (body.content.content?.[0]?.content ?? [])
				.map((node) => (node.type === 'text' ? (node.text ?? '') : '\ufffc'))
				.join('');
			const occurrences = [...text.matchAll(/Alys/g)].map((match) => ({
				start: Array.from(text.slice(0, match.index)).length,
				end: Array.from(text.slice(0, match.index)).length + 4,
				unit: 'unicodeCodePoint'
			}));
			const existingCards = state.createdCards.length
				? state.createdCards
				: state.entityResolution === 'new'
					? []
					: state.entityResolution === 'existing_match'
						? [queen]
						: [queen, prince];
			return route.fulfill({
				json: {
					blockId: body.blockId,
					snapshotHash: 'opaque-entity-snapshot',
					entityDetectionEnabled: state.entityDetectionEnabled,
					suggestions: occurrences.length
						? [
								{
									id: 'alys-entity',
									label: 'Alys',
									kind: 'person',
									confidence: 'medium',
									resolution:
										existingCards.length > 1
											? 'ambiguous_existing_match'
											: existingCards.length === 1
												? 'existing_match'
												: 'new',
									occurrences,
									existingCards: existingCards.map((card) => ({
										cardId: card.id,
										name: card.name
									})),
									sourceExcerpt: text.slice(0, 100)
								}
							]
						: []
				}
			});
		}
		if (url.pathname === `${worldApi}/card-types`)
			return route.fulfill({
				json: {
					items: [
						{
							id: '00000000-0000-4000-8000-000000000030',
							worldId: world.id,
							scope: 'world',
							systemKey: null,
							name: 'Person',
							subtypes: [
								{ id: '00000000-0000-4000-8000-000000000031', name: 'Scholar', status: 'active' }
							],
							propertyDefinitions: [],
							status: 'active',
							version: 1
						}
					]
				}
			});
		if (url.pathname === `${worldApi}/documents/${documentId}/card-mention-detections`) {
			const body = request.postDataJSON() as {
				blockId: string;
				mode: string;
				content: { content?: { content?: { type: string; text?: string }[] }[] };
			};
			expect(body.blockId).toBe(block.id);
			expect(request.headers()['if-match']).toBe(`"blocks-${state.version}"`);
			state.detections.push(body);
			if (state.delayDetection) {
				state.delayDetection = false;
				await new Promise<void>((resolve) => {
					state.releaseDetection = resolve;
				});
			}
			if (state.detectionFailure)
				return route.fulfill({
					status: state.detectionFailure,
					json: {
						code: 'service_unavailable',
						message: 'Mention detection is unavailable.',
						fieldErrors: { unexpected: ['Retry your review.'] }
					}
				});
			const text = (body.content.content?.[0]?.content ?? [])
				.map((node) => (node.type === 'text' ? (node.text ?? '') : '\ufffc'))
				.join('');
			const matches = [];
			if (state.detectMentions)
				for (const phrase of ['Queen Alys', 'Silver']) {
					const index = text.indexOf(phrase);
					if (index < 0) continue;
					const start = Array.from(text.slice(0, index)).length;
					matches.push({
						range: { start, end: start + phrase.length, unit: 'unicodeCodePoint' },
						matchedText: phrase,
						resolution: phrase === 'Silver' ? 'ambiguous' : 'unique',
						candidates: (phrase === 'Silver' ? [queen, prince] : [queen]).map((card) => ({
							cardId: card.id,
							label: card.name,
							matchKind: phrase === 'Silver' ? 'alias' : 'name'
						}))
					});
				}
			return route.fulfill({
				json: {
					blockId: block.id,
					snapshotHash: JSON.stringify(body.content),
					autoLinkingEnabled: state.autoLinkingEnabled,
					matches
				}
			});
		}
		if (url.pathname === `${worldApi}/documents/tree`)
			return route.fulfill({ json: { roots: [{ ...node, children: [] }], truncated: false } });
		if (url.pathname === `${worldApi}/documents/${documentId}`)
			return route.fulfill({
				json: node,
				headers: { etag: '"1"', 'x-rossete-can-update-document': 'true' }
			});
		if (url.pathname === `${worldApi}/cards`) {
			if (request.method() === 'POST') {
				const body = request.postDataJSON() as Record<string, unknown>;
				state.createBodies.push(body);
				if (state.createFailure)
					return route.fulfill({
						status: state.createFailure,
						json: {
							code: 'validation_failed',
							message: 'Review this Card.',
							fieldErrors: [
								{ field: 'name', message: 'Review the entity name.' },
								{ field: 'unknown', message: 'Unexpected Card issue.' }
							]
						}
					});
				const created = {
					...card('00000000-0000-4000-8000-000000000040', String(body.name), ''),
					...body
				};
				state.createdCards.push(created);
				return route.fulfill({ status: 201, json: created, headers: { etag: '"1"' } });
			}
			const query = url.searchParams.get('query') ?? '';
			state.queries.push(query);
			expect(url.searchParams.get('limit')).toBe('20');
			if (query === 'slow') {
				await new Promise<void>((resolve) => {
					state.releaseSlow = resolve;
				});
				return route.fulfill({ json: { items: [prince], nextCursor: null } });
			}
			if (state.searchMode === 'offline') return route.abort('internetdisconnected');
			if (state.searchMode === 'denied')
				return route.fulfill({
					status: 403,
					json: { code: 'forbidden', message: 'Card search is unavailable.' }
				});
			return route.fulfill({
				json: {
					items: [queen, prince].filter((card) =>
						[card.name, ...card.aliases].some((value) =>
							value.toLowerCase().includes(query.toLowerCase())
						)
					),
					nextCursor: null
				}
			});
		}
		if (url.pathname.startsWith(`${worldApi}/cards/`)) {
			state.cardReads++;
			const available = [
				...state.createdCards,
				...(state.entityDetectionEnabled ? [queen, prince] : [])
			].find((card) => url.pathname.endsWith(`/${card.id}`));
			if (available) return route.fulfill({ json: available, headers: { etag: '"1"' } });
			return route.fulfill({
				status: 404,
				json: { code: 'not_found', message: 'Card unavailable.' }
			});
		}
		if (url.pathname === collection)
			return route.fulfill({
				json: { documentId, version: state.version, items: state.items },
				headers: { etag: `"blocks-${state.version}"` }
			});
		if (url.pathname === `${collection}/${block.id}` && request.method() === 'PATCH') {
			expect(request.headers()['if-match']).toBe(`"blocks-${state.version}"`);
			const body = request.postDataJSON() as { data: ContentBlock['data'] };
			state.writes.push(body);
			const failure = state.failure;
			state.failure = -1;
			if (failure === 0) return route.abort('internetdisconnected');
			if (failure > 0) {
				if (failure === 412) state.version++;
				return route.fulfill({
					status: failure,
					json: {
						code: 'invalid_mention',
						message: 'Review the mention.',
						fieldErrors: {
							'data.content.content.0.content.1.attrs.cardId': ['The selected Card is unavailable.']
						}
					}
				});
			}
			state.items[0] = { ...block, data: body.data };
			state.version++;
			return route.fulfill({
				json: state.items[0],
				headers: { etag: `"blocks-${state.version}"` }
			});
		}
		return route.fulfill({ status: 404, json: { code: 'not_found', message: 'Unavailable.' } });
	});
	await page.goto(`/worlds/${world.id}/documents/${documentId}`);
	const content = page.getByRole('region', { name: 'Document content' });
	await expect(content.getByText(/Unsupported block/)).toBeVisible();
	await content.getByRole('button', { name: 'Edit', exact: true }).click();
	const editor = content.getByLabel('Text block content', { exact: true });
	return {
		state,
		world,
		queen,
		prince,
		opaque,
		content,
		editor,
		save: content.getByRole('button', { name: 'Save block', exact: true })
	};
}

test('ROS-014 normalizes hydrated heading and paragraph defaults against strict detection validation', async ({
	page,
	context
}) => {
	const { state, world, content, editor } = await mentionWorkspace(page, context);
	state.autoLinkingEnabled = false;
	state.entityDetectionEnabled = true;
	for (const operation of ['entity-detections', 'card-mention-detections']) {
		const status = await page.evaluate(
			async ({ worldId, operation }) => {
				const response = await fetch(
					`/api/v1/worlds/${worldId}/documents/dddddddd-dddd-4ddd-8ddd-dddddddddddd/${operation}`,
					{
						method: 'POST',
						headers: { 'Content-Type': 'application/json' },
						body: JSON.stringify({
							blockId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
							content: {
								type: 'doc',
								content: [
									{
										type: 'paragraph',
										attrs: { textAlign: null },
										content: [{ type: 'text', text: 'Alys' }]
									}
								]
							}
						})
					}
				);
				return response.status;
			},
			{ worldId: world.id, operation }
		);
		expect(status).toBe(422);
	}
	await editor.fill('Alys in a heading');
	await content.getByRole('button', { name: 'Heading', exact: true }).click();
	await content.getByRole('button', { name: 'Find entities', exact: true }).click();
	await expect(
		content.getByRole('region', { name: 'AI-generated entity suggestions' })
	).toBeVisible();
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(content.getByText('No Card mentions to review.', { exact: true })).toBeVisible();
	await expect(content.getByRole('alert')).toHaveCount(0);
});

test('ROS-014 reviews repeated AI entity suggestions, dismisses unchanged snapshots and explicitly links a selected Card', async ({
	page,
	context
}) => {
	const { state, content, editor, prince } = await mentionWorkspace(page, context);
	state.autoLinkingEnabled = false;
	state.entityDetectionEnabled = true;
	state.entityResolution = 'ambiguous_existing_match';
	await editor.fill('🌹 Alys and Alys');
	const panel = content.getByRole('region', { name: 'AI-generated entity suggestions' });
	await expect(panel).toBeVisible();
	await expect(panel.getByRole('button', { name: 'Show occurrence 2' })).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	await panel.getByRole('button', { name: 'Dismiss entity Alys' }).click();
	const count = state.entityDetections;
	await content.getByRole('button', { name: 'Find entities', exact: true }).click();
	await expect(
		content.getByText('No entity suggestions to review.', { exact: true })
	).toBeVisible();
	await expect(panel).toHaveCount(0);
	expect(state.entityDetections).toBe(count + 1);
	await editor.fill('🌹 Alys and Alys returned');
	await expect(panel).toBeVisible();
	await panel.getByRole('button', { name: 'Show occurrence 2' }).click();
	await panel.getByRole('button', { name: 'Link to Prince Ivo' }).click();
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		prince.id
	);
	await expect(editor.locator('[data-card-mention]')).toHaveText('Alys');
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain('cardMention');
});

test('ROS-014 creates a reviewed typed Card, preserves validation values, and keeps it through a failed mention save', async ({
	page,
	context
}) => {
	const { state, content, editor, save } = await mentionWorkspace(page, context);
	state.autoLinkingEnabled = false;
	state.entityDetectionEnabled = true;
	await editor.fill('Alys returned');
	await content.getByRole('button', { name: 'Create Card for Alys' }).click();
	const dialog = page.getByRole('dialog', { name: 'Create Card from entity suggestion' });
	await expect(dialog.getByLabel('Card name')).toHaveValue('Alys');
	await dialog.getByLabel('Card name').fill('Alys the Scholar');
	await dialog
		.getByLabel('Card type', { exact: true })
		.selectOption('00000000-0000-4000-8000-000000000030');
	await dialog
		.getByLabel('Subtype', { exact: true })
		.selectOption('00000000-0000-4000-8000-000000000031');
	state.createFailure = 422;
	await dialog.getByRole('button', { name: 'Create Card', exact: true }).click();
	await expect(dialog.getByText('Review the entity name.', { exact: true })).toBeVisible();
	await expect(dialog.getByRole('alert')).toContainText('Unexpected Card issue.');
	await expect(dialog.getByLabel('Card name')).toHaveValue('Alys the Scholar');
	state.createFailure = 0;
	await dialog.getByRole('button', { name: 'Create Card', exact: true }).click();
	await expect(dialog.getByRole('status')).toContainText('was created');
	expect(state.createdCards).toHaveLength(1);
	expect(state.createBodies[1]).toMatchObject({
		name: 'Alys the Scholar',
		typeId: '00000000-0000-4000-8000-000000000030',
		subtypeId: '00000000-0000-4000-8000-000000000031'
	});
	state.failure = 422;
	await dialog.getByRole('button', { name: 'Link created Card to selected occurrence' }).click();
	await expect(dialog).toHaveCount(0);
	await expect(editor.locator('[data-card-mention]')).toHaveText('Alys');
	await save.click();
	await expect(content.getByRole('alert')).toContainText('The selected Card is unavailable.');
	expect(state.createdCards).toHaveLength(1);
	await expect(editor.locator('[data-card-mention]')).toHaveCount(1);
	await save.click();
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain('cardMention');
	expect(state.createdCards).toHaveLength(1);
});

test('ROS-014 disabled and provider failure states preserve ordinary writing and saving', async ({
	page,
	context
}) => {
	const { state, content, editor } = await mentionWorkspace(page, context);
	state.autoLinkingEnabled = false;
	await content.getByRole('button', { name: 'Find entities', exact: true }).click();
	await expect(content.getByText(/Entity detection is disabled/)).toBeVisible();
	expect(state.entityDetections).toBe(0);
	state.entityDetectionEnabled = true;
	state.entityFailure = 503;
	await content.getByRole('button', { name: 'Find entities', exact: true }).click();
	await expect(content.getByRole('alert')).toContainText('Entity provider unavailable.');
	await expect(content.getByRole('alert')).toContainText('Retry entity detection.');
	await editor.fill('Alys keeps writing');
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain('Alys keeps writing');
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
});

test('ROS-013 automatically links unique names, persists exact nodes, and keeps removed links as text', async ({
	page,
	context
}) => {
	const { state, content, editor, queen } = await mentionWorkspace(page, context);
	state.detectMentions = true;
	await editor.fill('Queen Alys');
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		queen.id
	);
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain('cardMention');
	await editor.press('End');
	await editor.press('ArrowLeft');
	await content.getByRole('button', { name: 'Remove Card mention', exact: true }).click();
	await expect(editor).toHaveText('Queen Alys');
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(content.getByText('No Card mentions to review.', { exact: true })).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	await expect.poll(() => JSON.stringify(state.items[0].data)).not.toContain('cardMention');
	await page.reload();
	await expect(content).toContainText('Queen Alys');
	await expect(content.locator('[data-card-mention]')).toHaveCount(0);
});

test('ROS-013 disabled automatic linking supports explicit review, ambiguity selection, and dismissal', async ({
	page,
	context
}) => {
	const { state, content, editor, prince } = await mentionWorkspace(page, context);
	state.autoLinkingEnabled = false;
	state.detectMentions = true;
	await editor.fill('Silver');
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain('Silver');
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(
		content.getByRole('button', { name: 'Link to Queen Alys', exact: true })
	).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	await content.getByRole('button', { name: 'Link to Prince Ivo', exact: true }).click();
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		prince.id
	);
	await expect(editor.locator('[data-card-mention]')).toHaveText('Silver');
	await editor.fill('Queen Alys');
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await content.getByRole('button', { name: 'Dismiss Queen Alys', exact: true }).click();
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(content.getByText('No Card mentions to review.', { exact: true })).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	expect(state.detections.every((request) => request.mode === 'review')).toBe(true);
});

test('ROS-013 ignores a superseded response and exposes recoverable detection errors without losing text', async ({
	page,
	context
}) => {
	const { state, content, editor } = await mentionWorkspace(page, context);
	state.detectMentions = true;
	state.delayDetection = true;
	await editor.fill('Queen Alys');
	await expect.poll(() => !!state.releaseDetection).toBe(true);
	await editor.fill('Newer draft');
	state.releaseDetection?.();
	await expect.poll(() => state.detections.length).toBeGreaterThan(1);
	await expect(editor).toHaveText('Newer draft');
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	state.detectionFailure = 503;
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(content.getByRole('alert')).toContainText('Mention detection is unavailable.');
	await expect(content.getByRole('alert')).toContainText('Retry your review.');
	await expect(editor).toHaveText('Newer draft');
	state.detectionFailure = 0;
	await content.getByRole('button', { name: 'Review Card mentions', exact: true }).click();
	await expect(content.getByText('No Card mentions to review.', { exact: true })).toBeVisible();
	await expect(content.getByRole('alert')).toHaveCount(0);
});

test('ROS-013 automatic ambiguity requires a choice and selected mentions can be replaced explicitly', async ({
	page,
	context
}) => {
	const { state, content, editor, queen, prince } = await mentionWorkspace(page, context);
	state.detectMentions = true;
	await editor.fill('Silver');
	await expect(
		content.getByRole('button', { name: 'Link to Queen Alys', exact: true })
	).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(0);
	await content.getByRole('button', { name: 'Link to Queen Alys', exact: true }).click();
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		queen.id
	);
	await editor.press('End');
	await editor.press('ArrowLeft');
	await content.getByRole('button', { name: 'Replace Card mention', exact: true }).click();
	await expect(editor).toHaveText('@Silver');
	await editor.press('End');
	await editor.pressSequentially(' prince');
	await page.getByRole('option', { name: /Prince Ivo/ }).click();
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		prince.id
	);
	await expect.poll(() => JSON.stringify(state.items[0].data)).toContain(prince.id);
});

test('ROS-053 automatically saves block edits and preserves typing during acknowledgement', async ({
	page,
	context
}) => {
	const { state, opaque, content, editor } = await mentionWorkspace(page, context);
	let releaseWrite!: () => void;
	let writing = false;
	const pendingWrite = new Promise<void>((resolve) => {
		releaseWrite = resolve;
	});
	await page.route('**/content-blocks/**', async (route) => {
		if (route.request().method() === 'PATCH' && !writing) {
			writing = true;
			await pendingWrite;
		}
		await route.fallback();
	});
	await editor.fill('First automatic draft');
	await expect.poll(() => writing).toBe(true);
	await editor.fill('Newer typing while the first save is in flight');
	releaseWrite();
	await expect.poll(() => state.writes.length).toBe(2);
	await expect(content.getByText('Saved', { exact: true }).first()).toBeVisible();
	await expect(content.getByRole('alert')).toHaveCount(0);
	await expect(editor).toBeFocused();
	await expect(editor).toHaveText('Newer typing while the first save is in flight');
	expect(JSON.stringify(state.items[0].data)).toContain(
		'Newer typing while the first save is in flight'
	);
	expect(state.items[1]).toEqual(opaque);
	await page.reload();
	await expect(content).toContainText('Newer typing while the first save is in flight');
	expect(state.items[1]).toEqual(opaque);
});

test('ROS-012 inserts alias matches with keyboard and pointer, keeps mentions through failures and reloads, and navigates by ID', async ({
	page,
	context
}) => {
	const { state, world, queen, prince, opaque, content, editor, save } = await mentionWorkspace(
		page,
		context
	);
	await editor.fill('The queen met @Silver');
	await expect(page.getByRole('option', { name: /Silver queen/ })).toBeVisible();
	await editor.press('ArrowDown');
	await editor.press('Tab');
	await expect(editor.locator('[data-card-mention]')).toHaveAttribute(
		'data-card-mention',
		prince.id
	);
	await editor.pressSequentially('and @Queen');
	await page.getByRole('option', { name: /Queen Alys/ }).click();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(2);
	state.failure = 422;
	await save.click();
	await expect(content.getByRole('alert')).toContainText('The selected Card is unavailable.');
	await expect(editor.locator('[data-card-mention]')).toHaveCount(2);
	await page.reload();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(2);
	state.failure = 0;
	await save.click();
	await expect(content.getByRole('alert')).toContainText('Check your connection');
	state.failure = 412;
	await save.click();
	await expect(content.getByRole('button', { name: 'Apply draft to latest' })).toBeVisible();
	await expect(editor.locator('[data-card-mention]')).toHaveCount(2);
	await content.getByRole('button', { name: 'Apply draft to latest' }).click();
	await expect(editor).toHaveCount(0);
	const saved = JSON.stringify(state.items[0].data);
	expect(saved).toContain('cardMention');
	expect(saved).not.toContain('href');
	const payload = state.items[0].data.content as {
		content: { content: { type: string; attrs?: object }[] }[];
	};
	expect(payload.content[0].content.filter((node) => node.type === 'cardMention')).toEqual([
		{ type: 'cardMention', attrs: { cardId: prince.id, label: prince.name } },
		{ type: 'cardMention', attrs: { cardId: queen.id, label: queen.name } }
	]);
	expect(state.items[1]).toEqual(opaque);
	await page.reload();
	const link = content.getByRole('link', { name: 'Queen Alys, open Card' });
	await expect(link).toHaveAttribute('href', `/worlds/${world.id}/cards/${queen.id}`);
	expect(state.cardReads).toBe(0);
	await link.focus();
	await link.press('Enter');
	await expect(page).toHaveURL(new RegExp(`/cards/${queen.id}$`));
});

test('ROS-012 excludes code and URLs, ignores stale searches, and offers accessible retry and empty states on mobile', async ({
	page,
	context
}) => {
	await page.setViewportSize({ width: 360, height: 740 });
	const { state, content, editor } = await mentionWorkspace(page, context);
	const picker = page.getByRole('listbox', { name: 'Card mentions' });
	await editor.fill('email@example.test https://example.test/@Queen');
	await expect(picker).toHaveCount(0);
	await content.getByRole('button', { name: 'Code block', exact: true }).click();
	await editor.fill('@Queen');
	await expect(picker).toHaveCount(0);
	await content.getByRole('button', { name: 'Code block', exact: true }).click();
	await editor.fill('@slow');
	await expect.poll(() => state.queries).toContain('slow');
	await editor.fill('@Queen');
	await expect(page.getByRole('option', { name: /Queen Alys/ })).toBeVisible();
	state.releaseSlow?.();
	await expect(page.getByRole('option', { name: /Prince Ivo/ })).toHaveCount(0);
	const bounds = await page.locator('[data-mention-picker]').boundingBox();
	expect(bounds?.x).toBeGreaterThanOrEqual(0);
	expect((bounds?.x ?? 0) + (bounds?.width ?? 0)).toBeLessThanOrEqual(360);
	await editor.press('Escape');
	await expect(picker).toHaveCount(0);
	await expect(editor).toHaveText('@Queen');
	state.searchMode = 'offline';
	await editor.fill('@Silver');
	await expect(page.getByRole('alert')).toContainText('Unable to search Cards.');
	await expect(editor).toHaveText('@Silver');
	state.searchMode = 'normal';
	await page.getByRole('button', { name: 'Retry Card search' }).click();
	await expect(page.getByRole('option', { name: /Untyped/ })).toHaveCount(0);
	await expect(picker.getByRole('option')).toHaveCount(2);
	await editor.fill('@missing');
	await expect(page.getByText('No matching Cards in this World.')).toBeVisible();
	await editor.press('Escape');
	await editor.fill('@');
	await expect(page.getByText('Type a Card name or alias.')).toBeVisible();
	expect(state.queries).not.toContain('');
});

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

function worldPage(items: World[], nextCursor: string | null = null): WorldPage {
	return { items, nextCursor };
}

function makePreferences(
	worldId: string,
	overrides: Partial<WorldPreferences> = {}
): WorldPreferences {
	return {
		worldId,
		ai: {
			assistantEnabled: true,
			entityDetectionEnabled: true,
			autoLinkingEnabled: true
		},
		appearance: { colorMode: 'system', accentColor: null },
		updatedAt: '2026-01-02T12:00:00.000Z',
		version: 1,
		...overrides
	};
}

function preferenceHeaders(
	preferences: WorldPreferences,
	canUpdatePreferences = true
): Record<string, string> {
	return {
		etag: `"${preferences.version}"`,
		'x-rossete-can-update-preferences': String(canUpdatePreferences)
	};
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

async function readShellAppearance(page: Page): Promise<{ theme: string | null; primary: string }> {
	return page.evaluate(() => ({
		theme: document.documentElement.getAttribute('data-theme'),
		primary: document.documentElement.style.getPropertyValue('--rs-primary').trim()
	}));
}

function isWorldsApi(url: URL): boolean {
	return url.pathname.startsWith('/api/v1/worlds');
}

test('super-admin can create, switch, edit, soft-delete, and restore a World', async ({
	page,
	context
}) => {
	const session = await loginSuperAdmin(page, context);
	const suffix = uniqueSuffix();
	const originalName = `E2E World ${suffix}`;
	const updatedName = `E2E World Updated ${suffix}`;

	await page.goto('/worlds');
	await expect(page.getByRole('heading', { name: 'Worlds', level: 1 })).toBeVisible();

	await page.getByRole('button', { name: 'Create World' }).first().click();
	const createDialog = page.getByRole('dialog', { name: 'Create World' });
	await expect(createDialog).toBeVisible();
	await createDialog.getByLabel('World name').fill(originalName);
	await createDialog
		.getByLabel(/Description/)
		.fill('Created during Playwright lifecycle coverage.');
	await createDialog.getByLabel(/Genre/).fill('Science fiction');
	await createDialog.getByLabel('Color mode').selectOption('dark');
	await createDialog.getByLabel(/Accent color/).fill('#4A88A0');
	await createDialog.getByRole('button', { name: 'Create World' }).click();

	await expect(createDialog).toBeHidden();
	await expect(page.getByRole('status').filter({ hasText: 'created' })).toContainText(originalName);
	const listItem = page.locator('li').filter({ hasText: originalName });
	await expect(listItem).toBeVisible();
	await expect(listItem).toContainText('Science fiction');
	await expect(listItem).toContainText('#4A88A0');

	// Selecting the World from the shared context switcher navigates with its ID.
	const switcher = page.getByLabel('Active World', { exact: true });
	await expect(switcher.locator('option', { hasText: originalName })).toHaveCount(1);
	await switcher.selectOption({ label: originalName });
	await expect(page).toHaveURL(/\/worlds\/[0-9a-f-]{36}$/);
	const worldId = new URL(page.url()).pathname.split('/').pop() as string;
	await expect(page.getByRole('heading', { name: originalName, level: 1 })).toBeVisible();
	await expect(page.getByText('Selected World context')).toBeVisible();
	await expect(page.getByRole('definition').filter({ hasText: worldId })).toBeVisible();

	await page.getByRole('main').getByRole('link', { name: 'World settings' }).click();
	await expect(page).toHaveURL(new RegExp(`/worlds/${worldId}/settings$`));
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const nameInput = page.getByLabel('World name');
	await expect(nameInput).toHaveValue(originalName);
	await nameInput.fill(updatedName);
	await page.getByLabel(/Description/).fill('Updated description for the shared World.');
	await page.getByLabel('Color mode').selectOption('light');
	await page.getByLabel(/Accent color/).fill('#112233');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'saved' })).toBeVisible();
	await expect(nameInput).toHaveValue(updatedName);

	await page.getByRole('main').getByRole('link', { name: 'View World' }).click();
	await expect(page.getByRole('heading', { name: updatedName, level: 1 })).toBeVisible();
	await expect(page.getByText('Updated description for the shared World.')).toBeVisible();
	await expect(page.getByText('#112233')).toBeVisible();

	// Delete requires explicit confirmation explaining soft deletion.
	await page.getByRole('main').getByRole('link', { name: 'World settings' }).click();
	await page.getByRole('button', { name: 'Delete World' }).click();
	const deleteDialog = page.getByRole('dialog', { name: 'Delete World' });
	await expect(deleteDialog).toBeVisible();
	await expect(deleteDialog).toContainText('reversible soft deletion');
	await expect(deleteDialog).toContainText(
		'documents, Cards, authorship, and World references are kept intact'
	);
	await deleteDialog.getByRole('button', { name: 'Delete World' }).click();

	await expect(page).toHaveURL(/\/worlds\?view=deleted/);
	await expect(page.getByText('World deleted.')).toBeVisible();
	const deletedItem = page.locator('li').filter({ hasText: updatedName });
	await expect(deletedItem).toContainText('Deleted');
	await expect(
		deletedItem.getByRole('button', { name: `Restore World ${updatedName}` })
	).toBeVisible();

	await deletedItem.getByRole('button', { name: `Restore World ${updatedName}` }).click();
	await expect(page.getByRole('status').filter({ hasText: 'restored' })).toContainText(updatedName);
	await expect(deletedItem).toHaveCount(0);

	await page.getByRole('tab', { name: 'Active Worlds' }).click();
	const restoredItem = page.locator('li').filter({ hasText: updatedName });
	await expect(restoredItem).toBeVisible();
	await expect(restoredItem).not.toContainText('Deleted');

	// Keep the shared database tidy after exercising the full lifecycle.
	const latest = await page.request.get(`${API_ORIGIN}/api/v1/worlds/${worldId}`, {
		headers: { authorization: `Bearer ${session.token}` }
	});
	if (latest.ok()) {
		const latestWorld = (await latest.json()) as World;
		await page.request.delete(`${API_ORIGIN}/api/v1/worlds/${worldId}`, {
			headers: {
				authorization: `Bearer ${session.token}`,
				'if-match': `"${latestWorld.version}"`
			}
		});
	}
});

test('list supports loading, cursor pagination, search, empty, and deleted-list errors', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const aether = makeWorld({ name: 'Aether', id: '11111111-1111-4111-8111-111111111111' });
	const boron = makeWorld({
		name: 'Boron',
		id: '22222222-2222-4222-8222-222222222222',
		description: 'A second World.'
	});
	let deletedForbidden = true;
	let delayFirstList = true;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() !== 'GET') return route.continue();

			if (url.pathname === '/api/v1/worlds/deleted') {
				if (deletedForbidden) {
					return fulfillJson(route, 403, {
						code: 'forbidden',
						message: 'Deleted Worlds are only available to World owners.'
					});
				}
				return fulfillJson(route, 200, worldPage([]));
			}

			if (url.pathname === '/api/v1/worlds') {
				const limit = url.searchParams.get('limit');
				const query = url.searchParams.get('query');
				if (limit === '100') {
					return fulfillJson(route, 200, worldPage([aether, boron]));
				}
				if (delayFirstList && !query && !url.searchParams.get('cursor')) {
					delayFirstList = false;
					await new Promise((resolve) => setTimeout(resolve, 250));
				}
				if (query === 'missing') {
					return fulfillJson(route, 200, worldPage([]));
				}
				if (url.searchParams.get('cursor') === 'cursor-2') {
					return fulfillJson(route, 200, worldPage([boron]));
				}
				return fulfillJson(route, 200, worldPage([aether], 'cursor-2'));
			}
			return route.continue();
		}
	);

	await page.goto('/worlds');
	const main = page.getByRole('main');
	await expect(main.getByText('Loading Worlds…').first()).toBeVisible();
	await expect(main.locator('li').filter({ hasText: 'Aether' })).toBeVisible();
	await expect(main.getByText('Page 1')).toBeVisible();

	await main.getByRole('button', { name: 'Next' }).click();
	await expect(main.locator('li').filter({ hasText: 'Boron' })).toBeVisible();
	await expect(main.getByText('Page 2')).toBeVisible();
	await expect(page).toHaveURL(/cursor=cursor-2/);

	await main.getByRole('button', { name: 'Previous' }).click();
	await expect(main.locator('li').filter({ hasText: 'Aether' })).toBeVisible();
	await expect(main.getByText('Page 1')).toBeVisible();

	await main.getByLabel('Search Worlds').fill('missing');
	await main.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(main.getByRole('heading', { name: 'No Worlds match your search' })).toBeVisible();
	await main.getByRole('button', { name: 'Clear search' }).click();
	await expect(main.locator('li').filter({ hasText: 'Aether' })).toBeVisible();

	// Empty active list state.
	await page.unroute((url) => isWorldsApi(url));
	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const url = new URL(route.request().url());
			if (route.request().method() === 'GET' && url.pathname === '/api/v1/worlds/deleted') {
				return fulfillJson(route, 200, worldPage([]));
			}
			if (route.request().method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([]));
			}
			return route.continue();
		}
	);
	await main.getByRole('button', { name: 'Refresh' }).click();
	await expect(main.getByRole('heading', { name: 'No accessible Worlds yet' })).toBeVisible();
	await expect(main.getByRole('button', { name: 'Create World' }).first()).toBeVisible();

	// Deleted Worlds forbidden state offers a safe return to active Worlds.
	await page.unroute((url) => isWorldsApi(url));
	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() !== 'GET') return route.continue();
			if (url.pathname === '/api/v1/worlds/deleted') {
				return fulfillJson(route, 403, {
					code: 'forbidden',
					message: 'Deleted Worlds are only available to World owners.'
				});
			}
			if (url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([aether]));
			}
			return route.continue();
		}
	);
	await main.getByRole('tab', { name: 'Deleted Worlds' }).click();
	await expect(main.getByRole('heading', { name: 'Permission denied' })).toBeVisible();
	await expect(main.getByText('Deleted Worlds are only available to World owners.')).toBeVisible();
	await main.getByRole('button', { name: 'Back to active Worlds' }).click();
	await expect(main.locator('li').filter({ hasText: 'Aether' })).toBeVisible();
	deletedForbidden = false;
});

test('create validation, conflicts, service failures, and 401 keep the World draft', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	let submittedWorld: World | null = null;
	let postStep = 0;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(
					route,
					200,
					worldPage(
						submittedWorld && url.searchParams.get('limit') !== '100' ? [submittedWorld] : []
					)
				);
			}
			if (request.method() === 'POST' && url.pathname === '/api/v1/worlds') {
				postStep += 1;
				if (postStep === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{ field: 'name', message: 'The server rejected this World name.' },
							{ field: 'theme.accentColor', message: 'Accent color is not allowed by policy.' },
							{ field: 'theme.unknown', message: 'Unsupported theme setting.' }
						]
					});
				}
				if (postStep === 2) {
					return fulfillJson(route, 401, {
						code: 'unauthorized',
						message: 'Authentication required or account is inactive.'
					});
				}
				if (postStep === 3) {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'World service is temporarily unavailable. Try again shortly.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				const body = request.postDataJSON() as {
					name: string;
					description?: string;
					genre?: string;
					theme?: { colorMode?: string; accentColor?: string };
				};
				expect(body).toMatchObject({
					name: 'Draft World',
					description: 'A draft description',
					genre: 'Mystery',
					theme: { colorMode: 'dark', accentColor: '#4A88A0' }
				});
				submittedWorld = makeWorld({
					id: '33333333-3333-4333-8333-333333333333',
					name: body.name,
					description: body.description ?? null,
					genre: body.genre ?? null,
					theme: {
						colorMode:
							body.theme?.colorMode === 'light' ||
							body.theme?.colorMode === 'dark' ||
							body.theme?.colorMode === 'system'
								? body.theme.colorMode
								: undefined,
						accentColor: body.theme?.accentColor
					}
				});
				return fulfillJson(route, 201, submittedWorld, { etag: '"1"' });
			}
			return route.continue();
		}
	);

	await page.goto('/worlds');
	await page.getByRole('button', { name: 'Create World' }).first().click();
	const dialog = page.getByRole('dialog', { name: 'Create World' });
	const nameInput = dialog.getByLabel('World name');
	const descriptionInput = dialog.getByLabel(/Description/);
	const genreInput = dialog.getByLabel(/Genre/);
	const accentInput = dialog.getByLabel(/Accent color/);

	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog.getByText('World name is required.')).toBeVisible();

	await nameInput.fill('Draft World');
	await descriptionInput.fill('A draft description');
	await genreInput.fill('Mystery');
	await dialog.getByLabel('Color mode').selectOption('dark');
	await accentInput.fill('not-hex');
	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog.getByText('Use a 6-digit hex color such as #4A88A0.')).toBeVisible();
	await expect(nameInput).toHaveValue('Draft World');

	await accentInput.fill('#4A88A0');
	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog.getByText('The server rejected this World name.')).toBeVisible();
	await expect(dialog.getByText('Accent color is not allowed by policy.')).toBeVisible();
	await expect(dialog.getByRole('alert')).toContainText(
		'theme.unknown: Unsupported theme setting.'
	);
	await expect(nameInput).toHaveValue('Draft World');
	await expect(descriptionInput).toHaveValue('A draft description');
	await expect(genreInput).toHaveValue('Mystery');

	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog.getByRole('alert')).toContainText(
		'Authentication required or account is inactive.'
	);
	await expect(nameInput).toHaveValue('Draft World');

	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog.getByRole('alert')).toContainText(
		'World service is temporarily unavailable. Try again shortly. Try again in 5 seconds.'
	);
	await expect(nameInput).toHaveValue('Draft World');
	await expect(descriptionInput).toHaveValue('A draft description');

	await dialog.getByRole('button', { name: 'Create World' }).click();
	await expect(dialog).toBeHidden();
	await expect(page.getByRole('status').filter({ hasText: 'created' })).toContainText(
		'Draft World'
	);
	await expect(page.locator('li').filter({ hasText: 'Draft World' })).toBeVisible();
});

test('settings preserve drafts across validation and conflicts, copy drafts, and reload latest', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '44444444-4444-4444-8444-444444444444';
	const baseWorld = makeWorld({
		id: worldId,
		name: 'Initial Name',
		version: 2,
		updatedAt: '2026-02-01T10:00:00.000Z'
	});
	const serverLatest = makeWorld({
		id: worldId,
		name: 'Server Latest',
		description: 'Changed in another session.',
		version: 3,
		updatedAt: '2026-02-02T10:00:00.000Z'
	});
	const savedWorld = makeWorld({
		...serverLatest,
		name: 'After Reload',
		version: 4,
		updatedAt: '2026-02-03T10:00:00.000Z'
	});
	let patchStep = 0;
	let getStep = 0;
	let latest = baseWorld;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([latest]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
				getStep += 1;
				latest = getStep === 1 ? baseWorld : serverLatest;
				return fulfillJson(route, 200, latest, { etag: `"${latest.version}"` });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/preferences`) {
				const preferences = makePreferences(worldId, {
					version: latest.version,
					updatedAt: latest.updatedAt
				});
				return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
			}
			if (request.method() === 'PATCH' && url.pathname === `/api/v1/worlds/${worldId}`) {
				patchStep += 1;
				if (patchStep === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{ field: 'description', message: 'Description rejected by the server.' },
							{ field: 'unknown', message: 'Unexpected failure.' }
						]
					});
				}
				if (patchStep === 2) {
					expect(request.headers()['if-match']).toBe('"2"');
					return fulfillJson(
						route,
						412,
						{
							code: 'precondition_failed',
							message:
								'The World was modified by another request. Current version is 3. Reload and try again.'
						},
						{ etag: '"3"' }
					);
				}
				if (patchStep === 3) {
					expect(request.headers()['if-match']).toBe('"2"');
					return fulfillJson(
						route,
						412,
						{
							code: 'precondition_failed',
							message:
								'The World was modified by another request. Current version is 3. Reload and try again.'
						},
						{ etag: '"3"' }
					);
				}
				expect(request.headers()['if-match']).toBe('"3"');
				expect(request.headers()['content-type']).toContain('application/merge-patch+json');
				expect(request.postDataJSON()).toMatchObject({ name: 'After Reload' });
				if (patchStep === 4) {
					return fulfillJson(route, 409, {
						code: 'invalid_state',
						message: 'The World cannot be changed in its current state.'
					});
				}
				if (patchStep === 5) {
					return fulfillJson(route, 428, {
						code: 'precondition_required',
						message: 'A current World version is required. Reload and try again.'
					});
				}
				if (patchStep === 6) {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'World service is temporarily unavailable. Try again shortly.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				return fulfillJson(route, 200, savedWorld, { etag: '"4"' });
			}
			return route.continue();
		}
	);

	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await page.goto(`/worlds/${worldId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const nameInput = page.getByLabel('World name');
	const descriptionInput = page.getByLabel(/Description/);
	await expect(nameInput).toHaveValue('Initial Name');

	// Client validation keeps the draft.
	await nameInput.fill('');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('World name is required.')).toBeVisible();

	await nameInput.fill('Local Draft');
	await descriptionInput.fill('Draft description');
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('Description rejected by the server.')).toBeVisible();
	await expect(page.getByRole('alert')).toContainText('unknown: Unexpected failure.');
	await expect(nameInput).toHaveValue('Local Draft');
	await expect(descriptionInput).toHaveValue('Draft description');

	// Stale version conflict preserves the form and offers reload / keep / copy.
	await page.getByRole('button', { name: 'Save changes' }).click();
	const conflictAlert = page.getByRole('alert').filter({ hasText: 'modified by another request' });
	await expect(conflictAlert).toBeVisible();
	await expect(conflictAlert).toContainText('Your draft is still in the form.');
	await expect(nameInput).toHaveValue('Local Draft');
	await expect(descriptionInput).toHaveValue('Draft description');

	await conflictAlert.getByRole('button', { name: 'Keep my draft' }).click();
	await expect(conflictAlert).toBeHidden();
	await expect(nameInput).toHaveValue('Local Draft');

	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(conflictAlert).toBeVisible();
	await conflictAlert.getByRole('button', { name: 'Copy draft' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'Draft copied' })).toBeVisible();
	const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
	expect(clipboardText).toContain('Local Draft');
	expect(clipboardText).toContain('Draft description');

	await conflictAlert.getByRole('button', { name: 'Reload latest version' }).click();
	await expect(nameInput).toHaveValue('Server Latest');
	await expect(descriptionInput).toHaveValue('Changed in another session.');
	await expect(
		page.getByRole('status').filter({ hasText: 'Latest World version loaded' })
	).toBeVisible();

	await nameInput.fill('After Reload');
	await page.getByRole('button', { name: 'Save changes' }).click();
	const stateConflict = page
		.getByRole('alert')
		.filter({ hasText: 'cannot be changed in its current state' });
	await expect(stateConflict).toBeVisible();
	await expect(nameInput).toHaveValue('After Reload');
	await stateConflict.getByRole('button', { name: 'Keep my draft' }).click();

	await page.getByRole('button', { name: 'Save changes' }).click();
	const preconditionAlert = page
		.getByRole('alert')
		.filter({ hasText: 'A current World version is required' });
	await expect(preconditionAlert).toBeVisible();
	await expect(nameInput).toHaveValue('After Reload');
	await preconditionAlert.getByRole('button', { name: 'Keep my draft' }).click();

	// Unavailable service keeps the draft and never reports a successful save.
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByRole('alert')).toContainText(
		'World service is temporarily unavailable. Try again shortly. Try again in 5 seconds.'
	);
	await expect(nameInput).toHaveValue('After Reload');
	await expect(page.getByRole('status').filter({ hasText: 'World settings saved' })).toHaveCount(0);

	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'World settings saved' })).toBeVisible();
	await expect(nameInput).toHaveValue('After Reload');
});

test('non-owner sees no delete confirmation, keeps draft on 403, and gets a safe deleted-list denial', async ({
	page,
	context
}) => {
	const superSession = await loginSuperAdmin(page, context);
	const unique = uniqueSuffix();
	const email = `worlds-e2e-${unique}@example.com`;
	const password = 'valid-password-123';
	let createdAccountId: string | null = null;

	try {
		const createResponse = await page.request.post(`${API_ORIGIN}/api/v1/admin/accounts`, {
			headers: { authorization: `Bearer ${superSession.token}` },
			data: {
				email,
				displayName: `Worlds Viewer ${unique}`,
				initialPassword: password,
				platformRole: 'user',
				status: 'active'
			}
		});
		expect(createResponse.status(), await createResponse.text()).toBe(201);
		const account = (await createResponse.json()) as { id: string };
		createdAccountId = account.id;
		const memberSession = await apiLogin(page.request, email, password);
		await useToken(context, memberSession.token);

		const worldId = '55555555-5555-4555-8555-555555555555';
		const otherOwnersWorld = makeWorld({
			id: worldId,
			name: 'Shared World',
			ownerAccountId: '66666666-6666-4666-8666-666666666666',
			version: 1
		});
		let canUpdatePreferences = false;

		await page.route(
			(url) => isWorldsApi(url),
			async (route) => {
				const request = route.request();
				const url = new URL(request.url());
				if (request.method() === 'GET' && url.pathname === '/api/v1/worlds/deleted') {
					return fulfillJson(route, 403, {
						code: 'forbidden',
						message: 'Deleted Worlds are only available to World owners.'
					});
				}
				if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
					return fulfillJson(route, 200, worldPage([otherOwnersWorld]));
				}
				if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
					return fulfillJson(route, 200, otherOwnersWorld, { etag: '"1"' });
				}
				if (
					request.method() === 'GET' &&
					url.pathname === `/api/v1/worlds/${worldId}/preferences`
				) {
					const preferences = makePreferences(worldId, { version: 1 });
					return fulfillJson(
						route,
						200,
						preferences,
						preferenceHeaders(preferences, canUpdatePreferences)
					);
				}
				if (request.method() === 'PATCH' && url.pathname === `/api/v1/worlds/${worldId}`) {
					return fulfillJson(route, 403, {
						code: 'forbidden',
						message: 'You do not have permission to update this World.'
					});
				}
				return route.continue();
			}
		);

		await page.goto('/worlds');
		const main = page.getByRole('main');
		const listItem = main.locator('li').filter({ hasText: 'Shared World' });
		await expect(listItem).toBeVisible();
		await expect(main.getByRole('button', { name: 'Delete World Shared World' })).toHaveCount(0);

		await listItem.getByRole('link', { name: 'Open World' }).click();
		await expect(page.getByRole('heading', { name: 'Shared World', level: 1 })).toBeVisible();
		await page.getByRole('main').getByRole('link', { name: 'World settings' }).click();
		await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
		await expect(
			page.getByText('Only the World owner can delete or restore this World.')
		).toBeVisible();
		await expect(page.getByRole('heading', { name: 'Delete World' })).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Delete World' })).toHaveCount(0);
		const nameInput = page.getByLabel('World name');
		await nameInput.fill('Viewer Draft');
		await page.getByRole('button', { name: 'Save changes' }).click();
		await expect(page.getByRole('alert')).toContainText(
			'You do not have permission to update this World.'
		);
		await expect(nameInput).toHaveValue('Viewer Draft');
		await expect(page.getByRole('status').filter({ hasText: 'saved' })).toHaveCount(0);

		const preferencesSection = page.locator('section[aria-labelledby="preferences-heading"]');
		await expect(
			preferencesSection.getByText(
				'You can view these preferences, but only World owners and World admins can change them.'
			)
		).toBeVisible();
		await expect(preferencesSection.getByRole('button', { name: 'Save preferences' })).toHaveCount(
			0
		);
		await expect(preferencesSection.getByRole('button', { name: 'Reset to defaults' })).toHaveCount(
			0
		);

		// World admins are recognized through the server capability header even when
		// they are not the World owner, without exposing role data in the resource schema.
		canUpdatePreferences = true;
		await page.reload();
		await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
		await expect(
			page
				.locator('section[aria-labelledby="preferences-heading"]')
				.getByRole('button', { name: 'Save preferences' })
		).toBeVisible();
		await expect(
			page
				.locator('section[aria-labelledby="preferences-heading"]')
				.getByRole('button', { name: 'Reset to defaults' })
		).toBeVisible();

		await page.goto('/worlds');
		await page.getByRole('tab', { name: 'Deleted Worlds' }).click();
		await expect(page.getByRole('heading', { name: 'Permission denied' })).toBeVisible();
		await expect(
			page.getByText('Deleted Worlds are only available to World owners.')
		).toBeVisible();
		await page.getByRole('button', { name: 'Back to active Worlds' }).click();
		await expect(page.locator('li').filter({ hasText: 'Shared World' })).toBeVisible();
	} finally {
		if (createdAccountId) {
			await page.request.delete(`${API_ORIGIN}/api/v1/admin/accounts/${createdAccountId}`, {
				headers: { authorization: `Bearer ${superSession.token}` },
				data: { reason: 'Worlds e2e cleanup' }
			});
		}
	}
});

test('list delete and restore require confirmation, send If-Match, and handle stale versions', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = '77777777-7777-4777-8777-777777777777';
	let current = makeWorld({ id: worldId, name: 'Delete Flow', version: 2 });
	let listedDeleted = false;
	let deleteAttempts = 0;
	let restoreAttempts = 0;
	const deleteGate: { release: (() => void) | null } = { release: null };

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds/deleted') {
				return fulfillJson(
					route,
					200,
					worldPage(
						listedDeleted
							? [
									{
										...current,
										status: 'deleted',
										deletedAt: '2026-03-01T10:00:00.000Z'
									}
								]
							: []
					)
				);
			}
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage(listedDeleted ? [] : [current]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
				current = makeWorld({
					id: worldId,
					name: 'Delete Flow',
					description: 'Latest server copy.',
					version: 3
				});
				return fulfillJson(route, 200, current, { etag: '"3"' });
			}
			if (request.method() === 'DELETE' && url.pathname === `/api/v1/worlds/${worldId}`) {
				deleteAttempts += 1;
				if (deleteAttempts === 1) {
					expect(request.headers()['if-match']).toBe('"2"');
					return fulfillJson(
						route,
						412,
						{
							code: 'precondition_failed',
							message: 'The World was modified by another request. Reload and try again.'
						},
						{ etag: '"3"' }
					);
				}
				expect(request.headers()['if-match']).toBe('"3"');
				await new Promise<void>((resolve) => {
					deleteGate.release = resolve;
				});
				listedDeleted = true;
				return route.fulfill({ status: 204 });
			}
			if (request.method() === 'POST' && url.pathname === `/api/v1/worlds/${worldId}/restore`) {
				restoreAttempts += 1;
				if (restoreAttempts === 1) {
					expect(request.headers()['if-match']).toBe('"3"');
					return fulfillJson(route, 409, {
						code: 'invalid_state',
						message: 'Only deleted Worlds can be restored.'
					});
				}
				expect(request.headers()['if-match']).toBe('"3"');
				listedDeleted = false;
				current = { ...current, status: 'active', deletedAt: null, version: 4 };
				return fulfillJson(route, 200, current, { etag: '"4"' });
			}
			return route.continue();
		}
	);

	await page.goto('/worlds');
	const main = page.getByRole('main');
	const item = main.locator('li').filter({ hasText: 'Delete Flow' });
	await expect(item).toBeVisible();
	await main.getByRole('button', { name: 'Delete World Delete Flow' }).click();
	const deleteDialog = page.getByRole('dialog', { name: 'Delete World' });
	await expect(deleteDialog).toContainText('reversible soft deletion');
	await expect(deleteDialog).toContainText('documents, Cards, authorship, and World references');

	await deleteDialog.getByRole('button', { name: 'Delete World' }).click();
	await expect(deleteDialog.getByRole('alert')).toContainText('modified by another request');
	await expect(item).toBeVisible();
	await deleteDialog.getByRole('button', { name: 'Reload latest version' }).click();
	await expect(deleteDialog.getByRole('status')).toContainText('Latest version loaded (version 3)');
	await expect(deleteDialog.getByRole('button', { name: 'Delete World' })).toBeEnabled();

	const deletePromise = deleteDialog.getByRole('button', { name: 'Delete World' }).click();
	await expect(deleteDialog.getByRole('button', { name: 'Deleting…' })).toBeDisabled();
	// No optimistic removal while the server request is still pending.
	await expect(item).toBeVisible();
	await expect.poll(() => deleteGate.release !== null).toBe(true);
	deleteGate.release?.();
	await deletePromise;
	await expect(deleteDialog).toBeHidden();
	await expect(main.getByRole('status').filter({ hasText: 'deleted' })).toContainText(
		'Its content is retained'
	);
	await expect(main.getByRole('heading', { name: 'No accessible Worlds yet' })).toBeVisible();

	await main.getByRole('tab', { name: 'Deleted Worlds' }).click();
	const deletedItem = main.locator('li').filter({ hasText: 'Delete Flow' });
	await expect(deletedItem).toContainText('Deleted');
	await deletedItem.getByRole('button', { name: 'Restore World Delete Flow' }).click();
	await expect(main.getByRole('alert')).toContainText('Only deleted Worlds can be restored.');
	await expect(main.getByRole('button', { name: 'Refresh list' })).toBeVisible();

	await deletedItem.getByRole('button', { name: 'Restore World Delete Flow' }).click();
	await expect(main.getByRole('status').filter({ hasText: 'restored' })).toContainText(
		'Delete Flow'
	);
	await expect(main.getByRole('heading', { name: 'No deleted Worlds' })).toBeVisible();
});

test('service errors, network failures, empty state, and 404 World routes are recoverable', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const missingId = '88888888-8888-4888-8888-888888888888';
	const world = makeWorld({ name: 'Recovered World' });
	let mode: 'unavailable' | 'network' | 'ok' | 'empty' = 'unavailable';

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (url.pathname === `/api/v1/worlds/${missingId}`) {
				return fulfillJson(route, 404, {
					code: 'world_not_found',
					message: 'World was not found.'
				});
			}
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				if (mode === 'unavailable') {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'World service is temporarily unavailable. Try again shortly.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				if (mode === 'network') {
					return route.abort('failed');
				}
				if (mode === 'empty') {
					return fulfillJson(route, 200, worldPage([]));
				}
				return fulfillJson(route, 200, worldPage([world]));
			}
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds/deleted') {
				return fulfillJson(route, 200, worldPage([]));
			}
			return route.continue();
		}
	);

	await page.goto('/worlds');
	const main = page.getByRole('main');
	const serviceAlert = main.getByRole('alert').filter({
		hasText: 'World service temporarily unavailable'
	});
	await expect(serviceAlert).toBeVisible();
	await expect(serviceAlert).toContainText('Try again in 5 seconds.');
	await expect(serviceAlert.getByRole('button', { name: 'Retry' })).toBeVisible();

	mode = 'network';
	await serviceAlert.getByRole('button', { name: 'Retry' }).click();
	const networkAlert = main.getByRole('alert').filter({ hasText: 'Connection problem' });
	await expect(networkAlert).toBeVisible();
	await expect(networkAlert).toContainText('Unable to reach the World service.');

	mode = 'ok';
	await networkAlert.getByRole('button', { name: 'Retry' }).click();
	await expect(main.locator('li').filter({ hasText: 'Recovered World' })).toBeVisible();
	await expect(main.getByRole('alert')).toHaveCount(0);

	mode = 'empty';
	await main.getByRole('button', { name: 'Refresh' }).click();
	await expect(main.getByRole('heading', { name: 'No accessible Worlds yet' })).toBeVisible();

	await page.goto(`/worlds/${missingId}`);
	const detailAlert = main.getByRole('alert').filter({ hasText: 'World not found' });
	await expect(detailAlert).toBeVisible();
	await expect(detailAlert).toContainText(
		'The World may have been deleted or your access may have changed.'
	);
	await expect(detailAlert.getByRole('link', { name: 'Back to Worlds' })).toBeVisible();
	await expect(page.getByText('Recovered World')).toHaveCount(0);

	await page.goto(`/worlds/${missingId}/settings`);
	const settingsAlert = main.getByRole('alert').filter({ hasText: 'World not found' });
	await expect(settingsAlert).toBeVisible();
	await expect(settingsAlert.getByRole('link', { name: 'Back to Worlds' })).toBeVisible();
});

test('preferences preview drafts, apply appearance after save, and confirm reset defaults', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await page.emulateMedia({ colorScheme: 'light' });

	const worldId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
	const ownerAccountId = '99999999-9999-4999-8999-999999999999';
	let world = makeWorld({
		id: worldId,
		ownerAccountId,
		name: 'Preference World',
		version: 2
	});
	let preferences = makePreferences(worldId, { version: 2 });
	const patches: unknown[] = [];
	let deleteAttempts = 0;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([world]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
				return fulfillJson(route, 200, world, { etag: `"${world.version}"` });
			}
			if (url.pathname === `/api/v1/worlds/${worldId}/preferences`) {
				if (request.method() === 'GET') {
					return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
				}
				if (request.method() === 'PATCH') {
					expect(request.headers()['if-match']).toBe(`"${preferences.version}"`);
					expect(request.headers()['content-type']).toContain('application/merge-patch+json');
					patches.push(request.postDataJSON());
					world = { ...world, version: preferences.version + 1 };
					preferences = makePreferences(worldId, {
						version: world.version,
						updatedAt: '2026-01-03T12:00:00.000Z',
						ai: {
							assistantEnabled: false,
							entityDetectionEnabled: true,
							autoLinkingEnabled: true
						},
						appearance: { colorMode: 'dark', accentColor: '#112233' }
					});
					return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
				}
				if (request.method() === 'DELETE') {
					deleteAttempts += 1;
					expect(request.headers()['if-match']).toBe(`"${preferences.version}"`);
					if (deleteAttempts === 1) {
						return fulfillJson(
							route,
							503,
							{
								code: 'service_unavailable',
								message: 'World service is temporarily unavailable. Try again shortly.',
								retryAfterSeconds: 5
							},
							{ 'retry-after': '5' }
						);
					}
					if (deleteAttempts === 2) {
						world = { ...world, version: preferences.version + 1 };
						preferences = makePreferences(worldId, {
							version: world.version,
							updatedAt: '2026-01-04T12:00:00.000Z'
						});
					}
					return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
				}
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const preferencesSection = page.locator('section[aria-labelledby="preferences-heading"]');
	await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();

	const systemRadio = preferencesSection.getByRole('radio', { name: /System/ });
	const darkRadio = preferencesSection.getByRole('radio', { name: /Dark/ });
	const assistantCheckbox = preferencesSection.getByRole('checkbox', {
		name: /Contextual AI assistant/
	});
	const accentInput = preferencesSection.getByLabel(/Custom accent/);
	const preview = preferencesSection.getByRole('img', { name: /Appearance preview/ });
	const saveButton = preferencesSection.getByRole('button', { name: 'Save preferences' });
	const resetButton = preferencesSection.getByRole('button', { name: 'Reset to defaults' });

	// Defaults come from the server representation, not zero-value form inference.
	await expect(systemRadio).toBeChecked();
	await expect(assistantCheckbox).toBeChecked();
	await expect(accentInput).toHaveValue('');
	await expect(preview).toHaveAttribute('data-preview-theme', 'system');
	await expect(preview).toHaveAttribute('data-preview-dirty', 'false');
	await expect.poll(async () => (await readShellAppearance(page)).theme).toBe('light');

	// Client validation keeps the draft and does not apply it to the active shell.
	await darkRadio.check({ force: true });
	await assistantCheckbox.uncheck();
	await accentInput.fill('nothex');
	await saveButton.click();
	await expect(
		preferencesSection.getByText('Use a six-digit hex color such as #4A88A0.')
	).toBeVisible();
	await expect(darkRadio).toBeChecked();
	await expect(assistantCheckbox).not.toBeChecked();
	await expect(accentInput).toHaveValue('nothex');
	expect(patches).toHaveLength(0);
	expect(await readShellAppearance(page)).toEqual({ theme: 'light', primary: '' });

	await accentInput.fill('#112233');
	await expect(preview).toHaveAttribute('data-preview-theme', 'dark');
	await expect(preview).toHaveAttribute('data-preview-dirty', 'true');
	await expect(preview).toHaveAttribute('aria-label', /with accent #112233 \(unsaved preview\)/);
	expect(await readShellAppearance(page)).toEqual({ theme: 'light', primary: '' });

	await saveButton.click();
	await expect(
		preferencesSection.getByRole('status').filter({ hasText: 'World preferences saved' })
	).toBeVisible();
	expect(patches).toEqual([
		{
			ai: { assistantEnabled: false },
			appearance: { colorMode: 'dark', accentColor: '#112233' }
		}
	]);
	await expect(preview).toHaveAttribute('data-preview-dirty', 'false');
	await expect(preview).toHaveAttribute('data-preview-theme', 'dark');
	await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();
	await expect.poll(() => readShellAppearance(page)).toEqual({ theme: 'dark', primary: '#112233' });

	await resetButton.click();
	const resetDialog = page.getByRole('dialog', { name: 'Reset preferences to defaults' });
	await expect(resetDialog).toBeVisible();
	await expect(resetDialog).toContainText('removes the World');
	await expect(resetDialog).toContainText(
		'Contextual AI assistant, Entity Detection, and Auto-linking'
	);
	await resetDialog.getByRole('button', { name: 'Cancel' }).click();
	await expect(resetDialog).toBeHidden();
	await expect(darkRadio).toBeChecked();
	await expect(assistantCheckbox).not.toBeChecked();
	await expect.poll(() => readShellAppearance(page)).toEqual({ theme: 'dark', primary: '#112233' });

	await resetButton.click();
	await expect(resetDialog).toBeVisible();
	await resetDialog.getByRole('button', { name: 'Reset preferences' }).click();
	await expect(resetDialog.getByRole('alert')).toContainText(
		'World service is temporarily unavailable. Try again shortly. Try again in 5 seconds.'
	);
	await expect(resetDialog).toBeVisible();
	await expect(darkRadio).toBeChecked();
	await expect(assistantCheckbox).not.toBeChecked();
	await resetDialog.getByRole('button', { name: 'Reset preferences' }).click();
	await expect(resetDialog).toBeHidden();
	await expect(
		preferencesSection
			.getByRole('status')
			.filter({ hasText: 'World preferences reset to defaults' })
	).toBeVisible();
	await expect(systemRadio).toBeChecked();
	await expect(assistantCheckbox).toBeChecked();
	await expect(accentInput).toHaveValue('');
	await expect(preview).toHaveAttribute('data-preview-theme', 'system');
	await expect(preview).toHaveAttribute('data-preview-dirty', 'false');
	await expect.poll(() => readShellAppearance(page)).toEqual({ theme: 'light', primary: '' });

	// Reset is idempotent and reports that defaults were already in effect.
	await resetButton.click();
	await resetDialog.getByRole('button', { name: 'Reset preferences' }).click();
	await expect(resetDialog).toBeHidden();
	await expect(
		preferencesSection
			.getByRole('status')
			.filter({ hasText: 'World preferences are already at defaults.' })
	).toBeVisible();
	expect(deleteAttempts).toBe(3);
});

test('preferences preserve drafts across conflicts and outages, copy drafts, and reload latest', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await page.emulateMedia({ colorScheme: 'light' });

	const worldId = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
	let world = makeWorld({ id: worldId, name: 'Preference Conflict', version: 2 });
	const initialPreferences = makePreferences(worldId, { version: 2 });
	const latestPreferences = makePreferences(worldId, {
		version: 3,
		updatedAt: '2026-01-05T12:00:00.000Z',
		ai: {
			assistantEnabled: false,
			entityDetectionEnabled: true,
			autoLinkingEnabled: true
		},
		appearance: { colorMode: 'light', accentColor: null }
	});
	const savedPreferences = makePreferences(worldId, {
		version: 4,
		updatedAt: '2026-01-06T12:00:00.000Z',
		ai: latestPreferences.ai,
		appearance: { colorMode: 'light', accentColor: '#334455' }
	});
	let serveLatestPreferences = false;
	let patchStep = 0;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([world]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
				return fulfillJson(route, 200, world, { etag: `"${world.version}"` });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}/preferences`) {
				const preferences = serveLatestPreferences ? latestPreferences : initialPreferences;
				return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
			}
			if (
				request.method() === 'PATCH' &&
				url.pathname === `/api/v1/worlds/${worldId}/preferences`
			) {
				patchStep += 1;
				const expectedEtag = patchStep <= 5 ? '"2"' : '"3"';
				expect(request.headers()['if-match']).toBe(expectedEtag);
				if (patchStep === 1) {
					return fulfillJson(route, 422, {
						code: 'validation_error',
						message: 'Request validation failed.',
						fieldErrors: [
							{
								field: 'appearance.accentColor',
								message: 'Accent color is not allowed by policy.'
							},
							{ field: 'appearance.unknown', message: 'Unsupported preference field.' }
						]
					});
				}
				if (patchStep === 2) {
					return fulfillJson(
						route,
						503,
						{
							code: 'service_unavailable',
							message: 'World service is temporarily unavailable. Try again shortly.',
							retryAfterSeconds: 5
						},
						{ 'retry-after': '5' }
					);
				}
				if (patchStep === 3) {
					return route.abort('failed');
				}
				if (patchStep === 4 || patchStep === 5) {
					serveLatestPreferences = true;
					return fulfillJson(
						route,
						412,
						{
							code: 'precondition_failed',
							message:
								'The World preferences were modified by another request. Current version is 3. Reload and try again.'
						},
						{ etag: '"3"' }
					);
				}
				expect(request.postDataJSON()).toEqual({
					appearance: { accentColor: '#334455' }
				});
				world = { ...world, version: 4 };
				return fulfillJson(route, 200, savedPreferences, preferenceHeaders(savedPreferences));
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const preferencesSection = page.locator('section[aria-labelledby="preferences-heading"]');
	await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();
	const autoLinkingCheckbox = preferencesSection.getByRole('checkbox', { name: /Auto-linking/ });
	const assistantCheckbox = preferencesSection.getByRole('checkbox', {
		name: /Contextual AI assistant/
	});
	const accentInput = preferencesSection.getByLabel(/Custom accent/);
	const saveButton = preferencesSection.getByRole('button', { name: 'Save preferences' });

	await autoLinkingCheckbox.uncheck();
	await accentInput.fill('#112233');

	// Field-level 422 keeps the draft and surfaces unmapped field errors generally.
	await saveButton.click();
	await expect(
		preferencesSection.getByText('Accent color is not allowed by policy.')
	).toBeVisible();
	await expect(preferencesSection.getByRole('alert')).toContainText(
		'appearance.unknown: Unsupported preference field.'
	);
	await expect(autoLinkingCheckbox).not.toBeChecked();
	await expect(accentInput).toHaveValue('#112233');

	// Unavailable and network failures retain drafts and never report success.
	await saveButton.click();
	await expect(preferencesSection.getByRole('alert')).toContainText(
		'World service is temporarily unavailable. Try again shortly. Try again in 5 seconds.'
	);
	await expect(autoLinkingCheckbox).not.toBeChecked();
	await expect(accentInput).toHaveValue('#112233');
	await saveButton.click();
	await expect(preferencesSection.getByRole('alert')).toContainText(
		'Unable to reach the World service. Check your connection and try again.'
	);
	await expect(autoLinkingCheckbox).not.toBeChecked();
	await expect(accentInput).toHaveValue('#112233');
	await expect(
		preferencesSection.getByRole('status').filter({ hasText: 'World preferences saved' })
	).toHaveCount(0);

	// Stale writes keep the draft and offer copy/reload rather than overwriting it.
	await saveButton.click();
	const conflictAlert = preferencesSection
		.getByRole('alert')
		.filter({ hasText: 'modified by another request' });
	await expect(conflictAlert).toBeVisible();
	await expect(conflictAlert).toContainText('Your preference draft is still in the form.');
	await expect(autoLinkingCheckbox).not.toBeChecked();
	await expect(accentInput).toHaveValue('#112233');
	await conflictAlert.getByRole('button', { name: 'Copy preference draft' }).click();
	await expect(
		preferencesSection.getByRole('status').filter({ hasText: 'Preference draft copied' })
	).toBeVisible();
	const clipboardText = await page.evaluate(() => navigator.clipboard.readText());
	expect(clipboardText).toContain('"autoLinkingEnabled": false');
	expect(clipboardText).toContain('"accentColor": "#112233"');
	await conflictAlert.getByRole('button', { name: 'Keep my draft' }).click();
	await expect(conflictAlert).toBeHidden();
	await expect(autoLinkingCheckbox).not.toBeChecked();

	await saveButton.click();
	await expect(conflictAlert).toBeVisible();
	await conflictAlert.getByRole('button', { name: 'Reload latest preferences' }).click();
	await expect(
		preferencesSection.getByRole('status').filter({ hasText: 'Latest preferences loaded' })
	).toBeVisible();
	await expect(preferencesSection.getByRole('radio', { name: /Light/ })).toBeChecked();
	await expect(assistantCheckbox).not.toBeChecked();
	await expect(autoLinkingCheckbox).toBeChecked();
	await expect(accentInput).toHaveValue('');

	await accentInput.fill('#334455');
	await saveButton.click();
	await expect(
		preferencesSection.getByRole('status').filter({ hasText: 'World preferences saved' })
	).toBeVisible();
	await expect
		.poll(() => readShellAppearance(page))
		.toEqual({ theme: 'light', primary: '#334455' });
	expect(patchStep).toBe(6);
});

test('preferences show unavailable retry state and safe server permission fallback', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const worldId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
	const world = makeWorld({ id: worldId, name: 'Preference Access', version: 2 });
	const preferences = makePreferences(worldId, { version: 2 });
	let preferencesUnavailable = true;
	let preferencePatchAttempts = 0;

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([world]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${worldId}`) {
				return fulfillJson(route, 200, world, { etag: '"2"' });
			}
			if (url.pathname === `/api/v1/worlds/${worldId}/preferences`) {
				if (request.method() === 'GET') {
					if (preferencesUnavailable) {
						return fulfillJson(
							route,
							503,
							{
								code: 'service_unavailable',
								message: 'World service is temporarily unavailable. Try again shortly.',
								retryAfterSeconds: 5
							},
							{ 'retry-after': '5' }
						);
					}
					return fulfillJson(route, 200, preferences, preferenceHeaders(preferences));
				}
				if (request.method() === 'PATCH') {
					preferencePatchAttempts += 1;
					expect(request.headers()['if-match']).toBe('"2"');
					return fulfillJson(route, 403, {
						code: 'forbidden',
						message: 'You do not have permission to update preferences for this World.'
					});
				}
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${worldId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const preferencesSection = page.locator('section[aria-labelledby="preferences-heading"]');
	await expect(preferencesSection.getByRole('alert')).toContainText(
		'World service is temporarily unavailable'
	);
	await expect(preferencesSection.getByRole('button', { name: 'Save preferences' })).toHaveCount(0);
	await expect(
		preferencesSection.getByRole('link', { name: 'Back to active Worlds' })
	).toBeVisible();

	preferencesUnavailable = false;
	await preferencesSection.getByRole('button', { name: 'Retry' }).click();
	await expect(preferencesSection.getByRole('button', { name: 'Save preferences' })).toBeVisible();
	await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();
	await expect.poll(async () => (await readShellAppearance(page)).theme).not.toBeNull();

	// Server authorization remains authoritative even when the capability header allows edits.
	await preferencesSection.getByLabel(/Custom accent/).fill('#445566');
	await preferencesSection.getByRole('button', { name: 'Save preferences' }).click();
	await expect(preferencesSection.getByRole('alert')).toContainText(
		'You do not have permission to update preferences for this World.'
	);
	await expect(preferencesSection.getByRole('button', { name: 'Save preferences' })).toHaveCount(0);
	await expect(preferencesSection.getByRole('button', { name: 'Reset to defaults' })).toHaveCount(
		0
	);
	await expect(
		preferencesSection.getByText(
			'You do not have permission to change preferences for this World. The effective settings are unavailable for editing.'
		)
	).toBeVisible();
	expect(preferencePatchAttempts).toBe(1);
});

test('preferences show deleted and not-found states without controls', async ({
	page,
	context
}) => {
	await loginSuperAdmin(page, context);
	const deletedId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
	const missingPreferencesId = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee';
	const deletedWorld = makeWorld({
		id: deletedId,
		name: 'Deleted Preference World',
		status: 'deleted',
		deletedAt: '2026-03-01T10:00:00.000Z',
		version: 2
	});
	const activeWorld = makeWorld({
		id: missingPreferencesId,
		name: 'Missing Preference World',
		version: 2
	});

	await page.route(
		(url) => isWorldsApi(url),
		async (route) => {
			const request = route.request();
			const url = new URL(request.url());
			if (request.method() === 'GET' && url.pathname === '/api/v1/worlds') {
				return fulfillJson(route, 200, worldPage([activeWorld]));
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${deletedId}`) {
				return fulfillJson(route, 200, deletedWorld, { etag: '"2"' });
			}
			if (request.method() === 'GET' && url.pathname === `/api/v1/worlds/${missingPreferencesId}`) {
				return fulfillJson(route, 200, activeWorld, { etag: '"2"' });
			}
			if (request.method() === 'GET' && url.pathname.endsWith('/preferences')) {
				return fulfillJson(route, 404, {
					code: 'world_not_found',
					message: 'World was not found.'
				});
			}
			return route.continue();
		}
	);

	await page.goto(`/worlds/${deletedId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const deletedSection = page.locator('section[aria-labelledby="preferences-heading"]');
	await expect(deletedSection).toContainText(
		'Preferences are unavailable because this World is deleted.'
	);
	await expect(deletedSection.getByRole('button', { name: 'Save preferences' })).toHaveCount(0);
	await expect(deletedSection.getByRole('button', { name: 'Reset to defaults' })).toHaveCount(0);

	await page.goto(`/worlds/${missingPreferencesId}/settings`);
	await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
	const missingSection = page.locator('section[aria-labelledby="preferences-heading"]');
	await expect(missingSection.getByRole('alert')).toContainText('World not found');
	await expect(missingSection.getByRole('link', { name: 'Back to active Worlds' })).toBeVisible();
	await expect(missingSection.getByRole('button', { name: 'Retry' })).toHaveCount(0);
	await expect(missingSection.getByRole('button', { name: 'Save preferences' })).toHaveCount(0);
});

test('super-admin can view, update, persist, switch shell light theme, and reset World preferences against backend', async ({
	page,
	context
}) => {
	const session = await loginSuperAdmin(page, context);
	const suffix = uniqueSuffix();
	const createRes = await page.request.post(`${API_ORIGIN}/api/v1/worlds`, {
		headers: { authorization: `Bearer ${session.token}` },
		data: {
			name: `E2E Prefs ${suffix}`,
			description: 'Real-backend ROS-003 verification.'
		}
	});
	expect(createRes.status(), await createRes.text()).toBe(201);
	const createdWorld = (await createRes.json()) as World;
	const worldId = createdWorld.id;

	try {
		await page.goto(`/worlds/${worldId}/settings`);
		await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
		const preferencesSection = page.locator('section[aria-labelledby="preferences-heading"]');
		await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();

		const systemRadio = preferencesSection.getByRole('radio', { name: /System/ });
		const lightRadio = preferencesSection.getByRole('radio', { name: /Light/ });
		const assistantCheckbox = preferencesSection.getByRole('checkbox', {
			name: /Contextual AI assistant/
		});
		const entityDetectionCheckbox = preferencesSection.getByRole('checkbox', {
			name: /Entity Detection/
		});
		const autoLinkingCheckbox = preferencesSection.getByRole('checkbox', {
			name: /Auto-linking/
		});
		const accentInput = preferencesSection.getByLabel(/Custom accent/);

		// Server-initialized defaults.
		await expect(systemRadio).toBeChecked();
		await expect(assistantCheckbox).toBeChecked();
		await expect(entityDetectionCheckbox).toBeChecked();
		await expect(autoLinkingCheckbox).toBeChecked();
		await expect(accentInput).toHaveValue('');

		// Save light appearance, custom accent, and AI gates to the real backend.
		await lightRadio.check({ force: true });
		await accentInput.fill('#4A88A0');
		await assistantCheckbox.uncheck();
		await autoLinkingCheckbox.uncheck();
		await preferencesSection.getByRole('button', { name: 'Save preferences' }).click();
		await expect(
			preferencesSection.getByRole('status').filter({ hasText: 'World preferences saved' })
		).toBeVisible();
		await expect
			.poll(() => readShellAppearance(page))
			.toEqual({ theme: 'light', primary: '#4A88A0' });

		// Verify shell chrome actually switches to light-theme tokens.
		const shellColors = await page.evaluate(() => {
			const topbar = document.querySelector('.rs-topbar');
			const rail = document.querySelector('.rs-rail');
			return {
				topbarBg: topbar ? getComputedStyle(topbar).backgroundColor : '',
				railBg: rail ? getComputedStyle(rail).backgroundColor : ''
			};
		});
		expect(shellColors.topbarBg).toContain('247, 249, 251');
		expect(shellColors.railBg).toContain('247, 249, 251');

		// Persists across full reload and navigation within the World.
		await page.reload();
		await expect(page.getByRole('heading', { name: 'World settings', level: 1 })).toBeVisible();
		await expect(lightRadio).toBeChecked();
		await expect(accentInput).toHaveValue('#4A88A0');
		await expect(assistantCheckbox).not.toBeChecked();
		await expect(entityDetectionCheckbox).toBeChecked();
		await expect(autoLinkingCheckbox).not.toBeChecked();
		await expect
			.poll(() => readShellAppearance(page))
			.toEqual({ theme: 'light', primary: '#4A88A0' });

		await page.getByRole('main').getByRole('link', { name: 'View World' }).click();
		await expect(page.getByRole('heading', { name: createdWorld.name, level: 1 })).toBeVisible();
		await expect
			.poll(() => readShellAppearance(page))
			.toEqual({ theme: 'light', primary: '#4A88A0' });

		// Leaving the World clears the World-specific shell appearance.
		await page.getByRole('main').getByRole('link', { name: 'All Worlds' }).click();
		await expect(page.getByRole('heading', { name: 'Worlds', level: 1 })).toBeVisible();
		await expect.poll(() => readShellAppearance(page)).toEqual({ theme: null, primary: '' });

		// Return and reset preferences to defaults, confirming idempotency.
		await page.goto(`/worlds/${worldId}/settings`);
		await expect(preferencesSection.getByText('Saved appearance')).toBeVisible();
		await preferencesSection.getByRole('button', { name: 'Reset to defaults' }).click();
		const resetDialog = page.getByRole('dialog', { name: 'Reset preferences to defaults' });
		await resetDialog.getByRole('button', { name: 'Reset preferences' }).click();
		await expect(resetDialog).toBeHidden();
		await expect(
			preferencesSection
				.getByRole('status')
				.filter({ hasText: 'World preferences reset to defaults' })
		).toBeVisible();
		await expect(systemRadio).toBeChecked();
		await expect(assistantCheckbox).toBeChecked();
		await expect(entityDetectionCheckbox).toBeChecked();
		await expect(autoLinkingCheckbox).toBeChecked();
		await expect(accentInput).toHaveValue('');

		await preferencesSection.getByRole('button', { name: 'Reset to defaults' }).click();
		await resetDialog.getByRole('button', { name: 'Reset preferences' }).click();
		await expect(resetDialog).toBeHidden();
		await expect(
			preferencesSection
				.getByRole('status')
				.filter({ hasText: 'World preferences are already at defaults.' })
		).toBeVisible();
	} finally {
		const latest = await page.request.get(`${API_ORIGIN}/api/v1/worlds/${worldId}`, {
			headers: { authorization: `Bearer ${session.token}` }
		});
		if (latest.ok()) {
			const latestWorld = (await latest.json()) as World;
			await page.request.delete(`${API_ORIGIN}/api/v1/worlds/${worldId}`, {
				headers: {
					authorization: `Bearer ${session.token}`,
					'if-match': `"${latestWorld.version}"`
				}
			});
		}
	}
});

test('unauthenticated visitors are redirected from Worlds to sign in', async ({ page }) => {
	await page.goto('/worlds');
	await expect(page).toHaveURL(/\/login\?redirectTo=%2Fworlds/);
	await expect(page.getByRole('heading', { name: 'Step back into creation' })).toBeVisible();
});
