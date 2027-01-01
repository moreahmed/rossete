import type {
	Card,
	CardPropertyDefinition,
	CardPropertyValue,
	CardReference,
	CardType,
	ContentBlock,
	CoverImage,
	CreateCardRequest,
	FieldError,
	UpdateCardRequest
} from '#lib/api/cards.ts';
import { validateBlock } from '#lib/cards/blocks.ts';
import { cloneDataRecord, isUuid, stableStringify } from '#lib/cards/util.ts';

export type CoverRotation = 0 | 90 | 180 | 270;

export interface CardFormValues {
	name: string;
	aliases: string[];
	typeId: string;
	subtypeId: string;
	parentDocumentId: string;
	coverMediaId: string;
	coverRotation: CoverRotation;
	coverCropEnabled: boolean;
	coverCropX: string;
	coverCropY: string;
	coverCropWidth: string;
	coverCropHeight: string;
	properties: Record<string, string>;
	contentBlocks: ContentBlock[];
}

export const CARD_RENDERED_FIELDS = [
	'name',
	'aliases',
	'typeId',
	'subtypeId',
	'parentDocumentId',
	'coverImage',
	'coverMediaId',
	'coverRotation',
	'coverCropX',
	'coverCropY',
	'coverCropWidth',
	'coverCropHeight',
	'properties',
	'contentBlocks'
];

const DATETIME_PATTERN =
	/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d{1,9})?)?(?:Z|[+-]\d{2}:\d{2})$/;

export function normalizeCoverRotation(value: unknown): CoverRotation {
	return value === 90 || value === 180 || value === 270 ? value : 0;
}

export function emptyCardForm(): CardFormValues {
	return {
		name: '',
		aliases: [''],
		typeId: '',
		subtypeId: '',
		parentDocumentId: '',
		coverMediaId: '',
		coverRotation: 0,
		coverCropEnabled: false,
		coverCropX: '0',
		coverCropY: '0',
		coverCropWidth: '1',
		coverCropHeight: '1',
		properties: {},
		contentBlocks: []
	};
}

export function normalizeCover(cover: CoverImage | null | undefined): CoverImage | null {
	if (!cover) return null;
	const rotation = normalizeCoverRotation(cover.rotation);
	const normalized: CoverImage = { mediaId: cover.mediaId, rotation };
	if (cover.crop) {
		normalized.crop = {
			x: cover.crop.x ?? 0,
			y: cover.crop.y ?? 0,
			width: cover.crop.width ?? 1,
			height: cover.crop.height ?? 1
		};
	}
	return normalized;
}

