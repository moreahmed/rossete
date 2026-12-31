<script lang="ts">
	import type { MediaVariant } from '#lib/api/media.ts';
	import { mediaErrorText } from '#lib/media/format.ts';
	import { loadMediaImage, revokeMediaImageUrl } from '#lib/media/image-cache.ts';

	interface Props {
		worldId: string;
		mediaId: string;
		alt: string;
		variant?: MediaVariant;
		etag?: string | null;
		imgClass?: string;
		imgStyle?: string;
		fallbackClass?: string;
		fallbackText?: string;
		loading?: 'eager' | 'lazy';
		retryable?: boolean;
		onload?: () => void;
		onerror?: (message: string) => void;
	}

	let {
		worldId,
		mediaId,
		alt,
		variant = 'thumbnail',
		etag = null,
		imgClass = '',
		imgStyle = undefined,
		fallbackClass = 'flex h-full w-full items-center justify-center p-2 text-center text-xs text-muted-foreground',
		fallbackText = 'Image unavailable',
		loading: imageLoading = 'lazy',
		retryable = false,
		onload = undefined,
		onerror = undefined
	}: Props = $props();

	let url = $state<string | null>(null);
	let loading = $state(false);
	let errorMessage = $state<string | null>(null);
	let retryNonce = $state(0);

	$effect(() => {
		const currentWorldId = worldId;
		const currentMediaId = mediaId;
		const currentVariant = variant;
		const currentEtag = etag ?? null;
		void retryNonce;

		if (!currentWorldId || !currentMediaId) {
			url = null;
			loading = false;
			errorMessage = null;
			return;
		}

		url = null;
		loading = true;
		errorMessage = null;
		let active = true;
		let createdUrl: string | null = null;
		const controller = new AbortController();

		void (async () => {
			try {
				const result = await loadMediaImage({
					worldId: currentWorldId,
					mediaId: currentMediaId,
					variant: currentVariant,
					etag: currentEtag,
					signal: controller.signal
				});
				if (!active || controller.signal.aborted) {
					revokeMediaImageUrl(result.url);
					return;
				}
				createdUrl = result.url;
				url = result.url;
				loading = false;
				onload?.();
			} catch (error) {
				if (!active || controller.signal.aborted) return;
				loading = false;
				errorMessage = mediaErrorText(error) || 'Image unavailable';
				onerror?.(errorMessage);
			}
		})();

		return () => {
			active = false;
			controller.abort();
			if (createdUrl) {
				revokeMediaImageUrl(createdUrl);
				createdUrl = null;
			}
		};
	});
</script>

{#if url}
	<img src={url} {alt} class={imgClass} style={imgStyle} loading={imageLoading} decoding="async" />
{:else if loading}
	<span
		class="flex h-full w-full items-center justify-center bg-surface-2"
		role="status"
		aria-label={`Loading ${alt}`}
	>
		<span class="sr-only">Loading {alt}…</span>
	</span>
{:else if errorMessage}
	<span class={fallbackClass} role="status">
		<span>
			{fallbackText}{#if errorMessage && fallbackText === 'Image unavailable'}. {errorMessage}{/if}
		</span>
		{#if retryable}
			<button
				type="button"
				class="ml-2 rounded-md border border-border px-2 py-0.5 text-xs font-medium text-foreground hover:bg-surface-hover"
				onclick={(event) => {
					event.preventDefault();
					event.stopPropagation();
					retryNonce += 1;
				}}
			>
				Retry image
			</button>
		{/if}
	</span>
{/if}
