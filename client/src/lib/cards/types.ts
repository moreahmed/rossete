import {
	type CardPropertyDefinition,
	type CardSubtypeInput,
	type CardType,
	type CardTypeRequest,
	type CardTypeUpdateRequest,
	type FieldError,
	type PropertyKind
} from '#lib/api/cards.ts';
import { stableStringify } from '#lib/cards/util.ts';

export const PROPERTY_KINDS: { value: PropertyKind; label: string }[] = [
	{ value: 'text', label: 'Text' },
	{ value: 'number', label: 'Number' },
	{ value: 'dateTime', label: 'Date/time' },
	{ value: 'boolean', label: 'Boolean' },
	{ value: 'option', label: 'Option' },
	{ value: 'cardReference', label: 'Card reference' }
];

export function propertyKindLabel(kind: string): string {
	return PROPERTY_KINDS.find((entry) => entry.value === kind)?.label ?? kind;
}

export type SubtypeFormStatus = 'active' | 'archived';

export interface SubtypeFormValue {
	id: string;
	name: string;
	status: SubtypeFormStatus;
}

export interface PropertyDefinitionFormValue {
	key: string;
	label: string;
	kind: PropertyKind;
	required: boolean;
	optionsText: string;
}

export interface CardTypeFormValues {
	name: string;
	subtypes: SubtypeFormValue[];
	propertyDefinitions: PropertyDefinitionFormValue[];
}

export function emptySubtypeFormValue(): SubtypeFormValue {
	return { id: '', name: '', status: 'active' };
}

export function normalizeSubtypeFormStatus(value: unknown): SubtypeFormStatus {
	return value === 'archived' ? 'archived' : 'active';
}

export function orderSubtypeRows(rows: SubtypeFormValue[]): SubtypeFormValue[] {
	return [
		...rows.filter((row) => row.status !== 'archived'),
		...rows.filter((row) => row.status === 'archived')
	];
}

export function emptyPropertyDefinitionFormValue(): PropertyDefinitionFormValue {
	return { key: '', label: '', kind: 'text', required: false, optionsText: '' };
}

export function emptyCardTypeForm(): CardTypeFormValues {
	return { name: '', subtypes: [], propertyDefinitions: [] };
}

export function cardTypeToForm(type: CardType): CardTypeFormValues {
	return {
		name: type.name,
		subtypes: orderSubtypeRows(
			(type.subtypes ?? []).map((subtype) => ({
				id: subtype.id,
				name: subtype.name,
				status: normalizeSubtypeFormStatus(subtype.status)
			}))
		),
		propertyDefinitions: (type.propertyDefinitions ?? []).map((definition) => ({
			key: definition.key,
			label: definition.label,
			kind: definition.kind,
			required: definition.required,
			optionsText: (definition.options ?? []).join('\n')
		}))
	};
}

function normalizeKind(value: unknown): PropertyKind {
	return PROPERTY_KINDS.some((entry) => entry.value === value) ? (value as PropertyKind) : 'text';
}

export function normalizeCardTypeForm(raw: unknown): CardTypeFormValues {
	if (!raw || typeof raw !== 'object') return emptyCardTypeForm();
	const record = raw as Partial<CardTypeFormValues>;
	const subtypes = Array.isArray(record.subtypes)
		? orderSubtypeRows(
				record.subtypes.map((subtype) => ({
					id: typeof subtype?.id === 'string' ? subtype.id : '',
					name: typeof subtype?.name === 'string' ? subtype.name : '',
					status: normalizeSubtypeFormStatus(subtype?.status)
				}))
			)
		: [];
	const propertyDefinitions = Array.isArray(record.propertyDefinitions)
		? record.propertyDefinitions.map((definition) => ({
				key: typeof definition?.key === 'string' ? definition.key : '',
				label: typeof definition?.label === 'string' ? definition.label : '',
				kind: normalizeKind(definition?.kind),
				required: Boolean(definition?.required),
				optionsText: typeof definition?.optionsText === 'string' ? definition.optionsText : ''
			}))
		: [];
	return {
		name: typeof record.name === 'string' ? record.name : '',
		subtypes,
		propertyDefinitions
	};
}