function propertyValueToForm(value: unknown): string {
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

export function cardToForm(card: Card): CardFormValues {
	const cover = normalizeCover(card.coverImage);
	const properties: Record<string, string> = {};
	for (const [key, value] of Object.entries(card.properties ?? {})) {
		properties[key] = propertyValueToForm(value);
	}
	return {
		name: card.name,
		aliases: card.aliases.length > 0 ? [...card.aliases] : [''],
		typeId: card.typeId ?? '',
		subtypeId: card.subtypeId ?? '',
		parentDocumentId: card.parentDocumentId ?? '',
		coverMediaId: cover?.mediaId ?? '',
		coverRotation: cover?.rotation ?? 0,
		coverCropEnabled: Boolean(cover?.crop),
		coverCropX: cover?.crop ? String(cover.crop.x) : '0',
		coverCropY: cover?.crop ? String(cover.crop.y) : '0',
		coverCropWidth: cover?.crop ? String(cover.crop.width) : '1',
		coverCropHeight: cover?.crop ? String(cover.crop.height) : '1',
		properties,
		contentBlocks: (card.contentBlocks ?? []).map((block) => ({
			id: block.id,
			schemaVersion: block.schemaVersion,
			type: block.type,
			data: cloneDataRecord(block.data)
		}))
	};
}

export function normalizeCardForm(raw: unknown): CardFormValues {
	const base = emptyCardForm();
	if (!raw || typeof raw !== 'object') return base;
	const record = raw as Partial<CardFormValues>;
	const rawAliases = Array.isArray(record.aliases) ? record.aliases : [];
	const aliases = rawAliases.map((alias) =>
		typeof alias === 'string' ? alias : String(alias ?? '')
	);
	const properties: Record<string, string> = {};
	if (record.properties && typeof record.properties === 'object') {
		for (const [key, value] of Object.entries(record.properties)) {
			properties[key] = typeof value === 'string' ? value : propertyValueToForm(value);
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
					schemaVersion: block.schemaVersion,
					type: block.type,
					data: cloneDataRecord(block.data)
				}))
		: [];
	return {
		name: typeof record.name === 'string' ? record.name : base.name,
		aliases: aliases.length > 0 ? aliases : [''],
		typeId: typeof record.typeId === 'string' ? record.typeId : '',
		subtypeId: typeof record.subtypeId === 'string' ? record.subtypeId : '',
		parentDocumentId: typeof record.parentDocumentId === 'string' ? record.parentDocumentId : '',
		coverMediaId: typeof record.coverMediaId === 'string' ? record.coverMediaId : '',
		coverRotation: normalizeCoverRotation(record.coverRotation),
		coverCropEnabled: Boolean(record.coverCropEnabled),
		coverCropX: typeof record.coverCropX === 'string' ? record.coverCropX : base.coverCropX,
		coverCropY: typeof record.coverCropY === 'string' ? record.coverCropY : base.coverCropY,
		coverCropWidth:
			typeof record.coverCropWidth === 'string' ? record.coverCropWidth : base.coverCropWidth,
		coverCropHeight:
			typeof record.coverCropHeight === 'string' ? record.coverCropHeight : base.coverCropHeight,
		properties,
		contentBlocks
	};
}

export function isCardFormPristine(values: CardFormValues): boolean {
	if (values.name.trim()) return false;
	if (values.aliases.some((alias) => alias.trim())) return false;
	if (values.typeId.trim() || values.subtypeId.trim() || values.parentDocumentId.trim())
		return false;
	if (values.coverMediaId.trim() || values.coverCropEnabled) return false;
	if (Object.values(values.properties).some((value) => value.trim())) return false;
	return values.contentBlocks.length === 0;
}

// The server remains authoritative for full Unicode case folding.
function aliasComparisonKey(value: string): string {
	return value
		.normalize('NFC')
		.toLowerCase()
		.replace(/\u00df/g, 'ss')
		.replace(/\u03c2/g, '\u03c3');
}

export function cleanAliases(values: CardFormValues): string[] {
	return values.aliases
		.map((alias) => alias.trim().normalize('NFC'))
		.filter((alias) => alias.length > 0);
}

