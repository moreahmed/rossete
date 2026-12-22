export const WORLDS_CHANGED_EVENT = 'rossete:worlds-changed';

export function dispatchWorldsChanged(): void {
	if (typeof window === 'undefined') return;
	window.dispatchEvent(new CustomEvent(WORLDS_CHANGED_EVENT));
}
