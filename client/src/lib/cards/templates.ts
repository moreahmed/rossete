import type {
	CardPropertyDefinition,
	CardPropertyValue,
	CardReference,
	CardTemplate,
	CardType,
	ContentBlock,
	CreateCardTemplateRequest,
	FieldError,
	SystemCardTemplate,
	UpdateCardTemplateRequest
} from '#lib/api/cards.ts';
import { validateContentBlocks } from '#lib/cards/form.ts';
import { cloneDataRecord, isUuid, stableStringify } from '#lib/cards/util.ts';

const DATETIME_PATTERN =
	/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d{1,9})?)?(?:Z|[+-]\d{2}:\d{2})$/;

export interface CardTemplateFormValues {
	name: string;
	typeId: string;
	subtypeId: string;
	properties: Record<string, string>;
	contentBlocks: ContentBlock[];
}

export type CardTemplateSelection =
	{ source: 'world'; template: CardTemplate } | { source: 'system'; template: SystemCardTemplate };

export function systemTemplateType(
	cardTypes: CardType[],
	typeKey: string | null
): CardType | undefined {
	if (typeKey === null) return undefined;
	return (
		cardTypes.find((type) => type.scope === 'system' && type.systemKey === typeKey) ??
		cardTypes.find((type) => type.systemKey === typeKey)
	);
}

export function cardTemplateSelectionKey(selection: CardTemplateSelection): string {
	return selection.source === 'system' ? `system:${selection.template.id}` : selection.template.id;
}

export function emptyCardTemplateForm(): CardTemplateFormValues {
	return {
		name: '',
		typeId: '',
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
	const typeId = template.typeId ?? '';
	const properties: Record<string, string> = {};
	if (typeId) {
		for (const definition of cardType?.propertyDefinitions ?? []) {
			properties[definition.key] = '';
		}
		for (const [key, value] of Object.entries(template.propertyValues ?? {})) {
			properties[key] = templatePropertyValueToForm(value);
		}
	}
	return {
		name: template.name,
		typeId,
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

export function normalizeCardTemplateForm(
	raw: unknown,
	fallbackTypeId = ''
): CardTemplateFormValues {
	const base = emptyCardTemplateForm();
	if (!raw || typeof raw !== 'object') return base;
	const record = raw as Partial<CardTemplateFormValues>;
	const typeId = typeof record.typeId === 'string' ? record.typeId : fallbackTypeId;
	const properties: Record<string, string> = {};
	if (typeId && record.properties && typeof record.properties === 'object') {
		for (const [key, value] of Object.entries(record.properties)) {
			properties[key] = typeof value === 'string' ? value : templatePropertyValueToForm(value);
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
		typeId,
		subtypeId: typeId && typeof record.subtypeId === 'string' ? record.subtypeId : '',
		properties,
		contentBlocks
	};
}

export function isCardTemplateFormPristine(values: CardTemplateFormValues): boolean {
	if (values.name.trim()) return false;
	if (values.typeId.trim()) return false;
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

	const typeId = values.typeId.trim();
	const retainedType = Boolean(originalTemplate) && (originalTemplate?.typeId ?? '') === typeId;
	if (typeId) {
		if (!cardType || cardType.id !== typeId) {
			errors.typeId = retainedType
				? 'The retained Card type definition is unavailable.'
				: 'Choose an active Card type.';
		} else if (cardType.status === 'archived' && !retainedType) {
			errors.typeId = 'Choose an active Card type.';
		}
	}

	const subtypeId = values.subtypeId.trim();
	const selectedType = typeId ? cardType : null;
	if (!typeId) {
		if (subtypeId) {
			errors.subtypeId = 'Untyped Card templates cannot have a subtype.';
		}
	} else if (subtypeId) {
		const subtype = selectedType?.subtypes.find((entry) => entry.id === subtypeId) ?? null;
		if (!selectedType || !subtype) {
			errors.subtypeId = 'Choose a subtype belonging to the selected Card type.';
		} else {
			const retainedArchived =
				Boolean(originalTemplate) &&
				originalTemplate?.typeId === selectedType.id &&
				(originalTemplate?.subtypeId ?? '') === subtypeId;
			if (
				!retainedArchived &&
				(selectedType.status === 'archived' || subtype.status === 'archived')
			) {
				errors.subtypeId = 'Subtype must be an active subtype of the selected Card type.';
			}
		}
	}

	const definitions = selectedType?.propertyDefinitions ?? [];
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
	cardType: CardType | null
): CreateCardTemplateRequest {
	const requestedTypeId = values.typeId.trim();
	const selectedType = requestedTypeId && cardType?.id === requestedTypeId ? cardType : null;
	const subtypeId = selectedType ? values.subtypeId.trim() : '';
	return {
		name: values.name.trim(),
		typeId: selectedType?.id ?? null,
		subtypeId: subtypeId || null,
		propertyValues: selectedType
			? templateFormProperties(values, selectedType.propertyDefinitions ?? [])
			: {},
		contentBlocks: cloneContentBlocks(values.contentBlocks)
	};
}

export function buildDuplicateSystemCardTemplateRequest(
	systemTemplate: SystemCardTemplate,
	name: string
): CreateCardTemplateRequest {
	return {
		name: name.trim(),
		sourceSystemTemplateId: systemTemplate.id,
		propertyValues: { ...(systemTemplate.propertyValues ?? {}) },
		contentBlocks: cloneContentBlocks(systemTemplate.contentBlocks ?? [])
	};
}

export function buildCardTemplatePatch(
	values: CardTemplateFormValues,
	original: CardTemplate,
	cardType: CardType | null
): UpdateCardTemplateRequest {
	const patch: UpdateCardTemplateRequest = {};

	const name = values.name.trim();
	if (name !== original.name) patch.name = name;

	const untyped = !original.typeId;
	const subtypeId = untyped ? null : values.subtypeId.trim() || null;
	if (subtypeId !== (original.subtypeId ?? null)) patch.subtypeId = subtypeId;

	const propertyValues =
		untyped || !cardType ? {} : templateFormProperties(values, cardType.propertyDefinitions ?? []);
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
	const bracketMatch = /^(?:propertyValues|properties)\[(?:"([^"]+)"|'([^']+)'|([^\]]+))\]$/.exec(
		field
	);
	if (bracketMatch) return bracketMatch[1] ?? bracketMatch[2] ?? bracketMatch[3] ?? null;
	return null;
}

export function mapCardTemplateFieldErrors(
	fieldErrors: FieldError[],
	definitions: CardPropertyDefinition[],
	blockCount: number
): {
	mapped: Record<string, string>;
	unmapped: string[];
} {
	const mapped: Record<string, string> = {};
	const unmapped: string[] = [];
	const definitionKeys = new Set(definitions.map((definition) => definition.key));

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
			field === 'propertyValues'
		) {
			assign(field, item.message);
		} else if (field.startsWith('propertyValues') || field.startsWith('properties')) {
			const key = propertyKeyFromField(field);
			if (key && definitionKeys.has(key)) assign(`property.${key}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else if (field === 'contentBlocks') {
			assign('contentBlocks', item.message);
		} else if (field.startsWith('contentBlocks[')) {
			const indexMatch = /^contentBlocks\[(\d+)\]/.exec(field);
			if (indexMatch && Number(indexMatch[1]) < blockCount)
				assign(`block.${indexMatch[1]}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else {
			unmapped.push(`${field}: ${item.message}`);
		}
	}
	return { mapped, unmapped };
}

export function duplicateTemplateForm(
	template: CardTemplate,
	cardType: CardType | null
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
