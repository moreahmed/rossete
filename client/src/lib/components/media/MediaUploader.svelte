<script lang="ts">
	import { onDestroy } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { generateUuid } from '#lib/api/cards.ts';
	import { uploadMedia, type MediaAsset } from '#lib/api/media.ts';
	import { MEDIA_ACCEPT, mediaErrorText, validateUploadFile } from '#lib/media/format.ts';

	interface Props {
		worldId: string;
		canManage: boolean;
		inputId?: string;
		multiple?: boolean;
		uploadButtonLabel?: string;
		disabled?: boolean;
		onuploaded?: (asset: MediaAsset, etag: string | null) => void;
	}

	interface UploadItem {
		id: string;
		file: File;
		idempotencyKey: string;
		status: 'pending' | 'uploading' | 'success' | 'error';
		progress: number;
		error: string | null;
		retryable: boolean;
		assetId: string | null;
		assetName: string | null;
	}

	let {
		worldId,
		canManage,
		inputId = 'media-upload-input',
		multiple = true,
		uploadButtonLabel = 'Upload image',
		disabled = false,
		onuploaded = undefined
	}: Props = $props();

	let items = $state<UploadItem[]>([]);
	let dragActive = $state(false);
	const controllers = new SvelteMap<string, AbortController>();

	let busy = $derived(items.some((item) => item.status === 'uploading'));
	let uploadable = $derived(
		items.some((item) => item.status === 'pending' || (item.status === 'error' && item.retryable))
	);
	let blocked = $derived(disabled || !canManage);

	function addFiles(fileList: FileList | File[] | null | undefined) {
		if (blocked || !fileList) return;
		const files = Array.from(fileList);
		if (files.length === 0) return;
		const next: UploadItem[] = [];
		for (const file of files) {
			const validation = validateUploadFile(file);
			next.push({
				id: generateUuid(),
				file,
				idempotencyKey: generateUuid(),
				status: validation ? 'error' : 'pending',
				progress: 0,
				error: validation,
				retryable: !validation,
				assetId: null,
				assetName: null
			});
		}
		items = [...items, ...(multiple ? next : next.slice(0, 1))];
	}

	function handleFileChange(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		addFiles(input.files);
		input.value = '';
	}

	function handleDragOver(event: DragEvent) {
		if (blocked) return;
		event.preventDefault();
		if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy';
		dragActive = true;
	}

	function handleDragLeave(event: DragEvent) {
		const current = event.currentTarget as HTMLElement;
		const related = event.relatedTarget as Node | null;
		if (!related || !current.contains(related)) dragActive = false;
	}

	function handleDrop(event: DragEvent) {
		event.preventDefault();
		dragActive = false;
		if (blocked) return;
		addFiles(event.dataTransfer?.files ?? null);
	}

	async function uploadItem(item: UploadItem) {
		if (blocked || item.status === 'uploading') return;
		if (!worldId) {
			item.status = 'error';
			item.retryable = true;
			item.error = 'Choose a World before uploading media.';
			return;
		}
		const controller = new AbortController();
		controllers.set(item.id, controller);
		item.status = 'uploading';
		item.progress = 0;
		item.error = null;
		try {
			const result = await uploadMedia(
				worldId,
				{
					file: item.file,
					idempotencyKey: item.idempotencyKey,
					onProgress: (progress) => {
						if (item.status === 'uploading') {
							item.progress = Math.min(100, Math.max(0, progress.percent));
						}
					}
				},
				controller.signal
			);
			if (controller.signal.aborted) return;
			item.status = 'success';
			item.progress = 100;
			item.assetId = result.asset.id;
			item.assetName = result.asset.name;
			item.retryable = false;
			onuploaded?.(result.asset, result.etag);
		} catch (error) {
			if (controller.signal.aborted) return;
			item.status = 'error';
			item.retryable = true;
			item.error = mediaErrorText(error) || 'Upload failed. Try again.';
		} finally {
			if (controllers.get(item.id) === controller) controllers.delete(item.id);
		}
	}

	async function uploadAll() {
		if (blocked || !uploadable) return;
		const candidates = items.filter(
			(item) => item.status === 'pending' || (item.status === 'error' && item.retryable)
		);
		await Promise.all(candidates.map((item) => uploadItem(item)));
	}

	function retryItem(item: UploadItem) {
		void uploadItem(item);
	}

	function removeItem(item: UploadItem) {
		controllers.get(item.id)?.abort();
		controllers.delete(item.id);
		items = items.filter((entry) => entry.id !== item.id);
	}

	function clearFinished() {
		items = items.filter((item) => item.status !== 'success');
	}

	onDestroy(() => {
		for (const controller of controllers.values()) controller.abort();
		controllers.clear();
	});
