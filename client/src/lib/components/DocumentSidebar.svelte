<script lang="ts">
	import { resolve } from '$app/paths';
	import type { DocumentKind, DocumentTreeNode } from '#lib/api/documents.ts';
	import { documentRows } from '#lib/documents/hierarchy.ts';

	interface Props {
		worldId: string;
		activeId: string;
		roots: DocumentTreeNode[];
		expanded: ReadonlySet<string>;
		loading: boolean;
		truncated: boolean;
		error: string;
		canCreate: boolean;
		canViewArchive: boolean;
		archiveView: boolean;
		cached: boolean;
		onToggle: (id: string) => void;
		onCreate: (kind: DocumentKind) => void;
		onRetry: () => void;
	}

	let {
		worldId,
		activeId,
		roots,
		expanded,
		loading,
		truncated,
		error,
		canCreate,
		canViewArchive,
		archiveView,
		cached,
		onToggle,
		onCreate,
		onRetry
	}: Props = $props();
	let query = $state('');
	let rows = $derived(documentRows(roots, { expanded, query }));
</script>

<aside class="rs-panel min-w-0 self-start" aria-labelledby="document-tree-heading">
	<div class="space-y-3 border-b border-border p-3">
		<div class="flex items-center justify-between gap-2">
			<h2 id="document-tree-heading" class="text-sm font-semibold text-foreground">
				Document tree
			</h2>
			{#if canCreate}
				<div class="flex gap-1">
					<button
						type="button"
						class="rs-control px-2 py-1.5 text-xs"
						onclick={() => onCreate('document')}
					>
						New document
					</button>
					<button
						type="button"
						class="rs-control px-2 py-1.5 text-xs"
						onclick={() => onCreate('folder')}
					>
						New folder
					</button>
				</div>
			{/if}
		</div>
		<nav aria-label="Document views" class="flex gap-3 text-xs">
			<a
				class={archiveView
					? 'text-muted-foreground hover:text-foreground'
					: 'font-semibold text-foreground'}
				href={resolve('/worlds/[worldId]/documents/[[documentId]]', { worldId })}
				aria-current={!archiveView ? 'page' : undefined}
			>
				Active
			</a>
			{#if canViewArchive}
				<a
					class={archiveView
						? 'font-semibold text-foreground'
						: 'text-muted-foreground hover:text-foreground'}
					href={resolve('/worlds/[worldId]/documents/[[documentId]]?view=archived', { worldId })}
					aria-current={archiveView ? 'page' : undefined}
				>
					Archive
				</a>
			{/if}
		</nav>
		<label class="block">
			<span class="sr-only">Search documents and folders</span>
			<input
				type="search"
				bind:value={query}
				placeholder="Search documents and folders"
				class="rs-control w-full px-2.5 py-1.5 text-sm"
			/>
		</label>
	</div>
	{#if cached}
		<p role="status" class="px-3 pt-3 text-xs text-warning">
			Showing the previously loaded hierarchy.
		</p>
	{/if}
	{#if error}
		<div role="alert" class="space-y-2 p-3 text-sm text-danger">
			<p>{error}</p>
			<button type="button" class="rs-control px-2 py-1.5 text-xs" onclick={onRetry}>
				Retry hierarchy
			</button>
		</div>
	{:else if loading && roots.length === 0}
		<p role="status" class="p-3 text-sm text-muted-foreground">Loading documents…</p>
	{:else if roots.length === 0}
		<p class="p-3 text-sm text-muted-foreground">No documents or folders yet.</p>
	{:else if rows.length === 0}
		<p role="status" class="p-3 text-sm text-muted-foreground">No matching documents or folders.</p>
	{/if}
	{#if truncated}
		<p role="status" class="px-3 pt-3 text-xs text-warning">
			The hierarchy is too large to display in full.
		</p>
	{/if}
	{#if rows.length > 0}
		<nav aria-label="Document hierarchy" class="max-h-[60vh] overflow-auto p-2">
			<ul class="min-w-max">
				{#each rows as { node, depth } (node.id)}
					<li
						class="flex min-h-8 items-center rounded-md hover:bg-surface-hover"
						style:padding-left={`${depth * 0.75}rem`}
					>
						{#if node.children.length > 0 && !query.trim()}
							<button
								type="button"
								class="grid size-7 shrink-0 place-items-center rounded text-xs text-muted-foreground hover:text-foreground"
								aria-expanded={expanded.has(node.id)}
								aria-label={`${expanded.has(node.id) ? 'Collapse' : 'Expand'} ${node.name}`}
								onclick={() => onToggle(node.id)}
							>
								<span aria-hidden="true">{expanded.has(node.id) ? '▾' : '▸'}</span>
							</button>
						{:else}
							<span class="w-7 shrink-0" aria-hidden="true"></span>
						{/if}
						<a
							href={resolve('/worlds/[worldId]/documents/[[documentId]]', {
								worldId,
								documentId: node.id
							})}
							aria-current={!archiveView && activeId === node.id ? 'page' : undefined}
							class={[
								'flex min-h-8 flex-1 items-center gap-2 rounded px-1.5 text-sm',
								!archiveView && activeId === node.id
									? 'bg-surface-active text-foreground'
									: 'text-muted-foreground'
							]}
						>
							<span class="text-xs" aria-label={node.kind}>
								{node.kind === 'folder' ? '▰' : '▫'}
							</span>
							<span>{node.name}</span>
						</a>
					</li>
				{/each}
			</ul>
		</nav>
	{/if}
</aside>
