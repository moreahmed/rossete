import {
	createCard,
	deleteCard,
	etagForCard,
	getCard,
	updateCard,
	type Card,
	type CreateCardRequest,
	type UpdateCardRequest
} from '#lib/api/cards.ts';
import type { SyncAdapter, PendingOperationRow } from '../types.ts';

export const CARD_RESOURCE_TYPE = 'card';

export interface CardCreatePayload {
	input: CreateCardRequest;
}

export interface CardDeletePayload {
	cardId?: string;
}

function serverEtag(card: Card, etag: string | null | undefined): string {
	return etagForCard(card, etag);
}

function readLatestBaseVersion(operation: PendingOperationRow): string {
	if (!operation.baseVersion) {
		throw new Error('A base card version is required for this operation.');
	}
	return operation.baseVersion;
}

export function createCardSyncAdapter(): SyncAdapter {
	return {
		resourceType: CARD_RESOURCE_TYPE,
		chainLocalVersions: true,
		debounceMs: 700,
		maxWaitMs: 5000,
		canCoalesce(previous, next) {
			if (previous.operationType === 'create' && next.operationType === 'create') {
				return Boolean(previous.idempotencyKey) && previous.idempotencyKey === next.idempotencyKey;
			}
			return (
				previous.operationType === 'update' &&
				next.operationType === 'update' &&
				previous.baseVersion === next.baseVersion
			);
		},
		async submit(operation, signal) {
			if (operation.operationType === 'create') {
				const payload = operation.payload as CardCreatePayload | CreateCardRequest;
				const input = 'input' in payload ? payload.input : payload;
				const result = await createCard(
					operation.worldId,
					input,
					operation.idempotencyKey ?? undefined,
					signal
				);
				return {
					resourceId: result.card.id,
					serverVersion: serverEtag(result.card, result.etag),
					canonicalPayload: result.card
				};
			}
			if (operation.operationType === 'update') {
				const result = await updateCard(
					operation.worldId,
					operation.resourceId,
					operation.payload as UpdateCardRequest,
					readLatestBaseVersion(operation)
				);
				return {
					resourceId: result.card.id,
					serverVersion: serverEtag(result.card, result.etag),
					canonicalPayload: result.card
				};
			}
			if (operation.operationType === 'delete') {
				await deleteCard(operation.worldId, operation.resourceId, readLatestBaseVersion(operation));
				return { resourceId: operation.resourceId, serverVersion: null };
			}
			throw new Error(`Unsupported card sync operation: ${operation.operationType}`);
		},
		async fetchLatest(operation, signal) {
			if (operation.operationType === 'create') {
				return { baseVersion: null };
			}
			const result = await getCard(operation.worldId, operation.resourceId, signal);
			return {
				baseVersion: serverEtag(result.card, result.etag),
				canonicalPayload: result.card
			};
		},
		prepareApplyToLatest(operation, latest) {
			if (operation.operationType === 'create') {
				return { baseVersion: operation.baseVersion, payload: operation.payload };
			}
			if (!latest.baseVersion) {
				throw new Error('The latest Card version could not be determined.');
			}
			return {
				baseVersion: latest.baseVersion,
				payload: operation.payload
			};
		},
		serializeDraft(operation, resource) {
			return {
				worldId: operation.worldId,
				resourceType: operation.resourceType,
				resourceId: operation.resourceId,
				baseVersion: operation.baseVersion,
				operationType: operation.operationType,
				payload: operation.payload,
				local: resource?.localPayload
			};
		}
	};
}
