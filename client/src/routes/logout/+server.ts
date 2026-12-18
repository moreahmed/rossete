import { redirect } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { backendBaseUrl, REFRESH_COOKIE, SESSION_COOKIE } from '#lib/server/backend.ts';

export const POST: RequestHandler = async ({ cookies, fetch, url }) => {
	const accessToken = cookies.get(SESSION_COOKIE);
	const refreshToken = cookies.get(REFRESH_COOKIE);
	let revocationFailed = Boolean(accessToken || refreshToken);

	if (accessToken && refreshToken) {
		try {
			const response = await fetch(`${backendBaseUrl()}/api/v1/auth/logout`, {
				method: 'POST',
				headers: {
					accept: 'application/json',
					authorization: `Bearer ${accessToken}`,
					'content-type': 'application/json'
				},
				body: JSON.stringify({ refreshToken })
			});
			revocationFailed = !response.ok;
		} catch {
			revocationFailed = true;
		}
	}

	const cookieOptions = {
		path: '/',
		httpOnly: true,
		sameSite: 'lax' as const,
		secure: url.protocol === 'https:'
	};
	cookies.delete(SESSION_COOKIE, cookieOptions);
	cookies.delete(REFRESH_COOKIE, cookieOptions);

	redirect(303, revocationFailed ? '/login?logout=partial' : '/login');
};
