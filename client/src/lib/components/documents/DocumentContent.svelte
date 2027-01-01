<script lang="ts">
	import { onMount } from 'svelte';
	import { createQuery, QueryClient } from '@tanstack/svelte-query';
	import { generateUuid } from '#lib/api/cards.ts';
	import { documentBlocksApi } from '#lib/api/content-blocks.ts';
	import { DocumentApiError } from '#lib/api/documents.ts';
	import { stableStringify } from '#lib/cards/util.ts';
	import SyncStatusIndicator from '#lib/components/sync/SyncStatusIndicator.svelte';
	import { blockDrafts, type BlockDraft } from '#lib/documents/block-drafts.ts';
	import {
		blockProviders,
		blockTypes,
		providerFor,
		type BlockType
	} from '#lib/documents/block-providers.ts';
	import type {
		BlockInput,
		ContentBlock,
		ContentBlockCollection
	} from '#lib/documents/content-blocks.ts';
	import {
		DOCUMENT_BLOCKS_RESOURCE_TYPE,
		SyncStorageError,
		operationToDocumentApiError,
		resourceKey as makeResourceKey,
		syncCoordinator,
		type AckEvent
	} from '#lib/sync/index.ts';

	interface Props {
		accountId: string;
		worldId: string;
		documentId: string;
		canWrite: boolean;
	}

	type BlockCollectionData = ContentBlockCollection & { etag: string };

	let { accountId, worldId, documentId, canWrite }: Props = $props();
	const client = new QueryClient();
	let key = $derived(['document-content', accountId, worldId, documentId] as const);
	let storageKey = $derived(JSON.stringify(key));
	let syncKey = $derived(
		accountId && worldId && documentId
			? makeResourceKey(accountId, worldId, DOCUMENT_BLOCKS_RESOURCE_TYPE, documentId)
			: ''
	);
	let api = $derived(documentBlocksApi(worldId, documentId));
	const blocks = createQuery(
		() => ({
			queryKey: key,
			queryFn: ({ signal }) => api.list(signal),
			enabled: typeof window !== 'undefined',
			networkMode: 'always',
			retry: false,
			refetchOnWindowFocus: true,
			refetchOnReconnect: true,
			refetchInterval: 30_000,
			refetchIntervalInBackground: false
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
	let autosaveWrites: Promise<void> = Promise.resolve();
	let acknowledgedDraft = $state('');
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
		client.mount();
		const refreshedConflicts: string[] = [];
		const unsubscribe = syncCoordinator().onAcknowledged(handleCoordinatorAck);
		const unsubscribeStatus = syncCoordinator().subscribe((snapshot) => {
			const failed = snapshot.operations.find(
				(operation) => operation.resourceKey === syncKey && operation.lastErrorMessage
			);
			if (!failed) return;
			operationError = failed.lastErrorMessage ?? '';
			fieldErrors = failed.lastFieldErrors ?? {};
			if (failed.status === 'conflict' && !refreshedConflicts.includes(failed.operationId)) {
				refreshedConflicts.push(failed.operationId);
				void blocks.refetch();
			}
		});
		void restoreDraft();
		return () => {
			unsubscribe();
			unsubscribeStatus();
			client.unmount();
		};
	});

	function applyAckToQuery(event: AckEvent) {
		const current = client.getQueryData<BlockCollectionData>(key);
		if (!current) return;
		const serverVersion = event.ack.serverVersion ?? current.etag;
		const versionBumped = serverVersion !== current.etag;
		if (event.operationType === 'create') {
			const block = event.ack.canonicalPayload as ContentBlock | undefined;
			if (!block) return;
			const exists = current.items.some((item) => item.id === block.id);
			client.setQueryData<BlockCollectionData>(key, {
				...current,
				etag: serverVersion,
				version: current.version + (versionBumped || !exists ? 1 : 0),
				items: exists
					? current.items.map((item) => (item.id === block.id ? block : item))
					: [...current.items, block]
			});
			return;
		}
		if (event.operationType === 'update') {
			const block = event.ack.canonicalPayload as ContentBlock | undefined;
			if (!block) return;
			client.setQueryData<BlockCollectionData>(key, {
				...current,
				etag: serverVersion,
				version: current.version + (versionBumped ? 1 : 0),
				items: current.items.map((item) => (item.id === block.id ? block : item))
			});
			return;
		}
		if (event.operationType === 'move') {
			const snapshot = event.ack.canonicalPayload as ContentBlockCollection | undefined;
			if (snapshot && Array.isArray(snapshot.items)) {
				client.setQueryData<BlockCollectionData>(key, {
					...snapshot,
					etag: serverVersion
				});
			} else if (versionBumped) {
				client.setQueryData<BlockCollectionData>(key, {
					...current,
					etag: serverVersion,
					version: current.version + 1
				});
			}
			return;
		}
		if (event.operationType === 'remove') {
			const payload = event.submittedPayload as { blockId?: string } | undefined;
			if (!payload?.blockId) return;
			client.setQueryData<BlockCollectionData>(key, {
				...current,
				etag: serverVersion,
				version: current.version + (versionBumped ? 1 : 0),
				items: current.items
					.filter((item) => item.id !== payload.blockId)
					.map((item, index) => (item.position === index ? item : { ...item, position: index }))
			});
		}
	}

	function draftMatchesAck(event: AckEvent, currentDraft: BlockDraft): boolean {
		const local = event.localPayload as { draft?: BlockDraft } | undefined;
		const localDraft = local?.draft;
		if (!localDraft) return false;
		if (event.operationType === 'create') {
			return (
				!currentDraft.blockId &&
				Boolean(currentDraft.createKey) &&
				currentDraft.createKey === localDraft.createKey &&
				stableStringify(currentDraft.input) === stableStringify(localDraft.input)
			);
		}
		if (event.operationType === 'update') {
			return (
				Boolean(currentDraft.blockId) &&
				currentDraft.blockId === localDraft.blockId &&
				currentDraft.baseEtag === localDraft.baseEtag &&
				stableStringify(currentDraft.input) === stableStringify(localDraft.input)
			);
		}
		return false;
	}

	function handleCoordinatorAck(event: AckEvent) {
		if (!accountId || !worldId || !documentId) return;
		if (event.accountId !== accountId || event.worldId !== worldId) return;
		if (event.resourceType !== DOCUMENT_BLOCKS_RESOURCE_TYPE || event.resourceId !== documentId) {
			return;
		}
		const previousVersion = blocks.data?.etag;
		applyAckToQuery(event);
		const local = event.localPayload as { draft?: BlockDraft; autoSave?: boolean } | undefined;
		const submitted = event.submittedPayload as { blockId?: string; data?: unknown } | undefined;
		if (
			local?.autoSave &&
			event.operationType === 'update' &&
			draft &&
			submitted?.blockId &&
			draft.blockId === submitted.blockId &&
			event.ack.serverVersion
		) {
			// Acknowledging an autosave must keep the active editor and its selection alive.
			// Only advance our own base; an unrelated remote version remains a conflict.
			if (draft.baseEtag === previousVersion || draft.baseEtag === local.draft?.baseEtag) {
				void storeDraft({ ...draft, baseEtag: event.ack.serverVersion });
			}
			acknowledgedDraft = stableStringify(submitted.data);
			fieldErrors = {};
			operationError = '';
			notice = 'Block saved.';
			return;
		}
		if (busy) return;
		if (draft && draftMatchesAck(event, draft)) {
			fieldErrors = {};
			operationError = '';
			void clearDraft().then(() => {
				notice = 'Block saved.';
			});
		} else if (event.operationType === 'move') {
			const payload = event.submittedPayload as { position?: number } | undefined;
			if (typeof payload?.position === 'number') {
				notice = `Block moved to position ${payload.position + 1}.`;
			}
		} else if (event.operationType === 'remove') {
			notice = 'Block removed.';
		}
	}

	async function restoreDraft() {
		try {
			if (accountId) {
				try {
					await syncCoordinator().prepareAccount(accountId);
				} catch {
					// Legacy draft restoration still works without the sync queue.
				}
			}
			let restored = await blockDrafts().get(storageKey);
			if (!restored && syncKey && syncCoordinator().getOperationsForResource(syncKey).length > 0) {
				const resource = syncCoordinator().getResourceState(syncKey);
				const local = resource?.localPayload as { draft?: BlockDraft } | undefined;
				if (local?.draft?.input) {
					restored = { ...local.draft, key: storageKey };
				}
			}
			draft = restored;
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
		acknowledgedDraft = '';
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
		acknowledgedDraft = block ? stableStringify(block.data) : '';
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
		const pending = { ...draft, input };
		const localWrite = storeDraft(pending);
		// Keep new block insertion explicit. Existing supported blocks save as they are edited.
		if (!pending.blockId) return;
		const scope = { accountId, worldId, documentId, syncKey };
		autosaveWrites = autosaveWrites
			.then(async () => {
				await localWrite;
				if (!scope.accountId || !scope.syncKey) {
					throw new SyncStorageError('Sign in again to save document blocks.');
				}
				if (pending.input.type === 'media' && !pending.input.data.mediaId) return;
				if (!blockProviders[pending.input.type].supports(pending.input.data)) return;
				await syncCoordinator().queueLocalChange({
					accountId: scope.accountId,
					worldId: scope.worldId,
					resourceType: DOCUMENT_BLOCKS_RESOURCE_TYPE,
					resourceId: scope.documentId,
					operationType: 'update',
					payload: { blockId: pending.blockId, data: pending.input.data },
					localPayload: { draft: pending, autoSave: true },
					baseVersion: pending.baseEtag
				});
			})
			.catch((error: unknown) => {
				operationError =
					error instanceof SyncStorageError
						? error.message
						: 'This block could not be saved automatically. Keep this page open and retry saving.';
			});
	}

	function flushAutosave(event: FocusEvent) {
		if (
			event.relatedTarget instanceof Node &&
			event.currentTarget instanceof Element &&
			event.currentTarget.contains(event.relatedTarget)
		)
			return;
		const currentKey = syncKey;
		void autosaveWrites
			.then(() => syncCoordinator().flushResource(currentKey))
			.catch(() => {
				operationError = 'The block could not be synchronized. Your draft is still available here.';
			});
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

	async function submitBlockOperation(input: {
		operationType: 'create' | 'update' | 'move' | 'remove';
		payload: unknown;
		localPayload?: unknown;
		baseVersion: string;
		idempotencyKey?: string | null;
		replaceExisting?: boolean;
	}): Promise<AckEvent | undefined> {
		if (!accountId || !worldId || !documentId || !syncKey) {
			throw new SyncStorageError('Sign in again to save document blocks.');
		}
		const coordinator = syncCoordinator();
		const existing = !input.replaceExisting
			? coordinator
					.getOperationsForResource(syncKey)
					.findLast(
						(operation) =>
							operation.operationType === input.operationType &&
							stableStringify(operation.payload) === stableStringify(input.payload)
					)
			: undefined;
		const operation =
			existing ??
			(
				await coordinator.queueLocalChange({
					accountId,
					worldId,
					resourceType: DOCUMENT_BLOCKS_RESOURCE_TYPE,
					resourceId: documentId,
					operationType: input.operationType,
					payload: input.payload,
					localPayload: input.localPayload,
					baseVersion: input.baseVersion,
					idempotencyKey: input.idempotencyKey ?? null,
					autoFlush: false,
					retryConflict: true,
					replaceExisting: input.replaceExisting === true
				})
			).operation;
		if (existing?.status === 'blocked' || existing?.status === 'conflict') {
			await coordinator.retryResource(syncKey);
		} else {
			await coordinator.flushResource(syncKey, { force: true, ignoreOffline: true });
		}
		const unresolved = coordinator.getOperation(operation.operationId);
		if (unresolved) {
			const failure = coordinator
				.getOperationsForResource(syncKey)
				.find((pending) => Boolean(pending.lastErrorCode));
			throw operationToDocumentApiError(failure ?? unresolved);
		}
		const ack = coordinator.getLastAck(syncKey);
		return ack?.operationId === operation.operationId ? ack : undefined;
	}

	async function save(useLatest: boolean) {
		await autosaveWrites;
		const current = blocks.data;
		if (!draft || !current || locked || (conflict && !useLatest && !draft.createKey)) return;
		let pending: BlockDraft = draft;
		if (
			!useLatest &&
			pending.blockId &&
			acknowledgedDraft === stableStringify(pending.input.data) &&
			syncCoordinator().getOperationsForResource(syncKey).length === 0
		) {
			await clearDraft();
			notice = 'Block saved.';
			return;
		}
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
			let operationType: 'create' | 'update';
			let payload: unknown;
			let idempotencyKey: string | null = null;
			if (pending.blockId) {
				operationType = 'update';
				payload = { blockId: pending.blockId, data: pending.input.data };
			} else {
				operationType = 'create';
				const createKey = pending.createKey ?? generateUuid();
				pending = { ...pending, createKey };
				idempotencyKey = createKey;
				payload = { input: pending.input };
			}
			if (!pending.baseEtag) {
				pending = { ...pending, baseEtag: current.etag };
			}
			await storeDraft(pending);
			const ack = await submitBlockOperation({
				operationType,
				payload,
				localPayload: { draft: pending },
				baseVersion: pending.baseEtag,
				idempotencyKey,
				replaceExisting: useLatest
			});
			if (ack) applyAckToQuery(ack);
			await clearDraft();
			notice = 'Block saved.';
		} catch (error) {
			if (error instanceof DocumentApiError) {
				if (error.status >= 400 && error.status < 500) {
					await storeDraft(pending);
				}
				await showFailure(error, 'The block could not be saved. Try again.');
			} else if (error instanceof SyncStorageError) {
				operationError = error.message;
			} else {
				operationError = 'The block could not be saved. Try again.';
			}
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
		const isMove = position !== undefined;
		const operationType = isMove ? 'move' : 'remove';
		try {
			if (syncKey) {
				for (const operation of syncCoordinator().getOperationsForResource(syncKey)) {
					if (operation.status !== 'conflict' && operation.status !== 'blocked') continue;
					if (operation.operationType !== operationType) continue;
					const existing = operation.payload as { blockId?: string } | undefined;
					if (existing?.blockId === block.id) {
						await syncCoordinator().cancelOperation(operation.operationId);
					}
				}
			}
			const payload = isMove ? { blockId: block.id, position } : { blockId: block.id };
			const ack = await submitBlockOperation({
				operationType,
				payload,
				localPayload: { blockId: block.id, position },
				baseVersion: current.etag,
				idempotencyKey: null
			});
			if (ack) applyAckToQuery(ack);
			notice = isMove ? `Block moved to position ${(position ?? 0) + 1}.` : 'Block removed.';
		} catch (error) {
			if (error instanceof DocumentApiError) {
				await showFailure(
					error,
					isMove
						? 'The block order could not be changed. Try again.'
						: 'The block could not be removed. Try again.'
				);
			} else if (error instanceof SyncStorageError) {
				operationError = error.message;
			} else {
				operationError = isMove
					? 'The block order could not be changed. Try again.'
					: 'The block could not be removed. Try again.';
			}
		} finally {
			busy = false;
		}
	}

	async function discard() {
		busy = true;
		try {
			await autosaveWrites;
			const currentDraft = draft;
			const hadCreateKey = Boolean(currentDraft?.createKey);
			if (syncKey && currentDraft) {
				for (const operation of syncCoordinator().getOperationsForResource(syncKey)) {
					if (currentDraft.blockId) {
						const payload = operation.payload as { blockId?: string } | undefined;
						if (
							payload?.blockId === currentDraft.blockId &&
							(operation.operationType === 'update' ||
								operation.operationType === 'move' ||
								operation.operationType === 'remove')
						) {
							await syncCoordinator().cancelOperation(operation.operationId);
						}
					} else if (currentDraft.createKey) {
						if (
							operation.operationType === 'create' &&
							operation.idempotencyKey === currentDraft.createKey
						) {
							await syncCoordinator().cancelOperation(operation.operationId);
						}
					}
				}
			}
			if (hadCreateKey) await blocks.refetch();
			await clearDraft();
			operationError = '';
			fieldErrors = {};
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
			{...provider === blockProviders.text
				? {
						accountId,
						documentId,
						blockId: value.blockId ?? undefined,
						contentEtag: value.baseEtag
					}
				: {}}
			{worldId}
			{...provider === blockProviders.timeline ? { documentId } : {}}
			data={value.input.data}
			disabled={!canWrite || busy || !!value.createKey}
			errors={fieldErrors}
			onchange={changeData}
		/>
		<p role="status" class="text-xs text-muted-foreground">
			{value.createKey && !busy
				? 'Retry to confirm whether this draft was saved.'
				: value.blockId && acknowledgedDraft === stableStringify(value.input.data)
					? 'Saved'
					: 'Local draft'}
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

<section
	aria-label="Document content"
	class="space-y-3 border-t border-border pt-4"
	onfocusout={flushAutosave}
>
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="flex flex-wrap items-center gap-2">
			<h2 class="text-sm font-semibold">Content blocks</h2>
			{#if accountId && worldId && documentId}
				<SyncStatusIndicator
					{accountId}
					{worldId}
					resourceType={DOCUMENT_BLOCKS_RESOURCE_TYPE}
					resourceId={documentId}
				/>
			{/if}
		</div>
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
									{...provider === blockProviders.timeline ? { documentId } : {}}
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
