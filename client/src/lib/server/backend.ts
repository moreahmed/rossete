import { ROSSETE_API_URL } from '$app/env/private';

export const SESSION_COOKIE = 'rossete_token';
export const REFRESH_COOKIE = 'rossete_refresh_token';

export function backendBaseUrl(): string {
	const configured = ROSSETE_API_URL || 'http://127.0.0.1:8080';
	return configured.replace(/\/+$/, '');
}

export function errorMessageForStatus(status: number): string {
	switch (status) {
		case 400:
			return 'The request was invalid. Review the filters and try again.';
		case 401:
			return 'Authentication required or your account is inactive.';
		case 403:
			return 'Platform administrator access required.';
		case 404:
			return 'The requested resource was not found.';
		case 409:
			return 'The request conflicted with the current account state. Reload and try again.';
		case 503:
			return 'Account service is temporarily unavailable. Try again shortly.';
		default:
			return 'The account service could not complete the request.';
	}
}

export interface BackendErrorBody {
	code?: string;
	message?: string;
	fieldErrors?: { field: string; message: string }[];
	retryAfterSeconds?: number;
}

export async function readErrorBody(response: Response): Promise<BackendErrorBody> {
	try {
		const payload = (await response.json()) as BackendErrorBody;
		return payload ?? {};
	} catch {
		return {};
	}
}
