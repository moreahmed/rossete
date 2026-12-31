import { expect, test, type Page } from '@playwright/test';
import { searchFieldErrors } from '#lib/api/search.ts';

const worldA = '11111111-1111-4111-8111-111111111111';
const worldB = '22222222-2222-4222-8222-222222222222';
const cardType = '33333333-3333-4333-8333-333333333333';
const cardId = '44444444-4444-4444-8444-444444444444';

function item(id = cardId, title = 'River city') {
	return {
		kind: 'card',
		id,
		title,
		snippet: '<img src=x onerror=alert(1)> River city',
		highlights: [{ start: 27, end: 32 }],
		score: 1,
		updatedAt: '2026-01-01T00:00:00Z',
		breadcrumb: [{ id: worldA, name: 'Places', kind: 'folder' }]
	};
}

async function setup(page: Page) {
	await page
		.context()
		.addCookies([
			{ name: 'rossete_token', value: 'search-test-session', url: 'http://127.0.0.1:4174' }
		]);
	await page.route('**/api/v1/worlds**', async (route) => {
		const url = new URL(route.request().url());
		const worldId = url.pathname.includes(worldB) ? worldB : worldA;
		const world = {
			id: worldId,
			name: worldId === worldA ? 'Aether' : 'Other World',
			status: 'active',
			theme: {},
			version: 1
		};
		const body = url.pathname.endsWith('/card-types')
			? { items: [{ id: cardType, name: 'Location', status: 'active' }] }
			: url.pathname.endsWith('/preferences')
				? { preferences: { appearance: {} } }
				: url.pathname === '/api/v1/worlds'
					? { items: [world, { ...world, id: worldB, name: 'Other World' }], nextCursor: null }
					: world;
		await route.fulfill({ json: body });
	});
}

test('search validation details preserve unknown and malformed errors', () => {
	expect(searchFieldErrors({ q: ['Too long'], hidden: ['Unsupported'], kind: [null] })).toEqual({
		q: ['Too long'],
		hidden: ['Unsupported'],
		kind: ['The service returned an incomplete validation message.']
	});
	expect(searchFieldErrors([]).request).toHaveLength(1);
});

