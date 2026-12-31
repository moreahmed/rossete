<script lang="ts">
	import { getMedia, type MediaAsset } from '#lib/api/media.ts';
	import { cardErrorText } from '#lib/cards/errors.ts';
	import {
		normalizeCoverRotation,
		type CardFormValues,
		type CoverRotation
	} from '#lib/cards/form.ts';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import MediaPicker from '#lib/components/media/MediaPicker.svelte';

	interface Props {
		values: CardFormValues;
		errors?: Record<string, string>;
		worldId: string;
		disabled?: boolean;
	}

	let { values = $bindable(), errors = $bindable({}), worldId, disabled = false }: Props = $props();

	const rotations: CoverRotation[] = [0, 90, 180, 270];

	let previewAsset = $state<MediaAsset | null>(null);
	let previewLoading = $state(false);
	let previewError = $state<string | null>(null);
	let previewRetry = $state(0);

	let pickerOpen = $state(false);

	let previewRotation = $derived(normalizeCoverRotation(values.coverRotation));
	let cropRect = $derived.by(() => {
		if (!values.coverCropEnabled) return null;
		const clamp = (raw: string, fallback: number): number => {
			const parsed = Number(raw);
			if (!Number.isFinite(parsed)) return fallback;
			return Math.min(1, Math.max(0, parsed));
		};
		const x = clamp(values.coverCropX, 0);
		const y = clamp(values.coverCropY, 0);
		const width = clamp(values.coverCropWidth, 1);
		const height = clamp(values.coverCropHeight, 1);
		return {
			left: x * 100,
			top: y * 100,
			width: Math.max(0, Math.min(width, 1 - x)) * 100,
			height: Math.max(0, Math.min(height, 1 - y)) * 100
		};
	});

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((value): value is string => Boolean(value));
		return present.length > 0 ? present.join(' ') : undefined;
	}

	function resetCoverMetadata() {
		values.coverRotation = 0;
		values.coverCropEnabled = false;
		values.coverCropX = '0';
		values.coverCropY = '0';
		values.coverCropWidth = '1';
		values.coverCropHeight = '1';
	}

	function clearCoverErrors() {
		delete errors.coverMediaId;
		delete errors.coverImage;
		delete errors.coverRotation;
		for (const key of Object.keys(errors)) {
			if (key.startsWith('coverCrop')) delete errors[key];
		}
	}

	function setCoverRotation(value: string) {
		values.coverRotation = normalizeCoverRotation(Number(value));
	}

	function removeCover() {
		values.coverMediaId = '';
		resetCoverMetadata();
		clearCoverErrors();
		closePicker();
	}

	function openPicker() {
		if (disabled) return;
		pickerOpen = true;
	}

	function closePicker() {
		pickerOpen = false;
	}

	function selectAsset(asset: MediaAsset) {
		if (values.coverMediaId !== asset.id) {
			values.coverMediaId = asset.id;
			resetCoverMetadata();
			clearCoverErrors();
		} else {
			delete errors.coverMediaId;
			delete errors.coverImage;
		}
		closePicker();
	}

	$effect(() => {
		const mediaId = values.coverMediaId;
		const currentWorldId = worldId;
		void previewRetry;

		previewAsset = null;
		previewError = null;

		if (!mediaId || !currentWorldId) {
			previewLoading = false;
			return;
		}

		previewLoading = true;
		const controller = new AbortController();
		let active = true;

		void (async () => {
			try {
				const asset = await getMedia(currentWorldId, mediaId, controller.signal);
				if (!active || controller.signal.aborted) return;
				previewAsset = asset;
				previewLoading = false;
			} catch (error) {
				if (!active || controller.signal.aborted) return;
				previewError = cardErrorText(error);
				previewLoading = false;
			}
		})();

		return () => {
			active = false;
			controller.abort();
		};
	});
</script>