export function validateCardForm(
	values: CardFormValues,
	cardType: CardType | null,
	mode: 'create' | 'edit',
	originalCard?: Card | null
): Record<string, string> {
	const errors: Record<string, string> = {};

	const name = values.name.trim();
	if (!name) errors.name = 'Card name is required.';
	else if (name.length > 200) errors.name = 'Card name must be 200 characters or fewer.';

	const typeId = values.typeId.trim();
	const retainedType =
		mode === 'edit' && Boolean(originalCard) && (originalCard?.typeId ?? '') === typeId;
	if (typeId) {
		if (!cardType) {
			errors.typeId = retainedType
				? 'The retained Card type definition is unavailable.'
				: 'Choose an active Card type.';
		} else if (cardType.status === 'archived' && !retainedType) {
			errors.typeId = 'Choose an active Card type.';
		}
	}

	const subtypeId = values.subtypeId.trim();
	if (!typeId) {
		if (subtypeId) {
			errors.subtypeId = 'Untyped Cards cannot have a subtype.';
		}
	} else if (subtypeId) {
		if (!cardType) {
			errors.subtypeId = 'Choose a subtype belonging to the selected Card type.';
		} else {
			const subtype = cardType.subtypes.find((entry) => entry.id === subtypeId) ?? null;
			const retainedSubtype =
				mode === 'edit' &&
				Boolean(originalCard) &&
				originalCard?.typeId === typeId &&
				(originalCard?.subtypeId ?? '') === subtypeId;
			if (!subtype) {
				errors.subtypeId = 'Choose a subtype belonging to the selected Card type.';
			} else if (
				!retainedSubtype &&
				(cardType.status === 'archived' || subtype.status === 'archived')
			) {
				errors.subtypeId = 'Subtype must be an active subtype of the selected Card type.';
			}
		}
	} else if (mode === 'edit' && originalCard?.subtypeId) {
		const sameType = typeId === originalCard.typeId;
		if (sameType && cardType && cardType.status === 'archived') {
			errors.subtypeId = 'Card type must be active to change the subtype.';
		}
	}

	const parentDocumentId = values.parentDocumentId.trim();
	if (parentDocumentId && !isUuid(parentDocumentId)) {
		errors.parentDocumentId = 'Enter a valid parent document UUID.';
	}

	const aliases = cleanAliases(values);
	if (aliases.length > 50) {
		errors.aliases = 'A Card may have at most 50 aliases.';
	}
	const seenAliases = new Map<string, number>();
	for (let index = 0; index < values.aliases.length; index += 1) {
		const alias = values.aliases[index].trim().normalize('NFC');
		if (!alias) continue;
		if ([...alias].length > 100) {
			errors.aliases = `Alias ${index + 1} must be 100 Unicode characters or fewer.`;
			break;
		}
		const key = aliasComparisonKey(alias);
		if (key === aliasComparisonKey(name)) {
			errors.aliases = `Alias ${index + 1} must differ from the Card name.`;
			break;
		}
		if (seenAliases.has(key)) {
			errors.aliases = `Alias ${index + 1} duplicates alias ${(seenAliases.get(key) ?? 0) + 1}.`;
			break;
		}
		seenAliases.set(key, index);
	}

	const coverMediaId = values.coverMediaId.trim();
	if (coverMediaId && !isUuid(coverMediaId)) {
		errors.coverMediaId = 'Choose a valid cover image.';
	}
	if (!coverMediaId && values.coverCropEnabled) {
		errors.coverMediaId = 'Choose a cover image before setting crop metadata.';
	}
	if (values.coverCropEnabled) {
		const parseCrop = (
			raw: string,
			field: string,
			label: string,
			exclusiveMin: boolean
		): number | null => {
			const value = Number(raw.trim());
			if (!raw.trim() || !Number.isFinite(value)) {
				errors[field] = `${label} must be a number between 0 and 1.`;
				return null;
			}
			if (value < 0 || value > 1 || (exclusiveMin && value <= 0)) {
				errors[field] = exclusiveMin
					? `${label} must be greater than 0 and at most 1.`
					: `${label} must be between 0 and 1.`;
				return null;
			}
			return value;
		};
		const x = parseCrop(values.coverCropX, 'coverCropX', 'Crop X', false);
		const y = parseCrop(values.coverCropY, 'coverCropY', 'Crop Y', false);
		const width = parseCrop(values.coverCropWidth, 'coverCropWidth', 'Crop width', true);
		const height = parseCrop(values.coverCropHeight, 'coverCropHeight', 'Crop height', true);
		if (x !== null && width !== null && x + width > 1 && !errors.coverCropWidth) {
			errors.coverCropWidth = 'Crop X plus width must not exceed 1.';
		}
		if (y !== null && height !== null && y + height > 1 && !errors.coverCropHeight) {
			errors.coverCropHeight = 'Crop Y plus height must not exceed 1.';
		}
	}

	const definitions = typeId ? (cardType?.propertyDefinitions ?? []) : [];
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

	Object.assign(
		errors,
		validateContentBlocks(
			values.contentBlocks,
			mode === 'edit' ? originalCard?.contentBlocks : undefined
		)
	);

	return errors;
}

export function validateContentBlocks(
	blocks: ContentBlock[],
	retained?: ContentBlock[]
): Record<string, string> {
	const errors: Record<string, string> = {};
	if (blocks.length > 100) {
		errors.contentBlocks = 'A Card may contain at most 100 content blocks.';
	}
	blocks.forEach((block, index) => {
		if (retained?.some((original) => stableStringify(original) === stableStringify(block))) return;
		const blockErrors = validateBlock(block);
		const messages = Object.values(blockErrors);
		if (messages.length > 0) {
			errors[`block.${index}`] = `Block ${index + 1}: ${messages.join(' ')}`;
		}
	});
	return errors;
}

