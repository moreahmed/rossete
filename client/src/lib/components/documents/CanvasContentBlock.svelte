<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import {
		CanvasApiError,
		createCanvas,
		getCanvas,
		getCanvasScene,
		listCanvases,
		type Canvas,
		type CanvasScene
	} from '#lib/api/canvases.ts';
	import { generateUuid } from '#lib/api/cards.ts';
	import { resolveCanvasCardReferences } from '#lib/canvases/card-references.ts';
	import CanvasSurface from '#lib/components/canvases/CanvasSurface.svelte';
	import type { BlockInput } from '#lib/documents/content-blocks.ts';

	type CanvasBlockData = Extract<BlockInput, { type: 'tool.canvas' }>['data'];

	let {
		id,
		worldId,
		data,
		disabled = false,
		errors = {},
		onchange
	}: {
		id: string;
		worldId: string;
		data: BlockInput['data'];
		disabled?: boolean;
		errors?: Record<string, string[]>;
		onchange?: (data: BlockInput['data']) => void;
	} = $props();

	let canvasData = $derived(data as CanvasBlockData);
	let canvases = $state<Canvas[]>([]);
	let canvas = $state<Canvas | null>(null);
	let scene = $state<CanvasScene | null>(null);
	let cardNames = $state<Record<string, string>>({});
	let unavailableCardCount = $state(0);
	let cardLookupErrorCount = $state(0);
	let replaceVersion = $state(0);
	let loading = $state(false);
	let error = $state('');
	let nextCursor = $state<string | null>(null);
	let name = $state('');
	let nameError = $state('');
	let creating = $state(false);
	let createKey = '';
	let pendingCreateName = '';
	let unavailable = $state(false);
	let sceneRequestId = 0;
	let currentCanvasId = $derived(
		typeof canvasData.canvasId === 'string' ? canvasData.canvasId : ''
	);
	let viewMode = $derived<'interactive' | 'preview'>(
		canvasData.viewMode === 'preview' ? 'preview' : 'interactive'
	);
	let showTitle = $derived(canvasData.showTitle !== false);

	onMount(() => {
		if (onchange) void loadCanvases();
		else if (currentCanvasId) void loadReference(currentCanvasId);
	});

	async function loadCanvases(reset = true) {
		loading = true;
		error = '';
		try {
			const result = await listCanvases(worldId, {
				cursor: reset ? undefined : (nextCursor ?? undefined),
				limit: 100
			});
			canvases = reset ? result.data.items : [...canvases, ...result.data.items];
			nextCursor = result.data.nextCursor;
		} catch (value) {
			error = value instanceof Error ? value.message : 'Unable to load this World’s Canvases.';
		} finally {
			loading = false;
		}
	}

	async function loadReference(canvasId: string) {
		const requestId = ++sceneRequestId;
		canvas = null;
		scene = null;
		cardNames = {};
		unavailableCardCount = 0;
		cardLookupErrorCount = 0;
		error = '';
		unavailable = false;
		try {
			const result = await getCanvas(worldId, canvasId);
			if (requestId !== sceneRequestId) return;
			canvas = result.data;
			const sceneResult = await getCanvasScene(worldId, canvasId);
			if (requestId !== sceneRequestId) return;
			scene = sceneResult.data;
			replaceVersion += 1;
			await resolveCardNames(sceneResult.data, requestId);
		} catch (value) {
			if (requestId !== sceneRequestId) return;
			if (value instanceof CanvasApiError && [403, 404].includes(value.status)) {
				canvas = null;
				scene = null;
				error = 'Canvas unavailable.';
				unavailable = true;
			} else {
				canvas = null;
				scene = null;
				error = value instanceof Error ? value.message : 'Unable to load the embedded Canvas.';
			}
		}
	}

	async function resolveCardNames(nextScene: CanvasScene, requestId: number) {
		const references = await resolveCanvasCardReferences(worldId, nextScene);
		if (requestId !== sceneRequestId) return;
		cardNames = references.names;
		unavailableCardCount = references.unavailableCount;
		cardLookupErrorCount = references.lookupErrorCount;
		replaceVersion += 1;
	}

	function retryCardReferences() {
		if (!scene) return;
		cardLookupErrorCount = 0;
		void resolveCardNames(scene, ++sceneRequestId);
	}

	function selectCanvas(canvasId: string) {
		onchange?.({
			canvasId,
			viewMode,
			showTitle
		});
		void loadReference(canvasId);
	}

	function updateViewMode(value: 'interactive' | 'preview') {
		onchange?.({ canvasId: currentCanvasId, viewMode: value, showTitle });
	}

	function updateShowTitle(value: boolean) {
		onchange?.({ canvasId: currentCanvasId, viewMode, showTitle: value });
	}

	async function createAndSelect() {
		const trimmedName = name.trim();
		error = '';
		nameError = '';
		if (!trimmedName) {
			nameError = 'Enter a name for the new Canvas.';
			return;
		}
		if (trimmedName.length > 200) {
			nameError = 'Canvas names must be 200 characters or fewer.';
			return;
		}
		creating = true;
		try {
			if (pendingCreateName !== trimmedName) {
				pendingCreateName = trimmedName;
				createKey = generateUuid();
			}
			const result = await createCanvas(worldId, { name: trimmedName }, createKey);
			name = '';
			createKey = '';
			pendingCreateName = '';
			selectCanvas(result.data.id);
			await loadCanvases();
		} catch (value) {
			error = value instanceof Error ? value.message : 'Unable to create the Canvas.';
		} finally {
			creating = false;
		}
	}
