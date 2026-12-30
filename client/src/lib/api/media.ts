import { CardApiError, type ApiErrorPayload } from '#lib/api/cards.ts';

export type MediaStatus = 'active' | 'deleted';

export interface MediaAsset {
	id: string;
	worldId: string;
	name: string;
	tags: string[];
	kind: 'image';
	mimeType: 'image/jpeg' | 'image/png' | 'image/webp' | 'image/gif';
	byteSize: number;
	width: number;
	height: number;
	originalFilename: string;
	status: MediaStatus;
	usageCount: number;
	createdBy: string;
	updatedBy: string;
	createdAt: string;
	updatedAt: string;
	deletedAt: string | null;
	version: number;
}

export interface MediaPage {
	items: MediaAsset[];
	nextCursor: string | null;
}

export interface MediaCapabilities {
	canManage: boolean | null;
}

export interface ListMediaParams {
	query?: string;
	tag?: string[];
	usage?: 'used' | 'unused';
	status?: 'active' | 'deleted';
	cursor?: string;
	limit?: number;
}

export interface ListMediaResult {
	page: MediaPage;
	capabilities: MediaCapabilities;
}

export interface UploadMediaOptions {
	file: File;
	name?: string;
	tags?: string[];
	idempotencyKey: string;
}

export interface MediaUploadResult {
	asset: MediaAsset;
	etag: string | null;
}

export interface MediaContentResult {
	blob: Blob;
	etag: string | null;
}

const MEDIA_BASE_PATH = '/api/v1/worlds';
const MEDIA_CAPABILITY_HEADER = 'x-rossete-can-manage-media';

function parseCanManage(headers: Headers): boolean | null {
	const value = headers.get(MEDIA_CAPABILITY_HEADER);
	if (value === 'true') return true;
	if (value === 'false') return false;
	return null;
}

function statusMessage(status: number): string | null {
	switch (status) {
		case 400:
			return 'The media request was invalid. Check the values and try again.';
		case 401:
			return 'Authentication required or your account is inactive.';
		case 403:
			return 'You do not have permission to perform this action in this World.';
		case 404:
			return 'The requested media asset was not found or is not visible to you.';
		case 409:
			return 'The media asset cannot complete this action in its current state.';
		case 413:
			return 'The image is too large to upload.';
		case 415:
			return 'Only JPEG, PNG, WebP, or GIF images are supported.';
		case 422:
			return 'The media request could not be validated.';
		case 503:
			return 'The media service is temporarily unavailable. Try again shortly.';
		default:
			return null;
	}
}

async function parseError(response: Response, etag: string | null): Promise<CardApiError> {
	let payload: ApiErrorPayload = {};
	try {
		const text = await response.text();
		if (text) payload = JSON.parse(text) as ApiErrorPayload;
	} catch {
		payload = {};
	}
	return new CardApiError(
		response.status,
		payload.code ?? 'request_failed',
		payload.message ??
			statusMessage(response.status) ??
			'The media request could not be completed.',
		Array.isArray(payload.fieldErrors) ? payload.fieldErrors : [],
		typeof payload.retryAfterSeconds === 'number' ? payload.retryAfterSeconds : null,
		etag
	);
}

function mediaPath(worldId: string): string {
	return `${MEDIA_BASE_PATH}/${encodeURIComponent(worldId)}/media`;
}

export function mediaContentPath(
	worldId: string,
	mediaId: string,
	variant: 'original' | 'thumbnail' = 'thumbnail'
): string {
	const search = new URLSearchParams();
	if (variant !== 'original') search.set('variant', variant);
	const suffix = search.toString() ? `?${search.toString()}` : '';
	return `${mediaPath(worldId)}/${encodeURIComponent(mediaId)}/content${suffix}`;
}

export async function listMedia(
	worldId: string,
	params: ListMediaParams = {},
	signal?: AbortSignal
): Promise<ListMediaResult> {
	const search = new URLSearchParams();
	if (params.query?.trim()) search.set('query', params.query.trim());
	for (const tag of params.tag ?? []) {
		if (tag.trim()) search.append('tag', tag.trim());
	}
	if (params.usage) search.set('usage', params.usage);
	if (params.status) search.set('status', params.status);
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';

	let response: Response;
	try {
		response = await fetch(`${mediaPath(worldId)}${suffix}`, {
			credentials: 'same-origin',
			headers: { accept: 'application/json' },
			signal
		});
	} catch {
		throw new CardApiError(
			0,
			'network_error',
			'Unable to reach the media service. Check your connection and try again.'
		);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	const payload = (await response.json().catch(() => null)) as MediaPage | null;
	if (!payload || !Array.isArray(payload.items)) {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The media service returned an unexpected response.'
		);
	}
	return {
		page: {
			items: payload.items,
			nextCursor: typeof payload.nextCursor === 'string' ? payload.nextCursor : null
		},
		capabilities: { canManage: parseCanManage(response.headers) }
	};
}

export async function getMedia(
	worldId: string,
	mediaId: string,
	signal?: AbortSignal
): Promise<MediaAsset> {
	let response: Response;
	try {
		response = await fetch(`${mediaPath(worldId)}/${encodeURIComponent(mediaId)}`, {
			credentials: 'same-origin',
			headers: { accept: 'application/json' },
			signal
		});
	} catch {
		throw new CardApiError(
			0,
			'network_error',
			'Unable to reach the media service. Check your connection and try again.'
		);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	return (await response.json()) as MediaAsset;
}

export async function uploadMedia(
	worldId: string,
	options: UploadMediaOptions,
	signal?: AbortSignal
): Promise<MediaUploadResult> {
	const form = new FormData();
	form.set('file', options.file);
	if (options.name?.trim()) form.set('name', options.name.trim());
	for (const tag of options.tags ?? []) {
		if (tag.trim()) form.append('tags', tag.trim());
	}
	let response: Response;
	try {
		response = await fetch(mediaPath(worldId), {
			method: 'POST',
			credentials: 'same-origin',
			headers: {
				accept: 'application/json',
				'idempotency-key': options.idempotencyKey
			},
			body: form,
			signal
		});
	} catch {
		throw new CardApiError(
			0,
			'network_error',
			'Unable to reach the media service. Check your connection and try again.'
		);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	const asset = (await response.json().catch(() => null)) as MediaAsset | null;
	if (!asset || typeof asset.id !== 'string') {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The media service returned an unexpected response.'
		);
	}
	return { asset, etag };
}

export async function fetchMediaContent(
	worldId: string,
	mediaId: string,
	variant: 'original' | 'thumbnail' = 'thumbnail',
	signal?: AbortSignal
): Promise<MediaContentResult> {
	let response: Response;
	try {
		response = await fetch(mediaContentPath(worldId, mediaId, variant), {
			credentials: 'same-origin',
			headers: { accept: 'image/*' },
			signal
		});
	} catch {
		throw new CardApiError(
			0,
			'network_error',
			'Unable to load the media image. Check your connection and try again.'
		);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	return { blob: await response.blob(), etag };
}
