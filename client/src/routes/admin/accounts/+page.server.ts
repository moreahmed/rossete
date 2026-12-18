import { error } from '@sveltejs/kit';
/* eslint-disable @typescript-eslint/only-throw-error -- SvelteKit's error() returns a thrown HttpError */
import type { PageServerLoad } from './$types';
import {
	backendBaseUrl,
	errorMessageForStatus,
	readErrorBody,
	SESSION_COOKIE
} from '#lib/server/backend.ts';
import type { AccountPage } from '#lib/api/accounts.ts';

export const load: PageServerLoad = async ({ cookies, fetch, url }) => {
	const token = cookies.get(SESSION_COOKIE);
	if (!token) {
		throw error(401, 'Authentication required. Sign in with an account session to continue.');
	}

	const params = new URLSearchParams();
	for (const name of ['query', 'status', 'platformRole', 'cursor', 'limit']) {
		const value = url.searchParams.get(name);
		if (value) params.set(name, value);
	}
	const queryString = params.toString();
	const initialFilters = {
		query: url.searchParams.get('query') ?? '',
		status: url.searchParams.get('status') ?? '',
		platformRole: url.searchParams.get('platformRole') ?? ''
	};
	const initialCursor = url.searchParams.get('cursor');

	let response: Response;
	try {
		response = await fetch(
			`${backendBaseUrl()}/api/v1/admin/accounts${queryString ? `?${queryString}` : ''}`,
			{ headers: { authorization: `Bearer ${token}` } }
		);
	} catch {
		throw error(503, errorMessageForStatus(503));
	}

	if (response.status === 400) {
		const body = await readErrorBody(response);
		return {
			initialPage: { items: [], nextCursor: null } satisfies AccountPage,
			initialError: {
				code: body.code ?? 'validation_error',
				message: body.message ?? 'The account filters are invalid.',
				fieldErrors: body.fieldErrors ?? []
			},
			initialFilters,
			initialCursor: null
		};
	}
	if (response.status === 401) {
		throw error(401, 'Authentication required or your account is inactive.');
	}
	if (response.status === 403) {
		throw error(403, 'Platform administrator access required.');
	}
	if (!response.ok) {
		const message =
			response.status === 503
				? errorMessageForStatus(503)
				: ((await readErrorBody(response)).message ?? errorMessageForStatus(response.status));
		throw error(response.status >= 500 ? 503 : response.status, message);
	}

	const initialPage = (await response.json()) as AccountPage;
	return {
		initialPage,
		initialError: null,
		initialFilters,
		initialCursor
	};
};
