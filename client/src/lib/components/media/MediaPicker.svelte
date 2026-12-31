<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { listMedia, listMediaTags, type MediaAsset, type MediaTag } from '#lib/api/media.ts';
	import { formatDimensions, mediaErrorText } from '#lib/media/format.ts';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import MediaUploader from '#lib/components/media/MediaUploader.svelte';
	import Modal from '#lib/components/Modal.svelte';

	interface Props {
		worldId: string;
		open: boolean;
		title?: string;
		description?: string;
		idPrefix?: string;
		selectedId?: string | null;
		disabled?: boolean;
		autoSelectOnUpload?: boolean;
		allowUpload?: boolean;
		onclose: () => void;
		onselect: (asset: MediaAsset) => void;
	}

	let {
		worldId,
		open,
		title = 'Choose media',
		description = 'Pick an existing World media image or upload a new image.',
		idPrefix = 'media-picker',
		selectedId = null,
		disabled = false,
		autoSelectOnUpload = true,
		allowUpload = true,
		onclose,
		onselect
	}: Props = $props();

	let mediaQuery = $state('');
	let mediaAssets = $state<MediaAsset[]>([]);
	let mediaLoading = $state(false);
	let mediaLoadingMore = $state(false);
	let mediaLoaded = $state(false);
	let mediaError = $state<string | null>(null);
	let mediaCanManage = $state<boolean | null>(null);
	let nextCursor = $state<string | null>(null);
	let mediaSeq = 0;
	let mediaAbort: AbortController | null = null;

	let usageFilter = $state<'' | 'used' | 'unused'>('');
	let tagsExpanded = $state(false);
	let tags = $state<MediaTag[]>([]);
	let tagsLoading = $state(false);
	let tagsLoaded = $state(false);
	let tagsError = $state<string | null>(null);
	let selectedTag = $state('');
	let tagsSeq = 0;
	let tagsAbort: AbortController | null = null;

	let activeSessionKey: string | null = null;

	function cancelRequests() {
		mediaAbort?.abort();
		mediaAbort = null;
		mediaSeq += 1;
		mediaLoading = false;
		mediaLoadingMore = false;
		tagsAbort?.abort();
		tagsAbort = null;
		tagsSeq += 1;
		tagsLoading = false;
	}

	$effect(() => {
		const isOpen = open;
		const currentWorldId = worldId;
		if (!isOpen) {
			activeSessionKey = null;
			untrack(cancelRequests);
			return;
		}
		if (!currentWorldId) {
			activeSessionKey = currentWorldId;
			untrack(() => {
				mediaAssets = [];
				mediaLoaded = true;
				mediaLoading = false;
				mediaError = 'Choose a World before selecting media.';
			});
			return;
		}
		if (activeSessionKey === currentWorldId) return;
		activeSessionKey = currentWorldId;
		untrack(() => {
			mediaQuery = '';
			usageFilter = '';
			tagsExpanded = false;
			tags = [];
			tagsLoading = false;
			tagsLoaded = false;
			tagsError = null;
			selectedTag = '';
			mediaAssets = [];
			nextCursor = null;
			mediaLoaded = false;
			mediaError = null;
			mediaCanManage = null;
			void loadMedia(true);
		});
	});

	async function loadMedia(reset = true) {
		if (!worldId) {
			mediaAssets = [];
			mediaError = 'Choose a World before selecting media.';
			mediaLoaded = true;
			mediaLoading = false;
			return;
		}
		mediaAbort?.abort();
		const controller = new AbortController();
		mediaAbort = controller;
		const seq = ++mediaSeq;
		if (reset) {
			mediaLoading = true;
			nextCursor = null;
		} else {
			if (!nextCursor) return;
			mediaLoadingMore = true;
		}
		mediaError = null;
		try {
			const result = await listMedia(
				worldId,
				{
					query: mediaQuery.trim() || undefined,
					tag: selectedTag ? [selectedTag] : undefined,
					usage: usageFilter || undefined,
					status: 'active',
					cursor: reset ? undefined : (nextCursor ?? undefined),
					limit: 50
				},
				controller.signal
			);
			if (seq !== mediaSeq || controller.signal.aborted) return;
			mediaAssets = reset ? result.page.items : [...mediaAssets, ...result.page.items];
			nextCursor = result.page.nextCursor;
			mediaCanManage = result.capabilities.canManage;
			mediaLoaded = true;
		} catch (error) {
			if (seq !== mediaSeq || controller.signal.aborted) return;
			if (reset) mediaAssets = [];
			mediaError = mediaErrorText(error);
			mediaLoaded = true;
		} finally {
			if (seq === mediaSeq) {
				mediaLoading = false;
				mediaLoadingMore = false;
			}
		}
	}

	async function loadTags() {
		if (!worldId || tagsLoading) return;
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
			tagsLoaded = true;
		} catch (error) {
			if (seq !== tagsSeq || controller.signal.aborted) return;
			tagsError = mediaErrorText(error);
		} finally {
			if (seq === tagsSeq) tagsLoading = false;
		}
	}

	function toggleTags() {
		tagsExpanded = !tagsExpanded;
		if (tagsExpanded && !tagsLoaded && !tagsLoading) void loadTags();
	}

	function selectAsset(asset: MediaAsset) {
		if (disabled) return;
		onselect(asset);
	}

	function handleUploaded(asset: MediaAsset) {
		if (autoSelectOnUpload) {
			onselect(asset);
		} else {
			void loadMedia(true);
		}
	}

	function clearFilters() {
		mediaQuery = '';
		usageFilter = '';
		selectedTag = '';
		void loadMedia(true);
	}

	onDestroy(() => {
		mediaAbort?.abort();
		tagsAbort?.abort();
	});

	let hasFilters = $derived(Boolean(mediaQuery.trim() || usageFilter || selectedTag));