test('search debounces, escapes snippets, filters, paginates and keeps return URL', async ({
	page
}) => {
	await setup(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/worlds/*/search?**', async (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		const more = url.searchParams.has('cursor');
		await route.fulfill({
			json: {
				worldId: worldA,
				query: url.searchParams.get('q'),
				items: [item(more ? worldB : cardId, more ? 'Second city' : 'River city')],
				hasMore: !more,
				nextCursor: more ? null : 'page-two',
				indexingPending: true
			}
		});
	});
	await page.goto(`/worlds/${worldA}/search`);
	await expect(page.getByLabel('Search query')).toBeFocused();
	await page.getByLabel('Search query').fill('r');
	await page.getByLabel('Search query').fill('river');
	await expect(page.getByRole('link', { name: 'River city' })).toBeVisible();
	expect(requests).toHaveLength(1);
	expect(requests[0].searchParams.get('q')).toBe('river');
	await expect(page.locator('ol img')).toHaveCount(0);
	await expect(
		page.getByText('<img src=x onerror=alert(1)> River city', { exact: true })
	).toBeVisible();
	await expect(
		page.getByText('Recent changes are still being indexed', { exact: false })
	).toBeVisible();
	await page.getByRole('button', { name: 'Load more results' }).click();
	await expect(page.getByRole('link', { name: 'Second city' })).toBeVisible();
	expect(requests.at(-1)?.searchParams.get('cursor')).toBe('page-two');
	await page.getByLabel('Card type', { exact: true }).selectOption(cardType);
	await expect.poll(() => requests.at(-1)?.searchParams.get('cardTypeId')).toBe(cardType);
	expect(requests.at(-1)?.searchParams.getAll('kind')).toEqual(['card']);
	expect(requests.at(-1)?.searchParams.has('cursor')).toBe(false);
	await expect(page.getByRole('link', { name: 'River city' })).toHaveAttribute(
		'href',
		`/worlds/${worldA}/cards/${cardId}`
	);
	await expect(page).toHaveURL(new RegExp(`q=river&kind=card&cardTypeId=${cardType}`));
	await page.reload();
	await expect(page.getByLabel('Search query')).toHaveValue('river');
	await expect(page.getByLabel('Content kind')).toHaveValue('card');
});

test('search exposes field and request errors, preserves input and retries', async ({ page }) => {
	await setup(page);
	let failure = true;
	await page.route('**/api/v1/worlds/*/search?**', (route) =>
		route.fulfill(
			failure
				? {
						status: 422,
						json: {
							message: 'Query needs attention.',
							fieldErrors: { q: ['Query is invalid.'], unknown: ['Unexpected filter.'] }
						}
					}
				: { json: { worldId: worldA, query: 'keep me', items: [], hasMore: false } }
		)
	);
	await page.goto(`/worlds/${worldA}/search`);
	await page.getByLabel('Search query').fill('keep me');
	await expect(page.getByText('Query is invalid.', { exact: true })).toBeVisible();
	await expect(page.getByRole('alert')).toContainText('Unexpected filter.');
	await expect(page.getByLabel('Search query')).toHaveValue('keep me');
	failure = false;
	await page.getByRole('button', { name: 'Retry search' }).click();
	await expect(page.getByRole('status')).toContainText('No results');
	await expect(page.getByLabel('Search query')).toHaveValue('keep me');
});

test('Unicode limit, latest response and World switch clear pending state', async ({ page }) => {
	await setup(page);
	const requests: string[] = [];
	await page.route('**/api/v1/worlds/*/search?**', async (route) => {
		const url = new URL(route.request().url());
		const q = url.searchParams.get('q') ?? '';
		requests.push(q);
		if (q === 'old') await new Promise((resolve) => setTimeout(resolve, 700));
		await route.fulfill({
			json: { worldId: worldA, query: q, items: [item(cardId, q)], hasMore: false }
		});
	});
	await page.goto(`/worlds/${worldA}/search`);
	await page.getByLabel('Search query').fill('🌹'.repeat(201));
	await expect(page.getByText('Use at most 200 characters.')).toBeVisible();
	expect(requests).toHaveLength(0);
	await page.getByLabel('Search query').fill('🌹'.repeat(200));
	await expect.poll(() => requests.length).toBe(1);
	await page.getByLabel('Search query').fill('old');
	await expect.poll(() => requests.includes('old')).toBe(true);
	await page.getByLabel('Search query').fill('latest');
	await expect(page.getByRole('link', { name: 'latest', exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: 'old', exact: true })).toHaveCount(0);
	await page.getByLabel('Active World', { exact: true }).selectOption(worldB);
	await page.getByRole('link', { name: 'Search', exact: true }).click();
	await expect(page.getByLabel('Search query')).toHaveValue('');
	await expect(page.getByRole('link', { name: 'latest', exact: true })).toHaveCount(0);
	await expect(page.getByLabel('Content kind')).toHaveValue('');
	await expect(page.getByRole('status')).toContainText('Enter a query');
});

test('search remains usable at a narrow viewport with keyboard entry and safe unavailable states', async ({
	page
}) => {
	await setup(page);
	await page.setViewportSize({ width: 390, height: 844 });
	let status = 503;
	await page.route('**/api/v1/worlds/*/search?**', (route) =>
		route.fulfill({
			status,
			json: status === 503 ? {} : { message: 'Private internal detail', fieldErrors: [] }
		})
	);
	await page.goto(`/worlds/${worldA}/search`);
	await page.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page.getByText('Enter a search query.', { exact: true })).toBeVisible();
	await page.getByLabel('Search query').fill('remember');
	await expect(page.getByRole('alert')).toContainText('Search is temporarily unavailable.');
	await expect(page.getByLabel('Search query')).toHaveValue('remember');
	status = 403;
	await page.getByRole('button', { name: 'Retry search' }).click();
	await expect(page.getByRole('alert')).toContainText(
		'You do not have permission to search this World.'
	);
	await expect(page.getByRole('alert')).toContainText(
		'The service returned incomplete validation details.'
	);
	await expect(page.getByText('Private internal detail')).toHaveCount(0);
	await page.getByRole('button', { name: 'Search', exact: true }).focus();
	await page.keyboard.press('Control+k');
	await expect(page.getByLabel('Search query')).toBeFocused();
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(
		true
	);
});
