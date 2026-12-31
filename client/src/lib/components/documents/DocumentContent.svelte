<script lang="ts">
	import { onMount } from 'svelte';
	import { createQuery, QueryClient } from '@tanstack/svelte-query';
	import { generateUuid } from '#lib/api/cards.ts';
	import { documentBlocksApi } from '#lib/api/content-blocks.ts';
	import { DocumentApiError } from '#lib/api/documents.ts';
	import { blockDrafts, type BlockDraft } from '#lib/documents/block-drafts.ts';
	import {
		blockProviders,
		blockTypes,
		providerFor,
		type BlockType
	} from '#lib/documents/block-providers.ts';
	import type { BlockInput, ContentBlock } from '#lib/documents/content-blocks.ts';

	interface Props {
		accountId: string;
		worldId: string;
		documentId: string;
		canWrite: boolean;
	}

	let { accountId, worldId, documentId, canWrite }: Props = $props();
	const client = new QueryClient();
	let key = $derived(['document-content', accountId, worldId, documentId] as const);
	let storageKey = $derived(JSON.stringify(key));
	let api = $derived(documentBlocksApi(worldId, documentId));
	const blocks = createQuery(
		() => ({
			queryKey: key,
			queryFn: ({ signal }) => api.list(signal),
			enabled: typeof window !== 'undefined',
			networkMode: 'always',
			retry: false,
			refetchOnWindowFocus: false,
			refetchOnReconnect: false
		}),
		() => client
	);

	let draft = $state.raw<BlockDraft>();
	let draftLoading = $state(true);
	let storageError = $state('');
	let operationError = $state('');
	let fieldErrors = $state.raw<Record<string, string[]>>({});
	let busy = $state(false);
	let removeId = $state<string>();
	let notice = $state('');
	let draftProvider = $derived(draft && blockProviders[draft.input.type]);
	let target = $derived(blocks.data?.items.find((block) => block.id === draft?.blockId));
	let canUpdateTarget = $derived(
		!!target && !!providerFor(target) && target.type === draft?.input.type
	);
	let conflict = $derived(
		!!draft &&
			!!blocks.data &&
			(draft.baseEtag !== blocks.data.etag || (!!draft.blockId && !canUpdateTarget))
	);
	let locked = $derived(!canWrite || busy || blocks.isFetching || blocks.isError);
	let generalErrors = $derived(
		Object.entries(fieldErrors)
			.filter(([name]) => !draftProvider?.fields.includes(name))
			.flatMap(([, messages]) => messages)
	);

	onMount(() => {
		void restoreDraft();
	});

	async function restoreDraft() {
		try {
			draft = await blockDrafts().get(storageKey);
			if (draft) notice = 'Local draft restored.';
			storageError = '';
		} catch {
			storageError = 'Local drafts could not be loaded.';
		} finally {
			draftLoading = false;
		}
	}

	async function storeDraft(value: BlockDraft) {
		draft = value;
		try {
			await blockDrafts().put(value);
			storageError = '';
		} catch {
			storageError =
				'This draft could not be stored on this device. Keep this page open until you save.';
		}
	}

	async function clearDraft() {
		draft = undefined;
		fieldErrors = {};
		try {
			await blockDrafts().delete(storageKey);
			storageError = '';
		} catch {
			storageError =
				'The local copy could not be cleared. It may reappear when you reopen the document.';
		}
	}

	function begin(type: BlockType, block?: ContentBlock) {
		if (!blocks.data || locked || draft || draftLoading) return;
		const input = block
			? ({ type, schemaVersion: 1, data: block.data } as BlockInput)
			: blockProviders[type].empty();
		operationError = '';
		fieldErrors = {};
		removeId = undefined;
		notice = '';
		void storeDraft({
			key: storageKey,
			blockId: block?.id ?? null,
			baseEtag: blocks.data.etag,
			input
		});
	}

	function changeData(data: BlockInput['data']) {
		if (!draft || !canWrite || busy || draft.createKey) return;
		const input = { ...draft.input, data } as BlockInput;
		void storeDraft({ ...draft, input });
	}

	async function showFailure(error: unknown, fallback: string) {
		if (error instanceof DocumentApiError && error.status === 412) {
			operationError =
				'This document changed since you opened it. Review the latest blocks before trying again.';
			await blocks.refetch();
			return;
		}
		operationError = error instanceof DocumentApiError ? error.message : fallback;
		fieldErrors = error instanceof DocumentApiError ? error.fieldErrors : {};
		if (error instanceof DocumentApiError && error.status === 404) await blocks.refetch();
	}

	async function save(useLatest: boolean) {
		const current = blocks.data;
		if (!draft || !current || locked || (conflict && !useLatest && !draft.createKey)) return;
		let pending = draft;
		if (pending.input.type === 'media' && !pending.input.data.mediaId) {
			fieldErrors = { 'data.mediaId': ['Choose an existing image.'] };
			return;
		}
		busy = true;
		fieldErrors = {};
		operationError = '';
		notice = '';
		try {
			if (useLatest) {
				pending = {
					...pending,
					baseEtag: current.etag,
					blockId: canUpdateTarget ? pending.blockId : null
				};
			}
			if (pending.blockId) {
				const result = await api.update(pending.blockId, pending.input.data, pending.baseEtag);
				if (result.etag) {
					client.setQueryData(key, {
						...current,
						etag: result.etag,
						version: current.version + 1,
						items: current.items.map((block) =>
							block.id === result.value.id ? result.value : block
						)
					});
				} else {
					await blocks.refetch();
				}
			} else {
				const retrying = !!pending.createKey;
				const createKey = pending.createKey ?? generateUuid();
				pending = { ...pending, createKey };
				await storeDraft(pending);
				const result = await api.create(pending.input, pending.baseEtag, createKey);
				if (!retrying && result.etag) {
					client.setQueryData(key, {
						...current,
						etag: result.etag,
						version: current.version + 1,
						items: [...current.items, result.value]
					});
				} else {
					// A replay reflects the current version, which may include other writes.
					await blocks.refetch();
				}
			}
			await clearDraft();
			notice = 'Block saved.';
		} catch (error) {
			if (error instanceof DocumentApiError && error.status >= 400 && error.status < 500) {
				await storeDraft({ ...pending, createKey: undefined });
			}
			await showFailure(error, 'The block could not be saved. Try again.');
		} finally {
			busy = false;
		}
	}

	async function changeOrder(block: ContentBlock, position?: number) {
		const current = blocks.data;
		if (locked || draft || !current) return;
		busy = true;
		operationError = '';
		fieldErrors = {};
		notice = '';
		removeId = undefined;
		try {
			if (position === undefined) {
				const { etag } = await api.remove(block.id, current.etag);
				if (etag) {
					client.setQueryData(key, {
						...current,
						etag,
						version: current.version + 1,
						items: current.items
							.filter((item) => item.id !== block.id)
							.map((item, index) => (item.position === index ? item : { ...item, position: index }))
					});
				} else {
					await blocks.refetch();
				}
				notice = 'Block removed.';
			} else {
				const { value, etag } = await api.move(block.id, position, current.etag);
				if (etag) client.setQueryData(key, { ...value, etag });
				else await blocks.refetch();
				notice = `Block moved to position ${position + 1}.`;
			}
		} catch (error) {
			await showFailure(error, 'The block order could not be changed. Try again.');
		} finally {
			busy = false;
		}
	}

	async function discard() {
		busy = true;
		try {
			if (draft?.createKey) await blocks.refetch();
			await clearDraft();
			operationError = '';
			notice = 'Local draft discarded.';
		} finally {
			busy = false;
		}
	}
