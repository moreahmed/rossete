<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { WorldApiError, getWorld, type World } from '#lib/api/worlds.ts';
	import { colorModeLabel, formatWorldTimestamp } from '#lib/worlds/form.ts';

	interface WorldErrorState {
		title: string;
		message: string;
		status: number;
	}

	let world = $state<World | null>(null);
	let etag = $state<string | null>(null);
	let loading = $state(true);
	let errorState = $state<WorldErrorState | null>(null);
	let requestSeq = 0;
	let loadedId: string | null = null;

	let worldId = $derived(page.params.worldId ?? '');

	function toWorldError(error: unknown): WorldErrorState {
		if (error instanceof WorldApiError) {
			let title = 'Unable to load World';
			if (error.status === 0) title = 'Connection problem';
			else if (error.status === 401) title = 'Authentication required';
			else if (error.status === 403) title = 'Permission denied';
			else if (error.status === 404) title = 'World not found';
			else if (error.status === 503 || error.code === 'service_unavailable') {
				title = 'World service temporarily unavailable';
			}
			let message = error.message;
			if (error.retryAfterSeconds !== null) {
				message = `${message} Try again in ${error.retryAfterSeconds} seconds.`;
			}
			return { title, message, status: error.status };
		}
		return {
			title: 'Unable to load World',
			message: 'An unexpected error occurred. Try again.',
			status: 500
		};
	}

	async function loadWorld(id: string) {
		const seq = ++requestSeq;
		loading = true;
		errorState = null;
		try {
			const result = await getWorld(id);
			if (seq !== requestSeq) return;
			world = result.world;
			etag = result.etag;
		} catch (error) {
			if (seq !== requestSeq) return;
			const state = toWorldError(error);
			errorState = state;
			if (state.status === 404 || state.status === 403 || state.status === 401) {
				world = null;
			}
		} finally {
			if (seq === requestSeq) loading = false;
		}
	}

	afterNavigate(() => {
		const id = page.params.worldId;
		if (!id || id === loadedId) return;
		loadedId = id;
		void loadWorld(id);
	});
</script>

