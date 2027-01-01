import { test, expect } from '@playwright/test';
const worldId = '11111111-1111-4111-8111-111111111111';
const timelineId = '22222222-2222-4222-8222-222222222222';
test('create history and preserve failed entry draft before acknowledged save', async ({
	page
}) => {
	await page
		.context()
		.addCookies([
			{ name: 'rossete_token', value: 'search-test-session', url: 'http://127.0.0.1:4183' }
		]);
	let timeline: Record<string, unknown> | null = null;
	let entries: Record<string, unknown>[] = [];
	let fail = true;
	const headers = { etag: '"1"', 'x-rossete-can-write-timelines': 'true' };
	await page.route('**/api/v1/worlds/**', async (route) => {
		const req = route.request();
		const path = new URL(req.url()).pathname;
		if (path.endsWith('/calendar-presets')) {
			await route.fulfill({ json: { items: [] } });
			return;
		}
		if (path.endsWith('/cards')) {
			await route.fulfill({ json: { items: [], nextCursor: null } });
			return;
		}
		if (path.endsWith('/entries')) {
			if (req.method() === 'POST') {
				expect(req.headers()['if-match']).toBe('"1"');
				if (fail) {
					fail = false;
					await route.fulfill({
						status: 422,
						json: {
							code: 'invalid',
							message: 'Review history.',
							fieldErrors: [
								{ field: 'name', message: 'Try this name again.' },
								{ field: 'hidden', message: 'Extra validation context.' }
							]
						}
					});
					return;
				}
				entries = [
					{
						...(req.postDataJSON() as Record<string, unknown>),
						id: 'entry',
						timelineId,
						createdAt: '',
						updatedAt: '',
						version: 1
					}
				];
				await route.fulfill({ status: 201, json: entries[0], headers });
				return;
			}
			await route.fulfill({ json: { items: entries, nextCursor: null } });
			return;
		}
		if (path.endsWith('/timelines')) {
			if (req.method() === 'POST') {
				timeline = {
					...(req.postDataJSON() as Record<string, unknown>),
					id: timelineId,
					worldId,
					eras: [],
					version: 1,
					createdAt: '',
					updatedAt: ''
				};
				await route.fulfill({ status: 201, json: timeline, headers });
				return;
			}
			await route.fulfill({
				json: { items: timeline ? [timeline] : [], nextCursor: null },
				headers
			});
			return;
		}
		if (path.endsWith(`/timelines/${timelineId}`)) {
			await route.fulfill({ json: timeline, headers });
			return;
		}
		await route.continue();
	});
	await page.goto(`/worlds/${worldId}/timelines`);
	await page.getByRole('button', { name: 'Create Timeline', exact: true }).click();
	await page.getByLabel('Name', { exact: true }).fill('First history');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'First history' })).toBeVisible();
	await page.getByRole('button', { name: 'Add Event', exact: true }).click();
	await page.getByLabel('Name', { exact: true }).fill('Founding');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByText('Extra validation context.', { exact: false }).first()).toBeVisible();
	await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Founding');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Founding', exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Chronological list', exact: true }).click();
	await expect(page.getByRole('list', { name: 'Accessible chronological list' })).toContainText(
		'Founding'
	);
});
