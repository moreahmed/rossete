import { expect, test } from '@playwright/test';
import type { CardContentBlockInput, Card } from '#lib/api/cards.ts';
const worldId = '11111111-1111-4111-8111-111111111111';
const cardId = '22222222-2222-4222-8222-222222222222';
const mediaId = '33333333-3333-4333-8333-333333333333';
const blockId = '44444444-4444-4444-8444-444444444444';
test('Card editor saves alias order and block draft after failure and shows cropped rotated cover', async ({
	page
}) => {
	await page
		.context()
		.addCookies([
			{ name: 'rossete_token', value: 'search-test-session', url: 'http://127.0.0.1:4175' }
		]);
	let card: Card = {
		id: cardId,
		worldId,
		name: 'River city',
		aliases: ['First', 'Second'],
		typeId: null,
		subtypeId: null,
		parentDocumentId: null,
		properties: {},
		status: 'active',
		version: 1,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z',
		coverImage: { mediaId, crop: { x: 0.25, y: 0, width: 0.5, height: 1 }, rotation: 90 },
		contentBlocks: [{ id: blockId, type: 'text', schemaVersion: 1, data: { text: 'Original' } }]
	};
	let fail = true;
	let updates = 0;
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const path = new URL(request.url()).pathname;
		if (path.endsWith('/content-blocks/' + blockId)) {
			updates++;
			if (fail) {
				fail = false;
				await route.fulfill({
					status: 422,
					json: {
						code: 'invalid_block_data',
						message: 'Block could not be saved',
						fieldErrors: [
							{ field: 'hidden', message: 'Please retry this block' },
							{ field: 'data.text', message: 'Check this block text' }
						]
					}
				});
				return;
			}
			expect(request.headers()['if-match']).toBe('"2"');
			card = {
				...card,
				version: 3,
				contentBlocks: [{ ...(request.postDataJSON() as CardContentBlockInput), id: blockId }]
			};
			await route.fulfill({ json: card, headers: { etag: '"3"' } });
			return;
		}
		if (path.endsWith('/cards/' + cardId)) {
			if (request.method() === 'PATCH') {
				expect((request.postDataJSON() as { aliases: string[] }).aliases).toEqual([
					'Second',
					'First'
				]);
				card = { ...card, ...(request.postDataJSON() as { aliases: string[] }), version: 2 };
			}
			await route.fulfill({
				json: card,
				headers: { etag: `"${card.version}"`, 'x-rossete-can-update-cards': 'true' }
			});
			return;
		}
		if (path.includes('/media/' + mediaId + '/content')) {
			await route.fulfill({
				contentType: 'image/svg+xml',
				body: '<svg xmlns="http://www.w3.org/2000/svg" width="400" height="200"><rect width="400" height="200" fill="blue"/></svg>'
			});
			return;
		}
		const world = { id: worldId, name: 'Aether', status: 'active', theme: {}, version: 1 };
		const json = path.endsWith('/card-types')
			? { items: [] }
			: path.endsWith('/media/' + mediaId)
				? {
						id: mediaId,
						worldId,
						name: 'Cover',
						mediaType: 'image',
						status: 'active',
						width: 400,
						height: 200
					}
				: path === '/api/v1/worlds'
					? { items: [world], nextCursor: null }
					: path.endsWith('/preferences')
						? { preferences: { appearance: {} } }
						: world;
		await route.fulfill({ json });
	});
	await page.goto(`/worlds/${worldId}/cards/${cardId}/edit`);
	await expect(page.getByRole('heading', { name: 'Edit River city', exact: true })).toBeVisible();
	const image = page.getByRole('img', { name: 'Card cover' });
	await expect(image).toBeVisible();
	const geometry = await image.evaluate((el) => ({
		style: (el as HTMLElement).style.cssText,
		parent: (el.parentElement as HTMLElement).style.cssText
	}));
	expect(geometry.style).toContain('width: 200%');
	expect(geometry.style).toContain('left: -50%');
	expect(geometry.parent).toContain('rotate(90deg)');
	await page.getByRole('button', { name: 'Move alias 2 up', exact: true }).click();
	await expect(page.getByLabel('Alias 1', { exact: true })).toHaveValue('Second');
	await page.getByRole('button', { name: 'Edit block 1', exact: true }).click();
	await page.getByLabel('Text content', { exact: false }).fill('Edited draft');
	await page.getByRole('button', { name: 'Save block', exact: true }).click();
	await page.getByRole('button', { name: 'Save changes', exact: true }).click();
	await expect(
		page.getByRole('alert').filter({ hasText: 'Please retry this block' })
	).toBeVisible();
	await expect(page.getByText('Check this block text', { exact: true })).toBeVisible();
	await expect(page.getByText('Edited draft', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Save changes', exact: true }).click();
	await expect(page).toHaveURL(new RegExp(`/cards/${cardId}\\?notice=updated`));
	await expect(page.getByRole('img', { name: 'Card cover' })).toBeVisible();
	await expect(page.getByText('Edited draft', { exact: true })).toBeVisible();
	expect(updates).toBe(2);
});
