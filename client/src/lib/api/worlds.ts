export type WorldStatus = 'active' | 'deleted';
export type WorldColorMode = 'light' | 'dark' | 'system';

export interface WorldTheme {
	colorMode?: WorldColorMode;
	accentColor?: string;
}

export interface World {
	id: string;
	ownerAccountId: string;
	name: string;
	description?: string | null;
	genre?: string | null;
	theme: WorldTheme;
	status: WorldStatus;
	createdAt: string;
	updatedAt: string;
	deletedAt?: string | null;
	version: number;
}

export interface WorldPage {
	items: World[];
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

export interface CreateWorldInput {
	name: string;
	description?: string | null;
	genre?: string | null;
	theme?: WorldTheme;
}

export interface UpdateWorldInput {
	name?: string;
	description?: string | null;
	genre?: string | null;
	theme?: WorldTheme;
}

export interface ListWorldsParams {
	query?: string;
	cursor?: string;
	limit?: number;
}

export interface WorldResult {
	world: World;
	etag: string | null;
}

export interface AiPreferences {
	assistantEnabled: boolean;
	entityDetectionEnabled: boolean;
	autoLinkingEnabled: boolean;
}

export interface AppearancePreferences {
	colorMode: WorldColorMode;
	accentColor: string | null;
}

export interface WorldPreferences {
	worldId: string;
	ai: AiPreferences;
	appearance: AppearancePreferences;
	updatedAt: string;
	version: number;
}

export interface UpdateAiPreferencesInput {
	assistantEnabled?: boolean;
	entityDetectionEnabled?: boolean;
	autoLinkingEnabled?: boolean;
}

export interface UpdateAppearancePreferencesInput {
	colorMode?: WorldColorMode;
	accentColor?: string | null;
}

export interface UpdateWorldPreferencesInput {
	ai?: UpdateAiPreferencesInput;
	appearance?: UpdateAppearancePreferencesInput;
}

export interface WorldPreferencesResult {
	preferences: WorldPreferences;
	etag: string | null;
	canUpdate: boolean | null;
}

export class WorldApiError extends Error {
	status: number;
	code: string;
	fieldErrors: FieldError[];
	retryAfterSeconds: number | null;
	etag: string | null;

	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: FieldError[] = [],
		retryAfterSeconds: number | null = null,
		etag: string | null = null
	) {
		super(message);
		this.name = 'WorldApiError';
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.retryAfterSeconds = retryAfterSeconds;
		this.etag = etag;
	}
}

const BASE_PATH = '/api/v1/worlds';

function parseRetryAfter(headers: Headers): number | null {
	const raw = headers.get('retry-after');
	if (!raw) return null;
	const seconds = Number(raw);
	if (Number.isFinite(seconds) && seconds >= 0) return Math.ceil(seconds);
	const date = Date.parse(raw);
	if (Number.isFinite(date)) return Math.max(0, Math.ceil((date - Date.now()) / 1000));
	return null;
}

function statusMessage(status: number): string | null {
	switch (status) {
		case 400:
			return 'The World request was invalid. Check the values and try again.';
		case 401:
			return 'Authentication required or your account is inactive.';
		case 403:
			return 'You do not have permission to perform this action in this World.';
		case 404:
			return 'The World was not found or is not visible to you.';
		case 409:
			return 'The World cannot complete this action in its current state. Reload and try again.';
		case 412:
			return 'This World was changed by someone else. Reload the latest version and try again.';
		case 428:
			return 'A current World version is required for this change. Reload and try again.';
		case 503:
			return 'World service is temporarily unavailable. Try again shortly.';
		default:
			return null;
	}
}

interface RequestResult<T> {
	data: T;
	etag: string | null;
	headers: Headers;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<RequestResult<T>> {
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
		throw new WorldApiError(
			0,
			'network_error',
			'Unable to reach the World service. Check your connection and try again.'
		);
	}

	const etag = response.headers.get('etag');

	if (response.status === 204) {
		return { data: undefined as T, etag, headers: response.headers };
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
		throw new WorldApiError(
			response.status,
			errorPayload.code ?? 'request_failed',
			errorPayload.message ??
				statusMessage(response.status) ??
				'The World request could not be completed.',
			Array.isArray(errorPayload.fieldErrors) ? errorPayload.fieldErrors : [],
			typeof errorPayload.retryAfterSeconds === 'number'
				? errorPayload.retryAfterSeconds
				: parseRetryAfter(response.headers),
			etag
		);
	}

