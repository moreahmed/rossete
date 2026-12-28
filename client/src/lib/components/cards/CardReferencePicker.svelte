<script lang="ts">
	import { CardApiError, getCard, type Card } from '#lib/api/cards.ts';
	import type { CardReferenceInfo } from '#lib/cards/form.ts';

	interface Props {
		id: string;
		worldId: string;
		value: string;
		options: Card[];
		loading: boolean;
		loadError: string | null;
		onRetry: () => void;
		onChange: (value: string) => void;
		disabled?: boolean;
		hintId: string;
		errorId?: string;
	}

	let {
		id,
		worldId,
		value,
		options,
		loading,
		loadError,
		onRetry,
		onChange,
		disabled = false,
		hintId,
		errorId
	}: Props = $props();

	let listed = $derived(value ? (options.find((card) => card.id === value) ?? null) : null);
	let statusId = $derived(id + '-reference-status');

	// Resolve only the selected Card. Visible list matches render synchronously;
	// older or out-of-page references are fetched by ID without exposing names
	// for missing, deleted, or permission-restricted targets.
	let currentResolution = $derived.by((): CardReferenceInfo | null | Promise<CardReferenceInfo> => {
		const currentValue = value;
		if (!currentValue) return null;
		const listedCard = options.find((card) => card.id === currentValue);
		if (listedCard) return { status: 'available', name: listedCard.name };
		const currentWorldId = worldId;
		if (!currentWorldId) return { status: 'unavailable' };
		return getCard(currentWorldId, currentValue).then(
			(result): CardReferenceInfo =>
				result.card.status === 'deleted'
					? { status: 'deleted' }
					: { status: 'available', name: result.card.name },
			(error: unknown): CardReferenceInfo =>
				error instanceof CardApiError && error.status === 403
					? { status: 'forbidden' }
					: { status: 'unavailable' }
		);
	});

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((entry): entry is string => Boolean(entry));
		return present.length > 0 ? present.join(' ') : undefined;
	}
</script>

<div>
	{#snippet referenceControl(info: CardReferenceInfo | null, resolving: boolean)}
		<select
			{id}
			class="rs-control mt-1 w-full px-3 py-2 text-sm"
			{disabled}
			{value}
			onchange={(event) => onChange(event.currentTarget.value)}
			aria-invalid={errorId ? 'true' : undefined}
			aria-describedby={describedBy(hintId, value && statusId, errorId)}
		>
			<option value="">
				{loading && options.length === 0 && !value ? 'Loading visible Cards…' : 'Not set'}
			</option>
			{#if value && !listed}
				<option {value} disabled>
					{#if info?.status === 'available'}
						{info.name}
					{:else if info?.status === 'deleted'}
						Unavailable Card reference (deleted)
					{:else if info?.status === 'forbidden'}
						Unavailable Card reference (permission restricted)
					{:else if info?.status === 'unavailable'}
						Unavailable Card reference
					{:else}
						Checking current Card reference…
					{/if}
				</option>
			{/if}
			{#each options as card (card.id)}
				<option value={card.id}>{card.name}</option>
			{/each}
		</select>

		{#if value}
			<p id={statusId} class="mt-1 text-xs text-muted-foreground">
				{#if info?.status === 'available'}
					Selected Card: {info.name}
				{:else if resolving && !info}
					Resolving the current Card reference…
				{:else if info?.status === 'deleted'}
					Current reference points to a deleted Card. Choose another Card or Not set.
				{:else if info?.status === 'forbidden'}
					Current reference is unavailable (permission restricted). Choose another Card or Not set.
				{:else}
					Current reference could not be resolved. It is kept until you choose another Card or Not
					set.
				{/if}
			</p>
		{/if}
	{/snippet}

	{#await currentResolution}
		{@render referenceControl(null, true)}
	{:then info}
		{@render referenceControl(info, false)}
	{:catch}
		{@render referenceControl({ status: 'unavailable' }, false)}
	{/await}

	{#if loadError}
		<div role="alert" class="mt-1 flex flex-wrap items-center gap-2 text-xs text-danger">
			<span>Unable to load visible same-World Cards. {loadError}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
				disabled={disabled || loading}
				onclick={onRetry}
			>
				Retry Card list
			</button>
		</div>
	{:else if loading}
		<p role="status" class="mt-1 text-xs text-subtle">Loading visible same-World Cards…</p>
	{:else if options.length === 0 && !value}
		<p class="mt-1 text-xs text-subtle">
			No visible same-World Cards are available to reference yet.
		</p>
	{/if}
</div>
