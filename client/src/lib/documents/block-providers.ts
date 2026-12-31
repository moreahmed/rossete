import TextContentBlock from '#lib/components/documents/TextContentBlock.svelte';
import MediaContentBlock from '#lib/components/documents/MediaContentBlock.svelte';
import { emptyText, supportsText } from './block-text.ts';
import type { BlockInput, ContentBlock } from './content-blocks.ts';

export const blockProviders = {
	text: {
		label: 'Text',
		component: TextContentBlock,
		fields: ['data.content'],
		empty: (): BlockInput => ({ type: 'text', schemaVersion: 1, data: { content: emptyText } }),
		supports: (data: ContentBlock['data']) =>
			Object.keys(data).length === 1 && supportsText(data.content)
	},
	media: {
		label: 'Media',
		component: MediaContentBlock,
		fields: ['data.mediaId', 'data.caption', 'data.altText'],
		empty: (): BlockInput => ({ type: 'media', schemaVersion: 1, data: { mediaId: '' } }),
		supports: (data: ContentBlock['data']) =>
			typeof data.mediaId === 'string' &&
			Object.keys(data).every(
				(key) => ['mediaId', 'caption', 'altText'].includes(key) && typeof data[key] === 'string'
			)
	}
};

export type BlockType = keyof typeof blockProviders;
export const blockTypes = Object.keys(blockProviders) as BlockType[];

export function providerFor(block: ContentBlock) {
	if (block.schemaVersion !== 1 || !Object.hasOwn(blockProviders, block.type)) return undefined;
	const provider = blockProviders[block.type as BlockType];
	return block.data && provider.supports(block.data) ? provider : undefined;
}
