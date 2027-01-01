<script lang="ts">
	import type { EraInput } from '#lib/api/timelines.ts';
	let {
		value,
		disabled = false,
		errors = {},
		onchange
	}: {
		value: EraInput[];
		disabled?: boolean;
		errors?: Record<string, string>;
		onchange: (eras: EraInput[]) => void;
	} = $props();
	function change(index: number, patch: Partial<EraInput>) {
		onchange(value.map((era, i) => (i === index ? { ...era, ...patch } : era)));
	}
	function move(index: number, direction: number) {
		const next = [...value];
		[next[index], next[index + direction]] = [next[index + direction], next[index]];
		onchange(next.map((era, position) => ({ ...era, position })));
	}
</script>

<fieldset class="space-y-3" {disabled}>
	<legend class="mb-2 text-sm font-medium">Eras, in chronological order</legend>
	{#each value as era, index (era.id ?? index)}
		<div class="space-y-2 rounded-md border border-border p-3">
			<div class="grid gap-2 sm:grid-cols-2">
				<label class="space-y-1 text-xs">
					Era name<input
						class="rs-control w-full px-2 py-2 text-sm"
						maxlength="100"
						value={era.name}
						oninput={(event) => change(index, { name: event.currentTarget.value })}
					/>
				</label>
				<label class="space-y-1 text-xs">
					Year suffix<input
						class="rs-control w-full px-2 py-2 text-sm"
						maxlength="32"
						value={era.suffix ?? ''}
						oninput={(event) => change(index, { suffix: event.currentTarget.value || null })}
					/>
				</label>
				<label class="space-y-1 text-xs">
					First year (inclusive)<input
						class="rs-control w-full px-2 py-2 text-sm"
						type="number"
						min="-999999"
						max="999999"
						value={era.startYear}
						oninput={(event) => change(index, { startYear: event.currentTarget.valueAsNumber })}
					/>
				</label>
				<label class="space-y-1 text-xs">
					Last year (inclusive)<input
						class="rs-control w-full px-2 py-2 text-sm"
						type="number"
						min="-999999"
						max="999999"
						value={era.endYear}
						oninput={(event) => change(index, { endYear: event.currentTarget.valueAsNumber })}
					/>
				</label>
			</div>
			{#each Object.entries(errors).filter(([field]) => field.startsWith(`eras[${index}]`) || field.startsWith(`eras.${index}`)) as [field, message] (field)}<p
					role="alert"
					class="text-xs text-danger"
				>
					{message}
				</p>{/each}
			<div class="flex flex-wrap gap-2">
				<button
					type="button"
					class="rs-control px-2 py-1 text-xs"
					aria-label={`Move Era ${index + 1} earlier`}
					disabled={disabled || index === 0}
					onclick={() => move(index, -1)}
				>
					Earlier
				</button>
				<button
					type="button"
					class="rs-control px-2 py-1 text-xs"
					aria-label={`Move Era ${index + 1} later`}
					disabled={disabled || index === value.length - 1}
					onclick={() => move(index, 1)}
				>
					Later
				</button>
				<button
					type="button"
					class="rs-control px-2 py-1 text-xs"
					aria-label={`Remove Era ${index + 1}`}
					onclick={() =>
						onchange(
							value.filter((_, i) => i !== index).map((entry, position) => ({ ...entry, position }))
						)}
				>
					Remove Era
				</button>
			</div>
		</div>
	{/each}
	{#if errors.eras}<p role="alert" class="text-xs text-danger">{errors.eras}</p>{/if}
	<button
		type="button"
		class="rs-control px-3 py-2 text-xs"
		disabled={disabled || value.length >= 100}
		onclick={() =>
			onchange([
				...value,
				{ name: '', startYear: 1, endYear: 100, suffix: null, position: value.length }
			])}
	>
		Add Era
	</button>
	<p class="text-xs text-muted-foreground">
		Years may restart in each Era. Existing dates must remain inside their Era.
	</p>
</fieldset>
