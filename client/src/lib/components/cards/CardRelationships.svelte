<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { QueryClient } from '@tanstack/svelte-query';
	import { CardApiError, generateUuid, getCard, listCards, type Card } from '#lib/api/cards.ts';
	import {
		createRelationship,
		deleteRelationship,
		getRelationship,
		listRelationships,
		relationshipEtag,
		relationshipKey,
		updateRelationship,
		type CardRelationship,
		type RelationshipDirection,
		type RelationshipInput
	} from '#lib/api/relationships.ts';
	import { relationshipError, validateRelationship } from '#lib/cards/relationships.ts';
	import { cardErrorText } from '#lib/cards/errors.ts';
	import Modal from '#lib/components/Modal.svelte';

	let {
		worldId,
		cardId,
		cardName,
		canUpdate
	}: { worldId: string; cardId: string; cardName: string; canUpdate: boolean } = $props();
	const uid = $props.id();
	const queries = new QueryClient();
	let items = $state.raw<CardRelationship[]>([]);
	let writable = $state<Record<string, boolean>>({});
	let permissionError = $state('');
	let loading = $state(true);
	let listError = $state('');
	let nextCursor = $state<string | null>(null);
	let typeFilter = $state('');
	let directionFilter = $state<RelationshipDirection | ''>('');
	let notice = $state('');
	let offline = $state(false);
	let open = $state(false);
	let removing = $state(false);
	let saving = $state(false);
	let editing = $state.raw<CardRelationship | null>(null);
	let etag = $state('');
	let input = $state<RelationshipInput>({
		targetCardId: '',
		type: '',
		direction: 'directed',
		description: ''
	});
	let sourceName = $state('');
	let sourceId = $state('');
	let targetName = $state('');
	let fields = $state<Record<string, string>>({});
	let operationError = $state('');
	let stale = $state(false);
	let checking = $state(false);
	let search = $state('');
	let options = $state.raw<Card[]>([]);
	let searchCursor = $state<string | null>(null);
	let searchError = $state('');
	let searching = $state(false);
	let listSequence = 0;
	let searchSequence = 0;
	let creationKey = '';
	let creationPayload = '';
	let alive = true;

	async function checkWritable(relationship: CardRelationship) {
		try {
			const results = await Promise.all([
				getCard(worldId, relationship.sourceCardId),
				getCard(worldId, relationship.targetCardId)
			]);
			return results.every(
				(result) => result.card.status === 'active' && result.capabilities.canUpdate === true
			);
		} catch (error) {
			if (alive)
				permissionError = `Relationship actions are unavailable. ${cardErrorText(error)} Retry relationships to check access again.`;
			return false;
		}
	}

	async function load(more = false) {
		const sequence = ++listSequence;
		loading = true;
		listError = '';
		permissionError = '';
		try {
			const cursor = more ? (nextCursor ?? undefined) : undefined;
			const page = await queries.fetchQuery({
				queryKey: [
					...relationshipKey(worldId, cardId),
					{ type: typeFilter.trim(), direction: directionFilter, cursor }
				],
				queryFn: ({ signal }) =>
					listRelationships(
						worldId,
						cardId,
						{ type: typeFilter.trim(), direction: directionFilter, cursor, limit: 25 },
						signal
					),
				staleTime: 0
			});
			if (!alive || sequence !== listSequence) return;
			items = more
				? [
						...items.filter((entry) => !page.items.some((next) => next.id === entry.id)),
						...page.items
					]
				: page.items;
			nextCursor = page.nextCursor;
			writable = {};
			for (const entry of items) {
				void checkWritable(entry).then((allowed) => {
					if (alive && sequence === listSequence) writable[entry.id] = allowed;
				});
			}
		} catch (error) {
			if (alive && sequence === listSequence) {
				listError = cardErrorText(error);
				// Never retain names following an authorization or visibility failure.
				items = [];
				nextCursor = null;
			}
		} finally {
			if (alive && sequence === listSequence) loading = false;
		}
	}

	onMount(() => {
		offline = !navigator.onLine;
		void load();
		return () => {
			alive = false;
			listSequence++;
			searchSequence++;
			queries.clear();
		};
	});

	async function searchCards(more = false) {
		const sequence = ++searchSequence;
		searching = true;
		searchError = '';
		try {
			const result = await listCards(worldId, {
				query: search,
				limit: 25,
				cursor: more ? (searchCursor ?? undefined) : undefined
			});
			if (!alive || sequence !== searchSequence) return;
			const cards = result.page.items.filter(
				(card) => card.id !== sourceId && card.status === 'active'
			);
			options = more
				? [...options.filter((entry) => !cards.some((next) => next.id === entry.id)), ...cards]
				: cards;
			searchCursor = result.page.nextCursor;
		} catch (error) {
			if (alive && sequence === searchSequence) {
				searchError = cardErrorText(error);
				options = [];
				searchCursor = null;
			}
		} finally {
			if (alive && sequence === searchSequence) searching = false;
		}
	}

	function begin(relationship: CardRelationship | null = null, remove = false) {
		editing = relationship;
		removing = remove;
		etag = relationship ? relationshipEtag(relationship) : '';
		sourceId = relationship?.sourceCardId ?? cardId;
		sourceName = relationship?.sourceCard.name ?? cardName;
		targetName = relationship?.targetCard.name ?? '';
		input = {
			targetCardId: relationship?.targetCardId ?? '',
			type: relationship?.type ?? '',
			direction: relationship?.direction ?? 'directed',
			description: relationship?.description ?? ''
		};
		fields = {};
		operationError = '';
		stale = false;
		search = '';
		options = [];
		searchCursor = null;
		creationKey = '';
		creationPayload = '';
		open = true;
		if (!remove) void searchCards();
	}

	function close() {
		if (!saving && !checking) {
			open = false;
			searchSequence++;
			searching = false;
		}
	}

	async function reloadVersion() {
		if (!editing || checking) return;
		checking = true;
		try {
			const result = await getRelationship(worldId, editing.id);
			if (!(await checkWritable(result.relationship)))
				throw new CardApiError(
					403,
					'forbidden',
					'You no longer have permission to change this relationship.'
				);
			editing = result.relationship;
			etag = result.etag;
			sourceId = result.relationship.sourceCardId;
			sourceName = result.relationship.sourceCard.name;
			stale = false;
			operationError = '';
			notice =
				'Latest relationship version loaded. Your draft is retained; review it before saving.';
		} catch (error) {
			operationError = relationshipError(error).message;
		} finally {
			checking = false;
		}
	}

	async function invalidateEndpoints(relationship: CardRelationship) {
		const endpoints = new Set([
			cardId,
			relationship.sourceCardId,
			relationship.targetCardId,
			editing?.sourceCardId,
			editing?.targetCardId
		]);
		await Promise.all(
			[...endpoints]
				.filter((id): id is string => !!id)
				.map((id) => queries.invalidateQueries({ queryKey: relationshipKey(worldId, id) }))
		);
	}

	async function save() {
		if (saving || stale || checking) return;
		fields = removing ? {} : validateRelationship(input, sourceId);
		operationError = '';
		if (Object.keys(fields).length) {
			operationError = 'Check the highlighted fields.';
			return;
		}
		saving = true;
		try {
			let result: CardRelationship;
			if (removing && editing) {
				await deleteRelationship(worldId, editing.id, etag);
				result = editing;
			} else {
				const payload = {
					...input,
					type: input.type.trim(),
					description: input.description || null
				};
				const target = await getCard(worldId, payload.targetCardId);
				if (target.card.status !== 'active' || target.capabilities.canUpdate !== true) {
					throw new CardApiError(
						403,
						'forbidden',
						'Choose an active Card that you have permission to update.',
						[
							{
								field: 'targetCardId',
								message: 'This Card is unavailable for relationship changes.'
							}
						]
					);
				}
				if (editing) result = await updateRelationship(worldId, editing.id, payload, etag);
				else {
					const serialized = JSON.stringify(payload);
					if (serialized !== creationPayload) {
						creationKey = generateUuid();
						creationPayload = serialized;
					}
					result = await createRelationship(worldId, cardId, payload, creationKey);
				}
			}
			await invalidateEndpoints(result);
			open = false;
			notice = removing ? 'Relationship removed.' : 'Relationship saved.';
			await load();
		} catch (error) {
			const mapped = relationshipError(error);
			fields = mapped.fields;
			operationError = mapped.message;
			stale = error instanceof CardApiError && [412, 428].includes(error.status);
			if (stale)
				operationError +=
					' Load the latest version, then review and retry. Your draft has been kept.';
			if (error instanceof CardApiError && [401, 403, 404].includes(error.status)) void load();
		} finally {
			saving = false;
		}
	}
