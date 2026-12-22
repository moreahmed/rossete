import type { LayoutServerLoad } from './$types';
import { backendBaseUrl, SESSION_COOKIE } from '#lib/server/backend.ts';

interface AuthenticatedAccountPayload {
	id?: string;
	email?: string;
	displayName?: string;
	status?: string;
	platformRole?: string;
}

const unauthenticatedSession = {
	authenticated: false,
	isPlatformAdmin: false,
	isSuperAdmin: false,
	account: null
};

export const load: LayoutServerLoad = async ({ cookies, fetch }) => {
	const token = cookies.get(SESSION_COOKIE);
	if (!token) {
		return { session: unauthenticatedSession };
	}

	try {
		const response = await fetch(`${backendBaseUrl()}/api/v1/auth/me`, {
			headers: {
				accept: 'application/json',
				authorization: `Bearer ${token}`
			}
		});
		if (!response.ok) {
			return { session: unauthenticatedSession };
		}

		const payload = (await response.json()) as AuthenticatedAccountPayload;
		if (!payload?.id || (payload.status && payload.status !== 'active')) {
			return { session: unauthenticatedSession };
		}

		const platformRole =
			payload.platformRole === 'platform_admin' ||
			payload.platformRole === 'super_admin' ||
			payload.platformRole === 'user'
				? payload.platformRole
				: 'user';
		return {
			session: {
				authenticated: true,
				isPlatformAdmin: platformRole === 'platform_admin' || platformRole === 'super_admin',
				isSuperAdmin: platformRole === 'super_admin',
				account: {
					id: payload.id,
					email: payload.email ?? '',
					displayName: payload.displayName ?? '',
					platformRole
				}
			}
		};
	} catch {
		return { session: unauthenticatedSession };
	}
};
