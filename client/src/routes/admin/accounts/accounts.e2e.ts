import { expect, test, type BrowserContext, type Page } from '@playwright/test';

const ADMIN_TOKEN = 'admin-token';
const USER_TOKEN = 'user-token';

async function useSession(context: BrowserContext, token: string) {
	await context.addCookies([
		{
			name: 'rossete_token',
			value: token,
			url: 'http://127.0.0.1:4173'
		}
	]);
}

async function openAccountsAsAdmin(page: Page, context: BrowserContext) {
	await useSession(context, ADMIN_TOKEN);
	await page.goto('/admin/accounts');
	await expect(page.getByRole('heading', { name: 'User accounts', level: 1 })).toBeVisible();
}

test('unauthenticated visitors are denied the admin accounts route', async ({ page }) => {
	const response = await page.goto('/admin/accounts');
	expect(response?.status()).toBe(401);
	await expect(page.getByRole('heading', { name: 'Authentication required' })).toBeVisible();
	await expect(page.getByText('Sign in with an account session')).toBeVisible();
	await expect(page.getByRole('link', { name: 'User accounts', exact: true })).toHaveCount(0);
});

test('non-admin members receive a permission-denied state', async ({ page, context }) => {
	await useSession(context, USER_TOKEN);
	const response = await page.goto('/admin/accounts');
	expect(response?.status()).toBe(403);
	await expect(page.getByRole('heading', { name: 'Permission denied' })).toBeVisible();
	await expect(page.getByText('Platform administrator access required.')).toBeVisible();
	await expect(page.getByRole('link', { name: 'User accounts', exact: true })).toHaveCount(0);
});

test('logout clears browser cookies and reports when server revocation fails', async ({
	page,
	context
}) => {
	await context.addCookies([
		{ name: 'rossete_token', value: 'expired-token', url: 'http://127.0.0.1:4173' },
		{ name: 'rossete_refresh_token', value: 'refresh-token', url: 'http://127.0.0.1:4173' }
	]);

	const response = await page.request.post('http://127.0.0.1:4173/logout', {
		headers: { origin: 'http://127.0.0.1:4173' },
		maxRedirects: 0
	});
	expect(response.status()).toBe(303);
	expect(response.headers().location).toBe('/login?logout=partial');
	await page.goto('/login?logout=partial');
	await expect(page.getByRole('alert')).toContainText('could not revoke the refresh session');
	expect(
		(await context.cookies()).filter((cookie) =>
			['rossete_token', 'rossete_refresh_token'].includes(cookie.name)
		)
	).toHaveLength(0);
});

test('platform admin sees the navigation entry and seeded accounts', async ({ page, context }) => {
	await useSession(context, ADMIN_TOKEN);
	await page.goto('/');
	const navLink = page.getByRole('link', { name: 'User accounts', exact: true });
	await expect(navLink).toBeVisible();
	await navLink.click();
	await expect(page).toHaveURL(/\/admin\/accounts$/);
	await expect(page.getByRole('heading', { name: 'User accounts', level: 1 })).toBeVisible();
	await expect(page.getByRole('table')).toBeVisible();
	await expect(page.getByRole('row').filter({ hasText: 'admin@rossete.local' })).toBeVisible();
	await expect(page.getByRole('row').filter({ hasText: 'creator@rossete.local' })).toBeVisible();
});

