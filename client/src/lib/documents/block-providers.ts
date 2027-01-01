import TimelineContentBlock from '#lib/components/documents/TimelineContentBlock.svelte';
import TextContentBlock from '#lib/components/documents/TextContentBlock.svelte';
import MediaContentBlock from '#lib/components/documents/MediaContentBlock.svelte';
import CanvasContentBlock from '#lib/components/documents/CanvasContentBlock.svelte';
import { emptyText, supportsText } from './block-text.ts';
import type { BlockInput, ContentBlock } from './content-blocks.ts';

export const blockProviders = {
	'tool.canvas': {
		label: 'Canvas',
		component: CanvasContentBlock,
		fields: ['data.canvasId', 'data.viewMode', 'data.showTitle'],
		empty: (): BlockInput => ({
			type: 'tool.canvas',
			schemaVersion: 1,
			data: { canvasId: '', viewMode: 'interactive', showTitle: true }
		}),
		supports: (data: ContentBlock['data']) =>
			typeof data.canvasId === 'string' &&
			data.canvasId.length > 0 &&
			Object.keys(data).every((key) => ['canvasId', 'viewMode', 'showTitle'].includes(key)) &&
			(data.viewMode === undefined ||
				(typeof data.viewMode === 'string' &&
					['interactive', 'preview'].includes(data.viewMode))) &&
			(data.showTitle === undefined || typeof data.showTitle === 'boolean')
	},
	timeline: {
		label: 'Timeline',
		component: TimelineContentBlock,
		fields: ['data.config.timelineId', 'data.config.viewMode', 'data.config.visibleKinds'],
		empty: (): BlockInput => ({
			type: 'timeline',
			schemaVersion: 1,
			data: { config: { timelineId: '' } }
		}),
		supports: (data: ContentBlock['data']) => {
			const config = data.config as Record<string, unknown> | undefined;
			return (
				!!config &&
				typeof config === 'object' &&
				Object.keys(data).length === 1 &&
				Object.keys(config).every((key) =>
					['timelineId', 'viewMode', 'visibleKinds'].includes(key)
				) &&
				typeof config.timelineId === 'string' &&
				(config.viewMode === undefined ||
					(typeof config.viewMode === 'string' &&
						['timeline', 'list'].includes(config.viewMode))) &&
				(config.visibleKinds === undefined ||
					(Array.isArray(config.visibleKinds) &&
						config.visibleKinds.every(
							(kind: unknown) => typeof kind === 'string' && ['age', 'event'].includes(kind)
						)))
			);
		}
	},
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
