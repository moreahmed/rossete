<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import {
		archiveCanvas,
		CanvasApiError,
		createCanvas,
		getCanvas,
		listCanvases,
		restoreCanvas,
		updateCanvas,
		type Canvas,
		type CanvasStatus
	} from '#lib/api/canvases.ts';
	import { generateUuid } from '#lib/api/cards.ts';

	let { worldId }: { worldId: string } = $props();
	let items = $state<Canvas[]>([]);
	let name = $state('');
	let query = $state('');
	let status = $state<CanvasStatus>('active');
	let statusMessage = $state('');
	let nextCursor = $state<string | null>(null);
	let loading = $state(true);
	let loadingMore = $state(false);
	let busy = $state(false);
	let error = $state('');
	let nameError = $state('');
	let createKey = generateUuid();
	let pendingCreateName = '';
	let renameId = $state('');
	let renameName = $state('');
	let renameError = $state('');
	let archiveId = $state('');
	let actionId = $state('');
	let loadSequence = 0;

	onMount(() => {
		void load();
	});

	async function load(reset = true) {
		const requestId = ++loadSequence;
		if (reset) {
			loading = true;
			error = '';
		} else {
			loadingMore = true;
		}
		try {
			const result = await listCanvases(worldId, {
				cursor: reset ? undefined : (nextCursor ?? undefined),
				q: query,
				status,
				limit: 100
			});
			if (requestId !== loadSequence) return;
			items = reset ? result.data.items : [...items, ...result.data.items];
			nextCursor = result.data.nextCursor;
		} catch (value) {
			if (requestId === loadSequence) error = errorText(value, 'Unable to load Canvases.');
		} finally {
			if (requestId === loadSequence) {
				loading = false;
				loadingMore = false;
			}
		}
	}

	async function create() {
		nameError = '';
		error = '';
		const trimmed = name.trim();
		if (!trimmed) {
			nameError = 'Enter a name for this Canvas.';
			return;
		}
		if (trimmed.length > 200) {
			nameError = 'Canvas names must be 200 characters or fewer.';
			return;
		}
		busy = true;
		try {
			if (pendingCreateName !== trimmed) {
				pendingCreateName = trimmed;
				createKey = generateUuid();
			}
			const created = await createCanvas(worldId, { name: trimmed }, createKey);
			name = '';
			createKey = generateUuid();
			pendingCreateName = '';
			await goto(
				resolve('/worlds/[worldId]/canvases/[canvasId]', {
					worldId,
					canvasId: created.data.id
				})
			);
		} catch (value) {
			error = errorText(value, 'Unable to create this Canvas.');
			if (value instanceof CanvasApiError && value.fieldErrors.name?.length) {
				nameError = value.fieldErrors.name.join(' ');
			}
		} finally {
			busy = false;
		}
	}

	function beginRename(canvas: Canvas) {
		renameId = canvas.id;
		renameName = canvas.name;
		renameError = '';
		archiveId = '';
	}

	async function saveRename(canvas: Canvas) {
		const value = renameName.trim();
		renameError = '';
		error = '';
		if (!value) {
			renameError = 'Enter a name for this Canvas.';
			return;
		}
		if (value.length > 200) {
			renameError = 'Canvas names must be 200 characters or fewer.';
			return;
		}
		actionId = canvas.id;
		try {
			const current = await getCanvas(worldId, canvas.id);
			if (!current.etag) throw new Error('The Canvas metadata response did not include an ETag.');
			await updateCanvas(worldId, canvas.id, { name: value }, current.etag);
			renameId = '';
			await load();
		} catch (value) {
			renameError = errorText(value, 'Unable to rename this Canvas. Your name is kept for retry.');
		} finally {
			actionId = '';
		}
	}

	async function archive(canvas: Canvas) {
		error = '';
		actionId = canvas.id;
		try {
			const current = await getCanvas(worldId, canvas.id);
			if (!current.etag) throw new Error('The Canvas metadata response did not include an ETag.');
			await archiveCanvas(worldId, canvas.id, current.etag);
			items = items.filter((item) => item.id !== canvas.id);
			archiveId = '';
			if (renameId === canvas.id) renameId = '';
		} catch (value) {
			error = errorText(value, 'Unable to archive this Canvas.');
		} finally {
			actionId = '';
		}
	}

	async function restore(canvas: Canvas) {
		error = '';
		statusMessage = '';
		actionId = canvas.id;
		try {
			const current = await getCanvas(worldId, canvas.id);
			if (!current.etag) throw new Error('The Canvas metadata response did not include an ETag.');
			await restoreCanvas(worldId, canvas.id, current.etag);
			status = 'active';
			statusMessage = 'Canvas restored and returned to the active list.';
			await load();
		} catch (value) {
			error = errorText(value, 'Unable to restore this Canvas.');
		} finally {
			actionId = '';
		}
	}

	function selectStatus(nextStatus: CanvasStatus): void {
		if (status === nextStatus) return;
		status = nextStatus;
		statusMessage = '';
		renameId = '';
		archiveId = '';
		items = [];
		nextCursor = null;
		void load();
	}

	function errorText(value: unknown, fallback: string): string {
		return value instanceof Error ? value.message : fallback;
	}
