<script lang="ts">
	import type { Calendar, Era, Precision, TimelineDate } from '#lib/api/timelines.ts';
	import { daysInMonth } from '#lib/timelines/domain.ts';
	let {
		label,
		value,
		calendar,
		eras,
		timeMode,
		disabled = false,
		error = '',
		onchange
	}: {
		label: string;
		value: TimelineDate;
		calendar: Calendar;
		eras: Era[];
		timeMode: string;
		disabled?: boolean;
		error?: string;
		onchange: (date: TimelineDate) => void;
	} = $props();
	const uid = $props.id();
	function precision(next: Precision) {
		const date: TimelineDate = { year: value.year, precision: next, eraId: value.eraId };
		if (next !== 'year' && value.month != null) date.month = value.month;
		if (['day', 'hour'].includes(next) && value.day != null) date.day = value.day;
		if (next === 'hour' && value.hour != null) date.hour = value.hour;
		onchange(date);
	}
</script>

<fieldset
	class="space-y-2 rounded-md border border-border p-3"
	{disabled}
	aria-describedby={error ? `${uid}-error` : undefined}
>
	<legend class="px-1 text-sm font-medium">{label}</legend>
	<div class="grid gap-3 sm:grid-cols-3">
		<label class="space-y-1 text-xs">
			Precision
			<select
				class="rs-control w-full px-2 py-2 text-sm"
				value={value.precision}
				onchange={(event) => precision(event.currentTarget.value as Precision)}
			>
				<option value="year">Year</option><option value="month">Month</option><option value="day">
					Day
				</option><option value="hour">Hour</option>
			</select>
		</label>
		{#if timeMode === 'cyclical'}
			<label class="space-y-1 text-xs">
				Era
				<select
					class="rs-control w-full px-2 py-2 text-sm"
					value={value.eraId ?? ''}
					onchange={(event) => onchange({ ...value, eraId: event.currentTarget.value || null })}
				>
					<option value="">Choose Era</option>
					{#each eras as era (era.id)}<option value={era.id}>
							{era.name} ({era.startYear}–{era.endYear}
							{era.suffix ?? ''})
						</option>{/each}
				</select>
			</label>
		{/if}
		<label class="space-y-1 text-xs">
			Year
			<input
				class="rs-control w-full px-2 py-2 text-sm"
				type="number"
				min="-999999"
				max="999999"
				step="1"
				value={value.year}
				oninput={(event) => onchange({ ...value, year: event.currentTarget.valueAsNumber })}
			/>
		</label>
		{#if value.precision !== 'year'}
			<label class="space-y-1 text-xs">
				Month
				<select
					class="rs-control w-full px-2 py-2 text-sm"
					value={value.month ?? ''}
					onchange={(event) =>
						onchange({
							...value,
							month: event.currentTarget.value ? Number(event.currentTarget.value) : null
						})}
				>
					<option value="">Choose month</option>
					{#each calendar.months as month, index (index)}<option value={index + 1}>
							{month.name}
						</option>{/each}
				</select>
			</label>
		{/if}
		{#if ['day', 'hour'].includes(value.precision)}
			<label class="space-y-1 text-xs">
				Day
				<input
					class="rs-control w-full px-2 py-2 text-sm"
					type="number"
					min="1"
					max={daysInMonth(calendar, value.year, value.month ?? 0)}
					step="1"
					value={value.day ?? ''}
					oninput={(event) =>
						onchange({
							...value,
							day: event.currentTarget.value ? event.currentTarget.valueAsNumber : null
						})}
				/>
			</label>
		{/if}
		{#if value.precision === 'hour'}
			<label class="space-y-1 text-xs">
				Hour (from 0)
				<input
					class="rs-control w-full px-2 py-2 text-sm"
					type="number"
					min="0"
					max={calendar.hoursPerDay - 1}
					step="1"
					value={value.hour ?? ''}
					oninput={(event) =>
						onchange({
							...value,
							hour: event.currentTarget.value ? event.currentTarget.valueAsNumber : null
						})}
				/>
			</label>
		{/if}
	</div>
	<p class="text-xs text-muted-foreground">
		Partial dates represent the entire selected year, month, or day.
	</p>
	{#if error}<p id={`${uid}-error`} role="alert" class="text-xs text-danger">{error}</p>{/if}
</fieldset>
