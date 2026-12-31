const MAX_ENTRIES = 100;

interface CachedRead<T> {
	value: T;
	cached: boolean;
}

// Keep the last successful reads in this tab, scoped to the authenticated account and World.
const reads = new Map<string, { worldId: string; value: unknown }>();
let revision = 0;
const restrictedWorlds = new Set<string>();
const unavailableCards = new Set<string>();
const deletedCards = new Set<string>();
const listeners = new Set<() => void>();

export function markCardDeleted(worldId: string, cardId: string) {
	deletedCards.add(JSON.stringify([worldId, cardId]));
	listeners.forEach((listener) => listener());
}

export function subscribeCardReads(listener: () => void) {
	listeners.add(listener);
	return () => {
		listeners.delete(listener);
	};
}

export function cachedMention(
	accountId: string | undefined,
	worldId: string,
	cardId: string,
	snapshot: string
): { label: string; state: 'available' | 'fallback' | 'unavailable' | 'deleted' } {
	if (
		restrictedWorlds.has(JSON.stringify([accountId, worldId])) ||
		unavailableCards.has(JSON.stringify([accountId, worldId, cardId]))
	)
		return { label: 'Unavailable Card', state: 'unavailable' };
	if (deletedCards.has(JSON.stringify([worldId, cardId])))
		return { label: snapshot, state: 'deleted' };
	if (accountId) {
		for (const [key, entry] of Array.from(reads).reverse()) {
			const scope = JSON.parse(key) as unknown[];
			if (scope[0] !== accountId || entry.worldId !== worldId) continue;
			const value = entry.value as {
				card?: { id: string; name: string; status: string };
				page?: { items: { id: string; name: string; status: string }[] };
			};
			const card =
				value.card?.id === cardId
					? value.card
					: value.page?.items.find((card) => card.id === cardId);
			if (card)
				return card.status === 'deleted'
					? { label: snapshot, state: 'deleted' }
					: { label: card.name, state: 'available' };
		}
	}
	return { label: snapshot, state: 'fallback' };
}

export function invalidateCardReads(worldId: string, restricted = false, accountId?: string) {
	revision += 1;
	if (restricted) restrictedWorlds.add(JSON.stringify([accountId, worldId]));
	for (const [key, entry] of reads) {
		if (entry.worldId === worldId) reads.delete(key);
	}
	listeners.forEach((listener) => listener());
}

export async function readCardResource<T>(
	accountId: string | undefined,
	worldId: string,
	resource: unknown[],
	load: () => Promise<T>
): Promise<CachedRead<T>> {
	const key = JSON.stringify([accountId, worldId, ...resource]);
	const readRevision = revision;
	try {
		const value = await load();
		if (accountId && readRevision === revision) {
			if (resource[0] === 'card' || resource[0] === 'cards') {
				restrictedWorlds.delete(JSON.stringify([accountId, worldId]));
				const result = value as {
					card?: { id: string; status?: string };
					page?: { items: { id: string; status?: string }[] };
				};
				for (const card of result.card ? [result.card] : (result.page?.items ?? [])) {
					unavailableCards.delete(JSON.stringify([accountId, worldId, card.id]));
					if (card.status === 'active') deletedCards.delete(JSON.stringify([worldId, card.id]));
				}
			}
			reads.delete(key);
			reads.set(key, { worldId, value });
			const oldest = reads.keys().next();
			if (reads.size > MAX_ENTRIES && !oldest.done) reads.delete(oldest.value);
			listeners.forEach((listener) => listener());
		}
		return { value, cached: false };
	} catch (error) {
		if (error && typeof error === 'object' && 'status' in error) {
			if (error.status === 401 || error.status === 403)
				invalidateCardReads(worldId, true, accountId);
			if (error.status === 404) {
				reads.delete(key);
				if (resource[0] === 'card')
					unavailableCards.add(JSON.stringify([accountId, worldId, resource[1]]));
				listeners.forEach((listener) => listener());
			}
			const entry = reads.get(key);
			if (error.status === 0 && accountId && entry) {
				return { value: entry.value as T, cached: true };
			}
		}
		throw error;
	}
}