</script>

<svelte:head><title>Canvases · Rossete</title></svelte:head>

<div class="space-y-5">
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">World</a>
		<span aria-hidden="true"> / </span>
		<span aria-current="page">Canvases</span>
	</nav>

	<header class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<h1 class="text-xl font-semibold text-foreground">Infinite Canvases</h1>
			<p class="mt-1 text-sm text-muted-foreground">
				Arrange Cards, media, notes, and sketches in this World.
			</p>
		</div>
		<a class="rs-control px-3 py-2 text-sm" href={resolve('/worlds/[worldId]', { worldId })}>
			Back to World
		</a>
	</header>

	{#if status === 'active'}
		<form
			class="rs-panel flex flex-wrap items-end gap-3 p-4"
			onsubmit={(event) => {
				event.preventDefault();
				void create();
			}}
		>
			<div class="min-w-56 flex-1">
				<label for="canvas-name" class="block text-xs font-medium text-muted-foreground">
					New Canvas name
				</label>
				<input
					id="canvas-name"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={name}
					maxlength="200"
					aria-invalid={nameError ? 'true' : undefined}
					aria-describedby={nameError ? 'canvas-name-error' : undefined}
				/>
				{#if nameError}<p id="canvas-name-error" class="mt-1 text-xs text-danger">
						{nameError}
					</p>{/if}
			</div>
			<button
				type="submit"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
				disabled={busy}
			>
				{busy ? 'Creating…' : 'Create Canvas'}
			</button>
		</form>
	{/if}

	{#if error}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/40 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{error}</span>
			<button type="button" class="rs-control px-3 py-1.5 text-xs" onclick={() => void load()}>
				Retry
			</button>
		</div>
	{/if}
	{#if statusMessage}
		<p
			role="status"
			class="rounded-md border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			{statusMessage}
		</p>
	{/if}

	<div role="group" aria-label="Canvas status" class="flex flex-wrap gap-2">
		<button
			type="button"
			class="rs-control px-3 py-1.5 text-sm"
			aria-pressed={status === 'active'}
			onclick={() => selectStatus('active')}
		>
			Active
		</button>
		<button
			type="button"
			class="rs-control px-3 py-1.5 text-sm"
			aria-pressed={status === 'archived'}
			onclick={() => selectStatus('archived')}
		>
			Archived
		</button>
	</div>

	<form
		class="flex items-end gap-2"
		onsubmit={(event) => {
			event.preventDefault();
			void load();
		}}
	>
		<div class="min-w-48 flex-1">
			<label for="canvas-search" class="block text-xs font-medium text-muted-foreground">
				Search Canvases
			</label>
			<input
				id="canvas-search"
				type="search"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				bind:value={query}
			/>
		</div>
		<button type="submit" class="rs-control px-3 py-2 text-sm">Search</button>
	</form>

	{#if loading && items.length === 0}
		<p role="status" class="py-8 text-center text-sm text-muted-foreground">Loading Canvases…</p>
	{:else if items.length === 0 && !error}
		<div class="rs-panel p-8 text-center">
			<h2 class="text-base font-medium text-foreground">
				{status === 'active' ? 'No Canvases yet' : 'No archived Canvases'}
			</h2>
			<p class="mt-2 text-sm text-muted-foreground">
				{status === 'active'
					? 'Create a Canvas to start arranging canonical World Cards, media, and your own notes.'
					: 'Archived Canvases that you can restore will appear here.'}
			</p>
		</div>
	{:else if items.length > 0}
		<ul
			class="divide-y divide-border overflow-hidden rounded-lg border border-border"
			aria-label="World Canvases"
		>
			{#each items as canvas (canvas.id)}
				<li class="bg-surface px-4 py-3">
					<div class="flex flex-wrap items-center gap-3">
						<div class="min-w-48 flex-1">
							{#if renameId === canvas.id}
								<label class="sr-only" for={`rename-${canvas.id}`}>Canvas name</label>
								<input
									id={`rename-${canvas.id}`}
									class="rs-control w-full px-3 py-1.5 text-sm"
									bind:value={renameName}
									maxlength="200"
									aria-invalid={renameError ? 'true' : undefined}
								/>
								{#if renameError}<p role="alert" class="mt-1 text-xs text-danger">
										{renameError}
									</p>{/if}
							{:else}
								{#if status === 'active'}
									<a
										class="font-medium text-foreground hover:text-primary"
										href={resolve('/worlds/[worldId]/canvases/[canvasId]', {
											worldId,
											canvasId: canvas.id
										})}
									>
										{canvas.name}
									</a>
								{:else}
									<p class="font-medium text-foreground">{canvas.name}</p>
								{/if}
								<p class="mt-1 text-xs text-muted-foreground">
									Updated {new Date(canvas.updatedAt).toLocaleDateString()}
								</p>
							{/if}
						</div>
						{#if renameId === canvas.id}
							<button
								type="button"
								class="rs-control px-3 py-1.5 text-xs"
								disabled={actionId === canvas.id}
								onclick={() => void saveRename(canvas)}
							>
								Save name
							</button>
							<button
								type="button"
								class="rs-control px-3 py-1.5 text-xs"
								onclick={() => (renameId = '')}
							>
								Cancel
							</button>
						{:else}
							{#if status === 'active'}
								<a
									class="rs-control px-3 py-1.5 text-xs"
									href={resolve('/worlds/[worldId]/canvases/[canvasId]', {
										worldId,
										canvasId: canvas.id
									})}
								>
									Open
								</a>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={actionId === canvas.id}
									onclick={() => beginRename(canvas)}
								>
									Rename
								</button>
								{#if archiveId === canvas.id}
									<button
										type="button"
										class="rs-control border-danger/40 px-3 py-1.5 text-xs text-danger"
										disabled={actionId === canvas.id}
										onclick={() => void archive(canvas)}
									>
										{actionId === canvas.id ? 'Archiving…' : 'Confirm archive'}
									</button>
									<button
										type="button"
										class="rs-control px-3 py-1.5 text-xs"
										onclick={() => (archiveId = '')}
									>
										Cancel
									</button>
								{:else}
									<button
										type="button"
										class="rs-control px-3 py-1.5 text-xs"
										onclick={() => {
											archiveId = canvas.id;
											renameId = '';
										}}
									>
										Archive
									</button>
								{/if}
							{:else}
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={actionId === canvas.id}
									onclick={() => void restore(canvas)}
								>
									{actionId === canvas.id ? 'Restoring…' : 'Restore'}
								</button>
							{/if}
						{/if}
					</div>
				</li>
			{/each}
		</ul>
		{#if nextCursor}
			<div class="text-center">
				<button
					type="button"
					class="rs-control px-4 py-2 text-sm"
					disabled={loadingMore}
					onclick={() => void load(false)}
				>
					{loadingMore ? 'Loading…' : 'Load more Canvases'}
				</button>
			</div>
		{/if}
	{/if}
</div>
