<script lang="ts">
	import Modal from '#lib/components/Modal.svelte';
	import type { DocumentDraft, DocumentRow } from '#lib/documents/hierarchy.ts';
	import type { DocumentTreeNode } from '#lib/api/documents.ts';

	interface Props {
		draft: DocumentDraft;
		parents: DocumentRow[];
		siblings: DocumentTreeNode[];
		fieldErrors: Record<string, string>;
		error: string;
		hasConflict: boolean;
		busy: boolean;
		canSave: boolean;
		onClose: () => void;
		onSubmit: (event: SubmitEvent) => void;
		onReload: () => void;
	}

	let {
		draft = $bindable(),
		parents,
		siblings,
		fieldErrors,
		error,
		hasConflict,
		busy,
		canSave,
		onClose,
		onSubmit,
		onReload
	}: Props = $props();
	const id = $props.id();
	let actionLabel = $derived(draft.action.charAt(0).toUpperCase() + draft.action.slice(1));
	let title = $derived(`${actionLabel} ${draft.kind}`);
</script>

<Modal {id} open {title} onclose={onClose}>
	<form class="space-y-4" novalidate onsubmit={onSubmit}>
		{#if error}
			<div
				role="alert"
				class="space-y-2 rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger"
			>
				<p>{error}</p>
				{#if hasConflict}
					<p class="text-xs">
						Reload the current version to review it before retrying. Your changes stay in this form.
					</p>
					<button
						type="button"
						class="rs-control px-2.5 py-1.5 text-xs"
						disabled={busy}
						onclick={onReload}
					>
						Reload current version
					</button>
				{/if}
			</div>
		{/if}
		{#if draft.action === 'create' || draft.action === 'rename'}
			<div>
				<label for={`${id}-name`} class="block text-sm text-muted-foreground">Name</label>
				<input
					id={`${id}-name`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					type="text"
					maxlength="200"
					bind:value={draft.name}
					disabled={busy}
					aria-invalid={Boolean(fieldErrors.name)}
					aria-describedby={fieldErrors.name ? `${id}-name-error` : undefined}
				/>
				{#if fieldErrors.name}
					<p id={`${id}-name-error`} class="mt-1 text-xs text-danger">{fieldErrors.name}</p>
				{/if}
			</div>
		{/if}
		{#if draft.action === 'create' || draft.action === 'move'}
			<div>
				<label for={`${id}-parent`} class="block text-sm text-muted-foreground">Parent</label>
				<select
					id={`${id}-parent`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					value={draft.parentId}
					disabled={busy}
					aria-invalid={Boolean(fieldErrors.parentId)}
					aria-describedby={fieldErrors.parentId ? `${id}-parent-error` : undefined}
					onchange={(event) => {
						draft.parentId = event.currentTarget.value;
						draft.position = '';
					}}
				>
					<option value="">World root</option>
					{#each parents as { node, depth } (node.id)}
						<option value={node.id}>{'  '.repeat(depth)}{node.name} ({node.kind})</option>
					{/each}
				</select>
				{#if fieldErrors.parentId}
					<p id={`${id}-parent-error`} class="mt-1 text-xs text-danger">{fieldErrors.parentId}</p>
				{/if}
			</div>
		{/if}
		{#if draft.action === 'move'}
			<p class="text-sm text-muted-foreground">
				Move “{draft.name}” and its nested items to the selected location?
			</p>
			<div>
				<label for={`${id}-position`} class="block text-sm text-muted-foreground">Position</label>
				<select
					id={`${id}-position`}
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					bind:value={draft.position}
					disabled={busy}
					aria-invalid={Boolean(fieldErrors.position)}
					aria-describedby={fieldErrors.position ? `${id}-position-error` : undefined}
				>
					<option value="">At the end</option>
					{#each siblings as sibling (sibling.id)}
						<option value={String(sibling.position)}>Before {sibling.name}</option>
					{/each}
				</select>
				{#if fieldErrors.position}
					<p id={`${id}-position-error`} class="mt-1 text-xs text-danger">{fieldErrors.position}</p>
				{/if}
			</div>
		{:else if draft.action === 'archive'}
			<p class="text-sm text-muted-foreground">
				Archive “{draft.name}”?
				{draft.kind === 'folder' ? 'Its active descendants will be archived with it.' : ''}
			</p>
		{:else if draft.action === 'restore'}
			<p class="text-sm text-muted-foreground">
				Restore “{draft.name}”?
				{draft.kind === 'folder' ? 'Items archived with this folder will be restored with it.' : ''}
			</p>
			{#if draft.parentId}
				<label class="flex items-start gap-2 text-sm text-muted-foreground">
					<input type="checkbox" bind:checked={draft.restoreAsRoot} disabled={busy} class="mt-1" />
					<span>Restore at the World root</span>
				</label>
				<p class="text-xs text-muted-foreground">
					Use the World root when the original parent is unavailable.
				</p>
				{#if fieldErrors.restoreAsRoot}
					<p class="text-xs text-danger">{fieldErrors.restoreAsRoot}</p>
				{/if}
			{/if}
		{/if}
		<div class="flex justify-end gap-2">
			<button type="button" class="rs-control px-3 py-2 text-sm" disabled={busy} onclick={onClose}>
				Cancel
			</button>
			<button
				type="submit"
				class={[
					'rounded-md px-3 py-2 text-sm font-medium disabled:opacity-60',
					draft.action === 'archive'
						? 'bg-danger/15 text-danger hover:bg-danger/20'
						: 'bg-primary text-primary-foreground hover:bg-primary-hover'
				]}
				disabled={busy || hasConflict || !canSave}
			>
				{busy ? 'Working…' : actionLabel}
			</button>
		</div>
	</form>
</Modal>
