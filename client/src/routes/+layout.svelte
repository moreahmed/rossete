<script lang="ts">
	import './layout.css';
	import { onMount } from 'svelte';
	import favicon from '#lib/assets/favicon.svg';
	import WorldContextSwitcher from '#lib/components/WorldContextSwitcher.svelte';
	import WorldSyncIndicator from '#lib/components/sync/WorldSyncIndicator.svelte';
	import { syncCoordinator } from '#lib/sync/index.ts';
	import { syncUi } from '#lib/sync/sync-state.svelte.ts';
	import { getWorldPreferences } from '#lib/api/worlds.ts';
	import { applyShellAppearance, clearShellAppearance } from '#lib/worlds/appearance.ts';
	import {
		WORLD_PREFERENCES_CHANGED_EVENT,
		type WorldPreferencesChangedDetail
	} from '#lib/worlds/events.ts';
	import { afterNavigate, beforeNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import type { LayoutProps } from './$types';

	let { children, data }: LayoutProps = $props();
	let isLoginRoute = $derived(page.url.pathname === '/login');
	let searchWorldId = $derived(
		data.session.authenticated ? activeWorldId(page.url.pathname) : null
	);

	function searchShortcut(event: KeyboardEvent) {
		if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k' || !searchWorldId)
			return;
		event.preventDefault();
		const input = document.getElementById('world-search-query');
		if (input) input.focus();
		else document.getElementById('global-world-search')?.click();
	}

	function activeWorldId(pathname: string): string | null {
		const match = /^\/worlds\/([^/]+)/.exec(pathname);
		if (!match || match[1] === 'deleted') return null;
		try {
			return decodeURIComponent(match[1]);
		} catch {
			return null;
		}
	}

	let preferencesSeq = 0;
	let loadedPreferencesWorldId: string | null = null;

	async function syncShellAppearanceForPath(pathname: string) {
		const worldId = activeWorldId(pathname);
		if (!data.session.authenticated || !worldId) {
			preferencesSeq += 1;
			loadedPreferencesWorldId = null;
			clearShellAppearance();
			return;
		}
		if (loadedPreferencesWorldId === worldId) return;
		loadedPreferencesWorldId = worldId;
		const seq = ++preferencesSeq;
		// Keep the shell neutral while the canonical saved appearance loads.
		clearShellAppearance();
		try {
			const result = await getWorldPreferences(worldId);
			if (seq !== preferencesSeq) return;
			applyShellAppearance(result.preferences.appearance);
		} catch {
			if (seq !== preferencesSeq) return;
			loadedPreferencesWorldId = null;
			clearShellAppearance();
		}
	}

	let accountId = $derived(data.session.authenticated ? (data.session.account?.id ?? null) : null);
	let routeWorldId = $derived(activeWorldId(page.url.pathname));
	let syncStartupError = $state<string | null>(null);

	async function syncCoordinatorScope() {
		if (!accountId) {
			syncCoordinator().stop();
			await syncCoordinator().setActiveWorld(null);
			return;
		}
		const coordinator = syncCoordinator();
		const snapshot = coordinator.getSnapshot();
		if (snapshot.accountId !== accountId) {
			await coordinator.start(accountId, routeWorldId);
		} else if (snapshot.worldId !== routeWorldId) {
			await coordinator.setActiveWorld(routeWorldId);
		}
	}

	function updateSyncScope() {
		void syncCoordinatorScope()
			.then(() => {
				syncStartupError = null;
			})
			.catch(() => {
				syncStartupError =
					'Saved changes on this device could not be loaded. Keep this page open and retry by reloading.';
			});
	}

	beforeNavigate(() => {
		if (routeWorldId) void syncCoordinator().flushWorld(routeWorldId, { force: false });
	});

	afterNavigate(() => {
		void syncShellAppearanceForPath(page.url.pathname);
		updateSyncScope();
	});

	let pendingForLogout = $derived(
		syncUi.snapshot.operations.filter(
			(operation) => operation.accountId === accountId && operation.status !== 'acknowledged'
		).length
	);

	function warnPendingOnLogout(event: SubmitEvent) {
		if (pendingForLogout === 0) return;
		const message = `${pendingForLogout} change${pendingForLogout === 1 ? '' : 's'} in this browser ${
			pendingForLogout === 1 ? 'has' : 'have'
		} not been synced to the server yet. They will remain on this device for this account. Log out?`;
		if (!window.confirm(message)) event.preventDefault();
	}

	onMount(() => {
		const unbindSync = syncUi.bind();
		updateSyncScope();

		function handlePreferencesChanged(event: Event) {
			const detail = (event as CustomEvent<WorldPreferencesChangedDetail>).detail;
			if (!detail?.worldId || !detail.preferences) return;
			const currentWorldId = activeWorldId(page.url.pathname);
			if (!currentWorldId || detail.worldId !== currentWorldId) return;
			preferencesSeq += 1;
			loadedPreferencesWorldId = detail.worldId;
			applyShellAppearance(detail.preferences.appearance);
		}

		window.addEventListener(WORLD_PREFERENCES_CHANGED_EVENT, handlePreferencesChanged);
		return () => {
			window.removeEventListener(WORLD_PREFERENCES_CHANGED_EVENT, handlePreferencesChanged);
			clearShellAppearance();
			unbindSync();
		};
	});
</script>

<svelte:window onkeydown={searchShortcut} />

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

{#if isLoginRoute}
	{@render children()}
{:else}
	<div class="rs-app-shell">
		<aside class="rs-rail" aria-label="Workspace sidebar">
			<a class="rs-rail-brand" href={resolve('/')} aria-label="Rossete home" title="Rossete">
				<span aria-hidden="true">R</span>
			</a>
			<nav aria-label="Global navigation" class="rs-rail-nav">
				<a
					href={resolve('/')}
					class="rs-rail-link"
					aria-label="Workspace"
					aria-current={page.url.pathname === '/' ? 'page' : undefined}
					title="Workspace"
				>
					<svg viewBox="0 0 24 24" aria-hidden="true">
						<rect x="3.5" y="3.5" width="7" height="7" rx="1.5" />
						<rect x="13.5" y="3.5" width="7" height="7" rx="1.5" />
						<rect x="3.5" y="13.5" width="7" height="7" rx="1.5" />
						<rect x="13.5" y="13.5" width="7" height="7" rx="1.5" />
					</svg>
				</a>
				{#if data.session.authenticated}
					<a
						href={resolve('/worlds')}
						class="rs-rail-link"
						aria-label="Worlds"
						aria-current={page.url.pathname.startsWith('/worlds') ? 'page' : undefined}
						title="Worlds"
					>
						<svg viewBox="0 0 24 24" aria-hidden="true">
							<circle cx="12" cy="12" r="8.5" />
							<path
								d="M3.5 12h17M12 3.5c2.4 2.4 3.6 5.3 3.6 8.5S14.4 18.1 12 20.5M12 3.5C9.6 5.9 8.4 8.8 8.4 12s1.2 6.1 3.6 8.5"
							/>
						</svg>
					</a>
				{/if}
				{#if data.session.isPlatformAdmin}
					<a
						href={resolve('/admin/accounts')}
						class="rs-rail-link"
						aria-label="User accounts"
						aria-current={page.url.pathname.startsWith('/admin/accounts') ? 'page' : undefined}
						title="User accounts"
					>
						<svg viewBox="0 0 24 24" aria-hidden="true">
							<circle cx="9" cy="8" r="3.5" />
							<path
								d="M2.8 20a6.2 6.2 0 0 1 12.4 0M16 5.2a3.5 3.5 0 0 1 0 6.7M17.2 14a5.8 5.8 0 0 1 4 5.5"
							/>
						</svg>
					</a>
				{/if}
			</nav>
			<div class="rs-rail-bottom">
				<span class="rs-rail-status" aria-label="Rossete workspace" title="Rossete workspace">
					<span aria-hidden="true">R</span>
				</span>
			</div>
		</aside>

		<div class="rs-app-content">
			<header class="rs-topbar">
				<div class="rs-topbar-context">
					<span class="rs-topbar-dot" aria-hidden="true"></span>
					{#if data.session.authenticated && !page.url.pathname.startsWith('/admin')}
						<WorldContextSwitcher />
						{#if routeWorldId}
							<WorldSyncIndicator worldId={routeWorldId} accountId={accountId ?? undefined} />
						{/if}
					{:else}
						<span>{page.url.pathname.startsWith('/admin') ? 'Administration' : 'Workspace'}</span>
					{/if}
				</div>
				<div class="rs-topbar-account">
					{#if searchWorldId}
						<a
							id="global-world-search"
							class="rs-topbar-signin"
							href={resolve('/worlds/[worldId]/search', { worldId: searchWorldId })}
							aria-keyshortcuts="Control+k Meta+k"
							title="Search World (Ctrl/Cmd+K)"
						>
							Search
						</a>
					{/if}
					{#if data.session.isPlatformAdmin}
						<span class="rs-account-badge">Platform admin</span>
					{:else if data.session.authenticated}
						<span class="rs-account-badge">Member</span>
					{:else}
						<a href={resolve('/login')} class="rs-topbar-signin">Sign in</a>
					{/if}
					{#if data.session.authenticated}
						<form method="POST" action={resolve('/logout')} onsubmit={warnPendingOnLogout}>
							<button class="rs-topbar-signin" type="submit">Log out</button>
						</form>
					{/if}
				</div>
			</header>

			<main class="rs-app-main">
				{#if syncStartupError}
					<p
						role="alert"
						class="mb-4 rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger"
					>
						{syncStartupError}
					</p>
				{/if}
				{#if syncUi.storageFailure}
					<p
						role="alert"
						class="mb-4 rounded-md border border-danger/40 bg-danger/10 p-3 text-sm text-danger"
					>
						{syncUi.storageFailure}
					</p>
				{/if}
				{@render children()}
			</main>
		</div>
	</div>
{/if}

<style>
	.rs-app-shell {
		min-height: 100vh;
		color: var(--rs-foreground);
	}

	.rs-rail {
		position: fixed;
		z-index: 40;
		inset: 0 auto 0 0;
		display: flex;
		width: 4.25rem;
		flex-direction: column;
		align-items: center;
		border-right: 1px solid var(--rs-rail-border);
		background: var(--rs-rail-bg);
		padding: 1rem 0.625rem;
		backdrop-filter: blur(18px);
	}

	.rs-rail-brand,
	.rs-rail-link,
	.rs-rail-status {
		display: flex;
		height: 2.5rem;
		width: 2.5rem;
		align-items: center;
		justify-content: center;
		border: 1px solid transparent;
		border-radius: 0.875rem;
		color: var(--rs-rail-foreground);
		transition:
			background-color 140ms ease,
			border-color 140ms ease,
			color 140ms ease,
			transform 140ms ease;
	}

	.rs-rail-brand {
		height: 2rem;
		width: 2rem;
		border-color: var(--rs-topbar-pill-border);
		border-radius: 999px;
		background: var(--rs-topbar-pill-bg);
		color: var(--rs-rail-active-foreground);
		font-size: 0.8rem;
		font-weight: 600;
	}

	.rs-rail-nav {
		display: flex;
		width: 100%;
		flex-direction: column;
		gap: 0.5rem;
		margin-top: 2rem;
	}

	.rs-rail-link:hover,
	.rs-rail-link[aria-current='page'] {
		border-color: var(--rs-rail-active-border);
		background: var(--rs-rail-active-bg);
		color: var(--rs-rail-active-foreground);
	}

	.rs-rail-link:active,
	.rs-rail-brand:active {
		transform: scale(0.96);
	}

	.rs-rail-link svg {
		height: 1.15rem;
		width: 1.15rem;
		fill: none;
		stroke: currentColor;
		stroke-linecap: round;
		stroke-linejoin: round;
		stroke-width: 1.6;
	}

	.rs-rail-link[aria-label='Workspace'] svg rect {
		fill: currentColor;
		stroke: none;
	}

	.rs-rail-bottom {
		margin-top: auto;
	}

	.rs-rail-status {
		border-color: var(--rs-rail-active-border);
		background: var(--rs-rail-status-bg);
		color: var(--rs-rail-status-foreground);
		font-size: 0.7rem;
		font-weight: 600;
	}

	.rs-app-content {
		min-height: 100vh;
		padding-left: 4.25rem;
	}

	.rs-topbar {
		position: sticky;
		z-index: 30;
		top: 0;
		display: flex;
		height: 3.5rem;
		align-items: center;
		justify-content: space-between;
		border-bottom: 1px solid var(--rs-topbar-border);
		background: var(--rs-topbar-bg);
		padding: 0 2rem;
		backdrop-filter: blur(20px);
	}

	.rs-topbar-context {
		display: inline-flex;
		min-width: 0;
		align-items: center;
		gap: 0.625rem;
		color: var(--rs-topbar-context);
		font-size: 0.8rem;
	}

	.rs-topbar-dot {
		height: 0.4rem;
		width: 0.4rem;
		border-radius: 999px;
		background: var(--rs-primary);
		box-shadow: 0 0 12px color-mix(in srgb, var(--rs-primary) 55%, transparent);
	}

	.rs-topbar-account {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		font-size: 0.75rem;
	}

	.rs-account-badge,
	.rs-topbar-signin {
		border: 1px solid var(--rs-topbar-pill-border);
		border-radius: 999px;
		background: var(--rs-topbar-pill-bg);
		padding: 0.4rem 0.8rem;
		color: var(--rs-topbar-pill-foreground);
	}

	.rs-topbar-signin {
		color: var(--rs-topbar-signin-foreground);
		transition: background-color 140ms ease;
	}

	.rs-topbar-signin:hover {
		background: var(--rs-topbar-pill-hover-bg);
	}

	.rs-app-main {
		width: min(100%, 96rem);
		margin-inline: auto;
		padding: clamp(1.5rem, 3vw, 3rem);
	}

	@media (max-width: 640px) {
		.rs-rail {
			width: 3.5rem;
			padding-inline: 0.5rem;
		}

		.rs-rail-brand,
		.rs-rail-link,
		.rs-rail-status {
			width: 2.25rem;
			height: 2.25rem;
		}

		.rs-app-content {
			padding-left: 3.5rem;
		}

		.rs-topbar {
			height: 3.25rem;
			padding-inline: 1rem;
		}

		.rs-app-main {
			padding: 1.25rem 1rem;
		}
	}
</style>
