<script lang="ts">
	import type { BlockInput } from '#lib/documents/content-blocks.ts';
	import { page } from '$app/state';
	import TimelineWorkspace from '#lib/components/timelines/TimelineWorkspace.svelte';
	import { listTimelines, type Timeline } from '#lib/api/timelines.ts';
	import { timelineError } from '#lib/timelines/domain.ts';
	import { onMount } from 'svelte';
	let {
		id,
		worldId,
		documentId,
		data,
		disabled = false,
		errors = {},
		onchange
	}: {
		id: string;
		worldId: string;
		documentId?: string;
		data: BlockInput['data'];
		disabled?: boolean;
		errors?: Record<string, string[]>;
		onchange?: (data: BlockInput['data']) => void;
	} = $props();
	let config = $derived(
		((data as unknown as { config?: unknown }).config ?? {}) as {
			timelineId?: string;
			viewMode?: 'timeline' | 'list';
			visibleKinds?: string[];
		}
	);
	let items = $state<Timeline[]>([]),
		error = $state('');
	async function load() {
		try {
			const all: Timeline[] = [];
			let cursor: string | undefined;
			do {
				const result = await listTimelines({ worldId }, cursor);
				all.push(...result.data.items);
				cursor = result.data.nextCursor ?? undefined;
			} while (cursor);
			items = all;
			error = '';
		} catch (value) {
			error = timelineError(value).message;
		}
	}
	onMount(() => {
		if (onchange) void load();
	});
</script>

{#if onchange}
	<label class="block text-sm" for={id}>Timeline reference</label><select
		{id}
		class="rs-control mt-1 w-full px-3 py-2 text-sm"
		value={config.timelineId ?? ''}
		{disabled}
		onchange={(event) =>
			onchange?.({ config: { ...config, timelineId: event.currentTarget.value } })}
	>
		<option value="">Choose Timeline</option>{#each items as timeline (timeline.id)}<option
				value={timeline.id}
			>
				{timeline.name}
			</option>{/each}
	</select>
	<label class="mt-2 block text-sm">
		View<select
			class="rs-control ml-2 px-3 py-2"
			value={config.viewMode ?? 'timeline'}
			{disabled}
			onchange={(event) =>
				onchange?.({
					config: {
						...config,
						timelineId: config.timelineId ?? '',
						viewMode: event.currentTarget.value as 'timeline' | 'list'
					}
				})}
		>
			<option value="timeline">Timeline</option><option value="list">List</option>
		</select>
	</label>
	{#if error}<p role="alert" class="text-xs text-danger">{error}</p>
		<button type="button" onclick={() => void load()}>Retry Timelines</button>{/if}
	{#each Object.entries(errors) as [field, messages] (field)}<p
			role="alert"
			class="text-xs text-danger"
		>
			{messages.join(' ')}
		</p>{/each}
{:else if config.timelineId && documentId}
	{#key config.timelineId}<TimelineWorkspace
			accountId={(page.data.session as { account?: { id: string } | null }).account?.id ?? ''}
			{worldId}
			timelineId={config.timelineId}
			{documentId}
			embedded
			viewMode={config.viewMode}
			visibleKinds={config.visibleKinds}
		/>{/key}
{:else}<p class="text-sm text-muted-foreground">
		Timeline unavailable. The saved reference is preserved.
	</p>{/if}
