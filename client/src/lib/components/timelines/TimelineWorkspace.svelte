<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { goto } from '$app/navigation';
	import { generateUuid } from '#lib/api/cards.ts';
	import * as api from '#lib/api/timelines.ts';
	import {
		earthCalendar,
		timelineError,
		validateDate,
		validateCalendar,
		instant,
		TIMELINES_CHANGED,
		notifyTimelines
	} from '#lib/timelines/domain.ts';
	import CalendarEditor from './CalendarEditor.svelte';
	import EraEditor from './EraEditor.svelte';
	import TimelineView from './TimelineView.svelte';
	import TimelineEntryEditor from './TimelineEntryEditor.svelte';
	let {
		accountId,
		worldId,
		timelineId = '',
		documentId,
		embedded = false,
		canWrite = true,
		viewMode = 'timeline',
		visibleKinds = ['age', 'event']
	}: {
		accountId: string;
		worldId: string;
		timelineId?: string;
		documentId?: string;
		embedded?: boolean;
		canWrite?: boolean;
		viewMode?: 'timeline' | 'list';
		visibleKinds?: string[];
	} = $props();
	let scope = $derived({ worldId, documentId });
	let storageKey = $derived(
		JSON.stringify(['rossete-timeline-draft', accountId, worldId, documentId ?? '', timelineId])
	);
	let items = $state<api.Timeline[]>([]),
		entries = $state<api.TimelineEntry[]>([]),
		presets = $state<api.CalendarPreset[]>([]);
	let timeline = $state<api.Timeline | null>(null);
	let etag = $state(''),
		error = $state(''),
		storageError = $state(''),
		notice = $state(''),
		presetName = $state('');
	let fields = $state<Record<string, string>>({});
	let loading = $state(true),
		busy = $state(false),
		writable = $state(false),
		offline = $state(false),
		stale = $state(false);
	let next = $state<string | null>(null);
	type Draft = {
		kind: 'config' | 'entry';
		input: api.TimelineInput | api.EntryInput;
		id: string | null;
		etag: string;
		key: string;
		uncertain?: boolean;
	};
	let draft = $state<Draft | null>(null);
	let config = $derived(draft?.kind === 'config' ? (draft.input as api.TimelineInput) : null);
	let entry = $derived(draft?.kind === 'entry' ? (draft.input as api.EntryInput) : null);
	let alive = true;
	let seq = 0;
	function persist() {
		try {
			if (draft) localStorage.setItem(storageKey, JSON.stringify(draft));
			else localStorage.removeItem(storageKey);
		} catch {
			storageError = 'Draft storage is unavailable. Keep this page open until saving succeeds.';
		}
	}
	function change(input: api.TimelineInput | api.EntryInput) {
		if (draft && !draft.uncertain) {
			draft = { ...draft, input, key: generateUuid() };
			persist();
		}
	}
	function failure(value: unknown) {
		const result = timelineError(value);
		error = result.message;
		fields = result.fields;
		stale = result.stale;
		if (result.stale && draft?.uncertain) {
			draft = { ...draft, uncertain: false };
			persist();
		}
	}
	async function load(more = false) {
		const request = ++seq;
		loading = true;
		error = '';
		try {
			if (timelineId) {
				const result = await api.getTimeline(scope, timelineId);
				const collected: api.TimelineEntry[] = [];
				let cursor: string | undefined;
				do {
					const page = await api.listTimelineEntries(scope, timelineId, cursor);
					collected.push(...page.data.items);
					cursor = page.data.nextCursor ?? undefined;
				} while (cursor);
				if (!alive || request !== seq) return;
				timeline = result.data;
				etag = result.etag ?? `"${result.data.version}"`;
				entries = collected;
				writable = result.canWrite === true;
			} else {
				const result = await api.listTimelines(scope, more ? (next ?? undefined) : undefined);
				if (!alive || request !== seq) return;
				items = more ? [...items, ...result.data.items] : result.data.items;
				next = result.data.nextCursor;
				writable = result.canWrite === true;
			}
		} catch (value) {
			if (!alive || request !== seq) return;
			failure(value);
			if (value instanceof api.TimelineApiError && [401, 403, 404].includes(value.status)) {
				timeline = null;
				entries = [];
				items = [];
				writable = false;
			}
		} finally {
			if (alive && request === seq) loading = false;
		}
	}
	async function refreshPresets() {
		try {
			presets = (await api.listCalendarPresets(scope)).data.items;
		} catch (value) {
			failure(value);
		}
	}
	function refresh(event: Event) {
		if ((event as CustomEvent<{ worldId: string }>).detail.worldId === worldId) void load();
	}
	function connection() {
		offline = !navigator.onLine;
		if (!offline) void load();
	}
	onMount(() => {
		offline = !navigator.onLine;
		try {
			const saved = localStorage.getItem(storageKey);
			if (saved) draft = JSON.parse(saved) as Draft;
		} catch {
			storageError = 'The local draft could not be restored.';
		}
		void load();
		if (!embedded) void refreshPresets();
		window.addEventListener(TIMELINES_CHANGED, refresh);
		const timer = window.setInterval(() => {
			if (!document.hidden && navigator.onLine && !busy) void load();
		}, 30000);
		return () => {
			alive = false;
			seq++;
			window.clearInterval(timer);
			window.removeEventListener(TIMELINES_CHANGED, refresh);
		};
	});
	function beginConfig() {
		if (draft) return;
		draft = {
			kind: 'config',
			id: timeline?.id ?? null,
			etag,
			key: generateUuid(),
			input: timeline
				? {
						name: timeline.name,
						description: timeline.description,
						timeMode: timeline.timeMode,
						calendar: structuredClone($state.snapshot(timeline.calendar)),
						eras: timeline.eras.map(({ id, name, startYear, endYear, suffix, position }) => ({
							id,
							name,
							startYear,
							endYear,
							suffix,
							position
						}))
					}
				: { name: '', description: null, timeMode: 'linear', calendar: earthCalendar(), eras: [] }
		};
		error = '';
		fields = {};
		persist();
	}
	function beginEntry(kind: 'event' | 'age', existing?: api.TimelineEntry) {
		if (draft || !timeline) return;
		const date: api.TimelineDate = {
			year: timeline.eras[0]?.startYear ?? 1,
			precision: 'year',
			eraId: timeline.timeMode === 'cyclical' ? timeline.eras[0]?.id : null
		};
		const common = {
			name: existing?.name ?? '',
			description: existing?.description ?? null,
			imageMediaId: existing?.imageMediaId ?? null,
			color: existing?.color ?? null,
			icon: existing?.icon ?? null,
			cardIds: existing?.cardIds ?? [],
			displayOrder: existing?.displayOrder ?? 0
		};
		const input: api.EntryInput = existing
			? existing.kind === 'event'
				? { ...common, kind: 'event', date: existing.date }
				: { ...common, kind: 'age', startDate: existing.startDate, endDate: existing.endDate }
			: kind === 'event'
				? { ...common, kind, date }
				: { ...common, kind, startDate: date, endDate: { ...date } };
		draft = { kind: 'entry', input, id: existing?.id ?? null, etag, key: generateUuid() };
		fields = {};
		error = '';
		persist();
	}
	async function save() {
		if (!draft) return;
		fields = {};
		error = '';
		if (config) {
			fields = validateCalendar(config.calendar);
			if (!config.name.trim()) fields.name = 'Name this Timeline.';
			if (config.timeMode === 'cyclical' && !config.eras?.length)
				fields.eras = 'Add at least one Era.';
		}
		if (entry && timeline) {
			if (!entry.name.trim()) fields.name = 'Name this entry.';
			if (entry.kind === 'event') {
				const message = validateDate(
					entry.date,
					timeline.calendar,
					timeline.eras,
					timeline.timeMode
				);
				if (message) fields.date = message;
			} else {
				for (const field of ['startDate', 'endDate'] as const) {
					const message = validateDate(
						entry[field],
						timeline.calendar,
						timeline.eras,
						timeline.timeMode
					);
					if (message) fields[field] = message;
				}
				if (
					!Object.keys(fields).length &&
					instant(entry.endDate, timeline, true) < instant(entry.startDate, timeline)
				)
					fields.endDate = 'The Age must end after it starts.';
			}
		}
		if (Object.keys(fields).length) return;
		busy = true;
		try {
			if (config) {
				const input = { ...config, eras: config.timeMode === 'linear' ? [] : config.eras };
				const result = draft.id
					? await api.updateTimeline(scope, draft.id, input, draft.etag)
					: await api.createTimeline(scope, input, draft.key);
				const created = !draft.id;
				draft = null;
				persist();
				if (created) {
					await goto(
						resolve('/worlds/[worldId]/timelines/[[timelineId]]', {
							worldId,
							timelineId: result.data.id
						})
					);
					return;
				}
			} else if (entry && timeline) {
				await api.saveTimelineEntry(scope, timeline.id, draft.id, entry, draft.etag, draft.key);
				draft = null;
				persist();
			}
			notice = 'Saved.';
			notifyTimelines(worldId, timelineId);
			await load();
		} catch (value) {
			failure(value);
			if (
				draft &&
				value instanceof api.TimelineApiError &&
				(value.status === 0 || value.status >= 500)
			) {
				draft = { ...draft, uncertain: true };
				persist();
			}
		} finally {
			busy = false;
		}
	}
	async function remove(existing?: api.TimelineEntry) {
		if (!timeline || !window.confirm(`Remove -${existing?.name ?? timeline.name}-?`)) return;
		busy = true;
		error = '';
		try {
			if (existing) await api.deleteTimelineEntry(scope, timeline.id, existing.id, etag);
			else await api.deleteTimeline(scope, timeline.id, etag);
			notifyTimelines(worldId, timelineId);
			if (!existing) await goto(resolve('/worlds/[worldId]/timelines/[[timelineId]]', { worldId }));
			else await load();
		} catch (value) {
			failure(value);
		} finally {
			busy = false;
		}
	}
	async function rebase() {
		await load();
		if (draft && !error) {
			draft = { ...draft, etag, uncertain: false };
			stale = false;
			persist();
			notice = 'Latest history loaded. Review your unchanged draft before saving.';
		}
	}
	async function presetAction(action: 'create' | 'update' | 'delete') {
		if (!config) return;
		const selected = presets.find((p) => p.id === config.calendar.presetId);
		if (action !== 'create' && (!selected || selected.builtIn)) return;
		if (action !== 'delete' && !presetName.trim()) {
			fields = { presetName: 'Name this preset.' };
			return;
		}
		if (
			action === 'delete' &&
			!window.confirm('Remove this preset? Existing Timelines keep their calendars.')
		)
			return;
		busy = true;
		try {
			if (action === 'delete' && selected) {
				await api.deleteCalendarPreset(scope, selected.id);
				change({ ...config, calendar: { ...config.calendar, presetId: null } });
			} else {
				const result = await api.saveCalendarPreset(
					scope,
					action === 'update' ? (selected ?? null) : null,
					presetName,
					config.calendar
				);
				change({ ...config, calendar: { ...config.calendar, presetId: result.data.id } });
			}
			await refreshPresets();
			notice = 'Calendar preset saved.';
		} catch (value) {
			failure(value);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:window ononline={connection} onoffline={connection} />
<section class="space-y-4" aria-label="Historical Timelines">
	{#if !embedded}<header class="flex flex-wrap items-center justify-between gap-3">
			<div>
				<a class="text-xs text-muted-foreground" href={resolve('/worlds/[worldId]', { worldId })}>
					Current World
				</a>
				<h1 class="text-xl font-semibold">{timeline?.name ?? 'Historical Timelines'}</h1>
			</div>
			<a
				class="rs-control px-3 py-2 text-sm"
				href={resolve('/worlds/[worldId]/timelines/[[timelineId]]', { worldId })}
			>
				All Timelines
			</a>
		</header>{:else if timeline}<h3 class="text-sm font-medium">{timeline.name}</h3>{/if}
	{#if offline}<p role="status" class="text-sm text-warning">
			Offline. Loaded history remains visible; reconnect to save. Your draft is kept on this device.
		</p>{/if}
	{#if storageError}<p role="alert" class="text-sm text-danger">{storageError}</p>{/if}
	{#if error}<div role="alert" class="text-sm text-danger">
			<p>{error}</p>
			<button
				type="button"
				class="rs-control px-3 py-2"
				disabled={loading}
				onclick={() => void load()}
			>
				Reload history
			</button>
		</div>{/if}
	{#if notice}<p role="status" class="text-xs text-success">{notice}</p>{/if}
	{#if loading}<p role="status" class="text-sm text-muted-foreground">Loading history-</p>{/if}
	{#if writable && canWrite && !offline}<div class="flex flex-wrap gap-2">
			{#if !embedded}<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={busy || !!draft}
					onclick={beginConfig}
				>
					{timeline ? 'Configure Timeline' : 'Create Timeline'}
				</button>{/if}{#if timeline}<button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={busy || !!draft}
					onclick={() => beginEntry('event')}
				>
					Add Event
				</button><button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={busy || !!draft}
					onclick={() => beginEntry('age')}
				>
					Add Age
				</button>{#if !embedded}<button
						type="button"
						class="rs-control px-3 py-2 text-sm text-danger"
						disabled={busy || !!draft?.uncertain}
						onclick={() => void remove()}
					>
						Remove Timeline
					</button>{/if}{/if}
		</div>{/if}
	{#if draft}<form
			class="space-y-4 rounded-md border border-border p-4"
			novalidate
			onsubmit={(event) => {
				event.preventDefault();
				void save();
			}}
		>
			{#if draft.uncertain}<p role="alert" class="text-xs text-warning">
					The save was not acknowledged. Retry Save to confirm the same request before changing this
					draft.
				</p>{/if}
			<h2 class="text-sm font-medium">
				{draft.kind === 'config' ? 'Timeline configuration' : 'Entry draft'}
			</h2>
			{#if config}<label class="block text-sm">
					Name<input
						class="rs-control mt-1 w-full px-3 py-2"
						maxlength="200"
						value={config.name}
						disabled={busy || !!draft?.uncertain}
						oninput={(event) => change({ ...config, name: event.currentTarget.value })}
					/>
				</label>{#if fields.name}<p role="alert" class="text-xs text-danger">
						{fields.name}
					</p>{/if}<label class="block text-sm">
					Description<textarea
						class="rs-control mt-1 w-full px-3 py-2"
						maxlength="10000"
						value={config.description ?? ''}
						disabled={busy || !!draft?.uncertain}
						oninput={(event) => change({ ...config, description: event.currentTarget.value })}
					></textarea>
				</label><label class="block text-sm">
					Time mode<select
						class="rs-control mt-1 w-full px-3 py-2"
						value={config.timeMode}
						disabled={busy || !!draft?.uncertain}
						onchange={(event) =>
							change({ ...config, timeMode: event.currentTarget.value as 'linear' | 'cyclical' })}
					>
						<option value="linear">Linear</option><option value="cyclical">Cyclical</option>
					</select>
				</label>
				<p class="text-xs text-warning">
					Calendar, Era, and time mode changes must remain compatible with all existing dates. Dates
					are never shifted automatically.
				</p>
				<CalendarEditor
					value={config.calendar}
					{presets}
					errors={fields}
					disabled={busy || !!draft?.uncertain}
					onchange={(calendar: api.Calendar) => change({ ...config, calendar })}
				/>{#if config.timeMode === 'cyclical'}<EraEditor
						value={config.eras ?? []}
						errors={fields}
						disabled={busy || !!draft?.uncertain}
						onchange={(eras: api.EraInput[]) => change({ ...config, eras })}
					/>{/if}
				<details class="space-y-2">
					<summary class="text-sm">Reusable calendar presets</summary><label class="block text-xs">
						Preset name<input class="rs-control mt-1 w-full px-3 py-2" bind:value={presetName} />
					</label><button
						type="button"
						class="rs-control px-3 py-2 text-xs"
						disabled={busy || !!draft?.uncertain}
						onclick={() => void presetAction('create')}
					>
						Save as new preset
					</button>{#if presets.some((p) => p.id === config.calendar.presetId && !p.builtIn)}<button
							type="button"
							class="rs-control px-3 py-2 text-xs"
							disabled={busy || !!draft?.uncertain}
							onclick={() => void presetAction('update')}
						>
							Update selected preset
						</button><button
							type="button"
							class="rs-control px-3 py-2 text-xs"
							disabled={busy || !!draft?.uncertain}
							onclick={() => void presetAction('delete')}
						>
							Remove selected preset
						</button>{/if}
					<p class="text-xs text-muted-foreground">
						Existing Timelines retain their calendar snapshots.
					</p>
				</details>
			{:else if entry && timeline}<TimelineEntryEditor
					{worldId}
					{timeline}
					value={entry}
					errors={fields}
					disabled={busy || !!draft?.uncertain}
					onchange={change}
				/>{/if}
			{#if Object.keys(fields).length}<div role="alert" class="text-xs text-danger">
					{#each Object.entries(fields) as [field, message] (field)}<p>{field}: {message}</p>{/each}
				</div>{/if}
			{#if stale || (draft.id && draft.etag !== etag)}<p role="alert" class="text-xs text-warning">
					History changed. Reload and review before applying your draft.
				</p>
				<button
					type="button"
					class="rs-control px-3 py-2 text-xs"
					disabled={busy || !!draft?.uncertain}
					onclick={() => void rebase()}
				>
					Reload latest; keep draft
				</button>{/if}
			<div class="flex gap-2">
				<button
					class="rs-control px-3 py-2 text-sm"
					disabled={busy ||
						offline ||
						!writable ||
						!canWrite ||
						stale ||
						(!!draft.id && draft.etag !== etag)}
				>
					{busy ? 'Saving-' : 'Save'}
				</button><button
					type="button"
					class="rs-control px-3 py-2 text-sm"
					disabled={busy || !!draft?.uncertain}
					onclick={() => {
						if (window.confirm('Discard this draft?')) {
							draft = null;
							persist();
							fields = {};
						}
					}}
				>
					Discard draft
				</button>
			</div>
		</form>{/if}
	{#if timeline}<p class="text-sm text-muted-foreground">{timeline.description ?? ''}</p>
		<p class="text-xs text-muted-foreground">{timeline.calendar.name} - {timeline.timeMode}</p>
		<TimelineView
			{worldId}
			{timeline}
			{entries}
			{viewMode}
			{visibleKinds}
			canWrite={writable && canWrite && !offline && !busy && !draft}
			onedit={(entry: api.TimelineEntry) => beginEntry(entry.kind, entry)}
			onremove={(entry: api.TimelineEntry) => void remove(entry)}
		/>
	{:else if !timelineId}<ul class="divide-y divide-border">
			{#each items as item (item.id)}<li>
					<a
						class="block rounded-md px-3 py-4 hover:bg-surface-hover"
						href={resolve('/worlds/[worldId]/timelines/[[timelineId]]', {
							worldId,
							timelineId: item.id
						})}
					>
						<span class="block text-sm font-medium">{item.name}</span><span
							class="text-xs text-muted-foreground"
						>
							{item.calendar.name} - {item.timeMode}
						</span>
					</a>
				</li>{/each}
		</ul>
		{#if !items.length && !loading && !error}<p class="text-sm text-muted-foreground">
				No Timelines yet. Create one to begin this World-s history.
			</p>{/if}{#if next}<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				disabled={loading}
				onclick={() => void load(true)}
			>
				More Timelines
			</button>{/if}{/if}
</section>
