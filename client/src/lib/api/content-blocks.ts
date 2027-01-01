import { DocumentApiError, documentsPath, requestDocument } from './documents.ts';
import type {
	BlockInput,
	ContentBlock,
	ContentBlockCollection
} from '#lib/documents/content-blocks.ts';
import type { JSONContent } from '@tiptap/core';
import type { MentionDetection } from '#lib/documents/auto-mentions.ts';
import { validEntityDetection, type EntityDetection } from '#lib/documents/entity-detection.ts';
import { serializeText } from '#lib/documents/block-text.ts';

export function documentBlocksApi(worldId: string, documentId: string) {
	const collection = `${documentsPath(worldId, documentId)}/content-blocks`;
	const item = (id: string) => `${collection}/${encodeURIComponent(id)}`;

	return {
		async detectEntities(blockId: string, content: JSONContent, etag: string, signal: AbortSignal) {
			const { value } = await requestDocument<EntityDetection>(
				`${documentsPath(worldId, documentId)}/entity-detections`,
				{
					method: 'POST',
					headers: { 'If-Match': etag },
					signal,
					body: JSON.stringify({ blockId, content: serializeText(content) })
				}
			);
			if (!validEntityDetection(value, blockId))
				throw new DocumentApiError(
					200,
					'invalid_response',
					'The service returned invalid entity suggestions.'
				);
			return value;
		},
		async detectMentions(
			blockId: string,
			content: JSONContent,
			mode: 'automatic' | 'review',
			etag: string,
			signal: AbortSignal
		) {
			const { value } = await requestDocument<MentionDetection>(
				`${documentsPath(worldId, documentId)}/card-mention-detections`,
				{
					method: 'POST',
					headers: { 'If-Match': etag },
					signal,
					body: JSON.stringify({ blockId, mode, content: serializeText(content) })
				}
			);
			if (
				value.blockId !== blockId ||
				!value.snapshotHash ||
				typeof value.autoLinkingEnabled !== 'boolean' ||
				!Array.isArray(value.matches)
			)
				throw new DocumentApiError(
					200,
					'invalid_response',
					'The service returned an invalid Card mention preview.'
				);
			return value;
		},
		async list(signal: AbortSignal) {
			const { value, etag } = await requestDocument<ContentBlockCollection>(collection, {
				signal,
				cache: 'no-store'
			});
			if (!etag || value.documentId !== documentId || !Array.isArray(value.items)) {
				throw new DocumentApiError(
					200,
					'invalid_response',
					'The service did not return a versioned document block list.'
				);
			}
			return { ...value, etag };
		},
		create(input: BlockInput, etag: string, key: string) {
			return requestDocument<ContentBlock>(collection, {
				method: 'POST',
				headers: { 'If-Match': etag, 'Idempotency-Key': key },
				body: JSON.stringify(input)
			});
		},
		update(id: string, data: BlockInput['data'], etag: string) {
			return requestDocument<ContentBlock>(item(id), {
				method: 'PATCH',
				headers: { 'If-Match': etag, 'Content-Type': 'application/merge-patch+json' },
				body: JSON.stringify({ data })
			});
		},
		move(id: string, position: number, etag: string) {
			return requestDocument<ContentBlockCollection>(`${item(id)}/move`, {
				method: 'POST',
				headers: { 'If-Match': etag },
				body: JSON.stringify({ position })
			});
		},
		remove(id: string, etag: string) {
			return requestDocument<void>(item(id), {
				method: 'DELETE',
				headers: { 'If-Match': etag }
			});
		}
	};
}
