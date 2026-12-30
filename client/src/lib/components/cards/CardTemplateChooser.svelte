<script lang="ts">
	import type { CardTemplate, CardType, SystemCardTemplate } from '#lib/api/cards.ts';
	import { cardTemplateSelectionKey, type CardTemplateSelection } from '#lib/cards/templates.ts';

	interface Props {
		cardTypes: CardType[];
		templates: CardTemplate[];
		systemTemplates: SystemCardTemplate[];
		selectedTypeId: string;
		selectedTemplateId: string;
		loading: boolean;
		systemLoading: boolean;
		loadError: string | null;
		systemLoadError: string | null;
		applyingId: string | null;
		applyError: string | null;
		applyErrorRetryable?: boolean;
		duplicating?: boolean;
		duplicateError?: string | null;
		disabled?: boolean;
		onRetryLoad: () => void;
		onRetrySystemLoad: () => void;
		onRetryApply: () => void;
		onSelect: (selection: CardTemplateSelection | null) => void;
		onDuplicateSystemTemplate?: (template: SystemCardTemplate) => void;
	}

	let {
		cardTypes,
		templates,
		systemTemplates,
		selectedTypeId,
		selectedTemplateId,
		loading,
		systemLoading,
		loadError,
		systemLoadError,
		applyingId,
		applyError,
		applyErrorRetryable = false,
		duplicating = false,
		duplicateError = null,
		disabled = false,
		onRetryLoad,
		onRetrySystemLoad,
		onRetryApply,
		onSelect,
		onDuplicateSystemTemplate
	}: Props = $props();

	interface TemplateOption {
		selection: CardTemplateSelection;
		key: string;
		name: string;
		source: 'system' | 'world';
		typeLabel: string;
		subtypeLabel: string;
		label: string;
		version: number;
		propertyValueCount: number;
		contentBlockCount: number;
	}

	let search = $state('');

	let selectedType = $derived(cardTypes.find((type) => type.id === selectedTypeId) ?? null);

	function worldTypeInfo(template: CardTemplate): { typeLabel: string; subtypeLabel: string } {
		const type = template.typeId
			? (cardTypes.find((entry) => entry.id === template.typeId) ?? null)
			: null;
		const typeLabel = type?.name ?? (template.typeId ? 'Unknown type' : 'Untyped');
		const subtype = template.subtypeId
			? (type?.subtypes?.find((entry) => entry.id === template.subtypeId) ?? null)
			: null;
		return { typeLabel, subtypeLabel: subtype?.name ?? '' };
	}

	function systemTypeInfo(template: SystemCardTemplate): {
		typeLabel: string;
		subtypeLabel: string;
	} {
		const type = template.typeKey
			? (cardTypes.find((entry) => entry.systemKey === template.typeKey) ?? null)
			: null;
		const typeLabel = !template.typeKey ? 'Untyped' : (type?.name ?? template.typeKey);
		return { typeLabel, subtypeLabel: template.subtypeKey ?? '' };
	}

	function buildOption(selection: CardTemplateSelection): TemplateOption {
		const { typeLabel, subtypeLabel } =
			selection.source === 'system'
				? systemTypeInfo(selection.template)
				: worldTypeInfo(selection.template);
		const sourceLabel = selection.source === 'system' ? 'System' : 'World';
		const template = selection.template;
		return {
			selection,
			key: cardTemplateSelectionKey(selection),
			name: template.name,
			source: selection.source,
			typeLabel,
			subtypeLabel,
			label: `${template.name} — ${typeLabel}${
				subtypeLabel ? ` / ${subtypeLabel}` : ''
			} · ${sourceLabel}`,
			version: template.version,
			propertyValueCount: Object.keys(template.propertyValues ?? {}).length,
			contentBlockCount: (template.contentBlocks ?? []).length
		};
	}

	let worldSelections = $derived.by((): CardTemplateSelection[] => {
		const active = templates.filter((template) => template.status === 'active');
		const scoped = !selectedTypeId
			? active
			: active.filter((template) => template.typeId === null || template.typeId === selectedTypeId);
		return scoped.map((template) => ({ source: 'world' as const, template }));
	});
	let systemSelections = $derived.by((): CardTemplateSelection[] =>
		systemTemplates.map((template) => ({ source: 'system' as const, template }))
	);
	let allSelections = $derived([...systemSelections, ...worldSelections]);
	let allOptions = $derived(allSelections.map(buildOption));

	let normalizedSearch = $derived(search.trim().toLowerCase());
	let filteredOptions = $derived.by(() => {
		if (!normalizedSearch) return allOptions;
		return allOptions.filter((option) => option.name.toLowerCase().includes(normalizedSearch));
	});

	let currentSelection = $derived(
		allSelections.find((selection) => cardTemplateSelectionKey(selection) === selectedTemplateId) ??
			null
	);
	let currentOption = $derived(
		currentSelection
			? (allOptions.find((option) => option.key === cardTemplateSelectionKey(currentSelection)) ??
					null)
			: null
	);
	let currentSystemTemplate = $derived(
		currentSelection && currentSelection.source === 'system' ? currentSelection.template : null
	);

	let visibleOptions = $derived.by(() => {
		if (!currentOption) return filteredOptions;
		if (filteredOptions.some((option) => option.key === currentOption.key)) {
			return filteredOptions;
		}
		return [...filteredOptions, currentOption];
	});
	let visibleSystemOptions = $derived(
		visibleOptions.filter((option) => option.source === 'system')
	);
	let visibleWorldOptions = $derived(visibleOptions.filter((option) => option.source === 'world'));

	let applying = $derived(Boolean(applyingId));

	function handleSelect(event: Event) {
		const value = (event.currentTarget as HTMLSelectElement).value;
		if (!value) {
			onSelect(null);
			return;
		}
		const selection =
			allSelections.find((entry) => cardTemplateSelectionKey(entry) === value) ?? null;
		if (selection) onSelect(selection);
	}
