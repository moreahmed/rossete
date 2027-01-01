export type Point = { x: number; y: number };
export type RelationNode = {
	id: string;
	cardId: string | null;
	label: string | null;
	kind: 'character' | 'entity' | 'group' | 'place' | 'other';
	description: string | null;
	imageMediaId: string | null;
	lifeStatus: 'alive' | 'deceased' | null;
	position: Point;
	size: { width: number; height: number } | null;
	style: { color?: string | null; icon?: string | null };
};
export type RelationEdge = {
	id: string;
	sourceNodeId: string;
	targetNodeId: string;
	label: string;
	icon: string | null;
	relationshipId: string | null;
	direction: 'directed' | 'undirected';
	lineStyle: 'solid' | 'dashed' | 'dotted';
	sourceAnchor: Point;
	targetAnchor: Point;
	bendPoints: Point[];
	color: string | null;
};
export type Annotation =
	| {
			id: string;
			kind: 'text';
			text: string;
			position: Point;
			size: { width: number; height: number };
	  }
	| { id: string; kind: 'stroke'; points: Point[]; color: string; width: number; opacity: number };
export type Graph = {
	variantId: string;
	nodes: RelationNode[];
	edges: RelationEdge[];
	annotations: Annotation[];
	viewport: { x: number; y: number; zoom: number } | null;
};
export type Tree = {
	id: string;
	worldId: string;
	name: string;
	description: string | null;
	createdAt: string;
	updatedAt: string;
	deletedAt: string | null;
	version: number;
};
export type Variant = {
	id: string;
	treeId: string;
	worldId: string;
	name: string;
	description: string | null;
	position: number;
	graphVersion: number;
	createdAt: string;
	updatedAt: string;
	deletedAt: string | null;
};
export type Page<T> = { items: T[]; nextCursor?: string | null };
export class RelationTreeError extends Error {
	status: number;
	code: string;
	fieldErrors: { field: string; message: string }[];
	constructor(
		status: number,
		code: string,
		message: string,
		fieldErrors: { field: string; message: string }[] = []
	) {
		super(message);
		this.status = status;
		this.code = code;
		this.fieldErrors = fieldErrors;
		this.name = 'RelationTreeError';
	}
}
const path = (worldId: string, treeId?: string, variantId?: string) =>
	`/api/v1/worlds/${encodeURIComponent(worldId)}/relation-trees${treeId ? `/${encodeURIComponent(treeId)}` : ''}${variantId ? `/variants/${encodeURIComponent(variantId)}` : ''}`;
async function request<T>(url: string, init: RequestInit = {}): Promise<{ data: T; etag: string }> {
	const headers = new Headers(init.headers);
	headers.set('accept', 'application/json');
	if (init.body && !headers.has('content-type')) headers.set('content-type', 'application/json');
	let response: Response;
	try {
		response = await fetch(url, { credentials: 'same-origin', ...init, headers });
	} catch {
		throw new RelationTreeError(
			0,
			'network_error',
			'Connection unavailable. Your draft is kept on this device.'
		);
	}
	let body: unknown = null;
	if (response.status !== 204) {
		try {
			body = await response.json();
		} catch {
			/* handled below */
		}
	}
	if (!response.ok) {
		const value = body && typeof body === 'object' ? (body as Record<string, unknown>) : {};
		const fields = Array.isArray(value.fieldErrors)
			? value.fieldErrors.map((entry: unknown) => {
					const field =
						entry && typeof entry === 'object' ? (entry as Record<string, unknown>) : {};
					return {
						field: typeof field.field === 'string' ? field.field : 'request',
						message: typeof field.message === 'string' ? field.message : 'Invalid value.'
					};
				})
			: [];
		throw new RelationTreeError(
			response.status,
			typeof value.code === 'string' ? value.code : 'request_failed',
			typeof value.message === 'string'
				? value.message
				: `Relation Trees request failed (${response.status}).`,
			fields
		);
	}
	if (response.status !== 204 && (!body || typeof body !== 'object'))
		throw new RelationTreeError(
			502,
			'invalid_response',
			'Relation Trees returned an unexpected response.'
		);
	return { data: body as T, etag: response.headers.get('etag') ?? '' };
}
export const listTrees = (worldId: string, cursor?: string) =>
	request<Page<Tree>>(
		`${path(worldId)}?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`
	);
export const createTree = (
	worldId: string,
	name: string,
	description: string | null,
	key: string
) =>
	request<Tree>(path(worldId), {
		method: 'POST',
		headers: { 'idempotency-key': key },
		body: JSON.stringify({ name, description, initialVariantName: 'Main' })
	});
export const getTree = (worldId: string, treeId: string) =>
	request<Tree & { variants: Variant[] }>(path(worldId, treeId));
export const updateTree = (
	worldId: string,
	treeId: string,
	input: Partial<Pick<Tree, 'name' | 'description'>>,
	etag: string
) =>
	request<Tree>(path(worldId, treeId), {
		method: 'PATCH',
		headers: { 'if-match': etag, 'content-type': 'application/merge-patch+json' },
		body: JSON.stringify(input)
	});
export const deleteTree = (worldId: string, treeId: string, etag: string) =>
	request<void>(path(worldId, treeId), { method: 'DELETE', headers: { 'if-match': etag } });
export const listVariants = (worldId: string, treeId: string) =>
	request<Page<Variant>>(`${path(worldId, treeId)}/variants`);
export const createVariant = (
	worldId: string,
	treeId: string,
	input: { name: string; description?: string | null; duplicateVariantId?: string | null },
	key: string
) =>
	request<Variant>(`${path(worldId, treeId)}/variants`, {
		method: 'POST',
		headers: { 'idempotency-key': key },
		body: JSON.stringify(input)
	});
export const getVariant = (worldId: string, treeId: string, variantId: string) =>
	request<Variant>(path(worldId, treeId, variantId));
export const updateVariant = (
	worldId: string,
	treeId: string,
	variantId: string,
	input: Partial<Pick<Variant, 'name' | 'description' | 'position'>>,
	etag: string
) =>
	request<Variant>(path(worldId, treeId, variantId), {
		method: 'PATCH',
		headers: { 'if-match': etag, 'content-type': 'application/merge-patch+json' },
		body: JSON.stringify(input)
	});
export const deleteVariant = (worldId: string, treeId: string, variantId: string, etag: string) =>
	request<void>(path(worldId, treeId, variantId), {
		method: 'DELETE',
		headers: { 'if-match': etag }
	});
export const getGraph = (worldId: string, treeId: string, variantId: string) =>
	request<Graph>(`${path(worldId, treeId, variantId)}/graph`);
export const saveGraph = (
	worldId: string,
	treeId: string,
	variantId: string,
	graph: Graph,
	etag: string
) =>
	request<Graph>(`${path(worldId, treeId, variantId)}/graph`, {
		method: 'PUT',
		headers: { 'if-match': etag },
		body: JSON.stringify({
			nodes: graph.nodes,
			edges: graph.edges,
			annotations: graph.annotations,
			viewport: graph.viewport
		})
	});
