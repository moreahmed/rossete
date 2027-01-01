import { expect, test } from '@playwright/test';
import type { DocumentNode } from '#lib/api/documents.ts';
import type { ContentBlock } from '#lib/documents/content-blocks.ts';

const worldId = '11111111-1111-4111-8111-111111111111';
const activeCanvasId = '22222222-2222-4222-8222-222222222222';
const archivedCanvasId = '33333333-3333-4333-8333-333333333333';
const world = {
	id: worldId,
	ownerAccountId: 'search-test-account',
	name: 'Canvas UI World',
	description: '',
	genre: 'Fantasy',
	theme: { colorMode: 'dark', accentColor: null },
	status: 'active',
	createdAt: '2026-01-01T00:00:00Z',
	updatedAt: '2026-01-01T00:00:00Z',
	deletedAt: null,
	version: 1
};

function makeCanvas(id: string, name: string) {
	return {
		id,
		worldId,
		name,
		description: null,
		createdBy: 'search-test-account',
		updatedBy: 'search-test-account',
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
		metadataVersion: 4,
		sceneVersion: 1
	};
}

async function setSession(page: import('@playwright/test').Page) {
	await page
		.context()
		.addCookies([
			{ name: 'rossete_token', value: 'search-test-session', url: 'http://127.0.0.1:4184' }
		]);
}

async function mockShellApis(route: import('@playwright/test').Route, pathname: string) {
	if (pathname === '/api/v1/worlds') {
		await route.fulfill({ json: { items: [world], nextCursor: null } });
		return true;
	}
	if (pathname === `/api/v1/worlds/${worldId}`) {
		await route.fulfill({ json: world, headers: { etag: '"world-v1"' } });
		return true;
	}
	if (pathname === `/api/v1/worlds/${worldId}/preferences`) {
		await route.fulfill({
			json: {
				worldId,
				ai: {
					assistantEnabled: true,
					entityDetectionEnabled: true,
					autoLinkingEnabled: true
				},
				appearance: { colorMode: 'system', accentColor: null },
				updatedAt: '2026-01-01T00:00:00Z',
				version: 1
			},
			headers: { etag: '"preferences-v1"' }
		});
		return true;
	}
	return false;
}

