<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import {
		CanvasApiError,
		createCanvas,
		getCanvas,
		getCanvasScene,
		updateCanvas,
		type Canvas,
		type CanvasElement,
		type CanvasScene
	} from '#lib/api/canvases.ts';
	import { generateUuid, listCards, type Card } from '#lib/api/cards.ts';
	import type { MediaAsset } from '#lib/api/media.ts';
	import { resolveCanvasCardReferences } from '#lib/canvases/card-references.ts';
	import CanvasSurface from '#lib/components/canvases/CanvasSurface.svelte';
	import MediaPicker from '#lib/components/media/MediaPicker.svelte';
	import SyncStatusIndicator from '#lib/components/sync/SyncStatusIndicator.svelte';
	import { CANVAS_SCENE_RESOURCE_TYPE, syncCoordinator, resourceKey } from '#lib/sync/index.ts';
	import { syncUi } from '#lib/sync/sync-state.svelte.ts';
	import { CANVAS_SCHEMA_VERSION, validateCanvasScene } from '#lib/canvases/scene.ts';
	import type { CanvasSurfaceController } from '#lib/canvases/canvas-surface.tsx';
	import Modal from '#lib/components/Modal.svelte';

	interface Props {
		accountId: string;
		worldId: string;
		canvasId: string;
	}

	let { accountId, worldId, canvasId }: Props = $props();
	let canvas = $state<Canvas | null>(null);
	let metadataEtag = $state<string | null>(null);
	let sceneEtag = $state<string | null>(null);
	let scene = $state<CanvasScene | null>(null);
	let cardNames = $state<Record<string, string>>({});
	let unavailableCardCount = $state(0);
	let cardLookupErrorCount = $state(0);
	let resolvingCardReferences = $state(false);
	let controller = $state<CanvasSurfaceController | null>(null);
	let loading = $state(true);
	let loadError = $state('');
	let error = $state('');
	let metadataError = $state('');
	let metadataNameError = $state('');
	let metadataDescriptionError = $state('');
	let savingMetadata = $state(false);
	let serverReadOnly = $state(false);
	let name = $state('');
	let description = $state('');
	let cardDialog = $state(false);
	let cardQuery = $state('');
	let cards = $state<Card[]>([]);
	let cardLoading = $state(false);
	let cardError = $state('');
	let cardNextCursor = $state<string | null>(null);
	let mediaDialog = $state(false);
	let duplicateKey = '';
	let loadSequence = 0;
	let cardReferenceSequence = 0;
	let sceneReplaceVersion = $state(0);

	const key = $derived(resourceKey(accountId, worldId, CANVAS_SCENE_RESOURCE_TYPE, canvasId));
	const saveStatus = $derived(
		syncUi.resourceStatus(accountId, worldId, CANVAS_SCENE_RESOURCE_TYPE, canvasId)
	);
	const writeDenied = $derived(
		serverReadOnly ||
			syncUi.snapshot.operations.some(
				(operation) => operation.resourceKey === key && operation.lastErrorStatus === 403
			)
	);
	const unsupportedElementCount = $derived(
		scene?.elements.filter(
			(element) =>
				!['card', 'image', 'text', 'shape', 'frame', 'draw'].includes(String(element.type))
		).length ?? 0
	);
	const editorReadOnly = $derived(
		writeDenied ||
			(scene !== null &&
				(scene.schemaVersion !== CANVAS_SCHEMA_VERSION || unsupportedElementCount > 0))
	);
	const unsupportedFieldErrors = $derived.by(() => {
		const operations = syncUi.snapshot.operations.filter(
			(operation) => operation.resourceKey === key && operation.lastFieldErrors
		);
		return operations.flatMap((operation) =>
			Object.entries(operation.lastFieldErrors ?? {})
				.filter(([field]) => !['elements', 'viewport'].includes(field))
				.flatMap(([field, messages]) => messages.map((message) => `${field}: ${message}`))
		);
	});

	onMount(() => {
		const unbind = syncUi.bind();
		void load();
		return unbind;
	});

	$effect(() => {
		controller?.setReadOnly(editorReadOnly);
	});

	async function load() {
		const requestId = ++loadSequence;
		loading = true;
		loadError = '';
		error = '';
		const snapshot = syncCoordinator().getSnapshot();
		const draft = snapshot.resources.find((resource) => resource.key === key);
		try {
			const [metadataResult, sceneResult] = await Promise.allSettled([
				getCanvas(worldId, canvasId),
				getCanvasScene(worldId, canvasId)
			]);
			if (metadataResult.status === 'fulfilled') {
				if (requestId !== loadSequence) return;
				canvas = metadataResult.value.data;
				metadataEtag = metadataResult.value.etag;
				name = metadataResult.value.data.name;
				description = metadataResult.value.data.description ?? '';
			} else {
				if (metadataResult.reason instanceof CanvasApiError && metadataResult.reason.status !== 0) {
					throw metadataResult.reason;
				}
				loadError = errorText(metadataResult.reason, 'Canvas details are temporarily unavailable.');
			}

			if (sceneResult.status === 'fulfilled') {
				if (requestId !== loadSequence) return;
				sceneEtag = sceneResult.value.etag;
				if (
					draft &&
					['local_pending', 'syncing', 'offline', 'conflict', 'blocked', 'error'].includes(
						draft.status
					) &&
					isCanvasScene(draft.localPayload)
				) {
					replaceDisplayedScene(draft.localPayload);
					if (draft.baseVersion !== sceneResult.value.etag) {
						loadError =
							'Your local draft is preserved, but the server scene has changed. Review the conflict controls before replacing either version.';
					}
				} else {
					replaceDisplayedScene(sceneResult.value.data);
				}
			} else if (draft && isCanvasScene(draft.localPayload)) {
				if (requestId !== loadSequence) return;
				replaceDisplayedScene(draft.localPayload);
				sceneEtag = draft.baseVersion;
				loadError =
					'The server is unavailable. This recovered local Canvas draft is editable and will remain on this device until it can sync.';
			} else {
				throw sceneResult.reason;
			}
		} catch (value) {
			if (requestId !== loadSequence) return;
			loadError = errorText(value, 'Unable to load this Canvas.');
			if (value instanceof CanvasApiError && [401, 403, 404].includes(value.status)) {
				canvas = null;
				replaceDisplayedScene(null);
			}
		} finally {
			if (requestId === loadSequence) {
				loading = false;
			}
		}
	}

	function replaceDisplayedScene(next: CanvasScene | null): void {
		scene = next;
		cardNames = {};
		unavailableCardCount = 0;
		cardLookupErrorCount = 0;
		resolvingCardReferences = false;
		const requestId = ++cardReferenceSequence;
		sceneReplaceVersion += 1;
		if (next) void resolveCardNames(next, requestId);
	}

	function retryCardReferences(): void {
		if (!scene) return;
		cardLookupErrorCount = 0;
		void resolveCardNames(scene, ++cardReferenceSequence);
	}

	async function resolveCardNames(next: CanvasScene, requestId: number): Promise<void> {
		const cardReferenceCount = new Set(
			next.elements
				.filter((element) => element.type === 'card')
				.map((element) => (element.card as { cardId?: unknown } | undefined)?.cardId)
				.filter((cardId): cardId is string => typeof cardId === 'string' && cardId.length > 0)
		).size;
		if (cardReferenceCount === 0) return;
		resolvingCardReferences = true;
		const resolved = await resolveCanvasCardReferences(worldId, next);
		if (requestId !== cardReferenceSequence || scene?.canvasId !== next.canvasId) return;
		cardNames = resolved.names;
		unavailableCardCount = resolved.unavailableCount;
		cardLookupErrorCount = resolved.lookupErrorCount;
		resolvingCardReferences = false;
		sceneReplaceVersion += 1;
	}

	function isCanvasScene(value: unknown): value is CanvasScene {
		return Boolean(
			value &&
			typeof value === 'object' &&
			Array.isArray((value as CanvasScene).elements) &&
			Array.isArray((value as CanvasScene).groups) &&
			(value as CanvasScene).canvasId === canvasId
		);
	}

	function errorText(value: unknown, fallback: string): string {
		return value instanceof Error ? value.message : fallback;
	}

	function valueAsString(value: unknown, fallback: string): string {
		return typeof value === 'string' ? value : fallback;
	}

	function elementLabel(element: CanvasElement): string {
		if (element.type === 'text') {
			const text = (element.text as { text?: unknown } | undefined)?.text;
			return `Text: ${valueAsString(text, 'Text')}`;
		}
		if (element.type === 'frame') {
			const title = (element.frame as { title?: unknown } | undefined)?.title;
			return `Frame: ${valueAsString(title, 'Section')}`;
		}
		if (element.type === 'card') {
			const cardId = (element.card as { cardId?: unknown } | undefined)?.cardId;
			return typeof cardId === 'string'
				? (cardNames[cardId] ?? 'Unavailable Card')
				: 'Unavailable Card';
		}
		if (element.type === 'image') return 'Media reference';
		if (element.type === 'draw') return 'Freehand drawing';
		if (element.type !== 'shape') return 'Unsupported Canvas element (read-only)';
		const kind = valueAsString(
			(element.shape as { shapeKind?: unknown } | undefined)?.shapeKind,
			'Shape'
		);
		return `${kind.charAt(0).toUpperCase()}${kind.slice(1)}`;
	}

	function setController(value: CanvasSurfaceController): void {
		controller = value;
	}

	async function onSceneChange(next: CanvasScene) {
		scene = next;
		if (editorReadOnly) return;
		const validation = validateCanvasScene(next);
		if (!accountId) {
			error = 'Your account could not be verified. The current in-memory draft is preserved.';
			return;
		}
		const current = syncCoordinator()
			.getSnapshot()
			.resources.find((resource) => resource.key === key);
		try {
			await syncCoordinator().queueLocalChange({
				accountId,
				worldId,
				resourceType: CANVAS_SCENE_RESOURCE_TYPE,
				resourceId: canvasId,
				operationType: 'replace-scene',
				payload: next,
				localPayload: next,
				baseVersion:
					current && current.status !== 'saved'
						? current.baseVersion
						: (sceneEtag ?? current?.baseVersion),
				debounceMs: 900,
				autoFlush: !validation,
				replaceExisting: true
			});
			syncUi.refresh();
			error = validation ?? '';
		} catch (value) {
			error = `${validation ? `${validation} ` : ''}${errorText(
				value,
				'Your edit remains visible, but it could not be stored as an offline draft. Keep this page open.'
			)}`;
		}
	}

	async function saveMetadata() {
		metadataError = '';
		metadataNameError = '';
		metadataDescriptionError = '';
		error = '';
		const trimmedName = name.trim();
		if (!trimmedName) {
			metadataNameError = 'Enter a Canvas name.';
			return;
		}
		if (trimmedName.length > 200) {
			metadataNameError = 'Canvas names must be 200 characters or fewer.';
			return;
		}
		if (description.length > 10_000) {
			metadataDescriptionError = 'Descriptions must be 10,000 characters or fewer.';
			return;
		}
		if (!metadataEtag) {
			metadataError = 'Canvas metadata is not available for saving yet.';
			return;
		}
		savingMetadata = true;
		try {
			const updated = await updateCanvas(
				worldId,
				canvasId,
				{ name: trimmedName, description: description || null },
				metadataEtag
			);
			canvas = updated.data;
			metadataEtag = updated.etag;
			name = updated.data.name;
			description = updated.data.description ?? '';
		} catch (value) {
			if (value instanceof CanvasApiError && value.status === 403) serverReadOnly = true;
			if (value instanceof CanvasApiError) {
				const mapped = ['name', 'description'].flatMap(
					(field) => value.fieldErrors[field]?.map((message) => `${field}: ${message}`) ?? []
				);
				metadataNameError = value.fieldErrors.name?.join(' ') ?? '';
				metadataDescriptionError = value.fieldErrors.description?.join(' ') ?? '';
				const unmapped = Object.entries(value.fieldErrors)
					.filter(([field]) => field !== 'name' && field !== 'description')
					.flatMap(([field, messages]) => messages.map((message) => `${field}: ${message}`));
				metadataError = [...mapped, ...unmapped].join(' ') || value.message;
			} else {
				metadataError = errorText(
					value,
					'Unable to save Canvas details. Your entered values are retained for retry.'
				);
			}
		} finally {
			savingMetadata = false;
		}
	}

	function insertCard(card: Card) {
		cardNames = { ...cardNames, [card.id]: card.name };
		controller?.addCard(card.id, card.name);
		cardDialog = false;
	}

	function insertMedia(asset: MediaAsset) {
		controller?.addImage(asset.id, asset.name);
		mediaDialog = false;
	}

	async function loadCards(reset = true) {
		if (reset) cardLoading = true;
		cardError = '';
		try {
			const result = await listCards(worldId, {
				query: cardQuery.trim(),
				cursor: reset ? undefined : (cardNextCursor ?? undefined),
				limit: 50
			});
			cards = reset
				? result.page.items.filter((card) => card.status === 'active')
				: [...cards, ...result.page.items.filter((card) => card.status === 'active')];
			cardNextCursor = result.page.nextCursor;
		} catch (value) {
			cardError = errorText(value, 'Unable to load visible same-World Cards.');
		} finally {
			cardLoading = false;
		}
	}

	function openCardPicker() {
		cardDialog = true;
		cardQuery = '';
		cards = [];
		cardNextCursor = null;
		void loadCards();
	}

	async function resolveConflict() {
		error = '';
		try {
			await syncCoordinator().applyLatestToOperation(key);
			syncUi.refresh();
		} catch (value) {
			error = errorText(
				value,
				'The draft could not be rebased. It remains available for recovery.'
			);
		}
	}

	async function useServerScene() {
		const confirmed = window.confirm(
			'Replace the local draft with the current server scene? This removes the local version from this device.'
		);
		if (!confirmed) return;
		try {
			await syncCoordinator().resolveUseServerVersion(key);
			serverReadOnly = false;
			syncUi.refresh();
			await load();
		} catch (value) {
			error = errorText(value, 'Unable to load the server version. The local draft is preserved.');
		}
	}

	async function duplicateDraft() {
		if (!scene || !canvas) return;
		error = '';
		duplicateKey ||= generateUuid();
		try {
			const created = await createCanvas(
				worldId,
				{ name: `${canvas.name} copy`.slice(0, 200), description: canvas.description },
				duplicateKey
			);
			const initial = await getCanvasScene(worldId, created.data.id);
			if (!initial.etag) throw new Error('The new Canvas scene did not include an ETag.');
			await syncCoordinator().queueLocalChange({
				accountId,
				worldId,
				resourceType: CANVAS_SCENE_RESOURCE_TYPE,
				resourceId: created.data.id,
				operationType: 'replace-scene',
				payload: { ...scene, canvasId: created.data.id, sceneVersion: initial.data.sceneVersion },
				localPayload: {
					...scene,
					canvasId: created.data.id,
					sceneVersion: initial.data.sceneVersion
				},
				baseVersion: initial.etag
			});
			syncUi.refresh();
			await goto(
				resolve('/worlds/[worldId]/canvases/[canvasId]', {
					worldId,
					canvasId: created.data.id
				})
			);
		} catch (value) {
			error = errorText(
				value,
				'Unable to duplicate the local draft. It remains available in this Canvas.'
			);
		}
	}

	function retrySync() {
		void syncCoordinator()
			.retryResource(key)
			.then(() => syncUi.refresh())
			.catch((value: unknown) => {
				error = errorText(value, 'Unable to retry Canvas synchronization.');
			});
	}

	function backToList() {
		void goto(resolve('/worlds/[worldId]/canvases', { worldId }));
	}
