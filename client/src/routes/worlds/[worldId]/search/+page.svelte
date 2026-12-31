<script lang="ts">
	import { page } from '$app/state';
	import WorldSearch from '#lib/components/WorldSearch.svelte';
	import type { PageProps } from './$types';
	let { data }: PageProps = $props();
</script>

<svelte:head><title>Search World content · Rossete</title></svelte:head>

{#key `${data.session.account?.id}:${page.params.worldId}`}
	<WorldSearch worldId={page.params.worldId ?? ''} />
{/key}
