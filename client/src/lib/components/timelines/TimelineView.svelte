<script lang="ts">
	import type { Timeline, TimelineEntry } from '#lib/api/timelines.ts';
	import { chronological, dateLabel, entryStart, instant } from '#lib/timelines/domain.ts';
	import MediaImage from '#lib/components/media/MediaImage.svelte';
	import TimelineCardLinks from './TimelineCardLinks.svelte';
	let {
		worldId,
		timeline,
		entries,
		viewMode = 'timeline',
		visibleKinds = ['age', 'event'],
		canWrite = false,
		onedit,
		onremove
	}: {
		worldId: string;
		timeline: Timeline;
		entries: TimelineEntry[];
		viewMode?: 'timeline' | 'list';
		visibleKinds?: string[];
		canWrite?: boolean;
		onedit?: (entry: TimelineEntry) => void;
		onremove?: (entry: TimelineEntry) => void;
	} = $props();
	let zoom = $state(1);
	let pan = $state(0);
	let mode = $state<'timeline' | 'list' | null>(null);
	let shown = $derived(
		chronological(
			entries.filter((entry) => visibleKinds.includes(entry.kind)),
			timeline
		)
	);
	let bounds = $derived.by(() => {
		const points = shown.flatMap((entry) => [
			instant(entryStart(entry), timeline),
			instant(entry.kind === 'age' ? entry.endDate : entry.date, timeline, true)
		]);
		return {
			min: points.length ? Math.min(...points) : 0,
			max: points.length ? Math.max(...points) : 1
		};
	});
	let span = $derived(Math.max(1, bounds.max - bounds.min));
	function left(entry: TimelineEntry) {
		return ((instant(entryStart(entry), timeline) - bounds.min) / span) * 90 + 5;
	}
	function width(entry: TimelineEntry) {
		return entry.kind === 'age'
			? Math.max(
					0.3,
					((instant(entry.endDate, timeline, true) - instant(entry.startDate, timeline)) / span) *
						90
				)
			: 0;
	}
	const icons: Record<string, string> = { flag: '⚑', star: '☆', crown: '♛', scroll: '▤' };
</script>

