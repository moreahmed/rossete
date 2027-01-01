<script lang="ts">
	import type { Editor } from '@tiptap/core';
	import type { Transaction } from '@tiptap/pm/state';
	import { untrack } from 'svelte';
	import { documentBlocksApi } from '#lib/api/content-blocks.ts';
	import { getWorldPreferences } from '#lib/api/worlds.ts';
	import {
		CardApiError,
		createCard,
		generateUuid,
		getCard,
		listCardTypes,
		type Card,
		type CardType
	} from '#lib/api/cards.ts';
	import {
		buildCreateCardInput,
		emptyCardForm,
		mapCardFieldErrors,
		validateCardForm
	} from '#lib/cards/form.ts';
	import { cardErrorText, operationErrorMessage } from '#lib/cards/errors.ts';
	import CardFormFields from '#lib/components/cards/CardFormFields.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import {
		EntityDetectionCoordinator,
		type EntityDetectionState,
		type EntitySuggestion,
		type EntityCard
	} from '#lib/documents/entity-detection.ts';

	interface Props {
		editor: Editor;
		worldId: string;
		accountId?: string;
		documentId?: string;
		blockId?: string;
		contentEtag?: string;
		disabled: boolean;
	}
	let { editor, worldId, accountId, documentId, blockId, contentEtag, disabled }: Props = $props();
	const uid = $props.id();
	let coordinator: EntityDetectionCoordinator | undefined;
	let detectionState = $state.raw<EntityDetectionState>({
		busy: false,
		error: '',
		notice: '',
		suggestions: []
	});
	let occurrence = $state<Record<string, number>>({});
	let creating = $state.raw<EntitySuggestion>();
	let form = $state(emptyCardForm());
	let cardTypes = $state.raw<CardType[]>([]);
	let fields = $state<Record<string, string>>({});
	let createError = $state('');
	let loadingTypes = $state(false);
	let saving = $state(false);
	let created = $state.raw<Card>();
	let creationKey = '';
	let creationScope = $state('');
	let creationSnapshot = $state('');
	let creationRequest = 0;
	let showLowerConfidence = $state(false);
	let notice = $state('');
	let editorSnapshot = $state('');
	let selectedType = $derived(cardTypes.find((type) => type.id === form.typeId) ?? null);
	let shown = $derived(
		detectionState.suggestions.filter(
			(suggestion) => showLowerConfidence || suggestion.confidence !== 'low'
		)
	);
	let lowerCount = $derived(
		detectionState.suggestions.filter((suggestion) => suggestion.confidence === 'low').length
	);
	function scope() {
		return JSON.stringify([accountId, worldId, documentId, blockId]);
	}
	function editable() {
		return !disabled && !!accountId && !!documentId && !!blockId && !!contentEtag;
	}
	function overlapping(suggestion: EntitySuggestion) {
		return detectionState.suggestions.some(
			(other) =>
				other.id !== suggestion.id &&
				other.occurrences.some((a) =>
					suggestion.occurrences.some((b) => a.start < b.end && b.start < a.end)
				)
		);
	}
	function findEntities() {
		if (!editable()) {
			notice = 'Save this block and reconnect before finding entities.';
			return;
		}
		notice = '';
		void coordinator?.scan(true);
	}

	$effect(() => {
		const instance = editor;
		return untrack(() => {
			const current = new EntityDetectionCoordinator({
				editor: instance,
				scope,
				identity: () => JSON.stringify([scope(), contentEtag]),
				blockId: () => blockId ?? '',
				canScan: editable,
				preference: async (signal) => {
					const { ai } = (await getWorldPreferences(worldId, signal)).preferences;
					return ai.assistantEnabled && ai.entityDetectionEnabled;
				},
				detect: (content, signal) =>
					documentBlocksApi(worldId, documentId!).detectEntities(
						blockId!,
						content,
						contentEtag!,
						signal
					),
				readCard: async (cardId, signal) => {
					const { card } = await getCard(worldId, cardId, signal);
					return {
						id: card.id,
						name: card.name,
						active: card.status === 'active' && card.worldId === worldId
					};
				},
				changed: (value) => {
					detectionState = value;
				}
			});
			coordinator = current;
			editorSnapshot = JSON.stringify(instance.getJSON());
			const transaction = ({ transaction }: { transaction: Transaction }) => {
				if (transaction.docChanged) editorSnapshot = JSON.stringify(instance.getJSON());
				current.transaction(transaction);
			};
			const start = () => current.cancel();
			const end = () => current.schedule();
			instance.on('transaction', transaction);
			instance.view.dom.addEventListener('compositionstart', start);
			instance.view.dom.addEventListener('compositionend', end);
			current.schedule();
			return () => {
				current.destroy();
				instance.off('transaction', transaction);
				instance.view.dom.removeEventListener('compositionstart', start);
				instance.view.dom.removeEventListener('compositionend', end);
				creationRequest++;
			};
		});
	});
	$effect(() => {
		void accountId;
		void worldId;
		void documentId;
		void blockId;
		void contentEtag;
		void disabled;
		untrack(() => coordinator?.schedule());
	});
	$effect(() => {
		const currentScope = scope();
		untrack(() => {
			if (creationScope && creationScope !== currentScope) {
				creating = undefined;
				created = undefined;
				form = emptyCardForm();
				fields = {};
				createError = '';
				creationRequest++;
			}
		});
	});

	async function openCreation(suggestion: EntitySuggestion) {
		if (!editable() || saving) return;
		coordinator?.cancel();
		creating = suggestion;
		form = { ...emptyCardForm(), name: suggestion.label };
		fields = {};
		createError = '';
		created = undefined;
		creationKey = generateUuid();
		creationScope = scope();
		creationSnapshot = JSON.stringify(editor.getJSON());
		await loadTypes();
	}
	async function loadTypes() {
		const request = ++creationRequest;
		const world = worldId;
		loadingTypes = true;
		createError = '';
		try {
			const result = await listCardTypes(world);
			if (request === creationRequest && world === worldId) cardTypes = result.items;
		} catch (error) {
			if (request === creationRequest) createError = cardErrorText(error);
		} finally {
			if (request === creationRequest) loadingTypes = false;
		}
	}
	function closeCreation() {
		if (saving) return;
		creating = undefined;
		creationRequest++;
	}
	async function submitCreation() {
		if (!creating || saving || created || !editable()) return;
		if (creationScope !== scope()) {
			createError = 'The document changed. Close this form and find entities again.';
			return;
		}
		fields = validateCardForm(form, selectedType, 'create');
		createError = '';
		if (Object.keys(fields).length) return;
		saving = true;
		const submittedScope = creationScope;
		const submittedSuggestion = creating;
		try {
			const { card } = await createCard(
				worldId,
				buildCreateCardInput(form, selectedType),
				creationKey
			);
			if (submittedScope !== scope()) {
				notice = 'A Card was created in the previous document’s World. Return there to review it.';
				return;
			}
			created = card;
			coordinator?.registerCreated(submittedSuggestion, { cardId: card.id, name: card.name });
		} catch (error) {
			const mapped =
				error instanceof CardApiError
					? mapCardFieldErrors(error.fieldErrors, selectedType?.propertyDefinitions ?? [], form)
					: { mapped: {}, unmapped: [] };
			fields = mapped.mapped;
			createError = operationErrorMessage(
				error,
				mapped.unmapped,
				'The Card could not be created. Your values are preserved. Try again.'
			);
		} finally {
			saving = false;
		}
	}
	async function link(suggestion: EntitySuggestion, card: EntityCard) {
		notice = '';
		if (await coordinator?.accept(suggestion, occurrence[suggestion.id] ?? 0, card)) {
			if (creating?.id === suggestion.id) closeCreation();
		}
	}
