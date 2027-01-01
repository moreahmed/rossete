import { requestCardResource } from '#lib/api/cards.ts';

export type RelationshipDirection = 'directed' | 'undirected';
export interface RelationshipCard {
	id: string;
	name: string;
	typeId?: string | null;
}
export interface CardRelationship {
	id: string;
	worldId: string;
	sourceCardId: string;
	targetCardId: string;
	type: string;
	direction: RelationshipDirection;
	description: string | null;
	sourceCard: RelationshipCard;
	targetCard: RelationshipCard;
	createdAt: string;
	updatedAt: string;
	version: number;
	orientation?: 'incoming' | 'outgoing' | 'undirected';
}
export interface RelationshipInput {
	targetCardId: string;
	type: string;
	direction: RelationshipDirection;
	description: string | null;
}
export interface RelationshipPage {
	items: CardRelationship[];
	nextCursor: string | null;
}
export interface RelationshipFilters {
	cursor?: string;
	limit?: number;
	type?: string;
	direction?: RelationshipDirection | '';
}

const worldPath = (worldId: string) => `/api/v1/worlds/${encodeURIComponent(worldId)}`;
const resourcePath = (worldId: string, relationshipId: string) =>
	`${worldPath(worldId)}/relationships/${encodeURIComponent(relationshipId)}`;
export const relationshipKey = (worldId: string, cardId: string) =>
	['relationships', worldId, cardId] as const;
export const relationshipEtag = (relationship: CardRelationship) => `"${relationship.version}"`;

export async function listRelationships(
	worldId: string,
	cardId: string,
	filters: RelationshipFilters = {},
	signal?: AbortSignal
) {
	const search = new URLSearchParams();
	for (const [key, value] of Object.entries(filters))
		if (value !== undefined && value !== '') search.set(key, String(value));
	const result = await requestCardResource<RelationshipPage>(
		`${worldPath(worldId)}/cards/${encodeURIComponent(cardId)}/relationships?${search}`,
		{ signal }
	);
	return result.data;
}
export async function getRelationship(worldId: string, relationshipId: string) {
	const result = await requestCardResource<CardRelationship>(resourcePath(worldId, relationshipId));
	return { relationship: result.data, etag: result.etag ?? relationshipEtag(result.data) };
}
export async function createRelationship(
	worldId: string,
	cardId: string,
	input: RelationshipInput,
	idempotencyKey: string
) {
	const result = await requestCardResource<CardRelationship>(
		`${worldPath(worldId)}/cards/${encodeURIComponent(cardId)}/relationships`,
		{
			method: 'POST',
			headers: { 'idempotency-key': idempotencyKey },
			body: JSON.stringify(input)
		}
	);
	return result.data;
}
export async function updateRelationship(
	worldId: string,
	relationshipId: string,
	input: Partial<RelationshipInput>,
	etag: string
) {
	const result = await requestCardResource<CardRelationship>(
		resourcePath(worldId, relationshipId),
		{
			method: 'PATCH',
			headers: { 'if-match': etag, 'content-type': 'application/merge-patch+json' },
			body: JSON.stringify(input)
		}
	);
	return result.data;
}
export async function deleteRelationship(worldId: string, relationshipId: string, etag: string) {
	await requestCardResource<void>(resourcePath(worldId, relationshipId), {
		method: 'DELETE',
		headers: { 'if-match': etag }
	});
}