</script>

{#if onchange}
	<div class="space-y-3">
		<div>
			<label for={`${id}-canvas`} class="block text-sm font-medium text-muted-foreground">
				Canvas reference
			</label>
			<select
				id={`${id}-canvas`}
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				value={currentCanvasId}
				{disabled}
				aria-invalid={errors['data.canvasId']?.length ? 'true' : undefined}
				aria-describedby={errors['data.canvasId']?.length ? `${id}-canvas-error` : undefined}
				onchange={(event) => selectCanvas(event.currentTarget.value)}
			>
				<option value="">Choose a Canvas</option>
				{#each canvases as item (item.id)}
					<option value={item.id}>{item.name}</option>
				{/each}
			</select>
			{#if errors['data.canvasId']?.length}
				<p id={`${id}-canvas-error`} class="mt-1 text-xs text-danger">
					{errors['data.canvasId'].join(' ')}
				</p>
			{/if}
		</div>
		<div class="flex flex-wrap gap-3">
			<label class="text-xs text-muted-foreground">
				Display
				<select
					class="rs-control ml-2 px-2 py-1 text-xs"
					value={viewMode}
					{disabled}
					onchange={(event) =>
						updateViewMode(event.currentTarget.value as 'interactive' | 'preview')}
				>
					<option value="interactive">Interactive</option>
					<option value="preview">Preview</option>
				</select>
			</label>
			<label class="inline-flex items-center gap-2 text-xs text-muted-foreground">
				<input
					type="checkbox"
					checked={showTitle}
					{disabled}
					onchange={(event) => updateShowTitle(event.currentTarget.checked)}
				/>
				Show title
			</label>
		</div>
		<form
			class="flex flex-wrap items-end gap-2"
			onsubmit={(event) => {
				event.preventDefault();
				void createAndSelect();
			}}
		>
			<div class="min-w-40 flex-1">
				<label for={`${id}-new-canvas`} class="block text-xs text-muted-foreground">
					Create a new Canvas
				</label>
				<input
					id={`${id}-new-canvas`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={name}
					maxlength="200"
					{disabled}
					aria-invalid={nameError ? 'true' : undefined}
					aria-describedby={nameError ? `${id}-new-canvas-error` : undefined}
				/>
				{#if nameError}<p id={`${id}-new-canvas-error`} class="mt-1 text-xs text-danger">
						{nameError}
					</p>{/if}
			</div>
			<button type="submit" class="rs-control px-3 py-2 text-sm" disabled={disabled || creating}>
				{creating ? 'Creating…' : 'Create Canvas'}
			</button>
		</form>
		{#if loading}<p role="status" class="text-xs text-muted-foreground">Loading Canvases…</p>{/if}
		{#if nextCursor}
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={loading}
				onclick={() => void loadCanvases(false)}
			>
				Load more Canvases
			</button>
		{/if}
		{#if error}
			<div role="alert" class="text-sm text-danger">
				<p>{error}</p>
				<button
					type="button"
					class="rs-control mt-2 px-3 py-1.5 text-xs"
					onclick={() => void loadCanvases()}
				>
					Retry
				</button>
			</div>
		{/if}
	</div>
{:else if currentCanvasId && canvas}
	<section
		class="rounded-md border border-border bg-surface-2 p-3"
		aria-label="Embedded Canvas preview"
	>
		{#if showTitle}<h3 class="text-sm font-medium text-foreground">{canvas.name}</h3>{/if}
		{#if canvas.description}<p class="mt-1 text-sm text-muted-foreground">
				{canvas.description}
			</p>{/if}
		<p class="mt-2 text-xs text-muted-foreground">
			{viewMode === 'interactive'
				? 'Interactive view · read-only here; edit in the Canvas workspace.'
				: 'Compact preview · read-only.'}
		</p>
		{#if scene}
			{#if unavailableCardCount > 0}
				<p role="status" class="mt-2 text-xs text-muted-foreground">
					Some Card references are unavailable in this World.
				</p>
			{/if}
			{#if cardLookupErrorCount > 0}
				<div role="alert" class="mt-2 text-xs text-danger">
					<p>Some Card names could not be refreshed. The references are kept generic.</p>
					<button type="button" class="rs-control mt-2 px-2 py-1" onclick={retryCardReferences}>
						Retry Card lookup
					</button>
				</div>
			{/if}
			<div
				class={viewMode === 'interactive' ? 'mt-3 h-[30rem]' : 'mt-3 h-52'}
				aria-label={viewMode === 'interactive'
					? 'Interactive Canvas scene'
					: 'Canvas scene preview'}
			>
				<CanvasSurface
					{worldId}
					{scene}
					{cardNames}
					{replaceVersion}
					readOnly={true}
					hideUi={viewMode === 'preview'}
					minHeight={viewMode === 'interactive' ? '30rem' : '13rem'}
				/>
			</div>
		{:else}
			<p role="status" class="mt-3 text-sm text-muted-foreground">Loading Canvas scene…</p>
		{/if}
		{#if error}
			<div role="alert" class="mt-2 text-xs text-danger">
				<p>{error}</p>
				<button
					type="button"
					class="rs-control mt-2 px-3 py-1.5"
					onclick={() => void loadReference(currentCanvasId)}
				>
					Retry Canvas preview
				</button>
			</div>
		{/if}
		<a
			class="rs-control mt-3 inline-flex px-3 py-1.5 text-xs"
			href={resolve('/worlds/[worldId]/canvases/[canvasId]', {
				worldId,
				canvasId: currentCanvasId
			})}
		>
			{viewMode === 'interactive' ? 'Open Canvas editor' : 'Open full Canvas'}
		</a>
	</section>
{:else if currentCanvasId}
	<p
		role={unavailable ? 'status' : error ? 'alert' : 'status'}
		class="rounded-md border border-border px-3 py-2 text-sm text-muted-foreground"
	>
		{error || 'Canvas unavailable.'} The document’s reference is retained.
		{#if error && !unavailable}
			<button
				type="button"
				class="rs-control ml-2 px-3 py-1.5 text-xs"
				onclick={() => void loadReference(currentCanvasId)}
			>
				Retry
			</button>
		{/if}
	</p>
{:else}
	<p class="rounded-md border border-border px-3 py-2 text-sm text-muted-foreground">
		Canvas unavailable. This document reference is preserved.
	</p>
{/if}
