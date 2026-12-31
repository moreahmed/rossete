import { CardApiError } from '#lib/api/cards.ts';

export const MEDIA_MAX_UPLOAD_BYTES = 20 * 1024 * 1024;
export const MEDIA_MAX_TAGS = 20;
export const MEDIA_MAX_TAG_LENGTH = 50;
export const MEDIA_MAX_NAME_LENGTH = 200;
export const MEDIA_MIME_TYPES = ['image/jpeg', 'image/png', 'image/webp', 'image/gif'] as const;
export const MEDIA_ACCEPT = MEDIA_MIME_TYPES.join(',');

export function formatByteSize(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
	if (bytes < 1024) return `${bytes} B`;
	const units = ['KB', 'MB', 'GB'];
	let value = bytes / 1024;
	let index = 0;
	while (value >= 1024 && index < units.length - 1) {
		value /= 1024;
		index += 1;
	}
	const digits = value >= 10 ? 0 : 1;
	return `${value.toFixed(digits)} ${units[index]}`;
}

export function formatDimensions(width: number, height: number): string {
	return `${width} × ${height} px`;
}

export function parseTagsInput(value: string): string[] {
	const seen = new Set<string>();
	const tags: string[] = [];
	for (const part of value.split(/[,\n]/)) {
		const tag = part.trim().toLowerCase();
		if (!tag || seen.has(tag)) continue;
		seen.add(tag);
		tags.push(tag);
	}
	return tags;
}

export function validateAssetName(value: string): string | null {
	const name = value.trim();
	if (!name) return 'Enter a name for this image.';
	if (name.length > MEDIA_MAX_NAME_LENGTH) {
		return `Name must be ${MEDIA_MAX_NAME_LENGTH} characters or fewer.`;
	}
	return null;
}

export function validateTags(tags: string[]): string | null {
	if (tags.length > MEDIA_MAX_TAGS) {
		return `Use ${MEDIA_MAX_TAGS} tags or fewer.`;
	}
	const tooLong = tags.find((tag) => tag.length > MEDIA_MAX_TAG_LENGTH);
	if (tooLong) {
		return `Each tag must be ${MEDIA_MAX_TAG_LENGTH} characters or fewer.`;
	}
	return null;
}

export function validateUploadFile(file: File): string | null {
	if (file.size <= 0) return 'This file is empty. Choose a JPEG, PNG, WebP, or GIF image.';
	if (file.size > MEDIA_MAX_UPLOAD_BYTES) {
		return 'The image is too large. The maximum upload size is 20 MiB.';
	}
	if (file.type && !(MEDIA_MIME_TYPES as readonly string[]).includes(file.type)) {
		return 'Unsupported image type. Choose a JPEG, PNG, WebP, or GIF image.';
	}
	return null;
}

export function mediaErrorText(error: unknown): string {
	if (error instanceof CardApiError) {
		if (error.retryAfterSeconds !== null) {
			return `${error.message} Try again in ${error.retryAfterSeconds} seconds.`;
		}
		return error.message;
	}
	if (error instanceof DOMException && error.name === 'AbortError') return '';
	return 'An unexpected error occurred. Try again.';
}

export function isStaleMediaError(error: unknown): boolean {
	return (
		error instanceof CardApiError &&
		(error.status === 412 ||
			error.status === 428 ||
			error.code === 'precondition_failed' ||
			error.code === 'precondition_required' ||
			error.code === 'stale_version' ||
			error.code === 'version_conflict')
	);
}

export function isMediaInUseError(error: unknown): boolean {
	return error instanceof CardApiError && error.status === 409 && error.code === 'media_in_use';
}

export function isOfflineMediaError(error: unknown): boolean {
	return (
		error instanceof CardApiError &&
		(error.status === 0 || error.status === 503 || error.code === 'service_unavailable')
	);
}

export function isForbiddenMediaError(error: unknown): boolean {
	return error instanceof CardApiError && error.status === 403;
}

export function mapMediaFieldErrors(error: unknown): {
	fields: Record<string, string>;
	unmapped: string[];
} {
	if (!(error instanceof CardApiError)) return { fields: {}, unmapped: [] };
	const fields: Record<string, string> = {};
	const unmapped: string[] = [];
	for (const entry of error.fieldErrors) {
		const field = entry.field.trim();
		if (!field || field === 'request') {
			unmapped.push(entry.message);
		} else if (field === 'name') {
			fields.name = fields.name ? `${fields.name} ${entry.message}` : entry.message;
		} else if (field === 'tags' || field.startsWith('tags.') || field.startsWith('tags[')) {
			fields.tags = fields.tags ? `${fields.tags} ${entry.message}` : entry.message;
		} else {
			unmapped.push(`${field}: ${entry.message}`);
		}
	}
	return { fields, unmapped };
}

export function usageRoleLabel(role: 'cover' | 'contentBlock'): string {
	return role === 'cover' ? 'Cover image' : 'Content block';
}

export function usageResourceLabel(resourceType: 'card' | 'cardTemplate'): string {
	return resourceType === 'card' ? 'Card' : 'Card template';
}
