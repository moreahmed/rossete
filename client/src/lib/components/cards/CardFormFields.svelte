<script lang="ts">
	import ParentDocumentPicker from '#lib/components/cards/ParentDocumentPicker.svelte';
	import { onMount } from 'svelte';
	import { listCards, type Card, type CardType, type ContentBlock } from '#lib/api/cards.ts';
	import { blockTypeLabel, blockSummary, truncateText, canEditBlock } from '#lib/cards/blocks.ts';
	import { cardErrorText } from '#lib/cards/errors.ts';
	import { type CardFormValues } from '#lib/cards/form.ts';
	import { propertyKindLabel } from '#lib/cards/types.ts';
	import { cardTypeLabel } from '#lib/cards/util.ts';
	import BlockEditor from '#lib/components/cards/BlockEditor.svelte';
	import CardReferencePicker from '#lib/components/cards/CardReferencePicker.svelte';
	import CoverImagePicker from '#lib/components/cards/CoverImagePicker.svelte';
	import Modal from '#lib/components/Modal.svelte';

	interface Props {
		onTypeChange?: () => void;
		values: CardFormValues;
		errors: Record<string, string>;
		cardTypes: CardType[];
		mode: 'create' | 'edit';
		disabled?: boolean;
		worldId?: string;
		originalCard?: Card | null;
	}

	let {
		onTypeChange = undefined,
		values = $bindable(),
		errors = $bindable({}),
		cardTypes,
		mode,
		disabled = false,
		worldId = '',
		originalCard = null
	}: Props = $props();

	let convertModalOpen = $state(false);

	let selectedType = $derived(cardTypes.find((type) => type.id === values.typeId) ?? null);
	let typeChoices = $derived.by(() => {
		const active = cardTypes.filter((type) => type.status !== 'archived');
		const currentArchived = cardTypes.find(
			(type) => type.id === values.typeId && type.status === 'archived'
		);
		if (currentArchived && !active.some((type) => type.id === currentArchived.id)) {
			return [...active, currentArchived];
		}
		return active;
	});
	let subtypes = $derived(selectedType?.subtypes ?? []);
	let subtypeChoices = $derived.by(() => {
		if (!selectedType) return [];
		if (selectedType.status === 'archived') {
			return selectedType.subtypes.filter((subtype) => subtype.id === values.subtypeId);
		}
		const active = selectedType.subtypes.filter((subtype) => subtype.status !== 'archived');
		const currentArchived = selectedType.subtypes.find(
			(subtype) => subtype.id === values.subtypeId && subtype.status === 'archived'
		);
		if (currentArchived && !active.some((subtype) => subtype.id === currentArchived.id)) {
			return [...active, currentArchived];
		}
		return active;
	});
	let subtypeLocked = $derived(mode === 'edit' && selectedType?.status === 'archived');
	let currentSubtypeArchived = $derived(
		Boolean(
			values.subtypeId &&
			subtypes.some((subtype) => subtype.id === values.subtypeId && subtype.status === 'archived')
		)
	);
	let definitions = $derived(selectedType?.propertyDefinitions ?? []);
	let needsCardReferences = $derived(
		definitions.some((definition) => definition.kind === 'cardReference')
	);

	let referenceOptions = $state<Card[]>([]);
	let referenceOptionsLoading = $state(false);
	let referenceOptionsLoaded = $state(false);
	let referenceOptionsError = $state<string | null>(null);
	let referenceOptionsSeq = 0;

	async function loadReferenceOptions(id: string, force = false) {
		if (!id || (referenceOptionsLoading && !force)) return;
		const seq = ++referenceOptionsSeq;
		referenceOptionsLoading = true;
		referenceOptionsError = null;
		if (!force) {
			referenceOptions = [];
			referenceOptionsLoaded = false;
		}
		try {
			const result = await listCards(id, { limit: 100 });
			if (seq !== referenceOptionsSeq) return;
			referenceOptions = result.page.items.filter(
				(card) => card.status === 'active' && card.worldId === id
			);
			referenceOptionsLoaded = true;
		} catch (error) {
			if (seq !== referenceOptionsSeq) return;
			referenceOptionsError = cardErrorText(error);
			referenceOptionsLoaded = true;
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
		if (!selectedType || !values.typeId) return;
		const currentProperties = values.properties;
		if (!currentProperties) {
			values.properties = {};
		}
		const properties = values.properties;
		for (const definition of definitions) {
			if (!(definition.key in properties)) {
				properties[definition.key] = '';
			}
		}
	});

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((value): value is string => Boolean(value));
		return present.length > 0 ? present.join(' ') : undefined;
	}

	function handleTypeChange(event: Event) {
		const select = event.currentTarget as HTMLSelectElement;
		const nextTypeId = select.value;
		const previousTypeId = values.typeId;

		if (previousTypeId && !nextTypeId) {
			select.value = previousTypeId;
			convertModalOpen = true;
			return;
		}

		const nextType = cardTypes.find((type) => type.id === nextTypeId) ?? null;
		const nextTypeNeedsReferences = (nextType?.propertyDefinitions ?? []).some(
			(definition) => definition.kind === 'cardReference'
		);
		values.typeId = nextTypeId;
		if (!previousTypeId) {
			values.subtypeId = '';
			onTypeChange?.();
			if (nextTypeNeedsReferences && worldId && !referenceOptionsLoaded) {
				void loadReferenceOptions(worldId);
			}
			return;
		}
		onTypeChange?.();
		if (nextTypeNeedsReferences && worldId && !referenceOptionsLoaded) {
			void loadReferenceOptions(worldId);
		}
		if (!nextTypeId) {
			values.subtypeId = '';
			return;
		}
		if (!values.subtypeId) return;
		const retainedSubtype =
			mode === 'edit' &&
			Boolean(originalCard) &&
			nextTypeId === originalCard?.typeId &&
			values.subtypeId === (originalCard?.subtypeId ?? '');
		const nextSubtype =
			nextType?.subtypes.find((subtype) => subtype.id === values.subtypeId) ?? null;
		if (
			!retainedSubtype &&
			(!nextSubtype || nextType?.status === 'archived' || nextSubtype.status === 'archived')
		) {
			values.subtypeId = '';
		}
	}

	function cancelConvertToUntyped() {
		convertModalOpen = false;
	}

	function confirmConvertToUntyped() {
		values.typeId = '';
		values.subtypeId = '';
		values.properties = {};
		delete errors.typeId;
		delete errors.subtypeId;
		delete errors.properties;
		for (const key of Object.keys(errors)) {
			if (key.startsWith('property.')) delete errors[key];
		}
		convertModalOpen = false;
		onTypeChange?.();
	}

	function updateAlias(index: number, value: string) {
		values.aliases[index] = value;
	}

	function addAlias() {
		if (values.aliases.length >= 50) return;
		values.aliases = [...values.aliases, ''];
	}

	function moveAlias(index: number, delta: number) {
		const target = index + delta;
		if (disabled || target < 0 || target >= values.aliases.length) return;
		const next = [...values.aliases];
		[next[index], next[target]] = [next[target], next[index]];
		values.aliases = next;
	}

	function removeAlias(index: number) {
		values.aliases = values.aliases.filter((_, current) => current !== index);
	}

	function propertyValue(key: string): string {
		return values.properties[key] ?? '';
	}

	function setPropertyValue(key: string, value: string) {
		values.properties[key] = value;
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
		if (!block || !canEditBlock(block)) return;
		blockEditorIndex = index;
		blockEditorBlock = {
			id: block.id,
			schemaVersion: block.schemaVersion,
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
			blockNotice = 'Content block added to draft. Save changes to persist it.';
		} else {
			const index = blockEditorIndex;
			values.contentBlocks = values.contentBlocks.map((current, currentIndex) =>
				currentIndex === index ? block : current
			);
			blockNotice = `Block ${index + 1} updated in draft. Save changes to persist it.`;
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
	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-basics-heading">
		<div>
			<h2 id="card-basics-heading" class="text-base font-semibold text-foreground">Card basics</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				Names and aliases are canonical in this World. Duplicate Card names are allowed, while
				aliases must be unique within this Card.
			</p>
		</div>

		<div class="grid gap-4 sm:grid-cols-2">
			<div class="sm:col-span-2">
				<label for="card-name" class="block text-xs font-medium text-muted-foreground">
					Card name<span class="text-danger" aria-hidden="true"> *</span>
				</label>
				<input
					id="card-name"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					maxlength="200"
					{disabled}
					value={values.name}
					oninput={(event) => (values.name = event.currentTarget.value)}
					aria-invalid={errors.name ? 'true' : undefined}
					aria-describedby={describedBy(errors.name && 'card-name-error')}
				/>
				{#if errors.name}
					<p id="card-name-error" class="mt-1 text-xs text-danger">{errors.name}</p>
				{/if}
			</div>

			<div>
				<label for="card-type" class="block text-xs font-medium text-muted-foreground">
					Card type
				</label>
				<select
					id="card-type"
					class="rs-control mt-1 w-full px-3 py-2 text-sm"
					{disabled}
					value={values.typeId}
					onchange={handleTypeChange}
					aria-invalid={errors.typeId ? 'true' : undefined}
					aria-describedby={describedBy(
						selectedType?.status === 'archived' && 'card-type-archived-hint',
						!values.typeId && 'card-untyped-hint',
						errors.typeId && 'card-type-error'
					)}
				>
					<option value="">No type</option>
					{#each typeChoices as type (type.id)}
						<option value={type.id} disabled={type.status === 'archived'}>
							{cardTypeLabel(type)}
						</option>
					{/each}
				</select>
				{#if selectedType?.status === 'archived'}
					<p id="card-type-archived-hint" class="mt-1 text-xs text-muted-foreground">
						This archived type is retained for the Card. Choose an active type to change its
						classification.
					</p>
				{/if}
				{#if errors.typeId}
					<p id="card-type-error" class="mt-1 text-xs text-danger">{errors.typeId}</p>
				{/if}
			</div>

			{#if !values.typeId}
				<div>
					<p id="card-untyped-hint" class="mt-1 text-xs text-muted-foreground">
						This Card is untyped: it has no subtype and no typed properties. Name, aliases, cover
						image, parent document, and content blocks are still supported.
					</p>
				</div>
			{:else}
				<div>
					<label for="card-subtype" class="block text-xs font-medium text-muted-foreground">
						Subtype
					</label>
					<select
						id="card-subtype"
						class="rs-control mt-1 w-full px-3 py-2 text-sm"
						disabled={disabled || subtypeLocked || subtypeChoices.length === 0}
						value={values.subtypeId}
						onchange={(event) => (values.subtypeId = event.currentTarget.value)}
						aria-invalid={errors.subtypeId ? 'true' : undefined}
						aria-describedby={describedBy(
							subtypeLocked && 'card-subtype-locked-hint',
							!subtypeLocked && currentSubtypeArchived && 'card-subtype-archived-hint',
							errors.subtypeId && 'card-subtype-error'
						)}
					>
						<option value="">No subtype</option>
						{#each subtypeChoices as subtype (subtype.id)}
							<option value={subtype.id} disabled={subtype.status === 'archived'}>
								{subtype.name}{subtype.status === 'archived' ? ' (archived)' : ''}
							</option>
						{/each}
					</select>
					{#if subtypeLocked}
						<p id="card-subtype-locked-hint" class="mt-1 text-xs text-muted-foreground">
							The subtype cannot change while this Card retains an archived type.
						</p>
					{:else if currentSubtypeArchived}
						<p id="card-subtype-archived-hint" class="mt-1 text-xs text-muted-foreground">
							This archived subtype is retained unless you choose an active subtype.
						</p>
					{/if}
					{#if errors.subtypeId}
						<p id="card-subtype-error" class="mt-1 text-xs text-danger">{errors.subtypeId}</p>
					{/if}
				</div>
			{/if}

			<div class="sm:col-span-2">
				<label for="card-parent-document" class="block text-xs font-medium text-muted-foreground">
					Parent document ID
				</label>
				<input
					id="card-parent-document"
					type="text"
					class="rs-control mt-1 w-full px-3 py-2 font-mono text-sm"
					placeholder="Optional same-World document UUID"
					{disabled}
					value={values.parentDocumentId}
					oninput={(event) => (values.parentDocumentId = event.currentTarget.value)}
					aria-invalid={errors.parentDocumentId ? 'true' : undefined}
					aria-describedby={describedBy(
						'card-parent-document-hint',
						errors.parentDocumentId && 'card-parent-document-error'
					)}
				/>
				<p id="card-parent-document-hint" class="mt-1 text-xs text-subtle">
					Leave blank to keep this Card outside the document hierarchy.
				</p>
				{#if errors.parentDocumentId}
					<p id="card-parent-document-error" class="mt-1 text-xs text-danger">
						{errors.parentDocumentId}
					</p>
				{/if}
				<ParentDocumentPicker
					{worldId}
					{disabled}
					selectedId={values.parentDocumentId}
					onSelect={(id: string) => {
						values.parentDocumentId = id;
					}}
				/>
			</div>
		</div>

		<fieldset aria-describedby={describedBy(errors.aliases && 'card-aliases-error')}>
			<legend class="text-xs font-medium text-muted-foreground">Aliases</legend>
			{#if values.aliases.length === 0}
				<p class="mt-1 text-sm text-muted-foreground">No aliases added.</p>
			{:else}
				<ul class="mt-2 space-y-2">
					{#each values.aliases as alias, index (index)}
						<li class="flex flex-wrap items-end gap-2">
							<div class="min-w-[12rem] flex-1">
								<label for={`card-alias-${index}`} class="block text-xs text-muted-foreground">
									Alias {index + 1}
								</label>
								<input
									id={`card-alias-${index}`}
									type="text"
									class="rs-control mt-1 w-full px-3 py-2 text-sm"
									aria-describedby={errors.aliases ? 'card-aliases-error' : undefined}
									{disabled}
									value={alias}
									oninput={(event) => updateAlias(index, event.currentTarget.value)}
								/>
							</div>
							<button
								type="button"
								class="rs-control min-h-9 px-3 text-xs"
								aria-label={`Move alias ${index + 1} up`}
								disabled={disabled || index === 0}
								onclick={() => moveAlias(index, -1)}
							>
								Move up
							</button>
							<button
								type="button"
								class="rs-control min-h-9 px-3 text-xs"
								aria-label={`Move alias ${index + 1} down`}
								disabled={disabled || index === values.aliases.length - 1}
								onclick={() => moveAlias(index, 1)}
							>
								Move down
							</button>
							<button
								type="button"
								class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-2 text-xs font-medium text-muted-foreground hover:bg-surface-hover hover:text-foreground disabled:opacity-60"
								aria-label={`Remove alias ${index + 1}`}
								{disabled}
								onclick={() => removeAlias(index)}
							>
								Remove
							</button>
						</li>
					{/each}
				</ul>
			{/if}
			<div class="mt-2 flex flex-wrap items-center gap-2">
				<button
					type="button"
					class="inline-flex min-h-8 items-center justify-center rounded-md border border-border bg-surface-2 px-3 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-60"
					disabled={disabled || values.aliases.length >= 50}
					onclick={addAlias}
				>
					Add alias
				</button>
				<span class="text-xs text-subtle">
					{values.aliases.length} of 50 alias rows used
				</span>
			</div>
			{#if errors.aliases}
				<p id="card-aliases-error" class="mt-1 text-xs text-danger">{errors.aliases}</p>
			{/if}
		</fieldset>
	</section>

	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-cover-heading">
		<div>
			<h2 id="card-cover-heading" class="text-base font-semibold text-foreground">Cover image</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				Choose an image from this World's media library or upload a new one, then optionally store
				normalized crop and rotation metadata. Binary media is not stored on the Card.
			</p>
		</div>
		<CoverImagePicker bind:values bind:errors {worldId} {disabled} />
	</section>

	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-properties-heading">
		<div>
			<h2 id="card-properties-heading" class="text-base font-semibold text-foreground">
				Typed properties
			</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				Values are validated against the selected Card type's property definitions.
			</p>
		</div>
		{#if errors.properties}
			<p class="text-xs text-danger">{errors.properties}</p>
		{/if}
		{#if !selectedType && !values.typeId}
			<p class="text-sm text-muted-foreground">
				Untyped Cards do not store typed properties. Select a Card type to load its typed
				properties.
			</p>
		{:else if !selectedType}
			<p class="text-sm text-muted-foreground">Select a Card type to load its typed properties.</p>
		{:else if definitions.length === 0}
			<p class="text-sm text-muted-foreground">This Card type has no custom properties.</p>
		{:else}
			<div class="grid gap-4 sm:grid-cols-2">
				{#each definitions as definition, index (definition.key)}
					{@const fieldId = `card-property-${index}`}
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
							{propertyKindLabel(definition.kind)}{definition.required ? ' · required' : ''}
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

	<section class="rs-panel space-y-4 p-5" aria-labelledby="card-blocks-heading">
		<div>
			<h2 id="card-blocks-heading" class="text-base font-semibold text-foreground">
				Content blocks
			</h2>
			<p class="mt-1 text-sm text-muted-foreground">
				Manage ordered Card content blocks in this draft. Save changes to persist them.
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
									Block {index + 1} · {blockTypeLabel(block.type)}
								</p>
								{#if !canEditBlock(block)}<p class="mt-1 text-xs text-muted-foreground">
										Unsupported block type or schema version. Content is preserved read-only.
									</p>{/if}
								<p class="mt-1 line-clamp-2 text-xs text-muted-foreground">
									{truncateText(blockSummary(block), 140) || 'No block content yet.'}
								</p>
							</div>
							<div class="flex flex-wrap items-center gap-1.5">
								<button
									type="button"
									class="rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
									aria-label={`Edit block ${index + 1}`}
									disabled={disabled || !canEditBlock(block)}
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

	<Modal
		id="convert-card-untyped"
		open={convertModalOpen}
		title="Convert to untyped Card"
		description="Converting removes the subtype and clears all typed property values. Name, aliases, cover image, parent document, and content blocks are kept."
		onclose={cancelConvertToUntyped}
	>
		<p class="text-sm text-muted-foreground">
			This change cannot be undone after you save. Select No type only if you want to remove the
			Card type, subtype, and all typed property values from this Card.
		</p>
		{#snippet footer()}
			<button
				type="button"
				class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
				onclick={cancelConvertToUntyped}
			>
				Cancel
			</button>
			<button
				type="button"
				class="text-danger-foreground inline-flex min-h-9 items-center justify-center rounded-md bg-danger px-3.5 py-2 text-sm font-medium hover:bg-danger/90"
				onclick={confirmConvertToUntyped}
			>
				Convert to untyped
			</button>
		{/snippet}
	</Modal>
</div>
