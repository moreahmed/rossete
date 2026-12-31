<script lang="ts">
	import { onMount } from 'svelte';
	import {
		listCards,
		type Card,
		type CardTemplate,
		type CardType,
		type ContentBlock
	} from '#lib/api/cards.ts';
	import { blockTypeLabel, blockSummary, truncateText } from '#lib/cards/blocks.ts';
	import { cardErrorText } from '#lib/cards/errors.ts';
	import type { CardTemplateFormValues } from '#lib/cards/templates.ts';
	import { propertyKindLabel } from '#lib/cards/types.ts';
	import { cardTypeLabel } from '#lib/cards/util.ts';
	import BlockEditor from '#lib/components/cards/BlockEditor.svelte';
	import CardReferencePicker from '#lib/components/cards/CardReferencePicker.svelte';

	interface Props {
		values: CardTemplateFormValues;
		errors: Record<string, string>;
		cardType: CardType | null;
		cardTypes: CardType[];
		worldId: string;
		disabled?: boolean;
		originalTemplate?: CardTemplate | null;
	}

	let {
		values = $bindable(),
		errors = $bindable({}),
		cardType,
		cardTypes,
		worldId,
		disabled = false,
		originalTemplate = null
	}: Props = $props();

	let untyped = $derived(values.typeId.trim() === '');
	let definitions = $derived(
		cardType && values.typeId && cardType.id === values.typeId
			? (cardType.propertyDefinitions ?? [])
			: []
	);
	let typeChoices = $derived.by(() => {
		const choices: CardType[] = [];
		for (const type of cardTypes) {
			if (choices.some((entry) => entry.id === type.id)) continue;
			choices.push(type);
		}
		if (cardType && !choices.some((entry) => entry.id === cardType.id)) {
			choices.push(cardType);
		}
		return choices;
	});
	let subtypeChoices = $derived.by(() => {
		if (!cardType) return [];
		const active = cardType.subtypes.filter((subtype) => subtype.status !== 'archived');
		const current = cardType.subtypes.find(
			(subtype) => subtype.id === values.subtypeId && subtype.status === 'archived'
		);
		if (current && !active.some((subtype) => subtype.id === current.id)) {
			return [...active, current];
		}
		return active;
	});
	let needsCardReferences = $derived(
		definitions.some((definition) => definition.kind === 'cardReference')
	);

	let referenceOptions = $state<Card[]>([]);
	let referenceOptionsLoading = $state(false);
	let referenceOptionsError = $state<string | null>(null);
	let referenceOptionsSeq = 0;

	async function loadReferenceOptions(id: string, force = false) {
		if (!id || (referenceOptionsLoading && !force)) return;
		const seq = ++referenceOptionsSeq;
		referenceOptionsLoading = true;
		referenceOptionsError = null;
		if (!force) {
			referenceOptions = [];
		}
		try {
			const result = await listCards(id, { limit: 100 });
			if (seq !== referenceOptionsSeq) return;
			referenceOptions = result.page.items.filter(
				(card) => card.status === 'active' && card.worldId === id
			);
		} catch (error) {
			if (seq !== referenceOptionsSeq) return;
			referenceOptionsError = cardErrorText(error);
		} finally {
			if (seq === referenceOptionsSeq) referenceOptionsLoading = false;
		}
	}

	onMount(() => {
		if (needsCardReferences && worldId) void loadReferenceOptions(worldId);
	});

	let blockEditorOpen = $state(false);
	let blockEditorIndex = $state<number | null>(null);
	let blockEditorBlock = $state<ContentBlock | null>(null);
	let blockEditorKey = $state(0);
	let blockNotice = $state<string | null>(null);

	$effect(() => {
		values.properties = values.properties ?? {};
		for (const definition of definitions) {
			if (!(definition.key in values.properties)) {
				values.properties[definition.key] = '';
			}
		}
	});

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((value): value is string => Boolean(value));
		return present.length > 0 ? present.join(' ') : undefined;
	}

	function propertyValue(key: string): string {
		return values.properties[key] ?? '';
	}

	function setPropertyValue(key: string, value: string) {
		values.properties[key] = value;
	}

	function handleTypeChange(nextTypeId: string) {
		values.typeId = nextTypeId;
		delete errors.typeId;
		if (!nextTypeId) {
			values.subtypeId = '';
			values.properties = {};
			delete errors.subtypeId;
			delete errors.properties;
			for (const key of Object.keys(errors)) {
				if (key.startsWith('property.')) delete errors[key];
			}
			return;
		}
		const nextType = typeChoices.find((type) => type.id === nextTypeId) ?? null;
		const subtypeExists = Boolean(
			values.subtypeId && nextType?.subtypes.some((subtype) => subtype.id === values.subtypeId)
		);
		if (!subtypeExists) {
			const hadSubtype = values.subtypeId !== '';
			values.subtypeId = '';
			if (hadSubtype || errors.subtypeId) delete errors.subtypeId;
		}
	}

	function clearBlockErrors() {
		for (const key of Object.keys(errors)) {
			if (key === 'contentBlocks' || key.startsWith('block.')) delete errors[key];
		}
	}

	function openAddBlock() {
		if (disabled || values.contentBlocks.length >= 100) return;
		blockEditorIndex = null;
		blockEditorBlock = null;
		blockEditorKey += 1;
		blockNotice = null;
		blockEditorOpen = true;
	}

	function openEditBlock(index: number) {
		if (disabled) return;
		const block = values.contentBlocks[index];
		if (!block) return;
		blockEditorIndex = index;
		blockEditorBlock = {
			id: block.id,
			type: block.type,
			data: { ...block.data }
		};
		blockEditorKey += 1;
		blockNotice = null;
		blockEditorOpen = true;
	}

	function closeBlockEditor() {
		blockEditorOpen = false;
		blockEditorBlock = null;
		blockEditorIndex = null;
	}

	function handleBlockSave(block: ContentBlock) {
		clearBlockErrors();
		if (blockEditorIndex === null) {
			values.contentBlocks = [...values.contentBlocks, block];
			blockNotice = 'Content block added.';
		} else {
			const index = blockEditorIndex;
			values.contentBlocks = values.contentBlocks.map((current, currentIndex) =>
				currentIndex === index ? block : current
			);
			blockNotice = `Block ${index + 1} updated.`;
		}
		closeBlockEditor();
	}

	function removeBlock(index: number) {
		if (disabled) return;
		clearBlockErrors();
		values.contentBlocks = values.contentBlocks.filter((_, current) => current !== index);
		if (blockEditorOpen) closeBlockEditor();
		blockNotice = `Block ${index + 1} removed.`;
	}

	function moveBlock(index: number, delta: number) {
		if (disabled) return;
		const target = index + delta;
		if (target < 0 || target >= values.contentBlocks.length) return;
		clearBlockErrors();
		const next = [...values.contentBlocks];
		const [moved] = next.splice(index, 1);
		next.splice(target, 0, moved);
		values.contentBlocks = next;
		blockNotice = `Block moved to position ${target + 1}.`;
	}
