<script lang="ts">
	import type { MediaAsset } from '#lib/api/media.ts';
	import { onMount } from 'svelte';
	import { listCards, getCard, type Card } from '#lib/api/cards.ts';
	import { cardErrorText } from '#lib/cards/errors.ts';
	import type { EntryInput, Timeline, TimelineDate } from '#lib/api/timelines.ts';
	import TimelineDateEditor from './TimelineDateEditor.svelte';
	import MediaPicker from '#lib/components/media/MediaPicker.svelte';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	let {
		worldId,
		timeline,
		value,
		errors = {},
		disabled = false,
		onchange
	}: {
		worldId: string;
		timeline: Timeline;
		value: EntryInput;
		errors?: Record<string, string>;
		disabled?: boolean;
		onchange: (input: EntryInput) => void;
	} = $props();
	const uid = $props.id();
	let picker = $state(false);
	let search = $state('');
	let options = $state.raw<Card[]>([]);
	let selected = $state<Record<string, string>>({});
	let next = $state<string | null>(null);
	let searching = $state(false);
	let searchError = $state('');
	let seq = 0;
	let alive = true;
	function dateErrors(field: string) {
		return Object.entries(errors)
			.filter(([key]) => key === field || key.startsWith(`${field}.`))
			.map(([, message]) => message)
			.join(' ');
	}
	function setDate(field: string, date: TimelineDate) {
		onchange({ ...value, [field]: date });
	}
	async function find(more = false) {
		const request = ++seq;
		searching = true;
		searchError = '';
		try {
			const result = await listCards(worldId, {
				query: search,
				cursor: more ? (next ?? undefined) : undefined,
				limit: 25
			});
			if (!alive || request !== seq) return;
			options = more
				? [
						...options.filter((card) => !result.page.items.some((item) => item.id === card.id)),
						...result.page.items
					]
				: result.page.items;
			next = result.page.nextCursor;
		} catch (error) {
			if (alive && request === seq) {
				options = [];
				searchError = cardErrorText(error);
			}
		} finally {
			if (alive && request === seq) searching = false;
		}
	}
	onMount(() => {
		for (const id of value.cardIds)
			void getCard(worldId, id).then(
				(result) => {
					if (alive)
						selected[id] = result.card.status === 'active' ? result.card.name : 'Unavailable Card';
				},
				() => {
					if (alive) selected[id] = 'Unavailable Card';
				}
			);
		void find();
		return () => {
			alive = false;
			seq++;
		};
	});
</script>