test('Canvas list toggles archived status and restores with the fetched metadata ETag', async ({
	page
}) => {
	await setSession(page);
	let restored = false;
	let restoreIfMatch = '';
	const statuses: (string | null)[] = [];
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (await mockShellApis(route, url.pathname)) return;
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases` && request.method() === 'GET') {
			statuses.push(url.searchParams.get('status'));
			const archived = url.searchParams.get('status') === 'archived';
			const item = archived
				? restored
					? null
					: makeCanvas(archivedCanvasId, 'Archived Canvas')
				: restored
					? makeCanvas(archivedCanvasId, 'Archived Canvas')
					: makeCanvas(activeCanvasId, 'Active Canvas');
			await route.fulfill({
				json: { items: item ? [item] : [], nextCursor: null }
			});
			return;
		}
		if (
			url.pathname === `/api/v1/worlds/${worldId}/canvases/${archivedCanvasId}` &&
			request.method() === 'GET'
		) {
			await route.fulfill({
				json: makeCanvas(archivedCanvasId, 'Archived Canvas'),
				headers: { etag: '"metadata-v7"' }
			});
			return;
		}
		if (
			url.pathname === `/api/v1/worlds/${worldId}/canvases/${archivedCanvasId}/restore` &&
			request.method() === 'POST'
		) {
			restoreIfMatch = request.headers()['if-match'] ?? '';
			restored = true;
			await route.fulfill({
				json: makeCanvas(archivedCanvasId, 'Archived Canvas'),
				headers: { etag: '"metadata-v8"' }
			});
			return;
		}
		await route.continue();
	});

	await page.goto(`/worlds/${worldId}/canvases`);
	await expect(page.getByRole('link', { name: 'Active Canvas' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Active' })).toHaveAttribute(
		'aria-pressed',
		'true'
	);

	await page.getByRole('button', { name: 'Archived' }).click();
	await expect(page.getByText('Archived Canvas', { exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Restore' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Create Canvas' })).toHaveCount(0);
	expect(statuses).toContain('archived');
	await page.getByRole('button', { name: 'Restore' }).click();

	await expect(page.getByRole('status')).toContainText('Canvas restored');
	await expect(page.getByRole('link', { name: 'Archived Canvas' })).toBeVisible();
	expect(restoreIfMatch).toBe('"metadata-v7"');
	expect(statuses.at(-1)).toBeNull();
});

test('Canvas restore failures remain visible and keep the archived item available to retry', async ({
	page
}) => {
	await setSession(page);
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (await mockShellApis(route, url.pathname)) return;
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases`) {
			const archived = url.searchParams.get('status') === 'archived';
			await route.fulfill({
				json: {
					items: archived ? [makeCanvas(archivedCanvasId, 'Archived Canvas')] : [],
					nextCursor: null
				}
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases/${archivedCanvasId}`) {
			await route.fulfill({
				json: makeCanvas(archivedCanvasId, 'Archived Canvas'),
				headers: { etag: '"metadata-v7"' }
			});
			return;
		}
		if (url.pathname.endsWith(`/${archivedCanvasId}/restore`)) {
			expect(request.headers()['if-match']).toBe('"metadata-v7"');
			await route.fulfill({
				status: 412,
				json: { code: 'precondition_failed', message: 'Canvas metadata changed. Reload and retry.' }
			});
			return;
		}
		await route.continue();
	});

	await page.goto(`/worlds/${worldId}/canvases`);
	await page.getByRole('button', { name: 'Archived' }).click();
	await page.getByRole('button', { name: 'Restore' }).click();
	await expect(page.getByRole('alert')).toContainText('Canvas metadata changed');
	await expect(page.getByText('Archived Canvas', { exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Restore' })).toBeEnabled();
});

test('document Canvas embeds render the canonical read-only scene and authorized Card names', async ({
	page
}) => {
	await setSession(page);
	const documentId = '44444444-4444-4444-8444-444444444444';
	const canvasId = '55555555-5555-4555-8555-555555555555';
	const visibleCardId = '66666666-6666-4666-8666-666666666666';
	const hiddenCardId = '77777777-7777-4777-8777-777777777777';
	const createdAt = '2026-01-01T00:00:00Z';
	const document: DocumentNode = {
		id: documentId,
		worldId,
		name: 'Canvas research',
		kind: 'document',
		parentId: null,
		position: 0,
		status: 'active',
		archiveOperationId: null,
		archivedAt: null,
		createdBy: 'search-test-account',
		updatedBy: 'search-test-account',
		createdAt,
		updatedAt: createdAt,
		version: 1
	};
	const block = (id: string, viewMode: 'interactive' | 'preview'): ContentBlock => ({
		id,
		documentId,
		type: 'tool.canvas',
		schemaVersion: 1,
		position: viewMode === 'interactive' ? 0 : 1,
		data: { canvasId, viewMode, showTitle: true },
		createdAt,
		updatedAt: createdAt,
		createdBy: 'search-test-account',
		updatedBy: 'search-test-account'
	});
	const scene = {
		canvasId,
		schemaVersion: 1,
		sceneVersion: 1,
		elements: [visibleCardId, hiddenCardId].map((cardId, index) => ({
			id: `element-${index}`,
			type: 'card' as const,
			x: index * 300,
			y: 0,
			width: 250,
			height: 130,
			card: { cardId, labelOverride: 'Stale private label' }
		})),
		groups: [],
		viewport: { x: 0, y: 0, zoom: 1 }
	};

	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (await mockShellApis(route, url.pathname)) return;
		if (url.pathname === `/api/v1/worlds/${worldId}/documents/tree`) {
			await route.fulfill({
				json: { roots: [{ ...document, children: [] }], truncated: false },
				headers: {
					'x-rossete-can-create-documents': 'true',
					'x-rossete-can-view-archived-documents': 'true'
				}
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/documents/${documentId}`) {
			await route.fulfill({
				json: document,
				headers: { etag: '"document-v1"', 'x-rossete-can-update-document': 'false' }
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/documents/${documentId}/content-blocks`) {
			await route.fulfill({
				json: {
					documentId,
					version: 1,
					items: [block('block-interactive', 'interactive'), block('block-preview', 'preview')]
				},
				headers: { etag: '"blocks-v1"' }
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases/${canvasId}`) {
			await route.fulfill({
				json: makeCanvas(canvasId, 'Canonical Canvas'),
				headers: { etag: '"metadata-v1"' }
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases/${canvasId}/scene`) {
			await route.fulfill({
				json: scene,
				headers: { etag: '"scene-v1"' }
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/cards/${visibleCardId}`) {
			await route.fulfill({
				json: {
					id: visibleCardId,
					worldId,
					name: 'Canonical Card Name',
					status: 'active'
				}
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/cards/${hiddenCardId}`) {
			await route.fulfill({
				status: 404,
				json: { code: 'not_found', message: 'Secret card name must not be shown.' }
			});
			return;
		}
		await route.continue();
	});

	await page.goto(`/worlds/${worldId}/documents/${documentId}`);
	const content = page.getByRole('region', { name: 'Document content' });
	await expect(
		content.getByText('Interactive view · read-only here; edit in the Canvas workspace.')
	).toBeVisible();
	await expect(content.getByText('Compact preview · read-only.')).toBeVisible();
	await expect(content.getByLabel('Interactive Canvas scene')).toBeVisible();
	await expect(content.getByLabel('Canvas scene preview')).toBeVisible();
	await expect(content.getByText('Canonical Card Name', { exact: true }).first()).toBeVisible();
	await expect(content.getByText('Unavailable Card', { exact: true }).first()).toBeVisible();
	await expect(content.getByText('Stale private label', { exact: false })).toHaveCount(0);
	await expect(
		content.getByText('Secret card name must not be shown.', { exact: false })
	).toHaveCount(0);
	await expect(content.getByRole('link', { name: 'Open Canvas editor' })).toBeVisible();
	await expect(content.getByRole('link', { name: 'Open full Canvas' })).toBeVisible();
});

test('Canvas workspace edits a scene with the Svelte surface', async ({ page }) => {
	await setSession(page);
	const canvasId = '88888888-8888-4888-8888-888888888888';
	let savedScene: { elements: { type: string; text?: { text?: string } }[] } | null = null;
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (await mockShellApis(route, url.pathname)) return;
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases/${canvasId}`) {
			await route.fulfill({
				json: makeCanvas(canvasId, 'Editable Canvas'),
				headers: { etag: '"metadata-v4"' }
			});
			return;
		}
		if (url.pathname === `/api/v1/worlds/${worldId}/canvases/${canvasId}/scene`) {
			if (request.method() === 'PUT') {
				savedScene = request.postDataJSON() as typeof savedScene;
				await route.fulfill({
					json: { ...savedScene, sceneVersion: 2 },
					headers: { etag: '"scene-v2"' }
				});
			} else {
				await route.fulfill({
					json: {
						canvasId,
						schemaVersion: 1,
						sceneVersion: 1,
						elements: [],
						groups: [],
						viewport: { x: 0, y: 0, zoom: 1 }
					},
					headers: { etag: '"scene-v1"' }
				});
			}
			return;
		}
		await route.continue();
	});

	await page.goto(`/worlds/${worldId}/canvases/${canvasId}`);
	await page.getByRole('button', { name: 'Add text' }).click();
	const editor = page.getByRole('application', { name: 'Infinite Canvas scene editor' });
	await expect(editor.getByText('Text', { exact: true })).toBeVisible();
	await editor.getByRole('button', { name: 'Text', exact: true }).click();
	await editor.getByRole('button', { name: 'Edit selected' }).click();
	await editor.getByRole('textbox', { name: 'Edit label' }).fill('Svelte note');
	await editor.getByRole('button', { name: 'Save' }).click();
	await expect(editor.getByText('Svelte note', { exact: true })).toBeVisible();
	await expect
		.poll(() => savedScene?.elements.find((element) => element.type === 'text')?.text?.text)
		.toBe('Svelte note');
});
