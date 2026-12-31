<script lang="ts">
	import { onMount } from 'svelte';
	import { SvelteURL } from 'svelte/reactivity';
	import { replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { getWorld } from '#lib/api/worlds.ts';
	import { listCardTypes, type CardType } from '#lib/api/cards.ts';
	import {
		SearchApiError,
		searchWorldContent,
		type SearchKind,
		type SearchPage,
		type SearchResult
	} from '#lib/api/search.ts';

	let { worldId }: { worldId: string } = $props();
	let worldName = $state('Current World');
	let query = $state('');
	let kind = $state<SearchKind | ''>('');
	let cardTypeId = $state('');
	let types = $state.raw<CardType[]>([]);
	let typesError = $state('');
	let contextError = $state('');
	let result = $state.raw<SearchPage | null>(null);
	let loading = $state(false);
	let fieldErrors = $state<Record<string, string[]>>({});
	let errorMessage = $state('');
	let input: HTMLInputElement;
	let timer: ReturnType<typeof setTimeout> | undefined;
	let controller: AbortController | undefined;
	let sequence = 0;
	let generalErrors = $derived(
		Object.entries(fieldErrors)
			.filter(([key]) => !['q', 'kind', 'cardTypeId'].includes(key))
			.flatMap(([, messages]) => messages)
	);

	function cancel() {
		clearTimeout(timer);
		controller?.abort();
		sequence++;
		loading = false;
	}

	function remember() {
		const url = new SvelteURL(page.url.href);
		url.search = '';
		if (query) url.searchParams.set('q', query);
		if (kind) url.searchParams.set('kind', kind);
		if (cardTypeId) url.searchParams.set('cardTypeId', cardTypeId);
		void replaceState(
			resolve(`/worlds/[worldId]/search?${url.searchParams.toString()}`, { worldId }),
			page.state
		);
	}

	function changed() {
		cancel();
		result = null;
		fieldErrors = {};
		errorMessage = '';
		remember();
		if (!query.trim()) return;
		if (Array.from(query.trim()).length > 200) {
			fieldErrors = { q: ['Use at most 200 characters.'] };
			return;
		}
		loading = true;
		timer = setTimeout(() => void search(), 300);
	}

	async function search(append = false) {
		cancel();
		if (!query.trim()) {
			fieldErrors = { q: ['Enter a search query.'] };
			return;
		}
		if (Array.from(query.trim()).length > 200) {
			fieldErrors = { q: ['Use at most 200 characters.'] };
			return;
		}
		const current = sequence;
		controller = new AbortController();
		loading = true;
		errorMessage = '';
		fieldErrors = {};
		try {
			const next = await searchWorldContent(
				worldId,
				{
					q: query,
					kind: kind ? [kind] : undefined,
					cardTypeId: cardTypeId || undefined,
					cursor: append ? (result?.nextCursor ?? undefined) : undefined,
					limit: 20
				},
				controller.signal
			);
			if (sequence !== current) return;
			result =
				append && result
					? {
							...next,
							items: [
								...result.items,
								...next.items.filter(
									(item) =>
										!result?.items.some(
											(existing) => existing.kind === item.kind && existing.id === item.id
										)
								)
							]
						}
					: next;
		} catch (error) {
			if (sequence !== current) return;
			errorMessage =
				error instanceof SearchApiError
					? error.message
					: 'Search could not be completed. Try again.';
			fieldErrors = error instanceof SearchApiError ? error.fieldErrors : {};
		} finally {
			if (sequence === current) loading = false;
		}
	}

	async function loadTypes(signal?: AbortSignal) {
		typesError = '';
		try {
			types = (await listCardTypes(worldId, {}, signal)).items.filter(
				(type) => type.status === 'active'
			);
		} catch {
			if (!signal?.aborted) typesError = 'Card type filters could not be loaded.';
		}
	}

	async function loadContext(signal?: AbortSignal) {
		contextError = '';
		try {
			worldName = (await getWorld(worldId, signal)).world.name;
		} catch {
			if (!signal?.aborted)
				contextError =
					'The World name could not be loaded. Search remains scoped to the active World.';
		}
	}

	function target(item: SearchResult) {
		return item.kind === 'card'
			? resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: item.id })
			: resolve('/worlds/[worldId]/documents/[[documentId]]', { worldId, documentId: item.id });
	}

	function segments(item: SearchResult) {
		const characters = Array.from(item.snippet);
		const ranges = (item.highlights ?? [])
			.filter(
				(range) =>
					Number.isInteger(range.start) &&
					Number.isInteger(range.end) &&
					range.start >= 0 &&
					range.end > range.start &&
					range.end <= characters.length
			)
			.sort((a, b) => a.start - b.start);
		const pieces: { text: string; marked: boolean }[] = [];
		let offset = 0;
		for (const range of ranges) {
			if (range.start < offset) continue;
			pieces.push({ text: characters.slice(offset, range.start).join(''), marked: false });
			pieces.push({ text: characters.slice(range.start, range.end).join(''), marked: true });
			offset = range.end;
		}
		pieces.push({ text: characters.slice(offset).join(''), marked: false });
		return pieces;
	}

	onMount(() => {
		query = page.url.searchParams.get('q') ?? '';
		const initialKind = page.url.searchParams.get('kind') ?? '';
		kind = ['card', 'document', 'folder'].includes(initialKind) ? (initialKind as SearchKind) : '';
		cardTypeId = page.url.searchParams.get('cardTypeId') ?? '';
		const context = new AbortController();
		void loadContext(context.signal);
		void loadTypes(context.signal);
		input.focus();
		if (query.trim()) changed();
		return () => {
			cancel();
			context.abort();
		};
	});
