import {
	archiveDocument,
	createDocument,
	getDocument,
	moveDocument,
	restoreDocument,
	updateDocument,
	type CreateDocumentInput,
	type DocumentNode,
	type MoveDocumentInput
} from '#lib/api/documents.ts';
import type { SyncAdapter } from '../types.ts';

export const DOCUMENT_RESOURCE_TYPE = 'document-node';

export interface DocumentCreatePayload {
	input: CreateDocumentInput;
}

function documentVersion(document: DocumentNode, etag?: string | null): string {
	return etag || `"${document.version}"`;
}

function requireBaseVersion(baseVersion: string | null): string {
	if (!baseVersion) throw new Error('A base document version is required for this operation.');
	return baseVersion;
}

export function createDocumentSyncAdapter(): SyncAdapter {
	return {
		resourceType: DOCUMENT_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 700,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			if (previous.operationType === 'create' && next.operationType === 'create') {
				return Boolean(previous.idempotencyKey) && previous.idempotencyKey === next.idempotencyKey;
			}
			if (previous.operationType !== next.operationType) return false;
			if (previous.baseVersion !== next.baseVersion) return false;
			if (previous.operationType === 'update') {
				const previousPayload = previous.payload as Record<string, unknown> | null;
				const nextPayload = next.payload as Record<string, unknown> | null;
				const previousKeys = previousPayload ? Object.keys(previousPayload).sort() : [];
				const nextKeys = nextPayload ? Object.keys(nextPayload).sort() : [];
				return previousKeys.length === 1 && previousKeys[0] === nextKeys[0];
			}
			return previous.operationType === 'move';
		},
		async submit(operation) {
			if (operation.operationType === 'create') {
				const payload = operation.payload as DocumentCreatePayload | CreateDocumentInput;
				const input = 'input' in payload ? payload.input : payload;
				const result = await createDocument(
					operation.worldId,
					input,
					operation.idempotencyKey ?? ''
				);
				return {
					resourceId: result.value.id,
					serverVersion: documentVersion(result.value, result.etag),
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'update') {
				const result = await updateDocument(
					operation.worldId,
					operation.resourceId,
					operation.payload as { name: string } | { position: number },
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: result.value.id,
					serverVersion: documentVersion(result.value, result.etag),
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'move') {
				const result = await moveDocument(
					operation.worldId,
					operation.resourceId,
					operation.payload as MoveDocumentInput,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: result.value.id,
					serverVersion: documentVersion(result.value, result.etag),
					canonicalPayload: result.value
				};
			}
			if (operation.operationType === 'archive') {
				const result = await archiveDocument(
					operation.worldId,
					operation.resourceId,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: operation.resourceId,
					serverVersion: result.etag
				};
			}
			if (operation.operationType === 'restore') {
				const payload = operation.payload as { restoreAsRoot?: boolean };
				const result = await restoreDocument(
					operation.worldId,
					operation.resourceId,
					payload.restoreAsRoot ?? true,
					requireBaseVersion(operation.baseVersion)
				);
				return {
					resourceId: result.value.id,
					serverVersion: documentVersion(result.value, result.etag),
					canonicalPayload: result.value
				};
			}
			throw new Error(`Unsupported document sync operation: ${operation.operationType}`);
		},
		async fetchLatest(operation, signal) {
			if (operation.operationType === 'create') return { baseVersion: null };
			const result = await getDocument(operation.worldId, operation.resourceId);
			void signal;
			return {
				baseVersion: documentVersion(result.value, result.etag),
				canonicalPayload: result.value
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (operation.operationType === 'create') {
				return { baseVersion: operation.baseVersion, payload: operation.payload };
			}
			if (!latest.baseVersion) {
				throw new Error('The latest document version could not be determined.');
			}
			return { baseVersion: latest.baseVersion, payload: operation.payload };
		}
	};
}