{#snippet error(field: string)}
	{#if errors[field]}<p id={`${uid}-${field}-error`} role="alert" class="text-xs text-danger">
			{errors[field]}
		</p>{/if}
{/snippet}
<fieldset class="space-y-3" {disabled}>
	<legend class="sr-only">{value.kind === 'age' ? 'Age' : 'Event'} details</legend>
	<label class="block space-y-1 text-sm">
		Name
		<input
			class="rs-control w-full px-3 py-2"
			maxlength="200"
			value={value.name}
			aria-invalid={!!errors.name}
			aria-describedby={errors.name ? `${uid}-name-error` : undefined}
			oninput={(event) => onchange({ ...value, name: event.currentTarget.value })}
		/>
	</label>{@render error('name')}
	<label class="block space-y-1 text-sm">
		Description
		<textarea
			class="rs-control w-full px-3 py-2"
			rows="3"
			maxlength="10000"
			value={value.description ?? ''}
			oninput={(event) => onchange({ ...value, description: event.currentTarget.value || null })}
		></textarea>
	</label>{@render error('description')}
	{#if value.kind === 'event'}
		<TimelineDateEditor
			label="Event date"
			value={value.date}
			calendar={timeline.calendar}
			eras={timeline.eras}
			timeMode={timeline.timeMode}
			{disabled}
			error={dateErrors('date')}
			onchange={(date: TimelineDate) => setDate('date', date)}
		/>
	{:else}
		<TimelineDateEditor
			label="Age starts"
			value={value.startDate}
			calendar={timeline.calendar}
			eras={timeline.eras}
			timeMode={timeline.timeMode}
			{disabled}
			error={dateErrors('startDate')}
			onchange={(date: TimelineDate) => setDate('startDate', date)}
		/>
		<TimelineDateEditor
			label="Age ends"
			value={value.endDate}
			calendar={timeline.calendar}
			eras={timeline.eras}
			timeMode={timeline.timeMode}
			{disabled}
			error={dateErrors('endDate')}
			onchange={(date: TimelineDate) => setDate('endDate', date)}
		/>
	{/if}
	<div class="grid gap-3 sm:grid-cols-3">
		<label class="space-y-1 text-xs">
			Color (optional)
			<input
				class="rs-control w-full px-3 py-2 text-sm"
				placeholder="#83c9a6"
				maxlength="7"
				value={value.color ?? ''}
				oninput={(event) => onchange({ ...value, color: event.currentTarget.value || null })}
			/>{@render error('color')}
		</label>
		<label class="space-y-1 text-xs">
			Icon
			<select
				class="rs-control w-full px-3 py-2 text-sm"
				value={value.icon ?? ''}
				onchange={(event) => onchange({ ...value, icon: event.currentTarget.value || null })}
			>
				<option value="">None</option><option value="flag">Flag</option><option value="star">
					Star
				</option><option value="crown">Crown</option><option value="scroll">Scroll</option>
				{#if value.icon && !['flag', 'star', 'crown', 'scroll'].includes(value.icon)}<option
						value={value.icon}
					>
						Current icon
					</option>{/if}
			</select>{@render error('icon')}
		</label>
		<label class="space-y-1 text-xs">
			Order for matching dates
			<input
				class="rs-control w-full px-3 py-2 text-sm"
				type="number"
				min="0"
				value={value.displayOrder}
				oninput={(event) => onchange({ ...value, displayOrder: event.currentTarget.valueAsNumber })}
			/>{@render error('displayOrder')}
		</label>
	</div>
	<div class="space-y-2">
		<p class="text-xs font-medium">Image</p>
		{#if value.imageMediaId}<MediaImage
				{worldId}
				mediaId={value.imageMediaId}
				alt="Entry illustration"
				imgClass="max-h-36 rounded-md"
				retryable
			/>{/if}
		<button type="button" class="rs-control px-3 py-2 text-xs" onclick={() => (picker = true)}>
			{value.imageMediaId ? 'Change image' : 'Choose image'}
		</button>
		{#if value.imageMediaId}<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				onclick={() => onchange({ ...value, imageMediaId: null })}
			>
				Clear image
			</button>{/if}
		{@render error('imageMediaId')}
	</div>
	<div class="space-y-2">
		<p class="text-xs font-medium">Linked Cards · current World</p>
		{#each value.cardIds as id (id)}
			<div class="flex items-center justify-between gap-2 text-sm">
				<span>
					{selected[id] ?? options.find((card) => card.id === id)?.name ?? 'Resolving Card…'}
				</span><button
					type="button"
					class="rs-control px-2 py-1 text-xs"
					aria-label={`Unlink ${selected[id] ?? 'Card'}`}
					onclick={() =>
						onchange({ ...value, cardIds: value.cardIds.filter((cardId) => cardId !== id) })}
				>
					Unlink
				</button>
			</div>
		{/each}
		<div class="flex gap-2">
			<label class="grow text-xs">
				Search Cards<input class="rs-control mt-1 w-full px-3 py-2 text-sm" bind:value={search} />
			</label><button
				type="button"
				class="rs-control self-end px-3 py-2 text-sm"
				disabled={disabled || searching}
				onclick={() => void find()}
			>
				Search
			</button>
		</div>
		{#if searchError}<p role="alert" class="text-xs text-danger">{searchError}</p>{/if}
		{#if searching}<p role="status" class="text-xs text-muted-foreground">Searching Cards…</p>{/if}
		<ul class="max-h-40 space-y-1 overflow-y-auto">
			{#each options.filter((card) => !value.cardIds.includes(card.id)) as card (card.id)}<li>
					<button
						type="button"
						class="rs-control w-full px-3 py-2 text-left text-xs"
						disabled={disabled || value.cardIds.length >= 100}
						onclick={() => {
							selected[card.id] = card.name;
							onchange({ ...value, cardIds: [...value.cardIds, card.id] });
						}}
					>
						Link {card.name}
					</button>
				</li>{/each}
		</ul>
		{#if !searching && !searchError && options.length === 0}<p
				class="text-xs text-muted-foreground"
			>
				No readable Cards match.
			</p>{/if}
		{#if next}<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				disabled={disabled || searching}
				onclick={() => void find(true)}
			>
				More Cards
			</button>{/if}
		{@render error('cardIds')}
	</div>
</fieldset>
<MediaPicker
	{worldId}
	open={picker}
	idPrefix={`${uid}-media`}
	selectedId={value.imageMediaId}
	allowUpload={false}
	{disabled}
	onclose={() => (picker = false)}
	onselect={(asset: MediaAsset) => {
		onchange({ ...value, imageMediaId: asset.id });
		picker = false;
	}}
/>
