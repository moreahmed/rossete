import { CardApiError } from '#lib/api/cards.ts';
import { DocumentApiError } from '#lib/api/documents.ts';
import { WorldApiError } from '#lib/api/worlds.ts';
import type { PendingOperationRow, SyncErrorCode, SyncFailure } from './types.ts';

export class SyncStorageError extends Error {
	constructor(
		message = 'Local storage is unavailable or full. Changes are not saved on this device.'
	) {
		super(message);
		this.name = 'SyncStorageError';
	}
}

export interface ClassifiedSyncError extends SyncFailure {
	kind: 'retryable' | 'conflict' | 'blocked' | 'offline';
	status: number;
	etag: string | null;
}

interface ErrorLike {
	status?: unknown;
	code?: unknown;
	message?: unknown;
	fieldErrors?: unknown;
	retryAfterSeconds?: unknown;
	etag?: unknown;
}

function normalizeFieldErrors(value: unknown): Record<string, string[]> {
	if (!value) return {};
	if (Array.isArray(value)) {
		const result: Record<string, string[]> = {};
		for (const entry of value) {
			if (!entry || typeof entry !== 'object') continue;
			const item = entry as { field?: unknown; message?: unknown };
			const field = typeof item.field === 'string' && item.field.trim() ? item.field : 'request';
			const message =
				typeof item.message === 'string' && item.message.trim()
					? item.message
					: 'The service returned an incomplete validation error.';
			(result[field] ??= []).push(message);
		}
		return result;
	}
	if (typeof value === 'object') {
		const result: Record<string, string[]> = {};
		for (const [field, messages] of Object.entries(value as Record<string, unknown>)) {
			if (!Array.isArray(messages)) continue;
			result[field] = messages
				.filter(
					(message): message is string => typeof message === 'string' && message.trim().length > 0
				)
				.map((message) => message.trim());
		}
		return result;
	}
	return {};
}

export function classifySyncError(error: unknown, resourceType: string): ClassifiedSyncError {
	if (
		error instanceof CardApiError ||
		error instanceof WorldApiError ||
		error instanceof DocumentApiError
	) {
		return classifyStatus(error.status, error.code, error.message, error.fieldErrors, {
			retryAfterSeconds:
				'retryAfterSeconds' in error && typeof error.retryAfterSeconds === 'number'
					? error.retryAfterSeconds
					: null,
			etag: 'etag' in error && typeof error.etag === 'string' ? error.etag : null,
			resourceType
		});
	}
	const like = (error ?? {}) as ErrorLike;
	if (typeof like.status === 'number') {
		return classifyStatus(
			like.status,
			typeof like.code === 'string' ? like.code : 'request_failed',
			typeof like.message === 'string' ? like.message : 'The request could not be completed.',
			normalizeFieldErrors(like.fieldErrors),
			{
				retryAfterSeconds:
					typeof like.retryAfterSeconds === 'number' ? like.retryAfterSeconds : null,
				etag: typeof like.etag === 'string' ? like.etag : null,
				resourceType
			}
		);
	}
	return {
		kind: 'retryable',
		status: 0,
		code: 'dependency_unavailable',
		message: 'The service could not be reached. Your changes remain on this device.',
		retryAfterSeconds: null,
		etag: null
	};
}

function classifyStatus(
	status: number,
	rawCode: string,
	rawMessage: string,
	rawFieldErrors: unknown,
	context: { retryAfterSeconds: number | null; etag: string | null; resourceType: string }
): ClassifiedSyncError {
	const message = rawMessage || 'The request could not be completed.';
	const fieldErrors = normalizeFieldErrors(rawFieldErrors);
	const base = {
		status,
		etag: context.etag,
		message,
		fieldErrors: Object.keys(fieldErrors).length > 0 ? fieldErrors : undefined,
		retryAfterSeconds: context.retryAfterSeconds
	};
	const code = rawCode.toLowerCase();

	let syncCode: SyncErrorCode;
	let kind: ClassifiedSyncError['kind'];

	if (status === 0) {
		syncCode = 'dependency_unavailable';
		kind = typeof navigator !== 'undefined' && navigator.onLine === false ? 'offline' : 'retryable';
	} else if (status === 401) {
		syncCode = 'unauthenticated';
		kind = 'blocked';
	} else if (status === 403) {
		syncCode = context.resourceType === 'world' ? 'world_access_denied' : 'resource_access_denied';
		kind = 'blocked';
	} else if (status === 404) {
		syncCode = 'resource_not_found';
		kind = 'blocked';
	} else if (status === 400 || status === 422) {
		syncCode = 'validation_failed';
		kind = 'blocked';
	} else if (status === 409) {
		if (code.includes('idempotency')) {
			syncCode = 'idempotency_conflict';
			kind = 'conflict';
		} else {
			syncCode = 'stale_version';
			kind = 'conflict';
		}
	} else if (status === 412) {
		syncCode = 'stale_version';
		kind = 'conflict';
	} else if (status === 428) {
		syncCode = 'stale_version';
		kind = 'blocked';
	} else if (status === 429) {
		syncCode = 'rate_limited';
		kind = 'retryable';
	} else if (status === 408 || status >= 500) {
		syncCode = 'dependency_unavailable';
		kind = 'retryable';
	} else {
		syncCode = 'dependency_unavailable';
		kind = 'blocked';
	}

	return {
		...base,
		code: syncCode,
		kind
	};
}

