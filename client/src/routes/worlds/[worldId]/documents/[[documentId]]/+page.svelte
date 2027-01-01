<script module lang="ts">
	import { SvelteMap } from 'svelte/reactivity';
	import type { DocumentNode, DocumentResult, DocumentTreeNode } from '#lib/api/documents.ts';

	interface WorkspaceSnapshot {
		tree?: { roots: DocumentTreeNode[]; truncated: boolean };
		nodes: Map<string, DocumentResult<DocumentNode>>;
	}

	const snapshots = new SvelteMap<string, WorkspaceSnapshot>();

	function remember(scope: string): WorkspaceSnapshot {
		const snapshot = snapshots.get(scope);
		if (snapshot) return snapshot;
		const next: WorkspaceSnapshot = { nodes: new Map() };
		snapshots.set(scope, next);
		const oldest = snapshots.keys().next();
		if (snapshots.size > 12 && !oldest.done) snapshots.delete(oldest.value);
		return next;
	}
</script>

<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { SvelteSet } from 'svelte/reactivity';
	import type { PageProps } from './$types';
	import {
		DocumentApiError,
		getDocument,
		getDocumentTree,
		listDocuments,
		type DocumentKind
	} from '#lib/api/documents.ts';
	import { generateUuid } from '#lib/api/cards.ts';
	import DocumentOperationDialog from '#lib/components/DocumentOperationDialog.svelte';
	import DocumentSidebar from '#lib/components/DocumentSidebar.svelte';
	import SyncStatusIndicator from '#lib/components/sync/SyncStatusIndicator.svelte';
	import {
		documentRows,
		invalidMoveParents,
		type DocumentAction,
		type DocumentDraft
	} from '#lib/documents/hierarchy.ts';
	import {
		DOCUMENT_RESOURCE_TYPE,
		SyncStorageError,
		operationToDocumentApiError,
		resourceKey as makeResourceKey,
		syncCoordinator,
		type AckEvent
	} from '#lib/sync/index.ts';
	import { formatWorldTimestamp } from '#lib/worlds/form.ts';

	let { data }: PageProps = $props();
	let worldId = $derived(page.params.worldId ?? '');
	let documentId = $derived(page.params.documentId ?? '');
	let accountId = $derived(data.session.account?.id ?? '');
	let archiveView = $derived(page.url.searchParams.get('view') === 'archived');
	let scope = $derived(JSON.stringify([data.session.account?.id, worldId]));
	let loadedScope = '';
	let loadedNode = '';
	let archiveLoaded = false;
	let treeSeq = 0;
	let nodeSeq = 0;
	let archiveSeq = 0;
	let roots = $state.raw<DocumentTreeNode[]>([]);
	let expanded = new SvelteSet<string>();
	let truncated = $state(false);
	let treeLoading = $state(true);
	let treeCached = $state(false);
	let treeError = $state('');
	let worldCaps = $state<{ create: boolean; viewArchive: boolean }>({
		create: false,
		viewArchive: false
	});

	let selection = $state.raw<DocumentResult<DocumentNode> | null>(null);
	let nodeLoading = $state(false);
	let nodeCached = $state(false);
	let nodeError = $state('');
	let archiveNodes = $state.raw<DocumentNode[]>([]);
	let archiveLoading = $state(false);
	let archiveCursor = $state<string | null>(null);
	let archiveError = $state('');
	let online = $state(true);

	let draft = $state<DocumentDraft | null>(null);
	let target = $state.raw<DocumentResult<DocumentNode> | null>(null);
	let idempotencyKey = '';
	let submittedCreate = '';
	let reorderDirection = 0;
	let busy = $state(false);
	let conflict = $state(false);
	let fieldErrors = $state<Record<string, string>>({});
	let operationError = $state('');
	let notice = $state('');

	let allRows = $derived(documentRows(roots));
	let node = $derived(selection?.value);
	let parent = $derived(
		allRows.find(({ node: candidate }) => candidate.id === node?.parentId)?.node
	);
	let ready = $derived(online && !treeCached && !treeError && !treeLoading);
	let detailReady = $derived(ready && !nodeCached && !nodeLoading && !nodeError);
	let siblings = $derived(
		allRows.filter(({ node: item }) => item.parentId === node?.parentId).map(({ node }) => node)
	);
	let siblingIndex = $derived(siblings.findIndex((sibling) => sibling.id === node?.id));
	let invalidParents = $derived(
		draft?.action === 'move' && target
			? invalidMoveParents(roots, target.value.id)
			: new Set<string>()
	);
	let parentChoices = $derived(allRows.filter(({ node: item }) => !invalidParents.has(item.id)));
	let destinationSiblings = $derived(
		allRows
			.filter(
				({ node: item }) =>
					item.parentId === (draft?.parentId || null) && item.id !== target?.value.id
			)
			.map(({ node }) =>
				target && target.value.parentId === node.parentId && target.value.position < node.position
					? { ...node, position: node.position - 1 }
					: node
			)
	);

	function errorText(error: unknown): string {
		return error instanceof DocumentApiError
			? error.message
			: 'An unexpected error occurred. Try again.';
	}

	function createTempResourceId(key: string): string {
		return `pending:${key}`;
	}

	function nodeSyncKeyFor(id: string): string {
		return accountId && worldId
			? makeResourceKey(accountId, worldId, DOCUMENT_RESOURCE_TYPE, id)
			: '';
	}

	function tempCreateSyncKeyFor(key: string): string {
		return nodeSyncKeyFor(createTempResourceId(key));
	}

	function emptyDocumentCapabilities(): DocumentResult<DocumentNode>['capabilities'] {
		return {
			create: false,
			viewArchive: false,
			createChild: false,
			update: false,
			archive: false,
			restore: false
		};
	}

	function resultFromDocumentAck(
		ack: AckEvent | undefined,
		action: DocumentAction,
		source: DocumentResult<DocumentNode> | null
	): DocumentResult<DocumentNode> | undefined {
		if (action === 'archive') return undefined;
		const canonical = ack?.ack.canonicalPayload as DocumentNode | undefined;
		if (!canonical) return undefined;
		return {
			value: canonical,
			etag: ack?.ack.serverVersion ?? `"${canonical.version}"`,
			capabilities:
				action === 'create' || !source ? emptyDocumentCapabilities() : { ...source.capabilities }
		};
	}

	function expandAncestors(id: string) {
		let parentId = allRows.find(({ node }) => node.id === id)?.node.parentId;
		while (parentId) {
			expanded.add(parentId);
			parentId = allRows.find(({ node }) => node.id === parentId)?.node.parentId;
		}
	}

	async function loadTree() {
		const id = worldId;
		const key = scope;
		const seq = ++treeSeq;
		treeLoading = true;
		treeError = '';
		try {
			const result = await getDocumentTree(id);
			if (seq !== treeSeq || key !== scope) return;
			const snapshot = remember(key);
			snapshot.tree = result.value;
			roots = result.value.roots;
			truncated = result.value.truncated;
			treeCached = false;
			worldCaps = result.capabilities;
			expandAncestors(documentId);
			if (archiveView && worldCaps.viewArchive && !archiveLoaded) void loadArchive();
		} catch (error) {
			if (seq !== treeSeq || key !== scope) return;
			if (error instanceof DocumentApiError && [401, 403, 404].includes(error.status)) {
				snapshots.delete(key);
				roots = [];
				selection = null;
				archiveNodes = [];
				worldCaps = { create: false, viewArchive: false };
			}
			const cached = snapshots.get(key)?.tree;
			if (error instanceof DocumentApiError && error.status === 0 && cached) {
				roots = cached.roots;
				truncated = cached.truncated;
				treeCached = true;
				expandAncestors(documentId);
			} else treeError = errorText(error);
		} finally {
			if (seq === treeSeq) treeLoading = false;
		}
	}

	async function loadNode(id: string) {
		const key = scope;
		const seq = ++nodeSeq;
		selection = null;
		nodeError = '';
		nodeCached = false;
		nodeLoading = Boolean(id);
		if (!id) return;
		try {
			const result = await getDocument(worldId, id);
			if (seq !== nodeSeq || key !== scope) return;
			selection = result;
			const nodes = remember(key).nodes;
			nodes.delete(id);
			nodes.set(id, result);
			const oldest = nodes.keys().next();
			if (nodes.size > 80 && !oldest.done) nodes.delete(oldest.value);
			expandAncestors(id);
		} catch (error) {
			if (seq !== nodeSeq || key !== scope) return;
			const nodes = snapshots.get(key)?.nodes;
			const cached = nodes?.get(id);
			if (error instanceof DocumentApiError && error.status === 0 && cached) {
				selection = cached;
				nodeCached = true;
			} else {
				nodes?.delete(id);
				nodeError = errorText(error);
			}
		} finally {
			if (seq === nodeSeq) nodeLoading = false;
		}
	}

	async function loadArchive(cursor?: string) {
		const key = scope;
		const seq = ++archiveSeq;
		archiveLoading = true;
		archiveError = '';
		archiveLoaded = true;
		try {
			const { value } = await listDocuments(worldId, { includeArchived: true, cursor });
			if (seq !== archiveSeq || key !== scope) return;
			const archived = value.items.filter((item) => item.status === 'archived');
			archiveNodes = cursor
				? Array.from(
						new Map([...archiveNodes, ...archived].map((item) => [item.id, item])).values()
					)
				: archived;
			archiveCursor = value.nextCursor;
		} catch (error) {
			if (seq !== archiveSeq || key !== scope) return;
			if (error instanceof DocumentApiError && [401, 403, 404].includes(error.status)) {
				archiveNodes = [];
				archiveCursor = null;
				worldCaps.viewArchive = false;
			}
			archiveError = errorText(error);
		} finally {
			if (seq === archiveSeq) archiveLoading = false;
		}
	}

	function refresh() {
		void loadTree();
		void loadNode(documentId);
		if (archiveView && worldCaps.viewArchive) void loadArchive();
	}

	afterNavigate(() => {
		online = navigator.onLine;
		const changedWorld = loadedScope !== scope;
		if (changedWorld) {
			loadedScope = scope;
			loadedNode = '';
			roots = [];
			expanded.clear();
			treeCached = false;
			archiveLoaded = false;
			archiveSeq += 1;
			archiveLoading = false;
			archiveNodes = [];
			archiveError = '';
			archiveCursor = null;
			worldCaps = { create: false, viewArchive: false };
			draft = null;
			busy = false;
			notice = '';
			void loadTree();
		}
		if (changedWorld || documentId !== loadedNode) {
			loadedNode = documentId;
			if (!busy) draft = null;
			void loadNode(documentId);
		}
		if (archiveView && worldCaps.viewArchive && !archiveLoaded) void loadArchive();
	});

	function actionAllowed(action: DocumentAction, result: DocumentResult<DocumentNode> | null) {
		if (!ready) return false;
		if (action === 'create')
			return result ? detailReady && result.capabilities.createChild : worldCaps.create;
		if (!result?.etag || !detailReady) return false;
		if (action === 'archive') return result.capabilities.archive;
		if (action === 'restore') return result.capabilities.restore;
		return result.capabilities.update;
	}

	function start(
		action: DocumentAction,
		kind: DocumentKind,
		source: DocumentResult<DocumentNode> | null = null
	) {
		if (!actionAllowed(action, source)) return;
		target = source;
		draft = {
			action,
			kind,
			name: action === 'create' ? '' : (source?.value.name ?? ''),
			parentId: (action === 'create' ? source?.value.id : source?.value.parentId) ?? '',
			position: '',
			restoreAsRoot: false
		};
		idempotencyKey = generateUuid();
		submittedCreate = '';
		fieldErrors = {};
		operationError = '';
		conflict = false;
		notice = '';
	}

	function reorder(direction: number) {
		const neighbor = siblings[siblingIndex + direction];
		if (!selection || siblingIndex < 0 || !neighbor) return;
		start('reorder', selection.value.kind, selection);
		if (draft?.action !== 'reorder') return;
		reorderDirection = direction;
		draft.position = String(neighbor.position);
		void submit();
	}

	async function reloadTarget() {
		if (!target || !draft || busy) return;
		const key = scope;
		busy = true;
		try {
			const latest = await getDocument(worldId, target.value.id);
			if (key !== scope) return;
			target = latest;
			selection = latest;
			const targetSyncKey = nodeSyncKeyFor(latest.value.id);
			if (targetSyncKey) {
				for (const operation of syncCoordinator().getOperationsForResource(targetSyncKey)) {
					if (operation.status === 'conflict') {
						await syncCoordinator().cancelOperation(operation.operationId);
					}
				}
			}
			await loadTree();
			if (key !== scope || !draft) return;
			if (draft.action === 'reorder') {
				const neighbor = siblings[siblingIndex + reorderDirection];
				draft.position = neighbor ? String(neighbor.position) : '';
			}
			operationError =
				draft.action === 'reorder' && !draft.position
					? 'The item can no longer move in that direction.'
					: `Current version loaded. Review “${latest.value.name}” before retrying.`;
			conflict = false;
		} catch (error) {
			if (key === scope) operationError = errorText(error);
		} finally {
			if (key === scope) busy = false;
		}
	}

	function applyOperationError(error: unknown, action: DocumentAction) {
		const visibleFields =
			action === 'create'
				? ['name', 'parentId']
				: action === 'rename'
					? ['name']
					: action === 'move'
						? ['parentId', 'position']
						: action === 'restore' && draft?.parentId
							? ['restoreAsRoot']
							: [];
		const other: string[] = [];
		if (error instanceof DocumentApiError) {
			conflict = error.status === 412 || error.status === 428;
			for (const [field, values] of Object.entries(error.fieldErrors)) {
				if (visibleFields.includes(field)) fieldErrors[field] = values.join(' ');
				else other.push(`${field}: ${values.join(' ')}`);
			}
			if (
				error.code === 'document_name_conflict' &&
				visibleFields.includes('name') &&
				!fieldErrors.name
			)
				fieldErrors.name = error.message;
		}
		operationError = [errorText(error), ...other].join(' ');
	}

	async function finishDocumentAction(
		id: string,
		key: string,
		action: DocumentAction,
		kind: DocumentKind,
		result: DocumentResult<DocumentNode> | undefined
	) {
		snapshots.delete(key);
		if (key !== scope) return;
		draft = null;
		if (result) {
			selection = result;
			remember(key).nodes.set(result.value.id, result);
		}
		archiveLoaded = false;
		notice = {
			create: `${kind === 'folder' ? 'Folder' : 'Document'} created.`,
			rename: 'Name updated.',
			reorder: 'Order updated.',
			move: 'Location updated.',
			archive: 'Item archived.',
			restore: 'Item restored.'
		}[action];
		await loadTree();
		if (key !== scope) return;
		if (result?.value.parentId) expanded.add(result.value.parentId);
		if (action === 'archive') {
			await goto(resolve('/worlds/[worldId]/documents/[[documentId]]', { worldId: id }));
		} else if (result && (action === 'create' || action === 'restore')) {
			await goto(
				resolve('/worlds/[worldId]/documents/[[documentId]]', {
					worldId: id,
					documentId: result.value.id
				})
			);
		}
	}

	async function submit(event?: SubmitEvent) {
		event?.preventDefault();
		if (!draft || busy || conflict || !actionAllowed(draft.action, target)) return;
		fieldErrors = {};
		operationError = '';
		const { action, kind, name, parentId, position, restoreAsRoot } = draft;
		const trimmed = name.trim();
		if (
			(action === 'create' || action === 'rename') &&
			(!trimmed || Array.from(trimmed).length > 200)
		) {
			fieldErrors.name = 'Enter a name between 1 and 200 characters.';
			return;
		}
		if (action === 'reorder' && !position) return;
		const id = worldId;
		const key = scope;
		const selected = target;
		if (!accountId) {
			operationError = 'Sign in again to save document changes.';
			return;
		}
		busy = true;
		try {
			let syncResourceKey = '';
			let operationId = '';
			if (action === 'create') {
				const input = { kind, name: trimmed, parentId: parentId || null };
				const payload = JSON.stringify(input);
				if (submittedCreate && submittedCreate !== payload) {
					const oldKey = idempotencyKey;
					idempotencyKey = generateUuid();
					const oldSyncKey = tempCreateSyncKeyFor(oldKey);
					if (oldSyncKey) await syncCoordinator().discardLocalDraft(oldSyncKey);
				}
				if (!idempotencyKey) idempotencyKey = generateUuid();
				submittedCreate = payload;
				const tempId = createTempResourceId(idempotencyKey);
				syncResourceKey = nodeSyncKeyFor(tempId);
				const queued = await syncCoordinator().queueLocalChange({
					accountId,
					worldId: id,
					resourceType: DOCUMENT_RESOURCE_TYPE,
					resourceId: tempId,
					operationType: 'create',
					payload: { input },
					localPayload: { action, draft: { ...draft }, input },
					baseVersion: null,
					idempotencyKey,
					autoFlush: false,
					retryConflict: true
				});
				operationId = queued.operation.operationId;
			} else if (selected?.etag) {
				const targetId = selected.value.id;
				syncResourceKey = nodeSyncKeyFor(targetId);
				let operationType = '';
				let payload: unknown = {};
				switch (action) {
					case 'rename':
						operationType = 'update';
						payload = { name: trimmed };
						break;
					case 'reorder':
						operationType = 'update';
						payload = { position: Number(position) };
						break;
					case 'move':
						operationType = 'move';
						payload = {
							parentId: parentId || null,
							...(position ? { position: Number(position) } : {})
						};
						break;
					case 'archive':
						operationType = 'archive';
						break;
					case 'restore':
						operationType = 'restore';
						payload = { restoreAsRoot };
						break;
				}
				if (!operationType) return;
				const queued = await syncCoordinator().queueLocalChange({
					accountId,
					worldId: id,
					resourceType: DOCUMENT_RESOURCE_TYPE,
					resourceId: targetId,
					operationType,
					payload,
					localPayload: { action, draft: { ...draft }, baseVersion: selected.etag },
					baseVersion: selected.etag,
					autoFlush: false,
					retryConflict: true
				});
				operationId = queued.operation.operationId;
			}
			if (!syncResourceKey) return;
			await syncCoordinator().flushResource(syncResourceKey, {
				force: true,
				ignoreOffline: true
			});
			if (key !== scope) return;
			const unresolved = syncCoordinator().getOperation(operationId);
			if (unresolved) {
				applyOperationError(operationToDocumentApiError(unresolved), action);
				return;
			}
			const ack = syncCoordinator().getLastAck(syncResourceKey);
			const result = resultFromDocumentAck(ack, action, selected);
			await finishDocumentAction(id, key, action, kind, result);
		} catch (error) {
			if (key !== scope) return;
			if (error instanceof DocumentApiError) applyOperationError(error, action);
			else if (error instanceof SyncStorageError) operationError = error.message;
			else operationError = errorText(error);
		} finally {
			if (key === scope) busy = false;
		}
	}
