<script lang="ts">
	import { getMedia, type MediaAsset } from '#lib/api/media.ts';
	import type { CoverImage } from '#lib/api/cards.ts';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import { mediaErrorText } from '#lib/media/format.ts';
	let {
		worldId,
		cover,
		asset = null
	}: { worldId: string; cover: CoverImage; asset?: MediaAsset | null } = $props();
	let resolved = $state<MediaAsset | null>(null);
	let error = $state<string | null>(null);
	let retry = $state(0);
	let metadata = $derived(asset ?? resolved);
	let crop = $derived.by(() => {
		const value = cover.crop;
		if (
			!value ||
			![value.x, value.y, value.width, value.height].every(Number.isFinite) ||
			value.x < 0 ||
			value.y < 0 ||
			value.width <= 0 ||
			value.height <= 0 ||
			value.x + value.width > 1 ||
			value.y + value.height > 1
		)
			return { x: 0, y: 0, width: 1, height: 1 };
		return value;
	});
	let ratio = $derived(
		((metadata?.width || 1) * crop.width) / ((metadata?.height || 1) * crop.height)
	);
	let rotation = $derived(cover.rotation ?? 0);
	let sideways = $derived(rotation === 90 || rotation === 270);
	$effect(() => {
		const id = cover.mediaId;
		const world = worldId;
		void retry;
		resolved = null;
		error = null;
		if (asset) return;
		const controller = new AbortController();
		void getMedia(world, id, controller.signal)
			.then((value) => {
				if (!controller.signal.aborted) resolved = value;
			})
			.catch((failure) => {
				if (!controller.signal.aborted) error = mediaErrorText(failure);
			});
		return () => controller.abort();
	});
</script>

{#if error}
	<div
		role="alert"
		class="rounded-lg border border-border bg-surface-2 p-3 text-sm text-muted-foreground"
	>
		Cover image unavailable. {error}
		<button type="button" class="rs-control ml-2 min-h-9 px-3 text-xs" onclick={() => (retry += 1)}>
			Retry cover image
		</button>
	</div>
{:else if metadata}
	<div
		class="relative w-full overflow-hidden rounded-lg border border-border bg-surface-2"
		style={`aspect-ratio: ${sideways ? 1 / ratio : ratio};`}
	>
		<div
			class="absolute overflow-hidden"
			style={`left: 50%; top: 50%; width: ${sideways ? ratio * 100 : 100}%; height: ${sideways ? 100 / ratio : 100}%; transform: translate(-50%, -50%) rotate(${rotation}deg);`}
		>
			<MediaImage
				{worldId}
				mediaId={cover.mediaId}
				variant="original"
				alt="Card cover"
				retryable={true}
				imgClass="absolute max-w-none"
				imgStyle={`width: ${100 / crop.width}%; height: ${100 / crop.height}%; left: ${(-100 * crop.x) / crop.width}%; top: ${(-100 * crop.y) / crop.height}%;`}
			/>
		</div>
	</div>
{:else}
	<p role="status" class="text-xs text-muted-foreground">Loading cover image...</p>
{/if}