test('create keeps draft values and shows field errors when the API rejects input', async ({
	page,
	context
}) => {
	await openAccountsAsAdmin(page, context);

	await page.route('**/api/v1/admin/accounts', async (route) => {
		if (route.request().method() === 'POST') {
			expect(route.request().postDataJSON()).toMatchObject({
				initialPassword: 'valid-password-123'
			});
			await route.fulfill({
				status: 400,
				contentType: 'application/json',
				body: JSON.stringify({
					code: 'validation_error',
					message: 'Invalid request.',
					fieldErrors: [
						{ field: 'email', message: 'Email must be a valid email address.' },
						{ field: 'initialPassword', message: 'Initial password is too weak.' },
						{ field: 'invitationCode', message: 'Invitation code is invalid.' }
					]
				})
			});
		} else {
			await route.continue();
		}
	});

	await page.getByRole('button', { name: 'Create account' }).first().click();
	const dialog = page.getByRole('dialog', { name: 'Create user account' });
	await expect(dialog).toBeVisible();
	await dialog.getByLabel('Email').fill('draft@example.com');
	await dialog.getByLabel('Display name').fill('Draft User');
	await dialog.getByLabel('Initial password').fill('valid-password-123');
	await dialog.getByRole('button', { name: 'Create account' }).click();

	await expect(dialog.getByText('Email must be a valid email address.')).toBeVisible();
	await expect(dialog.getByText('Initial password is too weak.')).toBeVisible();
	await expect(dialog.getByRole('alert')).toContainText(
		'invitationCode: Invitation code is invalid.'
	);
	await expect(dialog.getByLabel('Email')).toHaveValue('draft@example.com');
	await expect(dialog.getByLabel('Display name')).toHaveValue('Draft User');
	await expect(dialog.getByLabel('Initial password')).toHaveValue('valid-password-123');

	await page.unroute('**/api/v1/admin/accounts');
	await page.route('**/api/v1/admin/accounts', async (route) => {
		if (route.request().method() === 'POST') {
			await route.fulfill({
				status: 503,
				contentType: 'application/json',
				headers: { 'retry-after': '5' },
				body: JSON.stringify({
					code: 'service_unavailable',
					message: 'Account service is temporarily unavailable. Try again shortly.',
					retryAfterSeconds: 5
				})
			});
		} else {
			await route.continue();
		}
	});

	await dialog.getByRole('button', { name: 'Create account' }).click();
	await expect(dialog.getByRole('alert')).toContainText(
		'Account service is temporarily unavailable'
	);
	await expect(dialog.getByLabel('Email')).toHaveValue('draft@example.com');
	await expect(dialog.getByLabel('Display name')).toHaveValue('Draft User');
});

test('admin can create, edit, deactivate, and reactivate an account', async ({ page, context }) => {
	await openAccountsAsAdmin(page, context);
	const unique = `${Date.now()}-${Math.floor(Math.random() * 1000)}`;
	const email = `lifecycle-${unique}@example.com`;
	let displayName = `Lifecycle ${unique}`;
	const updatedName = `Lifecycle Updated ${unique}`;

	await page.getByRole('button', { name: 'Create account' }).first().click();
	const createDialog = page.getByRole('dialog', { name: 'Create user account' });
	await createDialog.getByLabel('Email').fill(email);
	await createDialog.getByLabel('Display name').fill(displayName);
	await createDialog.getByLabel('Initial password').fill('valid-password-123');
	await createDialog.getByRole('button', { name: 'Create account' }).click();
	await expect(createDialog).toBeHidden();

	const row = page.getByRole('row').filter({ hasText: email });
	await expect(row).toBeVisible();
	await expect(row).toContainText(displayName);
	await expect(row).toContainText('Pending');
	await page.getByRole('button', { name: `Activate account ${displayName}` }).click();
	await expect(row).toContainText('Active');
	await expect(page.getByRole('status')).toContainText('activated');

	// The detail panel opens on the newly created account.
	const editName = page.getByLabel('Display name');
	await expect(editName).toHaveValue(displayName);
	await editName.fill(updatedName);
	await page.getByRole('button', { name: 'Save changes' }).click();
	await expect(page.getByText('Account updated.')).toBeVisible();
	await expect(row).toContainText(updatedName);
	displayName = updatedName;

	await page.getByRole('button', { name: `Deactivate account ${displayName}` }).click();
	const deactivateDialog = page.getByRole('dialog', { name: 'Deactivate account' });
	await expect(deactivateDialog).toContainText('soft removal');
	await expect(deactivateDialog).toContainText(
		'Historical authorship and World membership records are preserved'
	);
	await deactivateDialog.getByLabel(/Reason/).fill('E2E cleanup');
	await deactivateDialog.getByRole('button', { name: 'Deactivate account' }).click();
	await expect(deactivateDialog).toBeHidden();

	await expect(row).toContainText('Deactivated');
	await expect(page.getByRole('status')).toContainText('deactivated');

	await page.getByRole('button', { name: `Reactivate account ${displayName}` }).click();
	await expect(row).toContainText('Active');
	await expect(page.getByRole('status')).toContainText('reactivated');
	await expect(page.getByLabel('Display name')).toHaveValue(displayName);
});

