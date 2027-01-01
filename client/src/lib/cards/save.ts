import {
	CardApiError,
	deleteCardContentBlock,
	etagForCard,
	mutateCardContentBlock,
	updateCard,
	type Card,
	type CardResult,
	type ContentBlock,
	type UpdateCardRequest
} from '#lib/api/cards.ts';
import { stableStringify } from '#lib/cards/util.ts';

function input(block: ContentBlock) {
	return { type: block.type, schemaVersion: block.schemaVersion ?? 1, data: block.data };
}

/** Each confirmed operation becomes the retry baseline; the remaining draft stays intact. */
export async function saveCardChanges(options: {
	worldId: string;
	card: Card;
	etag: string;
	patch: UpdateCardRequest;
	blocks: ContentBlock[];
	onConfirmed: (result: CardResult, blocks: ContentBlock[]) => Promise<void>;
}): Promise<void> {
	const { worldId, patch, onConfirmed } = options;
	let current = options.card;
	let etag = options.etag;
	const desired = structuredClone(options.blocks);
	const confirm = async (result: CardResult) => {
		current = result.card;
		etag = etagForCard(current, result.etag);
		await onConfirmed(result, structuredClone(desired));
	};
	if (Object.keys(patch).length) await confirm(await updateCard(worldId, current.id, patch, etag));
	for (const block of [...current.contentBlocks]) {
		if (desired.some((entry) => entry.id === block.id)) continue;
		const nextEtag = await deleteCardContentBlock(worldId, current.id, block.id, etag);
		await confirm({
			card: {
				...current,
				contentBlocks: current.contentBlocks.filter((entry) => entry.id !== block.id)
			},
			etag: nextEtag,
			capabilities: { canCreate: null, canUpdate: null, canDelete: null, canManageTypes: null }
		});
	}

	const saveBlock = async (operation: 'create' | 'update', block: ContentBlock, index: number) => {
		try {
			return await mutateCardContentBlock(
				worldId,
				current.id,
				operation,
				input(block),
				etag,
				operation === 'update' ? block.id : undefined
			);
		} catch (error) {
			if (error instanceof CardApiError) {
				error.fieldErrors = error.fieldErrors.map((entry) =>
					entry.field === 'type' ||
					entry.field === 'schemaVersion' ||
					entry.field === 'data' ||
					entry.field.startsWith('data.')
						? { ...entry, field: `contentBlocks[${index}].${entry.field}` }
						: entry
				);
			}
			throw error;
		}
	};
	for (let index = 0; index < desired.length; index += 1) {
		const block = desired[index];
		const existing = current.contentBlocks.find((entry) => entry.id === block.id);
		if (existing) {
			if (stableStringify(input(existing)) !== stableStringify(input(block))) {
				await confirm(await saveBlock('update', block, index));
			}
		} else {
			const result = await saveBlock('create', block, index);
			const added = result.card.contentBlocks.find(
				(entry) => !current.contentBlocks.some((before) => before.id === entry.id)
			);
			if (!added)
				throw new Error(
					'The service did not return the created content block. Reload before retrying.'
				);
			desired[index] = { ...block, id: added.id };
			await confirm(result);
		}
	}
	const blockIds = desired.map((block) => block.id);
	if (
		stableStringify(blockIds) !== stableStringify(current.contentBlocks.map((block) => block.id))
	) {
		await confirm(await mutateCardContentBlock(worldId, current.id, 'reorder', { blockIds }, etag));
	}
}
