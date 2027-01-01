export interface Canvas {
	id: string;
	worldId: string;
	name: string;
	description: string | null;
	createdBy: string;
	updatedBy: string;
	createdAt: string;
	updatedAt: string;
	metadataVersion: number;
	sceneVersion: number;
}

export interface CanvasPage {
	items: Canvas[];
	nextCursor: string | null;
}

export type CanvasStatus = 'active' | 'archived';

export interface CanvasElement extends Record<string, unknown> {
	id: string;
	type: 'card' | 'image' | 'text' | 'shape' | 'frame' | 'draw';
	x: number;
	y: number;
	width?: number;
	height?: number;
	rotation?: number;
	locked?: boolean;
}

export interface CanvasGroup {
	id: string;
	name: string;
	childIds: string[];
	x?: number;
	y?: number;
	width?: number;
	height?: number;
}

export interface CanvasViewport {
	x: number;
	y: number;
	zoom: number;
}

export interface CanvasScene {
	canvasId: string;
	schemaVersion: number;
	sceneVersion: number;
	elements: CanvasElement[];
	groups: CanvasGroup[];
	viewport: CanvasViewport;
}

export interface CanvasErrorEnvelope {
	code?: string;
	message?: string;
	fieldErrors?: Record<string, string[]>;
	retryAfterSeconds?: number;
}

export class CanvasApiError extends Error {
	readonly status: number;
	readonly code: string;
	readonly fieldErrors: Record<string, string[]>;
	readonly retryAfterSeconds: number | null;
	readonly etag: string | null;

	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: Record<string, string[]> = {},
		retryAfterSeconds: number | null = null,
		etag: string | null = null
	) {
		super(message);
		this.name = 'CanvasApiError';
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.retryAfterSeconds = retryAfterSeconds;
		this.etag = etag;
	}
}

function readFieldErrors(value: unknown): Record<string, string[]> {
	if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
	const result: Record<string, string[]> = {};
	for (const [field, messages] of Object.entries(value)) {
		if (!Array.isArray(messages)) continue;
		result[field] = messages.filter((message): message is string => typeof message === 'string');
	}
	return result;
}

function path(worldId: string, resource: string): string {
	return `/api/v1/worlds/${encodeURIComponent(worldId)}/canvases${resource}`;
}

async function readJson(response: Response): Promise<unknown> {
	try {
		return await response.json();
	} catch {
		return null;
	}
}

async function request<T>(
	url: string,
	init: RequestInit = {}
): Promise<{ data: T; etag: string | null }> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) headers.set('content-type', 'application/json');

	let response: Response;
	try {
		response = await fetch(url, { credentials: 'same-origin', ...init, headers });
	} catch (error) {
		if (error instanceof Error && error.name === 'AbortError') throw error;
		throw new CanvasApiError(
			0,
			'offline',
			'Unable to reach Canvases. Your local scene draft is kept; reconnect and retry.'
		);
	}

	const etag = response.headers.get('etag');
	if (response.status === 204) return { data: undefined as T, etag };

	const payload = await readJson(response);
	if (!response.ok) {
		const error = payload && typeof payload === 'object' ? (payload as CanvasErrorEnvelope) : {};
		const retryHeader = response.headers.get('retry-after');
		const retryAfterSeconds =
			typeof error.retryAfterSeconds === 'number'
				? error.retryAfterSeconds
				: retryHeader && Number.isFinite(Number(retryHeader))
					? Number(retryHeader)
					: null;
		throw new CanvasApiError(
			response.status,
			typeof error.code === 'string' ? error.code : 'request_failed',
			typeof error.message === 'string'
				? error.message
				: `Canvases could not complete this request (${response.status}).`,
			readFieldErrors(error.fieldErrors),
			retryAfterSeconds,
			etag
		);
	}
	if (response.status !== 204 && (!payload || typeof payload !== 'object')) {
		throw new CanvasApiError(
			502,
			'invalid_response',
			'Canvases returned an unexpected response. Retry without discarding your changes.',
			{},
			null,
			etag
		);
	}
	return { data: payload as T, etag };
}

export async function listCanvases(
	worldId: string,
	options: {
		cursor?: string;
		limit?: number;
		q?: string;
		status?: CanvasStatus;
		signal?: AbortSignal;
	} = {}
) {
	const query = new URLSearchParams();
	if (options.cursor) query.set('cursor', options.cursor);
	query.set('limit', String(options.limit ?? 100));
	if (options.q?.trim()) query.set('q', options.q.trim());
	if (options.status && options.status !== 'active') query.set('status', options.status);
	return request<CanvasPage>(`${path(worldId, '')}?${query.toString()}`, {
		signal: options.signal
	});
}

export function createCanvas(
	worldId: string,
	input: { name: string; description?: string | null },
	idempotencyKey: string
) {
	return request<Canvas>(path(worldId, ''), {
		method: 'POST',
		headers: { 'Idempotency-Key': idempotencyKey },
		body: JSON.stringify(input)
	});
}

export function getCanvas(worldId: string, canvasId: string, signal?: AbortSignal) {
	return request<Canvas>(path(worldId, `/${encodeURIComponent(canvasId)}`), { signal });
}

export function updateCanvas(
	worldId: string,
	canvasId: string,
	input: { name?: string; description?: string | null },
	etag: string
) {
	return request<Canvas>(path(worldId, `/${encodeURIComponent(canvasId)}`), {
		method: 'PATCH',
		headers: { 'If-Match': etag, 'Content-Type': 'application/merge-patch+json' },
		body: JSON.stringify(input)
	});
}

export function archiveCanvas(worldId: string, canvasId: string, etag: string) {
	return request<void>(path(worldId, `/${encodeURIComponent(canvasId)}`), {
		method: 'DELETE',
		headers: { 'If-Match': etag }
	});
}

export function restoreCanvas(worldId: string, canvasId: string, etag: string) {
	return request<Canvas>(path(worldId, `/${encodeURIComponent(canvasId)}/restore`), {
		method: 'POST',
		headers: { 'If-Match': etag }
	});
}

export function getCanvasScene(worldId: string, canvasId: string, signal?: AbortSignal) {
	return request<CanvasScene>(path(worldId, `/${encodeURIComponent(canvasId)}/scene`), { signal });
}

export function replaceCanvasScene(
	worldId: string,
	canvasId: string,
	scene: CanvasScene,
	etag: string
) {
	return request<CanvasScene>(path(worldId, `/${encodeURIComponent(canvasId)}/scene`), {
		method: 'PUT',
		headers: { 'If-Match': etag },
		body: JSON.stringify(scene)
	});
}