test('duplicate email conflict is surfaced as a field error without losing the draft', async ({
	page,
	context
}) => {
	await openAccountsAsAdmin(page, context);
	await page.getByRole('button', { name: 'Create account' }).first().click();
	const dialog = page.getByRole('dialog', { name: 'Create user account' });
	await dialog.getByLabel('Email').fill('ADMIN@rossete.local');
	await dialog.getByLabel('Display name').fill('Duplicate Attempt');
	await dialog.getByLabel('Initial password').fill('valid-password-123');
	await dialog.getByRole('button', { name: 'Create account' }).click();
	await expect(dialog.getByText('An account with this email already exists.')).toBeVisible();
	await expect(dialog.getByLabel('Email')).toHaveValue('ADMIN@rossete.local');
	await expect(dialog.getByLabel('Display name')).toHaveValue('Duplicate Attempt');
});

test('empty, service error, and network error states provide clear recovery actions', async ({
	page,
	context
}) => {
	await openAccountsAsAdmin(page, context);

	// Empty state.
	await page.route('**/api/v1/admin/accounts*', async (route) => {
		if (route.request().method() === 'GET') {
			await route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ items: [], nextCursor: null })
			});
		} else {
			await route.continue();
		}
	});
	await page.getByRole('button', { name: 'Refresh' }).click();
	await expect(page.getByRole('heading', { name: 'No user accounts found' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Create account' }).first()).toBeVisible();

	// 503 service unavailable with retry guidance.
	await page.unroute('**/api/v1/admin/accounts*');
	await page.route('**/api/v1/admin/accounts*', async (route) => {
		if (route.request().method() === 'GET') {
			await route.fulfill({
				status: 503,
				contentType: 'application/json',
				headers: { 'retry-after': '5' },
				body: JSON.stringify({
					code: 'service_unavailable',
					message: 'Account service is temporarily unavailable. Try again shortly.',
					retryAfterSeconds: 5
				})
			});
		} else {
			await route.continue();
		}
	});
	await page.getByRole('button', { name: 'Refresh' }).click();
	const serviceAlert = page
		.getByRole('alert')
		.filter({ hasText: 'Account service temporarily unavailable' });
	await expect(serviceAlert).toBeVisible();
	await expect(serviceAlert).toContainText('Try again in 5 seconds.');
	await expect(serviceAlert.getByRole('button', { name: 'Retry' })).toBeVisible();

	// Network failure.
	await page.unroute('**/api/v1/admin/accounts*');
	await page.route('**/api/v1/admin/accounts*', async (route) => {
		if (route.request().method() === 'GET') {
			await route.abort('failed');
		} else {
			await route.continue();
		}
	});
	await page.getByRole('button', { name: 'Refresh' }).click();
	const networkAlert = page.getByRole('alert').filter({ hasText: 'Connection problem' });
	await expect(networkAlert).toBeVisible();

	// Retry recovers against the real backend.
	await page.unroute('**/api/v1/admin/accounts*');
	await networkAlert.getByRole('button', { name: 'Retry' }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByRole('row').filter({ hasText: 'admin@rossete.local' })).toBeVisible();
});
