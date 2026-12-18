export type AccountStatus = 'pending' | 'active' | 'deactivated';
export type PlatformRole = 'platform_admin' | 'user';

export interface Account {
	id: string;
	email: string;
	displayName: string;
	avatarUrl: string | null;
	status: AccountStatus;
	platformRole: PlatformRole;
	createdAt: string;
	updatedAt: string;
	deactivatedAt: string | null;
	version: number;
}

export interface AccountPage {
	items: Account[];
	nextCursor: string | null;
}

export interface FieldError {
	field: string;
	message: string;
}

export interface ApiErrorPayload {
	code?: string;
	message?: string;
	fieldErrors?: FieldError[];
	retryAfterSeconds?: number;
}

export interface CreateAccountInput {
	email: string;
	displayName: string;
	initialPassword: string;
	avatarUrl?: string | null;
	platformRole?: PlatformRole;
	status?: AccountStatus;
}

export interface UpdateAccountInput {
	displayName?: string;
	avatarUrl?: string | null;
	platformRole?: PlatformRole;
}

export interface ListAccountsParams {
	query?: string;
	status?: AccountStatus;
	platformRole?: PlatformRole;
	cursor?: string;
	limit?: number;
}

export class ApiError extends Error {
	status: number;
	code: string;
	fieldErrors: FieldError[];
	retryAfterSeconds: number | null;

	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: FieldError[] = [],
		retryAfterSeconds: number | null = null
	) {
		super(message);
		this.name = 'ApiError';
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.retryAfterSeconds = retryAfterSeconds;
	}
}

const BASE_PATH = '/api/v1/admin/accounts';

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) {
		headers.set('content-type', 'application/json');
	}

	let response: Response;
	try {
		response = await fetch(path, {
			credentials: 'same-origin',
			...init,
			headers
		});
	} catch {
		throw new ApiError(
			0,
			'network_error',
			'Unable to reach the account service. Check your connection and try again.'
		);
	}

	if (response.status === 204) {
		return undefined as T;
	}

	const text = await response.text();
	let payload: unknown = null;
	if (text) {
		try {
			payload = JSON.parse(text);
		} catch {
			payload = null;
		}
	}

	if (!response.ok) {
		const errorPayload = (payload ?? {}) as ApiErrorPayload;
		throw new ApiError(
			response.status,
			errorPayload.code ?? 'request_failed',
			errorPayload.message ??
				statusMessage(response.status) ??
				'The request could not be completed.',
			Array.isArray(errorPayload.fieldErrors) ? errorPayload.fieldErrors : [],
			typeof errorPayload.retryAfterSeconds === 'number' ? errorPayload.retryAfterSeconds : null
		);
	}

	if (payload === null) {
		throw new ApiError(
			response.status,
			'invalid_response',
			'The account service returned an unexpected response.'
		);
	}
	return payload as T;
}

function statusMessage(status: number): string | null {
	if (status === 401) return 'Authentication required or your account is inactive.';
	if (status === 403) return 'Platform administrator access is required.';
	if (status === 404) return 'The requested account was not found.';
	if (status === 503) return 'Account service is temporarily unavailable. Try again shortly.';
	return null;
}

export async function listAccounts(
	params: ListAccountsParams = {},
	signal?: AbortSignal
): Promise<AccountPage> {
	const search = new URLSearchParams();
	if (params.query?.trim()) search.set('query', params.query.trim());
	if (params.status) search.set('status', params.status);
	if (params.platformRole) search.set('platformRole', params.platformRole);
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';
	return request<AccountPage>(`${BASE_PATH}${suffix}`, { signal });
}

export async function getAccount(id: string): Promise<Account> {
	return request<Account>(`${BASE_PATH}/${encodeURIComponent(id)}`);
}

export async function createAccount(input: CreateAccountInput): Promise<Account> {
	const body: CreateAccountInput = {
		email: input.email,
		displayName: input.displayName,
		initialPassword: input.initialPassword,
		platformRole: input.platformRole ?? 'user',
		status: input.status ?? 'pending'
	};
	if (input.avatarUrl !== undefined && input.avatarUrl !== null && input.avatarUrl.trim() !== '') {
		body.avatarUrl = input.avatarUrl;
	}
	return request<Account>(BASE_PATH, {
		method: 'POST',
		body: JSON.stringify(body)
	});
}

export async function updateAccount(
	id: string,
	input: UpdateAccountInput,
	etag?: string | null
): Promise<Account> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	return request<Account>(`${BASE_PATH}/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		headers,
		body: JSON.stringify(input)
	});
}

export async function deactivateAccount(id: string, reason?: string): Promise<void> {
	const trimmed = reason?.trim();
	const init: RequestInit = { method: 'DELETE' };
	if (trimmed) {
		init.body = JSON.stringify({ reason: trimmed });
	}
	await request<void>(`${BASE_PATH}/${encodeURIComponent(id)}`, init);
}

export async function reactivateAccount(id: string): Promise<Account> {
	return request<Account>(`${BASE_PATH}/${encodeURIComponent(id)}/reactivate`, {
		method: 'POST'
	});
}

export async function activateAccount(id: string): Promise<Account> {
	return request<Account>(`${BASE_PATH}/${encodeURIComponent(id)}/activate`, {
		method: 'POST'
	});
}