</script>

<Modal id={`${idPrefix}-dialog`} {open} {title} {description} {onclose}>
	<div class="space-y-4">
		<form
			class="flex flex-wrap items-end gap-2"
			onsubmit={(event) => {
				event.preventDefault();
				void loadMedia(true);
			}}
		>
			<div class="min-w-0 flex-1">
				<label for={`${idPrefix}-search`} class="block text-xs font-medium text-muted-foreground">
					Search media
				</label>
				<input
					id={`${idPrefix}-search`}
					type="search"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={mediaQuery}
					{disabled}
				/>
			</div>
			<button
				type="submit"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				{disabled}
			>
				Search media
			</button>
		</form>

		<div class="flex flex-wrap items-end gap-2">
			<div>
				<label
					for={`${idPrefix}-usage-filter`}
					class="block text-xs font-medium text-muted-foreground"
				>
					Usage filter
				</label>
				<select
					id={`${idPrefix}-usage-filter`}
					class="rs-control mt-1 px-2.5 py-1.5 text-xs"
					value={usageFilter}
					{disabled}
					onchange={(event) => {
						usageFilter = event.currentTarget.value as '' | 'used' | 'unused';
						void loadMedia(true);
					}}
				>
					<option value="">All images</option>
					<option value="used">Used in Cards or templates</option>
					<option value="unused">Not used</option>
				</select>
			</div>
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-2 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				aria-expanded={tagsExpanded}
				aria-controls={`${idPrefix}-tag-filter-panel`}
				{disabled}
				onclick={toggleTags}
			>
				Filter by tag
			</button>
			{#if hasFilters}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md px-2.5 py-2 text-xs font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground disabled:opacity-60"
					{disabled}
					onclick={clearFilters}
				>
					Clear filters
				</button>
			{/if}
		</div>

		{#if tagsExpanded}
			<div id={`${idPrefix}-tag-filter-panel`} class="space-y-2">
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
				{:else if tagsLoaded && tags.length === 0}
					<p class="text-xs text-subtle">No tags have been added to active images yet.</p>
				{:else if tagsLoaded}
					<label
						for={`${idPrefix}-tag-filter`}
						class="block text-xs font-medium text-muted-foreground"
					>
						Tag filter
					</label>
					<select
						id={`${idPrefix}-tag-filter`}
						class="rs-control mt-1 w-full px-2.5 py-1.5 text-xs"
						value={selectedTag}
						{disabled}
						onchange={(event) => {
							selectedTag = event.currentTarget.value;
							void loadMedia(true);
						}}
					>
						<option value="">All tags</option>
						{#each tags as tag (tag.tag)}
							<option value={tag.tag}>{tag.tag} ({tag.count})</option>
						{/each}
					</select>
				{/if}
			</div>
		{/if}

		{#if mediaLoading}
			<p role="status" class="text-xs text-subtle">Loading media images…</p>
		{:else if mediaError && mediaAssets.length === 0}
			<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
				<span>Unable to load media images. {mediaError}</span>
				<button
					type="button"
					class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
					{disabled}
					onclick={() => void loadMedia(true)}
				>
					Retry media list
				</button>
			</div>
		{:else if mediaLoaded && mediaAssets.length === 0}
			<p class="text-sm text-muted-foreground">
				{hasFilters ? 'No media images match the current filters.' : 'No media images found yet.'}
			</p>
		{:else if mediaAssets.length > 0}
			<ul class="max-h-72 space-y-2 overflow-y-auto pr-1" aria-label="Media images">
				{#each mediaAssets as asset (asset.id)}
					<li>
						<button
							type="button"
							class="flex w-full flex-wrap items-center gap-3 rounded-md border border-border bg-surface-2 px-3 py-2 text-left text-sm text-foreground hover:bg-surface-hover disabled:opacity-60"
							aria-pressed={selectedId === asset.id}
							{disabled}
							onclick={() => selectAsset(asset)}
						>
							<span
								class="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-md border border-border bg-background"
							>
								<MediaImage
									{worldId}
									mediaId={asset.id}
									alt={asset.name}
									imgClass="h-full w-full object-cover"
									fallbackText="Unavailable"
								/>
							</span>
							<span class="min-w-0 flex-1">
								<span class="block truncate font-medium">{asset.name}</span>
								<span class="block text-xs text-muted-foreground">
									{formatDimensions(asset.width, asset.height)}
									{#if asset.tags.length > 0}
										· {asset.tags.join(', ')}
									{/if}
								</span>
							</span>
						</button>
					</li>
				{/each}
			</ul>
			{#if mediaError}
				<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
					<span>Unable to load more media images. {mediaError}</span>
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
						{disabled}
						onclick={() => void loadMedia(false)}
					>
						Retry media list
					</button>
				</div>
			{/if}
			{#if nextCursor}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={mediaLoadingMore || disabled}
					onclick={() => void loadMedia(false)}
				>
					{mediaLoadingMore ? 'Loading more…' : 'Load more images'}
				</button>
			{/if}
		{/if}

		{#if allowUpload && mediaCanManage === true}
			<div class="border-t border-border pt-4">
				<MediaUploader
					{worldId}
					canManage={true}
					inputId={`${idPrefix}-upload`}
					uploadButtonLabel="Upload image"
					{disabled}
					onuploaded={handleUploaded}
				/>
			</div>
		{/if}
	</div>
</Modal>
