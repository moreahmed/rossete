<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onDestroy, onMount } from 'svelte';
	import { SvelteMap, SvelteSet } from 'svelte/reactivity';
	import { CardApiError } from '#lib/api/cards.ts';
	import {
		deleteMedia,
		getMediaAsset,
		listMedia,
		listMediaTags,
		listMediaUsages,
		restoreMedia,
		updateMedia,
		type MediaAsset,
		type MediaTag,
		type MediaUsage,
		type UpdateMediaInput
	} from '#lib/api/media.ts';
	import { cardErrorText, type PageErrorState } from '#lib/cards/errors.ts';
	import Modal from '#lib/components/Modal.svelte';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import MediaUploader from '#lib/components/media/MediaUploader.svelte';
	import {
		formatByteSize,
		formatDimensions,
		isForbiddenMediaError,
		isMediaInUseError,
		isStaleMediaError,
		mapMediaFieldErrors,
		mediaErrorText,
		parseTagsInput,
		usageResourceLabel,
		usageRoleLabel,
		validateAssetName,
		validateTags
	} from '#lib/media/format.ts';
	import { invalidateMediaImage } from '#lib/media/image-cache.ts';
	import { formatWorldTimestamp } from '#lib/worlds/form.ts';

	let worldId = $derived(page.params.worldId ?? '');

	let items = $state<MediaAsset[]>([]);
	let nextCursor = $state<string | null>(null);
	let canManage = $state<boolean | null>(null);
	let loading = $state(true);
	let loadedOnce = $state(false);
	let loadingMore = $state(false);
	let listError = $state<PageErrorState | null>(null);
	let listSeq = 0;
	let listAbort: AbortController | null = null;

	let searchInput = $state('');
	let query = $state('');
	let selectedTags = new SvelteSet<string>();
	let usageFilter = $state<'' | 'used' | 'unused'>('');
	let viewMode = $state<'active' | 'deleted'>('active');

	let tags = $state<MediaTag[]>([]);
	let tagsLoading = $state(false);
	let tagsError = $state<string | null>(null);
	let tagsSeq = 0;
	let tagsAbort: AbortController | null = null;

	let selectedId = $state<string | null>(null);
	let detailAsset = $state<MediaAsset | null>(null);
	let detailEtag = $state<string | null>(null);
	let detailLoading = $state(false);
	let detailError = $state<string | null>(null);
	let detailSeq = 0;
	let detailAbort: AbortController | null = null;

	let usages = $state<MediaUsage[]>([]);
	let usagesNextCursor = $state<string | null>(null);
	let usagesLoading = $state(false);
	let usagesLoadingMore = $state(false);
	let usagesError = $state<string | null>(null);
	let usagesSeq = 0;
	let usagesAbort: AbortController | null = null;

	let editName = $state('');
	let editTagsInput = $state('');
	let editFieldErrors = $state<Record<string, string>>({});
	let editGeneralError = $state<string | null>(null);
	let editConflict = $state(false);
	let editSaving = $state(false);
	let editSuccess = $state<string | null>(null);

	let galleryNotice = $state<string | null>(null);
	let detailNotice = $state<string | null>(null);
	let removeDialogOpen = $state(false);
	let removeBusy = $state(false);
	let removeError = $state<string | null>(null);
	let removeInUse = $state(false);
	let removeStale = $state(false);
	let restoreBusy = $state(false);
	let restoreError = $state<string | null>(null);
	let restoreStale = $state(false);

	let online = $state(true);
	let loadedWorldId = '';

	let hasFilters = $derived(Boolean(query || selectedTags.size > 0 || usageFilter));
	let parsedTags = $derived(parseTagsInput(editTagsInput));
	let tagChoices = $derived.by(() => {
		const map = new SvelteMap<string, MediaTag>();
		for (const tag of tags) map.set(tag.tag, tag);
		for (const tag of selectedTags) {
			if (!map.has(tag)) map.set(tag, { tag, count: 0 });
		}
		return [...map.values()].sort((left, right) => left.tag.localeCompare(right.tag));
	});
	let editDirty = $derived.by(() => {
		const asset = detailAsset;
		if (!asset) return false;
		if (editName.trim() !== asset.name) return true;
		if (parsedTags.length !== asset.tags.length) return true;
		return parsedTags.some((tag, index) => tag !== asset.tags[index]);
	});

	onMount(() => {
		online = navigator.onLine;
	});

	onDestroy(() => {
		listAbort?.abort();
		tagsAbort?.abort();
		detailAbort?.abort();
		usagesAbort?.abort();
	});

	afterNavigate(() => {
		const id = page.params.worldId ?? '';
		if (!id || id === loadedWorldId) return;
		loadedWorldId = id;
		resetForWorld();
		void loadMedia(true);
		void loadTags();
	});

	function resetForWorld() {
		listAbort?.abort();
		detailAbort?.abort();
		usagesAbort?.abort();
		tagsAbort?.abort();
		listSeq += 1;
		detailSeq += 1;
		usagesSeq += 1;
		tagsSeq += 1;
		items = [];
		nextCursor = null;
		canManage = null;
		loading = true;
		loadedOnce = false;
		loadingMore = false;
		listError = null;
		searchInput = '';
		query = '';
		selectedTags.clear();
		usageFilter = '';
		viewMode = 'active';
		tags = [];
		tagsLoading = false;
		tagsError = null;
		selectedId = null;
		detailAsset = null;
		detailEtag = null;
		detailLoading = false;
		detailError = null;
		usages = [];
		usagesNextCursor = null;
		usagesLoading = false;
		usagesError = null;
		galleryNotice = null;
		detailNotice = null;
		removeDialogOpen = false;
		removeBusy = false;
		removeError = null;
		removeInUse = false;
		removeStale = false;
		restoreBusy = false;
		restoreError = null;
		restoreStale = false;
	}

	function toListError(error: unknown, id: string): PageErrorState {
		if (error instanceof CardApiError) {
			let title = 'Unable to load media';
			if (error.status === 0) title = online ? 'Connection problem' : 'You are offline';
			else if (error.status === 401) title = 'Authentication required';
			else if (error.status === 403) title = 'Permission denied';
			else if (error.status === 404) title = 'World not found';
			else if (error.status === 503 || error.code === 'service_unavailable') {
				title = 'Media service temporarily unavailable';
			}
			return { title, message: cardErrorText(error), status: error.status };
		}
		return {
			title: 'Unable to load media',
			message: id ? 'An unexpected error occurred. Try again.' : 'Choose a World to load media.',
			status: 500
		};
	}

	async function loadMedia(reset = true) {
		if (!worldId) return;
		if (reset) {
			listAbort?.abort();
		} else if (!nextCursor || loadingMore) {
			return;
		}
		const controller = new AbortController();
		listAbort = controller;
		const seq = ++listSeq;
		if (reset) {
			loading = true;
			listError = null;
			items = [];
			nextCursor = null;
		} else {
			loadingMore = true;
			listError = null;
		}
		try {
			const result = await listMedia(
				worldId,
				{
					query: query || undefined,
					tag: [...selectedTags],
					usage: usageFilter || undefined,
					status: viewMode,
					cursor: reset ? undefined : (nextCursor ?? undefined),
					limit: 24
				},
				controller.signal
			);
			if (seq !== listSeq || controller.signal.aborted) return;
			if (reset) {
				items = result.page.items;
			} else {
				const existing = new Set(items.map((item) => item.id));
				items = [...items, ...result.page.items.filter((entry) => !existing.has(entry.id))];
			}
			nextCursor = result.page.nextCursor;
			if (result.capabilities.canManage !== null) {
				canManage = result.capabilities.canManage;
			}
			loadedOnce = true;
		} catch (error) {
			if (seq !== listSeq || controller.signal.aborted) return;
			if (reset) {
				items = [];
				nextCursor = null;
			}
			listError = toListError(error, worldId);
		} finally {
			if (seq === listSeq) {
				loading = false;
				loadingMore = false;
			}
		}
	}

	async function loadTags() {
		if (!worldId) return;
		tagsAbort?.abort();
		const controller = new AbortController();
		tagsAbort = controller;
		const seq = ++tagsSeq;
		tagsLoading = true;
		tagsError = null;
		try {
			const result = await listMediaTags(worldId, controller.signal);
			if (seq !== tagsSeq || controller.signal.aborted) return;
			tags = result.items;
		} catch (error) {
			if (seq !== tagsSeq || controller.signal.aborted) return;
			tagsError = mediaErrorText(error);
		} finally {
			if (seq === tagsSeq) tagsLoading = false;
		}
	}

	function applySearch() {
		query = searchInput.trim();
		void loadMedia(true);
	}

	function clearFilters() {
		searchInput = '';
		query = '';
		selectedTags.clear();
		usageFilter = '';
		void loadMedia(true);
	}

	function toggleTag(tag: string) {
		if (selectedTags.has(tag)) selectedTags.delete(tag);
		else selectedTags.add(tag);
		void loadMedia(true);
	}

	function setUsageFilter(value: '' | 'used' | 'unused') {
		usageFilter = value;
		void loadMedia(true);
	}

	function setViewMode(mode: 'active' | 'deleted') {
		if (viewMode === mode) return;
		viewMode = mode;
		closeDetail();
		galleryNotice = null;
		void loadMedia(true);
	}

	function resetEditFromAsset(asset: MediaAsset) {
		editName = asset.name;
		editTagsInput = asset.tags.join(', ');
		editFieldErrors = {};
		editGeneralError = null;
		editConflict = false;
		editSuccess = null;
	}

	function resetActionState() {
		detailNotice = null;
		removeDialogOpen = false;
		removeBusy = false;
		removeError = null;
		removeInUse = false;
		removeStale = false;
		restoreBusy = false;
		restoreError = null;
		restoreStale = false;
	}

	async function loadDetail(assetId: string | null = selectedId, resetDraft = true) {
		if (!assetId || !worldId) return;
		detailAbort?.abort();
		const controller = new AbortController();
		detailAbort = controller;
		const seq = ++detailSeq;
		detailLoading = true;
		detailError = null;
		try {
			const result = await getMediaAsset(worldId, assetId, controller.signal);
			if (seq !== detailSeq || controller.signal.aborted) return;
			detailAsset = result.asset;
			detailEtag = result.etag;
			if (result.capabilities.canManage !== null) {
				canManage = result.capabilities.canManage;
			}
			if (resetDraft) resetEditFromAsset(result.asset);
		} catch (error) {
			if (seq !== detailSeq || controller.signal.aborted) return;
			detailError = cardErrorText(error);
		} finally {
			if (seq === detailSeq) detailLoading = false;
		}
	}

	async function loadUsages(assetId: string | null = selectedId, append = false) {
		if (!assetId || !worldId) return;
		if (append) {
			if (!usagesNextCursor || usagesLoading || usagesLoadingMore) return;
		} else {
			usagesAbort?.abort();
		}
		const controller = new AbortController();
		usagesAbort = controller;
		const seq = ++usagesSeq;
		if (append) {
			usagesLoadingMore = true;
		} else {
			usagesLoading = true;
			usages = [];
			usagesNextCursor = null;
		}
		usagesError = null;
		try {
			const result = await listMediaUsages(
				worldId,
				assetId,
				{ cursor: append ? (usagesNextCursor ?? undefined) : undefined, limit: 50 },
				controller.signal
			);
			if (seq !== usagesSeq || controller.signal.aborted) return;
			usages = append ? [...usages, ...result.items] : result.items;
			usagesNextCursor = result.nextCursor;
		} catch (error) {
			if (seq !== usagesSeq || controller.signal.aborted) return;
			usagesError = mediaErrorText(error);
		} finally {
			if (seq === usagesSeq) {
				usagesLoading = false;
				usagesLoadingMore = false;
			}
		}
	}

	function openDetail(asset: MediaAsset) {
		if (selectedId === asset.id && detailAsset) return;
		selectedId = asset.id;
		detailAsset = asset;
		detailEtag = null;
		detailError = null;
		detailNotice = null;
		resetEditFromAsset(asset);
		resetActionState();
		detailNotice = null;
		void loadDetail(asset.id, true);
		void loadUsages(asset.id, false);
	}

	function closeDetail() {
		if (removeBusy) return;
		detailAbort?.abort();
		usagesAbort?.abort();
		detailSeq += 1;
		usagesSeq += 1;
		selectedId = null;
		detailAsset = null;
		detailEtag = null;
		detailLoading = false;
		detailError = null;
		usages = [];
		usagesNextCursor = null;
		usagesLoading = false;
		usagesError = null;
		removeDialogOpen = false;
		removeError = null;
		removeInUse = false;
		removeStale = false;
		restoreError = null;
		restoreStale = false;
		detailNotice = null;
	}

	async function reloadLatestDetail() {
		const assetId = selectedId;
		if (!assetId) return;
		restoreError = null;
		restoreStale = false;
		await loadDetail(assetId, true);
		if (!detailError) detailNotice = 'Loaded the latest image details.';
	}

	function validateEdit(): boolean {
		const errors: Record<string, string> = {};
		const nameError = validateAssetName(editName);
		if (nameError) errors.name = nameError;
		const tagsError = validateTags(parsedTags);
		if (tagsError) errors.tags = tagsError;
		editFieldErrors = errors;
		return Object.keys(errors).length === 0;
	}

	async function saveEdit() {
		const asset = detailAsset;
		if (!asset || editSaving || asset.status !== 'active') return;
		editSuccess = null;
		editGeneralError = null;
		editConflict = false;
		if (!validateEdit()) return;
		const patch: UpdateMediaInput = {};
		const nextName = editName.trim();
		if (nextName !== asset.name) patch.name = nextName;
		if (
			parsedTags.length !== asset.tags.length ||
			parsedTags.some((tag, index) => tag !== asset.tags[index])
		) {
			patch.tags = parsedTags;
		}
		if (Object.keys(patch).length === 0) return;
		editSaving = true;
		try {
			const result = await updateMedia(
				worldId,
				asset.id,
				patch,
				detailEtag ?? `"${asset.version}"`
			);
			if (selectedId !== asset.id) return;
			detailAsset = result.asset;
			detailEtag = result.etag ?? `"${result.asset.version}"`;
			if (result.capabilities.canManage !== null) {
				canManage = result.capabilities.canManage;
			}
			items = items.map((entry) => (entry.id === result.asset.id ? { ...result.asset } : entry));
			resetEditFromAsset(result.asset);
			editSuccess = 'Image details saved.';
			if (hasFilters) void loadMedia(true);
			void loadTags();
		} catch (error) {
			if (selectedId !== asset.id) return;
			if (isStaleMediaError(error)) {
				editConflict = true;
				editGeneralError =
					'This image changed elsewhere. Your edits are still here. Reload the latest version before saving again.';
			} else {
				const mapped = mapMediaFieldErrors(error);
				editFieldErrors = mapped.fields;
				const hasMappedFields = Object.keys(mapped.fields).length > 0;
				const unmapped = mapped.unmapped.length > 0 ? mapped.unmapped.join(' ') : '';
				if (unmapped) {
					editGeneralError = unmapped;
				} else if (!hasMappedFields) {
					editGeneralError = mediaErrorText(error) || 'Unable to save image details.';
				} else {
					editGeneralError = null;
				}
				if (isForbiddenMediaError(error)) canManage = false;
			}
		} finally {
			editSaving = false;
		}
	}

	function openRemoveDialog() {
		removeDialogOpen = true;
		removeError = null;
		removeInUse = false;
		removeStale = false;
	}

	function closeRemoveDialog() {
		if (removeBusy) return;
		removeDialogOpen = false;
		removeError = null;
		removeInUse = false;
		removeStale = false;
	}

	async function confirmRemove() {
		const asset = detailAsset;
		if (!asset || removeBusy) return;
		removeBusy = true;
		removeError = null;
		removeStale = false;
		const confirmInUse = removeInUse;
		try {
			await deleteMedia(worldId, asset.id, detailEtag ?? `"${asset.version}"`, confirmInUse);
			invalidateMediaImage(worldId, asset.id);
			removeDialogOpen = false;
			removeInUse = false;
			closeDetail();
			galleryNotice = `Image "${asset.name}" removed. It can be restored from the Removed view.`;
			void loadMedia(true);
			void loadTags();
		} catch (error) {
			if (isMediaInUseError(error)) {
				removeInUse = true;
				removeError =
					'This image is still used. Confirm that you want to remove it anyway; existing references will show it as unavailable until restored.';
			} else if (isStaleMediaError(error)) {
				removeStale = true;
				removeError = 'This image changed elsewhere. Reload the latest version before removing it.';
			} else {
				removeError = mediaErrorText(error) || 'Unable to remove image.';
				if (isForbiddenMediaError(error)) canManage = false;
			}
		} finally {
			removeBusy = false;
		}
	}

	async function reloadAfterStaleRemove() {
		const assetId = selectedId;
		removeDialogOpen = false;
		removeError = null;
		removeStale = false;
		removeInUse = false;
		if (!assetId) return;
		await loadDetail(assetId, true);
		if (!detailError) detailNotice = 'Loaded the latest image details.';
	}

	async function restoreCurrent() {
		const asset = detailAsset;
		if (!asset || restoreBusy) return;
		restoreBusy = true;
		restoreError = null;
		restoreStale = false;
		detailNotice = null;
		try {
			const result = await restoreMedia(worldId, asset.id, detailEtag ?? `"${asset.version}"`);
			if (selectedId !== asset.id) return;
			detailAsset = result.asset;
			detailEtag = result.etag ?? `"${result.asset.version}"`;
			if (result.capabilities.canManage !== null) {
				canManage = result.capabilities.canManage;
			}
			resetEditFromAsset(result.asset);
			detailNotice = `Image "${result.asset.name}" restored.`;
			void loadMedia(true);
			void loadTags();
		} catch (error) {
			if (selectedId !== asset.id) return;
			if (isStaleMediaError(error)) {
				restoreStale = true;
				restoreError =
					'This image changed elsewhere. Reload the latest version before restoring it.';
			} else {
				restoreError = mediaErrorText(error) || 'Unable to restore image.';
				if (isForbiddenMediaError(error)) canManage = false;
			}
		} finally {
			restoreBusy = false;
		}
	}

	function handleUploaded(asset: MediaAsset) {
		galleryNotice = `Uploaded "${asset.name}".`;
		void loadMedia(true);
		void loadTags();
	}