</script>

<svelte:head>
	<title>{node?.name ?? 'Documents'} · Rossete</title>
</svelte:head>

<svelte:window
	onoffline={() => (online = false)}
	ononline={() => {
		online = true;
		refresh();
	}}
/>

<div class="space-y-4">
	<nav aria-label="Breadcrumb" class="flex items-center gap-2 text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true">/</span>
		<a href={resolve('/worlds/[worldId]', { worldId })} class="hover:text-foreground">
			World overview
		</a>
		<span aria-hidden="true">/</span>
		<span aria-current="page">Documents</span>
	</nav>

	<div class="grid gap-4 lg:grid-cols-[minmax(17rem,23rem)_minmax(0,1fr)]">
		{#key worldId}
			<DocumentSidebar
				{worldId}
				activeId={documentId}
				{roots}
				{expanded}
				loading={treeLoading}
				{truncated}
				error={treeError}
				canCreate={ready && worldCaps.create}
				canViewArchive={worldCaps.viewArchive}
				{archiveView}
				cached={treeCached}
				onToggle={(id: string) => {
					if (expanded.has(id)) expanded.delete(id);
					else expanded.add(id);
				}}
				onCreate={(kind: DocumentKind) => start('create', kind)}
				onRetry={() => void loadTree()}
			/>
		{/key}

		<section class="rs-panel min-w-0 space-y-4 p-5" aria-labelledby="document-heading">
			{#if !online || nodeCached}
				<p role="status" class="text-sm text-warning">
					Connection unavailable. Documents are read-only until you reconnect.
				</p>
			{/if}
			{#if notice}
				<p role="status" class="text-sm text-success">{notice}</p>
			{/if}
			{#if !draft && operationError}
				<p role="alert" class="text-sm text-danger">{operationError}</p>
			{/if}

			{#if archiveView && !documentId}
				<h1 id="document-heading" class="text-xl font-semibold text-foreground">
					Archived documents and folders
				</h1>
				{#if archiveError}
					<div role="alert" class="space-y-2 text-sm text-danger">
						<p>{archiveError}</p>
						<button
							type="button"
							class="rs-control px-3 py-1.5 text-sm"
							onclick={() => void loadArchive()}
						>
							Retry archive
						</button>
					</div>
				{:else if treeLoading || archiveLoading}
					<p role="status" class="text-sm text-muted-foreground">Loading archive…</p>
				{:else if !worldCaps.viewArchive}
					<p role="alert" class="text-sm text-muted-foreground">
						The archive is unavailable for this World.
					</p>
				{:else if archiveNodes.length === 0 && !archiveCursor}
					<p class="text-sm text-muted-foreground">No archived documents or folders.</p>
				{/if}
				{#if archiveNodes.length}
					<ul class="divide-y divide-border">
						{#each archiveNodes as item (item.id)}
							<li>
								<a
									href={resolve('/worlds/[worldId]/documents/[[documentId]]?view=archived', {
										worldId,
										documentId: item.id
									})}
									class="flex justify-between gap-3 px-1 py-2 text-sm text-foreground hover:bg-surface-hover"
								>
									<span>{item.name}</span><span class="text-muted-foreground capitalize">
										{item.kind}
									</span>
								</a>
							</li>
						{/each}
					</ul>
				{/if}
				{#if archiveCursor}
					<button
						type="button"
						class="rs-control px-3 py-2 text-sm"
						disabled={archiveLoading}
						onclick={() => void loadArchive(archiveCursor ?? undefined)}
					>
						Load more archived items
					</button>
				{/if}
			{:else if nodeLoading}
				<h1 id="document-heading" class="text-xl font-semibold text-foreground">Documents</h1>
				<p role="status" class="text-sm text-muted-foreground">Loading document or folder…</p>
			{:else if nodeError}
				<h1 id="document-heading" class="text-xl font-semibold text-foreground">
					Document or folder unavailable
				</h1>
				<p role="alert" class="text-sm text-danger">{nodeError}</p>
				<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					onclick={() => void loadNode(documentId)}
				>
					Retry item
				</button>
			{:else if node}
				<header class="flex flex-wrap items-start justify-between gap-3">
					<div class="min-w-0">
						<p class="text-sm text-muted-foreground capitalize">
							{node.kind}{node.status === 'archived' ? ' · Archived' : ''}
						</p>
						<h1 id="document-heading" class="text-xl font-semibold break-words text-foreground">
							{node.name}
						</h1>
						{#if accountId && node.worldId === worldId}
							<SyncStatusIndicator
								{accountId}
								{worldId}
								resourceType={DOCUMENT_RESOURCE_TYPE}
								resourceId={node.id}
								class="mt-1"
							/>
						{/if}
					</div>
					{#if detailReady && selection?.etag}
						<div class="flex flex-wrap gap-2">
							{#if node.status === 'active'}
								{#if selection.capabilities.update}
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-sm"
										onclick={() => node && start('rename', node.kind, selection)}
									>
										Rename
									</button>
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-sm"
										onclick={() => node && start('move', node.kind, selection)}
									>
										Move
									</button>
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-sm"
										disabled={siblingIndex < 1 || busy}
										onclick={() => reorder(-1)}
									>
										Move up
									</button>
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-sm"
										disabled={siblingIndex < 0 || siblingIndex >= siblings.length - 1 || busy}
										onclick={() => reorder(1)}
									>
										Move down
									</button>
								{/if}
								{#if selection.capabilities.archive}
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-sm text-danger"
										onclick={() => node && start('archive', node.kind, selection)}
									>
										Archive
									</button>
								{/if}
							{:else if selection.capabilities.restore}
								<button
									type="button"
									class="rs-control px-2.5 py-1.5 text-sm"
									onclick={() => node && start('restore', node.kind, selection)}
								>
									Restore
								</button>
							{/if}
						</div>
					{/if}
				</header>
				<dl class="grid gap-3 border-t border-border pt-4 text-sm sm:grid-cols-2">
					<div>
						<dt class="text-xs text-muted-foreground">Location</dt>
						<dd class="mt-1">
							{#if parent}
								<a
									class="text-primary hover:underline"
									href={resolve('/worlds/[worldId]/documents/[[documentId]]', {
										worldId,
										documentId: parent.id
									})}
								>
									{parent.name}
								</a>
							{:else}
								{node.parentId ? 'Parent unavailable' : 'World root'}
							{/if}
						</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">
							{node.status === 'archived' ? 'Archived' : 'Updated'}
						</dt>
						<dd class="mt-1">{formatWorldTimestamp(node.archivedAt ?? node.updatedAt)}</dd>
					</div>
				</dl>
				{#if node.kind === 'document' && node.id === documentId && node.worldId === worldId && data.session.account}
					{#key JSON.stringify([scope, node.id])}
						{#await import('#lib/components/documents/DocumentContent.svelte')}
							<p role="status" class="text-sm text-muted-foreground">Loading document content…</p>
						{:then { default: DocumentContent }}
							<DocumentContent
								accountId={data.session.account.id}
								{worldId}
								{documentId}
								canWrite={node.status === 'active' && selection?.capabilities.update === true}
							/>
						{:catch}
							<p role="alert" class="text-sm text-danger">
								The document editor could not be opened. Reload the page to try again.
							</p>
						{/await}
					{/key}
				{/if}
				{#if node.status === 'active'}
					{@const children =
						allRows.find(({ node: item }) => item.id === node?.id)?.node.children ?? []}
					<div class="space-y-2 border-t border-border pt-4">
						<div class="flex flex-wrap items-center justify-between gap-2">
							<h2 class="text-sm font-semibold">Nested items</h2>
							{#if detailReady && selection?.capabilities.createChild}
								<div class="flex flex-wrap gap-2">
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-xs"
										onclick={() => start('create', 'document', selection)}
									>
										Add child document
									</button>
									<button
										type="button"
										class="rs-control px-2.5 py-1.5 text-xs"
										onclick={() => start('create', 'folder', selection)}
									>
										Add child folder
									</button>
								</div>
							{/if}
						</div>
						{#if children.length}
							<ul class="divide-y divide-border">
								{#each children as child (child.id)}
									<li>
										<a
											href={resolve('/worlds/[worldId]/documents/[[documentId]]', {
												worldId,
												documentId: child.id
											})}
											class="block px-1 py-2 text-sm hover:bg-surface-hover"
										>
											{child.name}
										</a>
									</li>
								{/each}
							</ul>
						{:else}
							<p class="text-sm text-muted-foreground">No nested items.</p>
						{/if}
					</div>
				{/if}
			{:else}
				<h1 id="document-heading" class="text-xl font-semibold text-foreground">Documents</h1>
				<p class="text-sm text-muted-foreground">Select a document or folder from the tree.</p>
			{/if}
		</section>
	</div>
</div>

{#if draft}
	<DocumentOperationDialog
		bind:draft
		parents={parentChoices}
		siblings={destinationSiblings}
		{fieldErrors}
		error={operationError}
		hasConflict={conflict}
		{busy}
		canSave={actionAllowed(draft.action, target) &&
			(draft.action !== 'reorder' || Boolean(draft.position))}
		onClose={() => {
			if (!busy) draft = null;
		}}
		onSubmit={submit}
		onReload={() => void reloadTarget()}
	/>
{/if}