	if (payload === null) {
		throw new WorldApiError(
			response.status,
			'invalid_response',
			'The World service returned an unexpected response.'
		);
	}

	return { data: payload as T, etag, headers: response.headers };
}

async function requestWorld(path: string, init: RequestInit = {}): Promise<WorldResult> {
	const result = await request<World>(path, init);
	return { world: result.data, etag: result.etag };
}

export function etagForWorld(world: World, etag?: string | null): string {
	return etag || `"${world.version}"`;
}

export function etagForPreferences(preferences: WorldPreferences, etag?: string | null): string {
	return etag || `"${preferences.version}"`;
}

export async function listWorlds(
	params: ListWorldsParams = {},
	signal?: AbortSignal
): Promise<WorldPage> {
	const search = new URLSearchParams();
	if (params.query?.trim()) search.set('query', params.query.trim());
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<WorldPage>(`${BASE_PATH}${suffix}`, { signal });
	return result.data;
}

export async function listDeletedWorlds(
	params: Pick<ListWorldsParams, 'cursor' | 'limit'> = {},
	signal?: AbortSignal
): Promise<WorldPage> {
	const search = new URLSearchParams();
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';
	const result = await request<WorldPage>(`${BASE_PATH}/deleted${suffix}`, { signal });
	return result.data;
}

export async function createWorld(
	input: CreateWorldInput,
	idempotencyKey?: string
): Promise<WorldResult> {
	const headers: Record<string, string> = {};
	if (idempotencyKey) headers['idempotency-key'] = idempotencyKey;
	return requestWorld(BASE_PATH, {
		method: 'POST',
		headers,
		body: JSON.stringify(input)
	});
}

export async function getWorld(id: string, signal?: AbortSignal): Promise<WorldResult> {
	return requestWorld(`${BASE_PATH}/${encodeURIComponent(id)}`, { signal });
}

export async function updateWorld(
	id: string,
	input: UpdateWorldInput,
	etag: string
): Promise<WorldResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	return requestWorld(`${BASE_PATH}/${encodeURIComponent(id)}`, {
		method: 'PATCH',
		headers,
		body: JSON.stringify(input)
	});
}

export async function deleteWorld(id: string, etag: string): Promise<void> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	await request<void>(`${BASE_PATH}/${encodeURIComponent(id)}`, {
		method: 'DELETE',
		headers
	});
}

export async function restoreWorld(id: string, etag: string): Promise<WorldResult> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	return requestWorld(`${BASE_PATH}/${encodeURIComponent(id)}/restore`, {
		method: 'POST',
		headers
	});
}

function preferencesResult(result: RequestResult<WorldPreferences>): WorldPreferencesResult {
	const capabilityHeader = result.headers.get('x-rossete-can-update-preferences');
	const canUpdate =
		capabilityHeader === 'true' ? true : capabilityHeader === 'false' ? false : null;
	return {
		preferences: result.data,
		etag: result.etag,
		canUpdate
	};
}

export async function getWorldPreferences(
	id: string,
	signal?: AbortSignal
): Promise<WorldPreferencesResult> {
	const result = await request<WorldPreferences>(
		`${BASE_PATH}/${encodeURIComponent(id)}/preferences`,
		{ signal }
	);
	return preferencesResult(result);
}

export async function updateWorldPreferences(
	id: string,
	input: UpdateWorldPreferencesInput,
	etag: string
): Promise<WorldPreferencesResult> {
	const headers: Record<string, string> = {
		'content-type': 'application/merge-patch+json'
	};
	if (etag) headers['if-match'] = etag;
	const result = await request<WorldPreferences>(
		`${BASE_PATH}/${encodeURIComponent(id)}/preferences`,
		{
			method: 'PATCH',
			headers,
			body: JSON.stringify(input)
		}
	);
	return preferencesResult(result);
}

export async function resetWorldPreferences(
	id: string,
	etag: string
): Promise<WorldPreferencesResult> {
	const headers: Record<string, string> = {};
	if (etag) headers['if-match'] = etag;
	const result = await request<WorldPreferences>(
		`${BASE_PATH}/${encodeURIComponent(id)}/preferences`,
		{
			method: 'DELETE',
			headers
		}
	);
	return preferencesResult(result);
}
