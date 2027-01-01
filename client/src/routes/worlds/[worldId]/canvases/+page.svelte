<script lang="ts">
	import { page } from '$app/state';
	import CanvasList from '#lib/components/canvases/CanvasList.svelte';

	let worldId = $derived(page.params.worldId ?? '');
</script>

<CanvasList {worldId} />
