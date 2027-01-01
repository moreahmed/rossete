<script lang="ts">
	import { syncUi, stateTone } from '#lib/sync/sync-state.svelte.ts';

	interface Props {
		accountId: string;
		worldId: string;
		resourceType: string;
		resourceId: string;
		class?: string;
	}

	let { accountId, worldId, resourceType, resourceId, class: className = '' }: Props = $props();
	let status = $derived(syncUi.resourceStatus(accountId, worldId, resourceType, resourceId));
	let label = $derived(
		status.state === 'saved' && status.operationCount === 0 ? 'Saved' : status.message
	);
</script>

<p
	class="text-xs {stateTone(status.state)} {className}"
	aria-live="polite"
	data-sync-state={status.state}
	data-testid="sync-status"
>
	{label}
</p>