</script>

<section
	class="rs-panel space-y-4 p-5"
	aria-labelledby="card-template-chooser-heading"
	aria-busy={loading || systemLoading || applying || duplicating}
>
	<div>
		<h2 id="card-template-chooser-heading" class="text-base font-semibold text-foreground">
			Start a new Card
		</h2>
		<p class="mt-1 text-sm text-muted-foreground">
			Start from <strong class="text-foreground">Blank</strong> or pick a reusable template from the system
			catalog or this World. Applying a template only fills this draft; you can edit the type, subtype,
			properties, and content blocks before creating the Card.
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
	{/if}

	{#if systemLoadError}
		<div
			role="alert"
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			<span>{systemLoadError}</span>
			<button
				type="button"
				class="rounded-md border border-danger/50 px-2.5 py-1 text-xs font-medium hover:bg-danger/10 disabled:opacity-60"
				disabled={systemLoading}
				onclick={onRetrySystemLoad}
			>
				Retry system templates
			</button>
		</div>
	{/if}

	{#if loading || systemLoading}
		<p role="status" class="text-sm text-muted-foreground">
			{#if loading}
				Loading active templates…
			{:else}
				Loading system templates…
			{/if}
		</p>
	{/if}

	<div class="grid gap-4 sm:grid-cols-2">
		<div>
			<label for="card-template-search" class="block text-xs font-medium text-muted-foreground">
				Search templates
			</label>
			<input
				id="card-template-search"
				type="search"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				placeholder="Search templates"
				{disabled}
				value={search}
				oninput={(event) => (search = event.currentTarget.value)}
			/>
		</div>
		<div>
			<label for="card-template-chooser" class="block text-xs font-medium text-muted-foreground">
				Starter template
			</label>
			<select
				id="card-template-chooser"
				class="rs-control mt-1 w-full px-3 py-2 text-sm"
				disabled={disabled || applying || (loading && systemLoading)}
				value={selectedTemplateId}
				onchange={handleSelect}
			>
				<option value="">Blank</option>
				{#if visibleSystemOptions.length > 0}
					<optgroup label="System templates">
						{#each visibleSystemOptions as option (option.key)}
							<option value={option.key}>{option.label}</option>
						{/each}
					</optgroup>
				{/if}
				{#if visibleWorldOptions.length > 0}
					<optgroup label="World templates">
						{#each visibleWorldOptions as option (option.key)}
							<option value={option.key}>{option.label}</option>
						{/each}
					</optgroup>
				{/if}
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
					disabled={applying || disabled}
					onclick={onRetryApply}
				>
					Retry apply
				</button>
			{/if}
		</div>
	{/if}

	{#if duplicateError}
		<div
			role="alert"
			class="rounded-lg border border-danger/50 bg-danger/10 px-4 py-3 text-sm text-danger"
		>
			{duplicateError}
		</div>
	{/if}

	{#if currentSelection && currentOption}
		<div class="rounded-lg border border-border bg-surface-2 p-4">
			<div class="flex flex-wrap items-center gap-2">
				<h3 class="text-sm font-semibold text-foreground">{currentOption.name}</h3>
				<span
					class="rounded-full border border-border bg-surface px-2 py-0.5 text-xs font-medium text-muted-foreground"
				>
					{currentOption.source === 'system' ? 'System' : 'World'}
				</span>
				<span class="text-xs text-muted-foreground">Version {currentOption.version}</span>
			</div>
			<div class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
				<span>
					Type: {currentOption.typeLabel}{currentOption.subtypeLabel
						? ` / ${currentOption.subtypeLabel}`
						: ''}
				</span>
				<span aria-hidden="true">·</span>
				<span>
					{currentOption.propertyValueCount} property values · {currentOption.contentBlockCount}
					content blocks
				</span>
			</div>
			{#if currentSelection.source === 'system'}
				<p class="mt-3 text-xs text-muted-foreground">
					System templates are owned by the platform and available to every World. Duplicate one to
					this World to customize it.
				</p>
				{#if currentSystemTemplate && onDuplicateSystemTemplate}
					<button
						type="button"
						class="mt-3 inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface px-2.5 py-1 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
						aria-label={`Duplicate system template ${currentOption.name} to this World`}
						disabled={disabled || duplicating || applying}
						onclick={() => {
							if (currentSystemTemplate) onDuplicateSystemTemplate?.(currentSystemTemplate);
						}}
					>
						{duplicating ? 'Duplicating…' : 'Duplicate to this World'}
					</button>
				{/if}
			{:else}
				<p class="mt-3 text-xs text-muted-foreground">World custom template owned by this World.</p>
			{/if}
		</div>
	{/if}

	{#if !loading && !systemLoading}
		{#if normalizedSearch && filteredOptions.length === 0}
			<p role="status" class="text-xs text-muted-foreground">No templates match this search.</p>
		{:else if allSelections.length === 0}
			{#if selectedType}
				<p class="text-xs text-muted-foreground">
					No active templates for {selectedType.name} yet. Choose Blank to create a Card without a template,
					or create a template from Card types.
				</p>
			{:else}
				<p class="text-xs text-muted-foreground">
					No active templates available in this World or the system catalog yet. Choose Blank and
					pick a Card type to begin.
				</p>
			{/if}
		{:else if selectedType && worldSelections.length === 0}
			<p class="text-xs text-muted-foreground">
				No active templates for {selectedType.name} yet. Choose Blank to create a Card without a template,
				or create a template from Card types.
			</p>
		{:else}
			<p class="text-xs text-muted-foreground">
				{selectedType
					? `${filteredOptions.length} active ${filteredOptions.length === 1 ? 'template' : 'templates'} for ${selectedType.name}.`
					: `${filteredOptions.length} active ${filteredOptions.length === 1 ? 'template' : 'templates'} available.`}
			</p>
		{/if}
	{/if}
</section>