</script>

<svelte:window
	ononline={() => coordinator?.schedule()}
	onoffline={() => {
		coordinator?.cancel();
		notice = 'You are offline. Reconnect to find entities. Your draft is preserved.';
	}}
/>

<div class="mb-2 space-y-2">
	<button
		type="button"
		class="rs-control px-2 py-1 text-xs"
		disabled={disabled || detectionState.busy}
		onclick={findEntities}
	>
		Find entities
	</button>
	{#if detectionState.busy}<p role="status" class="text-xs text-muted-foreground">
			Finding entities… You can keep writing.
		</p>{/if}
	{#if detectionState.error}<p role="alert" class="text-sm text-danger">
			{detectionState.error}
		</p>{/if}
	{#if notice || detectionState.notice}<p role="status" class="text-xs text-muted-foreground">
			{notice || detectionState.notice}
		</p>{/if}
	{#if detectionState.suggestions.length}
		<section
			aria-label="AI-generated entity suggestions"
			class="space-y-3 rounded-md border border-border p-3"
		>
			<p class="text-xs text-muted-foreground">
				AI-generated suggestions · Review the source and choose an action. Confidence is an aid to
				review.
			</p>
			{#if lowerCount}<label class="flex items-center gap-2 text-xs">
					<input type="checkbox" bind:checked={showLowerConfidence} />Show lower-confidence
					suggestions ({lowerCount})
				</label>{/if}
			{#each shown as suggestion (suggestion.id)}
				<div class="space-y-2 border-t border-border pt-2 text-sm">
					<p>
						<strong class="font-medium">{suggestion.label}</strong> · {suggestion.kind} · {suggestion.confidence}
						confidence
					</p>
					<p class="text-xs text-muted-foreground">
						{suggestion.resolution === 'new'
							? 'Potential new entity'
							: suggestion.resolution === 'existing_match'
								? 'Possible existing Card'
								: 'Multiple possible Cards — choose one'}
					</p>
					{#if suggestion.sourceExcerpt}<p class="text-xs break-words text-muted-foreground">
							“{suggestion.sourceExcerpt}”
						</p>{/if}
					{#if overlapping(suggestion)}<p class="text-xs text-warning">
							Overlaps another suggestion. Review the source and choose which entity to link.
						</p>{/if}
					<div
						class="flex flex-wrap gap-1"
						role="group"
						aria-label={`Occurrences of ${suggestion.label}`}
					>
						{#each suggestion.occurrences as range, index (`${range.start}:${range.end}`)}
							<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								{disabled}
								aria-pressed={(occurrence[suggestion.id] ?? 0) === index}
								onclick={() => {
									occurrence[suggestion.id] = index;
									coordinator?.show(suggestion, index);
								}}
							>
								Show occurrence {index + 1}
							</button>
						{/each}
					</div>
					<div class="flex flex-wrap gap-1">
						{#each suggestion.existingCards as card (card.cardId)}<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								disabled={disabled || detectionState.busy}
								onclick={() => void link(suggestion, card)}
							>
								Link to {card.name}
							</button>{/each}
						{#if suggestion.resolution === 'new'}<button
								type="button"
								class="rs-control px-2 py-1 text-xs"
								disabled={disabled || saving}
								onclick={() => void openCreation(suggestion)}
							>
								Create Card for {suggestion.label}
							</button>{/if}
						<button
							type="button"
							class="rs-control px-2 py-1 text-xs"
							{disabled}
							aria-label={`Dismiss entity ${suggestion.label}`}
							onclick={() => coordinator?.dismiss(suggestion)}
						>
							Dismiss
						</button>
					</div>
				</div>
			{/each}
		</section>
	{/if}
</div>

<Modal
	id={`${uid}-create-entity`}
	open={!!creating}
	title="Create Card from entity suggestion"
	description="Review this AI-generated name, choose an optional type and subtype, and complete the Card details. Creation and linking are separate actions."
	onclose={closeCreation}
>
	{#if created}
		<p role="status" class="text-sm">
			Card “{created.name}” was created. It will be kept if linking or document saving fails.
		</p>
		{#if creationSnapshot !== editorSnapshot || creationScope !== scope()}<p
				class="mt-2 text-sm text-muted-foreground"
			>
				The source text changed. Close this dialog and find entities again to link the created Card.
			</p>{/if}
		{#if detectionState.error}<p role="alert" class="mt-2 text-sm text-danger">
				{detectionState.error}
			</p>{/if}
	{:else}
		{#if loadingTypes}<p role="status" class="text-sm">Loading Card types…</p>{/if}
		{#if createError}<p role="alert" class="mb-2 text-sm text-danger">{createError}</p>
			<button
				type="button"
				class="rs-control mb-2 px-2 py-1 text-xs"
				disabled={loadingTypes || saving}
				onclick={() => void loadTypes()}
			>
				Retry Card types
			</button>{/if}
		<CardFormFields
			bind:values={form}
			bind:errors={fields}
			{cardTypes}
			{worldId}
			mode="create"
			disabled={saving || disabled}
		/>
	{/if}
	{#snippet footer()}
		<button
			type="button"
			class="rs-control px-3 py-2 text-sm"
			disabled={saving}
			onclick={closeCreation}
		>
			{created ? 'Keep Card without linking' : 'Cancel'}
		</button>
		{#if created && creating}
			<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				disabled={disabled ||
					detectionState.busy ||
					creationSnapshot !== editorSnapshot ||
					creationScope !== scope()}
				onclick={() =>
					creating && created && void link(creating, { cardId: created.id, name: created.name })}
			>
				Link created Card to selected occurrence
			</button>
		{:else}
			<button
				type="button"
				class="rs-control px-3 py-2 text-sm"
				disabled={saving || disabled || loadingTypes}
				onclick={() => void submitCreation()}
			>
				{saving ? 'Creating…' : 'Create Card'}
			</button>
		{/if}
	{/snippet}
</Modal>
