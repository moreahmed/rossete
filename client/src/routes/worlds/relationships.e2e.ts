import { expect, test } from '@playwright/test';
import type { CardRelationship } from '#lib/api/relationships.ts';
const worldId = '11111111-1111-4111-8111-111111111111';
const cardId = '22222222-2222-4222-8222-222222222222';
const otherId = '33333333-3333-4333-8333-333333333333';
const relationshipId = '44444444-4444-4444-8444-444444444444';

test('relationships retain failed drafts, edit incoming orientation, recover stale versions and confirm removal', async ({
	page
}) => {
	await page
		.context()
		.addCookies([
			{ name: 'rossete_token', value: 'search-test-session', url: 'http://127.0.0.1:4179' }
		]);
	const card = (id: string) => ({
		id,
		worldId,
		name: id === cardId ? 'River city' : 'Queen Alys',
		aliases: [],
		typeId: null,
		subtypeId: null,
		parentDocumentId: null,
		properties: {},
		contentBlocks: [],
		coverImage: null,
		status: 'active',
		version: 1,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	});
	let relationship: CardRelationship = {
		id: relationshipId,
		worldId,
		sourceCardId: otherId,
		targetCardId: cardId,
		sourceCard: card(otherId),
		targetCard: card(cardId),
		type: 'rules',
		direction: 'directed',
		description: null,
		version: 1,
		createdAt: '2026-01-01T00:00:00Z',
		updatedAt: '2026-01-01T00:00:00Z'
	};
	let removed = false;
	let stale = true;
	let createCalls = 0;
	let firstKey = '';
	await page.route('**/api/v1/worlds**', async (route) => {
		const request = route.request();
		const path = new URL(request.url()).pathname;
		if (path.endsWith(`/relationships/${relationshipId}`)) {
			if (request.method() === 'PATCH') {
				const patch = request.postDataJSON() as Partial<CardRelationship>;
				expect(patch.targetCardId).toBe(cardId);
				expect(patch.sourceCardId).toBeUndefined();
				if (stale) {
					stale = false;
					relationship.version = 2;
					await route.fulfill({
						status: 412,
						json: { code: 'stale_version', message: 'Changed by another creator.' }
					});
					return;
				}
				expect(request.headers()['if-match']).toBe('"2"');
				relationship = { ...relationship, ...patch, version: 3 };
			}
			if (request.method() === 'DELETE') {
				expect(request.headers()['if-match']).toBe('"3"');
				removed = true;
				await route.fulfill({ status: 204 });
				return;
			}
			await route.fulfill({ json: relationship, headers: { etag: `"${relationship.version}"` } });
			return;
		}
		if (path.endsWith('/relationships')) {
			if (request.method() === 'POST') {
				createCalls++;
				if (createCalls === 1) {
					firstKey = request.headers()['idempotency-key'];
					await route.fulfill({
						status: 422,
						json: {
							code: 'invalid',
							message: 'Cannot save yet.',
							fieldErrors: [
								{ field: 'type', message: 'Review this label.' },
								{ field: 'unknown', message: 'Please retry your draft.' }
							]
						}
					});
					return;
				}
				expect(request.headers()['idempotency-key']).toBe(firstKey);
				await route.fulfill({ status: 201, json: relationship });
				return;
			}
			await route.fulfill({ json: { items: removed ? [] : [relationship], nextCursor: null } });
			return;
		}
		if (path.includes('/cards/')) {
			await route.fulfill({
				json: card(path.split('/').at(-1)!),
				headers: { 'x-rossete-can-update-cards': 'true' }
			});
			return;
		}
		if (path.endsWith('/cards')) {
			await route.fulfill({ json: { items: [card(cardId), card(otherId)], nextCursor: null } });
			return;
		}
		if (path.endsWith('/card-types')) {
			await route.fulfill({ json: { items: [] } });
			return;
		}
		if (path.endsWith('/preferences')) {
			await route.fulfill({ json: { preferences: { appearance: {} } } });
			return;
		}
		await route.fulfill({
			json: { id: worldId, name: 'Aether', status: 'active', theme: {}, version: 1 }
		});
	});
	await page.goto(`/worlds/${worldId}/cards/${cardId}`);
	await expect(page.getByText('Incoming', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Add relationship', exact: true }).click();
	let dialog = page.getByRole('dialog');
	await dialog.getByRole('button', { name: 'Save relationship', exact: true }).focus();
	await page.keyboard.press('Tab');
	await expect(dialog.getByRole('button', { name: 'Close', exact: true })).toBeFocused();
	await dialog.getByLabel('Target Card', { exact: true }).selectOption(otherId);
	await dialog.getByLabel('Relationship label').fill('located in');
	await dialog.getByRole('button', { name: 'Save relationship', exact: true }).click();
	await expect(dialog.getByRole('alert')).toContainText('Please retry your draft.');
	await expect(dialog.getByText('Review this label.', { exact: true })).toBeVisible();
	await expect(dialog.getByLabel('Relationship label')).toHaveValue('located in');
	await dialog.getByRole('button', { name: 'Save relationship', exact: true }).click();
	await expect(dialog).not.toBeVisible();
	await page.getByRole('button', { name: 'Edit rules relationship with Queen Alys' }).click();
	dialog = page.getByRole('dialog');
	await expect(dialog.getByText('Source: Queen Alys')).toBeVisible();
	await expect(dialog.getByLabel('Target Card', { exact: true })).toHaveValue(cardId);
	await dialog.getByLabel('Relationship label').fill('protects');
	await dialog.getByRole('button', { name: 'Save relationship', exact: true }).click();
	await expect(dialog.getByRole('alert')).toContainText('Your draft has been kept');
	await dialog.getByRole('button', { name: 'Load latest version, keep draft' }).click();
	await expect(dialog.getByLabel('Relationship label')).toHaveValue('protects');
	await dialog.getByRole('button', { name: 'Save relationship', exact: true }).click();
	await expect(dialog).not.toBeVisible();
	await page.getByRole('button', { name: 'Remove protects relationship with Queen Alys' }).click();
	await page
		.getByRole('dialog')
		.getByRole('button', { name: 'Remove relationship', exact: true })
		.click();
	await expect(page.getByText('No relationships match this view.', { exact: false })).toBeVisible();
});
