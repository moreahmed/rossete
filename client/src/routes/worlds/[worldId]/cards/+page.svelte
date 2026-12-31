<script lang="ts">
	import { afterNavigate, replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { SvelteURLSearchParams } from 'svelte/reactivity';
	import type { PageProps } from './$types';
	import {
		CardApiError,
		getCardType,
		listCardTypes,
		listCards,
		type Card,
		type CardCapabilities,
		type CardType
	} from '#lib/api/cards.ts';
	import { getWorld, type World } from '#lib/api/worlds.ts';
	import { toCardPageError, type PageErrorState } from '#lib/cards/errors.ts';
	import { readCardResource } from '#lib/cards/read-cache.ts';
	import { cardTypeLabel, formatCardTimestamp, isUuid } from '#lib/cards/util.ts';
	import ParentDocumentPicker from '#lib/components/cards/ParentDocumentPicker.svelte';

	let { data }: PageProps = $props();

	let worldId = $derived(page.params.worldId ?? '');
	let world = $state<World | null>(null);
	let cardTypes = $state<CardType[]>([]);
	let activeCardTypes = $derived(cardTypes.filter((type) => type.status !== 'archived'));
	let cards = $state<Card[]>([]);
	let nextCursor = $state<string | null>(null);
	let currentCursor = $state<string | null>(null);
	let cursorStack = $state<string[]>([]);
	let loadingSetup = $state(true);
	let loading = $state(false);
	let loadedOnce = $state(false);
	let cachedSetup = $state(false);
	let cachedPage = $state(false);
	let setupError = $state<PageErrorState | null>(null);
	let pageError = $state<PageErrorState | null>(null);
	let capabilities = $state<CardCapabilities>({
		canCreate: null,
		canUpdate: null,
		canDelete: null,
		canManageTypes: null
	});
	let permissionDenied = $state(false);
	let loadedKey: string | null = null;
	let requestSeq = 0;

	let filterQuery = $state(page.url.searchParams.get('query') ?? '');
	let filterTypeId = $state(page.url.searchParams.get('typeId') ?? '');
	let filterParent = $state(page.url.searchParams.get('parentDocumentId') ?? '');
	let filterError = $state<string | null>(null);
	let notice = $state<string | null>(
		page.url.searchParams.get('notice') === 'deleted'
			? 'Card deleted. It is hidden from normal lists and lookups while its tombstone and references are retained.'
			: null
	);

	let hasFilters = $derived(Boolean(filterQuery.trim() || filterTypeId || filterParent.trim()));
	let canCreate = $derived(
		!cachedSetup && !cachedPage && !permissionDenied && (capabilities.canCreate ?? true)
	);
	let canManageTypes = $derived(
		Boolean(
			!cachedSetup &&
			!cachedPage &&
			world &&
			(capabilities.canManageTypes ??
				(data.session.isSuperAdmin || data.session.account?.id === world.ownerAccountId))
		)
	);

	function mergeCapabilities(current: CardCapabilities, next: CardCapabilities): CardCapabilities {
		return {
			canCreate: next.canCreate ?? current.canCreate,
			canUpdate: next.canUpdate ?? current.canUpdate,
			canDelete: next.canDelete ?? current.canDelete,
			canManageTypes: next.canManageTypes ?? current.canManageTypes
		};
	}

	function typeName(typeId: string | null): string {
		if (!typeId) return 'Untyped';
		const type = cardTypes.find((entry) => entry.id === typeId);
		if (!type) return 'Card type unavailable';
		return cardTypeLabel(type);
	}

	function subtypeName(typeId: string | null, subtypeId: string | null | undefined): string | null {
		if (!typeId || !subtypeId) return null;
		const type = cardTypes.find((entry) => entry.id === typeId);
		const subtype = type?.subtypes.find((entry) => entry.id === subtypeId);
		if (!subtype) return null;
		return subtype.status === 'archived' ? `${subtype.name} (archived)` : subtype.name;
	}

	async function ensureReferencedCardTypes(seq: number, items: Card[]) {
		const needed: string[] = [];
		for (const card of items) {
			if (!card.typeId) continue;
			const listed = cardTypes.find((entry) => entry.id === card.typeId);
			if (
				!listed ||
				(Boolean(card.subtypeId) &&
					!listed.subtypes.some((subtype) => subtype.id === card.subtypeId))
			) {
				if (!needed.includes(card.typeId)) needed.push(card.typeId);
			}
		}
		await Promise.all(
			needed.map(async (typeId) => {
				try {
					const result = await getCardType(worldId, typeId);
					if (seq !== requestSeq) return;
					cardTypes = [
						...cardTypes.filter((entry) => entry.id !== result.cardType.id),
						result.cardType
					];
					capabilities = mergeCapabilities(capabilities, result.capabilities);
				} catch {
					// Archived definition details may be unavailable; keep list labels safe.
				}
			})
		);
	}

	async function syncUrl() {
		if (typeof window === 'undefined') return;
		const params = new SvelteURLSearchParams(page.url.searchParams.toString());
		params.delete('query');
		params.delete('typeId');
		params.delete('parentDocumentId');
		params.delete('cursor');
		if (filterQuery.trim()) params.set('query', filterQuery.trim());
		if (filterTypeId) params.set('typeId', filterTypeId);
		if (filterParent.trim()) params.set('parentDocumentId', filterParent.trim());
		if (currentCursor) params.set('cursor', currentCursor);
		const search = params.toString();
		await replaceState(
			resolve(search ? `/worlds/[worldId]/cards?${search}` : '/worlds/[worldId]/cards', {
				worldId
			}),
			page.state
		);
	}

	async function fetchCards(cursor: string | null, seq = requestSeq): Promise<boolean> {
		loading = true;
		pageError = null;
		try {
			const id = worldId;
			const params = {
				query: filterQuery.trim() || undefined,
				typeId: filterTypeId || undefined,
				parentDocumentId: filterParent.trim() || undefined,
				cursor: cursor ?? undefined,
				limit: 25
			};
			const { value: result, cached } = await readCardResource(
				data.session.account?.id,
				id,
				['cards', params],
				() => listCards(id, params)
			);
			if (seq !== requestSeq) return false;
			cachedPage = cached;
			cards = result.page.items;
			nextCursor = result.page.nextCursor;
			currentCursor = cursor;
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			loadedOnce = true;
			await syncUrl();
			await ensureReferencedCardTypes(seq, cards);
			return true;
		} catch (error) {
			if (seq !== requestSeq) return false;
			loadedOnce = true;
			pageError = toCardPageError(error, 'Unable to load Cards');
			if (
				error instanceof CardApiError &&
				(error.status === 401 || error.status === 403 || error.status === 404)
			) {
				permissionDenied = true;
				cards = [];
				nextCursor = null;
			}
			return false;
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	async function loadSetup(id: string) {
		const seq = ++requestSeq;
		loadingSetup = true;
		cachedSetup = false;
		cachedPage = false;
		setupError = null;
		pageError = null;
		capabilities = {
			canCreate: null,
			canUpdate: null,
			canDelete: null,
			canManageTypes: null
		};
		permissionDenied = false;
		world = null;
		cardTypes = [];
		cards = [];
		nextCursor = null;
		currentCursor = null;
		cursorStack = [];
		loadedOnce = false;
		filterError = null;
		filterQuery = page.url.searchParams.get('query') ?? '';
		filterTypeId = page.url.searchParams.get('typeId') ?? '';
		filterParent = page.url.searchParams.get('parentDocumentId') ?? '';
		notice =
			page.url.searchParams.get('notice') === 'deleted'
				? 'Card deleted. It is hidden from normal lists and lookups while its tombstone and references are retained.'
				: null;
		try {
			const account = data.session.account?.id;
			const [worldRead, typeRead] = await Promise.all([
				readCardResource(account, id, ['world'], () => getWorld(id)),
				readCardResource(account, id, ['types'], () => listCardTypes(id))
			]);
			if (seq !== requestSeq) return;
			cachedSetup = worldRead.cached || typeRead.cached;
			world = worldRead.value.world;
			cardTypes = typeRead.value.items;
			capabilities = mergeCapabilities(capabilities, typeRead.value.capabilities);
			const initialCursor = page.url.searchParams.get('cursor');
			await fetchCards(initialCursor, seq);
		} catch (error) {
			if (seq !== requestSeq) return;
			setupError = toCardPageError(error, 'Unable to load Cards', 'World not found');
			loadedOnce = true;
			loading = false;
		} finally {
			if (seq === requestSeq) loadingSetup = false;
		}
	}

	function syncWorld() {
		const id = page.params.worldId;
		if (!id || id === loadedKey) return;
		loadedKey = id;
		void loadSetup(id);
	}

	onMount(() => {
		syncWorld();
	});

	afterNavigate(() => {
		syncWorld();
	});

	async function applyFilters() {
		if (loading) return;
		filterError = null;
		const parent = filterParent.trim();
		if (parent && !isUuid(parent)) {
			filterError = 'Enter a valid parent document UUID.';
			return;
		}
		cursorStack = [];
		await fetchCards(null);
	}

	async function clearFilters() {
		if (loading) return;
		filterQuery = '';
		filterTypeId = '';
		filterParent = '';
		filterError = null;
		cursorStack = [];
		await fetchCards(null);
	}

	async function nextPage() {
		if (!nextCursor || loading) return;
		const previous = currentCursor;
		const target = nextCursor;
		const ok = await fetchCards(target);
		if (ok) cursorStack = [...cursorStack, previous ?? ''];
	}

	async function previousPage() {
		if (!cursorStack.length || loading) return;
		const target = cursorStack[cursorStack.length - 1];
		const ok = await fetchCards(target === '' ? null : target);
		if (ok) cursorStack = cursorStack.slice(0, -1);
	}
</script>

<svelte:head>
	<title>Cards · {world?.name ?? 'World'} · Rossete</title>
</svelte:head>

<svelte:window
	ononline={() => {
		if (cachedSetup || cachedPage) void loadSetup(worldId);
	}}
/>

<div class="space-y-6">
	{#if cachedSetup || cachedPage}
		<p role="status" class="text-sm text-warning">
			Connection unavailable. Showing previously loaded Cards.
		</p>
	{/if}
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		{#if worldId}
			<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">
				{world?.name ?? 'World'}
			</a>
		{:else}
			<span>World</span>
		{/if}
		<span aria-hidden="true"> / </span>
		<span aria-current="page">Cards</span>
	</nav>

	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-2xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">World Cards</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">Cards</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				{world
					? `View and organize typed and untyped Cards in ${world.name}. Search names and aliases, filter by Card type or parent document, and page through the active collection.`
					: 'View and organize typed and untyped Cards in this World.'}
			</p>
		</div>
		{#if !setupError}
			<div class="flex flex-wrap items-center gap-2">
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-60"
					disabled={loading || loadingSetup}
					onclick={() => void fetchCards(currentCursor)}
				>
					Refresh
				</button>
				{#if canManageTypes && worldId}
					<a
						href={resolve('/worlds/[worldId]/cards/types', { worldId })}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						Card types
					</a>
				{/if}
				{#if canCreate && worldId}
					<a
						href={resolve('/worlds/[worldId]/cards/new', { worldId })}
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
					>
						Create Card
					</a>
				{/if}
				{#if worldId}
					<a
						href={resolve('/worlds/[worldId]', { worldId })}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						World overview
					</a>
				{/if}
			</div>
		{/if}
	</header>

	{#if notice && !setupError}
		<div
			role="status"
			class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			{notice}
		</div>
	{/if}

	{#if setupError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h2 class="text-lg font-semibold text-danger">{setupError.title}</h2>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{setupError.message}</p>
				{#if setupError.status === 404 || setupError.status === 403}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						This World or its Cards may be unavailable, deleted, or outside your access. Return to
						an available World.
					</p>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if setupError.status !== 404 && setupError.status !== 403 && setupError.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loadingSetup}
						onclick={() => void loadSetup(worldId)}
					>
						Retry
					</button>
				{/if}
				<a
					href={resolve('/worlds')}
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
				>
					Back to Worlds
				</a>
			</div>
		</div>
	{:else}
		{#if !permissionDenied && capabilities.canCreate === false}
			<p class="text-sm text-muted-foreground">
				You can view Cards in this World, but you do not have permission to create or change them.
			</p>
		{/if}

		<form
			class="rs-panel flex flex-wrap items-end gap-3 p-4"
			aria-label="Card search and filters"
			onsubmit={async (event) => {
				event.preventDefault();
				await applyFilters();
			}}
		>
			<div class="min-w-[14rem] flex-1">
				<label for="card-search" class="block text-xs font-medium text-muted-foreground">
					Search Cards
				</label>
				<input
					id="card-search"
					type="search"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					placeholder="Search by name or alias"
					maxlength="200"
					disabled={loadingSetup}
					value={filterQuery}
					oninput={(event) => (filterQuery = event.currentTarget.value)}
				/>
			</div>
			<div class="min-w-[12rem]">
				<label for="card-type-filter" class="block text-xs font-medium text-muted-foreground">
					Card type filter
				</label>
				<select
					id="card-type-filter"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					disabled={loadingSetup}
					value={filterTypeId}
					onchange={(event) => (filterTypeId = event.currentTarget.value)}
				>
					<option value="">All Card types</option>
					{#each activeCardTypes as type (type.id)}
						<option value={type.id}>{cardTypeLabel(type)}</option>
					{/each}
				</select>
			</div>
			<div class="min-w-[14rem]">
				<label for="card-parent-filter" class="block text-xs font-medium text-muted-foreground">
					Parent document ID filter
				</label>
				<input
					id="card-parent-filter"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 font-mono text-sm"
					placeholder="Document UUID"
					disabled={loadingSetup}
					value={filterParent}
					oninput={(event) => (filterParent = event.currentTarget.value)}
					aria-invalid={filterError ? 'true' : undefined}
					aria-describedby={filterError ? 'card-parent-filter-error' : undefined}
				/>
				{#if filterError}
					<p id="card-parent-filter-error" class="mt-1 text-xs text-danger">{filterError}</p>
				{/if}
				<ParentDocumentPicker
					{worldId}
					disabled={loadingSetup || cachedSetup || cachedPage}
					selectedId={filterParent}
					onSelect={(id: string) => {
						filterParent = id;
						filterError = null;
					}}
				/>
			</div>
			<div class="flex items-center gap-2">
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={loading || loadingSetup}
				>
					Apply filters
				</button>
				{#if hasFilters}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground disabled:opacity-60"
						disabled={loading || loadingSetup}
						onclick={() => void clearFilters()}
					>
						Clear filters
					</button>
				{/if}
			</div>
		</form>

		{#if pageError}
			<div
				role="alert"
				class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-4"
			>
				<div>
					<h2 class="text-sm font-semibold text-danger">{pageError.title}</h2>
					<p class="mt-1 text-sm text-muted-foreground">{pageError.message}</p>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					{#if pageError.status !== 404 && pageError.status !== 403 && pageError.status !== 401}
						<button
							type="button"
							class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
							disabled={loading}
							onclick={() => void fetchCards(currentCursor)}
						>
							Retry
						</button>
					{/if}
					<a
						href={resolve('/worlds/[worldId]', { worldId })}
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
					>
						Back to World
					</a>
				</div>
			</div>
		{/if}

		<section
			class="rs-panel min-w-0 overflow-hidden"
			aria-label="Active Card list"
			aria-busy={loading}
		>
			<div
				class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3"
			>
				<p class="text-sm text-muted-foreground" aria-live="polite">
					{#if loading && cards.length === 0}
						Loading Cards…
					{:else if loading}
						Loading Cards… Showing the current page until the update arrives.
					{:else if loadedOnce}
						{cards.length}
						{cards.length === 1 ? 'Card' : 'Cards'} on this page
					{:else}
						Preparing Cards…
					{/if}
				</p>
				<div class="flex items-center gap-2 text-sm">
					<span class="text-xs text-muted-foreground">Page {cursorStack.length + 1}</span>
					<button
						type="button"
						class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
						disabled={cursorStack.length === 0 || loading}
						onclick={() => void previousPage()}
					>
						Previous
					</button>
					<button
						type="button"
						class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
						disabled={!nextCursor || loading}
						onclick={() => void nextPage()}
					>
						Next
					</button>
				</div>
			</div>

			{#if (loadingSetup || (loading && cards.length === 0)) && !pageError}
				<div class="space-y-3 p-6" aria-busy="true" aria-live="polite">
					<div class="h-4 w-1/3 animate-pulse rounded bg-surface-3"></div>
					<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
					<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
					<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
					<span class="sr-only">Loading Cards…</span>
				</div>
			{:else if !loading && !pageError && loadedOnce && cards.length === 0}
				<div class="flex flex-col items-start gap-3 p-8">
					{#if hasFilters}
						<h2 class="text-base font-semibold text-foreground">
							No Cards match this search or filters
						</h2>
						<p class="max-w-xl text-sm leading-6 text-muted-foreground">
							Try a different name, alias, Card type, or parent document, or clear the filters to
							see every accessible Card in this World.
						</p>
						<button
							type="button"
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
							onclick={() => void clearFilters()}
						>
							Clear filters
						</button>
					{:else}
						<h2 class="text-base font-semibold text-foreground">No Cards yet</h2>
						<p class="max-w-xl text-sm leading-6 text-muted-foreground">
							This World does not have any active Cards yet. Create the first Card to start building
							structured, reusable knowledge.
						</p>
						{#if canCreate && worldId}
							<a
								href={resolve('/worlds/[worldId]/cards/new', { worldId })}
								class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
							>
								Create Card
							</a>
						{:else}
							<p class="text-sm text-muted-foreground">
								You do not have permission to create Cards in this World.
							</p>
						{/if}
					{/if}
				</div>
			{:else if cards.length > 0}
				<ul class="divide-y divide-border">
					{#each cards as card (card.id)}
						<li class="p-4">
							<div class="flex flex-wrap items-start justify-between gap-4">
								<div class="min-w-0 flex-1">
									<div class="flex flex-wrap items-center gap-2">
										<a
											href={resolve('/worlds/[worldId]/cards/[cardId]', {
												worldId,
												cardId: card.id
											})}
											class="truncate text-base font-semibold text-foreground hover:text-primary"
										>
											{card.name}
										</a>
										<span
											class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
										>
											{typeName(card.typeId)}
										</span>
										{#if subtypeName(card.typeId, card.subtypeId)}
											<span
												class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-xs text-muted-foreground"
											>
												{subtypeName(card.typeId, card.subtypeId)}
											</span>
										{/if}
									</div>
									{#if card.aliases.length > 0}
										<div
											class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground"
										>
											<span>Aliases:</span>
											{#each card.aliases as alias (alias)}
												<span class="rounded-full border border-border bg-surface px-2 py-0.5">
													{alias}
												</span>
											{/each}
										</div>
									{/if}
									<div
										class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-muted-foreground"
									>
										<span>Updated {formatCardTimestamp(card.updatedAt)}</span>
										<span>Version {card.version}</span>
										{#if card.parentDocumentId}
											<span class="font-mono">Parent {card.parentDocumentId}</span>
										{/if}
									</div>
								</div>
								<div class="flex flex-wrap items-center gap-2">
									<a
										href={resolve('/worlds/[worldId]/cards/[cardId]', {
											worldId,
											cardId: card.id
										})}
										class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
									>
										View Card
									</a>
								</div>
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/if}
</div>
