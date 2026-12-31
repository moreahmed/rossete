export type SearchKind = 'card' | 'document' | 'folder';

export interface SearchResult {
	kind: SearchKind;
	id: string;
	title: string;
	snippet: string;
	highlights?: { start: number; end: number }[];
	score: number;
	updatedAt: string;
	breadcrumb?: { id: string; name: string; kind: 'document' | 'folder' }[];
	matchedIn?: 'title' | 'alias' | 'property' | 'content';
	locator?: { blockId?: string; propertyKey?: string };
	cardTypeId?: string;
	cardTypeName?: string;
}

export interface SearchPage {
	worldId: string;
	query: string;
	items: SearchResult[];
	nextCursor?: string | null;
	hasMore: boolean;
	indexingPending?: boolean;
}

export interface SearchParams {
	q: string;
	kind?: SearchKind[];
	cardTypeId?: string;
	cursor?: string;
	limit?: number;
}

export class SearchApiError extends Error {
	constructor(
		public status: number,
		message: string,
		public fieldErrors: Record<string, string[]> = {}
	) {
		super(message);
		this.name = 'SearchApiError';
	}
}

export function searchFieldErrors(value: unknown): Record<string, string[]> {
	if (value === undefined) return {};
	if (!value || typeof value !== 'object' || Array.isArray(value)) {
		return { request: ['The service returned incomplete validation details.'] };
	}
	return Object.fromEntries(
		Object.entries(value).map(([field, messages]) => [
			field,
			Array.isArray(messages) && messages.length
				? messages.map((message: unknown) =>
						typeof message === 'string' && message.trim()
							? message
							: 'The service returned an incomplete validation message.'
					)
				: ['The service returned an incomplete validation message.']
		])
	);
}

export async function searchWorldContent(
	worldId: string,
	params: SearchParams,
	signal?: AbortSignal
): Promise<SearchPage> {
	const query = new URLSearchParams({ q: params.q.trim() });
	for (const kind of params.kind ?? []) query.append('kind', kind);
	if (params.cardTypeId) query.set('cardTypeId', params.cardTypeId);
	if (params.cursor) query.set('cursor', params.cursor);
	if (params.limit !== undefined) query.set('limit', String(params.limit));
	let response: Response;
	try {
		response = await fetch(`/api/v1/worlds/${encodeURIComponent(worldId)}/search?${query}`, {
			headers: { accept: 'application/json' },
			signal,
			cache: 'no-store'
		});
	} catch (error) {
		if (signal?.aborted) throw error;
		throw new SearchApiError(0, 'Search could not connect. Check your connection and retry.');
	}
	const body: unknown = await response.json().catch(() => null);
	if (!response.ok) {
		const payload =
			body && typeof body === 'object'
				? (body as { message?: unknown; fieldErrors?: unknown })
				: {};
		const message =
			response.status === 401
				? 'Sign in again to search this World.'
				: response.status === 403
					? 'You do not have permission to search this World.'
					: response.status === 404
						? 'This World is unavailable or you no longer have access.'
						: typeof payload.message === 'string' && payload.message.trim()
							? payload.message
							: 'Search is temporarily unavailable. Try again.';
		throw new SearchApiError(response.status, message, searchFieldErrors(payload.fieldErrors));
	}
	const result = body as Partial<SearchPage> | null;
	if (
		!result ||
		result.worldId !== worldId ||
		!Array.isArray(result.items) ||
		typeof result.query !== 'string' ||
		typeof result.hasMore !== 'boolean' ||
		(result.hasMore && !result.nextCursor)
	) {
		throw new SearchApiError(502, 'Search returned an incomplete response. Try again.');
	}
	return result as SearchPage;
}