</script>

{#snippet draftEditor(value: BlockDraft)}
	{@const provider = blockProviders[value.input.type]}
	{@const Editor = provider.component}
	<div class="space-y-3 rounded-md border border-border bg-surface-2 p-3">
		<h3
			class="text-sm font-medium"
			tabindex="-1"
			{@attach (heading: HTMLHeadingElement) => heading.focus()}
		>
			{value.blockId ? 'Edit' : 'Add'}
			{provider.label.toLowerCase()} block
		</h3>
		{#if conflict}
			<p role="alert" class="text-sm text-danger">
				The document changed while this local draft was open.
				{#if value.blockId && !canUpdateTarget}
					You can save this draft as a new block.
				{:else if value.blockId}
					Review the saved block before applying your draft.
				{/if}
			</p>
		{/if}
		<Editor
			id="document-block-draft"
			{...provider === blockProviders.text ? { accountId } : {}}
			{worldId}
			data={value.input.data}
			disabled={!canWrite || busy || !!value.createKey}
			errors={fieldErrors}
			onchange={changeData}
		/>
		<p role="status" class="text-xs text-muted-foreground">
			{value.createKey && !busy ? 'Retry to confirm whether this draft was saved.' : 'Local draft'}
		</p>
		<div class="flex flex-wrap items-center gap-2">
			{#if conflict && !value.createKey}
				<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={locked}
					onclick={() => void save(true)}
				>
					{value.blockId
						? canUpdateTarget
							? 'Apply draft to latest'
							: 'Save as new block'
						: 'Save draft to latest'}
				</button>
			{:else}
				<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={locked}
					onclick={() => void save(false)}
				>
					{busy ? 'Saving…' : value.createKey ? 'Retry save' : 'Save block'}
				</button>
			{/if}
			<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				disabled={busy}
				onclick={() => void discard()}
			>
				Discard draft
			</button>
		</div>
	</div>
{/snippet}

<section aria-label="Document content" class="space-y-3 border-t border-border pt-4">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<h2 class="text-sm font-semibold">Content blocks</h2>
		{#if canWrite && blocks.data}
			<div class="flex flex-wrap gap-2">
				{#each blockTypes as type (type)}
					<button
						type="button"
						class="rs-control px-3 py-2 text-sm"
						disabled={locked || !!draft || draftLoading}
						onclick={() => begin(type)}
					>
						Add {blockProviders[type].label.toLowerCase()} block
					</button>
				{/each}
			</div>
		{/if}
	</div>
	{#if storageError}<p role="alert" class="text-sm text-danger">{storageError}</p>{/if}
	{#if operationError || generalErrors.length}
		<p role="alert" class="text-sm text-danger">{operationError} {generalErrors.join(' ')}</p>
	{/if}
	{#if blocks.isError}
		<div class="flex flex-wrap items-center gap-2 text-sm">
			<p role="alert" class="text-danger">Unable to load blocks. {blocks.error.message}</p>
			<button
				type="button"
				class="rs-control px-3 py-2"
				disabled={busy || blocks.isFetching}
				onclick={() => void blocks.refetch()}
			>
				Retry blocks
			</button>
		</div>
	{:else if blocks.isPending}
		<p role="status" class="text-sm text-muted-foreground">Loading blocks…</p>
	{/if}
	{#if blocks.data}
		{#if blocks.data.items.length === 0 && !draft}
			<p class="text-sm text-muted-foreground">This document has no content blocks yet.</p>
		{/if}
		<ol class="space-y-3">
			{#each blocks.data.items as block, index (block.id)}
				{@const provider = providerFor(block)}
				<li class="space-y-2 border-b border-border pb-3">
					{#if draft?.blockId !== block.id || conflict}
						{#if provider}
							{@const Renderer = provider.component}
							{#key block.data}
								<Renderer
									id={`block-${block.id}`}
									{...provider === blockProviders.text ? { accountId } : {}}
									{worldId}
									data={block.data as BlockInput['data']}
								/>
							{/key}
						{:else}
							<p
								class="rounded-md border border-border px-3 py-2 text-sm break-words text-muted-foreground"
							>
								<span class="font-medium text-foreground">Unsupported block</span>
								· {block.type} (version {block.schemaVersion})
							</p>
						{/if}
					{/if}
					{#if draft?.blockId === block.id}
						{@render draftEditor(draft)}
					{:else if canWrite && !draft}
						<div
							role="group"
							aria-label={`Actions for block ${index + 1}`}
							class="flex flex-wrap gap-1"
						>
							{#if provider}
								<button
									type="button"
									class="rs-control px-2 py-1 text-xs"
									disabled={locked || draftLoading}
									onclick={() => begin(block.type as BlockType, block)}
								>
									Edit
								</button>
							{/if}
							<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								disabled={locked || draftLoading || index === 0}
								onclick={() => void changeOrder(block, index - 1)}
							>
								Move up
							</button>
							<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								disabled={locked || draftLoading || index === (blocks.data?.items.length ?? 0) - 1}
								onclick={() => void changeOrder(block, index + 1)}
							>
								Move down
							</button>
							{#if removeId === block.id}
								<button
									type="button"
									class="rs-control px-2 py-1 text-xs text-danger"
									disabled={locked}
									onclick={() => void changeOrder(block)}
								>
									Confirm removal
								</button>
								<button
									type="button"
									class="rs-control px-2 py-1 text-xs"
									onclick={() => (removeId = undefined)}
								>
									Cancel removal
								</button>
							{:else}
								<button
									type="button"
									class="rs-control px-2 py-1 text-xs text-danger"
									disabled={locked || draftLoading}
									onclick={() => (removeId = block.id)}
								>
									Remove
								</button>
							{/if}
						</div>
					{/if}
				</li>
			{/each}
		</ol>
	{/if}
	{#if draft && !target}
		{@render draftEditor(draft)}
	{/if}
	<p role="status" class="sr-only">{notice}</p>
</section>
