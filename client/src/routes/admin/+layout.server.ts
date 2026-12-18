import { error } from '@sveltejs/kit';
/* eslint-disable @typescript-eslint/only-throw-error -- SvelteKit's error() returns a thrown HttpError */
import type { LayoutServerLoad } from './$types';
import { backendBaseUrl, errorMessageForStatus, SESSION_COOKIE } from '#lib/server/backend.ts';

// Platform-admin route guard for every /admin route. Authorization is always
// verified by the backend; no role from client state is trusted.
export const load: LayoutServerLoad = async ({ cookies, fetch }) => {
	const token = cookies.get(SESSION_COOKIE);
	if (!token) {
		throw error(401, 'Authentication required. Sign in with an account session to continue.');
	}

	let response: Response;
	try {
		response = await fetch(`${backendBaseUrl()}/api/v1/admin/accounts?limit=1`, {
			headers: { authorization: `Bearer ${token}` }
		});
	} catch {
		throw error(503, errorMessageForStatus(503));
	}

	if (response.ok) {
		return {};
	}
	if (response.status === 401) {
		throw error(401, 'Authentication required or your account is inactive.');
	}
	if (response.status === 403) {
		throw error(403, 'Platform administrator access required.');
	}
	throw error(503, errorMessageForStatus(response.status));
};
