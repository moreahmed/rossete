import { CardApiError, getCard } from '#lib/api/cards.ts';
import type { CanvasScene } from '#lib/api/canvases.ts';

export interface ResolvedCanvasCardReferences {
	names: Record<string, string>;
	unavailableCount: number;
	lookupErrorCount: number;
}

export async function resolveCanvasCardReferences(
	worldId: string,
	scene: CanvasScene
): Promise<ResolvedCanvasCardReferences> {
	const cardIdOf = (element: CanvasScene['elements'][number]): string | null => {
		const payload = element.card;
		if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return null;
		const cardId = (payload as Record<string, unknown>).cardId;
		return typeof cardId === 'string' && cardId.length > 0 ? cardId : null;
	};
	const cardIds = [
		...new Set(
			scene.elements
				.filter((element) => element.type === 'card')
				.map(cardIdOf)
				.filter((cardId): cardId is string => cardId !== null)
		)
	];
	const names: Record<string, string> = {};
	let unavailableCount = 0;
	let lookupErrorCount = 0;

	for (let offset = 0; offset < cardIds.length; offset += 8) {
		await Promise.all(
			cardIds.slice(offset, offset + 8).map(async (cardId) => {
				try {
					const result = await getCard(worldId, cardId);
					if (
						result.card.worldId === worldId &&
						result.card.id === cardId &&
						result.card.status === 'active'
					) {
						names[cardId] = result.card.name;
					} else {
						unavailableCount += 1;
					}
				} catch (error) {
					if (error instanceof CardApiError && [403, 404].includes(error.status)) {
						unavailableCount += 1;
					} else {
						lookupErrorCount += 1;
					}
				}
			})
		);
	}

	return { names, unavailableCount, lookupErrorCount };
}
