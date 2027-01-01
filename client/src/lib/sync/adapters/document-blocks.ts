import { documentBlocksApi } from '#lib/api/content-blocks.ts';
import type { BlockInput, ContentBlock } from '#lib/documents/content-blocks.ts';
import type { SyncAdapter } from '../types.ts';

export const DOCUMENT_BLOCKS_RESOURCE_TYPE = 'document-block-collection';

export interface BlockCreatePayload {
	input: BlockInput;
}

export interface BlockUpdatePayload {
	blockId: string;
	data: BlockInput['data'];
}

export interface BlockMovePayload {
	blockId: string;
	position: number;
}

export interface BlockRemovePayload {
	blockId: string;
}

export interface BlockCollectionSnapshot {
	documentId: string;
	etag: string;
	items: ContentBlock[];
}

function requireBaseVersion(baseVersion: string | null): string {
	if (!baseVersion)
		throw new Error('A base block collection version is required for this operation.');
	return baseVersion;
}

export function createDocumentBlocksSyncAdapter(): SyncAdapter {
	return {
		resourceType: DOCUMENT_BLOCKS_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 700,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			if (previous.operationType !== next.operationType) return false;
			if (previous.baseVersion !== next.baseVersion) return false;
			if (previous.operationType === 'create') {
				return Boolean(previous.idempotencyKey) && previous.idempotencyKey === next.idempotencyKey;
			}
			if (previous.operationType === 'update' || previous.operationType === 'move') {
				const previousBlock = (previous.payload as { blockId?: string } | null)?.blockId;
				const nextBlock = (next.payload as { blockId?: string } | null)?.blockId;
				return previousBlock === nextBlock;
			}
			if (previous.operationType === 'remove') {
				const previousBlock = (previous.payload as { blockId?: string } | null)?.blockId;
				const nextBlock = (next.payload as { blockId?: string } | null)?.blockId;
				return previousBlock === nextBlock;
			}
			return false;
		},
		async submit(operation, signal) {
			const api = documentBlocksApi(operation.worldId, operation.resourceId);
			if (operation.operationType === 'create') {
				const payload = operation.payload as BlockCreatePayload;
				const result = await api.create(
					payload.input,
					requireBaseVersion(operation.baseVersion),
					operation.idempotencyKey ?? ''
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: result.etag,
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'update') {
				const payload = operation.payload as BlockUpdatePayload;
				const result = await api.update(
					payload.blockId,
					payload.data,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: result.etag,
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'move') {
				const payload = operation.payload as BlockMovePayload;
				const result = await api.move(
					payload.blockId,
					payload.position,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: result.etag,
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'remove') {
				const payload = operation.payload as BlockRemovePayload;
				const result = await api.remove(payload.blockId, requireBaseVersion(operation.baseVersion));
				return {
					resourceId: operation.resourceId,
					serverVersion: result.etag
				};
			}
			void signal;
			throw new Error(`Unsupported content block sync operation: ${operation.operationType}`);
		},
		async fetchLatest(operation, signal) {
			const api = documentBlocksApi(operation.worldId, operation.resourceId);
			const collection = await api.list(signal);
			return {
				baseVersion: collection.etag,
				canonicalPayload: collection
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (!latest.baseVersion) {
				throw new Error('The latest content block version could not be determined.');
			}
			// Preserve every other block payload verbatim, including unsupported opaque blocks.
			// Re-submitting against the latest collection ETag never rewrites them.
			return { baseVersion: latest.baseVersion, payload: operation.payload };
		},
		serializeDraft(operation, resource) {
			return {
				worldId: operation.worldId,
				documentId: operation.resourceId,
				resourceType: operation.resourceType,
				operationType: operation.operationType,
				baseVersion: operation.baseVersion,
				payload: operation.payload,
				local: resource?.localPayload
			};
		}
	};
}
