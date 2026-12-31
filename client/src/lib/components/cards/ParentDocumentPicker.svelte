<script lang="ts">
	import { DocumentApiError, listDocuments, type DocumentNode } from '#lib/api/documents.ts';
	import Modal from '#lib/components/Modal.svelte';

	interface Props {
		worldId: string;
		selectedId: string;
		onSelect: (id: string) => void;
		disabled?: boolean;
	}

	let { worldId, selectedId, onSelect, disabled = false }: Props = $props();
	const id = $props.id();
	let open = $state(false);
	let loading = $state(false);
	let error = $state('');
	let documents = $state<DocumentNode[]>([]);
	let nextCursor = $state<string | null>(null);
	let failedCursor = $state<string | null>(null);
	let request: AbortController | undefined;

	async function loadDocuments(cursor: string | null = null) {
		request?.abort();
		const controller = new AbortController();
		request = controller;
		const activeWorld = worldId;
		loading = true;
		error = '';
		try {
			const { value: page } = await listDocuments(
				activeWorld,
				{ kind: 'document', cursor: cursor ?? undefined },
				controller.signal
			);
			if (controller.signal.aborted || worldId !== activeWorld) return;
			const available = page.items.filter(
				(document) =>
					document.worldId === activeWorld &&
					document.kind === 'document' &&
					document.status === 'active'
			);
			documents = cursor ? [...documents, ...available] : available;
			nextCursor = page.nextCursor;
		} catch (failure) {
			if (controller.signal.aborted || worldId !== activeWorld) return;
			failedCursor = cursor;
			error = `Unable to load documents for this World. ${failure instanceof DocumentApiError ? failure.message : 'Try again.'}`;
		} finally {
			if (!controller.signal.aborted) loading = false;
		}
	}

	function close() {
		request?.abort();
		open = false;
	}

	function showDocuments() {
		documents = [];
		nextCursor = null;
		open = true;
		void loadDocuments();
	}
</script>

<button
	type="button"
	class="mt-2 rounded-md border border-border bg-surface-2 px-2.5 py-1.5 text-xs text-foreground hover:bg-surface-hover disabled:opacity-60"
	disabled={disabled || !worldId}
	onclick={showDocuments}
>
	Browse documents
</button>

<Modal {id} {open} title="Choose a parent document" onclose={close}>
	{#if error}
		<p role="alert" class="text-sm text-danger">{error}</p>
		<button
			type="button"
			class="rs-control mt-2 px-3 py-1.5 text-sm"
			onclick={() => void loadDocuments(failedCursor)}
		>
			Retry
		</button>
	{/if}
	{#if loading}
		<p role="status" class="text-sm text-muted-foreground">Loading documents…</p>
	{:else if !error && documents.length === 0}
		<p class="text-sm text-muted-foreground">No accessible documents in this World.</p>
	{/if}
	<ul class="divide-y divide-border">
		{#each documents as document (document.id)}
			<li>
				<button
					type="button"
					class="w-full px-2 py-2 text-left text-sm text-foreground hover:bg-surface-hover"
					aria-pressed={document.id === selectedId}
					onclick={() => {
						onSelect(document.id);
						close();
					}}
				>
					{document.name}
				</button>
			</li>
		{/each}
	</ul>
	{#if nextCursor && !error}
		<button
			type="button"
			class="rs-control mt-3 px-3 py-1.5 text-sm"
			disabled={loading}
			onclick={() => void loadDocuments(nextCursor)}
		>
			Load more documents
		</button>
	{/if}
</Modal>