</script>

<svelte:window
	onoffline={() => (offline = true)}
	ononline={() => {
		offline = false;
		void load();
	}}
/>

<section class="rs-panel space-y-4 p-5" aria-labelledby={`${uid}-heading`}>
	<div class="flex flex-wrap items-center justify-between gap-2">
		<h2 id={`${uid}-heading`} class="text-sm font-semibold">Relationships</h2>
		{#if canUpdate}<button class="rs-control px-3 py-2 text-sm" onclick={() => begin()}>
				Add relationship
			</button>{/if}
	</div>
	{#if notice}<p role="status" class="text-sm text-success">{notice}</p>{/if}
	{#if permissionError}
		<div role="alert" class="space-y-2 text-sm text-danger">
			<p>{permissionError}</p>
			<button class="rs-control px-3 py-2" disabled={loading} onclick={() => void load()}>
				Retry relationships
			</button>
		</div>
	{/if}
	{#if offline}<p role="status" class="text-sm text-warning">
			You are offline. Your open relationship draft is kept for retry.
		</p>{/if}
	<form
		class="flex flex-wrap items-end gap-2"
		onsubmit={(event) => {
			event.preventDefault();
			void load();
		}}
	>
		<label class="flex-1 text-xs text-muted-foreground" for={`${uid}-filter`}>
			Exact label
			<input
				id={`${uid}-filter`}
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				bind:value={typeFilter}
				maxlength="100"
			/>
		</label>
		<label class="text-xs text-muted-foreground" for={`${uid}-direction-filter`}>
			Direction
			<select
				id={`${uid}-direction-filter`}
				class="rs-control mt-1 block px-3 py-2 text-sm"
				bind:value={directionFilter}
			>
				<option value="">All directions</option><option value="directed">Directed</option><option
					value="undirected"
				>
					Undirected
				</option>
			</select>
		</label>
		<button class="rs-control px-3 py-2 text-sm" disabled={loading}>Apply filters</button>
	</form>
	{#if listError}<div role="alert" class="space-y-2 text-sm text-danger">
			<p>{listError}</p>
			<button class="rs-control px-3 py-2" onclick={() => void load()}>Retry relationships</button>
		</div>
	{:else if loading && !items.length}<div aria-busy="true" role="status" class="space-y-2">
			<div class="h-8 animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading relationships…</span>
		</div>
	{:else if !items.length}<p class="text-sm text-muted-foreground">
			No relationships match this view. Connect this Card to another Card using Add relationship.
		</p>
	{:else}
		<ul class="divide-y divide-border">
			{#each items as relationship (relationship.id)}
				{@const other =
					relationship.sourceCardId === cardId ? relationship.targetCard : relationship.sourceCard}
				<li class="space-y-2 py-3">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<div class="min-w-0 text-sm">
							<p class="text-xs text-muted-foreground">
								{relationship.direction === 'undirected'
									? 'Undirected'
									: relationship.sourceCardId === cardId
										? 'Outgoing'
										: 'Incoming'}
							</p>
							<p class="mt-1 break-words">
								{relationship.sourceCard.name}
								<span aria-hidden="true">{relationship.direction === 'directed' ? '→' : '↔'}</span>
								<strong class="font-medium">{relationship.type}</strong>
								<span aria-hidden="true">{relationship.direction === 'directed' ? '→' : '↔'}</span>
								{relationship.targetCard.name}
							</p>
							<a
								class="mt-1 inline-block text-primary underline underline-offset-2"
								href={resolve('/worlds/[worldId]/cards/[cardId]', { worldId, cardId: other.id })}
							>
								Open {other.name}
							</a>
						</div>
						{#if canUpdate && writable[relationship.id]}
							<div class="flex gap-2">
								<button
									class="rs-control px-3 py-2 text-xs"
									aria-label={`Edit ${relationship.type} relationship with ${other.name}`}
									onclick={() => begin(relationship)}
								>
									Edit
								</button><button
									class="rs-control px-3 py-2 text-xs text-danger"
									aria-label={`Remove ${relationship.type} relationship with ${other.name}`}
									onclick={() => begin(relationship, true)}
								>
									Remove
								</button>
							</div>
						{/if}
					</div>
					{#if relationship.description}<p
							class="text-sm whitespace-pre-wrap text-muted-foreground"
						>
							{relationship.description}
						</p>{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if nextCursor}<button
			class="rs-control px-3 py-2 text-sm"
			disabled={loading}
			onclick={() => void load(true)}
		>
			{loading ? 'Loading…' : 'Load more relationships'}
		</button>{/if}
</section>

<Modal
	id={`${uid}-dialog`}
	{open}
	title={removing ? 'Remove relationship' : editing ? 'Edit relationship' : 'Add relationship'}
	onclose={close}
>
	{#if removing}<p class="text-sm text-muted-foreground">
			Remove “{editing?.type}” between {editing?.sourceCard.name} and {editing?.targetCard.name}?
			Both Cards will be kept.
		</p>
	{:else}
		<form
			id={`${uid}-form`}
			class="space-y-4"
			onsubmit={(event) => {
				event.preventDefault();
				void save();
			}}
		>
			<p class="text-sm text-muted-foreground">Source: {sourceName}</p>
			<div>
				<label class="text-sm" for={`${uid}-search`}>Search same-World Cards</label>
				<div class="mt-1 flex gap-2">
					<input
						id={`${uid}-search`}
						class="rs-control min-w-0 flex-1 px-3 py-2 text-sm"
						bind:value={search}
						disabled={saving}
						onkeydown={(event) => {
							if (event.key === 'Enter') {
								event.preventDefault();
								void searchCards();
							}
						}}
					/><button
						type="button"
						class="rs-control px-3 py-2 text-sm"
						disabled={saving || searching}
						onclick={() => void searchCards()}
					>
						Search
					</button>
				</div>
				{#if searchError}<p role="alert" class="mt-1 text-xs text-danger">
						{searchError} Use Search to retry.
					</p>{/if}
			</div>
			<div>
				<label class="text-sm" for={`${uid}-target`}>Target Card</label>
				<select
					id={`${uid}-target`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={input.targetCardId}
					disabled={saving}
					aria-invalid={!!fields.targetCardId}
					aria-describedby={fields.targetCardId ? `${uid}-target-error` : undefined}
					onchange={(event) => {
						targetName =
							options.find((card) => card.id === event.currentTarget.value)?.name ?? targetName;
					}}
				>
					<option value="">{searching ? 'Searching…' : 'Choose a Card'}</option>
					{#if input.targetCardId && !options.some((card) => card.id === input.targetCardId)}<option
							value={input.targetCardId}
						>
							{targetName}
						</option>{/if}
					{#each options as option (option.id)}<option value={option.id}>
							{option.name}
						</option>{/each}
				</select>
				{#if fields.targetCardId}<p id={`${uid}-target-error`} class="mt-1 text-xs text-danger">
						{fields.targetCardId}
					</p>{/if}
				{#if searchCursor}<button
						type="button"
						class="mt-1 text-xs text-primary underline"
						disabled={searching || saving}
						onclick={() => void searchCards(true)}
					>
						Load more Cards
					</button>{/if}
				{#if !searching && !searchError && !options.length}<p
						class="mt-1 text-xs text-muted-foreground"
					>
						No active Cards match this search.
					</p>{/if}
			</div>
			<div>
				<label class="text-sm" for={`${uid}-type`}>Relationship label</label><input
					id={`${uid}-type`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={input.type}
					disabled={saving}
					aria-invalid={!!fields.type}
					aria-describedby={fields.type ? `${uid}-type-error` : undefined}
				/>{#if fields.type}<p id={`${uid}-type-error`} class="mt-1 text-xs text-danger">
						{fields.type}
					</p>{/if}
			</div>
			<div>
				<label class="text-sm" for={`${uid}-direction`}>Direction</label><select
					id={`${uid}-direction`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={input.direction}
					disabled={saving}
					aria-invalid={!!fields.direction}
					aria-describedby={fields.direction ? `${uid}-direction-error` : undefined}
				>
					<option value="directed">Directed</option><option value="undirected">Undirected</option>
				</select>{#if fields.direction}<p
						id={`${uid}-direction-error`}
						class="mt-1 text-xs text-danger"
					>
						{fields.direction}
					</p>{/if}
			</div>
			<p class="rounded-md border border-border p-3 text-sm" aria-live="polite">
				{sourceName}
				{input.direction === 'directed' ? '→' : '↔'}
				{input.type || '(label)'}
				{input.direction === 'directed' ? '→' : '↔'}
				{targetName || '(target Card)'}
			</p>
			<div>
				<label class="text-sm" for={`${uid}-description`}>Description (optional)</label><textarea
					id={`${uid}-description`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					rows="3"
					bind:value={input.description}
					disabled={saving}
					aria-invalid={!!fields.description}
					aria-describedby={fields.description ? `${uid}-description-error` : undefined}
				></textarea>{#if fields.description}<p
						id={`${uid}-description-error`}
						class="mt-1 text-xs text-danger"
					>
						{fields.description}
					</p>{/if}
			</div>
		</form>
	{/if}
	{#if operationError}<p role="alert" class="mt-4 text-sm text-danger">{operationError}</p>{/if}
	{#if stale}<button
			type="button"
			class="rs-control mt-3 px-3 py-2 text-sm"
			disabled={checking}
			onclick={() => void reloadVersion()}
		>
			{checking ? 'Loading…' : 'Load latest version, keep draft'}
		</button>{/if}
	{#snippet footer()}<button
			class="rs-control px-3 py-2 text-sm"
			disabled={saving || checking}
			onclick={close}
		>
			Cancel
		</button><button
			type="button"
			class="rs-control px-3 py-2 text-sm {removing ? 'text-danger' : ''}"
			disabled={saving || checking || stale || offline || !canUpdate}
			onclick={() => void save()}
		>
			{saving ? 'Saving…' : removing ? 'Remove relationship' : 'Save relationship'}
		</button>{/snippet}
</Modal>
