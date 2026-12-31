import { DocumentApiError, documentsPath, requestDocument } from './documents.ts';
import type {
	BlockInput,
	ContentBlock,
	ContentBlockCollection
} from '#lib/documents/content-blocks.ts';

export function documentBlocksApi(worldId: string, documentId: string) {
	const collection = `${documentsPath(worldId, documentId)}/content-blocks`;
	const item = (id: string) => `${collection}/${encodeURIComponent(id)}`;

	return {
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
