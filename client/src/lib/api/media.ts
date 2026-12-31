import { CardApiError, type ApiErrorPayload } from '#lib/api/cards.ts';

export type MediaStatus = 'active' | 'deleted';
export type MediaVariant = 'original' | 'thumbnail';
export type MediaMimeType = 'image/jpeg' | 'image/png' | 'image/webp' | 'image/gif';
export type MediaUsageResourceType = 'card' | 'cardTemplate';
export type MediaUsageRole = 'cover' | 'contentBlock';

export interface MediaAsset {
	id: string;
	worldId: string;
	name: string;
	tags: string[];
	kind: 'image';
	mimeType: MediaMimeType;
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

export interface MediaAssetResult {
	asset: MediaAsset;
	etag: string | null;
	capabilities: MediaCapabilities;
}

export interface MediaTag {
	tag: string;
	count: number;
}

export interface MediaTagListResult {
	items: MediaTag[];
}

export interface MediaUsage {
	resourceType: MediaUsageResourceType;
	resourceId: string;
	resourceName: string;
	role: MediaUsageRole;
	blockId: string | null;
}

export interface MediaUsagePage {
	items: MediaUsage[];
	nextCursor: string | null;
}

export interface ListMediaParams {
	query?: string;
	tag?: string[];
	usage?: 'used' | 'unused';
	status?: MediaStatus;
	cursor?: string;
	limit?: number;
}

export interface ListMediaResult {
	page: MediaPage;
	capabilities: MediaCapabilities;
}

export interface MediaUploadProgress {
	loaded: number;
	total: number;
	percent: number;
}

export interface UploadMediaOptions {
	file: File;
	name?: string;
	tags?: string[];
	idempotencyKey: string;
	onProgress?: (progress: MediaUploadProgress) => void;
}

export interface MediaUploadResult {
	asset: MediaAsset;
	etag: string | null;
}

export interface UpdateMediaInput {
	name?: string;
	tags?: string[];
}

export interface ListMediaUsagesParams {
	cursor?: string;
	limit?: number;
}

export interface FetchMediaContentOptions {
	signal?: AbortSignal;
	ifNoneMatch?: string | null;
}

export interface MediaContentResult {
	blob: Blob | null;
	etag: string | null;
	notModified: boolean;
}

const MEDIA_BASE_PATH = '/api/v1/worlds';
const MEDIA_CAPABILITY_HEADER = 'x-rossete-can-manage-media';
const NETWORK_MESSAGE = 'Unable to reach the media service. Check your connection and try again.';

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
		case 412:
			return 'This image was changed by someone else. Reload the latest version and try again.';
		case 413:
			return 'The image is too large to upload.';
		case 415:
			return 'Only JPEG, PNG, WebP, or GIF images are supported.';
		case 422:
			return 'The media request could not be validated.';
		case 428:
			return 'A current image version is required for this change. Reload and try again.';
		case 503:
			return 'The media service is temporarily unavailable. Try again shortly.';
		default:
			return null;
	}
}

function errorFromStatus(status: number, text: string, etag: string | null): CardApiError {
	let payload: ApiErrorPayload = {};
	if (text) {
		try {
			payload = JSON.parse(text) as ApiErrorPayload;
		} catch {
			payload = {};
		}
	}
	return new CardApiError(
		status,
		payload.code ?? 'request_failed',
		payload.message ?? statusMessage(status) ?? 'The media request could not be completed.',
		Array.isArray(payload.fieldErrors) ? payload.fieldErrors : [],
		typeof payload.retryAfterSeconds === 'number' ? payload.retryAfterSeconds : null,
		etag
	);
}

async function parseError(response: Response, etag: string | null): Promise<CardApiError> {
	const text = await response.text().catch(() => '');
	return errorFromStatus(response.status, text, etag);
}

function mediaPath(worldId: string): string {
	return `${MEDIA_BASE_PATH}/${encodeURIComponent(worldId)}/media`;
}

function mediaItemPath(worldId: string, mediaId: string): string {
	return `${mediaPath(worldId)}/${encodeURIComponent(mediaId)}`;
}

export function mediaContentPath(
	worldId: string,
	mediaId: string,
	variant: MediaVariant = 'thumbnail'
): string {
	const search = new URLSearchParams();
	if (variant !== 'original') search.set('variant', variant);
	const suffix = search.toString() ? `?${search.toString()}` : '';
	return `${mediaItemPath(worldId, mediaId)}/content${suffix}`;
}