export function buildCoverImage(values: CardFormValues): CoverImage | null {
	const mediaId = values.coverMediaId.trim().toLowerCase();
	if (!mediaId) return null;
	const cover: CoverImage = {
		mediaId,
		rotation: normalizeCoverRotation(values.coverRotation)
	};
	if (values.coverCropEnabled) {
		cover.crop = {
			x: Number(values.coverCropX.trim()),
			y: Number(values.coverCropY.trim()),
			width: Number(values.coverCropWidth.trim()),
			height: Number(values.coverCropHeight.trim())
		};
	}
	return cover;
}

export function formProperties(
	values: CardFormValues,
	definitions: CardPropertyDefinition[],
	originalCard?: Card,
	preserveExtraProperties = true
): Record<string, CardPropertyValue> {
	const result: Record<string, CardPropertyValue> = {};
	if (originalCard && preserveExtraProperties) {
		const definitionKeys = new Set(definitions.map((definition) => definition.key));
		for (const [key, value] of Object.entries(originalCard.properties ?? {})) {
			if (!definitionKeys.has(key)) result[key] = value;
		}
	}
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

export function buildCreateCardInput(
	values: CardFormValues,
	cardType: CardType | null
): CreateCardRequest {
	const selectedType = cardType && values.typeId.trim() ? cardType : null;
	const definitions = selectedType?.propertyDefinitions ?? [];
	const parentDocumentId = values.parentDocumentId.trim();
	const subtypeId = selectedType ? values.subtypeId.trim() : '';
	return {
		name: values.name.trim(),
		aliases: cleanAliases(values),
		typeId: selectedType?.id ?? null,
		subtypeId: subtypeId || null,
		parentDocumentId: parentDocumentId || null,
		coverImage: buildCoverImage(values),
		properties: selectedType ? formProperties(values, definitions) : {},
		contentBlocks: values.contentBlocks.map((block) => ({
			id: block.id,
			schemaVersion: block.schemaVersion,
			type: block.type,
			data: cloneDataRecord(block.data)
		}))
	};
}

export function buildUpdateCardPatch(
	values: CardFormValues,
	card: Card,
	selectedType: CardType | null
): UpdateCardRequest {
	const patch: UpdateCardRequest = {};

	const name = values.name.trim();
	if (name !== card.name) patch.name = name;

	const aliases = cleanAliases(values);
	if (stableStringify(aliases) !== stableStringify(card.aliases ?? [])) {
		patch.aliases = aliases;
	}

	const currentTypeId = card.typeId ?? null;
	const nextTypeId = values.typeId.trim() || null;
	const typeChanged = nextTypeId !== currentTypeId;
	const convertedToUntyped = currentTypeId !== null && nextTypeId === null;
	if (typeChanged) patch.typeId = nextTypeId;

	const activeType = nextTypeId && selectedType?.id === nextTypeId ? selectedType : null;
	const subtypeId = activeType ? values.subtypeId.trim() || null : null;
	if (convertedToUntyped) {
		patch.subtypeId = null;
	} else if (typeChanged || subtypeId !== (card.subtypeId ?? null)) {
		patch.subtypeId = subtypeId;
	}

	const parentDocumentId = values.parentDocumentId.trim() || null;
	if (parentDocumentId !== (card.parentDocumentId ?? null)) {
		patch.parentDocumentId = parentDocumentId;
	}

	const coverImage = buildCoverImage(values);
	if (stableStringify(coverImage) !== stableStringify(normalizeCover(card.coverImage))) {
		patch.coverImage = coverImage;
	}

	if (convertedToUntyped) {
		// Typed -> untyped is an explicit destructive schema transition. Clear
		// all typed properties atomically with the type/subtype nulls.
		patch.properties = {};
	} else if (nextTypeId === null) {
		const nextProperties: Record<string, CardPropertyValue> = {};
		if (stableStringify(nextProperties) !== stableStringify(card.properties ?? {})) {
			patch.properties = nextProperties;
		}
	} else {
		const definitions = activeType?.propertyDefinitions ?? [];
		const nextProperties = formProperties(values, definitions, card, !typeChanged);
		if (stableStringify(nextProperties) !== stableStringify(card.properties ?? {})) {
			patch.properties = nextProperties;
		}
	}

	return patch;
}

function propertyKeyFromField(field: string): string | null {
	const dotMatch = /^properties\.(.+)$/.exec(field);
	if (dotMatch) return dotMatch[1];
	const bracketMatch = /^properties\[(?:"([^"]+)"|'([^']+)'|([^\]]+))\]$/.exec(field);
	if (bracketMatch) return bracketMatch[1] ?? bracketMatch[2] ?? bracketMatch[3] ?? null;
	return null;
}

export function mapCardFieldErrors(
	fieldErrors: FieldError[],
	definitions: CardPropertyDefinition[],
	form: CardFormValues
): { mapped: Record<string, string>; unmapped: string[] } {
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
			(field === 'subtypeId' && form.typeId) ||
			field === 'parentDocumentId'
		) {
			assign(field, item.message);
		} else if (field === 'aliases' || field.startsWith('aliases[')) {
			assign('aliases', item.message);
		} else if (field === 'coverImage') {
			assign('coverImage', item.message);
		} else if (field === 'coverImage.mediaId') {
			assign('coverMediaId', item.message);
		} else if (field === 'coverImage.rotation') {
			assign('coverRotation', item.message);
		} else if (field === 'coverImage.crop' || field === 'coverImage.crop.x') {
			assign(field === 'coverImage.crop' ? 'coverImage' : 'coverCropX', item.message);
		} else if (field === 'coverImage.crop.y') {
			assign('coverCropY', item.message);
		} else if (field === 'coverImage.crop.width') {
			assign('coverCropWidth', item.message);
		} else if (field === 'coverImage.crop.height') {
			assign('coverCropHeight', item.message);
		} else if (field === 'properties') {
			assign('properties', item.message);
		} else if (field.startsWith('properties.') || field.startsWith('properties[')) {
			const key = propertyKeyFromField(field);
			if (key && definitionKeys.has(key)) assign(`property.${key}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else if (field === 'contentBlocks') {
			assign('contentBlocks', item.message);
		} else if (field.startsWith('contentBlocks[')) {
			const indexMatch = /^contentBlocks\[(\d+)\]/.exec(field);
			if (indexMatch && Number(indexMatch[1]) < form.contentBlocks.length)
				assign(`block.${indexMatch[1]}`, item.message);
			else unmapped.push(`${field}: ${item.message}`);
		} else if (field !== 'subtypeId' && CARD_RENDERED_FIELDS.includes(field)) {
			assign(field, item.message);
		} else {
			unmapped.push(`${field}: ${item.message}`);
		}
	}
	return { mapped, unmapped };
}

export type CardReferenceInfo =
	| { status: 'available'; name: string }
	| { status: 'deleted' }
	| { status: 'forbidden' }
	| { status: 'unavailable' };

export function extractCardReferences(card: Card): string[] {
	const ids = new Set<string>();
	for (const value of Object.values(card.properties ?? {})) {
		if (value && typeof value === 'object' && !Array.isArray(value)) {
			const record = value as unknown as Record<string, unknown>;
			if (typeof record.cardId === 'string' && isUuid(record.cardId)) {
				ids.add(record.cardId);
			}
		}
	}
	for (const block of card.contentBlocks ?? []) {
		const cardId = block.data?.cardId;
		if (typeof cardId === 'string' && isUuid(cardId)) ids.add(cardId);
	}
	return [...ids];
}

export function cardPropertyDisplay(value: CardPropertyValue | undefined): string {
	if (value === undefined || value === null) return '—';
	if (typeof value === 'boolean') return value ? 'True' : 'False';
	if (typeof value === 'number') return String(value);
	if (typeof value === 'string') return value || '—';
	if (typeof value === 'object' && typeof value.cardId === 'string') return value.cardId;
	return '—';
}
