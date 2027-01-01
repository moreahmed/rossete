<script lang="ts">
	import { SvelteMap } from 'svelte/reactivity';
	import { syncCoordinator } from '#lib/sync/index.ts';
	import { syncUi, stateTone } from '#lib/sync/sync-state.svelte.ts';
	import type { PendingOperationRow } from '#lib/sync/types.ts';

	interface Props {
		accountId: string;
		worldId: string;
	}

	let { accountId, worldId }: Props = $props();
	let actionError = $state<string | null>(null);
	let actionStatus = $state<string | null>(null);
	let busyKey = $state<string | null>(null);
	let confirmUseServerKey = $state<string | null>(null);
	let confirmDiscardKey = $state<string | null>(null);
	let expandedKey = $state<string | null>(null);

	let operations = $derived(
		syncUi.snapshot.operations
			.filter(
				(operation) =>
					operation.accountId === accountId &&
					operation.worldId === worldId &&
					operation.status !== 'acknowledged'
			)
			.sort(
				(a, b) =>
					a.createdAt.localeCompare(b.createdAt) ||
					a.resourceKey.localeCompare(b.resourceKey) ||
					a.sequence - b.sequence
			)
	);
	let groups = $derived.by(() => {
		const map = new SvelteMap<string, PendingOperationRow[]>();
		for (const operation of operations) {
			const list = map.get(operation.resourceKey) ?? [];
			list.push(operation);
			map.set(operation.resourceKey, list);
		}
		return [...map.entries()].map(([key, items]) => ({
			key,
			items,
			accountId: items[0].accountId,
			worldId: items[0].worldId,
			resourceType: items[0].resourceType,
			resourceId: items[0].resourceId
		}));
	});
	let pendingCount = $derived(operations.length);
	let worldStatus = $derived(syncUi.worldStatus(worldId, accountId));

	function resourceLabel(type: string): string {
		switch (type) {
			case 'card':
				return 'Card';
			case 'document-node':
				return 'Document';
			case 'document-block-collection':
				return 'Document content blocks';
			case 'world':
				return 'World settings';
			case 'world-preferences':
				return 'World preferences';
			default:
				return type;
		}
	}

	function operationLabel(operation: PendingOperationRow): string {
		if (operation.operationType === 'create') return 'Create';
		if (operation.operationType === 'update') return 'Edit';
		if (operation.operationType === 'delete' || operation.operationType === 'archive')
			return 'Delete';
		if (operation.operationType === 'remove') return 'Remove';
		if (operation.operationType === 'move') return 'Move';
		if (operation.operationType === 'restore') return 'Restore';
		if (operation.operationType === 'reset') return 'Reset';
		return operation.operationType;
	}

	async function runAction(key: string, action: () => Promise<void>, statusMessage?: string) {
		actionError = null;
		actionStatus = null;
		busyKey = key;
		try {
			await action();
			if (statusMessage) actionStatus = statusMessage;
		} catch (error) {
			actionError =
				error instanceof Error && error.message
					? error.message
					: 'The sync action could not be completed. Try again.';
		} finally {
			busyKey = null;
		}
	}

	function retry(key: string) {
		void runAction(key, () => syncCoordinator().retryResource(key), 'Retry requested.');
	}

	function applyLatest(key: string) {
		void runAction(
			key,
			async () => {
				await syncCoordinator().applyLatestToOperation(key);
			},
			'Re-applied your draft to the latest server version.'
		);
	}

	function useServerVersion(key: string) {
		confirmUseServerKey = null;
		void runAction(
			key,
			async () => {
				await syncCoordinator().resolveUseServerVersion(key);
			},
			'Loaded the server version and cleared the local pending change.'
		);
	}

	function discardLocal(key: string) {
		confirmDiscardKey = null;
		void runAction(
			key,
			() => syncCoordinator().discardLocalDraft(key),
			'Local draft removed from this device.'
		);
	}

	async function copyDraft(key: string) {
		actionError = null;
		actionStatus = null;
		const text = syncCoordinator().getDraftText(key);
		if (!text) {
			actionError = 'No local draft content is available to copy.';
			return;
		}
		try {
			if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable');
			await navigator.clipboard.writeText(text);
			actionStatus = 'Local draft copied to the clipboard.';
		} catch {
			actionError =
				'Unable to copy automatically. Expand the draft details below and copy the values manually.';
			expandedKey = key;
		}
	}
</script>

