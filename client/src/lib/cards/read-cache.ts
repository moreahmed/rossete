const MAX_ENTRIES = 100;

interface CachedRead<T> {
	value: T;
	cached: boolean;
}

// Keep the last successful reads in this tab, scoped to the authenticated account and World.
const reads = new Map<string, { worldId: string; value: unknown }>();
let revision = 0;

export function invalidateCardReads(worldId: string) {
	revision += 1;
	for (const [key, entry] of reads) {
		if (entry.worldId === worldId) reads.delete(key);
	}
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
			reads.delete(key);
			reads.set(key, { worldId, value });
			const oldest = reads.keys().next();
			if (reads.size > MAX_ENTRIES && !oldest.done) reads.delete(oldest.value);
		}
		return { value, cached: false };
	} catch (error) {
		if (error && typeof error === 'object' && 'status' in error) {
			if (error.status === 401 || error.status === 403) invalidateCardReads(worldId);
			if (error.status === 404) reads.delete(key);
			const entry = reads.get(key);
			if (error.status === 0 && accountId && entry) {
				return { value: entry.value as T, cached: true };
			}
		}
		throw error;
	}
}
