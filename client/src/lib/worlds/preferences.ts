import type {
	AppearancePreferences,
	FieldError,
	UpdateAiPreferencesInput,
	UpdateAppearancePreferencesInput,
	UpdateWorldPreferencesInput,
	WorldColorMode,
	WorldPreferences
} from '#lib/api/worlds.ts';

export interface PreferencesFormValues {
	assistantEnabled: boolean;
	entityDetectionEnabled: boolean;
	autoLinkingEnabled: boolean;
	colorMode: WorldColorMode;
	accentColor: string;
}

export const PREFERENCES_FORM_RENDERED_FIELDS = [
	'assistantEnabled',
	'entityDetectionEnabled',
	'autoLinkingEnabled',
	'colorMode',
	'accentColor',
	'ai',
	'appearance'
];

export const ACCENT_COLOR_PATTERN = /^#[0-9A-Fa-f]{6}$/;

export const DEFAULT_PREFERENCES_APPEARANCE: AppearancePreferences = {
	colorMode: 'system',
	accentColor: null
};

export function defaultPreferencesForm(): PreferencesFormValues {
	return {
		assistantEnabled: true,
		entityDetectionEnabled: true,
		autoLinkingEnabled: true,
		colorMode: 'system',
		accentColor: ''
	};
}

export function preferencesToForm(
	preferences: WorldPreferences | null | undefined
): PreferencesFormValues {
	if (!preferences) return defaultPreferencesForm();
	const colorMode = preferences.appearance?.colorMode;
	return {
		assistantEnabled: preferences.ai?.assistantEnabled ?? true,
		entityDetectionEnabled: preferences.ai?.entityDetectionEnabled ?? true,
		autoLinkingEnabled: preferences.ai?.autoLinkingEnabled ?? true,
		colorMode:
			colorMode === 'light' || colorMode === 'dark' || colorMode === 'system' ? colorMode : 'system',
		accentColor: preferences.appearance?.accentColor ?? ''
	};
}

export function validatePreferencesForm(values: PreferencesFormValues): Record<string, string> {
	const errors: Record<string, string> = {};
	if (values.colorMode !== 'light' && values.colorMode !== 'dark' && values.colorMode !== 'system') {
		errors.colorMode = 'Choose light, dark, or system appearance.';
	}
	const accentColor = values.accentColor.trim();
	if (accentColor && !ACCENT_COLOR_PATTERN.test(accentColor)) {
		errors.accentColor = 'Use a six-digit hex color such as #4A88A0.';
	}
	return errors;
}

export function formToAppearancePreferences(values: PreferencesFormValues): AppearancePreferences {
	const accentColor = values.accentColor.trim();
	return {
		colorMode: values.colorMode,
		accentColor: accentColor || null
	};
}

export function isPreferencesDirty(
	values: PreferencesFormValues,
	current: WorldPreferences | null | undefined
): boolean {
	if (!current) return false;
	if (
		values.assistantEnabled !== current.ai.assistantEnabled ||
		values.entityDetectionEnabled !== current.ai.entityDetectionEnabled ||
		values.autoLinkingEnabled !== current.ai.autoLinkingEnabled ||
		values.colorMode !== current.appearance.colorMode
	) {
		return true;
	}
	const accentColor = values.accentColor.trim() || null;
	return accentColor !== (current.appearance.accentColor ?? null);
}

export function buildPreferencesPatch(
	values: PreferencesFormValues,
	current: WorldPreferences
): UpdateWorldPreferencesInput {
	const patch: UpdateWorldPreferencesInput = {};

	const ai: UpdateAiPreferencesInput = {};
	if (values.assistantEnabled !== current.ai.assistantEnabled) {
		ai.assistantEnabled = values.assistantEnabled;
	}
	if (values.entityDetectionEnabled !== current.ai.entityDetectionEnabled) {
		ai.entityDetectionEnabled = values.entityDetectionEnabled;
	}
	if (values.autoLinkingEnabled !== current.ai.autoLinkingEnabled) {
		ai.autoLinkingEnabled = values.autoLinkingEnabled;
	}
	if (Object.keys(ai).length > 0) patch.ai = ai;

	const appearance: UpdateAppearancePreferencesInput = {};
	if (values.colorMode !== current.appearance.colorMode) {
		appearance.colorMode = values.colorMode;
	}
	const accentColor = values.accentColor.trim() || null;
	if (accentColor !== (current.appearance.accentColor ?? null)) {
		appearance.accentColor = accentColor;
	}
	if (Object.keys(appearance).length > 0) patch.appearance = appearance;

	return patch;
}

export function preferencesDraftSnapshot(values: PreferencesFormValues): {
	ai: {
		assistantEnabled: boolean;
		entityDetectionEnabled: boolean;
		autoLinkingEnabled: boolean;
	};
	appearance: AppearancePreferences;
} {
	return {
		ai: {
			assistantEnabled: values.assistantEnabled,
			entityDetectionEnabled: values.entityDetectionEnabled,
			autoLinkingEnabled: values.autoLinkingEnabled
		},
		appearance: formToAppearancePreferences(values)
	};
}

const PREFERENCE_FIELD_ALIASES: Record<string, string> = {
	'ai.assistantEnabled': 'assistantEnabled',
	assistantEnabled: 'assistantEnabled',
	'ai.entityDetectionEnabled': 'entityDetectionEnabled',
	entityDetectionEnabled: 'entityDetectionEnabled',
	'ai.autoLinkingEnabled': 'autoLinkingEnabled',
	autoLinkingEnabled: 'autoLinkingEnabled',
	'appearance.colorMode': 'colorMode',
	colorMode: 'colorMode',
	'appearance.accentColor': 'accentColor',
	accentColor: 'accentColor',
	ai: 'ai',
	appearance: 'appearance'
};

export function mapPreferenceFieldErrors(fieldErrors: FieldError[]): {
	mapped: Record<string, string>;
	unmapped: string[];
} {
	const mapped: Record<string, string> = {};
	const unmapped: string[] = [];
	for (const item of fieldErrors) {
		const mappedField = PREFERENCE_FIELD_ALIASES[item.field] ?? item.field;
		if (PREFERENCES_FORM_RENDERED_FIELDS.includes(mappedField)) {
			if (!mapped[mappedField]) mapped[mappedField] = item.message;
		} else {
			unmapped.push(`${item.field}: ${item.message}`);
		}
	}
	return { mapped, unmapped };
}
