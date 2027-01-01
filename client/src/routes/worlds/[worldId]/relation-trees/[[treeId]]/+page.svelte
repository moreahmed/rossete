<script lang="ts">
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import RelationTreeWorkspace from '#lib/components/relation-trees/RelationTreeWorkspace.svelte';
	let { data }: PageProps = $props();
</script>

<svelte:head><title>Relation Trees · Rossete</title></svelte:head>
{#key [data.session.account?.id, page.params.worldId, page.params.treeId].join(':')}
	<RelationTreeWorkspace
		accountId={data.session.account?.id ?? ''}
		worldId={page.params.worldId ?? ''}
		treeId={page.params.treeId ?? ''}
	/>
{/key}
