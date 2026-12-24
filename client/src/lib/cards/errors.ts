import { CardApiError } from '#lib/api/cards.ts';
import { WorldApiError } from '#lib/api/worlds.ts';

export interface PageErrorState {
	title: string;
	message: string;
	status: number;
}

type ApiLikeError = CardApiError | WorldApiError;

function isApiLikeError(error: unknown): error is ApiLikeError {
	return error instanceof CardApiError || error instanceof WorldApiError;
}

export function cardErrorText(error: unknown): string {
	if (isApiLikeError(error)) {
		if (error.status === 0) return error.message;
		if (error.retryAfterSeconds !== null) {
			return `${error.message} Try again in ${error.retryAfterSeconds} seconds.`;
		}
		return error.message;
	}
	return 'An unexpected error occurred. Try again.';
}

export function isCardConflict(error: unknown): boolean {
	if (!isApiLikeError(error)) return false;
	return (
		error.status === 409 ||
		error.status === 412 ||
		error.status === 428 ||
		error.code === 'stale_version' ||
		error.code === 'version_conflict' ||
		error.code === 'precondition_failed' ||
		error.code === 'precondition_required' ||
		error.code === 'invalid_state'
	);
}

export function isCardOfflineError(error: unknown): boolean {
	if (!isApiLikeError(error)) return false;
	return error.status === 0 || error.status === 503 || error.code === 'service_unavailable';
}

export function toCardPageError(
	error: unknown,
	fallbackTitle: string,
	notFoundTitle?: string
): PageErrorState {
	if (isApiLikeError(error)) {
		let title = fallbackTitle;
		if (error.status === 0) title = 'Connection problem';
		else if (error.status === 401) title = 'Authentication required';
		else if (error.status === 403) title = 'Permission denied';
		else if (error.status === 404) title = notFoundTitle ?? fallbackTitle;
		else if (error.status === 503 || error.code === 'service_unavailable') {
			title = 'Card service temporarily unavailable';
		}
		return { title, message: cardErrorText(error), status: error.status };
	}
	return {
		title: fallbackTitle,
		message: 'An unexpected error occurred. Try again.',
		status: 500
	};
}

export function operationErrorMessage(
	error: unknown,
	unmapped: string[],
	fallback = 'An unexpected error occurred. Try again.'
): string {
	if (isApiLikeError(error)) {
		return [cardErrorText(error), ...unmapped].filter(Boolean).join(' ');
	}
	return [fallback, ...unmapped].filter(Boolean).join(' ');
}
