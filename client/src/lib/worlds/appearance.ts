import type { AppearancePreferences, WorldColorMode } from '#lib/api/worlds.ts';

const ACCENT_PATTERN = /^#[0-9A-Fa-f]{6}$/;

const ACCENT_PROPERTIES = [
	'--rs-primary',
	'--rs-primary-hover',
	'--rs-primary-foreground',
	'--rs-primary-soft',
	'--rs-focus',
	'--rs-info'
];

let systemMediaQuery: MediaQueryList | null = null;
let systemMediaListener: ((event: MediaQueryListEvent) => void) | null = null;

export function normalizeColorMode(value: unknown): WorldColorMode | null {
	return value === 'light' || value === 'dark' || value === 'system' ? value : null;
}

export function normalizeAccentColor(value: unknown): string | null {
	if (typeof value !== 'string') return null;
	const trimmed = value.trim();
	return ACCENT_PATTERN.test(trimmed) ? trimmed.toUpperCase() : null;
}

function hexToRgb(hex: string): [number, number, number] {
	const normalized = hex.replace('#', '');
	return [
		parseInt(normalized.slice(0, 2), 16),
		parseInt(normalized.slice(2, 4), 16),
		parseInt(normalized.slice(4, 6), 16)
	];
}

function rgbToHex(rgb: [number, number, number]): string {
	return `#${rgb
		.map((channel) => Math.max(0, Math.min(255, Math.round(channel))).toString(16).padStart(2, '0'))
		.join('')}`;
}

function mixHex(hex: string, target: [number, number, number], weight: number): string {
	const [r, g, b] = hexToRgb(hex);
	return rgbToHex([
		r + (target[0] - r) * weight,
		g + (target[1] - g) * weight,
		b + (target[2] - b) * weight
	]);
}

function relativeLuminance(hex: string): number {
	const channels = hexToRgb(hex).map((channel) => {
		const value = channel / 255;
		return value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
}

function resolveAccentTokens(
	accent: string,
	resolvedTheme: 'light' | 'dark'
): { foreground: string; hover: string; soft: string } {
	// Luminance crossover where #111c26 and #ffffff achieve equal WCAG contrast.
	const foreground = relativeLuminance(accent) > 0.204 ? '#111c26' : '#ffffff';
	const hover =
		resolvedTheme === 'light'
			? mixHex(accent, [0, 0, 0], 0.16)
			: mixHex(accent, [255, 255, 255], 0.18);
	const [r, g, b] = hexToRgb(accent);
	return { foreground, hover, soft: `rgba(${r}, ${g}, ${b}, 0.16)` };
}

function accentVariables(accent: string | null, resolvedTheme: 'light' | 'dark'): string[] {
	if (!accent) return [];
	const tokens = resolveAccentTokens(accent, resolvedTheme);
	return [
		`--rs-primary: ${accent}`,
		`--rs-primary-hover: ${tokens.hover}`,
		`--rs-primary-foreground: ${tokens.foreground}`,
		`--rs-primary-soft: ${tokens.soft}`,
		`--rs-focus: ${accent}`,
		`--rs-info: ${accent}`
	];
}

function stopSystemListener() {
	if (systemMediaQuery && systemMediaListener) {
		systemMediaQuery.removeEventListener('change', systemMediaListener);
	}
	systemMediaQuery = null;
	systemMediaListener = null;
}

function applyResolvedAppearance(
	root: HTMLElement,
	resolvedTheme: 'light' | 'dark',
	accent: string | null
) {
	root.dataset.theme = resolvedTheme;
	for (const property of ACCENT_PROPERTIES) {
		root.style.removeProperty(property);
	}
	if (!accent) return;
	for (const declaration of accentVariables(accent, resolvedTheme)) {
		const separator = declaration.indexOf(':');
		root.style.setProperty(
			declaration.slice(0, separator).trim(),
			declaration.slice(separator + 1).trim()
		);
	}
}

/**
 * Apply a saved World appearance to the active shell. Unsupported or malformed
 * values fall back to the neutral product theme instead of persisting or
 * injecting arbitrary CSS.
 */
export function applyShellAppearance(
	appearance: AppearancePreferences | null | undefined
): void {
	if (typeof document === 'undefined') return;
	const root = document.documentElement;
	stopSystemListener();

	const colorMode = normalizeColorMode(appearance?.colorMode);
	if (!colorMode) {
		clearShellAppearance();
		return;
	}
	const accent = normalizeAccentColor(appearance?.accentColor);

	if (colorMode === 'system') {
		const media =
			typeof window !== 'undefined' && typeof window.matchMedia === 'function'
				? window.matchMedia('(prefers-color-scheme: light)')
				: null;
		const resolve = () => (media?.matches ? 'light' : 'dark');
		applyResolvedAppearance(root, resolve(), accent);
		if (media) {
			const listener = () => {
				applyResolvedAppearance(root, resolve(), accent);
			};
			media.addEventListener('change', listener);
			systemMediaQuery = media;
			systemMediaListener = listener;
		}
		return;
	}

	applyResolvedAppearance(root, colorMode, accent);
}

export function clearShellAppearance(): void {
	if (typeof document === 'undefined') return;
	stopSystemListener();
	const root = document.documentElement;
	root.removeAttribute('data-theme');
	for (const property of ACCENT_PROPERTIES) {
		root.style.removeProperty(property);
	}
}

function resolveSystemTheme(): 'light' | 'dark' {
	return typeof window !== 'undefined' &&
		typeof window.matchMedia === 'function' &&
		window.matchMedia('(prefers-color-scheme: light)').matches
		? 'light'
		: 'dark';
}

/** Inline CSS custom properties for the scoped settings preview. */
export function appearancePreviewStyle(appearance: AppearancePreferences | null | undefined): string {
	const colorMode = normalizeColorMode(appearance?.colorMode) ?? 'system';
	const accent = normalizeAccentColor(appearance?.accentColor);
	if (!accent) return '';
	const resolvedTheme = colorMode === 'system' ? resolveSystemTheme() : colorMode;
	const tokens = resolveAccentTokens(accent, resolvedTheme);
	return [
		`--pv-accent: ${accent}`,
		`--pv-accent-hover: ${tokens.hover}`,
		`--pv-accent-foreground: ${tokens.foreground}`,
		`--pv-accent-soft: ${tokens.soft}`
	].join('; ');
}