<section class="space-y-3" aria-label="Timeline entries">
	<div class="flex flex-wrap items-center gap-2">
		<button
			type="button"
			class="rs-control px-3 py-2 text-xs"
			aria-pressed={(mode ?? viewMode) === 'timeline'}
			onclick={() => (mode = 'timeline')}
		>
			Timeline view
		</button>
		<button
			type="button"
			class="rs-control px-3 py-2 text-xs"
			aria-pressed={(mode ?? viewMode) === 'list'}
			onclick={() => (mode = 'list')}
		>
			Chronological list
		</button>
		{#if (mode ?? viewMode) === 'timeline'}
			<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				disabled={zoom >= 16}
				onclick={() => (zoom = Math.min(16, zoom * 2))}
			>
				Zoom in
			</button>
			<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				disabled={zoom <= 1}
				onclick={() => {
					zoom = Math.max(1, zoom / 2);
					pan = Math.min(pan, zoom - 1);
				}}
			>
				Zoom out
			</button>
			<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				disabled={pan <= 0}
				onclick={() => (pan = Math.max(0, pan - 0.5))}
			>
				Pan earlier
			</button>
			<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				disabled={pan >= zoom - 1}
				onclick={() => (pan = Math.min(zoom - 1, pan + 0.5))}
			>
				Pan later
			</button>
			<button
				type="button"
				class="rs-control px-3 py-2 text-xs"
				onclick={() => {
					zoom = 1;
					pan = 0;
				}}
			>
				Reset to fit
			</button>
		{/if}
	</div>
	{#if shown.length === 0}<p class="py-6 text-sm text-muted-foreground">
			No Ages or Events yet. Add an entry to begin this history.
		</p>
	{:else}
		{#if (mode ?? viewMode) === 'timeline'}
			<p class="text-xs text-muted-foreground">
				Ages are bars; Events are points. Dashed outlines mark dates below hour precision.
				Overlapping intervals do not imply a precise order.
			</p>
			<div
				class="overflow-hidden rounded-md border border-border bg-surface-2 p-3"
				aria-label="Chronological visualization"
			>
				<div
					class="relative"
					style:width={`${zoom * 100}%`}
					style:transform={`translateX(-${(pan / zoom) * 100}%)`}
				>
					{#if timeline.timeMode === 'cyclical'}
						<div class="relative mb-2 h-12 border-b border-border">
							{#each timeline.eras as era (era.id)}
								{@const position =
									((instant({ eraId: era.id, year: era.startYear, precision: 'year' }, timeline) -
										bounds.min) /
										span) *
										90 +
									5}
								<span
									class="absolute h-full border-l border-border-strong pl-1 text-xs text-muted-foreground"
									style:left={`${position}%`}
								>
									{era.name}
									{era.suffix ?? ''}
								</span>
							{/each}
						</div>
					{/if}
					{#each shown as entry (entry.id)}
						<div class="relative h-12 border-b border-border">
							<div
								class="absolute top-1 flex h-9 min-w-2 items-center rounded border border-primary bg-primary-soft"
								style:border-style={entryStart(entry).precision !== 'hour' ? 'dashed' : 'solid'}
								style:left={`${left(entry)}%`}
								style:width={entry.kind === 'age' ? `${width(entry)}%` : '0.6rem'}
								style:border-color={entry.color && /^#[0-9a-f]{6}$/i.test(entry.color)
									? entry.color
									: undefined}
							>
								<span class="absolute left-2 px-1 text-xs whitespace-nowrap text-foreground">
									{entry.kind === 'event' ? '●' : '▬'}
									{entry.name}
								</span>
							</div>
						</div>
					{/each}
					<div class="flex justify-between pt-2 text-xs text-muted-foreground">
						<span>{dateLabel(entryStart(shown[0]), timeline)}</span><span>
							{dateLabel(entryStart(shown[shown.length - 1]), timeline)}
						</span>
					</div>
				</div>
			</div>
		{/if}
		<ol class="divide-y divide-border" aria-label="Accessible chronological list">
			{#each shown as entry (entry.id)}
				<li class="space-y-2 py-4">
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div>
							<p class="text-xs text-muted-foreground">
								{entry.kind === 'age' ? 'Age · period' : 'Event · occurrence'}
							</p>
							<h3 class="text-sm font-medium">
								{entry.icon ? (icons[entry.icon] ?? '') : ''}
								{entry.name}
							</h3>
						</div>
						{#if canWrite}<div class="flex gap-2">
								<button
									type="button"
									class="rs-control px-3 py-1 text-xs"
									aria-label={`Edit ${entry.name}`}
									onclick={() => onedit?.(entry)}
								>
									Edit
								</button><button
									type="button"
									class="rs-control px-3 py-1 text-xs text-danger"
									aria-label={`Remove ${entry.name}`}
									onclick={() => onremove?.(entry)}
								>
									Remove
								</button>
							</div>{/if}
					</div>
					<p class="text-xs text-muted-foreground">
						{dateLabel(entryStart(entry), timeline)}{entry.kind === 'age'
							? ` — ${dateLabel(entry.endDate, timeline)}`
							: ''}
					</p>
					{#if entry.description}<p class="text-sm whitespace-pre-wrap text-muted-foreground">
							{entry.description}
						</p>{/if}
					{#if entry.imageMediaId}<MediaImage
							{worldId}
							mediaId={entry.imageMediaId}
							alt={`Illustration for ${entry.name}`}
							imgClass="max-h-40 rounded-md"
							retryable
						/>{/if}
					{#if entry.cardIds.length}<TimelineCardLinks {worldId} ids={entry.cardIds} />{/if}
				</li>
			{/each}
		</ol>
	{/if}
</section>
