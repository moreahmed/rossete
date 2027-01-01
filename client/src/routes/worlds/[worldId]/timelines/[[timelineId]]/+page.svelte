<script lang="ts">
	import { page } from '$app/state';
	import TimelineWorkspace from '#lib/components/timelines/TimelineWorkspace.svelte';
	import type { PageProps } from './$types';
	let { data }: PageProps = $props();
</script>

<svelte:head><title>Historical Timelines - Rossete</title></svelte:head>
{#key [data.session.account?.id, page.params.worldId, page.params.timelineId].join(':')}
	<TimelineWorkspace
		accountId={data.session.account?.id ?? ''}
		worldId={page.params.worldId ?? ''}
		timelineId={page.params.timelineId ?? ''}
	/>
{/key}