</script>

{#if canManage}
	<div class="space-y-3">
		<div
			class="rounded-lg border border-dashed p-3 transition-colors {dragActive
				? 'border-primary bg-primary-soft'
				: 'border-border bg-surface-2/60'}"
			role="group"
			aria-label="Upload media images"
			ondragover={handleDragOver}
			ondragleave={handleDragLeave}
			ondrop={handleDrop}
		>
			<label for={inputId} class="block text-xs font-medium text-muted-foreground">
				{multiple ? 'Choose images to upload' : 'Choose an image to upload'}
			</label>
			<input
				id={inputId}
				type="file"
				class="mt-1 block w-full text-xs text-muted-foreground file:mr-3 file:rounded-md file:border file:border-border file:bg-surface-2 file:px-3 file:py-1.5 file:text-xs file:font-medium file:text-foreground hover:file:bg-surface-hover disabled:opacity-60"
				accept={MEDIA_ACCEPT}
				{multiple}
				disabled={blocked || busy}
				onchange={handleFileChange}
			/>
			<p class="mt-1.5 text-xs text-subtle">
				Drag and drop images here, or choose files. JPEG, PNG, WebP, or GIF; up to 20 MiB and 40
				megapixels per image.
			</p>
			<div class="mt-2 flex flex-wrap items-center gap-2">
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={blocked || busy || !uploadable}
					onclick={() => void uploadAll()}
				>
					{uploadButtonLabel}
				</button>
				{#if items.some((item) => item.status === 'success')}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border px-3 py-2 text-xs font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground"
						onclick={clearFinished}
					>
						Clear completed
					</button>
				{/if}
				{#if busy}
					<p role="status" class="text-xs text-subtle">Uploading image…</p>
				{/if}
			</div>
		</div>

		{#if items.length > 0}
			<ul class="space-y-2" aria-label="Upload queue">
				{#each items as item (item.id)}
					<li class="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm">
						<div class="flex flex-wrap items-center justify-between gap-2">
							<span class="min-w-0 truncate font-medium text-foreground">{item.file.name}</span>
							<span class="text-xs text-muted-foreground">
								{#if item.status === 'pending'}
									Ready to upload
								{:else if item.status === 'uploading'}
									Uploading… {item.progress}%
								{:else if item.status === 'success'}
									Uploaded{item.assetName ? ` · ${item.assetName}` : ''}
								{:else}
									Failed
								{/if}
							</span>
						</div>
						{#if item.status === 'uploading' || item.status === 'pending'}
							<progress
								class="mt-2 h-1.5 w-full accent-[var(--rs-primary)]"
								max="100"
								value={item.progress}
								aria-label={`Upload progress for ${item.file.name}`}
							></progress>
						{/if}
						{#if item.error}
							<p role="alert" class="mt-1 text-xs text-danger">{item.error}</p>
						{/if}
						<div class="mt-2 flex flex-wrap items-center gap-2">
							{#if item.status === 'error' && item.retryable}
								<button
									type="button"
									class="rounded-md border border-border px-2 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
									disabled={blocked || busy}
									onclick={() => retryItem(item)}
								>
									Retry upload
								</button>
							{/if}
							{#if item.status !== 'uploading'}
								<button
									type="button"
									class="rounded-md border border-border px-2 py-1 text-xs font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground"
									onclick={() => removeItem(item)}
								>
									Remove from queue
								</button>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
{/if}