</script>

<div class="space-y-5">
	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-template-basics-heading">
		<div>
			<h2 id="card-template-basics-heading" class="text-base font-semibold text-foreground">
				Template details
			</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				The template stores initial property values and content blocks for Cards created from it.
				The default subtype is optional and remains independent after the template is applied.
			</p>
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div>
				<label for="card-template-name" class="block text-xs font-medium text-muted-foreground">
					Template name<span class="text-danger" aria-hidden="true"> *</span>
				</label>
				<input
					id="card-template-name"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					maxlength="120"
					{disabled}
					value={values.name}
					oninput={(event) => (values.name = event.currentTarget.value)}
					aria-invalid={errors.name ? 'true' : undefined}
					aria-describedby={describedBy(errors.name && 'card-template-name-error')}
				/>
				{#if errors.name}
					<p id="card-template-name-error" class="mt-1 text-xs text-danger">{errors.name}</p>
				{/if}
			</div>

			<div>
				<label for="card-template-type" class="block text-xs font-medium text-muted-foreground">
					Card type
				</label>
				<select
					id="card-template-type"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					disabled={disabled || Boolean(originalTemplate)}
					value={values.typeId}
					onchange={(event) => handleTypeChange(event.currentTarget.value)}
					aria-invalid={errors.typeId ? 'true' : undefined}
					aria-describedby={describedBy(
						originalTemplate && 'card-template-type-hint',
						errors.typeId && 'card-template-type-error'
					)}
				>
					<option value="">No type</option>
					{#each typeChoices as type (type.id)}
						<option
							value={type.id}
							disabled={type.status === 'archived' && type.id !== originalTemplate?.typeId}
						>
							{cardTypeLabel(type)}
						</option>
					{/each}
				</select>
				{#if originalTemplate}
					<p id="card-template-type-hint" class="mt-1 text-xs text-muted-foreground">
						The Card type cannot be changed after the template is created.
					</p>
				{/if}
				{#if errors.typeId}
					<p id="card-template-type-error" class="mt-1 text-xs text-danger">
						{errors.typeId}
					</p>
				{/if}
			</div>

			{#if untyped}
				<div>
					<p class="text-xs font-medium text-muted-foreground">Default subtype</p>
					<p class="mt-1 text-sm text-muted-foreground">Untyped templates have no subtype.</p>
					{#if errors.subtypeId}
						<p id="card-template-subtype-error" class="mt-1 text-xs text-danger">
							{errors.subtypeId}
						</p>
					{/if}
				</div>
			{:else}
				<div>
					<label
						for="card-template-subtype"
						class="block text-xs font-medium text-muted-foreground"
					>
						Default subtype
					</label>
					<select
						id="card-template-subtype"
						class="rs-control mt-1 w-full px-3 py-2 text-sm"
						{disabled}
						value={values.subtypeId}
						onchange={(event) => (values.subtypeId = event.currentTarget.value)}
						aria-invalid={errors.subtypeId ? 'true' : undefined}
						aria-describedby={describedBy(
							'subtype-hint',
							errors.subtypeId && 'card-template-subtype-error'
						)}
					>
						<option value="">No subtype</option>
						{#each subtypeChoices as subtype (subtype.id)}
							<option
								value={subtype.id}
								disabled={subtype.status === 'archived' &&
									subtype.id !== originalTemplate?.subtypeId}
							>
								{subtype.name}{subtype.status === 'archived' ? ' (archived)' : ''}
							</option>
						{/each}
					</select>
					{#if subtypeChoices.length === 0}
						<p id="subtype-hint" class="mt-1 text-xs text-muted-foreground">
							This Card type has no active subtypes yet. The template can still be saved without a
							default subtype.
						</p>
					{/if}
					{#if errors.subtypeId}
						<p id="card-template-subtype-error" class="mt-1 text-xs text-danger">
							{errors.subtypeId}
						</p>
					{/if}
				</div>
			{/if}
		</div>
	</section>

	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-template-properties-heading">
		<div>
			<h2 id="card-template-properties-heading" class="text-base font-semibold text-foreground">
				Property values
			</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				{#if untyped}
					Property values apply only to typed Card templates.
				{:else}
					Values are validated against the {cardType?.name ?? 'selected'} Card type's property definitions.
				{/if}
			</p>
		</div>
		{#if errors.propertyValues}
			<p class="text-xs text-danger">{errors.propertyValues}</p>
		{/if}
		{#if untyped}
			<p class="text-sm text-muted-foreground">
				Untyped templates do not store typed property values.
			</p>
		{:else if definitions.length === 0}
			<p class="text-sm text-muted-foreground">This Card type has no custom properties.</p>
		{:else}
			<div class="grid gap-4 sm:grid-cols-2">
				{#each definitions as definition, index (definition.key)}
					{@const fieldId = `template-property-${index}`}
					{@const errorKey = `property.${definition.key}`}
					{@const errorId = errors[errorKey] ? `${fieldId}-error` : undefined}
					{@const hintId = `${fieldId}-hint`}
					<div>
						<label for={fieldId} class="block text-xs font-medium text-muted-foreground">
							{definition.label}{#if definition.required}<span
									class="text-danger"
									aria-hidden="true"
								>
									*
								</span>{/if}
						</label>
						<p id={hintId} class="mt-0.5 text-[0.68rem] text-subtle">
							{propertyKindLabel(definition.kind)}{definition.required ? ' — required' : ''}
						</p>
						{#if definition.kind === 'boolean'}
							<select
								id={fieldId}
								class="rs-control mt-1 w-full px-3 py-2 text-sm"
								{disabled}
								value={propertyValue(definition.key)}
								onchange={(event) => setPropertyValue(definition.key, event.currentTarget.value)}
								aria-invalid={errors[errorKey] ? 'true' : undefined}
								aria-describedby={describedBy(hintId, errorId)}
							>
								<option value="">Not set</option>
								<option value="true">True</option>
								<option value="false">False</option>
							</select>
						{:else if definition.kind === 'option'}
							<select
								id={fieldId}
								class="rs-control mt-1 w-full px-3 py-2 text-sm"
								{disabled}
								value={propertyValue(definition.key)}
								onchange={(event) => setPropertyValue(definition.key, event.currentTarget.value)}
								aria-invalid={errors[errorKey] ? 'true' : undefined}
								aria-describedby={describedBy(hintId, errorId)}
							>
								<option value="">Not set</option>
								{#each definition.options ?? [] as option (option)}
									<option value={option}>{option}</option>
								{/each}
							</select>
						{:else if definition.kind === 'cardReference'}
							<CardReferencePicker
								id={fieldId}
								{worldId}
								value={propertyValue(definition.key)}
								options={referenceOptions}
								loading={referenceOptionsLoading}
								loadError={referenceOptionsError}
								onRetry={() => void loadReferenceOptions(worldId, true)}
								onChange={(nextValue: string) => setPropertyValue(definition.key, nextValue)}
								{disabled}
								{hintId}
								{errorId}
							/>
						{:else}
							<input
								id={fieldId}
								type={definition.kind === 'number' ? 'number' : 'text'}
								step={definition.kind === 'number' ? 'any' : undefined}
								class={[
									'rs-control mt-1 w-full px-3 py-2 text-sm',
									{ 'font-mono': definition.kind === 'dateTime' }
								]}
								{disabled}
								placeholder={definition.kind === 'dateTime' ? '2026-01-31T14:30:00Z' : undefined}
								value={propertyValue(definition.key)}
								oninput={(event) => setPropertyValue(definition.key, event.currentTarget.value)}
								aria-invalid={errors[errorKey] ? 'true' : undefined}
								aria-describedby={describedBy(hintId, errorId)}
							/>
						{/if}
						{#if errors[errorKey]}
							<p id={errorId} class="mt-1 text-xs text-danger">{errors[errorKey]}</p>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
	</section>

	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-template-blocks-heading">
		<div>
			<h2 id="card-template-blocks-heading" class="text-base font-semibold text-foreground">
				Content blocks
			</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				Add ordered content blocks that initialize new Cards created from this template.
			</p>
		</div>

		{#if errors.contentBlocks}
			<p class="text-xs text-danger">{errors.contentBlocks}</p>
		{/if}

		{#if values.contentBlocks.length === 0}
			<p class="text-sm text-muted-foreground">No content blocks added yet.</p>
		{:else}
			<ol class="space-y-2">
				{#each values.contentBlocks as block, index (block.id)}
					<li class="rounded-lg border border-border bg-surface-2 p-3">
						<div class="flex flex-wrap items-start justify-between gap-3">
							<div class="min-w-0">
								<p class="text-sm font-medium text-foreground">
									Block {index + 1} — {blockTypeLabel(block.type)}
								</p>
								<p class="mt-1 line-clamp-2 text-xs text-muted-foreground">
									{truncateText(blockSummary(block), 140) || 'No block content yet.'}
								</p>
							</div>
							<div class="flex flex-wrap items-center gap-1.5">
								<button
									type="button"
									class="rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
									aria-label={`Edit block ${index + 1}`}
									{disabled}
									onclick={() => openEditBlock(index)}
								>
									Edit
								</button>
								<button
									type="button"
									class="rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
									aria-label={`Move block ${index + 1} up`}
									disabled={disabled || index === 0}
									onclick={() => moveBlock(index, -1)}
								>
									Move up
								</button>
								<button
									type="button"
									class="rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
									aria-label={`Move block ${index + 1} down`}
									disabled={disabled || index === values.contentBlocks.length - 1}
									onclick={() => moveBlock(index, 1)}
								>
									Move down
								</button>
								<button
									type="button"
									class="rounded-md border border-danger/40 bg-danger/10 px-2.5 py-1.5 text-xs font-medium text-danger hover:bg-danger/20 disabled:opacity-50"
									aria-label={`Remove block ${index + 1}`}
									{disabled}
									onclick={() => removeBlock(index)}
								>
									Remove
								</button>
							</div>
						</div>
						{#if errors[`block.${index}`]}
							<p class="mt-2 text-xs text-danger">{errors[`block.${index}`]}</p>
						{/if}
					</li>
				{/each}
			</ol>
		{/if}

		<div class="flex flex-wrap items-center gap-3">
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
				disabled={disabled || values.contentBlocks.length >= 100 || blockEditorOpen}
				onclick={openAddBlock}
			>
				Add content block
			</button>
			<span class="text-xs text-subtle">
				{values.contentBlocks.length} of 100 blocks used
			</span>
		</div>

		{#if blockNotice}
			<p role="status" class="text-xs text-success">{blockNotice}</p>
		{/if}

		{#if blockEditorOpen}
			{#key blockEditorKey}
				<BlockEditor
					block={blockEditorBlock}
					onSave={handleBlockSave}
					onCancel={closeBlockEditor}
				/>
			{/key}
		{/if}
	</section>
</div>
