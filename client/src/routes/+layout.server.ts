import type { LayoutServerLoad } from './$types';
import { backendBaseUrl, SESSION_COOKIE } from '#lib/server/backend.ts';

export const load: LayoutServerLoad = async ({ cookies, fetch }) => {
	const token = cookies.get(SESSION_COOKIE);
	if (!token) {
		return { session: { authenticated: false, isPlatformAdmin: false } };
	}

	try {
		const response = await fetch(`${backendBaseUrl()}/api/v1/admin/accounts?limit=1`, {
			headers: { authorization: `Bearer ${token}` }
		});
		if (response.ok) {
			return { session: { authenticated: true, isPlatformAdmin: true } };
		}
		if (response.status === 403) {
			return { session: { authenticated: true, isPlatformAdmin: false } };
		}
		return { session: { authenticated: false, isPlatformAdmin: false } };
	} catch {
		return { session: { authenticated: false, isPlatformAdmin: false } };
	}
};
