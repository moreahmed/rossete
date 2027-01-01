<script lang="ts">
	import { page } from '$app/state';
	import type { PageProps } from './$types';
	import CanvasWorkspace from '#lib/components/canvases/CanvasWorkspace.svelte';

	let { data }: PageProps = $props();
	let worldId = $derived(page.params.worldId ?? '');
	let canvasId = $derived(page.params.canvasId ?? '');
</script>

{#key [data.session.account?.id, worldId, canvasId].join(':')}
	<CanvasWorkspace accountId={data.session.account?.id ?? ''} {worldId} {canvasId} />
{/key}
