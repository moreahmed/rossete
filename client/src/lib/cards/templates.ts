import type {
	CardPropertyDefinition,
	CardPropertyValue,
	CardReference,
	CardTemplate,
	CardType,
	ContentBlock,
	CreateCardTemplateRequest,
	FieldError,
	UpdateCardTemplateRequest
} from '#lib/api/cards.ts';
import { validateContentBlocks } from '#lib/cards/form.ts';
import { cloneDataRecord, isUuid, stableStringify } from '#lib/cards/util.ts';

const DATETIME_PATTERN =
	/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d{1,9})?)?(?:Z|[+-]\d{2}:\d{2})$/;

export interface CardTemplateFormValues {
	name: string;
	subtypeId: string;
	properties: Record<string, string>;
	contentBlocks: ContentBlock[];
}

export function emptyCardTemplateForm(): CardTemplateFormValues {
	return {
		name: '',
		subtypeId: '',
		properties: {},
		contentBlocks: []
	};
}

export function templatePropertyValueToForm(value: unknown): string {
	if (value === null || value === undefined) return '';
	if (typeof value === 'boolean') return value ? 'true' : 'false';
	if (typeof value === 'number') return Number.isFinite(value) ? String(value) : '';
	if (typeof value === 'string') return value;
	if (typeof value === 'object') {
		const record = value as Record<string, unknown>;
		if (typeof record.cardId === 'string') return record.cardId;
	}
	return '';
}

export function cardTemplateToForm(
	template: CardTemplate,
	cardType?: CardType | null
): CardTemplateFormValues {
	const properties: Record<string, string> = {};
	for (const definition of cardType?.propertyDefinitions ?? []) {
		properties[definition.key] = '';
	}
	for (const [key, value] of Object.entries(template.propertyValues ?? {})) {
		properties[key] = templatePropertyValueToForm(value);
	}
	return {
		name: template.name,
		subtypeId: template.subtypeId ?? '',
		properties,
		contentBlocks: (template.contentBlocks ?? []).map((block) => ({
			id: block.id,
			type: block.type,
			data: cloneDataRecord(block.data)
		}))
	};
}

export function cloneContentBlocks(blocks: ContentBlock[]): ContentBlock[] {
	return blocks.map((block) => ({
		id: block.id,
		type: block.type,
		data: cloneDataRecord(block.data)
	}));
}

export function normalizeCardTemplateForm(raw: unknown): CardTemplateFormValues {
	const base = emptyCardTemplateForm();
	if (!raw || typeof raw !== 'object') return base;
	const record = raw as Partial<CardTemplateFormValues>;
	const properties: Record<string, string> = {};
	if (record.properties && typeof record.properties === 'object') {
		for (const [key, value] of Object.entries(record.properties)) {
			properties[key] =
				typeof value === 'string' ? value : templatePropertyValueToForm(value);
		}
	}
	const contentBlocks = Array.isArray(record.contentBlocks)
		? record.contentBlocks
				.filter(
					(block): block is ContentBlock =>
						Boolean(block) &&
						typeof block === 'object' &&
						typeof block.id === 'string' &&
						typeof block.type === 'string'
				)
				.map((block) => ({
					id: block.id,
					type: block.type,
					data: cloneDataRecord(block.data)
				}))
		: [];
	return {
		name: typeof record.name === 'string' ? record.name : '',
		subtypeId: typeof record.subtypeId === 'string' ? record.subtypeId : '',
		properties,
		contentBlocks
	};
}

export function isCardTemplateFormPristine(values: CardTemplateFormValues): boolean {
	if (values.name.trim()) return false;
	if (values.subtypeId.trim()) return false;
	if (Object.values(values.properties).some((value) => value.trim())) return false;
	return values.contentBlocks.length === 0;
}

export function validateCardTemplateForm(
	values: CardTemplateFormValues,
	cardType: CardType | null,
	originalTemplate?: CardTemplate | null
): Record<string, string> {
	const errors: Record<string, string> = {};

	const name = values.name.trim();
	if (!name) errors.name = 'Template name is required.';
	else if (name.length > 120) errors.name = 'Template name must be 120 characters or fewer.';

	const subtypeId = values.subtypeId.trim();
	if (subtypeId) {
		const subtype = cardType?.subtypes.find((entry) => entry.id === subtypeId) ?? null;
		if (!cardType || !subtype) {
			errors.subtypeId = 'Choose a subtype belonging to the selected Card type.';
		} else {
			const retainedArchived =
				Boolean(originalTemplate) &&
				originalTemplate?.typeId === cardType.id &&
				(originalTemplate?.subtypeId ?? '') === subtypeId;
			if (!retainedArchived && (cardType.status === 'archived' || subtype.status === 'archived')) {
				errors.subtypeId = 'Subtype must be an active subtype of the selected Card type.';
			}
		}
	}

	const definitions = cardType?.propertyDefinitions ?? [];
	for (const definition of definitions) {
		const field = `property.${definition.key}`;
		const raw = (values.properties[definition.key] ?? '').trim();
		if (!raw) {
			if (definition.required) errors[field] = `${definition.label} is required.`;
			continue;
		}
		switch (definition.kind) {
			case 'text':
				break;
			case 'number': {
				const value = Number(raw);
				if (!Number.isFinite(value)) errors[field] = 'Enter a valid number.';
				break;
			}
			case 'dateTime': {
				const parsed = Date.parse(raw);
				if (!DATETIME_PATTERN.test(raw) || Number.isNaN(parsed)) {
					errors[field] = 'Enter a date/time such as 2026-01-31T14:30:00Z.';
				}
				break;
			}
			case 'boolean':
				if (raw !== 'true' && raw !== 'false') {
					errors[field] = 'Choose True or False.';
				}
				break;
			case 'option':
				if (!(definition.options ?? []).some((option) => option.trim() === raw)) {
					errors[field] = 'Choose one of the defined options.';
				}
				break;
			case 'cardReference':
				if (!isUuid(raw)) errors[field] = 'Enter a valid Card UUID.';
				break;
		}
	}

	Object.assign(errors, validateContentBlocks(values.contentBlocks));
	return errors;
}

