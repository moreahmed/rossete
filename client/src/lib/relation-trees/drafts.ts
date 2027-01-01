import Dexie, { type EntityTable } from 'dexie';
import type { Graph } from '#lib/api/relation-trees.ts';

export type GraphDraft = {
	key: string;
	accountId: string;
	worldId: string;
	treeId: string;
	variantId: string;
	graph: Graph;
	etag: string;
	updatedAt: number;
};
class RelationTreeDraftDb extends Dexie {
	drafts!: EntityTable<GraphDraft, 'key'>;
	constructor() {
		super('rossete-relation-tree-drafts');
		this.version(1).stores({ drafts: 'key, accountId, worldId, variantId' });
	}
}
const db = new RelationTreeDraftDb();
export const draftKey = (accountId: string, worldId: string, treeId: string, variantId: string) =>
	[accountId, worldId, treeId, variantId].join(':');
export const readDraft = (key: string) => db.drafts.get(key);
export const writeDraft = (draft: GraphDraft) => db.drafts.put(draft);
export const removeDraft = (key: string) => db.drafts.delete(key);
