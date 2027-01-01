<script lang="ts">
	import { untrack } from 'svelte';
	import { generateUuid, type ContentBlock } from '#lib/api/cards.ts';
	import {
		BLOCK_TYPES,
		blockFieldValuesFromData,
		blockTypeDefinition,
		buildBlockData
	} from '#lib/cards/blocks.ts';

	interface Props {
		block?: ContentBlock | null;
		onSave: (block: ContentBlock) => void;
		onCancel: () => void;
	}

	let { block = null, onSave, onCancel }: Props = $props();

	const initialBlock = untrack(() => block);
	let selectedType = $state(initialBlock?.type ?? 'text');
	let values = $state<Record<string, string>>(
		blockFieldValuesFromData(initialBlock?.type ?? 'text', initialBlock?.data)
	);
	let errors = $state<Record<string, string>>({});
	const blockId = initialBlock?.id ?? generateUuid();

	let definition = $derived(blockTypeDefinition(selectedType));
	let heading = $derived(block ? 'Edit content block' : 'Add content block');

	function handleTypeChange(event: Event) {
		const nextType = (event.currentTarget as HTMLSelectElement).value;
		if (nextType === selectedType) return;
		selectedType = nextType;
		values = blockFieldValuesFromData(nextType, null);
		errors = {};
	}

	function setFieldValue(key: string, value: string) {
		values[key] = value;
	}

	function saveBlock() {
		const nextErrors: Record<string, string> = {};
		const definitionForType = blockTypeDefinition(selectedType);
		if (!definitionForType) nextErrors.type = 'Choose a supported content block type.';
		const baseData = block && block.type === selectedType ? block.data : undefined;
		const built = buildBlockData(selectedType, values, baseData);
		for (const [key, message] of Object.entries(built.errors)) {
			nextErrors[key] = message;
		}
		errors = nextErrors;
		if (Object.keys(nextErrors).length > 0) return;
		onSave({ id: blockId, type: selectedType, schemaVersion: 1, data: built.data });
	}

	function describedBy(...ids: (string | false | null | undefined)[]): string | undefined {
		const present = ids.filter((value): value is string => Boolean(value));
		return present.length > 0 ? present.join(' ') : undefined;
	}
</script>

<div
	class="space-y-3 rounded-lg border border-border bg-surface-2 p-4"
	role="group"
	aria-label={heading}
>
	<div>
		<h3 class="text-sm font-semibold text-foreground">{heading}</h3>
		<p class="mt-1 text-xs text-muted-foreground">
			Content blocks are validated against the registered block schema for their type.
		</p>
	</div>

	<div>
		<label for="block-editor-type" class="block text-xs font-medium text-muted-foreground">
			Block type
		</label>
		<select
			id="block-editor-type"
			class="rs-control mt-1 w-full px-3 py-2 text-sm"
			value={selectedType}
			onchange={handleTypeChange}
			aria-invalid={errors.type ? 'true' : undefined}
			aria-describedby={describedBy(errors.type && 'block-editor-type-error')}
		>
			{#each BLOCK_TYPES as blockType (blockType.type)}
				<option value={blockType.type}>{blockType.label}</option>
			{/each}
		</select>
		{#if definition?.description}
			<p class="mt-1 text-xs text-subtle">{definition.description}</p>
		{/if}
		{#if errors.type}
			<p id="block-editor-type-error" class="mt-1 text-xs text-danger">{errors.type}</p>
		{/if}
	</div>

	{#if definition}
		{#each definition.fields as field (field.key)}
			{@const fieldId = `block-field-${field.key}`}
			{@const errorId = `${fieldId}-error`}
			{@const hintId = field.hint ? `${fieldId}-hint` : undefined}
			<div>
				<label for={fieldId} class="block text-xs font-medium text-muted-foreground">
					{field.label}{#if field.required}<span class="text-danger" aria-hidden="true">
							*
						</span>{/if}
				</label>
				{#if field.kind === 'textarea' || field.kind === 'json'}
					<textarea
						id={fieldId}
						rows={field.kind === 'json' ? 5 : 4}
						class={[
							'rs-control mt-1 w-full px-3 py-2 text-sm',
							{ 'font-mono': field.kind === 'json' }
						]}
						placeholder={field.placeholder}
						value={values[field.key] ?? ''}
						oninput={(event) => setFieldValue(field.key, event.currentTarget.value)}
						aria-invalid={errors[field.key] ? 'true' : undefined}
						aria-describedby={describedBy(hintId, errors[field.key] && errorId)}></textarea>
				{:else}
					<input
						id={fieldId}
						type="text"
						class="rs-control mt-1 w-full px-3 py-2 text-sm"
						placeholder={field.placeholder}
						value={values[field.key] ?? ''}
						oninput={(event) => setFieldValue(field.key, event.currentTarget.value)}
						aria-invalid={errors[field.key] ? 'true' : undefined}
						aria-describedby={describedBy(hintId, errors[field.key] && errorId)}
					/>
				{/if}
				{#if field.hint}
					<p id={hintId} class="mt-1 text-xs text-subtle">{field.hint}</p>
				{/if}
				{#if errors[field.key]}
					<p id={errorId} class="mt-1 text-xs text-danger">{errors[field.key]}</p>
				{/if}
			</div>
		{/each}
	{/if}

	{#if errors.id}
		<p class="text-xs text-danger">{errors.id}</p>
	{/if}
	{#if errors.data}
		<p class="text-xs text-danger">{errors.data}</p>
	{/if}

	<div class="flex flex-wrap items-center gap-2">
		<button
			type="button"
			class="inline-flex min-h-9 items-center justify-center rounded-md bg-primary px-3.5 py-2 text-sm font-medium text-primary-foreground hover:bg-primary-hover"
			onclick={saveBlock}
		>
			{block ? 'Save block' : 'Add block'}
		</button>
		<button
			type="button"
			class="inline-flex min-h-9 items-center justify-center rounded-md border border-border bg-surface-2 px-3.5 py-2 text-sm font-medium text-foreground hover:bg-surface-hover"
			onclick={onCancel}
		>
			Cancel
		</button>
	</div>
</div>
