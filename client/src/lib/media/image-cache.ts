import { fetchMediaContent, type MediaVariant } from '#lib/api/media.ts';
import { isOfflineMediaError } from '#lib/media/format.ts';

export interface MediaImageRequest {
	worldId: string;
	mediaId: string;
	variant?: MediaVariant;
	etag?: string | null;
	signal?: AbortSignal;
}

export interface MediaImageResult {
	url: string;
	etag: string | null;
	fromCache: boolean;
}

interface CachedContent {
	cacheKey: string;
	baseKey: string;
	blob: Blob;
	etag: string | null;
}

const MAX_CACHE_ENTRIES = 160;
const cacheByKey = new Map<string, CachedContent>();
const latestByBase = new Map<string, CachedContent>();

function baseCacheKey(worldId: string, mediaId: string, variant: MediaVariant): string {
	return `${worldId}:${mediaId}:${variant}`;
}

function contentCacheKey(baseKey: string, etag: string | null): string {
	return `${baseKey}:${etag ?? 'latest'}`;
}

function remember(entry: CachedContent): void {
	cacheByKey.set(entry.cacheKey, entry);
	latestByBase.set(entry.baseKey, entry);
	while (cacheByKey.size > MAX_CACHE_ENTRIES) {
		const oldestKey = cacheByKey.keys().next().value;
		if (!oldestKey) break;
		cacheByKey.delete(oldestKey);
	}
}

export function cachedMediaImage(
	worldId: string,
	mediaId: string,
	variant: MediaVariant,
	etag?: string | null
): CachedContent | null {
	const baseKey = baseCacheKey(worldId, mediaId, variant);
	if (etag) {
		const exact = cacheByKey.get(contentCacheKey(baseKey, etag));
		if (exact) return exact;
	}
	return latestByBase.get(baseKey) ?? null;
}

export function invalidateMediaImage(
	worldId: string,
	mediaId: string,
	variant?: MediaVariant
): void {
	const variants: MediaVariant[] = variant ? [variant] : ['thumbnail', 'original'];
	for (const entryVariant of variants) {
		const baseKey = baseCacheKey(worldId, mediaId, entryVariant);
		const latest = latestByBase.get(baseKey);
		if (latest) cacheByKey.delete(latest.cacheKey);
		latestByBase.delete(baseKey);
		for (const [key, entry] of cacheByKey) {
			if (entry.baseKey === baseKey) cacheByKey.delete(key);
		}
	}
}

export function clearMediaImageCache(): void {
	cacheByKey.clear();
	latestByBase.clear();
}

/**
 * Fetches authenticated image bytes and caches them in memory by asset id,
 * variant, and content ETag. Object URLs are created per consumer and must be
 * released with revokeMediaImageUrl.
 */
export async function loadMediaImage(request: MediaImageRequest): Promise<MediaImageResult> {
	const variant = request.variant ?? 'thumbnail';
	const baseKey = baseCacheKey(request.worldId, request.mediaId, variant);
	const cached = cachedMediaImage(request.worldId, request.mediaId, variant, request.etag);

	if (cached && (!request.etag || request.etag === cached.etag)) {
		return {
			url: URL.createObjectURL(cached.blob),
			etag: cached.etag,
			fromCache: true
		};
	}

	try {
		const result = await fetchMediaContent(request.worldId, request.mediaId, variant, {
			signal: request.signal,
			ifNoneMatch: cached?.etag ?? request.etag ?? null
		});
		if (result.notModified && cached) {
			return {
				url: URL.createObjectURL(cached.blob),
				etag: cached.etag,
				fromCache: true
			};
		}
		if (!result.blob) {
			throw new Error('The media service returned no image bytes.');
		}
		const entry: CachedContent = {
			cacheKey: contentCacheKey(baseKey, result.etag),
			baseKey,
			blob: result.blob,
			etag: result.etag
		};
		remember(entry);
		return {
			url: URL.createObjectURL(result.blob),
			etag: result.etag,
			fromCache: false
		};
	} catch (error) {
		if (request.signal?.aborted) throw error;
		if (cached && isOfflineMediaError(error)) {
			return {
				url: URL.createObjectURL(cached.blob),
				etag: cached.etag,
				fromCache: true
			};
		}
		throw error;
	}
}

export function revokeMediaImageUrl(url: string | null | undefined): void {
	if (!url) return;
	if (typeof URL !== 'undefined' && typeof URL.revokeObjectURL === 'function') {
		URL.revokeObjectURL(url);
	}
}
