import { DexieSyncStore } from './db.ts';
import { SyncCoordinator } from './coordinator.ts';
import { createCardSyncAdapter } from './adapters/card.ts';
import { createDocumentSyncAdapter } from './adapters/document.ts';
import { createDocumentBlocksSyncAdapter } from './adapters/document-blocks.ts';
import { createCanvasSceneSyncAdapter } from './adapters/canvas.ts';
import { createWorldPreferencesSyncAdapter, createWorldSyncAdapter } from './adapters/world.ts';

export function createDefaultCoordinator(): SyncCoordinator {
	return new SyncCoordinator({
		store: new DexieSyncStore(),
		adapters: [
			createWorldSyncAdapter(),
			createWorldPreferencesSyncAdapter(),
			createCardSyncAdapter(),
			createDocumentSyncAdapter(),
			createDocumentBlocksSyncAdapter(),
			createCanvasSceneSyncAdapter()
		]
	});
}

let singleton: SyncCoordinator | null = null;

export function syncCoordinator(): SyncCoordinator {
	if (!singleton) singleton = createDefaultCoordinator();
	return singleton;
}

export * from './types.ts';
export * from './errors.ts';
export { SyncCoordinator, syncStateMessage, type AckEvent } from './coordinator.ts';
export { DexieSyncStore, MemorySyncStore, type SyncStore } from './db.ts';
export { CARD_RESOURCE_TYPE, createCardSyncAdapter } from './adapters/card.ts';
export { DOCUMENT_RESOURCE_TYPE, createDocumentSyncAdapter } from './adapters/document.ts';
export {
	DOCUMENT_BLOCKS_RESOURCE_TYPE,
	createDocumentBlocksSyncAdapter,
	type BlockCollectionSnapshot
} from './adapters/document-blocks.ts';
export { CANVAS_SCENE_RESOURCE_TYPE, createCanvasSceneSyncAdapter } from './adapters/canvas.ts';
export {
	WORLD_RESOURCE_TYPE,
	WORLD_PREFERENCES_RESOURCE_TYPE,
	createWorldSyncAdapter,
	createWorldPreferencesSyncAdapter
} from './adapters/world.ts';
