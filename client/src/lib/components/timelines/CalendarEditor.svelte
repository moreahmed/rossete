<script lang="ts">
	import type { Calendar, CalendarPreset } from '#lib/api/timelines.ts';
	import { earthCalendar, genericCalendar } from '#lib/timelines/domain.ts';
	let {
		value,
		presets = [],
		errors = {},
		disabled = false,
		onchange
	}: {
		value: Calendar;
		presets?: CalendarPreset[];
		errors?: Record<string, string>;
		disabled?: boolean;
		onchange: (calendar: Calendar) => void;
	} = $props();
	function choose(key: string) {
		const preset = presets.find((entry) => entry.id === key);
		if (preset)
			onchange({
				...(JSON.parse(JSON.stringify(preset.calendar)) as Calendar),
				presetId: preset.id
			});
		else if (key === 'earth') onchange(earthCalendar());
		else if (key === 'generic') onchange(genericCalendar());
		else onchange({ ...value, kind: 'custom', presetId: null, leapYearRule: null });
	}
	function monthChange(index: number, patch: Partial<Calendar['months'][number]>) {
		onchange({
			...value,
			months: value.months.map((month, i) => (i === index ? { ...month, ...patch } : month))
		});
	}
</script>

{#snippet error(field: string)}
	{#if errors[field]}<p role="alert" class="text-xs text-danger">{errors[field]}</p>{/if}
{/snippet}
<fieldset class="space-y-3" {disabled}>
	<legend class="mb-2 text-sm font-medium">Calendar</legend>
	<label class="block space-y-1 text-xs">
		Calendar preset
		<select
			class="rs-control w-full px-3 py-2 text-sm"
			value={value.presetId ?? value.kind}
			onchange={(event) => choose(event.currentTarget.value)}
		>
			<option value="earth">Earth · Gregorian</option><option value="generic">
				Generic · 12 × 30
			</option><option value="custom">Custom calendar</option>
			{#each presets as preset (preset.id)}<option value={preset.id}>
					{preset.name}{preset.builtIn ? ' (built-in)' : ''}
				</option>{/each}
		</select>
	</label>
	{@render error('calendar')}
	{#if value.kind === 'custom'}
		<label class="block space-y-1 text-xs">
			Calendar name<input
				class="rs-control w-full px-3 py-2 text-sm"
				maxlength="100"
				value={value.name}
				oninput={(event) => onchange({ ...value, name: event.currentTarget.value })}
			/>
		</label>
		{@render error('calendar.name')}
		<label class="block space-y-1 text-xs">
			Hours per day<input
				class="rs-control w-full px-3 py-2 text-sm"
				type="number"
				min="1"
				max="1000"
				value={value.hoursPerDay}
				oninput={(event) => onchange({ ...value, hoursPerDay: event.currentTarget.valueAsNumber })}
			/>
		</label>
		{@render error('calendar.hoursPerDay')}
		<div class="space-y-2">
			{#each value.months as month, index (index)}
				<div class="grid grid-cols-[1fr_6rem_auto] items-end gap-2">
					<label class="space-y-1 text-xs">
						Month {index + 1}<input
							class="rs-control w-full px-2 py-2 text-sm"
							maxlength="50"
							value={month.name}
							oninput={(event) => monthChange(index, { name: event.currentTarget.value })}
						/>{@render error(`calendar.months[${index}].name`)}
					</label>
					<label class="space-y-1 text-xs">
						Days<input
							class="rs-control w-full px-2 py-2 text-sm"
							type="number"
							min="1"
							max="999"
							value={month.days}
							oninput={(event) => monthChange(index, { days: event.currentTarget.valueAsNumber })}
						/>{@render error(`calendar.months[${index}].days`)}
					</label>
					<button
						type="button"
						class="rs-control px-2 py-2 text-xs"
						disabled={disabled || value.months.length <= 1}
						aria-label={`Remove month ${index + 1}`}
						onclick={() =>
							onchange({ ...value, months: value.months.filter((_, i) => i !== index) })}
					>
						Remove
					</button>
				</div>
			{/each}
		</div>
		{@render error('calendar.months')}
		<button
			type="button"
			class="rs-control px-3 py-2 text-xs"
			disabled={disabled || value.months.length >= 24}
			onclick={() =>
				onchange({
					...value,
					months: [...value.months, { name: `Month ${value.months.length + 1}`, days: 30 }]
				})}
		>
			Add month
		</button>
	{/if}
	<p class="text-xs text-muted-foreground">
		Preview: year 1 · {value.months[0]?.name || 'Unnamed month'} · day 1 · hour 0. {value.months
			.length} months, {value.hoursPerDay} hours per day.{value.kind === 'earth'
			? ' Gregorian leap years apply.'
			: ' Fixed month lengths.'}
	</p>
</fieldset>
