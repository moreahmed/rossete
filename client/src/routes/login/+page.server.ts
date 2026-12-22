import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import {
	backendBaseUrl,
	readErrorBody,
	REFRESH_COOKIE,
	SESSION_COOKIE
} from '#lib/server/backend.ts';

interface LoginResponse {
	accessToken: string;
	refreshToken: string;
	expiresAt: string;
	account: {
		id: string;
		email: string;
		displayName: string;
		status: 'pending' | 'active' | 'deactivated';
		platformRole: 'platform_admin' | 'super_admin' | 'user';
	};
}

interface LoginFieldErrors {
	email?: string;
	password?: string;
}

const unavailableMessage = 'Sign-in service is temporarily unavailable. Try again shortly.';

function safeRedirectTarget(url: URL): string | null {
	const target = url.searchParams.get('redirectTo');
	if (!target) return null;
	if (!target.startsWith('/') || target.startsWith('//')) return null;
	if (target === '/login' || target.startsWith('/login?') || target.startsWith('/api')) return null;
	return target;
}

export const load: PageServerLoad = async ({ parent, url }) => {
	const { session } = await parent();
	if (session.authenticated) {
		redirect(303, safeRedirectTarget(url) ?? (session.isPlatformAdmin ? '/admin/accounts' : '/'));
	}
	return {};
};

export const actions: Actions = {
	default: async ({ cookies, fetch, request, url }) => {
		const formData = await request.formData();
		const emailValue = formData.get('email');
		const passwordValue = formData.get('password');
		const email = typeof emailValue === 'string' ? emailValue.trim() : '';
		const password = typeof passwordValue === 'string' ? passwordValue : '';

		const errors: LoginFieldErrors = {};
		if (!email) {
			errors.email = 'Email is required.';
		} else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
			errors.email = 'Enter a valid email address.';
		}
		if (!password) {
			errors.password = 'Password is required.';
		}
		if (Object.keys(errors).length > 0) {
			return fail(400, { email, errors });
		}

		let response: Response;
		try {
			response = await fetch(`${backendBaseUrl()}/api/v1/auth/login`, {
				method: 'POST',
				headers: {
					accept: 'application/json',
					'content-type': 'application/json'
				},
				body: JSON.stringify({ email, password })
			});
		} catch {
			return fail(503, {
				email,
				message: unavailableMessage,
				retryAfterSeconds: 5
			});
		}

		if (response.ok) {
			let payload: LoginResponse;
			try {
				payload = (await response.json()) as LoginResponse;
			} catch {
				return fail(503, { email, message: unavailableMessage, retryAfterSeconds: 5 });
			}
			if (!payload?.accessToken || !payload.refreshToken || !payload.account) {
				return fail(503, { email, message: unavailableMessage, retryAfterSeconds: 5 });
			}

			const expiry = Date.parse(payload.expiresAt);
			const maxAge = Number.isFinite(expiry)
				? Math.max(60, Math.floor((expiry - Date.now()) / 1000))
				: 60 * 60;
			cookies.set(SESSION_COOKIE, payload.accessToken, {
				path: '/',
				httpOnly: true,
				sameSite: 'lax',
				secure: url.protocol === 'https:',
				maxAge
			});
			cookies.set(REFRESH_COOKIE, payload.refreshToken, {
				path: '/',
				httpOnly: true,
				sameSite: 'lax',
				secure: url.protocol === 'https:',
				maxAge: 7 * 24 * 60 * 60
			});

			const target =
				safeRedirectTarget(url) ??
				(payload.account.platformRole === 'platform_admin' ||
				payload.account.platformRole === 'super_admin'
					? '/admin/accounts'
					: '/');
			redirect(303, target);
		}

		const body = await readErrorBody(response);

		if (response.status === 401) {
			return fail(401, {
				email,
				message: 'Invalid email or password, or this account is not active.'
			});
		}

		if (response.status === 400 || response.status === 422) {
			const mapped: LoginFieldErrors = {};
			for (const fieldError of body.fieldErrors ?? []) {
				if (fieldError.field === 'email' && !mapped.email) mapped.email = fieldError.message;
				if (fieldError.field === 'password' && !mapped.password) {
					mapped.password = fieldError.message;
				}
			}
			if (Object.keys(mapped).length > 0) {
				return fail(response.status, { email, errors: mapped });
			}
			return fail(response.status, {
				email,
				message: body.message ?? 'Check your email and password and try again.'
			});
		}

		if (response.status === 429) {
			const headerSeconds = Number.parseInt(response.headers.get('retry-after') ?? '', 10);
			const seconds =
				typeof body.retryAfterSeconds === 'number'
					? body.retryAfterSeconds
					: Number.isFinite(headerSeconds)
						? headerSeconds
						: null;
			const retryText =
				seconds !== null ? ` Try again in ${seconds} seconds.` : ' Try again shortly.';
			return fail(429, {
				email,
				message: `Too many sign-in attempts.${retryText}`,
				retryAfterSeconds: seconds
			});
		}

		if (response.status === 503) {
			return fail(503, {
				email,
				message: body.message ?? unavailableMessage,
				retryAfterSeconds: body.retryAfterSeconds ?? 5
			});
		}

		return fail(503, { email, message: unavailableMessage, retryAfterSeconds: 5 });
	}
};
