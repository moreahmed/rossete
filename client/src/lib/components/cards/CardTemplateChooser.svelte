<script lang="ts">
	import type { CardTemplate, CardType } from '#lib/api/cards.ts';

	interface Props {
		cardTypes: CardType[];
		templates: CardTemplate[];
		selectedTypeId: string;
		selectedTemplateId: string;
		loading: boolean;
		loadError: string | null;
		applyingId: string | null;
		applyError: string | null;
		applyErrorRetryable?: boolean;
		disabled?: boolean;
		onRetryLoad: () => void;
		onRetryApply: () => void;
		onSelect: (template: CardTemplate | null) => void;
	}

	let {
		cardTypes,
		templates,
		selectedTypeId,
		selectedTemplateId,
		loading,
		loadError,
		applyingId,
		applyError,
		applyErrorRetryable = false,
		disabled = false,
		onRetryLoad,
		onRetryApply,
		onSelect
	}: Props = $props();

	let search = $state('');

	let selectedType = $derived(cardTypes.find((type) => type.id === selectedTypeId) ?? null);
	let activeTypeIds = $derived(
		new Set(cardTypes.filter((type) => type.status !== 'archived').map((type) => type.id))
	);
	let scopedTemplates = $derived.by(() => {
		const active = templates.filter(
			(template) => template.status === 'active' && activeTypeIds.has(template.typeId)
		);
		if (!selectedTypeId) return active;
		return active.filter((template) => template.typeId === selectedTypeId);
	});
	let normalizedSearch = $derived(search.trim().toLowerCase());
	let filteredTemplates = $derived.by(() => {
		if (!normalizedSearch) return scopedTemplates;
		return scopedTemplates.filter((template) =>
			template.name.toLowerCase().includes(normalizedSearch)
		);
	});
	let currentTemplate = $derived(
		templates.find((template) => template.id === selectedTemplateId) ?? null
	);
	let visibleOptions = $derived.by(() => {
		if (currentTemplate && !filteredTemplates.some((template) => template.id === currentTemplate.id)) {
			return [...filteredTemplates, currentTemplate];
		}
		return filteredTemplates;
	});
	function typeNameFor(typeId: string): string {
		return cardTypes.find((type) => type.id === typeId)?.name ?? 'Unknown type';
	}

	function subtypeNameFor(typeId: string, subtypeId: string | null): string {
		if (!subtypeId) return '';
		const type = cardTypes.find((entry) => entry.id === typeId);
		return (
			type?.subtypes?.find((subtype) => subtype.id === subtypeId)?.name ?? 'Unavailable subtype'
		);
	}

	function optionLabel(template: CardTemplate): string {
		const typeName = typeNameFor(template.typeId);
		const subtypeName = subtypeNameFor(template.typeId, template.subtypeId);
		return `${template.name} — ${typeName}${subtypeName ? ` / ${subtypeName}` : ''}`;
	}

	function handleSelect(event: Event) {
		const value = (event.currentTarget as HTMLSelectElement).value;
		if (!value) {
			onSelect(null);
			return;
		}
		const template = templates.find((entry) => entry.id === value) ?? null;
		if (template) onSelect(template);
	}
</script>

<section
	class="rs-panel space-y-4 p-5"
	aria-labelledby="card-template-chooser-heading"
	aria-busy={loading || Boolean(applyingId)}
>
	<div>
		<h2 id="card-template-chooser-heading" class="text-base font-semibold text-foreground">
			Start a new Card
		</h2>
		<p class="mt-1 text-sm text-muted-foreground">
			Start from <strong class="text-foreground">Blank</strong> or pick an active reusable template.
			Applying a template only fills this draft; you can edit the type, subtype, properties, and
			content blocks before creating the Card.
		</p>
	</div>

	{#if loadError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{loadError}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
				disabled={loading}
				onclick={onRetryLoad}
			>
				Retry template list
			</button>
		</div>
	{:else if loading}
		<p role="status" class="text-sm text-muted-foreground">Loading active templates…</p>
	{/if}

	<div class="grid gap-4 sm:grid-cols-2">
		<div>
			<label
				for="card-template-search"
				class="block text-xs font-medium text-muted-foreground"
			>
				Search templates
			</label>
			<input
				id="card-template-search"
				type="search"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				placeholder="Search active templates"
				{disabled}
				value={search}
				oninput={(event) => (search = event.currentTarget.value)}
			/>
		</div>
		<div>
			<label
				for="card-template-chooser"
				class="block text-xs font-medium text-muted-foreground"
			>
				Starter template
			</label>
			<select
				id="card-template-chooser"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				disabled={disabled || loading || Boolean(applyingId)}
				value={selectedTemplateId}
				onchange={handleSelect}
			>
				<option value="">Blank</option>
				{#each visibleOptions as template (template.id)}
					<option value={template.id}>{optionLabel(template)}</option>
				{/each}
			</select>
			{#if applyingId}
				<p role="status" class="mt-1 text-xs text-muted-foreground">Applying template…</p>
			{/if}
		</div>
	</div>

	{#if applyError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{applyError}</span>
			{#if applyErrorRetryable}
				<button
					type="button"
					class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
					disabled={Boolean(applyingId) || disabled}
					onclick={onRetryApply}
				>
					Retry apply
				</button>
			{/if}
		</div>
	{/if}

	{#if !loadError && !loading}
		{#if !selectedTypeId && scopedTemplates.length === 0}
			<p class="text-xs text-muted-foreground">
				No active templates in this World yet. Choose Blank and pick a Card type to begin.
			</p>
		{:else if selectedType && scopedTemplates.length === 0}
			<p class="text-xs text-muted-foreground">
				No active templates for {selectedType.name} yet. Choose Blank to create a Card without a
				template, or create a template from Card types.
			</p>
		{:else if normalizedSearch && filteredTemplates.length === 0}
			<p role="status" class="text-xs text-muted-foreground">No templates match this search.</p>
		{:else}
			<p class="text-xs text-muted-foreground">
				{selectedType
					? `${filteredTemplates.length} active ${filteredTemplates.length === 1 ? 'template' : 'templates'} for ${selectedType.name}.`
					: `${filteredTemplates.length} active ${filteredTemplates.length === 1 ? 'template' : 'templates'} available.`}
			</p>
		{/if}
	{/if}
</section>
