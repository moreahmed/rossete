import type { CardType } from '#lib/api/cards.ts';

export function cardTypeLabel(type: CardType): string {
	const source = type.scope === 'system' ? ' (System)' : type.systemKey ? ' (World)' : '';
	return `${type.name}${source}${type.status === 'archived' ? ' (archived)' : ''}`;
}

export function isUuid(value: string): boolean {
	return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value.trim());
}

export function stableStringify(value: unknown): string {
	return JSON.stringify(sortValue(value));
}

function sortValue(value: unknown): unknown {
	if (Array.isArray(value)) {
		return value.map((item) => sortValue(item));
	}
	if (value && typeof value === 'object') {
		const record = value as Record<string, unknown>;
		const sorted: Record<string, unknown> = {};
		for (const key of Object.keys(record).sort()) {
			const entry = record[key];
			if (entry !== undefined) sorted[key] = sortValue(entry);
		}
		return sorted;
	}
	return value;
}

export function formatCardTimestamp(value: string | null | undefined): string {
	if (!value) return '—';
	const parsed = new Date(value);
	if (Number.isNaN(parsed.getTime())) return value;
	return `${parsed.toISOString().replace('T', ' ').slice(0, 19)} UTC`;
}

export function cloneDataRecord(
	data: Record<string, unknown> | null | undefined
): Record<string, unknown> {
	if (!data) return {};
	try {
		const cloned = JSON.parse(JSON.stringify(data)) as unknown;
		if (cloned && typeof cloned === 'object' && !Array.isArray(cloned)) {
			return cloned as Record<string, unknown>;
		}
	} catch {
		// Fall back to a shallow copy when data is not JSON serializable.
	}
	return { ...data };
}
