<script lang="ts">
	import { resolve } from '$app/paths';
	import { CardApiError, getCard } from '#lib/api/cards.ts';
	let { worldId, ids }: { worldId: string; ids: string[] } = $props();
	let cards = $derived(
		Promise.all(
			ids.map(async (id) => {
				try {
					const result = await getCard(worldId, id);
					return { card: result.card.status === 'active' ? result.card : null, failed: false };
				} catch (error) {
					return {
						card: null,
						failed: !(error instanceof CardApiError && [403, 404].includes(error.status))
					};
				}
			})
		)
	);
</script>

{#await cards}<p class="text-xs text-muted-foreground">Resolving linked Cards…</p>
{:then values}
	{#if values.some((value) => value.failed)}<p role="alert" class="text-xs text-danger">
			Some linked Cards could not be loaded. Reload history to retry.
		</p>{/if}
	<div class="flex flex-wrap gap-2">
		{#each values.map((value) => value.card).filter((card) => card !== null) as card (card.id)}<a
				class="text-xs text-primary underline underline-offset-2"
				href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: card.id })}
			>
				{card.name}
			</a>{/each}
	</div>
{/await}
