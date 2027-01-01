<script lang="ts">
	import { resolve } from '$app/paths';
	import { syncUi } from '#lib/sync/sync-state.svelte.ts';

	interface Props {
		worldId: string;
		accountId?: string;
	}

	let { worldId, accountId }: Props = $props();
	let status = $derived(syncUi.worldStatus(worldId, accountId));

	function summary(): string {
		if (status.state === 'conflict') {
			return `Needs attention · ${status.conflictCount} conflict${status.conflictCount === 1 ? '' : 's'}`;
		}
		if (status.state === 'blocked') {
			return `Needs attention · ${status.blockedCount} blocked`;
		}
		if (status.state === 'syncing') return 'Syncing…';
		if (status.state === 'offline') {
			return `Offline · ${status.operationCount} saved on this device`;
		}
		if (status.state === 'error') return 'Sync error · Retrying';
		if (status.state === 'local_pending') {
			return `${status.operationCount} change${status.operationCount === 1 ? '' : 's'} pending`;
		}
		return '';
	}

	let text = $derived(summary());
</script>

{#if text}
	<a
		class="rs-world-sync"
		class:rs-world-sync-alert={status.state === 'conflict' ||
			status.state === 'blocked' ||
			status.state === 'error'}
		href={resolve('/worlds/[worldId]/sync', { worldId })}
		aria-label={`${text}. Open pending changes.`}
		data-sync-state={status.state}
	>
		<span class="rs-world-sync-dot" aria-hidden="true"></span>
		<span>{text}</span>
	</a>
{/if}

<style>
	.rs-world-sync {
		display: inline-flex;
		min-height: 2rem;
		align-items: center;
		gap: 0.4rem;
		border: 1px solid var(--rs-topbar-pill-border);
		border-radius: 999px;
		background: var(--rs-topbar-pill-bg);
		padding: 0.3rem 0.65rem;
		color: var(--rs-topbar-pill-foreground);
		font-size: 0.72rem;
		white-space: nowrap;
	}

	.rs-world-sync:hover {
		background: var(--rs-topbar-pill-hover-bg);
	}

	.rs-world-sync-dot {
		height: 0.4rem;
		width: 0.4rem;
		border-radius: 999px;
		background: var(--rs-primary);
	}

	.rs-world-sync-alert {
		border-color: color-mix(in srgb, var(--rs-danger) 45%, transparent);
		color: var(--rs-danger);
	}

	.rs-world-sync-alert .rs-world-sync-dot {
		background: var(--rs-danger);
	}

	@media (max-width: 720px) {
		.rs-world-sync {
			max-width: 9rem;
			overflow: hidden;
			text-overflow: ellipsis;
		}
	}
</style>
