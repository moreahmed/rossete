<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import {
		CardApiError,
		deleteCard,
		etagForCard,
		getCard,
		getCardType,
		listCardTypes,
		type Card,
		type CardCapabilities,
		type CardPropertyValue,
		type CardType
	} from '#lib/api/cards.ts';
	import { getWorld as fetchWorld, type World } from '#lib/api/worlds.ts';
	import type { PageProps } from './$types';
	import {
		cardErrorText,
		isCardConflict,
		isCardOfflineError,
		toCardPageError,
		type PageErrorState
	} from '#lib/cards/errors.ts';
	import {
		cardPropertyDisplay,
		extractCardReferences,
		normalizeCover,
		type CardReferenceInfo
	} from '#lib/cards/form.ts';
	import { readCardResource } from '#lib/cards/read-cache.ts';
	import { propertyKindLabel } from '#lib/cards/types.ts';
	import { cardTypeLabel, formatCardTimestamp } from '#lib/cards/util.ts';
	import BlockList from '#lib/components/cards/BlockList.svelte';
	import Modal from '#lib/components/Modal.svelte';

	let { data }: PageProps = $props();

	let worldId = $derived(page.params.worldId ?? '');
	let cardId = $derived(page.params.cardId ?? '');

	let world = $state<World | null>(null);
	let card = $state<Card | null>(null);
	let etag = $state<string | null>(null);
	let cardTypes = $state<CardType[]>([]);
	let references = $state<Record<string, CardReferenceInfo>>({});
	let loading = $state(true);
	let cached = $state(false);
	let loadingReferences = $state(false);
	let errorState = $state<PageErrorState | null>(null);
	let pageNotice = $state<string | null>(null);
	let loadedKey: string | null = null;
	let requestSeq = 0;
	let refreshing = false;

	async function refreshCanonical() {
		if (refreshing || loading || deleteOpen || !navigator.onLine || document.hidden) return;
		const id = worldId;
		const resourceId = cardId;
		refreshing = true;
		try {
			const result = await getCard(id, resourceId);
			if (worldId !== id || cardId !== resourceId) return;
			card = result.card;
			etag = result.etag;
			cached = false;
			capabilities = mergeCapabilities(capabilities, result.capabilities);
			errorState = null;
		} catch (error) {
			if (worldId === id && cardId === resourceId) {
				errorState = toCardPageError(error, 'Unable to refresh Card', 'Card not found');
			}
		} finally {
			refreshing = false;
		}
	}

	onMount(() => {
		const timer = window.setInterval(() => void refreshCanonical(), 30_000);
		return () => window.clearInterval(timer);
	});

	let capabilities = $state<CardCapabilities>({
		canCreate: null,
		canUpdate: null,
		canDelete: null,
		canManageTypes: null
	});
	let updateDenied = $state(false);
	let deleteDenied = $state(false);

	let deleteOpen = $state(false);
	let deleting = $state(false);
	let deleteError = $state<string | null>(null);
	let deleteConflict = $state(false);

	let type = $derived(
		card?.typeId ? (cardTypes.find((entry) => entry.id === card?.typeId) ?? null) : null
	);
	let subtype = $derived(
		card?.typeId && card.subtypeId
			? (type?.subtypes.find((entry) => entry.id === card?.subtypeId) ?? null)
			: null
	);
	let subtypeName = $derived(subtype?.name ?? null);
	let subtypeArchived = $derived(subtype?.status === 'archived');
	let cover = $derived(card ? normalizeCover(card.coverImage) : null);
	let baseEtag = $derived(card ? etagForCard(card, etag) : '');
	let canUpdate = $derived(
		Boolean(
			!cached &&
			card &&
			card.status === 'active' &&
			!updateDenied &&
			(capabilities.canUpdate ?? true)
		)
	);
	let canDelete = $derived(
		Boolean(
			!cached &&
			card &&
			card.status === 'active' &&
			!deleteDenied &&
			(capabilities.canDelete ?? true)
		)
	);
	let canManageTypes = $derived(
		Boolean(
			!cached &&
			world &&
			(capabilities.canManageTypes ??
				(data.session.isSuperAdmin || data.session.account?.id === world.ownerAccountId))
		)
	);

	let propertyRows = $derived.by(() => {
		if (!card)
			return [] as { key: string; label: string; kind: string; value: CardPropertyValue }[];
		if (!card.typeId) return [];
		const definitions = type?.propertyDefinitions ?? [];
		const rows: { key: string; label: string; kind: string; value: CardPropertyValue }[] = [];
		const seen = new SvelteSet<string>();
		for (const definition of definitions) {
			seen.add(definition.key);
			if (definition.key in card.properties) {
				rows.push({
					key: definition.key,
					label: definition.label,
					kind: propertyKindLabel(definition.kind),
					value: card.properties[definition.key]
				});
			}
		}
		for (const [key, value] of Object.entries(card.properties ?? {})) {
			if (!seen.has(key)) {
				rows.push({ key, label: key, kind: 'Stored value', value });
			}
		}
		return rows;
	});

	function mergeCapabilities(current: CardCapabilities, next: CardCapabilities): CardCapabilities {
		return {
			canCreate: next.canCreate ?? current.canCreate,
			canUpdate: next.canUpdate ?? current.canUpdate,
			canDelete: next.canDelete ?? current.canDelete,
			canManageTypes: next.canManageTypes ?? current.canManageTypes
		};
	}

	async function ensureCardTypeDefinition(id: string, targetCard: Card, seq: number) {
		if (!targetCard.typeId) return;
		const typeId = targetCard.typeId;
		const listed = cardTypes.find((entry) => entry.id === typeId);
		const missingSubtype =
			Boolean(targetCard.subtypeId) &&
			!listed?.subtypes.some((subtype) => subtype.id === targetCard.subtypeId);
		if (listed && !missingSubtype) return;
		try {
			const result = await getCardType(id, typeId);
			if (seq !== requestSeq) return;
			cardTypes = [
				...cardTypes.filter((entry) => entry.id !== result.cardType.id),
				result.cardType
			];
			capabilities = mergeCapabilities(capabilities, result.capabilities);
		} catch {
			// Keep the Card readable even when a historical definition is unavailable.
		}
	}

	async function loadReferences(targetCard: Card, seq: number) {
		const ids = extractCardReferences(targetCard);
		if (ids.length === 0) {
			references = {};
			loadingReferences = false;
			return;
		}
		loadingReferences = true;
		const resolved: Record<string, CardReferenceInfo> = {};
		const results = await Promise.allSettled(ids.map((id) => getCard(worldId, id)));
		if (seq !== requestSeq) return;
		results.forEach((result, index) => {
			const id = ids[index];
			if (result.status === 'fulfilled') {
				if (result.value.card.status === 'deleted') {
					resolved[id] = { status: 'deleted' };
				} else {
					resolved[id] = { status: 'available', name: result.value.card.name };
				}
			} else {
				const reason: unknown = result.reason;
				if (reason instanceof CardApiError && reason.status === 403) {
					resolved[id] = { status: 'forbidden' };
				} else {
					resolved[id] = { status: 'unavailable' };
				}
			}
		});
		references = resolved;
		loadingReferences = false;
	}

	async function loadPage(id: string, targetCardId: string) {
		const seq = ++requestSeq;
		loading = true;
		cached = false;
		errorState = null;
		const notice = page.url.searchParams.get('notice');
		pageNotice =
			notice === 'created' ? 'Card created.' : notice === 'updated' ? 'Card changes saved.' : null;
		deleteOpen = false;
		deleting = false;
		deleteError = null;
		deleteConflict = false;
		updateDenied = false;
		deleteDenied = false;
		references = {};
		capabilities = {
			canCreate: null,
			canUpdate: null,
			canDelete: null,
			canManageTypes: null
		};
		world = null;
		card = null;
		etag = null;
		cardTypes = [];
		try {
			const account = data.session.account?.id;
			const [cardRead, typeRead, worldRead] = await Promise.all([
				readCardResource(account, id, ['card', targetCardId], () => getCard(id, targetCardId)),
				readCardResource(account, id, ['types'], () => listCardTypes(id)),
				readCardResource(account, id, ['world'], () => fetchWorld(id)).catch(() => null)
			]);
			const cardResult = cardRead.value;
			const typesResult = typeRead.value;
			if (seq !== requestSeq) return;
			card = cardResult.card;
			etag = cardResult.etag;
			capabilities = mergeCapabilities(capabilities, cardResult.capabilities);
			cardTypes = typesResult.items;
			capabilities = mergeCapabilities(capabilities, typesResult.capabilities);
			cached = cardRead.cached || typeRead.cached;
			world = worldRead?.value.world ?? null;
			await ensureCardTypeDefinition(id, card, seq);
			if (seq !== requestSeq) return;
			if (card.status === 'deleted') {
				await loadReferences(card, seq);
				return;
			}
			await loadReferences(card, seq);
		} catch (error) {
			if (seq !== requestSeq) return;
			errorState = toCardPageError(error, 'Unable to load Card', 'Card not found');
			card = null;
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	function syncRoute() {
		const id = page.params.worldId;
		const targetCardId = page.params.cardId;
		if (!id || !targetCardId) return;
		const key = `${id}:${targetCardId}`;
		if (key === loadedKey) return;
		loadedKey = key;
		pageNotice = null;
		void loadPage(id, targetCardId);
	}

	onMount(() => {
		syncRoute();
	});

	afterNavigate(() => {
		const notice = page.url.searchParams.get('notice');
		if (notice === 'created') {
			pageNotice = 'Card created.';
		} else if (notice === 'updated') {
			pageNotice = 'Card changes saved.';
		}
		syncRoute();
	});

	async function reloadLatest() {
		if (!worldId || !cardId || deleting) return;
		deleteError = null;
		deleteConflict = false;
		await loadPage(worldId, cardId);
	}

	function openDeleteDialog() {
		if (!canDelete || deleting) return;
		deleteError = null;
		deleteConflict = false;
		deleteOpen = true;
	}

	function closeDeleteDialog() {
		if (deleting) return;
		deleteOpen = false;
		deleteError = null;
		deleteConflict = false;
	}

	async function confirmDelete() {
		if (!card || deleting) return;
		deleting = true;
		deleteError = null;
		deleteConflict = false;
		try {
			await deleteCard(worldId, card.id, baseEtag);
			deleteOpen = false;
			await goto(resolve('/worlds/[worldId]/cards?notice=deleted', { worldId }));
		} catch (error) {
			const message = cardErrorText(error);
			if (isCardConflict(error)) {
				deleteConflict = true;
				deleteError = `${message} Reload the latest Card before trying to delete it again.`;
			} else if (isCardOfflineError(error)) {
				deleteError = `${message} The Card is still shown below and has not been marked deleted.`;
			} else {
				deleteError = `${message} The Card is still shown below and has not been marked deleted.`;
			}
			if (error instanceof CardApiError && error.status === 403) {
				deleteDenied = true;
			}
		} finally {
			deleting = false;
		}
	}

	function propertyReferenceId(value: unknown): string | null {
		if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
		const record = value as unknown as Record<string, unknown>;
		return typeof record.cardId === 'string' ? record.cardId : null;
	}
</script>

<svelte:head>
	<title>{card ? `${card.name} · Cards` : 'Card'} · {world?.name ?? 'World'} · Rossete</title>
</svelte:head>

<svelte:window
	onfocus={() => void refreshCanonical()}
	ononline={() => {
		if (cached) void loadPage(worldId, cardId);
		else void refreshCanonical();
	}}
/>

<div class="space-y-6">
	{#if cached}
		<p role="status" class="text-sm text-warning">
			Connection unavailable. Showing the previously loaded Card.
		</p>
	{/if}
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">
			{world?.name ?? 'World'}
		</a>
		<span aria-hidden="true"> / </span>
		<a href={resolve('/worlds/[worldId]/cards', { worldId })} class="hover:text-foreground">
			Cards
		</a>
		<span aria-hidden="true"> / </span>
		<span aria-current="page">{card?.name ?? 'Card'}</span>
	</nav>

	{#if loading && !card}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-7 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-4 w-2/3 animate-pulse rounded bg-surface-2"></div>
			<div class="h-28 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading Card…</span>
		</div>
	{:else if errorState}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h1 class="text-lg font-semibold text-danger">{errorState.title}</h1>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{errorState.message}</p>
				{#if errorState.status === 404}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						The Card may have been deleted, moved, or may not exist in this World. Deleted Cards are
						hidden from normal views while existing references are kept.
					</p>
				{:else if errorState.status === 403 || errorState.status === 401}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						Your access to this World or Card may have changed. Return to the Card list for
						available content.
					</p>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if errorState.status !== 404 && errorState.status !== 403 && errorState.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void loadPage(worldId, cardId)}
					>
						Retry
					</button>
				{/if}
				<a
					href={resolve('/worlds/[worldId]/cards', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
				>
					Back to Cards
				</a>
			</div>
		</div>
	{:else if card && card.status === 'deleted'}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-warning/50 p-5"
		>
			<div>
				<h1 class="text-lg font-semibold text-warning">Card deleted</h1>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">
					This Card has been deleted from normal views. Its references are retained as unavailable
					deleted references. Restoration is not available in this feature.
				</p>
			</div>
			<a
				href={resolve('/worlds/[worldId]/cards', { worldId })}
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
			>
				Back to Cards
			</a>
		</div>
	{:else if card}
		{#if loading}
			<div
				role="status"
				class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
			>
				Reloading Card…
			</div>
		{/if}

		{#if pageNotice}
			<div
				role="status"
				class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
			>
				{pageNotice}
			</div>
		{/if}

		<header class="flex flex-wrap items-start justify-between gap-4">
			<div class="max-w-3xl">
				<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Card</p>
				<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">{card.name}</h1>
				<div class="mt-3 flex flex-wrap items-center gap-2">
					{#if card.typeId}
						<span
							class="rounded-full border border-border bg-surface-2 px-2.5 py-1 text-xs text-muted-foreground"
						>
							{type ? cardTypeLabel(type) : 'Card type unavailable'}
						</span>
						{#if subtypeName}
							<span
								class="rounded-full border border-border bg-surface-2 px-2.5 py-1 text-xs text-muted-foreground"
							>
								{subtypeName}{subtypeArchived ? ' (archived)' : ''}
							</span>
						{/if}
					{:else}
						<span
							class="rounded-full border border-border bg-surface-2 px-2.5 py-1 text-xs text-muted-foreground"
						>
							Untyped
						</span>
					{/if}
					<span
						class="rounded-full border border-border bg-surface-2 px-2.5 py-1 text-xs text-muted-foreground"
					>
						Active
					</span>
				</div>
				{#if card.aliases.length > 0}
					<div class="mt-3 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
						<span>Aliases:</span>
						{#each card.aliases as alias (alias)}
							<span class="rounded-full border border-border bg-surface px-2 py-0.5">
								{alias}
							</span>
						{/each}
					</div>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if canUpdate}
					<a
						href={resolve('/worlds/[worldId]/cards/[cardId]/edit', {
							worldId,
							cardId: card.id
						})}
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
					>
						Edit Card
					</a>
				{/if}
				{#if canDelete}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/50 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
						disabled={deleting}
						onclick={openDeleteDialog}
					>
						Delete Card
					</button>
				{/if}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={loading}
					onclick={() => void reloadLatest()}
				>
					Refresh
				</button>
				<a
					href={resolve('/worlds/[worldId]/cards', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Back to Cards
				</a>
			</div>
		</header>

		{#if !updateDenied && !deleteDenied && capabilities.canUpdate === false && capabilities.canDelete === false}
			<p class="text-sm text-muted-foreground">
				You can view this Card but do not have permission to edit or delete it.
			</p>
		{/if}

		<div class="grid gap-5 lg:grid-cols-3">
			<div class="space-y-5 lg:col-span-2">
				<section class="rs-panel p-5" aria-labelledby="card-details-heading">
					<h2 id="card-details-heading" class="text-base font-semibold text-foreground">
						Card details
					</h2>
					<dl class="mt-4 grid gap-x-6 gap-y-4 text-sm sm:grid-cols-2">
						<div>
							<dt class="text-xs text-muted-foreground">Canonical name</dt>
							<dd class="mt-1 text-foreground">{card.name}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Card type</dt>
							<dd class="mt-1 text-foreground">
								{#if card.typeId}
									{type ? cardTypeLabel(type) : 'Linked Card type is unavailable'}
								{:else}
									Untyped
								{/if}
							</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Subtype</dt>
							<dd class="mt-1 text-foreground">
								{#if card.typeId}
									{subtypeName ? `${subtypeName}${subtypeArchived ? ' (archived)' : ''}` : '—'}
								{:else}
									—
								{/if}
							</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Parent document</dt>
							<dd class="mt-1 text-foreground">
								{#if card.parentDocumentId}
									<a
										class="text-primary hover:underline"
										href={resolve('/worlds/[worldId]/documents/[[documentId]]', {
											worldId,
											documentId: card.parentDocumentId
										})}
									>
										Open parent document
									</a>
								{:else}
									—
								{/if}
							</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Created</dt>
							<dd class="mt-1 text-foreground">{formatCardTimestamp(card.createdAt)}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Updated</dt>
							<dd class="mt-1 text-foreground">{formatCardTimestamp(card.updatedAt)}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Version</dt>
							<dd class="mt-1 font-mono text-xs text-foreground">{card.version}</dd>
						</div>
						<div>
							<dt class="text-xs text-muted-foreground">Card ID</dt>
							<dd class="mt-1 font-mono text-xs break-all text-foreground">{card.id}</dd>
						</div>
					</dl>
				</section>

				<section class="rs-panel p-5" aria-labelledby="card-properties-detail-heading">
					<h2 id="card-properties-detail-heading" class="text-base font-semibold text-foreground">
						Typed properties
					</h2>
					{#if !card.typeId}
						<p class="mt-2 text-sm text-muted-foreground">
							Untyped Cards do not store typed properties.
						</p>
					{:else if propertyRows.length === 0}
						<p class="mt-2 text-sm text-muted-foreground">No properties have been set.</p>
					{:else}
						<dl class="mt-4 grid gap-x-6 gap-y-4 text-sm sm:grid-cols-2">
							{#each propertyRows as row (row.key)}
								{@const refId = propertyReferenceId(row.value)}
								<div>
									<dt class="text-xs text-muted-foreground">
										{row.label}
										<span class="text-subtle">· {row.kind}</span>
									</dt>
									<dd class="mt-1 break-words text-foreground">
										{#if refId}
											{@const info = references[refId]}
											{#if info?.status === 'available'}
												<a
													href={resolve('/worlds/[worldId]/cards/[cardId]', {
														worldId,
														cardId: refId
													})}
													class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
												>
													{info.name}
												</a>
											{:else}
												<span class="text-muted-foreground">
													{#if info?.status === 'deleted'}
														Deleted Card reference
													{:else if info?.status === 'forbidden'}
														Unavailable Card reference (permission restricted)
													{:else if info?.status === 'unavailable'}
														Deleted or unavailable Card reference
													{:else}
														Card reference
													{/if}
													<code
														class="ml-1 rounded bg-surface px-1.5 py-0.5 font-mono text-xs text-foreground"
													>
														{refId}
													</code>
												</span>
											{/if}
										{:else}
											{cardPropertyDisplay(row.value)}
										{/if}
									</dd>
								</div>
							{/each}
						</dl>
					{/if}
					{#if loadingReferences}
						<p role="status" class="mt-3 text-xs text-muted-foreground">
							Resolving Card references…
						</p>
					{/if}
				</section>

				<section class="rs-panel p-5" aria-labelledby="card-content-heading">
					<h2 id="card-content-heading" class="text-base font-semibold text-foreground">
						Content blocks
					</h2>
					{#if card.contentBlocks.length === 0}
						<p class="mt-2 text-sm text-muted-foreground">This Card has no content blocks.</p>
					{:else}
						<div class="mt-4">
							<BlockList blocks={card.contentBlocks} {worldId} {references} />
						</div>
					{/if}
					<p class="mt-3 text-xs text-subtle">
						Content blocks remain managed by the document block subsystem and cannot be changed
						here.
					</p>
				</section>
			</div>

			<aside class="space-y-5">
				<section class="rs-panel p-5" aria-labelledby="card-cover-detail-heading">
					<h2 id="card-cover-detail-heading" class="text-base font-semibold text-foreground">
						Cover image
					</h2>
					{#if cover}
						<dl class="mt-3 space-y-3 text-sm">
							<div>
								<dt class="text-xs text-muted-foreground">Media ID</dt>
								<dd class="mt-1 font-mono text-xs break-all text-foreground">{cover.mediaId}</dd>
							</div>
							<div>
								<dt class="text-xs text-muted-foreground">Rotation</dt>
								<dd class="mt-1 text-foreground">{cover.rotation ?? 0}°</dd>
							</div>
							{#if cover.crop}
								<div>
									<dt class="text-xs text-muted-foreground">Crop</dt>
									<dd class="mt-1 font-mono text-xs text-foreground">
										x {cover.crop.x}, y {cover.crop.y}, {cover.crop.width} × {cover.crop.height}
									</dd>
								</div>
							{:else}
								<p class="text-xs text-muted-foreground">No crop metadata stored.</p>
							{/if}
						</dl>
						<p class="mt-3 text-xs text-subtle">
							Cards reference existing World media assets. Image binaries are managed by the media
							subsystem.
						</p>
					{:else}
						<p class="mt-2 text-sm text-muted-foreground">No cover image is set.</p>
					{/if}
				</section>

				<section class="rs-panel p-5" aria-labelledby="card-links-heading">
					<h2 id="card-links-heading" class="text-base font-semibold text-foreground">
						World links
					</h2>
					<div class="mt-3 flex flex-col gap-2 text-sm">
						<a
							href={resolve('/worlds/[worldId]/cards', { worldId })}
							class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
						>
							Back to Card list
						</a>
						{#if canManageTypes}
							<a
								href={resolve('/worlds/[worldId]/cards/types', { worldId })}
								class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
							>
								Manage Card types
							</a>
						{/if}
						<a
							href={resolve('/worlds/[worldId]', { worldId })}
							class="text-primary underline decoration-primary/40 underline-offset-2 hover:text-primary-hover"
						>
							Back to World
						</a>
					</div>
				</section>
			</aside>
		</div>

		<Modal
			id="delete-card"
			open={deleteOpen}
			title="Delete Card"
			description="This removes the Card from normal lists and lookups."
			onclose={closeDeleteDialog}
		>
			<div class="space-y-4 text-sm text-muted-foreground">
				<p>
					Deleting <strong class="text-foreground">{card.name}</strong> marks it deleted and hides it
					from ordinary views and lookups. The Card record, authorship, media references, content blocks,
					and inbound/outbound references remain as a tombstone so documents and other Cards can still
					resolve the stable Card ID.
				</p>
				<p>No cascading deletion occurs. Restoration is not available from this feature.</p>
				{#if deleteError}
					<div
						role="alert"
						class="rounded-lg border border-danger/50 bg-danger/10 px-3 py-2.5 text-sm text-danger"
					>
						<p>{deleteError}</p>
						{#if deleteConflict}
							<div class="mt-3 flex flex-wrap items-center gap-2">
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
									disabled={deleting}
									onclick={() => void reloadLatest()}
								>
									Reload latest
								</button>
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
									disabled={deleting}
									onclick={closeDeleteDialog}
								>
									Keep current view
								</button>
							</div>
						{/if}
					</div>
				{/if}
			</div>
			{#snippet footer()}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={deleting}
					onclick={closeDeleteDialog}
				>
					Cancel
				</button>
				{#if !deleteConflict}
					<button
						type="button"
						class="text-danger-foreground inline-flex min-h-9 items-center justify-center rounded-md bg-danger px-3.5 py-2 text-sm font-medium hover:bg-danger/90 disabled:opacity-60"
						disabled={deleting}
						onclick={() => void confirmDelete()}
					>
						{deleting ? 'Deleting Card…' : 'Delete Card'}
					</button>
				{/if}
			{/snippet}
		</Modal>
	{/if}
</div>