export function isCardTypeFormPristine(values: CardTypeFormValues): boolean {
	if (values.name.trim()) return false;
	if (values.subtypes.some((subtype) => subtype.name.trim())) return false;
	if (
		values.propertyDefinitions.some(
			(definition) =>
				definition.key.trim() ||
				definition.label.trim() ||
				definition.kind !== 'text' ||
				definition.required ||
				definition.optionsText.trim()
		)
	) {
		return false;
	}
	return true;
}

export function parseOptionsText(text: string): string[] {
	return text
		.split(/\r?\n/)
		.map((line) => line.trim())
		.filter((line) => line.length > 0);
}

export function validateCardTypeForm(values: CardTypeFormValues): Record<string, string> {
	const errors: Record<string, string> = {};
	const name = values.name.trim();
	if (!name) errors.name = 'Card type name is required.';
	else if (name.length > 120) errors.name = 'Card type name must be 120 characters or fewer.';

	const activeSubtypes = values.subtypes.filter((subtype) => subtype.status !== 'archived');
	if (activeSubtypes.length > 100) {
		errors.subtypes = 'A Card type may define at most 100 active subtypes.';
	}
	const subtypeNames = new Map<string, number>();
	values.subtypes.forEach((subtype, index) => {
		if (subtype.status === 'archived') return;
		const subtypeName = subtype.name.trim();
		const field = `subtype.${index}`;
		if (!subtypeName) {
			errors[field] = 'Subtype name is required.';
			return;
		}
		if (subtypeName.length > 120) {
			errors[field] = 'Subtype name must be 120 characters or fewer.';
			return;
		}
		const key = subtypeName.toLowerCase();
		if (subtypeNames.has(key)) {
			errors[field] = `Subtype name duplicates subtype ${(subtypeNames.get(key) ?? 0) + 1}.`;
			return;
		}
		subtypeNames.set(key, index);
	});

	if (values.propertyDefinitions.length > 200) {
		errors.propertyDefinitions = 'A Card type may define at most 200 properties.';
	}
	const propertyKeys = new Map<string, number>();
	values.propertyDefinitions.forEach((definition, index) => {
		const prefix = `property.${index}`;
		const key = definition.key.trim();
		if (!key) {
			errors[`${prefix}.key`] = 'Property key is required.';
		} else if (key.length > 100) {
			errors[`${prefix}.key`] = 'Property key must be 100 characters or fewer.';
		} else {
			const keyLower = key.toLowerCase();
			if (propertyKeys.has(keyLower)) {
				errors[`${prefix}.key`] =
					`Property key duplicates property ${(propertyKeys.get(keyLower) ?? 0) + 1}.`;
			} else {
				propertyKeys.set(keyLower, index);
			}
		}

		const label = definition.label.trim();
		if (!label) {
			errors[`${prefix}.label`] = 'Property label is required.';
		} else if (label.length > 120) {
			errors[`${prefix}.label`] = 'Property label must be 120 characters or fewer.';
		}

		if (!PROPERTY_KINDS.some((entry) => entry.value === definition.kind)) {
			errors[`${prefix}.kind`] = 'Choose a supported property kind.';
		}

		if (definition.kind === 'option') {
			const options = parseOptionsText(definition.optionsText);
			if (options.length === 0) {
				errors[`${prefix}.options`] = 'Add at least one option, one per line.';
			} else if (options.length > 100) {
				errors[`${prefix}.options`] = 'Option properties may define at most 100 options.';
			} else {
				const seenOptions = new Map<string, number>();
				for (let optionIndex = 0; optionIndex < options.length; optionIndex += 1) {
					const option = options[optionIndex];
					if (option.length > 120) {
						errors[`${prefix}.options`] =
							`Option ${optionIndex + 1} must be 120 characters or fewer.`;
						break;
					}
					const optionKey = option.toLowerCase();
					if (seenOptions.has(optionKey)) {
						errors[`${prefix}.options`] =
							`Option ${optionIndex + 1} duplicates option ${(seenOptions.get(optionKey) ?? 0) + 1}.`;
						break;
					}
					seenOptions.set(optionKey, optionIndex);
				}
			}
		}
	});

	return errors;
}