</script>

<svelte:head>
	<title>{canvas?.name ?? 'Canvas'} · Infinite Canvas · Rossete</title>
</svelte:head>

<div class="flex h-[calc(100vh-7rem)] min-h-[40rem] flex-col gap-3">
	<header class="flex flex-wrap items-center gap-3">
		<button type="button" class="rs-control px-3 py-1.5 text-sm" onclick={backToList}>
			Canvases
		</button>
		<div class="min-w-36 flex-1">
			<label class="sr-only" for="canvas-title">Canvas name</label>
			<input
				id="canvas-title"
				class="rs-control w-full border-transparent bg-transparent px-2 py-1 text-lg font-semibold"
				bind:value={name}
				maxlength="200"
				aria-invalid={metadataNameError ? 'true' : undefined}
				aria-describedby={metadataNameError ? 'canvas-name-error' : undefined}
			/>
			{#if metadataNameError}<p id="canvas-name-error" class="mt-1 text-xs text-danger">
					{metadataNameError}
				</p>{/if}
		</div>
		<button
			type="button"
			class="rs-control px-3 py-1.5 text-sm"
			disabled={savingMetadata || !metadataEtag || writeDenied}
			onclick={() => void saveMetadata()}
		>
			{savingMetadata ? 'Saving…' : 'Save details'}
		</button>
		{#if scene}
			<SyncStatusIndicator
				{accountId}
				{worldId}
				resourceType={CANVAS_SCENE_RESOURCE_TYPE}
				resourceId={canvasId}
			/>
		{/if}
	</header>

	{#if metadataError}
		<p role="alert" class="text-sm text-danger">{metadataError}</p>
	{/if}
	{#if writeDenied}
		<p
			role="alert"
			class="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
		>
			This Canvas is read-only for your account. Any existing local draft is preserved on this
			device.
		</p>
	{/if}
	{#if scene && (scene.schemaVersion !== CANVAS_SCHEMA_VERSION || unsupportedElementCount > 0)}
		<p
			role="status"
			class="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
		>
			This scene contains a newer schema or unsupported elements. They are shown as read-only and
			will be preserved without rewriting the scene.
		</p>
	{/if}
	<div class="flex items-end gap-3">
		<div class="min-w-48 flex-1">
			<label for="canvas-description" class="block text-xs text-muted-foreground">
				Description
			</label>
			<textarea
				id="canvas-description"
				class="rs-control mt-1 min-h-16 w-full px-3 py-2 text-sm"
				bind:value={description}
				maxlength="10000"
				aria-invalid={metadataDescriptionError ? 'true' : undefined}
				aria-describedby={metadataDescriptionError ? 'canvas-description-error' : undefined}
			></textarea>
			{#if metadataDescriptionError}<p
					id="canvas-description-error"
					class="mt-1 text-xs text-danger"
				>
					{metadataDescriptionError}
				</p>{/if}
		</div>
	</div>

	{#if loadError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
		>
			<span>{loadError}</span>
			<button type="button" class="rs-control px-3 py-1.5 text-xs" onclick={() => void load()}>
				Retry load
			</button>
		</div>
	{/if}
	{#if error}
		<p
			role="alert"
			class="rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger"
		>
			{error}
		</p>
	{/if}
	{#if unsupportedFieldErrors.length > 0}
		<div
			role="alert"
			class="rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger"
		>
			<p>The server reported scene fields that need attention:</p>
			<ul class="mt-1 list-inside list-disc">
				{#each unsupportedFieldErrors as fieldError, index (`${fieldError}-${index}`)}<li>
						{fieldError}
					</li>{/each}
			</ul>
		</div>
	{/if}

	{#if saveStatus.state === 'conflict'}
		<div
			role="alert"
			class="flex flex-wrap items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
		>
			<span>A newer scene exists. Your Canvas draft is preserved on this device.</span>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				onclick={() => void resolveConflict()}
			>
				Reapply draft to latest
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				onclick={() => void useServerScene()}
			>
				Use server scene
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				onclick={() => void duplicateDraft()}
			>
				Duplicate as new Canvas
			</button>
		</div>
	{:else if saveStatus.state === 'offline' || saveStatus.state === 'error' || saveStatus.state === 'blocked'}
		<div
			role={saveStatus.state === 'blocked' ? 'alert' : 'status'}
			class="flex flex-wrap items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-sm text-warning"
		>
			<span>{saveStatus.message} Your local draft is retained.</span>
			<button type="button" class="rs-control px-3 py-1.5 text-xs" onclick={retrySync}>
				Retry save
			</button>
		</div>
	{/if}

	{#if loading && !scene}
		<div role="status" class="rs-panel flex-1 p-6 text-sm text-muted-foreground" aria-busy="true">
			Loading Canvas…
		</div>
	{:else if scene}
		<div class="flex flex-wrap items-center gap-2">
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.addText()}
			>
				Add text
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.addShape()}
			>
				Add rectangle
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.addEllipse()}
			>
				Add ellipse
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.addLine()}
			>
				Add line
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.addFrame()}
			>
				Add frame
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.activateDraw()}
			>
				Draw freehand
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.groupSelected()}
			>
				Group selected
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => controller?.ungroupSelected()}
			>
				Ungroup selected
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={openCardPicker}
			>
				Add Card reference
			</button>
			<button
				type="button"
				class="rs-control px-3 py-1.5 text-xs"
				disabled={editorReadOnly}
				onclick={() => (mediaDialog = true)}
			>
				Add media reference
			</button>
		</div>
		<div class="grid min-h-0 flex-1 grid-cols-1 gap-2 lg:grid-cols-[minmax(0,1fr)_15rem]">
			<section
				class="min-h-0 overflow-hidden rounded-lg border border-border"
				aria-label="Canvas workspace"
			>
				<CanvasSurface
					{worldId}
					{scene}
					{cardNames}
					replaceVersion={sceneReplaceVersion}
					readOnly={editorReadOnly}
					onchange={onSceneChange}
					onready={setController}
				/>
			</section>
			<aside
				class="max-h-48 overflow-y-auto rounded-lg border border-border bg-surface p-3 lg:max-h-none"
				aria-label="Canvas elements"
			>
				<h2 class="text-xs font-semibold text-muted-foreground">
					Elements ({scene.elements.length})
				</h2>
				{#if resolvingCardReferences}
					<p role="status" class="mt-2 text-xs text-muted-foreground">
						Resolving Card references from this World…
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
				{#if unavailableCardCount > 0}
					<p role="status" class="mt-2 text-xs text-muted-foreground">
						Some Card references are unavailable in this World.
					</p>
				{/if}
				{#if scene.elements.length === 0}
					<p class="mt-2 text-xs text-muted-foreground">
						This Canvas is empty. Add a text note, shape, frame, Card, or media reference.
					</p>
				{:else}
					<ul class="mt-2 space-y-1">
						{#each scene.elements as element (element.id)}
							<li>
								<button
									type="button"
									class="w-full truncate rounded px-2 py-1.5 text-left text-xs text-foreground hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus"
									onclick={() => controller?.selectElement(element.id)}
								>
									{elementLabel(element)}
								</button>
							</li>
						{/each}
					</ul>
				{/if}
			</aside>
		</div>
	{:else}
		<div class="rs-panel flex-1 p-6">
			<p class="text-sm text-muted-foreground">
				This Canvas could not be opened. Your local draft has not been cleared.
			</p>
			<button type="button" class="rs-control mt-3 px-3 py-1.5 text-sm" onclick={() => void load()}>
				Retry
			</button>
		</div>
	{/if}
</div>

<Modal
	id="canvas-card-picker"
	open={cardDialog}
	title="Add a Card reference"
	description="Choose a visible Card from this World. The Canvas stores its stable Card ID, not a copy."
	onclose={() => (cardDialog = false)}
>
	<form
		class="flex gap-2"
		onsubmit={(event) => {
			event.preventDefault();
			void loadCards();
		}}
	>
		<label class="sr-only" for="canvas-card-search">Search Cards</label>
		<input
			id="canvas-card-search"
			type="search"
			class="rs-control min-w-0 flex-1 px-3 py-2 text-sm"
			bind:value={cardQuery}
		/>
		<button type="submit" class="rs-control px-3 py-2 text-xs" disabled={cardLoading}>
			Search
		</button>
	</form>
	{#if cardError}
		<div role="alert" class="mt-3 text-sm text-danger">
			<p>{cardError}</p>
			<button
				type="button"
				class="rs-control mt-2 px-3 py-1.5 text-xs"
				onclick={() => void loadCards()}
			>
				Retry Card search
			</button>
		</div>
	{:else if cardLoading}
		<p role="status" class="mt-3 text-sm text-muted-foreground">Loading visible Cards…</p>
	{:else if cards.length === 0}
		<p class="mt-3 text-sm text-muted-foreground">No visible Cards match this search.</p>
	{:else}
		<ul class="mt-3 max-h-72 space-y-1 overflow-y-auto">
			{#each cards as card (card.id)}
				<li>
					<button
						type="button"
						class="w-full rounded border border-border px-3 py-2 text-left text-sm hover:bg-surface-hover"
						onclick={() => insertCard(card)}
					>
						{card.name}
					</button>
				</li>
			{/each}
		</ul>
	{/if}
	{#if cardNextCursor}
		<button
			type="button"
			class="rs-control mt-3 px-3 py-1.5 text-xs"
			disabled={cardLoading}
			onclick={() => void loadCards(false)}
		>
			Load more Cards
		</button>
	{/if}
</Modal>

<MediaPicker
	{worldId}
	open={mediaDialog}
	title="Add a media reference"
	description="Choose an image from this World. The Canvas stores its stable media ID, not image bytes."
	idPrefix="canvas-media-picker"
	onclose={() => (mediaDialog = false)}
	onselect={insertMedia}
/>
