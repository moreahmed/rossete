<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { listWorlds, WorldApiError, type World } from '#lib/api/worlds.ts';
	import { syncCoordinator } from '#lib/sync/index.ts';
	import { WORLDS_CHANGED_EVENT } from '#lib/worlds/events.ts';

	let worlds = $state<World[]>([]);
	let loading = $state(false);
	let loaded = $state(false);
	let errorMessage = $state<string | null>(null);

	let selectedId = $derived.by(() => {
		const match = /^\/worlds\/([^/]+)/.exec(page.url.pathname);
		if (!match || match[1] === 'deleted') return null;
		return decodeURIComponent(match[1]);
	});

	let selectedInList = $derived(
		selectedId !== null && worlds.some((world) => world.id === selectedId)
	);

	async function fetchWorlds() {
		if (loading) return;
		loading = true;
		errorMessage = null;
		try {
			const pageResult = await listWorlds({ limit: 100 });
			worlds = pageResult.items;
			loaded = true;
		} catch (error) {
			if (error instanceof WorldApiError) {
				errorMessage =
					error.status === 401
						? 'Sign in again to switch Worlds.'
						: error.status === 503
							? 'Worlds are temporarily unavailable.'
							: error.status === 0
								? 'Unable to reach Worlds.'
								: 'Worlds could not be loaded.';
			} else {
				errorMessage = 'Worlds could not be loaded.';
			}
		} finally {
			loading = false;
		}
	}

	function refreshOnChange() {
		void fetchWorlds();
	}

	function refreshVisibleWorlds() {
		if (navigator.onLine && !document.hidden) void fetchWorlds();
	}

	async function handleChange(event: Event) {
		const select = event.currentTarget as HTMLSelectElement;
		const id = select.value;
		if (!id) return;
		const previousWorldId = selectedId;
		if (previousWorldId && previousWorldId !== id) {
			// Best-effort flush of the previous World's queue before switching. Local durability is
			// already committed, so a slow network never blocks the switch or moves work across Worlds.
			await Promise.race([
				syncCoordinator()
					.flushWorld(previousWorldId, { force: false })
					.catch(() => undefined),
				new Promise<void>((resolveTimeout) => setTimeout(resolveTimeout, 1200))
			]);
		}
		void goto(resolve('/worlds/[worldId]', { worldId: id }));
	}

	onMount(() => {
		const timer = window.setInterval(refreshVisibleWorlds, 30_000);
		if (typeof window !== 'undefined') {
			window.addEventListener(WORLDS_CHANGED_EVENT, refreshOnChange);
		}
		void fetchWorlds();
		return () => {
			window.clearInterval(timer);
			if (typeof window !== 'undefined') {
				window.removeEventListener(WORLDS_CHANGED_EVENT, refreshOnChange);
			}
		};
	});
</script>

<svelte:window onfocus={refreshVisibleWorlds} ononline={refreshVisibleWorlds} />

<div class="rs-switcher">
	<label class="sr-only" for="world-context-switcher">Active World</label>
	<select
		id="world-context-switcher"
		class="rs-switcher-select"
		value={selectedId ?? ''}
		disabled={loading && !loaded}
		aria-busy={loading}
		onchange={handleChange}
	>
		<option value="">
			{#if loading && !loaded}
				Loading Worlds…
			{:else if worlds.length === 0}
				No accessible Worlds
			{:else}
				Select a World
			{/if}
		</option>
		{#if selectedId && !selectedInList}
			<option value={selectedId}>Active World</option>
		{/if}
		{#each worlds as world (world.id)}
			<option value={world.id}>{world.name}</option>
		{/each}
	</select>

	{#if selectedId}
		<a
			class="rs-switcher-link"
			href={resolve('/worlds/[worldId]/settings', { worldId: selectedId })}
		>
			World settings
		</a>
	{/if}

	{#if errorMessage}
		<span class="rs-switcher-error" role="alert">{errorMessage}</span>
		<button type="button" class="rs-switcher-retry" onclick={() => void fetchWorlds()}>
			Retry
		</button>
	{/if}
</div>

<style>
	.rs-switcher {
		display: flex;
		min-width: 0;
		align-items: center;
		gap: 0.5rem;
	}

	.rs-switcher-select {
		max-width: 13rem;
		min-width: 8rem;
		border: 1px solid var(--rs-border);
		border-radius: var(--rs-radius-md);
		background: var(--rs-surface-2);
		padding: 0.3rem 0.5rem;
		color: var(--rs-foreground);
		font-size: 0.75rem;
	}

	.rs-switcher-select:focus-visible {
		outline: 2px solid var(--rs-focus);
		outline-offset: 2px;
	}

	.rs-switcher-select:disabled {
		opacity: 0.65;
	}

	.rs-switcher-link {
		border-radius: 999px;
		padding: 0.3rem 0.55rem;
		color: var(--rs-muted-foreground);
		font-size: 0.72rem;
		white-space: nowrap;
		transition: color 140ms ease;
	}

	.rs-switcher-link:hover {
		color: var(--rs-foreground);
	}

	.rs-switcher-error {
		color: var(--rs-warning);
		font-size: 0.72rem;
		white-space: nowrap;
	}

	.rs-switcher-retry {
		border: 1px solid var(--rs-border);
		border-radius: 999px;
		background: var(--rs-secondary);
		padding: 0.25rem 0.55rem;
		color: var(--rs-secondary-foreground);
		font-size: 0.72rem;
	}

	.rs-switcher-retry:hover {
		background: var(--rs-surface-hover);
	}

	@media (max-width: 780px) {
		.rs-switcher-select {
			max-width: 9rem;
		}

		.rs-switcher-link {
			display: none;
		}
	}
</style>
