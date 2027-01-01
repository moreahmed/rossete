<script lang="ts">
	import { page } from '$app/state';
	import PendingChangesView from '#lib/components/sync/PendingChangesView.svelte';
	import { syncUi } from '#lib/sync/sync-state.svelte.ts';

	let worldId = $derived(page.params.worldId ?? '');
	let accountId = $derived(syncUi.snapshot.accountId ?? '');
</script>

<svelte:head>
	<title>Pending changes · Rossete</title>
</svelte:head>

<div class="space-y-6">
	<header class="space-y-1">
		<p class="text-xs text-muted-foreground">World sync</p>
		<h1 class="text-2xl font-semibold tracking-tight">Pending changes</h1>
		<p class="text-sm text-muted-foreground">
			Changes saved on this device remain available here until the server acknowledges them. Each
			World&apos;s queue is stored separately.
		</p>
	</header>
	{#if accountId && worldId}
		<PendingChangesView {accountId} {worldId} />
	{:else}
		<p class="text-sm text-muted-foreground">Loading pending changes…</p>
	{/if}
</div>
