export type DocumentKind = 'document' | 'folder';
export type DocumentStatus = 'active' | 'archived';

export interface DocumentEntry {
	id: string;
	worldId: string;
	kind: DocumentKind;
	name: string;
	parentId: string | null;
	position: number;
	status: DocumentStatus;
}

export interface DocumentNode extends DocumentEntry {
	archiveOperationId: string | null;
	createdBy: string;
	updatedBy: string;
	createdAt: string;
	updatedAt: string;
	archivedAt: string | null;
	version: number;
}

export interface DocumentTreeNode extends DocumentEntry {
	children: DocumentTreeNode[];
}

interface DocumentTree {
	roots: DocumentTreeNode[];
	truncated: boolean;
}

interface DocumentPage {
	items: DocumentNode[];
	nextCursor: string | null;
}

interface DocumentListOptions {
	kind?: DocumentKind;
	includeArchived?: boolean;
	cursor?: string;
}

export interface CreateDocumentInput {
	kind: DocumentKind;
	name: string;
	parentId: string | null;
}

export interface MoveDocumentInput {
	parentId: string | null;
	position?: number;
}

type UpdateDocumentInput = { name: string } | { position: number };

export const DOCUMENT_CAPABILITY_HEADERS = {
	create: 'x-rossete-can-create-documents',
	viewArchive: 'x-rossete-can-view-archived-documents',
	createChild: 'x-rossete-can-create-document-children',
	update: 'x-rossete-can-update-document',
	archive: 'x-rossete-can-archive-document',
	restore: 'x-rossete-can-restore-document'
} as const;

type DocumentCapabilities = Record<keyof typeof DOCUMENT_CAPABILITY_HEADERS, boolean>;

export interface DocumentResult<T> {
	value: T;
	etag: string | null;
	capabilities: DocumentCapabilities;
}

export class DocumentApiError extends Error {
	retryAfterSeconds: number | null;
	etag: string | null;

	constructor(
		public status: number,
		public code: string,
		message: string,
		public fieldErrors: Record<string, string[]> = {},
		retryAfterSeconds: number | null = null,
		etag: string | null = null
	) {
		super(message);
		this.name = 'DocumentApiError';
		this.retryAfterSeconds = retryAfterSeconds;
		this.etag = etag;
	}
}

function parseRetryAfter(headers: Headers): number | null {
	const raw = headers.get('retry-after');
	if (!raw) return null;
	const seconds = Number(raw);
	if (Number.isFinite(seconds) && seconds >= 0) return Math.ceil(seconds);
	const date = Date.parse(raw);
	if (Number.isFinite(date)) return Math.max(0, Math.ceil((date - Date.now()) / 1000));
	return null;
}

function parseFieldErrors(value: unknown): Record<string, string[]> {
	if (value === undefined) return {};
	if (!value || typeof value !== 'object' || Array.isArray(value))
		return { request: ['The service returned incomplete validation details.'] };
	return Object.fromEntries(
		Object.entries(value).map(([field, messages]) => [
			field,
			Array.isArray(messages) && messages.length > 0
				? messages.map((message: unknown) =>
						typeof message === 'string' && message.trim()
							? message
							: 'The service returned an incomplete validation message.'
					)
				: ['The service returned an incomplete validation message.']
		])
	);
}

async function request<T>(path: string, init: RequestInit = {}): Promise<DocumentResult<T>> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) headers.set('content-type', 'application/json');
	let response: Response;
	try {
		response = await fetch(path, { ...init, headers });
	} catch (error) {
		if (init.signal?.aborted) throw error;
		throw new DocumentApiError(0, 'network_error', 'Check your connection and try again.');
	}

	const body: unknown =
		response.status === 204 ? undefined : await response.json().catch(() => null);
	if (!response.ok) {
		const payload =
			body && typeof body === 'object'
				? (body as {
						code?: unknown;
						message?: unknown;
						fieldErrors?: unknown;
						retryAfterSeconds?: unknown;
					})
				: {};
		const retryAfter =
			typeof payload.retryAfterSeconds === 'number'
				? payload.retryAfterSeconds
				: parseRetryAfter(response.headers);
		throw new DocumentApiError(
			response.status,
			typeof payload.code === 'string' ? payload.code : 'request_failed',
			typeof payload.message === 'string' && payload.message.trim()
				? payload.message
				: response.status === 404
					? 'The document or folder could not be found.'
					: 'The document request could not be completed. Try again.',
			parseFieldErrors(payload.fieldErrors),
			retryAfter,
			response.headers.get('etag')
		);
	}
	if (body === null) {
		throw new DocumentApiError(
			response.status,
			'invalid_response',
			'The document service returned an unexpected response.'
		);
	}
	const capability = (name: keyof DocumentCapabilities) =>
		response.headers.get(DOCUMENT_CAPABILITY_HEADERS[name]) === 'true';
	return {
		value: body as T,
		etag: response.headers.get('etag'),
		capabilities: {
			create: capability('create'),
			viewArchive: capability('viewArchive'),
			createChild: capability('createChild'),
			update: capability('update'),
			archive: capability('archive'),
			restore: capability('restore')
		}
	};
}

function documentsPath(worldId: string, id?: string): string {
	const collection = `/api/v1/worlds/${encodeURIComponent(worldId)}/documents`;
	return id ? `${collection}/${encodeURIComponent(id)}` : collection;
}

export { request as requestDocument, documentsPath };

export function getDocumentTree(worldId: string) {
	return request<DocumentTree>(`${documentsPath(worldId)}/tree`);
}

export function listDocuments(
	worldId: string,
	options: DocumentListOptions = {},
	signal?: AbortSignal
) {
	const query = new URLSearchParams();
	if (options.kind) query.set('kind', options.kind);
	if (options.includeArchived) query.set('includeArchived', 'true');
	if (options.cursor) query.set('cursor', options.cursor);
	const suffix = query.size ? `?${query.toString()}` : '';
	return request<DocumentPage>(`${documentsPath(worldId)}${suffix}`, { signal });
}

export function getDocument(worldId: string, id: string) {
	return request<DocumentNode>(documentsPath(worldId, id));
}

export function createDocument(
	worldId: string,
	input: CreateDocumentInput,
	idempotencyKey: string
) {
	return request<DocumentNode>(documentsPath(worldId), {
		method: 'POST',
		headers: { 'idempotency-key': idempotencyKey },
		body: JSON.stringify(input)
	});
}

export function updateDocument(
	worldId: string,
	id: string,
	input: UpdateDocumentInput,
	etag: string
) {
	return request<DocumentNode>(documentsPath(worldId, id), {
		method: 'PATCH',
		headers: { 'if-match': etag, 'content-type': 'application/merge-patch+json' },
		body: JSON.stringify(input)
	});
}

export function moveDocument(worldId: string, id: string, input: MoveDocumentInput, etag: string) {
	return request<DocumentNode>(`${documentsPath(worldId, id)}/move`, {
		method: 'POST',
		headers: { 'if-match': etag },
		body: JSON.stringify(input)
	});
}

export function archiveDocument(worldId: string, id: string, etag: string) {
	return request<void>(documentsPath(worldId, id), {
		method: 'DELETE',
		headers: { 'if-match': etag }
	});
}

export function restoreDocument(worldId: string, id: string, restoreAsRoot: boolean, etag: string) {
	return request<DocumentNode>(`${documentsPath(worldId, id)}/restore`, {
		method: 'POST',
		headers: { 'if-match': etag },
		body: JSON.stringify({ restoreAsRoot })
	});
}