export function syncFailureFromError(error: unknown, resourceType: string): SyncFailure {
	const classified = classifySyncError(error, resourceType);
	return {
		code: classified.code,
		message: classified.message,
		...(classified.fieldErrors ? { fieldErrors: classified.fieldErrors } : {}),
		retryAfterSeconds: classified.retryAfterSeconds ?? null
	};
}

/** Reconstruct a card API error so existing field-mapping and conflict UI stays authoritative. */
export function operationToCardApiError(operation: PendingOperationRow): CardApiError {
	const code = operation.lastErrorCode ?? 'dependency_unavailable';
	const originalStatus =
		typeof operation.lastErrorStatus === 'number' ? operation.lastErrorStatus : 0;
	let status = originalStatus;
	let apiCode = code;
	if (code === 'validation_failed') {
		status = 422;
		apiCode = 'validation_error';
	} else if (code === 'stale_version') {
		if (status !== 409 && status !== 428) status = 412;
		apiCode = 'precondition_failed';
	} else if (code === 'idempotency_conflict') {
		status = 409;
		apiCode = 'idempotency_key_reused';
	} else if (code === 'resource_not_found') {
		status = 404;
		apiCode = 'not_found';
	} else if (code === 'resource_access_denied' || code === 'world_access_denied') {
		status = 403;
		apiCode = 'forbidden';
	} else if (code === 'unauthenticated') {
		status = 401;
		apiCode = 'unauthorized';
	} else if (code === 'rate_limited') {
		status = 429;
		apiCode = 'rate_limited';
	} else if (code === 'dependency_unavailable') {
		if (originalStatus <= 0 || originalStatus < 400) {
			status = 0;
			apiCode = 'network_error';
		} else {
			apiCode = 'service_unavailable';
		}
	} else if (status < 400) {
		status = 0;
		apiCode = 'network_error';
	}
	const fieldErrors = Object.entries(operation.lastFieldErrors ?? {}).flatMap(([field, messages]) =>
		messages.map((message) => ({ field, message }))
	);
	return new CardApiError(
		status,
		apiCode,
		operation.lastErrorMessage ?? 'The Card change could not be saved. Try again.',
		fieldErrors,
		operation.lastRetryAfterSeconds ?? null
	);
}

/** Reconstruct a documents API error for the hierarchy dialog and content block editor. */
export function operationToDocumentApiError(operation: PendingOperationRow): DocumentApiError {
	const code = operation.lastErrorCode ?? 'dependency_unavailable';
	const originalStatus =
		typeof operation.lastErrorStatus === 'number' ? operation.lastErrorStatus : 0;
	let status = originalStatus;
	let apiCode = code;
	if (code === 'validation_failed') {
		status = 422;
		apiCode = 'validation_failed';
	} else if (code === 'stale_version') {
		if (status !== 409 && status !== 428) status = 412;
		apiCode = 'precondition_failed';
	} else if (code === 'idempotency_conflict') {
		status = 409;
		apiCode = 'idempotency_key_reused';
	} else if (code === 'resource_not_found') {
		status = 404;
		apiCode = 'not_found';
	} else if (code === 'resource_access_denied' || code === 'world_access_denied') {
		status = 403;
		apiCode = 'forbidden';
	} else if (code === 'unauthenticated') {
		status = 401;
		apiCode = 'unauthorized';
	} else if (code === 'rate_limited') {
		status = 429;
		apiCode = 'rate_limited';
	} else if (code === 'dependency_unavailable') {
		if (originalStatus <= 0 || originalStatus < 400) {
			status = 0;
			apiCode = 'network_error';
		} else {
			apiCode = 'service_unavailable';
		}
	} else if (status < 400) {
		status = 0;
		apiCode = 'network_error';
	}
	return new DocumentApiError(
		status,
		apiCode,
		operation.lastErrorMessage ?? 'The document change could not be saved. Try again.',
		operation.lastFieldErrors ?? {},
		operation.lastRetryAfterSeconds ?? null,
		null
	);
}

export function isRetryableError(error: unknown): boolean {
	if (!error || typeof error !== 'object') return false;
	const status = (error as { status?: unknown }).status;
	return (
		status === 0 ||
		status === 408 ||
		status === 429 ||
		(typeof status === 'number' && status >= 500 && status < 600)
	);
}
