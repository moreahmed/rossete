<script lang="ts">
	import { onMount } from 'svelte';
	import { SvelteURLSearchParams } from 'svelte/reactivity';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import Modal from '#lib/components/Modal.svelte';
	import {
		WorldApiError,
		createWorld,
		deleteWorld,
		etagForWorld,
		getWorld,
		listDeletedWorlds,
		listWorlds,
		restoreWorld,
		type World
	} from '#lib/api/worlds.ts';
	import {
		colorModeLabel,
		emptyWorldForm,
		formatWorldTimestamp,
		mapWorldFieldErrors,
		toCreateWorldInput,
		validateWorldForm,
		type WorldFormValues
	} from '#lib/worlds/form.ts';
	import { dispatchWorldsChanged } from '#lib/worlds/events.ts';

	let { data }: PageProps = $props();

	interface PageErrorState {
		title: string;
		message: string;
		status: number;
	}

	type ListView = 'active' | 'deleted';

	let view = $state<ListView>(
		page.url.searchParams.get('view') === 'deleted' ? 'deleted' : 'active'
	);
	let deleteNotice = $state(page.url.searchParams.get('notice') === 'deleted');
	let initialQuery = page.url.searchParams.get('query') ?? '';
	let initialCursor = page.url.searchParams.get('cursor');

	let worlds = $state<World[]>([]);
	let nextCursor = $state<string | null>(null);
	let currentCursor = $state<string | null>(null);
	let cursorStack = $state<string[]>([]);
	let loading = $state(false);
	let loadedOnce = $state(false);
	let pageError = $state<PageErrorState | null>(null);
	let query = $state(initialQuery);

	let actionMessage = $state<string | null>(null);
	let actionError = $state<string | null>(null);
	let actionCanRefresh = $state(false);
	let busyId = $state<string | null>(null);

	// Create dialog state.
	let createOpen = $state(false);
	let createForm = $state<WorldFormValues>(emptyWorldForm());
	let createErrors = $state<Record<string, string>>({});
	let createGeneralError = $state<string | null>(null);
	let createSubmitting = $state(false);

	// Delete confirmation dialog state.
	let deleteTarget = $state<World | null>(null);
	let deleteError = $state<string | null>(null);
	let deleteConflict = $state(false);
	let deleteReloading = $state(false);
	let deleteReloadError = $state<string | null>(null);
	let deleteReloadNotice = $state<string | null>(null);
	let deleteSubmitting = $state(false);

	function errorText(error: unknown): string {
		if (error instanceof WorldApiError) {
			if (error.status === 0) return error.message;
			if (error.retryAfterSeconds !== null) {
				return `${error.message} Try again in ${error.retryAfterSeconds} seconds.`;
			}
			return error.message;
		}
		return 'An unexpected error occurred. Try again.';
	}

	function toPageError(error: unknown, fallbackTitle: string): PageErrorState {
		if (error instanceof WorldApiError) {
			let title = fallbackTitle;
			let status = error.status;
			if (error.status === 0) title = 'Connection problem';
			else if (error.status === 401) title = 'Authentication required';
			else if (error.status === 403) {
				title = 'Permission denied';
				status = 403;
			} else if (error.status === 503 || error.code === 'service_unavailable') {
				title = 'World service temporarily unavailable';
				status = 503;
			}
			let message = errorText(error);
			if (error.status === 403 && view === 'deleted' && !error.message) {
				message = 'Deleted Worlds are available to World owners.';
			}
			return { title, message, status };
		}
		return {
			title: fallbackTitle,
			message: 'An unexpected error occurred. Try again.',
			status: 500
		};
	}

	function syncUrl() {
		if (typeof window === 'undefined') return;
		const params = new SvelteURLSearchParams();
		if (view === 'deleted') params.set('view', 'deleted');
		if (view === 'active' && query.trim()) params.set('query', query.trim());
		if (currentCursor) params.set('cursor', currentCursor);
		const search = params.toString();
		window.history.replaceState({}, '', search ? `/worlds?${search}` : '/worlds');
	}

	async function fetchPage(cursor: string | null, clearList = false): Promise<boolean> {
		loading = true;
		pageError = null;
		actionError = null;
		actionCanRefresh = false;
		if (clearList) {
			worlds = [];
			nextCursor = null;
		}
		try {
			const result =
				view === 'active'
					? await listWorlds({
							query: query.trim() || undefined,
							cursor: cursor ?? undefined,
							limit: 25
						})
					: await listDeletedWorlds({
							cursor: cursor ?? undefined,
							limit: 25
						});
			worlds = result.items;
			nextCursor = result.nextCursor;
			currentCursor = cursor;
			loadedOnce = true;
			syncUrl();
			return true;
		} catch (error) {
			loadedOnce = true;
			pageError = toPageError(
				error,
				view === 'deleted' ? 'Unable to load deleted Worlds' : 'Unable to load Worlds'
			);
			return false;
		} finally {
			loading = false;
		}
	}

	async function applyFilters() {
		if (loading) return;
		cursorStack = [];
		await fetchPage(null);
	}

	async function clearSearch() {
		query = '';
		cursorStack = [];
		await fetchPage(null);
	}

	async function nextPage() {
		if (!nextCursor || loading) return;
		const previous = currentCursor;
		const target = nextCursor;
		const ok = await fetchPage(target);
		if (ok) cursorStack = [...cursorStack, previous ?? ''];
	}

	async function previousPage() {
		if (!cursorStack.length || loading) return;
		const target = cursorStack[cursorStack.length - 1];
		const ok = await fetchPage(target === '' ? null : target);
		if (ok) cursorStack = cursorStack.slice(0, -1);
	}

	async function switchView(nextView: ListView) {
		if (nextView === view || loading) return;
		view = nextView;
		query = '';
		cursorStack = [];
		currentCursor = null;
		actionMessage = null;
		actionError = null;
		actionCanRefresh = false;
		deleteNotice = false;
		await fetchPage(null, true);
	}

	onMount(() => {
		cursorStack = [];
		void fetchPage(initialCursor);
	});

	function openCreate() {
		createForm = emptyWorldForm();
		createErrors = {};
		createGeneralError = null;
		createOpen = true;
	}

	function closeCreate() {
		if (createSubmitting) return;
		createOpen = false;
	}

	async function submitCreate(event: SubmitEvent) {
		event.preventDefault();
		if (createSubmitting) return;

		createGeneralError = null;
		const clientErrors = validateWorldForm(createForm);
		createErrors = clientErrors;
		if (Object.keys(clientErrors).length > 0) return;

		createSubmitting = true;
		try {
			const { world } = await createWorld(toCreateWorldInput(createForm));
			createOpen = false;
			createForm = emptyWorldForm();
			createErrors = {};
			createGeneralError = null;
			deleteNotice = false;
			actionMessage = `World "${world.name}" created. You are its owner.`;
			actionError = null;
			view = 'active';
			query = '';
			cursorStack = [];
			currentCursor = null;
			dispatchWorldsChanged();
			await fetchPage(null, true);
		} catch (error) {
			if (error instanceof WorldApiError) {
				const { mapped, unmapped } = mapWorldFieldErrors(error.fieldErrors);
				createErrors = mapped;
				if (
					Object.keys(mapped).length === 0 ||
					unmapped.length > 0 ||
					error.status === 0 ||
					error.status === 401 ||
					error.status === 403 ||
					error.status === 409 ||
					error.status === 412 ||
					error.status === 428 ||
					error.status === 503
				) {
					createGeneralError = [errorText(error), ...unmapped].join(' ');
				}
			} else {
				createGeneralError = 'An unexpected error occurred. Try again.';
			}
		} finally {
			createSubmitting = false;
		}
	}

	function canDelete(world: World): boolean {
		if (data.session.isSuperAdmin) return true;
		return Boolean(data.session.account?.id && data.session.account.id === world.ownerAccountId);
	}

	function isConflictError(error: unknown): boolean {
		return (
			error instanceof WorldApiError &&
			(error.status === 409 ||
				error.status === 412 ||
				error.status === 428 ||
				error.code === 'stale_version' ||
				error.code === 'version_conflict' ||
				error.code === 'invalid_state')
		);
	}

	function openDelete(world: World) {
		deleteTarget = world;
		deleteError = null;
		deleteConflict = false;
		deleteReloadError = null;
		deleteReloadNotice = null;
	}

	function closeDelete() {
		if (deleteSubmitting) return;
		deleteTarget = null;
		deleteError = null;
		deleteConflict = false;
		deleteReloadError = null;
		deleteReloadNotice = null;
	}

	async function reloadDeleteTarget() {
		const target = deleteTarget;
		if (!target || deleteReloading) return;
		deleteReloading = true;
		deleteReloadError = null;
		deleteReloadNotice = null;
		try {
			const result = await getWorld(target.id);
			deleteTarget = result.world;
			worlds = worlds.map((item) => (item.id === result.world.id ? result.world : item));
			deleteError = null;
			deleteConflict = false;
			deleteReloadNotice = `Latest version loaded (version ${result.world.version}). Confirm deletion again to continue.`;
		} catch (error) {
			deleteReloadError = errorText(error);
		} finally {
			deleteReloading = false;
		}
	}

	async function confirmDelete(event: SubmitEvent) {
		event.preventDefault();
		const target = deleteTarget;
		if (!target || deleteSubmitting) return;

		deleteSubmitting = true;
		deleteError = null;
		deleteConflict = false;
		deleteReloadError = null;
		deleteReloadNotice = null;
		try {
			await deleteWorld(target.id, etagForWorld(target));
			deleteTarget = null;
			actionMessage = `World "${target.name}" deleted. Its content is retained and can be restored from Deleted Worlds.`;
			actionError = null;
			actionCanRefresh = false;
			dispatchWorldsChanged();
			await fetchPage(currentCursor);
		} catch (error) {
			deleteError = errorText(error);
			deleteConflict = isConflictError(error);
		} finally {
			deleteSubmitting = false;
		}
	}

	async function restore(world: World) {
		if (busyId) return;
		busyId = world.id;
		actionError = null;
		actionCanRefresh = false;
		actionMessage = null;
		try {
			const restored = await restoreWorld(world.id, etagForWorld(world));
			actionMessage = `World "${restored.world.name}" restored to active Worlds.`;
			dispatchWorldsChanged();
			await fetchPage(currentCursor);
		} catch (error) {
			actionError = errorText(error);
			actionCanRefresh = true;
		} finally {
			busyId = null;
		}
	}

	let searchActive = $derived(view === 'active' && query.trim() !== '');

	function updateQuery(event: Event) {
		query = (event.currentTarget as HTMLInputElement).value;
	}