function normalizedRequestSubtypes(values: CardTypeFormValues): CardSubtypeInput[] {
	return values.subtypes
		.filter((subtype) => subtype.status !== 'archived')
		.map((subtype) => {
			const id = subtype.id.trim();
			return id ? { id, name: subtype.name.trim() } : { name: subtype.name.trim() };
		});
}

function normalizedRequestDefinitions(values: CardTypeFormValues): CardPropertyDefinition[] {
	return values.propertyDefinitions.map((definition) => {
		const base: CardPropertyDefinition = {
			key: definition.key.trim(),
			label: definition.label.trim(),
			kind: definition.kind,
			required: definition.required
		};
		if (definition.kind === 'option') {
			base.options = parseOptionsText(definition.optionsText);
		}
		return base;
	});
}

export function cardTypeFormToRequest(values: CardTypeFormValues): CardTypeRequest {
	return {
		name: values.name.trim(),
		subtypes: normalizedRequestSubtypes(values),
		propertyDefinitions: normalizedRequestDefinitions(values)
	};
}

function currentDefinitionsForComparison(current: CardType): CardPropertyDefinition[] {
	return (current.propertyDefinitions ?? []).map((definition) => {
		const base: CardPropertyDefinition = {
			key: definition.key,
			label: definition.label,
			kind: definition.kind,
			required: definition.required
		};
		if (definition.kind === 'option') base.options = definition.options ?? [];
		return base;
	});
}

function currentSubtypesForComparison(current: CardType): CardSubtypeInput[] {
	return (current.subtypes ?? [])
		.filter((subtype) => normalizeSubtypeFormStatus(subtype.status) === 'active')
		.map((subtype) => ({ id: subtype.id, name: subtype.name }));
}

export function buildCardTypePatch(
	values: CardTypeFormValues,
	current: CardType
): CardTypeUpdateRequest {
	const patch: CardTypeUpdateRequest = {};

	const name = values.name.trim();
	if (name !== current.name) patch.name = name;

	const nextSubtypes = normalizedRequestSubtypes(values);
	if (stableStringify(nextSubtypes) !== stableStringify(currentSubtypesForComparison(current))) {
		patch.subtypes = nextSubtypes;
	}

	const nextDefinitions = normalizedRequestDefinitions(values);
	if (
		stableStringify(nextDefinitions) !== stableStringify(currentDefinitionsForComparison(current))
	) {
		patch.propertyDefinitions = nextDefinitions;
	}

	return patch;
}

export function mapCardTypeFieldErrors(fieldErrors: FieldError[]): {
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
		if (field === 'name') {
			assign('name', item.message);
			continue;
		}
		if (field === 'subtypes') {
			assign('subtypes', item.message);
			continue;
		}
		const subtypeMatch = /^subtypes\[(\d+)\](?:\.name)?$/.exec(field);
		if (subtypeMatch) {
			assign(`subtype.${subtypeMatch[1]}`, item.message);
			continue;
		}
		if (field === 'propertyDefinitions') {
			assign('propertyDefinitions', item.message);
			continue;
		}
		const propertyMatch = /^propertyDefinitions\[(\d+)\](?:\.(.+))?$/.exec(field);
		if (propertyMatch) {
			const index = propertyMatch[1];
			const sub = propertyMatch[2] ?? '';
			if (sub === 'key') assign(`property.${index}.key`, item.message);
			else if (sub === 'label') assign(`property.${index}.label`, item.message);
			else if (sub === 'kind') assign(`property.${index}.kind`, item.message);
			else if (sub === 'options' || sub.startsWith('options[')) {
				assign(`property.${index}.options`, item.message);
			} else assign(`property.${index}.key`, item.message);
			continue;
		}
		unmapped.push(`${field}: ${item.message}`);
	}
	return { mapped, unmapped };
}