<div class="space-y-4">
	<header class="space-y-1">
		<p class="text-sm text-muted-foreground" aria-live="polite">
			{#if pendingCount === 0}
				No pending changes in this World.
			{:else}
				{pendingCount} pending change{pendingCount === 1 ? '' : 's'} ·
				{worldStatus.message}
			{/if}
		</p>
	</header>

	{#if !syncUi.online}
		<p role="alert" class="rounded-md border border-border bg-surface-2 p-3 text-sm text-warning">
			You are offline. Changes stay saved on this device and will retry when connectivity returns.
		</p>
	{/if}
	{#if syncUi.storageFailure}
		<p role="alert" class="rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger">
			{syncUi.storageFailure}
		</p>
	{/if}
	{#if actionError}
		<p role="alert" class="rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger">
			{actionError}
		</p>
	{/if}
	{#if actionStatus}
		<p role="status" class="text-sm text-muted-foreground">{actionStatus}</p>
	{/if}

	{#if groups.length === 0}
		<p class="rounded-md border border-border bg-surface-2 p-4 text-sm text-muted-foreground">
			Everything in this World is synchronized with the server.
		</p>
	{:else}
		<ul class="space-y-3" aria-label="Pending changes grouped by resource">
			{#each groups as group (group.key)}
				{@const first = group.items[0]}
				<li class="rounded-lg border border-border bg-surface-2 p-4">
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div class="min-w-0 space-y-1">
							<h2 class="text-sm font-semibold">
								{resourceLabel(group.resourceType)} · {group.resourceId || 'New resource'}
							</h2>
							<p
								class="text-xs {stateTone(
									first.status === 'conflict'
										? 'conflict'
										: first.status === 'blocked'
											? 'blocked'
											: first.status === 'sending'
												? 'syncing'
												: 'local_pending'
								)}"
							>
								{group.items.length} operation{group.items.length === 1 ? '' : 's'} ·
								{#if first.status === 'conflict'}
									Needs attention · Conflict with a newer server version
								{:else if first.status === 'blocked'}
									Needs attention · {first.lastErrorMessage ?? 'Action required before syncing'}
								{:else if first.status === 'sending'}
									Syncing…
								{:else if first.lastErrorMessage}
									{first.lastErrorMessage}
								{:else}
									Saved on this device · Waiting to sync
								{/if}
							</p>
							{#if first.lastErrorCode}
								<p class="text-xs text-muted-foreground">
									Error code: <code>{first.lastErrorCode}</code>
								</p>
							{/if}
						</div>
						<div class="flex flex-wrap gap-2">
							{#if !confirmUseServerKey || confirmUseServerKey !== group.key}
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={busyKey === group.key}
									onclick={() => retry(group.key)}
								>
									Retry sync
								</button>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={busyKey === group.key}
									onclick={() => {
										expandedKey = expandedKey === group.key ? null : group.key;
									}}
								>
									{expandedKey === group.key ? 'Hide details' : 'Inspect'}
								</button>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={busyKey === group.key}
									onclick={() => void copyDraft(group.key)}
								>
									Copy draft
								</button>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={busyKey === group.key}
									onclick={() => applyLatest(group.key)}
								>
									Apply to latest
								</button>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									disabled={busyKey === group.key}
									onclick={() => {
										confirmUseServerKey = group.key;
										confirmDiscardKey = null;
									}}
								>
									Use server version
								</button>
							{:else}
								<p class="w-full text-xs text-danger" role="alert">
									Discard your local pending change and load the server version?
								</p>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs text-danger"
									disabled={busyKey === group.key}
									onclick={() => useServerVersion(group.key)}
								>
									Confirm use server version
								</button>
								<button
									type="button"
									class="rs-control px-3 py-1.5 text-xs"
									onclick={() => (confirmUseServerKey = null)}
								>
									Cancel
								</button>
							{/if}
						</div>
					</div>

					{#if expandedKey === group.key}
						<div class="mt-3 space-y-2 border-t border-border pt-3">
							{#each group.items as operation (operation.operationId)}
								<div class="rounded-md border border-border bg-surface p-3 text-xs">
									<p class="font-medium">
										#{operation.sequence}
										{operationLabel(operation)} · {operation.status}
										{#if operation.attemptCount > 0}
											· {operation.attemptCount} attempt{operation.attemptCount === 1 ? '' : 's'}
										{/if}
									</p>
									{#if operation.lastErrorMessage}
										<p role="alert" class="mt-1 text-danger">{operation.lastErrorMessage}</p>
									{/if}
									{#if operation.lastFieldErrors}
										<ul class="mt-1 space-y-1 text-danger">
											{#each Object.entries(operation.lastFieldErrors) as [field, messages] (field)}
												<li>{field}: {messages.join(' ')}</li>
											{/each}
										</ul>
									{/if}
									<p class="mt-1 text-muted-foreground">
										Base version: {operation.baseVersion ?? 'none'} · Idempotency key:
										{operation.idempotencyKey ?? 'not required'}
									</p>
									<pre
										class="mt-2 max-h-56 overflow-auto rounded bg-surface-2 p-2 break-words whitespace-pre-wrap">{JSON.stringify(
											operation.payload,
											null,
											2
										)}</pre>
								</div>
							{/each}
							<div class="flex flex-wrap gap-2">
								{#if confirmDiscardKey === group.key}
									<p class="text-xs text-danger" role="alert">
										Remove this local draft from this device without loading the server version?
									</p>
									<button
										type="button"
										class="rs-control px-3 py-1.5 text-xs text-danger"
										disabled={busyKey === group.key}
										onclick={() => discardLocal(group.key)}
									>
										Confirm remove local draft
									</button>
									<button
										type="button"
										class="rs-control px-3 py-1.5 text-xs"
										onclick={() => (confirmDiscardKey = null)}
									>
										Cancel
									</button>
								{:else}
									<button
										type="button"
										class="rs-control px-3 py-1.5 text-xs text-danger"
										disabled={busyKey === group.key}
										onclick={() => {
											confirmDiscardKey = group.key;
											confirmUseServerKey = null;
										}}
									>
										Remove local draft
									</button>
								{/if}
							</div>
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	<p class="sr-only" aria-live="polite">
		Current World sync state: {worldStatus.state}.
	</p>
</div>