<div class="space-y-4">
	<div class="space-y-2">
		<div class="flex flex-wrap items-center gap-2">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				aria-describedby={describedBy(errors.coverMediaId && 'card-cover-media-error')}
				{disabled}
				onclick={openPicker}
			>
				{values.coverMediaId ? 'Replace cover image' : 'Choose cover image'}
			</button>
			{#if values.coverMediaId}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/40 bg-danger/10 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/20 disabled:opacity-60"
					{disabled}
					onclick={removeCover}
				>
					Remove cover image
				</button>
			{/if}
		</div>
		{#if errors.coverMediaId}
			<p id="card-cover-media-error" class="text-xs text-danger">{errors.coverMediaId}</p>
		{/if}
		{#if errors.coverImage}
			<p class="text-xs text-danger">{errors.coverImage}</p>
		{/if}

		{#if values.coverMediaId}
			<div class="space-y-2">
				<div
					class="relative mx-auto flex aspect-video w-full max-w-sm items-center justify-center overflow-hidden rounded-lg border border-border bg-surface-2"
				>
					{#key previewRetry}
						<MediaImage
							{worldId}
							mediaId={values.coverMediaId}
							variant="original"
							alt="Cover preview"
							imgClass="max-h-full max-w-full object-contain"
							imgStyle={`transform: rotate(${previewRotation}deg);`}
							fallbackClass="flex h-full w-full items-center justify-center p-3 text-center text-xs text-muted-foreground"
							retryable={true}
						/>
					{/key}
					{#if cropRect && previewAsset}
						<div
							class="pointer-events-none absolute border border-white/80"
							style={`left: ${cropRect.left}%; top: ${cropRect.top}%; width: ${cropRect.width}%; height: ${cropRect.height}%; box-shadow: 0 0 0 9999px rgba(0, 0, 0, 0.45);`}
						></div>
					{/if}
				</div>
				{#if previewLoading}
					<p role="status" class="text-xs text-subtle">Loading cover preview…</p>
				{:else if previewError}
					<div role="alert" class="flex flex-wrap items-center gap-2 text-xs text-danger">
						<span>Unable to load the cover preview. {previewError}</span>
						<button
							type="button"
							class="rounded-md border border-danger/50 px-2 py-0.5 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
							onclick={() => (previewRetry += 1)}
						>
							Retry preview
						</button>
					</div>
				{:else if previewAsset}
					<p class="text-xs text-muted-foreground">
						{previewAsset.name} · {previewAsset.width} × {previewAsset.height}
					</p>
				{/if}
			</div>
		{/if}
	</div>

	<div class="grid gap-4 sm:grid-cols-2">
		<div>
			<label for="card-cover-rotation" class="block text-xs font-medium text-muted-foreground">
				Cover rotation
			</label>
			<select
				id="card-cover-rotation"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				{disabled}
				value={values.coverRotation}
				onchange={(event) => setCoverRotation(event.currentTarget.value)}
				aria-invalid={errors.coverRotation ? 'true' : undefined}
				aria-describedby={describedBy(errors.coverRotation && 'card-cover-rotation-error')}
			>
				{#each rotations as rotation (rotation)}
					<option value={rotation}>{rotation}°</option>
				{/each}
			</select>
			{#if errors.coverRotation}
				<p id="card-cover-rotation-error" class="mt-1 text-xs text-danger">
					{errors.coverRotation}
				</p>
			{/if}
		</div>
	</div>

	<div>
		<label class="inline-flex items-center gap-2 text-sm text-foreground">
			<input
				type="checkbox"
				class="h-4 w-4 rounded border-border"
				{disabled}
				checked={values.coverCropEnabled}
				onchange={(event) => (values.coverCropEnabled = event.currentTarget.checked)}
			/>
			Add crop metadata
		</label>
		<p class="mt-1 text-xs text-subtle">
			Crop coordinates are normalized from 0 to 1. Width and height must be greater than 0 and must
			fit inside the image bounds.
		</p>
	</div>

	{#if values.coverCropEnabled}
		<div class="grid gap-4 sm:grid-cols-4">
			<div>
				<label for="card-crop-x" class="block text-xs font-medium text-muted-foreground">
					Crop X
				</label>
				<input
					id="card-crop-x"
					type="number"
					step="any"
					min="0"
					max="1"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					{disabled}
					value={values.coverCropX}
					oninput={(event) => (values.coverCropX = event.currentTarget.value)}
					aria-invalid={errors.coverCropX ? 'true' : undefined}
					aria-describedby={describedBy(errors.coverCropX && 'card-crop-x-error')}
				/>
				{#if errors.coverCropX}
					<p id="card-crop-x-error" class="mt-1 text-xs text-danger">{errors.coverCropX}</p>
				{/if}
			</div>
			<div>
				<label for="card-crop-y" class="block text-xs font-medium text-muted-foreground">
					Crop Y
				</label>
				<input
					id="card-crop-y"
					type="number"
					step="any"
					min="0"
					max="1"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					{disabled}
					value={values.coverCropY}
					oninput={(event) => (values.coverCropY = event.currentTarget.value)}
					aria-invalid={errors.coverCropY ? 'true' : undefined}
					aria-describedby={describedBy(errors.coverCropY && 'card-crop-y-error')}
				/>
				{#if errors.coverCropY}
					<p id="card-crop-y-error" class="mt-1 text-xs text-danger">{errors.coverCropY}</p>
				{/if}
			</div>
			<div>
				<label for="card-crop-width" class="block text-xs font-medium text-muted-foreground">
					Crop width
				</label>
				<input
					id="card-crop-width"
					type="number"
					step="any"
					min="0"
					max="1"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					{disabled}
					value={values.coverCropWidth}
					oninput={(event) => (values.coverCropWidth = event.currentTarget.value)}
					aria-invalid={errors.coverCropWidth ? 'true' : undefined}
					aria-describedby={describedBy(errors.coverCropWidth && 'card-crop-width-error')}
				/>
				{#if errors.coverCropWidth}
					<p id="card-crop-width-error" class="mt-1 text-xs text-danger">
						{errors.coverCropWidth}
					</p>
				{/if}
			</div>
			<div>
				<label for="card-crop-height" class="block text-xs font-medium text-muted-foreground">
					Crop height
				</label>
				<input
					id="card-crop-height"
					type="number"
					step="any"
					min="0"
					max="1"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					{disabled}
					value={values.coverCropHeight}
					oninput={(event) => (values.coverCropHeight = event.currentTarget.value)}
					aria-invalid={errors.coverCropHeight ? 'true' : undefined}
					aria-describedby={describedBy(errors.coverCropHeight && 'card-crop-height-error')}
				/>
				{#if errors.coverCropHeight}
					<p id="card-crop-height-error" class="mt-1 text-xs text-danger">
						{errors.coverCropHeight}
					</p>
				{/if}
			</div>
		</div>
	{/if}
</div>

{#if pickerOpen}
	<MediaPicker
		{worldId}
		open={pickerOpen}
		title="Choose cover image"
		description="Pick an existing World media image or upload a new image to use as the Card cover."
		idPrefix="cover-media"
		selectedId={values.coverMediaId}
		{disabled}
		onclose={closePicker}
		onselect={selectAsset}
	/>
{/if}