</script>

<section aria-labelledby="world-search-title" class="search-workspace">
	<header>
		<p class="text-sm text-muted-foreground">{worldName}</p>
		<h1 id="world-search-title" class="mt-1 text-2xl font-semibold">Search World content</h1>
		<p class="mt-2 text-sm text-muted-foreground">
			Find Cards, documents, folders, and their text in this World.
		</p>
	</header>
	{#if contextError}
		<div role="alert" class="text-sm text-[var(--rs-warning)]">
			{contextError}
			<button class="underline" onclick={() => void loadContext()}>Retry World name</button>
		</div>
	{/if}
	<form
		role="search"
		onsubmit={(event) => {
			event.preventDefault();
			remember();
			void search();
		}}
		class="space-y-4"
	>
		<div>
			<label for="world-search-query" class="mb-1 block text-sm">Search query</label>
			<div class="flex gap-2">
				<input
					id="world-search-query"
					bind:this={input}
					value={query}
					oninput={(event) => {
						query = event.currentTarget.value;
						changed();
					}}
					type="search"
					placeholder="Search this World…"
					class="rs-control min-w-0 flex-1 px-3 py-2"
					aria-invalid={!!fieldErrors.q}
					aria-describedby="world-search-help world-search-query-error"
				/>
				<button class="rs-control px-4 py-2" type="submit">Search</button>
			</div>
			<p id="world-search-help" class="mt-1 text-xs text-muted-foreground">
				Search partial words or close spellings. Use quotes for an exact phrase. Up to 200
				characters.
			</p>
			<p
				id="world-search-query-error"
				class="mt-1 text-sm text-[var(--rs-danger)]"
				aria-live="polite"
			>
				{fieldErrors.q?.join(' ') ?? ''}
			</p>
		</div>
		<div class="flex flex-wrap gap-4">
			<div class="min-w-40 flex-1">
				<label for="search-kind" class="mb-1 block text-sm">Content kind</label>
				<select
					id="search-kind"
					value={kind}
					onchange={(event) => {
						kind = event.currentTarget.value as SearchKind | '';
						if (kind !== 'card') cardTypeId = '';
						changed();
					}}
					class="rs-control w-full px-3 py-2"
					aria-invalid={!!fieldErrors.kind}
					aria-describedby="search-kind-error"
				>
					<option value="">All content</option><option value="card">Cards</option><option
						value="document"
					>
						Documents
					</option><option value="folder">Folders</option>
				</select>
				<p id="search-kind-error" class="mt-1 text-sm text-[var(--rs-danger)]">
					{fieldErrors.kind?.join(' ') ?? ''}
				</p>
			</div>
			<div class="min-w-40 flex-1">
				<label for="search-card-type" class="mb-1 block text-sm">Card type</label>
				<select
					id="search-card-type"
					value={cardTypeId}
					onchange={(event) => {
						cardTypeId = event.currentTarget.value;
						if (cardTypeId) kind = 'card';
						changed();
					}}
					disabled={kind !== '' && kind !== 'card'}
					class="rs-control w-full px-3 py-2 disabled:opacity-50"
					aria-invalid={!!fieldErrors.cardTypeId}
					aria-describedby="search-card-type-error"
				>
					<option value="">All Card types</option>
					{#each types as type (type.id)}<option value={type.id}>{type.name}</option>{/each}
				</select>
				<p id="search-card-type-error" class="mt-1 text-sm text-[var(--rs-danger)]">
					{fieldErrors.cardTypeId?.join(' ') ?? ''}
				</p>
				{#if typesError}<p role="alert" class="mt-1 text-sm text-[var(--rs-warning)]">
						{typesError}
						<button type="button" class="underline" onclick={() => void loadTypes()}>
							Retry Card types
						</button>
					</p>{/if}
			</div>
		</div>
	</form>
	{#if errorMessage || generalErrors.length}
		<div role="alert" class="rs-panel space-y-2 p-4 text-sm">
			<p>{[errorMessage, ...generalErrors].filter(Boolean).join(' ')}</p>
			<button type="button" class="rs-control px-3 py-2" onclick={() => void search()}>
				Retry search
			</button>
		</div>
	{/if}
	<div aria-live="polite" role="status" class="text-sm text-muted-foreground">
		{#if loading}Searching this World…
		{:else if result?.items.length}{result.items.length} results{result.hasMore ? ' loaded' : ''} for
			“{result.query}”.
		{:else if result}No results for “{result.query}”. Try another query or fewer filters.
		{:else if !query.trim()}Enter a query to search {worldName}.{/if}
	</div>
	{#if result?.indexingPending}<p class="text-sm text-muted-foreground">
			Recent changes are still being indexed and may take a moment to appear.
		</p>{/if}
	{#if result?.items.length}
		<ol aria-label="Search results" aria-busy={loading} class="divide-y divide-[var(--rs-border)]">
			{#each result.items as item (`${item.kind}:${item.id}`)}
				<li class="py-4">
					<p class="mb-1 text-xs text-muted-foreground">
						{item.kind}{item.cardTypeName ? ` · ${item.cardTypeName}` : ''}
					</p>
					<a href={target(item)} class="result-link font-medium underline-offset-4 hover:underline">
						{item.title}
					</a>
					{#if item.snippet}<p class="mt-2 text-sm text-muted-foreground">
							{#each segments(item) as segment, index (index)}{#if segment.marked}<mark>
										{segment.text}
									</mark>{:else}{segment.text}{/if}{/each}
						</p>{/if}
					{#if item.breadcrumb?.length}<p
							class="mt-2 text-xs text-muted-foreground"
							aria-label="Location"
						>
							{item.breadcrumb.map((ancestor) => ancestor.name).join(' / ')}
						</p>{/if}
				</li>
			{/each}
		</ol>
		{#if result.hasMore}<button
				type="button"
				class="rs-control self-start px-4 py-2 disabled:opacity-50"
				disabled={loading}
				onclick={() => void search(true)}
			>
				Load more results
			</button>{/if}
	{/if}
</section>

<style>
	.search-workspace {
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		max-width: 54rem;
		margin-inline: auto;
	}
	.result-link {
		overflow-wrap: anywhere;
	}
	.result-link:focus-visible {
		outline: 2px solid var(--rs-focus);
		outline-offset: 4px;
	}
	mark {
		background: var(--rs-primary-soft);
		color: var(--rs-foreground);
	}
</style>