</script>

<svelte:head>
	<title>Worlds · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<header class="flex flex-wrap items-start justify-between gap-4">
		<div class="max-w-2xl">
			<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">Workspace</p>
			<h1 class="mt-2 text-3xl font-semibold tracking-tight text-foreground">Worlds</h1>
			<p class="mt-2 text-sm leading-6 text-muted-foreground">
				Create and manage your creative universes. A World is the shared container for its
				documents, Cards, settings, and collaborators.
			</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-60"
				disabled={loading}
				onclick={() => void fetchPage(currentCursor)}
			>
				Refresh
			</button>
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
				onclick={openCreate}
			>
				Create World
			</button>
		</div>
	</header>

	<div class="flex flex-wrap items-center gap-2" role="tablist" aria-label="World lists">
		<button
			type="button"
			role="tab"
			aria-selected={view === 'active'}
			class="min-h-9 rounded-md border px-3.5 py-2 text-sm font-medium transition-colors {view ===
			'active'
				? 'border-border-strong bg-surface-active text-foreground'
				: 'border-transparent text-muted-foreground hover:bg-surface-hover hover:text-foreground'}"
			onclick={() => void switchView('active')}
		>
			Active Worlds
		</button>
		<button
			type="button"
			role="tab"
			aria-selected={view === 'deleted'}
			class="min-h-9 rounded-md border px-3.5 py-2 text-sm font-medium transition-colors {view ===
			'deleted'
				? 'border-border-strong bg-surface-active text-foreground'
				: 'border-transparent text-muted-foreground hover:bg-surface-hover hover:text-foreground'}"
			onclick={() => void switchView('deleted')}
		>
			Deleted Worlds
		</button>
	</div>

	{#if deleteNotice}
		<div
			role="status"
			class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			World deleted. It is hidden from active navigation while its content is retained. Restore it
			from Deleted Worlds when needed.
		</div>
	{/if}
	{#if actionMessage}
		<div
			role="status"
			class="rounded-lg border border-success/40 bg-success/10 px-4 py-3 text-sm text-success"
		>
			{actionMessage}
		</div>
	{/if}
	{#if actionError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{actionError}</span>
			<div class="flex flex-wrap items-center gap-2">
				{#if actionCanRefresh}
					<button
						type="button"
						class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
						disabled={loading}
						onclick={() => void fetchPage(currentCursor)}
					>
						Refresh list
					</button>
				{/if}
				<button
					type="button"
					class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10"
					onclick={() => {
						actionError = null;
						actionCanRefresh = false;
					}}
				>
					Dismiss
				</button>
			</div>
		</div>
	{/if}

	{#if view === 'active'}
		<form
			class="rs-panel flex flex-wrap items-end gap-3 p-4"
			aria-label="World search"
			onsubmit={async (event) => {
				event.preventDefault();
				await applyFilters();
			}}
		>
			<div class="min-w-[14rem] flex-1">
				<label for="world-search" class="block text-xs font-medium text-muted-foreground">
					Search Worlds
				</label>
				<input
					id="world-search"
					type="search"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					placeholder="Search accessible Worlds by name"
					maxlength="200"
					value={query}
					oninput={updateQuery}
				/>
			</div>
			<div class="flex items-center gap-2">
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={loading}
				>
					Search
				</button>
				{#if searchActive}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground"
						disabled={loading}
						onclick={() => void clearSearch()}
					>
						Clear
					</button>
				{/if}
			</div>
		</form>
	{:else}
		<p class="text-sm leading-6 text-muted-foreground">
			Deleted Worlds are hidden from normal navigation. Their documents, Cards, and authorship stay
			attached to the same World and become available again when restored.
		</p>
	{/if}

	{#if pageError}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-4"
		>
			<div>
				<h2 class="text-sm font-semibold text-danger">{pageError.title}</h2>
				<p class="mt-1 text-sm text-muted-foreground">{pageError.message}</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if view === 'deleted' && pageError.status === 403}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
						onclick={() => void switchView('active')}
					>
						Back to active Worlds
					</button>
				{:else}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void fetchPage(currentCursor)}
					>
						Retry
					</button>
				{/if}
			</div>
		</div>
	{/if}

	<section
		class="rs-panel min-w-0 overflow-hidden"
		aria-label={view === 'deleted' ? 'Deleted World list' : 'Active World list'}
		aria-busy={loading}
	>
		<div class="flex flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-3">
			<p class="text-sm text-muted-foreground" aria-live="polite">
				{#if loading && worlds.length === 0}
					Loading Worlds…
				{:else if loading}
					Loading Worlds… Showing the current page until the update arrives.
				{:else if loadedOnce}
					{worlds.length}
					{worlds.length === 1 ? 'World' : 'Worlds'} on this page
				{:else}
					Preparing Worlds…
				{/if}
			</p>
			<div class="flex items-center gap-2 text-sm">
				<span class="text-xs text-muted-foreground">Page {cursorStack.length + 1}</span>
				<button
					type="button"
					class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
					disabled={cursorStack.length === 0 || loading}
					onclick={() => void previousPage()}
				>
					Previous
				</button>
				<button
					type="button"
					class="rs-control px-3 py-1.5 text-sm hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
					disabled={!nextCursor || loading}
					onclick={() => void nextPage()}
				>
					Next
				</button>
			</div>
		</div>

		{#if loading && worlds.length === 0}
			<div class="space-y-3 p-6" aria-busy="true" aria-live="polite">
				<div class="h-4 w-1/3 animate-pulse rounded bg-surface-3"></div>
				<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
				<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
				<div class="h-16 w-full animate-pulse rounded bg-surface-2"></div>
				<span class="sr-only">Loading Worlds…</span>
			</div>
		{:else if !loading && !pageError && loadedOnce && worlds.length === 0}
			<div class="flex flex-col items-start gap-3 p-8">
				{#if view === 'deleted'}
					<h2 class="text-base font-semibold text-foreground">No deleted Worlds</h2>
					<p class="max-w-xl text-sm leading-6 text-muted-foreground">
						Worlds you own that were deleted appear here so you can restore them. Deleted Worlds
						never lose their documents, Cards, or authorship.
					</p>
				{:else if searchActive}
					<h2 class="text-base font-semibold text-foreground">No Worlds match your search</h2>
					<p class="max-w-xl text-sm leading-6 text-muted-foreground">
						Try a different World name or clear the search to see all accessible Worlds.
					</p>
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
						onclick={() => void clearSearch()}
					>
						Clear search
					</button>
				{:else}
					<h2 class="text-base font-semibold text-foreground">No accessible Worlds yet</h2>
					<p class="max-w-xl text-sm leading-6 text-muted-foreground">
						You do not have any active Worlds in your workspace. Create a World to start organizing
						its documents, Cards, and collaborators.
					</p>
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
						onclick={openCreate}
					>
						Create World
					</button>
				{/if}
			</div>
		{:else if worlds.length > 0}
			<ul class="divide-y divide-border">
				{#each worlds as world (world.id)}
					<li class="p-4">
						<div class="flex flex-wrap items-start justify-between gap-4">
							<div class="min-w-0 flex-1">
								<div class="flex flex-wrap items-center gap-2">
									<span
										class="h-2.5 w-2.5 shrink-0 rounded-full border border-border-strong bg-primary"
										style={world.theme?.accentColor
											? `background-color: ${world.theme.accentColor}`
											: undefined}
										aria-hidden="true"
									></span>
									<h2 class="truncate text-base font-semibold text-foreground">{world.name}</h2>
									{#if world.status === 'deleted'}
										<span
											class="rounded-full border border-danger/40 bg-danger/15 px-2 py-0.5 text-[0.68rem] font-medium text-danger"
										>
											Deleted
										</span>
									{/if}
								</div>
								<p class="mt-1.5 line-clamp-2 text-sm leading-6 text-muted-foreground">
									{world.description?.trim() || 'No description yet.'}
								</p>
								<div
									class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-muted-foreground"
								>
									{#if world.genre?.trim()}
										<span class="rounded-full border border-border bg-surface-2 px-2 py-0.5">
											{world.genre}
										</span>
									{/if}
									<span>Theme: {colorModeLabel(world.theme?.colorMode)}</span>
									{#if world.theme?.accentColor}
										<span>Accent {world.theme.accentColor}</span>
									{/if}
									{#if view === 'deleted' && world.deletedAt}
										<span>Deleted {formatWorldTimestamp(world.deletedAt)}</span>
									{:else}
										<span>Updated {formatWorldTimestamp(world.updatedAt)}</span>
									{/if}
									<span>Version {world.version}</span>
								</div>
							</div>

							<div class="flex flex-wrap items-center gap-2">
								{#if view === 'active'}
									<a
										href={resolve('/worlds/[worldId]', { worldId: world.id })}
										class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
									>
										Open World
									</a>
									<a
										href={resolve('/worlds/[worldId]/settings', { worldId: world.id })}
										class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
									>
										Settings
									</a>
									{#if canDelete(world)}
										<button
											type="button"
											class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/50 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/10"
											aria-label={`Delete World ${world.name}`}
											onclick={() => openDelete(world)}
										>
											Delete
										</button>
									{/if}
								{:else}
									<button
										type="button"
										class="inline-flex min-h-9 items-center justify-center rounded-md border border-success/40 px-3.5 py-2 text-sm font-medium text-success hover:bg-success/10 disabled:opacity-60"
										disabled={busyId === world.id}
										aria-label={`Restore World ${world.name}`}
										onclick={() => void restore(world)}
									>
										{busyId === world.id ? 'Restoring…' : 'Restore World'}
									</button>
								{/if}
							</div>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
</div>

<Modal
	id="create-world-dialog"
	open={createOpen}
	title="Create World"
	description="A World is the shared container for its documents, Cards, settings, and collaborators. You will be its owner."
	onclose={closeCreate}
>
	<form class="space-y-4" novalidate onsubmit={submitCreate}>
		{#if createGeneralError}
			<div
				role="alert"
				class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
			>
				{createGeneralError}
			</div>
		{/if}

		<div>
			<label for="create-world-name" class="block text-xs font-medium text-muted-foreground">
				World name
			</label>
			<input
				id="create-world-name"
				type="text"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				autocomplete="off"
				maxlength="120"
				required
				disabled={createSubmitting}
				bind:value={createForm.name}
				aria-invalid={Boolean(createErrors.name)}
				aria-describedby={createErrors.name ? 'create-world-name-error' : undefined}
			/>
			{#if createErrors.name}
				<p id="create-world-name-error" class="mt-1 text-xs text-danger">{createErrors.name}</p>
			{/if}
		</div>

		<div>
			<label for="create-world-description" class="block text-xs font-medium text-muted-foreground">
				Description <span class="font-normal">(optional)</span>
			</label>
			<textarea
				id="create-world-description"
				class="rs-control mt-1 min-h-24 w-full px-3 py-2 text-sm"
				maxlength="2000"
				disabled={createSubmitting}
				bind:value={createForm.description}
				aria-invalid={Boolean(createErrors.description)}
				aria-describedby={createErrors.description
					? 'create-world-description-error'
					: 'create-world-description-hint'}></textarea>
			{#if createErrors.description}
				<p id="create-world-description-error" class="mt-1 text-xs text-danger">
					{createErrors.description}
				</p>
			{:else}
				<p id="create-world-description-hint" class="mt-1 text-xs text-muted-foreground">
					Up to 2,000 characters.
				</p>
			{/if}
		</div>

		<div>
			<label for="create-world-genre" class="block text-xs font-medium text-muted-foreground">
				Genre <span class="font-normal">(optional)</span>
			</label>
			<input
				id="create-world-genre"
				type="text"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				autocomplete="off"
				maxlength="100"
				disabled={createSubmitting}
				bind:value={createForm.genre}
				aria-invalid={Boolean(createErrors.genre)}
				aria-describedby={createErrors.genre ? 'create-world-genre-error' : undefined}
			/>
			{#if createErrors.genre}
				<p id="create-world-genre-error" class="mt-1 text-xs text-danger">{createErrors.genre}</p>
			{/if}
		</div>

		<fieldset class="space-y-3 rounded-md border border-border p-3">
			<legend class="px-1 text-xs font-medium text-muted-foreground">Theme</legend>
			{#if createErrors.theme}
				<p class="text-xs text-danger">{createErrors.theme}</p>
			{/if}
			<div class="grid gap-4 sm:grid-cols-2">
				<div>
					<label
						for="create-world-color-mode"
						class="block text-xs font-medium text-muted-foreground"
					>
						Color mode
					</label>
					<select
						id="create-world-color-mode"
						class="rs-control mt-1 w-full px-3 py-2 text-sm"
						disabled={createSubmitting}
						bind:value={createForm.colorMode}
						aria-invalid={Boolean(createErrors.colorMode)}
						aria-describedby={createErrors.colorMode ? 'create-world-color-mode-error' : undefined}
					>
						<option value="">Default</option>
						<option value="light">Light</option>
						<option value="dark">Dark</option>
						<option value="system">System</option>
					</select>
					{#if createErrors.colorMode}
						<p id="create-world-color-mode-error" class="mt-1 text-xs text-danger">
							{createErrors.colorMode}
						</p>
					{/if}
				</div>
				<div>
					<label
						for="create-world-accent-color"
						class="block text-xs font-medium text-muted-foreground"
					>
						Accent color <span class="font-normal">(optional)</span>
					</label>
					<div class="mt-1 flex items-center gap-2">
						<input
							id="create-world-accent-color"
							type="text"
							class="rs-control w-full px-3 py-2 font-mono text-sm"
							placeholder="#4A88A0"
							maxlength="7"
							autocomplete="off"
							disabled={createSubmitting}
							bind:value={createForm.accentColor}
							aria-invalid={Boolean(createErrors.accentColor)}
							aria-describedby={createErrors.accentColor
								? 'create-world-accent-color-error'
								: 'create-world-accent-color-hint'}
						/>
						<span
							class="h-8 w-8 shrink-0 rounded-md border border-border-strong bg-surface-2"
							style={/^#[0-9A-Fa-f]{6}$/.test(createForm.accentColor.trim())
								? `background-color: ${createForm.accentColor.trim()}`
								: undefined}
							aria-hidden="true"
						></span>
					</div>
					{#if createErrors.accentColor}
						<p id="create-world-accent-color-error" class="mt-1 text-xs text-danger">
							{createErrors.accentColor}
						</p>
					{:else}
						<p id="create-world-accent-color-hint" class="mt-1 text-xs text-muted-foreground">
							Six-digit hex color.
						</p>
					{/if}
				</div>
			</div>
		</fieldset>

		<div class="flex flex-wrap justify-end gap-2 pt-2">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
				disabled={createSubmitting}
				onclick={closeCreate}
			>
				Cancel
			</button>
			<button
				type="submit"
				class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover disabled:cursor-not-allowed disabled:opacity-60"
				disabled={createSubmitting}
			>
				{createSubmitting ? 'Creating…' : 'Create World'}
			</button>
		</div>
	</form>
</Modal>

<Modal
	id="delete-world-dialog"
	open={deleteTarget !== null}
	title="Delete World"
	description="This is a reversible soft deletion. The World is removed from normal navigation, but its content is retained."
	onclose={closeDelete}
>
	{#if deleteTarget}
		<form class="space-y-4" novalidate onsubmit={confirmDelete}>
			<div class="rounded-md border border-border bg-surface-2 px-3 py-2 text-sm">
				<p class="font-medium text-foreground">{deleteTarget.name}</p>
				{#if deleteTarget.genre}
					<p class="text-xs text-muted-foreground">{deleteTarget.genre}</p>
				{/if}
			</div>

			{#if deleteError}
				<div
					role="alert"
					class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
				>
					{deleteError}
				</div>
			{/if}

			{#if deleteReloadNotice}
				<div
					role="status"
					class="rounded-md border border-success/40 bg-success/10 px-3 py-2 text-sm text-success"
				>
					{deleteReloadNotice}
				</div>
			{/if}

			{#if deleteReloadError}
				<div
					role="alert"
					class="rounded-md border border-danger/50 bg-danger/10 px-3 py-2 text-sm text-danger"
				>
					{deleteReloadError}
				</div>
			{/if}

			<p class="text-sm leading-6 text-muted-foreground">
				Deleting removes this World from active lists and navigation. Its documents, Cards,
				authorship, and World references are kept intact. You can restore it later from Deleted
				Worlds.
			</p>

			<div class="flex flex-wrap justify-end gap-2 pt-2">
				{#if deleteConflict}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-warning/50 bg-surface-2 px-3.5 py-2 text-sm font-medium text-warning hover:bg-warning/10 disabled:opacity-60"
						disabled={deleteReloading || deleteSubmitting}
						onclick={() => void reloadDeleteTarget()}
					>
						{deleteReloading ? 'Reloading…' : 'Reload latest version'}
					</button>
				{/if}
				<button
					type="button"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={deleteSubmitting}
					onclick={closeDelete}
				>
					Cancel
				</button>
				<button
					type="submit"
					class="inline-flex min-h-9 items-center justify-center rounded-md border border-danger/60 bg-danger/15 px-3.5 py-2 text-sm font-medium text-danger hover:bg-danger/25 disabled:cursor-not-allowed disabled:opacity-60"
					disabled={deleteSubmitting}
				>
					{deleteSubmitting ? 'Deleting…' : 'Delete World'}
				</button>
			</div>
		</form>
	{/if}
</Modal>
