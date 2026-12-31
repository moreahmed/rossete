<script lang="ts">
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import MediaPicker from '#lib/components/media/MediaPicker.svelte';
	import type { MediaAsset } from '#lib/api/media.ts';
	import type { BlockInput, MediaBlockData } from '#lib/documents/content-blocks.ts';

	interface Props {
		id: string;
		worldId: string;
		data: BlockInput['data'];
		disabled?: boolean;
		errors?: Record<string, string[]>;
		onchange?: (data: BlockInput['data']) => void;
	}

	let { id, worldId, data, disabled = false, errors = {}, onchange }: Props = $props();
	let media = $derived(data as MediaBlockData);
	let pickerOpen = $state(false);

	const fields = [
		{ name: 'caption', label: 'Caption', limit: 2000 },
		{ name: 'altText', label: 'Alternative text', limit: 1000 }
	] as const;
</script>

{#snippet fieldError(name: string)}
	{#if errors[`data.${name}`]?.length}
		<p id={`${id}-${name}-error`} role="alert" class="text-sm text-danger">
			{errors[`data.${name}`].join(' ')}
		</p>
	{/if}
{/snippet}

{#if media.mediaId}
	<figure class="space-y-2">
		<MediaImage
			{worldId}
			mediaId={media.mediaId}
			alt={media.altText ?? ''}
			variant="original"
			imgClass="max-h-[32rem] max-w-full rounded-md object-contain"
			fallbackText="Media unavailable"
			retryable
		/>
		{#if media.caption && !onchange}
			<figcaption class="text-sm break-words whitespace-pre-wrap text-muted-foreground">
				{media.caption}
			</figcaption>
		{/if}
	</figure>
{/if}

{#if onchange}
	<div class="mt-2 space-y-2">
		<button
			type="button"
			class="rs-control px-3 py-2 text-sm"
			{disabled}
			aria-describedby={errors['data.mediaId']?.length ? `${id}-mediaId-error` : undefined}
			onclick={() => (pickerOpen = true)}
		>
			{media.mediaId ? 'Replace media' : 'Choose media'}
		</button>
		{@render fieldError('mediaId')}
		{#each fields as field (field.name)}
			<label class="block space-y-1 text-sm">
				<span>{field.label}</span>
				<input
					class="rs-control w-full px-3 py-2"
					value={media[field.name] ?? ''}
					{disabled}
					maxlength={field.limit}
					aria-invalid={!!errors[`data.${field.name}`]?.length}
					aria-describedby={errors[`data.${field.name}`]?.length
						? `${id}-${field.name}-error`
						: undefined}
					oninput={(event) => onchange?.({ ...media, [field.name]: event.currentTarget.value })}
				/>
			</label>
			{@render fieldError(field.name)}
		{/each}
	</div>
	<MediaPicker
		{worldId}
		open={pickerOpen}
		idPrefix={`${id}-media-picker`}
		description="Choose an existing image from this World."
		selectedId={media.mediaId}
		allowUpload={false}
		{disabled}
		onclose={() => (pickerOpen = false)}
		onselect={(asset: MediaAsset) => {
			onchange?.({ ...media, mediaId: asset.id });
			pickerOpen = false;
		}}
	/>
{/if}
