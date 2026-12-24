import type { WorldPreferences } from '#lib/api/worlds.ts';

export const WORLDS_CHANGED_EVENT = 'rossete:worlds-changed';
export const WORLD_PREFERENCES_CHANGED_EVENT = 'rossete:world-preferences-changed';

export interface WorldPreferencesChangedDetail {
	worldId: string;
	preferences: WorldPreferences;
}

export function dispatchWorldsChanged(): void {
	if (typeof window === 'undefined') return;
	window.dispatchEvent(new CustomEvent(WORLDS_CHANGED_EVENT));
}

export function dispatchWorldPreferencesChanged(detail: WorldPreferencesChangedDetail): void {
	if (typeof window === 'undefined') return;
	window.dispatchEvent(new CustomEvent<WorldPreferencesChangedDetail>(WORLD_PREFERENCES_CHANGED_EVENT, { detail }));
}
