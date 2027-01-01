import type { ContentBlock } from '#lib/api/cards.ts';
import { isUuid } from '#lib/cards/util.ts';

export type BlockFieldKind = 'text' | 'textarea' | 'uuid' | 'url' | 'json';

export interface BlockFieldDefinition {
	key: string;
	label: string;
	kind: BlockFieldKind;
	required: boolean;
	placeholder?: string;
	hint?: string;
	defaultValue?: string;
}

export interface BlockTypeDefinition {
	type: string;
	label: string;
	description: string;
	fields: BlockFieldDefinition[];
}

export const MAX_CONTENT_BLOCKS = 100;

export const BLOCK_TYPES: BlockTypeDefinition[] = [
	{
		type: 'text',
		label: 'Text',
		description: 'Reading text shown as paragraphs.',
		fields: [
			{
				key: 'text',
				label: 'Text content',
				kind: 'textarea',
				required: true,
				placeholder: 'Write the block content…'
			}
		]
	},
	{
		type: 'note',
		label: 'Note',
		description: 'A short note attached to the Card.',
		fields: [
			{
				key: 'text',
				label: 'Note text',
				kind: 'textarea',
				required: true,
				placeholder: 'Write a note…'
			}
		]
	},
	{
		type: 'notes',
		label: 'Notes',
		description: 'A longer collection of notes.',
		fields: [
			{
				key: 'text',
				label: 'Notes text',
				kind: 'textarea',
				required: true,
				placeholder: 'Write notes…'
			}
		]
	},
	{
		type: 'media',
		label: 'Media',
		description: 'Reference an existing media asset in this World.',
		fields: [
			{
				key: 'mediaId',
				label: 'Media ID',
				kind: 'uuid',
				required: true,
				placeholder: '00000000-0000-4000-8000-000000000000'
			}
		]
	},
	{
		type: 'cardReference',
		label: 'Card reference',
		description: 'Link to another Card in this World.',
		fields: [
			{
				key: 'cardId',
				label: 'Referenced Card ID',
				kind: 'uuid',
				required: true,
				placeholder: '00000000-0000-4000-8000-000000000000'
			}
		]
	},
	{
		type: 'embed',
		label: 'Embed',
		description: 'Reference an external embed URL.',
		fields: [
			{
				key: 'url',
				label: 'Embed URL',
				kind: 'url',
				required: true,
				placeholder: 'https://example.com/embed'
			}
		]
	},
	{
		type: 'table',
		label: 'Table',
		description: 'Structured table rows for the block registry.',
		fields: [
			{
				key: 'rows',
				label: 'Table rows (JSON array)',
				kind: 'json',
				required: true,
				defaultValue: '[]',
				hint: 'Enter a JSON array such as [["Name", "Value"], ["Height", "180 cm"]].'
			}
		]
	},
	{
		type: 'map',
		label: 'Map',
		description: 'Map block configuration for the block registry.',
		fields: [
			{
				key: 'config',
				label: 'Map configuration (JSON object)',
				kind: 'json',
				required: true,
				defaultValue: '{}'
			}
		]
	},
	{
		type: 'canvas',
		label: 'Canvas',
		description: 'Canvas block configuration for the block registry.',
		fields: [
			{
				key: 'config',
				label: 'Canvas configuration (JSON object)',
				kind: 'json',
				required: true,
				defaultValue: '{}'
			}
		]
	},
	{
		type: 'timeline',
		label: 'Timeline',
		description: 'Timeline block configuration for the block registry.',
		fields: [
			{
				key: 'config',
				label: 'Timeline configuration (JSON object)',
				kind: 'json',
				required: true,
				defaultValue: '{}'
			}
		]
	},
	{
		type: 'relationTree',
		label: 'Relation tree',
		description: 'Relation tree block configuration for the block registry.',
		fields: [
			{
				key: 'config',
				label: 'Relation tree configuration (JSON object)',
				kind: 'json',
				required: true,
				defaultValue: '{}'
			}
		]
	}
];

export function blockTypeDefinition(type: string): BlockTypeDefinition | undefined {
	return BLOCK_TYPES.find((definition) => definition.type === type);
}

export function blockTypeLabel(type: string): string {
	return blockTypeDefinition(type)?.label ?? type;
}

export function blockDataString(value: unknown, fallback = ''): string {
	if (value === null || value === undefined) return fallback;
	if (typeof value === 'string') return value;
	if (typeof value === 'number' || typeof value === 'boolean') return String(value);
	try {
		return JSON.stringify(value, null, 2);
	} catch {
		return fallback;
	}
}

export function blockFieldValuesFromData(
	type: string,
	data: Record<string, unknown> | null | undefined
): Record<string, string> {
	const definition = blockTypeDefinition(type);
	const source = data ?? {};
	const values: Record<string, string> = {};
	if (!definition) return values;
	for (const field of definition.fields) {
		const raw = source[field.key];
		if (field.kind === 'json') {
			const fallback = field.defaultValue ?? (type === 'table' ? '[]' : '{}');
			values[field.key] = blockDataString(raw, fallback);
		} else if (
			field.kind === 'textarea' &&
			type === 'text' &&
			raw === undefined &&
			source.content !== undefined
		) {
			values[field.key] = blockDataString(source.content);
		} else {
			values[field.key] = blockDataString(raw, field.defaultValue ?? '');
		}
	}
	return values;
}