</script>

<svelte:window ononline={() => (online = true)} onoffline={() => (online = false)} />

<svelte:head>
	<title>Media gallery · Rossete</title>
</svelte:head>

<div class={selectedId ? 'grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]' : 'space-y-6'}>
	<div class="space-y-6">
		<header class="flex flex-wrap items-start justify-between gap-4">
			<div class="max-w-3xl">
				<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
					<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
					<span aria-hidden="true"> / </span>
					<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">
						World
					</a>
					<span aria-hidden="true"> / </span>
					<span aria-current="page">Media</span>
				</nav>
				<p class="mt-2 text-xs font-semibold tracking-[0.18em] text-primary uppercase">World</p>
				<h1 class="mt-1 text-3xl font-semibold tracking-tight text-foreground">Media gallery</h1>
				<p class="mt-2 text-sm leading-6 text-muted-foreground">
					Browse, upload, and organize images shared across this World. Cards and future tools
					reference each image by its stable ID.
				</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<a
					href={resolve('/worlds/[worldId]', { worldId })}
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				>
					Back to World
				</a>
			</div>
		</header>

		{#if !online}
			<div
				role="status"
				class="rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
			>
				You are offline. Cached images may still be visible, but the media gallery cannot be
				refreshed.
			</div>
		{/if}

		{#if galleryNotice}
			<div
				role="status"
				class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
			>
				{galleryNotice}
			</div>
		{/if}

		{#if canManage === true}
			<section class="rs-panel p-4" aria-labelledby="media-upload-heading">
				<h2 id="media-upload-heading" class="text-sm font-semibold text-foreground">
					Upload images
				</h2>
				<div class="mt-3">
					<MediaUploader
						{worldId}
						canManage={true}
						inputId="media-gallery-upload"
						uploadButtonLabel="Upload images"
						onuploaded={handleUploaded}
					/>
				</div>
			</section>
		{:else if canManage === false}
			<p class="text-sm text-muted-foreground">
				You can browse and view images in this World. Uploading, editing, removing, and restoring
				images require Editor access or higher.
			</p>
		{/if}

		<section class="rs-panel space-y-4 p-4" aria-labelledby="media-filters-heading">
			<h2 id="media-filters-heading" class="sr-only">Media filters</h2>
			<div class="flex flex-wrap items-end gap-3">
				<form
					class="flex min-w-0 flex-1 flex-wrap items-end gap-2"
					onsubmit={(event) => {
						event.preventDefault();
						applySearch();
					}}
				>
					<div class="min-w-0 flex-1">
						<label for="media-search" class="block text-xs font-medium text-muted-foreground">
							Search by name
						</label>
						<input
							id="media-search"
							type="search"
							class="rs-control mt-1 w-full px-3 py-2 text-sm"
							placeholder="Search image names"
							bind:value={searchInput}
						/>
					</div>
					<button
						type="submit"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						Search
					</button>
				</form>

				<div>
					<label for="media-usage-filter" class="block text-xs font-medium text-muted-foreground">
						Usage filter
					</label>
					<select
						id="media-usage-filter"
						class="rs-control mt-1 px-2.5 py-2 text-xs"
						value={usageFilter}
						onchange={(event) =>
							setUsageFilter(event.currentTarget.value as '' | 'used' | 'unused')}
					>
						<option value="">All images</option>
						<option value="used">Used</option>
						<option value="unused">Unused</option>
					</select>
				</div>

				{#if canManage === true}
					<div
						class="inline-flex rounded-md border border-border bg-surface-2 p-0.5"
						role="group"
						aria-label="Gallery view"
					>
						<button
							type="button"
							class="min-h-8 rounded px-3 py-1 text-xs font-medium transition-colors {viewMode ===
							'active'
								? 'bg-surface-active text-foreground'
								: 'text-muted-foreground hover:text-foreground'}"
							aria-pressed={viewMode === 'active'}
							onclick={() => setViewMode('active')}
						>
							Active
						</button>
						<button
							type="button"
							class="min-h-8 rounded px-3 py-1 text-xs font-medium transition-colors {viewMode ===
							'deleted'
								? 'bg-surface-active text-foreground'
								: 'text-muted-foreground hover:text-foreground'}"
							aria-pressed={viewMode === 'deleted'}
							onclick={() => setViewMode('deleted')}
						>
							Removed
						</button>
					</div>
				{/if}
			</div>

			{#if tagsLoading}
				<p role="status" class="text-xs text-subtle">Loading tags…</p>
			{:else if tagsError}
				<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
					<span>Unable to load tags. {tagsError}</span>
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10"
						onclick={() => void loadTags()}
					>
						Retry tags
					</button>
				</div>
			{:else if tagChoices.length > 0}
				<fieldset class="space-y-2">
					<legend class="text-xs font-medium text-muted-foreground">Tags</legend>
					<div class="flex flex-wrap gap-1.5">
						{#each tagChoices as tag (tag.tag)}
							<button
								type="button"
								class="rounded-full border px-2.5 py-1 text-xs font-medium transition-colors {selectedTags.has(
									tag.tag
								)
									? 'border-primary/60 bg-primary-soft text-foreground'
									: 'border-border bg-surface-2 text-muted-foreground hover:bg-surface-hover hover:text-foreground'}"
								aria-pressed={selectedTags.has(tag.tag)}
								onclick={() => toggleTag(tag.tag)}
							>
								{tag.tag}{#if tag.count > 0}
									<span class="ml-1 text-subtle">({tag.count})</span>
								{/if}
							</button>
						{/each}
					</div>
				</fieldset>
			{/if}

			{#if hasFilters}
				<div class="flex flex-wrap items-center gap-2">
					<span class="text-xs text-muted-foreground">
						Showing {viewMode === 'deleted' ? 'removed' : 'active'} images
						{query ? `matching "${query}"` : ''}
						{selectedTags.size > 0 ? `with ${selectedTags.size} tag filter(s)` : ''}
						{usageFilter ? `(${usageFilter})` : ''}.
					</span>
					<button
						type="button"
						class="inline-flex min-h-8 items-center justify-center rounded-md px-2.5 py-1 text-xs font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground"
						onclick={clearFilters}
					>
						Clear filters
					</button>
				</div>
			{/if}
		</section>

		{#if loading}
			<div role="status" class="rs-panel space-y-3 p-6" aria-busy="true" aria-live="polite">
				<div class="h-4 w-1/3 animate-pulse rounded bg-surface-3"></div>
				<div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
					<div class="aspect-[4/3] animate-pulse rounded-lg bg-surface-2"></div>
					<div class="aspect-[4/3] animate-pulse rounded-lg bg-surface-2"></div>
					<div class="aspect-[4/3] animate-pulse rounded-lg bg-surface-2"></div>
				</div>
				<span class="sr-only">Loading media gallery…</span>
			</div>
		{:else if listError && items.length === 0}
			<div
				role="alert"
				class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
			>
				<div>
					<h2 class="text-lg font-semibold text-danger">{listError.title}</h2>
					<p class="mt-1 text-sm leading-6 text-muted-foreground">{listError.message}</p>
					{#if viewMode === 'deleted' && listError.status === 403}
						<p class="mt-1 text-sm leading-6 text-muted-foreground">
							Removed images are only visible to World members who can manage media.
						</p>
					{/if}
				</div>
				<div class="flex flex-wrap items-center gap-2">
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						onclick={() => void loadMedia(true)}
					>
						Retry
					</button>
					{#if viewMode === 'deleted'}
						<button
							type="button"
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
							onclick={() => setViewMode('active')}
						>
							View active images
						</button>
					{:else}
						<a
							href={resolve('/worlds/[worldId]', { worldId })}
							class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
						>
							Back to World
						</a>
					{/if}
				</div>
			</div>
		{:else if loadedOnce && items.length === 0}
			<div class="rs-panel space-y-3 p-6 text-center">
				{#if viewMode === 'deleted'}
					<h2 class="text-base font-semibold text-foreground">No removed images</h2>
					<p class="text-sm text-muted-foreground">
						Images you remove from the active gallery appear here and can be restored.
					</p>
				{:else if hasFilters}
					<h2 class="text-base font-semibold text-foreground">No images match your filters</h2>
					<p class="text-sm text-muted-foreground">
						Try a different name, tag, or usage filter to find the image you need.
					</p>
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
						onclick={clearFilters}
					>
						Clear filters
					</button>
				{:else}
					<h2 class="text-base font-semibold text-foreground">No media images yet</h2>
					<p class="text-sm text-muted-foreground">
						{canManage === true
							? 'Upload a JPEG, PNG, WebP, or GIF image to start building this World’s media gallery.'
							: 'No images have been added to this World yet.'}
					</p>
				{/if}
			</div>
		{:else if items.length > 0}
			{#if listError}
				<div
					role="alert"
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/40 bg-danger/10 px-4 py-3 text-sm text-danger"
				>
					<span>{listError.title}. {listError.message}</span>
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
						onclick={() => void loadMedia(true)}
					>
						Retry
					</button>
				</div>
			{/if}
			<ul class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3" aria-label="Media images">
				{#each items as asset (asset.id)}
					<li>
						<button
							type="button"
							class="group flex h-full w-full flex-col overflow-hidden rounded-lg border text-left transition-colors {selectedId ===
							asset.id
								? 'border-primary/70 bg-surface-active'
								: 'border-border bg-surface hover:bg-surface-hover'}"
							aria-pressed={selectedId === asset.id}
							onclick={() => openDetail(asset)}
						>
							<span
								class="flex aspect-[4/3] w-full items-center justify-center overflow-hidden border-b border-border bg-surface-2"
							>
								<MediaImage
									{worldId}
									mediaId={asset.id}
									alt={asset.name}
									imgClass="h-full w-full object-cover"
									fallbackClass="flex h-full w-full items-center justify-center p-3 text-center text-xs text-muted-foreground"
									fallbackText="Image unavailable"
								/>
							</span>
							<span class="flex flex-1 flex-col gap-1.5 p-3">
								<span class="flex items-start justify-between gap-2">
									<span class="min-w-0 truncate font-medium text-foreground">{asset.name}</span>
									{#if asset.status === 'deleted'}
										<span
											class="shrink-0 rounded-full border border-danger/40 bg-danger/15 px-2 py-0.5 text-[11px] font-medium text-danger"
										>
											Removed
										</span>
									{/if}
								</span>
								<span class="text-xs text-muted-foreground">
									{formatDimensions(asset.width, asset.height)} · {formatByteSize(asset.byteSize)}
								</span>
								{#if asset.tags.length > 0}
									<span class="flex flex-wrap gap-1">
										{#each asset.tags as tag (tag)}
											<span
												class="rounded-full border border-border bg-surface-2 px-2 py-0.5 text-[11px] text-muted-foreground"
											>
												{tag}
											</span>
										{/each}
									</span>
								{/if}
								<span class="text-[11px] text-subtle">
									{asset.usageCount > 0
										? `Used in ${asset.usageCount} visible ${asset.usageCount === 1 ? 'place' : 'places'}`
										: 'Not used in visible content'}
								</span>
							</span>
						</button>
					</li>
				{/each}
			</ul>
			{#if nextCursor}
				<div class="flex justify-center">
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loadingMore}
						onclick={() => void loadMedia(false)}
					>
						{loadingMore ? 'Loading more…' : 'Load more images'}
					</button>
				</div>
			{/if}
		{/if}
	</div>

	{#if selectedId}
		<aside
			class="rs-panel space-y-5 p-5 xl:sticky xl:top-20"
			aria-labelledby="media-detail-heading"
		>
			<div class="flex items-start justify-between gap-3">
				<div>
					<h2 id="media-detail-heading" class="text-base font-semibold text-foreground">
						Image details
					</h2>
					{#if detailAsset}
						<p class="mt-0.5 truncate text-xs text-muted-foreground">{detailAsset.name}</p>
					{/if}
				</div>
				<button
					type="button"
					class="rs-control px-2 py-1 text-xs text-muted-foreground hover:text-foreground"
					aria-label="Close details"
					onclick={closeDetail}
				>
					✕
				</button>
			</div>

			{#if detailNotice}
				<div
					role="status"
					class="rounded-md border border-border bg-surface-2 px-3 py-2 text-xs text-muted-foreground"
				>
					{detailNotice}
				</div>
			{/if}

			{#if detailLoading && !detailAsset}
				<p role="status" class="text-xs text-subtle">Loading image details…</p>
			{:else if detailError && !detailAsset}
				<div
					role="alert"
					class="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger"
				>
					<p>{detailError}</p>
					<button
						type="button"
						class="rs-control px-2.5 py-1.5 text-xs"
						onclick={() => void loadDetail(selectedId, true)}
					>
						Retry details
					</button>
				</div>
			{:else if detailAsset}
				<div
					class="relative flex aspect-video w-full items-center justify-center overflow-hidden rounded-lg border border-border bg-surface-2"
				>
					<MediaImage
						{worldId}
						mediaId={detailAsset.id}
						variant="original"
						alt={detailAsset.name}
						imgClass="max-h-full max-w-full object-contain"
						fallbackClass="flex h-full w-full items-center justify-center p-3 text-center text-xs text-muted-foreground"
						fallbackText="Image unavailable"
						retryable={true}
					/>
				</div>

				{#if detailLoading}
					<p role="status" class="text-xs text-subtle">Refreshing image details…</p>
				{/if}

				{#if detailError}
					<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
						<span>Unable to refresh image details. {detailError}</span>
						<button
							type="button"
							class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10"
							onclick={() => void loadDetail(selectedId, true)}
						>
							Retry details
						</button>
					</div>
				{/if}

				<div class="space-y-1">
					<div class="flex flex-wrap items-center gap-2">
						<h3 class="text-sm font-semibold break-all text-foreground">{detailAsset.name}</h3>
						{#if detailAsset.status === 'deleted'}
							<span
								class="rounded-full border border-danger/40 bg-danger/15 px-2 py-0.5 text-[11px] font-medium text-danger"
							>
								Removed
							</span>
						{/if}
					</div>
					<dl class="grid grid-cols-2 gap-x-4 gap-y-2 text-xs">
						<div>
							<dt class="text-muted-foreground">Dimensions</dt>
							<dd class="mt-0.5 text-foreground">
								{formatDimensions(detailAsset.width, detailAsset.height)}
							</dd>
						</div>
						<div>
							<dt class="text-muted-foreground">Size</dt>
							<dd class="mt-0.5 text-foreground">{formatByteSize(detailAsset.byteSize)}</dd>
						</div>
						<div>
							<dt class="text-muted-foreground">Type</dt>
							<dd class="mt-0.5 font-mono text-[11px] text-foreground">
								{detailAsset.mimeType}
							</dd>
						</div>
						<div>
							<dt class="text-muted-foreground">Original file</dt>
							<dd class="mt-0.5 truncate text-foreground" title={detailAsset.originalFilename}>
								{detailAsset.originalFilename}
							</dd>
						</div>
						<div>
							<dt class="text-muted-foreground">Updated</dt>
							<dd class="mt-0.5 text-foreground">
								{formatWorldTimestamp(detailAsset.updatedAt)}
							</dd>
						</div>
						<div>
							<dt class="text-muted-foreground">Version</dt>
							<dd class="mt-0.5 font-mono text-[11px] text-foreground">
								{detailAsset.version}
							</dd>
						</div>
					</dl>
				</div>

				{#if detailAsset.status === 'deleted'}
					<div class="space-y-3 rounded-md border border-border bg-surface-2 p-3">
						<p class="text-xs leading-5 text-muted-foreground">
							This image is removed. Existing references show it as unavailable until it is
							restored.
						</p>
						{#if canManage === true}
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
								disabled={restoreBusy}
								onclick={() => void restoreCurrent()}
							>
								{restoreBusy ? 'Restoring…' : 'Restore image'}
							</button>
						{/if}
						{#if restoreError}
							<div
								role="alert"
								class="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-xs text-danger"
							>
								<p>{restoreError}</p>
								{#if restoreStale}
									<button
										type="button"
										class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10"
										onclick={() => void reloadLatestDetail()}
									>
										Reload latest
									</button>
								{/if}
							</div>
						{/if}
					</div>
				{:else if canManage === true}
					<form
						class="space-y-3"
						novalidate
						onsubmit={(event) => {
							event.preventDefault();
							void saveEdit();
						}}
					>
						<div>
							<label
								for="media-detail-name"
								class="block text-xs font-medium text-muted-foreground"
							>
								Name
							</label>
							<input
								id="media-detail-name"
								type="text"
								maxlength="200"
								class="rs-control mt-1 w-full px-3 py-2 text-sm"
								value={editName}
								disabled={editSaving}
								aria-invalid={editFieldErrors.name ? 'true' : undefined}
								aria-describedby={editFieldErrors.name ? 'media-detail-name-error' : undefined}
								oninput={(event) => {
									editName = event.currentTarget.value;
									delete editFieldErrors.name;
									editSuccess = null;
								}}
							/>
							{#if editFieldErrors.name}
								<p id="media-detail-name-error" class="mt-1 text-xs text-danger">
									{editFieldErrors.name}
								</p>
							{/if}
						</div>
						<div>
							<label
								for="media-detail-tags"
								class="block text-xs font-medium text-muted-foreground"
							>
								Tags
							</label>
							<input
								id="media-detail-tags"
								type="text"
								class="rs-control mt-1 w-full px-3 py-2 text-sm"
								value={editTagsInput}
								disabled={editSaving}
								aria-invalid={editFieldErrors.tags ? 'true' : undefined}
								aria-describedby={editFieldErrors.tags
									? 'media-detail-tags-error media-detail-tags-help'
									: 'media-detail-tags-help'}
								oninput={(event) => {
									editTagsInput = event.currentTarget.value;
									delete editFieldErrors.tags;
									editSuccess = null;
								}}
							/>
							<p id="media-detail-tags-help" class="mt-1 text-xs text-subtle">
								Separate tags with commas. Up to 20 tags, each up to 50 characters; tags are
								normalized to lowercase.
							</p>
							{#if editFieldErrors.tags}
								<p id="media-detail-tags-error" class="mt-1 text-xs text-danger">
									{editFieldErrors.tags}
								</p>
							{/if}
						</div>

						{#if editConflict}
							<div
								role="alert"
								class="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-xs text-danger"
							>
								<p>{editGeneralError}</p>
								<button
									type="button"
									class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
									disabled={editSaving}
									onclick={() => void reloadLatestDetail()}
								>
									Reload latest
								</button>
							</div>
						{:else if editGeneralError}
							<div
								role="alert"
								class="rounded-md border border-danger/40 bg-danger/10 p-3 text-xs text-danger"
							>
								{editGeneralError}
							</div>
						{/if}

						{#if editSuccess}
							<p role="status" class="text-xs text-success">{editSuccess}</p>
						{/if}

						<div class="flex flex-wrap items-center gap-2">
							<button
								type="submit"
								class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:opacity-60"
								disabled={editSaving || !editDirty}
							>
								{editSaving ? 'Saving…' : 'Save changes'}
							</button>
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
								onclick={openRemoveDialog}
							>
								Remove image
							</button>
						</div>
					</form>
				{:else}
					<p class="text-xs text-muted-foreground">
						You have read-only access to this image. Uploading, editing, removing, and restoring
						require Editor access or higher.
					</p>
					{#if editGeneralError}
						<div
							role="alert"
							class="mt-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-xs text-danger"
						>
							{editGeneralError}
						</div>
					{/if}
				{/if}

				<div class="space-y-2 border-t border-border pt-4">
					<h3 class="text-xs font-semibold text-foreground">Used in</h3>
					{#if usagesLoading}
						<p role="status" class="text-xs text-subtle">Loading usages…</p>
					{:else if usagesError}
						<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
							<span>Unable to load usages. {usagesError}</span>
							<button
								type="button"
								class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10"
								onclick={() => void loadUsages(selectedId, false)}
							>
								Retry usages
							</button>
						</div>
					{:else if usages.length === 0}
						<p class="text-xs text-muted-foreground">
							Not used in any visible Cards or Card templates.
						</p>
					{:else}
						<ul class="space-y-2">
							{#each usages as usage (usage.resourceType + ':' + usage.resourceId + ':' + usage.role + ':' + (usage.blockId ?? ''))}
								<li>
									{#if usage.resourceType === 'cardTemplate'}
										<a
											href={resolve(
												`/worlds/[worldId]/cards/types?editTemplate=${encodeURIComponent(usage.resourceId)}`,
												{ worldId }
											)}
											class="block rounded-md border border-border bg-surface-2 px-3 py-2 text-xs text-foreground hover:bg-surface-hover"
										>
											<span class="block truncate font-medium">
												{usage.resourceName || `Untitled ${usageResourceLabel(usage.resourceType)}`}
											</span>
											<span class="mt-0.5 block text-muted-foreground">
												{usageResourceLabel(usage.resourceType)} · {usageRoleLabel(usage.role)}
											</span>
										</a>
									{:else}
										<a
											href={resolve('/worlds/[worldId]/cards/[cardId]', {
												worldId,
												cardId: usage.resourceId
											})}
											class="block rounded-md border border-border bg-surface-2 px-3 py-2 text-xs text-foreground hover:bg-surface-hover"
										>
											<span class="block truncate font-medium">
												{usage.resourceName || `Untitled ${usageResourceLabel(usage.resourceType)}`}
											</span>
											<span class="mt-0.5 block text-muted-foreground">
												{usageResourceLabel(usage.resourceType)} · {usageRoleLabel(usage.role)}
											</span>
										</a>
									{/if}
								</li>
							{/each}
						</ul>
						{#if usagesNextCursor}
							<button
								type="button"
								class="inline-flex min-h-8 items-center justify-center rounded-md border border-border px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
								disabled={usagesLoadingMore}
								onclick={() => void loadUsages(selectedId, true)}
							>
								{usagesLoadingMore ? 'Loading more…' : 'Load more usages'}
							</button>
						{/if}
					{/if}
				</div>
			{/if}
		</aside>
	{/if}
</div>

<Modal
	id="remove-media-dialog"
	open={removeDialogOpen}
	title="Remove image"
	description={detailAsset
		? `Remove "${detailAsset.name}" from the active gallery?`
		: 'Remove this image from the active gallery?'}
	onclose={closeRemoveDialog}
>
	<div class="space-y-4">
		<p class="text-sm leading-6 text-muted-foreground">
			Removed images are hidden from normal browsing and content pickers while their bytes are kept.
			You can restore this image later from the Removed view.
		</p>
		<div class="space-y-2">
			<h3 class="text-xs font-semibold text-foreground">Visible usages</h3>
			{#if usagesLoading}
				<p role="status" class="text-xs text-subtle">Loading usages…</p>
			{:else if usagesError}
				<div role="alert" class="text-xs text-danger">Unable to load usages. {usagesError}</div>
			{:else if usages.length === 0}
				<p class="text-xs text-muted-foreground">
					This image is not used in any visible Cards or Card templates.
				</p>
			{:else}
				<ul class="space-y-1.5">
					{#each usages as usage (usage.resourceType + ':' + usage.resourceId + ':' + usage.role + ':' + (usage.blockId ?? ''))}
						<li class="text-xs text-muted-foreground">
							<span class="font-medium text-foreground">
								{usage.resourceName || `Untitled ${usageResourceLabel(usage.resourceType)}`}
							</span>
							· {usageResourceLabel(usage.resourceType)} · {usageRoleLabel(usage.role)}
						</li>
					{/each}
				</ul>
				<p class="text-xs text-subtle">The image may also be used in content you cannot view.</p>
			{/if}
		</div>

		{#if removeInUse}
			<p class="text-xs leading-5 text-warning">
				The server reported that this image is still in use. Choose "Remove anyway" to confirm;
				affected references will show the image as unavailable until it is restored.
			</p>
		{/if}

		{#if removeError}
			<div
				role="alert"
				class="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-xs text-danger"
			>
				<p>{removeError}</p>
				{#if removeStale}
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
						disabled={removeBusy}
						onclick={() => void reloadAfterStaleRemove()}
					>
						Reload latest
					</button>
				{/if}
			</div>
		{/if}
	</div>

	{#snippet footer()}
		<button
			type="button"
			class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
			disabled={removeBusy}
			onclick={closeRemoveDialog}
		>
			Cancel
		</button>
		<button
			type="button"
			class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
			disabled={removeBusy || removeStale}
			onclick={() => void confirmRemove()}
		>
			{removeBusy ? 'Removing…' : removeInUse ? 'Remove anyway' : 'Remove image'}
		</button>
	{/snippet}
</Modal>