export function templateFormProperties(
	values: CardTemplateFormValues,
	definitions: CardPropertyDefinition[]
): Record<string, CardPropertyValue> {
	const result: Record<string, CardPropertyValue> = {};
	for (const definition of definitions) {
		const raw = values.properties[definition.key] ?? '';
		if (!raw.trim()) continue;
		switch (definition.kind) {
			case 'text':
				result[definition.key] = raw.trim();
				break;
			case 'number':
				result[definition.key] = Number(raw.trim());
				break;
			case 'dateTime':
				result[definition.key] = raw.trim();
				break;
			case 'boolean':
				result[definition.key] = raw.trim() === 'true';
				break;
			case 'option':
				result[definition.key] = raw.trim();
				break;
			case 'cardReference': {
				const reference: CardReference = { cardId: raw.trim().toLowerCase() };
				result[definition.key] = reference;
				break;
			}
		}
	}
	return result;
}

export function buildCreateCardTemplateRequest(
	values: CardTemplateFormValues,
	cardType: CardType
): CreateCardTemplateRequest {
	const subtypeId = values.subtypeId.trim();
	return {
		name: values.name.trim(),
		typeId: cardType.id,
		subtypeId: subtypeId || null,
		propertyValues: templateFormProperties(values, cardType.propertyDefinitions ?? []),
		contentBlocks: cloneContentBlocks(values.contentBlocks)
	};
}

export function buildCardTemplatePatch(
	values: CardTemplateFormValues,
	original: CardTemplate,
	cardType: CardType
): UpdateCardTemplateRequest {
	const patch: UpdateCardTemplateRequest = {};

	const name = values.name.trim();
	if (name !== original.name) patch.name = name;

	const subtypeId = values.subtypeId.trim() || null;
	if (subtypeId !== (original.subtypeId ?? null)) patch.subtypeId = subtypeId;

	const propertyValues = templateFormProperties(values, cardType.propertyDefinitions ?? []);
	if (stableStringify(propertyValues) !== stableStringify(original.propertyValues ?? {})) {
		patch.propertyValues = propertyValues;
	}

	const contentBlocks = cloneContentBlocks(values.contentBlocks);
	if (stableStringify(contentBlocks) !== stableStringify(original.contentBlocks ?? [])) {
		patch.contentBlocks = contentBlocks;
	}

	return patch;
}

function propertyKeyFromField(field: string): string | null {
	const dotMatch = /^(?:propertyValues|properties)\.(.+)$/.exec(field);
	if (dotMatch) return dotMatch[1];
	const bracketMatch =
		/^(?:propertyValues|properties)\[(?:"([^"]+)"|'([^']+)'|([^\]]+))\]$/.exec(field);
	if (bracketMatch) return bracketMatch[1] ?? bracketMatch[2] ?? bracketMatch[3] ?? null;
	return null;
}

export function mapCardTemplateFieldErrors(fieldErrors: FieldError[]): {
	mapped: Record<string, string>;
	unmapped: string[];
} {
	const mapped: Record<string, string> = {};
	const unmapped: string[] = [];

	const assign = (field: string, message: string) => {
		if (mapped[field]) mapped[field] = `${mapped[field]} ${message}`;
		else mapped[field] = message;
	};

	for (const item of fieldErrors) {
		const field = item.field;
		if (
			field === 'name' ||
			field === 'typeId' ||
			field === 'subtypeId' ||
			field === 'status' ||
			field === 'propertyValues' ||
			field === 'request'
		) {
			assign(field, item.message);
		} else if (field.startsWith('propertyValues') || field.startsWith('properties')) {
			const key = propertyKeyFromField(field);
			if (key) assign(`property.${key}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else if (field === 'contentBlocks') {
			assign('contentBlocks', item.message);
		} else if (field.startsWith('contentBlocks[')) {
			const indexMatch = /^contentBlocks\[(\d+)\]/.exec(field);
			if (indexMatch) assign(`block.${indexMatch[1]}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else {
			unmapped.push(`${field}: ${item.message}`);
		}
	}
	return { mapped, unmapped };
}

export function duplicateTemplateForm(
	template: CardTemplate,
	cardType: CardType
): CardTemplateFormValues {
	const base = cardTemplateToForm(template, cardType);
	const copyName = `${template.name} (copy)`.slice(0, 120);
	return {
		...base,
		name: copyName,
		subtypeId: base.subtypeId,
		properties: { ...base.properties },
		contentBlocks: cloneContentBlocks(base.contentBlocks)
	};
}