export function buildBlockData(
	type: string,
	fieldValues: Record<string, string>,
	baseData?: Record<string, unknown>
): { data: Record<string, unknown>; errors: Record<string, string> } {
	const definition = blockTypeDefinition(type);
	const errors: Record<string, string> = {};
	const data: Record<string, unknown> = baseData ? { ...baseData } : {};
	if (!definition) {
		errors.type = 'Choose a supported content block type.';
		return { data, errors };
	}

	for (const field of definition.fields) {
		const raw = (fieldValues[field.key] ?? '').trim();
		if (!raw) {
			if (field.required) errors[field.key] = `${field.label} is required.`;
			continue;
		}
		if (field.kind === 'uuid') {
			if (!isUuid(raw)) errors[field.key] = 'Enter a valid UUID.';
			else data[field.key] = raw.toLowerCase();
		} else if (field.kind === 'url') {
			if (!/^https?:\/\//i.test(raw)) errors[field.key] = 'Enter an http(s) URL.';
			else data[field.key] = raw;
		} else if (field.kind === 'json') {
			try {
				const parsed = JSON.parse(raw) as unknown;
				if (field.key === 'rows') {
					if (!Array.isArray(parsed)) errors[field.key] = 'Table rows must be a JSON array.';
					else data[field.key] = parsed;
				} else if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
					errors[field.key] = 'Enter a JSON object.';
				} else {
					data[field.key] = parsed;
				}
			} catch {
				errors[field.key] = 'Enter valid JSON.';
			}
		} else {
			if (field.kind === 'textarea' && raw.length > 200000) {
				errors[field.key] = 'Content must be 200,000 characters or fewer.';
			} else {
				data[field.key] = raw;
			}
		}
	}

	if (type === 'text' && typeof data.text === 'string' && data.text.trim()) {
		delete data.content;
	}
	if (type === 'text' || type === 'note' || type === 'notes') {
		const textValue = typeof data.text === 'string' ? data.text : '';
		if (!textValue.trim() && !errors.text) errors.text = 'Text content is required.';
	}

	return { data, errors };
}

export function validateBlock(block: ContentBlock): Record<string, string> {
	const errors: Record<string, string> = {};
	if ((block.schemaVersion ?? 1) !== 1)
		errors.schemaVersion = 'This block version is read-only in this editor.';
	if (!isUuid(block.id)) errors.id = 'Block ID must be a valid UUID.';
	const definition = blockTypeDefinition(block.type);
	if (!definition) {
		errors.type = 'Content block type is not registered.';
		return errors;
	}
	if (!block.data || typeof block.data !== 'object' || Array.isArray(block.data)) {
		errors.data = 'Content block data must be an object.';
		return errors;
	}
	const dataErrors = validateBlockData(block.type, block.data);
	return { ...errors, ...dataErrors };
}

export function validateBlockData(
	type: string,
	data: Record<string, unknown>
): Record<string, string> {
	const definition = blockTypeDefinition(type);
	const errors: Record<string, string> = {};
	if (!definition) {
		errors.type = 'Content block type is not registered.';
		return errors;
	}
	if (type === 'text' || type === 'note' || type === 'notes') {
		const value = data.text ?? data.content;
		if (typeof value !== 'string') {
			errors.text = 'Text block content must be a string.';
		} else if (!value.trim()) {
			errors.text = 'Text block content is required.';
		} else if (value.length > 200000) {
			errors.text = 'Text block content is too long.';
		}
		return errors;
	}
	if (type === 'media') {
		const mediaId = typeof data.mediaId === 'string' ? data.mediaId.trim() : '';
		if (!mediaId) errors.mediaId = 'Media blocks require a mediaId.';
		else if (!isUuid(mediaId)) errors.mediaId = 'Media blocks require a valid mediaId UUID.';
		return errors;
	}
	if (type === 'cardReference') {
		const cardId = typeof data.cardId === 'string' ? data.cardId.trim() : '';
		if (!cardId) errors.cardId = 'Card reference blocks require a cardId.';
		else if (!isUuid(cardId)) errors.cardId = 'Card reference blocks require a valid cardId UUID.';
		return errors;
	}
	if (type === 'table' && data.rows !== undefined) {
		if (!Array.isArray(data.rows)) errors.rows = 'Table block rows must be an array.';
	}
	return errors;
}

export function blockSummary(block: ContentBlock): string {
	const data = block.data ?? {};
	if (block.type === 'text' || block.type === 'note' || block.type === 'notes') {
		const value = data.text ?? data.content;
		if (typeof value === 'string') return value.trim();
	}
	if (block.type === 'media' && typeof data.mediaId === 'string') return data.mediaId;
	if (block.type === 'cardReference' && typeof data.cardId === 'string') return data.cardId;
	if (block.type === 'embed' && typeof data.url === 'string') return data.url;
	if (block.type === 'table' && Array.isArray(data.rows)) {
		return `${data.rows.length} ${data.rows.length === 1 ? 'row' : 'rows'}`;
	}
	try {
		return JSON.stringify(data);
	} catch {
		return block.type;
	}
}

export function truncateText(value: string, max = 120): string {
	const trimmed = value.trim();
	if (trimmed.length <= max) return trimmed;
	return `${trimmed.slice(0, max - 1)}…`;
}

export function canEditBlock(block: ContentBlock): boolean {
	return Boolean(blockTypeDefinition(block.type)) && (block.schemaVersion ?? 1) === 1;
}
