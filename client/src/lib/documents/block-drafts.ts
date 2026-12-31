import Dexie, { type Table } from 'dexie';
import type { BlockInput } from './content-blocks.ts';

export interface BlockDraft {
	key: string;
	blockId: string | null;
	baseEtag: string;
	input: BlockInput;
	createKey?: string;
}

let drafts: Table<BlockDraft, string> | undefined;

export function blockDrafts() {
	if (!drafts) {
		const db = new Dexie('rossete-document-content');
		db.version(1).stores({ drafts: 'key' });
		drafts = db.table<BlockDraft, string>('drafts');
	}
	return drafts;
}