async function readJson<T>(response: Response): Promise<T> {
	const payload = (await response.json().catch(() => null)) as T | null;
	if (payload === null || payload === undefined) {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The media service returned an unexpected response.'
		);
	}
	return payload;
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
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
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

export async function listMediaTags(
	worldId: string,
	signal?: AbortSignal
): Promise<MediaTagListResult> {
	let response: Response;
	try {
		response = await fetch(`${MEDIA_BASE_PATH}/${encodeURIComponent(worldId)}/media-tags`, {
			credentials: 'same-origin',
			headers: { accept: 'application/json' },
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	if (!response.ok) throw await parseError(response, response.headers.get('etag'));
	const payload = (await response.json().catch(() => null)) as MediaTagListResult | null;
	if (!payload || !Array.isArray(payload.items)) {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The media service returned an unexpected response.'
		);
	}
	return { items: payload.items };
}

export async function getMediaAsset(
	worldId: string,
	mediaId: string,
	signal?: AbortSignal
): Promise<MediaAssetResult> {
	let response: Response;
	try {
		response = await fetch(mediaItemPath(worldId, mediaId), {
			credentials: 'same-origin',
			headers: { accept: 'application/json' },
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	const asset = await readJson<MediaAsset>(response);
	return { asset, etag, capabilities: { canManage: parseCanManage(response.headers) } };
}

export async function getMedia(
	worldId: string,
	mediaId: string,
	signal?: AbortSignal
): Promise<MediaAsset> {
	const result = await getMediaAsset(worldId, mediaId, signal);
	return result.asset;
}

function uploadWithProgress(
	worldId: string,
	form: FormData,
	idempotencyKey: string,
	onProgress: (progress: MediaUploadProgress) => void,
	signal?: AbortSignal
): Promise<MediaUploadResult> {
	return new Promise((resolve, reject) => {
		if (signal?.aborted) {
			reject(new DOMException('Upload aborted.', 'AbortError'));
			return;
		}
		const xhr = new XMLHttpRequest();
		const cleanup = () => signal?.removeEventListener('abort', abort);
		const abort = () => xhr.abort();
		xhr.open('POST', mediaPath(worldId));
		xhr.withCredentials = true;
		xhr.setRequestHeader('accept', 'application/json');
		xhr.setRequestHeader('idempotency-key', idempotencyKey);
		signal?.addEventListener('abort', abort, { once: true });

		xhr.upload.onprogress = (event) => {
			if (!event.lengthComputable) return;
			const percent = event.total > 0 ? Math.round((event.loaded / event.total) * 100) : 0;
			onProgress({ loaded: event.loaded, total: event.total, percent });
		};
		xhr.onerror = () => {
			cleanup();
			reject(new CardApiError(0, 'network_error', NETWORK_MESSAGE));
		};
		xhr.onabort = () => {
			cleanup();
			reject(new DOMException('Upload aborted.', 'AbortError'));
		};
		xhr.ontimeout = () => {
			cleanup();
			reject(new CardApiError(0, 'network_error', NETWORK_MESSAGE));
		};
		xhr.onload = () => {
			cleanup();
			const etag = xhr.getResponseHeader('etag');
			if (xhr.status < 200 || xhr.status >= 300) {
				reject(errorFromStatus(xhr.status, xhr.responseText, etag));
				return;
			}
			let payload: MediaAsset | null;
			try {
				payload = JSON.parse(xhr.responseText) as MediaAsset;
			} catch {
				payload = null;
			}
			if (!payload || typeof payload.id !== 'string') {
				reject(
					new CardApiError(
						xhr.status,
						'invalid_response',
						'The media service returned an unexpected response.'
					)
				);
				return;
			}
			resolve({ asset: payload, etag });
		};
		xhr.send(form);
	});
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
	if (options.onProgress && typeof XMLHttpRequest !== 'undefined') {
		options.onProgress({ loaded: 0, total: options.file.size, percent: 0 });
		return uploadWithProgress(worldId, form, options.idempotencyKey, options.onProgress, signal);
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
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	const etag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, etag);
	const asset = await readJson<MediaAsset>(response);
	return { asset, etag };
}

export async function updateMedia(
	worldId: string,
	mediaId: string,
	input: UpdateMediaInput,
	etag: string,
	signal?: AbortSignal
): Promise<MediaAssetResult> {
	let response: Response;
	try {
		response = await fetch(mediaItemPath(worldId, mediaId), {
			method: 'PATCH',
			credentials: 'same-origin',
			headers: {
				accept: 'application/json',
				'content-type': 'application/merge-patch+json',
				'if-match': etag
			},
			body: JSON.stringify(input),
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	const responseEtag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, responseEtag);
	const asset = await readJson<MediaAsset>(response);
	return {
		asset,
		etag: responseEtag,
		capabilities: { canManage: parseCanManage(response.headers) }
	};
}

export async function deleteMedia(
	worldId: string,
	mediaId: string,
	etag: string,
	confirmInUse = false,
	signal?: AbortSignal
): Promise<void> {
	const search = new URLSearchParams();
	if (confirmInUse) search.set('confirmInUse', 'true');
	const suffix = search.toString() ? `?${search.toString()}` : '';
	let response: Response;
	try {
		response = await fetch(`${mediaItemPath(worldId, mediaId)}${suffix}`, {
			method: 'DELETE',
			credentials: 'same-origin',
			headers: { accept: 'application/json', 'if-match': etag },
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	if (response.status === 204) return;
	if (!response.ok) throw await parseError(response, response.headers.get('etag'));
}

export async function restoreMedia(
	worldId: string,
	mediaId: string,
	etag: string,
	signal?: AbortSignal
): Promise<MediaAssetResult> {
	let response: Response;
	try {
		response = await fetch(`${mediaItemPath(worldId, mediaId)}/restore`, {
			method: 'POST',
			credentials: 'same-origin',
			headers: { accept: 'application/json', 'if-match': etag },
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	const responseEtag = response.headers.get('etag');
	if (!response.ok) throw await parseError(response, responseEtag);
	const asset = await readJson<MediaAsset>(response);
	return {
		asset,
		etag: responseEtag,
		capabilities: { canManage: parseCanManage(response.headers) }
	};
}

export async function listMediaUsages(
	worldId: string,
	mediaId: string,
	params: ListMediaUsagesParams = {},
	signal?: AbortSignal
): Promise<MediaUsagePage> {
	const search = new URLSearchParams();
	if (params.cursor) search.set('cursor', params.cursor);
	if (params.limit !== undefined) search.set('limit', String(params.limit));
	const suffix = search.toString() ? `?${search.toString()}` : '';
	let response: Response;
	try {
		response = await fetch(`${mediaItemPath(worldId, mediaId)}/usages${suffix}`, {
			credentials: 'same-origin',
			headers: { accept: 'application/json' },
			signal
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new CardApiError(0, 'network_error', NETWORK_MESSAGE);
	}
	if (!response.ok) throw await parseError(response, response.headers.get('etag'));
	const payload = (await response.json().catch(() => null)) as MediaUsagePage | null;
	if (!payload || !Array.isArray(payload.items)) {
		throw new CardApiError(
			response.status,
			'invalid_response',
			'The media service returned an unexpected response.'
		);
	}
	return {
		items: payload.items,
		nextCursor: typeof payload.nextCursor === 'string' ? payload.nextCursor : null
	};
}

export async function fetchMediaContent(
	worldId: string,
	mediaId: string,
	variant: MediaVariant = 'thumbnail',
	options: FetchMediaContentOptions = {}
): Promise<MediaContentResult> {
	const headers = new Headers({ accept: 'image/*' });
	if (options.ifNoneMatch) headers.set('if-none-match', options.ifNoneMatch);
	let response: Response;
	try {
		response = await fetch(mediaContentPath(worldId, mediaId, variant), {
			credentials: 'same-origin',
			headers,
			signal: options.signal
		});
	} catch (error) {
		if (options.signal?.aborted) throw error;
		throw new CardApiError(
			0,
			'network_error',
			'Unable to load the media image. Check your connection and try again.'
		);
	}
	const etag = response.headers.get('etag');
	if (response.status === 304) {
		return {
			blob: null,
			etag: etag ?? options.ifNoneMatch ?? null,
			notModified: true
		};
	}
	if (!response.ok) throw await parseError(response, etag);
	return { blob: await response.blob(), etag, notModified: false };
}