<svelte:head>
	<title>{world ? `${world.name} · Worlds` : 'World'} · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<nav aria-label="Breadcrumb" class="text-xs text-muted-foreground">
		<a href={resolve('/worlds')} class="hover:text-foreground">Worlds</a>
		<span aria-hidden="true"> / </span>
		<span aria-current="page">{world?.name ?? 'World'}</span>
	</nav>

	{#if loading && world}
		<div
			role="status"
			class="rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm text-muted-foreground"
		>
			Loading World…
		</div>
	{/if}

	{#if errorState}
		<div
			role="alert"
			class="rs-panel flex flex-wrap items-center justify-between gap-4 border-danger/50 p-5"
		>
			<div>
				<h1 class="text-lg font-semibold text-danger">{errorState.title}</h1>
				<p class="mt-1 text-sm leading-6 text-muted-foreground">{errorState.message}</p>
				{#if errorState.status === 404 || errorState.status === 403}
					<p class="mt-1 text-sm leading-6 text-muted-foreground">
						The World may have been deleted or your access may have changed. Return to the World
						list to choose an available World.
					</p>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if errorState.status !== 404 && errorState.status !== 403 && errorState.status !== 401}
					<button
						type="button"
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						disabled={loading}
						onclick={() => void loadWorld(worldId)}
					>
						Retry
					</button>
				{/if}
				<a
					href={resolve('/worlds')}
					class="inline-flex min-h-9 items-center justify-center rounded-md bg-secondary px-3.5 py-2 text-sm font-medium text-secondary-foreground hover:bg-surface-hover"
				>
					Back to Worlds
				</a>
			</div>
		</div>
	{:else if loading && !world}
		<div class="rs-panel space-y-4 p-6" aria-busy="true" aria-live="polite">
			<div class="h-5 w-1/3 animate-pulse rounded bg-surface-3"></div>
			<div class="h-4 w-2/3 animate-pulse rounded bg-surface-2"></div>
			<div class="h-24 w-full animate-pulse rounded bg-surface-2"></div>
			<span class="sr-only">Loading World…</span>
		</div>
	{:else if world}
		<div class="rs-world-theme space-y-6">
			<header class="flex flex-wrap items-start justify-between gap-4">
				<div class="max-w-3xl">
					<p class="text-xs font-semibold tracking-[0.18em] text-primary uppercase">World</p>
					<div class="mt-2 flex flex-wrap items-center gap-3">
						<span
							class="h-3 w-3 shrink-0 rounded-full border border-border-strong bg-primary"
							style={world.theme?.accentColor
								? `background-color: ${world.theme.accentColor}`
								: undefined}
							aria-hidden="true"
						></span>
						<h1 class="text-3xl font-semibold tracking-tight text-foreground">{world.name}</h1>
						{#if world.status === 'deleted'}
							<span
								class="rounded-full border border-danger/40 bg-danger/15 px-2.5 py-1 text-xs font-medium text-danger"
							>
								Deleted
							</span>
						{/if}
					</div>
					<p class="mt-3 text-sm leading-6 text-muted-foreground">
						{world.description?.trim() || 'No description has been added to this World yet.'}
					</p>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					<a
						class="rs-control px-3 py-2 text-sm"
						href={resolve('/worlds/[worldId]/timelines/[[timelineId]]', { worldId: world.id })}
					>
						Timelines
					</a>
					<a
						class="rs-control px-3 py-2 text-sm"
						href={resolve('/worlds/[worldId]/canvases', { worldId: world.id })}
					>
						Infinite Canvases
					</a>
					<a
						class="rs-control px-3 py-2 text-sm"
						href={resolve('/worlds/[worldId]/relation-trees/[[treeId]]', { worldId: world.id })}
					>
						Relation Trees
					</a>
					<a
						href={resolve('/worlds/[worldId]/documents/[[documentId]]', { worldId: world.id })}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						Documents
					</a>
					<a
						href={resolve('/worlds/[worldId]/cards', { worldId: world.id })}
						class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
					>
						Cards
					</a>
					<a
						href={resolve('/worlds/[worldId]/media', { worldId: world.id })}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						Media gallery
					</a>
					<a
						href={resolve('/worlds/[worldId]/settings', { worldId: world.id })}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						World settings
					</a>
					<a
						href={resolve('/worlds')}
						class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
					>
						All Worlds
					</a>
				</div>
			</header>

			{#if world.status === 'deleted'}
				<div
					role="status"
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-warning/40 bg-warning/10 px-4 py-3 text-sm text-warning"
				>
					<span>
						This World is deleted and hidden from normal navigation. Its content is retained until
						you restore it.
					</span>
					<a
						href={resolve('/worlds?view=deleted')}
						class="inline-flex min-h-8 items-center justify-center rounded-md border border-warning/40 px-3 py-1.5 text-xs font-medium hover:bg-warning/10"
					>
						Open Deleted Worlds
					</a>
				</div>
			{/if}

			<section class="rs-panel p-5" aria-labelledby="world-overview-heading">
				<h2 id="world-overview-heading" class="text-base font-semibold text-foreground">
					World details
				</h2>
				<dl class="mt-4 grid gap-x-6 gap-y-4 text-sm sm:grid-cols-2 lg:grid-cols-3">
					<div>
						<dt class="text-xs text-muted-foreground">Genre</dt>
						<dd class="mt-1 text-foreground">{world.genre?.trim() || '—'}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Color mode</dt>
						<dd class="mt-1 text-foreground">{colorModeLabel(world.theme?.colorMode)}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Accent color</dt>
						<dd class="mt-1 flex items-center gap-2 text-foreground">
							{#if world.theme?.accentColor}
								<span
									class="h-3.5 w-3.5 rounded-full border border-border-strong"
									style={`background-color: ${world.theme.accentColor}`}
									aria-hidden="true"
								></span>
								<span class="font-mono text-xs">{world.theme.accentColor}</span>
							{:else}
								—
							{/if}
						</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Status</dt>
						<dd class="mt-1 text-foreground capitalize">{world.status}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Created</dt>
						<dd class="mt-1 text-foreground">{formatWorldTimestamp(world.createdAt)}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Updated</dt>
						<dd class="mt-1 text-foreground">{formatWorldTimestamp(world.updatedAt)}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Deleted</dt>
						<dd class="mt-1 text-foreground">
							{world.deletedAt ? formatWorldTimestamp(world.deletedAt) : '—'}
						</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Version</dt>
						<dd class="mt-1 font-mono text-xs text-foreground">{world.version}</dd>
					</div>
					<div class="sm:col-span-2 lg:col-span-1">
						<dt class="text-xs text-muted-foreground">World ID</dt>
						<dd class="mt-1 font-mono text-xs break-all text-foreground">{world.id}</dd>
					</div>
				</dl>
			</section>

			<section class="rs-panel p-5" aria-labelledby="world-context-heading">
				<h2 id="world-context-heading" class="text-base font-semibold text-foreground">
					Selected World context
				</h2>
				<p class="mt-2 max-w-2xl text-sm leading-6 text-muted-foreground">
					You are working in this World. Routes and actions for this World carry its stable ID
					<code class="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs text-foreground">
						{world.id}
					</code>. Documents, Cards, and collaborators remain attached to this same World record
					when its name or theme changes.
				</p>
				{#if etag}
					<p class="mt-3 text-xs text-subtle">
						Loaded version {world.version}. Reload settings if another session changes this World.
					</p>
				{/if}
			</section>
		</div>
	{/if}
</div>
