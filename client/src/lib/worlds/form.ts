import type {
	CreateWorldInput,
	FieldError,
	UpdateWorldInput,
	World,
	WorldColorMode,
	WorldTheme
} from '#lib/api/worlds.ts';

export interface WorldFormValues {
	name: string;
	description: string;
	genre: string;
	colorMode: WorldColorMode | '';
	accentColor: string;
}

export const WORLD_FORM_RENDERED_FIELDS = [
	'name',
	'description',
	'genre',
	'colorMode',
	'accentColor',
	'theme'
];

export function emptyWorldForm(): WorldFormValues {
	return {
		name: '',
		description: '',
		genre: '',
		colorMode: '',
		accentColor: ''
	};
}

export function worldToForm(world: World): WorldFormValues {
	return {
		name: world.name,
		description: world.description ?? '',
		genre: world.genre ?? '',
		colorMode: world.theme?.colorMode ?? 'system',
		accentColor: world.theme?.accentColor ?? ''
	};
}

export function validateWorldForm(values: WorldFormValues): Record<string, string> {
	const errors: Record<string, string> = {};
	const name = values.name.trim();
	if (!name) {
		errors.name = 'World name is required.';
	} else if (name.length > 120) {
		errors.name = 'World name must be 120 characters or fewer.';
	}

	const description = values.description.trim();
	if (description.length > 2000) {
		errors.description = 'Description must be 2,000 characters or fewer.';
	}

	const genre = values.genre.trim();
	if (genre.length > 100) {
		errors.genre = 'Genre must be 100 characters or fewer.';
	}

	if (
		values.colorMode !== '' &&
		values.colorMode !== 'light' &&
		values.colorMode !== 'dark' &&
		values.colorMode !== 'system'
	) {
		errors.colorMode = 'Choose light, dark, or system color mode.';
	}

	const accentColor = values.accentColor.trim();
	if (accentColor && !/^#[0-9A-Fa-f]{6}$/.test(accentColor)) {
		errors.accentColor = 'Use a 6-digit hex color such as #4A88A0.';
	}

	return errors;
}

function themeFromForm(values: WorldFormValues): WorldTheme {
	const theme: WorldTheme = {};
	if (values.colorMode) theme.colorMode = values.colorMode;
	const accentColor = values.accentColor.trim();
	if (accentColor) theme.accentColor = accentColor;
	return theme;
}

export function toCreateWorldInput(values: WorldFormValues): CreateWorldInput {
	const input: CreateWorldInput = {
		name: values.name.trim()
	};
	const description = values.description.trim();
	if (description) input.description = description;
	const genre = values.genre.trim();
	if (genre) input.genre = genre;
	const theme = themeFromForm(values);
	if (Object.keys(theme).length > 0) input.theme = theme;
	return input;
}

export function buildWorldPatch(values: WorldFormValues, world: World): UpdateWorldInput {
	const patch: UpdateWorldInput = {};

	const name = values.name.trim();
	if (name !== world.name) patch.name = name;

	const description = values.description.trim() || null;
	if (description !== (world.description ?? null)) patch.description = description;

	const genre = values.genre.trim() || null;
	if (genre !== (world.genre ?? null)) patch.genre = genre;

	const currentColorMode = world.theme?.colorMode || undefined;
	const currentAccentColor = world.theme?.accentColor || undefined;
	const nextColorMode = values.colorMode || currentColorMode;
	// The merge-patch contract cannot remove an accent color, so leaving the
	// field blank keeps the existing accent instead of sending a no-op patch.
	const nextAccentColor = values.accentColor.trim() || currentAccentColor;
	if (nextColorMode !== currentColorMode || nextAccentColor !== currentAccentColor) {
		const theme: WorldTheme = {};
		if (nextColorMode) theme.colorMode = nextColorMode;
		if (nextAccentColor) theme.accentColor = nextAccentColor;
		patch.theme = theme;
	}

	return patch;
}

export function mapWorldFieldErrors(fieldErrors: FieldError[]): {
	mapped: Record<string, string>;
	unmapped: string[];
} {
	const mapped: Record<string, string> = {};
	const unmapped: string[] = [];
	for (const item of fieldErrors) {
		let field = item.field;
		if (field === 'theme.accentColor' || field === 'accentColor') field = 'accentColor';
		else if (field === 'theme.colorMode' || field === 'colorMode') field = 'colorMode';
		else if (field === 'theme') field = 'theme';

		if (WORLD_FORM_RENDERED_FIELDS.includes(field)) {
			if (!mapped[field]) mapped[field] = item.message;
		} else {
			unmapped.push(`${field}: ${item.message}`);
		}
	}
	return { mapped, unmapped };
}

export function formatWorldTimestamp(value: string | null | undefined): string {
	if (!value) return '—';
	const parsed = new Date(value);
	if (Number.isNaN(parsed.getTime())) return value;
	return `${parsed.toISOString().replace('T', ' ').slice(0, 19)} UTC`;
}

export function colorModeLabel(mode: WorldColorMode | '' | undefined): string {
	if (mode === 'light') return 'Light';
	if (mode === 'dark') return 'Dark';
	if (mode === 'system') return 'System';
	return 'Default';
}
